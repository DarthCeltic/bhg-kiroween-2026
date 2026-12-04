package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"time"
)

var (
	// ErrPayPalCredentialProviderUnavailable means the protected credential store could not be used.
	ErrPayPalCredentialProviderUnavailable = errors.New("PayPal protected credential store is unavailable")
	// ErrPayPalCredentialUnavailable means the owner-bound Sandbox credential is missing or invalid.
	ErrPayPalCredentialUnavailable = errors.New("PayPal Sandbox credential is missing or invalid")
	// ErrPayPalCredentialOwnerMismatch means the requested service owner does not match the stored binding.
	ErrPayPalCredentialOwnerMismatch = errors.New("PayPal Sandbox credential owner binding is invalid")

	payPalOwnerIDPattern = regexp.MustCompile(`^bhg-owner:[a-f0-9]{64}$`)
)

// PayPalSandboxCredentialMaterial is a short-lived, opaque credential record.
// Its fields are private so it cannot be serialized or logged with credential
// values. Providers should return a fresh value for each load and clear their
// own source buffers after constructing it.
type PayPalSandboxCredentialMaterial struct {
	ownerID      string
	clientID     []byte
	clientSecret []byte
	redirectURI  string
}

// NewPayPalSandboxCredentialMaterial copies the provider's temporary buffers.
// The caller remains responsible for clearing its own input slices.
func NewPayPalSandboxCredentialMaterial(ownerID string, clientID, clientSecret []byte, redirectURI string) PayPalSandboxCredentialMaterial {
	return PayPalSandboxCredentialMaterial{
		ownerID: ownerID, clientID: append([]byte(nil), clientID...),
		clientSecret: append([]byte(nil), clientSecret...), redirectURI: redirectURI,
	}
}

// String prevents credential buffers from appearing in formatted logs.
func (PayPalSandboxCredentialMaterial) String() string {
	return "PayPalSandboxCredentialMaterial{values:[redacted]}"
}

// GoString prevents %#v formatting from exposing the opaque credential fields.
func (PayPalSandboxCredentialMaterial) GoString() string {
	return "PayPalSandboxCredentialMaterial{values:[redacted]}"
}

// PayPalSandboxCredentialProvider supplies one owner-bound Sandbox app
// credential record from a qualified service-owned store. It must never be
// implemented by a renderer or an unpackaged environment reader.
type PayPalSandboxCredentialProvider interface {
	LoadPayPalSandboxCredentials(context.Context, string) (PayPalSandboxCredentialMaterial, error)
}

func (credentials *PayPalSandboxCredentialMaterial) clear() {
	if credentials == nil {
		return
	}
	clear(credentials.clientID)
	clear(credentials.clientSecret)
	credentials.clientID = nil
	credentials.clientSecret = nil
	credentials.ownerID = ""
	credentials.redirectURI = ""
}

func newPayPalSandboxFromCredentialProvider(
	ctx context.Context,
	ownerID string,
	provider PayPalSandboxCredentialProvider,
) (*paypalClient, string, error) {
	listenAddress := currentBHGListenAddress()
	redirectURI, err := PayPalSandboxIdentityCallbackURL(listenAddress)
	if err != nil {
		return nil, "", err
	}
	return newPayPalSandboxFromCredentialProviderAt(ctx, ownerID, provider, redirectURI)
}

// newPayPalSandboxFromCredentialProviderAt pins credentials to a callback
// selected by trusted host composition. Packaged service callers should pass
// their fixed loopback listener instead of inheriting a process environment.
func newPayPalSandboxFromCredentialProviderAt(
	ctx context.Context,
	ownerID string,
	provider PayPalSandboxCredentialProvider,
	redirectURI string,
) (*paypalClient, string, error) {
	parsedRedirect, err := url.Parse(redirectURI)
	if err != nil || parsedRedirect.Host == "" || !validPayPalIdentityRedirect(redirectURI, parsedRedirect.Host) {
		return nil, "", ErrPayPalIdentityNotConfigured
	}
	listenAddress := parsedRedirect.Host
	credentials, err := loadPayPalSandboxCredentials(ctx, ownerID, provider, redirectURI, listenAddress)
	if err != nil {
		return nil, "", err
	}
	fingerprint := paypalCredentialFingerprintBytes(credentials.clientID)
	credentials.clear()
	return &paypalClient{
		baseURL: paypalSandboxBaseURL, httpClient: http.DefaultClient,
		credentialProvider: provider, credentialOwnerID: ownerID,
		credentialFingerprint: fingerprint, redirectURI: redirectURI, requireQualificationEvidence: true,
	}, redirectURI, nil
}

// PayPalSandboxIdentityCallbackURL creates the canonical local callback for a
// trusted BHG loopback listener. It rejects non-loopback or malformed hosts.
func PayPalSandboxIdentityCallbackURL(listenAddress string) (string, error) {
	redirectURI := "http://" + listenAddress + paypalIdentityCallbackPath
	if !validPayPalIdentityRedirect(redirectURI, listenAddress) {
		return "", ErrPayPalIdentityNotConfigured
	}
	return redirectURI, nil
}

func loadPayPalSandboxCredentials(
	ctx context.Context,
	ownerID string,
	provider PayPalSandboxCredentialProvider,
	expectedRedirectURI string,
	listenAddress string,
) (PayPalSandboxCredentialMaterial, error) {
	if ctx == nil {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}
	if err := ctx.Err(); err != nil {
		return PayPalSandboxCredentialMaterial{}, err
	}
	if nilPayPalCredentialProvider(provider) {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialProviderUnavailable
	}
	if !payPalOwnerIDPattern.MatchString(ownerID) {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialOwnerMismatch
	}
	credentials, err := provider.LoadPayPalSandboxCredentials(ctx, ownerID)
	if err != nil {
		credentials.clear()
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialProviderUnavailable
	}
	if credentials.ownerID != ownerID {
		credentials.clear()
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialOwnerMismatch
	}
	if !validPayPalCredentialBytes(credentials.clientID, 256) || !validPayPalCredentialBytes(credentials.clientSecret, 4096) ||
		credentials.redirectURI != expectedRedirectURI || !validPayPalIdentityRedirect(credentials.redirectURI, listenAddress) {
		credentials.clear()
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}
	return credentials, nil
}

func nilPayPalCredentialProvider(provider PayPalSandboxCredentialProvider) bool {
	if provider == nil {
		return true
	}
	value := reflect.ValueOf(provider)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func validPayPalCredentialBytes(value []byte, maxBytes int) bool {
	if len(value) == 0 || len(value) > maxBytes || !bytes.Equal(bytes.TrimSpace(value), value) {
		return false
	}
	for _, b := range value {
		if b < 0x20 || b == 0x7f {
			return false
		}
	}
	return true
}

func paypalCredentialFingerprintBytes(clientID []byte) string {
	material := append([]byte("bhg/paypal-sandbox-client-id/v1\n"), clientID...)
	digest := sha256.Sum256(material)
	clear(material)
	return hex.EncodeToString(digest[:])
}

func (client *paypalClient) credentialFingerprintValue() string {
	if client == nil {
		return ""
	}
	if client.credentialFingerprint != "" {
		return client.credentialFingerprint
	}
	return paypalCredentialFingerprint(client.clientID)
}

func (client *paypalClient) loadCredentialMaterial(ctx context.Context) (PayPalSandboxCredentialMaterial, error) {
	if client == nil {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}
	if client.credentialProvider != nil {
		listenAddress := currentBHGListenAddress()
		credentials, err := loadPayPalSandboxCredentials(ctx, client.credentialOwnerID, client.credentialProvider, client.redirectURI, listenAddress)
		if err != nil {
			return PayPalSandboxCredentialMaterial{}, err
		}
		fingerprint := paypalCredentialFingerprintBytes(credentials.clientID)
		if fingerprint != client.credentialFingerprint {
			credentials.clear()
			return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
		}
		return credentials, nil
	}
	// Direct string credentials are retained only for package-local synthetic
	// HTTP contract tests. Production clients must use the injected provider.
	if client.baseURL == paypalSandboxBaseURL || client.clientID == "" || client.clientSecret == "" {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialProviderUnavailable
	}
	return NewPayPalSandboxCredentialMaterial(client.credentialOwnerID, []byte(client.clientID), []byte(client.clientSecret), client.redirectURI), nil
}

func (client *paypalClient) publicClientID(ctx context.Context) (string, error) {
	credentials, err := client.loadCredentialMaterial(ctx)
	if err != nil {
		return "", err
	}
	defer credentials.clear()
	return string(credentials.clientID), nil
}

func (client *paypalClient) clearTransientState() {
	if client == nil {
		return
	}
	client.tokenMu.Lock()
	defer client.tokenMu.Unlock()
	client.accessToken = ""
	client.accessScope = ""
	client.accessAppIDFingerprint = ""
	client.tokenExpiry = time.Time{}
}
