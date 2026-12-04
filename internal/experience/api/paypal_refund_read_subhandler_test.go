package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalRefundReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime rejects the route", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalRefundReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalRefundShowRoute, "POST "),
			`{"refund_id":"SYNTHETIC-REFUND-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST synthetic refund in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})
	t.Run("owner-bound route returns summary only", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalRefundReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalRefundShowRoute, "POST "),
			`{"refund_id":"SYNTHETIC-REFUND-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic refund with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("refund response headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalRefundShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode refund detail: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalRefundShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalRefundShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalRefundScope ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Refund.RefundID != execution.PayPalRefundSyntheticID ||
			result.Receipt.Provider != "deterministic_synthetic_fake" ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("refund API response = %+v, want synthetic-only read and unqualified write-capable scope", result)
		}
		for _, private := range []string{
			"synthetic private refund reason", "SYNTHETIC-INVOICE", "SYNTHETIC-CUSTOM-REFUND",
			"SYNTHETIC-CAPTURE", "merchant@example.test", "example.test", "invoice_id", "links",
		} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("refund API exposed %q, want note, identifiers, payee, and links omitted", private)
			}
		}
	})
}

func TestPayPalRefundReadSubhandlerRequiresExactSyntheticInput(t *testing.T) {
	api := paypalRefundReadAPI{service: execution.NewSyntheticPayPalRefundReadService()}
	cases := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"refund_id":"SYNTHETIC-REFUND-001"}`},
		{name: "caller cannot choose operation", body: `{"refund_id":"SYNTHETIC-REFUND-001","confirm_read_only_show":true,"operation":"paypal.payments.refunds.create"}`},
		{name: "caller cannot select scope", body: `{"refund_id":"SYNTHETIC-REFUND-001","confirm_read_only_show":true,"scope":"https://uri.paypal.com/services/payments/refund"}`},
		{name: "real refund ID", body: `{"refund_id":"REAL-REFUND-001","confirm_read_only_show":true}`},
		{name: "path-like refund ID", body: `{"refund_id":"SYNTHETIC-REFUND-001/refund","confirm_read_only_show":true}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalRefundShowRoute, "POST "), testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("refund subhandler request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
