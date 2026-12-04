package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPayPalSandboxIdentityLinkStoresOnlyFingerprintedIdentity(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "identity.db"))
	if err != nil {
		t.Fatalf("open synthetic identity ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	userID := "synthetic-paypal-user-42"
	accessToken, refreshToken := "synthetic-access-token", "synthetic-refresh-token"
	var tokenCalls, profileCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case paypalIdentityTokenPath:
			tokenCalls++
			username, password, ok := r.BasicAuth()
			if !ok || username != "synthetic-client" || password != "synthetic-secret" {
				t.Errorf("OAuth client authentication = %q/%q/%v, want synthetic Basic auth", username, password, ok)
			}
			if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "synthetic-auth-code" ||
				r.Form.Get("redirect_uri") != "http://127.0.0.1:8787"+paypalIdentityCallbackPath {
				t.Errorf("OAuth token form = %#v, err=%v", r.Form, err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"` + accessToken + `","refresh_token":"` + refreshToken + `","scope":"openid ` + paypalAccountAttributes + `"}`))
		case paypalIdentityPath:
			profileCalls++
			if r.URL.Query().Get("schema") != "openid" {
				t.Errorf("identity schema = %q, want openid", r.URL.Query().Get("schema"))
			}
			if r.Header.Get("Authorization") != "Bearer "+accessToken {
				t.Errorf("identity Authorization = %q, want synthetic bearer token", r.Header.Get("Authorization"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"user_id":"` + userID + `","account_type":"BUSINESS","verified_account":true,"name":"Synthetic Person","email":"synthetic@example.test"}`))
		default:
			t.Errorf("unexpected provider request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	linker := &PayPalSandboxIdentityLinker{
		Ledger: ledger,
		newClient: func() (*paypalClient, string, error) {
			return &paypalClient{clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true},
				"http://127.0.0.1:8787" + paypalIdentityCallbackPath, nil
		},
	}
	start, err := linker.Begin(context.Background())
	if err != nil {
		t.Fatalf("begin synthetic identity link: %v", err)
	}
	authorizeURL, err := url.Parse(start.AuthorizationURL)
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}
	if authorizeURL.Scheme != "https" || authorizeURL.Host != "www.sandbox.paypal.com" || authorizeURL.Path != "/connect" ||
		authorizeURL.Query().Get("redirect_uri") != start.CallbackURL || authorizeURL.Query().Get("response_type") != "code" ||
		authorizeURL.Query().Get("scope") != paypalIdentityScope || len(authorizeURL.Query().Get("state")) != 64 {
		t.Fatalf("authorization URL contains unexpected identity consent configuration: %s", start.AuthorizationURL)
	}
	if tokenCalls != 0 || profileCalls != 0 {
		t.Fatalf("Begin() contacted PayPal: token/profile calls = %d/%d", tokenCalls, profileCalls)
	}
	status, err := linker.Complete(context.Background(), authorizeURL.Query().Get("state"), "synthetic-auth-code")
	if err != nil {
		t.Fatalf("complete synthetic identity link: %v", err)
	}
	if tokenCalls != 1 || profileCalls != 1 || status.AccountType != "BUSINESS" || !status.VerifiedAccount || status.EvidenceSHA256 == "" {
		t.Fatalf("identity completion calls/status = %d/%d/%#v", tokenCalls, profileCalls, status)
	}
	if _, err := linker.Complete(context.Background(), authorizeURL.Query().Get("state"), "synthetic-auth-code"); !errors.Is(err, ErrPayPalIdentityState) {
		t.Fatalf("second callback completion error = %v, want one-use state refusal", err)
	}
	if tokenCalls != 1 || profileCalls != 1 {
		t.Fatalf("reused state made another provider call: token/profile = %d/%d", tokenCalls, profileCalls)
	}
	accountHash := payPalAccountFingerprint(userID, paypalCredentialFingerprint("synthetic-client"))
	if status.accountFingerprintSHA256 != accountHash {
		t.Fatalf("stored account fingerprint = %q, want %q", status.accountFingerprintSHA256, accountHash)
	}
	if status.AccountReference != payPalAccountReference(accountHash) || status.AccountReference == accountHash {
		t.Fatalf("public account reference = %q, want short app-specific fingerprint reference", status.AccountReference)
	}
	encodedStatus, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal public identity status: %v", err)
	}
	for _, forbidden := range []string{userID, accessToken, refreshToken, "synthetic@example.test", "Synthetic Person", "accountFingerprint", accountHash} {
		if strings.Contains(string(encodedStatus), forbidden) {
			t.Errorf("public identity status leaks %q: %s", forbidden, encodedStatus)
		}
	}

	var storedFingerprint, storedType, storedEvidence, storedAt string
	var storedVerified int
	if err := ledger.db.QueryRow(`SELECT account_fingerprint_sha256, account_type, verified_account, evidence_sha256, checked_at
		FROM paypal_account_identity_checks WHERE check_id=?`, status.CheckID).Scan(
		&storedFingerprint, &storedType, &storedVerified, &storedEvidence, &storedAt); err != nil {
		t.Fatalf("read stored identity receipt: %v", err)
	}
	if storedFingerprint != accountHash || storedType != "BUSINESS" || storedVerified != 1 || storedEvidence != status.EvidenceSHA256 || storedAt == "" {
		t.Fatalf("stored identity fields = %q/%q/%d/%q/%q", storedFingerprint, storedType, storedVerified, storedEvidence, storedAt)
	}
	for _, raw := range []string{userID, accessToken, refreshToken, "synthetic@example.test", "Synthetic Person"} {
		var matches int
		if err := ledger.db.QueryRow(`SELECT count(*) FROM paypal_account_identity_checks
			WHERE check_id LIKE '%' || ? || '%' OR credential_fingerprint_sha256 LIKE '%' || ? || '%'
			OR account_fingerprint_sha256 LIKE '%' || ? || '%' OR account_type LIKE '%' || ? || '%'
			OR evidence_sha256 LIKE '%' || ? || '%' OR checked_at LIKE '%' || ? || '%'`, raw, raw, raw, raw, raw, raw).Scan(&matches); err != nil {
			t.Fatalf("search identity receipt for raw value: %v", err)
		}
		if matches != 0 {
			t.Errorf("raw identity/token value %q was persisted", raw)
		}
	}
	latest, err := linker.Snapshot(context.Background())
	if err != nil || latest.Status == nil || latest.Status.CheckID != status.CheckID || latest.Status.AccountReference != status.AccountReference {
		t.Fatalf("identity snapshot = %#v, err=%v; want latest stored receipt", latest, err)
	}
	if _, err := ledger.db.Exec(`UPDATE paypal_account_identity_checks SET account_type='PERSONAL' WHERE check_id=?`, status.CheckID); err == nil {
		t.Fatal("identity receipt update unexpectedly succeeded")
	}
	if _, err := ledger.db.Exec(`DELETE FROM paypal_account_identity_checks WHERE check_id=?`, status.CheckID); err == nil {
		t.Fatal("identity receipt delete unexpectedly succeeded")
	}
}

func TestPayPalSandboxIdentitySnapshotPreservesCallbackWhenLedgerQuarantined(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "identity-quarantine.db"))
	if err != nil {
		t.Fatalf("open synthetic identity ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	if _, err := ledger.db.Exec(`UPDATE runtime_state SET restore_quarantined=1, quarantine_reason='synthetic test quarantine' WHERE id=1`); err != nil {
		t.Fatalf("quarantine synthetic identity ledger: %v", err)
	}
	listenAddress := "127.0.0.1:57984"
	t.Setenv("BHG_LISTEN_ADDR", listenAddress)
	linker := &PayPalSandboxIdentityLinker{Ledger: ledger, newClient: func() (*paypalClient, string, error) {
		return &paypalClient{clientID: "synthetic-client"}, "http://" + listenAddress + paypalIdentityCallbackPath, nil
	}}

	snapshot, err := linker.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("read quarantined identity snapshot: %v", err)
	}
	wantCallback := "http://" + listenAddress + paypalIdentityCallbackPath
	if !snapshot.Configured || !snapshot.RedirectConfigured || !snapshot.LedgerQuarantined || snapshot.CallbackURL != wantCallback || snapshot.Status != nil {
		t.Fatalf("quarantined identity snapshot = %#v, want configured callback %q, quarantine flag, and no receipt", snapshot, wantCallback)
	}
}

func TestPayPalSystemBrowserFlowBindingRequiresCurrentOwnerCredentialAppAndRedirect(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "identity-broker-binding.db"))
	if err != nil {
		t.Fatalf("open synthetic identity broker ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	callbackURL := "http://127.0.0.1:8787" + paypalIdentityCallbackPath
	state := strings.Repeat("a", 64)
	clientID := "synthetic-rest-app"
	credentialFingerprint := paypalCredentialFingerprint(clientID)
	stateDigest := sha256.Sum256([]byte(state))
	makeLinker := func(pendingFingerprint string, expiresAt time.Time) *PayPalSandboxIdentityLinker {
		return &PayPalSandboxIdentityLinker{
			Ledger: ledger, redirectURI: callbackURL,
			newClient: func() (*paypalClient, string, error) {
				return &paypalClient{
					clientID: clientID, clientSecret: "synthetic-secret", baseURL: "https://synthetic.invalid",
				}, callbackURL, nil
			},
			pending: &pendingPayPalIdentityLink{
				state: hex.EncodeToString(stateDigest[:]), credentialFingerprint: pendingFingerprint,
				redirectURL: callbackURL, ownerSessionID: "synthetic-owner-session", expiresAt: expiresAt,
			},
		}
	}
	urlFor := func(id string) string {
		value, err := payPalIdentityAuthorizationURL(id, callbackURL, state)
		if err != nil {
			t.Fatalf("build synthetic authorization URL: %v", err)
		}
		return value
	}
	tests := []struct {
		name      string
		linker    *PayPalSandboxIdentityLinker
		authURL   string
		callback  string
		wantValid bool
	}{
		{name: "exact current flow", linker: makeLinker(credentialFingerprint, time.Now().UTC().Add(time.Minute)), authURL: urlFor(clientID), callback: callbackURL, wantValid: true},
		{name: "wrong callback", linker: makeLinker(credentialFingerprint, time.Now().UTC().Add(time.Minute)), authURL: urlFor(clientID), callback: "http://127.0.0.1:8788" + paypalIdentityCallbackPath},
		{name: "different app in authorization URL", linker: makeLinker(credentialFingerprint, time.Now().UTC().Add(time.Minute)), authURL: urlFor("synthetic-other-app"), callback: callbackURL},
		{name: "pending credential rotated", linker: makeLinker(paypalCredentialFingerprint("synthetic-old-app"), time.Now().UTC().Add(time.Minute)), authURL: urlFor(clientID), callback: callbackURL},
		{name: "expired pending flow", linker: makeLinker(credentialFingerprint, time.Now().UTC().Add(-time.Second)), authURL: urlFor(clientID), callback: callbackURL},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ownerSessionID, valid := testCase.linker.ValidatePendingSystemBrowserFlow(context.Background(), testCase.authURL, testCase.callback)
			if valid != testCase.wantValid {
				t.Fatalf("ValidatePendingSystemBrowserFlow() valid = %t, want %t", valid, testCase.wantValid)
			}
			if valid {
				if ownerSessionID != "synthetic-owner-session" {
					t.Fatalf("validated flow owner = %q, want service-held synthetic session", ownerSessionID)
				}
				if _, stillPending := testCase.linker.PendingOwnerSessionID(state); !stillPending {
					t.Fatal("read-only broker validation consumed the pending owner flow")
				}
			}
		})
	}
}

func TestPayPalSandboxIdentityBeginRequiresQualifiedIsolation(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "identity-isolation.db"))
	if err != nil {
		t.Fatalf("open synthetic identity ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		t.Errorf("PayPalSandboxIdentityLinker.Begin without qualified isolation sent %s %s; want no provider request", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	linker := &PayPalSandboxIdentityLinker{
		Ledger: ledger,
		newClient: func() (*paypalClient, string, error) {
			return &paypalClient{
				clientID: "synthetic-client", clientSecret: "synthetic-secret",
				baseURL: server.URL, httpClient: server.Client(),
			}, "http://127.0.0.1:8787" + paypalIdentityCallbackPath, nil
		},
	}
	start, err := linker.Begin(context.Background())
	if !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Fatalf("PayPalSandboxIdentityLinker.Begin(unqualified isolation) error = %v, want ErrPayPalLocalIsolationNotQualified", err)
	}
	if start.AuthorizationURL != "" || linker.pending != nil || requests != 0 {
		t.Errorf("PayPalSandboxIdentityLinker.Begin(unqualified isolation) = %#v, pending=%t, provider requests=%d; want no authorization, pending state, or request", start, linker.pending != nil, requests)
	}
}

func TestPayPalSandboxIdentityOwnerConsentDoesNotQualifyProcessIsolation(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "identity-consent-isolation.db"))
	if err != nil {
		t.Fatalf("open synthetic identity isolation ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	provider := newSyntheticPayPalCredentialProvider()
	linker, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		ledger, syntheticPayPalOwnerID, provider, syntheticPayPalRedirect,
	)
	if err != nil {
		t.Fatalf("construct synthetic identity linker: %v", err)
	}
	const ownerSessionID = "synthetic-owner-session"
	ctx := WithPayPalSandboxIdentityConsent(context.Background(), ownerSessionID)
	start, err := linker.BeginForOwnerSession(ctx, ownerSessionID)
	if !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Fatalf("BeginForOwnerSession(owner consent only) error = %v, want independent isolation refusal", err)
	}
	if start.AuthorizationURL != "" || linker.pending != nil {
		t.Fatalf("owner consent without isolation = %#v pending=%t; want no browser URL or pending callback", start, linker.pending != nil)
	}
	if provider.calls != 1 {
		t.Fatalf("protected credential reads = %d, want one local credential load before isolation refusal", provider.calls)
	}
}

func TestPayPalSandboxIdentityRejectsMissingConsentScopesWithoutReceipt(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "identity-scopes.db"))
	if err != nil {
		t.Fatalf("open synthetic identity ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	var profileCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == paypalIdentityTokenPath {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"synthetic-token","scope":"openid"}`))
			return
		}
		profileCalls++
		t.Errorf("profile request made without both consent scopes: %s", r.URL.Path)
	}))
	defer server.Close()
	linker := &PayPalSandboxIdentityLinker{Ledger: ledger, newClient: func() (*paypalClient, string, error) {
		return &paypalClient{clientID: "synthetic-client", clientSecret: "synthetic-secret", baseURL: server.URL, httpClient: server.Client(), testOnlyProviderTransport: true, allowExternalRequests: true},
			"http://127.0.0.1:8787" + paypalIdentityCallbackPath, nil
	}}
	start, err := linker.Begin(context.Background())
	if err != nil {
		t.Fatalf("begin identity link: %v", err)
	}
	parsed, _ := url.Parse(start.AuthorizationURL)
	if _, err := linker.Complete(context.Background(), parsed.Query().Get("state"), "synthetic-code"); !errors.Is(err, ErrPayPalIdentityAttributes) {
		t.Fatalf("Complete() error = %v, want missing consent scope", err)
	}
	if profileCalls != 0 {
		t.Fatalf("profile calls = %d, want 0 without full scope grant", profileCalls)
	}
	var receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM paypal_account_identity_checks`).Scan(&receipts); err != nil {
		t.Fatalf("count identity receipts: %v", err)
	}
	if receipts != 0 {
		t.Fatalf("identity receipt count = %d, want 0", receipts)
	}
}

func TestPayPalIdentityFingerprintAndDigestBindOnlySyntheticEvidence(t *testing.T) {
	fingerprint := paypalCredentialFingerprint("synthetic-client")
	status := PayPalSandboxAccountIdentityStatus{
		CheckID: "pai_00000000000000000000000000000000", CheckedAt: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
		AccountType: "PERSONAL", VerifiedAccount: false,
		accountFingerprintSHA256: payPalAccountFingerprint("synthetic-account", fingerprint),
	}
	status.AccountReference = payPalAccountReference(status.accountFingerprintSHA256)
	status.EvidenceSHA256 = payPalIdentityEvidenceDigest(status, fingerprint)
	changed := status
	changed.VerifiedAccount = true
	if payPalIdentityEvidenceDigest(changed, fingerprint) == status.EvidenceSHA256 {
		t.Fatal("identity digest did not bind the verified-account attribute")
	}
	otherFingerprint := sha256.Sum256([]byte("synthetic-other-client"))
	if payPalIdentityEvidenceDigest(status, hex.EncodeToString(otherFingerprint[:])) == status.EvidenceSHA256 {
		t.Fatal("identity digest did not bind the client fingerprint")
	}
}

func TestPayPalIdentityStateMismatchAndExpiryFailClosed(t *testing.T) {
	state := strings.Repeat("a", 64)
	stateDigest := sha256.Sum256([]byte(state))
	linker := &PayPalSandboxIdentityLinker{pending: &pendingPayPalIdentityLink{
		state: hex.EncodeToString(stateDigest[:]), expiresAt: time.Now().UTC().Add(-time.Second),
	}}
	if _, err := linker.consumePending(strings.Repeat("b", 64)); !errors.Is(err, ErrPayPalIdentityState) {
		t.Fatalf("mismatched state error = %v, want refusal", err)
	}
	if linker.pending == nil {
		t.Fatal("mismatched state consumed pending owner flow")
	}
	if _, err := linker.consumePending(state); !errors.Is(err, ErrPayPalIdentityState) {
		t.Fatalf("expired state error = %v, want refusal", err)
	}
	if linker.pending != nil {
		t.Fatal("expired state remained available for replay")
	}
}
