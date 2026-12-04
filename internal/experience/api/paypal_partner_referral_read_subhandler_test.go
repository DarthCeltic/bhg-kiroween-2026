package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalPartnerReferralReadRouteRequiresOwnerBoundaryAndReturnsRedactedSyntheticSummary(t *testing.T) {
	t.Run("unqualified runtime denies before read", func(t *testing.T) {
		authorizer := NewUnqualifiedWindowsServiceOwnerActionAuthorizer()
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalPartnerReferralReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalPartnerReferralShowPath,
			`{"confirm_read_only_show":true,"acknowledge_readwrite_scope":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unqualified response = %d %s, want owner-boundary conflict", response.Code, response.Body.String())
		}
	})

	t.Run("owner-bound route returns only the fixed redacted shape", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalPartnerReferralReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalPartnerReferralShowPath,
			`{"confirm_read_only_show":true,"acknowledge_readwrite_scope":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("owner-bound response = %d %s; authorizer calls=%d", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalPartnerReferralSecurityHeaders(t, response)
		var result execution.PayPalPartnerReferralShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.State != "synthetic_fixture" || !result.SyntheticOnly || !strings.Contains(result.Disclosure, "not a live referral") ||
			result.Referral.ReferenceAlias != execution.PayPalPartnerReferralSyntheticID ||
			!result.Referral.BusinessEntityPresent || result.Referral.DocumentRecordCount != 1 || result.Referral.FinancialInstrumentCount != 1 ||
			result.Permission.Operation != execution.PayPalPartnerReferralShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalPartnerReferralShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalPartnerReferralReadScope ||
			result.Permission.OperationAccess != "read_only" || result.Permission.ScopeAccess != "readwrite" ||
			!result.Permission.ScopeWriteCapable || !result.Permission.ScopeAcknowledged ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Receipt.ReadOnly || !result.Receipt.ScopeWriteCapable || !result.Receipt.SyntheticOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("response does not preserve separate operation/scope boundaries: %+v", result)
		}
		for _, forbidden := range []string{
			"SYNTHETIC-PAYER-PRIVATE", "SYNTHETIC-CLIENT-PRIVATE", "OWNER-NAME-PRIVATE", "BUSINESS-NAME-PRIVATE",
			"owner@example.test", "BUSINESS-PRIVATE", "ADDRESS-PRIVATE", "PHONE-PRIVATE", "DOCUMENT-PRIVATE",
			"BANK-INSTRUMENT-PRIVATE", "PAYOUTS-OPERATION", "VAULTING-CAPABILITY", "SHARE-CONSENT",
			"api-m.sandbox.paypal.com", "www.sandbox.paypal.com", "action_url", "replace",
		} {
			if strings.Contains(response.Body.String(), forbidden) {
				t.Errorf("response leaked %q", forbidden)
			}
		}
	})
}

func TestPayPalPartnerReferralReadRequiresBothConfirmationsAndRejectsRendererAuthority(t *testing.T) {
	api := paypalPartnerReferralReadAPI{service: execution.NewSyntheticPayPalPartnerReferralReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing exact read confirmation", body: `{"acknowledge_readwrite_scope":true}`},
		{name: "missing broad scope acknowledgement", body: `{"confirm_read_only_show":true}`},
		{name: "renderer cannot choose operation", body: `{"confirm_read_only_show":true,"acknowledge_readwrite_scope":true,"operation":"paypal.partner_referrals.create"}`},
		{name: "renderer cannot choose OAuth scope", body: `{"confirm_read_only_show":true,"acknowledge_readwrite_scope":true,"scope":"some-other-scope"}`},
		{name: "renderer cannot choose a referral ID", body: `{"confirm_read_only_show":true,"acknowledge_readwrite_scope":true,"partner_referral_id":"REAL-PARTNER-REFERRAL"}`},
		{name: "renderer cannot supply a provider URL", body: `{"confirm_read_only_show":true,"acknowledge_readwrite_scope":true,"url":"https://api-m.sandbox.paypal.com"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, paypalPartnerReferralShowPath, testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("request response = %d %s, want 400", response.Code, response.Body.String())
			}
			assertPayPalPartnerReferralSecurityHeaders(t, response)
		})
	}
}

func TestPayPalPartnerReferralReadMethodAndMissingServiceFailClosed(t *testing.T) {
	api := paypalPartnerReferralReadAPI{service: execution.NewSyntheticPayPalPartnerReferralReadService()}
	methodResponse := httptest.NewRecorder()
	api.show(methodResponse, localWriteRequest(http.MethodGet, paypalPartnerReferralShowPath, `{}`))
	if methodResponse.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET response = %d %s, want 405", methodResponse.Code, methodResponse.Body.String())
	}

	missingResponse := httptest.NewRecorder()
	(paypalPartnerReferralReadAPI{}).show(missingResponse, localWriteRequest(http.MethodPost, paypalPartnerReferralShowPath,
		`{"confirm_read_only_show":true,"acknowledge_readwrite_scope":true}`))
	if missingResponse.Code != http.StatusServiceUnavailable || !strings.Contains(missingResponse.Body.String(), `"state":"UNKNOWN"`) {
		t.Fatalf("nil service response = %d %s, want UNKNOWN", missingResponse.Code, missingResponse.Body.String())
	}
	assertPayPalPartnerReferralSecurityHeaders(t, missingResponse)
}

func assertPayPalPartnerReferralSecurityHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers = %v, want no-store and nosniff", response.Header())
	}
}
