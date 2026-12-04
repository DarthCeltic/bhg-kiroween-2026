package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func (s *store) Snapshot(ctx context.Context) (Snapshot, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return Snapshot{}, err
	}
	tx, err := s.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: begin continuity snapshot: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, revision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return Snapshot{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT item_id, kind, payload, updated_revision FROM bhg_private_personal_continuity ORDER BY updated_revision DESC, item_id ASC`)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: read continuity rows: %v", ErrUnavailable, err)
	}
	defer rows.Close()
	items := make([]agentcontext.ContinuityItem, 0)
	for rows.Next() {
		var rowID, kind string
		var payload []byte
		var itemRevision int64
		if err := rows.Scan(&rowID, &kind, &payload, &itemRevision); err != nil {
			return Snapshot{}, fmt.Errorf("%w: read continuity row: %v", ErrCorruptStore, err)
		}
		item, err := decodeContinuityItem(payload)
		if err != nil {
			return Snapshot{}, err
		}
		if item.ID != rowID || item.Kind != kind || itemRevision < 1 || uint64(itemRevision) > revision {
			return Snapshot{}, fmt.Errorf("%w: continuity row metadata does not match its payload", ErrCorruptStore)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return Snapshot{}, fmt.Errorf("%w: enumerate continuity rows: %v", ErrUnavailable, err)
	}
	return Snapshot{StoreID: storeID, Revision: revision, Items: items}, nil
}

func (s *store) Create(ctx context.Context, expectedRevision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	return s.create(ctx, "", expectedRevision, input)
}

// CreateBound writes only against the exact store identity and revision that
// the owner reviewed. It is the required form for UI writes that survive a
// process restart or store replacement.
func (s *store) CreateBound(ctx context.Context, expectedStoreID string, expectedRevision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	if !validStoreID(expectedStoreID) {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
	}
	return s.create(ctx, expectedStoreID, expectedRevision, input)
}

func (s *store) create(ctx context.Context, expectedStoreID string, expectedRevision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return agentcontext.ContinuityItem{}, 0, err
	}
	validated, err := validateCreate(input)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, err
	}
	validated.ID, err = newContinuityID()
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, fmt.Errorf("%w: generate continuity item ID: %v", ErrUnavailable, err)
	}
	payload, err := encodeContinuityItem(validated)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, err
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, fmt.Errorf("%w: begin continuity create: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, revision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if expectedStoreID != "" && storeID != expectedStoreID {
		return agentcontext.ContinuityItem{}, revision, ErrStoreMismatch
	}
	if expectedRevision != revision {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityStale
	}
	var count int64
	var bytesUsed int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(length(payload)), 0) FROM bhg_private_personal_continuity`).Scan(&count, &bytesUsed); err != nil {
		return agentcontext.ContinuityItem{}, revision, fmt.Errorf("%w: check continuity capacity: %v", ErrUnavailable, err)
	}
	if count >= agentcontext.MaxContinuityItems || bytesUsed+int64(len(payload)) > agentcontext.MaxContinuityStoreBytes {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityLimit
	}
	newRevision, err := incrementRevision(revision)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_continuity(item_id, kind, payload, updated_revision) VALUES (?, ?, ?, ?)`, validated.ID, validated.Kind, payload, newRevision); err != nil {
		return agentcontext.ContinuityItem{}, revision, fmt.Errorf("%w: write continuity item: %v", ErrUnavailable, err)
	}
	if err := updateRevision(ctx, tx, revision, newRevision); err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if err := tx.Commit(); err != nil {
		return agentcontext.ContinuityItem{}, revision, fmt.Errorf("%w: commit continuity create: %v", ErrUnavailable, err)
	}
	return cloneItem(validated), newRevision, nil
}

func (s *store) Revise(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, input agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return agentcontext.ContinuityItem{}, 0, err
	}
	if !validStoreID(expectedStoreID) || !validItemID(itemID) {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, fmt.Errorf("%w: begin continuity revision: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, revision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if storeID != expectedStoreID {
		return agentcontext.ContinuityItem{}, revision, ErrStoreMismatch
	}
	if revision != expectedRevision {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityStale
	}
	var rowKind string
	var encoded []byte
	if err := tx.QueryRowContext(ctx, `SELECT kind, payload FROM bhg_private_personal_continuity WHERE item_id = ?`, itemID).Scan(&rowKind, &encoded); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityNotFound
		}
		return agentcontext.ContinuityItem{}, revision, fmt.Errorf("%w: read continuity item before revision: %v", ErrUnavailable, err)
	}
	item, err := decodeContinuityItem(encoded)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if item.ID != itemID || item.Kind != rowKind {
		return agentcontext.ContinuityItem{}, revision, fmt.Errorf("%w: continuity row metadata does not match its payload", ErrCorruptStore)
	}
	if len(item.Versions) >= agentcontext.MaxContinuityVersions {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityLimit
	}
	validatedVersion, err := validateVersion(input)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	previous := item.Versions[len(item.Versions)-1]
	validator := agentcontext.NewContinuityStore()
	validationItem, err := validator.Create(agentcontext.ContinuityInput{Kind: item.Kind, ContinuityVersionInput: agentcontext.ContinuityVersionInput{
		Title: previous.Title, Body: previous.Body, Topic: previous.Topic, ValidFrom: previous.ValidFrom, ValidUntil: previous.ValidUntil,
		Provenance: previous.Provenance,
	}})
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	validatedItem, err := validator.Revise(validationItem.ID, validatedVersion)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	next := validatedItem.Versions[len(validatedItem.Versions)-1]
	next.Number = len(item.Versions) + 1
	item.Versions = append(item.Versions, next)
	newPayload, err := encodeContinuityItem(item)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	var bytesUsed int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(sum(length(payload)), 0) FROM bhg_private_personal_continuity WHERE item_id <> ?`, itemID).Scan(&bytesUsed); err != nil {
		return agentcontext.ContinuityItem{}, revision, fmt.Errorf("%w: check continuity capacity: %v", ErrUnavailable, err)
	}
	if bytesUsed+int64(len(newPayload)) > agentcontext.MaxContinuityStoreBytes {
		return agentcontext.ContinuityItem{}, revision, agentcontext.ErrContinuityLimit
	}
	newRevision, err := incrementRevision(revision)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_continuity SET payload = ?, updated_revision = ? WHERE item_id = ?`, newPayload, newRevision, itemID); err != nil {
		return agentcontext.ContinuityItem{}, revision, fmt.Errorf("%w: write continuity revision: %v", ErrUnavailable, err)
	}
	if err := updateRevision(ctx, tx, revision, newRevision); err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if err := tx.Commit(); err != nil {
		return agentcontext.ContinuityItem{}, revision, fmt.Errorf("%w: commit continuity revision: %v", ErrUnavailable, err)
	}
	return cloneItem(item), newRevision, nil
}

func (s *store) Forget(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, expectedVersion int) (ForgetResult, error) {
	if err := s.ensureOpen(ctx); err != nil {
		return ForgetResult{}, err
	}
	if !validStoreID(expectedStoreID) || !validItemID(itemID) || expectedVersion < 1 {
		return ForgetResult{}, agentcontext.ErrContinuityInvalid
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return ForgetResult{}, fmt.Errorf("%w: begin continuity forget: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	storeID, revision, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return ForgetResult{}, err
	}
	if storeID != expectedStoreID {
		return ForgetResult{}, ErrStoreMismatch
	}
	if revision != expectedRevision {
		return ForgetResult{}, agentcontext.ErrContinuityStale
	}
	var encoded []byte
	if err := tx.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_continuity WHERE item_id = ?`, itemID).Scan(&encoded); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ForgetResult{}, agentcontext.ErrContinuityNotFound
		}
		return ForgetResult{}, fmt.Errorf("%w: read continuity item before forget: %v", ErrUnavailable, err)
	}
	item, err := decodeContinuityItem(encoded)
	if err != nil {
		return ForgetResult{}, err
	}
	if item.ID != itemID || len(item.Versions) == 0 || item.Versions[len(item.Versions)-1].Number != expectedVersion {
		return ForgetResult{}, agentcontext.ErrContinuityStale
	}
	newRevision, err := incrementRevision(revision)
	if err != nil {
		return ForgetResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM bhg_private_personal_continuity WHERE item_id = ?`, itemID); err != nil {
		return ForgetResult{}, fmt.Errorf("%w: delete continuity item: %v", ErrUnavailable, err)
	}
	if err := updateRevision(ctx, tx, revision, newRevision); err != nil {
		return ForgetResult{}, err
	}
	var remaining int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_continuity WHERE item_id = ?`, itemID).Scan(&remaining); err != nil {
		return ForgetResult{}, fmt.Errorf("%w: verify continuity removal: %v", ErrUnavailable, err)
	}
	if remaining != 0 {
		return ForgetResult{}, fmt.Errorf("%w: deleted continuity item remains visible", ErrCorruptStore)
	}
	var total int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_continuity`).Scan(&total); err != nil {
		return ForgetResult{}, fmt.Errorf("%w: read remaining continuity items: %v", ErrUnavailable, err)
	}
	if err := tx.Commit(); err != nil {
		return ForgetResult{}, fmt.Errorf("%w: commit continuity forget: %v", ErrUnavailable, err)
	}
	return ForgetResult{
		ItemID: itemID, Removed: true, AbsentFromStore: true, Revision: newRevision, RemainingItems: total,
		Retention: "persistent_database_candidate_unqualified", Recovery: "restart_readback_unqualified",
		Vault: agentcontext.ContinuityVaultUnqualified, Erasure: agentcontext.ContinuityForgetErasure,
	}, nil
}

func validateCreate(input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, error) {
	created, err := agentcontext.NewContinuityStore().Create(input)
	if err != nil {
		return agentcontext.ContinuityItem{}, err
	}
	return created, nil
}

func validateVersion(input agentcontext.ContinuityVersionInput) (agentcontext.ContinuityVersionInput, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Body = strings.TrimSpace(input.Body)
	input.Topic = strings.TrimSpace(input.Topic)
	input.ValidFrom = strings.TrimSpace(input.ValidFrom)
	input.ValidUntil = strings.TrimSpace(input.ValidUntil)
	if !validText(input.Title, agentcontext.MaxContinuityTitleRunes) || !validText(input.Body, agentcontext.MaxContinuityBodyRunes) ||
		!validTopic(input.Topic) || !validDate(input.ValidFrom) || !validDate(input.ValidUntil) ||
		input.ValidFrom != "" && input.ValidUntil != "" && input.ValidFrom > input.ValidUntil {
		return agentcontext.ContinuityVersionInput{}, agentcontext.ErrContinuityInvalid
	}
	return input, nil
}

func validText(value string, maxRunes int) bool {
	if value == "" || !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') || utf8.RuneCountInString(value) > maxRunes {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) && character != '\n' && character != '\r' && character != '\t' {
			return false
		}
	}
	return true
}

func validTopic(value string) bool {
	return value == "" || validText(value, agentcontext.MaxContinuityTopicRunes) && !strings.ContainsAny(value, "\r\n\t")
}

func validDate(value string) bool {
	if value == "" {
		return true
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func incrementRevision(revision uint64) (uint64, error) {
	if revision >= math.MaxInt64 {
		return revision, agentcontext.ErrContinuityLimit
	}
	return revision + 1, nil
}

func updateRevision(ctx context.Context, tx *sql.Tx, oldRevision, newRevision uint64) error {
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET revision = ? WHERE singleton = 1 AND revision = ?`, newRevision, oldRevision)
	if err != nil {
		return fmt.Errorf("%w: advance continuity revision: %v", ErrUnavailable, err)
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return fmt.Errorf("%w: continuity revision changed during transaction", agentcontext.ErrContinuityStale)
	}
	return nil
}

func cloneItem(item agentcontext.ContinuityItem) agentcontext.ContinuityItem {
	item.Versions = append([]agentcontext.ContinuityVersion(nil), item.Versions...)
	return item
}
