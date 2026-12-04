package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestSyntheticSourceToReceiptWorkflowFailsClosedWithoutBoundSandboxAccount(t *testing.T) {
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(synthetic workflow): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	// The existing API test authorizer supplies synthetic request authorization
	// so this test reaches the protected handlers. It is not OS owner-verification
	// or installed-product acceptance evidence.
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, ledger, execution.NewPayPalSandboxIdentityLinker(ledger), nil,
		"127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)

	contractText := "Synthetic agreement: hourly rate is USD 75.25 per hour."
	contract := importWorkflowSource(t, handler, "synthetic-agreement.txt", "project-alpha", "agreement-alpha", contractText)
	contractSpan := createWorkflowSpan(t, handler, contract.ID, len(contractText))
	initialAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: contractSpan.ID, ProjectID: "project-alpha", AgreementID: "agreement-alpha",
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	projectScopeAssertion := createWorkflowScopeAssertion(t, handler, "project-alpha", "", "Project classification scope")
	otherAgreementScopeAssertion := createWorkflowScopeAssertion(t, handler, "project-alpha", "agreement-other", "Other agreement classification scope")
	for _, assertion := range []evidence.Assertion{projectScopeAssertion, otherAgreementScopeAssertion} {
		if imported := syncWorkflowSource(t, handler, assertion.SourceID, "extracted"); imported.Source.SourceID != assertion.SourceID || imported.AssertionVersionsLinked != 1 {
			t.Fatalf("sync classification assertion source %q = %+v; want one exact linked accepted assertion", assertion.SourceID, imported)
		}
	}

	if got := syncWorkflowSource(t, handler, contract.ID, "extracted"); got.Source.SourceID != contract.ID || got.AssertionVersionsLinked != 1 {
		t.Fatalf("POST /api/v1/execution/source-frontier/import(contract) = %+v, want the exact source and rate assertion linked", got)
	}

	pendingText := "Synthetic attachment awaiting extraction."
	pending := importWorkflowSource(t, handler, "synthetic-pending.txt", "", "", pendingText)
	pendingImport := syncWorkflowSource(t, handler, pending.ID, "pending")
	if pendingImport.Source.SourceID != pending.ID || pendingImport.Source.ExtractionState != "pending" || !pendingImport.Source.SessionImported {
		t.Fatalf("POST /api/v1/execution/source-frontier/import(pending) = %+v, want same synthetic source ID and pending state", pendingImport)
	}

	draft := validPreviewRequest(initialAssertion)
	draft.OperationID = ""
	initialPreview := previewWorkflowDraft(t, handler, draft)
	if initialPreview.ExecutionTarget.Location != "current-host" || initialPreview.ExecutionTarget.Status != "preview-only" ||
		!initialPreview.ExecutionTarget.OwnerPresenceRequired || initialPreview.ExecutionTarget.PairedDeviceApproval != "not-available" ||
		initialPreview.ExecutionTarget.RemoteExecution != "not-available" {
		t.Fatalf("draft execution target = %+v, want explicit local preview with owner presence and no remote capability", initialPreview.ExecutionTarget)
	}
	if initialPreview.SourceFrontierStatus != "checked" || len(initialPreview.BlockingSources) != 1 ||
		initialPreview.BlockingSources[0].SourceID != pending.ID || initialPreview.CanApprove {
		t.Fatalf("POST /api/v1/execution/drafts/preview(unscoped pending source) = frontier %q, blockers %+v, can_approve %t; want exact blocker and no approval", initialPreview.SourceFrontierStatus, initialPreview.BlockingSources, initialPreview.CanApprove)
	}
	draft.OperationID = initialPreview.Preview.CandidateOperationID

	classifyWorkflowSource(t, handler, pending.ID, projectScopeAssertion)
	projectPreview := previewWorkflowDraft(t, handler, draft)
	if len(projectPreview.BlockingSources) != 1 || projectPreview.BlockingSources[0].SourceID != pending.ID {
		t.Fatalf("preview after project-only classification = %+v, want matching pending source to remain blocking", projectPreview.BlockingSources)
	}
	classifyWorkflowSource(t, handler, pending.ID, otherAgreementScopeAssertion)
	classified, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil || len(classified.Sources) != 1 || classified.Sources[0].SourceID != pending.ID ||
		classified.Sources[0].ExtractionState != "pending" || classified.Sources[0].ClassificationVersion != 2 {
		t.Fatalf("execution.Ledger.ListUnresolvedSourceFrontier(after classification) = %+v, %v; want unrelated source still pending at classification v2", classified, err)
	}
	classifiedPreview := previewWorkflowDraft(t, handler, draft)
	if classifiedPreview.Preview.CandidateOperationID != initialPreview.Preview.CandidateOperationID ||
		classifiedPreview.Preview.PayloadSHA256 != initialPreview.Preview.PayloadSHA256 ||
		classifiedPreview.SourceFrontierStatus != "checked" || len(classifiedPreview.BlockingSources) != 0 {
		t.Fatalf("same-candidate preview after exact scope narrowing = %s/%s frontier=%q blockers=%+v; want stable payload and no unrelated blocker", classifiedPreview.Preview.CandidateOperationID, classifiedPreview.Preview.PayloadSHA256, classifiedPreview.SourceFrontierStatus, classifiedPreview.BlockingSources)
	}

	amendmentText := "Synthetic amendment: hourly rate is USD 90.00 per hour."
	amendment := importWorkflowSource(t, handler, "synthetic-amendment.txt", "project-alpha", "agreement-alpha", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendment.ID, len(amendmentText))
	successorAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-alpha", AgreementID: "agreement-alpha",
		Predicate: "Hourly rate", Value: "USD 90.00 per hour", ValidFrom: "2026-10-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: initialAssertion.ID,
	})
	if got := syncWorkflowSource(t, handler, amendment.ID, "extracted"); got.AssertionVersionsLinked != 1 || got.Source.SourceID != amendment.ID {
		t.Fatalf("POST /api/v1/execution/source-frontier/import(amendment) = %+v, want amendment source and accepted successor linked", got)
	}

	staleDraft := draft
	staleDraft.InvoiceDate = "2026-11-15"
	stale := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/preview", mustMarshalWorkflowJSON(t, staleDraft))
	if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "no longer matches") {
		t.Fatalf("POST /api/v1/execution/drafts/preview(superseded assertion) = %d %s, want 409 stale-evidence refusal", stale.Code, stale.Body.String())
	}

	updatedDraft := validPreviewRequest(successorAssertion)
	updatedDraft.InvoiceDate = "2026-11-15"
	updatedDraft.Items[0].UnitAmount = "90.00"
	updatedPreview := previewWorkflowDraft(t, handler, updatedDraft)
	if updatedPreview.Preview.CandidateOperationID == "" || updatedPreview.Preview.PayloadSHA256 == "" ||
		updatedPreview.CanApprove || !strings.Contains(strings.Join(updatedPreview.Blockers, "\n"), "No approval or PayPal request is created") {
		t.Fatalf("POST /api/v1/execution/drafts/preview(successor) = candidate %q digest %q can_approve=%t blockers=%v; want exact preview kept behind trusted approval gate", updatedPreview.Preview.CandidateOperationID, updatedPreview.Preview.PayloadSHA256, updatedPreview.CanApprove, updatedPreview.Blockers)
	}
	updatedDraft.OperationID = updatedPreview.Preview.CandidateOperationID
	updatedDraft.Items[0].Evidence = []draftPreviewEvidenceRef{{AssertionID: successorAssertion.ID, Version: successorAssertion.Version}}
	updatedDraft.Evidence = []draftPreviewEvidenceRef{{AssertionID: successorAssertion.ID, Version: successorAssertion.Version}}
	if updatedPreview.Preview.PayloadSHA256 == initialPreview.Preview.PayloadSHA256 {
		t.Fatalf("updated draft payload digest = %q, want amendment-bound payload to differ from superseded preview %q", updatedPreview.Preview.PayloadSHA256, initialPreview.Preview.PayloadSHA256)
	}

	reservation := invoiceDraftReservationRequest{
		Draft: updatedDraft, ExpectedPayloadSHA256: updatedPreview.Preview.PayloadSHA256, ExpectedAccountReference: updatedPreview.Preview.AccountReference, ExpectedEvidenceSHA256: updatedPreview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	var reserveError struct {
		Error     string `json:"error"`
		ErrorCode string `json:"error_code"`
	}
	if reserveResponse.Code != http.StatusConflict || json.Unmarshal(reserveResponse.Body.Bytes(), &reserveError) != nil ||
		!strings.Contains(reserveError.Error, "Sandbox account is unavailable or changed since preview") ||
		!strings.Contains(reserveError.Error, "link and review the intended account again") {
		t.Fatalf("POST /api/v1/execution/drafts/reserve(exact synthetic preview) = %d code=%q error=%q; want fail-closed account-binding refresh before reservation", reserveResponse.Code, reserveError.ErrorCode, reserveError.Error)
	}

	readinessResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/gates", "")
	if readinessResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/execution/gates = %d %s, want 200 readiness view", readinessResponse.Code, readinessResponse.Body.String())
	}
	var readiness execution.DispatchReadiness
	if err := json.Unmarshal(readinessResponse.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode GET /api/v1/execution/gates response: %v", err)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected || len(readiness.Gates) != 6 {
		t.Fatalf("GET /api/v1/execution/gates = writes=%t trusted_evaluators=%t gates=%d; want dispatch closed and six gates unqualified", readiness.ProviderWritesEnabled, readiness.TrustedEvaluatorsConnected, len(readiness.Gates))
	}
	for _, gate := range readiness.Gates {
		if gate.Status == "qualified" {
			t.Errorf("GET /api/v1/execution/gates gate %q status = qualified; want all gates unqualified in this synthetic-only test", gate.Code)
		}
	}

	activity, err := ledger.ListOperationActivity(context.Background(), 10)
	if err != nil || len(activity) != 0 {
		t.Fatalf("execution.Ledger.ListOperationActivity(after blocked reservation) = %+v, %v; want no durable operation or provider attempt", activity, err)
	}
	receiptResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	if receiptResponse.Code != http.StatusOK || !strings.Contains(receiptResponse.Body.String(), `"verified":true`) ||
		!strings.Contains(receiptResponse.Body.String(), `"source_scope_classifications_checked":2`) ||
		!strings.Contains(receiptResponse.Body.String(), `"source_scope_proof_receipts_checked":2`) ||
		!strings.Contains(receiptResponse.Body.String(), `"synthetic_session_sources_checked":5`) ||
		!strings.Contains(receiptResponse.Body.String(), `"synthetic_session_assertions_checked":4`) {
		t.Fatalf("GET /api/v1/execution/receipts/verify = %d %s, want verified scope proofs plus the exact linked target/evidence sources and assertions", receiptResponse.Code, receiptResponse.Body.String())
	}
}

func importWorkflowSource(t *testing.T, handler http.Handler, filename, projectID, agreementID, text string) evidence.Source {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/sources", strings.NewReader(text))
	request.Header.Set("Content-Type", "text/plain; charset=utf-8")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("X-BHG-Filename", filename)
	request.Header.Set("X-BHG-Counterparty", "Synthetic Client")
	if projectID != "" {
		request.Header.Set("X-BHG-Project-ID", url.PathEscape(projectID))
	}
	if agreementID != "" {
		request.Header.Set("X-BHG-Agreement-ID", url.PathEscape(agreementID))
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/sources(%s) = %d %s, want 201 synthetic source import", filename, response.Code, response.Body.String())
	}
	var source evidence.Source
	if err := json.Unmarshal(response.Body.Bytes(), &source); err != nil {
		t.Fatalf("decode POST /api/v1/sources(%s): %v", filename, err)
	}
	if source.ID == "" || strings.Contains(response.Body.String(), text) {
		t.Fatalf("POST /api/v1/sources(%s) response = %+v, want metadata only without source text", filename, source)
	}
	return source
}

func createWorkflowSpan(t *testing.T, handler http.Handler, sourceID string, sourceLength int) evidence.Span {
	t.Helper()
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/sources/"+sourceID+"/spans", mustMarshalWorkflowJSON(t, spanRequest{StartByte: 0, EndByte: sourceLength}))
	if response.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/sources/%s/spans = %d %s, want 201 exact synthetic span", sourceID, response.Code, response.Body.String())
	}
	var span evidence.Span
	if err := json.Unmarshal(response.Body.Bytes(), &span); err != nil {
		t.Fatalf("decode source span: %v", err)
	}
	return span
}

func acceptWorkflowAssertion(t *testing.T, handler http.Handler, input evidence.AssertionInput) evidence.Assertion {
	t.Helper()
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/assertions", mustMarshalWorkflowJSON(t, input))
	if response.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/assertions(%s) = %d %s, want 201 owner-accepted synthetic assertion", input.Value, response.Code, response.Body.String())
	}
	var assertion evidence.Assertion
	if err := json.Unmarshal(response.Body.Bytes(), &assertion); err != nil {
		t.Fatalf("decode owner-accepted synthetic assertion: %v", err)
	}
	return assertion
}

func createWorkflowScopeAssertion(t *testing.T, handler http.Handler, projectID, agreementID, predicate string) evidence.Assertion {
	t.Helper()
	const proofText = "Synthetic source supports this exact classification scope."
	source := importWorkflowSource(t, handler, "synthetic-scope-proof.txt", projectID, agreementID, proofText)
	span := createWorkflowSpan(t, handler, source.ID, len(proofText))
	return acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: predicate, Value: "Synthetic accepted scope proof",
		ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
}

func syncWorkflowSource(t *testing.T, handler http.Handler, sourceID, extractionState string) execution.SyntheticSessionEvidenceImportResult {
	t.Helper()
	body := mustMarshalWorkflowJSON(t, map[string]any{
		"source_id": sourceID, "extraction_state": extractionState, "confirm_synthetic_only": true,
	})
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/source-frontier/import", body)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/execution/source-frontier/import(%s) = %d %s, want 200 synthetic ledger sync", sourceID, response.Code, response.Body.String())
	}
	var result execution.SyntheticSessionEvidenceImportResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode synthetic source import result: %v", err)
	}
	return result
}

func classifyWorkflowSource(t *testing.T, handler http.Handler, sourceID string, proof evidence.Assertion) execution.SourceFrontierEntry {
	t.Helper()
	body := verifiedSourceScopeClassificationBody(t, proof)
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/source-frontier/"+sourceID+"/classification", body)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/execution/source-frontier/%s/classification = %d %s, want 200", sourceID, response.Code, response.Body.String())
	}
	var result verifiedSourceScopeClassificationResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode source scope classification: %v", err)
	}
	if result.Source.ProjectID != proof.ProjectID || result.Source.AgreementID != proof.AgreementID ||
		result.Proof.AssertionID != proof.ID || result.Proof.AssertionVersion != proof.Version || result.Proof.ProofSHA256 == "" {
		t.Fatalf("verified source scope classification = %+v; want exact assertion %s v%d scope %q/%q", result,
			proof.ID, proof.Version, proof.ProjectID, proof.AgreementID)
	}
	return result.Source
}

func verifiedSourceScopeClassificationBody(t *testing.T, proof evidence.Assertion) string {
	t.Helper()
	return mustMarshalWorkflowJSON(t, map[string]any{
		"assertion_id": proof.ID, "assertion_version": proof.Version,
		"confirm_exact_assertion_scope": true,
	})
}

func previewWorkflowDraft(t *testing.T, handler http.Handler, draft invoiceDraftPreviewRequest) draftPreviewResponse {
	t.Helper()
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/preview", mustMarshalWorkflowJSON(t, draft))
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/execution/drafts/preview = %d %s, want 200 preview", response.Code, response.Body.String())
	}
	var result draftPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode synthetic draft preview: %v", err)
	}
	return result
}

func apiJSON(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	request := localWriteRequest(method, path, body)
	handler.ServeHTTP(response, request)
	return response
}

func mustMarshalWorkflowJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic workflow request): %v", err)
	}
	return string(data)
}
