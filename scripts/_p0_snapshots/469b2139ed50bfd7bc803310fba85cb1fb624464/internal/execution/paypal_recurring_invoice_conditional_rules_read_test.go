package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalRecurringInvoiceConditionalRulesReadReturnsFixedSyntheticRedactedRules(t *testing.T) {
	provider := &fakePayPalRecurringInvoiceConditionalRulesReadProvider{result: PayPalRecurringInvoiceConditionalRulesProviderResult{Rules: []PayPalRecurringInvoiceConditionalRuleRaw{
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75ED", Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
			ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []PayPalRecurringInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "update", Method: "PUT"}},
		},
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75EC", Type: "AUTO_CANCEL",
			ExpiryCondition: "SPECIFIC_DATE", EndDate: "2026-12-31", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-02T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []PayPalRecurringInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "delete", Method: "DELETE"}},
		},
	}}}
	service := NewPayPalRecurringInvoiceConditionalRulesReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), validPayPalRecurringInvoiceConditionalRulesPermission())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].SeriesID != PayPalRecurringInvoiceConditionalRulesSeriesID {
		t.Fatalf("provider query = %#v; want fixed synthetic series ID", provider.queries)
	}
	if result.State != "known" || !result.SyntheticOnly || result.SeriesID != PayPalRecurringInvoiceConditionalRulesSeriesID || len(result.Rules) != 2 {
		t.Fatalf("result = %#v", result)
	}
	if result.Rules[0].Type != "EARLY_PAYMENT_DISCOUNT" || result.Rules[0].ValueType != "PERCENT" || result.Rules[0].Value != "5" || result.Rules[0].Reference == "" {
		t.Errorf("discount row = %#v", result.Rules[0])
	}
	if result.Rules[1].Type != "AUTO_CANCEL" || result.Rules[1].EndDate != "2026-12-31" || result.Rules[1].Value != "" {
		t.Errorf("auto-cancel row = %#v", result.Rules[1])
	}
	if !equalPayPalRecurringInvoiceConditionalRulesScopes(result.Permission.DocumentedOAuthScopes, PayPalRecurringInvoiceConditionalRulesReadScopes()) || result.Permission.ProviderPermissionState != "not_qualified" || result.Permission.Access != "read_only" {
		t.Errorf("permission receipt = %#v", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted || result.Receipt.SeriesID != result.SeriesID {
		t.Errorf("operation receipt = %#v", result.Receipt)
	}
	for name, digest := range map[string]string{"query": result.Receipt.QuerySHA256, "result": result.Receipt.ResultSHA256, "receipt": result.Receipt.ReceiptSHA256} {
		if len(digest) != 64 {
			t.Errorf("%s digest = %q; want SHA-256", name, digest)
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"CR-11FF-A725", "private-recipient@example.test", "private merchant memo", "api-m.sandbox.paypal.com/private"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized result leaked raw field %q", private)
		}
	}
}

func TestPayPalRecurringInvoiceConditionalRulesReadRequiresExactThreeScopesAndConfirmation(t *testing.T) {
	base := validPayPalRecurringInvoiceConditionalRulesPermission()
	cases := []struct {
		name       string
		permission PayPalRecurringInvoiceConditionalRulesReadPermission
	}{
		{name: "wrong operation", permission: func() PayPalRecurringInvoiceConditionalRulesReadPermission {
			value := base
			value.Operation = "paypal.invoice.recurring.conditional_rules.update"
			return value
		}()},
		{name: "missing read scope", permission: func() PayPalRecurringInvoiceConditionalRulesReadPermission {
			value := base
			value.DocumentedScopes = value.DocumentedScopes[1:]
			return value
		}()},
		{name: "missing internal scope", permission: func() PayPalRecurringInvoiceConditionalRulesReadPermission {
			value := base
			value.DocumentedScopes = []string{value.DocumentedScopes[0], value.DocumentedScopes[2]}
			return value
		}()},
		{name: "missing legacy scope", permission: func() PayPalRecurringInvoiceConditionalRulesReadPermission {
			value := base
			value.DocumentedScopes = value.DocumentedScopes[:2]
			return value
		}()},
		{name: "wrong legacy scope", permission: func() PayPalRecurringInvoiceConditionalRulesReadPermission {
			value := base
			value.DocumentedScopes[2] = "https://uri.paypal.com/services/payouts"
			return value
		}()},
		{name: "reordered scopes", permission: func() PayPalRecurringInvoiceConditionalRulesReadPermission {
			value := base
			value.DocumentedScopes[0], value.DocumentedScopes[2] = value.DocumentedScopes[2], value.DocumentedScopes[0]
			return value
		}()},
		{name: "not read only", permission: func() PayPalRecurringInvoiceConditionalRulesReadPermission {
			value := base
			value.ReadOnly = false
			return value
		}()},
		{name: "not owner confirmed", permission: func() PayPalRecurringInvoiceConditionalRulesReadPermission {
			value := base
			value.OwnerConfirmed = false
			return value
		}()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalRecurringInvoiceConditionalRulesReadProvider{}
			service := NewPayPalRecurringInvoiceConditionalRulesReadService(provider)
			_, err := service.Read(context.Background(), testCase.permission)
			if !errors.Is(err, ErrPayPalRecurringInvoiceConditionalRulesPermission) {
				t.Fatalf("Read() error = %v; want permission error", err)
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called without exact permission: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalRecurringInvoiceConditionalRulesReadRejectsMalformedProviderRows(t *testing.T) {
	valid := PayPalRecurringInvoiceConditionalRuleRaw{
		ID: "CR-11FF-A725-27C6999C-A699-33CD614E75ED", Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
		ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
	}
	cases := []struct {
		name  string
		rules []PayPalRecurringInvoiceConditionalRuleRaw
	}{
		{name: "unsupported type", rules: []PayPalRecurringInvoiceConditionalRuleRaw{{ID: valid.ID, Type: "LATE_PAYMENT_SURCHARGE", CreatedAt: valid.CreatedAt, UpdatedAt: valid.UpdatedAt, ExpiryCondition: valid.ExpiryCondition}}},
		{name: "percent exceeds 100", rules: []PayPalRecurringInvoiceConditionalRuleRaw{{ID: valid.ID, Type: valid.Type, ValueType: "PERCENT", Value: "101", CreatedAt: valid.CreatedAt, UpdatedAt: valid.UpdatedAt, ExpiryCondition: valid.ExpiryCondition}}},
		{name: "invalid specific date", rules: []PayPalRecurringInvoiceConditionalRuleRaw{{ID: valid.ID, Type: "AUTO_CANCEL", CreatedAt: valid.CreatedAt, UpdatedAt: valid.UpdatedAt, ExpiryCondition: "SPECIFIC_DATE", EndDate: "2026-02-30"}}},
		{name: "updated before created", rules: []PayPalRecurringInvoiceConditionalRuleRaw{{ID: valid.ID, Type: valid.Type, ValueType: "PERCENT", Value: "5", CreatedAt: "2026-11-02T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z", ExpiryCondition: valid.ExpiryCondition}}},
		{name: "duplicate ID", rules: []PayPalRecurringInvoiceConditionalRuleRaw{valid, valid}},
		{name: "too many", rules: make([]PayPalRecurringInvoiceConditionalRuleRaw, PayPalRecurringInvoiceConditionalRulesMaxResults+1)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.name == "too many" {
				for index := range testCase.rules {
					testCase.rules[index] = valid
					testCase.rules[index].ID = "CR-11FF-A725-27C6999C-A699-33CD614E" + conditionalRuleTestIDSuffix(index)
				}
			}
			service := NewPayPalRecurringInvoiceConditionalRulesReadService(&fakePayPalRecurringInvoiceConditionalRulesReadProvider{result: PayPalRecurringInvoiceConditionalRulesProviderResult{Rules: testCase.rules}})
			_, err := service.Read(context.Background(), validPayPalRecurringInvoiceConditionalRulesPermission())
			if !errors.Is(err, ErrPayPalRecurringInvoiceConditionalRulesResult) {
				t.Fatalf("Read() error = %v; want validation error", err)
			}
		})
	}
}

func TestPayPalRecurringInvoiceConditionalRulesReadUnknownOnProviderFailureOrCancelledContext(t *testing.T) {
	provider := &fakePayPalRecurringInvoiceConditionalRulesReadProvider{err: errors.New("private provider detail")}
	service := NewPayPalRecurringInvoiceConditionalRulesReadService(provider)
	_, err := service.Read(context.Background(), validPayPalRecurringInvoiceConditionalRulesPermission())
	if !errors.Is(err, ErrPayPalRecurringInvoiceConditionalRulesProvider) {
		t.Fatalf("provider failure = %v; want generic provider error", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	provider.err = nil
	_, err = service.Read(cancelled, validPayPalRecurringInvoiceConditionalRulesPermission())
	if !errors.Is(err, ErrPayPalRecurringInvoiceConditionalRulesProvider) {
		t.Fatalf("cancelled context = %v; want provider error", err)
	}
}

func validPayPalRecurringInvoiceConditionalRulesPermission() PayPalRecurringInvoiceConditionalRulesReadPermission {
	return PayPalRecurringInvoiceConditionalRulesReadPermission{
		Operation:        PayPalRecurringInvoiceConditionalRulesReadOperation,
		DocumentedScopes: PayPalRecurringInvoiceConditionalRulesReadScopes(),
		ReadOnly:         true, OwnerConfirmed: true,
	}
}

func conditionalRuleTestIDSuffix(index int) string {
	const digits = "0123456789ABCDEF"
	return string([]byte{digits[(index/4096)%16], digits[(index/256)%16], digits[(index/16)%16], digits[index%16]})
}

type fakePayPalRecurringInvoiceConditionalRulesReadProvider struct {
	queries []PayPalRecurringInvoiceConditionalRulesProviderQuery
	result  PayPalRecurringInvoiceConditionalRulesProviderResult
	err     error
}

func (provider *fakePayPalRecurringInvoiceConditionalRulesReadProvider) ListRecurringInvoiceConditionalRules(_ context.Context, query PayPalRecurringInvoiceConditionalRulesProviderQuery) (PayPalRecurringInvoiceConditionalRulesProviderResult, error) {
	provider.queries = append(provider.queries, query)
	return provider.result, provider.err
}
