package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalPayoutItemReadReturnsExactRedactedSyntheticDetail(t *testing.T) {
	provider := &fakePayPalPayoutItemAPIProvider{raw: payoutItemAPIFixture()}
	api := paypalPayoutItemReadAPI{service: execution.NewPayPalPayoutItemReadService(provider)}
	response := payoutItemReadRequest(api, payoutItemReadBody(execution.PayPalPayoutItemReadID, true, true))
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
	item, ok := result["item"].(map[string]any)
	if !ok || result["synthetic_only"] != true || item["payout_item_id"] != execution.PayPalPayoutItemReadID || item["transaction_status"] != "SUCCESS" {
		t.Fatalf("response item = %#v, want exact synthetic payout item and status", result)
	}
	if item["recipient_type"] != "EMAIL" || item["recipient_wallet"] != "PAYPAL" {
		t.Errorf("response recipient classification = %#v, want type/wallet only", item)
	}
	encoded := response.Body.String()
	for _, private := range []string{
		"private-recipient@example.test", "Synthetic Private Recipient", "private payout note", "private provider error",
		"private-sender-item-id", "SYNTHETIC-TRANSACTION-PRIVATE-001", "SYNTHETIC-ACTIVITY-PRIVATE-001",
		"synthetic-sender-batch-private", "developer.paypal.com/private", "/cancel", "/self",
	} {
		if strings.Contains(encoded, private) {
			t.Errorf("response leaked raw field %q, want allowlisted item projection only", private)
		}
	}
	permission, ok := result["permission"].(map[string]any)
	if !ok || permission["provider_permission_state"] != "not_qualified" || permission["exact_oauth_scope"] != execution.PayPalPayoutsReadScope {
		t.Errorf("permission receipt = %#v, want exact unqualified payout scope", result["permission"])
	}
	receipt, ok := result["receipt"].(map[string]any)
	if !ok || receipt["external_provider_contacted"] != false || receipt["provider_writes_attempted"] != false || receipt["provider"] != "deterministic_synthetic_fake" {
		t.Errorf("read receipt = %#v, want local fake with no provider contact/write", result["receipt"])
	}
	wantQuery := execution.PayPalPayoutItemProviderQuery{PayoutItemID: execution.PayPalPayoutItemReadID}
	if len(provider.queries) != 1 || provider.queries[0] != wantQuery {
		t.Fatalf("provider queries = %#v, want exact item query %#v", provider.queries, wantQuery)
	}
}

func TestPayPalPayoutItemReadRequiresExactIDConfirmationAndBroadScopeAcknowledgement(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "wrong item", body: payoutItemReadBody("SYNTHETIC-PAYOUT-ITEM-002", true, true)},
		{name: "missing confirmation", body: payoutItemReadBody(execution.PayPalPayoutItemReadID, false, true)},
		{name: "missing broad scope acknowledgement", body: payoutItemReadBody(execution.PayPalPayoutItemReadID, true, false)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPayoutItemAPIProvider{raw: payoutItemAPIFixture()}
			api := paypalPayoutItemReadAPI{service: execution.NewPayPalPayoutItemReadService(provider)}
			response := payoutItemReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("read(%s) status = %d, want 400; body=%s", testCase.name, response.Code, response.Body.String())
			}
			if len(provider.queries) != 0 {
				t.Errorf("provider queries after %s = %#v, want none", testCase.name, provider.queries)
			}
		})
	}
}

func TestPayPalPayoutItemReadStrictBodyMethodAndFailuresBecomeUnknown(t *testing.T) {
	provider := &fakePayPalPayoutItemAPIProvider{raw: payoutItemAPIFixture()}
	api := paypalPayoutItemReadAPI{service: execution.NewPayPalPayoutItemReadService(provider)}
	extraField := `{"payout_item_id":"SYNTHETIC-PAYOUT-ITEM-001","confirm_read_only_show":true,"acknowledge_payout_scope":true,"provider_url":"https://api-m.paypal.com"}`
	badBody := payoutItemReadRequest(api, extraField)
	if badBody.Code != http.StatusBadRequest {
		t.Fatalf("strict body status = %d, want 400; body=%s", badBody.Code, badBody.Body.String())
	}
	wrongMethod := httptest.NewRecorder()
	api.show(wrongMethod, httptest.NewRequest(http.MethodGet, "/api/v1/execution/paypal/payouts/item/show", nil))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", wrongMethod.Code)
	}
	if len(provider.queries) != 0 {
		t.Fatal("invalid request reached provider, want no call")
	}

	failing := &fakePayPalPayoutItemAPIProvider{err: errors.New("private synthetic provider failure")}
	failingAPI := paypalPayoutItemReadAPI{service: execution.NewPayPalPayoutItemReadService(failing)}
	failedRead := payoutItemReadRequest(failingAPI, payoutItemReadBody(execution.PayPalPayoutItemReadID, true, true))
	if failedRead.Code != http.StatusServiceUnavailable || !strings.Contains(failedRead.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(failedRead.Body.String(), "private synthetic provider failure") {
		t.Fatalf("failed read status/body = %d %s, want opaque UNKNOWN 503", failedRead.Code, failedRead.Body.String())
	}

	malformed := payoutItemAPIFixture()
	malformed.Amount.Value = "not-money"
	malformedAPI := paypalPayoutItemReadAPI{service: execution.NewPayPalPayoutItemReadService(&fakePayPalPayoutItemAPIProvider{raw: malformed})}
	malformedRead := payoutItemReadRequest(malformedAPI, payoutItemReadBody(execution.PayPalPayoutItemReadID, true, true))
	if malformedRead.Code != http.StatusServiceUnavailable || !strings.Contains(malformedRead.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(malformedRead.Body.String(), "not-money") {
		t.Fatalf("malformed read status/body = %d %s, want opaque UNKNOWN 503", malformedRead.Code, malformedRead.Body.String())
	}
}

func payoutItemReadRequest(api paypalPayoutItemReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/payouts/item/show", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.show(response, request)
	return response
}

func payoutItemReadBody(itemID string, confirm, acknowledgeScope bool) string {
	body, _ := json.Marshal(paypalPayoutItemShowRequest{
		PayoutItemID: itemID, ConfirmReadOnlyShow: confirm, AcknowledgePayoutScope: acknowledgeScope,
	})
	return string(body)
}

func payoutItemAPIFixture() execution.PayPalPayoutItemDetailRaw {
	return execution.PayPalPayoutItemDetailRaw{
		PayoutItemID: execution.PayPalPayoutItemReadID, TransactionID: "SYNTHETIC-TRANSACTION-PRIVATE-001", ActivityID: "SYNTHETIC-ACTIVITY-PRIVATE-001",
		TransactionStatus: "SUCCESS", PayoutItemFee: execution.PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.25"},
		PayoutBatchID: execution.PayPalPayoutBatchSyntheticID, SenderBatchID: "synthetic-sender-batch-private",
		Amount: execution.PayPalPayoutMoneyRaw{Currency: "USD", Value: "42.50"}, RecipientType: "EMAIL", RecipientWallet: "PAYPAL",
		TimeProcessed: time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC), Receiver: "private-recipient@example.test", SenderItemID: "private-sender-item-id",
		RecipientName: "Synthetic Private Recipient", Note: "private payout note", ErrorMessage: "private provider error",
		InformationLink: "https://developer.paypal.com/private", Links: []string{"/cancel", "/self"},
	}
}

type fakePayPalPayoutItemAPIProvider struct {
	queries []execution.PayPalPayoutItemProviderQuery
	raw     execution.PayPalPayoutItemDetailRaw
	err     error
}

func (provider *fakePayPalPayoutItemAPIProvider) ShowPayoutItem(_ context.Context, query execution.PayPalPayoutItemProviderQuery) (execution.PayPalPayoutItemDetailRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
