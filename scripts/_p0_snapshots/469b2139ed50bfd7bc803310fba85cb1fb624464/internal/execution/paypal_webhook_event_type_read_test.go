package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalWebhookEventTypeReadReturnsRedactedSyntheticCatalog(t *testing.T) {
	service := NewSyntheticPayPalWebhookEventTypeReadService()
	service.now = func() time.Time { return time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), validPayPalWebhookEventTypeReadPermission())
	if err != nil {
		t.Fatalf("Read(synthetic event type catalog) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || len(result.EventTypes) != 5 || result.EventTypes[0].Name != "PAYMENT.CAPTURE.COMPLETED" || result.EventTypes[0].ResourceVersion != "2.0" {
		t.Fatalf("event type response = %+v, want five synthetic name/version rows", result)
	}
	if result.Permission.Operation != PayPalWebhookEventTypeReadOperation || result.Permission.Endpoint != PayPalWebhookEventTypeReadEndpoint ||
		result.Permission.OAuthScopeDisclosure != PayPalWebhookEventTypeReadScopeStatus || result.Permission.Access != "synthetic_read_only_only" ||
		!result.Permission.SyntheticReadConfirmed || !result.Permission.ScopeGapAcknowledged || result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("permission disclosure = %+v, want source-unresolved OAuth scope and unqualified provider state", result.Permission)
	}
	if result.Receipt.Operation != PayPalWebhookEventTypeReadOperation || result.Receipt.Endpoint != PayPalWebhookEventTypeReadEndpoint ||
		result.Receipt.OAuthScopeDisclosure != PayPalWebhookEventTypeReadScopeStatus || !result.Receipt.DescriptionsRedacted ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.EventTypeCount != 5 || result.Receipt.MaximumRows != PayPalWebhookEventTypeReadMaxRows {
		t.Fatalf("event type receipt = %+v, want bounded synthetic read with descriptions redacted", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal event type result: %v", err)
	}
	for _, private := range []string{"synthetic internal fixture text", "synthetic case notification fixture", "synthetic billing fixture text", "access_token", "debug_id"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("event type result disclosed %q", private)
		}
	}
}

func TestPayPalWebhookEventTypeReadRequiresExactSyntheticContract(t *testing.T) {
	valid := validPayPalWebhookEventTypeReadPermission()
	tests := []struct {
		name       string
		permission PayPalWebhookEventTypeReadPermission
	}{
		{name: "wrong operation", permission: PayPalWebhookEventTypeReadPermission{Endpoint: PayPalWebhookEventTypeReadEndpoint, ScopeDeclaration: PayPalWebhookEventTypeReadScopeStatus, ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeScopeGap: true}},
		{name: "wrong endpoint", permission: PayPalWebhookEventTypeReadPermission{Operation: valid.Operation, Endpoint: "GET /v1/notifications/webhooks", ScopeDeclaration: PayPalWebhookEventTypeReadScopeStatus, ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeScopeGap: true}},
		{name: "invented OAuth scope", permission: PayPalWebhookEventTypeReadPermission{Operation: valid.Operation, Endpoint: valid.Endpoint, ScopeDeclaration: "https://uri.paypal.com/services/applications/webhooks", ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeScopeGap: true}},
		{name: "write mode", permission: PayPalWebhookEventTypeReadPermission{Operation: valid.Operation, Endpoint: valid.Endpoint, ScopeDeclaration: valid.ScopeDeclaration, SyntheticReadConfirmed: true, AcknowledgeScopeGap: true}},
		{name: "synthetic read not confirmed", permission: PayPalWebhookEventTypeReadPermission{Operation: valid.Operation, Endpoint: valid.Endpoint, ScopeDeclaration: valid.ScopeDeclaration, ReadOnly: true, AcknowledgeScopeGap: true}},
		{name: "scope gap not acknowledged", permission: PayPalWebhookEventTypeReadPermission{Operation: valid.Operation, Endpoint: valid.Endpoint, ScopeDeclaration: valid.ScopeDeclaration, ReadOnly: true, SyntheticReadConfirmed: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewSyntheticPayPalWebhookEventTypeReadService().Read(context.Background(), testCase.permission)
			if !errors.Is(err, ErrPayPalWebhookEventTypePermission) {
				t.Fatalf("Read(permission) error = %v, want ErrPayPalWebhookEventTypePermission", err)
			}
		})
	}
}

func TestPayPalWebhookEventTypeReadRejectsMalformedOrUnboundedCatalog(t *testing.T) {
	valid := validPayPalWebhookEventTypeProviderPage()
	tests := []struct {
		name   string
		mutate func(*PayPalWebhookEventTypeProviderPage)
	}{
		{name: "provider indicates another page", mutate: func(page *PayPalWebhookEventTypeProviderPage) { page.HasMore = true }},
		{name: "too many event types", mutate: func(page *PayPalWebhookEventTypeProviderPage) {
			page.EventTypes = make([]PayPalWebhookEventTypeProviderRecord, PayPalWebhookEventTypeReadMaxRows+1)
		}},
		{name: "free text name", mutate: func(page *PayPalWebhookEventTypeProviderPage) {
			page.EventTypes[0].Name = "notify owner@example.invalid"
		}},
		{name: "lowercase event name", mutate: func(page *PayPalWebhookEventTypeProviderPage) { page.EventTypes[0].Name = "payment.capture.completed" }},
		{name: "invalid resource version", mutate: func(page *PayPalWebhookEventTypeProviderPage) {
			page.EventTypes[0].ResourceVersion = "latest; subscribe all"
		}},
		{name: "duplicate name and version", mutate: func(page *PayPalWebhookEventTypeProviderPage) { page.EventTypes[1] = page.EventTypes[0] }},
		{name: "oversized description", mutate: func(page *PayPalWebhookEventTypeProviderPage) {
			page.EventTypes[0].Description = strings.Repeat("x", 2049)
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			page := clonePayPalWebhookEventTypeProviderPage(valid)
			testCase.mutate(&page)
			service := NewPayPalWebhookEventTypeReadService(&fakePayPalWebhookEventTypeReadProvider{page: page})
			_, err := service.Read(context.Background(), validPayPalWebhookEventTypeReadPermission())
			if !errors.Is(err, ErrPayPalWebhookEventTypeResult) {
				t.Fatalf("Read(malformed catalog) error = %v, want ErrPayPalWebhookEventTypeResult", err)
			}
		})
	}
}

func TestPayPalWebhookEventTypeReadRetriesOnlyExplicitReadFailure(t *testing.T) {
	provider := &fakePayPalWebhookEventTypeReadProvider{errors: []error{retryablePayPalWebhookEventTypeError{}}, page: validPayPalWebhookEventTypeProviderPage()}
	if _, err := NewPayPalWebhookEventTypeReadService(provider).Read(context.Background(), validPayPalWebhookEventTypeReadPermission()); err != nil || provider.calls != 2 {
		t.Fatalf("Read(retryable error) = %v after %d calls, want success after one retry", err, provider.calls)
	}
	provider = &fakePayPalWebhookEventTypeReadProvider{errors: []error{errors.New("private provider detail")}, page: validPayPalWebhookEventTypeProviderPage()}
	if _, err := NewPayPalWebhookEventTypeReadService(provider).Read(context.Background(), validPayPalWebhookEventTypeReadPermission()); !errors.Is(err, ErrPayPalWebhookEventTypeProvider) || provider.calls != 1 {
		t.Fatalf("Read(nonretryable error) = %v after %d calls, want generic failure without retry", err, provider.calls)
	}
}

func validPayPalWebhookEventTypeReadPermission() PayPalWebhookEventTypeReadPermission {
	return PayPalWebhookEventTypeReadPermission{
		Operation:              PayPalWebhookEventTypeReadOperation,
		Endpoint:               PayPalWebhookEventTypeReadEndpoint,
		ScopeDeclaration:       PayPalWebhookEventTypeReadScopeStatus,
		ReadOnly:               true,
		SyntheticReadConfirmed: true,
		AcknowledgeScopeGap:    true,
	}
}

func validPayPalWebhookEventTypeProviderPage() PayPalWebhookEventTypeProviderPage {
	return PayPalWebhookEventTypeProviderPage{EventTypes: []PayPalWebhookEventTypeProviderRecord{
		{Name: "PAYMENT.CAPTURE.COMPLETED", ResourceVersion: "2.0", Description: "synthetic internal fixture text, never display"},
		{Name: "CUSTOMER.DISPUTE.CREATED", ResourceVersion: "1.0", Description: "synthetic case notification fixture"},
		{Name: "BILLING.SUBSCRIPTION.ACTIVATED", ResourceVersion: "1.0", Description: "synthetic billing fixture text"},
		{Name: "CATALOG.PRODUCT.UPDATED", ResourceVersion: "1.0", Description: "synthetic catalog fixture text"},
		{Name: "INVOICING.INVOICE.PAID", ResourceVersion: "2.0", Description: "synthetic invoice event fixture"},
	}}
}

func clonePayPalWebhookEventTypeProviderPage(page PayPalWebhookEventTypeProviderPage) PayPalWebhookEventTypeProviderPage {
	return PayPalWebhookEventTypeProviderPage{
		HasMore:    page.HasMore,
		EventTypes: append([]PayPalWebhookEventTypeProviderRecord(nil), page.EventTypes...),
	}
}

type fakePayPalWebhookEventTypeReadProvider struct {
	page   PayPalWebhookEventTypeProviderPage
	errors []error
	calls  int
}

func (provider *fakePayPalWebhookEventTypeReadProvider) ListAvailableWebhookEventTypes(_ context.Context, query PayPalWebhookEventTypeProviderQuery) (PayPalWebhookEventTypeProviderPage, error) {
	provider.calls++
	if query.MaximumRows != PayPalWebhookEventTypeReadMaxRows {
		return PayPalWebhookEventTypeProviderPage{}, ErrPayPalWebhookEventTypeResult
	}
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalWebhookEventTypeProviderPage{}, err
		}
	}
	return clonePayPalWebhookEventTypeProviderPage(provider.page), nil
}

type retryablePayPalWebhookEventTypeError struct{}

func (retryablePayPalWebhookEventTypeError) Error() string       { return "temporary synthetic read failure" }
func (retryablePayPalWebhookEventTypeError) ReadRetryable() bool { return true }
