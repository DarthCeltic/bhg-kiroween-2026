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
	PayPalDisputesListOperation    = "paypal.disputes.list.read"
	PayPalDisputesShowOperation    = "paypal.disputes.show.read"
	PayPalDisputesListEndpoint     = "GET /v1/customer/disputes"
	PayPalDisputesShowEndpoint     = "GET /v1/customer/disputes/{id}"
	PayPalDisputesReadScope        = "https://uri.paypal.com/services/disputes/read-seller"
	PayPalDisputesScopeDescription = "Seller-side dispute read scope shared by list and detail"
	PayPalDisputesPageSize         = 10
	PayPalDisputesMaxPage          = 5
	PayPalDisputesMaxTries         = 2
	PayPalDisputesTimeout          = 10 * time.Second
	PayPalDisputesMaxTotalItems    = 500
	PayPalDisputesMaxTotalPages    = 50
)

const PayPalDisputesSyntheticFirstID = "SYNTHETIC-DISPUTE-001"

var (
	ErrPayPalDisputesPermission = errors.New("PayPal disputes permission is invalid")
	ErrPayPalDisputesQuery      = errors.New("PayPal disputes query is invalid")
	ErrPayPalDisputesNotFound   = errors.New("synthetic PayPal dispute was not found")
	ErrPayPalDisputesProvider   = errors.New("PayPal disputes provider is unavailable")
	ErrPayPalDisputesResult     = errors.New("PayPal disputes result is invalid")
)

var (
	payPalDisputeIDPattern       = regexp.MustCompile(`^SYNTHETIC-DISPUTE-(00[1-9]|01[0-2])$`)
	payPalDisputeAmountPattern   = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
	payPalDisputeCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalDisputeReasons         = map[string]struct{}{
		"MERCHANDISE_OR_SERVICE_NOT_RECEIVED":     {},
		"MERCHANDISE_OR_SERVICE_NOT_AS_DESCRIBED": {},
		"UNAUTHORISED":               {},
		"CREDIT_NOT_PROCESSED":       {},
		"DUPLICATE_TRANSACTION":      {},
		"INCORRECT_AMOUNT":           {},
		"PAYMENT_BY_OTHER_MEANS":     {},
		"CANCELED_RECURRING_BILLING": {},
		"PROBLEM_WITH_REMITTANCE":    {},
		"OTHER":                      {},
	}
	payPalDisputeStatuses = map[string]struct{}{
		"OPEN": {}, "WAITING_FOR_BUYER_RESPONSE": {}, "WAITING_FOR_SELLER_RESPONSE": {},
		"UNDER_REVIEW": {}, "RESOLVED": {}, "OTHER": {},
	}
	payPalDisputeStates = map[string]struct{}{
		"OPEN_INQUIRIES": {}, "REQUIRED_ACTION": {}, "REQUIRED_OTHER_PARTY_ACTION": {},
		"UNDER_PAYPAL_REVIEW": {}, "APPEALABLE": {}, "RESOLVED": {},
	}
	payPalDisputeLifecycleStages = map[string]struct{}{
		"INQUIRY": {}, "CHARGEBACK": {}, "PRE_ARBITRATION": {}, "ARBITRATION": {},
	}
	payPalDisputeChannels = map[string]struct{}{"INTERNAL": {}, "EXTERNAL": {}, "ALERT": {}}
)

type PayPalDisputesReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalDisputesListQuery struct {
	Page int
}

type PayPalDisputesListProviderQuery struct {
	Page     int
	PageSize int
}

type PayPalDisputeShowQuery struct {
	DisputeID string
}

type PayPalDisputesShowProviderQuery struct {
	DisputeID string
}

type PayPalDisputeRawAmount struct {
	CurrencyCode string
	Value        string
}

// PayPalDisputeRaw models fields the provider may return. Free text, personal
// details, transaction identifiers, evidence, and action links stay internal.
type PayPalDisputeRaw struct {
	DisputeID             string
	Reason                string
	Status                string
	DisputeState          string
	LifecycleStage        string
	Channel               string
	Amount                PayPalDisputeRawAmount
	CreateTime            time.Time
	UpdateTime            *time.Time
	SellerResponseDueDate *time.Time
	BuyerName             string
	BuyerEmail            string
	SellerName            string
	SellerEmail           string
	TransactionIDs        []string
	InvoiceNumber         string
	ItemNames             []string
	ItemDescriptions      []string
	Messages              []string
	EvidenceNotes         []string
	DocumentURLs          []string
	ActionLinks           []string
}

type PayPalDisputesProviderPage struct {
	Items      []PayPalDisputeRaw
	TotalItems int
	TotalPages int
}

// paypalDisputesReadProvider is an internal synthetic fixture seam. Runtime
// code cannot inject a credentialed or network-backed provider here.
type paypalDisputesReadProvider interface {
	ListDisputes(context.Context, PayPalDisputesListProviderQuery) (PayPalDisputesProviderPage, error)
	ShowDispute(context.Context, PayPalDisputesShowProviderQuery) (PayPalDisputeRaw, error)
}

type retryablePayPalDisputesRead interface {
	ReadRetryable() bool
}

type PayPalDisputesPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalDisputeAmountSummary struct {
	CurrencyCode string `json:"currency_code"`
	Value        string `json:"value"`
}

type PayPalDisputeListRow struct {
	DisputeID             string                     `json:"dispute_id"`
	Label                 string                     `json:"label"`
	Reason                string                     `json:"reason"`
	Status                string                     `json:"status"`
	DisputeState          string                     `json:"dispute_state"`
	LifecycleStage        string                     `json:"dispute_life_cycle_stage"`
	Channel               string                     `json:"dispute_channel"`
	Amount                PayPalDisputeAmountSummary `json:"dispute_amount"`
	CreateTime            time.Time                  `json:"create_time"`
	UpdateTime            *time.Time                 `json:"update_time,omitempty"`
	SellerResponseDueDate *time.Time                 `json:"seller_response_due_date,omitempty"`
}

type PayPalDisputeSummary struct {
	DisputeID             string                     `json:"dispute_id"`
	Reason                string                     `json:"reason"`
	Status                string                     `json:"status"`
	DisputeState          string                     `json:"dispute_state"`
	LifecycleStage        string                     `json:"dispute_life_cycle_stage"`
	Channel               string                     `json:"dispute_channel"`
	Amount                PayPalDisputeAmountSummary `json:"dispute_amount"`
	CreateTime            time.Time                  `json:"create_time"`
	UpdateTime            *time.Time                 `json:"update_time,omitempty"`
	SellerResponseDueDate *time.Time                 `json:"seller_response_due_date,omitempty"`
}

// PayPalDisputesReadReceipt contains response-only metadata, not a durable
// dispute record or provider-side operation receipt.
type PayPalDisputesReadReceipt struct {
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

type PayPalDisputesListResponse struct {
	SyntheticOnly bool                            `json:"synthetic_only"`
	Page          int                             `json:"page"`
	PageSize      int                             `json:"page_size"`
	HasMore       bool                            `json:"has_more"`
	Permission    PayPalDisputesPermissionReceipt `json:"permission"`
	Items         []PayPalDisputeListRow          `json:"items"`
	Receipt       PayPalDisputesReadReceipt       `json:"receipt"`
}

type PayPalDisputesShowResponse struct {
	SyntheticOnly bool                            `json:"synthetic_only"`
	Permission    PayPalDisputesPermissionReceipt `json:"permission"`
	Dispute       PayPalDisputeSummary            `json:"dispute"`
	Receipt       PayPalDisputesReadReceipt       `json:"receipt"`
}

type PayPalDisputesReadService struct {
	provider paypalDisputesReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalDisputesReadService returns deterministic local dispute
// fixtures. It does not read credentials or contact PayPal.
func NewSyntheticPayPalDisputesReadService() *PayPalDisputesReadService {
	return &PayPalDisputesReadService{
		provider: syntheticPayPalDisputesReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalDisputesReadService) List(
	ctx context.Context,
	query PayPalDisputesListQuery,
	permission PayPalDisputesReadPermission,
) (PayPalDisputesListResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalDisputesListResponse{}, ErrPayPalDisputesProvider
	}
	if permission.Operation != PayPalDisputesListOperation || permission.ExactOAuthScope != PayPalDisputesReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalDisputesListResponse{}, ErrPayPalDisputesPermission
	}
	normalized, err := normalizePayPalDisputesListQuery(query)
	if err != nil {
		return PayPalDisputesListResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalDisputesTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalDisputesListResponse{}, ErrPayPalDisputesProvider
	}
	providerQuery := PayPalDisputesListProviderQuery{Page: normalized.Page, PageSize: PayPalDisputesPageSize}
	var page PayPalDisputesProviderPage
	attempts := 0
	for attempts < PayPalDisputesMaxTries {
		attempts++
		page, err = service.provider.ListDisputes(readContext, providerQuery)
		if err == nil {
			break
		}
		var retryable retryablePayPalDisputesRead
		if attempts >= PayPalDisputesMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalDisputesListResponse{}, ErrPayPalDisputesProvider
		}
	}
	if page.TotalItems < 0 || page.TotalItems > PayPalDisputesMaxTotalItems ||
		page.TotalPages < 0 || page.TotalPages > PayPalDisputesMaxTotalPages || len(page.Items) > PayPalDisputesPageSize {
		return PayPalDisputesListResponse{}, ErrPayPalDisputesResult
	}
	expectedPages := 0
	if page.TotalItems > 0 {
		expectedPages = (page.TotalItems + PayPalDisputesPageSize - 1) / PayPalDisputesPageSize
	}
	if page.TotalPages != expectedPages {
		return PayPalDisputesListResponse{}, ErrPayPalDisputesResult
	}
	items := make([]PayPalDisputeListRow, 0, len(page.Items))
	seen := make(map[string]struct{}, len(page.Items))
	for index, raw := range page.Items {
		row, ok := redactPayPalDisputeListRow(raw, index+1, now)
		if !ok {
			return PayPalDisputesListResponse{}, ErrPayPalDisputesResult
		}
		if _, duplicate := seen[row.DisputeID]; duplicate {
			return PayPalDisputesListResponse{}, ErrPayPalDisputesResult
		}
		seen[row.DisputeID] = struct{}{}
		items = append(items, row)
	}
	hasMore := page.TotalPages > normalized.Page || page.TotalItems > (normalized.Page-1)*PayPalDisputesPageSize+len(items)
	resultBytes, err := json.Marshal(struct {
		Page    int                    `json:"page"`
		Items   []PayPalDisputeListRow `json:"items"`
		HasMore bool                   `json:"has_more"`
	}{Page: normalized.Page, Items: items, HasMore: hasMore})
	if err != nil {
		return PayPalDisputesListResponse{}, ErrPayPalDisputesResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	querySHA256 := payPalDisputesListQueryDigest(normalized)
	receipt := newPayPalDisputesReadReceipt(
		PayPalDisputesListOperation, PayPalDisputesListEndpoint, querySHA256,
		hex.EncodeToString(resultDigest[:]), len(items), PayPalDisputesPageSize, normalized.Page, attempts, hasMore, now,
	)
	return PayPalDisputesListResponse{
		SyntheticOnly: true,
		Page:          normalized.Page,
		PageSize:      PayPalDisputesPageSize,
		HasMore:       hasMore,
		Permission:    payPalDisputesPermission(PayPalDisputesListOperation, PayPalDisputesListEndpoint),
		Items:         items,
		Receipt:       receipt,
	}, nil
}

func (service *PayPalDisputesReadService) Show(
	ctx context.Context,
	query PayPalDisputeShowQuery,
	permission PayPalDisputesReadPermission,
) (PayPalDisputesShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalDisputesShowResponse{}, ErrPayPalDisputesProvider
	}
	if permission.Operation != PayPalDisputesShowOperation || permission.ExactOAuthScope != PayPalDisputesReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalDisputesShowResponse{}, ErrPayPalDisputesPermission
	}
	normalized, err := normalizePayPalDisputeShowQuery(query)
	if err != nil {
		return PayPalDisputesShowResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalDisputesTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalDisputesShowResponse{}, ErrPayPalDisputesProvider
	}
	var raw PayPalDisputeRaw
	attempts := 0
	for attempts < PayPalDisputesMaxTries {
		attempts++
		raw, err = service.provider.ShowDispute(readContext, PayPalDisputesShowProviderQuery{DisputeID: normalized.DisputeID})
		if err == nil {
			break
		}
		if errors.Is(err, ErrPayPalDisputesNotFound) {
			return PayPalDisputesShowResponse{}, ErrPayPalDisputesNotFound
		}
		var retryable retryablePayPalDisputesRead
		if attempts >= PayPalDisputesMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalDisputesShowResponse{}, ErrPayPalDisputesProvider
		}
	}
	dispute, ok := redactPayPalDisputeSummary(raw, normalized.DisputeID, now)
	if !ok {
		return PayPalDisputesShowResponse{}, ErrPayPalDisputesResult
	}
	resultBytes, err := json.Marshal(dispute)
	if err != nil {
		return PayPalDisputesShowResponse{}, ErrPayPalDisputesResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	querySHA256 := payPalDisputeShowQueryDigest(normalized)
	receipt := newPayPalDisputesReadReceipt(
		PayPalDisputesShowOperation, PayPalDisputesShowEndpoint, querySHA256,
		hex.EncodeToString(resultDigest[:]), 1, 1, 0, attempts, false, now,
	)
	return PayPalDisputesShowResponse{
		SyntheticOnly: true,
		Permission:    payPalDisputesPermission(PayPalDisputesShowOperation, PayPalDisputesShowEndpoint),
		Dispute:       dispute,
		Receipt:       receipt,
	}, nil
}

func normalizePayPalDisputesListQuery(query PayPalDisputesListQuery) (PayPalDisputesListQuery, error) {
	if query.Page == 0 {
		query.Page = 1
	}
	if query.Page < 1 || query.Page > PayPalDisputesMaxPage {
		return PayPalDisputesListQuery{}, ErrPayPalDisputesQuery
	}
	return query, nil
}

func normalizePayPalDisputeShowQuery(query PayPalDisputeShowQuery) (PayPalDisputeShowQuery, error) {
	if !payPalDisputeIDPattern.MatchString(query.DisputeID) {
		return PayPalDisputeShowQuery{}, ErrPayPalDisputesQuery
	}
	return query, nil
}

func redactPayPalDisputeListRow(raw PayPalDisputeRaw, ordinal int, now time.Time) (PayPalDisputeListRow, bool) {
	if !validPayPalDispute(raw, now) {
		return PayPalDisputeListRow{}, false
	}
	return PayPalDisputeListRow{
		DisputeID: raw.DisputeID, Label: fmt.Sprintf("Dispute %02d", ordinal),
		Reason: raw.Reason, Status: raw.Status, DisputeState: raw.DisputeState,
		LifecycleStage: raw.LifecycleStage, Channel: raw.Channel,
		Amount:     PayPalDisputeAmountSummary{CurrencyCode: raw.Amount.CurrencyCode, Value: raw.Amount.Value},
		CreateTime: raw.CreateTime.UTC(), UpdateTime: utcPayPalDisputeTime(raw.UpdateTime),
		SellerResponseDueDate: utcPayPalDisputeTime(raw.SellerResponseDueDate),
	}, true
}

func redactPayPalDisputeSummary(raw PayPalDisputeRaw, requestedID string, now time.Time) (PayPalDisputeSummary, bool) {
	if !validPayPalDispute(raw, now) || raw.DisputeID != requestedID {
		return PayPalDisputeSummary{}, false
	}
	return PayPalDisputeSummary{
		DisputeID: raw.DisputeID, Reason: raw.Reason, Status: raw.Status, DisputeState: raw.DisputeState,
		LifecycleStage: raw.LifecycleStage, Channel: raw.Channel,
		Amount:     PayPalDisputeAmountSummary{CurrencyCode: raw.Amount.CurrencyCode, Value: raw.Amount.Value},
		CreateTime: raw.CreateTime.UTC(), UpdateTime: utcPayPalDisputeTime(raw.UpdateTime),
		SellerResponseDueDate: utcPayPalDisputeTime(raw.SellerResponseDueDate),
	}, true
}

func validPayPalDispute(raw PayPalDisputeRaw, now time.Time) bool {
	_, validReason := payPalDisputeReasons[raw.Reason]
	_, validStatus := payPalDisputeStatuses[raw.Status]
	_, validState := payPalDisputeStates[raw.DisputeState]
	_, validLifecycle := payPalDisputeLifecycleStages[raw.LifecycleStage]
	_, validChannel := payPalDisputeChannels[raw.Channel]
	return payPalDisputeIDPattern.MatchString(raw.DisputeID) && validReason && validStatus && validState &&
		validLifecycle && validChannel && payPalDisputeCurrencyPattern.MatchString(raw.Amount.CurrencyCode) &&
		payPalDisputeAmountPattern.MatchString(raw.Amount.Value) && !raw.CreateTime.IsZero() &&
		!raw.CreateTime.After(now.Add(5*time.Minute)) && validPayPalDisputeTimestamp(raw.UpdateTime, raw.CreateTime, now) &&
		validPayPalDisputeDeadline(raw.SellerResponseDueDate)
}

func validPayPalDisputeTimestamp(value *time.Time, created, now time.Time) bool {
	if value == nil {
		return true
	}
	return !value.IsZero() && !value.Before(created) && !value.After(now.Add(5*time.Minute))
}

func validPayPalDisputeDeadline(value *time.Time) bool {
	return value == nil || !value.IsZero()
}

func utcPayPalDisputeTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	stamp := value.UTC()
	return &stamp
}

func payPalDisputesPermission(operation, endpoint string) PayPalDisputesPermissionReceipt {
	return PayPalDisputesPermissionReceipt{
		Operation: operation, ProviderOperation: endpoint, ExactOAuthScope: PayPalDisputesReadScope,
		ScopeDescription: PayPalDisputesScopeDescription, Access: "read_only", OwnerConfirmed: true,
		LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
	}
}

func payPalDisputesListQueryDigest(query PayPalDisputesListQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-disputes-list-query/v1\n%s\n%d\n%d", PayPalDisputesListEndpoint, query.Page, PayPalDisputesPageSize)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func payPalDisputeShowQueryDigest(query PayPalDisputeShowQuery) string {
	identifierDigest := sha256.Sum256([]byte("bhg/paypal-dispute-query-id/v1\n" + query.DisputeID))
	canonical := fmt.Sprintf("bhg/paypal-dispute-show-query/v1\n%s\n%s", PayPalDisputesShowEndpoint, hex.EncodeToString(identifierDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalDisputesReadReceipt(operation, endpoint, querySHA256, resultSHA256 string, count, maximum, page, attempts int, hasMore bool, createdAt time.Time) PayPalDisputesReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-disputes-read-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%d\n%t\n%s",
		operation, endpoint, PayPalDisputesReadScope, querySHA256, count, maximum, page, attempts, hasMore, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalDisputesReadReceipt{
		ReceiptID: "pdr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: operation, ProviderOperation: endpoint, ExactOAuthScope: PayPalDisputesReadScope,
		QuerySHA256: querySHA256, ResultSHA256: resultSHA256, ResultCount: count, MaximumResults: maximum,
		Page: page, ProviderAttempts: attempts, Provider: "deterministic_synthetic_fake", SyntheticOnly: true,
		ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false, HasMore: hasMore,
	}
}

type syntheticPayPalDisputesReadProvider struct{}

func (syntheticPayPalDisputesReadProvider) ListDisputes(_ context.Context, query PayPalDisputesListProviderQuery) (PayPalDisputesProviderPage, error) {
	if query.Page < 1 || query.Page > PayPalDisputesMaxPage || query.PageSize != PayPalDisputesPageSize {
		return PayPalDisputesProviderPage{}, ErrPayPalDisputesQuery
	}
	items := syntheticPayPalDisputes()
	start := (query.Page - 1) * query.PageSize
	if start >= len(items) {
		return PayPalDisputesProviderPage{Items: []PayPalDisputeRaw{}, TotalItems: len(items), TotalPages: (len(items) + query.PageSize - 1) / query.PageSize}, nil
	}
	end := min(start+query.PageSize, len(items))
	return PayPalDisputesProviderPage{
		Items: items[start:end], TotalItems: len(items),
		TotalPages: (len(items) + query.PageSize - 1) / query.PageSize,
	}, nil
}

func (syntheticPayPalDisputesReadProvider) ShowDispute(_ context.Context, query PayPalDisputesShowProviderQuery) (PayPalDisputeRaw, error) {
	for _, dispute := range syntheticPayPalDisputes() {
		if dispute.DisputeID == query.DisputeID {
			return dispute, nil
		}
	}
	return PayPalDisputeRaw{}, ErrPayPalDisputesNotFound
}

func syntheticPayPalDisputes() []PayPalDisputeRaw {
	created := time.Date(2026, time.October, 30, 9, 0, 0, 0, time.UTC)
	reasons := []string{
		"MERCHANDISE_OR_SERVICE_NOT_RECEIVED", "UNAUTHORISED", "DUPLICATE_TRANSACTION",
		"CREDIT_NOT_PROCESSED", "INCORRECT_AMOUNT", "MERCHANDISE_OR_SERVICE_NOT_AS_DESCRIBED",
	}
	items := make([]PayPalDisputeRaw, 12)
	for index := range items {
		sequence := index + 1
		createdAt := created.Add(time.Duration(index) * 3 * time.Hour)
		updatedAt := createdAt.Add(30 * time.Minute)
		dueDate := created.AddDate(0, 0, 8+index)
		status, state, lifecycle := syntheticPayPalDisputeWorkflow(sequence)
		var sellerDue *time.Time
		if status == "WAITING_FOR_SELLER_RESPONSE" {
			sellerDue = &dueDate
		}
		items[index] = PayPalDisputeRaw{
			DisputeID:             fmt.Sprintf("SYNTHETIC-DISPUTE-%03d", sequence),
			Reason:                reasons[index%len(reasons)],
			Status:                status,
			DisputeState:          state,
			LifecycleStage:        lifecycle,
			Channel:               []string{"INTERNAL", "EXTERNAL", "ALERT"}[index%3],
			Amount:                PayPalDisputeRawAmount{CurrencyCode: "USD", Value: fmt.Sprintf("%d.%02d", 20+sequence, sequence*7%100)},
			CreateTime:            createdAt,
			UpdateTime:            &updatedAt,
			SellerResponseDueDate: sellerDue,
			BuyerName:             fmt.Sprintf("Synthetic Buyer %02d Private Name", sequence),
			BuyerEmail:            fmt.Sprintf("buyer-%02d@example.test", sequence),
			SellerName:            "Synthetic Seller Private Name",
			SellerEmail:           "seller@example.test",
			TransactionIDs:        []string{fmt.Sprintf("SYNTHETIC-TRANSACTION-%03d", sequence)},
			InvoiceNumber:         fmt.Sprintf("SYNTHETIC-INVOICE-%03d", sequence),
			ItemNames:             []string{fmt.Sprintf("Synthetic item %02d private label", sequence)},
			ItemDescriptions:      []string{fmt.Sprintf("Synthetic item description %02d private details", sequence)},
			Messages:              []string{fmt.Sprintf("Synthetic buyer message %02d private content", sequence)},
			EvidenceNotes:         []string{fmt.Sprintf("Synthetic evidence note %02d private content", sequence)},
			DocumentURLs:          []string{fmt.Sprintf("https://example.test/private-dispute-document-%02d", sequence)},
			ActionLinks:           []string{fmt.Sprintf("https://example.test/paypal/v1/customer/disputes/SYNTHETIC-DISPUTE-%03d/provide-evidence", sequence)},
		}
	}
	return items
}

func syntheticPayPalDisputeWorkflow(sequence int) (status, state, lifecycle string) {
	switch sequence % 5 {
	case 0:
		return "RESOLVED", "RESOLVED", "CHARGEBACK"
	case 1:
		return "WAITING_FOR_SELLER_RESPONSE", "REQUIRED_ACTION", "INQUIRY"
	case 2:
		return "WAITING_FOR_BUYER_RESPONSE", "REQUIRED_OTHER_PARTY_ACTION", "INQUIRY"
	case 3:
		return "UNDER_REVIEW", "UNDER_PAYPAL_REVIEW", "CHARGEBACK"
	default:
		return "OPEN", "OPEN_INQUIRIES", "INQUIRY"
	}
}
