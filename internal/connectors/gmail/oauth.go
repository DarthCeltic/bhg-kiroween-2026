package gmail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

const oauthCallbackPath = "/oauth2callback"

type pendingFlow struct {
	mu               sync.Mutex
	id               string
	owner            OwnerSession
	state            string
	verifier         string
	redirectURI      string
	authorizationURL string
	handoffState     string
	expiresAt        time.Time
	ctx              context.Context
	cancel           context.CancelFunc
	listener         net.Listener
	server           *http.Server
	release          func()
	done             chan struct{}
	completeViewed   chan struct{}
	completeOnce     sync.Once
	finished         bool
	launched         bool
	consumed         bool
	result           AccountView
	err              error
	completedAt      time.Time
}

type flowResult struct {
	account AccountView
	err     error
}

// StartConnect creates a short-lived PKCE S256 authorization flow and opens
// only the system browser. The returned DTO does not contain authorization
// URL, state, verifier, callback, or tokens.
func (c *Client) StartConnect(ctx context.Context, owner OwnerSession) (OAuthFlow, error) {
	if err := c.validateOwner(ctx, owner); err != nil {
		return OAuthFlow{}, err
	}
	if _, ok := c.ownerSessions.(OwnerSessionCommitLease); !ok {
		return OAuthFlow{}, ErrUnavailable
	}
	c.mu.Lock()
	existing, existingFound, existingErr := c.pendingConnectFlowLocked(owner)
	c.mu.Unlock()
	if existingFound {
		return existing, existingErr
	}
	flowCtx, release, err := c.beginOperation(context.Background(), owner)
	if err != nil {
		return OAuthFlow{}, err
	}
	if err := c.checkConnectAllowed(ctx, owner.OwnerID); err != nil {
		release()
		return OAuthFlow{}, err
	}
	flowCtx, timeoutCancel := context.WithTimeout(flowCtx, c.flowTimeout)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		timeoutCancel()
		release()
		return OAuthFlow{}, ErrUnavailable
	}
	stateBytes, err := randomBytes(32)
	if err != nil {
		listener.Close()
		timeoutCancel()
		release()
		return OAuthFlow{}, ErrUnavailable
	}
	verifierBytes, err := randomBytes(32)
	if err != nil {
		listener.Close()
		timeoutCancel()
		release()
		return OAuthFlow{}, ErrUnavailable
	}
	flowIDBytes, err := randomBytes(24)
	if err != nil {
		listener.Close()
		timeoutCancel()
		release()
		return OAuthFlow{}, ErrUnavailable
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	verifier := base64.RawURLEncoding.EncodeToString(verifierBytes)
	wipe(stateBytes)
	wipe(verifierBytes)
	id := base64.RawURLEncoding.EncodeToString(flowIDBytes)
	wipe(flowIDBytes)
	redirectURI := "http://" + listener.Addr().String() + oauthCallbackPath
	flow := &pendingFlow{
		id:             id,
		owner:          owner,
		state:          state,
		verifier:       verifier,
		redirectURI:    redirectURI,
		expiresAt:      c.nowUTC().Add(c.flowTimeout),
		ctx:            flowCtx,
		cancel:         timeoutCancel,
		listener:       listener,
		release:        release,
		done:           make(chan struct{}),
		completeViewed: make(chan struct{}),
	}
	flow.server = &http.Server{
		Handler:           c.callbackHandler(flow),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       5 * time.Second,
		ErrorLog:          log.New(io.Discard, "", 0),
	}

	c.mu.Lock()
	existing, existingFound, existingErr = c.pendingConnectFlowLocked(owner)
	if existingFound {
		c.mu.Unlock()
		listener.Close()
		timeoutCancel()
		release()
		return existing, existingErr
	}
	c.flows[id] = flow
	c.mu.Unlock()

	go func() {
		if serveErr := flow.server.Serve(flow.listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && flow.ctx.Err() == nil {
			flow.finish(flowResult{err: ErrUnavailable})
		}
	}()
	go c.cleanupFlow(flow)

	authorizationURL, err := c.authorizationURL(flow)
	if err == nil {
		if _, ok := c.browser.(BrokeredAuthorizationURLHandoff); ok {
			flow.mu.Lock()
			flow.authorizationURL = authorizationURL
			flow.handoffState = "ready"
			flow.mu.Unlock()
		}
		err = c.browser.OpenURL(ctx, authorizationURL)
	}
	if err != nil {
		flow.mu.Lock()
		flow.authorizationURL = ""
		flow.mu.Unlock()
		flow.finish(flowResult{err: ErrUnavailable})
		timeoutCancel()
		c.removeFlow(id)
		return OAuthFlow{}, ErrUnavailable
	}
	flow.mu.Lock()
	flow.launched = true
	flow.mu.Unlock()
	return OAuthFlow{ID: id, Scope: ScopeReadOnly, ExpiresAt: flow.expiresAt}, nil
}

// TakeAuthorizationURLForBroker releases one short-lived authorization URL
// to the installed interactive broker for this exact owner session and flow.
// The PKCE verifier and callback state remain inside this connector.
func (c *Client) TakeAuthorizationURLForBroker(ctx context.Context, owner OwnerSession, flowID string) (string, error) {
	if ctx == nil || ctx.Err() != nil || c.validateOwner(ctx, owner) != nil {
		return "", ErrOwnerSessionInvalid
	}
	flow := c.findFlow(owner, flowID)
	if flow == nil {
		return "", ErrConnectFlowNotFound
	}
	flow.mu.Lock()
	defer flow.mu.Unlock()
	if flow.finished || !flow.launched || !c.nowUTC().Before(flow.expiresAt) {
		return "", ErrConnectFlowNotFound
	}
	if flow.authorizationURL != "" {
		authorizationURL := flow.authorizationURL
		flow.authorizationURL = ""
		flow.handoffState = "launching"
		return authorizationURL, nil
	}
	switch flow.handoffState {
	case "launching":
		return "", ErrAuthorizationURLHandoffInProgress
	case "opened":
		return "", ErrAuthorizationURLAlreadyOpened
	case "failed":
		return "", ErrAuthorizationURLHandoffFailed
	default:
		return "", ErrConnectFlowNotFound
	}
}

// AcknowledgeAuthorizationURLBrokerLaunch records that the verified
// interactive broker successfully launched this flow's one-time URL.
func (c *Client) AcknowledgeAuthorizationURLBrokerLaunch(ctx context.Context, owner OwnerSession, flowID string) error {
	flow, err := c.authorizationURLHandoffFlow(ctx, owner, flowID)
	if err != nil {
		return err
	}
	flow.mu.Lock()
	defer flow.mu.Unlock()
	if flow.finished {
		if flow.err == nil {
			return nil
		}
		return ErrConnectFlowNotFound
	}
	if flow.handoffState == "opened" {
		return nil
	}
	if flow.handoffState != "launching" {
		return ErrConnectFlowNotFound
	}
	flow.handoffState = "opened"
	return nil
}

// RejectAuthorizationURLBrokerLaunch records a confirmed system-browser
// launch failure. The owner may cancel this flow and start a fresh one.
func (c *Client) RejectAuthorizationURLBrokerLaunch(ctx context.Context, owner OwnerSession, flowID string) error {
	flow, err := c.authorizationURLHandoffFlow(ctx, owner, flowID)
	if err != nil {
		return err
	}
	flow.mu.Lock()
	defer flow.mu.Unlock()
	if flow.finished {
		return ErrConnectFlowNotFound
	}
	if flow.handoffState != "launching" {
		return ErrConnectFlowNotFound
	}
	flow.handoffState = "failed"
	return nil
}

func (c *Client) authorizationURLHandoffFlow(ctx context.Context, owner OwnerSession, flowID string) (*pendingFlow, error) {
	if ctx == nil || ctx.Err() != nil || c.validateOwner(ctx, owner) != nil {
		return nil, ErrOwnerSessionInvalid
	}
	flow := c.findFlow(owner, flowID)
	if flow == nil {
		return nil, ErrConnectFlowNotFound
	}
	if !c.nowUTC().Before(flow.expiresAt) {
		return nil, ErrConnectFlowNotFound
	}
	return flow, nil
}

// pendingConnectFlowLocked returns only an already launched flow to the exact
// owner session. A retry can recover a lost StartConnect response without
// opening another browser or creating a second PKCE state. Caller holds c.mu.
func (c *Client) pendingConnectFlowLocked(owner OwnerSession) (OAuthFlow, bool, error) {
	if c.disconnecting[owner.OwnerID] {
		return OAuthFlow{}, true, ErrUnavailable
	}
	for id, existing := range c.flows {
		if existing.owner.OwnerID != owner.OwnerID {
			continue
		}
		select {
		case <-existing.done:
			delete(c.flows, id)
			continue
		default:
		}
		existing.mu.Lock()
		launched := existing.launched
		expiresAt := existing.expiresAt
		existing.mu.Unlock()
		if existing.owner.SessionID != owner.SessionID || !launched || !c.nowUTC().Before(expiresAt) {
			return OAuthFlow{}, true, ErrConnectInProgress
		}
		return OAuthFlow{ID: existing.id, Scope: ScopeReadOnly, ExpiresAt: expiresAt}, true, nil
	}
	return OAuthFlow{}, false, nil
}

// checkConnectAllowed keeps one active Gmail account per owner. Replacing an
// account while its protected credential remains would orphan that credential
// and cursor. The owner must disconnect first; missing credentials remain
// reconnectable through fresh consent.
func (c *Client) checkConnectAllowed(ctx context.Context, ownerID string) error {
	stored, err := c.mailbox.LoadConnectedAccount(ctx, ownerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return nil
	}
	if err != nil {
		return ErrProtectedMailboxUnavailable
	}
	if (stored.Permission != PermissionConnected && stored.Permission != PermissionReconsentRequired) || !validFingerprint(stored.Fingerprint) {
		return ErrProtectedMailboxUnavailable
	}
	bundle, err := c.loadTokenBundle(ctx, ownerID, stored.Fingerprint)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return nil
	}
	if err != nil {
		return ErrProtectedCredentialUnavailable
	}
	defer bundle.wipe()
	return ErrDisconnectRequired
}

// WaitConnect waits for a flow started by the same owner session. The caller's
// HTTP request may be cancelled without cancelling the browser flow.
func (c *Client) WaitConnect(ctx context.Context, owner OwnerSession, flowID string) (AccountView, error) {
	if err := c.validateOwner(ctx, owner); err != nil {
		return AccountView{}, err
	}
	flow := c.findFlow(owner, flowID)
	if flow == nil {
		return AccountView{}, ErrConnectFlowNotFound
	}
	select {
	case <-ctx.Done():
		return AccountView{}, ErrUnavailable
	case <-flow.done:
	}
	flow.mu.Lock()
	result := flowResult{account: flow.result, err: flow.err}
	flow.mu.Unlock()
	c.removeFlow(flowID)
	return result.account, result.err
}

// CancelConnect cancels a pending consent flow without contacting Google.
func (c *Client) CancelConnect(ctx context.Context, owner OwnerSession, flowID string) error {
	if err := c.validateOwner(ctx, owner); err != nil {
		return err
	}
	flow := c.findFlow(owner, flowID)
	if flow == nil {
		return ErrConnectFlowNotFound
	}
	flow.mu.Lock()
	var completedErr error
	if !flow.finished {
		flow.finished = true
		flow.err = ErrConnectFlowCancelled
		flow.authorizationURL = ""
		flow.handoffState = "failed"
		close(flow.done)
		flow.cancel()
	} else if flow.err != nil && !errors.Is(flow.err, ErrConnectFlowCancelled) {
		completedErr = flow.err
	}
	flow.mu.Unlock()
	return completedErr
}

func (c *Client) findFlow(owner OwnerSession, id string) *pendingFlow {
	c.mu.Lock()
	defer c.mu.Unlock()
	flow := c.flows[id]
	if flow == nil || flow.owner.OwnerID != owner.OwnerID || flow.owner.SessionID != owner.SessionID {
		return nil
	}
	return flow
}

func (c *Client) removeFlow(id string) {
	c.mu.Lock()
	delete(c.flows, id)
	c.mu.Unlock()
}

func (c *Client) cleanupFlow(flow *pendingFlow) {
	select {
	case <-flow.ctx.Done():
		if errors.Is(flow.ctx.Err(), context.DeadlineExceeded) {
			flow.finish(flowResult{err: ErrConnectFlowExpired})
		} else {
			flow.finish(flowResult{err: ErrConnectFlowCancelled})
		}
	case <-flow.done:
	}
	flow.mu.Lock()
	redirectExpected := flow.consumed
	flow.mu.Unlock()
	if redirectExpected {
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-flow.completeViewed:
		case <-flow.ctx.Done():
		case <-timer.C:
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = flow.server.Shutdown(shutdownCtx)
	cancel()
	_ = flow.listener.Close()
	flow.cancel()
	flow.release()
	flow.mu.Lock()
	flow.completedAt = c.nowUTC()
	flow.state = ""
	flow.verifier = ""
	flow.authorizationURL = ""
	flow.mu.Unlock()
}

func (c *Client) authorizationURL(flow *pendingFlow) (string, error) {
	challengeDigest := sha256.Sum256([]byte(flow.verifier))
	challenge := base64.RawURLEncoding.EncodeToString(challengeDigest[:])
	parsed, err := url.Parse(googleAuthorizeURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("client_id", c.clientID)
	query.Set("redirect_uri", flow.redirectURI)
	query.Set("response_type", "code")
	query.Set("scope", ScopeReadOnly)
	query.Set("state", flow.state)
	query.Set("code_challenge", challenge)
	query.Set("code_challenge_method", "S256")
	query.Set("access_type", "offline")
	query.Set("include_granted_scopes", "false")
	query.Set("prompt", "consent")
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func (c *Client) callbackHandler(flow *pendingFlow) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(oauthCallbackPath, func(writer http.ResponseWriter, request *http.Request) {
		c.handleCallback(flow, writer, request)
	})
	mux.HandleFunc("/complete", func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || !c.callbackPeerMatches(flow, request) {
			http.Error(writer, "Request rejected.", http.StatusBadRequest)
			return
		}
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		writer.Header().Set("Referrer-Policy", "no-referrer")
		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(writer, "<!doctype html><meta charset=\"utf-8\"><title>Return to BHG</title><p>Authorization response received. Return to BHG to continue.</p>")
		flow.completeOnce.Do(func() { close(flow.completeViewed) })
	})
	mux.HandleFunc("/", func(writer http.ResponseWriter, request *http.Request) {
		http.Error(writer, "Not found.", http.StatusNotFound)
	})
	return mux
}

func (c *Client) handleCallback(flow *pendingFlow, writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Cache-Control", "no-store")
	writer.Header().Set("Referrer-Policy", "no-referrer")
	writer.Header().Set("X-Content-Type-Options", "nosniff")
	if request.Method != http.MethodGet || request.URL.Path != oauthCallbackPath || !c.callbackPeerMatches(flow, request) {
		http.Error(writer, "Authorization response rejected.", http.StatusBadRequest)
		flow.finish(flowResult{err: ErrCallbackRejected})
		return
	}
	query := request.URL.Query()
	stateValues := query["state"]
	if len(stateValues) != 1 || len(stateValues[0]) != len(flow.state) || subtle.ConstantTimeCompare([]byte(stateValues[0]), []byte(flow.state)) != 1 {
		flow.mu.Lock()
		flow.consumed = true
		flow.mu.Unlock()
		// This request reached the exact loopback callback from localhost. Send
		// even rejected callback query strings to the clean completion path so
		// state/code parameters are not left in browser history.
		c.callbackRedirect(writer)
		flow.finish(flowResult{err: ErrCallbackRejected})
		return
	}
	flow.mu.Lock()
	if flow.consumed || flow.finished || c.nowUTC().After(flow.expiresAt) {
		flow.mu.Unlock()
		c.callbackRedirect(writer)
		flow.finish(flowResult{err: ErrCallbackRejected})
		return
	}
	flow.consumed = true
	flow.mu.Unlock()
	if err := c.validateOwner(flow.ctx, flow.owner); err != nil {
		c.callbackRedirect(writer)
		flow.finish(flowResult{err: ErrOwnerSessionInvalid})
		return
	}
	if googleError := query.Get("error"); googleError != "" {
		c.callbackRedirect(writer)
		if googleError == "access_denied" {
			flow.finish(flowResult{err: ErrConsentDenied})
		} else {
			flow.finish(flowResult{err: ErrCallbackRejected})
		}
		return
	}
	codes := query["code"]
	if len(codes) != 1 || codes[0] == "" || len(codes[0]) > 4096 {
		c.callbackRedirect(writer)
		flow.finish(flowResult{err: ErrCallbackRejected})
		return
	}
	account, err := c.exchangeCode(flow.ctx, flow, codes[0])
	c.callbackRedirect(writer)
	flow.finish(flowResult{account: account, err: err})
}

func (c *Client) callbackRedirect(writer http.ResponseWriter) {
	writer.Header().Set("Location", "/complete")
	writer.WriteHeader(http.StatusSeeOther)
}

func (c *Client) callbackPeerMatches(flow *pendingFlow, request *http.Request) bool {
	if request.Host != flow.listener.Addr().String() {
		return false
	}
	host, _, err := net.SplitHostPort(request.RemoteAddr)
	if err != nil {
		return false
	}
	address := net.ParseIP(host)
	return address != nil && address.Equal(net.IPv4(127, 0, 0, 1))
}

func (flow *pendingFlow) finish(result flowResult) {
	flow.mu.Lock()
	defer flow.mu.Unlock()
	if flow.finished {
		return
	}
	flow.finished = true
	flow.authorizationURL = ""
	flow.result = result.account
	flow.err = result.err
	close(flow.done)
}

func randomBytes(size int) ([]byte, error) {
	if size <= 0 || size > 1024 {
		return nil, fmt.Errorf("invalid random byte count")
	}
	value := make([]byte, size)
	if _, err := io.ReadFull(rand.Reader, value); err != nil {
		wipe(value)
		return nil, err
	}
	return value, nil
}

func (c *Client) exchangeCode(ctx context.Context, flow *pendingFlow, code string) (AccountView, error) {
	token, err := c.requestToken(ctx, url.Values{
		"client_id":     {c.clientID},
		"code":          {code},
		"code_verifier": {flow.verifier},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {flow.redirectURI},
	})
	if err != nil {
		return AccountView{}, err
	}
	defer token.wipe()
	if !scopeIsReadOnly(token.Scope) {
		return AccountView{}, ErrScopeMismatch
	}
	if len(token.RefreshToken) == 0 {
		return AccountView{}, ErrRefreshTokenMissing
	}
	profile, err := c.getProfileWithToken(ctx, token.AccessToken)
	if err != nil {
		return AccountView{}, err
	}
	if err := flowContextError(flow); err != nil {
		return AccountView{}, err
	}
	fingerprint, err := c.accountFingerprint(ctx, flow.owner.OwnerID, profile.EmailAddress)
	if err != nil {
		return AccountView{}, err
	}
	token.Scope = ScopeReadOnly
	stored := StoredAccount{
		Email:       profile.EmailAddress,
		Fingerprint: fingerprint,
		History:     HistoryState{StartHistoryID: profile.HistoryID},
		Permission:  PermissionConnected,
		ConnectedAt: c.nowUTC(),
	}
	return c.commitConnect(flow, stored, token)
}

// commitConnect linearizes a successful OAuth callback with owner cancellation
// and session revocation. Once local persistence starts, CancelConnect waits on
// the flow lock and RevokeOwnerSession waits on the owner-session commit lease.
// Provider requests have already finished before either lock is held.
func (c *Client) commitConnect(flow *pendingFlow, stored StoredAccount, bundle tokenBundle) (AccountView, error) {
	flow.mu.Lock()
	defer flow.mu.Unlock()
	if flow.finished {
		if flow.err != nil {
			return AccountView{}, flow.err
		}
		return flow.result, nil
	}
	if err := flowContextError(flow); err != nil {
		return AccountView{}, err
	}
	lease, ok := c.ownerSessions.(OwnerSessionCommitLease)
	if !ok {
		return AccountView{}, ErrUnavailable
	}
	var view AccountView
	err := lease.WithValidOwnerSession(flow.ctx, flow.owner, func() error {
		if err := flowContextError(flow); err != nil {
			return err
		}
		binding := credentialBinding(flow.owner.OwnerID, stored.Fingerprint)
		if err := c.saveTokenBundle(flow.ctx, flow.owner.OwnerID, stored.Fingerprint, bundle); err != nil {
			// A protected store may have committed the bytes before reporting a
			// failed acknowledgement. Remove that uncertain write so it cannot
			// outlive a callback that never committed an account.
			if cleanupErr := c.deleteConnectCredential(binding); cleanupErr != nil {
				return cleanupErr
			}
			return err
		}
		if err := flowContextError(flow); err != nil {
			if cleanupErr := c.deleteConnectCredential(binding); cleanupErr != nil {
				return cleanupErr
			}
			return err
		}
		if err := c.mailbox.SaveConnectedAccount(flow.ctx, flow.owner.OwnerID, stored); err != nil {
			// A store may commit the account and cursor, then lose its success
			// acknowledgement. Keep the already saved credential only when a
			// fresh protected read proves the exact connected pair.
			if !c.exactConnectedPairAfterWrite(flow.owner.OwnerID, stored) {
				if cleanupErr := c.deleteConnectCredential(binding); cleanupErr != nil {
					return cleanupErr
				}
				if flowErr := flowContextError(flow); flowErr != nil {
					return flowErr
				}
				return ErrProtectedMailboxUnavailable
			}
		}
		view = AccountView{
			Email: stored.Email, Scope: ScopeReadOnly, Permission: stored.Permission,
			ConnectedAt: stored.ConnectedAt, Fingerprint: stored.Fingerprint, RefreshStored: true,
		}
		return nil
	})
	if err != nil {
		if flowErr := flowContextError(flow); flowErr != nil {
			return AccountView{}, flowErr
		}
		return AccountView{}, err
	}
	flow.result = view
	flow.err = nil
	flow.finished = true
	close(flow.done)
	return view, nil
}

// exactConnectedPairAfterWrite performs local protected reads only. It runs
// inside the owner-session commit lease after an ambiguous account write. The
// history cursor is mutable once connected, so only connection identity and
// its protected read-only credential are compared.
func (c *Client) exactConnectedPairAfterWrite(ownerID string, expected StoredAccount) bool {
	readCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	account, err := c.mailbox.LoadConnectedAccount(readCtx, ownerID)
	if err != nil || account.Email != expected.Email || account.Fingerprint != expected.Fingerprint ||
		account.Permission != expected.Permission || !account.ConnectedAt.Equal(expected.ConnectedAt) {
		return false
	}
	credential, err := c.loadTokenBundle(readCtx, ownerID, expected.Fingerprint)
	if err != nil {
		return false
	}
	defer credential.wipe()
	return credential.Scope == ScopeReadOnly && credential.RefreshToken != ""
}

func (c *Client) deleteConnectCredential(binding credentialvault.Binding) error {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.credentials.Delete(cleanupCtx, binding); err != nil && !errors.Is(err, credentialvault.ErrNotFound) {
		return ErrProtectedCredentialUnavailable
	}
	return nil
}

func flowContextError(flow *pendingFlow) error {
	if errors.Is(flow.ctx.Err(), context.DeadlineExceeded) {
		return ErrConnectFlowExpired
	}
	if flow.ctx.Err() != nil {
		return ErrConnectFlowCancelled
	}
	return nil
}

func scopeIsReadOnly(scope string) bool {
	values := strings.Fields(scope)
	return len(values) == 1 && values[0] == ScopeReadOnly
}
