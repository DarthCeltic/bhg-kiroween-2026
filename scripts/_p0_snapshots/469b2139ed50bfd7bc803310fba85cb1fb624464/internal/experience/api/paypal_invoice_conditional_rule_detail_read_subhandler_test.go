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

func TestPayPalInvoiceConditionalRuleDetailReadReturnsExactRedactedSyntheticResult(t *testing.T) {
	provider := &fakePayPalInvoiceConditionalRuleDetailAPIProvider{raw: invoiceConditionalRuleDetailAPIFixture()}
	api := paypalInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalInvoiceConditionalRuleDetailReadService(provider)}
	response := invoiceConditionalRuleDetailReadRequest(api, invoiceConditionalRuleDetailReadBody(true,
		execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID,
		execution.PayPalInvoiceConditionalRuleDetailReadRuleID,
		execution.PayPalInvoiceConditionalRuleDetailReadScopes()))
	if response.Code != http.StatusOK {
		t.Fatalf("read status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("read security headers = %#v, want no-store and nosniff", response.Header())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("json.Unmarshal(response) error = %v, want nil", err)
	}
	if result["state"] != "known" || result["synthetic_only"] != true ||
		result["invoice_id"] != execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID ||
		result["conditional_rule_id"] != execution.PayPalInvoiceConditionalRuleDetailReadRuleID {
		t.Fatalf("response identity = %#v, want exact known synthetic invoice/rule pair", result)
	}
	encoded := response.Body.String()
	for _, private := range []string{"private-recipient@example.test", "private merchant memo", "replace", "delete", "/private"} {
		if strings.Contains(encoded, private) {
			t.Errorf("response leaked provider field %q, want allowlisted rule projection only", private)
		}
	}
	wantQuery := execution.PayPalInvoiceConditionalRuleDetailProviderQuery{
		InvoiceID:         execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID,
		ConditionalRuleID: execution.PayPalInvoiceConditionalRuleDetailReadRuleID,
	}
	if len(provider.queries) != 1 || provider.queries[0] != wantQuery {
		t.Fatalf("provider queries = %#v, want one exact pair %#v", provider.queries, wantQuery)
	}
}

func TestPayPalInvoiceConditionalRuleDetailReadRejectsUnconfirmedWrongIDAndScopeBeforeProvider(t *testing.T) {
	scopes := execution.PayPalInvoiceConditionalRuleDetailReadScopes()
	cases := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: invoiceConditionalRuleDetailReadBody(false, execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID, execution.PayPalInvoiceConditionalRuleDetailReadRuleID, scopes)},
		{name: "wrong invoice ID", body: invoiceConditionalRuleDetailReadBody(true, "INV2-BHG1-SYN1-DEMO-0002", execution.PayPalInvoiceConditionalRuleDetailReadRuleID, scopes)},
		{name: "wrong rule ID", body: invoiceConditionalRuleDetailReadBody(true, execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID, "CR-11FF-A725-27C6999C-A699-33CD614E75EC", scopes)},
		{name: "missing scope", body: invoiceConditionalRuleDetailReadBody(true, execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID, execution.PayPalInvoiceConditionalRuleDetailReadRuleID, nil)},
		{name: "wrong scope", body: invoiceConditionalRuleDetailReadBody(true, execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID, execution.PayPalInvoiceConditionalRuleDetailReadRuleID, []string{"https://uri.paypal.com/services/payouts"})},
		{name: "missing scope", body: `{"confirm_synthetic_read":true,"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","conditional_rule_id":"CR-11FF-A725-27C6999C-A699-33CD614E75ED","acknowledge_documented_scopes":[]}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalInvoiceConditionalRuleDetailAPIProvider{raw: invoiceConditionalRuleDetailAPIFixture()}
			api := paypalInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalInvoiceConditionalRuleDetailReadService(provider)}
			response := invoiceConditionalRuleDetailReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("read(%s) status = %d, want 400; body=%s", testCase.name, response.Code, response.Body.String())
			}
			if len(provider.queries) != 0 {
				t.Errorf("provider queries after %s = %#v, want none", testCase.name, provider.queries)
			}
		})
	}
}

func TestPayPalInvoiceConditionalRuleDetailReadUsesStrictBodyMethodAndUnknownFailure(t *testing.T) {
	provider := &fakePayPalInvoiceConditionalRuleDetailAPIProvider{raw: invoiceConditionalRuleDetailAPIFixture()}
	api := paypalInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalInvoiceConditionalRuleDetailReadService(provider)}
	extraField := `{"confirm_synthetic_read":true,"invoice_id":"INV2-BHG1-SYN1-DEMO-0001","conditional_rule_id":"CR-11FF-A725-27C6999C-A699-33CD614E75ED","acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/read"],"provider_url":"https://api-m.paypal.com"}`
	badBody := invoiceConditionalRuleDetailReadRequest(api, extraField)
	if badBody.Code != http.StatusBadRequest {
		t.Fatalf("strict body status = %d, want 400; body=%s", badBody.Code, badBody.Body.String())
	}
	wrongMethod := httptest.NewRecorder()
	api.read(wrongMethod, httptest.NewRequest(http.MethodGet, "/api/v1/execution/paypal/invoices/conditional-rules/detail/read", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", wrongMethod.Code)
	}
	if len(provider.queries) != 0 {
		t.Fatal("invalid request reached provider; want zero calls")
	}

	failing := &fakePayPalInvoiceConditionalRuleDetailAPIProvider{err: errors.New("private synthetic failure")}
	failingAPI := paypalInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalInvoiceConditionalRuleDetailReadService(failing)}
	failedRead := invoiceConditionalRuleDetailReadRequest(failingAPI, invoiceConditionalRuleDetailReadBody(true,
		execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID,
		execution.PayPalInvoiceConditionalRuleDetailReadRuleID,
		execution.PayPalInvoiceConditionalRuleDetailReadScopes()))
	if failedRead.Code != http.StatusServiceUnavailable || !strings.Contains(failedRead.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(failedRead.Body.String(), "private synthetic failure") {
		t.Fatalf("failed read status/body = %d %s, want opaque UNKNOWN 503", failedRead.Code, failedRead.Body.String())
	}

	malformed := invoiceConditionalRuleDetailAPIFixture()
	malformed.Type = "UNSUPPORTED_RULE_TYPE"
	malformedAPI := paypalInvoiceConditionalRuleDetailReadAPI{service: execution.NewPayPalInvoiceConditionalRuleDetailReadService(&fakePayPalInvoiceConditionalRuleDetailAPIProvider{raw: malformed})}
	malformedRead := invoiceConditionalRuleDetailReadRequest(malformedAPI, invoiceConditionalRuleDetailReadBody(true,
		execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID,
		execution.PayPalInvoiceConditionalRuleDetailReadRuleID,
		execution.PayPalInvoiceConditionalRuleDetailReadScopes()))
	if malformedRead.Code != http.StatusServiceUnavailable || !strings.Contains(malformedRead.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(malformedRead.Body.String(), "UNSUPPORTED_RULE_TYPE") {
		t.Fatalf("malformed read status/body = %d %s, want opaque UNKNOWN 503", malformedRead.Code, malformedRead.Body.String())
	}
}

func invoiceConditionalRuleDetailReadRequest(api paypalInvoiceConditionalRuleDetailReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/invoices/conditional-rules/detail/read", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.read(response, request)
	return response
}

func invoiceConditionalRuleDetailReadBody(confirm bool, invoiceID, ruleID string, scopes []string) string {
	body, _ := json.Marshal(paypalInvoiceConditionalRuleDetailReadRequest{
		InvoiceID: invoiceID, ConditionalRuleID: ruleID, ConfirmSyntheticRead: confirm, AcknowledgeScopes: scopes,
	})
	return string(body)
}

func invoiceConditionalRuleDetailAPIFixture() execution.PayPalInvoiceConditionalRuleDetailRaw {
	return execution.PayPalInvoiceConditionalRuleDetailRaw{
		ConditionalRuleID: execution.PayPalInvoiceConditionalRuleDetailReadRuleID, Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
		ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
		Links: []execution.PayPalInvoiceConditionalRuleRawLink{{Href: "/private", Rel: "replace", Method: "PUT"}, {Href: "/private", Rel: "delete", Method: "DELETE"}},
	}
}

type fakePayPalInvoiceConditionalRuleDetailAPIProvider struct {
	queries []execution.PayPalInvoiceConditionalRuleDetailProviderQuery
	raw     execution.PayPalInvoiceConditionalRuleDetailRaw
	err     error
}

func (provider *fakePayPalInvoiceConditionalRuleDetailAPIProvider) GetInvoiceConditionalRule(_ context.Context, query execution.PayPalInvoiceConditionalRuleDetailProviderQuery) (execution.PayPalInvoiceConditionalRuleDetailRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
