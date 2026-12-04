package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
)

func TestWatchWakeGrantsPersistExactReplayExpiryRevocationAndOwnerBindingAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "watch-wake-grants.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	repository, err := NewWatchOutboxRepository(store)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository(synthetic store) error = %v, want nil", err)
	}
	ownerID := "bhg-owner:" + strings.Repeat("a", 64)
	otherOwnerID := "bhg-owner:" + strings.Repeat("b", 64)
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	evaluator, err := authority.NewWatchWakeGrantEvaluatorWithStore(ownerID, repository, clock)
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithStore() error = %v, want nil", err)
	}
	eventID := "watch-event:" + strings.Repeat("1", 64)
	digest := strings.Repeat("2", 64)
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("Grant(exact event) error = %v, want nil", err)
	}
	expiringGrantID, err := evaluator.Grant(ownerID, "watch-event:"+strings.Repeat("3", 64), strings.Repeat("4", 64))
	if err != nil {
		t.Fatalf("Grant(expiring event) error = %v, want nil", err)
	}
	revokedEventID := "watch-event:" + strings.Repeat("5", 64)
	revokedDigest := strings.Repeat("6", 64)
	revokedGrantID, err := evaluator.Grant(ownerID, revokedEventID, revokedDigest)
	if err != nil {
		t.Fatalf("Grant(revoked event) error = %v, want nil", err)
	}
	if _, err := evaluator.Grant(otherOwnerID, eventID, digest); !errors.Is(err, authority.ErrWatchWakeGrantOwnerMismatch) {
		t.Fatalf("Grant(other owner) error = %v, want owner mismatch", err)
	}
	if err := evaluator.Revoke(otherOwnerID, grantID); !errors.Is(err, authority.ErrWatchWakeGrantOwnerMismatch) {
		t.Fatalf("Revoke(other owner) error = %v, want owner mismatch", err)
	}
	if err := evaluator.Revoke(ownerID, revokedGrantID); err != nil {
		t.Fatalf("Revoke(exact owner) error = %v, want nil", err)
	}

	callbackCalls := 0
	for range 3 {
		if err := evaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error {
			callbackCalls++
			return nil
		}); err != nil {
			t.Fatalf("WithActiveWatchWakeGrant(exact replay before reopen) error = %v, want nil", err)
		}
	}
	if callbackCalls != 3 {
		t.Fatalf("exact callback count before reopen = %d, want 3", callbackCalls)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Store.Close(before reopen) error = %v, want nil", err)
	}

	reopened := openSyntheticStore(t, openTestDatabase(t, path))
	reopenedRepository, err := NewWatchOutboxRepository(reopened)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository(after reopen) error = %v, want nil", err)
	}
	reopenedEvaluator, err := authority.NewWatchWakeGrantEvaluatorWithStore(ownerID, reopenedRepository, clock)
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithStore(after reopen) error = %v, want nil", err)
	}
	if err := reopenedEvaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); err != nil {
		t.Fatalf("WithActiveWatchWakeGrant(exact replay after reopen) error = %v, want nil", err)
	}
	if callbackCalls != 4 {
		t.Fatalf("exact callback count after reopen = %d, want 4", callbackCalls)
	}
	if err := reopenedEvaluator.WithActiveWatchWakeGrant(ctx, grantID, "watch-event:"+strings.Repeat("7", 64), digest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrEventConflict) {
		t.Fatalf("WithActiveWatchWakeGrant(changed event after reopen) error = %v, want denied event conflict", err)
	}
	if err := reopenedEvaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, strings.Repeat("8", 64), func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrEventConflict) {
		t.Fatalf("WithActiveWatchWakeGrant(changed digest after reopen) error = %v, want denied event conflict", err)
	}
	if err := reopenedEvaluator.WithActiveWatchWakeGrant(ctx, revokedGrantID, revokedEventID, revokedDigest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrGrantRevoked) {
		t.Fatalf("WithActiveWatchWakeGrant(revoked after reopen) error = %v, want denied revoked", err)
	}
	if err := reopenedEvaluator.Revoke(ownerID, revokedGrantID); err != nil {
		t.Fatalf("Revoke(exact revoked replay after reopen) error = %v, want nil", err)
	}
	otherEvaluator, err := authority.NewWatchWakeGrantEvaluatorWithStore(otherOwnerID, reopenedRepository, clock)
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithStore(other owner) error = %v, want nil", err)
	}
	if err := otherEvaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, authority.ErrWatchWakeGrantOwnerMismatch) {
		t.Fatalf("WithActiveWatchWakeGrant(other owner after reopen) error = %v, want denied owner mismatch", err)
	}
	if err := otherEvaluator.Revoke(otherOwnerID, grantID); !errors.Is(err, authority.ErrWatchWakeGrantOwnerMismatch) {
		t.Fatalf("Revoke(other owner after reopen) error = %v, want owner mismatch", err)
	}

	now = now.Add(authority.WatchWakeGrantLifetime)
	if err := reopenedEvaluator.WithActiveWatchWakeGrant(ctx, expiringGrantID, "watch-event:"+strings.Repeat("3", 64), strings.Repeat("4", 64), func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrGrantExpired) {
		t.Fatalf("WithActiveWatchWakeGrant(expired after reopen) error = %v, want denied expiry", err)
	}
	if callbackCalls != 4 {
		t.Errorf("callback count after mismatched, revoked, cross-owner, and expired checks = %d, want unchanged at 4", callbackCalls)
	}
}

func TestWatchWakeGrantRepositoryFailsClosedForMissingAndCorruptRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "watch-wake-grants-corrupt.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	repository, err := NewWatchOutboxRepository(store)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository() error = %v, want nil", err)
	}
	ownerID := "bhg-owner:" + strings.Repeat("a", 64)
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	evaluator, err := authority.NewWatchWakeGrantEvaluatorWithStore(ownerID, repository, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithStore() error = %v, want nil", err)
	}
	missingEventID := "watch-event:" + strings.Repeat("1", 64)
	missingDigest := strings.Repeat("2", 64)
	missingGrantID, err := evaluator.Grant(ownerID, missingEventID, missingDigest)
	if err != nil {
		t.Fatalf("Grant(missing row) error = %v, want nil", err)
	}
	if _, err := store.conn.ExecContext(ctx, `DELETE FROM bhg_private_personal_watch_wake_grants WHERE grant_id = ?`, missingGrantID); err != nil {
		t.Fatalf("delete synthetic grant row: %v", err)
	}
	callbackCalls := 0
	if err := evaluator.WithActiveWatchWakeGrant(ctx, missingGrantID, missingEventID, missingDigest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, authority.ErrWatchWakeGrantNotFound) {
		t.Fatalf("WithActiveWatchWakeGrant(missing row) error = %v, want denied not found", err)
	}

	corruptEventID := "watch-event:" + strings.Repeat("3", 64)
	corruptDigest := strings.Repeat("4", 64)
	corruptGrantID, err := evaluator.Grant(ownerID, corruptEventID, corruptDigest)
	if err != nil {
		t.Fatalf("Grant(corrupt row) error = %v, want nil", err)
	}
	for _, statement := range []string{
		`DROP TABLE bhg_private_personal_watch_wake_grants`,
		`CREATE TABLE bhg_private_personal_watch_wake_grants (grant_id TEXT, owner_id TEXT, event_id TEXT, content_sha256 TEXT, expires_at_utc TEXT, revoked INTEGER)`,
	} {
		if _, err := store.conn.ExecContext(ctx, statement); err != nil {
			t.Fatalf("replace synthetic grant table with permissive schema: %v", err)
		}
	}
	expiresAt := now.Add(authority.WatchWakeGrantLifetime).Format(time.RFC3339Nano)
	if _, err := store.conn.ExecContext(ctx, `INSERT INTO bhg_private_personal_watch_wake_grants (grant_id, owner_id, event_id, content_sha256, expires_at_utc, revoked) VALUES (?, ?, ?, ?, ?, 0)`, corruptGrantID, ownerID, corruptEventID, "malformed-digest", expiresAt); err != nil {
		t.Fatalf("insert malformed synthetic grant row: %v", err)
	}
	if err := evaluator.WithActiveWatchWakeGrant(ctx, corruptGrantID, corruptEventID, corruptDigest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrRepositoryCorrupt) {
		t.Fatalf("WithActiveWatchWakeGrant(corrupt row) error = %v, want denied repository corruption", err)
	}
	if callbackCalls != 0 {
		t.Errorf("callbacks for missing/corrupt grant rows = %d, want 0", callbackCalls)
	}
}

func TestWatchWakeGrantRepositoryRejectsOversizedStoredOwner(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "watch-wake-grants-oversized.db")))
	repository, err := NewWatchOutboxRepository(store)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository() error = %v, want nil", err)
	}
	ownerID := "bhg-owner:" + strings.Repeat("a", 64)
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	evaluator, err := authority.NewWatchWakeGrantEvaluatorWithStore(ownerID, repository, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithStore() error = %v, want nil", err)
	}
	eventID := "watch-event:" + strings.Repeat("1", 64)
	digest := strings.Repeat("2", 64)
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("Grant() error = %v, want nil", err)
	}
	if _, err := store.conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatalf("enable synthetic constraint bypass: %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, `UPDATE bhg_private_personal_watch_wake_grants SET owner_id = ? WHERE grant_id = ?`, strings.Repeat("x", 1<<20), grantID); err != nil {
		t.Fatalf("write synthetic oversized owner: %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, `PRAGMA ignore_check_constraints = OFF`); err != nil {
		t.Fatalf("restore synthetic constraint checks: %v", err)
	}
	callbackCalls := 0
	if err := evaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrRepositoryCorrupt) {
		t.Fatalf("WithActiveWatchWakeGrant(oversized owner) error = %v, want denied repository corruption", err)
	}
	if callbackCalls != 0 {
		t.Errorf("callback calls for oversized persisted owner = %d, want zero", callbackCalls)
	}
}

func TestWatchWakeGrantRevokeWaitsForActivePersistedCallback(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "watch-wake-grants-revoke-race.db")))
	repository, err := NewWatchOutboxRepository(store)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository() error = %v, want nil", err)
	}
	ownerID := "bhg-owner:" + strings.Repeat("a", 64)
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	evaluator, err := authority.NewWatchWakeGrantEvaluatorWithStore(ownerID, repository, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithStore() error = %v, want nil", err)
	}
	eventID := "watch-event:" + strings.Repeat("1", 64)
	digest := strings.Repeat("2", 64)
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("Grant() error = %v, want nil", err)
	}
	callbackStarted := make(chan struct{})
	callbackRelease := make(chan struct{})
	verifyDone := make(chan error, 1)
	go func() {
		verifyDone <- evaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error {
			close(callbackStarted)
			<-callbackRelease
			return nil
		})
	}()
	select {
	case <-callbackStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("persisted authorization callback did not start")
	}

	revokeStarted := make(chan struct{})
	revokeDone := make(chan error, 1)
	go func() {
		close(revokeStarted)
		revokeDone <- evaluator.Revoke(ownerID, grantID)
	}()
	<-revokeStarted
	select {
	case err := <-revokeDone:
		t.Fatalf("Revoke returned while persisted delivery callback was active: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(callbackRelease)
	if err := <-verifyDone; err != nil {
		t.Errorf("WithActiveWatchWakeGrant(active callback) error = %v, want nil", err)
	}
	if err := <-revokeDone; err != nil {
		t.Errorf("Revoke(after callback) error = %v, want nil", err)
	}
	if err := evaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error { return nil }); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrGrantRevoked) {
		t.Errorf("WithActiveWatchWakeGrant(after persisted revoke) error = %v, want denied revoked", err)
	}
}

func TestWatchWakeGrantPreservesCallbackFailureAndAllowsExactRetry(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "watch-wake-grants-callback-failure.db")))
	repository, err := NewWatchOutboxRepository(store)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository() error = %v, want nil", err)
	}
	ownerID := "bhg-owner:" + strings.Repeat("a", 64)
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	evaluator, err := authority.NewWatchWakeGrantEvaluatorWithStore(ownerID, repository, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithStore() error = %v, want nil", err)
	}
	eventID := "watch-event:" + strings.Repeat("1", 64)
	digest := strings.Repeat("2", 64)
	grantID, err := evaluator.Grant(ownerID, eventID, digest)
	if err != nil {
		t.Fatalf("Grant() error = %v, want nil", err)
	}
	callbackCalls := 0
	if err := evaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error {
		callbackCalls++
		return outbox.ErrEventConflict
	}); !errors.Is(err, outbox.ErrEventConflict) || errors.Is(err, outbox.ErrGrantDenied) {
		t.Fatalf("WithActiveWatchWakeGrant(failing callback) error = %v, want original event conflict without grant denial", err)
	}
	if err := evaluator.WithActiveWatchWakeGrant(ctx, grantID, eventID, digest, func() error {
		callbackCalls++
		return nil
	}); err != nil {
		t.Fatalf("WithActiveWatchWakeGrant(exact retry) error = %v, want nil", err)
	}
	if callbackCalls != 2 {
		t.Errorf("callback calls after persisted exact retry = %d, want two", callbackCalls)
	}
}

func TestWatchWakeGrantMigrationAdvancesIndependentVersionMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "watch-wake-grants-migration.db")
	db := openTestDatabase(t, path)
	for _, statement := range []string{
		`CREATE TABLE bhg_private_personal_meta (singleton INTEGER PRIMARY KEY CHECK (singleton = 1), schema_version INTEGER NOT NULL, store_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK (revision >= 0))`,
		`CREATE TABLE bhg_private_personal_continuity (item_id TEXT PRIMARY KEY, kind TEXT NOT NULL, payload BLOB NOT NULL, updated_revision INTEGER NOT NULL CHECK (updated_revision > 0))`,
		`CREATE TABLE bhg_private_personal_credentials (owner_id TEXT NOT NULL, provider_id TEXT NOT NULL, account_fingerprint TEXT NOT NULL, purpose TEXT NOT NULL, secret BLOB NOT NULL, PRIMARY KEY (owner_id, provider_id, account_fingerprint, purpose))`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("create synthetic pre-Watch schema: %v", err)
		}
	}
	const storeID = "pp-11111111111111111111111111111111"
	if _, err := db.Exec(`INSERT INTO bhg_private_personal_meta(singleton, schema_version, store_id, revision) VALUES (1, 1, ?, 7)`, storeID); err != nil {
		t.Fatalf("seed synthetic pre-Watch metadata: %v", err)
	}
	store := openSyntheticStore(t, db)
	var version int
	if err := store.conn.QueryRowContext(context.Background(), `SELECT watch_wake_grants_schema_version FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&version); err != nil || version != watchWakeGrantsCurrentSchemaVersion {
		t.Fatalf("Watch wake grant marker = %d, error %v; want %d", version, err, watchWakeGrantsCurrentSchemaVersion)
	}
	var preservedStoreID string
	var revision int
	if err := store.conn.QueryRowContext(context.Background(), `SELECT store_id, revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&preservedStoreID, &revision); err != nil || preservedStoreID != storeID || revision != 7 {
		t.Fatalf("metadata after grant migration = (%q, %d), error %v; want preserved identity and revision", preservedStoreID, revision, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Store.Close(before unsupported marker reopen) error = %v, want nil", err)
	}
	corruptDB := openTestDatabase(t, path)
	if _, err := corruptDB.Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Fatalf("enable synthetic constraint bypass for unsupported marker: %v", err)
	}
	if _, err := corruptDB.Exec(`UPDATE bhg_private_personal_meta SET watch_wake_grants_schema_version = ? WHERE singleton = 1`, watchWakeGrantsCurrentSchemaVersion+1); err != nil {
		t.Fatalf("write unsupported synthetic migration marker: %v", err)
	}
	if _, err := corruptDB.Exec(`PRAGMA ignore_check_constraints = OFF`); err != nil {
		t.Fatalf("restore synthetic constraint checks: %v", err)
	}
	if _, err := openStore(context.Background(), corruptDB, engineInfo{}, true); !errors.Is(err, ErrCorruptStore) {
		t.Errorf("openStore(unsupported grant marker) error = %v, want ErrCorruptStore", err)
	}
}

func TestWatchWakeGrantMigrationFailsClosedWhenVersionedTableIsMissing(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "watch-wake-grants-missing.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	if _, err := store.conn.ExecContext(ctx, `DROP TABLE bhg_private_personal_watch_wake_grants`); err != nil {
		t.Fatalf("drop synthetic grant table: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Store.Close(before missing-schema reopen) error = %v, want nil", err)
	}
	if _, err := openStore(ctx, openTestDatabase(t, path), engineInfo{}, true); !errors.Is(err, ErrCorruptStore) {
		t.Fatalf("openStore(after versioned grant table removal) error = %v, want ErrCorruptStore", err)
	}
}
