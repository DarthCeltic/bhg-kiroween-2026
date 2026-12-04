//go:build bhg_synthetic_integration

package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// The Watch comparison is review-only. An accepted assertion amendment is the
// separate authoritative change that makes the old one-use action stale.
// This tagged test explicitly fault-injects a lost reply after one synthetic
// fake DRAFT create, then checks durable UNKNOWN, no blind retry, and exact
// read-only receipt recovery. Synthetic owner and gate fixtures here are not
// merchant-authority evidence or production gate qualification.
func TestSyntheticFaultInjection_WatchAmendmentCorrectedDraftLostReplyRecovery(t *testing.T) {
	ctx := context.Background()
	ledger := seedSyntheticExecutionLedger(t, "", "")
	ledgerPath := ledger.path

	oldRequest, oldPreview := makeSyntheticDraftReservationRequest(t)
	oldRequest.ExpectedAccountReference = payPalOperationAccountReference(syntheticIntegrationAccount)
	old, err := ReserveSyntheticDraftForIntegrationTest(ctx, ledger, oldRequest)
	if err != nil || old.PayloadSHA256 != oldPreview.PayloadSHA256 {
		t.Fatalf("reserve original exact action = %+v, %v", old, err)
	}
	oldProof, err := syntheticIntegrationOwnerProof(ctx, ledger, old.OperationID)
	if err != nil {
		t.Fatalf("prepare original test-only owner proof: %v", err)
	}
	oldApproval, oldNonce, err := ApproveSyntheticDraftForIntegrationTestWithNonce(ctx, ledger, old.OperationID, oldProof)
	if err != nil {
		t.Fatalf("approve original exact action: %v", err)
	}

	amendment, successor := syntheticDraftAmendmentFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, amendment, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
		t.Fatalf("accept synthetic source and assertion amendment: %v", err)
	}
	stale, err := ledger.ReadExactActionApprovalReadiness(ctx, old.OperationID)
	if err != nil || stale.Status != "stale" || stale.Current || stale.ApprovalID != oldApproval.ApprovalID ||
		!strings.Contains(strings.ToLower(strings.Join(stale.Blockers, " ")), "supersed") {
		t.Fatalf("old exact approval after accepted amendment = %+v, %v; want stale source reason", stale, err)
	}
	oldCreates, oldReads, err := AttemptApprovedSyntheticDraftWithCountedFakeAdapterForIntegrationTest(
		ctx, ledger, old.OperationID, oldApproval.ApprovalID, oldNonce, true)
	if !errors.Is(err, ErrApprovalRejected) || oldCreates != 0 || oldReads != 0 {
		t.Fatalf("stale old action reached fake adapter: create/readback %d/%d, error %v", oldCreates, oldReads, err)
	}

	correctedRequest := oldRequest
	correctedRequest.Input.OperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	correctedRequest.Input.Items = append([]DraftLineItemPreview(nil), oldRequest.Input.Items...)
	correctedRequest.Input.Items[0].UnitAmount = "175.00"
	correctedRequest.Evidence = []PayPalDraftEvidenceVersion{{AssertionID: successor.AssertionID, Version: successor.Version}}
	correctedPreview, err := BuildPayPalDraftPreview(correctedRequest.Input)
	if err != nil || correctedPreview.PayloadSHA256 == oldPreview.PayloadSHA256 {
		t.Fatalf("preview corrected exact payload = %+v, %v; want changed payload", correctedPreview, err)
	}
	correctedRequest.ExpectedPayloadSHA256 = correctedPreview.PayloadSHA256
	correctedRequest.ExpectedEvidenceSHA256, err = HashPayPalDraftEvidenceBindings([]PayPalDraftEvidenceBinding{{
		AssertionID: successor.AssertionID, Version: successor.Version,
		ProjectID: successor.ProjectID, AgreementID: successor.AgreementID,
		Predicate: successor.Predicate, Value: successor.Value, ValidFrom: successor.ValidFrom,
		SourceID: successor.SourceID, SourceSHA: successor.SourceSHA256,
	}})
	if err != nil {
		t.Fatalf("bind corrected preview to accepted assertion: %v", err)
	}
	corrected, err := ReserveSyntheticDraftForIntegrationTest(ctx, ledger, correctedRequest)
	if err != nil || corrected.OperationID != correctedPreview.CandidateOperationID || corrected.ProviderContacted ||
		corrected.ApprovalCreated || corrected.EvidenceSHA256 != correctedRequest.ExpectedEvidenceSHA256 {
		t.Fatalf("corrected successor reservation = %+v, %v; want local fresh exact review", corrected, err)
	}
	missing, err := ledger.ReadExactActionApprovalReadiness(ctx, corrected.OperationID)
	if err != nil || missing.Status != "missing" || missing.Current || missing.ApprovalID != "" {
		t.Fatalf("corrected operation before fresh action = %+v, %v; want no transferred approval", missing, err)
	}
	review, err := ledger.LoadSyntheticPayPalDraftReview(ctx, corrected.OperationID)
	if err != nil || review.PayloadSHA256 != correctedPreview.PayloadSHA256 ||
		len(review.Evidence) != 1 || review.Evidence[0].AssertionID != successor.AssertionID ||
		review.Evidence[0].Version != successor.Version || review.Evidence[0].SourceSHA256 != amendment.SHA256 ||
		review.Evidence[0].Quote != string(amendment.Content) {
		t.Fatalf("corrected owner review = %+v, %v; want exact amended passage", review, err)
	}
	proof, err := syntheticIntegrationOwnerProof(ctx, ledger, corrected.OperationID)
	if err != nil {
		t.Fatalf("prepare fresh corrected owner action: %v", err)
	}
	approval, nonce, err := ApproveSyntheticDraftForIntegrationTestWithNonce(ctx, ledger, corrected.OperationID, proof)
	if err != nil || approval.OperationID != corrected.OperationID || approval.ApprovalID == oldApproval.ApprovalID {
		t.Fatalf("fresh corrected approval = %+v, %v; want distinct exact action", approval, err)
	}

	lost, err := FailApprovedSyntheticDraftAfterCreateForIntegrationTest(ctx, ledger,
		corrected.OperationID, approval.ApprovalID, nonce, true)
	if err != nil || lost.CreateCalls != 1 || lost.ReadbackCalls != 0 {
		t.Fatalf("fake provider accepted one DRAFT with lost response = %+v, %v", lost, err)
	}
	assertDraftState(t, ledger, corrected.OperationID, "unknown")
	var providerInvoice paypalInvoice
	if err := json.Unmarshal(lost.ProviderInvoiceJSON, &providerInvoice); err != nil ||
		providerInvoice.Status != "DRAFT" || providerInvoice.Detail.InvoiceNumber != corrected.InvoiceNumber ||
		providerInvoice.Amount.Value != "175.00" {
		t.Fatalf("retained fake provider DRAFT = %+v, %v; want reviewed invoice and total", providerInvoice, err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close UNKNOWN execution ledger: %v", err)
	}
	ledger, err = openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen UNKNOWN execution ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	if reopenedStale, err := ledger.ReadExactActionApprovalReadiness(ctx, old.OperationID); err != nil ||
		reopenedStale.Status != "stale" || reopenedStale.Current || reopenedStale.ApprovalID != oldApproval.ApprovalID {
		t.Fatalf("old approval after reopen = %+v, %v; want retained stale denial", reopenedStale, err)
	}
	assertDraftState(t, ledger, corrected.OperationID, "unknown")
	if consumed, err := ledger.ReadExactActionApprovalReadiness(ctx, corrected.OperationID); err != nil ||
		consumed.Status != "consumed" || consumed.Current {
		t.Fatalf("reopened UNKNOWN approval = %+v, %v; want consumed", consumed, err)
	}
	retryCreator := &syntheticIntegrationDraftCreator{}
	if _, err := ledger.dispatchDraft(ctx, retryCreator, approval.ApprovalID, nonce, syntheticIntegrationAccount); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("blind create retry after lost reply and reopen = %v; want consumed-approval denial", err)
	}
	if retryCreator.createCalls != 0 || retryCreator.readbackCalls != 0 {
		t.Fatalf("blind retry touched fake provider: create/readback %d/%d; want zero", retryCreator.createCalls, retryCreator.readbackCalls)
	}
	assertDraftState(t, ledger, corrected.OperationID, "unknown")
	reconciler, err := NewSyntheticUnknownDraftReconcilerForIntegrationTest(ledger, corrected.OperationID, lost.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct read-only reconciler after reopen: %v", err)
	}
	status, err := reconciler.ReconcileUnknownPayPalDraft(ctx, corrected.OperationID)
	searches, readbacks := reconciler.ReconciliationCalls()
	if err != nil || status != PayPalDraftReconciliationVerified || searches != 1 || readbacks != 1 || lost.CreateCalls != 1 {
		t.Fatalf("exact GET recovery = %q, %v; search/readback/create %d/%d/%d", status, err, searches, readbacks, lost.CreateCalls)
	}
	result, err := ledger.LoadSyntheticPayPalVerifiedResultReview(ctx, corrected.OperationID)
	if err != nil || result.OperationID != corrected.OperationID || result.AccountReference != corrected.AccountReference ||
		result.PayloadSHA256 != corrected.PayloadSHA256 || result.EvidenceSHA256 != corrected.EvidenceSHA256 ||
		!bytes.Equal(result.Payload, correctedPreview.Payload) || len(result.Evidence) != 1 ||
		result.Evidence[0].SourceID != successor.SourceID || result.Evidence[0].SourceSHA256 != amendment.SHA256 ||
		result.Evidence[0].Quote != string(amendment.Content) || !result.ReceiptChainVerified ||
		result.ReceiptID == "" || result.ReceiptSHA256 == "" || !result.HistoricalSnapshot || !result.ReadOnly ||
		result.ProviderWritesEnabled {
		t.Fatalf("recovered exact corrected result and retained receipt = %+v, %v", result, err)
	}
	if _, err := reconciler.ReconcileUnknownPayPalDraft(ctx, corrected.OperationID); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("replay after verified receipt = %v; want local denial", err)
	}
	if searches, readbacks = reconciler.ReconciliationCalls(); searches != 1 || readbacks != 1 || lost.CreateCalls != 1 {
		t.Fatalf("replay changed provider calls: search/readback/create %d/%d/%d", searches, readbacks, lost.CreateCalls)
	}
}
