package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type sourceFrontierAPIFake struct {
	snapshot         execution.SourceFrontierSnapshot
	classified       execution.SourceFrontierEntry
	listErr          error
	classifyErr      error
	classifyCalls    int
	lastSourceID     string
	lastProjectID    string
	lastAgreementID  string
	syncCalls        int
	syncedSource     execution.SyntheticSessionSource
	syncedAssertions []execution.SyntheticSessionAssertion
	syncedState      string
	syncConfirmed    bool
	syncErr          error
	extractionCalls  int
	extractionID     string
	extractionYes    bool
	extractionErr    error
}

func (f *sourceFrontierAPIFake) ListOperationActivity(context.Context, int) ([]execution.OperationActivity, error) {
	return []execution.OperationActivity{}, nil
}

func (f *sourceFrontierAPIFake) ListUnresolvedSourceFrontier(context.Context) (execution.SourceFrontierSnapshot, error) {
	return f.snapshot, f.listErr
}

func (f *sourceFrontierAPIFake) ListActiveSourceScopeProofs(context.Context) ([]execution.SourceScopeProofReceipt, error) {
	return []execution.SourceScopeProofReceipt{}, f.listErr
}

func (f *sourceFrontierAPIFake) InvalidateSourceScopeProof(context.Context, string, string, time.Time) error {
	return nil
}

func (f *sourceFrontierAPIFake) ClassifyUnresolvedSourceScopeWithProof(ctx context.Context, sourceID string, proof execution.SourceScopeProof) (execution.SourceFrontierEntry, error) {
	if proof.ClassifiedSourceID != sourceID || proof.ClassifiedSourceSHA256 == "" {
		return execution.SourceFrontierEntry{}, execution.ErrInvalidSourceScopeProof
	}
	entry, err := f.ClassifyUnresolvedSourceScope(ctx, sourceID, proof.ProjectID, proof.AgreementID)
	if err != nil {
		return execution.SourceFrontierEntry{}, err
	}
	entry.SourceSHA256 = proof.ClassifiedSourceSHA256
	entry.ScopeProofReceiptID = "ssp_synthetic_test_receipt"
	entry.ScopeProofStatus = "recorded"
	f.classified = entry
	for index := range f.snapshot.Sources {
		if f.snapshot.Sources[index].SourceID == sourceID {
			f.snapshot.Sources[index] = entry
		}
	}
	return entry, nil
}

func (f *sourceFrontierAPIFake) ClassifyUnresolvedSourceScope(_ context.Context, sourceID, projectID, agreementID string) (execution.SourceFrontierEntry, error) {
	f.classifyCalls++
	f.lastSourceID = sourceID
	f.lastProjectID = projectID
	f.lastAgreementID = agreementID
	for index := range f.snapshot.Sources {
		if f.snapshot.Sources[index].SourceID == sourceID {
			f.snapshot.Sources[index] = f.classified
		}
	}
	return f.classified, f.classifyErr
}

func (f *sourceFrontierAPIFake) ImportSyntheticSessionSource(_ context.Context, source execution.SyntheticSessionSource, state string, confirm bool) (execution.SourceFrontierEntry, error) {
	f.syncCalls++
	f.syncedSource, f.syncedState, f.syncConfirmed = source, state, confirm
	return execution.SourceFrontierEntry{SourceID: source.SourceID, Filename: source.Filename, ExtractionState: state, SessionImported: true}, f.syncErr
}

func (f *sourceFrontierAPIFake) ImportSyntheticSessionSourceWithAssertions(_ context.Context, source execution.SyntheticSessionSource, assertions []execution.SyntheticSessionAssertion, state string, confirm bool) (execution.SyntheticSessionEvidenceImportResult, error) {
	f.syncCalls++
	f.syncedSource, f.syncedAssertions, f.syncedState, f.syncConfirmed = source, append([]execution.SyntheticSessionAssertion(nil), assertions...), state, confirm
	return execution.SyntheticSessionEvidenceImportResult{
		Source:                  execution.SourceFrontierEntry{SourceID: source.SourceID, Filename: source.Filename, ExtractionState: state, SessionImported: true},
		AssertionVersionsLinked: len(assertions), AssertionEvidenceSHA256: strings.Repeat("a", 64),
	}, f.syncErr
}

func (f *sourceFrontierAPIFake) MarkSyntheticSessionSourceExtracted(_ context.Context, sourceID string, confirm bool) (execution.SourceFrontierEntry, error) {
	f.extractionCalls++
	f.extractionID, f.extractionYes = sourceID, confirm
	return execution.SourceFrontierEntry{SourceID: sourceID, Filename: "synthetic-session.txt", ExtractionState: "extracted", SessionImported: true}, f.extractionErr
}

func TestExecutionSourceFrontierAPIListsMetadataAndRequiresLocalConfirmedClassification(t *testing.T) {
	const sourceText = "Synthetic private source text must not leave the execution ledger."
	evidenceStore := evidence.NewStore()
	proofText := []byte("Synthetic accepted contract evidence for source scope.")
	proofSource, err := evidenceStore.ImportWithScope(proofText, "synthetic-scope-proof.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("ImportWithScope(scope proof): %v", err)
	}
	proofSpan, err := evidenceStore.CreateSpan(proofSource.ID, 0, len(proofText))
	if err != nil {
		t.Fatalf("CreateSpan(scope proof): %v", err)
	}
	proofAssertion, err := evidenceStore.AcceptAssertion(evidence.AssertionInput{
		SpanID: proofSpan.ID, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Synthetic classification scope", Value: "Synthetic exact agreement scope",
		ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(scope proof): %v", err)
	}
	activity := &sourceFrontierAPIFake{
		snapshot: execution.SourceFrontierSnapshot{
			Sources: []execution.SourceFrontierEntry{{
				SourceID: "src_synthetic_pending", SourceSHA256: strings.Repeat("b", 64), Filename: "pending.txt", ExtractionState: "pending",
				ProjectID: "project-synthetic", AgreementID: "agreement-synthetic", SessionImported: true,
			}},
			Limit: 100, ReadOnly: true,
		},
		classified: execution.SourceFrontierEntry{
			SourceID: "src_synthetic_pending", SourceSHA256: strings.Repeat("b", 64), Filename: "pending.txt", ExtractionState: "pending",
			ProjectID: "project-synthetic", AgreementID: "agreement-synthetic", ClassificationVersion: 1,
			ScopeProofReceiptID: "ssp_synthetic_test_receipt", ScopeProofStatus: "recorded",
		},
	}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		evidenceStore, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, "127.0.0.1:8787", "http://127.0.0.1:5173")
	if err != nil {
		t.Fatalf("create local handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	get := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/source-frontier", nil)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, get)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("frontier GET status = %d; body=%s", getResponse.Code, getResponse.Body.String())
	}
	var snapshot execution.SourceFrontierSnapshot
	if err := json.Unmarshal(getResponse.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode frontier GET: %v", err)
	}
	if !snapshot.ReadOnly || len(snapshot.Sources) != 1 || snapshot.Sources[0].SourceID != "src_synthetic_pending" {
		t.Fatalf("frontier GET response = %#v", snapshot)
	}
	if strings.Contains(getResponse.Body.String(), sourceText) {
		t.Fatal("frontier GET returned source text")
	}

	post := func(origin, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost,
			"http://127.0.0.1:8787/api/v1/execution/source-frontier/src_synthetic_pending/classification", strings.NewReader(body))
		request.Header.Set("Origin", origin)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	legacyScopeRequest := `{"project_id":"project-synthetic","agreement_id":"agreement-synthetic","confirm":true}`
	if response := post("http://127.0.0.1:5173", legacyScopeRequest); response.Code != http.StatusBadRequest {
		t.Fatalf("renderer-supplied scope classification status = %d, want 400; body=%s", response.Code, response.Body.String())
	}
	if activity.classifyCalls != 0 {
		t.Fatalf("classification calls for renderer-supplied IDs = %d, want 0", activity.classifyCalls)
	}
	if response := post("http://127.0.0.1:5174", verifiedSourceScopeClassificationBody(t, proofAssertion)); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin classification status = %d, want 403; body=%s", response.Code, response.Body.String())
	}
	if activity.classifyCalls != 0 {
		t.Fatalf("classification calls from cross-origin request = %d, want 0", activity.classifyCalls)
	}
	response := post("http://127.0.0.1:5173", verifiedSourceScopeClassificationBody(t, proofAssertion))
	if response.Code != http.StatusOK {
		t.Fatalf("confirmed classification status = %d; body=%s", response.Code, response.Body.String())
	}
	if activity.classifyCalls != 1 || activity.lastSourceID != "src_synthetic_pending" || activity.lastProjectID != "project-synthetic" || activity.lastAgreementID != "agreement-synthetic" {
		t.Fatalf("classification call = %d, source/project/agreement=%q/%q/%q", activity.classifyCalls, activity.lastSourceID, activity.lastProjectID, activity.lastAgreementID)
	}
	if strings.Contains(response.Body.String(), sourceText) || strings.Contains(response.Body.String(), `"raw_bytes"`) {
		t.Fatal("classification response exposed source bytes or text")
	}
}

func TestSyntheticSessionSourceSyncRequiresExplicitConfirmationAndReturnsMetadataOnly(t *testing.T) {
	store := evidence.NewStore()
	content := []byte("Synthetic only; content is copied to the persistent test ledger.")
	source, err := store.ImportWithScope(content, "synthetic-session.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("Store.ImportWithScope(synthetic source): %v", err)
	}
	span, err := store.CreateSpan(source.ID, 0, len(content))
	if err != nil {
		t.Fatalf("Store.CreateSpan(synthetic source): %v", err)
	}
	retired, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Retired terms", Value: "Synthetic retired value",
	})
	if err != nil {
		t.Fatalf("Store.AcceptAssertion(retired synthetic assertion): %v", err)
	}
	if _, err := store.RetractAssertion(retired.ID, retired.Version); err != nil {
		t.Fatalf("Store.RetractAssertion(synthetic assertion): %v", err)
	}
	accepted, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Synthetic terms", Value: "Synthetic approved value",
	})
	if err != nil {
		t.Fatalf("Store.AcceptAssertion(synthetic assertion): %v", err)
	}
	activity := &sourceFrontierAPIFake{}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, "127.0.0.1:8787", "http://127.0.0.1:5173")
	if err != nil {
		t.Fatalf("create local handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	path := "http://127.0.0.1:8787/api/v1/execution/source-frontier/import"
	post := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		request.Header.Set("Origin", "http://127.0.0.1:5173")
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	if response := post(`{"source_id":"` + source.ID + `","extraction_state":"pending","confirm_synthetic_only":false}`); response.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed source sync status = %d, want 400: %s", response.Code, response.Body.String())
	}
	if activity.syncCalls != 0 {
		t.Fatalf("source sync calls without confirmation = %d, want 0", activity.syncCalls)
	}
	sourceSyncRequest := func(projectID string, assertionVersion int) string {
		t.Helper()
		body, err := json.Marshal(map[string]any{
			"source_id": source.ID, "extraction_state": "failed", "confirm_synthetic_only": true,
			"expected_source_sha256": source.SHA256, "expected_filename": source.Filename,
			"expected_content_type":      source.ContentType,
			"expected_counterparty_hint": source.CounterpartyHint, "expected_project_id": projectID,
			"expected_agreement_id":        source.AgreementID,
			"expected_accepted_assertions": []map[string]any{{"assertion_id": accepted.ID, "version": assertionVersion}},
		})
		if err != nil {
			t.Fatalf("json.Marshal(source sync snapshot): %v", err)
		}
		return string(body)
	}
	if response := post(sourceSyncRequest(source.ProjectID, accepted.Version+1)); response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "accepted assertions changed after review") {
		t.Fatalf("stale accepted-assertion sync status/body = %d/%s, want 409 without copying", response.Code, response.Body.String())
	}
	if response := post(sourceSyncRequest("changed-project", accepted.Version)); response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "source or scope changed") {
		t.Fatalf("stale source-scope sync status/body = %d/%s, want 409 without copying", response.Code, response.Body.String())
	}
	if activity.syncCalls != 0 {
		t.Fatalf("stale reviewed snapshots reached the execution writer %d times, want 0", activity.syncCalls)
	}
	response := post(sourceSyncRequest(source.ProjectID, accepted.Version))
	if response.Code != http.StatusOK {
		t.Fatalf("confirmed source sync status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if activity.syncCalls != 1 || activity.syncedSource.SourceID != source.ID || string(activity.syncedSource.Content) != string(content) || activity.syncedState != "failed" || !activity.syncConfirmed {
		t.Fatalf("source sync handoff = calls %d, source %#v, state %q, confirmed %t", activity.syncCalls, activity.syncedSource, activity.syncedState, activity.syncConfirmed)
	}
	if len(activity.syncedAssertions) != 1 || activity.syncedAssertions[0].AssertionID != accepted.ID ||
		activity.syncedAssertions[0].Version != accepted.Version || activity.syncedAssertions[0].Value != accepted.Value ||
		activity.syncedAssertions[0].EvidenceSpanID != span.ID || activity.syncedAssertions[0].SpanQuote != span.Quote {
		t.Fatalf("accepted assertion handoff = %#v; want only exact active assertion version and span", activity.syncedAssertions)
	}
	var syncResponse execution.SyntheticSessionEvidenceImportResult
	if err := json.Unmarshal(response.Body.Bytes(), &syncResponse); err != nil {
		t.Fatalf("decode source and assertion sync response: %v", err)
	}
	if syncResponse.AssertionVersionsLinked != 1 || syncResponse.AssertionEvidenceSHA256 != strings.Repeat("a", 64) {
		t.Fatalf("source and assertion sync metadata = %#v; want one linked assertion and digest", syncResponse)
	}
	if strings.Contains(response.Body.String(), string(content)) || strings.Contains(response.Body.String(), accepted.Value) ||
		strings.Contains(response.Body.String(), `"raw_bytes"`) || strings.Contains(response.Body.String(), `"span_quote"`) {
		t.Fatal("source sync response exposed copied source or assertion evidence")
	}

	completePath := "http://127.0.0.1:8787/api/v1/execution/source-frontier/" + source.ID + "/extraction"
	complete := httptest.NewRequest(http.MethodPost, completePath, strings.NewReader(`{"confirm_synthetic_only":true,"confirm_extracted":true}`))
	complete.Header.Set("Origin", "http://127.0.0.1:5173")
	complete.Header.Set("Content-Type", "application/json")
	completeResponse := httptest.NewRecorder()
	handler.ServeHTTP(completeResponse, complete)
	if completeResponse.Code != http.StatusOK || activity.extractionCalls != 1 || activity.extractionID != source.ID || !activity.extractionYes || strings.Contains(completeResponse.Body.String(), string(content)) {
		t.Fatalf("extraction completion response/call = %d/%d/%q/%t %s", completeResponse.Code, activity.extractionCalls, activity.extractionID, activity.extractionYes, completeResponse.Body.String())
	}
}

func TestSyntheticSessionSourceSyncBlocksAcceptedEvidenceOnActiveReviewHold(t *testing.T) {
	store := evidence.NewStore()
	content := []byte("Synthetic baseline rate is USD 75 per hour.")
	baseline, err := store.ImportWithScope(content, "synthetic-held-baseline.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("Store.ImportWithScope(baseline): %v", err)
	}
	span, err := store.CreateSpan(baseline.ID, 0, len(content))
	if err != nil {
		t.Fatalf("Store.CreateSpan(baseline): %v", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", Value: "USD 75 per hour",
	})
	if err != nil {
		t.Fatalf("Store.AcceptAssertion(baseline): %v", err)
	}
	comparison, err := store.ImportWithScope([]byte("Synthetic amendment is under review."), "synthetic-held-comparison.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-synthetic", "agreement-synthetic")
	if err != nil {
		t.Fatalf("Store.ImportWithScope(comparison): %v", err)
	}
	if _, err := store.CompareSources(baseline.ID, comparison.ID); err != nil {
		t.Fatalf("Store.CompareSources(synthetic changed snapshots): %v", err)
	}
	if _, err := store.PlaceAssertionReviewHold(baseline.ID, comparison.ID, assertion.ID, assertion.Version); err != nil {
		t.Fatalf("Store.PlaceAssertionReviewHold(synthetic assertion): %v", err)
	}

	activity := &sourceFrontierAPIFake{}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, "127.0.0.1:8787", "http://127.0.0.1:5173")
	if err != nil {
		t.Fatalf("create local handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/source-frontier/import",
		strings.NewReader(`{"source_id":"`+baseline.ID+`","extraction_state":"extracted","confirm_synthetic_only":true}`))
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "held for owner review") {
		t.Fatalf("sync of actively held assertion status/body = %d/%s, want 409 with hold explanation", response.Code, response.Body.String())
	}
	if activity.syncCalls != 0 || strings.Contains(response.Body.String(), string(content)) {
		t.Fatalf("held assertion sync calls/body = %d/%s, want no copy and no source text", activity.syncCalls, response.Body.String())
	}
}

func TestDraftPreviewShowsExactBlockingSourceAndClassificationUpdatesThatPreview(t *testing.T) {
	store := evidence.NewStore()
	content := []byte("Synthetic hourly rate: USD 75.25 per hour")
	sessionSource, err := store.ImportWithScope(content, "synthetic-project-rate.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-alpha", "agreement-shared")
	if err != nil {
		t.Fatalf("Store.ImportWithScope(synthetic source): %v", err)
	}
	span, err := store.CreateSpan(sessionSource.ID, 0, len(content))
	if err != nil {
		t.Fatalf("Store.CreateSpan(synthetic source): %v", err)
	}
	assertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-alpha", AgreementID: "agreement-shared",
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("Store.AcceptAssertion(synthetic scope): %v", err)
	}
	proofText := []byte("Synthetic alternate agreement scope.")
	proofSource, err := store.ImportWithScope(proofText, "synthetic-alternate-scope.txt", "text/plain; charset=utf-8", "Synthetic Client", "project-beta", "agreement-other")
	if err != nil {
		t.Fatalf("Store.ImportWithScope(alternate scope proof): %v", err)
	}
	proofSpan, err := store.CreateSpan(proofSource.ID, 0, len(proofText))
	if err != nil {
		t.Fatalf("Store.CreateSpan(alternate scope proof): %v", err)
	}
	proofAssertion, err := store.AcceptAssertion(evidence.AssertionInput{
		SpanID: proofSpan.ID, ProjectID: "project-beta", AgreementID: "agreement-other",
		Predicate: "Alternative classification scope", Value: "Synthetic beta agreement",
		ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("Store.AcceptAssertion(alternate scope proof): %v", err)
	}
	activity := &sourceFrontierAPIFake{
		snapshot: execution.SourceFrontierSnapshot{Sources: []execution.SourceFrontierEntry{
			{SourceID: "src_pending_project", SourceSHA256: strings.Repeat("c", 64), Filename: "pending-project.txt", ExtractionState: "pending", ProjectID: "project-alpha", SessionImported: true},
			{SourceID: "src_other_agreement", SourceSHA256: strings.Repeat("d", 64), Filename: "other-agreement.txt", ExtractionState: "failed", ProjectID: "project-alpha", AgreementID: "agreement-other", SessionImported: true},
		}, Limit: 100, ReadOnly: true},
		classified: execution.SourceFrontierEntry{SourceID: "src_pending_project", SourceSHA256: strings.Repeat("c", 64), Filename: "pending-project.txt", ExtractionState: "pending", ProjectID: "project-beta", AgreementID: "agreement-other", SessionImported: true, ClassificationVersion: 1, ScopeProofReceiptID: "ssp_synthetic_test_receipt", ScopeProofStatus: "recorded"},
	}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, "127.0.0.1:8787", "http://127.0.0.1:5173")
	if err != nil {
		t.Fatalf("create local handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	previewBody, err := json.Marshal(validPreviewRequest(assertion))
	if err != nil {
		t.Fatalf("marshal synthetic preview: %v", err)
	}
	preview := func() draftPreviewResponse {
		request := localWriteRequest(http.MethodPost, "/api/v1/execution/drafts/preview", string(previewBody))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("draft preview status = %d: %s", response.Code, response.Body.String())
		}
		var result draftPreviewResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode draft preview: %v", err)
		}
		return result
	}
	initial := preview()
	if initial.SourceFrontierStatus != "checked" || len(initial.BlockingSources) != 1 || initial.BlockingSources[0].SourceID != "src_pending_project" || initial.BlockingSources[0].MatchedProject != "project-alpha" {
		t.Fatalf("initial draft source blockers = %#v (frontier %s); want the matching project source and not the other agreement", initial.BlockingSources, initial.SourceFrontierStatus)
	}

	classificationURL := "http://127.0.0.1:8787/api/v1/execution/source-frontier/src_pending_project/classification"
	legacyClassification := httptest.NewRequest(http.MethodPost, classificationURL,
		strings.NewReader(`{"project_id":"project-beta","agreement_id":"agreement-other","confirm":true}`))
	legacyClassification.Header.Set("Origin", "http://127.0.0.1:5173")
	legacyClassification.Header.Set("Content-Type", "application/json")
	legacyResponse := httptest.NewRecorder()
	handler.ServeHTTP(legacyResponse, legacyClassification)
	if legacyResponse.Code != http.StatusBadRequest || activity.classifyCalls != 0 {
		t.Fatalf("renderer-supplied classification = %d/%d %s; want 400 and no classifier call", legacyResponse.Code, activity.classifyCalls, legacyResponse.Body.String())
	}
	stillBlocked := preview()
	if len(stillBlocked.BlockingSources) != 1 || stillBlocked.BlockingSources[0].SourceID != "src_pending_project" {
		t.Fatalf("preview after rejected owner-entered IDs = %+v; want original blocker preserved", stillBlocked.BlockingSources)
	}
	classification := httptest.NewRequest(http.MethodPost, classificationURL,
		strings.NewReader(verifiedSourceScopeClassificationBody(t, proofAssertion)))
	classification.Header.Set("Origin", "http://127.0.0.1:5173")
	classification.Header.Set("Content-Type", "application/json")
	classificationResponse := httptest.NewRecorder()
	handler.ServeHTTP(classificationResponse, classification)
	if classificationResponse.Code != http.StatusOK {
		t.Fatalf("source classification status = %d: %s", classificationResponse.Code, classificationResponse.Body.String())
	}
	if activity.classifyCalls != 1 || activity.lastProjectID != proofAssertion.ProjectID || activity.lastAgreementID != proofAssertion.AgreementID {
		t.Fatalf("verified classification was sent %d times to %q/%q; want exact assertion-derived scope", activity.classifyCalls, activity.lastProjectID, activity.lastAgreementID)
	}
	updated := preview()
	if len(updated.BlockingSources) != 0 || updated.SourceFrontierStatus != "checked" {
		t.Fatalf("preview after source reclassification = %#v/%s; want no matching source", updated.BlockingSources, updated.SourceFrontierStatus)
	}
}

func TestExecutionSourceFrontierAPIFailsClosedWhenLedgerIsQuarantined(t *testing.T) {
	activity := &sourceFrontierAPIFake{listErr: execution.ErrLedgerQuarantined}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, "127.0.0.1:8787", "http://127.0.0.1:5173")
	if err != nil {
		t.Fatalf("create local handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/source-frontier", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "quarantined") {
		t.Fatalf("quarantined frontier status/body = %d/%s, want conflict and explanation", response.Code, response.Body.String())
	}
}

func TestExecutionSourceFrontierAPIRejectsCorruptScopeHistory(t *testing.T) {
	activity := &sourceFrontierAPIFake{
		listErr:     execution.ErrExecutionReceiptIntegrity,
		classifyErr: execution.ErrExecutionReceiptIntegrity,
	}
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		activity, "127.0.0.1:8787", "http://127.0.0.1:5173")
	if err != nil {
		t.Fatalf("create local handler: %v", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	get := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/source-frontier", nil)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, get)
	if getResponse.Code != http.StatusConflict || !strings.Contains(getResponse.Body.String(), "history") || !strings.Contains(getResponse.Body.String(), "invalid") {
		t.Fatalf("corrupt-history frontier status/body = %d/%s, want safe 409", getResponse.Code, getResponse.Body.String())
	}
	post := httptest.NewRequest(http.MethodPost,
		"http://127.0.0.1:8787/api/v1/execution/source-frontier/src_synthetic_pending/classification",
		strings.NewReader(`{"assertion_id":"assertion-synthetic","assertion_version":1,"confirm_exact_assertion_scope":true}`))
	post.Header.Set("Origin", "http://127.0.0.1:5173")
	post.Header.Set("Content-Type", "application/json")
	postResponse := httptest.NewRecorder()
	handler.ServeHTTP(postResponse, post)
	if postResponse.Code != http.StatusConflict || !strings.Contains(postResponse.Body.String(), "history is invalid") || activity.classifyCalls != 0 {
		t.Fatalf("corrupt-history classification status/body/calls = %d/%s/%d, want safe 409 before any classification call", postResponse.Code, postResponse.Body.String(), activity.classifyCalls)
	}
}

func TestLegacySyntheticSourceImportDropsRendererScopeUntilExtracted(t *testing.T) {
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	handler := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(), nil,
		ledger, nil, nil, "127.0.0.1:8787", "http://127.0.0.1:5173")
	handler = qualifyAPIHandlerForTest(handler)

	importOne := func(name, state string) execution.SourceFrontierEntry {
		t.Helper()
		source := importWorkflowSource(t, handler, name, "renderer-project", "renderer-agreement", "Synthetic source with renderer-entered IDs.")
		body := mustMarshalWorkflowJSON(t, map[string]any{
			"source_id": source.ID, "extraction_state": state, "confirm_synthetic_only": true,
			"expected_source_sha256": source.SHA256, "expected_filename": source.Filename,
			"expected_content_type": source.ContentType, "expected_counterparty_hint": source.CounterpartyHint,
			"expected_project_id": source.ProjectID, "expected_agreement_id": source.AgreementID,
			"expected_accepted_assertions": []map[string]any{},
		})
		response := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/source-frontier/import", body)
		if response.Code != http.StatusOK {
			t.Fatalf("legacy source import(%s) = %d %s, want 200", state, response.Code, response.Body.String())
		}
		var result execution.SyntheticSessionEvidenceImportResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode legacy source import(%s): %v", state, err)
		}
		return result.Source
	}

	pending := importOne("synthetic-renderer-pending.txt", "pending")
	failed := importOne("synthetic-renderer-failed.txt", "failed")
	extracted := importOne("synthetic-renderer-extracted.txt", "extracted")
	if pending.ProjectID != "" || pending.AgreementID != "" || failed.ProjectID != "" || failed.AgreementID != "" {
		t.Fatalf("unresolved legacy imports retained renderer scope: pending=%+v failed=%+v", pending, failed)
	}
	if extracted.ProjectID != "renderer-project" || extracted.AgreementID != "renderer-agreement" {
		t.Fatalf("extracted import scope = %q/%q, want existing extracted-source scope preserved", extracted.ProjectID, extracted.AgreementID)
	}
	frontier, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil || len(frontier.Sources) != 2 {
		t.Fatalf("ListUnresolvedSourceFrontier = %+v, %v; want only pending and failed sources", frontier, err)
	}
	for _, source := range frontier.Sources {
		if source.ProjectID != "" || source.AgreementID != "" {
			t.Errorf("persisted unresolved source %q narrowed by renderer scope: %q/%q", source.SourceID, source.ProjectID, source.AgreementID)
		}
	}
}
