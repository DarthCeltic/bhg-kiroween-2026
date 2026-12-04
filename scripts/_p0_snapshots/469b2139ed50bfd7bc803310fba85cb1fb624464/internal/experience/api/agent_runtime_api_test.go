package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const agentRuntimeBodyMarker = "SYNTHETIC-PRIVATE-EVENT-BODY-DO-NOT-EXPOSE"

func TestAgentRuntimeRoutesFailClosedUntilOwnerBoundaryIsQualified(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	handler := &Handler{
		wakes:                 wakes,
		ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer(),
	}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)

	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/agent-runtime", nil),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/agent-runtime/sessions", strings.NewReader(`{"wake_id":"wake_unknown"}`)),
		httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/agent-runtime/sessions/session_unknown/source-read-grants", strings.NewReader(`{"confirm_exact_source":true}`)),
	} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Errorf("protected runtime request %s %s = %d %s, want 409 with the owner-boundary recovery requirement", request.Method, request.URL.Path, response.Code, response.Body.String())
		}
	}
}

func TestAgentRuntimeAPIRunsOneExactSyntheticSessionAndReportsUnqualifiedPersistentCandidate(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind:       "email.message.received",
		Source:     "synthetic.email",
		ExternalID: "synthetic-runtime-message-1",
		Subject:    "SYNTHETIC-SUBJECT",
		Body:       agentRuntimeBodyMarker,
	})
	if err != nil {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) error = %v, want nil", err)
	}
	if len(receipt.WakeRequests) == 0 {
		t.Fatal("WakeCoordinator.Receive(synthetic event) returned no subscribed wake")
	}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{wakes: wakes, ownerActionAuthorizer: authorizer, passportStore: newAgentRuntimeTestStore()}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)

	queuedWake := receipt.WakeRequests[0]
	requestBody, err := json.Marshal(agents.QueueRequest{
		WakeID:            queuedWake.ID,
		ContextScope:      []string{agents.ScopeWakeReference, agents.ScopeEventMetadata},
		ToolScope:         []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead},
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("json.Marshal(runtime queue request) error = %v, want nil", err)
	}
	response := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(requestBody))
	if response.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/agent-runtime/sessions = %d %s, want 201", response.Code, response.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("json.Unmarshal(queued runtime session) error = %v, body %s", err, response.Body.String())
	}
	if session.State != agents.StateQueued || session.WakeID != queuedWake.ID || session.EventID != queuedWake.EventID {
		t.Fatalf("queued session = state %q wake %q event %q, want queued exact wake reference", session.State, session.WakeID, session.EventID)
	}
	if strings.Contains(response.Body.String(), agentRuntimeBodyMarker) || strings.Contains(response.Body.String(), "SYNTHETIC-SUBJECT") {
		t.Fatalf("queued API response exposed event body or subject: %s", response.Body.String())
	}

	base := "/api/v1/agent-runtime/sessions/" + session.ID
	grantBody := `{"grant_id":"` + session.Grant.ID + `"}`
	for _, step := range []struct {
		path string
		want string
	}{
		{path: "/start", want: agents.StateRunning},
		{path: "/advance", want: agents.StateRunning},
		{path: "/advance", want: agents.StateCompleted},
	} {
		response = serveAgentRuntimeRequest(mux, http.MethodPost, base+step.path, grantBody)
		if response.Code != http.StatusOK {
			t.Fatalf("POST %s%s = %d %s, want 200", base, step.path, response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
			t.Fatalf("json.Unmarshal(runtime transition %s) error = %v, body %s", step.path, err, response.Body.String())
		}
		if session.State != step.want {
			t.Fatalf("POST %s%s session state = %q, want %q", base, step.path, session.State, step.want)
		}
		if strings.Contains(response.Body.String(), agentRuntimeBodyMarker) || strings.Contains(response.Body.String(), "SYNTHETIC-SUBJECT") {
			t.Fatalf("POST %s%s exposed event body or subject: %s", base, step.path, response.Body.String())
		}
	}
	if session.Result == nil || session.Result.Status != "review_only" {
		t.Fatalf("completed runtime session result = %#v, want review_only", session.Result)
	}

	response = serveAgentRuntimeRequest(mux, http.MethodGet, "/api/v1/agent-runtime", "")
	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/agent-runtime = %d %s, want 200", response.Code, response.Body.String())
	}
	var overview agents.Overview
	if err := json.Unmarshal(response.Body.Bytes(), &overview); err != nil {
		t.Fatalf("json.Unmarshal(runtime overview) error = %v, body %s", err, response.Body.String())
	}
	if overview.Retention != agents.PersistentSessionRetention || overview.Recovery != agents.PersistentSessionRecovery || overview.Qualification != agents.PersistentSessionQualification || len(overview.Sessions) != 1 || overview.Sessions[0].State != agents.StateCompleted {
		t.Fatalf("runtime overview = retention %q recovery %q qualification %q sessions %#v, want explicit unqualified store candidate and one completed session", overview.Retention, overview.Recovery, overview.Qualification, overview.Sessions)
	}
	if strings.Contains(response.Body.String(), agentRuntimeBodyMarker) {
		t.Fatalf("GET /api/v1/agent-runtime exposed untrusted event body: %s", response.Body.String())
	}
	if authorizer.calls != 5 {
		t.Errorf("AuthorizeSensitiveAction calls = %d, want one current owner-boundary check for each of five requests", authorizer.calls)
	}
}

func TestAgentRuntimeAPICancelRevokesSessionAndRejectsFurtherAdvance(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-runtime-cancel-1",
		Subject: "synthetic subject", Body: agentRuntimeBodyMarker,
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(synthetic cancellation event) = %d wakes, error %v; want at least one wake and nil", len(receipt.WakeRequests), err)
	}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{wakes: wakes, ownerActionAuthorizer: authorizer, passportStore: newAgentRuntimeTestStore()}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)
	wake := receipt.WakeRequests[0]
	requestBody, err := json.Marshal(agents.QueueRequest{
		WakeID: wake.ID, ContextScope: []string{agents.ScopeWakeReference},
		ToolScope: []string{agents.ToolWakeStatusRead}, ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("json.Marshal(runtime cancel queue request) error = %v, want nil", err)
	}
	response := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(requestBody))
	if response.Code != http.StatusCreated {
		t.Fatalf("POST runtime sessions = %d %s, want 201", response.Code, response.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode queued runtime session: %v", err)
	}
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	grantBody := `{"grant_id":"` + session.Grant.ID + `"}`
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", grantBody)
	if response.Code != http.StatusOK {
		t.Fatalf("POST runtime start = %d %s, want 200", response.Code, response.Body.String())
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/cancel", "")
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil ||
		session.State != agents.StateCancelled || session.Grant.State != agents.GrantRevoked || session.Result != nil {
		t.Fatalf("POST runtime cancel = %d %+v %s; want cancelled/revoked with no result", response.Code, session, response.Body.String())
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", grantBody)
	if response.Code != http.StatusConflict {
		t.Fatalf("POST runtime advance after cancel = %d %s; want conflict", response.Code, response.Body.String())
	}
	if authorizer.calls != 4 {
		t.Errorf("AuthorizeSensitiveAction calls = %d, want each of queue/start/cancel/advance rechecked", authorizer.calls)
	}
}

func TestAgentRuntimeAPIPausesAndResumesWithinExactSyntheticScope(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-runtime-pause-resume-1",
		Subject: "SYNTHETIC-SUBJECT", Body: agentRuntimeBodyMarker,
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) = %d wakes, error %v; want a queued wake", len(receipt.WakeRequests), err)
	}
	handler := &Handler{
		wakes: wakes, passportStore: newAgentRuntimeTestStore(),
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)
	wake := receipt.WakeRequests[0]
	requestBody, err := json.Marshal(agents.QueueRequest{
		WakeID: wake.ID, ContextScope: []string{agents.ScopeWakeReference, agents.ScopeEventMetadata},
		ToolScope: []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead}, ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("json.Marshal(runtime queue request) error = %v", err)
	}
	response := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(requestBody))
	if response.Code != http.StatusCreated {
		t.Fatalf("POST runtime sessions = %d %s, want 201", response.Code, response.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode queued session: %v", err)
	}
	if session.State != agents.StateQueued || strings.Contains(response.Body.String(), agentRuntimeBodyMarker) || strings.Contains(response.Body.String(), "SYNTHETIC-SUBJECT") {
		t.Fatalf("queued session response = %s; want queued reference-only record", response.Body.String())
	}
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	grantBody := `{"grant_id":"` + session.Grant.ID + `"}`
	for _, step := range []struct {
		path  string
		state string
		index int
	}{
		{path: "/start", state: agents.StateRunning, index: 0},
		{path: "/advance", state: agents.StateRunning, index: 1},
		{path: "/pause", state: agents.StatePaused, index: 1},
	} {
		response = serveAgentRuntimeRequest(mux, http.MethodPost, base+step.path, grantBody)
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil {
			t.Fatalf("POST %s%s = %d %s, want successful %s transition", base, step.path, response.Code, response.Body.String(), step.state)
		}
		if session.State != step.state || session.Step != step.index ||
			!equalRuntimeScope(session.ContextScope, []string{agents.ScopeWakeReference, agents.ScopeEventMetadata}) ||
			!equalRuntimeScope(session.ToolScope, []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead}) {
			t.Fatalf("POST %s%s session = state %q step %d scopes %v/%v; want %s step %d and original exact scopes", base, step.path, session.State, session.Step, session.ContextScope, session.ToolScope, step.state, step.index)
		}
		if strings.Contains(response.Body.String(), agentRuntimeBodyMarker) || strings.Contains(response.Body.String(), "SYNTHETIC-SUBJECT") {
			t.Fatalf("POST %s%s exposed event body or subject: %s", base, step.path, response.Body.String())
		}
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", grantBody)
	if response.Code != http.StatusConflict {
		t.Fatalf("POST advance while paused = %d %s, want 409", response.Code, response.Body.String())
	}
	response = serveAgentRuntimeRequest(mux, http.MethodGet, base, "")
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil || session.State != agents.StatePaused || session.Step != 1 || session.Result != nil {
		t.Fatalf("GET after rejected paused advance = %d %+v %s, want unchanged paused checkpoint", response.Code, session, response.Body.String())
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/resume", grantBody)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil || session.State != agents.StateRunning || session.Step != 1 {
		t.Fatalf("POST resume = %d %+v %s, want running at checkpoint 1", response.Code, session, response.Body.String())
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/advance", grantBody)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil || session.State != agents.StateCompleted || session.Step != 2 || session.Result == nil || session.Result.Status != "review_only" {
		t.Fatalf("POST final advance = %d %+v %s, want completed synthetic review-only result", response.Code, session, response.Body.String())
	}
	if strings.Contains(response.Body.String(), agentRuntimeBodyMarker) || strings.Contains(response.Body.String(), "SYNTHETIC-SUBJECT") {
		t.Fatalf("completed session response exposed event body or subject: %s", response.Body.String())
	}
}

func equalRuntimeScope(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	gotSorted := append([]string(nil), got...)
	wantSorted := append([]string(nil), want...)
	sort.Strings(gotSorted)
	sort.Strings(wantSorted)
	for index := range wantSorted {
		if gotSorted[index] != wantSorted[index] {
			return false
		}
	}
	return true
}

func TestAgentRuntimeAPIReauthorizesExactStoredScopeAfterServerReopen(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-runtime-reopen-api", Subject: "Synthetic subject", Body: "Synthetic body"})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("Receive(synthetic event) = %d wakes, error %v", len(receipt.WakeRequests), err)
	}
	store := newAgentRuntimeTestStore()
	first := &Handler{wakes: wakes, passportStore: store, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
	firstMux := http.NewServeMux()
	first.registerAgentRuntimeRoutes(firstMux)
	wake := receipt.WakeRequests[0]
	requestBody := `{"wake_id":"` + wake.ID + `","context_scope":["wake.reference","event.metadata"],"tool_scope":["wake.status.read","event.metadata.read"],"confirm_exact_scope":true}`
	response := serveAgentRuntimeRequest(firstMux, http.MethodPost, "/api/v1/agent-runtime/sessions", requestBody)
	if response.Code != http.StatusCreated {
		t.Fatalf("queue = %d %s, want 201", response.Code, response.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode queued session: %v", err)
	}
	oldGrantID := session.Grant.ID
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	grantBody := `{"grant_id":"` + oldGrantID + `"}`
	for _, path := range []string{"/start", "/advance"} {
		response = serveAgentRuntimeRequest(firstMux, http.MethodPost, base+path, grantBody)
		if response.Code != http.StatusOK {
			t.Fatalf("POST %s = %d %s", path, response.Code, response.Body.String())
		}
	}

	second := &Handler{wakes: wakes, passportStore: store, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
	secondMux := http.NewServeMux()
	second.registerAgentRuntimeRoutes(secondMux)
	response = serveAgentRuntimeRequest(secondMux, http.MethodGet, base, "")
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil || session.State != agents.StatePaused || session.Grant.ID != "" || session.Grant.State != agents.GrantRevoked {
		t.Fatalf("GET recovered session = %d %+v %s; want paused with revoked capability", response.Code, session, response.Body.String())
	}
	response = serveAgentRuntimeRequest(secondMux, http.MethodPost, base+"/reauthorize", `{"confirm_exact_scope":false}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("reauthorize without explicit scope confirmation = %d %s, want 400", response.Code, response.Body.String())
	}
	response = serveAgentRuntimeRequest(secondMux, http.MethodPost, base+"/reauthorize", `{"confirm_exact_scope":true}`)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil || session.Grant.ID == "" || session.Grant.ID == oldGrantID {
		t.Fatalf("reauthorize exact stored scope = %d %+v %s; want new grant", response.Code, session, response.Body.String())
	}
	grantBody = `{"grant_id":"` + session.Grant.ID + `"}`
	response = serveAgentRuntimeRequest(secondMux, http.MethodPost, base+"/resume", grantBody)
	if response.Code != http.StatusOK {
		t.Fatalf("resume with new exact grant = %d %s", response.Code, response.Body.String())
	}
	response = serveAgentRuntimeRequest(secondMux, http.MethodPost, base+"/advance", grantBody)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil || session.State != agents.StateCompleted {
		t.Fatalf("advance after reauthorization = %d %+v %s; want completed synthetic result", response.Code, session, response.Body.String())
	}
}

func TestAgentRuntimeAPIRequiresConfiguredPersistentStore(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	handler := &Handler{wakes: wakes, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)
	response := serveAgentRuntimeRequest(mux, http.MethodGet, "/api/v1/agent-runtime", "")
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "privatepersonal store") {
		t.Fatalf("GET without configured store = %d %s; want fail-closed 503", response.Code, response.Body.String())
	}
}

func TestAgentRuntimeAPILocalModelProposalRequiresFreshExactConsentAndIsResponseOnly(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	model := learning.Model{Name: "qwen3:4b", Digest: strings.Repeat("a", 64), SizeBytes: 4096}
	provider := &agentRuntimeLocalModelFake{model: model, proposal: "<untrusted synthetic suggestion>"}
	grants := authority.NewLocalModelGrantStore()
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{
		wakes: wakes, passportStore: newAgentRuntimeTestStore(), grants: grants,
		models: provider, ownerActionAuthorizer: authorizer,
	}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)

	session := queueAgentRuntimeLocalProposalSession(t, mux, wakes, true)
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	response := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", `{"grant_id":"`+session.Grant.ID+`"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("POST %s/start = %d %s, want 200", base, response.Code, response.Body.String())
	}

	reviewRequest := agentRuntimeLocalModelReviewRequest{SessionGrantID: session.Grant.ID, ModelName: model.Name, ModelDigest: model.Digest}
	reviewBody, err := json.Marshal(reviewRequest)
	if err != nil {
		t.Fatalf("json.Marshal(local model review request) error = %v, want nil", err)
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-preview", string(reviewBody))
	if response.Code != http.StatusOK {
		t.Fatalf("POST %s/local-model-preview = %d %s, want 200", base, response.Code, response.Body.String())
	}
	var review agentRuntimeLocalModelReview
	if err := json.Unmarshal(response.Body.Bytes(), &review); err != nil {
		t.Fatalf("json.Unmarshal(local model review) error = %v, body %s", err, response.Body.String())
	}
	if review.Preview.PacketSHA256 == "" || review.Preview.PacketBytes != len(review.Preview.PacketJSON) ||
		review.Preview.Purpose != authority.AgentRuntimeProposalPurpose || review.Preview.Destination != learning.OllamaBaseURL ||
		review.Model.Name != model.Name || review.Model.Digest != model.Digest {
		t.Fatalf("local model review = %+v; want exact packet digest, fixed purpose/destination, and selected installed model", review)
	}
	if strings.Contains(review.Preview.PacketJSON, agentRuntimeBodyMarker) || strings.Contains(review.Preview.PacketJSON, "SYNTHETIC-SUBJECT") || strings.Contains(review.Preview.PacketJSON, "external_id") {
		t.Fatalf("metadata-only model packet exposed event content or external ID: %s", review.Preview.PacketJSON)
	}
	_, modelCalls, _, _ := provider.snapshot()
	if modelCalls != 0 {
		t.Fatalf("AgentStepModelProvider.ProposeAgentStep calls after preview = %d, want 0", modelCalls)
	}

	grantRequest := agentRuntimeLocalModelGrantRequest{
		SessionGrantID: session.Grant.ID, ModelName: model.Name, ModelDigest: model.Digest,
		PacketSHA256: review.Preview.PacketSHA256, Destination: review.Preview.Destination,
		Purpose: review.Preview.Purpose, ConfirmExactPacket: true,
	}
	grantBody, err := json.Marshal(grantRequest)
	if err != nil {
		t.Fatalf("json.Marshal(exact packet grant request) error = %v, want nil", err)
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-grants", string(grantBody))
	if response.Code != http.StatusCreated {
		t.Fatalf("POST %s/local-model-grants = %d %s, want 201", base, response.Code, response.Body.String())
	}
	var grantReceipt agentRuntimeLocalModelGrantReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &grantReceipt); err != nil {
		t.Fatalf("json.Unmarshal(local model grant receipt) error = %v, body %s", err, response.Body.String())
	}
	if grantReceipt.Grant.Status != "granted" || grantReceipt.Grant.Purpose != review.Preview.Purpose ||
		grantReceipt.Grant.Destination != review.Preview.Destination || grantReceipt.Grant.SourceSHA256 != review.Preview.PacketSHA256 ||
		grantReceipt.Grant.ModelName != model.Name || grantReceipt.Grant.ModelDigest != model.Digest {
		t.Fatalf("local model grant = %+v; want one process-session grant bound to exact packet, model, purpose, and destination", grantReceipt.Grant)
	}

	proposalRequest := agentRuntimeLocalModelProposalRequest{
		SessionGrantID: session.Grant.ID, InferenceGrantID: grantReceipt.Grant.ID,
		ModelName: model.Name, ModelDigest: model.Digest, PacketSHA256: review.Preview.PacketSHA256,
		Destination: review.Preview.Destination, Purpose: review.Preview.Purpose,
	}
	proposalBody, err := json.Marshal(proposalRequest)
	if err != nil {
		t.Fatalf("json.Marshal(local proposal request) error = %v, want nil", err)
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-proposals", string(proposalBody))
	_, modelCalls, _, _ = provider.snapshot()
	if response.Code != http.StatusBadRequest || modelCalls != 0 {
		t.Fatalf("POST proposal without fresh exact-action confirmation = %d %s and %d model calls; want 400 and 0", response.Code, response.Body.String(), modelCalls)
	}

	proposalRequest.ConfirmExactAction = true
	proposalBody, err = json.Marshal(proposalRequest)
	if err != nil {
		t.Fatalf("json.Marshal(confirmed local proposal request) error = %v, want nil", err)
	}
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-proposals", string(proposalBody))
	if response.Code != http.StatusOK {
		t.Fatalf("POST confirmed local proposal = %d %s, want 200", response.Code, response.Body.String())
	}
	var proposal agents.LocalAgentStepProposal
	if err := json.Unmarshal(response.Body.Bytes(), &proposal); err != nil {
		t.Fatalf("json.Unmarshal(local proposal) error = %v, body %s", err, response.Body.String())
	}
	if proposal.Status != "untrusted_proposal" || proposal.Text != provider.proposal || proposal.PacketSHA256 != review.Preview.PacketSHA256 ||
		proposal.ModelName != model.Name || proposal.ModelDigest != model.Digest || proposal.Destination != learning.OllamaBaseURL {
		t.Fatalf("local proposal = %+v; want untrusted response bound to the reviewed packet/model/destination", proposal)
	}
	_, modelCalls, gotPacket, gotDigest := provider.snapshot()
	if modelCalls != 1 || string(gotPacket) != review.Preview.PacketJSON || gotDigest != review.Preview.PacketSHA256 {
		t.Fatalf("AgentStepModelProvider proposal call = %d with packet %q digest %q; want one exact reviewed packet", modelCalls, gotPacket, gotDigest)
	}
	if strings.Contains(response.Body.String(), agentRuntimeBodyMarker) || strings.Contains(response.Body.String(), "SYNTHETIC-SUBJECT") {
		t.Fatalf("local proposal response = %s; want untrusted text only and no event subject/body", response.Body.String())
	}
	if current, err := func() (agents.Session, error) {
		var current agents.Session
		currentResponse := serveAgentRuntimeRequest(mux, http.MethodGet, base, "")
		if currentResponse.Code != http.StatusOK {
			return current, errors.New(currentResponse.Body.String())
		}
		return current, json.Unmarshal(currentResponse.Body.Bytes(), &current)
	}(); err != nil || current.Result != nil || current.Step != 0 || current.State != agents.StateRunning {
		t.Fatalf("GET session after response-only model proposal = (%+v, %v); want unchanged running checkpoint with no persisted proposal", current, err)
	}

	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-proposals", string(proposalBody))
	_, modelCalls, _, _ = provider.snapshot()
	if response.Code != http.StatusConflict || modelCalls != 1 {
		t.Fatalf("replay one-use local model grant = %d %s and %d model calls; want 409 and no second inference", response.Code, response.Body.String(), modelCalls)
	}
}

func TestAgentRuntimeAPIDiscardLocalModelOutputAfterGrantRevocation(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	model := learning.Model{Name: "qwen3:4b", Digest: strings.Repeat("b", 64), SizeBytes: 2048}
	started := make(chan struct{})
	release := make(chan struct{})
	provider := &agentRuntimeLocalModelFake{model: model, proposal: "late synthetic output"}
	provider.proposeFn = func(context.Context, learning.Model, []byte, string) (string, error) {
		close(started)
		<-release // Deliberately ignore cancellation to verify the runtime drops late results.
		return "late synthetic output", nil
	}
	grants := authority.NewLocalModelGrantStore()
	handler := &Handler{
		wakes: wakes, passportStore: newAgentRuntimeTestStore(), grants: grants, models: provider,
		ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)
	session := queueAgentRuntimeLocalProposalSession(t, mux, wakes, true)
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	if response := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", `{"grant_id":"`+session.Grant.ID+`"}`); response.Code != http.StatusOK {
		t.Fatalf("POST start = %d %s, want 200", response.Code, response.Body.String())
	}
	reviewBody, _ := json.Marshal(agentRuntimeLocalModelReviewRequest{SessionGrantID: session.Grant.ID, ModelName: model.Name, ModelDigest: model.Digest})
	reviewResponse := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-preview", string(reviewBody))
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("POST preview = %d %s, want 200", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review agentRuntimeLocalModelReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode exact model preview: %v", err)
	}
	grantRequest := agentRuntimeLocalModelGrantRequest{SessionGrantID: session.Grant.ID, ModelName: model.Name, ModelDigest: model.Digest, PacketSHA256: review.Preview.PacketSHA256, Destination: learning.OllamaBaseURL, Purpose: authority.AgentRuntimeProposalPurpose, ConfirmExactPacket: true}
	grantBody, _ := json.Marshal(grantRequest)
	grantResponse := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-grants", string(grantBody))
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("POST exact model grant = %d %s, want 201", grantResponse.Code, grantResponse.Body.String())
	}
	var grantReceipt agentRuntimeLocalModelGrantReceipt
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &grantReceipt); err != nil {
		t.Fatalf("decode exact model grant: %v", err)
	}
	proposalRequest := agentRuntimeLocalModelProposalRequest{SessionGrantID: session.Grant.ID, InferenceGrantID: grantReceipt.Grant.ID, ModelName: model.Name, ModelDigest: model.Digest, PacketSHA256: review.Preview.PacketSHA256, Destination: learning.OllamaBaseURL, Purpose: authority.AgentRuntimeProposalPurpose, ConfirmExactAction: true}
	proposalBody, _ := json.Marshal(proposalRequest)
	proposalResponse := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		proposalResponse <- serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-proposals", string(proposalBody))
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("AgentStepModelProvider.ProposeAgentStep did not start within the bounded test interval")
	}
	revokeBody, _ := json.Marshal(agentRuntimeLocalModelGrantRevokeRequest{SessionGrantID: session.Grant.ID})
	revoke := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-grants/"+grantReceipt.Grant.ID+"/revoke", string(revokeBody))
	if revoke.Code != http.StatusOK || !strings.Contains(revoke.Body.String(), `"status":"revoked"`) {
		close(release)
		t.Fatalf("POST exact model grant revoke during inference = %d %s; want 200 revoked", revoke.Code, revoke.Body.String())
	}
	close(release)
	select {
	case late := <-proposalResponse:
		if late.Code != http.StatusConflict || strings.Contains(late.Body.String(), "late synthetic output") {
			t.Errorf("proposal response after revocation = %d %s; want conflict with no late model output", late.Code, late.Body.String())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("POST local proposal did not finish after grant revocation and model response")
	}
	_, modelCalls, _, _ := provider.snapshot()
	if modelCalls != 1 {
		t.Errorf("AgentStepModelProvider.ProposeAgentStep calls after revoke = %d, want one cancelled inference", modelCalls)
	}
}

func TestAgentRuntimeAPIDoesNotScanModelsWithoutExplicitMetadataAndProposalScopes(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	model := learning.Model{Name: "qwen3:4b", Digest: strings.Repeat("c", 64), SizeBytes: 1024}
	provider := &agentRuntimeLocalModelFake{model: model}
	handler := &Handler{
		wakes: wakes, passportStore: newAgentRuntimeTestStore(), grants: authority.NewLocalModelGrantStore(),
		models: provider, ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()},
	}
	mux := http.NewServeMux()
	handler.registerAgentRuntimeRoutes(mux)
	session := queueAgentRuntimeLocalProposalSession(t, mux, wakes, false)
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	response := serveAgentRuntimeRequest(mux, http.MethodPost, base+"/start", `{"grant_id":"`+session.Grant.ID+`"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("POST start = %d %s, want 200", response.Code, response.Body.String())
	}
	requestBody := `{"session_grant_id":"` + session.Grant.ID + `","model_name":"` + model.Name + `","model_digest":"` + model.Digest + `"}`
	response = serveAgentRuntimeRequest(mux, http.MethodPost, base+"/local-model-preview", requestBody)
	scans, modelCalls, _, _ := provider.snapshot()
	if response.Code != http.StatusForbidden || scans != 0 || modelCalls != 0 {
		t.Fatalf("POST preview without exact metadata/tool scopes = %d %s, scans %d, calls %d; want 403 before scan or inference", response.Code, response.Body.String(), scans, modelCalls)
	}
}

func queueAgentRuntimeLocalProposalSession(t *testing.T, mux http.Handler, wakes *agentcontext.WakeCoordinator, includeLocalProposal bool) agents.Session {
	t.Helper()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-local-proposal-" + strings.Repeat("x", 8),
		Subject: "SYNTHETIC-SUBJECT", Body: agentRuntimeBodyMarker,
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(metadata-only model event) = %d wakes, error %v; want one or more and nil", len(receipt.WakeRequests), err)
	}
	tools := []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead}
	if includeLocalProposal {
		tools = append(tools, agents.ToolLocalProposal)
	}
	requestBody, err := json.Marshal(agents.QueueRequest{
		WakeID:       receipt.WakeRequests[0].ID,
		ContextScope: []string{agents.ScopeWakeReference, agents.ScopeEventMetadata},
		ToolScope:    tools, ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("json.Marshal(exact local model runtime scope) error = %v, want nil", err)
	}
	response := serveAgentRuntimeRequest(mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(requestBody))
	if response.Code != http.StatusCreated {
		t.Fatalf("POST local model runtime session = %d %s, want 201", response.Code, response.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("json.Unmarshal(local model runtime session) error = %v, body %s", err, response.Body.String())
	}
	return session
}

type agentRuntimeLocalModelFake struct {
	mu            sync.Mutex
	model         learning.Model
	proposal      string
	scans         int
	proposalCalls int
	packet        []byte
	packetDigest  string
	proposeFn     func(context.Context, learning.Model, []byte, string) (string, error)
}

func (provider *agentRuntimeLocalModelFake) Scan(ctx context.Context) (learning.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return learning.Catalog{}, err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.scans++
	return learning.Catalog{Runtime: "ollama-local", Available: true, ScannedAt: time.Now().UTC(), Models: []learning.Model{provider.model}}, nil
}

func (provider *agentRuntimeLocalModelFake) Destination() string { return learning.OllamaBaseURL }

func (provider *agentRuntimeLocalModelFake) Propose(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
	return learning.ProposalBatch{}, nil
}

func (provider *agentRuntimeLocalModelFake) ProposeAgentStep(ctx context.Context, model learning.Model, packet []byte, digest string) (string, error) {
	provider.mu.Lock()
	provider.proposalCalls++
	provider.packet = append([]byte(nil), packet...)
	provider.packetDigest = digest
	proposal, proposeFn := provider.proposal, provider.proposeFn
	provider.mu.Unlock()
	if proposeFn != nil {
		return proposeFn(ctx, model, append([]byte(nil), packet...), digest)
	}
	return proposal, nil
}

func (provider *agentRuntimeLocalModelFake) snapshot() (int, int, []byte, string) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return provider.scans, provider.proposalCalls, append([]byte(nil), provider.packet...), provider.packetDigest
}

func serveAgentRuntimeRequest(mux http.Handler, method, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, strings.NewReader(body))
	if method != http.MethodGet {
		request.Header.Set("Content-Type", "application/json")
	}
	mux.ServeHTTP(recorder, request)
	return recorder
}
