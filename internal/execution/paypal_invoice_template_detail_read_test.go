package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalInvoiceTemplateDetailReadReturnsExactSafeProjection(t *testing.T) {
	provider := &fakePayPalInvoiceTemplateDetailReadProvider{raw: syntheticTemplateDetailFixture()}
	service := NewPayPalInvoiceTemplateDetailReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 22, 15, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), validPayPalInvoiceTemplateDetailReadPermission())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0] != (PayPalInvoiceTemplateDetailProviderQuery{TemplateID: PayPalInvoiceTemplateDetailReadTemplateID}) {
		t.Fatalf("provider queries = %#v; want the fixed exact synthetic template ID", provider.queries)
	}
	if result.State != "known" || !result.SyntheticOnly || result.TemplateID != PayPalInvoiceTemplateDetailReadTemplateID ||
		result.Template.CurrencyCode != "USD" || result.Template.PaymentTerm != "NET_30" || result.Template.TaxCalculatedAfterDiscount != true {
		t.Fatalf("result = %#v", result)
	}
	if result.Permission.Operation != PayPalInvoiceTemplateDetailReadOperation || result.Permission.ProviderOperation != PayPalInvoiceTemplateDetailReadEndpoint ||
		result.Permission.ExactOAuthScope != PayPalInvoiceTemplateDetailReadScope || result.Permission.ProviderPermissionState != "not_qualified" ||
		!result.Permission.OwnerConfirmed || result.Permission.Access != "read_only" {
		t.Errorf("permission receipt = %#v", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Errorf("read receipt = %#v", result.Receipt)
	}
	if len(result.Receipt.QuerySHA256) != 64 || len(result.Receipt.ResultSHA256) != 64 || len(result.Receipt.ReceiptSHA256) != 64 {
		t.Errorf("receipt digests = %#v", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{
		"Private synthetic template name", "private template description", "private-merchant@example.test", "100 Synthetic Road",
		"+1-555-0100", "SYNTHETIC-TAX-ID", "private.invalid", "private-recipient@example.test", "private memo",
		"private note", "private terms", "private agreement", "private payment credential", "attachment", "replace", "delete",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized projection leaked %q: %s", private, encoded)
		}
	}
}

func TestPayPalInvoiceTemplateDetailReadRequiresExactIDScopeAndConfirmation(t *testing.T) {
	base := validPayPalInvoiceTemplateDetailReadPermission()
	cases := []struct {
		name       string
		permission PayPalInvoiceTemplateDetailReadPermission
	}{
		{name: "wrong operation", permission: func() PayPalInvoiceTemplateDetailReadPermission {
			value := base
			value.Operation = "paypal.invoice.template.detail.update"
			return value
		}()},
		{name: "wrong template ID", permission: func() PayPalInvoiceTemplateDetailReadPermission {
			value := base
			value.TemplateID = "TEMP-19V05281TU309413B"
			return value
		}()},
		{name: "default alias not selected", permission: func() PayPalInvoiceTemplateDetailReadPermission {
			value := base
			value.TemplateID = "@default"
			return value
		}()},
		{name: "malformed template ID", permission: func() PayPalInvoiceTemplateDetailReadPermission {
			value := base
			value.TemplateID = "TEMP-short"
			return value
		}()},
		{name: "wrong exact scope", permission: func() PayPalInvoiceTemplateDetailReadPermission {
			value := base
			value.ExactOAuthScope = "https://uri.paypal.com/services/invoicing/invoices/readwrite"
			return value
		}()},
		{name: "not read only", permission: func() PayPalInvoiceTemplateDetailReadPermission { value := base; value.ReadOnly = false; return value }()},
		{name: "not owner confirmed", permission: func() PayPalInvoiceTemplateDetailReadPermission {
			value := base
			value.OwnerConfirmed = false
			return value
		}()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalInvoiceTemplateDetailReadProvider{raw: syntheticTemplateDetailFixture()}
			_, err := NewPayPalInvoiceTemplateDetailReadService(provider).Read(context.Background(), testCase.permission)
			if !errors.Is(err, ErrPayPalInvoiceTemplateDetailPermission) {
				t.Fatalf("Read() error = %v; want permission failure", err)
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called without exact owner confirmation: %#v", provider.queries)
			}
		})
	}
	if !payPalInvoiceTemplateDetailIDPattern.MatchString(PayPalInvoiceTemplateDetailReadTemplateID) || !payPalInvoiceTemplateDetailIDPattern.MatchString("@default") {
		t.Fatal("the fixed sample ID and PayPal documented @default form must satisfy the documented template ID pattern")
	}
}

func TestPayPalInvoiceTemplateDetailReadFailsClosedOnMismatchMalformedAndProviderFailure(t *testing.T) {
	cases := []struct {
		name string
		fake func() *fakePayPalInvoiceTemplateDetailReadProvider
		want error
	}{
		{name: "response ID mismatch", fake: func() *fakePayPalInvoiceTemplateDetailReadProvider {
			raw := syntheticTemplateDetailFixture()
			raw.TemplateID = "TEMP-19V05281TU309413B"
			return &fakePayPalInvoiceTemplateDetailReadProvider{raw: raw}
		}, want: ErrPayPalInvoiceTemplateDetailResult},
		{name: "invalid currency", fake: func() *fakePayPalInvoiceTemplateDetailReadProvider {
			raw := syntheticTemplateDetailFixture()
			raw.CurrencyCode = "US"
			return &fakePayPalInvoiceTemplateDetailReadProvider{raw: raw}
		}, want: ErrPayPalInvoiceTemplateDetailResult},
		{name: "unknown payment term", fake: func() *fakePayPalInvoiceTemplateDetailReadProvider {
			raw := syntheticTemplateDetailFixture()
			raw.PaymentTerm = "NET_365"
			return &fakePayPalInvoiceTemplateDetailReadProvider{raw: raw}
		}, want: ErrPayPalInvoiceTemplateDetailResult},
		{name: "provider failure", fake: func() *fakePayPalInvoiceTemplateDetailReadProvider {
			return &fakePayPalInvoiceTemplateDetailReadProvider{err: errors.New("private provider details")}
		}, want: ErrPayPalInvoiceTemplateDetailProvider},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewPayPalInvoiceTemplateDetailReadService(testCase.fake()).Read(context.Background(), validPayPalInvoiceTemplateDetailReadPermission())
			if !errors.Is(err, testCase.want) {
				t.Fatalf("Read() error = %v; want %v", err, testCase.want)
			}
		})
	}
	provider := &fakePayPalInvoiceTemplateDetailReadProvider{raw: syntheticTemplateDetailFixture()}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewPayPalInvoiceTemplateDetailReadService(provider).Read(cancelled, validPayPalInvoiceTemplateDetailReadPermission())
	if !errors.Is(err, ErrPayPalInvoiceTemplateDetailProvider) || len(provider.queries) != 0 {
		t.Fatalf("cancelled read error/queries = %v/%#v; want generic failure before provider call", err, provider.queries)
	}
}

func TestPayPalInvoiceTemplateDetailQueryDigestBindsTheExactID(t *testing.T) {
	fixed := payPalInvoiceTemplateDetailQueryDigest(PayPalInvoiceTemplateDetailReadTemplateID)
	if fixed == payPalInvoiceTemplateDetailQueryDigest("TEMP-19V05281TU309413B") {
		t.Fatal("query digest did not bind the exact template ID")
	}
}

func validPayPalInvoiceTemplateDetailReadPermission() PayPalInvoiceTemplateDetailReadPermission {
	return PayPalInvoiceTemplateDetailReadPermission{
		Operation: PayPalInvoiceTemplateDetailReadOperation, TemplateID: PayPalInvoiceTemplateDetailReadTemplateID,
		ExactOAuthScope: PayPalInvoiceTemplateDetailReadScope, ReadOnly: true, OwnerConfirmed: true,
	}
}

func syntheticTemplateDetailFixture() PayPalInvoiceTemplateDetailRaw {
	return PayPalInvoiceTemplateDetailRaw{
		TemplateID: PayPalInvoiceTemplateDetailReadTemplateID, Name: "Private synthetic template name", Description: "private template description",
		DefaultTemplate: false, CurrencyCode: "USD", PaymentTerm: "NET_30", AllowTip: false,
		TaxInclusive: false, TaxCalculatedAfterDiscount: true, AllowPartialPayment: false, ShowAdditionalItemFields: true,
		InvoicerName: "Synthetic Business Contact", InvoicerEmail: "private-merchant@example.test", InvoicerAddress: "100 Synthetic Road",
		InvoicerPhone: "+1-555-0100", InvoicerTaxID: "SYNTHETIC-TAX-ID", LogoURL: "https://private.invalid/logo.png",
		RecipientName: "Synthetic Recipient", RecipientEmail: "private-recipient@example.test", RecipientAddress: "2 Synthetic Lane",
		RecipientPhone: "+1-555-0101", Memo: "private memo", Note: "private note", TermsAndConditions: "private terms",
		ServiceAgreement: "private agreement", PaymentCredential: "private payment credential", AttachmentURLs: []string{"https://private.invalid/attachment"},
		MutationLinks: []PayPalInvoiceTemplateDetailRawLink{{Href: "/template", Rel: "replace", Method: "PUT"}, {Href: "/template", Rel: "delete", Method: "DELETE"}},
	}
}

type fakePayPalInvoiceTemplateDetailReadProvider struct {
	queries []PayPalInvoiceTemplateDetailProviderQuery
	raw     PayPalInvoiceTemplateDetailRaw
	err     error
}

func (provider *fakePayPalInvoiceTemplateDetailReadProvider) GetInvoiceTemplate(_ context.Context, query PayPalInvoiceTemplateDetailProviderQuery) (PayPalInvoiceTemplateDetailRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
