package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

const (
	syntheticPayPalOwnerID      = "bhg-owner:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	syntheticPayPalClientID     = "synthetic-sandbox-client-id"
	syntheticPayPalClientSecret = "synthetic-sandbox-client-secret"
	syntheticPayPalRedirect     = "http://127.0.0.1:8787" + paypalIdentityCallbackPath
)

type syntheticPayPalCredentialProvider struct {
	ownerID      string
	clientID     string
	clientSecret string
	redirectURI  string
	err          error
	calls        int
	owners       []string
	lastMaterial PayPalSandboxCredentialMaterial
}

func (provider *syntheticPayPalCredentialProvider) LoadPayPalSandboxCredentials(_ context.Context, ownerID string) (PayPalSandboxCredentialMaterial, error) {
	provider.calls++
	provider.owners = append(provider.owners, ownerID)
	if provider.err != nil {
		return PayPalSandboxCredentialMaterial{}, provider.err
	}
	provider.lastMaterial = NewPayPalSandboxCredentialMaterial(
		provider.ownerID,
		[]byte(provider.clientID),
		[]byte(provider.clientSecret),
		provider.redirectURI,
	)
	return provider.lastMaterial, nil
}

func newSyntheticPayPalCredentialProvider() *syntheticPayPalCredentialProvider {
	return &syntheticPayPalCredentialProvider{
		ownerID: syntheticPayPalOwnerID, clientID: syntheticPayPalClientID,
		clientSecret: syntheticPayPalClientSecret, redirectURI: syntheticPayPalRedirect,
	}
}

func TestPayPalSandboxCredentialMaterialRedactsEveryFormattingPath(t *testing.T) {
	material := NewPayPalSandboxCredentialMaterial(
		syntheticPayPalOwnerID,
		[]byte(syntheticPayPalClientID),
		[]byte(syntheticPayPalClientSecret),
		syntheticPayPalRedirect,
	)
	jsonValue, err := json.Marshal(material)
	if err != nil {
		t.Fatalf("marshal opaque credential material: %v", err)
	}
	for name, encoded := range map[string]string{
		"String":      fmt.Sprintf("%v", material),
		"GoString":    fmt.Sprintf("%#v", material),
		"GoStringAlt": fmt.Sprintf("%+v", material),
		"JSON":        string(jsonValue),
	} {
		if strings.Contains(encoded, syntheticPayPalClientID) || strings.Contains(encoded, syntheticPayPalClientSecret) {
			t.Errorf("%s formatting exposed a credential: %q", name, encoded)
		}
	}
}

func TestNewPayPalSandboxFromCredentialProviderBindsOwnerAndExactSandboxConfiguration(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	provider := newSyntheticPayPalCredentialProvider()
	client, redirectURI, err := newPayPalSandboxFromCredentialProvider(context.Background(), syntheticPayPalOwnerID, provider)
	if err != nil {
		t.Fatalf("construct credential-backed client: %v", err)
	}
	defer client.clearTransientState()
	if client.baseURL != "https://api-m.sandbox.paypal.com" || redirectURI != syntheticPayPalRedirect || client.redirectURI != syntheticPayPalRedirect {
		t.Fatalf("Sandbox configuration = API %q, redirect %q/%q", client.baseURL, redirectURI, client.redirectURI)
	}
	if client.clientID != "" || client.clientSecret != "" || client.credentialOwnerID != syntheticPayPalOwnerID ||
		client.credentialFingerprint != paypalCredentialFingerprint(syntheticPayPalClientID) {
		t.Fatalf("credential client raw-ID-empty=%t raw-secret-empty=%t owner-matches=%t fingerprint-matches=%t",
			client.clientID == "", client.clientSecret == "", client.credentialOwnerID == syntheticPayPalOwnerID,
			client.credentialFingerprint == paypalCredentialFingerprint(syntheticPayPalClientID))
	}
	if client.httpClient == nil || client.allowExternalRequests {
		t.Fatalf("credential client transport-present=%t external-requests-enabled=%t; want true/false",
			client.httpClient != nil, client.allowExternalRequests)
	}
	if provider.calls != 1 || len(provider.owners) != 1 || provider.owners[0] != syntheticPayPalOwnerID {
		t.Fatalf("provider load calls/owners = %d/%v", provider.calls, provider.owners)
	}
	if !allZero(provider.lastMaterial.clientID) || !allZero(provider.lastMaterial.clientSecret) {
		t.Fatal("constructor did not clear the provider-returned temporary credential buffers")
	}
	if err := client.requireExternalRequests(); !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Fatalf("paypalClient.requireExternalRequests(unqualified credential client) = %v, want ErrPayPalLocalIsolationNotQualified", err)
	}

	publicID, err := client.publicClientID(context.Background())
	if err != nil {
		t.Fatalf("load public OAuth client ID: %v", err)
	}
	authorizationURL, err := payPalIdentityAuthorizationURL(publicID, redirectURI, "synthetic-state")
	publicID = ""
	if err != nil {
		t.Fatalf("construct Sandbox identity authorization URL: %v", err)
	}
	parsed, err := url.Parse(authorizationURL)
	if err != nil {
		t.Fatalf("parse Sandbox identity authorization URL: %v", err)
	}
	query := parsed.Query()
	if parsed.Scheme != "https" || parsed.Host != "www.sandbox.paypal.com" || parsed.Path != "/connect" ||
		query.Get("client_id") != syntheticPayPalClientID || query.Get("redirect_uri") != syntheticPayPalRedirect ||
		query.Get("response_type") != "code" || query.Get("scope") != paypalIdentityScope {
		t.Fatalf("identity authorization configuration is incorrect: %s", authorizationURL)
	}
	if strings.Contains(authorizationURL, syntheticPayPalClientSecret) {
		t.Fatal("identity authorization URL contains the app secret")
	}
}

func TestSandboxIdentityAndScopeConsumersUseInjectedProviderWithoutOpeningExternalCalls(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	provider := newSyntheticPayPalCredentialProvider()
	linker := NewPayPalSandboxIdentityLinkerWithCredentialProvider(nil, syntheticPayPalOwnerID, provider)
	identityClient, redirectURI, err := linker.clientForOwner(context.Background())
	if err != nil {
		t.Fatalf("identity linker credential provider: %v", err)
	}
	if identityClient.baseURL != paypalSandboxBaseURL || redirectURI != syntheticPayPalRedirect || identityClient.allowExternalRequests {
		t.Fatalf("identity linker client configuration = API %q, redirect %q, external %t", identityClient.baseURL, redirectURI, identityClient.allowExternalRequests)
	}

	checker := PayPalSandboxScopeChecker{OwnerID: syntheticPayPalOwnerID, CredentialProvider: provider}
	scopeClient, err := checker.client(context.Background())
	if err != nil {
		t.Fatalf("scope checker credential provider: %v", err)
	}
	if scopeClient.baseURL != paypalSandboxBaseURL || scopeClient.allowExternalRequests ||
		scopeClient.credentialFingerprint != identityClient.credentialFingerprint {
		t.Fatalf("scope checker client configuration = API %q, external %t, fingerprint matches %t", scopeClient.baseURL,
			scopeClient.allowExternalRequests, scopeClient.credentialFingerprint == identityClient.credentialFingerprint)
	}
	if provider.calls != 2 || provider.owners[0] != syntheticPayPalOwnerID || provider.owners[1] != syntheticPayPalOwnerID {
		t.Fatalf("identity/scope provider calls and owners = %d/%v", provider.calls, provider.owners)
	}
	identityClient.clearTransientState()
	scopeClient.clearTransientState()
}

func TestPackagedPayPalAdaptersUseTheExplicitServiceCallback(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:59999")
	provider := newSyntheticPayPalCredentialProvider()
	callback := syntheticPayPalRedirect
	linker, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		nil, syntheticPayPalOwnerID, provider, callback,
	)
	if err != nil {
		t.Fatalf("create service-bound identity linker: %v", err)
	}
	identityClient, redirectURI, err := linker.clientForOwner(context.Background())
	if err != nil {
		t.Fatalf("load credentials through service-bound identity linker: %v", err)
	}
	if redirectURI != callback || identityClient.redirectURI != callback {
		t.Fatalf("identity linker callback = %q/%q, want fixed service callback %q", redirectURI, identityClient.redirectURI, callback)
	}
	identityClient.clearTransientState()

	checker := PayPalSandboxScopeChecker{
		OwnerID: syntheticPayPalOwnerID, CredentialProvider: provider, RedirectURI: callback,
	}
	scopeClient, err := checker.client(context.Background())
	if err != nil {
		t.Fatalf("load credentials through service-bound scope checker: %v", err)
	}
	if scopeClient.redirectURI != callback || scopeClient.allowExternalRequests {
		t.Fatalf("scope checker callback/external permission = %q/%t, want fixed callback and closed external gate", scopeClient.redirectURI, scopeClient.allowExternalRequests)
	}
	scopeClient.clearTransientState()

	if _, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		nil, syntheticPayPalOwnerID, provider, "https://paypal.example/callback",
	); !errors.Is(err, ErrPayPalCredentialUnavailable) {
		t.Fatalf("remote callback construction error = %v, want rejected callback", err)
	}
}

func TestPayPalQualificationUsesProtectedCredentialsButKeepsItsWriteGateClosed(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:59999")
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("open synthetic qualification ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	provider := newSyntheticPayPalCredentialProvider()
	service := NewPayPalSandboxQualification(ledger, filepath.Join(t.TempDir(), "qualification"), 1)
	if service.allowExternalRequests {
		t.Fatal("qualification external-request gate unexpectedly defaults open")
	}
	if err := service.ConfigureCredentialProvider(syntheticPayPalOwnerID, provider, syntheticPayPalRedirect); err != nil {
		t.Fatalf("configure qualification credential boundary: %v", err)
	}
	readiness, err := service.Readiness(context.Background())
	if err != nil {
		t.Fatalf("read Sandbox qualification prerequisites: %v", err)
	}
	if !readiness.Configured || !readiness.RedirectConfigured || readiness.CallbackURL != syntheticPayPalRedirect || readiness.Ready {
		t.Fatalf("qualification readiness = %+v; want configured fixed callback and blocked readiness", readiness)
	}
	if provider.calls != 1 {
		t.Fatalf("protected credential loads during readiness = %d, want one", provider.calls)
	}
	if !strings.Contains(strings.Join(readiness.Blockers, "\n"), "same_user_process_isolation_not_qualified") {
		t.Fatalf("qualification blockers = %v, want same-user isolation gate preserved", readiness.Blockers)
	}
	if service.allowExternalRequests {
		t.Fatal("credential wiring enabled the Sandbox qualification write lane")
	}
}

func TestPayPalCredentialProviderFailuresFailClosedAndSanitizeErrors(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	providerUnavailable := errors.New("protected-store unavailable: " + syntheticPayPalClientSecret)
	tests := []struct {
		name     string
		ownerID  string
		provider *syntheticPayPalCredentialProvider
		wantErr  error
	}{
		{name: "nil provider", ownerID: syntheticPayPalOwnerID, provider: nil, wantErr: ErrPayPalCredentialProviderUnavailable},
		{name: "store unavailable", ownerID: syntheticPayPalOwnerID, provider: &syntheticPayPalCredentialProvider{err: providerUnavailable}, wantErr: ErrPayPalCredentialProviderUnavailable},
		{name: "wrong requested owner format", ownerID: "renderer-supplied-owner", provider: newSyntheticPayPalCredentialProvider(), wantErr: ErrPayPalCredentialOwnerMismatch},
		{name: "wrong returned owner", ownerID: syntheticPayPalOwnerID, provider: func() *syntheticPayPalCredentialProvider {
			provider := newSyntheticPayPalCredentialProvider()
			provider.ownerID = "bhg-owner:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
			return provider
		}(), wantErr: ErrPayPalCredentialOwnerMismatch},
		{name: "missing client id", ownerID: syntheticPayPalOwnerID, provider: func() *syntheticPayPalCredentialProvider {
			provider := newSyntheticPayPalCredentialProvider()
			provider.clientID = ""
			return provider
		}(), wantErr: ErrPayPalCredentialUnavailable},
		{name: "malformed secret", ownerID: syntheticPayPalOwnerID, provider: func() *syntheticPayPalCredentialProvider {
			provider := newSyntheticPayPalCredentialProvider()
			provider.clientSecret = "bad\x00secret"
			return provider
		}(), wantErr: ErrPayPalCredentialUnavailable},
		{name: "wrong callback binding", ownerID: syntheticPayPalOwnerID, provider: func() *syntheticPayPalCredentialProvider {
			provider := newSyntheticPayPalCredentialProvider()
			provider.redirectURI = "http://127.0.0.1:8788" + paypalIdentityCallbackPath
			return provider
		}(), wantErr: ErrPayPalCredentialUnavailable},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client, _, err := newPayPalSandboxFromCredentialProvider(context.Background(), test.ownerID, test.provider)
			if client != nil {
				t.Fatalf("invalid provider returned a client: %#v", client)
			}
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("constructor error = %v, want errors.Is(_, %v)", err, test.wantErr)
			}
			for _, forbidden := range []string{syntheticPayPalClientID, syntheticPayPalClientSecret, "protected-store unavailable"} {
				if strings.Contains(fmt.Sprintf("%v", err), forbidden) {
					t.Errorf("constructor error leaked %q: %v", forbidden, err)
				}
			}
		})
	}
}

func TestPayPalCredentialLoadPrecedesAnyOAuthRequestAndClearsLoadedBytes(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	provider := newSyntheticPayPalCredentialProvider()
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost || r.URL.Path != paypalTokenPath {
			t.Errorf("unexpected fake provider request: %s %s", r.Method, r.URL.Path)
		}
		username, password, ok := r.BasicAuth()
		if !ok || username != syntheticPayPalClientID || password != syntheticPayPalClientSecret {
			t.Errorf("OAuth Basic auth username-matches=%t secret-matches=%t present=%t, want true/true/true",
				username == syntheticPayPalClientID, password == syntheticPayPalClientSecret, ok)
		}
		if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "client_credentials" {
			t.Errorf("OAuth token form = %#v, err=%v", r.Form, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"synthetic-access-token","expires_in":3600,"scope":"` + paypalInvoiceRead + `"}`))
	}))
	defer server.Close()

	client, _, err := newPayPalSandboxFromCredentialProvider(context.Background(), syntheticPayPalOwnerID, provider)
	if err != nil {
		t.Fatalf("construct provider-backed client: %v", err)
	}
	client.baseURL = server.URL // Test transport override; production base remains exact Sandbox.
	client.httpClient = server.Client()
	client.allowExternalRequests = true // Test-only boundary; no real provider is contacted.

	provider.err = errors.New("protected-store unavailable: " + syntheticPayPalClientSecret)
	_, _, credentialErr := client.bearerTokenWithScope(context.Background())
	if !errors.Is(credentialErr, ErrPayPalCredentialProviderUnavailable) {
		t.Fatalf("unavailable protected credential error = %v", credentialErr)
	}
	if requests != 0 {
		t.Fatalf("OAuth request count before valid credential load = %d, want 0", requests)
	}
	if strings.Contains(fmt.Sprintf("%v", credentialErr), syntheticPayPalClientSecret) {
		t.Fatal("provider error leaked secret contents")
	}

	provider.err = nil
	token, scope, err := client.bearerTokenWithScope(context.Background())
	if err != nil {
		t.Fatalf("synthetic OAuth request: %v", err)
	}
	if requests != 1 || token != "synthetic-access-token" || scope != paypalInvoiceRead {
		t.Fatalf("OAuth result/request count = %q/%q/%d", token, scope, requests)
	}
	token = ""
	if !allZero(provider.lastMaterial.clientID) || !allZero(provider.lastMaterial.clientSecret) {
		t.Fatal("OAuth token path did not clear provider-returned temporary credential buffers")
	}
	client.clearTransientState()
}

func TestPayPalIdentityRequestsDoNotFollowCredentialBearingRedirects(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	var redirectedRequests int
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirectedRequests++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer redirectTarget.Close()

	provider := newSyntheticPayPalCredentialProvider()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case paypalIdentityTokenPath:
			username, password, ok := r.BasicAuth()
			if !ok || username != syntheticPayPalClientID || password != syntheticPayPalClientSecret {
				t.Errorf("identity OAuth request credential match = %t/%t/%t, want true/true/true",
					ok, username == syntheticPayPalClientID, password == syntheticPayPalClientSecret)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"synthetic-identity-token","scope":"openid ` + paypalAccountAttributes + `"}`))
		case paypalIdentityPath:
			if got := r.Header.Get("Authorization"); got != "Bearer synthetic-identity-token" {
				t.Errorf("identity userinfo authorization = %q, want synthetic bearer token", got)
			}
			http.Redirect(w, r, redirectTarget.URL, http.StatusFound)
		default:
			t.Errorf("identity API received unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	client, _, err := newPayPalSandboxFromCredentialProvider(context.Background(), syntheticPayPalOwnerID, provider)
	if err != nil {
		t.Fatalf("construct credential-backed identity client: %v", err)
	}
	client.baseURL = api.URL // Test transport override; production base remains exact Sandbox.
	client.httpClient = api.Client()
	client.testOnlyProviderTransport = true
	client.allowExternalRequests = true // Test-only boundary; both endpoints are local fakes.
	defer client.clearTransientState()

	_, err = readPayPalSandboxAccountIdentity(context.Background(), client, "synthetic-code", syntheticPayPalRedirect)
	if !errors.Is(err, ErrPayPalUnavailable) {
		t.Fatalf("readPayPalSandboxAccountIdentity(redirecting fake) = %v, want ErrPayPalUnavailable", err)
	}
	if redirectedRequests != 0 {
		t.Fatalf("credential-bearing redirect target request count = %d, want 0", redirectedRequests)
	}
}

func allZero(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}
