package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPayPalWebhookProviderMutationAndLiveVerifyRoutesAreNotMounted(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)

	routes := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/subscriptions/create"},
		{http.MethodPatch, "/api/v1/execution/paypal/webhooks/subscriptions/SYNTHETIC-WH-001"},
		{http.MethodDelete, "/api/v1/execution/paypal/webhooks/subscriptions/SYNTHETIC-WH-001"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/lookups/create"},
		{http.MethodDelete, "/api/v1/execution/paypal/webhooks/lookups/SYNTHETIC-LOOKUP-001"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/events/SYNTHETIC-EVENT-001/resend"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/simulate"},
		{http.MethodPost, "/api/v1/execution/paypal/webhooks/signature/verify"},
	}
	for _, route := range routes {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(route.method, route.path, `{}`))
		if response.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d %s, want no provider mutation or live verification route mounted", route.method, route.path, response.Code, response.Body.String())
		}
	}
	if authorizer.calls != 0 {
		t.Fatalf("owner authorization calls for absent webhook routes = %d, want zero", authorizer.calls)
	}
}
