package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalBillingPlanReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime blocks both billing plan reads", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalBillingPlanReadRoutes(mux)
		for _, request := range []struct{ path, body string }{
			{paypalBillingPlanListRoute, `{"page":1,"confirm_read_only_list":true}`},
			{paypalBillingPlanShowRoute, `{"plan_id":"SYNTHETIC-PLAN-001","confirm_read_only_show":true}`},
		} {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(request.path, "POST "), request.body))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Errorf("POST %s in unqualified runtime = %d %s, want protected-route 409", request.path, response.Code, response.Body.String())
			}
		}
	})

	t.Run("owner-bound list returns bounded redacted plan metadata", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalBillingPlanReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalBillingPlanListRoute, "POST "), `{"page":1,"confirm_read_only_list":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic billing plan list with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalBillingPlanHeaders(t, response)
		var result execution.PayPalBillingPlanListResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic billing plan list: %v", err)
		}
		if !result.SyntheticOnly || result.Page != 1 || result.PageSize != execution.PayPalBillingPlanPageSize ||
			len(result.Items) != execution.PayPalBillingPlanPageSize || !result.HasMore ||
			result.Permission.Operation != execution.PayPalBillingPlanListOperation ||
			result.Permission.ProviderOperation != execution.PayPalBillingPlanListEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalBillingPlanReadScope ||
			!strings.Contains(result.Permission.ScopeDescription, "Manage plan") || result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic billing plan list response = %+v, want ten bounded fixture rows and broad unqualified scope", result)
		}
		for _, private := range []string{"private merchant name", "free-text plan description", "private-return", "private-cancel", "example.test", `"name"`, `"description"`, `"links"`} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("billing plan list API exposed %q, want names/descriptions/URLs/links omitted", private)
			}
		}
	})

	t.Run("owner-bound detail returns allowlisted cycle terms", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalBillingPlanReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalBillingPlanShowRoute, "POST "), `{"plan_id":"SYNTHETIC-PLAN-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic billing plan detail with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalBillingPlanHeaders(t, response)
		var result execution.PayPalBillingPlanShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic billing plan detail: %v", err)
		}
		if !result.SyntheticOnly || result.Plan.PlanID != execution.PayPalBillingPlanSyntheticFirstID ||
			result.Plan.Status != "ACTIVE" || len(result.Plan.BillingCycles) != 2 || result.Plan.BillingCycles[1].Price != "20.00" ||
			result.Permission.Operation != execution.PayPalBillingPlanShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalBillingPlanShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalBillingPlanReadScope ||
			result.Permission.ProviderPermissionState != "not_qualified" || !result.Receipt.ReadOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic billing plan detail response = %+v, want allowlisted cycle terms and unqualified permission", result)
		}
		for _, private := range []string{"private merchant name", "free-text plan description", "private-return", "private-cancel", "example.test", `"name"`, `"description"`, `"links"`} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("billing plan detail API exposed %q, want names/descriptions/URLs/links omitted", private)
			}
		}
	})
}

func TestPayPalBillingPlanReadSubhandlerRequiresExactInput(t *testing.T) {
	api := paypalBillingPlanReadAPI{service: execution.NewSyntheticPayPalBillingPlanReadService()}
	tests := []struct{ name, route, body string }{
		{"missing list confirmation", paypalBillingPlanListRoute, `{"page":1}`},
		{"caller cannot choose scope", paypalBillingPlanListRoute, `{"page":1,"confirm_read_only_list":true,"scope":"https://uri.paypal.com/services/subscriptions"}`},
		{"caller cannot select write operation", paypalBillingPlanListRoute, `{"page":1,"confirm_read_only_list":true,"operation":"paypal.billing_plans.deactivate"}`},
		{"page exceeds local cap", paypalBillingPlanListRoute, `{"page":6,"confirm_read_only_list":true}`},
		{"missing detail confirmation", paypalBillingPlanShowRoute, `{"plan_id":"SYNTHETIC-PLAN-001"}`},
		{"caller cannot select pricing update", paypalBillingPlanShowRoute, `{"plan_id":"SYNTHETIC-PLAN-001","confirm_read_only_show":true,"operation":"paypal.billing_plans.pricing.update"}`},
		{"non-fixture plan ID", paypalBillingPlanShowRoute, `{"plan_id":"P-REALPAYPAL","confirm_read_only_show":true}`},
		{"path-like plan ID", paypalBillingPlanShowRoute, `{"plan_id":"SYNTHETIC-PLAN-001/deactivate","confirm_read_only_show":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := localWriteRequest(http.MethodPost, strings.TrimPrefix(testCase.route, "POST "), testCase.body)
			if testCase.route == paypalBillingPlanListRoute {
				api.list(response, request)
			} else {
				api.show(response, request)
			}
			if response.Code != http.StatusBadRequest {
				t.Fatalf("billing plan subhandler request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func assertPayPalBillingPlanHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("PayPal billing plan API security headers = %v, want no-store and nosniff", response.Header())
	}
}
