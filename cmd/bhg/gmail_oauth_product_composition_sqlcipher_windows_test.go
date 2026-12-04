//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This wrapper changes only the test's composition status. The underlying
// SQLCipher store remains synthetic-only and is not a qualified real-data vault.
type oauthProductTestStore struct {
	qualifiedSyntheticGmailSQLCipherStore
	mu                                 sync.Mutex
	credentials                        int
	accountSaves                       int
	loseNextTokenSaveAcknowledgement   bool
	loseNextAccountSaveAcknowledgement bool
	lostTokenBinding                   credentialvault.Binding
}

func (store *oauthProductTestStore) Save(ctx context.Context, binding credentialvault.Binding, value []byte) error {
	store.mu.Lock()
	store.credentials++
	loseAcknowledgement := binding.Purpose == "gmail_oauth_token_bundle" && store.loseNextTokenSaveAcknowledgement
	if loseAcknowledgement {
		store.loseNextTokenSaveAcknowledgement = false
		store.lostTokenBinding = binding
	}
	store.mu.Unlock()
	if err := store.Store.Save(ctx, binding, value); err != nil {
		return err
	}
	if loseAcknowledgement {
		return errors.New("synthetic protected credential write acknowledgement lost")
	}
	return nil
}

func (store *oauthProductTestStore) loseOneTokenSaveAcknowledgement() {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.loseNextTokenSaveAcknowledgement = true
}

func (store *oauthProductTestStore) loseOneAccountSaveAcknowledgement() {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.loseNextAccountSaveAcknowledgement = true
}

func (store *oauthProductTestStore) lostBinding() credentialvault.Binding {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.lostTokenBinding
}

func (store *oauthProductTestStore) SaveConnectedAccount(ctx context.Context, ownerID string, account gmail.StoredAccount) error {
	store.mu.Lock()
	store.accountSaves++
	loseAcknowledgement := store.loseNextAccountSaveAcknowledgement
	store.loseNextAccountSaveAcknowledgement = false
	store.mu.Unlock()
	if err := store.Store.SaveConnectedAccount(ctx, ownerID, account); err != nil {
		return err
	}
	if loseAcknowledgement {
		return errors.New("synthetic protected account write acknowledgement lost")
	}
	return nil
}

func (store *oauthProductTestStore) writeCounts() (int, int) {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.credentials, store.accountSaves
}

type oauthProductBrowser struct {
	mu             sync.Mutex
	mode           string
	challenge      string
	redirectURI    string
	state          string
	authorizeScope string
	callbackStatus int
	replayStatus   int
	completeStatus int
}

type oauthProductBrowserSnapshot struct {
	mode, challenge, redirectURI, state, authorizeScope string
	callbackStatus, replayStatus, completeStatus        int
}

func (browser *oauthProductBrowser) use(mode string) {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	browser.mode = mode
	browser.callbackStatus = 0
	browser.replayStatus = 0
	browser.completeStatus = 0
}

func (browser *oauthProductBrowser) snapshot() oauthProductBrowserSnapshot {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	return oauthProductBrowserSnapshot{
		mode: browser.mode, challenge: browser.challenge, redirectURI: browser.redirectURI,
		state: browser.state, authorizeScope: browser.authorizeScope,
		callbackStatus: browser.callbackStatus, replayStatus: browser.replayStatus,
		completeStatus: browser.completeStatus,
	}
}

// OpenURL emulates a browser returning a Google callback to the actual
// connector's ephemeral loopback listener. It never opens the Google URL.
func (browser *oauthProductBrowser) OpenURL(ctx context.Context, target string) error {
	authorize, err := url.Parse(target)
	if err != nil || authorize.Scheme != "https" || authorize.Host != "accounts.google.com" || authorize.Path != "/o/oauth2/v2/auth" {
		return errors.New("synthetic OAuth authorization target is invalid")
	}
	query := authorize.Query()
	redirect, err := url.Parse(query.Get("redirect_uri"))
	if err != nil || redirect.Scheme != "http" || redirect.Path != "/oauth2callback" || redirect.RawQuery != "" || redirect.Fragment != "" {
		return errors.New("synthetic OAuth redirect is invalid")
	}
	host, _, err := net.SplitHostPort(redirect.Host)
	if err != nil || host != "127.0.0.1" || query.Get("scope") != gmail.ScopeReadOnly ||
		query.Get("response_type") != "code" || query.Get("code_challenge_method") != "S256" ||
		query.Get("client_id") != "synthetic-desktop.apps.googleusercontent.com" ||
		query.Get("state") == "" || query.Get("code_challenge") == "" || query.Has("client_secret") {
		return errors.New("synthetic OAuth request did not bind the exact read-only desktop flow")
	}
	browser.mu.Lock()
	mode := browser.mode
	browser.challenge = query.Get("code_challenge")
	browser.redirectURI = redirect.String()
	browser.state = query.Get("state")
	browser.authorizeScope = query.Get("scope")
	browser.mu.Unlock()

	callback := *redirect
	callbackQuery := callback.Query()
	state := query.Get("state")
	if mode == "wrong_state" {
		state = strings.Repeat("x", len(state))
	}
	callbackQuery.Set("state", state)
	callbackQuery.Set("code", "synthetic-one-use-code")
	callback.RawQuery = callbackQuery.Encode()
	callbackClient := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	call := func() (*http.Response, error) {
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, callback.String(), nil)
		if requestErr != nil {
			return nil, requestErr
		}
		if mode == "wrong_redirect_host" {
			request.Host = "localhost:" + redirect.Port()
		}
		return callbackClient.Do(request)
	}
	response, err := call()
	if err != nil {
		return err
	}
	_ = response.Body.Close()
	browser.mu.Lock()
	browser.callbackStatus = response.StatusCode
	browser.mu.Unlock()
	if mode == "wrong_redirect_host" {
		if response.StatusCode != http.StatusBadRequest {
			return errors.New("synthetic wrong-host callback was not rejected")
		}
		return nil
	}
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/complete" {
		return errors.New("synthetic callback did not use a clean completion redirect")
	}
	if mode == "replay" {
		replay, replayErr := call()
		if replayErr != nil {
			return replayErr
		}
		_ = replay.Body.Close()
		browser.mu.Lock()
		browser.replayStatus = replay.StatusCode
		browser.mu.Unlock()
	}
	complete, err := (&http.Client{Timeout: 10 * time.Second}).Get(redirect.Scheme + "://" + redirect.Host + "/complete")
	if err != nil {
		return err
	}
	_ = complete.Body.Close()
	browser.mu.Lock()
	browser.completeStatus = complete.StatusCode
	browser.mu.Unlock()
	return nil
}

type oauthProductProvider struct {
	mu            sync.Mutex
	browser       *oauthProductBrowser
	grantedScope  string
	expectedQuery string
	tokenCalls    int
	profileCalls  int
	threadLists   int
	metadataGets  int
	fullGets      int
	mailboxCalls  int
}

func (provider *oauthProductProvider) useScope(scope string) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.grantedScope = scope
}

func (provider *oauthProductProvider) counts() (int, int, int) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return provider.tokenCalls, provider.profileCalls, provider.mailboxCalls
}

func (provider *oauthProductProvider) useSelection(query string) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.expectedQuery = query
}

func (provider *oauthProductProvider) threadReadCounts() (int, int, int) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return provider.threadLists, provider.metadataGets, provider.fullGets
}

func (provider *oauthProductProvider) RoundTrip(request *http.Request) (*http.Response, error) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	switch {
	case request.Method == http.MethodPost && request.URL.String() == "https://oauth2.googleapis.com/token":
		provider.tokenCalls++
		body, err := io.ReadAll(io.LimitReader(request.Body, 4096))
		if err != nil {
			return nil, errors.New("synthetic token request could not be read")
		}
		values, err := url.ParseQuery(string(body))
		clear(body)
		if err != nil {
			return nil, errors.New("synthetic token request is malformed")
		}
		browser := provider.browser.snapshot()
		verifierHash := sha256.Sum256([]byte(values.Get("code_verifier")))
		if values.Get("grant_type") != "authorization_code" || values.Get("code") != "synthetic-one-use-code" ||
			values.Get("client_id") != "synthetic-desktop.apps.googleusercontent.com" ||
			values.Get("redirect_uri") != browser.redirectURI ||
			base64.RawURLEncoding.EncodeToString(verifierHash[:]) != browser.challenge || values.Has("client_secret") {
			return nil, errors.New("synthetic token request was not bound to the exact callback and PKCE challenge")
		}
		payload, _ := json.Marshal(map[string]any{
			"access_token": "synthetic-access-token", "refresh_token": "synthetic-refresh-token",
			"token_type": "Bearer", "expires_in": 3600, "scope": provider.grantedScope,
		})
		return oauthProductResponse(request, http.StatusOK, string(payload)), nil
	case request.Method == http.MethodGet && request.URL.String() == "https://gmail.googleapis.com/gmail/v1/users/me/profile":
		provider.profileCalls++
		if request.Header.Get("Authorization") != "Bearer synthetic-access-token" {
			return nil, errors.New("synthetic profile read was not bound to the exchanged access token")
		}
		return oauthProductResponse(request, http.StatusOK, `{"emailAddress":"owner@example.test","historyId":"101"}`), nil
	case request.Method == http.MethodGet && request.URL.Host == "gmail.googleapis.com" && request.URL.Path == "/gmail/v1/users/me/threads":
		provider.threadLists++
		query := request.URL.Query()
		if request.Header.Get("Authorization") != "Bearer synthetic-access-token" || len(query) != 4 ||
			query.Get("maxResults") != "2" || query.Get("q") != provider.expectedQuery ||
			query.Get("includeSpamTrash") != "false" || len(query["labelIds"]) != 1 || query.Get("labelIds") != "INBOX" {
			provider.mailboxCalls++
			return nil, errors.New("synthetic thread list exceeded its exact owner-reviewed selection")
		}
		return oauthProductResponse(request, http.StatusOK, `{"threads":[{"id":"thread-synthetic-1"},{"id":"thread-synthetic-2"}]}`), nil
	case request.Method == http.MethodGet && request.URL.Host == "gmail.googleapis.com" && strings.HasPrefix(request.URL.Path, "/gmail/v1/users/me/threads/"):
		threadID := strings.TrimPrefix(request.URL.Path, "/gmail/v1/users/me/threads/")
		if request.Header.Get("Authorization") != "Bearer synthetic-access-token" ||
			(threadID != "thread-synthetic-1" && threadID != "thread-synthetic-2") {
			provider.mailboxCalls++
			return nil, errors.New("synthetic thread read escaped the reviewed account or thread IDs")
		}
		query := request.URL.Query()
		switch query.Get("format") {
		case "metadata":
			if len(query) != 2 || !reflect.DeepEqual(query["metadataHeaders"], []string{"From", "Subject", "Date"}) {
				provider.mailboxCalls++
				return nil, errors.New("synthetic metadata read changed its requested headers")
			}
			provider.metadataGets++
			return oauthProductResponse(request, http.StatusOK, oauthProductThreadJSON(threadID, false)), nil
		case "full":
			if len(query) != 1 {
				provider.mailboxCalls++
				return nil, errors.New("synthetic full read changed its selected thread scope")
			}
			provider.fullGets++
			return oauthProductResponse(request, http.StatusOK, oauthProductThreadJSON(threadID, true)), nil
		default:
			provider.mailboxCalls++
			return nil, errors.New("synthetic thread read requested an unsupported format")
		}
	default:
		provider.mailboxCalls++
		return nil, errors.New("unexpected Gmail provider request in synthetic OAuth callback test")
	}
}

func oauthProductThreadBody(threadID string) string {
	if threadID == "thread-synthetic-1" {
		return "[SYNTHETIC] Exact owner-selected passage one."
	}
	return "[SYNTHETIC] Independent sibling source stays retained."
}

func oauthProductThreadJSON(threadID string, full bool) string {
	date := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	messageID := strings.Replace(threadID, "thread-", "message-", 1)
	payload := map[string]any{
		"mimeType": "text/plain",
		"headers": []map[string]string{
			{"name": "From", "value": "Synthetic Sender <sender@example.test>"},
			{"name": "Subject", "value": "[SYNTHETIC] Reviewed " + threadID},
			{"name": "Date", "value": date.Format(time.RFC1123Z)},
		},
	}
	if full {
		body := oauthProductThreadBody(threadID)
		payload["body"] = map[string]any{"data": base64.RawURLEncoding.EncodeToString([]byte(body)), "size": len(body)}
	}
	encoded, _ := json.Marshal(map[string]any{
		"id": threadID, "historyId": "101", "snippet": "[SYNTHETIC] Reviewed selection",
		"messages": []any{map[string]any{
			"id": messageID, "threadId": threadID, "labelIds": []string{"INBOX"},
			"internalDate": strconv.FormatInt(date.UnixMilli(), 10), "payload": payload,
		}},
	})
	return string(encoded)
}

func oauthProductResponse(request *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: request,
	}
}

func TestProductServiceSyntheticGmailOAuthCallbackBindings(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, path := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("create synthetic product directory: %v", err)
		}
	}
	key := bytes.Repeat([]byte{0x69}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	underlying, _ := openProductServicePassportSQLCipherStore(t, ctx, filepath.Join(dataRoot, "private-personal.sqlcipher"), key, false)
	status, err := underlying.Status(ctx)
	if err != nil || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		t.Fatalf("underlying store qualification = %+v, %v; want synthetic-only gate closed", status, err)
	}
	store := &oauthProductTestStore{qualifiedSyntheticGmailSQLCipherStore: qualifiedSyntheticGmailSQLCipherStore{Store: underlying}}
	browser := &oauthProductBrowser{}
	provider := &oauthProductProvider{browser: browser}
	factoryCalls := 0
	runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
		serviceRoot, markerRoot, "127.0.0.1:8787",
		func(config gmail.Config) (api.GmailService, error) {
			factoryCalls++
			if config.Credentials != store || config.Mailbox != store || config.OwnerSessions == nil || config.ClientID != "synthetic-desktop.apps.googleusercontent.com" {
				return nil, errors.New("synthetic Gmail product composition did not provide exact protected dependencies")
			}
			config.Browser = browser
			config.HTTPTransport = provider
			return gmail.NewClient(config)
		},
		syntheticQualifiedOwnerActionAuthorizer{}, "http://localhost:8787",
	)
	if err != nil {
		t.Fatalf("create synthetic product runtime: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := runtime.Close(); closeErr != nil {
			t.Errorf("close synthetic product runtime: %v", closeErr)
		}
	})
	service := productService{
		packageFamily: "synthetic.bhg.testfamily",
		googleClientIDSource: productServiceGoogleOAuthClientIDSourceFunc(func() (string, error) {
			return "synthetic-desktop.apps.googleusercontent.com", nil
		}),
		protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
			if gotRoot != dataRoot {
				return nil, errors.New("synthetic product root does not match the protected store")
			}
			return store, nil
		}),
		watchOutboxRepository: compositionWatchOutboxRepository{},
	}
	if err := service.configureProtectedWorkflows(ctx, runtime, dataRoot); err != nil || factoryCalls != 1 || runtime.protectedWorkflows == nil {
		t.Fatalf("compose actual Gmail adapter with synthetic provider: err=%v factoryCalls=%d mounted=%t", err, factoryCalls, runtime.protectedWorkflows != nil)
	}
	_, _, sessionID := enrollProductServicePassportOwner(t, ctx, runtime)
	call := func(test *testing.T, method, path string, body []byte) *http.Response {
		test.Helper()
		recorder := syntheticGmailRequest(test, runtime.api, method, path, body, sessionID)
		return recorder.Result()
	}
	checkResponse := func(test *testing.T, response *http.Response, status int) string {
		test.Helper()
		defer response.Body.Close()
		body, readErr := io.ReadAll(response.Body)
		if readErr != nil || response.StatusCode != status {
			test.Fatalf("synthetic Gmail API status = %d, read error=%v; want %d", response.StatusCode, readErr, status)
		}
		browserReadback := browser.snapshot()
		for _, secret := range []string{"synthetic-access-token", "synthetic-refresh-token", "synthetic-one-use-code", browserReadback.state, browserReadback.redirectURI} {
			if secret != "" && strings.Contains(string(body), secret) {
				test.Fatal("synthetic Gmail API exposed OAuth callback or credential material")
			}
		}
		return string(body)
	}
	checkDisconnected := func(test *testing.T) {
		test.Helper()
		if body := checkResponse(test, call(test, http.MethodGet, "/api/v1/gmail/account", nil), http.StatusOK); !strings.Contains(body, `"connected":false`) {
			test.Fatal("failed callback exposed a connected Gmail account")
		}
		_, ownerErr := underlying.LoadConnectedAccount(ctx, runtime.protectedWorkflows.ownerID)
		if !errors.Is(ownerErr, credentialvault.ErrNotFound) {
			test.Fatalf("failed callback retained a connected Gmail account: %v", ownerErr)
		}
	}
	checkDisconnected(t)
	selection := []byte(`{"after":"2026-11-01T00:00:00Z","before":"2026-11-06T12:00:00Z","max_threads":1,"attachment_policy":"excluded"}`)
	for _, scenario := range []struct {
		name, mode, scope string
		waitStatus        int
		tokenDelta        int
	}{
		{name: "wrong_state", mode: "wrong_state", scope: gmail.ScopeReadOnly, waitStatus: http.StatusBadRequest},
		{name: "wrong_redirect_host", mode: "wrong_redirect_host", scope: gmail.ScopeReadOnly, waitStatus: http.StatusBadRequest},
		{name: "insufficient_scope", mode: "normal", scope: "https://www.googleapis.com/auth/gmail.metadata", waitStatus: http.StatusConflict, tokenDelta: 1},
		{name: "broader_scope", mode: "normal", scope: gmail.ScopeReadOnly + " https://www.googleapis.com/auth/gmail.modify", waitStatus: http.StatusConflict, tokenDelta: 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			browser.use(scenario.mode)
			provider.useScope(scenario.scope)
			beforeTokens, beforeProfiles, beforeMailbox := provider.counts()
			beforeCredentials, beforeAccounts := store.writeCounts()
			flow := checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/connect", nil), http.StatusAccepted)
			var started gmail.OAuthFlow
			if err := json.Unmarshal([]byte(flow), &started); err != nil || started.ID == "" || started.Scope != gmail.ScopeReadOnly {
				t.Fatal("product-started OAuth flow did not return an opaque read-only receipt")
			}
			browserReadback := browser.snapshot()
			if browserReadback.authorizeScope != gmail.ScopeReadOnly || browserReadback.redirectURI == "" ||
				(browserReadback.callbackStatus != http.StatusSeeOther && browserReadback.callbackStatus != http.StatusBadRequest) {
				t.Fatal("synthetic browser did not observe exact read-only consent and bounded callback")
			}
			failureBody := checkResponse(t, call(t, http.MethodGet, "/api/v1/gmail/connect/"+started.ID, nil), scenario.waitStatus)
			if (scenario.name == "insufficient_scope" || scenario.name == "broader_scope") && !strings.Contains(failureBody, "google_read_consent_required") {
				t.Fatal("insufficient granted scope did not request fresh owner consent")
			}
			checkDisconnected(t)
			checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/threads", selection), http.StatusConflict)
			afterTokens, afterProfiles, afterMailbox := provider.counts()
			afterCredentials, afterAccounts := store.writeCounts()
			if afterTokens-beforeTokens != scenario.tokenDelta || afterProfiles != beforeProfiles || afterMailbox != beforeMailbox ||
				afterCredentials != beforeCredentials || afterAccounts != beforeAccounts {
				t.Fatalf("rejected callback side effects: token +%d, profile +%d, mailbox +%d, credential +%d, account +%d; want token +%d only where scope was checked",
					afterTokens-beforeTokens, afterProfiles-beforeProfiles, afterMailbox-beforeMailbox, afterCredentials-beforeCredentials, afterAccounts-beforeAccounts, scenario.tokenDelta)
			}
		})
	}
	t.Run("lost_credential_acknowledgement_has_no_orphan_or_mailbox_read", func(t *testing.T) {
		browser.use("normal")
		provider.useScope(gmail.ScopeReadOnly)
		store.loseOneTokenSaveAcknowledgement()
		beforeTokens, beforeProfiles, beforeMailbox := provider.counts()
		_, beforeAccounts := store.writeCounts()
		flow := checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/connect", nil), http.StatusAccepted)
		var started gmail.OAuthFlow
		if err := json.Unmarshal([]byte(flow), &started); err != nil || started.ID == "" || started.Scope != gmail.ScopeReadOnly {
			t.Fatal("ambiguous protected write did not start an exact read-only flow")
		}
		checkResponse(t, call(t, http.MethodGet, "/api/v1/gmail/connect/"+started.ID, nil), http.StatusServiceUnavailable)
		checkDisconnected(t)
		binding := store.lostBinding()
		if binding.OwnerID != runtime.protectedWorkflows.ownerID || binding.Purpose != "gmail_oauth_token_bundle" {
			t.Fatal("lost-acknowledgement fixture did not reach the exact protected owner token binding")
		}
		if _, err := underlying.Load(ctx, binding); !errors.Is(err, credentialvault.ErrNotFound) {
			t.Fatalf("failed callback retained an orphan protected token: %v", err)
		}
		checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/threads", selection), http.StatusConflict)
		afterTokens, afterProfiles, afterMailbox := provider.counts()
		_, afterAccounts := store.writeCounts()
		if afterTokens-beforeTokens != 1 || afterProfiles-beforeProfiles != 1 || afterMailbox != beforeMailbox || afterAccounts != beforeAccounts {
			t.Fatal("ambiguous credential commit changed the account or reached Gmail message APIs")
		}
	})
	t.Run("lost_account_acknowledgement_retains_exact_readonly_pair_until_disconnect", func(t *testing.T) {
		browser.use("normal")
		provider.useScope(gmail.ScopeReadOnly)
		store.loseOneAccountSaveAcknowledgement()
		beforeTokens, beforeProfiles, beforeMailbox := provider.counts()
		_, beforeAccounts := store.writeCounts()
		flowBody := checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/connect", nil), http.StatusAccepted)
		var flow gmail.OAuthFlow
		if err := json.Unmarshal([]byte(flowBody), &flow); err != nil || flow.ID == "" || flow.Scope != gmail.ScopeReadOnly {
			t.Fatal("ambiguous account acknowledgement did not start exact read-only consent")
		}
		connected := checkResponse(t, call(t, http.MethodGet, "/api/v1/gmail/connect/"+flow.ID, nil), http.StatusOK)
		if !strings.Contains(connected, `"connected":true`) || !strings.Contains(connected, `"scope":"`+gmail.ScopeReadOnly+`"`) {
			t.Fatal("exact committed account and credential were not reconciled after lost acknowledgement")
		}
		stored, err := underlying.LoadConnectedAccount(ctx, runtime.protectedWorkflows.ownerID)
		if err != nil || stored.Permission != gmail.PermissionConnected || stored.Fingerprint == "" || stored.History.StartHistoryID == "" {
			t.Fatalf("protected account after lost acknowledgement = %+v, %v; want connected with initial history cursor", stored, err)
		}
		binding := credentialvault.Binding{OwnerID: runtime.protectedWorkflows.ownerID, ProviderID: gmail.ProviderID,
			AccountFingerprint: stored.Fingerprint, Purpose: "gmail_oauth_token_bundle"}
		if value, err := underlying.Load(ctx, binding); err != nil || len(value) == 0 {
			t.Fatal("committed account has no matching protected credential")
		}
		afterTokens, afterProfiles, afterMailbox := provider.counts()
		_, afterAccounts := store.writeCounts()
		if afterTokens-beforeTokens != 1 || afterProfiles-beforeProfiles != 1 || afterMailbox != beforeMailbox || afterAccounts-beforeAccounts != 1 {
			t.Fatal("ambiguous account acknowledgement retried OAuth or read mailbox content")
		}
		checkResponse(t, call(t, http.MethodDelete, "/api/v1/gmail/account", nil), http.StatusOK)
		checkDisconnected(t)
		if _, err := underlying.Load(ctx, binding); !errors.Is(err, credentialvault.ErrNotFound) {
			t.Fatal("explicit disconnect retained the reconciled protected credential")
		}
		if _, _, mailboxReads := provider.counts(); mailboxReads != beforeMailbox {
			t.Fatal("connection recovery and disconnect contacted Gmail message APIs")
		}
	})

	t.Run("one_use_replay_and_owner_reviewed_journey", func(t *testing.T) {
		browser.use("replay")
		provider.useScope(gmail.ScopeReadOnly)
		beforeTokens, beforeProfiles, beforeMailbox := provider.counts()
		beforeCredentials, beforeAccounts := store.writeCounts()
		flow := checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/connect", nil), http.StatusAccepted)
		var started gmail.OAuthFlow
		if err := json.Unmarshal([]byte(flow), &started); err != nil || started.ID == "" || started.Scope != gmail.ScopeReadOnly {
			t.Fatal("valid callback did not return an opaque read-only flow receipt")
		}
		browserReadback := browser.snapshot()
		if browserReadback.callbackStatus != http.StatusSeeOther || browserReadback.replayStatus != http.StatusSeeOther || browserReadback.completeStatus != http.StatusOK {
			t.Fatal("one-use callback replay was not redirected to the clean completion page")
		}
		connected := checkResponse(t, call(t, http.MethodGet, "/api/v1/gmail/connect/"+started.ID, nil), http.StatusOK)
		if !strings.Contains(connected, `"connected":true`) || !strings.Contains(connected, `"scope":"`+gmail.ScopeReadOnly+`"`) ||
			!strings.Contains(connected, "owner@example.test") {
			t.Fatal("valid callback did not return exact read-only synthetic account metadata")
		}
		stored, err := underlying.LoadConnectedAccount(ctx, runtime.protectedWorkflows.ownerID)
		if err != nil || stored.Email != "owner@example.test" || stored.Permission != gmail.PermissionConnected {
			t.Fatalf("valid callback account readback failed: %v", err)
		}
		checkResponse(t, call(t, http.MethodGet, "/api/v1/gmail/connect/"+started.ID, nil), http.StatusConflict)
		afterTokens, afterProfiles, afterMailbox := provider.counts()
		afterCredentials, afterAccounts := store.writeCounts()
		if afterTokens-beforeTokens != 1 || afterProfiles-beforeProfiles != 1 || afterMailbox != beforeMailbox ||
			afterCredentials-beforeCredentials != 1 || afterAccounts-beforeAccounts != 1 {
			t.Fatalf("valid callback and replay effects: token +%d, profile +%d, mailbox +%d, credential +%d, account +%d; want one exchange/profile/account and no Gmail message read",
				afterTokens-beforeTokens, afterProfiles-beforeProfiles, afterMailbox-beforeMailbox, afterCredentials-beforeCredentials, afterAccounts-beforeAccounts)
		}

		selection := gmail.Selection{
			After:    time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
			Before:   time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC),
			LabelIDs: []string{"INBOX"}, MaxThreads: 2, AttachmentPolicy: "excluded",
		}
		selectionJSON, err := json.Marshal(selection)
		if err != nil {
			t.Fatalf("marshal exact synthetic Gmail selection: %v", err)
		}
		provider.useSelection("after:" + strconv.FormatInt(selection.After.Unix(), 10) + " before:" + strconv.FormatInt(selection.Before.Unix(), 10))
		beforeListProfiles := afterProfiles
		pageBody := checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/threads", selectionJSON), http.StatusOK)
		var page gmail.ThreadPage
		if err := json.Unmarshal([]byte(pageBody), &page); err != nil || len(page.Threads) != 2 ||
			page.Selection.MaxThreads != 2 || !reflect.DeepEqual(page.Selection.LabelIDs, []string{"INBOX"}) ||
			page.Threads[0].Handle == "" || page.Threads[1].Handle == "" || page.Threads[0].Handle == page.Threads[1].Handle ||
			page.Threads[0].Handle == "thread-synthetic-1" || page.Threads[1].Handle == "thread-synthetic-2" ||
			!strings.Contains(page.Threads[0].Subject, "thread-synthetic-1") || !strings.Contains(page.Threads[1].Subject, "thread-synthetic-2") {
			t.Fatal("product thread list did not return two opaque, exactly reviewed synthetic handles")
		}
		lists, metadata, full := provider.threadReadCounts()
		if lists != 1 || metadata != 2 || full != 0 {
			t.Fatalf("provider reads after selection: list=%d metadata=%d full=%d; want metadata-only review", lists, metadata, full)
		}
		checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/threads/thread-synthetic-1/capture", nil), http.StatusConflict)
		_, _, full = provider.threadReadCounts()
		if full != 0 {
			t.Fatal("raw provider thread ID bypassed the reviewed handle before capture")
		}

		capture := func(handle, threadID string) gmail.CapturedThread {
			t.Helper()
			body := checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/threads/"+handle+"/capture", nil), http.StatusCreated)
			var source gmail.CapturedThread
			if err := json.Unmarshal([]byte(body), &source); err != nil || source.SourceRef == "" || len(source.Messages) != 1 ||
				source.Messages[0].MessageRef == "" || source.Messages[0].BodyText != oauthProductThreadBody(threadID) || source.Duplicate {
				t.Fatal("explicit Gmail capture did not bind the one selected synthetic message")
			}
			digest := sha256.Sum256([]byte(oauthProductThreadJSON(threadID, true)))
			if source.SHA256 != hex.EncodeToString(digest[:]) {
				t.Fatal("captured source digest does not match the exact fake provider response")
			}
			return source
		}
		firstSource := capture(page.Threads[0].Handle, "thread-synthetic-1")
		lists, metadata, full = provider.threadReadCounts()
		if lists != 1 || metadata != 3 || full != 1 {
			t.Fatalf("provider reads after first explicit capture: list=%d metadata=%d full=%d; want one full thread only", lists, metadata, full)
		}
		secondSource := capture(page.Threads[1].Handle, "thread-synthetic-2")
		if secondSource.SourceRef == firstSource.SourceRef {
			t.Fatal("two selected synthetic threads resolved to one stored source")
		}
		lists, metadata, full = provider.threadReadCounts()
		if lists != 1 || metadata != 4 || full != 2 {
			t.Fatalf("provider reads after second explicit capture: list=%d metadata=%d full=%d; want two selected full threads", lists, metadata, full)
		}
		afterCaptureTokens, afterCaptureProfiles, afterCaptureUnexpected := provider.counts()
		if afterCaptureProfiles-beforeListProfiles != 3 || afterCaptureUnexpected != 0 {
			t.Fatalf("provider selection/profile rechecks=%d unexpected=%d; want one profile per list/capture and no other call", afterCaptureProfiles-beforeListProfiles, afterCaptureUnexpected)
		}
		readSource := func(ref string) gmail.CapturedThread {
			t.Helper()
			body := checkResponse(t, call(t, http.MethodGet, "/api/v1/gmail/sources/"+ref, nil), http.StatusOK)
			var readback struct {
				Source struct {
					SourceRef string `json:"source_ref"`
					SHA256    string `json:"sha256"`
				} `json:"source"`
				Thread gmail.CapturedThread `json:"thread"`
			}
			if err := json.Unmarshal([]byte(body), &readback); err != nil || readback.Source.SourceRef != ref ||
				readback.Source.SHA256 != readback.Thread.SHA256 || readback.Thread.SourceRef != ref {
				t.Fatal("local source readback lost exact source reference or digest")
			}
			return readback.Thread
		}
		if readback := readSource(firstSource.SourceRef); !reflect.DeepEqual(readback.Messages, firstSource.Messages) {
			t.Fatal("local source readback changed the selected message or passage text")
		}
		if readback := readSource(secondSource.SourceRef); !reflect.DeepEqual(readback.Messages, secondSource.Messages) {
			t.Fatal("local sibling source readback changed its selected message")
		}

		itemsResponse := call(t, http.MethodGet, "/api/v1/passport/context/items", nil)
		itemsETag := itemsResponse.Header.Get("ETag")
		itemsBody := checkResponse(t, itemsResponse, http.StatusOK)
		var beforeSave struct {
			StoreID  string                        `json:"store_id"`
			Revision uint64                        `json:"revision"`
			Items    []agentcontext.ContinuityItem `json:"items"`
		}
		if err := json.Unmarshal([]byte(itemsBody), &beforeSave); err != nil || itemsETag == "" || beforeSave.StoreID == "" || len(beforeSave.Items) != 0 {
			t.Fatal("Passport did not offer an exact empty-store review and revision precondition")
		}
		message := firstSource.Messages[0]
		quote := "owner-selected passage"
		startByte := strings.Index(message.BodyText, quote)
		if startByte < 0 {
			t.Fatal("chosen synthetic passage was absent from the selected message")
		}
		ownerWording := "Synthetic owner note about the selected passage."
		passageJSON, err := json.Marshal(map[string]any{
			"title": "Synthetic owner-reviewed note", "body": ownerWording,
			"start_byte": startByte, "end_byte": startByte + len(quote), "quote": quote, "confirm_exact_passage": true,
		})
		if err != nil {
			t.Fatalf("marshal exact synthetic Passport review: %v", err)
		}
		saveRecorder := syntheticGmailRequestWithIfMatch(t, runtime.api,
			"/api/v1/passport/context/gmail/"+firstSource.SourceRef+"/"+message.MessageRef,
			passageJSON, sessionID, itemsETag)
		saveBody := checkResponse(t, saveRecorder.Result(), http.StatusCreated)
		var saved struct {
			Item             agentcontext.ContinuityItem `json:"item"`
			StoreID          string                      `json:"store_id"`
			Revision         uint64                      `json:"revision"`
			ReadbackVerified bool                        `json:"readback_verified"`
		}
		if err := json.Unmarshal([]byte(saveBody), &saved); err != nil || !saved.ReadbackVerified || saved.StoreID != beforeSave.StoreID ||
			saved.Revision != beforeSave.Revision+1 || saved.Item.ID == "" || len(saved.Item.Versions) != 1 {
			t.Fatal("cited Passport save lacked exact revision and verified one-item readback")
		}
		messageDigest := sha256.Sum256([]byte(message.BodyText))
		quoteDigest := sha256.Sum256([]byte(quote))
		wantProvenance := &agentcontext.ContinuityProvenance{
			SourceID: firstSource.SourceRef, SourceKind: "gmail", SourceRef: firstSource.SourceRef,
			MessageRef: message.MessageRef, SourceSHA256: firstSource.SHA256,
			MessageSHA256: hex.EncodeToString(messageDigest[:]), StartByte: startByte, EndByte: startByte + len(quote),
			QuoteSHA256: hex.EncodeToString(quoteDigest[:]), CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
		}
		if version := saved.Item.Versions[0]; version.Title != "Synthetic owner-reviewed note" || version.Body != ownerWording ||
			version.Provenance == nil || *version.Provenance != *wantProvenance {
			t.Fatal("saved Passport item changed owner wording or exact source, message, and passage citation")
		}
		var savedSnapshot struct {
			StoreID  string                        `json:"store_id"`
			Revision uint64                        `json:"revision"`
			Items    []agentcontext.ContinuityItem `json:"items"`
		}
		readSaved := checkResponse(t, call(t, http.MethodGet, "/api/v1/passport/context/items", nil), http.StatusOK)
		if err := json.Unmarshal([]byte(readSaved), &savedSnapshot); err != nil || savedSnapshot.StoreID != saved.StoreID ||
			savedSnapshot.Revision != saved.Revision || len(savedSnapshot.Items) != 1 || !reflect.DeepEqual(savedSnapshot.Items[0], saved.Item) {
			t.Fatal("Passport local readback did not preserve the one cited owner-reviewed item")
		}
		providerTokens, providerProfiles, providerUnexpected := provider.counts()
		providerLists, providerMetadata, providerFull := provider.threadReadCounts()
		if providerTokens != afterCaptureTokens || providerProfiles != afterCaptureProfiles || providerUnexpected != afterCaptureUnexpected ||
			providerLists != lists || providerMetadata != metadata || providerFull != full {
			t.Fatal("local source readback or Passport save contacted Gmail beyond the reviewed captures")
		}

		disconnectBody := checkResponse(t, call(t, http.MethodDelete, "/api/v1/gmail/account", nil), http.StatusOK)
		var disconnected struct {
			Disconnected              bool `json:"disconnected"`
			RetainedSourceCount       int  `json:"retained_source_count"`
			RetainedSourceCountCapped bool `json:"retained_source_count_capped"`
			ImportedSourcesRemain     bool `json:"imported_sources_remain"`
		}
		if err := json.Unmarshal([]byte(disconnectBody), &disconnected); err != nil || !disconnected.Disconnected ||
			disconnected.RetainedSourceCount != 2 || disconnected.RetainedSourceCountCapped || !disconnected.ImportedSourcesRemain {
			t.Fatal("disconnect did not report two retained local sources separately from account permission")
		}
		checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/threads", selectionJSON), http.StatusConflict)
		checkResponse(t, call(t, http.MethodPost, "/api/v1/gmail/threads/"+page.Threads[0].Handle+"/capture", nil), http.StatusConflict)
		if readback := readSource(firstSource.SourceRef); !reflect.DeepEqual(readback.Messages, firstSource.Messages) {
			t.Fatal("disconnect removed the locally retained cited source")
		}
		if readback := readSource(secondSource.SourceRef); !reflect.DeepEqual(readback.Messages, secondSource.Messages) {
			t.Fatal("disconnect removed the independent retained sibling source")
		}
		checkResponse(t, call(t, http.MethodGet, "/api/v1/passport/context/items", nil), http.StatusOK)

		forgetPath := "/api/v1/passport/gmail-sources/" + firstSource.SourceRef
		previewResponse := call(t, http.MethodGet, forgetPath+"/forget-preview", nil)
		previewETag := previewResponse.Header.Get("ETag")
		previewBody := checkResponse(t, previewResponse, http.StatusOK)
		var preview struct {
			SourceRef              string `json:"source_ref"`
			SourceSHA256           string `json:"source_sha256"`
			SafeToForget           bool   `json:"safe_to_forget"`
			ProviderMessageDeleted bool   `json:"provider_message_deleted"`
			DerivedContext         []struct {
				ItemID string `json:"item_id"`
			} `json:"derived_context"`
		}
		if err := json.Unmarshal([]byte(previewBody), &preview); err != nil || previewETag == "" ||
			preview.SourceRef != firstSource.SourceRef || preview.SourceSHA256 != firstSource.SHA256 ||
			!preview.SafeToForget || preview.ProviderMessageDeleted || len(preview.DerivedContext) != 1 ||
			preview.DerivedContext[0].ItemID != saved.Item.ID {
			t.Fatal("scoped forget preview did not bind the exact source digest and derived Passport item")
		}
		forgetJSON, err := json.Marshal(map[string]any{
			"source_sha256": firstSource.SHA256, "expected_context_item_ids": []string{saved.Item.ID}, "confirm_exact_deletion": true,
		})
		if err != nil {
			t.Fatalf("marshal exact synthetic source forget request: %v", err)
		}
		forgetRecorder := syntheticGmailRequestWithIfMatch(t, runtime.api, forgetPath+"/forget", forgetJSON, sessionID, previewETag)
		forgetBody := checkResponse(t, forgetRecorder.Result(), http.StatusOK)
		var forgotten struct {
			ReadbackVerified bool `json:"readback_verified"`
			Result           struct {
				SourceAbsentFromActiveStore bool `json:"source_absent_from_active_store"`
				ContinuityItemsRemoved      int  `json:"continuity_items_removed"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(forgetBody), &forgotten); err != nil || !forgotten.ReadbackVerified ||
			!forgotten.Result.SourceAbsentFromActiveStore || forgotten.Result.ContinuityItemsRemoved != 1 {
			t.Fatal("scoped forget lacked verified active-store source and derived-context removal")
		}
		var afterForget struct {
			Revision uint64                        `json:"revision"`
			Items    []agentcontext.ContinuityItem `json:"items"`
		}
		contextAfter := checkResponse(t, call(t, http.MethodGet, "/api/v1/passport/context/items", nil), http.StatusOK)
		if err := json.Unmarshal([]byte(contextAfter), &afterForget); err != nil || afterForget.Revision != saved.Revision+1 || len(afterForget.Items) != 0 {
			t.Fatal("scoped forget did not remove the cited item at the next Passport revision")
		}
		checkResponse(t, call(t, http.MethodGet, "/api/v1/gmail/sources/"+firstSource.SourceRef, nil), http.StatusNotFound)
		if readback := readSource(secondSource.SourceRef); !reflect.DeepEqual(readback.Messages, secondSource.Messages) {
			t.Fatal("scoped forget changed or removed the unrelated sibling source")
		}
		indexBody := checkResponse(t, call(t, http.MethodGet, "/api/v1/gmail/sources?limit=5", nil), http.StatusOK)
		if strings.Contains(indexBody, firstSource.SourceRef) || !strings.Contains(indexBody, secondSource.SourceRef) {
			t.Fatal("source index after scoped forget did not retain only the sibling source")
		}
		finalTokens, finalProfiles, finalUnexpected := provider.counts()
		finalLists, finalMetadata, finalFull := provider.threadReadCounts()
		if finalTokens != providerTokens || finalProfiles != providerProfiles || finalUnexpected != providerUnexpected ||
			finalLists != providerLists || finalMetadata != providerMetadata || finalFull != providerFull {
			t.Fatal("local Passport save, disconnect, or scoped deletion contacted Gmail or attempted a provider write")
		}
	})
}
