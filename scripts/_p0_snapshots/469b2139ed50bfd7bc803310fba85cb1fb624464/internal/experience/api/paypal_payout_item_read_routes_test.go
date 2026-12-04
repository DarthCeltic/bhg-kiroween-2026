package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestNormalAPIRouterRegistersOwnerGatedSyntheticPayoutItemRead(t *testing.T) {
	body := `{"payout_item_id":"` + execution.PayPalPayoutItemReadID + `","confirm_read_only_show":true,"acknowledge_payout_scope":true}`
	path := "/api/v1/execution/paypal/payouts/item/show"

	t.Run("unqualified owner is denied", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: unpackagedDevelopmentSecurityBoundary()}
		mux := http.NewServeMux()
		registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, path, body))
		if response.Code != http.StatusConflict || authorizer.calls != 0 {
			t.Fatalf("unqualified payout-item read = %d/%d %s; want fail-closed 409 before owner authorization", response.Code, authorizer.calls, response.Body.String())
		}
	})

	t.Run("qualified synthetic owner reaches mounted route", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		mux := http.NewServeMux()
		registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, path, body))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("qualified synthetic payout-item read = %d/%d %s; want owner-authorized synthetic response", response.Code, authorizer.calls, response.Body.String())
		}
		if !containsAll(response.Body.String(), `"synthetic_only":true`, execution.PayPalPayoutItemReadID) {
			t.Fatalf("qualified response does not identify the fixed synthetic item: %s", response.Body.String())
		}
	})
}

func containsAll(value string, expected ...string) bool {
	for _, item := range expected {
		if !strings.Contains(value, item) {
			return false
		}
	}
	return true
}
