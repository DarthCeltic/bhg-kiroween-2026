//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestSyntheticProofClassifiedDraftReconcileAndAmendment joins the unscoped
// source-proof flow to reservation, exact owner-action approval, one fake
// DRAFT create, read-only UNKNOWN reconciliation, and amendment rejection.
// It is test-authenticator and fake-provider evidence, not installed-product,
// real-owner, PayPal, protected-storage, or dispatch-gate qualification.
func TestSyntheticProofClassifiedDraftReconcileAndAmendment(t *testing.T) {
	ctx := context.Background()
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(proof-classified draft integration): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	handler := newSyntheticSourceToResultHandler(store, ledger)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("synthetic API handler type = %T; want closeable handler", handler)
	}
	t.Cleanup(closeable.Close)
	identity, ok := closeable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("PayPal test adapter type = %T; want synthetic source-to-result identity", closeable.api.paypalIdentity)
	}

	const projectID = "project-proof-classified"
	const agreementID = "agreement-proof-classified"
	initial := createProofClassifiedSyntheticSource(t, handler, "synthetic-proof-classified-agreement.txt",
		"Synthetic agreement. Rate is USD 75.25 per hour.", projectID, agreementID,
		"Rate is USD 75.25 per hour.", "Hourly rate", "USD 75.25 per hour", "")

	staleDraft, stalePreview, staleReview, staleApproval, staleNonce :=
		reserveAndApproveProofClassifiedDraft(t, handler, initial.assertion, "2026-11-07", "75.25", 1)
	if stalePreview.Evidence[0].SourceSHA != initial.source.SHA256 || staleReview.OperationID != staleDraft.OperationID ||
		staleApproval.OperationID != staleDraft.OperationID || staleNonce == "" {
		t.Fatalf("unused exact draft approval is not bound to initial evidence: draft=%+v preview=%+v review=%+v approval=%+v",
			staleDraft, stalePreview, staleReview, staleApproval)
	}
	assertExactApprovalReadiness(t, handler, staleDraft.OperationID, "current")

	unknownDraft, unknownPreview, unknownReview, unknownApproval, unknownNonce :=
		reserveAndApproveProofClassifiedDraft(t, handler, initial.assertion, "2026-11-06", "75.25", 2)
	if unknownPreview.Evidence[0].SourceID != initial.source.ID || unknownPreview.Evidence[0].SourceSHA != initial.source.SHA256 ||
		unknownPreview.Evidence[0].Version != initial.assertion.Version || unknownPreview.Evidence[0].Quote != initial.span.Quote ||
		unknownReview.OperationID != unknownDraft.OperationID || unknownReview.EvidenceSHA256 == "" ||
		unknownApproval.OperationID != unknownDraft.OperationID || unknownApproval.Authorization != "approved" || unknownApproval.ProviderContacted {
		t.Fatalf("reserved/approved proof-classified draft did not preserve exact source/assertion/action: draft=%+v preview=%+v review=%+v approval=%+v",
			unknownDraft, unknownPreview, unknownReview, unknownApproval)
	}
	assertExactApprovalReadiness(t, handler, unknownDraft.OperationID, "current")

	// The fake creates exactly one DRAFT and then simulates losing the response.
	// Reconciliation below has no create method and can only search/read back.
	unknownFixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, ledger, unknownDraft.OperationID, unknownApproval.ApprovalID, unknownNonce, true)
	if err != nil || unknownFixture.OperationID != unknownDraft.OperationID || unknownFixture.CreateCalls != 1 ||
		unknownFixture.ReadbackCalls != 0 || len(unknownFixture.ProviderInvoiceJSON) == 0 {
		t.Fatalf("test-only create with lost response = %+v, %v; want one fake create and no create-time readback", unknownFixture, err)
	}
	activityAfterUnknown, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list operation activity after uncertain create: %v", err)
	}
	unknownActivity := findSyntheticOperationActivity(t, activityAfterUnknown, unknownDraft.OperationID)
	if unknownActivity.ExecutionStatus != "unknown" || unknownActivity.AttemptStatus != "unknown" ||
		unknownActivity.AuthorizationStatus != "consumed" || unknownActivity.ReceiptID != "" {
		t.Fatalf("activity after lost create response = %+v; want consumed approval, UNKNOWN attempt, and no result receipt", unknownActivity)
	}

	reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		ledger, unknownDraft.OperationID, unknownFixture.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct fixed synthetic read-only reconciler: %v", err)
	}
	closeable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: identity,
		reconciler:                      reconciler,
	}
	reconcileResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+unknownDraft.OperationID+"/reconcile", `{"confirm":true}`)
	closeable.api.paypalIdentity = identity
	var reconciliation struct {
		OperationID                  string                                    `json:"operation_id"`
		Status                       execution.PayPalDraftReconciliationStatus `json:"status"`
		ReadOnly                     bool                                      `json:"read_only"`
		ProviderStateChangeAttempted bool                                      `json:"provider_state_change_attempted"`
	}
	if reconcileResponse.Code != http.StatusOK || json.Unmarshal(reconcileResponse.Body.Bytes(), &reconciliation) != nil ||
		reconciliation.OperationID != unknownDraft.OperationID || reconciliation.Status != execution.PayPalDraftReconciliationVerified ||
		!reconciliation.ReadOnly || reconciliation.ProviderStateChangeAttempted {
		t.Fatalf("POST exact UNKNOWN reconciliation = %d %+v %s; want verified, read-only, and no provider state change", reconcileResponse.Code,
			reconciliation, reconcileResponse.Body.String())
	}
	searchCalls, readbackCalls := reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 || unknownFixture.CreateCalls != 1 {
		t.Fatalf("fake operation counts after exact reconciliation = create %d, search %d, readback %d; want 1/1/1",
			unknownFixture.CreateCalls, searchCalls, readbackCalls)
	}
	if _, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(ctx, ledger, unknownDraft.OperationID,
		unknownApproval.ApprovalID, unknownNonce, true); !errors.Is(err, execution.ErrDraftNotReady) {
		t.Fatalf("replay completed/unknown approval = %v; want refusal before another fake create", err)
	}
	if searchCalls, readbackCalls = reconciler.ReconciliationCalls(); searchCalls != 1 || readbackCalls != 1 {
		t.Fatalf("replay changed read-only reconciliation counts to %d/%d; want one search and one readback", searchCalls, readbackCalls)
	}
	resultReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+unknownDraft.OperationID+"/result-review", `{"confirm_sensitive_review":true}`)
	var resultReview execution.PayPalVerifiedResultReview
	if resultReviewResponse.Code != http.StatusOK || json.Unmarshal(resultReviewResponse.Body.Bytes(), &resultReview) != nil ||
		resultReview.OperationID != unknownDraft.OperationID || resultReview.ExecutionStatus != "verified" ||
		resultReview.ReceiptID == "" || len(resultReview.Evidence) != 1 ||
		resultReview.Evidence[0].SourceID != initial.source.ID || resultReview.Evidence[0].SourceSHA256 != initial.source.SHA256 ||
		resultReview.Evidence[0].Version != initial.assertion.Version || resultReview.Evidence[0].Quote != initial.span.Quote {
		t.Fatalf("read-only result review after reconciliation = %d %+v %s; want the exact recovered source/assertion and receipt",
			resultReviewResponse.Code, resultReview, resultReviewResponse.Body.String())
	}

	// The earlier exact approval is deliberately left unused. Amending the
	// source and accepting a superseding assertion must stale it before the
	// test adapter can create anything.
	const amendmentQuote = "Revised rate is USD 80.00 per hour effective 2026-11-01."
	amendment := createProofClassifiedSyntheticSource(t, handler, "synthetic-proof-classified-amendment.txt",
		"Synthetic amendment. "+amendmentQuote, projectID, agreementID,
		amendmentQuote, "Hourly rate", "USD 80.00 per hour", initial.assertion.ID)
	if _, err := store.DeclareSourcePredecessor(amendment.source.ID, initial.source.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(exact amendment): %v", err)
	}
	assertExactApprovalReadiness(t, handler, staleDraft.OperationID, "stale")
	staleReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+staleDraft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if staleReviewResponse.Code != http.StatusConflict || !strings.Contains(strings.ToLower(staleReviewResponse.Body.String()), "source evidence changed") ||
		!strings.Contains(staleReviewResponse.Body.String(), "No PayPal request was made") {
		t.Fatalf("stale draft review after source amendment = %d %s; want explicit source-change blocker and no request", staleReviewResponse.Code, staleReviewResponse.Body.String())
	}
	createCalls, readbackCalls, dispatchErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, staleDraft.OperationID, staleApproval.ApprovalID, staleNonce, true)
	if !errors.Is(dispatchErr, execution.ErrApprovalRejected) || createCalls != 0 || readbackCalls != 0 {
		t.Fatalf("old approval after exact source amendment = create %d/readback %d, %v; want fail-closed refusal before either fake adapter call",
			createCalls, readbackCalls, dispatchErr)
	}
	activityAfterAmendment, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list operation activity after amendment: %v", err)
	}
	staleActivity := findSyntheticOperationActivity(t, activityAfterAmendment, staleDraft.OperationID)
	if staleActivity.AuthorizationStatus != "revoked" || staleActivity.ExecutionStatus != "blocked" ||
		staleActivity.AttemptStatus != "" || staleActivity.ReceiptID != "" {
		t.Fatalf("amended operation after refused old approval = %+v; want revoked/blocked and no fake attempt or receipt", staleActivity)
	}
	unknownAfterAmendment := findSyntheticOperationActivity(t, activityAfterAmendment, unknownDraft.OperationID)
	if unknownAfterAmendment.ReceiptID == "" || unknownAfterAmendment.AttemptStatus != "verified" {
		t.Fatalf("previously reconciled operation history after amendment = %+v; want retained verified historical result", unknownAfterAmendment)
	}
	providerInvoice := struct {
		ID string `json:"id"`
	}{}
	if err := json.Unmarshal(unknownFixture.ProviderInvoiceJSON, &providerInvoice); err != nil || providerInvoice.ID == "" {
		t.Fatalf("decode synthetic provider invoice identity for redaction check: id=%q err=%v", providerInvoice.ID, err)
	}
	historicalResultResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+unknownDraft.OperationID+"/result-review", `{"confirm_sensitive_review":true}`)
	var historicalResult execution.PayPalVerifiedResultReview
	if historicalResultResponse.Code != http.StatusOK || json.Unmarshal(historicalResultResponse.Body.Bytes(), &historicalResult) != nil ||
		historicalResult.OperationID != unknownDraft.OperationID || historicalResult.PayloadSHA256 != unknownReview.PayloadSHA256 ||
		historicalResult.EvidenceSHA256 != unknownReview.EvidenceSHA256 || historicalResult.AuthorizationStatus != "consumed" ||
		historicalResult.ExecutionStatus != "verified" || historicalResult.ReceiptID != resultReview.ReceiptID ||
		historicalResult.ReceiptSHA256 != resultReview.ReceiptSHA256 || !historicalResult.ReceiptChainVerified ||
		!historicalResult.HistoricalSnapshot || !historicalResult.ReadOnly || historicalResult.ProviderWritesEnabled ||
		len(historicalResult.Evidence) != 1 || historicalResult.Evidence[0].SourceID != initial.source.ID ||
		historicalResult.Evidence[0].SourceSHA256 != initial.source.SHA256 ||
		historicalResult.Evidence[0].AssertionID != initial.assertion.ID ||
		historicalResult.Evidence[0].Version != initial.assertion.Version || historicalResult.Evidence[0].Quote != initial.span.Quote ||
		strings.Contains(historicalResultResponse.Body.String(), providerInvoice.ID) {
		t.Fatalf("post-amendment historical result review = %d %+v %s; want the immutable exact result/receipt, redacted provider ID, and no write capability",
			historicalResultResponse.Code, historicalResult, historicalResultResponse.Body.String())
	}
	if searchCalls, readbackCalls = reconciler.ReconciliationCalls(); searchCalls != 1 || readbackCalls != 1 || unknownFixture.CreateCalls != 1 {
		t.Fatalf("historical result review caused provider activity: create/search/readback=%d/%d/%d; want unchanged 1/1/1",
			unknownFixture.CreateCalls, searchCalls, readbackCalls)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 2 || verification.ReceiptsChecked != 1 ||
		verification.TerminalAttemptsWithoutReceipts != 0 {
		t.Fatalf("receipt-chain verification after recovery and amendment = %+v, %v; want two exact approvals and one verified result", verification, err)
	}
}

type proofClassifiedSyntheticSource struct {
	source    evidence.Source
	span      evidence.Span
	assertion evidence.Assertion
}

func createProofClassifiedSyntheticSource(
	t *testing.T,
	handler http.Handler,
	filename string,
	text string,
	projectID string,
	agreementID string,
	quote string,
	predicate string,
	value string,
	supersedesAssertionID string,
) proofClassifiedSyntheticSource {
	t.Helper()
	source := importWorkflowSource(t, handler, filename, "", "", text)
	start := strings.Index(text, quote)
	if start < 0 {
		t.Fatalf("synthetic source %s does not contain the exact accepted quote %q", source.ID, quote)
	}
	spanResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/sources/"+source.ID+"/spans",
		mustMarshalWorkflowJSON(t, spanRequest{StartByte: start, EndByte: start + len(quote)}))
	if spanResponse.Code != http.StatusCreated {
		t.Fatalf("POST exact source citation span = %d %s; want 201", spanResponse.Code, spanResponse.Body.String())
	}
	var span evidence.Span
	if err := json.Unmarshal(spanResponse.Body.Bytes(), &span); err != nil || span.SourceID != source.ID ||
		span.StartByte != start || span.EndByte != start+len(quote) || span.Quote != quote {
		t.Fatalf("exact source citation span = %+v, %v; want source=%s bytes=[%d,%d) quote=%q", span, err, source.ID, start, start+len(quote), quote)
	}
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
		Predicate: predicate, Value: value, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: supersedesAssertionID,
	})
	if assertion.OwnerValidation != "accepted_by_owner" || assertion.SourceID != source.ID || assertion.SourceSHA256 != source.SHA256 ||
		assertion.EvidenceSpanID != span.ID || assertion.Value != value {
		t.Fatalf("exact owner-accepted assertion = %+v; want source/span/value binding", assertion)
	}
	imported := unscopedSyncWorkflowSource(t, handler, source, "pending", []sourceAssertionVersion{{AssertionID: assertion.ID, Version: assertion.Version}})
	if imported.Source.SourceID != source.ID || imported.Source.SourceSHA256 != source.SHA256 || imported.Source.ProjectID != "" ||
		imported.Source.AgreementID != "" || imported.Source.ExtractionState != "pending" || imported.AssertionVersionsLinked != 1 {
		t.Fatalf("unscoped source/assertion import = %+v; want exact bytes, blank scope, and pending state", imported)
	}
	classified := verifiedClassifyRequest(t, handler, source.ID, assertion.ID, assertion.Version)
	if classified.Code != http.StatusOK {
		t.Fatalf("proof-backed source classification = %d %s; want 200", classified.Code, classified.Body.String())
	}
	var classification verifiedSourceScopeClassificationResponse
	if err := json.Unmarshal(classified.Body.Bytes(), &classification); err != nil || classification.Source.SourceSHA256 != source.SHA256 ||
		classification.Source.ProjectID != projectID || classification.Source.AgreementID != agreementID ||
		classification.Source.ExtractionState != "pending" || classification.Source.ScopeProofStatus != "recorded" ||
		classification.Proof.AssertionID != assertion.ID || classification.Proof.AssertionVersion != assertion.Version ||
		classification.Proof.EvidenceSpanID != span.ID || classification.Proof.EvidenceSpanSHA256 == "" {
		t.Fatalf("proof-backed classification = %+v, %v; want exact source, accepted assertion, span, and unchanged extraction state", classification, err)
	}
	if extracted := completeWorkflowSourceExtraction(t, handler, source.ID); extracted.ExtractionState != "extracted" ||
		extracted.SourceSHA256 != source.SHA256 || extracted.ClassificationVersion != 1 {
		t.Fatalf("explicit extraction completion = %+v; want current proof-classified source", extracted)
	}
	if linked := syncWorkflowSource(t, handler, source.ID, "extracted"); linked.Source.SourceSHA256 != source.SHA256 ||
		linked.Source.ProjectID != projectID || linked.Source.AgreementID != agreementID || linked.Source.ClassificationVersion != 1 ||
		linked.AssertionVersionsLinked != 1 {
		t.Fatalf("source/assertion sync after explicit extraction = %+v; want exact source proof retained", linked)
	}
	return proofClassifiedSyntheticSource{source: source, span: span, assertion: assertion}
}

func reserveAndApproveProofClassifiedDraft(
	t *testing.T,
	handler http.Handler,
	assertion evidence.Assertion,
	invoiceDate string,
	amount string,
	approvalCount int,
) (invoiceDraftPreviewRequest, draftPreviewResponse, execution.PayPalDraftReview,
	execution.PayPalDraftApprovalReceipt, string) {
	t.Helper()
	draft := validPreviewRequest(assertion)
	draft.InvoiceDate = invoiceDate
	draft.Items[0].UnitAmount = amount
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 || len(preview.Evidence) != 1 ||
		preview.Evidence[0].SourceID != assertion.SourceID || preview.Evidence[0].SourceSHA != assertion.SourceSHA256 ||
		preview.Evidence[0].Version != assertion.Version || preview.Preview.PayloadSHA256 == "" || preview.CanApprove {
		t.Fatalf("draft preview from proof-classified source = %+v; want exact evidence, clear frontier, and still-closed gates", preview)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reservationBody := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservationBody))
	if reserveResponse.Code != http.StatusCreated {
		t.Fatalf("POST reserve exact proof-classified draft = %d %s; want 201", reserveResponse.Code, reserveResponse.Body.String())
	}
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("POST exact draft review = %d %s; want 200", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review execution.PayPalDraftReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil || review.OperationID != draft.OperationID ||
		review.PayloadSHA256 != preview.Preview.PayloadSHA256 || review.EvidenceSHA256 == "" || review.ProviderWritesEnabled {
		t.Fatalf("exact persisted draft review = %+v, %v; want bound read-only review", review, err)
	}
	approval, nonce := verifySyntheticDraftApprovalAPIWithApprovalCount(t, handler, draft.OperationID, review, approvalCount)
	return draft, preview, review, approval, nonce
}

func assertExactApprovalReadiness(t *testing.T, handler http.Handler, operationID, status string) {
	t.Helper()
	response := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+operationID+"/approval-readiness", "")
	var readiness execution.ExactActionApprovalReadiness
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &readiness) != nil ||
		readiness.OperationID != operationID || readiness.Status != status || readiness.Current != (status == "current") ||
		!readiness.OwnerProofVerified || !readiness.ReadOnly || readiness.ProviderWritesEnabled {
		t.Fatalf("exact approval readiness = %d %+v %s; want %s and provider writes disabled", response.Code, readiness, response.Body.String(), status)
	}
}

func findSyntheticOperationActivity(t *testing.T, activity []execution.OperationActivity, operationID string) execution.OperationActivity {
	t.Helper()
	for _, item := range activity {
		if item.OperationID == operationID {
			return item
		}
	}
	t.Fatalf("operation activity does not contain %s", operationID)
	return execution.OperationActivity{}
}
