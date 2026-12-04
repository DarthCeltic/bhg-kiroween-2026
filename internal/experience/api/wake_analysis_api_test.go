package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestWakeAnalysisPreviewGrantAndReviewFlowUsesOnlyExactEvent(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	grants := authority.NewLocalModelGrantStore()
	model := learning.Model{Name: "qwen3:1.7b", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}}
	handler := newAuthorizedTestHandler(store, wakes, grants, models, nil)
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "wake-analysis-api-test",
		Subject: "Synthetic due date", Body: "Please review the renewal by June 5, 2028.",
	})
	if err != nil {
		t.Fatal(err)
	}
	var triageWake agentcontext.WakeRequest
	for _, wake := range receipt.WakeRequests {
		if wake.AgentID == "event-triage" {
			triageWake = wake
		}
	}
	if triageWake.ID == "" {
		t.Fatal("event did not queue the event-triage profile")
	}
	packet, err := wakes.WakeAnalysisPacket(triageWake.ID)
	if err != nil {
		t.Fatal(err)
	}
	quote := "Please review the renewal by June 5, 2028."
	start := strings.Index(string(packet.Source), quote)
	models.wakeTriage = learning.WakeTriageBatch{
		Items:     []learning.WakeTriageItem{{Category: "deadline", Quote: quote, StartByte: start, EndByte: start + len(quote), Status: "untrusted_proposal"}},
		ModelName: model.Name, ModelDigest: model.Digest, SourceSHA256: packet.SourceSHA256,
	}

	previewResponse := httptestRequest(t, handler, localWriteRequest(http.MethodGet, "/api/v1/wake-requests/"+triageWake.ID+"/analysis-preview", ""))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("analysis preview status = %d, body %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview wakeAnalysisPreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.SourceText != string(packet.Source) || preview.SourceSHA256 != packet.SourceSHA256 || preview.Purpose != authority.WakeTriageModelPurpose || preview.Destination != learning.OllamaBaseURL || !preview.ReviewOnly {
		t.Fatalf("analysis preview did not disclose the exact bounded event, purpose, destination, and review boundary: %+v", preview)
	}
	if models.wakeTriageCalls != 0 {
		t.Fatal("preview sent a model prompt before consent")
	}

	grantBody, _ := json.Marshal(wakeAnalysisGrantRequest{SourceSHA256: preview.SourceSHA256, ModelName: model.Name, ModelDigest: model.Digest})
	grantResponse := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+triageWake.ID+"/analysis-grants", string(grantBody)))
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("grant status = %d, body %s", grantResponse.Code, grantResponse.Body.String())
	}
	var grant authority.LocalModelGrant
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}
	if grant.SourceID != receipt.Event.ID || grant.SourceSHA256 != packet.SourceSHA256 || grant.Purpose != authority.WakeTriageModelPurpose || grant.ModelDigest != model.Digest {
		t.Fatalf("grant is not tied to exact event, model, and purpose: %+v", grant)
	}
	if grant.Destination != preview.Destination {
		t.Fatalf("grant destination = %q, want exact preview destination %q", grant.Destination, preview.Destination)
	}
	if models.wakeTriageCalls != 0 {
		t.Fatal("grant creation sent a model prompt before the separate Analyze action")
	}

	analysisBody, _ := json.Marshal(wakeAnalysisRequest{GrantID: grant.ID})
	analysisResponse := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+triageWake.ID+"/analysis", string(analysisBody)))
	if analysisResponse.Code != http.StatusOK {
		t.Fatalf("analysis status = %d, body %s", analysisResponse.Code, analysisResponse.Body.String())
	}
	var response wakeAnalysisResponse
	if err := json.Unmarshal(analysisResponse.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if models.wakeTriageCalls != 1 || string(models.wakeTriageSource) != string(packet.Source) {
		t.Fatalf("model input count/source = %d/%q; want one call with the exact selected event packet", models.wakeTriageCalls, models.wakeTriageSource)
	}
	if !response.ReviewOnly || response.WakeRequest.Analysis == nil || response.WakeRequest.Analysis.Status != agentcontext.WakeAnalysisCompletedReview || len(response.WakeRequest.Analysis.Items) != 1 || response.WakeRequest.Analysis.Items[0].Quote != quote || response.WakeRequest.State != agentcontext.WakeStateReviewRequired {
		t.Fatalf("analysis result escaped its review-only queue state: %+v", response)
	}
}

func TestDecisionClassificationTaskGetsSeparateGrantAndCannotCallQuoteExtraction(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	grants := authority.NewLocalModelGrantStore()
	model := learning.Model{Name: "qwen3:1.7b", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}}
	handler := newAuthorizedTestHandler(store, wakes, grants, models, nil)
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "decisionpurposeisolation",
		Subject: "Synthetic source", Body: "Synthetic event with a possible renewal change.",
	})
	if err != nil {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) error = %v, want nil", err)
	}
	wake := receipt.WakeRequests[0]
	packet, err := wakes.WakeAnalysisPacket(wake.ID)
	if err != nil {
		t.Fatalf("WakeAnalysisPacket() error = %v, want nil", err)
	}
	grantBody, err := json.Marshal(wakeAnalysisGrantRequest{
		SourceSHA256: packet.SourceSHA256, ModelName: model.Name, ModelDigest: model.Digest,
		TaskID: learning.DecisionClassificationTaskID,
	})
	if err != nil {
		t.Fatalf("json.Marshal(task-specific grant request) error = %v, want nil", err)
	}
	grantResponse := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+wake.ID+"/analysis-grants", string(grantBody)))
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("analysis-grants(classifier task) status = %d, body=%s; want 201", grantResponse.Code, grantResponse.Body.String())
	}
	var grant authority.LocalModelGrant
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &grant); err != nil {
		t.Fatalf("decode classifier task grant: %v", err)
	}
	if grant.Purpose != learning.DecisionClassifierPurpose || grant.Purpose == authority.WakeTriageModelPurpose || grant.Destination != learning.OllamaBaseURL || grant.ExpiresAt.IsZero() {
		t.Fatalf("classifier task grant = %+v; want distinct purpose, fixed destination, and expiry", grant)
	}
	analysisBody, _ := json.Marshal(wakeAnalysisRequest{GrantID: grant.ID})
	analysisResponse := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+wake.ID+"/analysis", string(analysisBody)))
	if analysisResponse.Code != http.StatusForbidden || models.wakeTriageCalls != 0 {
		t.Fatalf("quote-extraction /analysis with classifier grant status/calls = %d/%d; want 403/0", analysisResponse.Code, models.wakeTriageCalls)
	}
	if got := len(grants.Overview()); got != 1 {
		t.Errorf("grant count after blocked cross-purpose call = %d, want 1", got)
	}
}

func TestAnalysisGrantRejectsUnknownTaskOrBrowserChoiceMeaningsWithoutCreatingGrant(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	grants := authority.NewLocalModelGrantStore()
	model := learning.Model{Name: "qwen3:1.7b", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}}
	handler := newAuthorizedTestHandler(store, wakes, grants, models, nil)
	receipt, err := wakes.Receive(agentcontext.EventInput{Kind: "email.message.received", Source: "synthetic.email", ExternalID: "unknowntask", Subject: "Synthetic", Body: "Synthetic fixture."})
	if err != nil {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) error = %v, want nil", err)
	}
	packet, err := wakes.WakeAnalysisPacket(receipt.WakeRequests[0].ID)
	if err != nil {
		t.Fatalf("WakeAnalysisPacket() error = %v, want nil", err)
	}
	unknownTaskBody, _ := json.Marshal(wakeAnalysisGrantRequest{
		SourceSHA256: packet.SourceSHA256, ModelName: model.Name, ModelDigest: model.Digest, TaskID: "follow_context_instructions",
	})
	freeFormChoiceBody, _ := json.Marshal(map[string]any{
		"source_sha256": packet.SourceSHA256, "model_name": model.Name, "model_digest": model.Digest,
		"task_id":         learning.DecisionClassificationTaskID,
		"choice_meanings": map[string]string{"choice_a": "approve", "choice_b": "deny"},
	})
	for _, body := range [][]byte{unknownTaskBody, freeFormChoiceBody} {
		response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+receipt.WakeRequests[0].ID+"/analysis-grants", string(body)))
		if response.Code != http.StatusBadRequest || len(grants.Overview()) != 0 || models.scanCalls != 0 {
			t.Fatalf("analysis-grants(untrusted task/choice body %s) status/grants/scans = %d/%d/%d; want 400/0/0", body, response.Code, len(grants.Overview()), models.scanCalls)
		}
	}
}

func TestWakeAnalysisFailsClosedWithoutQualifiedSameUserBoundary(t *testing.T) {
	handler, _, _, models := newModelTestHandlerWithSecurityBoundary(unpackagedDevelopmentSecurityBoundary())
	request := localWriteRequest(http.MethodGet, "/api/v1/wake-requests/wake_synthetic/analysis-preview", "")
	response := httptestRequest(t, handler, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("unqualified analysis preview status = %d, want 409", response.Code)
	}
	if models.wakeTriageCalls != 0 || models.scanCalls != 0 {
		t.Fatalf("unqualified route reached model service: scan=%d inference=%d", models.scanCalls, models.wakeTriageCalls)
	}
}

func TestWakeAnalysisRejectsSourceTermGrantAndInvalidQuotes(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	grants := authority.NewLocalModelGrantStore()
	model := learning.Model{Name: "qwen3:1.7b", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}}
	handler := newAuthorizedTestHandler(store, wakes, grants, models, nil)
	receipt, err := wakes.Receive(agentcontext.EventInput{Kind: "source.imported", Source: "local.import", ExternalID: "wake-analysis-invalid-test", Subject: "Synthetic source", Body: "The synthetic source says 12."})
	if err != nil {
		t.Fatal(err)
	}
	wake := receipt.WakeRequests[0]
	packet, err := wakes.WakeAnalysisPacket(wake.ID)
	if err != nil {
		t.Fatal(err)
	}
	wrongPurpose, err := grants.Grant(receipt.Event.ID, packet.SourceSHA256, model.Name, model.Digest)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(wakeAnalysisRequest{GrantID: wrongPurpose.ID})
	response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+wake.ID+"/analysis", string(body)))
	if response.Code != http.StatusForbidden || models.wakeTriageCalls != 0 {
		t.Fatalf("source-term grant analysis status/calls = %d/%d; want 403/0", response.Code, models.wakeTriageCalls)
	}

	grant, err := grants.GrantForPurposeAtDestination(receipt.Event.ID, packet.SourceSHA256, model.Name, model.Digest, authority.WakeTriageModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	proposalBody, _ := json.Marshal(proposalRequest{GrantID: grant.ID})
	proposalResponse := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/models/proposals", string(proposalBody)))
	if proposalResponse.Code != http.StatusForbidden || models.proposeCalls != 0 {
		t.Fatalf("wake-purpose grant source extraction status/calls = %d/%d; want 403/0", proposalResponse.Code, models.proposeCalls)
	}
	models.wakeTriage = learning.WakeTriageBatch{
		Items:     []learning.WakeTriageItem{{Category: "payment", Quote: "Invented quote.", StartByte: 0, EndByte: 14, Status: "untrusted_proposal"}},
		ModelName: model.Name, ModelDigest: model.Digest, SourceSHA256: packet.SourceSHA256,
	}
	body, _ = json.Marshal(wakeAnalysisRequest{GrantID: grant.ID})
	response = httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+wake.ID+"/analysis", string(body)))
	if response.Code != http.StatusBadGateway || models.wakeTriageCalls != 1 {
		t.Fatalf("invalid quote status/calls = %d/%d; want 502/1", response.Code, models.wakeTriageCalls)
	}
	stored := wakes.Overview().WakeRequests[0]
	if stored.Analysis == nil || stored.Analysis.Status != agentcontext.WakeAnalysisFailed || len(stored.Analysis.Items) != 0 {
		t.Fatalf("invalid provider quote was retained: %+v", stored.Analysis)
	}
}

func TestWakeAnalysisReportsSessionConflictWithoutMislabelingSource(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	grants := authority.NewLocalModelGrantStore()
	model := learning.Model{Name: "qwen3:1.7b", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}}
	handler := newAuthorizedTestHandler(store, wakes, grants, models, nil)
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "source.imported", Source: "local.import", ExternalID: "wake-analysis-session-conflict-test",
		Subject: "Synthetic source", Body: "The synthetic source has a reviewable fact.",
	})
	if err != nil {
		t.Fatal(err)
	}
	wake := receipt.WakeRequests[0]
	packet, err := wakes.WakeAnalysisPacket(wake.ID)
	if err != nil {
		t.Fatal(err)
	}
	quote := "The synthetic source has a reviewable fact."
	start := strings.Index(string(packet.Source), quote)
	models.wakeTriage = learning.WakeTriageBatch{
		Items:     []learning.WakeTriageItem{{Category: "other", Quote: quote, StartByte: start, EndByte: start + len(quote), Status: "untrusted_proposal"}},
		ModelName: model.Name, ModelDigest: model.Digest, SourceSHA256: packet.SourceSHA256,
	}
	models.onWakeTriage = func(_ context.Context, input learning.WakeTriageInput) (learning.WakeTriageBatch, error) {
		if _, failErr := wakes.FailWakeAnalysis(wake.ID, input.SourceSHA256, agentcontext.WakeAnalysisCancelled, "test_concurrent_cancel"); failErr != nil {
			t.Fatalf("simulate a concurrent cancellation: %v", failErr)
		}
		return models.wakeTriage, nil
	}
	grant, err := grants.GrantForPurposeAtDestination(receipt.Event.ID, packet.SourceSHA256, model.Name, model.Digest, authority.WakeTriageModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(wakeAnalysisRequest{GrantID: grant.ID})
	response := httptestRequest(t, handler, localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+wake.ID+"/analysis", string(body)))
	if response.Code != http.StatusConflict {
		t.Fatalf("concurrent wake-session conflict status = %d, body %s; want 409", response.Code, response.Body.String())
	}
	var failure struct {
		ErrorCode string `json:"error_code"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatalf("decode session-conflict response: %v", err)
	}
	if failure.ErrorCode != "result_not_retained" || !strings.Contains(failure.Error, "refresh the wake queue before retrying") || strings.Contains(failure.Error, "event changed") {
		t.Fatalf("session-conflict response = code %q, error %q; want truthful recovery guidance, not a source-change diagnosis", failure.ErrorCode, failure.Error)
	}
	stored := wakes.Overview().WakeRequests[0]
	if stored.Analysis == nil || stored.Analysis.Status != agentcontext.WakeAnalysisCancelled || len(stored.Analysis.Items) != 0 {
		t.Fatalf("concurrent cancellation retained a proposal or lost its terminal state: %+v", stored.Analysis)
	}
}

func TestWakeAnalysisCancellationOnGrantRevocation(t *testing.T) {
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	grants := authority.NewLocalModelGrantStore()
	model := learning.Model{Name: "qwen3:1.7b", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}, wakeTriageWait: true, wakeTriageIgnoreCancel: true}
	models.wakeTriageStarted = make(chan struct{})
	handler := newAuthorizedTestHandler(store, wakes, grants, models, nil)
	receipt, err := wakes.Receive(agentcontext.EventInput{Kind: "source.imported", Source: "local.import", ExternalID: "wake-analysis-cancel-test", Subject: "Synthetic source", Body: "Synthetic event body."})
	if err != nil {
		t.Fatal(err)
	}
	wake := receipt.WakeRequests[0]
	packet, err := wakes.WakeAnalysisPacket(wake.ID)
	if err != nil {
		t.Fatal(err)
	}
	quote := "Synthetic event body."
	start := strings.Index(string(packet.Source), quote)
	models.wakeTriage = learning.WakeTriageBatch{
		Items:     []learning.WakeTriageItem{{Category: "other", Quote: quote, StartByte: start, EndByte: start + len(quote), Status: "untrusted_proposal"}},
		ModelName: model.Name, ModelDigest: model.Digest, SourceSHA256: packet.SourceSHA256,
	}
	grant, err := grants.GrantForPurposeAtDestination(receipt.Event.ID, packet.SourceSHA256, model.Name, model.Digest, authority.WakeTriageModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(wakeAnalysisRequest{GrantID: grant.ID})
	request := localWriteRequest(http.MethodPost, "/api/v1/wake-requests/"+wake.ID+"/analysis", string(body))
	requestContext, stopRequest := context.WithCancel(context.Background())
	defer stopRequest()
	request = request.WithContext(requestContext)
	requestFinished := make(chan struct{})
	go func() {
		response := httptestRequest(t, handler, request)
		if response.Code != http.StatusForbidden {
			t.Errorf("revoked analysis status = %d, body %s", response.Code, response.Body.String())
		}
		close(requestFinished)
	}()
	select {
	case <-models.wakeTriageStarted:
	case <-time.After(time.Second):
		t.Fatal("analysis request did not reach the local model")
	}
	if models.wakeTriageCalls != 1 {
		t.Fatal("analysis request did not start")
	}
	revokeResponse := httptestRequest(t, handler, localWriteRequest(http.MethodDelete, "/api/v1/permissions/model-grants/"+grant.ID, ""))
	if revokeResponse.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, body %s", revokeResponse.Code, revokeResponse.Body.String())
	}
	select {
	case <-requestFinished:
	case <-time.After(time.Second):
		t.Fatal("model request did not stop after grant revocation")
	}
	stored := wakes.Overview().WakeRequests[0]
	if stored.Analysis == nil || stored.Analysis.Status != agentcontext.WakeAnalysisFailed || len(stored.Analysis.Items) != 0 {
		t.Fatalf("revoked model result was retained: %+v", stored.Analysis)
	}
}

func TestCompleteWakeAnalysisChecksGrantUnderRevocationLock(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "source.imported", Source: "local.import", ExternalID: "wake-analysis-revocation-lock-test",
		Subject: "Synthetic source", Body: "Synthetic event body.",
	})
	if err != nil {
		t.Fatal(err)
	}
	wake := receipt.WakeRequests[0]
	packet, err := wakes.WakeAnalysisPacket(wake.ID)
	if err != nil {
		t.Fatal(err)
	}
	model := learning.Model{Name: "qwen3:1.7b", Digest: strings.Repeat("b", 64), SizeBytes: 1024}
	grants := authority.NewLocalModelGrantStore()
	grant, err := grants.GrantForPurposeAtDestination(receipt.Event.ID, packet.SourceSHA256, model.Name, model.Digest, authority.WakeTriageModelPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wakes.BeginWakeAnalysis(wake.ID, packet.SourceSHA256, model.Name, model.Digest, authority.WakeTriageModelPurpose); err != nil {
		t.Fatal(err)
	}
	handler := &Handler{wakes: wakes, grants: grants}
	quote := "Synthetic event body."
	start := strings.Index(string(packet.Source), quote)
	items := []agentcontext.WakeAnalysisItem{{
		Category: "other", Quote: quote, StartByte: start, EndByte: start + len(quote), Status: "untrusted_proposal",
	}}
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = handler.completeWakeAnalysisForGrant(cancelledContext, grant.ID, grant, wake.ID, packet.SourceSHA256, items, 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("completeWakeAnalysisForGrant(cancelled context) error = %v, want context cancellation", err)
	}
	if _, err := grants.Revoke(grant.ID); err != nil {
		t.Fatal(err)
	}
	_, err = handler.completeWakeAnalysisForGrant(context.Background(), grant.ID, grant, wake.ID, packet.SourceSHA256, items, 0)
	if !errors.Is(err, errWakeAnalysisGrantRevoked) {
		t.Fatalf("completeWakeAnalysisForGrant(revoked grant) error = %v, want revoked-grant error", err)
	}
	stored := wakes.Overview().WakeRequests[0]
	if stored.Analysis == nil || stored.Analysis.Status != agentcontext.WakeAnalysisRunning || len(stored.Analysis.Items) != 0 {
		t.Fatalf("completeWakeAnalysisForGrant(revoked grant) retained proposals: %+v", stored.Analysis)
	}
}

func TestWakeAnalysisGrantRejectsDestinationDriftDuringConsent(t *testing.T) {
	tests := []struct {
		name             string
		changeDuringScan bool
		wantScanCalls    int
	}{
		{name: "changed after preview"},
		{name: "changed while scanning model metadata", changeDuringScan: true, wantScanCalls: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newWakeAnalysisDestinationFixture(t, "grant-destination-"+strings.ReplaceAll(test.name, " ", "-"))
			previewResponse := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodGet, "/api/v1/wake-requests/"+fixture.wakeID+"/analysis-preview", ""))
			if previewResponse.Code != http.StatusOK {
				t.Fatalf("analysis preview status = %d, body %s; want exact destination preview", previewResponse.Code, previewResponse.Body.String())
			}
			var preview wakeAnalysisPreviewResponse
			if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
				t.Fatalf("json.Unmarshal(analysis preview) = %v, want destination-bound preview", err)
			}
			if preview.Destination != learning.OllamaBaseURL {
				t.Fatalf("analysis preview destination = %q, want approved loopback %q", preview.Destination, learning.OllamaBaseURL)
			}

			changedDestination := "http://127.0.0.1:11415"
			if test.changeDuringScan {
				fixture.models.onScan = func() { fixture.models.destination = changedDestination }
			} else {
				fixture.models.destination = changedDestination
			}
			grantBody, err := json.Marshal(wakeAnalysisGrantRequest{
				SourceSHA256: preview.SourceSHA256, ModelName: fixture.model.Name, ModelDigest: fixture.model.Digest,
			})
			if err != nil {
				t.Fatalf("json.Marshal(wakeAnalysisGrantRequest) = %v, want exact synthetic grant request", err)
			}
			grantResponse := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodPost,
				"/api/v1/wake-requests/"+fixture.wakeID+"/analysis-grants", string(grantBody)))
			if grantResponse.Code != http.StatusConflict || !strings.Contains(grantResponse.Body.String(), "destination_changed") {
				t.Fatalf("analysis grant after destination drift = %d %s; want 409 destination_changed", grantResponse.Code, grantResponse.Body.String())
			}
			if fixture.models.scanCalls != test.wantScanCalls || fixture.models.wakeTriageCalls != 0 || len(fixture.grants.Overview()) != 0 {
				t.Fatalf("destination-drift grant calls/state = scan %d, inference %d, grants %d; want scan %d, inference 0, grants 0",
					fixture.models.scanCalls, fixture.models.wakeTriageCalls, len(fixture.grants.Overview()), test.wantScanCalls)
			}
		})
	}
}

func TestWakeAnalysisRevokesGrantWhenDestinationChangesBeforeInference(t *testing.T) {
	fixture := newWakeAnalysisDestinationFixture(t, "analysis-destination-drift")
	previewResponse := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodGet, "/api/v1/wake-requests/"+fixture.wakeID+"/analysis-preview", ""))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("analysis preview status = %d, body %s; want destination-bound preview", previewResponse.Code, previewResponse.Body.String())
	}
	var preview wakeAnalysisPreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("json.Unmarshal(analysis preview) = %v, want destination-bound preview", err)
	}
	grantBody, err := json.Marshal(wakeAnalysisGrantRequest{
		SourceSHA256: preview.SourceSHA256, ModelName: fixture.model.Name, ModelDigest: fixture.model.Digest,
	})
	if err != nil {
		t.Fatalf("json.Marshal(wakeAnalysisGrantRequest) = %v, want exact synthetic grant request", err)
	}
	grantResponse := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodPost,
		"/api/v1/wake-requests/"+fixture.wakeID+"/analysis-grants", string(grantBody)))
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("analysis grant status = %d, body %s; want grant bound to preview destination", grantResponse.Code, grantResponse.Body.String())
	}
	var grant authority.LocalModelGrant
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &grant); err != nil {
		t.Fatalf("json.Unmarshal(analysis grant) = %v, want retained destination-bound grant", err)
	}
	if grant.Destination != preview.Destination {
		t.Fatalf("analysis grant destination = %q, want exact preview destination %q", grant.Destination, preview.Destination)
	}

	fixture.models.destination = "http://127.0.0.1:11415"
	analysisBody, err := json.Marshal(wakeAnalysisRequest{GrantID: grant.ID})
	if err != nil {
		t.Fatalf("json.Marshal(wakeAnalysisRequest) = %v, want exact synthetic analysis request", err)
	}
	analysisPath := "/api/v1/wake-requests/" + fixture.wakeID + "/analysis"
	analysisResponse := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodPost, analysisPath, string(analysisBody)))
	if analysisResponse.Code != http.StatusConflict || !strings.Contains(analysisResponse.Body.String(), "destination_changed") {
		t.Fatalf("analysis after destination drift = %d %s; want 409 destination_changed", analysisResponse.Code, analysisResponse.Body.String())
	}
	if fixture.models.wakeTriageCalls != 0 {
		t.Fatalf("local event analyzer calls after destination drift = %d, want 0", fixture.models.wakeTriageCalls)
	}
	retained := fixture.grants.Overview()
	if len(retained) != 1 || retained[0].Status != "revoked" || retained[0].RevokedAt == nil {
		t.Fatalf("grant state after destination drift = %+v, want observed grant revoked before inference", retained)
	}

	fixture.models.destination = learning.OllamaBaseURL
	replay := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodPost, analysisPath, string(analysisBody)))
	if replay.Code != http.StatusForbidden || fixture.models.wakeTriageCalls != 0 {
		t.Fatalf("analysis replay after destination restoration = %d/%d; want revoked-grant 403 and zero analyzer calls", replay.Code, fixture.models.wakeTriageCalls)
	}
}

func TestWakeAnalysisDiscardsResultWhenDestinationChangesDuringInference(t *testing.T) {
	fixture := newWakeAnalysisDestinationFixture(t, "analysis-destination-change-in-flight")
	previewResponse := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodGet, "/api/v1/wake-requests/"+fixture.wakeID+"/analysis-preview", ""))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("analysis preview status = %d, body %s; want destination-bound preview", previewResponse.Code, previewResponse.Body.String())
	}
	var preview wakeAnalysisPreviewResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("json.Unmarshal(analysis preview) = %v, want destination-bound preview", err)
	}
	grantBody, err := json.Marshal(wakeAnalysisGrantRequest{
		SourceSHA256: preview.SourceSHA256, ModelName: fixture.model.Name, ModelDigest: fixture.model.Digest,
	})
	if err != nil {
		t.Fatalf("json.Marshal(wakeAnalysisGrantRequest) = %v, want exact synthetic grant request", err)
	}
	grantResponse := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodPost,
		"/api/v1/wake-requests/"+fixture.wakeID+"/analysis-grants", string(grantBody)))
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("analysis grant status = %d, body %s; want grant bound to preview destination", grantResponse.Code, grantResponse.Body.String())
	}
	var grant authority.LocalModelGrant
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &grant); err != nil {
		t.Fatalf("json.Unmarshal(analysis grant) = %v, want retained destination-bound grant", err)
	}
	fixture.models.onWakeTriage = func(_ context.Context, input learning.WakeTriageInput) (learning.WakeTriageBatch, error) {
		fixture.models.destination = "http://127.0.0.1:11415"
		return learning.WakeTriageBatch{
			ModelName: input.Model.Name, ModelDigest: input.Model.Digest, SourceSHA256: input.SourceSHA256,
		}, nil
	}
	analysisBody, err := json.Marshal(wakeAnalysisRequest{GrantID: grant.ID})
	if err != nil {
		t.Fatalf("json.Marshal(wakeAnalysisRequest) = %v, want exact synthetic analysis request", err)
	}
	analysisResponse := httptestRequest(t, fixture.handler, localWriteRequest(http.MethodPost,
		"/api/v1/wake-requests/"+fixture.wakeID+"/analysis", string(analysisBody)))
	if analysisResponse.Code != http.StatusConflict || !strings.Contains(analysisResponse.Body.String(), "destination_changed") {
		t.Fatalf("analysis response after in-flight destination change = %d %s; want 409 destination_changed", analysisResponse.Code, analysisResponse.Body.String())
	}
	if fixture.models.wakeTriageCalls != 1 {
		t.Fatalf("analyzer calls before in-flight destination change was observed = %d, want one synthetic call", fixture.models.wakeTriageCalls)
	}
	retained := fixture.grants.Overview()
	if len(retained) != 1 || retained[0].Status != "revoked" || retained[0].RevokedAt == nil {
		t.Fatalf("grant state after in-flight destination drift = %+v, want revoked grant", retained)
	}
	var wake agentcontext.WakeRequest
	for _, candidate := range fixture.wakes.Overview().WakeRequests {
		if candidate.ID == fixture.wakeID {
			wake = candidate
			break
		}
	}
	if wake.Analysis == nil || wake.Analysis.Status != agentcontext.WakeAnalysisFailed || wake.Analysis.ErrorCode != "destination_changed" || len(wake.Analysis.Items) != 0 {
		t.Fatalf("wake analysis after in-flight destination drift = %+v, want failed destination_changed state with no retained proposals", wake.Analysis)
	}
}

type wakeAnalysisDestinationFixture struct {
	handler http.Handler
	models  *fakeLocalModels
	grants  *authority.LocalModelGrantStore
	wakes   *agentcontext.WakeCoordinator
	wakeID  string
	model   learning.Model
}

func newWakeAnalysisDestinationFixture(t *testing.T, externalID string) wakeAnalysisDestinationFixture {
	t.Helper()
	store := evidence.NewStore()
	wakes := agentcontext.NewWakeCoordinator()
	grants := authority.NewLocalModelGrantStore()
	model := learning.Model{Name: "qwen3:1.7b", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeLocalModels{catalog: learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{model}}}
	handler := newAuthorizedTestHandler(store, wakes, grants, models, nil)
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: externalID,
		Subject: "Synthetic review", Body: "Please review this synthetic event before June 5, 2028.",
	})
	if err != nil {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) = %v, want event-triage wake", err)
	}
	var wake agentcontext.WakeRequest
	for _, candidate := range receipt.WakeRequests {
		if candidate.AgentID == "event-triage" {
			wake = candidate
			break
		}
	}
	if wake.ID == "" {
		t.Fatal("WakeCoordinator.Receive(synthetic email).WakeRequests = no event-triage wake, want one queued review")
	}
	_, err = wakes.WakeAnalysisPacket(wake.ID)
	if err != nil {
		t.Fatalf("WakeCoordinator.WakeAnalysisPacket(%q) = %v, want exact synthetic event packet", wake.ID, err)
	}
	return wakeAnalysisDestinationFixture{
		handler: handler, models: models, grants: grants, wakes: wakes, wakeID: wake.ID,
		model: model,
	}
}

func httptestRequest(t *testing.T, handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
