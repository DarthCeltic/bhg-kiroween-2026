package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalMerchantIntegrationStatusRouteOwnerGatedRedactedRead(t *testing.T) {
	t.Run("unqualified owner boundary denies before synthetic read", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalMerchantIntegrationStatusReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalMerchantIntegrationStatusShowPath,
			`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unqualified response = %d %s, want owner-boundary conflict", response.Code, response.Body.String())
		}
	})

	t.Run("verified owner gets fixed redacted synthetic status", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalMerchantIntegrationStatusReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalMerchantIntegrationStatusShowPath,
			`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("owner-bound response = %d %s; authorizer calls=%d", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalMerchantIntegrationStatusHeaders(t, response)

		var result execution.PayPalMerchantIntegrationStatusReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.State != "synthetic_fixture" || !result.SyntheticOnly ||
			result.Permission.Operation != execution.PayPalMerchantIntegrationStatusReadOperation ||
			result.Permission.ProviderOperation != execution.PayPalMerchantIntegrationStatusReadEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalMerchantIntegrationStatusReadScope ||
			result.Permission.ScopeName != "Manage seller resources" ||
			result.Permission.OperationAccess != "read_only" ||
			result.Permission.ScopeCapability != "broad_seller_management" ||
			!result.Permission.ScopeWriteCapable ||
			result.Permission.APIVersionStatus != "deprecated_partner_only" ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Permission.OwnerConfirmed || !result.Permission.BroadScopeAcknowledged ||
			result.Seller.PartnerAlias != execution.PayPalMerchantIntegrationPartnerAlias ||
			result.Seller.SellerAlias != execution.PayPalMerchantIntegrationSellerAlias ||
			!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || !result.Receipt.ScopeWriteCapable ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("response violates operation/scope/provider boundary: %+v", result)
		}

		for _, forbidden := range []string{
			"Synthetic Seller LLC", "seller@example.invalid", "LOCAL-SYNTHETIC-TRACKING-001",
			"synthetic-api-user-must-not-escape", "synthetic-api-password-must-not-escape",
			"synthetic-signature-must-not-escape", "synthetic-cert-user-must-not-escape",
			"synthetic-cert-password-must-not-escape", "synthetic-fingerprint-must-not-escape",
			"synthetic-certificate-must-not-escape", "synthetic-partner-client-id-must-not-escape",
			"synthetic-merchant-client-id-must-not-escape", "synthetic-access-token-must-not-escape",
			"synthetic-refresh-token-must-not-escape", "payments/payment",
			"EXPRESS_CHECKOUT", "APPLE_PAY", "SYNTHETIC-LIMITATION", "SYNTHETIC-RESTRICTION",
		} {
			if strings.Contains(response.Body.String(), forbidden) {
				t.Errorf("response leaked %q", forbidden)
			}
		}
		if !strings.Contains(response.Body.String(), "not a live") &&
			!strings.Contains(response.Body.String(), "deprecated and partner-only") {
			t.Errorf("response lacks lifecycle/synthetic disclosure: %s", response.Body.String())
		}
	})
}

func TestPayPalMerchantIntegrationStatusRequiresBothConsentsAndRejectsRendererInputs(t *testing.T) {
	api := paypalMerchantIntegrationStatusReadAPI{service: execution.NewSyntheticPayPalMerchantIntegrationStatusReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing exact read confirmation", body: `{"acknowledge_manage_seller_scope":true}`},
		{name: "missing scope acknowledgement", body: `{"confirm_synthetic_read":true}`},
		{name: "operation cannot be renderer-selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"operation":"paypal.partner_referrals.create"}`},
		{name: "scope cannot be renderer-selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"scope":"other"}`},
		{name: "partner cannot be renderer-selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"partner_id":"REAL-PARTNER"}`},
		{name: "seller cannot be renderer-selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"merchant_id":"REAL-SELLER"}`},
		{name: "provider URL cannot be renderer-selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"url":"https://api-m.sandbox.paypal.com"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, paypalMerchantIntegrationStatusShowPath, testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("response = %d %s, want 400", response.Code, response.Body.String())
			}
			assertPayPalMerchantIntegrationStatusHeaders(t, response)
		})
	}
}

func TestPayPalMerchantIntegrationStatusUnknownMethodAndMissingServiceFailClosed(t *testing.T) {
	methodResponse := httptest.NewRecorder()
	api := paypalMerchantIntegrationStatusReadAPI{service: execution.NewSyntheticPayPalMerchantIntegrationStatusReadService()}
	api.show(methodResponse, localWriteRequest(http.MethodGet, paypalMerchantIntegrationStatusShowPath, `{}`))
	if methodResponse.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET response = %d %s, want 405", methodResponse.Code, methodResponse.Body.String())
	}

	missingResponse := httptest.NewRecorder()
	(paypalMerchantIntegrationStatusReadAPI{}).show(missingResponse, localWriteRequest(http.MethodPost,
		paypalMerchantIntegrationStatusShowPath, `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
	if missingResponse.Code != http.StatusServiceUnavailable || !strings.Contains(missingResponse.Body.String(), `"state":"UNKNOWN"`) {
		t.Fatalf("missing-service response = %d %s, want UNKNOWN", missingResponse.Code, missingResponse.Body.String())
	}
	assertPayPalMerchantIntegrationStatusHeaders(t, missingResponse)
}

func assertPayPalMerchantIntegrationStatusHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers = %v, want no-store and nosniff", response.Header())
	}
}
