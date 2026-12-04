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

// TestSyntheticAmendmentCurrentnessIsRecheckedAfterLedgerReopen exercises the
// stale-approval boundary when a current approval is recovered first and the
// accepted amendment arrives afterward. The execution ledger is ordinary
// SQLite and the evidence Store stays in memory; this does not qualify the
// installed service or F13 protected-store recovery.
func TestSyntheticAmendmentCurrentnessIsRecheckedAfterLedgerReopen(t *testing.T) {
	ctx := context.Background()
	testRoot := t.TempDir()
	databasePath := filepath.Join(testRoot, "database", "execution.db")
	markerRoot := filepath.Join(testRoot, "runtime-marker")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create runtime-marker root: %v", err)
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
	approvalCount := 0
	type approvedDraft struct {
		source    evidence.Source
		assertion evidence.Assertion
		draft     invoiceDraftPreviewRequest
		approval  execution.PayPalDraftApprovalReceipt
		nonce     string
	}
	createApprovedDraft := func(filename, projectID, agreementID, rate, amount string) approvedDraft {
		t.Helper()
		text := "Synthetic agreement rate: " + rate + " per hour for two service hours."
		source := importWorkflowSource(t, handler, filename, projectID, agreementID, text)
		span := createWorkflowSpan(t, handler, source.ID, len(text))
		assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
			SpanID: span.ID, ProjectID: projectID, AgreementID: agreementID,
			Predicate: "Hourly rate", Value: rate + " per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
		})
		if linked := syncWorkflowSource(t, handler, source.ID, "extracted"); linked.AssertionVersionsLinked != 1 || linked.Source.SourceID != source.ID {
			t.Fatalf("link source/assertion for %s = %+v; want exact imported source and accepted assertion", filename, linked)
		}
		draft := validPreviewRequest(assertion)
		draft.InvoiceDate = "2026-11-15"
		draft.Items[0].UnitAmount = amount
		preview := previewWorkflowDraft(t, handler, draft)
		if preview.SourceFrontierStatus != "checked" || len(preview.BlockingSources) != 0 || len(preview.Evidence) != 1 ||
			preview.Evidence[0].AssertionID != assertion.ID || preview.Evidence[0].Version != assertion.Version ||
			preview.Evidence[0].SourceID != source.ID || preview.Evidence[0].SourceSHA != source.SHA256 {
			t.Fatalf("source-backed preview for %s = %+v; want exact current source/assertion", filename, preview)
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
		approvalCount++
		approval, nonce := verifySyntheticDraftApprovalAPIWithApprovalCount(t, handler, draft.OperationID, review, approvalCount)
		if approval.OperationID != draft.OperationID || approval.ApprovalID == "" || approval.Authorization != "approved" || approval.ProviderContacted {
			t.Fatalf("approval for %s = %+v; want exact approved operation without provider contact", filename, approval)
		}
		return approvedDraft{source: source, assertion: assertion, draft: draft, approval: approval, nonce: nonce}
	}

	dependent := createApprovedDraft("synthetic-recovered-dependent.txt", "project-recovered", "agreement-amended", "USD 75.25", "75.25")
	unrelated := createApprovedDraft("synthetic-recovered-unrelated.txt", "project-peer", "agreement-unchanged", "USD 42.00", "42.00")

	assertReadiness := func(operationID, approvalID, status string) {
		t.Helper()
		response := apiJSON(t, handler, http.MethodGet,
			"/api/v1/execution/operations/"+operationID+"/approval-readiness", "")
		var readiness execution.ExactActionApprovalReadiness
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &readiness) != nil ||
			readiness.OperationID != operationID || readiness.ApprovalID != approvalID || readiness.Status != status ||
			readiness.Current != (status == "current") || !readiness.OwnerProofVerified || !readiness.ReadOnly || readiness.ProviderWritesEnabled {
			t.Fatalf("approval readiness %s for %s = %d %+v %s; want exact proof and status %s",
				status, operationID, response.Code, readiness, response.Body.String(), status)
		}
	}
	assertReadiness(dependent.draft.OperationID, dependent.approval.ApprovalID, "current")
	assertReadiness(unrelated.draft.OperationID, unrelated.approval.ApprovalID, "current")

	closeable, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatalf("synthetic handler type = %T; want closeable handler", handler)
	}
	closeable.Close()
	if err := ledger.Close(); err != nil {
		t.Fatalf("close execution ledger before reopen: %v", err)
	}
	ledgerOpen = false
	ledger, err = execution.OpenLedgerWithRuntimeMarkerRoot(databasePath, markerRoot)
	if err != nil {
		t.Fatalf("reopen execution ledger: %v", err)
	}
	ledgerOpen = true
	handler = newSyntheticSourceToResultHandler(store, ledger)
	recovered, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatalf("recovered synthetic handler type = %T; want closeable handler", handler)
	}
	t.Cleanup(recovered.Close)
	assertReadiness(dependent.draft.OperationID, dependent.approval.ApprovalID, "current")
	assertReadiness(unrelated.draft.OperationID, unrelated.approval.ApprovalID, "current")

	const amendmentText = "Synthetic amendment: USD 90.00 per hour, effective October 1."
	amendmentSource := importWorkflowSource(t, handler, "synthetic-recovered-amendment.txt", "project-recovered", "agreement-amended", amendmentText)
	amendmentSpan := createWorkflowSpan(t, handler, amendmentSource.ID, len(amendmentText))
	successor := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: amendmentSpan.ID, ProjectID: "project-recovered", AgreementID: "agreement-amended",
		Predicate: "Hourly rate", Value: "USD 90.00 per hour", ValidFrom: "2026-10-01", ValidUntil: "2027-01-01",
		SupersedesAssertionID: dependent.assertion.ID,
	})
	if linked := syncWorkflowSource(t, handler, amendmentSource.ID, "extracted"); linked.AssertionVersionsLinked != 1 || linked.Source.SourceID != amendmentSource.ID {
		t.Fatalf("link amended source/successor assertion = %+v; want exact amended source and assertion", linked)
	}
	if _, err := store.DeclareSourcePredecessor(amendmentSource.ID, dependent.source.ID); err != nil {
		t.Fatalf("DeclareSourcePredecessor(amendment, baseline): %v", err)
	}
	if successor.SupersedesAssertion != dependent.assertion.ID || successor.Version != dependent.assertion.Version+1 ||
		successor.ProjectID != dependent.assertion.ProjectID || successor.AgreementID != dependent.assertion.AgreementID {
		t.Fatalf("accepted successor = %+v; want exact next version of the amended agreement", successor)
	}

	assertReadiness(dependent.draft.OperationID, dependent.approval.ApprovalID, "stale")
	assertReadiness(unrelated.draft.OperationID, unrelated.approval.ApprovalID, "current")
	denial := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+dependent.draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	var denialBody map[string]string
	if denial.Code != http.StatusConflict || json.Unmarshal(denial.Body.Bytes(), &denialBody) != nil ||
		denialBody["error_code"] != "draft_approval_revoked_stale_evidence" || denialBody["error"] == "" {
		t.Fatalf("review stale dependent operation = %d %s; want readable stale-evidence conflict", denial.Code, denial.Body.String())
	}
	if _, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(ctx, ledger,
		dependent.draft.OperationID, dependent.approval.ApprovalID, dependent.nonce, true); !errors.Is(err, execution.ErrDraftNotReady) {
		t.Fatalf("complete stale dependent approval after reopened ledger = %v; want denial before fake provider access", err)
	}
	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("read operation activity after amended evidence: %v", err)
	}
	states := make(map[string]execution.OperationActivity, len(activity))
	for _, item := range activity {
		states[item.OperationID] = item
	}
	if got := states[dependent.draft.OperationID]; got.OperationID != dependent.draft.OperationID ||
		got.AuthorizationStatus != "revoked" || got.ExecutionStatus != "blocked" || got.AttemptStatus != "" || got.ReceiptID != "" {
		t.Fatalf("dependent operation after post-reopen amendment = %+v; want revoked/blocked with no attempt or receipt", got)
	}
	if got := states[unrelated.draft.OperationID]; got.OperationID != unrelated.draft.OperationID ||
		got.AuthorizationStatus != "approved" || got.ExecutionStatus != "pending" || got.AttemptStatus != "" || got.ReceiptID != "" {
		t.Fatalf("unrelated operation after post-reopen amendment = %+v; want current approved/pending and untouched", got)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 2 || verification.ReceiptsChecked != 0 {
		t.Fatalf("VerifyExecutionReceiptChain(after post-reopen amendment) = %+v, %v; want two approvals and no provider-result receipts", verification, err)
	}
}
