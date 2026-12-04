package gmail

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

const (
	googleAuthorizeURL = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL     = "https://oauth2.googleapis.com/token"
	gmailAPIBaseURL    = "https://gmail.googleapis.com/gmail/v1/users/me"
	maxHTTPResponse    = 8 << 20
	maxTokenResponse   = 64 << 10
	pageHandleTTL      = 15 * time.Minute
	defaultFlowTimeout = 3 * time.Minute
	maxFlowTimeout     = 10 * time.Minute
	credentialPurpose  = "gmail_oauth_token_bundle"
	fingerprintPurpose = "gmail_account_fingerprint_salt"
)

// Config contains public application configuration and service-owned
// dependencies. ClientID is a public Desktop OAuth client ID, never a secret.
// The protected mailbox store is mandatory for Gmail use; no memory or
// plaintext fallback is offered.
type Config struct {
	ClientID      string
	Credentials   credentialvault.Store
	Mailbox       ProtectedMailboxStore
	Browser       BrowserOpener
	OwnerSessions OwnerSessionValidator
	// HTTPTransport is a service-owned HTTP seam for deterministic provider tests.
	// A nil value uses the standard transport in the installed client.
	HTTPTransport http.RoundTripper
	FlowTimeout   time.Duration
	HTTPTimeout   time.Duration
	Now           func() time.Time
}

// Client implements the private owner-scoped, Gmail read-only adapter.
type Client struct {
	clientID       string
	credentials    credentialvault.Store
	mailbox        ProtectedMailboxStore
	browser        BrowserOpener
	ownerSessions  OwnerSessionValidator
	http           *http.Client
	flowTimeout    time.Duration
	requestTimeout time.Duration
	now            func() time.Time

	mu            sync.Mutex
	flows         map[string]*pendingFlow
	disconnecting map[string]bool
	active        map[string]*ownerActivity
}

type ownerActivity struct {
	count   int
	changed chan struct{}
	cancels map[uint64]context.CancelFunc
}

// NewClient creates the Gmail adapter. A missing protected store, credential
// vault, browser opener, or owner-session validator is an explicit startup
// failure. Hosts should leave the feature unavailable until these dependencies
// are supplied by the qualified broker.
func NewClient(config Config) (*Client, error) {
	transport := config.HTTPTransport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return newClient(config, transport)
}

func newClient(config Config, transport http.RoundTripper) (*Client, error) {
	config.ClientID = strings.TrimSpace(config.ClientID)
	if config.ClientID == "" || len(config.ClientID) > 255 || strings.ContainsAny(config.ClientID, " \t\r\n?&#") {
		return nil, fmt.Errorf("%w: desktop client ID is missing or invalid", ErrUnavailable)
	}
	if config.Credentials == nil {
		return nil, ErrProtectedCredentialUnavailable
	}
	if config.Mailbox == nil {
		return nil, ErrProtectedMailboxUnavailable
	}
	if config.Browser == nil || config.OwnerSessions == nil || transport == nil {
		return nil, ErrUnavailable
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
		clientID:       config.ClientID,
		credentials:    config.Credentials,
		mailbox:        config.Mailbox,
		browser:        config.Browser,
		ownerSessions:  config.OwnerSessions,
		http:           &http.Client{Transport: transport, Timeout: config.HTTPTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		flowTimeout:    config.FlowTimeout,
		requestTimeout: config.HTTPTimeout,
		now:            config.Now,
		flows:          make(map[string]*pendingFlow),
		disconnecting:  make(map[string]bool),
		active:         make(map[string]*ownerActivity),
	}, nil
}

func (c *Client) validateOwner(ctx context.Context, owner OwnerSession) error {
	if strings.TrimSpace(owner.OwnerID) == "" || strings.TrimSpace(owner.SessionID) == "" ||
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
	operationCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	if c.disconnecting[owner.OwnerID] {
		c.mu.Unlock()
		cancel()
		return nil, nil, ErrUnavailable
	}
	activity := c.active[owner.OwnerID]
	if activity == nil {
		activity = &ownerActivity{changed: make(chan struct{}), cancels: make(map[uint64]context.CancelFunc)}
		c.active[owner.OwnerID] = activity
	}
	activity.count++
	var operationID uint64
	for {
		operationID++
		if _, exists := activity.cancels[operationID]; !exists {
			break
		}
	}
	activity.cancels[operationID] = cancel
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
	return operationCtx, release, nil
}

// Disconnect cancels all owner operations before removing protected Gmail
// credentials and sync/selection state. Imported source records remain in the
// protected source store and are not deleted by disconnect.
func (c *Client) Disconnect(ctx context.Context, owner OwnerSession) error {
	if err := c.validateOwner(ctx, owner); err != nil {
		return err
	}
	c.mu.Lock()
	c.disconnecting[owner.OwnerID] = true
	for _, flow := range c.flows {
		if flow.owner.OwnerID == owner.OwnerID {
			flow.cancel()
		}
	}
	activity := c.active[owner.OwnerID]
	if activity != nil {
		for _, cancel := range activity.cancels {
			cancel()
		}
	}
	c.mu.Unlock()
	clearOnReturn := true
	defer func() {
		if clearOnReturn {
			c.clearDisconnecting(owner.OwnerID)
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
			// Keep the owner fail-closed until a later Disconnect retry has
			// drained the cancelled operations and removed protected state.
			clearOnReturn = false
			return ErrUnavailable
		case <-changed:
		}
	}

	account, err := c.mailbox.LoadConnectedAccount(ctx, owner.OwnerID)
	if err != nil {
		if errors.Is(err, credentialvault.ErrNotFound) {
			return ErrNotConnected
		}
		return ErrProtectedMailboxUnavailable
	}
	if err := c.credentials.Delete(ctx, credentialBinding(owner.OwnerID, account.Fingerprint)); err != nil && !errors.Is(err, credentialvault.ErrNotFound) {
		return ErrProtectedCredentialUnavailable
	}
	if err := c.mailbox.ClearConnectionState(ctx, owner.OwnerID, account.Fingerprint); err != nil {
		return ErrProtectedMailboxUnavailable
	}
	return nil
}

func (c *Client) clearDisconnecting(ownerID string) {
	c.mu.Lock()
	delete(c.disconnecting, ownerID)
	c.mu.Unlock()
}

// Account returns noncredential connection metadata after rechecking the
// authenticated owner session. It never reads or returns OAuth tokens.
func (c *Client) Account(ctx context.Context, owner OwnerSession) (AccountView, error) {
	opCtx, release, err := c.beginOperation(ctx, owner)
	if err != nil {
		return AccountView{}, err
	}
	defer release()
	stored, err := c.mailbox.LoadConnectedAccount(opCtx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return AccountView{}, ErrNotConnected
	}
	if err != nil {
		return AccountView{}, ErrProtectedMailboxUnavailable
	}
	account := AccountView{
		Email: stored.Email, Scope: ScopeReadOnly, Permission: stored.Permission,
		ConnectedAt: stored.ConnectedAt, Fingerprint: stored.Fingerprint,
	}
	if stored.Permission == PermissionReconsentRequired {
		return account, nil
	}
	if stored.Permission == PermissionDisconnected {
		return AccountView{}, ErrNotConnected
	}
	if stored.Permission != PermissionConnected {
		return AccountView{}, ErrProtectedMailboxUnavailable
	}
	bundle, err := c.loadTokenBundle(opCtx, owner.OwnerID, stored.Fingerprint)
	if errors.Is(err, credentialvault.ErrNotFound) {
		// A missing bundle is ordinary permission loss after revocation or
		// expiry. Keep the protected account metadata visible so the owner can
		// reconnect and continue reviewing already retained local sources.
		account.Permission = PermissionReconsentRequired
		return account, nil
	}
	if err != nil {
		return AccountView{}, ErrProtectedCredentialUnavailable
	}
	defer bundle.wipe()
	account.RefreshStored = len(bundle.RefreshToken) > 0
	return account, nil
}

func (c *Client) accountForUse(ctx context.Context, owner OwnerSession) (StoredAccount, tokenBundle, error) {
	stored, err := c.mailbox.LoadConnectedAccount(ctx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return StoredAccount{}, tokenBundle{}, ErrNotConnected
	}
	if err != nil {
		return StoredAccount{}, tokenBundle{}, ErrProtectedMailboxUnavailable
	}
	if stored.Permission != PermissionConnected {
		return StoredAccount{}, tokenBundle{}, ErrConsentRequired
	}
	bundle, err := c.loadTokenBundle(ctx, owner.OwnerID, stored.Fingerprint)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return StoredAccount{}, tokenBundle{}, ErrConsentRequired
	}
	if err != nil {
		return StoredAccount{}, tokenBundle{}, ErrProtectedCredentialUnavailable
	}
	return stored, bundle, nil
}

func (c *Client) loadTokenBundle(ctx context.Context, ownerID, fingerprint string) (tokenBundle, error) {
	data, err := c.credentials.Load(ctx, credentialBinding(ownerID, fingerprint))
	if err != nil {
		return tokenBundle{}, err
	}
	defer wipe(data)
	var bundle tokenBundle
	if err := decodeTokenBundle(data, &bundle); err != nil {
		return tokenBundle{}, ErrProtectedCredentialUnavailable
	}
	return bundle, nil
}

func (c *Client) saveTokenBundle(ctx context.Context, ownerID, fingerprint string, bundle tokenBundle) error {
	data, err := encodeTokenBundle(bundle)
	if err != nil {
		return ErrProtectedCredentialUnavailable
	}
	defer wipe(data)
	if err := c.credentials.Save(ctx, credentialBinding(ownerID, fingerprint), data); err != nil {
		return ErrProtectedCredentialUnavailable
	}
	return nil
}

func credentialBinding(ownerID, fingerprint string) credentialvault.Binding {
	return credentialvault.Binding{OwnerID: ownerID, ProviderID: ProviderID, AccountFingerprint: fingerprint, Purpose: credentialPurpose}
}

func fingerprintSaltBinding(ownerID string) credentialvault.Binding {
	digest := sha256.Sum256([]byte("bhg:gmail:fingerprint-salt-binding:v1\x00" + ownerID))
	return credentialvault.Binding{OwnerID: ownerID, ProviderID: ProviderID, AccountFingerprint: hex.EncodeToString(digest[:]), Purpose: fingerprintPurpose}
}

func (c *Client) accountFingerprint(ctx context.Context, ownerID, email string) (string, error) {
	binding := fingerprintSaltBinding(ownerID)
	salt, err := c.credentials.Load(ctx, binding)
	if errors.Is(err, credentialvault.ErrNotFound) {
		salt = make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, salt); err != nil {
			return "", ErrProtectedCredentialUnavailable
		}
		if err := c.credentials.Save(ctx, binding, salt); err != nil {
			wipe(salt)
			return "", ErrProtectedCredentialUnavailable
		}
	} else if err != nil {
		return "", ErrProtectedCredentialUnavailable
	}
	defer wipe(salt)
	if len(salt) != 32 {
		return "", ErrProtectedCredentialUnavailable
	}
	return accountFingerprint(salt, email), nil
}

func accountFingerprint(salt []byte, email string) string {
	canonical := strings.ToLower(strings.TrimSpace(email))
	mac := hmacSHA256(salt, []byte("google-gmail-account:v1\x00"+canonical))
	return hex.EncodeToString(mac)
}

func hmacSHA256(key, value []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(value)
	return mac.Sum(nil)
}

func wipe(value []byte) {
	for index := range value {
		value[index] = 0
	}
}

func (c *Client) nowUTC() time.Time { return c.now().UTC() }

func (c *Client) ensureConnected(ctx context.Context, owner OwnerSession) (StoredAccount, tokenBundle, context.Context, func(), error) {
	opCtx, release, err := c.beginOperation(ctx, owner)
	if err != nil {
		return StoredAccount{}, tokenBundle{}, nil, nil, err
	}
	account, bundle, err := c.accountForUse(opCtx, owner)
	if err != nil {
		release()
		return StoredAccount{}, tokenBundle{}, nil, nil, err
	}
	return account, bundle, opCtx, release, nil
}

func (c *Client) updatePermission(ctx context.Context, ownerID, fingerprint string, permission PermissionState) error {
	if err := c.mailbox.SetAccountPermission(ctx, ownerID, fingerprint, permission); err != nil {
		return ErrProtectedMailboxUnavailable
	}
	return nil
}

func cloneLabels(values []string) []string {
	return append([]string(nil), values...)
}
