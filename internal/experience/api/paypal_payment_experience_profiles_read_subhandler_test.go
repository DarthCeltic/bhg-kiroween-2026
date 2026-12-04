package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalPaymentExperienceProfilesReadRouteRequiresOwnerBoundary(t *testing.T) {
	t.Run("unqualified runtime denies before read", func(t *testing.T) {
		authorizer := NewUnqualifiedWindowsServiceOwnerActionAuthorizer()
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalPaymentExperienceProfilesReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/list", `{"confirm_read_only_list":true,"acknowledge_scope_alternatives":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unqualified runtime response = %d %s, want owner-boundary 409", response.Code, response.Body.String())
		}
	})

	t.Run("owner-bound route returns redacted latest-20 fake only", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalPaymentExperienceProfilesReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/list", `{"confirm_read_only_list":true,"acknowledge_scope_alternatives":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("owner-bound route response = %d %s; authorizer calls=%d", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalPaymentExperienceProfileReadSecurityHeaders(t, response)
		var result execution.PayPalPaymentExperienceProfilesListResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.State != "known" || !result.SyntheticOnly || len(result.Profiles) != 2 ||
			result.Permission.Operation != execution.PayPalPaymentExperienceProfileListOperation ||
			result.Permission.ProviderOperation != execution.PayPalPaymentExperienceProfileListEndpoint ||
			len(result.Permission.OAuthScopeAlternatives) != 2 || !result.Permission.ScopeAcknowledged ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Receipt.ProviderAttempts != 1 || result.Receipt.MaximumResults != execution.PayPalPaymentExperienceProfileMaxResults ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("safe profile list response = %+v", result)
		}
		for _, forbidden := range []string{
			"Private synthetic profile name", "Private second synthetic profile", "Private synthetic brand", "private-logo",
			"private-return", "mutation_links", "https://api-m.sandbox.paypal.com",
		} {
			if strings.Contains(response.Body.String(), forbidden) {
				t.Errorf("API response leaked %q", forbidden)
			}
		}
	})
}

func TestPayPalPaymentExperienceProfilesReadRequiresConfirmationAndRejectsRendererAuthority(t *testing.T) {
	api := paypalPaymentExperienceProfilesReadAPI{service: execution.NewSyntheticPayPalPaymentExperienceProfilesReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing exact read confirmation", body: `{"acknowledge_scope_alternatives":true}`},
		{name: "missing broad scope acknowledgement", body: `{"confirm_read_only_list":true}`},
		{name: "renderer cannot choose operation", body: `{"confirm_read_only_list":true,"acknowledge_scope_alternatives":true,"operation":"paypal.payment_experience.web_profiles.update"}`},
		{name: "renderer cannot choose scope", body: `{"confirm_read_only_list":true,"acknowledge_scope_alternatives":true,"scope":"https://uri.paypal.com/services/payments/payment"}`},
		{name: "renderer cannot request detail ID", body: `{"confirm_read_only_list":true,"acknowledge_scope_alternatives":true,"profile_id":"REAL-PROFILE-ID"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.list(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/list", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("request response = %d %s, want 400", response.Code, response.Body.String())
			}
			assertPayPalPaymentExperienceProfileReadSecurityHeaders(t, response)
		})
	}
}

func TestPayPalPaymentExperienceProfilesReadMethodAndMissingServiceFailClosed(t *testing.T) {
	api := paypalPaymentExperienceProfilesReadAPI{service: execution.NewSyntheticPayPalPaymentExperienceProfilesReadService()}
	methodResponse := httptest.NewRecorder()
	api.list(methodResponse, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/payment-experience/profiles/list", "{}"))
	if methodResponse.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET method response = %d %s, want 405", methodResponse.Code, methodResponse.Body.String())
	}

	missingServiceResponse := httptest.NewRecorder()
	(paypalPaymentExperienceProfilesReadAPI{}).list(missingServiceResponse, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/list", `{"confirm_read_only_list":true,"acknowledge_scope_alternatives":true}`))
	if missingServiceResponse.Code != http.StatusServiceUnavailable || !strings.Contains(missingServiceResponse.Body.String(), `"state":"UNKNOWN"`) {
		t.Fatalf("nil service response = %d %s, want safe UNKNOWN", missingServiceResponse.Code, missingServiceResponse.Body.String())
	}
}

func assertPayPalPaymentExperienceProfileReadSecurityHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers = %v, want no-store and nosniff", response.Header())
	}
}
