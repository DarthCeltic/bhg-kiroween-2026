package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestNormalAPIRouterRegistersOwnerGatedSyntheticPayoutItemsList(t *testing.T) {
	body := `{"batch_id":"` + execution.PayPalPayoutItemsListBatchID + `","confirm_read_only_list":true,"acknowledge_payout_scope":true}`
	path := "/api/v1/execution/paypal/payouts/items/list"

	t.Run("unqualified owner is denied", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: unpackagedDevelopmentSecurityBoundary()}
		mux := http.NewServeMux()
		registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, path, body))
		if response.Code != http.StatusConflict || authorizer.calls != 0 {
			t.Fatalf("unqualified payout-items list = %d/%d %s; want fail-closed 409 before owner authorization", response.Code, authorizer.calls, response.Body.String())
		}
	})

	t.Run("qualified synthetic owner reaches mounted route", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		mux := http.NewServeMux()
		registerAPIRoutes(mux, &Handler{ownerActionAuthorizer: authorizer})
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, path, body))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("qualified synthetic payout-items list = %d/%d %s; want owner-authorized synthetic response", response.Code, authorizer.calls, response.Body.String())
		}
		if !containsAll(response.Body.String(), `"synthetic_only":true`, execution.PayPalPayoutItemsListBatchID, `"status":"SUCCESS"`) {
			t.Fatalf("qualified response does not show the fixed synthetic batch and payout item: %s", response.Body.String())
		}
	})
}
