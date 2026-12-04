package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalSubscriptionTransactionsReadShowsBoundedRedactedSyntheticHistory(t *testing.T) {
	service := NewSyntheticPayPalSubscriptionTransactionsReadService()
	service.now = func() time.Time { return time.Date(2026, 11, 6, 12, 30, 0, 0, time.UTC) }
	response, err := service.List(context.Background(), PayPalSubscriptionTransactionsReadQuery{
		SubscriptionID: PayPalSubscriptionTransactionsReadID,
		StartTime:      PayPalSubscriptionTransactionsReadStart,
		EndTime:        PayPalSubscriptionTransactionsReadEnd,
	}, payPalSubscriptionTransactionsTestPermission())
	if err != nil {
		t.Fatal(err)
	}
	if response.State != "synthetic_fixture" || !response.SyntheticOnly ||
		response.SubscriptionID != PayPalSubscriptionTransactionsReadID ||
		!response.StartTime.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) ||
		!response.EndTime.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) || len(response.Transactions) != 3 {
		t.Fatalf("read response = %+v", response)
	}
	if response.Permission.Operation != PayPalSubscriptionTransactionsReadOperation ||
		response.Permission.ProviderOperation != PayPalSubscriptionTransactionsReadEndpoint ||
		response.Permission.ExactOAuthScope != PayPalSubscriptionTransactionsReadScope ||
		response.Permission.OperationAccess != "read_only" || !response.Permission.ScopeWriteCapable ||
		!response.Permission.ScopeAcknowledged || response.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("permission receipt = %+v", response.Permission)
	}
	if response.Transactions[0].Status != "COMPLETED" || response.Transactions[1].Status != "FAILED" || response.Transactions[2].Status != "PENDING" {
		t.Fatalf("statuses = %+v", response.Transactions)
	}
	if !response.Receipt.ReadOnly || !response.Receipt.SyntheticOnly || !response.Receipt.ScopeWriteCapable ||
		response.Receipt.ExternalProviderContacted || response.Receipt.ProviderWritesAttempted ||
		response.Receipt.Provider != "deterministic_synthetic_fake" ||
		response.Receipt.ResultCount != 3 || response.Receipt.MaximumResults != PayPalSubscriptionTransactionsReadMaxRows {
		t.Fatalf("read receipt = %+v", response.Receipt)
	}
	for _, forbidden := range []string{"SYNTHETIC-TRANSACTION-PRIVATE", "Private Synthetic Name", "subscriber@example.test", "private-transaction", `"links"`} {
		encoded, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("response exposed %q: %s", forbidden, encoded)
		}
	}
}

func TestPayPalSubscriptionTransactionsReadRequiresExactPermissionAndAcknowledgement(t *testing.T) {
	valid := payPalSubscriptionTransactionsTestPermission()
	tests := []struct {
		name       string
		permission PayPalSubscriptionTransactionsReadPermission
	}{
		{name: "missing operation", permission: PayPalSubscriptionTransactionsReadPermission{ExactOAuthScope: valid.ExactOAuthScope, ReadOnly: true, OwnerConfirmed: true, ScopeAcknowledged: true}},
		{name: "wrong operation", permission: PayPalSubscriptionTransactionsReadPermission{Operation: "paypal.subscriptions.cancel", ExactOAuthScope: valid.ExactOAuthScope, ReadOnly: true, OwnerConfirmed: true, ScopeAcknowledged: true}},
		{name: "wrong scope", permission: PayPalSubscriptionTransactionsReadPermission{Operation: valid.Operation, ExactOAuthScope: "openid", ReadOnly: true, OwnerConfirmed: true, ScopeAcknowledged: true}},
		{name: "not read only", permission: PayPalSubscriptionTransactionsReadPermission{Operation: valid.Operation, ExactOAuthScope: valid.ExactOAuthScope, OwnerConfirmed: true, ScopeAcknowledged: true}},
		{name: "not owner confirmed", permission: PayPalSubscriptionTransactionsReadPermission{Operation: valid.Operation, ExactOAuthScope: valid.ExactOAuthScope, ReadOnly: true, ScopeAcknowledged: true}},
		{name: "scope not acknowledged", permission: PayPalSubscriptionTransactionsReadPermission{Operation: valid.Operation, ExactOAuthScope: valid.ExactOAuthScope, ReadOnly: true, OwnerConfirmed: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewSyntheticPayPalSubscriptionTransactionsReadService().List(context.Background(), payPalSubscriptionTransactionsTestQuery(), testCase.permission)
			if !errors.Is(err, ErrPayPalSubscriptionTransactionsReadPermission) {
				t.Fatalf("List error = %v, want permission denial", err)
			}
		})
	}
}

func TestPayPalSubscriptionTransactionsReadBindsExactSubscriptionAndTimeRange(t *testing.T) {
	tests := []struct {
		name  string
		query PayPalSubscriptionTransactionsReadQuery
	}{
		{name: "other subscription", query: PayPalSubscriptionTransactionsReadQuery{SubscriptionID: "I-REAL", StartTime: PayPalSubscriptionTransactionsReadStart, EndTime: PayPalSubscriptionTransactionsReadEnd}},
		{name: "other start", query: PayPalSubscriptionTransactionsReadQuery{SubscriptionID: PayPalSubscriptionTransactionsReadID, StartTime: "2026-09-01T00:00:00Z", EndTime: PayPalSubscriptionTransactionsReadEnd}},
		{name: "other end", query: PayPalSubscriptionTransactionsReadQuery{SubscriptionID: PayPalSubscriptionTransactionsReadID, StartTime: PayPalSubscriptionTransactionsReadStart, EndTime: "2026-12-01T00:00:00Z"}},
		{name: "malformed timestamp", query: PayPalSubscriptionTransactionsReadQuery{SubscriptionID: PayPalSubscriptionTransactionsReadID, StartTime: "not-time", EndTime: PayPalSubscriptionTransactionsReadEnd}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewSyntheticPayPalSubscriptionTransactionsReadService().List(context.Background(), testCase.query, payPalSubscriptionTransactionsTestPermission())
			if !errors.Is(err, ErrPayPalSubscriptionTransactionsReadQuery) {
				t.Fatalf("List error = %v, want fixed-query rejection", err)
			}
		})
	}
}

func TestPayPalSubscriptionTransactionsReadRejectsMalformedProviderRowsAndBounds(t *testing.T) {
	base := syntheticPayPalSubscriptionTransactionsReadProvider{}
	valid, err := base.ListSubscriptionTransactions(context.Background(), PayPalSubscriptionTransactionsProviderQuery{
		SubscriptionID: PayPalSubscriptionTransactionsReadID,
		StartTime:      mustParsePayPalSubscriptionTransactionTime(t, PayPalSubscriptionTransactionsReadStart),
		EndTime:        mustParsePayPalSubscriptionTransactionTime(t, PayPalSubscriptionTransactionsReadEnd),
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		rows []PayPalSubscriptionTransactionRaw
	}{
		{name: "too many", rows: append(append([]PayPalSubscriptionTransactionRaw(nil), valid...), make([]PayPalSubscriptionTransactionRaw, PayPalSubscriptionTransactionsReadMaxRows+1)...)},
		{name: "unsupported status", rows: []PayPalSubscriptionTransactionRaw{{ID: "synthetic-id", Status: "AUTHORIZED", Amount: "10.00", Currency: "USD", Time: valid[0].Time}}},
		{name: "amount exponent unsupported", rows: []PayPalSubscriptionTransactionRaw{{ID: "synthetic-id", Status: "COMPLETED", Amount: "10.001", Currency: "USD", Time: valid[0].Time}}},
		{name: "currency mismatch", rows: []PayPalSubscriptionTransactionRaw{{ID: "synthetic-id", Status: "COMPLETED", Amount: "10.00", Currency: "EUR", Time: valid[0].Time}}},
		{name: "out of query window", rows: []PayPalSubscriptionTransactionRaw{{ID: "synthetic-id", Status: "COMPLETED", Amount: "10.00", Currency: "USD", Time: time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC)}}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			service := &PayPalSubscriptionTransactionsReadService{
				provider: payPalSubscriptionTransactionsProviderFunc(func(context.Context, PayPalSubscriptionTransactionsProviderQuery) ([]PayPalSubscriptionTransactionRaw, error) {
					return testCase.rows, nil
				}),
				now: func() time.Time { return time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC) },
			}
			_, err := service.List(context.Background(), payPalSubscriptionTransactionsTestQuery(), payPalSubscriptionTransactionsTestPermission())
			if !errors.Is(err, ErrPayPalSubscriptionTransactionsReadResult) {
				t.Fatalf("List error = %v, want malformed result denial", err)
			}
		})
	}
}

func TestPayPalSubscriptionTransactionsReadMapsProviderFailureToUnknownError(t *testing.T) {
	service := &PayPalSubscriptionTransactionsReadService{
		provider: payPalSubscriptionTransactionsProviderFunc(func(context.Context, PayPalSubscriptionTransactionsProviderQuery) ([]PayPalSubscriptionTransactionRaw, error) {
			return nil, errors.New("private upstream diagnostic")
		}),
		now: func() time.Time { return time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC) },
	}
	_, err := service.List(context.Background(), payPalSubscriptionTransactionsTestQuery(), payPalSubscriptionTransactionsTestPermission())
	if !errors.Is(err, ErrPayPalSubscriptionTransactionsReadProvider) || strings.Contains(err.Error(), "private upstream diagnostic") {
		t.Fatalf("List error = %v, want safe provider error", err)
	}
}

func payPalSubscriptionTransactionsTestPermission() PayPalSubscriptionTransactionsReadPermission {
	return PayPalSubscriptionTransactionsReadPermission{
		Operation: PayPalSubscriptionTransactionsReadOperation, ExactOAuthScope: PayPalSubscriptionTransactionsReadScope,
		ReadOnly: true, OwnerConfirmed: true, ScopeAcknowledged: true,
	}
}

func payPalSubscriptionTransactionsTestQuery() PayPalSubscriptionTransactionsReadQuery {
	return PayPalSubscriptionTransactionsReadQuery{
		SubscriptionID: PayPalSubscriptionTransactionsReadID,
		StartTime:      PayPalSubscriptionTransactionsReadStart,
		EndTime:        PayPalSubscriptionTransactionsReadEnd,
	}
}

func mustParsePayPalSubscriptionTransactionTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

type payPalSubscriptionTransactionsProviderFunc func(context.Context, PayPalSubscriptionTransactionsProviderQuery) ([]PayPalSubscriptionTransactionRaw, error)

func (provider payPalSubscriptionTransactionsProviderFunc) ListSubscriptionTransactions(ctx context.Context, query PayPalSubscriptionTransactionsProviderQuery) ([]PayPalSubscriptionTransactionRaw, error) {
	return provider(ctx, query)
}
