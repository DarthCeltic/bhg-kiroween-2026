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
	PayPalPayoutItemsListOperation = "paypal.payouts.items.list.read"
	PayPalPayoutItemsListEndpoint  = "GET /v1/payments/payouts/{id}"
	PayPalPayoutItemsListBatchID   = PayPalPayoutBatchSyntheticID
	PayPalPayoutItemsListMaxItems  = 10
	PayPalPayoutItemsListTimeout   = 5 * time.Second
)

var (
	ErrPayPalPayoutItemsListPermission = errors.New("PayPal payout-items list permission is invalid")
	ErrPayPalPayoutItemsListQuery      = errors.New("PayPal payout-items list query is invalid")
	ErrPayPalPayoutItemsListProvider   = errors.New("PayPal payout-items list reader is unavailable")
	ErrPayPalPayoutItemsListResult     = errors.New("PayPal payout-items list result is invalid")
	payPalPayoutListItemIDPattern      = regexp.MustCompile(`^SYNTHETIC-PAYOUT-ITEM-(?:00[1-9]|010)$`)
)

type PayPalPayoutItemsListPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalPayoutItemsListQuery struct {
	BatchID string
}

type PayPalPayoutItemsProviderQuery struct {
	BatchID      string
	MaximumItems int
}

type PayPalPayoutItemListRaw struct {
	ItemID          string
	Status          string
	Amount          PayPalPayoutMoneyRaw
	Fee             PayPalPayoutMoneyRaw
	RecipientType   string
	RecipientWallet string
	TimeProcessed   time.Time
	TransactionID   string
	ActivityID      string
	PayoutBatchID   string
	SenderBatchID   string
	Receiver        string
	SenderItemID    string
	RecipientName   string
	Note            string
	ErrorMessage    string
	InformationLink string
	Links           []string
}

type PayPalPayoutItemsProviderPage struct {
	BatchID string
	Items   []PayPalPayoutItemListRaw
}

type PayPalPayoutItemsListReadProvider interface {
	ListPayoutItems(context.Context, PayPalPayoutItemsProviderQuery) (PayPalPayoutItemsProviderPage, error)
}

type PayPalPayoutItemsListPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalPayoutItemListRow struct {
	Reference       string                    `json:"reference"`
	Status          string                    `json:"status"`
	Amount          PayPalPayoutAmountSummary `json:"amount"`
	Fee             PayPalPayoutAmountSummary `json:"fee"`
	RecipientType   string                    `json:"recipient_type"`
	RecipientWallet string                    `json:"recipient_wallet,omitempty"`
	TimeProcessed   *time.Time                `json:"time_processed,omitempty"`
}

type PayPalPayoutItemsListReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	BatchID                   string    `json:"batch_id"`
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

type PayPalPayoutItemsListResponse struct {
	SyntheticOnly bool                                   `json:"synthetic_only"`
	Permission    PayPalPayoutItemsListPermissionReceipt `json:"permission"`
	BatchID       string                                 `json:"batch_id"`
	Items         []PayPalPayoutItemListRow              `json:"items"`
	Receipt       PayPalPayoutItemsListReceipt           `json:"receipt"`
}

type PayPalPayoutItemsListReadService struct {
	provider PayPalPayoutItemsListReadProvider
	now      func() time.Time
}

func NewPayPalPayoutItemsListReadService(provider PayPalPayoutItemsListReadProvider) *PayPalPayoutItemsListReadService {
	return &PayPalPayoutItemsListReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalPayoutItemsListReadService() *PayPalPayoutItemsListReadService {
	return NewPayPalPayoutItemsListReadService(syntheticPayPalPayoutItemsListReadProvider{})
}

func (service *PayPalPayoutItemsListReadService) List(
	ctx context.Context,
	query PayPalPayoutItemsListQuery,
	permission PayPalPayoutItemsListPermission,
) (PayPalPayoutItemsListResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalPayoutItemsListResponse{}, ErrPayPalPayoutItemsListProvider
	}
	if permission.Operation != PayPalPayoutItemsListOperation || permission.ExactOAuthScope != PayPalPayoutsReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalPayoutItemsListResponse{}, ErrPayPalPayoutItemsListPermission
	}
	if query.BatchID != PayPalPayoutItemsListBatchID {
		return PayPalPayoutItemsListResponse{}, ErrPayPalPayoutItemsListQuery
	}
	if ctx == nil {
		return PayPalPayoutItemsListResponse{}, ErrPayPalPayoutItemsListProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalPayoutItemsListTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalPayoutItemsListResponse{}, ErrPayPalPayoutItemsListProvider
	}
	page, err := service.provider.ListPayoutItems(readContext, PayPalPayoutItemsProviderQuery{
		BatchID: query.BatchID, MaximumItems: PayPalPayoutItemsListMaxItems,
	})
	if err != nil || readContext.Err() != nil {
		return PayPalPayoutItemsListResponse{}, ErrPayPalPayoutItemsListProvider
	}
	rows, err := redactPayPalPayoutItemList(page, query.BatchID)
	if err != nil {
		return PayPalPayoutItemsListResponse{}, err
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return PayPalPayoutItemsListResponse{}, ErrPayPalPayoutItemsListProvider
	}
	queryDigest := payPalPayoutItemsListQueryDigest(query.BatchID)
	resultBytes, err := json.Marshal(struct {
		BatchID string                    `json:"batch_id"`
		Items   []PayPalPayoutItemListRow `json:"items"`
	}{query.BatchID, rows})
	if err != nil {
		return PayPalPayoutItemsListResponse{}, ErrPayPalPayoutItemsListResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	receipt := newPayPalPayoutItemsListReceipt(query.BatchID, queryDigest, resultDigest, len(rows), createdAt)
	return PayPalPayoutItemsListResponse{
		SyntheticOnly: true,
		Permission: PayPalPayoutItemsListPermissionReceipt{
			Operation: PayPalPayoutItemsListOperation, ProviderOperation: PayPalPayoutItemsListEndpoint,
			ExactOAuthScope: PayPalPayoutsReadScope, ScopeDescription: PayPalPayoutsScopeDescription,
			Access: "read_only", OwnerConfirmed: true, LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		BatchID: query.BatchID, Items: rows, Receipt: receipt,
	}, nil
}

func redactPayPalPayoutItemList(page PayPalPayoutItemsProviderPage, requestedBatchID string) ([]PayPalPayoutItemListRow, error) {
	if page.BatchID != requestedBatchID || len(page.Items) > PayPalPayoutItemsListMaxItems {
		return nil, ErrPayPalPayoutItemsListResult
	}
	rows := make([]PayPalPayoutItemListRow, 0, len(page.Items))
	seenIDs := make(map[string]struct{}, len(page.Items))
	seenReferences := make(map[string]struct{}, len(page.Items))
	for _, raw := range page.Items {
		if !payPalPayoutListItemIDPattern.MatchString(raw.ItemID) {
			return nil, ErrPayPalPayoutItemsListResult
		}
		if _, duplicate := seenIDs[raw.ItemID]; duplicate {
			return nil, ErrPayPalPayoutItemsListResult
		}
		if _, ok := payPalPayoutItemStatuses[raw.Status]; !ok || !validPayPalPayoutMoney(raw.Amount) || !validPayPalPayoutMoney(raw.Fee) {
			return nil, ErrPayPalPayoutItemsListResult
		}
		if raw.RecipientType != "EMAIL" && raw.RecipientType != "PHONE" && raw.RecipientType != "PAYPAL_ID" {
			return nil, ErrPayPalPayoutItemsListResult
		}
		if raw.RecipientWallet != "" && raw.RecipientWallet != "PAYPAL" && raw.RecipientWallet != "VENMO" {
			return nil, ErrPayPalPayoutItemsListResult
		}
		row := PayPalPayoutItemListRow{
			Reference: payPalPayoutItemListReference(raw.ItemID), Status: raw.Status,
			Amount:        PayPalPayoutAmountSummary{Currency: raw.Amount.Currency, Value: raw.Amount.Value},
			Fee:           PayPalPayoutAmountSummary{Currency: raw.Fee.Currency, Value: raw.Fee.Value},
			RecipientType: raw.RecipientType, RecipientWallet: raw.RecipientWallet,
		}
		if !raw.TimeProcessed.IsZero() {
			processed := raw.TimeProcessed.UTC()
			row.TimeProcessed = &processed
		}
		if _, duplicate := seenReferences[row.Reference]; duplicate {
			return nil, ErrPayPalPayoutItemsListResult
		}
		seenIDs[raw.ItemID] = struct{}{}
		seenReferences[row.Reference] = struct{}{}
		rows = append(rows, row)
	}
	return rows, nil
}

func payPalPayoutItemListReference(itemID string) string {
	hash := sha256.Sum256([]byte("bhg/paypal-payout-item-list-reference/v1\n" + itemID))
	return "ppitem_" + hex.EncodeToString(hash[:8])
}

func payPalPayoutItemsListQueryDigest(batchID string) string {
	idHash := sha256.Sum256([]byte(batchID))
	canonical := fmt.Sprintf("bhg/paypal-payout-items-list-query/v1\n%s\n%s\n%d", PayPalPayoutItemsListEndpoint, hex.EncodeToString(idHash[:]), PayPalPayoutItemsListMaxItems)
	queryHash := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(queryHash[:])
}

func newPayPalPayoutItemsListReceipt(batchID, queryDigest, resultDigest string, itemCount int, createdAt time.Time) PayPalPayoutItemsListReceipt {
	canonical, _ := json.Marshal(struct {
		Operation    string    `json:"operation"`
		BatchID      string    `json:"batch_id"`
		QueryDigest  string    `json:"query_sha256"`
		ResultDigest string    `json:"result_sha256"`
		ItemCount    int       `json:"item_count"`
		CreatedAt    time.Time `json:"created_at"`
	}{PayPalPayoutItemsListOperation, batchID, queryDigest, resultDigest, itemCount, createdAt})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalPayoutItemsListReceipt{
		ReceiptID: "ppil_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: createdAt,
		Operation: PayPalPayoutItemsListOperation, ProviderOperation: PayPalPayoutItemsListEndpoint,
		ExactOAuthScope: PayPalPayoutsReadScope, BatchID: batchID, QuerySHA256: queryDigest, ResultSHA256: resultDigest,
		ItemCount: itemCount, MaximumItems: PayPalPayoutItemsListMaxItems, ProviderAttempts: 1,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalPayoutItemsListReadProvider struct{}

func (syntheticPayPalPayoutItemsListReadProvider) ListPayoutItems(_ context.Context, query PayPalPayoutItemsProviderQuery) (PayPalPayoutItemsProviderPage, error) {
	if query.BatchID != PayPalPayoutItemsListBatchID || query.MaximumItems != PayPalPayoutItemsListMaxItems {
		return PayPalPayoutItemsProviderPage{}, ErrPayPalPayoutItemsListQuery
	}
	return PayPalPayoutItemsProviderPage{
		BatchID: PayPalPayoutItemsListBatchID,
		Items: []PayPalPayoutItemListRaw{
			{
				ItemID: "SYNTHETIC-PAYOUT-ITEM-001", Status: "SUCCESS", Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "42.50"},
				Fee: PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.25"}, RecipientType: "EMAIL", RecipientWallet: "PAYPAL",
				TimeProcessed: time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC), TransactionID: "private-transaction-1", ActivityID: "private-activity-1",
				PayoutBatchID: PayPalPayoutItemsListBatchID, SenderBatchID: "private-sender-batch", Receiver: "person1@example.test", SenderItemID: "private-sender-item-1",
				RecipientName: "Synthetic Recipient One", Note: "private payout note one", ErrorMessage: "private provider error one", InformationLink: "https://example.test/private", Links: []string{"/cancel"},
			},
			{
				ItemID: "SYNTHETIC-PAYOUT-ITEM-002", Status: "PENDING", Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "18.00"},
				Fee: PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.00"}, RecipientType: "PHONE", RecipientWallet: "PAYPAL",
				PayoutBatchID: PayPalPayoutItemsListBatchID, SenderBatchID: "private-sender-batch", Receiver: "+15555550102", SenderItemID: "private-sender-item-2",
				RecipientName: "Synthetic Recipient Two", Note: "private payout note two", ErrorMessage: "private provider error two", Links: []string{"/self"},
			},
			{
				ItemID: "SYNTHETIC-PAYOUT-ITEM-003", Status: "FAILED", Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "75.00"},
				Fee: PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.00"}, RecipientType: "PAYPAL_ID", RecipientWallet: "VENMO",
				PayoutBatchID: PayPalPayoutItemsListBatchID, SenderBatchID: "private-sender-batch", Receiver: "synthetic-paypal-id-private", SenderItemID: "private-sender-item-3",
				RecipientName: "Synthetic Recipient Three", Note: "private payout note three", ErrorMessage: "private provider error three", Links: []string{"/details"},
			},
		},
	}, nil
}
