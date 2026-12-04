package agents

import (
	"context"
	"errors"
	"sync"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// A synthetic catalog can expose the same wake ID under a different event or
// profile after a repository reopen. It never changes the underlying queue.
type reboundWakeCatalog struct {
	WakeCatalog
	mu      sync.Mutex
	wakeID  string
	eventID string
	agentID string
}

func (catalog *reboundWakeCatalog) RuntimeSnapshot() agentcontext.RuntimeSnapshot {
	snapshot := catalog.WakeCatalog.RuntimeSnapshot()
	snapshot.WakeReferences = append([]agentcontext.RuntimeWakeReference(nil), snapshot.WakeReferences...)
	catalog.mu.Lock()
	eventID, agentID := catalog.eventID, catalog.agentID
	catalog.mu.Unlock()
	for index := range snapshot.WakeReferences {
		wake := &snapshot.WakeReferences[index]
		if wake.ID != catalog.wakeID {
			continue
		}
		if eventID != "" {
			wake.EventID = eventID
		}
		if agentID != "" {
			wake.AgentID = agentID
		}
	}
	return snapshot
}

func (catalog *reboundWakeCatalog) rebind(eventID, agentID string) {
	catalog.mu.Lock()
	catalog.eventID, catalog.agentID = eventID, agentID
	catalog.mu.Unlock()
}

func TestPersistentRuntimeFailsReboundWakeBeforeReauthorization(t *testing.T) {
	for _, test := range []struct {
		name       string
		checkpoint bool
		eventID    string
		agentID    string
		wantStep   int
	}{
		{name: "queued event changed", eventID: "synthetic-other-event"},
		{name: "running checkpoint agent changed", checkpoint: true, agentID: "synthetic-other-agent", wantStep: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			seed, wakeID := newTestRuntime(t, SyntheticAdapter{})
			wakes := &reboundWakeCatalog{WakeCatalog: seed.wakes, wakeID: wakeID}
			repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: "pp-0123456789abcdef0123456789abcdef"}}
			initial, err := NewPersistentRuntime(context.Background(), wakes, SyntheticAdapter{}, repository)
			if err != nil {
				t.Fatal(err)
			}
			session, err := initial.Queue(testQueueRequest(wakeID))
			if err != nil {
				t.Fatal(err)
			}
			if test.checkpoint {
				if _, err := initial.Start(session.ID, session.Grant.ID); err != nil {
					t.Fatal(err)
				}
				if checkpoint, err := initial.Advance(context.Background(), session.ID, session.Grant.ID); err != nil || checkpoint.Step != 1 {
					t.Fatalf("synthetic checkpoint = %+v, %v; want step 1", checkpoint, err)
				}
			}
			before := snapshotTestAgentSession(t, repository)
			wakes.rebind(test.eventID, test.agentID)
			adapter := &recoveryCountingAdapter{}
			reopened, err := NewPersistentRuntime(context.Background(), wakes, adapter, repository)
			if err != nil {
				t.Fatalf("reopen after wake rebinding: %v", err)
			}
			recovered, err := reopened.Get(session.ID)
			if err != nil || recovered.State != StateFailed || recovered.FailureCode != "wake_missing_after_restart" ||
				recovered.Step != test.wantStep || recovered.InFlightStep != 0 || recovered.Result != nil ||
				recovered.Grant.ID != "" || recovered.Grant.State != GrantRevoked ||
				!equalStrings(recovered.ContextScope, session.ContextScope) || !equalStrings(recovered.ToolScope, session.ToolScope) {
				t.Fatalf("recovered rebound wake session = %+v, %v; want failed exact-scope checkpoint without a live grant", recovered, err)
			}
			stored := snapshotTestAgentSession(t, repository)
			if stored.PersistenceRevision != before.PersistenceRevision+1 || stored.State != StateFailed || adapter.calls != 0 {
				t.Fatalf("rebound recovery revision/state/adapter calls = %d/%q/%d; want one persisted failure and no dispatch", stored.PersistenceRevision, stored.State, adapter.calls)
			}
			if _, err := reopened.Reauthorize(session.ID, true); !errors.Is(err, ErrSessionConflict) {
				t.Fatalf("reauthorize rebound wake = %v; want terminal session conflict", err)
			}
		})
	}
}

func TestPersistentRuntimeReauthorizationRejectsWakeReboundAfterReopen(t *testing.T) {
	seed, wakeID := newTestRuntime(t, SyntheticAdapter{})
	wakes := &reboundWakeCatalog{WakeCatalog: seed.wakes, wakeID: wakeID}
	repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: "pp-0123456789abcdef0123456789abcdef"}}
	initial, err := NewPersistentRuntime(context.Background(), wakes, SyntheticAdapter{}, repository)
	if err != nil {
		t.Fatal(err)
	}
	session, err := initial.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatal(err)
	}
	adapter := &recoveryCountingAdapter{}
	reopened, err := NewPersistentRuntime(context.Background(), wakes, adapter, repository)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.Get(session.ID)
	if err != nil || recovered.State != StateQueued || recovered.Grant.ID != "" || recovered.Grant.State != GrantRevoked {
		t.Fatalf("queued session after reopen = %+v, %v; want no live grant", recovered, err)
	}
	before := snapshotTestAgentSession(t, repository)
	wakes.rebind("", "synthetic-other-agent")
	if _, err := reopened.Reauthorize(session.ID, true); !errors.Is(err, ErrWakeNotQueued) {
		t.Fatalf("reauthorize rebound wake = %v; want exact-wake denial", err)
	}
	after, err := reopened.Get(session.ID)
	stored := snapshotTestAgentSession(t, repository)
	if err != nil || after.State != StateQueued || after.Grant.ID != "" || after.Grant.State != GrantRevoked ||
		!equalStrings(after.ContextScope, session.ContextScope) || !equalStrings(after.ToolScope, session.ToolScope) ||
		stored.PersistenceRevision != before.PersistenceRevision || adapter.calls != 0 {
		t.Fatalf("denied reauthorization changed queued session, grant, stored revision, or adapter calls: session=%+v stored revision=%d calls=%d error=%v",
			after, stored.PersistenceRevision, adapter.calls, err)
	}
}

func TestPersistentRuntimeCancelsReboundWakeBeforeStartOrResume(t *testing.T) {
	for _, test := range []struct {
		name     string
		paused   bool
		eventID  string
		agentID  string
		wantStep int
	}{
		{name: "start event changed", eventID: "synthetic-other-event"},
		{name: "resume agent changed", paused: true, agentID: "synthetic-other-agent", wantStep: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			seed, wakeID := newTestRuntime(t, SyntheticAdapter{})
			wakes := &reboundWakeCatalog{WakeCatalog: seed.wakes, wakeID: wakeID}
			repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: "pp-0123456789abcdef0123456789abcdef"}}
			adapter := &recoveryCountingAdapter{}
			runtime, err := NewPersistentRuntime(context.Background(), wakes, adapter, repository)
			if err != nil {
				t.Fatal(err)
			}
			session, err := runtime.Queue(testQueueRequest(wakeID))
			if err != nil {
				t.Fatal(err)
			}
			if test.paused {
				if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
					t.Fatal(err)
				}
				if checkpoint, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); err != nil || checkpoint.Step != 1 {
					t.Fatalf("synthetic checkpoint = %+v, %v; want step 1", checkpoint, err)
				}
				if _, err := runtime.Pause(session.ID, session.Grant.ID); err != nil {
					t.Fatal(err)
				}
			}
			before := snapshotTestAgentSession(t, repository)
			wakes.rebind(test.eventID, test.agentID)
			if test.paused {
				_, err = runtime.Resume(session.ID, session.Grant.ID)
			} else {
				_, err = runtime.Start(session.ID, session.Grant.ID)
			}
			if !errors.Is(err, ErrWakeNotQueued) {
				t.Fatalf("transition with rebound wake = %v; want exact-wake denial", err)
			}
			got, err := runtime.Get(session.ID)
			if err != nil || got.State != StateCancelled || got.Step != test.wantStep || got.Result != nil || got.Grant.State != GrantRevoked ||
				!equalStrings(got.ContextScope, session.ContextScope) || !equalStrings(got.ToolScope, session.ToolScope) {
				t.Fatalf("rebound transition session = %+v, %v; want cancelled exact-scope checkpoint", got, err)
			}
			stored := snapshotTestAgentSession(t, repository)
			if stored.State != StateCancelled || stored.PersistenceRevision != before.PersistenceRevision+1 || adapter.calls != test.wantStep {
				t.Fatalf("rebound transition stored state/revision/adapter calls = %q/%d/%d; want cancelled once with no new adapter step", stored.State, stored.PersistenceRevision, adapter.calls)
			}
		})
	}
}
