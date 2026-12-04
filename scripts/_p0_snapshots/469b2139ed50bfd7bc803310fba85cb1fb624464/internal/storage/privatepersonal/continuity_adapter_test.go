package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticContinuityRepositoryAdapterRequiresExactStoreAndRevision(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "continuity-adapter.db")))
	adapter, err := NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter() error = %v, want nil", err)
	}
	ctx := context.Background()
	initial, err := adapter.Snapshot(ctx)
	if err != nil || initial.StoreID == "" || initial.Revision != 0 || len(initial.Items) != 0 {
		t.Fatalf("Snapshot(initial) = %+v, error %v; want an empty identified synthetic store", initial, err)
	}
	input := agentcontext.ContinuityInput{Kind: "note", ContinuityVersionInput: agentcontext.ContinuityVersionInput{
		Title: "Synthetic adapter note", Body: "Fixture only; not a personal record.",
	}}
	item, revision, err := adapter.Create(ctx, initial.StoreID, initial.Revision, input)
	if err != nil || revision != 1 || len(item.Versions) != 1 {
		t.Fatalf("Create(exact snapshot) = item=%+v revision=%d error=%v; want revision 1", item, revision, err)
	}
	if _, _, err := adapter.Create(ctx, initial.StoreID, initial.Revision, input); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Create(stale revision) error = %v, want ErrContinuityStale", err)
	}
	if _, _, err := adapter.Revise(ctx, "pp-00000000000000000000000000000000", revision, item.ID, agentcontext.ContinuityVersionInput{Title: "Wrong store", Body: "No write."}); !errors.Is(err, agentcontext.ErrContinuityStoreMismatch) {
		t.Fatalf("Revise(wrong store) error = %v, want ErrContinuityStoreMismatch", err)
	}
	if _, _, err := adapter.Correct(ctx, initial.StoreID, revision, item.ID, 2, true, agentcontext.ContinuityVersionInput{Title: "Stale version", Body: "No write."}); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Correct(stale item version) error = %v, want ErrContinuityStale", err)
	}
	corrected, revision, err := adapter.Correct(ctx, initial.StoreID, revision, item.ID, 1, true, agentcontext.ContinuityVersionInput{Title: "Synthetic correction", Body: "Still only a fixture."})
	if err != nil || revision != 2 || len(corrected.Versions) != 2 || corrected.Versions[1].Number != 2 {
		t.Fatalf("Correct(exact snapshot) = item=%+v revision=%d error=%v; want version 2 at revision 2", corrected, revision, err)
	}
	if _, err := adapter.Forget(ctx, initial.StoreID, revision-1, item.ID, 2, true); !errors.Is(err, agentcontext.ErrContinuityStale) {
		t.Fatalf("Forget(stale revision) error = %v, want ErrContinuityStale", err)
	}
	forgotten, err := adapter.Forget(ctx, initial.StoreID, revision, item.ID, 2, true)
	if err != nil || !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.Revision != 3 ||
		forgotten.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		forgotten.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate ||
		forgotten.Vault != agentcontext.ContinuityVaultUnqualified || forgotten.Erasure != agentcontext.ContinuityForgetErasure {
		t.Fatalf("Forget(exact snapshot) = %+v, error %v; want logical removal with unqualified recovery and erasure", forgotten, err)
	}
}

func TestQualifiedContinuityRepositoryAdapterRejectsUnqualifiedCandidate(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "continuity-qualified-gate.db")))
	if _, err := NewQualifiedContinuityRepositoryAdapter(context.Background(), store); !errors.Is(err, ErrEngineUnqualified) {
		t.Fatalf("NewQualifiedContinuityRepositoryAdapter(unqualified synthetic candidate) error = %v, want ErrEngineUnqualified", err)
	}
	if _, err := NewQualifiedContinuityRepositoryAdapter(nil, store); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("NewQualifiedContinuityRepositoryAdapter(nil context) error = %v, want ErrUnavailable", err)
	}
}
