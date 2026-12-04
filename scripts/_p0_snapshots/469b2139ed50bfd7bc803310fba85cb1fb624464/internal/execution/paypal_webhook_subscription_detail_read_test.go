package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalWebhookSubscriptionDetailReadReturnsExactRedactedSyntheticResult(t *testing.T) {
	t.Parallel()

	provider := &recordingPayPalWebhookSubscriptionDetailReadProvider{raw: validPayPalWebhookSubscriptionDetailProviderWebhook()}
	service := &PayPalWebhookSubscriptionDetailReadService{
		provider: provider,
		now:      func() time.Time { return time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC) },
	}
	result, err := service.Show(context.Background(), validPayPalWebhookSubscriptionDetailReadQuery(), validPayPalWebhookSubscriptionDetailReadPermission())
	if err != nil {
		t.Fatalf("PayPalWebhookSubscriptionDetailReadService.Show(valid synthetic detail) error = %v, want nil", err)
	}
	if provider.calls != 1 || provider.query.WebhookID != PayPalWebhookSubscriptionDetailSyntheticID {
		t.Errorf("Show(query=%+v) provider calls/query = %d/%+v, want one fixed synthetic provider ID", validPayPalWebhookSubscriptionDetailReadQuery(), provider.calls, provider.query)
	}
	if !result.SyntheticOnly || result.Permission.Operation != PayPalWebhookSubscriptionDetailReadOperation ||
		result.Permission.Endpoint != PayPalWebhookSubscriptionDetailReadEndpoint ||
		result.Permission.ExactOAuthScope != PayPalWebhookSubscriptionDetailReadScope ||
		result.Permission.ScopeCapability != "broader_write_capable_scope" ||
		result.Permission.ProviderPermissionState != "not_qualified" ||
		!result.Permission.SyntheticReadConfirmed || !result.Permission.BroadScopeAcknowledged {
		t.Errorf("Show(...) permission = %+v, want exact synthetic read with broad scope disclosed and provider unqualified", result.Permission)
	}
	if result.Webhook.SyntheticAlias != PayPalWebhookSubscriptionDetailSyntheticAlias ||
		!result.Webhook.CallbackConfigured || result.Webhook.AllEventsSubscribed ||
		len(result.Webhook.EventTypeNames) != 3 {
		t.Errorf("Show(...).Webhook = %+v, want fixed alias, configured callback, and three bounded event names", result.Webhook)
	}
	if result.Receipt.Operation != PayPalWebhookSubscriptionDetailReadOperation ||
		result.Receipt.Endpoint != PayPalWebhookSubscriptionDetailReadEndpoint ||
		result.Receipt.ExactOAuthScope != PayPalWebhookSubscriptionDetailReadScope ||
		result.Receipt.SyntheticAlias != PayPalWebhookSubscriptionDetailSyntheticAlias ||
		result.Receipt.EventTypeCount != 3 || result.Receipt.MaximumEventTypes != PayPalWebhookSubscriptionReadMaxEvents ||
		result.Receipt.ProviderAttempts != 1 || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Errorf("Show(...).Receipt = %+v, want local bounded read-only receipt", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(result) error = %v, want nil", err)
	}
	for _, forbidden := range []string{
		PayPalWebhookSubscriptionDetailSyntheticID,
		"callback-one.invalid",
		"private-synthetic-route",
		"access_token",
		"links",
	} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("json.Marshal(result) contains sensitive field/value %q: %s", forbidden, encoded)
		}
	}
}

func TestPayPalWebhookSubscriptionDetailReadRejectsUnconfirmedOrMisboundRequests(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		query      PayPalWebhookSubscriptionDetailReadQuery
		permission PayPalWebhookSubscriptionDetailReadPermission
		want       error
	}{
		{
			name:  "wrong operation",
			query: validPayPalWebhookSubscriptionDetailReadQuery(),
			permission: PayPalWebhookSubscriptionDetailReadPermission{
				Operation: "paypal.webhooks.subscriptions.list.read", ExactOAuthScope: PayPalWebhookSubscriptionDetailReadScope,
				ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true,
			},
			want: ErrPayPalWebhookSubscriptionDetailPermission,
		},
		{
			name:  "wrong OAuth scope",
			query: validPayPalWebhookSubscriptionDetailReadQuery(),
			permission: PayPalWebhookSubscriptionDetailReadPermission{
				Operation: PayPalWebhookSubscriptionDetailReadOperation, ExactOAuthScope: "https://uri.paypal.com/services/reporting/search/read",
				ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true,
			},
			want: ErrPayPalWebhookSubscriptionDetailPermission,
		},
		{
			name:  "not read only",
			query: validPayPalWebhookSubscriptionDetailReadQuery(),
			permission: PayPalWebhookSubscriptionDetailReadPermission{
				Operation: PayPalWebhookSubscriptionDetailReadOperation, ExactOAuthScope: PayPalWebhookSubscriptionDetailReadScope,
				SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true,
			},
			want: ErrPayPalWebhookSubscriptionDetailPermission,
		},
		{
			name:  "synthetic read not confirmed",
			query: validPayPalWebhookSubscriptionDetailReadQuery(),
			permission: PayPalWebhookSubscriptionDetailReadPermission{
				Operation: PayPalWebhookSubscriptionDetailReadOperation, ExactOAuthScope: PayPalWebhookSubscriptionDetailReadScope,
				ReadOnly: true, AcknowledgeBroadWriteCapableScope: true,
			},
			want: ErrPayPalWebhookSubscriptionDetailPermission,
		},
		{
			name:  "broad scope not acknowledged",
			query: validPayPalWebhookSubscriptionDetailReadQuery(),
			permission: PayPalWebhookSubscriptionDetailReadPermission{
				Operation: PayPalWebhookSubscriptionDetailReadOperation, ExactOAuthScope: PayPalWebhookSubscriptionDetailReadScope,
				ReadOnly: true, SyntheticReadConfirmed: true,
			},
			want: ErrPayPalWebhookSubscriptionDetailPermission,
		},
		{
			name:       "wrong synthetic alias",
			query:      PayPalWebhookSubscriptionDetailReadQuery{SyntheticAlias: "SYNTHETIC-WEBHOOK-002"},
			permission: validPayPalWebhookSubscriptionDetailReadPermission(),
			want:       ErrPayPalWebhookSubscriptionDetailQuery,
		},
		{
			name:       "path injection",
			query:      PayPalWebhookSubscriptionDetailReadQuery{SyntheticAlias: "SYNTHETIC-WEBHOOK-001/delete"},
			permission: validPayPalWebhookSubscriptionDetailReadPermission(),
			want:       ErrPayPalWebhookSubscriptionDetailQuery,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			provider := &recordingPayPalWebhookSubscriptionDetailReadProvider{raw: validPayPalWebhookSubscriptionDetailProviderWebhook()}
			service := &PayPalWebhookSubscriptionDetailReadService{provider: provider, now: time.Now}
			_, err := service.Show(context.Background(), testCase.query, testCase.permission)
			if !errors.Is(err, testCase.want) {
				t.Errorf("PayPalWebhookSubscriptionDetailReadService.Show(query=%+v, permission=%+v) error = %v, want %v", testCase.query, testCase.permission, err, testCase.want)
			}
			if provider.calls != 0 {
				t.Errorf("Show(invalid query or permission) provider calls = %d, want 0", provider.calls)
			}
		})
	}
}

func TestPayPalWebhookSubscriptionDetailReadRejectsMalformedProviderData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*PayPalWebhookSubscriptionProviderWebhook)
	}{
		{name: "wrong provider ID", mutate: func(raw *PayPalWebhookSubscriptionProviderWebhook) { raw.ID = "SYNTHETIC-WH-002" }},
		{name: "unsafe callback scheme", mutate: func(raw *PayPalWebhookSubscriptionProviderWebhook) { raw.URL = "http://callback.invalid/path" }},
		{name: "callback query", mutate: func(raw *PayPalWebhookSubscriptionProviderWebhook) {
			raw.URL = "https://callback.invalid/path?token=private"
		}},
		{name: "invalid event type", mutate: func(raw *PayPalWebhookSubscriptionProviderWebhook) { raw.EventTypes[0] = "private free text" }},
		{name: "duplicate event type", mutate: func(raw *PayPalWebhookSubscriptionProviderWebhook) { raw.EventTypes[1] = raw.EventTypes[0] }},
		{name: "mixed wildcard", mutate: func(raw *PayPalWebhookSubscriptionProviderWebhook) {
			raw.EventTypes = []string{"*", "PAYMENT.CAPTURE.COMPLETED"}
		}},
		{name: "too many event types", mutate: func(raw *PayPalWebhookSubscriptionProviderWebhook) {
			raw.EventTypes = make([]string, PayPalWebhookSubscriptionReadMaxEvents+1)
			for index := range raw.EventTypes {
				raw.EventTypes[index] = "PAYMENT.CAPTURE.COMPLETED"
			}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			raw := validPayPalWebhookSubscriptionDetailProviderWebhook()
			testCase.mutate(&raw)
			service := &PayPalWebhookSubscriptionDetailReadService{
				provider: &recordingPayPalWebhookSubscriptionDetailReadProvider{raw: raw},
				now:      time.Now,
			}
			_, err := service.Show(context.Background(), validPayPalWebhookSubscriptionDetailReadQuery(), validPayPalWebhookSubscriptionDetailReadPermission())
			if !errors.Is(err, ErrPayPalWebhookSubscriptionDetailResult) {
				t.Errorf("PayPalWebhookSubscriptionDetailReadService.Show(malformed provider result %q) error = %v, want ErrPayPalWebhookSubscriptionDetailResult", testCase.name, err)
			}
		})
	}
}

func TestPayPalWebhookSubscriptionDetailReadHidesProviderErrorsAndHonorsCancellation(t *testing.T) {
	t.Parallel()

	t.Run("provider failure is generic", func(t *testing.T) {
		t.Parallel()
		provider := &recordingPayPalWebhookSubscriptionDetailReadProvider{err: errors.New("private callback secret")}
		service := &PayPalWebhookSubscriptionDetailReadService{provider: provider, now: time.Now}
		_, err := service.Show(context.Background(), validPayPalWebhookSubscriptionDetailReadQuery(), validPayPalWebhookSubscriptionDetailReadPermission())
		if !errors.Is(err, ErrPayPalWebhookSubscriptionDetailProvider) || strings.Contains(err.Error(), "private callback secret") {
			t.Errorf("Show(provider failure) error = %v, want generic ErrPayPalWebhookSubscriptionDetailProvider", err)
		}
	})

	t.Run("canceled context prevents provider access", func(t *testing.T) {
		t.Parallel()
		provider := &recordingPayPalWebhookSubscriptionDetailReadProvider{raw: validPayPalWebhookSubscriptionDetailProviderWebhook()}
		service := &PayPalWebhookSubscriptionDetailReadService{provider: provider, now: time.Now}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := service.Show(ctx, validPayPalWebhookSubscriptionDetailReadQuery(), validPayPalWebhookSubscriptionDetailReadPermission())
		if !errors.Is(err, ErrPayPalWebhookSubscriptionDetailProvider) {
			t.Errorf("Show(canceled context) error = %v, want ErrPayPalWebhookSubscriptionDetailProvider", err)
		}
		if provider.calls != 0 {
			t.Errorf("Show(canceled context) provider calls = %d, want 0", provider.calls)
		}
	})
}

func validPayPalWebhookSubscriptionDetailReadQuery() PayPalWebhookSubscriptionDetailReadQuery {
	return PayPalWebhookSubscriptionDetailReadQuery{SyntheticAlias: PayPalWebhookSubscriptionDetailSyntheticAlias}
}

func validPayPalWebhookSubscriptionDetailReadPermission() PayPalWebhookSubscriptionDetailReadPermission {
	return PayPalWebhookSubscriptionDetailReadPermission{
		Operation:                         PayPalWebhookSubscriptionDetailReadOperation,
		ExactOAuthScope:                   PayPalWebhookSubscriptionDetailReadScope,
		ReadOnly:                          true,
		SyntheticReadConfirmed:            true,
		AcknowledgeBroadWriteCapableScope: true,
	}
}

func validPayPalWebhookSubscriptionDetailProviderWebhook() PayPalWebhookSubscriptionProviderWebhook {
	return PayPalWebhookSubscriptionProviderWebhook{
		ID:         PayPalWebhookSubscriptionDetailSyntheticID,
		URL:        "https://callback-one.invalid/private-synthetic-route",
		EventTypes: []string{"PAYMENT.CAPTURE.COMPLETED", "CUSTOMER.DISPUTE.CREATED", "INVOICING.INVOICE.PAID"},
	}
}

type recordingPayPalWebhookSubscriptionDetailReadProvider struct {
	raw   PayPalWebhookSubscriptionProviderWebhook
	err   error
	query PayPalWebhookSubscriptionDetailProviderQuery
	calls int
}

func (provider *recordingPayPalWebhookSubscriptionDetailReadProvider) ShowWebhook(
	_ context.Context,
	query PayPalWebhookSubscriptionDetailProviderQuery,
) (PayPalWebhookSubscriptionProviderWebhook, error) {
	provider.calls++
	provider.query = query
	if provider.err != nil {
		return PayPalWebhookSubscriptionProviderWebhook{}, provider.err
	}
	raw := provider.raw
	raw.EventTypes = append([]string(nil), raw.EventTypes...)
	return raw, nil
}
