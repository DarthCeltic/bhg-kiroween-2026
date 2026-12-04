//go:build windows

package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

type payPalOperationProofNoNetworkTransport struct{ calls int }

func (transport *payPalOperationProofNoNetworkTransport) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return nil, errors.New("network access is disabled in this synthetic route test")
}

func TestPayPalOperationProofPrepareUsesProtectedOwnerRouteAndFailsClosedBeforeNetwork(t *testing.T) {
	for _, name := range []string{"BHG_PAYPAL_ENV", "BHG_PAYPAL_CLIENT_ID", "BHG_PAYPAL_CLIENT_SECRET", "BHG_PAYPAL_REDIRECT_URI"} {
		t.Setenv(name, "")
	}
	t.Setenv("BHG_PAYPAL_ENV_FILE", t.TempDir()+"\\missing.env")
	previousClient := http.DefaultClient
	transport := &payPalOperationProofNoNetworkTransport{}
	http.DefaultClient = &http.Client{Transport: transport}
	t.Cleanup(func() { http.DefaultClient = previousClient })

	runtime := newProtectedCompositionRuntime(t)
	readiness, err := runtime.qualification.Readiness(context.Background())
	if err != nil {
		t.Fatalf("PayPal qualification readiness: %v", err)
	}
	if readiness.Ready || !containsPayPalOperationProofBlocker(readiness.Blockers, "same_user_process_isolation_not_qualified") {
		t.Fatalf("ordinary PayPal qualification readiness = %+v; want default-closed readiness", readiness)
	}

	sessionID := syntheticOwnerSessionCookie(t, runtime)
	session, err := runtime.ownerAuth.ResolveOwnerSession(context.Background(), sessionID)
	if err != nil || session.SessionID() != sessionID || session.OwnerID() == "" {
		t.Fatalf("service Manager.ResolveOwnerSession() = owner %q session %q, error %v; want the exact live synthetic session", session.OwnerID(), session.SessionID(), err)
	}
	body := strings.NewReader(`{"confirm_synthetic_accounts":true,"draft":{"invoicer_email":"sb-bhgmerchant71@business.example.com","recipient_email":"sb-bhgbuyer71@personal.example.com"}}`)
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/paypal/operation-proofs/plans", body)
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", api.PackagedUIOrigin)
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: serviceOwnerSessionCookieName, Value: sessionID})
	request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(
		request.Context(), verifiedtransport.PackagedBrokerPipeClient{PID: 9317, PackageFamily: "DarthCeltic.BHG_synthetic"},
	))
	response := httptest.NewRecorder()
	runtime.api.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "current protected Sandbox identity") {
		t.Fatalf("protected operation-proof prepare = %d %s; want fail-closed 409 for missing protected seller/app/read evidence", response.Code, response.Body.String())
	}
	if transport.calls != 0 {
		t.Fatalf("operation-proof prepare made %d outbound HTTP requests; want zero before protected credentials/evidence and exact owner action", transport.calls)
	}
}

func containsPayPalOperationProofBlocker(blockers []string, want string) bool {
	for _, blocker := range blockers {
		if blocker == want {
			return true
		}
	}
	return false
}
