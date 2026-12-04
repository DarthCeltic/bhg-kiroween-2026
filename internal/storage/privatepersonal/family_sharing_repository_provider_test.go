package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestNewFamilySharingRepositoryUsesOpenCandidateAndFailsClosedAfterClose(t *testing.T) {
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "family-provider.db")))

	repository, err := NewFamilySharingRepository(store)
	if err != nil || repository == nil {
		t.Fatalf("NewFamilySharingRepository(open candidate) = (%T, %v), want repository and nil error", repository, err)
	}
	overview, err := repository.Overview(context.Background(), "adult-synth-provider")
	if err != nil || overview.Retention != agentcontext.FamilySharingRetentionStoreCandidate ||
		overview.Recovery != agentcontext.FamilySharingRecoveryStoreCandidate {
		t.Fatalf("repository.Overview(candidate store) = %+v, %v, want an explicitly unqualified synthetic overview", overview, err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store: %v", err)
	}
	if _, err := repository.Overview(context.Background(), "adult-synth-provider"); !errors.Is(err, ErrStoreClosed) {
		t.Fatalf("repository.Overview(after close) error = %v, want ErrStoreClosed", err)
	}
	if repository, err := NewFamilySharingRepository(store); !errors.Is(err, ErrUnavailable) || repository != nil {
		t.Fatalf("NewFamilySharingRepository(closed candidate) = (%T, %v), want nil repository and ErrUnavailable", repository, err)
	}
}
