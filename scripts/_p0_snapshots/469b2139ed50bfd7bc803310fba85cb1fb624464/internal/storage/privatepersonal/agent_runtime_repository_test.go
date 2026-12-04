package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestAgentRuntimeRepositoryReopensCommittedCheckpointWithoutReplayingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-agent-runtime.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	wakes, wakeID := newSyntheticAgentRuntimeWake(t)
	firstAdapter := &countingAgentRuntimeAdapter{}
	runtime, err := agents.NewPersistentRuntime(context.Background(), wakes, firstAdapter, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(first open) error = %v", err)
	}
	session, err := runtime.Queue(agentRuntimeQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Queue() error = %v", err)
	}
	oldGrantID := session.Grant.ID
	if _, err := runtime.Start(session.ID, oldGrantID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	checkpoint, err := runtime.Advance(context.Background(), session.ID, oldGrantID)
	if err != nil || checkpoint.State != agents.StateRunning || checkpoint.Step != 1 || checkpoint.InFlightStep != 0 || firstAdapter.calls != 1 {
		t.Fatalf("Advance(step 1) = %+v, error %v, calls %d; want one committed checkpoint", checkpoint, err, firstAdapter.calls)
	}
	paused, err := runtime.Pause(session.ID, oldGrantID)
	if err != nil || paused.State != agents.StatePaused {
		t.Fatalf("Pause() = %+v, error %v; want paused session", paused, err)
	}
	stored, err := store.LoadAgentSessions(context.Background())
	if err != nil || len(stored.Sessions) != 1 || stored.Sessions[0].Grant.ID != "" || stored.Sessions[0].Grant.State != agents.GrantRevoked {
		t.Fatalf("LoadAgentSessions() = %+v, error %v; want one durable session with no live grant", stored, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	store = openSyntheticStore(t, openTestDatabase(t, path))
	reopenedAdapter := &countingAgentRuntimeAdapter{}
	reopened, err := agents.NewPersistentRuntime(context.Background(), wakes, reopenedAdapter, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(reopen) error = %v", err)
	}
	recovered, err := reopened.Get(session.ID)
	if err != nil || recovered.State != agents.StatePaused || recovered.Step != 1 || recovered.Grant.ID != "" || recovered.Grant.State != agents.GrantRevoked {
		t.Fatalf("Get(recovered session) = %+v, error %v; want paused at step 1 with revoked grant", recovered, err)
	}
	if _, err := reopened.Queue(agentRuntimeQueueRequest(wakeID)); !errors.Is(err, agents.ErrSessionConflict) {
		t.Fatalf("Queue(replayed wake after reopen) error = %v, want ErrSessionConflict", err)
	}
	if _, err := reopened.Start(session.ID, oldGrantID); !errors.Is(err, agents.ErrGrantRevoked) {
		t.Fatalf("Start(old grant after reopen) error = %v, want ErrGrantRevoked", err)
	}
	if _, err := reopened.Reauthorize(session.ID, false); !errors.Is(err, agents.ErrInvalidRequest) {
		t.Fatalf("Reauthorize(without confirmation) error = %v, want ErrInvalidRequest", err)
	}
	reauthorized, err := reopened.Reauthorize(session.ID, true)
	if err != nil || reauthorized.Grant.ID == "" || reauthorized.Grant.ID == oldGrantID || reauthorized.Grant.State != agents.GrantActive {
		t.Fatalf("Reauthorize(exact stored scope) = %+v, error %v; want a fresh active grant", reauthorized, err)
	}
	if _, err := reopened.Resume(session.ID, reauthorized.Grant.ID); err != nil {
		t.Fatalf("Resume(reauthorized session) error = %v", err)
	}
	completed, err := reopened.Advance(context.Background(), session.ID, reauthorized.Grant.ID)
	if err != nil || completed.State != agents.StateCompleted || completed.Step != 2 || reopenedAdapter.calls != 1 {
		t.Fatalf("Advance(resumed step 2) = %+v, error %v, calls %d; want one step 2 execution", completed, err, reopenedAdapter.calls)
	}
	if overview := reopened.Overview(); overview.Retention != agents.PersistentSessionRetention || overview.Recovery != agents.PersistentSessionRecovery || overview.Qualification != agents.PersistentSessionQualification || overview.StoreID == "" {
		t.Fatalf("Overview() = %+v; want persistent candidate clearly marked unqualified", overview)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close reopened store: %v", err)
	}

	store = openSyntheticStore(t, openTestDatabase(t, path))
	thirdAdapter := &countingAgentRuntimeAdapter{}
	third, err := agents.NewPersistentRuntime(context.Background(), wakes, thirdAdapter, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(third open) error = %v", err)
	}
	final, err := third.Get(session.ID)
	if err != nil || final.State != agents.StateCompleted || final.Step != 2 || final.Result == nil || thirdAdapter.calls != 0 {
		t.Fatalf("Get(completed after third open) = %+v, error %v, adapter calls %d; want retained result without replay", final, err, thirdAdapter.calls)
	}
}

func TestAgentRuntimeRepositoryFailsInterruptedStepInsteadOfReplaying(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-agent-interrupted.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	wakes, wakeID := newSyntheticAgentRuntimeWake(t)
	runtime, err := agents.NewPersistentRuntime(context.Background(), wakes, &countingAgentRuntimeAdapter{}, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(first open) error = %v", err)
	}
	session, err := runtime.Queue(agentRuntimeQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Queue() error = %v", err)
	}
	started, err := runtime.Start(session.ID, session.Grant.ID)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	started.InFlightStep = 1
	started.UpdatedAt = time.Now().UTC()
	version, err := store.SaveAgentSession(context.Background(), runtime.Overview().StoreID, started.PersistenceRevision, started)
	if err != nil || version.SessionRevision != started.PersistenceRevision+1 {
		t.Fatalf("SaveAgentSession(interrupted intent) = %+v, error %v", version, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	store = openSyntheticStore(t, openTestDatabase(t, path))
	adapter := &countingAgentRuntimeAdapter{}
	recovered, err := agents.NewPersistentRuntime(context.Background(), wakes, adapter, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(reopen) error = %v", err)
	}
	failed, err := recovered.Get(session.ID)
	if err != nil || failed.State != agents.StateFailed || failed.FailureCode != "restart_interrupted_step" || failed.InFlightStep != 0 {
		t.Fatalf("Get(interrupted session) = %+v, error %v; want explicit failed interruption", failed, err)
	}
	if _, err := recovered.Advance(context.Background(), session.ID, started.Grant.ID); !errors.Is(err, agents.ErrSessionConflict) && !errors.Is(err, agents.ErrGrantRevoked) {
		t.Fatalf("Advance(interrupted session) error = %v, want closed terminal state", err)
	}
	if adapter.calls != 0 {
		t.Fatalf("adapter calls after reopen = %d; interrupted work must not replay", adapter.calls)
	}
}

func TestAgentRuntimeRepositoryPersistsCancellationAndRejectsMalformedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-agent-cancel.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	wakes, wakeID := newSyntheticAgentRuntimeWake(t)
	runtime, err := agents.NewPersistentRuntime(context.Background(), wakes, agents.SyntheticAdapter{}, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(first open) error = %v", err)
	}
	session, err := runtime.Queue(agentRuntimeQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Queue() error = %v", err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	cancelled, err := runtime.Cancel(session.ID)
	if err != nil || cancelled.State != agents.StateCancelled || cancelled.Grant.State != agents.GrantRevoked {
		t.Fatalf("Cancel() = %+v, error %v; want persisted cancelled/revoked state", cancelled, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}
	store = openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := agents.NewPersistentRuntime(context.Background(), wakes, agents.SyntheticAdapter{}, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(reopen) error = %v", err)
	}
	recovered, err := reopened.Get(session.ID)
	if err != nil || recovered.State != agents.StateCancelled || recovered.Grant.ID != "" || recovered.Grant.State != agents.GrantRevoked {
		t.Fatalf("Get(cancelled session after reopen) = %+v, error %v", recovered, err)
	}
	if err := store.conn.QueryRowContext(context.Background(), `SELECT session_id FROM bhg_private_personal_agent_sessions WHERE session_id = ?`, session.ID).Scan(&session.ID); err != nil {
		t.Fatalf("confirm persisted session before corruption: %v", err)
	}
	if _, err := store.conn.ExecContext(context.Background(), `UPDATE bhg_private_personal_agent_sessions SET payload = ? WHERE session_id = ?`, []byte(`{"state":"queued","state":"running"}`), session.ID); err != nil {
		t.Fatalf("corrupt synthetic test payload: %v", err)
	}
	if _, err := agents.NewPersistentRuntime(context.Background(), wakes, agents.SyntheticAdapter{}, store); !errors.Is(err, agents.ErrRepositoryCorrupt) {
		t.Fatalf("NewPersistentRuntime(corrupt payload) error = %v; want fail-closed corruption error", err)
	}
	if _, err := store.conn.ExecContext(context.Background(), `DROP TABLE bhg_private_personal_agent_sessions`); err != nil {
		t.Fatalf("drop synthetic session table for recovery test: %v", err)
	}
	if _, err := agents.NewPersistentRuntime(context.Background(), wakes, agents.SyntheticAdapter{}, store); !errors.Is(err, agents.ErrRepositoryCorrupt) {
		t.Fatalf("NewPersistentRuntime(partial schema) error = %v; want fail-closed corruption error", err)
	}
}

func TestAgentRuntimeRepositoryPersistsExplicitGrantRevocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-agent-revocation.db")
	store := openSyntheticStore(t, openTestDatabase(t, path))
	wakes, wakeID := newSyntheticAgentRuntimeWake(t)
	adapter := &countingAgentRuntimeAdapter{}
	runtime, err := agents.NewPersistentRuntime(context.Background(), wakes, adapter, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(first open) error = %v", err)
	}
	session, err := runtime.Queue(agentRuntimeQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Queue() error = %v", err)
	}
	grantID := session.Grant.ID
	if _, err := runtime.Start(session.ID, grantID); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	revoked, err := runtime.Revoke(session.ID, grantID)
	if err != nil || revoked.State != agents.StateCancelled || revoked.Grant.State != agents.GrantRevoked {
		t.Fatalf("Revoke() = %+v, error %v; want cancelled session with revoked scope", revoked, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	store = openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := agents.NewPersistentRuntime(context.Background(), wakes, adapter, store)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(reopen) error = %v", err)
	}
	recovered, err := reopened.Get(session.ID)
	if err != nil || recovered.State != agents.StateCancelled || recovered.Grant.ID != "" || recovered.Grant.State != agents.GrantRevoked {
		t.Fatalf("Get(revoked session after reopen) = %+v, error %v", recovered, err)
	}
	if _, err := reopened.Start(session.ID, grantID); !errors.Is(err, agents.ErrGrantRevoked) {
		t.Fatalf("Start(old revoked grant after reopen) error = %v, want ErrGrantRevoked", err)
	}
	if adapter.calls != 0 {
		t.Fatalf("adapter calls after revoked grant reopen = %d, want 0", adapter.calls)
	}
}

func newSyntheticAgentRuntimeWake(t *testing.T) (*agentcontext.WakeCoordinator, string) {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-agent-runtime-event", Subject: "Synthetic subject", Body: "Synthetic body"})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("Receive(synthetic event) = %d wakes, error %v", len(receipt.WakeRequests), err)
	}
	return wakes, receipt.WakeRequests[0].ID
}

func agentRuntimeQueueRequest(wakeID string) agents.QueueRequest {
	return agents.QueueRequest{WakeID: wakeID, ContextScope: []string{agents.ScopeWakeReference, agents.ScopeEventMetadata}, ToolScope: []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead}, ConfirmExactScope: true}
}

type countingAgentRuntimeAdapter struct{ calls int }

func (adapter *countingAgentRuntimeAdapter) Advance(ctx context.Context, input agents.StepInput) (agents.StepResult, error) {
	if err := ctx.Err(); err != nil {
		return agents.StepResult{}, err
	}
	adapter.calls++
	if input.Step == 2 {
		return agents.StepResult{Status: "review_only", Detail: "Synthetic recovered review."}, nil
	}
	return agents.StepResult{Status: "checkpoint", Detail: "Synthetic checkpoint."}, nil
}
