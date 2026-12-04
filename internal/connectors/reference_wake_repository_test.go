package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

type fakeReferenceWakeRepositoryBacking struct {
	mu           sync.Mutex
	checkpoint   ReferenceWakeCheckpoint
	readErr      error
	failCommitAt int
	commitCalls  int
}

type fakeReferenceWakeRepository struct {
	backing *fakeReferenceWakeRepositoryBacking
}

func newFakeReferenceWakeRepository() *fakeReferenceWakeRepository {
	return &fakeReferenceWakeRepository{backing: &fakeReferenceWakeRepositoryBacking{
		checkpoint: ReferenceWakeCheckpoint{
			SchemaVersion: ReferenceWakeCheckpointSchemaVersion,
			StoreID:       "synthetic-reference-wake-test-store",
			ConnectorID:   SyntheticMailboxID,
			EventSource:   SyntheticEventSource,
		},
	}}
}

func TestReferenceWakeCheckpointValidationAllowsProviderNeutralBinding(t *testing.T) {
	checkpoint := ReferenceWakeCheckpoint{
		SchemaVersion: ReferenceWakeCheckpointSchemaVersion,
		StoreID:       "synthetic-reference-wake-test-store",
		ConnectorID:   "test.connector",
		EventSource:   "test.event-source",
	}
	if err := validateReferenceWakeCheckpoint(checkpoint); err != nil {
		t.Fatalf("validateReferenceWakeCheckpoint(provider-neutral binding) = %v, want nil", err)
	}
}

func (repository *fakeReferenceWakeRepository) reopen() *fakeReferenceWakeRepository {
	return &fakeReferenceWakeRepository{backing: repository.backing}
}

func (repository *fakeReferenceWakeRepository) Snapshot(ctx context.Context) (ReferenceWakeCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return ReferenceWakeCheckpoint{}, err
	}
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	if repository.backing.readErr != nil {
		return ReferenceWakeCheckpoint{}, repository.backing.readErr
	}
	return cloneReferenceWakeCheckpoint(repository.backing.checkpoint), nil
}

func (repository *fakeReferenceWakeRepository) Commit(ctx context.Context, expectedStoreID string, expectedRevision uint64, next ReferenceWakeCheckpoint) (ReferenceWakeCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return ReferenceWakeCheckpoint{}, err
	}
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	repository.backing.commitCalls++
	if repository.backing.failCommitAt > 0 && repository.backing.commitCalls == repository.backing.failCommitAt {
		repository.backing.failCommitAt = 0
		return ReferenceWakeCheckpoint{}, errors.New("synthetic checkpoint write failure")
	}
	current := repository.backing.checkpoint
	if expectedStoreID != current.StoreID || expectedRevision != current.Revision || next.StoreID != current.StoreID || next.Revision != current.Revision {
		return ReferenceWakeCheckpoint{}, ErrReferenceWakeRepositoryConflict
	}
	next.Revision++
	if err := validateReferenceWakeCheckpoint(next); err != nil {
		return ReferenceWakeCheckpoint{}, err
	}
	repository.backing.checkpoint = cloneReferenceWakeCheckpoint(next)
	return cloneReferenceWakeCheckpoint(repository.backing.checkpoint), nil
}

func (repository *fakeReferenceWakeRepository) setReadError(err error) {
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	repository.backing.readErr = err
}

func (repository *fakeReferenceWakeRepository) failCommitAt(call int) {
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	repository.backing.failCommitAt = call
	repository.backing.commitCalls = 0
}

func (repository *fakeReferenceWakeRepository) storedCheckpoint() ReferenceWakeCheckpoint {
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	return cloneReferenceWakeCheckpoint(repository.backing.checkpoint)
}

func TestReferenceWakeRepositoryReopensExactReplayWithoutAnotherWake(t *testing.T) {
	ctx := context.Background()
	provider := newSyntheticMailbox()
	if err := provider.Connect(ctx); err != nil {
		t.Fatalf("synthetic provider Connect() = %v, want nil", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	repository := newFakeReferenceWakeRepository()
	firstConsumer, err := NewSyntheticReferenceWakeConsumerWithRepository(ctx, provider, wakes, repository)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumerWithRepository(first) = %v, want nil", err)
	}
	first, err := firstConsumer.Sync(ctx)
	if err != nil || first.Accepted != 1 || first.Duplicates != 0 || len(first.Events) != 1 {
		t.Fatalf("first consumer Sync() = (%+v, %v), want one accepted reference", first, err)
	}
	stored := repository.storedCheckpoint()
	if stored.Revision == 0 || stored.Cursor != "synthetic-cursor-001" || len(stored.Seen) != 1 || len(stored.Pending) != 0 || stored.Accepted != 1 {
		t.Fatalf("stored checkpoint = %+v, want committed cursor and exact receipt", stored)
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		t.Fatalf("marshal reference-wake checkpoint: %v", err)
	}
	for _, privateValue := range []string{"Synthetic agreement message", "BHG connector lifecycle sample", "synthetic-access-token"} {
		if strings.Contains(string(encoded), privateValue) {
			t.Fatalf("checkpoint contains message/credential content %q: %s", privateValue, encoded)
		}
	}
	firstOverview := wakes.Overview()

	reopenedConsumer, err := NewSyntheticReferenceWakeConsumerWithRepository(ctx, provider, wakes, repository.reopen())
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumerWithRepository(reopened) = %v, want nil", err)
	}
	if reopenedConsumer.cursor != stored.Cursor || reopenedConsumer.revision != stored.Revision || len(reopenedConsumer.seen) != 1 {
		t.Fatalf("reopened consumer cursor/revision/seen = %q/%d/%d; want exact repository snapshot", reopenedConsumer.cursor, reopenedConsumer.revision, len(reopenedConsumer.seen))
	}
	provider.replayNextFetch()
	replayed, err := reopenedConsumer.Sync(ctx)
	if err != nil || replayed.Accepted != 0 || replayed.Duplicates != 1 || len(replayed.Events) != 1 || !replayed.Events[0].Duplicate || replayed.Events[0].EventID != first.Events[0].EventID {
		t.Fatalf("reopened consumer exact replay = (%+v, %v), want same receipt as one duplicate", replayed, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != len(firstOverview.Events) || len(overview.WakeRequests) != len(firstOverview.WakeRequests) {
		t.Fatalf("wake coordinator after reopened replay has %d events/%d requests; want unchanged %d/%d", len(overview.Events), len(overview.WakeRequests), len(firstOverview.Events), len(firstOverview.WakeRequests))
	}
	if after := repository.storedCheckpoint(); after.Cursor != stored.Cursor || after.Duplicates != 1 || len(after.Seen) != 1 {
		t.Fatalf("checkpoint after replay = %+v; want retained cursor/receipt and one duplicate", after)
	}
}

func TestReferenceWakeRepositoryReadFailureBlocksProviderFetchAndWake(t *testing.T) {
	ctx := context.Background()
	provider := newSyntheticMailbox()
	if err := provider.Connect(ctx); err != nil {
		t.Fatalf("synthetic provider Connect() = %v, want nil", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	repository := newFakeReferenceWakeRepository()
	consumer, err := NewSyntheticReferenceWakeConsumerWithRepository(ctx, provider, wakes, repository)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumerWithRepository() = %v, want nil", err)
	}
	fetchesBefore := syntheticMailboxFetchCount(provider)
	repository.setReadError(errors.New("synthetic checkpoint read failure"))
	result, err := consumer.Sync(ctx)
	if !errors.Is(err, ErrReferenceWakeRepositoryUnavailable) || result.Connector.CursorAvailable || len(result.Events) != 0 {
		t.Fatalf("Sync(repository read failure) = (%+v, %v), want unavailable with no trusted cursor or receipt", result, err)
	}
	if fetchesAfter := syntheticMailboxFetchCount(provider); fetchesAfter != fetchesBefore || len(wakes.Overview().Events) != 0 {
		t.Fatalf("repository read failure reached provider/wake: fetches %d->%d events=%d; want no activity", fetchesBefore, fetchesAfter, len(wakes.Overview().Events))
	}
}

func syntheticMailboxFetchCount(provider *syntheticMailbox) int {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return provider.fetchCalls
}

func TestReferenceWakeRepositoryWriteFailureKeepsPendingAndReplayDoesNotWakeTwice(t *testing.T) {
	ctx := context.Background()
	provider := newSyntheticMailbox()
	if err := provider.Connect(ctx); err != nil {
		t.Fatalf("synthetic provider Connect() = %v, want nil", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	repository := newFakeReferenceWakeRepository()
	consumer, err := NewSyntheticReferenceWakeConsumerWithRepository(ctx, provider, wakes, repository)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumerWithRepository() = %v, want nil", err)
	}

	// Failure on the first (pending) write must happen before the wake sink.
	repository.failCommitAt(1)
	blocked, err := consumer.Sync(ctx)
	if !errors.Is(err, ErrReferenceWakeRepositoryUnavailable) || len(blocked.Events) != 0 || len(wakes.Overview().Events) != 0 {
		t.Fatalf("Sync(failed pending write) = (%+v, %v), want fail-closed before any wake", blocked, err)
	}
	if state := repository.storedCheckpoint(); state.Revision != 0 || len(state.Pending) != 0 || state.Cursor != "" || consumer.cursor != "" {
		t.Fatalf("checkpoint after failed pending write = %+v consumer cursor=%q; want no advance", state, consumer.cursor)
	}

	// Failure of the receipt write leaves the already-sent reference pending.
	repository.failCommitAt(2)
	uncertain, err := consumer.Sync(ctx)
	if !errors.Is(err, ErrReferenceWakeRepositoryUnavailable) || len(uncertain.Events) != 0 {
		t.Fatalf("Sync(failed receipt write) = (%+v, %v), want unavailable and no false success receipt", uncertain, err)
	}
	pending := repository.storedCheckpoint()
	if pending.Revision != 1 || len(pending.Pending) != 1 || len(pending.Seen) != 0 || pending.Cursor != "" || len(wakes.Overview().Events) != 1 {
		t.Fatalf("checkpoint after failed receipt write = %+v wakes=%d; want pending marker, no cursor advance, one ambiguous wake", pending, len(wakes.Overview().Events))
	}

	reopened, err := NewSyntheticReferenceWakeConsumerWithRepository(ctx, provider, wakes, repository.reopen())
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumerWithRepository(pending reopen) = %v, want nil", err)
	}
	recovered, err := reopened.Sync(ctx)
	if err != nil || recovered.Accepted != 0 || recovered.Duplicates != 1 || len(recovered.Events) != 1 || !recovered.Events[0].Duplicate {
		t.Fatalf("reopened Sync(pending recovery) = (%+v, %v), want same wake receipt as a duplicate", recovered, err)
	}
	if state := repository.storedCheckpoint(); len(state.Pending) != 0 || len(state.Seen) != 1 || state.Cursor != "synthetic-cursor-001" || state.Duplicates != 1 {
		t.Fatalf("checkpoint after pending recovery = %+v; want receipt and cursor committed once", state)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) == 0 {
		t.Fatalf("wake coordinator after pending recovery has %d events/%d requests; want one event and no replay wake", len(overview.Events), len(overview.WakeRequests))
	}
}

func TestSyntheticMailboxManagerUsesInjectedReferenceWakeRepository(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	repository := newFakeReferenceWakeRepository()
	manager, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository() = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() = %v, want nil", err)
	}
	receipt, err := manager.SyncReferenceOnly(context.Background())
	if err != nil || receipt.Accepted != 1 || len(receipt.Events) != 1 {
		t.Fatalf("Manager.SyncReferenceOnly() = (%+v, %v), want one injected-repository wake", receipt, err)
	}
	if state := repository.storedCheckpoint(); state.Cursor != "synthetic-cursor-001" || len(state.Seen) != 1 {
		t.Fatalf("manager repository checkpoint = %+v, want persisted synthetic cursor/receipt", state)
	}
}

func TestSyntheticMailboxManagerReopensExactReferenceReplayWithoutSecondWake(t *testing.T) {
	ctx := context.Background()
	wakes := agentcontext.NewWakeCoordinator()
	repository := newFakeReferenceWakeRepository()

	firstManager, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository(first) = %v, want nil", err)
	}
	if _, err := firstManager.Connect(ctx); err != nil {
		t.Fatalf("first manager Connect() = %v, want nil", err)
	}
	first, err := firstManager.SyncReferenceOnly(ctx)
	if err != nil || first.Mode != "reference_only" || first.Accepted != 1 || first.Duplicates != 0 || len(first.Events) != 1 {
		t.Fatalf("first manager SyncReferenceOnly() = (%+v, %v), want one accepted reference receipt", first, err)
	}
	firstWakeOverview := wakes.Overview()

	reopenedManager, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository.reopen())
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository(reopened) = %v, want nil", err)
	}
	if _, err := reopenedManager.Connect(ctx); err != nil {
		t.Fatalf("reopened manager Connect() = %v, want nil", err)
	}
	provider, ok := reopenedManager.provider.(*syntheticMailbox)
	if !ok {
		t.Fatalf("reopened manager provider type = %T, want *syntheticMailbox", reopenedManager.provider)
	}
	provider.replayNextFetch()
	replayed, err := reopenedManager.SyncReferenceOnly(ctx)
	if err != nil || replayed.Mode != "reference_only" || replayed.Accepted != 0 || replayed.Duplicates != 1 ||
		len(replayed.Events) != 1 || !replayed.Events[0].Duplicate || replayed.Events[0].EventID != first.Events[0].EventID {
		t.Fatalf("reopened manager exact replay = (%+v, %v), want same wake receipt once as duplicate", replayed, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != len(firstWakeOverview.Events) || len(overview.WakeRequests) != len(firstWakeOverview.WakeRequests) {
		t.Fatalf("wake state after reopened manager replay has %d events/%d requests, want unchanged %d/%d", len(overview.Events), len(overview.WakeRequests), len(firstWakeOverview.Events), len(firstWakeOverview.WakeRequests))
	}
	state := repository.storedCheckpoint()
	if state.Cursor != "synthetic-cursor-001" || len(state.Seen) != 1 || len(state.Pending) != 0 || state.Accepted != 1 || state.Duplicates != 1 {
		t.Fatalf("checkpoint after reopened manager replay = %+v, want one accepted reference, one duplicate, and unchanged cursor", state)
	}
}

func TestSyntheticMailboxManagerFailsClosedOnCheckpointReadAndWriteFailure(t *testing.T) {
	ctx := context.Background()

	t.Run("checkpoint read failure", func(t *testing.T) {
		wakes := agentcontext.NewWakeCoordinator()
		repository := newFakeReferenceWakeRepository()
		manager, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository)
		if err != nil {
			t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository() = %v, want nil", err)
		}
		if _, err := manager.Connect(ctx); err != nil {
			t.Fatalf("manager Connect() = %v, want nil", err)
		}
		provider := manager.provider.(*syntheticMailbox)
		fetchesBefore := syntheticMailboxFetchCount(provider)
		repository.setReadError(errors.New("synthetic checkpoint read failure"))
		result, err := manager.SyncReferenceOnly(ctx)
		if !errors.Is(err, ErrReferenceWakeRepositoryUnavailable) || result.Mode != "reference_only" || len(result.Events) != 0 || result.Connector.CursorAvailable {
			t.Fatalf("manager SyncReferenceOnly(read failure) = (%+v, %v), want unavailable with no cursor or receipt", result, err)
		}
		if after := syntheticMailboxFetchCount(provider); after != fetchesBefore || len(wakes.Overview().Events) != 0 {
			t.Fatalf("checkpoint read failure reached provider/wake: fetches %d->%d events=%d, want no activity", fetchesBefore, after, len(wakes.Overview().Events))
		}
		if status := manager.Snapshot(); status.State != StateUnavailable || status.CursorAvailable || status.AcceptedEventCount != 0 {
			t.Fatalf("manager status after checkpoint read failure = %+v, want unavailable with no trusted state", status)
		}
	})

	t.Run("pending checkpoint write failure", func(t *testing.T) {
		wakes := agentcontext.NewWakeCoordinator()
		repository := newFakeReferenceWakeRepository()
		repository.failCommitAt(1)
		manager, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository)
		if err != nil {
			t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository() = %v, want nil", err)
		}
		if _, err := manager.Connect(ctx); err != nil {
			t.Fatalf("manager Connect() = %v, want nil", err)
		}
		result, err := manager.SyncReferenceOnly(ctx)
		if !errors.Is(err, ErrReferenceWakeRepositoryUnavailable) || result.Mode != "reference_only" || len(result.Events) != 0 || result.Connector.CursorAvailable || result.Connector.AcceptedEventCount != 0 {
			t.Fatalf("manager SyncReferenceOnly(pending write failure) = (%+v, %v), want no receipt/cursor/success", result, err)
		}
		if state := repository.storedCheckpoint(); state.Revision != 0 || state.Cursor != "" || len(state.Pending) != 0 || len(state.Seen) != 0 {
			t.Fatalf("checkpoint after failed pending write = %+v, want unchanged state", state)
		}
		if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
			t.Fatalf("wake state after failed pending write has %d events/%d requests, want none", len(overview.Events), len(overview.WakeRequests))
		}
	})

	t.Run("receipt checkpoint write failure recovers without a second wake", func(t *testing.T) {
		wakes := agentcontext.NewWakeCoordinator()
		repository := newFakeReferenceWakeRepository()
		manager, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository)
		if err != nil {
			t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository() = %v, want nil", err)
		}
		if _, err := manager.Connect(ctx); err != nil {
			t.Fatalf("manager Connect() = %v, want nil", err)
		}
		repository.failCommitAt(2)
		uncertain, err := manager.SyncReferenceOnly(ctx)
		if !errors.Is(err, ErrReferenceWakeRepositoryUnavailable) || uncertain.Mode != "reference_only" || len(uncertain.Events) != 0 || uncertain.Connector.CursorAvailable || uncertain.Connector.AcceptedEventCount != 0 {
			t.Fatalf("manager SyncReferenceOnly(receipt write failure) = (%+v, %v), want uncertain result without success receipt/cursor", uncertain, err)
		}
		pending := repository.storedCheckpoint()
		if pending.Revision != 1 || pending.Cursor != "" || len(pending.Pending) != 1 || len(pending.Seen) != 0 || len(wakes.Overview().Events) != 1 {
			t.Fatalf("checkpoint after receipt write failure = %+v wakes=%d, want pending reference and one ambiguous wake", pending, len(wakes.Overview().Events))
		}

		reopened, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository.reopen())
		if err != nil {
			t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository(pending reopen) = %v, want nil", err)
		}
		if _, err := reopened.Connect(ctx); err != nil {
			t.Fatalf("reopened manager Connect() = %v, want nil", err)
		}
		recovered, err := reopened.SyncReferenceOnly(ctx)
		if err != nil || recovered.Accepted != 0 || recovered.Duplicates != 1 || len(recovered.Events) != 1 || !recovered.Events[0].Duplicate {
			t.Fatalf("reopened manager SyncReferenceOnly(pending recovery) = (%+v, %v), want duplicate receipt without second wake", recovered, err)
		}
		if overview := wakes.Overview(); len(overview.Events) != 1 {
			t.Fatalf("wake events after recovered receipt checkpoint = %d, want original single event", len(overview.Events))
		}
		state := repository.storedCheckpoint()
		if state.Cursor != "synthetic-cursor-001" || len(state.Pending) != 0 || len(state.Seen) != 1 || state.Accepted != 0 || state.Duplicates != 1 {
			t.Fatalf("checkpoint after recovered receipt = %+v, want recovered duplicate and cursor", state)
		}
	})
}
