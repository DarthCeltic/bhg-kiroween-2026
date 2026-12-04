package ownerauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	_ "modernc.org/sqlite"
)

const (
	maxCeremonyLifetime = 5 * time.Minute
	maxAssertionBytes   = 64 << 10
	maxCredentials      = 4
)

var (
	ErrUnavailable                     = errors.New("owner verification is unavailable")
	ErrEnrollmentClosed                = errors.New("owner credential enrollment is closed")
	ErrEnrollmentRejected              = errors.New("owner credential enrollment was rejected")
	ErrCredentialNotEnrolled           = errors.New("owner credential is not enrolled")
	ErrOwnerActionRejected             = errors.New("owner action verification was rejected")
	ErrOwnerSessionRejected            = errors.New("owner session is invalid, expired, or revoked")
	ErrOwnerSessionCapacity            = errors.New("owner session capacity is full")
	ErrOwnerCredentialCapacity         = errors.New("owner credential capacity is full")
	ErrSyntheticActionAlreadyCompleted = errors.New("protected synthetic action is already complete")
)

// Status reports only whether this service has an owner credential. It never
// returns credential identifiers, user handles, or public-key material.
type Status struct {
	Enrolled bool   `json:"enrolled"`
	RPID     string `json:"rp_id"`
	Origin   string `json:"origin"`
}

// RegistrationOptions is the first-owner bootstrap ceremony. Enrollment is
// allowed only while no credential is present and requires WebAuthn UV.
type RegistrationOptions struct {
	CeremonyID string                       `json:"ceremony_id"`
	Options    *protocol.CredentialCreation `json:"options"`
	ExpiresAt  time.Time                    `json:"expires_at"`
}

// ActionOptions binds WebAuthn user verification to the exact server-built
// action. The caller must show Action before presenting Options to the user.
type ActionOptions struct {
	CeremonyID   string                        `json:"ceremony_id"`
	Action       authority.OwnerAction         `json:"action"`
	ActionSHA256 string                        `json:"action_sha256"`
	Options      *protocol.CredentialAssertion `json:"options"`
	Payload      json.RawMessage               `json:"payload,omitempty"`
	Evidence     json.RawMessage               `json:"evidence,omitempty"`
	ExpiresAt    time.Time                     `json:"expires_at"`
}

// CredentialRecoveryOptions binds a fresh WebAuthn assertion to revoking the
// exact currently enrolled credential set so the owner can enroll again.
// Fingerprints are hashes of credential IDs; public keys and raw IDs stay in
// the service-owned store.
type CredentialRecoveryOptions struct {
	CeremonyID             string                        `json:"ceremony_id"`
	Action                 authority.OwnerAction         `json:"action"`
	CredentialCount        int                           `json:"credential_count"`
	CredentialFingerprints []string                      `json:"credential_fingerprints"`
	ActionSHA256           string                        `json:"action_sha256"`
	Options                *protocol.CredentialAssertion `json:"options"`
	ExpiresAt              time.Time                     `json:"expires_at"`
}

// CredentialRecoveryResult reports that the old credential set was revoked
// and the existing first-enrollment route is available again.
type CredentialRecoveryResult struct {
	RecoveryID             string    `json:"recovery_id"`
	RevokedCredentialCount int       `json:"revoked_credential_count"`
	ReEnrollmentAvailable  bool      `json:"reenrollment_available"`
	RecordedAt             time.Time `json:"recorded_at"`
}

// SyntheticActionRecord is the one fixed synthetic mutation exposed while
// general protected APIs remain locked. It contains no imported or personal
// data and is stored only under the service-owned LocalService root.
type SyntheticActionRecord struct {
	Action       authority.OwnerAction            `json:"action"`
	Payload      json.RawMessage                  `json:"payload"`
	Evidence     json.RawMessage                  `json:"evidence"`
	Verification authority.VerifiedActionEvidence `json:"verification"`
	RecordedAt   time.Time                        `json:"recorded_at"`
}

const (
	protectedSyntheticActionID      = "bhg.synthetic.first-protected.v1"
	protectedSyntheticOperation     = "synthetic.protected_workflow.record"
	protectedSyntheticPolicy        = "bhg.owner_verified_synthetic.v1"
	protectedSyntheticAccount       = "bhg-local:protected-synthetic-state"
	protectedSyntheticPayload       = "{\"kind\":\"protected-synthetic-workflow\",\"schema_version\":1,\"value\":\"owner-verified\"}"
	protectedSyntheticEvidence      = "{\"fixture\":\"built-in-synthetic\",\"source\":\"BHG\",\"value\":\"sample-only\"}"
	ownerCredentialRecoveryID       = "bhg.owner.credential-recovery.v1"
	ownerCredentialRecoveryOp       = "owner.credentials.revoke_all_for_reenrollment"
	ownerCredentialRecoveryAcct     = "bhg-local:owner-authentication-store"
	ownerCredentialRecoveryPolicy   = "bhg.owner.credential-recovery.v1"
	ownerCredentialRecoveryEvidence = "{\"kind\":\"owner-credential-recovery\",\"purpose\":\"revoke-all-for-reenrollment\",\"schema_version\":1}"
)

type pendingRegistration struct {
	options *protocol.CredentialCreation
	session *webauthn.SessionData
	expires time.Time
}

type pendingAction struct {
	action  authority.OwnerAction
	session *webauthn.SessionData
	expires time.Time
}

// Manager owns the service-side WebAuthn credential records and short-lived
// ceremonies. The database path must be inside the ACL-protected service root.
type Manager struct {
	mu                  sync.Mutex
	verificationMu      sync.Mutex
	db                  *sql.DB
	webAuthn            *webauthn.WebAuthn
	challengeStore      *authority.OwnerChallengeStore
	userID              []byte
	rpID                string
	origin              string
	registration        *pendingRegistration
	registrationIDValue string
	actionSessions      map[string]pendingAction
	ownerSessions       map[string]ownerSessionState
	closed              bool
}

// Open creates or loads the owner credential database. It refuses symlinked
// database paths and does not create the parent directory; callers must pass a
// pre-provisioned, service-owned storage root.
func Open(path, rpID, origin string) (*Manager, error) {
	path = filepath.Clean(path)
	if path == "." || !filepath.IsAbs(path) || rpID == "" || origin == "" {
		return nil, ErrUnavailable
	}
	parent, err := os.Lstat(filepath.Dir(path))
	if err != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("owner credential parent is not a real directory: %w", ErrUnavailable)
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("owner credential database must not be a symlink: %w", ErrUnavailable)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect owner credential database: %w", ErrUnavailable)
	}

	rp, err := webauthn.New(&webauthn.Config{
		RPDisplayName: "BHG",
		RPID:          rpID,
		RPOrigins:     []string{origin},
	})
	if err != nil {
		return nil, fmt.Errorf("configure BHG WebAuthn relying party: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open BHG owner credential database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	closeDB := func() { _ = db.Close() }
	for _, pragma := range []string{
		"PRAGMA busy_timeout=5000",
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=FULL",
		"PRAGMA foreign_keys=ON",
	} {
		if _, err := db.Exec(pragma); err != nil {
			closeDB()
			return nil, fmt.Errorf("configure BHG owner credential database: %w", err)
		}
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS owner_authentication_user (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		user_id BLOB NOT NULL UNIQUE CHECK (length(user_id) = 32)
	)`); err != nil {
		closeDB()
		return nil, fmt.Errorf("create owner authentication user table: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS owner_webauthn_credentials (
		credential_id BLOB PRIMARY KEY CHECK (length(credential_id) > 0),
		user_id BLOB NOT NULL,
		credential_json BLOB NOT NULL,
		created_at_utc TEXT NOT NULL,
		updated_at_utc TEXT NOT NULL,
		FOREIGN KEY (user_id) REFERENCES owner_authentication_user(user_id)
	)`); err != nil {
		closeDB()
		return nil, fmt.Errorf("create owner WebAuthn credential table: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS protected_synthetic_action (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		action_id TEXT NOT NULL UNIQUE,
		action_json TEXT NOT NULL,
		payload_json TEXT NOT NULL,
		evidence_json TEXT NOT NULL,
		action_sha256 TEXT NOT NULL,
		challenge_id TEXT NOT NULL UNIQUE,
		credential_sha256 TEXT NOT NULL,
		verified_at_utc TEXT NOT NULL,
		verification_expires_at_utc TEXT NOT NULL,
		recorded_at_utc TEXT NOT NULL
	)`); err != nil {
		closeDB()
		return nil, fmt.Errorf("create protected synthetic action table: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS protected_synthetic_passport_item (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		record_version INTEGER NOT NULL CHECK (record_version = 1),
		item_id TEXT NOT NULL UNIQUE,
		item_json TEXT NOT NULL,
		action_json TEXT NOT NULL,
		action_sha256 TEXT NOT NULL,
		challenge_id TEXT NOT NULL UNIQUE,
		credential_sha256 TEXT NOT NULL,
		verified_at_utc TEXT NOT NULL,
		verification_expires_at_utc TEXT NOT NULL,
		saved_at_utc TEXT NOT NULL
	)`); err != nil {
		closeDB()
		return nil, fmt.Errorf("create protected synthetic Passport item table: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS owner_credential_recovery_events (
		recovery_id TEXT PRIMARY KEY,
		credential_set_sha256 TEXT NOT NULL,
		revoked_credential_count INTEGER NOT NULL CHECK (revoked_credential_count > 0),
		challenge_id TEXT NOT NULL UNIQUE,
		credential_sha256 TEXT NOT NULL,
		verified_action_sha256 TEXT NOT NULL,
		verified_at_utc TEXT NOT NULL,
		recorded_at_utc TEXT NOT NULL
	)`); err != nil {
		closeDB()
		return nil, fmt.Errorf("create owner credential recovery event table: %w", err)
	}
	if err := createModelQualificationTables(db); err != nil {
		closeDB()
		return nil, err
	}
	for _, trigger := range []string{
		`CREATE TRIGGER IF NOT EXISTS protected_synthetic_action_no_update BEFORE UPDATE ON protected_synthetic_action BEGIN SELECT RAISE(ABORT, 'protected synthetic action is append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS protected_synthetic_action_no_delete BEFORE DELETE ON protected_synthetic_action BEGIN SELECT RAISE(ABORT, 'protected synthetic action is append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS protected_synthetic_passport_item_no_update BEFORE UPDATE ON protected_synthetic_passport_item BEGIN SELECT RAISE(ABORT, 'protected synthetic Passport item is append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS protected_synthetic_passport_item_no_delete BEFORE DELETE ON protected_synthetic_passport_item BEGIN SELECT RAISE(ABORT, 'protected synthetic Passport item is append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS owner_credential_recovery_no_update BEFORE UPDATE ON owner_credential_recovery_events BEGIN SELECT RAISE(ABORT, 'credential recovery events are append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS owner_credential_recovery_no_delete BEFORE DELETE ON owner_credential_recovery_events BEGIN SELECT RAISE(ABORT, 'credential recovery events are append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS model_oracle_adoption_events_no_update BEFORE UPDATE ON model_oracle_adoption_events BEGIN SELECT RAISE(ABORT, 'model oracle adoption events are append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS model_oracle_adoption_events_no_delete BEFORE DELETE ON model_oracle_adoption_events BEGIN SELECT RAISE(ABORT, 'model oracle adoption events are append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS model_qualification_events_no_update BEFORE UPDATE ON model_qualification_events BEGIN SELECT RAISE(ABORT, 'model qualification events are append-only'); END`,
		`CREATE TRIGGER IF NOT EXISTS model_qualification_events_no_delete BEFORE DELETE ON model_qualification_events BEGIN SELECT RAISE(ABORT, 'model qualification events are append-only'); END`,
	} {
		if _, err := db.Exec(trigger); err != nil {
			closeDB()
			return nil, fmt.Errorf("protect synthetic action record: %w", err)
		}
	}
	if err := ensureUserID(db); err != nil {
		closeDB()
		return nil, err
	}
	var userID []byte
	if err := db.QueryRow("SELECT user_id FROM owner_authentication_user WHERE singleton=1").Scan(&userID); err != nil || len(userID) != 32 {
		closeDB()
		return nil, fmt.Errorf("load BHG owner authentication handle: %w", ErrUnavailable)
	}
	return &Manager{
		db: db, webAuthn: rp, challengeStore: authority.NewOwnerChallengeStore(),
		userID: append([]byte(nil), userID...), rpID: rpID, origin: origin,
		actionSessions: make(map[string]pendingAction), ownerSessions: make(map[string]ownerSessionState),
	}, nil
}

func ensureUserID(db *sql.DB) error {
	var existing []byte
	err := db.QueryRow("SELECT user_id FROM owner_authentication_user WHERE singleton=1").Scan(&existing)
	if err == nil {
		if len(existing) != 32 {
			return fmt.Errorf("stored BHG owner handle is malformed: %w", ErrUnavailable)
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read BHG owner authentication handle: %w", err)
	}
	userID := make([]byte, 32)
	if _, err := rand.Read(userID); err != nil {
		return fmt.Errorf("create BHG owner authentication handle: %w", err)
	}
	if _, err := db.Exec("INSERT INTO owner_authentication_user(singleton, user_id) VALUES (1, ?)", userID); err != nil {
		return fmt.Errorf("persist BHG owner authentication handle: %w", err)
	}
	return nil
}

func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	m.registration = nil
	m.actionSessions = make(map[string]pendingAction)
	m.ownerSessions = make(map[string]ownerSessionState)
	if m.db == nil {
		return nil
	}
	return m.db.Close()
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	if m == nil || ctx == nil {
		return Status{}, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return Status{}, ErrUnavailable
	}
	var enrolled bool
	if err := m.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM owner_webauthn_credentials)").Scan(&enrolled); err != nil {
		return Status{}, fmt.Errorf("read BHG owner credential status: %w", ErrUnavailable)
	}
	return Status{Enrolled: enrolled, RPID: m.rpID, Origin: m.origin}, nil
}

func (m *Manager) BeginRegistration(ctx context.Context) (RegistrationOptions, error) {
	if m == nil || ctx == nil {
		return RegistrationOptions{}, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return RegistrationOptions{}, ErrUnavailable
	}
	if m.registration != nil && time.Now().Before(m.registration.expires) {
		return RegistrationOptions{
			CeremonyID: m.registrationIDValue, Options: m.registration.options,
			ExpiresAt: m.registration.expires,
		}, nil
	}
	m.registration = nil
	m.registrationIDValue = ""
	var count int
	if err := m.db.QueryRowContext(ctx, "SELECT count(*) FROM owner_webauthn_credentials").Scan(&count); err != nil {
		return RegistrationOptions{}, fmt.Errorf("check owner enrollment state: %w", ErrUnavailable)
	}
	if count != 0 {
		return RegistrationOptions{}, ErrEnrollmentClosed
	}
	user, err := m.loadUserLocked(ctx)
	if err != nil {
		return RegistrationOptions{}, err
	}
	creation, session, err := m.webAuthn.BeginRegistration(user,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			UserVerification: protocol.VerificationRequired,
		}),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation),
	)
	if err != nil {
		return RegistrationOptions{}, fmt.Errorf("begin BHG owner credential enrollment: %w", ErrEnrollmentRejected)
	}
	ceremonyID, err := randomCeremonyID()
	if err != nil {
		return RegistrationOptions{}, err
	}
	expires := time.Now().Add(maxCeremonyLifetime)
	m.registrationIDValue = ceremonyID
	m.registration = &pendingRegistration{options: creation, session: session, expires: expires}
	return RegistrationOptions{CeremonyID: ceremonyID, Options: creation, ExpiresAt: expires}, nil
}

func (m *Manager) FinishRegistration(ctx context.Context, ceremonyID string, response []byte) (Status, error) {
	if m == nil || ctx == nil || len(response) == 0 || len(response) > maxAssertionBytes {
		return Status{}, ErrEnrollmentRejected
	}
	m.mu.Lock()
	pending := m.registration
	if m.closed || pending == nil || ceremonyID == "" || ceremonyID != m.registrationIDValue || !time.Now().Before(pending.expires) {
		m.registration = nil
		m.registrationIDValue = ""
		m.mu.Unlock()
		return Status{}, ErrEnrollmentRejected
	}
	// Consume the enrollment before parsing or cryptographic verification. A
	// failed response must start a fresh ceremony.
	m.registration = nil
	m.registrationIDValue = ""
	user, err := m.loadUserLocked(ctx)
	m.mu.Unlock()
	if err != nil {
		return Status{}, err
	}
	request, err := webAuthnRequest(ctx, response, m.origin, "/api/v1/owner-verification/enrollment/complete")
	if err != nil {
		return Status{}, ErrEnrollmentRejected
	}
	credential, err := m.webAuthn.FinishRegistration(user, *pending.session, request)
	if err != nil || credential == nil || len(credential.ID) == 0 {
		return Status{}, ErrEnrollmentRejected
	}
	if err := m.insertFirstCredential(ctx, credential, user.id); err != nil {
		return Status{}, err
	}
	return Status{Enrolled: true, RPID: m.rpID, Origin: m.origin}, nil
}

// BeginOwnerAction starts a UV-required assertion for a server-created exact
// action. The action fields and challenge are retained server-side.
func (m *Manager) BeginOwnerAction(ctx context.Context, action authority.OwnerAction) (ActionOptions, error) {
	if m == nil || ctx == nil {
		return ActionOptions{}, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ActionOptions{}, ErrUnavailable
	}
	for id, pending := range m.actionSessions {
		if !time.Now().Before(pending.expires) {
			delete(m.actionSessions, id)
		}
	}
	user, err := m.loadUserLocked(ctx)
	if err != nil {
		return ActionOptions{}, err
	}
	if len(user.credentials) == 0 {
		return ActionOptions{}, ErrCredentialNotEnrolled
	}
	return m.beginOwnerActionLocked(ctx, action, user)
}

// beginOwnerActionLocked is called with m.mu held and a non-empty service-side
// credential set. It binds the WebAuthn challenge to the exact action.
func (m *Manager) beginOwnerActionLocked(ctx context.Context, action authority.OwnerAction, user ownerUser) (ActionOptions, error) {
	challenge, err := m.challengeStore.Issue(action, 2*time.Minute)
	if err != nil {
		return ActionOptions{}, ErrOwnerActionRejected
	}
	challengeBytes, err := base64.RawURLEncoding.DecodeString(challenge.Challenge)
	if err != nil || len(challengeBytes) != 32 {
		return ActionOptions{}, ErrOwnerActionRejected
	}
	assertion, session, err := m.webAuthn.BeginLogin(user,
		webauthn.WithChallenge(challengeBytes),
		webauthn.WithLoginOrigin(m.origin),
		webauthn.WithUserVerification(protocol.VerificationRequired),
	)
	if err != nil {
		return ActionOptions{}, ErrOwnerActionRejected
	}
	m.actionSessions[challenge.ID] = pendingAction{
		action: action, session: session, expires: challenge.ExpiresAt,
	}
	return ActionOptions{
		CeremonyID: challenge.ID, Action: action, ActionSHA256: challenge.ActionSHA256,
		Options: assertion, ExpiresAt: challenge.ExpiresAt,
	}, nil
}

// BeginCredentialRecovery creates a fresh, UV-required assertion for the exact
// currently enrolled credential set. It never opens a reset path when no
// credential is enrolled or when the service-owned credential state is bad.
func (m *Manager) BeginCredentialRecovery(ctx context.Context) (CredentialRecoveryOptions, error) {
	if m == nil || ctx == nil {
		return CredentialRecoveryOptions{}, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		return CredentialRecoveryOptions{}, ErrUnavailable
	}
	for id, pending := range m.actionSessions {
		if !time.Now().Before(pending.expires) {
			delete(m.actionSessions, id)
		}
	}
	user, err := m.loadUserLocked(ctx)
	if err != nil {
		return CredentialRecoveryOptions{}, err
	}
	if len(user.credentials) == 0 {
		return CredentialRecoveryOptions{}, ErrCredentialNotEnrolled
	}
	fingerprints := credentialFingerprints(user.credentials)
	action := ownerCredentialRecoveryAction(fingerprints)
	options, err := m.beginOwnerActionLocked(ctx, action, user)
	if err != nil {
		return CredentialRecoveryOptions{}, err
	}
	return CredentialRecoveryOptions{
		CeremonyID: options.CeremonyID, Action: options.Action, CredentialCount: len(fingerprints),
		CredentialFingerprints: fingerprints, ActionSHA256: options.ActionSHA256,
		Options: options.Options, ExpiresAt: options.ExpiresAt,
	}, nil
}

// VerifyOwnerAction consumes the WebAuthn assertion and returns an
// unforgeable authority proof only after exact-action, RP, origin, signature,
// credential, expiry, and user-verification checks pass.
func (m *Manager) VerifyOwnerAction(ctx context.Context, ceremonyID string, action authority.OwnerAction, assertion []byte) (authority.VerifiedOwnerAction, error) {
	if m == nil || ctx == nil || len(assertion) == 0 || len(assertion) > maxAssertionBytes {
		return authority.VerifiedOwnerAction{}, ErrOwnerActionRejected
	}
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()
	return m.verifyOwnerAction(ctx, ceremonyID, action, assertion)
}

// CompleteOwnerActionWithCommit consumes a fresh assertion and holds the
// credential-recovery serialization lock through the caller's durable commit.
// The callback must persist the proof with the exact protected action.
func (m *Manager) CompleteOwnerActionWithCommit(
	ctx context.Context,
	ceremonyID string,
	action authority.OwnerAction,
	assertion []byte,
	commit func(authority.VerifiedOwnerAction) error,
) (authority.VerifiedOwnerAction, error) {
	if m == nil || ctx == nil || ceremonyID == "" || len(assertion) == 0 || len(assertion) > maxAssertionBytes || commit == nil {
		return authority.VerifiedOwnerAction{}, ErrOwnerActionRejected
	}
	if err := ctx.Err(); err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()
	proof, err := m.verifyOwnerAction(ctx, ceremonyID, action, assertion)
	if err != nil || !proof.Matches(action) || proof.ChallengeID() != ceremonyID || !time.Now().Before(proof.ExpiresAt()) {
		return authority.VerifiedOwnerAction{}, ErrOwnerActionRejected
	}
	if err := commit(proof); err != nil {
		return authority.VerifiedOwnerAction{}, err
	}
	return proof, nil
}

// CancelOwnerAction invalidates one pending challenge only when it belongs to
// the exact server-created action. Cancellation never changes credentials or
// an approval already recorded.
func (m *Manager) CancelOwnerAction(ctx context.Context, ceremonyID string, action authority.OwnerAction) error {
	if m == nil || ctx == nil || ceremonyID == "" {
		return ErrOwnerActionRejected
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		return ErrUnavailable
	}
	if pending, ok := m.actionSessions[ceremonyID]; ok && pending.action != action {
		return ErrOwnerActionRejected
	}
	if err := m.challengeStore.Cancel(ceremonyID, action); err != nil {
		return ErrOwnerActionRejected
	}
	delete(m.actionSessions, ceremonyID)
	return nil
}

// verifyOwnerAction is called with verificationMu held. Keeping the helper
// separate lets a protected mutation hold the verification lock through its
// durable commit so credential revocation cannot race a previously verified
// but not-yet-recorded action.
func (m *Manager) verifyOwnerAction(ctx context.Context, ceremonyID string, action authority.OwnerAction, assertion []byte) (authority.VerifiedOwnerAction, error) {
	if m == nil || ctx == nil || len(assertion) == 0 || len(assertion) > maxAssertionBytes {
		return authority.VerifiedOwnerAction{}, ErrOwnerActionRejected
	}
	m.mu.Lock()
	if m.closed || m.db == nil {
		m.mu.Unlock()
		return authority.VerifiedOwnerAction{}, ErrUnavailable
	}
	m.mu.Unlock()
	proof, err := m.challengeStore.VerifyAndConsume(ctx, ceremonyID, action, assertion, assertionVerifier{manager: m, ceremonyID: ceremonyID})
	m.mu.Lock()
	delete(m.actionSessions, ceremonyID)
	m.mu.Unlock()
	if err != nil || !proof.Matches(action) {
		return authority.VerifiedOwnerAction{}, ErrOwnerActionRejected
	}
	return proof, nil
}

// BeginProtectedSyntheticAction creates the sole action currently permitted
// through the owner-verification bootstrap. The action and evidence are fixed
// in the service; callers cannot supply their own payload or provider target.
func (m *Manager) BeginProtectedSyntheticAction(ctx context.Context) (ActionOptions, error) {
	options, err := m.BeginOwnerAction(ctx, protectedSyntheticOwnerAction())
	if err != nil {
		return ActionOptions{}, err
	}
	options.Payload = json.RawMessage(protectedSyntheticPayload)
	options.Evidence = json.RawMessage(protectedSyntheticEvidence)
	return options, nil
}

// CompleteProtectedSyntheticAction verifies a fresh WebAuthn assertion for
// the fixed action and persists one immutable record. A retry after success is
// rejected and never creates another row.
func (m *Manager) CompleteProtectedSyntheticAction(ctx context.Context, ceremonyID string, assertion []byte) (SyntheticActionRecord, error) {
	if m == nil || ctx == nil || len(assertion) == 0 || len(assertion) > maxAssertionBytes {
		return SyntheticActionRecord{}, ErrOwnerActionRejected
	}
	action := protectedSyntheticOwnerAction()
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()
	proof, err := m.verifyOwnerAction(ctx, ceremonyID, action, assertion)
	if err != nil {
		return SyntheticActionRecord{}, err
	}
	return m.recordProtectedSyntheticAction(ctx, action, proof)
}

// CompleteCredentialRecovery verifies the currently enrolled credential and
// then revokes that exact credential set. The fresh assertion is mandatory;
// if the authenticator is lost or unavailable, this method does not reset the
// service-owned credential store.
func (m *Manager) CompleteCredentialRecovery(ctx context.Context, ceremonyID string, assertion []byte) (CredentialRecoveryResult, error) {
	if m == nil || ctx == nil || ceremonyID == "" || len(assertion) == 0 || len(assertion) > maxAssertionBytes {
		return CredentialRecoveryResult{}, ErrOwnerActionRejected
	}
	if err := ctx.Err(); err != nil {
		return CredentialRecoveryResult{}, err
	}
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()

	m.mu.Lock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		m.mu.Unlock()
		return CredentialRecoveryResult{}, ErrUnavailable
	}
	pending, ok := m.actionSessions[ceremonyID]
	if !ok || pending.action.ActionID != ownerCredentialRecoveryID {
		m.mu.Unlock()
		return CredentialRecoveryResult{}, ErrOwnerActionRejected
	}
	user, err := m.loadUserLocked(ctx)
	if err != nil {
		m.mu.Unlock()
		return CredentialRecoveryResult{}, err
	}
	if len(user.credentials) == 0 {
		m.mu.Unlock()
		return CredentialRecoveryResult{}, ErrCredentialNotEnrolled
	}
	credentials := credentialFingerprints(user.credentials)
	action := ownerCredentialRecoveryAction(credentials)
	if pending.action != action {
		m.mu.Unlock()
		return CredentialRecoveryResult{}, ErrOwnerActionRejected
	}
	m.mu.Unlock()

	proof, err := m.verifyOwnerAction(ctx, ceremonyID, action, assertion)
	if err != nil {
		return CredentialRecoveryResult{}, err
	}
	return m.revokeCredentialSetWithProof(ctx, ceremonyID, action, proof)
}

// revokeCredentialSetWithProof applies a previously verified recovery action.
// It holds m.mu for the snapshot recheck and transaction; callers serialize it
// with verificationMu so a concurrent action cannot commit across revocation.
func (m *Manager) revokeCredentialSetWithProof(ctx context.Context, ceremonyID string, action authority.OwnerAction, proof authority.VerifiedOwnerAction) (CredentialRecoveryResult, error) {
	if m == nil || ctx == nil || !proof.Matches(action) || proof.ChallengeID() != ceremonyID || !time.Now().Before(proof.ExpiresAt()) {
		return CredentialRecoveryResult{}, ErrOwnerActionRejected
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		return CredentialRecoveryResult{}, ErrUnavailable
	}
	user, err := m.loadUserLocked(ctx)
	if err != nil {
		return CredentialRecoveryResult{}, err
	}
	if len(user.credentials) == 0 || ownerCredentialRecoveryAction(credentialFingerprints(user.credentials)) != action {
		return CredentialRecoveryResult{}, ErrOwnerActionRejected
	}
	for id, pending := range m.actionSessions {
		if err := m.challengeStore.Cancel(id, pending.action); err != nil {
			return CredentialRecoveryResult{}, fmt.Errorf("invalidate pending owner action before credential revocation: %w", ErrUnavailable)
		}
		delete(m.actionSessions, id)
	}
	recoveryID, err := randomCeremonyID()
	if err != nil {
		return CredentialRecoveryResult{}, err
	}
	recordedAt := time.Now().UTC()
	transaction, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return CredentialRecoveryResult{}, fmt.Errorf("begin BHG owner credential recovery: %w", ErrUnavailable)
	}
	defer func() { _ = transaction.Rollback() }()
	_, err = transaction.ExecContext(ctx, `INSERT INTO owner_credential_recovery_events
		(recovery_id, credential_set_sha256, revoked_credential_count, challenge_id, credential_sha256,
		verified_action_sha256, verified_at_utc, recorded_at_utc) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		recoveryID, action.PayloadSHA256, len(user.credentials), ceremonyID, proof.CredentialSHA256(),
		proof.ActionSHA256(), proof.VerifiedAt().UTC().Format(time.RFC3339Nano), recordedAt.Format(time.RFC3339Nano))
	if err != nil {
		return CredentialRecoveryResult{}, fmt.Errorf("record BHG owner credential recovery: %w", ErrUnavailable)
	}
	result, err := transaction.ExecContext(ctx, "DELETE FROM owner_webauthn_credentials WHERE user_id=?", m.userID)
	if err != nil {
		return CredentialRecoveryResult{}, fmt.Errorf("revoke BHG owner credentials: %w", ErrUnavailable)
	}
	revoked, err := result.RowsAffected()
	if err != nil || revoked != int64(len(user.credentials)) {
		return CredentialRecoveryResult{}, fmt.Errorf("BHG owner credential set changed during recovery: %w", ErrUnavailable)
	}
	if err := transaction.Commit(); err != nil {
		return CredentialRecoveryResult{}, fmt.Errorf("commit BHG owner credential recovery: %w", ErrUnavailable)
	}
	m.registration = nil
	m.registrationIDValue = ""
	m.ownerSessions = make(map[string]ownerSessionState)
	return CredentialRecoveryResult{
		RecoveryID: recoveryID, RevokedCredentialCount: int(revoked),
		ReEnrollmentAvailable: true, RecordedAt: recordedAt,
	}, nil
}

// CancelProtectedSyntheticAction invalidates the service-issued challenge for
// the one fixed bootstrap action. Cancellation is idempotent for a recently
// issued challenge that has already expired, been consumed, or been canceled.
// It does not alter credentials or a previously recorded action.
func (m *Manager) CancelProtectedSyntheticAction(ctx context.Context, ceremonyID string) error {
	if m == nil || ctx == nil || ceremonyID == "" {
		return ErrOwnerActionRejected
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		return ErrUnavailable
	}
	if err := m.challengeStore.Cancel(ceremonyID, protectedSyntheticOwnerAction()); err != nil {
		return ErrOwnerActionRejected
	}
	delete(m.actionSessions, ceremonyID)
	return nil
}

// CancelCredentialRecovery invalidates the service-issued challenge for the
// exact currently enrolled credential set. It does not change credentials or
// the protected synthetic action record.
func (m *Manager) CancelCredentialRecovery(ctx context.Context, ceremonyID string) error {
	if m == nil || ctx == nil || ceremonyID == "" {
		return ErrOwnerActionRejected
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.verificationMu.Lock()
	defer m.verificationMu.Unlock()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil || m.challengeStore == nil {
		return ErrUnavailable
	}
	user, err := m.loadUserLocked(ctx)
	if err != nil {
		return err
	}
	if len(user.credentials) == 0 {
		return ErrCredentialNotEnrolled
	}
	action := ownerCredentialRecoveryAction(credentialFingerprints(user.credentials))
	if pending, ok := m.actionSessions[ceremonyID]; ok && pending.action != action {
		return ErrOwnerActionRejected
	}
	if err := m.challengeStore.Cancel(ceremonyID, action); err != nil {
		return ErrOwnerActionRejected
	}
	delete(m.actionSessions, ceremonyID)
	return nil
}

// ProtectedSyntheticAction returns the fixed synthetic record, if one exists.
func (m *Manager) ProtectedSyntheticAction(ctx context.Context) (SyntheticActionRecord, bool, error) {
	if m == nil || ctx == nil {
		return SyntheticActionRecord{}, false, ErrUnavailable
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return SyntheticActionRecord{}, false, ErrUnavailable
	}
	var actionJSON, payload, evidence, actionSHA, challengeID, credentialSHA string
	var verifiedAt, expiresAt, recordedAt string
	err := m.db.QueryRowContext(ctx, `SELECT action_json, payload_json, evidence_json, action_sha256, challenge_id,
		credential_sha256, verified_at_utc, verification_expires_at_utc, recorded_at_utc
		FROM protected_synthetic_action WHERE singleton=1`).Scan(&actionJSON, &payload, &evidence, &actionSHA,
		&challengeID, &credentialSHA, &verifiedAt, &expiresAt, &recordedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SyntheticActionRecord{}, false, nil
	}
	if err != nil {
		return SyntheticActionRecord{}, false, fmt.Errorf("read protected synthetic action: %w", ErrUnavailable)
	}
	var action authority.OwnerAction
	if err := json.Unmarshal([]byte(actionJSON), &action); err != nil || action != protectedSyntheticOwnerAction() {
		return SyntheticActionRecord{}, false, fmt.Errorf("protected synthetic action failed integrity validation: %w", ErrUnavailable)
	}
	if !validSyntheticJSON(payload, protectedSyntheticPayload) || !validSyntheticJSON(evidence, protectedSyntheticEvidence) {
		return SyntheticActionRecord{}, false, fmt.Errorf("protected synthetic action payload failed integrity validation: %w", ErrUnavailable)
	}
	if actionSHA == "" || challengeID == "" || !isDigest(credentialSHA) {
		return SyntheticActionRecord{}, false, fmt.Errorf("protected synthetic action evidence is malformed: %w", ErrUnavailable)
	}
	var verification authority.VerifiedActionEvidence
	verification.ActionSHA256 = actionSHA
	verification.ChallengeID = challengeID
	verification.CredentialSHA256 = credentialSHA
	if verification.VerifiedAt, err = time.Parse(time.RFC3339Nano, verifiedAt); err != nil {
		return SyntheticActionRecord{}, false, fmt.Errorf("parse protected synthetic verification time: %w", ErrUnavailable)
	}
	if verification.ExpiresAt, err = time.Parse(time.RFC3339Nano, expiresAt); err != nil {
		return SyntheticActionRecord{}, false, fmt.Errorf("parse protected synthetic expiry time: %w", ErrUnavailable)
	}
	recorded, err := time.Parse(time.RFC3339Nano, recordedAt)
	if err != nil {
		return SyntheticActionRecord{}, false, fmt.Errorf("parse protected synthetic record time: %w", ErrUnavailable)
	}
	return SyntheticActionRecord{
		Action: action, Payload: json.RawMessage(payload), Evidence: json.RawMessage(evidence),
		Verification: verification, RecordedAt: recorded.UTC(),
	}, true, nil
}

func (m *Manager) recordProtectedSyntheticAction(ctx context.Context, action authority.OwnerAction, proof authority.VerifiedOwnerAction) (SyntheticActionRecord, error) {
	if m == nil || ctx == nil || action != protectedSyntheticOwnerAction() || !proof.Matches(action) || !time.Now().Before(proof.ExpiresAt()) {
		return SyntheticActionRecord{}, ErrOwnerActionRejected
	}
	evidence := proof.Evidence()
	if evidence.ActionSHA256 == "" || evidence.ChallengeID == "" || !isDigest(evidence.CredentialSHA256) || evidence.VerifiedAt.IsZero() || evidence.ExpiresAt.IsZero() {
		return SyntheticActionRecord{}, ErrOwnerActionRejected
	}
	encodedAction, err := json.Marshal(action)
	if err != nil {
		return SyntheticActionRecord{}, ErrOwnerActionRejected
	}
	recordedAt := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return SyntheticActionRecord{}, ErrUnavailable
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return SyntheticActionRecord{}, fmt.Errorf("begin protected synthetic action: %w", ErrUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM protected_synthetic_action").Scan(&count); err != nil {
		return SyntheticActionRecord{}, fmt.Errorf("check protected synthetic action state: %w", ErrUnavailable)
	}
	if count != 0 {
		return SyntheticActionRecord{}, ErrSyntheticActionAlreadyCompleted
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO protected_synthetic_action
		(singleton, action_id, action_json, payload_json, evidence_json, action_sha256, challenge_id,
		credential_sha256, verified_at_utc, verification_expires_at_utc, recorded_at_utc)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, action.ActionID, string(encodedAction), protectedSyntheticPayload,
		protectedSyntheticEvidence, evidence.ActionSHA256, evidence.ChallengeID, evidence.CredentialSHA256,
		evidence.VerifiedAt.UTC().Format(time.RFC3339Nano), evidence.ExpiresAt.UTC().Format(time.RFC3339Nano),
		recordedAt.Format(time.RFC3339Nano))
	if err != nil {
		return SyntheticActionRecord{}, fmt.Errorf("persist protected synthetic action: %w", ErrUnavailable)
	}
	if err := tx.Commit(); err != nil {
		return SyntheticActionRecord{}, fmt.Errorf("commit protected synthetic action: %w", ErrUnavailable)
	}
	return SyntheticActionRecord{Action: action, Payload: json.RawMessage(protectedSyntheticPayload),
		Evidence: json.RawMessage(protectedSyntheticEvidence), Verification: evidence, RecordedAt: recordedAt}, nil
}

func protectedSyntheticOwnerAction() authority.OwnerAction {
	payloadDigest := sha256.Sum256([]byte(protectedSyntheticPayload))
	evidenceDigest := sha256.Sum256([]byte(protectedSyntheticEvidence))
	return authority.OwnerAction{
		ActionID: protectedSyntheticActionID, Operation: protectedSyntheticOperation,
		AccountIdentity: protectedSyntheticAccount, PayloadSHA256: hex.EncodeToString(payloadDigest[:]),
		EvidenceSHA256: hex.EncodeToString(evidenceDigest[:]), PolicyID: protectedSyntheticPolicy, PolicyVersion: 1,
	}
}

func credentialFingerprints(credentials []webauthn.Credential) []string {
	fingerprints := make([]string, 0, len(credentials))
	for _, credential := range credentials {
		digest := sha256.Sum256(credential.ID)
		fingerprints = append(fingerprints, hex.EncodeToString(digest[:]))
	}
	sort.Strings(fingerprints)
	return fingerprints
}

func ownerCredentialRecoveryAction(fingerprints []string) authority.OwnerAction {
	payload, _ := json.Marshal(struct {
		SchemaVersion          int      `json:"schema_version"`
		CredentialFingerprints []string `json:"credential_fingerprints"`
	}{SchemaVersion: 1, CredentialFingerprints: append([]string(nil), fingerprints...)})
	payloadDigest := sha256.Sum256(payload)
	evidenceDigest := sha256.Sum256([]byte(ownerCredentialRecoveryEvidence))
	return authority.OwnerAction{
		ActionID: ownerCredentialRecoveryID, Operation: ownerCredentialRecoveryOp,
		AccountIdentity: ownerCredentialRecoveryAcct, PayloadSHA256: hex.EncodeToString(payloadDigest[:]),
		EvidenceSHA256: hex.EncodeToString(evidenceDigest[:]), PolicyID: ownerCredentialRecoveryPolicy, PolicyVersion: 1,
	}
}

func validSyntheticJSON(value, expected string) bool {
	var decoded map[string]any
	return json.Unmarshal([]byte(value), &decoded) == nil && value == expected
}

func isDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(decoded) == value
}

func (m *Manager) loadUserLocked(ctx context.Context) (ownerUser, error) {
	rows, err := m.db.QueryContext(ctx, "SELECT credential_json FROM owner_webauthn_credentials WHERE user_id=? ORDER BY created_at_utc", m.userID)
	if err != nil {
		return ownerUser{}, fmt.Errorf("load BHG owner credentials: %w", ErrUnavailable)
	}
	defer rows.Close()
	credentials := make([]webauthn.Credential, 0, maxCredentials)
	for rows.Next() {
		if len(credentials) == maxCredentials {
			return ownerUser{}, ErrOwnerCredentialCapacity
		}
		var encoded []byte
		if err := rows.Scan(&encoded); err != nil {
			return ownerUser{}, fmt.Errorf("read BHG owner credential: %w", ErrUnavailable)
		}
		var credential webauthn.Credential
		if err := json.Unmarshal(encoded, &credential); err != nil || len(credential.ID) == 0 || len(credential.PublicKey) == 0 {
			return ownerUser{}, fmt.Errorf("stored BHG owner credential failed integrity parsing: %w", ErrUnavailable)
		}
		credentials = append(credentials, credential)
	}
	if err := rows.Err(); err != nil {
		return ownerUser{}, fmt.Errorf("iterate BHG owner credentials: %w", ErrUnavailable)
	}
	return ownerUser{id: append([]byte(nil), m.userID...), credentials: credentials}, nil
}

func (m *Manager) insertFirstCredential(ctx context.Context, credential *webauthn.Credential, userID []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ErrUnavailable
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return ErrEnrollmentRejected
	}
	transaction, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin BHG owner credential transaction: %w", ErrUnavailable)
	}
	defer func() { _ = transaction.Rollback() }()
	var count int
	if err := transaction.QueryRowContext(ctx, "SELECT count(*) FROM owner_webauthn_credentials").Scan(&count); err != nil || count != 0 {
		return ErrEnrollmentClosed
	}
	createdAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := transaction.ExecContext(ctx, `INSERT INTO owner_webauthn_credentials
		(credential_id, user_id, credential_json, created_at_utc, updated_at_utc) VALUES (?, ?, ?, ?, ?)`,
		credential.ID, userID, encoded, createdAt, createdAt); err != nil {
		return fmt.Errorf("persist first BHG owner credential: %w", ErrEnrollmentClosed)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit BHG owner credential: %w", ErrUnavailable)
	}
	return nil
}

func (m *Manager) updateCredential(ctx context.Context, credential *webauthn.Credential) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.db == nil {
		return ErrUnavailable
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return ErrOwnerActionRejected
	}
	result, err := m.db.ExecContext(ctx, `UPDATE owner_webauthn_credentials
		SET credential_json=?, updated_at_utc=? WHERE credential_id=?`,
		encoded, time.Now().UTC().Format(time.RFC3339Nano), credential.ID)
	if err != nil {
		return fmt.Errorf("persist updated BHG authenticator counter: %w", ErrUnavailable)
	}
	updated, err := result.RowsAffected()
	if err != nil || updated != 1 {
		return ErrOwnerActionRejected
	}
	return nil
}

type assertionVerifier struct {
	manager    *Manager
	ceremonyID string
}

func (v assertionVerifier) VerifyOwnerAssertion(ctx context.Context, challenge string, assertion []byte) ([]byte, error) {
	m := v.manager
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrUnavailable
	}
	pending, ok := m.actionSessions[v.ceremonyID]
	delete(m.actionSessions, v.ceremonyID)
	if !ok || pending.action.PolicyID == "" || pending.session == nil || pending.session.Challenge != challenge || !time.Now().Before(pending.expires) {
		m.mu.Unlock()
		return nil, ErrOwnerActionRejected
	}
	user, err := m.loadUserLocked(ctx)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	request, err := webAuthnRequest(ctx, assertion, m.origin, "/api/v1/owner-verification/action/complete")
	if err != nil {
		return nil, ErrOwnerActionRejected
	}
	credential, err := m.webAuthn.FinishLogin(user, *pending.session, request)
	if err != nil || credential == nil || len(credential.ID) == 0 {
		return nil, ErrOwnerActionRejected
	}
	if err := m.updateCredential(ctx, credential); err != nil {
		return nil, err
	}
	return append([]byte(nil), credential.ID...), nil
}

func webAuthnRequest(ctx context.Context, body []byte, origin, path string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", origin)
	return request, nil
}

func randomCeremonyID() (string, error) {
	var value [24]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("create owner ceremony identifier: %w", ErrUnavailable)
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

type ownerUser struct {
	id          []byte
	credentials []webauthn.Credential
}

func (u ownerUser) WebAuthnID() []byte        { return append([]byte(nil), u.id...) }
func (ownerUser) WebAuthnName() string        { return "BHG owner" }
func (ownerUser) WebAuthnDisplayName() string { return "BHG owner" }
func (u ownerUser) WebAuthnCredentials() []webauthn.Credential {
	return append([]webauthn.Credential(nil), u.credentials...)
}
