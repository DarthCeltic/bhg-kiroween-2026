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
	PayPalOrderReadOperation      = "paypal.order.show.read"
	PayPalOrderReadEndpoint       = "GET /v2/checkout/orders/{id}"
	PayPalOrderReadScope          = "https://uri.paypal.com/services/payments/payment"
	PayPalOrderReadMaxUnits       = 10
	PayPalOrderReadMaxTries       = 2
	PayPalOrderReadTimeout        = 10 * time.Second
	PayPalOrderSyntheticFixtureID = "SYNTHETICORDER001"
)

var (
	ErrPayPalOrderReadPermission = errors.New("PayPal order-read permission is invalid")
	ErrPayPalOrderReadQuery      = errors.New("PayPal order-read query is invalid")
	ErrPayPalOrderReadNotFound   = errors.New("synthetic PayPal order was not found")
	ErrPayPalOrderReadProvider   = errors.New("PayPal order provider is unavailable")
	ErrPayPalOrderReadResult     = errors.New("PayPal order provider result is invalid")
)

var (
	payPalOrderIDPattern       = regexp.MustCompile(`^[A-Z0-9]{1,36}$`)
	payPalOrderCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalOrderAmountPattern   = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
)

type PayPalOrderReadQuery struct {
	OrderID string
}

type PayPalOrderReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

// PayPalOrderProviderQuery has only the fixed order ID. It does not allow a
// caller to choose a URL, HTTP method, query field, or provider action.
type PayPalOrderProviderQuery struct {
	OrderID string
}

type PayPalOrderRawAmount struct {
	CurrencyCode string
	Value        string
}

type PayPalOrderRawPurchaseUnit struct {
	Amount           PayPalOrderRawAmount
	ReferenceID      string
	CustomID         string
	InvoiceID        string
	PayeeID          string
	PayeeEmail       string
	Description      string
	ItemDescriptions []string
	ShippingAddress  string
	PaymentDetails   string
}

type PayPalOrderRaw struct {
	ID            string
	Intent        string
	Status        string
	CreateTime    time.Time
	UpdateTime    *time.Time
	PurchaseUnits []PayPalOrderRawPurchaseUnit
	PayerID       string
	PayerEmail    string
	PayerName     string
	PayerAddress  string
	PaymentSource string
	ApprovalURL   string
	HATEOASLinks  []string
}

// PayPalOrderReadProvider is deliberately a one-method read contract; it has
// no order creation, update, authorization, capture, or payment operation.
type PayPalOrderReadProvider interface {
	ShowOrder(context.Context, PayPalOrderProviderQuery) (PayPalOrderRaw, error)
}

type retryablePayPalOrderRead interface {
	ReadRetryable() bool
}

type PayPalOrderPurchaseUnitSummary struct {
	CurrencyCode string `json:"currency_code"`
	Amount       string `json:"amount"`
}

type PayPalOrderSummary struct {
	OrderReference    string                           `json:"order_reference"`
	Intent            string                           `json:"intent"`
	Status            string                           `json:"status"`
	CreateTime        time.Time                        `json:"create_time"`
	UpdateTime        *time.Time                       `json:"update_time,omitempty"`
	PurchaseUnitCount int                              `json:"purchase_unit_count"`
	PurchaseUnits     []PayPalOrderPurchaseUnitSummary `json:"purchase_units"`
}

type PayPalOrderPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	ScopeDescription        string `json:"scope_description"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalOrderReadReceipt contains bounded digests and request metadata only.
// It is returned with this response and is not durable.
type PayPalOrderReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	MaximumPurchaseUnits      int       `json:"maximum_purchase_units"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalOrderReadResponse struct {
	SyntheticOnly bool                         `json:"synthetic_only"`
	Permission    PayPalOrderPermissionReceipt `json:"permission"`
	Order         PayPalOrderSummary           `json:"order"`
	Receipt       PayPalOrderReadReceipt       `json:"receipt"`
}

type PayPalOrderReadService struct {
	provider PayPalOrderReadProvider
	now      func() time.Time
}

func NewPayPalOrderReadService(provider PayPalOrderReadProvider) *PayPalOrderReadService {
	return &PayPalOrderReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalOrderReadService returns one deterministic local order
// fixture. It does not read credentials or contact PayPal.
func NewSyntheticPayPalOrderReadService() *PayPalOrderReadService {
	return NewPayPalOrderReadService(syntheticPayPalOrderReadProvider{})
}

func (service *PayPalOrderReadService) Read(
	ctx context.Context,
	query PayPalOrderReadQuery,
	permission PayPalOrderReadPermission,
) (PayPalOrderReadResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalOrderReadResponse{}, ErrPayPalOrderReadProvider
	}
	if permission.Operation != PayPalOrderReadOperation || permission.ExactOAuthScope != PayPalOrderReadScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalOrderReadResponse{}, ErrPayPalOrderReadPermission
	}
	normalized, err := normalizePayPalOrderReadQuery(query)
	if err != nil {
		return PayPalOrderReadResponse{}, err
	}
	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalOrderReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalOrderReadResponse{}, ErrPayPalOrderReadProvider
	}
	providerQuery := PayPalOrderProviderQuery{OrderID: normalized.OrderID}
	var raw PayPalOrderRaw
	attempts := 0
	for attempts < PayPalOrderReadMaxTries {
		attempts++
		raw, err = service.provider.ShowOrder(readContext, providerQuery)
		if err == nil {
			break
		}
		if errors.Is(err, ErrPayPalOrderReadNotFound) {
			return PayPalOrderReadResponse{}, ErrPayPalOrderReadNotFound
		}
		var retryable retryablePayPalOrderRead
		if attempts >= PayPalOrderReadMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalOrderReadResponse{}, ErrPayPalOrderReadProvider
		}
	}
	order, ok := redactPayPalOrder(raw, normalized.OrderID, now)
	if !ok {
		return PayPalOrderReadResponse{}, ErrPayPalOrderReadResult
	}
	resultBytes, err := json.Marshal(order)
	if err != nil {
		return PayPalOrderReadResponse{}, ErrPayPalOrderReadResult
	}
	querySHA256 := payPalOrderReadQueryDigest(normalized)
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	receipt := newPayPalOrderReadReceipt(querySHA256, resultSHA256, len(order.PurchaseUnits), attempts, now)
	return PayPalOrderReadResponse{
		SyntheticOnly: true,
		Permission: PayPalOrderPermissionReceipt{
			Operation:               PayPalOrderReadOperation,
			ProviderOperation:       PayPalOrderReadEndpoint,
			ExactOAuthScope:         PayPalOrderReadScope,
			ScopeDescription:        "Manage payments and checkout workflow; broader than this fixed read operation",
			Access:                  "read_only",
			OwnerConfirmed:          true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Order:   order,
		Receipt: receipt,
	}, nil
}

func normalizePayPalOrderReadQuery(query PayPalOrderReadQuery) (PayPalOrderReadQuery, error) {
	if !payPalOrderIDPattern.MatchString(query.OrderID) {
		return PayPalOrderReadQuery{}, ErrPayPalOrderReadQuery
	}
	return query, nil
}

func redactPayPalOrder(raw PayPalOrderRaw, requestedID string, now time.Time) (PayPalOrderSummary, bool) {
	if raw.ID != requestedID || !payPalOrderIDPattern.MatchString(raw.ID) ||
		(raw.Intent != "CAPTURE" && raw.Intent != "AUTHORIZE") || !validPayPalOrderStatus(raw.Status) ||
		raw.CreateTime.IsZero() || raw.CreateTime.After(now.Add(5*time.Minute)) ||
		(raw.UpdateTime != nil && (raw.UpdateTime.IsZero() || raw.UpdateTime.After(now.Add(5*time.Minute)) || raw.UpdateTime.Before(raw.CreateTime))) ||
		len(raw.PurchaseUnits) == 0 || len(raw.PurchaseUnits) > PayPalOrderReadMaxUnits {
		return PayPalOrderSummary{}, false
	}
	units := make([]PayPalOrderPurchaseUnitSummary, 0, len(raw.PurchaseUnits))
	for _, unit := range raw.PurchaseUnits {
		if !payPalOrderCurrencyPattern.MatchString(unit.Amount.CurrencyCode) || !payPalOrderAmountPattern.MatchString(unit.Amount.Value) {
			return PayPalOrderSummary{}, false
		}
		units = append(units, PayPalOrderPurchaseUnitSummary{CurrencyCode: unit.Amount.CurrencyCode, Amount: unit.Amount.Value})
	}
	created := raw.CreateTime.UTC()
	var updated *time.Time
	if raw.UpdateTime != nil {
		stamp := raw.UpdateTime.UTC()
		updated = &stamp
	}
	return PayPalOrderSummary{
		OrderReference:    payPalOrderReference(raw.ID),
		Intent:            raw.Intent,
		Status:            raw.Status,
		CreateTime:        created,
		UpdateTime:        updated,
		PurchaseUnitCount: len(units),
		PurchaseUnits:     units,
	}, true
}

func validPayPalOrderStatus(status string) bool {
	switch status {
	case "CREATED", "SAVED", "APPROVED", "PAYER_ACTION_REQUIRED", "VOIDED", "COMPLETED":
		return true
	default:
		return false
	}
}

func payPalOrderReference(orderID string) string {
	digest := sha256.Sum256([]byte("bhg/paypal-order-reference/v1\n" + orderID))
	return "po_" + hex.EncodeToString(digest[:])[:16]
}

func payPalOrderReadQueryDigest(query PayPalOrderReadQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-order-read-query/v1\n%s\n%s", PayPalOrderReadEndpoint, payPalOrderReference(query.OrderID))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalOrderReadReceipt(querySHA256, resultSHA256 string, count, attempts int, createdAt time.Time) PayPalOrderReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-order-read-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%s",
		PayPalOrderReadOperation, PayPalOrderReadEndpoint, PayPalOrderReadScope,
		querySHA256, count, attempts, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalOrderReadReceipt{
		ReceiptID:                 "por_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalOrderReadOperation,
		ProviderOperation:         PayPalOrderReadEndpoint,
		ExactOAuthScope:           PayPalOrderReadScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		ResultCount:               count,
		MaximumPurchaseUnits:      PayPalOrderReadMaxUnits,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
	}
}

type syntheticPayPalOrderReadProvider struct{}

func (syntheticPayPalOrderReadProvider) ShowOrder(_ context.Context, query PayPalOrderProviderQuery) (PayPalOrderRaw, error) {
	if query.OrderID != PayPalOrderSyntheticFixtureID {
		return PayPalOrderRaw{}, ErrPayPalOrderReadNotFound
	}
	created := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	updated := time.Date(2026, time.November, 2, 13, 15, 0, 0, time.UTC)
	return PayPalOrderRaw{
		ID:         PayPalOrderSyntheticFixtureID,
		Intent:     "CAPTURE",
		Status:     "APPROVED",
		CreateTime: created,
		UpdateTime: &updated,
		PurchaseUnits: []PayPalOrderRawPurchaseUnit{{
			Amount:           PayPalOrderRawAmount{CurrencyCode: "USD", Value: "42.50"},
			ReferenceID:      "synthetic-cart-reference-001",
			CustomID:         "synthetic-internal-order-001",
			InvoiceID:        "synthetic-invoice-001",
			PayeeID:          "SYNTHETIC-MERCHANT-ID-001",
			PayeeEmail:       "merchant@example.test",
			Description:      "private synthetic order description",
			ItemDescriptions: []string{"private synthetic item name"},
			ShippingAddress:  "100 Synthetic Road, Example City",
			PaymentDetails:   "private synthetic capture token",
		}},
		PayerID:       "SYNTHETIC-PAYER-ID-001",
		PayerEmail:    "payer@example.test",
		PayerName:     "Synthetic Payer Name",
		PayerAddress:  "1 Fictional Way, Example City",
		PaymentSource: "private synthetic payment source",
		ApprovalURL:   "https://example.test/approve/SYNTHETICORDER001",
		HATEOASLinks:  []string{"https://api-m.paypal.com/v2/checkout/orders/SYNTHETICORDER001/capture"},
	}, nil
}
