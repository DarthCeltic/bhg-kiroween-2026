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
	PayPalReferencedPayoutItemShowOperation = "paypal.referenced_payouts.item.show.read"
	PayPalReferencedPayoutItemShowEndpoint  = "GET /v1/payments/referenced-payouts-items/{payouts_item_id}"
	PayPalReferencedPayoutItemReadScope     = "https://uri.paypal.com/services/payments/referenced-payouts-items/read"
	PayPalReferencedPayoutItemID            = "SYNTHETIC-REFERENCED-PAYOUT-ITEM-001"
	PayPalReferencedPayoutReadTimeout       = 5 * time.Second
)

var (
	ErrPayPalReferencedPayoutPermission = errors.New("PayPal referenced-payout permission is invalid")
	ErrPayPalReferencedPayoutQuery      = errors.New("PayPal referenced-payout query is invalid")
	ErrPayPalReferencedPayoutProvider   = errors.New("PayPal referenced-payout reader is unavailable")
	ErrPayPalReferencedPayoutResult     = errors.New("PayPal referenced-payout result is invalid")
	payPalReferencedPayoutItemIDPattern = regexp.MustCompile(`^SYNTHETIC-REFERENCED-PAYOUT-ITEM-001$`)
)

// PayPalReferencedPayoutReadPermission is a per-read local consent assertion.
// It is not evidence that a connected PayPal app has this permission.
type PayPalReferencedPayoutReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalReferencedPayoutReadQuery struct {
	PayoutItemID string
}

type paypalReferencedPayoutProviderQuery struct {
	PayoutItemID string
}

// PayPalReferencedPayoutRaw models upstream fields, including fields that the
// public projection deliberately discards.
type paypalReferencedPayoutRaw struct {
	PayoutItemID      string
	Status            string
	ReferenceType     string
	ReferenceID       string
	Amount            PayPalPayoutMoneyRaw
	PayoutTransaction string
	PayoutDestination string
	PayeeID           string
	PayeeEmail        string
	PayeeName         string
	Note              string
	ErrorMessage      string
	ProcessingDetails string
	Links             []string
	TimeCreated       time.Time
	TimeLastUpdated   time.Time
}

type paypalReferencedPayoutReadProvider interface {
	ShowReferencedPayoutItem(context.Context, paypalReferencedPayoutProviderQuery) (paypalReferencedPayoutRaw, error)
}

type PayPalReferencedPayoutPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalReferencedPayoutItemDetail contains only the allowlisted synthetic
// status, amount, and a one-way fingerprint for the source reference.
type PayPalReferencedPayoutItemDetail struct {
	PayoutItemID         string                    `json:"payout_item_id"`
	Status               string                    `json:"status"`
	ReferenceType        string                    `json:"reference_type"`
	ReferenceFingerprint string                    `json:"reference_fingerprint"`
	Amount               PayPalPayoutAmountSummary `json:"amount"`
	TimeCreated          *time.Time                `json:"time_created,omitempty"`
	TimeLastUpdated      *time.Time                `json:"time_last_updated,omitempty"`
}

type PayPalReferencedPayoutReadReceipt struct {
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

type PayPalReferencedPayoutShowResponse struct {
	SyntheticOnly bool                                    `json:"synthetic_only"`
	Permission    PayPalReferencedPayoutPermissionReceipt `json:"permission"`
	Item          PayPalReferencedPayoutItemDetail        `json:"item"`
	Receipt       PayPalReferencedPayoutReadReceipt       `json:"receipt"`
}

type PayPalReferencedPayoutReadService struct {
	provider paypalReferencedPayoutReadProvider
	now      func() time.Time
}

func newPayPalReferencedPayoutReadService(provider paypalReferencedPayoutReadProvider) *PayPalReferencedPayoutReadService {
	return &PayPalReferencedPayoutReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalReferencedPayoutReadService installs only a deterministic
// in-process fixture; it never reads credentials or contacts PayPal.
func NewSyntheticPayPalReferencedPayoutReadService() *PayPalReferencedPayoutReadService {
	return newPayPalReferencedPayoutReadService(syntheticPayPalReferencedPayoutReadProvider{})
}

func (service *PayPalReferencedPayoutReadService) Show(
	ctx context.Context,
	query PayPalReferencedPayoutReadQuery,
	permission PayPalReferencedPayoutReadPermission,
) (PayPalReferencedPayoutShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalReferencedPayoutShowResponse{}, ErrPayPalReferencedPayoutProvider
	}
	if permission.Operation != PayPalReferencedPayoutItemShowOperation || permission.ExactOAuthScope != PayPalReferencedPayoutItemReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalReferencedPayoutShowResponse{}, ErrPayPalReferencedPayoutPermission
	}
	if !payPalReferencedPayoutItemIDPattern.MatchString(query.PayoutItemID) {
		return PayPalReferencedPayoutShowResponse{}, ErrPayPalReferencedPayoutQuery
	}
	if ctx == nil {
		return PayPalReferencedPayoutShowResponse{}, ErrPayPalReferencedPayoutProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalReferencedPayoutReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalReferencedPayoutShowResponse{}, ErrPayPalReferencedPayoutProvider
	}
	raw, err := service.provider.ShowReferencedPayoutItem(readContext, paypalReferencedPayoutProviderQuery{PayoutItemID: query.PayoutItemID})
	if err != nil || readContext.Err() != nil {
		return PayPalReferencedPayoutShowResponse{}, ErrPayPalReferencedPayoutProvider
	}
	item, err := summarizePayPalReferencedPayout(raw, query.PayoutItemID)
	if err != nil {
		return PayPalReferencedPayoutShowResponse{}, err
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return PayPalReferencedPayoutShowResponse{}, ErrPayPalReferencedPayoutProvider
	}
	queryDigest := payPalReferencedPayoutQueryDigest(query.PayoutItemID)
	resultBytes, err := json.Marshal(item)
	if err != nil {
		return PayPalReferencedPayoutShowResponse{}, ErrPayPalReferencedPayoutResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	resultDigestHex := hex.EncodeToString(resultDigest[:])
	return PayPalReferencedPayoutShowResponse{
		SyntheticOnly: true,
		Permission: PayPalReferencedPayoutPermissionReceipt{
			Operation: PayPalReferencedPayoutItemShowOperation, ProviderOperation: PayPalReferencedPayoutItemShowEndpoint,
			ExactOAuthScope: PayPalReferencedPayoutItemReadScope, Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Item: item, Receipt: newPayPalReferencedPayoutReadReceipt(query.PayoutItemID, queryDigest, resultDigestHex, createdAt),
	}, nil
}

func summarizePayPalReferencedPayout(raw paypalReferencedPayoutRaw, requestedID string) (PayPalReferencedPayoutItemDetail, error) {
	if raw.PayoutItemID != requestedID || raw.Status != "PENDING" && raw.Status != "PROCESSING" && raw.Status != "COMPLETED" && raw.Status != "FAILED" ||
		raw.ReferenceType != "TRANSACTION_ID" || raw.ReferenceID == "" || !validPayPalPayoutMoney(raw.Amount) {
		return PayPalReferencedPayoutItemDetail{}, ErrPayPalReferencedPayoutResult
	}
	if !raw.TimeCreated.IsZero() && raw.TimeCreated.Year() < 2000 || !raw.TimeLastUpdated.IsZero() && raw.TimeLastUpdated.Year() < 2000 {
		return PayPalReferencedPayoutItemDetail{}, ErrPayPalReferencedPayoutResult
	}
	refHash := sha256.Sum256([]byte("bhg/paypal-referenced-payout-reference/v1\n" + raw.ReferenceID))
	item := PayPalReferencedPayoutItemDetail{
		PayoutItemID: raw.PayoutItemID, Status: raw.Status, ReferenceType: raw.ReferenceType,
		ReferenceFingerprint: hex.EncodeToString(refHash[:8]),
		Amount:               PayPalPayoutAmountSummary{Currency: raw.Amount.Currency, Value: raw.Amount.Value},
	}
	if !raw.TimeCreated.IsZero() {
		created := raw.TimeCreated.UTC()
		item.TimeCreated = &created
	}
	if !raw.TimeLastUpdated.IsZero() {
		updated := raw.TimeLastUpdated.UTC()
		item.TimeLastUpdated = &updated
	}
	if item.TimeCreated != nil && item.TimeLastUpdated != nil && item.TimeLastUpdated.Before(*item.TimeCreated) {
		return PayPalReferencedPayoutItemDetail{}, ErrPayPalReferencedPayoutResult
	}
	return item, nil
}

func payPalReferencedPayoutQueryDigest(itemID string) string {
	idHash := sha256.Sum256([]byte(itemID))
	canonical := fmt.Sprintf("bhg/paypal-referenced-payout-detail-query/v1\n%s\n%s", PayPalReferencedPayoutItemShowEndpoint, hex.EncodeToString(idHash[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalReferencedPayoutReadReceipt(itemID, queryDigest, resultDigest string, createdAt time.Time) PayPalReferencedPayoutReadReceipt {
	canonical, _ := json.Marshal(struct {
		Operation    string    `json:"operation"`
		PayoutItemID string    `json:"payout_item_id"`
		QueryDigest  string    `json:"query_sha256"`
		ResultDigest string    `json:"result_sha256"`
		CreatedAt    time.Time `json:"created_at"`
	}{PayPalReferencedPayoutItemShowOperation, itemID, queryDigest, resultDigest, createdAt})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalReferencedPayoutReadReceipt{
		ReceiptID: "pprp_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: createdAt,
		Operation: PayPalReferencedPayoutItemShowOperation, ProviderOperation: PayPalReferencedPayoutItemShowEndpoint,
		ExactOAuthScope: PayPalReferencedPayoutItemReadScope, PayoutItemID: itemID,
		QuerySHA256: queryDigest, ResultSHA256: resultDigest, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalReferencedPayoutReadProvider struct{}

func (syntheticPayPalReferencedPayoutReadProvider) ShowReferencedPayoutItem(_ context.Context, query paypalReferencedPayoutProviderQuery) (paypalReferencedPayoutRaw, error) {
	if query.PayoutItemID != PayPalReferencedPayoutItemID {
		return paypalReferencedPayoutRaw{}, ErrPayPalReferencedPayoutQuery
	}
	return paypalReferencedPayoutRaw{
		PayoutItemID: PayPalReferencedPayoutItemID, Status: "COMPLETED", ReferenceType: "TRANSACTION_ID",
		ReferenceID: "SYNTHETIC-CAPTURE-PRIVATE-001", Amount: PayPalPayoutMoneyRaw{Currency: "USD", Value: "42.50"},
		PayoutTransaction: "private-payout-transaction", PayoutDestination: "private-payee-destination", PayeeID: "private-payee-id",
		PayeeEmail: "synthetic-payee@example.test", PayeeName: "Synthetic Private Payee", Note: "private note",
		ErrorMessage: "private provider error", ProcessingDetails: "private diagnostic", Links: []string{"/self", "/release"},
		TimeCreated: time.Date(2026, 11, 1, 14, 59, 0, 0, time.UTC), TimeLastUpdated: time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC),
	}, nil
}
