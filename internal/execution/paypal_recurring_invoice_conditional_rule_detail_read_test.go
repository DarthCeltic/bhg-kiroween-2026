package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalRecurringInvoiceConditionalRuleDetailReadBindsExactSyntheticIDsAndRedacts(t *testing.T) {
	provider := &fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider{raw: syntheticConditionalRuleDetailFixture()}
	service := NewPayPalRecurringInvoiceConditionalRuleDetailReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 21, 30, 0, 0, time.UTC) }

	result, err := service.Read(context.Background(), validPayPalRecurringInvoiceConditionalRuleDetailReadPermission())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0] != (PayPalRecurringInvoiceConditionalRuleDetailProviderQuery{
		SeriesID: PayPalRecurringInvoiceConditionalRulesSeriesID, ConditionalRuleID: PayPalRecurringInvoiceConditionalRuleDetailReadRuleID,
	}) {
		t.Fatalf("provider queries = %#v; want exact fixed series and rule IDs", provider.queries)
	}
	if result.State != "known" || !result.SyntheticOnly || result.SeriesID != PayPalRecurringInvoiceConditionalRulesSeriesID || result.ConditionalRuleID != PayPalRecurringInvoiceConditionalRuleDetailReadRuleID {
		t.Fatalf("identity/state = %#v", result)
	}
	if result.Rule.Type != "EARLY_PAYMENT_DISCOUNT" || result.Rule.ValueType != "PERCENT" || result.Rule.Value != "5" || result.Rule.Reference == "" {
		t.Errorf("redacted rule = %#v", result.Rule)
	}
	if result.Permission.ProviderPermissionState != "not_qualified" || result.Permission.Access != "read_only" || !equalPayPalRecurringInvoiceConditionalRulesScopes(result.Permission.DocumentedOAuthScopes, PayPalRecurringInvoiceConditionalRulesReadScopes()) {
		t.Errorf("permission receipt = %#v", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Errorf("operation receipt = %#v", result.Receipt)
	}
	if len(result.Receipt.QuerySHA256) != 64 || len(result.Receipt.ResultSHA256) != 64 || len(result.Receipt.ReceiptSHA256) != 64 {
		t.Errorf("receipt digest fields = %#v", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"private-recipient@example.test", "private merchant memo", "replace", "delete", "/private"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized result leaked raw field %q: %s", private, encoded)
		}
	}
}

func TestPayPalRecurringInvoiceConditionalRuleDetailReadRequiresExactConsentAndID(t *testing.T) {
	base := validPayPalRecurringInvoiceConditionalRuleDetailReadPermission()
	cases := []struct {
		name       string
		permission PayPalRecurringInvoiceConditionalRuleDetailReadPermission
	}{
		{name: "wrong operation", permission: func() PayPalRecurringInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.Operation = "paypal.invoice.recurring.conditional_rule.detail.update"
			return value
		}()},
		{name: "wrong rule ID", permission: func() PayPalRecurringInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.ConditionalRuleID = "CR-11FF-A725-27C6999C-A699-33CD614E75EC"
			return value
		}()},
		{name: "missing exact scopes", permission: func() PayPalRecurringInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.DocumentedScopes = value.DocumentedScopes[:2]
			return value
		}()},
		{name: "wrong scope", permission: func() PayPalRecurringInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.DocumentedScopes[2] = "https://uri.paypal.com/services/payouts"
			return value
		}()},
		{name: "reordered scopes", permission: func() PayPalRecurringInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.DocumentedScopes[0], value.DocumentedScopes[2] = value.DocumentedScopes[2], value.DocumentedScopes[0]
			return value
		}()},
		{name: "not read only", permission: func() PayPalRecurringInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.ReadOnly = false
			return value
		}()},
		{name: "not owner confirmed", permission: func() PayPalRecurringInvoiceConditionalRuleDetailReadPermission {
			value := base
			value.OwnerConfirmed = false
			return value
		}()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider{raw: syntheticConditionalRuleDetailFixture()}
			_, err := NewPayPalRecurringInvoiceConditionalRuleDetailReadService(provider).Read(context.Background(), testCase.permission)
			if !errors.Is(err, ErrPayPalRecurringInvoiceConditionalRuleDetailPermission) {
				t.Fatalf("Read() error = %v; want permission error", err)
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called without exact consent: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalRecurringInvoiceConditionalRuleDetailReadFailsClosedOnMismatchMalformedAndFailure(t *testing.T) {
	cases := []struct {
		name string
		fake func() *fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider
		want error
	}{
		{name: "response ID mismatch", fake: func() *fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider {
			raw := syntheticConditionalRuleDetailFixture()
			raw.ID = "CR-11FF-A725-27C6999C-A699-33CD614E75EC"
			return &fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider{raw: raw}
		}, want: ErrPayPalRecurringInvoiceConditionalRuleDetailResult},
		{name: "malformed rule value", fake: func() *fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider {
			raw := syntheticConditionalRuleDetailFixture()
			raw.Value = "5%"
			return &fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider{raw: raw}
		}, want: ErrPayPalRecurringInvoiceConditionalRuleDetailResult},
		{name: "unsupported rule type", fake: func() *fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider {
			raw := syntheticConditionalRuleDetailFixture()
			raw.Type = "LATE_PAYMENT_SURCHARGE"
			return &fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider{raw: raw}
		}, want: ErrPayPalRecurringInvoiceConditionalRuleDetailResult},
		{name: "provider failure", fake: func() *fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider {
			return &fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider{err: errors.New("private upstream failure")}
		}, want: ErrPayPalRecurringInvoiceConditionalRuleDetailProvider},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := testCase.fake()
			_, err := NewPayPalRecurringInvoiceConditionalRuleDetailReadService(provider).Read(context.Background(), validPayPalRecurringInvoiceConditionalRuleDetailReadPermission())
			if !errors.Is(err, testCase.want) {
				t.Fatalf("Read() error = %v; want %v", err, testCase.want)
			}
		})
	}

	provider := &fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider{raw: syntheticConditionalRuleDetailFixture()}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewPayPalRecurringInvoiceConditionalRuleDetailReadService(provider).Read(cancelled, validPayPalRecurringInvoiceConditionalRuleDetailReadPermission())
	if !errors.Is(err, ErrPayPalRecurringInvoiceConditionalRuleDetailProvider) {
		t.Fatalf("cancelled Read() error = %v; want generic provider error", err)
	}
	if len(provider.queries) != 0 {
		t.Fatalf("cancelled read reached provider: %#v", provider.queries)
	}
}

func TestPayPalRecurringInvoiceConditionalRuleDetailQueryDigestBindsBothIDs(t *testing.T) {
	base := payPalRecurringInvoiceConditionalRuleDetailQueryDigest(PayPalRecurringInvoiceConditionalRulesSeriesID, PayPalRecurringInvoiceConditionalRuleDetailReadRuleID)
	if base == payPalRecurringInvoiceConditionalRuleDetailQueryDigest("RI-BHG1SYNTHETIC0002", PayPalRecurringInvoiceConditionalRuleDetailReadRuleID) {
		t.Fatal("query digest did not bind series ID")
	}
	if base == payPalRecurringInvoiceConditionalRuleDetailQueryDigest(PayPalRecurringInvoiceConditionalRulesSeriesID, "CR-11FF-A725-27C6999C-A699-33CD614E75EC") {
		t.Fatal("query digest did not bind conditional-rule ID")
	}
}

func validPayPalRecurringInvoiceConditionalRuleDetailReadPermission() PayPalRecurringInvoiceConditionalRuleDetailReadPermission {
	return PayPalRecurringInvoiceConditionalRuleDetailReadPermission{
		Operation:         PayPalRecurringInvoiceConditionalRuleDetailReadOperation,
		ConditionalRuleID: PayPalRecurringInvoiceConditionalRuleDetailReadRuleID,
		DocumentedScopes:  PayPalRecurringInvoiceConditionalRulesReadScopes(), ReadOnly: true, OwnerConfirmed: true,
	}
}

func syntheticConditionalRuleDetailFixture() PayPalRecurringInvoiceConditionalRuleRaw {
	return PayPalRecurringInvoiceConditionalRuleRaw{
		ID: PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
		ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
		Links: []PayPalRecurringInvoiceConditionalRuleRawLink{{Href: "/private", Rel: "replace", Method: "PUT"}, {Href: "/private", Rel: "delete", Method: "DELETE"}},
	}
}

type fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider struct {
	queries []PayPalRecurringInvoiceConditionalRuleDetailProviderQuery
	raw     PayPalRecurringInvoiceConditionalRuleRaw
	err     error
}

func (provider *fakePayPalRecurringInvoiceConditionalRuleDetailReadProvider) GetRecurringInvoiceConditionalRule(_ context.Context, query PayPalRecurringInvoiceConditionalRuleDetailProviderQuery) (PayPalRecurringInvoiceConditionalRuleRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
