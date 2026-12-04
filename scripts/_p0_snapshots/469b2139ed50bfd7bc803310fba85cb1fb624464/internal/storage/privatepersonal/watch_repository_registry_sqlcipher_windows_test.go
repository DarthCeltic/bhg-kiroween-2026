//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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
