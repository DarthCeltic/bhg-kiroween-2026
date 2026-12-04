package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalInvoiceReminderConfigurationReadReturnsBoundedRedactedSyntheticList(t *testing.T) {
	provider := &fakePayPalInvoiceReminderConfigurationReadProvider{result: PayPalInvoiceReminderConfigurationProviderResult{
		Configurations: []PayPalInvoiceReminderConfigurationRaw{
			{
				ID: "RC-PRIVATEFAKE000001", Type: "BEFORE_DUE", Status: "ACTIVE",
				Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 2}, Repetition: 1,
				Metadata: &PayPalInvoiceReminderConfigurationRawMetadata{CreatedTime: "2026-11-01T12:00:00Z", UpdatedTime: "2026-11-02T12:00:00Z"},
				Links:    []PayPalInvoiceReminderConfigurationRawLink{{Href: "https://api-m.paypal.com/private-link", Rel: "self", Method: "GET"}},
			},
			{
				ID: "RC-PRIVATEFAKE000002", Type: "AFTER_DUE", Status: "INACTIVE",
				Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 5}, Repetition: 3,
				Notification: &PayPalInvoiceReminderConfigurationRawNotification{SendToInvoicer: true},
			},
		},
	}}
	service := NewPayPalInvoiceReminderConfigurationReadService(provider)
	service.now = func() time.Time { return time.Date(2026, time.November, 5, 19, 0, 0, 0, time.UTC) }
	result, err := service.List(context.Background(), PayPalInvoiceReminderConfigurationReadQuery{}, validPayPalInvoiceReminderPermission())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0] != (PayPalInvoiceReminderConfigurationProviderQuery{MaximumRows: PayPalInvoiceReminderConfigurationMaxResults}) {
		t.Fatalf("provider queries = %#v; want one bounded exact list query", provider.queries)
	}
	if result.State != "known" || !result.SyntheticOnly || result.FilterType != "" || len(result.Configurations) != 2 {
		t.Fatalf("reminder list = %#v; want known, synthetic, two bounded rows", result)
	}
	if result.Configurations[0].Label != "Before due" || result.Configurations[0].Type != "BEFORE_DUE" || result.Configurations[0].Status != "ACTIVE" ||
		result.Configurations[0].IntervalValue != 2 || result.Configurations[0].Repetition != 1 || result.Configurations[0].SendToInvoicer ||
		result.Configurations[1].Label != "After due" || result.Configurations[1].Type != "AFTER_DUE" || result.Configurations[1].Status != "INACTIVE" ||
		result.Configurations[1].IntervalValue != 5 || result.Configurations[1].Repetition != 3 || !result.Configurations[1].SendToInvoicer {
		t.Fatalf("redacted configurations = %#v; want the two recognized reminder types", result.Configurations)
	}
	if result.Permission.Operation != PayPalInvoiceReminderConfigurationReadOperation ||
		result.Permission.ProviderOperation != PayPalInvoiceReminderConfigurationReadEndpoint ||
		!equalPayPalInvoiceReminderScopes(result.Permission.DocumentedOAuthScopes, PayPalInvoiceReminderConfigurationReadScopes()) ||
		result.Permission.ProviderPermissionState != "not_qualified" || result.Permission.Access != "read_only" {
		t.Fatalf("permission disclosure = %#v; want exact documented scopes and unqualified read-only boundary", result.Permission)
	}
	if result.Receipt.ResultCount != 2 || result.Receipt.MaximumResults != 2 || result.Receipt.Provider != "deterministic_synthetic_fake" ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		!equalPayPalInvoiceReminderScopes(result.Receipt.DocumentedOAuthScopes, PayPalInvoiceReminderConfigurationReadScopes()) {
		t.Fatalf("receipt = %#v; want bounded synthetic no-contact/no-write proof", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal redacted result: %v", err)
	}
	for _, secret := range []string{"RC-PRIVATEFAKE000001", "RC-PRIVATEFAKE000002", "private-link", "2026-11-01T12:00:00Z", "2026-11-02T12:00:00Z"} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("result exposed raw provider metadata %q", secret)
		}
	}
}

func TestPayPalInvoiceReminderConfigurationReadReceiptBindsQueryAndResult(t *testing.T) {
	now := time.Date(2026, time.November, 5, 19, 0, 0, 0, time.UTC)
	firstRaw := validReminderRaw("C", "BEFORE_DUE")
	secondRaw := firstRaw
	secondRaw.Interval.Value = 3
	firstService := NewPayPalInvoiceReminderConfigurationReadService(&fakePayPalInvoiceReminderConfigurationReadProvider{
		result: PayPalInvoiceReminderConfigurationProviderResult{Configurations: []PayPalInvoiceReminderConfigurationRaw{firstRaw}},
	})
	secondService := NewPayPalInvoiceReminderConfigurationReadService(&fakePayPalInvoiceReminderConfigurationReadProvider{
		result: PayPalInvoiceReminderConfigurationProviderResult{Configurations: []PayPalInvoiceReminderConfigurationRaw{secondRaw}},
	})
	firstService.now = func() time.Time { return now }
	secondService.now = func() time.Time { return now }
	query := PayPalInvoiceReminderConfigurationReadQuery{Type: "BEFORE_DUE"}
	first, err := firstService.List(context.Background(), query, validPayPalInvoiceReminderPermission())
	if err != nil {
		t.Fatalf("first List() error = %v", err)
	}
	second, err := secondService.List(context.Background(), query, validPayPalInvoiceReminderPermission())
	if err != nil {
		t.Fatalf("second List() error = %v", err)
	}
	if first.Receipt.QuerySHA256 != second.Receipt.QuerySHA256 {
		t.Fatal("same exact query should have the same query digest")
	}
	if first.Receipt.ResultSHA256 == second.Receipt.ResultSHA256 || first.Receipt.ReceiptSHA256 == second.Receipt.ReceiptSHA256 {
		t.Fatal("changing a returned configuration must change the result digest and receipt digest")
	}
}

func TestPayPalInvoiceReminderConfigurationReadBindsExactFilterAndScopes(t *testing.T) {
	provider := &fakePayPalInvoiceReminderConfigurationReadProvider{result: PayPalInvoiceReminderConfigurationProviderResult{
		Configurations: []PayPalInvoiceReminderConfigurationRaw{validReminderRaw("B", "BEFORE_DUE")},
	}}
	service := NewPayPalInvoiceReminderConfigurationReadService(provider)
	service.now = func() time.Time { return time.Date(2026, time.November, 5, 19, 0, 0, 0, time.UTC) }
	result, err := service.List(context.Background(), PayPalInvoiceReminderConfigurationReadQuery{Type: "BEFORE_DUE"}, validPayPalInvoiceReminderPermission())
	if err != nil {
		t.Fatalf("List(BEFORE_DUE) error = %v", err)
	}
	if len(provider.queries) != 1 || provider.queries[0].Type != "BEFORE_DUE" || result.FilterType != "BEFORE_DUE" || result.Receipt.FilterType != "BEFORE_DUE" {
		t.Fatalf("filter binding mismatch: queries=%#v result=%#v receipt=%#v", provider.queries, result.FilterType, result.Receipt.FilterType)
	}
	if result.Receipt.QuerySHA256 == payPalInvoiceReminderConfigurationQueryDigest(PayPalInvoiceReminderConfigurationReadQuery{Type: "AFTER_DUE"}) {
		t.Fatal("query digest did not distinguish BEFORE_DUE from AFTER_DUE")
	}
}

func TestPayPalInvoiceReminderConfigurationReadRequiresExactOwnerConfirmedScopeSet(t *testing.T) {
	tests := []struct {
		name       string
		permission PayPalInvoiceReminderConfigurationReadPermission
	}{
		{name: "missing confirmation", permission: PayPalInvoiceReminderConfigurationReadPermission{Operation: PayPalInvoiceReminderConfigurationReadOperation, DocumentedScopes: PayPalInvoiceReminderConfigurationReadScopes(), ReadOnly: true}},
		{name: "not read only", permission: PayPalInvoiceReminderConfigurationReadPermission{Operation: PayPalInvoiceReminderConfigurationReadOperation, DocumentedScopes: PayPalInvoiceReminderConfigurationReadScopes(), OwnerConfirmed: true}},
		{name: "invoice scope only", permission: PayPalInvoiceReminderConfigurationReadPermission{Operation: PayPalInvoiceReminderConfigurationReadOperation, DocumentedScopes: []string{PayPalInvoiceReminderInvoiceScope}, ReadOnly: true, OwnerConfirmed: true}},
		{name: "scope order mismatch", permission: PayPalInvoiceReminderConfigurationReadPermission{Operation: PayPalInvoiceReminderConfigurationReadOperation, DocumentedScopes: []string{PayPalInvoiceReminderInternalScope, PayPalInvoiceReminderInvoiceScope}, ReadOnly: true, OwnerConfirmed: true}},
		{name: "extra write-capable scope", permission: PayPalInvoiceReminderConfigurationReadPermission{Operation: PayPalInvoiceReminderConfigurationReadOperation, DocumentedScopes: append(PayPalInvoiceReminderConfigurationReadScopes(), "https://uri.paypal.com/services/payouts"), ReadOnly: true, OwnerConfirmed: true}},
		{name: "wrong operation", permission: PayPalInvoiceReminderConfigurationReadPermission{Operation: "paypal.invoice.reminder.configuration.update", DocumentedScopes: PayPalInvoiceReminderConfigurationReadScopes(), ReadOnly: true, OwnerConfirmed: true}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalInvoiceReminderConfigurationReadProvider{}
			service := NewPayPalInvoiceReminderConfigurationReadService(provider)
			_, err := service.List(context.Background(), PayPalInvoiceReminderConfigurationReadQuery{}, testCase.permission)
			if !errors.Is(err, ErrPayPalInvoiceReminderConfigurationPermission) {
				t.Fatalf("List() error = %v; want exact-scope/owner-consent denial", err)
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider was called with invalid permission: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalInvoiceReminderConfigurationReadRejectsInvalidFilter(t *testing.T) {
	provider := &fakePayPalInvoiceReminderConfigurationReadProvider{}
	service := NewPayPalInvoiceReminderConfigurationReadService(provider)
	_, err := service.List(context.Background(), PayPalInvoiceReminderConfigurationReadQuery{Type: "BEFORE-DUE"}, validPayPalInvoiceReminderPermission())
	if !errors.Is(err, ErrPayPalInvoiceReminderConfigurationQuery) || len(provider.queries) != 0 {
		t.Fatalf("List(invalid filter) = %v, calls=%d; want query denial before provider", err, len(provider.queries))
	}
}

func TestPayPalInvoiceReminderConfigurationReadFailsClosedOnMalformedProviderRows(t *testing.T) {
	unknownType := validReminderRaw("U", "BEFORE_DUE")
	unknownType.Type = "ON_DEMAND"
	unknownStatus := validReminderRaw("S", "BEFORE_DUE")
	unknownStatus.Status = "PAUSED"
	tests := []struct {
		name string
		rows []PayPalInvoiceReminderConfigurationRaw
	}{
		{name: "too many", rows: []PayPalInvoiceReminderConfigurationRaw{
			validReminderRaw("A", "BEFORE_DUE"), validReminderRaw("B", "AFTER_DUE"), validReminderRaw("C", "BEFORE_DUE"),
		}},
		{name: "duplicate type", rows: []PayPalInvoiceReminderConfigurationRaw{
			validReminderRaw("A", "BEFORE_DUE"), validReminderRaw("B", "BEFORE_DUE"),
		}},
		{name: "unknown type", rows: []PayPalInvoiceReminderConfigurationRaw{unknownType}},
		{name: "unknown status", rows: []PayPalInvoiceReminderConfigurationRaw{unknownStatus}},
		{name: "interval out of bounds", rows: []PayPalInvoiceReminderConfigurationRaw{{ID: "RC-SYNTHREMINDER0001", Type: "BEFORE_DUE", Status: "ACTIVE", Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 8}, Repetition: 1}}},
		{name: "repetition out of bounds", rows: []PayPalInvoiceReminderConfigurationRaw{{ID: "RC-SYNTHREMINDER0001", Type: "AFTER_DUE", Status: "ACTIVE", Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 1}, Repetition: 8}}},
		{name: "before-due repetitions must be one", rows: []PayPalInvoiceReminderConfigurationRaw{{ID: "RC-SYNTHREMINDER0001", Type: "BEFORE_DUE", Status: "ACTIVE", Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 1}, Repetition: 2}}},
		{name: "malformed provider identifier", rows: []PayPalInvoiceReminderConfigurationRaw{{ID: "SYNTHETIC-REMINDER-BEFORE-001", Type: "BEFORE_DUE", Status: "ACTIVE", Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 1}, Repetition: 1}}},
		{name: "provider returns other filter type", rows: []PayPalInvoiceReminderConfigurationRaw{validReminderRaw("A", "AFTER_DUE")}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalInvoiceReminderConfigurationReadProvider{result: PayPalInvoiceReminderConfigurationProviderResult{Configurations: testCase.rows}}
			service := NewPayPalInvoiceReminderConfigurationReadService(provider)
			query := PayPalInvoiceReminderConfigurationReadQuery{}
			if testCase.name == "provider returns other filter type" {
				query.Type = "BEFORE_DUE"
			}
			_, err := service.List(context.Background(), query, validPayPalInvoiceReminderPermission())
			if !errors.Is(err, ErrPayPalInvoiceReminderConfigurationResult) {
				t.Fatalf("List() error = %v; want malformed data rejection", err)
			}
		})
	}
}

func TestPayPalInvoiceReminderConfigurationReadCancellationAndProviderFailureStayUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &fakePayPalInvoiceReminderConfigurationReadProvider{}
	service := NewPayPalInvoiceReminderConfigurationReadService(provider)
	if _, err := service.List(ctx, PayPalInvoiceReminderConfigurationReadQuery{}, validPayPalInvoiceReminderPermission()); !errors.Is(err, ErrPayPalInvoiceReminderConfigurationProvider) {
		t.Fatalf("List(canceled) error = %v; want unavailable", err)
	}
	if len(provider.queries) != 0 {
		t.Fatalf("provider called on canceled request: %#v", provider.queries)
	}
	provider.err = errors.New("sensitive upstream response details")
	_, err := service.List(context.Background(), PayPalInvoiceReminderConfigurationReadQuery{}, validPayPalInvoiceReminderPermission())
	if !errors.Is(err, ErrPayPalInvoiceReminderConfigurationProvider) || strings.Contains(err.Error(), "sensitive upstream") {
		t.Fatalf("List(provider error) = %v; want redacted unavailable result", err)
	}
}

func validPayPalInvoiceReminderPermission() PayPalInvoiceReminderConfigurationReadPermission {
	return PayPalInvoiceReminderConfigurationReadPermission{
		Operation: PayPalInvoiceReminderConfigurationReadOperation, DocumentedScopes: PayPalInvoiceReminderConfigurationReadScopes(),
		ReadOnly: true, OwnerConfirmed: true,
	}
}

func validReminderRaw(id, reminderType string) PayPalInvoiceReminderConfigurationRaw {
	if len(id) < 17 {
		id += strings.Repeat("0", 17-len(id))
	}
	return PayPalInvoiceReminderConfigurationRaw{ID: "RC-" + id[:17], Type: reminderType, Status: "ACTIVE", Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 2}, Repetition: 1}
}

type fakePayPalInvoiceReminderConfigurationReadProvider struct {
	result  PayPalInvoiceReminderConfigurationProviderResult
	err     error
	queries []PayPalInvoiceReminderConfigurationProviderQuery
}

func (provider *fakePayPalInvoiceReminderConfigurationReadProvider) ListInvoiceReminderConfigurations(_ context.Context, query PayPalInvoiceReminderConfigurationProviderQuery) (PayPalInvoiceReminderConfigurationProviderResult, error) {
	provider.queries = append(provider.queries, query)
	return provider.result, provider.err
}
