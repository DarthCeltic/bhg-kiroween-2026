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
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

func TestWatchRegistryRepositoryPersistsExactRedactedF20CheckpointAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "watch-registry.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	repository, err := NewWatchRegistryRepository(store)
	if err != nil {
		t.Fatalf("NewWatchRegistryRepository(): %v", err)
	}
	registry, err := watch.OpenRepositoryRegistry(ctx, repository)
	if err != nil {
		t.Fatalf("OpenRepositoryRegistry(): %v", err)
	}
	baseline := privateWatchSnapshot("src_synthetic_baseline", strings.Repeat("a", 64), "synthetic-private-filename-baseline.txt", 40)
	entry, created, err := registry.Register(ctx, "Synthetic agreement", baseline)
	if err != nil || !created || entry.Retention != watch.RegistryRetentionLabel {
		t.Fatalf("Register() = (%+v,%t,%v); want new, explicitly synthetic registry record", entry, created, err)
	}
	comparison := privateWatchSnapshot("src_synthetic_amended", strings.Repeat("b", 64), "synthetic-private-filename-amended.txt", 63)
	impact := privateWatchImpactReferences(baseline, comparison)
	updated, added, err := registry.ClassifySource(ctx, entry.ID, entry.Revision, comparison, &impact)
	if err != nil || !added || updated.LastClassification != watch.ClassificationChanged || len(updated.Changes) != 1 {
		t.Fatalf("ClassifySource() = (%+v,%t,%v); want exact changed checkpoint", updated, added, err)
	}
	retained := updated.Changes[0].ImpactReferences
	if retained == nil || !reflect.DeepEqual(*retained, impact) || updated.Retention != watch.RegistryRetentionLabel {
		t.Fatalf("retained impact refs=%+v retention=%q; want exact F20 refs and synthetic-only marker", retained, updated.Retention)
	}

	var payload []byte
	if err := store.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_watch_registry WHERE singleton = 1`).Scan(&payload); err != nil {
		t.Fatalf("read synthetic registry payload for redaction check: %v", err)
	}
	for _, forbidden := range []string{
		"SYNTHETIC source body bytes marker", "synthetic-private-filename-baseline.txt", "synthetic-private-filename-amended.txt",
		"private-contact@example.test", "SYNTHETIC quoted excerpt marker", `"filename"`, `"body"`, `"contact"`, `"excerpt"`,
	} {
		if strings.Contains(string(payload), forbidden) {
			t.Errorf("stored Watch registry payload contains excluded source data %q", forbidden)
		}
	}

	if err := store.Close(); err != nil {
		t.Fatalf("Close(before reopen): %v", err)
	}
	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopenedRepository, err := NewWatchRegistryRepository(reopenedStore)
	if err != nil {
		t.Fatalf("NewWatchRegistryRepository(after reopen): %v", err)
	}
	reopened, err := watch.OpenRepositoryRegistry(ctx, reopenedRepository)
	if err != nil {
		t.Fatalf("OpenRepositoryRegistry(after reopen): %v", err)
	}
	recovered, err := reopened.Get(ctx, updated.ID)
	if err != nil || recovered.Revision != updated.Revision || recovered.CurrentVersion != 2 || len(recovered.Changes) != 1 || recovered.Retention != watch.RegistryRetentionLabel {
		t.Fatalf("Get(after reopen)=(%+v,%v); want same synthetic changed checkpoint", recovered, err)
	}
	recoveredImpact := recovered.Changes[0].ImpactReferences
	if recoveredImpact == nil || !reflect.DeepEqual(*recoveredImpact, impact) ||
		recovered.Versions[0].SHA256 != baseline.SHA256 || recovered.Versions[1].SHA256 != comparison.SHA256 {
		t.Fatalf("recovered versions/impact=(%+v,%+v); want exact baseline, comparison and F20 references", recovered.Versions, recoveredImpact)
	}
}

func TestWatchRegistryRepositoryConcurrentCASAndStaleRevisionDoNotOverwrite(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "watch-registry-cas.db")
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	secondStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := NewWatchRegistryRepository(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewWatchRegistryRepository(secondStore)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := watch.OpenRepositoryRegistry(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	entry, _, err := registry.Register(ctx, "Synthetic CAS", privateWatchSnapshot("src_cas_baseline", strings.Repeat("c", 64), "synthetic-cas.txt", 24))
	if err != nil {
		t.Fatal(err)
	}
	base, err := first.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	paused := privateCloneCheckpoint(t, base)
	paused.Watches[0].State = watch.StatePaused
	paused.Watches[0].Revision++
	paused.Watches[0].UpdatedAt = paused.Watches[0].UpdatedAt.Add(time.Second)
	paused.Revision++
	revoked := privateCloneCheckpoint(t, base)
	revoked.Watches[0].State = watch.StateRevoked
	revoked.Watches[0].Revision++
	revoked.Watches[0].UpdatedAt = revoked.Watches[0].UpdatedAt.Add(2 * time.Second)
	revoked.Revision++

	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		<-start
		results <- first.CompareAndSwap(ctx, base.Revision, paused)
	}()
	go func() {
		defer workers.Done()
		<-start
		results <- second.CompareAndSwap(ctx, base.Revision, revoked)
	}()
	close(start)
	workers.Wait()
	close(results)
	successes, conflicts := 0, 0
	for result := range results {
		switch {
		case result == nil:
			successes++
		case errors.Is(result, watch.ErrRevisionConflict):
			conflicts++
		default:
			t.Fatalf("concurrent CompareAndSwap() unexpected error: %v", result)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent CompareAndSwap results: success=%d conflict=%d; want exactly one each", successes, conflicts)
	}
	current, err := first.Load(ctx)
	if err != nil || current.Revision != base.Revision+1 || len(current.Watches) != 1 {
		t.Fatalf("Load(after concurrent CAS)=(%+v,%v); want one winning revision", current, err)
	}
	if current.Watches[0].State != watch.StatePaused && current.Watches[0].State != watch.StateRevoked {
		t.Fatalf("concurrent CAS final state=%q; want one submitted state", current.Watches[0].State)
	}
	if err := second.CompareAndSwap(ctx, base.Revision, paused); !errors.Is(err, watch.ErrRevisionConflict) {
		t.Fatalf("CompareAndSwap(stale)=%v; want ErrRevisionConflict", err)
	}
	afterStale, err := first.Load(ctx)
	if err != nil || !reflect.DeepEqual(current, afterStale) {
		t.Fatalf("Load(after stale CAS)=(%+v,%v); want unchanged winner %+v", afterStale, err, current)
	}
	if entry.ID != current.Watches[0].ID {
		t.Fatalf("CAS changed watch identity from %q to %q", entry.ID, current.Watches[0].ID)
	}
}

func TestWatchRegistryRepositoryRejectsMissingCorruptAndOversizedStateWithoutReseedingOrWriting(t *testing.T) {
	t.Run("oversized next checkpoint does not write", func(t *testing.T) {
		ctx := context.Background()
		store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "watch-registry-oversized.db")))
		repository, err := NewWatchRegistryRepository(store)
		if err != nil {
			t.Fatal(err)
		}
		before, err := repository.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		oversized := watch.RegistryCheckpoint{
			SchemaVersion: watch.RegistryCheckpointVersion,
			Revision:      before.Revision + 1,
			Watches:       []watch.RepositoryWatch{{Label: strings.Repeat("x", watchRegistryMaxCheckpointBytes+1)}},
		}
		if err := repository.CompareAndSwap(ctx, before.Revision, oversized); !errors.Is(err, ErrWatchRegistryLimit) {
			t.Fatalf("CompareAndSwap(oversized)=%v; want ErrWatchRegistryLimit", err)
		}
		after, err := repository.Load(ctx)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("Load(after oversized CAS)=(%+v,%v); want unchanged empty checkpoint %+v", after, err, before)
		}
	})

	t.Run("missing initialized row is never reseeded", func(t *testing.T) {
		ctx := context.Background()
		path := filepath.Join(t.TempDir(), "watch-registry-missing.db")
		store := openSyntheticStore(t, openTestDatabase(t, path))
		repository, err := NewWatchRegistryRepository(store)
		if err != nil {
			t.Fatal(err)
		}
		registry, err := watch.OpenRepositoryRegistry(ctx, repository)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := registry.Register(ctx, "Synthetic prior use", privateWatchSnapshot("src_prior_use", strings.Repeat("d", 64), "synthetic-prior.txt", 20)); err != nil {
			t.Fatal(err)
		}
		if _, err := store.conn.ExecContext(ctx, `DELETE FROM bhg_private_personal_watch_registry WHERE singleton = 1`); err != nil {
			t.Fatal(err)
		}
		if _, err := repository.Load(ctx); !errors.Is(err, ErrWatchRegistryCorrupt) || !errors.Is(err, watch.ErrMalformedCheckpoint) {
			t.Fatalf("Load(missing initialized row)=%v; want corruption and malformed-checkpoint failures", err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := openStore(ctx, openTestDatabase(t, path), engineInfo{}, true); !errors.Is(err, ErrCorruptStore) {
			t.Fatalf("openStore(after deleting initialized row)=%v; want ErrCorruptStore without empty reseed", err)
		}
	})

	t.Run("bad digest does not get overwritten by CAS", func(t *testing.T) {
		ctx := context.Background()
		store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "watch-registry-corrupt.db")))
		repository, err := NewWatchRegistryRepository(store)
		if err != nil {
			t.Fatal(err)
		}
		before, err := repository.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.conn.ExecContext(ctx, `UPDATE bhg_private_personal_watch_registry SET payload_sha256 = ? WHERE singleton = 1`, strings.Repeat("f", 64)); err != nil {
			t.Fatal(err)
		}
		if _, err := repository.Load(ctx); !errors.Is(err, ErrWatchRegistryCorrupt) {
			t.Fatalf("Load(bad digest)=%v; want corruption", err)
		}
		candidate := before
		candidate.Revision++
		if err := repository.CompareAndSwap(ctx, before.Revision, candidate); !errors.Is(err, ErrWatchRegistryCorrupt) {
			t.Fatalf("CompareAndSwap(over corrupt state)=%v; want fail-closed corruption", err)
		}
		var revision int64
		var storedDigest string
		if err := store.conn.QueryRowContext(ctx, `SELECT revision, payload_sha256 FROM bhg_private_personal_watch_registry WHERE singleton = 1`).Scan(&revision, &storedDigest); err != nil {
			t.Fatal(err)
		}
		if revision != 0 || storedDigest != strings.Repeat("f", 64) {
			t.Fatalf("corrupt row after failed CAS revision=%d digest=%q; want unchanged damaged row", revision, storedDigest)
		}
	})

	t.Run("strict malformed payload with matching digest is never accepted", func(t *testing.T) {
		ctx := context.Background()
		path := filepath.Join(t.TempDir(), "watch-registry-malformed.db")
		store := openSyntheticStore(t, openTestDatabase(t, path))
		repository, err := NewWatchRegistryRepository(store)
		if err != nil {
			t.Fatal(err)
		}
		before, err := repository.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		payload := []byte(`{"schema_version":1,"revision":0,"watches":[],"unexpected":"synthetic-corruption"}`)
		if _, err := store.conn.ExecContext(ctx, `UPDATE bhg_private_personal_watch_registry SET payload = ?, payload_sha256 = ? WHERE singleton = 1`, payload, watchRegistryPayloadHash(payload)); err != nil {
			t.Fatal(err)
		}
		if _, err := repository.Load(ctx); !errors.Is(err, ErrWatchRegistryCorrupt) || !errors.Is(err, watch.ErrMalformedCheckpoint) {
			t.Fatalf("Load(strict malformed payload)=%v; want corruption and malformed-checkpoint failures", err)
		}
		candidate := before
		candidate.Revision++
		if err := repository.CompareAndSwap(ctx, before.Revision, candidate); !errors.Is(err, ErrWatchRegistryCorrupt) {
			t.Fatalf("CompareAndSwap(over malformed payload)=%v; want fail-closed corruption", err)
		}
		var retained []byte
		var retainedDigest string
		if err := store.conn.QueryRowContext(ctx, `SELECT payload, payload_sha256 FROM bhg_private_personal_watch_registry WHERE singleton = 1`).Scan(&retained, &retainedDigest); err != nil {
			t.Fatal(err)
		}
		if string(retained) != string(payload) || retainedDigest != watchRegistryPayloadHash(payload) {
			t.Fatal("failed malformed-state read/CAS changed the retained row")
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := openStore(ctx, openTestDatabase(t, path), engineInfo{}, true); !errors.Is(err, ErrCorruptStore) {
			t.Fatalf("openStore(after matching-digest malformed payload)=%v; want ErrCorruptStore", err)
		}
	})
}

func TestWatchRegistryMigrationAddsMarkerWithoutChangingStoreIdentityAndRejectsUnmarkedState(t *testing.T) {
	ctx := context.Background()
	t.Run("upgrade prior metadata", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "watch-registry-migration.db")
		db := openTestDatabase(t, path)
		for _, statement := range []string{
			`CREATE TABLE bhg_private_personal_meta (singleton INTEGER PRIMARY KEY CHECK (singleton = 1), schema_version INTEGER NOT NULL, store_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK (revision >= 0))`,
			`CREATE TABLE bhg_private_personal_continuity (item_id TEXT PRIMARY KEY, kind TEXT NOT NULL, payload BLOB NOT NULL, updated_revision INTEGER NOT NULL CHECK (updated_revision > 0))`,
			`CREATE TABLE bhg_private_personal_credentials (owner_id TEXT NOT NULL, provider_id TEXT NOT NULL, account_fingerprint TEXT NOT NULL, purpose TEXT NOT NULL, secret BLOB NOT NULL, PRIMARY KEY (owner_id, provider_id, account_fingerprint, purpose))`,
		} {
			if _, err := db.Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
		const storeID = "pp-11111111111111111111111111111111"
		if _, err := db.Exec(`INSERT INTO bhg_private_personal_meta(singleton, schema_version, store_id, revision) VALUES (1, 1, ?, 7)`, storeID); err != nil {
			t.Fatal(err)
		}
		store := openSyntheticStore(t, db)
		var marker int
		var recoveredStoreID string
		var revision int
		if err := store.conn.QueryRowContext(ctx, `SELECT watch_registry_schema_version, store_id, revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&marker, &recoveredStoreID, &revision); err != nil || marker != watchRegistryCurrentSchemaVersion || recoveredStoreID != storeID || revision != 7 {
			t.Fatalf("Watch registry migration marker/store metadata=(%d,%q,%d), error %v; want marker 1 and preserved identity/revision", marker, recoveredStoreID, revision, err)
		}
		repository, err := NewWatchRegistryRepository(store)
		if err != nil {
			t.Fatal(err)
		}
		checkpoint, err := repository.Load(ctx)
		if err != nil || checkpoint.SchemaVersion != watch.RegistryCheckpointVersion || checkpoint.Revision != 0 || len(checkpoint.Watches) != 0 {
			t.Fatalf("initial migrated Watch checkpoint=(%+v,%v); want one explicit empty synthetic checkpoint", checkpoint, err)
		}
	})

	t.Run("unmarked existing table is not adopted", func(t *testing.T) {
		db := openTestDatabase(t, filepath.Join(t.TempDir(), "watch-registry-unmarked.db"))
		for _, statement := range []string{
			`CREATE TABLE bhg_private_personal_meta (singleton INTEGER PRIMARY KEY CHECK (singleton = 1), schema_version INTEGER NOT NULL, store_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK (revision >= 0))`,
			createWatchRegistryTable,
		} {
			if _, err := db.Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(`INSERT INTO bhg_private_personal_meta(singleton, schema_version, store_id, revision) VALUES (1, 1, 'pp-22222222222222222222222222222222', 0)`); err != nil {
			t.Fatal(err)
		}
		if _, err := openStore(ctx, db, engineInfo{}, true); !errors.Is(err, ErrCorruptStore) {
			t.Fatalf("openStore(unmarked Watch table)=%v; want ErrCorruptStore and no initialization", err)
		}
	})
}

func privateWatchSnapshot(sourceID, digest, filename string, length int) watch.SnapshotRef {
	return watch.SnapshotRef{
		SourceID: sourceID, SHA256: digest, Filename: filename, ByteLength: length,
		ImportedAt: time.Date(2026, time.November, 5, 17, 0, 0, 0, time.UTC),
	}
}

func privateWatchImpactReferences(baseline, comparison watch.SnapshotRef) watch.SourceImpactReferences {
	return watch.SourceImpactReferences{
		BaselineSourceID: baseline.SourceID, BaselineSHA256: baseline.SHA256,
		ComparisonSourceID: comparison.SourceID, ComparisonSHA256: comparison.SHA256,
		LineagePath: []string{baseline.SourceID, comparison.SourceID}, Complete: true,
		Assertions: []watch.ImpactAssertionReference{
			{AssertionID: "ast_synthetic_original", Version: 1, SourceID: baseline.SourceID, SourceSHA256: baseline.SHA256,
				Path: []string{baseline.SourceID}, QuoteStatus: "unique", PotentiallyAffected: true},
			{AssertionID: "ast_synthetic_amended", Version: 2, SourceID: comparison.SourceID, SourceSHA256: comparison.SHA256,
				Path: []string{baseline.SourceID, comparison.SourceID}, QuoteStatus: "not_compared", PotentiallyAffected: true},
		},
		Operations: []watch.ImpactOperationReference{{
			OperationID: "op_synthetic_draft", AuthorizationStatus: "revoked", ExecutionStatus: "blocked",
			Evidence: []watch.ImpactOperationEvidenceReference{{
				AssertionID: "ast_synthetic_original", Version: 1, CurrentVersion: 1,
				CurrentVersionMatch: true, CurrentSourceMatch: true,
				SourceID: baseline.SourceID, SourceSHA256: baseline.SHA256,
			}},
		}},
	}
}

func privateCloneCheckpoint(t *testing.T, checkpoint watch.RegistryCheckpoint) watch.RegistryCheckpoint {
	t.Helper()
	payload, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	var clone watch.RegistryCheckpoint
	if err := json.Unmarshal(payload, &clone); err != nil {
		t.Fatal(err)
	}
	return clone
}

func watchRegistryPayloadHash(payload []byte) string {
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}
