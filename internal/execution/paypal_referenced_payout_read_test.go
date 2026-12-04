package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalReferencedPayoutReadUsesExactSyntheticFixtureAndRedacts(t *testing.T) {
	provider := &fakePayPalReferencedPayoutReadProvider{raw: syntheticReferencedPayoutFixture()}
	service := newPayPalReferencedPayoutReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 6, 13, 15, 0, 0, time.UTC) }
	result, err := service.Show(context.Background(), PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, validPayPalReferencedPayoutPermission())
	if err != nil {
		t.Fatalf("Show(exact synthetic item) error = %v, want nil", err)
	}
	if len(provider.queries) != 1 || provider.queries[0] != (paypalReferencedPayoutProviderQuery{PayoutItemID: PayPalReferencedPayoutItemID}) {
		t.Fatalf("provider queries = %#v, want one exact synthetic item lookup", provider.queries)
	}
	if !result.SyntheticOnly || result.Item.PayoutItemID != PayPalReferencedPayoutItemID || result.Item.Status != "COMPLETED" || result.Item.ReferenceType != "TRANSACTION_ID" {
		t.Fatalf("result identity/status/type = %#v, want exact synthetic completed item", result)
	}
	if result.Item.Amount != (PayPalPayoutAmountSummary{Currency: "USD", Value: "42.50"}) || result.Item.ReferenceFingerprint == "" {
		t.Errorf("allowlisted amount/reference projection = %#v, want USD 42.50 and a redacted reference fingerprint", result.Item)
	}
	if result.Item.TimeCreated == nil || result.Item.TimeLastUpdated == nil || result.Item.TimeLastUpdated.Before(*result.Item.TimeCreated) {
		t.Errorf("timestamps = %#v, want ordered creation/update times", result.Item)
	}
	if result.Permission.Operation != PayPalReferencedPayoutItemShowOperation || result.Permission.ProviderOperation != PayPalReferencedPayoutItemShowEndpoint ||
		result.Permission.ExactOAuthScope != PayPalReferencedPayoutItemReadScope || result.Permission.Access != "read_only" ||
		!result.Permission.OwnerConfirmed || result.Permission.ProviderPermissionState != "not_qualified" {
		t.Errorf("permission receipt = %#v, want exact per-read consent and unqualified provider permission", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Errorf("read receipt = %#v, want local synthetic read with no external contact/write", result.Receipt)
	}
	if len(result.Receipt.QuerySHA256) != 64 || len(result.Receipt.ResultSHA256) != 64 || len(result.Receipt.ReceiptSHA256) != 64 {
		t.Errorf("receipt digests = %#v, want SHA-256 digests", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(result) error = %v", err)
	}
	for _, private := range []string{
		"SYNTHETIC-CAPTURE-PRIVATE-001", "private-payout-transaction", "private-payee-destination", "private-payee-id",
		"synthetic-payee@example.test", "Synthetic Private Payee", "private note", "private provider error", "private diagnostic", "/release",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized response leaked private fixture field %q", private)
		}
	}
}

func TestSyntheticPayPalReferencedPayoutReadHasNoExternalProviderPath(t *testing.T) {
	service := NewSyntheticPayPalReferencedPayoutReadService()
	result, err := service.Show(context.Background(), PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, validPayPalReferencedPayoutPermission())
	if err != nil {
		t.Fatalf("Show(default local fixture) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.Receipt.Provider != "deterministic_synthetic_fake" || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Errorf("Show(default local fixture) receipt = %#v, want synthetic with no external contact/write", result.Receipt)
	}
}

func TestPayPalReferencedPayoutReadRequiresExactConsentAndFixedIDBeforeLookup(t *testing.T) {
	base := validPayPalReferencedPayoutPermission()
	cases := []struct {
		name       string
		query      PayPalReferencedPayoutReadQuery
		permission PayPalReferencedPayoutReadPermission
		want       error
	}{
		{name: "wrong operation", query: PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, permission: func() PayPalReferencedPayoutReadPermission {
			value := base
			value.Operation = "paypal.referenced_payouts.item.create"
			return value
		}(), want: ErrPayPalReferencedPayoutPermission},
		{name: "wrong scope", query: PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, permission: func() PayPalReferencedPayoutReadPermission {
			value := base
			value.ExactOAuthScope = PayPalPayoutsReadScope
			return value
		}(), want: ErrPayPalReferencedPayoutPermission},
		{name: "not read only", query: PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, permission: func() PayPalReferencedPayoutReadPermission { value := base; value.ReadOnly = false; return value }(), want: ErrPayPalReferencedPayoutPermission},
		{name: "missing owner confirmation", query: PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, permission: func() PayPalReferencedPayoutReadPermission { value := base; value.OwnerConfirmed = false; return value }(), want: ErrPayPalReferencedPayoutPermission},
		{name: "different synthetic item", query: PayPalReferencedPayoutReadQuery{PayoutItemID: "SYNTHETIC-REFERENCED-PAYOUT-ITEM-002"}, permission: base, want: ErrPayPalReferencedPayoutQuery},
		{name: "arbitrary item", query: PayPalReferencedPayoutReadQuery{PayoutItemID: "../../private"}, permission: base, want: ErrPayPalReferencedPayoutQuery},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalReferencedPayoutReadProvider{raw: syntheticReferencedPayoutFixture()}
			_, err := newPayPalReferencedPayoutReadService(provider).Show(context.Background(), testCase.query, testCase.permission)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("Show() error = %v, want %v", err, testCase.want)
			}
			if len(provider.queries) != 0 {
				t.Errorf("provider queries = %#v, want none on denied consent/query", provider.queries)
			}
		})
	}
}

func TestPayPalReferencedPayoutReadFailsClosedOnMalformedOrMismatchedData(t *testing.T) {
	cases := []struct {
		name string
		edit func(*paypalReferencedPayoutRaw)
	}{
		{name: "item identity mismatch", edit: func(raw *paypalReferencedPayoutRaw) { raw.PayoutItemID = "SYNTHETIC-REFERENCED-PAYOUT-ITEM-002" }},
		{name: "unknown status", edit: func(raw *paypalReferencedPayoutRaw) { raw.Status = "UNKNOWN" }},
		{name: "wrong reference type", edit: func(raw *paypalReferencedPayoutRaw) { raw.ReferenceType = "EMAIL" }},
		{name: "missing reference", edit: func(raw *paypalReferencedPayoutRaw) { raw.ReferenceID = "" }},
		{name: "malformed amount", edit: func(raw *paypalReferencedPayoutRaw) { raw.Amount.Value = "42 USD" }},
		{name: "malformed currency", edit: func(raw *paypalReferencedPayoutRaw) { raw.Amount.Currency = "US" }},
		{name: "invalid creation time", edit: func(raw *paypalReferencedPayoutRaw) { raw.TimeCreated = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC) }},
		{name: "updated before creation", edit: func(raw *paypalReferencedPayoutRaw) { raw.TimeLastUpdated = raw.TimeCreated.Add(-time.Second) }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			raw := syntheticReferencedPayoutFixture()
			testCase.edit(&raw)
			_, err := newPayPalReferencedPayoutReadService(&fakePayPalReferencedPayoutReadProvider{raw: raw}).Show(
				context.Background(), PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, validPayPalReferencedPayoutPermission(),
			)
			if !errors.Is(err, ErrPayPalReferencedPayoutResult) {
				t.Fatalf("Show() error = %v, want invalid-result error", err)
			}
		})
	}
}

func TestPayPalReferencedPayoutReadProviderFailureAndCancellationAreOpaque(t *testing.T) {
	provider := &fakePayPalReferencedPayoutReadProvider{err: errors.New("private provider response")}
	_, err := newPayPalReferencedPayoutReadService(provider).Show(context.Background(), PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, validPayPalReferencedPayoutPermission())
	if !errors.Is(err, ErrPayPalReferencedPayoutProvider) || strings.Contains(err.Error(), "private provider response") {
		t.Fatalf("Show(provider failure) error = %v, want opaque provider error", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	provider = &fakePayPalReferencedPayoutReadProvider{raw: syntheticReferencedPayoutFixture()}
	_, err = newPayPalReferencedPayoutReadService(provider).Show(cancelled, PayPalReferencedPayoutReadQuery{PayoutItemID: PayPalReferencedPayoutItemID}, validPayPalReferencedPayoutPermission())
	if !errors.Is(err, ErrPayPalReferencedPayoutProvider) || len(provider.queries) != 0 {
		t.Fatalf("Show(cancelled context) error/queries = %v/%#v, want fail before lookup", err, provider.queries)
	}
}

func TestPayPalReferencedPayoutReadQueryDigestBindsExactItemID(t *testing.T) {
	if payPalReferencedPayoutQueryDigest(PayPalReferencedPayoutItemID) == payPalReferencedPayoutQueryDigest("SYNTHETIC-REFERENCED-PAYOUT-ITEM-002") {
		t.Fatal("query digest did not bind the exact referenced-payout item ID")
	}
}

func validPayPalReferencedPayoutPermission() PayPalReferencedPayoutReadPermission {
	return PayPalReferencedPayoutReadPermission{
		Operation: PayPalReferencedPayoutItemShowOperation, ExactOAuthScope: PayPalReferencedPayoutItemReadScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
}

func syntheticReferencedPayoutFixture() paypalReferencedPayoutRaw {
	return paypalReferencedPayoutRaw{
		PayoutItemID: PayPalReferencedPayoutItemID, Status: "COMPLETED", ReferenceType: "TRANSACTION_ID",
		ReferenceID: "SYNTHETIC-CAPTURE-PRIVATE-001", Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "42.50"},
		PayoutTransaction: "private-payout-transaction", PayoutDestination: "private-payee-destination", PayeeID: "private-payee-id",
		PayeeEmail: "synthetic-payee@example.test", PayeeName: "Synthetic Private Payee", Note: "private note",
		ErrorMessage: "private provider error", ProcessingDetails: "private diagnostic", Links: []string{"/self", "/release"},
		TimeCreated: time.Date(2026, 11, 1, 14, 59, 0, 0, time.UTC), TimeLastUpdated: time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC),
	}
}

type fakePayPalReferencedPayoutReadProvider struct {
	queries []paypalReferencedPayoutProviderQuery
	raw     paypalReferencedPayoutRaw
	err     error
}

func (provider *fakePayPalReferencedPayoutReadProvider) ShowReferencedPayoutItem(_ context.Context, query paypalReferencedPayoutProviderQuery) (paypalReferencedPayoutRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
