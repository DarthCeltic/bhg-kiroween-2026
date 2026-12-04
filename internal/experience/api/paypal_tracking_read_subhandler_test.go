package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func TestPayPalTrackingReadSubhandlerIsOwnerVerifiedAndSyntheticOnly(t *testing.T) {
	t.Run("unqualified runtime rejects the route", func(t *testing.T) {
		handler := &Handler{ownerActionAuthorizer: NewUnqualifiedWindowsServiceOwnerActionAuthorizer()}
		mux := http.NewServeMux()
		handler.registerPayPalTrackingReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalTrackingShowRoute, "POST "),
			`{"tracker_id":"SYNTHETICTXN001-SYNTHETICTRACK001","confirm_read_only_show":true}`))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
			t.Fatalf("POST synthetic tracker in unqualified runtime = %d %s, want protected-route 409", response.Code, response.Body.String())
		}
	})
	t.Run("owner-bound route returns allowlisted summary", func(t *testing.T) {
		authorizer := &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}
		handler := &Handler{ownerActionAuthorizer: authorizer}
		mux := http.NewServeMux()
		handler.registerPayPalTrackingReadRoutes(mux)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalTrackingShowRoute, "POST "),
			`{"tracker_id":"SYNTHETICTXN001-SYNTHETICTRACK001","confirm_read_only_show":true}`))
		if response.Code != http.StatusOK || authorizer.calls != 1 {
			t.Fatalf("POST synthetic tracker with test owner boundary = %d %s; auth calls %d, want 200 and one owner check", response.Code, response.Body.String(), authorizer.calls)
		}
		if response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("tracking response headers = %v, want no-store and nosniff", response.Header())
		}
		var result execution.PayPalTrackingShowResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode tracking detail: %v", err)
		}
		if !result.SyntheticOnly || result.Permission.Operation != execution.PayPalTrackingShowOperation ||
			result.Permission.ProviderOperation != execution.PayPalTrackingShowEndpoint ||
			result.Permission.ExactOAuthScope != execution.PayPalTrackingReadScope ||
			result.Permission.ProviderPermissionState != "not_qualified" ||
			result.Tracking.TrackerID != execution.PayPalTrackingSyntheticLabel ||
			result.Receipt.Provider != "deterministic_synthetic_fake" || !result.Receipt.ReadOnly ||
			!result.Receipt.SyntheticOnly || result.Receipt.ExternalProviderContacted || result.Receipt.ProviderWritesAttempted {
			t.Fatalf("tracking API response = %+v, want synthetic-only read and no provider contact", result)
		}
		for _, private := range []string{
			"SYNTHETICTXN001", "SYNTHETICTRACK001", "synthetic private free text", "SYNTHETIC-POSTAGE-PRIVATE", "SYNTHETIC-ACCOUNT-PRIVATE",
			"tracking.example.test", "synthetic provider metadata", "example.test/private-tracker", "notify_buyer", "links",
		} {
			if strings.Contains(response.Body.String(), private) {
				t.Errorf("tracking API exposed %q", private)
			}
		}
	})
}

func TestPayPalTrackingReadSubhandlerRequiresExactSyntheticInput(t *testing.T) {
	api := paypalTrackingReadAPI{service: execution.NewSyntheticPayPalTrackingReadService()}
	cases := []struct {
		name string
		body string
	}{
		{name: "missing confirmation", body: `{"tracker_id":"SYNTHETICTXN001-SYNTHETICTRACK001"}`},
		{name: "caller cannot choose operation", body: `{"tracker_id":"SYNTHETICTXN001-SYNTHETICTRACK001","confirm_read_only_show":true,"operation":"paypal.shipping.trackers.create"}`},
		{name: "caller cannot select scope", body: `{"tracker_id":"SYNTHETICTXN001-SYNTHETICTRACK001","confirm_read_only_show":true,"scope":"https://uri.paypal.com/services/shipping/trackers/readwrite"}`},
		{name: "real tracker ID", body: `{"tracker_id":"REALTXN001-REALTRACK001","confirm_read_only_show":true}`},
		{name: "path-like tracker ID", body: `{"tracker_id":"SYNTHETICTXN001-SYNTHETICTRACK001/tracker","confirm_read_only_show":true}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.show(response, localWriteRequest(http.MethodPost, strings.TrimPrefix(paypalTrackingShowRoute, "POST "), testCase.body))
			if response.Code != http.StatusBadRequest {
				t.Fatalf("tracking subhandler request %q = %d %s, want 400", testCase.name, response.Code, response.Body.String())
			}
		})
	}
}
