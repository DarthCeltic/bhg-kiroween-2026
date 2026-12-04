package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	PayPalInvoiceConditionalRuleDetailReadOperation = "paypal.invoice.conditional_rule.detail.read"
	PayPalInvoiceConditionalRuleDetailReadEndpoint  = "GET /v2/invoicing/invoices/{id}/conditional-rules/{conditional_rule_id}"
	PayPalInvoiceConditionalRuleDetailReadScope     = "https://uri.paypal.com/services/invoicing/invoices/read"
	PayPalInvoiceConditionalRuleDetailReadInvoiceID = "INV2-BHG1-SYN1-DEMO-0001"
	PayPalInvoiceConditionalRuleDetailReadRuleID    = "CR-11FF-A725-27C6999C-A699-33CD614E75ED"
	PayPalInvoiceConditionalRuleDetailReadTimeout   = 5 * time.Second
)

var (
	ErrPayPalInvoiceConditionalRuleDetailPermission = errors.New("PayPal invoice conditional-rule detail permission is invalid")
	ErrPayPalInvoiceConditionalRuleDetailProvider   = errors.New("PayPal invoice conditional-rule detail reader is unavailable")
	ErrPayPalInvoiceConditionalRuleDetailResult     = errors.New("PayPal invoice conditional-rule detail is invalid")
)

// PayPalInvoiceConditionalRuleDetailReadScopes returns the exact scope
// documented for retrieving an invoice's conditional-rule detail.
func PayPalInvoiceConditionalRuleDetailReadScopes() []string {
	return []string{PayPalInvoiceConditionalRuleDetailReadScope}
}

type PayPalInvoiceConditionalRuleDetailReadPermission struct {
	Operation         string
	InvoiceID         string
	ConditionalRuleID string
	DocumentedScopes  []string
	ReadOnly          bool
	OwnerConfirmed    bool
}

type PayPalInvoiceConditionalRuleDetailProviderQuery struct {
	InvoiceID         string
	ConditionalRuleID string
}

// PayPalInvoiceConditionalRuleDetailRaw mirrors the documented detail
// response identity while retaining only fields accepted by the local
// projection. Personal text and links are discarded before response.
type PayPalInvoiceConditionalRuleDetailRaw struct {
	ConditionalRuleID string
	Type              string
	ValueType         string
	Value             string
	ExpiryCondition   string
	EndDate           string
	CreatedAt         string
	UpdatedAt         string
	RecipientEmail    string
	MerchantMemo      string
	Links             []PayPalInvoiceConditionalRuleRawLink
}

// PayPalInvoiceConditionalRuleDetailReadProvider is a read-only consumer
// interface. This slice wires only a deterministic local fixture provider.
type PayPalInvoiceConditionalRuleDetailReadProvider interface {
	GetInvoiceConditionalRule(context.Context, PayPalInvoiceConditionalRuleDetailProviderQuery) (PayPalInvoiceConditionalRuleDetailRaw, error)
}

type PayPalInvoiceConditionalRuleDetailPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	DocumentedOAuthScopes   []string `json:"documented_oauth_scopes"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalInvoiceConditionalRuleDetailReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	DocumentedOAuthScopes     []string  `json:"documented_oauth_scopes"`
	InvoiceID                 string    `json:"invoice_id"`
	ConditionalRuleID         string    `json:"conditional_rule_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalInvoiceConditionalRuleDetailReadResult struct {
	State             string                                              `json:"state"`
	SyntheticOnly     bool                                                `json:"synthetic_only"`
	InvoiceID         string                                              `json:"invoice_id"`
	ConditionalRuleID string                                              `json:"conditional_rule_id"`
	Permission        PayPalInvoiceConditionalRuleDetailPermissionReceipt `json:"permission"`
	Rule              PayPalInvoiceConditionalRuleRow                     `json:"rule"`
	Receipt           PayPalInvoiceConditionalRuleDetailReadReceipt       `json:"receipt"`
}

type PayPalInvoiceConditionalRuleDetailReadService struct {
	provider PayPalInvoiceConditionalRuleDetailReadProvider
	now      func() time.Time
}

func NewPayPalInvoiceConditionalRuleDetailReadService(provider PayPalInvoiceConditionalRuleDetailReadProvider) *PayPalInvoiceConditionalRuleDetailReadService {
	return &PayPalInvoiceConditionalRuleDetailReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalInvoiceConditionalRuleDetailReadService() *PayPalInvoiceConditionalRuleDetailReadService {
	return NewPayPalInvoiceConditionalRuleDetailReadService(syntheticPayPalInvoiceConditionalRuleDetailReadProvider{})
}

func (service *PayPalInvoiceConditionalRuleDetailReadService) Read(
	ctx context.Context,
	permission PayPalInvoiceConditionalRuleDetailReadPermission,
) (PayPalInvoiceConditionalRuleDetailReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailProvider
	}
	if permission.Operation != PayPalInvoiceConditionalRuleDetailReadOperation ||
		permission.InvoiceID != PayPalInvoiceConditionalRuleDetailReadInvoiceID ||
		permission.ConditionalRuleID != PayPalInvoiceConditionalRuleDetailReadRuleID ||
		!equalPayPalInvoiceConditionalRulesScopes(permission.DocumentedScopes, PayPalInvoiceConditionalRuleDetailReadScopes()) ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailPermission
	}
	if ctx == nil {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalInvoiceConditionalRuleDetailReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailProvider
	}
	raw, err := service.provider.GetInvoiceConditionalRule(readContext, PayPalInvoiceConditionalRuleDetailProviderQuery{
		InvoiceID: PayPalInvoiceConditionalRuleDetailReadInvoiceID, ConditionalRuleID: PayPalInvoiceConditionalRuleDetailReadRuleID,
	})
	if err != nil || readContext.Err() != nil {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailProvider
	}
	if raw.ConditionalRuleID != PayPalInvoiceConditionalRuleDetailReadRuleID {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailResult
	}
	rule, ok := redactPayPalInvoiceConditionalRule(PayPalInvoiceConditionalRuleRaw{
		ID: raw.ConditionalRuleID, Type: raw.Type, ValueType: raw.ValueType, Value: raw.Value,
		ExpiryCondition: raw.ExpiryCondition, EndDate: raw.EndDate, CreatedAt: raw.CreatedAt, UpdatedAt: raw.UpdatedAt,
		RecipientEmail: raw.RecipientEmail, MerchantMemo: raw.MerchantMemo, Links: raw.Links,
	})
	if !ok {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailResult
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailProvider
	}
	queryDigest := payPalInvoiceConditionalRuleDetailQueryDigest(PayPalInvoiceConditionalRuleDetailReadInvoiceID, PayPalInvoiceConditionalRuleDetailReadRuleID)
	resultBytes, err := json.Marshal(struct {
		InvoiceID         string                          `json:"invoice_id"`
		ConditionalRuleID string                          `json:"conditional_rule_id"`
		Rule              PayPalInvoiceConditionalRuleRow `json:"rule"`
	}{PayPalInvoiceConditionalRuleDetailReadInvoiceID, PayPalInvoiceConditionalRuleDetailReadRuleID, rule})
	if err != nil {
		return PayPalInvoiceConditionalRuleDetailReadResult{}, ErrPayPalInvoiceConditionalRuleDetailResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	receipt := newPayPalInvoiceConditionalRuleDetailReadReceipt(queryDigest, resultDigest, now)
	scopes := PayPalInvoiceConditionalRuleDetailReadScopes()
	return PayPalInvoiceConditionalRuleDetailReadResult{
		State: "known", SyntheticOnly: true, InvoiceID: PayPalInvoiceConditionalRuleDetailReadInvoiceID,
		ConditionalRuleID: PayPalInvoiceConditionalRuleDetailReadRuleID,
		Permission: PayPalInvoiceConditionalRuleDetailPermissionReceipt{
			Operation: PayPalInvoiceConditionalRuleDetailReadOperation, ProviderOperation: PayPalInvoiceConditionalRuleDetailReadEndpoint,
			DocumentedOAuthScopes: append([]string(nil), scopes...), Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Rule: rule, Receipt: receipt,
	}, nil
}

func payPalInvoiceConditionalRuleDetailQueryDigest(invoiceID, ruleID string) string {
	invoiceHash := sha256.Sum256([]byte(invoiceID))
	ruleHash := sha256.Sum256([]byte(ruleID))
	canonical := fmt.Sprintf("bhg/paypal-invoice-conditional-rule-detail-query/v1\n%s\n%s\n%s",
		PayPalInvoiceConditionalRuleDetailReadEndpoint, hex.EncodeToString(invoiceHash[:]), hex.EncodeToString(ruleHash[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalInvoiceConditionalRuleDetailReadReceipt(queryDigest, resultDigest string, now time.Time) PayPalInvoiceConditionalRuleDetailReadReceipt {
	scopes := PayPalInvoiceConditionalRuleDetailReadScopes()
	canonical, _ := json.Marshal(struct {
		Operation         string    `json:"operation"`
		InvoiceID         string    `json:"invoice_id"`
		ConditionalRuleID string    `json:"conditional_rule_id"`
		QueryDigest       string    `json:"query_sha256"`
		ResultDigest      string    `json:"result_sha256"`
		CreatedAt         time.Time `json:"created_at"`
	}{PayPalInvoiceConditionalRuleDetailReadOperation, PayPalInvoiceConditionalRuleDetailReadInvoiceID, PayPalInvoiceConditionalRuleDetailReadRuleID, queryDigest, resultDigest, now})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalInvoiceConditionalRuleDetailReadReceipt{
		ReceiptID: "picrd_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: now,
		Operation: PayPalInvoiceConditionalRuleDetailReadOperation, ProviderOperation: PayPalInvoiceConditionalRuleDetailReadEndpoint,
		DocumentedOAuthScopes: append([]string(nil), scopes...), InvoiceID: PayPalInvoiceConditionalRuleDetailReadInvoiceID,
		ConditionalRuleID: PayPalInvoiceConditionalRuleDetailReadRuleID, QuerySHA256: queryDigest, ResultSHA256: resultDigest,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalInvoiceConditionalRuleDetailReadProvider struct{}

func (syntheticPayPalInvoiceConditionalRuleDetailReadProvider) GetInvoiceConditionalRule(_ context.Context, query PayPalInvoiceConditionalRuleDetailProviderQuery) (PayPalInvoiceConditionalRuleDetailRaw, error) {
	if query.InvoiceID != PayPalInvoiceConditionalRuleDetailReadInvoiceID || query.ConditionalRuleID != PayPalInvoiceConditionalRuleDetailReadRuleID {
		return PayPalInvoiceConditionalRuleDetailRaw{}, ErrPayPalInvoiceConditionalRuleDetailProvider
	}
	return PayPalInvoiceConditionalRuleDetailRaw{
		ConditionalRuleID: PayPalInvoiceConditionalRuleDetailReadRuleID, Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
		ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
		Links: []PayPalInvoiceConditionalRuleRawLink{{Href: "/private", Rel: "self", Method: "GET"}, {Href: "/private", Rel: "replace", Method: "PUT"}, {Href: "/private", Rel: "delete", Method: "DELETE"}},
	}, nil
}
