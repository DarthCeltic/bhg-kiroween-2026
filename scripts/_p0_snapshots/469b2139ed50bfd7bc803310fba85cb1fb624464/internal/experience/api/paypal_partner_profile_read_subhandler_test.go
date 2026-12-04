package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalPartnerProfileRouteOwnerGatesAndRedactsSyntheticRead(t *testing.T) {
	t.Run("unqualified owner boundary denies before read", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.RegisterPayPalPartnerProfileReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalPartnerProfileShowPath,
			`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unqualified response = %d %s, want owner-boundary conflict", response.Code, response.Body.String())
		}
	})

	t.Run("verified owner receives fixed redacted synthetic preview", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.RegisterPayPalPartnerProfileReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalPartnerProfileShowPath,
			`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("owner-bound response = %d %s; authorizer calls=%d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalPartnerProfileHeaders(t, response)
		var result execution.PayPalPartnerProfileReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.State != "synthetic_fixture" || !result.SyntheticOnly ||
			result.Permission.Operation != execution.PayPalPartnerProfileReadOperation ||
			result.Permission.ProviderOperation != execution.PayPalPartnerProfileReadEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalPartnerProfileReadScope ||
			result.Permission.ScopeName != "Manage seller resources" ||
			result.Permission.ScopeCapability != "broad_seller_management" || !result.Permission.ScopeWriteCapable ||
			result.Permission.APIVersionStatus != "deprecated_partner_only" ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Permission.OwnerConfirmed || !result.Permission.BroadScopeAcknowledged ||
			result.Profile.ReferenceAlias != execution.PayPalPartnerProfileReferenceAlias ||
			result.Profile.IntegrationPreferenceCount != 1 || result.Profile.AgreementTypeCount != 1 ||
			!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || !result.Receipt.ScopeWriteCapable ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("response violates read/scope/provider boundary: %+v", result)
		}
		for _, forbidden := range []string{
			execution.PayPalPartnerProfileSyntheticID, "SYNTHETIC-LAUNCH-PRIVATE", "SYNTHETIC-PRODUCT-SELECTION-PRIVATE",
			"https://example.invalid/private/logo", "https://example.invalid/private/notification",
			"Synthetic Partner Private Display Name", "SYNTHETIC-PRODUCT-PRIVATE", "SYNTHETIC-INTEGRATION-PRIVATE",
			"SYNTHETIC-CREDENTIAL-PRIVATE", "SYNTHETIC-PERMISSION-PRIVATE", "SYNTHETIC-REGION-PRODUCT-PRIVATE",
			"https://example.invalid/private/return", "Synthetic private seller-facing text", "SYNTHETIC-AGREEMENT-PRIVATE",
		} {
			if strings.Contains(response.Body.String(), forbidden) {
				t.Errorf("response leaked %q", forbidden)
			}
		}
		if !strings.Contains(response.Body.String(), "deprecated and partner-only") &&
			!strings.Contains(response.Body.String(), "deprecated_partner_only") {
			t.Errorf("response lacks deprecated synthetic disclosure: %s", response.Body.String())
		}
	})
}

func TestPayPalPartnerProfileRequiresExactConsentsAndRejectsRendererInputs(t *testing.T) {
	api := paypalPartnerProfileReadAPI{service: execution.NewSyntheticPayPalPartnerProfileReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing read confirmation", body: `{"acknowledge_manage_seller_scope":true}`},
		{name: "missing scope acknowledgement", body: `{"confirm_synthetic_read":true}`},
		{name: "operation cannot be renderer selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"operation":"paypal.partner_referrals.partner_profile.update"}`},
		{name: "scope cannot be renderer selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"scope":"other"}`},
		{name: "partner ID cannot be renderer selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"partner_id":"REAL-PARTNER-ID"}`},
		{name: "provider URL cannot be renderer selected", body: `{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"url":"https://api-m.sandbox.paypal.com"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, paypalPartnerProfileShowPath, testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("response = %d %s, want 400", response.Code, response.Body.String())
			}
			assertPayPalPartnerProfileHeaders(t, response)
		})
	}
}

func TestPayPalPartnerProfileUnknownMethodAndMissingServiceFailClosed(t *testing.T) {
	api := paypalPartnerProfileReadAPI{service: execution.NewSyntheticPayPalPartnerProfileReadService()}
	methodResponse := httptest.NewRecorder()
	api.show(methodResponse, localWriteRequest(http.MethodGet, paypalPartnerProfileShowPath, `{}`))
	if methodResponse.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET response = %d %s, want 405", methodResponse.Code, methodResponse.Body.String())
	}
	assertPayPalPartnerProfileHeaders(t, methodResponse)

	missingResponse := httptest.NewRecorder()
	(paypalPartnerProfileReadAPI{}).show(missingResponse, localWriteRequest(http.MethodPost, paypalPartnerProfileShowPath,
		`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
	if missingResponse.Code != http.StatusServiceUnavailable || !strings.Contains(missingResponse.Body.String(), `"state":"UNKNOWN"`) {
		t.Fatalf("missing service response = %d %s, want UNKNOWN", missingResponse.Code, missingResponse.Body.String())
	}
	assertPayPalPartnerProfileHeaders(t, missingResponse)
}

func assertPayPalPartnerProfileHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers = %v, want no-store and nosniff", response.Header())
	}
}
