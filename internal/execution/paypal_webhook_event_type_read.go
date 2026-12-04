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
	PayPalWebhookEventTypeReadOperation   = "paypal.webhooks.event-types.list.read"
	PayPalWebhookEventTypeReadEndpoint    = "GET /v1/notifications/webhooks-event-types"
	PayPalWebhookEventTypeReadScopeStatus = "not_explicitly_declared_by_operation_schema"
	PayPalWebhookEventTypeReadMaxRows     = 50
	PayPalWebhookEventTypeReadTimeout     = 5 * time.Second
)

var (
	ErrPayPalWebhookEventTypePermission = errors.New("PayPal webhook event-type permission is invalid")
	ErrPayPalWebhookEventTypeProvider   = errors.New("PayPal webhook event-type provider is unavailable")
	ErrPayPalWebhookEventTypeResult     = errors.New("PayPal webhook event-type result is invalid")
)

var (
	payPalWebhookEventTypeNamePattern    = regexp.MustCompile(`^[A-Z0-9]+(?:[._-][A-Z0-9]+)*$`)
	payPalWebhookEventTypeVersionPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){0,4}$`)
)

type PayPalWebhookEventTypeReadPermission struct {
	Operation              string
	Endpoint               string
	ScopeDeclaration       string
	ReadOnly               bool
	SyntheticReadConfirmed bool
	AcknowledgeScopeGap    bool
}

type PayPalWebhookEventTypeProviderQuery struct {
	MaximumRows int
}

// PayPalWebhookEventTypeProviderRecord follows the provider's event_type
// record shape. Descriptions are untrusted free text and never leave execution.
type PayPalWebhookEventTypeProviderRecord struct {
	Name            string
	ResourceVersion string
	Description     string
}

type PayPalWebhookEventTypeProviderPage struct {
	EventTypes []PayPalWebhookEventTypeProviderRecord
	HasMore    bool
}

// PayPalWebhookEventTypeReadProvider is a read-only data port. This slice
// injects only an offline fixture provider.
type PayPalWebhookEventTypeReadProvider interface {
	ListAvailableWebhookEventTypes(context.Context, PayPalWebhookEventTypeProviderQuery) (PayPalWebhookEventTypeProviderPage, error)
}

type retryablePayPalWebhookEventTypeRead interface {
	ReadRetryable() bool
}

type PayPalWebhookEventTypePermissionReceipt struct {
	Operation               string `json:"operation"`
	Endpoint                string `json:"endpoint"`
	OAuthScopeDisclosure    string `json:"oauth_scope_disclosure"`
	Access                  string `json:"access"`
	SyntheticReadConfirmed  bool   `json:"synthetic_read_confirmed"`
	ScopeGapAcknowledged    bool   `json:"scope_gap_acknowledged"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalWebhookEventType struct {
	Name            string `json:"name"`
	ResourceVersion string `json:"resource_version"`
}

type PayPalWebhookEventTypeReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	Endpoint                  string    `json:"endpoint"`
	OAuthScopeDisclosure      string    `json:"oauth_scope_disclosure"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	EventTypeCount            int       `json:"event_type_count"`
	MaximumRows               int       `json:"maximum_rows"`
	ProviderAttempts          int       `json:"provider_attempts"`
	DescriptionsRedacted      bool      `json:"descriptions_redacted"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalWebhookEventTypeReadResult struct {
	SyntheticOnly bool                                    `json:"synthetic_only"`
	Permission    PayPalWebhookEventTypePermissionReceipt `json:"permission"`
	EventTypes    []PayPalWebhookEventType                `json:"event_types"`
	Receipt       PayPalWebhookEventTypeReadReceipt       `json:"receipt"`
}

type PayPalWebhookEventTypeReadService struct {
	provider PayPalWebhookEventTypeReadProvider
	now      func() time.Time
}

func NewPayPalWebhookEventTypeReadService(provider PayPalWebhookEventTypeReadProvider) *PayPalWebhookEventTypeReadService {
	return &PayPalWebhookEventTypeReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalWebhookEventTypeReadService returns an offline fixture.
// It does not read configuration or contact PayPal.
func NewSyntheticPayPalWebhookEventTypeReadService() *PayPalWebhookEventTypeReadService {
	return NewPayPalWebhookEventTypeReadService(syntheticPayPalWebhookEventTypeReadProvider{})
}

func (service *PayPalWebhookEventTypeReadService) Read(
	ctx context.Context,
	permission PayPalWebhookEventTypeReadPermission,
) (PayPalWebhookEventTypeReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalWebhookEventTypeReadResult{}, ErrPayPalWebhookEventTypeProvider
	}
	if permission.Operation != PayPalWebhookEventTypeReadOperation || permission.Endpoint != PayPalWebhookEventTypeReadEndpoint ||
		permission.ScopeDeclaration != PayPalWebhookEventTypeReadScopeStatus || !permission.ReadOnly ||
		!permission.SyntheticReadConfirmed || !permission.AcknowledgeScopeGap {
		return PayPalWebhookEventTypeReadResult{}, ErrPayPalWebhookEventTypePermission
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalWebhookEventTypeReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalWebhookEventTypeReadResult{}, ErrPayPalWebhookEventTypeProvider
	}
	page, attempts, err := service.readPage(readContext)
	if err != nil {
		return PayPalWebhookEventTypeReadResult{}, err
	}
	eventTypes, ok := redactPayPalWebhookEventTypePage(page)
	if !ok {
		return PayPalWebhookEventTypeReadResult{}, ErrPayPalWebhookEventTypeResult
	}
	resultBytes, err := json.Marshal(eventTypes)
	if err != nil {
		return PayPalWebhookEventTypeReadResult{}, ErrPayPalWebhookEventTypeResult
	}
	now := service.now().UTC()
	queryDigest := payPalWebhookEventTypeQueryDigest()
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	return PayPalWebhookEventTypeReadResult{
		SyntheticOnly: true,
		Permission: PayPalWebhookEventTypePermissionReceipt{
			Operation:               PayPalWebhookEventTypeReadOperation,
			Endpoint:                PayPalWebhookEventTypeReadEndpoint,
			OAuthScopeDisclosure:    PayPalWebhookEventTypeReadScopeStatus,
			Access:                  "synthetic_read_only_only",
			SyntheticReadConfirmed:  true,
			ScopeGapAcknowledged:    true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		EventTypes: eventTypes,
		Receipt:    newPayPalWebhookEventTypeReadReceipt(queryDigest, resultSHA256, len(eventTypes), attempts, now),
	}, nil
}

func (service *PayPalWebhookEventTypeReadService) readPage(ctx context.Context) (PayPalWebhookEventTypeProviderPage, int, error) {
	query := PayPalWebhookEventTypeProviderQuery{MaximumRows: PayPalWebhookEventTypeReadMaxRows}
	for attempts := 1; attempts <= 2; attempts++ {
		page, err := service.provider.ListAvailableWebhookEventTypes(ctx, query)
		if err == nil {
			return page, attempts, nil
		}
		var retryable retryablePayPalWebhookEventTypeRead
		if attempts == 2 || ctx.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalWebhookEventTypeProviderPage{}, attempts, ErrPayPalWebhookEventTypeProvider
		}
	}
	return PayPalWebhookEventTypeProviderPage{}, 2, ErrPayPalWebhookEventTypeProvider
}

func redactPayPalWebhookEventTypePage(page PayPalWebhookEventTypeProviderPage) ([]PayPalWebhookEventType, bool) {
	if page.HasMore || len(page.EventTypes) > PayPalWebhookEventTypeReadMaxRows {
		return nil, false
	}
	result := make([]PayPalWebhookEventType, 0, len(page.EventTypes))
	seen := make(map[string]struct{}, len(page.EventTypes))
	for _, raw := range page.EventTypes {
		if len(raw.Name) > 160 || !payPalWebhookEventTypeNamePattern.MatchString(raw.Name) ||
			len(raw.ResourceVersion) > 32 || !payPalWebhookEventTypeVersionPattern.MatchString(raw.ResourceVersion) ||
			len(raw.Description) > 2048 {
			return nil, false
		}
		key := raw.Name + "\x00" + raw.ResourceVersion
		if _, exists := seen[key]; exists {
			return nil, false
		}
		seen[key] = struct{}{}
		result = append(result, PayPalWebhookEventType{Name: raw.Name, ResourceVersion: raw.ResourceVersion})
	}
	return result, true
}

func payPalWebhookEventTypeQueryDigest() string {
	canonical := fmt.Sprintf("bhg/paypal-webhook-event-type-query/v1\n%s\n%s\n%s\nmax-rows=%d",
		PayPalWebhookEventTypeReadOperation, PayPalWebhookEventTypeReadEndpoint, PayPalWebhookEventTypeReadScopeStatus,
		PayPalWebhookEventTypeReadMaxRows)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalWebhookEventTypeReadReceipt(querySHA256, resultSHA256 string, eventTypeCount, attempts int, createdAt time.Time) PayPalWebhookEventTypeReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-webhook-event-type-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%d\n%d\n%s",
		PayPalWebhookEventTypeReadOperation, PayPalWebhookEventTypeReadEndpoint, PayPalWebhookEventTypeReadScopeStatus,
		querySHA256, resultSHA256, eventTypeCount, attempts, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalWebhookEventTypeReadReceipt{
		ReceiptID:                 "pwet_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalWebhookEventTypeReadOperation,
		Endpoint:                  PayPalWebhookEventTypeReadEndpoint,
		OAuthScopeDisclosure:      PayPalWebhookEventTypeReadScopeStatus,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		EventTypeCount:            eventTypeCount,
		MaximumRows:               PayPalWebhookEventTypeReadMaxRows,
		ProviderAttempts:          attempts,
		DescriptionsRedacted:      true,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
	}
}

type syntheticPayPalWebhookEventTypeReadProvider struct{}

func (syntheticPayPalWebhookEventTypeReadProvider) ListAvailableWebhookEventTypes(_ context.Context, query PayPalWebhookEventTypeProviderQuery) (PayPalWebhookEventTypeProviderPage, error) {
	if query.MaximumRows != PayPalWebhookEventTypeReadMaxRows {
		return PayPalWebhookEventTypeProviderPage{}, ErrPayPalWebhookEventTypeResult
	}
	return PayPalWebhookEventTypeProviderPage{EventTypes: []PayPalWebhookEventTypeProviderRecord{
		{Name: "PAYMENT.CAPTURE.COMPLETED", ResourceVersion: "2.0", Description: "synthetic internal fixture text, never display"},
		{Name: "CUSTOMER.DISPUTE.CREATED", ResourceVersion: "1.0", Description: "synthetic case notification fixture"},
		{Name: "BILLING.SUBSCRIPTION.ACTIVATED", ResourceVersion: "1.0", Description: "synthetic billing fixture text"},
		{Name: "CATALOG.PRODUCT.UPDATED", ResourceVersion: "1.0", Description: "synthetic catalog fixture text"},
		{Name: "INVOICING.INVOICE.PAID", ResourceVersion: "2.0", Description: "synthetic invoice event fixture"},
	}}, nil
}
