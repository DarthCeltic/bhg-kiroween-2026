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
	PayPalSubscriptionListOperation    = "paypal.subscriptions.list.read"
	PayPalSubscriptionShowOperation    = "paypal.subscriptions.show.read"
	PayPalSubscriptionListEndpoint     = "GET /v1/billing/subscriptions"
	PayPalSubscriptionShowEndpoint     = "GET /v1/billing/subscriptions/{id}"
	PayPalSubscriptionReadScope        = "https://uri.paypal.com/services/subscriptions"
	PayPalSubscriptionScopeDescription = "Manage plan & subscription"
	PayPalSubscriptionPageSize         = 10
	PayPalSubscriptionMaxPage          = 5
	PayPalSubscriptionMaxTries         = 2
	PayPalSubscriptionTimeout          = 10 * time.Second
	PayPalSubscriptionMaxTotalItems    = 500
	PayPalSubscriptionMaxTotalPages    = 50
)

const PayPalSubscriptionSyntheticFirstID = "SYNTHETIC-SUBSCRIPTION-001"

var (
	ErrPayPalSubscriptionPermission = errors.New("PayPal subscription permission is invalid")
	ErrPayPalSubscriptionQuery      = errors.New("PayPal subscription query is invalid")
	ErrPayPalSubscriptionNotFound   = errors.New("synthetic PayPal subscription was not found")
	ErrPayPalSubscriptionProvider   = errors.New("PayPal subscription provider is unavailable")
	ErrPayPalSubscriptionResult     = errors.New("PayPal subscription result is invalid")
)

var (
	payPalSubscriptionIDPattern       = regexp.MustCompile(`^SYNTHETIC-SUBSCRIPTION-(00[1-9]|01[0-2])$`)
	payPalSubscriptionPlanPattern     = regexp.MustCompile(`^SYNTHETIC-PLAN-00[1-3]$`)
	payPalSubscriptionQuantityPattern = regexp.MustCompile(`^(?:[1-9][0-9]{0,3})(?:\.[0-9]{1,3})?$`)
	payPalSubscriptionStatuses        = map[string]struct{}{
		"APPROVAL_PENDING": {}, "APPROVED": {}, "ACTIVE": {}, "SUSPENDED": {}, "CANCELLED": {}, "EXPIRED": {},
	}
)

type PayPalSubscriptionReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalSubscriptionListQuery struct{ Page int }

type PayPalSubscriptionListProviderQuery struct {
	Page     int
	PageSize int
}

type PayPalSubscriptionShowQuery struct{ SubscriptionID string }

type PayPalSubscriptionShowProviderQuery struct{ SubscriptionID string }

// PayPalSubscriptionRaw models fields returned by the provider. Personal data,
// payment-source details, free text, and HATEOAS links stay internal.
type PayPalSubscriptionRaw struct {
	SubscriptionID      string
	Status              string
	PlanID              string
	Quantity            string
	StartTime           time.Time
	StatusUpdateTime    *time.Time
	CreateTime          time.Time
	UpdateTime          *time.Time
	NextBillingTime     *time.Time
	FailedPaymentsCount int
	SubscriberName      string
	SubscriberEmail     string
	SubscriberPhone     string
	ShippingAddress     string
	PaymentSource       string
	LastPaymentDetails  string
	OutstandingBalance  string
	PlanName            string
	PlanDescription     string
	CustomID            string
	ReturnURL           string
	Links               []string
}

type PayPalSubscriptionProviderPage struct {
	Items      []PayPalSubscriptionRaw
	TotalItems int
	TotalPages int
}

// paypalSubscriptionReadProvider is an internal seam. Runtime construction
// exposes only deterministic local fixtures, never credentialed provider I/O.
type paypalSubscriptionReadProvider interface {
	ListSubscriptions(context.Context, PayPalSubscriptionListProviderQuery) (PayPalSubscriptionProviderPage, error)
	ShowSubscription(context.Context, PayPalSubscriptionShowProviderQuery) (PayPalSubscriptionRaw, error)
}

type retryablePayPalSubscriptionRead interface{ ReadRetryable() bool }

type PayPalSubscriptionPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalSubscriptionListRow struct {
	SubscriptionID   string     `json:"subscription_id"`
	Label            string     `json:"label"`
	Status           string     `json:"status"`
	PlanID           string     `json:"plan_id"`
	CreateTime       time.Time  `json:"create_time"`
	StatusUpdateTime *time.Time `json:"status_update_time,omitempty"`
}

type PayPalSubscriptionSummary struct {
	SubscriptionID      string     `json:"subscription_id"`
	Status              string     `json:"status"`
	PlanID              string     `json:"plan_id"`
	Quantity            string     `json:"quantity"`
	StartTime           time.Time  `json:"start_time"`
	CreateTime          time.Time  `json:"create_time"`
	UpdateTime          *time.Time `json:"update_time,omitempty"`
	NextBillingTime     *time.Time `json:"next_billing_time,omitempty"`
	FailedPaymentsCount int        `json:"failed_payments_count"`
}

// PayPalSubscriptionReadReceipt contains response-only metadata, not a
// durable subscription record or provider-side operation receipt.
type PayPalSubscriptionReadReceipt struct {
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

type PayPalSubscriptionListResponse struct {
	SyntheticOnly bool                                `json:"synthetic_only"`
	Page          int                                 `json:"page"`
	PageSize      int                                 `json:"page_size"`
	HasMore       bool                                `json:"has_more"`
	Permission    PayPalSubscriptionPermissionReceipt `json:"permission"`
	Items         []PayPalSubscriptionListRow         `json:"items"`
	Receipt       PayPalSubscriptionReadReceipt       `json:"receipt"`
}

type PayPalSubscriptionShowResponse struct {
	SyntheticOnly bool                                `json:"synthetic_only"`
	Permission    PayPalSubscriptionPermissionReceipt `json:"permission"`
	Subscription  PayPalSubscriptionSummary           `json:"subscription"`
	Receipt       PayPalSubscriptionReadReceipt       `json:"receipt"`
}

type PayPalSubscriptionReadService struct {
	provider paypalSubscriptionReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalSubscriptionReadService returns deterministic local
// fixtures. It does not read credentials or contact PayPal.
func NewSyntheticPayPalSubscriptionReadService() *PayPalSubscriptionReadService {
	return &PayPalSubscriptionReadService{
		provider: syntheticPayPalSubscriptionReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalSubscriptionReadService) List(
	ctx context.Context,
	query PayPalSubscriptionListQuery,
	permission PayPalSubscriptionReadPermission,
) (PayPalSubscriptionListResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionProvider
	}
	if permission.Operation != PayPalSubscriptionListOperation || permission.ExactOAuthScope != PayPalSubscriptionReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionPermission
	}
	normalized, err := normalizePayPalSubscriptionListQuery(query)
	if err != nil {
		return PayPalSubscriptionListResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalSubscriptionTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionProvider
	}
	providerQuery := PayPalSubscriptionListProviderQuery{Page: normalized.Page, PageSize: PayPalSubscriptionPageSize}
	var page PayPalSubscriptionProviderPage
	attempts := 0
	for attempts < PayPalSubscriptionMaxTries {
		attempts++
		page, err = service.provider.ListSubscriptions(readContext, providerQuery)
		if err == nil {
			break
		}
		var retryable retryablePayPalSubscriptionRead
		if attempts >= PayPalSubscriptionMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionProvider
		}
	}
	if page.TotalItems < 0 || page.TotalItems > PayPalSubscriptionMaxTotalItems ||
		page.TotalPages < 0 || page.TotalPages > PayPalSubscriptionMaxTotalPages || len(page.Items) > PayPalSubscriptionPageSize {
		return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionResult
	}
	expectedPages := 0
	if page.TotalItems > 0 {
		expectedPages = (page.TotalItems + PayPalSubscriptionPageSize - 1) / PayPalSubscriptionPageSize
	}
	if page.TotalPages != expectedPages {
		return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionResult
	}
	items := make([]PayPalSubscriptionListRow, 0, len(page.Items))
	seen := make(map[string]struct{}, len(page.Items))
	for index, raw := range page.Items {
		row, ok := redactPayPalSubscriptionListRow(raw, index+1)
		if !ok {
			return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionResult
		}
		if _, duplicate := seen[row.SubscriptionID]; duplicate {
			return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionResult
		}
		seen[row.SubscriptionID] = struct{}{}
		items = append(items, row)
	}
	hasMore := page.TotalPages > normalized.Page || page.TotalItems > (normalized.Page-1)*PayPalSubscriptionPageSize+len(items)
	resultBytes, err := json.Marshal(struct {
		Page    int                         `json:"page"`
		Items   []PayPalSubscriptionListRow `json:"items"`
		HasMore bool                        `json:"has_more"`
	}{Page: normalized.Page, Items: items, HasMore: hasMore})
	if err != nil {
		return PayPalSubscriptionListResponse{}, ErrPayPalSubscriptionResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	querySHA256 := payPalSubscriptionListQueryDigest(normalized)
	receipt := newPayPalSubscriptionReadReceipt(
		PayPalSubscriptionListOperation, PayPalSubscriptionListEndpoint, querySHA256,
		hex.EncodeToString(resultDigest[:]), len(items), PayPalSubscriptionPageSize, normalized.Page, attempts, hasMore, now,
	)
	return PayPalSubscriptionListResponse{
		SyntheticOnly: true, Page: normalized.Page, PageSize: PayPalSubscriptionPageSize, HasMore: hasMore,
		Permission: payPalSubscriptionPermission(PayPalSubscriptionListOperation, PayPalSubscriptionListEndpoint),
		Items:      items, Receipt: receipt,
	}, nil
}

func (service *PayPalSubscriptionReadService) Show(
	ctx context.Context,
	query PayPalSubscriptionShowQuery,
	permission PayPalSubscriptionReadPermission,
) (PayPalSubscriptionShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalSubscriptionShowResponse{}, ErrPayPalSubscriptionProvider
	}
	if permission.Operation != PayPalSubscriptionShowOperation || permission.ExactOAuthScope != PayPalSubscriptionReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalSubscriptionShowResponse{}, ErrPayPalSubscriptionPermission
	}
	normalized, err := normalizePayPalSubscriptionShowQuery(query)
	if err != nil {
		return PayPalSubscriptionShowResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalSubscriptionTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalSubscriptionShowResponse{}, ErrPayPalSubscriptionProvider
	}
	var raw PayPalSubscriptionRaw
	attempts := 0
	for attempts < PayPalSubscriptionMaxTries {
		attempts++
		raw, err = service.provider.ShowSubscription(readContext, PayPalSubscriptionShowProviderQuery{SubscriptionID: normalized.SubscriptionID})
		if err == nil {
			break
		}
		if errors.Is(err, ErrPayPalSubscriptionNotFound) {
			return PayPalSubscriptionShowResponse{}, ErrPayPalSubscriptionNotFound
		}
		var retryable retryablePayPalSubscriptionRead
		if attempts >= PayPalSubscriptionMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalSubscriptionShowResponse{}, ErrPayPalSubscriptionProvider
		}
	}
	subscription, ok := redactPayPalSubscriptionSummary(raw, normalized.SubscriptionID)
	if !ok {
		return PayPalSubscriptionShowResponse{}, ErrPayPalSubscriptionResult
	}
	resultBytes, err := json.Marshal(subscription)
	if err != nil {
		return PayPalSubscriptionShowResponse{}, ErrPayPalSubscriptionResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	querySHA256 := payPalSubscriptionShowQueryDigest(normalized)
	receipt := newPayPalSubscriptionReadReceipt(
		PayPalSubscriptionShowOperation, PayPalSubscriptionShowEndpoint, querySHA256,
		hex.EncodeToString(resultDigest[:]), 1, 1, 0, attempts, false, now,
	)
	return PayPalSubscriptionShowResponse{
		SyntheticOnly: true, Permission: payPalSubscriptionPermission(PayPalSubscriptionShowOperation, PayPalSubscriptionShowEndpoint),
		Subscription: subscription, Receipt: receipt,
	}, nil
}

func normalizePayPalSubscriptionListQuery(query PayPalSubscriptionListQuery) (PayPalSubscriptionListQuery, error) {
	if query.Page == 0 {
		query.Page = 1
	}
	if query.Page < 1 || query.Page > PayPalSubscriptionMaxPage {
		return PayPalSubscriptionListQuery{}, ErrPayPalSubscriptionQuery
	}
	return query, nil
}

func normalizePayPalSubscriptionShowQuery(query PayPalSubscriptionShowQuery) (PayPalSubscriptionShowQuery, error) {
	if !payPalSubscriptionIDPattern.MatchString(query.SubscriptionID) {
		return PayPalSubscriptionShowQuery{}, ErrPayPalSubscriptionQuery
	}
	return query, nil
}

func redactPayPalSubscriptionListRow(raw PayPalSubscriptionRaw, ordinal int) (PayPalSubscriptionListRow, bool) {
	if !validPayPalSubscription(raw) {
		return PayPalSubscriptionListRow{}, false
	}
	return PayPalSubscriptionListRow{
		SubscriptionID: raw.SubscriptionID, Label: fmt.Sprintf("Subscription %02d", ordinal),
		Status: raw.Status, PlanID: raw.PlanID, CreateTime: raw.CreateTime.UTC(),
		StatusUpdateTime: utcPayPalSubscriptionTime(raw.StatusUpdateTime),
	}, true
}

func redactPayPalSubscriptionSummary(raw PayPalSubscriptionRaw, requestedID string) (PayPalSubscriptionSummary, bool) {
	if !validPayPalSubscription(raw) || raw.SubscriptionID != requestedID {
		return PayPalSubscriptionSummary{}, false
	}
	return PayPalSubscriptionSummary{
		SubscriptionID: raw.SubscriptionID, Status: raw.Status, PlanID: raw.PlanID, Quantity: raw.Quantity,
		StartTime: raw.StartTime.UTC(), CreateTime: raw.CreateTime.UTC(), UpdateTime: utcPayPalSubscriptionTime(raw.UpdateTime),
		NextBillingTime: utcPayPalSubscriptionTime(raw.NextBillingTime), FailedPaymentsCount: raw.FailedPaymentsCount,
	}, true
}

func validPayPalSubscription(raw PayPalSubscriptionRaw) bool {
	_, statusValid := payPalSubscriptionStatuses[raw.Status]
	return payPalSubscriptionIDPattern.MatchString(raw.SubscriptionID) && statusValid &&
		payPalSubscriptionPlanPattern.MatchString(raw.PlanID) && payPalSubscriptionQuantityPattern.MatchString(raw.Quantity) &&
		!raw.CreateTime.IsZero() && !raw.StartTime.IsZero() && !raw.StartTime.After(raw.CreateTime.Add(24*time.Hour)) &&
		validPayPalSubscriptionTimestamp(raw.StatusUpdateTime, raw.CreateTime) &&
		validPayPalSubscriptionTimestamp(raw.UpdateTime, raw.CreateTime) &&
		validPayPalSubscriptionTimestamp(raw.NextBillingTime, raw.CreateTime) &&
		raw.FailedPaymentsCount >= 0 && raw.FailedPaymentsCount <= 999
}

func validPayPalSubscriptionTimestamp(value *time.Time, created time.Time) bool {
	return value == nil || (!value.IsZero() && !value.Before(created))
}

func utcPayPalSubscriptionTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	stamp := value.UTC()
	return &stamp
}

func payPalSubscriptionPermission(operation, endpoint string) PayPalSubscriptionPermissionReceipt {
	return PayPalSubscriptionPermissionReceipt{
		Operation: operation, ProviderOperation: endpoint, ExactOAuthScope: PayPalSubscriptionReadScope,
		ScopeDescription: PayPalSubscriptionScopeDescription, Access: "read_only", OwnerConfirmed: true,
		LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
	}
}

func payPalSubscriptionListQueryDigest(query PayPalSubscriptionListQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-subscription-list-query/v1\n%s\n%d\n%d", PayPalSubscriptionListEndpoint, query.Page, PayPalSubscriptionPageSize)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func payPalSubscriptionShowQueryDigest(query PayPalSubscriptionShowQuery) string {
	identifierDigest := sha256.Sum256([]byte("bhg/paypal-subscription-query-id/v1\n" + query.SubscriptionID))
	canonical := fmt.Sprintf("bhg/paypal-subscription-show-query/v1\n%s\n%s", PayPalSubscriptionShowEndpoint, hex.EncodeToString(identifierDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalSubscriptionReadReceipt(operation, endpoint, querySHA256, resultSHA256 string, count, maximum, page, attempts int, hasMore bool, createdAt time.Time) PayPalSubscriptionReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-subscription-read-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%d\n%t\n%s",
		operation, endpoint, PayPalSubscriptionReadScope, querySHA256, count, maximum, page, attempts, hasMore, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalSubscriptionReadReceipt{
		ReceiptID: "psr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: operation, ProviderOperation: endpoint, ExactOAuthScope: PayPalSubscriptionReadScope,
		QuerySHA256: querySHA256, ResultSHA256: resultSHA256, ResultCount: count, MaximumResults: maximum,
		Page: page, ProviderAttempts: attempts, Provider: "deterministic_synthetic_fake", SyntheticOnly: true,
		ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false, HasMore: hasMore,
	}
}

type syntheticPayPalSubscriptionReadProvider struct{}

func (syntheticPayPalSubscriptionReadProvider) ListSubscriptions(_ context.Context, query PayPalSubscriptionListProviderQuery) (PayPalSubscriptionProviderPage, error) {
	if query.Page < 1 || query.Page > PayPalSubscriptionMaxPage || query.PageSize != PayPalSubscriptionPageSize {
		return PayPalSubscriptionProviderPage{}, ErrPayPalSubscriptionQuery
	}
	items := syntheticPayPalSubscriptions()
	start := (query.Page - 1) * query.PageSize
	if start >= len(items) {
		return PayPalSubscriptionProviderPage{Items: []PayPalSubscriptionRaw{}, TotalItems: len(items), TotalPages: (len(items) + query.PageSize - 1) / query.PageSize}, nil
	}
	end := min(start+query.PageSize, len(items))
	return PayPalSubscriptionProviderPage{
		Items: items[start:end], TotalItems: len(items), TotalPages: (len(items) + query.PageSize - 1) / query.PageSize,
	}, nil
}

func (syntheticPayPalSubscriptionReadProvider) ShowSubscription(_ context.Context, query PayPalSubscriptionShowProviderQuery) (PayPalSubscriptionRaw, error) {
	for _, subscription := range syntheticPayPalSubscriptions() {
		if subscription.SubscriptionID == query.SubscriptionID {
			return subscription, nil
		}
	}
	return PayPalSubscriptionRaw{}, ErrPayPalSubscriptionNotFound
}

func syntheticPayPalSubscriptions() []PayPalSubscriptionRaw {
	created := time.Date(2026, time.October, 1, 9, 0, 0, 0, time.UTC)
	statuses := []string{"ACTIVE", "SUSPENDED", "CANCELLED", "APPROVAL_PENDING", "APPROVED", "EXPIRED"}
	items := make([]PayPalSubscriptionRaw, 12)
	for index := range items {
		sequence := index + 1
		createdAt := created.AddDate(0, 0, sequence)
		statusUpdate := createdAt.Add(30 * time.Minute)
		updatedAt := createdAt.Add(time.Hour)
		startTime := createdAt.Add(-time.Hour)
		nextBilling := createdAt.AddDate(0, 1, 0)
		status := statuses[index%len(statuses)]
		var nextBillingPointer *time.Time
		if status == "ACTIVE" || status == "APPROVED" {
			nextBillingPointer = &nextBilling
		}
		items[index] = PayPalSubscriptionRaw{
			SubscriptionID: fmt.Sprintf("SYNTHETIC-SUBSCRIPTION-%03d", sequence),
			Status:         status, PlanID: fmt.Sprintf("SYNTHETIC-PLAN-%03d", (index%3)+1),
			Quantity: "1", StartTime: startTime, StatusUpdateTime: &statusUpdate, CreateTime: createdAt,
			UpdateTime: &updatedAt, NextBillingTime: nextBillingPointer, FailedPaymentsCount: index % 4,
			SubscriberName:  fmt.Sprintf("Synthetic Subscriber %02d Private Name", sequence),
			SubscriberEmail: fmt.Sprintf("subscriber-%02d@example.test", sequence), SubscriberPhone: "5550100 synthetic fixture",
			ShippingAddress: "Synthetic Address Private Details", PaymentSource: "synthetic-payment-source-private",
			LastPaymentDetails: "synthetic-last-payment-private", OutstandingBalance: "synthetic-balance-private",
			PlanName:        fmt.Sprintf("Synthetic plan %02d private label", sequence),
			PlanDescription: "synthetic plan free-text private details", CustomID: "synthetic-custom-id-private",
			ReturnURL: "https://example.test/private-return", Links: []string{"https://example.test/paypal/v1/billing/subscriptions/SYNTHETIC-SUBSCRIPTION"},
		}
	}
	return items
}
