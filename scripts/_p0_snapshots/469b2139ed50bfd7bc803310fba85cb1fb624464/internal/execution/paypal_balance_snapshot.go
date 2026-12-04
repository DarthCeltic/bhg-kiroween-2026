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
	PayPalBalanceReadOperation = "paypal.balance.read"
	PayPalBalanceReadScope     = "https://uri.paypal.com/services/reporting/balances/read"
	PayPalBalanceReadMaxRows   = 10
	PayPalBalanceReadMaxTries  = 2
	PayPalBalanceReadTimeout   = 10 * time.Second
)

var (
	ErrPayPalBalanceReadPermission = errors.New("PayPal balance-read permission is invalid")
	ErrPayPalBalanceReadQuery      = errors.New("PayPal balance-read query is invalid")
	ErrPayPalBalanceReadProvider   = errors.New("PayPal balance-read provider is unavailable")
	ErrPayPalBalanceReadResult     = errors.New("PayPal balance-read provider result is invalid")
)

var payPalBalanceCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
var payPalBalanceAmountPattern = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,12})(?:\.[0-9]{1,4})?$`)

type PayPalBalanceReadQuery struct {
	AsOfTime     *time.Time
	CurrencyCode string
}

type PayPalBalanceReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalBalanceReadProviderQuery struct {
	AsOfTime     *time.Time
	CurrencyCode string
	MaximumRows  int
}

type PayPalBalanceRawRow struct {
	AccountID        string
	CurrencyCode     string
	Primary          bool
	TotalBalance     string
	AvailableBalance string
	WithheldBalance  string
}

type PayPalBalanceProviderPage struct {
	Rows            []PayPalBalanceRawRow
	AsOfTime        time.Time
	LastRefreshTime time.Time
}

// PayPalBalanceReadProvider is a read-only consumer contract. It has no method
// for moving funds or changing PayPal account state.
type PayPalBalanceReadProvider interface {
	ReadBalances(context.Context, PayPalBalanceReadProviderQuery) (PayPalBalanceProviderPage, error)
}

type retryablePayPalBalanceRead interface {
	ReadRetryable() bool
}

type PayPalBalanceSnapshotRow struct {
	CurrencyCode     string `json:"currency_code"`
	Primary          bool   `json:"primary"`
	TotalBalance     string `json:"total_balance"`
	AvailableBalance string `json:"available_balance"`
	WithheldBalance  string `json:"withheld_balance"`
}

type PayPalBalancePermissionReceipt struct {
	Operation               string `json:"operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalBalanceReadReceipt contains only bounded operation metadata and
// digests. It is returned with this response and is not durable.
type PayPalBalanceReadReceipt struct {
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

type PayPalBalanceSnapshot struct {
	SyntheticOnly bool                           `json:"synthetic_only"`
	AsOfTime      time.Time                      `json:"as_of_time"`
	LastRefresh   time.Time                      `json:"last_refresh_time"`
	Permission    PayPalBalancePermissionReceipt `json:"permission"`
	Balances      []PayPalBalanceSnapshotRow     `json:"balances"`
	Receipt       PayPalBalanceReadReceipt       `json:"receipt"`
}

type PayPalBalanceReadService struct {
	provider PayPalBalanceReadProvider
	now      func() time.Time
}

func NewPayPalBalanceReadService(provider PayPalBalanceReadProvider) *PayPalBalanceReadService {
	return &PayPalBalanceReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalBalanceReadService returns an offline fixture provider.
// It does not read configuration or contact PayPal.
func NewSyntheticPayPalBalanceReadService() *PayPalBalanceReadService {
	return NewPayPalBalanceReadService(syntheticPayPalBalanceReadProvider{})
}

func (service *PayPalBalanceReadService) Read(
	ctx context.Context,
	query PayPalBalanceReadQuery,
	permission PayPalBalanceReadPermission,
) (PayPalBalanceSnapshot, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalBalanceSnapshot{}, ErrPayPalBalanceReadProvider
	}
	if permission.Operation != PayPalBalanceReadOperation || permission.ExactOAuthScope != PayPalBalanceReadScope || !permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalBalanceSnapshot{}, ErrPayPalBalanceReadPermission
	}
	now := service.now().UTC()
	normalized, err := normalizePayPalBalanceReadQuery(query, now)
	if err != nil {
		return PayPalBalanceSnapshot{}, err
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalBalanceReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalBalanceSnapshot{}, ErrPayPalBalanceReadProvider
	}
	providerQuery := PayPalBalanceReadProviderQuery{CurrencyCode: normalized.CurrencyCode, MaximumRows: PayPalBalanceReadMaxRows}
	if normalized.AsOfTime != nil {
		asOf := normalized.AsOfTime.UTC()
		providerQuery.AsOfTime = &asOf
	}
	var page PayPalBalanceProviderPage
	attempts := 0
	for attempts < PayPalBalanceReadMaxTries {
		attempts++
		page, err = service.provider.ReadBalances(readContext, providerQuery)
		if err == nil {
			break
		}
		var retryable retryablePayPalBalanceRead
		if attempts >= PayPalBalanceReadMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalBalanceSnapshot{}, ErrPayPalBalanceReadProvider
		}
	}
	if page.AsOfTime.IsZero() || page.LastRefreshTime.IsZero() || page.AsOfTime.After(now.Add(time.Minute)) || page.LastRefreshTime.After(now.Add(time.Minute)) {
		return PayPalBalanceSnapshot{}, ErrPayPalBalanceReadResult
	}
	rows := make([]PayPalBalanceSnapshotRow, 0, min(len(page.Rows), PayPalBalanceReadMaxRows))
	for _, record := range page.Rows {
		if len(rows) == PayPalBalanceReadMaxRows {
			break
		}
		row, ok := redactPayPalBalanceRow(record, normalized)
		if !ok {
			return PayPalBalanceSnapshot{}, ErrPayPalBalanceReadResult
		}
		rows = append(rows, row)
	}
	hasMore := len(page.Rows) > len(rows)
	resultBytes, err := json.Marshal(struct {
		AsOfTime        time.Time                  `json:"as_of_time"`
		LastRefreshTime time.Time                  `json:"last_refresh_time"`
		Balances        []PayPalBalanceSnapshotRow `json:"balances"`
	}{AsOfTime: page.AsOfTime.UTC(), LastRefreshTime: page.LastRefreshTime.UTC(), Balances: rows})
	if err != nil {
		return PayPalBalanceSnapshot{}, ErrPayPalBalanceReadResult
	}
	queryDigest := payPalBalanceQueryDigest(normalized)
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	receipt := newPayPalBalanceReadReceipt(queryDigest, resultSHA256, len(rows), attempts, hasMore, now)
	return PayPalBalanceSnapshot{
		SyntheticOnly: true,
		AsOfTime:      page.AsOfTime.UTC(),
		LastRefresh:   page.LastRefreshTime.UTC(),
		Permission: PayPalBalancePermissionReceipt{
			Operation:               PayPalBalanceReadOperation,
			ExactOAuthScope:         PayPalBalanceReadScope,
			Access:                  "read_only",
			OwnerConfirmed:          true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Balances: rows,
		Receipt:  receipt,
	}, nil
}

func normalizePayPalBalanceReadQuery(query PayPalBalanceReadQuery, now time.Time) (PayPalBalanceReadQuery, error) {
	query.CurrencyCode = strings.ToUpper(strings.TrimSpace(query.CurrencyCode))
	if query.CurrencyCode != "" && !payPalBalanceCurrencyPattern.MatchString(query.CurrencyCode) {
		return PayPalBalanceReadQuery{}, ErrPayPalBalanceReadQuery
	}
	if query.AsOfTime != nil {
		if query.AsOfTime.IsZero() || query.AsOfTime.After(now) || query.AsOfTime.Before(now.AddDate(-3, 0, 0)) {
			return PayPalBalanceReadQuery{}, ErrPayPalBalanceReadQuery
		}
		asOf := query.AsOfTime.UTC()
		query.AsOfTime = &asOf
	}
	return query, nil
}

func redactPayPalBalanceRow(record PayPalBalanceRawRow, query PayPalBalanceReadQuery) (PayPalBalanceSnapshotRow, bool) {
	if !payPalBalanceCurrencyPattern.MatchString(record.CurrencyCode) ||
		!payPalBalanceAmountPattern.MatchString(record.TotalBalance) || !payPalBalanceAmountPattern.MatchString(record.AvailableBalance) ||
		!payPalBalanceAmountPattern.MatchString(record.WithheldBalance) ||
		(query.CurrencyCode != "" && record.CurrencyCode != query.CurrencyCode) {
		return PayPalBalanceSnapshotRow{}, false
	}
	return PayPalBalanceSnapshotRow{
		CurrencyCode:     record.CurrencyCode,
		Primary:          record.Primary,
		TotalBalance:     record.TotalBalance,
		AvailableBalance: record.AvailableBalance,
		WithheldBalance:  record.WithheldBalance,
	}, true
}

func payPalBalanceQueryDigest(query PayPalBalanceReadQuery) string {
	asOfTime := "latest"
	if query.AsOfTime != nil {
		asOfTime = query.AsOfTime.UTC().Format(time.RFC3339Nano)
	}
	canonical := fmt.Sprintf("bhg/paypal-balance-read-query/v1\n%s\n%s", asOfTime, query.CurrencyCode)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalBalanceReadReceipt(querySHA256, resultSHA256 string, count, attempts int, hasMore bool, createdAt time.Time) PayPalBalanceReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-balance-read-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%t\n%s",
		PayPalBalanceReadOperation, PayPalBalanceReadScope, querySHA256, resultSHA256,
		count, attempts, hasMore, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalBalanceReadReceipt{
		ReceiptID:                 "pbr_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalBalanceReadOperation,
		ExactOAuthScope:           PayPalBalanceReadScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		ResultCount:               count,
		MaximumResults:            PayPalBalanceReadMaxRows,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
		HasMore:                   hasMore,
	}
}

type syntheticPayPalBalanceReadProvider struct{}

func (syntheticPayPalBalanceReadProvider) ReadBalances(_ context.Context, query PayPalBalanceReadProviderQuery) (PayPalBalanceProviderPage, error) {
	if query.MaximumRows != PayPalBalanceReadMaxRows {
		return PayPalBalanceProviderPage{}, ErrPayPalBalanceReadQuery
	}
	stamp := time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)
	if query.AsOfTime != nil {
		stamp = query.AsOfTime.UTC()
	}
	rows := []PayPalBalanceRawRow{
		{AccountID: "SYNTHETIC-BALANCE-ACCOUNT-001", CurrencyCode: "USD", Primary: true, TotalBalance: "1250.00", AvailableBalance: "1200.00", WithheldBalance: "50.00"},
		{AccountID: "SYNTHETIC-BALANCE-ACCOUNT-002", CurrencyCode: "EUR", Primary: false, TotalBalance: "80.00", AvailableBalance: "80.00", WithheldBalance: "0.00"},
	}
	if query.CurrencyCode != "" {
		filtered := make([]PayPalBalanceRawRow, 0, 1)
		for _, row := range rows {
			if row.CurrencyCode == query.CurrencyCode {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	return PayPalBalanceProviderPage{Rows: rows, AsOfTime: stamp, LastRefreshTime: stamp}, nil
}
