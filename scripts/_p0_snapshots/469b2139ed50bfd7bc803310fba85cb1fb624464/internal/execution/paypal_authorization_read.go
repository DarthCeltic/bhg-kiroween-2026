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
	PayPalAuthorizationShowOperation = "paypal.payments.authorizations.show.read"
	PayPalAuthorizationShowEndpoint  = "GET /v2/payments/authorizations/{authorization_id}"
	PayPalAuthorizationReadTimeout   = 10 * time.Second
)

const PayPalAuthorizationSyntheticID = "SYNTHETIC-AUTHORIZATION-001"

var (
	ErrPayPalAuthorizationPermission = errors.New("PayPal authorization permission is invalid")
	ErrPayPalAuthorizationQuery      = errors.New("PayPal authorization query is invalid")
	ErrPayPalAuthorizationNotFound   = errors.New("synthetic PayPal authorization was not found")
	ErrPayPalAuthorizationProvider   = errors.New("PayPal authorization provider is unavailable")
	ErrPayPalAuthorizationResult     = errors.New("PayPal authorization result is invalid")
)

var (
	payPalAuthorizationIDPattern = regexp.MustCompile(`^SYNTHETIC-AUTHORIZATION-001$`)
	payPalAuthorizationMoney     = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
	payPalAuthorizationCurrency  = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalAuthorizationStatuses  = map[string]struct{}{
		"CREATED": {}, "CAPTURED": {}, "DENIED": {}, "EXPIRED": {}, "PARTIALLY_CAPTURED": {}, "VOIDED": {},
	}
)

// PayPalAuthorizationReadPermission binds a local synthetic preview to one
// exact read operation and the provider's documented auth/capture scope.
// The provider scope can also enable writes; this service never calls them.
type PayPalAuthorizationReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalAuthorizationShowQuery struct{ AuthorizationID string }
type PayPalAuthorizationShowProviderQuery struct{ AuthorizationID string }
type PayPalAuthorizationRawMoney struct {
	CurrencyCode string
	Value        string
}

// PayPalAuthorizationRaw includes response fields that are intentionally
// excluded from the owner-facing projection, such as payee identity, invoice
// and order IDs, and provider action links.
type PayPalAuthorizationRaw struct {
	AuthorizationID string
	Status          string
	Amount          PayPalAuthorizationRawMoney
	InvoiceID       string
	OrderID         string
	PayeeEmail      string
	MerchantID      string
	ExpirationTime  time.Time
	CreateTime      time.Time
	UpdateTime      time.Time
	Links           []string
}

type paypalAuthorizationReadProvider interface {
	ShowAuthorization(context.Context, PayPalAuthorizationShowProviderQuery) (PayPalAuthorizationRaw, error)
}

type PayPalAuthorizationPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalAuthorizationMoneySummary struct {
	CurrencyCode string `json:"currency_code"`
	Value        string `json:"value"`
}

type PayPalAuthorizationSummary struct {
	AuthorizationID string                          `json:"authorization_id"`
	Status          string                          `json:"status"`
	Amount          PayPalAuthorizationMoneySummary `json:"amount"`
	ExpirationTime  time.Time                       `json:"expiration_time"`
	CreateTime      time.Time                       `json:"create_time"`
	UpdateTime      time.Time                       `json:"update_time"`
}

// PayPalAuthorizationReadReceipt is response-only metadata for the synthetic
// read. It is neither persisted nor issued by the provider.
type PayPalAuthorizationReadReceipt struct {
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

type PayPalAuthorizationShowResponse struct {
	SyntheticOnly bool                                 `json:"synthetic_only"`
	Permission    PayPalAuthorizationPermissionReceipt `json:"permission"`
	Authorization PayPalAuthorizationSummary           `json:"authorization"`
	Receipt       PayPalAuthorizationReadReceipt       `json:"receipt"`
}

type PayPalAuthorizationReadService struct {
	provider paypalAuthorizationReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalAuthorizationReadService creates a deterministic local
// fixture service. It cannot read credentials or contact PayPal.
func NewSyntheticPayPalAuthorizationReadService() *PayPalAuthorizationReadService {
	return &PayPalAuthorizationReadService{
		provider: syntheticPayPalAuthorizationReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalAuthorizationReadService) Show(
	ctx context.Context,
	query PayPalAuthorizationShowQuery,
	permission PayPalAuthorizationReadPermission,
) (PayPalAuthorizationShowResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalAuthorizationShowResponse{}, ErrPayPalAuthorizationProvider
	}
	if permission.Operation != PayPalAuthorizationShowOperation || permission.ExactOAuthScope != PayPalPaymentAuthCaptureScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalAuthorizationShowResponse{}, ErrPayPalAuthorizationPermission
	}
	if !payPalAuthorizationIDPattern.MatchString(query.AuthorizationID) {
		return PayPalAuthorizationShowResponse{}, ErrPayPalAuthorizationQuery
	}
	readCtx, cancel := context.WithTimeout(ctx, PayPalAuthorizationReadTimeout)
	defer cancel()
	if err := readCtx.Err(); err != nil {
		return PayPalAuthorizationShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalAuthorizationProvider, err)
	}
	raw, err := service.provider.ShowAuthorization(readCtx, PayPalAuthorizationShowProviderQuery{AuthorizationID: query.AuthorizationID})
	if err != nil {
		if errors.Is(err, ErrPayPalAuthorizationNotFound) {
			return PayPalAuthorizationShowResponse{}, err
		}
		return PayPalAuthorizationShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalAuthorizationProvider, err)
	}
	if err := readCtx.Err(); err != nil {
		return PayPalAuthorizationShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalAuthorizationProvider, err)
	}
	authorization, err := summarizePayPalAuthorization(raw, query.AuthorizationID)
	if err != nil {
		return PayPalAuthorizationShowResponse{}, err
	}
	resultBytes, err := json.Marshal(authorization)
	if err != nil {
		return PayPalAuthorizationShowResponse{}, fmt.Errorf("%w: %v", ErrPayPalAuthorizationResult, err)
	}
	resultDigest := sha256.Sum256(resultBytes)
	createdAt := service.now().UTC()
	return PayPalAuthorizationShowResponse{
		SyntheticOnly: true,
		Permission: PayPalAuthorizationPermissionReceipt{
			Operation: PayPalAuthorizationShowOperation, ProviderOperation: PayPalAuthorizationShowEndpoint,
			ExactOAuthScope: PayPalPaymentAuthCaptureScope, ScopeDescription: PayPalPaymentAuthCaptureScopeDescription,
			Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Authorization: authorization,
		Receipt:       newPayPalAuthorizationReadReceipt(payPalAuthorizationQueryDigest(query), hex.EncodeToString(resultDigest[:]), createdAt),
	}, nil
}

func summarizePayPalAuthorization(raw PayPalAuthorizationRaw, requestedID string) (PayPalAuthorizationSummary, error) {
	if raw.AuthorizationID != requestedID {
		return PayPalAuthorizationSummary{}, ErrPayPalAuthorizationResult
	}
	if _, ok := payPalAuthorizationStatuses[raw.Status]; !ok {
		return PayPalAuthorizationSummary{}, ErrPayPalAuthorizationResult
	}
	if !payPalAuthorizationCurrency.MatchString(raw.Amount.CurrencyCode) || !payPalAuthorizationMoney.MatchString(raw.Amount.Value) ||
		raw.ExpirationTime.IsZero() || raw.CreateTime.IsZero() || raw.UpdateTime.IsZero() ||
		raw.ExpirationTime.Before(raw.CreateTime) || raw.UpdateTime.Before(raw.CreateTime) {
		return PayPalAuthorizationSummary{}, ErrPayPalAuthorizationResult
	}
	return PayPalAuthorizationSummary{
		AuthorizationID: raw.AuthorizationID, Status: raw.Status,
		Amount:         PayPalAuthorizationMoneySummary{CurrencyCode: raw.Amount.CurrencyCode, Value: raw.Amount.Value},
		ExpirationTime: raw.ExpirationTime.UTC(), CreateTime: raw.CreateTime.UTC(), UpdateTime: raw.UpdateTime.UTC(),
	}, nil
}

func payPalAuthorizationQueryDigest(query PayPalAuthorizationShowQuery) string {
	idDigest := sha256.Sum256([]byte("bhg/paypal-authorization-query-id/v1\n" + query.AuthorizationID))
	canonical := fmt.Sprintf("bhg/paypal-authorization-show-query/v1\n%s\n%s", PayPalAuthorizationShowEndpoint, hex.EncodeToString(idDigest[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalAuthorizationReadReceipt(queryHash, resultHash string, createdAt time.Time) PayPalAuthorizationReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-authorization-read-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalAuthorizationShowOperation, PayPalAuthorizationShowEndpoint, PayPalPaymentAuthCaptureScope,
		queryHash, resultHash, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalAuthorizationReadReceipt{
		ReceiptID: "par_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalAuthorizationShowOperation, ProviderOperation: PayPalAuthorizationShowEndpoint,
		ExactOAuthScope: PayPalPaymentAuthCaptureScope, QuerySHA256: queryHash, ResultSHA256: resultHash,
		MaximumResults: 1, ProviderAttempts: 1, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalAuthorizationReadProvider struct{}

func (syntheticPayPalAuthorizationReadProvider) ShowAuthorization(
	_ context.Context,
	query PayPalAuthorizationShowProviderQuery,
) (PayPalAuthorizationRaw, error) {
	if query.AuthorizationID != PayPalAuthorizationSyntheticID {
		return PayPalAuthorizationRaw{}, ErrPayPalAuthorizationNotFound
	}
	created := time.Date(2026, time.November, 2, 10, 30, 0, 0, time.UTC)
	updated := created.Add(2 * time.Minute)
	return PayPalAuthorizationRaw{
		AuthorizationID: query.AuthorizationID, Status: "CREATED",
		Amount:    PayPalAuthorizationRawMoney{CurrencyCode: "USD", Value: "82.50"},
		InvoiceID: "SYNTHETIC-INVOICE-001", OrderID: "SYNTHETIC-ORDER-001",
		PayeeEmail: "merchant@example.test", MerchantID: "SYNTHETIC-MERCHANT-001",
		ExpirationTime: created.Add(24 * time.Hour), CreateTime: created, UpdateTime: updated,
		Links: []string{
			"https://example.test/authorizations/SYNTHETIC-AUTHORIZATION-001/capture",
			"https://example.test/authorizations/SYNTHETIC-AUTHORIZATION-001/void",
		},
	}, nil
}
