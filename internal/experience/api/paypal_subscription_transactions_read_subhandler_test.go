package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalSubscriptionTransactionsReadBody = `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","start_time":"2026-10-01T00:00:00Z","end_time":"2026-11-01T00:00:00Z","confirm_read_only_list":true,"acknowledge_broad_scope":true}`

func TestPayPalSubscriptionTransactionsReadRouteUsesOwnerBoundaryAndReturnsRedactedFixture(t *testing.T) {
	t.Run("unqualified runtime blocks the route", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalSubscriptionTransactionsReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalSubscriptionTransactionsListRoute, "POST "), paypalSubscriptionTransactionsReadBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unqualified route = %d %s, want owner-bound 409", response.Code, response.Body.String())
		}
		assertPayPalSubscriptionTransactionsReadHeaders(t, response)
	})

	t.Run("owner-authenticated request returns synthetic history only", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalSubscriptionTransactionsReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalSubscriptionTransactionsListRoute, "POST "), paypalSubscriptionTransactionsReadBody))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("owner-authenticated route = %d %s; auth calls %d", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalSubscriptionTransactionsReadHeaders(t, response)
		var result execution.PayPalSubscriptionTransactionsReadResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.State != "synthetic_fixture" || !result.SyntheticOnly || result.SubscriptionID != execution.PayPalSubscriptionTransactionsReadID ||
			len(result.Transactions) != 3 || result.Permission.Operation != execution.PayPalSubscriptionTransactionsReadOperation ||
			result.Permission.ProviderOperation != execution.PayPalSubscriptionTransactionsReadEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalSubscriptionTransactionsReadScope ||
			!result.Permission.ScopeWriteCapable || !result.Permission.ScopeAcknowledged ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic transaction response = %+v", result)
		}
		for _, private := range []string{"SYNTHETIC-TRANSACTION-PRIVATE", "Private Synthetic Name", "subscriber@example.test", "private-transaction", `"links"`, `"payer_email"`} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("API exposed %q: %s", private, response.Body.String())
			}
		}
	})
}

func TestPayPalSubscriptionTransactionsReadRequiresExactQueryAndBothConfirmations(t *testing.T) {
	api := paypalSubscriptionTransactionsReadAPI{service: execution.NewSyntheticPayPalSubscriptionTransactionsReadService()}
	tests := []struct{ name, body string }{
		{"missing read confirmation", `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","start_time":"2026-10-01T00:00:00Z","end_time":"2026-11-01T00:00:00Z","acknowledge_broad_scope":true}`},
		{"missing scope acknowledgement", `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","start_time":"2026-10-01T00:00:00Z","end_time":"2026-11-01T00:00:00Z","confirm_read_only_list":true}`},
		{"wrong subscription", `{"subscription_id":"I-REALPAYPAL","start_time":"2026-10-01T00:00:00Z","end_time":"2026-11-01T00:00:00Z","confirm_read_only_list":true,"acknowledge_broad_scope":true}`},
		{"wrong start", `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","start_time":"2026-09-01T00:00:00Z","end_time":"2026-11-01T00:00:00Z","confirm_read_only_list":true,"acknowledge_broad_scope":true}`},
		{"wrong end", `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","start_time":"2026-10-01T00:00:00Z","end_time":"2026-12-01T00:00:00Z","confirm_read_only_list":true,"acknowledge_broad_scope":true}`},
		{"renderer cannot select a provider scope", `{"subscription_id":"SYNTHETIC-SUBSCRIPTION-001","start_time":"2026-10-01T00:00:00Z","end_time":"2026-11-01T00:00:00Z","confirm_read_only_list":true,"acknowledge_broad_scope":true,"scope":"openid"}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.list(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalSubscriptionTransactionsListRoute, "POST "), testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("invalid request = %d %s, want 400", response.Code, response.Body.String())
			}
			assertPayPalSubscriptionTransactionsReadHeaders(t, response)
		})
	}
}

func TestPayPalSubscriptionTransactionsReadMethodAndMissingServiceFailClosed(t *testing.T) {
	api := paypalSubscriptionTransactionsReadAPI{service: execution.NewSyntheticPayPalSubscriptionTransactionsReadService()}
	wrongMethod := httptest.NewRecorder()
	api.list(wrongMethod, localWriteRequest(http.MethodGet, strings.TrimPrefix(paypalSubscriptionTransactionsListRoute, "POST "), ""))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", wrongMethod.Code)
	}
	missingService := httptest.NewRecorder()
	(paypalSubscriptionTransactionsReadAPI{}).list(missingService, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalSubscriptionTransactionsListRoute, "POST "), paypalSubscriptionTransactionsReadBody))
	if missingService.Code != http.StatusServiceUnavailable || !strings.Contains(missingService.Body.String(), `"state":"UNKNOWN"`) {
		t.Fatalf("missing service = %d %s, want UNKNOWN 503", missingService.Code, missingService.Body.String())
	}
}

func assertPayPalSubscriptionTransactionsReadHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("transaction read headers = %#v, want no-store/nosniff", response.Header())
	}
}
