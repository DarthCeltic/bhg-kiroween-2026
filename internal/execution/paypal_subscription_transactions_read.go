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
	PayPalSubscriptionTransactionsReadOperation = "paypal.subscriptions.transactions.list.read"
	PayPalSubscriptionTransactionsReadEndpoint  = "GET /v1/billing/subscriptions/{id}/transactions"
	PayPalSubscriptionTransactionsReadScope     = "https://uri.paypal.com/services/subscriptions"
	PayPalSubscriptionTransactionsReadID        = "SYNTHETIC-SUBSCRIPTION-001"
	PayPalSubscriptionTransactionsReadStart     = "2026-10-01T00:00:00Z"
	PayPalSubscriptionTransactionsReadEnd       = "2026-11-01T00:00:00Z"
	PayPalSubscriptionTransactionsReadMaxRows   = 10
	PayPalSubscriptionTransactionsReadTimeout   = 5 * time.Second
)

const PayPalSubscriptionTransactionsReadScopeDescription = "Manage plan & subscription. PayPal documents this scope for plan/subscription management, including create, update, revise, suspend, cancel, activate, and capture operations; this local history read has no mutation transport."

var (
	ErrPayPalSubscriptionTransactionsReadPermission = errors.New("PayPal subscription-transaction permission is invalid")
	ErrPayPalSubscriptionTransactionsReadQuery      = errors.New("PayPal subscription-transaction query is invalid")
	ErrPayPalSubscriptionTransactionsReadProvider   = errors.New("PayPal subscription-transaction provider is unavailable")
	ErrPayPalSubscriptionTransactionsReadResult     = errors.New("PayPal subscription-transaction result is invalid")
)

var (
	payPalSubscriptionTransactionStatus = map[string]struct{}{
		"COMPLETED": {}, "DECLINED": {}, "PARTIALLY_REFUNDED": {}, "PENDING": {}, "REFUNDED": {}, "FAILED": {},
	}
	payPalSubscriptionTransactionMoney = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,8})\.[0-9]{2}$`)
)

type PayPalSubscriptionTransactionsReadPermission struct {
	Operation         string
	ExactOAuthScope   string
	ReadOnly          bool
	OwnerConfirmed    bool
	ScopeAcknowledged bool
}

type PayPalSubscriptionTransactionsReadQuery struct {
	SubscriptionID string
	StartTime      string
	EndTime        string
}

type PayPalSubscriptionTransactionsProviderQuery struct {
	SubscriptionID string
	StartTime      time.Time
	EndTime        time.Time
}

// PayPalSubscriptionTransactionRaw models the provider's transaction schema.
// Identity, payment references, free text and links are never projected.
type PayPalSubscriptionTransactionRaw struct {
	ID         string
	Status     string
	Amount     string
	Currency   string
	Time       time.Time
	PayerName  string
	PayerEmail string
	Links      []string
}

type paypalSubscriptionTransactionsReadProvider interface {
	ListSubscriptionTransactions(context.Context, PayPalSubscriptionTransactionsProviderQuery) ([]PayPalSubscriptionTransactionRaw, error)
}

type PayPalSubscriptionTransactionsPermissionReceipt struct {
	Operation               string `json:"operation"`
	ProviderOperation       string `json:"provider_operation"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	OperationAccess         string `json:"operation_access"`
	ScopeWriteCapable       bool   `json:"scope_write_capable"`
	ScopeDescription        string `json:"scope_description"`
	OwnerConfirmed          bool   `json:"owner_confirmed"`
	ScopeAcknowledged       bool   `json:"scope_acknowledged"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalSubscriptionTransactionRow struct {
	Ordinal  int       `json:"ordinal"`
	Status   string    `json:"status"`
	Amount   string    `json:"amount"`
	Currency string    `json:"currency"`
	Time     time.Time `json:"time"`
}

type PayPalSubscriptionTransactionsReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	ProviderOperation         string    `json:"provider_operation"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	SubscriptionID            string    `json:"subscription_id"`
	StartTime                 time.Time `json:"start_time"`
	EndTime                   time.Time `json:"end_time"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	ResultCount               int       `json:"result_count"`
	MaximumResults            int       `json:"maximum_results"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ScopeWriteCapable         bool      `json:"scope_write_capable"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalSubscriptionTransactionsReadResponse struct {
	State          string                                          `json:"state"`
	SyntheticOnly  bool                                            `json:"synthetic_only"`
	Disclosure     string                                          `json:"disclosure"`
	SubscriptionID string                                          `json:"subscription_id"`
	StartTime      time.Time                                       `json:"start_time"`
	EndTime        time.Time                                       `json:"end_time"`
	Permission     PayPalSubscriptionTransactionsPermissionReceipt `json:"permission"`
	Transactions   []PayPalSubscriptionTransactionRow              `json:"transactions"`
	Receipt        PayPalSubscriptionTransactionsReadReceipt       `json:"receipt"`
}

type PayPalSubscriptionTransactionsReadService struct {
	provider paypalSubscriptionTransactionsReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalSubscriptionTransactionsReadService returns a local
// deterministic fixture reader without provider credentials or transport.
func NewSyntheticPayPalSubscriptionTransactionsReadService() *PayPalSubscriptionTransactionsReadService {
	return &PayPalSubscriptionTransactionsReadService{
		provider: syntheticPayPalSubscriptionTransactionsReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalSubscriptionTransactionsReadService) List(
	ctx context.Context,
	query PayPalSubscriptionTransactionsReadQuery,
	permission PayPalSubscriptionTransactionsReadPermission,
) (PayPalSubscriptionTransactionsReadResponse, error) {
	if service == nil || service.provider == nil || service.now == nil || ctx == nil {
		return PayPalSubscriptionTransactionsReadResponse{}, ErrPayPalSubscriptionTransactionsReadProvider
	}
	if permission.Operation != PayPalSubscriptionTransactionsReadOperation ||
		permission.ExactOAuthScope != PayPalSubscriptionTransactionsReadScope || !permission.ReadOnly ||
		!permission.OwnerConfirmed || !permission.ScopeAcknowledged {
		return PayPalSubscriptionTransactionsReadResponse{}, ErrPayPalSubscriptionTransactionsReadPermission
	}
	providerQuery, err := normalizePayPalSubscriptionTransactionsReadQuery(query)
	if err != nil {
		return PayPalSubscriptionTransactionsReadResponse{}, err
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalSubscriptionTransactionsReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalSubscriptionTransactionsReadResponse{}, ErrPayPalSubscriptionTransactionsReadProvider
	}
	raw, err := service.provider.ListSubscriptionTransactions(readContext, providerQuery)
	if err != nil {
		return PayPalSubscriptionTransactionsReadResponse{}, ErrPayPalSubscriptionTransactionsReadProvider
	}
	if readContext.Err() != nil {
		return PayPalSubscriptionTransactionsReadResponse{}, ErrPayPalSubscriptionTransactionsReadProvider
	}
	rows, err := projectPayPalSubscriptionTransactions(raw, providerQuery)
	if err != nil {
		return PayPalSubscriptionTransactionsReadResponse{}, err
	}
	now := service.now().UTC()
	if now.IsZero() {
		return PayPalSubscriptionTransactionsReadResponse{}, ErrPayPalSubscriptionTransactionsReadProvider
	}
	resultBytes, err := json.Marshal(rows)
	if err != nil {
		return PayPalSubscriptionTransactionsReadResponse{}, ErrPayPalSubscriptionTransactionsReadResult
	}
	resultHash := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultHash[:])
	querySHA256 := payPalSubscriptionTransactionsQueryDigest(providerQuery)
	return PayPalSubscriptionTransactionsReadResponse{
		State: "synthetic_fixture", SyntheticOnly: true,
		Disclosure:     "Synthetic fixture only. This subscription-scoped transaction history is not a real merchant record or payment reconciliation result. Transaction IDs, payer identity/contact, payment references, free text, and provider links are omitted. No provider was contacted.",
		SubscriptionID: providerQuery.SubscriptionID, StartTime: providerQuery.StartTime, EndTime: providerQuery.EndTime,
		Permission: PayPalSubscriptionTransactionsPermissionReceipt{
			Operation: PayPalSubscriptionTransactionsReadOperation, ProviderOperation: PayPalSubscriptionTransactionsReadEndpoint,
			ExactOAuthScope: PayPalSubscriptionTransactionsReadScope, OperationAccess: "read_only", ScopeWriteCapable: true,
			ScopeDescription: PayPalSubscriptionTransactionsReadScopeDescription, OwnerConfirmed: true, ScopeAcknowledged: true,
			LocalExecution: "deterministic_synthetic_fake", ProviderPermissionState: "not_qualified",
		},
		Transactions: rows,
		Receipt:      newPayPalSubscriptionTransactionsReadReceipt(providerQuery, querySHA256, resultSHA256, len(rows), now),
	}, nil
}

func normalizePayPalSubscriptionTransactionsReadQuery(query PayPalSubscriptionTransactionsReadQuery) (PayPalSubscriptionTransactionsProviderQuery, error) {
	if query.SubscriptionID != PayPalSubscriptionTransactionsReadID || query.StartTime != PayPalSubscriptionTransactionsReadStart || query.EndTime != PayPalSubscriptionTransactionsReadEnd {
		return PayPalSubscriptionTransactionsProviderQuery{}, ErrPayPalSubscriptionTransactionsReadQuery
	}
	start, err := time.Parse(time.RFC3339, query.StartTime)
	if err != nil {
		return PayPalSubscriptionTransactionsProviderQuery{}, ErrPayPalSubscriptionTransactionsReadQuery
	}
	end, err := time.Parse(time.RFC3339, query.EndTime)
	if err != nil || !end.After(start) || end.Sub(start) > 31*24*time.Hour {
		return PayPalSubscriptionTransactionsProviderQuery{}, ErrPayPalSubscriptionTransactionsReadQuery
	}
	return PayPalSubscriptionTransactionsProviderQuery{SubscriptionID: query.SubscriptionID, StartTime: start.UTC(), EndTime: end.UTC()}, nil
}

func projectPayPalSubscriptionTransactions(raw []PayPalSubscriptionTransactionRaw, query PayPalSubscriptionTransactionsProviderQuery) ([]PayPalSubscriptionTransactionRow, error) {
	if len(raw) > PayPalSubscriptionTransactionsReadMaxRows {
		return nil, ErrPayPalSubscriptionTransactionsReadResult
	}
	rows := make([]PayPalSubscriptionTransactionRow, 0, len(raw))
	for index, transaction := range raw {
		if len(transaction.ID) < 3 || len(transaction.ID) > 50 {
			return nil, ErrPayPalSubscriptionTransactionsReadResult
		}
		if _, ok := payPalSubscriptionTransactionStatus[transaction.Status]; !ok {
			return nil, ErrPayPalSubscriptionTransactionsReadResult
		}
		if !payPalSubscriptionTransactionMoney.MatchString(transaction.Amount) || transaction.Currency != "USD" || transaction.Time.IsZero() {
			return nil, ErrPayPalSubscriptionTransactionsReadResult
		}
		if transaction.Time.Before(query.StartTime) || transaction.Time.After(query.EndTime) {
			return nil, ErrPayPalSubscriptionTransactionsReadResult
		}
		if len(transaction.PayerName) > 300 || len(transaction.PayerEmail) > 254 || len(transaction.Links) > 20 {
			return nil, ErrPayPalSubscriptionTransactionsReadResult
		}
		for _, link := range transaction.Links {
			if len(link) > 2048 {
				return nil, ErrPayPalSubscriptionTransactionsReadResult
			}
		}
		rows = append(rows, PayPalSubscriptionTransactionRow{
			Ordinal: index + 1, Status: transaction.Status, Amount: transaction.Amount,
			Currency: transaction.Currency, Time: transaction.Time.UTC(),
		})
	}
	return rows, nil
}

func payPalSubscriptionTransactionsQueryDigest(query PayPalSubscriptionTransactionsProviderQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-subscription-transactions/v1\n%s\n%s\n%s\n%s\n%s",
		PayPalSubscriptionTransactionsReadEndpoint, query.SubscriptionID,
		query.StartTime.UTC().Format(time.RFC3339), query.EndTime.UTC().Format(time.RFC3339),
		PayPalSubscriptionTransactionsReadScope)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalSubscriptionTransactionsReadReceipt(query PayPalSubscriptionTransactionsProviderQuery, querySHA256, resultSHA256 string, count int, now time.Time) PayPalSubscriptionTransactionsReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-subscription-transactions-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalSubscriptionTransactionsReadOperation, PayPalSubscriptionTransactionsReadEndpoint,
		PayPalSubscriptionTransactionsReadScope, query.SubscriptionID,
		querySHA256, resultSHA256+"\n"+now.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalSubscriptionTransactionsReadReceipt{
		ReceiptID: "ppstr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: now.UTC(),
		Operation: PayPalSubscriptionTransactionsReadOperation, ProviderOperation: PayPalSubscriptionTransactionsReadEndpoint,
		ExactOAuthScope: PayPalSubscriptionTransactionsReadScope, SubscriptionID: query.SubscriptionID,
		StartTime: query.StartTime.UTC(), EndTime: query.EndTime.UTC(), QuerySHA256: querySHA256, ResultSHA256: resultSHA256,
		ResultCount: count, MaximumResults: PayPalSubscriptionTransactionsReadMaxRows,
		Provider: "deterministic_synthetic_fake", SyntheticOnly: true, ReadOnly: true,
		ScopeWriteCapable: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalSubscriptionTransactionsReadProvider struct{}

func (syntheticPayPalSubscriptionTransactionsReadProvider) ListSubscriptionTransactions(
	ctx context.Context,
	query PayPalSubscriptionTransactionsProviderQuery,
) ([]PayPalSubscriptionTransactionRaw, error) {
	if ctx == nil || ctx.Err() != nil {
		return nil, ErrPayPalSubscriptionTransactionsReadProvider
	}
	if query.SubscriptionID != PayPalSubscriptionTransactionsReadID ||
		query.StartTime.Format(time.RFC3339) != PayPalSubscriptionTransactionsReadStart ||
		query.EndTime.Format(time.RFC3339) != PayPalSubscriptionTransactionsReadEnd {
		return nil, ErrPayPalSubscriptionTransactionsReadQuery
	}
	return []PayPalSubscriptionTransactionRaw{
		{ID: "SYNTHETIC-TRANSACTION-PRIVATE-01", Status: "COMPLETED", Amount: "29.00", Currency: "USD", Time: time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC), PayerName: "Private Synthetic Name", PayerEmail: "subscriber@example.test", Links: []string{"https://example.test/private-transaction"}},
		{ID: "SYNTHETIC-TRANSACTION-PRIVATE-02", Status: "FAILED", Amount: "29.00", Currency: "USD", Time: time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC), PayerName: "Private Synthetic Name", PayerEmail: "subscriber@example.test", Links: []string{"https://example.test/private-transaction"}},
		{ID: "SYNTHETIC-TRANSACTION-PRIVATE-03", Status: "PENDING", Amount: "29.00", Currency: "USD", Time: time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC), PayerName: "Private Synthetic Name", PayerEmail: "subscriber@example.test", Links: []string{"https://example.test/private-transaction"}},
	}, nil
}
