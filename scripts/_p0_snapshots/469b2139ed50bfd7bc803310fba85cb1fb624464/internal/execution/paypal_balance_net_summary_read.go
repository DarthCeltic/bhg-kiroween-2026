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
	PayPalBalanceNetSummaryReadOperation          = "paypal.balance-net-summary.read"
	PayPalBalanceNetSummaryReadScope              = "https://uri.paypal.com/services/reporting/dataapiserv/balance-net-activity/read"
	PayPalBalanceNetSummaryReadMaxDays            = 31
	PayPalBalanceNetSummaryReadMaxCurrencies      = 8
	PayPalBalanceNetSummaryReadMaxRowsPerCurrency = 31
	PayPalBalanceNetSummaryReadMaxColumns         = 8
	PayPalBalanceNetSummaryReadMaxTries           = 2
	PayPalBalanceNetSummaryReadTimeout            = 10 * time.Second
)

var (
	ErrPayPalBalanceNetSummaryReadPermission = errors.New("PayPal balance-net-summary permission is invalid")
	ErrPayPalBalanceNetSummaryReadQuery      = errors.New("PayPal balance-net-summary query is invalid")
	ErrPayPalBalanceNetSummaryReadProvider   = errors.New("PayPal balance-net-summary provider is unavailable")
	ErrPayPalBalanceNetSummaryReadResult     = errors.New("PayPal balance-net-summary provider result is invalid")
)

var (
	payPalBalanceNetSummaryDatePattern     = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[1-2][0-9]|3[0-1])$`)
	payPalBalanceNetSummaryLocalePattern   = regexp.MustCompile(`^[A-Za-z]{2}[-_][A-Za-z]{2}$`)
	payPalBalanceNetSummaryCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalBalanceNetSummaryNumberPattern   = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,12})(?:\.[0-9]{1,4})?$`)
	payPalBalanceNetSummaryCountPattern    = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,5})$`)
)

type PayPalBalanceNetSummaryReadQuery struct {
	FromDate string
	ToDate   string
	Locale   string
}

type PayPalBalanceNetSummaryReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalBalanceNetSummaryProviderQuery struct {
	FromDate               string
	ToDate                 string
	Locale                 string
	MaximumCurrencies      int
	MaximumRowsPerCurrency int
	MaximumColumns         int
}

type PayPalBalanceNetSummaryProviderTable struct {
	Columns []string
	Data    [][]string
}

type PayPalBalanceNetSummaryProviderCurrencyActivity struct {
	NetActivitySum  string
	FeeSum          string
	ActivityDetails [][]string
}

type PayPalBalanceNetSummaryProviderActivity struct {
	Currencies []string
	Columns    []string
	Activities []PayPalBalanceNetSummaryProviderCurrencyActivity
}

type PayPalBalanceNetSummaryProviderPage struct {
	LastRefreshDate      string
	ReconciliationPassed *bool
	BalanceSummary       PayPalBalanceNetSummaryProviderTable
	NetActivity          PayPalBalanceNetSummaryProviderActivity
	HasMore              bool
}

// PayPalBalanceNetSummaryReadProvider is a read-only consumer contract. It
// has no method for changing PayPal account state.
type PayPalBalanceNetSummaryReadProvider interface {
	ReadBalanceNetSummary(context.Context, PayPalBalanceNetSummaryProviderQuery) (PayPalBalanceNetSummaryProviderPage, error)
}

type retryablePayPalBalanceNetSummaryRead interface {
	ReadRetryable() bool
}

type PayPalBalanceNetSummaryCurrencyActivity struct {
	CurrencyCode       string `json:"currency_code"`
	NetActivitySum     string `json:"net_activity_sum"`
	FeeSum             string `json:"fee_sum"`
	ActivityDetailRows int    `json:"activity_detail_rows"`
}

type PayPalBalanceNetSummaryPermissionReceipt struct {
	Operation               string `json:"operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalBalanceNetSummaryReadReceipt contains only operation metadata and
// digests. It is returned with the response and is not durable.
type PayPalBalanceNetSummaryReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	CurrencyCount             int       `json:"currency_count"`
	BalanceRows               int       `json:"balance_rows"`
	ActivityDetailRows        int       `json:"activity_detail_rows"`
	MaximumCurrencies         int       `json:"maximum_currencies"`
	MaximumRowsPerCurrency    int       `json:"maximum_rows_per_currency"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalBalanceNetSummaryReadResult struct {
	SyntheticOnly         bool                                      `json:"synthetic_only"`
	FromDate              string                                    `json:"from_date"`
	ToDate                string                                    `json:"to_date"`
	Locale                string                                    `json:"locale"`
	LastRefreshDate       string                                    `json:"last_refresh_date"`
	ReconciliationPassed  bool                                      `json:"reconciliation_passed"`
	BalanceSummaryColumns []string                                  `json:"balance_summary_columns"`
	BalanceSummaryRows    [][]string                                `json:"balance_summary_rows"`
	NetActivity           []PayPalBalanceNetSummaryCurrencyActivity `json:"net_activity"`
	Permission            PayPalBalanceNetSummaryPermissionReceipt  `json:"permission"`
	Receipt               PayPalBalanceNetSummaryReadReceipt        `json:"receipt"`
}

type PayPalBalanceNetSummaryReadService struct {
	provider PayPalBalanceNetSummaryReadProvider
	now      func() time.Time
}

func NewPayPalBalanceNetSummaryReadService(provider PayPalBalanceNetSummaryReadProvider) *PayPalBalanceNetSummaryReadService {
	return &PayPalBalanceNetSummaryReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalBalanceNetSummaryReadService returns an offline fixture
// provider. It does not read configuration or contact PayPal.
func NewSyntheticPayPalBalanceNetSummaryReadService() *PayPalBalanceNetSummaryReadService {
	return NewPayPalBalanceNetSummaryReadService(syntheticPayPalBalanceNetSummaryReadProvider{})
}

func (service *PayPalBalanceNetSummaryReadService) Read(
	ctx context.Context,
	query PayPalBalanceNetSummaryReadQuery,
	permission PayPalBalanceNetSummaryReadPermission,
) (PayPalBalanceNetSummaryReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadProvider
	}
	if permission.Operation != PayPalBalanceNetSummaryReadOperation || permission.ExactOAuthScope != PayPalBalanceNetSummaryReadScope || !permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadPermission
	}
	normalized, err := normalizePayPalBalanceNetSummaryReadQuery(query)
	if err != nil {
		return PayPalBalanceNetSummaryReadResult{}, err
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalBalanceNetSummaryReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadProvider
	}
	providerQuery := PayPalBalanceNetSummaryProviderQuery{
		FromDate:               normalized.FromDate,
		ToDate:                 normalized.ToDate,
		Locale:                 normalized.Locale,
		MaximumCurrencies:      PayPalBalanceNetSummaryReadMaxCurrencies,
		MaximumRowsPerCurrency: PayPalBalanceNetSummaryReadMaxRowsPerCurrency,
		MaximumColumns:         PayPalBalanceNetSummaryReadMaxColumns,
	}
	var page PayPalBalanceNetSummaryProviderPage
	attempts := 0
	for attempts < PayPalBalanceNetSummaryReadMaxTries {
		attempts++
		page, err = service.provider.ReadBalanceNetSummary(readContext, providerQuery)
		if err == nil {
			if readContext.Err() != nil {
				return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadProvider
			}
			break
		}
		var retryable retryablePayPalBalanceNetSummaryRead
		if attempts >= PayPalBalanceNetSummaryReadMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadProvider
		}
	}
	if page.HasMore || page.ReconciliationPassed == nil || !payPalBalanceNetSummaryDatePattern.MatchString(page.LastRefreshDate) {
		return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadResult
	}
	if _, err := time.Parse("2006-01-02", page.LastRefreshDate); err != nil {
		return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadResult
	}
	netActivity, activityDetailRows, err := redactPayPalNetActivity(page.NetActivity)
	if err != nil {
		return PayPalBalanceNetSummaryReadResult{}, err
	}
	balanceColumns, balanceRows, err := redactPayPalBalanceNetSummaryTable(page.BalanceSummary, netActivity)
	if err != nil {
		return PayPalBalanceNetSummaryReadResult{}, err
	}
	if len(netActivity) > PayPalBalanceNetSummaryReadMaxCurrencies || (len(balanceRows) > 0 && len(balanceRows) > PayPalBalanceNetSummaryReadMaxCurrencies) {
		return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadResult
	}
	canonicalResult := struct {
		LastRefreshDate      string
		ReconciliationPassed bool
		BalanceColumns       []string
		BalanceRows          [][]string
		NetActivity          []PayPalBalanceNetSummaryCurrencyActivity
	}{page.LastRefreshDate, *page.ReconciliationPassed, balanceColumns, balanceRows, netActivity}
	resultBytes, err := json.Marshal(canonicalResult)
	if err != nil {
		return PayPalBalanceNetSummaryReadResult{}, ErrPayPalBalanceNetSummaryReadResult
	}
	queryDigest := payPalBalanceNetSummaryQueryDigest(normalized)
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	now := service.now().UTC()
	return PayPalBalanceNetSummaryReadResult{
		SyntheticOnly:         true,
		FromDate:              normalized.FromDate,
		ToDate:                normalized.ToDate,
		Locale:                normalized.Locale,
		LastRefreshDate:       page.LastRefreshDate,
		ReconciliationPassed:  *page.ReconciliationPassed,
		BalanceSummaryColumns: balanceColumns,
		BalanceSummaryRows:    balanceRows,
		NetActivity:           netActivity,
		Permission: PayPalBalanceNetSummaryPermissionReceipt{
			Operation:               PayPalBalanceNetSummaryReadOperation,
			ExactOAuthScope:         PayPalBalanceNetSummaryReadScope,
			Access:                  "read_only",
			OwnerConfirmed:          true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Receipt: newPayPalBalanceNetSummaryReadReceipt(queryDigest, resultSHA256, len(netActivity), len(balanceRows), activityDetailRows, attempts, now),
	}, nil
}

func normalizePayPalBalanceNetSummaryReadQuery(query PayPalBalanceNetSummaryReadQuery) (PayPalBalanceNetSummaryReadQuery, error) {
	from, err := parsePayPalBalanceNetSummaryDate(query.FromDate)
	if err != nil {
		return PayPalBalanceNetSummaryReadQuery{}, ErrPayPalBalanceNetSummaryReadQuery
	}
	to, err := parsePayPalBalanceNetSummaryDate(query.ToDate)
	if err != nil || to.Before(from) || int(to.Sub(from)/(24*time.Hour))+1 > PayPalBalanceNetSummaryReadMaxDays {
		return PayPalBalanceNetSummaryReadQuery{}, ErrPayPalBalanceNetSummaryReadQuery
	}
	locale := strings.TrimSpace(query.Locale)
	if !payPalBalanceNetSummaryLocalePattern.MatchString(locale) {
		return PayPalBalanceNetSummaryReadQuery{}, ErrPayPalBalanceNetSummaryReadQuery
	}
	locale = strings.ToLower(locale[:2]) + locale[2:3] + strings.ToUpper(locale[3:])
	return PayPalBalanceNetSummaryReadQuery{FromDate: from.Format("2006-01-02"), ToDate: to.Format("2006-01-02"), Locale: locale}, nil
}

func parsePayPalBalanceNetSummaryDate(value string) (time.Time, error) {
	if !payPalBalanceNetSummaryDatePattern.MatchString(value) {
		return time.Time{}, ErrPayPalBalanceNetSummaryReadQuery
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Format("2006-01-02") != value {
		return time.Time{}, ErrPayPalBalanceNetSummaryReadQuery
	}
	return parsed.UTC(), nil
}

func redactPayPalBalanceNetSummaryTable(table PayPalBalanceNetSummaryProviderTable, activity []PayPalBalanceNetSummaryCurrencyActivity) ([]string, [][]string, error) {
	if len(table.Columns) == 0 && len(table.Data) == 0 {
		return []string{}, [][]string{}, nil
	}
	if len(table.Columns) == 0 || len(table.Columns) > PayPalBalanceNetSummaryReadMaxColumns || len(table.Data) > PayPalBalanceNetSummaryReadMaxCurrencies {
		return nil, nil, ErrPayPalBalanceNetSummaryReadResult
	}
	columns := make([]string, 0, len(table.Columns))
	for _, column := range table.Columns {
		if !payPalBalanceNetSummaryAllowedColumn(column) {
			return nil, nil, ErrPayPalBalanceNetSummaryReadResult
		}
		columns = append(columns, column)
	}
	rows := make([][]string, 0, len(table.Data))
	knownCurrencies := make(map[string]struct{}, len(activity))
	for _, currency := range activity {
		knownCurrencies[currency.CurrencyCode] = struct{}{}
	}
	for _, rawRow := range table.Data {
		if len(rawRow) != len(columns) {
			return nil, nil, ErrPayPalBalanceNetSummaryReadResult
		}
		row := make([]string, 0, len(rawRow))
		for index, cell := range rawRow {
			if len(cell) == 3 && payPalBalanceNetSummaryCurrencyPattern.MatchString(cell) {
				if columns[index] == "CURRENCY" {
					if _, exists := knownCurrencies[cell]; !exists {
						return nil, nil, ErrPayPalBalanceNetSummaryReadResult
					}
				}
				row = append(row, cell)
				continue
			}
			if !payPalBalanceNetSummaryNumberPattern.MatchString(cell) || len(cell) > 32 {
				return nil, nil, ErrPayPalBalanceNetSummaryReadResult
			}
			row = append(row, cell)
		}
		rows = append(rows, row)
	}
	return columns, rows, nil
}

func redactPayPalNetActivity(raw PayPalBalanceNetSummaryProviderActivity) ([]PayPalBalanceNetSummaryCurrencyActivity, int, error) {
	if len(raw.Currencies) != len(raw.Activities) || len(raw.Currencies) > PayPalBalanceNetSummaryReadMaxCurrencies ||
		len(raw.Columns) == 0 || len(raw.Columns) > PayPalBalanceNetSummaryReadMaxColumns {
		return nil, 0, ErrPayPalBalanceNetSummaryReadResult
	}
	columns := make([]string, 0, len(raw.Columns))
	for _, column := range raw.Columns {
		if !payPalBalanceNetSummaryAllowedColumn(column) {
			return nil, 0, ErrPayPalBalanceNetSummaryReadResult
		}
		columns = append(columns, column)
	}
	seenCurrencies := make(map[string]struct{}, len(raw.Currencies))
	result := make([]PayPalBalanceNetSummaryCurrencyActivity, 0, len(raw.Currencies))
	totalDetailRows := 0
	for index, currency := range raw.Currencies {
		if !payPalBalanceNetSummaryCurrencyPattern.MatchString(currency) {
			return nil, 0, ErrPayPalBalanceNetSummaryReadResult
		}
		if _, exists := seenCurrencies[currency]; exists {
			return nil, 0, ErrPayPalBalanceNetSummaryReadResult
		}
		seenCurrencies[currency] = struct{}{}
		activity := raw.Activities[index]
		if !payPalBalanceNetSummaryNumberPattern.MatchString(activity.NetActivitySum) || !payPalBalanceNetSummaryNumberPattern.MatchString(activity.FeeSum) ||
			len(activity.ActivityDetails) > PayPalBalanceNetSummaryReadMaxRowsPerCurrency {
			return nil, 0, ErrPayPalBalanceNetSummaryReadResult
		}
		for _, detailRow := range activity.ActivityDetails {
			if len(detailRow) != len(columns) {
				return nil, 0, ErrPayPalBalanceNetSummaryReadResult
			}
			for columnIndex, value := range detailRow {
				if len(value) == 0 || len(value) > 32 || !payPalBalanceNetSummaryDetailCellAllowed(columns[columnIndex], value) {
					return nil, 0, ErrPayPalBalanceNetSummaryReadResult
				}
			}
		}
		totalDetailRows += len(activity.ActivityDetails)
		result = append(result, PayPalBalanceNetSummaryCurrencyActivity{
			CurrencyCode:       currency,
			NetActivitySum:     activity.NetActivitySum,
			FeeSum:             activity.FeeSum,
			ActivityDetailRows: len(activity.ActivityDetails),
		})
	}
	return result, totalDetailRows, nil
}

func payPalBalanceNetSummaryAllowedColumn(value string) bool {
	switch value {
	case "CURRENCY", "BALANCE", "TOTAL", "AVAILABLE", "WITHHELD", "TOTALBALANCE", "NETACTIVITY", "FEE", "ACTIVITY", "COUNT", "AMOUNT":
		return true
	default:
		return false
	}
}

func payPalBalanceNetSummaryDetailCellAllowed(column, value string) bool {
	switch column {
	case "ACTIVITY":
		return payPalDailySummaryAllowedActivity(value)
	case "COUNT":
		return payPalBalanceNetSummaryCountPattern.MatchString(value)
	case "AMOUNT", "BALANCE", "TOTAL", "AVAILABLE", "WITHHELD", "TOTALBALANCE", "NETACTIVITY", "FEE":
		return payPalBalanceNetSummaryNumberPattern.MatchString(value)
	case "CURRENCY":
		return payPalBalanceNetSummaryCurrencyPattern.MatchString(value)
	default:
		return false
	}
}

func payPalBalanceNetSummaryQueryDigest(query PayPalBalanceNetSummaryReadQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-balance-net-summary-query/v1\n%s\n%s\n%s", query.FromDate, query.ToDate, query.Locale)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalBalanceNetSummaryReadReceipt(querySHA256, resultSHA256 string, currencyCount, balanceRows, detailRows, attempts int, createdAt time.Time) PayPalBalanceNetSummaryReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-balance-net-summary-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%d\n%s",
		PayPalBalanceNetSummaryReadOperation, PayPalBalanceNetSummaryReadScope, querySHA256, resultSHA256,
		currencyCount, balanceRows, detailRows, attempts, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalBalanceNetSummaryReadReceipt{
		ReceiptID:                 "pbnr_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalBalanceNetSummaryReadOperation,
		ExactOAuthScope:           PayPalBalanceNetSummaryReadScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		CurrencyCount:             currencyCount,
		BalanceRows:               balanceRows,
		ActivityDetailRows:        detailRows,
		MaximumCurrencies:         PayPalBalanceNetSummaryReadMaxCurrencies,
		MaximumRowsPerCurrency:    PayPalBalanceNetSummaryReadMaxRowsPerCurrency,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
	}
}

type syntheticPayPalBalanceNetSummaryReadProvider struct{}

func (syntheticPayPalBalanceNetSummaryReadProvider) ReadBalanceNetSummary(_ context.Context, query PayPalBalanceNetSummaryProviderQuery) (PayPalBalanceNetSummaryProviderPage, error) {
	if query.MaximumCurrencies != PayPalBalanceNetSummaryReadMaxCurrencies || query.MaximumRowsPerCurrency != PayPalBalanceNetSummaryReadMaxRowsPerCurrency ||
		query.MaximumColumns != PayPalBalanceNetSummaryReadMaxColumns {
		return PayPalBalanceNetSummaryProviderPage{}, ErrPayPalBalanceNetSummaryReadQuery
	}
	reconciled := true
	return PayPalBalanceNetSummaryProviderPage{
		LastRefreshDate:      "2026-11-04",
		ReconciliationPassed: &reconciled,
		BalanceSummary: PayPalBalanceNetSummaryProviderTable{
			Columns: []string{"CURRENCY", "BALANCE"},
			Data:    [][]string{{"USD", "110.00"}, {"EUR", "80.00"}},
		},
		NetActivity: PayPalBalanceNetSummaryProviderActivity{
			Currencies: []string{"USD", "EUR"},
			Columns:    []string{"ACTIVITY", "COUNT", "AMOUNT"},
			Activities: []PayPalBalanceNetSummaryProviderCurrencyActivity{
				{NetActivitySum: "125.00", FeeSum: "3.75", ActivityDetails: [][]string{{"PAYMENT", "2", "125.00"}, {"REFUND", "1", "15.00"}}},
				{NetActivitySum: "80.00", FeeSum: "2.10", ActivityDetails: [][]string{{"PAYMENT", "1", "80.00"}}},
			},
		},
	}, nil
}
