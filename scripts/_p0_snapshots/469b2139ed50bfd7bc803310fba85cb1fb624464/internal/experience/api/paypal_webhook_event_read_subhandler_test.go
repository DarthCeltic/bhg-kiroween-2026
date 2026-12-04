package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookEventReadBody = `{"start_time":"2026-11-01T00:00:00Z","end_time":"2026-11-04T23:59:59Z","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`

func TestPayPalWebhookEventReadSubhandlerUsesOwnerBoundaryAndSyntheticProvider(t *testing.T) {
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookEventReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/events/read", paypalWebhookEventReadBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") || strings.Contains(response.Body.String(), `"events"`) {
			t.Fatalf("POST webhook event read in unqualified runtime = %d %s, want protected-route 409 without events", response.Code, response.Body.String())
		}
	})

	t.Run("qualified test boundary returns redacted synthetic metadata", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalWebhookEventReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/events/read", paypalWebhookEventReadBody))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST webhook event read = %d %s; authorization calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("webhook event response headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalWebhookEventReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode webhook event result: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalWebhookEventReadOperation ||
			result.Permission.Endpoint != execution.PayPalWebhookEventReadEndpoint || result.Permission.ExactOAuthScope != execution.PayPalWebhookEventReadScope ||
			result.Permission.ScopeCapability != "broader_write_capable_scope" || result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Permission.SyntheticReadConfirmed || !result.Permission.BroadScopeAcknowledged || len(result.Events) != 3 ||
			!result.Receipt.PayloadsRedacted || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("webhook event response = %+v, want bounded synthetic redacted result", result)
		}
		for _, private := range []string{"SYNTHETICEVENT001", "SYNTHETIC-CAPTURE-001", "fixture@example.invalid", "Synthetic Customer", "private-synthetic-route", "access_token", "status"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("webhook event response disclosed %q", private)
			}
		}
	})
}

func TestPayPalWebhookEventReadSubhandlerRequiresAcknowledgementsAndStrictJSON(t *testing.T) {
	api := paypalWebhookEventReadAPI{service: execution.NewSyntheticPayPalWebhookEventReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing synthetic confirmation", body: `{"start_time":"2026-11-01T00:00:00Z","end_time":"2026-11-04T23:59:59Z","acknowledge_broad_write_capable_scope":true}`},
		{name: "missing scope acknowledgement", body: `{"start_time":"2026-11-01T00:00:00Z","end_time":"2026-11-04T23:59:59Z","confirm_synthetic_read":true}`},
		{name: "caller cannot select another OAuth scope", body: `{"start_time":"2026-11-01T00:00:00Z","end_time":"2026-11-04T23:59:59Z","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true,"scope":"https://uri.paypal.com/services/reporting/search/read"}`},
		{name: "range wider than seven days", body: `{"start_time":"2026-10-01T00:00:00Z","end_time":"2026-10-09T00:00:01Z","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`},
		{name: "invalid time", body: `{"start_time":"yesterday","end_time":"2026-11-04T23:59:59Z","confirm_synthetic_read":true,"acknowledge_broad_write_capable_scope":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/webhooks/events/read", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalWebhookEventReadAPI.read(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
