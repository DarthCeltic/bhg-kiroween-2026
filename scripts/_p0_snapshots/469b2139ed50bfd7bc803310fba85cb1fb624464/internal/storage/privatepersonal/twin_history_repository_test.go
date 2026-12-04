package privatepersonal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestProtectorTwinHistoryRepositorySurvivesReopenAndAppendsRetraction(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "twin-history.db")
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	status, err := firstStore.Status(ctx)
	if err != nil || status.RealDataImportAllowed {
		t.Fatalf("Store.Status() = %+v, %v; real-data import must remain disabled", status, err)
	}
	repository, err := NewProtectorTwinHistoryRepository(ctx, firstStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository() = %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil || initial.Revision != 0 || len(initial.Records) != 0 {
		t.Fatalf("Snapshot(initial) = %+v, %v; want empty revision zero", initial, err)
	}
	first := syntheticTwinHistoryRecordForTest("assertion-synthetic-1", 1)
	created, err := repository.Append(ctx, initial.StoreID, initial.Revision, first)
	if err != nil || created.Revision != 1 || len(created.Records) != 1 {
		t.Fatalf("Append(initial) = %+v, %v; want one record at revision 1", created, err)
	}
	replayed, err := repository.Append(ctx, created.StoreID, created.Revision, first)
	if err != nil || replayed.Revision != created.Revision || !reflect.DeepEqual(replayed, created) {
		t.Fatalf("Append(exact retry) = %+v, %v; want unchanged idempotent snapshot", replayed, err)
	}
	retracted := cloneProtectorTwinHistoryRecord(first)
	last := retracted.Events[len(retracted.Events)-1]
	retraction := ProtectorTwinHistoryEvent{
		Sequence: 4, Kind: "assertion.retracted", EntityType: "assertion", EntityID: retracted.AssertionID,
		OccurredAt:   time.Date(2026, time.November, 6, 16, 0, 0, 0, time.UTC),
		DetailSHA256: strings.Repeat("f", 64), PreviousHash: last.Hash,
	}
	retraction.Hash = twinHistoryEventDigest(retraction)
	retracted.Events = append(retracted.Events, retraction)
	updated, err := repository.Append(ctx, replayed.StoreID, replayed.Revision, retracted)
	if err != nil || updated.Revision != 2 || len(updated.Records[0].Events) != 4 {
		t.Fatalf("Append(exact retraction) = %+v, %v; want append-only event at revision 2", updated, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopenedStatus, err := reopenedStore.Status(ctx)
	if err != nil || reopenedStatus.RealDataImportAllowed {
		t.Fatalf("Store.Status(after reopen) = %+v, %v; real-data import must remain disabled", reopenedStatus, err)
	}
	reopenedRepository, err := NewProtectorTwinHistoryRepository(ctx, reopenedStore)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(reopened) = %v", err)
	}
	got, err := reopenedRepository.Snapshot(ctx)
	if err != nil || !reflect.DeepEqual(got, updated) {
		t.Fatalf("Snapshot(after reopen) = (%+v, %v), want exact snapshot %+v", got, err, updated)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal redacted snapshot: %v", err)
	}
	for _, forbidden := range []string{"synthetic quote body", "assertion wording", "live-model-grant", "source_excerpt", "credential"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("redacted history snapshot contains %q: %s", forbidden, encoded)
		}
	}
}

func TestProtectorTwinHistoryRepositoryRejectsWrongStoreAndCorruptState(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		mutate func(*testing.T, *store, ProtectorTwinHistorySnapshot)
	}{
		{
			name: "wrong store identity",
			mutate: func(t *testing.T, candidate *store, _ ProtectorTwinHistorySnapshot) {
				wrongStoreID := "pp-" + strings.Repeat("f", 32)
				if _, err := candidate.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_twin_history SET store_id = ? WHERE singleton = 1`, wrongStoreID); err != nil {
					t.Fatalf("rebind Twin history to wrong store: %v", err)
				}
			},
		},
		{
			name: "payload digest mismatch",
			mutate: func(t *testing.T, candidate *store, _ ProtectorTwinHistorySnapshot) {
				if _, err := candidate.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_twin_history SET payload = CAST('tampered payload' AS BLOB) WHERE singleton = 1`); err != nil {
					t.Fatalf("tamper Twin history payload: %v", err)
				}
			},
		},
		{
			name: "unknown content field with valid payload digest",
			mutate: func(t *testing.T, candidate *store, snapshot ProtectorTwinHistorySnapshot) {
				payload := []byte(`{"schema_version":1,"store_id":"` + snapshot.StoreID + `","revision":0,"records":[],"source_excerpt":"PRIVATE"}`)
				digest := sha256.Sum256(payload)
				if _, err := candidate.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_twin_history SET payload = ?, payload_sha256 = ? WHERE singleton = 1`, payload, hex.EncodeToString(digest[:])); err != nil {
					t.Fatalf("write unknown-field Twin history payload: %v", err)
				}
			},
		},
		{
			name: "malformed event chain with valid payload digest",
			mutate: func(t *testing.T, candidate *store, snapshot ProtectorTwinHistorySnapshot) {
				invalid := snapshot
				invalid.Records = []ProtectorTwinHistoryRecord{syntheticTwinHistoryRecordForTest("assertion-broken-history", 1)}
				invalid.Revision = 1
				invalid.Records[0].Events[1].Hash = strings.Repeat("0", 64)
				payload, err := json.Marshal(invalid)
				if err != nil {
					t.Fatalf("marshal invalid chain: %v", err)
				}
				digest := sha256.Sum256(payload)
				if _, err := candidate.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_twin_history SET revision = ?, payload = ?, payload_sha256 = ? WHERE singleton = 1`, invalid.Revision, payload, hex.EncodeToString(digest[:])); err != nil {
					t.Fatalf("write invalid-chain Twin history: %v", err)
				}
			},
		},
		{
			name: "detached previous event with valid local digest",
			mutate: func(t *testing.T, candidate *store, snapshot ProtectorTwinHistorySnapshot) {
				invalid := snapshot
				invalid.Records = []ProtectorTwinHistoryRecord{syntheticTwinHistoryRecordForTest("assertion-detached-history", 1)}
				invalid.Revision = 1
				invalid.Records[0].Events[1].PreviousHash = strings.Repeat("f", 64)
				invalid.Records[0].Events[1].Hash = twinHistoryEventDigest(invalid.Records[0].Events[1])
				payload, err := json.Marshal(invalid)
				if err != nil {
					t.Fatalf("marshal detached chain: %v", err)
				}
				digest := sha256.Sum256(payload)
				if _, err := candidate.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_twin_history SET revision = ?, payload = ?, payload_sha256 = ? WHERE singleton = 1`, invalid.Revision, payload, hex.EncodeToString(digest[:])); err != nil {
					t.Fatalf("write detached-chain Twin history: %v", err)
				}
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "twin-history-corrupt.db")))
			repository, err := NewProtectorTwinHistoryRepository(context.Background(), candidate)
			if err != nil {
				t.Fatalf("NewProtectorTwinHistoryRepository() = %v", err)
			}
			snapshot, err := repository.Snapshot(context.Background())
			if err != nil {
				t.Fatalf("Snapshot(initial) = %v", err)
			}
			testCase.mutate(t, candidate, snapshot)
			if _, err := repository.Snapshot(context.Background()); !errors.Is(err, ErrProtectorTwinHistoryCorrupt) {
				t.Fatalf("Snapshot(corrupt state) error = %v, want ErrProtectorTwinHistoryCorrupt", err)
			}
		})
	}
}

func TestProtectorTwinHistoryRepositoryBoundsStoredPayloadBeforeDecoding(t *testing.T) {
	candidate := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "twin-history-oversized.db")))
	repository, err := NewProtectorTwinHistoryRepository(context.Background(), candidate)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository() = %v", err)
	}
	snapshot, err := repository.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot(initial) = %v", err)
	}
	if _, err := candidate.conn.ExecContext(context.Background(), `DROP TABLE bhg_private_personal_twin_history`); err != nil {
		t.Fatalf("drop extension table for oversized-row fixture: %v", err)
	}
	if _, err := candidate.conn.ExecContext(context.Background(), `CREATE TABLE bhg_private_personal_twin_history (
		singleton INTEGER NOT NULL PRIMARY KEY, schema_version INTEGER NOT NULL, store_id TEXT NOT NULL,
		revision INTEGER NOT NULL, payload BLOB NOT NULL, payload_sha256 TEXT NOT NULL)`); err != nil {
		t.Fatalf("create weak-schema extension fixture: %v", err)
	}
	oversized := make([]byte, ProtectorTwinHistoryMaxBytes+1)
	digest := sha256.Sum256(oversized)
	if _, err := candidate.conn.ExecContext(context.Background(), `INSERT INTO bhg_private_personal_twin_history(singleton,schema_version,store_id,revision,payload,payload_sha256) VALUES (1,1,?,0,?,?)`, snapshot.StoreID, oversized, hex.EncodeToString(digest[:])); err != nil {
		t.Fatalf("insert oversized history payload fixture: %v", err)
	}
	if _, err := repository.Snapshot(context.Background()); !errors.Is(err, ErrProtectorTwinHistoryCorrupt) {
		t.Fatalf("Snapshot(oversized stored payload) error = %v, want ErrProtectorTwinHistoryCorrupt", err)
	}
}

func TestProtectorTwinHistoryRepositoryRequiresExactRevisionAndRejectsClosedStore(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "twin-history-revision.db")))
	repository, err := NewProtectorTwinHistoryRepository(ctx, store)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository() = %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(initial) = %v", err)
	}
	first := syntheticTwinHistoryRecordForTest("assertion-revision-1", 1)
	if _, err := repository.Append(ctx, initial.StoreID, initial.Revision, first); err != nil {
		t.Fatalf("Append(first) = %v", err)
	}
	second := syntheticTwinHistoryRecordForTest("assertion-revision-2", 1)
	if _, err := repository.Append(ctx, initial.StoreID, initial.Revision, second); !errors.Is(err, ErrProtectorTwinHistoryConflict) {
		t.Fatalf("Append(stale revision) error = %v, want ErrProtectorTwinHistoryConflict", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	if _, err := repository.Snapshot(ctx); !errors.Is(err, ErrProtectorTwinHistoryUnavailable) {
		t.Fatalf("Snapshot(closed store) error = %v, want ErrProtectorTwinHistoryUnavailable", err)
	}
}

func TestProtectorTwinHistoryRepositoryRejectsUnsupportedExtensionSchema(t *testing.T) {
	candidate := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "twin-history-schema.db")))
	if _, err := candidate.conn.ExecContext(context.Background(), `CREATE TABLE bhg_private_personal_twin_history (unexpected TEXT)`); err != nil {
		t.Fatalf("create unsupported extension schema: %v", err)
	}
	repository, err := NewProtectorTwinHistoryRepository(context.Background(), candidate)
	if err != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository() = %v", err)
	}
	if _, err := repository.Snapshot(context.Background()); !errors.Is(err, ErrProtectorTwinHistoryCorrupt) {
		t.Fatalf("Snapshot(unsupported schema) error = %v, want ErrProtectorTwinHistoryCorrupt", err)
	}
}

func syntheticTwinHistoryRecordForTest(assertionID string, version int) ProtectorTwinHistoryRecord {
	record := ProtectorTwinHistoryRecord{
		AssertionID: assertionID, AssertionVersion: version, AssertionSHA256: strings.Repeat("a", 64),
		SourceID: "source-synthetic-1", SourceSHA256: strings.Repeat("b", 64), SourceByteLength: 128,
		SpanID: "span-synthetic-1", SpanSourceID: "source-synthetic-1", SpanStartByte: 5, SpanEndByte: 26,
		QuoteSHA256: strings.Repeat("c", 64), Events: []ProtectorTwinHistoryEvent{},
	}
	previous := ""
	kinds := []struct{ kind, entityType, entityID, detail string }{
		{kind: "source.imported", entityType: "source", entityID: record.SourceID, detail: record.SourceSHA256},
		{kind: "evidence.span.recorded", entityType: "evidence_span", entityID: record.SpanID, detail: strings.Repeat("d", 64)},
		{kind: "assertion.accepted_by_owner", entityType: "assertion", entityID: record.AssertionID, detail: strings.Repeat("e", 64)},
	}
	for index, fields := range kinds {
		event := ProtectorTwinHistoryEvent{
			Sequence: uint64(index + 1), Kind: fields.kind, EntityType: fields.entityType, EntityID: fields.entityID,
			OccurredAt:   time.Date(2026, time.November, 6, 15, index, 0, 0, time.UTC),
			DetailSHA256: fields.detail, PreviousHash: previous,
		}
		event.Hash = twinHistoryEventDigest(event)
		record.Events = append(record.Events, event)
		previous = event.Hash
	}
	return record
}
