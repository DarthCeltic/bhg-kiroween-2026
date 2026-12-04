//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestSyntheticAmendmentDuringUnknownRecoveryKeepsRecoveryReadOnly covers the
// phase ordering where an exact source is amended after an ambiguous create
// but before that operation is reconciled. A separate unconsumed approval for
// the amended evidence must become stale before adapter entry; an unrelated
// approval stays current; the historical UNKNOWN remains recoverable only by
// read-only reconciliation. This uses synthetic test adapters and an ordinary
// SQLite ledger, not installed-product, SQLCipher, live-provider, or dispatch
// qualification.
func TestSyntheticAmendmentDuringUnknownRecoveryKeepsRecoveryReadOnly(t *testing.T) {
	ctx := context.Background()
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(amendment during UNKNOWN recovery): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	handler := newSyntheticSourceToResultHandler(store, ledger)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("synthetic handler type = %T; want closeable API handler", handler)
	}
	t.Cleanup(closeable.Close)
	identity, ok := closeable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("synthetic PayPal identity type = %T; want source-to-result identity", closeable.api.paypalIdentity)
	}

	type scopedAcceptedSyntheticSource struct {
		source    evidence.Source
		span      evidence.Span
		assertion evidence.Assertion
	}
	const projectID = "project-unknown-amendment-order"
	const agreementID = "agreement-amended"
	createScopedAcceptedSource := func(filename, scopedProjectID, scopedAgreementID, quote, value, supersedesID string) scopedAcceptedSyntheticSource {
		t.Helper()
		sourceText := "Synthetic agreement. " + quote
		source := importWorkflowSource(t, handler, filename, scopedProjectID, scopedAgreementID, sourceText)
		span := createWorkflowSpan(t, handler, source.ID, len(sourceText))
		assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
			SpanID: span.ID, ProjectID: scopedProjectID, AgreementID: scopedAgreementID,
			Predicate: "Hourly rate", Value: value, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
			SupersedesAssertionID: supersedesID,
		})
		if assertion.OwnerValidation != "accepted_by_owner" || assertion.SourceID != source.ID ||
			assertion.SourceSHA256 != source.SHA256 || assertion.EvidenceSpanID != span.ID {
			t.Fatalf("accepted source assertion = %+v; want exact source/span binding", assertion)
		}
		if linked := syncWorkflowSource(t, handler, source.ID, "extracted"); linked.AssertionVersionsLinked != 1 ||
			linked.Source.SourceID != source.ID || linked.Source.ProjectID != scopedProjectID || linked.Source.AgreementID != scopedAgreementID {
			t.Fatalf("link scoped source/assertion = %+v; want exact source and project/agreement scope", linked)
		}
		return scopedAcceptedSyntheticSource{source: source, span: span, assertion: assertion}
	}
	initial := createScopedAcceptedSource("synthetic-unknown-amendment-base.txt", projectID, agreementID,
		"Rate is USD 75.25 per hour.", "USD 75.25 per hour", "")
	const unrelatedProject = "project-unknown-amendment-peer"
	const unrelatedAgreement = "agreement-not-amended"
	unrelated := createScopedAcceptedSource("synthetic-unknown-amendment-unrelated.txt", unrelatedProject, unrelatedAgreement,
		"Rate is USD 42.00 per hour.", "USD 42.00 per hour", "")

	unknownDraft, _, _, unknownApproval, unknownNonce := reserveAndApproveProofClassifiedDraft(
		t, handler, initial.assertion, "2026-11-06", "75.25", 1)
	dependentDraft, _, _, dependentApproval, dependentNonce := reserveAndApproveProofClassifiedDraft(
		t, handler, initial.assertion, "2026-11-07", "75.25", 2)
	unrelatedDraft, _, _, unrelatedApproval, _ := reserveAndApproveProofClassifiedDraft(
		t, handler, unrelated.assertion, "2026-11-06", "42.00", 3)

	fixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, ledger, unknownDraft.OperationID, unknownApproval.ApprovalID, unknownNonce, true)
	if err != nil || fixture.OperationID != unknownDraft.OperationID || fixture.CreateCalls != 1 ||
		fixture.ReadbackCalls != 0 || len(fixture.ProviderInvoiceJSON) == 0 {
		t.Fatalf("fake ambiguous create for operation %s = %+v, %v; want one create with a lost response",
			unknownDraft.OperationID, fixture, err)
	}
	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list activity after ambiguous create: %v", err)
	}
	unknownActivity := findSyntheticOperationActivity(t, activity, unknownDraft.OperationID)
	if unknownActivity.ExecutionStatus != "unknown" || unknownActivity.AttemptStatus != "unknown" ||
		unknownActivity.AuthorizationStatus != "consumed" || unknownActivity.ReceiptID != "" {
		t.Fatalf("activity after ambiguous create = %+v; want consumed approval and UNKNOWN without result receipt", unknownActivity)
	}
	assertExactApprovalReadiness(t, handler, dependentDraft.OperationID, "current")
	assertExactApprovalReadiness(t, handler, unrelatedDraft.OperationID, "current")

	const amendmentQuote = "Revised rate is USD 80.00 per hour effective 2026-11-01."
	amendment := createScopedAcceptedSource("synthetic-unknown-amendment-successor.txt", projectID, agreementID,
		amendmentQuote, "USD 80.00 per hour", initial.assertion.ID)
	if amendment.assertion.SupersedesAssertion != initial.assertion.ID ||
		amendment.assertion.Version != initial.assertion.Version+1 {
		t.Fatalf("accepted amendment assertion = %+v; want exact next accepted version of baseline", amendment.assertion)
	}
	if _, err := store.DeclareSourcePredecessor(amendment.source.ID, initial.source.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(exact amendment): %v", err)
	}
	assertExactApprovalReadiness(t, handler, dependentDraft.OperationID, "stale")
	assertExactApprovalReadiness(t, handler, unrelatedDraft.OperationID, "current")

	staleCreateCalls, staleReadbackCalls, staleErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, dependentDraft.OperationID, dependentApproval.ApprovalID, dependentNonce, true)
	if !errors.Is(staleErr, execution.ErrApprovalRejected) || staleCreateCalls != 0 || staleReadbackCalls != 0 {
		t.Fatalf("amended dependent approval reached fake adapter: create=%d readback=%d err=%v; want stale denial before either call",
			staleCreateCalls, staleReadbackCalls, staleErr)
	}
	activity, err = ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list activity after stale approval attempt: %v", err)
	}
	dependentActivity := findSyntheticOperationActivity(t, activity, dependentDraft.OperationID)
	unknownActivity = findSyntheticOperationActivity(t, activity, unknownDraft.OperationID)
	unrelatedActivity := findSyntheticOperationActivity(t, activity, unrelatedDraft.OperationID)
	if dependentActivity.AuthorizationStatus != "revoked" || dependentActivity.ExecutionStatus != "blocked" ||
		dependentActivity.AttemptStatus != "" || dependentActivity.ReceiptID != "" {
		t.Fatalf("dependent operation after stale attempt = %+v; want revoked/blocked without attempt or receipt", dependentActivity)
	}
	if unknownActivity.ExecutionStatus != "unknown" || unknownActivity.AttemptStatus != "unknown" ||
		unknownActivity.AuthorizationStatus != "consumed" || unknownActivity.ReceiptID != "" {
		t.Fatalf("historical operation before reconciliation = %+v; want unchanged UNKNOWN", unknownActivity)
	}
	if unrelatedActivity.AuthorizationStatus != "approved" || unrelatedActivity.ExecutionStatus != "pending" ||
		unrelatedActivity.AttemptStatus != "" || unrelatedActivity.ReceiptID != "" {
		t.Fatalf("unrelated operation after amendment = %+v; want unchanged approved/pending state", unrelatedActivity)
	}

	reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		ledger, unknownDraft.OperationID, fixture.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct read-only reconciler for amended UNKNOWN operation: %v", err)
	}
	closeable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: identity,
		reconciler:                      reconciler,
	}
	reconcilePath := "/api/v1/execution/operations/" + unknownDraft.OperationID + "/reconcile"
	reconcileResponse := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`)
	var reconciliation struct {
		OperationID                  string                                    `json:"operation_id"`
		Status                       execution.PayPalDraftReconciliationStatus `json:"status"`
		ReadOnly                     bool                                      `json:"read_only"`
		ProviderStateChangeAttempted bool                                      `json:"provider_state_change_attempted"`
	}
	if reconcileResponse.Code != http.StatusOK || json.Unmarshal(reconcileResponse.Body.Bytes(), &reconciliation) != nil ||
		reconciliation.OperationID != unknownDraft.OperationID ||
		reconciliation.Status != execution.PayPalDraftReconciliationVerified ||
		!reconciliation.ReadOnly || reconciliation.ProviderStateChangeAttempted {
		t.Fatalf("reconcile amended UNKNOWN = %d %+v %s; want exact read-only recovery without provider mutation",
			reconcileResponse.Code, reconciliation, reconcileResponse.Body.String())
	}
	searchCalls, readbackCalls := reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 || fixture.CreateCalls != 1 {
		t.Fatalf("fake counts after recovery = create=%d search=%d readback=%d; want 1/1/1",
			fixture.CreateCalls, searchCalls, readbackCalls)
	}
	if replay := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`); replay.Code != http.StatusConflict {
		t.Fatalf("replay exact reconciliation = %d %s; want conflict before another read", replay.Code, replay.Body.String())
	}
	closeable.api.paypalIdentity = identity
	searchCalls, readbackCalls = reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 || fixture.CreateCalls != 1 {
		t.Fatalf("fake counts after reconciliation replay = create=%d search=%d readback=%d; want unchanged 1/1/1",
			fixture.CreateCalls, searchCalls, readbackCalls)
	}

	resultReviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+unknownDraft.OperationID+"/result-review", `{"confirm_sensitive_review":true}`)
	var resultReview execution.PayPalVerifiedResultReview
	if resultReviewResponse.Code != http.StatusOK || json.Unmarshal(resultReviewResponse.Body.Bytes(), &resultReview) != nil ||
		resultReview.OperationID != unknownDraft.OperationID || resultReview.ExecutionStatus != "verified" || resultReview.ReceiptID == "" ||
		len(resultReview.Evidence) != 1 || resultReview.Evidence[0].AssertionID != initial.assertion.ID ||
		resultReview.Evidence[0].Version != initial.assertion.Version || resultReview.Evidence[0].SourceID != initial.source.ID ||
		resultReview.Evidence[0].SourceSHA256 != initial.source.SHA256 || resultReview.Evidence[0].Quote != initial.span.Quote {
		t.Fatalf("historical result review after amendment = %d %+v %s; want retained original source/assertion and receipt",
			resultReviewResponse.Code, resultReview, resultReviewResponse.Body.String())
	}
	activity, err = ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list final operation activity: %v", err)
	}
	unknownActivity = findSyntheticOperationActivity(t, activity, unknownDraft.OperationID)
	dependentActivity = findSyntheticOperationActivity(t, activity, dependentDraft.OperationID)
	unrelatedActivity = findSyntheticOperationActivity(t, activity, unrelatedDraft.OperationID)
	if unknownActivity.ExecutionStatus != "verified" || unknownActivity.AttemptStatus != "verified" || unknownActivity.ReceiptID == "" ||
		dependentActivity.AuthorizationStatus != "revoked" || dependentActivity.ExecutionStatus != "blocked" || dependentActivity.AttemptStatus != "" ||
		unrelatedActivity.AuthorizationStatus != "approved" || unrelatedActivity.ExecutionStatus != "pending" || unrelatedActivity.AttemptStatus != "" {
		t.Fatalf("final operation states unknown=%+v dependent=%+v unrelated=%+v; want recovered historical result, stale dependent block, untouched peer",
			unknownActivity, dependentActivity, unrelatedActivity)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 3 || verification.ReceiptsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after amendment and recovery) = %+v, %v; want three approvals and one result receipt verified",
			verification, err)
	}
	if unknownApproval.OperationID != unknownDraft.OperationID || dependentApproval.OperationID != dependentDraft.OperationID ||
		unrelatedApproval.OperationID != unrelatedDraft.OperationID {
		t.Fatal("test setup approvals were not bound to their exact operations")
	}
}
