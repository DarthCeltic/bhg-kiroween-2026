package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

type paypalOperationProofOwnerSessionContextKey struct{}
type paypalOperationProofWriteCapabilityContextKey struct{}

type paypalOperationProofOwnerSessionContext struct {
	session   ownerauth.OwnerSession
	validator PayPalReadOwnerSessionValidator
	peer      verifiedtransport.PackagedBrokerPipeClient
}

// WithPayPalOperationProofOwnerSession binds this flow to a current service
// owner session and verified packaged broker. Renderer fields cannot construct
// an ownerauth.OwnerSession, and the session is revalidated at the request edge.
func WithPayPalOperationProofOwnerSession(
	ctx context.Context,
	session ownerauth.OwnerSession,
	validator PayPalReadOwnerSessionValidator,
) (context.Context, error) {
	if ctx == nil || ctx.Err() != nil || session.OwnerID() == "" || session.SessionID() == "" ||
		validator == nil || !time.Now().Before(session.ExpiresAt()) {
		return nil, ErrPayPalOperationProofConsent
	}
	peer, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(ctx)
	if !ok || peer.PID == 0 || strings.TrimSpace(peer.PackageFamily) == "" ||
		validator.ValidateOwnerSession(ctx, session.OwnerID(), session.SessionID()) != nil {
		return nil, ErrPayPalOperationProofConsent
	}
	owner := paypalOperationProofOwnerSessionContext{session: session, validator: validator, peer: peer}
	return context.WithValue(ctx, paypalOperationProofOwnerSessionContextKey{}, owner), nil
}

func paypalOperationProofOwnerSessionFromContext(ctx context.Context) (paypalOperationProofOwnerSessionContext, error) {
	if ctx == nil {
		return paypalOperationProofOwnerSessionContext{}, ErrPayPalOperationProofConsent
	}
	owner, ok := ctx.Value(paypalOperationProofOwnerSessionContextKey{}).(paypalOperationProofOwnerSessionContext)
	peer, peerOK := verifiedtransport.PackagedBrokerPipeClientFromContext(ctx)
	if !ok || !peerOK || owner.peer != peer || peer.PID == 0 || owner.session.OwnerID() == "" ||
		owner.session.SessionID() == "" || owner.validator == nil || !time.Now().Before(owner.session.ExpiresAt()) ||
		owner.validator.ValidateOwnerSession(ctx, owner.session.OwnerID(), owner.session.SessionID()) != nil {
		return paypalOperationProofOwnerSessionContext{}, ErrPayPalOperationProofConsent
	}
	return owner, nil
}

type paypalOperationProofWriteCapability struct {
	mu sync.Mutex

	ownerID               string
	ownerSessionID        string
	ownerSessionExpiresAt time.Time
	ownerSessionValidator PayPalReadOwnerSessionValidator
	peerPID               uint32
	packageFamily         string
	credentialFingerprint string
	operationID           string
	invoiceNumber         string
	payloadSHA256         string
	ownerActionSHA256     string
	ownerChallengeID      string
	ownerCredentialSHA256 string
	proofExpiresAt        time.Time
	expiresAt             time.Time
	build                 PayPalQualificationBuildIdentity
	validateEvidence      func(context.Context) error

	tokenPostUsed     bool
	createPostUsed    bool
	readbackInvoiceID string
	readbackGetUsed   bool
}

const paypalOperationProofWriteCapabilityLifetime = 2 * time.Minute

func (q *PayPalSandboxQualification) withPayPalOperationProofWriteCapability(
	ctx context.Context,
	prepared preparedPayPalOperationProof,
	proof authority.VerifiedOwnerAction,
	client *paypalClient,
) (context.Context, error) {
	owner, err := paypalOperationProofOwnerSessionFromContext(ctx)
	if err != nil || q == nil || client == nil || client.testOnlyProviderTransport ||
		client.baseURL != paypalSandboxBaseURL || client.credentialProvider == nil ||
		owner.session.OwnerID() != prepared.ownerID || client.credentialOwnerID != prepared.ownerID ||
		client.credentialFingerprintValue() != prepared.plan.credentialFingerprint ||
		!proof.Matches(prepared.action) || !isSHA256Hex(proof.CredentialSHA256()) {
		return nil, ErrPayPalOperationProofConsent
	}
	actionSHA, err := prepared.action.DigestSHA256()
	if err != nil || proof.ActionSHA256() != actionSHA || proof.ChallengeID() == "" {
		return nil, ErrPayPalOperationProofConsent
	}
	deadline := time.Now().UTC().Add(paypalOperationProofWriteCapabilityLifetime)
	if prepared.plan.ExpiresAt.Before(deadline) {
		deadline = prepared.plan.ExpiresAt
	}
	if proof.ExpiresAt().Before(deadline) {
		deadline = proof.ExpiresAt()
	}
	if owner.session.ExpiresAt().Before(deadline) {
		deadline = owner.session.ExpiresAt()
	}
	if !time.Now().Before(deadline) {
		return nil, ErrPayPalOperationProofExpired
	}
	capability := &paypalOperationProofWriteCapability{
		ownerID: owner.session.OwnerID(), ownerSessionID: owner.session.SessionID(),
		ownerSessionExpiresAt: owner.session.ExpiresAt(), ownerSessionValidator: owner.validator,
		peerPID: owner.peer.PID, packageFamily: owner.peer.PackageFamily,
		credentialFingerprint: prepared.plan.credentialFingerprint,
		operationID:           prepared.plan.OperationID, invoiceNumber: prepared.plan.InvoiceNumber,
		payloadSHA256: prepared.plan.PayloadSHA256, ownerActionSHA256: actionSHA,
		ownerChallengeID: proof.ChallengeID(), ownerCredentialSHA256: proof.CredentialSHA256(),
		proofExpiresAt: proof.ExpiresAt(), expiresAt: deadline, build: prepared.build,
	}
	capability.validateEvidence = func(checkContext context.Context) error {
		current, err := q.preflightOperationProof(checkContext)
		if err != nil || !current.readiness.Ready || !operationProofPreflightMatches(prepared, current) {
			return ErrPayPalQualificationEvidenceBlocked
		}
		return nil
	}
	return context.WithValue(ctx, paypalOperationProofWriteCapabilityContextKey{}, capability), nil
}

func paypalOperationProofWriteCapabilityFromContext(ctx context.Context) (*paypalOperationProofWriteCapability, bool) {
	if ctx == nil {
		return nil, false
	}
	capability, ok := ctx.Value(paypalOperationProofWriteCapabilityContextKey{}).(*paypalOperationProofWriteCapability)
	return capability, ok && capability != nil
}

func (capability *paypalOperationProofWriteCapability) validateContext(ctx context.Context, client *paypalClient) error {
	if capability == nil || ctx == nil || ctx.Err() != nil || client == nil {
		return ErrPayPalLocalIsolationNotQualified
	}
	peer, ok := verifiedtransport.PackagedBrokerPipeClientFromContext(ctx)
	now := time.Now().UTC()
	if !ok || peer.PID == 0 || peer.PID != capability.peerPID || peer.PackageFamily != capability.packageFamily ||
		client.credentialOwnerID != capability.ownerID || client.credentialFingerprintValue() != capability.credentialFingerprint ||
		!now.Before(capability.expiresAt) || !now.Before(capability.proofExpiresAt) ||
		!now.Before(capability.ownerSessionExpiresAt) || capability.ownerSessionValidator == nil ||
		capability.ownerSessionValidator.ValidateOwnerSession(ctx, capability.ownerID, capability.ownerSessionID) != nil {
		return ErrPayPalLocalIsolationNotQualified
	}
	if capability.validateEvidence == nil || capability.validateEvidence(ctx) != nil {
		return ErrPayPalQualificationEvidenceBlocked
	}
	if capability.build.Commit == "" || !isSHA256Hex(capability.build.ExecutableSHA256) {
		return ErrPayPalQualificationEvidenceBlocked
	}
	return nil
}

func (capability *paypalOperationProofWriteCapability) allowRequest(
	ctx context.Context,
	client *paypalClient,
	method string,
	path string,
) error {
	if err := capability.validateContext(ctx, client); err != nil {
		return err
	}
	capability.mu.Lock()
	defer capability.mu.Unlock()
	switch {
	case method == http.MethodPost && path == paypalTokenPath:
		return nil
	case method == http.MethodPost && path == paypalInvoicesPath && !capability.createPostUsed:
		return nil
	case method == http.MethodGet && capability.createPostUsed && capability.readbackInvoiceID != "" &&
		path == paypalInvoicesPath+"/"+capability.readbackInvoiceID && !capability.readbackGetUsed:
		return client.requireProtectedReadCapability(ctx, PayPalProtectedInvoiceRead, capability.readbackInvoiceID)
	default:
		return ErrPayPalOperationNotAllowed
	}
}

func (capability *paypalOperationProofWriteCapability) bindReadback(
	ctx context.Context,
	client *paypalClient,
	readContext context.Context,
	invoiceID string,
) error {
	if capability == nil || !providerIDPattern.MatchString(invoiceID) || readContext == nil ||
		!operationProofReadCapabilityMatches(ctx, readContext, invoiceID, client) {
		return ErrPayPalReadCapabilityUnavailable
	}
	if err := capability.validateContext(ctx, client); err != nil {
		return err
	}
	capability.mu.Lock()
	defer capability.mu.Unlock()
	if !capability.createPostUsed || capability.readbackInvoiceID != "" || capability.readbackGetUsed {
		return ErrPayPalOperationNotAllowed
	}
	capability.readbackInvoiceID = invoiceID
	return nil
}

func withPayPalOperationProofReadbackCapability(
	writeContext context.Context,
	readContext context.Context,
	client *paypalClient,
	invoiceID string,
) (context.Context, error) {
	capability, ok := paypalOperationProofWriteCapabilityFromContext(writeContext)
	if !ok {
		return readContext, nil
	}
	if err := capability.bindReadback(writeContext, client, readContext, invoiceID); err != nil {
		return nil, err
	}
	return context.WithValue(readContext, paypalOperationProofWriteCapabilityContextKey{}, capability), nil
}

func (capability *paypalOperationProofWriteCapability) consumeOAuthPost(
	ctx context.Context,
	client *paypalClient,
	request *http.Request,
) error {
	if capability == nil || request == nil || request.Method != http.MethodPost || request.URL == nil ||
		request.URL.Path != paypalTokenPath || request.URL.RawQuery != "" || request.URL.Fragment != "" ||
		request.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || request.Header.Get("Authorization") == "" {
		return ErrPayPalOperationNotAllowed
	}
	if err := capability.validateContext(ctx, client); err != nil {
		return err
	}
	capability.mu.Lock()
	defer capability.mu.Unlock()
	if capability.tokenPostUsed || capability.createPostUsed {
		return ErrPayPalOperationNotAllowed
	}
	capability.tokenPostUsed = true
	return nil
}

func (capability *paypalOperationProofWriteCapability) consumeCreatePost(
	ctx context.Context,
	client *paypalClient,
	request *http.Request,
	body []byte,
	requestID string,
) error {
	if capability == nil || request == nil || request.Method != http.MethodPost || request.URL == nil ||
		request.URL.Path != paypalInvoicesPath || request.URL.RawQuery != "" || request.URL.Fragment != "" ||
		requestID != capability.operationID || len(body) == 0 {
		return ErrPayPalOperationNotAllowed
	}
	digest := sha256.Sum256(body)
	if hex.EncodeToString(digest[:]) != capability.payloadSHA256 {
		return ErrPayPalOperationNotAllowed
	}
	if err := capability.validateContext(ctx, client); err != nil {
		return err
	}
	capability.mu.Lock()
	defer capability.mu.Unlock()
	if capability.createPostUsed {
		return ErrPayPalOperationNotAllowed
	}
	capability.createPostUsed = true
	return nil
}

func (capability *paypalOperationProofWriteCapability) consumeReadbackGet(
	ctx context.Context,
	client *paypalClient,
	request *http.Request,
) error {
	if capability == nil || request == nil || request.Method != http.MethodGet || request.URL == nil ||
		request.URL.RawQuery != "" || request.URL.Fragment != "" ||
		!strings.HasPrefix(request.URL.Path, paypalInvoicesPath+"/") {
		return ErrPayPalOperationNotAllowed
	}
	invoiceID := strings.TrimPrefix(request.URL.Path, paypalInvoicesPath+"/")
	if !providerIDPattern.MatchString(invoiceID) {
		return ErrPayPalOperationNotAllowed
	}
	if err := capability.validateContext(ctx, client); err != nil {
		return err
	}
	if err := client.requireProtectedReadCapability(ctx, PayPalProtectedInvoiceRead, invoiceID); err != nil {
		return err
	}
	capability.mu.Lock()
	defer capability.mu.Unlock()
	if !capability.createPostUsed || capability.readbackInvoiceID != invoiceID || capability.readbackGetUsed {
		return ErrPayPalOperationNotAllowed
	}
	capability.readbackGetUsed = true
	return nil
}

func authorizePayPalOperationProofOAuthPost(ctx context.Context, client *paypalClient, request *http.Request) error {
	capability, ok := paypalOperationProofWriteCapabilityFromContext(ctx)
	if !ok {
		return nil
	}
	return capability.consumeOAuthPost(ctx, client, request)
}

func authorizePayPalOperationProofCreatePost(
	ctx context.Context,
	client *paypalClient,
	request *http.Request,
	body []byte,
	requestID string,
) error {
	capability, ok := paypalOperationProofWriteCapabilityFromContext(ctx)
	if !ok || request == nil || request.Method != http.MethodPost || request.URL == nil || request.URL.Path != paypalInvoicesPath {
		return nil
	}
	return capability.consumeCreatePost(ctx, client, request, body, requestID)
}

func authorizePayPalOperationProofReadbackGet(ctx context.Context, client *paypalClient, request *http.Request) error {
	capability, ok := paypalOperationProofWriteCapabilityFromContext(ctx)
	if !ok || request == nil || request.Method != http.MethodGet || request.URL == nil ||
		!strings.HasPrefix(request.URL.Path, paypalInvoicesPath+"/") {
		return nil
	}
	return capability.consumeReadbackGet(ctx, client, request)
}
