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
	PayPalInvoiceReminderConfigurationReadOperation = "paypal.invoice.reminder.configuration.list.read"
	PayPalInvoiceReminderConfigurationReadEndpoint  = "GET /v2/invoicing/reminders"
	PayPalInvoiceReminderInvoiceScope               = "https://uri.paypal.com/services/invoicing/invoices/readwrite"
	PayPalInvoiceReminderInternalScope              = "https://uri.paypal.com/services/invoicing/internal"
	PayPalInvoiceReminderConfigurationMaxResults    = 2
	PayPalInvoiceReminderConfigurationTimeout       = 5 * time.Second
)

var (
	ErrPayPalInvoiceReminderConfigurationPermission = errors.New("PayPal invoice reminder configuration read permission is invalid")
	ErrPayPalInvoiceReminderConfigurationQuery      = errors.New("PayPal invoice reminder configuration query is invalid")
	ErrPayPalInvoiceReminderConfigurationProvider   = errors.New("PayPal invoice reminder configuration provider is unavailable")
	ErrPayPalInvoiceReminderConfigurationResult     = errors.New("PayPal invoice reminder configuration result is invalid")
	payPalInvoiceReminderConfigIDPattern            = regexp.MustCompile(`^RC-[A-Z0-9]{17}$`)
)

// PayPalInvoiceReminderConfigurationReadScopes returns the exact scope set
// listed by PayPal's current Invoicing v2 endpoint reference. The synthetic
// reader does not request or verify either scope.
func PayPalInvoiceReminderConfigurationReadScopes() []string {
	return []string{PayPalInvoiceReminderInvoiceScope, PayPalInvoiceReminderInternalScope}
}

type PayPalInvoiceReminderConfigurationReadQuery struct {
	Type string
}

type PayPalInvoiceReminderConfigurationReadPermission struct {
	Operation        string
	DocumentedScopes []string
	ReadOnly         bool
	OwnerConfirmed   bool
}

type PayPalInvoiceReminderConfigurationProviderQuery struct {
	Type        string
	MaximumRows int
}

type PayPalInvoiceReminderConfigurationRawInterval struct {
	Unit  string
	Value int
}

type PayPalInvoiceReminderConfigurationRawNotification struct {
	SendToInvoicer bool
}

type PayPalInvoiceReminderConfigurationRawMetadata struct {
	CreatedTime string
	UpdatedTime string
}

type PayPalInvoiceReminderConfigurationRawLink struct {
	Href   string
	Rel    string
	Method string
}

// PayPalInvoiceReminderConfigurationRaw contains provider-shaped fields.
// Identifiers, timestamps, HATEOAS links, and any incidental contact fields
// are used only inside the adapter and are not returned by this consumer.
type PayPalInvoiceReminderConfigurationRaw struct {
	ID           string
	Type         string
	Status       string
	Interval     PayPalInvoiceReminderConfigurationRawInterval
	Repetition   int
	Notification *PayPalInvoiceReminderConfigurationRawNotification
	Metadata     *PayPalInvoiceReminderConfigurationRawMetadata
	Links        []PayPalInvoiceReminderConfigurationRawLink
}

type PayPalInvoiceReminderConfigurationProviderResult struct {
	Configurations []PayPalInvoiceReminderConfigurationRaw
}

// PayPalInvoiceReminderConfigurationReadProvider is a read-only port. It has
// no methods for setup, update, suspension, or resume operations.
type PayPalInvoiceReminderConfigurationReadProvider interface {
	ListInvoiceReminderConfigurations(context.Context, PayPalInvoiceReminderConfigurationProviderQuery) (PayPalInvoiceReminderConfigurationProviderResult, error)
}

type PayPalInvoiceReminderConfigurationPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	DocumentedOAuthScopes   []string `json:"documented_oauth_scopes"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalInvoiceReminderConfigurationRow struct {
	Label          string `json:"label"`
	Reference      string `json:"reference"`
	Type           string `json:"type"`
	Status         string `json:"status"`
	IntervalUnit   string `json:"interval_unit"`
	IntervalValue  int    `json:"interval_value"`
	Repetition     int    `json:"repetition"`
	SendToInvoicer bool   `json:"send_to_invoicer"`
}

type PayPalInvoiceReminderConfigurationReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	DocumentedOAuthScopes     []string  `json:"documented_oauth_scopes"`
	FilterType                string    `json:"filter_type"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	MaximumResults            int       `json:"maximum_results"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalInvoiceReminderConfigurationList struct {
	State          string                                              `json:"state"`
	SyntheticOnly  bool                                                `json:"synthetic_only"`
	FilterType     string                                              `json:"filter_type"`
	Permission     PayPalInvoiceReminderConfigurationPermissionReceipt `json:"permission"`
	Configurations []PayPalInvoiceReminderConfigurationRow             `json:"configurations"`
	Receipt        PayPalInvoiceReminderConfigurationReadReceipt       `json:"receipt"`
}

type PayPalInvoiceReminderConfigurationReadService struct {
	provider PayPalInvoiceReminderConfigurationReadProvider
	now      func() time.Time
}

func NewPayPalInvoiceReminderConfigurationReadService(provider PayPalInvoiceReminderConfigurationReadProvider) *PayPalInvoiceReminderConfigurationReadService {
	return &PayPalInvoiceReminderConfigurationReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalInvoiceReminderConfigurationReadService() *PayPalInvoiceReminderConfigurationReadService {
	return NewPayPalInvoiceReminderConfigurationReadService(syntheticPayPalInvoiceReminderConfigurationProvider{})
}

func (service *PayPalInvoiceReminderConfigurationReadService) List(
	ctx context.Context,
	query PayPalInvoiceReminderConfigurationReadQuery,
	permission PayPalInvoiceReminderConfigurationReadPermission,
) (PayPalInvoiceReminderConfigurationList, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationProvider
	}
	if permission.Operation != PayPalInvoiceReminderConfigurationReadOperation ||
		!equalPayPalInvoiceReminderScopes(permission.DocumentedScopes, PayPalInvoiceReminderConfigurationReadScopes()) ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationPermission
	}
	normalized, err := normalizePayPalInvoiceReminderConfigurationQuery(query)
	if err != nil {
		return PayPalInvoiceReminderConfigurationList{}, err
	}
	if ctx == nil {
		return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalInvoiceReminderConfigurationTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationProvider
	}
	page, err := service.provider.ListInvoiceReminderConfigurations(readContext, PayPalInvoiceReminderConfigurationProviderQuery{
		Type: normalized.Type, MaximumRows: PayPalInvoiceReminderConfigurationMaxResults,
	})
	if err != nil || readContext.Err() != nil {
		return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationProvider
	}
	if len(page.Configurations) > PayPalInvoiceReminderConfigurationMaxResults {
		return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationResult
	}
	rows := make([]PayPalInvoiceReminderConfigurationRow, 0, len(page.Configurations))
	seenTypes := make(map[string]struct{}, len(page.Configurations))
	for _, raw := range page.Configurations {
		row, ok := redactPayPalInvoiceReminderConfiguration(raw)
		if !ok || (normalized.Type != "" && raw.Type != normalized.Type) {
			return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationResult
		}
		if _, duplicate := seenTypes[row.Type]; duplicate {
			return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationResult
		}
		seenTypes[row.Type] = struct{}{}
		rows = append(rows, row)
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationProvider
	}
	queryDigest := payPalInvoiceReminderConfigurationQueryDigest(normalized)
	resultBytes, err := json.Marshal(struct {
		FilterType     string                                  `json:"filter_type"`
		Configurations []PayPalInvoiceReminderConfigurationRow `json:"configurations"`
	}{FilterType: normalized.Type, Configurations: rows})
	if err != nil {
		return PayPalInvoiceReminderConfigurationList{}, ErrPayPalInvoiceReminderConfigurationResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	receipt := newPayPalInvoiceReminderConfigurationReadReceipt(normalized.Type, queryDigest, resultDigest, len(rows), now)
	scopes := PayPalInvoiceReminderConfigurationReadScopes()
	return PayPalInvoiceReminderConfigurationList{
		State:         "known",
		SyntheticOnly: true,
		FilterType:    normalized.Type,
		Permission: PayPalInvoiceReminderConfigurationPermissionReceipt{
			Operation:               PayPalInvoiceReminderConfigurationReadOperation,
			ProviderOperation:       PayPalInvoiceReminderConfigurationReadEndpoint,
			DocumentedOAuthScopes:   append([]string(nil), scopes...),
			Access:                  "read_only",
			OwnerConfirmed:          true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Configurations: rows,
		Receipt:        receipt,
	}, nil
}

func normalizePayPalInvoiceReminderConfigurationQuery(query PayPalInvoiceReminderConfigurationReadQuery) (PayPalInvoiceReminderConfigurationReadQuery, error) {
	if query.Type != "" && query.Type != "BEFORE_DUE" && query.Type != "AFTER_DUE" {
		return PayPalInvoiceReminderConfigurationReadQuery{}, ErrPayPalInvoiceReminderConfigurationQuery
	}
	return query, nil
}

func equalPayPalInvoiceReminderScopes(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range want {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

func redactPayPalInvoiceReminderConfiguration(raw PayPalInvoiceReminderConfigurationRaw) (PayPalInvoiceReminderConfigurationRow, bool) {
	if !payPalInvoiceReminderConfigIDPattern.MatchString(raw.ID) ||
		(raw.Type != "BEFORE_DUE" && raw.Type != "AFTER_DUE") ||
		(raw.Status != "ACTIVE" && raw.Status != "INACTIVE") ||
		raw.Interval.Unit != "DAY" || raw.Interval.Value < 1 || raw.Interval.Value > 7 ||
		raw.Repetition < 1 || raw.Repetition > 7 || (raw.Type == "BEFORE_DUE" && raw.Repetition != 1) {
		return PayPalInvoiceReminderConfigurationRow{}, false
	}
	digest := sha256.Sum256([]byte("bhg/paypal-invoice-reminder-configuration/v1\n" + raw.ID))
	label := "Before due"
	if raw.Type == "AFTER_DUE" {
		label = "After due"
	}
	sendToInvoicer := false // The API schema's default when notification is omitted.
	if raw.Notification != nil {
		sendToInvoicer = raw.Notification.SendToInvoicer
	}
	return PayPalInvoiceReminderConfigurationRow{
		Label: label, Reference: "prc_" + hex.EncodeToString(digest[:])[:16],
		Type: raw.Type, Status: raw.Status, IntervalUnit: raw.Interval.Unit, IntervalValue: raw.Interval.Value,
		Repetition: raw.Repetition, SendToInvoicer: sendToInvoicer,
	}, true
}

func payPalInvoiceReminderConfigurationQueryDigest(query PayPalInvoiceReminderConfigurationReadQuery) string {
	filter := query.Type
	if filter == "" {
		filter = "ALL"
	}
	canonical := fmt.Sprintf("bhg/paypal-invoice-reminder-configuration-query/v1\n%s\n%s\nmax=%d", PayPalInvoiceReminderConfigurationReadEndpoint, filter, PayPalInvoiceReminderConfigurationMaxResults)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalInvoiceReminderConfigurationReadReceipt(filter, queryDigest, resultDigest string, count int, createdAt time.Time) PayPalInvoiceReminderConfigurationReadReceipt {
	scopes := PayPalInvoiceReminderConfigurationReadScopes()
	canonical := fmt.Sprintf("bhg/paypal-invoice-reminder-configuration-read-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s\n%d\n%d\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalInvoiceReminderConfigurationReadOperation, PayPalInvoiceReminderConfigurationReadEndpoint,
		scopes[0], scopes[1], queryDigest, resultDigest, count, PayPalInvoiceReminderConfigurationMaxResults,
		"deterministic_synthetic_fake", "synthetic_only", "read_only", "no_external_provider_contact", "no_provider_writes",
		createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalInvoiceReminderConfigurationReadReceipt{
		ReceiptID: "prcr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalInvoiceReminderConfigurationReadOperation, ProviderOperation: PayPalInvoiceReminderConfigurationReadEndpoint,
		DocumentedOAuthScopes: scopes, FilterType: filter, QuerySHA256: queryDigest, ResultSHA256: resultDigest,
		ResultCount: count, MaximumResults: PayPalInvoiceReminderConfigurationMaxResults,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalInvoiceReminderConfigurationProvider struct{}

func (syntheticPayPalInvoiceReminderConfigurationProvider) ListInvoiceReminderConfigurations(_ context.Context, query PayPalInvoiceReminderConfigurationProviderQuery) (PayPalInvoiceReminderConfigurationProviderResult, error) {
	if query.MaximumRows != PayPalInvoiceReminderConfigurationMaxResults ||
		(query.Type != "" && query.Type != "BEFORE_DUE" && query.Type != "AFTER_DUE") {
		return PayPalInvoiceReminderConfigurationProviderResult{}, ErrPayPalInvoiceReminderConfigurationQuery
	}
	rows := []PayPalInvoiceReminderConfigurationRaw{
		{ID: "RC-SYNTHREMINDER0001", Type: "BEFORE_DUE", Status: "ACTIVE", Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 2}, Repetition: 1},
		{ID: "RC-SYNTHREMINDER0002", Type: "AFTER_DUE", Status: "INACTIVE", Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 3}, Repetition: 2, Notification: &PayPalInvoiceReminderConfigurationRawNotification{SendToInvoicer: true}},
	}
	if query.Type != "" {
		for _, row := range rows {
			if row.Type == query.Type {
				return PayPalInvoiceReminderConfigurationProviderResult{Configurations: []PayPalInvoiceReminderConfigurationRaw{row}}, nil
			}
		}
		return PayPalInvoiceReminderConfigurationProviderResult{Configurations: []PayPalInvoiceReminderConfigurationRaw{}}, nil
	}
	return PayPalInvoiceReminderConfigurationProviderResult{Configurations: rows}, nil
}
