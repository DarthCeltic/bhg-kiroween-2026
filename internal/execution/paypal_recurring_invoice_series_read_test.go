package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalRecurringInvoiceSeriesReadReturnsExactSyntheticScheduleAndRedactsPrivateFields(t *testing.T) {
	provider := &fakePayPalRecurringInvoiceSeriesReadProvider{result: PayPalRecurringInvoiceSeriesDetailProviderResult{Series: syntheticRecurringSeriesReadRaw()}}
	service := NewPayPalRecurringInvoiceSeriesReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), PayPalRecurringInvoiceSeriesReadQuery{SeriesID: "RI-BHG1SYNTHETIC0001"}, validPayPalRecurringInvoiceSeriesReadPermission())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].SeriesID != "RI-BHG1SYNTHETIC0001" {
		t.Fatalf("provider query = %#v; want exact selected series", provider.queries)
	}
	if result.State != "known" || !result.SyntheticOnly || result.SeriesID != "RI-BHG1SYNTHETIC0001" || result.Status != "ACTIVE" {
		t.Fatalf("detail result = %#v", result)
	}
	if result.Schedule.FrequencyUnit != "MONTH" || result.Schedule.FrequencyCount != 1 || result.Schedule.StartDate != "2026-01-20" ||
		result.Schedule.TotalCycles == nil || *result.Schedule.TotalCycles != 12 || result.Schedule.CompletedCycles != 3 || result.Schedule.NextOccurrenceDate != "2026-12-01" {
		t.Errorf("schedule = %#v", result.Schedule)
	}
	if result.Amount.CurrencyCode != "USD" || result.Amount.Value != "12.00" {
		t.Errorf("amount = %#v", result.Amount)
	}
	if result.Permission.Access != "read_only" || !result.Permission.OwnerConfirmed || result.Permission.ProviderPermissionState != "not_qualified" ||
		!equalPayPalRecurringInvoiceSeriesReadScopes(result.Permission.DocumentedOAuthScopes, PayPalRecurringInvoiceSeriesReadScopes()) {
		t.Errorf("permission receipt = %#v", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted || result.Receipt.SeriesID != result.SeriesID {
		t.Errorf("read receipt = %#v", result.Receipt)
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
	for _, private := range []string{"private-recipient@example.test", "Synthetic Recipient", "Synthetic item", "ITEM-PRIVATE", "private note", "private terms", "private memo", "api-m.sandbox.paypal.com/private", "cancel", "activate", "delete"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized detail leaked private or write-link field %q", private)
		}
	}
}

func TestPayPalRecurringInvoiceSeriesReadRequiresExactBroadReadBoundary(t *testing.T) {
	base := validPayPalRecurringInvoiceSeriesReadPermission()
	cases := []struct {
		name       string
		permission PayPalRecurringInvoiceSeriesReadPermission
	}{
		{name: "wrong operation", permission: func() PayPalRecurringInvoiceSeriesReadPermission {
			value := base
			value.Operation = "paypal.invoice.recurring.series.activate"
			return value
		}()},
		{name: "scope inferred from invoice read", permission: func() PayPalRecurringInvoiceSeriesReadPermission {
			value := base
			value.DocumentedScopes = []string{"https://uri.paypal.com/services/invoicing/invoices/read"}
			return value
		}()},
		{name: "missing internal scope", permission: func() PayPalRecurringInvoiceSeriesReadPermission {
			value := base
			value.DocumentedScopes = value.DocumentedScopes[:1]
			return value
		}()},
		{name: "extra scope", permission: func() PayPalRecurringInvoiceSeriesReadPermission {
			value := base
			value.DocumentedScopes = append(value.DocumentedScopes, "https://uri.paypal.com/services/payouts")
			return value
		}()},
		{name: "reordered scopes", permission: func() PayPalRecurringInvoiceSeriesReadPermission {
			value := base
			value.DocumentedScopes[0], value.DocumentedScopes[1] = value.DocumentedScopes[1], value.DocumentedScopes[0]
			return value
		}()},
		{name: "not read only", permission: func() PayPalRecurringInvoiceSeriesReadPermission { value := base; value.ReadOnly = false; return value }()},
		{name: "unconfirmed", permission: func() PayPalRecurringInvoiceSeriesReadPermission {
			value := base
			value.OwnerConfirmed = false
			return value
		}()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalRecurringInvoiceSeriesReadProvider{}
			service := NewPayPalRecurringInvoiceSeriesReadService(provider)
			_, err := service.Read(context.Background(), PayPalRecurringInvoiceSeriesReadQuery{SeriesID: "RI-BHG1SYNTHETIC0001"}, testCase.permission)
			if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesReadPermission) {
				t.Fatalf("Read() error = %v; want permission error", err)
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called under invalid permission: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalRecurringInvoiceSeriesReadRejectsMalformedOrMismatchedIDsBeforeSafeResult(t *testing.T) {
	for _, seriesID := range []string{"", "ri-BHG1SYNTHETIC0001", "RI-BHG1SYNTHETIC0001 ", "RI-BHG1SYNTHETIC000", "RI-BHG1SYNTHETIC0001/activate"} {
		provider := &fakePayPalRecurringInvoiceSeriesReadProvider{}
		service := NewPayPalRecurringInvoiceSeriesReadService(provider)
		_, err := service.Read(context.Background(), PayPalRecurringInvoiceSeriesReadQuery{SeriesID: seriesID}, validPayPalRecurringInvoiceSeriesReadPermission())
		if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesReadQuery) {
			t.Errorf("Read(%q) error = %v; want query error", seriesID, err)
		}
		if len(provider.queries) != 0 {
			t.Errorf("provider called for invalid ID %q", seriesID)
		}
	}
	provider := &fakePayPalRecurringInvoiceSeriesReadProvider{result: PayPalRecurringInvoiceSeriesDetailProviderResult{Series: syntheticRecurringSeriesReadRaw()}}
	provider.result.Series.ID = "RI-BHG1SYNTHETIC0002"
	service := NewPayPalRecurringInvoiceSeriesReadService(provider)
	_, err := service.Read(context.Background(), PayPalRecurringInvoiceSeriesReadQuery{SeriesID: "RI-BHG1SYNTHETIC0001"}, validPayPalRecurringInvoiceSeriesReadPermission())
	if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesReadResult) {
		t.Fatalf("mismatched result ID error = %v; want result error", err)
	}
}

func TestPayPalRecurringInvoiceSeriesReadFailsClosedOnMalformedDetails(t *testing.T) {
	base := syntheticRecurringSeriesReadRaw()
	cases := []struct {
		name   string
		mutate func(*PayPalRecurringInvoiceSeriesDetailRaw)
	}{
		{name: "unknown status", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { value.Status = "SUSPENDED" }},
		{name: "unsupported frequency", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { value.FrequencyUnit = "HOUR" }},
		{name: "frequency above bound", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { value.FrequencyCount = 53 }},
		{name: "invalid start date", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { value.StartDate = "2026-02-30" }},
		{name: "invalid next date", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { value.NextOccurrenceDate = "2026-02-30" }},
		{name: "total cycles below completed", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { total := 2; value.TotalCycles = &total }},
		{name: "invalid currency", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { value.CurrencyCode = "US$" }},
		{name: "negative amount", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { value.Amount = "-1.00" }},
		{name: "malformed amount", mutate: func(value *PayPalRecurringInvoiceSeriesDetailRaw) { value.Amount = "1e3" }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			raw := base
			testCase.mutate(&raw)
			service := NewPayPalRecurringInvoiceSeriesReadService(&fakePayPalRecurringInvoiceSeriesReadProvider{result: PayPalRecurringInvoiceSeriesDetailProviderResult{Series: raw}})
			_, err := service.Read(context.Background(), PayPalRecurringInvoiceSeriesReadQuery{SeriesID: "RI-BHG1SYNTHETIC0001"}, validPayPalRecurringInvoiceSeriesReadPermission())
			if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesReadResult) {
				t.Fatalf("Read() error = %v; want result validation error", err)
			}
		})
	}
}

func TestPayPalRecurringInvoiceSeriesReadMapsNotFoundAndProviderFailure(t *testing.T) {
	service := NewSyntheticPayPalRecurringInvoiceSeriesReadService()
	_, err := service.Read(context.Background(), PayPalRecurringInvoiceSeriesReadQuery{SeriesID: "RI-BHG1SYNTHETIC0002"}, validPayPalRecurringInvoiceSeriesReadPermission())
	if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesReadNotFound) {
		t.Fatalf("missing synthetic ID error = %v; want not-found", err)
	}
	provider := &fakePayPalRecurringInvoiceSeriesReadProvider{err: errors.New("private provider error")}
	service = NewPayPalRecurringInvoiceSeriesReadService(provider)
	_, err = service.Read(context.Background(), PayPalRecurringInvoiceSeriesReadQuery{SeriesID: "RI-BHG1SYNTHETIC0001"}, validPayPalRecurringInvoiceSeriesReadPermission())
	if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesReadProvider) {
		t.Fatalf("provider failure error = %v; want generic unavailable", err)
	}
}

func validPayPalRecurringInvoiceSeriesReadPermission() PayPalRecurringInvoiceSeriesReadPermission {
	return PayPalRecurringInvoiceSeriesReadPermission{
		Operation:        PayPalRecurringInvoiceSeriesReadOperation,
		DocumentedScopes: PayPalRecurringInvoiceSeriesReadScopes(),
		ReadOnly:         true, OwnerConfirmed: true,
	}
}

func syntheticRecurringSeriesReadRaw() PayPalRecurringInvoiceSeriesDetailRaw {
	totalCycles := 12
	return PayPalRecurringInvoiceSeriesDetailRaw{
		ID: "RI-BHG1SYNTHETIC0001", Status: "ACTIVE", FrequencyUnit: "MONTH", FrequencyCount: 1,
		StartDate: "2026-01-20", TotalCycles: &totalCycles, CompletedCycles: 3, NextOccurrenceDate: "2026-12-01",
		CurrencyCode: "USD", Amount: "12.00", CreatedAt: "2026-01-20T09:55:09Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientNames: []string{"Synthetic Recipient"}, RecipientEmails: []string{"private-recipient@example.test"},
		ItemNames: []string{"Synthetic item"}, ItemIDs: []string{"ITEM-PRIVATE"}, Notes: "private note",
		TermsAndConditions: "private terms", Memo: "private memo",
		Links: []PayPalRecurringInvoiceSeriesDetailRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "cancel", Method: "POST"}},
	}
}

type fakePayPalRecurringInvoiceSeriesReadProvider struct {
	queries []PayPalRecurringInvoiceSeriesDetailProviderQuery
	result  PayPalRecurringInvoiceSeriesDetailProviderResult
	err     error
}

func (provider *fakePayPalRecurringInvoiceSeriesReadProvider) GetRecurringInvoiceSeries(_ context.Context, query PayPalRecurringInvoiceSeriesDetailProviderQuery) (PayPalRecurringInvoiceSeriesDetailProviderResult, error) {
	provider.queries = append(provider.queries, query)
	return provider.result, provider.err
}
