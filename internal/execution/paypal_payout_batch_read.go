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
	// PayPalPayoutBatchShowOperation is the local synthetic batch detail operation.
	PayPalPayoutBatchShowOperation = "paypal.payouts.batch.show.read"
	// PayPalPayoutBatchShowEndpoint is PayPal's documented batch detail endpoint.
	PayPalPayoutBatchShowEndpoint = "GET /v1/payments/payouts/{id}"
	// PayPalPayoutsReadScope is PayPal's documented payout scope.
	PayPalPayoutsReadScope = "https://uri.paypal.com/payments/payouts"
	// PayPalPayoutsScopeDescription is the scope label in PayPal's API reference.
	PayPalPayoutsScopeDescription = "Payout to a list of recipients"
	// PayPalPayoutBatchMaxItems bounds the local item-status summary.
	PayPalPayoutBatchMaxItems = 10
	PayPalPayoutBatchTimeout  = 10 * time.Second
)

const PayPalPayoutBatchSyntheticID = "SYNTHETIC-PAYOUT-BATCH-001"

var (
	ErrPayPalPayoutBatchPermission = errors.New("PayPal payout batch permission is invalid")
	ErrPayPalPayoutBatchQuery      = errors.New("PayPal payout batch query is invalid")
	ErrPayPalPayoutBatchNotFound   = errors.New("synthetic PayPal payout batch was not found")
	ErrPayPalPayoutBatchProvider   = errors.New("PayPal payout batch provider is unavailable")
	ErrPayPalPayoutBatchResult     = errors.New("PayPal payout batch result is invalid")
)

var (
	payPalPayoutBatchIDPattern = regexp.MustCompile(`^SYNTHETIC-PAYOUT-BATCH-001$`)
	payPalPayoutItemIDPattern  = regexp.MustCompile(`^SYNTHETIC-PAYOUT-ITEM-(?:00[1-9]|010)$`)
	payPalPayoutMoneyPattern   = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
	payPalPayoutCurrency       = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalPayoutBatchStatuses  = map[string]struct{}{
		"DENIED": {}, "PENDING": {}, "PROCESSING": {}, "SUCCESS": {}, "CANCELED": {},
	}
	payPalPayoutItemStatuses = map[string]struct{}{
		"SUCCESS": {}, "FAILED": {}, "PENDING": {}, "UNCLAIMED": {}, "RETURNED": {},
		"ONHOLD": {}, "BLOCKED": {}, "REFUNDED": {}, "REVERSED": {},
	}
)

// PayPalPayoutBatchReadPermission binds the local preview to one exact operation,
// the documented OAuth scope, read-only intent, and owner confirmation.
type PayPalPayoutBatchReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalPayoutBatchShowQuery struct {
	BatchID string
}

type PayPalPayoutBatchShowProviderQuery struct {
	BatchID string
}

type PayPalPayoutMoneyRaw struct {
	Currency string
	Value    string
}

// PayPalPayoutBatchRaw models provider data. Recipient and message fields are
// present only to prove the public projection omits them.
type PayPalPayoutBatchRaw struct {
	BatchID       string
	Status        string
	TimeCreated   time.Time
	TimeCompleted *time.Time
	Amount        PayPalPayoutMoneyRaw
	Fees          PayPalPayoutMoneyRaw
	SenderBatchID string
	RecipientType string
	EmailSubject  string
	EmailMessage  string
	Items         []PayPalPayoutItemRaw
	Links         []string
}

type PayPalPayoutItemRaw struct {
	ItemID        string
	Status        string
	TransactionID string
	Receiver      string
	SenderItemID  string
	RecipientName string
	Note          string
	Email         string
	ErrorMessage  string
	Links         []string
}

type paypalPayoutBatchReadProvider interface {
	ShowPayoutBatch(context.Context, PayPalPayoutBatchShowProviderQuery) (PayPalPayoutBatchRaw, error)
}

type PayPalPayoutBatchPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalPayoutAmountSummary struct {
	Currency string `json:"currency"`
	Value    string `json:"value"`
}

type PayPalPayoutItemStatusCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

// PayPalPayoutBatchSummary is an allowlisted aggregate. Recipient identities,
// transaction identifiers, messages, errors, and provider links are excluded.
type PayPalPayoutBatchSummary struct {
	BatchID       string                        `json:"batch_id"`
	Label         string                        `json:"label"`
	Status        string                        `json:"status"`
	TimeCreated   time.Time                     `json:"time_created"`
	TimeCompleted *time.Time                    `json:"time_completed,omitempty"`
	Amount        PayPalPayoutAmountSummary     `json:"amount"`
	Fees          PayPalPayoutAmountSummary     `json:"fees"`
	ItemCount     int                           `json:"item_count"`
	StatusCounts  []PayPalPayoutItemStatusCount `json:"item_status_counts"`
}

type PayPalPayoutBatchReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ItemCount                 int       `json:"item_count"`
	MaximumItems              int       `json:"maximum_items"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalPayoutBatchShowResponse struct {
	SyntheticOnly bool                               `json:"synthetic_only"`
	Permission    PayPalPayoutBatchPermissionReceipt `json:"permission"`
	Batch         PayPalPayoutBatchSummary           `json:"batch"`
	Receipt       PayPalPayoutBatchReadReceipt       `json:"receipt"`
}

type PayPalPayoutBatchReadService struct {
	provider paypalPayoutBatchReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalPayoutBatchReadService exposes only a deterministic local
// fixture. It does not read credentials, create a network client, or contact PayPal.
func NewSyntheticPayPalPayoutBatchReadService() *PayPalPayoutBatchReadService {
	return &PayPalPayoutBatchReadService{
		provider: syntheticPayPalPayoutBatchReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalPayoutBatchReadService) Show(
	ctx context.Context,
	query PayPalPayoutBatchShowQuery,
	permission PayPalPayoutBatchReadPermission,
) (PayPalPayoutBatchShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalPayoutBatchShowResponse{}, ErrPayPalPayoutBatchProvider
	}
	if permission.Operation != PayPalPayoutBatchShowOperation || permission.ExactOAuthScope != PayPalPayoutsReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalPayoutBatchShowResponse{}, ErrPayPalPayoutBatchPermission
	}
	if !payPalPayoutBatchIDPattern.MatchString(query.BatchID) {
		return PayPalPayoutBatchShowResponse{}, ErrPayPalPayoutBatchQuery
	}

	readCtx, cancel := context.WithTimeout(ctx, PayPalPayoutBatchTimeout)
	defer cancel()
	if err := readCtx.Err(); err != nil {
		return PayPalPayoutBatchShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalPayoutBatchProvider, err)
	}
	raw, err := service.provider.ShowPayoutBatch(readCtx, PayPalPayoutBatchShowProviderQuery{BatchID: query.BatchID})
	if err != nil {
		if errors.Is(err, ErrPayPalPayoutBatchNotFound) {
			return PayPalPayoutBatchShowResponse{}, err
		}
		return PayPalPayoutBatchShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalPayoutBatchProvider, err)
	}
	if err := readCtx.Err(); err != nil {
		return PayPalPayoutBatchShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalPayoutBatchProvider, err)
	}
	batch, err := summarizePayPalPayoutBatch(raw, query.BatchID)
	if err != nil {
		return PayPalPayoutBatchShowResponse{}, err
	}
	resultDigest, err := json.Marshal(batch)
	if err != nil {
		return PayPalPayoutBatchShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalPayoutBatchResult, err)
	}
	createdAt := service.now().UTC()
	queryHash := payPalPayoutBatchQueryDigest(query)
	resultHash := sha256.Sum256(resultDigest)
	receipt := newPayPalPayoutBatchReadReceipt(queryHash, hex.EncodeToString(resultHash[:]), len(raw.Items), createdAt)
	return PayPalPayoutBatchShowResponse{
		SyntheticOnly: true,
		Permission: PayPalPayoutBatchPermissionReceipt{
			Operation: PayPalPayoutBatchShowOperation, ProviderOperation: PayPalPayoutBatchShowEndpoint,
			ExactOAuthScope: PayPalPayoutsReadScope, ScopeDescription: PayPalPayoutsScopeDescription,
			Access: "read_only", OwnerConfirmed: true, LocalExecution: "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Batch: batch, Receipt: receipt,
	}, nil
}

func summarizePayPalPayoutBatch(raw PayPalPayoutBatchRaw, requestedID string) (PayPalPayoutBatchSummary, error) {
	if raw.BatchID != requestedID {
		return PayPalPayoutBatchSummary{}, ErrPayPalPayoutBatchResult
	}
	if _, ok := payPalPayoutBatchStatuses[raw.Status]; !ok || raw.TimeCreated.IsZero() ||
		!validPayPalPayoutMoney(raw.Amount) || !validPayPalPayoutMoney(raw.Fees) ||
		len(raw.Items) > PayPalPayoutBatchMaxItems {
		return PayPalPayoutBatchSummary{}, ErrPayPalPayoutBatchResult
	}
	if raw.TimeCompleted != nil && (raw.TimeCompleted.IsZero() || raw.TimeCompleted.Before(raw.TimeCreated)) {
		return PayPalPayoutBatchSummary{}, ErrPayPalPayoutBatchResult
	}
	counts := map[string]int{}
	seen := map[string]struct{}{}
	for _, item := range raw.Items {
		if !payPalPayoutItemIDPattern.MatchString(item.ItemID) {
			return PayPalPayoutBatchSummary{}, ErrPayPalPayoutBatchResult
		}
		if _, duplicate := seen[item.ItemID]; duplicate {
			return PayPalPayoutBatchSummary{}, ErrPayPalPayoutBatchResult
		}
		if _, ok := payPalPayoutItemStatuses[item.Status]; !ok {
			return PayPalPayoutBatchSummary{}, ErrPayPalPayoutBatchResult
		}
		seen[item.ItemID] = struct{}{}
		counts[item.Status]++
	}
	statusCounts := make([]PayPalPayoutItemStatusCount, 0, len(counts))
	for status, count := range counts {
		statusCounts = append(statusCounts, PayPalPayoutItemStatusCount{Status: status, Count: count})
	}
	sort.Slice(statusCounts, func(i, j int) bool { return statusCounts[i].Status < statusCounts[j].Status })
	return PayPalPayoutBatchSummary{
		BatchID: raw.BatchID, Label: "Payout batch 01", Status: raw.Status,
		TimeCreated: raw.TimeCreated.UTC(), TimeCompleted: utcPayPalPayoutTime(raw.TimeCompleted),
		Amount:    PayPalPayoutAmountSummary{Currency: raw.Amount.Currency, Value: raw.Amount.Value},
		Fees:      PayPalPayoutAmountSummary{Currency: raw.Fees.Currency, Value: raw.Fees.Value},
		ItemCount: len(raw.Items), StatusCounts: statusCounts,
	}, nil
}

func validPayPalPayoutMoney(amount PayPalPayoutMoneyRaw) bool {
	return payPalPayoutCurrency.MatchString(amount.Currency) && payPalPayoutMoneyPattern.MatchString(amount.Value)
}

func utcPayPalPayoutTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	stamp := value.UTC()
	return &stamp
}

func payPalPayoutBatchQueryDigest(query PayPalPayoutBatchShowQuery) string {
	idDigest := sha256.Sum256([]byte("bhg/paypal-payout-batch-query-id/v1\n" + query.BatchID))
	canonical := fmt.Sprintf("bhg/paypal-payout-batch-show-query/v1\n%s\n%s", PayPalPayoutBatchShowEndpoint, hex.EncodeToString(idDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalPayoutBatchReadReceipt(queryHash, resultHash string, itemCount int, createdAt time.Time) PayPalPayoutBatchReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-payout-batch-read-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%d\n%d\n%s",
		PayPalPayoutBatchShowOperation, PayPalPayoutBatchShowEndpoint, PayPalPayoutsReadScope,
		queryHash, resultHash, itemCount, PayPalPayoutBatchMaxItems, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalPayoutBatchReadReceipt{
		ReceiptID: "ppr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalPayoutBatchShowOperation, ProviderOperation: PayPalPayoutBatchShowEndpoint,
		ExactOAuthScope: PayPalPayoutsReadScope, QuerySHA256: queryHash, ResultSHA256: resultHash,
		ItemCount: itemCount, MaximumItems: PayPalPayoutBatchMaxItems, ProviderAttempts: 1,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalPayoutBatchReadProvider struct{}

func (syntheticPayPalPayoutBatchReadProvider) ShowPayoutBatch(
	_ context.Context,
	query PayPalPayoutBatchShowProviderQuery,
) (PayPalPayoutBatchRaw, error) {
	if query.BatchID != PayPalPayoutBatchSyntheticID {
		return PayPalPayoutBatchRaw{}, ErrPayPalPayoutBatchNotFound
	}
	created := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	completed := created.Add(4 * time.Minute)
	return PayPalPayoutBatchRaw{
		BatchID: query.BatchID, Status: "PROCESSING", TimeCreated: created, TimeCompleted: &completed,
		Amount:        PayPalPayoutMoneyRaw{Currency: "USD", Value: "135.00"},
		Fees:          PayPalPayoutMoneyRaw{Currency: "USD", Value: "2.40"},
		SenderBatchID: "SYNTHETIC-SENDER-BATCH-001", RecipientType: "EMAIL",
		EmailSubject: "synthetic payout subject", EmailMessage: "synthetic private payout message",
		Items: []PayPalPayoutItemRaw{
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-001", Status: "SUCCESS", TransactionID: "SYNTHETIC-TXN-001", Receiver: "recipient-one@example.test", SenderItemID: "synthetic-item-one", RecipientName: "Synthetic Recipient One", Note: "private note one", Email: "recipient-one@example.test", Links: []string{"https://example.test/item/one"}},
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-002", Status: "PENDING", TransactionID: "SYNTHETIC-TXN-002", Receiver: "recipient-two@example.test", SenderItemID: "synthetic-item-two", RecipientName: "Synthetic Recipient Two", Note: "private note two", Email: "recipient-two@example.test", Links: []string{"https://example.test/item/two"}},
			{ItemID: "SYNTHETIC-PAYOUT-ITEM-003", Status: "FAILED", TransactionID: "SYNTHETIC-TXN-003", Receiver: "recipient-three@example.test", SenderItemID: "synthetic-item-three", RecipientName: "Synthetic Recipient Three", Note: "private note three", ErrorMessage: "synthetic internal error", Email: "recipient-three@example.test", Links: []string{"https://example.test/item/three"}},
		},
		Links: []string{"https://example.test/paypal/payouts/SYNTHETIC-PAYOUT-BATCH-001"},
	}, nil
}
