package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalTransactionSearchSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	requestBody := validPayPalTransactionSearchRequest(t)

	t.Run("unqualified runtime blocks before search", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalTransactionSearchRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/transactions/search", requestBody))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST PayPal transaction search in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})

	t.Run("qualified test boundary returns local fake receipt", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalTransactionSearchRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/transactions/search", requestBody))
		if response.Code != http.StatusOK {
			t.Fatalf("POST PayPal transaction search with synthetic test owner boundary = %d %s, want 200", response.Code, response.Body.String())
		}
		if authorizer.calls != 1 {
			t.Fatalf("PayPal transaction search owner authorization calls = %d, want 1", authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("PayPal transaction search Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
		}
		var result execution.PayPalTransactionSearchResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode PayPal transaction search response: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalTransactionSearchOperation ||
			result.Permission.ExactOAuthScope != execution.PayPalTransactionSearchScope || result.Permission.Access != "read_only" ||
			result.Permission.ProviderPermissionState != "not_qualified" || len(result.Transactions) == 0 ||
			!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
			result.Receipt.Provider != "deterministic_synthetic_fake" || result.Receipt.MaximumResults != 25 {
			t.Fatalf("PayPal transaction search response = %+v, want bounded fake results and an explicitly unqualified, redacted, no-write receipt", result)
		}
		for _, private := range []string{"SYNTHETIC-TRANSACTION-001", "SYNTHETIC-ACCOUNT-001", "synthetic-payer-one@example.test", "Synthetic Payer One", "Synthetic transaction search sample"} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("PayPal transaction search response exposed %q, want identifiers and payer/free-text fields omitted", private)
			}
		}
	})
}

func TestPayPalTransactionSearchSubhandlerSurfacesIncompleteSyntheticPage(t *testing.T) {
	start := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	requestBody, err := json.Marshal(paypalTransactionSearchRequest{
		StartDate: start, EndDate: start.Add(24 * time.Hour), Limit: 1, ConfirmReadOnlySearch: true,
	})
	if err != nil {
		t.Fatalf("marshal one-row synthetic transaction-search query: %v", err)
	}
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerPayPalTransactionSearchRoutes(mux)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/transactions/search", string(requestBody)))
	if response.Code != http.StatusOK || authorizer.calls != 1 {
		t.Fatalf("one-row synthetic transaction search = %d %s, owner authorizations=%d; want owner-gated 200", response.Code, response.Body.String(), authorizer.calls)
	}
	var result execution.PayPalTransactionSearchResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode incomplete synthetic transaction-search response: %v", err)
	}
	if !result.SyntheticOnly || len(result.Transactions) != 1 || !result.Receipt.HasMore ||
		result.Receipt.MaximumResults != 1 || result.Permission.ProviderPermissionState != "not_qualified" ||
		!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted ||
		result.Receipt.ProviderWritesAttempted {
		t.Fatalf("incomplete synthetic transaction-search result = %+v; want bounded one-row page with has_more and no provider/write qualification", result)
	}
}

func TestPayPalTransactionSearchSubhandlerRequiresExplicitConsentAndStrictQuery(t *testing.T) {
	api := paypalTransactionSearchAPI{service: execution.NewSyntheticPayPalTransactionSearchService()}
	tests := []struct {
		name string
		body string
	}{
		{name: "missing explicit confirmation", body: `{"start_date":"2026-11-01T00:00:00Z","end_date":"2026-11-02T00:00:00Z","limit":25}`},
		{name: "unknown caller scope field", body: `{"start_date":"2026-11-01T00:00:00Z","end_date":"2026-11-02T00:00:00Z","limit":25,"confirm_read_only_search":true,"scope":"https://uri.paypal.com/services/invoicing"}`},
		{name: "range exceeds provider maximum", body: `{"start_date":"2026-10-01T00:00:00Z","end_date":"2026-11-02T00:00:00Z","limit":25,"confirm_read_only_search":true}`},
		{name: "limit exceeds service maximum", body: `{"start_date":"2026-11-01T00:00:00Z","end_date":"2026-11-02T00:00:00Z","limit":26,"confirm_read_only_search":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.search(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/transactions/search", testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("paypalTransactionSearchAPI.search(%s) = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func TestPayPalTransactionSearchSubhandlerHidesProviderErrors(t *testing.T) {
	api := paypalTransactionSearchAPI{service: execution.NewPayPalTransactionSearchService(failingTransactionSearchProvider{})}
	response := httptest.NewRecorder()
	api.search(response, localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/transactions/search", validPayPalTransactionSearchRequest(t)))
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "private provider response") {
		t.Fatalf("paypalTransactionSearchAPI.search(provider failure) = %d %s, want generic 503 without raw provider error", response.Code, response.Body.String())
	}
}

func validPayPalTransactionSearchRequest(t *testing.T) string {
	t.Helper()
	body, err := json.Marshal(paypalTransactionSearchRequest{
		StartDate:             time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC),
		EndDate:               time.Date(2026, time.November, 2, 0, 0, 0, 0, time.UTC),
		Limit:                 25,
		ConfirmReadOnlySearch: true,
	})
	if err != nil {
		t.Fatalf("json.Marshal(valid synthetic transaction-search request) error = %v, want nil", err)
	}
	return string(body)
}

type failingTransactionSearchProvider struct{}

func (failingTransactionSearchProvider) SearchTransactions(context.Context, execution.PayPalTransactionSearchProviderQuery) (execution.PayPalTransactionSearchProviderPage, error) {
	return execution.PayPalTransactionSearchProviderPage{}, errors.New("private provider response: never disclose")
}
