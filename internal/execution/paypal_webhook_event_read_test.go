package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalWebhookEventReadReturnsBoundedMetadataAndRedactsPayload(t *testing.T) {
	service := NewSyntheticPayPalWebhookEventReadService()
	service.now = func() time.Time { return time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), validPayPalWebhookEventReadQuery(), validPayPalWebhookEventReadPermission())
	if err != nil {
		t.Fatalf("Read(synthetic webhook events) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.StartTime != "2026-11-01T00:00:00Z" || result.EndTime != "2026-11-04T23:59:59Z" || len(result.Events) != 3 {
		t.Fatalf("synthetic event result = %+v, want bounded four-day query and three events", result)
	}
	if result.Events[0].SyntheticAlias != "SYNTHETIC-EVENT-001" || result.Events[0].EventType != "PAYMENT.CAPTURE.COMPLETED" ||
		result.Events[0].ResourceType != "capture" || !result.Events[0].PayloadRedacted || result.Events[2].EventType != "INVOICING.INVOICE.PAID" {
		t.Fatalf("synthetic event summaries = %+v, want safe metadata and payload-redacted flags", result.Events)
	}
	if result.Permission.Operation != PayPalWebhookEventReadOperation || result.Permission.Endpoint != PayPalWebhookEventReadEndpoint ||
		result.Permission.ExactOAuthScope != PayPalWebhookEventReadScope || result.Permission.ScopeCapability != "broader_write_capable_scope" ||
		!result.Permission.SyntheticReadConfirmed || !result.Permission.BroadScopeAcknowledged || result.Permission.ProviderPermissionState != "not_qualified" {
		t.Fatalf("webhook event permission = %+v, want exact operation/scope and unqualified provider permission", result.Permission)
	}
	if result.Receipt.Operation != PayPalWebhookEventReadOperation || result.Receipt.ExactOAuthScope != PayPalWebhookEventReadScope ||
		result.Receipt.EventCount != 3 || result.Receipt.PageSize != PayPalWebhookEventReadPageSize || !result.Receipt.PayloadsRedacted ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Fatalf("webhook event receipt = %+v, want bounded synthetic read without provider action", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal event result: %v", err)
	}
	for _, private := range []string{"SYNTHETICEVENT001", "SYNTHETICEVENT002", "SYNTHETIC-CAPTURE-001", "fixture@example.invalid", "125.00", "Synthetic Customer", "owner-entered transaction", "paypal-provider.invalid", "access_token"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("event result disclosed %q", private)
		}
	}
}

func TestPayPalWebhookEventReadRequiresExactSyntheticPermission(t *testing.T) {
	valid := validPayPalWebhookEventReadPermission()
	tests := []struct {
		name       string
		permission PayPalWebhookEventReadPermission
	}{
		{name: "wrong operation", permission: PayPalWebhookEventReadPermission{ExactOAuthScope: valid.ExactOAuthScope, ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}},
		{name: "wrong scope", permission: PayPalWebhookEventReadPermission{Operation: valid.Operation, ExactOAuthScope: "https://uri.paypal.com/services/reporting/search/read", ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}},
		{name: "write mode", permission: PayPalWebhookEventReadPermission{Operation: valid.Operation, ExactOAuthScope: valid.ExactOAuthScope, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}},
		{name: "synthetic confirmation absent", permission: PayPalWebhookEventReadPermission{Operation: valid.Operation, ExactOAuthScope: valid.ExactOAuthScope, ReadOnly: true, AcknowledgeBroadWriteCapableScope: true}},
		{name: "broad scope not acknowledged", permission: PayPalWebhookEventReadPermission{Operation: valid.Operation, ExactOAuthScope: valid.ExactOAuthScope, ReadOnly: true, SyntheticReadConfirmed: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewSyntheticPayPalWebhookEventReadService().Read(context.Background(), validPayPalWebhookEventReadQuery(), testCase.permission)
			if !errors.Is(err, ErrPayPalWebhookEventPermission) {
				t.Fatalf("Read(permission) error = %v, want ErrPayPalWebhookEventPermission", err)
			}
		})
	}
}

func TestPayPalWebhookEventReadRejectsInvalidOrUnboundedQueriesBeforeProviderCall(t *testing.T) {
	provider := &fakePayPalWebhookEventReadProvider{page: validPayPalWebhookEventProviderPage()}
	service := NewPayPalWebhookEventReadService(provider)
	valid := validPayPalWebhookEventReadQuery()
	tests := []struct {
		name  string
		query PayPalWebhookEventReadQuery
	}{
		{name: "missing start", query: PayPalWebhookEventReadQuery{EndTime: valid.EndTime}},
		{name: "invalid timestamp", query: PayPalWebhookEventReadQuery{StartTime: "2026-11-01", EndTime: valid.EndTime}},
		{name: "offset timestamp not accepted", query: PayPalWebhookEventReadQuery{StartTime: "2026-11-01T00:00:00+00:00", EndTime: valid.EndTime}},
		{name: "invalid calendar date", query: PayPalWebhookEventReadQuery{StartTime: "2026-02-30T00:00:00Z", EndTime: "2026-03-01T00:00:00Z"}},
		{name: "reversed range", query: PayPalWebhookEventReadQuery{StartTime: "2026-11-04T00:00:00Z", EndTime: "2026-11-03T00:00:00Z"}},
		{name: "range exceeds seven days", query: PayPalWebhookEventReadQuery{StartTime: "2026-10-01T00:00:00Z", EndTime: "2026-10-08T00:00:01Z"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Read(context.Background(), testCase.query, validPayPalWebhookEventReadPermission())
			if !errors.Is(err, ErrPayPalWebhookEventQuery) {
				t.Fatalf("Read(query) error = %v, want ErrPayPalWebhookEventQuery", err)
			}
		})
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls = %d after invalid queries, want zero", provider.calls)
	}
}

func TestPayPalWebhookEventReadRejectsMalformedProviderPages(t *testing.T) {
	valid := validPayPalWebhookEventProviderPage()
	tests := []struct {
		name   string
		mutate func(*PayPalWebhookEventProviderPage)
	}{
		{name: "page count mismatch", mutate: func(page *PayPalWebhookEventProviderPage) { page.Count-- }},
		{name: "incomplete provider page", mutate: func(page *PayPalWebhookEventProviderPage) { page.HasMore = true }},
		{name: "too many rows", mutate: func(page *PayPalWebhookEventProviderPage) {
			page.Events = make([]PayPalWebhookEventProviderRecord, PayPalWebhookEventReadPageSize+1)
			page.Count = len(page.Events)
		}},
		{name: "duplicate private event id", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[1].ID = page.Events[0].ID }},
		{name: "malformed event id", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[0].ID = "SYNTHETIC-ID-001" }},
		{name: "event outside query", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[0].CreateTime = "2026-10-31T23:59:59Z" }},
		{name: "invalid event timestamp", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[0].CreateTime = "not a time" }},
		{name: "free text event type", mutate: func(page *PayPalWebhookEventProviderPage) {
			page.Events[0].EventType = "event for owner@example.invalid"
		}},
		{name: "invalid resource type", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[0].ResourceType = "capture; notify owner" }},
		{name: "oversized summary", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[0].Summary = strings.Repeat("x", 513) }},
		{name: "invalid resource JSON", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[0].Resource = json.RawMessage(`{"invalid"`) }},
		{name: "oversized resource", mutate: func(page *PayPalWebhookEventProviderPage) {
			page.Events[0].Resource = json.RawMessage(strings.Repeat("x", PayPalWebhookEventReadMaxPayload+1))
		}},
		{name: "too many links", mutate: func(page *PayPalWebhookEventProviderPage) {
			page.Events[0].Links = make([]PayPalWebhookEventProviderLink, 21)
		}},
		{name: "oversized link target", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[0].Links[0].Href = strings.Repeat("x", 2049) }},
		{name: "unsupported link method", mutate: func(page *PayPalWebhookEventProviderPage) { page.Events[0].Links[0].Method = "CONNECT" }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			page := clonePayPalWebhookEventProviderPage(valid)
			testCase.mutate(&page)
			service := NewPayPalWebhookEventReadService(&fakePayPalWebhookEventReadProvider{page: page})
			_, err := service.Read(context.Background(), validPayPalWebhookEventReadQuery(), validPayPalWebhookEventReadPermission())
			if !errors.Is(err, ErrPayPalWebhookEventResult) {
				t.Fatalf("Read(malformed provider page) error = %v, want ErrPayPalWebhookEventResult", err)
			}
		})
	}
}

func TestPayPalWebhookEventReadRetriesOnlyExplicitlyRetryableReadFailures(t *testing.T) {
	provider := &fakePayPalWebhookEventReadProvider{errors: []error{retryablePayPalWebhookEventReadError{}}, page: validPayPalWebhookEventProviderPage()}
	if _, err := NewPayPalWebhookEventReadService(provider).Read(context.Background(), validPayPalWebhookEventReadQuery(), validPayPalWebhookEventReadPermission()); err != nil || provider.calls != 2 {
		t.Fatalf("Read(retryable error) = %v after %d calls, want success after one retry", err, provider.calls)
	}
	provider = &fakePayPalWebhookEventReadProvider{errors: []error{errors.New("private provider detail")}, page: validPayPalWebhookEventProviderPage()}
	if _, err := NewPayPalWebhookEventReadService(provider).Read(context.Background(), validPayPalWebhookEventReadQuery(), validPayPalWebhookEventReadPermission()); !errors.Is(err, ErrPayPalWebhookEventProvider) || provider.calls != 1 {
		t.Fatalf("Read(nonretryable error) = %v after %d calls, want generic provider error", err, provider.calls)
	}
}

func validPayPalWebhookEventReadPermission() PayPalWebhookEventReadPermission {
	return PayPalWebhookEventReadPermission{
		Operation:                         PayPalWebhookEventReadOperation,
		ExactOAuthScope:                   PayPalWebhookEventReadScope,
		ReadOnly:                          true,
		SyntheticReadConfirmed:            true,
		AcknowledgeBroadWriteCapableScope: true,
	}
}

func validPayPalWebhookEventReadQuery() PayPalWebhookEventReadQuery {
	return PayPalWebhookEventReadQuery{StartTime: "2026-11-01T00:00:00Z", EndTime: "2026-11-04T23:59:59Z"}
}

func validPayPalWebhookEventProviderPage() PayPalWebhookEventProviderPage {
	return PayPalWebhookEventProviderPage{
		Count: 3,
		Events: []PayPalWebhookEventProviderRecord{
			{ID: "SYNTHETICEVENT001", CreateTime: "2026-11-03T10:15:00Z", ResourceType: "capture", EventType: "PAYMENT.CAPTURE.COMPLETED", Summary: "Synthetic capture for case SYNTHETIC-ALPHA", Resource: json.RawMessage(`{"id":"SYNTHETIC-CAPTURE-001","email":"fixture@example.invalid","value":"125.00"}`), Links: []PayPalWebhookEventProviderLink{{Href: "https://paypal-provider.invalid/synthetic/action", Rel: "self", Method: "GET"}}},
			{ID: "SYNTHETICEVENT002", CreateTime: "2026-11-03T14:45:00Z", ResourceType: "dispute", EventType: "CUSTOMER.DISPUTE.CREATED", Summary: "Synthetic dispute about an owner-entered transaction", Resource: json.RawMessage(`{"id":"SYNTHETIC-DISPUTE-002","customer_name":"Synthetic Customer","summary":"Synthetic dispute fixture details"}`)},
			{ID: "SYNTHETICEVENT003", CreateTime: "2026-11-04T08:30:00Z", ResourceType: "invoice", EventType: "INVOICING.INVOICE.PAID", Summary: "Synthetic invoice paid notification", Resource: json.RawMessage(`{"id":"SYNTHETIC-INVOICE-003","amount":"80.00","currency":"USD"}`)},
		},
	}
}

func clonePayPalWebhookEventProviderPage(page PayPalWebhookEventProviderPage) PayPalWebhookEventProviderPage {
	clone := PayPalWebhookEventProviderPage{Count: page.Count, HasMore: page.HasMore, Events: make([]PayPalWebhookEventProviderRecord, len(page.Events))}
	for index, event := range page.Events {
		clone.Events[index] = event
		clone.Events[index].Resource = append(json.RawMessage(nil), event.Resource...)
		clone.Events[index].Links = append([]PayPalWebhookEventProviderLink(nil), event.Links...)
	}
	return clone
}

type fakePayPalWebhookEventReadProvider struct {
	page   PayPalWebhookEventProviderPage
	errors []error
	calls  int
}

func (provider *fakePayPalWebhookEventReadProvider) ListWebhookEvents(_ context.Context, query PayPalWebhookEventProviderQuery) (PayPalWebhookEventProviderPage, error) {
	provider.calls++
	if query.PageSize != PayPalWebhookEventReadPageSize || query.StartTime != validPayPalWebhookEventReadQuery().StartTime || query.EndTime != validPayPalWebhookEventReadQuery().EndTime {
		return PayPalWebhookEventProviderPage{}, ErrPayPalWebhookEventQuery
	}
	if len(provider.errors) > 0 {
		err := provider.errors[0]
		provider.errors = provider.errors[1:]
		if err != nil {
			return PayPalWebhookEventProviderPage{}, err
		}
	}
	return clonePayPalWebhookEventProviderPage(provider.page), nil
}

type retryablePayPalWebhookEventReadError struct{}

func (retryablePayPalWebhookEventReadError) Error() string       { return "temporary synthetic read failure" }
func (retryablePayPalWebhookEventReadError) ReadRetryable() bool { return true }
