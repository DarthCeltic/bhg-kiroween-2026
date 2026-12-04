//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestManagedStoreProvidesOnlyFixedSyntheticContinuityDemoRepository(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-managed-continuity.sqlcipher")
	key := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	managed := openManagedWatchStore(t, ctx, databasePath, key, false)
	repository, err := managed.FixedSyntheticContinuityDemoRepository()
	if err != nil {
		t.Fatalf("managedStore.FixedSyntheticContinuityDemoRepository() error = %v, want repository backed by embedded Store", err)
	}
	snapshot, err := repository.Snapshot(ctx)
	if err != nil || snapshot.StoreID == "" || snapshot.Revision != 0 || len(snapshot.Items) != 0 {
		t.Fatalf("fixed demo Snapshot() = (%+v, %v), want an empty synthetic-only demo slot", snapshot, err)
	}

	_, _, err = repository.Create(ctx, snapshot.StoreID, snapshot.Revision, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Unrelated content", Body: "This must never enter the fixed demo store.",
		},
	})
	if !errors.Is(err, agentcontext.ErrContinuityInvalid) {
		t.Fatalf("fixed demo Create(unrelated synthetic content) error = %v, want ErrContinuityInvalid", err)
	}
	unchanged, err := repository.Snapshot(ctx)
	if err != nil || unchanged.StoreID != snapshot.StoreID || unchanged.Revision != snapshot.Revision || len(unchanged.Items) != 0 {
		t.Fatalf("fixed demo Snapshot() after rejected unrelated content = (%+v, %v), want unchanged empty slot", unchanged, err)
	}
}

func TestManagedStoreProvidesSyntheticWatchRegistryAcrossSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-managed-watch.sqlcipher")
	key := bytes.Repeat([]byte{0x37}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	first := openManagedWatchStore(t, ctx, databasePath, key, false)
	firstRepository, err := first.WatchRegistryRepository()
	if err != nil {
		t.Fatalf("managedStore.WatchRegistryRepository() = %v, want repository from its owned privatepersonal store", err)
	}
	firstRegistry, err := watch.OpenRepositoryRegistry(ctx, firstRepository)
	if err != nil {
		t.Fatalf("watch.OpenRepositoryRegistry(first store) = %v", err)
	}
	baseline := watch.SnapshotRef{
		SourceID: "src_synthetic_managed_watch_v1", SHA256: strings.Repeat("1", 64),
		Filename: "synthetic-policy-v1.txt", ByteLength: 29,
		ImportedAt: time.Date(2026, time.November, 5, 18, 0, 0, 0, time.UTC),
	}
	created, wasCreated, err := firstRegistry.Register(ctx, "Synthetic managed Watch", baseline)
	if err != nil || !wasCreated || created.Retention != watch.RegistryRetentionLabel || created.CurrentVersion != 1 {
		t.Fatalf("Register() = (%+v, %t, %v), want one explicitly unqualified synthetic baseline", created, wasCreated, err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("managedStore.Close(first): %v", err)
	}

	reopened := openManagedWatchStore(t, ctx, databasePath, key, true)
	reopenedRepository, err := reopened.WatchRegistryRepository()
	if err != nil {
		t.Fatalf("managedStore.WatchRegistryRepository(after reopen) = %v", err)
	}
	reopenedRegistry, err := watch.OpenRepositoryRegistry(ctx, reopenedRepository)
	if err != nil {
		t.Fatalf("watch.OpenRepositoryRegistry(reopened store) = %v", err)
	}
	recovered, err := reopenedRegistry.Get(ctx, created.ID)
	if err != nil || recovered.Revision != created.Revision || recovered.Retention != watch.RegistryRetentionLabel ||
		recovered.CurrentVersion != 1 || len(recovered.Versions) != 1 ||
		recovered.Versions[0].SourceID != baseline.SourceID || recovered.Versions[0].SHA256 != baseline.SHA256 {
		t.Fatalf("Get(after SQLCipher reopen) = (%+v, %v), want exact synthetic source identity with unqualified retention", recovered, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("managedStore.Close(reopened): %v", err)
	}
}

func openManagedWatchStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) *managedStore {
	t.Helper()
	var (
		connector *sqlcipher.Connector
		err       error
	)
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("create SQLCipher connector(existing=%t): %v", existing, err)
	}
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: connector.OpenDB(), SyntheticOnly: true})
	if err != nil {
		_ = connector.Close()
		t.Fatalf("privatepersonal.Open(synthetic-only SQLCipher store, existing=%t): %v", existing, err)
	}
	managed := &managedStore{Store: store, connector: connector}
	t.Cleanup(func() { _ = managed.Close() })
	return managed
}
