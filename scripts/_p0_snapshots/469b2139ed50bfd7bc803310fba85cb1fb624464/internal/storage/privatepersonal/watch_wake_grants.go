package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
)

const watchWakeGrantSelectColumns = `
	CASE WHEN typeof(grant_id) = 'text' AND length(CAST(grant_id AS BLOB)) <= 38 THEN grant_id END,
	CASE WHEN typeof(owner_id) = 'text' AND length(CAST(owner_id AS BLOB)) <= 74 THEN owner_id END,
	CASE WHEN typeof(event_id) = 'text' AND length(CAST(event_id AS BLOB)) <= 76 THEN event_id END,
	CASE WHEN typeof(content_sha256) = 'text' AND length(CAST(content_sha256 AS BLOB)) <= 64 THEN content_sha256 END,
	CASE WHEN typeof(expires_at_utc) = 'text' AND length(CAST(expires_at_utc AS BLOB)) <= 30 THEN expires_at_utc END,
	CASE WHEN typeof(revoked) = 'integer' AND revoked IN (0, 1) THEN revoked END`

var _ outbox.WatchWakeGrantStore = (*WatchOutboxRepository)(nil)

// CreateWatchWakeGrant atomically inserts a new grant or accepts an exact
// same-record retry. It never overwrites an existing binding or revocation.
func (repository *WatchOutboxRepository) CreateWatchWakeGrant(ctx context.Context, grant outbox.WatchWakeGrant) error {
	if repository == nil || repository.store == nil || ctx == nil {
		return outbox.ErrRepositoryUnavailable
	}
	if err := grant.Validate(); err != nil || grant.Revoked {
		return outbox.ErrInvalidGrant
	}
	expiresAt, ok := formatWatchOutboxTime(grant.ExpiresAt)
	if !ok {
		return outbox.ErrInvalidGrant
	}
	repository.store.watchWakeGrantMu.Lock()
	defer repository.store.watchWakeGrantMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return repositoryUnavailable(ctx, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO bhg_private_personal_watch_wake_grants (grant_id, owner_id, event_id, content_sha256, expires_at_utc, revoked)
		VALUES (?, ?, ?, ?, ?, 0)
		ON CONFLICT(grant_id) DO NOTHING`,
		grant.GrantID, grant.OwnerID, grant.EventID, grant.ContentSHA256, expiresAt,
	)
	if err != nil {
		return repositoryUnavailable(ctx, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil || rowsAffected > 1 {
		return repositoryUnavailable(ctx, err)
	}
	stored, err := readWatchWakeGrant(ctx, tx, grant.GrantID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, outbox.ErrRepositoryCorrupt) {
			return outbox.ErrRepositoryCorrupt
		}
		return repositoryUnavailable(ctx, err)
	}
	if !sameWatchWakeGrant(stored, grant) {
		return outbox.ErrGrantConflict
	}
	if err := tx.Commit(); err != nil {
		return repositoryUnavailable(ctx, err)
	}
	committed = true
	return nil
}

// WithActiveWatchWakeGrant checks the persisted owner, event, digest, expiry,
// and revocation state, then holds the shared store gate across operation so
// RevokeWatchWakeGrant cannot pass an active delivery/reconciliation callback.
func (repository *WatchOutboxRepository) WithActiveWatchWakeGrant(
	ctx context.Context,
	grantID, ownerID, eventID, contentSHA256 string,
	now time.Time,
	operation func() error,
) error {
	if repository == nil || repository.store == nil || ctx == nil {
		return outbox.ErrRepositoryUnavailable
	}
	candidate := outbox.WatchWakeGrant{
		GrantID: grantID, OwnerID: ownerID, EventID: eventID, ContentSHA256: contentSHA256, ExpiresAt: now,
	}
	if operation == nil || candidate.Validate() != nil {
		return outbox.ErrInvalidGrant
	}
	repository.store.watchWakeGrantMu.Lock()
	defer repository.store.watchWakeGrantMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	grant, err := readWatchWakeGrant(ctx, repository.store.conn, grantID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return outbox.ErrGrantNotFound
		}
		if errors.Is(err, outbox.ErrRepositoryCorrupt) {
			return err
		}
		return repositoryUnavailable(ctx, err)
	}
	if grant.OwnerID != ownerID {
		return outbox.ErrGrantOwnerMismatch
	}
	if grant.EventID != eventID || grant.ContentSHA256 != contentSHA256 {
		return outbox.ErrEventConflict
	}
	if grant.Revoked {
		return outbox.ErrGrantRevoked
	}
	if !now.Before(grant.ExpiresAt) {
		return outbox.ErrGrantExpired
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return outbox.WrapWatchWakeGrantCallbackError(operation())
}

// RevokeWatchWakeGrant durably revokes one owner's grant. Repeating the same
// owner/grant request succeeds without changing the existing binding.
func (repository *WatchOutboxRepository) RevokeWatchWakeGrant(ctx context.Context, ownerID, grantID string) error {
	if repository == nil || repository.store == nil || ctx == nil {
		return outbox.ErrRepositoryUnavailable
	}
	if !outbox.ValidWatchWakeOwnerID(ownerID) || !outbox.ValidWatchWakeGrantID(grantID) {
		return outbox.ErrInvalidGrant
	}
	repository.store.watchWakeGrantMu.Lock()
	defer repository.store.watchWakeGrantMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return repositoryUnavailable(ctx, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	grant, err := readWatchWakeGrant(ctx, tx, grantID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return outbox.ErrGrantNotFound
		}
		if errors.Is(err, outbox.ErrRepositoryCorrupt) {
			return err
		}
		return repositoryUnavailable(ctx, err)
	}
	if grant.OwnerID != ownerID {
		return outbox.ErrGrantOwnerMismatch
	}
	if !grant.Revoked {
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_watch_wake_grants SET revoked = 1 WHERE grant_id = ? AND owner_id = ? AND revoked = 0`, grantID, ownerID)
		if err != nil {
			return repositoryUnavailable(ctx, err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected != 1 {
			return fmt.Errorf("%w: Watch wake grant revocation did not update one record", outbox.ErrRepositoryCorrupt)
		}
		grant, err = readWatchWakeGrant(ctx, tx, grantID)
		if err != nil || !grant.Revoked {
			return outbox.ErrRepositoryCorrupt
		}
	}
	if err := tx.Commit(); err != nil {
		return repositoryUnavailable(ctx, err)
	}
	committed = true
	return nil
}

type watchWakeGrantQueryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readWatchWakeGrant(ctx context.Context, queryer watchWakeGrantQueryRower, grantID string) (outbox.WatchWakeGrant, error) {
	var storedGrantID sql.NullString
	var ownerID sql.NullString
	var eventID sql.NullString
	var contentSHA256 sql.NullString
	var expiresAtText sql.NullString
	var revoked sql.NullInt64
	query := `SELECT ` + watchWakeGrantSelectColumns + ` FROM bhg_private_personal_watch_wake_grants WHERE grant_id = ?`
	if err := queryer.QueryRowContext(ctx, query, grantID).Scan(&storedGrantID, &ownerID, &eventID, &contentSHA256, &expiresAtText, &revoked); err != nil {
		return outbox.WatchWakeGrant{}, err
	}
	if !storedGrantID.Valid || !ownerID.Valid || !eventID.Valid || !contentSHA256.Valid || !expiresAtText.Valid || !revoked.Valid || revoked.Int64 < 0 || revoked.Int64 > 1 {
		return outbox.WatchWakeGrant{}, outbox.ErrRepositoryCorrupt
	}
	expiresAt, ok := parseWatchOutboxTime(expiresAtText.String)
	if !ok {
		return outbox.WatchWakeGrant{}, outbox.ErrRepositoryCorrupt
	}
	grant := outbox.WatchWakeGrant{
		GrantID: storedGrantID.String, OwnerID: ownerID.String, EventID: eventID.String,
		ContentSHA256: contentSHA256.String, ExpiresAt: expiresAt, Revoked: revoked.Int64 == 1,
	}
	if grant.Validate() != nil {
		return outbox.WatchWakeGrant{}, outbox.ErrRepositoryCorrupt
	}
	return grant, nil
}

func sameWatchWakeGrant(first, second outbox.WatchWakeGrant) bool {
	return first.GrantID == second.GrantID && first.OwnerID == second.OwnerID && first.EventID == second.EventID &&
		first.ContentSHA256 == second.ContentSHA256 && first.ExpiresAt.Equal(second.ExpiresAt) && first.Revoked == second.Revoked
}
