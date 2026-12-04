package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalSubscriptionReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime blocks both subscription reads", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalSubscriptionReadRoutes(mux)
		for _, request := range []struct{ path, body string }{
			{paypalSubscriptionListRoute, `{"page":1,"confirm_read_only_list":true}`},
			{paypalSubscriptionShowRoute, `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","confirm_read_only_show":true}`},
		} {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(request.path, "POST "), request.body))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Errorf("POST %s in unqualified runtime = %d %s, want protected-route 409", request.path, response.Code, response.Body.String())
			}
		}
	})

	t.Run("owner-bound list returns only bounded subscription metadata", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalSubscriptionReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalSubscriptionListRoute, "POST "), `{"page":1,"confirm_read_only_list":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic subscription list with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalSubscriptionHeaders(t, response)
		var result execution.PayPalSubscriptionListResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic subscription list: %v", err)
		}
		if !result.SyntheticOnly || result.Page != 1 || result.PageSize != execution.PayPalSubscriptionPageSize ||
			len(result.Items) != execution.PayPalSubscriptionPageSize || !result.HasMore ||
			result.Permission.Operation != execution.PayPalSubscriptionListOperation ||
			result.Permission.ProviderOperation != execution.PayPalSubscriptionListEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalSubscriptionReadScope ||
			!strings.Contains(result.Permission.ScopeDescription, "Manage plan") || result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic subscription list response = %+v, want ten bounded fixture rows and broad unqualified scope", result)
		}
		for _, private := range []string{"Private Name", "subscriber-01@example.test", "5550100", "Synthetic Address", "synthetic-payment-source-private", "synthetic-last-payment-private", "synthetic-balance-private", "private label", "private details", "synthetic-custom-id-private", "example.test", `"subscriber_email"`, `"payment_source"`, `"links"`} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("subscription list API exposed %q, want personal, payment-source, free-text and URL fields omitted", private)
			}
		}
	})

	t.Run("owner-bound detail returns fixed redacted billing state", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalSubscriptionReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalSubscriptionShowRoute, "POST "), `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic subscription detail with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalSubscriptionHeaders(t, response)
		var result execution.PayPalSubscriptionShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic subscription detail: %v", err)
		}
		if !result.SyntheticOnly || result.Subscription.SubscriptionID != execution.PayPalSubscriptionSyntheticFirstID ||
			result.Subscription.Status != "ACTIVE" || result.Subscription.NextBillingTime == nil || result.Subscription.FailedPaymentsCount != 0 ||
			result.Permission.Operation != execution.PayPalSubscriptionShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalSubscriptionShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalSubscriptionReadScope ||
			result.Permission.ProviderPermissionState != "not_qualified" || !result.Receipt.ReadOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic subscription detail response = %+v, want allowlisted billing summary and unqualified scope", result)
		}
		for _, private := range []string{"Private Name", "subscriber-01@example.test", "5550100", "Synthetic Address", "synthetic-payment-source-private", "synthetic-last-payment-private", "synthetic-balance-private", "private label", "private details", "synthetic-custom-id-private", "example.test", `"subscriber_email"`, `"payment_source"`, `"last_payment_details"`, `"links"`} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("subscription detail API exposed %q, want personal, payment-source, free-text and URL fields omitted", private)
			}
		}
	})
}

func TestPayPalSubscriptionReadSubhandlerRequiresExactInput(t *testing.T) {
	api := paypalSubscriptionReadAPI{service: execution.NewSyntheticPayPalSubscriptionReadService()}
	tests := []struct{ name, route, body string }{
		{"missing list confirmation", paypalSubscriptionListRoute, `{"page":1}`},
		{"caller cannot choose scope", paypalSubscriptionListRoute, `{"page":1,"confirm_read_only_list":true,"scope":"https://uri.paypal.com/services/subscriptions"}`},
		{"caller cannot select cancellation", paypalSubscriptionListRoute, `{"page":1,"confirm_read_only_list":true,"operation":"paypal.subscriptions.cancel"}`},
		{"page exceeds local cap", paypalSubscriptionListRoute, `{"page":6,"confirm_read_only_list":true}`},
		{"missing detail confirmation", paypalSubscriptionShowRoute, `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001"}`},
		{"caller cannot select update operation", paypalSubscriptionShowRoute, `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","confirm_read_only_show":true,"operation":"paypal.subscriptions.update"}`},
		{"non-fixture subscription ID", paypalSubscriptionShowRoute, `{"subscription_id":"I-REALPAYPAL","confirm_read_only_show":true}`},
		{"path-like subscription ID", paypalSubscriptionShowRoute, `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001/cancel","confirm_read_only_show":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := localWriteRequest(http.MethodPost, strings.TrimPrefix(testCase.route, "POST "), testCase.body)
			if testCase.route == paypalSubscriptionListRoute {
				api.list(response, request)
			} else {
				api.show(response, request)
			}
			if response.Code != http.StatusBadRequest {
				t.Fatalf("subscription sub-handler request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func assertPayPalSubscriptionHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("PayPal subscription API security headers = %v, want no-store and nosniff", response.Header())
	}
}
