package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalMerchantTrackingLookupRouteOwnerGatedAndRedacted(t *testing.T) {
	t.Run("unqualified owner boundary denies", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalMerchantTrackingLookupRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalMerchantTrackingLookupPath,
			`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unqualified response=%d %s", response.Code, response.Body.String())
		}
	})

	t.Run("verified owner receives only fixed redacted projection", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalMerchantTrackingLookupRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalMerchantTrackingLookupPath,
			`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("owner-bound response=%d %s authorizer calls=%d", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalMerchantTrackingLookupHeaders(t, response)
		var result execution.PayPalMerchantTrackingLookupResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.State != "synthetic_fixture" || !result.SyntheticOnly ||
			result.Permission.Operation != execution.PayPalMerchantTrackingLookupOperation ||
			result.Permission.ProviderOperation != execution.PayPalMerchantTrackingLookupEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalMerchantTrackingLookupScope ||
			result.Permission.ScopeName != "Manage seller resources" ||
			result.Permission.OperationAccess != "read_only" ||
			result.Permission.ScopeCapability != "broad_seller_management" ||
			!result.Permission.ScopeWriteCapable ||
			result.Permission.APIVersionStatus != "deprecated_partner_only" ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Permission.OwnerConfirmed || !result.Permission.BroadScopeAcknowledged ||
			result.Sellers.PartnerAlias != execution.PayPalMerchantTrackingPartnerAlias ||
			result.Sellers.TrackingAlias != execution.PayPalMerchantTrackingAlias ||
			result.Sellers.MatchCount != 1 || result.Sellers.MatchState != "matched" ||
			!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
			!result.Receipt.ScopeWriteCapable || result.Receipt.ExternalProviderContacted ||
			result.Receipt.ProviderWritesAttempted {
			t.Fatalf("response boundary invalid: %+v", result)
		}
		for _, forbidden := range []string{
			"SYNTHETIC-MERCHANT-ID-MUST-NOT-ESCAPE",
			"BHG-SELLER-TRACKING-SYNTHETIC-001",
			"api-m.sandbox.paypal.com",
			"seller-details-must-not-escape",
			"status-must-not-escape",
		} {
			if strings.Contains(response.Body.String(), forbidden) {
				t.Errorf("response leaked %q", forbidden)
			}
		}
		if !strings.Contains(response.Body.String(), "deprecated and partner-only") {
			t.Errorf("response missing lifecycle disclosure: %s", response.Body.String())
		}
	})
}

func TestPayPalMerchantTrackingLookupRequiresBothConfirmationsAndRejectsRendererAuthority(t *testing.T) {
	api := paypalMerchantTrackingLookupAPI{service: execution.NewSyntheticPayPalMerchantTrackingLookupService()}
	for _, body := range []string{
		`{"acknowledge_manage_seller_scope":true}`,
		`{"confirm_synthetic_read":true}`,
		`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"partner_id":"REAL-PARTNER"}`,
		`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"tracking_id":"REAL-SELLER"}`,
		`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"operation":"merchant-integration.credentials"}`,
		`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"scope":"unrelated"}`,
		`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true,"url":"https://api-m.sandbox.paypal.com"}`,
	} {
		response := httptest.NewRecorder()
		api.find(response, localWriteRequest(http.MethodPost, paypalMerchantTrackingLookupPath, body))
		if response.Code != http.StatusBadRequest {
			t.Errorf("body %s response=%d %s, want 400", body, response.Code, response.Body.String())
		}
		assertPayPalMerchantTrackingLookupHeaders(t, response)
	}
}

func TestPayPalMerchantTrackingLookupMethodAndMissingServiceFailClosed(t *testing.T) {
	api := paypalMerchantTrackingLookupAPI{service: execution.NewSyntheticPayPalMerchantTrackingLookupService()}
	methodResponse := httptest.NewRecorder()
	api.find(methodResponse, localWriteRequest(http.MethodGet, paypalMerchantTrackingLookupPath, `{}`))
	if methodResponse.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET response=%d %s, want 405", methodResponse.Code, methodResponse.Body.String())
	}

	missingResponse := httptest.NewRecorder()
	(paypalMerchantTrackingLookupAPI{}).find(missingResponse, localWriteRequest(http.MethodPost, paypalMerchantTrackingLookupPath,
		`{"confirm_synthetic_read":true,"acknowledge_manage_seller_scope":true}`))
	if missingResponse.Code != http.StatusServiceUnavailable || !strings.Contains(missingResponse.Body.String(), `"state":"UNKNOWN"`) {
		t.Fatalf("missing-service response=%d %s, want UNKNOWN", missingResponse.Code, missingResponse.Body.String())
	}
	assertPayPalMerchantTrackingLookupHeaders(t, missingResponse)
}

func assertPayPalMerchantTrackingLookupHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers=%v, want no-store/nosniff", response.Header())
	}
}
