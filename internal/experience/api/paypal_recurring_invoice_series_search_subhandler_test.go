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

func TestPayPalRecurringInvoiceSeriesSearchRouteIsOwnerGatedAndSynthetic(t *testing.T) {
	body := recurringInvoiceSeriesSearchBody("", true, execution.PayPalRecurringInvoiceSeriesSearchScopes())
	t.Run("unqualified owner runtime blocks before local search", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalRecurringInvoiceSeriesSearchRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/search", body))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("recurring search in unqualified runtime = %d %s; want protected 409", response.Code, response.Body.String())
		}
	})

	t.Run("synthetic owner boundary returns a bounded redacted list", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalRecurringInvoiceSeriesSearchRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/search", body))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("recurring search = %d %s; auth calls=%d; want 200 after one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("security headers = %v; want no-store and nosniff", response.Header())
		}
		var result execution.PayPalRecurringInvoiceSeriesSearchResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode recurring search response: %v", err)
		}
		if result.State != "known" || !result.SyntheticOnly || len(result.Series) != 3 || result.PageSize != 10 || !result.MayHaveMore ||
			result.Permission.ProviderPermissionState != "not_qualified" || !result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("recurring search response = %#v; want bounded synthetic read and no provider authority", result)
		}
		for _, private := range []string{"RI-SYNTHSERIES000001", "recipient@example.test", "Synthetic Recipient", "Synthetic service", "Synthetic note", "private-series", "https://api-m.paypal.com"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("recurring search response exposed private raw field %q", private)
			}
		}
	})
}

func TestPayPalRecurringInvoiceSeriesSearchRequiresExactScopeAcknowledgement(t *testing.T) {
	scopes := execution.PayPalRecurringInvoiceSeriesSearchScopes()
	tests := []struct {
		name string
		body string
	}{
		{name: "missing synthetic confirmation", body: recurringInvoiceSeriesSearchBody("", false, scopes)},
		{name: "missing scope acknowledgement", body: recurringInvoiceSeriesSearchBody("", true, nil)},
		{name: "partial scope acknowledgement", body: recurringInvoiceSeriesSearchBody("", true, scopes[:1])},
		{name: "reordered scope acknowledgement", body: recurringInvoiceSeriesSearchBody("", true, []string{scopes[1], scopes[0]})},
		{name: "extra scope acknowledgement", body: recurringInvoiceSeriesSearchBody("", true, append(scopes, "https://uri.paypal.com/services/payouts"))},
		{name: "unexpected authority field", body: `{"confirm_synthetic_read":true,"acknowledge_documented_scopes":["https://uri.paypal.com/services/invoicing/invoices/readwrite","https://uri.paypal.com/services/invoicing/internal"],"scope":"write"}`},
	}
	api := paypalRecurringInvoiceSeriesSearchAPI{service: execution.NewSyntheticPayPalRecurringInvoiceSeriesSearchService()}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.search(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/search", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("search with %s = %d %s; want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalRecurringInvoiceSeriesSearchBindsFilterAndMapsProviderFailureToUnknown(t *testing.T) {
	provider := &fakeRecurringInvoiceSeriesSearchProvider{}
	api := paypalRecurringInvoiceSeriesSearchAPI{service: execution.NewPayPalRecurringInvoiceSeriesSearchService(provider)}
	body := recurringInvoiceSeriesSearchBody("DRAFT", true, execution.PayPalRecurringInvoiceSeriesSearchScopes())
	response := httptest.NewRecorder()
	api.search(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/search", body))
	if response.Code != http.StatusOK || len(provider.queries) != 1 || len(provider.queries[0].Statuses) != 1 || provider.queries[0].Statuses[0] != "DRAFT" || provider.queries[0].Page != 1 || provider.queries[0].PageSize != 10 {
		t.Fatalf("filtered search = %d %s queries=%#v; want exact bounded DRAFT filter", response.Code, response.Body.String(), provider.queries)
	}

	provider.err = errors.New("private transport error")
	response = httptest.NewRecorder()
	api.search(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/search", recurringInvoiceSeriesSearchBody("", true, execution.PayPalRecurringInvoiceSeriesSearchScopes())))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(response.Body.String(), "private transport error") {
		t.Fatalf("provider failure = %d %s; want redacted UNKNOWN", response.Code, response.Body.String())
	}
}

func TestPayPalRecurringInvoiceSeriesSearchRejectsInvalidFilter(t *testing.T) {
	api := paypalRecurringInvoiceSeriesSearchAPI{service: execution.NewSyntheticPayPalRecurringInvoiceSeriesSearchService()}
	response := httptest.NewRecorder()
	api.search(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/search", recurringInvoiceSeriesSearchBody("PAUSED", true, execution.PayPalRecurringInvoiceSeriesSearchScopes())))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid status filter = %d %s; want 400", response.Code, response.Body.String())
	}
}

func recurringInvoiceSeriesSearchBody(status string, confirm bool, scopes []string) string {
	encoded, _ := json.Marshal(paypalRecurringInvoiceSeriesSearchRequest{FilterStatus: status, ConfirmSyntheticRead: confirm, AcknowledgeScopes: scopes})
	return string(encoded)
}

type fakeRecurringInvoiceSeriesSearchProvider struct {
	err     error
	queries []execution.PayPalRecurringInvoiceSeriesProviderQuery
}

func (provider *fakeRecurringInvoiceSeriesSearchProvider) SearchRecurringInvoiceSeries(_ context.Context, query execution.PayPalRecurringInvoiceSeriesProviderQuery) (execution.PayPalRecurringInvoiceSeriesProviderResult, error) {
	query.Statuses = append([]string(nil), query.Statuses...)
	provider.queries = append(provider.queries, query)
	if provider.err != nil {
		return execution.PayPalRecurringInvoiceSeriesProviderResult{}, provider.err
	}
	return execution.PayPalRecurringInvoiceSeriesProviderResult{Series: []execution.PayPalRecurringInvoiceSeriesRaw{{
		ID: "RI-SYNTHSERIES000002", Status: "DRAFT", Plan: execution.PayPalRecurringInvoiceSeriesRawPlan{FrequencyUnit: "WEEK", FrequencyCount: 2, CompletedCycles: 0},
	}}}, nil
}
