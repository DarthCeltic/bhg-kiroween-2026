package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	PayPalInvoiceConditionalRulesReadOperation = "paypal.invoice.conditional_rules.list.read"
	PayPalInvoiceConditionalRulesReadEndpoint  = "GET /v2/invoicing/invoices/{id}/conditional-rules"
	PayPalInvoiceConditionalRulesReadScope     = "https://uri.paypal.com/services/invoicing/invoices/read"
	PayPalInvoiceConditionalRulesReadMaxRules  = 10
	PayPalInvoiceConditionalRulesReadTimeout   = 5 * time.Second
)

var (
	ErrPayPalInvoiceConditionalRulesPermission = errors.New("PayPal invoice conditional-rules permission is invalid")
	ErrPayPalInvoiceConditionalRulesQuery      = errors.New("PayPal invoice conditional-rules query is invalid")
	ErrPayPalInvoiceConditionalRulesProvider   = errors.New("PayPal invoice conditional-rules reader is unavailable")
	ErrPayPalInvoiceConditionalRulesResult     = errors.New("PayPal invoice conditional-rules result is invalid")
	payPalConditionalInvoiceIDPattern          = regexp.MustCompile(`^INV2-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$`)
	payPalConditionalRuleIDPattern             = regexp.MustCompile(`^CR-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{8}-[A-Z0-9]{4}-[A-Z0-9]{12}$`)
	payPalConditionalRuleValuePattern          = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$`)
)

// PayPalInvoiceConditionalRulesReadScopes returns the exact invoice-read
// scope documented for PayPal's invoice conditional-rule list operation. A
// local synthetic acknowledgement is not evidence of live account permission.
func PayPalInvoiceConditionalRulesReadScopes() []string {
	return []string{PayPalInvoiceConditionalRulesReadScope}
}

type PayPalInvoiceConditionalRulesReadQuery struct {
	InvoiceID string
}

type PayPalInvoiceConditionalRulesReadPermission struct {
	Operation        string
	DocumentedScopes []string
	ReadOnly         bool
	OwnerConfirmed   bool
}

type PayPalInvoiceConditionalRulesProviderQuery struct {
	InvoiceID string
}

type PayPalInvoiceConditionalRuleRaw struct {
	ID              string
	Type            string
	ValueType       string
	Value           string
	ExpiryCondition string
	EndDate         string
	CreatedAt       string
	UpdatedAt       string
	RecipientEmail  string
	MerchantMemo    string
	Links           []PayPalInvoiceConditionalRuleRawLink
}

type PayPalInvoiceConditionalRuleRawLink struct {
	Href   string
	Rel    string
	Method string
}

type PayPalInvoiceConditionalRulesProviderResult struct {
	Rules []PayPalInvoiceConditionalRuleRaw
}

// PayPalInvoiceConditionalRulesReadProvider is deliberately read-only and is
// used here only by deterministic synthetic fixtures. No live provider client
// implements this contract in this slice.
type PayPalInvoiceConditionalRulesReadProvider interface {
	ListInvoiceConditionalRules(context.Context, PayPalInvoiceConditionalRulesProviderQuery) (PayPalInvoiceConditionalRulesProviderResult, error)
}

type PayPalInvoiceConditionalRuleRow struct {
	Reference       string `json:"reference"`
	Type            string `json:"type"`
	ValueType       string `json:"value_type,omitempty"`
	Value           string `json:"value,omitempty"`
	ExpiryCondition string `json:"expiry_condition"`
	EndDate         string `json:"end_date,omitempty"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type PayPalInvoiceConditionalRulesPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	DocumentedOAuthScopes   []string `json:"documented_oauth_scopes"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalInvoiceConditionalRulesReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	DocumentedOAuthScopes     []string  `json:"documented_oauth_scopes"`
	InvoiceID                 string    `json:"invoice_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalInvoiceConditionalRulesReadResult struct {
	State         string                                         `json:"state"`
	SyntheticOnly bool                                           `json:"synthetic_only"`
	InvoiceID     string                                         `json:"invoice_id"`
	Permission    PayPalInvoiceConditionalRulesPermissionReceipt `json:"permission"`
	Rules         []PayPalInvoiceConditionalRuleRow              `json:"rules"`
	Receipt       PayPalInvoiceConditionalRulesReadReceipt       `json:"receipt"`
}

type PayPalInvoiceConditionalRulesReadService struct {
	provider PayPalInvoiceConditionalRulesReadProvider
	now      func() time.Time
}

func NewPayPalInvoiceConditionalRulesReadService(provider PayPalInvoiceConditionalRulesReadProvider) *PayPalInvoiceConditionalRulesReadService {
	return &PayPalInvoiceConditionalRulesReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalInvoiceConditionalRulesReadService() *PayPalInvoiceConditionalRulesReadService {
	return NewPayPalInvoiceConditionalRulesReadService(syntheticPayPalInvoiceConditionalRulesReadProvider{})
}

func (service *PayPalInvoiceConditionalRulesReadService) Read(
	ctx context.Context,
	query PayPalInvoiceConditionalRulesReadQuery,
	permission PayPalInvoiceConditionalRulesReadPermission,
) (PayPalInvoiceConditionalRulesReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesProvider
	}
	if permission.Operation != PayPalInvoiceConditionalRulesReadOperation ||
		!equalPayPalInvoiceConditionalRulesScopes(permission.DocumentedScopes, PayPalInvoiceConditionalRulesReadScopes()) ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesPermission
	}
	normalized, err := normalizePayPalInvoiceConditionalRulesReadQuery(query)
	if err != nil {
		return PayPalInvoiceConditionalRulesReadResult{}, err
	}
	if ctx == nil {
		return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalInvoiceConditionalRulesReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesProvider
	}
	providerResult, err := service.provider.ListInvoiceConditionalRules(readContext, PayPalInvoiceConditionalRulesProviderQuery{InvoiceID: normalized.InvoiceID})
	if err != nil || readContext.Err() != nil {
		return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesProvider
	}
	if len(providerResult.Rules) > PayPalInvoiceConditionalRulesReadMaxRules {
		return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesResult
	}
	rows := make([]PayPalInvoiceConditionalRuleRow, 0, len(providerResult.Rules))
	seen := make(map[string]struct{}, len(providerResult.Rules))
	for _, raw := range providerResult.Rules {
		row, ok := redactPayPalInvoiceConditionalRule(raw)
		if !ok {
			return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesResult
		}
		if _, duplicate := seen[row.Reference]; duplicate {
			return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesResult
		}
		seen[row.Reference] = struct{}{}
		rows = append(rows, row)
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesProvider
	}
	queryDigest := payPalInvoiceConditionalRulesQueryDigest(normalized)
	resultBytes, err := json.Marshal(struct {
		InvoiceID string                            `json:"invoice_id"`
		Rules     []PayPalInvoiceConditionalRuleRow `json:"rules"`
	}{InvoiceID: normalized.InvoiceID, Rules: rows})
	if err != nil {
		return PayPalInvoiceConditionalRulesReadResult{}, ErrPayPalInvoiceConditionalRulesResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	receipt := newPayPalInvoiceConditionalRulesReadReceipt(normalized.InvoiceID, queryDigest, resultDigest, len(rows), now)
	scopes := PayPalInvoiceConditionalRulesReadScopes()
	return PayPalInvoiceConditionalRulesReadResult{
		State: "known", SyntheticOnly: true, InvoiceID: normalized.InvoiceID,
		Permission: PayPalInvoiceConditionalRulesPermissionReceipt{
			Operation: PayPalInvoiceConditionalRulesReadOperation, ProviderOperation: PayPalInvoiceConditionalRulesReadEndpoint,
			DocumentedOAuthScopes: append([]string(nil), scopes...), Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Rules: rows, Receipt: receipt,
	}, nil
}

func normalizePayPalInvoiceConditionalRulesReadQuery(query PayPalInvoiceConditionalRulesReadQuery) (PayPalInvoiceConditionalRulesReadQuery, error) {
	if query.InvoiceID != strings.TrimSpace(query.InvoiceID) || !payPalConditionalInvoiceIDPattern.MatchString(query.InvoiceID) {
		return PayPalInvoiceConditionalRulesReadQuery{}, ErrPayPalInvoiceConditionalRulesQuery
	}
	return query, nil
}

func redactPayPalInvoiceConditionalRule(raw PayPalInvoiceConditionalRuleRaw) (PayPalInvoiceConditionalRuleRow, bool) {
	if !payPalConditionalRuleIDPattern.MatchString(raw.ID) {
		return PayPalInvoiceConditionalRuleRow{}, false
	}
	if raw.CreatedAt == "" || raw.UpdatedAt == "" {
		return PayPalInvoiceConditionalRuleRow{}, false
	}
	created, createdErr := time.Parse(time.RFC3339, raw.CreatedAt)
	updated, updatedErr := time.Parse(time.RFC3339, raw.UpdatedAt)
	if createdErr != nil || updatedErr != nil || updated.Before(created) {
		return PayPalInvoiceConditionalRuleRow{}, false
	}
	if raw.EndDate != "" && !isPayPalInvoiceConditionalRuleDate(raw.EndDate) {
		return PayPalInvoiceConditionalRuleRow{}, false
	}
	if raw.ExpiryCondition != "SEVEN_DAYS_AFTER_ISSUE_DATE" && raw.ExpiryCondition != "SPECIFIC_DATE" {
		return PayPalInvoiceConditionalRuleRow{}, false
	}
	if raw.ExpiryCondition == "SPECIFIC_DATE" && raw.EndDate == "" {
		return PayPalInvoiceConditionalRuleRow{}, false
	}
	row := PayPalInvoiceConditionalRuleRow{
		Reference: payPalInvoiceConditionalRuleReference(raw.ID), Type: raw.Type,
		ExpiryCondition: raw.ExpiryCondition, EndDate: raw.EndDate,
		CreatedAt: created.UTC().Format(time.RFC3339), UpdatedAt: updated.UTC().Format(time.RFC3339),
	}
	switch raw.Type {
	case "AUTO_CANCEL":
		if raw.ValueType != "" || raw.Value != "" {
			return PayPalInvoiceConditionalRuleRow{}, false
		}
	case "EARLY_PAYMENT_DISCOUNT":
		value, err := strconv.ParseFloat(raw.Value, 64)
		if err != nil || value <= 0 || value > 1000000000 || !payPalConditionalRuleValuePattern.MatchString(raw.Value) {
			return PayPalInvoiceConditionalRuleRow{}, false
		}
		switch raw.ValueType {
		case "PERCENT":
			if value > 100 {
				return PayPalInvoiceConditionalRuleRow{}, false
			}
		case "AMOUNT":
		default:
			return PayPalInvoiceConditionalRuleRow{}, false
		}
		row.ValueType = raw.ValueType
		row.Value = raw.Value
	default:
		return PayPalInvoiceConditionalRuleRow{}, false
	}
	return row, true
}

func isPayPalInvoiceConditionalRuleDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func payPalInvoiceConditionalRulesQueryDigest(query PayPalInvoiceConditionalRulesReadQuery) string {
	invoiceHash := sha256.Sum256([]byte(query.InvoiceID))
	canonical := fmt.Sprintf("bhg/paypal-invoice-conditional-rules-query/v1\n%s\n%s", PayPalInvoiceConditionalRulesReadEndpoint, hex.EncodeToString(invoiceHash[:]))
	hash := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(hash[:])
}

func payPalInvoiceConditionalRuleReference(id string) string {
	hash := sha256.Sum256([]byte("bhg/paypal-invoice-conditional-rule-reference/v1\n" + id))
	return "crr_" + hex.EncodeToString(hash[:8])
}

func newPayPalInvoiceConditionalRulesReadReceipt(invoiceID, queryDigest, resultDigest string, count int, now time.Time) PayPalInvoiceConditionalRulesReadReceipt {
	scopes := PayPalInvoiceConditionalRulesReadScopes()
	canonical, _ := json.Marshal(struct {
		Operation    string    `json:"operation"`
		InvoiceID    string    `json:"invoice_id"`
		QueryDigest  string    `json:"query_sha256"`
		ResultDigest string    `json:"result_sha256"`
		Count        int       `json:"result_count"`
		CreatedAt    time.Time `json:"created_at"`
	}{PayPalInvoiceConditionalRulesReadOperation, invoiceID, queryDigest, resultDigest, count, now})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalInvoiceConditionalRulesReadReceipt{
		ReceiptID: "picrr_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: now,
		Operation: PayPalInvoiceConditionalRulesReadOperation, ProviderOperation: PayPalInvoiceConditionalRulesReadEndpoint,
		DocumentedOAuthScopes: append([]string(nil), scopes...), InvoiceID: invoiceID,
		QuerySHA256: queryDigest, ResultSHA256: resultDigest, ResultCount: count,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

func equalPayPalInvoiceConditionalRulesScopes(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range right {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

type syntheticPayPalInvoiceConditionalRulesReadProvider struct{}

func (syntheticPayPalInvoiceConditionalRulesReadProvider) ListInvoiceConditionalRules(_ context.Context, query PayPalInvoiceConditionalRulesProviderQuery) (PayPalInvoiceConditionalRulesProviderResult, error) {
	if query.InvoiceID != "INV2-BHG1-SYN1-DEMO-0001" {
		return PayPalInvoiceConditionalRulesProviderResult{Rules: []PayPalInvoiceConditionalRuleRaw{}}, nil
	}
	return PayPalInvoiceConditionalRulesProviderResult{Rules: []PayPalInvoiceConditionalRuleRaw{
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75ED", Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
			ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []PayPalInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "delete", Method: "DELETE"}},
		},
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75EC", Type: "AUTO_CANCEL",
			ExpiryCondition: "SPECIFIC_DATE", EndDate: "2026-12-31", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-02T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []PayPalInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "delete", Method: "DELETE"}},
		},
	}}, nil
}
