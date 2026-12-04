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

func TestPayPalRecurringInvoiceConditionalRulesReadReturnsFixedSyntheticRedactedRules(t *testing.T) {
	provider := &fakeRecurringConditionalRulesAPIProvider{}
	api := paypalRecurringInvoiceConditionalRulesReadAPI{service: execution.NewPayPalRecurringInvoiceConditionalRulesReadService(provider)}
	response := recurringConditionalRulesReadRequest(api, recurringConditionalRulesReadBody(true, execution.PayPalRecurringInvoiceConditionalRulesReadScopes()))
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
	if result["state"] != "known" || result["synthetic_only"] != true || result["series_id"] != execution.PayPalRecurringInvoiceConditionalRulesSeriesID {
		t.Fatalf("response = %#v", result)
	}
	encoded := response.Body.String()
	for _, private := range []string{"private-recipient@example.test", "private merchant memo", "api-m.sandbox.paypal.com/private", "CR-11FF-A725"} {
		if strings.Contains(encoded, private) {
			t.Errorf("response leaked raw or write-link data %q", private)
		}
	}
	if len(provider.queries) != 1 || provider.queries[0].SeriesID != execution.PayPalRecurringInvoiceConditionalRulesSeriesID {
		t.Fatalf("provider query = %#v; want the fixed synthetic series only", provider.queries)
	}
}

func TestPayPalRecurringInvoiceConditionalRulesReadRequiresAllThreeExactScopes(t *testing.T) {
	scopes := execution.PayPalRecurringInvoiceConditionalRulesReadScopes()
	cases := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: recurringConditionalRulesReadBody(false, scopes)},
		{name: "missing invoice read", body: recurringConditionalRulesReadBody(true, scopes[1:])},
		{name: "missing internal", body: recurringConditionalRulesReadBody(true, []string{scopes[0], scopes[2]})},
		{name: "missing legacy", body: recurringConditionalRulesReadBody(true, scopes[:2])},
		{name: "wrong scope", body: recurringConditionalRulesReadBody(true, []string{scopes[0], scopes[1], "https://uri.paypal.com/services/payouts"})},
		{name: "reordered scopes", body: recurringConditionalRulesReadBody(true, []string{scopes[2], scopes[0], scopes[1]})},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakeRecurringConditionalRulesAPIProvider{}
			api := paypalRecurringInvoiceConditionalRulesReadAPI{service: execution.NewPayPalRecurringInvoiceConditionalRulesReadService(provider)}
			response := recurringConditionalRulesReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called without exact acknowledgement: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalRecurringInvoiceConditionalRulesReadRejectsUnexpectedFieldsAndMethod(t *testing.T) {
	provider := &fakeRecurringConditionalRulesAPIProvider{}
	api := paypalRecurringInvoiceConditionalRulesReadAPI{service: execution.NewPayPalRecurringInvoiceConditionalRulesReadService(provider)}
	extra := `{"confirm_synthetic_read":true,"acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/read","https://uri.paypal.com/services/invoicing/internal","https://uri.paypal.com/services/invoicing"],"series_id":"RI-PRIVATE"}`
	response := recurringConditionalRulesReadRequest(api, extra)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unexpected field status = %d body=%s", response.Code, response.Body.String())
	}
	wrongMethod := httptest.NewRecorder()
	api.read(wrongMethod, httptest.NewRequest(http.MethodGet, "/api/v1/execution/paypal/recurring-invoices/conditional-rules/read", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d", wrongMethod.Code)
	}
	if len(provider.queries) != 0 {
		t.Fatalf("provider called for invalid request")
	}
}

func TestPayPalRecurringInvoiceConditionalRulesReadMapsProviderFailureToUnknown(t *testing.T) {
	provider := &fakeRecurringConditionalRulesAPIProvider{err: errors.New("private provider response")}
	api := paypalRecurringInvoiceConditionalRulesReadAPI{service: execution.NewPayPalRecurringInvoiceConditionalRulesReadService(provider)}
	response := recurringConditionalRulesReadRequest(api, recurringConditionalRulesReadBody(true, execution.PayPalRecurringInvoiceConditionalRulesReadScopes()))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"state":"UNKNOWN"`) {
		t.Fatalf("status/body = %d %s; want UNKNOWN", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "private provider response") {
		t.Fatal("provider error detail leaked")
	}
}

func recurringConditionalRulesReadRequest(api paypalRecurringInvoiceConditionalRulesReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/conditional-rules/read", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.read(response, request)
	return response
}

func recurringConditionalRulesReadBody(confirm bool, scopes []string) string {
	body, _ := json.Marshal(paypalRecurringInvoiceConditionalRulesReadRequest{ConfirmSyntheticRead: confirm, AcknowledgeScopes: scopes})
	return string(body)
}

type fakeRecurringConditionalRulesAPIProvider struct {
	queries []execution.PayPalRecurringInvoiceConditionalRulesProviderQuery
	err     error
}

func (provider *fakeRecurringConditionalRulesAPIProvider) ListRecurringInvoiceConditionalRules(_ context.Context, query execution.PayPalRecurringInvoiceConditionalRulesProviderQuery) (execution.PayPalRecurringInvoiceConditionalRulesProviderResult, error) {
	provider.queries = append(provider.queries, query)
	if provider.err != nil {
		return execution.PayPalRecurringInvoiceConditionalRulesProviderResult{}, provider.err
	}
	return execution.PayPalRecurringInvoiceConditionalRulesProviderResult{Rules: []execution.PayPalRecurringInvoiceConditionalRuleRaw{
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75ED", Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
			ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []execution.PayPalRecurringInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "update", Method: "PUT"}},
		},
	}}, nil
}
