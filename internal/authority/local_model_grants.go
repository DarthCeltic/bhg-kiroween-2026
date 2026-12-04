package authority

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	LocalModelPurpose           = "propose_source_grounded_terms"
	WakeTriageModelPurpose      = "classify_untrusted_agent_event"
	DecisionClassifierPurpose   = "classify_agreement_commitment_change_review"
	TaskContextEgressPurpose    = "review_task_context_locally"
	AgentRuntimeProposalPurpose = "propose_untrusted_agent_runtime_observation"
	// LocalModelGrantLifetime bounds the interval between owner consent and use.
	LocalModelGrantLifetime = 5 * time.Minute
)

var (
	ErrGrantNotFound = errors.New("local model grant not found")
	ErrGrantInactive = errors.New("local model grant is no longer active")
)

type LocalModelGrant struct {
	ID           string     `json:"id"`
	SourceID     string     `json:"source_id"`
	SourceSHA256 string     `json:"source_sha256"`
	ModelName    string     `json:"model_name"`
	ModelDigest  string     `json:"model_digest"`
	Destination  string     `json:"destination,omitempty"`
	Purpose      string     `json:"purpose"`
	GrantedAt    time.Time  `json:"granted_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	ConsumedAt   *time.Time `json:"consumed_at,omitempty"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	Status       string     `json:"status"`
}

type LocalModelGrantStore struct {
	mu     sync.RWMutex
	grants map[string]LocalModelGrant
	order  []string
	now    func() time.Time
}

func NewLocalModelGrantStore() *LocalModelGrantStore {
	return NewLocalModelGrantStoreWithClock(time.Now)
}

// NewLocalModelGrantStoreWithClock creates a grant store using the supplied
// trusted clock. It supports deterministic expiry checks in API and authority
// tests without sleeping.
func NewLocalModelGrantStoreWithClock(now func() time.Time) *LocalModelGrantStore {
	if now == nil {
		now = time.Now
	}
	return &LocalModelGrantStore{grants: make(map[string]LocalModelGrant), now: now}
}

func (s *LocalModelGrantStore) Grant(sourceID, sourceDigest, modelName, modelDigest string) (LocalModelGrant, error) {
	return s.GrantForPurpose(sourceID, sourceDigest, modelName, modelDigest, LocalModelPurpose)
}

// GrantForPurpose records a session-only grant for one exact source/model pair
// and one explicitly supported purpose. Purpose is never inferred from caller
// supplied text.
func (s *LocalModelGrantStore) GrantForPurpose(sourceID, sourceDigest, modelName, modelDigest, purpose string) (LocalModelGrant, error) {
	return s.GrantForPurposeAtDestination(sourceID, sourceDigest, modelName, modelDigest, purpose, "")
}

// GrantForPurposeAtDestination binds the grant to one exact local inference
// destination. The returned grant expires after LocalModelGrantLifetime and
// can be consumed once.
func (s *LocalModelGrantStore) GrantForPurposeAtDestination(sourceID, sourceDigest, modelName, modelDigest, purpose, destination string) (LocalModelGrant, error) {
	if strings.TrimSpace(sourceID) == "" || !validDigest(sourceDigest) || strings.TrimSpace(modelName) == "" || !validDigest(modelDigest) {
		return LocalModelGrant{}, errors.New("source and local model identities are required")
	}
	if purpose != LocalModelPurpose && purpose != WakeTriageModelPurpose && purpose != DecisionClassifierPurpose &&
		purpose != TaskContextEgressPurpose && purpose != AgentRuntimeProposalPurpose {
		return LocalModelGrant{}, errors.New("local model purpose is not supported")
	}
	if strings.ContainsAny(destination, "\r\n") || (destination != "" && !validLocalModelDestination(destination)) {
		return LocalModelGrant{}, errors.New("local model destination is invalid")
	}
	grantID, err := randomGrantID()
	if err != nil {
		return LocalModelGrant{}, fmt.Errorf("create grant id: %w", err)
	}
	grantedAt := s.now().UTC()
	grant := LocalModelGrant{
		ID:           grantID,
		SourceID:     sourceID,
		SourceSHA256: strings.ToLower(sourceDigest),
		ModelName:    modelName,
		ModelDigest:  strings.ToLower(modelDigest),
		Destination:  strings.TrimSpace(destination),
		Purpose:      purpose,
		GrantedAt:    grantedAt,
		ExpiresAt:    grantedAt.Add(LocalModelGrantLifetime),
		Status:       "granted",
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.grants[grantID] = grant
	s.order = append(s.order, grantID)
	return grant, nil
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validLocalModelDestination(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.Opaque != "" ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != "" || parsed.Port() == "" {
		return false
	}
	address := net.ParseIP(parsed.Hostname())
	return address != nil && address.IsLoopback()
}

func (s *LocalModelGrantStore) Active(id string) (LocalModelGrant, bool) {
	if s == nil {
		return LocalModelGrant{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	grant, ok := s.grants[id]
	if !ok {
		return LocalModelGrant{}, false
	}
	s.expireGrantLocked(&grant, s.now())
	return grant, grant.Status == "granted" && grant.RevokedAt == nil
}

func (s *LocalModelGrantStore) Revoke(id string) (LocalModelGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	grant, ok := s.grants[id]
	if !ok {
		return LocalModelGrant{}, ErrGrantNotFound
	}
	s.expireGrantLocked(&grant, s.now())
	if grant.Status == "expired" {
		return grant, nil
	}
	if grant.RevokedAt == nil {
		revokedAt := s.now().UTC()
		grant.RevokedAt = &revokedAt
		grant.Status = "revoked"
		s.grants[id] = grant
	}
	return grant, nil
}

// ConsumeActive atomically marks one exact active grant as used. A context
// capture must not be replayed with the same owner consent after the first
// persistence attempt, even if the caller retries with a newer store revision.
func (s *LocalModelGrantStore) ConsumeActive(expected LocalModelGrant) error {
	if s == nil || strings.TrimSpace(expected.ID) == "" {
		return ErrGrantInactive
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	grant, ok := s.grants[expected.ID]
	if !ok {
		return ErrGrantNotFound
	}
	s.expireGrantLocked(&grant, s.now())
	if grant.Status != "granted" || grant.RevokedAt != nil ||
		grant.SourceID != expected.SourceID || grant.SourceSHA256 != expected.SourceSHA256 ||
		grant.ModelName != expected.ModelName || grant.ModelDigest != expected.ModelDigest ||
		grant.Destination != expected.Destination || grant.Purpose != expected.Purpose {
		s.grants[grant.ID] = grant
		return ErrGrantInactive
	}
	consumedAt := s.now().UTC()
	grant.ConsumedAt = &consumedAt
	grant.Status = "consumed"
	s.grants[grant.ID] = grant
	return nil
}

// CommitExpiredConsumptionAudit atomically records a redacted outcome for an
// exact consumed grant whose five-minute use deadline has passed. It never
// authorizes returning the model result; callers must withhold that result.
// The callback must be bounded local work and must not call back into this
// grant store.
func (s *LocalModelGrantStore) CommitExpiredConsumptionAudit(expected LocalModelGrant, commit func() error) error {
	if s == nil || strings.TrimSpace(expected.ID) == "" || commit == nil {
		return ErrGrantInactive
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	grant, ok := s.grants[expected.ID]
	if !ok {
		return ErrGrantNotFound
	}
	now := s.now()
	s.expireGrantLocked(&grant, now)
	if grant.Status != "consumed" || grant.ConsumedAt == nil || grant.RevokedAt != nil ||
		grant.ExpiresAt.IsZero() || now.Before(grant.ExpiresAt) ||
		grant.ID != expected.ID || grant.SourceID != expected.SourceID ||
		!strings.EqualFold(grant.SourceSHA256, expected.SourceSHA256) || grant.ModelName != expected.ModelName ||
		!strings.EqualFold(grant.ModelDigest, expected.ModelDigest) || grant.Destination != expected.Destination ||
		grant.Purpose != expected.Purpose || !grant.GrantedAt.Equal(expected.GrantedAt) || !grant.ExpiresAt.Equal(expected.ExpiresAt) {
		s.grants[grant.ID] = grant
		return ErrGrantInactive
	}
	return commit()
}

// CommitConsumed runs a local result-retention callback atomically with the
// final check that an exact one-use grant is consumed, unexpired, and has not
// been revoked. Revocation, expiry, and retention share the grant-store lock:
// if revocation or expiry wins first, commit is rejected; if commit wins
// first, a later revocation does not undo the already retained session result.
// The callback must be bounded local work and must not call back into this
// grant store.
func (s *LocalModelGrantStore) CommitConsumed(expected LocalModelGrant, commit func() error) error {
	if s == nil || strings.TrimSpace(expected.ID) == "" || commit == nil {
		return ErrGrantInactive
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	grant, ok := s.grants[expected.ID]
	if !ok {
		return ErrGrantNotFound
	}
	now := s.now()
	s.expireGrantLocked(&grant, now)
	if grant.Status != "consumed" || grant.ConsumedAt == nil || grant.RevokedAt != nil ||
		grant.ExpiresAt.IsZero() || !now.Before(grant.ExpiresAt) ||
		grant.ID != expected.ID || grant.SourceID != expected.SourceID ||
		!strings.EqualFold(grant.SourceSHA256, expected.SourceSHA256) || grant.ModelName != expected.ModelName ||
		!strings.EqualFold(grant.ModelDigest, expected.ModelDigest) || grant.Destination != expected.Destination ||
		grant.Purpose != expected.Purpose {
		s.grants[grant.ID] = grant
		return ErrGrantInactive
	}
	return commit()
}

func (s *LocalModelGrantStore) expireGrantLocked(grant *LocalModelGrant, now time.Time) {
	if grant.Status == "granted" && (grant.ExpiresAt.IsZero() || !now.Before(grant.ExpiresAt)) {
		grant.Status = "expired"
		s.grants[grant.ID] = *grant
	}
}

func (s *LocalModelGrantStore) Overview() []LocalModelGrant {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]LocalModelGrant, 0, len(s.order))
	for _, id := range s.order {
		if grant, ok := s.grants[id]; ok {
			result = append(result, grant)
		}
	}
	return result
}

func randomGrantID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return "lmg_" + hex.EncodeToString(value[:]), nil
}
