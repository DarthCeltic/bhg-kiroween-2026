//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestSyntheticAmendmentStaleApprovalSurvivesLedgerReopen covers the recovery
// boundary after the exact source amendment has revoked an approved draft. It
// uses only synthetic API fixtures and the tagged software owner ceremony.
// Reopening the ledger must preserve the stale denial and original approval
// proof without creating a provider attempt or result receipt.
func TestSyntheticAmendmentStaleApprovalSurvivesLedgerReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "database", "execution.db")
	markerRoot := filepath.Join(t.TempDir(), "runtime-marker")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated runtime-marker root: %v", err)
	}
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	ledgerOpen := true
	t.Cleanup(func() {
		if ledgerOpen {
			_ = ledger.Close()
		}
	})

	store := evidence.NewStore()
	handler := newSyntheticSourceToResultHandler(store, ledger)
	initialText := "Synthetic agreement: USD 75.25 per hour for two service hours."
	initialSource := importWorkflowSource(t, handler, "synthetic-recovery-baseline.txt", "project-recovery", "agreement-recovery", initialText)
	initialSpan := createWorkflowSpan(t, handler, initialSource.ID, len(initialText))
	initialAssertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: initialSpan.ID, ProjectID: "project-recovery", AgreementID: "agreement-recovery",
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if linked := syncWorkflowSource(t, handler, initialSource.ID, "extracted"); linked.AssertionVersionsLinked != 1 {
		t.Fatalf("link baseline source/assertion = %+v; want one accepted assertion", linked)
	}

	draft := validPreviewRequest(initialAssertion)
	draft.InvoiceDate = "2026-11-15"
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 {
		t.Fatalf("baseline draft preview = %+v; want checked source frontier", preview)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reservation := invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}
	reserveResponse := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
	if reserveResponse.Code != http.StatusCreated {
		t.Fatalf("reserve baseline synthetic draft = %d %s; want 201", reserveResponse.Code, reserveResponse.Body.String())
	}
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("review baseline synthetic draft = %d %s; want 200", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review execution.PayPalDraftReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode baseline synthetic draft review: %v", err)
	}
	approval, nonce := verifySyntheticDraftApprovalAPI(t, handler, draft.OperationID, review)
	if approval.OperationID != draft.OperationID || approval.ApprovalID == "" || approval.Authorization != "approved" || approval.ProviderContacted {
		t.Fatalf("baseline exact approval receipt = %+v; want approved, operation-bound, and provider-free", approval)
	}

	amendmentText := "Synthetic amendment: USD 90.00 per hour, effective October 1."
	amendmentSource := importWorkflowSource(t, handler, "synthetic-recovery-amendment.txt", "project-recovery", "agreement-recovery", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendmentSource.ID, len(amendmentText))
	successor := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-recovery", AgreementID: "agreement-recovery",
		Predicate: "Hourly rate", Value: "USD 90.00 per hour", ValidFrom: "2026-10-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: initialAssertion.ID,
	})
	if linked := syncWorkflowSource(t, handler, amendmentSource.ID, "extracted"); linked.AssertionVersionsLinked != 1 || linked.Source.SourceID != amendmentSource.ID {
		t.Fatalf("link amended source/successor assertion = %+v; want exact amended evidence", linked)
	}
	if _, err := store.DeclareSourcePredecessor(amendmentSource.ID, initialSource.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(amendment, baseline): %v", err)
	}
	beforeRestart := store.Overview()
	if !hasSyntheticAssertionVersion(beforeRestart.Assertions, initialAssertion) || !hasSyntheticAssertionVersion(beforeRestart.Assertions, successor) {
		t.Fatalf("evidence overview before ledger reopen lost historical assertion versions: baseline=%+v successor=%+v", initialAssertion, successor)
	}

	oldHandler, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatalf("synthetic API handler type = %T; want closeable handler for orderly ledger reopen", handler)
	}
	oldHandler.Close()
	if err := ledger.Close(); err != nil {
		t.Fatalf("close execution ledger before recovery: %v", err)
	}
	ledgerOpen = false
	ledger, err = execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("reopen synthetic execution ledger after amendment: %v", err)
	}
	ledgerOpen = true

	recoveredHandler := newSyntheticSourceToResultHandler(store, ledger)
	recoveredCloseable, ok := recoveredHandler.(*closeableHandler)
	if !ok {
		t.Fatalf("recovered synthetic API handler type = %T; want closeable handler", recoveredHandler)
	}
	t.Cleanup(recoveredCloseable.Close)

	readinessPath := "/api/v1/execution/operations/" + draft.OperationID + "/approval-readiness"
	readinessResponse := apiJSON(t, recoveredHandler, http.MethodGet, readinessPath, "")
	var readiness execution.ExactActionApprovalReadiness
	if readinessResponse.Code != http.StatusOK || json.Unmarshal(readinessResponse.Body.Bytes(), &readiness) != nil ||
		readiness.OperationID != draft.OperationID || readiness.Status != "stale" || readiness.Current ||
		!readiness.OwnerProofVerified || !readiness.ReadOnly || readiness.ProviderWritesEnabled || len(readiness.Blockers) == 0 {
		t.Fatalf("approval readiness after ledger reopen = %d %+v %s; want persisted stale exact approval and read-only blocker", readinessResponse.Code, readiness, readinessResponse.Body.String())
	}

	reviewPath := "/api/v1/execution/operations/" + draft.OperationID + "/draft-review"
	for attempt := 1; attempt <= 2; attempt++ {
		denial := apiJSON(t, recoveredHandler, http.MethodPost, reviewPath, `{"confirm_sensitive_review":true}`)
		var body map[string]string
		if denial.Code != http.StatusConflict || json.Unmarshal(denial.Body.Bytes(), &body) != nil ||
			body["error_code"] != "draft_approval_revoked_stale_evidence" ||
			!strings.Contains(body["error"], "source evidence changed") ||
			!strings.Contains(body["error"], "No PayPal request was made") ||
			strings.Contains(denial.Body.String(), initialText) || strings.Contains(denial.Body.String(), amendmentText) {
			t.Fatalf("replayed stale draft review #%d = %d %s; want the same safe, readable denial after recovery", attempt, denial.Code, denial.Body.String())
		}
	}

	if _, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(ctx, ledger, draft.OperationID,
		approval.ApprovalID, nonce, true); !errors.Is(err, execution.ErrDraftNotReady) {
		t.Fatalf("complete old exact approval after ledger reopen = %v; want stale rejection before dispatch", err)
	}
	activityResponse := apiJSON(t, recoveredHandler, http.MethodGet, "/api/v1/execution/operations", "")
	var activity executionActivityResponse
	if activityResponse.Code != http.StatusOK || json.Unmarshal(activityResponse.Body.Bytes(), &activity) != nil {
		t.Fatalf("GET recovered operation activity = %d %s; want readable blocked operation", activityResponse.Code, activityResponse.Body.String())
	}
	var staleOperation execution.OperationActivity
	for _, operation := range activity.Operations {
		if operation.OperationID == draft.OperationID {
			staleOperation = operation
			break
		}
	}
	if staleOperation.OperationID != draft.OperationID || staleOperation.AuthorizationStatus != "revoked" ||
		staleOperation.ExecutionStatus != "blocked" || staleOperation.AttemptStatus != "" || staleOperation.ReceiptID != "" {
		t.Fatalf("operation after replayed stale review = %+v; want revoked/blocked with no attempt or result receipt", staleOperation)
	}

	verificationResponse := apiJSON(t, recoveredHandler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	var verification executionReceiptVerificationResponse
	if verificationResponse.Code != http.StatusOK || json.Unmarshal(verificationResponse.Body.Bytes(), &verification) != nil ||
		!verification.Verified || verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 0 {
		t.Fatalf("approval receipt verification after ledger reopen = %d %+v %s; want original approval verified and no provider result receipt", verificationResponse.Code, verification, verificationResponse.Body.String())
	}
	if afterRestart := store.Overview(); !hasSyntheticAssertionVersion(afterRestart.Assertions, initialAssertion) ||
		!hasSyntheticAssertionVersion(afterRestart.Assertions, successor) {
		t.Fatalf("evidence overview after ledger reopen lost historical assertion versions: baseline=%+v successor=%+v", initialAssertion, successor)
	}
}

func hasSyntheticAssertionVersion(assertions []evidence.Assertion, expected evidence.Assertion) bool {
	for _, assertion := range assertions {
		if assertion.ID == expected.ID && assertion.Version == expected.Version &&
			assertion.SourceID == expected.SourceID && assertion.SourceSHA256 == expected.SourceSHA256 {
			return true
		}
	}
	return false
}
