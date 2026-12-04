package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalReferencedPayoutReadSubhandlerRequiresTrustedOwnerAuthorization(t *testing.T) {
	body := referencedPayoutReadBody(execution.PayPalReferencedPayoutItemID, true, true)
	t.Run("renderer confirmation cannot replace missing owner authentication", func(t *testing.T) {
		handler := &Handler{}
		mux := http.NewServeMux()
		handler.registerPayPalReferencedPayoutReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalReferencedPayoutItemShowPath, body))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST without qualified owner authorization = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "synthetic_only") || strings.Contains(response.Body.String(), execution.PayPalReferencedPayoutItemID) {
			t.Errorf("unauthorized response = %s, want no detail data", response.Body.String())
		}
	})

	t.Run("owner action denial blocks despite renderer confirmations", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary(), err: errors.New("physical owner verification absent")}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalReferencedPayoutReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalReferencedPayoutItemShowPath, body))
		if response.Code != http.StatusConflict || authorizer.calls != 1 {
			t.Fatalf("POST with owner-action denial = %d %s, auth calls %d; want 409 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if strings.Contains(response.Body.String(), "synthetic_only") {
			t.Errorf("denied response = %s, want no read result", response.Body.String())
		}
	})
}

func TestPayPalReferencedPayoutReadSubhandlerReturnsRedactedSyntheticResultAfterOwnerAuthorization(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalReferencedPayoutItemShowPath,
		referencedPayoutReadBody(execution.PayPalReferencedPayoutItemID, true, true)))
	if response.Code != http.StatusOK || authorizer.calls != 1 {
		t.Fatalf("POST with qualified test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
	}
	if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("response headers = %v, want no-store and nosniff", response.Header())
	}
	var result execution.PayPalReferencedPayoutShowResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode referenced-payout response: %v", err)
	}
	if !result.SyntheticOnly || result.Item.PayoutItemID != execution.PayPalReferencedPayoutItemID || result.Item.Status != "COMPLETED" ||
		result.Permission.ProviderPermissionState != "not_qualified" || !result.Permission.OwnerConfirmed ||
		result.Permission.Operation != execution.PayPalReferencedPayoutItemShowOperation ||
		result.Permission.ExactOAuthScope != execution.PayPalReferencedPayoutItemReadScope ||
		!result.Receipt.ReadOnly || !result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted ||
		result.Receipt.Provider != "deterministic_synthetic_fake" {
		t.Fatalf("response = %+v, want owner-verified synthetic read with unqualified provider permission and no external calls", result)
	}
	for _, private := range []string{
		"SYNTHETIC-CAPTURE-PRIVATE-001", "private-payout-transaction", "private-payee-destination", "private-payee-id",
		"synthetic-payee@example.test", "Synthetic Private Payee", "private note", "private provider error", "private diagnostic", "/release",
	} {
		if strings.Contains(response.Body.String(), private) {
			t.Errorf("response leaked raw fixture field %q", private)
		}
	}
}

func TestPayPalReferencedPayoutMutationRoutesAreNotMounted(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)

	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/execution/paypal/referenced-payouts/item/create"},
		{http.MethodPost, "/api/v1/execution/paypal/referenced-payouts/item/release"},
		{http.MethodPatch, "/api/v1/execution/paypal/referenced-payouts/item/SYNTHETIC-REFERENCED-PAYOUT-ITEM-001"},
	} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(route.method, route.path, `{}`))
		if response.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d %s, want no referenced-payout mutation route mounted", route.method, route.path, response.Code, response.Body.String())
		}
	}
	if authorizer.calls != 0 {
		t.Fatalf("owner authorization calls for absent referenced-payout mutations = %d, want zero", authorizer.calls)
	}
}

func TestPayPalReferencedPayoutReadSubhandlerRequiresFixedItemAndBothConsents(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "wrong item", body: referencedPayoutReadBody("SYNTHETIC-REFERENCED-PAYOUT-ITEM-002", true, true)},
		{name: "missing exact read confirmation", body: referencedPayoutReadBody(execution.PayPalReferencedPayoutItemID, false, true)},
		{name: "missing scope acknowledgement", body: referencedPayoutReadBody(execution.PayPalReferencedPayoutItemID, true, false)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
			handler := &Handler{ownerActionAuthorizer: authorizer}
			mux := http.NewServeMux()
			handler.registerPayPalReferencedPayoutReadRoutes(mux)
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalReferencedPayoutItemShowPath, testCase.body))
			if response.Code != http.StatusBadRequest || authorizer.calls != 1 {
				t.Fatalf("POST %s = %d %s; auth calls %d, want 400 after owner auth", testCase.name, response.Code, response.Body.String(), authorizer.calls)
			}
			if strings.Contains(response.Body.String(), `"item"`) {
				t.Errorf("invalid request response = %s, want no item result", response.Body.String())
			}
		})
	}
}

func TestPayPalReferencedPayoutReadSubhandlerRejectsExtraOrDuplicateFieldsAndWrongMethod(t *testing.T) {
	authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
	handler := &Handler{ownerActionAuthorizer: authorizer}
	mux := http.NewServeMux()
	handler.registerPayPalReferencedPayoutReadRoutes(mux)
	for _, body := range []string{
		`{"payout_item_id":"SYNTHETIC-REFERENCED-PAYOUT-ITEM-001","confirm_exact_read":true,"acknowledge_read_scope":true,"provider_url":"https://api-m.paypal.com"}`,
		`{"payout_item_id":"SYNTHETIC-REFERENCED-PAYOUT-ITEM-001","confirm_exact_read":true,"confirm_exact_read":false,"acknowledge_read_scope":true}`,
	} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, paypalReferencedPayoutItemShowPath, body))
		if response.Code != http.StatusBadRequest {
			t.Errorf("POST with untrusted extra/duplicate fields = %d %s, want 400", response.Code, response.Body.String())
		}
	}
	wrongMethod := httptest.NewRecorder()
	mux.ServeHTTP(wrongMethod, localWriteRequest(http.MethodGet, paypalReferencedPayoutItemShowPath, ""))
	if wrongMethod.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET referenced-payout detail = %d, want 405", wrongMethod.Code)
	}
}

func referencedPayoutReadBody(itemID string, confirmRead, acknowledgeScope bool) string {
	body, _ := json.Marshal(paypalReferencedPayoutShowRequest{
		PayoutItemID: itemID, ConfirmExactRead: confirmRead, AcknowledgeScope: acknowledgeScope,
	})
	return string(body)
}
