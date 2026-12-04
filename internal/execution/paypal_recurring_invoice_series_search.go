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
	PayPalRecurringInvoiceSeriesSearchOperation = "paypal.invoice.recurring.series.search.read"
	PayPalRecurringInvoiceSeriesSearchEndpoint  = "POST /v2/invoicing/search-recurring-invoices"
	PayPalRecurringInvoiceSeriesInvoicesScope   = "https://uri.paypal.com/services/invoicing/invoices/readwrite"
	PayPalRecurringInvoiceSeriesInternalScope   = "https://uri.paypal.com/services/invoicing/internal"
	PayPalRecurringInvoiceSeriesMaxResults      = 10
	PayPalRecurringInvoiceSeriesTimeout         = 5 * time.Second
)

var (
	ErrPayPalRecurringInvoiceSeriesPermission = errors.New("PayPal recurring-series search permission is invalid")
	ErrPayPalRecurringInvoiceSeriesQuery      = errors.New("PayPal recurring-series search query is invalid")
	ErrPayPalRecurringInvoiceSeriesProvider   = errors.New("PayPal recurring-series search provider is unavailable")
	ErrPayPalRecurringInvoiceSeriesResult     = errors.New("PayPal recurring-series search result is invalid")
	payPalRecurringInvoiceSeriesIDPattern     = regexp.MustCompile(`^RI-[A-Z0-9]{17}$`)
)

// PayPalRecurringInvoiceSeriesSearchScopes returns the exact scopes listed by
// PayPal's current Invoicing v2 search reference. The synthetic reader neither
// requests nor verifies these provider scopes.
func PayPalRecurringInvoiceSeriesSearchScopes() []string {
	return []string{PayPalRecurringInvoiceSeriesInvoicesScope, PayPalRecurringInvoiceSeriesInternalScope}
}

type PayPalRecurringInvoiceSeriesSearchQuery struct {
	Status string
}

type PayPalRecurringInvoiceSeriesSearchPermission struct {
	Operation        string
	DocumentedScopes []string
	ReadOnly         bool
	OwnerConfirmed   bool
}

type PayPalRecurringInvoiceSeriesProviderQuery struct {
	Statuses []string
	Page     int
	PageSize int
}

type PayPalRecurringInvoiceSeriesRawPlan struct {
	FrequencyUnit      string
	FrequencyCount     int
	TotalCycles        *int
	CompletedCycles    int
	NextOccurrenceDate string
}

type PayPalRecurringInvoiceSeriesRawLink struct {
	Href   string
	Rel    string
	Method string
}

// PayPalRecurringInvoiceSeriesRaw holds only fields needed by the read
// adapter, plus synthetic examples of private provider data that must never
// leave it. No live provider adapter is part of this slice.
type PayPalRecurringInvoiceSeriesRaw struct {
	ID              string
	Status          string
	Plan            PayPalRecurringInvoiceSeriesRawPlan
	RecipientNames  []string
	RecipientEmails []string
	ItemNames       []string
	Notes           string
	Links           []PayPalRecurringInvoiceSeriesRawLink
}

type PayPalRecurringInvoiceSeriesProviderResult struct {
	Series []PayPalRecurringInvoiceSeriesRaw
}

// PayPalRecurringInvoiceSeriesSearchProvider exposes one synthetic search
// method and no create, update, activate, cancel, or delete operations.
type PayPalRecurringInvoiceSeriesSearchProvider interface {
	SearchRecurringInvoiceSeries(context.Context, PayPalRecurringInvoiceSeriesProviderQuery) (PayPalRecurringInvoiceSeriesProviderResult, error)
}

type PayPalRecurringInvoiceSeriesPermissionReceipt struct {
	Operation               string   `json:"operation"`
	ProviderOperation       string   `json:"provider_operation"`
	DocumentedOAuthScopes   []string `json:"documented_oauth_scopes"`
	Access                  string   `json:"access"`
	OwnerConfirmed          bool     `json:"owner_confirmed"`
	LocalExecution          string   `json:"local_execution"`
	ProviderPermissionState string   `json:"provider_permission_state"`
}

type PayPalRecurringInvoiceSeriesRow struct {
	Reference          string `json:"reference"`
	Status             string `json:"status"`
	FrequencyUnit      string `json:"frequency_unit"`
	FrequencyCount     int    `json:"frequency_count"`
	TotalCycles        *int   `json:"total_cycles,omitempty"`
	CompletedCycles    int    `json:"completed_cycles"`
	NextOccurrenceDate string `json:"next_occurrence_date,omitempty"`
}

type PayPalRecurringInvoiceSeriesSearchReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	DocumentedOAuthScopes     []string  `json:"documented_oauth_scopes"`
	FilterStatus              string    `json:"filter_status"`
	Page                      int       `json:"page"`
	PageSize                  int       `json:"page_size"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalRecurringInvoiceSeriesSearchResult struct {
	State         string                                        `json:"state"`
	SyntheticOnly bool                                          `json:"synthetic_only"`
	FilterStatus  string                                        `json:"filter_status"`
	Page          int                                           `json:"page"`
	PageSize      int                                           `json:"page_size"`
	MayHaveMore   bool                                          `json:"may_have_more"`
	Permission    PayPalRecurringInvoiceSeriesPermissionReceipt `json:"permission"`
	Series        []PayPalRecurringInvoiceSeriesRow             `json:"recurring_invoices"`
	Receipt       PayPalRecurringInvoiceSeriesSearchReceipt     `json:"receipt"`
}

type PayPalRecurringInvoiceSeriesSearchService struct {
	provider PayPalRecurringInvoiceSeriesSearchProvider
	now      func() time.Time
}

func NewPayPalRecurringInvoiceSeriesSearchService(provider PayPalRecurringInvoiceSeriesSearchProvider) *PayPalRecurringInvoiceSeriesSearchService {
	return &PayPalRecurringInvoiceSeriesSearchService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

func NewSyntheticPayPalRecurringInvoiceSeriesSearchService() *PayPalRecurringInvoiceSeriesSearchService {
	return NewPayPalRecurringInvoiceSeriesSearchService(syntheticPayPalRecurringInvoiceSeriesSearchProvider{})
}

func (service *PayPalRecurringInvoiceSeriesSearchService) Search(
	ctx context.Context,
	query PayPalRecurringInvoiceSeriesSearchQuery,
	permission PayPalRecurringInvoiceSeriesSearchPermission,
) (PayPalRecurringInvoiceSeriesSearchResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesProvider
	}
	if permission.Operation != PayPalRecurringInvoiceSeriesSearchOperation ||
		!equalPayPalRecurringInvoiceSeriesScopes(permission.DocumentedScopes, PayPalRecurringInvoiceSeriesSearchScopes()) ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesPermission
	}
	normalized, err := normalizePayPalRecurringInvoiceSeriesSearchQuery(query)
	if err != nil {
		return PayPalRecurringInvoiceSeriesSearchResult{}, err
	}
	if ctx == nil {
		return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesProvider
	}
	searchContext, cancel := context.WithTimeout(ctx, PayPalRecurringInvoiceSeriesTimeout)
	defer cancel()
	if searchContext.Err() != nil {
		return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesProvider
	}
	statuses := []string(nil)
	if normalized.Status != "" {
		statuses = []string{normalized.Status}
	}
	page, err := service.provider.SearchRecurringInvoiceSeries(searchContext, PayPalRecurringInvoiceSeriesProviderQuery{
		Statuses: statuses, Page: 1, PageSize: PayPalRecurringInvoiceSeriesMaxResults,
	})
	if err != nil || searchContext.Err() != nil {
		return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesProvider
	}
	if len(page.Series) > PayPalRecurringInvoiceSeriesMaxResults {
		return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesResult
	}
	rows := make([]PayPalRecurringInvoiceSeriesRow, 0, len(page.Series))
	seenIDs := make(map[string]struct{}, len(page.Series))
	for _, raw := range page.Series {
		row, ok := redactPayPalRecurringInvoiceSeries(raw)
		if !ok || (normalized.Status != "" && raw.Status != normalized.Status) {
			return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesResult
		}
		if _, duplicate := seenIDs[raw.ID]; duplicate {
			return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesResult
		}
		seenIDs[raw.ID] = struct{}{}
		rows = append(rows, row)
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesProvider
	}
	queryDigest := payPalRecurringInvoiceSeriesQueryDigest(normalized)
	resultBytes, err := json.Marshal(struct {
		FilterStatus string                            `json:"filter_status"`
		Series       []PayPalRecurringInvoiceSeriesRow `json:"recurring_invoices"`
	}{FilterStatus: normalized.Status, Series: rows})
	if err != nil {
		return PayPalRecurringInvoiceSeriesSearchResult{}, ErrPayPalRecurringInvoiceSeriesResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultDigest := hex.EncodeToString(resultHash[:])
	receipt := newPayPalRecurringInvoiceSeriesSearchReceipt(normalized.Status, queryDigest, resultDigest, len(rows), now)
	scopes := PayPalRecurringInvoiceSeriesSearchScopes()
	return PayPalRecurringInvoiceSeriesSearchResult{
		State: "known", SyntheticOnly: true, FilterStatus: normalized.Status, Page: 1,
		PageSize: PayPalRecurringInvoiceSeriesMaxResults, MayHaveMore: true,
		Permission: PayPalRecurringInvoiceSeriesPermissionReceipt{
			Operation: PayPalRecurringInvoiceSeriesSearchOperation, ProviderOperation: PayPalRecurringInvoiceSeriesSearchEndpoint,
			DocumentedOAuthScopes: append([]string(nil), scopes...), Access: "read_only", OwnerConfirmed: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Series: rows, Receipt: receipt,
	}, nil
}

func normalizePayPalRecurringInvoiceSeriesSearchQuery(query PayPalRecurringInvoiceSeriesSearchQuery) (PayPalRecurringInvoiceSeriesSearchQuery, error) {
	switch query.Status {
	case "", "DRAFT", "ACTIVE", "CANCELLED", "EXPIRED":
		return query, nil
	default:
		return PayPalRecurringInvoiceSeriesSearchQuery{}, ErrPayPalRecurringInvoiceSeriesQuery
	}
}

func equalPayPalRecurringInvoiceSeriesScopes(got, want []string) bool {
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

func redactPayPalRecurringInvoiceSeries(raw PayPalRecurringInvoiceSeriesRaw) (PayPalRecurringInvoiceSeriesRow, bool) {
	if !payPalRecurringInvoiceSeriesIDPattern.MatchString(raw.ID) ||
		!oneOfPayPalRecurringInvoiceSeriesStatus(raw.Status) ||
		!oneOfPayPalRecurringInvoiceSeriesFrequency(raw.Plan.FrequencyUnit) ||
		raw.Plan.FrequencyCount < 1 || raw.Plan.FrequencyCount > 52 ||
		raw.Plan.CompletedCycles < 0 || raw.Plan.CompletedCycles > 2147483647 {
		return PayPalRecurringInvoiceSeriesRow{}, false
	}
	if raw.Plan.TotalCycles != nil && (*raw.Plan.TotalCycles < 0 || *raw.Plan.TotalCycles > 99) {
		return PayPalRecurringInvoiceSeriesRow{}, false
	}
	if raw.Plan.NextOccurrenceDate != "" {
		if _, err := time.Parse("2006-01-02", raw.Plan.NextOccurrenceDate); err != nil {
			return PayPalRecurringInvoiceSeriesRow{}, false
		}
	}
	digest := sha256.Sum256([]byte("bhg/paypal-recurring-invoice-series/v1\n" + raw.ID))
	return PayPalRecurringInvoiceSeriesRow{
		Reference: "pris_" + hex.EncodeToString(digest[:])[:16], Status: raw.Status,
		FrequencyUnit: raw.Plan.FrequencyUnit, FrequencyCount: raw.Plan.FrequencyCount,
		TotalCycles: cloneInt(raw.Plan.TotalCycles), CompletedCycles: raw.Plan.CompletedCycles,
		NextOccurrenceDate: raw.Plan.NextOccurrenceDate,
	}, true
}

func oneOfPayPalRecurringInvoiceSeriesStatus(status string) bool {
	switch status {
	case "DRAFT", "ACTIVE", "CANCELLED", "EXPIRED":
		return true
	default:
		return false
	}
}

func oneOfPayPalRecurringInvoiceSeriesFrequency(unit string) bool {
	switch unit {
	case "DAY", "WEEK", "MONTH", "YEAR":
		return true
	default:
		return false
	}
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}

func payPalRecurringInvoiceSeriesQueryDigest(query PayPalRecurringInvoiceSeriesSearchQuery) string {
	status := query.Status
	if status == "" {
		status = "ALL"
	}
	canonical := fmt.Sprintf("bhg/paypal-recurring-invoice-series-search/v1\n%s\nstatus=%s\npage=1\npage_size=%d", PayPalRecurringInvoiceSeriesSearchEndpoint, status, PayPalRecurringInvoiceSeriesMaxResults)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalRecurringInvoiceSeriesSearchReceipt(status, queryDigest, resultDigest string, count int, createdAt time.Time) PayPalRecurringInvoiceSeriesSearchReceipt {
	scopes := PayPalRecurringInvoiceSeriesSearchScopes()
	canonical := fmt.Sprintf("bhg/paypal-recurring-invoice-series-search-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s\n1\n%d\n%d\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalRecurringInvoiceSeriesSearchOperation, PayPalRecurringInvoiceSeriesSearchEndpoint,
		scopes[0], scopes[1], queryDigest, resultDigest, PayPalRecurringInvoiceSeriesMaxResults, count,
		"deterministic_synthetic_fake", "synthetic_only", "read_only", "no_external_provider_contact", "no_provider_writes",
		createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalRecurringInvoiceSeriesSearchReceipt{
		ReceiptID: "prsr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalRecurringInvoiceSeriesSearchOperation, ProviderOperation: PayPalRecurringInvoiceSeriesSearchEndpoint,
		DocumentedOAuthScopes: scopes, FilterStatus: status, Page: 1, PageSize: PayPalRecurringInvoiceSeriesMaxResults,
		QuerySHA256: queryDigest, ResultSHA256: resultDigest, ResultCount: count,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalRecurringInvoiceSeriesSearchProvider struct{}

func (syntheticPayPalRecurringInvoiceSeriesSearchProvider) SearchRecurringInvoiceSeries(_ context.Context, query PayPalRecurringInvoiceSeriesProviderQuery) (PayPalRecurringInvoiceSeriesProviderResult, error) {
	if query.Page != 1 || query.PageSize != PayPalRecurringInvoiceSeriesMaxResults || len(query.Statuses) > 1 ||
		(len(query.Statuses) == 1 && !oneOfPayPalRecurringInvoiceSeriesStatus(query.Statuses[0])) {
		return PayPalRecurringInvoiceSeriesProviderResult{}, ErrPayPalRecurringInvoiceSeriesQuery
	}
	cycles := 12
	rows := []PayPalRecurringInvoiceSeriesRaw{
		{ID: "RI-SYNTHSERIES000001", Status: "ACTIVE", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "MONTH", FrequencyCount: 1, TotalCycles: &cycles, CompletedCycles: 3, NextOccurrenceDate: "2026-12-01"}, RecipientNames: []string{"Synthetic Recipient"}, RecipientEmails: []string{"recipient@example.test"}, ItemNames: []string{"Synthetic service"}, Notes: "Synthetic note", Links: []PayPalRecurringInvoiceSeriesRawLink{{Href: "https://api-m.paypal.com/private-series", Rel: "self", Method: "GET"}}},
		{ID: "RI-SYNTHSERIES000002", Status: "DRAFT", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "WEEK", FrequencyCount: 2, CompletedCycles: 0}},
		{ID: "RI-SYNTHSERIES000003", Status: "CANCELLED", Plan: PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "YEAR", FrequencyCount: 1, TotalCycles: intPointer(4), CompletedCycles: 1}},
	}
	if len(query.Statuses) == 1 {
		filtered := make([]PayPalRecurringInvoiceSeriesRaw, 0, len(rows))
		for _, row := range rows {
			if row.Status == query.Statuses[0] {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	return PayPalRecurringInvoiceSeriesProviderResult{Series: rows}, nil
}

func intPointer(value int) *int {
	return &value
}
