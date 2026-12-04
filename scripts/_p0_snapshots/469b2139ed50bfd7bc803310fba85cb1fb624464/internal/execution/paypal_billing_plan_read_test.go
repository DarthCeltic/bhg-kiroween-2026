package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalBillingPlanReadReturnsBoundedSyntheticListAndRedactedDetail(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	service := syntheticPayPalBillingPlanTestService(syntheticPayPalBillingPlanReadProvider{}, now)

	list, err := service.List(context.Background(), PayPalBillingPlanListQuery{Page: 1}, permittedPayPalBillingPlanList())
	if err != nil {
		t.Fatalf("list synthetic billing plans: %v", err)
	}
	if !list.SyntheticOnly || list.Page != 1 || list.PageSize != PayPalBillingPlanPageSize || !list.HasMore || len(list.Items) != PayPalBillingPlanPageSize {
		t.Fatalf("synthetic billing plan list = %+v, want ten rows, page one, and a bounded continuation", list)
	}
	if list.Items[0].PlanID != PayPalBillingPlanSyntheticFirstID || list.Items[0].ProductID != "SYNTHETIC-PRODUCT-001" ||
		list.Items[0].Label != "Billing plan 01" || list.Items[0].Status != "ACTIVE" || list.Items[0].BillingCycleCount != 2 {
		t.Fatalf("synthetic billing plan first row = %+v, want only stable identifiers and plan metadata", list.Items[0])
	}
	if list.Permission.Operation != PayPalBillingPlanListOperation || list.Permission.ProviderOperation != PayPalBillingPlanListEndpoint ||
		list.Permission.ExactOAuthScope != PayPalBillingPlanReadScope || list.Permission.ProviderPermissionState != "not_qualified" ||
		!list.Receipt.SyntheticOnly || !list.Receipt.ReadOnly || list.Receipt.ExternalProviderContacted || list.Receipt.ProviderWritesAttempted ||
		list.Receipt.ResultCount != 10 || list.Receipt.MaximumResults != 10 || list.Receipt.ProviderAttempts != 1 {
		t.Fatalf("synthetic billing plan list permission or receipt = %+v / %+v", list.Permission, list.Receipt)
	}
	encodedList, err := json.Marshal(list)
	if err != nil {
		t.Fatalf("marshal list: %v", err)
	}
	for _, private := range []string{"private merchant name", "free-text plan description", "private-return", "private-cancel", "example.test", "\"name\"", "\"description\"", "\"links\""} {
		if strings.Contains(string(encodedList), private) {
			t.Errorf("plan list exposed %q: %s", private, encodedList)
		}
	}

	secondPage, err := service.List(context.Background(), PayPalBillingPlanListQuery{Page: 2}, permittedPayPalBillingPlanList())
	if err != nil {
		t.Fatalf("list second synthetic billing plan page: %v", err)
	}
	if len(secondPage.Items) != 2 || secondPage.HasMore || secondPage.Items[0].Label != "Billing plan 11" || secondPage.Receipt.Page != 2 {
		t.Fatalf("synthetic billing plan second page = %+v, want two final rows and no continuation", secondPage)
	}

	show, err := service.Show(context.Background(), PayPalBillingPlanShowQuery{PlanID: PayPalBillingPlanSyntheticFirstID}, permittedPayPalBillingPlanShow())
	if err != nil {
		t.Fatalf("show synthetic billing plan: %v", err)
	}
	if !show.SyntheticOnly || show.Plan.PlanID != PayPalBillingPlanSyntheticFirstID || show.Plan.Label != "Billing plan 01" ||
		len(show.Plan.BillingCycles) != 2 || show.Plan.BillingCycles[0].TenureType != "TRIAL" ||
		show.Plan.BillingCycles[0].TotalCycles != 2 || show.Plan.BillingCycles[1].TenureType != "REGULAR" ||
		show.Plan.BillingCycles[1].Price != "20.00" || show.Permission.Operation != PayPalBillingPlanShowOperation ||
		show.Permission.ProviderOperation != PayPalBillingPlanShowEndpoint || show.Permission.ExactOAuthScope != PayPalBillingPlanReadScope ||
		show.Permission.ProviderPermissionState != "not_qualified" || !show.Receipt.ReadOnly || show.Receipt.ExternalProviderContacted || show.Receipt.ProviderWritesAttempted {
		t.Fatalf("synthetic billing plan detail = %+v, want bounded cycle and price summary with no qualified merchant permission", show)
	}
	encodedShow, err := json.Marshal(show)
	if err != nil {
		t.Fatalf("marshal detail: %v", err)
	}
	for _, private := range []string{"private merchant name", "free-text plan description", "private-return", "private-cancel", "example.test", "\"name\"", "\"description\"", "\"links\""} {
		if strings.Contains(string(encodedShow), private) {
			t.Errorf("plan detail exposed %q: %s", private, encodedShow)
		}
	}
}

func TestPayPalBillingPlanReadRejectsPermissionAndUnboundedQueriesBeforeProvider(t *testing.T) {
	provider := &fakePayPalBillingPlanReadProvider{listPage: syntheticPayPalBillingPlanPage(1), showPlan: syntheticPayPalBillingPlans()[0]}
	service := syntheticPayPalBillingPlanTestService(provider, time.Now())

	badPermissions := []PayPalBillingPlanReadPermission{
		{Operation: "paypal.billing_plans.create", ExactOAuthScope: PayPalBillingPlanReadScope, ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalBillingPlanListOperation, ExactOAuthScope: "wrong", ReadOnly: true, OwnerConfirmed: true},
		{Operation: PayPalBillingPlanListOperation, ExactOAuthScope: PayPalBillingPlanReadScope, ReadOnly: false, OwnerConfirmed: true},
		{Operation: PayPalBillingPlanListOperation, ExactOAuthScope: PayPalBillingPlanReadScope, ReadOnly: true, OwnerConfirmed: false},
	}
	for _, permission := range badPermissions {
		if _, err := service.List(context.Background(), PayPalBillingPlanListQuery{Page: 1}, permission); !errors.Is(err, ErrPayPalBillingPlanPermission) {
			t.Errorf("List with permission %+v = %v, want permission error", permission, err)
		}
	}
	for _, page := range []int{-1, 6, 1 << 30} {
		if _, err := service.List(context.Background(), PayPalBillingPlanListQuery{Page: page}, permittedPayPalBillingPlanList()); !errors.Is(err, ErrPayPalBillingPlanQuery) {
			t.Errorf("List page %d = %v, want query error", page, err)
		}
	}
	for _, planID := range []string{"P-REALPAYPAL", "SYNTHETIC-PLAN-013", "SYNTHETIC-PLAN-001/deactivate", "../SYNTHETIC-PLAN-001"} {
		if _, err := service.Show(context.Background(), PayPalBillingPlanShowQuery{PlanID: planID}, permittedPayPalBillingPlanShow()); !errors.Is(err, ErrPayPalBillingPlanQuery) {
			t.Errorf("Show ID %q = %v, want query error", planID, err)
		}
	}
	if provider.listCalls != 0 || provider.showCalls != 0 {
		t.Fatalf("rejected permission/query reached provider: list calls %d, show calls %d", provider.listCalls, provider.showCalls)
	}
}

func TestPayPalBillingPlanReadFailsClosedOnMalformedProviderResults(t *testing.T) {
	valid := syntheticPayPalBillingPlans()[0]
	tests := []struct {
		name string
		page PayPalBillingPlanProviderPage
	}{
		{name: "inconsistent page count", page: PayPalBillingPlanProviderPage{Items: []PayPalBillingPlanRaw{valid}, TotalItems: 12, TotalPages: 1}},
		{name: "underfilled declared page", page: PayPalBillingPlanProviderPage{Items: []PayPalBillingPlanRaw{valid}, TotalItems: 12, TotalPages: 2}},
		{name: "too many rows", page: PayPalBillingPlanProviderPage{Items: make([]PayPalBillingPlanRaw, PayPalBillingPlanPageSize+1), TotalItems: 11, TotalPages: 2}},
		{name: "duplicate plan ID", page: PayPalBillingPlanProviderPage{Items: []PayPalBillingPlanRaw{valid, valid}, TotalItems: 2, TotalPages: 1}},
		{name: "wrong product ID", page: PayPalBillingPlanProviderPage{Items: []PayPalBillingPlanRaw{mutatePayPalBillingPlan(valid, func(raw *PayPalBillingPlanRaw) { raw.ProductID = "PROD-LIVE" })}, TotalItems: 1, TotalPages: 1}},
		{name: "invalid billing price", page: PayPalBillingPlanProviderPage{Items: []PayPalBillingPlanRaw{mutatePayPalBillingPlan(valid, func(raw *PayPalBillingPlanRaw) { raw.Cycles[0].Price = "1e9" })}, TotalItems: 1, TotalPages: 1}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			service := syntheticPayPalBillingPlanTestService(&fakePayPalBillingPlanReadProvider{listPage: testCase.page}, time.Now())
			if _, err := service.List(context.Background(), PayPalBillingPlanListQuery{Page: 1}, permittedPayPalBillingPlanList()); !errors.Is(err, ErrPayPalBillingPlanResult) {
				t.Fatalf("List with malformed provider page = %v, want invalid result", err)
			}
		})
	}

	t.Run("detail mismatched ID and invalid cycle are rejected", func(t *testing.T) {
		badPlan := mutatePayPalBillingPlan(valid, func(raw *PayPalBillingPlanRaw) { raw.Cycles[0].Sequence = 2 })
		service := syntheticPayPalBillingPlanTestService(&fakePayPalBillingPlanReadProvider{showPlan: badPlan}, time.Now())
		if _, err := service.Show(context.Background(), PayPalBillingPlanShowQuery{PlanID: valid.PlanID}, permittedPayPalBillingPlanShow()); !errors.Is(err, ErrPayPalBillingPlanResult) {
			t.Fatalf("Show malformed plan detail = %v, want invalid result", err)
		}
		wrongID := mutatePayPalBillingPlan(valid, func(raw *PayPalBillingPlanRaw) { raw.PlanID = "SYNTHETIC-PLAN-002" })
		service = syntheticPayPalBillingPlanTestService(&fakePayPalBillingPlanReadProvider{showPlan: wrongID, ignoreShowQuery: true}, time.Now())
		if _, err := service.Show(context.Background(), PayPalBillingPlanShowQuery{PlanID: valid.PlanID}, permittedPayPalBillingPlanShow()); !errors.Is(err, ErrPayPalBillingPlanResult) {
			t.Fatalf("Show mismatched plan ID = %v, want invalid result", err)
		}
	})
}

func TestPayPalBillingPlanReadRetriesOnlyExplicitlyRetryableReads(t *testing.T) {
	validPage := syntheticPayPalBillingPlanPage(1)
	provider := &fakePayPalBillingPlanReadProvider{
		listPage:   validPage,
		listErrors: []error{payPalBillingPlanReadError{retryable: true}},
	}
	service := syntheticPayPalBillingPlanTestService(provider, time.Now())
	result, err := service.List(context.Background(), PayPalBillingPlanListQuery{Page: 1}, permittedPayPalBillingPlanList())
	if err != nil || result.Receipt.ProviderAttempts != 2 || provider.listCalls != 2 {
		t.Fatalf("retryable list result = %+v, err %v, provider calls %d; want one bounded retry", result, err, provider.listCalls)
	}

	provider = &fakePayPalBillingPlanReadProvider{listPage: validPage, listErrors: []error{errors.New("unclassified provider error")}}
	service = syntheticPayPalBillingPlanTestService(provider, time.Now())
	if _, err := service.List(context.Background(), PayPalBillingPlanListQuery{Page: 1}, permittedPayPalBillingPlanList()); !errors.Is(err, ErrPayPalBillingPlanProvider) || provider.listCalls != 1 {
		t.Fatalf("unclassified list error = %v after %d calls, want fail closed without retry", err, provider.listCalls)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider = &fakePayPalBillingPlanReadProvider{listPage: validPage}
	service = syntheticPayPalBillingPlanTestService(provider, time.Now())
	if _, err := service.List(ctx, PayPalBillingPlanListQuery{Page: 1}, permittedPayPalBillingPlanList()); !errors.Is(err, ErrPayPalBillingPlanProvider) || provider.listCalls != 0 {
		t.Fatalf("canceled list = %v after %d calls, want no provider call", err, provider.listCalls)
	}
}

func TestPayPalBillingPlanReadReceiptBindsTheRedactedResult(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	plan := syntheticPayPalBillingPlans()[0]
	firstService := syntheticPayPalBillingPlanTestService(&fakePayPalBillingPlanReadProvider{showPlan: plan}, now)
	first, err := firstService.Show(context.Background(), PayPalBillingPlanShowQuery{PlanID: plan.PlanID}, permittedPayPalBillingPlanShow())
	if err != nil {
		t.Fatalf("show first synthetic plan result: %v", err)
	}

	changed := mutatePayPalBillingPlan(plan, func(raw *PayPalBillingPlanRaw) { raw.Cycles[1].Price = "21.00" })
	secondService := syntheticPayPalBillingPlanTestService(&fakePayPalBillingPlanReadProvider{showPlan: changed}, now)
	second, err := secondService.Show(context.Background(), PayPalBillingPlanShowQuery{PlanID: plan.PlanID}, permittedPayPalBillingPlanShow())
	if err != nil {
		t.Fatalf("show changed synthetic plan result: %v", err)
	}
	if first.Receipt.QuerySHA256 != second.Receipt.QuerySHA256 {
		t.Fatalf("same plan query got different query digests: %s vs %s", first.Receipt.QuerySHA256, second.Receipt.QuerySHA256)
	}
	if first.Receipt.ResultSHA256 == second.Receipt.ResultSHA256 || first.Receipt.ReceiptSHA256 == second.Receipt.ReceiptSHA256 {
		t.Fatalf("changed redacted result was not bound by receipt: first %+v, second %+v", first.Receipt, second.Receipt)
	}
}

type fakePayPalBillingPlanReadProvider struct {
	listPage        PayPalBillingPlanProviderPage
	showPlan        PayPalBillingPlanRaw
	listErrors      []error
	showErrors      []error
	listCalls       int
	showCalls       int
	ignoreShowQuery bool
}

func (provider *fakePayPalBillingPlanReadProvider) ListBillingPlans(_ context.Context, query PayPalBillingPlanListProviderQuery) (PayPalBillingPlanProviderPage, error) {
	provider.listCalls++
	if query.Page < 1 || query.Page > PayPalBillingPlanMaxPage || query.PageSize != PayPalBillingPlanPageSize {
		return PayPalBillingPlanProviderPage{}, ErrPayPalBillingPlanQuery
	}
	if provider.listCalls <= len(provider.listErrors) && provider.listErrors[provider.listCalls-1] != nil {
		return PayPalBillingPlanProviderPage{}, provider.listErrors[provider.listCalls-1]
	}
	return provider.listPage, nil
}

func (provider *fakePayPalBillingPlanReadProvider) ShowBillingPlan(_ context.Context, query PayPalBillingPlanShowProviderQuery) (PayPalBillingPlanRaw, error) {
	provider.showCalls++
	if provider.showCalls <= len(provider.showErrors) && provider.showErrors[provider.showCalls-1] != nil {
		return PayPalBillingPlanRaw{}, provider.showErrors[provider.showCalls-1]
	}
	if !provider.ignoreShowQuery && provider.showPlan.PlanID != query.PlanID {
		return PayPalBillingPlanRaw{}, ErrPayPalBillingPlanNotFound
	}
	return provider.showPlan, nil
}

type payPalBillingPlanReadError struct{ retryable bool }

func (err payPalBillingPlanReadError) Error() string       { return "synthetic billing plan provider error" }
func (err payPalBillingPlanReadError) ReadRetryable() bool { return err.retryable }

func syntheticPayPalBillingPlanTestService(provider paypalBillingPlanReadProvider, now time.Time) *PayPalBillingPlanReadService {
	return &PayPalBillingPlanReadService{provider: provider, now: func() time.Time { return now }}
}

func syntheticPayPalBillingPlanPage(page int) PayPalBillingPlanProviderPage {
	items := syntheticPayPalBillingPlans()
	start := (page - 1) * PayPalBillingPlanPageSize
	end := min(start+PayPalBillingPlanPageSize, len(items))
	if start >= len(items) {
		start, end = len(items), len(items)
	}
	return PayPalBillingPlanProviderPage{Items: items[start:end], TotalItems: len(items), TotalPages: (len(items) + PayPalBillingPlanPageSize - 1) / PayPalBillingPlanPageSize}
}

func permittedPayPalBillingPlanList() PayPalBillingPlanReadPermission {
	return PayPalBillingPlanReadPermission{Operation: PayPalBillingPlanListOperation, ExactOAuthScope: PayPalBillingPlanReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func permittedPayPalBillingPlanShow() PayPalBillingPlanReadPermission {
	return PayPalBillingPlanReadPermission{Operation: PayPalBillingPlanShowOperation, ExactOAuthScope: PayPalBillingPlanReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func mutatePayPalBillingPlan(plan PayPalBillingPlanRaw, mutate func(*PayPalBillingPlanRaw)) PayPalBillingPlanRaw {
	plan.Cycles = append([]PayPalBillingPlanCycleRaw(nil), plan.Cycles...)
	mutate(&plan)
	return plan
}
