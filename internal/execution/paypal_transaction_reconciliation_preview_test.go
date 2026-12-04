package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSyntheticPayPalTransactionReconciliationPreviewMatchesExactReference(t *testing.T) {
	service := NewSyntheticPayPalTransactionReconciliationPreviewService()
	result, err := service.Preview(context.Background(), validTransactionReconciliationPermission())
	if err != nil {
		t.Fatalf("Preview() error = %v", err)
	}
	if !result.SyntheticOnly || result.Permission.Operation != PayPalTransactionReconciliationOperation ||
		result.Permission.ProviderOperation != PayPalTransactionSearchEndpoint ||
		result.Permission.ExactOAuthScope != PayPalTransactionSearchScope ||
		result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("preview permission = %+v, want exact synthetic read contract", result.Permission)
	}
	if result.State != PayPalTransactionReconciliationMatched || result.Expected.TransactionID != PayPalTransactionSearchSyntheticID ||
		result.Observed == nil || result.Observed.Status != "S" || result.Observed.GrossAmount != "24.50" ||
		result.Observed.CurrencyCode != "USD" || !result.Observed.OccurredAt.Equal(result.Expected.OccurredAt) ||
		result.NextAction != "none_synthetic_evidence_only" {
		t.Fatalf("preview = %+v, want one exact synthetic reference match", result)
	}
	if result.SearchReceipt == nil || result.SearchReceipt.ResultCount != 1 || result.SearchReceipt.MaximumResults != 2 ||
		result.SearchReceipt.Provider != "deterministic_synthetic_fake" || result.SearchReceipt.ExternalProviderContacted ||
		result.SearchReceipt.ProviderWritesAttempted {
		t.Fatalf("search receipt = %+v, want one fixed local read", result.SearchReceipt)
	}
	if result.Receipt.Outcome != result.State || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.Persisted || result.Receipt.AutomaticAction != "none" {
		t.Fatalf("preview receipt = %+v, want response-only advisory and no action", result.Receipt)
	}
	if !strings.Contains(result.Reason, "does not reconcile a merchant account") {
		t.Fatalf("match reason = %q, want synthetic-only qualification disclosure", result.Reason)
	}
	body, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal preview: %v", err)
	}
	for _, private := range []string{"SYNTHETIC-ACCOUNT-001", "synthetic-payer-one@example.test", "Synthetic transaction search sample", "Fixture only; not a payment record."} {
		if strings.Contains(string(body), private) {
			t.Errorf("reconciliation preview exposed %q", private)
		}
	}
}

func TestPayPalTransactionReconciliationPreviewKeepsCanceledReadUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	expectation := syntheticPayPalTransactionExpectation()
	provider := &cancelOnSuccessTransactionProvider{
		cancel: cancel,
		page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{
			transactionReconciliationRaw(expectation),
		}},
	}
	service := &PayPalTransactionReconciliationPreviewService{provider: provider, now: time.Now}
	result, err := service.Preview(ctx, validTransactionReconciliationPermission())
	if err != nil || provider.calls != 1 || result.State != PayPalTransactionReconciliationUnknown ||
		result.Observed != nil || result.SearchReceipt != nil || result.Receipt.SearchReceiptSHA256 != "" ||
		result.Receipt.Outcome != PayPalTransactionReconciliationUnknown || result.NextAction != "refresh_read_only_search" ||
		result.Receipt.ProviderWritesAttempted || result.Receipt.Persisted {
		t.Fatalf("canceled exact-row preview = %+v, %v, calls %d; want UNKNOWN without observed row or search receipt", result, err, provider.calls)
	}
}

func TestPayPalTransactionReconciliationPreviewKeepsUnknownAndMismatchAdvisory(t *testing.T) {
	expectation := syntheticPayPalTransactionExpectation()
	matching := transactionReconciliationRaw(expectation)
	wrongReference := matching
	wrongReference.TransactionID = "SYNTHETIC00000002"
	cases := []struct {
		name       string
		page       PayPalTransactionSearchProviderPage
		err        error
		wantState  string
		wantAction string
	}{
		{name: "no match remains unknown", page: PayPalTransactionSearchProviderPage{}, wantState: PayPalTransactionReconciliationUnknown, wantAction: "refresh_read_only_search"},
		{name: "wrong identifier remains unknown", page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{wrongReference}}, wantState: PayPalTransactionReconciliationUnknown, wantAction: "refresh_read_only_search"},
		{name: "duplicate reference remains unknown", page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{matching, matching}}, wantState: PayPalTransactionReconciliationUnknown, wantAction: "refresh_read_only_search"},
		{name: "truncated result remains unknown", page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{matching}, HasMore: true}, wantState: PayPalTransactionReconciliationUnknown, wantAction: "refresh_read_only_search"},
		{name: "provider failure remains unknown", err: errors.New("private provider failure details"), wantState: PayPalTransactionReconciliationUnknown, wantAction: "refresh_read_only_search"},
		{name: "amount mismatch requires review", page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{func() PayPalTransactionSearchRawRecord {
			record := matching
			record.GrossAmount = "9.99"
			return record
		}()}}, wantState: PayPalTransactionReconciliationMismatch, wantAction: "owner_review"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &PayPalTransactionReconciliationPreviewService{
				provider: staticTransactionReconciliationProvider{page: testCase.page, err: testCase.err}, now: time.Now,
			}
			result, err := service.Preview(context.Background(), validTransactionReconciliationPermission())
			if err != nil {
				t.Fatalf("Preview() error = %v, want advisory result", err)
			}
			if result.State != testCase.wantState || result.NextAction != testCase.wantAction ||
				result.Receipt.Outcome != testCase.wantState || result.Receipt.AutomaticAction != "none" ||
				result.Receipt.ProviderWritesAttempted || result.Receipt.Persisted {
				t.Fatalf("Preview() = %+v, want state %s and no action", result, testCase.wantState)
			}
			if testCase.wantState == PayPalTransactionReconciliationUnknown && result.Observed != nil {
				t.Fatalf("UNKNOWN preview exposed an observed row: %+v", result.Observed)
			}
			if testCase.wantState == PayPalTransactionReconciliationUnknown && !strings.Contains(result.Reason, "UNKNOWN") && !strings.Contains(result.Reason, "No row") && !strings.Contains(result.Reason, "Multiple") {
				t.Errorf("unknown reason = %q, want a reason requiring read-only recheck or owner review", result.Reason)
			}
			if testCase.err != nil {
				body, marshalErr := json.Marshal(result)
				if marshalErr != nil {
					t.Fatalf("marshal provider-failure preview: %v", marshalErr)
				}
				if strings.Contains(string(body), "private provider failure details") {
					t.Error("preview exposed raw provider failure details")
				}
			}
		})
	}
}

func TestPayPalTransactionReconciliationPreviewRequiresExactReadPermission(t *testing.T) {
	service := NewSyntheticPayPalTransactionReconciliationPreviewService()
	permissions := []PayPalTransactionReconciliationPermission{
		{Operation: "paypal.transaction.search.read", ExactOAuthScope: PayPalTransactionSearchScope, ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalTransactionReconciliationOperation, ExactOAuthScope: "https://uri.paypal.com/services/payments/refund", ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalTransactionReconciliationOperation, ExactOAuthScope: PayPalTransactionSearchScope, OwnerConfirmed: true},
		{Operation: PayPalTransactionReconciliationOperation, ExactOAuthScope: PayPalTransactionSearchScope, ReadOnly: true},
	}
	for _, permission := range permissions {
		if _, err := service.Preview(context.Background(), permission); !errors.Is(err, ErrPayPalTransactionReconciliationPermission) {
			t.Errorf("Preview(permission=%+v) error = %v, want exact permission rejection", permission, err)
		}
	}
}

func TestPayPalTransactionSearchBindsFixedIdentifierWithoutReturningItInRows(t *testing.T) {
	expectation := syntheticPayPalTransactionExpectation()
	provider := &recordingTransactionReconciliationProvider{page: PayPalTransactionSearchProviderPage{Records: []PayPalTransactionSearchRawRecord{transactionReconciliationRaw(expectation)}}}
	service := &PayPalTransactionReconciliationPreviewService{provider: provider, now: time.Now}
	if _, err := service.Preview(context.Background(), validTransactionReconciliationPermission()); err != nil {
		t.Fatalf("Preview() error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].TransactionID != PayPalTransactionSearchSyntheticID ||
		provider.queries[0].Fields != "transaction_info" || !provider.queries[0].BalanceAffectingRecordsOnly || provider.queries[0].PageSize != 2 {
		t.Fatalf("provider queries = %+v, want one bounded exact-ID read", provider.queries)
	}
}

func validTransactionReconciliationPermission() PayPalTransactionReconciliationPermission {
	return PayPalTransactionReconciliationPermission{
		Operation: PayPalTransactionReconciliationOperation, ExactOAuthScope: PayPalTransactionSearchScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
}

func transactionReconciliationRaw(expectation PayPalTransactionReconciliationExpectation) PayPalTransactionSearchRawRecord {
	return PayPalTransactionSearchRawRecord{
		TransactionID: expectation.TransactionID, PayPalAccountID: "SYNTHETIC-ACCOUNT-001",
		PayerEmail: "synthetic-payer-one@example.test", PayerName: "Synthetic Payer One",
		Subject: "Synthetic transaction search sample", Note: "Fixture only; not a payment record.",
		OccurredAt: expectation.OccurredAt, Status: expectation.Status,
		GrossAmount: expectation.GrossAmount, CurrencyCode: expectation.CurrencyCode,
	}
}

type staticTransactionReconciliationProvider struct {
	page PayPalTransactionSearchProviderPage
	err  error
}

func (provider staticTransactionReconciliationProvider) SearchTransactions(
	_ context.Context,
	_ PayPalTransactionSearchProviderQuery,
) (PayPalTransactionSearchProviderPage, error) {
	return provider.page, provider.err
}

type recordingTransactionReconciliationProvider struct {
	page    PayPalTransactionSearchProviderPage
	queries []PayPalTransactionSearchProviderQuery
}

func (provider *recordingTransactionReconciliationProvider) SearchTransactions(
	_ context.Context,
	query PayPalTransactionSearchProviderQuery,
) (PayPalTransactionSearchProviderPage, error) {
	provider.queries = append(provider.queries, query)
	return provider.page, nil
}
