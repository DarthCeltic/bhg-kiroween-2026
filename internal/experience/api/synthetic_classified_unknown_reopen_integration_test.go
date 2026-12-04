//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// The API remains the consumer on both sides of the ledger reopen. The owner
// proof and provider are synthetic test adapters; this is not installed or
// real PayPal acceptance.
func TestProofClassifiedUnknownAPIRecoversExactReceiptAfterLedgerReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "execution.db")
	firstLedger, err := execution.OpenLedger(path)
	if err != nil {
		t.Fatalf("open first execution ledger: %v", err)
	}
	firstOpen := true
	t.Cleanup(func() {
		if firstOpen {
			_ = firstLedger.Close()
		}
	})
	firstHandler := newSyntheticSourceToResultHandler(evidence.NewStore(), firstLedger)
	firstCloseable, ok := firstHandler.(*closeableHandler)
	if !ok || firstCloseable.api == nil {
		t.Fatalf("first API handler type = %T; want closeable handler", firstHandler)
	}
	firstHandlerOpen := true
	t.Cleanup(func() {
		if firstHandlerOpen {
			firstCloseable.Close()
		}
	})

	const quote = "Rate is USD 75.25 per hour."
	classified := createProofClassifiedSyntheticSource(t, firstHandler, "synthetic-reopen-agreement.txt",
		"Synthetic agreement. "+quote, "project-classified-reopen", "agreement-classified-reopen",
		quote, "Hourly rate", "USD 75.25 per hour", "")
	draft, preview, review, approval, nonce := reserveAndApproveProofClassifiedDraft(
		t, firstHandler, classified.assertion, "2026-11-06", "75.25", 1)
	if preview.Evidence[0].SourceID != classified.source.ID || review.Evidence[0].Quote != quote ||
		approval.Authorization != "approved" || nonce == "" {
		t.Fatalf("API preview/review/approval lost exact classified source: preview=%+v review=%+v approval=%+v", preview, review, approval)
	}
	fixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, firstLedger, draft.OperationID, approval.ApprovalID, nonce, true)
	if err != nil || fixture.CreateCalls != 1 || fixture.ReadbackCalls != 0 || len(fixture.ProviderInvoiceJSON) == 0 {
		t.Fatalf("synthetic lost DRAFT response = %+v, %v; want one create and UNKNOWN", fixture, err)
	}
	firstCloseable.Close()
	firstHandlerOpen = false
	if err := firstLedger.Close(); err != nil {
		t.Fatalf("close first ledger before API restart: %v", err)
	}
	firstOpen = false

	reopened, err := execution.OpenLedger(path)
	if err != nil {
		t.Fatalf("reopen execution ledger: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	secondHandler := newSyntheticSourceToResultHandler(evidence.NewStore(), reopened)
	secondCloseable, ok := secondHandler.(*closeableHandler)
	if !ok || secondCloseable.api == nil {
		t.Fatalf("reopened API handler type = %T; want closeable handler", secondHandler)
	}
	defer secondCloseable.Close()
	identity, ok := secondCloseable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("reopened PayPal test adapter type = %T", secondCloseable.api.paypalIdentity)
	}
	reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		reopened, draft.OperationID, fixture.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct exact read-only fake reconciler: %v", err)
	}
	activityResponse := apiJSON(t, secondHandler, http.MethodGet, "/api/v1/execution/operations", "")
	var before executionActivityResponse
	if activityResponse.Code != http.StatusOK || json.Unmarshal(activityResponse.Body.Bytes(), &before) != nil ||
		len(before.Operations) != 1 || before.Operations[0].OperationID != draft.OperationID ||
		before.Operations[0].ExecutionStatus != "unknown" || before.Operations[0].AuthorizationStatus != "consumed" ||
		before.Operations[0].ReceiptID != "" {
		t.Fatalf("reopened UI activity before reconciliation = %d %+v %s; want consumed UNKNOWN without receipt",
			activityResponse.Code, before, activityResponse.Body.String())
	}
	// The session Evidence store was lost on restart. A source-scope read must
	// invalidate that proof's currentness without erasing historical evidence
	// or converting the already-UNKNOWN provider result into a new write.
	frontierResponse := apiJSON(t, secondHandler, http.MethodGet, "/api/v1/execution/source-frontier", "")
	var frontier execution.SourceFrontierSnapshot
	if frontierResponse.Code != http.StatusOK || json.Unmarshal(frontierResponse.Body.Bytes(), &frontier) != nil ||
		len(frontier.Sources) != 0 {
		t.Fatalf("reopened source frontier = %d %+v %s; want no unresolved extracted source",
			frontierResponse.Code, frontier, frontierResponse.Body.String())
	}
	pathToReconcile := "/api/v1/execution/operations/" + draft.OperationID + "/reconcile"
	secondCloseable.api.paypalIdentity = &syntheticIntegrityFailureIdentity{syntheticSourceToResultIdentity: identity}
	integrityResponse := apiJSON(t, secondHandler, http.MethodPost, pathToReconcile, `{"confirm":true}`)
	if integrityResponse.Code != http.StatusConflict || !strings.Contains(strings.ToLower(integrityResponse.Body.String()), "integrity") {
		t.Fatalf("reconciliation integrity failure = %d %s; want explicit conflict before provider reads",
			integrityResponse.Code, integrityResponse.Body.String())
	}
	if searches, reads := reconciler.ReconciliationCalls(); searches != 0 || reads != 0 {
		t.Fatalf("fake provider calls after integrity denial = %d/%d; want zero", searches, reads)
	}
	secondCloseable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
		syntheticSourceToResultIdentity: identity, reconciler: reconciler,
	}
	unconfirmed := apiJSON(t, secondHandler, http.MethodPost, pathToReconcile, `{"confirm":false}`)
	if unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed reconciliation = %d %s; want explicit owner confirmation", unconfirmed.Code, unconfirmed.Body.String())
	}
	response := apiJSON(t, secondHandler, http.MethodPost, pathToReconcile, `{"confirm":true}`)
	var recovered executionReconciliationResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &recovered) != nil ||
		recovered.OperationID != draft.OperationID || recovered.Status != execution.PayPalDraftReconciliationVerified ||
		!recovered.ReadOnly || recovered.ProviderStateChangeAttempted || strings.Contains(response.Body.String(), "INV2-") {
		t.Fatalf("reopened API reconciliation = %d %+v %s; want bounded read-only verified result",
			response.Code, recovered, response.Body.String())
	}
	if searches, reads := reconciler.ReconciliationCalls(); searches != 1 || reads != 1 {
		t.Fatalf("fake provider reconciliation calls = %d/%d; want one search and GET", searches, reads)
	}
	resultResponse := apiJSON(t, secondHandler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/result-review", `{"confirm_sensitive_review":true}`)
	var result execution.PayPalVerifiedResultReview
	if resultResponse.Code != http.StatusOK || json.Unmarshal(resultResponse.Body.Bytes(), &result) != nil ||
		result.OperationID != draft.OperationID || result.ReceiptID == "" || !result.ReceiptChainVerified ||
		result.ExecutionStatus != "verified" || !result.ReadOnly || result.ProviderWritesEnabled ||
		len(result.Evidence) != 1 || result.Evidence[0].SourceID != classified.source.ID ||
		result.Evidence[0].SourceSHA256 != classified.source.SHA256 ||
		result.Evidence[0].AssertionID != classified.assertion.ID ||
		result.Evidence[0].Version != classified.assertion.Version || result.Evidence[0].Quote != quote {
		t.Fatalf("reopened UI result review = %d %+v %s; want exact citation and verified receipt",
			resultResponse.Code, result, resultResponse.Body.String())
	}
	verificationResponse := apiJSON(t, secondHandler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	var verification executionReceiptVerificationResponse
	if verificationResponse.Code != http.StatusOK || json.Unmarshal(verificationResponse.Body.Bytes(), &verification) != nil ||
		!verification.Verified || verification.SourceScopeProofReceiptsChecked != 1 ||
		verification.SourceScopeProofInvalidationsChecked != 1 ||
		verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 1 ||
		verification.TerminalAttemptsWithoutReceipts != 0 || !verification.ReadOnly {
		t.Fatalf("reopened UI receipt verification = %d %+v %s; want source proof, approval, and terminal receipt",
			verificationResponse.Code, verification, verificationResponse.Body.String())
	}
	activityResponse = apiJSON(t, secondHandler, http.MethodGet, "/api/v1/execution/operations", "")
	var after executionActivityResponse
	if activityResponse.Code != http.StatusOK || json.Unmarshal(activityResponse.Body.Bytes(), &after) != nil ||
		len(after.Operations) != 1 || after.Operations[0].ExecutionStatus != "verified" ||
		after.Operations[0].ReceiptID != result.ReceiptID {
		t.Fatalf("reopened UI activity after reconciliation = %d %+v %s; want verified receipt reference",
			activityResponse.Code, after, activityResponse.Body.String())
	}
	replay := apiJSON(t, secondHandler, http.MethodPost, pathToReconcile, `{"confirm":true}`)
	if replay.Code != http.StatusConflict || fixture.CreateCalls != 1 {
		t.Fatalf("reconciliation replay = %d %s; want closed terminal operation and one prior fake create", replay.Code, replay.Body.String())
	}
	if searches, reads := reconciler.ReconciliationCalls(); searches != 1 || reads != 1 {
		t.Fatalf("fake provider calls after terminal replay = %d/%d; want unchanged 1/1", searches, reads)
	}
}

type syntheticIntegrityFailureIdentity struct {
	*syntheticSourceToResultIdentity
}

func (*syntheticIntegrityFailureIdentity) ReconcileUnknownPayPalDraft(context.Context, string) (execution.PayPalDraftReconciliationStatus, error) {
	return "", execution.ErrExecutionReceiptIntegrity
}
