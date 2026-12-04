package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

type PayPalProtectedReadOperation string

// PayPalReadOwnerSessionValidator rechecks the service-owned session at the
// provider boundary. A session snapshot in the API context is not enough:
// logout, recovery, or expiry can invalidate it before the HTTP request.
type PayPalReadOwnerSessionValidator interface {
	ValidateOwnerSession(context.Context, string, string) error
}

const (
	PayPalProtectedIdentityRead  PayPalProtectedReadOperation = "paypal.sandbox.identity.read"
	PayPalProtectedScopeRead     PayPalProtectedReadOperation = "paypal.sandbox.scope.read"
	PayPalProtectedInvoiceRead   PayPalProtectedReadOperation = "paypal.sandbox.invoice.read"
	paypalReadCapabilityLifetime                              = 2 * time.Minute
)

var ErrPayPalReadCapabilityUnavailable = errors.New("protected PayPal read capability is unavailable")

type paypalReadCapabilityContextKey struct{}

// paypalProtectedReadCapability is an in-process, request-scoped capability.
// It binds one read operation to the verified packaged-broker pipe peer, a
// live service owner session, and the exact credential fingerprint. It is
// never serialized or persisted and cannot authorize provider writes.
type paypalProtectedReadCapability struct {
	operation             PayPalProtectedReadOperation
	ownerID               string
	ownerSessionID        string
	ownerSessionExpiresAt time.Time
	peerPID               uint32
	packageFamily         string
	credentialFingerprint string
	targetID              string
	targetFingerprint     string
	consentFingerprint    string
	ownerSessionValidator PayPalReadOwnerSessionValidator
	expiresAt             time.Time
}

// WithProtectedPayPalReadCapability issues a short-lived read capability only
// from the verified Windows service-pipe peer and a live service-owned owner
// session. A caller-supplied boolean, renderer identity, or SecurityBoundary
// status string cannot construct one.
func (linker *PayPalSandboxIdentityLinker) WithProtectedPayPalReadCapability(
	ctx context.Context,
	ownerSession ownerauth.OwnerSession,
	operation PayPalProtectedReadOperation,
	target string,
	consentDigest string,
	ownerSessionValidator PayPalReadOwnerSessionValidator,
) (context.Context, error) {
	if linker == nil || linker.Ledger == nil || ctx == nil || ctx.Err() != nil ||
		linker.ownerID == "" || ownerSession.OwnerID() != linker.ownerID || ownerSession.SessionID() == "" ||
		!time.Now().Before(ownerSession.ExpiresAt()) || !validFingerprint(consentDigest) || ownerSessionValidator == nil ||
		ownerSessionValidator.ValidateOwnerSession(ctx, ownerSession.OwnerID(), ownerSession.SessionID()) != nil {
		return nil, ErrPayPalReadCapabilityUnavailable
	}
	peer, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(ctx)
	if !ok || peer.PID == 0 || strings.TrimSpace(peer.PackageFamily) != peer.PackageFamily || peer.PackageFamily == "" {
		return nil, ErrPayPalReadCapabilityUnavailable
	}
	if !validPayPalProtectedReadTarget(operation, target) {
		return nil, ErrPayPalReadCapabilityUnavailable
	}
	client, _, err := linker.clientForOwner(ctx)
	if err != nil {
		return nil, ErrPayPalReadCapabilityUnavailable
	}
	defer client.clearTransientState()
	fingerprint := client.credentialFingerprintValue()
	if !validFingerprint(fingerprint) || client.credentialOwnerID != linker.ownerID {
		return nil, ErrPayPalReadCapabilityUnavailable
	}
	now := time.Now().UTC()
	expiresAt := now.Add(paypalReadCapabilityLifetime)
	if ownerSession.ExpiresAt().Before(expiresAt) {
		expiresAt = ownerSession.ExpiresAt()
	}
	capability := paypalProtectedReadCapability{
		operation: operation, ownerID: ownerSession.OwnerID(), ownerSessionID: ownerSession.SessionID(),
		ownerSessionExpiresAt: ownerSession.ExpiresAt().UTC(), peerPID: peer.PID, packageFamily: peer.PackageFamily,
		credentialFingerprint: fingerprint, targetID: target, targetFingerprint: paypalReadTargetFingerprint(operation, target),
		consentFingerprint: consentDigest, ownerSessionValidator: ownerSessionValidator, expiresAt: expiresAt,
	}
	return context.WithValue(ctx, paypalReadCapabilityContextKey{}, capability), nil
}

// PayPalReadConsentDigest binds a read capability to its exact operation and
// target after the protected API has checked the explicit owner confirmation.
// The receipt digest is diagnostic only; it never opens a capability itself.
func PayPalReadConsentDigest(operation PayPalProtectedReadOperation, target string) string {
	if !validPayPalProtectedReadTarget(operation, target) {
		return ""
	}
	digest := sha256.Sum256([]byte("bhg/paypal-protected-read-consent/v1\n" + string(operation) + "\n" + target))
	return hex.EncodeToString(digest[:])
}

func validPayPalProtectedReadTarget(operation PayPalProtectedReadOperation, target string) bool {
	switch operation {
	case PayPalProtectedIdentityRead, PayPalProtectedScopeRead:
		return target == "current-sandbox-account"
	case PayPalProtectedInvoiceRead:
		return providerIDPattern.MatchString(target)
	default:
		return false
	}
}

func paypalReadTargetFingerprint(operation PayPalProtectedReadOperation, target string) string {
	digest := sha256.Sum256([]byte("bhg/paypal-protected-read-target/v1\n" + string(operation) + "\n" + target))
	return hex.EncodeToString(digest[:])
}

func paypalProtectedReadCapabilityFromContext(ctx context.Context) (paypalProtectedReadCapability, bool) {
	if ctx == nil {
		return paypalProtectedReadCapability{}, false
	}
	capability, ok := ctx.Value(paypalReadCapabilityContextKey{}).(paypalProtectedReadCapability)
	return capability, ok
}

func (c *paypalClient) requireProtectedReadCapability(
	ctx context.Context,
	operation PayPalProtectedReadOperation,
	target string,
) error {
	if c != nil && c.testOnlyProviderTransport && c.httpClient != nil &&
		c.baseURL != paypalSandboxBaseURL && isAllowedPayPalBaseURL(c.baseURL) {
		return nil
	}
	capability, ok := paypalProtectedReadCapabilityFromContext(ctx)
	peer, peerOK := verifiedtransport.PackagedBrokerPipeClientFromContext(ctx)
	now := time.Now().UTC()
	if !ok || !peerOK || capability.operation != operation || capability.ownerID == "" || capability.ownerSessionID == "" ||
		capability.peerPID == 0 || capability.peerPID != peer.PID || capability.packageFamily != peer.PackageFamily ||
		capability.credentialFingerprint == "" || c == nil || capability.credentialFingerprint != c.credentialFingerprintValue() ||
		capability.targetFingerprint != paypalReadTargetFingerprint(operation, target) ||
		capability.consentFingerprint != PayPalReadConsentDigest(operation, target) || capability.ownerSessionValidator == nil ||
		!now.Before(capability.expiresAt) || !now.Before(capability.ownerSessionExpiresAt) {
		return ErrPayPalLocalIsolationNotQualified
	}
	if err := capability.ownerSessionValidator.ValidateOwnerSession(ctx, capability.ownerID, capability.ownerSessionID); err != nil {
		return ErrPayPalLocalIsolationNotQualified
	}
	return nil
}

func (c *paypalClient) requireProtectedPayPalRequest(ctx context.Context, method, path string) error {
	if capability, ok := paypalOperationProofWriteCapabilityFromContext(ctx); ok {
		return capability.allowRequest(ctx, c, method, path)
	}
	if method == http.MethodPost && path == paypalIdentityTokenPath {
		return c.requireProtectedReadCapability(ctx, PayPalProtectedIdentityRead, "current-sandbox-account")
	}
	if method == http.MethodGet && path == paypalIdentityPath {
		return c.requireProtectedReadCapability(ctx, PayPalProtectedIdentityRead, "current-sandbox-account")
	}
	if method == http.MethodPost && path == paypalTokenPath {
		return c.requireProtectedPayPalTokenCapability(ctx)
	}
	if method == http.MethodGet && strings.HasPrefix(path, paypalInvoicesPath+"/") {
		invoiceID := strings.TrimPrefix(path, paypalInvoicesPath+"/")
		return c.requireProtectedReadCapability(ctx, PayPalProtectedInvoiceRead, invoiceID)
	}
	// This fallback preserves the independently consented qualification and
	// draft execution paths. It does not authorize the read-only checks above,
	// which require their own request-scoped protected capability.
	if c != nil && c.allowExternalRequests {
		return nil
	}
	return ErrPayPalLocalIsolationNotQualified
}

func (c *paypalClient) requireProtectedPayPalTokenCapability(ctx context.Context) error {
	if capability, ok := paypalOperationProofWriteCapabilityFromContext(ctx); ok {
		return capability.allowRequest(ctx, c, http.MethodPost, paypalTokenPath)
	}
	if c != nil && c.testOnlyProviderTransport && c.httpClient != nil &&
		c.baseURL != paypalSandboxBaseURL && isAllowedPayPalBaseURL(c.baseURL) {
		return nil
	}
	capability, ok := paypalProtectedReadCapabilityFromContext(ctx)
	if ok && capability.targetID != "" {
		return c.requireProtectedReadCapability(ctx, capability.operation, capability.targetID)
	}
	// Owner-approved provider-write and adapter-qualification workflows use
	// the separate execution authorization boundary. A read-check path always
	// carries a capability and cannot reach this fallback.
	return c.requireExternalRequests()
}
