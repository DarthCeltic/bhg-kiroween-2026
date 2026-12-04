package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestPaperlessReferenceWakeRepositoryReopensCommittedCursorWithoutAnotherWake(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "paperless-reference-wake.db")
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("commitments-reviewer", []string{connectors.PaperlessChangeWakeKind}); err != nil {
		t.Fatalf("SetAgentSubscriptions(source-change) = %v, want nil", err)
	}

	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	firstRepository, err := NewPaperlessReferenceWakeRepository(firstStore)
	if err != nil {
		t.Fatalf("NewPaperlessReferenceWakeRepository(first store) = %v, want nil", err)
	}
	if got := firstRepository.ReferenceWakePersistenceMode(); got != connectors.ReferenceWakePersistenceCandidate {
		t.Fatalf("ReferenceWakePersistenceMode() = %q, want unqualified service-store candidate", got)
	}
	firstPilot, err := connectors.NewSyntheticPaperlessPilotWithReferenceWakeRepository(wakes, firstRepository)
	if err != nil {
		t.Fatalf("NewSyntheticPaperlessPilotWithReferenceWakeRepository(first) = %v, want nil", err)
	}
	if _, err := firstPilot.Connect(ctx, true); err != nil {
		t.Fatalf("Connect(synthetic) = %v, want nil", err)
	}
	first, err := firstPilot.SyncDocumentChanges(ctx)
	if err != nil || first.Accepted != 1 || first.Duplicates != 0 || len(first.Events) != 1 {
		t.Fatalf("SyncDocumentChanges(first) = (%+v, %v), want one accepted synthetic change", first, err)
	}
	initialWake := wakes.Overview()
	if len(initialWake.Events) != 1 || len(initialWake.WakeRequests) != 1 {
		t.Fatalf("wake state after first sync = %d events/%d requests, want one scoped wake", len(initialWake.Events), len(initialWake.WakeRequests))
	}
	checkpoint, err := firstRepository.Snapshot(ctx)
	if err != nil || checkpoint.StoreID == "" || checkpoint.Revision == 0 || checkpoint.Cursor == "" ||
		checkpoint.ConnectorID != connectors.PaperlessSyntheticID || checkpoint.EventSource != connectors.PaperlessSyntheticSource ||
		len(checkpoint.Seen) != 1 || len(checkpoint.Pending) != 0 || checkpoint.Accepted != 1 {
		t.Fatalf("Snapshot(after first sync) = (%+v, %v), want committed metadata-only cursor and receipt", checkpoint, err)
	}
	var payload []byte
	if err := firstStore.conn.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_reference_wake WHERE singleton = 1`).Scan(&payload); err != nil {
		t.Fatalf("read synthetic reference-wake checkpoint payload: %v", err)
	}
	for _, forbidden := range []string{"Café technicians receive $17", "Synthetic Café rate policy", "source text", "passage quote", "provider token"} {
		if strings.Contains(string(payload), forbidden) {
			t.Errorf("persisted reference-wake payload contains excluded fixture content %q", forbidden)
		}
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("Close(before reopen) = %v, want nil", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopenedRepository, err := NewPaperlessReferenceWakeRepository(reopenedStore)
	if err != nil {
		t.Fatalf("NewPaperlessReferenceWakeRepository(reopened store) = %v, want nil", err)
	}
	reopenedPilot, err := connectors.NewSyntheticPaperlessPilotWithReferenceWakeRepository(wakes, reopenedRepository)
	if err != nil {
		t.Fatalf("NewSyntheticPaperlessPilotWithReferenceWakeRepository(reopened) = %v, want exact checkpoint recovery", err)
	}
	if _, err := reopenedPilot.Connect(ctx, true); err != nil {
		t.Fatalf("Connect(reopened synthetic provider) = %v, want nil", err)
	}
	replayed, err := reopenedPilot.SyncDocumentChanges(ctx)
	if err != nil || replayed.Accepted != 0 || replayed.Duplicates != 0 || len(replayed.Events) != 0 {
		t.Fatalf("SyncDocumentChanges(after cursor reopen) = (%+v, %v), want no repeated page or event", replayed, err)
	}
	if after := wakes.Overview(); len(after.Events) != len(initialWake.Events) || len(after.WakeRequests) != len(initialWake.WakeRequests) {
		t.Fatalf("wake state after repository reopen = %d events/%d requests, want unchanged %d/%d", len(after.Events), len(after.WakeRequests), len(initialWake.Events), len(initialWake.WakeRequests))
	}
	final, err := reopenedRepository.Snapshot(ctx)
	if err != nil || final.StoreID != checkpoint.StoreID || final.Cursor != checkpoint.Cursor || len(final.Seen) != 1 || len(final.Pending) != 0 {
		t.Fatalf("Snapshot(after replay) = (%+v, %v), want same committed cursor and receipt", final, err)
	}
}

func TestPaperlessReferenceWakeRepositoryRecoversPendingReceiptAfterReopenWithoutSecondWake(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "paperless-reference-wake-pending.db")
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("commitments-reviewer", []string{connectors.PaperlessChangeWakeKind}); err != nil {
		t.Fatalf("SetAgentSubscriptions(source-change) = %v, want nil", err)
	}

	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	baseRepository, err := NewPaperlessReferenceWakeRepository(firstStore)
	if err != nil {
		t.Fatalf("NewPaperlessReferenceWakeRepository() = %v, want nil", err)
	}
	failingRepository := &failPaperlessReferenceWakeCommit{ReferenceWakeStateRepository: baseRepository, failAt: 2}
	firstPilot, err := connectors.NewSyntheticPaperlessPilotWithReferenceWakeRepository(wakes, failingRepository)
	if err != nil {
		t.Fatalf("NewSyntheticPaperlessPilotWithReferenceWakeRepository(first) = %v, want nil", err)
	}
	if _, err := firstPilot.Connect(ctx, true); err != nil {
		t.Fatalf("Connect(synthetic) = %v, want nil", err)
	}
	uncertain, err := firstPilot.SyncDocumentChanges(ctx)
	if !errors.Is(err, connectors.ErrReferenceWakeRepositoryUnavailable) || len(uncertain.Events) != 0 {
		t.Fatalf("SyncDocumentChanges(failed receipt commit) = (%+v, %v), want UNKNOWN/fail-closed with no success receipt", uncertain, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("wake state after uncertain receipt = %d events/%d requests, want exactly one already-accepted synthetic wake", len(overview.Events), len(overview.WakeRequests))
	}
	pending, err := baseRepository.Snapshot(ctx)
	if err != nil || pending.Revision == 0 || pending.Cursor != "" || len(pending.Pending) != 1 || len(pending.Seen) != 0 {
		t.Fatalf("Snapshot(after uncertain receipt) = (%+v, %v), want durable pending reference and unchanged cursor", pending, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("Close(before pending recovery) = %v, want nil", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopenedRepository, err := NewPaperlessReferenceWakeRepository(reopenedStore)
	if err != nil {
		t.Fatalf("NewPaperlessReferenceWakeRepository(reopened) = %v, want nil", err)
	}
	reopenedPilot, err := connectors.NewSyntheticPaperlessPilotWithReferenceWakeRepository(wakes, reopenedRepository)
	if err != nil {
		t.Fatalf("NewSyntheticPaperlessPilotWithReferenceWakeRepository(reopened) = %v, want pending receipt recovery", err)
	}
	if _, err := reopenedPilot.Connect(ctx, true); err != nil {
		t.Fatalf("Connect(reopened synthetic provider) = %v, want nil", err)
	}
	recovered, err := reopenedPilot.SyncDocumentChanges(ctx)
	if err != nil || recovered.Accepted != 0 || recovered.Duplicates == 0 || len(recovered.Events) == 0 {
		t.Fatalf("SyncDocumentChanges(recover pending receipt) = (%+v, %v), want duplicate receipt recovery", recovered, err)
	}
	existingEventID := wakes.Overview().Events[0].ID
	for _, receipt := range recovered.Events {
		if !receipt.Duplicate || receipt.EventID != existingEventID {
			t.Errorf("recovered receipt = %+v, want duplicate receipt for existing event %q", receipt, existingEventID)
		}
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("wake state after pending recovery = %d events/%d requests, want unchanged single wake", len(overview.Events), len(overview.WakeRequests))
	}
	final, err := reopenedRepository.Snapshot(ctx)
	if err != nil || final.Cursor == "" || len(final.Pending) != 0 || len(final.Seen) != 1 || final.Accepted != 0 {
		t.Fatalf("Snapshot(after pending recovery) = (%+v, %v), want committed cursor/receipt and no pending work", final, err)
	}
}

func TestPaperlessReferenceWakeRepositoryRejectsStaleWrongStoreCorruptAndClosedState(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "paperless-reference-wake-integrity.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	repository, err := NewPaperlessReferenceWakeRepository(store)
	if err != nil {
		t.Fatalf("NewPaperlessReferenceWakeRepository() = %v, want nil", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot(initial) = %v, want nil", err)
	}
	next := initial
	next.Cursor = "paperless-synthetic-change-page-v1"
	next.CursorHistory = []string{next.Cursor}
	committed, err := repository.Commit(ctx, initial.StoreID, initial.Revision, next)
	if err != nil || committed.Revision != initial.Revision+1 {
		t.Fatalf("Commit(initial cursor) = (%+v, %v), want one revision advance", committed, err)
	}

	stale := initial
	if _, err := repository.Commit(ctx, initial.StoreID, initial.Revision, stale); !errors.Is(err, connectors.ErrReferenceWakeRepositoryConflict) {
		t.Fatalf("Commit(stale revision) = %v, want reference-wake revision conflict", err)
	}
	wrongStore := committed
	wrongStore.StoreID = "synthetic-other-store"
	if _, err := repository.Commit(ctx, wrongStore.StoreID, committed.Revision, wrongStore); !errors.Is(err, connectors.ErrReferenceWakeRepositoryConflict) {
		t.Fatalf("Commit(wrong store binding) = %v, want reference-wake store conflict", err)
	}
	unchanged, err := repository.Snapshot(ctx)
	if err != nil || unchanged.Revision != committed.Revision || unchanged.Cursor != committed.Cursor {
		t.Fatalf("Snapshot(after stale/wrong-store writes) = (%+v, %v), want unchanged committed state", unchanged, err)
	}

	if _, err := store.conn.ExecContext(ctx, `UPDATE bhg_private_personal_reference_wake SET payload_sha256 = ? WHERE singleton = 1`, strings.Repeat("0", 64)); err != nil {
		t.Fatalf("tamper synthetic checkpoint digest: %v", err)
	}
	if _, err := repository.Snapshot(ctx); !errors.Is(err, connectors.ErrReferenceWakeRepositoryCorrupt) {
		t.Fatalf("Snapshot(corrupt checkpoint digest) = %v, want fail-closed corruption", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close(corrupt store) = %v, want nil", err)
	}
	if _, err := repository.Snapshot(ctx); !errors.Is(err, connectors.ErrReferenceWakeRepositoryUnavailable) {
		t.Fatalf("Snapshot(closed store) = %v, want unavailable", err)
	}
}

type failPaperlessReferenceWakeCommit struct {
	connectors.ReferenceWakeStateRepository
	failAt int
	calls  int
}

func (repository *failPaperlessReferenceWakeCommit) Commit(ctx context.Context, storeID string, revision uint64, next connectors.ReferenceWakeCheckpoint) (connectors.ReferenceWakeCheckpoint, error) {
	repository.calls++
	if repository.calls == repository.failAt {
		return connectors.ReferenceWakeCheckpoint{}, errors.New("synthetic receipt checkpoint interruption")
	}
	return repository.ReferenceWakeStateRepository.Commit(ctx, storeID, revision, next)
}

func (repository *failPaperlessReferenceWakeCommit) ReferenceWakePersistenceMode() string {
	return connectors.ReferenceWakePersistenceCandidate
}
