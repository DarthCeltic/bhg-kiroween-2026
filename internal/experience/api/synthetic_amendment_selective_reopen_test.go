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

// TestSyntheticAmendmentSelectiveApprovalStateSurvivesLedgerReopen binds the
// selective-invalidation result to the persisted API/ledger state. The exact
// dependent draft stays stale after reopening, while a same-project,
// different-agreement approval remains current. This is a synthetic API test
// over the ordinary SQLite execution-ledger adapter; it does not qualify
// SQLCipher, privatepersonal storage, the installed service, or product-store
// recovery. The evidence Store remains an in-memory test fixture across reopen.
func TestSyntheticAmendmentSelectiveApprovalStateSurvivesLedgerReopen(t *testing.T) {
	ctx := context.Background()
	testRoot := t.TempDir()
	databasePath := filepath.Join(testRoot, "database", "execution.db")
	markerRoot := filepath.Join(testRoot, "runtime-marker")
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
	createApprovedDraft := func(filename, agreementID, rate, amount string, approvalCount int) (evidence.Source, evidence.Assertion, invoiceDraftPreviewRequest, execution.PayPalDraftApprovalReceipt, string) {
		t.Helper()
		text := "Synthetic agreement: " + rate + " per hour for two service hours."
		source := importWorkflowSource(t, handler, filename, "project-selective-reopen", agreementID, text)
		span := createWorkflowSpan(t, handler, source.ID, len(text))
		assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
			SpanID: span.ID, ProjectID: "project-selective-reopen", AgreementID: agreementID,
			Predicate: "Hourly rate", Value: rate + " per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		})
		if linked := syncWorkflowSource(t, handler, source.ID, "extracted"); linked.AssertionVersionsLinked != 1 || linked.Source.SourceID != source.ID {
			t.Fatalf("link source/assertion for %s = %+v; want exact synthetic source and one assertion", filename, linked)
		}
		draft := validPreviewRequest(assertion)
		draft.InvoiceDate = "2026-11-15"
		draft.Items[0].UnitAmount = amount
		preview := previewWorkflowDraft(t, handler, draft)
		if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 || len(preview.Evidence) != 1 ||
			preview.Evidence[0].AssertionID != assertion.ID || preview.Evidence[0].Version != assertion.Version ||
			preview.Evidence[0].SourceID != source.ID || preview.Evidence[0].SourceSHA != source.SHA256 {
			t.Fatalf("source-backed draft preview for %s = %+v; want exact current source/assertion", filename, preview)
		}
		draft.OperationID = preview.Preview.CandidateOperationID
		reservation := invoiceDraftReservationRequest{
			Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
		}
		reserve := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, reservation))
		if reserve.Code != http.StatusCreated {
			t.Fatalf("reserve %s draft = %d %s; want 201", filename, reserve.Code, reserve.Body.String())
		}
		reviewResponse := apiJSON(t, handler, http.MethodPost,
			"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
		if reviewResponse.Code != http.StatusOK {
			t.Fatalf("review %s draft = %d %s; want 200", filename, reviewResponse.Code, reviewResponse.Body.String())
		}
		var review execution.PayPalDraftReview
		if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
			t.Fatalf("decode %s draft review: %v", filename, err)
		}
		approval, nonce := verifySyntheticDraftApprovalAPIWithApprovalCount(t, handler, draft.OperationID, review, approvalCount)
		if approval.OperationID != draft.OperationID || approval.ApprovalID == "" || approval.Authorization != "approved" || approval.ProviderContacted {
			t.Fatalf("approval for %s = %+v; want exact approved operation with no provider contact", filename, approval)
		}
		return source, assertion, draft, approval, nonce
	}

	baselineSource, baselineAssertion, baselineDraft, baselineApproval, baselineNonce :=
		createApprovedDraft("synthetic-baseline.txt", "agreement-current", "USD 75.25", "75.25", 1)
	_, _, unrelatedDraft, unrelatedApproval, _ :=
		createApprovedDraft("synthetic-unrelated.txt", "agreement-other", "USD 42.00", "42.00", 2)

	for _, operationID := range []string{baselineDraft.OperationID, unrelatedDraft.OperationID} {
		response := apiJSON(t, handler, http.MethodGet,
			"/api/v1/execution/operations/"+operationID+"/approval-readiness", "")
		var readiness execution.ExactActionApprovalReadiness
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &readiness) != nil ||
			readiness.Status != "current" || !readiness.Current || !readiness.OwnerProofVerified || readiness.ProviderWritesEnabled {
			t.Fatalf("approval readiness before amendment for %s = %d %+v %s; want current exact proof", operationID, response.Code, readiness, response.Body.String())
		}
	}

	amendmentText := "Synthetic amendment: USD 90.00 per hour, effective October 1."
	amendmentSource := importWorkflowSource(t, handler, "synthetic-amendment.txt", "project-selective-reopen", "agreement-current", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendmentSource.ID, len(amendmentText))
	successor := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-selective-reopen", AgreementID: "agreement-current",
		Predicate: "Hourly rate", Value: "USD 90.00 per hour", ValidFrom: "2026-10-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: baselineAssertion.ID,
	})
	if linked := syncWorkflowSource(t, handler, amendmentSource.ID, "extracted"); linked.AssertionVersionsLinked != 1 || linked.Source.SourceID != amendmentSource.ID {
		t.Fatalf("link amended source/successor assertion = %+v; want exact amendment link", linked)
	}
	if _, err := store.DeclareSourcePredecessor(amendmentSource.ID, baselineSource.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(amendment, baseline): %v", err)
	}

	assertReadiness := func(expectedStatus string, operationID, approvalID string) {
		t.Helper()
		response := apiJSON(t, handler, http.MethodGet,
			"/api/v1/execution/operations/"+operationID+"/approval-readiness", "")
		var readiness execution.ExactActionApprovalReadiness
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &readiness) != nil ||
			readiness.OperationID != operationID || readiness.ApprovalID != approvalID || readiness.Status != expectedStatus ||
			readiness.Current != (expectedStatus == "current") || !readiness.OwnerProofVerified || !readiness.ReadOnly || readiness.ProviderWritesEnabled {
			t.Fatalf("approval readiness %s for %s = %d %+v %s; want %s and exact proof binding", expectedStatus, operationID, response.Code, readiness, response.Body.String(), expectedStatus)
		}
	}
	assertReadiness("stale", baselineDraft.OperationID, baselineApproval.ApprovalID)
	assertReadiness("current", unrelatedDraft.OperationID, unrelatedApproval.ApprovalID)

	oldHandler, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatalf("synthetic handler type = %T; want closeable handler", handler)
	}
	oldHandler.Close()
	if err := ledger.Close(); err != nil {
		t.Fatalf("close execution ledger before reopen: %v", err)
	}
	ledgerOpen = false
	ledger, err = execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("reopen synthetic execution ledger: %v", err)
	}
	ledgerOpen = true
	handler = newSyntheticSourceToResultHandler(store, ledger)
	recoveredHandler, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatalf("recovered synthetic handler type = %T; want closeable handler", handler)
	}
	t.Cleanup(recoveredHandler.Close)

	assertRecoveredReadiness := func(expectedStatus string, operationID, approvalID string) {
		t.Helper()
		response := apiJSON(t, handler, http.MethodGet,
			"/api/v1/execution/operations/"+operationID+"/approval-readiness", "")
		var readiness execution.ExactActionApprovalReadiness
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &readiness) != nil ||
			readiness.OperationID != operationID || readiness.ApprovalID != approvalID || readiness.Status != expectedStatus ||
			readiness.Current != (expectedStatus == "current") || !readiness.OwnerProofVerified || !readiness.ReadOnly || readiness.ProviderWritesEnabled {
			t.Fatalf("approval readiness after reopen %s for %s = %d %+v %s; want %s", expectedStatus, operationID, response.Code, readiness, response.Body.String(), expectedStatus)
		}
	}
	assertRecoveredReadiness("stale", baselineDraft.OperationID, baselineApproval.ApprovalID)
	assertRecoveredReadiness("current", unrelatedDraft.OperationID, unrelatedApproval.ApprovalID)

	denial := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+baselineDraft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	var denialBody map[string]string
	if denial.Code != http.StatusConflict || json.Unmarshal(denial.Body.Bytes(), &denialBody) != nil ||
		denialBody["error_code"] != "draft_approval_revoked_stale_evidence" || denialBody["error"] == "" {
		t.Fatalf("stale draft review after reopen = %d %s; want explicit stale-evidence 409", denial.Code, denial.Body.String())
	}
	if _, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(ctx, ledger, baselineDraft.OperationID,
		baselineApproval.ApprovalID, baselineNonce, true); !errors.Is(err, execution.ErrDraftNotReady) {
		t.Fatalf("old exact approval after reopen = %v; want blocked before any attempt", err)
	}
	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("read operation activity after recovery: %v", err)
	}
	states := make(map[string]execution.OperationActivity, len(activity))
	for _, operation := range activity {
		states[operation.OperationID] = operation
	}
	if dependent := states[baselineDraft.OperationID]; dependent.AuthorizationStatus != "revoked" || dependent.ExecutionStatus != "blocked" || dependent.AttemptStatus != "" || dependent.ReceiptID != "" {
		t.Fatalf("dependent operation after reopen = %+v; want revoked/blocked without attempt/receipt", dependent)
	}
	if unrelated := states[unrelatedDraft.OperationID]; unrelated.AuthorizationStatus != "approved" || unrelated.ExecutionStatus != "pending" || unrelated.AttemptStatus != "" || unrelated.ReceiptID != "" {
		t.Fatalf("unrelated operation after reopen = %+v; want current approved/pending without attempts", unrelated)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 2 || verification.ReceiptsChecked != 0 {
		t.Fatalf("VerifyExecutionReceiptChain(after reopen) = %+v, %v; want two exact approvals and no provider result receipts", verification, err)
	}
	assertionHistory := store.Overview().Assertions
	retained := map[string]evidence.Assertion{}
	for _, assertion := range assertionHistory {
		retained[assertion.ID] = assertion
	}
	if retained[baselineAssertion.ID].Version != baselineAssertion.Version {
		t.Fatalf("historical baseline assertion after amendment/reopen = %+v; want retained version %d", retained[baselineAssertion.ID], baselineAssertion.Version)
	}
	if retained[successor.ID].Version != successor.Version || retained[successor.ID].SupersedesAssertion != baselineAssertion.ID {
		t.Fatalf("successor assertion after amendment/reopen = %+v; want retained exact successor of baseline", retained[successor.ID])
	}
}
