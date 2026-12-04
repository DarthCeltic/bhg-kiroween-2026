package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestAgentRuntimeAPIFailedStepIsRedactedAndCannotDispatchAgain(t *testing.T) {
	t.Parallel()

	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind:       "email.message.received",
		Source:     "synthetic.email",
		ExternalID: "synthetic-runtime-failure-event",
		Subject:    "SYNTHETIC-FAILURE-SUBJECT",
		Body:       agentRuntimeBodyMarker,
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(synthetic failure fixture) = %d wakes, error %v; want a queued wake", len(receipt.WakeRequests), err)
	}

	store := newAgentRuntimeTestStore()
	repository, ok := store.(agents.AgentSessionRepository)
	if !ok {
		t.Fatal("synthetic test store does not implement the agent-session repository")
	}
	adapter := &apiFailingAgentRuntimeAdapter{}
	runtime, err := agents.NewPersistentRuntime(context.Background(), wakes, adapter, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(synthetic failing adapter) error = %v", err)
	}
	handler := &Handler{
		wakes:                 wakes,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
		passportStore:         store,
		agentRuntime:          runtime,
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
		t.Fatalf("json.Marshal(exact synthetic scope) error = %v", err)
	}
	response := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(queueBody))
	if response.Code != http.StatusCreated {
		t.Fatalf("POST runtime queue = %d %s; want 201", response.Code, response.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode queued session: %v", err)
	}
	if session.State != agents.StateQueued || strings.Join(session.ContextScope, "|") != agents.ScopeWakeReference || strings.Join(session.ToolScope, "|") != agents.ToolWakeStatusRead {
		t.Fatalf("queued scope = state %q context %v tools %v; want queued exact reference/status-only scope", session.State, session.ContextScope, session.ToolScope)
	}

	base := "/api/v1/agent-runtime/sessions/" + session.ID
	grantBody := `{"grant_id":"` + session.Grant.ID + `"}`
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", grantBody)
	if response.Code != http.StatusOK {
		t.Fatalf("POST runtime start = %d %s; want 200", response.Code, response.Body.String())
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", grantBody)
	if response.Code != http.StatusOK {
		t.Fatalf("POST runtime advance with failing synthetic adapter = %d %s; want 200 with a terminal failure record", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode failed session: %v", err)
	}
	if session.State != agents.StateFailed || session.FailureCode != "synthetic_step_failed" || session.Grant.State != agents.GrantRevoked || session.Step != 0 || session.InFlightStep != 0 || session.Result != nil {
		t.Fatalf("failed session = state %q code %q grant %q step %d inflight %d result %#v; want safe terminal state, revoked grant, and no result/checkpoint", session.State, session.FailureCode, session.Grant.State, session.Step, session.InFlightStep, session.Result)
	}
	if strings.Join(session.ContextScope, "|") != agents.ScopeWakeReference || strings.Join(session.ToolScope, "|") != agents.ToolWakeStatusRead {
		t.Fatalf("failed session scopes = context %v tools %v; want exact original scope", session.ContextScope, session.ToolScope)
	}
	if body := response.Body.String(); strings.Contains(body, agentRuntimeBodyMarker) || strings.Contains(body, "SYNTHETIC-FAILURE-SUBJECT") || strings.Contains(body, "adapter-private-error") {
		t.Fatalf("failed API response exposed source or adapter text: %s", body)
	}
	if adapter.calls != 1 {
		t.Fatalf("adapter calls = %d after failing advance; want exactly one", adapter.calls)
	}

	response = serveAgentRuntimeRequest(mux, http.MethodGet, base, "")
	if response.Code != http.StatusOK {
		t.Fatalf("GET runtime session after failure = %d %s; want 200", response.Code, response.Body.String())
	}
	var current agents.Session
	if err := json.Unmarshal(response.Body.Bytes(), &current); err != nil {
		t.Fatalf("decode current failed session: %v", err)
	}
	if current.State != agents.StateFailed || current.FailureCode != "synthetic_step_failed" || current.Grant.State != agents.GrantRevoked || current.Result != nil {
		t.Fatalf("GET failed session = state %q code %q grant %q result %#v; want current terminal failure", current.State, current.FailureCode, current.Grant.State, current.Result)
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", grantBody)
	if response.Code != http.StatusConflict {
		t.Fatalf("POST advance after failure = %d %s; want conflict", response.Code, response.Body.String())
	}
	if adapter.calls != 1 {
		t.Fatalf("adapter calls after terminal retry attempt = %d; want exactly one", adapter.calls)
	}
}

type apiFailingAgentRuntimeAdapter struct {
	calls int
}

func (adapter *apiFailingAgentRuntimeAdapter) Advance(context.Context, agents.StepInput) (agents.StepResult, error) {
	adapter.calls++
	return agents.StepResult{}, errors.New("adapter-private-error: " + agentRuntimeBodyMarker)
}
