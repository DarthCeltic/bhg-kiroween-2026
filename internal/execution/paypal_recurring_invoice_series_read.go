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
	PayPalRecurringInvoiceSeriesReadOperation = "paypal.invoice.recurring.series.show.read"
	PayPalRecurringInvoiceSeriesReadEndpoint  = "GET /v2/invoicing/recurring-invoices/{id}"
	PayPalRecurringInvoiceSeriesReadScope     = "https://uri.paypal.com/services/invoicing/invoices/readwrite"
	PayPalRecurringInvoiceSeriesReadInternal  = "https://uri.paypal.com/services/invoicing/internal"
	PayPalRecurringInvoiceSeriesReadTimeout   = 5 * time.Second
)

var (
	ErrPayPalRecurringInvoiceSeriesReadPermission = errors.New("PayPal recurring-series detail permission is invalid")
	ErrPayPalRecurringInvoiceSeriesReadQuery      = errors.New("PayPal recurring-series detail query is invalid")
	ErrPayPalRecurringInvoiceSeriesReadProvider   = errors.New("PayPal recurring-series detail reader is unavailable")
	ErrPayPalRecurringInvoiceSeriesReadResult     = errors.New("PayPal recurring-series detail result is invalid")
	ErrPayPalRecurringInvoiceSeriesReadNotFound   = errors.New("synthetic PayPal recurring series was not found")
	payPalRecurringInvoiceSeriesReadIDPattern     = regexp.MustCompile(`^RI-[A-Z0-9]{17}$`)
	payPalRecurringInvoiceSeriesReadValuePattern  = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$`)
	payPalRecurringInvoiceSeriesCurrencyPattern   = regexp.MustCompile(`^[A-Z]{3}$`)
)

// PayPalRecurringInvoiceSeriesReadScopes returns the exact, broad scope set
// PayPal documents for its recurring-series detail endpoint. The read-only
// synthetic service does not request or verify these scopes.
func PayPalRecurringInvoiceSeriesReadScopes() []string {
	return []string{PayPalRecurringInvoiceSeriesReadScope, PayPalRecurringInvoiceSeriesReadInternal}
}

type PayPalRecurringInvoiceSeriesReadQuery struct {
	SeriesID string
}

type PayPalRecurringInvoiceSeriesReadPermission struct {
	Operation        string
	DocumentedScopes []string
	ReadOnly         bool
	OwnerConfirmed   bool
}

type PayPalRecurringInvoiceSeriesDetailProviderQuery struct {
	SeriesID string
}

type PayPalRecurringInvoiceSeriesDetailRaw struct {
	ID                 string
	Status             string
	FrequencyUnit      string
	FrequencyCount     int
	StartDate          string
	TotalCycles        *int
	CompletedCycles    int
	NextOccurrenceDate string
	CurrencyCode       string
	Amount             string
	CreatedAt          string
	UpdatedAt          string
	RecipientNames     []string
	RecipientEmails    []string
	ItemNames          []string
	ItemIDs            []string
	Notes              string
	TermsAndConditions string
	Memo               string
	Links              []PayPalRecurringInvoiceSeriesDetailRawLink
}

type PayPalRecurringInvoiceSeriesDetailRawLink struct {
	Href   string
	Rel    string
	Method string
}

type PayPalRecurringInvoiceSeriesDetailProviderResult struct {
	Series PayPalRecurringInvoiceSeriesDetailRaw
}

// PayPalRecurringInvoiceSeriesReadProvider is a single-method read boundary.
// This slice wires only deterministic synthetic data; it has no live adapter.
type PayPalRecurringInvoiceSeriesReadProvider interface {
	GetRecurringInvoiceSeries(context.Context, PayPalRecurringInvoiceSeriesDetailProviderQuery) (PayPalRecurringInvoiceSeriesDetailProviderResult, error)
}

type PayPalRecurringInvoiceSeriesSchedule struct {
	FrequencyUnit      string `json:"frequency_unit"`
	FrequencyCount     int    `json:"frequency_count"`
	StartDate          string `json:"start_date"`
	TotalCycles        *int   `json:"total_cycles,omitempty"`
	CompletedCycles    int    `json:"completed_cycles"`
	NextOccurrenceDate string `json:"next_occurrence_date,omitempty"`
}

type PayPalRecurringInvoiceSeriesAmount struct {
	CurrencyCode string `json:"currency_code"`
	Value        string `json:"value"`
}

type PayPalRecurringInvoiceSeriesReadPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	DocumentedOAuthScopes   []string `json:"documented_oauth_scopes"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalRecurringInvoiceSeriesReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	DocumentedOAuthScopes     []string  `json:"documented_oauth_scopes"`
	SeriesID                  string    `json:"series_id"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalRecurringInvoiceSeriesReadResult struct {
	State         string                                            `json:"state"`
	SyntheticOnly bool                                              `json:"synthetic_only"`
	SeriesID      string                                            `json:"series_id"`
	Status        string                                            `json:"status"`
	Schedule      PayPalRecurringInvoiceSeriesSchedule              `json:"schedule"`
	Amount        PayPalRecurringInvoiceSeriesAmount                `json:"amount"`
	Permission    PayPalRecurringInvoiceSeriesReadPermissionReceipt `json:"permission"`
	Receipt       PayPalRecurringInvoiceSeriesReadReceipt           `json:"receipt"`
}

type PayPalRecurringInvoiceSeriesReadService struct {
	provider PayPalRecurringInvoiceSeriesReadProvider
	now      func() time.Time
}

func NewPayPalRecurringInvoiceSeriesReadService(provider PayPalRecurringInvoiceSeriesReadProvider) *PayPalRecurringInvoiceSeriesReadService {
	return &PayPalRecurringInvoiceSeriesReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalRecurringInvoiceSeriesReadService() *PayPalRecurringInvoiceSeriesReadService {
	return NewPayPalRecurringInvoiceSeriesReadService(syntheticPayPalRecurringInvoiceSeriesReadProvider{})
}

func (service *PayPalRecurringInvoiceSeriesReadService) Read(
	ctx context.Context,
	query PayPalRecurringInvoiceSeriesReadQuery,
	permission PayPalRecurringInvoiceSeriesReadPermission,
) (PayPalRecurringInvoiceSeriesReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadProvider
	}
	if permission.Operation != PayPalRecurringInvoiceSeriesReadOperation ||
		!equalPayPalRecurringInvoiceSeriesReadScopes(permission.DocumentedScopes, PayPalRecurringInvoiceSeriesReadScopes()) ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadPermission
	}
	normalized, err := normalizePayPalRecurringInvoiceSeriesReadQuery(query)
	if err != nil {
		return PayPalRecurringInvoiceSeriesReadResult{}, err
	}
	if ctx == nil {
		return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalRecurringInvoiceSeriesReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadProvider
	}
	providerResult, err := service.provider.GetRecurringInvoiceSeries(readContext, PayPalRecurringInvoiceSeriesDetailProviderQuery{SeriesID: normalized.SeriesID})
	if err != nil || readContext.Err() != nil {
		if errors.Is(err, ErrPayPalRecurringInvoiceSeriesReadNotFound) {
			return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadNotFound
		}
		return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadProvider
	}
	row, ok := redactPayPalRecurringInvoiceSeriesDetail(providerResult.Series)
	if !ok || row.SeriesID != normalized.SeriesID {
		return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadResult
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadProvider
	}
	queryDigest := payPalRecurringInvoiceSeriesReadQueryDigest(normalized)
	resultBytes, err := json.Marshal(row)
	if err != nil {
		return PayPalRecurringInvoiceSeriesReadResult{}, ErrPayPalRecurringInvoiceSeriesReadResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	receipt := newPayPalRecurringInvoiceSeriesReadReceipt(normalized.SeriesID, queryDigest, resultDigest, now)
	scopes := PayPalRecurringInvoiceSeriesReadScopes()
	return PayPalRecurringInvoiceSeriesReadResult{
		State: "known", SyntheticOnly: true, SeriesID: row.SeriesID, Status: row.Status,
		Schedule: row.Schedule, Amount: row.Amount,
		Permission: PayPalRecurringInvoiceSeriesReadPermissionReceipt{
			Operation: PayPalRecurringInvoiceSeriesReadOperation, ProviderOperation: PayPalRecurringInvoiceSeriesReadEndpoint,
			DocumentedOAuthScopes: append([]string(nil), scopes...), Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Receipt: receipt,
	}, nil
}

type payPalRecurringInvoiceSeriesReadRow struct {
	SeriesID string                               `json:"series_id"`
	Status   string                               `json:"status"`
	Schedule PayPalRecurringInvoiceSeriesSchedule `json:"schedule"`
	Amount   PayPalRecurringInvoiceSeriesAmount   `json:"amount"`
}

func normalizePayPalRecurringInvoiceSeriesReadQuery(query PayPalRecurringInvoiceSeriesReadQuery) (PayPalRecurringInvoiceSeriesReadQuery, error) {
	if !payPalRecurringInvoiceSeriesReadIDPattern.MatchString(query.SeriesID) {
		return PayPalRecurringInvoiceSeriesReadQuery{}, ErrPayPalRecurringInvoiceSeriesReadQuery
	}
	return query, nil
}

func redactPayPalRecurringInvoiceSeriesDetail(raw PayPalRecurringInvoiceSeriesDetailRaw) (payPalRecurringInvoiceSeriesReadRow, bool) {
	if !payPalRecurringInvoiceSeriesReadIDPattern.MatchString(raw.ID) {
		return payPalRecurringInvoiceSeriesReadRow{}, false
	}
	switch raw.Status {
	case "DRAFT", "ACTIVE", "CANCELLED", "EXPIRED":
	default:
		return payPalRecurringInvoiceSeriesReadRow{}, false
	}
	switch raw.FrequencyUnit {
	case "DAY", "WEEK", "MONTH", "YEAR":
	default:
		return payPalRecurringInvoiceSeriesReadRow{}, false
	}
	if raw.FrequencyCount < 1 || raw.FrequencyCount > 52 || raw.CompletedCycles < 0 || raw.CompletedCycles > 2147483647 {
		return payPalRecurringInvoiceSeriesReadRow{}, false
	}
	if raw.TotalCycles != nil && (*raw.TotalCycles < 0 || *raw.TotalCycles > 99 || (*raw.TotalCycles > 0 && raw.CompletedCycles > *raw.TotalCycles)) {
		return payPalRecurringInvoiceSeriesReadRow{}, false
	}
	if !isPayPalRecurringInvoiceSeriesReadDate(raw.StartDate) || (raw.NextOccurrenceDate != "" && !isPayPalRecurringInvoiceSeriesReadDate(raw.NextOccurrenceDate)) {
		return payPalRecurringInvoiceSeriesReadRow{}, false
	}
	if !payPalRecurringInvoiceSeriesCurrencyPattern.MatchString(raw.CurrencyCode) || raw.CurrencyCode != strings.ToUpper(raw.CurrencyCode) {
		return payPalRecurringInvoiceSeriesReadRow{}, false
	}
	amount, err := strconv.ParseFloat(raw.Amount, 64)
	if err != nil || amount < 0 || amount > 1000000000 || !payPalRecurringInvoiceSeriesReadValuePattern.MatchString(raw.Amount) {
		return payPalRecurringInvoiceSeriesReadRow{}, false
	}
	row := payPalRecurringInvoiceSeriesReadRow{
		SeriesID: raw.ID, Status: raw.Status,
		Schedule: PayPalRecurringInvoiceSeriesSchedule{
			FrequencyUnit: raw.FrequencyUnit, FrequencyCount: raw.FrequencyCount, StartDate: raw.StartDate,
			TotalCycles: clonePayPalRecurringInvoiceSeriesTotal(raw.TotalCycles), CompletedCycles: raw.CompletedCycles,
			NextOccurrenceDate: raw.NextOccurrenceDate,
		},
		Amount: PayPalRecurringInvoiceSeriesAmount{CurrencyCode: raw.CurrencyCode, Value: raw.Amount},
	}
	return row, true
}

func isPayPalRecurringInvoiceSeriesReadDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func clonePayPalRecurringInvoiceSeriesTotal(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func payPalRecurringInvoiceSeriesReadQueryDigest(query PayPalRecurringInvoiceSeriesReadQuery) string {
	idHash := sha256.Sum256([]byte(query.SeriesID))
	canonical := fmt.Sprintf("bhg/paypal-recurring-invoice-series-read-query/v1\n%s\n%s", PayPalRecurringInvoiceSeriesReadEndpoint, hex.EncodeToString(idHash[:]))
	hash := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(hash[:])
}

func newPayPalRecurringInvoiceSeriesReadReceipt(seriesID, queryDigest, resultDigest string, now time.Time) PayPalRecurringInvoiceSeriesReadReceipt {
	scopes := PayPalRecurringInvoiceSeriesReadScopes()
	canonical, _ := json.Marshal(struct {
		Operation    string    `json:"operation"`
		SeriesID     string    `json:"series_id"`
		QueryDigest  string    `json:"query_sha256"`
		ResultDigest string    `json:"result_sha256"`
		CreatedAt    time.Time `json:"created_at"`
	}{PayPalRecurringInvoiceSeriesReadOperation, seriesID, queryDigest, resultDigest, now})
	receiptHash := sha256.Sum256(canonical)
	receiptDigest := hex.EncodeToString(receiptHash[:])
	return PayPalRecurringInvoiceSeriesReadReceipt{
		ReceiptID: "prisd_" + receiptDigest[:24], ReceiptSHA256: receiptDigest, CreatedAt: now,
		Operation: PayPalRecurringInvoiceSeriesReadOperation, ProviderOperation: PayPalRecurringInvoiceSeriesReadEndpoint,
		DocumentedOAuthScopes: append([]string(nil), scopes...), SeriesID: seriesID,
		QuerySHA256: queryDigest, ResultSHA256: resultDigest, Provider: "deterministic_synthetic_fake",
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

func equalPayPalRecurringInvoiceSeriesReadScopes(left, right []string) bool {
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

type syntheticPayPalRecurringInvoiceSeriesReadProvider struct{}

func (syntheticPayPalRecurringInvoiceSeriesReadProvider) GetRecurringInvoiceSeries(_ context.Context, query PayPalRecurringInvoiceSeriesDetailProviderQuery) (PayPalRecurringInvoiceSeriesDetailProviderResult, error) {
	if query.SeriesID != "RI-BHG1SYNTHETIC0001" {
		return PayPalRecurringInvoiceSeriesDetailProviderResult{}, ErrPayPalRecurringInvoiceSeriesReadNotFound
	}
	totalCycles := 12
	return PayPalRecurringInvoiceSeriesDetailProviderResult{Series: PayPalRecurringInvoiceSeriesDetailRaw{
		ID: query.SeriesID, Status: "ACTIVE", FrequencyUnit: "MONTH", FrequencyCount: 1,
		StartDate: "2026-01-20", TotalCycles: &totalCycles, CompletedCycles: 3, NextOccurrenceDate: "2026-12-01",
		CurrencyCode: "USD", Amount: "12.00", CreatedAt: "2026-01-20T09:55:09Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientNames: []string{"Synthetic Recipient"}, RecipientEmails: []string{"private-recipient@example.test"},
		ItemNames: []string{"Synthetic item"}, ItemIDs: []string{"ITEM-PRIVATE"}, Notes: "private note",
		TermsAndConditions: "private terms", Memo: "private memo",
		Links: []PayPalRecurringInvoiceSeriesDetailRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "cancel", Method: "POST"}},
	}}, nil
}
