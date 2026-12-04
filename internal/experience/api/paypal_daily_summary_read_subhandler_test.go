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

const paypalDailySummaryReadBody = `{"from_date":"2026-11-01","to_date":"2026-11-04","locale":"en-US","confirm_read_only_read":true}`

func TestPayPalDailySummaryReadSubhandlerUsesOwnerBoundaryAndSyntheticProvider(t *testing.T) {
	t.Run("unqualified runtime blocks", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalDailySummaryReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/daily-summary/read", paypalDailySummaryReadBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST PayPal daily-summary read in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), `"currencies"`) {
			t.Fatalf("unqualified runtime returned synthetic report data: %s", response.Body.String())
		}
	})

	t.Run("qualified test boundary returns bounded synthetic summary", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalDailySummaryReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/daily-summary/read", paypalDailySummaryReadBody))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST PayPal daily-summary read with synthetic test boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("PayPal daily-summary response security headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalDailySummaryReadResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode PayPal daily-summary response: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalDailySummaryReadOperation ||
			result.Permission.ExactOAuthScope != execution.PayPalDailySummaryReadScope || result.Permission.Access != "read_only" ||
			result.Permission.ProviderPermissionState != "not_qualified" || len(result.Currencies) != 2 || result.Receipt.ResultRows != 3 ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted ||
			result.Receipt.ProviderWritesAttempted || result.Receipt.Provider != "deterministic_synthetic_fake" {
			t.Fatalf("PayPal daily-summary response = %+v, want bounded synthetic data and unqualified read permission", result)
		}
		for _, private := range []string{"SYNTHETIC-PRIVATE-ACCOUNT", "account_id", "access_token", "debug_id"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("PayPal daily-summary response disclosed %q", private)
			}
		}
	})
}

func TestPayPalDailySummaryReadSubhandlerRequiresConsentAndStrictRequest(t *testing.T) {
	api := paypalDailySummaryReadAPI{service: execution.NewSyntheticPayPalDailySummaryReadService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"from_date":"2026-11-01","to_date":"2026-11-04","locale":"en-US"}`},
		{name: "caller cannot select another scope", body: `{"from_date":"2026-11-01","to_date":"2026-11-04","locale":"en-US","confirm_read_only_read":true,"scope":"https://uri.paypal.com/services/reporting/search/read"}`},
		{name: "date range too wide", body: `{"from_date":"2026-10-01","to_date":"2026-11-04","locale":"en-US","confirm_read_only_read":true}`},
		{name: "invalid calendar date", body: `{"from_date":"2026-02-30","to_date":"2026-03-01","locale":"en-US","confirm_read_only_read":true}`},
		{name: "invalid locale", body: `{"from_date":"2026-11-01","to_date":"2026-11-04","locale":"en-UnitedStates","confirm_read_only_read":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/daily-summary/read", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalDailySummaryReadAPI.read(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalDailySummaryReadSubhandlerHidesProviderErrors(t *testing.T) {
	api := paypalDailySummaryReadAPI{service: execution.NewPayPalDailySummaryReadService(failingPayPalDailySummaryReadProvider{})}
	response := httptest.NewRecorder()
	api.read(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/reporting/daily-summary/read", paypalDailySummaryReadBody))
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "private daily summary") {
		t.Fatalf("paypalDailySummaryReadAPI.read(provider failure) = %d %s, want generic 503 without provider details", response.Code, response.Body.String())
	}
}

type failingPayPalDailySummaryReadProvider struct{}

func (failingPayPalDailySummaryReadProvider) ReadDailySummary(context.Context, execution.PayPalDailySummaryProviderQuery) (execution.PayPalDailySummaryProviderPage, error) {
	return execution.PayPalDailySummaryProviderPage{}, errors.New("private daily summary details: never disclose")
}
