package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalCaptureReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime rejects the route", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalCaptureReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalCaptureShowRoute, "POST "),
			`{"capture_id":"SYNTHETIC-CAPTURE-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST synthetic capture in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})
	t.Run("owner-bound route returns redacted fixture detail", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalCaptureReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalCaptureShowRoute, "POST "),
			`{"capture_id":"SYNTHETIC-CAPTURE-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic capture with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("captured-payment response headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalCaptureShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode capture detail: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalCaptureShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalCaptureShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalPaymentAuthCaptureScope ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Capture.CaptureID != execution.PayPalCaptureSyntheticID ||
			result.Receipt.Provider != "deterministic_synthetic_fake" ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("captured-payment API result = %+v, want synthetic-only read and broad unqualified scope", result)
		}
		for _, private := range []string{
			"merchant@example.test", "SYNTHETIC-MERCHANT", "SYNTHETIC-INVOICE", "SYNTHETIC-ORDER",
			"SYNTHETIC-AUTHORIZATION", "ITEM_NOT_RECEIVED", "example.test", "links",
		} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("captured-payment API exposed %q, want identifiers, categories, and provider links omitted", private)
			}
		}
	})
}

func TestPayPalCaptureReadSubhandlerRequiresExactSyntheticInput(t *testing.T) {
	api := paypalCaptureReadAPI{service: execution.NewSyntheticPayPalCaptureReadService()}
	cases := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"capture_id":"SYNTHETIC-CAPTURE-001"}`},
		{name: "caller cannot choose operation", body: `{"capture_id":"SYNTHETIC-CAPTURE-001","confirm_read_only_show":true,"operation":"paypal.payments.captures.refund"}`},
		{name: "caller cannot select scope", body: `{"capture_id":"SYNTHETIC-CAPTURE-001","confirm_read_only_show":true,"scope":"https://uri.paypal.com/services/payments/payment/authcapture"}`},
		{name: "real capture ID", body: `{"capture_id":"REAL-CAPTURE-001","confirm_read_only_show":true}`},
		{name: "path-like capture ID", body: `{"capture_id":"SYNTHETIC-CAPTURE-001/refund","confirm_read_only_show":true}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalCaptureShowRoute, "POST "), testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("captured-payment subhandler request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
