package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalInvoiceTemplateReadReturnsBoundedRedactedListAndReceipt(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 30, 0, 0, time.UTC)
	provider := &recordingPayPalInvoiceTemplateReadProvider{page: PayPalInvoiceTemplateProviderPage{
		Templates: []PayPalInvoiceTemplateRaw{
			{TemplateID: "SYNTHETIC-TEMPLATE-PRIVATE-001", Name: "private template name must not be returned", DefaultTemplate: true},
			{TemplateID: "SYNTHETIC-TEMPLATE-PRIVATE-002", Name: "second private name"},
		},
		HasMore:           true,
		MerchantEmails:    []string{"private-merchant@example.test"},
		MerchantAddresses: []string{"private synthetic street"},
		MerchantPhones:    []string{"+1-555-0199"},
	}}
	service := NewPayPalInvoiceTemplateReadService(provider)
	service.now = func() time.Time { return now }
	got, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{Page: 1}, permittedPayPalInvoiceTemplateRead())
	if err != nil {
		t.Fatalf("PayPalInvoiceTemplateReadService.List(page=1) error = %v, want nil", err)
	}
	if len(provider.queries) != 1 || provider.queries[0] != (PayPalInvoiceTemplateProviderQuery{Fields: "none", Page: 1, PageSize: PayPalInvoiceTemplateReadPageSize}) {
		t.Fatalf("ListInvoiceTemplates queries = %+v, want one fields=none page-1 request capped at %d", provider.queries, PayPalInvoiceTemplateReadPageSize)
	}
	if !got.SyntheticOnly || got.Page != 1 || got.PageSize != PayPalInvoiceTemplateReadPageSize || len(got.Templates) != 2 ||
		got.Permission.Operation != PayPalInvoiceTemplateReadOperation || got.Permission.ProviderOperation != PayPalInvoiceTemplateReadEndpoint ||
		got.Permission.ExactOAuthScope != PayPalInvoiceTemplateReadScope ||
		got.Permission.Access != "read_only" || !got.Permission.OwnerConfirmed || got.Permission.ProviderPermissionState != "not_qualified" ||
		got.Permission.LocalExecution != "deterministic_synthetic_fake" {
		t.Fatalf("PayPal invoice-template list/permission = %+v / %+v, want bounded synthetic metadata and exact unqualified read scope", got, got.Permission)
	}
	if got.Templates[0].Label != "Template 01" || !got.Templates[0].DefaultTemplate || got.Templates[1].Label != "Template 02" ||
		got.Templates[0].Reference == "" || got.Templates[0].Reference == got.Templates[1].Reference {
		t.Fatalf("redacted template rows = %+v, want generic labels, distinct opaque references, and default marker", got.Templates)
	}
	if got.Receipt.ReceiptID == "" || got.Receipt.ReceiptSHA256 == "" || got.Receipt.QuerySHA256 == "" || got.Receipt.ResultSHA256 == "" ||
		got.Receipt.ProviderOperation != PayPalInvoiceTemplateReadEndpoint || got.Receipt.ResultCount != 2 ||
		got.Receipt.MaximumResults != PayPalInvoiceTemplateReadPageSize || got.Receipt.Page != 1 ||
		got.Receipt.ProviderAttempts != 1 || got.Receipt.Provider != "deterministic_synthetic_fake" || !got.Receipt.SyntheticOnly ||
		!got.Receipt.ReadOnly || got.Receipt.ExternalProviderContacted || got.Receipt.ProviderWritesAttempted || !got.Receipt.HasMore {
		t.Fatalf("PayPal invoice-template read receipt = %+v, want response-only digest metadata for a no-contact, no-write read", got.Receipt)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal(PayPal invoice-template list) error = %v, want nil", err)
	}
	for _, private := range []string{
		"SYNTHETIC-TEMPLATE-PRIVATE-001", "private template name", "second private name",
		"private-merchant@example.test", "private synthetic street", "+1-555-0199",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized invoice-template list exposed %q, want identifiers, names, and merchant contact metadata redacted", private)
		}
	}
}

func TestPayPalInvoiceTemplateReadRequiresExactOperationPermission(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalInvoiceTemplateReadPermission
	}{
		{name: "wrong operation", permission: PayPalInvoiceTemplateReadPermission{Operation: "paypal.invoice.template.show.read", ExactOAuthScope: PayPalInvoiceTemplateReadScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong scope", permission: PayPalInvoiceTemplateReadPermission{Operation: PayPalInvoiceTemplateReadOperation, ExactOAuthScope: "https://uri.paypal.com/services/invoicing/invoices/readwrite", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read-only", permission: PayPalInvoiceTemplateReadPermission{Operation: PayPalInvoiceTemplateReadOperation, ExactOAuthScope: PayPalInvoiceTemplateReadScope, OwnerConfirmed: true}},
		{name: "not owner-confirmed", permission: PayPalInvoiceTemplateReadPermission{Operation: PayPalInvoiceTemplateReadOperation, ExactOAuthScope: PayPalInvoiceTemplateReadScope, ReadOnly: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingPayPalInvoiceTemplateReadProvider{}
			service := NewPayPalInvoiceTemplateReadService(provider)
			_, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{}, testCase.permission)
			if !errors.Is(err, ErrPayPalInvoiceTemplateReadPermission) {
				t.Fatalf("PayPalInvoiceTemplateReadService.List(permission=%+v) error = %v, want ErrPayPalInvoiceTemplateReadPermission", testCase.permission, err)
			}
			if len(provider.queries) != 0 {
				t.Errorf("ListInvoiceTemplates calls with invalid permission = %d, want zero", len(provider.queries))
			}
		})
	}
}

func TestPayPalInvoiceTemplateReadRejectsInvalidPagesBeforeProviderCall(t *testing.T) {
	for _, page := range []int{-1, PayPalInvoiceTemplateReadMaxPage + 1} {
		provider := &recordingPayPalInvoiceTemplateReadProvider{}
		service := NewPayPalInvoiceTemplateReadService(provider)
		_, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{Page: page}, permittedPayPalInvoiceTemplateRead())
		if !errors.Is(err, ErrPayPalInvoiceTemplateReadQuery) {
			t.Errorf("PayPalInvoiceTemplateReadService.List(page=%d) error = %v, want ErrPayPalInvoiceTemplateReadQuery", page, err)
		}
		if len(provider.queries) != 0 {
			t.Errorf("ListInvoiceTemplates calls for page=%d = %d, want zero", page, len(provider.queries))
		}
	}
}

func TestPayPalInvoiceTemplateReadRetriesReadsAndCapsRows(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 30, 0, 0, time.UTC)
	t.Run("transient list error retries once", func(t *testing.T) {
		provider := &recordingPayPalInvoiceTemplateReadProvider{
			errors: []error{payPalInvoiceTemplateReadError{retryable: true}},
			page:   PayPalInvoiceTemplateProviderPage{Templates: []PayPalInvoiceTemplateRaw{{TemplateID: "SYNTHETIC-TEMPLATE-001", Name: "Synthetic fixture"}}},
		}
		service := NewPayPalInvoiceTemplateReadService(provider)
		service.now = func() time.Time { return now }
		got, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{}, permittedPayPalInvoiceTemplateRead())
		if err != nil {
			t.Fatalf("PayPalInvoiceTemplateReadService.List(transient failure) error = %v, want nil after read retry", err)
		}
		if len(provider.queries) != 2 || got.Receipt.ProviderAttempts != 2 {
			t.Fatalf("ListInvoiceTemplates calls/receipt attempts = %d/%d, want exactly two read attempts", len(provider.queries), got.Receipt.ProviderAttempts)
		}
	})
	t.Run("non-retryable error is not retried", func(t *testing.T) {
		provider := &recordingPayPalInvoiceTemplateReadProvider{errors: []error{payPalInvoiceTemplateReadError{retryable: false}}}
		service := NewPayPalInvoiceTemplateReadService(provider)
		service.now = func() time.Time { return now }
		_, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{}, permittedPayPalInvoiceTemplateRead())
		if !errors.Is(err, ErrPayPalInvoiceTemplateReadProvider) {
			t.Fatalf("PayPalInvoiceTemplateReadService.List(non-retryable failure) error = %v, want ErrPayPalInvoiceTemplateReadProvider", err)
		}
		if len(provider.queries) != 1 {
			t.Errorf("ListInvoiceTemplates calls after non-retryable error = %d, want one", len(provider.queries))
		}
	})
	t.Run("overlong provider page is capped and marked", func(t *testing.T) {
		rows := make([]PayPalInvoiceTemplateRaw, PayPalInvoiceTemplateReadPageSize+2)
		for index := range rows {
			rows[index] = PayPalInvoiceTemplateRaw{TemplateID: "SYNTHETIC-TEMPLATE-" + string(rune('A'+index)), Name: "Synthetic fixture"}
		}
		provider := &recordingPayPalInvoiceTemplateReadProvider{page: PayPalInvoiceTemplateProviderPage{Templates: rows}}
		service := NewPayPalInvoiceTemplateReadService(provider)
		service.now = func() time.Time { return now }
		got, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{}, permittedPayPalInvoiceTemplateRead())
		if err != nil {
			t.Fatalf("PayPalInvoiceTemplateReadService.List(overlong provider page) error = %v, want capped response", err)
		}
		if len(got.Templates) != PayPalInvoiceTemplateReadPageSize || !got.Receipt.HasMore || got.Receipt.MaximumResults != PayPalInvoiceTemplateReadPageSize {
			t.Fatalf("template rows/has_more/maximum = %d/%t/%d, want %d/true/%d", len(got.Templates), got.Receipt.HasMore, got.Receipt.MaximumResults, PayPalInvoiceTemplateReadPageSize, PayPalInvoiceTemplateReadPageSize)
		}
	})
}

func TestPayPalInvoiceTemplateReadRejectsMalformedAndExcessiveProviderResults(t *testing.T) {
	tests := []struct {
		name string
		page PayPalInvoiceTemplateProviderPage
	}{
		{name: "invalid template identifier", page: PayPalInvoiceTemplateProviderPage{Templates: []PayPalInvoiceTemplateRaw{{TemplateID: "bad id", Name: "Synthetic"}}}},
		{name: "missing template name", page: PayPalInvoiceTemplateProviderPage{Templates: []PayPalInvoiceTemplateRaw{{TemplateID: "SYNTHETIC-TEMPLATE-001"}}}},
		{name: "oversized template name", page: PayPalInvoiceTemplateProviderPage{Templates: []PayPalInvoiceTemplateRaw{{TemplateID: "SYNTHETIC-TEMPLATE-001", Name: strings.Repeat("x", 501)}}}},
		{name: "duplicate identifiers", page: PayPalInvoiceTemplateProviderPage{Templates: []PayPalInvoiceTemplateRaw{{TemplateID: "SYNTHETIC-TEMPLATE-001", Name: "One"}, {TemplateID: "SYNTHETIC-TEMPLATE-001", Name: "Two"}}}},
		{name: "provider ignores page bound", page: PayPalInvoiceTemplateProviderPage{Templates: make([]PayPalInvoiceTemplateRaw, payPalInvoiceTemplateMaxProviderRows+1)}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingPayPalInvoiceTemplateReadProvider{page: testCase.page}
			service := NewPayPalInvoiceTemplateReadService(provider)
			_, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{}, permittedPayPalInvoiceTemplateRead())
			if !errors.Is(err, ErrPayPalInvoiceTemplateReadResult) {
				t.Fatalf("PayPalInvoiceTemplateReadService.List(provider page=%s) error = %v, want ErrPayPalInvoiceTemplateReadResult", testCase.name, err)
			}
		})
	}
}

func TestPayPalInvoiceTemplateReadSyntheticProviderPaginatesDeterministically(t *testing.T) {
	service := NewSyntheticPayPalInvoiceTemplateReadService()
	first, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{Page: 1}, permittedPayPalInvoiceTemplateRead())
	if err != nil {
		t.Fatalf("List(synthetic page=1) error = %v, want nil", err)
	}
	second, err := service.List(context.Background(), PayPalInvoiceTemplateReadQuery{Page: 2}, permittedPayPalInvoiceTemplateRead())
	if err != nil {
		t.Fatalf("List(synthetic page=2) error = %v, want nil", err)
	}
	if len(first.Templates) != PayPalInvoiceTemplateReadPageSize || !first.Receipt.HasMore || first.Templates[0].Reference == second.Templates[0].Reference ||
		len(second.Templates) != 2 || second.Receipt.HasMore {
		t.Fatalf("synthetic pages = %d/%t and %d/%t, want 10/true then 2/false with distinct references", len(first.Templates), first.Receipt.HasMore, len(second.Templates), second.Receipt.HasMore)
	}
}

func permittedPayPalInvoiceTemplateRead() PayPalInvoiceTemplateReadPermission {
	return PayPalInvoiceTemplateReadPermission{
		Operation: PayPalInvoiceTemplateReadOperation, ExactOAuthScope: PayPalInvoiceTemplateReadScope, ReadOnly: true, OwnerConfirmed: true,
	}
}

type recordingPayPalInvoiceTemplateReadProvider struct {
	queries []PayPalInvoiceTemplateProviderQuery
	errors  []error
	page    PayPalInvoiceTemplateProviderPage
}

func (provider *recordingPayPalInvoiceTemplateReadProvider) ListInvoiceTemplates(_ context.Context, query PayPalInvoiceTemplateProviderQuery) (PayPalInvoiceTemplateProviderPage, error) {
	provider.queries = append(provider.queries, query)
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalInvoiceTemplateProviderPage{}, err
		}
	}
	return provider.page, nil
}

type payPalInvoiceTemplateReadError struct {
	retryable bool
}

func (err payPalInvoiceTemplateReadError) Error() string {
	return "synthetic invoice-template read error"
}

func (err payPalInvoiceTemplateReadError) ReadRetryable() bool {
	return err.retryable
}
