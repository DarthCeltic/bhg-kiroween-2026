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

func TestPayPalInvoiceConditionalRulesReadReturnsBoundedRedactedSyntheticResult(t *testing.T) {
	provider := &fakeConditionalRulesAPIProvider{}
	api := paypalInvoiceConditionalRulesReadAPI{service: execution.NewPayPalInvoiceConditionalRulesReadService(provider)}
	response := conditionalRulesReadRequest(api, `{"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","confirm_synthetic_read":true,"acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/read"]}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers = %#v", response.Header())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["state"] != "known" || result["synthetic_only"] != true || result["invoice_id"] != "INV2-BHG1-SYN1-DEMO-0001" {
		t.Fatalf("response = %#v", result)
	}
	encoded := response.Body.String()
	for _, private := range []string{"private-recipient@example.test", "private merchant memo", "api-m.sandbox.paypal.com/private", "CR-11FF-A725"} {
		if strings.Contains(encoded, private) {
			t.Errorf("response leaked private raw field %q", private)
		}
	}
	if len(provider.queries) != 1 || provider.queries[0].InvoiceID != "INV2-BHG1-SYN1-DEMO-0001" {
		t.Fatalf("provider calls = %#v", provider.queries)
	}
}

func TestPayPalInvoiceConditionalRulesReadRequiresExactAcknowledgement(t *testing.T) {
	scopes := execution.PayPalInvoiceConditionalRulesReadScopes()
	cases := []struct {
		name string
		body string
	}{
		{name: "no synthetic confirmation", body: `{"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","confirm_synthetic_read":false,"acknowledge_documented_scopes":["` + scopes[0] + `"]}`},
		{name: "missing scope", body: `{"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","confirm_synthetic_read":true,"acknowledge_documented_scopes":[]}`},
		{name: "extra scope", body: `{"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","confirm_synthetic_read":true,"acknowledge_documented_scopes":["` + scopes[0] + `","https://uri.paypal.com/services/payouts"]}`},
		{name: "wrong scope", body: `{"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","confirm_synthetic_read":true,"acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/readwrite"]}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakeConditionalRulesAPIProvider{}
			api := paypalInvoiceConditionalRulesReadAPI{service: execution.NewPayPalInvoiceConditionalRulesReadService(provider)}
			response := conditionalRulesReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called without exact acknowledgement: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalInvoiceConditionalRulesReadRejectsInvalidInputAndWrongMethod(t *testing.T) {
	provider := &fakeConditionalRulesAPIProvider{}
	api := paypalInvoiceConditionalRulesReadAPI{service: execution.NewPayPalInvoiceConditionalRulesReadService(provider)}
	badID := conditionalRulesReadRequest(api, `{"invoice_id":"INV2-BAD","confirm_synthetic_read":true,"acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/read"]}`)
	if badID.Code != http.StatusBadRequest {
		t.Fatalf("bad id status = %d body=%s", badID.Code, badID.Body.String())
	}
	wrongMethod := httptest.NewRecorder()
	api.read(wrongMethod, httptest.NewRequest(http.MethodGet, "/api/v1/execution/paypal/invoices/conditional-rules/read", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d", wrongMethod.Code)
	}
	if len(provider.queries) != 0 {
		t.Fatalf("provider called for invalid request: %#v", provider.queries)
	}
}

func TestPayPalInvoiceConditionalRulesReadMapsProviderFailureToUnknown(t *testing.T) {
	provider := &fakeConditionalRulesAPIProvider{err: errors.New("private provider error with response body")}
	api := paypalInvoiceConditionalRulesReadAPI{service: execution.NewPayPalInvoiceConditionalRulesReadService(provider)}
	response := conditionalRulesReadRequest(api, `{"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","confirm_synthetic_read":true,"acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/read"]}`)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(response.Body.String(), "private provider error") {
		t.Fatalf("provider error response leaked details or was not UNKNOWN: %s", response.Body.String())
	}
}

func TestPayPalInvoiceConditionalRulesReadStrictlyRejectsUnexpectedBodyFields(t *testing.T) {
	provider := &fakeConditionalRulesAPIProvider{}
	api := paypalInvoiceConditionalRulesReadAPI{service: execution.NewPayPalInvoiceConditionalRulesReadService(provider)}
	response := conditionalRulesReadRequest(api, `{"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","confirm_synthetic_read":true,"acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/read"],"mode":"live"}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if len(provider.queries) != 0 {
		t.Fatalf("provider called for unexpected request field")
	}
}

func conditionalRulesReadRequest(api paypalInvoiceConditionalRulesReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/invoices/conditional-rules/read", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.read(response, request)
	return response
}

type fakeConditionalRulesAPIProvider struct {
	queries []execution.PayPalInvoiceConditionalRulesProviderQuery
	err     error
}

func (provider *fakeConditionalRulesAPIProvider) ListInvoiceConditionalRules(_ context.Context, query execution.PayPalInvoiceConditionalRulesProviderQuery) (execution.PayPalInvoiceConditionalRulesProviderResult, error) {
	provider.queries = append(provider.queries, query)
	if provider.err != nil {
		return execution.PayPalInvoiceConditionalRulesProviderResult{}, provider.err
	}
	return execution.PayPalInvoiceConditionalRulesProviderResult{Rules: []execution.PayPalInvoiceConditionalRuleRaw{
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75ED", Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
			ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []execution.PayPalInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "delete", Method: "DELETE"}},
		},
	}}, nil
}
