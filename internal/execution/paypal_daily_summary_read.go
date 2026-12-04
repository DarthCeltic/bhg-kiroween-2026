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
	PayPalDailySummaryReadOperation          = "paypal.daily-summary.read"
	PayPalDailySummaryReadScope              = "https://uri.paypal.com/services/reporting/dataapiserv/daily/read"
	PayPalDailySummaryReadMaxDays            = 31
	PayPalDailySummaryReadMaxCurrencies      = 8
	PayPalDailySummaryReadMaxRowsPerCurrency = 31
	PayPalDailySummaryReadMaxActivities      = 16
	PayPalDailySummaryReadMaxCellsPerRow     = 8
	PayPalDailySummaryReadMaxTries           = 2
	PayPalDailySummaryReadTimeout            = 10 * time.Second
)

var (
	ErrPayPalDailySummaryReadPermission = errors.New("PayPal daily-summary permission is invalid")
	ErrPayPalDailySummaryReadQuery      = errors.New("PayPal daily-summary query is invalid")
	ErrPayPalDailySummaryReadProvider   = errors.New("PayPal daily-summary provider is unavailable")
	ErrPayPalDailySummaryReadResult     = errors.New("PayPal daily-summary provider result is invalid")
)

var (
	payPalDailySummaryDatePattern     = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[1-2][0-9]|3[0-1])$`)
	payPalDailySummaryLocalePattern   = regexp.MustCompile(`^[A-Za-z]{2}[-_][A-Za-z]{2}$`)
	payPalDailySummaryCurrencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	payPalDailySummaryActivityPattern = regexp.MustCompile(`^[A-Za-z]{1,32}$`)
	payPalDailySummaryCountPattern    = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,5})$`)
	payPalDailySummaryAmountPattern   = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,12})(?:\.[0-9]{1,4})?$`)
)

type PayPalDailySummaryReadQuery struct {
	FromDate string
	ToDate   string
	Locale   string
}

type PayPalDailySummaryReadPermission struct {
	Operation       string
	ExactOAuthScope string
	ReadOnly        bool
	OwnerConfirmed  bool
}

type PayPalDailySummaryProviderQuery struct {
	FromDate               string
	ToDate                 string
	Locale                 string
	MaximumCurrencies      int
	MaximumRowsPerCurrency int
	MaximumActivities      int
	MaximumCellsPerRow     int
}

// PayPalDailySummaryProviderSummary follows the provider's currency-wise
// response shape. Activity labels and data cells remain separate because the
// published response does not name the individual data columns. The synthetic
// fake uses [date, activity, count, amount] cells; this is illustrative fixture
// data and is not a production mapping for PayPal's unlabeled columns.
type PayPalDailySummaryProviderSummary struct {
	Activities []string
	Data       [][]string
}

type PayPalDailySummaryProviderPage struct {
	Currencies []string
	Summaries  []PayPalDailySummaryProviderSummary
	HasMore    bool
}

// PayPalDailySummaryReadProvider is a read-only consumer contract. It has no
// method for changing PayPal account state.
type PayPalDailySummaryReadProvider interface {
	ReadDailySummary(context.Context, PayPalDailySummaryProviderQuery) (PayPalDailySummaryProviderPage, error)
}

type retryablePayPalDailySummaryRead interface {
	ReadRetryable() bool
}

type PayPalDailySummaryCurrency struct {
	CurrencyCode string     `json:"currency_code"`
	Activities   []string   `json:"activities"`
	Rows         [][]string `json:"rows"`
}

type PayPalDailySummaryPermissionReceipt struct {
	Operation               string `json:"operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

// PayPalDailySummaryReadReceipt contains bounded operation metadata and
// digests only. It is returned with the response and is not durable.
type PayPalDailySummaryReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	CurrencyCount             int       `json:"currency_count"`
	ResultRows                int       `json:"result_rows"`
	MaximumCurrencies         int       `json:"maximum_currencies"`
	MaximumRowsPerCurrency    int       `json:"maximum_rows_per_currency"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalDailySummaryReadResult struct {
	SyntheticOnly bool                                `json:"synthetic_only"`
	FromDate      string                              `json:"from_date"`
	ToDate        string                              `json:"to_date"`
	Locale        string                              `json:"locale"`
	Permission    PayPalDailySummaryPermissionReceipt `json:"permission"`
	Currencies    []PayPalDailySummaryCurrency        `json:"currencies"`
	Receipt       PayPalDailySummaryReadReceipt       `json:"receipt"`
}

type PayPalDailySummaryReadService struct {
	provider PayPalDailySummaryReadProvider
	now      func() time.Time
}

func NewPayPalDailySummaryReadService(provider PayPalDailySummaryReadProvider) *PayPalDailySummaryReadService {
	return &PayPalDailySummaryReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalDailySummaryReadService returns an offline fixture
// provider. It does not read configuration or contact PayPal.
func NewSyntheticPayPalDailySummaryReadService() *PayPalDailySummaryReadService {
	return NewPayPalDailySummaryReadService(syntheticPayPalDailySummaryReadProvider{})
}

func (service *PayPalDailySummaryReadService) Read(
	ctx context.Context,
	query PayPalDailySummaryReadQuery,
	permission PayPalDailySummaryReadPermission,
) (PayPalDailySummaryReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalDailySummaryReadResult{}, ErrPayPalDailySummaryReadProvider
	}
	if permission.Operation != PayPalDailySummaryReadOperation || permission.ExactOAuthScope != PayPalDailySummaryReadScope || !permission.ReadOnly || !permission.OwnerConfirmed {
		return PayPalDailySummaryReadResult{}, ErrPayPalDailySummaryReadPermission
	}
	normalized, err := normalizePayPalDailySummaryReadQuery(query)
	if err != nil {
		return PayPalDailySummaryReadResult{}, err
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalDailySummaryReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalDailySummaryReadResult{}, ErrPayPalDailySummaryReadProvider
	}
	providerQuery := PayPalDailySummaryProviderQuery{
		FromDate:               normalized.FromDate,
		ToDate:                 normalized.ToDate,
		Locale:                 normalized.Locale,
		MaximumCurrencies:      PayPalDailySummaryReadMaxCurrencies,
		MaximumRowsPerCurrency: PayPalDailySummaryReadMaxRowsPerCurrency,
		MaximumActivities:      PayPalDailySummaryReadMaxActivities,
		MaximumCellsPerRow:     PayPalDailySummaryReadMaxCellsPerRow,
	}
	var page PayPalDailySummaryProviderPage
	attempts := 0
	for attempts < PayPalDailySummaryReadMaxTries {
		attempts++
		page, err = service.provider.ReadDailySummary(readContext, providerQuery)
		if err == nil {
			break
		}
		var retryable retryablePayPalDailySummaryRead
		if attempts >= PayPalDailySummaryReadMaxTries || readContext.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalDailySummaryReadResult{}, ErrPayPalDailySummaryReadProvider
		}
	}
	if page.HasMore || len(page.Currencies) != len(page.Summaries) || len(page.Currencies) > PayPalDailySummaryReadMaxCurrencies {
		return PayPalDailySummaryReadResult{}, ErrPayPalDailySummaryReadResult
	}
	currencies, rowCount, ok := redactPayPalDailySummaryPage(page, normalized)
	if !ok {
		return PayPalDailySummaryReadResult{}, ErrPayPalDailySummaryReadResult
	}
	resultBytes, err := json.Marshal(currencies)
	if err != nil {
		return PayPalDailySummaryReadResult{}, ErrPayPalDailySummaryReadResult
	}
	now := service.now().UTC()
	queryDigest := payPalDailySummaryQueryDigest(normalized)
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	return PayPalDailySummaryReadResult{
		SyntheticOnly: true,
		FromDate:      normalized.FromDate,
		ToDate:        normalized.ToDate,
		Locale:        normalized.Locale,
		Permission: PayPalDailySummaryPermissionReceipt{
			Operation:               PayPalDailySummaryReadOperation,
			ExactOAuthScope:         PayPalDailySummaryReadScope,
			Access:                  "read_only",
			OwnerConfirmed:          true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Currencies: currencies,
		Receipt:    newPayPalDailySummaryReadReceipt(queryDigest, resultSHA256, len(currencies), rowCount, attempts, now),
	}, nil
}

func normalizePayPalDailySummaryReadQuery(query PayPalDailySummaryReadQuery) (PayPalDailySummaryReadQuery, error) {
	from, err := parsePayPalDailySummaryDate(query.FromDate)
	if err != nil {
		return PayPalDailySummaryReadQuery{}, ErrPayPalDailySummaryReadQuery
	}
	to, err := parsePayPalDailySummaryDate(query.ToDate)
	if err != nil || to.Before(from) || int(to.Sub(from)/(24*time.Hour))+1 > PayPalDailySummaryReadMaxDays {
		return PayPalDailySummaryReadQuery{}, ErrPayPalDailySummaryReadQuery
	}
	locale := strings.TrimSpace(query.Locale)
	if !payPalDailySummaryLocalePattern.MatchString(locale) {
		return PayPalDailySummaryReadQuery{}, ErrPayPalDailySummaryReadQuery
	}
	separator := locale[2:3]
	locale = strings.ToLower(locale[:2]) + separator + strings.ToUpper(locale[3:])
	return PayPalDailySummaryReadQuery{FromDate: from.Format("2006-01-02"), ToDate: to.Format("2006-01-02"), Locale: locale}, nil
}

func parsePayPalDailySummaryDate(value string) (time.Time, error) {
	if !payPalDailySummaryDatePattern.MatchString(value) {
		return time.Time{}, ErrPayPalDailySummaryReadQuery
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Format("2006-01-02") != value {
		return time.Time{}, ErrPayPalDailySummaryReadQuery
	}
	return parsed.UTC(), nil
}

func redactPayPalDailySummaryPage(page PayPalDailySummaryProviderPage, query PayPalDailySummaryReadQuery) ([]PayPalDailySummaryCurrency, int, bool) {
	from, err := parsePayPalDailySummaryDate(query.FromDate)
	if err != nil {
		return nil, 0, false
	}
	to, err := parsePayPalDailySummaryDate(query.ToDate)
	if err != nil {
		return nil, 0, false
	}
	seenCurrencies := make(map[string]struct{}, len(page.Currencies))
	result := make([]PayPalDailySummaryCurrency, 0, len(page.Currencies))
	totalRows := 0
	for index, currency := range page.Currencies {
		if !payPalDailySummaryCurrencyPattern.MatchString(currency) {
			return nil, 0, false
		}
		if _, exists := seenCurrencies[currency]; exists {
			return nil, 0, false
		}
		seenCurrencies[currency] = struct{}{}
		summary := page.Summaries[index]
		if len(summary.Activities) == 0 || len(summary.Activities) > PayPalDailySummaryReadMaxActivities || len(summary.Data) == 0 || len(summary.Data) > PayPalDailySummaryReadMaxRowsPerCurrency {
			return nil, 0, false
		}
		activities := make([]string, 0, len(summary.Activities))
		seenActivities := make(map[string]struct{}, len(summary.Activities))
		for _, activity := range summary.Activities {
			if !payPalDailySummaryAllowedActivity(activity) {
				return nil, 0, false
			}
			if _, exists := seenActivities[activity]; exists {
				return nil, 0, false
			}
			seenActivities[activity] = struct{}{}
			activities = append(activities, activity)
		}
		rows := make([][]string, 0, len(summary.Data))
		for _, rawRow := range summary.Data {
			if len(rawRow) != 4 || len(rawRow) > PayPalDailySummaryReadMaxCellsPerRow {
				return nil, 0, false
			}
			row := make([]string, 0, len(rawRow))
			date, parseErr := parsePayPalDailySummaryDate(rawRow[0])
			if parseErr != nil || date.Before(from) || date.After(to) || !payPalDailySummaryAllowedActivity(rawRow[1]) ||
				!payPalDailySummaryCountPattern.MatchString(rawRow[2]) || !payPalDailySummaryAmountPattern.MatchString(rawRow[3]) {
				return nil, 0, false
			}
			for _, cell := range rawRow {
				if len(cell) == 0 || len(cell) > 32 {
					return nil, 0, false
				}
				row = append(row, cell)
			}
			rows = append(rows, row)
		}
		totalRows += len(rows)
		result = append(result, PayPalDailySummaryCurrency{CurrencyCode: currency, Activities: activities, Rows: rows})
	}
	return result, totalRows, true
}

func payPalDailySummaryAllowedActivity(value string) bool {
	if !payPalDailySummaryActivityPattern.MatchString(value) {
		return false
	}
	switch value {
	case "PAYMENT", "REFUND", "FEE", "CHARGEBACK":
		return true
	default:
		return false
	}
}

func payPalDailySummaryQueryDigest(query PayPalDailySummaryReadQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-daily-summary-query/v1\n%s\n%s\n%s", query.FromDate, query.ToDate, query.Locale)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalDailySummaryReadReceipt(querySHA256, resultSHA256 string, currencyCount, resultRows, attempts int, createdAt time.Time) PayPalDailySummaryReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-daily-summary-receipt/v1\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%s",
		PayPalDailySummaryReadOperation, PayPalDailySummaryReadScope, querySHA256, resultSHA256,
		currencyCount, resultRows, attempts, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalDailySummaryReadReceipt{
		ReceiptID:                 "pdsr_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalDailySummaryReadOperation,
		ExactOAuthScope:           PayPalDailySummaryReadScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		CurrencyCount:             currencyCount,
		ResultRows:                resultRows,
		MaximumCurrencies:         PayPalDailySummaryReadMaxCurrencies,
		MaximumRowsPerCurrency:    PayPalDailySummaryReadMaxRowsPerCurrency,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
	}
}

type syntheticPayPalDailySummaryReadProvider struct{}

func (syntheticPayPalDailySummaryReadProvider) ReadDailySummary(_ context.Context, query PayPalDailySummaryProviderQuery) (PayPalDailySummaryProviderPage, error) {
	if query.MaximumCurrencies != PayPalDailySummaryReadMaxCurrencies || query.MaximumRowsPerCurrency != PayPalDailySummaryReadMaxRowsPerCurrency ||
		query.MaximumActivities != PayPalDailySummaryReadMaxActivities || query.MaximumCellsPerRow != PayPalDailySummaryReadMaxCellsPerRow {
		return PayPalDailySummaryProviderPage{}, ErrPayPalDailySummaryReadQuery
	}
	from, err := parsePayPalDailySummaryDate(query.FromDate)
	if err != nil {
		return PayPalDailySummaryProviderPage{}, ErrPayPalDailySummaryReadQuery
	}
	to, err := parsePayPalDailySummaryDate(query.ToDate)
	if err != nil {
		return PayPalDailySummaryProviderPage{}, ErrPayPalDailySummaryReadQuery
	}
	fixtures := []struct {
		currency string
		activity []string
		rows     [][]string
	}{
		{currency: "USD", activity: []string{"PAYMENT", "REFUND"}, rows: [][]string{{"2026-11-03", "PAYMENT", "2", "125.00"}, {"2026-11-04", "REFUND", "1", "15.00"}}},
		{currency: "EUR", activity: []string{"PAYMENT"}, rows: [][]string{{"2026-11-03", "PAYMENT", "1", "80.00"}}},
	}
	page := PayPalDailySummaryProviderPage{Currencies: make([]string, 0, len(fixtures)), Summaries: make([]PayPalDailySummaryProviderSummary, 0, len(fixtures))}
	for _, fixture := range fixtures {
		rows := make([][]string, 0, len(fixture.rows))
		for _, row := range fixture.rows {
			date, parseErr := parsePayPalDailySummaryDate(row[0])
			if parseErr == nil && !date.Before(from) && !date.After(to) {
				rows = append(rows, append([]string(nil), row...))
			}
		}
		if len(rows) == 0 {
			continue
		}
		page.Currencies = append(page.Currencies, fixture.currency)
		page.Summaries = append(page.Summaries, PayPalDailySummaryProviderSummary{Activities: append([]string(nil), fixture.activity...), Data: rows})
	}
	return page, nil
}
