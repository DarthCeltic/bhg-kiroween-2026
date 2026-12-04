package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalInvoiceListReadIsBoundedRedactedAndReceipted(t *testing.T) {
	now := time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC)
	provider := &recordingPayPalInvoiceReadProvider{listPage: PayPalInvoiceReadProviderPage{
		Invoices: []PayPalInvoiceReadRaw{syntheticPayPalInvoice(1), syntheticPayPalInvoice(2)}, TotalItems: 12, TotalPages: 3,
	}}
	service := newPayPalInvoiceReadTestService(provider, now)

	got, err := service.List(context.Background(), PayPalInvoiceListReadQuery{Page: 1}, permittedPayPalInvoiceRead(PayPalInvoiceListReadOperation))
	if err != nil {
		t.Fatalf("PayPalInvoiceReadService.List() error = %v, want nil", err)
	}
	if len(provider.listQueries) != 1 || provider.listQueries[0] != (PayPalInvoiceReadProviderQuery{
		Page: 1, PageSize: PayPalInvoiceReadPageSize, TotalRequired: true,
	}) {
		t.Fatalf("provider list query = %+v, want fixed page 1, size %d, totals enabled", provider.listQueries, PayPalInvoiceReadPageSize)
	}
	if !got.SyntheticOnly || got.Page != 1 || got.PageSize != PayPalInvoiceReadPageSize || !got.HasMore || len(got.Invoices) != 2 {
		t.Fatalf("list response = %+v, want two bounded synthetic rows and another page", got)
	}
	if got.Invoices[0].Label != "Invoice 001" || got.Invoices[0].InvoiceID != "SYNTHETIC-INVOICE-001" ||
		got.Permission.Operation != PayPalInvoiceListReadOperation || got.Permission.ProviderOperation != PayPalInvoiceListReadEndpoint ||
		got.Permission.ExactOAuthScope != PayPalInvoiceReadScope || got.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("list invoice/permission = %+v / %+v, want generic local row and unqualified exact read scope", got.Invoices[0], got.Permission)
	}
	if got.Receipt.Operation != PayPalInvoiceListReadOperation || got.Receipt.ProviderOperation != PayPalInvoiceListReadEndpoint ||
		got.Receipt.ExactOAuthScope != PayPalInvoiceReadScope || got.Receipt.ResultCount != 2 ||
		got.Receipt.MaximumResults != PayPalInvoiceReadPageSize || got.Receipt.Page != 1 || got.Receipt.ProviderAttempts != 1 ||
		got.Receipt.Provider != "deterministic_synthetic_fake" || !got.Receipt.SyntheticOnly || !got.Receipt.ReadOnly ||
		got.Receipt.ExternalProviderContacted || got.Receipt.ProviderWritesAttempted || !got.Receipt.HasMore {
		t.Fatalf("list receipt = %+v, want bounded synthetic no-contact/no-write response metadata", got.Receipt)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal list response: %v", err)
	}
	for _, private := range []string{
		"Synthetic Recipient", "recipient@example.test", "invoicer@example.test", "private synthetic memo", "private synthetic note",
		"private synthetic item", "example.test/private-invoice", "example.test/paypal", "action_links", "payment_url",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("invoice list exposed %q", private)
		}
	}
}

func TestPayPalInvoiceSearchReadUsesOnlyAllowlistedFilters(t *testing.T) {
	now := time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC)
	provider := &recordingPayPalInvoiceReadProvider{searchPage: invoiceReadPage(syntheticPayPalInvoice(3))}
	service := newPayPalInvoiceReadTestService(provider, now)
	query := PayPalInvoiceSearchReadQuery{Page: 1, Status: " paid ", InvoiceNumber: " BHG-SYNTHETIC-INV-003 "}

	got, err := service.Search(context.Background(), query, permittedPayPalInvoiceRead(PayPalInvoiceSearchReadOperation))
	if err != nil {
		t.Fatalf("PayPalInvoiceReadService.Search() error = %v, want nil", err)
	}
	wantQuery := PayPalInvoiceReadProviderQuery{
		Page: 1, PageSize: PayPalInvoiceReadPageSize, Status: "PAID", InvoiceNumber: "BHG-SYNTHETIC-INV-003", TotalRequired: true,
	}
	if len(provider.searchQueries) != 1 || provider.searchQueries[0] != wantQuery {
		t.Fatalf("provider search query = %+v, want allowlisted normalized filters %+v", provider.searchQueries, wantQuery)
	}
	if got.Permission.Operation != PayPalInvoiceSearchReadOperation || got.Permission.ProviderOperation != PayPalInvoiceSearchReadEndpoint ||
		got.Receipt.Operation != PayPalInvoiceSearchReadOperation || got.Receipt.ProviderOperation != PayPalInvoiceSearchReadEndpoint ||
		got.Receipt.QuerySHA256 == "" || strings.Contains(got.Receipt.QuerySHA256, "BHG-SYNTHETIC-INV-003") ||
		len(got.Invoices) != 1 || got.Invoices[0].Status != "PAID" {
		t.Fatalf("search response = %+v, want one safe matching row and digest-only query receipt", got)
	}
}

func TestPayPalInvoiceSearchReadRejectsMisboundResults(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		query PayPalInvoiceSearchReadQuery
		page  PayPalInvoiceReadProviderPage
	}{
		{
			name:  "status mismatch",
			query: PayPalInvoiceSearchReadQuery{Status: "PAID"},
			page:  invoiceReadPage(syntheticPayPalInvoice(1)),
		},
		{
			name:  "invoice number mismatch",
			query: PayPalInvoiceSearchReadQuery{InvoiceNumber: "BHG-SYNTHETIC-INV-003"},
			page:  invoiceReadPage(syntheticPayPalInvoice(2)),
		},
		{
			name:  "one matching and one mismatched row",
			query: PayPalInvoiceSearchReadQuery{Status: "PAID"},
			page:  invoiceReadPage(syntheticPayPalInvoice(3), syntheticPayPalInvoice(4)),
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingPayPalInvoiceReadProvider{searchPage: testCase.page}
			service := newPayPalInvoiceReadTestService(provider, time.Now().UTC())
			got, err := service.Search(context.Background(), testCase.query, permittedPayPalInvoiceRead(PayPalInvoiceSearchReadOperation))
			if !errors.Is(err, ErrPayPalInvoiceReadResult) {
				t.Fatalf("Search(misbound provider result) error = %v, want result validation error", err)
			}
			if len(got.Invoices) != 0 || got.Receipt.ReceiptID != "" || got.Permission.Operation != "" {
				t.Fatalf("Search(misbound provider result) = %+v, want no rows or receipt", got)
			}
			if len(provider.searchQueries) != 1 || len(provider.listQueries) != 0 || len(provider.showQueries) != 0 {
				t.Fatalf("provider calls = %+v, want one read-only search", provider)
			}
		})
	}
}

func TestPayPalInvoiceShowReadReturnsBoundedSummaryWithoutSensitiveFields(t *testing.T) {
	now := time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC)
	invoice := syntheticPayPalInvoice(1)
	provider := &recordingPayPalInvoiceReadProvider{showInvoice: invoice}
	service := newPayPalInvoiceReadTestService(provider, now)

	got, err := service.Show(context.Background(), PayPalInvoiceShowReadQuery{InvoiceID: invoice.InvoiceID}, permittedPayPalInvoiceRead(PayPalInvoiceShowReadOperation))
	if err != nil {
		t.Fatalf("PayPalInvoiceReadService.Show() error = %v, want nil", err)
	}
	if len(provider.showQueries) != 1 || provider.showQueries[0] != (PayPalInvoiceReadProviderQuery{InvoiceID: invoice.InvoiceID, PageSize: 1}) {
		t.Fatalf("provider detail query = %+v, want one exact synthetic invoice ID", provider.showQueries)
	}
	if !got.SyntheticOnly || got.Invoice.InvoiceID != invoice.InvoiceID || got.Invoice.InvoiceNumber != invoice.InvoiceNumber ||
		got.Invoice.Status != invoice.Status || got.Invoice.Currency != "USD" || got.Invoice.TotalAmount != invoice.TotalAmount ||
		len(got.Invoice.LineItems) != 1 || got.Invoice.LineItems[0].Label != "Line 01" {
		t.Fatalf("invoice show response = %+v, want bounded allowlisted details and generic line label", got)
	}
	if got.Permission.Operation != PayPalInvoiceShowReadOperation || got.Permission.ProviderOperation != PayPalInvoiceShowReadEndpoint ||
		got.Receipt.Operation != PayPalInvoiceShowReadOperation || got.Receipt.ProviderOperation != PayPalInvoiceShowReadEndpoint ||
		got.Receipt.ResultCount != 1 || got.Receipt.MaximumResults != 1 || got.Receipt.ExternalProviderContacted || got.Receipt.ProviderWritesAttempted {
		t.Fatalf("show permission/receipt = %+v / %+v, want exact one-record synthetic read", got.Permission, got.Receipt)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal show response: %v", err)
	}
	for _, private := range []string{
		"Synthetic Recipient", "recipient@example.test", "invoicer@example.test", "private synthetic memo", "private synthetic note",
		"private synthetic item", "example.test/private-invoice", "example.test/paypal", "action_links", "payment_url",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("invoice detail exposed %q", private)
		}
	}
}

func TestPayPalInvoiceReadRejectsWrongPermissionAndMalformedQueryBeforeProvider(t *testing.T) {
	provider := &recordingPayPalInvoiceReadProvider{}
	service := newPayPalInvoiceReadTestService(provider, time.Now().UTC())
	for _, permission := range []PayPalInvoiceReadPermission{
		{},
		{Operation: "paypal.invoice.send", ExactOAuthScope: PayPalInvoiceReadScope, ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalInvoiceListReadOperation, ExactOAuthScope: "https://uri.paypal.com/services/invoicing", ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalInvoiceListReadOperation, ExactOAuthScope: PayPalInvoiceReadScope, OwnerConfirmed: true},
		{Operation: PayPalInvoiceListReadOperation, ExactOAuthScope: PayPalInvoiceReadScope, ReadOnly: true},
	} {
		_, err := service.List(context.Background(), PayPalInvoiceListReadQuery{Page: 1}, permission)
		if !errors.Is(err, ErrPayPalInvoiceReadPermission) {
			t.Errorf("List(permission=%+v) error = %v, want permission error", permission, err)
		}
	}
	for _, page := range []int{-1, PayPalInvoiceReadMaxPage + 1} {
		_, err := service.List(context.Background(), PayPalInvoiceListReadQuery{Page: page}, permittedPayPalInvoiceRead(PayPalInvoiceListReadOperation))
		if !errors.Is(err, ErrPayPalInvoiceReadQuery) {
			t.Errorf("List(page=%d) error = %v, want query error", page, err)
		}
	}
	for _, query := range []PayPalInvoiceSearchReadQuery{
		{Page: 1},
		{Page: 1, Status: "UNKNOWN"},
		{Page: 1, Status: "PAID", InvoiceNumber: "SYNTHETIC-INVOICE-001"},
		{Page: PayPalInvoiceReadMaxPage + 1, Status: "PAID"},
	} {
		_, err := service.Search(context.Background(), query, permittedPayPalInvoiceRead(PayPalInvoiceSearchReadOperation))
		if !errors.Is(err, ErrPayPalInvoiceReadQuery) {
			t.Errorf("Search(query=%+v) error = %v, want query error", query, err)
		}
	}
	for _, invoiceID := range []string{"", "INV2-REAL-ID", "SYNTHETIC-INVOICE-013", "SYNTHETIC-INVOICE-001/pay"} {
		_, err := service.Show(context.Background(), PayPalInvoiceShowReadQuery{InvoiceID: invoiceID}, permittedPayPalInvoiceRead(PayPalInvoiceShowReadOperation))
		if !errors.Is(err, ErrPayPalInvoiceReadQuery) {
			t.Errorf("Show(invoiceID=%q) error = %v, want query error", invoiceID, err)
		}
	}
	if len(provider.listQueries)+len(provider.searchQueries)+len(provider.showQueries) != 0 {
		t.Fatalf("provider was called for invalid permission or query: %+v", provider)
	}
}

func TestPayPalInvoiceReadRejectsMalformedProviderResultsAndCancelledContext(t *testing.T) {
	valid := syntheticPayPalInvoice(1)
	for _, testCase := range []struct {
		name string
		page PayPalInvoiceReadProviderPage
	}{
		{name: "too many rows", page: PayPalInvoiceReadProviderPage{Invoices: make([]PayPalInvoiceReadRaw, PayPalInvoiceReadPageSize+1), TotalItems: PayPalInvoiceReadPageSize + 1, TotalPages: 2}},
		{name: "bad page count", page: PayPalInvoiceReadProviderPage{Invoices: []PayPalInvoiceReadRaw{valid}, TotalItems: 1, TotalPages: 2}},
		{name: "duplicate IDs", page: PayPalInvoiceReadProviderPage{Invoices: []PayPalInvoiceReadRaw{valid, valid}, TotalItems: 2, TotalPages: 1}},
		{name: "unsupported status", page: invoiceReadPage(mutateInvoiceRead(valid, func(invoice *PayPalInvoiceReadRaw) { invoice.Status = "SECRET" }))},
		{name: "bad total amount", page: invoiceReadPage(mutateInvoiceRead(valid, func(invoice *PayPalInvoiceReadRaw) { invoice.TotalAmount = "1e8" }))},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingPayPalInvoiceReadProvider{listPage: testCase.page}
			service := newPayPalInvoiceReadTestService(provider, time.Now().UTC())
			_, err := service.List(context.Background(), PayPalInvoiceListReadQuery{Page: 1}, permittedPayPalInvoiceRead(PayPalInvoiceListReadOperation))
			if !errors.Is(err, ErrPayPalInvoiceReadResult) {
				t.Fatalf("List(malformed fixture) error = %v, want result validation error", err)
			}
		})
	}
	provider := &recordingPayPalInvoiceReadProvider{showInvoice: mutateInvoiceRead(valid, func(invoice *PayPalInvoiceReadRaw) {
		invoice.InvoiceID = "SYNTHETIC-INVOICE-002"
	})}
	service := newPayPalInvoiceReadTestService(provider, time.Now().UTC())
	_, err := service.Show(context.Background(), PayPalInvoiceShowReadQuery{InvoiceID: valid.InvoiceID}, permittedPayPalInvoiceRead(PayPalInvoiceShowReadOperation))
	if !errors.Is(err, ErrPayPalInvoiceReadResult) {
		t.Errorf("Show(wrong provider ID) error = %v, want result validation error", err)
	}
	provider = &recordingPayPalInvoiceReadProvider{showInvoice: mutateInvoiceRead(valid, func(invoice *PayPalInvoiceReadRaw) {
		invoice.LineItems = make([]PayPalInvoiceReadRawLine, PayPalInvoiceReadMaxDetailLines+1)
	})}
	service = newPayPalInvoiceReadTestService(provider, time.Now().UTC())
	_, err = service.Show(context.Background(), PayPalInvoiceShowReadQuery{InvoiceID: valid.InvoiceID}, permittedPayPalInvoiceRead(PayPalInvoiceShowReadOperation))
	if !errors.Is(err, ErrPayPalInvoiceReadResult) {
		t.Errorf("Show(oversized details) error = %v, want result validation error", err)
	}
	provider = &recordingPayPalInvoiceReadProvider{}
	service = newPayPalInvoiceReadTestService(provider, time.Now().UTC())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = service.List(ctx, PayPalInvoiceListReadQuery{Page: 1}, permittedPayPalInvoiceRead(PayPalInvoiceListReadOperation))
	if !errors.Is(err, ErrPayPalInvoiceReadProvider) || len(provider.listQueries) != 0 {
		t.Errorf("List(cancelled) error=%v calls=%d, want fail before local provider read", err, len(provider.listQueries))
	}
}

func TestSyntheticPayPalInvoiceReadOnlyReturnsFixedFixtures(t *testing.T) {
	service := NewSyntheticPayPalInvoiceReadService()
	got, err := service.Show(context.Background(), PayPalInvoiceShowReadQuery{InvoiceID: PayPalInvoiceReadSyntheticFirstID}, permittedPayPalInvoiceRead(PayPalInvoiceShowReadOperation))
	if err != nil || !got.SyntheticOnly {
		t.Fatalf("Show(first local fixture) = %+v error=%v, want synthetic fixture", got, err)
	}
	_, err = service.Show(context.Background(), PayPalInvoiceShowReadQuery{InvoiceID: "SYNTHETIC-INVOICE-013"}, permittedPayPalInvoiceRead(PayPalInvoiceShowReadOperation))
	if !errors.Is(err, ErrPayPalInvoiceReadQuery) {
		t.Fatalf("Show(outside fixture allowlist) error = %v, want query rejection", err)
	}
}

func permittedPayPalInvoiceRead(operation string) PayPalInvoiceReadPermission {
	return PayPalInvoiceReadPermission{Operation: operation, ExactOAuthScope: PayPalInvoiceReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func newPayPalInvoiceReadTestService(provider *recordingPayPalInvoiceReadProvider, now time.Time) *PayPalInvoiceReadService {
	return &PayPalInvoiceReadService{provider: provider, now: func() time.Time { return now }}
}

func invoiceReadPage(invoices ...PayPalInvoiceReadRaw) PayPalInvoiceReadProviderPage {
	totalPages := 0
	if len(invoices) > 0 {
		totalPages = (len(invoices) + PayPalInvoiceReadPageSize - 1) / PayPalInvoiceReadPageSize
	}
	return PayPalInvoiceReadProviderPage{Invoices: invoices, TotalItems: len(invoices), TotalPages: totalPages}
}

func mutateInvoiceRead(invoice PayPalInvoiceReadRaw, mutate func(*PayPalInvoiceReadRaw)) PayPalInvoiceReadRaw {
	mutate(&invoice)
	return invoice
}

type recordingPayPalInvoiceReadProvider struct {
	listPage      PayPalInvoiceReadProviderPage
	searchPage    PayPalInvoiceReadProviderPage
	showInvoice   PayPalInvoiceReadRaw
	listQueries   []PayPalInvoiceReadProviderQuery
	searchQueries []PayPalInvoiceReadProviderQuery
	showQueries   []PayPalInvoiceReadProviderQuery
	listErr       error
	searchErr     error
	showErr       error
}

func (provider *recordingPayPalInvoiceReadProvider) ListInvoices(_ context.Context, query PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadProviderPage, error) {
	provider.listQueries = append(provider.listQueries, query)
	return provider.listPage, provider.listErr
}

func (provider *recordingPayPalInvoiceReadProvider) SearchInvoices(_ context.Context, query PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadProviderPage, error) {
	provider.searchQueries = append(provider.searchQueries, query)
	return provider.searchPage, provider.searchErr
}

func (provider *recordingPayPalInvoiceReadProvider) ShowInvoice(_ context.Context, query PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadRaw, error) {
	provider.showQueries = append(provider.showQueries, query)
	if provider.showErr != nil {
		return PayPalInvoiceReadRaw{}, provider.showErr
	}
	return provider.showInvoice, nil
}
