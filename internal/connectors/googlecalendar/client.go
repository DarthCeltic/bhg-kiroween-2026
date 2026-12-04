package googlecalendar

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

const (
	googleAuthorizeURL      = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL          = "https://oauth2.googleapis.com/token"
	googleRevokeURL         = "https://oauth2.googleapis.com/revoke"
	googleCalendarListURL   = "https://www.googleapis.com/calendar/v3/users/me/calendarList"
	googleCalendarEventsURL = "https://www.googleapis.com/calendar/v3/calendars/"
	oauthCallbackPath       = "/oauth2callback"
	credentialPurpose       = "google_calendar_oauth_token_bundle"
	maxTokenResponse        = 64 << 10
	maxProviderResponse     = 2 << 20
	defaultFlowTimeout      = 3 * time.Minute
	maxFlowTimeout          = 10 * time.Minute
)

var fixedAccountFingerprint = sha256.Sum256([]byte("bhg:google-calendar:owner-bound-account:v1"))

type Config struct {
	ClientID      string
	Credentials   credentialvault.Store
	Browser       BrowserOpener
	OwnerSessions OwnerSessionValidator
	HTTPTransport http.RoundTripper
	FlowTimeout   time.Duration
	HTTPTimeout   time.Duration
	Now           func() time.Time
}

type Client struct {
	clientID      string
	credentials   credentialvault.Store
	browser       BrowserOpener
	ownerSessions OwnerSessionValidator
	commitLease   OwnerSessionCommitLease
	http          *http.Client
	flowTimeout   time.Duration
	now           func() time.Time

	mu            sync.Mutex
	credentialMu  sync.Mutex
	closed        bool
	flows         map[string]*pendingFlow
	disconnecting map[string]bool
	active        map[string]*ownerActivity
}

type ownerActivity struct {
	count   int
	changed chan struct{}
	cancels map[uint64]context.CancelFunc
}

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
	account          AccountView
	err              error
}

// NewClient requires an installed-owner validator, its commit lease, a public
// Desktop OAuth client ID, and protected credential storage. There is no
// renderer, local-file, process-memory, or environment-token fallback.
func NewClient(config Config) (*Client, error) {
	config.ClientID = strings.TrimSpace(config.ClientID)
	if !validClientID(config.ClientID) {
		return nil, fmt.Errorf("%w: public Desktop OAuth client ID is missing or invalid", ErrUnavailable)
	}
	if config.Credentials == nil {
		return nil, ErrProtectedCredentialUnavailable
	}
	lease, ok := config.OwnerSessions.(OwnerSessionCommitLease)
	if config.OwnerSessions == nil || !ok || config.Browser == nil {
		return nil, ErrUnavailable
	}
	transport := config.HTTPTransport
	if transport == nil {
		transport = http.DefaultTransport
	}
	if config.FlowTimeout <= 0 {
		config.FlowTimeout = defaultFlowTimeout
	}
	if config.FlowTimeout > maxFlowTimeout {
		config.FlowTimeout = maxFlowTimeout
	}
	if config.HTTPTimeout <= 0 {
		config.HTTPTimeout = 20 * time.Second
	}
	if config.HTTPTimeout > 2*time.Minute {
		config.HTTPTimeout = 2 * time.Minute
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	return &Client{
		clientID:      config.ClientID,
		credentials:   config.Credentials,
		browser:       config.Browser,
		ownerSessions: config.OwnerSessions,
		commitLease:   lease,
		http:          &http.Client{Transport: transport, Timeout: config.HTTPTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		flowTimeout:   config.FlowTimeout,
		now:           config.Now,
		flows:         make(map[string]*pendingFlow),
		disconnecting: make(map[string]bool),
		active:        make(map[string]*ownerActivity),
	}, nil
}

func (c *Client) validateOwner(ctx context.Context, owner OwnerSession) error {
	if ctx == nil || strings.TrimSpace(owner.OwnerID) == "" || strings.TrimSpace(owner.SessionID) == "" ||
		owner.OwnerID != strings.TrimSpace(owner.OwnerID) || owner.SessionID != strings.TrimSpace(owner.SessionID) {
		return ErrOwnerSessionInvalid
	}
	if err := c.ownerSessions.ValidateOwnerSession(ctx, owner); err != nil {
		return ErrOwnerSessionInvalid
	}
	return nil
}

func (c *Client) beginOperation(ctx context.Context, owner OwnerSession) (context.Context, func(), error) {
	if err := c.validateOwner(ctx, owner); err != nil {
		return nil, nil, err
	}
	opCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	if c.closed || c.disconnecting[owner.OwnerID] {
		c.mu.Unlock()
		cancel()
		return nil, nil, ErrUnavailable
	}
	activity := c.active[owner.OwnerID]
	if activity == nil {
		activity = &ownerActivity{changed: make(chan struct{}), cancels: make(map[uint64]context.CancelFunc)}
		c.active[owner.OwnerID] = activity
	}
	var operationID uint64
	for operationID = 1; activity.cancels[operationID] != nil; operationID++ {
	}
	activity.cancels[operationID] = cancel
	activity.count++
	c.mu.Unlock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			cancel()
			c.mu.Lock()
			if current := c.active[owner.OwnerID]; current != nil {
				delete(current.cancels, operationID)
				current.count--
				close(current.changed)
				current.changed = make(chan struct{})
				if current.count == 0 {
					delete(c.active, owner.OwnerID)
				}
			}
			c.mu.Unlock()
		})
	}
	return opCtx, release, nil
}

// StartConnect opens a short-lived PKCE flow that requests only the Calendar
// list and event read-only scopes. The returned DTO contains no OAuth secrets.
func (c *Client) StartConnect(ctx context.Context, owner OwnerSession) (OAuthFlow, error) {
	if err := c.validateOwner(ctx, owner); err != nil {
		return OAuthFlow{}, err
	}
	c.mu.Lock()
	if c.closed || c.disconnecting[owner.OwnerID] {
		c.mu.Unlock()
		return OAuthFlow{}, ErrUnavailable
	}
	for _, existing := range c.flows {
		if existing.owner.OwnerID == owner.OwnerID {
			select {
			case <-existing.done:
				continue
			default:
			}
			existing.mu.Lock()
			launched, expiresAt := existing.launched, existing.expiresAt
			existing.mu.Unlock()
			if existing.owner.SessionID != owner.SessionID || !launched || !c.now().Before(expiresAt) {
				c.mu.Unlock()
				return OAuthFlow{}, ErrConnectInProgress
			}
			c.mu.Unlock()
			return OAuthFlow{ID: existing.id, Scope: OAuthScope, ExpiresAt: expiresAt}, nil
		}
	}
	c.mu.Unlock()

	if _, err := c.loadBundle(ctx, owner.OwnerID); err == nil {
		return OAuthFlow{}, ErrDisconnectRequired
	} else if !errors.Is(err, credentialvault.ErrNotFound) {
		return OAuthFlow{}, ErrProtectedCredentialUnavailable
	}
	flowCtx, timeoutCancel := context.WithTimeout(context.Background(), c.flowTimeout)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		timeoutCancel()
		return OAuthFlow{}, ErrUnavailable
	}
	stateBytes, err := randomBytes(32)
	if err != nil {
		listener.Close()
		timeoutCancel()
		return OAuthFlow{}, ErrUnavailable
	}
	verifierBytes, err := randomBytes(32)
	if err != nil {
		wipe(stateBytes)
		listener.Close()
		timeoutCancel()
		return OAuthFlow{}, ErrUnavailable
	}
	idBytes, err := randomBytes(24)
	if err != nil {
		wipe(stateBytes)
		wipe(verifierBytes)
		listener.Close()
		timeoutCancel()
		return OAuthFlow{}, ErrUnavailable
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	verifier := base64.RawURLEncoding.EncodeToString(verifierBytes)
	id := base64.RawURLEncoding.EncodeToString(idBytes)
	wipe(stateBytes)
	wipe(verifierBytes)
	wipe(idBytes)
	flow := &pendingFlow{
		id:             id,
		owner:          owner,
		state:          state,
		verifier:       verifier,
		redirectURI:    "http://" + listener.Addr().String() + oauthCallbackPath,
		expiresAt:      c.now().UTC().Add(c.flowTimeout),
		ctx:            flowCtx,
		cancel:         timeoutCancel,
		listener:       listener,
		done:           make(chan struct{}),
		completeViewed: make(chan struct{}),
	}
	flow.server = &http.Server{Handler: c.callbackHandler(flow), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 5 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	c.mu.Lock()
	if c.closed || c.disconnecting[owner.OwnerID] {
		c.mu.Unlock()
		flow.cancel()
		listener.Close()
		return OAuthFlow{}, ErrUnavailable
	}
	for _, current := range c.flows {
		if current.owner.OwnerID == owner.OwnerID {
			c.mu.Unlock()
			flow.cancel()
			listener.Close()
			return OAuthFlow{}, ErrConnectInProgress
		}
	}
	c.flows[id] = flow
	c.mu.Unlock()
	go func() {
		if serveErr := flow.server.Serve(flow.listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && flow.ctx.Err() == nil {
			flow.finish(AccountView{}, ErrUnavailable)
		}
	}()
	go c.cleanupFlow(flow)
	openCtx, release, err := c.beginOperation(ctx, owner)
	if err == nil {
		var authorizationURL string
		authorizationURL, err = c.authorizationURL(flow)
		if err == nil {
			if _, ok := c.browser.(BrokeredAuthorizationURLHandoff); ok {
				flow.mu.Lock()
				flow.authorizationURL = authorizationURL
				flow.handoffState = "ready"
				flow.mu.Unlock()
			}
			err = c.browser.OpenURL(openCtx, authorizationURL)
		}
		release()
	}
	if err != nil {
		flow.mu.Lock()
		flow.authorizationURL = ""
		flow.mu.Unlock()
		flow.finish(AccountView{}, ErrUnavailable)
		c.removeFlow(id)
		return OAuthFlow{}, ErrUnavailable
	}
	flow.mu.Lock()
	flow.launched = true
	flow.mu.Unlock()
	return OAuthFlow{ID: id, Scope: OAuthScope, ExpiresAt: flow.expiresAt}, nil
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
	if flow.finished || !flow.launched || !c.now().Before(flow.expiresAt) {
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
	if flow.finished || flow.handoffState != "launching" {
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
	if !c.now().Before(flow.expiresAt) {
		return nil, ErrConnectFlowNotFound
	}
	return flow, nil
}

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
	account, err := flow.account, flow.err
	flow.mu.Unlock()
	if err == nil {
		if ownerErr := c.validateOwner(ctx, owner); ownerErr != nil {
			account = AccountView{}
			err = ownerErr
		}
	}
	c.removeFlow(flowID)
	return account, err
}

func (c *Client) CancelConnect(ctx context.Context, owner OwnerSession, flowID string) error {
	if err := c.validateOwner(ctx, owner); err != nil {
		return err
	}
	flow := c.findFlow(owner, flowID)
	if flow == nil {
		return ErrConnectFlowNotFound
	}
	flow.mu.Lock()
	if !flow.finished {
		flow.finished = true
		flow.err = ErrConnectFlowCancelled
		flow.authorizationURL = ""
		flow.handoffState = "failed"
		close(flow.done)
		flow.cancel()
	}
	flow.mu.Unlock()
	return nil
}

func (c *Client) Account(ctx context.Context, owner OwnerSession) (AccountView, error) {
	opCtx, release, err := c.beginOperation(ctx, owner)
	if err != nil {
		return AccountView{}, err
	}
	defer release()
	bundle, err := c.loadBundle(opCtx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		if err := c.validateOwner(opCtx, owner); err != nil {
			return AccountView{}, err
		}
		return AccountView{Connected: false}, nil
	}
	if err != nil {
		return AccountView{}, ErrProtectedCredentialUnavailable
	}
	defer bundle.wipe()
	account := accountView(bundle)
	if err := c.validateOwner(opCtx, owner); err != nil {
		return AccountView{}, err
	}
	return account, nil
}

// Disconnect attempts Google token revocation and always clears BHG's local
// protected token. A failed remote revocation is returned as an owner action.
func (c *Client) Disconnect(ctx context.Context, owner OwnerSession) (DisconnectResult, error) {
	if err := c.validateOwner(ctx, owner); err != nil {
		return DisconnectResult{}, err
	}
	c.mu.Lock()
	if c.closed || c.disconnecting[owner.OwnerID] {
		c.mu.Unlock()
		return DisconnectResult{}, ErrUnavailable
	}
	c.disconnecting[owner.OwnerID] = true
	for _, flow := range c.flows {
		if flow.owner.OwnerID == owner.OwnerID {
			flow.mu.Lock()
			if !flow.finished {
				flow.finished = true
				flow.err = ErrConnectFlowCancelled
				close(flow.done)
				flow.cancel()
			}
			flow.mu.Unlock()
		}
	}
	activity := c.active[owner.OwnerID]
	if activity != nil {
		for _, cancel := range activity.cancels {
			cancel()
		}
	}
	c.mu.Unlock()
	clearDisconnecting := true
	defer func() {
		if clearDisconnecting {
			c.mu.Lock()
			delete(c.disconnecting, owner.OwnerID)
			c.mu.Unlock()
		}
	}()
	for {
		c.mu.Lock()
		activity = c.active[owner.OwnerID]
		if activity == nil || activity.count == 0 {
			c.mu.Unlock()
			break
		}
		changed := activity.changed
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			clearDisconnecting = false
			return DisconnectResult{}, ErrUnavailable
		case <-changed:
		}
	}
	bundle, err := c.loadBundle(ctx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return DisconnectResult{Disconnected: true, ProviderRevoked: false}, nil
	}
	if err != nil {
		return DisconnectResult{}, ErrProtectedCredentialUnavailable
	}
	defer bundle.wipe()
	c.credentialMu.Lock()
	defer c.credentialMu.Unlock()
	revokeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	revoked := c.revokeToken(revokeCtx, bundle.RefreshToken)
	cancel()
	deleteErr := c.commitLease.WithValidOwnerSession(ctx, owner, func() error {
		return c.credentials.Delete(ctx, credentialBinding(owner.OwnerID))
	})
	if deleteErr != nil && !errors.Is(deleteErr, credentialvault.ErrNotFound) {
		return DisconnectResult{}, ErrProtectedCredentialUnavailable
	}
	result := DisconnectResult{Disconnected: true, ProviderRevoked: revoked}
	if !revoked {
		result.RevokeFollowUp = "BHG removed its protected Calendar token, but Google did not confirm remote revocation. Review and remove BHG under your Google Account security connections."
	}
	return result, nil
}

// Close cancels pending authorization flows and active provider requests.
// It is safe to call more than once.
func (c *Client) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	flows := make([]*pendingFlow, 0, len(c.flows))
	for _, flow := range c.flows {
		flows = append(flows, flow)
	}
	for _, activity := range c.active {
		for _, cancel := range activity.cancels {
			cancel()
		}
	}
	c.mu.Unlock()
	for _, flow := range flows {
		flow.finish(AccountView{}, ErrConnectFlowCancelled)
		flow.cancel()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = flow.server.Shutdown(shutdownCtx)
		cancel()
		_ = flow.listener.Close()
	}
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
			flow.finish(AccountView{}, ErrConnectFlowExpired)
		} else {
			flow.finish(AccountView{}, ErrConnectFlowCancelled)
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
	flow.mu.Lock()
	flow.state = ""
	flow.verifier = ""
	flow.authorizationURL = ""
	flow.mu.Unlock()
}

func (flow *pendingFlow) finish(account AccountView, err error) {
	flow.mu.Lock()
	defer flow.mu.Unlock()
	if flow.finished {
		return
	}
	flow.finished = true
	flow.authorizationURL = ""
	flow.account = account
	flow.err = err
	close(flow.done)
}

func (c *Client) authorizationURL(flow *pendingFlow) (string, error) {
	challengeDigest := sha256.Sum256([]byte(flow.verifier))
	parsed, err := url.Parse(googleAuthorizeURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("client_id", c.clientID)
	query.Set("redirect_uri", flow.redirectURI)
	query.Set("response_type", "code")
	query.Set("scope", OAuthScope)
	query.Set("state", flow.state)
	query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challengeDigest[:]))
	query.Set("code_challenge_method", "S256")
	query.Set("access_type", "offline")
	query.Set("include_granted_scopes", "false")
	query.Set("prompt", "consent")
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func (c *Client) callbackHandler(flow *pendingFlow) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(oauthCallbackPath, func(writer http.ResponseWriter, request *http.Request) { c.handleCallback(flow, writer, request) })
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
	mux.HandleFunc("/", func(writer http.ResponseWriter, _ *http.Request) {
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
		flow.finish(AccountView{}, ErrCallbackRejected)
		return
	}
	query := request.URL.Query()
	stateValues := query["state"]
	if len(stateValues) != 1 || len(stateValues[0]) != len(flow.state) || subtle.ConstantTimeCompare([]byte(stateValues[0]), []byte(flow.state)) != 1 {
		flow.mu.Lock()
		flow.consumed = true
		flow.mu.Unlock()
		c.callbackRedirect(writer)
		flow.finish(AccountView{}, ErrCallbackRejected)
		return
	}
	flow.mu.Lock()
	if flow.consumed || flow.finished || c.now().After(flow.expiresAt) {
		flow.mu.Unlock()
		c.callbackRedirect(writer)
		flow.finish(AccountView{}, ErrCallbackRejected)
		return
	}
	flow.consumed = true
	flow.mu.Unlock()
	if err := c.validateOwner(flow.ctx, flow.owner); err != nil {
		c.callbackRedirect(writer)
		flow.finish(AccountView{}, ErrOwnerSessionInvalid)
		return
	}
	if googleError := query.Get("error"); googleError != "" {
		c.callbackRedirect(writer)
		if googleError == "access_denied" {
			flow.finish(AccountView{}, ErrConsentDenied)
		} else {
			flow.finish(AccountView{}, ErrCallbackRejected)
		}
		return
	}
	codes := query["code"]
	if len(codes) != 1 || codes[0] == "" || len(codes[0]) > 4096 {
		c.callbackRedirect(writer)
		flow.finish(AccountView{}, ErrCallbackRejected)
		return
	}
	account, err := c.exchangeCode(flow.ctx, flow, codes[0])
	c.callbackRedirect(writer)
	flow.finish(account, err)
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

func (c *Client) exchangeCode(ctx context.Context, flow *pendingFlow, code string) (AccountView, error) {
	token, err := c.requestToken(ctx, url.Values{
		"client_id": {c.clientID}, "code": {code}, "code_verifier": {flow.verifier},
		"grant_type": {"authorization_code"}, "redirect_uri": {flow.redirectURI},
	})
	if err != nil {
		return AccountView{}, err
	}
	defer token.wipe()
	if !sameGrantedScopes(token.Scope) {
		return AccountView{}, ErrScopeMismatch
	}
	if token.RefreshToken == "" {
		return AccountView{}, ErrRefreshTokenMissing
	}
	key, err := randomBytes(32)
	if err != nil {
		return AccountView{}, ErrUnavailable
	}
	bundle := tokenBundle{AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, ExpiresAt: token.ExpiresAt, Scope: OAuthScope, HandleKey: key, ConnectedAt: c.now().UTC()}
	defer bundle.wipe()
	account := accountView(bundle)
	err = c.commitLease.WithValidOwnerSession(ctx, flow.owner, func() error {
		c.credentialMu.Lock()
		defer c.credentialMu.Unlock()
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.closed || c.disconnecting[flow.owner.OwnerID] {
			return ErrUnavailable
		}
		flow.mu.Lock()
		defer flow.mu.Unlock()
		if flow.finished || flow.ctx.Err() != nil {
			return ErrConnectFlowCancelled
		}
		if _, existingErr := c.loadBundle(ctx, flow.owner.OwnerID); existingErr == nil {
			return ErrDisconnectRequired
		} else if !errors.Is(existingErr, credentialvault.ErrNotFound) {
			return ErrProtectedCredentialUnavailable
		}
		return c.saveBundle(ctx, flow.owner.OwnerID, bundle)
	})
	if err != nil {
		if errors.Is(err, ErrOwnerSessionInvalid) {
			return AccountView{}, ErrOwnerSessionInvalid
		}
		if errors.Is(err, ErrDisconnectRequired) || errors.Is(err, ErrProtectedCredentialUnavailable) {
			return AccountView{}, err
		}
		return AccountView{}, ErrUnavailable
	}
	return account, nil
}

func (c *Client) nowUTC() time.Time { return c.now().UTC() }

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

func wipe(value []byte) {
	for index := range value {
		value[index] = 0
	}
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
