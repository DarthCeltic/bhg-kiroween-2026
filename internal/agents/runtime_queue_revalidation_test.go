package agents

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestRuntimeQueueRejectsWakeCancelledDuringSnapshotWithoutDispatch(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email",
		ExternalID: "synthetic-queue-cancel-race", Subject: "Synthetic queue cancellation",
		Body: "Synthetic body remains outside the runtime session.",
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("seed queued synthetic wake = %+v, %v", receipt, err)
	}
	wakeID := receipt.WakeRequests[0].ID
	catalog := &gatedWakeCatalog{
		delegate: wakes, blockOnCall: 1,
		observed: make(chan struct{}), release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseSnapshot := func() { releaseOnce.Do(func() { close(catalog.release) }) }
	t.Cleanup(releaseSnapshot)
	repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: "pp-0123456789abcdef0123456789abcdef"}}
	adapter := &recoveryCountingAdapter{}
	runtime, err := NewPersistentRuntime(context.Background(), catalog, adapter, repository)
	if err != nil {
		t.Fatalf("open synthetic persistent runtime: %v", err)
	}
	type queueResult struct {
		session Session
		err     error
	}
	queued := make(chan queueResult, 1)
	go func() {
		session, queueErr := runtime.Queue(testQueueRequest(wakeID))
		queued <- queueResult{session: session, err: queueErr}
	}()
	select {
	case <-catalog.observed:
	case <-time.After(2 * time.Second):
		t.Fatal("Queue did not reach its first wake snapshot")
	}
	if _, err := wakes.CancelWakeRequest(wakeID); err != nil {
		t.Fatalf("cancel wake while Queue holds a stale snapshot: %v", err)
	}
	releaseSnapshot()
	select {
	case result := <-queued:
		if !errors.Is(result.err, ErrWakeNotQueued) || result.session.ID != "" {
			t.Fatalf("Queue after wake cancellation = session %+v, error %v; want no session", result.session, result.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Queue did not finish after wake cancellation")
	}
	repository.mu.Lock()
	stored := len(repository.snapshot.Sessions)
	repository.mu.Unlock()
	if stored != 0 || len(runtime.Overview().Sessions) != 0 || adapter.calls != 0 {
		t.Fatalf("cancelled wake persisted %d sessions, retained %d, dispatched %d steps; want zero", stored, len(runtime.Overview().Sessions), adapter.calls)
	}
	if retry, err := runtime.Queue(testQueueRequest(wakeID)); !errors.Is(err, ErrWakeNotQueued) || retry.ID != "" || adapter.calls != 0 {
		t.Fatalf("stale Queue retry = session %+v, error %v, adapter calls %d; want denial without dispatch", retry, err, adapter.calls)
	}
}
