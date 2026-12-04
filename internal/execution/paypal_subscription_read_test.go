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

func TestPayPalSubscriptionListReturnsBoundedRedactedSyntheticRows(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	fixtures := syntheticPayPalSubscriptions()
	provider := &fakePayPalSubscriptionReadProvider{items: fixtures}
	service := syntheticPayPalSubscriptionTestService(provider, now)

	first, err := service.List(context.Background(), PayPalSubscriptionListQuery{}, permittedPayPalSubscriptionList())
	if err != nil {
		t.Fatalf("PayPalSubscriptionReadService.List(default page) error = %v, want nil", err)
	}
	if len(provider.listQueries) != 1 || provider.listQueries[0] != (PayPalSubscriptionListProviderQuery{Page: 1, PageSize: PayPalSubscriptionPageSize}) {
		t.Fatalf("ListSubscriptions queries = %+v, want page 1 with fixed page size %d", provider.listQueries, PayPalSubscriptionPageSize)
	}
	if !first.SyntheticOnly || first.Page != 1 || first.PageSize != PayPalSubscriptionPageSize || !first.HasMore || len(first.Items) != PayPalSubscriptionPageSize {
		t.Fatalf("PayPalSubscriptionReadService.List(page 1) = %+v, want ten rows and a second page", first)
	}
	if first.Permission.Operation != PayPalSubscriptionListOperation || first.Permission.ProviderOperation != PayPalSubscriptionListEndpoint ||
		first.Permission.ExactOAuthScope != PayPalSubscriptionReadScope || first.Permission.ScopeDescription != PayPalSubscriptionScopeDescription ||
		first.Permission.Access != "read_only" || !first.Permission.OwnerConfirmed || first.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("list permission receipt = %+v, want exact broad subscription scope and unqualified merchant permission", first.Permission)
	}
	if first.Receipt.Operation != PayPalSubscriptionListOperation || first.Receipt.ProviderOperation != PayPalSubscriptionListEndpoint ||
		first.Receipt.ExactOAuthScope != PayPalSubscriptionReadScope || first.Receipt.ResultCount != PayPalSubscriptionPageSize ||
		first.Receipt.MaximumResults != PayPalSubscriptionPageSize || first.Receipt.ProviderAttempts != 1 ||
		first.Receipt.Provider != "deterministic_synthetic_fake" || !first.Receipt.SyntheticOnly || !first.Receipt.ReadOnly ||
		first.Receipt.ExternalProviderContacted || first.Receipt.ProviderWritesAttempted || len(first.Receipt.ResultSHA256) != 64 {
		t.Fatalf("list receipt = %+v, want bounded synthetic no-contact/no-write metadata and result digest", first.Receipt)
	}
	for index, row := range first.Items {
		if row.SubscriptionID != fixtures[index].SubscriptionID || row.Label != fmt.Sprintf("Subscription %02d", index+1) ||
			row.Status != fixtures[index].Status || row.PlanID != fixtures[index].PlanID || row.CreateTime != fixtures[index].CreateTime ||
			row.StatusUpdateTime == nil || !row.StatusUpdateTime.Equal(*fixtures[index].StatusUpdateTime) {
			t.Errorf("list row %d = %+v, want bounded ID, status, plan ID, and timestamps", index, row)
		}
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("json.Marshal(list response) error = %v, want nil", err)
	}
	for _, private := range []string{
		"Private Name", "subscriber-01@example.test", "5550100", "Synthetic Address", "synthetic-payment-source-private",
		"synthetic-last-payment-private", "synthetic-balance-private", "private label", "private details", "synthetic-custom-id-private",
		"example.test/private-return", "example.test/paypal", `"subscriber_email"`, `"shipping_address"`, `"payment_source"`,
		`"last_payment_details"`, `"outstanding_balance"`, `"plan_description"`, `"custom_id"`, `"links"`,
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized subscription list exposed %q, want subscriber, payment, plan free text, and HATEOAS links redacted", private)
		}
	}

	second, err := service.List(context.Background(), PayPalSubscriptionListQuery{Page: 2}, permittedPayPalSubscriptionList())
	if err != nil {
		t.Fatalf("PayPalSubscriptionReadService.List(page 2) error = %v, want nil", err)
	}
	if len(provider.listQueries) != 2 || provider.listQueries[1] != (PayPalSubscriptionListProviderQuery{Page: 2, PageSize: PayPalSubscriptionPageSize}) ||
		len(second.Items) != 2 || second.HasMore || second.Receipt.Page != 2 {
		t.Fatalf("page 2 result = %+v and queries %+v, want last two fixtures and no next page", second, provider.listQueries)
	}
}

func TestPayPalSubscriptionShowReturnsAllowlistedBillingStateOnly(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	fixtures := syntheticPayPalSubscriptions()
	provider := &fakePayPalSubscriptionReadProvider{items: fixtures}
	service := syntheticPayPalSubscriptionTestService(provider, now)

	got, err := service.Show(context.Background(), PayPalSubscriptionShowQuery{SubscriptionID: PayPalSubscriptionSyntheticFirstID}, permittedPayPalSubscriptionShow())
	if err != nil {
		t.Fatalf("PayPalSubscriptionReadService.Show(%q) error = %v, want nil", PayPalSubscriptionSyntheticFirstID, err)
	}
	if len(provider.showQueries) != 1 || provider.showQueries[0].SubscriptionID != PayPalSubscriptionSyntheticFirstID {
		t.Fatalf("ShowSubscription queries = %+v, want one exact synthetic fixture ID", provider.showQueries)
	}
	if !got.SyntheticOnly || got.Subscription.SubscriptionID != fixtures[0].SubscriptionID || got.Subscription.Status != "ACTIVE" ||
		got.Subscription.PlanID != fixtures[0].PlanID || got.Subscription.Quantity != "1" || got.Subscription.FailedPaymentsCount != 0 ||
		got.Subscription.NextBillingTime == nil || !got.Subscription.NextBillingTime.Equal(*fixtures[0].NextBillingTime) ||
		got.Permission.Operation != PayPalSubscriptionShowOperation || got.Permission.ProviderOperation != PayPalSubscriptionShowEndpoint ||
		got.Permission.ExactOAuthScope != PayPalSubscriptionReadScope || got.Permission.ProviderPermissionState != "not_qualified" ||
		got.Receipt.Operation != PayPalSubscriptionShowOperation || got.Receipt.ProviderAttempts != 1 || got.Receipt.MaximumResults != 1 ||
		!got.Receipt.ReadOnly || got.Receipt.ExternalProviderContacted || got.Receipt.ProviderWritesAttempted {
		t.Fatalf("show result = %+v, want allowlisted status and synthetic billing metadata", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal(show response) error = %v, want nil", err)
	}
	for _, private := range []string{
		"Private Name", "subscriber-01@example.test", "5550100", "Synthetic Address", "synthetic-payment-source-private",
		"synthetic-last-payment-private", "synthetic-balance-private", "private label", "private details", "synthetic-custom-id-private",
		"example.test/private-return", "example.test/paypal", `"subscriber_email"`, `"shipping_address"`, `"payment_source"`,
		`"last_payment_details"`, `"outstanding_balance"`, `"plan_description"`, `"custom_id"`, `"links"`,
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized subscription detail exposed %q, want subscriber, payment, plan free text, and HATEOAS links redacted", private)
		}
	}
}

func TestPayPalSubscriptionRejectsPermissionAndUnboundedQueriesBeforeProviderCall(t *testing.T) {
	permissions := []PayPalSubscriptionReadPermission{
		{Operation: "paypal.subscriptions.cancel", ExactOAuthScope: PayPalSubscriptionReadScope, ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalSubscriptionListOperation, ExactOAuthScope: "https://uri.paypal.com/services/subscriptions/write", ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalSubscriptionListOperation, ExactOAuthScope: PayPalSubscriptionReadScope, OwnerConfirmed: true},
		{Operation: PayPalSubscriptionListOperation, ExactOAuthScope: PayPalSubscriptionReadScope, ReadOnly: true},
	}
	for index, permission := range permissions {
		provider := &fakePayPalSubscriptionReadProvider{items: syntheticPayPalSubscriptions()}
		service := syntheticPayPalSubscriptionTestService(provider, time.Now().UTC())
		_, err := service.List(context.Background(), PayPalSubscriptionListQuery{Page: 1}, permission)
		if !errors.Is(err, ErrPayPalSubscriptionPermission) || len(provider.listQueries) != 0 {
			t.Errorf("List permission %d error=%v calls=%d, want permission error before provider", index, err, len(provider.listQueries))
		}
	}
	for _, page := range []int{-1, PayPalSubscriptionMaxPage + 1} {
		provider := &fakePayPalSubscriptionReadProvider{items: syntheticPayPalSubscriptions()}
		service := syntheticPayPalSubscriptionTestService(provider, time.Now().UTC())
		_, err := service.List(context.Background(), PayPalSubscriptionListQuery{Page: page}, permittedPayPalSubscriptionList())
		if !errors.Is(err, ErrPayPalSubscriptionQuery) || len(provider.listQueries) != 0 {
			t.Errorf("List page %d error=%v calls=%d, want bounded-query error before provider", page, err, len(provider.listQueries))
		}
	}
	for _, id := range []string{"", "I-REALPAYPAL", "SYNTHETIC-SUBSCRIPTION-013", "SYNTHETIC-SUBSCRIPTION-001/cancel"} {
		provider := &fakePayPalSubscriptionReadProvider{items: syntheticPayPalSubscriptions()}
		service := syntheticPayPalSubscriptionTestService(provider, time.Now().UTC())
		_, err := service.Show(context.Background(), PayPalSubscriptionShowQuery{SubscriptionID: id}, permittedPayPalSubscriptionShow())
		if !errors.Is(err, ErrPayPalSubscriptionQuery) || len(provider.showQueries) != 0 {
			t.Errorf("Show ID %q error=%v calls=%d, want fixture-ID error before provider", id, err, len(provider.showQueries))
		}
	}
	provider := &fakePayPalSubscriptionReadProvider{items: syntheticPayPalSubscriptions()}
	service := syntheticPayPalSubscriptionTestService(provider, time.Now().UTC())
	wrongOperation := PayPalSubscriptionReadPermission{Operation: PayPalSubscriptionListOperation, ExactOAuthScope: PayPalSubscriptionReadScope, ReadOnly: true, OwnerConfirmed: true}
	_, err := service.Show(context.Background(), PayPalSubscriptionShowQuery{SubscriptionID: PayPalSubscriptionSyntheticFirstID}, wrongOperation)
	if !errors.Is(err, ErrPayPalSubscriptionPermission) || len(provider.showQueries) != 0 {
		t.Errorf("Show list-operation permission error=%v calls=%d, want exact-operation denial before provider", err, len(provider.showQueries))
	}
}

func TestPayPalSubscriptionFailsClosedOnMalformedProviderRows(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	valid := syntheticPayPalSubscriptions()
	tests := []struct {
		name string
		page PayPalSubscriptionProviderPage
	}{
		{name: "too many rows", page: PayPalSubscriptionProviderPage{Items: valid[:11], TotalItems: 12, TotalPages: 2}},
		{name: "wrong total pages", page: PayPalSubscriptionProviderPage{Items: valid[:10], TotalItems: 12, TotalPages: 3}},
		{name: "negative total", page: PayPalSubscriptionProviderPage{Items: valid[:10], TotalItems: -1, TotalPages: 2}},
		{name: "non-fixture ID", page: PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{mutatePayPalSubscription(valid[0], func(item *PayPalSubscriptionRaw) { item.SubscriptionID = "I-REALPAYPAL" })}, TotalItems: 1, TotalPages: 1}},
		{name: "non-fixture plan", page: PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{mutatePayPalSubscription(valid[0], func(item *PayPalSubscriptionRaw) { item.PlanID = "P-REALPAYPAL" })}, TotalItems: 1, TotalPages: 1}},
		{name: "unsupported status", page: PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{mutatePayPalSubscription(valid[0], func(item *PayPalSubscriptionRaw) { item.Status = "PRIVATE_STATUS" })}, TotalItems: 1, TotalPages: 1}},
		{name: "bad quantity", page: PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{mutatePayPalSubscription(valid[0], func(item *PayPalSubscriptionRaw) { item.Quantity = "-1" })}, TotalItems: 1, TotalPages: 1}},
		{name: "negative failure count", page: PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{mutatePayPalSubscription(valid[0], func(item *PayPalSubscriptionRaw) { item.FailedPaymentsCount = -1 })}, TotalItems: 1, TotalPages: 1}},
		{name: "duplicate subscription ID", page: PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{valid[0], valid[0]}, TotalItems: 2, TotalPages: 1}},
		{name: "update before creation", page: PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{mutatePayPalSubscription(valid[0], func(item *PayPalSubscriptionRaw) {
			earlier := item.CreateTime.Add(-time.Hour)
			item.UpdateTime = &earlier
		})}, TotalItems: 1, TotalPages: 1}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalSubscriptionReadProvider{listPage: &testCase.page}
			service := syntheticPayPalSubscriptionTestService(provider, now)
			_, err := service.List(context.Background(), PayPalSubscriptionListQuery{Page: 1}, permittedPayPalSubscriptionList())
			if !errors.Is(err, ErrPayPalSubscriptionResult) {
				t.Fatalf("List(malformed provider page %q) error = %v, want result validation error", testCase.name, err)
			}
		})
	}
	mismatched := mutatePayPalSubscription(valid[0], func(item *PayPalSubscriptionRaw) { item.SubscriptionID = "SYNTHETIC-SUBSCRIPTION-002" })
	provider := &fakePayPalSubscriptionReadProvider{showItem: &mismatched}
	service := syntheticPayPalSubscriptionTestService(provider, now)
	_, err := service.Show(context.Background(), PayPalSubscriptionShowQuery{SubscriptionID: PayPalSubscriptionSyntheticFirstID}, permittedPayPalSubscriptionShow())
	if !errors.Is(err, ErrPayPalSubscriptionResult) {
		t.Errorf("Show(provider returned mismatched fixture ID) error = %v, want result validation error", err)
	}
	provider = &fakePayPalSubscriptionReadProvider{}
	service = syntheticPayPalSubscriptionTestService(provider, now)
	_, err = service.Show(context.Background(), PayPalSubscriptionShowQuery{SubscriptionID: PayPalSubscriptionSyntheticFirstID}, permittedPayPalSubscriptionShow())
	if !errors.Is(err, ErrPayPalSubscriptionNotFound) || len(provider.showQueries) != 1 {
		t.Errorf("Show(missing fixture) error=%v calls=%d, want not-found after one read", err, len(provider.showQueries))
	}
}

func TestPayPalSubscriptionRetriesOnlyRetryableReadsAndHonorsCanceledContext(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	provider := &fakePayPalSubscriptionReadProvider{items: syntheticPayPalSubscriptions(), listErrors: []error{payPalSubscriptionReadError{retryable: true}}}
	service := syntheticPayPalSubscriptionTestService(provider, now)
	result, err := service.List(context.Background(), PayPalSubscriptionListQuery{Page: 1}, permittedPayPalSubscriptionList())
	if err != nil || len(provider.listQueries) != 2 || result.Receipt.ProviderAttempts != 2 {
		t.Fatalf("List(retryable read) = %+v error=%v calls=%d, want one bounded retry", result, err, len(provider.listQueries))
	}
	provider = &fakePayPalSubscriptionReadProvider{showErrors: []error{payPalSubscriptionReadError{retryable: false}}}
	service = syntheticPayPalSubscriptionTestService(provider, now)
	_, err = service.Show(context.Background(), PayPalSubscriptionShowQuery{SubscriptionID: PayPalSubscriptionSyntheticFirstID}, permittedPayPalSubscriptionShow())
	if !errors.Is(err, ErrPayPalSubscriptionProvider) || len(provider.showQueries) != 1 {
		t.Errorf("Show(non-retryable provider error) = %v calls=%d, want no retry", err, len(provider.showQueries))
	}
	provider = &fakePayPalSubscriptionReadProvider{items: syntheticPayPalSubscriptions()}
	service = syntheticPayPalSubscriptionTestService(provider, now)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = service.List(ctx, PayPalSubscriptionListQuery{Page: 1}, permittedPayPalSubscriptionList())
	if !errors.Is(err, ErrPayPalSubscriptionProvider) || len(provider.listQueries) != 0 {
		t.Errorf("List(canceled context) = %v calls=%d, want fail before provider", err, len(provider.listQueries))
	}
}

type fakePayPalSubscriptionReadProvider struct {
	items       []PayPalSubscriptionRaw
	listPage    *PayPalSubscriptionProviderPage
	showItem    *PayPalSubscriptionRaw
	listErrors  []error
	showErrors  []error
	listQueries []PayPalSubscriptionListProviderQuery
	showQueries []PayPalSubscriptionShowProviderQuery
}

func (provider *fakePayPalSubscriptionReadProvider) ListSubscriptions(_ context.Context, query PayPalSubscriptionListProviderQuery) (PayPalSubscriptionProviderPage, error) {
	provider.listQueries = append(provider.listQueries, query)
	if len(provider.listErrors) > 0 {
		err := provider.listErrors[0]
		provider.listErrors = provider.listErrors[1:]
		return PayPalSubscriptionProviderPage{}, err
	}
	if provider.listPage != nil {
		return *provider.listPage, nil
	}
	start := (query.Page - 1) * query.PageSize
	if start >= len(provider.items) {
		return PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{}, TotalItems: len(provider.items), TotalPages: (len(provider.items) + query.PageSize - 1) / query.PageSize}, nil
	}
	end := min(start+query.PageSize, len(provider.items))
	return PayPalSubscriptionProviderPage{Items: provider.items[start:end], TotalItems: len(provider.items), TotalPages: (len(provider.items) + query.PageSize - 1) / query.PageSize}, nil
}

func (provider *fakePayPalSubscriptionReadProvider) ShowSubscription(_ context.Context, query PayPalSubscriptionShowProviderQuery) (PayPalSubscriptionRaw, error) {
	provider.showQueries = append(provider.showQueries, query)
	if len(provider.showErrors) > 0 {
		err := provider.showErrors[0]
		provider.showErrors = provider.showErrors[1:]
		return PayPalSubscriptionRaw{}, err
	}
	if provider.showItem != nil {
		return *provider.showItem, nil
	}
	for _, subscription := range provider.items {
		if subscription.SubscriptionID == query.SubscriptionID {
			return subscription, nil
		}
	}
	return PayPalSubscriptionRaw{}, ErrPayPalSubscriptionNotFound
}

type payPalSubscriptionReadError struct{ retryable bool }

func (err payPalSubscriptionReadError) Error() string       { return "synthetic subscription provider error" }
func (err payPalSubscriptionReadError) ReadRetryable() bool { return err.retryable }

func syntheticPayPalSubscriptionTestService(provider paypalSubscriptionReadProvider, now time.Time) *PayPalSubscriptionReadService {
	return &PayPalSubscriptionReadService{provider: provider, now: func() time.Time { return now }}
}

func permittedPayPalSubscriptionList() PayPalSubscriptionReadPermission {
	return PayPalSubscriptionReadPermission{Operation: PayPalSubscriptionListOperation, ExactOAuthScope: PayPalSubscriptionReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func permittedPayPalSubscriptionShow() PayPalSubscriptionReadPermission {
	return PayPalSubscriptionReadPermission{Operation: PayPalSubscriptionShowOperation, ExactOAuthScope: PayPalSubscriptionReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func mutatePayPalSubscription(subscription PayPalSubscriptionRaw, mutate func(*PayPalSubscriptionRaw)) PayPalSubscriptionRaw {
	mutate(&subscription)
	return subscription
}
