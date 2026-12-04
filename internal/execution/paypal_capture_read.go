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
	PayPalCaptureShowOperation               = "paypal.payments.captures.show.read"
	PayPalCaptureShowEndpoint                = "GET /v2/payments/captures/{capture_id}"
	PayPalPaymentAuthCaptureScope            = "https://uri.paypal.com/services/payments/payment/authcapture"
	PayPalPaymentAuthCaptureScopeDescription = "Permission to do non-real time payments like capture on authorization"
	PayPalCaptureReadTimeout                 = 10 * time.Second
)

const PayPalCaptureSyntheticID = "SYNTHETIC-CAPTURE-001"

var (
	ErrPayPalCapturePermission = errors.New("PayPal capture permission is invalid")
	ErrPayPalCaptureQuery      = errors.New("PayPal capture query is invalid")
	ErrPayPalCaptureNotFound   = errors.New("synthetic PayPal capture was not found")
	ErrPayPalCaptureProvider   = errors.New("PayPal capture provider is unavailable")
	ErrPayPalCaptureResult     = errors.New("PayPal capture result is invalid")
)

var (
	payPalCaptureIDPattern       = regexp.MustCompile(`^SYNTHETIC-CAPTURE-001$`)
	payPalCaptureMoneyPattern    = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
	payPalCaptureCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalCaptureStatuses        = map[string]struct{}{
		"COMPLETED": {}, "PENDING": {}, "DECLINED": {}, "PARTIALLY_REFUNDED": {}, "REFUNDED": {},
	}
	payPalSellerProtectionStatuses = map[string]struct{}{
		"ELIGIBLE": {}, "PARTIALLY_ELIGIBLE": {}, "NOT_ELIGIBLE": {},
	}
)

// PayPalCaptureReadPermission binds the local preview to one exact operation,
// the documented OAuth scope, read-only intent, and explicit owner confirmation.
type PayPalCaptureReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalCaptureShowQuery struct{ CaptureID string }
type PayPalCaptureShowProviderQuery struct{ CaptureID string }
type PayPalCaptureRawMoney struct {
	CurrencyCode string
	Value        string
}

// PayPalCaptureRaw models response data. Payer/payee identifiers, invoice/order
// IDs, protection categories, and provider links are deliberately omitted from
// the public projection.
type PayPalCaptureRaw struct {
	CaptureID                  string
	Status                     string
	Amount                     PayPalCaptureRawMoney
	FinalCapture               bool
	SellerProtectionStatus     string
	SellerProtectionCategories []string
	GrossAmount                PayPalCaptureRawMoney
	PayPalFee                  PayPalCaptureRawMoney
	NetAmount                  PayPalCaptureRawMoney
	InvoiceID                  string
	OrderID                    string
	AuthorizationID            string
	PayeeEmail                 string
	MerchantID                 string
	CreateTime                 time.Time
	UpdateTime                 time.Time
	Links                      []string
}

type paypalCaptureReadProvider interface {
	ShowCapture(context.Context, PayPalCaptureShowProviderQuery) (PayPalCaptureRaw, error)
}

type PayPalCapturePermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalCaptureMoneySummary struct {
	CurrencyCode string `json:"currency_code"`
	Value        string `json:"value"`
}

// PayPalCaptureSummary contains synthetic payment state and aggregate
// settlement values; it is not a provider reconciliation decision.
type PayPalCaptureSummary struct {
	CaptureID              string                    `json:"capture_id"`
	Status                 string                    `json:"status"`
	FinalCapture           bool                      `json:"final_capture"`
	Amount                 PayPalCaptureMoneySummary `json:"amount"`
	GrossAmount            PayPalCaptureMoneySummary `json:"gross_amount"`
	PayPalFee              PayPalCaptureMoneySummary `json:"paypal_fee"`
	NetAmount              PayPalCaptureMoneySummary `json:"net_amount"`
	SellerProtectionStatus string                    `json:"seller_protection_status"`
	CreateTime             time.Time                 `json:"create_time"`
	UpdateTime             time.Time                 `json:"update_time"`
}

type PayPalCaptureReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	MaximumResults            int       `json:"maximum_results"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalCaptureShowResponse struct {
	SyntheticOnly bool                           `json:"synthetic_only"`
	Permission    PayPalCapturePermissionReceipt `json:"permission"`
	Capture       PayPalCaptureSummary           `json:"capture"`
	Receipt       PayPalCaptureReadReceipt       `json:"receipt"`
}

type PayPalCaptureReadService struct {
	provider paypalCaptureReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalCaptureReadService exposes one deterministic local fixture.
// It does not read credentials, create a network client, or contact PayPal.
func NewSyntheticPayPalCaptureReadService() *PayPalCaptureReadService {
	return &PayPalCaptureReadService{
		provider: syntheticPayPalCaptureReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalCaptureReadService) Show(
	ctx context.Context,
	query PayPalCaptureShowQuery,
	permission PayPalCaptureReadPermission,
) (PayPalCaptureShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalCaptureShowResponse{}, ErrPayPalCaptureProvider
	}
	if permission.Operation != PayPalCaptureShowOperation || permission.ExactOAuthScope != PayPalPaymentAuthCaptureScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalCaptureShowResponse{}, ErrPayPalCapturePermission
	}
	if !payPalCaptureIDPattern.MatchString(query.CaptureID) {
		return PayPalCaptureShowResponse{}, ErrPayPalCaptureQuery
	}
	readCtx, cancel := context.WithTimeout(ctx, PayPalCaptureReadTimeout)
	defer cancel()
	if err := readCtx.Err(); err != nil {
		return PayPalCaptureShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalCaptureProvider, err)
	}
	raw, err := service.provider.ShowCapture(readCtx, PayPalCaptureShowProviderQuery{CaptureID: query.CaptureID})
	if err != nil {
		if errors.Is(err, ErrPayPalCaptureNotFound) {
			return PayPalCaptureShowResponse{}, err
		}
		return PayPalCaptureShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalCaptureProvider, err)
	}
	if err := readCtx.Err(); err != nil {
		return PayPalCaptureShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalCaptureProvider, err)
	}
	capture, err := summarizePayPalCapture(raw, query.CaptureID)
	if err != nil {
		return PayPalCaptureShowResponse{}, err
	}
	resultBytes, err := json.Marshal(capture)
	if err != nil {
		return PayPalCaptureShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalCaptureResult, err)
	}
	queryHash := payPalCaptureQueryDigest(query)
	resultDigest := sha256.Sum256(resultBytes)
	createdAt := service.now().UTC()
	return PayPalCaptureShowResponse{
		SyntheticOnly: true,
		Permission: PayPalCapturePermissionReceipt{
			Operation: PayPalCaptureShowOperation, ProviderOperation: PayPalCaptureShowEndpoint,
			ExactOAuthScope: PayPalPaymentAuthCaptureScope, ScopeDescription: PayPalPaymentAuthCaptureScopeDescription,
			Access: "read_only", OwnerConfirmed: true, LocalExecution: "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Capture: capture,
		Receipt: newPayPalCaptureReadReceipt(queryHash, hex.EncodeToString(resultDigest[:]), createdAt),
	}, nil
}

func summarizePayPalCapture(raw PayPalCaptureRaw, requestedID string) (PayPalCaptureSummary, error) {
	if raw.CaptureID != requestedID {
		return PayPalCaptureSummary{}, ErrPayPalCaptureResult
	}
	if _, ok := payPalCaptureStatuses[raw.Status]; !ok {
		return PayPalCaptureSummary{}, ErrPayPalCaptureResult
	}
	if _, ok := payPalSellerProtectionStatuses[raw.SellerProtectionStatus]; !ok {
		return PayPalCaptureSummary{}, ErrPayPalCaptureResult
	}
	if !validPayPalCaptureMoney(raw.Amount) || !validPayPalCaptureMoney(raw.GrossAmount) ||
		!validPayPalCaptureMoney(raw.PayPalFee) || !validPayPalCaptureMoney(raw.NetAmount) ||
		raw.Amount.CurrencyCode != raw.GrossAmount.CurrencyCode ||
		raw.Amount.CurrencyCode != raw.PayPalFee.CurrencyCode ||
		raw.Amount.CurrencyCode != raw.NetAmount.CurrencyCode ||
		raw.CreateTime.IsZero() || raw.UpdateTime.IsZero() || raw.UpdateTime.Before(raw.CreateTime) {
		return PayPalCaptureSummary{}, ErrPayPalCaptureResult
	}
	return PayPalCaptureSummary{
		CaptureID: raw.CaptureID, Status: raw.Status, FinalCapture: raw.FinalCapture,
		Amount: safePayPalCaptureMoney(raw.Amount), GrossAmount: safePayPalCaptureMoney(raw.GrossAmount),
		PayPalFee: safePayPalCaptureMoney(raw.PayPalFee), NetAmount: safePayPalCaptureMoney(raw.NetAmount),
		SellerProtectionStatus: raw.SellerProtectionStatus,
		CreateTime:             raw.CreateTime.UTC(), UpdateTime: raw.UpdateTime.UTC(),
	}, nil
}

func validPayPalCaptureMoney(amount PayPalCaptureRawMoney) bool {
	return payPalCaptureCurrencyPattern.MatchString(amount.CurrencyCode) && payPalCaptureMoneyPattern.MatchString(amount.Value)
}

func safePayPalCaptureMoney(amount PayPalCaptureRawMoney) PayPalCaptureMoneySummary {
	return PayPalCaptureMoneySummary{CurrencyCode: amount.CurrencyCode, Value: amount.Value}
}

func payPalCaptureQueryDigest(query PayPalCaptureShowQuery) string {
	idDigest := sha256.Sum256([]byte("bhg/paypal-capture-query-id/v1\n" + query.CaptureID))
	canonical := fmt.Sprintf("bhg/paypal-capture-show-query/v1\n%s\n%s", PayPalCaptureShowEndpoint, hex.EncodeToString(idDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalCaptureReadReceipt(queryHash, resultHash string, createdAt time.Time) PayPalCaptureReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-capture-read-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalCaptureShowOperation, PayPalCaptureShowEndpoint, PayPalPaymentAuthCaptureScope,
		queryHash, resultHash, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalCaptureReadReceipt{
		ReceiptID: "pcr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalCaptureShowOperation, ProviderOperation: PayPalCaptureShowEndpoint,
		ExactOAuthScope: PayPalPaymentAuthCaptureScope, QuerySHA256: queryHash, ResultSHA256: resultHash,
		MaximumResults: 1, ProviderAttempts: 1, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalCaptureReadProvider struct{}

func (syntheticPayPalCaptureReadProvider) ShowCapture(
	_ context.Context,
	query PayPalCaptureShowProviderQuery,
) (PayPalCaptureRaw, error) {
	if query.CaptureID != PayPalCaptureSyntheticID {
		return PayPalCaptureRaw{}, ErrPayPalCaptureNotFound
	}
	created := time.Date(2026, time.November, 2, 10, 30, 0, 0, time.UTC)
	updated := created.Add(2 * time.Minute)
	return PayPalCaptureRaw{
		CaptureID: query.CaptureID, Status: "COMPLETED", Amount: PayPalCaptureRawMoney{CurrencyCode: "USD", Value: "82.50"},
		FinalCapture: true, SellerProtectionStatus: "ELIGIBLE",
		SellerProtectionCategories: []string{"ITEM_NOT_RECEIVED", "UNAUTHORIZED_TRANSACTION"},
		GrossAmount:                PayPalCaptureRawMoney{CurrencyCode: "USD", Value: "82.50"},
		PayPalFee:                  PayPalCaptureRawMoney{CurrencyCode: "USD", Value: "3.20"},
		NetAmount:                  PayPalCaptureRawMoney{CurrencyCode: "USD", Value: "79.30"},
		InvoiceID:                  "SYNTHETIC-INVOICE-001", OrderID: "SYNTHETIC-ORDER-001",
		AuthorizationID: "SYNTHETIC-AUTHORIZATION-001", PayeeEmail: "merchant@example.test",
		MerchantID: "SYNTHETIC-MERCHANT-001", CreateTime: created, UpdateTime: updated,
		Links: []string{"https://example.test/paypal/captures/SYNTHETIC-CAPTURE-001/refund"},
	}, nil
}
