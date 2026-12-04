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

// TestSyntheticUnknownReconciliationNegativeSearchesStayCreateFree exercises
// the connected API and ledger behavior when a prior fake create response was
// lost but read-only reconciliation cannot prove one exact provider match.
// The fake reconciler has no create method; this is synthetic API evidence, not
// installed-product, live-PayPal, or dispatch-gate qualification.
func TestSyntheticUnknownReconciliationNegativeSearchesStayCreateFree(t *testing.T) {
	cases := []struct {
		name             string
		searchOutcome    string
		wantAPIStatus    execution.PayPalDraftReconciliationStatus
		wantLedgerStatus string
		wantSearchCalls  int
		wantRetryStatus  int
	}{
		{
			name:          "missing match stays unknown and permits only another read",
			searchOutcome: "no_match", wantAPIStatus: execution.PayPalDraftReconciliationUnknown,
			wantLedgerStatus: "unknown", wantSearchCalls: 2, wantRetryStatus: http.StatusOK,
		},
		{
			name:          "wrong invoice number requires review and blocks replay",
			searchOutcome: "wrong_invoice_number", wantAPIStatus: execution.PayPalDraftReconciliationReviewNeeded,
			wantLedgerStatus: "mismatch", wantSearchCalls: 1, wantRetryStatus: http.StatusConflict,
		},
		{
			name:          "multiple matches require review and block replay",
			searchOutcome: "multiple_matches", wantAPIStatus: execution.PayPalDraftReconciliationReviewNeeded,
			wantLedgerStatus: "mismatch", wantSearchCalls: 1, wantRetryStatus: http.StatusConflict,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
			if err != nil {
				t.Fatalf("execution.OpenLedger(synthetic UNKNOWN reconciliation): %v", err)
			}
			t.Cleanup(func() { _ = ledger.Close() })

			handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
			closeable, ok := handler.(*closeableHandler)
			if !ok || closeable.api == nil {
				t.Fatalf("synthetic source-to-result handler type = %T; want closeable API handler", handler)
			}
			t.Cleanup(closeable.Close)
			identity, ok := closeable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
			if !ok {
				t.Fatalf("synthetic PayPal identity type = %T; want source-to-result identity", closeable.api.paypalIdentity)
			}

			const projectID = "project-unknown-negative-search"
			const agreementID = "agreement-unknown-negative-search"
			source := createProofClassifiedSyntheticSource(t, handler, "synthetic-unknown-search-agreement.txt",
				"Synthetic agreement. Rate is USD 75.25 per hour.", projectID, agreementID,
				"Rate is USD 75.25 per hour.", "Hourly rate", "USD 75.25 per hour", "")
			draft, _, _, approval, nonce := reserveAndApproveProofClassifiedDraft(
				t, handler, source.assertion, "2026-11-06", "75.25", 1)
			fixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
				ctx, ledger, draft.OperationID, approval.ApprovalID, nonce, true)
			if err != nil || fixture.CreateCalls != 1 || fixture.ReadbackCalls != 0 || len(fixture.ProviderInvoiceJSON) == 0 {
				t.Fatalf("fake ambiguous create = %+v, %v; want one create, no create-time readback, and retained synthetic invoice", fixture, err)
			}
			activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
			if err != nil {
				t.Fatalf("ListOperationActivity(after ambiguous create): %v", err)
			}
			unknown := findSyntheticOperationActivity(t, activity, draft.OperationID)
			if unknown.ExecutionStatus != "unknown" || unknown.AttemptStatus != "unknown" ||
				unknown.AuthorizationStatus != "consumed" || unknown.ReceiptID != "" {
				t.Fatalf("operation after lost fake create response = %+v; want consumed approval, UNKNOWN attempt, no result receipt", unknown)
			}

			reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
				ledger, draft.OperationID, fixture.ProviderInvoiceJSON)
			if err != nil {
				t.Fatalf("NewSyntheticUnknownDraftReconcilerForIntegrationTest: %v", err)
			}
			if err := reconciler.SetSearchOutcomeForIntegrationTest(testCase.searchOutcome); err != nil {
				t.Fatalf("SetSearchOutcomeForIntegrationTest(%q): %v", testCase.searchOutcome, err)
			}
			closeable.api.paypalIdentity = &syntheticUnknownRecoveryIdentity{
				syntheticSourceToResultIdentity: identity,
				reconciler:                      reconciler,
			}

			reconcilePath := "/api/v1/execution/operations/" + draft.OperationID + "/reconcile"
			response := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`)
			var result struct {
				OperationID                  string                                    `json:"operation_id"`
				Status                       execution.PayPalDraftReconciliationStatus `json:"status"`
				ReadOnly                     bool                                      `json:"read_only"`
				ProviderStateChangeAttempted bool                                      `json:"provider_state_change_attempted"`
			}
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil ||
				result.OperationID != draft.OperationID || result.Status != testCase.wantAPIStatus ||
				!result.ReadOnly || result.ProviderStateChangeAttempted {
				t.Fatalf("POST reconcile(%s) = %d %+v %s; want %q, read-only, no provider state change", testCase.searchOutcome,
					response.Code, result, response.Body.String(), testCase.wantAPIStatus)
			}
			for _, privateValue := range []string{"INV2-SYNTHETIC", "BHGQ-WRONG-INVOICE", source.span.Quote} {
				if strings.Contains(response.Body.String(), privateValue) {
					t.Errorf("POST reconcile(%s) exposed private provider/evidence value %q", testCase.searchOutcome, privateValue)
				}
			}
			if _, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(
				ctx, ledger, draft.OperationID, approval.ApprovalID, nonce, true); !errors.Is(err, execution.ErrDraftNotReady) {
				t.Fatalf("replay consumed exact approval after UNKNOWN reconciliation = %v; want rejection before any second create", err)
			}

			retry := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`)
			if retry.Code != testCase.wantRetryStatus {
				t.Fatalf("POST reconcile(replay after %s) = %d %s; want %d", testCase.searchOutcome,
					retry.Code, retry.Body.String(), testCase.wantRetryStatus)
			}
			searchCalls, readbackCalls := reconciler.ReconciliationCalls()
			if searchCalls != testCase.wantSearchCalls || readbackCalls != 0 || fixture.CreateCalls != 1 {
				t.Fatalf("fake calls after reconcile/replay(%s) = create %d search %d readback %d; want 1/%d/0",
					testCase.searchOutcome, fixture.CreateCalls, searchCalls, readbackCalls, testCase.wantSearchCalls)
			}
			activity, err = ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
			if err != nil {
				t.Fatalf("ListOperationActivity(after reconciliation replay): %v", err)
			}
			after := findSyntheticOperationActivity(t, activity, draft.OperationID)
			if after.ExecutionStatus != testCase.wantLedgerStatus || after.AttemptStatus != testCase.wantLedgerStatus ||
				after.AuthorizationStatus != "consumed" {
				t.Fatalf("operation after reconcile/replay(%s) = %+v; want status %q with consumed approval", testCase.searchOutcome, after, testCase.wantLedgerStatus)
			}
			verification, err := ledger.VerifyExecutionReceiptChain(ctx)
			if err != nil || !verification.Verified {
				t.Fatalf("VerifyExecutionReceiptChain(after %s) = %+v, %v; want verified history", testCase.searchOutcome, verification, err)
			}
		})
	}
}
