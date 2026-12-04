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

func TestPayPalInvoiceReminderConfigurationReadRouteIsOwnerGatedAndSynthetic(t *testing.T) {
	body := reminderConfigurationReadBody("", true, execution.PayPalInvoiceReminderConfigurationReadScopes())
	t.Run("unqualified owner runtime blocks before fake list", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalInvoiceReminderConfigurationReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/list", body))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("reminder config read in unqualified runtime = %d %s, want protected 409", response.Code, response.Body.String())
		}
	})

	t.Run("synthetic owner boundary receives a bounded redacted list", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalInvoiceReminderConfigurationReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/list", body))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("reminder config read = %d %s; auth calls=%d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("security headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalInvoiceReminderConfigurationList
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode reminder config list: %v", err)
		}
		if result.State != "known" || !result.SyntheticOnly || len(result.Configurations) != execution.PayPalInvoiceReminderConfigurationMaxResults ||
			result.Permission.ProviderPermissionState != "not_qualified" || !result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted || result.Receipt.MaximumResults != 2 {
			t.Fatalf("reminder config response = %#v; want bounded synthetic read and no provider authority", result)
		}
		for _, private := range []string{"RC-SYNTHREMINDER0001", "RC-SYNTHREMINDER0002", "https://api-m.paypal.com", "merchantEmails", "merchantAddresses"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("reminder config response exposed raw provider field %q", private)
			}
		}
	})
}

func TestPayPalInvoiceReminderConfigurationReadRequiresExactScopeAcknowledgement(t *testing.T) {
	scopes := execution.PayPalInvoiceReminderConfigurationReadScopes()
	tests := []struct {
		name string
		body string
	}{
		{name: "missing synthetic confirmation", body: reminderConfigurationReadBody("", false, scopes)},
		{name: "missing scope acknowledgement", body: reminderConfigurationReadBody("", true, nil)},
		{name: "partial scope acknowledgement", body: reminderConfigurationReadBody("", true, scopes[:1])},
		{name: "reordered scope acknowledgement", body: reminderConfigurationReadBody("", true, []string{scopes[1], scopes[0]})},
		{name: "extra scope acknowledgement", body: reminderConfigurationReadBody("", true, append(scopes, "https://uri.paypal.com/services/payouts"))},
		{name: "unknown authority field", body: `{"confirm_synthetic_read":true,"acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/readwrite","https://uri.paypal.com/services/invoicing/internal"],"scope":"write"}`},
	}
	api := paypalInvoiceReminderConfigurationReadAPI{service: execution.NewSyntheticPayPalInvoiceReminderConfigurationReadService()}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.list(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/list", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("reminder list with %s = %d %s; want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalInvoiceReminderConfigurationReadBindsFilterAndFailsUnknown(t *testing.T) {
	provider := &fakeInvoiceReminderConfigurationReadProvider{result: execution.PayPalInvoiceReminderConfigurationProviderResult{Configurations: []execution.PayPalInvoiceReminderConfigurationRaw{
		{ID: "RC-SYNTHREMINDER0001", Type: "BEFORE_DUE", Status: "ACTIVE", Interval: execution.PayPalInvoiceReminderConfigurationRawInterval{Unit: "DAY", Value: 2}, Repetition: 1},
	}}}
	api := paypalInvoiceReminderConfigurationReadAPI{service: execution.NewPayPalInvoiceReminderConfigurationReadService(provider)}
	body := reminderConfigurationReadBody("BEFORE_DUE", true, execution.PayPalInvoiceReminderConfigurationReadScopes())
	response := httptest.NewRecorder()
	api.list(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/list", body))
	if response.Code != http.StatusOK || len(provider.queries) != 1 || provider.queries[0].Type != "BEFORE_DUE" {
		t.Fatalf("filtered reminder read = %d %s queries=%#v; want exact filter", response.Code, response.Body.String(), provider.queries)
	}

	provider.err = errors.New("secret provider transport detail")
	response = httptest.NewRecorder()
	api.list(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/list", reminderConfigurationReadBody("", true, execution.PayPalInvoiceReminderConfigurationReadScopes())))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(response.Body.String(), "secret provider transport detail") {
		t.Fatalf("provider failure = %d %s; want redacted UNKNOWN", response.Code, response.Body.String())
	}
}

func TestPayPalInvoiceReminderConfigurationReadRejectsInvalidFilter(t *testing.T) {
	api := paypalInvoiceReminderConfigurationReadAPI{service: execution.NewSyntheticPayPalInvoiceReminderConfigurationReadService()}
	response := httptest.NewRecorder()
	api.list(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-reminder-configurations/list", reminderConfigurationReadBody("DUE_NOW", true, execution.PayPalInvoiceReminderConfigurationReadScopes())))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid reminder filter = %d %s; want 400", response.Code, response.Body.String())
	}
}

func reminderConfigurationReadBody(filter string, confirm bool, scopes []string) string {
	encoded, _ := json.Marshal(paypalInvoiceReminderConfigurationReadRequest{
		FilterType: filter, ConfirmSyntheticRead: confirm, AcknowledgeScopes: scopes,
	})
	return string(encoded)
}

type fakeInvoiceReminderConfigurationReadProvider struct {
	result  execution.PayPalInvoiceReminderConfigurationProviderResult
	err     error
	queries []execution.PayPalInvoiceReminderConfigurationProviderQuery
}

func (provider *fakeInvoiceReminderConfigurationReadProvider) ListInvoiceReminderConfigurations(_ context.Context, query execution.PayPalInvoiceReminderConfigurationProviderQuery) (execution.PayPalInvoiceReminderConfigurationProviderResult, error) {
	provider.queries = append(provider.queries, query)
	return provider.result, provider.err
}
