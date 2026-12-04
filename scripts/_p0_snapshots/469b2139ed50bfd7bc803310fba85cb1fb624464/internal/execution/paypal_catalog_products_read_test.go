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

func TestPayPalCatalogProductsListUsesFixedReadAndRedactsFreeText(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	provider := &fakePayPalCatalogProductsReadProvider{products: syntheticPayPalCatalogProducts()}
	service := syntheticCatalogProductsTestService(provider, now)

	first, err := service.List(context.Background(), PayPalCatalogProductsListQuery{}, permittedCatalogProductsList())
	if err != nil {
		t.Fatalf("PayPalCatalogProductsReadService.List(default page) error = %v, want nil", err)
	}
	if len(provider.listQueries) != 1 || provider.listQueries[0] != (PayPalCatalogProductsListProviderQuery{Page: 1, PageSize: PayPalCatalogProductsPageSize}) {
		t.Fatalf("ListProducts queries = %+v, want page 1 with fixed page size %d", provider.listQueries, PayPalCatalogProductsPageSize)
	}
	if !first.SyntheticOnly || first.Page != 1 || first.PageSize != PayPalCatalogProductsPageSize || !first.HasMore || len(first.Products) != PayPalCatalogProductsPageSize {
		t.Fatalf("PayPalCatalogProductsReadService.List(page 1) = %+v, want bounded first page with more available", first)
	}
	if first.Permission.Operation != PayPalCatalogProductsListOperation || first.Permission.ProviderOperation != PayPalCatalogProductsListEndpoint ||
		first.Permission.ExactOAuthScope != PayPalCatalogProductsReadScope || !strings.Contains(first.Permission.ScopeDescription, "broader") ||
		first.Permission.Access != "read_only" || !first.Permission.OwnerConfirmed || first.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("list permission receipt = %+v, want exact read operation and unqualified broad scope", first.Permission)
	}
	if first.Receipt.Operation != PayPalCatalogProductsListOperation || first.Receipt.ProviderOperation != PayPalCatalogProductsListEndpoint ||
		first.Receipt.ExactOAuthScope != PayPalCatalogProductsReadScope || first.Receipt.ResultCount != 10 ||
		first.Receipt.MaximumResults != PayPalCatalogProductsPageSize || first.Receipt.ProviderAttempts != 1 ||
		first.Receipt.Provider != "deterministic_synthetic_fake" || !first.Receipt.SyntheticOnly || !first.Receipt.ReadOnly ||
		first.Receipt.ExternalProviderContacted || first.Receipt.ProviderWritesAttempted {
		t.Fatalf("list receipt = %+v, want bounded fake-only no-contact/no-write metadata", first.Receipt)
	}
	for index, row := range first.Products {
		wantID := syntheticPayPalCatalogProducts()[index].ProductID
		if row.ProductID != wantID || row.Label != fmt.Sprintf("Product %02d", index+1) || row.Type == "" {
			t.Errorf("list row %d = %+v, want synthetic fixture %q with generic label and type", index, row, wantID)
		}
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("json.Marshal(list response) error = %v, want nil", err)
	}
	for _, private := range []string{
		"private label", "free-text description", "SYNTHETIC_TEST_CATEGORY", "example.test/private-product",
		"example.test/paypal", "\"name\"", "\"description\"", "\"category\"", "\"image_url\"", "\"home_url\"", "\"links\"",
	} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized list response exposed %q, want names, free text, URLs, categories, and action links redacted", private)
		}
	}

	second, err := service.List(context.Background(), PayPalCatalogProductsListQuery{Page: 2}, permittedCatalogProductsList())
	if err != nil {
		t.Fatalf("PayPalCatalogProductsReadService.List(page 2) error = %v, want nil", err)
	}
	if len(provider.listQueries) != 2 || provider.listQueries[1] != (PayPalCatalogProductsListProviderQuery{Page: 2, PageSize: PayPalCatalogProductsPageSize}) ||
		len(second.Products) != 2 || second.HasMore || second.Receipt.Page != 2 {
		t.Fatalf("page 2 result = %+v and queries %+v, want only two remaining fixture rows and no further page", second, provider.listQueries)
	}
}

func TestPayPalCatalogProductsShowUsesFixtureIDAndRedactsDetail(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	products := syntheticPayPalCatalogProducts()
	provider := &fakePayPalCatalogProductsReadProvider{products: products}
	service := syntheticCatalogProductsTestService(provider, now)

	got, err := service.Show(context.Background(), PayPalCatalogProductShowQuery{ProductID: PayPalCatalogProductsSyntheticFirstID}, permittedCatalogProductsShow())
	if err != nil {
		t.Fatalf("PayPalCatalogProductsReadService.Show(%q) error = %v, want nil", PayPalCatalogProductsSyntheticFirstID, err)
	}
	if len(provider.showQueries) != 1 || provider.showQueries[0].ProductID != PayPalCatalogProductsSyntheticFirstID {
		t.Fatalf("ShowProduct queries = %+v, want one exact listed synthetic fixture ID", provider.showQueries)
	}
	if !got.SyntheticOnly || got.Product.ProductID != PayPalCatalogProductsSyntheticFirstID || got.Product.Type != "PHYSICAL" ||
		!got.Product.CreateTime.Equal(products[0].CreateTime) || got.Product.UpdateTime == nil || !got.Product.UpdateTime.Equal(*products[0].UpdateTime) {
		t.Fatalf("PayPalCatalogProductsReadService.Show(fixture) = %+v, want fixed allowlisted type and timestamps", got)
	}
	if got.Permission.Operation != PayPalCatalogProductsShowOperation || got.Permission.ProviderOperation != PayPalCatalogProductsShowEndpoint ||
		got.Permission.ExactOAuthScope != PayPalCatalogProductsReadScope || got.Permission.ProviderPermissionState != "not_qualified" ||
		got.Receipt.Operation != PayPalCatalogProductsShowOperation || got.Receipt.ProviderAttempts != 1 ||
		got.Receipt.MaximumResults != 1 || !got.Receipt.ReadOnly || got.Receipt.ExternalProviderContacted || got.Receipt.ProviderWritesAttempted {
		t.Fatalf("show permission/receipt = %+v / %+v, want exact synthetic read with permission unqualified", got.Permission, got.Receipt)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal(show response) error = %v, want nil", err)
	}
	for _, private := range []string{"private label", "free-text description", "SYNTHETIC_TEST_CATEGORY", "example.test/private-product", "example.test/paypal", "\"name\"", "\"description\"", "\"links\""} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("serialized show response exposed %q, want free text, URLs, and links redacted", private)
		}
	}
}

func TestPayPalCatalogProductsRejectsInvalidPermissionAndQueryBeforeProviderCall(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalCatalogProductsReadPermission
	}{
		{name: "wrong operation", permission: PayPalCatalogProductsReadPermission{Operation: "paypal.catalog.products.create", ExactOAuthScope: PayPalCatalogProductsReadScope, ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong scope", permission: PayPalCatalogProductsReadPermission{Operation: PayPalCatalogProductsListOperation, ExactOAuthScope: "https://uri.paypal.com/services/subscriptions/write", ReadOnly: true, OwnerConfirmed: true}},
		{name: "not read-only", permission: PayPalCatalogProductsReadPermission{Operation: PayPalCatalogProductsListOperation, ExactOAuthScope: PayPalCatalogProductsReadScope, OwnerConfirmed: true}},
		{name: "not owner-confirmed", permission: PayPalCatalogProductsReadPermission{Operation: PayPalCatalogProductsListOperation, ExactOAuthScope: PayPalCatalogProductsReadScope, ReadOnly: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalCatalogProductsReadProvider{products: syntheticPayPalCatalogProducts()}
			service := syntheticCatalogProductsTestService(provider, time.Now().UTC())
			_, err := service.List(context.Background(), PayPalCatalogProductsListQuery{Page: 1}, testCase.permission)
			if !errors.Is(err, ErrPayPalCatalogProductsPermission) {
				t.Fatalf("PayPalCatalogProductsReadService.List(permission=%+v) error = %v, want permission error", testCase.permission, err)
			}
			if len(provider.listQueries) != 0 {
				t.Errorf("ListProducts calls for invalid permission = %d, want zero", len(provider.listQueries))
			}
		})
	}

	for _, page := range []int{-1, PayPalCatalogProductsMaxPage + 1} {
		provider := &fakePayPalCatalogProductsReadProvider{products: syntheticPayPalCatalogProducts()}
		service := syntheticCatalogProductsTestService(provider, time.Now().UTC())
		_, err := service.List(context.Background(), PayPalCatalogProductsListQuery{Page: page}, permittedCatalogProductsList())
		if !errors.Is(err, ErrPayPalCatalogProductsQuery) {
			t.Errorf("PayPalCatalogProductsReadService.List(page=%d) error = %v, want query error", page, err)
		}
		if len(provider.listQueries) != 0 {
			t.Errorf("ListProducts calls for page %d = %d, want zero", page, len(provider.listQueries))
		}
	}
	for _, productID := range []string{"", "arbitrary-product-001", "SYNTHETIC-PRODUCT-013", "SYNTHETIC-PRODUCT-001/updates"} {
		provider := &fakePayPalCatalogProductsReadProvider{products: syntheticPayPalCatalogProducts()}
		service := syntheticCatalogProductsTestService(provider, time.Now().UTC())
		_, err := service.Show(context.Background(), PayPalCatalogProductShowQuery{ProductID: productID}, permittedCatalogProductsShow())
		if !errors.Is(err, ErrPayPalCatalogProductsQuery) {
			t.Errorf("PayPalCatalogProductsReadService.Show(productID=%q) error = %v, want synthetic fixture ID validation error", productID, err)
		}
		if len(provider.showQueries) != 0 {
			t.Errorf("ShowProduct calls for invalid product ID %q = %d, want zero", productID, len(provider.showQueries))
		}
	}

	showPermission := PayPalCatalogProductsReadPermission{
		Operation: PayPalCatalogProductsListOperation, ExactOAuthScope: PayPalCatalogProductsReadScope,
		ReadOnly: true, OwnerConfirmed: true,
	}
	provider := &fakePayPalCatalogProductsReadProvider{products: syntheticPayPalCatalogProducts()}
	service := syntheticCatalogProductsTestService(provider, time.Now().UTC())
	_, err := service.Show(context.Background(), PayPalCatalogProductShowQuery{ProductID: PayPalCatalogProductsSyntheticFirstID}, showPermission)
	if !errors.Is(err, ErrPayPalCatalogProductsPermission) {
		t.Errorf("PayPalCatalogProductsReadService.Show(permission for list operation) error = %v, want exact-operation permission error", err)
	}
	if len(provider.showQueries) != 0 {
		t.Errorf("ShowProduct calls with list-operation permission = %d, want zero", len(provider.showQueries))
	}
}

func TestPayPalCatalogProductsRejectsMalformedProviderPagesAndProducts(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	valid := syntheticPayPalCatalogProducts()
	tests := []struct {
		name string
		page PayPalCatalogProductsProviderPage
	}{
		{name: "too many rows", page: PayPalCatalogProductsProviderPage{Products: valid[:11], TotalItems: 12, TotalPages: 2}},
		{name: "inconsistent total pages", page: PayPalCatalogProductsProviderPage{Products: valid[:10], TotalItems: 12, TotalPages: 3}},
		{name: "negative total", page: PayPalCatalogProductsProviderPage{Products: valid[:10], TotalItems: -1, TotalPages: 2}},
		{name: "non-fixture product ID", page: PayPalCatalogProductsProviderPage{Products: []PayPalCatalogProductRaw{mutateCatalogProduct(valid[0], func(product *PayPalCatalogProductRaw) { product.ProductID = "UNLISTED-PRODUCT-001" })}, TotalItems: 1, TotalPages: 1}},
		{name: "unsupported type", page: PayPalCatalogProductsProviderPage{Products: []PayPalCatalogProductRaw{mutateCatalogProduct(valid[0], func(product *PayPalCatalogProductRaw) { product.Type = "UNSUPPORTED" })}, TotalItems: 1, TotalPages: 1}},
		{name: "future create time", page: PayPalCatalogProductsProviderPage{Products: []PayPalCatalogProductRaw{mutateCatalogProduct(valid[0], func(product *PayPalCatalogProductRaw) { product.CreateTime = now.Add(time.Hour) })}, TotalItems: 1, TotalPages: 1}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalCatalogProductsReadProvider{listPage: testCase.page}
			service := syntheticCatalogProductsTestService(provider, now)
			_, err := service.List(context.Background(), PayPalCatalogProductsListQuery{Page: 1}, permittedCatalogProductsList())
			if !errors.Is(err, ErrPayPalCatalogProductsResult) {
				t.Fatalf("PayPalCatalogProductsReadService.List(malformed provider page %q) error = %v, want result validation error", testCase.name, err)
			}
		})
	}

	provider := &fakePayPalCatalogProductsReadProvider{product: mutateCatalogProduct(valid[0], func(product *PayPalCatalogProductRaw) { product.ProductID = "SYNTHETIC-PRODUCT-002" })}
	service := syntheticCatalogProductsTestService(provider, now)
	_, err := service.Show(context.Background(), PayPalCatalogProductShowQuery{ProductID: PayPalCatalogProductsSyntheticFirstID}, permittedCatalogProductsShow())
	if !errors.Is(err, ErrPayPalCatalogProductsResult) {
		t.Errorf("PayPalCatalogProductsReadService.Show(provider ID mismatch) error = %v, want result validation error", err)
	}

	provider = &fakePayPalCatalogProductsReadProvider{}
	service = syntheticCatalogProductsTestService(provider, now)
	_, err = service.Show(context.Background(), PayPalCatalogProductShowQuery{ProductID: PayPalCatalogProductsSyntheticFirstID}, permittedCatalogProductsShow())
	if !errors.Is(err, ErrPayPalCatalogProductsNotFound) || len(provider.showQueries) != 1 {
		t.Errorf("PayPalCatalogProductsReadService.Show(missing listed fixture) error = %v, calls %d; want not-found after one fixed read", err, len(provider.showQueries))
	}
}

func TestPayPalCatalogProductsRetriesOnlyRetryableReads(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	t.Run("retryable list read retries once", func(t *testing.T) {
		provider := &fakePayPalCatalogProductsReadProvider{
			products:   syntheticPayPalCatalogProducts(),
			listErrors: []error{catalogProductsReadError{retryable: true}},
		}
		service := syntheticCatalogProductsTestService(provider, now)
		got, err := service.List(context.Background(), PayPalCatalogProductsListQuery{Page: 1}, permittedCatalogProductsList())
		if err != nil || len(provider.listQueries) != 2 || got.Receipt.ProviderAttempts != 2 {
			t.Fatalf("List(retryable read) = %+v, error %v, calls %d; want success after one safe retry", got, err, len(provider.listQueries))
		}
	})
	t.Run("non-retryable detail read is not retried", func(t *testing.T) {
		provider := &fakePayPalCatalogProductsReadProvider{showErrors: []error{catalogProductsReadError{retryable: false}}}
		service := syntheticCatalogProductsTestService(provider, now)
		_, err := service.Show(context.Background(), PayPalCatalogProductShowQuery{ProductID: PayPalCatalogProductsSyntheticFirstID}, permittedCatalogProductsShow())
		if !errors.Is(err, ErrPayPalCatalogProductsProvider) || len(provider.showQueries) != 1 {
			t.Errorf("Show(non-retryable read) error = %v, calls %d; want provider error after one attempt", err, len(provider.showQueries))
		}
	})
}

func TestPayPalCatalogProductsPreCanceledContextDoesNotCallProvider(t *testing.T) {
	provider := &fakePayPalCatalogProductsReadProvider{products: syntheticPayPalCatalogProducts()}
	service := syntheticCatalogProductsTestService(provider, time.Now().UTC())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.List(ctx, PayPalCatalogProductsListQuery{Page: 1}, permittedCatalogProductsList())
	if !errors.Is(err, ErrPayPalCatalogProductsProvider) {
		t.Errorf("PayPalCatalogProductsReadService.List(canceled context) error = %v, want provider unavailable", err)
	}
	if len(provider.listQueries) != 0 {
		t.Errorf("ListProducts calls with canceled context = %d, want zero", len(provider.listQueries))
	}
}

type fakePayPalCatalogProductsReadProvider struct {
	products    []PayPalCatalogProductRaw
	listPage    PayPalCatalogProductsProviderPage
	product     PayPalCatalogProductRaw
	listErrors  []error
	showErrors  []error
	listQueries []PayPalCatalogProductsListProviderQuery
	showQueries []PayPalCatalogProductsShowProviderQuery
}

func (provider *fakePayPalCatalogProductsReadProvider) ListProducts(_ context.Context, query PayPalCatalogProductsListProviderQuery) (PayPalCatalogProductsProviderPage, error) {
	provider.listQueries = append(provider.listQueries, query)
	if len(provider.listErrors) > 0 {
		err := provider.listErrors[0]
		provider.listErrors = provider.listErrors[1:]
		return PayPalCatalogProductsProviderPage{}, err
	}
	if provider.listPage.Products != nil {
		return provider.listPage, nil
	}
	start := (query.Page - 1) * query.PageSize
	if start >= len(provider.products) {
		return PayPalCatalogProductsProviderPage{Products: []PayPalCatalogProductRaw{}, TotalItems: len(provider.products), TotalPages: (len(provider.products) + query.PageSize - 1) / query.PageSize}, nil
	}
	end := min(start+query.PageSize, len(provider.products))
	return PayPalCatalogProductsProviderPage{Products: provider.products[start:end], TotalItems: len(provider.products), TotalPages: (len(provider.products) + query.PageSize - 1) / query.PageSize}, nil
}

func (provider *fakePayPalCatalogProductsReadProvider) ShowProduct(_ context.Context, query PayPalCatalogProductsShowProviderQuery) (PayPalCatalogProductRaw, error) {
	provider.showQueries = append(provider.showQueries, query)
	if len(provider.showErrors) > 0 {
		err := provider.showErrors[0]
		provider.showErrors = provider.showErrors[1:]
		return PayPalCatalogProductRaw{}, err
	}
	if provider.product.ProductID != "" {
		return provider.product, nil
	}
	for _, product := range provider.products {
		if product.ProductID == query.ProductID {
			return product, nil
		}
	}
	return PayPalCatalogProductRaw{}, ErrPayPalCatalogProductsNotFound
}

type catalogProductsReadError struct {
	retryable bool
}

func (err catalogProductsReadError) Error() string       { return "synthetic provider error" }
func (err catalogProductsReadError) ReadRetryable() bool { return err.retryable }

func syntheticCatalogProductsTestService(provider paypalCatalogProductsReadProvider, now time.Time) *PayPalCatalogProductsReadService {
	return &PayPalCatalogProductsReadService{provider: provider, now: func() time.Time { return now }}
}

func permittedCatalogProductsList() PayPalCatalogProductsReadPermission {
	return PayPalCatalogProductsReadPermission{Operation: PayPalCatalogProductsListOperation, ExactOAuthScope: PayPalCatalogProductsReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func permittedCatalogProductsShow() PayPalCatalogProductsReadPermission {
	return PayPalCatalogProductsReadPermission{Operation: PayPalCatalogProductsShowOperation, ExactOAuthScope: PayPalCatalogProductsReadScope, ReadOnly: true, OwnerConfirmed: true}
}

func mutateCatalogProduct(product PayPalCatalogProductRaw, mutate func(*PayPalCatalogProductRaw)) PayPalCatalogProductRaw {
	mutate(&product)
	return product
}
