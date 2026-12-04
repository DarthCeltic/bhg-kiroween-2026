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

// TestSyntheticAmendmentCorrectedProposalRequiresFreshExactApproval proves
// that an amendment invalidates the old operation before any fake adapter
// call, and that a corrected successor draft starts without approval until a
// new owner challenge is completed for that exact action. This is synthetic
// API/test-authenticator evidence only; it does not qualify installed owner
// verification, protected storage, merchant authority, or provider dispatch.
func TestSyntheticAmendmentCorrectedProposalRequiresFreshExactApproval(t *testing.T) {
	ctx := context.Background()
	store := evidence.NewStore()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(synthetic amendment approval): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	handler := newSyntheticSourceToResultHandler(store, ledger)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("synthetic API handler type = %T; want closeable handler", handler)
	}
	t.Cleanup(closeable.Close)

	const projectID = "project-amendment-fresh-approval"
	const agreementID = "agreement-amendment-fresh-approval"
	initial := createProofClassifiedSyntheticSource(t, handler, "synthetic-approved-agreement.txt",
		"Synthetic agreement. Rate is USD 75.25 per hour.", projectID, agreementID,
		"Rate is USD 75.25 per hour.", "Hourly rate", "USD 75.25 per hour", "")
	oldDraft, _, _, oldApproval, oldNonce := reserveAndApproveProofClassifiedDraft(
		t, handler, initial.assertion, "2026-11-07", "75.25", 1)

	const successorQuote = "Revised rate is USD 80.00 per hour effective 2026-11-01."
	successor := createProofClassifiedSyntheticSource(t, handler, "synthetic-agreement-amendment.txt",
		"Synthetic amendment. "+successorQuote, projectID, agreementID,
		successorQuote, "Hourly rate", "USD 80.00 per hour", initial.assertion.ID)
	if _, err := store.DeclareSourcePredecessor(successor.source.ID, initial.source.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(exact amendment): %v", err)
	}
	assertExactApprovalReadiness(t, handler, oldDraft.OperationID, "stale")
	oldCreateCalls, oldReadbackCalls, oldErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, oldDraft.OperationID, oldApproval.ApprovalID, oldNonce, true)
	if !errors.Is(oldErr, execution.ErrApprovalRejected) || oldCreateCalls != 0 || oldReadbackCalls != 0 {
		t.Fatalf("amended old approval = create %d/readback %d, %v; want stale denial before fake adapter", oldCreateCalls, oldReadbackCalls, oldErr)
	}
	activityAfterStaleAttempt, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list activity after stale approval attempt: %v", err)
	}
	oldActivity := findSyntheticOperationActivity(t, activityAfterStaleAttempt, oldDraft.OperationID)
	if oldActivity.AuthorizationStatus != "revoked" || oldActivity.ExecutionStatus != "blocked" ||
		oldActivity.AttemptStatus != "" || oldActivity.ReceiptID != "" {
		t.Fatalf("old operation after stale approval attempt = %+v; want blocked/revoked without attempt or receipt", oldActivity)
	}

	corrected := validPreviewRequest(successor.assertion)
	corrected.InvoiceDate = "2026-11-07"
	corrected.Items[0].UnitAmount = "80.00"
	correctedPreview := previewWorkflowDraft(t, handler, corrected)
	if correctedPreview.Preview.CandidateOperationID == "" ||
		correctedPreview.Preview.CandidateOperationID == oldDraft.OperationID ||
		len(correctedPreview.Evidence) != 1 ||
		correctedPreview.Evidence[0].AssertionID != successor.assertion.ID ||
		correctedPreview.Evidence[0].Version != successor.assertion.Version ||
		correctedPreview.Evidence[0].SourceID != successor.source.ID ||
		correctedPreview.Evidence[0].SourceSHA != successor.source.SHA256 ||
		correctedPreview.Preview.PayloadSHA256 == "" || correctedPreview.CanApprove {
		t.Fatalf("corrected proposal preview = %+v; want distinct operation bound to successor source/assertion with gates still closed", correctedPreview)
	}
	corrected.OperationID = correctedPreview.Preview.CandidateOperationID
	reserve := invoiceDraftReservationRequest{
		Draft: corrected, ExpectedPayloadSHA256: correctedPreview.Preview.PayloadSHA256, ExpectedAccountReference: correctedPreview.Preview.AccountReference, ExpectedEvidenceSHA256: correctedPreview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reserve))
	if reserveResponse.Code != http.StatusCreated {
		t.Fatalf("reserve corrected proposal = %d %s; want 201", reserveResponse.Code, reserveResponse.Body.String())
	}
	var reservation execution.PayPalDraftReservationReceipt
	if err := json.Unmarshal(reserveResponse.Body.Bytes(), &reservation); err != nil ||
		reservation.OperationID != corrected.OperationID || reservation.PayloadSHA256 != correctedPreview.Preview.PayloadSHA256 {
		t.Fatalf("corrected reservation = %+v, %v; want its exact new operation/payload", reservation, err)
	}
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+corrected.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	var correctedReview execution.PayPalDraftReview
	if reviewResponse.Code != http.StatusOK || json.Unmarshal(reviewResponse.Body.Bytes(), &correctedReview) != nil ||
		correctedReview.OperationID != corrected.OperationID || correctedReview.PayloadSHA256 != correctedPreview.Preview.PayloadSHA256 ||
		correctedReview.EvidenceSHA256 == "" || correctedReview.ProviderWritesEnabled {
		t.Fatalf("corrected exact draft review = %d %+v %s; want saved review with current successor evidence and writes disabled",
			reviewResponse.Code, correctedReview, reviewResponse.Body.String())
	}

	missingResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+corrected.OperationID+"/approval-readiness", "")
	var missing execution.ExactActionApprovalReadiness
	if missingResponse.Code != http.StatusOK || json.Unmarshal(missingResponse.Body.Bytes(), &missing) != nil ||
		missing.OperationID != corrected.OperationID || missing.Status != "missing" || missing.Current ||
		len(missing.Blockers) == 0 || missing.ProviderWritesEnabled {
		t.Fatalf("corrected proposal before new owner action = %d %+v %s; want missing approval and closed writes",
			missingResponse.Code, missing, missingResponse.Body.String())
	}

	// An approval is operation-bound; the old approval cannot be transplanted
	// onto the corrected proposal even before the fresh challenge is complete.
	transplantCreateCalls, transplantReadbackCalls, transplantErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, corrected.OperationID, oldApproval.ApprovalID, oldNonce, true)
	if transplantErr == nil || transplantCreateCalls != 0 || transplantReadbackCalls != 0 {
		t.Fatalf("old approval transplanted to corrected operation = create %d/readback %d, %v; want denial before fake adapter",
			transplantCreateCalls, transplantReadbackCalls, transplantErr)
	}
	if _, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(
		ctx, ledger, corrected.OperationID, oldApproval.ApprovalID, oldNonce, true); err == nil {
		t.Fatal("test-only completion accepted the prior operation's approval for the corrected operation")
	}
	stillMissingResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+corrected.OperationID+"/approval-readiness", "")
	if stillMissingResponse.Code != http.StatusOK || json.Unmarshal(stillMissingResponse.Body.Bytes(), &missing) != nil ||
		missing.OperationID != corrected.OperationID || missing.Status != "missing" || missing.Current {
		t.Fatalf("corrected readiness after rejecting old approval = %d %+v %s; want unchanged missing state",
			stillMissingResponse.Code, missing, stillMissingResponse.Body.String())
	}
	activityAfterTransplant, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list activity after rejecting old approval transplant: %v", err)
	}
	correctedActivity := findSyntheticOperationActivity(t, activityAfterTransplant, corrected.OperationID)
	if correctedActivity.AttemptStatus != "" || correctedActivity.ReceiptID != "" {
		t.Fatalf("corrected operation after rejected old approval = %+v; want no attempt or receipt", correctedActivity)
	}

	newApproval, newNonce := verifySyntheticDraftApprovalAPIWithApprovalCount(t, handler, corrected.OperationID, correctedReview, 2)
	if newApproval.OperationID != corrected.OperationID || newApproval.ApprovalID == oldApproval.ApprovalID ||
		newNonce == "" || newNonce == oldNonce || newApproval.ProviderContacted || newApproval.DispatchReadiness.ProviderWritesEnabled {
		t.Fatalf("fresh exact approval = %+v; want a distinct approval for the corrected operation with provider writes closed", newApproval)
	}
	assertExactApprovalReadiness(t, handler, corrected.OperationID, "current")
	if oldCreateCalls != 0 || oldReadbackCalls != 0 || transplantCreateCalls != 0 || transplantReadbackCalls != 0 {
		t.Fatalf("approval checks unexpectedly reached fake provider adapter: old=%d/%d transplanted=%d/%d",
			oldCreateCalls, oldReadbackCalls, transplantCreateCalls, transplantReadbackCalls)
	}
}
