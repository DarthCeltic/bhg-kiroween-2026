//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestSyntheticDraftReconciliationMatchesReviewedFieldsAndKeepsMismatchUnresolved
// connects the frozen local review to a synthetic returned DRAFT. Exact
// reviewed fields verify; a changed line-item field remains review-required,
// and both recovery paths have only read/reconcile calls after one prior fake
// create. This test does not qualify live PayPal, owner identity, or dispatch.
func TestSyntheticDraftReconciliationMatchesReviewedFieldsAndKeepsMismatchUnresolved(t *testing.T) {
	t.Run("exact returned draft matches the saved review", func(t *testing.T) {
		runSyntheticDraftReadbackCase(t, false)
	})
	t.Run("changed reviewed line field remains unresolved", func(t *testing.T) {
		runSyntheticDraftReadbackCase(t, true)
	})
}

func runSyntheticDraftReadbackCase(t *testing.T, mismatch bool) {
	t.Helper()
	ctx := context.Background()
	ledger, err := execution.OpenLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("execution.OpenLedger(synthetic DRAFT readback): %v", err)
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
		t.Fatalf("synthetic account identity type = %T; want test-only identity", closeable.api.paypalIdentity)
	}

	const projectID = "project-draft-readback-fields"
	const agreementID = "agreement-draft-readback-fields"
	source := createProofClassifiedSyntheticSource(t, handler, "synthetic-reviewed-draft.txt",
		"Synthetic agreement. Rate is USD 75.25 per hour.", projectID, agreementID,
		"Rate is USD 75.25 per hour.", "Hourly rate", "USD 75.25 per hour", "")
	draft, preview, review, approval, nonce := reserveAndApproveProofClassifiedDraft(
		t, handler, source.assertion, "2026-11-06", "75.25", 1)
	if review.OperationID != draft.OperationID || len(review.Evidence) != 1 ||
		review.Evidence[0].AssertionID != source.assertion.ID || review.Evidence[0].Version != source.assertion.Version ||
		review.PayloadSHA256 != preview.Preview.PayloadSHA256 {
		t.Fatalf("saved review binding = %+v; want exact preview and accepted source assertion", review)
	}
	fixture, err := execution.FailApprovedSyntheticDraftAfterCreateForIntegrationTest(
		ctx, ledger, draft.OperationID, approval.ApprovalID, nonce, true)
	if err != nil || fixture.OperationID != draft.OperationID || fixture.CreateCalls != 1 ||
		fixture.ReadbackCalls != 0 || len(fixture.ProviderInvoiceJSON) == 0 {
		t.Fatalf("fake create with lost response = %+v, %v; want one DRAFT create and no create-time readback", fixture, err)
	}
	if !mismatch {
		assertSyntheticReviewedFieldsMatchReturnedDraft(t, review.Payload, fixture.ProviderInvoiceJSON, preview.Preview.TotalAmount, preview.Preview.CurrencyCode)
	} else {
		fixture.ProviderInvoiceJSON = mutateSyntheticReturnedDraftDescription(t, fixture.ProviderInvoiceJSON)
	}

	reconciler, err := execution.NewSyntheticUnknownDraftReconcilerForIntegrationTest(
		ledger, draft.OperationID, fixture.ProviderInvoiceJSON)
	if err != nil {
		t.Fatalf("construct synthetic read-only reconciler: %v", err)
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
	wantStatus := execution.PayPalDraftReconciliationVerified
	if mismatch {
		wantStatus = execution.PayPalDraftReconciliationReviewNeeded
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil ||
		result.OperationID != draft.OperationID || result.Status != wantStatus || !result.ReadOnly || result.ProviderStateChangeAttempted {
		t.Fatalf("POST exact UNKNOWN reconciliation = %d %+v %s; want %s, read-only, no provider state change",
			response.Code, result, response.Body.String(), wantStatus)
	}
	if mismatch && (strings.Contains(response.Body.String(), "INV2-") || strings.Contains(response.Body.String(), "75.25") ||
		strings.Contains(response.Body.String(), "80.25") || strings.Contains(response.Body.String(), "synthetic description")) {
		t.Fatalf("mismatched reconciliation response exposed invoice/evidence details: %s", response.Body.String())
	}
	searchCalls, readbackCalls := reconciler.ReconciliationCalls()
	if searchCalls != 1 || readbackCalls != 1 || fixture.CreateCalls != 1 {
		t.Fatalf("counts after reconciliation = create %d/search %d/readback %d; want 1/1/1", fixture.CreateCalls, searchCalls, readbackCalls)
	}

	activity, err := ledger.ListOperationActivity(ctx, execution.OperationActivityLimit)
	if err != nil {
		t.Fatalf("list operation activity after readback: %v", err)
	}
	operation := findSyntheticOperationActivity(t, activity, draft.OperationID)
	if mismatch {
		if operation.ExecutionStatus != "mismatch" || operation.AttemptStatus != "mismatch" || operation.ReceiptID == "" {
			t.Fatalf("mismatched readback activity = %+v; want review-required mismatch receipt", operation)
		}
		resultReview := apiJSON(t, handler, http.MethodPost,
			"/api/v1/execution/operations/"+draft.OperationID+"/result-review", `{"confirm_sensitive_review":true}`)
		if resultReview.Code != http.StatusConflict {
			t.Fatalf("result review after mismatched DRAFT = %d %s; want no verified result disclosure", resultReview.Code, resultReview.Body.String())
		}
		// A mismatch is terminal for automatic recovery; replay cannot reopen the
		// operation, read again, or create a replacement invoice.
		replay := apiJSON(t, handler, http.MethodPost, reconcilePath, `{"confirm":true}`)
		if replay.Code != http.StatusConflict {
			t.Fatalf("reconcile replay after field mismatch = %d %s; want 409 review hold", replay.Code, replay.Body.String())
		}
	} else if operation.ExecutionStatus != "verified" || operation.AttemptStatus != "verified" || operation.ReceiptID == "" {
		t.Fatalf("exact readback activity = %+v; want verified DRAFT receipt", operation)
	}
	if _, err := execution.CompleteApprovedSyntheticDraftForIntegrationTest(
		ctx, ledger, draft.OperationID, approval.ApprovalID, nonce, true); !errors.Is(err, execution.ErrDraftNotReady) {
		t.Fatalf("replay consumed approval after %s readback = %v; want refusal without another create",
			result.Status, err)
	}
	searchCallsAfterReplay, readbacksAfterReplay := reconciler.ReconciliationCalls()
	if searchCallsAfterReplay != 1 || readbacksAfterReplay != 1 || fixture.CreateCalls != 1 {
		t.Fatalf("counts after replay = create %d/search %d/readback %d; want 1/1/1", fixture.CreateCalls, searchCallsAfterReplay, readbacksAfterReplay)
	}
}

type syntheticReviewedInvoiceFields struct {
	Detail struct {
		InvoiceNumber string `json:"invoice_number"`
		InvoiceDate   string `json:"invoice_date"`
		CurrencyCode  string `json:"currency_code"`
		Memo          string `json:"memo"`
		PaymentTerm   struct {
			TermType string `json:"term_type"`
		} `json:"payment_term"`
	} `json:"detail"`
	Invoicer struct {
		EmailAddress string `json:"email_address"`
		BusinessName string `json:"business_name"`
		Name         struct {
			GivenName string `json:"given_name"`
			Surname   string `json:"surname"`
		} `json:"name"`
	} `json:"invoicer"`
	PrimaryRecipients []struct {
		BillingInfo struct {
			EmailAddress string `json:"email_address"`
			Name         struct {
				GivenName string `json:"given_name"`
				Surname   string `json:"surname"`
			} `json:"name"`
		} `json:"billing_info"`
	} `json:"primary_recipients"`
	Items []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Quantity    string `json:"quantity"`
		UnitAmount  struct {
			CurrencyCode string `json:"currency_code"`
			Value        string `json:"value"`
		} `json:"unit_amount"`
		UnitOfMeasure string `json:"unit_of_measure"`
	} `json:"items"`
}

func assertSyntheticReviewedFieldsMatchReturnedDraft(t *testing.T, reviewedPayload, returnedInvoice []byte, totalAmount, currencyCode string) {
	t.Helper()
	var expected, actual syntheticReviewedInvoiceFields
	if err := json.Unmarshal(reviewedPayload, &expected); err != nil {
		t.Fatalf("decode exact saved review payload: %v", err)
	}
	if err := json.Unmarshal(returnedInvoice, &actual); err != nil {
		t.Fatalf("decode synthetic returned DRAFT: %v", err)
	}
	if !reflect.DeepEqual(expected, actual) || len(expected.Items) == 0 || len(expected.PrimaryRecipients) != 1 {
		t.Fatalf("reviewed draft fields differ from returned DRAFT: reviewed=%+v returned=%+v", expected, actual)
	}
	var providerSummary struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Amount struct {
			CurrencyCode string `json:"currency_code"`
			Value        string `json:"value"`
		} `json:"amount"`
	}
	if err := json.Unmarshal(returnedInvoice, &providerSummary); err != nil || providerSummary.ID == "" || providerSummary.Status != "DRAFT" ||
		providerSummary.Amount.CurrencyCode != currencyCode || providerSummary.Amount.Value != totalAmount {
		t.Fatalf("returned invoice identity/status/total = %+v, %v; want DRAFT total %s %s", providerSummary, err, currencyCode, totalAmount)
	}
}

func mutateSyntheticReturnedDraftDescription(t *testing.T, returnedInvoice []byte) []byte {
	t.Helper()
	var invoice map[string]any
	if err := json.Unmarshal(returnedInvoice, &invoice); err != nil {
		t.Fatalf("decode synthetic invoice for one-field mismatch: %v", err)
	}
	items, ok := invoice["items"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("synthetic returned DRAFT has no item list: %s", returnedInvoice)
	}
	first, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("synthetic returned DRAFT item has unexpected type: %T", items[0])
	}
	first["description"] = "Synthetic changed description that was not reviewed"
	mutated, err := json.Marshal(invoice)
	if err != nil {
		t.Fatalf("encode field-mismatched synthetic DRAFT: %v", err)
	}
	return mutated
}
