package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalRecurringInvoiceSeriesSearchReturnsBoundedRedactedSyntheticRows(t *testing.T) {
	provider := &fakePayPalRecurringInvoiceSeriesSearchProvider{}
	service := NewPayPalRecurringInvoiceSeriesSearchService(provider)
	service.now = func() time.Time { return time.Date(2026, time.November, 5, 20, 0, 0, 0, time.UTC) }
	result, err := service.Search(context.Background(), PayPalRecurringInvoiceSeriesSearchQuery{}, validPayPalRecurringInvoiceSeriesPermission())
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].Page != 1 || provider.queries[0].PageSize != PayPalRecurringInvoiceSeriesMaxResults || len(provider.queries[0].Statuses) != 0 {
		t.Fatalf("provider queries = %#v; want exact bounded first page and no status filter", provider.queries)
	}
	if result.State != "known" || !result.SyntheticOnly || result.FilterStatus != "" || result.Page != 1 || result.PageSize != 10 || !result.MayHaveMore || len(result.Series) != 3 {
		t.Fatalf("series search = %#v; want bounded synthetic first-page list", result)
	}
	if result.Series[0].Reference == "RI-SYNTHSERIES000001" || result.Series[0].Status != "ACTIVE" || result.Series[0].FrequencyUnit != "MONTH" || result.Series[0].FrequencyCount != 1 ||
		result.Series[0].TotalCycles == nil || *result.Series[0].TotalCycles != 12 || result.Series[0].CompletedCycles != 3 || result.Series[0].NextOccurrenceDate != "2026-12-01" {
		t.Fatalf("active row = %#v; want redacted ID and validated schedule metadata", result.Series[0])
	}
	if result.Series[1].Status != "DRAFT" || result.Series[1].TotalCycles != nil || result.Series[1].FrequencyUnit != "WEEK" ||
		result.Series[2].Status != "CANCELLED" || result.Series[2].TotalCycles == nil || *result.Series[2].TotalCycles != 4 {
		t.Fatalf("draft/cancelled rows = %#v; want optional cycle counts and supported lifecycle states", result.Series[1:])
	}
	if result.Permission.Operation != PayPalRecurringInvoiceSeriesSearchOperation || result.Permission.ProviderOperation != PayPalRecurringInvoiceSeriesSearchEndpoint ||
		!equalPayPalRecurringInvoiceSeriesScopes(result.Permission.DocumentedOAuthScopes, PayPalRecurringInvoiceSeriesSearchScopes()) ||
		result.Permission.ProviderPermissionState != "not_qualified" || result.Permission.Access != "read_only" {
		t.Fatalf("permission disclosure = %#v; want exact broad scope set and unqualified read boundary", result.Permission)
	}
	if result.Receipt.ResultCount != 3 || result.Receipt.Page != 1 || result.Receipt.PageSize != 10 || result.Receipt.Provider != "deterministic_synthetic_fake" ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Fatalf("receipt = %#v; want bounded synthetic no-contact/no-write receipt", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal redacted result: %v", err)
	}
	for _, private := range []string{"RI-SYNTHSERIES000001", "recipient@example.test", "Synthetic Recipient", "Synthetic service", "Synthetic note", "private-series", "api-m.paypal.com"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("response exposed private raw field %q", private)
		}
	}
}

func TestPayPalRecurringInvoiceSeriesSearchBindsStatusFilterAndReceipt(t *testing.T) {
	provider := &fakePayPalRecurringInvoiceSeriesSearchProvider{}
	service := NewPayPalRecurringInvoiceSeriesSearchService(provider)
	service.now = func() time.Time { return time.Date(2026, time.November, 5, 20, 0, 0, 0, time.UTC) }
	result, err := service.Search(context.Background(), PayPalRecurringInvoiceSeriesSearchQuery{Status: "DRAFT"}, validPayPalRecurringInvoiceSeriesPermission())
	if err != nil {
		t.Fatalf("Search(DRAFT) error = %v", err)
	}
	if len(provider.queries) != 1 || len(provider.queries[0].Statuses) != 1 || provider.queries[0].Statuses[0] != "DRAFT" || result.FilterStatus != "DRAFT" || result.Receipt.FilterStatus != "DRAFT" || len(result.Series) != 1 || result.Series[0].Status != "DRAFT" {
		t.Fatalf("status filter mismatch: queries=%#v result=%#v", provider.queries, result)
	}
	other, err := service.Search(context.Background(), PayPalRecurringInvoiceSeriesSearchQuery{Status: "ACTIVE"}, validPayPalRecurringInvoiceSeriesPermission())
	if err != nil {
		t.Fatalf("Search(ACTIVE) error = %v", err)
	}
	if result.Receipt.QuerySHA256 == other.Receipt.QuerySHA256 {
		t.Fatal("query receipt did not distinguish status filters")
	}
}

func TestPayPalRecurringInvoiceSeriesSearchReceiptBindsResult(t *testing.T) {
	queryDigest := strings.Repeat("a", 64)
	first := newPayPalRecurringInvoiceSeriesSearchReceipt("ACTIVE", queryDigest, strings.Repeat("b", 64), 1, time.Date(2026, time.November, 5, 20, 0, 0, 0, time.UTC))
	second := newPayPalRecurringInvoiceSeriesSearchReceipt("ACTIVE", queryDigest, strings.Repeat("c", 64), 1, first.CreatedAt)
	if first.QuerySHA256 != second.QuerySHA256 || first.ReceiptSHA256 == second.ReceiptSHA256 {
		t.Fatal("receipt digest must bind the exact result digest independently of the same query/time")
	}
}

func TestPayPalRecurringInvoiceSeriesSearchRequiresExactPermissionBeforeProvider(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalRecurringInvoiceSeriesSearchPermission
	}{
		{name: "missing owner confirmation", permission: PayPalRecurringInvoiceSeriesSearchPermission{Operation: PayPalRecurringInvoiceSeriesSearchOperation, DocumentedScopes: PayPalRecurringInvoiceSeriesSearchScopes(), ReadOnly: true}},
		{name: "missing read-only declaration", permission: PayPalRecurringInvoiceSeriesSearchPermission{Operation: PayPalRecurringInvoiceSeriesSearchOperation, DocumentedScopes: PayPalRecurringInvoiceSeriesSearchScopes(), OwnerConfirmed: true}},
		{name: "missing internal scope", permission: PayPalRecurringInvoiceSeriesSearchPermission{Operation: PayPalRecurringInvoiceSeriesSearchOperation, DocumentedScopes: []string{PayPalRecurringInvoiceSeriesInvoicesScope}, ReadOnly: true, OwnerConfirmed: true}},
		{name: "reordered scopes", permission: PayPalRecurringInvoiceSeriesSearchPermission{Operation: PayPalRecurringInvoiceSeriesSearchOperation, DocumentedScopes: []string{PayPalRecurringInvoiceSeriesInternalScope, PayPalRecurringInvoiceSeriesInvoicesScope}, ReadOnly: true, OwnerConfirmed: true}},
		{name: "extra scope", permission: PayPalRecurringInvoiceSeriesSearchPermission{Operation: PayPalRecurringInvoiceSeriesSearchOperation, DocumentedScopes: append(PayPalRecurringInvoiceSeriesSearchScopes(), "https://uri.paypal.com/services/payouts"), ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong operation", permission: PayPalRecurringInvoiceSeriesSearchPermission{Operation: "paypal.invoice.recurring.series.activate", DocumentedScopes: PayPalRecurringInvoiceSeriesSearchScopes(), ReadOnly: true, OwnerConfirmed: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalRecurringInvoiceSeriesSearchProvider{}
			service := NewPayPalRecurringInvoiceSeriesSearchService(provider)
			_, err := service.Search(context.Background(), PayPalRecurringInvoiceSeriesSearchQuery{}, testCase.permission)
			if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesPermission) || len(provider.queries) != 0 {
				t.Fatalf("Search() = %v; calls=%d; want permission rejection before provider", err, len(provider.queries))
			}
		})
	}
}

func TestPayPalRecurringInvoiceSeriesSearchRejectsInvalidFilterBeforeProvider(t *testing.T) {
	provider := &fakePayPalRecurringInvoiceSeriesSearchProvider{}
	service := NewPayPalRecurringInvoiceSeriesSearchService(provider)
	_, err := service.Search(context.Background(), PayPalRecurringInvoiceSeriesSearchQuery{Status: "PAUSED"}, validPayPalRecurringInvoiceSeriesPermission())
	if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesQuery) || len(provider.queries) != 0 {
		t.Fatalf("Search(invalid status) = %v; calls=%d; want query rejection before provider", err, len(provider.queries))
	}
}

func TestPayPalRecurringInvoiceSeriesSearchFailsClosedOnMalformedProviderRows(t *testing.T) {
	invalidTotal := -1
	tooManyCycles := 100
	wrongStatus := validPayPalRecurringSeriesRaw("STATUS", "ACTIVE")
	wrongStatus.Status = "PAUSED"
	wrongFrequency := validPayPalRecurringSeriesRaw("FREQ", "ACTIVE")
	wrongFrequency.Plan.FrequencyUnit = "HOUR"
	tooManyRows := make([]PayPalRecurringInvoiceSeriesRaw, PayPalRecurringInvoiceSeriesMaxResults+1)
	for index := range tooManyRows {
		tooManyRows[index] = validPayPalRecurringSeriesRaw(string(rune('A'+index)), "ACTIVE")
	}
	tests := []struct {
		name string
		rows []PayPalRecurringInvoiceSeriesRaw
	}{
		{name: "too many rows", rows: tooManyRows},
		{name: "duplicate id", rows: []PayPalRecurringInvoiceSeriesRaw{validPayPalRecurringSeriesRaw("DUP", "ACTIVE"), validPayPalRecurringSeriesRaw("DUP", "ACTIVE")}},
		{name: "malformed id", rows: []PayPalRecurringInvoiceSeriesRaw{{ID: "RI-short", Status: "ACTIVE", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "MONTH", FrequencyCount: 1}}}},
		{name: "unknown status", rows: []PayPalRecurringInvoiceSeriesRaw{wrongStatus}},
		{name: "unknown frequency", rows: []PayPalRecurringInvoiceSeriesRaw{wrongFrequency}},
		{name: "frequency below minimum", rows: []PayPalRecurringInvoiceSeriesRaw{{ID: "RI-SYNTHSERIES000001", Status: "ACTIVE", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "MONTH", FrequencyCount: 0}}}},
		{name: "frequency above maximum", rows: []PayPalRecurringInvoiceSeriesRaw{{ID: "RI-SYNTHSERIES000001", Status: "ACTIVE", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "MONTH", FrequencyCount: 53}}}},
		{name: "negative total cycles", rows: []PayPalRecurringInvoiceSeriesRaw{{ID: "RI-SYNTHSERIES000001", Status: "ACTIVE", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "MONTH", FrequencyCount: 1, TotalCycles: &invalidTotal}}}},
		{name: "total cycles above maximum", rows: []PayPalRecurringInvoiceSeriesRaw{{ID: "RI-SYNTHSERIES000001", Status: "ACTIVE", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "MONTH", FrequencyCount: 1, TotalCycles: &tooManyCycles}}}},
		{name: "malformed next occurrence date", rows: []PayPalRecurringInvoiceSeriesRaw{{ID: "RI-SYNTHSERIES000001", Status: "ACTIVE", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "MONTH", FrequencyCount: 1, NextOccurrenceDate: "2026-13-40"}}}},
		{name: "provider mismatches status filter", rows: []PayPalRecurringInvoiceSeriesRaw{validPayPalRecurringSeriesRaw("MISMATCH", "ACTIVE")}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalRecurringInvoiceSeriesSearchProvider{result: PayPalRecurringInvoiceSeriesProviderResult{Series: testCase.rows}}
			service := NewPayPalRecurringInvoiceSeriesSearchService(provider)
			query := PayPalRecurringInvoiceSeriesSearchQuery{}
			if testCase.name == "provider mismatches status filter" {
				query.Status = "DRAFT"
			}
			_, err := service.Search(context.Background(), query, validPayPalRecurringInvoiceSeriesPermission())
			if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesResult) {
				t.Fatalf("Search() error = %v; want malformed-result rejection", err)
			}
		})
	}
}

func TestPayPalRecurringInvoiceSeriesSearchCancellationAndProviderFailureFailClosed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &fakePayPalRecurringInvoiceSeriesSearchProvider{}
	service := NewPayPalRecurringInvoiceSeriesSearchService(provider)
	if _, err := service.Search(ctx, PayPalRecurringInvoiceSeriesSearchQuery{}, validPayPalRecurringInvoiceSeriesPermission()); !errors.Is(err, ErrPayPalRecurringInvoiceSeriesProvider) || len(provider.queries) != 0 {
		t.Fatalf("Search(canceled) = %v, calls=%d; want unavailable before provider", err, len(provider.queries))
	}
	provider.err = errors.New("sensitive upstream response details")
	_, err := service.Search(context.Background(), PayPalRecurringInvoiceSeriesSearchQuery{}, validPayPalRecurringInvoiceSeriesPermission())
	if !errors.Is(err, ErrPayPalRecurringInvoiceSeriesProvider) || strings.Contains(err.Error(), "sensitive upstream") {
		t.Fatalf("Search(provider error) = %v; want redacted unavailable result", err)
	}
}

func validPayPalRecurringInvoiceSeriesPermission() PayPalRecurringInvoiceSeriesSearchPermission {
	return PayPalRecurringInvoiceSeriesSearchPermission{
		Operation: PayPalRecurringInvoiceSeriesSearchOperation, DocumentedScopes: PayPalRecurringInvoiceSeriesSearchScopes(),
		ReadOnly: true, OwnerConfirmed: true,
	}
}

func validPayPalRecurringSeriesRaw(seed, status string) PayPalRecurringInvoiceSeriesRaw {
	id := seed
	if len(id) < 17 {
		id += strings.Repeat("0", 17-len(id))
	}
	return PayPalRecurringInvoiceSeriesRaw{ID: "RI-" + id[:17], Status: status, Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "MONTH", FrequencyCount: 1}}
}

type fakePayPalRecurringInvoiceSeriesSearchProvider struct {
	result  PayPalRecurringInvoiceSeriesProviderResult
	err     error
	queries []PayPalRecurringInvoiceSeriesProviderQuery
}

func (provider *fakePayPalRecurringInvoiceSeriesSearchProvider) SearchRecurringInvoiceSeries(_ context.Context, query PayPalRecurringInvoiceSeriesProviderQuery) (PayPalRecurringInvoiceSeriesProviderResult, error) {
	copyQuery := query
	copyQuery.Statuses = append([]string(nil), query.Statuses...)
	provider.queries = append(provider.queries, copyQuery)
	if provider.result.Series == nil && provider.err == nil {
		return syntheticPayPalRecurringInvoiceSeriesSearchProvider{}.SearchRecurringInvoiceSeries(context.Background(), query)
	}
	return provider.result, provider.err
}
