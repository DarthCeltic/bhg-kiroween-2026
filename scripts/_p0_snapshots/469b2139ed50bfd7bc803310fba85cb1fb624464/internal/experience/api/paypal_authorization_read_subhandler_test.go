package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalAuthorizationReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime blocks authorization detail", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalCaptureReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost,
			strings.TrimPrefix(paypalAuthorizationShowRoute, "POST "),
			`{"authorization_id":"SYNTHETIC-AUTHORIZATION-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST %s = %d %s, want protected-route 409", paypalAuthorizationShowRoute, response.Code, response.Body.String())
		}
	})

	t.Run("authorized detail returns a redacted fixture and exact permission receipt", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalCaptureReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost,
			strings.TrimPrefix(paypalAuthorizationShowRoute, "POST "),
			`{"authorization_id":"SYNTHETIC-AUTHORIZATION-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST %s = %d %s; owner checks %d, want 200 and one owner verification", paypalAuthorizationShowRoute, response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("authorization-read headers = %v, want no-store and nosniff", response.Header())
		}
		var body execution.PayPalAuthorizationShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode authorization-read response: %v", err)
		}
		if !body.SyntheticOnly || body.Permission.Operation != execution.PayPalAuthorizationShowOperation ||
			body.Permission.ProviderOperation != execution.PayPalAuthorizationShowEndpoint ||
			body.Permission.ExactOAuthScope != execution.PayPalPaymentAuthCaptureScope || body.Permission.Access != "read_only" ||
			body.Permission.ScopeDescription != execution.PayPalPaymentAuthCaptureScopeDescription ||
			!body.Permission.OwnerConfirmed || body.Permission.ProviderPermissionState != "not_qualified" ||
			body.Authorization.AuthorizationID != execution.PayPalAuthorizationSyntheticID || body.Authorization.Status != "CREATED" ||
			body.Authorization.Amount.CurrencyCode != "USD" || body.Authorization.Amount.Value != "82.50" ||
			!body.Receipt.SyntheticOnly || !body.Receipt.ReadOnly || body.Receipt.ExternalProviderContacted || body.Receipt.ProviderWritesAttempted {
			t.Fatalf("authorized-payment response = %+v, want exact synthetic read shape with provider permission still unqualified", body)
		}
		for _, forbidden := range []string{"merchant@example.test", "SYNTHETIC-MERCHANT-001", "SYNTHETIC-INVOICE-001", "SYNTHETIC-ORDER-001", "/capture", "/void", "links", "payee_email", "merchant_id"} {
			if strings.Contains(strings.ToLower(response.Body.String()), strings.ToLower(forbidden)) {
				t.Errorf("authorization-read API exposed forbidden field or value %q", forbidden)
			}
		}
	})
}

func TestPayPalAuthorizationReadSubhandlerRequiresExactConsentAndFixtureID(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerPayPalCaptureReadRoutes(mux)
	for _, testCase := range []struct {
		name string
		body string
		want int
	}{
		{name: "missing consent", body: `{"authorization_id":"SYNTHETIC-AUTHORIZATION-001"}`, want: http.StatusBadRequest},
		{name: "arbitrary authorization ID", body: `{"authorization_id":"REAL-AUTH-123","confirm_read_only_show":true}`, want: http.StatusBadRequest},
		{name: "caller cannot replace scope", body: `{"authorization_id":"SYNTHETIC-AUTHORIZATION-001","confirm_read_only_show":true,"scope":"https://uri.paypal.com/services/payments/payment"}`, want: http.StatusBadRequest},
		{name: "caller cannot select void", body: `{"authorization_id":"SYNTHETIC-AUTHORIZATION-001","confirm_read_only_show":true,"operation":"paypal.payments.authorizations.void"}`, want: http.StatusBadRequest},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost,
				strings.TrimPrefix(paypalAuthorizationShowRoute, "POST "), testCase.body))
			if response.Code != testCase.want {
				t.Errorf("POST %s body %s = %d %s, want %d", paypalAuthorizationShowRoute, testCase.body, response.Code, response.Body.String(), testCase.want)
			}
		})
	}
}
