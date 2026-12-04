//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestSyntheticAssertionRetractionInvalidatesExactDraftApproval checks that
// retracting a cited assertion after approval invalidates that exact approval
// before the synthetic provider adapter can be entered.
func TestSyntheticAssertionRetractionInvalidatesExactDraftApproval(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "database", "execution.db")
	markerRoot := filepath.Join(t.TempDir(), "runtime-marker")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create synthetic runtime marker root: %v", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	store := evidence.NewStore()
	handler := newSyntheticSourceToResultHandler(store, ledger)
	const sourceText = "Synthetic agreement: USD 75.25 per hour for two service hours."
	source := importWorkflowSource(t, handler, "synthetic-retraction-approval.txt", "project-retract", "agreement-retract", sourceText)
	span := createWorkflowSpan(t, handler, source.ID, len(sourceText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: source.ProjectID, AgreementID: source.AgreementID,
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if linked := syncWorkflowSource(t, handler, source.ID, "extracted"); linked.AssertionVersionsLinked != 1 {
		t.Fatalf("sync exact source/assertion: %+v; want one linked assertion", linked)
	}

	draft := validPreviewRequest(assertion)
	draft.InvoiceDate = "2026-11-06"
	preview := previewWorkflowDraft(t, handler, draft)
	draft.OperationID = preview.Preview.CandidateOperationID
	reservation := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserve := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	if reserve.Code != http.StatusCreated {
		t.Fatalf("reserve exact synthetic draft: %d %s; want 201", reserve.Code, reserve.Body.String())
	}
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("read exact draft for approval: %d %s; want 200", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review execution.PayPalDraftReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode exact synthetic draft review: %v", err)
	}
	approval, nonce := verifySyntheticDraftApprovalAPI(t, handler, draft.OperationID, review)
	if approval.ApprovalID == "" || approval.Authorization != "approved" || nonce == "" {
		t.Fatalf("exact synthetic approval = %+v; want approved operation-bound receipt", approval)
	}

	assertionSHA256, err := digestAssertion(assertion)
	if err != nil {
		t.Fatalf("digest exact assertion before retraction: %v", err)
	}
	retraction := assertionRetractionRequest{
		Version: assertion.Version, Confirm: true, AssertionSHA256: assertionSHA256, SourceSHA256: assertion.SourceSHA256,
	}
	api := handler.(*closeableHandler).api
	ledgerActivity := api.activity
	api.activity = failingAssertionRetractionActivity{}
	failedRetraction := apiJSON(t, handler, http.MethodPost,
		"/api/v1/assertions/"+assertion.ID+"/retraction", mustMarshalWorkflowJSON(t, retraction))
	if failedRetraction.Code != http.StatusServiceUnavailable || len(store.Overview().AssertionRetractions) != 0 {
		t.Fatalf("retraction when ledger bridge is unavailable = %d %s, store retractions=%d; want 503 and no Evidence mutation",
			failedRetraction.Code, failedRetraction.Body.String(), len(store.Overview().AssertionRetractions))
	}
	api.activity = ledgerActivity
	retractResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/assertions/"+assertion.ID+"/retraction", mustMarshalWorkflowJSON(t, retraction))
	if retractResponse.Code != http.StatusOK {
		t.Fatalf("retract exact approved assertion: %d %s; want 200", retractResponse.Code, retractResponse.Body.String())
	}
	repeatedRetraction := apiJSON(t, handler, http.MethodPost,
		"/api/v1/assertions/"+assertion.ID+"/retraction", mustMarshalWorkflowJSON(t, retraction))
	if repeatedRetraction.Code != http.StatusOK || repeatedRetraction.Body.String() != retractResponse.Body.String() {
		t.Fatalf("repeat exact assertion retraction: %d %s; want the original idempotent event %s", repeatedRetraction.Code, repeatedRetraction.Body.String(), retractResponse.Body.String())
	}
	chain, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !chain.Verified || chain.ApprovalsChecked != 1 || chain.ReceiptsChecked != 0 {
		t.Fatalf("verify exact retraction and approval history = %+v, %v; want valid retained approval history and no result receipt", chain, err)
	}

	readinessResponse := apiJSON(t, handler, http.MethodGet,
		"/api/v1/execution/operations/"+draft.OperationID+"/approval-readiness", "")
	var readiness execution.ExactActionApprovalReadiness
	if readinessResponse.Code != http.StatusOK || json.Unmarshal(readinessResponse.Body.Bytes(), &readiness) != nil {
		t.Fatalf("read readiness after cited assertion retraction: %d %s", readinessResponse.Code, readinessResponse.Body.String())
	}
	if readiness.OperationID != draft.OperationID || readiness.Status != "stale" || readiness.Current ||
		readiness.ApprovalID != approval.ApprovalID || !readiness.ReadOnly || readiness.ProviderWritesEnabled || len(readiness.Blockers) == 0 {
		t.Fatalf("approval readiness after exact assertion retraction = %+v; want this approval stale and provider writes closed", readiness)
	}
	newPreview := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/preview", mustMarshalWorkflowJSON(t, validPreviewRequest(assertion)))
	if newPreview.Code != http.StatusConflict {
		t.Fatalf("preview using retracted assertion version again: %d %s; want denial before a new reservation/approval", newPreview.Code, newPreview.Body.String())
	}

	createCalls, readbackCalls, dispatchErr := execution.AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, draft.OperationID, approval.ApprovalID, nonce, true)
	if !errors.Is(dispatchErr, execution.ErrDraftNotReady) && !errors.Is(dispatchErr, execution.ErrDraftEvidenceStale) && !errors.Is(dispatchErr, execution.ErrApprovalRejected) {
		t.Fatalf("attempt exact draft after cited assertion retraction = %v; want fail-closed stale denial", dispatchErr)
	}
	if createCalls != 0 || readbackCalls != 0 {
		t.Fatalf("fake adapter calls after cited assertion retraction = create %d/readback %d; want 0/0", createCalls, readbackCalls)
	}
}

type failingAssertionRetractionActivity struct{}

func (failingAssertionRetractionActivity) ListOperationActivity(context.Context, int) ([]execution.OperationActivity, error) {
	return nil, nil
}

func (failingAssertionRetractionActivity) RecordSyntheticAssertionRetractionIntent(_ context.Context, intent execution.SyntheticAssertionRetractionIntent) (execution.SyntheticAssertionRetractionResult, error) {
	return execution.SyntheticAssertionRetractionResult{AssertionID: intent.AssertionID, AssertionVersion: intent.Version}, execution.ErrLedgerUnavailable
}
