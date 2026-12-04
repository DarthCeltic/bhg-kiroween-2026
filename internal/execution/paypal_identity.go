package execution

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	paypalIdentityCallbackPath  = "/api/v1/execution/paypal/sandbox-account-identity/callback"
	paypalIdentityTokenPath     = "/v1/identity/openidconnect/tokenservice"
	paypalIdentityStateLifetime = 10 * time.Minute
	paypalIdentityScope         = "openid " + paypalAccountAttributes
)

var payPalIdentityCheckIDPattern = regexp.MustCompile(`^pai_[a-f0-9]{32}$`)

type PayPalSandboxAccountIdentityStatus struct {
	CheckID                  string    `json:"check_id"`
	CheckedAt                time.Time `json:"checked_at"`
	AccountReference         string    `json:"account_reference"`
	AccountType              string    `json:"account_type"`
	VerifiedAccount          bool      `json:"verified_account"`
	EvidenceSHA256           string    `json:"evidence_sha256"`
	accountFingerprintSHA256 string    `json:"-"`
}

type PayPalSandboxAccountIdentitySnapshot struct {
	Configured         bool                                `json:"configured"`
	RedirectConfigured bool                                `json:"redirect_configured"`
	CallbackURL        string                              `json:"callback_url,omitempty"`
	LedgerQuarantined  bool                                `json:"ledger_quarantined"`
	Status             *PayPalSandboxAccountIdentityStatus `json:"status,omitempty"`
}

type PayPalSandboxIdentityLinkStart struct {
	AuthorizationURL string `json:"authorization_url"`
	CallbackURL      string `json:"callback_url"`
}

type pendingPayPalIdentityLink struct {
	state                 string
	credentialFingerprint string
	redirectURL           string
	ownerSessionID        string
	expiresAt             time.Time
}

type payPalIdentityConsentContextKey struct{}

// WithPayPalSandboxIdentityConsent binds the read-only OAuth exchange to the
// current service-owned owner session after the API has verified packaged
// transport, fresh OS owner verification, and the explicit identity consent.
// It is process-local authorization context, never a renderer-supplied token.
func WithPayPalSandboxIdentityConsent(ctx context.Context, ownerSessionID string) context.Context {
	if ctx == nil || ownerSessionID == "" || len(ownerSessionID) > 256 || strings.ContainsAny(ownerSessionID, "\x00\r\n\t") {
		return ctx
	}
	return context.WithValue(ctx, payPalIdentityConsentContextKey{}, ownerSessionID)
}

func hasPayPalSandboxIdentityConsent(ctx context.Context, ownerSessionID string) bool {
	if ctx == nil || ownerSessionID == "" {
		return false
	}
	provided, _ := ctx.Value(payPalIdentityConsentContextKey{}).(string)
	return provided == ownerSessionID
}

// PayPalSandboxIdentityLinker performs a user-consented, read-only Sandbox
// account identity check. It never retains OAuth access or refresh tokens.
type PayPalSandboxIdentityLinker struct {
	Ledger *Ledger

	ownerID            string
	credentialProvider PayPalSandboxCredentialProvider
	redirectURI        string

	mu      sync.Mutex
	pending *pendingPayPalIdentityLink

	newClient     func() (*paypalClient, string, error)
	qualification *PayPalSandboxQualification
}

// CurrentDraftCapability reads the local grant bound to the currently linked
// Sandbox merchant. It never calls PayPal or changes provider state.
func (linker *PayPalSandboxIdentityLinker) CurrentDraftCapability(ctx context.Context) (PayPalDraftCapabilityStatus, error) {
	status := PayPalDraftCapabilityStatus{Capability: paypalDraftCapability, Environment: "sandbox"}
	if linker == nil || linker.Ledger == nil {
		return status, ErrLedgerUnavailable
	}
	client, _, err := linker.clientForOwner(ctx)
	if errors.Is(err, ErrPayPalNotConfigured) {
		return status, nil
	}
	if err != nil {
		return status, err
	}
	defer client.clearTransientState()
	if err := client.requireExternalRequests(); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	status.Configured = true
	credentialFingerprint := client.credentialFingerprintValue()
	identity, err := linker.Ledger.latestPayPalSandboxAccountIdentity(ctx, credentialFingerprint)
	if errors.Is(err, ErrPayPalAccountIdentityNotFound) {
		return status, nil
	}
	if err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	return linker.Ledger.currentPayPalDraftCapability(ctx, credentialFingerprint, identity)
}

// GrantDraftCapability records the local user's explicit, account-bound BHG
// consent for draft creation. The grant alone never qualifies PayPal
// permission or enables a provider request.
func (linker *PayPalSandboxIdentityLinker) GrantDraftCapability(ctx context.Context, confirmed bool) (PayPalDraftCapabilityStatus, error) {
	if !confirmed {
		return PayPalDraftCapabilityStatus{}, ErrPayPalDraftCapabilityConsentRequired
	}
	if linker == nil || linker.Ledger == nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	client, _, err := linker.clientForOwner(ctx)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	defer client.clearTransientState()
	if err := client.requireExternalRequests(); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	credentialFingerprint := client.credentialFingerprintValue()
	identity, err := linker.Ledger.latestPayPalSandboxAccountIdentity(ctx, credentialFingerprint)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	return linker.Ledger.grantPayPalDraftCapability(ctx, credentialFingerprint, identity, confirmed)
}

// RevokeDraftCapability appends a durable revocation event for the exact
// account-bound grant selected in the workbench.
func (linker *PayPalSandboxIdentityLinker) RevokeDraftCapability(ctx context.Context, grantID string, confirmed bool) (PayPalDraftCapabilityStatus, error) {
	if linker == nil || linker.Ledger == nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	return linker.Ledger.revokePayPalDraftCapability(ctx, grantID, confirmed)
}

func NewPayPalSandboxIdentityLinker(ledger *Ledger) *PayPalSandboxIdentityLinker {
	return &PayPalSandboxIdentityLinker{Ledger: ledger}
}

// RequireQualificationEvidence binds ordinary draft clients created by this
// linker to the current local Sandbox qualification report. It never opens
// the separate adapter gate or authorizes a provider operation.
func (linker *PayPalSandboxIdentityLinker) RequireQualificationEvidence(qualification *PayPalSandboxQualification) {
	if linker == nil {
		return
	}
	linker.mu.Lock()
	defer linker.mu.Unlock()
	linker.qualification = qualification
}

// NewPayPalSandboxIdentityLinkerWithCredentialProvider binds Sandbox identity
// flows to one service-derived owner and a credential provider. External
// requests remain disabled until a separately qualified broker enables them.
func NewPayPalSandboxIdentityLinkerWithCredentialProvider(
	ledger *Ledger,
	ownerID string,
	provider PayPalSandboxCredentialProvider,
) *PayPalSandboxIdentityLinker {
	redirectURI, _ := PayPalSandboxIdentityCallbackURL(currentBHGListenAddress())
	return &PayPalSandboxIdentityLinker{Ledger: ledger, ownerID: ownerID, credentialProvider: provider, redirectURI: redirectURI}
}

// NewPayPalSandboxIdentityLinkerWithCredentialProviderAt binds the Sandbox
// identity flow to a service-selected callback. It is intended for packaged
// service composition, where the listener must not be inferred from an
// inherited environment variable.
func NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
	ledger *Ledger,
	ownerID string,
	provider PayPalSandboxCredentialProvider,
	redirectURI string,
) (*PayPalSandboxIdentityLinker, error) {
	parsedRedirect, err := url.Parse(redirectURI)
	if !payPalOwnerIDPattern.MatchString(ownerID) || nilPayPalCredentialProvider(provider) || err != nil ||
		parsedRedirect.Host == "" || !validPayPalIdentityRedirect(redirectURI, parsedRedirect.Host) {
		return nil, ErrPayPalCredentialUnavailable
	}
	return &PayPalSandboxIdentityLinker{
		Ledger: ledger, ownerID: ownerID, credentialProvider: provider, redirectURI: redirectURI,
	}, nil
}

func (linker *PayPalSandboxIdentityLinker) clientForOwner(ctx context.Context) (*paypalClient, string, error) {
	var client *paypalClient
	var redirectURL string
	var err error
	if linker.newClient != nil {
		client, redirectURL, err = linker.newClient()
	} else if linker.credentialProvider != nil {
		if linker.redirectURI != "" {
			client, redirectURL, err = newPayPalSandboxFromCredentialProviderAt(ctx, linker.ownerID, linker.credentialProvider, linker.redirectURI)
		} else {
			client, redirectURL, err = newPayPalSandboxFromCredentialProvider(ctx, linker.ownerID, linker.credentialProvider)
		}
	} else {
		client, redirectURL, err = newPayPalSandboxFromEnvironmentWithRedirect()
	}
	if err != nil {
		return nil, "", err
	}
	linker.mu.Lock()
	qualification := linker.qualification
	linker.mu.Unlock()
	if client != nil && qualification != nil {
		client.requireQualificationEvidence = true
		client.qualificationEvidence = qualification
	}
	return client, redirectURL, nil
}

func (linker *PayPalSandboxIdentityLinker) callback() (string, string) {
	if linker != nil && linker.redirectURI != "" {
		parsed, err := url.Parse(linker.redirectURI)
		if err == nil {
			return linker.redirectURI, parsed.Host
		}
		return linker.redirectURI, ""
	}
	listenAddress := currentBHGListenAddress()
	redirectURI, _ := PayPalSandboxIdentityCallbackURL(listenAddress)
	return redirectURI, listenAddress
}

func (linker *PayPalSandboxIdentityLinker) callbackListenAddress() string {
	_, listenAddress := linker.callback()
	return listenAddress
}

// clientFromEnvironment preserves existing package-local consumers while the
// service call sites migrate to context-aware credential injection.
func (linker *PayPalSandboxIdentityLinker) clientFromEnvironment() (*paypalClient, string, error) {
	return linker.clientForOwner(context.Background())
}

func (linker *PayPalSandboxIdentityLinker) Snapshot(ctx context.Context) (PayPalSandboxAccountIdentitySnapshot, error) {
	if linker == nil || linker.Ledger == nil {
		return PayPalSandboxAccountIdentitySnapshot{}, ErrLedgerUnavailable
	}
	callbackURL, callbackListenAddress := linker.callback()
	snapshot := PayPalSandboxAccountIdentitySnapshot{CallbackURL: callbackURL}
	quarantined, err := linker.Ledger.RestoreQuarantined(ctx)
	if err != nil {
		return snapshot, err
	}
	snapshot.LedgerQuarantined = quarantined
	client, redirectURL, err := linker.clientForOwner(ctx)
	if errors.Is(err, ErrPayPalNotConfigured) {
		return snapshot, nil
	}
	if err != nil {
		if quarantined {
			return snapshot, nil
		}
		return snapshot, err
	}
	defer client.clearTransientState()
	snapshot.Configured = true
	if validPayPalIdentityRedirect(redirectURL, callbackListenAddress) {
		snapshot.RedirectConfigured = true
	}
	if quarantined {
		return snapshot, nil
	}
	status, err := linker.Ledger.latestPayPalSandboxAccountIdentity(ctx, client.credentialFingerprintValue())
	if errors.Is(err, ErrLedgerQuarantined) {
		snapshot.LedgerQuarantined = true
		return snapshot, nil
	}
	if errors.Is(err, ErrPayPalAccountIdentityNotFound) {
		return snapshot, nil
	}
	if err != nil {
		return PayPalSandboxAccountIdentitySnapshot{}, err
	}
	snapshot.Status = &status
	return snapshot, nil
}

func (linker *PayPalSandboxIdentityLinker) Begin(ctx context.Context) (PayPalSandboxIdentityLinkStart, error) {
	return linker.begin(ctx, "")
}

// BeginForOwnerSession binds the one-use provider callback to the service-owned
// owner session that initiated it. The session identifier is retained only in
// the protected process while the pending state is live; it is never returned
// to the renderer or included in the provider redirect.
func (linker *PayPalSandboxIdentityLinker) BeginForOwnerSession(ctx context.Context, ownerSessionID string) (PayPalSandboxIdentityLinkStart, error) {
	if ownerSessionID == "" || len(ownerSessionID) > 256 || strings.ContainsAny(ownerSessionID, "\x00\r\n\t") {
		return PayPalSandboxIdentityLinkStart{}, ErrPayPalIdentityState
	}
	if !hasPayPalSandboxIdentityConsent(ctx, ownerSessionID) {
		return PayPalSandboxIdentityLinkStart{}, ErrPayPalIdentityState
	}
	return linker.begin(ctx, ownerSessionID)
}

func (linker *PayPalSandboxIdentityLinker) begin(ctx context.Context, ownerSessionID string) (PayPalSandboxIdentityLinkStart, error) {
	if linker == nil || linker.Ledger == nil {
		return PayPalSandboxIdentityLinkStart{}, ErrLedgerUnavailable
	}
	quarantined, err := linker.Ledger.RestoreQuarantined(ctx)
	if err != nil {
		return PayPalSandboxIdentityLinkStart{}, ErrLedgerUnavailable
	}
	if quarantined {
		return PayPalSandboxIdentityLinkStart{}, ErrLedgerQuarantined
	}
	client, redirectURL, err := linker.clientForOwner(ctx)
	if err != nil {
		return PayPalSandboxIdentityLinkStart{}, err
	}
	defer client.clearTransientState()
	// The service runtime must attach a current, broker/session-bound identity
	// read capability. This path never changes the global external-request flag.
	if err := client.requireProtectedReadCapability(ctx, PayPalProtectedIdentityRead, "current-sandbox-account"); err != nil {
		return PayPalSandboxIdentityLinkStart{}, err
	}
	_, callbackListenAddress := linker.callback()
	if !validPayPalIdentityRedirect(redirectURL, callbackListenAddress) {
		return PayPalSandboxIdentityLinkStart{}, ErrPayPalIdentityNotConfigured
	}
	stateBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		return PayPalSandboxIdentityLinkStart{}, ErrPayPalUnavailable
	}
	state := hex.EncodeToString(stateBytes)
	clientID, err := client.publicClientID(ctx)
	if err != nil {
		return PayPalSandboxIdentityLinkStart{}, err
	}
	stateDigest := sha256.Sum256([]byte(state))
	stateDigestText := hex.EncodeToString(stateDigest[:])
	linker.mu.Lock()
	linker.pending = &pendingPayPalIdentityLink{
		state: stateDigestText, credentialFingerprint: client.credentialFingerprintValue(),
		redirectURL: redirectURL, ownerSessionID: ownerSessionID, expiresAt: time.Now().UTC().Add(paypalIdentityStateLifetime),
	}
	linker.mu.Unlock()

	authorizationURL, err := payPalIdentityAuthorizationURL(clientID, redirectURL, state)
	clientID = ""
	if err != nil {
		linker.Cancel(state)
		return PayPalSandboxIdentityLinkStart{}, ErrPayPalIdentityNotConfigured
	}
	return PayPalSandboxIdentityLinkStart{AuthorizationURL: authorizationURL, CallbackURL: redirectURL}, nil
}

// PendingOwnerSessionID returns the initiating session only for the one
// current, unexpired callback state. It is an internal protected-runtime
// check; callers must never serialize the returned session identifier.
func (linker *PayPalSandboxIdentityLinker) PendingOwnerSessionID(state string) (string, bool) {
	if linker == nil || len(state) != 64 {
		return "", false
	}
	providedDigest := sha256.Sum256([]byte(state))
	providedDigestText := hex.EncodeToString(providedDigest[:])
	linker.mu.Lock()
	defer linker.mu.Unlock()
	if linker.pending == nil || linker.pending.ownerSessionID == "" || !time.Now().UTC().Before(linker.pending.expiresAt) ||
		subtle.ConstantTimeCompare([]byte(providedDigestText), []byte(linker.pending.state)) != 1 {
		return "", false
	}
	return linker.pending.ownerSessionID, true
}

// ValidatePendingSystemBrowserFlow confirms that a protected broker is opening
// the exact current service-issued LIPP flow. It performs only local credential
// and ledger reads; it does not make a provider request or consume the pending
// callback state.
func (linker *PayPalSandboxIdentityLinker) ValidatePendingSystemBrowserFlow(
	ctx context.Context,
	authorizationURL, callbackURL string,
) (string, bool) {
	if linker == nil || linker.Ledger == nil || linker.Ledger.db == nil || ctx == nil || ctx.Err() != nil {
		return "", false
	}
	if callbackURL != linker.redirectURI || !validPayPalIdentityRedirect(callbackURL, linker.callbackListenAddress()) {
		return "", false
	}
	state, requestedClientID, err := parsePayPalSandboxIdentityAuthorizationURL(authorizationURL, callbackURL)
	if err != nil {
		return "", false
	}
	ownerSessionID, ok := linker.PendingOwnerSessionID(state)
	if !ok {
		return "", false
	}
	quarantined, err := linker.Ledger.RestoreQuarantined(ctx)
	if err != nil || quarantined {
		return "", false
	}
	client, redirectURL, err := linker.clientForOwner(ctx)
	if err != nil || client == nil {
		return "", false
	}
	defer client.clearTransientState()
	currentClientID, err := client.publicClientID(ctx)
	if err != nil || currentClientID != requestedClientID || redirectURL != callbackURL ||
		client.credentialFingerprintValue() == "" {
		return "", false
	}
	providedDigest := sha256.Sum256([]byte(state))
	linker.mu.Lock()
	pending := linker.pending
	current := pending != nil && pending.ownerSessionID == ownerSessionID && pending.redirectURL == callbackURL &&
		pending.credentialFingerprint == client.credentialFingerprintValue() && time.Now().UTC().Before(pending.expiresAt) &&
		subtle.ConstantTimeCompare([]byte(pending.state), []byte(hex.EncodeToString(providedDigest[:]))) == 1
	linker.mu.Unlock()
	if !current {
		return "", false
	}
	return ownerSessionID, true
}

func parsePayPalSandboxIdentityAuthorizationURL(authorizationURL, callbackURL string) (state, clientID string, err error) {
	if len(authorizationURL) == 0 || len(authorizationURL) > 12<<10 || strings.ContainsAny(authorizationURL, "\r\n\t# ") {
		return "", "", ErrPayPalIdentityState
	}
	parsed, err := url.Parse(authorizationURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "www.sandbox.paypal.com" || parsed.User != nil ||
		parsed.Opaque != "" || parsed.EscapedPath() != "/connect" || parsed.Fragment != "" {
		return "", "", ErrPayPalIdentityState
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || len(query) != 6 {
		return "", "", ErrPayPalIdentityState
	}
	for _, key := range []string{"flowEntry", "client_id", "response_type", "scope", "redirect_uri", "state"} {
		if len(query[key]) != 1 || query.Get(key) == "" {
			return "", "", ErrPayPalIdentityState
		}
	}
	state, clientID = query.Get("state"), query.Get("client_id")
	if query.Get("flowEntry") != "static" || query.Get("response_type") != "code" ||
		query.Get("scope") != paypalIdentityScope || query.Get("redirect_uri") != callbackURL ||
		!sha256Pattern.MatchString(state) || len(clientID) > 255 || strings.ContainsAny(clientID, " \t\r\n\x00") {
		return "", "", ErrPayPalIdentityState
	}
	return state, clientID, nil
}

func payPalIdentityAuthorizationURL(clientID, redirectURL, state string) (string, error) {
	u, err := url.Parse("https://www.sandbox.paypal.com/connect")
	if err != nil {
		return "", err
	}
	query := u.Query()
	query.Set("flowEntry", "static")
	query.Set("client_id", clientID)
	query.Set("response_type", "code")
	query.Set("scope", paypalIdentityScope)
	query.Set("redirect_uri", redirectURL)
	query.Set("state", state)
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func (linker *PayPalSandboxIdentityLinker) Complete(ctx context.Context, state, authorizationCode string) (PayPalSandboxAccountIdentityStatus, error) {
	if linker == nil || linker.Ledger == nil {
		return PayPalSandboxAccountIdentityStatus{}, ErrLedgerUnavailable
	}
	if ownerSessionID, pending := linker.PendingOwnerSessionID(state); pending {
		if !hasPayPalSandboxIdentityConsent(ctx, ownerSessionID) {
			return PayPalSandboxAccountIdentityStatus{}, ErrPayPalIdentityState
		}
	}
	client, redirectURL, err := linker.clientForOwner(ctx)
	if err != nil {
		return PayPalSandboxAccountIdentityStatus{}, err
	}
	defer client.clearTransientState()
	if err := client.requireProtectedReadCapability(ctx, PayPalProtectedIdentityRead, "current-sandbox-account"); err != nil {
		return PayPalSandboxAccountIdentityStatus{}, err
	}
	pending, err := linker.consumePending(state)
	if err != nil {
		return PayPalSandboxAccountIdentityStatus{}, err
	}
	credentialFingerprint := client.credentialFingerprintValue()
	if pending.credentialFingerprint != credentialFingerprint || pending.redirectURL != redirectURL ||
		!validPayPalIdentityRedirect(redirectURL, linker.callbackListenAddress()) {
		return PayPalSandboxAccountIdentityStatus{}, ErrPayPalIdentityState
	}
	quarantined, err := linker.Ledger.RestoreQuarantined(ctx)
	if err != nil {
		return PayPalSandboxAccountIdentityStatus{}, ErrLedgerUnavailable
	}
	if quarantined {
		return PayPalSandboxAccountIdentityStatus{}, ErrLedgerQuarantined
	}
	if !validPayPalAuthorizationCode(authorizationCode) {
		return PayPalSandboxAccountIdentityStatus{}, ErrPayPalIdentityState
	}
	claims, err := readPayPalSandboxAccountIdentity(ctx, client, authorizationCode, redirectURL)
	if err != nil {
		return PayPalSandboxAccountIdentityStatus{}, err
	}
	if claims.UserID == "" || !validPayPalAccountType(claims.AccountType) || claims.VerifiedAccount == nil {
		claims.UserID = ""
		return PayPalSandboxAccountIdentityStatus{}, ErrPayPalIdentityAttributes
	}
	accountFingerprint := payPalAccountFingerprint(claims.UserID, credentialFingerprint)
	claims.UserID = ""
	checkID, err := newExecutionID("pai")
	if err != nil {
		return PayPalSandboxAccountIdentityStatus{}, ErrPayPalUnavailable
	}
	status := PayPalSandboxAccountIdentityStatus{
		CheckID: checkID, CheckedAt: time.Now().UTC(), AccountReference: payPalAccountReference(accountFingerprint), AccountType: claims.AccountType,
		VerifiedAccount:          *claims.VerifiedAccount,
		accountFingerprintSHA256: accountFingerprint,
	}
	status.EvidenceSHA256 = payPalIdentityEvidenceDigest(status, credentialFingerprint)
	if err := linker.Ledger.recordPayPalSandboxAccountIdentity(ctx, status, credentialFingerprint); err != nil {
		return PayPalSandboxAccountIdentityStatus{}, err
	}
	return status, nil
}

func (linker *PayPalSandboxIdentityLinker) consumePending(state string) (*pendingPayPalIdentityLink, error) {
	if len(state) != 64 {
		return nil, ErrPayPalIdentityState
	}
	linker.mu.Lock()
	defer linker.mu.Unlock()
	if linker.pending == nil {
		return nil, ErrPayPalIdentityState
	}
	providedDigest := sha256.Sum256([]byte(state))
	providedDigestText := hex.EncodeToString(providedDigest[:])
	if subtle.ConstantTimeCompare([]byte(providedDigestText), []byte(linker.pending.state)) != 1 {
		return nil, ErrPayPalIdentityState
	}
	pending := linker.pending
	linker.pending = nil
	if !time.Now().UTC().Before(pending.expiresAt) {
		return nil, ErrPayPalIdentityState
	}
	return pending, nil
}

func (linker *PayPalSandboxIdentityLinker) Cancel(state string) {
	if linker == nil || len(state) != 64 {
		return
	}
	providedDigest := sha256.Sum256([]byte(state))
	providedDigestText := hex.EncodeToString(providedDigest[:])
	linker.mu.Lock()
	if linker.pending != nil && subtle.ConstantTimeCompare([]byte(providedDigestText), []byte(linker.pending.state)) == 1 {
		linker.pending = nil
	}
	linker.mu.Unlock()
}

type paypalIdentityTokenResponse struct {
	AccessToken string `json:"access_token"`
	Scope       string `json:"scope"`
}

type paypalIdentityClaims struct {
	UserID          string `json:"user_id"`
	AccountType     string `json:"account_type"`
	VerifiedAccount *bool  `json:"verified_account"`
}

func readPayPalSandboxAccountIdentity(ctx context.Context, client *paypalClient, code, redirectURL string) (paypalIdentityClaims, error) {
	if err := client.requireProtectedPayPalRequest(ctx, http.MethodPost, paypalIdentityTokenPath); err != nil {
		return paypalIdentityClaims{}, err
	}
	if err := client.requirePayPalSandboxAPIOrigin(); err != nil {
		return paypalIdentityClaims{}, err
	}
	credentials, err := client.loadCredentialMaterial(ctx)
	if err != nil {
		return paypalIdentityClaims{}, err
	}
	defer credentials.clear()
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURL}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.baseURL+paypalIdentityTokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	request.SetBasicAuth(string(credentials.clientID), string(credentials.clientSecret))
	defer request.Header.Del("Authorization")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.doPayPalRequest(request)
	if err != nil {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	if response == nil {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, paypalResponseLimit+1))
	_ = response.Body.Close()
	defer clear(responseBody)
	if readErr != nil || len(responseBody) > paypalResponseLimit || response.StatusCode != http.StatusOK {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	var token paypalIdentityTokenResponse
	if err := strictjson.Validate(responseBody); err != nil {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	if err := json.Unmarshal(responseBody, &token); err != nil {
		token.AccessToken = ""
		token.Scope = ""
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	clear(responseBody)
	if token.AccessToken == "" || !hasPayPalScope(token.Scope, "openid") || !hasPayPalScope(token.Scope, paypalAccountAttributes) {
		token.AccessToken = ""
		token.Scope = ""
		return paypalIdentityClaims{}, ErrPayPalIdentityAttributes
	}
	token.Scope = ""
	requestURL := client.baseURL + paypalIdentityPath + "?schema=openid"
	if err := client.requireProtectedPayPalRequest(ctx, http.MethodGet, paypalIdentityPath); err != nil {
		token.AccessToken = ""
		return paypalIdentityClaims{}, err
	}
	request, err = http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		token.AccessToken = ""
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+token.AccessToken)
	token.AccessToken = ""
	token.Scope = ""
	response, err = client.doPayPalRequest(request)
	request.Header.Del("Authorization")
	if err != nil || response == nil {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	responseBody, readErr = io.ReadAll(io.LimitReader(response.Body, paypalResponseLimit+1))
	_ = response.Body.Close()
	defer clear(responseBody)
	if readErr != nil || len(responseBody) > paypalResponseLimit || response.StatusCode != http.StatusOK {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	var claims paypalIdentityClaims
	if err := strictjson.Validate(responseBody); err != nil {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	decodeErr := json.Unmarshal(responseBody, &claims)
	if decodeErr != nil {
		return paypalIdentityClaims{}, ErrPayPalUnavailable
	}
	return claims, nil
}

func validPayPalAuthorizationCode(code string) bool {
	if len(code) == 0 || len(code) > 4096 || strings.TrimSpace(code) != code {
		return false
	}
	for _, char := range code {
		if char < 0x21 || char == 0x7f {
			return false
		}
	}
	return true
}

func validPayPalAccountType(value string) bool {
	switch value {
	case "BUSINESS", "PERSONAL", "PREMIER":
		return true
	default:
		return false
	}
}

func payPalAccountFingerprint(accountID, credentialFingerprint string) string {
	digest := sha256.Sum256([]byte("bhg/paypal-sandbox-account-id/v1\n" + credentialFingerprint + "\n" + accountID))
	return hex.EncodeToString(digest[:])
}

func payPalAccountReference(accountFingerprint string) string {
	if !isSHA256(accountFingerprint) {
		return ""
	}
	return "acct-" + accountFingerprint[:16]
}

func payPalOperationAccountReference(accountIdentity string) string {
	const prefix = "paypal-sandbox:"
	if !strings.HasPrefix(accountIdentity, prefix) || len(accountIdentity) == len(prefix) {
		return ""
	}
	if reference := payPalAccountReference(strings.TrimPrefix(accountIdentity, prefix)); reference != "" {
		return reference
	}
	// Synthetic ledger fixtures may use account labels instead of a linked
	// Sandbox fingerprint. Keep the full identity out of the owner-action
	// display while deriving a stable pseudonymous reference from it.
	digest := sha256.Sum256([]byte(accountIdentity))
	return "acct-" + hex.EncodeToString(digest[:8])
}

func isPayPalAccountReference(value string) bool {
	if len(value) != len("acct-")+16 || !strings.HasPrefix(value, "acct-") || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value[len("acct-"):])
	return err == nil
}

func payPalIdentityEvidenceDigest(status PayPalSandboxAccountIdentityStatus, credentialFingerprint string) string {
	canonical := fmt.Sprintf("bhg/paypal-sandbox-account-identity/v1\n%s\n%s\n%s\n%s\n%s\n%t\n%s",
		status.CheckID, credentialFingerprint, status.accountFingerprintSHA256, "sandbox", status.AccountType,
		status.VerifiedAccount, status.CheckedAt.UTC().Format(time.RFC3339Nano))
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func validPayPalIdentityRedirect(value, listenAddress string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "http" || parsed.Host != listenAddress || parsed.Hostname() != "127.0.0.1" ||
		parsed.User != nil || parsed.Path != paypalIdentityCallbackPath || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.String() != value {
		return false
	}
	port := parsed.Port()
	return validPayPalPort(port)
}

func currentBHGListenAddress() string {
	if address := strings.TrimSpace(os.Getenv("BHG_LISTEN_ADDR")); address != "" {
		return address
	}
	return "127.0.0.1:8787"
}

func validPayPalPort(value string) bool {
	if value == "" {
		return false
	}
	port, err := strconv.Atoi(value)
	return err == nil && port > 0 && port <= 65535 && strconv.Itoa(port) == value
}
