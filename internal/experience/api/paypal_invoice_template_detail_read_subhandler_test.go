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

func TestPayPalInvoiceTemplateDetailReadReturnsSafeExactSyntheticProjection(t *testing.T) {
	provider := &fakeInvoiceTemplateDetailAPIProvider{raw: apiInvoiceTemplateDetailFixture()}
	api := paypalInvoiceTemplateDetailReadAPI{service: execution.NewPayPalInvoiceTemplateDetailReadService(provider)}
	response := invoiceTemplateDetailReadRequest(api, invoiceTemplateDetailReadBody(true, execution.PayPalInvoiceTemplateDetailReadTemplateID, true))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("security headers=%#v", response.Header())
	}
	var result execution.PayPalInvoiceTemplateDetailReadResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.State != "known" || !result.SyntheticOnly || result.TemplateID != execution.PayPalInvoiceTemplateDetailReadTemplateID ||
		result.Template.CurrencyCode != "USD" || result.Template.PaymentTerm != "NET_30" || result.Permission.ProviderPermissionState != "not_qualified" ||
		result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
		t.Fatalf("result=%#v", result)
	}
	for _, private := range []string{"Private synthetic template name", "private-merchant@example.test", "100 Synthetic Road", "private payment credential", "private.invalid", "replace", "delete"} {
		if strings.Contains(response.Body.String(), private) {
			t.Errorf("API response leaked %q", private)
		}
	}
	if len(provider.queries) != 1 || provider.queries[0] != (execution.PayPalInvoiceTemplateDetailProviderQuery{TemplateID: execution.PayPalInvoiceTemplateDetailReadTemplateID}) {
		t.Fatalf("provider query=%#v; want exact fixed synthetic template ID", provider.queries)
	}
}

func TestPayPalInvoiceTemplateDetailReadRequiresExactIDConsentAndScope(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "missing exact confirmation", body: invoiceTemplateDetailReadBody(false, execution.PayPalInvoiceTemplateDetailReadTemplateID, true)},
		{name: "missing scope acknowledgement", body: invoiceTemplateDetailReadBody(true, execution.PayPalInvoiceTemplateDetailReadTemplateID, false)},
		{name: "wrong template ID", body: invoiceTemplateDetailReadBody(true, "TEMP-19V05281TU309413B", true)},
		{name: "default alias is not selected", body: invoiceTemplateDetailReadBody(true, "@default", true)},
		{name: "malformed template ID", body: invoiceTemplateDetailReadBody(true, "TEMP-short", true)},
		{name: "wrong scope field", body: `{"template_id":"TEMP-BHG2026SYNTH00001","confirm_exact_read":true,"acknowledge_exact_scope":true,"scope":"https://uri.paypal.com/services/invoicing/invoices/readwrite"}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &fakeInvoiceTemplateDetailAPIProvider{raw: apiInvoiceTemplateDetailFixture()}
			api := paypalInvoiceTemplateDetailReadAPI{service: execution.NewPayPalInvoiceTemplateDetailReadService(provider)}
			response := invoiceTemplateDetailReadRequest(api, testCase.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if len(provider.queries) != 0 {
				t.Fatalf("provider called for invalid request: %#v", provider.queries)
			}
		})
	}
}

func TestPayPalInvoiceTemplateDetailRouteRemainsOwnerGatedAndUnknownIsRedacted(t *testing.T) {
	t.Run("unqualified owner boundary denies before returning data", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalInvoiceTemplateDetailReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-templates/detail/read", invoiceTemplateDetailReadBody(true, execution.PayPalInvoiceTemplateDetailReadTemplateID, true)))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("unqualified route status/body=%d %s", response.Code, response.Body.String())
		}
	})

	failing := &fakeInvoiceTemplateDetailAPIProvider{err: errors.New("private provider response")}
	api := paypalInvoiceTemplateDetailReadAPI{service: execution.NewPayPalInvoiceTemplateDetailReadService(failing)}
	response := invoiceTemplateDetailReadRequest(api, invoiceTemplateDetailReadBody(true, execution.PayPalInvoiceTemplateDetailReadTemplateID, true))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), `"state":"UNKNOWN"`) || strings.Contains(response.Body.String(), "private provider response") {
		t.Fatalf("unknown status/body=%d %s", response.Code, response.Body.String())
	}
}

func invoiceTemplateDetailReadRequest(api paypalInvoiceTemplateDetailReadAPI, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-templates/detail/read", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	api.read(response, request)
	return response
}

func invoiceTemplateDetailReadBody(confirm bool, templateID string, acknowledge bool) string {
	body, _ := json.Marshal(paypalInvoiceTemplateDetailReadRequest{TemplateID: templateID, ConfirmExactRead: confirm, AcknowledgeScope: acknowledge})
	return string(body)
}

func apiInvoiceTemplateDetailFixture() execution.PayPalInvoiceTemplateDetailRaw {
	return execution.PayPalInvoiceTemplateDetailRaw{
		TemplateID: execution.PayPalInvoiceTemplateDetailReadTemplateID, Name: "Private synthetic template name", Description: "private template description",
		DefaultTemplate: false, CurrencyCode: "USD", PaymentTerm: "NET_30", AllowTip: false,
		TaxInclusive: false, TaxCalculatedAfterDiscount: true, AllowPartialPayment: false, ShowAdditionalItemFields: true,
		InvoicerName: "Synthetic Business Contact", InvoicerEmail: "private-merchant@example.test", InvoicerAddress: "100 Synthetic Road",
		InvoicerPhone: "+1-555-0100", InvoicerTaxID: "SYNTHETIC-TAX-ID", LogoURL: "https://private.invalid/logo.png",
		RecipientName: "Synthetic Recipient", RecipientEmail: "private-recipient@example.test", RecipientAddress: "2 Synthetic Lane",
		RecipientPhone: "+1-555-0101", Memo: "private memo", Note: "private note", TermsAndConditions: "private terms",
		ServiceAgreement: "private agreement", PaymentCredential: "private payment credential", AttachmentURLs: []string{"https://private.invalid/attachment"},
		MutationLinks: []execution.PayPalInvoiceTemplateDetailRawLink{{Href: "/template", Rel: "replace", Method: "PUT"}, {Href: "/template", Rel: "delete", Method: "DELETE"}},
	}
}

type fakeInvoiceTemplateDetailAPIProvider struct {
	queries []execution.PayPalInvoiceTemplateDetailProviderQuery
	raw     execution.PayPalInvoiceTemplateDetailRaw
	err     error
}

func (provider *fakeInvoiceTemplateDetailAPIProvider) GetInvoiceTemplate(_ context.Context, query execution.PayPalInvoiceTemplateDetailProviderQuery) (execution.PayPalInvoiceTemplateDetailRaw, error) {
	provider.queries = append(provider.queries, query)
	return provider.raw, provider.err
}
