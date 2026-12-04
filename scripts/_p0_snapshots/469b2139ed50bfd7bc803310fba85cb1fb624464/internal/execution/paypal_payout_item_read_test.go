package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalPayoutItemReadBindsExactSyntheticIDAndRedacts(t *testing.T) {
	provider := &fakePayPalPayoutItemReadProvider{raw: syntheticPayoutItemReadFixture()}
	service := NewPayPalPayoutItemReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 21, 30, 0, 0, time.UTC) }
	result, err := service.Show(context.Background(), PayPalPayoutItemReadQuery{PayoutItemID: PayPalPayoutItemReadID}, validPayPalPayoutItemReadPermission())
	if err != nil {
		t.Fatalf("Show(exact synthetic item) error = %v, want nil", err)
	}
	wantQuery := PayPalPayoutItemProviderQuery{PayoutItemID: PayPalPayoutItemReadID}
	if len(provider.queries) != 1 || provider.queries[0] != wantQuery {
		t.Fatalf("provider queries = %#v, want one exact item query %#v", provider.queries, wantQuery)
	}
	if !result.SyntheticOnly || result.Item.PayoutItemID != PayPalPayoutItemReadID || result.Item.TransactionStatus != "SUCCESS" {
		t.Fatalf("result identity/status = %#v, want exact synthetic success detail", result)
	}
	if result.Item.Amount != (PayPalPayoutAmountSummary{Currency: "USD", Value: "42.50"}) || result.Item.Fee != (PayPalPayoutAmountSummary{Currency: "USD", Value: "0.25"}) {
		t.Errorf("result amount/fee = %#v/%#v, want USD 42.50 / USD 0.25", result.Item.Amount, result.Item.Fee)
	}
	if result.Item.RecipientType != "EMAIL" || result.Item.RecipientWallet != "PAYPAL" || result.Item.TimeProcessed == nil {
		t.Errorf("result allowlisted details = %#v, want recipient type/wallet and processed time only", result.Item)
	}
	if result.Permission.ProviderPermissionState != "not_qualified" || result.Permission.Access != "read_only" || result.Permission.ExactOAuthScope != PayPalPayoutsReadScope {
		t.Errorf("permission receipt = %#v, want exact unqualified payout scope", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Errorf("read receipt = %#v, want local fake with no external contact/write", result.Receipt)
	}
	if len(result.Receipt.QuerySHA256) != 64 || len(result.Receipt.ResultSHA256) != 64 || len(result.Receipt.ReceiptSHA256) != 64 {
		t.Errorf("receipt digests = %#v, want three SHA-256 values", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(result) error = %v, want nil", err)
	}
	for _, private := range []string{
		"private-recipient@example.test", "Synthetic Private Recipient", "private payout note", "private provider error",
		"private-sender-item-id", "SYNTHETIC-TRANSACTION-PRIVATE-001", "SYNTHETIC-ACTIVITY-PRIVATE-001",
		"synthetic-sender-batch-private", "developer.paypal.com/private", "/cancel", "/self",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized Show result leaked %q, want allowlisted payout-item projection only", private)
		}
	}
}

func TestPayPalPayoutItemReadRequiresExactConsentAndQueryBeforeProvider(t *testing.T) {
	base := validPayPalPayoutItemReadPermission()
	cases := []struct {
		name       string
		query      PayPalPayoutItemReadQuery
		permission PayPalPayoutItemReadPermission
	}{
		{name: "wrong operation", query: PayPalPayoutItemReadQuery{PayoutItemID: PayPalPayoutItemReadID}, permission: func() PayPalPayoutItemReadPermission {
			value := base
			value.Operation = "paypal.payouts.item.cancel"
			return value
		}()},
		{name: "wrong scope", query: PayPalPayoutItemReadQuery{PayoutItemID: PayPalPayoutItemReadID}, permission: func() PayPalPayoutItemReadPermission {
			value := base
			value.ExactOAuthScope = "https://uri.paypal.com/services/payments/refund"
			return value
		}()},
		{name: "not read only", query: PayPalPayoutItemReadQuery{PayoutItemID: PayPalPayoutItemReadID}, permission: func() PayPalPayoutItemReadPermission { value := base; value.ReadOnly = false; return value }()},
		{name: "not owner confirmed", query: PayPalPayoutItemReadQuery{PayoutItemID: PayPalPayoutItemReadID}, permission: func() PayPalPayoutItemReadPermission { value := base; value.OwnerConfirmed = false; return value }()},
		{name: "wrong item", query: PayPalPayoutItemReadQuery{PayoutItemID: "SYNTHETIC-PAYOUT-ITEM-002"}, permission: base},
		{name: "invalid item", query: PayPalPayoutItemReadQuery{PayoutItemID: "../../private"}, permission: base},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalPayoutItemReadProvider{raw: syntheticPayoutItemReadFixture()}
			_, err := NewPayPalPayoutItemReadService(provider).Show(context.Background(), testCase.query, testCase.permission)
			want := ErrPayPalPayoutItemPermission
			if testCase.name == "wrong item" || testCase.name == "invalid item" {
				want = ErrPayPalPayoutItemQuery
			}
			if !errors.Is(err, want) {
				t.Fatalf("Show(%s) error = %v, want %v", testCase.name, err, want)
			}
			if len(provider.queries) != 0 {
				t.Errorf("provider queries after %s = %#v, want none", testCase.name, provider.queries)
			}
		})
	}
}

func TestPayPalPayoutItemReadFailsClosedOnMismatchedOrMalformedProviderData(t *testing.T) {
	cases := []struct {
		name string
		edit func(*PayPalPayoutItemDetailRaw)
	}{
		{name: "response ID mismatch", edit: func(raw *PayPalPayoutItemDetailRaw) { raw.PayoutItemID = "SYNTHETIC-PAYOUT-ITEM-002" }},
		{name: "unsupported status", edit: func(raw *PayPalPayoutItemDetailRaw) { raw.TransactionStatus = "UNKNOWN_STATUS" }},
		{name: "malformed amount", edit: func(raw *PayPalPayoutItemDetailRaw) { raw.Amount.Value = "42 USD" }},
		{name: "malformed fee", edit: func(raw *PayPalPayoutItemDetailRaw) { raw.PayoutItemFee.Currency = "US" }},
		{name: "unsupported recipient type", edit: func(raw *PayPalPayoutItemDetailRaw) { raw.RecipientType = "UNKNOWN" }},
		{name: "unsupported wallet", edit: func(raw *PayPalPayoutItemDetailRaw) { raw.RecipientWallet = "UNKNOWN" }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			raw := syntheticPayoutItemReadFixture()
			testCase.edit(&raw)
			_, err := NewPayPalPayoutItemReadService(&fakePayPalPayoutItemReadProvider{raw: raw}).Show(context.Background(), PayPalPayoutItemReadQuery{PayoutItemID: PayPalPayoutItemReadID}, validPayPalPayoutItemReadPermission())
			if !errors.Is(err, ErrPayPalPayoutItemResult) {
				t.Fatalf("Show(%s) error = %v, want result-validation error", testCase.name, err)
			}
		})
	}
}

func TestPayPalPayoutItemReadProviderFailureAndCancellationDoNotLeak(t *testing.T) {
	provider := &fakePayPalPayoutItemReadProvider{err: errors.New("private provider detail")}
	_, err := NewPayPalPayoutItemReadService(provider).Show(context.Background(), PayPalPayoutItemReadQuery{PayoutItemID: PayPalPayoutItemReadID}, validPayPalPayoutItemReadPermission())
	if !errors.Is(err, ErrPayPalPayoutItemProvider) || strings.Contains(err.Error(), "private provider detail") {
		t.Fatalf("Show(provider failure) error = %v, want opaque provider error", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	provider = &fakePayPalPayoutItemReadProvider{raw: syntheticPayoutItemReadFixture()}
	_, err = NewPayPalPayoutItemReadService(provider).Show(cancelled, PayPalPayoutItemReadQuery{PayoutItemID: PayPalPayoutItemReadID}, validPayPalPayoutItemReadPermission())
	if !errors.Is(err, ErrPayPalPayoutItemProvider) {
		t.Fatalf("Show(cancelled context) error = %v, want provider error", err)
	}
	if len(provider.queries) != 0 {
		t.Errorf("provider queries after cancellation = %#v, want none", provider.queries)
	}
}

func TestPayPalPayoutItemReadQueryDigestBindsExactItemID(t *testing.T) {
	base := payPalPayoutItemQueryDigest(PayPalPayoutItemReadID)
	if base == payPalPayoutItemQueryDigest("SYNTHETIC-PAYOUT-ITEM-002") {
		t.Fatal("query digest did not bind payout-item ID")
	}
}

func validPayPalPayoutItemReadPermission() PayPalPayoutItemReadPermission {
	return PayPalPayoutItemReadPermission{
		Operation: PayPalPayoutItemShowOperation, ExactOAuthScope: PayPalPayoutsReadScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
}

func syntheticPayoutItemReadFixture() PayPalPayoutItemDetailRaw {
	return PayPalPayoutItemDetailRaw{
		PayoutItemID: PayPalPayoutItemReadID, TransactionID: "SYNTHETIC-TRANSACTION-PRIVATE-001", ActivityID: "SYNTHETIC-ACTIVITY-PRIVATE-001",
		TransactionStatus: "SUCCESS", PayoutItemFee: PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.25"},
		PayoutBatchID: PayPalPayoutBatchSyntheticID, SenderBatchID: "synthetic-sender-batch-private",
		Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "42.50"}, RecipientType: "EMAIL", RecipientWallet: "PAYPAL", Purpose: "AWARDS",
		TimeProcessed: time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC), Receiver: "private-recipient@example.test", SenderItemID: "private-sender-item-id",
		RecipientName: "Synthetic Private Recipient", Note: "private payout note", ErrorMessage: "private provider error",
		InformationLink: "https://developer.paypal.com/private", Links: []string{"/cancel", "/self"},
	}
}

type fakePayPalPayoutItemReadProvider struct {
	queries []PayPalPayoutItemProviderQuery
	raw     PayPalPayoutItemDetailRaw
	err     error
}

func (provider *fakePayPalPayoutItemReadProvider) ShowPayoutItem(_ context.Context, query PayPalPayoutItemProviderQuery) (PayPalPayoutItemDetailRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
