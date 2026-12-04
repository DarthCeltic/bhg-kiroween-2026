package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalWebhookEventDetailReadReturnsOnlyRedactedSyntheticMetadata(t *testing.T) {
	service := NewSyntheticPayPalWebhookEventDetailReadService()
	service.now = func() time.Time { return time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), PayPalWebhookEventDetailReadQuery{SyntheticAlias: "SYNTHETIC-EVENT-001"}, validPayPalWebhookEventDetailReadPermission())
	if err != nil {
		t.Fatalf("Read(synthetic event detail) error = %v, want nil", err)
	}
	if !result.SyntheticOnly || result.Event.SyntheticAlias != "SYNTHETIC-EVENT-001" || result.Event.EventType != "PAYMENT.CAPTURE.COMPLETED" ||
		result.Event.ResourceType != "capture" || result.Event.EventVersion != "1.0" || result.Event.ResourceVersion != "2.0" ||
		!result.Event.PayloadRedacted || len(result.Event.ResourceSHA256) != 64 {
		t.Fatalf("event detail = %+v, want bounded synthetic metadata and a payload digest", result.Event)
	}
	if result.Permission.Operation != PayPalWebhookEventDetailReadOperation || result.Permission.Endpoint != PayPalWebhookEventDetailReadEndpoint ||
		result.Permission.ExactOAuthScope != PayPalWebhookEventDetailReadScope || result.Permission.ScopeCapability != "broader_write_capable_scope" ||
		result.Permission.ProviderPermissionState != "not_qualified" || !result.Permission.BroadScopeAcknowledged {
		t.Fatalf("permission disclosure = %+v, want exact broad scope and unqualified provider permission", result.Permission)
	}
	if result.Receipt.ProviderAttempts != 1 || result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.PayloadRedacted ||
		!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Fatalf("detail receipt = %+v, want single offline read with no provider contact or writes", result.Receipt)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal event detail: %v", err)
	}
	for _, private := range []string{"SYNTHETICEVENT001", "SYNTHETIC-CAPTURE-001", "125.00", "synthetic fixture only", "Synthetic fixture summary", "paypal-provider.invalid", "access_token"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("event detail disclosed %q: %s", private, encoded)
		}
	}
	resource := []byte(`{"id":"SYNTHETIC-CAPTURE-001","amount":{"value":"125.00","currency_code":"USD"},"note":"synthetic fixture only"}`)
	digest := sha256.Sum256(resource)
	if result.Event.ResourceSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("resource digest = %q, want exact synthetic fixture digest %q", result.Event.ResourceSHA256, hex.EncodeToString(digest[:]))
	}
}

func TestPayPalWebhookEventDetailReadRequiresExactPermissionAndFixedAlias(t *testing.T) {
	permission := validPayPalWebhookEventDetailReadPermission()
	tests := []struct {
		name       string
		permission PayPalWebhookEventDetailReadPermission
		alias      string
		wantErr    error
	}{
		{name: "wrong operation", permission: PayPalWebhookEventDetailReadPermission{ExactOAuthScope: PayPalWebhookEventDetailReadScope, ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}, alias: "SYNTHETIC-EVENT-001", wantErr: ErrPayPalWebhookEventDetailPermission},
		{name: "wrong scope", permission: PayPalWebhookEventDetailReadPermission{Operation: permission.Operation, ExactOAuthScope: "https://uri.paypal.com/services/invoicing/read", ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}, alias: "SYNTHETIC-EVENT-001", wantErr: ErrPayPalWebhookEventDetailPermission},
		{name: "not read only", permission: PayPalWebhookEventDetailReadPermission{Operation: permission.Operation, ExactOAuthScope: permission.ExactOAuthScope, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true}, alias: "SYNTHETIC-EVENT-001", wantErr: ErrPayPalWebhookEventDetailPermission},
		{name: "missing synthetic confirmation", permission: PayPalWebhookEventDetailReadPermission{Operation: permission.Operation, ExactOAuthScope: permission.ExactOAuthScope, ReadOnly: true, AcknowledgeBroadWriteCapableScope: true}, alias: "SYNTHETIC-EVENT-001", wantErr: ErrPayPalWebhookEventDetailPermission},
		{name: "missing broad scope acknowledgement", permission: PayPalWebhookEventDetailReadPermission{Operation: permission.Operation, ExactOAuthScope: permission.ExactOAuthScope, ReadOnly: true, SyntheticReadConfirmed: true}, alias: "SYNTHETIC-EVENT-001", wantErr: ErrPayPalWebhookEventDetailPermission},
		{name: "unknown fixture alias", permission: permission, alias: "SYNTHETIC-EVENT-999", wantErr: ErrPayPalWebhookEventDetailQuery},
		{name: "provider ID is not an accepted alias", permission: permission, alias: "SYNTHETICEVENT001", wantErr: ErrPayPalWebhookEventDetailQuery},
		{name: "path injection rejected", permission: permission, alias: "SYNTHETIC-EVENT-001/../resend", wantErr: ErrPayPalWebhookEventDetailQuery},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalWebhookEventDetailReadProvider{record: validPayPalWebhookEventDetailProviderRecord()}
			_, err := NewPayPalWebhookEventDetailReadService(provider).Read(context.Background(), PayPalWebhookEventDetailReadQuery{SyntheticAlias: testCase.alias}, testCase.permission)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("Read(permission=%+v, alias=%q) error = %v, want %v", testCase.permission, testCase.alias, err, testCase.wantErr)
			}
			if testCase.wantErr == ErrPayPalWebhookEventDetailPermission || testCase.wantErr == ErrPayPalWebhookEventDetailQuery {
				if provider.calls != 0 {
					t.Errorf("provider calls = %d, want zero before permission/alias rejection", provider.calls)
				}
			}
		})
	}
}

func TestPayPalWebhookEventDetailReadRejectsCorruptAndUnboundedRecords(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*PayPalWebhookEventDetailProviderRecord)
	}{
		{name: "wrong provider ID", mutate: func(record *PayPalWebhookEventDetailProviderRecord) { record.ID = "OTHER-SYNTHETIC-ID" }},
		{name: "invalid timestamp", mutate: func(record *PayPalWebhookEventDetailProviderRecord) { record.CreateTime = "not a timestamp" }},
		{name: "free text event type", mutate: func(record *PayPalWebhookEventDetailProviderRecord) {
			record.EventType = "notify owner@example.invalid"
		}},
		{name: "bad version", mutate: func(record *PayPalWebhookEventDetailProviderRecord) { record.ResourceVersion = "latest; resend" }},
		{name: "corrupt resource json", mutate: func(record *PayPalWebhookEventDetailProviderRecord) { record.Resource = json.RawMessage(`{"id":`) }},
		{name: "non-object resource", mutate: func(record *PayPalWebhookEventDetailProviderRecord) { record.Resource = json.RawMessage(`"payload"`) }},
		{name: "oversized resource", mutate: func(record *PayPalWebhookEventDetailProviderRecord) {
			record.Resource = json.RawMessage(`{"content":"` + strings.Repeat("x", PayPalWebhookEventDetailMaxPayload) + `"}`)
		}},
		{name: "too many top-level fields", mutate: func(record *PayPalWebhookEventDetailProviderRecord) {
			fields := make([]string, 65)
			for i := range fields {
				fields[i] = `"field` + string(rune('A'+i%26)) + string(rune('A'+i/26)) + `":true`
			}
			record.Resource = json.RawMessage("{" + strings.Join(fields, ",") + "}")
		}},
		{name: "oversized summary", mutate: func(record *PayPalWebhookEventDetailProviderRecord) {
			record.Summary = strings.Repeat("s", PayPalWebhookEventDetailMaxSummary+1)
		}},
		{name: "invalid related link", mutate: func(record *PayPalWebhookEventDetailProviderRecord) { record.Links[0].Method = "POST /resend" }},
		{name: "too many related links", mutate: func(record *PayPalWebhookEventDetailProviderRecord) {
			record.Links = make([]PayPalWebhookEventProviderLink, PayPalWebhookEventDetailMaxLinks+1)
			for i := range record.Links {
				record.Links[i] = PayPalWebhookEventProviderLink{Href: "https://paypal-provider.invalid/action", Rel: "self", Method: "GET"}
			}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			record := validPayPalWebhookEventDetailProviderRecord()
			testCase.mutate(&record)
			provider := &fakePayPalWebhookEventDetailReadProvider{record: record}
			_, err := NewPayPalWebhookEventDetailReadService(provider).Read(context.Background(), PayPalWebhookEventDetailReadQuery{SyntheticAlias: "SYNTHETIC-EVENT-001"}, validPayPalWebhookEventDetailReadPermission())
			if !errors.Is(err, ErrPayPalWebhookEventDetailResult) || provider.calls != 1 {
				t.Fatalf("Read(malformed provider record) error = %v after %d calls, want result error after one read", err, provider.calls)
			}
		})
	}
}

func TestPayPalWebhookEventDetailReadFailsClosedOnProviderErrorOrCancelledContext(t *testing.T) {
	provider := &fakePayPalWebhookEventDetailReadProvider{err: errors.New("private provider error")}
	_, err := NewPayPalWebhookEventDetailReadService(provider).Read(context.Background(), PayPalWebhookEventDetailReadQuery{SyntheticAlias: "SYNTHETIC-EVENT-001"}, validPayPalWebhookEventDetailReadPermission())
	if !errors.Is(err, ErrPayPalWebhookEventDetailProvider) || provider.calls != 1 {
		t.Fatalf("Read(provider error) = %v after %d calls, want generic error after one call", err, provider.calls)
	}

	provider = &fakePayPalWebhookEventDetailReadProvider{record: validPayPalWebhookEventDetailProviderRecord()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = NewPayPalWebhookEventDetailReadService(provider).Read(ctx, PayPalWebhookEventDetailReadQuery{SyntheticAlias: "SYNTHETIC-EVENT-001"}, validPayPalWebhookEventDetailReadPermission())
	if !errors.Is(err, ErrPayPalWebhookEventDetailProvider) || provider.calls != 0 {
		t.Fatalf("Read(cancelled context) = %v after %d calls, want fail closed before provider", err, provider.calls)
	}
}

func validPayPalWebhookEventDetailReadPermission() PayPalWebhookEventDetailReadPermission {
	return PayPalWebhookEventDetailReadPermission{
		Operation: PayPalWebhookEventDetailReadOperation, ExactOAuthScope: PayPalWebhookEventDetailReadScope,
		ReadOnly: true, SyntheticReadConfirmed: true, AcknowledgeBroadWriteCapableScope: true,
	}
}

func validPayPalWebhookEventDetailProviderRecord() PayPalWebhookEventDetailProviderRecord {
	return PayPalWebhookEventDetailProviderRecord{
		ID: "SYNTHETICEVENT001", CreateTime: "2026-11-03T10:15:00Z", ResourceType: "capture",
		EventType: "PAYMENT.CAPTURE.COMPLETED", EventVersion: "1.0", ResourceVersion: "2.0",
		Summary:  "Synthetic detail fixture summary; sensitive-looking fields stay hidden.",
		Resource: json.RawMessage(`{"id":"SYNTHETIC-CAPTURE-001","amount":"125.00","note":"private-synthetic-route"}`),
		Links:    []PayPalWebhookEventProviderLink{{Href: "https://paypal-provider.invalid/synthetic/action", Rel: "self", Method: "GET"}},
	}
}

type fakePayPalWebhookEventDetailReadProvider struct {
	record PayPalWebhookEventDetailProviderRecord
	err    error
	calls  int
}

func (provider *fakePayPalWebhookEventDetailReadProvider) GetWebhookEvent(_ context.Context, eventID string) (PayPalWebhookEventDetailProviderRecord, error) {
	provider.calls++
	if eventID != "SYNTHETICEVENT001" {
		return PayPalWebhookEventDetailProviderRecord{}, ErrPayPalWebhookEventDetailQuery
	}
	return provider.record, provider.err
}
