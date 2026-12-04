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

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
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
}

func (f *fakePayPalIdentityLinker) Snapshot(context.Context) (execution.PayPalSandboxAccountIdentitySnapshot, error) {
	f.snapshotCalls++
	return f.snapshot, f.snapshotErr
}

func (f *fakePayPalIdentityLinker) Begin(context.Context) (execution.PayPalSandboxIdentityLinkStart, error) {
	f.startCalls++
	return f.start, f.startErr
}

func (f *fakePayPalIdentityLinker) Complete(_ context.Context, state, code string) (execution.PayPalSandboxAccountIdentityStatus, error) {
	f.completeCalls++
	f.lastState, f.lastCode = state, code
	return f.status, f.completeErr
}

func (f *fakePayPalIdentityLinker) Cancel(state string) {
	f.cancelCalls++
	f.lastCancelState = state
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

func TestPayPalIdentityStartRequiresExplicitEmptyRequestAndReturnsSandboxURL(t *testing.T) {
	identity := &fakePayPalIdentityLinker{start: execution.PayPalSandboxIdentityLinkStart{
		AuthorizationURL: "https://www.sandbox.paypal.com/connect?client_id=synthetic&state=opaque",
		CallbackURL:      "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback",
	}}
	handler := newPayPalIdentityTestHandler(identity)
	badRequest := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/sandbox-account-identity/start", `{"invoice_id":"not-accepted"}`)
	badResponse := httptest.NewRecorder()
	handler.ServeHTTP(badResponse, badRequest)
	if badResponse.Code != http.StatusBadRequest || identity.startCalls != 0 {
		t.Fatalf("identity start with unknown field status/calls = %d/%d, want 400/0", badResponse.Code, identity.startCalls)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/execution/paypal/sandbox-account-identity/start", `{}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || identity.startCalls != 1 || !strings.Contains(response.Body.String(), "www.sandbox.paypal.com/connect") {
		t.Fatalf("identity start status/calls/body = %d/%d/%s, want 200/1/Sandbox URL", response.Code, identity.startCalls, response.Body.String())
	}
}

func TestPayPalIdentityCallbackNeverReflectsCodeStateOrProviderError(t *testing.T) {
	identity := &fakePayPalIdentityLinker{status: execution.PayPalSandboxAccountIdentityStatus{
		CheckID: "pai_00000000000000000000000000000000", AccountType: "BUSINESS", VerifiedAccount: true,
	}}
	handler := newPayPalIdentityTestHandler(identity)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback?code=synthetic-secret-code&state=synthetic-state", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusSeeOther || identity.completeCalls != 1 || identity.lastState != "synthetic-state" || identity.lastCode != "synthetic-secret-code" {
		t.Fatalf("identity callback status/forwarded inputs = %d/%d/%q/%q", response.Code, identity.completeCalls, identity.lastState, identity.lastCode)
	}
	if strings.Contains(response.Header().Get("Location"), "synthetic-secret-code") || strings.Contains(response.Header().Get("Location"), "synthetic-state") {
		t.Fatalf("identity callback location leaked OAuth input: %q", response.Header().Get("Location"))
	}
	identity.completeErr = errors.New("synthetic failure")
	denied := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/execution/paypal/sandbox-account-identity/callback?error=access_denied&error_description=private%20detail&state=another-state", nil)
	deniedResponse := httptest.NewRecorder()
	handler.ServeHTTP(deniedResponse, denied)
	if deniedResponse.Code != http.StatusSeeOther || identity.cancelCalls != 1 || identity.lastCancelState != "another-state" {
		t.Fatalf("denied callback status/cancel = %d/%d/%q", deniedResponse.Code, identity.cancelCalls, identity.lastCancelState)
	}
	if strings.Contains(deniedResponse.Header().Get("Location"), "private") || !strings.Contains(deniedResponse.Header().Get("Location"), "paypal_identity=denied") {
		t.Fatalf("denied callback location was not sanitized: %q", deniedResponse.Header().Get("Location"))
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
