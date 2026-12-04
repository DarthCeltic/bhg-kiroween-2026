package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalInvoiceReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime blocks all invoice reads", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalInvoiceReadRoutes(mux)
		for _, request := range []struct{ route, body string }{
			{paypalInvoiceListReadRoute, `{"page":1,"confirm_read_only_list":true}`},
			{paypalInvoiceSearchReadRoute, `{"status":"PAID","confirm_read_only_search":true}`},
			{paypalInvoiceShowReadRoute, `{"invoice_id":"SYNTHETIC-INVOICE-001","confirm_read_only_show":true}`},
		} {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(request.route, "POST "), request.body))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Errorf("POST %s = %d %s, want protected-route 409", request.route, response.Code, response.Body.String())
			}
		}
	})

	t.Run("authorized list search and detail return safe fixtures", func(t *testing.T) {
		for _, testCase := range []struct {
			name      string
			route     string
			body      string
			operation string
			endpoint  string
		}{
			{name: "list", route: paypalInvoiceListReadRoute, body: `{"page":1,"confirm_read_only_list":true}`, operation: execution.PayPalInvoiceListReadOperation, endpoint: execution.PayPalInvoiceListReadEndpoint},
			{name: "search", route: paypalInvoiceSearchReadRoute, body: `{"status":"PAID","invoice_number":"BHG-SYNTHETIC-INV-003","confirm_read_only_search":true}`, operation: execution.PayPalInvoiceSearchReadOperation, endpoint: execution.PayPalInvoiceSearchReadEndpoint},
			{name: "detail", route: paypalInvoiceShowReadRoute, body: `{"invoice_id":"SYNTHETIC-INVOICE-001","confirm_read_only_show":true}`, operation: execution.PayPalInvoiceShowReadOperation, endpoint: execution.PayPalInvoiceShowReadEndpoint},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
				handler := &Handler{ownerActionAuthorizer: authorizer}
				mux := http.NewServeMux()
				handler.registerPayPalInvoiceReadRoutes(mux)
				response := httptest.NewRecorder()
				mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(testCase.route, "POST "), testCase.body))
				if response.Code != http.StatusOK || authorizer.calls != 1 {
					t.Fatalf("POST %s = %d %s; owner checks %d, want 200 and one owner verification", testCase.route, response.Code, response.Body.String(), authorizer.calls)
				}
				if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
					t.Fatalf("invoice-read headers = %v, want no-store and nosniff", response.Header())
				}
				var body struct {
					SyntheticOnly bool `json:"synthetic_only"`
					Permission    struct {
						Operation               string `json:"operation"`
						ProviderOperation       string `json:"provider_operation"`
						ExactOAuthScope         string `json:"exact_oauth_scope"`
						ProviderPermissionState string `json:"provider_permission_state"`
					} `json:"permission"`
					Receipt  execution.PayPalInvoiceReadReceipt   `json:"receipt"`
					Invoices []execution.PayPalInvoiceReadListRow `json:"invoices"`
					Invoice  execution.PayPalInvoiceReadSummary   `json:"invoice"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode invoice-read response: %v", err)
				}
				if !body.SyntheticOnly || body.Permission.Operation != testCase.operation || body.Permission.ProviderOperation != testCase.endpoint ||
					body.Permission.ExactOAuthScope != execution.PayPalInvoiceReadScope || body.Permission.ProviderPermissionState != "not_qualified" ||
					body.Receipt.Operation != testCase.operation || !body.Receipt.ReadOnly || !body.Receipt.SyntheticOnly ||
					body.Receipt.ExternalProviderContacted || body.Receipt.ProviderWritesAttempted {
					t.Fatalf("invoice-read body = %+v, want exact read scope, synthetic receipt, no contact or writes", body)
				}
				for _, private := range []string{"Synthetic Recipient", "recipient@example.test", "invoicer@example.test", "private synthetic memo", "private synthetic note", "private synthetic item", "example.test/private-invoice", "action_links"} {
					if strings.Contains(response.Body.String(), private) {
						t.Errorf("invoice-read API exposed %q", private)
					}
				}
			})
		}
	})
}

func TestPayPalInvoiceReadSubhandlerRequiresExactConsentAndQuery(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerPayPalInvoiceReadRoutes(mux)
	for _, testCase := range []struct {
		name  string
		route string
		body  string
	}{
		{name: "missing list consent", route: paypalInvoiceListReadRoute, body: `{"page":1}`},
		{name: "list page exceeds cap", route: paypalInvoiceListReadRoute, body: `{"page":4,"confirm_read_only_list":true}`},
		{name: "caller cannot submit write scope", route: paypalInvoiceListReadRoute, body: `{"page":1,"confirm_read_only_list":true,"scope":"https://uri.paypal.com/services/invoicing/invoices/readwrite"}`},
		{name: "caller cannot select send operation", route: paypalInvoiceListReadRoute, body: `{"page":1,"confirm_read_only_list":true,"operation":"paypal.invoice.send"}`},
		{name: "missing search consent", route: paypalInvoiceSearchReadRoute, body: `{"status":"PAID"}`},
		{name: "empty search", route: paypalInvoiceSearchReadRoute, body: `{"confirm_read_only_search":true}`},
		{name: "arbitrary invoice number rejected", route: paypalInvoiceSearchReadRoute, body: `{"invoice_number":"customer@example.test","confirm_read_only_search":true}`},
		{name: "missing detail consent", route: paypalInvoiceShowReadRoute, body: `{"invoice_id":"SYNTHETIC-INVOICE-001"}`},
		{name: "arbitrary detail ID rejected", route: paypalInvoiceShowReadRoute, body: `{"invoice_id":"INV2-REAL-ID","confirm_read_only_show":true}`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(testCase.route, "POST "), testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("POST %s body %s = %d %s, want 400", testCase.route, testCase.body, response.Code, response.Body.String())
			}
		})
	}
}
