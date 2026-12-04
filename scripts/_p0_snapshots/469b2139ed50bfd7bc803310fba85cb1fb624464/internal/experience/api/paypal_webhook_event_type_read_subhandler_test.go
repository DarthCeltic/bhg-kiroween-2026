package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookEventTypeReadBody = `{"confirm_synthetic_read":true,"acknowledge_unspecified_oauth_scope":true}`

func TestPayPalWebhookEventTypeReadSubhandlerEnforcesOwnerBoundaryAndReturnsSyntheticCatalog(t *testing.T) {
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookEventTypeReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/event-types/read", paypalWebhookEventTypeReadBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") || strings.Contains(response.Body.String(), `"event_types"`) {
			t.Fatalf("POST event type read in unqualified runtime = %d %s, want protected-route 409 without catalog", response.Code, response.Body.String())
		}
	})

	t.Run("qualified test boundary returns safe synthetic projection", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookEventTypeReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/event-types/read", paypalWebhookEventTypeReadBody))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST event type read = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("event type response headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalWebhookEventTypeReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic event catalog: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalWebhookEventTypeReadOperation ||
			result.Permission.Endpoint != execution.PayPalWebhookEventTypeReadEndpoint ||
			result.Permission.OAuthScopeDisclosure != execution.PayPalWebhookEventTypeReadScopeStatus ||
			result.Permission.ProviderPermissionState != "not_qualified" || !result.Permission.ScopeGapAcknowledged ||
			len(result.EventTypes) != 5 || !result.Receipt.DescriptionsRedacted || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("event type response = %+v, want bounded synthetic catalog and explicit scope gap", result)
		}
		for _, forbidden := range []string{"synthetic internal fixture text", "synthetic billing fixture text", "access_token", "debug_id"} {
			if strings.Contains(response.Body.String(), forbidden) {
				t.Errorf("event catalog disclosed %q", forbidden)
			}
		}
	})
}

func TestPayPalWebhookEventTypeReadSubhandlerRequiresBothAcknowledgementsAndStrictJSON(t *testing.T) {
	api := paypalWebhookEventTypeReadAPI{service: execution.NewSyntheticPayPalWebhookEventTypeReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing synthetic confirmation", body: `{"acknowledge_unspecified_oauth_scope":true}`},
		{name: "missing scope gap acknowledgement", body: `{"confirm_synthetic_read":true}`},
		{name: "caller cannot inject a scope", body: `{"confirm_synthetic_read":true,"acknowledge_unspecified_oauth_scope":true,"scope":"https://uri.paypal.com/services/applications/webhooks"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/event-types/read", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalWebhookEventTypeReadAPI.read(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
