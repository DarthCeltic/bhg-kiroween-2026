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
	PayPalRefundShowOperation    = "paypal.payments.refunds.show.read"
	PayPalRefundShowEndpoint     = "GET /v2/payments/refunds/{refund_id}"
	PayPalRefundScope            = "https://uri.paypal.com/services/payments/refund"
	PayPalRefundScopeDescription = "Permission to initiate a refund on a capture transaction"
	PayPalRefundReadTimeout      = 10 * time.Second
)

const PayPalRefundSyntheticID = "SYNTHETIC-REFUND-001"

var (
	ErrPayPalRefundPermission = errors.New("PayPal refund permission is invalid")
	ErrPayPalRefundQuery      = errors.New("PayPal refund query is invalid")
	ErrPayPalRefundNotFound   = errors.New("synthetic PayPal refund was not found")
	ErrPayPalRefundProvider   = errors.New("PayPal refund provider is unavailable")
	ErrPayPalRefundResult     = errors.New("PayPal refund result is invalid")
)

var (
	payPalRefundIDPattern       = regexp.MustCompile(`^SYNTHETIC-REFUND-001$`)
	payPalRefundMoneyPattern    = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
	payPalRefundCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalRefundStatuses        = map[string]struct{}{"COMPLETED": {}, "PENDING": {}, "CANCELLED": {}}
)

type PayPalRefundReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalRefundShowQuery struct{ RefundID string }
type PayPalRefundShowProviderQuery struct{ RefundID string }

type PayPalRefundRawMoney struct {
	CurrencyCode string
	Value        string
}

// PayPalRefundRaw retains provider-only private fields so projection tests can
// prove that notes, invoice IDs, and related transaction IDs are omitted.
type PayPalRefundRaw struct {
	RefundID            string
	Status              string
	Amount              PayPalRefundRawMoney
	GrossAmount         PayPalRefundRawMoney
	PayPalFee           PayPalRefundRawMoney
	NetAmount           PayPalRefundRawMoney
	TotalRefundedAmount PayPalRefundRawMoney
	InvoiceID           string
	CustomID            string
	CaptureID           string
	Note                string
	PayeeEmail          string
	CreateTime          time.Time
	UpdateTime          time.Time
	Links               []string
}

type paypalRefundReadProvider interface {
	ShowRefund(context.Context, PayPalRefundShowProviderQuery) (PayPalRefundRaw, error)
}

type PayPalRefundPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalRefundMoneySummary struct {
	CurrencyCode string `json:"currency_code"`
	Value        string `json:"value"`
}

// PayPalRefundSummary contains allowlisted refund state and aggregate amounts.
// It is evidence for later owner reconciliation, not a reconciliation decision.
type PayPalRefundSummary struct {
	RefundID            string                   `json:"refund_id"`
	Status              string                   `json:"status"`
	Amount              PayPalRefundMoneySummary `json:"amount"`
	GrossAmount         PayPalRefundMoneySummary `json:"gross_amount"`
	PayPalFee           PayPalRefundMoneySummary `json:"paypal_fee"`
	NetAmount           PayPalRefundMoneySummary `json:"net_amount"`
	TotalRefundedAmount PayPalRefundMoneySummary `json:"total_refunded_amount"`
	CreateTime          time.Time                `json:"create_time"`
	UpdateTime          time.Time                `json:"update_time"`
}

type PayPalRefundReadReceipt struct {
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

type PayPalRefundShowResponse struct {
	SyntheticOnly bool                          `json:"synthetic_only"`
	Permission    PayPalRefundPermissionReceipt `json:"permission"`
	Refund        PayPalRefundSummary           `json:"refund"`
	Receipt       PayPalRefundReadReceipt       `json:"receipt"`
}

type PayPalRefundReadService struct {
	provider paypalRefundReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalRefundReadService exposes one deterministic fixture only.
// It does not read credentials, create a network client, or contact PayPal.
func NewSyntheticPayPalRefundReadService() *PayPalRefundReadService {
	return &PayPalRefundReadService{
		provider: syntheticPayPalRefundReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalRefundReadService) Show(
	ctx context.Context,
	query PayPalRefundShowQuery,
	permission PayPalRefundReadPermission,
) (PayPalRefundShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalRefundShowResponse{}, ErrPayPalRefundProvider
	}
	if permission.Operation != PayPalRefundShowOperation || permission.ExactOAuthScope != PayPalRefundScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalRefundShowResponse{}, ErrPayPalRefundPermission
	}
	if !payPalRefundIDPattern.MatchString(query.RefundID) {
		return PayPalRefundShowResponse{}, ErrPayPalRefundQuery
	}
	readCtx, cancel := context.WithTimeout(ctx, PayPalRefundReadTimeout)
	defer cancel()
	if err := readCtx.Err(); err != nil {
		return PayPalRefundShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalRefundProvider, err)
	}
	raw, err := service.provider.ShowRefund(readCtx, PayPalRefundShowProviderQuery{RefundID: query.RefundID})
	if err != nil {
		if errors.Is(err, ErrPayPalRefundNotFound) {
			return PayPalRefundShowResponse{}, err
		}
		return PayPalRefundShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalRefundProvider, err)
	}
	if err := readCtx.Err(); err != nil {
		return PayPalRefundShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalRefundProvider, err)
	}
	refund, err := summarizePayPalRefund(raw, query.RefundID)
	if err != nil {
		return PayPalRefundShowResponse{}, err
	}
	resultBytes, err := json.Marshal(refund)
	if err != nil {
		return PayPalRefundShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalRefundResult, err)
	}
	queryHash := payPalRefundQueryDigest(query)
	resultDigest := sha256.Sum256(resultBytes)
	createdAt := service.now().UTC()
	return PayPalRefundShowResponse{
		SyntheticOnly: true,
		Permission: PayPalRefundPermissionReceipt{
			Operation: PayPalRefundShowOperation, ProviderOperation: PayPalRefundShowEndpoint,
			ExactOAuthScope: PayPalRefundScope, ScopeDescription: PayPalRefundScopeDescription,
			Access: "read_only", OwnerConfirmed: true, LocalExecution: "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Refund:  refund,
		Receipt: newPayPalRefundReadReceipt(queryHash, hex.EncodeToString(resultDigest[:]), createdAt),
	}, nil
}

func summarizePayPalRefund(raw PayPalRefundRaw, requestedID string) (PayPalRefundSummary, error) {
	if raw.RefundID != requestedID {
		return PayPalRefundSummary{}, ErrPayPalRefundResult
	}
	if _, ok := payPalRefundStatuses[raw.Status]; !ok {
		return PayPalRefundSummary{}, ErrPayPalRefundResult
	}
	amounts := []PayPalRefundRawMoney{raw.Amount, raw.GrossAmount, raw.PayPalFee, raw.NetAmount, raw.TotalRefundedAmount}
	for _, amount := range amounts {
		if !validPayPalRefundMoney(amount) || amount.CurrencyCode != raw.Amount.CurrencyCode {
			return PayPalRefundSummary{}, ErrPayPalRefundResult
		}
	}
	if raw.CreateTime.IsZero() || raw.UpdateTime.IsZero() || raw.UpdateTime.Before(raw.CreateTime) {
		return PayPalRefundSummary{}, ErrPayPalRefundResult
	}
	return PayPalRefundSummary{
		RefundID: raw.RefundID, Status: raw.Status, Amount: safePayPalRefundMoney(raw.Amount),
		GrossAmount: safePayPalRefundMoney(raw.GrossAmount), PayPalFee: safePayPalRefundMoney(raw.PayPalFee),
		NetAmount: safePayPalRefundMoney(raw.NetAmount), TotalRefundedAmount: safePayPalRefundMoney(raw.TotalRefundedAmount),
		CreateTime: raw.CreateTime.UTC(), UpdateTime: raw.UpdateTime.UTC(),
	}, nil
}

func validPayPalRefundMoney(amount PayPalRefundRawMoney) bool {
	return payPalRefundCurrencyPattern.MatchString(amount.CurrencyCode) && payPalRefundMoneyPattern.MatchString(amount.Value)
}

func safePayPalRefundMoney(amount PayPalRefundRawMoney) PayPalRefundMoneySummary {
	return PayPalRefundMoneySummary{CurrencyCode: amount.CurrencyCode, Value: amount.Value}
}

func payPalRefundQueryDigest(query PayPalRefundShowQuery) string {
	idDigest := sha256.Sum256([]byte("bhg/paypal-refund-query-id/v1\n" + query.RefundID))
	canonical := fmt.Sprintf("bhg/paypal-refund-show-query/v1\n%s\n%s", PayPalRefundShowEndpoint, hex.EncodeToString(idDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalRefundReadReceipt(queryHash, resultHash string, createdAt time.Time) PayPalRefundReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-refund-read-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalRefundShowOperation, PayPalRefundShowEndpoint, PayPalRefundScope,
		queryHash, resultHash, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalRefundReadReceipt{
		ReceiptID: "prr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalRefundShowOperation, ProviderOperation: PayPalRefundShowEndpoint,
		ExactOAuthScope: PayPalRefundScope, QuerySHA256: queryHash, ResultSHA256: resultHash,
		MaximumResults: 1, ProviderAttempts: 1, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalRefundReadProvider struct{}

func (syntheticPayPalRefundReadProvider) ShowRefund(
	_ context.Context,
	query PayPalRefundShowProviderQuery,
) (PayPalRefundRaw, error) {
	if query.RefundID != PayPalRefundSyntheticID {
		return PayPalRefundRaw{}, ErrPayPalRefundNotFound
	}
	created := time.Date(2026, time.November, 3, 14, 0, 0, 0, time.UTC)
	updated := created.Add(time.Minute)
	return PayPalRefundRaw{
		RefundID: query.RefundID, Status: "COMPLETED",
		Amount:              PayPalRefundRawMoney{CurrencyCode: "USD", Value: "12.50"},
		GrossAmount:         PayPalRefundRawMoney{CurrencyCode: "USD", Value: "12.50"},
		PayPalFee:           PayPalRefundRawMoney{CurrencyCode: "USD", Value: "0.48"},
		NetAmount:           PayPalRefundRawMoney{CurrencyCode: "USD", Value: "12.02"},
		TotalRefundedAmount: PayPalRefundRawMoney{CurrencyCode: "USD", Value: "12.50"},
		InvoiceID:           "SYNTHETIC-INVOICE-002", CustomID: "SYNTHETIC-CUSTOM-REFUND-002",
		CaptureID: "SYNTHETIC-CAPTURE-001", Note: "synthetic private refund reason",
		PayeeEmail: "merchant@example.test", CreateTime: created, UpdateTime: updated,
		Links: []string{"https://example.test/paypal/refunds/SYNTHETIC-REFUND-001"},
	}, nil
}
