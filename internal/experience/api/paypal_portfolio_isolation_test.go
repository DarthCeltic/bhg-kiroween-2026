package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPayPalPortfolioReadRoutesFailClosedOutsidePackagedBrokerRuntime(t *testing.T) {
	status := qualifiedTestSecurityBoundary()
	status.RuntimeMode = "unpackaged-development"
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: status}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)

	// Exercise all 50 PayPal read/assessment/authority-receipt subhandler routes,
	// including routes added after the original narrow isolation regression.
	// Root-level identity, scope, capability, and qualification routes use
	// separate owner-verification policies. The fake owner authorizer here is
	// otherwise marked qualified, so packaged-process isolation must short-
	// circuit before a subhandler can inspect request data.
	routes := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/execution/paypal/payments/authorizations/show"},
		{http.MethodPost, "/api/v1/execution/paypal/billing-plans/list"},
		{http.MethodPost, "/api/v1/execution/paypal/billing-plans/show"},
		{http.MethodPost, "/api/v1/execution/paypal/balances/read"},
		{http.MethodPost, "/api/v1/execution/paypal/reporting/balance-net-summary/read"},
		{http.MethodPost, "/api/v1/execution/paypal/payments/captures/show"},
		{http.MethodPost, "/api/v1/execution/paypal/catalog/products/list"},
		{http.MethodPost, "/api/v1/execution/paypal/catalog/products/show"},
		{http.MethodPost, "/api/v1/execution/paypal/reporting/daily-summary/read"},
		{http.MethodPost, "/api/v1/execution/paypal/disputes/list"},
		{http.MethodPost, "/api/v1/execution/paypal/disputes/show"},
		{http.MethodPost, "/api/v1/execution/paypal/invoices/conditional-rules/read"},
		{http.MethodPost, "/api/v1/execution/paypal/invoices/conditional-rules/detail/read"},
		{http.MethodPost, "/api/v1/execution/paypal/invoices/list"},
		{http.MethodPost, "/api/v1/execution/paypal/invoices/search"},
		{http.MethodPost, "/api/v1/execution/paypal/invoices/show"},
		{http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/detail/read"},
		{http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/list"},
		{http.MethodPost, "/api/v1/execution/paypal/invoice-templates/detail/read"},
		{http.MethodPost, "/api/v1/execution/paypal/invoice-templates/list"},
		{http.MethodGet, "/api/v1/execution/paypal/merchant-authority-receipts"},
		{http.MethodPost, "/api/v1/execution/paypal/merchant-integrations/show-status"},
		{http.MethodPost, "/api/v1/execution/paypal/merchant-integrations/find-seller"},
		{http.MethodPost, "/api/v1/execution/paypal/orders/show"},
		{http.MethodPost, "/api/v1/execution/paypal/partner-profile/show"},
		{http.MethodPost, "/api/v1/execution/paypal/partner-referrals/show"},
		{http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/list"},
		{http.MethodPost, "/api/v1/execution/paypal/payment-experience/profiles/show"},
		{http.MethodPost, "/api/v1/execution/paypal/payouts/batch/show"},
		{http.MethodPost, "/api/v1/execution/paypal/payouts/items/list"},
		{http.MethodPost, "/api/v1/execution/paypal/payouts/item/show"},
		{http.MethodGet, "/api/v1/execution/paypal/permission-assessment"},
		{http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/conditional-rules/read"},
		{http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/conditional-rules/detail/read"},
		{http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/show"},
		{http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/search"},
		{http.MethodPost, "/api/v1/execution/paypal/referenced-payouts/item/show"},
		{http.MethodPost, "/api/v1/execution/paypal/payments/refunds/show"},
		{http.MethodPost, "/api/v1/execution/paypal/subscriptions/list"},
		{http.MethodPost, "/api/v1/execution/paypal/subscriptions/show"},
		{http.MethodPost, "/api/v1/execution/paypal/subscriptions/transactions/list"},
		{http.MethodPost, "/api/v1/execution/paypal/shipping/trackers/show"},
		{http.MethodPost, "/api/v1/execution/paypal/transactions/reconciliation-preview"},
		{http.MethodPost, "/api/v1/execution/paypal/transactions/search"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/events/detail/read"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/events/read"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/event-types/read"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/show"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/read"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/signature/verify-synthetic"},
	}

	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			request := httptest.NewRequest(route.method, "http://127.0.0.1:8787"+route.path, nil)
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, request)
			if response.Code != http.StatusConflict ||
				!strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Fatalf("PayPal portfolio route outside packaged runtime = %d %s, want fail-closed 409", response.Code, response.Body.String())
			}
		})
	}
	if authorizer.calls != 0 {
		t.Fatalf("sensitive authorizer calls = %d, want 0 outside the qualified packaged broker runtime", authorizer.calls)
	}
}
