package api

import (
	"encoding/json"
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

func TestInvoiceDraftPreviewReturnsExactPayloadAndKeepsExecutionClosed(t *testing.T) {
	store := evidence.NewStore()
	assertion := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	handler := newDraftPreviewTestHandler(store)
	requestBody, err := json.Marshal(validPreviewRequest(assertion))
	if err != nil {
		t.Fatalf("json.Marshal(synthetic preview request) error = %v, want nil", err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(requestBody))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/execution/drafts/preview status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var result draftPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("json.Unmarshal(invoice preview response) error = %v, want nil", err)
	}
	if result.Preview.Environment != "sandbox" || result.Preview.Reserved || result.Preview.ProviderContacted {
		t.Errorf("invoice preview status = %#v, want sandbox-only, unreserved, and no provider contact", result.Preview)
	}
	if result.Preview.TotalMinor != "15050" || result.Preview.TotalAmount != "150.50" || result.Preview.CurrencyCode != "USD" {
		t.Errorf("invoice preview total/amount/currency = %s/%s/%s, want 15050/150.50/USD", result.Preview.TotalMinor, result.Preview.TotalAmount, result.Preview.CurrencyCode)
	}
	if result.CanApprove || len(result.Blockers) == 0 {
		t.Errorf("invoice preview approval state = %v, blockers %v; want closed with reasons", result.CanApprove, result.Blockers)
	}
	if result.ExecutionTarget.Location != "current-host" || result.ExecutionTarget.Status != "preview-only" ||
		!result.ExecutionTarget.OwnerPresenceRequired || result.ExecutionTarget.PairedDeviceApproval != "not-available" ||
		result.ExecutionTarget.RemoteExecution != "not-available" {
		t.Fatalf("execution target = %+v, want local preview-only target with owner presence and no remote route", result.ExecutionTarget)
	}
	if len(result.ExecutionTarget.RequiredCapabilities) != 3 {
		t.Fatalf("execution target requirements = %+v, want owner verification, same-user isolation, and protected storage", result.ExecutionTarget.RequiredCapabilities)
	}
	wantRequirementCodes := []string{"owner-verification", "same-user-process-isolation", "protected-storage"}
	wantRequirementStatuses := []string{"qualified", "qualified", "not-qualified"}
	for index, requirement := range result.ExecutionTarget.RequiredCapabilities {
		if requirement.Code != wantRequirementCodes[index] || requirement.Status != wantRequirementStatuses[index] || requirement.NeededFor == "" {
			t.Errorf("execution target requirement %d = %+v, want %q status %q with explicit purpose", index, requirement, wantRequirementCodes[index], wantRequirementStatuses[index])
		}
	}
	semanticLimitShown, storageLimitShown, gateLimitShown, p0ScopeShown := false, false, false, false
	for _, blocker := range result.Blockers {
		if strings.Contains(blocker, "does not prove semantic support") {
			semanticLimitShown = true
		}
		if strings.Contains(blocker, "synthetic-only") && strings.Contains(blocker, "backup and restore") {
			storageLimitShown = true
		}
		if strings.Contains(blocker, "adapter, provider permission, approver authority, exact-action approval, and durable reconciliation remain unqualified") {
			gateLimitShown = true
		}
		if strings.Contains(blocker, "outside P0") {
			p0ScopeShown = true
		}
	}
	if !semanticLimitShown {
		t.Errorf("invoice preview blockers = %v, want the unverified assertion-to-field relationship explained", result.Blockers)
	}
	if !storageLimitShown || !gateLimitShown || !p0ScopeShown {
		t.Errorf("invoice preview blockers = %v, want synthetic-only storage, six-gate, and P0 operation limits explained", result.Blockers)
	}
	if len(result.LineSupport) != 1 || !result.LineSupport[0].OwnerReviewed || len(result.LineSupport[0].Evidence) != 1 || result.LineSupport[0].Evidence[0].ValueMarkerStatus != learning.ValueMarkersMatch {
		t.Errorf("invoice line support = %#v, want an owner-reviewed line with matching literal amount/currency markers", result.LineSupport)
	}
	if len(result.Evidence) != 1 || result.Evidence[0].AssertionID != assertion.ID || result.Evidence[0].Quote != "Synthetic agreement: hourly rate is USD 75.25 per hour." {
		t.Errorf("invoice preview evidence = %#v, want the selected exact synthetic source passage", result.Evidence)
	}
	var payload struct {
		Detail struct {
			InvoiceNumber string `json:"invoice_number"`
			InvoiceDate   string `json:"invoice_date"`
		} `json:"detail"`
		Items []struct {
			Quantity string `json:"quantity"`
			Unit     struct {
				Value string `json:"value"`
			} `json:"unit_amount"`
		} `json:"items"`
	}
	if err := json.Unmarshal(result.Preview.Payload, &payload); err != nil {
		t.Fatalf("json.Unmarshal(canonical PayPal preview payload) error = %v, want nil", err)
	}
	if payload.Detail.InvoiceNumber != result.Preview.CandidateInvoiceNo || payload.Detail.InvoiceDate != "2026-10-31" || len(payload.Items) != 1 || payload.Items[0].Quantity != "2" || payload.Items[0].Unit.Value != "75.25" {
		t.Errorf("invoice preview payload = %#v, want candidate number/date and exact line item", payload)
	}
}

func TestAssertionRetractionRequiresConfirmationAndExcludesPreviewEvidence(t *testing.T) {
	store := evidence.NewStore()
	assertion := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	handler := newDraftPreviewTestHandler(store)
	path := "/api/v1/assertions/" + assertion.ID + "/retraction"
	assertionSHA256, err := digestAssertion(assertion)
	if err != nil {
		t.Fatalf("digestAssertion() error = %v", err)
	}
	validRequest := assertionRetractionRequest{
		Version: assertion.Version, Confirm: true,
		AssertionSHA256: assertionSHA256, SourceSHA256: assertion.SourceSHA256,
	}
	encodeRetractionRequest := func(request assertionRetractionRequest) string {
		t.Helper()
		encoded, err := json.Marshal(request)
		if err != nil {
			t.Fatalf("json.Marshal(assertion retraction request) error = %v", err)
		}
		return string(encoded)
	}
	missingAssertionDigest := validRequest
	missingAssertionDigest.AssertionSHA256 = ""
	missingSourceDigest := validRequest
	missingSourceDigest.SourceSHA256 = ""
	malformedDigest := validRequest
	malformedDigest.AssertionSHA256 = "bad-digest"

	for _, testCase := range []struct {
		name string
		body string
	}{
		{name: "missing version", body: `{"confirm":true}`},
		{name: "missing confirmation", body: `{"version":1}`},
		{name: "false confirmation", body: `{"version":1,"confirm":false}`},
		{name: "non-positive version", body: `{"version":0,"confirm":true}`},
		{name: "missing assertion digest", body: encodeRetractionRequest(missingAssertionDigest)},
		{name: "missing source digest", body: encodeRetractionRequest(missingSourceDigest)},
		{name: "malformed assertion digest", body: encodeRetractionRequest(malformedDigest)},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("POST assertion retraction status = %d, want 400; body=%s", response.Code, response.Body.String())
			}
		})
	}

	staleRequest := validRequest
	staleRequest.Version++
	stale := httptest.NewRecorder()
	handler.ServeHTTP(stale, localWriteRequest(http.MethodPost, path, encodeRetractionRequest(staleRequest)))
	if stale.Code != http.StatusConflict {
		t.Fatalf("POST stale assertion retraction status = %d, want 409; body=%s", stale.Code, stale.Body.String())
	}
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, localWriteRequest(http.MethodPost, "/api/v1/assertions/assertion_missing/retraction", encodeRetractionRequest(validRequest)))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("POST missing assertion retraction status = %d, want 404; body=%s", missing.Code, missing.Body.String())
	}
	badOrigin := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+path, strings.NewReader(`{"version":1,"confirm":true}`))
	badOrigin.Header.Set("Content-Type", "application/json")
	badOrigin.Header.Set("Origin", "https://attacker.example")
	badOriginResponse := httptest.NewRecorder()
	handler.ServeHTTP(badOriginResponse, badOrigin)
	if badOriginResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-origin assertion retraction status = %d, want 403", badOriginResponse.Code)
	}

	historyBeforeMismatch := len(store.Overview().History)
	differentDigest := func(value string) string {
		if strings.HasPrefix(value, "0") {
			return "1" + value[1:]
		}
		return "0" + value[1:]
	}
	for _, testCase := range []struct {
		name string
		edit func(*assertionRetractionRequest)
	}{
		{name: "assertion digest mismatch", edit: func(request *assertionRetractionRequest) {
			request.AssertionSHA256 = differentDigest(request.AssertionSHA256)
		}},
		{name: "source digest mismatch", edit: func(request *assertionRetractionRequest) {
			request.SourceSHA256 = differentDigest(request.SourceSHA256)
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			request := validRequest
			testCase.edit(&request)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, encodeRetractionRequest(request)))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "digest changed since review") {
				t.Fatalf("POST stale-digest retraction status/body = %d %s, want clear 409 stale-review response", response.Code, response.Body.String())
			}
			state := store.Overview()
			if len(state.AssertionRetractions) != 0 || len(state.History) != historyBeforeMismatch {
				t.Fatalf("digest mismatch mutated retraction/history state: %#v", state)
			}
		})
	}

	response := httptest.NewRecorder()
	validBody := encodeRetractionRequest(validRequest)
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, validBody))
	if response.Code != http.StatusOK {
		t.Fatalf("POST confirmed assertion retraction status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	var retraction evidence.AssertionRetraction
	if err := json.Unmarshal(response.Body.Bytes(), &retraction); err != nil {
		t.Fatalf("decode assertion retraction response: %v", err)
	}
	if retraction.AssertionID != assertion.ID || retraction.AssertionVersion != assertion.Version || retraction.RetractedAt.IsZero() {
		t.Fatalf("assertion retraction response = %#v, want event for the selected current version", retraction)
	}
	var eventShape map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &eventShape); err != nil {
		t.Fatal(err)
	}
	if len(eventShape) != 3 || eventShape["assertion_id"] == nil || eventShape["assertion_version"] == nil || eventShape["retracted_at"] == nil {
		t.Fatalf("assertion retraction JSON fields = %#v, want exactly assertion_id/assertion_version/retracted_at", eventShape)
	}

	repeated := httptest.NewRecorder()
	handler.ServeHTTP(repeated, localWriteRequest(http.MethodPost, path, validBody))
	if repeated.Code != http.StatusOK || repeated.Body.String() != response.Body.String() {
		t.Fatalf("repeated retraction response = %d %s, want idempotent original event %s", repeated.Code, repeated.Body.String(), response.Body.String())
	}

	workbench := httptest.NewRecorder()
	handler.ServeHTTP(workbench, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/workbench", nil))
	var payload struct {
		Evidence struct {
			Assertions           []evidence.Assertion           `json:"assertions"`
			AssertionRetractions []evidence.AssertionRetraction `json:"assertion_retractions"`
			History              []evidence.HistoryEvent        `json:"history"`
		} `json:"evidence"`
	}
	if err := json.Unmarshal(workbench.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode workbench evidence: %v", err)
	}
	if len(payload.Evidence.Assertions) != 1 || payload.Evidence.Assertions[0].ID != assertion.ID || len(payload.Evidence.AssertionRetractions) != 1 {
		t.Fatalf("workbench assertion/retraction state = %d/%#v, want retained assertion and one retraction", len(payload.Evidence.Assertions), payload.Evidence.AssertionRetractions)
	}
	if len(payload.Evidence.History) == 0 || payload.Evidence.History[len(payload.Evidence.History)-1].Kind != "assertion.retracted" {
		t.Fatalf("workbench history tail = %#v, want assertion.retracted event", payload.Evidence.History)
	}

	previewBody, err := json.Marshal(validPreviewRequest(assertion))
	if err != nil {
		t.Fatalf("marshal preview request: %v", err)
	}
	preview := httptest.NewRecorder()
	handler.ServeHTTP(preview, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(previewBody)))
	if preview.Code != http.StatusConflict {
		t.Fatalf("POST preview with retracted assertion status = %d, want 409; body=%s", preview.Code, preview.Body.String())
	}
}

func TestInvoiceDraftPreviewRequiresReviewedLineEvidenceBindings(t *testing.T) {
	store := evidence.NewStore()
	first := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	second := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 125 per hour")
	tests := []struct {
		name   string
		mutate func(*invoiceDraftPreviewRequest)
	}{
		{name: "line has no evidence", mutate: func(request *invoiceDraftPreviewRequest) { request.Items[0].Evidence = nil }},
		{name: "line review is not confirmed", mutate: func(request *invoiceDraftPreviewRequest) { request.Items[0].SupportReviewed = false }},
		{name: "line references unselected evidence", mutate: func(request *invoiceDraftPreviewRequest) {
			request.Items[0].Evidence[0].AssertionID = "assertion-not-selected"
		}},
		{name: "selected evidence is not linked to any line", mutate: func(request *invoiceDraftPreviewRequest) {
			request.Evidence = append(request.Evidence, draftPreviewEvidenceRef{AssertionID: second.ID, Version: second.Version})
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			requestBody := validPreviewRequest(first)
			testCase.mutate(&requestBody)
			body, err := json.Marshal(requestBody)
			if err != nil {
				t.Fatalf("json.Marshal(line support request) error = %v, want nil", err)
			}
			response := httptest.NewRecorder()
			newDraftPreviewTestHandler(store).ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(body)))
			if response.Code != http.StatusBadRequest {
				t.Errorf("POST invalid line support status = %d, want 400: %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestInvoiceDraftPreviewReportsMissingLiteralAmountMarkers(t *testing.T) {
	store := evidence.NewStore()
	assertion := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	requestBody := validPreviewRequest(assertion)
	requestBody.Items[0].UnitAmount = "99.00"
	body, err := json.Marshal(requestBody)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic mismatched amount request) error = %v, want nil", err)
	}
	response := httptest.NewRecorder()
	newDraftPreviewTestHandler(store).ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("POST invoice preview with a visible support mismatch status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var result draftPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("json.Unmarshal(invoice preview with support mismatch) error = %v, want nil", err)
	}
	if result.CanApprove || len(result.LineSupport) != 1 || result.LineSupport[0].Evidence[0].ValueMarkerStatus != learning.ValueMarkersMissing {
		t.Errorf("mismatched line support = %#v, want a visible missing-marker status and closed approval", result)
	}
	foundBlocker := false
	for _, blocker := range result.Blockers {
		if strings.Contains(blocker, "Line 1 amount/currency markers were not found") {
			foundBlocker = true
		}
	}
	if !foundBlocker {
		t.Errorf("invoice preview blockers = %v, want an explicit line marker warning", result.Blockers)
	}
}

func TestInvoiceDraftPreviewRejectsStaleEvidenceAndOutOfWindowEvidence(t *testing.T) {
	tests := []struct {
		name           string
		invoiceDate    string
		secondStart    string
		firstUntil     string
		selectSecond   bool
		wantStatusCode int
	}{
		{name: "older overlapping assertion", invoiceDate: "2026-10-31", secondStart: "2026-10-01", wantStatusCode: http.StatusConflict},
		{name: "newer overlapping assertion at the predecessor exclusive end", invoiceDate: "2026-10-31", secondStart: "2026-10-01", selectSecond: true, wantStatusCode: http.StatusOK},
		{name: "date outside assertion window", invoiceDate: "2027-01-01", wantStatusCode: http.StatusConflict},
		{name: "historical assertion remains valid before next term", invoiceDate: "2026-10-31", secondStart: "2026-11-01", firstUntil: "2026-11-01", wantStatusCode: http.StatusOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := evidence.NewStore()
			firstUntil := test.firstUntil
			if firstUntil == "" {
				firstUntil = "2026-10-31"
			}
			first := addSyntheticDraftEvidence(t, store, "2026-01-01", firstUntil, "USD 75.25 per hour")
			selected := first
			if test.secondStart != "" {
				second := addSyntheticDraftEvidenceOnSource(t, store, first.SourceID, first.EvidenceSpanID, test.secondStart, "2026-12-31", "USD 90.00 per hour")
				if test.selectSecond {
					selected = second
				}
			}
			request := validPreviewRequest(selected)
			request.InvoiceDate = test.invoiceDate
			requestBody, err := json.Marshal(request)
			if err != nil {
				t.Fatalf("json.Marshal(%s preview request) error = %v, want nil", test.name, err)
			}
			response := httptest.NewRecorder()
			newDraftPreviewTestHandler(store).ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(requestBody)))
			if response.Code != test.wantStatusCode {
				t.Errorf("POST /api/v1/execution/drafts/preview(%s) status = %d, want %d; body=%s", test.name, response.Code, test.wantStatusCode, response.Body.String())
			}
		})
	}
}

func TestInvoiceDraftPreviewAllowsExplicitSupersessionOnlyWithinNewValidity(t *testing.T) {
	store := evidence.NewStore()
	first := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	second := addSyntheticDraftAssertion(t, store, "agreement-synthetic", first.EvidenceSpanID, "2026-11-01", "2026-12-31", "USD 90.00 per hour", first.ID)
	handler := newDraftPreviewTestHandler(store)

	tests := []struct {
		name           string
		assertion      evidence.Assertion
		invoiceDate    string
		wantStatusCode int
	}{
		{name: "successor after its start date", assertion: second, invoiceDate: "2026-11-15", wantStatusCode: http.StatusOK},
		{name: "original before successor starts", assertion: first, invoiceDate: "2026-10-31", wantStatusCode: http.StatusOK},
		{name: "original after it is superseded", assertion: first, invoiceDate: "2026-11-15", wantStatusCode: http.StatusConflict},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := validPreviewRequest(test.assertion)
			request.InvoiceDate = test.invoiceDate
			requestBody, err := json.Marshal(request)
			if err != nil {
				t.Fatalf("json.Marshal(%s preview request) error = %v, want nil", test.name, err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(requestBody)))
			if response.Code != test.wantStatusCode {
				t.Errorf("POST /api/v1/execution/drafts/preview(%s) status = %d, want %d; body=%s", test.name, response.Code, test.wantStatusCode, response.Body.String())
			}
		})
	}
}

func TestInvoiceDraftPreviewRejectsInvalidAmountsAndUnknownFields(t *testing.T) {
	store := evidence.NewStore()
	assertion := addSyntheticDraftEvidence(t, store, "2026-01-01", "2026-12-31", "USD 75.25 per hour")
	handler := newDraftPreviewTestHandler(store)

	invalidAmount := validPreviewRequest(assertion)
	invalidAmount.Items[0].UnitAmount = "75.251"
	requestBody, err := json.Marshal(invalidAmount)
	if err != nil {
		t.Fatalf("json.Marshal(invalid amount request) error = %v, want nil", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(requestBody)))
	if response.Code != http.StatusBadRequest {
		t.Errorf("POST /api/v1/execution/drafts/preview(invalid decimal) status = %d, want 400; body=%s", response.Code, response.Body.String())
	}

	validJSON, err := json.Marshal(validPreviewRequest(assertion))
	if err != nil {
		t.Fatalf("json.Marshal(valid request) error = %v, want nil", err)
	}
	unknownFieldBody := strings.TrimSuffix(string(validJSON), "}") + `,"send":true}`
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", unknownFieldBody))
	if response.Code != http.StatusBadRequest {
		t.Errorf("POST /api/v1/execution/drafts/preview(unknown send field) status = %d, want 400; body=%s", response.Code, response.Body.String())
	}
}

func addSyntheticDraftEvidence(t *testing.T, store *evidence.Store, validFrom, validUntil, value string) evidence.Assertion {
	t.Helper()
	content := []byte("Synthetic agreement: hourly rate is USD 75.25 per hour.")
	source, err := store.Import(content, "synthetic-invoice-agreement.txt", "text/plain; charset=utf-8", "Synthetic Client", "agreement-synthetic")
	if err != nil {
		t.Fatalf("Store.Import(synthetic invoice evidence) error = %v, want nil", err)
	}
	span, err := store.CreateSpan(source.ID, 0, len(content))
	if err != nil {
		t.Fatalf("Store.CreateSpan(synthetic invoice evidence) error = %v, want nil", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, AgreementID: source.AgreementID, Predicate: "Hourly rate", Value: value,
		ValidFrom: validFrom, ValidUntil: validUntil,
	})
	if err != nil {
		t.Fatalf("Store.AcceptAssertion(synthetic invoice evidence) error = %v, want nil", err)
	}
	return assertion
}

func TestInvoiceDraftEvidenceKeepsSameAgreementSeparatedByProject(t *testing.T) {
	store := evidence.NewStore()
	addProjectAssertion := func(projectID, value string) evidence.Assertion {
		t.Helper()
		content := []byte("Synthetic hourly rate: " + value)
		source, err := store.ImportWithScope(content, projectID+".txt", "text/plain; charset=utf-8", "Synthetic Client", projectID, "agreement-shared")
		if err != nil {
			t.Fatalf("Store.ImportWithScope(%s) error = %v", projectID, err)
		}
		span, err := store.CreateSpan(source.ID, 0, len(content))
		if err != nil {
			t.Fatalf("Store.CreateSpan(%s) error = %v", projectID, err)
		}
		assertion, err := store.AcceptAssertion(evidence.AssertionInput{
			SpanID: span.ID, ProjectID: projectID, AgreementID: source.AgreementID,
			Predicate: "Hourly rate", Value: value, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		})
		if err != nil {
			t.Fatalf("Store.AcceptAssertion(%s) error = %v", projectID, err)
		}
		return assertion
	}

	first := addProjectAssertion("project-alpha", "USD 75.25 per hour")
	addProjectAssertion("project-beta", "USD 120 per hour")
	date := time.Date(2026, time.October, 31, 0, 0, 0, 0, time.UTC)
	previewEvidence, err := currentDraftEvidence(store, []draftPreviewEvidenceRef{{AssertionID: first.ID, Version: first.Version}}, date)
	if err != nil {
		t.Fatalf("currentDraftEvidence(project-alpha) error = %v, want nil despite the same agreement in project-beta", err)
	}
	if len(previewEvidence) != 1 || previewEvidence[0].ProjectID != "project-alpha" || previewEvidence[0].AgreementID != "agreement-shared" {
		t.Fatalf("invoice preview evidence scope = %#v, want the selected project-alpha/agreement-shared assertion", previewEvidence)
	}

	addProjectAssertion("project-alpha", "USD 90 per hour")
	if _, err := currentDraftEvidence(store, []draftPreviewEvidenceRef{{AssertionID: first.ID, Version: first.Version}}, date); err != evidence.ErrConflict {
		t.Fatalf("currentDraftEvidence(same-project conflict) error = %v, want ErrConflict", err)
	}
}

func addSyntheticDraftEvidenceOnSource(t *testing.T, store *evidence.Store, sourceID, spanID, validFrom, validUntil, value string) evidence.Assertion {
	t.Helper()
	detail, err := store.Detail(sourceID)
	if err != nil {
		t.Fatalf("Store.Detail(%s) error = %v, want nil", sourceID, err)
	}
	return addSyntheticDraftAssertion(t, store, detail.Source.AgreementID, spanID, validFrom, validUntil, value)
}

func addSyntheticDraftAssertion(t *testing.T, store *evidence.Store, agreementID, spanID, validFrom, validUntil, value string, supersedes ...string) evidence.Assertion {
	t.Helper()
	supersedesAssertionID := ""
	if len(supersedes) > 0 {
		supersedesAssertionID = supersedes[0]
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: spanID, AgreementID: agreementID, Predicate: "Hourly rate", Value: value,
		ValidFrom: validFrom, ValidUntil: validUntil, SupersedesAssertionID: supersedesAssertionID,
	})
	if err != nil {
		t.Fatalf("Store.AcceptAssertion(next synthetic rate) error = %v, want nil", err)
	}
	return assertion
}

func newDraftPreviewTestHandler(store *evidence.Store) http.Handler {
	return newAuthorizedTestHandler(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil)
}

func validPreviewRequest(assertion evidence.Assertion) invoiceDraftPreviewRequest {
	return invoiceDraftPreviewRequest{
		InvoiceDate:          "2026-10-31",
		CurrencyCode:         "USD",
		InvoicerGivenName:    "Casey",
		InvoicerSurname:      "Example",
		InvoicerBusinessName: "Synthetic Services LLC",
		InvoicerEmail:        "casey@example.test",
		RecipientGivenName:   "Riley",
		RecipientSurname:     "Example",
		RecipientEmail:       "riley@example.test",
		Memo:                 "Synthetic sample only",
		Items: []draftPreviewItemRequest{{
			Name: "Synthetic consulting", Description: "Two service hours", Quantity: 2, UnitAmount: "75.25",
			Evidence: []draftPreviewEvidenceRef{{AssertionID: assertion.ID, Version: assertion.Version}}, SupportReviewed: true,
		}},
		Evidence: []draftPreviewEvidenceRef{{AssertionID: assertion.ID, Version: assertion.Version}},
	}
}
