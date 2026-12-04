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
	PayPalTransactionSearchOperation = "paypal.transaction.search.read"
	// PayPalTransactionSearchEndpoint is the documented PayPal list operation.
	PayPalTransactionSearchEndpoint  = "GET /v1/reporting/transactions"
	PayPalTransactionSearchScope     = "https://uri.paypal.com/services/reporting/search/read"
	PayPalTransactionSearchMaxRows   = 25
	PayPalTransactionSearchMaxWindow = 31 * 24 * time.Hour
	PayPalTransactionSearchMaxTries  = 2
	PayPalTransactionSearchTimeout   = 10 * time.Second
)

// PayPalTransactionSearchSyntheticID is the sole transaction identifier
// accepted by the local exact-reference reconciliation preview.
const PayPalTransactionSearchSyntheticID = "SYNTHETIC00000001"

var (
	ErrPayPalTransactionSearchPermission = errors.New("PayPal transaction-search permission is invalid")
	ErrPayPalTransactionSearchQuery      = errors.New("PayPal transaction-search query is invalid")
	ErrPayPalTransactionSearchProvider   = errors.New("PayPal transaction-search provider is unavailable")
	ErrPayPalTransactionSearchResult     = errors.New("PayPal transaction-search provider result is invalid")
)

var (
	payPalTransactionCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalTransactionAmountPattern   = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
)

// PayPalTransactionSearchQuery is deliberately narrower than PayPal's full
// search API. It admits a required time window, optional status/currency
// filters, the one fixed synthetic transaction ID, and a result cap no greater
// than 25.
type PayPalTransactionSearchQuery struct {
	TransactionID     string
	StartDate         time.Time
	EndDate           time.Time
	TransactionStatus string
	CurrencyCode      string
	Limit             int
}

// PayPalTransactionSearchPermission binds consent to one read-only operation
// and one exact OAuth scope. The current implementation accepts this only for
// the local synthetic provider; provider scope qualification remains separate.
type PayPalTransactionSearchPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

// PayPalTransactionSearchProviderQuery contains the fixed, bounded search
// parameters a future execution adapter may translate to PayPal's GET route.
// TransactionID is empty for portfolio search or the fixed synthetic reference
// for the reconciliation preview. The query exposes no arbitrary fields or
// write operation to callers.
type PayPalTransactionSearchProviderQuery struct {
	TransactionID               string
	StartDate                   time.Time
	EndDate                     time.Time
	TransactionStatus           string
	CurrencyCode                string
	Page                        int
	PageSize                    int
	Fields                      string
	BalanceAffectingRecordsOnly bool
}

// PayPalTransactionSearchRawRecord models provider fields at the execution
// boundary. Identity and free-text fields are discarded before any result or
// receipt can leave this package.
type PayPalTransactionSearchRawRecord struct {
	TransactionID   string
	PayPalAccountID string
	PayerEmail      string
	PayerName       string
	Subject         string
	Note            string
	OccurredAt      time.Time
	Status          string
	GrossAmount     string
	CurrencyCode    string
}

type PayPalTransactionSearchProviderPage struct {
	Records []PayPalTransactionSearchRawRecord
	HasMore bool
}

// PayPalTransactionSearchProvider is a read-only consumer contract. It has no
// method for creating, capturing, refunding, recording, or changing payments.
type PayPalTransactionSearchProvider interface {
	SearchTransactions(context.Context, PayPalTransactionSearchProviderQuery) (PayPalTransactionSearchProviderPage, error)
}

type retryableTransactionSearchRead interface {
	ReadRetryable() bool
}

type PayPalTransactionSearchRow struct {
	OccurredAt   time.Time `json:"occurred_at"`
	Status       string    `json:"status"`
	GrossAmount  string    `json:"gross_amount"`
	CurrencyCode string    `json:"currency_code"`
}

type PayPalTransactionSearchPermissionReceipt struct {
	Operation               string `json:"operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalTransactionSearchReceipt contains no transaction ID, payer data, or
// raw query values. It is returned with this response and is not durable.
type PayPalTransactionSearchReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	MaximumResults            int       `json:"maximum_results"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
	HasMore                   bool      `json:"has_more"`
}

type PayPalTransactionSearchResponse struct {
	SyntheticOnly bool                                     `json:"synthetic_only"`
	Permission    PayPalTransactionSearchPermissionReceipt `json:"permission"`
	Transactions  []PayPalTransactionSearchRow             `json:"transactions"`
	Receipt       PayPalTransactionSearchReceipt           `json:"receipt"`
}

type PayPalTransactionSearchService struct {
	provider PayPalTransactionSearchProvider
	now      func() time.Time
}

func NewPayPalTransactionSearchService(provider PayPalTransactionSearchProvider) *PayPalTransactionSearchService {
	return &PayPalTransactionSearchService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalTransactionSearchService returns an offline, deterministic
// fixture provider. It does not read configuration or contact PayPal.
func NewSyntheticPayPalTransactionSearchService() *PayPalTransactionSearchService {
	return NewPayPalTransactionSearchService(syntheticPayPalTransactionSearchProvider{})
}

func (service *PayPalTransactionSearchService) Search(
	ctx context.Context,
	query PayPalTransactionSearchQuery,
	permission PayPalTransactionSearchPermission,
) (PayPalTransactionSearchResponse, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalTransactionSearchResponse{}, ErrPayPalTransactionSearchProvider
	}
	if permission.Operation != PayPalTransactionSearchOperation || permission.ExactOAuthScope != PayPalTransactionSearchScope ||
		!permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalTransactionSearchResponse{}, ErrPayPalTransactionSearchPermission
	}
	normalized, err := normalizePayPalTransactionSearchQuery(query)
	if err != nil {
		return PayPalTransactionSearchResponse{}, err
	}
	searchContext, cancel := context.WithTimeout(ctx, PayPalTransactionSearchTimeout)
	defer cancel()
	if err := searchContext.Err(); err != nil {
		return PayPalTransactionSearchResponse{}, ErrPayPalTransactionSearchProvider
	}

	providerQuery := PayPalTransactionSearchProviderQuery{
		TransactionID:               normalized.TransactionID,
		StartDate:                   normalized.StartDate,
		EndDate:                     normalized.EndDate,
		TransactionStatus:           normalized.TransactionStatus,
		CurrencyCode:                normalized.CurrencyCode,
		Page:                        1,
		PageSize:                    normalized.Limit,
		Fields:                      "transaction_info",
		BalanceAffectingRecordsOnly: true,
	}
	var page PayPalTransactionSearchProviderPage
	attempts := 0
	for attempts < PayPalTransactionSearchMaxTries {
		attempts++
		page, err = service.provider.SearchTransactions(searchContext, providerQuery)
		if searchContext.Err() != nil {
			return PayPalTransactionSearchResponse{}, ErrPayPalTransactionSearchProvider
		}
		if err == nil {
			break
		}
		var retryable retryableTransactionSearchRead
		if attempts >= PayPalTransactionSearchMaxTries || searchContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalTransactionSearchResponse{}, ErrPayPalTransactionSearchProvider
		}
	}
	if len(page.Records) > normalized.Limit {
		return PayPalTransactionSearchResponse{}, ErrPayPalTransactionSearchResult
	}
	rows := make([]PayPalTransactionSearchRow, 0, len(page.Records))
	for _, record := range page.Records {
		row, ok := redactPayPalTransactionSearchRecord(record, normalized)
		if !ok {
			return PayPalTransactionSearchResponse{}, ErrPayPalTransactionSearchResult
		}
		rows = append(rows, row)
	}
	queryDigest := payPalTransactionSearchQueryDigest(normalized)
	resultBytes, err := json.Marshal(rows)
	if err != nil {
		return PayPalTransactionSearchResponse{}, ErrPayPalTransactionSearchResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	createdAt := service.now().UTC()
	receipt := newPayPalTransactionSearchReceipt(queryDigest, resultSHA256, len(rows), normalized.Limit, attempts, page.HasMore, createdAt)
	return PayPalTransactionSearchResponse{
		SyntheticOnly: true,
		Permission: PayPalTransactionSearchPermissionReceipt{
			Operation:               PayPalTransactionSearchOperation,
			ExactOAuthScope:         PayPalTransactionSearchScope,
			Access:                  "read_only",
			OwnerConfirmed:          true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Transactions: rows,
		Receipt:      receipt,
	}, nil
}

func normalizePayPalTransactionSearchQuery(query PayPalTransactionSearchQuery) (PayPalTransactionSearchQuery, error) {
	if (query.TransactionID != "" && query.TransactionID != PayPalTransactionSearchSyntheticID) ||
		query.StartDate.IsZero() || query.EndDate.IsZero() || query.EndDate.Before(query.StartDate) ||
		query.EndDate.Sub(query.StartDate) > PayPalTransactionSearchMaxWindow || query.Limit < 1 || query.Limit > PayPalTransactionSearchMaxRows {
		return PayPalTransactionSearchQuery{}, ErrPayPalTransactionSearchQuery
	}
	query.StartDate = query.StartDate.UTC()
	query.EndDate = query.EndDate.UTC()
	query.TransactionStatus = strings.TrimSpace(query.TransactionStatus)
	if query.TransactionStatus != "" && query.TransactionStatus != "D" && query.TransactionStatus != "P" && query.TransactionStatus != "S" && query.TransactionStatus != "V" {
		return PayPalTransactionSearchQuery{}, ErrPayPalTransactionSearchQuery
	}
	query.CurrencyCode = strings.ToUpper(strings.TrimSpace(query.CurrencyCode))
	if query.CurrencyCode != "" && !payPalTransactionCurrencyPattern.MatchString(query.CurrencyCode) {
		return PayPalTransactionSearchQuery{}, ErrPayPalTransactionSearchQuery
	}
	return query, nil
}

func redactPayPalTransactionSearchRecord(record PayPalTransactionSearchRawRecord, query PayPalTransactionSearchQuery) (PayPalTransactionSearchRow, bool) {
	if record.OccurredAt.IsZero() || record.OccurredAt.Before(query.StartDate) || record.OccurredAt.After(query.EndDate) ||
		(query.TransactionID != "" && record.TransactionID != query.TransactionID) ||
		(record.Status != "D" && record.Status != "P" && record.Status != "S" && record.Status != "V") ||
		!payPalTransactionAmountPattern.MatchString(record.GrossAmount) || !payPalTransactionCurrencyPattern.MatchString(record.CurrencyCode) {
		return PayPalTransactionSearchRow{}, false
	}
	if query.TransactionStatus != "" && record.Status != query.TransactionStatus || query.CurrencyCode != "" && record.CurrencyCode != query.CurrencyCode {
		return PayPalTransactionSearchRow{}, false
	}
	return PayPalTransactionSearchRow{
		OccurredAt:   record.OccurredAt.UTC(),
		Status:       record.Status,
		GrossAmount:  record.GrossAmount,
		CurrencyCode: record.CurrencyCode,
	}, true
}

func payPalTransactionSearchQueryDigest(query PayPalTransactionSearchQuery) string {
	identifierDigest := sha256.Sum256([]byte("bhg/paypal-transaction-search-id/v1\n" + query.TransactionID))
	canonical := fmt.Sprintf("bhg/paypal-transaction-search-query/v2\n%s\n%s\n%s\n%s\n%s\n%d",
		query.StartDate.Format(time.RFC3339Nano), query.EndDate.Format(time.RFC3339Nano),
		query.TransactionStatus, query.CurrencyCode, hex.EncodeToString(identifierDigest[:]), query.Limit)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalTransactionSearchReceipt(querySHA256, resultSHA256 string, count, limit, attempts int, hasMore bool, createdAt time.Time) PayPalTransactionSearchReceipt {
	canonical := fmt.Sprintf("bhg/paypal-transaction-search-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%t\n%s",
		PayPalTransactionSearchOperation, PayPalTransactionSearchScope, querySHA256, resultSHA256,
		count, limit, attempts, hasMore, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalTransactionSearchReceipt{
		ReceiptID:                 "tss_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalTransactionSearchOperation,
		ExactOAuthScope:           PayPalTransactionSearchScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		ResultCount:               count,
		MaximumResults:            limit,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
		HasMore:                   hasMore,
	}
}

type syntheticPayPalTransactionSearchProvider struct{}

func (syntheticPayPalTransactionSearchProvider) SearchTransactions(_ context.Context, query PayPalTransactionSearchProviderQuery) (PayPalTransactionSearchProviderPage, error) {
	if query.Page != 1 || query.PageSize < 1 || query.PageSize > PayPalTransactionSearchMaxRows || query.Fields != "transaction_info" || !query.BalanceAffectingRecordsOnly {
		return PayPalTransactionSearchProviderPage{}, ErrPayPalTransactionSearchQuery
	}
	records := []PayPalTransactionSearchRawRecord{
		{
			TransactionID: PayPalTransactionSearchSyntheticID, PayPalAccountID: "SYNTHETIC-ACCOUNT-001",
			PayerEmail: "synthetic-payer-one@example.test", PayerName: "Synthetic Payer One",
			Subject: "Synthetic transaction search sample", Note: "Fixture only; not a payment record.",
			OccurredAt: query.StartDate, Status: "S", GrossAmount: "24.50", CurrencyCode: "USD",
		},
		{
			TransactionID: "SYNTHETIC-TRANSACTION-002", PayPalAccountID: "SYNTHETIC-ACCOUNT-002",
			PayerEmail: "synthetic-payer-two@example.test", PayerName: "Synthetic Payer Two",
			Subject: "Synthetic pending transaction sample", Note: "Fixture only; no funds moved.",
			OccurredAt: query.EndDate, Status: "P", GrossAmount: "9.99", CurrencyCode: "USD",
		},
	}
	filtered := make([]PayPalTransactionSearchRawRecord, 0, len(records))
	for _, record := range records {
		if query.TransactionID != "" && query.TransactionID != record.TransactionID ||
			query.TransactionStatus != "" && query.TransactionStatus != record.Status ||
			query.CurrencyCode != "" && query.CurrencyCode != record.CurrencyCode {
			continue
		}
		filtered = append(filtered, record)
	}
	page := PayPalTransactionSearchProviderPage{HasMore: len(filtered) > query.PageSize}
	if len(filtered) > query.PageSize {
		filtered = filtered[:query.PageSize]
	}
	page.Records = filtered
	return page, nil
}
