package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookEventDetailReadBody = `{"synthetic_alias":"SYNTHETIC-EVENT-001","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`

func TestPayPalWebhookEventDetailReadSubhandlerUsesOwnerBoundaryAndSyntheticProvider(t *testing.T) {
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookEventDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/events/detail/read", paypalWebhookEventDetailReadBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") || strings.Contains(response.Body.String(), `"event"`) {
			t.Fatalf("POST webhook event detail in unqualified runtime = %d %s, want protected-route 409 without data", response.Code, response.Body.String())
		}
	})

	t.Run("owner authorization failure blocks", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: errors.New("synthetic owner verification failure")}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookEventDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/events/detail/read", paypalWebhookEventDetailReadBody))
		if response.Code != http.StatusConflict || authorizer.calls != 1 || strings.Contains(response.Body.String(), `"event"`) {
			t.Fatalf("POST without owner authorization = %d %s after %d checks, want 409 with no event data", response.Code, response.Body.String(), authorizer.calls)
		}
	})

	t.Run("qualified test boundary returns redacted synthetic detail", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookEventDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/events/detail/read", paypalWebhookEventDetailReadBody))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST webhook event detail = %d %s; authorization calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("webhook event detail headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalWebhookEventDetailReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode webhook event detail result: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalWebhookEventDetailReadOperation ||
			result.Permission.Endpoint != execution.PayPalWebhookEventDetailReadEndpoint || result.Permission.ExactOAuthScope != execution.PayPalWebhookEventDetailReadScope ||
			result.Permission.ScopeCapability != "broader_write_capable_scope" || result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Event.SyntheticAlias != "SYNTHETIC-EVENT-001" || !result.Event.PayloadRedacted ||
			!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("webhook event detail response = %+v, want fixed synthetic redacted result", result)
		}
		for _, private := range []string{"SYNTHETICEVENT001", "SYNTHETIC-CAPTURE-001", "125.00", "synthetic fixture only", "Synthetic fixture summary", "paypal-provider.invalid", "access_token", "delivery_status"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("webhook event detail response disclosed %q", private)
			}
		}
	})
}

func TestPayPalWebhookEventDetailReadSubhandlerRequiresAcknowledgementsAndStrictJSON(t *testing.T) {
	api := paypalWebhookEventDetailReadAPI{service: execution.NewSyntheticPayPalWebhookEventDetailReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing synthetic confirmation", body: `{"synthetic_alias":"SYNTHETIC-EVENT-001","acknowledge_broad_write_capable_scope":true}`},
		{name: "missing scope acknowledgement", body: `{"synthetic_alias":"SYNTHETIC-EVENT-001","confirm_synthetic_read":true}`},
		{name: "caller cannot select provider ID", body: `{"synthetic_alias":"SYNTHETICEVENT001","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`},
		{name: "caller cannot select endpoint or scope", body: `{"synthetic_alias":"SYNTHETIC-EVENT-001","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true,"scope":"https://uri.paypal.com/services/applications/reporting"}`},
		{name: "path injection rejected", body: `{"synthetic_alias":"SYNTHETIC-EVENT-001/resend","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/events/detail/read", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalWebhookEventDetailReadAPI.read(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
