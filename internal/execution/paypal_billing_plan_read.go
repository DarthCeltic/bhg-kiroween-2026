package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"
)

const (
	// PayPalBillingPlanListOperation identifies the exact local list read.
	PayPalBillingPlanListOperation = "paypal.billing_plans.list.read"
	// PayPalBillingPlanShowOperation identifies the exact local detail read.
	PayPalBillingPlanShowOperation = "paypal.billing_plans.show.read"
	// PayPalBillingPlanListEndpoint is PayPal's documented list endpoint.
	PayPalBillingPlanListEndpoint = "GET /v1/billing/plans"
	// PayPalBillingPlanShowEndpoint is PayPal's documented detail endpoint.
	PayPalBillingPlanShowEndpoint = "GET /v1/billing/plans/{id}"
	// PayPalBillingPlanReadScope is the shared, broad plan/subscription scope.
	PayPalBillingPlanReadScope = "https://uri.paypal.com/services/subscriptions"
	// PayPalBillingPlanScopeDescription is PayPal's label for the shared scope.
	PayPalBillingPlanScopeDescription = "Manage plan & subscription"
	// PayPalBillingPlanPageSize bounds one local list response.
	PayPalBillingPlanPageSize = 10
	// PayPalBillingPlanMaxPage bounds local pagination.
	PayPalBillingPlanMaxPage = 5
	// PayPalBillingPlanMaxTries bounds a safe retry of explicitly retryable reads.
	PayPalBillingPlanMaxTries = 2
	// PayPalBillingPlanTimeout bounds each synthetic read call.
	PayPalBillingPlanTimeout = 10 * time.Second
	// PayPalBillingPlanMaxTotalItems bounds provider-reported inventory size.
	PayPalBillingPlanMaxTotalItems = 500
	// PayPalBillingPlanMaxTotalPages bounds provider-reported page count.
	PayPalBillingPlanMaxTotalPages = 50
)

// PayPalBillingPlanSyntheticFirstID is the first fixed plan fixture ID.
const PayPalBillingPlanSyntheticFirstID = "SYNTHETIC-PLAN-001"

var (
	// ErrPayPalBillingPlanPermission reports an invalid operation or read grant.
	ErrPayPalBillingPlanPermission = errors.New("PayPal billing plan permission is invalid")
	// ErrPayPalBillingPlanQuery reports an invalid page or non-fixture plan ID.
	ErrPayPalBillingPlanQuery = errors.New("PayPal billing plan query is invalid")
	// ErrPayPalBillingPlanNotFound reports an absent synthetic plan fixture.
	ErrPayPalBillingPlanNotFound = errors.New("synthetic PayPal billing plan was not found")
	// ErrPayPalBillingPlanProvider reports a failed synthetic read provider.
	ErrPayPalBillingPlanProvider = errors.New("PayPal billing plan provider is unavailable")
	// ErrPayPalBillingPlanResult reports malformed or unsafe provider data.
	ErrPayPalBillingPlanResult = errors.New("PayPal billing plan result is invalid")
)

var (
	payPalBillingPlanIDPattern      = regexp.MustCompile(`^SYNTHETIC-PLAN-(00[1-9]|01[0-2])$`)
	payPalBillingPlanProductPattern = regexp.MustCompile(`^SYNTHETIC-PRODUCT-00[1-3]$`)
	payPalBillingPlanPricePattern   = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,6})(?:\.[0-9]{1,2})?$`)
	payPalBillingPlanStatuses       = map[string]struct{}{"CREATED": {}, "INACTIVE": {}, "ACTIVE": {}}
)

// PayPalBillingPlanReadPermission binds one local read to an exact operation,
// scope, read-only intent, and explicit owner confirmation.
type PayPalBillingPlanReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

// PayPalBillingPlanListQuery selects a page from the bounded synthetic list.
type PayPalBillingPlanListQuery struct{ Page int }

// PayPalBillingPlanListProviderQuery is the fixed page request passed to the
// internal read provider.
type PayPalBillingPlanListProviderQuery struct {
	Page     int
	PageSize int
}

// PayPalBillingPlanShowQuery selects one fixed synthetic plan.
type PayPalBillingPlanShowQuery struct{ PlanID string }

// PayPalBillingPlanShowProviderQuery is the fixed ID passed to the read
// provider.
type PayPalBillingPlanShowProviderQuery struct{ PlanID string }

// PayPalBillingPlanRaw models provider fields internally. Names, descriptions,
// merchant URLs, and links are intentionally absent from public responses.
type PayPalBillingPlanRaw struct {
	PlanID      string
	ProductID   string
	Status      string
	Name        string
	Description string
	CreateTime  time.Time
	UpdateTime  *time.Time
	Cycles      []PayPalBillingPlanCycleRaw
	ReturnURL   string
	CancelURL   string
	Links       []string
}

// PayPalBillingPlanCycleRaw contains a provider cycle used for validation and
// safe summary projection.
type PayPalBillingPlanCycleRaw struct {
	Sequence      int
	TenureType    string
	IntervalUnit  string
	IntervalCount int
	TotalCycles   int
	CurrencyCode  string
	Price         string
}

// PayPalBillingPlanProviderPage is a single bounded provider result page.
type PayPalBillingPlanProviderPage struct {
	Items      []PayPalBillingPlanRaw
	TotalItems int
	TotalPages int
}

// paypalBillingPlanReadProvider is an internal seam. Runtime construction
// exposes only deterministic local fixtures, never credentialed provider I/O.
type paypalBillingPlanReadProvider interface {
	ListBillingPlans(context.Context, PayPalBillingPlanListProviderQuery) (PayPalBillingPlanProviderPage, error)
	ShowBillingPlan(context.Context, PayPalBillingPlanShowProviderQuery) (PayPalBillingPlanRaw, error)
}

type retryablePayPalBillingPlanRead interface{ ReadRetryable() bool }

// PayPalBillingPlanPermissionReceipt describes the exact operation and broad
// scope shown to the owner. It does not establish merchant permission.
type PayPalBillingPlanPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalBillingPlanListRow contains redacted synthetic list metadata.
type PayPalBillingPlanListRow struct {
	PlanID            string     `json:"plan_id"`
	ProductID         string     `json:"product_id"`
	Label             string     `json:"label"`
	Status            string     `json:"status"`
	BillingCycleCount int        `json:"billing_cycle_count"`
	CreateTime        time.Time  `json:"create_time"`
	UpdateTime        *time.Time `json:"update_time,omitempty"`
}

// PayPalBillingPlanCycleSummary contains safe price and cadence fields from a
// fixed synthetic billing cycle.
type PayPalBillingPlanCycleSummary struct {
	Sequence      int    `json:"sequence"`
	TenureType    string `json:"tenure_type"`
	IntervalUnit  string `json:"interval_unit"`
	IntervalCount int    `json:"interval_count"`
	TotalCycles   int    `json:"total_cycles"`
	CurrencyCode  string `json:"currency_code"`
	Price         string `json:"price"`
}

// PayPalBillingPlanSummary omits plan free text, URLs, and provider links.
type PayPalBillingPlanSummary struct {
	PlanID        string                          `json:"plan_id"`
	ProductID     string                          `json:"product_id"`
	Label         string                          `json:"label"`
	Status        string                          `json:"status"`
	CreateTime    time.Time                       `json:"create_time"`
	UpdateTime    *time.Time                      `json:"update_time,omitempty"`
	BillingCycles []PayPalBillingPlanCycleSummary `json:"billing_cycles"`
}

// PayPalBillingPlanReadReceipt is response-only metadata, not a durable
// provider receipt or persisted merchant plan record.
type PayPalBillingPlanReadReceipt struct {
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

// PayPalBillingPlanListResponse contains a bounded synthetic plan page and a
// redacted local read receipt.
type PayPalBillingPlanListResponse struct {
	SyntheticOnly bool                               `json:"synthetic_only"`
	Page          int                                `json:"page"`
	PageSize      int                                `json:"page_size"`
	HasMore       bool                               `json:"has_more"`
	Permission    PayPalBillingPlanPermissionReceipt `json:"permission"`
	Items         []PayPalBillingPlanListRow         `json:"items"`
	Receipt       PayPalBillingPlanReadReceipt       `json:"receipt"`
}

// PayPalBillingPlanShowResponse contains one redacted synthetic plan summary.
type PayPalBillingPlanShowResponse struct {
	SyntheticOnly bool                               `json:"synthetic_only"`
	Permission    PayPalBillingPlanPermissionReceipt `json:"permission"`
	Plan          PayPalBillingPlanSummary           `json:"plan"`
	Receipt       PayPalBillingPlanReadReceipt       `json:"receipt"`
}

// PayPalBillingPlanReadService validates permission and fixture results before
// returning a bounded plan list or detail preview.
type PayPalBillingPlanReadService struct {
	provider paypalBillingPlanReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalBillingPlanReadService returns deterministic local
// fixtures. It does not read credentials or contact PayPal.
func NewSyntheticPayPalBillingPlanReadService() *PayPalBillingPlanReadService {
	return &PayPalBillingPlanReadService{
		provider: syntheticPayPalBillingPlanReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// List returns one bounded page from the synthetic fixture provider.
func (service *PayPalBillingPlanReadService) List(
	ctx context.Context,
	query PayPalBillingPlanListQuery,
	permission PayPalBillingPlanReadPermission,
) (PayPalBillingPlanListResponse, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanProvider
	}
	if permission.Operation != PayPalBillingPlanListOperation || permission.ExactOAuthScope != PayPalBillingPlanReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanPermission
	}
	normalized, err := normalizePayPalBillingPlanListQuery(query)
	if err != nil {
		return PayPalBillingPlanListResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalBillingPlanTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanProvider
	}
	providerQuery := PayPalBillingPlanListProviderQuery{Page: normalized.Page, PageSize: PayPalBillingPlanPageSize}
	var page PayPalBillingPlanProviderPage
	attempts := 0
	for attempts < PayPalBillingPlanMaxTries {
		attempts++
		page, err = service.provider.ListBillingPlans(readContext, providerQuery)
		if err == nil {
			break
		}
		var retryable retryablePayPalBillingPlanRead
		if attempts >= PayPalBillingPlanMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanProvider
		}
	}
	if page.TotalItems < 0 || page.TotalItems > PayPalBillingPlanMaxTotalItems ||
		page.TotalPages < 0 || page.TotalPages > PayPalBillingPlanMaxTotalPages || len(page.Items) > PayPalBillingPlanPageSize {
		return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanResult
	}
	expectedPages := 0
	if page.TotalItems > 0 {
		expectedPages = (page.TotalItems + PayPalBillingPlanPageSize - 1) / PayPalBillingPlanPageSize
	}
	if page.TotalPages != expectedPages {
		return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanResult
	}
	expectedRows := page.TotalItems - (normalized.Page-1)*PayPalBillingPlanPageSize
	if expectedRows < 0 {
		expectedRows = 0
	}
	if expectedRows > PayPalBillingPlanPageSize {
		expectedRows = PayPalBillingPlanPageSize
	}
	if len(page.Items) != expectedRows {
		return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanResult
	}
	items := make([]PayPalBillingPlanListRow, 0, len(page.Items))
	seen := make(map[string]struct{}, len(page.Items))
	for _, raw := range page.Items {
		row, ok := redactPayPalBillingPlanListRow(raw)
		if !ok {
			return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanResult
		}
		if _, duplicate := seen[row.PlanID]; duplicate {
			return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanResult
		}
		seen[row.PlanID] = struct{}{}
		items = append(items, row)
	}
	hasMore := page.TotalPages > normalized.Page || page.TotalItems > (normalized.Page-1)*PayPalBillingPlanPageSize+len(items)
	resultBytes, err := json.Marshal(struct {
		Page    int                        `json:"page"`
		Items   []PayPalBillingPlanListRow `json:"items"`
		HasMore bool                       `json:"has_more"`
	}{Page: normalized.Page, Items: items, HasMore: hasMore})
	if err != nil {
		return PayPalBillingPlanListResponse{}, ErrPayPalBillingPlanResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	querySHA256 := payPalBillingPlanListQueryDigest(normalized)
	receipt := newPayPalBillingPlanReadReceipt(
		PayPalBillingPlanListOperation, PayPalBillingPlanListEndpoint, querySHA256,
		hex.EncodeToString(resultDigest[:]), len(items), PayPalBillingPlanPageSize, normalized.Page, attempts, hasMore, now,
	)
	return PayPalBillingPlanListResponse{
		SyntheticOnly: true, Page: normalized.Page, PageSize: PayPalBillingPlanPageSize, HasMore: hasMore,
		Permission: payPalBillingPlanPermission(PayPalBillingPlanListOperation, PayPalBillingPlanListEndpoint),
		Items:      items, Receipt: receipt,
	}, nil
}

// Show returns one fixed synthetic plan with only allowlisted billing terms.
func (service *PayPalBillingPlanReadService) Show(
	ctx context.Context,
	query PayPalBillingPlanShowQuery,
	permission PayPalBillingPlanReadPermission,
) (PayPalBillingPlanShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalBillingPlanShowResponse{}, ErrPayPalBillingPlanProvider
	}
	if permission.Operation != PayPalBillingPlanShowOperation || permission.ExactOAuthScope != PayPalBillingPlanReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalBillingPlanShowResponse{}, ErrPayPalBillingPlanPermission
	}
	normalized, err := normalizePayPalBillingPlanShowQuery(query)
	if err != nil {
		return PayPalBillingPlanShowResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalBillingPlanTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalBillingPlanShowResponse{}, ErrPayPalBillingPlanProvider
	}
	var raw PayPalBillingPlanRaw
	attempts := 0
	for attempts < PayPalBillingPlanMaxTries {
		attempts++
		raw, err = service.provider.ShowBillingPlan(readContext, PayPalBillingPlanShowProviderQuery{PlanID: normalized.PlanID})
		if err == nil {
			break
		}
		if errors.Is(err, ErrPayPalBillingPlanNotFound) {
			return PayPalBillingPlanShowResponse{}, ErrPayPalBillingPlanNotFound
		}
		var retryable retryablePayPalBillingPlanRead
		if attempts >= PayPalBillingPlanMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalBillingPlanShowResponse{}, ErrPayPalBillingPlanProvider
		}
	}
	plan, ok := redactPayPalBillingPlanSummary(raw, normalized.PlanID)
	if !ok {
		return PayPalBillingPlanShowResponse{}, ErrPayPalBillingPlanResult
	}
	resultBytes, err := json.Marshal(plan)
	if err != nil {
		return PayPalBillingPlanShowResponse{}, ErrPayPalBillingPlanResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	querySHA256 := payPalBillingPlanShowQueryDigest(normalized)
	receipt := newPayPalBillingPlanReadReceipt(
		PayPalBillingPlanShowOperation, PayPalBillingPlanShowEndpoint, querySHA256,
		hex.EncodeToString(resultDigest[:]), 1, 1, 0, attempts, false, now,
	)
	return PayPalBillingPlanShowResponse{
		SyntheticOnly: true, Permission: payPalBillingPlanPermission(PayPalBillingPlanShowOperation, PayPalBillingPlanShowEndpoint),
		Plan: plan, Receipt: receipt,
	}, nil
}

func normalizePayPalBillingPlanListQuery(query PayPalBillingPlanListQuery) (PayPalBillingPlanListQuery, error) {
	if query.Page == 0 {
		query.Page = 1
	}
	if query.Page < 1 || query.Page > PayPalBillingPlanMaxPage {
		return PayPalBillingPlanListQuery{}, ErrPayPalBillingPlanQuery
	}
	return query, nil
}

func normalizePayPalBillingPlanShowQuery(query PayPalBillingPlanShowQuery) (PayPalBillingPlanShowQuery, error) {
	if !payPalBillingPlanIDPattern.MatchString(query.PlanID) {
		return PayPalBillingPlanShowQuery{}, ErrPayPalBillingPlanQuery
	}
	return query, nil
}

func redactPayPalBillingPlanListRow(raw PayPalBillingPlanRaw) (PayPalBillingPlanListRow, bool) {
	if !validPayPalBillingPlan(raw) {
		return PayPalBillingPlanListRow{}, false
	}
	return PayPalBillingPlanListRow{
		PlanID: raw.PlanID, ProductID: raw.ProductID, Label: payPalBillingPlanLabel(raw.PlanID),
		Status: raw.Status, BillingCycleCount: len(raw.Cycles), CreateTime: raw.CreateTime.UTC(),
		UpdateTime: utcPayPalBillingPlanTime(raw.UpdateTime),
	}, true
}

func redactPayPalBillingPlanSummary(raw PayPalBillingPlanRaw, requestedID string) (PayPalBillingPlanSummary, bool) {
	if !validPayPalBillingPlan(raw) || raw.PlanID != requestedID {
		return PayPalBillingPlanSummary{}, false
	}
	cycles := make([]PayPalBillingPlanCycleSummary, 0, len(raw.Cycles))
	for _, cycle := range raw.Cycles {
		cycles = append(cycles, PayPalBillingPlanCycleSummary{
			Sequence: cycle.Sequence, TenureType: cycle.TenureType, IntervalUnit: cycle.IntervalUnit,
			IntervalCount: cycle.IntervalCount, TotalCycles: cycle.TotalCycles,
			CurrencyCode: cycle.CurrencyCode, Price: cycle.Price,
		})
	}
	sort.Slice(cycles, func(i, j int) bool { return cycles[i].Sequence < cycles[j].Sequence })
	return PayPalBillingPlanSummary{
		PlanID: raw.PlanID, ProductID: raw.ProductID, Label: payPalBillingPlanLabel(raw.PlanID), Status: raw.Status,
		CreateTime: raw.CreateTime.UTC(), UpdateTime: utcPayPalBillingPlanTime(raw.UpdateTime), BillingCycles: cycles,
	}, true
}

func validPayPalBillingPlan(raw PayPalBillingPlanRaw) bool {
	_, statusValid := payPalBillingPlanStatuses[raw.Status]
	if !payPalBillingPlanIDPattern.MatchString(raw.PlanID) || !payPalBillingPlanProductPattern.MatchString(raw.ProductID) ||
		!statusValid || raw.CreateTime.IsZero() || len(raw.Cycles) < 1 || len(raw.Cycles) > 12 ||
		!validPayPalBillingPlanTimestamp(raw.UpdateTime, raw.CreateTime) {
		return false
	}
	trials, regular, regularSequence := 0, 0, 0
	for index, cycle := range raw.Cycles {
		if cycle.Sequence != index+1 || cycle.Sequence > len(raw.Cycles) || cycle.IntervalCount < 1 ||
			cycle.TotalCycles < 0 || cycle.TotalCycles > 999 || !payPalBillingPlanPricePattern.MatchString(cycle.Price) ||
			(cycle.CurrencyCode != "USD" && cycle.CurrencyCode != "EUR" && cycle.CurrencyCode != "GBP") {
			return false
		}
		switch cycle.TenureType {
		case "TRIAL":
			trials++
			if cycle.TotalCycles == 0 || regularSequence != 0 {
				return false
			}
		case "REGULAR":
			regular++
			regularSequence = cycle.Sequence
		default:
			return false
		}
		switch cycle.IntervalUnit {
		case "DAY":
			if cycle.IntervalCount > 365 {
				return false
			}
		case "WEEK":
			if cycle.IntervalCount > 52 {
				return false
			}
		case "MONTH":
			if cycle.IntervalCount > 12 {
				return false
			}
		case "YEAR":
			if cycle.IntervalCount > 1 {
				return false
			}
		default:
			return false
		}
	}
	return trials <= 2 && regular == 1
}

func validPayPalBillingPlanTimestamp(value *time.Time, created time.Time) bool {
	return value == nil || (!value.IsZero() && !value.Before(created))
}

func utcPayPalBillingPlanTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	stamp := value.UTC()
	return &stamp
}

func payPalBillingPlanLabel(planID string) string {
	var ordinal int
	if _, err := fmt.Sscanf(planID, "SYNTHETIC-PLAN-%03d", &ordinal); err != nil || ordinal < 1 || ordinal > 12 {
		return "Synthetic billing plan"
	}
	return fmt.Sprintf("Billing plan %02d", ordinal)
}

func payPalBillingPlanPermission(operation, endpoint string) PayPalBillingPlanPermissionReceipt {
	return PayPalBillingPlanPermissionReceipt{
		Operation: operation, ProviderOperation: endpoint, ExactOAuthScope: PayPalBillingPlanReadScope,
		ScopeDescription: PayPalBillingPlanScopeDescription, Access: "read_only", OwnerConfirmed: true,
		LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
	}
}

func payPalBillingPlanListQueryDigest(query PayPalBillingPlanListQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-billing-plan-list-query/v1\n%s\n%d\n%d", PayPalBillingPlanListEndpoint, query.Page, PayPalBillingPlanPageSize)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func payPalBillingPlanShowQueryDigest(query PayPalBillingPlanShowQuery) string {
	identifierDigest := sha256.Sum256([]byte("bhg/paypal-billing-plan-query-id/v1\n" + query.PlanID))
	canonical := fmt.Sprintf("bhg/paypal-billing-plan-show-query/v1\n%s\n%s", PayPalBillingPlanShowEndpoint, hex.EncodeToString(identifierDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalBillingPlanReadReceipt(operation, endpoint, querySHA256, resultSHA256 string, count, maximum, page, attempts int, hasMore bool, createdAt time.Time) PayPalBillingPlanReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-billing-plan-read-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%d\n%t\n%s",
		operation, endpoint, PayPalBillingPlanReadScope, querySHA256, resultSHA256, count, maximum, page, attempts, hasMore, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalBillingPlanReadReceipt{
		ReceiptID: "pbr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: operation, ProviderOperation: endpoint, ExactOAuthScope: PayPalBillingPlanReadScope,
		QuerySHA256: querySHA256, ResultSHA256: resultSHA256, ResultCount: count, MaximumResults: maximum,
		Page: page, ProviderAttempts: attempts, Provider: "deterministic_synthetic_fake", SyntheticOnly: true,
		ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false, HasMore: hasMore,
	}
}

type syntheticPayPalBillingPlanReadProvider struct{}

func (syntheticPayPalBillingPlanReadProvider) ListBillingPlans(_ context.Context, query PayPalBillingPlanListProviderQuery) (PayPalBillingPlanProviderPage, error) {
	if query.Page < 1 || query.Page > PayPalBillingPlanMaxPage || query.PageSize != PayPalBillingPlanPageSize {
		return PayPalBillingPlanProviderPage{}, ErrPayPalBillingPlanQuery
	}
	items := syntheticPayPalBillingPlans()
	start := (query.Page - 1) * query.PageSize
	if start >= len(items) {
		return PayPalBillingPlanProviderPage{Items: []PayPalBillingPlanRaw{}, TotalItems: len(items), TotalPages: (len(items) + query.PageSize - 1) / query.PageSize}, nil
	}
	end := min(start+query.PageSize, len(items))
	return PayPalBillingPlanProviderPage{
		Items: items[start:end], TotalItems: len(items), TotalPages: (len(items) + query.PageSize - 1) / query.PageSize,
	}, nil
}

func (syntheticPayPalBillingPlanReadProvider) ShowBillingPlan(_ context.Context, query PayPalBillingPlanShowProviderQuery) (PayPalBillingPlanRaw, error) {
	for _, plan := range syntheticPayPalBillingPlans() {
		if plan.PlanID == query.PlanID {
			return plan, nil
		}
	}
	return PayPalBillingPlanRaw{}, ErrPayPalBillingPlanNotFound
}

func syntheticPayPalBillingPlans() []PayPalBillingPlanRaw {
	created := time.Date(2026, time.October, 1, 9, 0, 0, 0, time.UTC)
	statuses := []string{"ACTIVE", "CREATED", "INACTIVE"}
	items := make([]PayPalBillingPlanRaw, 12)
	for index := range items {
		sequence := index + 1
		createdAt := created.AddDate(0, 0, sequence)
		updatedAt := createdAt.Add(time.Hour)
		cycles := []PayPalBillingPlanCycleRaw{{
			Sequence: 1, TenureType: "REGULAR", IntervalUnit: "MONTH", IntervalCount: 1,
			TotalCycles: 0, CurrencyCode: "USD", Price: fmt.Sprintf("%d.00", 19+sequence),
		}}
		if sequence%3 == 1 {
			cycles = []PayPalBillingPlanCycleRaw{
				{Sequence: 1, TenureType: "TRIAL", IntervalUnit: "WEEK", IntervalCount: 1, TotalCycles: 2, CurrencyCode: "USD", Price: "0.00"},
				{Sequence: 2, TenureType: "REGULAR", IntervalUnit: "MONTH", IntervalCount: 1, TotalCycles: 0, CurrencyCode: "USD", Price: fmt.Sprintf("%d.00", 19+sequence)},
			}
		}
		items[index] = PayPalBillingPlanRaw{
			PlanID: fmt.Sprintf("SYNTHETIC-PLAN-%03d", sequence), ProductID: fmt.Sprintf("SYNTHETIC-PRODUCT-%03d", ((sequence-1)%3)+1),
			Status: statuses[index%len(statuses)], Name: fmt.Sprintf("Synthetic plan %02d private merchant name", sequence),
			Description: "Synthetic free-text plan description must not be returned", CreateTime: createdAt, UpdateTime: &updatedAt,
			Cycles: cycles, ReturnURL: "https://example.test/private-return", CancelURL: "https://example.test/private-cancel",
			Links: []string{"https://example.test/paypal/v1/billing/plans/SYNTHETIC-PLAN"},
		}
	}
	return items
}
