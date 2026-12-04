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
	PayPalWebhookEventReadOperation  = "paypal.webhooks.events.list.read"
	PayPalWebhookEventReadEndpoint   = "GET /v1/notifications/webhooks-events"
	PayPalWebhookEventReadScope      = "https://uri.paypal.com/services/applications/webhooks"
	PayPalWebhookEventReadMaxDays    = 7
	PayPalWebhookEventReadPageSize   = 10
	PayPalWebhookEventReadMaxPayload = 64 * 1024
	PayPalWebhookEventReadTimeout    = 5 * time.Second
)

var (
	ErrPayPalWebhookEventPermission = errors.New("PayPal webhook event permission is invalid")
	ErrPayPalWebhookEventQuery      = errors.New("PayPal webhook event query is invalid")
	ErrPayPalWebhookEventProvider   = errors.New("PayPal webhook event provider is unavailable")
	ErrPayPalWebhookEventResult     = errors.New("PayPal webhook event result is invalid")
)

var (
	payPalWebhookEventIDPattern       = regexp.MustCompile(`^[A-Za-z0-9]{1,50}$`)
	payPalWebhookEventDateTimePattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[1-2][0-9]|3[0-1])T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9]Z$`)
	payPalWebhookEventNamePattern     = regexp.MustCompile(`^[A-Z0-9]+(?:[._-][A-Z0-9]+)*$`)
	payPalWebhookResourceTypePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

type PayPalWebhookEventReadQuery struct {
	StartTime string
	EndTime   string
}

type PayPalWebhookEventReadPermission struct {
	Operation                         string
	ExactOAuthScope                   string
	ReadOnly                          bool
	SyntheticReadConfirmed            bool
	AcknowledgeBroadWriteCapableScope bool
}

type PayPalWebhookEventProviderQuery struct {
	StartTime string
	EndTime   string
	PageSize  int
}

// PayPalWebhookEventProviderRecord follows the published event shape. Summary,
// resource payload, IDs, and HATEOAS links are sensitive and never returned.
type PayPalWebhookEventProviderRecord struct {
	ID           string
	CreateTime   string
	ResourceType string
	EventType    string
	Summary      string
	Resource     json.RawMessage
	Links        []PayPalWebhookEventProviderLink
}

type PayPalWebhookEventProviderLink struct {
	Href   string
	Rel    string
	Method string
}

type PayPalWebhookEventProviderPage struct {
	Events  []PayPalWebhookEventProviderRecord
	Count   int
	HasMore bool
}

// PayPalWebhookEventReadProvider is a read-only data port with no resend,
// delivery, or signature-verification methods.
type PayPalWebhookEventReadProvider interface {
	ListWebhookEvents(context.Context, PayPalWebhookEventProviderQuery) (PayPalWebhookEventProviderPage, error)
}

type retryablePayPalWebhookEventRead interface {
	ReadRetryable() bool
}

type PayPalWebhookEventPermissionReceipt struct {
	Operation               string `json:"operation"`
	Endpoint                string `json:"endpoint"`
	ExactOAuthScope         string `json:"exact_oauth_scope"`
	Access                  string `json:"access"`
	ScopeCapability         string `json:"scope_capability"`
	SyntheticReadConfirmed  bool   `json:"synthetic_read_confirmed"`
	BroadScopeAcknowledged  bool   `json:"broad_scope_acknowledged"`
	LocalExecution          string `json:"local_execution"`
	ProviderPermissionState string `json:"provider_permission_state"`
}

type PayPalWebhookEventSummary struct {
	SyntheticAlias  string    `json:"synthetic_alias"`
	CreatedAt       time.Time `json:"created_at"`
	EventType       string    `json:"event_type"`
	ResourceType    string    `json:"resource_type"`
	PayloadRedacted bool      `json:"payload_redacted"`
}

type PayPalWebhookEventReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	Endpoint                  string    `json:"endpoint"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	StartTime                 string    `json:"start_time"`
	EndTime                   string    `json:"end_time"`
	EventCount                int       `json:"event_count"`
	PageSize                  int       `json:"page_size"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	PayloadsRedacted          bool      `json:"payloads_redacted"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalWebhookEventReadResult struct {
	SyntheticOnly bool                                `json:"synthetic_only"`
	StartTime     string                              `json:"start_time"`
	EndTime       string                              `json:"end_time"`
	Permission    PayPalWebhookEventPermissionReceipt `json:"permission"`
	Events        []PayPalWebhookEventSummary         `json:"events"`
	Receipt       PayPalWebhookEventReadReceipt       `json:"receipt"`
}

type PayPalWebhookEventReadService struct {
	provider PayPalWebhookEventReadProvider
	now      func() time.Time
}

func NewPayPalWebhookEventReadService(provider PayPalWebhookEventReadProvider) *PayPalWebhookEventReadService {
	return &PayPalWebhookEventReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalWebhookEventReadService returns an offline fixture. It
// does not read credentials or contact PayPal.
func NewSyntheticPayPalWebhookEventReadService() *PayPalWebhookEventReadService {
	return NewPayPalWebhookEventReadService(syntheticPayPalWebhookEventReadProvider{})
}

func (service *PayPalWebhookEventReadService) Read(
	ctx context.Context,
	query PayPalWebhookEventReadQuery,
	permission PayPalWebhookEventReadPermission,
) (PayPalWebhookEventReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalWebhookEventReadResult{}, ErrPayPalWebhookEventProvider
	}
	if permission.Operation != PayPalWebhookEventReadOperation || permission.ExactOAuthScope != PayPalWebhookEventReadScope ||
		!permission.ReadOnly || !permission.SyntheticReadConfirmed || !permission.AcknowledgeBroadWriteCapableScope {
		return PayPalWebhookEventReadResult{}, ErrPayPalWebhookEventPermission
	}
	normalized, start, end, err := normalizePayPalWebhookEventReadQuery(query)
	if err != nil {
		return PayPalWebhookEventReadResult{}, err
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalWebhookEventReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalWebhookEventReadResult{}, ErrPayPalWebhookEventProvider
	}
	page, attempts, err := service.readPage(readContext, normalized)
	if err != nil {
		return PayPalWebhookEventReadResult{}, err
	}
	events, ok := redactPayPalWebhookEventPage(page, start, end)
	if !ok {
		return PayPalWebhookEventReadResult{}, ErrPayPalWebhookEventResult
	}
	resultBytes, err := json.Marshal(events)
	if err != nil {
		return PayPalWebhookEventReadResult{}, ErrPayPalWebhookEventResult
	}
	now := service.now().UTC()
	queryDigest := payPalWebhookEventQueryDigest(normalized)
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	return PayPalWebhookEventReadResult{
		SyntheticOnly: true,
		StartTime:     normalized.StartTime,
		EndTime:       normalized.EndTime,
		Permission: PayPalWebhookEventPermissionReceipt{
			Operation:               PayPalWebhookEventReadOperation,
			Endpoint:                PayPalWebhookEventReadEndpoint,
			ExactOAuthScope:         PayPalWebhookEventReadScope,
			Access:                  "synthetic_read_only_only",
			ScopeCapability:         "broader_write_capable_scope",
			SyntheticReadConfirmed:  true,
			BroadScopeAcknowledged:  true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Events:  events,
		Receipt: newPayPalWebhookEventReadReceipt(queryDigest, resultSHA256, normalized.StartTime, normalized.EndTime, len(events), attempts, now),
	}, nil
}

func normalizePayPalWebhookEventReadQuery(query PayPalWebhookEventReadQuery) (PayPalWebhookEventReadQuery, time.Time, time.Time, error) {
	start, err := parsePayPalWebhookEventDateTime(query.StartTime)
	if err != nil {
		return PayPalWebhookEventReadQuery{}, time.Time{}, time.Time{}, ErrPayPalWebhookEventQuery
	}
	end, err := parsePayPalWebhookEventDateTime(query.EndTime)
	if err != nil || end.Before(start) || end.Sub(start) > PayPalWebhookEventReadMaxDays*24*time.Hour {
		return PayPalWebhookEventReadQuery{}, time.Time{}, time.Time{}, ErrPayPalWebhookEventQuery
	}
	return PayPalWebhookEventReadQuery{StartTime: start.Format(time.RFC3339), EndTime: end.Format(time.RFC3339)}, start, end, nil
}

func parsePayPalWebhookEventDateTime(value string) (time.Time, error) {
	if !payPalWebhookEventDateTimePattern.MatchString(value) {
		return time.Time{}, ErrPayPalWebhookEventQuery
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil || parsed.UTC().Format(time.RFC3339) != value {
		return time.Time{}, ErrPayPalWebhookEventQuery
	}
	return parsed.UTC(), nil
}

func (service *PayPalWebhookEventReadService) readPage(ctx context.Context, query PayPalWebhookEventReadQuery) (PayPalWebhookEventProviderPage, int, error) {
	providerQuery := PayPalWebhookEventProviderQuery{StartTime: query.StartTime, EndTime: query.EndTime, PageSize: PayPalWebhookEventReadPageSize}
	for attempts := 1; attempts <= 2; attempts++ {
		page, err := service.provider.ListWebhookEvents(ctx, providerQuery)
		if err == nil {
			return page, attempts, nil
		}
		var retryable retryablePayPalWebhookEventRead
		if attempts == 2 || ctx.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalWebhookEventProviderPage{}, attempts, ErrPayPalWebhookEventProvider
		}
	}
	return PayPalWebhookEventProviderPage{}, 2, ErrPayPalWebhookEventProvider
}

func redactPayPalWebhookEventPage(page PayPalWebhookEventProviderPage, start, end time.Time) ([]PayPalWebhookEventSummary, bool) {
	if page.HasMore || page.Count != len(page.Events) || len(page.Events) > PayPalWebhookEventReadPageSize {
		return nil, false
	}
	result := make([]PayPalWebhookEventSummary, 0, len(page.Events))
	seenIDs := make(map[string]struct{}, len(page.Events))
	for index, raw := range page.Events {
		createdAt, err := parsePayPalWebhookEventDateTime(raw.CreateTime)
		if !payPalWebhookEventIDPattern.MatchString(raw.ID) || err != nil || createdAt.Before(start) || createdAt.After(end) ||
			!payPalWebhookEventNamePattern.MatchString(raw.EventType) || !payPalWebhookResourceTypePattern.MatchString(raw.ResourceType) ||
			len(raw.Summary) > 512 || len(raw.Resource) > PayPalWebhookEventReadMaxPayload || len(raw.Links) > 20 {
			return nil, false
		}
		for _, link := range raw.Links {
			if len(link.Href) > 2048 || len(link.Rel) == 0 || len(link.Rel) > 128 || !allowedPayPalWebhookEventLinkMethod(link.Method) {
				return nil, false
			}
		}
		if _, exists := seenIDs[raw.ID]; exists {
			return nil, false
		}
		seenIDs[raw.ID] = struct{}{}
		if len(raw.Resource) > 0 && !json.Valid(raw.Resource) {
			return nil, false
		}
		result = append(result, PayPalWebhookEventSummary{
			SyntheticAlias:  fmt.Sprintf("SYNTHETIC-EVENT-%03d", index+1),
			CreatedAt:       createdAt,
			EventType:       raw.EventType,
			ResourceType:    raw.ResourceType,
			PayloadRedacted: true,
		})
	}
	return result, true
}

func allowedPayPalWebhookEventLinkMethod(method string) bool {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

func payPalWebhookEventQueryDigest(query PayPalWebhookEventReadQuery) string {
	canonical := fmt.Sprintf("bhg/paypal-webhook-event-query/v1\n%s\n%s\n%s\n%s\n%s\npage-size=%d",
		PayPalWebhookEventReadOperation, PayPalWebhookEventReadEndpoint, PayPalWebhookEventReadScope,
		query.StartTime, query.EndTime, PayPalWebhookEventReadPageSize)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalWebhookEventReadReceipt(querySHA256, resultSHA256, startTime, endTime string, eventCount, attempts int, createdAt time.Time) PayPalWebhookEventReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-webhook-event-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n%d\n%d\n%s",
		PayPalWebhookEventReadOperation, PayPalWebhookEventReadEndpoint, PayPalWebhookEventReadScope,
		querySHA256, resultSHA256, startTime, endTime, eventCount, attempts, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalWebhookEventReadReceipt{
		ReceiptID:                 "pwer_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalWebhookEventReadOperation,
		Endpoint:                  PayPalWebhookEventReadEndpoint,
		ExactOAuthScope:           PayPalWebhookEventReadScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		StartTime:                 startTime,
		EndTime:                   endTime,
		EventCount:                eventCount,
		PageSize:                  PayPalWebhookEventReadPageSize,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		PayloadsRedacted:          true,
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
	}
}

type syntheticPayPalWebhookEventReadProvider struct{}

func (syntheticPayPalWebhookEventReadProvider) ListWebhookEvents(_ context.Context, query PayPalWebhookEventProviderQuery) (PayPalWebhookEventProviderPage, error) {
	if query.PageSize != PayPalWebhookEventReadPageSize {
		return PayPalWebhookEventProviderPage{}, ErrPayPalWebhookEventQuery
	}
	start, err := parsePayPalWebhookEventDateTime(query.StartTime)
	if err != nil {
		return PayPalWebhookEventProviderPage{}, ErrPayPalWebhookEventQuery
	}
	end, err := parsePayPalWebhookEventDateTime(query.EndTime)
	if err != nil {
		return PayPalWebhookEventProviderPage{}, ErrPayPalWebhookEventQuery
	}
	fixtures := []PayPalWebhookEventProviderRecord{
		{ID: "SYNTHETICEVENT001", CreateTime: "2026-11-03T10:15:00Z", ResourceType: "capture", EventType: "PAYMENT.CAPTURE.COMPLETED", Summary: "Synthetic capture for case SYNTHETIC-ALPHA", Resource: json.RawMessage(`{"id":"SYNTHETIC-CAPTURE-001","email":"fixture@example.invalid","value":"125.00","currency_code":"USD"}`), Links: []PayPalWebhookEventProviderLink{{Href: "https://paypal-provider.invalid/synthetic/action", Rel: "self", Method: "GET"}}},
		{ID: "SYNTHETICEVENT002", CreateTime: "2026-11-03T14:45:00Z", ResourceType: "dispute", EventType: "CUSTOMER.DISPUTE.CREATED", Summary: "Synthetic dispute about an owner-entered transaction", Resource: json.RawMessage(`{"id":"SYNTHETIC-DISPUTE-002","customer_name":"Synthetic Customer","summary":"Synthetic dispute fixture details"}`)},
		{ID: "SYNTHETICEVENT003", CreateTime: "2026-11-04T08:30:00Z", ResourceType: "invoice", EventType: "INVOICING.INVOICE.PAID", Summary: "Synthetic invoice paid notification", Resource: json.RawMessage(`{"id":"SYNTHETIC-INVOICE-003","amount":"80.00","currency":"USD"}`)},
	}
	selected := make([]PayPalWebhookEventProviderRecord, 0, len(fixtures))
	for _, fixture := range fixtures {
		createdAt, parseErr := parsePayPalWebhookEventDateTime(fixture.CreateTime)
		if parseErr == nil && !createdAt.Before(start) && !createdAt.After(end) {
			selected = append(selected, fixture)
		}
	}
	if len(selected) > query.PageSize {
		return PayPalWebhookEventProviderPage{}, ErrPayPalWebhookEventResult
	}
	return PayPalWebhookEventProviderPage{Events: selected, Count: len(selected)}, nil
}
