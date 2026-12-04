package gmail

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

func TestOAuthCancelWinsBeforeCredentialCommit(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
	browser := &fakeBrowser{google: google}
	profile := &lateProfileTransport{inner: google, started: make(chan struct{}), release: make(chan struct{}), returned: make(chan struct{})}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: time.Second, HTTPTimeout: 2 * time.Second,
	}, profile)
	if err != nil {
		t.Fatalf("newClient(synthetic late-profile transport) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	callback := oauthCallbackURL(t, browser)
	callbackResult := make(chan error, 1)
	go func() {
		response, requestErr := http.Get(callback)
		if requestErr != nil {
			callbackResult <- requestErr
			return
		}
		_ = response.Body.Close()
		callbackResult <- nil
	}()
	select {
	case <-profile.started:
	case <-time.After(time.Second):
		t.Fatal("OAuth callback did not reach the blocked synthetic profile response")
	}
	if err := client.CancelConnect(context.Background(), testOwner, flow.ID); err != nil {
		t.Fatalf("CancelConnect(before credential commit) = %v", err)
	}
	close(profile.release)
	select {
	case <-profile.returned:
	case <-time.After(time.Second):
		t.Fatal("late synthetic profile response did not return to the OAuth client")
	}
	select {
	case <-callbackResult:
		// Cancelling finishes the flow and shuts down its one-use loopback
		// listener; the callback may therefore observe a closed connection.
	case <-time.After(time.Second):
		t.Fatal("loopback callback did not drain after cancellation")
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrConnectFlowCancelled) {
		t.Fatalf("WaitConnect(cancel wins) = %v, want ErrConnectFlowCancelled", err)
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("connected account after cancel-wins race = %v, want no account", err)
	}
	credentials.mu.Lock()
	defer credentials.mu.Unlock()
	for key := range credentials.items {
		if stringsHasPurpose(key, credentialPurpose) {
			t.Fatalf("OAuth token bundle persisted after cancellation: binding key %q", key)
		}
	}
}

func TestOAuthOwnerRevokedDuringProfileReadCannotCommitCredentials(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := newFakeSessions()
	browser := &fakeBrowser{google: google}
	profile := &lateProfileTransport{inner: google, started: make(chan struct{}), release: make(chan struct{}), returned: make(chan struct{})}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: 5 * time.Second, HTTPTimeout: 2 * time.Second,
	}, profile)
	if err != nil {
		t.Fatalf("newClient(synthetic late-profile transport) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	pending := client.findFlow(testOwner, flow.ID)
	if pending == nil {
		t.Fatal("started OAuth flow is missing")
	}
	callback := oauthCallbackURL(t, browser)
	callbackDone := make(chan struct{})
	go func() {
		response, requestErr := http.Get(callback)
		if requestErr == nil {
			_ = response.Body.Close()
		}
		close(callbackDone)
	}()
	select {
	case <-profile.started:
	case <-time.After(2 * time.Second):
		t.Fatal("OAuth callback did not reach the delayed synthetic profile response")
	}
	sessions.setValid(testOwner, false)
	close(profile.release)
	select {
	case <-pending.done:
	case <-time.After(2 * time.Second):
		t.Fatal("OAuth flow did not finish after the synthetic profile response")
	}
	sessions.setValid(testOwner, true) // Permit owner readback of the denied flow.
	select {
	case <-callbackDone:
	case <-time.After(2 * time.Second):
		t.Fatal("loopback callback did not drain")
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("WaitConnect(owner revoked during provider read) = %v, want ErrOwnerSessionInvalid", err)
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("connected account after owner revocation = %v, want no account", err)
	}
	credentials.mu.Lock()
	defer credentials.mu.Unlock()
	for key := range credentials.items {
		if stringsHasPurpose(key, credentialPurpose) {
			t.Fatalf("OAuth token bundle persisted after owner revocation: binding key %q", key)
		}
	}
}

func TestOAuthRevocationWinsBeforeFinalCommitLease(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := newFakeMailboxStore()
	sessions := &gatedCommitSessions{inner: newFakeSessions(), entered: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-sessions.release:
		default:
			close(sessions.release)
		}
	}()
	browser := &fakeBrowser{google: google}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: 5 * time.Second, HTTPTimeout: 2 * time.Second,
	}, google)
	if err != nil {
		t.Fatalf("newClient(gated synthetic owner lease) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	pending := client.findFlow(testOwner, flow.ID)
	callback := oauthCallbackURL(t, browser)
	callbackDone := make(chan struct{})
	go func() {
		response, requestErr := http.Get(callback)
		if requestErr == nil {
			_ = response.Body.Close()
		}
		close(callbackDone)
	}()
	select {
	case <-sessions.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("OAuth callback did not reach the final local commit lease")
	}
	sessions.inner.setValid(testOwner, false)
	close(sessions.release)
	select {
	case <-pending.done:
	case <-time.After(2 * time.Second):
		t.Fatal("revoked OAuth flow did not finish")
	}
	sessions.inner.setValid(testOwner, true) // Permit readback of the denied flow.
	select {
	case <-callbackDone:
	case <-time.After(2 * time.Second):
		t.Fatal("loopback callback did not drain")
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("WaitConnect(revocation wins final lease) = %v, want owner denial", err)
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("revocation-wins account readback = %v, want no account", err)
	}
	credentials.mu.Lock()
	defer credentials.mu.Unlock()
	for key := range credentials.items {
		if stringsHasPurpose(key, credentialPurpose) {
			t.Fatal("revocation-wins flow retained an OAuth token bundle")
		}
	}
}

func TestOAuthCommitLeaseOrdersRevocationDuringCredentialSave(t *testing.T) {
	google := &fakeGoogle{}
	innerCredentials := newFakeCredentialStore()
	credentials := &blockingCredentialStore{inner: innerCredentials, started: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-credentials.release:
		default:
			close(credentials.release)
		}
	}()
	mailbox := newFakeMailboxStore()
	sessions := newFakeSessions()
	browser := &fakeBrowser{google: google}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: 5 * time.Second, HTTPTimeout: 2 * time.Second,
	}, google)
	if err != nil {
		t.Fatalf("newClient(synthetic blocked credential store) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	pending := client.findFlow(testOwner, flow.ID)
	if pending == nil {
		t.Fatal("started OAuth flow is missing")
	}
	callback := oauthCallbackURL(t, browser)
	callbackDone := make(chan struct{})
	go func() {
		response, requestErr := http.Get(callback)
		if requestErr == nil {
			_ = response.Body.Close()
		}
		close(callbackDone)
	}()
	select {
	case <-credentials.started:
	case <-time.After(2 * time.Second):
		t.Fatal("OAuth callback did not reach the protected credential save")
	}
	revokeStarted, revokeDone := make(chan struct{}), make(chan struct{})
	go func() {
		close(revokeStarted)
		sessions.setValid(testOwner, false)
		close(revokeDone)
	}()
	<-revokeStarted
	revokedBeforeCommit := false
	select {
	case <-revokeDone:
		revokedBeforeCommit = true
	case <-time.After(20 * time.Millisecond):
	}
	close(credentials.release)
	select {
	case <-pending.done:
	case <-time.After(2 * time.Second):
		t.Fatal("OAuth flow did not finish after the protected credential save")
	}
	select {
	case <-revokeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("session revocation did not complete after credential/account commit")
	}
	select {
	case <-callbackDone:
	case <-time.After(2 * time.Second):
		t.Fatal("loopback callback did not drain")
	}
	if revokedBeforeCommit {
		t.Fatal("owner-session revocation completed while the protected credential save was still in flight")
	}
	pending.mu.Lock()
	result := flowResult{account: pending.result, err: pending.err}
	pending.mu.Unlock()
	if result.err != nil || result.account.Permission != PermissionConnected {
		t.Fatalf("commit-wins OAuth result = %+v, %v; want durable connected account", result.account, result.err)
	}
	if _, err := client.Account(context.Background(), testOwner); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("Account(revoked initiating session) = %v, want denial", err)
	}
	fresh := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "fresh-synthetic-session"}
	sessions.setValid(fresh, true)
	account, err := client.Account(context.Background(), fresh)
	if err != nil || account.Fingerprint != result.account.Fingerprint || account.Permission != PermissionConnected {
		t.Fatalf("Account(fresh verified session) = %+v, %v; want same consented account", account, err)
	}
	if len(innerCredentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint))) == 0 {
		t.Fatal("commit-wins account has no protected credential")
	}
}

func TestOAuthCommitLeaseOrdersRevocationDuringAccountWrite(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := &blockingAccountStore{ProtectedMailboxStore: newFakeMailboxStore(), started: make(chan struct{}), release: make(chan struct{})}
	defer func() {
		select {
		case <-mailbox.release:
		default:
			close(mailbox.release)
		}
	}()
	sessions := newFakeSessions()
	browser := &fakeBrowser{google: google}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: 5 * time.Second, HTTPTimeout: 2 * time.Second,
	}, google)
	if err != nil {
		t.Fatalf("newClient(blocked local account write) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	pending := client.findFlow(testOwner, flow.ID)
	callback := oauthCallbackURL(t, browser)
	callbackDone := make(chan struct{})
	go func() {
		response, requestErr := http.Get(callback)
		if requestErr == nil {
			_ = response.Body.Close()
		}
		close(callbackDone)
	}()
	select {
	case <-mailbox.started:
	case <-time.After(2 * time.Second):
		t.Fatal("OAuth callback did not reach the final local account write")
	}
	revokeStarted, revokeDone := make(chan struct{}), make(chan struct{})
	go func() {
		close(revokeStarted)
		sessions.setValid(testOwner, false)
		close(revokeDone)
	}()
	<-revokeStarted
	revokedBeforeCommit := false
	select {
	case <-revokeDone:
		revokedBeforeCommit = true
	case <-time.After(20 * time.Millisecond):
	}
	close(mailbox.release)
	select {
	case <-pending.done:
	case <-time.After(2 * time.Second):
		t.Fatal("OAuth flow did not finish after final local account write")
	}
	select {
	case <-revokeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("session revocation did not complete after account commit")
	}
	select {
	case <-callbackDone:
	case <-time.After(2 * time.Second):
		t.Fatal("loopback callback did not drain")
	}
	if revokedBeforeCommit {
		t.Fatal("owner-session revocation completed while the local account write was still in flight")
	}
	pending.mu.Lock()
	result := flowResult{account: pending.result, err: pending.err}
	pending.mu.Unlock()
	if result.err != nil || result.account.Permission != PermissionConnected {
		t.Fatalf("commit-wins OAuth result = %+v, %v; want durable connected account", result.account, result.err)
	}
	if _, err := client.Account(context.Background(), testOwner); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("Account(revoked initiating session) = %v, want denial", err)
	}
	fresh := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "fresh-synthetic-session"}
	sessions.setValid(fresh, true)
	account, err := client.Account(context.Background(), fresh)
	if err != nil || account.Fingerprint != result.account.Fingerprint || account.Permission != PermissionConnected {
		t.Fatalf("Account(fresh verified session) = %+v, %v; want same consented account", account, err)
	}
	if len(credentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint))) == 0 {
		t.Fatal("commit-wins account has no protected credential")
	}
}

func TestOAuthCommitWinsBeforeCancelAndReportsConnectedOutcome(t *testing.T) {
	google := &fakeGoogle{}
	innerCredentials := newFakeCredentialStore()
	credentials := &blockingCredentialStore{inner: innerCredentials, started: make(chan struct{}), release: make(chan struct{})}
	mailbox := newFakeMailboxStore()
	sessions := &fakeSessions{valid: map[string]bool{sessionKey(testOwner): true}}
	browser := &fakeBrowser{google: google}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: time.Second, HTTPTimeout: 2 * time.Second,
	}, google)
	if err != nil {
		t.Fatalf("newClient(synthetic blocked credential store) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	callback := oauthCallbackURL(t, browser)
	callbackResult := make(chan error, 1)
	go func() {
		response, requestErr := http.Get(callback)
		if requestErr != nil {
			callbackResult <- requestErr
			return
		}
		_ = response.Body.Close()
		callbackResult <- nil
	}()
	select {
	case <-credentials.started:
	case <-time.After(time.Second):
		t.Fatal("OAuth callback did not reach the protected credential commit")
	}
	cancelResult := make(chan error, 1)
	go func() { cancelResult <- client.CancelConnect(context.Background(), testOwner, flow.ID) }()
	select {
	case err := <-cancelResult:
		t.Fatalf("CancelConnect returned before the protected commit linearized: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(credentials.release)
	select {
	case <-callbackResult:
		// A completed flow may close the callback listener before the browser
		// receives the final redirect. The owner-visible account result is the
		// authoritative completion receipt.
	case <-time.After(time.Second):
		t.Fatal("loopback callback did not finish the protected commit")
	}
	select {
	case err := <-cancelResult:
		if err != nil {
			t.Fatalf("CancelConnect(after commit) = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("CancelConnect did not observe the completed flow")
	}
	account, err := client.WaitConnect(context.Background(), testOwner, flow.ID)
	if err != nil || account.Permission != PermissionConnected {
		t.Fatalf("WaitConnect(commit wins) = %+v, %v; want connected result", account, err)
	}
	if stored, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); err != nil || stored.Permission != PermissionConnected {
		t.Fatalf("stored account after commit-wins race = %+v, %v; want connected", stored, err)
	}
}

// A credential store may commit the bytes and lose its success acknowledgement.
// The callback must not leave that token behind without an account binding.
func TestOAuthLostCredentialSaveAcknowledgementCleansOrphan(t *testing.T) {
	google := &fakeGoogle{}
	innerCredentials := newFakeCredentialStore()
	credentials := &lostCredentialSaveAcknowledgement{inner: innerCredentials, failOnce: true}
	mailbox := newFakeMailboxStore()
	browser := &fakeBrowser{google: google, callback: true}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: newFakeSessions(), FlowTimeout: time.Second, HTTPTimeout: 2 * time.Second,
	}, google)
	if err != nil {
		t.Fatalf("newClient(synthetic acknowledgement-loss store) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	if _, err := client.WaitConnect(context.Background(), testOwner, flow.ID); !errors.Is(err, ErrProtectedCredentialUnavailable) {
		t.Fatalf("WaitConnect(lost credential acknowledgement) = %v, want protected-store failure", err)
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("account after lost credential acknowledgement = %v, want absent", err)
	}
	if credentials.binding.Purpose != credentialPurpose || len(innerCredentials.raw(credentials.binding)) != 0 {
		t.Fatal("failed OAuth callback retained an orphan credential bundle")
	}
	if _, err := client.Account(context.Background(), testOwner); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Account(after failed callback) = %v, want disconnected", err)
	}
}

// A mailbox store may commit the account and initial cursor before losing its
// acknowledgement. The protected credential is already saved in that case;
// the callback must report the exact connected pair instead of orphaning the
// account metadata by deleting its token.
func TestOAuthLostAccountSaveAcknowledgementRetainsExactConnectedPair(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := &lostAccountSaveAcknowledgement{ProtectedMailboxStore: newFakeMailboxStore(), failOnce: true}
	browser := &fakeBrowser{google: google, callback: true}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: newFakeSessions(), FlowTimeout: time.Second, HTTPTimeout: 2 * time.Second,
	}, google)
	if err != nil {
		t.Fatalf("newClient(synthetic account acknowledgement-loss store) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	connected, err := client.WaitConnect(context.Background(), testOwner, flow.ID)
	if err != nil || connected.Permission != PermissionConnected || connected.Scope != ScopeReadOnly || !connected.RefreshStored {
		t.Fatalf("WaitConnect(lost account acknowledgement) = %+v, %v; want exact connected read-only pair", connected, err)
	}
	stored, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
	if err != nil || stored.Fingerprint != connected.Fingerprint || stored.Email != connected.Email || stored.History.StartHistoryID != "101" {
		t.Fatalf("stored account after lost acknowledgement = %+v, %v; want exact connected metadata and initial cursor", stored, err)
	}
	if len(credentials.raw(credentialBinding(testOwner.OwnerID, connected.Fingerprint))) == 0 {
		t.Fatal("lost account acknowledgement removed the matching protected credential")
	}
	if google.tokenCalls != 1 || google.profileCalls != 1 || google.attachmentCalls != 0 {
		t.Fatalf("provider calls after acknowledgement loss = token:%d profile:%d attachment:%d; want one OAuth callback and no message read", google.tokenCalls, google.profileCalls, google.attachmentCalls)
	}
	if err := client.Disconnect(context.Background(), testOwner); err != nil {
		t.Fatalf("Disconnect(exact connected pair) = %v", err)
	}
	if _, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("disconnected account after acknowledgement loss = %v, want absent", err)
	}
	if len(credentials.raw(credentialBinding(testOwner.OwnerID, connected.Fingerprint))) != 0 {
		t.Fatal("disconnect retained the recovered synthetic credential")
	}
}

func TestOAuthRevocationWaitsForAmbiguousAccountCommitReadback(t *testing.T) {
	google := &fakeGoogle{}
	credentials := newFakeCredentialStore()
	mailbox := &blockedLostAccountSaveAcknowledgement{
		ProtectedMailboxStore: newFakeMailboxStore(), entered: make(chan struct{}), release: make(chan struct{}),
	}
	defer func() {
		select {
		case <-mailbox.release:
		default:
			close(mailbox.release)
		}
	}()
	sessions := newFakeSessions()
	browser := &fakeBrowser{google: google}
	client, err := newClient(Config{
		ClientID: "test-client.apps.googleusercontent.com", Credentials: credentials, Mailbox: mailbox,
		Browser: browser, OwnerSessions: sessions, FlowTimeout: 5 * time.Second, HTTPTimeout: 2 * time.Second,
	}, google)
	if err != nil {
		t.Fatalf("newClient(synthetic blocked account readback) = %v", err)
	}
	flow, err := client.StartConnect(context.Background(), testOwner)
	if err != nil {
		t.Fatalf("StartConnect = %v", err)
	}
	pending := client.findFlow(testOwner, flow.ID)
	callback := oauthCallbackURL(t, browser)
	callbackDone := make(chan struct{})
	go func() {
		response, requestErr := http.Get(callback)
		if requestErr == nil {
			_ = response.Body.Close()
		}
		close(callbackDone)
	}()
	select {
	case <-mailbox.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("callback did not reach exact protected account readback after lost acknowledgement")
	}
	revokeDone := make(chan struct{})
	go func() {
		sessions.setValid(testOwner, false)
		close(revokeDone)
	}()
	select {
	case <-revokeDone:
		t.Fatal("owner revocation completed before ambiguous account commit readback linearized")
	case <-time.After(20 * time.Millisecond):
	}
	close(mailbox.release)
	select {
	case <-pending.done:
	case <-time.After(2 * time.Second):
		t.Fatal("ambiguous account commit did not finish after protected readback")
	}
	select {
	case <-revokeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("owner revocation did not finish after account commit")
	}
	select {
	case <-callbackDone:
	case <-time.After(2 * time.Second):
		t.Fatal("callback did not drain")
	}
	pending.mu.Lock()
	result := flowResult{account: pending.result, err: pending.err}
	pending.mu.Unlock()
	if result.err != nil || result.account.Permission != PermissionConnected {
		t.Fatalf("commit-wins ambiguous account result = %+v, %v; want durable connected account", result.account, result.err)
	}
	if _, err := client.Account(context.Background(), testOwner); !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("Account(revoked initiating session) = %v, want denied", err)
	}
	fresh := OwnerSession{OwnerID: testOwner.OwnerID, SessionID: "fresh-synthetic-session"}
	sessions.setValid(fresh, true)
	account, err := client.Account(context.Background(), fresh)
	if err != nil || account.Fingerprint != result.account.Fingerprint || account.Permission != PermissionConnected {
		t.Fatalf("Account(fresh verified session) = %+v, %v; want same connected account", account, err)
	}
	if len(credentials.raw(credentialBinding(testOwner.OwnerID, account.Fingerprint))) == 0 {
		t.Fatal("revocation after ambiguous account commit lost its protected credential")
	}
}

type lostAccountSaveAcknowledgement struct {
	ProtectedMailboxStore
	failOnce bool
}

type blockedLostAccountSaveAcknowledgement struct {
	ProtectedMailboxStore
	mu      sync.Mutex
	saved   bool
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (store *blockedLostAccountSaveAcknowledgement) SaveConnectedAccount(ctx context.Context, ownerID string, account StoredAccount) error {
	if err := store.ProtectedMailboxStore.SaveConnectedAccount(ctx, ownerID, account); err != nil {
		return err
	}
	store.mu.Lock()
	store.saved = true
	store.mu.Unlock()
	return errors.New("synthetic account write acknowledgement lost")
}

func (store *blockedLostAccountSaveAcknowledgement) LoadConnectedAccount(ctx context.Context, ownerID string) (StoredAccount, error) {
	store.mu.Lock()
	saved := store.saved
	store.mu.Unlock()
	if saved {
		store.once.Do(func() {
			close(store.entered)
			<-store.release
		})
	}
	return store.ProtectedMailboxStore.LoadConnectedAccount(ctx, ownerID)
}

func (store *lostAccountSaveAcknowledgement) SaveConnectedAccount(ctx context.Context, ownerID string, account StoredAccount) error {
	if err := store.ProtectedMailboxStore.SaveConnectedAccount(ctx, ownerID, account); err != nil {
		return err
	}
	if store.failOnce {
		store.failOnce = false
		return errors.New("synthetic account write acknowledgement lost")
	}
	return nil
}

type lostCredentialSaveAcknowledgement struct {
	inner    *fakeCredentialStore
	failOnce bool
	binding  credentialvault.Binding
}

func (store *lostCredentialSaveAcknowledgement) Load(ctx context.Context, binding credentialvault.Binding) ([]byte, error) {
	return store.inner.Load(ctx, binding)
}

func (store *lostCredentialSaveAcknowledgement) Save(ctx context.Context, binding credentialvault.Binding, value []byte) error {
	if err := store.inner.Save(ctx, binding, value); err != nil {
		return err
	}
	if binding.Purpose == credentialPurpose && store.failOnce {
		store.failOnce = false
		store.binding = binding
		return errors.New("synthetic credential write acknowledgement lost")
	}
	return nil
}

func (store *lostCredentialSaveAcknowledgement) Delete(ctx context.Context, binding credentialvault.Binding) error {
	return store.inner.Delete(ctx, binding)
}

var _ credentialvault.Store = (*lostCredentialSaveAcknowledgement)(nil)

func oauthCallbackURL(t *testing.T, browser *fakeBrowser) string {
	t.Helper()
	browser.mu.Lock()
	authorizationURL := browser.openedURL
	browser.mu.Unlock()
	parsed, err := url.Parse(authorizationURL)
	if err != nil {
		t.Fatalf("parse authorization URL: %v", err)
	}
	callback, err := url.Parse(parsed.Query().Get("redirect_uri"))
	if err != nil || callback.Scheme != "http" || callback.Host == "" {
		t.Fatalf("authorization redirect URI = %q, err=%v", parsed.Query().Get("redirect_uri"), err)
	}
	query := callback.Query()
	query.Set("state", parsed.Query().Get("state"))
	query.Set("code", "synthetic-authorization-code")
	callback.RawQuery = query.Encode()
	return callback.String()
}

type lateProfileTransport struct {
	inner    http.RoundTripper
	started  chan struct{}
	release  chan struct{}
	returned chan struct{}
	mu       sync.Mutex
	blocked  bool
}

func (transport *lateProfileTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Host == "gmail.googleapis.com" && request.URL.Path == gmailAPIBaseURL[len("https://gmail.googleapis.com"):]+"/profile" {
		transport.mu.Lock()
		block := !transport.blocked
		transport.blocked = true
		transport.mu.Unlock()
		if block {
			close(transport.started)
			<-transport.release
		}
		request = request.Clone(context.Background())
		response, err := transport.inner.RoundTrip(request)
		close(transport.returned)
		return response, err
	}
	return transport.inner.RoundTrip(request)
}

type blockingCredentialStore struct {
	inner   *fakeCredentialStore
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

type blockingAccountStore struct {
	ProtectedMailboxStore
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

type gatedCommitSessions struct {
	inner   *fakeSessions
	entered chan struct{}
	release chan struct{}
}

func (sessions *gatedCommitSessions) ValidateOwnerSession(ctx context.Context, owner OwnerSession) error {
	return sessions.inner.ValidateOwnerSession(ctx, owner)
}

func (sessions *gatedCommitSessions) WithValidOwnerSession(ctx context.Context, owner OwnerSession, commit func() error) error {
	close(sessions.entered)
	<-sessions.release
	return sessions.inner.WithValidOwnerSession(ctx, owner, commit)
}

func (store *blockingAccountStore) SaveConnectedAccount(ctx context.Context, ownerID string, account StoredAccount) error {
	store.once.Do(func() {
		close(store.started)
		<-store.release
	})
	return store.ProtectedMailboxStore.SaveConnectedAccount(ctx, ownerID, account)
}

func (store *blockingCredentialStore) Load(ctx context.Context, binding credentialvault.Binding) ([]byte, error) {
	return store.inner.Load(ctx, binding)
}

func (store *blockingCredentialStore) Save(ctx context.Context, binding credentialvault.Binding, value []byte) error {
	if binding.Purpose == credentialPurpose {
		store.once.Do(func() {
			close(store.started)
			<-store.release
		})
	}
	return store.inner.Save(ctx, binding, value)
}

func (store *blockingCredentialStore) Delete(ctx context.Context, binding credentialvault.Binding) error {
	return store.inner.Delete(ctx, binding)
}

func stringsHasPurpose(key, purpose string) bool {
	return strings.HasSuffix(key, purpose)
}

var _ credentialvault.Store = (*blockingCredentialStore)(nil)
