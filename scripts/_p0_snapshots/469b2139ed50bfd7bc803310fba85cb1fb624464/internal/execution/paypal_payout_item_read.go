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
	PayPalPayoutItemShowOperation = "paypal.payouts.item.show.read"
	PayPalPayoutItemShowEndpoint  = "GET /v1/payments/payouts-item/{payout_item_id}"
	PayPalPayoutItemReadID        = "SYNTHETIC-PAYOUT-ITEM-001"
	PayPalPayoutItemReadTimeout   = 5 * time.Second
)

var (
	ErrPayPalPayoutItemPermission = errors.New("PayPal payout-item permission is invalid")
	ErrPayPalPayoutItemQuery      = errors.New("PayPal payout-item query is invalid")
	ErrPayPalPayoutItemNotFound   = errors.New("synthetic PayPal payout item was not found")
	ErrPayPalPayoutItemProvider   = errors.New("PayPal payout-item reader is unavailable")
	ErrPayPalPayoutItemResult     = errors.New("PayPal payout-item result is invalid")
	payPalSyntheticPayoutItemID   = regexp.MustCompile(`^SYNTHETIC-PAYOUT-ITEM-001$`)
)

type PayPalPayoutItemReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalPayoutItemReadQuery struct {
	PayoutItemID string
}

type PayPalPayoutItemProviderQuery struct {
	PayoutItemID string
}

// PayPalPayoutItemDetailRaw contains provider response fields so the projection can
// explicitly discard recipient identity, user notes, error text, and links.
type PayPalPayoutItemDetailRaw struct {
	PayoutItemID      string
	TransactionID     string
	ActivityID        string
	TransactionStatus string
	PayoutItemFee     PayPalPayoutMoneyRaw
	PayoutBatchID     string
	SenderBatchID     string
	Amount            PayPalPayoutMoneyRaw
	RecipientType     string
	RecipientWallet   string
	Purpose           string
	TimeProcessed     time.Time
	Receiver          string
	SenderItemID      string
	RecipientName     string
	Note              string
	ErrorMessage      string
	InformationLink   string
	Links             []string
}

type PayPalPayoutItemReadProvider interface {
	ShowPayoutItem(context.Context, PayPalPayoutItemProviderQuery) (PayPalPayoutItemDetailRaw, error)
}

type PayPalPayoutItemPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalPayoutItemDetail struct {
	PayoutItemID      string                    `json:"payout_item_id"`
	TransactionStatus string                    `json:"transaction_status"`
	Amount            PayPalPayoutAmountSummary `json:"amount"`
	Fee               PayPalPayoutAmountSummary `json:"payout_item_fee"`
	RecipientType     string                    `json:"recipient_type"`
	RecipientWallet   string                    `json:"recipient_wallet,omitempty"`
	TimeProcessed     *time.Time                `json:"time_processed,omitempty"`
}

type PayPalPayoutItemReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	PayoutItemID              string    `json:"payout_item_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalPayoutItemShowResponse struct {
	SyntheticOnly bool                              `json:"synthetic_only"`
	Permission    PayPalPayoutItemPermissionReceipt `json:"permission"`
	Item          PayPalPayoutItemDetail            `json:"item"`
	Receipt       PayPalPayoutItemReadReceipt       `json:"receipt"`
}

type PayPalPayoutItemReadService struct {
	provider PayPalPayoutItemReadProvider
	now      func() time.Time
}

func NewPayPalPayoutItemReadService(provider PayPalPayoutItemReadProvider) *PayPalPayoutItemReadService {
	return &PayPalPayoutItemReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalPayoutItemReadService() *PayPalPayoutItemReadService {
	return NewPayPalPayoutItemReadService(syntheticPayPalPayoutItemReadProvider{})
}

func (service *PayPalPayoutItemReadService) Show(
	ctx context.Context,
	query PayPalPayoutItemReadQuery,
	permission PayPalPayoutItemReadPermission,
) (PayPalPayoutItemShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemProvider
	}
	if permission.Operation != PayPalPayoutItemShowOperation || permission.ExactOAuthScope != PayPalPayoutsReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemPermission
	}
	if !payPalSyntheticPayoutItemID.MatchString(query.PayoutItemID) {
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemQuery
	}
	if ctx == nil {
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalPayoutItemReadTimeout)
	defer cancel()
	if err := readContext.Err(); err != nil {
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemProvider
	}
	raw, err := service.provider.ShowPayoutItem(readContext, PayPalPayoutItemProviderQuery{PayoutItemID: query.PayoutItemID})
	if err != nil {
		if errors.Is(err, ErrPayPalPayoutItemNotFound) {
			return PayPalPayoutItemShowResponse{}, err
		}
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemProvider
	}
	if err := readContext.Err(); err != nil {
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemProvider
	}
	item, err := summarizePayPalPayoutItem(raw, query.PayoutItemID)
	if err != nil {
		return PayPalPayoutItemShowResponse{}, err
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemProvider
	}
	queryDigest := payPalPayoutItemQueryDigest(query.PayoutItemID)
	resultBytes, err := json.Marshal(item)
	if err != nil {
		return PayPalPayoutItemShowResponse{}, ErrPayPalPayoutItemResult
	}
	resultHash := sha256.Sum256(resultBytes)
	receipt := newPayPalPayoutItemReadReceipt(query.PayoutItemID, queryDigest, hex.EncodeToString(resultHash[:]), createdAt)
	return PayPalPayoutItemShowResponse{
		SyntheticOnly: true,
		Permission: PayPalPayoutItemPermissionReceipt{
			Operation: PayPalPayoutItemShowOperation, ProviderOperation: PayPalPayoutItemShowEndpoint,
			ExactOAuthScope: PayPalPayoutsReadScope, ScopeDescription: PayPalPayoutsScopeDescription,
			Access: "read_only", OwnerConfirmed: true, LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Item: item, Receipt: receipt,
	}, nil
}

func summarizePayPalPayoutItem(raw PayPalPayoutItemDetailRaw, requestedID string) (PayPalPayoutItemDetail, error) {
	if raw.PayoutItemID != requestedID {
		return PayPalPayoutItemDetail{}, ErrPayPalPayoutItemResult
	}
	if _, ok := payPalPayoutItemStatuses[raw.TransactionStatus]; !ok || !validPayPalPayoutMoney(raw.Amount) || !validPayPalPayoutMoney(raw.PayoutItemFee) {
		return PayPalPayoutItemDetail{}, ErrPayPalPayoutItemResult
	}
	if raw.RecipientType != "EMAIL" && raw.RecipientType != "PHONE" && raw.RecipientType != "PAYPAL_ID" {
		return PayPalPayoutItemDetail{}, ErrPayPalPayoutItemResult
	}
	if raw.RecipientWallet != "" && raw.RecipientWallet != "PAYPAL" && raw.RecipientWallet != "VENMO" {
		return PayPalPayoutItemDetail{}, ErrPayPalPayoutItemResult
	}
	if !raw.TimeProcessed.IsZero() && raw.TimeProcessed.Year() < 2000 {
		return PayPalPayoutItemDetail{}, ErrPayPalPayoutItemResult
	}
	item := PayPalPayoutItemDetail{
		PayoutItemID: raw.PayoutItemID, TransactionStatus: raw.TransactionStatus,
		Amount:        PayPalPayoutAmountSummary{Currency: raw.Amount.Currency, Value: raw.Amount.Value},
		Fee:           PayPalPayoutAmountSummary{Currency: raw.PayoutItemFee.Currency, Value: raw.PayoutItemFee.Value},
		RecipientType: raw.RecipientType, RecipientWallet: raw.RecipientWallet,
	}
	if !raw.TimeProcessed.IsZero() {
		processed := raw.TimeProcessed.UTC()
		item.TimeProcessed = &processed
	}
	return item, nil
}

func payPalPayoutItemQueryDigest(itemID string) string {
	idHash := sha256.Sum256([]byte(itemID))
	canonical := fmt.Sprintf("bhg/paypal-payout-item-detail-query/v1\n%s\n%s", PayPalPayoutItemShowEndpoint, hex.EncodeToString(idHash[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalPayoutItemReadReceipt(itemID, queryDigest, resultDigest string, createdAt time.Time) PayPalPayoutItemReadReceipt {
	canonical, _ := json.Marshal(struct {
		Operation    string    `json:"operation"`
		PayoutItemID string    `json:"payout_item_id"`
		QueryDigest  string    `json:"query_sha256"`
		ResultDigest string    `json:"result_sha256"`
		CreatedAt    time.Time `json:"created_at"`
	}{PayPalPayoutItemShowOperation, itemID, queryDigest, resultDigest, createdAt})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalPayoutItemReadReceipt{
		ReceiptID: "ppir_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: createdAt,
		Operation: PayPalPayoutItemShowOperation, ProviderOperation: PayPalPayoutItemShowEndpoint,
		ExactOAuthScope: PayPalPayoutsReadScope, PayoutItemID: itemID, QuerySHA256: queryDigest, ResultSHA256: resultDigest,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalPayoutItemReadProvider struct{}

func (syntheticPayPalPayoutItemReadProvider) ShowPayoutItem(_ context.Context, query PayPalPayoutItemProviderQuery) (PayPalPayoutItemDetailRaw, error) {
	if query.PayoutItemID != PayPalPayoutItemReadID {
		return PayPalPayoutItemDetailRaw{}, ErrPayPalPayoutItemNotFound
	}
	return PayPalPayoutItemDetailRaw{
		PayoutItemID: PayPalPayoutItemReadID, TransactionID: "SYNTHETIC-TRANSACTION-PRIVATE-001", ActivityID: "SYNTHETIC-ACTIVITY-PRIVATE-001",
		TransactionStatus: "SUCCESS", PayoutItemFee: PayPalPayoutMoneyRaw{Currency: "USD", Value: "0.25"},
		PayoutBatchID: PayPalPayoutBatchSyntheticID, SenderBatchID: "synthetic-sender-batch-private",
		Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "42.50"}, RecipientType: "EMAIL", RecipientWallet: "PAYPAL", Purpose: "AWARDS",
		TimeProcessed: time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC), Receiver: "private-recipient@example.test", SenderItemID: "private-sender-item-id",
		RecipientName: "Synthetic Private Recipient", Note: "private payout note", ErrorMessage: "private provider error",
		InformationLink: "https://developer.paypal.com/private", Links: []string{"/cancel", "/self"},
	}, nil
}
