package authority

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrOwnerChallengeRejected = errors.New("owner verification challenge was rejected")
	ErrOwnerChallengeCapacity = errors.New("owner verification challenge capacity is full")
)

const (
	maxOwnerChallengeLifetime   = 5 * time.Minute
	maxPendingOwnerChallenges   = 64
	maxKnownOwnerChallenges     = 256
	knownOwnerChallengeLifetime = 10 * time.Minute
	maxOwnerAssertionBytes      = 64 * 1024
)

// OwnerAction is the exact operation that an OS-backed authenticator must
// authorize. Digests bind the challenge to canonical payload, evidence, and
// policy snapshots; they do not prove that any snapshot is correct.
type OwnerAction struct {
	ActionID        string `json:"action_id"`
	Operation       string `json:"operation"`
	AccountIdentity string `json:"account_identity"`
	PayloadSHA256   string `json:"payload_sha256"`
	EvidenceSHA256  string `json:"evidence_sha256"`
	PolicyID        string `json:"policy_id"`
	PolicyVersion   int    `json:"policy_version"`
}

// DigestSHA256 returns the canonical digest used to bind a fresh owner
// challenge to this exact action.
func (a OwnerAction) DigestSHA256() (string, error) {
	return ownerActionDigest(a)
}

// OwnerChallenge contains the action record that the qualified broker UI must
// display. It is not a trusted display surface by itself. The authenticator
// challenge is single-use and expires no later than five minutes after issue.
type OwnerChallenge struct {
	ID           string      `json:"id"`
	Challenge    string      `json:"challenge"`
	Action       OwnerAction `json:"action"`
	ActionSHA256 string      `json:"action_sha256"`
	ExpiresAt    time.Time   `json:"expires_at"`
}

// OwnerAssertionVerifier must validate the authenticator response for the
// supplied WebAuthn challenge, including the registered credential, expected
// RP/origin, signature, and user-verification flag. It must return an error
// unless user verification succeeded. This interface is not itself an OS
// authenticator or a trusted-display implementation.
type OwnerAssertionVerifier interface {
	VerifyOwnerAssertion(context.Context, string, []byte) ([]byte, error)
}

// VerifiedOwnerAction is minted only after an assertion has been verified.
// Its fields are private so callers can pass the proof to an authority owner
// without constructing one from unverified browser or model input. A
// downstream authority must persist and atomically consume its use with the
// protected action; copying this in-memory value is not one-use enforcement.
type VerifiedOwnerAction struct {
	actionSHA256     string
	challengeID      string
	credentialSHA256 string
	verifiedAt       time.Time
	expiresAt        time.Time
}

func (p VerifiedOwnerAction) ActionSHA256() string     { return p.actionSHA256 }
func (p VerifiedOwnerAction) ChallengeID() string      { return p.challengeID }
func (p VerifiedOwnerAction) CredentialSHA256() string { return p.credentialSHA256 }
func (p VerifiedOwnerAction) VerifiedAt() time.Time    { return p.verifiedAt }
func (p VerifiedOwnerAction) ExpiresAt() time.Time     { return p.expiresAt }

// Matches reports whether this proof is bound to the exact action value.
func (p VerifiedOwnerAction) Matches(action OwnerAction) bool {
	digest, err := ownerActionDigest(action)
	return err == nil && digest == p.actionSHA256 && p.challengeID != "" && isSHA256Hex(p.credentialSHA256)
}

// Evidence returns the non-secret proof metadata that may be retained with an
// append-only action event. The credential identifier itself is never exposed.
func (p VerifiedOwnerAction) Evidence() VerifiedActionEvidence {
	return VerifiedActionEvidence{
		ActionSHA256: p.actionSHA256, ChallengeID: p.challengeID,
		CredentialSHA256: p.credentialSHA256, VerifiedAt: p.verifiedAt.UTC(), ExpiresAt: p.expiresAt.UTC(),
	}
}

// VerifiedActionEvidence is a redacted reference to a consumed verification.
// It is evidence metadata, not a transferable authenticator or durable proof.
type VerifiedActionEvidence struct {
	ActionSHA256     string    `json:"action_sha256"`
	ChallengeID      string    `json:"challenge_id"`
	CredentialSHA256 string    `json:"credential_sha256"`
	VerifiedAt       time.Time `json:"verified_at"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// OwnerChallengeStore keeps short-lived challenge state in process memory.
// Production use requires the store to live only inside the qualified broker;
// it is not durable and does not resist another process with access to this
// process's memory.
type OwnerChallengeStore struct {
	mu      sync.Mutex
	now     func() time.Time
	pending map[string]ownerChallengeRecord
	known   map[string]knownOwnerChallenge
}

type knownOwnerChallenge struct {
	actionSHA string
	retainTo  time.Time
}

type ownerChallengeRecord struct {
	challenge string
	actionSHA string
	expiresAt time.Time
	deadline  time.Time
	state     ownerChallengeState
}

type ownerChallengeState uint8

const (
	ownerChallengePending ownerChallengeState = iota
	ownerChallengeVerifying
)

func NewOwnerChallengeStore() *OwnerChallengeStore {
	return &OwnerChallengeStore{
		now: time.Now, pending: make(map[string]ownerChallengeRecord), known: make(map[string]knownOwnerChallenge),
	}
}

// Issue creates a challenge bound to the exact action and lifetime. The
// lifetime must be positive and no longer than five minutes.
func (s *OwnerChallengeStore) Issue(action OwnerAction, lifetime time.Duration) (OwnerChallenge, error) {
	if s == nil {
		return OwnerChallenge{}, ErrOwnerChallengeRejected
	}
	actionSHA, err := ownerActionDigest(action)
	if err != nil {
		return OwnerChallenge{}, fmt.Errorf("validate owner action: %w", err)
	}
	if lifetime <= 0 || lifetime > maxOwnerChallengeLifetime {
		return OwnerChallenge{}, ErrOwnerChallengeRejected
	}
	issuedAt := s.currentTime()
	// Keep time.Now's monotonic component for expiry checks; ExpiresAt is the
	// separate UTC timestamp serialized into the authenticator challenge.
	deadline := issuedAt.Add(lifetime)
	expiresAt := deadline.UTC()
	var idBytes [16]byte
	var nonce [32]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return OwnerChallenge{}, fmt.Errorf("create owner challenge id: %w", err)
	}
	if _, err := rand.Read(nonce[:]); err != nil {
		return OwnerChallenge{}, fmt.Errorf("create owner challenge nonce: %w", err)
	}
	id := hex.EncodeToString(idBytes[:])
	// Keep the WebAuthn challenge itself a direct CSPRNG output. The action
	// binding is held in this server-side record and checked again at finish.
	challenge := base64.RawURLEncoding.EncodeToString(nonce[:])

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime()
	if !now.Before(deadline) {
		return OwnerChallenge{}, ErrOwnerChallengeRejected
	}
	s.pruneExpiredLocked(now)
	if len(s.pending) >= maxPendingOwnerChallenges {
		return OwnerChallenge{}, ErrOwnerChallengeCapacity
	}
	if s.pending == nil {
		s.pending = make(map[string]ownerChallengeRecord)
	}
	if s.known == nil {
		s.known = make(map[string]knownOwnerChallenge)
	}
	if len(s.known) >= maxKnownOwnerChallenges {
		oldestID := ""
		var oldestExpiry time.Time
		for candidateID, candidate := range s.known {
			if _, active := s.pending[candidateID]; active {
				continue
			}
			if oldestID == "" || candidate.retainTo.Before(oldestExpiry) ||
				(candidate.retainTo.Equal(oldestExpiry) && candidateID < oldestID) {
				oldestID = candidateID
				oldestExpiry = candidate.retainTo
			}
		}
		if oldestID == "" {
			return OwnerChallenge{}, ErrOwnerChallengeCapacity
		}
		delete(s.known, oldestID)
	}
	if _, exists := s.pending[id]; exists {
		return OwnerChallenge{}, ErrOwnerChallengeRejected
	}
	s.pending[id] = ownerChallengeRecord{
		challenge: challenge,
		actionSHA: actionSHA,
		expiresAt: expiresAt,
		deadline:  deadline,
		state:     ownerChallengePending,
	}
	s.known[id] = knownOwnerChallenge{actionSHA: actionSHA, retainTo: issuedAt.Add(knownOwnerChallengeLifetime)}
	return OwnerChallenge{
		ID:           id,
		Challenge:    challenge,
		Action:       action,
		ActionSHA256: actionSHA,
		ExpiresAt:    expiresAt,
	}, nil
}

// Cancel consumes a pending challenge for the exact action. Repeating the
// cancellation is a no-op for a recently issued challenge that was already
// canceled, expired, or consumed. It never changes credentials or action data.
func (s *OwnerChallengeStore) Cancel(challengeID string, action OwnerAction) error {
	if s == nil || challengeID == "" {
		return ErrOwnerChallengeRejected
	}
	actionSHA, err := ownerActionDigest(action)
	if err != nil {
		return ErrOwnerChallengeRejected
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.currentTime()
	s.pruneExpiredLocked(now)
	known, ok := s.known[challengeID]
	if !ok || known.actionSHA != actionSHA {
		return ErrOwnerChallengeRejected
	}
	if pending, ok := s.pending[challengeID]; ok {
		if pending.state != ownerChallengePending || pending.actionSHA != actionSHA {
			return ErrOwnerChallengeRejected
		}
		delete(s.pending, challengeID)
	}
	return nil
}

// VerifyAndConsume verifies one assertion for the exact action originally
// issued. A mismatched action, expired challenge, failed assertion, or
// cancelled verification invalidates the challenge. Concurrent reuse is
// rejected while the original verification is in progress. Callers must
// create a fresh challenge after a failed attempt.
func (s *OwnerChallengeStore) VerifyAndConsume(ctx context.Context, challengeID string, action OwnerAction, assertion []byte, verifier OwnerAssertionVerifier) (VerifiedOwnerAction, error) {
	if s == nil || ctx == nil || verifier == nil || len(assertion) == 0 || len(assertion) > maxOwnerAssertionBytes {
		return VerifiedOwnerAction{}, ErrOwnerChallengeRejected
	}
	if err := ctx.Err(); err != nil {
		return VerifiedOwnerAction{}, err
	}
	actionSHA, err := ownerActionDigest(action)
	if err != nil {
		return VerifiedOwnerAction{}, ErrOwnerChallengeRejected
	}

	s.mu.Lock()
	record, ok := s.pending[challengeID]
	if !ok || record.state != ownerChallengePending {
		s.mu.Unlock()
		return VerifiedOwnerAction{}, ErrOwnerChallengeRejected
	}
	if !s.currentTime().Before(record.deadline) {
		delete(s.pending, challengeID)
		s.mu.Unlock()
		return VerifiedOwnerAction{}, ErrOwnerChallengeRejected
	}
	if actionSHA != record.actionSHA {
		delete(s.pending, challengeID)
		s.mu.Unlock()
		return VerifiedOwnerAction{}, ErrOwnerChallengeRejected
	}
	record.state = ownerChallengeVerifying
	s.pending[challengeID] = record
	s.mu.Unlock()

	credentialID, verifyErr := verifier.VerifyOwnerAssertion(ctx, record.challenge, append([]byte(nil), assertion...))
	verifiedAt := s.currentTime()

	s.mu.Lock()
	current, stillPresent := s.pending[challengeID]
	if !stillPresent || current.state != ownerChallengeVerifying {
		s.mu.Unlock()
		return VerifiedOwnerAction{}, ErrOwnerChallengeRejected
	}
	delete(s.pending, challengeID)
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return VerifiedOwnerAction{}, err
	}
	if verifyErr != nil || len(credentialID) == 0 || len(credentialID) > 4096 || !verifiedAt.Before(record.deadline) {
		return VerifiedOwnerAction{}, ErrOwnerChallengeRejected
	}
	credentialDigest := sha256.Sum256(credentialID)
	return VerifiedOwnerAction{
		actionSHA256:     record.actionSHA,
		challengeID:      challengeID,
		credentialSHA256: hex.EncodeToString(credentialDigest[:]),
		verifiedAt:       verifiedAt.UTC(),
		expiresAt:        record.expiresAt,
	}, nil
}

func (s *OwnerChallengeStore) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *OwnerChallengeStore) pruneExpiredLocked(now time.Time) {
	for id, record := range s.pending {
		if !now.Before(record.deadline) {
			delete(s.pending, id)
		}
	}
	for id, known := range s.known {
		if !now.Before(known.retainTo) {
			delete(s.known, id)
			delete(s.pending, id)
		}
	}
}

func ownerActionDigest(action OwnerAction) (string, error) {
	fields := []string{action.ActionID, action.Operation, action.AccountIdentity, action.PolicyID}
	for _, field := range fields {
		if strings.TrimSpace(field) == "" || field != strings.TrimSpace(field) || len(field) > 256 || !utf8.ValidString(field) || hasControlCharacter(field) {
			return "", errors.New("required action identity is invalid")
		}
	}
	if action.PolicyVersion < 1 || !isSHA256Hex(action.PayloadSHA256) || !isSHA256Hex(action.EvidenceSHA256) {
		return "", errors.New("action requires a positive policy version and SHA-256 payload and evidence digests")
	}
	encoded, err := json.Marshal(action)
	if err != nil {
		return "", fmt.Errorf("encode canonical owner action: %w", err)
	}
	material := append([]byte("BHG-OWNER-ACTION-V1\n"), encoded...)
	digest := sha256.Sum256(material)
	return hex.EncodeToString(digest[:]), nil
}

func hasControlCharacter(value string) bool {
	for _, char := range value {
		if unicode.IsControl(char) {
			return true
		}
	}
	return false
}

func isSHA256Hex(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}
