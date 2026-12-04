package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

func TestReplayCheckpointSurvivesRepositoryReopenAndSuppressesDuplicateWake(t *testing.T) {
	ctx := context.Background()
	wakes := agentcontext.NewWakeCoordinator()
	disk := newFakeReplayDisk(t)
	repository := disk.open()
	provider := newSyntheticMailbox()
	manager, err := NewManagerWithReplayRepository(ctx, provider, wakes, repository)
	if err != nil {
		t.Fatalf("NewManagerWithReplayRepository() error = %v, want nil", err)
	}
	if _, err := manager.Connect(ctx); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	first, err := manager.Sync(ctx)
	if err != nil {
		t.Fatalf("Manager.Sync(first) error = %v, want nil", err)
	}
	if first.Accepted != 1 || first.Duplicates != 0 || len(first.Events) != 1 {
		t.Fatalf("Manager.Sync(first) = %+v, want one accepted synthetic event", first)
	}
	firstWakeCount := len(wakes.Overview().WakeRequests)
	if firstWakeCount == 0 {
		t.Fatal("first synthetic event created no scoped wake; test needs an observable wake")
	}
	if got := first.Connector; !got.SessionOnly || got.ReplayPersistence != ReplayPersistenceRepositoryBackedUnqualified || got.CredentialsLoaded {
		t.Errorf("first connector status = %+v, want process-only event state, an unqualified repository checkpoint and no credentials", got)
	}

	checkpoint := disk.read(t, SyntheticMailboxID)
	encoded, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatalf("json.Marshal(checkpoint) error = %v", err)
	}
	for _, forbidden := range []string{
		"synthetic-mailbox-message-001",
		"Synthetic agreement message",
		"BHG connector lifecycle sample",
	} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("replay checkpoint contains provider content or raw external ID %q", forbidden)
		}
	}
	if len(checkpoint.Events) != 1 || checkpoint.Cursor != "synthetic-cursor-001" || checkpoint.Revision != 1 {
		t.Fatalf("persisted replay checkpoint = %+v, want one event and revision 1", checkpoint)
	}
	repository.close()

	reopenedRepository := disk.open()
	reopenedProvider := newSyntheticMailbox()
	reopenedProvider.replayNextFetch()
	reopened, err := NewManagerWithReplayRepository(ctx, reopenedProvider, wakes, reopenedRepository)
	if err != nil {
		t.Fatalf("NewManagerWithReplayRepository(reopened) error = %v, want nil", err)
	}
	if snapshot := reopened.Snapshot(); snapshot.CursorAvailable != true || !snapshot.SessionOnly || snapshot.ReplayPersistence != ReplayPersistenceRepositoryBackedUnqualified {
		t.Errorf("reopened manager status = %+v, want cursor restored with process-session data still separate", snapshot)
	}
	if _, err := reopened.Connect(ctx); err != nil {
		t.Fatalf("reopened Manager.Connect() error = %v, want nil", err)
	}
	second, err := reopened.Sync(ctx)
	if err != nil {
		t.Fatalf("reopened Manager.Sync(replay) error = %v, want nil", err)
	}
	if second.Accepted != 0 || second.Duplicates != 1 || len(second.Events) != 1 || !second.Events[0].Duplicate || second.Events[0].EventID != first.Events[0].EventID {
		t.Errorf("reopened replay = %+v, want the same event as one duplicate and no acceptance", second)
	}
	if got := len(wakes.Overview().WakeRequests); got != firstWakeCount {
		t.Errorf("wake count after exact replay = %d, want unchanged at %d", got, firstWakeCount)
	}
	if provenance, ok := reopened.Provenance(first.Events[0].EventID); !ok || provenance.ExternalID != "" || !validSHA256(provenance.ExternalIDSHA256) {
		t.Errorf("reopened provenance = (%+v, %t), want the hashed external identity only", provenance, ok)
	}
}

func TestCheckpointWriteFailureDoesNotAdvanceAndRetryDoesNotDuplicateWake(t *testing.T) {
	ctx := context.Background()
	wakes := agentcontext.NewWakeCoordinator()
	disk := newFakeReplayDisk(t)
	repository := disk.open()
	manager, err := NewManagerWithReplayRepository(ctx, newSyntheticMailbox(), wakes, repository)
	if err != nil {
		t.Fatalf("NewManagerWithReplayRepository() error = %v, want nil", err)
	}
	if _, err := manager.Connect(ctx); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	disk.failNextWrite = errors.New("synthetic checkpoint write failure")
	failed, err := manager.Sync(ctx)
	if !errors.Is(err, ErrReplayRepositoryUnavailable) {
		t.Fatalf("Manager.Sync(first) error = %v, want ErrReplayRepositoryUnavailable", err)
	}
	if len(failed.Events) != 0 || failed.Accepted != 0 || failed.Duplicates != 0 || failed.Connector.CursorAvailable || failed.Connector.AcceptedEventCount != 0 || failed.Connector.LastErrorCode != "replay_checkpoint_failed" {
		t.Errorf("Manager.Sync(first) receipt = %+v, want no reported progress and no cursor movement", failed)
	}
	firstWakeCount := len(wakes.Overview().WakeRequests)
	if firstWakeCount == 0 || len(wakes.Overview().Events) != 1 {
		t.Fatalf("first intake produced events=%d wakes=%d, want one wake-producing event before failed checkpoint", len(wakes.Overview().Events), firstWakeCount)
	}

	retried, err := manager.Sync(ctx)
	if err != nil {
		t.Fatalf("Manager.Sync(retry) error = %v, want nil", err)
	}
	if retried.Accepted != 0 || retried.Duplicates != 1 || len(retried.Events) != 1 || retried.Events[0].EventID == "" {
		t.Errorf("Manager.Sync(retry) = %+v, want one duplicate receipt for the existing event", retried)
	}
	if got := len(wakes.Overview().WakeRequests); got != firstWakeCount {
		t.Errorf("wake count after retry = %d, want unchanged at %d", got, firstWakeCount)
	}
	if snapshot := manager.Snapshot(); !snapshot.CursorAvailable || snapshot.LastErrorCode != "" {
		t.Errorf("Manager.Snapshot() after retry = %+v, want committed cursor and cleared error", snapshot)
	}
}

func TestReplayRepositoryRejectsCorruptAndStaleCheckpointState(t *testing.T) {
	t.Run("corrupt load fails closed", func(t *testing.T) {
		disk := newFakeReplayDisk(t)
		if err := disk.writeRaw(ReplayCheckpoint{
			Version: ReplayCheckpointVersion, ConnectorID: SyntheticMailboxID, Revision: 1,
			Cursor: "invalid\x00cursor", CursorHistory: []string{"invalid\x00cursor"},
			Events: []ReplayEventCheckpoint{},
		}); err != nil {
			t.Fatalf("write corrupt checkpoint fixture: %v", err)
		}
		wakes := agentcontext.NewWakeCoordinator()
		manager, err := NewManagerWithReplayRepository(context.Background(), newSyntheticMailbox(), wakes, disk.open())
		if manager != nil || !errors.Is(err, ErrReplayCheckpointCorrupt) {
			t.Fatalf("NewManagerWithReplayRepository(corrupt) = (%v, %v), want nil manager and ErrReplayCheckpointCorrupt", manager, err)
		}
		if overview := wakes.Overview(); len(overview.Events) != 0 {
			t.Errorf("corrupt checkpoint load created %d events, want none", len(overview.Events))
		}
	})

	t.Run("duplicate checkpoint fields fail closed", func(t *testing.T) {
		disk := newFakeReplayDisk(t)
		if err := disk.writeRawBytes([]byte(`{"version":1,"version":1,"connector_id":"synthetic-mailbox","revision":0,"cursor":"","cursor_history":[],"events":[],"accepted_event_count":0,"duplicate_event_count":0}`)); err != nil {
			t.Fatalf("write duplicate-field checkpoint fixture: %v", err)
		}
		manager, err := NewManagerWithReplayRepository(context.Background(), newSyntheticMailbox(), agentcontext.NewWakeCoordinator(), disk.open())
		if manager != nil || !errors.Is(err, ErrReplayCheckpointCorrupt) {
			t.Fatalf("NewManagerWithReplayRepository(duplicate fields) = (%v, %v), want nil manager and ErrReplayCheckpointCorrupt", manager, err)
		}
	})

	t.Run("stale repository revision blocks the manager", func(t *testing.T) {
		ctx := context.Background()
		disk := newFakeReplayDisk(t)
		wakes := agentcontext.NewWakeCoordinator()
		first, err := NewManagerWithReplayRepository(ctx, newSyntheticMailbox(), wakes, disk.open())
		if err != nil {
			t.Fatalf("first NewManagerWithReplayRepository() error = %v", err)
		}
		staleProvider := &countingProvider{Provider: newSyntheticMailbox()}
		stale, err := NewManagerWithReplayRepository(ctx, staleProvider, wakes, disk.open())
		if err != nil {
			t.Fatalf("stale NewManagerWithReplayRepository() error = %v", err)
		}
		if _, err := first.Connect(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := stale.Connect(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := first.Sync(ctx); err != nil {
			t.Fatalf("first Manager.Sync() error = %v", err)
		}
		receipt, err := stale.Sync(ctx)
		if !errors.Is(err, ErrReplayRepositoryConflict) {
			t.Fatalf("stale Manager.Sync() error = %v, want ErrReplayRepositoryConflict", err)
		}
		if len(receipt.Events) != 0 || receipt.Connector.State != StateUnavailable || receipt.Connector.CursorAvailable || receipt.Connector.LastErrorCode != "replay_checkpoint_conflict" {
			t.Errorf("stale manager result = %+v, want no reported frontier, unavailable state and explicit conflict", receipt)
		}
		if got := len(wakes.Overview().WakeRequests); got != 2 {
			t.Errorf("wake count after stale CAS = %d, want original two wakes only", got)
		}
		if staleProvider.fetches != 1 {
			t.Fatalf("stale provider fetches = %d, want one before conflict", staleProvider.fetches)
		}
		if _, err := stale.Sync(ctx); !errors.Is(err, ErrReplayRepositoryConflict) {
			t.Errorf("stale Manager.Sync(retry) error = %v, want ErrReplayRepositoryConflict", err)
		}
		if staleProvider.fetches != 1 {
			t.Errorf("stale provider fetches after conflict = %d, want no further provider reads", staleProvider.fetches)
		}
	})
}

// fakeReplayDisk is a temporary, synthetic-only JSON file backing shared by
// newly opened test handles. It tests on-disk repository reopen semantics, not
// qualified product storage, same-user isolation, or process-wide atomicity.
type fakeReplayDisk struct {
	mu            sync.Mutex
	path          string
	failNextWrite error
}

type fakeReplayRepository struct {
	disk   *fakeReplayDisk
	closed bool
}

type countingProvider struct {
	Provider
	fetches int
}

func (provider *countingProvider) Fetch(ctx context.Context, cursor string) (Page, error) {
	provider.fetches++
	return provider.Provider.Fetch(ctx, cursor)
}

func newFakeReplayDisk(t *testing.T) *fakeReplayDisk {
	t.Helper()
	return &fakeReplayDisk{path: filepath.Join(t.TempDir(), "synthetic-replay-checkpoint.json")}
}

func (disk *fakeReplayDisk) open() *fakeReplayRepository {
	return &fakeReplayRepository{disk: disk}
}

func (repository *fakeReplayRepository) close() {
	repository.closed = true
}

func (repository *fakeReplayRepository) Load(ctx context.Context, connectorID string) (ReplayCheckpoint, error) {
	if repository.closed {
		return ReplayCheckpoint{}, errors.New("synthetic repository handle is closed")
	}
	if err := ctx.Err(); err != nil {
		return ReplayCheckpoint{}, err
	}
	repository.disk.mu.Lock()
	defer repository.disk.mu.Unlock()
	return repository.disk.loadLocked(connectorID)
}

func (repository *fakeReplayRepository) CompareAndSwap(ctx context.Context, connectorID string, expectedRevision uint64, next ReplayCheckpoint) error {
	if repository.closed {
		return errors.New("synthetic repository handle is closed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	repository.disk.mu.Lock()
	defer repository.disk.mu.Unlock()
	if repository.disk.failNextWrite != nil {
		err := repository.disk.failNextWrite
		repository.disk.failNextWrite = nil
		return err
	}
	current, err := repository.disk.loadLocked(connectorID)
	if err != nil {
		return err
	}
	if current.Revision != expectedRevision {
		return ErrReplayRepositoryConflict
	}
	if next.Revision != expectedRevision+1 {
		return ErrReplayCheckpointCorrupt
	}
	if err := validateReplayCheckpoint(connectorID, next); err != nil {
		return err
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return os.WriteFile(repository.disk.path, encoded, 0o600)
}

func (disk *fakeReplayDisk) read(t *testing.T, connectorID string) ReplayCheckpoint {
	t.Helper()
	disk.mu.Lock()
	defer disk.mu.Unlock()
	checkpoint, err := disk.loadLocked(connectorID)
	if err != nil {
		t.Fatalf("load checkpoint fixture: %v", err)
	}
	return checkpoint
}

func (disk *fakeReplayDisk) loadLocked(connectorID string) (ReplayCheckpoint, error) {
	encoded, err := os.ReadFile(disk.path)
	if errors.Is(err, os.ErrNotExist) {
		return ReplayCheckpoint{
			Version: ReplayCheckpointVersion, ConnectorID: connectorID,
			CursorHistory: []string{}, Events: []ReplayEventCheckpoint{},
		}, nil
	}
	if err != nil {
		return ReplayCheckpoint{}, err
	}
	if len(encoded) > MaxReplayCheckpointBytes {
		return ReplayCheckpoint{}, ErrReplayCheckpointTooLarge
	}
	var checkpoint ReplayCheckpoint
	if err := strictjson.Decode(encoded, &checkpoint); err != nil {
		return ReplayCheckpoint{}, fmt.Errorf("%w: %v", ErrReplayCheckpointCorrupt, err)
	}
	if err := validateReplayCheckpoint(connectorID, checkpoint); err != nil {
		return ReplayCheckpoint{}, err
	}
	return cloneReplayCheckpoint(checkpoint), nil
}

func (disk *fakeReplayDisk) writeRaw(checkpoint ReplayCheckpoint) error {
	disk.mu.Lock()
	defer disk.mu.Unlock()
	encoded, err := json.Marshal(checkpoint)
	if err != nil {
		return err
	}
	return os.WriteFile(disk.path, encoded, 0o600)
}

func (disk *fakeReplayDisk) writeRawBytes(encoded []byte) error {
	disk.mu.Lock()
	defer disk.mu.Unlock()
	return os.WriteFile(disk.path, encoded, 0o600)
}
