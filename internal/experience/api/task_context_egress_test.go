package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

var taskContextGrantRequestSequence uint64

func syntheticTaskContextGrantRequestID() string {
	return fmt.Sprintf("%064x", atomic.AddUint64(&taskContextGrantRequestSequence, 1))
}

func TestTaskContextEgressPreviewDisclosesExactPacketAndDoesNotCreateConsent(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	sourceText := "[SYNTHETIC] Task note: review the stated project timeline."
	source, err := server.api.evidence.Import([]byte(sourceText), "task-note.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}

	request := taskContextEgressRequest{
		TaskID: "synthetic-task-001", SourceIDs: []string{source.ID},
		ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if response.Code != http.StatusOK {
		t.Fatalf("task context preview = %d %s, want 200", response.Code, response.Body.String())
	}
	var preview taskContextEgressPreview
	if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.TaskID != request.TaskID || preview.SessionGrantID != request.SessionGrantID || preview.TaskState != agents.StateRunning || !preview.TaskSessionVerified ||
		preview.RuntimeSessionRevision != session.PersistenceRevision || preview.RuntimeScopeSHA256 != taskContextRuntimeScopeSHA256(session) ||
		preview.Packet.Purpose != "local-agent-task" ||
		preview.Packet.IncludedSourceIDs == nil || len(preview.Packet.IncludedSourceIDs) != 1 || preview.Packet.IncludedSourceIDs[0] != source.ID ||
		preview.Packet.PayloadBytes != len(preview.Packet.PayloadJSON) || !validTaskContextDigest(preview.Packet.PayloadSHA256) ||
		!strings.Contains(preview.Packet.PayloadJSON, sourceText) || !strings.Contains(preview.Packet.PayloadJSON, "untrusted source data") {
		t.Fatalf("task context packet lost task/source binding or trust labels: %+v", preview)
	}
	if preview.ModelName != request.ModelName || preview.ModelDigest != request.ModelDigest ||
		preview.DestinationURL != learning.OllamaBaseURL || preview.Purpose != "local-agent-task" ||
		preview.ModelQualificationStatus != "not_qualified" || !preview.ReviewOnly || preview.Executable ||
		preview.ContextSent || preview.InferenceStarted || preview.Disclosure.ProviderWritesEnabled ||
		!preview.Disclosure.ExactPacketVisible || !preview.Disclosure.NetworkRequestMade || preview.Disclosure.TaskSessionBinding == "" {
		t.Fatalf("task context preview boundary/disclosure = %+v, want exact local metadata destination, no context send, and no execution", preview)
	}
	if models.scanCalls != 1 || models.proposeCalls != 0 || len(grants.Overview()) != 0 {
		t.Fatalf("preview side effects = scans %d, inference %d, grants %d; want metadata-only scan and no consent/inference", models.scanCalls, models.proposeCalls, len(grants.Overview()))
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("preview Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
}

func TestTaskContextEgressPreviewAndGrantRejectAssertionChangedDuringModelMetadataScan(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		prepare bool
	}{
		{name: "preview"},
		{name: "grant", prepare: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			server, mux, models, grants := newTaskContextEgressTestServer(t)
			defer server.Close()
			_, assertion := createContextPacketTestAssertion(t, server.api.evidence,
				"[SYNTHETIC] Original statement: the review limit is USD 400.",
				"the review limit is USD 400.", "review limit", "USD 400", "2026-01-01", "2027-01-01", "")
			request := taskContextEgressRequest{
				TaskID: "synthetic-task-context-freshness", EffectiveDate: "2026-11-04",
				Assertions: []contextPacketAssertionSelection{{AssertionID: assertion.ID, AssertionVersion: assertion.Version}},
				ModelName:  "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
			}
			session := server.seedSession(t, request.TaskID, agents.StateRunning)
			request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID

			var preview taskContextEgressPreview
			if testCase.prepare {
				previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
				if previewResponse.Code != http.StatusOK {
					t.Fatalf("initial exact context preview = %d %s", previewResponse.Code, previewResponse.Body.String())
				}
				if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
					t.Fatal(err)
				}
			}

			models.onScan = func() {
				models.onScan = nil
				createContextPacketTestAssertion(t, server.api.evidence,
					"[SYNTHETIC] Corrected statement: the review limit is USD 500.",
					"the review limit is USD 500.", "review limit", "USD 500", "2026-01-01", "2027-01-01", assertion.ID)
			}

			var response *httptest.ResponseRecorder
			if testCase.prepare {
				grantRequest := taskContextEgressGrantRequest{
					taskContextEgressRequest: request,
					GrantRequestID:           syntheticTaskContextGrantRequestID(),
					PacketSHA256:             preview.Packet.PayloadSHA256,
					DestinationURL:           preview.DestinationURL,
					RuntimeSessionRevision:   preview.RuntimeSessionRevision,
					RuntimeScopeSHA256:       preview.RuntimeScopeSHA256,
					ConfirmExactPreview:      true,
				}
				response = taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
			} else {
				response = taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
			}
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "changed during model metadata verification") ||
				strings.Contains(response.Body.String(), "USD 400") || strings.Contains(response.Body.String(), "USD 500") ||
				len(grants.Overview()) != 0 || models.proposeCalls != 0 {
				t.Fatalf("%s after assertion correction during model scan = %d %s grants=%d inference=%d; want conflict without either assertion quote or any consent/inference", testCase.name, response.Code, response.Body.String(), len(grants.Overview()), models.proposeCalls)
			}
		})
	}
}

func TestTaskContextEgressGrantBindsExactPreviewAndCanBeRevoked(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Use the exact selected task note."), "task-note.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-002", SourceIDs: []string{source.ID},
		ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("task context preview = %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview taskContextEgressPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}

	grantRequest := taskContextEgressGrantRequest{
		taskContextEgressRequest: request,
		GrantRequestID:           syntheticTaskContextGrantRequestID(),
		PacketSHA256:             preview.Packet.PayloadSHA256, DestinationURL: preview.DestinationURL,
		RuntimeSessionRevision: preview.RuntimeSessionRevision, RuntimeScopeSHA256: preview.RuntimeScopeSHA256,
		ConfirmExactPreview: true,
	}
	grantResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("task context grant = %d %s, want 201", grantResponse.Code, grantResponse.Body.String())
	}
	var consent taskContextEgressGrantResponse
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &consent); err != nil {
		t.Fatal(err)
	}
	if consent.GrantRequestID != grantRequest.GrantRequestID || consent.TaskID != request.TaskID || consent.SessionGrantID != request.SessionGrantID ||
		consent.RuntimeSessionRevision != preview.RuntimeSessionRevision || consent.RuntimeScopeSHA256 != preview.RuntimeScopeSHA256 ||
		consent.Grant.SourceID != taskContextGrantSourceID(request.TaskID) ||
		consent.Grant.SourceSHA256 != preview.Packet.PayloadSHA256 || consent.PacketSHA256 != preview.Packet.PayloadSHA256 ||
		consent.Grant.ModelName != request.ModelName || consent.Grant.ModelDigest != request.ModelDigest ||
		consent.Grant.Purpose != taskContextEgressPurpose || consent.Grant.Destination != learning.OllamaBaseURL ||
		consent.Purpose != taskContextEgressPurpose || !consent.ConsentRecorded || consent.ContextSent ||
		consent.InferenceStarted || consent.Executable || consent.ModelQualificationStatus != "not_qualified" ||
		!strings.Contains(consent.Notice, "one inference") {
		t.Fatalf("session consent binding/boundary = %+v", consent)
	}
	if models.scanCalls != 2 || models.proposeCalls != 0 {
		t.Fatalf("grant side effects = scans %d, inference %d; want two metadata scans and no inference", models.scanCalls, models.proposeCalls)
	}
	proposalResponse := httptest.NewRecorder()
	proposalBody, _ := json.Marshal(proposalRequest{GrantID: consent.Grant.ID})
	server.ServeHTTP(proposalResponse, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", string(proposalBody)))
	if proposalResponse.Code != http.StatusForbidden || models.proposeCalls != 0 {
		t.Fatalf("task-context consent used as a source-proposal grant = %d %s, inference %d; want 403 and no inference", proposalResponse.Code, proposalResponse.Body.String(), models.proposeCalls)
	}

	revokeResponse := taskContextEgressCall(t, mux, http.MethodDelete, "/api/v1/context/tasks/egress/grants/"+consent.Grant.ID, nil)
	if revokeResponse.Code != http.StatusOK {
		t.Fatalf("task context revoke = %d %s, want 200", revokeResponse.Code, revokeResponse.Body.String())
	}
	revoked, active := grants.Active(consent.Grant.ID)
	if active || revoked.Status != "revoked" || revoked.RevokedAt == nil {
		t.Fatalf("revoked consent state = %+v active=%v, want revoked before any use", revoked, active)
	}
	if revokeResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("revoke Cache-Control = %q, want no-store", revokeResponse.Header().Get("Cache-Control"))
	}
}

func TestTaskContextEgressLostGrantResponseUsesExactReadbackWithoutCreationReplay(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] One consent request may be retried after its response is lost."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-grant-idempotency", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview taskContextEgressPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	requestID := strings.Repeat("e", 64)
	grantRequest := taskContextEgressGrantRequest{
		taskContextEgressRequest: request, GrantRequestID: requestID,
		PacketSHA256: preview.Packet.PayloadSHA256, DestinationURL: preview.DestinationURL,
		RuntimeSessionRevision: preview.RuntimeSessionRevision, RuntimeScopeSHA256: preview.RuntimeScopeSHA256,
		ConfirmExactPreview: true,
	}
	authorizer, ok := server.api.ownerActionAuthorizer.(*fakeSensitiveOwnerActionAuthorizer)
	if !ok {
		t.Fatal("task-context grant route has no test owner authorizer")
	}
	authCallsBefore := authorizer.calls
	first := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
	if first.Code != http.StatusCreated || authorizer.calls != authCallsBefore+1 {
		t.Fatalf("first grant request = %d %s", first.Code, first.Body.String())
	}
	// The first response is deliberately discarded to model a lost client response after commit.
	cancel := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/agent-runtime/sessions/"+request.TaskID+"/cancel", nil)
	if cancel.Code != http.StatusOK {
		t.Fatalf("cancel after lost consent response = %d %s", cancel.Code, cancel.Body.String())
	}
	createReplay := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
	if createReplay.Code != http.StatusConflict || len(grants.Overview()) != 1 {
		t.Fatalf("replayed create = %d %s grants=%d; want 409/no second creation", createReplay.Code, createReplay.Body.String(), len(grants.Overview()))
	}
	authCallsBeforeRetry := authorizer.calls
	readback := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grant-requests/"+requestID+"/readback", grantRequest)
	if readback.Code != http.StatusOK || authorizer.calls != authCallsBeforeRetry+1 || readback.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("exact readback = %d %s, want original grant receipt and no-store", readback.Code, readback.Body.String())
	}
	var recovered taskContextEgressGrantResponse
	if err := json.Unmarshal(readback.Body.Bytes(), &recovered); err != nil {
		t.Fatal(err)
	}
	if !recovered.GrantRequestReplayed || recovered.GrantRequestID != requestID || recovered.RuntimeSessionRevision != preview.RuntimeSessionRevision ||
		recovered.RuntimeScopeSHA256 != preview.RuntimeScopeSHA256 || recovered.Grant.ID == "" || recovered.Grant.Status != "revoked" ||
		recovered.Grant.SourceSHA256 != preview.Packet.PayloadSHA256 || recovered.SessionGrantID != request.SessionGrantID ||
		len(grants.Overview()) != 1 || models.proposeCalls != 0 {
		t.Fatalf("recovered result = %+v grants=%d inference=%d; want original revoked grant, one stored grant, and no inference", recovered, len(grants.Overview()), models.proposeCalls)
	}
	firstGrantID := grants.Overview()[0].ID
	if recovered.Grant.ID != firstGrantID {
		t.Fatalf("retry grant ID = %q, original ID = %q", recovered.Grant.ID, firstGrantID)
	}
	for name, mutate := range map[string]func(*taskContextEgressGrantRequest){
		"runtime revision": func(request *taskContextEgressGrantRequest) { request.RuntimeSessionRevision++ },
		"runtime scope":    func(request *taskContextEgressGrantRequest) { request.RuntimeScopeSHA256 = strings.Repeat("f", 64) },
	} {
		invalid := grantRequest
		mutate(&invalid)
		response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grant-requests/"+requestID+"/readback", invalid)
		if response.Code != http.StatusConflict || len(grants.Overview()) != 1 {
			t.Fatalf("readback with changed %s = %d %s grants=%d; want 409/no replacement", name, response.Code, response.Body.String(), len(grants.Overview()))
		}
	}
	missing := grantRequest
	missing.GrantRequestID = strings.Repeat("f", 64)
	noRecord := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grant-requests/"+missing.GrantRequestID+"/readback", missing)
	if noRecord.Code != http.StatusNotFound || len(grants.Overview()) != 1 {
		t.Fatalf("readback for unknown ID = %d %s grants=%d; want 404/no creation", noRecord.Code, noRecord.Body.String(), len(grants.Overview()))
	}

	otherRequest := taskContextEgressRequest{TaskID: "synthetic-task-other-binding", SourceIDs: []string{source.ID}, ModelName: request.ModelName, ModelDigest: request.ModelDigest}
	otherSession := server.seedSession(t, otherRequest.TaskID, agents.StateRunning)
	otherRequest.TaskID, otherRequest.SessionGrantID = otherSession.ID, otherSession.Grant.ID
	authCallsBeforeOtherPreview := authorizer.calls
	otherPreviewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", otherRequest)
	if otherPreviewResponse.Code != http.StatusOK || authorizer.calls != authCallsBeforeOtherPreview+1 {
		t.Fatalf("other task preview = %d %s", otherPreviewResponse.Code, otherPreviewResponse.Body.String())
	}
	var otherPreview taskContextEgressPreview
	if err := json.Unmarshal(otherPreviewResponse.Body.Bytes(), &otherPreview); err != nil {
		t.Fatal(err)
	}
	changedBinding := taskContextEgressGrantRequest{
		taskContextEgressRequest: otherRequest, GrantRequestID: requestID,
		PacketSHA256: otherPreview.Packet.PayloadSHA256, DestinationURL: otherPreview.DestinationURL,
		RuntimeSessionRevision: otherPreview.RuntimeSessionRevision, RuntimeScopeSHA256: otherPreview.RuntimeScopeSHA256,
		ConfirmExactPreview: true,
	}
	changed := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grant-requests/"+requestID+"/readback", changedBinding)
	if changed.Code != http.StatusConflict || len(grants.Overview()) != 1 || models.proposeCalls != 0 || authorizer.calls != authCallsBeforeOtherPreview+2 {
		t.Fatalf("changed binding replay = %d %s grants=%d inference=%d; want 409/no replacement/no inference", changed.Code, changed.Body.String(), len(grants.Overview()), models.proposeCalls)
	}
}

func TestTaskContextEgressGrantRequiresBoundedRequestID(t *testing.T) {
	server, mux, _, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Grant request IDs are required."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-grant-request-id", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview taskContextEgressPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	grantRequest := taskContextEgressGrantRequest{
		taskContextEgressRequest: request,
		PacketSHA256:             preview.Packet.PayloadSHA256,
		DestinationURL:           preview.DestinationURL,
		ConfirmExactPreview:      true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
	if response.Code != http.StatusBadRequest || len(grants.Overview()) != 0 {
		t.Fatalf("grant without request ID = %d %s, stored grants %d; want 400/no grant", response.Code, response.Body.String(), len(grants.Overview()))
	}
}

func TestTaskContextEgressGrantRejectsStaleRuntimeRevisionOrScope(t *testing.T) {
	for name, mutate := range map[string]func(*taskContextEgressGrantRequest){
		"runtime revision": func(request *taskContextEgressGrantRequest) { request.RuntimeSessionRevision++ },
		"runtime scope":    func(request *taskContextEgressGrantRequest) { request.RuntimeScopeSHA256 = strings.Repeat("f", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			server, mux, models, grants := newTaskContextEgressTestServer(t)
			defer server.Close()
			source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Stale runtime consent must fail closed."), "task.txt", "text/plain", "", "")
			if err != nil {
				t.Fatal(err)
			}
			request := taskContextEgressRequest{TaskID: "synthetic-task-stale-runtime-binding", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
			session := server.seedSession(t, request.TaskID, agents.StateRunning)
			request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
			previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
			if previewResponse.Code != http.StatusOK {
				t.Fatalf("preview = %d %s", previewResponse.Code, previewResponse.Body.String())
			}
			var preview taskContextEgressPreview
			if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			grantRequest := taskContextEgressGrantRequest{
				taskContextEgressRequest: request, GrantRequestID: syntheticTaskContextGrantRequestID(),
				PacketSHA256: preview.Packet.PayloadSHA256, DestinationURL: preview.DestinationURL,
				RuntimeSessionRevision: preview.RuntimeSessionRevision, RuntimeScopeSHA256: preview.RuntimeScopeSHA256,
				ConfirmExactPreview: true,
			}
			mutate(&grantRequest)
			response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
			if response.Code != http.StatusConflict || len(grants.Overview()) != 0 || models.proposeCalls != 0 {
				t.Fatalf("grant with stale %s = %d %s grants=%d inference=%d; want 409/no grant/no inference", name, response.Code, response.Body.String(), len(grants.Overview()), models.proposeCalls)
			}
		})
	}
}

func TestTaskContextEgressRevokesConsentAfterPersistedSessionScopeChanges(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Context bound to the current session scope."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-persisted-scope-drift", SourceIDs: []string{source.ID},
		ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	if preview.RuntimeScopeSHA256 != taskContextRuntimeScopeSHA256(session) {
		t.Fatalf("preview runtime scope digest = %q, want initial session scope %q", preview.RuntimeScopeSHA256, taskContextRuntimeScopeSHA256(session))
	}

	// Simulate a persisted permission change that has not yet been reflected in
	// the process runtime. The prior preview and consent must not authorize use.
	server.repository.mu.Lock()
	persisted := server.repository.sessions[session.ID]
	persisted.ContextScope = []string{agents.ScopeWakeReference}
	persisted.ToolScope = []string{agents.ToolWakeStatusRead}
	persisted.Grant.ContextScope = append([]string(nil), persisted.ContextScope...)
	persisted.Grant.ToolScope = append([]string(nil), persisted.ToolScope...)
	persisted.PersistenceRevision++
	server.repository.sessions[session.ID] = persisted
	server.repository.revision++
	server.repository.mu.Unlock()

	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, RuntimeSessionRevision: preview.RuntimeSessionRevision,
			RuntimeScopeSHA256: preview.RuntimeScopeSHA256, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	stored, active := grants.Active(grant.ID)
	if response.Code != http.StatusConflict || failure.Code != "preview_revalidation_failed" ||
		failure.InferenceStarted || failure.ResultRetained || models.proposeCalls != 0 || active || stored.Status != "revoked" {
		t.Fatalf("inference after persisted scope change = %d %+v calls=%d grant=%+v active=%v; want denial, revoked consent, and no model call", response.Code, failure, models.proposeCalls, stored, active)
	}
}

func TestTaskContextEgressGrantReadbackRequiresOwnerAuthorization(t *testing.T) {
	server, mux, _, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	authorizer, ok := server.api.ownerActionAuthorizer.(*fakeSensitiveOwnerActionAuthorizer)
	if !ok {
		t.Fatal("task-context readback route has no test owner authorizer")
	}
	authorizer.err = errors.New("synthetic owner verification denial")
	response := taskContextEgressCall(t, mux, http.MethodPost,
		"/api/v1/context/tasks/egress/grant-requests/"+strings.Repeat("a", 64)+"/readback", "{}")
	if response.Code != http.StatusConflict || authorizer.calls != 1 || len(grants.Overview()) != 0 {
		t.Fatalf("unauthorized readback = %d %s auth calls=%d grants=%d; want owner denial/no read/no grant", response.Code, response.Body.String(), authorizer.calls, len(grants.Overview()))
	}
}

func TestTaskContextEgressGrantRequestLedgerFailsClosedAtCapacity(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] The request ledger must not evict uncertain outcomes."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-grant-ledger-capacity", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview taskContextEgressPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}

	server.api.taskContextGrantRequestMu.Lock()
	server.api.taskContextGrantRequests = make(map[string]taskContextEgressGrantRequestRecord)
	for index := 0; index < maxTaskContextEgressGrantRequestRecords-1; index++ {
		requestID := strings.Repeat("a", 60) + fmt.Sprintf("%04x", index)
		server.api.taskContextGrantRequests[requestID] = taskContextEgressGrantRequestRecord{
			Binding: taskContextEgressGrantRequestBinding{TaskID: "prior-ambiguous-task"},
			GrantID: fmt.Sprintf("unavailable-original-grant-%d", index),
		}
	}
	server.api.taskContextGrantRequestMu.Unlock()

	grantRequest := taskContextEgressGrantRequest{
		taskContextEgressRequest: request, GrantRequestID: syntheticTaskContextGrantRequestID(),
		PacketSHA256: preview.Packet.PayloadSHA256, DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		RuntimeSessionRevision: preview.RuntimeSessionRevision, RuntimeScopeSHA256: preview.RuntimeScopeSHA256,
	}
	acceptedRequestID := grantRequest.GrantRequestID
	first := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
	if first.Code != http.StatusCreated {
		t.Fatalf("grant at capacity-1 = %d %s, want 201", first.Code, first.Body.String())
	}
	server.api.taskContextGrantRequestMu.Lock()
	stored := len(server.api.taskContextGrantRequests)
	server.api.taskContextGrantRequestMu.Unlock()
	if stored != maxTaskContextEgressGrantRequestRecords || len(grants.Overview()) != 1 {
		t.Fatalf("ledger after accepted boundary request = %d entries, %d grants; want exact capacity and one grant", stored, len(grants.Overview()))
	}
	grantRequest.GrantRequestID = strings.Repeat("a", 60) + "0000"
	oldAmbiguous := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
	if oldAmbiguous.Code != http.StatusConflict || len(grants.Overview()) != 1 {
		t.Fatalf("old ambiguous request replay = %d %s, grants %d; want retained binding conflict and no replacement", oldAmbiguous.Code, oldAmbiguous.Body.String(), len(grants.Overview()))
	}

	// Replaying creation is denied, while exact readback remains recoverable at capacity.
	grantRequest.GrantRequestID = acceptedRequestID
	replay := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
	if replay.Code != http.StatusConflict || len(grants.Overview()) != 1 {
		t.Fatalf("exact create replay at capacity = %d %s, grants %d; want 409/no second grant", replay.Code, replay.Body.String(), len(grants.Overview()))
	}
	readback := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grant-requests/"+acceptedRequestID+"/readback", grantRequest)
	if readback.Code != http.StatusOK || len(grants.Overview()) != 1 {
		t.Fatalf("exact readback at capacity = %d %s, grants %d; want original result and one grant", readback.Code, readback.Body.String(), len(grants.Overview()))
	}

	grantRequest.GrantRequestID = syntheticTaskContextGrantRequestID()
	denied := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
	server.api.taskContextGrantRequestMu.Lock()
	storedAfterDenial := len(server.api.taskContextGrantRequests)
	server.api.taskContextGrantRequestMu.Unlock()
	if denied.Code != http.StatusTooManyRequests || storedAfterDenial != maxTaskContextEgressGrantRequestRecords || len(grants.Overview()) != 1 || models.proposeCalls != 0 {
		t.Fatalf("new request at capacity = %d %s, ledger %d, grants %d, inference %d; want fail closed without eviction/new grant/inference", denied.Code, denied.Body.String(), storedAfterDenial, len(grants.Overview()), models.proposeCalls)
	}
}

func TestTaskContextEgressInferenceUsesExactPacketAndConsumesGrantOnce(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	sourceText := "[SYNTHETIC] Scope is local review only."
	source, err := server.api.evidence.Import([]byte(sourceText), "task-note.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-inference", SourceIDs: []string{source.ID},
		ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	quote := "Scope is local review only."
	start := strings.Index(preview.Packet.PayloadJSON, quote)
	if start < 0 || strings.Index(preview.Packet.PayloadJSON[start+len(quote):], quote) >= 0 {
		t.Fatal("synthetic quote is not a unique span in the exact context packet")
	}
	models.proposal = learning.ProposalBatch{
		ModelName: request.ModelName,
		Candidates: []learning.Proposal{{
			SourceID: taskContextGrantSourceID(request.TaskID), SourceSHA256: preview.Packet.PayloadSHA256,
			ModelName: request.ModelName, ModelDigest: request.ModelDigest,
			Predicate: "task.scope", Value: "local review", Quote: quote,
			StartByte: start, EndByte: start + len(quote), Status: "untrusted_proposal",
		}},
	}
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	server.repository.mu.Lock()
	before := cloneAgentRuntimeTestSession(server.repository.sessions[request.TaskID])
	server.repository.mu.Unlock()
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	if response.Code != http.StatusOK {
		t.Fatalf("one-shot task-context inference = %d %s, want 200", response.Code, response.Body.String())
	}
	var result taskContextEgressInferenceResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.TaskID != request.TaskID || result.TaskState != agents.StateRunning || result.Session.ID != request.TaskID ||
		result.Session.State != agents.StateRunning || result.Session.InFlightStep != 0 || result.Session.PersistenceRevision == 0 ||
		result.GrantID != grant.ID || result.GrantStatus != "consumed" ||
		result.PacketSHA256 != preview.Packet.PayloadSHA256 || result.PacketBytes != len(preview.Packet.PayloadJSON) ||
		result.ModelName != request.ModelName || result.ModelDigest != request.ModelDigest || result.DestinationURL != learning.OllamaBaseURL ||
		result.Purpose != taskContextEgressPurpose || result.ModelQualificationStatus != "not_qualified" || !result.InferenceStarted ||
		!result.ContextSent || !result.ReviewOnly || result.Executable || result.Accepted || result.Persisted || !result.ReceiptPersisted || result.ProviderWritesEnabled ||
		result.Receipt.Step != 1 || result.Receipt.PacketSHA256 != preview.Packet.PayloadSHA256 || result.Receipt.ProposalCount != 1 || result.Receipt.ProposalBytes == 0 {
		t.Fatalf("inference response escaped its ephemeral untrusted boundary: %+v", result)
	}
	if models.proposeCalls != 1 || models.lastSource != preview.Packet.PayloadJSON || len(result.Batch.Candidates) != 1 {
		t.Fatalf("inference input/output = calls %d, exact packet %v, candidates %d", models.proposeCalls, models.lastSource == preview.Packet.PayloadJSON, len(result.Batch.Candidates))
	}
	candidate := result.Batch.Candidates[0]
	if candidate.SourceID != taskContextGrantSourceID(request.TaskID) || candidate.SourceSHA256 != preview.Packet.PayloadSHA256 ||
		candidate.ModelName != request.ModelName || candidate.ModelDigest != request.ModelDigest || candidate.Status != "untrusted_proposal" ||
		candidate.Quote != quote || candidate.StartByte != start || candidate.EndByte != start+len(quote) {
		t.Fatalf("proposal lost exact provenance or review-only status: %+v", candidate)
	}
	consumed, active := grants.Active(grant.ID)
	if active || consumed.Status != "consumed" || consumed.ConsumedAt == nil {
		t.Fatalf("one-use grant after inference = %+v active=%v, want consumed", consumed, active)
	}
	server.repository.mu.Lock()
	after := cloneAgentRuntimeTestSession(server.repository.sessions[request.TaskID])
	server.repository.mu.Unlock()
	persistedJSON, _ := json.Marshal(after)
	if after.State != before.State || after.PersistenceRevision != result.Session.PersistenceRevision || len(after.TaskContextReceipts) != 1 ||
		after.TaskContextReceipts[0] != result.Receipt || strings.Contains(string(persistedJSON), "local review") || strings.Contains(string(persistedJSON), quote) {
		t.Fatalf("runtime did not retain only the redacted receipt: before %+v after %+v persisted=%s", before, after, string(persistedJSON))
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("inference Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}

	replay := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var replayFailure taskContextEgressInferenceFailure
	if err := json.Unmarshal(replay.Body.Bytes(), &replayFailure); err != nil {
		t.Fatal(err)
	}
	if replay.Code != http.StatusConflict || replayFailure.Code != "grant_replayed" || !replayFailure.GrantConsumed ||
		models.proposeCalls != 1 || replayFailure.InferenceStarted || replayFailure.ContextDelivery != "attempted_unknown" || replayFailure.ResultRetained {
		t.Fatalf("one-use replay = %d %+v calls=%d; want 409/no second inference and unknown prior delivery", replay.Code, replayFailure, models.proposeCalls)
	}
}

func TestTaskContextEgressWithholdsLateProposalAndRetainsRedactedReceipt(t *testing.T) {
	t.Parallel()
	server, mux, models, _ := newTaskContextEgressTestServer(t)
	defer server.Close()
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	grants := authority.NewLocalModelGrantStoreWithClock(func() time.Time { return now })
	server.api.grants = grants

	sourceText := "[SYNTHETIC] The reviewed term is fourteen days."
	source, err := server.api.evidence.Import([]byte(sourceText), "task-note.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-late-result", SourceIDs: []string{source.ID},
		ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	quote := "reviewed term is fourteen days"
	start := strings.Index(preview.Packet.PayloadJSON, quote)
	if start < 0 || strings.Index(preview.Packet.PayloadJSON[start+len(quote):], quote) >= 0 {
		t.Fatal("synthetic quote is not a unique span in the exact context packet")
	}
	models.proposal = learning.ProposalBatch{
		ModelName: request.ModelName,
		Candidates: []learning.Proposal{{
			SourceID: taskContextGrantSourceID(request.TaskID), SourceSHA256: preview.Packet.PayloadSHA256,
			ModelName: request.ModelName, ModelDigest: request.ModelDigest,
			Predicate: "task.term", Value: "synthetic proposal", Quote: quote,
			StartByte: start, EndByte: start + len(quote), Status: "untrusted_proposal",
		}},
	}
	models.onPropose = func(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
		now = grant.ExpiresAt.Add(time.Nanosecond)
		return models.proposal, nil
	}
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusGone || failure.Code != "result_expired" || failure.GrantID != grant.ID ||
		failure.GrantStatus != "consumed" || !failure.GrantConsumed || !failure.InferenceStarted ||
		failure.ContextDelivery != "response_received" || failure.ResultRetained || models.proposeCalls != 1 ||
		strings.Contains(response.Body.String(), "synthetic proposal") || strings.Contains(response.Body.String(), `"batch"`) {
		t.Fatalf("late task-context response = %d %+v body %q calls %d; want 410, no proposal body, and one consumed attempt", response.Code, failure, response.Body.String(), models.proposeCalls)
	}
	storedGrant, active := grants.Active(grant.ID)
	if active || storedGrant.Status != "consumed" || storedGrant.ConsumedAt == nil {
		t.Fatalf("grant after late response = %+v active %v; want consumed and unavailable for replay", storedGrant, active)
	}
	server.repository.mu.Lock()
	persisted := cloneAgentRuntimeTestSession(server.repository.sessions[request.TaskID])
	server.repository.mu.Unlock()
	persistedJSON, _ := json.Marshal(persisted)
	if persisted.State != agents.StateFailed || persisted.FailureCode != "task_context_result_expired" || persisted.Step != 1 ||
		persisted.InFlightStep != 0 || persisted.Result != nil || len(persisted.TaskContextReceipts) != 1 ||
		persisted.TaskContextReceipts[0].WithheldReason != "grant_expired_after_model_response" ||
		!strings.Contains(string(persistedJSON), preview.Packet.PayloadSHA256) ||
		strings.Contains(string(persistedJSON), quote) || strings.Contains(string(persistedJSON), "synthetic proposal") {
		t.Fatalf("persisted late task result = %+v JSON %s; want failed task with one redacted late receipt and no proposal/source text", persisted, string(persistedJSON))
	}
	recovered, err := agents.NewPersistentRuntime(context.Background(), server.api.wakes, agents.SyntheticAdapter{}, server.repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(late synthetic receipt) error = %v, want receipt and failure status to reopen", err)
	}
	reopened, err := recovered.Get(request.TaskID)
	if err != nil || reopened.State != agents.StateFailed || reopened.FailureCode != "task_context_result_expired" ||
		len(reopened.TaskContextReceipts) != 1 || reopened.TaskContextReceipts[0].WithheldReason != "grant_expired_after_model_response" {
		t.Fatalf("Runtime.Get(reopened late task) = state %q failure %q receipts %+v error %v; want failed with one redacted late receipt", reopened.State, reopened.FailureCode, reopened.TaskContextReceipts, err)
	}
}

func TestTaskContextEgressInferenceRevalidatesPreviewAndGrantBeforeUse(t *testing.T) {
	tests := []struct {
		name            string
		wantCode        int
		wantGrantStatus string
		revoke          bool
		mutate          func(*taskContextEgressInferenceRequest, *taskContextEgressTestServer, *fakeLocalModels, authority.LocalModelGrant)
	}{
		{name: "packet digest mismatch", wantCode: http.StatusConflict, wantGrantStatus: "revoked", mutate: func(request *taskContextEgressInferenceRequest, _ *taskContextEgressTestServer, _ *fakeLocalModels, _ authority.LocalModelGrant) {
			request.PacketSHA256 = strings.Repeat("f", 64)
		}},
		{name: "source selection changed", wantCode: http.StatusConflict, wantGrantStatus: "revoked", mutate: func(request *taskContextEgressInferenceRequest, server *taskContextEgressTestServer, _ *fakeLocalModels, _ authority.LocalModelGrant) {
			changed, err := server.api.evidence.Import([]byte("[SYNTHETIC] replacement source version."), "replacement.txt", "text/plain", "", "")
			if err != nil {
				panic(err)
			}
			request.SourceIDs = []string{changed.ID}
		}},
		{name: "model digest changed", wantCode: http.StatusConflict, wantGrantStatus: "revoked", mutate: func(_ *taskContextEgressInferenceRequest, _ *taskContextEgressTestServer, models *fakeLocalModels, _ authority.LocalModelGrant) {
			models.catalog.Models[0].Digest = strings.Repeat("d", 64)
		}},
		{name: "cloud-tagged model", wantCode: http.StatusConflict, wantGrantStatus: "revoked", mutate: func(request *taskContextEgressInferenceRequest, _ *taskContextEgressTestServer, models *fakeLocalModels, _ authority.LocalModelGrant) {
			request.ModelName = "qwen3:1.7b:cloud"
			models.catalog.Models[0].Name = request.ModelName
		}},
		{name: "destination changed", wantCode: http.StatusServiceUnavailable, wantGrantStatus: "revoked", mutate: func(_ *taskContextEgressInferenceRequest, _ *taskContextEgressTestServer, models *fakeLocalModels, _ authority.LocalModelGrant) {
			models.destination = "http://127.0.0.1:11435"
		}},
		{name: "task cancelled", wantCode: http.StatusForbidden, wantGrantStatus: "revoked", mutate: func(request *taskContextEgressInferenceRequest, server *taskContextEgressTestServer, _ *fakeLocalModels, _ authority.LocalModelGrant) {
			response := taskContextEgressCall(t, server.mux, http.MethodPost, "/api/v1/agent-runtime/sessions/"+request.TaskID+"/cancel", nil)
			if response.Code != http.StatusOK {
				t.Fatalf("cancel task before inference = %d %s", response.Code, response.Body.String())
			}
		}},
		{name: "revoked grant", wantCode: http.StatusForbidden, wantGrantStatus: "revoked", revoke: true},
		{name: "missing inference confirmation", wantCode: http.StatusBadRequest, wantGrantStatus: "granted", mutate: func(request *taskContextEgressInferenceRequest, _ *taskContextEgressTestServer, _ *fakeLocalModels, _ authority.LocalModelGrant) {
			request.ConfirmInference = false
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			server, mux, models, grants := newTaskContextEgressTestServer(t)
			defer server.Close()
			source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Exact task inference selection."), "task.txt", "text/plain", "", "")
			if err != nil {
				t.Fatal(err)
			}
			request := taskContextEgressRequest{TaskID: "synthetic-task-inference-drift", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
			session := server.seedSession(t, request.TaskID, agents.StateRunning)
			request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
			preview, grant := prepareTaskContextEgressInference(t, mux, request)
			inferenceRequest := taskContextEgressInferenceRequest{
				taskContextEgressGrantRequest: taskContextEgressGrantRequest{
					taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
					DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
				},
				GrantID: grant.ID, ConfirmInference: true,
			}
			if testCase.mutate != nil {
				testCase.mutate(&inferenceRequest, server, models, grant)
			}
			if testCase.revoke {
				if _, err := grants.Revoke(grant.ID); err != nil {
					t.Fatal(err)
				}
			}
			response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
			if response.Code != testCase.wantCode || models.proposeCalls != 0 {
				t.Fatalf("inference after %s = %d %s, model calls %d; want %d and no call", testCase.name, response.Code, response.Body.String(), models.proposeCalls, testCase.wantCode)
			}
			stored, active := grants.Active(grant.ID)
			wantActive := testCase.wantGrantStatus == "granted"
			if active != wantActive || stored.Status != testCase.wantGrantStatus {
				t.Fatalf("grant after %s = %+v active=%v, want status %q active=%v", testCase.name, stored, active, testCase.wantGrantStatus, wantActive)
			}
		})
	}
}

func TestTaskContextEgressGrantCannotCrossTaskAndRevocationBlocksLaterInference(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()

	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Exact task-bound source for one local review."), "task-bound.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-bound-original", SourceIDs: []string{source.ID},
		ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	if grant.SourceID != taskContextGrantSourceID(request.TaskID) || grant.SourceSHA256 != preview.Packet.PayloadSHA256 ||
		grant.ModelName != request.ModelName || grant.ModelDigest != request.ModelDigest || grant.Purpose != taskContextEgressPurpose {
		t.Fatalf("grant binding = %+v; want exact task-derived source, packet digest, model identity, and purpose", grant)
	}
	makeInferenceRequest := func(binding taskContextEgressRequest) taskContextEgressInferenceRequest {
		return taskContextEgressInferenceRequest{
			taskContextEgressGrantRequest: taskContextEgressGrantRequest{
				taskContextEgressRequest: binding, PacketSHA256: preview.Packet.PayloadSHA256,
				DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
			},
			GrantID: grant.ID, ConfirmInference: true,
		}
	}

	crossTask := request
	crossTask.TaskID = "synthetic-task-bound-other"
	crossTaskResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", makeInferenceRequest(crossTask))
	var crossTaskFailure taskContextEgressInferenceFailure
	if err := json.Unmarshal(crossTaskResponse.Body.Bytes(), &crossTaskFailure); err != nil {
		t.Fatal(err)
	}
	stored, active := grants.Active(grant.ID)
	if crossTaskResponse.Code != http.StatusConflict || crossTaskFailure.Code != "preview_changed" ||
		crossTaskFailure.GrantID != grant.ID || crossTaskFailure.GrantStatus != "revoked" ||
		crossTaskFailure.InferenceStarted || crossTaskFailure.ContextDelivery != "not_started" || crossTaskFailure.ResultRetained ||
		active || stored.Status != "revoked" || models.proposeCalls != 0 {
		t.Fatalf("cross-task reuse = %d %+v grant=%+v active=%v provider calls=%d; want revoked exact binding and no inference", crossTaskResponse.Code, crossTaskFailure, stored, active, models.proposeCalls)
	}

	originalResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", makeInferenceRequest(request))
	var originalFailure taskContextEgressInferenceFailure
	if err := json.Unmarshal(originalResponse.Body.Bytes(), &originalFailure); err != nil {
		t.Fatal(err)
	}
	if originalResponse.Code != http.StatusForbidden || originalFailure.Code != "grant_revoked" ||
		originalFailure.GrantID != grant.ID || originalFailure.GrantStatus != "revoked" ||
		originalFailure.InferenceStarted || originalFailure.ContextDelivery != "not_started" || originalFailure.ResultRetained ||
		models.proposeCalls != 0 {
		t.Fatalf("original-task inference after revocation = %d %+v provider calls=%d; want refusal before inference", originalResponse.Code, originalFailure, models.proposeCalls)
	}
}

func TestTaskContextEgressConsentBindsExactSelectedPacketAndEndpointBeforeProposal(t *testing.T) {
	tests := []struct {
		name     string
		wantCode int
		mutate   func(*testing.T, *taskContextEgressInferenceRequest, *fakeLocalModels, *authority.LocalModelGrantStore, authority.LocalModelGrant, string, string)
	}{
		{
			name:     "context selection changed",
			wantCode: http.StatusConflict,
			mutate: func(_ *testing.T, request *taskContextEgressInferenceRequest, _ *fakeLocalModels, _ *authority.LocalModelGrantStore, _ authority.LocalModelGrant, selectedID, unselectedID string) {
				request.SourceIDs = []string{selectedID, unselectedID}
			},
		},
		{
			name:     "local endpoint changed",
			wantCode: http.StatusServiceUnavailable,
			mutate: func(_ *testing.T, _ *taskContextEgressInferenceRequest, models *fakeLocalModels, _ *authority.LocalModelGrantStore, _ authority.LocalModelGrant, _, _ string) {
				models.destination = "http://127.0.0.1:11435"
			},
		},
		{
			name:     "consent revoked",
			wantCode: http.StatusForbidden,
			mutate: func(t *testing.T, _ *taskContextEgressInferenceRequest, _ *fakeLocalModels, grants *authority.LocalModelGrantStore, grant authority.LocalModelGrant, _, _ string) {
				if _, err := grants.Revoke(grant.ID); err != nil {
					t.Fatalf("revoke exact synthetic consent: %v", err)
				}
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			server, mux, models, grants := newTaskContextEgressTestServer(t)
			defer server.Close()
			selectedText := "[SYNTHETIC] Exact selected passage for local review."
			selected, err := server.api.evidence.Import([]byte(selectedText), "selected-task.txt", "text/plain", "", "")
			if err != nil {
				t.Fatalf("import selected synthetic source: %v", err)
			}
			unselectedText := "SYNTHETIC_UNSELECTED_CONTEXT_MUST_NOT_ENTER_PACKET"
			unselected, err := server.api.evidence.Import([]byte(unselectedText), "unselected-task.txt", "text/plain", "", "")
			if err != nil {
				t.Fatalf("import unselected synthetic source: %v", err)
			}
			request := taskContextEgressRequest{
				TaskID: "synthetic-task-exact-egress-binding", SourceIDs: []string{selected.ID},
				ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
			}
			session := server.seedSession(t, request.TaskID, agents.StateRunning)
			request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
			preview, grant := prepareTaskContextEgressInference(t, mux, request)
			if len(preview.Packet.IncludedSourceIDs) != 1 || preview.Packet.IncludedSourceIDs[0] != selected.ID ||
				len(preview.Packet.ExcludedSources) != 1 || preview.Packet.ExcludedSources[0].ID != unselected.ID ||
				!strings.Contains(preview.Packet.PayloadJSON, selectedText) || strings.Contains(preview.Packet.PayloadJSON, unselectedText) ||
				preview.Packet.PayloadBytes != len(preview.Packet.PayloadJSON) || digestTaskContextPacket([]byte(preview.Packet.PayloadJSON)) != preview.Packet.PayloadSHA256 {
				t.Fatalf("exact selected context packet = %+v; want only selected source bytes and matching canonical digest", preview.Packet)
			}
			if grant.SourceSHA256 != preview.Packet.PayloadSHA256 || grant.Destination != learning.OllamaBaseURL ||
				grant.ModelName != request.ModelName || grant.ModelDigest != request.ModelDigest || grant.Purpose != taskContextEgressPurpose {
				t.Fatalf("one-use consent = %+v; want exact packet digest, selected local endpoint, model, and purpose", grant)
			}

			inferenceRequest := taskContextEgressInferenceRequest{
				taskContextEgressGrantRequest: taskContextEgressGrantRequest{
					taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
					DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
				},
				GrantID: grant.ID, ConfirmInference: true,
			}
			testCase.mutate(t, &inferenceRequest, models, grants, grant, selected.ID, unselected.ID)
			response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
			var failure taskContextEgressInferenceFailure
			if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
				t.Fatalf("decode fail-closed inference receipt: %v", err)
			}
			stored, active := grants.Active(grant.ID)
			if response.Code != testCase.wantCode || models.proposeCalls != 0 || failure.InferenceStarted ||
				failure.GrantConsumed || failure.ResultRetained || failure.ContextDelivery != "not_started" ||
				active || stored.Status != "revoked" {
				t.Fatalf("inference after %s = %d %+v, model calls %d, grant %+v active=%v; want %d, pre-inference refusal and revoked one-use consent", testCase.name, response.Code, failure, models.proposeCalls, stored, active, testCase.wantCode)
			}
		})
	}
}

func TestTaskContextEgressConsentRevocationCancelsInFlightRuntimeStep(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Revocation cancels the exact running local step."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-revoke-in-flight", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		revokeResponse := taskContextEgressCall(t, mux, http.MethodDelete, "/api/v1/context/tasks/egress/grants/"+grant.ID, nil)
		if revokeResponse.Code != http.StatusOK {
			t.Fatalf("revoke exact in-flight consent = %d %s", revokeResponse.Code, revokeResponse.Body.String())
		}
		return learning.ProposalBatch{ModelName: request.ModelName}, nil
	}
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	stored, active := grants.Active(grant.ID)
	server.repository.mu.Lock()
	persisted := cloneAgentRuntimeTestSession(server.repository.sessions[request.TaskID])
	server.repository.mu.Unlock()
	if response.Code != http.StatusConflict || failure.Code != "task_revoked" || !failure.InferenceStarted ||
		!failure.GrantConsumed || failure.GrantStatus != "revoked" || failure.ResultRetained || models.proposeCalls != 1 ||
		active || stored.Status != "revoked" || len(persisted.TaskContextReceipts) != 0 || persisted.InFlightStep != 0 {
		t.Fatalf("in-flight exact consent revoke = %d %+v grant=%+v active=%v session=%+v calls=%d; want cancelled, revoked, no receipt/proposal", response.Code, failure, stored, active, persisted, models.proposeCalls)
	}
}

func TestTaskContextEgressGrantIsInvalidatedWhenRestartCreatesNewSessionGrant(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Fresh session authorization requires fresh task-context consent."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-new-session-grant", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, oldGrant := prepareTaskContextEgressInference(t, mux, request)
	oldInference := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: oldGrant.ID, ConfirmInference: true,
	}

	// Reopen the same private session store as the service would after restart.
	server.api.agentRuntimeMu.Lock()
	server.api.agentRuntime = nil
	server.api.agentRuntimeMu.Unlock()
	response := taskContextEgressCall(t, mux, http.MethodGet, "/api/v1/agent-runtime", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("recover agent runtime = %d %s", response.Code, response.Body.String())
	}
	response = taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/agent-runtime/sessions/"+request.TaskID+"/reauthorize", `{"confirm_exact_scope":true}`)
	var reauthorized agents.Session
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &reauthorized) != nil ||
		reauthorized.Grant.ID == "" || reauthorized.Grant.ID == request.SessionGrantID || reauthorized.Grant.State != agents.GrantActive {
		t.Fatalf("reauthorize recovered session = %d %+v %s", response.Code, reauthorized, response.Body.String())
	}
	response = taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/agent-runtime/sessions/"+request.TaskID+"/resume", `{"grant_id":"`+reauthorized.Grant.ID+`"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("resume with new session grant = %d %s", response.Code, response.Body.String())
	}
	oldStored, oldActive := grants.Active(oldGrant.ID)
	response = taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", oldInference)
	if response.Code != http.StatusForbidden || oldActive || oldStored.Status != "revoked" || models.proposeCalls != 0 {
		t.Fatalf("old-generation consent replay = %d %s old grant=%+v active=%v model calls=%d; want revoked and no call", response.Code, response.Body.String(), oldStored, oldActive, models.proposeCalls)
	}

	request.SessionGrantID = reauthorized.Grant.ID
	newPreview, newGrant := prepareTaskContextEgressInference(t, mux, request)
	if newPreview.SessionGrantID != reauthorized.Grant.ID || newGrant.SourceSHA256 != newPreview.Packet.PayloadSHA256 || newGrant.ID == oldGrant.ID {
		t.Fatalf("fresh session consent = preview grant %q, new grant %+v; want current generation and exact packet", newPreview.SessionGrantID, newGrant)
	}
}

func TestTaskContextEgressInferenceFailureConsumesGrantAndReportsUnknownDelivery(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] The model may time out."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-inference-timeout", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	models.proposalErr = learning.ErrModelRequestTimeout
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusGatewayTimeout || failure.Code != "model_timeout" || !failure.GrantConsumed ||
		failure.GrantStatus != "consumed" || !failure.InferenceStarted || failure.ContextDelivery != "attempted_unknown" ||
		failure.ResultRetained || models.proposeCalls != 1 {
		t.Fatalf("uncertain inference result = %d %+v calls=%d, want spent consent/no retained result/unknown delivery", response.Code, failure, models.proposeCalls)
	}
	replay := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	if replay.Code != http.StatusConflict || models.proposeCalls != 1 {
		t.Fatalf("retry after uncertain model failure = %d %s calls=%d, want replay denied/no second call", replay.Code, replay.Body.String(), models.proposeCalls)
	}
	stored, active := grants.Active(grant.ID)
	if active || stored.Status != "consumed" || stored.ConsumedAt == nil {
		t.Fatalf("failed model call did not consume grant: %+v active=%v", stored, active)
	}
}

func TestTaskContextEgressInferenceRequiresOwnerAuthorizationBeforeUse(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Protected local inference."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-inference-owner-gate", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	server.api.ownerActionAuthorizer = &fakeSensitiveOwnerActionAuthorizer{
		status: qualifiedTestSecurityBoundary(), err: errors.New("synthetic owner verification denied"),
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	stored, active := grants.Active(grant.ID)
	if response.Code != http.StatusConflict || models.proposeCalls != 0 || models.scanCalls != 2 || !active || stored.Status != "granted" {
		t.Fatalf("owner-denied inference = %d %s scans=%d calls=%d grant=%+v active=%v; want deny before model use and preserve grant", response.Code, response.Body.String(), models.scanCalls, models.proposeCalls, stored, active)
	}
}

func TestTaskContextEgressInferenceWithoutExactGrantFailsBeforeModelRuntime(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	request := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: taskContextEgressRequest{
				TaskID: "synthetic-task-no-approved-grant", SessionGrantID: "synthetic-runtime-grant",
				ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
			},
			PacketSHA256: strings.Repeat("b", 64), DestinationURL: learning.OllamaBaseURL,
			ConfirmExactPreview: true,
		},
		GrantID: "unapproved-synthetic-grant", ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", request)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatalf("decode missing-grant failure: %v", err)
	}
	if response.Code != http.StatusNotFound || failure.Code != "grant_not_found" || failure.InferenceStarted ||
		failure.ResultRetained || failure.ContextDelivery != "not_started" || len(grants.Overview()) != 0 ||
		models.scanCalls != 0 || models.proposeCalls != 0 {
		t.Fatalf("inference without an exact approved grant = %d %+v grants=%d scans=%d proposals=%d; want closed before grant/model use",
			response.Code, failure, len(grants.Overview()), models.scanCalls, models.proposeCalls)
	}
}

func TestTaskContextEgressInferenceDiscardsResultIfModelChangesDuringRun(t *testing.T) {
	server, mux, models, _ := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Model identity can change while busy."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-inference-model-change", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		models.catalog.Models[0].Digest = strings.Repeat("d", 64)
		return learning.ProposalBatch{ModelName: request.ModelName}, nil
	}
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusConflict || failure.Code != "model_changed" || !failure.InferenceStarted ||
		failure.ContextDelivery != "attempted_unknown" || failure.ResultRetained || models.proposeCalls != 1 {
		t.Fatalf("model drift during run = %d %+v calls=%d, want result discarded after one inference", response.Code, failure, models.proposeCalls)
	}
}

func TestTaskContextEgressInferenceDiscardsResultIfTaskChangesDuringRun(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Task state can change during inference."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-inference-task-race", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	var sessionUpdateErr error
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		grantBody, _ := json.Marshal(agentRuntimeGrantRequest{GrantID: session.Grant.ID})
		pauseResponse := taskContextEgressCall(t, server.mux, http.MethodPost, "/api/v1/agent-runtime/sessions/"+request.TaskID+"/pause", string(grantBody))
		if pauseResponse.Code != http.StatusOK {
			sessionUpdateErr = errors.New(pauseResponse.Body.String())
		}
		return learning.ProposalBatch{ModelName: request.ModelName}, nil
	}
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	storedGrant, active := grants.Active(grant.ID)
	if sessionUpdateErr != nil || response.Code != http.StatusConflict || failure.Code != "task_revoked" ||
		!failure.InferenceStarted || !failure.GrantConsumed || failure.ContextDelivery != "attempted_unknown" || failure.ResultRetained ||
		models.proposeCalls != 1 || active || storedGrant.Status != "revoked" {
		t.Fatalf("task race during inference = %d %+v session error=%v calls=%d grant=%+v active=%v; want consumed grant and discarded result", response.Code, failure, sessionUpdateErr, models.proposeCalls, storedGrant, active)
	}
	grantBody, _ := json.Marshal(agentRuntimeGrantRequest{GrantID: session.Grant.ID})
	resume := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/agent-runtime/sessions/"+request.TaskID+"/resume", string(grantBody))
	if resume.Code != http.StatusOK {
		t.Fatalf("resume after cancelling old task-context consent = %d %s", resume.Code, resume.Body.String())
	}
	replay := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	if replay.Code != http.StatusForbidden || models.proposeCalls != 1 {
		t.Fatalf("old consent replay after pause/resume = %d %s model calls=%d; want denied without another call", replay.Code, replay.Body.String(), models.proposeCalls)
	}
}

func TestTaskContextEgressInferenceDiscardsResultIfAssertionChangesDuringRun(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	_, assertion := createContextPacketTestAssertion(t, server.api.evidence,
		"[SYNTHETIC] Original accepted statement: the weekly cap is USD 400.",
		"the weekly cap is USD 400.", "weekly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-inference-assertion-race", EffectiveDate: "2026-11-04",
		Assertions: []contextPacketAssertionSelection{{AssertionID: assertion.ID, AssertionVersion: assertion.Version}},
		ModelName:  "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	models.onPropose = func(_ context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
		createContextPacketTestAssertion(t, server.api.evidence,
			"[SYNTHETIC] Amended accepted statement: the weekly cap is USD 500.",
			"the weekly cap is USD 500.", "weekly cap", "USD 500", "2026-01-01", "2027-01-01", assertion.ID)
		return learning.ProposalBatch{ModelName: request.ModelName}, nil
	}
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	storedGrant, active := grants.Active(grant.ID)
	if response.Code != http.StatusConflict || failure.Code != "packet_changed" || !failure.InferenceStarted ||
		!failure.GrantConsumed || failure.ContextDelivery != "attempted_unknown" || failure.ResultRetained ||
		models.proposeCalls != 1 || active || storedGrant.Status != "consumed" {
		t.Fatalf("assertion race during inference = %d %+v calls=%d grant=%+v active=%v; want consumed grant and discarded result", response.Code, failure, models.proposeCalls, storedGrant, active)
	}
}

func TestTaskContextEgressInferenceRejectsSupersededAssertionBeforeUse(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	_, assertion := createContextPacketTestAssertion(t, server.api.evidence,
		"[SYNTHETIC] Approved statement: the monthly cap is USD 400.",
		"the monthly cap is USD 400.", "monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-assertion-drift", EffectiveDate: "2026-11-04",
		Assertions: []contextPacketAssertionSelection{{AssertionID: assertion.ID, AssertionVersion: assertion.Version}},
		ModelName:  "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	_, grant := prepareTaskContextEgressInference(t, mux, request)
	createContextPacketTestAssertion(t, server.api.evidence,
		"[SYNTHETIC] Amended statement: the monthly cap is USD 500.",
		"the monthly cap is USD 500.", "monthly cap", "USD 500", "2026-01-01", "2027-01-01", assertion.ID)
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request,
			// The original digest is stale after its selected assertion was superseded.
			PacketSHA256: grant.SourceSHA256, DestinationURL: learning.OllamaBaseURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	if response.Code != http.StatusConflict || models.proposeCalls != 0 {
		t.Fatalf("inference after assertion supersession = %d %s model calls %d; want 409 before inference", response.Code, response.Body.String(), models.proposeCalls)
	}
	stored, active := grants.Active(grant.ID)
	if active || stored.Status != "revoked" || stored.ConsumedAt != nil {
		t.Fatalf("stale assertion attempt left grant usable: %+v active=%v; want revoked without consumption", stored, active)
	}
}

func TestTaskContextEgressInferenceRejectsRetractedAssertionBeforeUse(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	_, assertion := createContextPacketTestAssertion(t, server.api.evidence,
		"[SYNTHETIC] Approved statement: the monthly cap is USD 400.",
		"the monthly cap is USD 400.", "monthly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-retracted-assertion", EffectiveDate: "2026-11-04",
		Assertions: []contextPacketAssertionSelection{{AssertionID: assertion.ID, AssertionVersion: assertion.Version}},
		ModelName:  "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	_, grant := prepareTaskContextEgressInference(t, mux, request)
	metadataScansBeforeInference := models.scanCalls
	if _, err := server.api.evidence.RetractAssertion(assertion.ID, assertion.Version); err != nil {
		t.Fatalf("retract selected synthetic assertion: %v", err)
	}
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request,
			PacketSHA256:             grant.SourceSHA256, DestinationURL: learning.OllamaBaseURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	stored, active := grants.Active(grant.ID)
	if response.Code != http.StatusConflict || failure.Code != "preview_revalidation_failed" ||
		!strings.Contains(failure.Error, "selected assertion was retracted") ||
		failure.GrantID != grant.ID || failure.GrantStatus != "revoked" || failure.GrantConsumed ||
		failure.InferenceStarted || failure.ContextDelivery != "not_started" || failure.ResultRetained ||
		models.scanCalls != metadataScansBeforeInference || models.proposeCalls != 0 || active ||
		stored.Status != "revoked" || stored.ConsumedAt != nil {
		t.Fatalf("inference after exact assertion retraction = %d %+v scans=%d/%d proposals=%d grant=%+v active=%v; want blocked before metadata/model call, revoked grant, no result", response.Code, failure, models.scanCalls, metadataScansBeforeInference, models.proposeCalls, stored, active)
	}
	if strings.Contains(response.Body.String(), "the monthly cap is USD 400.") {
		t.Fatalf("retraction failure leaked assertion text: %s", response.Body.String())
	}
}

func TestTaskContextEgressInferenceRechecksAssertionAfterModelMetadataScan(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	_, assertion := createContextPacketTestAssertion(t, server.api.evidence,
		"[SYNTHETIC] Original statement: the weekly cap is USD 400.",
		"the weekly cap is USD 400.", "weekly cap", "USD 400", "2026-01-01", "2027-01-01", "")
	request := taskContextEgressRequest{
		TaskID: "synthetic-task-assertion-race", EffectiveDate: "2026-11-04",
		Assertions: []contextPacketAssertionSelection{{AssertionID: assertion.ID, AssertionVersion: assertion.Version}},
		ModelName:  "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64),
	}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	_, grant := prepareTaskContextEgressInference(t, mux, request)
	models.onScan = func() {
		models.onScan = nil
		createContextPacketTestAssertion(t, server.api.evidence,
			"[SYNTHETIC] Updated statement: the weekly cap is USD 500.",
			"the weekly cap is USD 500.", "weekly cap", "USD 500", "2026-01-01", "2027-01-01", assertion.ID)
	}
	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: grant.SourceSHA256,
			DestinationURL: learning.OllamaBaseURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	stored, active := grants.Active(grant.ID)
	if response.Code != http.StatusConflict || models.proposeCalls != 0 || active || stored.Status != "revoked" || stored.ConsumedAt != nil {
		t.Fatalf("inference after assertion change during model scan = %d %+v calls=%d grant=%+v active=%v; want current packet rejection and revoked grant before consumption", response.Code, failure, models.proposeCalls, stored, active)
	}
}

func TestTaskContextEgressGrantRejectsPacketAboveLocalInferenceLimit(t *testing.T) {
	server, mux, models, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	source, err := server.api.evidence.Import([]byte(strings.Repeat("x", learning.MaxLocalAnalysisBytes)), "large-task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-large-packet", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("large packet preview = %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview taskContextEgressPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Packet.PayloadBytes <= learning.MaxLocalAnalysisBytes {
		t.Fatalf("synthetic packet bytes = %d, want over local inference limit %d", preview.Packet.PayloadBytes, learning.MaxLocalAnalysisBytes)
	}
	grantResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", taskContextEgressGrantRequest{
		taskContextEgressRequest: request, GrantRequestID: syntheticTaskContextGrantRequestID(), PacketSHA256: preview.Packet.PayloadSHA256,
		DestinationURL: preview.DestinationURL, RuntimeSessionRevision: preview.RuntimeSessionRevision,
		RuntimeScopeSHA256: preview.RuntimeScopeSHA256, ConfirmExactPreview: true,
	})
	if grantResponse.Code != http.StatusRequestEntityTooLarge || len(grants.Overview()) != 0 || models.proposeCalls != 0 {
		t.Fatalf("oversize packet grant = %d %s grants=%d inference=%d; want 413/no grant/no inference", grantResponse.Code, grantResponse.Body.String(), len(grants.Overview()), models.proposeCalls)
	}
}

func TestTaskContextEgressGrantFailsClosedOnChangedPacketModelAndDestination(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(*taskContextEgressGrantRequest, *fakeLocalModels, *taskContextEgressTestServer)
		wantCode int
	}{
		{name: "packet digest", wantCode: http.StatusConflict, mutate: func(request *taskContextEgressGrantRequest, _ *fakeLocalModels, _ *taskContextEgressTestServer) {
			request.PacketSHA256 = strings.Repeat("f", 64)
		}},
		{name: "model digest", wantCode: http.StatusConflict, mutate: func(request *taskContextEgressGrantRequest, models *fakeLocalModels, _ *taskContextEgressTestServer) {
			models.catalog.Models[0].Digest = strings.Repeat("d", 64)
		}},
		{name: "destination", wantCode: http.StatusServiceUnavailable, mutate: func(_ *taskContextEgressGrantRequest, models *fakeLocalModels, _ *taskContextEgressTestServer) {
			models.destination = "http://127.0.0.1:11435"
		}},
		{name: "task cancelled after preview", wantCode: http.StatusConflict, mutate: func(request *taskContextEgressGrantRequest, _ *fakeLocalModels, server *taskContextEgressTestServer) {
			response := taskContextEgressCall(t, server.mux, http.MethodPost, "/api/v1/agent-runtime/sessions/"+request.TaskID+"/cancel", nil)
			if response.Code != http.StatusOK {
				t.Fatalf("cancel task after preview = %d %s", response.Code, response.Body.String())
			}
		}},
		{name: "task source selection", wantCode: http.StatusConflict, mutate: func(request *taskContextEgressGrantRequest, _ *fakeLocalModels, server *taskContextEgressTestServer) {
			changed, err := server.api.evidence.Import([]byte("[SYNTHETIC] Changed after preview."), "changed.txt", "text/plain", "", "")
			if err != nil {
				panic(err)
			}
			request.SourceIDs = []string{changed.ID}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			server, mux, models, grants := newTaskContextEgressTestServer(t)
			defer server.Close()
			source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Original exact task note."), "task-note.txt", "text/plain", "", "")
			if err != nil {
				t.Fatal(err)
			}
			request := taskContextEgressRequest{TaskID: "synthetic-task-drift", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
			session := server.seedSession(t, request.TaskID, agents.StateRunning)
			request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
			previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
			if previewResponse.Code != http.StatusOK {
				t.Fatalf("preview = %d %s", previewResponse.Code, previewResponse.Body.String())
			}
			var preview taskContextEgressPreview
			if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			grantRequest := taskContextEgressGrantRequest{
				taskContextEgressRequest: request, GrantRequestID: syntheticTaskContextGrantRequestID(), PacketSHA256: preview.Packet.PayloadSHA256,
				DestinationURL: preview.DestinationURL, RuntimeSessionRevision: preview.RuntimeSessionRevision,
				RuntimeScopeSHA256: preview.RuntimeScopeSHA256, ConfirmExactPreview: true,
			}
			testCase.mutate(&grantRequest, models, server)
			grantResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", grantRequest)
			if grantResponse.Code != testCase.wantCode || len(grants.Overview()) != 0 || models.proposeCalls != 0 {
				t.Fatalf("grant after %s drift = %d %s, grants %d inference %d; want %d, no grant/no inference", testCase.name, grantResponse.Code, grantResponse.Body.String(), len(grants.Overview()), models.proposeCalls, testCase.wantCode)
			}
		})
	}
}

func TestTaskContextEgressConsentCannotRevokeOtherModelPurposeAndRevocationIsIdempotent(t *testing.T) {
	server, mux, _, grants := newTaskContextEgressTestServer(t)
	defer server.Close()
	other, err := grants.GrantForPurposeAtDestination("ordinary-source", strings.Repeat("b", 64), "qwen-local", strings.Repeat("a", 64), authority.LocalModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	response := taskContextEgressCall(t, mux, http.MethodDelete, "/api/v1/context/tasks/egress/grants/"+other.ID, nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("revoke unrelated-purpose grant = %d %s, want 404", response.Code, response.Body.String())
	}
	if _, active := grants.Active(other.ID); !active {
		t.Fatal("task context revoke changed a grant for another purpose")
	}

	consent := createTaskContextEgressConsent(t, mux, server, "synthetic-task-revoke")
	first := taskContextEgressCall(t, mux, http.MethodDelete, "/api/v1/context/tasks/egress/grants/"+consent.ID, nil)
	second := taskContextEgressCall(t, mux, http.MethodDelete, "/api/v1/context/tasks/egress/grants/"+consent.ID, nil)
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("idempotent revocation = %d then %d, want 200/200; second=%s", first.Code, second.Code, second.Body.String())
	}
}

func TestTaskContextEgressRequiresQualifiedOwnerAuthorizationBeforeMetadataProbe(t *testing.T) {
	handler := newUnqualifiedTestHandler()
	defer handler.(*closeableHandler).Close()
	server := handler.(*closeableHandler)
	mux := http.NewServeMux()
	server.api.registerTaskContextEgressRoutes(mux)
	request := taskContextEgressRequest{TaskID: "synthetic-task-denied", SourceIDs: []string{"src-unknown"}, ModelName: "qwen-local", ModelDigest: strings.Repeat("a", 64)}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
		t.Fatalf("unqualified preview = %d %s, want owner/security boundary denial", response.Code, response.Body.String())
	}
}

func TestTaskContextEgressRequiresOneCurrentNonterminalPersistedTask(t *testing.T) {
	for _, testCase := range []struct {
		name             string
		seed             bool
		state            string
		corruptScope     bool
		storeUnavailable bool
		wantCode         int
	}{
		{name: "missing", wantCode: http.StatusNotFound},
		{name: "cancelled", seed: true, state: agents.StateCancelled, wantCode: http.StatusConflict},
		{name: "malformed persisted scope", seed: true, state: agents.StateQueued, corruptScope: true, wantCode: http.StatusConflict},
		{name: "private store unavailable", storeUnavailable: true, wantCode: http.StatusServiceUnavailable},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			server, mux, models, grants := newTaskContextEgressTestServer(t)
			defer server.Close()
			source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Scoped to a persisted task."), "task.txt", "text/plain", "", "")
			if err != nil {
				t.Fatal(err)
			}
			request := taskContextEgressRequest{TaskID: "synthetic-task-lookup", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
			if testCase.seed {
				session := server.seedSession(t, request.TaskID, testCase.state)
				request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
			}
			if testCase.corruptScope {
				server.repository.mu.Lock()
				session := server.repository.sessions[request.TaskID]
				session.Grant.ToolScope = []string{"unrelated.write"}
				server.repository.sessions[request.TaskID] = session
				server.repository.mu.Unlock()
			}
			if testCase.storeUnavailable {
				server.api.passportStore = nil
			}
			response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
			if response.Code != testCase.wantCode || models.scanCalls != 0 || len(grants.Overview()) != 0 {
				t.Fatalf("preview for %s task = %d %s, metadata scans %d, grants %d; want %d and fail before model metadata", testCase.name, response.Code, response.Body.String(), models.scanCalls, len(grants.Overview()), testCase.wantCode)
			}
		})
	}
}

func TestTaskContextEgressOwnerAuthorizationFailureAndExpiryFailClosed(t *testing.T) {
	t.Run("owner action unavailable", func(t *testing.T) {
		server, mux, models, grants := newTaskContextEgressTestServer(t)
		defer server.Close()
		server.api.ownerActionAuthorizer = &fakeSensitiveOwnerActionAuthorizer{
			status: qualifiedTestSecurityBoundary(), err: errors.New("synthetic owner denial"),
		}
		request := taskContextEgressRequest{TaskID: "synthetic-task-owner-denied", SourceIDs: []string{"src-not-read"}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
		response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "could not be verified") || models.scanCalls != 0 || len(grants.Overview()) != 0 {
			t.Fatalf("owner-denied preview = %d %s, scans %d, grants %d; want 409 before evidence/model access", response.Code, response.Body.String(), models.scanCalls, len(grants.Overview()))
		}
	})

	t.Run("expired consent", func(t *testing.T) {
		server, mux, _, _ := newTaskContextEgressTestServer(t)
		defer server.Close()
		now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
		server.api.grants = authority.NewLocalModelGrantStoreWithClock(func() time.Time { return now })
		consent := createTaskContextEgressConsent(t, mux, server, "synthetic-task-expiry")
		now = consent.ExpiresAt
		response := taskContextEgressCall(t, mux, http.MethodDelete, "/api/v1/context/tasks/egress/grants/"+consent.ID, nil)
		if response.Code != http.StatusGone || !strings.Contains(response.Body.String(), "expired") {
			t.Fatalf("expire-on-revoke response = %d %s, want explanatory 410", response.Code, response.Body.String())
		}
	})

	t.Run("cancelled metadata probe", func(t *testing.T) {
		server, mux, models, grants := newTaskContextEgressTestServer(t)
		defer server.Close()
		source, err := server.api.evidence.Import([]byte("[SYNTHETIC] metadata check only"), "synthetic.txt", "text/plain", "", "")
		if err != nil {
			t.Fatal(err)
		}
		models.scanErr = context.Canceled
		request := taskContextEgressRequest{TaskID: "synthetic-task-cancelled", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
		session := server.seedSession(t, request.TaskID, agents.StateRunning)
		request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
		response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
		if response.Code != http.StatusServiceUnavailable || models.scanCalls != 1 || models.proposeCalls != 0 || len(grants.Overview()) != 0 {
			t.Fatalf("cancelled metadata probe = %d %s, inference %d, grants %d; want fail-closed/no inference/no grant", response.Code, response.Body.String(), models.proposeCalls, len(grants.Overview()))
		}
	})
}

type taskContextEgressTestServer struct {
	*closeableHandler
	repository *memoryAgentSessionRepository
	mux        *http.ServeMux
}

func newTaskContextEgressTestServer(t *testing.T) (*taskContextEgressTestServer, *http.ServeMux, *fakeLocalModels, *authority.LocalModelGrantStore) {
	t.Helper()
	handler, _, grants, models := newModelTestHandler()
	server := handler.(*closeableHandler)
	repository := &memoryAgentSessionRepository{
		storeID: "pp-00000000000000000000000000000001", sessions: make(map[string]agents.Session),
	}
	server.api.passportStore = agentRuntimeTestStore{AgentSessionRepository: repository}
	mux := http.NewServeMux()
	server.api.registerAgentRuntimeRoutes(mux)
	server.api.registerTaskContextEgressRoutes(mux)
	return &taskContextEgressTestServer{closeableHandler: server, repository: repository, mux: mux}, mux, models, grants
}

func (server *taskContextEgressTestServer) seedSession(t *testing.T, label, state string) agents.Session {
	t.Helper()
	receipt, err := server.api.wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-task-context:" + label,
		Subject: "[SYNTHETIC] Task context review", Body: "[SYNTHETIC] Untrusted task context fixture.",
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("receive synthetic wake for %q = %d wakes, error %v", label, len(receipt.WakeRequests), err)
	}
	queueBody, err := json.Marshal(agents.QueueRequest{
		WakeID:            receipt.WakeRequests[0].ID,
		ContextScope:      []string{agents.ScopeWakeReference, agents.ScopeSourceContent},
		ToolScope:         []string{agents.ToolWakeStatusRead, agents.ToolSourceContentRead},
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	response := taskContextEgressCall(t, server.mux, http.MethodPost, "/api/v1/agent-runtime/sessions", string(queueBody))
	if response.Code != http.StatusCreated {
		t.Fatalf("queue synthetic session %q = %d %s", label, response.Code, response.Body.String())
	}
	var session agents.Session
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode queued synthetic session: %v", err)
	}
	base := "/api/v1/agent-runtime/sessions/" + session.ID
	if state != agents.StateQueued {
		grantBody, _ := json.Marshal(agentRuntimeGrantRequest{GrantID: session.Grant.ID})
		response = taskContextEgressCall(t, server.mux, http.MethodPost, base+"/start", string(grantBody))
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil {
			t.Fatalf("start synthetic session %q = %d %s", label, response.Code, response.Body.String())
		}
	}
	if state == agents.StatePaused {
		grantBody, _ := json.Marshal(agentRuntimeGrantRequest{GrantID: session.Grant.ID})
		response = taskContextEgressCall(t, server.mux, http.MethodPost, base+"/pause", string(grantBody))
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil {
			t.Fatalf("pause synthetic session %q = %d %s", label, response.Code, response.Body.String())
		}
	} else if state == agents.StateCancelled {
		response = taskContextEgressCall(t, server.mux, http.MethodPost, base+"/cancel", nil)
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil {
			t.Fatalf("cancel synthetic session %q = %d %s", label, response.Code, response.Body.String())
		}
	} else if state == agents.StateCompleted {
		grantBody, _ := json.Marshal(agentRuntimeGrantRequest{GrantID: session.Grant.ID})
		for range 2 {
			response = taskContextEgressCall(t, server.mux, http.MethodPost, base+"/advance", string(grantBody))
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &session) != nil {
				t.Fatalf("complete synthetic session %q = %d %s", label, response.Code, response.Body.String())
			}
		}
	}
	if session.State != state {
		t.Fatalf("synthetic session %q state = %q, want %q", label, session.State, state)
	}
	return session
}

func taskContextEgressCall(t *testing.T, mux *http.ServeMux, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded := ""
	if body != nil {
		if raw, ok := body.(string); ok {
			encoded = raw
		} else {
			value, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			encoded = string(value)
		}
	}
	request := localWriteRequest(method, path, encoded)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}

func createTaskContextEgressConsent(t *testing.T, mux *http.ServeMux, server *taskContextEgressTestServer, taskID string) authority.LocalModelGrant {
	t.Helper()
	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Task consent test."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: taskID, SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, taskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview for revoke test = %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview taskContextEgressPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	grantResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", taskContextEgressGrantRequest{
		taskContextEgressRequest: request, GrantRequestID: syntheticTaskContextGrantRequestID(), PacketSHA256: preview.Packet.PayloadSHA256,
		DestinationURL: preview.DestinationURL, RuntimeSessionRevision: preview.RuntimeSessionRevision,
		RuntimeScopeSHA256: preview.RuntimeScopeSHA256, ConfirmExactPreview: true,
	})
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("create revoke-test consent = %d %s", grantResponse.Code, grantResponse.Body.String())
	}
	var consent taskContextEgressGrantResponse
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &consent); err != nil {
		t.Fatal(err)
	}
	return consent.Grant
}

func prepareTaskContextEgressInference(t *testing.T, mux *http.ServeMux, request taskContextEgressRequest) (taskContextEgressPreview, authority.LocalModelGrant) {
	t.Helper()
	previewResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/preview", request)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("prepare inference preview = %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview taskContextEgressPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	grantResponse := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/grants", taskContextEgressGrantRequest{
		taskContextEgressRequest: request, GrantRequestID: syntheticTaskContextGrantRequestID(), PacketSHA256: preview.Packet.PayloadSHA256,
		DestinationURL: preview.DestinationURL, RuntimeSessionRevision: preview.RuntimeSessionRevision,
		RuntimeScopeSHA256: preview.RuntimeScopeSHA256, ConfirmExactPreview: true,
	})
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("prepare inference grant = %d %s", grantResponse.Code, grantResponse.Body.String())
	}
	var consent taskContextEgressGrantResponse
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &consent); err != nil {
		t.Fatal(err)
	}
	return preview, consent.Grant
}

func TestTaskContextEgressValidatesSourceContentScopeAsSeparateCapability(t *testing.T) {
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	newSession := func(contextScope, toolScope []string) agents.Session {
		return agents.Session{
			ID: "synthetic-task-scope", WakeID: "wake:synthetic-task-scope", EventID: "event:synthetic-task-scope", AgentID: "agent:synthetic",
			State: agents.StatePaused, ContextScope: contextScope, ToolScope: toolScope,
			Grant:     agents.Grant{ContextScope: append([]string(nil), contextScope...), ToolScope: append([]string(nil), toolScope...), State: agents.GrantRevoked, RevokedAt: &now},
			CreatedAt: now, UpdatedAt: now,
		}
	}
	for _, testCase := range []struct {
		name         string
		contextScope []string
		toolScope    []string
		wantValid    bool
	}{
		{
			name:         "metadata-only scope remains valid",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeEventMetadata},
			toolScope:    []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead},
			wantValid:    true,
		},
		{
			name:         "source-content read is a separately paired scope",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeSourceContent},
			toolScope:    []string{agents.ToolWakeStatusRead, agents.ToolSourceContentRead},
			wantValid:    true,
		},
		{
			name:         "metadata and source content remain separately paired together",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeEventMetadata, agents.ScopeSourceContent},
			toolScope:    []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead, agents.ToolSourceContentRead},
			wantValid:    true,
		},
		{
			name:         "source content context without read tool grants no source tool",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeSourceContent},
			toolScope:    []string{agents.ToolWakeStatusRead},
			wantValid:    true,
		},
		{
			name:         "source tool cannot borrow event metadata scope",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeEventMetadata},
			toolScope:    []string{agents.ToolWakeStatusRead, agents.ToolEventMetadataRead, agents.ToolSourceContentRead},
			wantValid:    false,
		},
		{
			name:         "source tool does not replace wake status requirement",
			contextScope: []string{agents.ScopeWakeReference, agents.ScopeSourceContent},
			toolScope:    []string{agents.ToolSourceContentRead},
			wantValid:    false,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			session := newSession(testCase.contextScope, testCase.toolScope)
			if got := validTaskContextSessionScopes(session); got != testCase.wantValid {
				t.Fatalf("validTaskContextSessionScopes() = %t, want %t for scopes %v / %v", got, testCase.wantValid, testCase.contextScope, testCase.toolScope)
			}
		})
	}
}

func TestTaskContextEgressExpiryDuringMetadataScanBlocksInference(t *testing.T) {
	server, mux, models, _ := newTaskContextEgressTestServer(t)
	defer server.Close()

	now := time.Date(2026, time.November, 6, 18, 0, 0, 0, time.UTC)
	grants := authority.NewLocalModelGrantStoreWithClock(func() time.Time { return now })
	server.api.grants = grants

	source, err := server.api.evidence.Import([]byte("[SYNTHETIC] Consent may expire while model metadata is checked."), "task.txt", "text/plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	request := taskContextEgressRequest{TaskID: "synthetic-task-expiry-during-scan", SourceIDs: []string{source.ID}, ModelName: "qwen3:1.7b", ModelDigest: strings.Repeat("a", 64)}
	session := server.seedSession(t, request.TaskID, agents.StateRunning)
	request.TaskID, request.SessionGrantID = session.ID, session.Grant.ID
	preview, grant := prepareTaskContextEgressInference(t, mux, request)
	scanCallsBeforeInference := models.scanCalls

	inferenceRequest := taskContextEgressInferenceRequest{
		taskContextEgressGrantRequest: taskContextEgressGrantRequest{
			taskContextEgressRequest: request, PacketSHA256: preview.Packet.PayloadSHA256,
			DestinationURL: preview.DestinationURL, ConfirmExactPreview: true,
		},
		GrantID: grant.ID, ConfirmInference: true,
	}
	models.onScan = func() {
		models.onScan = nil
		now = grant.ExpiresAt
	}
	response := taskContextEgressCall(t, mux, http.MethodPost, "/api/v1/context/tasks/egress/inference", inferenceRequest)
	var failure taskContextEgressInferenceFailure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	stored, active := grants.Active(grant.ID)
	if response.Code != http.StatusGone || failure.Code != "grant_expired" || failure.GrantID != grant.ID ||
		failure.GrantStatus != "expired" || failure.GrantConsumed || failure.InferenceStarted ||
		failure.ContextDelivery != "not_started" || failure.ResultRetained ||
		stored.Status != "expired" || active || models.scanCalls <= scanCallsBeforeInference || models.proposeCalls != 0 {
		t.Fatalf("inference after consent expiry during metadata scan = %d %+v scans=%d calls=%d grant=%+v active=%v; want expired/no call/no retained result", response.Code, failure, models.scanCalls, models.proposeCalls, stored, active)
	}
}
