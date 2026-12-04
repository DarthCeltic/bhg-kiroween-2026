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

func TestPayPalOrderReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	body := `{"order_id":"SYNTHETICORDER001","confirm_read_only_lookup":true}`
	t.Run("unqualified runtime blocks before lookup", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalOrderReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/orders/show", body))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST PayPal order lookup in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})

	t.Run("qualified test boundary returns redacted local order", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalOrderReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/orders/show", body))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST PayPal order lookup with synthetic test boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("PayPal order lookup security headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalOrderReadResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode PayPal order summary: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalOrderReadOperation ||
			result.Permission.ProviderOperation != execution.PayPalOrderReadEndpoint || result.Permission.ExactOAuthScope != execution.PayPalOrderReadScope ||
			!strings.Contains(result.Permission.ScopeDescription, "broader") || result.Permission.Access != "read_only" ||
			result.Permission.ProviderPermissionState != "not_qualified" || result.Order.Status != "APPROVED" ||
			result.Order.OrderReference == execution.PayPalOrderSyntheticFixtureID || len(result.Order.PurchaseUnits) != 1 ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted ||
			result.Receipt.ProviderWritesAttempted || result.Receipt.Provider != "deterministic_synthetic_fake" {
			t.Fatalf("PayPal order response = %+v, want bounded synthetic redacted summary and no-contact receipt", result)
		}
		for _, private := range []string{"SYNTHETICORDER001", "payer@example.test", "Synthetic Payer Name", "merchant@example.test", "100 Synthetic Road", "private synthetic capture token", "/capture", "payment_source"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("PayPal order API response exposed %q, want raw identifiers, payer/payment data, and actions omitted", private)
			}
		}
	})
}

func TestPayPalOrderReadSubhandlerRequiresConfirmationAndStrictInput(t *testing.T) {
	api := paypalOrderReadAPI{service: execution.NewSyntheticPayPalOrderReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"order_id":"SYNTHETICORDER001"}`},
		{name: "caller cannot choose another OAuth scope", body: `{"order_id":"SYNTHETICORDER001","confirm_read_only_lookup":true,"scope":"https://uri.paypal.com/services/payments/refund"}`},
		{name: "invalid path-like ID", body: `{"order_id":"SYNTHETICORDER001/capture","confirm_read_only_lookup":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/orders/show", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalOrderReadAPI.read(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalOrderReadSubhandlerReturnsSafeNotFoundAndHidesProviderError(t *testing.T) {
	t.Run("unknown valid synthetic identifier returns generic 404", func(t *testing.T) {
		api := paypalOrderReadAPI{service: execution.NewSyntheticPayPalOrderReadService()}
		response := httptest.NewRecorder()
		api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/orders/show", `{"order_id":"OTHERORDER001","confirm_read_only_lookup":true}`))
		if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "SYNTHETICORDER001") {
			t.Fatalf("paypalOrderReadAPI.read(unknown synthetic order) = %d %s, want generic 404", response.Code, response.Body.String())
		}
	})

	t.Run("provider error does not disclose raw detail", func(t *testing.T) {
		api := paypalOrderReadAPI{service: execution.NewPayPalOrderReadService(failingPayPalOrderReadProvider{})}
		response := httptest.NewRecorder()
		api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/orders/show", `{"order_id":"SYNTHETICORDER001","confirm_read_only_lookup":true}`))
		if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "private provider order payload") {
			t.Fatalf("paypalOrderReadAPI.read(provider failure) = %d %s, want generic 503 without raw provider error", response.Code, response.Body.String())
		}
	})
}

type failingPayPalOrderReadProvider struct{}

func (failingPayPalOrderReadProvider) ShowOrder(context.Context, execution.PayPalOrderProviderQuery) (execution.PayPalOrderRaw, error) {
	return execution.PayPalOrderRaw{}, errors.New("private provider order payload: do not disclose")
}
