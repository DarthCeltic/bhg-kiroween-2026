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
	"time"
)

const (
	PayPalRecurringInvoiceConditionalRulesReadOperation = "paypal.invoice.recurring.conditional_rules.list.read"
	PayPalRecurringInvoiceConditionalRulesReadEndpoint  = "GET /v2/invoicing/recurring-invoices/{id}/conditional-rules"
	PayPalRecurringInvoiceConditionalRulesReadScope     = "https://uri.paypal.com/services/invoicing/invoices/read"
	PayPalRecurringInvoiceConditionalRulesInternal      = "https://uri.paypal.com/services/invoicing/internal"
	PayPalRecurringInvoiceConditionalRulesLegacy        = "https://uri.paypal.com/services/invoicing"
	PayPalRecurringInvoiceConditionalRulesSeriesID      = "RI-BHG1SYNTHETIC0001"
	PayPalRecurringInvoiceConditionalRulesMaxResults    = 10
	PayPalRecurringInvoiceConditionalRulesTimeout       = 5 * time.Second
)

var (
	ErrPayPalRecurringInvoiceConditionalRulesPermission = errors.New("PayPal recurring conditional-rules permission is invalid")
	ErrPayPalRecurringInvoiceConditionalRulesProvider   = errors.New("PayPal recurring conditional-rules reader is unavailable")
	ErrPayPalRecurringInvoiceConditionalRulesResult     = errors.New("PayPal recurring conditional-rules result is invalid")
	payPalRecurringInvoiceConditionalRuleIDPattern      = regexp.MustCompile(`^CR-[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{8}-[A-Z0-9]{4}-[A-Z0-9]{12}$`)
	payPalRecurringInvoiceConditionalRuleValuePattern   = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$`)
)

// PayPalRecurringInvoiceConditionalRulesReadScopes returns all three scopes
// currently documented for recurring-series conditional-rule reads, including
// the legacy invoicing scope. A local acknowledgement does not grant or verify
// any live PayPal permission.
func PayPalRecurringInvoiceConditionalRulesReadScopes() []string {
	return []string{
		PayPalRecurringInvoiceConditionalRulesReadScope,
		PayPalRecurringInvoiceConditionalRulesInternal,
		PayPalRecurringInvoiceConditionalRulesLegacy,
	}
}

type PayPalRecurringInvoiceConditionalRulesReadPermission struct {
	Operation        string
	DocumentedScopes []string
	ReadOnly         bool
	OwnerConfirmed   bool
}

type PayPalRecurringInvoiceConditionalRulesProviderQuery struct {
	SeriesID string
}

type PayPalRecurringInvoiceConditionalRuleRaw struct {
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
	Links           []PayPalRecurringInvoiceConditionalRuleRawLink
}

type PayPalRecurringInvoiceConditionalRuleRawLink struct {
	Href   string
	Rel    string
	Method string
}

type PayPalRecurringInvoiceConditionalRulesProviderResult struct {
	Rules []PayPalRecurringInvoiceConditionalRuleRaw
}

// PayPalRecurringInvoiceConditionalRulesReadProvider has only a read method.
// This slice wires it exclusively to deterministic synthetic data.
type PayPalRecurringInvoiceConditionalRulesReadProvider interface {
	ListRecurringInvoiceConditionalRules(context.Context, PayPalRecurringInvoiceConditionalRulesProviderQuery) (PayPalRecurringInvoiceConditionalRulesProviderResult, error)
}

type PayPalRecurringInvoiceConditionalRuleRow struct {
	Reference       string `json:"reference"`
	Type            string `json:"type"`
	ValueType       string `json:"value_type,omitempty"`
	Value           string `json:"value,omitempty"`
	ExpiryCondition string `json:"expiry_condition"`
	EndDate         string `json:"end_date,omitempty"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type PayPalRecurringInvoiceConditionalRulesPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	DocumentedOAuthScopes   []string `json:"documented_oauth_scopes"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalRecurringInvoiceConditionalRulesReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	DocumentedOAuthScopes     []string  `json:"documented_oauth_scopes"`
	SeriesID                  string    `json:"series_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalRecurringInvoiceConditionalRulesReadResult struct {
	State         string                                                  `json:"state"`
	SyntheticOnly bool                                                    `json:"synthetic_only"`
	SeriesID      string                                                  `json:"series_id"`
	Permission    PayPalRecurringInvoiceConditionalRulesPermissionReceipt `json:"permission"`
	Rules         []PayPalRecurringInvoiceConditionalRuleRow              `json:"rules"`
	Receipt       PayPalRecurringInvoiceConditionalRulesReadReceipt       `json:"receipt"`
}

type PayPalRecurringInvoiceConditionalRulesReadService struct {
	provider PayPalRecurringInvoiceConditionalRulesReadProvider
	now      func() time.Time
}

func NewPayPalRecurringInvoiceConditionalRulesReadService(provider PayPalRecurringInvoiceConditionalRulesReadProvider) *PayPalRecurringInvoiceConditionalRulesReadService {
	return &PayPalRecurringInvoiceConditionalRulesReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalRecurringInvoiceConditionalRulesReadService() *PayPalRecurringInvoiceConditionalRulesReadService {
	return NewPayPalRecurringInvoiceConditionalRulesReadService(syntheticPayPalRecurringInvoiceConditionalRulesReadProvider{})
}

func (service *PayPalRecurringInvoiceConditionalRulesReadService) Read(
	ctx context.Context,
	permission PayPalRecurringInvoiceConditionalRulesReadPermission,
) (PayPalRecurringInvoiceConditionalRulesReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesProvider
	}
	if permission.Operation != PayPalRecurringInvoiceConditionalRulesReadOperation ||
		!equalPayPalRecurringInvoiceConditionalRulesScopes(permission.DocumentedScopes, PayPalRecurringInvoiceConditionalRulesReadScopes()) ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesPermission
	}
	if ctx == nil {
		return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalRecurringInvoiceConditionalRulesTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesProvider
	}
	providerResult, err := service.provider.ListRecurringInvoiceConditionalRules(readContext, PayPalRecurringInvoiceConditionalRulesProviderQuery{SeriesID: PayPalRecurringInvoiceConditionalRulesSeriesID})
	if err != nil || readContext.Err() != nil {
		return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesProvider
	}
	if len(providerResult.Rules) > PayPalRecurringInvoiceConditionalRulesMaxResults {
		return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesResult
	}
	rows := make([]PayPalRecurringInvoiceConditionalRuleRow, 0, len(providerResult.Rules))
	seen := make(map[string]struct{}, len(providerResult.Rules))
	for _, raw := range providerResult.Rules {
		row, ok := redactPayPalRecurringInvoiceConditionalRule(raw)
		if !ok {
			return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesResult
		}
		if _, duplicate := seen[row.Reference]; duplicate {
			return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesResult
		}
		seen[row.Reference] = struct{}{}
		rows = append(rows, row)
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesProvider
	}
	queryDigest := payPalRecurringInvoiceConditionalRulesQueryDigest()
	resultBytes, err := json.Marshal(struct {
		SeriesID string                                     `json:"series_id"`
		Rules    []PayPalRecurringInvoiceConditionalRuleRow `json:"rules"`
	}{SeriesID: PayPalRecurringInvoiceConditionalRulesSeriesID, Rules: rows})
	if err != nil {
		return PayPalRecurringInvoiceConditionalRulesReadResult{}, ErrPayPalRecurringInvoiceConditionalRulesResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	receipt := newPayPalRecurringInvoiceConditionalRulesReadReceipt(queryDigest, resultDigest, len(rows), now)
	scopes := PayPalRecurringInvoiceConditionalRulesReadScopes()
	return PayPalRecurringInvoiceConditionalRulesReadResult{
		State: "known", SyntheticOnly: true, SeriesID: PayPalRecurringInvoiceConditionalRulesSeriesID,
		Permission: PayPalRecurringInvoiceConditionalRulesPermissionReceipt{
			Operation: PayPalRecurringInvoiceConditionalRulesReadOperation, ProviderOperation: PayPalRecurringInvoiceConditionalRulesReadEndpoint,
			DocumentedOAuthScopes: append([]string(nil), scopes...), Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Rules: rows, Receipt: receipt,
	}, nil
}

func redactPayPalRecurringInvoiceConditionalRule(raw PayPalRecurringInvoiceConditionalRuleRaw) (PayPalRecurringInvoiceConditionalRuleRow, bool) {
	if !payPalRecurringInvoiceConditionalRuleIDPattern.MatchString(raw.ID) || raw.CreatedAt == "" || raw.UpdatedAt == "" {
		return PayPalRecurringInvoiceConditionalRuleRow{}, false
	}
	created, createdErr := time.Parse(time.RFC3339, raw.CreatedAt)
	updated, updatedErr := time.Parse(time.RFC3339, raw.UpdatedAt)
	if createdErr != nil || updatedErr != nil || updated.Before(created) {
		return PayPalRecurringInvoiceConditionalRuleRow{}, false
	}
	if raw.ExpiryCondition != "SEVEN_DAYS_AFTER_ISSUE_DATE" && raw.ExpiryCondition != "SPECIFIC_DATE" {
		return PayPalRecurringInvoiceConditionalRuleRow{}, false
	}
	if raw.EndDate != "" && !isPayPalRecurringInvoiceConditionalRuleDate(raw.EndDate) {
		return PayPalRecurringInvoiceConditionalRuleRow{}, false
	}
	if raw.ExpiryCondition == "SPECIFIC_DATE" && raw.EndDate == "" {
		return PayPalRecurringInvoiceConditionalRuleRow{}, false
	}
	row := PayPalRecurringInvoiceConditionalRuleRow{
		Reference: payPalRecurringInvoiceConditionalRuleReference(raw.ID), Type: raw.Type,
		ExpiryCondition: raw.ExpiryCondition, EndDate: raw.EndDate,
		CreatedAt: created.UTC().Format(time.RFC3339), UpdatedAt: updated.UTC().Format(time.RFC3339),
	}
	switch raw.Type {
	case "AUTO_CANCEL":
		if raw.ValueType != "" || raw.Value != "" {
			return PayPalRecurringInvoiceConditionalRuleRow{}, false
		}
	case "EARLY_PAYMENT_DISCOUNT":
		value, err := strconv.ParseFloat(raw.Value, 64)
		if err != nil || value <= 0 || value > 1000000000 || !payPalRecurringInvoiceConditionalRuleValuePattern.MatchString(raw.Value) {
			return PayPalRecurringInvoiceConditionalRuleRow{}, false
		}
		switch raw.ValueType {
		case "PERCENT":
			if value > 100 {
				return PayPalRecurringInvoiceConditionalRuleRow{}, false
			}
		case "AMOUNT":
		default:
			return PayPalRecurringInvoiceConditionalRuleRow{}, false
		}
		row.ValueType = raw.ValueType
		row.Value = raw.Value
	default:
		return PayPalRecurringInvoiceConditionalRuleRow{}, false
	}
	return row, true
}

func isPayPalRecurringInvoiceConditionalRuleDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func payPalRecurringInvoiceConditionalRuleReference(id string) string {
	hash := sha256.Sum256([]byte("bhg/paypal-recurring-invoice-conditional-rule-reference/v1\n" + id))
	return "rrcr_" + hex.EncodeToString(hash[:8])
}

func payPalRecurringInvoiceConditionalRulesQueryDigest() string {
	idHash := sha256.Sum256([]byte(PayPalRecurringInvoiceConditionalRulesSeriesID))
	canonical := fmt.Sprintf("bhg/paypal-recurring-invoice-conditional-rules-query/v1\n%s\n%s", PayPalRecurringInvoiceConditionalRulesReadEndpoint, hex.EncodeToString(idHash[:]))
	hash := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(hash[:])
}

func newPayPalRecurringInvoiceConditionalRulesReadReceipt(queryDigest, resultDigest string, count int, now time.Time) PayPalRecurringInvoiceConditionalRulesReadReceipt {
	scopes := PayPalRecurringInvoiceConditionalRulesReadScopes()
	canonical, _ := json.Marshal(struct {
		Operation    string    `json:"operation"`
		SeriesID     string    `json:"series_id"`
		QueryDigest  string    `json:"query_sha256"`
		ResultDigest string    `json:"result_sha256"`
		Count        int       `json:"result_count"`
		CreatedAt    time.Time `json:"created_at"`
	}{PayPalRecurringInvoiceConditionalRulesReadOperation, PayPalRecurringInvoiceConditionalRulesSeriesID, queryDigest, resultDigest, count, now})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalRecurringInvoiceConditionalRulesReadReceipt{
		ReceiptID: "prcrr_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: now,
		Operation: PayPalRecurringInvoiceConditionalRulesReadOperation, ProviderOperation: PayPalRecurringInvoiceConditionalRulesReadEndpoint,
		DocumentedOAuthScopes: append([]string(nil), scopes...), SeriesID: PayPalRecurringInvoiceConditionalRulesSeriesID,
		QuerySHA256: queryDigest, ResultSHA256: resultDigest, ResultCount: count,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

func equalPayPalRecurringInvoiceConditionalRulesScopes(left, right []string) bool {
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

type syntheticPayPalRecurringInvoiceConditionalRulesReadProvider struct{}

func (syntheticPayPalRecurringInvoiceConditionalRulesReadProvider) ListRecurringInvoiceConditionalRules(_ context.Context, query PayPalRecurringInvoiceConditionalRulesProviderQuery) (PayPalRecurringInvoiceConditionalRulesProviderResult, error) {
	if query.SeriesID != PayPalRecurringInvoiceConditionalRulesSeriesID {
		return PayPalRecurringInvoiceConditionalRulesProviderResult{}, ErrPayPalRecurringInvoiceConditionalRulesProvider
	}
	return PayPalRecurringInvoiceConditionalRulesProviderResult{Rules: []PayPalRecurringInvoiceConditionalRuleRaw{
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75ED", Type: "EARLY_PAYMENT_DISCOUNT", ValueType: "PERCENT", Value: "5",
			ExpiryCondition: "SEVEN_DAYS_AFTER_ISSUE_DATE", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-01T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []PayPalRecurringInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "update", Method: "PUT"}},
		},
		{
			ID: "CR-11FF-A725-27C6999C-A699-33CD614E75EC", Type: "AUTO_CANCEL",
			ExpiryCondition: "SPECIFIC_DATE", EndDate: "2026-12-31", CreatedAt: "2026-11-01T12:00:00Z", UpdatedAt: "2026-11-02T12:00:00Z",
			RecipientEmail: "private-recipient@example.test", MerchantMemo: "private merchant memo",
			Links: []PayPalRecurringInvoiceConditionalRuleRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "delete", Method: "DELETE"}},
		},
	}}, nil
}
