package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestVerifiedSourceClassificationKeepsFailedAndPendingDraftBlocks(t *testing.T) {
	for _, extractionState := range []string{"pending", "failed"} {
		t.Run(extractionState, func(t *testing.T) {
			store := evidence.NewStore()
			ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
			if err != nil {
				t.Fatalf("execution.OpenLedger(%s): %v", extractionState, err)
			}
			t.Cleanup(func() { _ = ledger.Close() })
			baseHandler, classificationHandler := newVerifiedScopeTestHandlers(t, store, ledger, true)

			alphaSource, alphaAssertion := createAcceptedScopeAssertionWithoutLedger(t, baseHandler, "alpha", "agreement-alpha")
			unscopedImport := unscopedSyncWorkflowSource(t, classificationHandler, alphaSource, extractionState,
				[]sourceAssertionVersion{{AssertionID: alphaAssertion.ID, Version: alphaAssertion.Version}})
			if unscopedImport.Source.SourceID != alphaSource.ID || unscopedImport.Source.ExtractionState != extractionState ||
				unscopedImport.Source.ProjectID != "" || unscopedImport.Source.AgreementID != "" || !unscopedImport.Source.SessionImported ||
				unscopedImport.AssertionVersionsLinked != 1 {
				t.Fatalf("POST import-unscoped(%s source with owner-entered scope) = %+v; want exact ID, accepted assertion link, blank source scope, and unchanged extraction", extractionState, unscopedImport)
			}
			betaAssertion := createAcceptedScopeAssertion(t, baseHandler, store, ledger, "beta", "agreement-beta")
			pendingText := "Synthetic agreement. The exact scope is recorded here for owner review."
			pendingSource := alphaSource

			alphaDraft := validPreviewRequest(alphaAssertion)
			alphaBefore := previewWorkflowDraft(t, baseHandler, alphaDraft)
			if len(alphaBefore.BlockingSources) != 1 || alphaBefore.BlockingSources[0].SourceID != pendingSource.ID ||
				alphaBefore.BlockingSources[0].ExtractionState != extractionState || alphaBefore.CanApprove {
				t.Fatalf("previewInvoiceDraft(unscoped %s source, alpha operation) = %+v, want exact fail-closed source blocker", extractionState, alphaBefore)
			}
			alphaDraft.OperationID = alphaBefore.Preview.CandidateOperationID

			betaDraft := validPreviewRequest(betaAssertion)
			betaBefore := previewWorkflowDraft(t, baseHandler, betaDraft)
			if len(betaBefore.BlockingSources) != 1 || betaBefore.BlockingSources[0].SourceID != pendingSource.ID {
				t.Fatalf("previewInvoiceDraft(unscoped %s source, beta operation) = %+v, want unscoped import to block unrelated scope too", extractionState, betaBefore.BlockingSources)
			}
			betaDraft.OperationID = betaBefore.Preview.CandidateOperationID

			unproven := apiJSON(t, classificationHandler, http.MethodPost,
				"/api/v1/execution/source-frontier/"+pendingSource.ID+"/verified-classification",
				mustMarshalWorkflowJSON(t, map[string]any{
					"assertion_id": alphaAssertion.ID, "assertion_version": alphaAssertion.Version,
					"confirm_exact_assertion_scope": true, "project_id": "project-invented",
				}))
			if unproven.Code != http.StatusBadRequest {
				t.Fatalf("POST verified-classification(with renderer project_id) = %d %s, want 400 strict-body rejection", unproven.Code, unproven.Body.String())
			}
			missing := apiJSON(t, classificationHandler, http.MethodPost,
				"/api/v1/execution/source-frontier/"+pendingSource.ID+"/verified-classification",
				`{"assertion_id":"ast_missing_synthetic","assertion_version":1,"confirm_exact_assertion_scope":true}`)
			if missing.Code != http.StatusNotFound {
				t.Fatalf("POST verified-classification(missing assertion) = %d %s, want 404 without a scope mutation", missing.Code, missing.Body.String())
			}
			assertSourceClassificationUnchanged(t, ledger, pendingSource.ID, extractionState)

			classifiedResponse := apiJSON(t, classificationHandler, http.MethodPost,
				"/api/v1/execution/source-frontier/"+pendingSource.ID+"/verified-classification",
				mustMarshalWorkflowJSON(t, map[string]any{
					"assertion_id": alphaAssertion.ID, "assertion_version": alphaAssertion.Version,
					"confirm_exact_assertion_scope": true,
				}))
			if classifiedResponse.Code != http.StatusOK {
				t.Fatalf("POST verified-classification(%s, accepted assertion) = %d %s, want 200", extractionState, classifiedResponse.Code, classifiedResponse.Body.String())
			}
			var classified verifiedSourceScopeClassificationResponse
			if err := json.Unmarshal(classifiedResponse.Body.Bytes(), &classified); err != nil {
				t.Fatalf("decode verified source-scope classification: %v", err)
			}
			if classified.Source.SourceID != pendingSource.ID || classified.Source.ExtractionState != extractionState ||
				classified.Source.ProjectID != "project-alpha" || classified.Source.AgreementID != "agreement-alpha" ||
				classified.Source.ClassificationVersion != 1 || classified.Proof.AssertionID != alphaAssertion.ID ||
				classified.Proof.AssertionVersion != alphaAssertion.Version || classified.Proof.ProjectID != "project-alpha" ||
				classified.Proof.AgreementID != "agreement-alpha" || classified.Proof.ProofSHA256 == "" {
				t.Fatalf("POST verified-classification response = %+v, want exact accepted scope proof and unchanged %s status", classified, extractionState)
			}
			if strings.Contains(classifiedResponse.Body.String(), pendingText) || strings.Contains(classifiedResponse.Body.String(), "The accepted assertion says") {
				t.Fatal("verified-classification response exposed source text, assertion value, or quote")
			}

			alphaAfter := previewWorkflowDraft(t, baseHandler, alphaDraft)
			if alphaAfter.Preview.CandidateOperationID != alphaBefore.Preview.CandidateOperationID ||
				alphaAfter.SourceFrontierStatus != "checked" || len(alphaAfter.BlockingSources) != 1 ||
				alphaAfter.BlockingSources[0].SourceID != pendingSource.ID ||
				alphaAfter.BlockingSources[0].ExtractionState != extractionState || alphaAfter.CanApprove {
				t.Fatalf("previewInvoiceDraft(same alpha operation after classification) = candidate %q status %q blockers %+v can_approve=%t; want same candidate still blocked as %s", alphaAfter.Preview.CandidateOperationID, alphaAfter.SourceFrontierStatus, alphaAfter.BlockingSources, alphaAfter.CanApprove, extractionState)
			}
			betaAfter := previewWorkflowDraft(t, baseHandler, betaDraft)
			if betaAfter.Preview.CandidateOperationID != betaBefore.Preview.CandidateOperationID || len(betaAfter.BlockingSources) != 0 ||
				betaAfter.SourceFrontierStatus != "checked" {
				t.Fatalf("previewInvoiceDraft(same beta operation after alpha classification) = candidate %q status %q blockers %+v; want unrelated scope unblocked by the proven narrow classification", betaAfter.Preview.CandidateOperationID, betaAfter.SourceFrontierStatus, betaAfter.BlockingSources)
			}
			assertSourceScopeClassified(t, ledger, pendingSource.ID, extractionState, "project-alpha", "agreement-alpha")

			activity, err := ledger.ListOperationActivity(context.Background(), 10)
			if err != nil || len(activity) != 0 {
				t.Fatalf("execution.Ledger.ListOperationActivity(after classified preview) = %+v, %v; want no reservation or provider attempt", activity, err)
			}
		})
	}
}

func TestVerifiedSourceClassificationRejectsUnavailableOwnerAuthorization(t *testing.T) {
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(owner authorization): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	_, classificationHandler := newVerifiedScopeTestHandlers(t, store, ledger, false)
	response := apiJSON(t, classificationHandler, http.MethodPost,
		"/api/v1/execution/source-frontier/src_synthetic_pending/verified-classification",
		`{"assertion_id":"ast_synthetic_01","assertion_version":1,"confirm_exact_assertion_scope":true}`)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "OS-backed user verification") {
		t.Fatalf("POST verified-classification(without owner authorization) = %d %s, want 409 protected owner-gate denial", response.Code, response.Body.String())
	}
}

func TestVerifiedSourceClassificationBindsTargetAndAssertionEvidenceSeparately(t *testing.T) {
	_, baseHandler, classificationHandler, ledger, assertion := verifiedScopeAssertionFixture(t)
	target := importWorkflowSource(t, baseHandler, "synthetic-target-with-separate-scope-proof.txt", "", "", "Synthetic pending attachment that requires an owner-proven scope.")
	if imported := syncWorkflowSource(t, baseHandler, target.ID, "failed"); imported.Source.ProjectID != "" || imported.Source.AgreementID != "" {
		t.Fatalf("unscoped target import = %+v; want blank project/agreement before verified classification", imported.Source)
	}
	response := verifiedClassifyRequest(t, classificationHandler, target.ID, assertion.ID, assertion.Version)
	if response.Code != http.StatusOK {
		t.Fatalf("verifiedClassifyRequest(target=%s assertionSource=%s) = %d %s; want exact separate target/evidence binding", target.ID, assertion.SourceID, response.Code, response.Body.String())
	}
	var result verifiedSourceScopeClassificationResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode verified target/evidence classification: %v", err)
	}
	if result.Source.SourceID != target.ID || result.Source.SourceSHA256 != target.SHA256 ||
		result.Source.ExtractionState != "failed" || result.Source.ProjectID != assertion.ProjectID ||
		result.Source.AgreementID != assertion.AgreementID || result.Source.ScopeProofReceiptID == "" ||
		result.Source.ScopeProofStatus != "recorded" || result.Proof.ClassifiedSourceID != target.ID ||
		result.Proof.ClassifiedSourceSHA != target.SHA256 || result.Proof.EvidenceSourceID != assertion.SourceID ||
		result.Proof.EvidenceSourceSHA != assertion.SourceSHA256 || result.Proof.EvidenceSpanID != assertion.EvidenceSpanID {
		t.Fatalf("classified source + proof = %+v, want separate target and accepted assertion evidence refs", result)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SourceScopeProofReceiptsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after separate source classification) = %+v, %v; want one linked scope proof receipt", verification, err)
	}
}

func TestRetractionAfterClassificationInvalidatesProofBeforeDraftReservation(t *testing.T) {
	store, baseHandler, _, ledger, scopeAssertion := verifiedScopeAssertionFixture(t)
	_, draftAssertion := createAcceptedScopeAssertionWithoutLedger(t, baseHandler, "beta", "agreement-beta")
	target := importWorkflowSource(t, baseHandler, "synthetic-target-awaiting-scope.txt", "", "", "Synthetic failed attachment with no trusted project scope.")
	if imported := syncWorkflowSource(t, baseHandler, target.ID, "failed"); imported.Source.ProjectID != "" || imported.Source.AgreementID != "" {
		t.Fatalf("target import before classification = %+v; want unscoped failed source", imported.Source)
	}
	_, classificationHandler := newVerifiedScopeTestHandlers(t, store, ledger, true)
	classified := verifiedClassifyRequest(t, classificationHandler, target.ID, scopeAssertion.ID, scopeAssertion.Version)
	if classified.Code != http.StatusOK {
		t.Fatalf("verified scope classification = %d %s; want proof-bound classification", classified.Code, classified.Body.String())
	}

	draft := validPreviewRequest(draftAssertion)
	initial := previewWorkflowDraft(t, baseHandler, draft)
	if initial.SourceFrontierStatus != "checked" || len(initial.BlockingSources) != 0 {
		t.Fatalf("draft preview while exact classification proof is current = frontier %q blockers %+v; want the different project unblocked", initial.SourceFrontierStatus, initial.BlockingSources)
	}
	draft.OperationID = initial.Preview.CandidateOperationID

	if _, err := store.RetractAssertion(scopeAssertion.ID, scopeAssertion.Version); err != nil {
		t.Fatalf("retract classification assertion after proof receipt: %v", err)
	}
	reservation := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: initial.Preview.PayloadSHA256, ExpectedAccountReference: initial.Preview.AccountReference, ExpectedEvidenceSHA256: initial.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	response := apiJSON(t, baseHandler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	var conflict draftReservationFrontierConflict
	if response.Code != http.StatusConflict || json.Unmarshal(response.Body.Bytes(), &conflict) != nil ||
		conflict.ErrorCode != "source_frontier_blocked" || conflict.SourceFrontierStatus != "checked" ||
		len(conflict.BlockingSources) != 1 || conflict.BlockingSources[0].SourceID != target.ID ||
		conflict.BlockingSources[0].ExtractionState != "failed" || conflict.BlockingSources[0].ProjectID != "" {
		t.Fatalf("reserve after classification assertion retraction = %d/%+v/%s; want exact source blocked unscoped before reservation", response.Code, conflict, response.Body.String())
	}
	activity, err := ledger.ListOperationActivity(context.Background(), execution.OperationActivityLimit)
	if err != nil || len(activity) != 0 {
		t.Fatalf("operation activity after stale proof reservation refusal = %+v, %v; want no operation, approval, or provider attempt", activity, err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SourceScopeProofReceiptsChecked != 1 || verification.SourceScopeProofInvalidationsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after retraction) = %+v, %v; want linked receipt and append-only invalidation", verification, err)
	}
}

func TestEvidenceHoldAfterClassificationInvalidatesProofBeforeDraftReservation(t *testing.T) {
	store, baseHandler, _, ledger, scopeAssertion := verifiedScopeAssertionFixture(t)
	_, draftAssertion := createAcceptedScopeAssertionWithoutLedger(t, baseHandler, "beta-hold", "agreement-beta")
	target := importWorkflowSource(t, baseHandler, "synthetic-target-held-after-classification.txt", "", "", "Synthetic failed attachment with no trusted project scope.")
	if imported := syncWorkflowSource(t, baseHandler, target.ID, "failed"); imported.Source.ProjectID != "" || imported.Source.AgreementID != "" {
		t.Fatalf("target import before classification = %+v; want unscoped failed source", imported.Source)
	}
	_, classificationHandler := newVerifiedScopeTestHandlers(t, store, ledger, true)
	classified := verifiedClassifyRequest(t, classificationHandler, target.ID, scopeAssertion.ID, scopeAssertion.Version)
	if classified.Code != http.StatusOK {
		t.Fatalf("verified scope classification = %d %s; want proof-bound classification", classified.Code, classified.Body.String())
	}

	comparison := importWorkflowSource(t, baseHandler, "synthetic-scope-proof-comparison.txt", "project-alpha", "agreement-alpha", "Synthetic changed comparison source.")
	if _, err := store.PlaceAssertionReviewHold(scopeAssertion.SourceID, comparison.ID, scopeAssertion.ID, scopeAssertion.Version); err != nil {
		t.Fatalf("place owner review hold after classification: %v", err)
	}
	draft := validPreviewRequest(draftAssertion)
	initial := previewWorkflowDraft(t, baseHandler, draft)
	if initial.SourceFrontierStatus != "checked" || len(initial.BlockingSources) != 1 ||
		initial.BlockingSources[0].SourceID != target.ID || initial.BlockingSources[0].ProjectID != "" {
		t.Fatalf("draft preview after assertion hold = status %q blockers %+v; want held proof invalidated and target unscoped", initial.SourceFrontierStatus, initial.BlockingSources)
	}
	draft.OperationID = initial.Preview.CandidateOperationID
	reservation := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: initial.Preview.PayloadSHA256, ExpectedAccountReference: initial.Preview.AccountReference, ExpectedEvidenceSHA256: initial.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	response := apiJSON(t, baseHandler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	var conflict draftReservationFrontierConflict
	if response.Code != http.StatusConflict || json.Unmarshal(response.Body.Bytes(), &conflict) != nil ||
		conflict.ErrorCode != "source_frontier_blocked" || len(conflict.BlockingSources) != 1 ||
		conflict.BlockingSources[0].SourceID != target.ID || conflict.BlockingSources[0].ProjectID != "" {
		t.Fatalf("reserve after assertion hold = %d/%+v/%s; want exact target blocked unscoped before reservation", response.Code, conflict, response.Body.String())
	}
	activity, err := ledger.ListOperationActivity(context.Background(), execution.OperationActivityLimit)
	if err != nil || len(activity) != 0 {
		t.Fatalf("operation activity after held-proof reservation refusal = %+v, %v; want no operation, approval, or provider attempt", activity, err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.SourceScopeProofReceiptsChecked != 1 || verification.SourceScopeProofInvalidationsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after hold) = %+v, %v; want linked receipt and append-only invalidation", verification, err)
	}
}

func TestVerifiedSourceClassificationRejectsRetractedOrHeldAssertion(t *testing.T) {
	t.Run("retracted", func(t *testing.T) {
		store, baseHandler, classificationHandler, ledger, assertion := verifiedScopeAssertionFixture(t)
		if _, err := store.RetractAssertion(assertion.ID, assertion.Version); err != nil {
			t.Fatalf("evidence.Store.RetractAssertion(%s, %d): %v", assertion.ID, assertion.Version, err)
		}
		pendingSource := importWorkflowSource(t, baseHandler, "synthetic-retracted-target.txt", "", "", "Synthetic pending source.")
		_ = syncWorkflowSource(t, baseHandler, pendingSource.ID, "pending")
		response := verifiedClassifyRequest(t, classificationHandler, pendingSource.ID, assertion.ID, assertion.Version)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "retracted") {
			t.Fatalf("verifiedClassifyRequest(retracted assertion) = %d %s, want fail-closed conflict", response.Code, response.Body.String())
		}
		assertSourceClassificationUnchanged(t, ledger, pendingSource.ID, "pending")
	})
	t.Run("held", func(t *testing.T) {
		store, baseHandler, classificationHandler, ledger, assertion := verifiedScopeAssertionFixture(t)
		comparisonText := "Synthetic changed comparison source."
		comparison := importWorkflowSource(t, baseHandler, "synthetic-comparison.txt", "project-alpha", "agreement-alpha", comparisonText)
		if _, err := store.PlaceAssertionReviewHold(assertion.SourceID, comparison.ID, assertion.ID, assertion.Version); err != nil {
			t.Fatalf("evidence.Store.PlaceAssertionReviewHold(%s): %v", assertion.ID, err)
		}
		pendingSource := importWorkflowSource(t, baseHandler, "synthetic-held-target.txt", "", "", "Synthetic pending source.")
		_ = syncWorkflowSource(t, baseHandler, pendingSource.ID, "failed")
		response := verifiedClassifyRequest(t, classificationHandler, pendingSource.ID, assertion.ID, assertion.Version)
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "held for owner review") {
			t.Fatalf("verifiedClassifyRequest(held assertion) = %d %s, want fail-closed conflict", response.Code, response.Body.String())
		}
		assertSourceClassificationUnchanged(t, ledger, pendingSource.ID, "failed")
	})
}

func newVerifiedScopeTestHandlers(t *testing.T, store *evidence.Store, ledger *execution.Ledger, authorized bool) (http.Handler, http.Handler) {
	t.Helper()
	base := newHandlerWithIdentity(store, agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		learning.NewOllama(), nil, ledger, execution.NewPayPalSandboxIdentityLinker(ledger), nil,
		"127.0.0.1:8787", "http://127.0.0.1:5173")
	if authorized {
		base = qualifyAPIHandlerForTest(base)
	}
	closeable, ok := base.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("newHandlerWithIdentity() did not expose its API instance to the isolated test subhandler")
	}
	mux := http.NewServeMux()
	closeable.api.RegisterVerifiedSourceScopeClassificationRoutes(mux)
	classification := closeable.api.localOnly(mux, "127.0.0.1:8787", "http://127.0.0.1:5173")
	return base, classification
}

func createAcceptedScopeAssertion(t *testing.T, handler http.Handler, store *evidence.Store, ledger *execution.Ledger, suffix, agreementID string) evidence.Assertion {
	t.Helper()
	source, assertion := createAcceptedScopeAssertionWithoutLedger(t, handler, suffix, agreementID)
	if got := syncWorkflowSource(t, handler, source.ID, "extracted"); got.AssertionVersionsLinked != 1 {
		t.Fatalf("syncWorkflowSource(scope assertion %s) = %+v, want one exact linked assertion", suffix, got)
	}
	return assertion
}

func createAcceptedScopeAssertionWithoutLedger(t *testing.T, handler http.Handler, suffix, agreementID string) (evidence.Source, evidence.Assertion) {
	t.Helper()
	text := "Synthetic agreement. The exact scope is recorded here for owner review."
	source := importWorkflowSource(t, handler, "synthetic-scope-"+suffix+".txt", "project-"+suffix, agreementID, text)
	span := createWorkflowSpan(t, handler, source.ID, len(text))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-" + suffix, AgreementID: agreementID,
		Predicate: "Synthetic scope", Value: "Synthetic scope recorded", ValidFrom: "2026-01-01",
	})
	return source, assertion
}

func verifiedScopeAssertionFixture(t *testing.T) (*evidence.Store, http.Handler, http.Handler, *execution.Ledger, evidence.Assertion) {
	t.Helper()
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(verified scope assertion): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	baseHandler, classificationHandler := newVerifiedScopeTestHandlers(t, store, ledger, true)
	assertion := createAcceptedScopeAssertion(t, baseHandler, store, ledger, "alpha", "agreement-alpha")
	return store, baseHandler, classificationHandler, ledger, assertion
}

func verifiedClassifyRequest(t *testing.T, handler http.Handler, sourceID, assertionID string, version int) *httptest.ResponseRecorder {
	t.Helper()
	return apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/source-frontier/"+sourceID+"/verified-classification",
		mustMarshalWorkflowJSON(t, map[string]any{
			"assertion_id": assertionID, "assertion_version": version, "confirm_exact_assertion_scope": true,
		}))
}

func unscopedSyncWorkflowSource(t *testing.T, handler http.Handler, source evidence.Source, extractionState string, assertions []sourceAssertionVersion) execution.SyntheticSessionEvidenceImportResult {
	t.Helper()
	body := mustMarshalWorkflowJSON(t, map[string]any{
		"source_id": source.ID, "extraction_state": extractionState, "confirm_synthetic_only": true,
		"expected_source_sha256": source.SHA256, "expected_filename": source.Filename,
		"expected_content_type": source.ContentType, "expected_counterparty_hint": source.CounterpartyHint,
		"expected_project_id": source.ProjectID, "expected_agreement_id": source.AgreementID,
		"expected_accepted_assertions": assertions,
	})
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/source-frontier/import-unscoped", body)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/execution/source-frontier/import-unscoped(%s) = %d %s, want 200", source.ID, response.Code, response.Body.String())
	}
	var result execution.SyntheticSessionEvidenceImportResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode unscoped session-source import result: %v", err)
	}
	return result
}

func assertSourceClassificationUnchanged(t *testing.T, ledger *execution.Ledger, sourceID, extractionState string) {
	t.Helper()
	snapshot, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil {
		t.Fatalf("execution.Ledger.ListUnresolvedSourceFrontier(%s) = error %v", sourceID, err)
	}
	entry, found := findUnresolvedSource(snapshot, sourceID)
	if !found || entry.ExtractionState != extractionState || entry.ClassificationVersion != 0 || entry.ProjectID != "" || entry.AgreementID != "" {
		t.Fatalf("execution.Ledger.ListUnresolvedSourceFrontier(%s) entry = %+v, want unchanged unscoped %s source", sourceID, entry, extractionState)
	}
}

func assertSourceScopeClassified(t *testing.T, ledger *execution.Ledger, sourceID, extractionState, projectID, agreementID string) {
	t.Helper()
	snapshot, err := ledger.ListUnresolvedSourceFrontier(context.Background())
	if err != nil {
		t.Fatalf("execution.Ledger.ListUnresolvedSourceFrontier(%s) = error %v", sourceID, err)
	}
	entry, found := findUnresolvedSource(snapshot, sourceID)
	if !found || entry.ExtractionState != extractionState || entry.ClassificationVersion != 1 ||
		entry.ProjectID != projectID || entry.AgreementID != agreementID {
		t.Fatalf("execution.Ledger.ListUnresolvedSourceFrontier(%s) entry = %+v, want scoped %s source with unchanged extraction state", sourceID, entry, extractionState)
	}
}
