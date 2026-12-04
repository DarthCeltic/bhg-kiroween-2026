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

func TestPayPalBalanceReadSubhandlerUsesOwnerBoundaryAndSyntheticProvider(t *testing.T) {
	body := `{"currency_code":"usd","confirm_read_only_read":true}`
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalBalanceReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/balances/read", body))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST PayPal balance read in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})

	t.Run("qualified test boundary returns redacted fake snapshot", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalBalanceReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/balances/read", body))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST PayPal balance read with synthetic test boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("PayPal balance read security headers = %v, want no-store and nosniff", response.Header())
		}
		var snapshot execution.PayPalBalanceSnapshot
		if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
			t.Fatalf("decode PayPal balance snapshot: %v", err)
		}
		if !snapshot.SyntheticOnly || snapshot.Permission.Operation != execution.PayPalBalanceReadOperation ||
			snapshot.Permission.ExactOAuthScope != execution.PayPalBalanceReadScope || snapshot.Permission.Access != "read_only" ||
			snapshot.Permission.ProviderPermissionState != "not_qualified" || len(snapshot.Balances) != 1 ||
			snapshot.Balances[0].CurrencyCode != "USD" || !snapshot.Receipt.ReadOnly || !snapshot.Receipt.SyntheticOnly ||
			snapshot.Receipt.ExternalProviderContacted || snapshot.Receipt.ProviderWritesAttempted || snapshot.Receipt.Provider != "deterministic_synthetic_fake" {
			t.Fatalf("PayPal balance response = %+v, want bounded redacted synthetic snapshot and unqualified permission", snapshot)
		}
		for _, private := range []string{"SYNTHETIC-BALANCE-ACCOUNT-001", "account_id"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("PayPal balance response disclosed %q, want no account identifiers", private)
			}
		}
	})
}

func TestPayPalBalanceReadSubhandlerRequiresConsentAndRejectsUnknownScope(t *testing.T) {
	api := paypalBalanceReadAPI{service: execution.NewSyntheticPayPalBalanceReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"currency_code":"USD"}`},
		{name: "caller cannot select a different scope", body: `{"currency_code":"USD","confirm_read_only_read":true,"scope":"https://uri.paypal.com/services/reporting/search/read"}`},
		{name: "invalid currency", body: `{"currency_code":"US1","confirm_read_only_read":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/balances/read", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalBalanceReadAPI.read(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalBalanceReadSubhandlerHidesProviderErrors(t *testing.T) {
	api := paypalBalanceReadAPI{service: execution.NewPayPalBalanceReadService(failingPayPalBalanceReadProvider{})}
	response := httptest.NewRecorder()
	api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/balances/read", `{"confirm_read_only_read":true}`))
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "private balance response") {
		t.Fatalf("paypalBalanceReadAPI.read(provider failure) = %d %s, want generic 503 without provider details", response.Code, response.Body.String())
	}
}

type failingPayPalBalanceReadProvider struct{}

func (failingPayPalBalanceReadProvider) ReadBalances(context.Context, execution.PayPalBalanceReadProviderQuery) (execution.PayPalBalanceProviderPage, error) {
	return execution.PayPalBalanceProviderPage{}, errors.New("private balance response: never disclose")
}
