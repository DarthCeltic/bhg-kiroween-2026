package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalBalanceReadReturnsRedactedSyntheticSnapshotAndReceipt(t *testing.T) {
	now := time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)
	asOf := now.Add(-time.Hour)
	provider := &recordingPayPalBalanceReadProvider{page: PayPalBalanceProviderPage{
		AsOfTime: asOf, LastRefreshTime: asOf,
		Rows: []PayPalBalanceRawRow{{
			AccountID: "SYNTHETIC-ACCOUNT-PRIVATE-001", CurrencyCode: "USD", Primary: true,
			TotalBalance: "1250.00", AvailableBalance: "1200.00", WithheldBalance: "50.00",
		}},
	}}
	service := NewPayPalBalanceReadService(provider)
	service.now = func() time.Time { return now }
	snapshot, err := service.Read(context.Background(), PayPalBalanceReadQuery{AsOfTime: &asOf, CurrencyCode: "usd"}, permittedPayPalBalanceRead())
	if err != nil {
		t.Fatalf("PayPalBalanceReadService.Read(valid query) error = %v, want nil", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].MaximumRows != PayPalBalanceReadMaxRows || provider.queries[0].CurrencyCode != "USD" ||
		provider.queries[0].AsOfTime == nil || !provider.queries[0].AsOfTime.Equal(asOf) {
		t.Fatalf("PayPalBalanceReadProvider.ReadBalances calls/query = %d/%+v, want one normalized, capped read", len(provider.queries), provider.queries)
	}
	if !snapshot.SyntheticOnly || snapshot.Permission.Operation != PayPalBalanceReadOperation || snapshot.Permission.ExactOAuthScope != PayPalBalanceReadScope ||
		snapshot.Permission.Access != "read_only" || !snapshot.Permission.OwnerConfirmed || snapshot.Permission.ProviderPermissionState != "not_qualified" ||
		snapshot.Permission.LocalExecution != "deterministic_synthetic_fake" || len(snapshot.Balances) != 1 {
		t.Fatalf("PayPal balance snapshot/permission = %+v / %+v, want exact synthetic-only read contract", snapshot, snapshot.Permission)
	}
	if snapshot.Balances[0].CurrencyCode != "USD" || !snapshot.Balances[0].Primary || snapshot.Balances[0].TotalBalance != "1250.00" ||
		snapshot.Balances[0].AvailableBalance != "1200.00" || snapshot.Balances[0].WithheldBalance != "50.00" {
		t.Fatalf("PayPal balance rows = %+v, want normalized balance summary", snapshot.Balances)
	}
	if snapshot.Receipt.ReceiptID == "" || snapshot.Receipt.ReceiptSHA256 == "" || snapshot.Receipt.QuerySHA256 == "" || snapshot.Receipt.ResultSHA256 == "" ||
		snapshot.Receipt.ResultCount != 1 || snapshot.Receipt.MaximumResults != PayPalBalanceReadMaxRows || snapshot.Receipt.ProviderAttempts != 1 ||
		snapshot.Receipt.Provider != "deterministic_synthetic_fake" || !snapshot.Receipt.ReadOnly || !snapshot.Receipt.SyntheticOnly ||
		snapshot.Receipt.ExternalProviderContacted || snapshot.Receipt.ProviderWritesAttempted {
		t.Fatalf("PayPal balance receipt = %+v, want metadata-only no-provider-call receipt", snapshot.Receipt)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("json.Marshal(PayPal balance snapshot) error = %v, want nil", err)
	}
	if strings.Contains(string(encoded), "SYNTHETIC-ACCOUNT-PRIVATE-001") {
		t.Errorf("PayPal balance JSON exposed account identifier, want it discarded")
	}
}

func TestPayPalBalanceReadRequiresExactOperationPermission(t *testing.T) {
	now := time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		permission PayPalBalanceReadPermission
	}{
		{name: "transaction search operation", permission: PayPalBalanceReadPermission{Operation: PayPalTransactionSearchOperation, ExactOAuthScope: PayPalBalanceReadScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong scope", permission: PayPalBalanceReadPermission{Operation: PayPalBalanceReadOperation, ExactOAuthScope: PayPalTransactionSearchScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read only", permission: PayPalBalanceReadPermission{Operation: PayPalBalanceReadOperation, ExactOAuthScope: PayPalBalanceReadScope, OwnerConfirmed: true}},
		{name: "not owner confirmed", permission: PayPalBalanceReadPermission{Operation: PayPalBalanceReadOperation, ExactOAuthScope: PayPalBalanceReadScope, ReadOnly: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingPayPalBalanceReadProvider{}
			service := NewPayPalBalanceReadService(provider)
			service.now = func() time.Time { return now }
			if _, err := service.Read(context.Background(), PayPalBalanceReadQuery{}, testCase.permission); !errors.Is(err, ErrPayPalBalanceReadPermission) {
				t.Fatalf("PayPalBalanceReadService.Read(permission=%+v) error = %v, want ErrPayPalBalanceReadPermission", testCase.permission, err)
			}
			if len(provider.queries) != 0 {
				t.Errorf("PayPalBalanceReadProvider.ReadBalances calls = %d, want no provider call for invalid permission", len(provider.queries))
			}
		})
	}
}

func TestPayPalBalanceReadRejectsInvalidQueriesBeforeProviderCall(t *testing.T) {
	now := time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)
	tooOld := now.AddDate(-3, 0, -1)
	future := now.Add(time.Second)
	tests := []struct {
		name  string
		query PayPalBalanceReadQuery
	}{
		{name: "invalid currency", query: PayPalBalanceReadQuery{CurrencyCode: "US1"}},
		{name: "older than supported history", query: PayPalBalanceReadQuery{AsOfTime: &tooOld}},
		{name: "future timestamp", query: PayPalBalanceReadQuery{AsOfTime: &future}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &recordingPayPalBalanceReadProvider{}
			service := NewPayPalBalanceReadService(provider)
			service.now = func() time.Time { return now }
			if _, err := service.Read(context.Background(), testCase.query, permittedPayPalBalanceRead()); !errors.Is(err, ErrPayPalBalanceReadQuery) {
				t.Fatalf("PayPalBalanceReadService.Read(query=%+v) error = %v, want ErrPayPalBalanceReadQuery", testCase.query, err)
			}
			if len(provider.queries) != 0 {
				t.Errorf("PayPalBalanceReadProvider.ReadBalances calls = %d, want no provider call for invalid query", len(provider.queries))
			}
		})
	}
}

func TestPayPalBalanceReadRetriesOnlyTransientReadsAndCapsResults(t *testing.T) {
	now := time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)
	t.Run("transient failure retries once", func(t *testing.T) {
		provider := &recordingPayPalBalanceReadProvider{errors: []error{payPalBalanceReadError{retryable: true}}, page: syntheticBalanceTestPage(now)}
		service := NewPayPalBalanceReadService(provider)
		service.now = func() time.Time { return now }
		snapshot, err := service.Read(context.Background(), PayPalBalanceReadQuery{}, permittedPayPalBalanceRead())
		if err != nil {
			t.Fatalf("PayPalBalanceReadService.Read(transient first read) error = %v, want nil after retry", err)
		}
		if len(provider.queries) != 2 || snapshot.Receipt.ProviderAttempts != 2 {
			t.Fatalf("PayPal balance read calls/receipt attempts = %d/%d, want exactly two reads", len(provider.queries), snapshot.Receipt.ProviderAttempts)
		}
	})

	t.Run("non-retryable failure does not retry", func(t *testing.T) {
		provider := &recordingPayPalBalanceReadProvider{errors: []error{payPalBalanceReadError{retryable: false}}}
		service := NewPayPalBalanceReadService(provider)
		service.now = func() time.Time { return now }
		if _, err := service.Read(context.Background(), PayPalBalanceReadQuery{}, permittedPayPalBalanceRead()); !errors.Is(err, ErrPayPalBalanceReadProvider) {
			t.Fatalf("PayPalBalanceReadService.Read(non-retryable failure) error = %v, want ErrPayPalBalanceReadProvider", err)
		}
		if len(provider.queries) != 1 {
			t.Errorf("PayPal balance read attempts = %d, want one for non-retryable failure", len(provider.queries))
		}
	})

	t.Run("visible rows stop at ten", func(t *testing.T) {
		page := syntheticBalanceTestPage(now)
		for index := 0; index < PayPalBalanceReadMaxRows+2; index++ {
			page.Rows = append(page.Rows, PayPalBalanceRawRow{CurrencyCode: "USD", TotalBalance: "1.00", AvailableBalance: "1.00", WithheldBalance: "0.00"})
		}
		provider := &recordingPayPalBalanceReadProvider{page: page}
		service := NewPayPalBalanceReadService(provider)
		service.now = func() time.Time { return now }
		snapshot, err := service.Read(context.Background(), PayPalBalanceReadQuery{}, permittedPayPalBalanceRead())
		if err != nil {
			t.Fatalf("PayPalBalanceReadService.Read(provider page above visible cap) error = %v, want nil with bounded output", err)
		}
		if len(snapshot.Balances) != PayPalBalanceReadMaxRows || !snapshot.Receipt.HasMore || snapshot.Receipt.MaximumResults != PayPalBalanceReadMaxRows {
			t.Fatalf("PayPal balance row count/has_more/cap = %d/%t/%d, want 10/true/10", len(snapshot.Balances), snapshot.Receipt.HasMore, snapshot.Receipt.MaximumResults)
		}
	})
}

func permittedPayPalBalanceRead() PayPalBalanceReadPermission {
	return PayPalBalanceReadPermission{Operation: PayPalBalanceReadOperation, ExactOAuthScope: PayPalBalanceReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func syntheticBalanceTestPage(stamp time.Time) PayPalBalanceProviderPage {
	return PayPalBalanceProviderPage{
		AsOfTime: stamp, LastRefreshTime: stamp,
		Rows: []PayPalBalanceRawRow{{CurrencyCode: "USD", Primary: true, TotalBalance: "1250.00", AvailableBalance: "1200.00", WithheldBalance: "50.00"}},
	}
}

type recordingPayPalBalanceReadProvider struct {
	queries []PayPalBalanceReadProviderQuery
	errors  []error
	page    PayPalBalanceProviderPage
}

func (provider *recordingPayPalBalanceReadProvider) ReadBalances(_ context.Context, query PayPalBalanceReadProviderQuery) (PayPalBalanceProviderPage, error) {
	provider.queries = append(provider.queries, query)
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalBalanceProviderPage{}, err
		}
	}
	return provider.page, nil
}

type payPalBalanceReadError struct {
	retryable bool
}

func (err payPalBalanceReadError) Error() string {
	return "synthetic balance-read error"
}

func (err payPalBalanceReadError) ReadRetryable() bool {
	return err.retryable
}
