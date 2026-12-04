package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"time"
)

const (
	PayPalWebhookSubscriptionReadOperation = "paypal.webhooks.subscriptions.list.read"
	PayPalWebhookSubscriptionReadScope     = "https://uri.paypal.com/services/applications/webhooks"
	PayPalWebhookSubscriptionReadMaxRows   = 10
	PayPalWebhookSubscriptionReadMaxEvents = 20
	PayPalWebhookSubscriptionReadTimeout   = 5 * time.Second
)

var (
	ErrPayPalWebhookSubscriptionPermission = errors.New("PayPal webhook subscription permission is invalid")
	ErrPayPalWebhookSubscriptionProvider   = errors.New("PayPal webhook subscription provider is unavailable")
	ErrPayPalWebhookSubscriptionResult     = errors.New("PayPal webhook subscription result is invalid")
)

var (
	payPalWebhookSubscriptionIDPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	payPalWebhookSubscriptionEventPattern = regexp.MustCompile(`^[A-Z0-9]+(?:[._-][A-Z0-9]+)*$`)
)

type PayPalWebhookSubscriptionReadPermission struct {
	Operation                         string
	ExactOAuthScope                   string
	ReadOnly                          bool
	SyntheticReadConfirmed            bool
	AcknowledgeBroadWriteCapableScope bool
}

type PayPalWebhookSubscriptionProviderQuery struct {
	MaximumRows   int
	MaximumEvents int
}

// PayPalWebhookSubscriptionProviderWebhook is the raw provider-shaped record.
// IDs and callback URLs are treated as sensitive input and are never returned.
type PayPalWebhookSubscriptionProviderWebhook struct {
	ID         string
	URL        string
	EventTypes []string
}

type PayPalWebhookSubscriptionProviderPage struct {
	Webhooks []PayPalWebhookSubscriptionProviderWebhook
	HasMore  bool
}

// PayPalWebhookSubscriptionReadProvider is a read-only data port with no write
// methods. This slice injects only the offline synthetic implementation.
type PayPalWebhookSubscriptionReadProvider interface {
	ListWebhookSubscriptions(context.Context, PayPalWebhookSubscriptionProviderQuery) (PayPalWebhookSubscriptionProviderPage, error)
}

type retryablePayPalWebhookSubscriptionRead interface {
	ReadRetryable() bool
}

type PayPalWebhookSubscriptionPermissionReceipt struct {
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

type PayPalWebhookSubscription struct {
	SyntheticAlias      string   `json:"synthetic_alias"`
	CallbackConfigured  bool     `json:"callback_configured"`
	EventTypeNames      []string `json:"event_type_names"`
	AllEventsSubscribed bool     `json:"all_events_subscribed"`
}

type PayPalWebhookSubscriptionReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	Endpoint                  string    `json:"endpoint"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	WebhookCount              int       `json:"webhook_count"`
	SubscriptionCount         int       `json:"subscription_count"`
	MaximumRows               int       `json:"maximum_rows"`
	MaximumEventsPerWebhook   int       `json:"maximum_events_per_webhook"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalWebhookSubscriptionReadResult struct {
	SyntheticOnly bool                                       `json:"synthetic_only"`
	Permission    PayPalWebhookSubscriptionPermissionReceipt `json:"permission"`
	Webhooks      []PayPalWebhookSubscription                `json:"webhooks"`
	Receipt       PayPalWebhookSubscriptionReadReceipt       `json:"receipt"`
}

type PayPalWebhookSubscriptionReadService struct {
	provider PayPalWebhookSubscriptionReadProvider
	now      func() time.Time
}

func NewPayPalWebhookSubscriptionReadService(provider PayPalWebhookSubscriptionReadProvider) *PayPalWebhookSubscriptionReadService {
	return &PayPalWebhookSubscriptionReadService{provider: provider, now: func() time.Time { return time.Now().UTC() }}
}

// NewSyntheticPayPalWebhookSubscriptionReadService returns a deterministic
// offline fixture. It does not read configuration or contact PayPal.
func NewSyntheticPayPalWebhookSubscriptionReadService() *PayPalWebhookSubscriptionReadService {
	return NewPayPalWebhookSubscriptionReadService(syntheticPayPalWebhookSubscriptionReadProvider{})
}

func (service *PayPalWebhookSubscriptionReadService) Read(
	ctx context.Context,
	permission PayPalWebhookSubscriptionReadPermission,
) (PayPalWebhookSubscriptionReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalWebhookSubscriptionReadResult{}, ErrPayPalWebhookSubscriptionProvider
	}
	if permission.Operation != PayPalWebhookSubscriptionReadOperation || permission.ExactOAuthScope != PayPalWebhookSubscriptionReadScope ||
		!permission.ReadOnly || !permission.SyntheticReadConfirmed || !permission.AcknowledgeBroadWriteCapableScope {
		return PayPalWebhookSubscriptionReadResult{}, ErrPayPalWebhookSubscriptionPermission
	}
	readContext, cancel := context.WithTimeout(ctx, PayPalWebhookSubscriptionReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalWebhookSubscriptionReadResult{}, ErrPayPalWebhookSubscriptionProvider
	}
	page, attempts, err := service.readPage(readContext)
	if err != nil {
		return PayPalWebhookSubscriptionReadResult{}, err
	}
	webhooks, subscriptions, ok := redactPayPalWebhookSubscriptionPage(page)
	if !ok {
		return PayPalWebhookSubscriptionReadResult{}, ErrPayPalWebhookSubscriptionResult
	}
	resultBytes, err := json.Marshal(webhooks)
	if err != nil {
		return PayPalWebhookSubscriptionReadResult{}, ErrPayPalWebhookSubscriptionResult
	}
	now := service.now().UTC()
	queryDigest := payPalWebhookSubscriptionQueryDigest()
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	return PayPalWebhookSubscriptionReadResult{
		SyntheticOnly: true,
		Permission: PayPalWebhookSubscriptionPermissionReceipt{
			Operation:               PayPalWebhookSubscriptionReadOperation,
			Endpoint:                "GET /v1/notifications/webhooks",
			ExactOAuthScope:         PayPalWebhookSubscriptionReadScope,
			Access:                  "synthetic_read_only_only",
			ScopeCapability:         "broader_write_capable_scope",
			SyntheticReadConfirmed:  true,
			BroadScopeAcknowledged:  true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Webhooks: webhooks,
		Receipt:  newPayPalWebhookSubscriptionReadReceipt(queryDigest, resultSHA256, len(webhooks), subscriptions, attempts, now),
	}, nil
}

func (service *PayPalWebhookSubscriptionReadService) readPage(ctx context.Context) (PayPalWebhookSubscriptionProviderPage, int, error) {
	query := PayPalWebhookSubscriptionProviderQuery{
		MaximumRows:   PayPalWebhookSubscriptionReadMaxRows,
		MaximumEvents: PayPalWebhookSubscriptionReadMaxEvents,
	}
	for attempts := 1; attempts <= 2; attempts++ {
		page, err := service.provider.ListWebhookSubscriptions(ctx, query)
		if err == nil {
			return page, attempts, nil
		}
		var retryable retryablePayPalWebhookSubscriptionRead
		if attempts == 2 || ctx.Err() != nil || !errors.As(err, &retryable) || !retryable.ReadRetryable() {
			return PayPalWebhookSubscriptionProviderPage{}, attempts, ErrPayPalWebhookSubscriptionProvider
		}
	}
	return PayPalWebhookSubscriptionProviderPage{}, 2, ErrPayPalWebhookSubscriptionProvider
}

func redactPayPalWebhookSubscriptionPage(page PayPalWebhookSubscriptionProviderPage) ([]PayPalWebhookSubscription, int, bool) {
	if page.HasMore || len(page.Webhooks) > PayPalWebhookSubscriptionReadMaxRows {
		return nil, 0, false
	}
	result := make([]PayPalWebhookSubscription, 0, len(page.Webhooks))
	seenIDs := make(map[string]struct{}, len(page.Webhooks))
	totalSubscriptions := 0
	for index, raw := range page.Webhooks {
		if !payPalWebhookSubscriptionIDPattern.MatchString(raw.ID) || len(raw.URL) == 0 || len(raw.URL) > 2048 {
			return nil, 0, false
		}
		if _, exists := seenIDs[raw.ID]; exists {
			return nil, 0, false
		}
		seenIDs[raw.ID] = struct{}{}
		callbackURL, err := url.Parse(raw.URL)
		if err != nil || callbackURL.Scheme != "https" || callbackURL.Host == "" || callbackURL.User != nil || callbackURL.RawQuery != "" || callbackURL.Fragment != "" {
			return nil, 0, false
		}
		if len(raw.EventTypes) > PayPalWebhookSubscriptionReadMaxEvents {
			return nil, 0, false
		}
		allEvents := false
		eventTypes := make([]string, 0, len(raw.EventTypes))
		seenEvents := make(map[string]struct{}, len(raw.EventTypes))
		for _, eventType := range raw.EventTypes {
			if eventType == "*" {
				if len(raw.EventTypes) != 1 {
					return nil, 0, false
				}
				allEvents = true
				continue
			}
			if len(eventType) > 128 || !payPalWebhookSubscriptionEventPattern.MatchString(eventType) {
				return nil, 0, false
			}
			if _, exists := seenEvents[eventType]; exists {
				return nil, 0, false
			}
			seenEvents[eventType] = struct{}{}
			eventTypes = append(eventTypes, eventType)
		}
		totalSubscriptions += len(raw.EventTypes)
		result = append(result, PayPalWebhookSubscription{
			SyntheticAlias:      fmt.Sprintf("SYNTHETIC-WEBHOOK-%03d", index+1),
			CallbackConfigured:  true,
			EventTypeNames:      eventTypes,
			AllEventsSubscribed: allEvents,
		})
	}
	return result, totalSubscriptions, true
}

func payPalWebhookSubscriptionQueryDigest() string {
	canonical := fmt.Sprintf("bhg/paypal-webhook-subscription-query/v1\n%s\n%s\nmax-rows=%d\nmax-events=%d",
		PayPalWebhookSubscriptionReadOperation, PayPalWebhookSubscriptionReadScope,
		PayPalWebhookSubscriptionReadMaxRows, PayPalWebhookSubscriptionReadMaxEvents)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalWebhookSubscriptionReadReceipt(querySHA256, resultSHA256 string, webhookCount, subscriptionCount, attempts int, createdAt time.Time) PayPalWebhookSubscriptionReadReceipt {
	const endpoint = "GET /v1/notifications/webhooks"
	canonical := fmt.Sprintf("bhg/paypal-webhook-subscription-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%d\n%d\n%d\n%s",
		PayPalWebhookSubscriptionReadOperation, endpoint, PayPalWebhookSubscriptionReadScope,
		querySHA256, resultSHA256, webhookCount, subscriptionCount, attempts, createdAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalWebhookSubscriptionReadReceipt{
		ReceiptID:                 "pwsr_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalWebhookSubscriptionReadOperation,
		Endpoint:                  endpoint,
		ExactOAuthScope:           PayPalWebhookSubscriptionReadScope,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		WebhookCount:              webhookCount,
		SubscriptionCount:         subscriptionCount,
		MaximumRows:               PayPalWebhookSubscriptionReadMaxRows,
		MaximumEventsPerWebhook:   PayPalWebhookSubscriptionReadMaxEvents,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
	}
}

type syntheticPayPalWebhookSubscriptionReadProvider struct{}

func (syntheticPayPalWebhookSubscriptionReadProvider) ListWebhookSubscriptions(_ context.Context, query PayPalWebhookSubscriptionProviderQuery) (PayPalWebhookSubscriptionProviderPage, error) {
	if query.MaximumRows != PayPalWebhookSubscriptionReadMaxRows || query.MaximumEvents != PayPalWebhookSubscriptionReadMaxEvents {
		return PayPalWebhookSubscriptionProviderPage{}, ErrPayPalWebhookSubscriptionResult
	}
	return PayPalWebhookSubscriptionProviderPage{Webhooks: []PayPalWebhookSubscriptionProviderWebhook{
		{
			ID:         "SYNTHETIC-WH-001",
			URL:        "https://callback-one.invalid/private-synthetic-route",
			EventTypes: []string{"PAYMENT.CAPTURE.COMPLETED", "CUSTOMER.DISPUTE.CREATED", "INVOICING.INVOICE.PAID"},
		},
		{
			ID:         "SYNTHETIC-WH-002",
			URL:        "https://callback-two.invalid/another-private-route",
			EventTypes: []string{"*"},
		},
	}}, nil
}
