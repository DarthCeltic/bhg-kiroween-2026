package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPayPalInvoiceReminderConfigurationDetailReadReturnsExactSyntheticRedactedProjection(t *testing.T) {
	provider := &fakePayPalInvoiceReminderConfigurationDetailReadProvider{raw: reminderConfigurationDetailFixture()}
	service := NewPayPalInvoiceReminderConfigurationDetailReadService(provider)
	service.now = func() time.Time { return time.Date(2026, 11, 5, 22, 30, 0, 0, time.UTC) }
	result, err := service.Read(context.Background(), validPayPalInvoiceReminderConfigurationDetailReadPermission())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(provider.ids) != 1 || provider.ids[0] != PayPalInvoiceReminderConfigurationDetailReadID {
		t.Fatalf("provider IDs = %#v; want only the fixed synthetic ID", provider.ids)
	}
	if result.State != "known" || !result.SyntheticOnly || result.ConfigurationID != PayPalInvoiceReminderConfigurationDetailReadID ||
		result.Configuration.Type != "BEFORE_DUE" || result.Configuration.Status != "ACTIVE" ||
		result.Configuration.IntervalUnit != "DAY" || result.Configuration.IntervalValue != 2 || result.Configuration.Repetition != 1 ||
		result.Configuration.SendToInvoicer || result.Configuration.CreatedTime != "2026-11-01T10:00:00Z" || result.Configuration.UpdatedTime != "2026-11-02T10:00:00Z" {
		t.Fatalf("result = %#v", result)
	}
	if result.Permission.Operation != PayPalInvoiceReminderConfigurationDetailReadOperation ||
		result.Permission.ProviderOperation != PayPalInvoiceReminderConfigurationDetailReadEndpoint ||
		!equalPayPalInvoiceReminderScopes(result.Permission.DocumentedOAuthScopes, PayPalInvoiceReminderConfigurationReadScopes()) ||
		result.Permission.ProviderPermissionState != "not_qualified" || result.Permission.Access != "read_only" {
		t.Errorf("permission receipt = %#v", result.Permission)
	}
	if result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Errorf("operation receipt = %#v", result.Receipt)
	}
	for name, digest := range map[string]string{"query": result.Receipt.QuerySHA256, "result": result.Receipt.ResultSHA256, "receipt": result.Receipt.ReceiptSHA256} {
		if len(digest) != 64 {
			t.Errorf("%s digest = %q; want SHA-256", name, digest)
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"api-m.sandbox.paypal.com", "replace", "suspend", "resume", "href", "self", "RC-SYNTHREMINDER0002"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("response leaked provider link or unrelated ID %q: %s", private, encoded)
		}
	}
}

func TestPayPalInvoiceReminderConfigurationDetailReadRequiresExactIDScopesAndConfirmation(t *testing.T) {
	base := validPayPalInvoiceReminderConfigurationDetailReadPermission()
	cases := []struct {
		name       string
		permission PayPalInvoiceReminderConfigurationDetailReadPermission
	}{
		{name: "wrong operation", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.Operation = "paypal.invoice.reminder.configuration.update"
			return value
		}()},
		{name: "wrong ID", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.ConfigurationID = "RC-SYNTHREMINDER0002"
			return value
		}()},
		{name: "malformed ID", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.ConfigurationID = "RC-short"
			return value
		}()},
		{name: "missing invoice readwrite", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.DocumentedScopes = value.DocumentedScopes[1:]
			return value
		}()},
		{name: "missing internal", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.DocumentedScopes = value.DocumentedScopes[:1]
			return value
		}()},
		{name: "wrong scope", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.DocumentedScopes[0] = "https://uri.paypal.com/services/invoicing/invoices/read"
			return value
		}()},
		{name: "reordered scopes", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.DocumentedScopes[0], value.DocumentedScopes[1] = value.DocumentedScopes[1], value.DocumentedScopes[0]
			return value
		}()},
		{name: "not read-only", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.ReadOnly = false
			return value
		}()},
		{name: "not owner confirmed", permission: func() PayPalInvoiceReminderConfigurationDetailReadPermission {
			value := base
			value.OwnerConfirmed = false
			return value
		}()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakePayPalInvoiceReminderConfigurationDetailReadProvider{raw: reminderConfigurationDetailFixture()}
			_, err := NewPayPalInvoiceReminderConfigurationDetailReadService(provider).Read(context.Background(), testCase.permission)
			if !errors.Is(err, ErrPayPalInvoiceReminderConfigurationDetailPermission) {
				t.Fatalf("Read() error = %v; want permission failure", err)
			}
			if len(provider.ids) != 0 {
				t.Fatalf("provider called without exact permission: %#v", provider.ids)
			}
		})
	}
}

func TestPayPalInvoiceReminderConfigurationDetailReadFailsClosedOnMalformedOrUnknown(t *testing.T) {
	cases := []struct {
		name string
		fake func() *fakePayPalInvoiceReminderConfigurationDetailReadProvider
		want error
	}{
		{name: "response ID mismatch", fake: func() *fakePayPalInvoiceReminderConfigurationDetailReadProvider {
			raw := reminderConfigurationDetailFixture()
			raw.ID = "RC-SYNTHREMINDER0002"
			return &fakePayPalInvoiceReminderConfigurationDetailReadProvider{raw: raw}
		}, want: ErrPayPalInvoiceReminderConfigurationDetailResult},
		{name: "metadata absent", fake: func() *fakePayPalInvoiceReminderConfigurationDetailReadProvider {
			raw := reminderConfigurationDetailFixture()
			raw.Metadata = nil
			return &fakePayPalInvoiceReminderConfigurationDetailReadProvider{raw: raw}
		}, want: ErrPayPalInvoiceReminderConfigurationDetailResult},
		{name: "bad timestamp", fake: func() *fakePayPalInvoiceReminderConfigurationDetailReadProvider {
			raw := reminderConfigurationDetailFixture()
			raw.Metadata.CreatedTime = "not-a-time"
			return &fakePayPalInvoiceReminderConfigurationDetailReadProvider{raw: raw}
		}, want: ErrPayPalInvoiceReminderConfigurationDetailResult},
		{name: "updated before created", fake: func() *fakePayPalInvoiceReminderConfigurationDetailReadProvider {
			raw := reminderConfigurationDetailFixture()
			raw.Metadata.CreatedTime = "2026-11-03T10:00:00Z"
			return &fakePayPalInvoiceReminderConfigurationDetailReadProvider{raw: raw}
		}, want: ErrPayPalInvoiceReminderConfigurationDetailResult},
		{name: "invalid interval", fake: func() *fakePayPalInvoiceReminderConfigurationDetailReadProvider {
			raw := reminderConfigurationDetailFixture()
			raw.Interval.Value = 8
			return &fakePayPalInvoiceReminderConfigurationDetailReadProvider{raw: raw}
		}, want: ErrPayPalInvoiceReminderConfigurationDetailResult},
		{name: "provider failure", fake: func() *fakePayPalInvoiceReminderConfigurationDetailReadProvider {
			return &fakePayPalInvoiceReminderConfigurationDetailReadProvider{err: errors.New("private provider details")}
		}, want: ErrPayPalInvoiceReminderConfigurationDetailProvider},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewPayPalInvoiceReminderConfigurationDetailReadService(testCase.fake()).Read(context.Background(), validPayPalInvoiceReminderConfigurationDetailReadPermission())
			if !errors.Is(err, testCase.want) {
				t.Fatalf("Read() error = %v; want %v", err, testCase.want)
			}
		})
	}
	provider := &fakePayPalInvoiceReminderConfigurationDetailReadProvider{raw: reminderConfigurationDetailFixture()}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewPayPalInvoiceReminderConfigurationDetailReadService(provider).Read(cancelled, validPayPalInvoiceReminderConfigurationDetailReadPermission())
	if !errors.Is(err, ErrPayPalInvoiceReminderConfigurationDetailProvider) || len(provider.ids) != 0 {
		t.Fatalf("cancelled read error/IDs=%v/%#v; want generic failure before provider call", err, provider.ids)
	}
}

func TestPayPalInvoiceReminderConfigurationDetailQueryDigestBindsExactID(t *testing.T) {
	fixed := payPalInvoiceReminderConfigurationDetailQueryDigest(PayPalInvoiceReminderConfigurationDetailReadID)
	if fixed == payPalInvoiceReminderConfigurationDetailQueryDigest("RC-SYNTHREMINDER0002") {
		t.Fatal("query digest did not bind the exact configuration ID")
	}
	if !payPalInvoiceReminderConfigIDPattern.MatchString(PayPalInvoiceReminderConfigurationDetailReadID) || len(PayPalInvoiceReminderConfigurationDetailReadID) != 20 {
		t.Fatal("fixed synthetic reminder ID does not match the documented 20-character RC ID format")
	}
}

func validPayPalInvoiceReminderConfigurationDetailReadPermission() PayPalInvoiceReminderConfigurationDetailReadPermission {
	return PayPalInvoiceReminderConfigurationDetailReadPermission{
		Operation: PayPalInvoiceReminderConfigurationDetailReadOperation, ConfigurationID: PayPalInvoiceReminderConfigurationDetailReadID,
		DocumentedScopes: PayPalInvoiceReminderConfigurationReadScopes(), ReadOnly: true, OwnerConfirmed: true,
	}
}

func reminderConfigurationDetailFixture() PayPalInvoiceReminderConfigurationRaw {
	return PayPalInvoiceReminderConfigurationRaw{
		ID: PayPalInvoiceReminderConfigurationDetailReadID, Type: "BEFORE_DUE", Status: "ACTIVE",
		Interval: PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 2}, Repetition: 1,
		Notification: &PayPalInvoiceReminderConfigurationRawNotification{SendToInvoicer: false},
		Metadata:     &PayPalInvoiceReminderConfigurationRawMetadata{CreatedTime: "2026-11-01T10:00:00Z", UpdatedTime: "2026-11-02T10:00:00Z"},
		Links: []PayPalInvoiceReminderConfigurationRawLink{
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001", Rel: "self", Method: "GET"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001", Rel: "replace", Method: "PUT"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001/suspend", Rel: "suspend", Method: "POST"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001/resume", Rel: "resume", Method: "POST"},
		},
	}
}

type fakePayPalInvoiceReminderConfigurationDetailReadProvider struct {
	ids []string
	raw PayPalInvoiceReminderConfigurationRaw
	err error
}

func (provider *fakePayPalInvoiceReminderConfigurationDetailReadProvider) GetInvoiceReminderConfiguration(_ context.Context, id string) (PayPalInvoiceReminderConfigurationRaw, error) {
	provider.ids = append(provider.ids, id)
	return provider.raw, provider.err
}
