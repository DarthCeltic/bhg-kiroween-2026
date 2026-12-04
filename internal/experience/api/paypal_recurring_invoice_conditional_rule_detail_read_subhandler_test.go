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

func TestPayPalRecurringInvoiceConditionalRuleDetailReadReturnsOnlyExactSyntheticDetail(t *testing.T) {
	provider := &fakeRecurringConditionalRuleDetailAPIProvider{raw: apiConditionalRuleDetailFixture()}
	api := paypalRecurringInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalRecurringInvoiceConditionalRuleDetailReadService(provider)}
	response := recurringConditionalRuleDetailReadRequest(api, recurringConditionalRuleDetailReadBody(true, execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, execution.PayPalRecurringInvoiceConditionalRulesReadScopes()))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers=%#v", response.Header())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["state"] != "known" || result["synthetic_only"] != true || result["series_id"] != execution.PayPalRecurringInvoiceConditionalRulesSeriesID || result["conditional_rule_id"] != execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID {
		t.Fatalf("response identity=%#v", result)
	}
	encoded := response.Body.String()
	for _, private := range []string{"private-recipient@example.test", "private merchant memo", "replace", "delete", "/private"} {
		if strings.Contains(encoded, private) {
			t.Errorf("response leaked private/provider link field %q", private)
		}
	}
	if len(provider.queries) != 1 || provider.queries[0] != (execution.PayPalRecurringInvoiceConditionalRuleDetailProviderQuery{
		SeriesID:          execution.PayPalRecurringInvoiceConditionalRulesSeriesID,
		ConditionalRuleID: execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID,
	}) {
		t.Fatalf("provider queries=%#v; want exact fixed IDs", provider.queries)
	}
}

func TestPayPalRecurringInvoiceConditionalRuleDetailReadRejectsUnconfirmedWrongIDAndScope(t *testing.T) {
	scopes := execution.PayPalRecurringInvoiceConditionalRulesReadScopes()
	cases := []struct {
		name string
		body string
	}{
		{name: "missing exact confirmation", body: recurringConditionalRuleDetailReadBody(false, execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, scopes)},
		{name: "wrong ID", body: recurringConditionalRuleDetailReadBody(true, "CR-11FF-A725-27C6999C-A699-33CD614E75EC", scopes)},
		{name: "missing invoice read", body: recurringConditionalRuleDetailReadBody(true, execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, scopes[1:])},
		{name: "missing internal", body: recurringConditionalRuleDetailReadBody(true, execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, []string{scopes[0], scopes[2]})},
		{name: "missing legacy", body: recurringConditionalRuleDetailReadBody(true, execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, scopes[:2])},
		{name: "wrong scope", body: recurringConditionalRuleDetailReadBody(true, execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, []string{scopes[0], scopes[1], "https://uri.paypal.com/services/payouts"})},
		{name: "reordered scopes", body: recurringConditionalRuleDetailReadBody(true, execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, []string{scopes[2], scopes[0], scopes[1]})},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakeRecurringConditionalRuleDetailAPIProvider{raw: apiConditionalRuleDetailFixture()}
			api := paypalRecurringInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalRecurringInvoiceConditionalRuleDetailReadService(provider)}
			response := recurringConditionalRuleDetailReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called for invalid confirmation: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalRecurringInvoiceConditionalRuleDetailReadUsesStrictBodyAndMapsUnknown(t *testing.T) {
	provider := &fakeRecurringConditionalRuleDetailAPIProvider{raw: apiConditionalRuleDetailFixture()}
	api := paypalRecurringInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalRecurringInvoiceConditionalRuleDetailReadService(provider)}
	extraField := `{"confirm_synthetic_read":true,"conditional_rule_id":"CR-11FF-A725-27C6999C-A699-33CD614E75ED","acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/read","https://uri.paypal.com/services/invoicing/internal","https://uri.paypal.com/services/invoicing"],"series_id":"RI-PRIVATE"}`
	badBody := recurringConditionalRuleDetailReadRequest(api, extraField)
	if badBody.Code != http.StatusBadRequest {
		t.Fatalf("extra field status=%d body=%s", badBody.Code, badBody.Body.String())
	}
	wrongMethod := httptest.NewRecorder()
	api.read(wrongMethod, httptest.NewRequest(http.MethodGet, "/api/v1/execution/paypal/recurring-invoices/conditional-rules/detail/read", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status=%d", wrongMethod.Code)
	}
	if len(provider.queries) != 0 {
		t.Fatal("invalid request reached provider")
	}

	failing := &fakeRecurringConditionalRuleDetailAPIProvider{err: errors.New("private provider failure")}
	failingAPI := paypalRecurringInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalRecurringInvoiceConditionalRuleDetailReadService(failing)}
	failedRead := recurringConditionalRuleDetailReadRequest(failingAPI, recurringConditionalRuleDetailReadBody(true, execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, execution.PayPalRecurringInvoiceConditionalRulesReadScopes()))
	if failedRead.Code != http.StatusServiceUnavailable || !strings.Contains(failedRead.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(failedRead.Body.String(), "private provider failure") {
		t.Fatalf("failed read status/body=%d %s", failedRead.Code, failedRead.Body.String())
	}
}

func recurringConditionalRuleDetailReadRequest(api paypalRecurringInvoiceConditionalRuleDetailReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/conditional-rules/detail/read", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.read(response, request)
	return response
}

func recurringConditionalRuleDetailReadBody(confirm bool, ruleID string, scopes []string) string {
	body, _ := json.Marshal(paypalRecurringInvoiceConditionalRuleDetailReadRequest{
		ConfirmSyntheticRead: confirm, ConditionalRuleID: ruleID, AcknowledgeScopes: scopes,
	})
	return string(body)
}

func apiConditionalRuleDetailFixture() execution.PayPalRecurringInvoiceConditionalRuleRaw {
	return execution.PayPalRecurringInvoiceConditionalRuleRaw{
		ID: execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
		ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
		Links: []execution.PayPalRecurringInvoiceConditionalRuleRawLink{{Href: "/private", Rel: "replace", Method: "PUT"}, {Href: "/private", Rel: "delete", Method: "DELETE"}},
	}
}

type fakeRecurringConditionalRuleDetailAPIProvider struct {
	queries []execution.PayPalRecurringInvoiceConditionalRuleDetailProviderQuery
	raw     execution.PayPalRecurringInvoiceConditionalRuleRaw
	err     error
}

func (provider *fakeRecurringConditionalRuleDetailAPIProvider) GetRecurringInvoiceConditionalRule(_ context.Context, query execution.PayPalRecurringInvoiceConditionalRuleDetailProviderQuery) (execution.PayPalRecurringInvoiceConditionalRuleRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
