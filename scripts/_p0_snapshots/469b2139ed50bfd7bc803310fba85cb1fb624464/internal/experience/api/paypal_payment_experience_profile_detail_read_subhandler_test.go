package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalPaymentExperienceProfileDetailShowBody = "{\"profile_id\":\"BHG-SYNTH-PROFILE-0001\",\"confirm_read_only_show\":true,\"acknowledge_payment_scope\":true}"

func TestPayPalPaymentExperienceProfileDetailRouteRequiresOwnerBoundary(t *testing.T) {
	t.Run("unqualified runtime denies before reading", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalPaymentExperienceProfileDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/show", paypalPaymentExperienceProfileDetailShowBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unqualified response = %d %s, want owner-boundary 409", response.Code, response.Body.String())
		}
		assertPayPalPaymentExperienceProfileDetailReadHeaders(t, response)
	})

	t.Run("owner-bound route returns fixed safe detail", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalPaymentExperienceProfileDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/show", paypalPaymentExperienceProfileDetailShowBody))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("owner-bound response = %d %s; authorizer calls=%d", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalPaymentExperienceProfileDetailReadHeaders(t, response)
		var result execution.PayPalPaymentExperienceProfileDetailReadResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.State != "synthetic_fixture" || !result.SyntheticOnly ||
			result.Profile.ProfileID != execution.PayPalPaymentExperienceProfileDetailID ||
			result.Permission.Operation != execution.PayPalPaymentExperienceProfileDetailOperation ||
			result.Permission.ExactOAuthScope != execution.PayPalPaymentExperienceProfileDetailScope ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Permission.ScopeWriteCapable || !result.Permission.ScopeAcknowledged ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly ||
			!result.Receipt.ScopeWriteCapable || result.Receipt.ExternalProviderContacted ||
			result.Receipt.ProviderWritesAttempted {
			t.Fatalf("detail response = %+v", result)
		}
		for _, forbidden := range []string{"Private synthetic profile name", "Private synthetic brand", "private-logo", "private-return", "mutation_links", "https://example.test"} {
			if strings.Contains(response.Body.String(), forbidden) {
				t.Errorf("profile detail response leaked %q", forbidden)
			}
		}
	})
}

func TestPayPalPaymentExperienceProfileDetailRequiresExactIDAndBothConfirmations(t *testing.T) {
	api := paypalPaymentExperienceProfileDetailReadAPI{service: execution.NewSyntheticPayPalPaymentExperienceProfileDetailReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing ID", body: "{\"confirm_read_only_show\":true,\"acknowledge_payment_scope\":true}"},
		{name: "wrong ID", body: "{\"profile_id\":\"REAL-PROFILE-ID\",\"confirm_read_only_show\":true,\"acknowledge_payment_scope\":true}"},
		{name: "missing exact read confirmation", body: "{\"profile_id\":\"BHG-SYNTH-PROFILE-0001\",\"acknowledge_payment_scope\":true}"},
		{name: "missing scope acknowledgement", body: "{\"profile_id\":\"BHG-SYNTH-PROFILE-0001\",\"confirm_read_only_show\":true}"},
		{name: "caller cannot choose another scope", body: "{\"profile_id\":\"BHG-SYNTH-PROFILE-0001\",\"confirm_read_only_show\":true,\"acknowledge_payment_scope\":true,\"scope\":\"https://uri.paypal.com/services/payments/realtimepayment\"}"},
		{name: "caller cannot choose mutation operation", body: "{\"profile_id\":\"BHG-SYNTH-PROFILE-0001\",\"confirm_read_only_show\":true,\"acknowledge_payment_scope\":true,\"operation\":\"paypal.payment_experience.web_profiles.delete\"}"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/show", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("response = %d %s, want strict 400", response.Code, response.Body.String())
			}
			assertPayPalPaymentExperienceProfileDetailReadHeaders(t, response)
		})
	}
}

func TestPayPalPaymentExperienceProfileDetailMethodAndMissingServiceFailClosed(t *testing.T) {
	methodResponse := httptest.NewRecorder()
	api := paypalPaymentExperienceProfileDetailReadAPI{service: execution.NewSyntheticPayPalPaymentExperienceProfileDetailReadService()}
	api.show(methodResponse, localWriteRequest(http.MethodGet, "/api/v1/execution/paypal/payment-experience/profiles/show", "{}"))
	if methodResponse.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET response = %d %s, want 405", methodResponse.Code, methodResponse.Body.String())
	}

	missingServiceResponse := httptest.NewRecorder()
	(paypalPaymentExperienceProfileDetailReadAPI{}).show(missingServiceResponse,
		localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/show", paypalPaymentExperienceProfileDetailShowBody))
	if missingServiceResponse.Code != http.StatusServiceUnavailable || !strings.Contains(missingServiceResponse.Body.String(), "\"state\":\"UNKNOWN\"") {
		t.Fatalf("missing service response = %d %s, want safe UNKNOWN", missingServiceResponse.Code, missingServiceResponse.Body.String())
	}
}

func assertPayPalPaymentExperienceProfileDetailReadHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers = %v, want no-store and nosniff", response.Header())
	}
}
