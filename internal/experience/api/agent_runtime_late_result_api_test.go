package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const lateRuntimeResultMarker = "SYNTHETIC-LATE-RESULT-MUST-NOT-COMMIT"

type blockedLateRuntimeAdapter struct {
	calls   atomic.Int32
	started chan agents.StepInput
	release chan struct{}
}

func (adapter *blockedLateRuntimeAdapter) Advance(_ context.Context, input agents.StepInput) (agents.StepResult, error) {
	adapter.calls.Add(1)
	if input.Step == 1 {
		return agents.StepResult{Status: "checkpoint", Detail: "Synthetic checkpoint."}, nil
	}
	if input.Step != 2 {
		return agents.StepResult{}, agents.ErrSessionConflict
	}
	adapter.started <- input
	<-adapter.release // Deliberately ignore cancellation and return after exact scope revocation.
	return agents.StepResult{Status: "review_only", Detail: lateRuntimeResultMarker}, nil
}

type concurrentAgentRuntimeAuthorizer struct {
	status securityBoundaryStatus
	calls  atomic.Int32
}

func (authorizer *concurrentAgentRuntimeAuthorizer) SecurityBoundaryStatus() securityBoundaryStatus {
	return authorizer.status
}

func (authorizer *concurrentAgentRuntimeAuthorizer) AuthorizeSensitiveAction(context.Context, *http.Request) error {
	authorizer.calls.Add(1)
	return nil
}

func TestAgentRuntimeAPIRevocationDiscardsLateAdapterResultAndReplayDoesNotRedispatch(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind:       "email.message.received",
		Source:     "synthetic.email",
		ExternalID: "synthetic-runtime-api-revoke-late-1",
		Subject:    "SYNTHETIC-SUBJECT",
		Body:       agentRuntimeBodyMarker,
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(synthetic revocation event) = %d wakes, error %v; want a queued wake", len(receipt.WakeRequests), err)
	}

	adapter := &blockedLateRuntimeAdapter{
		started: make(chan agents.StepInput, 1),
		release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	releaseAdapter := func() { releaseOnce.Do(func() { close(adapter.release) }) }
	defer releaseAdapter()

	runtime := agents.NewRuntime(wakes, adapter)
	authorizer := &concurrentAgentRuntimeAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{
		wakes:                 wakes,
		agentRuntime:          runtime,
		ownerActionAuthorizer: authorizer,
	}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)

	wake := receipt.WakeRequests[0]
	queueBody, err := json.Marshal(agents.QueueRequest{
		WakeID:            wake.ID,
		ContextScope:      []string{agents.ScopeWakeReference},
		ToolScope:         []string{agents.ToolWakeStatusRead},
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("json.Marshal(exact reference-only queue request) = %v", err)
	}
	queueResponse := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(queueBody))
	if queueResponse.Code != http.StatusCreated {
		t.Fatalf("POST runtime queue = %d %s; want 201", queueResponse.Code, queueResponse.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(queueResponse.Body.Bytes(), &session); err != nil {
		t.Fatalf("json.Unmarshal(queued runtime session) = %v, body %s", err, queueResponse.Body.String())
	}
	if session.State != agents.StateQueued ||
		!equalRuntimeScope(session.ContextScope, []string{agents.ScopeWakeReference}) ||
		!equalRuntimeScope(session.ToolScope, []string{agents.ToolWakeStatusRead}) ||
		session.Result != nil || session.InFlightStep != 0 {
		t.Fatalf("queued session = state %q scopes %v/%v result %#v in-flight %d; want exact reference-only queued checkpoint", session.State, session.ContextScope, session.ToolScope, session.Result, session.InFlightStep)
	}
	if jsonBody := queueResponse.Body.String(); containsRuntimePrivateMarker(jsonBody) {
		t.Fatalf("queued session response exposed synthetic content: %s", jsonBody)
	}

	base := "/api/v1/agent-runtime/sessions/" + session.ID
	grantBody, err := json.Marshal(map[string]string{"grant_id": session.Grant.ID})
	if err != nil {
		t.Fatalf("json.Marshal(exact session grant request) = %v", err)
	}
	startResponse := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", string(grantBody))
	if startResponse.Code != http.StatusOK {
		t.Fatalf("POST runtime start = %d %s; want 200", startResponse.Code, startResponse.Body.String())
	}
	firstAdvance := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", string(grantBody))
	if firstAdvance.Code != http.StatusOK || json.Unmarshal(firstAdvance.Body.Bytes(), &session) != nil ||
		session.State != agents.StateRunning || session.Step != 1 || session.InFlightStep != 0 || session.Result != nil {
		t.Fatalf("POST first runtime advance = %d %+v %s; want running at checkpoint 1", firstAdvance.Code, session, firstAdvance.Body.String())
	}
	if jsonBody := firstAdvance.Body.String(); containsRuntimePrivateMarker(jsonBody) {
		t.Fatalf("first checkpoint response exposed synthetic content: %s", jsonBody)
	}

	lateAdvanceResponse := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		lateAdvanceResponse <- serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", string(grantBody))
	}()
	var dispatched agents.StepInput
	select {
	case dispatched = <-adapter.started:
	case <-time.After(2 * time.Second):
		t.Fatal("second advance did not reach the deterministic blocking adapter")
	}
	if dispatched.Step != 2 ||
		!equalRuntimeScope(dispatched.ContextScope, []string{agents.ScopeWakeReference}) ||
		!equalRuntimeScope(dispatched.ToolScope, []string{agents.ToolWakeStatusRead}) ||
		dispatched.EventKind != "" || dispatched.EventSource != "" || dispatched.PayloadSHA256 != "" {
		t.Fatalf("blocked adapter input = step %d scopes %v/%v event %q source %q digest %q; want step 2 with reference-only scope and no event metadata", dispatched.Step, dispatched.ContextScope, dispatched.ToolScope, dispatched.EventKind, dispatched.EventSource, dispatched.PayloadSHA256)
	}
	if adapter.calls.Load() != 2 {
		t.Fatalf("adapter dispatch count at blocked step = %d; want exactly two distinct steps", adapter.calls.Load())
	}

	duplicateWhileRunning := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", string(grantBody))
	if duplicateWhileRunning.Code != http.StatusConflict {
		t.Fatalf("replayed POST runtime advance while step 2 is in flight = %d %s; want 409 without a second adapter invocation", duplicateWhileRunning.Code, duplicateWhileRunning.Body.String())
	}
	if adapter.calls.Load() != 2 {
		t.Fatalf("adapter dispatch count after in-flight replay = %d; want unchanged at 2", adapter.calls.Load())
	}

	revokeBody, err := json.Marshal(map[string]string{"grant_id": session.Grant.ID})
	if err != nil {
		t.Fatalf("json.Marshal(exact revocation request) = %v", err)
	}
	revokeResponse := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/revoke", string(revokeBody))
	if revokeResponse.Code != http.StatusOK || json.Unmarshal(revokeResponse.Body.Bytes(), &session) != nil ||
		session.State != agents.StateCancelled || session.Grant.State != agents.GrantRevoked || session.Result != nil {
		t.Fatalf("POST exact runtime scope revoke = %d state %q grant %q result %#v %s; want cancelled/revoked with no result", revokeResponse.Code, session.State, session.Grant.State, session.Result, revokeResponse.Body.String())
	}
	if jsonBody := revokeResponse.Body.String(); containsRuntimePrivateMarker(jsonBody) {
		t.Fatalf("revocation response exposed synthetic content: %s", jsonBody)
	}

	releaseAdapter()
	var lateAdvance *httptest.ResponseRecorder
	select {
	case lateAdvance = <-lateAdvanceResponse:
	case <-time.After(2 * time.Second):
		t.Fatal("late adapter result did not return after revocation")
	}
	var lateSession agents.Session
	if lateAdvance.Code != http.StatusOK || json.Unmarshal(lateAdvance.Body.Bytes(), &lateSession) != nil ||
		lateSession.State != agents.StateCancelled || lateSession.Grant.State != agents.GrantRevoked ||
		lateSession.Step != 1 || lateSession.InFlightStep != 0 || lateSession.Result != nil {
		t.Fatalf("late advance response = %d state %q grant %q step %d in-flight %d result %#v %s; want unchanged cancelled checkpoint and discarded result", lateAdvance.Code, lateSession.State, lateSession.Grant.State, lateSession.Step, lateSession.InFlightStep, lateSession.Result, lateAdvance.Body.String())
	}
	if jsonBody := lateAdvance.Body.String(); containsRuntimePrivateMarker(jsonBody) || strings.Contains(jsonBody, lateRuntimeResultMarker) {
		t.Fatalf("late advance response exposed an event body or uncommitted adapter result: %s", jsonBody)
	}

	readback := serveAgentRuntimeRequest(mux, http.MethodGet, base, "")
	var readbackSession agents.Session
	if readback.Code != http.StatusOK || json.Unmarshal(readback.Body.Bytes(), &readbackSession) != nil ||
		readbackSession.State != agents.StateCancelled || readbackSession.Grant.State != agents.GrantRevoked ||
		readbackSession.Step != 1 || readbackSession.InFlightStep != 0 || readbackSession.Result != nil {
		t.Fatalf("GET exact runtime session after late result = %d state %q grant %q step %d in-flight %d result %#v %s; want terminal no-result checkpoint", readback.Code, readbackSession.State, readbackSession.Grant.State, readbackSession.Step, readbackSession.InFlightStep, readbackSession.Result, readback.Body.String())
	}
	assertRuntimeOverviewShowsTerminalSession(t, mux, session.ID)

	replayedAfterTerminal := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", string(grantBody))
	if replayedAfterTerminal.Code != http.StatusConflict {
		t.Fatalf("replayed POST runtime advance after terminal revoke = %d %s; want 409", replayedAfterTerminal.Code, replayedAfterTerminal.Body.String())
	}
	if adapter.calls.Load() != 2 {
		t.Fatalf("adapter dispatch count after terminal replay = %d; want exactly 2 with no replayed invocation", adapter.calls.Load())
	}
	if authorizer.calls.Load() != 9 {
		t.Fatalf("owner-boundary checks = %d; want all nine queue/start/advance/replay/revoke/readback/overview requests to be checked", authorizer.calls.Load())
	}
}

func TestAgentRuntimeAPICancelDiscardsLateAdapterResultAndReplayDoesNotRedispatch(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-runtime-api-cancel-late-1",
		Subject: "SYNTHETIC-SUBJECT", Body: agentRuntimeBodyMarker,
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(synthetic cancellation event) = %d wakes, error %v; want a queued wake", len(receipt.WakeRequests), err)
	}
	adapter := &blockedLateRuntimeAdapter{started: make(chan agents.StepInput, 1), release: make(chan struct{})}
	var releaseOnce sync.Once
	releaseAdapter := func() { releaseOnce.Do(func() { close(adapter.release) }) }
	defer releaseAdapter()
	runtime := agents.NewRuntime(wakes, adapter)
	handler := &Handler{
		wakes:                 wakes,
		agentRuntime:          runtime,
		ownerActionAuthorizer: &concurrentAgentRuntimeAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)

	wake := receipt.WakeRequests[0]
	queueBody, err := json.Marshal(agents.QueueRequest{
		WakeID: wake.ID, ContextScope: []string{agents.ScopeWakeReference},
		ToolScope: []string{agents.ToolWakeStatusRead}, ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("json.Marshal(exact reference-only queue request) error = %v", err)
	}
	queueResponse := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(queueBody))
	var session agents.Session
	if queueResponse.Code != http.StatusCreated || json.Unmarshal(queueResponse.Body.Bytes(), &session) != nil {
		t.Fatalf("POST runtime queue = %d %s; want 201 with exact synthetic session", queueResponse.Code, queueResponse.Body.String())
	}
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	grantBody, err := json.Marshal(map[string]string{"grant_id": session.Grant.ID})
	if err != nil {
		t.Fatalf("json.Marshal(exact runtime grant) error = %v", err)
	}
	if response := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", string(grantBody)); response.Code != http.StatusOK {
		t.Fatalf("POST runtime start = %d %s; want 200", response.Code, response.Body.String())
	}
	firstAdvance := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", string(grantBody))
	if firstAdvance.Code != http.StatusOK || json.Unmarshal(firstAdvance.Body.Bytes(), &session) != nil || session.State != agents.StateRunning || session.Step != 1 {
		t.Fatalf("POST first runtime advance = %d state %q step %d %s; want running checkpoint 1", firstAdvance.Code, session.State, session.Step, firstAdvance.Body.String())
	}

	lateAdvanceResponse := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		lateAdvanceResponse <- serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", string(grantBody))
	}()
	select {
	case dispatched := <-adapter.started:
		if dispatched.Step != 2 || !equalRuntimeScope(dispatched.ContextScope, []string{agents.ScopeWakeReference}) ||
			!equalRuntimeScope(dispatched.ToolScope, []string{agents.ToolWakeStatusRead}) || dispatched.EventKind != "" || dispatched.EventSource != "" || dispatched.PayloadSHA256 != "" {
			t.Fatalf("blocked adapter input = %+v; want exact reference-only scope without event metadata", dispatched)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second advance did not reach the deterministic blocking adapter")
	}
	if adapter.calls.Load() != 2 {
		t.Fatalf("adapter dispatch count at blocked step = %d, want exactly two distinct steps", adapter.calls.Load())
	}

	cancelResponse := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/cancel", "")
	if cancelResponse.Code != http.StatusOK || json.Unmarshal(cancelResponse.Body.Bytes(), &session) != nil ||
		session.State != agents.StateCancelled || session.Grant.State != agents.GrantRevoked || session.Result != nil {
		t.Fatalf("POST runtime cancel while adapter is blocked = %d state %q grant %q result %#v %s; want cancelled/revoked without result", cancelResponse.Code, session.State, session.Grant.State, session.Result, cancelResponse.Body.String())
	}
	if body := cancelResponse.Body.String(); containsRuntimePrivateMarker(body) || strings.Contains(body, lateRuntimeResultMarker) {
		t.Fatalf("cancel response exposed source text or uncommitted result: %s", body)
	}
	if replay := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", string(grantBody)); replay.Code != http.StatusConflict || adapter.calls.Load() != 2 {
		t.Fatalf("POST advance after cancellation = %d calls %d; want conflict and no adapter redispatch", replay.Code, adapter.calls.Load())
	}

	releaseAdapter()
	var lateAdvance *httptest.ResponseRecorder
	select {
	case lateAdvance = <-lateAdvanceResponse:
	case <-time.After(2 * time.Second):
		t.Fatal("late adapter result did not return after session cancellation")
	}
	var lateSession agents.Session
	if lateAdvance.Code != http.StatusOK || json.Unmarshal(lateAdvance.Body.Bytes(), &lateSession) != nil ||
		lateSession.State != agents.StateCancelled || lateSession.Grant.State != agents.GrantRevoked ||
		lateSession.Step != 1 || lateSession.InFlightStep != 0 || lateSession.Result != nil {
		t.Fatalf("late advance after cancellation = %d state %q grant %q step %d in-flight %d result %#v %s; want unchanged cancelled checkpoint with discarded output", lateAdvance.Code, lateSession.State, lateSession.Grant.State, lateSession.Step, lateSession.InFlightStep, lateSession.Result, lateAdvance.Body.String())
	}
	if body := lateAdvance.Body.String(); containsRuntimePrivateMarker(body) || strings.Contains(body, lateRuntimeResultMarker) {
		t.Fatalf("late advance response exposed source text or uncommitted result: %s", body)
	}
	readback := serveAgentRuntimeRequest(mux, http.MethodGet, base, "")
	var readbackSession agents.Session
	if readback.Code != http.StatusOK || json.Unmarshal(readback.Body.Bytes(), &readbackSession) != nil ||
		readbackSession.State != agents.StateCancelled || readbackSession.Grant.State != agents.GrantRevoked ||
		readbackSession.Step != 1 || readbackSession.InFlightStep != 0 || readbackSession.Result != nil {
		t.Fatalf("GET session after late result = %d state %q grant %q step %d in-flight %d result %#v %s; want terminal no-result checkpoint", readback.Code, readbackSession.State, readbackSession.Grant.State, readbackSession.Step, readbackSession.InFlightStep, readbackSession.Result, readback.Body.String())
	}
	assertRuntimeOverviewShowsTerminalSession(t, mux, session.ID)
	if replay := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", string(grantBody)); replay.Code != http.StatusConflict || adapter.calls.Load() != 2 {
		t.Fatalf("POST terminal advance replay = %d calls %d; want conflict and exactly two total adapter steps", replay.Code, adapter.calls.Load())
	}
}

func assertRuntimeOverviewShowsTerminalSession(t *testing.T, mux *http.ServeMux, sessionID string) {
	t.Helper()
	response := serveAgentRuntimeRequest(mux, http.MethodGet, "/api/v1/agent-runtime", "")
	if response.Code != http.StatusOK {
		t.Fatalf("GET runtime overview = %d %s; want 200", response.Code, response.Body.String())
	}
	var overview agents.Overview
	if err := json.Unmarshal(response.Body.Bytes(), &overview); err != nil {
		t.Fatalf("decode runtime overview: %v; body %s", err, response.Body.String())
	}
	if overview.Retention != agents.SessionRetention || overview.Recovery != agents.SessionRecovery || overview.Qualification != "" ||
		overview.StoreID != "" || len(overview.Sessions) != 1 || overview.Sessions[0].ID != sessionID {
		t.Fatalf("runtime overview retention/recovery/qualification/store/sessions = %q/%q/%q/%q/%+v; want exact process-session-only status and one matching session", overview.Retention, overview.Recovery, overview.Qualification, overview.StoreID, overview.Sessions)
	}
	session := overview.Sessions[0]
	if session.State != agents.StateCancelled || session.Grant.State != agents.GrantRevoked ||
		session.Step != 1 || session.InFlightStep != 0 || session.Result != nil ||
		!equalRuntimeScope(session.ContextScope, []string{agents.ScopeWakeReference}) ||
		!equalRuntimeScope(session.ToolScope, []string{agents.ToolWakeStatusRead}) {
		t.Fatalf("runtime overview terminal session = state %q grant %q step %d in-flight %d result %#v scopes %v/%v; want cancelled/revoked without late output and with the exact reference-only scope", session.State, session.Grant.State, session.Step, session.InFlightStep, session.Result, session.ContextScope, session.ToolScope)
	}
	if body := response.Body.String(); containsRuntimePrivateMarker(body) || strings.Contains(body, lateRuntimeResultMarker) {
		t.Fatalf("GET runtime overview exposed event content or discarded adapter result: %s", body)
	}
}

func containsRuntimePrivateMarker(value string) bool {
	return strings.Contains(value, agentRuntimeBodyMarker) || strings.Contains(value, "SYNTHETIC-SUBJECT")
}
