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
	PayPalWebhookEventDetailReadOperation = "paypal.webhooks.events.detail.read"
	PayPalWebhookEventDetailReadEndpoint  = "GET /v1/notifications/webhooks-events/{event_id}"
	PayPalWebhookEventDetailReadScope     = "https://uri.paypal.com/services/applications/webhooks"
	PayPalWebhookEventDetailMaxPayload    = 64 * 1024
	PayPalWebhookEventDetailMaxSummary    = 512
	PayPalWebhookEventDetailMaxLinks      = 20
	PayPalWebhookEventDetailTimeout       = 5 * time.Second
)

var (
	ErrPayPalWebhookEventDetailPermission = errors.New("PayPal webhook event detail permission is invalid")
	ErrPayPalWebhookEventDetailQuery      = errors.New("PayPal webhook event detail query is invalid")
	ErrPayPalWebhookEventDetailProvider   = errors.New("PayPal webhook event detail provider is unavailable")
	ErrPayPalWebhookEventDetailResult     = errors.New("PayPal webhook event detail result is invalid")
)

var (
	payPalWebhookEventDetailAliasPattern   = regexp.MustCompile(`^SYNTHETIC-EVENT-00[1-3]$`)
	payPalWebhookEventDetailIDPattern      = regexp.MustCompile(`^[A-Za-z0-9]{1,50}$`)
	payPalWebhookEventDetailTimePattern    = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[1-2][0-9]|3[0-1])T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9]Z$`)
	payPalWebhookEventDetailNamePattern    = regexp.MustCompile(`^[A-Z0-9]+(?:[._-][A-Z0-9]+)*$`)
	payPalWebhookEventDetailVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
	payPalWebhookEventDetailResourceType   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

type PayPalWebhookEventDetailReadQuery struct {
	SyntheticAlias string
}

type PayPalWebhookEventDetailReadPermission struct {
	Operation                         string
	ExactOAuthScope                   string
	ReadOnly                          bool
	SyntheticReadConfirmed            bool
	AcknowledgeBroadWriteCapableScope bool
}

type PayPalWebhookEventDetailProviderRecord struct {
	ID              string
	CreateTime      string
	ResourceType    string
	EventType       string
	EventVersion    string
	ResourceVersion string
	Summary         string
	Resource        json.RawMessage
	Links           []PayPalWebhookEventProviderLink
}

// PayPalWebhookEventDetailReadProvider intentionally has only an event GET.
// It cannot resend, deliver, verify, or change a webhook event.
type PayPalWebhookEventDetailReadProvider interface {
	GetWebhookEvent(context.Context, string) (PayPalWebhookEventDetailProviderRecord, error)
}

type PayPalWebhookEventDetailPermissionReceipt struct {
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

type PayPalWebhookEventDetail struct {
	SyntheticAlias  string    `json:"synthetic_alias"`
	CreatedAt       time.Time `json:"created_at"`
	EventType       string    `json:"event_type"`
	ResourceType    string    `json:"resource_type"`
	EventVersion    string    `json:"event_version,omitempty"`
	ResourceVersion string    `json:"resource_version,omitempty"`
	ResourceSHA256  string    `json:"resource_sha256"`
	PayloadRedacted bool      `json:"payload_redacted"`
}

type PayPalWebhookEventDetailReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	Endpoint                  string    `json:"endpoint"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	SyntheticAlias            string    `json:"synthetic_alias"`
	ResultSHA256              string    `json:"result_sha256"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	PayloadRedacted           bool      `json:"payload_redacted"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalWebhookEventDetailReadResult struct {
	SyntheticOnly bool                                      `json:"synthetic_only"`
	Permission    PayPalWebhookEventDetailPermissionReceipt `json:"permission"`
	Event         PayPalWebhookEventDetail                  `json:"event"`
	Receipt       PayPalWebhookEventDetailReadReceipt       `json:"receipt"`
}

type PayPalWebhookEventDetailReadService struct {
	provider PayPalWebhookEventDetailReadProvider
	now      func() time.Time
}

func NewPayPalWebhookEventDetailReadService(provider PayPalWebhookEventDetailReadProvider) *PayPalWebhookEventDetailReadService {
	return &PayPalWebhookEventDetailReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalWebhookEventDetailReadService returns a deterministic
// offline fixture. It does not read credentials or contact PayPal.
func NewSyntheticPayPalWebhookEventDetailReadService() *PayPalWebhookEventDetailReadService {
	return NewPayPalWebhookEventDetailReadService(syntheticPayPalWebhookEventDetailProvider{})
}

func (service *PayPalWebhookEventDetailReadService) Read(
	ctx context.Context,
	query PayPalWebhookEventDetailReadQuery,
	permission PayPalWebhookEventDetailReadPermission,
) (PayPalWebhookEventDetailReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalWebhookEventDetailReadResult{}, ErrPayPalWebhookEventDetailProvider
	}
	if permission.Operation != PayPalWebhookEventDetailReadOperation || permission.ExactOAuthScope != PayPalWebhookEventDetailReadScope ||
		!permission.ReadOnly || !permission.SyntheticReadConfirmed || !permission.AcknowledgeBroadWriteCapableScope {
		return PayPalWebhookEventDetailReadResult{}, ErrPayPalWebhookEventDetailPermission
	}
	eventID, ok := syntheticPayPalWebhookEventDetailID(query.SyntheticAlias)
	if !ok {
		return PayPalWebhookEventDetailReadResult{}, ErrPayPalWebhookEventDetailQuery
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalWebhookEventDetailTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalWebhookEventDetailReadResult{}, ErrPayPalWebhookEventDetailProvider
	}
	record, err := service.provider.GetWebhookEvent(readContext, eventID)
	if err != nil {
		return PayPalWebhookEventDetailReadResult{}, ErrPayPalWebhookEventDetailProvider
	}
	event, ok := redactPayPalWebhookEventDetail(record, query.SyntheticAlias, eventID)
	if !ok {
		return PayPalWebhookEventDetailReadResult{}, ErrPayPalWebhookEventDetailResult
	}
	resultBytes, err := json.Marshal(event)
	if err != nil {
		return PayPalWebhookEventDetailReadResult{}, ErrPayPalWebhookEventDetailResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	now := service.now().UTC()
	return PayPalWebhookEventDetailReadResult{
		SyntheticOnly: true,
		Permission: PayPalWebhookEventDetailPermissionReceipt{
			Operation: PayPalWebhookEventDetailReadOperation, Endpoint: PayPalWebhookEventDetailReadEndpoint,
			ExactOAuthScope: PayPalWebhookEventDetailReadScope, Access: "synthetic_read_only_only",
			ScopeCapability: "broader_write_capable_scope", SyntheticReadConfirmed: true,
			BroadScopeAcknowledged: true, LocalExecution: "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Event:   event,
		Receipt: newPayPalWebhookEventDetailReadReceipt(query.SyntheticAlias, resultSHA256, now),
	}, nil
}

func syntheticPayPalWebhookEventDetailID(alias string) (string, bool) {
	if !payPalWebhookEventDetailAliasPattern.MatchString(alias) {
		return "", false
	}
	switch alias {
	case "SYNTHETIC-EVENT-001":
		return "SYNTHETICEVENT001", true
	case "SYNTHETIC-EVENT-002":
		return "SYNTHETICEVENT002", true
	case "SYNTHETIC-EVENT-003":
		return "SYNTHETICEVENT003", true
	default:
		return "", false
	}
}

func redactPayPalWebhookEventDetail(raw PayPalWebhookEventDetailProviderRecord, alias, expectedID string) (PayPalWebhookEventDetail, bool) {
	createdAt, err := parsePayPalWebhookEventDetailTime(raw.CreateTime)
	if !payPalWebhookEventDetailIDPattern.MatchString(raw.ID) || raw.ID != expectedID || err != nil ||
		!payPalWebhookEventDetailNamePattern.MatchString(raw.EventType) || !payPalWebhookEventDetailResourceType.MatchString(raw.ResourceType) ||
		!validPayPalWebhookEventDetailVersion(raw.EventVersion) || !validPayPalWebhookEventDetailVersion(raw.ResourceVersion) ||
		len(raw.Summary) > PayPalWebhookEventDetailMaxSummary || len(raw.Resource) == 0 || len(raw.Resource) > PayPalWebhookEventDetailMaxPayload ||
		len(raw.Links) > PayPalWebhookEventDetailMaxLinks || !json.Valid(raw.Resource) || !validPayPalWebhookEventDetailResource(raw.Resource) {
		return PayPalWebhookEventDetail{}, false
	}
	for _, link := range raw.Links {
		if len(link.Href) == 0 || len(link.Href) > 2048 || len(link.Rel) == 0 || len(link.Rel) > 128 || !allowedPayPalWebhookEventLinkMethod(link.Method) {
			return PayPalWebhookEventDetail{}, false
		}
	}
	resourceDigest := sha256.Sum256(raw.Resource)
	return PayPalWebhookEventDetail{
		SyntheticAlias: alias, CreatedAt: createdAt, EventType: raw.EventType,
		ResourceType: raw.ResourceType, EventVersion: raw.EventVersion,
		ResourceVersion: raw.ResourceVersion, ResourceSHA256: hex.EncodeToString(resourceDigest[:]),
		PayloadRedacted: true,
	}, true
}

func parsePayPalWebhookEventDetailTime(value string) (time.Time, error) {
	if !payPalWebhookEventDetailTimePattern.MatchString(value) {
		return time.Time{}, ErrPayPalWebhookEventDetailResult
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil || parsed.UTC().Format(time.RFC3339) != value {
		return time.Time{}, ErrPayPalWebhookEventDetailResult
	}
	return parsed.UTC(), nil
}

func validPayPalWebhookEventDetailVersion(value string) bool {
	return value == "" || payPalWebhookEventDetailVersionPattern.MatchString(value)
}

func validPayPalWebhookEventDetailResource(value json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(value, &fields); err != nil || fields == nil || len(fields) > 64 {
		return false
	}
	for _, field := range fields {
		if len(field) > PayPalWebhookEventDetailMaxPayload || !json.Valid(field) {
			return false
		}
	}
	return true
}

func newPayPalWebhookEventDetailReadReceipt(alias, resultSHA256 string, createdAt time.Time) PayPalWebhookEventDetailReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-webhook-event-detail-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s",
		PayPalWebhookEventDetailReadOperation, PayPalWebhookEventDetailReadEndpoint,
		PayPalWebhookEventDetailReadScope, alias, resultSHA256, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalWebhookEventDetailReadReceipt{
		ReceiptID: "pwedr_" + encoded[:24], ReceiptSHA256: encoded, CreatedAt: createdAt.UTC(),
		Operation: PayPalWebhookEventDetailReadOperation, Endpoint: PayPalWebhookEventDetailReadEndpoint,
		ExactOAuthScope: PayPalWebhookEventDetailReadScope, SyntheticAlias: alias, ResultSHA256: resultSHA256,
		ProviderAttempts: 1, Provider: "deterministic_synthetic_fake", PayloadRedacted: true,
		SyntheticOnly: true, ReadOnly: true, ExternalProviderContacted: false, ProviderWritesAttempted: false,
	}
}

type syntheticPayPalWebhookEventDetailProvider struct{}

func (syntheticPayPalWebhookEventDetailProvider) GetWebhookEvent(_ context.Context, eventID string) (PayPalWebhookEventDetailProviderRecord, error) {
	switch eventID {
	case "SYNTHETICEVENT001":
		return PayPalWebhookEventDetailProviderRecord{
			ID: eventID, CreateTime: "2026-11-03T10:15:00Z", ResourceType: "capture",
			EventType: "PAYMENT.CAPTURE.COMPLETED", EventVersion: "1.0", ResourceVersion: "2.0",
			Summary:  "Synthetic fixture summary; do not treat as delivery evidence.",
			Resource: json.RawMessage(`{"id":"SYNTHETIC-CAPTURE-001","amount":{"value":"125.00","currency_code":"USD"},"note":"synthetic fixture only"}`),
			Links:    []PayPalWebhookEventProviderLink{{Href: "https://paypal-provider.invalid/synthetic/event", Rel: "self", Method: "GET"}},
		}, nil
	case "SYNTHETICEVENT002":
		return PayPalWebhookEventDetailProviderRecord{
			ID: eventID, CreateTime: "2026-11-03T14:45:00Z", ResourceType: "dispute",
			EventType: "CUSTOMER.DISPUTE.CREATED", EventVersion: "1.0", ResourceVersion: "1.0",
			Summary:  "Synthetic case fixture summary.",
			Resource: json.RawMessage(`{"id":"SYNTHETIC-DISPUTE-002","case":"synthetic only"}`),
			Links:    []PayPalWebhookEventProviderLink{},
		}, nil
	case "SYNTHETICEVENT003":
		return PayPalWebhookEventDetailProviderRecord{
			ID: eventID, CreateTime: "2026-11-04T08:30:00Z", ResourceType: "invoice",
			EventType: "INVOICING.INVOICE.PAID", EventVersion: "1.0", ResourceVersion: "2.0",
			Summary:  "Synthetic invoice fixture summary.",
			Resource: json.RawMessage(`{"id":"SYNTHETIC-INVOICE-003","amount":"80.00","currency":"USD"}`),
			Links:    []PayPalWebhookEventProviderLink{},
		}, nil
	default:
		return PayPalWebhookEventDetailProviderRecord{}, ErrPayPalWebhookEventDetailQuery
	}
}
