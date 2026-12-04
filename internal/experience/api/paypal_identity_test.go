package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

type fakePayPalIdentityLinker struct {
	snapshot        execution.PayPalSandboxAccountIdentitySnapshot
	snapshotErr     error
	start           execution.PayPalSandboxIdentityLinkStart
	startErr        error
	status          execution.PayPalSandboxAccountIdentityStatus
	completeErr     error
	snapshotCalls   int
	startCalls      int
	completeCalls   int
	cancelCalls     int
	lastState       string
	lastCode        string
	lastCancelState string
	pendingState    string
	pendingSession  string
}

func (f *fakePayPalIdentityLinker) Snapshot(context.Context) (execution.PayPalSandboxAccountIdentitySnapshot, error) {
	f.snapshotCalls++
	return f.snapshot, f.snapshotErr
}

func (f *fakePayPalIdentityLinker) Begin(context.Context) (execution.PayPalSandboxIdentityLinkStart, error) {
	f.startCalls++
	return f.start, f.startErr
}

func (f *fakePayPalIdentityLinker) BeginForOwnerSession(ctx context.Context, _ string) (execution.PayPalSandboxIdentityLinkStart, error) {
	return f.Begin(ctx)
}

func (f *fakePayPalIdentityLinker) PendingOwnerSessionID(state string) (string, bool) {
	return f.pendingSession, f.pendingSession != "" && f.pendingState == state
}

func (f *fakePayPalIdentityLinker) Complete(_ context.Context, state, code string) (execution.PayPalSandboxAccountIdentityStatus, error) {
	f.completeCalls++
	f.lastState, f.lastCode = state, code
	if f.pendingState == state {
		f.pendingState, f.pendingSession = "", ""
	}
	return f.status, f.completeErr
}

func (f *fakePayPalIdentityLinker) Cancel(state string) {
	f.cancelCalls++
	f.lastCancelState = state
	if f.pendingState == state {
		f.pendingState, f.pendingSession = "", ""
	}
}

func TestPayPalIdentitySnapshotIsReadOnlyAndRedacted(t *testing.T) {
	identity := &fakePayPalIdentityLinker{snapshot: execution.PayPalSandboxAccountIdentitySnapshot{
		Configured: true, RedirectConfigured: true,
		CallbackURL: "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback",
		Status: &execution.PayPalSandboxAccountIdentityStatus{
			CheckID: "pai_00000000000000000000000000000000", CheckedAt: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
			AccountReference: "acct-0123456789abcdef", AccountType: "BUSINESS", VerifiedAccount: true, EvidenceSHA256: strings.Repeat("a", 64),
		},
	}}
	handler := newPayPalIdentityTestHandler(identity)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || identity.snapshotCalls != 1 || identity.startCalls != 0 || identity.completeCalls != 0 {
		t.Fatalf("identity GET status/calls = %d/%d/%d/%d, want 200/1/0/0", response.Code, identity.snapshotCalls, identity.startCalls, identity.completeCalls)
	}
	var snapshot execution.PayPalSandboxAccountIdentitySnapshot
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode identity snapshot: %v", err)
	}
	if !snapshot.Configured || !snapshot.RedirectConfigured || snapshot.Status == nil || snapshot.Status.AccountType != "BUSINESS" || snapshot.Status.AccountReference != "acct-0123456789abcdef" {
		t.Fatalf("identity snapshot = %#v, want configured and redacted status", snapshot)
	}
	for _, forbidden := range []string{"user_id", "access_token", "refresh_token", "email", "scope", "account_fingerprint"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Errorf("identity snapshot contains forbidden field %q: %s", forbidden, response.Body.String())
		}
	}
}

func TestPayPalIdentitySnapshotReportsQuarantineAndActiveCallback(t *testing.T) {
	callbackURL := "http://127.0.0.1:57984/api/v1/execution/paypal/sandbox-account-identity/callback"
	identity := &fakePayPalIdentityLinker{snapshot: execution.PayPalSandboxAccountIdentitySnapshot{
		CallbackURL: callbackURL, LedgerQuarantined: true,
	}}
	handler := newPayPalIdentityTestHandler(identity)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var snapshot execution.PayPalSandboxAccountIdentitySnapshot
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode quarantined identity snapshot: %v", err)
	}
	if response.Code != http.StatusOK || !snapshot.LedgerQuarantined || snapshot.CallbackURL != callbackURL || snapshot.Status != nil {
		t.Fatalf("quarantined identity response = %d/%#v, want quarantine, callback %q, and no receipt", response.Code, snapshot, callbackURL)
	}
}

func TestPayPalWebRoutesCannotStartOrConsumeBrokerIdentityFlow(t *testing.T) {
	state := strings.Repeat("a", 64)
	identity := &fakePayPalIdentityLinker{pendingState: state, pendingSession: "synthetic-owner-session", start: execution.PayPalSandboxIdentityLinkStart{
		AuthorizationURL: "https://www.sandbox.paypal.com/connect?client_id=synthetic&state=opaque",
		CallbackURL:      "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback",
	}}
	handler := newPayPalIdentityTestHandler(identity)
	broker := verifiedtransport.PackagedBrokerPipeClient{PID: 4567, PackageFamily: "DarthCeltic.BHG_synthetic"}
	start := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/sandbox-account-identity/start", `{"owner_consented":true}`)
	start = start.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(start.Context(), broker))
	startResponse := httptest.NewRecorder()
	handler.ServeHTTP(startResponse, start)
	if startResponse.Code != http.StatusConflict || identity.startCalls != 0 || strings.Contains(startResponse.Body.String(), "authorization_url") {
		t.Fatalf("legacy WebView start status/calls/body = %d/%d/%s, want conflict, no linker call, and no OAuth URL", startResponse.Code, identity.startCalls, startResponse.Body.String())
	}
	callback := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback?code=synthetic-secret-code&state="+state, nil)
	callback = callback.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(callback.Context(), broker))
	callbackResponse := httptest.NewRecorder()
	handler.ServeHTTP(callbackResponse, callback)
	if callbackResponse.Code != http.StatusNotFound || identity.completeCalls != 0 || identity.cancelCalls != 0 || identity.pendingState != state {
		t.Fatalf("legacy WebView callback status/complete/cancel/pending = %d/%d/%d/%q, want 404/0/0/current state retained", callbackResponse.Code, identity.completeCalls, identity.cancelCalls, identity.pendingState)
	}
	if strings.Contains(callbackResponse.Body.String(), state) || strings.Contains(callbackResponse.Body.String(), "synthetic-secret-code") {
		t.Fatalf("legacy callback response reflected OAuth inputs: %s", callbackResponse.Body.String())
	}
	internalStart := localWriteRequest(http.MethodPost, "/internal/paypal/sandbox-account-identity/start", `{"owner_consented":true}`)
	internalStartResponse := httptest.NewRecorder()
	handler.ServeHTTP(internalStartResponse, internalStart)
	if internalStartResponse.Code != http.StatusForbidden || identity.startCalls != 0 {
		t.Fatalf("direct internal start status/calls = %d/%d, want 403/0", internalStartResponse.Code, identity.startCalls)
	}
	internalCallback := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/internal/paypal/sandbox-account-identity/callback", strings.NewReader(`{"state":"`+state+`","code":"synthetic-secret-code"}`))
	internalCallback.Header.Set("Content-Type", "application/json")
	internalCallbackResponse := httptest.NewRecorder()
	handler.ServeHTTP(internalCallbackResponse, internalCallback)
	if internalCallbackResponse.Code != http.StatusForbidden || identity.completeCalls != 0 || identity.cancelCalls != 0 {
		t.Fatalf("direct internal callback status/complete/cancel = %d/%d/%d, want 403/0/0", internalCallbackResponse.Code, identity.completeCalls, identity.cancelCalls)
	}
}

func newPayPalIdentityTestHandler(identity PayPalIdentityLinker) http.Handler {
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentity(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), learning.NewOllama(),
		nil, nil, identity, "127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		panic(err)
	}
	return qualifyAPIHandlerForTest(handler)
}
