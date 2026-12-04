package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	PayPalInvoiceListReadOperation   = "paypal.invoice.list.read"
	PayPalInvoiceSearchReadOperation = "paypal.invoice.search.read"
	PayPalInvoiceShowReadOperation   = "paypal.invoice.show.read"
	PayPalInvoiceListReadEndpoint    = "GET /v2/invoicing/invoices"
	PayPalInvoiceSearchReadEndpoint  = "POST /v2/invoicing/search-invoices"
	PayPalInvoiceShowReadEndpoint    = "GET /v2/invoicing/invoices/{invoice_id}"
	PayPalInvoiceReadScope           = "https://uri.paypal.com/services/invoicing/invoices/read"
	PayPalInvoiceReadPageSize        = 5
	PayPalInvoiceReadMaxPage         = 3
	PayPalInvoiceReadMaxDetailLines  = 5
	PayPalInvoiceReadTimeout         = 5 * time.Second
)

const PayPalInvoiceReadSyntheticFirstID = "SYNTHETIC-INVOICE-001"

var (
	ErrPayPalInvoiceReadPermission = errors.New("PayPal invoice-read permission is invalid")
	ErrPayPalInvoiceReadQuery      = errors.New("PayPal invoice-read query is invalid")
	ErrPayPalInvoiceReadNotFound   = errors.New("synthetic PayPal invoice was not found")
	ErrPayPalInvoiceReadProvider   = errors.New("PayPal invoice-read provider is unavailable")
	ErrPayPalInvoiceReadResult     = errors.New("PayPal invoice-read result is invalid")
)

var (
	payPalInvoiceReadIDPattern     = regexp.MustCompile(`^SYNTHETIC-INVOICE-(00[1-9]|01[0-2])$`)
	payPalInvoiceNumberPattern     = regexp.MustCompile(`^BHG-SYNTHETIC-INV-(00[1-9]|01[0-2])$`)
	payPalInvoiceReadAmountPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,8})(?:\.[0-9]{1,2})?$`)
	payPalInvoiceReadCurrency      = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalInvoiceReadStatuses      = map[string]struct{}{
		"DRAFT": {}, "SENT": {}, "PAID": {}, "CANCELLED": {}, "UNPAID": {}, "PARTIALLY_PAID": {},
	}
)

type PayPalInvoiceReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalInvoiceListReadQuery struct {
	Page int
}

type PayPalInvoiceSearchReadQuery struct {
	Page          int
	Status        string
	InvoiceNumber string
}

type PayPalInvoiceShowReadQuery struct {
	InvoiceID string
}

// PayPalInvoiceReadProviderQuery is the fixed, bounded provider request shape.
// It has no URL, method, credential, arbitrary filter, or write field.
type PayPalInvoiceReadProviderQuery struct {
	Page          int
	PageSize      int
	InvoiceID     string
	Status        string
	InvoiceNumber string
	TotalRequired bool
}

type PayPalInvoiceReadRawLine struct {
	Description string
	Currency    string
	Amount      string
}

// PayPalInvoiceReadRaw models potentially sensitive provider data. Only the
// allowlisted status/date/amount fields and generic line labels leave this
// package; recipient, memo, note, URLs, and descriptions stay internal.
type PayPalInvoiceReadRaw struct {
	InvoiceID      string
	InvoiceNumber  string
	Status         string
	InvoiceDate    time.Time
	DueDate        *time.Time
	Currency       string
	TotalAmount    string
	LineItems      []PayPalInvoiceReadRawLine
	RecipientName  string
	RecipientEmail string
	InvoicerEmail  string
	Memo           string
	Note           string
	PaymentURL     string
	ActionLinks    []string
}

type PayPalInvoiceReadProviderPage struct {
	Invoices   []PayPalInvoiceReadRaw
	TotalItems int
	TotalPages int
}

// paypalInvoiceReadProvider is the synthetic service seam. The production
// constructor below installs only a deterministic local fixture provider.
type paypalInvoiceReadProvider interface {
	ListInvoices(context.Context, PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadProviderPage, error)
	SearchInvoices(context.Context, PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadProviderPage, error)
	ShowInvoice(context.Context, PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadRaw, error)
}

type PayPalInvoiceReadPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalInvoiceReadListRow struct {
	InvoiceID     string    `json:"invoice_id"`
	InvoiceNumber string    `json:"invoice_number"`
	Label         string    `json:"label"`
	Status        string    `json:"status"`
	InvoiceDate   time.Time `json:"invoice_date"`
	Currency      string    `json:"currency_code"`
	TotalAmount   string    `json:"total_amount"`
}

type PayPalInvoiceReadLineSummary struct {
	Label    string `json:"label"`
	Currency string `json:"currency_code"`
	Amount   string `json:"amount"`
}

type PayPalInvoiceReadSummary struct {
	InvoiceID     string                         `json:"invoice_id"`
	InvoiceNumber string                         `json:"invoice_number"`
	Status        string                         `json:"status"`
	InvoiceDate   time.Time                      `json:"invoice_date"`
	DueDate       *time.Time                     `json:"due_date,omitempty"`
	Currency      string                         `json:"currency_code"`
	TotalAmount   string                         `json:"total_amount"`
	LineItems     []PayPalInvoiceReadLineSummary `json:"line_items"`
}

// PayPalInvoiceReadReceipt contains response-only metadata. It is not a
// durable invoice record or a provider-side receipt.
type PayPalInvoiceReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	MaximumResults            int       `json:"maximum_results"`
	Page                      int       `json:"page,omitempty"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
	HasMore                   bool      `json:"has_more"`
}

type PayPalInvoiceReadCollectionResponse struct {
	SyntheticOnly bool                               `json:"synthetic_only"`
	Page          int                                `json:"page"`
	PageSize      int                                `json:"page_size"`
	HasMore       bool                               `json:"has_more"`
	Permission    PayPalInvoiceReadPermissionReceipt `json:"permission"`
	Invoices      []PayPalInvoiceReadListRow         `json:"invoices"`
	Receipt       PayPalInvoiceReadReceipt           `json:"receipt"`
}

type PayPalInvoiceReadShowResponse struct {
	SyntheticOnly bool                               `json:"synthetic_only"`
	Permission    PayPalInvoiceReadPermissionReceipt `json:"permission"`
	Invoice       PayPalInvoiceReadSummary           `json:"invoice"`
	Receipt       PayPalInvoiceReadReceipt           `json:"receipt"`
}

type PayPalInvoiceReadService struct {
	provider paypalInvoiceReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalInvoiceReadService creates a local fixture service. It
// cannot read credentials or contact PayPal.
func NewSyntheticPayPalInvoiceReadService() *PayPalInvoiceReadService {
	return &PayPalInvoiceReadService{provider: syntheticPayPalInvoiceReadProvider{}, now: func() time.Time { return time.Now().UTC() }}
}

func (service *PayPalInvoiceReadService) List(
	ctx context.Context,
	query PayPalInvoiceListReadQuery,
	permission PayPalInvoiceReadPermission,
) (PayPalInvoiceReadCollectionResponse, error) {
	if err := validatePayPalInvoiceReadPermission(permission, PayPalInvoiceListReadOperation); err != nil {
		return PayPalInvoiceReadCollectionResponse{}, err
	}
	page, err := normalizePayPalInvoiceReadPage(query.Page)
	if err != nil {
		return PayPalInvoiceReadCollectionResponse{}, err
	}
	return service.collect(ctx, PayPalInvoiceListReadOperation, PayPalInvoiceListReadEndpoint, PayPalInvoiceReadProviderQuery{
		Page: page, PageSize: PayPalInvoiceReadPageSize, TotalRequired: true,
	})
}

func (service *PayPalInvoiceReadService) Search(
	ctx context.Context,
	query PayPalInvoiceSearchReadQuery,
	permission PayPalInvoiceReadPermission,
) (PayPalInvoiceReadCollectionResponse, error) {
	if err := validatePayPalInvoiceReadPermission(permission, PayPalInvoiceSearchReadOperation); err != nil {
		return PayPalInvoiceReadCollectionResponse{}, err
	}
	page, err := normalizePayPalInvoiceReadPage(query.Page)
	if err != nil {
		return PayPalInvoiceReadCollectionResponse{}, err
	}
	query.Status = strings.ToUpper(strings.TrimSpace(query.Status))
	query.InvoiceNumber = strings.TrimSpace(query.InvoiceNumber)
	if query.Status != "" {
		if _, ok := payPalInvoiceReadStatuses[query.Status]; !ok {
			return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadQuery
		}
	}
	if query.InvoiceNumber != "" && !payPalInvoiceNumberPattern.MatchString(query.InvoiceNumber) {
		return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadQuery
	}
	if query.Status == "" && query.InvoiceNumber == "" {
		return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadQuery
	}
	return service.collect(ctx, PayPalInvoiceSearchReadOperation, PayPalInvoiceSearchReadEndpoint, PayPalInvoiceReadProviderQuery{
		Page: page, PageSize: PayPalInvoiceReadPageSize, Status: query.Status, InvoiceNumber: query.InvoiceNumber, TotalRequired: true,
	})
}

func (service *PayPalInvoiceReadService) Show(
	ctx context.Context,
	query PayPalInvoiceShowReadQuery,
	permission PayPalInvoiceReadPermission,
) (PayPalInvoiceReadShowResponse, error) {
	if err := validatePayPalInvoiceReadPermission(permission, PayPalInvoiceShowReadOperation); err != nil {
		return PayPalInvoiceReadShowResponse{}, err
	}
	query.InvoiceID = strings.TrimSpace(query.InvoiceID)
	if !payPalInvoiceReadIDPattern.MatchString(query.InvoiceID) {
		return PayPalInvoiceReadShowResponse{}, ErrPayPalInvoiceReadQuery
	}
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalInvoiceReadShowResponse{}, ErrPayPalInvoiceReadProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalInvoiceReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalInvoiceReadShowResponse{}, ErrPayPalInvoiceReadProvider
	}
	queryDigest := payPalInvoiceReadQueryDigest(PayPalInvoiceShowReadOperation, query)
	raw, err := service.provider.ShowInvoice(readContext, PayPalInvoiceReadProviderQuery{InvoiceID: query.InvoiceID, PageSize: 1})
	if err != nil {
		if errors.Is(err, ErrPayPalInvoiceReadNotFound) {
			return PayPalInvoiceReadShowResponse{}, ErrPayPalInvoiceReadNotFound
		}
		return PayPalInvoiceReadShowResponse{}, ErrPayPalInvoiceReadProvider
	}
	invoice, ok := redactPayPalInvoiceReadSummary(raw, query.InvoiceID)
	if !ok {
		return PayPalInvoiceReadShowResponse{}, ErrPayPalInvoiceReadResult
	}
	resultBytes, err := json.Marshal(invoice)
	if err != nil {
		return PayPalInvoiceReadShowResponse{}, ErrPayPalInvoiceReadResult
	}
	resultHash := sha256.Sum256(resultBytes)
	receipt := newPayPalInvoiceReadReceipt(
		PayPalInvoiceShowReadOperation, PayPalInvoiceShowReadEndpoint, queryDigest, hex.EncodeToString(resultHash[:]),
		1, 1, 0, false, 1, service.now().UTC(),
	)
	return PayPalInvoiceReadShowResponse{
		SyntheticOnly: true,
		Permission:    payPalInvoiceReadPermissionReceipt(PayPalInvoiceShowReadOperation, PayPalInvoiceShowReadEndpoint),
		Invoice:       invoice,
		Receipt:       receipt,
	}, nil
}

func (service *PayPalInvoiceReadService) collect(
	ctx context.Context,
	operation string,
	endpoint string,
	providerQuery PayPalInvoiceReadProviderQuery,
) (PayPalInvoiceReadCollectionResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadProvider
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalInvoiceReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadProvider
	}
	queryDigest := payPalInvoiceReadQueryDigest(operation, providerQuery)
	var page PayPalInvoiceReadProviderPage
	var err error
	if operation == PayPalInvoiceSearchReadOperation {
		page, err = service.provider.SearchInvoices(readContext, providerQuery)
	} else {
		page, err = service.provider.ListInvoices(readContext, providerQuery)
	}
	if err != nil {
		return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadProvider
	}
	if page.TotalItems < 0 || page.TotalItems > PayPalInvoiceReadPageSize*PayPalInvoiceReadMaxPage ||
		page.TotalPages < 0 || page.TotalPages > PayPalInvoiceReadMaxPage || len(page.Invoices) > PayPalInvoiceReadPageSize {
		return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadResult
	}
	expectedPages := 0
	if page.TotalItems > 0 {
		expectedPages = (page.TotalItems + PayPalInvoiceReadPageSize - 1) / PayPalInvoiceReadPageSize
	}
	if page.TotalPages != expectedPages {
		return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadResult
	}
	invoices := make([]PayPalInvoiceReadListRow, 0, len(page.Invoices))
	seen := make(map[string]struct{}, len(page.Invoices))
	for _, raw := range page.Invoices {
		row, ok := redactPayPalInvoiceReadListRow(raw)
		if !ok {
			return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadResult
		}
		if operation == PayPalInvoiceSearchReadOperation &&
			((providerQuery.Status != "" && row.Status != providerQuery.Status) ||
				(providerQuery.InvoiceNumber != "" && row.InvoiceNumber != providerQuery.InvoiceNumber)) {
			return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadResult
		}
		if _, exists := seen[row.InvoiceID]; exists {
			return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadResult
		}
		seen[row.InvoiceID] = struct{}{}
		invoices = append(invoices, row)
	}
	hasMore := page.TotalPages > providerQuery.Page
	resultBytes, err := json.Marshal(struct {
		Page     int                        `json:"page"`
		Invoices []PayPalInvoiceReadListRow `json:"invoices"`
		HasMore  bool                       `json:"has_more"`
	}{providerQuery.Page, invoices, hasMore})
	if err != nil {
		return PayPalInvoiceReadCollectionResponse{}, ErrPayPalInvoiceReadResult
	}
	resultHash := sha256.Sum256(resultBytes)
	createdAt := service.now().UTC()
	receipt := newPayPalInvoiceReadReceipt(
		operation, endpoint, queryDigest, hex.EncodeToString(resultHash[:]), len(invoices),
		PayPalInvoiceReadPageSize, providerQuery.Page, hasMore, 1, createdAt,
	)
	return PayPalInvoiceReadCollectionResponse{
		SyntheticOnly: true,
		Page:          providerQuery.Page,
		PageSize:      PayPalInvoiceReadPageSize,
		HasMore:       hasMore,
		Permission:    payPalInvoiceReadPermissionReceipt(operation, endpoint),
		Invoices:      invoices,
		Receipt:       receipt,
	}, nil
}

func validatePayPalInvoiceReadPermission(permission PayPalInvoiceReadPermission, operation string) error {
	if permission.Operation != operation || permission.ExactOAuthScope != PayPalInvoiceReadScope || !permission.ReadOnly || !permission.OwnerConfirmed {
		return ErrPayPalInvoiceReadPermission
	}
	return nil
}

func normalizePayPalInvoiceReadPage(page int) (int, error) {
	if page == 0 {
		page = 1
	}
	if page < 1 || page > PayPalInvoiceReadMaxPage {
		return 0, ErrPayPalInvoiceReadQuery
	}
	return page, nil
}

func redactPayPalInvoiceReadListRow(raw PayPalInvoiceReadRaw) (PayPalInvoiceReadListRow, bool) {
	if !payPalInvoiceReadIDPattern.MatchString(raw.InvoiceID) || !payPalInvoiceNumberPattern.MatchString(raw.InvoiceNumber) ||
		!validPayPalInvoiceReadStatus(raw.Status) || !validPayPalInvoiceReadMoney(raw.Currency, raw.TotalAmount) || raw.InvoiceDate.IsZero() {
		return PayPalInvoiceReadListRow{}, false
	}
	return PayPalInvoiceReadListRow{
		InvoiceID: raw.InvoiceID, InvoiceNumber: raw.InvoiceNumber, Label: payPalInvoiceReadLabel(raw.InvoiceID),
		Status: raw.Status, InvoiceDate: raw.InvoiceDate.UTC(), Currency: raw.Currency, TotalAmount: raw.TotalAmount,
	}, true
}

func redactPayPalInvoiceReadSummary(raw PayPalInvoiceReadRaw, requestedID string) (PayPalInvoiceReadSummary, bool) {
	if raw.InvoiceID != requestedID || !payPalInvoiceReadIDPattern.MatchString(raw.InvoiceID) ||
		!payPalInvoiceNumberPattern.MatchString(raw.InvoiceNumber) || !validPayPalInvoiceReadStatus(raw.Status) ||
		!validPayPalInvoiceReadMoney(raw.Currency, raw.TotalAmount) || raw.InvoiceDate.IsZero() ||
		len(raw.LineItems) > PayPalInvoiceReadMaxDetailLines {
		return PayPalInvoiceReadSummary{}, false
	}
	if raw.DueDate != nil && (raw.DueDate.IsZero() || raw.DueDate.Before(raw.InvoiceDate)) {
		return PayPalInvoiceReadSummary{}, false
	}
	lines := make([]PayPalInvoiceReadLineSummary, 0, len(raw.LineItems))
	for index, rawLine := range raw.LineItems {
		if !validPayPalInvoiceReadMoney(rawLine.Currency, rawLine.Amount) {
			return PayPalInvoiceReadSummary{}, false
		}
		lines = append(lines, PayPalInvoiceReadLineSummary{
			Label: fmt.Sprintf("Line %02d", index+1), Currency: rawLine.Currency, Amount: rawLine.Amount,
		})
	}
	var dueDate *time.Time
	if raw.DueDate != nil {
		due := raw.DueDate.UTC()
		dueDate = &due
	}
	return PayPalInvoiceReadSummary{
		InvoiceID: raw.InvoiceID, InvoiceNumber: raw.InvoiceNumber, Status: raw.Status,
		InvoiceDate: raw.InvoiceDate.UTC(), DueDate: dueDate, Currency: raw.Currency,
		TotalAmount: raw.TotalAmount, LineItems: lines,
	}, true
}

func validPayPalInvoiceReadStatus(status string) bool {
	_, ok := payPalInvoiceReadStatuses[status]
	return ok
}

func validPayPalInvoiceReadMoney(currency, amount string) bool {
	return payPalInvoiceReadCurrency.MatchString(currency) && payPalInvoiceReadAmountPattern.MatchString(amount)
}

func payPalInvoiceReadLabel(invoiceID string) string {
	return "Invoice " + invoiceID[len("SYNTHETIC-INVOICE-"):]
}

func payPalInvoiceReadPermissionReceipt(operation, endpoint string) PayPalInvoiceReadPermissionReceipt {
	return PayPalInvoiceReadPermissionReceipt{
		Operation: operation, ProviderOperation: endpoint, ExactOAuthScope: PayPalInvoiceReadScope,
		Access: "read_only", OwnerConfirmed: true, LocalExecution: "deterministic_synthetic_fake",
		ProviderPermissionState: "not_qualified",
	}
}

func newPayPalInvoiceReadReceipt(
	operation string,
	endpoint string,
	querySHA256 string,
	resultSHA256 string,
	resultCount int,
	maximumResults int,
	page int,
	hasMore bool,
	attempts int,
	createdAt time.Time,
) PayPalInvoiceReadReceipt {
	receipt := PayPalInvoiceReadReceipt{
		ReceiptID: "pir_" + querySHA256[:24], CreatedAt: createdAt.UTC(), Operation: operation,
		ProviderOperation: endpoint, ExactOAuthScope: PayPalInvoiceReadScope, QuerySHA256: querySHA256,
		ResultSHA256: resultSHA256, ResultCount: resultCount, MaximumResults: maximumResults, Page: page,
		ProviderAttempts: attempts, Provider: "deterministic_synthetic_fake", SyntheticOnly: true,
		ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false, HasMore: hasMore,
	}
	canonical, _ := json.Marshal(receipt)
	digest := sha256.Sum256(canonical)
	receipt.ReceiptSHA256 = hex.EncodeToString(digest[:])
	return receipt
}

func payPalInvoiceReadQueryDigest(operation string, query any) string {
	canonical, _ := json.Marshal(struct {
		Operation string `json:"operation"`
		Query     any    `json:"query"`
	}{Operation: operation, Query: query})
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:])
}

type syntheticPayPalInvoiceReadProvider struct{}

func (syntheticPayPalInvoiceReadProvider) ListInvoices(_ context.Context, query PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadProviderPage, error) {
	return syntheticPayPalInvoiceReadPage(query, "", "")
}

func (syntheticPayPalInvoiceReadProvider) SearchInvoices(_ context.Context, query PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadProviderPage, error) {
	return syntheticPayPalInvoiceReadPage(query, query.Status, query.InvoiceNumber)
}

func (syntheticPayPalInvoiceReadProvider) ShowInvoice(_ context.Context, query PayPalInvoiceReadProviderQuery) (PayPalInvoiceReadRaw, error) {
	for index := 1; index <= PayPalInvoiceReadPageSize*PayPalInvoiceReadMaxPage; index++ {
		invoice := syntheticPayPalInvoice(index)
		if invoice.InvoiceID == query.InvoiceID {
			return invoice, nil
		}
	}
	return PayPalInvoiceReadRaw{}, ErrPayPalInvoiceReadNotFound
}

func syntheticPayPalInvoiceReadPage(query PayPalInvoiceReadProviderQuery, status, invoiceNumber string) (PayPalInvoiceReadProviderPage, error) {
	filtered := make([]PayPalInvoiceReadRaw, 0, PayPalInvoiceReadPageSize*PayPalInvoiceReadMaxPage)
	for index := 1; index <= PayPalInvoiceReadPageSize*PayPalInvoiceReadMaxPage; index++ {
		invoice := syntheticPayPalInvoice(index)
		if status != "" && invoice.Status != status {
			continue
		}
		if invoiceNumber != "" && invoice.InvoiceNumber != invoiceNumber {
			continue
		}
		filtered = append(filtered, invoice)
	}
	totalItems := len(filtered)
	totalPages := 0
	if totalItems > 0 {
		totalPages = (totalItems + query.PageSize - 1) / query.PageSize
	}
	start := (query.Page - 1) * query.PageSize
	if start >= totalItems {
		return PayPalInvoiceReadProviderPage{Invoices: []PayPalInvoiceReadRaw{}, TotalItems: totalItems, TotalPages: totalPages}, nil
	}
	end := min(start+query.PageSize, totalItems)
	return PayPalInvoiceReadProviderPage{Invoices: filtered[start:end], TotalItems: totalItems, TotalPages: totalPages}, nil
}

func syntheticPayPalInvoice(index int) PayPalInvoiceReadRaw {
	invoiceDate := time.Date(2026, time.October, index, 12, 0, 0, 0, time.UTC)
	dueDate := invoiceDate.AddDate(0, 0, 30)
	statuses := [...]string{"DRAFT", "SENT", "PAID", "UNPAID", "PARTIALLY_PAID", "CANCELLED"}
	return PayPalInvoiceReadRaw{
		InvoiceID: fmt.Sprintf("SYNTHETIC-INVOICE-%03d", index), InvoiceNumber: fmt.Sprintf("BHG-SYNTHETIC-INV-%03d", index),
		Status: statuses[(index-1)%len(statuses)], InvoiceDate: invoiceDate, DueDate: &dueDate,
		Currency: "USD", TotalAmount: fmt.Sprintf("%d.%02d", 20+index, index),
		LineItems: []PayPalInvoiceReadRawLine{
			{Description: fmt.Sprintf("private synthetic item %03d", index), Currency: "USD", Amount: fmt.Sprintf("%d.%02d", 20+index, index)},
		},
		RecipientName: "Synthetic Recipient", RecipientEmail: "recipient@example.test", InvoicerEmail: "invoicer@example.test",
		Memo: "private synthetic memo", Note: "private synthetic note", PaymentURL: "https://example.test/private-invoice",
		ActionLinks: []string{"https://example.test/paypal/send", "https://example.test/paypal/pay"},
	}
}
