package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

const (
	PayPalCatalogProductsListOperation    = "paypal.catalog.products.list.read"
	PayPalCatalogProductsShowOperation    = "paypal.catalog.products.show.read"
	PayPalCatalogProductsListEndpoint     = "GET /v1/catalogs/products"
	PayPalCatalogProductsShowEndpoint     = "GET /v1/catalogs/products/{product_id}"
	PayPalCatalogProductsReadScope        = "https://uri.paypal.com/services/subscriptions"
	PayPalCatalogProductsScopeDescription = "Create and manage products; broader than these fixed read operations"
	PayPalCatalogProductsPageSize         = 10
	PayPalCatalogProductsMaxPage          = 5
	PayPalCatalogProductsMaxTries         = 2
	PayPalCatalogProductsTimeout          = 10 * time.Second
	PayPalCatalogProductsMaxTotalItems    = 2_000_000
	PayPalCatalogProductsMaxTotalPages    = 100_000
)

const PayPalCatalogProductsSyntheticFirstID = "SYNTHETIC-PRODUCT-001"

var (
	ErrPayPalCatalogProductsPermission = errors.New("PayPal catalog-products permission is invalid")
	ErrPayPalCatalogProductsQuery      = errors.New("PayPal catalog-products query is invalid")
	ErrPayPalCatalogProductsNotFound   = errors.New("synthetic PayPal catalog product was not found")
	ErrPayPalCatalogProductsProvider   = errors.New("PayPal catalog-products provider is unavailable")
	ErrPayPalCatalogProductsResult     = errors.New("PayPal catalog-products result is invalid")
)

var (
	payPalCatalogProductIDPattern = regexp.MustCompile(`^SYNTHETIC-PRODUCT-(00[1-9]|01[0-2])$`)
	payPalCatalogProductTypes     = map[string]struct{}{"PHYSICAL": {}, "DIGITAL": {}, "SERVICE": {}}
)

type PayPalCatalogProductsReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalCatalogProductsListQuery struct {
	Page int
}

type PayPalCatalogProductsListProviderQuery struct {
	Page     int
	PageSize int
}

type PayPalCatalogProductShowQuery struct {
	ProductID string
}

type PayPalCatalogProductsShowProviderQuery struct {
	ProductID string
}

// PayPalCatalogProductRaw is the provider-shaped record. Free text, URLs,
// categories, and action links are deliberately omitted from public results.
type PayPalCatalogProductRaw struct {
	ProductID   string
	Name        string
	Description string
	Type        string
	Category    string
	ImageURL    string
	HomeURL     string
	CreateTime  time.Time
	UpdateTime  *time.Time
	Links       []string
}

type PayPalCatalogProductsProviderPage struct {
	Products   []PayPalCatalogProductRaw
	TotalItems int
	TotalPages int
}

// paypalCatalogProductsReadProvider is an internal fixture seam. Production
// code cannot inject a credentialed or network-backed PayPal client here.
type paypalCatalogProductsReadProvider interface {
	ListProducts(context.Context, PayPalCatalogProductsListProviderQuery) (PayPalCatalogProductsProviderPage, error)
	ShowProduct(context.Context, PayPalCatalogProductsShowProviderQuery) (PayPalCatalogProductRaw, error)
}

type retryablePayPalCatalogProductsRead interface {
	ReadRetryable() bool
}

type PayPalCatalogProductsPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalCatalogProductListRow struct {
	ProductID  string    `json:"product_id"`
	Label      string    `json:"label"`
	Type       string    `json:"type"`
	CreateTime time.Time `json:"create_time"`
}

type PayPalCatalogProductSummary struct {
	ProductID  string     `json:"product_id"`
	Type       string     `json:"type"`
	CreateTime time.Time  `json:"create_time"`
	UpdateTime *time.Time `json:"update_time,omitempty"`
}

// PayPalCatalogProductsReadReceipt contains only bounded, response-only
// metadata. It is not a durable product or provider receipt.
type PayPalCatalogProductsReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	MaximumResults            int       `json:"maximum_results"`
	Page                      int       `json:"page,omitempty"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
	HasMore                   bool      `json:"has_more"`
}

type PayPalCatalogProductsListResponse struct {
	SyntheticOnly bool                                   `json:"synthetic_only"`
	Page          int                                    `json:"page"`
	PageSize      int                                    `json:"page_size"`
	HasMore       bool                                   `json:"has_more"`
	Permission    PayPalCatalogProductsPermissionReceipt `json:"permission"`
	Products      []PayPalCatalogProductListRow          `json:"products"`
	Receipt       PayPalCatalogProductsReadReceipt       `json:"receipt"`
}

type PayPalCatalogProductsShowResponse struct {
	SyntheticOnly bool                                   `json:"synthetic_only"`
	Permission    PayPalCatalogProductsPermissionReceipt `json:"permission"`
	Product       PayPalCatalogProductSummary            `json:"product"`
	Receipt       PayPalCatalogProductsReadReceipt       `json:"receipt"`
}

type PayPalCatalogProductsReadService struct {
	provider paypalCatalogProductsReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalCatalogProductsReadService returns a deterministic local
// fixture provider. It does not read credentials or contact PayPal.
func NewSyntheticPayPalCatalogProductsReadService() *PayPalCatalogProductsReadService {
	return &PayPalCatalogProductsReadService{
		provider: syntheticPayPalCatalogProductsReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalCatalogProductsReadService) List(
	ctx context.Context,
	query PayPalCatalogProductsListQuery,
	permission PayPalCatalogProductsReadPermission,
) (PayPalCatalogProductsListResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsProvider
	}
	if permission.Operation != PayPalCatalogProductsListOperation || permission.ExactOAuthScope != PayPalCatalogProductsReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsPermission
	}
	normalized, err := normalizePayPalCatalogProductsListQuery(query)
	if err != nil {
		return PayPalCatalogProductsListResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalCatalogProductsTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsProvider
	}
	providerQuery := PayPalCatalogProductsListProviderQuery{Page: normalized.Page, PageSize: PayPalCatalogProductsPageSize}
	var page PayPalCatalogProductsProviderPage
	attempts := 0
	for attempts < PayPalCatalogProductsMaxTries {
		attempts++
		page, err = service.provider.ListProducts(readContext, providerQuery)
		if err == nil {
			break
		}
		var retryable retryablePayPalCatalogProductsRead
		if attempts >= PayPalCatalogProductsMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsProvider
		}
	}
	if page.TotalItems < 0 || page.TotalItems > PayPalCatalogProductsMaxTotalItems ||
		page.TotalPages < 0 || page.TotalPages > PayPalCatalogProductsMaxTotalPages || len(page.Products) > PayPalCatalogProductsPageSize {
		return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsResult
	}
	expectedPages := 0
	if page.TotalItems > 0 {
		expectedPages = (page.TotalItems + PayPalCatalogProductsPageSize - 1) / PayPalCatalogProductsPageSize
	}
	if page.TotalPages != expectedPages {
		return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsResult
	}
	rows := make([]PayPalCatalogProductListRow, 0, min(len(page.Products), PayPalCatalogProductsPageSize))
	seen := make(map[string]struct{}, len(page.Products))
	for index, raw := range page.Products {
		if index == PayPalCatalogProductsPageSize {
			break
		}
		row, ok := redactPayPalCatalogProductListRow(raw, index+1, now)
		if !ok {
			return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsResult
		}
		if _, duplicate := seen[row.ProductID]; duplicate {
			return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsResult
		}
		seen[row.ProductID] = struct{}{}
		rows = append(rows, row)
	}
	hasMore := len(page.Products) > len(rows) || page.TotalPages > normalized.Page || page.TotalItems > (normalized.Page-1)*PayPalCatalogProductsPageSize+len(rows)
	resultBytes, err := json.Marshal(struct {
		Page     int                           `json:"page"`
		Products []PayPalCatalogProductListRow `json:"products"`
		HasMore  bool                          `json:"has_more"`
	}{Page: normalized.Page, Products: rows, HasMore: hasMore})
	if err != nil {
		return PayPalCatalogProductsListResponse{}, ErrPayPalCatalogProductsResult
	}
	querySHA256 := payPalCatalogProductsListQueryDigest(normalized)
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	receipt := newPayPalCatalogProductsReadReceipt(
		PayPalCatalogProductsListOperation, PayPalCatalogProductsListEndpoint, querySHA256,
		resultSHA256, len(rows), PayPalCatalogProductsPageSize, normalized.Page, attempts, hasMore, now,
	)
	return PayPalCatalogProductsListResponse{
		SyntheticOnly: true,
		Page:          normalized.Page,
		PageSize:      PayPalCatalogProductsPageSize,
		HasMore:       hasMore,
		Permission:    payPalCatalogProductsPermission(PayPalCatalogProductsListOperation, PayPalCatalogProductsListEndpoint),
		Products:      rows,
		Receipt:       receipt,
	}, nil
}

func (service *PayPalCatalogProductsReadService) Show(
	ctx context.Context,
	query PayPalCatalogProductShowQuery,
	permission PayPalCatalogProductsReadPermission,
) (PayPalCatalogProductsShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalCatalogProductsShowResponse{}, ErrPayPalCatalogProductsProvider
	}
	if permission.Operation != PayPalCatalogProductsShowOperation || permission.ExactOAuthScope != PayPalCatalogProductsReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalCatalogProductsShowResponse{}, ErrPayPalCatalogProductsPermission
	}
	normalized, err := normalizePayPalCatalogProductShowQuery(query)
	if err != nil {
		return PayPalCatalogProductsShowResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalCatalogProductsTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalCatalogProductsShowResponse{}, ErrPayPalCatalogProductsProvider
	}
	var raw PayPalCatalogProductRaw
	attempts := 0
	for attempts < PayPalCatalogProductsMaxTries {
		attempts++
		raw, err = service.provider.ShowProduct(readContext, PayPalCatalogProductsShowProviderQuery{ProductID: normalized.ProductID})
		if err == nil {
			break
		}
		if errors.Is(err, ErrPayPalCatalogProductsNotFound) {
			return PayPalCatalogProductsShowResponse{}, ErrPayPalCatalogProductsNotFound
		}
		var retryable retryablePayPalCatalogProductsRead
		if attempts >= PayPalCatalogProductsMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalCatalogProductsShowResponse{}, ErrPayPalCatalogProductsProvider
		}
	}
	product, ok := redactPayPalCatalogProductSummary(raw, normalized.ProductID, now)
	if !ok {
		return PayPalCatalogProductsShowResponse{}, ErrPayPalCatalogProductsResult
	}
	resultBytes, err := json.Marshal(product)
	if err != nil {
		return PayPalCatalogProductsShowResponse{}, ErrPayPalCatalogProductsResult
	}
	querySHA256 := payPalCatalogProductShowQueryDigest(normalized)
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	receipt := newPayPalCatalogProductsReadReceipt(
		PayPalCatalogProductsShowOperation, PayPalCatalogProductsShowEndpoint, querySHA256,
		resultSHA256, 1, 1, 0, attempts, false, now,
	)
	return PayPalCatalogProductsShowResponse{
		SyntheticOnly: true,
		Permission:    payPalCatalogProductsPermission(PayPalCatalogProductsShowOperation, PayPalCatalogProductsShowEndpoint),
		Product:       product,
		Receipt:       receipt,
	}, nil
}

func normalizePayPalCatalogProductsListQuery(query PayPalCatalogProductsListQuery) (PayPalCatalogProductsListQuery, error) {
	if query.Page == 0 {
		query.Page = 1
	}
	if query.Page < 1 || query.Page > PayPalCatalogProductsMaxPage {
		return PayPalCatalogProductsListQuery{}, ErrPayPalCatalogProductsQuery
	}
	return query, nil
}

func normalizePayPalCatalogProductShowQuery(query PayPalCatalogProductShowQuery) (PayPalCatalogProductShowQuery, error) {
	if !payPalCatalogProductIDPattern.MatchString(query.ProductID) {
		return PayPalCatalogProductShowQuery{}, ErrPayPalCatalogProductsQuery
	}
	return query, nil
}

func redactPayPalCatalogProductListRow(raw PayPalCatalogProductRaw, ordinal int, now time.Time) (PayPalCatalogProductListRow, bool) {
	if !validPayPalCatalogProduct(raw) || raw.CreateTime.After(now.Add(5*time.Minute)) {
		return PayPalCatalogProductListRow{}, false
	}
	return PayPalCatalogProductListRow{
		ProductID:  raw.ProductID,
		Label:      fmt.Sprintf("Product %02d", ordinal),
		Type:       raw.Type,
		CreateTime: raw.CreateTime.UTC(),
	}, true
}

func redactPayPalCatalogProductSummary(raw PayPalCatalogProductRaw, requestedID string, now time.Time) (PayPalCatalogProductSummary, bool) {
	if !validPayPalCatalogProduct(raw) || raw.ProductID != requestedID || raw.CreateTime.After(now.Add(5*time.Minute)) ||
		(raw.UpdateTime != nil && (raw.UpdateTime.IsZero() || raw.UpdateTime.After(now.Add(5*time.Minute)) || raw.UpdateTime.Before(raw.CreateTime))) {
		return PayPalCatalogProductSummary{}, false
	}
	created := raw.CreateTime.UTC()
	var updated *time.Time
	if raw.UpdateTime != nil {
		stamp := raw.UpdateTime.UTC()
		updated = &stamp
	}
	return PayPalCatalogProductSummary{ProductID: raw.ProductID, Type: raw.Type, CreateTime: created, UpdateTime: updated}, true
}

func validPayPalCatalogProduct(raw PayPalCatalogProductRaw) bool {
	_, validType := payPalCatalogProductTypes[raw.Type]
	return payPalCatalogProductIDPattern.MatchString(raw.ProductID) && !raw.CreateTime.IsZero() && validType
}

func payPalCatalogProductsPermission(operation, endpoint string) PayPalCatalogProductsPermissionReceipt {
	return PayPalCatalogProductsPermissionReceipt{
		Operation:               operation,
		ProviderOperation:       endpoint,
		ExactOAuthScope:         PayPalCatalogProductsReadScope,
		ScopeDescription:        PayPalCatalogProductsScopeDescription,
		Access:                  "read_only",
		OwnerConfirmed:          true,
		LocalExecution:          "deterministic_synthetic_fake",
		ProviderPermissionState: "not_qualified",
	}
}

func payPalCatalogProductsListQueryDigest(query PayPalCatalogProductsListQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-catalog-products-list-query/v1\n%s\n%d\n%d", PayPalCatalogProductsListEndpoint, query.Page, PayPalCatalogProductsPageSize)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func payPalCatalogProductShowQueryDigest(query PayPalCatalogProductShowQuery) string {
	productDigest := sha256.Sum256([]byte("bhg/paypal-catalog-product-query-id/v1\n" + query.ProductID))
	canonical := fmt.Sprintf("bhg/paypal-catalog-product-show-query/v1\n%s\n%s", PayPalCatalogProductsShowEndpoint, hex.EncodeToString(productDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalCatalogProductsReadReceipt(operation, endpoint, querySHA256, resultSHA256 string, count, maximum, page, attempts int, hasMore bool, createdAt time.Time) PayPalCatalogProductsReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-catalog-products-read-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%d\n%t\n%s",
		operation, endpoint, PayPalCatalogProductsReadScope, querySHA256, count, maximum, page, attempts, hasMore, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalCatalogProductsReadReceipt{
		ReceiptID:                 "pcpr_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 operation,
		ProviderOperation:         endpoint,
		ExactOAuthScope:           PayPalCatalogProductsReadScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		ResultCount:               count,
		MaximumResults:            maximum,
		Page:                      page,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
		HasMore:                   hasMore,
	}
}

type syntheticPayPalCatalogProductsReadProvider struct{}

func (syntheticPayPalCatalogProductsReadProvider) ListProducts(_ context.Context, query PayPalCatalogProductsListProviderQuery) (PayPalCatalogProductsProviderPage, error) {
	if query.Page < 1 || query.Page > PayPalCatalogProductsMaxPage || query.PageSize != PayPalCatalogProductsPageSize {
		return PayPalCatalogProductsProviderPage{}, ErrPayPalCatalogProductsQuery
	}
	products := syntheticPayPalCatalogProducts()
	start := (query.Page - 1) * query.PageSize
	if start >= len(products) {
		return PayPalCatalogProductsProviderPage{Products: []PayPalCatalogProductRaw{}, TotalItems: len(products), TotalPages: (len(products) + query.PageSize - 1) / query.PageSize}, nil
	}
	end := min(start+query.PageSize, len(products))
	return PayPalCatalogProductsProviderPage{
		Products:   products[start:end],
		TotalItems: len(products),
		TotalPages: (len(products) + query.PageSize - 1) / query.PageSize,
	}, nil
}

func (syntheticPayPalCatalogProductsReadProvider) ShowProduct(_ context.Context, query PayPalCatalogProductsShowProviderQuery) (PayPalCatalogProductRaw, error) {
	for _, product := range syntheticPayPalCatalogProducts() {
		if product.ProductID == query.ProductID {
			return product, nil
		}
	}
	return PayPalCatalogProductRaw{}, ErrPayPalCatalogProductsNotFound
}

func syntheticPayPalCatalogProducts() []PayPalCatalogProductRaw {
	created := time.Date(2026, time.October, 30, 12, 0, 0, 0, time.UTC)
	products := make([]PayPalCatalogProductRaw, 12)
	for index := range products {
		sequence := index + 1
		productType := []string{"PHYSICAL", "DIGITAL", "SERVICE"}[index%3]
		updated := created.Add(time.Duration(sequence) * time.Hour)
		products[index] = PayPalCatalogProductRaw{
			ProductID:   fmt.Sprintf("SYNTHETIC-PRODUCT-%03d", sequence),
			Name:        fmt.Sprintf("Synthetic catalog product %02d private label", sequence),
			Description: fmt.Sprintf("Synthetic free-text description %02d containing private fixture words", sequence),
			Type:        productType,
			Category:    "SYNTHETIC_TEST_CATEGORY",
			ImageURL:    fmt.Sprintf("https://example.test/private-product-%02d.png", sequence),
			HomeURL:     fmt.Sprintf("https://example.test/private-product-%02d", sequence),
			CreateTime:  created.Add(time.Duration(index) * time.Hour),
			UpdateTime:  &updated,
			Links:       []string{"https://example.test/paypal/v1/catalogs/products/SYNTHETIC-PRODUCT-001"},
		}
	}
	return products
}
