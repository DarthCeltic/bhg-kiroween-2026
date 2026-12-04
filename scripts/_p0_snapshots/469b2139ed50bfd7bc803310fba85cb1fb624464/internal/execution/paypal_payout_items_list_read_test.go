package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalPayoutItemsListReadBindsExactBatchBoundsRowsAndRedacts(t *testing.T) {
	provider := &fakePayPalPayoutItemsListReadProvider{page: syntheticPayoutItemsListFixture()}
	service := NewPayPalPayoutItemsListReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 21, 30, 0, 0, time.UTC) }
	result, err := service.List(context.Background(), PayPalPayoutItemsListQuery{BatchID: PayPalPayoutItemsListBatchID}, validPayPalPayoutItemsListPermission())
	if err != nil {
		t.Fatalf("List(exact synthetic batch) error = %v, want nil", err)
	}
	wantQuery := PayPalPayoutItemsProviderQuery{BatchID: PayPalPayoutItemsListBatchID, MaximumItems: PayPalPayoutItemsListMaxItems}
	if len(provider.queries) != 1 || provider.queries[0] != wantQuery {
		t.Fatalf("provider queries = %#v, want one exact batch/bound query %#v", provider.queries, wantQuery)
	}
	if !result.SyntheticOnly || result.BatchID != PayPalPayoutItemsListBatchID || len(result.Items) != 3 {
		t.Fatalf("result identity/items = %#v, want exact synthetic batch with three rows", result)
	}
	if result.Items[0].Reference == "" || result.Items[0].Status != "SUCCESS" || result.Items[0].Amount.Value != "42.50" || result.Items[0].Fee.Value != "0.25" {
		t.Errorf("first projected row = %#v, want opaque reference, status, amount, and fee", result.Items[0])
	}
	if result.Items[1].Status != "PENDING" || result.Items[2].Status != "FAILED" || result.Items[2].RecipientWallet != "VENMO" {
		t.Errorf("projected statuses/wallet = %#v, want pending/failed rows and synthetic wallet classification", result.Items)
	}
	if result.Permission.ProviderPermissionState != "not_qualified" || result.Permission.ExactOAuthScope != PayPalPayoutsReadScope || result.Permission.Access != "read_only" {
		t.Errorf("permission receipt = %#v, want exact unqualified payout scope", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted || result.Receipt.ItemCount != len(result.Items) {
		t.Errorf("read receipt = %#v, want bounded local read with no external contact/write", result.Receipt)
	}
	if len(result.Receipt.QuerySHA256) != 64 || len(result.Receipt.ResultSHA256) != 64 || len(result.Receipt.ReceiptSHA256) != 64 {
		t.Errorf("receipt digests = %#v, want three SHA-256 values", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(result) error = %v, want nil", err)
	}
	for _, private := range []string{
		"person1@example.test", "+15555550102", "synthetic-paypal-id-private", "Synthetic Recipient",
		"private-transaction", "private-activity", "private-sender", "private payout note", "private provider error",
		"example.test/private", "/cancel", "/self", "/details", "SYNTHETIC-PAYOUT-ITEM-001",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized list result leaked %q, want opaque references and allowlisted fields only", private)
		}
	}
}

func TestPayPalPayoutItemsListReadRequiresExactConsentAndBatchBeforeProvider(t *testing.T) {
	base := validPayPalPayoutItemsListPermission()
	cases := []struct {
		name       string
		query      PayPalPayoutItemsListQuery
		permission PayPalPayoutItemsListPermission
		want       error
	}{
		{name: "wrong operation", query: PayPalPayoutItemsListQuery{BatchID: PayPalPayoutItemsListBatchID}, permission: func() PayPalPayoutItemsListPermission {
			value := base
			value.Operation = "paypal.payouts.batch.create"
			return value
		}(), want: ErrPayPalPayoutItemsListPermission},
		{name: "wrong scope", query: PayPalPayoutItemsListQuery{BatchID: PayPalPayoutItemsListBatchID}, permission: func() PayPalPayoutItemsListPermission {
			value := base
			value.ExactOAuthScope = "https://uri.paypal.com/services/payouts/read"
			return value
		}(), want: ErrPayPalPayoutItemsListPermission},
		{name: "not read only", query: PayPalPayoutItemsListQuery{BatchID: PayPalPayoutItemsListBatchID}, permission: func() PayPalPayoutItemsListPermission { value := base; value.ReadOnly = false; return value }(), want: ErrPayPalPayoutItemsListPermission},
		{name: "not owner confirmed", query: PayPalPayoutItemsListQuery{BatchID: PayPalPayoutItemsListBatchID}, permission: func() PayPalPayoutItemsListPermission { value := base; value.OwnerConfirmed = false; return value }(), want: ErrPayPalPayoutItemsListPermission},
		{name: "wrong batch", query: PayPalPayoutItemsListQuery{BatchID: "SYNTHETIC-PAYOUT-BATCH-002"}, permission: base, want: ErrPayPalPayoutItemsListQuery},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPayoutItemsListReadProvider{page: syntheticPayoutItemsListFixture()}
			_, err := NewPayPalPayoutItemsListReadService(provider).List(context.Background(), testCase.query, testCase.permission)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("List(%s) error = %v, want %v", testCase.name, err, testCase.want)
			}
			if len(provider.queries) != 0 {
				t.Errorf("provider queries after %s = %#v, want none", testCase.name, provider.queries)
			}
		})
	}
}

func TestPayPalPayoutItemsListReadFailsClosedOnMalformedOrConflictingRows(t *testing.T) {
	cases := []struct {
		name string
		edit func(*PayPalPayoutItemsProviderPage)
	}{
		{name: "wrong batch", edit: func(page *PayPalPayoutItemsProviderPage) { page.BatchID = "SYNTHETIC-PAYOUT-BATCH-002" }},
		{name: "too many items", edit: func(page *PayPalPayoutItemsProviderPage) {
			page.Items = append(page.Items, page.Items...)
			page.Items = append(page.Items, page.Items...)
			page.Items = append(page.Items, page.Items...)
			page.Items = page.Items[:PayPalPayoutItemsListMaxItems+1]
		}},
		{name: "duplicate ID", edit: func(page *PayPalPayoutItemsProviderPage) { page.Items[1].ItemID = page.Items[0].ItemID }},
		{name: "invalid item ID", edit: func(page *PayPalPayoutItemsProviderPage) { page.Items[0].ItemID = "private-id" }},
		{name: "unsupported status", edit: func(page *PayPalPayoutItemsProviderPage) { page.Items[0].Status = "UNKNOWN" }},
		{name: "malformed amount", edit: func(page *PayPalPayoutItemsProviderPage) { page.Items[0].Amount.Value = "42 USD" }},
		{name: "unsupported recipient type", edit: func(page *PayPalPayoutItemsProviderPage) { page.Items[0].RecipientType = "UNKNOWN" }},
		{name: "unsupported wallet", edit: func(page *PayPalPayoutItemsProviderPage) { page.Items[0].RecipientWallet = "UNKNOWN" }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			page := syntheticPayoutItemsListFixture()
			testCase.edit(&page)
			_, err := NewPayPalPayoutItemsListReadService(&fakePayPalPayoutItemsListReadProvider{page: page}).List(context.Background(), PayPalPayoutItemsListQuery{BatchID: PayPalPayoutItemsListBatchID}, validPayPalPayoutItemsListPermission())
			if !errors.Is(err, ErrPayPalPayoutItemsListResult) {
				t.Fatalf("List(%s) error = %v, want result-validation error", testCase.name, err)
			}
		})
	}
}

func TestPayPalPayoutItemsListReadProviderFailureAndCancellationAreOpaque(t *testing.T) {
	provider := &fakePayPalPayoutItemsListReadProvider{err: errors.New("private provider details")}
	_, err := NewPayPalPayoutItemsListReadService(provider).List(context.Background(), PayPalPayoutItemsListQuery{BatchID: PayPalPayoutItemsListBatchID}, validPayPalPayoutItemsListPermission())
	if !errors.Is(err, ErrPayPalPayoutItemsListProvider) || strings.Contains(err.Error(), "private provider details") {
		t.Fatalf("List(provider failure) error = %v, want opaque provider error", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	provider = &fakePayPalPayoutItemsListReadProvider{page: syntheticPayoutItemsListFixture()}
	_, err = NewPayPalPayoutItemsListReadService(provider).List(cancelled, PayPalPayoutItemsListQuery{BatchID: PayPalPayoutItemsListBatchID}, validPayPalPayoutItemsListPermission())
	if !errors.Is(err, ErrPayPalPayoutItemsListProvider) {
		t.Fatalf("List(cancelled context) error = %v, want provider error", err)
	}
	if len(provider.queries) != 0 {
		t.Errorf("provider queries after cancellation = %#v, want none", provider.queries)
	}
}

func TestPayPalPayoutItemsListQueryDigestBindsBatchAndBound(t *testing.T) {
	base := payPalPayoutItemsListQueryDigest(PayPalPayoutItemsListBatchID)
	if base == payPalPayoutItemsListQueryDigest("SYNTHETIC-PAYOUT-BATCH-002") {
		t.Fatal("query digest did not bind batch ID")
	}
	if PayPalPayoutItemsListMaxItems != 10 {
		t.Errorf("PayPalPayoutItemsListMaxItems = %d, want fixed bound 10", PayPalPayoutItemsListMaxItems)
	}
}

func validPayPalPayoutItemsListPermission() PayPalPayoutItemsListPermission {
	return PayPalPayoutItemsListPermission{Operation: PayPalPayoutItemsListOperation, ExactOAuthScope: PayPalPayoutsReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func syntheticPayoutItemsListFixture() PayPalPayoutItemsProviderPage {
	return PayPalPayoutItemsProviderPage{
		BatchID: PayPalPayoutItemsListBatchID,
		Items: []PayPalPayoutItemListRaw{
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-001", Status: "SUCCESS", Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "42.50"}, Fee: PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.25"}, RecipientType: "EMAIL", RecipientWallet: "PAYPAL", TimeProcessed: time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC), TransactionID: "private-transaction-1", ActivityID: "private-activity-1", Receiver: "person1@example.test", RecipientName: "Synthetic Recipient One", Note: "private payout note one", ErrorMessage: "private provider error one", Links: []string{"/cancel"}},
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-002", Status: "PENDING", Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "18.00"}, Fee: PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.00"}, RecipientType: "PHONE", RecipientWallet: "PAYPAL", Receiver: "+15555550102", RecipientName: "Synthetic Recipient Two", Note: "private payout note two", ErrorMessage: "private provider error two", Links: []string{"/self"}},
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-003", Status: "FAILED", Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "75.00"}, Fee: PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.00"}, RecipientType: "PAYPAL_ID", RecipientWallet: "VENMO", Receiver: "synthetic-paypal-id-private", RecipientName: "Synthetic Recipient Three", Note: "private payout note three", ErrorMessage: "private provider error three", Links: []string{"/details"}},
		},
	}
}

type fakePayPalPayoutItemsListReadProvider struct {
	queries []PayPalPayoutItemsProviderQuery
	page    PayPalPayoutItemsProviderPage
	err     error
}

func (provider *fakePayPalPayoutItemsListReadProvider) ListPayoutItems(_ context.Context, query PayPalPayoutItemsProviderQuery) (PayPalPayoutItemsProviderPage, error) {
	provider.queries = append(provider.queries, query)
	return provider.page, provider.err
}
