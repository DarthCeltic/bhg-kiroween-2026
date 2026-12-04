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

func TestPayPalPayoutItemsListReadReturnsBoundedRedactedSyntheticRows(t *testing.T) {
	provider := &fakePayPalPayoutItemsListAPIProvider{page: payoutItemsListAPIFixture()}
	api := paypalPayoutItemsListReadAPI{service: execution.NewPayPalPayoutItemsListReadService(provider)}
	response := payoutItemsListReadRequest(api, payoutItemsListReadBody(execution.PayPalPayoutItemsListBatchID, true, true))
	if response.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("list security headers = %#v, want no-store and nosniff", response.Header())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("json.Unmarshal(response) error = %v, want nil", err)
	}
	items, ok := result["items"].([]any)
	if !ok || result["synthetic_only"] != true || result["batch_id"] != execution.PayPalPayoutItemsListBatchID || len(items) != 3 {
		t.Fatalf("response identity/items = %#v, want exact batch and three bounded rows", result)
	}
	first, ok := items[0].(map[string]any)
	if !ok || first["status"] != "SUCCESS" || first["reference"] == "" || first["amount"].(map[string]any)["value"] != "42.50" {
		t.Fatalf("first payout item projection = %#v, want status, opaque reference, and amount", items[0])
	}
	encoded := response.Body.String()
	for _, private := range []string{
		"person1@example.test", "+15555550102", "synthetic-paypal-id-private", "Synthetic Recipient",
		"private-transaction", "private-activity", "private-sender", "private payout note", "private provider error",
		"example.test/private", "/cancel", "/self", "/details",
	} {
		if strings.Contains(encoded, private) {
			t.Errorf("list response leaked %q, want redacted item rows only", private)
		}
	}
	permission, ok := result["permission"].(map[string]any)
	if !ok || permission["exact_oauth_scope"] != execution.PayPalPayoutsReadScope || permission["provider_permission_state"] != "not_qualified" {
		t.Errorf("permission receipt = %#v, want exact unqualified payouts scope", result["permission"])
	}
	receipt, ok := result["receipt"].(map[string]any)
	if !ok || receipt["item_count"] != float64(3) || receipt["maximum_items"] != float64(execution.PayPalPayoutItemsListMaxItems) ||
		receipt["external_provider_contacted"] != false || receipt["provider_writes_attempted"] != false {
		t.Errorf("list receipt = %#v, want bounded local read with no external contact/write", result["receipt"])
	}
	wantQuery := execution.PayPalPayoutItemsProviderQuery{BatchID: execution.PayPalPayoutItemsListBatchID, MaximumItems: execution.PayPalPayoutItemsListMaxItems}
	if len(provider.queries) != 1 || provider.queries[0] != wantQuery {
		t.Fatalf("provider query = %#v, want exact batch and max-item bound %#v", provider.queries, wantQuery)
	}
}

func TestPayPalPayoutItemsListReadRequiresExactBatchConfirmationAndScopeAcknowledgement(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "wrong batch", body: payoutItemsListReadBody("SYNTHETIC-PAYOUT-BATCH-002", true, true)},
		{name: "missing confirmation", body: payoutItemsListReadBody(execution.PayPalPayoutItemsListBatchID, false, true)},
		{name: "missing scope acknowledgement", body: payoutItemsListReadBody(execution.PayPalPayoutItemsListBatchID, true, false)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPayoutItemsListAPIProvider{page: payoutItemsListAPIFixture()}
			api := paypalPayoutItemsListReadAPI{service: execution.NewPayPalPayoutItemsListReadService(provider)}
			response := payoutItemsListReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("list(%s) status = %d, want 400; body=%s", testCase.name, response.Code, response.Body.String())
			}
			if len(provider.queries) != 0 {
				t.Errorf("provider queries after %s = %#v, want none", testCase.name, provider.queries)
			}
		})
	}
}

func TestPayPalPayoutItemsListReadStrictBodyMethodAndErrorsReturnUnknown(t *testing.T) {
	provider := &fakePayPalPayoutItemsListAPIProvider{page: payoutItemsListAPIFixture()}
	api := paypalPayoutItemsListReadAPI{service: execution.NewPayPalPayoutItemsListReadService(provider)}
	extraField := `{"batch_id":"SYNTHETIC-PAYOUT-BATCH-001","confirm_read_only_list":true,"acknowledge_payout_scope":true,"page_size":15000}`
	badBody := payoutItemsListReadRequest(api, extraField)
	if badBody.Code != http.StatusBadRequest {
		t.Fatalf("strict body status = %d, want 400; body=%s", badBody.Code, badBody.Body.String())
	}
	wrongMethod := httptest.NewRecorder()
	api.list(wrongMethod, httptest.NewRequest(http.MethodGet, "/api/v1/execution/paypal/payouts/items/list", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", wrongMethod.Code)
	}
	if len(provider.queries) != 0 {
		t.Fatal("invalid request reached provider, want no call")
	}

	failing := &fakePayPalPayoutItemsListAPIProvider{err: errors.New("private synthetic failure")}
	failingAPI := paypalPayoutItemsListReadAPI{service: execution.NewPayPalPayoutItemsListReadService(failing)}
	failedRead := payoutItemsListReadRequest(failingAPI, payoutItemsListReadBody(execution.PayPalPayoutItemsListBatchID, true, true))
	if failedRead.Code != http.StatusServiceUnavailable || !strings.Contains(failedRead.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(failedRead.Body.String(), "private synthetic failure") {
		t.Fatalf("failed list status/body = %d %s, want opaque UNKNOWN 503", failedRead.Code, failedRead.Body.String())
	}

	malformed := payoutItemsListAPIFixture()
	malformed.Items[0].Amount.Value = "42 USD"
	malformedAPI := paypalPayoutItemsListReadAPI{service: execution.NewPayPalPayoutItemsListReadService(&fakePayPalPayoutItemsListAPIProvider{page: malformed})}
	malformedRead := payoutItemsListReadRequest(malformedAPI, payoutItemsListReadBody(execution.PayPalPayoutItemsListBatchID, true, true))
	if malformedRead.Code != http.StatusServiceUnavailable || !strings.Contains(malformedRead.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(malformedRead.Body.String(), "42 USD") {
		t.Fatalf("malformed list status/body = %d %s, want opaque UNKNOWN 503", malformedRead.Code, malformedRead.Body.String())
	}
}

func payoutItemsListReadRequest(api paypalPayoutItemsListReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/payouts/items/list", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.list(response, request)
	return response
}

func payoutItemsListReadBody(batchID string, confirm, acknowledgeScope bool) string {
	body, _ := json.Marshal(paypalPayoutItemsListRequest{
		BatchID: batchID, ConfirmReadOnlyList: confirm, AcknowledgePayoutScope: acknowledgeScope,
	})
	return string(body)
}

func payoutItemsListAPIFixture() execution.PayPalPayoutItemsProviderPage {
	return execution.PayPalPayoutItemsProviderPage{
		BatchID: execution.PayPalPayoutItemsListBatchID,
		Items: []execution.PayPalPayoutItemListRaw{
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-001", Status: "SUCCESS", Amount: execution.PayPalPayoutMoneyRaw{Currency: "USD", Value: "42.50"}, Fee: execution.PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.25"}, RecipientType: "EMAIL", RecipientWallet: "PAYPAL", Receiver: "person1@example.test", RecipientName: "Synthetic Recipient One", Note: "private payout note", ErrorMessage: "private provider error", Links: []string{"/cancel"}},
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-002", Status: "PENDING", Amount: execution.PayPalPayoutMoneyRaw{Currency: "USD", Value: "18.00"}, Fee: execution.PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.00"}, RecipientType: "PHONE", RecipientWallet: "PAYPAL", Receiver: "+15555550102", RecipientName: "Synthetic Recipient Two", TransactionID: "private-transaction-2", ActivityID: "private-activity-2", SenderItemID: "private-sender-item-2", Links: []string{"/self"}},
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-003", Status: "FAILED", Amount: execution.PayPalPayoutMoneyRaw{Currency: "USD", Value: "75.00"}, Fee: execution.PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.00"}, RecipientType: "PAYPAL_ID", RecipientWallet: "VENMO", Receiver: "synthetic-paypal-id-private", RecipientName: "Synthetic Recipient Three", Note: "private payout note three", ErrorMessage: "private provider error three", Links: []string{"/details"}},
		},
	}
}

type fakePayPalPayoutItemsListAPIProvider struct {
	queries []execution.PayPalPayoutItemsProviderQuery
	page    execution.PayPalPayoutItemsProviderPage
	err     error
}

func (provider *fakePayPalPayoutItemsListAPIProvider) ListPayoutItems(_ context.Context, query execution.PayPalPayoutItemsProviderQuery) (execution.PayPalPayoutItemsProviderPage, error) {
	provider.queries = append(provider.queries, query)
	return provider.page, provider.err
}
