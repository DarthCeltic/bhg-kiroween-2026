package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalInvoiceConditionalRulesReadUsesExactReadOnlySyntheticBoundary(t *testing.T) {
	provider := &fakePayPalInvoiceConditionalRulesReadProvider{result: PayPalInvoiceConditionalRulesProviderResult{Rules: []PayPalInvoiceConditionalRuleRaw{
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75ED", Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
			ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []PayPalInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "delete", Method: "DELETE"}},
		},
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75EC", Type: "AUTO_CANCEL",
			ExpiryCondition: "SPECIFIC_DATE", EndDate: "2026-12-31", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-02T12:00:00Z",
		},
	}}}
	service := NewPayPalInvoiceConditionalRulesReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), PayPalInvoiceConditionalRulesReadQuery{InvoiceID: "INV2-BHG1-SYN1-DEMO-0001"}, validPayPalInvoiceConditionalRulesPermission())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].InvoiceID != "INV2-BHG1-SYN1-DEMO-0001" {
		t.Fatalf("provider query = %#v; want exact selected invoice", provider.queries)
	}
	if result.State != "known" || !result.SyntheticOnly || result.InvoiceID != "INV2-BHG1-SYN1-DEMO-0001" || len(result.Rules) != 2 {
		t.Fatalf("read result = %#v; want two exact synthetic rule summaries", result)
	}
	if result.Rules[0].Type != "EARLY_PAYMENT_DISCOUNT" || result.Rules[0].ValueType != "PERCENT" || result.Rules[0].Value != "5" || result.Rules[0].Reference == "" {
		t.Errorf("discount summary = %#v", result.Rules[0])
	}
	if result.Rules[1].Type != "AUTO_CANCEL" || result.Rules[1].EndDate != "2026-12-31" || result.Rules[1].Value != "" {
		t.Errorf("auto-cancel summary = %#v", result.Rules[1])
	}
	if result.Permission.Access != "read_only" || !result.Permission.OwnerConfirmed || result.Permission.ProviderPermissionState != "not_qualified" ||
		len(result.Permission.DocumentedOAuthScopes) != 1 || result.Permission.DocumentedOAuthScopes[0] != PayPalInvoiceConditionalRulesReadScope {
		t.Errorf("permission receipt = %#v", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted || result.Receipt.InvoiceID != result.InvoiceID {
		t.Errorf("provider boundary = %#v", result.Receipt)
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
	for _, private := range []string{"private-recipient@example.test", "private merchant memo", "api-m.sandbox.paypal.com/private", "CR-11FF-A725"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized read result leaked raw field %q", private)
		}
	}
}

func TestPayPalInvoiceConditionalRulesReadRequiresExactPermission(t *testing.T) {
	base := validPayPalInvoiceConditionalRulesPermission()
	cases := []struct {
		name       string
		permission PayPalInvoiceConditionalRulesReadPermission
	}{
		{name: "wrong operation", permission: func() PayPalInvoiceConditionalRulesReadPermission {
			value := base
			value.Operation = "paypal.invoice.conditional_rules.write"
			return value
		}()},
		{name: "wrong scope", permission: func() PayPalInvoiceConditionalRulesReadPermission {
			value := base
			value.DocumentedScopes = []string{"https://uri.paypal.com/services/invoicing/invoices/readwrite"}
			return value
		}()},
		{name: "extra scope", permission: func() PayPalInvoiceConditionalRulesReadPermission {
			value := base
			value.DocumentedScopes = append(value.DocumentedScopes, "https://uri.paypal.com/services/payouts")
			return value
		}()},
		{name: "missing scope", permission: func() PayPalInvoiceConditionalRulesReadPermission {
			value := base
			value.DocumentedScopes = nil
			return value
		}()},
		{name: "not read only", permission: func() PayPalInvoiceConditionalRulesReadPermission {
			value := base
			value.ReadOnly = false
			return value
		}()},
		{name: "no owner confirmation", permission: func() PayPalInvoiceConditionalRulesReadPermission {
			value := base
			value.OwnerConfirmed = false
			return value
		}()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalInvoiceConditionalRulesReadProvider{}
			service := NewPayPalInvoiceConditionalRulesReadService(provider)
			_, err := service.Read(context.Background(), PayPalInvoiceConditionalRulesReadQuery{InvoiceID: "INV2-BHG1-SYN1-DEMO-0001"}, testCase.permission)
			if !errors.Is(err, ErrPayPalInvoiceConditionalRulesPermission) {
				t.Fatalf("Read() error = %v; want permission error", err)
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called with invalid permission: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalInvoiceConditionalRulesReadRejectsMalformedQueryBeforeProvider(t *testing.T) {
	for _, invoiceID := range []string{"", "inv2-bhg1-syn1-demo-0001", "INV2-BHG1-SYN1-DEMO-0001 ", "INV2-BHG1-SYN1-DEMO-000", "INV2-BHG1-SYN1-DEMO-0001/conditional-rules"} {
		provider := &fakePayPalInvoiceConditionalRulesReadProvider{}
		service := NewPayPalInvoiceConditionalRulesReadService(provider)
		_, err := service.Read(context.Background(), PayPalInvoiceConditionalRulesReadQuery{InvoiceID: invoiceID}, validPayPalInvoiceConditionalRulesPermission())
		if !errors.Is(err, ErrPayPalInvoiceConditionalRulesQuery) {
			t.Errorf("Read(%q) error = %v; want query error", invoiceID, err)
		}
		if len(provider.queries) != 0 {
			t.Errorf("provider called for invalid invoice id %q", invoiceID)
		}
	}
}

func TestPayPalInvoiceConditionalRulesReadFailsClosedOnInvalidRows(t *testing.T) {
	valid := PayPalInvoiceConditionalRuleRaw{
		ID: "CR-11FF-A725-27C6999C-A699-33CD614E75ED", Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
		ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
	}
	cases := []struct {
		name  string
		rules []PayPalInvoiceConditionalRuleRaw
	}{
		{name: "unsupported type", rules: []PayPalInvoiceConditionalRuleRaw{{ID: valid.ID, Type: "UNKNOWN", CreatedAt: valid.CreatedAt, UpdatedAt: valid.UpdatedAt, ExpiryCondition: valid.ExpiryCondition}}},
		{name: "percent above limit", rules: []PayPalInvoiceConditionalRuleRaw{{ID: valid.ID, Type: valid.Type, ValueType: "PERCENT", Value: "101", CreatedAt: valid.CreatedAt, UpdatedAt: valid.UpdatedAt, ExpiryCondition: valid.ExpiryCondition}}},
		{name: "missing specific date", rules: []PayPalInvoiceConditionalRuleRaw{{ID: valid.ID, Type: "AUTO_CANCEL", CreatedAt: valid.CreatedAt, UpdatedAt: valid.UpdatedAt, ExpiryCondition: "SPECIFIC_DATE"}}},
		{name: "updated before created", rules: []PayPalInvoiceConditionalRuleRaw{{ID: valid.ID, Type: valid.Type, ValueType: "PERCENT", Value: "5", CreatedAt: "2026-11-02T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z", ExpiryCondition: valid.ExpiryCondition}}},
		{name: "duplicate rule", rules: []PayPalInvoiceConditionalRuleRaw{valid, valid}},
		{name: "too many rules", rules: make([]PayPalInvoiceConditionalRuleRaw, PayPalInvoiceConditionalRulesReadMaxRules+1)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.name == "too many rules" {
				for index := range testCase.rules {
					testCase.rules[index] = valid
					testCase.rules[index].ID = "CR-11FF-A725-27C6999C-A699-33CD614E" + fmtRuleIDSuffix(index)
				}
			}
			service := NewPayPalInvoiceConditionalRulesReadService(&fakePayPalInvoiceConditionalRulesReadProvider{result: PayPalInvoiceConditionalRulesProviderResult{Rules: testCase.rules}})
			_, err := service.Read(context.Background(), PayPalInvoiceConditionalRulesReadQuery{InvoiceID: "INV2-BHG1-SYN1-DEMO-0001"}, validPayPalInvoiceConditionalRulesPermission())
			if !errors.Is(err, ErrPayPalInvoiceConditionalRulesResult) {
				t.Fatalf("Read() error = %v; want result validation error", err)
			}
		})
	}
}

func TestPayPalInvoiceConditionalRulesReadUnknownOnProviderFailureOrCancellation(t *testing.T) {
	provider := &fakePayPalInvoiceConditionalRulesReadProvider{err: errors.New("private provider error")}
	service := NewPayPalInvoiceConditionalRulesReadService(provider)
	_, err := service.Read(context.Background(), PayPalInvoiceConditionalRulesReadQuery{InvoiceID: "INV2-BHG1-SYN1-DEMO-0001"}, validPayPalInvoiceConditionalRulesPermission())
	if !errors.Is(err, ErrPayPalInvoiceConditionalRulesProvider) {
		t.Fatalf("provider failure error = %v; want generic provider error", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	provider.err = nil
	_, err = service.Read(cancelled, PayPalInvoiceConditionalRulesReadQuery{InvoiceID: "INV2-BHG1-SYN1-DEMO-0001"}, validPayPalInvoiceConditionalRulesPermission())
	if !errors.Is(err, ErrPayPalInvoiceConditionalRulesProvider) {
		t.Fatalf("cancelled read error = %v; want provider error", err)
	}
}

func validPayPalInvoiceConditionalRulesPermission() PayPalInvoiceConditionalRulesReadPermission {
	return PayPalInvoiceConditionalRulesReadPermission{
		Operation:        PayPalInvoiceConditionalRulesReadOperation,
		DocumentedScopes: PayPalInvoiceConditionalRulesReadScopes(),
		ReadOnly:         true, OwnerConfirmed: true,
	}
}

type fakePayPalInvoiceConditionalRulesReadProvider struct {
	queries []PayPalInvoiceConditionalRulesProviderQuery
	result  PayPalInvoiceConditionalRulesProviderResult
	err     error
}

func (provider *fakePayPalInvoiceConditionalRulesReadProvider) ListInvoiceConditionalRules(_ context.Context, query PayPalInvoiceConditionalRulesProviderQuery) (PayPalInvoiceConditionalRulesProviderResult, error) {
	provider.queries = append(provider.queries, query)
	return provider.result, provider.err
}

func fmtRuleIDSuffix(index int) string {
	const digits = "0123456789ABCDEF"
	return string([]byte{digits[(index/4096)%16], digits[(index/256)%16], digits[(index/16)%16], digits[index%16]})
}
