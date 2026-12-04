package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalInvoiceReminderConfigurationDetailReadReturnsExactSyntheticProjection(t *testing.T) {
	provider := &fakeReminderConfigurationDetailAPIProvider{raw: apiReminderConfigurationDetailFixture()}
	api := paypalInvoiceReminderConfigurationDetailReadAPI{service: execution.NewPayPalInvoiceReminderConfigurationDetailReadService(provider)}
	response := reminderConfigurationDetailReadRequest(api, reminderConfigurationDetailReadBody(true, execution.PayPalInvoiceReminderConfigurationDetailReadID, execution.PayPalInvoiceReminderConfigurationReadScopes()))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers=%#v", response.Header())
	}
	var result execution.PayPalInvoiceReminderConfigurationDetailReadResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.State != "known" || !result.SyntheticOnly || result.ConfigurationID != execution.PayPalInvoiceReminderConfigurationDetailReadID ||
		result.Permission.ProviderPermissionState != "not_qualified" || result.Configuration.IntervalValue != 2 || !result.Receipt.ReadOnly ||
		!result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Fatalf("result=%#v", result)
	}
	for _, private := range []string{"api-m.sandbox.paypal.com", "replace", "suspend", "resume", "href", "self", "RC-SYNTHREMINDER0002"} {
		if strings.Contains(response.Body.String(), private) {
			t.Errorf("response leaked provider link or unrelated ID %q", private)
		}
	}
	if len(provider.ids) != 1 || provider.ids[0] != execution.PayPalInvoiceReminderConfigurationDetailReadID {
		t.Fatalf("provider IDs=%#v; want fixed exact ID", provider.ids)
	}
}

func TestPayPalInvoiceReminderConfigurationDetailReadRequiresExactIDConsentAndBothScopes(t *testing.T) {
	scopes := execution.PayPalInvoiceReminderConfigurationReadScopes()
	cases := []struct {
		name string
		body string
	}{
		{name: "missing exact confirmation", body: reminderConfigurationDetailReadBody(false, execution.PayPalInvoiceReminderConfigurationDetailReadID, scopes)},
		{name: "wrong ID", body: reminderConfigurationDetailReadBody(true, "RC-SYNTHREMINDER0002", scopes)},
		{name: "missing readwrite", body: reminderConfigurationDetailReadBody(true, execution.PayPalInvoiceReminderConfigurationDetailReadID, scopes[1:])},
		{name: "missing internal", body: reminderConfigurationDetailReadBody(true, execution.PayPalInvoiceReminderConfigurationDetailReadID, scopes[:1])},
		{name: "wrong scope", body: reminderConfigurationDetailReadBody(true, execution.PayPalInvoiceReminderConfigurationDetailReadID, []string{scopes[0], "https://uri.paypal.com/services/payouts"})},
		{name: "reordered scopes", body: reminderConfigurationDetailReadBody(true, execution.PayPalInvoiceReminderConfigurationDetailReadID, []string{scopes[1], scopes[0]})},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakeReminderConfigurationDetailAPIProvider{raw: apiReminderConfigurationDetailFixture()}
			api := paypalInvoiceReminderConfigurationDetailReadAPI{service: execution.NewPayPalInvoiceReminderConfigurationDetailReadService(provider)}
			response := reminderConfigurationDetailReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if len(provider.ids) != 0 {
				t.Fatalf("provider called for invalid request: %#v", provider.ids)
			}
		})
	}
}

func TestPayPalInvoiceReminderConfigurationDetailRouteIsOwnerGatedAndFailuresAreUnknown(t *testing.T) {
	handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
	mux := http.NewServeMux()
	handler.registerPayPalInvoiceReminderConfigurationDetailReadRoutes(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/detail/read",
		reminderConfigurationDetailReadBody(true, execution.PayPalInvoiceReminderConfigurationDetailReadID, execution.PayPalInvoiceReminderConfigurationReadScopes())))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
		t.Fatalf("unqualified owner route=%d %s", response.Code, response.Body.String())
	}

	failing := &fakeReminderConfigurationDetailAPIProvider{err: errors.New("private provider response")}
	api := paypalInvoiceReminderConfigurationDetailReadAPI{service: execution.NewPayPalInvoiceReminderConfigurationDetailReadService(failing)}
	failedRead := reminderConfigurationDetailReadRequest(api, reminderConfigurationDetailReadBody(true, execution.PayPalInvoiceReminderConfigurationDetailReadID, execution.PayPalInvoiceReminderConfigurationReadScopes()))
	if failedRead.Code != http.StatusServiceUnavailable || !strings.Contains(failedRead.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(failedRead.Body.String(), "private provider response") {
		t.Fatalf("failure response=%d %s", failedRead.Code, failedRead.Body.String())
	}
}

func reminderConfigurationDetailReadRequest(api paypalInvoiceReminderConfigurationDetailReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/detail/read", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.read(response, request)
	return response
}

func reminderConfigurationDetailReadBody(confirm bool, configurationID string, scopes []string) string {
	body, _ := json.Marshal(paypalInvoiceReminderConfigurationDetailReadRequest{
		ConfigurationID: configurationID, ConfirmExactRead: confirm, AcknowledgeScopes: scopes,
	})
	return string(body)
}

func apiReminderConfigurationDetailFixture() execution.PayPalInvoiceReminderConfigurationRaw {
	return execution.PayPalInvoiceReminderConfigurationRaw{
		ID: execution.PayPalInvoiceReminderConfigurationDetailReadID, Type: "BEFORE_DUE", Status: "ACTIVE",
		Interval: execution.PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 2}, Repetition: 1,
		Notification: &execution.PayPalInvoiceReminderConfigurationRawNotification{SendToInvoicer: false},
		Metadata:     &execution.PayPalInvoiceReminderConfigurationRawMetadata{CreatedTime: "2026-11-01T10:00:00Z", UpdatedTime: "2026-11-02T10:00:00Z"},
		Links: []execution.PayPalInvoiceReminderConfigurationRawLink{
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001", Rel: "self", Method: "GET"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001", Rel: "replace", Method: "PUT"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001/suspend", Rel: "suspend", Method: "POST"},
			{Href: "https://api-m.sandbox.paypal.com/v2/invoicing/reminders/RC-SYNTHREMINDER0001/resume", Rel: "resume", Method: "POST"},
		},
	}
}

type fakeReminderConfigurationDetailAPIProvider struct {
	ids []string
	raw execution.PayPalInvoiceReminderConfigurationRaw
	err error
}

func (provider *fakeReminderConfigurationDetailAPIProvider) GetInvoiceReminderConfiguration(_ context.Context, id string) (execution.PayPalInvoiceReminderConfigurationRaw, error) {
	provider.ids = append(provider.ids, id)
	return provider.raw, provider.err
}
