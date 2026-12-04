package evidence

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxSourceBytes                     = 1 << 20
	MaxSourceComparisonAssertionRows   = 100
	MaxSourceComparisonQuoteBytes      = 2048
	MaxSourceLineageEvents             = 1000
	MaxAssertionReviewHoldEvents       = 1000
	MaxAssertionRetractions            = 1000
	MaxSourceLineagePreviewDescendants = 100
	MaxSourceLineagePreviewPathNodes   = 64
	MaxSourceLineagePreviewAssertions  = 100
	MaxAssertionResolutionEvents       = 1000
	MaxAssertionResolutionClaims       = 128
)

var (
	ErrInvalid                         = errors.New("invalid evidence input")
	ErrNotFound                        = errors.New("evidence item not found")
	ErrSourceOriginConflict            = errors.New("source origin was reused with different content")
	ErrSourceDigestMismatch            = errors.New("source bytes do not match expected digest")
	ErrTooLarge                        = errors.New("evidence input exceeds the size limit")
	ErrScope                           = errors.New("evidence scope does not match")
	ErrConflict                        = errors.New("accepted assertions conflict")
	ErrLineageConflict                 = errors.New("source lineage conflict")
	ErrLineageLimit                    = errors.New("source lineage history limit reached")
	ErrReviewHoldConflict              = errors.New("assertion review hold conflict")
	ErrReviewHoldLimit                 = errors.New("assertion review hold history limit reached")
	ErrAssertionReviewHeld             = errors.New("assertion is held for owner review")
	ErrAssertionAcceptanceHook         = errors.New("assertion acceptance hook failed")
	ErrAssertionVersionConflict        = errors.New("assertion version does not match")
	ErrAssertionRetractionPrecondition = errors.New("assertion or source digest changed since review")
	ErrAssertionRetractionLimit        = errors.New("session assertion retraction limit reached")
	ErrAssertionResolutionConflict     = errors.New("assertion conflict changed before owner resolution")
	ErrAssertionResolutionLimit        = errors.New("session assertion-resolution history limit reached")
	ErrScopeProofAssertionNotFound     = errors.New("scope proof assertion was not found")
	ErrScopeProofNotCurrent            = errors.New("scope proof is not current")
)

// Source is an imported UTF-8 text file. Content is held only in memory and is
// deliberately omitted from summaries and JSON serialization.
type Source struct {
	ID               string        `json:"id"`
	Filename         string        `json:"filename"`
	ContentType      string        `json:"content_type"`
	ByteLength       int           `json:"byte_length"`
	SHA256           string        `json:"sha256"`
	CreatedAt        time.Time     `json:"created_at"`
	ExtractionState  string        `json:"extraction_state"`
	CounterpartyHint string        `json:"counterparty_hint,omitempty"`
	ProjectID        string        `json:"project_id,omitempty"`
	AgreementID      string        `json:"agreement_id,omitempty"`
	Origin           *SourceOrigin `json:"origin,omitempty"`
	content          []byte
}

// SourceOrigin ties an explicitly imported event body to its immutable event
// envelope. The event body remains untrusted and the link is session-only.
type SourceOrigin struct {
	Type          string `json:"type"`
	ID            string `json:"id"`
	PayloadSHA256 string `json:"payload_sha256"`
}

// EventBodyImportInput binds one event body to its caller-recorded source-byte
// digest. EventPayloadSHA256 describes the event envelope; ExpectedSourceSHA256
// describes Data and is verified before the store is mutated.
type EventBodyImportInput struct {
	Data                 []byte
	EventID              string
	EventPayloadSHA256   string
	ExpectedSourceSHA256 string
}

type SourceDetail struct {
	Source Source `json:"source"`
	Text   string `json:"text"`
}

// SourceLineage is an owner-declared predecessor link for an imported source.
// It records the declaration, not verified document chronology or authenticity.
type SourceLineage struct {
	EventID             string    `json:"event_id"`
	SourceID            string    `json:"source_id"`
	PredecessorSourceID string    `json:"predecessor_source_id"`
	Version             int       `json:"version"`
	RecordedAt          time.Time `json:"recorded_at"`
}

// SourceLineageEvent retains owner changes to a source predecessor relation.
type SourceLineageEvent struct {
	ID                          string    `json:"id"`
	SourceID                    string    `json:"source_id"`
	Action                      string    `json:"action"`
	PredecessorSourceID         string    `json:"predecessor_source_id,omitempty"`
	PreviousPredecessorSourceID string    `json:"previous_predecessor_source_id,omitempty"`
	Version                     int       `json:"version"`
	SupersedesEventID           string    `json:"supersedes_event_id,omitempty"`
	RecordedAt                  time.Time `json:"recorded_at"`
}

// SourceLineageNode is a descendant reached through an owner's current
// predecessor declarations. It is not independently verified provenance.
type SourceLineageNode struct {
	SourceID            string   `json:"source_id"`
	PredecessorSourceID string   `json:"predecessor_source_id"`
	Path                []string `json:"path"`
}

// SourceLineageAssertionReference identifies an accepted assertion by its
// direct source citation and owner-declared path, without returning source text.
type SourceLineageAssertionReference struct {
	AssertionID  string   `json:"assertion_id"`
	SourceID     string   `json:"source_id"`
	SourceSHA256 string   `json:"source_sha256"`
	Predicate    string   `json:"predicate"`
	Value        string   `json:"value"`
	Version      int      `json:"version"`
	Path         []string `json:"path"`
}

// SourceLineagePreview shows direct assertion references reachable through
// current owner-declared source links. It makes no support or impact decision.
type SourceLineagePreview struct {
	RootSourceID            string                            `json:"root_source_id"`
	PathBasis               string                            `json:"path_basis"`
	LineageVerified         bool                              `json:"lineage_verified"`
	Descendants             []SourceLineageNode               `json:"descendants"`
	DescendantsTruncated    bool                              `json:"descendants_truncated"`
	Assertions              []SourceLineageAssertionReference `json:"assertions"`
	AssertionReferenceCount int                               `json:"assertion_reference_count"`
	AssertionsTruncated     bool                              `json:"assertions_truncated"`
}

// SourceComparison is an owner-requested, read-only comparison of two imported
// snapshots. It reports byte digests and direct assertion references without
// deciding whether any assertion remains supported by the comparison source.
type SourceComparison struct {
	Baseline                 Source                  `json:"baseline"`
	Comparison               Source                  `json:"comparison"`
	ContentStatus            string                  `json:"content_status"`
	BaselineAssertions       []SourceAssertionReview `json:"baseline_assertions"`
	TotalBaselineAssertions  int                     `json:"total_baseline_assertions"`
	BaselineAssertionsCapped bool                    `json:"baseline_assertions_capped"`
}

// SourceAssertionReview describes only whether an old exact quote appears in
// the selected comparison bytes. A textual match is not a support judgment.
type SourceAssertionReview struct {
	AssertionID         string `json:"assertion_id"`
	Predicate           string `json:"predicate"`
	Value               string `json:"value"`
	Version             int    `json:"version"`
	ValidFrom           string `json:"valid_from,omitempty"`
	ValidUntil          string `json:"valid_until,omitempty"`
	Quote               string `json:"quote"`
	QuoteByteLength     int    `json:"quote_byte_length"`
	QuoteStatus         string `json:"quote_status"`
	ComparisonStartByte *int   `json:"comparison_start_byte,omitempty"`
}

// AssertionReviewHold is an owner-requested, process-session hold tied to an
// exact assertion version and a changed pair of imported source snapshots.
type AssertionReviewHold struct {
	ID                 string     `json:"id"`
	AssertionID        string     `json:"assertion_id"`
	AssertionVersion   int        `json:"assertion_version"`
	BaselineSourceID   string     `json:"baseline_source_id"`
	BaselineSHA256     string     `json:"baseline_sha256"`
	ComparisonSourceID string     `json:"comparison_source_id"`
	ComparisonSHA256   string     `json:"comparison_sha256"`
	Status             string     `json:"status"`
	HeldAt             time.Time  `json:"held_at"`
	ReleasedAt         *time.Time `json:"released_at,omitempty"`
}

// AssertionReviewHoldEvent records an explicit hold or release transition.
type AssertionReviewHoldEvent struct {
	ID                string    `json:"id"`
	HoldID            string    `json:"hold_id"`
	AssertionID       string    `json:"assertion_id"`
	Action            string    `json:"action"`
	Version           int       `json:"version"`
	SupersedesEventID string    `json:"supersedes_event_id,omitempty"`
	RecordedAt        time.Time `json:"recorded_at"`
}

type Span struct {
	ID        string    `json:"id"`
	SourceID  string    `json:"source_id"`
	StartByte int       `json:"start_byte"`
	EndByte   int       `json:"end_byte"`
	Quote     string    `json:"quote"`
	CreatedAt time.Time `json:"created_at"`
}

// Assertion records an owner-accepted interpretation with optional valid-time
// bounds. The date interval is half-open: ValidFrom is included and ValidUntil
// is excluded. An empty bound is open-ended.
type Assertion struct {
	ID                  string    `json:"id"`
	ProjectID           string    `json:"project_id,omitempty"`
	AgreementID         string    `json:"agreement_id,omitempty"`
	Predicate           string    `json:"predicate"`
	Value               string    `json:"value"`
	Version             int       `json:"version"`
	ValidFrom           string    `json:"valid_from,omitempty"`
	ValidUntil          string    `json:"valid_until,omitempty"`
	SupersedesAssertion string    `json:"supersedes_assertion_id,omitempty"`
	OwnerValidation     string    `json:"owner_validation"`
	EvidenceSpanID      string    `json:"evidence_span_id"`
	SourceID            string    `json:"source_id"`
	SourceSHA256        string    `json:"source_sha256"`
	RecordedAt          time.Time `json:"recorded_at"`
}

// CurrentAssertionScopeProof is a metadata-only snapshot of the exact
// accepted assertion, source digest, and source span used to narrow an
// unresolved source frontier. It is only valid while a Store method holds its
// read lock; consumers must revalidate it before every scope-dependent action.
type CurrentAssertionScopeProof struct {
	AssertionID      string
	AssertionVersion int
	AssertionSHA256  string
	ProjectID        string
	AgreementID      string
	SourceID         string
	SourceSHA256     string
	SpanID           string
	SpanStartByte    int
	SpanEndByte      int
	SpanSHA256       string
	ValidFrom        string
	ValidUntil       string
}

// AssertionScopeProofCheck reports whether a persisted scope-proof reference
// still matches the current Evidence store. Reason values are stable, opaque
// blocker codes and never include source or assertion content.
type AssertionScopeProofCheck struct {
	Reference CurrentAssertionScopeProof
	Current   bool
	Reason    string
}

// AssertionRetraction records that an owner withdrew a specific assertion version.
// The source, span, assertion, and hash-linked event history remain available.
type AssertionRetraction struct {
	AssertionID      string    `json:"assertion_id"`
	AssertionVersion int       `json:"assertion_version"`
	RetractedAt      time.Time `json:"retracted_at"`
}

// AssertionResolutionClaim binds an owner choice to one immutable assertion
// version and its complete accepted-record digest.
type AssertionResolutionClaim struct {
	AssertionID      string `json:"assertion_id"`
	AssertionVersion int    `json:"assertion_version"`
	AssertionSHA256  string `json:"assertion_sha256"`
}

// AssertionResolutionActorProof is the redacted record of the exact
// authenticator challenge used for a date-specific owner choice. It carries
// only digests and timestamps; it cannot independently verify the authenticator.
type AssertionResolutionActorProof struct {
	ActionSHA256     string    `json:"action_sha256"`
	ChallengeID      string    `json:"challenge_id"`
	CredentialSHA256 string    `json:"credential_sha256"`
	VerifiedAt       time.Time `json:"verified_at"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// AssertionResolutionEvent records an owner's date-specific choice among an
// exact set of conflicting accepted assertion versions. It does not rewrite
// those claims or establish truth, legal authority, or permission to act.
type AssertionResolutionEvent struct {
	ID                  string                        `json:"id"`
	ProjectID           string                        `json:"project_id,omitempty"`
	AgreementID         string                        `json:"agreement_id,omitempty"`
	Predicate           string                        `json:"predicate"`
	ValidDate           string                        `json:"valid_date"`
	Action              string                        `json:"action"`
	SelectedAssertionID string                        `json:"selected_assertion_id,omitempty"`
	Claims              []AssertionResolutionClaim    `json:"claims"`
	Version             int                           `json:"version"`
	SupersedesEventID   string                        `json:"supersedes_event_id,omitempty"`
	ActorProof          AssertionResolutionActorProof `json:"actor_proof"`
	RecordedAt          time.Time                     `json:"recorded_at"`
}

type ConflictClaim struct {
	AssertionID string `json:"assertion_id"`
	Version     int    `json:"version"`
	Value       string `json:"value"`
	SourceID    string `json:"source_id"`
	ValidFrom   string `json:"valid_from,omitempty"`
	ValidUntil  string `json:"valid_until,omitempty"`
}

type AssertionConflict struct {
	ProjectID    string          `json:"project_id,omitempty"`
	AgreementID  string          `json:"agreement_id,omitempty"`
	Scope        string          `json:"scope"`
	Predicate    string          `json:"predicate"`
	OverlapFrom  string          `json:"overlap_from,omitempty"`
	OverlapUntil string          `json:"overlap_until,omitempty"`
	Claims       []ConflictClaim `json:"claims"`
}

type HistoryEvent struct {
	Sequence     uint64    `json:"sequence"`
	Kind         string    `json:"kind"`
	EntityID     string    `json:"entity_id"`
	DetailDigest string    `json:"detail_digest"`
	OccurredAt   time.Time `json:"occurred_at"`
	PreviousHash string    `json:"previous_hash,omitempty"`
	Hash         string    `json:"hash"`
}

type Overview struct {
	Sources                   []Source                   `json:"sources"`
	Spans                     []Span                     `json:"spans"`
	Assertions                []Assertion                `json:"assertions"`
	AssertionRetractions      []AssertionRetraction      `json:"assertion_retractions"`
	AssertionResolutionEvents []AssertionResolutionEvent `json:"assertion_resolution_events"`
	Conflicts                 []AssertionConflict        `json:"conflicts"`
	SourceLineage             []SourceLineage            `json:"source_lineage"`
	SourceLineageEvents       []SourceLineageEvent       `json:"source_lineage_events"`
	AssertionReviewHolds      []AssertionReviewHold      `json:"assertion_review_holds"`
	AssertionReviewHoldEvents []AssertionReviewHoldEvent `json:"assertion_review_hold_events"`
	History                   []HistoryEvent             `json:"history"`
}

type AssertionInput struct {
	SpanID                string `json:"span_id"`
	ProjectID             string `json:"project_id"`
	AgreementID           string `json:"agreement_id"`
	Predicate             string `json:"predicate"`
	Value                 string `json:"value"`
	ValidFrom             string `json:"valid_from"`
	ValidUntil            string `json:"valid_until"`
	SupersedesAssertionID string `json:"supersedes_assertion_id"`
}

// AssertionScope keeps project and agreement identities independent while
// providing a single key for version, conflict, supersession, and date checks.
type AssertionScope struct {
	ProjectID   string
	AgreementID string
}

type assertionVersionKey struct {
	ProjectID   string
	AgreementID string
	Predicate   string
}

type Store struct {
	mu                            sync.RWMutex
	sources                       map[string]Source
	eventSourceIDs                map[string]string
	spans                         map[string]Span
	assertions                    []Assertion
	assertionRetractions          []AssertionRetraction
	assertionResolutionEvents     []AssertionResolutionEvent
	assertionResolutionChallenges map[string]struct{}
	history                       []HistoryEvent
	versions                      map[assertionVersionKey]int
	sourceLineage                 map[string]SourceLineage
	sourceLineageEvents           []SourceLineageEvent
	sourceLineageVersions         map[string]int
	assertionReviewHolds          []AssertionReviewHold
	assertionReviewHoldEvents     []AssertionReviewHoldEvent
	lastHash                      string
}

func NewStore() *Store {
	return &Store{
		sources:                       make(map[string]Source),
		eventSourceIDs:                make(map[string]string),
		spans:                         make(map[string]Span),
		versions:                      make(map[assertionVersionKey]int),
		sourceLineage:                 make(map[string]SourceLineage),
		sourceLineageVersions:         make(map[string]int),
		assertionResolutionChallenges: make(map[string]struct{}),
	}
}

func (s *Store) Import(data []byte, filename, contentType, counterpartyHint, agreementID string) (Source, error) {
	return s.ImportWithScope(data, filename, contentType, counterpartyHint, "", agreementID)
}

// ImportWithScope imports a source with separately typed project and agreement identities.
func (s *Store) ImportWithScope(data []byte, filename, contentType, counterpartyHint, projectID, agreementID string) (Source, error) {
	source, _, err := s.importWithScopeAndOrigin(data, filename, contentType, counterpartyHint, projectID, agreementID, nil)
	return source, err
}

// ImportFromEventBody imports the original text from one immutable event as a
// reviewable session source. Replays return the same source; changed origin
// content is rejected rather than silently replacing prior bytes.
func (s *Store) ImportFromEventBody(data []byte, eventID, payloadSHA256 string) (Source, bool, error) {
	eventID, err := normalizeRequiredText(eventID, 128)
	if err != nil {
		return Source{}, false, fmt.Errorf("event id: %w", ErrInvalid)
	}
	payloadSHA256 = strings.ToLower(strings.TrimSpace(payloadSHA256))
	if !validSHA256(payloadSHA256) {
		return Source{}, false, fmt.Errorf("event payload digest: %w", ErrInvalid)
	}
	origin := &SourceOrigin{Type: "event", ID: eventID, PayloadSHA256: payloadSHA256}
	return s.importWithScopeAndOrigin(data, "event-"+eventID+".txt", "text/plain", "", "", "", origin)
}

// ImportFromEventBodyWithExpectedSourceSHA256 imports an event body only when
// its exact UTF-8 bytes match the caller-recorded source digest. It copies the
// input before checking and passes that same copy to the existing importer so
// the verified bytes are the bytes retained. ImportFromEventBody remains the
// compatibility path for callers without a prior source-byte digest. The
// digest check proves equality to the supplied value; it does not authenticate
// who recorded that value or establish the event's external provenance.
func (s *Store) ImportFromEventBodyWithExpectedSourceSHA256(input EventBodyImportInput) (Source, bool, error) {
	if s == nil {
		return Source{}, false, ErrInvalid
	}
	data := append([]byte(nil), input.Data...)
	if len(data) == 0 {
		return Source{}, false, fmt.Errorf("%w: empty source", ErrInvalid)
	}
	if len(data) > MaxSourceBytes {
		return Source{}, false, ErrTooLarge
	}
	if !utf8.Valid(data) {
		return Source{}, false, fmt.Errorf("%w: source must be valid UTF-8", ErrInvalid)
	}
	expectedSourceSHA256 := strings.ToLower(strings.TrimSpace(input.ExpectedSourceSHA256))
	if !validSHA256(expectedSourceSHA256) {
		return Source{}, false, fmt.Errorf("expected source SHA-256: %w", ErrInvalid)
	}
	actualSourceSHA256 := sha256.Sum256(data)
	if hex.EncodeToString(actualSourceSHA256[:]) != expectedSourceSHA256 {
		return Source{}, false, ErrSourceDigestMismatch
	}
	return s.ImportFromEventBody(data, input.EventID, input.EventPayloadSHA256)
}

func (s *Store) importWithScopeAndOrigin(data []byte, filename, contentType, counterpartyHint, projectID, agreementID string, origin *SourceOrigin) (Source, bool, error) {
	if len(data) == 0 {
		return Source{}, false, fmt.Errorf("%w: empty source", ErrInvalid)
	}
	if len(data) > MaxSourceBytes {
		return Source{}, false, ErrTooLarge
	}
	if !utf8.Valid(data) {
		return Source{}, false, fmt.Errorf("%w: source must be valid UTF-8", ErrInvalid)
	}
	filename, contentType, err := normalizeFilename(filename)
	if err != nil {
		return Source{}, false, err
	}
	counterpartyHint, err = normalizeLabel(counterpartyHint, 160)
	if err != nil {
		return Source{}, false, fmt.Errorf("counterparty hint: %w", err)
	}
	projectID, err = normalizeLabel(projectID, 160)
	if err != nil {
		return Source{}, false, fmt.Errorf("project id: %w", err)
	}
	agreementID, err = normalizeLabel(agreementID, 160)
	if err != nil {
		return Source{}, false, fmt.Errorf("agreement id: %w", err)
	}

	id, err := newID("src")
	if err != nil {
		return Source{}, false, fmt.Errorf("create source id: %w", err)
	}
	content := append([]byte(nil), data...)
	digest := sha256.Sum256(content)
	now := time.Now().UTC()
	source := Source{
		ID:               id,
		Filename:         filename,
		ContentType:      contentType,
		ByteLength:       len(content),
		SHA256:           hex.EncodeToString(digest[:]),
		CreatedAt:        now,
		ExtractionState:  "extracted",
		CounterpartyHint: counterpartyHint,
		ProjectID:        projectID,
		AgreementID:      agreementID,
		Origin:           cloneSourceOrigin(origin),
		content:          content,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if origin != nil {
		if existingID, ok := s.eventSourceIDs[origin.ID]; ok {
			existing, exists := s.sources[existingID]
			if !exists || existing.Origin == nil || existing.Origin.Type != origin.Type ||
				existing.Origin.ID != origin.ID || existing.Origin.PayloadSHA256 != origin.PayloadSHA256 || existing.SHA256 != source.SHA256 {
				return Source{}, false, ErrSourceOriginConflict
			}
			return publicSource(existing), false, nil
		}
	}
	s.sources[id] = source
	historyKind := "source.imported"
	historyDigest := source.SHA256
	if origin != nil {
		s.eventSourceIDs[origin.ID] = id
		historyKind = "source.imported_from_event"
		originBytes, _ := json.Marshal(origin)
		combined := sha256.Sum256(append([]byte(source.SHA256+"\n"), originBytes...))
		historyDigest = hex.EncodeToString(combined[:])
	}
	s.appendHistory(historyKind, id, historyDigest, now)
	return publicSource(source), true, nil
}

func (s *Store) Detail(sourceID string) (SourceDetail, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	source, ok := s.sources[sourceID]
	if !ok {
		return SourceDetail{}, ErrNotFound
	}
	return SourceDetail{Source: publicSource(source), Text: string(source.content)}, nil
}

// DeclareSourcePredecessor records the owner's declaration that one imported
// source precedes another. It does not verify chronology or source identity.
func (s *Store) DeclareSourcePredecessor(sourceID, predecessorID string) (SourceLineage, error) {
	if sourceID == "" || predecessorID == "" || sourceID == predecessorID {
		return SourceLineage{}, fmt.Errorf("%w: choose two different source snapshots", ErrInvalid)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	source, ok := s.sources[sourceID]
	if !ok {
		return SourceLineage{}, ErrNotFound
	}
	predecessor, ok := s.sources[predecessorID]
	if !ok {
		return SourceLineage{}, ErrNotFound
	}
	if sourceScope(source) != sourceScope(predecessor) {
		return SourceLineage{}, ErrScope
	}
	if current, ok := s.sourceLineage[sourceID]; ok && current.PredecessorSourceID == predecessorID {
		return current, nil
	}
	if len(s.sourceLineageEvents) >= MaxSourceLineageEvents {
		return SourceLineage{}, ErrLineageLimit
	}

	visited := make(map[string]struct{})
	for currentID := predecessorID; currentID != ""; {
		if currentID == sourceID {
			return SourceLineage{}, fmt.Errorf("%w: source predecessor would create a cycle", ErrLineageConflict)
		}
		if _, ok := visited[currentID]; ok {
			return SourceLineage{}, fmt.Errorf("%w: existing source lineage contains a cycle", ErrLineageConflict)
		}
		visited[currentID] = struct{}{}
		current, ok := s.sourceLineage[currentID]
		if !ok {
			break
		}
		currentID = current.PredecessorSourceID
	}

	previous, hadPrevious := s.sourceLineage[sourceID]
	action := "declared"
	previousID := ""
	supersedesID := ""
	if hadPrevious {
		action = "replaced"
		previousID = previous.PredecessorSourceID
		supersedesID = previous.EventID
	}
	return s.recordSourceLineage(sourceID, predecessorID, previousID, action, supersedesID)
}

// RetractSourcePredecessor removes the current owner-declared link while
// retaining its prior declaration as an immutable session event.
func (s *Store) RetractSourcePredecessor(sourceID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sources[sourceID]; !ok {
		return false, ErrNotFound
	}
	current, ok := s.sourceLineage[sourceID]
	if !ok {
		return false, nil
	}
	if len(s.sourceLineageEvents) >= MaxSourceLineageEvents {
		return false, ErrLineageLimit
	}
	if _, err := s.recordSourceLineage(sourceID, "", current.PredecessorSourceID, "retracted", current.EventID); err != nil {
		return false, err
	}
	delete(s.sourceLineage, sourceID)
	return true, nil
}

// PreviewSourceLineage follows current owner-declared predecessor links from
// sourceID and lists accepted assertions that directly cite the root or one of
// its descendants. It is a review aid, not a semantic impact assessment.
func (s *Store) PreviewSourceLineage(sourceID string) (SourceLineagePreview, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.sources[sourceID]; !ok {
		return SourceLineagePreview{}, ErrNotFound
	}

	preview := SourceLineagePreview{
		RootSourceID: sourceID, PathBasis: "current owner-declared predecessor links", LineageVerified: false,
		Descendants: make([]SourceLineageNode, 0), Assertions: make([]SourceLineageAssertionReference, 0),
	}
	children := make(map[string][]string)
	for childID, lineage := range s.sourceLineage {
		children[lineage.PredecessorSourceID] = append(children[lineage.PredecessorSourceID], childID)
	}
	for parentID := range children {
		sort.Strings(children[parentID])
	}

	type sourcePath struct {
		sourceID string
		path     []string
	}
	paths := map[string][]string{sourceID: {sourceID}}
	queue := []sourcePath{{sourceID: sourceID, path: []string{sourceID}}}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, childID := range children[current.sourceID] {
			if _, visited := paths[childID]; visited {
				continue
			}
			if len(preview.Descendants) >= MaxSourceLineagePreviewDescendants || len(current.path) >= MaxSourceLineagePreviewPathNodes {
				preview.DescendantsTruncated = true
				continue
			}
			path := append(append([]string(nil), current.path...), childID)
			paths[childID] = path
			preview.Descendants = append(preview.Descendants, SourceLineageNode{
				SourceID: childID, PredecessorSourceID: current.sourceID, Path: path,
			})
			queue = append(queue, sourcePath{sourceID: childID, path: path})
		}
	}

	for _, assertion := range s.assertions {
		path, reachable := paths[assertion.SourceID]
		if !reachable {
			continue
		}
		preview.AssertionReferenceCount++
		reference := SourceLineageAssertionReference{
			AssertionID: assertion.ID, SourceID: assertion.SourceID, SourceSHA256: s.sources[assertion.SourceID].SHA256, Predicate: assertion.Predicate,
			Value: assertion.Value, Version: assertion.Version, Path: append([]string(nil), path...),
		}
		insertAt := sort.Search(len(preview.Assertions), func(index int) bool {
			return sourceLineageAssertionLess(reference, preview.Assertions[index])
		})
		if insertAt >= MaxSourceLineagePreviewAssertions {
			preview.AssertionsTruncated = true
			continue
		}
		preview.Assertions = append(preview.Assertions, SourceLineageAssertionReference{})
		copy(preview.Assertions[insertAt+1:], preview.Assertions[insertAt:])
		preview.Assertions[insertAt] = reference
		if len(preview.Assertions) > MaxSourceLineagePreviewAssertions {
			preview.Assertions = preview.Assertions[:MaxSourceLineagePreviewAssertions]
			preview.AssertionsTruncated = true
		}
	}
	return preview, nil
}

func sourceLineageAssertionLess(left, right SourceLineageAssertionReference) bool {
	if len(left.Path) != len(right.Path) {
		return len(left.Path) < len(right.Path)
	}
	if left.SourceID != right.SourceID {
		return left.SourceID < right.SourceID
	}
	if left.Predicate != right.Predicate {
		return left.Predicate < right.Predicate
	}
	return left.AssertionID < right.AssertionID
}

func (s *Store) recordSourceLineage(sourceID, predecessorID, previousID, action, supersedesID string) (SourceLineage, error) {
	eventID, err := newID("lin")
	if err != nil {
		return SourceLineage{}, fmt.Errorf("create source lineage event id: %w", err)
	}
	recordedAt := time.Now().UTC()
	version := s.sourceLineageVersions[sourceID] + 1
	event := SourceLineageEvent{
		ID: eventID, SourceID: sourceID, Action: action, PredecessorSourceID: predecessorID,
		PreviousPredecessorSourceID: previousID, Version: version, SupersedesEventID: supersedesID, RecordedAt: recordedAt,
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return SourceLineage{}, fmt.Errorf("encode source lineage event: %w", err)
	}
	detail := sha256.Sum256(encoded)
	s.sourceLineageEvents = append(s.sourceLineageEvents, event)
	s.sourceLineageVersions[sourceID] = version
	s.appendHistory("source.lineage."+action, eventID, hex.EncodeToString(detail[:]), recordedAt)
	if predecessorID == "" {
		return SourceLineage{}, nil
	}
	lineage := SourceLineage{
		EventID: eventID, SourceID: sourceID, PredecessorSourceID: predecessorID, Version: version, RecordedAt: recordedAt,
	}
	s.sourceLineage[sourceID] = lineage
	return lineage, nil
}

// CompareSources reads two immutable imported sources and the assertions that
// directly cite the baseline. Exact-quote matches in the comparison source are
// lexical observations only; callers must not treat them as support or truth.
func (s *Store) CompareSources(baselineID, comparisonID string) (SourceComparison, error) {
	if baselineID == comparisonID {
		return SourceComparison{}, fmt.Errorf("%w: choose two different source snapshots", ErrInvalid)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	baseline, ok := s.sources[baselineID]
	if !ok {
		return SourceComparison{}, ErrNotFound
	}
	comparison, ok := s.sources[comparisonID]
	if !ok {
		return SourceComparison{}, ErrNotFound
	}
	if !sourceContentMatches(baseline) || !sourceContentMatches(comparison) {
		return SourceComparison{}, fmt.Errorf("%w: imported source digest no longer matches its bytes", ErrInvalid)
	}

	result := SourceComparison{
		Baseline:           publicSource(baseline),
		Comparison:         publicSource(comparison),
		ContentStatus:      "changed",
		BaselineAssertions: make([]SourceAssertionReview, 0),
	}
	if baseline.SHA256 == comparison.SHA256 {
		result.ContentStatus = "unchanged"
	}

	for _, assertion := range s.assertions {
		if assertion.SourceID != baseline.ID {
			continue
		}
		result.TotalBaselineAssertions++
		if len(result.BaselineAssertions) >= MaxSourceComparisonAssertionRows {
			result.BaselineAssertionsCapped = true
			continue
		}
		span, ok := s.spans[assertion.EvidenceSpanID]
		if !ok || span.SourceID != baseline.ID || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(baseline.content) ||
			!utf8.Valid(baseline.content[:span.StartByte]) || !utf8.Valid(baseline.content[:span.EndByte]) || string(baseline.content[span.StartByte:span.EndByte]) != span.Quote {
			result.BaselineAssertions = append(result.BaselineAssertions, SourceAssertionReview{
				AssertionID: assertion.ID, Predicate: assertion.Predicate, Value: assertion.Value, Version: assertion.Version,
				ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil, QuoteStatus: "baseline_span_unavailable",
			})
			continue
		}
		review := SourceAssertionReview{
			AssertionID: assertion.ID, Predicate: assertion.Predicate, Value: assertion.Value, Version: assertion.Version,
			ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil, QuoteByteLength: len(span.Quote),
		}
		if len(span.Quote) > MaxSourceComparisonQuoteBytes {
			review.QuoteStatus = "quote_too_large_to_compare"
			result.BaselineAssertions = append(result.BaselineAssertions, review)
			continue
		}
		review.Quote = span.Quote
		first := bytes.Index(comparison.content, []byte(span.Quote))
		switch {
		case first < 0:
			review.QuoteStatus = "missing"
		case bytes.Index(comparison.content[first+1:], []byte(span.Quote)) >= 0:
			review.QuoteStatus = "repeated"
		default:
			review.QuoteStatus = "unique"
			start := first
			review.ComparisonStartByte = &start
		}
		result.BaselineAssertions = append(result.BaselineAssertions, review)
	}
	return result, nil
}

// PlaceAssertionReviewHold requires an explicit owner action after a changed
// source comparison. The hold is bound to the baseline assertion version and
// both snapshot digests; it does not infer semantic impact from quote matching.
func (s *Store) PlaceAssertionReviewHold(baselineID, comparisonID, assertionID string, assertionVersion int) (AssertionReviewHold, error) {
	if baselineID == comparisonID || assertionVersion < 1 {
		return AssertionReviewHold{}, ErrInvalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	baseline, ok := s.sources[baselineID]
	if !ok {
		return AssertionReviewHold{}, ErrNotFound
	}
	comparison, ok := s.sources[comparisonID]
	if !ok {
		return AssertionReviewHold{}, ErrNotFound
	}
	if !sourceContentMatches(baseline) || !sourceContentMatches(comparison) {
		return AssertionReviewHold{}, fmt.Errorf("%w: imported source digest no longer matches its bytes", ErrInvalid)
	}
	if baseline.SHA256 == comparison.SHA256 {
		return AssertionReviewHold{}, fmt.Errorf("%w: the selected source snapshots have not changed", ErrInvalid)
	}
	assertion, ok := s.assertionByID(assertionID)
	if !ok || assertion.Version != assertionVersion || assertion.OwnerValidation != "accepted_by_owner" {
		return AssertionReviewHold{}, ErrNotFound
	}
	if assertion.SourceID != baseline.ID || assertion.SourceSHA256 != baseline.SHA256 {
		return AssertionReviewHold{}, ErrScope
	}
	if hold, ok := s.activeAssertionReviewHold(assertionID, assertionVersion); ok {
		if hold.BaselineSourceID == baseline.ID && hold.ComparisonSourceID == comparison.ID {
			return hold, nil
		}
		return AssertionReviewHold{}, ErrReviewHoldConflict
	}
	if len(s.assertionReviewHoldEvents) >= MaxAssertionReviewHoldEvents {
		return AssertionReviewHold{}, ErrReviewHoldLimit
	}
	holdID, err := newID("arh")
	if err != nil {
		return AssertionReviewHold{}, fmt.Errorf("create assertion review hold id: %w", err)
	}
	now := time.Now().UTC()
	hold := AssertionReviewHold{
		ID: holdID, AssertionID: assertionID, AssertionVersion: assertionVersion,
		BaselineSourceID: baseline.ID, BaselineSHA256: baseline.SHA256,
		ComparisonSourceID: comparison.ID, ComparisonSHA256: comparison.SHA256,
		Status: "active", HeldAt: now,
	}
	event, err := newAssertionReviewHoldEvent(hold.ID, assertionID, "held", 1, "", now)
	if err != nil {
		return AssertionReviewHold{}, err
	}
	if err := s.appendAssertionReviewHoldHistory(event, hold); err != nil {
		return AssertionReviewHold{}, err
	}
	s.assertionReviewHolds = append(s.assertionReviewHolds, hold)
	s.assertionReviewHoldEvents = append(s.assertionReviewHoldEvents, event)
	return cloneAssertionReviewHold(hold), nil
}

// ReleaseAssertionReviewHold records an explicit owner release. Retrying the
// same release is idempotent and does not append duplicate history.
func (s *Store) ReleaseAssertionReviewHold(assertionID, holdID string, assertionVersion int) (AssertionReviewHold, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := len(s.assertionReviewHolds) - 1; index >= 0; index-- {
		hold := s.assertionReviewHolds[index]
		if hold.ID != holdID || hold.AssertionID != assertionID {
			continue
		}
		if hold.AssertionVersion != assertionVersion {
			return AssertionReviewHold{}, ErrScope
		}
		if hold.Status == "released" {
			return cloneAssertionReviewHold(hold), nil
		}
		if len(s.assertionReviewHoldEvents) >= MaxAssertionReviewHoldEvents {
			return AssertionReviewHold{}, ErrReviewHoldLimit
		}
		previousEventID := ""
		for eventIndex := len(s.assertionReviewHoldEvents) - 1; eventIndex >= 0; eventIndex-- {
			if s.assertionReviewHoldEvents[eventIndex].HoldID == hold.ID {
				previousEventID = s.assertionReviewHoldEvents[eventIndex].ID
				break
			}
		}
		now := time.Now().UTC()
		event, err := newAssertionReviewHoldEvent(hold.ID, assertionID, "released", 2, previousEventID, now)
		if err != nil {
			return AssertionReviewHold{}, err
		}
		hold.Status = "released"
		hold.ReleasedAt = &now
		if err := s.appendAssertionReviewHoldHistory(event, hold); err != nil {
			return AssertionReviewHold{}, err
		}
		s.assertionReviewHolds[index] = hold
		s.assertionReviewHoldEvents = append(s.assertionReviewHoldEvents, event)
		return cloneAssertionReviewHold(hold), nil
	}
	return AssertionReviewHold{}, ErrNotFound
}

func (s *Store) activeAssertionReviewHold(assertionID string, assertionVersion int) (AssertionReviewHold, bool) {
	for index := len(s.assertionReviewHolds) - 1; index >= 0; index-- {
		hold := s.assertionReviewHolds[index]
		if hold.AssertionID == assertionID && hold.AssertionVersion == assertionVersion && hold.Status == "active" {
			return cloneAssertionReviewHold(hold), true
		}
	}
	return AssertionReviewHold{}, false
}

func newAssertionReviewHoldEvent(holdID, assertionID, action string, version int, supersedesEventID string, recordedAt time.Time) (AssertionReviewHoldEvent, error) {
	eventID, err := newID("ahe")
	if err != nil {
		return AssertionReviewHoldEvent{}, fmt.Errorf("create assertion review hold event id: %w", err)
	}
	return AssertionReviewHoldEvent{
		ID: eventID, HoldID: holdID, AssertionID: assertionID, Action: action,
		Version: version, SupersedesEventID: supersedesEventID, RecordedAt: recordedAt,
	}, nil
}

func (s *Store) appendAssertionReviewHoldHistory(event AssertionReviewHoldEvent, hold AssertionReviewHold) error {
	material, err := json.Marshal(struct {
		Event AssertionReviewHoldEvent `json:"event"`
		Hold  AssertionReviewHold      `json:"hold"`
	}{Event: event, Hold: hold})
	if err != nil {
		return fmt.Errorf("encode assertion review hold history: %w", err)
	}
	detail := sha256.Sum256(material)
	s.appendHistory("assertion.review_hold."+event.Action, hold.ID, hex.EncodeToString(detail[:]), event.RecordedAt)
	return nil
}

func cloneAssertionReviewHold(hold AssertionReviewHold) AssertionReviewHold {
	if hold.ReleasedAt != nil {
		releasedAt := *hold.ReleasedAt
		hold.ReleasedAt = &releasedAt
	}
	return hold
}

func sourceContentMatches(source Source) bool {
	digest := sha256.Sum256(source.content)
	return hex.EncodeToString(digest[:]) == source.SHA256 && len(source.content) == source.ByteLength
}

func (s *Store) CreateSpan(sourceID string, startByte, endByte int) (Span, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	source, ok := s.sources[sourceID]
	if !ok {
		return Span{}, ErrNotFound
	}
	if startByte < 0 || endByte <= startByte || endByte > len(source.content) {
		return Span{}, fmt.Errorf("%w: byte range is outside the source", ErrInvalid)
	}
	if !utf8.Valid(source.content[:startByte]) || !utf8.Valid(source.content[:endByte]) {
		return Span{}, fmt.Errorf("%w: byte range must start and end on UTF-8 boundaries", ErrInvalid)
	}
	spanID, err := newID("spn")
	if err != nil {
		return Span{}, fmt.Errorf("create span id: %w", err)
	}
	now := time.Now().UTC()
	span := Span{
		ID:        spanID,
		SourceID:  sourceID,
		StartByte: startByte,
		EndByte:   endByte,
		Quote:     string(source.content[startByte:endByte]),
		CreatedAt: now,
	}
	s.spans[spanID] = span
	detail := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d:%s", source.SHA256, startByte, endByte, span.Quote)))
	s.appendHistory("evidence.span.recorded", spanID, hex.EncodeToString(detail[:]), now)
	return span, nil
}

func (s *Store) AcceptAssertion(input AssertionInput) (Assertion, error) {
	return s.AcceptAssertionWithBeforeRecord(input, nil)
}

// AcceptAssertionWithBeforeRecord validates and builds the accepted assertion,
// then calls beforeRecord while holding the store lock and before recording the
// assertion. If the hook fails, no assertion or version increment is recorded.
// The hook must not call back into this Store.
func (s *Store) AcceptAssertionWithBeforeRecord(input AssertionInput, beforeRecord func(Assertion) error) (Assertion, error) {
	var err error
	input.Predicate, err = normalizeRequiredText(input.Predicate, 120)
	if err != nil {
		return Assertion{}, fmt.Errorf("predicate: %w", err)
	}
	input.Value, err = normalizeRequiredText(input.Value, 1000)
	if err != nil {
		return Assertion{}, fmt.Errorf("value: %w", err)
	}
	input.ProjectID, err = normalizeLabel(input.ProjectID, 160)
	if err != nil {
		return Assertion{}, fmt.Errorf("project id: %w", err)
	}
	input.AgreementID, err = normalizeLabel(input.AgreementID, 160)
	if err != nil {
		return Assertion{}, fmt.Errorf("agreement id: %w", err)
	}
	input.SupersedesAssertionID, err = normalizeLabel(input.SupersedesAssertionID, 128)
	if err != nil {
		return Assertion{}, fmt.Errorf("supersedes assertion id: %w", err)
	}
	if err := validateDateWindow(input.ValidFrom, input.ValidUntil); err != nil {
		return Assertion{}, err
	}
	assertionID, err := newID("ast")
	if err != nil {
		return Assertion{}, fmt.Errorf("create assertion id: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	span, ok := s.spans[input.SpanID]
	if !ok {
		return Assertion{}, ErrNotFound
	}
	source, ok := s.sources[span.SourceID]
	if !ok {
		return Assertion{}, ErrNotFound
	}
	projectID := input.ProjectID
	if projectID == "" {
		projectID = source.ProjectID
	}
	if source.ProjectID != "" && projectID != "" && source.ProjectID != projectID {
		return Assertion{}, ErrScope
	}
	agreementID := input.AgreementID
	if agreementID == "" {
		agreementID = source.AgreementID
	}
	if source.AgreementID != "" && agreementID != "" && source.AgreementID != agreementID {
		return Assertion{}, ErrScope
	}
	if input.SupersedesAssertionID != "" {
		target, ok := s.assertionByID(input.SupersedesAssertionID)
		if !ok {
			return Assertion{}, ErrNotFound
		}
		if assertionScope(target) != (AssertionScope{ProjectID: projectID, AgreementID: agreementID}) || !strings.EqualFold(target.Predicate, input.Predicate) {
			return Assertion{}, ErrScope
		}
	}
	versionKey := assertionVersionKey{
		ProjectID: projectID, AgreementID: agreementID, Predicate: strings.ToLower(input.Predicate),
	}
	nextVersion := s.versions[versionKey] + 1
	assertion := Assertion{
		ID:                  assertionID,
		ProjectID:           projectID,
		AgreementID:         agreementID,
		Predicate:           input.Predicate,
		Value:               input.Value,
		Version:             nextVersion,
		ValidFrom:           input.ValidFrom,
		ValidUntil:          input.ValidUntil,
		SupersedesAssertion: input.SupersedesAssertionID,
		OwnerValidation:     "accepted_by_owner",
		EvidenceSpanID:      span.ID,
		SourceID:            source.ID,
		SourceSHA256:        source.SHA256,
		RecordedAt:          time.Now().UTC(),
	}
	assertionBytes, err := json.Marshal(assertion)
	if err != nil {
		return Assertion{}, fmt.Errorf("encode assertion digest: %w", err)
	}
	detail := sha256.Sum256(assertionBytes)
	if beforeRecord != nil {
		if err := beforeRecord(assertion); err != nil {
			return Assertion{}, fmt.Errorf("%w: %v", ErrAssertionAcceptanceHook, err)
		}
	}
	s.versions[versionKey] = nextVersion
	s.assertions = append(s.assertions, assertion)
	s.appendHistory("assertion.accepted_by_owner", assertion.ID, hex.EncodeToString(detail[:]), assertion.RecordedAt)
	return assertion, nil
}

// RetractAssertion removes the selected assertion version from current authority
// while retaining the assertion and its source evidence for history. Repeating
// the same version-bound retraction returns the original event without appending
// another history entry.
func (s *Store) RetractAssertion(assertionID string, assertionVersion int) (AssertionRetraction, error) {
	if strings.TrimSpace(assertionID) == "" || assertionVersion < 1 {
		return AssertionRetraction{}, fmt.Errorf("%w: assertion id and positive version are required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retractAssertionLocked(assertionID, assertionVersion)
}

// RetractAssertionIfCurrent appends a retraction only if the exact accepted
// assertion and its retained source bytes still match the digests reviewed by
// the caller. The comparisons and append share the store lock.
func (s *Store) RetractAssertionIfCurrent(assertionID string, assertionVersion int, assertionSHA256, sourceSHA256 string) (AssertionRetraction, error) {
	if strings.TrimSpace(assertionID) == "" || assertionVersion < 1 ||
		!validSHA256(assertionSHA256) || assertionSHA256 != strings.ToLower(assertionSHA256) ||
		!validSHA256(sourceSHA256) || sourceSHA256 != strings.ToLower(sourceSHA256) {
		return AssertionRetraction{}, fmt.Errorf("%w: assertion id, positive version, and canonical SHA-256 digests are required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	assertion, ok := s.assertionByID(assertionID)
	if !ok {
		return AssertionRetraction{}, ErrNotFound
	}
	if assertion.Version != assertionVersion {
		return AssertionRetraction{}, ErrAssertionVersionConflict
	}
	assertionBytes, err := json.Marshal(assertion)
	if err != nil {
		return AssertionRetraction{}, fmt.Errorf("encode current assertion digest: %w", err)
	}
	assertionDigest := sha256.Sum256(assertionBytes)
	source, sourceExists := s.sources[assertion.SourceID]
	if !sourceExists || source.ExtractionState != "extracted" || source.SHA256 != assertion.SourceSHA256 || source.SHA256 != sourceSHA256 ||
		source.ByteLength != len(source.content) {
		return AssertionRetraction{}, ErrAssertionRetractionPrecondition
	}
	currentSourceDigest := sha256.Sum256(source.content)
	if hex.EncodeToString(assertionDigest[:]) != assertionSHA256 || hex.EncodeToString(currentSourceDigest[:]) != sourceSHA256 {
		return AssertionRetraction{}, ErrAssertionRetractionPrecondition
	}
	return s.retractAssertionLocked(assertionID, assertionVersion)
}

// retractAssertionLocked appends one hash-linked event; callers hold s.mu.
func (s *Store) retractAssertionLocked(assertionID string, assertionVersion int) (AssertionRetraction, error) {
	assertion, ok := s.assertionByID(assertionID)
	if !ok {
		return AssertionRetraction{}, ErrNotFound
	}
	if assertion.Version != assertionVersion {
		return AssertionRetraction{}, ErrAssertionVersionConflict
	}
	for _, retraction := range s.assertionRetractions {
		if retraction.AssertionID == assertionID {
			return retraction, nil
		}
	}
	if len(s.assertionRetractions) >= MaxAssertionRetractions {
		return AssertionRetraction{}, ErrAssertionRetractionLimit
	}
	retraction := AssertionRetraction{
		AssertionID: assertionID, AssertionVersion: assertionVersion, RetractedAt: time.Now().UTC(),
	}
	encoded, err := json.Marshal(retraction)
	if err != nil {
		return AssertionRetraction{}, fmt.Errorf("encode assertion retraction digest: %w", err)
	}
	detail := sha256.Sum256(encoded)
	s.appendHistory("assertion.retracted", assertionID, hex.EncodeToString(detail[:]), retraction.RetractedAt)
	s.assertionRetractions = append(s.assertionRetractions, retraction)
	return retraction, nil
}

func (s *Store) Overview() Overview {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := Overview{
		Sources:                   make([]Source, 0, len(s.sources)),
		Spans:                     make([]Span, 0, len(s.spans)),
		Assertions:                append(make([]Assertion, 0, len(s.assertions)), s.assertions...),
		AssertionRetractions:      append(make([]AssertionRetraction, 0, len(s.assertionRetractions)), s.assertionRetractions...),
		AssertionResolutionEvents: cloneAssertionResolutionEvents(s.assertionResolutionEvents),
		SourceLineage:             make([]SourceLineage, 0, len(s.sourceLineage)),
		SourceLineageEvents:       append(make([]SourceLineageEvent, 0, len(s.sourceLineageEvents)), s.sourceLineageEvents...),
		AssertionReviewHolds:      make([]AssertionReviewHold, 0, len(s.assertionReviewHolds)),
		AssertionReviewHoldEvents: append(make([]AssertionReviewHoldEvent, 0, len(s.assertionReviewHoldEvents)), s.assertionReviewHoldEvents...),
		History:                   append(make([]HistoryEvent, 0, len(s.history)), s.history...),
	}
	activeAssertions := assertionsExcludingRetractions(result.Assertions, result.AssertionRetractions)
	result.Conflicts = assertionConflicts(activeAssertions)
	for _, source := range s.sources {
		result.Sources = append(result.Sources, publicSource(source))
	}
	for _, span := range s.spans {
		result.Spans = append(result.Spans, span)
	}
	for _, lineage := range s.sourceLineage {
		result.SourceLineage = append(result.SourceLineage, lineage)
	}
	for _, hold := range s.assertionReviewHolds {
		result.AssertionReviewHolds = append(result.AssertionReviewHolds, cloneAssertionReviewHold(hold))
	}
	sort.Slice(result.Sources, func(i, j int) bool { return result.Sources[i].CreatedAt.After(result.Sources[j].CreatedAt) })
	sort.Slice(result.Spans, func(i, j int) bool { return result.Spans[i].CreatedAt.Before(result.Spans[j].CreatedAt) })
	sort.Slice(result.SourceLineage, func(i, j int) bool { return result.SourceLineage[i].SourceID < result.SourceLineage[j].SourceID })
	sort.SliceStable(result.AssertionReviewHolds, func(i, j int) bool {
		return result.AssertionReviewHolds[i].HeldAt.Before(result.AssertionReviewHolds[j].HeldAt)
	})
	return result
}

// WithCurrentAcceptedAssertionScopeProof validates one exact accepted
// assertion and holds the store read lock for the full callback. The callback
// may write to the execution ledger, but must not call back into this Store.
// This ordering keeps assertion acceptance/retraction/hold writes from racing
// a source-scope classification commit.
func (s *Store) WithCurrentAcceptedAssertionScopeProof(assertionID string, version int, asOf time.Time, fn func(CurrentAssertionScopeProof) error) error {
	if s == nil || strings.TrimSpace(assertionID) == "" || version < 1 || fn == nil {
		return ErrInvalid
	}
	return s.WithAssertionScopeProofChecksAndCurrentAssertion(nil, assertionID, version, asOf, func(_ []AssertionScopeProofCheck, proof CurrentAssertionScopeProof) error {
		return fn(proof)
	})
}

// WithAssertionScopeProofChecks revalidates each persisted proof reference
// under one read lock, then holds that lock through fn. Invalid references are
// returned as opaque reason codes so the caller can append durable
// invalidations before making any scope-dependent decision.
func (s *Store) WithAssertionScopeProofChecks(refs []CurrentAssertionScopeProof, asOf time.Time, fn func([]AssertionScopeProofCheck) error) error {
	if fn == nil {
		return ErrInvalid
	}
	return s.WithAssertionScopeProofChecksAndCurrentAssertion(refs, "", 0, asOf, func(checks []AssertionScopeProofCheck, _ CurrentAssertionScopeProof) error {
		return fn(checks)
	})
}

// WithAssertionScopeProofChecksAndCurrentAssertion performs stale-receipt
// checks and validates an optional new assertion proof under one read lock.
// The callback may persist invalidations/classification receipts but must not
// re-enter this Store.
func (s *Store) WithAssertionScopeProofChecksAndCurrentAssertion(refs []CurrentAssertionScopeProof, assertionID string, version int, asOf time.Time, fn func([]AssertionScopeProofCheck, CurrentAssertionScopeProof) error) error {
	if s == nil || fn == nil || len(refs) > 500 || (assertionID == "") != (version == 0) {
		return ErrInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	checks := make([]AssertionScopeProofCheck, 0, len(refs))
	for _, reference := range refs {
		proof, reason, found := s.currentAssertionScopeProofLocked(reference.AssertionID, reference.AssertionVersion, asOf)
		if !found {
			reason = "assertion_missing"
		} else if reason == "" && proof != reference {
			reason = scopeProofReferenceMismatch(proof, reference)
		}
		checks = append(checks, AssertionScopeProofCheck{Reference: reference, Current: reason == "", Reason: reason})
	}
	var selected CurrentAssertionScopeProof
	if assertionID != "" {
		proof, reason, found := s.currentAssertionScopeProofLocked(assertionID, version, asOf)
		if !found {
			return ErrScopeProofAssertionNotFound
		}
		if reason != "" {
			return fmt.Errorf("%w: %s", ErrScopeProofNotCurrent, reason)
		}
		selected = proof
	}
	return fn(checks, selected)
}

func (s *Store) currentAssertionScopeProofLocked(assertionID string, version int, asOf time.Time) (CurrentAssertionScopeProof, string, bool) {
	var assertion Assertion
	assertionMatches := 0
	for _, candidate := range s.assertions {
		if candidate.ID == assertionID {
			assertion = candidate
			assertionMatches++
		}
	}
	if assertionMatches == 0 {
		return CurrentAssertionScopeProof{}, "assertion_missing", false
	}
	if assertionMatches != 1 || assertion.Version != version || assertion.OwnerValidation != "accepted_by_owner" {
		return CurrentAssertionScopeProof{}, "assertion_mismatch", true
	}
	if assertion.ProjectID == "" {
		return CurrentAssertionScopeProof{}, "scope_mismatch", true
	}
	for _, retraction := range s.assertionRetractions {
		if retraction.AssertionID == assertion.ID && retraction.AssertionVersion == assertion.Version {
			return CurrentAssertionScopeProof{}, "assertion_retracted", true
		}
	}
	for _, hold := range s.assertionReviewHolds {
		if hold.AssertionID == assertion.ID && hold.AssertionVersion == assertion.Version && hold.Status == "active" {
			return CurrentAssertionScopeProof{}, "assertion_held", true
		}
	}
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	current, conflict := CurrentAssertionsForDateInScope(
		s.assertions,
		AssertionScope{ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID},
		assertion.Predicate,
		asOf,
		s.assertionRetractions,
	)
	if conflict {
		return CurrentAssertionScopeProof{}, "assertion_conflict", true
	}
	isCurrent := false
	for _, candidate := range current {
		if candidate.ID == assertion.ID && candidate.Version == assertion.Version {
			isCurrent = true
			break
		}
	}
	if !isCurrent {
		return CurrentAssertionScopeProof{}, "assertion_not_current", true
	}
	source, sourceExists := s.sources[assertion.SourceID]
	if !sourceExists {
		return CurrentAssertionScopeProof{}, "source_missing", true
	}
	if source.ExtractionState != "extracted" || source.SHA256 != assertion.SourceSHA256 || source.ByteLength != len(source.content) {
		return CurrentAssertionScopeProof{}, "source_mismatch", true
	}
	sourceDigest := sha256.Sum256(source.content)
	if hex.EncodeToString(sourceDigest[:]) != source.SHA256 ||
		(source.ProjectID != "" && source.ProjectID != assertion.ProjectID) ||
		(source.AgreementID != "" && source.AgreementID != assertion.AgreementID) {
		return CurrentAssertionScopeProof{}, "source_mismatch", true
	}
	span, spanExists := s.spans[assertion.EvidenceSpanID]
	if !spanExists || span.SourceID != source.ID || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(source.content) ||
		!utf8.ValidString(span.Quote) || !bytes.Equal(source.content[span.StartByte:span.EndByte], []byte(span.Quote)) {
		return CurrentAssertionScopeProof{}, "span_mismatch", true
	}
	assertionBytes, err := json.Marshal(assertion)
	if err != nil {
		return CurrentAssertionScopeProof{}, "assertion_mismatch", true
	}
	assertionDigest := sha256.Sum256(assertionBytes)
	spanDigest := sha256.Sum256([]byte(span.Quote))
	return CurrentAssertionScopeProof{
		AssertionID: assertion.ID, AssertionVersion: assertion.Version, AssertionSHA256: hex.EncodeToString(assertionDigest[:]),
		ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID,
		SourceID: source.ID, SourceSHA256: source.SHA256,
		SpanID: span.ID, SpanStartByte: span.StartByte, SpanEndByte: span.EndByte, SpanSHA256: hex.EncodeToString(spanDigest[:]),
		ValidFrom: assertion.ValidFrom, ValidUntil: assertion.ValidUntil,
	}, "", true
}

func scopeProofReferenceMismatch(current, reference CurrentAssertionScopeProof) string {
	switch {
	case current.AssertionID != reference.AssertionID || current.AssertionVersion != reference.AssertionVersion || current.AssertionSHA256 != reference.AssertionSHA256:
		return "assertion_mismatch"
	case current.ProjectID != reference.ProjectID || current.AgreementID != reference.AgreementID:
		return "scope_mismatch"
	case current.SourceID != reference.SourceID || current.SourceSHA256 != reference.SourceSHA256:
		return "source_mismatch"
	case current.SpanID != reference.SpanID || current.SpanStartByte != reference.SpanStartByte || current.SpanEndByte != reference.SpanEndByte || current.SpanSHA256 != reference.SpanSHA256:
		return "span_mismatch"
	case current.ValidFrom != reference.ValidFrom || current.ValidUntil != reference.ValidUntil:
		return "assertion_mismatch"
	default:
		return "assertion_mismatch"
	}
}

func assertionsExcludingRetractions(assertions []Assertion, retractions []AssertionRetraction) []Assertion {
	retracted := make(map[string]map[int]struct{}, len(retractions))
	for _, retraction := range retractions {
		if retraction.AssertionID == "" || retraction.AssertionVersion < 1 {
			continue
		}
		versions := retracted[retraction.AssertionID]
		if versions == nil {
			versions = make(map[int]struct{})
			retracted[retraction.AssertionID] = versions
		}
		versions[retraction.AssertionVersion] = struct{}{}
	}
	active := make([]Assertion, 0, len(assertions))
	for _, assertion := range assertions {
		if versions, ok := retracted[assertion.ID]; ok {
			_, versionMatches := versions[assertion.Version]
			if assertion.Version > 0 && versionMatches {
				continue
			}
		}
		active = append(active, assertion)
	}
	return active
}

func (s *Store) assertionByID(assertionID string) (Assertion, bool) {
	for _, assertion := range s.assertions {
		if assertion.ID == assertionID {
			return assertion, true
		}
	}
	return Assertion{}, false
}

func assertionScope(assertion Assertion) AssertionScope {
	return AssertionScope{ProjectID: assertion.ProjectID, AgreementID: assertion.AgreementID}
}

func sourceScope(source Source) AssertionScope {
	return AssertionScope{ProjectID: source.ProjectID, AgreementID: source.AgreementID}
}

func assertionScopeLabel(scope AssertionScope) string {
	if scope.ProjectID == "" && scope.AgreementID == "" {
		return "owner-context"
	}
	if scope.ProjectID == "" {
		return scope.AgreementID
	}
	if scope.AgreementID == "" {
		return "project: " + scope.ProjectID
	}
	return "project: " + scope.ProjectID + " / agreement: " + scope.AgreementID
}

func assertionConflicts(assertions []Assertion) []AssertionConflict {
	conflicts := make([]AssertionConflict, 0)
	for firstIndex := 0; firstIndex < len(assertions); firstIndex++ {
		first := assertions[firstIndex]
		for secondIndex := firstIndex + 1; secondIndex < len(assertions); secondIndex++ {
			second := assertions[secondIndex]
			scope := assertionScope(first)
			if scope != assertionScope(second) || !strings.EqualFold(first.Predicate, second.Predicate) || assertionValuesEqual(first.Value, second.Value) {
				continue
			}
			from, until, overlaps := overlappingValidity(first, second)
			if !overlaps || assertionSupersedes(assertions, first.ID, second.ID) || assertionSupersedes(assertions, second.ID, first.ID) {
				continue
			}
			claims := []ConflictClaim{
				{AssertionID: first.ID, Version: first.Version, Value: first.Value, SourceID: first.SourceID, ValidFrom: first.ValidFrom, ValidUntil: first.ValidUntil},
				{AssertionID: second.ID, Version: second.Version, Value: second.Value, SourceID: second.SourceID, ValidFrom: second.ValidFrom, ValidUntil: second.ValidUntil},
			}
			sort.Slice(claims, func(i, j int) bool { return claims[i].AssertionID < claims[j].AssertionID })
			conflicts = append(conflicts, AssertionConflict{
				ProjectID: scope.ProjectID, AgreementID: scope.AgreementID,
				Scope: assertionScopeLabel(scope), Predicate: first.Predicate, OverlapFrom: from, OverlapUntil: until, Claims: claims,
			})
		}
	}
	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].Scope != conflicts[j].Scope {
			return conflicts[i].Scope < conflicts[j].Scope
		}
		if !strings.EqualFold(conflicts[i].Predicate, conflicts[j].Predicate) {
			return strings.ToLower(conflicts[i].Predicate) < strings.ToLower(conflicts[j].Predicate)
		}
		if conflicts[i].OverlapFrom != conflicts[j].OverlapFrom {
			return conflicts[i].OverlapFrom < conflicts[j].OverlapFrom
		}
		return conflicts[i].Claims[0].AssertionID < conflicts[j].Claims[0].AssertionID
	})
	return conflicts
}

func overlappingValidity(first, second Assertion) (from, until string, overlaps bool) {
	from = first.ValidFrom
	if second.ValidFrom > from {
		from = second.ValidFrom
	}
	until = first.ValidUntil
	if until == "" || (second.ValidUntil != "" && second.ValidUntil < until) {
		until = second.ValidUntil
	}
	if from != "" && until != "" && from >= until {
		return "", "", false
	}
	return from, until, true
}

func assertionValuesEqual(first, second string) bool {
	return strings.TrimSpace(first) == strings.TrimSpace(second)
}

// CurrentAssertionsForDate returns unsuperseded assertions in one scope and predicate for date.
// Validity uses half-open date intervals: the start is included and the end is excluded.
// The conflict result is true when those current assertions contain distinct values.
func CurrentAssertionsForDate(assertions []Assertion, scope, predicate string, date time.Time, retractions []AssertionRetraction) ([]Assertion, bool) {
	assertionScope := AssertionScope{AgreementID: scope}
	if scope == "owner-context" {
		assertionScope = AssertionScope{}
	}
	return CurrentAssertionsForDateInScope(assertions, assertionScope, predicate, date, retractions)
}

// CurrentAssertionsForDateInScope returns unsuperseded assertions for one
// explicit project/agreement scope, predicate, and date.
func CurrentAssertionsForDateInScope(assertions []Assertion, scope AssertionScope, predicate string, date time.Time, retractions []AssertionRetraction) ([]Assertion, bool) {
	dateValue := date.Format("2006-01-02")
	active := assertionsExcludingRetractions(assertions, retractions)
	currentScope := make([]Assertion, 0, len(active))
	for _, assertion := range active {
		if assertionScope(assertion) == scope && strings.EqualFold(assertion.Predicate, predicate) &&
			(assertion.ValidFrom == "" || dateValue >= assertion.ValidFrom) &&
			(assertion.ValidUntil == "" || dateValue < assertion.ValidUntil) {
			currentScope = append(currentScope, assertion)
		}
	}
	current := make([]Assertion, 0, len(currentScope))
	for _, candidate := range currentScope {
		superseded := false
		for _, possibleSuccessor := range currentScope {
			if possibleSuccessor.ID != candidate.ID && assertionSupersedes(active, possibleSuccessor.ID, candidate.ID) {
				superseded = true
				break
			}
		}
		if !superseded {
			current = append(current, candidate)
		}
	}
	values := make([]string, 0, len(current))
	conflict := false
	for _, assertion := range current {
		seen := false
		for _, value := range values {
			if assertionValuesEqual(assertion.Value, value) {
				seen = true
				break
			}
		}
		if !seen {
			values = append(values, assertion.Value)
		}
		if len(values) > 1 {
			conflict = true
		}
	}
	return current, conflict
}

func assertionSupersedes(assertions []Assertion, supersedingID, targetID string) bool {
	byID := make(map[string]Assertion, len(assertions))
	for _, assertion := range assertions {
		byID[assertion.ID] = assertion
	}
	current, ok := byID[supersedingID]
	if !ok {
		return false
	}
	seen := map[string]struct{}{supersedingID: {}}
	for current.SupersedesAssertion != "" {
		predecessorID := current.SupersedesAssertion
		if _, repeated := seen[predecessorID]; repeated {
			return false
		}
		predecessor, exists := byID[predecessorID]
		if !exists || !assertionChainCompatible(current, predecessor) {
			return false
		}
		if predecessorID == targetID {
			return true
		}
		seen[predecessorID] = struct{}{}
		current = predecessor
	}
	return false
}

func assertionChainCompatible(successor, predecessor Assertion) bool {
	return assertionScope(successor) == assertionScope(predecessor) &&
		strings.EqualFold(successor.Predicate, predecessor.Predicate)
}

func (s *Store) appendHistory(kind, entityID, detailDigest string, occurredAt time.Time) {
	sequence := uint64(len(s.history) + 1)
	previousHash := s.lastHash
	material := fmt.Sprintf("%d\n%s\n%s\n%s\n%s\n%s", sequence, kind, entityID, detailDigest, occurredAt.UTC().Format(time.RFC3339Nano), previousHash)
	digest := sha256.Sum256([]byte(material))
	event := HistoryEvent{
		Sequence:     sequence,
		Kind:         kind,
		EntityID:     entityID,
		DetailDigest: detailDigest,
		OccurredAt:   occurredAt,
		PreviousHash: previousHash,
		Hash:         hex.EncodeToString(digest[:]),
	}
	s.history = append(s.history, event)
	s.lastHash = event.Hash
}

func normalizeFilename(filename string) (string, string, error) {
	filename = strings.TrimSpace(filename)
	if filename == "" || !utf8.ValidString(filename) || strings.ContainsAny(filename, "\\/:\x00") || strings.Contains(filename, "..") {
		return "", "", fmt.Errorf("%w: provide a plain .txt or .md filename", ErrInvalid)
	}
	if path.Base(filename) != filename || filepath.Base(filename) != filename || len(filename) > 200 {
		return "", "", fmt.Errorf("%w: filename must not contain a path", ErrInvalid)
	}
	for _, r := range filename {
		if unicode.IsControl(r) {
			return "", "", fmt.Errorf("%w: filename contains a control character", ErrInvalid)
		}
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".txt":
		return filename, "text/plain; charset=utf-8", nil
	case ".md", ".markdown":
		return filename, "text/markdown; charset=utf-8", nil
	default:
		return "", "", fmt.Errorf("%w: only .txt and .md sources are accepted", ErrInvalid)
	}
}

func normalizeLabel(value string, maxBytes int) (string, error) {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) || len(value) > maxBytes {
		return "", ErrInvalid
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", ErrInvalid
		}
	}
	return value, nil
}

func normalizeRequiredText(value string, maxBytes int) (string, error) {
	value, err := normalizeLabel(value, maxBytes)
	if err != nil || value == "" {
		return "", ErrInvalid
	}
	return value, nil
}

func validateDateWindow(from, until string) error {
	var fromDate, untilDate time.Time
	var err error
	if from != "" {
		fromDate, err = time.Parse("2006-01-02", from)
		if err != nil || fromDate.Format("2006-01-02") != from {
			return fmt.Errorf("%w: valid-from must be YYYY-MM-DD", ErrInvalid)
		}
	}
	if until != "" {
		untilDate, err = time.Parse("2006-01-02", until)
		if err != nil || untilDate.Format("2006-01-02") != until {
			return fmt.Errorf("%w: valid-until must be YYYY-MM-DD", ErrInvalid)
		}
	}
	if !fromDate.IsZero() && !untilDate.IsZero() && !untilDate.After(fromDate) {
		return fmt.Errorf("%w: valid-until must be after valid-from (exclusive end)", ErrInvalid)
	}
	return nil
}

func publicSource(source Source) Source {
	source.content = nil
	source.Origin = cloneSourceOrigin(source.Origin)
	return source
}

func cloneSourceOrigin(origin *SourceOrigin) *SourceOrigin {
	if origin == nil {
		return nil
	}
	copy := *origin
	return &copy
}

func newID(prefix string) (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(value[:]), nil
}
