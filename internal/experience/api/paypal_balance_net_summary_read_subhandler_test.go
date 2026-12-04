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

const paypalBalanceNetSummaryReadBody = `{"from_date":"2026-11-01","to_date":"2026-11-04","locale":"en-US","confirm_read_only_read":true}`

func TestPayPalBalanceNetSummaryReadSubhandlerUsesOwnerBoundaryAndSyntheticProvider(t *testing.T) {
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalBalanceNetSummaryReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/balance-net-summary/read", paypalBalanceNetSummaryReadBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST PayPal balance/net summary in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), `"reconciliation_passed"`) {
			t.Fatalf("unqualified runtime returned synthetic report data: %s", response.Body.String())
		}
	})

	t.Run("qualified synthetic test boundary returns advisory data", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalBalanceNetSummaryReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/balance-net-summary/read", paypalBalanceNetSummaryReadBody))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST PayPal balance/net summary with synthetic test boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("PayPal balance/net-summary security headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalBalanceNetSummaryReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode PayPal balance/net summary: %v", err)
		}
		if !result.SyntheticOnly || !result.ReconciliationPassed || result.Permission.Operation != execution.PayPalBalanceNetSummaryReadOperation ||
			result.Permission.ExactOAuthScope != execution.PayPalBalanceNetSummaryReadScope || result.Permission.Access != "read_only" ||
			result.Permission.ProviderPermissionState != "not_qualified" || len(result.NetActivity) != 2 || result.Receipt.CurrencyCount != 2 ||
			!result.Receipt.SyntheticOnly || !result.Receipt.ReadOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("PayPal balance/net summary response = %+v, want bounded redacted synthetic advisory", result)
		}
		for _, private := range []string{"account_id", "email_address", "debug_id", "access_token", "activity_details"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("PayPal balance/net summary disclosed %q", private)
			}
		}
	})
}

func TestPayPalBalanceNetSummaryReadSubhandlerRequiresConsentAndStrictQuery(t *testing.T) {
	api := paypalBalanceNetSummaryReadAPI{service: execution.NewSyntheticPayPalBalanceNetSummaryReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"from_date":"2026-11-01","to_date":"2026-11-04","locale":"en-US"}`},
		{name: "caller cannot select another scope", body: `{"from_date":"2026-11-01","to_date":"2026-11-04","locale":"en-US","confirm_read_only_read":true,"scope":"https://uri.paypal.com/services/reporting/balances/read"}`},
		{name: "date range too wide", body: `{"from_date":"2026-10-01","to_date":"2026-11-04","locale":"en-US","confirm_read_only_read":true}`},
		{name: "invalid date", body: `{"from_date":"2026-02-30","to_date":"2026-03-01","locale":"en-US","confirm_read_only_read":true}`},
		{name: "invalid locale", body: `{"from_date":"2026-11-01","to_date":"2026-11-04","locale":"English","confirm_read_only_read":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/balance-net-summary/read", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalBalanceNetSummaryReadAPI.read(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalBalanceNetSummaryReadSubhandlerHidesProviderFailure(t *testing.T) {
	api := paypalBalanceNetSummaryReadAPI{service: execution.NewPayPalBalanceNetSummaryReadService(failingPayPalBalanceNetSummaryReadProvider{})}
	response := httptest.NewRecorder()
	api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/balance-net-summary/read", paypalBalanceNetSummaryReadBody))
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "private balance/net summary") {
		t.Fatalf("paypalBalanceNetSummaryReadAPI.read(provider failure) = %d %s, want generic 503", response.Code, response.Body.String())
	}
}

func TestPayPalBalanceNetSummaryReadSubhandlerHidesMalformedProviderResult(t *testing.T) {
	provider := &malformedPayPalBalanceNetSummaryReadProvider{}
	api := paypalBalanceNetSummaryReadAPI{service: execution.NewPayPalBalanceNetSummaryReadService(provider)}
	response := httptest.NewRecorder()
	api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/balance-net-summary/read", paypalBalanceNetSummaryReadBody))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "safe result") {
		t.Fatalf("paypalBalanceNetSummaryReadAPI.read(malformed balance) = %d %s, want generic 503", response.Code, response.Body.String())
	}
	if provider.calls != 1 || strings.Contains(response.Body.String(), "USD") || strings.Contains(response.Body.String(), "receipt") {
		t.Fatalf("malformed balance response disclosed a report or retried: calls %d, body %s", provider.calls, response.Body.String())
	}
}

type malformedPayPalBalanceNetSummaryReadProvider struct{ calls int }

func (provider *malformedPayPalBalanceNetSummaryReadProvider) ReadBalanceNetSummary(context.Context, execution.PayPalBalanceNetSummaryProviderQuery) (execution.PayPalBalanceNetSummaryProviderPage, error) {
	provider.calls++
	reconciled := true
	return execution.PayPalBalanceNetSummaryProviderPage{
		LastRefreshDate:      "2026-11-04",
		ReconciliationPassed: &reconciled,
		BalanceSummary: execution.PayPalBalanceNetSummaryProviderTable{
			Columns: []string{"CURRENCY", "BALANCE"},
			Data:    [][]string{{"USD", "USD"}},
		},
		NetActivity: execution.PayPalBalanceNetSummaryProviderActivity{
			Currencies: []string{"USD"},
			Columns:    []string{"ACTIVITY", "COUNT", "AMOUNT"},
			Activities: []execution.PayPalBalanceNetSummaryProviderCurrencyActivity{
				{NetActivitySum: "125.00", FeeSum: "3.75"},
			},
		},
	}, nil
}

type failingPayPalBalanceNetSummaryReadProvider struct{}

func (failingPayPalBalanceNetSummaryReadProvider) ReadBalanceNetSummary(context.Context, execution.PayPalBalanceNetSummaryProviderQuery) (execution.PayPalBalanceNetSummaryProviderPage, error) {
	return execution.PayPalBalanceNetSummaryProviderPage{}, errors.New("private balance/net summary details: never disclose")
}
