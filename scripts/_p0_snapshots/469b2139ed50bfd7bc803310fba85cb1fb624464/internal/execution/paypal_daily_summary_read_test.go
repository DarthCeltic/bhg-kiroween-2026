package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalDailySummaryReadReturnsBoundedSyntheticProjection(t *testing.T) {
	service := NewSyntheticPayPalDailySummaryReadService()
	service.now = func() time.Time { return time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), PayPalDailySummaryReadQuery{
		FromDate: "2026-11-01", ToDate: "2026-11-04", Locale: "EN_us",
	}, validPayPalDailySummaryReadPermission())
	if err != nil {
		t.Fatalf("Read(synthetic daily summary) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.FromDate != "2026-11-01" || result.ToDate != "2026-11-04" || result.Locale != "en_US" || len(result.Currencies) != 2 {
		t.Fatalf("daily summary response header = %+v, want bounded synthetic range and two currencies", result)
	}
	if result.Permission.Operation != PayPalDailySummaryReadOperation || result.Permission.ExactOAuthScope != PayPalDailySummaryReadScope ||
		result.Permission.Access != "read_only" || !result.Permission.OwnerConfirmed || result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("daily summary permission receipt = %+v, want exact unqualified read scope", result.Permission)
	}
	if result.Currencies[0].CurrencyCode != "USD" || len(result.Currencies[0].Rows) != 2 || result.Currencies[0].Rows[0][0] != "2026-11-03" ||
		result.Currencies[0].Rows[0][1] != "PAYMENT" || result.Currencies[0].Rows[0][2] != "2" || result.Currencies[0].Rows[0][3] != "125.00" {
		t.Fatalf("synthetic USD summary = %+v, want fixed illustrative projection", result.Currencies[0])
	}
	if result.Receipt.Operation != PayPalDailySummaryReadOperation || result.Receipt.ExactOAuthScope != PayPalDailySummaryReadScope ||
		!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.Provider != "deterministic_synthetic_fake" || result.Receipt.CurrencyCount != 2 || result.Receipt.ResultRows != 3 ||
		result.Receipt.MaximumCurrencies != PayPalDailySummaryReadMaxCurrencies || result.Receipt.MaximumRowsPerCurrency != PayPalDailySummaryReadMaxRowsPerCurrency {
		t.Fatalf("daily summary receipt = %+v, want response-only no-call read receipt", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal daily summary response: %v", err)
	}
	for _, forbidden := range []string{"account_id", "email_address", "debug_id", "access_token"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("daily summary response disclosed field %q", forbidden)
		}
	}
}

func TestPayPalDailySummaryReadRequiresExactPermission(t *testing.T) {
	service := NewSyntheticPayPalDailySummaryReadService()
	tests := []struct {
		name       string
		permission PayPalDailySummaryReadPermission
	}{
		{name: "operation mismatch", permission: PayPalDailySummaryReadPermission{Operation: "paypal.transaction.search", ExactOAuthScope: PayPalDailySummaryReadScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "scope mismatch", permission: PayPalDailySummaryReadPermission{Operation: PayPalDailySummaryReadOperation, ExactOAuthScope: "https://uri.paypal.com/services/reporting/search/read", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read only", permission: PayPalDailySummaryReadPermission{Operation: PayPalDailySummaryReadOperation, ExactOAuthScope: PayPalDailySummaryReadScope, OwnerConfirmed: true}},
		{name: "owner not confirmed", permission: PayPalDailySummaryReadPermission{Operation: PayPalDailySummaryReadOperation, ExactOAuthScope: PayPalDailySummaryReadScope, ReadOnly: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Read(context.Background(), validPayPalDailySummaryReadQuery(), testCase.permission)
			if !errors.Is(err, ErrPayPalDailySummaryReadPermission) {
				t.Fatalf("Read(permission) error = %v, want ErrPayPalDailySummaryReadPermission", err)
			}
		})
	}
}

func TestPayPalDailySummaryReadRejectsInvalidOrUnboundedQueriesBeforeProviderCall(t *testing.T) {
	provider := &fakePayPalDailySummaryReadProvider{page: validPayPalDailySummaryProviderPage()}
	service := NewPayPalDailySummaryReadService(provider)
	tests := []struct {
		name  string
		query PayPalDailySummaryReadQuery
	}{
		{name: "impossible date", query: PayPalDailySummaryReadQuery{FromDate: "2026-02-30", ToDate: "2026-03-01", Locale: "en-US"}},
		{name: "reversed range", query: PayPalDailySummaryReadQuery{FromDate: "2026-11-05", ToDate: "2026-11-04", Locale: "en-US"}},
		{name: "range exceeds 31 days", query: PayPalDailySummaryReadQuery{FromDate: "2026-10-01", ToDate: "2026-11-04", Locale: "en-US"}},
		{name: "locale invalid", query: PayPalDailySummaryReadQuery{FromDate: "2026-11-01", ToDate: "2026-11-04", Locale: "en-UnitedStates"}},
		{name: "locale missing", query: PayPalDailySummaryReadQuery{FromDate: "2026-11-01", ToDate: "2026-11-04"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Read(context.Background(), testCase.query, validPayPalDailySummaryReadPermission())
			if !errors.Is(err, ErrPayPalDailySummaryReadQuery) {
				t.Fatalf("Read(query) error = %v, want ErrPayPalDailySummaryReadQuery", err)
			}
		})
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls = %d after invalid queries, want 0", provider.calls)
	}
}

func TestPayPalDailySummaryReadRejectsMalformedProviderData(t *testing.T) {
	valid := validPayPalDailySummaryProviderPage()
	tests := []struct {
		name   string
		mutate func(*PayPalDailySummaryProviderPage)
	}{
		{name: "currency summary count mismatch", mutate: func(page *PayPalDailySummaryProviderPage) { page.Summaries = page.Summaries[:1] }},
		{name: "provider reports another page", mutate: func(page *PayPalDailySummaryProviderPage) { page.HasMore = true }},
		{name: "currency identifier", mutate: func(page *PayPalDailySummaryProviderPage) { page.Currencies[0] = "SYNTHETIC-ACCOUNT-001" }},
		{name: "duplicate currency", mutate: func(page *PayPalDailySummaryProviderPage) { page.Currencies[1] = page.Currencies[0] }},
		{name: "unapproved activity label", mutate: func(page *PayPalDailySummaryProviderPage) { page.Summaries[0].Activities[0] = "Alice" }},
		{name: "free text in a row", mutate: func(page *PayPalDailySummaryProviderPage) {
			page.Summaries[0].Data[0][3] = "contact person at customer@example.invalid"
		}},
		{name: "date outside requested range", mutate: func(page *PayPalDailySummaryProviderPage) { page.Summaries[0].Data[0][0] = "2026-10-31" }},
		{name: "oversized cell", mutate: func(page *PayPalDailySummaryProviderPage) { page.Summaries[0].Data[0][3] = strings.Repeat("9", 33) }},
		{name: "excessive cells", mutate: func(page *PayPalDailySummaryProviderPage) {
			page.Summaries[0].Data[0] = append(page.Summaries[0].Data[0], "1", "2", "3", "4", "5")
		}},
		{name: "oversized currency list", mutate: func(page *PayPalDailySummaryProviderPage) {
			page.Currencies = append(page.Currencies, "GBP", "CAD", "AUD", "JPY", "CHF", "NZD", "SGD")
			page.Summaries = append(page.Summaries, make([]PayPalDailySummaryProviderSummary, 7)...)
			for i := 2; i < len(page.Summaries); i++ {
				page.Summaries[i] = validPayPalDailySummaryProviderPage().Summaries[0]
			}
		}},
		{name: "too many daily rows", mutate: func(page *PayPalDailySummaryProviderPage) {
			page.Summaries[0].Data = make([][]string, PayPalDailySummaryReadMaxRowsPerCurrency+1)
			for i := range page.Summaries[0].Data {
				page.Summaries[0].Data[i] = []string{"2026-11-03", "PAYMENT", "1", "1.00"}
			}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			page := clonePayPalDailySummaryProviderPage(valid)
			testCase.mutate(&page)
			service := NewPayPalDailySummaryReadService(&fakePayPalDailySummaryReadProvider{page: page})
			_, err := service.Read(context.Background(), validPayPalDailySummaryReadQuery(), validPayPalDailySummaryReadPermission())
			if !errors.Is(err, ErrPayPalDailySummaryReadResult) {
				t.Fatalf("Read(malformed page) error = %v, want ErrPayPalDailySummaryReadResult", err)
			}
		})
	}
}

func TestPayPalDailySummaryReadRetriesOnlyExplicitlyRetryableReadFailures(t *testing.T) {
	transient := &retryablePayPalDailySummaryError{}
	provider := &fakePayPalDailySummaryReadProvider{errors: []error{transient}, page: validPayPalDailySummaryProviderPage()}
	service := NewPayPalDailySummaryReadService(provider)
	if _, err := service.Read(context.Background(), validPayPalDailySummaryReadQuery(), validPayPalDailySummaryReadPermission()); err != nil {
		t.Fatalf("Read(retryable failure) error = %v, want nil", err)
	}
	if provider.calls != 2 {
		t.Fatalf("provider calls = %d after retryable read failure, want 2", provider.calls)
	}

	provider = &fakePayPalDailySummaryReadProvider{errors: []error{errors.New("private provider error")}, page: validPayPalDailySummaryProviderPage()}
	service = NewPayPalDailySummaryReadService(provider)
	if _, err := service.Read(context.Background(), validPayPalDailySummaryReadQuery(), validPayPalDailySummaryReadPermission()); !errors.Is(err, ErrPayPalDailySummaryReadProvider) {
		t.Fatalf("Read(non-retryable failure) error = %v, want ErrPayPalDailySummaryReadProvider", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d after non-retryable read failure, want 1", provider.calls)
	}
}

func validPayPalDailySummaryReadPermission() PayPalDailySummaryReadPermission {
	return PayPalDailySummaryReadPermission{Operation: PayPalDailySummaryReadOperation, ExactOAuthScope: PayPalDailySummaryReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func validPayPalDailySummaryReadQuery() PayPalDailySummaryReadQuery {
	return PayPalDailySummaryReadQuery{FromDate: "2026-11-01", ToDate: "2026-11-04", Locale: "en-US"}
}

func validPayPalDailySummaryProviderPage() PayPalDailySummaryProviderPage {
	return PayPalDailySummaryProviderPage{
		Currencies: []string{"USD", "EUR"},
		Summaries: []PayPalDailySummaryProviderSummary{
			{Activities: []string{"PAYMENT", "REFUND"}, Data: [][]string{{"2026-11-03", "PAYMENT", "2", "125.00"}, {"2026-11-04", "REFUND", "1", "15.00"}}},
			{Activities: []string{"PAYMENT"}, Data: [][]string{{"2026-11-03", "PAYMENT", "1", "80.00"}}},
		},
	}
}

func clonePayPalDailySummaryProviderPage(page PayPalDailySummaryProviderPage) PayPalDailySummaryProviderPage {
	clone := PayPalDailySummaryProviderPage{Currencies: append([]string(nil), page.Currencies...), HasMore: page.HasMore}
	clone.Summaries = make([]PayPalDailySummaryProviderSummary, len(page.Summaries))
	for index, summary := range page.Summaries {
		clone.Summaries[index].Activities = append([]string(nil), summary.Activities...)
		clone.Summaries[index].Data = make([][]string, len(summary.Data))
		for rowIndex, row := range summary.Data {
			clone.Summaries[index].Data[rowIndex] = append([]string(nil), row...)
		}
	}
	return clone
}

type fakePayPalDailySummaryReadProvider struct {
	page   PayPalDailySummaryProviderPage
	errors []error
	calls  int
}

func (provider *fakePayPalDailySummaryReadProvider) ReadDailySummary(_ context.Context, query PayPalDailySummaryProviderQuery) (PayPalDailySummaryProviderPage, error) {
	provider.calls++
	if query.MaximumCurrencies != PayPalDailySummaryReadMaxCurrencies || query.MaximumRowsPerCurrency != PayPalDailySummaryReadMaxRowsPerCurrency ||
		query.MaximumActivities != PayPalDailySummaryReadMaxActivities || query.MaximumCellsPerRow != PayPalDailySummaryReadMaxCellsPerRow {
		return PayPalDailySummaryProviderPage{}, ErrPayPalDailySummaryReadQuery
	}
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalDailySummaryProviderPage{}, err
		}
	}
	return clonePayPalDailySummaryProviderPage(provider.page), nil
}

type retryablePayPalDailySummaryError struct{}

func (*retryablePayPalDailySummaryError) Error() string       { return "temporary synthetic read failure" }
func (*retryablePayPalDailySummaryError) ReadRetryable() bool { return true }
