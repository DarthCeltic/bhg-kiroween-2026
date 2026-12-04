package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestNewProtectorTwinHistoryRepositoryUsesOpenCandidateAndFailsClosedAfterClose(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "protector-twin-history-provider.db")))

	repository, err := NewProtectorTwinHistoryRepository(ctx, store)
	if err != nil || repository == nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(open candidate) = (%T, %v), want repository and nil error", repository, err)
	}
	if got := repository.PersistenceMode(); got != ProtectorTwinHistoryPersistenceCandidate {
		t.Fatalf("PersistenceMode(open candidate) = %q, want %q", got, ProtectorTwinHistoryPersistenceCandidate)
	}
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("Status(open candidate) = %+v, %v, want synthetic-only-unqualified and RealDataImportAllowed=false", status, err)
	}
	snapshot, err := repository.Snapshot(ctx)
	if err != nil || snapshot.StoreID == "" || snapshot.Records == nil {
		t.Fatalf("Snapshot(open candidate) = %+v, %v, want an initialized synthetic candidate snapshot", snapshot, err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store: %v", err)
	}
	if _, err := repository.Snapshot(ctx); !errors.Is(err, ErrProtectorTwinHistoryUnavailable) {
		t.Fatalf("Snapshot(after close) error = %v, want ErrProtectorTwinHistoryUnavailable", err)
	}
	if repository, err := NewProtectorTwinHistoryRepository(ctx, store); !errors.Is(err, ErrProtectorTwinHistoryUnavailable) || repository != nil {
		t.Fatalf("NewProtectorTwinHistoryRepository(closed candidate) = (%T, %v), want nil repository and ErrProtectorTwinHistoryUnavailable", repository, err)
	}
}
