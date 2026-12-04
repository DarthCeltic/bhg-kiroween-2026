package privatepersonal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
)

const watchOutboxSelectColumns = `
	CASE WHEN typeof(event_id) = 'text' AND length(CAST(event_id AS BLOB)) <= 76 THEN event_id END,
	CASE WHEN typeof(kind) = 'text' AND length(CAST(kind AS BLOB)) <= 64 THEN kind END,
	CASE WHEN typeof(source) = 'text' AND length(CAST(source AS BLOB)) <= 64 THEN source END,
	CASE WHEN typeof(watch_id) = 'text' AND length(CAST(watch_id AS BLOB)) <= 38 THEN watch_id END,
	CASE WHEN typeof(baseline_version_id) = 'text' AND length(CAST(baseline_version_id AS BLOB)) <= 40 THEN baseline_version_id END,
	CASE WHEN typeof(baseline_source_id) = 'text' AND length(CAST(baseline_source_id AS BLOB)) <= 36 THEN baseline_source_id END,
	CASE WHEN typeof(baseline_sha256) = 'text' AND length(CAST(baseline_sha256 AS BLOB)) <= 64 THEN baseline_sha256 END,
	CASE WHEN typeof(current_version_id) = 'text' AND length(CAST(current_version_id AS BLOB)) <= 40 THEN current_version_id END,
	CASE WHEN typeof(current_source_id) = 'text' AND length(CAST(current_source_id AS BLOB)) <= 36 THEN current_source_id END,
	CASE WHEN typeof(current_sha256) = 'text' AND length(CAST(current_sha256 AS BLOB)) <= 64 THEN current_sha256 END,
	CASE WHEN typeof(grant_id) = 'text' AND length(CAST(grant_id AS BLOB)) <= 38 THEN grant_id END,
	CASE WHEN typeof(content_sha256) = 'text' AND length(CAST(content_sha256 AS BLOB)) <= 64 THEN content_sha256 END,
	CASE WHEN typeof(status) = 'text' AND length(CAST(status AS BLOB)) <= 16 THEN status END,
	CASE WHEN wake_event_id IS NULL THEN 0 WHEN typeof(wake_event_id) = 'text' AND length(CAST(wake_event_id AS BLOB)) <= 36 THEN 1 ELSE -1 END,
	CASE WHEN typeof(wake_event_id) = 'text' AND length(CAST(wake_event_id AS BLOB)) <= 36 THEN wake_event_id END,
	CASE WHEN wake_payload_sha256 IS NULL THEN 0 WHEN typeof(wake_payload_sha256) = 'text' AND length(CAST(wake_payload_sha256 AS BLOB)) <= 64 THEN 1 ELSE -1 END,
	CASE WHEN typeof(wake_payload_sha256) = 'text' AND length(CAST(wake_payload_sha256 AS BLOB)) <= 64 THEN wake_payload_sha256 END,
	CASE WHEN typeof(wake_duplicate) = 'integer' AND wake_duplicate IN (0, 1) THEN wake_duplicate END,
	CASE WHEN typeof(created_at_utc) = 'text' AND length(CAST(created_at_utc AS BLOB)) <= 30 THEN created_at_utc END,
	CASE WHEN delivered_at_utc IS NULL THEN 0 WHEN typeof(delivered_at_utc) = 'text' AND length(CAST(delivered_at_utc AS BLOB)) <= 30 THEN 1 ELSE -1 END,
	CASE WHEN typeof(delivered_at_utc) = 'text' AND length(CAST(delivered_at_utc AS BLOB)) <= 30 THEN delivered_at_utc END`

// WatchOutboxRepository persists the reference-only Watch outbox in the
// synthetic privatepersonal store. It does not persist source content, Gmail
// data, credentials, or provider results, and it does not qualify production
// storage or grant verification.
type WatchOutboxRepository struct {
	store *store
}

// WatchOutboxRepositoryProvider exposes the repository backed by the exact
// privatepersonal store beneath a lifecycle wrapper. Platform openers use this
// so callers do not need to unwrap or replace the store that owns its key and
// database handle.
type WatchOutboxRepositoryProvider interface {
	WatchOutboxRepository() (*WatchOutboxRepository, error)
}

var _ outbox.Repository = (*WatchOutboxRepository)(nil)

// NewWatchOutboxRepository adapts the current synthetic-only privatepersonal
// store to the Watch outbox contract. Other Store implementations are rejected.
func NewWatchOutboxRepository(candidate Store) (*WatchOutboxRepository, error) {
	if candidate == nil {
		return nil, outbox.ErrRepositoryUnavailable
	}
	if provider, ok := candidate.(WatchOutboxRepositoryProvider); ok {
		repository, err := provider.WatchOutboxRepository()
		if err != nil {
			return nil, errors.Join(outbox.ErrRepositoryUnavailable, err)
		}
		if repository == nil {
			return nil, outbox.ErrRepositoryUnavailable
		}
		return repository, nil
	}
	store, ok := candidate.(*store)
	if !ok || store == nil || store.db == nil || store.conn == nil || store.closed.Load() {
		return nil, outbox.ErrRepositoryUnavailable
	}
	return &WatchOutboxRepository{store: store}, nil
}

// Enqueue inserts one validated pending reference or returns its exact replay.
// A stable event ID bound to another digest, grant, or reference is a conflict.
func (repository *WatchOutboxRepository) Enqueue(ctx context.Context, event outbox.Event) (outbox.Event, bool, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return outbox.Event{}, false, err
	}
	if err := validateWatchOutboxEvent(event); err != nil || event.Status != outbox.StatusPending {
		return outbox.Event{}, false, outbox.ErrInvalidEvent
	}
	createdAt, ok := formatWatchOutboxTime(event.CreatedAt)
	if !ok {
		return outbox.Event{}, false, outbox.ErrInvalidEvent
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return outbox.Event{}, false, repositoryUnavailable(ctx, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO bhg_private_personal_watch_outbox (
			event_id, kind, source, watch_id,
			baseline_version_id, baseline_source_id, baseline_sha256,
			current_version_id, current_source_id, current_sha256,
			grant_id, content_sha256, status, wake_duplicate, created_at_utc
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)
		ON CONFLICT(event_id) DO NOTHING`,
		event.EventID, event.Kind, event.Source, event.Change.WatchID,
		event.Change.BaselineVersionID, event.Change.BaselineSourceID, event.Change.BaselineSHA256,
		event.Change.CurrentVersionID, event.Change.CurrentSourceID, event.Change.CurrentSHA256,
		event.GrantID, event.ContentSHA256, string(event.Status), createdAt,
	)
	if err != nil {
		return outbox.Event{}, false, repositoryUnavailable(ctx, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil || rowsAffected > 1 {
		return outbox.Event{}, false, repositoryUnavailable(ctx, err)
	}
	stored, err := readWatchOutboxEvent(ctx, tx, event.EventID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return outbox.Event{}, false, outbox.ErrRepositoryCorrupt
		}
		if errors.Is(err, outbox.ErrRepositoryCorrupt) {
			return outbox.Event{}, false, outbox.ErrRepositoryCorrupt
		}
		return outbox.Event{}, false, repositoryUnavailable(ctx, err)
	}
	if stored.ContentSHA256 != event.ContentSHA256 || stored.GrantID != event.GrantID || stored.Change != event.Change {
		return outbox.Event{}, false, outbox.ErrEventConflict
	}
	if err := tx.Commit(); err != nil {
		return outbox.Event{}, false, repositoryUnavailable(ctx, err)
	}
	committed = true
	return cloneWatchOutboxEvent(stored), rowsAffected == 0, nil
}

// Pending returns at most one contract-sized batch in deterministic order.
func (repository *WatchOutboxRepository) Pending(ctx context.Context, limit int) ([]outbox.Event, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return nil, err
	}
	if limit < 1 || limit > outbox.MaxDeliveryBatch {
		return nil, outbox.ErrInvalidBatchLimit
	}
	rows, err := repository.store.conn.QueryContext(ctx, `SELECT `+watchOutboxSelectColumns+`
		FROM bhg_private_personal_watch_outbox
		WHERE status = 'pending'
		ORDER BY created_at_utc ASC, event_id ASC
		LIMIT ?`, limit)
	if err != nil {
		return nil, repositoryUnavailable(ctx, err)
	}
	defer rows.Close()

	events := make([]outbox.Event, 0, limit)
	for rows.Next() {
		event, err := scanWatchOutboxEvent(rows)
		if err != nil || event.Status != outbox.StatusPending {
			return nil, outbox.ErrRepositoryCorrupt
		}
		events = append(events, cloneWatchOutboxEvent(event))
	}
	if err := rows.Err(); err != nil {
		return nil, repositoryUnavailable(ctx, err)
	}
	if err := rows.Close(); err != nil {
		return nil, repositoryUnavailable(ctx, err)
	}
	if len(events) > limit {
		return nil, outbox.ErrRepositoryCorrupt
	}
	return events, nil
}

// MarkDelivered records one sink receipt. Repeating the same wake identity and
// payload digest returns the stored receipt without changing its timestamp.
func (repository *WatchOutboxRepository) MarkDelivered(ctx context.Context, eventID, digest string, receipt outbox.WakeDelivery, deliveredAt time.Time) (outbox.Event, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return outbox.Event{}, err
	}
	if !validWatchOutboxEventID(eventID) || !validWatchOutboxDigest(digest) {
		return outbox.Event{}, outbox.ErrInvalidEvent
	}
	if !validWatchOutboxWakeDelivery(receipt) {
		return outbox.Event{}, outbox.ErrInvalidReceipt
	}
	deliveredAtText, ok := formatWatchOutboxTime(deliveredAt)
	if !ok {
		return outbox.Event{}, outbox.ErrInvalidReceipt
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return outbox.Event{}, repositoryUnavailable(ctx, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	result, err := tx.ExecContext(ctx, `
		UPDATE bhg_private_personal_watch_outbox
		SET status = 'delivered', wake_event_id = ?, wake_payload_sha256 = ?, wake_duplicate = ?, delivered_at_utc = ?
		WHERE event_id = ? AND content_sha256 = ? AND status = 'pending'`,
		receipt.WakeEventID, receipt.WakePayloadSHA256, receipt.Duplicate, deliveredAtText, eventID, digest,
	)
	if err != nil {
		return outbox.Event{}, repositoryUnavailable(ctx, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil || rowsAffected > 1 {
		return outbox.Event{}, repositoryUnavailable(ctx, err)
	}
	stored, err := readWatchOutboxEvent(ctx, tx, eventID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return outbox.Event{}, outbox.ErrRepositoryCorrupt
		}
		if errors.Is(err, outbox.ErrRepositoryCorrupt) {
			return outbox.Event{}, outbox.ErrRepositoryCorrupt
		}
		return outbox.Event{}, repositoryUnavailable(ctx, err)
	}
	if stored.ContentSHA256 != digest {
		return outbox.Event{}, outbox.ErrEventConflict
	}
	if stored.Status != outbox.StatusDelivered {
		return outbox.Event{}, outbox.ErrRepositoryCorrupt
	}
	if stored.WakeEventID != receipt.WakeEventID || stored.WakePayloadSHA256 != receipt.WakePayloadSHA256 {
		return outbox.Event{}, outbox.ErrEventConflict
	}
	if err := tx.Commit(); err != nil {
		return outbox.Event{}, repositoryUnavailable(ctx, err)
	}
	committed = true
	return cloneWatchOutboxEvent(stored), nil
}

func (repository *WatchOutboxRepository) ensureOpen(ctx context.Context) error {
	if repository == nil || repository.store == nil || ctx == nil {
		return outbox.ErrRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := repository.store.ensureOpen(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.Join(outbox.ErrRepositoryUnavailable, err)
	}
	return nil
}

func (repository *WatchOutboxRepository) readByEventID(ctx context.Context, eventID string) (outbox.Event, error) {
	event, err := readWatchOutboxEvent(ctx, repository.store.conn, eventID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return outbox.Event{}, err
		}
		if errors.Is(err, outbox.ErrRepositoryCorrupt) {
			return outbox.Event{}, err
		}
		return outbox.Event{}, repositoryUnavailable(ctx, err)
	}
	return event, nil
}

type watchOutboxQueryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readWatchOutboxEvent(ctx context.Context, queryer watchOutboxQueryRower, eventID string) (outbox.Event, error) {
	query := `SELECT ` + watchOutboxSelectColumns + ` FROM bhg_private_personal_watch_outbox WHERE event_id = ?`
	return scanWatchOutboxEvent(queryer.QueryRowContext(ctx, query, eventID))
}

type watchOutboxScanner interface {
	Scan(...any) error
}

func scanWatchOutboxEvent(scanner watchOutboxScanner) (outbox.Event, error) {
	var eventID sql.NullString
	var kind sql.NullString
	var source sql.NullString
	var watchID sql.NullString
	var baselineVersionID sql.NullString
	var baselineSourceID sql.NullString
	var baselineSHA256 sql.NullString
	var currentVersionID sql.NullString
	var currentSourceID sql.NullString
	var currentSHA256 sql.NullString
	var grantID sql.NullString
	var contentSHA256 sql.NullString
	var status sql.NullString
	var wakeEventState int64
	var wakeEventID sql.NullString
	var wakeDigestState int64
	var wakePayloadSHA256 sql.NullString
	var wakeDuplicate sql.NullInt64
	var createdAtText sql.NullString
	var deliveredAtState int64
	var deliveredAtText sql.NullString
	if err := scanner.Scan(
		&eventID, &kind, &source, &watchID, &baselineVersionID, &baselineSourceID, &baselineSHA256,
		&currentVersionID, &currentSourceID, &currentSHA256, &grantID, &contentSHA256, &status,
		&wakeEventState, &wakeEventID, &wakeDigestState, &wakePayloadSHA256, &wakeDuplicate,
		&createdAtText, &deliveredAtState, &deliveredAtText,
	); err != nil {
		return outbox.Event{}, err
	}
	if !eventID.Valid || !kind.Valid || !source.Valid || !watchID.Valid || !baselineVersionID.Valid || !baselineSourceID.Valid ||
		!baselineSHA256.Valid || !currentVersionID.Valid || !currentSourceID.Valid || !currentSHA256.Valid || !grantID.Valid ||
		!contentSHA256.Valid || !status.Valid || !wakeDuplicate.Valid || !createdAtText.Valid {
		return outbox.Event{}, outbox.ErrRepositoryCorrupt
	}
	if wakeEventState < 0 || wakeEventState > 1 || wakeDigestState < 0 || wakeDigestState > 1 || deliveredAtState < 0 || deliveredAtState > 1 {
		return outbox.Event{}, outbox.ErrRepositoryCorrupt
	}
	if (wakeEventState == 0) == wakeEventID.Valid || (wakeDigestState == 0) == wakePayloadSHA256.Valid || (deliveredAtState == 0) == deliveredAtText.Valid {
		return outbox.Event{}, outbox.ErrRepositoryCorrupt
	}
	if wakeDuplicate.Int64 < 0 || wakeDuplicate.Int64 > 1 {
		return outbox.Event{}, outbox.ErrRepositoryCorrupt
	}
	createdAt, ok := parseWatchOutboxTime(createdAtText.String)
	if !ok {
		return outbox.Event{}, outbox.ErrRepositoryCorrupt
	}
	event := outbox.Event{
		EventID: eventID.String,
		Kind:    kind.String,
		Source:  source.String,
		Change: outbox.WatchChange{
			WatchID:           watchID.String,
			BaselineVersionID: baselineVersionID.String,
			BaselineSourceID:  baselineSourceID.String,
			BaselineSHA256:    baselineSHA256.String,
			CurrentVersionID:  currentVersionID.String,
			CurrentSourceID:   currentSourceID.String,
			CurrentSHA256:     currentSHA256.String,
		},
		GrantID:       grantID.String,
		ContentSHA256: contentSHA256.String,
		Status:        outbox.Status(status.String),
		WakeDuplicate: wakeDuplicate.Int64 == 1,
		CreatedAt:     createdAt,
	}
	if wakeEventID.Valid {
		event.WakeEventID = wakeEventID.String
	}
	if wakePayloadSHA256.Valid {
		event.WakePayloadSHA256 = wakePayloadSHA256.String
	}
	if deliveredAtText.Valid {
		deliveredAt, ok := parseWatchOutboxTime(deliveredAtText.String)
		if !ok {
			return outbox.Event{}, outbox.ErrRepositoryCorrupt
		}
		event.DeliveredAt = &deliveredAt
	}
	if err := validateWatchOutboxEvent(event); err != nil {
		return outbox.Event{}, outbox.ErrRepositoryCorrupt
	}
	return event, nil
}

func validateWatchOutboxEvent(event outbox.Event) error {
	change := event.Change
	if event.Kind != outbox.KindWatchSourceChanged || event.Source != outbox.SourceLocalWatch ||
		!validWatchOutboxOpaqueID(change.WatchID, "watch-") ||
		!validWatchOutboxOpaqueID(change.BaselineVersionID, "version-") ||
		!validWatchOutboxOpaqueID(change.CurrentVersionID, "version-") ||
		!validWatchOutboxOpaqueID(change.BaselineSourceID, "src_") ||
		!validWatchOutboxOpaqueID(change.CurrentSourceID, "src_") ||
		change.BaselineVersionID == change.CurrentVersionID || change.BaselineSourceID == change.CurrentSourceID ||
		!validWatchOutboxDigest(change.BaselineSHA256) || !validWatchOutboxDigest(change.CurrentSHA256) ||
		change.BaselineSHA256 == change.CurrentSHA256 || !validWatchOutboxGrantID(event.GrantID) ||
		!validWatchOutboxDigest(event.ContentSHA256) || event.CreatedAt.IsZero() {
		return outbox.ErrRepositoryCorrupt
	}
	expectedID, expectedDigest := watchOutboxEventIdentity(change)
	if event.EventID != expectedID || event.ContentSHA256 != expectedDigest {
		return outbox.ErrRepositoryCorrupt
	}
	if _, ok := formatWatchOutboxTime(event.CreatedAt); !ok {
		return outbox.ErrRepositoryCorrupt
	}
	switch event.Status {
	case outbox.StatusPending:
		if event.WakeEventID != "" || event.WakePayloadSHA256 != "" || event.WakeDuplicate || event.DeliveredAt != nil {
			return outbox.ErrRepositoryCorrupt
		}
	case outbox.StatusDelivered:
		if !validWatchOutboxWakeEventID(event.WakeEventID) || !validWatchOutboxDigest(event.WakePayloadSHA256) || event.DeliveredAt == nil || event.DeliveredAt.IsZero() {
			return outbox.ErrRepositoryCorrupt
		}
		if _, ok := formatWatchOutboxTime(*event.DeliveredAt); !ok {
			return outbox.ErrRepositoryCorrupt
		}
	default:
		return outbox.ErrRepositoryCorrupt
	}
	return nil
}

func watchOutboxEventIdentity(change outbox.WatchChange) (string, string) {
	eventIdentity := sha256.Sum256([]byte(change.WatchID + "\n" + change.CurrentVersionID))
	contentMaterial := strings.Join([]string{
		outbox.KindWatchSourceChanged,
		outbox.SourceLocalWatch,
		change.WatchID,
		change.BaselineVersionID,
		change.BaselineSourceID,
		change.BaselineSHA256,
		change.CurrentVersionID,
		change.CurrentSourceID,
		change.CurrentSHA256,
	}, "\n")
	contentIdentity := sha256.Sum256([]byte(contentMaterial))
	return "watch-event:" + hex.EncodeToString(eventIdentity[:]), hex.EncodeToString(contentIdentity[:])
}

func validWatchOutboxWakeDelivery(delivery outbox.WakeDelivery) bool {
	return validWatchOutboxWakeEventID(delivery.WakeEventID) && validWatchOutboxDigest(delivery.WakePayloadSHA256)
}

func validWatchOutboxWakeEventID(value string) bool {
	return validWatchOutboxOpaqueID(value, "evt_")
}

func validWatchOutboxEventID(value string) bool {
	if !strings.HasPrefix(value, "watch-event:") || len(value) != len("watch-event:")+sha256.Size*2 {
		return false
	}
	return validWatchOutboxDigest(value[len("watch-event:"):])
}

func validWatchOutboxGrantID(value string) bool {
	return validWatchOutboxOpaqueID(value, "grant_")
}

func validWatchOutboxOpaqueID(value, prefix string) bool {
	if !strings.HasPrefix(value, prefix) || len(value) != len(prefix)+16*2 || strings.TrimSpace(value) != value {
		return false
	}
	decoded, err := hex.DecodeString(value[len(prefix):])
	return err == nil && len(decoded) == 16 && value[len(prefix):] == strings.ToLower(value[len(prefix):])
}

func validWatchOutboxDigest(value string) bool {
	if len(value) != sha256.Size*2 || strings.TrimSpace(value) != value || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func formatWatchOutboxTime(value time.Time) (string, bool) {
	if value.IsZero() {
		return "", false
	}
	encoded := value.UTC().Format(time.RFC3339Nano)
	parsed, err := time.Parse(time.RFC3339Nano, encoded)
	if err != nil || parsed.UTC().Format(time.RFC3339Nano) != encoded || len(encoded) > 30 {
		return "", false
	}
	return encoded, true
}

func parseWatchOutboxTime(value string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || parsed.UTC().Format(time.RFC3339Nano) != value || len(value) > 30 {
		return time.Time{}, false
	}
	return parsed.UTC(), true
}

func cloneWatchOutboxEvent(event outbox.Event) outbox.Event {
	if event.DeliveredAt != nil {
		deliveredAt := *event.DeliveredAt
		event.DeliveredAt = &deliveredAt
	}
	return event
}

func repositoryUnavailable(ctx context.Context, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		return outbox.ErrRepositoryUnavailable
	}
	return errors.Join(outbox.ErrRepositoryUnavailable, err)
}
