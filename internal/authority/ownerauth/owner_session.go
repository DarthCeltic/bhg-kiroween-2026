package ownerauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const (
	ownerSessionLifetime = 10 * time.Minute
	ownerSessionIDBytes  = 32
	maxOwnerSessions     = 64

	ownerSessionActionID  = "bhg.owner-session.local-workbench.v1"
	ownerSessionOperation = "owner.session.establish_local_workbench"
	ownerSessionAccount   = "bhg-local:workbench-owner-session"
	ownerSessionPolicy    = "bhg.owner_session.local_workbench.v1"
	ownerSessionPayload   = `{"kind":"owner-session","purpose":"establish-local-workbench-owner-session","schema_version":1,"session_lifetime_seconds":600}`
	ownerSessionEvidence  = `{"kind":"local-owner-session","purpose":"local-workbench-owner-session","schema_version":1}`
)

// OwnerSession is a short-lived service-owned identity session. Its bearer
// identifier is intentionally omitted from JSON so an API response cannot
// accidentally expose it. Callers that need to bind a local flow can obtain
// the opaque values with the accessors below.
//
// This value is not an approval for a protected action. Sensitive operations
// must still obtain and consume their own exact-action WebAuthn proof.
type OwnerSession struct {
	ownerID   string
	sessionID string
	issuedAt  time.Time
	expiresAt time.Time
}

// OwnerID returns the opaque identity derived by the service from its
// persisted owner handle. It is not selected by the caller.
func (s OwnerSession) OwnerID() string { return s.ownerID }

// SessionID returns the in-memory bearer identifier. Treat it as a secret and
// do not persist or log it.
func (s OwnerSession) SessionID() string { return s.sessionID }

// String redacts the bearer identifier if a caller formats the value while
// logging or debugging.
func (OwnerSession) String() string { return "OwnerSession{session_id:[redacted]}" }

// IssuedAt returns the UTC issue time of this session.
func (s OwnerSession) IssuedAt() time.Time { return s.issuedAt }

// ExpiresAt returns the UTC expiry time of this session.
func (s OwnerSession) ExpiresAt() time.Time { return s.expiresAt }

type ownerSessionState struct {
	ownerID   string
	issuedAt  time.Time
	expiresAt time.Time
}

// BeginOwnerSession creates a fresh WebAuthn assertion ceremony for the fixed
// local workbench owner-session action. It does not authorize any external
// operation or replace an exact-action approval.
func (m *Manager) BeginOwnerSession(ctx context.Context) (ActionOptions, error) {
	if m == nil || ctx == nil {
		return ActionOptions{}, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return ActionOptions{}, err
	}
	options, err := m.BeginOwnerAction(ctx, ownerSessionEstablishmentAction())
	if err != nil {
		return ActionOptions{}, err
	}
	options.Payload = json.RawMessage(ownerSessionPayload)
	options.Evidence = json.RawMessage(ownerSessionEvidence)
	return options, nil
}

// CompleteOwnerSession consumes the fresh assertion for the fixed owner
// session establishment action and creates an in-process session. Sessions
// are never written to the owner database and are invalidated on Manager.Close
// or process restart.
func (m *Manager) CompleteOwnerSession(ctx context.Context, ceremonyID string, assertion []byte) (OwnerSession, error) {
	if m == nil || ctx == nil || ceremonyID == "" || len(assertion) == 0 || len(assertion) > maxAssertionBytes {
		return OwnerSession{}, ErrOwnerSessionRejected
	}
	if err := ctx.Err(); err != nil {
		return OwnerSession{}, err
	}

	action := ownerSessionEstablishmentAction()
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()
	proof, err := m.verifyOwnerAction(ctx, ceremonyID, action, assertion)
	if err != nil || !proof.Matches(action) || proof.ChallengeID() != ceremonyID || !time.Now().Before(proof.ExpiresAt()) {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return OwnerSession{}, ctxErr
		}
		return OwnerSession{}, ErrOwnerSessionRejected
	}
	if err := ctx.Err(); err != nil {
		return OwnerSession{}, err
	}

	var randomID [ownerSessionIDBytes]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		return OwnerSession{}, fmt.Errorf("create in-memory owner session: %w", ErrUnavailable)
	}
	sessionID := base64.RawURLEncoding.EncodeToString(randomID[:])
	now := time.Now().UTC()
	session := OwnerSession{
		ownerID: ownerIDForHandle(m.userID), sessionID: sessionID,
		issuedAt: now, expiresAt: now.Add(ownerSessionLifetime),
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return OwnerSession{}, ErrUnavailable
	}
	for id, state := range m.ownerSessions {
		if !now.Before(state.expiresAt) {
			delete(m.ownerSessions, id)
		}
	}
	if len(m.ownerSessions) >= maxOwnerSessions {
		return OwnerSession{}, ErrOwnerSessionCapacity
	}
	if _, exists := m.ownerSessions[sessionID]; exists {
		return OwnerSession{}, ErrUnavailable
	}
	m.ownerSessions[sessionID] = ownerSessionState{
		ownerID: session.ownerID, issuedAt: session.issuedAt, expiresAt: session.expiresAt,
	}
	return session, nil
}

// ResolveOwnerSession returns the live session identified by its bearer token.
// Owner identity and timestamps come only from manager-owned memory; callers
// do not supply an owner ID. The returned session remains opaque to JSON and
// formatted logging.
func (m *Manager) ResolveOwnerSession(ctx context.Context, sessionID string) (OwnerSession, error) {
	if m == nil || ctx == nil {
		return OwnerSession{}, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return OwnerSession{}, err
	}
	if !validOwnerSessionID(sessionID) {
		return OwnerSession{}, ErrOwnerSessionRejected
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return OwnerSession{}, ErrUnavailable
	}
	return m.resolveOwnerSessionLocked(sessionID, time.Now().UTC())
}

// ValidateOwnerSession verifies that both opaque values identify the exact
// live in-process session and that its owner matches the current service-owned
// owner handle. The session is identity context only; it never yields an
// authority.VerifiedOwnerAction.
func (m *Manager) ValidateOwnerSession(ctx context.Context, ownerID, sessionID string) error {
	if m == nil || ctx == nil {
		return ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validOwnerSessionID(sessionID) {
		return ErrOwnerSessionRejected
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ErrUnavailable
	}
	session, err := m.resolveOwnerSessionLocked(sessionID, time.Now().UTC())
	if err != nil || ownerID != session.ownerID {
		return ErrOwnerSessionRejected
	}
	return nil
}

// WithValidOwnerSession holds the in-memory session lock over a bounded local
// commit. RevokeOwnerSession uses the same lock: revocation either wins before
// validation or follows the completed commit. The callback must not call back
// into Manager or perform provider I/O.
func (m *Manager) WithValidOwnerSession(ctx context.Context, ownerID, sessionID string, commit func() error) error {
	if m == nil || ctx == nil || commit == nil {
		return ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validOwnerSessionID(sessionID) {
		return ErrOwnerSessionRejected
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.closed || m.db == nil {
		return ErrUnavailable
	}
	session, err := m.resolveOwnerSessionLocked(sessionID, time.Now().UTC())
	if err != nil || ownerID != session.ownerID {
		return ErrOwnerSessionRejected
	}
	return commit()
}

// RevokeOwnerSession invalidates only the exact session for the service-derived
// owner. A caller cannot revoke another owner's session by guessing an ID.
func (m *Manager) RevokeOwnerSession(ctx context.Context, ownerID, sessionID string) error {
	if m == nil || ctx == nil {
		return ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validOwnerSessionID(sessionID) {
		return ErrOwnerSessionRejected
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ErrUnavailable
	}
	session, err := m.resolveOwnerSessionLocked(sessionID, time.Now().UTC())
	if err != nil || ownerID != session.ownerID {
		return ErrOwnerSessionRejected
	}
	delete(m.ownerSessions, sessionID)
	return nil
}

// resolveOwnerSessionLocked assumes m.mu is held.
func (m *Manager) resolveOwnerSessionLocked(sessionID string, now time.Time) (OwnerSession, error) {
	state, ok := m.ownerSessions[sessionID]
	if !ok || state.ownerID != ownerIDForHandle(m.userID) {
		return OwnerSession{}, ErrOwnerSessionRejected
	}
	if !now.Before(state.expiresAt) {
		delete(m.ownerSessions, sessionID)
		return OwnerSession{}, ErrOwnerSessionRejected
	}
	return OwnerSession{
		ownerID: state.ownerID, sessionID: sessionID,
		issuedAt: state.issuedAt, expiresAt: state.expiresAt,
	}, nil
}

func ownerSessionEstablishmentAction() authority.OwnerAction {
	payloadDigest := sha256.Sum256([]byte(ownerSessionPayload))
	evidenceDigest := sha256.Sum256([]byte(ownerSessionEvidence))
	return authority.OwnerAction{
		ActionID: ownerSessionActionID, Operation: ownerSessionOperation,
		AccountIdentity: ownerSessionAccount, PayloadSHA256: hex.EncodeToString(payloadDigest[:]),
		EvidenceSHA256: hex.EncodeToString(evidenceDigest[:]), PolicyID: ownerSessionPolicy, PolicyVersion: 1,
	}
}

func ownerIDForHandle(userID []byte) string {
	material := append([]byte("BHG-OWNER-SESSION-ID-V1\x00"), userID...)
	digest := sha256.Sum256(material)
	return "bhg-owner:" + hex.EncodeToString(digest[:])
}

func validOwnerSessionID(value string) bool {
	if len(value) != base64.RawURLEncoding.EncodedLen(ownerSessionIDBytes) {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(decoded) == ownerSessionIDBytes && base64.RawURLEncoding.EncodeToString(decoded) == value
}
