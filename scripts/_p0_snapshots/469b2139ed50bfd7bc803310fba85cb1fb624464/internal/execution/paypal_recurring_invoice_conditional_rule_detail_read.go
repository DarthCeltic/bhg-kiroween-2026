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
	PayPalRecurringInvoiceConditionalRuleDetailReadOperation = "paypal.invoice.recurring.conditional_rule.detail.read"
	PayPalRecurringInvoiceConditionalRuleDetailReadEndpoint  = "GET /v2/invoicing/recurring-invoices/{id}/conditional-rules/{conditional_rule_id}"
	PayPalRecurringInvoiceConditionalRuleDetailReadRuleID    = "CR-11FF-A725-27C6999C-A699-33CD614E75ED"
	PayPalRecurringInvoiceConditionalRuleDetailReadTimeout   = 5 * time.Second
)

var (
	ErrPayPalRecurringInvoiceConditionalRuleDetailPermission = errors.New("PayPal recurring conditional-rule detail permission is invalid")
	ErrPayPalRecurringInvoiceConditionalRuleDetailProvider   = errors.New("PayPal recurring conditional-rule detail reader is unavailable")
	ErrPayPalRecurringInvoiceConditionalRuleDetailResult     = errors.New("PayPal recurring conditional-rule detail is invalid")
)

type PayPalRecurringInvoiceConditionalRuleDetailReadPermission struct {
	Operation         string
	ConditionalRuleID string
	DocumentedScopes  []string
	ReadOnly          bool
	OwnerConfirmed    bool
}

type PayPalRecurringInvoiceConditionalRuleDetailProviderQuery struct {
	SeriesID          string
	ConditionalRuleID string
}

type PayPalRecurringInvoiceConditionalRuleDetailReadProvider interface {
	GetRecurringInvoiceConditionalRule(context.Context, PayPalRecurringInvoiceConditionalRuleDetailProviderQuery) (PayPalRecurringInvoiceConditionalRuleRaw, error)
}

type PayPalRecurringInvoiceConditionalRuleDetailPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	DocumentedOAuthScopes   []string `json:"documented_oauth_scopes"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalRecurringInvoiceConditionalRuleDetailReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	DocumentedOAuthScopes     []string  `json:"documented_oauth_scopes"`
	SeriesID                  string    `json:"series_id"`
	ConditionalRuleID         string    `json:"conditional_rule_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalRecurringInvoiceConditionalRuleDetailReadResult struct {
	State             string                                                       `json:"state"`
	SyntheticOnly     bool                                                         `json:"synthetic_only"`
	SeriesID          string                                                       `json:"series_id"`
	ConditionalRuleID string                                                       `json:"conditional_rule_id"`
	Permission        PayPalRecurringInvoiceConditionalRuleDetailPermissionReceipt `json:"permission"`
	Rule              PayPalRecurringInvoiceConditionalRuleRow                     `json:"rule"`
	Receipt           PayPalRecurringInvoiceConditionalRuleDetailReadReceipt       `json:"receipt"`
}

type PayPalRecurringInvoiceConditionalRuleDetailReadService struct {
	provider PayPalRecurringInvoiceConditionalRuleDetailReadProvider
	now      func() time.Time
}

func NewPayPalRecurringInvoiceConditionalRuleDetailReadService(provider PayPalRecurringInvoiceConditionalRuleDetailReadProvider) *PayPalRecurringInvoiceConditionalRuleDetailReadService {
	return &PayPalRecurringInvoiceConditionalRuleDetailReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalRecurringInvoiceConditionalRuleDetailReadService() *PayPalRecurringInvoiceConditionalRuleDetailReadService {
	return NewPayPalRecurringInvoiceConditionalRuleDetailReadService(syntheticPayPalRecurringInvoiceConditionalRuleDetailReadProvider{})
}

func (service *PayPalRecurringInvoiceConditionalRuleDetailReadService) Read(
	ctx context.Context,
	permission PayPalRecurringInvoiceConditionalRuleDetailReadPermission,
) (PayPalRecurringInvoiceConditionalRuleDetailReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailProvider
	}
	if permission.Operation != PayPalRecurringInvoiceConditionalRuleDetailReadOperation ||
		permission.ConditionalRuleID != PayPalRecurringInvoiceConditionalRuleDetailReadRuleID ||
		!equalPayPalRecurringInvoiceConditionalRulesScopes(permission.DocumentedScopes, PayPalRecurringInvoiceConditionalRulesReadScopes()) ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailPermission
	}
	if ctx == nil {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalRecurringInvoiceConditionalRuleDetailReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailProvider
	}
	raw, err := service.provider.GetRecurringInvoiceConditionalRule(readContext, PayPalRecurringInvoiceConditionalRuleDetailProviderQuery{
		SeriesID: PayPalRecurringInvoiceConditionalRulesSeriesID, ConditionalRuleID: PayPalRecurringInvoiceConditionalRuleDetailReadRuleID,
	})
	if err != nil || readContext.Err() != nil {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailProvider
	}
	if raw.ID != PayPalRecurringInvoiceConditionalRuleDetailReadRuleID {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailResult
	}
	rule, ok := redactPayPalRecurringInvoiceConditionalRule(raw)
	if !ok {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailResult
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailProvider
	}
	queryDigest := payPalRecurringInvoiceConditionalRuleDetailQueryDigest(PayPalRecurringInvoiceConditionalRulesSeriesID, PayPalRecurringInvoiceConditionalRuleDetailReadRuleID)
	resultBytes, err := json.Marshal(struct {
		SeriesID          string                                   `json:"series_id"`
		ConditionalRuleID string                                   `json:"conditional_rule_id"`
		Rule              PayPalRecurringInvoiceConditionalRuleRow `json:"rule"`
	}{PayPalRecurringInvoiceConditionalRulesSeriesID, PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, rule})
	if err != nil {
		return PayPalRecurringInvoiceConditionalRuleDetailReadResult{}, ErrPayPalRecurringInvoiceConditionalRuleDetailResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	receipt := newPayPalRecurringInvoiceConditionalRuleDetailReadReceipt(queryDigest, resultDigest, now)
	scopes := PayPalRecurringInvoiceConditionalRulesReadScopes()
	return PayPalRecurringInvoiceConditionalRuleDetailReadResult{
		State: "known", SyntheticOnly: true, SeriesID: PayPalRecurringInvoiceConditionalRulesSeriesID,
		ConditionalRuleID: PayPalRecurringInvoiceConditionalRuleDetailReadRuleID,
		Permission: PayPalRecurringInvoiceConditionalRuleDetailPermissionReceipt{
			Operation: PayPalRecurringInvoiceConditionalRuleDetailReadOperation, ProviderOperation: PayPalRecurringInvoiceConditionalRuleDetailReadEndpoint,
			DocumentedOAuthScopes: append([]string(nil), scopes...), Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Rule: rule, Receipt: receipt,
	}, nil
}

func payPalRecurringInvoiceConditionalRuleDetailQueryDigest(seriesID, ruleID string) string {
	seriesHash := sha256.Sum256([]byte(seriesID))
	ruleHash := sha256.Sum256([]byte(ruleID))
	canonical := fmt.Sprintf("bhg/paypal-recurring-invoice-conditional-rule-detail-query/v1\n%s\n%s\n%s",
		PayPalRecurringInvoiceConditionalRuleDetailReadEndpoint, hex.EncodeToString(seriesHash[:]), hex.EncodeToString(ruleHash[:]))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalRecurringInvoiceConditionalRuleDetailReadReceipt(queryDigest, resultDigest string, now time.Time) PayPalRecurringInvoiceConditionalRuleDetailReadReceipt {
	scopes := PayPalRecurringInvoiceConditionalRulesReadScopes()
	canonical, _ := json.Marshal(struct {
		Operation         string    `json:"operation"`
		SeriesID          string    `json:"series_id"`
		ConditionalRuleID string    `json:"conditional_rule_id"`
		QueryDigest       string    `json:"query_sha256"`
		ResultDigest      string    `json:"result_sha256"`
		CreatedAt         time.Time `json:"created_at"`
	}{PayPalRecurringInvoiceConditionalRuleDetailReadOperation, PayPalRecurringInvoiceConditionalRulesSeriesID, PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, queryDigest, resultDigest, now})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalRecurringInvoiceConditionalRuleDetailReadReceipt{
		ReceiptID: "prcrd_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: now,
		Operation: PayPalRecurringInvoiceConditionalRuleDetailReadOperation, ProviderOperation: PayPalRecurringInvoiceConditionalRuleDetailReadEndpoint,
		DocumentedOAuthScopes: append([]string(nil), scopes...), SeriesID: PayPalRecurringInvoiceConditionalRulesSeriesID,
		ConditionalRuleID: PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, QuerySHA256: queryDigest, ResultSHA256: resultDigest,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalRecurringInvoiceConditionalRuleDetailReadProvider struct{}

func (syntheticPayPalRecurringInvoiceConditionalRuleDetailReadProvider) GetRecurringInvoiceConditionalRule(_ context.Context, query PayPalRecurringInvoiceConditionalRuleDetailProviderQuery) (PayPalRecurringInvoiceConditionalRuleRaw, error) {
	if query.SeriesID != PayPalRecurringInvoiceConditionalRulesSeriesID || query.ConditionalRuleID != PayPalRecurringInvoiceConditionalRuleDetailReadRuleID {
		return PayPalRecurringInvoiceConditionalRuleRaw{}, ErrPayPalRecurringInvoiceConditionalRuleDetailProvider
	}
	return PayPalRecurringInvoiceConditionalRuleRaw{
		ID: PayPalRecurringInvoiceConditionalRuleDetailReadRuleID, Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
		ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
		Links: []PayPalRecurringInvoiceConditionalRuleRawLink{{Href: "/v2/invoicing/recurring-invoices/RI-BHG1SYNTHETIC0001/conditional-rules/CR-11FF-A725-27C6999C-A699-33CD614E75ED", Rel: "self", Method: "GET"}, {Href: "/private", Rel: "replace", Method: "PUT"}, {Href: "/private", Rel: "delete", Method: "DELETE"}},
	}, nil
}
