package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPayPalDisputesListReturnsBoundedRedactedSellerCaseSummary(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	provider := &fakePayPalDisputesReadProvider{items: syntheticPayPalDisputes()}
	service := syntheticPayPalDisputesTestService(provider, now)

	first, err := service.List(context.Background(), PayPalDisputesListQuery{}, permittedPayPalDisputesList())
	if err != nil {
		t.Fatalf("PayPalDisputesReadService.List(default page) error = %v, want nil", err)
	}
	if len(provider.listQueries) != 1 || provider.listQueries[0] != (PayPalDisputesListProviderQuery{Page: 1, PageSize: PayPalDisputesPageSize}) {
		t.Fatalf("ListDisputes queries = %+v, want page 1 with fixed page size %d", provider.listQueries, PayPalDisputesPageSize)
	}
	if !first.SyntheticOnly || first.Page != 1 || first.PageSize != PayPalDisputesPageSize || !first.HasMore || len(first.Items) != PayPalDisputesPageSize {
		t.Fatalf("PayPalDisputesReadService.List(page 1) = %+v, want bounded first page and more available", first)
	}
	if first.Permission.Operation != PayPalDisputesListOperation || first.Permission.ProviderOperation != PayPalDisputesListEndpoint ||
		first.Permission.ExactOAuthScope != PayPalDisputesReadScope || !strings.Contains(first.Permission.ScopeDescription, "shared by list and detail") ||
		first.Permission.Access != "read_only" || !first.Permission.OwnerConfirmed || first.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("list permission receipt = %+v, want exact seller-read scope and unqualified merchant permission", first.Permission)
	}
	if first.Receipt.Operation != PayPalDisputesListOperation || first.Receipt.ProviderOperation != PayPalDisputesListEndpoint ||
		first.Receipt.ExactOAuthScope != PayPalDisputesReadScope || first.Receipt.ResultCount != PayPalDisputesPageSize ||
		first.Receipt.MaximumResults != PayPalDisputesPageSize || first.Receipt.ProviderAttempts != 1 ||
		first.Receipt.Provider != "deterministic_synthetic_fake" || !first.Receipt.SyntheticOnly || !first.Receipt.ReadOnly ||
		first.Receipt.ExternalProviderContacted || first.Receipt.ProviderWritesAttempted {
		t.Fatalf("list receipt = %+v, want bounded synthetic no-contact/no-write metadata", first.Receipt)
	}
	for index, row := range first.Items {
		if row.DisputeID != syntheticPayPalDisputes()[index].DisputeID || row.Label != fmt.Sprintf("Dispute %02d", index+1) ||
			row.Reason == "" || row.Status == "" || row.DisputeState == "" || row.LifecycleStage == "" || row.Channel == "" ||
			row.Amount.CurrencyCode != "USD" || row.Amount.Value == "" {
			t.Errorf("list dispute row %d = %+v, want synthetic ID, generic label, validated status and bounded amount", index, row)
		}
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("json.Marshal(list response) error = %v, want nil", err)
	}
	for _, private := range []string{
		"Private Name", "buyer-01@example.test", "seller@example.test", "SYNTHETIC-TRANSACTION-001", "SYNTHETIC-INVOICE-001",
		"private label", "private details", "private content", "example.test/private-dispute-document", "example.test/paypal/",
		"\"buyer_name\"", "\"buyer_email\"", "\"seller_email\"", "\"transaction_ids\"", "\"messages\"", "\"evidence_notes\"", "\"document_urls\"", "\"action_links\"",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized dispute list exposed %q, want parties, transaction data, free text, evidence, and links redacted", private)
		}
	}

	second, err := service.List(context.Background(), PayPalDisputesListQuery{Page: 2}, permittedPayPalDisputesList())
	if err != nil {
		t.Fatalf("PayPalDisputesReadService.List(page 2) error = %v, want nil", err)
	}
	if len(provider.listQueries) != 2 || provider.listQueries[1] != (PayPalDisputesListProviderQuery{Page: 2, PageSize: PayPalDisputesPageSize}) ||
		len(second.Items) != 2 || second.HasMore || second.Receipt.Page != 2 {
		t.Fatalf("page 2 result = %+v and queries %+v, want two remaining fixtures and no next page", second, provider.listQueries)
	}
}

func TestPayPalDisputesShowReturnsRedactedFixtureAndSellerDeadline(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	fixtures := syntheticPayPalDisputes()
	provider := &fakePayPalDisputesReadProvider{items: fixtures}
	service := syntheticPayPalDisputesTestService(provider, now)

	got, err := service.Show(context.Background(), PayPalDisputeShowQuery{DisputeID: PayPalDisputesSyntheticFirstID}, permittedPayPalDisputesShow())
	if err != nil {
		t.Fatalf("PayPalDisputesReadService.Show(%q) error = %v, want nil", PayPalDisputesSyntheticFirstID, err)
	}
	if len(provider.showQueries) != 1 || provider.showQueries[0].DisputeID != PayPalDisputesSyntheticFirstID {
		t.Fatalf("ShowDispute queries = %+v, want one exact synthetic fixture ID", provider.showQueries)
	}
	if !got.SyntheticOnly || got.Dispute.DisputeID != PayPalDisputesSyntheticFirstID || got.Dispute.Reason != fixtures[0].Reason ||
		got.Dispute.Status != fixtures[0].Status || got.Dispute.DisputeState != fixtures[0].DisputeState ||
		got.Dispute.LifecycleStage != fixtures[0].LifecycleStage || got.Dispute.Channel != fixtures[0].Channel ||
		got.Dispute.SellerResponseDueDate == nil || !got.Dispute.SellerResponseDueDate.Equal(*fixtures[0].SellerResponseDueDate) {
		t.Fatalf("PayPalDisputesReadService.Show(first fixture) = %+v, want allowlisted case fields and its synthetic seller deadline", got)
	}
	secondProvider := &fakePayPalDisputesReadProvider{items: fixtures}
	secondService := syntheticPayPalDisputesTestService(secondProvider, now)
	deadline, err := secondService.Show(context.Background(), PayPalDisputeShowQuery{DisputeID: "SYNTHETIC-DISPUTE-001"}, permittedPayPalDisputesShow())
	if err != nil {
		t.Fatalf("PayPalDisputesReadService.Show(seller-response fixture) error = %v, want nil", err)
	}
	if deadline.Dispute.Status != "WAITING_FOR_SELLER_RESPONSE" || deadline.Dispute.SellerResponseDueDate == nil ||
		!deadline.Dispute.SellerResponseDueDate.Equal(*fixtures[0].SellerResponseDueDate) {
		t.Fatalf("seller-response detail = %+v, want exact synthetic seller response deadline", deadline.Dispute)
	}
	if got.Permission.Operation != PayPalDisputesShowOperation || got.Permission.ProviderOperation != PayPalDisputesShowEndpoint ||
		got.Permission.ExactOAuthScope != PayPalDisputesReadScope || got.Permission.ProviderPermissionState != "not_qualified" ||
		got.Receipt.Operation != PayPalDisputesShowOperation || got.Receipt.ProviderAttempts != 1 || got.Receipt.MaximumResults != 1 ||
		!got.Receipt.ReadOnly || got.Receipt.ExternalProviderContacted || got.Receipt.ProviderWritesAttempted {
		t.Fatalf("show permission/receipt = %+v / %+v, want fixed synthetic read and unqualified provider access", got.Permission, got.Receipt)
	}
	encoded, err := json.Marshal(deadline)
	if err != nil {
		t.Fatalf("json.Marshal(show response) error = %v, want nil", err)
	}
	for _, private := range []string{"Private Name", "buyer-01@example.test", "seller@example.test", "SYNTHETIC-TRANSACTION-001", "SYNTHETIC-INVOICE-001", "private label", "private details", "private content", "example.test/private-dispute-document", "example.test/paypal/", "\"messages\"", "\"evidence_notes\"", "\"action_links\""} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized dispute detail exposed %q, want party data, communication, evidence, and action links omitted", private)
		}
	}
}

func TestPayPalDisputesRejectsInvalidOperationPermissionAndQueryBeforeProviderCall(t *testing.T) {
	permissions := []PayPalDisputesReadPermission{
		{Operation: "paypal.disputes.respond", ExactOAuthScope: PayPalDisputesReadScope, ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalDisputesListOperation, ExactOAuthScope: "https://uri.paypal.com/services/disputes/update-seller", ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalDisputesListOperation, ExactOAuthScope: PayPalDisputesReadScope, OwnerConfirmed: true},
		{Operation: PayPalDisputesListOperation, ExactOAuthScope: PayPalDisputesReadScope, ReadOnly: true},
	}
	for index, permission := range permissions {
		provider := &fakePayPalDisputesReadProvider{items: syntheticPayPalDisputes()}
		service := syntheticPayPalDisputesTestService(provider, time.Now().UTC())
		_, err := service.List(context.Background(), PayPalDisputesListQuery{Page: 1}, permission)
		if !errors.Is(err, ErrPayPalDisputesPermission) {
			t.Errorf("PayPalDisputesReadService.List(permission %d) error = %v, want permission error", index, err)
		}
		if len(provider.listQueries) != 0 {
			t.Errorf("ListDisputes calls for invalid permission %d = %d, want zero", index, len(provider.listQueries))
		}
	}
	for _, page := range []int{-1, PayPalDisputesMaxPage + 1} {
		provider := &fakePayPalDisputesReadProvider{items: syntheticPayPalDisputes()}
		service := syntheticPayPalDisputesTestService(provider, time.Now().UTC())
		_, err := service.List(context.Background(), PayPalDisputesListQuery{Page: page}, permittedPayPalDisputesList())
		if !errors.Is(err, ErrPayPalDisputesQuery) || len(provider.listQueries) != 0 {
			t.Errorf("PayPalDisputesReadService.List(page=%d) error = %v calls=%d, want query error before provider", page, err, len(provider.listQueries))
		}
	}
	for _, id := range []string{"", "OTHER-DISPUTE-001", "SYNTHETIC-DISPUTE-013", "SYNTHETIC-DISPUTE-001/provide-evidence"} {
		provider := &fakePayPalDisputesReadProvider{items: syntheticPayPalDisputes()}
		service := syntheticPayPalDisputesTestService(provider, time.Now().UTC())
		_, err := service.Show(context.Background(), PayPalDisputeShowQuery{DisputeID: id}, permittedPayPalDisputesShow())
		if !errors.Is(err, ErrPayPalDisputesQuery) || len(provider.showQueries) != 0 {
			t.Errorf("PayPalDisputesReadService.Show(disputeID=%q) error = %v calls=%d, want fixture-ID error before provider", id, err, len(provider.showQueries))
		}
	}
	provider := &fakePayPalDisputesReadProvider{items: syntheticPayPalDisputes()}
	service := syntheticPayPalDisputesTestService(provider, time.Now().UTC())
	wrongShowPermission := PayPalDisputesReadPermission{Operation: PayPalDisputesListOperation, ExactOAuthScope: PayPalDisputesReadScope, ReadOnly: true, OwnerConfirmed: true}
	_, err := service.Show(context.Background(), PayPalDisputeShowQuery{DisputeID: PayPalDisputesSyntheticFirstID}, wrongShowPermission)
	if !errors.Is(err, ErrPayPalDisputesPermission) || len(provider.showQueries) != 0 {
		t.Errorf("PayPalDisputesReadService.Show(list-operation permission) error=%v calls=%d, want exact-operation permission error before provider", err, len(provider.showQueries))
	}
}

func TestPayPalDisputesRejectsMalformedProviderResultsAndMissingFixtures(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	valid := syntheticPayPalDisputes()
	tests := []struct {
		name string
		page PayPalDisputesProviderPage
	}{
		{name: "too many rows", page: PayPalDisputesProviderPage{Items: valid[:11], TotalItems: 12, TotalPages: 2}},
		{name: "bad total pages", page: PayPalDisputesProviderPage{Items: valid[:10], TotalItems: 12, TotalPages: 3}},
		{name: "negative total", page: PayPalDisputesProviderPage{Items: valid[:10], TotalItems: -1, TotalPages: 2}},
		{name: "non-fixture ID", page: PayPalDisputesProviderPage{Items: []PayPalDisputeRaw{mutatePayPalDispute(valid[0], func(dispute *PayPalDisputeRaw) { dispute.DisputeID = "OTHER-DISPUTE-001" })}, TotalItems: 1, TotalPages: 1}},
		{name: "unsupported reason", page: PayPalDisputesProviderPage{Items: []PayPalDisputeRaw{mutatePayPalDispute(valid[0], func(dispute *PayPalDisputeRaw) { dispute.Reason = "PRIVATE_REASON" })}, TotalItems: 1, TotalPages: 1}},
		{name: "unsupported status", page: PayPalDisputesProviderPage{Items: []PayPalDisputeRaw{mutatePayPalDispute(valid[0], func(dispute *PayPalDisputeRaw) { dispute.Status = "PRIVATE_STATUS" })}, TotalItems: 1, TotalPages: 1}},
		{name: "invalid amount", page: PayPalDisputesProviderPage{Items: []PayPalDisputeRaw{mutatePayPalDispute(valid[0], func(dispute *PayPalDisputeRaw) { dispute.Amount.Value = "-1.00" })}, TotalItems: 1, TotalPages: 1}},
		{name: "future create time", page: PayPalDisputesProviderPage{Items: []PayPalDisputeRaw{mutatePayPalDispute(valid[0], func(dispute *PayPalDisputeRaw) { future := now.Add(time.Hour); dispute.CreateTime = future })}, TotalItems: 1, TotalPages: 1}},
		{name: "duplicate dispute ID", page: PayPalDisputesProviderPage{Items: []PayPalDisputeRaw{valid[0], valid[0]}, TotalItems: 2, TotalPages: 1}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalDisputesReadProvider{listPage: testCase.page}
			service := syntheticPayPalDisputesTestService(provider, now)
			_, err := service.List(context.Background(), PayPalDisputesListQuery{Page: 1}, permittedPayPalDisputesList())
			if !errors.Is(err, ErrPayPalDisputesResult) {
				t.Fatalf("PayPalDisputesReadService.List(malformed provider page %q) error = %v, want result validation error", testCase.name, err)
			}
		})
	}
	provider := &fakePayPalDisputesReadProvider{showItem: mutatePayPalDispute(valid[0], func(dispute *PayPalDisputeRaw) { dispute.DisputeID = "SYNTHETIC-DISPUTE-002" })}
	service := syntheticPayPalDisputesTestService(provider, now)
	_, err := service.Show(context.Background(), PayPalDisputeShowQuery{DisputeID: PayPalDisputesSyntheticFirstID}, permittedPayPalDisputesShow())
	if !errors.Is(err, ErrPayPalDisputesResult) {
		t.Errorf("PayPalDisputesReadService.Show(provider ID mismatch) error = %v, want result validation error", err)
	}
	provider = &fakePayPalDisputesReadProvider{}
	service = syntheticPayPalDisputesTestService(provider, now)
	_, err = service.Show(context.Background(), PayPalDisputeShowQuery{DisputeID: PayPalDisputesSyntheticFirstID}, permittedPayPalDisputesShow())
	if !errors.Is(err, ErrPayPalDisputesNotFound) || len(provider.showQueries) != 1 {
		t.Errorf("PayPalDisputesReadService.Show(missing fixture) error=%v calls=%d, want not-found after one read", err, len(provider.showQueries))
	}
}

func TestPayPalDisputesRetriesOnlyRetryableReadsAndFailsOnCanceledContext(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	provider := &fakePayPalDisputesReadProvider{items: syntheticPayPalDisputes(), listErrors: []error{payPalDisputesReadError{retryable: true}}}
	service := syntheticPayPalDisputesTestService(provider, now)
	result, err := service.List(context.Background(), PayPalDisputesListQuery{Page: 1}, permittedPayPalDisputesList())
	if err != nil || len(provider.listQueries) != 2 || result.Receipt.ProviderAttempts != 2 {
		t.Fatalf("PayPalDisputesReadService.List(retryable read) = %+v error=%v calls=%d, want one retry", result, err, len(provider.listQueries))
	}
	provider = &fakePayPalDisputesReadProvider{showErrors: []error{payPalDisputesReadError{retryable: false}}}
	service = syntheticPayPalDisputesTestService(provider, now)
	_, err = service.Show(context.Background(), PayPalDisputeShowQuery{DisputeID: PayPalDisputesSyntheticFirstID}, permittedPayPalDisputesShow())
	if !errors.Is(err, ErrPayPalDisputesProvider) || len(provider.showQueries) != 1 {
		t.Errorf("PayPalDisputesReadService.Show(non-retryable error) error=%v calls=%d, want no retry", err, len(provider.showQueries))
	}
	provider = &fakePayPalDisputesReadProvider{items: syntheticPayPalDisputes()}
	service = syntheticPayPalDisputesTestService(provider, now)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = service.List(ctx, PayPalDisputesListQuery{Page: 1}, permittedPayPalDisputesList())
	if !errors.Is(err, ErrPayPalDisputesProvider) || len(provider.listQueries) != 0 {
		t.Errorf("PayPalDisputesReadService.List(canceled context) error=%v calls=%d, want fail before provider call", err, len(provider.listQueries))
	}
}

type fakePayPalDisputesReadProvider struct {
	items       []PayPalDisputeRaw
	listPage    PayPalDisputesProviderPage
	showItem    PayPalDisputeRaw
	listErrors  []error
	showErrors  []error
	listQueries []PayPalDisputesListProviderQuery
	showQueries []PayPalDisputesShowProviderQuery
}

func (provider *fakePayPalDisputesReadProvider) ListDisputes(_ context.Context, query PayPalDisputesListProviderQuery) (PayPalDisputesProviderPage, error) {
	provider.listQueries = append(provider.listQueries, query)
	if len(provider.listErrors) > 0 {
		err := provider.listErrors[0]
		provider.listErrors = provider.listErrors[1:]
		return PayPalDisputesProviderPage{}, err
	}
	if provider.listPage.Items != nil {
		return provider.listPage, nil
	}
	start := (query.Page - 1) * query.PageSize
	if start >= len(provider.items) {
		return PayPalDisputesProviderPage{Items: []PayPalDisputeRaw{}, TotalItems: len(provider.items), TotalPages: (len(provider.items) + query.PageSize - 1) / query.PageSize}, nil
	}
	end := min(start+query.PageSize, len(provider.items))
	return PayPalDisputesProviderPage{Items: provider.items[start:end], TotalItems: len(provider.items), TotalPages: (len(provider.items) + query.PageSize - 1) / query.PageSize}, nil
}

func (provider *fakePayPalDisputesReadProvider) ShowDispute(_ context.Context, query PayPalDisputesShowProviderQuery) (PayPalDisputeRaw, error) {
	provider.showQueries = append(provider.showQueries, query)
	if len(provider.showErrors) > 0 {
		err := provider.showErrors[0]
		provider.showErrors = provider.showErrors[1:]
		return PayPalDisputeRaw{}, err
	}
	if provider.showItem.DisputeID != "" {
		return provider.showItem, nil
	}
	for _, dispute := range provider.items {
		if dispute.DisputeID == query.DisputeID {
			return dispute, nil
		}
	}
	return PayPalDisputeRaw{}, ErrPayPalDisputesNotFound
}

type payPalDisputesReadError struct{ retryable bool }

func (err payPalDisputesReadError) Error() string       { return "synthetic disputes provider error" }
func (err payPalDisputesReadError) ReadRetryable() bool { return err.retryable }

func syntheticPayPalDisputesTestService(provider paypalDisputesReadProvider, now time.Time) *PayPalDisputesReadService {
	return &PayPalDisputesReadService{provider: provider, now: func() time.Time { return now }}
}

func permittedPayPalDisputesList() PayPalDisputesReadPermission {
	return PayPalDisputesReadPermission{Operation: PayPalDisputesListOperation, ExactOAuthScope: PayPalDisputesReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func permittedPayPalDisputesShow() PayPalDisputesReadPermission {
	return PayPalDisputesReadPermission{Operation: PayPalDisputesShowOperation, ExactOAuthScope: PayPalDisputesReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func mutatePayPalDispute(dispute PayPalDisputeRaw, mutate func(*PayPalDisputeRaw)) PayPalDisputeRaw {
	mutate(&dispute)
	return dispute
}
