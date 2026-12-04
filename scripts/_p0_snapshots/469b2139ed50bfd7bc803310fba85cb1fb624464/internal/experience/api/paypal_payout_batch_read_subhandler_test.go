package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalPayoutBatchReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime rejects the route", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalPayoutBatchReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalPayoutBatchShowRoute, "POST "),
			`{"batch_id":"SYNTHETIC-PAYOUT-BATCH-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST synthetic payout batch in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})

	t.Run("owner-bound route returns only aggregate fixture state", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalPayoutBatchReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalPayoutBatchShowRoute, "POST "),
			`{"batch_id":"SYNTHETIC-PAYOUT-BATCH-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic payout batch with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("payout batch response headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalPayoutBatchShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode payout batch read response: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalPayoutBatchShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalPayoutBatchShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalPayoutsReadScope ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Batch.ItemCount != 3 || result.Receipt.Provider != "deterministic_synthetic_fake" ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("payout batch API response = %+v, want synthetic aggregate-only detail and unqualified broad scope", result)
		}
		for _, private := range []string{
			"recipient-one@example.test", "Synthetic Recipient", "private note", "SYNTHETIC-TXN-",
			"synthetic internal error", "synthetic private payout message", "example.test", "links",
		} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("payout batch API exposed %q, want recipient details, free text, errors, and links omitted", private)
			}
		}
	})
}

func TestPayPalPayoutBatchReadSubhandlerRequiresExactSyntheticInput(t *testing.T) {
	api := paypalPayoutBatchReadAPI{service: execution.NewSyntheticPayPalPayoutBatchReadService()}
	cases := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"batch_id":"SYNTHETIC-PAYOUT-BATCH-001"}`},
		{name: "caller cannot select operation", body: `{"batch_id":"SYNTHETIC-PAYOUT-BATCH-001","confirm_read_only_show":true,"operation":"paypal.payouts.create"}`},
		{name: "caller cannot choose scope", body: `{"batch_id":"SYNTHETIC-PAYOUT-BATCH-001","confirm_read_only_show":true,"scope":"https://uri.paypal.com/payments/payouts"}`},
		{name: "real batch ID", body: `{"batch_id":"REAL-PAYOUT-BATCH-001","confirm_read_only_show":true}`},
		{name: "path-like batch ID", body: `{"batch_id":"SYNTHETIC-PAYOUT-BATCH-001/cancel","confirm_read_only_show":true}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalPayoutBatchShowRoute, "POST "), testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("payout batch subhandler request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
