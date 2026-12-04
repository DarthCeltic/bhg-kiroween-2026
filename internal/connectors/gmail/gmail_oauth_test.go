package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

type countingOAuthBrowser struct {
	inner *fakeBrowser
	calls int
}

func (browser *countingOAuthBrowser) OpenURL(ctx context.Context, target string) error {
	browser.calls++
	return browser.inner.OpenURL(ctx, target)
}

type blockingOAuthBrowser struct {
	inner   *fakeBrowser
	entered chan struct{}
	release chan struct{}
}

func (browser *blockingOAuthBrowser) OpenURL(ctx context.Context, target string) error {
	close(browser.entered)
	select {
	case <-browser.release:
		return browser.inner.OpenURL(ctx, target)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestDesktopOAuthUsesPKCEOneUseStateAndPersistsBoundTokens(t *testing.T) {
	client, google, credentials, mailbox, _, browser, _ := newAuthenticatedTestClient(t)
	browser.mu.Lock()
	authorizationURL := browser.openedURL
	callbackStatus, callbackPath := browser.callbackStatus, browser.callbackPath
	browser.mu.Unlock()
	parsed, err := url.Parse(authorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if parsed.Host != "accounts.google.com" || query.Get("scope") != ScopeReadOnly || query.Get("response_type") != "code" || query.Get("code_challenge_method") != "S256" || query.Get("access_type") != "offline" {
		t.Fatalf("authorization URL parameters = %v, want Desktop PKCE + offline + exact Gmail readonly scope", query)
	}
	if strings.Contains(authorizationURL, "client_secret") || callbackStatus != 200 || callbackPath != "/complete" {
		t.Fatalf("browser flow exposed a client secret or left callback query active: status=%d path=%q", callbackStatus, callbackPath)
	}
	if google.tokenCalls != 1 || google.profileCalls != 1 || google.attachmentCalls != 0 {
		t.Fatalf("OAuth requests = token:%d profile:%d attachments:%d, want 1, 1, 0", google.tokenCalls, google.profileCalls, google.attachmentCalls)
	}
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(after OAuth) = %v, want nil", err)
	}
	if account.Email != "owner@example.test" || account.Fingerprint == account.Email || len(account.Fingerprint) != 64 || account.History.StartHistoryID != "101" {
		t.Fatalf("stored account = %+v, want protected display metadata, non-identifying fingerprint, initial cursor", account)
	}
	data := credentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint))
	var bundle tokenBundle
	if err := json.Unmarshal(data, &bundle); err != nil || bundle.AccessToken != "synthetic-access-token" || bundle.RefreshToken != "synthetic-refresh-token" || bundle.Scope != ScopeReadOnly {
		t.Fatalf("protected fake token bundle = %+v err=%v, want exact read-only tokens in the vault", bundle, err)
	}
	view, err := client.Account(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("Account(owner session) = %v, want nil", err)
	}
	encoded, _ := json.Marshal(view)
	if strings.Contains(string(encoded), "synthetic-access-token") || strings.Contains(string(encoded), "synthetic-refresh-token") || strings.Contains(string(encoded), "verifier") {
		t.Fatalf("Account view leaked OAuth material: %s", encoded)
	}
}

type validatorWithoutCommitLease struct{ OwnerSessionValidator }

func TestOAuthStartWithoutOwnerCommitLeaseDoesNotOpenBrowser(t *testing.T) {
	google := &fakeGoogle{}
	browser := &fakeBrowser{google: google}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: newFakeCredentialStore(), Mailbox: newFakeMailboxStore(),
		Browser: browser, OwnerSessions: validatorWithoutCommitLease{newFakeSessions()},
	}, google)
	if err != nil {
		t.Fatalf("newClient(synthetic validator-only fixture) = %v", err)
	}
	if _, err := client.StartConnect(context.Background(), testOwner); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("StartConnect(without atomic owner commit lease) = %v, want unavailable", err)
	}
	browser.mu.Lock()
	opened := browser.openedURL
	browser.mu.Unlock()
	if opened != "" {
		t.Fatal("missing owner commit lease opened a Google consent browser")
	}
}

func TestBrokeredAuthorizationURLIsOwnerBoundAndOneTime(t *testing.T) {
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: newFakeCredentialStore(),
		Mailbox: newFakeMailboxStore(), Browser: NewBrokeredBrowserOpener(), OwnerSessions: newFakeSessions(),
	}, &fakeGoogle{})
	if err != nil {
		t.Fatalf("newClient(brokered synthetic dependencies) = %v, want nil", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(brokered synthetic flow) = %v, want nil", err)
	}
	t.Cleanup(func() { _ = client.CancelConnect(context.Background(), testOwner, flow.ID) })

	otherSession := testOwner
	otherSession.SessionID = "other-synthetic-session"
	if authorizationURL, err := client.TakeAuthorizationURLForBroker(context.Background(), otherSession, flow.ID); !errors.Is(err, ErrOwnerSessionInvalid) || authorizationURL != "" {
		t.Fatalf("TakeAuthorizationURLForBroker(other owner session) = %q, %v; want no URL and owner rejection", authorizationURL, err)
	}
	authorizationURL, err := client.TakeAuthorizationURLForBroker(context.Background(), testOwner, flow.ID)
	if err != nil {
		t.Fatalf("TakeAuthorizationURLForBroker(exact flow) = %v, want nil", err)
	}
	parsed, err := url.Parse(authorizationURL)
	if err != nil || parsed.Query().Get("scope") != ScopeReadOnly || parsed.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("broker authorization URL = %q, parse error %v; want exact Gmail read-only PKCE URL", authorizationURL, err)
	}
	if strings.Contains(authorizationURL, "code_verifier") || strings.Contains(authorizationURL, "client_secret") {
		t.Fatalf("broker authorization URL exposed PKCE verifier or client secret: %q", authorizationURL)
	}
	if secondURL, secondErr := client.TakeAuthorizationURLForBroker(context.Background(), testOwner, flow.ID); !errors.Is(secondErr, ErrAuthorizationURLHandoffInProgress) || secondURL != "" {
		t.Fatalf("TakeAuthorizationURLForBroker(concurrent retry) = %q, %v; want pending handoff without a second URL", secondURL, secondErr)
	}
	if err := client.AcknowledgeAuthorizationURLBrokerLaunch(context.Background(), testOwner, flow.ID); err != nil {
		t.Fatalf("AcknowledgeAuthorizationURLBrokerLaunch(exact flow) = %v, want nil", err)
	}
	retriedFlow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil || retriedFlow.ID != flow.ID {
		t.Fatalf("StartConnect(reopened owner flow) = %+v, %v; want same live flow", retriedFlow, err)
	}
	if secondURL, secondErr := client.TakeAuthorizationURLForBroker(context.Background(), testOwner, flow.ID); !errors.Is(secondErr, ErrAuthorizationURLAlreadyOpened) || secondURL != "" {
		t.Fatalf("TakeAuthorizationURLForBroker(acknowledged retry) = %q, %v; want already-opened status without a second URL", secondURL, secondErr)
	}
}

func TestBrokeredAuthorizationURLConfirmedLaunchFailureNeedsFreshFlow(t *testing.T) {
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: newFakeCredentialStore(),
		Mailbox: newFakeMailboxStore(), Browser: NewBrokeredBrowserOpener(), OwnerSessions: newFakeSessions(),
	}, &fakeGoogle{})
	if err != nil {
		t.Fatalf("newClient(brokered synthetic dependencies) = %v, want nil", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(brokered synthetic flow) = %v, want nil", err)
	}
	t.Cleanup(func() { _ = client.CancelConnect(context.Background(), testOwner, flow.ID) })
	if _, err := client.TakeAuthorizationURLForBroker(context.Background(), testOwner, flow.ID); err != nil {
		t.Fatalf("TakeAuthorizationURLForBroker(exact flow) = %v, want nil", err)
	}
	if err := client.RejectAuthorizationURLBrokerLaunch(context.Background(), testOwner, flow.ID); err != nil {
		t.Fatalf("RejectAuthorizationURLBrokerLaunch(confirmed failure) = %v, want nil", err)
	}
	if authorizationURL, err := client.TakeAuthorizationURLForBroker(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrAuthorizationURLHandoffFailed) || authorizationURL != "" {
		t.Fatalf("TakeAuthorizationURLForBroker(failed launch retry) = %q, %v; want failed state without reopening a consumed URL", authorizationURL, err)
	}
}

func TestConnectRequiresExplicitDisconnectForLiveAccountButAllowsLostCredentialRecovery(t *testing.T) {
	client, google, credentials, mailbox, _, browser, _ := newAuthenticatedTestClient(t)
	account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil {
		t.Fatalf("LoadConnectedAccount(active) = %v, want nil", err)
	}
	initialCursor, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
	if err != nil || initialCursor.StartHistoryID != "101" {
		t.Fatalf("LoadHistoryState(active) = %+v, %v; want the synthetic initial cursor", initialCursor, err)
	}
	credentialKey := credentialBinding(testOwner.OwnerID, account.Fingerprint)
	if len(credentials.raw(credentialKey)) == 0 {
		t.Fatal("connected synthetic account has no protected credential")
	}

	google.mu.Lock()
	callsBefore := google.externalCalls
	google.mu.Unlock()
	browser.mu.Lock()
	openedBefore := browser.openedURL
	browser.mu.Unlock()
	if _, err := client.StartConnect(context.Background(), testOwner); !errors.Is(err, ErrDisconnectRequired) {
		t.Fatalf("StartConnect(active account) = %v, want explicit-disconnect requirement", err)
	}
	google.mu.Lock()
	callsAfter := google.externalCalls
	google.mu.Unlock()
	browser.mu.Lock()
	openedAfter := browser.openedURL
	browser.mu.Unlock()
	if callsAfter != callsBefore || openedAfter != openedBefore {
		t.Fatalf("StartConnect(active account) reached OAuth/provider: calls %d->%d, browser URL changed=%t; want refusal before side effects", callsBefore, callsAfter, openedAfter != openedBefore)
	}
	if err := credentials.Save(context.Background(), credentialKey, []byte("[SYNTHETIC CORRUPT TOKEN BUNDLE]")); err != nil {
		t.Fatalf("Save(corrupt synthetic credential) = %v, want nil", err)
	}
	if _, err := client.StartConnect(context.Background(), testOwner); !errors.Is(err, ErrProtectedCredentialUnavailable) {
		t.Fatalf("StartConnect(corrupt stored credential) = %v, want fail-closed protected-credential error", err)
	}
	google.mu.Lock()
	callsAfterCorrupt := google.externalCalls
	google.mu.Unlock()
	browser.mu.Lock()
	openedAfterCorrupt := browser.openedURL
	browser.mu.Unlock()
	if callsAfterCorrupt != callsBefore || openedAfterCorrupt != openedBefore {
		t.Fatalf("StartConnect(corrupt credential) reached OAuth/provider: calls %d->%d, browser URL changed=%t; want refusal before side effects", callsBefore, callsAfterCorrupt, openedAfterCorrupt != openedBefore)
	}
	current, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil || current.Fingerprint != account.Fingerprint || string(credentials.raw(credentialKey)) != "[SYNTHETIC CORRUPT TOKEN BUNDLE]" {
		t.Fatalf("account after refused replacement = %+v err=%v credential-bytes=%d; want prior account and credential retained", current, err, len(credentials.raw(credentialKey)))
	}

	if err := credentials.Delete(context.Background(), credentialKey); err != nil {
		t.Fatalf("Delete(synthetic credential to model expiry) = %v, want nil", err)
	}
	view, err := client.Account(context.Background(), testOwner)
	if err != nil || view.Permission != PermissionReconsentRequired {
		t.Fatalf("Account(after missing credential) = %+v, %v; want recoverable reconsent state", view, err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(after credential loss) = %v, want bounded fresh-consent flow", err)
	}
	reconnected, err := client.WaitConnect(context.Background(), testOwner, flow.ID)
	if err != nil || reconnected.Permission != PermissionConnected || reconnected.Fingerprint != account.Fingerprint {
		t.Fatalf("WaitConnect(same-account recovery) = %+v, %v; want same synthetic account reconnected", reconnected, err)
	}
	if err := client.Disconnect(context.Background(), testOwner); err != nil {
		t.Fatalf("Disconnect(before account replacement) = %v, want explicit lifecycle reset", err)
	}
	if len(credentials.raw(credentialKey)) != 0 {
		t.Fatal("explicit Disconnect left the synthetic account credential in protected storage")
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("LoadConnectedAccount(after Disconnect) = %v, want removed connection and cursor metadata", err)
	}
	if _, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("LoadHistoryState(after Disconnect) = %v, want old account cursor removed", err)
	}
	replacementFlow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(after explicit Disconnect) = %v, want owner-approved account replacement flow", err)
	}
	if replacement, err := client.WaitConnect(context.Background(), testOwner, replacementFlow.ID); err != nil || replacement.Permission != PermissionConnected {
		t.Fatalf("WaitConnect(after explicit Disconnect) = %+v, %v; want fresh connection", replacement, err)
	}
}

func TestStartConnectReplaysOnlyLaunchedFlowForExactOwnerSession(t *testing.T) {
	google := &fakeGoogle{}
	browser := &fakeBrowser{google: google}
	countingBrowser := &countingOAuthBrowser{inner: browser}
	sessions := newFakeSessions()
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: newFakeCredentialStore(),
		Mailbox: newFakeMailboxStore(), Browser: countingBrowser, OwnerSessions: sessions,
		FlowTimeout: 5 * time.Second, HTTPTimeout: 2 * time.Second, Now: time.Now,
	}, google)
	if err != nil {
		t.Fatalf("newClient(synthetic browser): %v", err)
	}
	first, err := client.StartConnect(context.Background(), testOwner)
	if err != nil || first.Scope != ScopeReadOnly {
		t.Fatalf("StartConnect(first synthetic flow) = %+v, %v; want exact read-only flow", first, err)
	}
	t.Cleanup(func() { _ = client.CancelConnect(context.Background(), testOwner, first.ID) })
	browser.mu.Lock()
	opened := browser.openedURL
	browser.mu.Unlock()
	if opened == "" {
		t.Fatal("the first flow did not open the synthetic system browser")
	}

	replayed, err := client.StartConnect(context.Background(), testOwner)
	if err != nil || replayed != first {
		t.Fatalf("StartConnect(exact-session retry) = %+v, %v; want original flow metadata", replayed, err)
	}
	browser.mu.Lock()
	openedAfterRetry := browser.openedURL
	browser.mu.Unlock()
	if openedAfterRetry != opened || countingBrowser.calls != 1 {
		t.Fatalf("exact-session retry changed browser URL or reopened it %d times", countingBrowser.calls)
	}
	otherSession := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "different-synthetic-session"}
	sessions.setValid(otherSession, true)
	if _, err := client.StartConnect(context.Background(), otherSession); !errors.Is(err, ErrConnectInProgress) {
		t.Fatalf("StartConnect(other owner session) = %v; want the existing flow withheld", err)
	}
	parsed, err := url.Parse(opened)
	if err != nil {
		t.Fatal(err)
	}
	callback, err := url.Parse(parsed.Query().Get("redirect_uri"))
	if err != nil {
		t.Fatal(err)
	}
	query := callback.Query()
	query.Set("state", parsed.Query().Get("state"))
	query.Set("code", "synthetic-authorization-code")
	callback.RawQuery = query.Encode()
	response, err := http.Get(callback.String())
	if err != nil {
		t.Fatalf("synthetic callback: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("synthetic callback status = %d, want completion page", response.StatusCode)
	}
	account, err := client.WaitConnect(context.Background(), testOwner, replayed.ID)
	if err != nil || account.Scope != ScopeReadOnly || account.Permission != PermissionConnected {
		t.Fatalf("WaitConnect(replayed flow) = %+v, %v; want exact read-only connection", account, err)
	}
	google.mu.Lock()
	tokenCalls, profileCalls := google.tokenCalls, google.profileCalls
	google.mu.Unlock()
	if tokenCalls != 1 || profileCalls != 1 {
		t.Fatalf("synthetic provider calls after replay = token %d profile %d; want one callback exchange", tokenCalls, profileCalls)
	}
}

func TestStartConnectDoesNotReplayBeforeBrowserLaunchCompletes(t *testing.T) {
	google := &fakeGoogle{}
	browser := &blockingOAuthBrowser{
		inner: &fakeBrowser{google: google}, entered: make(chan struct{}), release: make(chan struct{}),
	}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: newFakeCredentialStore(),
		Mailbox: newFakeMailboxStore(), Browser: browser, OwnerSessions: newFakeSessions(),
		FlowTimeout: 5 * time.Second, HTTPTimeout: 2 * time.Second, Now: time.Now,
	}, google)
	if err != nil {
		t.Fatalf("newClient(blocking synthetic browser): %v", err)
	}
	type startResult struct {
		flow OAuthFlow
		err  error
	}
	first := make(chan startResult, 1)
	go func() {
		flow, startErr := client.StartConnect(context.Background(), testOwner)
		first <- startResult{flow: flow, err: startErr}
	}()
	select {
	case <-browser.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("synthetic browser launch did not start")
	}
	if flow, err := client.StartConnect(context.Background(), testOwner); !errors.Is(err, ErrConnectInProgress) || flow.ID != "" {
		t.Fatalf("StartConnect(before browser launch completes) = %+v, %v; want no replayable flow ID", flow, err)
	}
	close(browser.release)
	result := <-first
	if result.err != nil || result.flow.ID == "" {
		t.Fatalf("StartConnect(after browser launch) = %+v, %v; want original flow", result.flow, result.err)
	}
	t.Cleanup(func() { _ = client.CancelConnect(context.Background(), testOwner, result.flow.ID) })
	if replay, err := client.StartConnect(context.Background(), testOwner); err != nil || replay != result.flow {
		t.Fatalf("StartConnect(after launch completion) = %+v, %v; want original read-only flow", replay, err)
	}
}

func TestOAuthStateMismatchAndWrongOwnerSessionNeverExchangeCode(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
	browser := &fakeBrowser{google: google, callback: true, wrongState: true}
	client := makeTestClient(t, browser, google, credentials, mailbox, sessions, time.Now, time.Second)
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(wrong-state fixture) = %v, want nil", err)
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrCallbackRejected) {
		t.Fatalf("WaitConnect(wrong state) = %v, want ErrCallbackRejected", err)
	}
	if google.tokenCalls != 0 {
		t.Fatalf("token requests after mismatched state = %d, want 0", google.tokenCalls)
	}
	browser.mu.Lock()
	callbackStatus, callbackPath := browser.callbackStatus, browser.callbackPath
	browser.mu.Unlock()
	if callbackStatus != http.StatusOK || callbackPath != "/complete" {
		t.Fatalf("mismatched callback remained on a query-bearing browser URL: status=%d path=%q", callbackStatus, callbackPath)
	}
	otherSession := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "other-session"}
	if _, err := client.WaitConnect(context.Background(), otherSession, flow.ID); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("WaitConnect(wrong owner session) = %v, want ErrOwnerSessionInvalid", err)
	}
}

func TestOAuthCallbackRevalidatesInitiatingOwnerBeforeCodeExchange(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
	browser := &fakeBrowser{
		google: google, callback: true,
		beforeCallback: func() { sessions.setValid(testOwner, false) },
		afterCallback:  func() { sessions.setValid(testOwner, true) },
	}
	client := makeTestClient(t, browser, google, credentials, mailbox, sessions, time.Now, time.Second)
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(owner revoked before callback) = %v, want flow to start", err)
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("WaitConnect(owner revoked during callback) = %v, want ErrOwnerSessionInvalid", err)
	}
	if google.tokenCalls != 0 || google.profileCalls != 0 {
		t.Fatalf("OAuth requests after callback owner revocation = token:%d profile:%d, want zero", google.tokenCalls, google.profileCalls)
	}
	if _, err := client.Account(context.Background(), testOwner); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Account(after callback owner revocation) = %v, want no stored account", err)
	}
	credentials.mu.Lock()
	credentialCount := len(credentials.items)
	credentials.mu.Unlock()
	if credentialCount != 0 {
		t.Fatalf("callback owner revocation persisted %d credential bundle(s), want none", credentialCount)
	}
	browser.mu.Lock()
	callbackStatus, callbackPath := browser.callbackStatus, browser.callbackPath
	browser.mu.Unlock()
	if callbackStatus != http.StatusOK || callbackPath != "/complete" {
		t.Fatalf("callback URL cleanup after owner revocation = %d %q, want clean completion path", callbackStatus, callbackPath)
	}
}

func TestOAuthDeniedCallbackDoesNotExchangeAccompanyingCodeOrStoreCredentials(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
	// The synthetic loopback response deliberately includes both access_denied
	// and a code. A denial must consume the state without redeeming that code.
	browser := &fakeBrowser{google: google, callback: true, consentError: "access_denied"}
	client := makeTestClient(t, browser, google, credentials, mailbox, sessions, time.Now, time.Second)
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(consent-denied fixture) = %v, want nil before callback is processed", err)
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrConsentDenied) {
		t.Fatalf("WaitConnect(consent-denied callback) = %v, want ErrConsentDenied", err)
	}
	if google.tokenCalls != 0 || google.profileCalls != 0 {
		t.Fatalf("OAuth work after denied callback = token:%d profile:%d; want no code exchange or profile lookup", google.tokenCalls, google.profileCalls)
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("LoadConnectedAccount(after denied callback) = %v; want no connected account", err)
	}
	credentials.mu.Lock()
	credentialCount := len(credentials.items)
	credentials.mu.Unlock()
	if credentialCount != 0 {
		t.Fatalf("denied callback stored %d credential bundle(s); want none", credentialCount)
	}
	browser.mu.Lock()
	callbackStatus, callbackPath := browser.callbackStatus, browser.callbackPath
	browser.mu.Unlock()
	if callbackStatus != http.StatusOK || callbackPath != "/complete" {
		t.Fatalf("denied callback cleanup = %d %q; want clean completion page without query parameters", callbackStatus, callbackPath)
	}
}

func TestOAuthCallbackReplayIsRejectedAndCleanedFromBrowserURL(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
	browser := &fakeBrowser{google: google, callback: true, replayCallback: true}
	client := makeTestClient(t, browser, google, credentials, mailbox, sessions, time.Now, time.Second)
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(replay fixture) = %v, want nil", err)
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); err != nil {
		t.Fatalf("WaitConnect(first valid callback) = %v, want nil", err)
	}
	browser.mu.Lock()
	replayStatus, replayPath := browser.replayStatus, browser.replayPath
	callbackStatus, callbackPath := browser.callbackStatus, browser.callbackPath
	browser.mu.Unlock()
	if replayStatus != http.StatusSeeOther || replayPath != oauthCallbackPath || callbackStatus != http.StatusOK || callbackPath != "/complete" {
		t.Fatalf("callback replay/cleanup = replay %d %q, final %d %q; want replay redirect then clean completion page", replayStatus, replayPath, callbackStatus, callbackPath)
	}
	if google.tokenCalls != 1 {
		t.Fatalf("replayed OAuth callback exchanged code %d times, want exactly once", google.tokenCalls)
	}
}

func TestConnectCancellationAndTimeoutAreBounded(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
	browser := &fakeBrowser{google: google}
	client := makeTestClient(t, browser, google, credentials, mailbox, sessions, time.Now, time.Second)
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(cancel fixture) = %v, want nil", err)
	}
	if err := client.CancelConnect(context.Background(), testOwner, flow.ID); err != nil {
		t.Fatalf("CancelConnect(owner flow) = %v, want nil", err)
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrConnectFlowCancelled) {
		t.Fatalf("WaitConnect(cancelled flow) = %v, want ErrConnectFlowCancelled", err)
	}
	if google.tokenCalls != 0 {
		t.Fatalf("token requests after cancellation = %d, want 0", google.tokenCalls)
	}

	timeoutClient := makeTestClient(t, &fakeBrowser{google: google}, google, newFakeCredentialStore(), newFakeMailboxStore(), sessions, time.Now, 25*time.Millisecond)
	timeoutFlow, err := timeoutClient.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect(timeout fixture) = %v, want nil", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := timeoutClient.WaitConnect(ctx, testOwner, timeoutFlow.ID); !errors.Is(err, ErrConnectFlowExpired) {
		t.Fatalf("WaitConnect(expired flow) = %v, want ErrConnectFlowExpired", err)
	}
}

func TestMissingProtectedDependenciesFailClosed(t *testing.T) {
	if _, err := NewClient(Config{ClientID: "test-client.apps.googleusercontent.com", Browser: &fakeBrowser{}, OwnerSessions: newFakeSessions()}); !errors.Is(err, ErrProtectedCredentialUnavailable) {
		t.Fatalf("NewClient(missing credential store) = %v, want protected credential unavailable", err)
	}
	if _, err := NewClient(Config{ClientID: "test-client.apps.googleusercontent.com", Credentials: newFakeCredentialStore(), Browser: &fakeBrowser{}, OwnerSessions: newFakeSessions()}); !errors.Is(err, ErrProtectedMailboxUnavailable) {
		t.Fatalf("NewClient(missing mailbox store) = %v, want protected mailbox unavailable", err)
	}
}
