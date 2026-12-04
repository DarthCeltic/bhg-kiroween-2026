package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalTransactionSearchReturnsBoundedRedactedReadOnlyReceipt(t *testing.T) {
	start := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	provider := &recordingTransactionSearchProvider{page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{
		{
			TransactionID: "SYNTHETIC-TX-PRIVATE-001", PayPalAccountID: "SYNTHETIC-ACCOUNT-PRIVATE-001",
			PayerEmail: "private-payer@example.test", PayerName: "Synthetic Private Payer",
			Subject: "private transaction subject", Note: "private transaction note",
			OccurredAt: start.Add(time.Hour), Status: "S", GrossAmount: "24.50", CurrencyCode: "USD",
		},
	}}}
	service := NewPayPalTransactionSearchService(provider)
	service.now = func() time.Time { return end.Add(time.Minute) }
	response, err := service.Search(context.Background(), PayPalTransactionSearchQuery{
		StartDate: start, EndDate: end, Limit: 10,
	}, permittedTransactionSearch())
	if err != nil {
		t.Fatalf("PayPalTransactionSearchService.Search(valid query) error = %v, want nil", err)
	}
	if len(provider.queries) != 1 {
		t.Fatalf("PayPalTransactionSearchProvider.SearchTransactions calls = %d, want one read call", len(provider.queries))
	}
	query := provider.queries[0]
	if query.Page != 1 || query.PageSize != 10 || query.Fields != "transaction_info" || !query.BalanceAffectingRecordsOnly ||
		!query.StartDate.Equal(start) || !query.EndDate.Equal(end) {
		t.Fatalf("PayPal transaction search provider query = %+v, want fixed first-page, transaction-info-only, balance-affecting request capped at 10", query)
	}
	if !response.SyntheticOnly || response.Permission.Operation != PayPalTransactionSearchOperation ||
		response.Permission.ExactOAuthScope != PayPalTransactionSearchScope || response.Permission.Access != "read_only" ||
		!response.Permission.OwnerConfirmed || response.Permission.ProviderPermissionState != "not_qualified" ||
		response.Permission.LocalExecution != "deterministic_synthetic_fake" {
		t.Fatalf("PayPal transaction search permission = %+v, want exact read-only synthetic operation and unqualified provider permission", response.Permission)
	}
	if len(response.Transactions) != 1 || response.Transactions[0].Status != "S" || response.Transactions[0].GrossAmount != "24.50" ||
		response.Transactions[0].CurrencyCode != "USD" || !response.Transactions[0].OccurredAt.Equal(start.Add(time.Hour)) {
		t.Fatalf("PayPal transaction search rows = %+v, want only the normalized synthetic summary", response.Transactions)
	}
	receipt := response.Receipt
	if receipt.ReceiptID == "" || receipt.ReceiptSHA256 == "" || receipt.QuerySHA256 == "" || receipt.ResultSHA256 == "" ||
		receipt.ResultCount != 1 || receipt.MaximumResults != 10 || receipt.ProviderAttempts != 1 || receipt.Provider != "deterministic_synthetic_fake" ||
		!receipt.SyntheticOnly || !receipt.ReadOnly || receipt.ExternalProviderContacted || receipt.ProviderWritesAttempted {
		t.Fatalf("PayPal transaction search receipt = %+v, want redacted read-only synthetic receipt with no external call", receipt)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("json.Marshal(PayPal transaction search response) error = %v, want nil", err)
	}
	for _, private := range []string{"SYNTHETIC-TX-PRIVATE-001", "SYNTHETIC-ACCOUNT-PRIVATE-001", "private-payer@example.test", "Synthetic Private Payer", "private transaction subject", "private transaction note"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("PayPal transaction search JSON exposed private field %q, want redacted summary and receipt", private)
		}
	}
}

func TestPayPalTransactionSearchRejectsSuccessfulPageAfterContextCancellation(t *testing.T) {
	query := validTransactionSearchQuery()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := &cancelOnSuccessTransactionProvider{
		cancel: cancel,
		page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{{
			TransactionID: "SYNTHETIC-TX-001", OccurredAt: query.StartDate.Add(time.Hour),
			Status: "S", GrossAmount: "24.50", CurrencyCode: "USD",
		}}},
	}
	response, err := NewPayPalTransactionSearchService(provider).Search(ctx, query, permittedTransactionSearch())
	if !errors.Is(err, ErrPayPalTransactionSearchProvider) || provider.calls != 1 ||
		len(response.Transactions) != 0 || response.Receipt.ReceiptID != "" {
		t.Fatalf("canceled successful provider page = %+v, %v, calls %d; want no rows or success receipt", response, err, provider.calls)
	}
}

func TestPayPalTransactionSearchRequiresExactOperationPermission(t *testing.T) {
	query := validTransactionSearchQuery()
	tests := []struct {
		name       string
		permission PayPalTransactionSearchPermission
	}{
		{name: "different operation", permission: PayPalTransactionSearchPermission{Operation: "paypal.invoice.search.read", ExactOAuthScope: PayPalTransactionSearchScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "different scope", permission: PayPalTransactionSearchPermission{Operation: PayPalTransactionSearchOperation, ExactOAuthScope: "https://uri.paypal.com/services/invoicing", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read only", permission: PayPalTransactionSearchPermission{Operation: PayPalTransactionSearchOperation, ExactOAuthScope: PayPalTransactionSearchScope, OwnerConfirmed: true}},
		{name: "not owner confirmed", permission: PayPalTransactionSearchPermission{Operation: PayPalTransactionSearchOperation, ExactOAuthScope: PayPalTransactionSearchScope, ReadOnly: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingTransactionSearchProvider{}
			service := NewPayPalTransactionSearchService(provider)
			if _, err := service.Search(context.Background(), query, testCase.permission); !errors.Is(err, ErrPayPalTransactionSearchPermission) {
				t.Fatalf("PayPalTransactionSearchService.Search(permission=%+v) error = %v, want ErrPayPalTransactionSearchPermission", testCase.permission, err)
			}
			if len(provider.queries) != 0 {
				t.Errorf("PayPalTransactionSearchProvider.SearchTransactions calls = %d, want no provider call for invalid permission", len(provider.queries))
			}
		})
	}
}

func TestPayPalTransactionSearchRejectsInvalidAndOversizedQueriesBeforeProviderCall(t *testing.T) {
	start := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		query PayPalTransactionSearchQuery
	}{
		{name: "missing start", query: PayPalTransactionSearchQuery{EndDate: start.Add(time.Hour), Limit: 1}},
		{name: "end precedes start", query: PayPalTransactionSearchQuery{StartDate: start.Add(time.Hour), EndDate: start, Limit: 1}},
		{name: "window exceeds 31 days", query: PayPalTransactionSearchQuery{StartDate: start, EndDate: start.Add(PayPalTransactionSearchMaxWindow + time.Second), Limit: 1}},
		{name: "limit is zero", query: PayPalTransactionSearchQuery{StartDate: start, EndDate: start.Add(time.Hour)}},
		{name: "limit exceeds cap", query: PayPalTransactionSearchQuery{StartDate: start, EndDate: start.Add(time.Hour), Limit: PayPalTransactionSearchMaxRows + 1}},
		{name: "unknown status", query: PayPalTransactionSearchQuery{StartDate: start, EndDate: start.Add(time.Hour), TransactionStatus: "REFUNDED", Limit: 1}},
		{name: "bad currency", query: PayPalTransactionSearchQuery{StartDate: start, EndDate: start.Add(time.Hour), CurrencyCode: "US1", Limit: 1}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingTransactionSearchProvider{}
			service := NewPayPalTransactionSearchService(provider)
			if _, err := service.Search(context.Background(), testCase.query, permittedTransactionSearch()); !errors.Is(err, ErrPayPalTransactionSearchQuery) {
				t.Fatalf("PayPalTransactionSearchService.Search(query=%+v) error = %v, want ErrPayPalTransactionSearchQuery", testCase.query, err)
			}
			if len(provider.queries) != 0 {
				t.Errorf("PayPalTransactionSearchProvider.SearchTransactions calls = %d, want no provider call for invalid query", len(provider.queries))
			}
		})
	}
}

func TestPayPalTransactionSearchRetriesOnlyTransientReadsAndStopsAtTwoAttempts(t *testing.T) {
	query := validTransactionSearchQuery()
	t.Run("transient read retries once", func(t *testing.T) {
		provider := &recordingTransactionSearchProvider{
			errors: []error{transactionSearchReadError{retryable: true}},
			page:   PayPalTransactionSearchProviderPage{},
		}
		service := NewPayPalTransactionSearchService(provider)
		response, err := service.Search(context.Background(), query, permittedTransactionSearch())
		if err != nil {
			t.Fatalf("PayPalTransactionSearchService.Search(transient first read) error = %v, want nil after retry", err)
		}
		if len(provider.queries) != 2 || response.Receipt.ProviderAttempts != 2 {
			t.Fatalf("PayPal transaction search calls/receipt attempts = %d/%d, want exactly two read attempts", len(provider.queries), response.Receipt.ProviderAttempts)
		}
	})

	t.Run("non-retryable read does not retry", func(t *testing.T) {
		provider := &recordingTransactionSearchProvider{errors: []error{transactionSearchReadError{retryable: false}}}
		service := NewPayPalTransactionSearchService(provider)
		if _, err := service.Search(context.Background(), query, permittedTransactionSearch()); !errors.Is(err, ErrPayPalTransactionSearchProvider) {
			t.Fatalf("PayPalTransactionSearchService.Search(non-retryable read) error = %v, want ErrPayPalTransactionSearchProvider", err)
		}
		if len(provider.queries) != 1 {
			t.Errorf("PayPal transaction search attempts = %d, want one for a non-retryable failure", len(provider.queries))
		}
	})

	t.Run("transient failures stop at cap", func(t *testing.T) {
		provider := &recordingTransactionSearchProvider{errors: []error{
			transactionSearchReadError{retryable: true},
			transactionSearchReadError{retryable: true},
		}}
		service := NewPayPalTransactionSearchService(provider)
		if _, err := service.Search(context.Background(), query, permittedTransactionSearch()); !errors.Is(err, ErrPayPalTransactionSearchProvider) {
			t.Fatalf("PayPalTransactionSearchService.Search(two transient failures) error = %v, want ErrPayPalTransactionSearchProvider", err)
		}
		if len(provider.queries) != PayPalTransactionSearchMaxTries {
			t.Errorf("PayPal transaction search attempts = %d, want cap %d", len(provider.queries), PayPalTransactionSearchMaxTries)
		}
	})
}

func TestPayPalTransactionSearchRejectsMalformedProviderRows(t *testing.T) {
	query := validTransactionSearchQuery()
	provider := &recordingTransactionSearchProvider{page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{{
		OccurredAt: query.StartDate.Add(time.Hour), Status: "SUCCESS", GrossAmount: "24.50", CurrencyCode: "USD",
	}}}}
	service := NewPayPalTransactionSearchService(provider)
	if _, err := service.Search(context.Background(), query, permittedTransactionSearch()); !errors.Is(err, ErrPayPalTransactionSearchResult) {
		t.Fatalf("PayPalTransactionSearchService.Search(malformed provider status) error = %v, want ErrPayPalTransactionSearchResult", err)
	}
}

func TestPayPalTransactionSearchCapsSyntheticRowsAndRejectsProviderOverflow(t *testing.T) {
	query := validTransactionSearchQuery()
	query.Limit = 1

	t.Run("synthetic provider returns at most requested rows", func(t *testing.T) {
		response, err := NewSyntheticPayPalTransactionSearchService().Search(context.Background(), query, permittedTransactionSearch())
		if err != nil {
			t.Fatalf("PayPalTransactionSearchService.Search(limit=1) error = %v, want nil", err)
		}
		if len(response.Transactions) != 1 || !response.Receipt.HasMore || response.Receipt.MaximumResults != 1 {
			t.Fatalf("synthetic transaction search rows/has_more/maximum = %d/%t/%d, want 1/true/1", len(response.Transactions), response.Receipt.HasMore, response.Receipt.MaximumResults)
		}
	})

	t.Run("provider overflow fails closed", func(t *testing.T) {
		provider := &recordingTransactionSearchProvider{page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{
			{OccurredAt: query.StartDate, Status: "S", GrossAmount: "1.00", CurrencyCode: "USD"},
			{OccurredAt: query.EndDate, Status: "P", GrossAmount: "2.00", CurrencyCode: "USD"},
		}}}
		if _, err := NewPayPalTransactionSearchService(provider).Search(context.Background(), query, permittedTransactionSearch()); !errors.Is(err, ErrPayPalTransactionSearchResult) {
			t.Fatalf("PayPalTransactionSearchService.Search(provider rows above limit) error = %v, want ErrPayPalTransactionSearchResult", err)
		}
	})
}

func permittedTransactionSearch() PayPalTransactionSearchPermission {
	return PayPalTransactionSearchPermission{
		Operation:       PayPalTransactionSearchOperation,
		ExactOAuthScope: PayPalTransactionSearchScope,
		ReadOnly:        true,
		OwnerConfirmed:  true,
	}
}

func validTransactionSearchQuery() PayPalTransactionSearchQuery {
	start := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	return PayPalTransactionSearchQuery{StartDate: start, EndDate: start.Add(24 * time.Hour), Limit: 25}
}

type recordingTransactionSearchProvider struct {
	queries []PayPalTransactionSearchProviderQuery
	errors  []error
	page    PayPalTransactionSearchProviderPage
}

type cancelOnSuccessTransactionProvider struct {
	cancel context.CancelFunc
	page   PayPalTransactionSearchProviderPage
	calls  int
}

func (provider *cancelOnSuccessTransactionProvider) SearchTransactions(_ context.Context, _ PayPalTransactionSearchProviderQuery) (PayPalTransactionSearchProviderPage, error) {
	provider.calls++
	provider.cancel()
	return provider.page, nil
}

func (provider *recordingTransactionSearchProvider) SearchTransactions(_ context.Context, query PayPalTransactionSearchProviderQuery) (PayPalTransactionSearchProviderPage, error) {
	provider.queries = append(provider.queries, query)
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalTransactionSearchProviderPage{}, err
		}
	}
	return provider.page, nil
}

type transactionSearchReadError struct {
	retryable bool
}

func (err transactionSearchReadError) Error() string {
	return "synthetic transaction-search read error"
}

func (err transactionSearchReadError) ReadRetryable() bool {
	return err.retryable
}
