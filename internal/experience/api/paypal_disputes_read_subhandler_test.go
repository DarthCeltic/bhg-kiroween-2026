package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalDisputesReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime blocks both dispute reads", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalDisputesReadRoutes(mux)
		for _, request := range []struct{ path, body string }{
			{paypalDisputesListRoute, `{"page":1,"confirm_read_only_list":true}`},
			{paypalDisputesShowRoute, `{"dispute_id":"SYNTHETIC-DISPUTE-001","confirm_read_only_show":true}`},
		} {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(request.path, "POST "), request.body))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Errorf("POST %s in unqualified runtime = %d %s, want protected-route 409", request.path, response.Code, response.Body.String())
			}
		}
	})

	t.Run("owner-bound list returns bounded redacted fixtures", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalDisputesReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalDisputesListRoute, "POST "), `{"page":1,"confirm_read_only_list":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic disputes list with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalDisputesHeaders(t, response)
		var result execution.PayPalDisputesListResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic disputes list: %v", err)
		}
		if !result.SyntheticOnly || result.Page != 1 || result.PageSize != execution.PayPalDisputesPageSize ||
			len(result.Items) != execution.PayPalDisputesPageSize || !result.HasMore ||
			result.Permission.Operation != execution.PayPalDisputesListOperation ||
			result.Permission.ProviderOperation != execution.PayPalDisputesListEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalDisputesReadScope ||
			result.Permission.ProviderPermissionState != "not_qualified" || !result.Receipt.ReadOnly ||
			!result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic disputes list response = %+v, want ten bounded fixture rows and unqualified seller-read permission", result)
		}
		for _, private := range []string{"Private Name", "buyer-01@example.test", "seller@example.test", "private label", "private details", "private content", "SYNTHETIC-TRANSACTION-001", "SYNTHETIC-INVOICE-001", "example.test/private-dispute-document", "example.test/paypal", `"messages"`, `"evidence_notes"`, `"action_links"`} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("disputes list API exposed %q, want party, transaction, free-text, evidence and link data omitted", private)
			}
		}
	})

	t.Run("owner-bound detail returns only allowlisted case summary", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalDisputesReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalDisputesShowRoute, "POST "), `{"dispute_id":"SYNTHETIC-DISPUTE-001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic dispute detail with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		assertPayPalDisputesHeaders(t, response)
		var result execution.PayPalDisputesShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode synthetic dispute detail: %v", err)
		}
		if !result.SyntheticOnly || result.Dispute.DisputeID != execution.PayPalDisputesSyntheticFirstID ||
			result.Dispute.Status != "WAITING_FOR_SELLER_RESPONSE" || result.Dispute.SellerResponseDueDate == nil ||
			result.Permission.Operation != execution.PayPalDisputesShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalDisputesShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalDisputesReadScope ||
			result.Permission.ProviderPermissionState != "not_qualified" || !result.Receipt.ReadOnly ||
			result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("synthetic dispute detail response = %+v, want redacted deadline summary and unqualified seller-read permission", result)
		}
		for _, private := range []string{"Private Name", "buyer-01@example.test", "seller@example.test", "private label", "private details", "private content", "SYNTHETIC-TRANSACTION-001", "SYNTHETIC-INVOICE-001", "example.test/private-dispute-document", "example.test/paypal", `"messages"`, `"evidence_notes"`, `"document_urls"`, `"action_links"`} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("disputes detail API exposed %q, want party, communication, evidence and action-link data omitted", private)
			}
		}
	})
}

func TestPayPalDisputesReadSubhandlerDoesNotMountMutationRoutes(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerPayPalDisputesReadRoutes(mux)

	for _, request := range []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/execution/paypal/disputes/SYNTHETIC-DISPUTE-001"},
		{http.MethodPost, "/api/v1/execution/paypal/disputes/SYNTHETIC-DISPUTE-001/provide-evidence"},
		{http.MethodPost, "/api/v1/execution/paypal/disputes/SYNTHETIC-DISPUTE-001/accept-claim"},
	} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(request.method, request.path, strings.NewReader(`{"confirm_read_only_show":true}`)))
		if response.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d %s, want no mutation route mounted", request.method, request.path, response.Code, response.Body.String())
		}
	}
	if authorizer.calls != 0 {
		t.Fatalf("owner authorization calls for absent mutation routes = %d, want zero", authorizer.calls)
	}
}

func TestPayPalDisputesReadSubhandlerRequiresExactInput(t *testing.T) {
	api := paypalDisputesReadAPI{service: execution.NewSyntheticPayPalDisputesReadService()}
	tests := []struct{ name, route, body string }{
		{"missing list confirmation", paypalDisputesListRoute, `{"page":1}`},
		{"caller cannot select scope", paypalDisputesListRoute, `{"page":1,"confirm_read_only_list":true,"scope":"https://uri.paypal.com/services/disputes/update-seller"}`},
		{"caller cannot choose write operation", paypalDisputesListRoute, `{"page":1,"confirm_read_only_list":true,"operation":"paypal.disputes.respond"}`},
		{"page exceeds local cap", paypalDisputesListRoute, `{"page":6,"confirm_read_only_list":true}`},
		{"missing detail confirmation", paypalDisputesShowRoute, `{"dispute_id":"SYNTHETIC-DISPUTE-001"}`},
		{"caller cannot choose write operation for detail", paypalDisputesShowRoute, `{"dispute_id":"SYNTHETIC-DISPUTE-001","confirm_read_only_show":true,"operation":"paypal.disputes.provide-evidence"}`},
		{"non-fixture dispute ID", paypalDisputesShowRoute, `{"dispute_id":"CUSTOM-DISPUTE-001","confirm_read_only_show":true}`},
		{"path-like dispute ID", paypalDisputesShowRoute, `{"dispute_id":"SYNTHETIC-DISPUTE-001/provide-evidence","confirm_read_only_show":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			request := localWriteRequest(http.MethodPost, strings.TrimPrefix(testCase.route, "POST "), testCase.body)
			if testCase.route == paypalDisputesListRoute {
				api.list(response, request)
			} else {
				api.show(response, request)
			}
			if response.Code != http.StatusBadRequest {
				t.Fatalf("disputes sub-handler request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}

func assertPayPalDisputesHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("PayPal Disputes API security headers = %v, want no-store and nosniff", response.Header())
	}
}
