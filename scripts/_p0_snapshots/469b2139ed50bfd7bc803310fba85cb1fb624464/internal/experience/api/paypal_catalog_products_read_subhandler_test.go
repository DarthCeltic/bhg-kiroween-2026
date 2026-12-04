package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalCatalogProductsReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime blocks both catalog reads", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalCatalogProductsReadRoutes(mux)
		for _, request := range []struct {
			path string
			body string
		}{
			{path: "/api/v1/execution/paypal/catalog/products/list", body: `{"page":1,"confirm_read_only_list":true}`},
			{path: "/api/v1/execution/paypal/catalog/products/show", body: `{"product_id":"SYNTHETIC-PRODUCT-001","confirm_read_only_show":true}`},
		} {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost, request.path, request.body))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Errorf("POST %s in unqualified runtime = %d %s, want protected-route 409", request.path, response.Code, response.Body.String())
			}
		}
	})

	t.Run("owner-bound list returns only bounded synthetic metadata", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalCatalogProductsReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/catalog/products/list", `{"page":1,"confirm_read_only_list":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic product list with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertCatalogProductsSecurityHeaders(t, response)
		var result execution.PayPalCatalogProductsListResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic product list: %v", err)
		}
		if !result.SyntheticOnly || result.Page != 1 || result.PageSize != execution.PayPalCatalogProductsPageSize ||
			len(result.Products) != execution.PayPalCatalogProductsPageSize || !result.HasMore ||
			result.Permission.Operation != execution.PayPalCatalogProductsListOperation ||
			result.Permission.ProviderOperation != execution.PayPalCatalogProductsListEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalCatalogProductsReadScope ||
			!strings.Contains(result.Permission.ScopeDescription, "broader") || result.Permission.ProviderPermissionState != "not_qualified" ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic catalog list response = %+v, want bounded fixture rows and unqualified broad read scope", result)
		}
		for _, private := range []string{"private label", "free-text description", "SYNTHETIC_TEST_CATEGORY", "example.test/private-product", "example.test/paypal", "\"description\"", "\"image_url\"", "\"home_url\"", "\"links\""} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("catalog product list API exposed %q, want free text, URLs, and links omitted", private)
			}
		}
	})

	t.Run("owner-bound show accepts a listed fixture and redacts provider fields", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalCatalogProductsReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/catalog/products/show", `{"product_id":"SYNTHETIC-PRODUCT-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic product detail with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertCatalogProductsSecurityHeaders(t, response)
		var result execution.PayPalCatalogProductsShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic product detail: %v", err)
		}
		if !result.SyntheticOnly || result.Product.ProductID != execution.PayPalCatalogProductsSyntheticFirstID || result.Product.Type != "PHYSICAL" ||
			result.Permission.Operation != execution.PayPalCatalogProductsShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalCatalogProductsShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalCatalogProductsReadScope ||
			result.Permission.ProviderPermissionState != "not_qualified" || !result.Receipt.ReadOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic product show response = %+v, want fixed summary and unqualified provider permission", result)
		}
		for _, private := range []string{"private label", "free-text description", "SYNTHETIC_TEST_CATEGORY", "example.test/private-product", "example.test/paypal", "\"description\"", "\"links\""} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("catalog product show API exposed %q, want free text, URLs, and links omitted", private)
			}
		}
	})
}

func TestPayPalCatalogProductsReadSubhandlerRequiresExplicitExactInput(t *testing.T) {
	api := paypalCatalogProductsReadAPI{service: execution.NewSyntheticPayPalCatalogProductsReadService()}
	tests := []struct {
		name string
		path string
		body string
	}{
		{name: "missing list confirmation", path: paypalCatalogProductsListRoute, body: `{"page":1}`},
		{name: "caller cannot choose scope", path: paypalCatalogProductsListRoute, body: `{"page":1,"confirm_read_only_list":true,"scope":"https://uri.paypal.com/services/subscriptions"}`},
		{name: "caller cannot request create operation", path: paypalCatalogProductsListRoute, body: `{"page":1,"confirm_read_only_list":true,"operation":"paypal.catalog.products.create"}`},
		{name: "page exceeds local cap", path: paypalCatalogProductsListRoute, body: `{"page":6,"confirm_read_only_list":true}`},
		{name: "missing show confirmation", path: paypalCatalogProductsShowRoute, body: `{"product_id":"SYNTHETIC-PRODUCT-001"}`},
		{name: "caller cannot choose update operation", path: paypalCatalogProductsShowRoute, body: `{"product_id":"SYNTHETIC-PRODUCT-001","confirm_read_only_show":true,"operation":"paypal.catalog.products.update"}`},
		{name: "non-fixture product ID", path: paypalCatalogProductsShowRoute, body: `{"product_id":"NOT-A-FIXTURE-001","confirm_read_only_show":true}`},
		{name: "path-like product ID", path: paypalCatalogProductsShowRoute, body: `{"product_id":"SYNTHETIC-PRODUCT-001/updates","confirm_read_only_show":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			path := strings.TrimPrefix(testCase.path, "POST ")
			if testCase.path == paypalCatalogProductsListRoute {
				api.list(response, localWriteRequest(http.MethodPost, path, testCase.body))
			} else {
				api.show(response, localWriteRequest(http.MethodPost, path, testCase.body))
			}
			if response.Code != http.StatusBadRequest {
				t.Fatalf("catalog products sub-handler request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func assertCatalogProductsSecurityHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("Catalog Products API security headers = %v, want no-store and nosniff", response.Header())
	}
}
