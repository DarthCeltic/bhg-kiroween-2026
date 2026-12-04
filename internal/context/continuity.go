package context

import (
	stdcontext "context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxContinuityTitleRunes = 120
	MaxContinuityBodyRunes  = 8000
	MaxContinuityTopicRunes = 80
	MaxContinuityItems      = 200
	MaxContinuityVersions   = 50
	MaxContinuityStoreBytes = 8 << 20
)

var (
	ErrContinuityInvalid               = errors.New("invalid continuity item")
	ErrContinuityNotFound              = errors.New("continuity item not found")
	ErrContinuityLimit                 = errors.New("continuity session capacity reached")
	ErrContinuityUnavailable           = errors.New("continuity repository unavailable")
	ErrContinuityStale                 = errors.New("continuity session or item version changed")
	ErrContinuityStoreMismatch         = errors.New("continuity store identity changed")
	ErrContinuityRepositoryUnavailable = errors.New("continuity repository is unavailable")
	ErrContinuityRepositoryCorrupt     = errors.New("continuity repository is corrupt or unsupported")
)

// ContinuityPersistenceMode describes where repository state lives.
type ContinuityPersistenceMode string

const (
	ContinuityPersistenceSessionOnly ContinuityPersistenceMode = "session-only"
	ContinuityPersistenceUnavailable ContinuityPersistenceMode = "unavailable"
)

// ContinuityRepositoryStatus is a conservative description of Continuity
// persistence. A durable repository must report its own mode explicitly.
type ContinuityRepositoryStatus struct {
	Persistence ContinuityPersistenceMode
	Durable     bool
}

// ContinuitySessionRepository is the process-session storage contract consumed
// by the session-only Continuity and MCP access paths.
// Snapshot and Clear return errors so a backend can fail closed on unavailable
// or corrupt state rather than making it look like an empty session. Snapshot
// returns detached copies. SessionID scopes revision ETags; implementations
// must return a non-empty identifier that remains stable for the repository
// lifetime and changes when the ETag revision namespace resets. Successful
// create, revise, delete, and non-empty clear operations advance the revision
// once; rejected mutations and empty clears do not. WithItemSnapshot must bind
// its item, session ID, and revision to one current read snapshot while its
// callback runs.
type ContinuitySessionRepository interface {
	Status() ContinuityRepositoryStatus
	SessionID() string
	Snapshot() ([]ContinuityItem, uint64, error)
	WithItemSnapshot(id string, fn func(ContinuityItem, string, uint64) error) error
	Create(input ContinuityInput) (ContinuityItem, error)
	CreateBound(input ContinuityInput, expectedSessionID string, expectedRevision uint64) (ContinuityItem, uint64, error)
	Revise(id string, input ContinuityVersionInput) (ContinuityItem, error)
	Correct(id, expectedSessionID string, expectedRevision uint64, expectedVersion int, confirmed bool, input ContinuityVersionInput) (ContinuityItem, uint64, error)
	Delete(id string) error
	Forget(id, expectedSessionID string, expectedRevision uint64, expectedVersion int, confirmed bool) (ContinuityForgetOutcome, error)
	Clear() (int, error)
}

const (
	// ContinuityRetentionSessionOnly says data is held only in this process.
	ContinuityRetentionSessionOnly = "process_session_only"
	// ContinuityRecoverySessionOnly states that process restart loses the data.
	ContinuityRecoverySessionOnly = "not_recovered_after_restart"
	// ContinuityVaultUnqualified states that no durable product vault is qualified.
	ContinuityVaultUnqualified = "not_qualified"
	// ContinuityForgetErasure disclaims secure erasure of memory or copied data.
	ContinuityForgetErasure = "not_securely_erased"
	// ContinuityRetentionPersistentCandidate labels the synthetic persistence candidate.
	ContinuityRetentionPersistentCandidate = "persistent_database_candidate_unqualified"
	// ContinuityRecoveryPersistentCandidate labels readback from an unqualified candidate.
	ContinuityRecoveryPersistentCandidate = "restart_readback_unqualified"
)

// ContinuityRepositorySnapshot is one consistent view from a persistence
// candidate. StoreID and Revision must be echoed by every mutation; the
// repository is not a qualification claim for real personal data.
type ContinuityRepositorySnapshot struct {
	StoreID  string           `json:"store_id"`
	Revision uint64           `json:"revision"`
	Items    []ContinuityItem `json:"items"`
}

// ContinuityRepository is the API consumer port for the synthetic Continuity
// persistence candidate. Implementations must fail closed on unavailable,
// corrupt, or replaced stores and must bind writes to both snapshot fields.
// Product code must continue using ContinuityStore until storage qualification
// and an approved key-owning boundary exist.
type ContinuityRepository interface {
	Snapshot(stdcontext.Context) (ContinuityRepositorySnapshot, error)
	Create(stdcontext.Context, string, uint64, ContinuityInput) (ContinuityItem, uint64, error)
	Revise(stdcontext.Context, string, uint64, string, ContinuityVersionInput) (ContinuityItem, uint64, error)
	Correct(stdcontext.Context, string, uint64, string, int, bool, ContinuityVersionInput) (ContinuityItem, uint64, error)
	Forget(stdcontext.Context, string, uint64, string, int, bool) (ContinuityForgetOutcome, error)
}

type ContinuityVersionInput struct {
	Title      string                `json:"title"`
	Body       string                `json:"body"`
	Topic      string                `json:"topic,omitempty"`
	ValidFrom  string                `json:"valid_from,omitempty"`
	ValidUntil string                `json:"valid_until,omitempty"`
	Provenance *ContinuityProvenance `json:"provenance,omitempty"`
}

// ContinuityProvenance points to one exact passage in a source retained by the
// current evidence store. The source bytes are not copied into the context
// record. This metadata is not a claim that the source is authentic or durable.
type ContinuityProvenance struct {
	SourceID                 string `json:"source_id"`
	SourceKind               string `json:"source_kind,omitempty"`
	SourceRef                string `json:"source_ref,omitempty"`
	MessageRef               string `json:"message_ref,omitempty"`
	SourceSHA256             string `json:"source_sha256"`
	MessageSHA256            string `json:"message_sha256,omitempty"`
	StartByte                int    `json:"start_byte"`
	EndByte                  int    `json:"end_byte"`
	QuoteSHA256              string `json:"quote_sha256"`
	CaptureMode              string `json:"capture_mode"`
	ReviewState              string `json:"review_state,omitempty"`
	ModelName                string `json:"model_name,omitempty"`
	ModelDigest              string `json:"model_digest,omitempty"`
	ModelQualificationStatus string `json:"model_qualification_status,omitempty"`
}

type ContinuityInput struct {
	Kind string `json:"kind"`
	ContinuityVersionInput
}

type ContinuityVersion struct {
	Number     int                   `json:"number"`
	Title      string                `json:"title"`
	Body       string                `json:"body"`
	Topic      string                `json:"topic,omitempty"`
	ValidFrom  string                `json:"valid_from,omitempty"`
	ValidUntil string                `json:"valid_until,omitempty"`
	SavedAt    time.Time             `json:"saved_at"`
	Provenance *ContinuityProvenance `json:"provenance,omitempty"`
}

type ContinuityItem struct {
	ID       string              `json:"id"`
	Kind     string              `json:"kind"`
	Versions []ContinuityVersion `json:"versions"`
}

// ContinuityForgetOutcome reports only a current-session readback. It does not
// claim that strings already copied elsewhere or process memory were securely erased.
type ContinuityForgetOutcome struct {
	ItemID          string `json:"item_id"`
	Removed         bool   `json:"removed"`
	AbsentFromStore bool   `json:"absent_from_current_session"`
	Revision        uint64 `json:"revision"`
	RemainingItems  int    `json:"remaining_items"`
	Retention       string `json:"retention"`
	Recovery        string `json:"recovery"`
	Vault           string `json:"vault_qualification"`
	Erasure         string `json:"erasure_guarantee"`
}

// ContinuityStore keeps owner-authored notes and plans in process memory only.
// A core restart clears the store; it does not write item content to disk.
type ContinuityStore struct {
	sessionID    string
	mu           sync.RWMutex
	items        []ContinuityItem
	contentBytes int
	revision     uint64
}

var _ ContinuitySessionRepository = (*ContinuityStore)(nil)

func NewContinuityStore() *ContinuityStore {
	sessionID, err := randomID("continuity")
	if err != nil {
		sessionID = "continuity-" + time.Now().UTC().Format("20060102T150405.000000000Z")
	}
	return &ContinuityStore{sessionID: sessionID}
}

// SessionID distinguishes one core process session from a previous process
// when clients use revision-based conditional requests.
func (s *ContinuityStore) SessionID() string {
	if s == nil {
		return ""
	}
	return s.sessionID
}

// Status reports that this store is non-durable and process-session-only.
func (s *ContinuityStore) Status() ContinuityRepositoryStatus {
	if s == nil {
		return ContinuityRepositoryStatus{Persistence: ContinuityPersistenceUnavailable}
	}
	return ContinuityRepositoryStatus{Persistence: ContinuityPersistenceSessionOnly, Durable: false}
}

func (s *ContinuityStore) List() []ContinuityItem {
	items, _, _ := s.Snapshot()
	return items
}

func (s *ContinuityStore) Snapshot() ([]ContinuityItem, uint64, error) {
	if s == nil {
		return nil, 0, ErrContinuityUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]ContinuityItem, len(s.items))
	for index, item := range s.items {
		result[index] = cloneContinuityItem(item)
	}
	return result, s.revision, nil
}

// WithItemSnapshot runs fn with an immutable copy of one item while holding a
// read lock. Keep fn short and do not call back into this store from fn. This
// lets callers bind a decision to the same current revision they inspected.
func (s *ContinuityStore) WithItemSnapshot(id string, fn func(ContinuityItem, string, uint64) error) error {
	if s == nil {
		return ErrContinuityUnavailable
	}
	if fn == nil {
		return ErrContinuityInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	index := s.indexLocked(id)
	if index < 0 {
		return ErrContinuityNotFound
	}
	return fn(cloneContinuityItem(s.items[index]), s.sessionID, s.revision)
}

func (s *ContinuityStore) Create(input ContinuityInput) (ContinuityItem, error) {
	item, _, err := s.create(input, "", 0, false)
	return item, err
}

// CreateBound creates an item only when the owner-reviewed process session and
// revision still match the snapshot used to prepare the write. This keeps a
// stale Passport form from silently adding an item after another session
// mutation.
func (s *ContinuityStore) CreateBound(input ContinuityInput, expectedSessionID string, expectedRevision uint64) (ContinuityItem, uint64, error) {
	return s.create(input, expectedSessionID, expectedRevision, true)
}

func (s *ContinuityStore) create(input ContinuityInput, expectedSessionID string, expectedRevision uint64, checkRevision bool) (ContinuityItem, uint64, error) {
	if s == nil {
		return ContinuityItem{}, 0, ErrContinuityUnavailable
	}
	input.Kind = strings.TrimSpace(input.Kind)
	if input.Kind != "note" && input.Kind != "plan" {
		return ContinuityItem{}, 0, ErrContinuityInvalid
	}
	version, err := validateContinuityVersion(input.ContinuityVersionInput)
	if err != nil {
		return ContinuityItem{}, 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if checkRevision && (s.sessionID != expectedSessionID || s.revision != expectedRevision) {
		return ContinuityItem{}, s.revision, ErrContinuityStale
	}
	if len(s.items) >= MaxContinuityItems || s.contentBytes+continuityVersionBytes(version) > MaxContinuityStoreBytes {
		return ContinuityItem{}, s.revision, ErrContinuityLimit
	}
	id, err := randomID("ctx")
	if err != nil {
		return ContinuityItem{}, s.revision, err
	}
	item := ContinuityItem{
		ID:   id,
		Kind: input.Kind,
		Versions: []ContinuityVersion{{
			Number:     1,
			Title:      version.Title,
			Body:       version.Body,
			Topic:      version.Topic,
			ValidFrom:  version.ValidFrom,
			ValidUntil: version.ValidUntil,
			SavedAt:    time.Now().UTC(),
			Provenance: cloneContinuityProvenance(version.Provenance),
		}},
	}
	for s.containsIDLocked(item.ID) {
		item.ID, err = randomID("ctx")
		if err != nil {
			return ContinuityItem{}, s.revision, err
		}
	}
	s.items = append([]ContinuityItem{item}, s.items...)
	s.contentBytes += continuityVersionBytes(version)
	s.revision++
	return cloneContinuityItem(item), s.revision, nil
}

func (s *ContinuityStore) Revise(id string, input ContinuityVersionInput) (ContinuityItem, error) {
	if s == nil {
		return ContinuityItem{}, ErrContinuityUnavailable
	}
	version, err := validateContinuityVersion(input)
	if err != nil {
		return ContinuityItem{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.indexLocked(id)
	if index < 0 {
		return ContinuityItem{}, ErrContinuityNotFound
	}
	item := s.items[index]
	provenance := cloneContinuityProvenance(version.Provenance)
	if provenance == nil && len(item.Versions) > 0 {
		provenance = cloneContinuityProvenance(item.Versions[len(item.Versions)-1].Provenance)
		if provenance != nil {
			provenance.ReviewState = "owner_corrected"
		}
	}
	version.Provenance = provenance
	if len(item.Versions) >= MaxContinuityVersions || s.contentBytes+continuityVersionBytes(version) > MaxContinuityStoreBytes {
		return ContinuityItem{}, ErrContinuityLimit
	}
	item.Versions = append(append([]ContinuityVersion(nil), item.Versions...), ContinuityVersion{
		Number:     len(item.Versions) + 1,
		Title:      version.Title,
		Body:       version.Body,
		Topic:      version.Topic,
		ValidFrom:  version.ValidFrom,
		ValidUntil: version.ValidUntil,
		SavedAt:    time.Now().UTC(),
		Provenance: provenance,
	})
	updated := make([]ContinuityItem, 0, len(s.items))
	updated = append(updated, item)
	for currentIndex, candidate := range s.items {
		if currentIndex != index {
			updated = append(updated, candidate)
		}
	}
	s.items = updated
	s.contentBytes += continuityVersionBytes(version)
	s.revision++
	return cloneContinuityItem(item), nil
}

// Correct appends a new owner-authored wording version only when the current
// process session, store revision, and latest item version still match the
// reviewed snapshot. Confirmation is required by the caller for this exact
// correction. The previous version remains available in this session history.
func (s *ContinuityStore) Correct(id, expectedSessionID string, expectedRevision uint64, expectedVersion int, confirmed bool, input ContinuityVersionInput) (ContinuityItem, uint64, error) {
	if s == nil || strings.TrimSpace(id) == "" || expectedSessionID == "" || expectedVersion < 1 || !confirmed {
		return ContinuityItem{}, 0, ErrContinuityInvalid
	}
	version, err := validateContinuityVersion(input)
	if err != nil {
		return ContinuityItem{}, 0, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionID != expectedSessionID || s.revision != expectedRevision {
		return ContinuityItem{}, s.revision, ErrContinuityStale
	}
	index := s.indexLocked(id)
	if index < 0 {
		return ContinuityItem{}, s.revision, ErrContinuityNotFound
	}
	item := s.items[index]
	if len(item.Versions) == 0 || item.Versions[len(item.Versions)-1].Number != expectedVersion {
		return ContinuityItem{}, s.revision, ErrContinuityStale
	}
	provenance := cloneContinuityProvenance(version.Provenance)
	if provenance == nil && len(item.Versions) > 0 {
		provenance = cloneContinuityProvenance(item.Versions[len(item.Versions)-1].Provenance)
		if provenance != nil {
			provenance.ReviewState = "owner_corrected"
		}
	}
	version.Provenance = provenance
	if len(item.Versions) >= MaxContinuityVersions || s.contentBytes+continuityVersionBytes(version) > MaxContinuityStoreBytes {
		return ContinuityItem{}, s.revision, ErrContinuityLimit
	}
	item.Versions = append(append([]ContinuityVersion(nil), item.Versions...), ContinuityVersion{
		Number:     len(item.Versions) + 1,
		Title:      version.Title,
		Body:       version.Body,
		Topic:      version.Topic,
		ValidFrom:  version.ValidFrom,
		ValidUntil: version.ValidUntil,
		SavedAt:    time.Now().UTC(),
		Provenance: provenance,
	})
	updated := make([]ContinuityItem, 0, len(s.items))
	updated = append(updated, item)
	for currentIndex, candidate := range s.items {
		if currentIndex != index {
			updated = append(updated, candidate)
		}
	}
	s.items = updated
	s.contentBytes += continuityVersionBytes(version)
	s.revision++
	return cloneContinuityItem(item), s.revision, nil
}

func (s *ContinuityStore) Delete(id string) error {
	if s == nil {
		return ErrContinuityUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.indexLocked(id)
	if index < 0 {
		return ErrContinuityNotFound
	}
	s.deleteLocked(index)
	return nil
}

// Forget removes every retained version of one item from the current
// process-only store after its exact session snapshot and version are confirmed.
// The returned absence check is a logical readback, not a secure-erasure proof.
func (s *ContinuityStore) Forget(id, expectedSessionID string, expectedRevision uint64, expectedVersion int, confirmed bool) (ContinuityForgetOutcome, error) {
	if s == nil || strings.TrimSpace(id) == "" || expectedSessionID == "" || expectedVersion < 1 || !confirmed {
		return ContinuityForgetOutcome{}, ErrContinuityInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessionID != expectedSessionID || s.revision != expectedRevision {
		return ContinuityForgetOutcome{}, ErrContinuityStale
	}
	index := s.indexLocked(id)
	if index < 0 {
		return ContinuityForgetOutcome{}, ErrContinuityNotFound
	}
	item := s.items[index]
	if len(item.Versions) == 0 || item.Versions[len(item.Versions)-1].Number != expectedVersion {
		return ContinuityForgetOutcome{}, ErrContinuityStale
	}
	s.deleteLocked(index)
	absent := s.indexLocked(id) < 0
	return ContinuityForgetOutcome{
		ItemID:          id,
		Removed:         absent,
		AbsentFromStore: absent,
		Revision:        s.revision,
		RemainingItems:  len(s.items),
		Retention:       ContinuityRetentionSessionOnly,
		Recovery:        ContinuityRecoverySessionOnly,
		Vault:           ContinuityVaultUnqualified,
		Erasure:         ContinuityForgetErasure,
	}, nil
}

func (s *ContinuityStore) deleteLocked(index int) {
	s.contentBytes -= continuityItemBytes(s.items[index])
	copy(s.items[index:], s.items[index+1:])
	s.items[len(s.items)-1] = ContinuityItem{}
	s.items = s.items[:len(s.items)-1]
	s.revision++
}

func (s *ContinuityStore) Clear() (int, error) {
	if s == nil {
		return 0, ErrContinuityUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := len(s.items)
	clear(s.items)
	s.items = nil
	s.contentBytes = 0
	if count > 0 {
		s.revision++
	}
	return count, nil
}

func (s *ContinuityStore) indexLocked(id string) int {
	for index, item := range s.items {
		if item.ID == id {
			return index
		}
	}
	return -1
}

func (s *ContinuityStore) containsIDLocked(id string) bool {
	return s.indexLocked(id) >= 0
}

func cloneContinuityItem(item ContinuityItem) ContinuityItem {
	item.Versions = append([]ContinuityVersion(nil), item.Versions...)
	for index := range item.Versions {
		item.Versions[index].Provenance = cloneContinuityProvenance(item.Versions[index].Provenance)
	}
	return item
}

func cloneContinuityProvenance(provenance *ContinuityProvenance) *ContinuityProvenance {
	if provenance == nil {
		return nil
	}
	cloned := *provenance
	return &cloned
}

func continuityVersionBytes(version ContinuityVersionInput) int {
	return len(version.Title) + len(version.Body) + len(version.Topic) + len(version.ValidFrom) + len(version.ValidUntil) + continuityProvenanceBytes(version.Provenance)
}

func continuityItemBytes(item ContinuityItem) int {
	contentBytes := 0
	for _, version := range item.Versions {
		contentBytes += len(version.Title) + len(version.Body) + len(version.Topic) + len(version.ValidFrom) + len(version.ValidUntil) + continuityProvenanceBytes(version.Provenance)
	}
	return contentBytes
}

func continuityProvenanceBytes(provenance *ContinuityProvenance) int {
	if provenance == nil {
		return 0
	}
	return len(provenance.SourceID) + len(provenance.SourceKind) + len(provenance.SourceRef) + len(provenance.MessageRef) +
		len(provenance.SourceSHA256) + len(provenance.MessageSHA256) + len(provenance.QuoteSHA256) + len(provenance.CaptureMode) + len(provenance.ReviewState) +
		len(provenance.ModelName) + len(provenance.ModelDigest) + len(provenance.ModelQualificationStatus) + 56
}

func validateContinuityVersion(input ContinuityVersionInput) (ContinuityVersionInput, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Body = strings.TrimSpace(input.Body)
	input.Topic = strings.TrimSpace(input.Topic)
	input.ValidFrom = strings.TrimSpace(input.ValidFrom)
	input.ValidUntil = strings.TrimSpace(input.ValidUntil)
	if !validContinuityText(input.Title, MaxContinuityTitleRunes) || !validContinuityText(input.Body, MaxContinuityBodyRunes) ||
		!validContinuityTopic(input.Topic) || !validContinuityDate(input.ValidFrom) || !validContinuityDate(input.ValidUntil) ||
		input.ValidFrom != "" && input.ValidUntil != "" && input.ValidFrom > input.ValidUntil || !validContinuityProvenance(input.Provenance) {
		return ContinuityVersionInput{}, ErrContinuityInvalid
	}
	return input, nil
}

// ValidateContinuityVersionInput checks whether a persisted or incoming
// version satisfies the domain's text, date, and provenance contract.
func ValidateContinuityVersionInput(input ContinuityVersionInput) error {
	_, err := validateContinuityVersion(input)
	return err
}

func validContinuityProvenance(provenance *ContinuityProvenance) bool {
	if provenance == nil {
		return true
	}
	if strings.TrimSpace(provenance.SourceID) == "" || len(provenance.SourceID) > 128 ||
		!validContinuityDigest(provenance.SourceSHA256) || !validContinuityDigest(provenance.QuoteSHA256) ||
		provenance.StartByte < 0 || provenance.EndByte <= provenance.StartByte ||
		provenance.CaptureMode != "owner_selected" && provenance.CaptureMode != "model_reviewed" ||
		provenance.ReviewState != "" && provenance.ReviewState != "owner_reviewed" && provenance.ReviewState != "owner_corrected" ||
		!validContinuityModelProvenance(provenance) ||
		!validContinuitySourceKind(provenance) {
		return false
	}
	return true
}

func validContinuityModelProvenance(provenance *ContinuityProvenance) bool {
	if provenance.ModelName == "" && provenance.ModelDigest == "" && provenance.ModelQualificationStatus == "" {
		return true
	}
	if provenance.CaptureMode != "model_reviewed" || !validContinuityReference(provenance.ModelName) ||
		!validContinuityDigest(provenance.ModelDigest) {
		return false
	}
	return provenance.ModelQualificationStatus == "not_qualified" || provenance.ModelQualificationStatus == "qualified"
}

func validContinuitySourceKind(provenance *ContinuityProvenance) bool {
	switch provenance.SourceKind {
	case "":
		return provenance.SourceRef == "" && provenance.MessageRef == "" && provenance.MessageSHA256 == ""
	case "synthetic":
		// Synthetic source links are local test evidence, not provider identity or
		// source verification. Keep their references and digests explicit.
		return validSyntheticContinuityReference(provenance.SourceID) && validSyntheticContinuityReference(provenance.SourceRef) &&
			validSyntheticContinuityReference(provenance.MessageRef) && validContinuityDigest(provenance.MessageSHA256)
	case "gmail":
		return validContinuityReference(provenance.SourceRef) && validContinuityReference(provenance.MessageRef) && validContinuityDigest(provenance.MessageSHA256)
	default:
		return false
	}
}

func validSyntheticContinuityReference(value string) bool {
	return strings.HasPrefix(value, "synth-") && validContinuityReference(value)
}

func validContinuityReference(value string) bool {
	if value == "" || len(value) > 128 || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func validContinuityDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

func validContinuityTopic(value string) bool {
	if value == "" {
		return true
	}
	if !validContinuityText(value, MaxContinuityTopicRunes) || strings.ContainsAny(value, "\r\n\t") {
		return false
	}
	return true
}

func validContinuityDate(value string) bool {
	if value == "" {
		return true
	}
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validContinuityText(value string, maxRunes int) bool {
	if value == "" || !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') || utf8.RuneCountInString(value) > maxRunes {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) && character != '\n' && character != '\r' && character != '\t' {
			return false
		}
	}
	return true
}
