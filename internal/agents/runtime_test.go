package agents

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const syntheticBodyMarker = "SYNTHETIC-PRIVATE-EVENT-BODY-DO-NOT-EXPOSE"

func TestRuntimeSessionLifecycleIsScopedAndSessionOnly(t *testing.T) {
	t.Parallel()
	runtime, wakeID := newTestRuntime(t, SyntheticAdapter{})
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	if session.State != StateQueued || session.Grant.State != GrantActive {
		t.Fatalf("Runtime.Queue(%q) = state %q, grant %q; want queued and active", wakeID, session.State, session.Grant.State)
	}

	started, err := runtime.Start(session.ID, session.Grant.ID)
	if err != nil || started.State != StateRunning {
		t.Fatalf("Runtime.Start(%q) = state %q, error %v; want running, nil", session.ID, started.State, err)
	}
	first, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
	if err != nil || first.State != StateRunning || first.Step != 1 || first.Result != nil {
		t.Fatalf("Runtime.Advance(%q, step 1) = state %q, step %d, result %#v, error %v; want running checkpoint 1 without final result", session.ID, first.State, first.Step, first.Result, err)
	}
	paused, err := runtime.Pause(session.ID, session.Grant.ID)
	if err != nil || paused.State != StatePaused {
		t.Fatalf("Runtime.Pause(%q) = state %q, error %v; want paused, nil", session.ID, paused.State, err)
	}
	resumed, err := runtime.Resume(session.ID, session.Grant.ID)
	if err != nil || resumed.State != StateRunning {
		t.Fatalf("Runtime.Resume(%q) = state %q, error %v; want running, nil", session.ID, resumed.State, err)
	}
	completed, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
	if err != nil || completed.State != StateCompleted || completed.Step != 2 || completed.Result == nil || completed.Result.Status != "review_only" {
		t.Fatalf("Runtime.Advance(%q, step 2) = state %q, step %d, result %#v, error %v; want completed review-only result", session.ID, completed.State, completed.Step, completed.Result, err)
	}

	encoded, err := json.Marshal(completed)
	if err != nil {
		t.Fatalf("json.Marshal(completed session) error = %v, want nil", err)
	}
	if strings.Contains(string(encoded), syntheticBodyMarker) || strings.Contains(string(encoded), "SYNTHETIC-SUBJECT") {
		t.Fatalf("json.Marshal(completed session) = %s, want body and subject absent", encoded)
	}
	overview := runtime.Overview()
	if overview.Retention != SessionRetention || overview.Recovery != SessionRecovery || len(overview.Sessions) != 1 {
		t.Fatalf("Runtime.Overview() = retention %q recovery %q sessions %d; want process-session-only, not-recovered-after-restart, one session", overview.Retention, overview.Recovery, len(overview.Sessions))
	}
}

func TestRuntimeAdapterReceivesOnlyExactGrantedEventMetadata(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	markers := []string{
		"SYNTHETIC-PRIVATE-EXTERNAL-ID-DO-NOT-EXPOSE",
		"SYNTHETIC-PRIVATE-SUBJECT-DO-NOT-EXPOSE",
		"SYNTHETIC-PRIVATE-BODY-DO-NOT-EXPOSE",
	}
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind:       "email.message.received",
		Source:     "synthetic.email",
		ExternalID: markers[0],
		Subject:    markers[1],
		Body:       markers[2],
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(metadata projection fixture) = %d wakes, error %v; want at least one wake and nil", len(receipt.WakeRequests), err)
	}
	adapter := &captureStepAdapter{}
	runtime := NewRuntime(wakes, adapter)
	wakeID := receipt.WakeRequests[0].ID
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Advance(%q) error = %v, want nil", session.ID, err)
	}
	input := adapter.input
	if input.WakeID != wakeID || input.EventID != receipt.Event.ID || input.AgentID != receipt.WakeRequests[0].AgentID || input.EventKind != receipt.Event.Kind || input.EventSource != receipt.Event.Source || input.PayloadSHA256 != receipt.Event.PayloadHash {
		t.Errorf("Adapter.Advance(input) = %+v, want wake references and the exact explicitly granted kind/source/digest", input)
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("json.Marshal(adapter input) error = %v, want nil", err)
	}
	for _, marker := range markers {
		if strings.Contains(string(encoded), marker) {
			t.Errorf("Adapter.Advance(input) exposed private event marker %q: %s", marker, encoded)
		}
	}
}

func TestRuntimeOmitsEventMetadataWithoutBothContextAndToolGrant(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-scope-metadata-1",
		Subject: "synthetic subject", Body: "synthetic body",
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(minimal-scope fixture) = %d wakes, error %v; want at least one wake and nil", len(receipt.WakeRequests), err)
	}
	adapter := &captureStepAdapter{}
	runtime := NewRuntime(wakes, adapter)
	request := testQueueRequest(receipt.WakeRequests[0].ID)
	request.ContextScope = []string{ScopeWakeReference, ScopeEventMetadata}
	request.ToolScope = []string{ToolWakeStatusRead}
	session, err := runtime.Queue(request)
	if err != nil {
		t.Fatalf("Runtime.Queue(%q, metadata context without metadata tool) error = %v, want nil", request.WakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Advance(%q) error = %v, want nil", session.ID, err)
	}
	if input := adapter.input; input.EventKind != "" || input.EventSource != "" || input.PayloadSHA256 != "" {
		t.Errorf("Adapter.Advance(input) = %+v, want event metadata omitted without the exact metadata tool grant", input)
	}
}

func TestRuntimeSourceContentScopeDoesNotProjectEventMetadataIntoAgentStep(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-source-scope-projection",
		Subject: "SYNTHETIC-PRIVATE-SUBJECT", Body: syntheticBodyMarker,
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(source scope projection) = %d wakes, error %v; want at least one wake", len(receipt.WakeRequests), err)
	}
	adapter := &captureStepAdapter{}
	runtime := NewRuntime(wakes, adapter)
	session, err := runtime.Queue(QueueRequest{
		WakeID:            receipt.WakeRequests[0].ID,
		ContextScope:      []string{ScopeWakeReference, ScopeSourceContent},
		ToolScope:         []string{ToolWakeStatusRead, ToolSourceContentRead},
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("Runtime.Queue(source-only scope) error = %v, want nil", err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(source-only scope) error = %v, want nil", err)
	}
	if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Advance(source-only scope) error = %v, want nil", err)
	}
	if input := adapter.input; input.EventKind != "" || input.EventSource != "" || input.PayloadSHA256 != "" {
		t.Fatalf("source-content scope projected event metadata into StepInput: %+v", input)
	}
	encoded, err := json.Marshal(adapter.input)
	if err != nil {
		t.Fatalf("json.Marshal(source-only StepInput) error = %v", err)
	}
	if strings.Contains(string(encoded), syntheticBodyMarker) || strings.Contains(string(encoded), "SYNTHETIC-PRIVATE-SUBJECT") {
		t.Fatalf("source-content scope leaked source text into StepInput: %s", encoded)
	}
}

func TestRuntimeAcceptsMetadataAndSourceReadAsSeparateScopePairs(t *testing.T) {
	t.Parallel()
	runtime, wakeID := newTestRuntime(t, SyntheticAdapter{})
	session, err := runtime.Queue(QueueRequest{
		WakeID: wakeID,
		ContextScope: []string{
			ScopeWakeReference,
			ScopeEventMetadata,
			ScopeSourceContent,
		},
		ToolScope: []string{
			ToolWakeStatusRead,
			ToolEventMetadataRead,
			ToolSourceContentRead,
		},
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("Runtime.Queue(independent metadata and source scopes) error = %v, want nil", err)
	}
	if len(session.ContextScope) != 3 || len(session.ToolScope) != 3 {
		t.Fatalf("Runtime.Queue(independent scopes) = context %v tools %v, want all three separately paired scopes", session.ContextScope, session.ToolScope)
	}
}

func TestRuntimeRejectsDuplicateAndWriteCapableScopes(t *testing.T) {
	t.Parallel()
	runtime, wakeID := newTestRuntime(t, SyntheticAdapter{})
	invalid := testQueueRequest(wakeID)
	invalid.ToolScope = []string{"paypal.invoice.create"}
	if _, err := runtime.Queue(invalid); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("Runtime.Queue(write-capable tool) error = %v, want ErrInvalidRequest", err)
	}
	invalid = testQueueRequest(wakeID)
	invalid.ContextScope = []string{"event.body"}
	if _, err := runtime.Queue(invalid); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("Runtime.Queue(unapproved event-body scope) error = %v, want ErrInvalidRequest", err)
	}
	invalid = testQueueRequest(wakeID)
	invalid.ConfirmExactScope = false
	if _, err := runtime.Queue(invalid); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("Runtime.Queue(unconfirmed scope) error = %v, want ErrInvalidRequest", err)
	}

	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(valid scope) error = %v, want nil", err)
	}
	if _, err := runtime.Queue(testQueueRequest(wakeID)); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("Runtime.Queue(duplicate wake %q) error = %v, want ErrSessionConflict", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, "wrong-grant"); !errors.Is(err, ErrGrantRevoked) {
		t.Errorf("Runtime.Start(%q, wrong grant) error = %v, want ErrGrantRevoked", session.ID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q, correct grant) error = %v, want nil", session.ID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("Runtime.Start(%q, duplicate start) error = %v, want ErrSessionConflict", session.ID, err)
	}
}

func TestRuntimeRevocationCancelsInFlightStepAndDiscardsOutput(t *testing.T) {
	t.Parallel()
	adapter := &blockingAdapter{started: make(chan StepInput, 1)}
	runtime, wakeID := newTestRuntime(t, adapter)
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	t.Cleanup(func() { _, _ = runtime.Cancel(session.ID) })
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	type advanceResult struct {
		session Session
		err     error
	}
	advanced := make(chan advanceResult, 1)
	go func() {
		result, advanceErr := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
		advanced <- advanceResult{session: result, err: advanceErr}
	}()
	select {
	case input := <-adapter.started:
		if input.WakeID != session.WakeID || strings.Contains(input.EventKind, syntheticBodyMarker) {
			t.Errorf("Adapter.Advance input = %#v, want only the scoped wake reference and approved metadata", input)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Advance did not invoke the deterministic adapter")
	}

	revoked, err := runtime.Revoke(session.ID, session.Grant.ID)
	if err != nil || revoked.State != StateCancelled || revoked.Grant.State != GrantRevoked {
		t.Fatalf("Runtime.Revoke(%q) = state %q grant %q error %v; want cancelled/revoked", session.ID, revoked.State, revoked.Grant.State, err)
	}
	select {
	case result := <-advanced:
		if result.err != nil || result.session.State != StateCancelled || result.session.Result != nil {
			t.Errorf("Runtime.Advance(%q) after revoke = state %q result %#v error %v; want cancelled with discarded result", session.ID, result.session.State, result.session.Result, result.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Advance did not stop after grant revocation")
	}
	if _, err := runtime.Resume(session.ID, session.Grant.ID); !errors.Is(err, ErrGrantRevoked) {
		t.Errorf("Runtime.Resume(%q) after revoke error = %v, want ErrGrantRevoked", session.ID, err)
	}
}

func TestRuntimeRevocationWhileAdapterIgnoresCancellationDiscardsLateSuccessWithoutReplay(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"cancel", "revoke"} {
		action := action
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			adapter := &lateSuccessAdapter{started: make(chan StepInput, 1), release: make(chan struct{})}
			var releaseOnce sync.Once
			releaseAdapter := func() { releaseOnce.Do(func() { close(adapter.release) }) }
			t.Cleanup(releaseAdapter)
			runtime, wakeID := newTestRuntime(t, adapter)
			session, err := runtime.Queue(testQueueRequest(wakeID))
			if err != nil {
				t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
			}
			if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
				t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
			}

			type advanceResult struct {
				session Session
				err     error
			}
			advanced := make(chan advanceResult, 1)
			go func() {
				result, advanceErr := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
				advanced <- advanceResult{session: result, err: advanceErr}
			}()
			select {
			case input := <-adapter.started:
				if input.WakeID != session.WakeID || input.Step != 1 ||
					!equalStrings(input.ContextScope, session.ContextScope) || !equalStrings(input.ToolScope, session.ToolScope) ||
					contains(input.ContextScope, ScopeSourceContent) || contains(input.ToolScope, ToolSourceContentRead) {
					t.Fatalf("in-flight adapter input = %+v; want exact event metadata scope and no source-content tool", input)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Runtime.Advance did not invoke the synthetic adapter")
			}

			var stopped Session
			switch action {
			case "cancel":
				stopped, err = runtime.Cancel(session.ID)
			case "revoke":
				stopped, err = runtime.Revoke(session.ID, session.Grant.ID)
			}
			if err != nil || stopped.State != StateCancelled || stopped.Grant.State != GrantRevoked || stopped.Result != nil ||
				!equalStrings(stopped.ContextScope, session.ContextScope) || !equalStrings(stopped.ToolScope, session.ToolScope) {
				t.Fatalf("Runtime.%s(%q) = state %q grant %q result %#v scopes %v/%v error %v; want cancelled/revoked with exact scopes and no result", action, session.ID, stopped.State, stopped.Grant.State, stopped.Result, stopped.ContextScope, stopped.ToolScope, err)
			}
			releaseAdapter()

			select {
			case result := <-advanced:
				if result.err != nil || result.session.State != StateCancelled || result.session.Grant.State != GrantRevoked ||
					result.session.Step != 0 || result.session.InFlightStep != 0 || result.session.Result != nil ||
					!equalStrings(result.session.ContextScope, session.ContextScope) || !equalStrings(result.session.ToolScope, session.ToolScope) {
					t.Fatalf("late successful adapter result after %s = state %q grant %q step %d in-flight %d result %#v scopes %v/%v error %v; want cancelled/revoked at step zero with no result and exact scope retained", action, result.session.State, result.session.Grant.State, result.session.Step, result.session.InFlightStep, result.session.Result, result.session.ContextScope, result.session.ToolScope, result.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("Runtime.Advance did not return after %s", action)
			}

			if _, err := runtime.Resume(session.ID, session.Grant.ID); !errors.Is(err, ErrGrantRevoked) {
				t.Errorf("Runtime.Resume(%q) after %s error = %v, want ErrGrantRevoked", session.ID, action, err)
			}
			if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); !errors.Is(err, ErrSessionConflict) {
				t.Errorf("Runtime.Advance(%q) replay after %s error = %v, want terminal-session conflict", session.ID, action, err)
			}
			current, err := runtime.Get(session.ID)
			if err != nil || current.State != StateCancelled || current.Grant.State != GrantRevoked || current.Step != 0 ||
				current.InFlightStep != 0 || current.Result != nil || !equalStrings(current.ContextScope, session.ContextScope) ||
				!equalStrings(current.ToolScope, session.ToolScope) || adapter.calls != 1 {
				t.Fatalf("Runtime.Get(%q) after late result/replay = state %q grant %q step %d in-flight %d result %#v calls %d error %v; want unchanged cancelled checkpoint, one adapter call, and no retained result", session.ID, current.State, current.Grant.State, current.Step, current.InFlightStep, current.Result, adapter.calls, err)
			}
		})
	}
}

func TestRuntimeCallerCancellationOverridesAdapterSuccess(t *testing.T) {
	t.Parallel()
	adapter := &ignoresCancellationAdapter{started: make(chan struct{}), release: make(chan struct{})}
	runtime, wakeID := newTestRuntime(t, adapter)
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type advanceResult struct {
		session Session
		err     error
	}
	advanced := make(chan advanceResult, 1)
	go func() {
		result, advanceErr := runtime.Advance(ctx, session.ID, session.Grant.ID)
		advanced <- advanceResult{session: result, err: advanceErr}
	}()
	select {
	case <-adapter.started:
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Advance did not start the synthetic adapter")
	}
	cancel()
	close(adapter.release)
	select {
	case result := <-advanced:
		if result.err != nil || result.session.State != StateCancelled || result.session.Grant.State != GrantRevoked || result.session.Result != nil {
			t.Errorf("Runtime.Advance(%q) after caller cancellation = state %q grant %q result %#v error %v; want cancelled, revoked, and no result", session.ID, result.session.State, result.session.Grant.State, result.session.Result, result.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Advance did not stop after caller cancellation")
	}
}

func TestRuntimePreCancelledCallerContextStopsBeforeAdapterDispatch(t *testing.T) {
	t.Parallel()
	adapter := &recoveryCountingAdapter{}
	runtime, wakeID := newTestRuntime(t, adapter)
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	stopped, err := runtime.Advance(ctx, session.ID, session.Grant.ID)
	if err != nil || stopped.State != StateCancelled || stopped.Grant.State != GrantRevoked ||
		stopped.Step != 0 || stopped.InFlightStep != 0 || stopped.Result != nil {
		t.Fatalf("Runtime.Advance(pre-cancelled context) = state %q grant %q step %d in-flight %d result %#v error %v; want cancelled/revoked at step zero with no result", stopped.State, stopped.Grant.State, stopped.Step, stopped.InFlightStep, stopped.Result, err)
	}
	if adapter.calls != 0 {
		t.Fatalf("adapter calls after pre-dispatch cancellation = %d, want zero", adapter.calls)
	}
	if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("Runtime.Advance(replay after caller cancellation) error = %v, want terminal-state conflict without redispatch", err)
	}
	if adapter.calls != 0 {
		t.Errorf("adapter calls after replay attempt = %d, want zero", adapter.calls)
	}
}

func TestRuntimeLateCallerCancellationBeforeCommitDiscardsCheckpoint(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-late-cancel-1",
		Subject: "synthetic subject", Body: "synthetic body",
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(late-cancel fixture) = %d wakes, error %v; want at least one wake and nil", len(receipt.WakeRequests), err)
	}
	catalog := &signalingWakeCatalog{
		delegate: wakes, signalOnCall: 7, observed: make(chan struct{}),
	}
	adapter := &lateCancellationAdapter{started: make(chan struct{}), release: make(chan struct{})}
	runtime := NewRuntime(catalog, adapter)
	session, err := runtime.Queue(testQueueRequest(receipt.WakeRequests[0].ID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", receipt.WakeRequests[0].ID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	checkpoint, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
	if err != nil || checkpoint.State != StateRunning || checkpoint.Step != 1 || checkpoint.Result != nil {
		t.Fatalf("Runtime.Advance(%q) before late cancellation = state %q step %d result %#v error %v; want checkpoint 1", session.ID, checkpoint.State, checkpoint.Step, checkpoint.Result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type advanceResult struct {
		session Session
		err     error
	}
	advanced := make(chan advanceResult, 1)
	go func() {
		result, advanceErr := runtime.Advance(ctx, session.ID, session.Grant.ID)
		advanced <- advanceResult{session: result, err: advanceErr}
	}()
	select {
	case <-adapter.started:
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Advance did not start the synthetic adapter")
	}

	// Hold the final commit lock. The adapter returns successfully, then the
	// seventh catalog snapshot signals that Advance has sampled its step context
	// and reached the post-adapter revalidation point.
	runtime.mu.Lock()
	close(adapter.release)
	select {
	case <-catalog.observed:
	case <-time.After(2 * time.Second):
		runtime.mu.Unlock()
		t.Fatal("Runtime.Advance did not reach post-adapter wake revalidation")
	}
	cancel()
	runtime.mu.Unlock()

	select {
	case result := <-advanced:
		if result.err != nil || result.session.State != StateCancelled || result.session.Grant.State != GrantRevoked || result.session.Step != 1 || result.session.Result != nil {
			t.Fatalf("Runtime.Advance(%q) after late caller cancellation = state %q grant %q step %d result %#v error %v; want cancelled/revoked at checkpoint 1 with no step-2 result", session.ID, result.session.State, result.session.Grant.State, result.session.Step, result.session.Result, result.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Advance did not finish after late caller cancellation")
	}
	if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("Runtime.Advance(%q) after cancellation error = %v, want ErrSessionConflict without another adapter call", session.ID, err)
	}
	if adapter.calls != 2 {
		t.Errorf("synthetic adapter calls = %d, want the two pre-cancel steps and no post-cancel invocation", adapter.calls)
	}
}

func TestRuntimePauseCancelsInFlightStepAndResumeKeepsCheckpoint(t *testing.T) {
	t.Parallel()
	adapter := &blockingAdapter{started: make(chan StepInput, 1)}
	runtime, wakeID := newTestRuntime(t, adapter)
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	t.Cleanup(func() { _, _ = runtime.Cancel(session.ID) })
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	advanced := make(chan Session, 1)
	go func() {
		result, _ := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
		advanced <- result
	}()
	select {
	case <-adapter.started:
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Advance did not start the synthetic adapter")
	}
	paused, err := runtime.Pause(session.ID, session.Grant.ID)
	if err != nil || paused.State != StatePaused {
		t.Fatalf("Runtime.Pause(%q) = state %q, error %v; want paused", session.ID, paused.State, err)
	}
	select {
	case result := <-advanced:
		if result.State != StatePaused || result.Step != 0 || result.Result != nil {
			t.Errorf("Runtime.Advance(%q) after pause = state %q step %d result %#v; want paused with no uncommitted step", session.ID, result.State, result.Step, result.Result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.Advance did not stop after pause")
	}
	resumed, err := runtime.Resume(session.ID, session.Grant.ID)
	if err != nil || resumed.State != StateRunning || resumed.Step != 0 {
		t.Errorf("Runtime.Resume(%q) = state %q step %d error %v; want running at the last committed checkpoint", session.ID, resumed.State, resumed.Step, err)
	}
}

func TestRuntimeCancellationClosesGrantAndRejectsFurtherTransitions(t *testing.T) {
	t.Parallel()
	runtime, wakeID := newTestRuntime(t, SyntheticAdapter{})
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	cancelled, err := runtime.Cancel(session.ID)
	if err != nil || cancelled.State != StateCancelled || cancelled.Grant.State != GrantRevoked || cancelled.Result != nil {
		t.Fatalf("Runtime.Cancel(%q) = state %q grant %q result %#v error %v; want cancelled, revoked, and no result", session.ID, cancelled.State, cancelled.Grant.State, cancelled.Result, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); !errors.Is(err, ErrGrantRevoked) {
		t.Errorf("Runtime.Start(%q) after cancellation error = %v, want ErrGrantRevoked", session.ID, err)
	}
	repeated, err := runtime.Cancel(session.ID)
	if err != nil || repeated.State != StateCancelled {
		t.Errorf("Runtime.Cancel(%q) replay = state %q error %v, want idempotent cancelled state", session.ID, repeated.State, err)
	}
}

func TestRuntimeRevokeQueuedOrPausedSessionPreventsNextStep(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name          string
		pauseFirst    bool
		wantStep      int
		wantStepCalls int
	}{
		{name: "queued", wantStep: 0},
		{name: "paused checkpoint", pauseFirst: true, wantStep: 1, wantStepCalls: 1},
	} {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			adapter := &recordingRuntimeAdapter{}
			runtime, wakeID := newTestRuntime(t, adapter)
			session, err := runtime.Queue(testQueueRequest(wakeID))
			if err != nil {
				t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
			}
			if testCase.pauseFirst {
				started, startErr := runtime.Start(session.ID, session.Grant.ID)
				if startErr != nil || started.State != StateRunning {
					t.Fatalf("Runtime.Start(%q) = state %q error %v, want running", session.ID, started.State, startErr)
				}
				checkpoint, advanceErr := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
				if advanceErr != nil || checkpoint.State != StateRunning || checkpoint.Step != 1 {
					t.Fatalf("Runtime.Advance(%q, first step) = state %q step %d error %v, want running checkpoint 1", session.ID, checkpoint.State, checkpoint.Step, advanceErr)
				}
				paused, pauseErr := runtime.Pause(session.ID, session.Grant.ID)
				if pauseErr != nil || paused.State != StatePaused || paused.Step != 1 {
					t.Fatalf("Runtime.Pause(%q) = state %q step %d error %v, want paused checkpoint 1", session.ID, paused.State, paused.Step, pauseErr)
				}
			}

			revoked, err := runtime.Revoke(session.ID, session.Grant.ID)
			if err != nil || revoked.State != StateCancelled || revoked.Grant.State != GrantRevoked || revoked.Step != testCase.wantStep || revoked.InFlightStep != 0 || revoked.Result != nil {
				t.Fatalf("Runtime.Revoke(%q) = state %q grant %q step %d in-flight %d result %#v error %v; want cancelled/revoked at exact checkpoint %d", session.ID, revoked.State, revoked.Grant.State, revoked.Step, revoked.InFlightStep, revoked.Result, err, testCase.wantStep)
			}
			current, err := runtime.Get(session.ID)
			if err != nil || current.State != StateCancelled || current.Grant.State != GrantRevoked || current.Grant.ID != session.Grant.ID || current.Step != testCase.wantStep || current.InFlightStep != 0 || current.Result != nil ||
				!equalStrings(current.ContextScope, session.ContextScope) || !equalStrings(current.ToolScope, session.ToolScope) {
				t.Fatalf("Runtime.Get(%q) after revoke = state %q grant %q/%q step %d in-flight %d result %#v context %v tools %v error %v; want current cancelled state at exact checkpoint with scope preserved", session.ID, current.State, current.Grant.ID, current.Grant.State, current.Step, current.InFlightStep, current.Result, current.ContextScope, current.ToolScope, err)
			}

			var transitionErr error
			if testCase.pauseFirst {
				_, transitionErr = runtime.Resume(session.ID, session.Grant.ID)
			} else {
				_, transitionErr = runtime.Start(session.ID, session.Grant.ID)
			}
			if !errors.Is(transitionErr, ErrGrantRevoked) {
				t.Errorf("session transition after revoke = %v, want ErrGrantRevoked", transitionErr)
			}
			if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); !errors.Is(err, ErrSessionConflict) {
				t.Errorf("Runtime.Advance(%q) after exact-session readback = %v, want terminal-session conflict", session.ID, err)
			}
			if got := adapter.stepsSnapshot(); len(got) != testCase.wantStepCalls || (testCase.wantStepCalls == 1 && got[0] != 1) {
				t.Errorf("synthetic adapter steps after revoke/replay attempt = %v, want only the %d pre-revoke checkpoint step(s)", got, testCase.wantStepCalls)
			}
		})
	}
}

func TestRuntimeCancellationBeforeAdapterDispatchClearsCheckpointAndCannotRedispatch(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name   string
		revoke bool
	}{
		{name: "cancel"},
		{name: "revoke", revoke: true},
	} {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			wakes := agentcontext.NewWakeCoordinator()
			receipt, err := wakes.Receive(agentcontext.EventInput{
				Kind:       "email.message.received",
				Source:     "synthetic.email",
				ExternalID: "synthetic-pre-dispatch-cancel-" + testCase.name,
				Subject:    "synthetic subject",
				Body:       "synthetic body",
			})
			if err != nil || len(receipt.WakeRequests) == 0 {
				t.Fatalf("WakeCoordinator.Receive(%s fixture) = %d wakes, error %v; want at least one wake and nil", testCase.name, len(receipt.WakeRequests), err)
			}
			catalog := &gatedWakeCatalog{
				delegate:    wakes,
				blockOnCall: 4,
				observed:    make(chan struct{}),
				release:     make(chan struct{}),
			}
			var releaseOnce sync.Once
			releaseSnapshot := func() { releaseOnce.Do(func() { close(catalog.release) }) }
			t.Cleanup(releaseSnapshot)

			repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: "pp-0123456789abcdef0123456789abcdef"}}
			adapter := &recoveryCountingAdapter{}
			runtime, err := NewPersistentRuntime(context.Background(), catalog, adapter, repository)
			if err != nil {
				t.Fatalf("NewPersistentRuntime(synthetic cancellation fixture) error = %v, want nil", err)
			}
			request := testQueueRequest(receipt.WakeRequests[0].ID)
			session, err := runtime.Queue(request)
			if err != nil {
				t.Fatalf("Runtime.Queue(%q) error = %v, want nil", request.WakeID, err)
			}
			if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
				t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
			}

			advanceResult := make(chan error, 1)
			go func() {
				_, advanceErr := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
				advanceResult <- advanceErr
			}()
			select {
			case <-catalog.observed:
			case <-time.After(2 * time.Second):
				t.Fatal("Runtime.Advance did not reach the post-checkpoint, pre-dispatch wake snapshot")
			}

			before := snapshotTestAgentSession(t, repository)
			if before.State != StateRunning || before.InFlightStep != 1 || before.Step != 0 || !equalStrings(before.ContextScope, session.ContextScope) || !equalStrings(before.ToolScope, session.ToolScope) {
				t.Fatalf("stored session at pre-dispatch checkpoint = state %q, in-flight %d, step %d, context %v, tools %v; want running/1/0 with the session's exact scope", before.State, before.InFlightStep, before.Step, before.ContextScope, before.ToolScope)
			}

			var stopped Session
			if testCase.revoke {
				stopped, err = runtime.Revoke(session.ID, session.Grant.ID)
			} else {
				stopped, err = runtime.Cancel(session.ID)
			}
			operation := "Cancel"
			if testCase.revoke {
				operation = "Revoke"
			}
			if err != nil || stopped.State != StateCancelled || stopped.Grant.State != GrantRevoked || stopped.InFlightStep != 1 {
				t.Fatalf("Runtime.%s(%q) at undispatched checkpoint = state %q, grant %q, in-flight %d, error %v; want cancelled/revoked with the marker retained until Advance acknowledges it", operation, session.ID, stopped.State, stopped.Grant.State, stopped.InFlightStep, err)
			}

			releaseSnapshot()
			select {
			case err := <-advanceResult:
				if !errors.Is(err, ErrSessionConflict) {
					t.Fatalf("Runtime.Advance(%q) after pre-dispatch %s = %v; want ErrSessionConflict", session.ID, testCase.name, err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Runtime.Advance did not stop after pre-dispatch cancellation")
			}

			current, err := runtime.Get(session.ID)
			if err != nil || current.State != StateCancelled || current.Grant.State != GrantRevoked || current.InFlightStep != 0 || current.Step != 0 || current.Result != nil ||
				!equalStrings(current.ContextScope, session.ContextScope) || !equalStrings(current.ToolScope, session.ToolScope) {
				t.Fatalf("Runtime.Get(%q) after undispatched cancellation = state %q grant %q in-flight %d step %d result %#v context %v tools %v error %v; want cancelled/revoked with no phantom step and exact scopes", session.ID, current.State, current.Grant.State, current.InFlightStep, current.Step, current.Result, current.ContextScope, current.ToolScope, err)
			}
			persisted := snapshotTestAgentSession(t, repository)
			if persisted.State != StateCancelled || persisted.Grant.State != GrantRevoked || persisted.InFlightStep != 0 || persisted.Step != 0 {
				t.Fatalf("persisted session after undispatched cancellation = state %q grant %q in-flight %d step %d; want cancelled/revoked with no phantom step", persisted.State, persisted.Grant.State, persisted.InFlightStep, persisted.Step)
			}
			if adapter.calls != 0 {
				t.Fatalf("synthetic adapter calls after pre-dispatch %s = %d; want 0", testCase.name, adapter.calls)
			}
			if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); !errors.Is(err, ErrSessionConflict) {
				t.Errorf("Runtime.Advance(%q) redispatch after %s = %v; want ErrSessionConflict", session.ID, testCase.name, err)
			}
			if _, err := runtime.Start(session.ID, session.Grant.ID); !errors.Is(err, ErrGrantRevoked) {
				t.Errorf("Runtime.Start(%q) after %s = %v; want ErrGrantRevoked", session.ID, testCase.name, err)
			}
			if adapter.calls != 0 {
				t.Errorf("synthetic adapter calls after redispatch attempts = %d; want 0", adapter.calls)
			}

			recoveryAdapter := &recoveryCountingAdapter{}
			reopened, err := NewPersistentRuntime(context.Background(), catalog, recoveryAdapter, repository)
			if err != nil {
				t.Fatalf("NewPersistentRuntime(reopen after %s) error = %v, want nil", testCase.name, err)
			}
			recovered, err := reopened.Get(session.ID)
			if err != nil || recovered.State != StateCancelled || recovered.Grant.State != GrantRevoked || recovered.InFlightStep != 0 || recovered.Step != 0 ||
				!equalStrings(recovered.ContextScope, session.ContextScope) || !equalStrings(recovered.ToolScope, session.ToolScope) {
				t.Fatalf("Runtime.Get(%q) after reopen = state %q grant %q in-flight %d step %d context %v tools %v error %v; want cancelled/revoked, no redispatch marker, exact scopes", session.ID, recovered.State, recovered.Grant.State, recovered.InFlightStep, recovered.Step, recovered.ContextScope, recovered.ToolScope, err)
			}
			if _, err := reopened.Advance(context.Background(), session.ID, session.Grant.ID); !errors.Is(err, ErrSessionConflict) {
				t.Errorf("reopened Runtime.Advance(%q) after %s = %v; want ErrSessionConflict", session.ID, testCase.name, err)
			}
			if recoveryAdapter.calls != 0 {
				t.Errorf("adapter calls after %s reopen = %d; want 0", testCase.name, recoveryAdapter.calls)
			}
		})
	}
}

func TestRuntimeRejectsAndClosesSessionWhenWakeWasCancelled(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind:       "email.message.received",
		Source:     "synthetic.email",
		ExternalID: "synthetic-stale-wake-1",
		Subject:    "synthetic",
		Body:       "synthetic only",
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(stale-wake fixture) = %d wakes, error %v; want at least one wake and nil", len(receipt.WakeRequests), err)
	}
	runtime := NewRuntime(wakes, SyntheticAdapter{})
	session, err := runtime.Queue(testQueueRequest(receipt.WakeRequests[0].ID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", receipt.WakeRequests[0].ID, err)
	}
	if _, err := wakes.CancelWakeRequest(receipt.WakeRequests[0].ID); err != nil {
		t.Fatalf("WakeCoordinator.CancelWakeRequest(%q) error = %v, want nil", receipt.WakeRequests[0].ID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); !errors.Is(err, ErrWakeNotQueued) {
		t.Errorf("Runtime.Start(%q) after wake cancellation error = %v, want ErrWakeNotQueued", session.ID, err)
	}
	closed, err := runtime.Get(session.ID)
	if err != nil || closed.State != StateCancelled || closed.Grant.State != GrantRevoked {
		t.Errorf("Runtime.Get(%q) after stale wake = state %q grant %q error %v; want cancelled and revoked", session.ID, closed.State, closed.Grant.State, err)
	}
}

func TestRuntimeDiscardsAdapterStepWhenWakeIsCancelledDuringExecution(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind:       "email.message.received",
		Source:     "synthetic.email",
		ExternalID: "synthetic-wake-cancelled-mid-step",
		Subject:    "synthetic",
		Body:       "synthetic only",
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(mid-step cancellation fixture) = %d wakes, error %v; want at least one wake and nil", len(receipt.WakeRequests), err)
	}
	wakeID := receipt.WakeRequests[0].ID
	adapter := cancelWakeStepAdapter{cancel: func() error {
		_, cancelErr := wakes.CancelWakeRequest(wakeID)
		return cancelErr
	}}
	runtime := NewRuntime(wakes, adapter)
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	result, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
	if err != nil || result.State != StateCancelled || result.Grant.State != GrantRevoked || result.Step != 0 || result.Result != nil {
		t.Fatalf("Runtime.Advance(%q) after wake cancellation during adapter execution = state %q grant %q step %d result %#v error %v; want cancelled/revoked with no committed checkpoint or result", session.ID, result.State, result.Grant.State, result.Step, result.Result, err)
	}
}

func TestRuntimeAdapterFailureRetainsOnlyRedactedFailureCode(t *testing.T) {
	t.Parallel()
	runtime, wakeID := newTestRuntime(t, failingAdapter{})
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	failed, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
	if err != nil || failed.State != StateFailed || failed.Grant.State != GrantRevoked || failed.FailureCode != "synthetic_step_failed" || failed.Result != nil {
		t.Fatalf("Runtime.Advance(%q, failing adapter) = state %q grant %q failure %q result %#v error %v; want redacted failed state with revoked scope", session.ID, failed.State, failed.Grant.State, failed.FailureCode, failed.Result, err)
	}
}

func TestRuntimeSanitizesAdapterResultText(t *testing.T) {
	t.Parallel()
	runtime, wakeID := newTestRuntime(t, markerAdapter{})
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v, want nil", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Advance(%q, step 1) error = %v, want nil", session.ID, err)
	}
	completed, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
	if err != nil || completed.State != StateCompleted || completed.Result == nil {
		t.Fatalf("Runtime.Advance(%q, step 2) = state %q result %#v error %v; want completed session", session.ID, completed.State, completed.Result, err)
	}
	if strings.Contains(completed.Result.Detail, syntheticBodyMarker) {
		t.Errorf("completed runtime result = %q, want adapter text discarded", completed.Result.Detail)
	}
}

func TestPersistentRuntimeRecoveryClearsCancelledInFlightMarker(t *testing.T) {
	t.Parallel()

	catalogRuntime, wakeID := newTestRuntime(t, SyntheticAdapter{})
	storeID := "pp-0123456789abcdef0123456789abcdef"
	repository := &snapshotAgentSessionRepository{
		snapshot: AgentSessionSnapshot{StoreID: storeID},
	}
	activeAdapter := &ignoresCancellationAdapter{started: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseAdapter := func() {
		releaseOnce.Do(func() { close(activeAdapter.release) })
	}
	defer releaseAdapter()
	runtime, err := NewPersistentRuntime(context.Background(), catalogRuntime.wakes, activeAdapter, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(first open) error = %v", err)
	}
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Queue(%q) error = %v", wakeID, err)
	}
	grantID := session.Grant.ID
	if _, err := runtime.Start(session.ID, grantID); err != nil {
		t.Fatalf("Start(%q) error = %v", session.ID, err)
	}
	advanceResult := make(chan struct {
		session Session
		err     error
	}, 1)
	go func() {
		advanced, advanceErr := runtime.Advance(context.Background(), session.ID, grantID)
		advanceResult <- struct {
			session Session
			err     error
		}{session: advanced, err: advanceErr}
	}()
	select {
	case <-activeAdapter.started:
	case <-time.After(time.Second):
		t.Fatal("active adapter did not start before cancellation")
	}
	repository.mu.Lock()
	beforeCancel := cloneSession(repository.snapshot.Sessions[0])
	repository.mu.Unlock()
	if beforeCancel.State != StateRunning || beforeCancel.InFlightStep != 1 {
		t.Fatalf("persisted running step = state %q in-flight %d; want running with step 1 in flight", beforeCancel.State, beforeCancel.InFlightStep)
	}
	cancelled, err := runtime.Cancel(session.ID)
	if err != nil || cancelled.State != StateCancelled || cancelled.InFlightStep != 1 || cancelled.Grant.State != GrantRevoked {
		t.Fatalf("Cancel(%q) = state %q in-flight %d grant %q error %v; want cancelled/revoked with durable in-flight marker until adapter unwinds", session.ID, cancelled.State, cancelled.InFlightStep, cancelled.Grant.State, err)
	}
	repository.mu.Lock()
	cancelledRecord := cloneSession(repository.snapshot.Sessions[0])
	repository.mu.Unlock()
	if cancelledRecord.State != StateCancelled || cancelledRecord.InFlightStep != 1 {
		t.Fatalf("persisted cancellation = state %q in-flight %d; want cancelled with step marked interrupted", cancelledRecord.State, cancelledRecord.InFlightStep)
	}

	recoveryAdapter := &recoveryCountingAdapter{}
	recovered, err := NewPersistentRuntime(context.Background(), catalogRuntime.wakes, recoveryAdapter, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(reopen after in-flight cancellation) error = %v", err)
	}
	got, err := recovered.Get(session.ID)
	if err != nil || got.State != StateCancelled || got.Step != 0 || got.InFlightStep != 0 || got.Grant.ID != "" || got.Grant.State != GrantRevoked {
		t.Fatalf("Get(recovered cancelled session) = state %q step %d in-flight %d grant %q/%q error %v; want cancelled at step 0, no in-flight marker, and revoked grant", got.State, got.Step, got.InFlightStep, got.Grant.ID, got.Grant.State, err)
	}
	if _, err := recovered.Start(session.ID, grantID); !errors.Is(err, ErrGrantRevoked) {
		t.Fatalf("Start(recovered cancelled session, old grant) error = %v; want ErrGrantRevoked", err)
	}
	if recoveryAdapter.calls != 0 {
		t.Fatalf("adapter calls during recovery = %d; cancelled work must not replay", recoveryAdapter.calls)
	}
	repository.mu.Lock()
	persisted := cloneSession(repository.snapshot.Sessions[0])
	repository.mu.Unlock()
	if persisted.InFlightStep != 0 || persisted.PersistenceRevision != cancelledRecord.PersistenceRevision+1 {
		t.Fatalf("persisted recovery session = in-flight %d revision %d; want marker cleared at next revision after cancellation", persisted.InFlightStep, persisted.PersistenceRevision)
	}
	releaseAdapter()
	select {
	case advanced := <-advanceResult:
		if !errors.Is(advanced.err, ErrRepositoryConflict) || advanced.session.ID != "" {
			t.Fatalf("pre-restart Advance result = session %q error %v; want stale writer rejected after recovery revision", advanced.session.ID, advanced.err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled adapter did not unwind after cancellation")
	}
}

func TestPersistentRuntimeReopensQueuedAndCheckpointedSessionsWithoutReplay(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name             string
		initialState     string
		wantState        string
		wantStep         int
		resumeAction     string
		wantRevisionBump bool
	}{
		{name: "queued", initialState: StateQueued, wantState: StateQueued, wantStep: 0, resumeAction: "start"},
		{name: "running checkpoint", initialState: StateRunning, wantState: StatePaused, wantStep: 1, resumeAction: "resume", wantRevisionBump: true},
		{name: "paused checkpoint", initialState: StatePaused, wantState: StatePaused, wantStep: 1, resumeAction: "resume"},
	} {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			catalogRuntime, wakeID := newTestRuntime(t, SyntheticAdapter{})
			repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: "pp-0123456789abcdef0123456789abcdef"}}
			firstAdapter := &recordingRuntimeAdapter{}
			runtime, err := NewPersistentRuntime(context.Background(), catalogRuntime.wakes, firstAdapter, repository)
			if err != nil {
				t.Fatalf("NewPersistentRuntime(first open) error = %v", err)
			}
			session, err := runtime.Queue(testQueueRequest(wakeID))
			if err != nil {
				t.Fatalf("Runtime.Queue(%q) error = %v", wakeID, err)
			}
			if testCase.initialState != StateQueued {
				started, startErr := runtime.Start(session.ID, session.Grant.ID)
				if startErr != nil || started.State != StateRunning {
					t.Fatalf("Runtime.Start(%q) = state %q error %v", session.ID, started.State, startErr)
				}
				checkpoint, advanceErr := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
				if advanceErr != nil || checkpoint.State != StateRunning || checkpoint.Step != 1 {
					t.Fatalf("Runtime.Advance(step 1) = state %q step %d error %v", checkpoint.State, checkpoint.Step, advanceErr)
				}
				if testCase.initialState == StatePaused {
					paused, pauseErr := runtime.Pause(session.ID, session.Grant.ID)
					if pauseErr != nil || paused.State != StatePaused {
						t.Fatalf("Runtime.Pause(%q) = state %q error %v", session.ID, paused.State, pauseErr)
					}
				}
			}
			storedBefore := snapshotTestAgentSession(t, repository)
			storedRevision := storedBefore.PersistenceRevision
			if storedBefore.Step != testCase.wantStep || storedBefore.State != testCase.initialState {
				t.Fatalf("persisted pre-restart session = state %q step %d; want %q/%d", storedBefore.State, storedBefore.Step, testCase.initialState, testCase.wantStep)
			}

			recoveredAdapter := &recordingRuntimeAdapter{}
			reopened, err := NewPersistentRuntime(context.Background(), catalogRuntime.wakes, recoveredAdapter, repository)
			if err != nil {
				t.Fatalf("NewPersistentRuntime(reopen) error = %v", err)
			}
			recovered, err := reopened.Get(session.ID)
			if err != nil || recovered.State != testCase.wantState || recovered.Step != testCase.wantStep || recovered.InFlightStep != 0 ||
				recovered.Grant.ID != "" || recovered.Grant.State != GrantRevoked || recovered.Result != nil ||
				!equalStrings(recovered.ContextScope, session.ContextScope) || !equalStrings(recovered.ToolScope, session.ToolScope) {
				t.Fatalf("recovered session = state %q step %d in-flight %d grant %q/%q result %#v context %v tools %v error %v; want exact safe checkpoint %q/%d", recovered.State, recovered.Step, recovered.InFlightStep, recovered.Grant.ID, recovered.Grant.State, recovered.Result, recovered.ContextScope, recovered.ToolScope, err, testCase.wantState, testCase.wantStep)
			}
			if calls := recoveredAdapter.stepsSnapshot(); len(calls) != 0 {
				t.Fatalf("adapter steps during reopen = %v; recovery must not dispatch work", calls)
			}
			wantRecoveredRevision := storedRevision
			if testCase.wantRevisionBump {
				wantRecoveredRevision++
			}
			if recovered.PersistenceRevision != wantRecoveredRevision {
				t.Fatalf("recovered session persistence revision = %d, want exact revision %d", recovered.PersistenceRevision, wantRecoveredRevision)
			}

			reauthorized, err := reopened.Reauthorize(recovered.ID, true)
			if err != nil || reauthorized.Grant.ID == "" || reauthorized.Grant.State != GrantActive ||
				!equalStrings(reauthorized.ContextScope, session.ContextScope) || !equalStrings(reauthorized.ToolScope, session.ToolScope) {
				t.Fatalf("Reauthorize(recovered exact scope) = grant %q/%q context %v tools %v error %v", reauthorized.Grant.ID, reauthorized.Grant.State, reauthorized.ContextScope, reauthorized.ToolScope, err)
			}
			if testCase.resumeAction == "start" {
				if _, err := reopened.Start(recovered.ID, reauthorized.Grant.ID); err != nil {
					t.Fatalf("Start(recovered queued session) error = %v", err)
				}
			} else if _, err := reopened.Resume(recovered.ID, reauthorized.Grant.ID); err != nil {
				t.Fatalf("Resume(recovered checkpoint) error = %v", err)
			}
			completed, err := reopened.Advance(context.Background(), recovered.ID, reauthorized.Grant.ID)
			wantNextStep := testCase.wantStep + 1
			wantState := StateCompleted
			wantResult := true
			if wantNextStep == 1 {
				wantState = StateRunning
				wantResult = false
			}
			if err != nil || completed.State != wantState || completed.Step != wantNextStep || (completed.Result != nil) != wantResult {
				t.Fatalf("Advance(recovered session) = state %q step %d result %#v error %v; want state %q, only next step %d, result present %v", completed.State, completed.Step, completed.Result, err, wantState, wantNextStep, wantResult)
			}
			if got := recoveredAdapter.stepsSnapshot(); len(got) != 1 || got[0] != wantNextStep {
				t.Fatalf("adapter steps after explicit recovery action = %v; want only next step %d", got, wantNextStep)
			}
		})
	}
}

func TestPersistentRuntimeRejectsInterruptedResultAfterRestartRecovery(t *testing.T) {
	t.Parallel()
	catalogRuntime, wakeID := newTestRuntime(t, SyntheticAdapter{})
	repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: "pp-0123456789abcdef0123456789abcdef"}}
	activeAdapter := &blockingCheckpointAdapter{started: make(chan StepInput, 1), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseAdapter := func() { releaseOnce.Do(func() { close(activeAdapter.release) }) }
	t.Cleanup(releaseAdapter)
	runtime, err := NewPersistentRuntime(context.Background(), catalogRuntime.wakes, activeAdapter, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(first open) error = %v", err)
	}
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v", session.ID, err)
	}
	advanceResult := make(chan error, 1)
	go func() {
		_, advanceErr := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
		advanceResult <- advanceErr
	}()
	select {
	case input := <-activeAdapter.started:
		if input.Step != 1 || input.WakeID != session.WakeID || input.EventID != session.EventID {
			t.Fatalf("adapter input at interrupted step = %+v; want exact step-1 wake binding", input)
		}
	case <-time.After(time.Second):
		t.Fatal("adapter did not reach the persisted in-flight checkpoint")
	}
	storedBefore := snapshotTestAgentSession(t, repository)
	if storedBefore.State != StateRunning || storedBefore.InFlightStep != 1 || storedBefore.PersistenceRevision == 0 {
		t.Fatalf("stored in-flight checkpoint = state %q step %d revision %d; want running/1 with exact revision", storedBefore.State, storedBefore.InFlightStep, storedBefore.PersistenceRevision)
	}

	recoveryAdapter := &recordingRuntimeAdapter{}
	reopened, err := NewPersistentRuntime(context.Background(), catalogRuntime.wakes, recoveryAdapter, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(restart during adapter step) error = %v", err)
	}
	recovered, err := reopened.Get(session.ID)
	if err != nil || recovered.State != StateFailed || recovered.FailureCode != "restart_interrupted_step" || recovered.Step != 0 || recovered.InFlightStep != 0 || recovered.Result != nil || recovered.Grant.State != GrantRevoked {
		t.Fatalf("recovered interrupted session = state %q code %q step %d in-flight %d result %#v grant %q error %v; want failed, cleared, revoked, and no result", recovered.State, recovered.FailureCode, recovered.Step, recovered.InFlightStep, recovered.Result, recovered.Grant.State, err)
	}
	if recovered.PersistenceRevision != storedBefore.PersistenceRevision+1 || len(recoveryAdapter.stepsSnapshot()) != 0 {
		t.Fatalf("restart recovery revision/calls = %d/%v; want exact CAS increment and no adapter dispatch", recovered.PersistenceRevision, recoveryAdapter.stepsSnapshot())
	}
	if _, err := reopened.Reauthorize(recovered.ID, true); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("Reauthorize(interrupted step) error = %v; want terminal failure to stay closed", err)
	}

	releaseAdapter()
	select {
	case err := <-advanceResult:
		if !errors.Is(err, ErrRepositoryConflict) {
			t.Fatalf("late pre-restart adapter result error = %v; want stale persistence revision rejected", err)
		}
	case <-time.After(time.Second):
		t.Fatal("pre-restart adapter did not return after release")
	}
	afterLateResult := snapshotTestAgentSession(t, repository)
	if afterLateResult.State != StateFailed || afterLateResult.FailureCode != "restart_interrupted_step" || afterLateResult.Result != nil || afterLateResult.PersistenceRevision != recovered.PersistenceRevision {
		t.Fatalf("stored state after late result = state %q code %q result %#v revision %d; want recovered failure unchanged at revision %d", afterLateResult.State, afterLateResult.FailureCode, afterLateResult.Result, afterLateResult.PersistenceRevision, recovered.PersistenceRevision)
	}
}

func TestPersistentRuntimeRejectsLateStepResultAfterWakeSourceVersionChanges(t *testing.T) {
	t.Parallel()
	catalogRuntime, wakeID := newTestRuntime(t, SyntheticAdapter{})
	snapshot := catalogRuntime.wakes.RuntimeSnapshot()
	wake, ok := findQueuedWake(snapshot, wakeID)
	if !ok {
		t.Fatal("synthetic source-version fixture has no queued wake")
	}
	wakes := &mutableRuntimeWakeCatalog{WakeCatalog: catalogRuntime.wakes, eventID: wake.EventID}
	repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: "pp-0123456789abcdef0123456789abcdef"}}
	activeAdapter := &blockingCheckpointAdapter{started: make(chan StepInput, 1), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseAdapter := func() { releaseOnce.Do(func() { close(activeAdapter.release) }) }
	t.Cleanup(releaseAdapter)
	runtime, err := NewPersistentRuntime(context.Background(), wakes, activeAdapter, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(source-version fixture) error = %v", err)
	}
	session, err := runtime.Queue(testQueueRequest(wakeID))
	if err != nil {
		t.Fatalf("Runtime.Queue(%q) error = %v", wakeID, err)
	}
	if _, err := runtime.Start(session.ID, session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v", session.ID, err)
	}
	advanceResult := make(chan struct {
		session Session
		err     error
	}, 1)
	go func() {
		advanced, advanceErr := runtime.Advance(context.Background(), session.ID, session.Grant.ID)
		advanceResult <- struct {
			session Session
			err     error
		}{session: advanced, err: advanceErr}
	}()
	select {
	case input := <-activeAdapter.started:
		if input.Step != 1 || input.PayloadSHA256 == "" {
			t.Fatalf("adapter input = %+v; want step 1 bound to the exact synthetic source digest", input)
		}
	case <-time.After(time.Second):
		t.Fatal("adapter did not start before source version changed")
	}
	wakes.changePayloadDigest()
	releaseAdapter()
	var advanced struct {
		session Session
		err     error
	}
	select {
	case advanced = <-advanceResult:
	case <-time.After(time.Second):
		t.Fatal("adapter did not return after the source version changed")
	}
	if advanced.err != nil || advanced.session.State != StateFailed || advanced.session.FailureCode != "source_version_changed" || advanced.session.Step != 0 || advanced.session.InFlightStep != 0 || advanced.session.Result != nil || advanced.session.Grant.State != GrantRevoked {
		t.Fatalf("Advance(after source version change) = state %q code %q step %d in-flight %d result %#v grant %q error %v; want failed/revoked with no late result", advanced.session.State, advanced.session.FailureCode, advanced.session.Step, advanced.session.InFlightStep, advanced.session.Result, advanced.session.Grant.State, advanced.err)
	}
	stored := snapshotTestAgentSession(t, repository)
	if stored.State != StateFailed || stored.FailureCode != "source_version_changed" || stored.Result != nil || stored.PersistenceRevision != advanced.session.PersistenceRevision {
		t.Fatalf("persisted changed-source checkpoint = state %q code %q result %#v revision %d; want exact failed revision %d", stored.State, stored.FailureCode, stored.Result, stored.PersistenceRevision, advanced.session.PersistenceRevision)
	}
	if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); !errors.Is(err, ErrSessionConflict) {
		t.Errorf("Advance(source-version failed session) error = %v; want no redispatch", err)
	}
	recoveryAdapter := &recordingRuntimeAdapter{}
	reopened, err := NewPersistentRuntime(context.Background(), wakes, recoveryAdapter, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(reopen after source-version failure) error = %v", err)
	}
	recovered, err := reopened.Get(session.ID)
	if err != nil || recovered.State != StateFailed || recovered.FailureCode != "source_version_changed" || recovered.Result != nil || recovered.PersistenceRevision != stored.PersistenceRevision || len(recoveryAdapter.stepsSnapshot()) != 0 {
		t.Fatalf("recovered changed-source session = state %q code %q result %#v revision %d adapter steps %v error %v; want unchanged failure and no replay", recovered.State, recovered.FailureCode, recovered.Result, recovered.PersistenceRevision, recoveryAdapter.stepsSnapshot(), err)
	}
}

func newTestRuntime(t *testing.T, adapter Adapter) (*Runtime, string) {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind:       "email.message.received",
		Source:     "synthetic.email",
		ExternalID: "synthetic-message-1",
		Subject:    "SYNTHETIC-SUBJECT",
		Body:       syntheticBodyMarker,
	})
	if err != nil {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) error = %v, want nil", err)
	}
	if len(receipt.WakeRequests) == 0 {
		t.Fatal("WakeCoordinator.Receive(synthetic event) created no subscribed wake")
	}
	return NewRuntime(wakes, adapter), receipt.WakeRequests[0].ID
}

func testQueueRequest(wakeID string) QueueRequest {
	return QueueRequest{
		WakeID:            wakeID,
		ContextScope:      []string{ScopeWakeReference, ScopeEventMetadata},
		ToolScope:         []string{ToolWakeStatusRead, ToolEventMetadataRead},
		ConfirmExactScope: true,
	}
}

func TestRuntimeDoesNotConsumeSourceAfterRevocationOrScopeChangeDuringResolve(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name   string
		change func(*testing.T, *syntheticSourceReadFixture, SourceReadGrant)
	}{
		{
			name: "grant revoked",
			change: func(t *testing.T, fixture *syntheticSourceReadFixture, grant SourceReadGrant) {
				if _, err := fixture.runtime.RevokeSourceRead(fixture.session.ID, fixture.session.Grant.ID, grant.ID); err != nil {
					t.Fatalf("Runtime.RevokeSourceRead(%q) error = %v, want nil", grant.ID, err)
				}
			},
		},
		{
			name: "scope changed",
			change: func(_ *testing.T, fixture *syntheticSourceReadFixture, _ SourceReadGrant) {
				fixture.runtime.mu.Lock()
				session := fixture.runtime.sessions[fixture.session.ID]
				session.ContextScope = []string{ScopeWakeReference}
				session.ToolScope = []string{ToolWakeStatusRead}
				session.Grant.ContextScope = []string{ScopeWakeReference}
				session.Grant.ToolScope = []string{ToolWakeStatusRead}
				fixture.runtime.sessions[fixture.session.ID] = cloneSession(session)
				fixture.runtime.mu.Unlock()
			},
		},
	} {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			fixture := newSyntheticSourceReadFixture(t)
			adapter := &countingSourceConsumer{}
			fixture.runtime.adapter = adapter
			grant := fixture.grant(t, fixture.reference)
			document, err := fixture.resolve(context.Background(), fixture.reference)
			if err != nil {
				t.Fatalf("fixture.resolve() error = %v, want nil", err)
			}

			entered := make(chan struct{})
			release := make(chan struct{})
			result := make(chan error, 1)
			go func() {
				_, readErr := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(context.Context, SourceReference) (SourceDocument, error) {
					close(entered)
					<-release
					// Deliberately ignore cancellation and return the previously resolved
					// synthetic document to exercise the consumer boundary.
					return document, nil
				})
				result <- readErr
			}()
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("source resolver did not start")
			}

			testCase.change(t, fixture, grant)
			close(release)
			var readErr error
			select {
			case readErr = <-result:
			case <-time.After(time.Second):
				t.Fatal("source read did not return after resolver release")
			}
			if !errors.Is(readErr, ErrSourceReadRevoked) {
				t.Errorf("Runtime.ReadGrantedSource(after %s) error = %v, want ErrSourceReadRevoked", testCase.name, readErr)
			}
			if calls := adapter.callCount(); calls != 0 {
				t.Errorf("SourceConsumer calls after %s = %d, want 0", testCase.name, calls)
			}
			session, getErr := fixture.runtime.Get(fixture.session.ID)
			if getErr != nil || session.SourceRead != nil {
				t.Errorf("Runtime.Get() after %s = receipt %+v error %v, want no receipt", testCase.name, session.SourceRead, getErr)
			}
		})
	}
}

func TestRuntimePauseAndResumeCannotReuseInFlightSourceGrant(t *testing.T) {
	t.Parallel()
	fixture := newSyntheticSourceReadFixture(t)
	adapter := &countingSourceConsumer{}
	fixture.runtime.adapter = adapter
	grant := fixture.grant(t, fixture.reference)
	document, err := fixture.resolve(context.Background(), fixture.reference)
	if err != nil {
		t.Fatalf("fixture.resolve() error = %v, want nil", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, readErr := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(context.Context, SourceReference) (SourceDocument, error) {
			close(entered)
			<-release
			return document, nil
		})
		result <- readErr
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("source resolver did not start")
	}

	paused, err := fixture.runtime.Pause(fixture.session.ID, fixture.session.Grant.ID)
	if err != nil || paused.State != StatePaused {
		t.Fatalf("Runtime.Pause() = state %q, error %v, want paused", paused.State, err)
	}
	close(release)
	select {
	case readErr := <-result:
		if !errors.Is(readErr, ErrSourceReadRevoked) {
			t.Errorf("in-flight Runtime.ReadGrantedSource(after pause) error = %v, want ErrSourceReadRevoked", readErr)
		}
	case <-time.After(time.Second):
		t.Fatal("source read did not return after resolver release")
	}
	if calls := adapter.callCount(); calls != 0 {
		t.Errorf("SourceConsumer calls after pause = %d, want 0", calls)
	}

	resumed, err := fixture.runtime.Resume(fixture.session.ID, fixture.session.Grant.ID)
	if err != nil || resumed.State != StateRunning {
		t.Fatalf("Runtime.Resume() = state %q, error %v, want running", resumed.State, err)
	}
	if _, err := fixture.runtime.ReadGrantedSource(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, func(context.Context, SourceReference) (SourceDocument, error) {
		t.Error("stale source grant invoked its resolver after pause/resume")
		return SourceDocument{}, nil
	}); !errors.Is(err, ErrSourceReadRevoked) {
		t.Errorf("Runtime.ReadGrantedSource(stale grant after pause/resume) error = %v, want ErrSourceReadRevoked", err)
	}
	if calls := adapter.callCount(); calls != 0 {
		t.Errorf("SourceConsumer calls after stale post-resume retry = %d, want 0", calls)
	}
}

type countingSourceConsumer struct {
	mu    sync.Mutex
	calls int
}

func (adapter *countingSourceConsumer) Advance(ctx context.Context, input StepInput) (StepResult, error) {
	return SyntheticAdapter{}.Advance(ctx, input)
}

func (adapter *countingSourceConsumer) ConsumeSource(ctx context.Context, input SourceConsumptionInput) (SourceConsumptionResult, error) {
	adapter.mu.Lock()
	adapter.calls++
	adapter.mu.Unlock()
	return SyntheticAdapter{}.ConsumeSource(ctx, input)
}

func (adapter *countingSourceConsumer) callCount() int {
	adapter.mu.Lock()
	defer adapter.mu.Unlock()
	return adapter.calls
}

type snapshotAgentSessionRepository struct {
	mu       sync.Mutex
	snapshot AgentSessionSnapshot
}

func (repository *snapshotAgentSessionRepository) LoadAgentSessions(ctx context.Context) (AgentSessionSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return AgentSessionSnapshot{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	snapshot := repository.snapshot
	snapshot.Sessions = make([]Session, len(repository.snapshot.Sessions))
	for index, session := range repository.snapshot.Sessions {
		snapshot.Sessions[index] = cloneSession(session)
	}
	return snapshot, nil
}

func (repository *snapshotAgentSessionRepository) CreateAgentSession(ctx context.Context, expectedStoreID string, session Session) (AgentRepositoryVersion, error) {
	if err := ctx.Err(); err != nil {
		return AgentRepositoryVersion{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if expectedStoreID != repository.snapshot.StoreID {
		return AgentRepositoryVersion{}, errors.New("synthetic snapshot repository store mismatch")
	}
	for _, current := range repository.snapshot.Sessions {
		if current.ID == session.ID || current.WakeID == session.WakeID {
			return AgentRepositoryVersion{}, snapshotAgentSessionConflict{}
		}
	}
	session = persistTestAgentSession(session, 1)
	repository.snapshot.Sessions = append(repository.snapshot.Sessions, session)
	repository.snapshot.Revision++
	return AgentRepositoryVersion{SessionRevision: 1, StoreRevision: repository.snapshot.Revision}, nil
}

func (repository *snapshotAgentSessionRepository) SaveAgentSession(ctx context.Context, expectedStoreID string, expectedRevision uint64, session Session) (AgentRepositoryVersion, error) {
	if err := ctx.Err(); err != nil {
		return AgentRepositoryVersion{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if expectedStoreID != repository.snapshot.StoreID {
		return AgentRepositoryVersion{}, errors.New("synthetic snapshot repository store mismatch")
	}
	for index, current := range repository.snapshot.Sessions {
		if current.ID != session.ID {
			continue
		}
		if current.PersistenceRevision != expectedRevision {
			return AgentRepositoryVersion{}, snapshotAgentSessionConflict{}
		}
		session = persistTestAgentSession(session, expectedRevision+1)
		repository.snapshot.Sessions[index] = session
		repository.snapshot.Revision++
		return AgentRepositoryVersion{
			SessionRevision: session.PersistenceRevision,
			StoreRevision:   repository.snapshot.Revision,
		}, nil
	}
	return AgentRepositoryVersion{}, errors.New("synthetic snapshot repository session not found")
}

func persistTestAgentSession(session Session, revision uint64) Session {
	session = cloneSession(session)
	session.PersistenceRevision = revision
	session.Grant.ID = ""
	session.Grant.State = GrantRevoked
	if session.Grant.RevokedAt == nil {
		revokedAt := session.UpdatedAt
		if revokedAt.IsZero() {
			revokedAt = time.Now().UTC()
		}
		session.Grant.RevokedAt = &revokedAt
	}
	if session.SourceRead != nil {
		session.SourceRead.GrantID = ""
	}
	return session
}

type snapshotAgentSessionConflict struct{}

func snapshotTestAgentSession(t *testing.T, repository *snapshotAgentSessionRepository) Session {
	t.Helper()
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if len(repository.snapshot.Sessions) != 1 {
		t.Fatalf("synthetic repository session count = %d, want 1", len(repository.snapshot.Sessions))
	}
	return cloneSession(repository.snapshot.Sessions[0])
}

func (snapshotAgentSessionConflict) Error() string {
	return "synthetic snapshot repository revision conflict"
}

func (snapshotAgentSessionConflict) AgentRuntimeConflict() bool { return true }

type recoveryCountingAdapter struct {
	calls int
}

func (adapter *recoveryCountingAdapter) Advance(ctx context.Context, input StepInput) (StepResult, error) {
	adapter.calls++
	return SyntheticAdapter{}.Advance(ctx, input)
}

type recordingRuntimeAdapter struct {
	mu    sync.Mutex
	steps []int
}

func (adapter *recordingRuntimeAdapter) Advance(ctx context.Context, input StepInput) (StepResult, error) {
	adapter.mu.Lock()
	adapter.steps = append(adapter.steps, input.Step)
	adapter.mu.Unlock()
	return SyntheticAdapter{}.Advance(ctx, input)
}

func (adapter *recordingRuntimeAdapter) stepsSnapshot() []int {
	adapter.mu.Lock()
	defer adapter.mu.Unlock()
	return append([]int(nil), adapter.steps...)
}

type blockingCheckpointAdapter struct {
	started chan StepInput
	release chan struct{}
}

func (adapter *blockingCheckpointAdapter) Advance(_ context.Context, input StepInput) (StepResult, error) {
	adapter.started <- input
	<-adapter.release
	return StepResult{Status: "checkpoint", Detail: "Synthetic late result after exact source recheck."}, nil
}

type mutableRuntimeWakeCatalog struct {
	WakeCatalog
	mu      sync.Mutex
	eventID string
	changed bool
}

func (catalog *mutableRuntimeWakeCatalog) RuntimeSnapshot() agentcontext.RuntimeSnapshot {
	snapshot := catalog.WakeCatalog.RuntimeSnapshot()
	catalog.mu.Lock()
	changed := catalog.changed
	catalog.mu.Unlock()
	if changed {
		for index := range snapshot.EventMetadata {
			if snapshot.EventMetadata[index].ID != catalog.eventID {
				continue
			}
			digest := strings.Repeat("0", 64)
			if snapshot.EventMetadata[index].PayloadHash == digest {
				digest = strings.Repeat("1", 64)
			}
			snapshot.EventMetadata[index].PayloadHash = digest
		}
	}
	return snapshot
}

func (catalog *mutableRuntimeWakeCatalog) changePayloadDigest() {
	catalog.mu.Lock()
	catalog.changed = true
	catalog.mu.Unlock()
}

type blockingAdapter struct {
	started chan StepInput
}

func (a *blockingAdapter) Advance(ctx context.Context, input StepInput) (StepResult, error) {
	a.started <- input
	<-ctx.Done()
	return StepResult{Status: "review_only", Detail: syntheticBodyMarker}, ctx.Err()
}

type lateSuccessAdapter struct {
	started chan StepInput
	release chan struct{}
	calls   int
}

func (a *lateSuccessAdapter) Advance(_ context.Context, input StepInput) (StepResult, error) {
	a.calls++
	a.started <- input
	<-a.release
	status := "checkpoint"
	if input.Step == 2 {
		status = "review_only"
	}
	return StepResult{Status: status, Detail: "Synthetic late result after cancellation."}, nil
}

type ignoresCancellationAdapter struct {
	started chan struct{}
	release chan struct{}
}

func (a *ignoresCancellationAdapter) Advance(_ context.Context, input StepInput) (StepResult, error) {
	close(a.started)
	<-a.release
	status := "checkpoint"
	if input.Step == 2 {
		status = "review_only"
	}
	return StepResult{Status: status, Detail: syntheticBodyMarker}, nil
}

type lateCancellationAdapter struct {
	started chan struct{}
	release chan struct{}
	calls   int
}

func (a *lateCancellationAdapter) Advance(_ context.Context, input StepInput) (StepResult, error) {
	a.calls++
	status := "checkpoint"
	if input.Step == 2 {
		close(a.started)
		<-a.release
		status = "review_only"
	}
	return StepResult{Status: status, Detail: "Synthetic late-cancellation checkpoint."}, nil
}

type signalingWakeCatalog struct {
	delegate     WakeCatalog
	signalOnCall int
	observed     chan struct{}
	calls        int
	mu           sync.Mutex
}

func (c *signalingWakeCatalog) RuntimeSnapshot() agentcontext.RuntimeSnapshot {
	snapshot := c.delegate.RuntimeSnapshot()
	c.mu.Lock()
	c.calls++
	if c.calls == c.signalOnCall {
		close(c.observed)
	}
	c.mu.Unlock()
	return snapshot
}

type gatedWakeCatalog struct {
	delegate    WakeCatalog
	blockOnCall int
	observed    chan struct{}
	release     chan struct{}
	mu          sync.Mutex
	calls       int
}

func (catalog *gatedWakeCatalog) RuntimeSnapshot() agentcontext.RuntimeSnapshot {
	snapshot := catalog.delegate.RuntimeSnapshot()
	catalog.mu.Lock()
	catalog.calls++
	block := catalog.calls == catalog.blockOnCall
	if block {
		close(catalog.observed)
	}
	catalog.mu.Unlock()
	if block {
		<-catalog.release
	}
	return snapshot
}

type failingAdapter struct{}

func (failingAdapter) Advance(context.Context, StepInput) (StepResult, error) {
	return StepResult{}, errors.New(syntheticBodyMarker)
}

type markerAdapter struct{}

func (markerAdapter) Advance(_ context.Context, input StepInput) (StepResult, error) {
	status := "checkpoint"
	if input.Step == 2 {
		status = "review_only"
	}
	return StepResult{Status: status, Detail: syntheticBodyMarker}, nil
}

type captureStepAdapter struct {
	input StepInput
}

func (a *captureStepAdapter) Advance(ctx context.Context, input StepInput) (StepResult, error) {
	if err := ctx.Err(); err != nil {
		return StepResult{}, err
	}
	a.input = input
	return StepResult{Status: "checkpoint", Detail: "Synthetic runtime test checkpoint."}, nil
}

type cancelWakeStepAdapter struct {
	cancel func() error
}

func (a cancelWakeStepAdapter) Advance(ctx context.Context, input StepInput) (StepResult, error) {
	if err := ctx.Err(); err != nil {
		return StepResult{}, err
	}
	if err := a.cancel(); err != nil {
		return StepResult{}, err
	}
	return StepResult{Status: "checkpoint", Detail: "synthetic step completed after its wake was cancelled"}, nil
}
