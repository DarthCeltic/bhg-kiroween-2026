package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalWebhookSubscriptionReadReturnsRedactedSyntheticInventory(t *testing.T) {
	service := NewSyntheticPayPalWebhookSubscriptionReadService()
	service.now = func() time.Time { return time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), validPayPalWebhookSubscriptionReadPermission())
	if err != nil {
		t.Fatalf("Read(synthetic webhook inventory) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || len(result.Webhooks) != 2 {
		t.Fatalf("webhook inventory = %+v, want two synthetic rows", result)
	}
	if result.Permission.Operation != PayPalWebhookSubscriptionReadOperation ||
		result.Permission.Endpoint != "GET /v1/notifications/webhooks" ||
		result.Permission.ExactOAuthScope != PayPalWebhookSubscriptionReadScope ||
		result.Permission.Access != "synthetic_read_only_only" ||
		result.Permission.ScopeCapability != "broader_write_capable_scope" ||
		!result.Permission.SyntheticReadConfirmed || !result.Permission.BroadScopeAcknowledged ||
		result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("permission disclosure = %+v, want exact operation with broad scope and unqualified provider state", result.Permission)
	}
	if result.Webhooks[0].SyntheticAlias != "SYNTHETIC-WEBHOOK-001" || !result.Webhooks[0].CallbackConfigured ||
		len(result.Webhooks[0].EventTypeNames) != 3 || result.Webhooks[0].AllEventsSubscribed {
		t.Fatalf("first synthetic webhook = %+v, want alias and bounded event names", result.Webhooks[0])
	}
	if result.Webhooks[1].SyntheticAlias != "SYNTHETIC-WEBHOOK-002" || !result.Webhooks[1].AllEventsSubscribed || len(result.Webhooks[1].EventTypeNames) != 0 {
		t.Fatalf("wildcard webhook = %+v, want an all-events flag without raw wildcard", result.Webhooks[1])
	}
	if result.Receipt.Operation != PayPalWebhookSubscriptionReadOperation || result.Receipt.Endpoint != "GET /v1/notifications/webhooks" ||
		result.Receipt.ExactOAuthScope != PayPalWebhookSubscriptionReadScope || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted || result.Receipt.WebhookCount != 2 ||
		result.Receipt.SubscriptionCount != 4 || result.Receipt.MaximumRows != PayPalWebhookSubscriptionReadMaxRows ||
		result.Receipt.MaximumEventsPerWebhook != PayPalWebhookSubscriptionReadMaxEvents || result.Receipt.Provider != "deterministic_synthetic_fake" {
		t.Fatalf("read receipt = %+v, want response-only synthetic read", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal webhook result: %v", err)
	}
	for _, forbidden := range []string{"SYNTHETIC-WH-001", "SYNTHETIC-WH-002", "callback-one.invalid", "callback-two.invalid", "private-synthetic-route", "another-private-route", "access_token"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("webhook response disclosed %q", forbidden)
		}
	}
}

func TestPayPalWebhookSubscriptionReadRequiresExactAcknowledgedPermission(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalWebhookSubscriptionReadPermission
	}{
		{name: "operation mismatch", permission: PayPalWebhookSubscriptionReadPermission{Operation: "paypal.transaction.search", ExactOAuthScope: PayPalWebhookSubscriptionReadScope, ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}},
		{name: "scope mismatch", permission: PayPalWebhookSubscriptionReadPermission{Operation: PayPalWebhookSubscriptionReadOperation, ExactOAuthScope: "https://uri.paypal.com/services/reporting/search/read", ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}},
		{name: "write path requested", permission: PayPalWebhookSubscriptionReadPermission{Operation: PayPalWebhookSubscriptionReadOperation, ExactOAuthScope: PayPalWebhookSubscriptionReadScope, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}},
		{name: "synthetic read not confirmed", permission: PayPalWebhookSubscriptionReadPermission{Operation: PayPalWebhookSubscriptionReadOperation, ExactOAuthScope: PayPalWebhookSubscriptionReadScope, ReadOnly: true, AcknowledgeBroadWriteCapableScope: true}},
		{name: "broad scope not acknowledged", permission: PayPalWebhookSubscriptionReadPermission{Operation: PayPalWebhookSubscriptionReadOperation, ExactOAuthScope: PayPalWebhookSubscriptionReadScope, ReadOnly: true, SyntheticReadConfirmed: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewSyntheticPayPalWebhookSubscriptionReadService().Read(context.Background(), testCase.permission)
			if !errors.Is(err, ErrPayPalWebhookSubscriptionPermission) {
				t.Fatalf("Read(permission) error = %v, want ErrPayPalWebhookSubscriptionPermission", err)
			}
		})
	}
}

func TestPayPalWebhookSubscriptionReadRejectsMalformedOrUnboundedProviderPages(t *testing.T) {
	valid := validPayPalWebhookSubscriptionProviderPage()
	tests := []struct {
		name   string
		mutate func(*PayPalWebhookSubscriptionProviderPage)
	}{
		{name: "provider indicates another page", mutate: func(page *PayPalWebhookSubscriptionProviderPage) { page.HasMore = true }},
		{name: "too many webhook rows", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks = make([]PayPalWebhookSubscriptionProviderWebhook, PayPalWebhookSubscriptionReadMaxRows+1)
		}},
		{name: "duplicate private id", mutate: func(page *PayPalWebhookSubscriptionProviderPage) { page.Webhooks[1].ID = page.Webhooks[0].ID }},
		{name: "malformed private id", mutate: func(page *PayPalWebhookSubscriptionProviderPage) { page.Webhooks[0].ID = "bad id" }},
		{name: "non-https callback url", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks[0].URL = "http://unsafe.invalid/callback"
		}},
		{name: "callback url credentials", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks[0].URL = "https://user:pass@safe.invalid/path"
		}},
		{name: "callback url query", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks[0].URL = "https://safe.invalid/path?token=secret"
		}},
		{name: "oversized callback url", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks[0].URL = "https://safe.invalid/" + strings.Repeat("x", 2048)
		}},
		{name: "too many event types", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks[0].EventTypes = make([]string, PayPalWebhookSubscriptionReadMaxEvents+1)
			for index := range page.Webhooks[0].EventTypes {
				page.Webhooks[0].EventTypes[index] = "PAYMENT.CAPTURE.COMPLETED"
			}
		}},
		{name: "free text event type", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks[0].EventTypes[0] = "notify alice@example.invalid"
		}},
		{name: "duplicate event type", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks[0].EventTypes[1] = page.Webhooks[0].EventTypes[0]
		}},
		{name: "wildcard combined with named event", mutate: func(page *PayPalWebhookSubscriptionProviderPage) {
			page.Webhooks[0].EventTypes = []string{"*", "PAYMENT.CAPTURE.COMPLETED"}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			page := clonePayPalWebhookSubscriptionProviderPage(valid)
			testCase.mutate(&page)
			service := NewPayPalWebhookSubscriptionReadService(&fakePayPalWebhookSubscriptionReadProvider{page: page})
			_, err := service.Read(context.Background(), validPayPalWebhookSubscriptionReadPermission())
			if !errors.Is(err, ErrPayPalWebhookSubscriptionResult) {
				t.Fatalf("Read(malformed provider page) error = %v, want ErrPayPalWebhookSubscriptionResult", err)
			}
		})
	}
}

func TestPayPalWebhookSubscriptionReadRetriesOnlyExplicitRetryableReads(t *testing.T) {
	provider := &fakePayPalWebhookSubscriptionReadProvider{errors: []error{retryablePayPalWebhookSubscriptionError{}}, page: validPayPalWebhookSubscriptionProviderPage()}
	service := NewPayPalWebhookSubscriptionReadService(provider)
	if _, err := service.Read(context.Background(), validPayPalWebhookSubscriptionReadPermission()); err != nil || provider.calls != 2 {
		t.Fatalf("Read(retryable provider failure) = %v after %d calls, want success after one retry", err, provider.calls)
	}
	provider = &fakePayPalWebhookSubscriptionReadProvider{errors: []error{errors.New("private provider detail")}, page: validPayPalWebhookSubscriptionProviderPage()}
	service = NewPayPalWebhookSubscriptionReadService(provider)
	if _, err := service.Read(context.Background(), validPayPalWebhookSubscriptionReadPermission()); !errors.Is(err, ErrPayPalWebhookSubscriptionProvider) || provider.calls != 1 {
		t.Fatalf("Read(nonretryable provider failure) = %v after %d calls, want generic failure after one call", err, provider.calls)
	}
}

func validPayPalWebhookSubscriptionProviderPage() PayPalWebhookSubscriptionProviderPage {
	return PayPalWebhookSubscriptionProviderPage{Webhooks: []PayPalWebhookSubscriptionProviderWebhook{
		{ID: "SYNTHETIC-WH-001", URL: "https://callback-one.invalid/private-synthetic-route", EventTypes: []string{"PAYMENT.CAPTURE.COMPLETED", "CUSTOMER.DISPUTE.CREATED", "INVOICING.INVOICE.PAID"}},
		{ID: "SYNTHETIC-WH-002", URL: "https://callback-two.invalid/another-private-route", EventTypes: []string{"*"}},
	}}
}

func validPayPalWebhookSubscriptionReadPermission() PayPalWebhookSubscriptionReadPermission {
	return PayPalWebhookSubscriptionReadPermission{
		Operation:                         PayPalWebhookSubscriptionReadOperation,
		ExactOAuthScope:                   PayPalWebhookSubscriptionReadScope,
		ReadOnly:                          true,
		SyntheticReadConfirmed:            true,
		AcknowledgeBroadWriteCapableScope: true,
	}
}

func clonePayPalWebhookSubscriptionProviderPage(page PayPalWebhookSubscriptionProviderPage) PayPalWebhookSubscriptionProviderPage {
	clone := PayPalWebhookSubscriptionProviderPage{HasMore: page.HasMore, Webhooks: make([]PayPalWebhookSubscriptionProviderWebhook, len(page.Webhooks))}
	for index, webhook := range page.Webhooks {
		clone.Webhooks[index] = webhook
		clone.Webhooks[index].EventTypes = append([]string(nil), webhook.EventTypes...)
	}
	return clone
}

type fakePayPalWebhookSubscriptionReadProvider struct {
	page   PayPalWebhookSubscriptionProviderPage
	errors []error
	calls  int
}

func (provider *fakePayPalWebhookSubscriptionReadProvider) ListWebhookSubscriptions(_ context.Context, query PayPalWebhookSubscriptionProviderQuery) (PayPalWebhookSubscriptionProviderPage, error) {
	provider.calls++
	if query.MaximumRows != PayPalWebhookSubscriptionReadMaxRows || query.MaximumEvents != PayPalWebhookSubscriptionReadMaxEvents {
		return PayPalWebhookSubscriptionProviderPage{}, ErrPayPalWebhookSubscriptionResult
	}
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalWebhookSubscriptionProviderPage{}, err
		}
	}
	return clonePayPalWebhookSubscriptionProviderPage(provider.page), nil
}

type retryablePayPalWebhookSubscriptionError struct{}

func (retryablePayPalWebhookSubscriptionError) Error() string {
	return "temporary synthetic read failure"
}
func (retryablePayPalWebhookSubscriptionError) ReadRetryable() bool { return true }
