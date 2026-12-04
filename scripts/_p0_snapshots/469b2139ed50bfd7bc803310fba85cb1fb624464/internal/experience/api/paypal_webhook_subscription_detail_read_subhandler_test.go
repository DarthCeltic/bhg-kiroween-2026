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

const paypalWebhookSubscriptionDetailReadBody = `"synthetic_alias":"SYNTHETIC-WEBHOOK-001","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true`

func TestPayPalWebhookSubscriptionDetailReadSubhandlerUsesOwnerBoundaryAndRedactsProviderFields(t *testing.T) {
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookSubscriptionDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/show", "{"+paypalWebhookSubscriptionDetailReadBody+"}"))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") ||
			strings.Contains(response.Body.String(), "\"webhook\"") {
			t.Fatalf("POST webhook subscription detail in unqualified runtime = %d %s, want protected-route 409 without detail", response.Code, response.Body.String())
		}
	})

	t.Run("owner verification error blocks", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: errors.New("synthetic owner verification failure")}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookSubscriptionDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/show", "{"+paypalWebhookSubscriptionDetailReadBody+"}"))
		if response.Code != http.StatusConflict || authorizer.calls != 1 || strings.Contains(response.Body.String(), "\"webhook\"") {
			t.Fatalf("POST webhook detail without owner verification = %d %s after %d checks, want 409 and no data", response.Code, response.Body.String(), authorizer.calls)
		}
	})

	t.Run("qualified test boundary returns redacted synthetic detail", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookSubscriptionDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/show", "{"+paypalWebhookSubscriptionDetailReadBody+"}"))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST webhook detail = %d %s; owner checks %d, want 200 and one check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("webhook detail headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalWebhookSubscriptionDetailReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("json.Unmarshal(webhook detail response) error = %v, want nil", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalWebhookSubscriptionDetailReadOperation ||
			result.Permission.Endpoint != execution.PayPalWebhookSubscriptionDetailReadEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalWebhookSubscriptionDetailReadScope ||
			result.Permission.ScopeCapability != "broader_write_capable_scope" ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Webhook.SyntheticAlias != execution.PayPalWebhookSubscriptionDetailSyntheticAlias ||
			!result.Webhook.CallbackConfigured || result.Webhook.AllEventsSubscribed ||
			len(result.Webhook.EventTypeNames) != 3 ||
			!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("webhook detail response = %+v, want exact synthetic redacted result and broad scope disclosure", result)
		}
		for _, private := range []string{
			execution.PayPalWebhookSubscriptionDetailSyntheticID,
			"callback-one.invalid",
			"private-synthetic-route",
			"access_token",
			"links",
		} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("webhook detail response disclosed private field/value %q: %s", private, response.Body.String())
			}
		}
	})
}

func TestPayPalWebhookSubscriptionDetailReadSubhandlerRequiresFixedAliasAndBothAcknowledgements(t *testing.T) {
	api := paypalWebhookSubscriptionDetailReadAPI{service: execution.NewSyntheticPayPalWebhookSubscriptionDetailReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing alias", body: `{"confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`},
		{name: "wrong alias", body: `{"synthetic_alias":"SYNTHETIC-WEBHOOK-002","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`},
		{name: "path injection", body: `{"synthetic_alias":"SYNTHETIC-WEBHOOK-001/delete","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`},
		{name: "missing read confirmation", body: `{"synthetic_alias":"SYNTHETIC-WEBHOOK-001","acknowledge_broad_write_capable_scope":true}`},
		{name: "missing broad-scope acknowledgment", body: `{"synthetic_alias":"SYNTHETIC-WEBHOOK-001","confirm_synthetic_read":true}`},
		{name: "renderer cannot choose a scope", body: `{"synthetic_alias":"SYNTHETIC-WEBHOOK-001","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true,"scope":"https://uri.paypal.com/services/reporting/search/read"}`},
		{name: "renderer cannot request a mutation", body: `{"synthetic_alias":"SYNTHETIC-WEBHOOK-001","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true,"operation":"delete"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/show", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Errorf("paypalWebhookSubscriptionDetailReadAPI.show(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
