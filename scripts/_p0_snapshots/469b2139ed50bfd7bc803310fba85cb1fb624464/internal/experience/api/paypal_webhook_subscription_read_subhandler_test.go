package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookSubscriptionReadBody = `{"confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`

func TestPayPalWebhookSubscriptionReadSubhandlerUsesOwnerBoundaryAndSyntheticProvider(t *testing.T) {
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookSubscriptionReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/read", paypalWebhookSubscriptionReadBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST webhook subscription read in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), `"webhooks"`) {
			t.Fatalf("unqualified runtime returned synthetic inventory: %s", response.Body.String())
		}
	})

	t.Run("qualified test boundary returns redacted synthetic inventory", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookSubscriptionReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/read", paypalWebhookSubscriptionReadBody))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST webhook subscription read = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("webhook subscription response headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalWebhookSubscriptionReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode webhook subscription result: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalWebhookSubscriptionReadOperation ||
			result.Permission.Endpoint != "GET /v1/notifications/webhooks" || result.Permission.ExactOAuthScope != execution.PayPalWebhookSubscriptionReadScope ||
			result.Permission.ScopeCapability != "broader_write_capable_scope" || result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Permission.SyntheticReadConfirmed || !result.Permission.BroadScopeAcknowledged || len(result.Webhooks) != 2 || !result.Webhooks[1].AllEventsSubscribed ||
			!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("webhook subscription response = %+v, want disclosed broad scope and bounded synthetic data", result)
		}
		for _, private := range []string{"SYNTHETIC-WH-001", "callback-one.invalid", "private-synthetic-route", "callback-two.invalid", "another-private-route", "access_token"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("webhook subscription response disclosed %q", private)
			}
		}
	})
}

func TestPayPalWebhookSubscriptionReadSubhandlerRequiresBothAcknowledgementsAndStrictJSON(t *testing.T) {
	api := paypalWebhookSubscriptionReadAPI{service: execution.NewSyntheticPayPalWebhookSubscriptionReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing synthetic confirmation", body: `{"acknowledge_broad_write_capable_scope":true}`},
		{name: "missing broad scope acknowledgement", body: `{"confirm_synthetic_read":true}`},
		{name: "caller cannot choose another OAuth scope", body: `{"confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true,"scope":"https://uri.paypal.com/services/reporting/search/read"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/read", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalWebhookSubscriptionReadAPI.read(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalWebhookSubscriptionReadSubhandlerHidesProviderFailure(t *testing.T) {
	api := paypalWebhookSubscriptionReadAPI{service: execution.NewPayPalWebhookSubscriptionReadService(failingPayPalWebhookSubscriptionReadProvider{})}
	response := httptest.NewRecorder()
	api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/read", paypalWebhookSubscriptionReadBody))
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "private webhook provider details") {
		t.Fatalf("paypalWebhookSubscriptionReadAPI.read(provider failure) = %d %s, want generic 503", response.Code, response.Body.String())
	}
}

type failingPayPalWebhookSubscriptionReadProvider struct{}

func (failingPayPalWebhookSubscriptionReadProvider) ListWebhookSubscriptions(context.Context, execution.PayPalWebhookSubscriptionProviderQuery) (execution.PayPalWebhookSubscriptionProviderPage, error) {
	return execution.PayPalWebhookSubscriptionProviderPage{}, errors.New("private webhook provider details: never disclose")
}
