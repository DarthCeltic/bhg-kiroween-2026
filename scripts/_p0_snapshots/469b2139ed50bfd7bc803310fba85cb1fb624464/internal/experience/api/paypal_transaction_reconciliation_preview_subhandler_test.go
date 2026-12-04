package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalTransactionReconciliationPreviewSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime rejects the route", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalTransactionReconciliationPreviewRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalTransactionReconciliationPreviewRoute, "POST "),
			`{"confirm_read_only_reconciliation":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST preview in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})
	t.Run("owner-bound route returns advisory synthetic evidence", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalTransactionReconciliationPreviewRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalTransactionReconciliationPreviewRoute, "POST "),
			`{"confirm_read_only_reconciliation":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST preview with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("preview response headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalTransactionReconciliationPreviewResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode preview: %v", err)
		}
		if !result.SyntheticOnly || result.State != execution.PayPalTransactionReconciliationMatched ||
			result.Permission.Operation != execution.PayPalTransactionReconciliationOperation ||
			result.Permission.ProviderOperation != execution.PayPalTransactionSearchEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalTransactionSearchScope ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Expected.TransactionID != execution.PayPalTransactionSearchSyntheticID || result.Observed == nil ||
			result.Receipt.ProviderWritesAttempted || result.Receipt.ExternalProviderContacted ||
			result.Receipt.Persisted || result.Receipt.AutomaticAction != "none" {
			t.Fatalf("preview API response = %+v, want synthetic exact-reference advisory only", result)
		}
		for _, private := range []string{
			"SYNTHETIC-ACCOUNT-001", "synthetic-payer-one@example.test", "Synthetic transaction search sample",
			"Fixture only; not a payment record.", "bearer", "access_token",
		} {
			if strings.Contains(strings.ToLower(response.Body.String()), strings.ToLower(private)) {
				t.Errorf("preview API exposed %q", private)
			}
		}
	})
}

func TestPayPalTransactionReconciliationPreviewRejectsCallerChosenInputs(t *testing.T) {
	api := paypalTransactionReconciliationPreviewAPI{service: execution.NewSyntheticPayPalTransactionReconciliationPreviewService()}
	cases := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{}`},
		{name: "caller cannot choose reference", body: `{"confirm_read_only_reconciliation":true,"transaction_id":"REAL-TRANSACTION-001"}`},
		{name: "caller cannot choose operation or scope", body: `{"confirm_read_only_reconciliation":true,"operation":"paypal.transaction.search.read","scope":"https://uri.paypal.com/services/reporting/search/read"}`},
		{name: "caller cannot add write intent", body: `{"confirm_read_only_reconciliation":true,"action":"refund"}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.preview(response, localWriteRequest(http.MethodPost,
				strings.TrimPrefix(paypalTransactionReconciliationPreviewRoute, "POST "), testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("preview request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
