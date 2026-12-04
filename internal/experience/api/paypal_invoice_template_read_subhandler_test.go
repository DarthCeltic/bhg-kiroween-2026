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

func TestPayPalInvoiceTemplateReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	body := `{"page":1,"confirm_read_only_list":true}`
	t.Run("unqualified runtime blocks before listing", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalInvoiceTemplateReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-templates/list", body))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST PayPal invoice-template list in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})

	t.Run("qualified test boundary returns redacted fake list", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalInvoiceTemplateReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-templates/list", body))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST PayPal invoice-template list with synthetic owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("PayPal invoice-template list security headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalInvoiceTemplateList
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode PayPal invoice-template list: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalInvoiceTemplateReadOperation ||
			result.Permission.ProviderOperation != execution.PayPalInvoiceTemplateReadEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalInvoiceTemplateReadScope || result.Permission.Access != "read_only" ||
			result.Permission.ProviderPermissionState != "not_qualified" || len(result.Templates) != execution.PayPalInvoiceTemplateReadPageSize ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted ||
			result.Receipt.ProviderWritesAttempted || result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.HasMore {
			t.Fatalf("PayPal invoice-template response = %+v, want bounded synthetic metadata and unqualified no-contact read receipt", result)
		}
		for _, private := range []string{"SYNTHETIC-TEMPLATE-001", "Synthetic invoice template 01", "merchant-one@example.test", "100 Synthetic Road", "+1-555-0100"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("PayPal invoice-template list exposed %q, want IDs, names, and merchant contact metadata redacted", private)
			}
		}
	})
}

func TestPayPalInvoiceTemplateReadSubhandlerRequiresConsentAndStrictQuery(t *testing.T) {
	api := paypalInvoiceTemplateReadAPI{service: execution.NewSyntheticPayPalInvoiceTemplateReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"page":1}`},
		{name: "caller cannot select another OAuth scope", body: `{"page":1,"confirm_read_only_list":true,"scope":"https://uri.paypal.com/services/invoicing/invoices/readwrite"}`},
		{name: "page above account-template bound", body: `{"page":6,"confirm_read_only_list":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.list(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-templates/list", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalInvoiceTemplateReadAPI.list(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalInvoiceTemplateReadSubhandlerHidesProviderErrors(t *testing.T) {
	api := paypalInvoiceTemplateReadAPI{service: execution.NewPayPalInvoiceTemplateReadService(failingPayPalInvoiceTemplateReadProvider{})}
	response := httptest.NewRecorder()
	api.list(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/invoice-templates/list", `{"confirm_read_only_list":true}`))
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "private template provider response") {
		t.Fatalf("paypalInvoiceTemplateReadAPI.list(provider failure) = %d %s, want generic 503 without raw provider error", response.Code, response.Body.String())
	}
}

type failingPayPalInvoiceTemplateReadProvider struct{}

func (failingPayPalInvoiceTemplateReadProvider) ListInvoiceTemplates(context.Context, execution.PayPalInvoiceTemplateProviderQuery) (execution.PayPalInvoiceTemplateProviderPage, error) {
	return execution.PayPalInvoiceTemplateProviderPage{}, errors.New("private template provider response: never disclose")
}
