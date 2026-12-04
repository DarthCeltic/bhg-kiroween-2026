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

func TestPayPalRecurringInvoiceSeriesReadReturnsBoundedRedactedSyntheticDetail(t *testing.T) {
	provider := &fakeRecurringInvoiceSeriesDetailAPIProvider{}
	api := paypalRecurringInvoiceSeriesReadAPI{service: execution.NewPayPalRecurringInvoiceSeriesReadService(provider)}
	response := recurringInvoiceSeriesReadRequest(api, recurringInvoiceSeriesReadBody("RI-BHG1SYNTHETIC0001", true, execution.PayPalRecurringInvoiceSeriesReadScopes()))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers = %#v", response.Header())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["state"] != "known" || result["synthetic_only"] != true || result["series_id"] != "RI-BHG1SYNTHETIC0001" || result["status"] != "ACTIVE" {
		t.Fatalf("response = %#v", result)
	}
	encoded := response.Body.String()
	for _, private := range []string{"private-recipient@example.test", "Synthetic Recipient", "Synthetic item", "ITEM-PRIVATE", "private note", "private terms", "private memo", "api-m.sandbox.paypal.com/private", "activate", "cancel", "delete"} {
		if strings.Contains(encoded, private) {
			t.Errorf("response leaked private or mutation-link data %q", private)
		}
	}
	if len(provider.queries) != 1 || provider.queries[0].SeriesID != "RI-BHG1SYNTHETIC0001" {
		t.Fatalf("provider calls = %#v", provider.queries)
	}
}

func TestPayPalRecurringInvoiceSeriesReadRequiresExactScopeAcknowledgement(t *testing.T) {
	scopes := execution.PayPalRecurringInvoiceSeriesReadScopes()
	cases := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: recurringInvoiceSeriesReadBody("RI-BHG1SYNTHETIC0001", false, scopes)},
		{name: "only invoice read scope", body: recurringInvoiceSeriesReadBody("RI-BHG1SYNTHETIC0001", true, []string{"https://uri.paypal.com/services/invoicing/invoices/read"})},
		{name: "missing internal scope", body: recurringInvoiceSeriesReadBody("RI-BHG1SYNTHETIC0001", true, scopes[:1])},
		{name: "extra scope", body: recurringInvoiceSeriesReadBody("RI-BHG1SYNTHETIC0001", true, append(scopes, "https://uri.paypal.com/services/payouts"))},
		{name: "reordered scopes", body: recurringInvoiceSeriesReadBody("RI-BHG1SYNTHETIC0001", true, []string{scopes[1], scopes[0]})},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakeRecurringInvoiceSeriesDetailAPIProvider{}
			api := paypalRecurringInvoiceSeriesReadAPI{service: execution.NewPayPalRecurringInvoiceSeriesReadService(provider)}
			response := recurringInvoiceSeriesReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called without exact confirmation: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalRecurringInvoiceSeriesReadRejectsBadIDAndUnexpectedFields(t *testing.T) {
	provider := &fakeRecurringInvoiceSeriesDetailAPIProvider{}
	api := paypalRecurringInvoiceSeriesReadAPI{service: execution.NewPayPalRecurringInvoiceSeriesReadService(provider)}
	badID := recurringInvoiceSeriesReadRequest(api, recurringInvoiceSeriesReadBody("RI-BAD", true, execution.PayPalRecurringInvoiceSeriesReadScopes()))
	if badID.Code != http.StatusBadRequest {
		t.Fatalf("bad id status = %d body=%s", badID.Code, badID.Body.String())
	}
	scopes, _ := json.Marshal(execution.PayPalRecurringInvoiceSeriesReadScopes())
	body := `{"series_id":"RI-BHG1SYNTHETIC0001","confirm_synthetic_read":true,"acknowledge_documented_scopes":` + string(scopes) + `,"mode":"live"}`
	extra := recurringInvoiceSeriesReadRequest(api, body)
	if extra.Code != http.StatusBadRequest {
		t.Fatalf("unexpected field status = %d body=%s", extra.Code, extra.Body.String())
	}
	if len(provider.queries) != 0 {
		t.Fatalf("provider called for malformed request: %#v", provider.queries)
	}
}

func TestPayPalRecurringInvoiceSeriesReadMapsAmbiguousAndProviderFailuresToUnknown(t *testing.T) {
	cases := []struct {
		name     string
		provider *fakeRecurringInvoiceSeriesDetailAPIProvider
	}{
		{name: "not found", provider: &fakeRecurringInvoiceSeriesDetailAPIProvider{err: execution.ErrPayPalRecurringInvoiceSeriesReadNotFound}},
		{name: "provider error", provider: &fakeRecurringInvoiceSeriesDetailAPIProvider{err: errors.New("private provider detail")}},
		{name: "mismatched id", provider: &fakeRecurringInvoiceSeriesDetailAPIProvider{mismatchID: true}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			api := paypalRecurringInvoiceSeriesReadAPI{service: execution.NewPayPalRecurringInvoiceSeriesReadService(testCase.provider)}
			response := recurringInvoiceSeriesReadRequest(api, recurringInvoiceSeriesReadBody("RI-BHG1SYNTHETIC0001", true, execution.PayPalRecurringInvoiceSeriesReadScopes()))
			if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"state":"UNKNOWN"`) {
				t.Fatalf("status/body = %d %s; want UNKNOWN", response.Code, response.Body.String())
			}
			if strings.Contains(response.Body.String(), "private provider detail") {
				t.Fatal("provider detail leaked to response")
			}
		})
	}
}

func recurringInvoiceSeriesReadRequest(api paypalRecurringInvoiceSeriesReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/recurring-invoices/show", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.read(response, request)
	return response
}

func recurringInvoiceSeriesReadBody(seriesID string, confirm bool, scopes []string) string {
	body, _ := json.Marshal(paypalRecurringInvoiceSeriesReadRequest{SeriesID: seriesID, ConfirmSyntheticRead: confirm, AcknowledgeScopes: scopes})
	return string(body)
}

type fakeRecurringInvoiceSeriesDetailAPIProvider struct {
	queries    []execution.PayPalRecurringInvoiceSeriesDetailProviderQuery
	err        error
	mismatchID bool
}

func (provider *fakeRecurringInvoiceSeriesDetailAPIProvider) GetRecurringInvoiceSeries(_ context.Context, query execution.PayPalRecurringInvoiceSeriesDetailProviderQuery) (execution.PayPalRecurringInvoiceSeriesDetailProviderResult, error) {
	provider.queries = append(provider.queries, query)
	if provider.err != nil {
		return execution.PayPalRecurringInvoiceSeriesDetailProviderResult{}, provider.err
	}
	seriesID := query.SeriesID
	if provider.mismatchID {
		seriesID = "RI-BHG1SYNTHETIC0002"
	}
	totalCycles := 12
	return execution.PayPalRecurringInvoiceSeriesDetailProviderResult{Series: execution.PayPalRecurringInvoiceSeriesDetailRaw{
		ID: seriesID, Status: "ACTIVE", FrequencyUnit: "MONTH", FrequencyCount: 1,
		StartDate: "2026-01-20", TotalCycles: &totalCycles, CompletedCycles: 3, NextOccurrenceDate: "2026-12-01",
		CurrencyCode: "USD", Amount: "12.00", CreatedAt: "2026-01-20T09:55:09Z", UpdatedAt: "2026-11-01T12:00:00Z",
		RecipientNames: []string{"Synthetic Recipient"}, RecipientEmails: []string{"private-recipient@example.test"},
		ItemNames: []string{"Synthetic item"}, ItemIDs: []string{"ITEM-PRIVATE"}, Notes: "private note",
		TermsAndConditions: "private terms", Memo: "private memo",
		Links: []execution.PayPalRecurringInvoiceSeriesDetailRawLink{{Href: "https://api-m.sandbox.paypal.com/private", Rel: "cancel", Method: "POST"}},
	}}, nil
}
