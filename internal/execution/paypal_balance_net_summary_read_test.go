package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalBalanceNetSummaryReadReturnsBoundedSyntheticAdvisory(t *testing.T) {
	service := NewSyntheticPayPalBalanceNetSummaryReadService()
	service.now = func() time.Time { return time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), validPayPalBalanceNetSummaryReadQuery(), validPayPalBalanceNetSummaryReadPermission())
	if err != nil {
		t.Fatalf("Read(synthetic balance/net summary) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.FromDate != "2026-11-01" || result.ToDate != "2026-11-04" || result.Locale != "en-US" ||
		result.LastRefreshDate != "2026-11-04" || !result.ReconciliationPassed || len(result.BalanceSummaryRows) != 2 || len(result.NetActivity) != 2 {
		t.Fatalf("balance/net summary result = %+v, want bounded synthetic advisory", result)
	}
	if result.Permission.Operation != PayPalBalanceNetSummaryReadOperation || result.Permission.ExactOAuthScope != PayPalBalanceNetSummaryReadScope ||
		result.Permission.Access != "read_only" || !result.Permission.OwnerConfirmed || result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("balance/net summary permission = %+v, want exact unqualified read scope", result.Permission)
	}
	if result.NetActivity[0].CurrencyCode != "USD" || result.NetActivity[0].NetActivitySum != "125.00" || result.NetActivity[0].FeeSum != "3.75" ||
		result.NetActivity[0].ActivityDetailRows != 2 || result.Receipt.CurrencyCount != 2 || result.Receipt.BalanceRows != 2 || result.Receipt.ActivityDetailRows != 3 {
		t.Fatalf("synthetic net activity/receipt = %+v / %+v, want redacted per-currency totals and row counts", result.NetActivity[0], result.Receipt)
	}
	if result.Receipt.Operation != PayPalBalanceNetSummaryReadOperation || result.Receipt.ExactOAuthScope != PayPalBalanceNetSummaryReadScope ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.Provider != "deterministic_synthetic_fake" {
		t.Fatalf("balance/net summary receipt = %+v, want fake-only no-write receipt", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal balance/net summary: %v", err)
	}
	for _, forbidden := range []string{"account_id", "email_address", "debug_id", "access_token", "activity_details"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("balance/net summary disclosed %q", forbidden)
		}
	}
}

func TestPayPalBalanceNetSummaryReadPreservesProviderReconciliationFlagAsAdvisory(t *testing.T) {
	page := validPayPalBalanceNetSummaryProviderPage()
	reconciled := false
	page.ReconciliationPassed = &reconciled
	service := NewPayPalBalanceNetSummaryReadService(&fakePayPalBalanceNetSummaryReadProvider{page: page})
	result, err := service.Read(context.Background(), validPayPalBalanceNetSummaryReadQuery(), validPayPalBalanceNetSummaryReadPermission())
	if err != nil {
		t.Fatalf("Read(reconciliation false) error = %v, want nil advisory result", err)
	}
	if result.ReconciliationPassed {
		t.Fatal("ReconciliationPassed = true, want provider's false signal preserved for owner review")
	}
}

func TestPayPalBalanceNetSummaryReadNormalizesAndBoundsProviderQuery(t *testing.T) {
	provider := &fakePayPalBalanceNetSummaryReadProvider{page: validPayPalBalanceNetSummaryProviderPage()}
	service := NewPayPalBalanceNetSummaryReadService(provider)
	_, err := service.Read(context.Background(), PayPalBalanceNetSummaryReadQuery{
		FromDate: "2026-11-01", ToDate: "2026-11-04", Locale: "EN_us",
	}, validPayPalBalanceNetSummaryReadPermission())
	if err != nil {
		t.Fatalf("Read(normalized query) error = %v, want nil", err)
	}
	if provider.lastQuery.FromDate != "2026-11-01" || provider.lastQuery.ToDate != "2026-11-04" || provider.lastQuery.Locale != "en_US" ||
		provider.lastQuery.MaximumCurrencies != PayPalBalanceNetSummaryReadMaxCurrencies ||
		provider.lastQuery.MaximumRowsPerCurrency != PayPalBalanceNetSummaryReadMaxRowsPerCurrency || provider.lastQuery.MaximumColumns != PayPalBalanceNetSummaryReadMaxColumns {
		t.Fatalf("provider query = %+v, want normalized bounded range and row limits", provider.lastQuery)
	}
}

func TestPayPalBalanceNetSummaryReadRequiresExactPermission(t *testing.T) {
	service := NewSyntheticPayPalBalanceNetSummaryReadService()
	tests := []struct {
		name       string
		permission PayPalBalanceNetSummaryReadPermission
	}{
		{name: "wrong operation", permission: PayPalBalanceNetSummaryReadPermission{Operation: "paypal.balance.read", ExactOAuthScope: PayPalBalanceNetSummaryReadScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong scope", permission: PayPalBalanceNetSummaryReadPermission{Operation: PayPalBalanceNetSummaryReadOperation, ExactOAuthScope: "https://uri.paypal.com/services/reporting/balances/read", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read only", permission: PayPalBalanceNetSummaryReadPermission{Operation: PayPalBalanceNetSummaryReadOperation, ExactOAuthScope: PayPalBalanceNetSummaryReadScope, OwnerConfirmed: true}},
		{name: "owner not confirmed", permission: PayPalBalanceNetSummaryReadPermission{Operation: PayPalBalanceNetSummaryReadOperation, ExactOAuthScope: PayPalBalanceNetSummaryReadScope, ReadOnly: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Read(context.Background(), validPayPalBalanceNetSummaryReadQuery(), testCase.permission)
			if !errors.Is(err, ErrPayPalBalanceNetSummaryReadPermission) {
				t.Fatalf("Read(permission) error = %v, want ErrPayPalBalanceNetSummaryReadPermission", err)
			}
		})
	}
}

func TestPayPalBalanceNetSummaryReadRejectsInvalidQueriesBeforeProviderCall(t *testing.T) {
	provider := &fakePayPalBalanceNetSummaryReadProvider{page: validPayPalBalanceNetSummaryProviderPage()}
	service := NewPayPalBalanceNetSummaryReadService(provider)
	tests := []struct {
		name  string
		query PayPalBalanceNetSummaryReadQuery
	}{
		{name: "impossible date", query: PayPalBalanceNetSummaryReadQuery{FromDate: "2026-02-30", ToDate: "2026-03-01", Locale: "en-US"}},
		{name: "reversed range", query: PayPalBalanceNetSummaryReadQuery{FromDate: "2026-11-05", ToDate: "2026-11-04", Locale: "en-US"}},
		{name: "over 31 days", query: PayPalBalanceNetSummaryReadQuery{FromDate: "2026-10-01", ToDate: "2026-11-04", Locale: "en-US"}},
		{name: "invalid locale", query: PayPalBalanceNetSummaryReadQuery{FromDate: "2026-11-01", ToDate: "2026-11-04", Locale: "en-UnitedStates"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Read(context.Background(), testCase.query, validPayPalBalanceNetSummaryReadPermission())
			if !errors.Is(err, ErrPayPalBalanceNetSummaryReadQuery) {
				t.Fatalf("Read(query) error = %v, want ErrPayPalBalanceNetSummaryReadQuery", err)
			}
		})
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls for invalid queries = %d, want 0", provider.calls)
	}
}

func TestPayPalBalanceNetSummaryReadRejectsMalformedProviderResults(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*PayPalBalanceNetSummaryProviderPage)
	}{
		{name: "missing reconciliation flag", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.ReconciliationPassed = nil }},
		{name: "invalid refresh date", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.LastRefreshDate = "2026-02-30" }},
		{name: "incomplete result", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.HasMore = true }},
		{name: "unrecognized balance column", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.BalanceSummary.Columns[0] = "ACCOUNTNAME" }},
		{name: "row column mismatch", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.BalanceSummary.Data[0] = []string{"USD"} }},
		{name: "unknown currency in balance table", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.BalanceSummary.Data[0][0] = "ZZZ" }},
		{name: "number in balance currency column", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.BalanceSummary.Data[0][0] = "123" }},
		{name: "currency in balance amount column", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.BalanceSummary.Data[0][1] = "USD" }},
		{name: "free text balance cell", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.BalanceSummary.Data[0][1] = "Customer Alice" }},
		{name: "unrecognized activity column", mutate: func(page *PayPalBalanceNetSummaryProviderPage) { page.NetActivity.Columns[0] = "CUSTOMER" }},
		{name: "activity/currency mismatch", mutate: func(page *PayPalBalanceNetSummaryProviderPage) {
			page.NetActivity.Activities = page.NetActivity.Activities[:1]
		}},
		{name: "unapproved activity detail", mutate: func(page *PayPalBalanceNetSummaryProviderPage) {
			page.NetActivity.Activities[0].ActivityDetails[0][0] = "Alice"
		}},
		{name: "wrong detail columns", mutate: func(page *PayPalBalanceNetSummaryProviderPage) {
			page.NetActivity.Activities[0].ActivityDetails[0] = []string{"PAYMENT", "2"}
		}},
		{name: "invalid amount", mutate: func(page *PayPalBalanceNetSummaryProviderPage) {
			page.NetActivity.Activities[0].NetActivitySum = "125 dollars"
		}},
		{name: "too many details", mutate: func(page *PayPalBalanceNetSummaryProviderPage) {
			page.NetActivity.Activities[0].ActivityDetails = make([][]string, PayPalBalanceNetSummaryReadMaxRowsPerCurrency+1)
		}},
		{name: "too many balance rows", mutate: func(page *PayPalBalanceNetSummaryProviderPage) {
			page.BalanceSummary.Data = make([][]string, PayPalBalanceNetSummaryReadMaxCurrencies+1)
		}},
		{name: "duplicate currency", mutate: func(page *PayPalBalanceNetSummaryProviderPage) {
			page.NetActivity.Currencies[1] = page.NetActivity.Currencies[0]
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			page := clonePayPalBalanceNetSummaryProviderPage(validPayPalBalanceNetSummaryProviderPage())
			testCase.mutate(&page)
			service := NewPayPalBalanceNetSummaryReadService(&fakePayPalBalanceNetSummaryReadProvider{page: page})
			_, err := service.Read(context.Background(), validPayPalBalanceNetSummaryReadQuery(), validPayPalBalanceNetSummaryReadPermission())
			if !errors.Is(err, ErrPayPalBalanceNetSummaryReadResult) {
				t.Fatalf("Read(malformed page) error = %v, want ErrPayPalBalanceNetSummaryReadResult", err)
			}
		})
	}
}

func TestPayPalBalanceNetSummaryReadRetriesOnlyRetryableReads(t *testing.T) {
	provider := &fakePayPalBalanceNetSummaryReadProvider{errors: []error{retryableBalanceNetSummaryError{}}, page: validPayPalBalanceNetSummaryProviderPage()}
	service := NewPayPalBalanceNetSummaryReadService(provider)
	if _, err := service.Read(context.Background(), validPayPalBalanceNetSummaryReadQuery(), validPayPalBalanceNetSummaryReadPermission()); err != nil {
		t.Fatalf("Read(retryable failure) error = %v, want nil", err)
	}
	if provider.calls != 2 {
		t.Fatalf("provider calls for retryable failure = %d, want 2", provider.calls)
	}
	provider = &fakePayPalBalanceNetSummaryReadProvider{errors: []error{errors.New("private provider error")}, page: validPayPalBalanceNetSummaryProviderPage()}
	service = NewPayPalBalanceNetSummaryReadService(provider)
	if _, err := service.Read(context.Background(), validPayPalBalanceNetSummaryReadQuery(), validPayPalBalanceNetSummaryReadPermission()); !errors.Is(err, ErrPayPalBalanceNetSummaryReadProvider) {
		t.Fatalf("Read(nonretryable failure) error = %v, want ErrPayPalBalanceNetSummaryReadProvider", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls for nonretryable failure = %d, want 1", provider.calls)
	}
}

func validPayPalBalanceNetSummaryReadQuery() PayPalBalanceNetSummaryReadQuery {
	return PayPalBalanceNetSummaryReadQuery{FromDate: "2026-11-01", ToDate: "2026-11-04", Locale: "en-US"}
}

func validPayPalBalanceNetSummaryReadPermission() PayPalBalanceNetSummaryReadPermission {
	return PayPalBalanceNetSummaryReadPermission{Operation: PayPalBalanceNetSummaryReadOperation, ExactOAuthScope: PayPalBalanceNetSummaryReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func validPayPalBalanceNetSummaryProviderPage() PayPalBalanceNetSummaryProviderPage {
	reconciled := true
	return PayPalBalanceNetSummaryProviderPage{
		LastRefreshDate:      "2026-11-04",
		ReconciliationPassed: &reconciled,
		BalanceSummary: PayPalBalanceNetSummaryProviderTable{
			Columns: []string{"CURRENCY", "BALANCE"},
			Data:    [][]string{{"USD", "110.00"}, {"EUR", "80.00"}},
		},
		NetActivity: PayPalBalanceNetSummaryProviderActivity{
			Currencies: []string{"USD", "EUR"},
			Columns:    []string{"ACTIVITY", "COUNT", "AMOUNT"},
			Activities: []PayPalBalanceNetSummaryProviderCurrencyActivity{
				{NetActivitySum: "125.00", FeeSum: "3.75", ActivityDetails: [][]string{{"PAYMENT", "2", "125.00"}, {"REFUND", "1", "15.00"}}},
				{NetActivitySum: "80.00", FeeSum: "2.10", ActivityDetails: [][]string{{"PAYMENT", "1", "80.00"}}},
			},
		},
	}
}

func clonePayPalBalanceNetSummaryProviderPage(page PayPalBalanceNetSummaryProviderPage) PayPalBalanceNetSummaryProviderPage {
	clone := page
	if page.ReconciliationPassed != nil {
		reconciled := *page.ReconciliationPassed
		clone.ReconciliationPassed = &reconciled
	}
	clone.BalanceSummary.Columns = append([]string(nil), page.BalanceSummary.Columns...)
	clone.BalanceSummary.Data = clonePayPalSummaryRows(page.BalanceSummary.Data)
	clone.NetActivity.Currencies = append([]string(nil), page.NetActivity.Currencies...)
	clone.NetActivity.Columns = append([]string(nil), page.NetActivity.Columns...)
	clone.NetActivity.Activities = make([]PayPalBalanceNetSummaryProviderCurrencyActivity, len(page.NetActivity.Activities))
	for index, activity := range page.NetActivity.Activities {
		clone.NetActivity.Activities[index] = activity
		clone.NetActivity.Activities[index].ActivityDetails = clonePayPalSummaryRows(activity.ActivityDetails)
	}
	return clone
}

func clonePayPalSummaryRows(rows [][]string) [][]string {
	clone := make([][]string, len(rows))
	for index, row := range rows {
		clone[index] = append([]string(nil), row...)
	}
	return clone
}

type fakePayPalBalanceNetSummaryReadProvider struct {
	page      PayPalBalanceNetSummaryProviderPage
	errors    []error
	calls     int
	lastQuery PayPalBalanceNetSummaryProviderQuery
}

func (provider *fakePayPalBalanceNetSummaryReadProvider) ReadBalanceNetSummary(_ context.Context, query PayPalBalanceNetSummaryProviderQuery) (PayPalBalanceNetSummaryProviderPage, error) {
	provider.calls++
	provider.lastQuery = query
	if query.MaximumCurrencies != PayPalBalanceNetSummaryReadMaxCurrencies || query.MaximumRowsPerCurrency != PayPalBalanceNetSummaryReadMaxRowsPerCurrency || query.MaximumColumns != PayPalBalanceNetSummaryReadMaxColumns {
		return PayPalBalanceNetSummaryProviderPage{}, ErrPayPalBalanceNetSummaryReadQuery
	}
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalBalanceNetSummaryProviderPage{}, err
		}
	}
	return clonePayPalBalanceNetSummaryProviderPage(provider.page), nil
}

type retryableBalanceNetSummaryError struct{}

func (retryableBalanceNetSummaryError) Error() string       { return "temporary synthetic read failure" }
func (retryableBalanceNetSummaryError) ReadRetryable() bool { return true }
