//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestWatchRegistryRepositoryRetainsExactSyntheticF20ReferencesAcrossPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-watch-registry.sqlcipher")
	key := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	store, connector := openWatchRegistrySQLCipherStore(t, ctx, databasePath, key, false)
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, RequiredSQLCipherVersion) {
		t.Fatalf("Status()=(%+v,%v); want pinned SQLCipher %s and synthetic-only/unqualified retention", status, err, RequiredSQLCipherVersion)
	}
	repository, err := NewWatchRegistryRepository(store)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := watch.OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatal(err)
	}
	baseline := privateWatchSnapshot("src_sqlcipher_baseline", strings.Repeat("1", 64), "synthetic-sqlcipher-private-name.txt", 31)
	entry, created, err := registry.Register(ctx, "Synthetic SQLCipher watch", baseline)
	if err != nil || !created {
		t.Fatalf("Register()=(%+v,%t,%v); want new synthetic Watch", entry, created, err)
	}
	comparison := privateWatchSnapshot("src_sqlcipher_amended", strings.Repeat("2", 64), "synthetic-sqlcipher-private-name-2.txt", 47)
	impact := privateWatchImpactReferences(baseline, comparison)
	updated, added, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, comparison, &impact)
	if err != nil || !added || updated.LastClassification != watch.ClassificationChanged || len(updated.Changes) != 1 {
		t.Fatalf("ClassifySource()=(%+v,%t,%v); want exact changed checkpoint", updated, added, err)
	}
	var encryptedStorePayload []byte
	if err := repository.store.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_watch_registry WHERE singleton = 1`).Scan(&encryptedStorePayload); err != nil {
		t.Fatalf("read decrypted checkpoint from keyed SQLCipher connection: %v", err)
	}
	for _, excluded := range []string{
		"synthetic-sqlcipher-private-name.txt", "private-contact@example.test", "SYNTHETIC quoted excerpt marker",
		`"filename"`, `"body"`, `"contact"`, `"excerpt"`,
	} {
		if bytes.Contains(encryptedStorePayload, []byte(excluded)) {
			t.Errorf("Watch checkpoint contains excluded personal/source value %q", excluded)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close(before reopen): %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before reopen): %v", err)
	}

	reopenedStore, reopenedConnector := openWatchRegistrySQLCipherStore(t, ctx, databasePath, key, true)
	reopenedRepository, err := NewWatchRegistryRepository(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := watch.OpenRepositoryRegistry(ctx, reopenedRepository)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.Get(ctx, updated.ID)
	if err != nil || recovered.Revision != updated.Revision || recovered.Retention != watch.RegistryRetentionLabel ||
		recovered.CurrentVersion != 2 || len(recovered.Changes) != 1 || recovered.Changes[0].ImpactReferences == nil ||
		!reflect.DeepEqual(*recovered.Changes[0].ImpactReferences, impact) ||
		recovered.Versions[0].SHA256 != baseline.SHA256 || recovered.Versions[1].SHA256 != comparison.SHA256 {
		t.Fatalf("Get(after SQLCipher reopen)=(%+v,%v); want exact F20 references, digests, and unqualified retention", recovered, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("Close(after reopen): %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after reopen): %v", err)
	}
}

func TestWatchSourceChangeCursorAndWakeReceiptReplayAcrossPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-watch-wake.sqlcipher")
	key := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	now := time.Date(2026, time.November, 6, 17, 30, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	store, connector := openWatchRegistrySQLCipherStore(t, ctx, databasePath, key, false)
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, RequiredSQLCipherVersion) {
		t.Fatalf("Status()=(%+v,%v); want pinned SQLCipher %s and synthetic-only/unqualified retention", status, err, RequiredSQLCipherVersion)
	}
	registryRepository, err := NewWatchRegistryRepository(store)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := watch.OpenRepositoryRegistry(ctx, registryRepository)
	if err != nil {
		t.Fatal(err)
	}
	const privateMarker = "synthetic-watch-private-source-name.txt"
	baseline := privateWatchSnapshot("src_11111111111111111111111111111111", strings.Repeat("1", 64), privateMarker, 31)
	entry, created, err := registry.Register(ctx, "synthetic SQLCipher watch", baseline)
	if err != nil || !created {
		t.Fatalf("Register()=(%+v,%t,%v); want new synthetic Watch", entry, created, err)
	}
	comparison := privateWatchSnapshot("src_22222222222222222222222222222222", strings.Repeat("2", 64), "synthetic-watch-private-source-name-2.txt", 47)
	impact := privateWatchImpactReferences(baseline, comparison)
	classified, added, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, comparison, &impact)
	if err != nil || !added || classified.CurrentVersion != 2 || classified.LastClassification != watch.ClassificationChanged || len(classified.Changes) != 1 {
		t.Fatalf("ClassifySource()=(%+v,%t,%v); want one changed observation", classified, added, err)
	}
	change := outbox.WatchChange{
		WatchID:           classified.ID,
		BaselineVersionID: classified.Versions[0].VersionID, BaselineSourceID: classified.Versions[0].SourceID,
		BaselineSHA256:   classified.Versions[0].SHA256,
		CurrentVersionID: classified.Versions[1].VersionID, CurrentSourceID: classified.Versions[1].SourceID,
		CurrentSHA256: classified.Versions[1].SHA256,
	}
	eventID, contentDigest, err := outbox.WatchChangeIdentity(change)
	if err != nil {
		t.Fatalf("WatchChangeIdentity() error = %v; want exact redacted source-change identity", err)
	}
	ownerID := "bhg-owner:" + strings.Repeat("a", 64)
	outboxRepository, err := NewWatchOutboxRepository(store)
	if err != nil {
		t.Fatal(err)
	}
	grants, err := authority.NewWatchWakeGrantEvaluatorWithStore(ownerID, outboxRepository, clock)
	if err != nil {
		t.Fatalf("NewWatchWakeGrantEvaluatorWithStore() error = %v", err)
	}
	grantID, err := grants.Grant(ownerID, eventID, contentDigest)
	if err != nil {
		t.Fatalf("Grant(exact synthetic change) error = %v", err)
	}
	queue, err := outbox.NewWithClock(outboxRepository, grants, clock)
	if err != nil {
		t.Fatalf("outbox.NewWithClock() error = %v", err)
	}
	queued, duplicate, err := queue.Enqueue(ctx, grantID, change)
	if err != nil || duplicate || queued.Status != outbox.StatusPending || queued.EventID != eventID || queued.ContentSHA256 != contentDigest {
		t.Fatalf("Enqueue(before reopen)=(%+v,%t,%v); want one pending event bound to the classified versions", queued, duplicate, err)
	}
	encodedQueued, err := json.Marshal(queued)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encodedQueued, []byte(privateMarker)) {
		t.Fatalf("serialized outbox event contains source filename marker %q", privateMarker)
	}
	var storedCheckpoint []byte
	if err := registryRepository.store.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_watch_registry WHERE singleton = 1`).Scan(&storedCheckpoint); err != nil {
		t.Fatalf("read keyed Watch checkpoint: %v", err)
	}
	if bytes.Contains(storedCheckpoint, []byte(privateMarker)) {
		t.Fatalf("stored Watch checkpoint contains source filename marker %q", privateMarker)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Store.Close(before reopen): %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before reopen): %v", err)
	}

	reopenedStore, reopenedConnector := openWatchRegistrySQLCipherStore(t, ctx, databasePath, key, true)
	reopenedRegistryRepository, err := NewWatchRegistryRepository(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	reopenedRegistry, err := watch.OpenRepositoryRegistry(ctx, reopenedRegistryRepository)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopenedRegistry.Get(ctx, classified.ID)
	if err != nil || recovered.Revision != classified.Revision || recovered.CurrentVersion != 2 ||
		recovered.LastClassification != watch.ClassificationChanged || len(recovered.Changes) != 1 ||
		recovered.Changes[0].Comparison.SourceID != comparison.SourceID || recovered.Changes[0].Comparison.SHA256 != comparison.SHA256 ||
		recovered.Changes[0].ImpactReferences == nil || !reflect.DeepEqual(*recovered.Changes[0].ImpactReferences, impact) {
		t.Fatalf("Watch cursor/classification after SQLCipher reopen=(%+v,%v); want exact changed version and redacted impact references", recovered, err)
	}
	reopenedOutboxRepository, err := NewWatchOutboxRepository(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := reopenedOutboxRepository.Pending(ctx, outbox.MaxDeliveryBatch)
	if err != nil || len(pending) != 1 || pending[0].EventID != queued.EventID || pending[0].Change != change || pending[0].Status != outbox.StatusPending {
		t.Fatalf("Pending(after reopen)=(%+v,%v); want same one redacted source-change event", pending, err)
	}
	reopenedGrants, err := authority.NewWatchWakeGrantEvaluatorWithStore(ownerID, reopenedOutboxRepository, clock)
	if err != nil {
		t.Fatal(err)
	}
	reopenedQueue, err := outbox.NewWithClock(reopenedOutboxRepository, reopenedGrants, clock)
	if err != nil {
		t.Fatal(err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("event-triage", []string{outbox.KindWatchSourceChanged}); err != nil {
		t.Fatalf("SetAgentSubscriptions() error = %v", err)
	}
	sink, err := outbox.NewWakeCoordinatorSink(wakes)
	if err != nil {
		t.Fatalf("NewWakeCoordinatorSink() error = %v", err)
	}
	deliveries, err := reopenedQueue.DeliverPending(ctx, sink, outbox.MaxDeliveryBatch)
	if err != nil || len(deliveries) != 1 || deliveries[0].OutboxEventID != eventID || deliveries[0].Duplicate {
		t.Fatalf("DeliverPending(after reopen)=(%+v,%v); want exactly one queued wake reference", deliveries, err)
	}
	queuedOverview := wakes.Overview()
	if len(queuedOverview.Events) != 1 || len(queuedOverview.WakeRequests) != 1 || queuedOverview.Runtime != "not_configured" {
		t.Fatalf("wake overview after delivery=(%+v); want one pending reference wake and no execution runtime", queuedOverview)
	}
	if event := queuedOverview.Events[0]; event.Kind != outbox.KindWatchSourceChanged || event.Source != outbox.SourceLocalWatch ||
		!event.ReferenceOnly || event.ReferencedPayloadSHA256 != change.CurrentSHA256 {
		t.Fatalf("queued wake event=%+v; want redacted exact-digest Watch reference", event)
	}
	if _, err := wakes.WakeAnalysisPacket(queuedOverview.WakeRequests[0].ID); !errors.Is(err, agentcontext.ErrWakeAnalysisReferenceOnly) {
		t.Fatalf("WakeAnalysisPacket(reference-only wake) error = %v; want analysis denied for content-free Watch event", err)
	}
	encodedOverview, err := json.Marshal(queuedOverview)
	if err != nil || bytes.Contains(encodedOverview, []byte(privateMarker)) {
		t.Fatalf("wake overview serialization contains source marker or failed to encode: err=%v overview=%s", err, encodedOverview)
	}

	replayed, replayAdded, err := reopenedRegistry.ClassifySource(ctx, recovered.ID, recovered.Revision, comparison, &impact)
	if err != nil || replayAdded || replayed.Revision != recovered.Revision || len(replayed.Changes) != 1 {
		t.Fatalf("ClassifySource(exact replay)=(%+v,%t,%v); want no cursor/event advance", replayed, replayAdded, err)
	}
	replayedEvent, replayDuplicate, err := reopenedQueue.Enqueue(ctx, grantID, change)
	if err != nil || !replayDuplicate || replayedEvent.EventID != eventID || replayedEvent.Status != outbox.StatusDelivered {
		t.Fatalf("Enqueue(exact replay after reopen)=(%+v,%t,%v); want same delivered receipt", replayedEvent, replayDuplicate, err)
	}
	redeliveries, err := reopenedQueue.DeliverPending(ctx, sink, outbox.MaxDeliveryBatch)
	if err != nil || len(redeliveries) != 0 {
		t.Fatalf("DeliverPending(exact replay)=(%+v,%v); want no second wake", redeliveries, err)
	}
	finalOverview := wakes.Overview()
	if len(finalOverview.Events) != 1 || len(finalOverview.WakeRequests) != 1 || finalOverview.Runtime != "not_configured" {
		t.Fatalf("wake overview after exact replay=(%+v); want one queued wake, no duplicate, and no execution", finalOverview)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("Store.Close(after replay): %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after replay): %v", err)
	}
}

func openWatchRegistrySQLCipherStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("create SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := Open(ctx, StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("Open(synthetic-only SQLCipher store, existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return store, connector
}
