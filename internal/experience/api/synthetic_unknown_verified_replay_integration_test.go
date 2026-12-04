//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestSyntheticVerifiedUnknownReconciliationReplayDoesNotRepeatReads proves a
// lost create response remains one UNKNOWN operation until a read-only search
// and exact readback verify it. Replaying the reconciliation route after
// verification must be rejected before another read, and must not create a
// second operation, attempt, approval, receipt, or draft. This is synthetic
// API evidence using an ordinary SQLite ledger and test-only fake provider;
// it is not installed-product, real-owner, or live PayPal acceptance.
func TestSyntheticVerifiedUnknownReconciliationReplayDoesNotRepeatReads(t *testing.T) {
	ctx := context.Background()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(verified UNKNOWN replay): %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("synthetic API handler type = %T; want closeable handler", handler)
	}
	t.Cleanup(closeable.Close)
	identity, ok := closeable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("synthetic PayPal identity type = %T; want source-to-result identity", closeable.api.paypalIdentity)
	}

	const projectID = "project-verified-unknown-replay"
	const agreementID = "agreement-verified-unknown-replay"
	source := createProofClassifiedSyntheticSource(t, handler, "synthetic-verified-unknown-replay.txt",
		"Synthetic agreement. Rate is USD 75.25 per hour.", projectID, agreementID,
		"Rate is USD 75.25 per hour.", "Hourly rate", "USD 75.25 per hour", "")
	draft, _, _, approval, nonce := reserveAndApproveProofClassifiedDraft(
		t, handler, source.assertion, "2026-11-06", "75.25", 1)

	fixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, ledger, draft.OperationID, approval.ApprovalID, nonce, true)
	if err != nil || fixture.OperationID != draft.OperationID || fixture.CreateCalls != 1 ||
		fixture.ReadbackCalls != 0 || len(fixture.ProviderInvoiceJSON) == 0 {
		t.Fatalf("fake ambiguous create = %+v, %v; want one create, no create-time readback, and a retained synthetic invoice", fixture, err)
	}
	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil || len(activity) != 1 || activity[0].OperationID != draft.OperationID ||
		activity[0].ExecutionStatus != "unknown" || activity[0].AttemptStatus != "unknown" ||
		activity[0].AuthorizationStatus != "consumed" || activity[0].ReceiptID != "" {
		t.Fatalf("operation activity after lost create response = %+v, %v; want one UNKNOWN operation and no result receipt", activity, err)
	}

	reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		ledger, draft.OperationID, fixture.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct exact synthetic read-only reconciler: %v", err)
	}
	closeable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: identity,
		reconciler:                      reconciler,
	}
	reconcilePath := "/api/v1/execution/operations/" + draft.OperationID + "/reconcile"
	first := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`)
	var firstResult struct {
		OperationID                  string                                    `json:"operation_id"`
		Status                       execution.PayPalDraftReconciliationStatus `json:"status"`
		ReadOnly                     bool                                      `json:"read_only"`
		ProviderStateChangeAttempted bool                                      `json:"provider_state_change_attempted"`
	}
	if first.Code != http.StatusOK || json.Unmarshal(first.Body.Bytes(), &firstResult) != nil ||
		firstResult.OperationID != draft.OperationID || firstResult.Status != execution.PayPalDraftReconciliationVerified ||
		!firstResult.ReadOnly || firstResult.ProviderStateChangeAttempted {
		t.Fatalf("first exact UNKNOWN reconciliation = %d %+v %s; want verified read-only result for the same operation", first.Code, firstResult, first.Body.String())
	}
	searchCalls, readbackCalls := reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 || fixture.CreateCalls != 1 {
		t.Fatalf("fake calls after first reconciliation = create %d, search %d, readback %d; want 1/1/1", fixture.CreateCalls, searchCalls, readbackCalls)
	}

	verified, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil || len(verified) != 1 || verified[0].OperationID != draft.OperationID ||
		verified[0].ExecutionStatus != "verified" || verified[0].AttemptStatus != "verified" || verified[0].ReceiptID == "" {
		t.Fatalf("operation activity after exact readback = %+v, %v; want the single operation verified with one receipt", verified, err)
	}
	firstReceiptID := verified[0].ReceiptID

	replay := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`)
	if replay.Code != http.StatusConflict {
		t.Fatalf("replay of verified reconciliation = %d %s; want 409 before another provider read", replay.Code, replay.Body.String())
	}
	searchCalls, readbackCalls = reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 || fixture.CreateCalls != 1 {
		t.Fatalf("fake calls after verified reconciliation replay = create %d, search %d, readback %d; want unchanged 1/1/1", fixture.CreateCalls, searchCalls, readbackCalls)
	}
	afterReplay, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil || len(afterReplay) != 1 || afterReplay[0].OperationID != draft.OperationID ||
		afterReplay[0].ExecutionStatus != "verified" || afterReplay[0].AttemptStatus != "verified" ||
		afterReplay[0].ReceiptID != firstReceiptID {
		t.Fatalf("operation activity after replay = %+v, %v; want unchanged single operation and receipt %q", afterReplay, err, firstReceiptID)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 1 {
		t.Fatalf("receipt chain after verified reconciliation replay = %+v, %v; want one verified approval and one result receipt", verification, err)
	}
}
