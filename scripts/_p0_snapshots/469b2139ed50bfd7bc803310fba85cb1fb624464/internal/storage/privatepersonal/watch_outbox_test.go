package privatepersonal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
)

func TestWatchOutboxDeduplicatesExactReplayAndConflictsOnChangedBinding(t *testing.T) {
	t.Parallel()
	fixture := newWatchOutboxFixture(t)
	change := validWatchOutboxTestChange()
	grantID := watchOutboxTestGrantID("exact")
	fixture.grants.allow(grantID, change)

	first, duplicate, err := fixture.outbox.Enqueue(context.Background(), grantID, change)
	if err != nil || duplicate || first.Status != outbox.StatusPending {
		t.Fatalf("Outbox.Enqueue(first event) = (%+v, %t, %v), want pending nonduplicate event", first, duplicate, err)
	}
	second, duplicate, err := fixture.outbox.Enqueue(context.Background(), grantID, change)
	if err != nil || !duplicate || second.EventID != first.EventID || second.ContentSHA256 != first.ContentSHA256 || !second.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("Outbox.Enqueue(exact replay) = (%+v, %t, %v), want original event marked duplicate", second, duplicate, err)
	}

	changed := change
	changed.BaselineSHA256 = strings.Repeat("c", 64)
	changedGrant := watchOutboxTestGrantID("changed-content")
	fixture.grants.allow(changedGrant, changed)
	if _, _, err := fixture.outbox.Enqueue(context.Background(), changedGrant, changed); !errors.Is(err, outbox.ErrEventConflict) {
		t.Errorf("Outbox.Enqueue(changed digest under same event ID) error = %v, want ErrEventConflict", err)
	}
	otherGrant := watchOutboxTestGrantID("changed-grant")
	fixture.grants.allow(otherGrant, change)
	if _, _, err := fixture.outbox.Enqueue(context.Background(), otherGrant, change); !errors.Is(err, outbox.ErrEventConflict) {
		t.Errorf("Outbox.Enqueue(changed grant under same event ID) error = %v, want ErrEventConflict", err)
	}
	pending, err := fixture.repository.Pending(context.Background(), outbox.MaxDeliveryBatch)
	if err != nil || len(pending) != 1 || pending[0].GrantID != grantID || pending[0].ContentSHA256 != first.ContentSHA256 {
		t.Errorf("Repository.Pending(after replay conflicts) = (%+v, %v), want the original single event", pending, err)
	}
}

func TestWatchOutboxPersistsPendingReplayAndIdempotentReceiptAcrossReopen(t *testing.T) {
	t.Parallel()
	fixture := newWatchOutboxFixture(t)
	change := validWatchOutboxTestChange()
	grantID := watchOutboxTestGrantID("reopen")
	fixture.grants.allow(grantID, change)
	record, _, err := fixture.outbox.Enqueue(context.Background(), grantID, change)
	if err != nil {
		t.Fatalf("Outbox.Enqueue(before reopen) error = %v, want nil", err)
	}
	if err := fixture.store.Close(); err != nil {
		t.Fatalf("Store.Close(before reopen) error = %v, want nil", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, fixture.path))
	reopenedRepository, err := NewWatchOutboxRepository(reopenedStore)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository(after reopen) error = %v, want nil", err)
	}
	reopenedOutbox, err := outbox.NewWithClock(reopenedRepository, fixture.grants, func() time.Time { return fixture.now })
	if err != nil {
		t.Fatalf("outbox.NewWithClock(after reopen) error = %v, want nil", err)
	}
	pending, err := reopenedRepository.Pending(context.Background(), outbox.MaxDeliveryBatch)
	if err != nil || len(pending) != 1 || pending[0].EventID != record.EventID || pending[0].Change != change {
		t.Fatalf("Repository.Pending(after reopen) = (%+v, %v), want the exact pending reference", pending, err)
	}

	sink := newWatchOutboxTestSink()
	results, err := reopenedOutbox.DeliverPending(context.Background(), sink, outbox.MaxDeliveryBatch)
	if err != nil || len(results) != 1 || results[0].OutboxEventID != record.EventID || results[0].Duplicate {
		t.Fatalf("Outbox.DeliverPending(after reopen) = (%+v, %v), want one fresh delivery", results, err)
	}
	if sink.callCount() != 1 {
		t.Errorf("WakeSink calls after reopen = %d, want 1", sink.callCount())
	}
	if pending, err := reopenedRepository.Pending(context.Background(), outbox.MaxDeliveryBatch); err != nil || len(pending) != 0 {
		t.Errorf("Repository.Pending(after receipt) = (%+v, %v), want empty", pending, err)
	}

	stored, err := reopenedRepository.readByEventID(context.Background(), record.EventID)
	if err != nil || stored.Status != outbox.StatusDelivered || stored.DeliveredAt == nil {
		t.Fatalf("Repository.readByEventID(delivered event) = (%+v, %v), want durable receipt", stored, err)
	}
	originalDeliveredAt := *stored.DeliveredAt
	receipt := outbox.WakeDelivery{WakeEventID: stored.WakeEventID, WakePayloadSHA256: stored.WakePayloadSHA256}
	replayed, err := reopenedRepository.MarkDelivered(context.Background(), stored.EventID, stored.ContentSHA256, receipt, fixture.now.Add(time.Hour))
	if err != nil || replayed.Status != outbox.StatusDelivered || replayed.DeliveredAt == nil || !replayed.DeliveredAt.Equal(originalDeliveredAt) {
		t.Errorf("Repository.MarkDelivered(exact receipt replay) = (%+v, %v), want unchanged stored receipt", replayed, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Errorf("Store.Close(after replay) error = %v, want nil", err)
	}

	finalStore := openSyntheticStore(t, openTestDatabase(t, fixture.path))
	finalRepository, err := NewWatchOutboxRepository(finalStore)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository(after delivered reopen) error = %v, want nil", err)
	}
	finalRecord, err := finalRepository.readByEventID(context.Background(), record.EventID)
	if err != nil || finalRecord.Status != outbox.StatusDelivered || finalRecord.WakeEventID != stored.WakeEventID {
		t.Errorf("Repository.readByEventID(after delivered reopen) = (%+v, %v), want the same durable receipt", finalRecord, err)
	}
}

func TestWatchOutboxRejectsRevokedGrantBeforeWakeDelivery(t *testing.T) {
	t.Parallel()
	fixture := newWatchOutboxFixture(t)
	change := validWatchOutboxTestChange()
	grantID := watchOutboxTestGrantID("revoked")
	fixture.grants.allow(grantID, change)
	if _, _, err := fixture.outbox.Enqueue(context.Background(), grantID, change); err != nil {
		t.Fatalf("Outbox.Enqueue(active grant) error = %v, want nil", err)
	}
	fixture.grants.revoke(grantID)

	sink := newWatchOutboxTestSink()
	if _, err := fixture.outbox.DeliverPending(context.Background(), sink, outbox.MaxDeliveryBatch); !errors.Is(err, outbox.ErrGrantDenied) || !errors.Is(err, outbox.ErrGrantRevoked) {
		t.Errorf("Outbox.DeliverPending(revoked grant) error = %v, want ErrGrantDenied and ErrGrantRevoked", err)
	}
	if sink.callCount() != 0 {
		t.Errorf("WakeSink calls after revoked grant = %d, want 0", sink.callCount())
	}
	pending, err := fixture.repository.Pending(context.Background(), outbox.MaxDeliveryBatch)
	if err != nil || len(pending) != 1 || pending[0].Status != outbox.StatusPending {
		t.Errorf("Repository.Pending(after revoked grant) = (%+v, %v), want blocked event retained", pending, err)
	}
}

func TestWatchOutboxRejectsMalformedAndOversizedStoredRows(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value string
	}{
		{name: "malformed opaque identifier", field: "current_source_id", value: "src_" + strings.Repeat("z", 32)},
		{name: "oversized opaque identifier", field: "current_source_id", value: strings.Repeat("x", 1<<20)},
		{name: "malformed timestamp", field: "created_at_utc", value: "not-a-time"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := newWatchOutboxFixture(t)
			change := validWatchOutboxTestChange()
			grantID := watchOutboxTestGrantID(test.name)
			fixture.grants.allow(grantID, change)
			record, _, err := fixture.outbox.Enqueue(context.Background(), grantID, change)
			if err != nil {
				t.Fatalf("Outbox.Enqueue(before corruption) error = %v, want nil", err)
			}
			if _, err := fixture.store.conn.ExecContext(context.Background(), `PRAGMA ignore_check_constraints = ON`); err != nil {
				t.Fatalf("enable synthetic constraint bypass for corruption fixture: %v", err)
			}
			if _, err := fixture.store.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_watch_outbox SET `+test.field+` = ? WHERE event_id = ?`, test.value, record.EventID); err != nil {
				t.Fatalf("write synthetic corrupt record: %v", err)
			}
			if _, err := fixture.store.conn.ExecContext(context.Background(), `PRAGMA ignore_check_constraints = OFF`); err != nil {
				t.Fatalf("restore synthetic constraint checks: %v", err)
			}
			if _, err := fixture.repository.Pending(context.Background(), outbox.MaxDeliveryBatch); !errors.Is(err, outbox.ErrRepositoryCorrupt) {
				t.Errorf("Repository.Pending(after %s) error = %v, want ErrRepositoryCorrupt", test.name, err)
			}
		})
	}
}

func TestWatchOutboxBoundsPendingReadsAndRejectsMalformedInputs(t *testing.T) {
	t.Parallel()
	fixture := newWatchOutboxFixture(t)
	for index := range 3 {
		change := validWatchOutboxTestChange()
		change.WatchID = fmt.Sprintf("watch-%032x", index+1)
		change.CurrentVersionID = fmt.Sprintf("version-%032x", index+10)
		change.CurrentSourceID = fmt.Sprintf("src_%032x", index+10)
		change.CurrentSHA256 = fmt.Sprintf("%064x", index+10)
		grantID := watchOutboxTestGrantID(fmt.Sprintf("batch-%d", index))
		fixture.grants.allow(grantID, change)
		if _, _, err := fixture.outbox.Enqueue(context.Background(), grantID, change); err != nil {
			t.Fatalf("Outbox.Enqueue(batch event %d) error = %v, want nil", index, err)
		}
	}
	pending, err := fixture.repository.Pending(context.Background(), 2)
	if err != nil || len(pending) != 2 {
		t.Errorf("Repository.Pending(limit=2) = (%d events, %v), want at most two events", len(pending), err)
	}
	for _, limit := range []int{0, outbox.MaxDeliveryBatch + 1} {
		if _, err := fixture.repository.Pending(context.Background(), limit); !errors.Is(err, outbox.ErrInvalidBatchLimit) {
			t.Errorf("Repository.Pending(limit=%d) error = %v, want ErrInvalidBatchLimit", limit, err)
		}
	}
	malformed := outbox.Event{EventID: "watch-event:invalid"}
	if _, _, err := fixture.repository.Enqueue(context.Background(), malformed); !errors.Is(err, outbox.ErrInvalidEvent) {
		t.Errorf("Repository.Enqueue(malformed event) error = %v, want ErrInvalidEvent", err)
	}
}

func TestWatchOutboxMigratesExistingSchemaAndFailsClosedWhenOutboxTableIsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "watch-outbox-migration.db")
	db := openTestDatabase(t, path)
	for _, statement := range []string{
		`CREATE TABLE bhg_private_personal_meta (singleton INTEGER PRIMARY KEY CHECK (singleton = 1), schema_version INTEGER NOT NULL, store_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK (revision >= 0))`,
		`CREATE TABLE bhg_private_personal_continuity (item_id TEXT PRIMARY KEY, kind TEXT NOT NULL, payload BLOB NOT NULL, updated_revision INTEGER NOT NULL CHECK (updated_revision > 0))`,
		`CREATE TABLE bhg_private_personal_credentials (owner_id TEXT NOT NULL, provider_id TEXT NOT NULL, account_fingerprint TEXT NOT NULL, purpose TEXT NOT NULL, secret BLOB NOT NULL, PRIMARY KEY (owner_id, provider_id, account_fingerprint, purpose))`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("create synthetic version-1 private-store schema: %v", err)
		}
	}
	const storeID = "pp-11111111111111111111111111111111"
	if _, err := db.Exec(`INSERT INTO bhg_private_personal_meta(singleton, schema_version, store_id, revision) VALUES (1, 1, ?, 7)`, storeID); err != nil {
		t.Fatalf("seed synthetic version-1 private-store metadata: %v", err)
	}
	store := openSyntheticStore(t, db)
	var markerVersion int
	if err := store.conn.QueryRowContext(context.Background(), `SELECT watch_outbox_schema_version FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&markerVersion); err != nil || markerVersion != watchOutboxCurrentSchemaVersion {
		t.Fatalf("watch outbox migration marker = %d, error %v; want %d", markerVersion, err, watchOutboxCurrentSchemaVersion)
	}
	var preservedStoreID string
	var preservedRevision int
	if err := store.conn.QueryRowContext(context.Background(), `SELECT store_id, revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&preservedStoreID, &preservedRevision); err != nil || preservedStoreID != storeID || preservedRevision != 7 {
		t.Fatalf("private-store metadata after migration = (%q, %d), error %v; want preserved version-1 identity and revision", preservedStoreID, preservedRevision, err)
	}
	if _, err := store.conn.ExecContext(context.Background(), `DROP TABLE bhg_private_personal_watch_outbox`); err != nil {
		t.Fatalf("drop synthetic outbox table to model corruption: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Store.Close(before corruption reopen) error = %v, want nil", err)
	}
	corruptDB := openTestDatabase(t, path)
	if _, err := openStore(context.Background(), corruptDB, engineInfo{}, true); !errors.Is(err, ErrCorruptStore) {
		t.Errorf("openStore(after migrated outbox table removal) error = %v, want ErrCorruptStore", err)
	}
}

type watchOutboxFixture struct {
	path       string
	store      *store
	repository *WatchOutboxRepository
	grants     *watchOutboxGrantVerifier
	outbox     *outbox.Outbox
	now        time.Time
}

func newWatchOutboxFixture(t *testing.T) *watchOutboxFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "watch-outbox.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	repository, err := NewWatchOutboxRepository(store)
	if err != nil {
		t.Fatalf("NewWatchOutboxRepository(synthetic store) error = %v, want nil", err)
	}
	now := time.Date(2026, time.November, 4, 18, 0, 0, 123456789, time.UTC)
	grants := &watchOutboxGrantVerifier{now: func() time.Time { return now }, records: make(map[string]watchOutboxGrant)}
	queue, err := outbox.NewWithClock(repository, grants, func() time.Time { return now })
	if err != nil {
		t.Fatalf("outbox.NewWithClock(synthetic repository) error = %v, want nil", err)
	}
	return &watchOutboxFixture{path: path, store: store, repository: repository, grants: grants, outbox: queue, now: now}
}

func validWatchOutboxTestChange() outbox.WatchChange {
	return outbox.WatchChange{
		WatchID:           "watch-11111111111111111111111111111111",
		BaselineVersionID: "version-11111111111111111111111111111111",
		BaselineSourceID:  "src_11111111111111111111111111111111",
		BaselineSHA256:    strings.Repeat("a", 64),
		CurrentVersionID:  "version-22222222222222222222222222222222",
		CurrentSourceID:   "src_22222222222222222222222222222222",
		CurrentSHA256:     strings.Repeat("b", 64),
	}
}

func watchOutboxTestGrantID(label string) string {
	digest := sha256.Sum256([]byte(label))
	return "grant_" + hex.EncodeToString(digest[:16])
}

type watchOutboxGrant struct {
	eventID   string
	digest    string
	expiresAt time.Time
	revoked   bool
}

type watchOutboxGrantVerifier struct {
	mu      sync.Mutex
	now     func() time.Time
	records map[string]watchOutboxGrant
}

func (verifier *watchOutboxGrantVerifier) allow(grantID string, change outbox.WatchChange) {
	verifier.mu.Lock()
	eventID, digest := watchOutboxEventIdentity(change)
	verifier.records[grantID] = watchOutboxGrant{eventID: eventID, digest: digest, expiresAt: verifier.now().Add(time.Hour)}
	verifier.mu.Unlock()
}

func (verifier *watchOutboxGrantVerifier) revoke(grantID string) {
	verifier.mu.Lock()
	grant := verifier.records[grantID]
	grant.revoked = true
	verifier.records[grantID] = grant
	verifier.mu.Unlock()
}

func (verifier *watchOutboxGrantVerifier) WithActiveWatchWakeGrant(ctx context.Context, grantID, eventID, digest string, operation func() error) error {
	if ctx == nil {
		return outbox.ErrGrantDenied
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	verifier.mu.Lock()
	defer verifier.mu.Unlock()
	grant, ok := verifier.records[grantID]
	if !ok || grant.eventID != eventID || grant.digest != digest || operation == nil {
		return outbox.ErrGrantDenied
	}
	if grant.revoked {
		return outbox.ErrGrantRevoked
	}
	if !verifier.now().Before(grant.expiresAt) {
		return outbox.ErrGrantExpired
	}
	return operation()
}

type watchOutboxTestSink struct {
	mu    sync.Mutex
	calls int
	wakes map[string]outbox.WakeDelivery
}

func newWatchOutboxTestSink() *watchOutboxTestSink {
	return &watchOutboxTestSink{wakes: make(map[string]outbox.WakeDelivery)}
}

func (sink *watchOutboxTestSink) DeliverWatchChange(ctx context.Context, eventID, digest string, change outbox.WatchChange) (outbox.WakeDelivery, error) {
	if ctx == nil {
		return outbox.WakeDelivery{}, outbox.ErrWakeSinkUnavailable
	}
	if err := ctx.Err(); err != nil {
		return outbox.WakeDelivery{}, err
	}
	expectedID, expectedDigest := watchOutboxEventIdentity(change)
	if eventID != expectedID || digest != expectedDigest {
		return outbox.WakeDelivery{}, outbox.ErrEventConflict
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	sink.calls++
	if receipt, ok := sink.wakes[eventID]; ok {
		if receipt.WakePayloadSHA256 != digest {
			return outbox.WakeDelivery{}, outbox.ErrEventConflict
		}
		receipt.Duplicate = true
		return receipt, nil
	}
	identity := sha256.Sum256([]byte(eventID + "\n" + digest))
	receipt := outbox.WakeDelivery{WakeEventID: "evt_" + hex.EncodeToString(identity[:16]), WakePayloadSHA256: digest}
	sink.wakes[eventID] = receipt
	return receipt, nil
}

func (sink *watchOutboxTestSink) callCount() int {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	return sink.calls
}

var _ outbox.GrantVerifier = (*watchOutboxGrantVerifier)(nil)
var _ outbox.WakeSink = (*watchOutboxTestSink)(nil)

type watchOutboxStoreWrapper struct {
	Store
}

func (wrapper *watchOutboxStoreWrapper) WatchOutboxRepository() (*WatchOutboxRepository, error) {
	if wrapper == nil || wrapper.Store == nil {
		return nil, ErrUnavailable
	}
	return NewWatchOutboxRepository(wrapper.Store)
}

func TestNewWatchOutboxRepositoryUsesUnderlyingStoreProvider(t *testing.T) {
	t.Parallel()
	fixture := newWatchOutboxFixture(t)
	wrapped := &watchOutboxStoreWrapper{Store: fixture.store}
	repository, err := NewWatchOutboxRepository(wrapped)
	if err != nil || repository == nil {
		t.Fatalf("NewWatchOutboxRepository(managed store wrapper) = (%p, %v), want a repository from its underlying store", repository, err)
	}
	if pending, err := repository.Pending(context.Background(), outbox.MaxDeliveryBatch); err != nil || len(pending) != 0 {
		t.Fatalf("Pending() through managed store wrapper = (%+v, %v), want empty", pending, err)
	}
}

var _ WatchOutboxRepositoryProvider = (*watchOutboxStoreWrapper)(nil)

func TestNewWatchOutboxRepositoryRejectsNonPrivateStore(t *testing.T) {
	t.Parallel()
	if _, err := NewWatchOutboxRepository(nil); !errors.Is(err, outbox.ErrRepositoryUnavailable) {
		t.Errorf("NewWatchOutboxRepository(nil) error = %v, want ErrRepositoryUnavailable", err)
	}
}

func TestWatchOutboxRejectsOversizedInputWithoutPersistingIt(t *testing.T) {
	t.Parallel()
	fixture := newWatchOutboxFixture(t)
	change := validWatchOutboxTestChange()
	change.WatchID = "watch-" + strings.Repeat("a", 64)
	grantID := watchOutboxTestGrantID("oversized-input")
	fixture.grants.allow(grantID, change)
	if _, _, err := fixture.outbox.Enqueue(context.Background(), grantID, change); !errors.Is(err, outbox.ErrInvalidEvent) {
		t.Errorf("Outbox.Enqueue(oversized Watch ID) error = %v, want ErrInvalidEvent", err)
	}
	pending, err := fixture.repository.Pending(context.Background(), outbox.MaxDeliveryBatch)
	if err != nil || len(pending) != 0 {
		t.Errorf("Repository.Pending(after oversized input) = (%+v, %v), want empty", pending, err)
	}
}
