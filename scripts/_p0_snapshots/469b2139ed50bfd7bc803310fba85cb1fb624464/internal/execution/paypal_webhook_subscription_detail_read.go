package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	PayPalWebhookSubscriptionDetailReadOperation        = "paypal.webhooks.subscriptions.show.read"
	PayPalWebhookSubscriptionDetailReadEndpoint         = "GET /v1/notifications/webhooks/{webhook_id}"
	PayPalWebhookSubscriptionDetailReadScope            = "https://uri.paypal.com/services/applications/webhooks"
	PayPalWebhookSubscriptionDetailReadScopeDescription = "Access/update Webhooks; includes create, update, and delete"
	PayPalWebhookSubscriptionDetailReadTimeout          = 5 * time.Second
	PayPalWebhookSubscriptionDetailSyntheticAlias       = "SYNTHETIC-WEBHOOK-001"
	PayPalWebhookSubscriptionDetailSyntheticID          = "SYNTHETIC-WH-001"
)

var (
	ErrPayPalWebhookSubscriptionDetailPermission = errors.New("PayPal webhook detail permission is invalid")
	ErrPayPalWebhookSubscriptionDetailQuery      = errors.New("PayPal webhook detail query is invalid")
	ErrPayPalWebhookSubscriptionDetailNotFound   = errors.New("synthetic PayPal webhook was not found")
	ErrPayPalWebhookSubscriptionDetailProvider   = errors.New("PayPal webhook detail provider is unavailable")
	ErrPayPalWebhookSubscriptionDetailResult     = errors.New("PayPal webhook detail result is invalid")
)

type PayPalWebhookSubscriptionDetailReadPermission struct {
	Operation                         string
	ExactOAuthScope                   string
	ReadOnly                          bool
	SyntheticReadConfirmed            bool
	AcknowledgeBroadWriteCapableScope bool
}

type PayPalWebhookSubscriptionDetailReadQuery struct {
	SyntheticAlias string
}

type PayPalWebhookSubscriptionDetailProviderQuery struct {
	WebhookID string
}

type paypalWebhookSubscriptionDetailReadProvider interface {
	ShowWebhook(context.Context, PayPalWebhookSubscriptionDetailProviderQuery) (PayPalWebhookSubscriptionProviderWebhook, error)
}

type PayPalWebhookSubscriptionDetailPermissionReceipt struct {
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

type PayPalWebhookSubscriptionDetailReadReceipt struct {
	ReceiptID                 string    `json:"receipt_id"`
	ReceiptSHA256             string    `json:"receipt_sha256"`
	CreatedAt                 time.Time `json:"created_at"`
	Operation                 string    `json:"operation"`
	Endpoint                  string    `json:"endpoint"`
	ExactOAuthScope           string    `json:"exact_oauth_scope"`
	SyntheticAlias            string    `json:"synthetic_alias"`
	QuerySHA256               string    `json:"query_sha256"`
	ResultSHA256              string    `json:"result_sha256"`
	EventTypeCount            int       `json:"event_type_count"`
	MaximumEventTypes         int       `json:"maximum_event_types"`
	ProviderAttempts          int       `json:"provider_attempts"`
	Provider                  string    `json:"provider"`
	SyntheticOnly             bool      `json:"synthetic_only"`
	ReadOnly                  bool      `json:"read_only"`
	ExternalProviderContacted bool      `json:"external_provider_contacted"`
	ProviderWritesAttempted   bool      `json:"provider_writes_attempted"`
}

type PayPalWebhookSubscriptionDetailReadResult struct {
	SyntheticOnly bool                                             `json:"synthetic_only"`
	Permission    PayPalWebhookSubscriptionDetailPermissionReceipt `json:"permission"`
	Webhook       PayPalWebhookSubscription                        `json:"webhook"`
	Receipt       PayPalWebhookSubscriptionDetailReadReceipt       `json:"receipt"`
}

type PayPalWebhookSubscriptionDetailReadService struct {
	provider paypalWebhookSubscriptionDetailReadProvider
	now      func() time.Time
}

// NewSyntheticPayPalWebhookSubscriptionDetailReadService returns a fixed
// offline webhook fixture and never loads credentials or contacts PayPal.
func NewSyntheticPayPalWebhookSubscriptionDetailReadService() *PayPalWebhookSubscriptionDetailReadService {
	return &PayPalWebhookSubscriptionDetailReadService{
		provider: syntheticPayPalWebhookSubscriptionDetailReadProvider{},
		now:      func() time.Time { return time.Now().UTC() },
	}
}

func (service *PayPalWebhookSubscriptionDetailReadService) Show(
	ctx context.Context,
	query PayPalWebhookSubscriptionDetailReadQuery,
	permission PayPalWebhookSubscriptionDetailReadPermission,
) (PayPalWebhookSubscriptionDetailReadResult, error) {
	if service == nil || service.provider == nil || service.now == nil {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailProvider
	}
	if permission.Operation != PayPalWebhookSubscriptionDetailReadOperation ||
		permission.ExactOAuthScope != PayPalWebhookSubscriptionDetailReadScope ||
		!permission.ReadOnly || !permission.SyntheticReadConfirmed ||
		!permission.AcknowledgeBroadWriteCapableScope {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailPermission
	}
	if query.SyntheticAlias != PayPalWebhookSubscriptionDetailSyntheticAlias {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailQuery
	}

	now := service.now().UTC()
	readContext, cancel := context.WithTimeout(ctx, PayPalWebhookSubscriptionDetailReadTimeout)
	defer cancel()
	if readContext.Err() != nil {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailProvider
	}
	raw, err := service.provider.ShowWebhook(readContext, PayPalWebhookSubscriptionDetailProviderQuery{
		WebhookID: PayPalWebhookSubscriptionDetailSyntheticID,
	})
	if errors.Is(err, ErrPayPalWebhookSubscriptionDetailNotFound) {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailNotFound
	}
	if err != nil {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailProvider
	}
	if raw.ID != PayPalWebhookSubscriptionDetailSyntheticID {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailResult
	}
	webhooks, _, ok := redactPayPalWebhookSubscriptionPage(PayPalWebhookSubscriptionProviderPage{
		Webhooks: []PayPalWebhookSubscriptionProviderWebhook{raw},
	})
	if !ok || len(webhooks) != 1 || webhooks[0].SyntheticAlias != PayPalWebhookSubscriptionDetailSyntheticAlias {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailResult
	}
	resultBytes, err := json.Marshal(webhooks[0])
	if err != nil {
		return PayPalWebhookSubscriptionDetailReadResult{}, ErrPayPalWebhookSubscriptionDetailResult
	}
	resultDigest := sha256.Sum256(resultBytes)
	resultSHA256 := hex.EncodeToString(resultDigest[:])
	querySHA256 := payPalWebhookSubscriptionDetailQueryDigest(query.SyntheticAlias)
	receipt := newPayPalWebhookSubscriptionDetailReadReceipt(
		query.SyntheticAlias, querySHA256, resultSHA256, len(webhooks[0].EventTypeNames),
		1, now,
	)
	return PayPalWebhookSubscriptionDetailReadResult{
		SyntheticOnly: true,
		Permission: PayPalWebhookSubscriptionDetailPermissionReceipt{
			Operation:               PayPalWebhookSubscriptionDetailReadOperation,
			Endpoint:                PayPalWebhookSubscriptionDetailReadEndpoint,
			ExactOAuthScope:         PayPalWebhookSubscriptionDetailReadScope,
			Access:                  "synthetic_read_only_only",
			ScopeCapability:         "broader_write_capable_scope",
			SyntheticReadConfirmed:  true,
			BroadScopeAcknowledged:  true,
			LocalExecution:          "deterministic_synthetic_fake",
			ProviderPermissionState: "not_qualified",
		},
		Webhook: webhooks[0],
		Receipt: receipt,
	}, nil
}

func payPalWebhookSubscriptionDetailQueryDigest(alias string) string {
	canonical := fmt.Sprintf("bhg/paypal-webhook-subscription-detail-query/v1\n%s\n%s\n%s\n%s",
		PayPalWebhookSubscriptionDetailReadOperation,
		PayPalWebhookSubscriptionDetailReadEndpoint,
		PayPalWebhookSubscriptionDetailReadScope,
		alias,
	)
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func newPayPalWebhookSubscriptionDetailReadReceipt(
	alias string,
	querySHA256 string,
	resultSHA256 string,
	eventTypeCount int,
	attempts int,
	createdAt time.Time,
) PayPalWebhookSubscriptionDetailReadReceipt {
	canonical := fmt.Sprintf("bhg/paypal-webhook-subscription-detail-receipt/v1\n%s\n%s\n%s\n%s\n%s\n%s\n%d\n%d\n%s",
		PayPalWebhookSubscriptionDetailReadOperation,
		PayPalWebhookSubscriptionDetailReadEndpoint,
		PayPalWebhookSubscriptionDetailReadScope,
		alias,
		querySHA256,
		resultSHA256,
		eventTypeCount,
		attempts,
		createdAt.UTC().Format(time.RFC3339Nano),
	)
	digest := sha256.Sum256([]byte(canonical))
	encoded := hex.EncodeToString(digest[:])
	return PayPalWebhookSubscriptionDetailReadReceipt{
		ReceiptID:                 "pwsdr_" + encoded[:24],
		ReceiptSHA256:             encoded,
		CreatedAt:                 createdAt.UTC(),
		Operation:                 PayPalWebhookSubscriptionDetailReadOperation,
		Endpoint:                  PayPalWebhookSubscriptionDetailReadEndpoint,
		ExactOAuthScope:           PayPalWebhookSubscriptionDetailReadScope,
		SyntheticAlias:            alias,
		QuerySHA256:               querySHA256,
		ResultSHA256:              resultSHA256,
		EventTypeCount:            eventTypeCount,
		MaximumEventTypes:         PayPalWebhookSubscriptionReadMaxEvents,
		ProviderAttempts:          attempts,
		Provider:                  "deterministic_synthetic_fake",
		SyntheticOnly:             true,
		ReadOnly:                  true,
		ExternalProviderContacted: false,
		ProviderWritesAttempted:   false,
	}
}

type syntheticPayPalWebhookSubscriptionDetailReadProvider struct{}

func (syntheticPayPalWebhookSubscriptionDetailReadProvider) ShowWebhook(
	_ context.Context,
	query PayPalWebhookSubscriptionDetailProviderQuery,
) (PayPalWebhookSubscriptionProviderWebhook, error) {
	if query.WebhookID != PayPalWebhookSubscriptionDetailSyntheticID {
		return PayPalWebhookSubscriptionProviderWebhook{}, ErrPayPalWebhookSubscriptionDetailNotFound
	}
	return PayPalWebhookSubscriptionProviderWebhook{
		ID:         PayPalWebhookSubscriptionDetailSyntheticID,
		URL:        "https://callback-one.invalid/private-synthetic-route",
		EventTypes: []string{"PAYMENT.CAPTURE.COMPLETED", "CUSTOMER.DISPUTE.CREATED", "INVOICING.INVOICE.PAID"},
	}, nil
}
