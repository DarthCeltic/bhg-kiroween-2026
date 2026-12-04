package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalInvoiceConditionalRuleDetailReadBindsExactSyntheticPairAndRedacts(t *testing.T) {
	provider := &fakePayPalInvoiceConditionalRuleDetailReadProvider{raw: syntheticInvoiceConditionalRuleDetailFixture()}
	service := NewPayPalInvoiceConditionalRuleDetailReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 21, 30, 0, 0, time.UTC) }

	result, err := service.Read(context.Background(), validPayPalInvoiceConditionalRuleDetailReadPermission())
	if err != nil {
		t.Fatalf("Read(exact synthetic pair) error = %v, want nil", err)
	}
	wantQuery := PayPalInvoiceConditionalRuleDetailProviderQuery{
		InvoiceID: PayPalInvoiceConditionalRuleDetailReadInvoiceID, ConditionalRuleID: PayPalInvoiceConditionalRuleDetailReadRuleID,
	}
	if len(provider.queries) != 1 || provider.queries[0] != wantQuery {
		t.Fatalf("provider queries = %#v, want one exact invoice/rule pair %#v", provider.queries, wantQuery)
	}
	if result.State != "known" || !result.SyntheticOnly || result.InvoiceID != wantQuery.InvoiceID || result.ConditionalRuleID != wantQuery.ConditionalRuleID {
		t.Fatalf("result identity/state = %#v, want known exact synthetic invoice/rule", result)
	}
	if result.Rule.Type != "EARLY_PAYMENT_DISCOUNT" || result.Rule.ValueType != "PERCENT" || result.Rule.Value != "5" || result.Rule.Reference == "" {
		t.Errorf("redacted rule = %#v, want the exact discount terms with a reference", result.Rule)
	}
	if result.Permission.ProviderPermissionState != "not_qualified" || result.Permission.Access != "read_only" ||
		!equalPayPalInvoiceConditionalRulesScopes(result.Permission.DocumentedOAuthScopes, PayPalInvoiceConditionalRuleDetailReadScopes()) {
		t.Errorf("permission receipt = %#v, want exact invoice-read scope and unqualified provider permission", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Errorf("operation receipt = %#v, want synthetic read only with no external contact/write", result.Receipt)
	}
	if len(result.Receipt.QuerySHA256) != 64 || len(result.Receipt.ResultSHA256) != 64 || len(result.Receipt.ReceiptSHA256) != 64 {
		t.Errorf("receipt digest fields = %#v, want three SHA-256 digests", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(result) error = %v, want nil", err)
	}
	for _, private := range []string{"private-recipient@example.test", "private merchant memo", "replace", "delete", "/private"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized Read result leaked %q; want only the allowlisted redacted projection", private)
		}
	}
}

func TestPayPalInvoiceConditionalRuleDetailReadRequiresExactConsentBeforeProvider(t *testing.T) {
	base := validPayPalInvoiceConditionalRuleDetailReadPermission()
	cases := []struct {
		name       string
		permission PayPalInvoiceConditionalRuleDetailReadPermission
	}{
		{name: "wrong operation", permission: func() PayPalInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.Operation = "paypal.invoice.conditional_rule.detail.update"
			return value
		}()},
		{name: "wrong invoice", permission: func() PayPalInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.InvoiceID = "INV2-BHG1-SYN1-DEMO-0002"
			return value
		}()},
		{name: "wrong rule", permission: func() PayPalInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.ConditionalRuleID = "CR-11FF-A725-27C6999C-A699-33CD614E75EC"
			return value
		}()},
		{name: "missing scope", permission: func() PayPalInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.DocumentedScopes = nil
			return value
		}()},
		{name: "wrong scope", permission: func() PayPalInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.DocumentedScopes[0] = "https://uri.paypal.com/services/payouts"
			return value
		}()},
		{name: "not read only", permission: func() PayPalInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.ReadOnly = false
			return value
		}()},
		{name: "not owner confirmed", permission: func() PayPalInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.OwnerConfirmed = false
			return value
		}()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalInvoiceConditionalRuleDetailReadProvider{raw: syntheticInvoiceConditionalRuleDetailFixture()}
			_, err := NewPayPalInvoiceConditionalRuleDetailReadService(provider).Read(context.Background(), testCase.permission)
			if !errors.Is(err, ErrPayPalInvoiceConditionalRuleDetailPermission) {
				t.Fatalf("Read(%s) error = %v, want permission error", testCase.name, err)
			}
			if len(provider.queries) != 0 {
				t.Errorf("provider queries after %s = %#v, want none", testCase.name, provider.queries)
			}
		})
	}
}

func TestPayPalInvoiceConditionalRuleDetailReadFailsClosedOnMismatchMalformedFailureAndCancellation(t *testing.T) {
	cases := []struct {
		name     string
		provider *fakePayPalInvoiceConditionalRuleDetailReadProvider
		want     error
	}{
		{name: "response rule mismatch", provider: &fakePayPalInvoiceConditionalRuleDetailReadProvider{raw: func() PayPalInvoiceConditionalRuleDetailRaw {
			raw := syntheticInvoiceConditionalRuleDetailFixture()
			raw.ConditionalRuleID = "CR-11FF-A725-27C6999C-A699-33CD614E75EC"
			return raw
		}()}, want: ErrPayPalInvoiceConditionalRuleDetailResult},
		{name: "malformed value", provider: &fakePayPalInvoiceConditionalRuleDetailReadProvider{raw: func() PayPalInvoiceConditionalRuleDetailRaw {
			raw := syntheticInvoiceConditionalRuleDetailFixture()
			raw.Value = "5%"
			return raw
		}()}, want: ErrPayPalInvoiceConditionalRuleDetailResult},
		{name: "unsupported rule type", provider: &fakePayPalInvoiceConditionalRuleDetailReadProvider{raw: func() PayPalInvoiceConditionalRuleDetailRaw {
			raw := syntheticInvoiceConditionalRuleDetailFixture()
			raw.Type = "LATE_PAYMENT_SURCHARGE"
			return raw
		}()}, want: ErrPayPalInvoiceConditionalRuleDetailResult},
		{name: "provider failure", provider: &fakePayPalInvoiceConditionalRuleDetailReadProvider{err: errors.New("private synthetic failure")}, want: ErrPayPalInvoiceConditionalRuleDetailProvider},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewPayPalInvoiceConditionalRuleDetailReadService(testCase.provider).Read(context.Background(), validPayPalInvoiceConditionalRuleDetailReadPermission())
			if !errors.Is(err, testCase.want) {
				t.Fatalf("Read(%s) error = %v, want %v", testCase.name, err, testCase.want)
			}
		})
	}

	provider := &fakePayPalInvoiceConditionalRuleDetailReadProvider{raw: syntheticInvoiceConditionalRuleDetailFixture()}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewPayPalInvoiceConditionalRuleDetailReadService(provider).Read(cancelled, validPayPalInvoiceConditionalRuleDetailReadPermission())
	if !errors.Is(err, ErrPayPalInvoiceConditionalRuleDetailProvider) {
		t.Fatalf("Read(cancelled context) error = %v, want provider-unavailable error", err)
	}
	if len(provider.queries) != 0 {
		t.Errorf("provider queries after cancellation = %#v, want none", provider.queries)
	}
}

func TestPayPalInvoiceConditionalRuleDetailQueryDigestBindsBothIDs(t *testing.T) {
	base := payPalInvoiceConditionalRuleDetailQueryDigest(PayPalInvoiceConditionalRuleDetailReadInvoiceID, PayPalInvoiceConditionalRuleDetailReadRuleID)
	if base == payPalInvoiceConditionalRuleDetailQueryDigest("INV2-BHG1-SYN1-DEMO-0002", PayPalInvoiceConditionalRuleDetailReadRuleID) {
		t.Fatal("query digest did not bind invoice ID")
	}
	if base == payPalInvoiceConditionalRuleDetailQueryDigest(PayPalInvoiceConditionalRuleDetailReadInvoiceID, "CR-11FF-A725-27C6999C-A699-33CD614E75EC") {
		t.Fatal("query digest did not bind conditional-rule ID")
	}
}

func validPayPalInvoiceConditionalRuleDetailReadPermission() PayPalInvoiceConditionalRuleDetailReadPermission {
	return PayPalInvoiceConditionalRuleDetailReadPermission{
		Operation: PayPalInvoiceConditionalRuleDetailReadOperation, InvoiceID: PayPalInvoiceConditionalRuleDetailReadInvoiceID,
		ConditionalRuleID: PayPalInvoiceConditionalRuleDetailReadRuleID, DocumentedScopes: PayPalInvoiceConditionalRuleDetailReadScopes(),
		ReadOnly: true, OwnerConfirmed: true,
	}
}

func syntheticInvoiceConditionalRuleDetailFixture() PayPalInvoiceConditionalRuleDetailRaw {
	return PayPalInvoiceConditionalRuleDetailRaw{
		ConditionalRuleID: PayPalInvoiceConditionalRuleDetailReadRuleID, Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
		ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
		Links: []PayPalInvoiceConditionalRuleRawLink{{Href: "/private", Rel: "replace", Method: "PUT"}, {Href: "/private", Rel: "delete", Method: "DELETE"}},
	}
}

type fakePayPalInvoiceConditionalRuleDetailReadProvider struct {
	queries []PayPalInvoiceConditionalRuleDetailProviderQuery
	raw     PayPalInvoiceConditionalRuleDetailRaw
	err     error
}

func (provider *fakePayPalInvoiceConditionalRuleDetailReadProvider) GetInvoiceConditionalRule(_ context.Context, query PayPalInvoiceConditionalRuleDetailProviderQuery) (PayPalInvoiceConditionalRuleDetailRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
