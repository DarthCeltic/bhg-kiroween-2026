// Package dream provides a bounded, proposal-only synthetic review cycle.
package dream

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const (
	SyntheticFixtureID         = "dream-synthetic-agreement-v1"
	MaxSessionProposals        = 16
	MaxModelProposalEditEvents = 32

	StatePending  = "pending_owner_review"
	StateAccepted = "accepted_as_proposal"
	StateRejected = "rejected_as_proposal"
)

var (
	ErrInvalidRequest   = errors.New("invalid Dream proposal request")
	ErrNotFound         = errors.New("Dream proposal not found")
	ErrDecisionConflict = errors.New("Dream proposal decision conflicts with its current state")
	ErrStaleReview      = errors.New("Dream proposal review is stale")
	ErrSessionFull      = errors.New("Dream proposal session limit reached")
	ErrEditLimit        = errors.New("Dream proposal edit history limit reached")
)

// Evidence is the exact synthetic accepted assertion and source span used by
// this demonstrator. The source text itself is intentionally not retained in
// the proposal; only the selected quote is displayed.
type Evidence struct {
	FixtureID        string    `json:"fixture_id"`
	SourceID         string    `json:"source_id"`
	SourceFilename   string    `json:"source_filename"`
	SourceSHA256     string    `json:"source_sha256"`
	SourceByteLength int       `json:"source_byte_length"`
	AssertionID      string    `json:"assertion_id"`
	AssertionVersion int       `json:"assertion_version"`
	OwnerValidation  string    `json:"owner_validation"`
	Predicate        string    `json:"predicate"`
	Value            string    `json:"value"`
	EffectiveDate    string    `json:"effective_date"`
	SpanID           string    `json:"span_id"`
	StartByte        int       `json:"start_byte"`
	EndByte          int       `json:"end_byte"`
	Quote            string    `json:"quote"`
	RecordedAt       time.Time `json:"recorded_at"`
}

// Proposal is an owner-review prompt bound to one immutable synthetic source
// version and one accepted synthetic assertion version. Accepting it records
// only a proposal decision; it never creates a trusted fact.
type Proposal struct {
	ID string `json:"id"`
	// ReviewSHA256 binds the immutable owner-visible proposal and evidence to one review version.
	ReviewSHA256    string          `json:"review_sha256"`
	Candidate       string          `json:"candidate"`
	Uncertainty     string          `json:"uncertainty"`
	Evidence        Evidence        `json:"evidence"`
	State           string          `json:"state"`
	DecisionAt      *time.Time      `json:"decision_at,omitempty"`
	DecisionHistory []DecisionEvent `json:"decision_history"`
	CreatedAt       time.Time       `json:"created_at"`
	SessionOnly     bool            `json:"session_only"`
	ProposalOnly    bool            `json:"proposal_only"`
}

// DecisionEvent is an append-only receipt retained with a proposal. It records
// the exact review binding and explicit owner choice; privatepersonal storage
// remains an unqualified synthetic candidate, not tamper-resistant audit.
type DecisionEvent struct {
	ProposalID   string    `json:"proposal_id"`
	Sequence     int       `json:"sequence"`
	Decision     string    `json:"decision"`
	ReviewSHA256 string    `json:"review_sha256"`
	OccurredAt   time.Time `json:"occurred_at"`
	SessionOnly  bool      `json:"session_only"`
	ProposalOnly bool      `json:"proposal_only"`
}

// ModelProposalCandidate is an untrusted result from the local learning plane.
// The cycle independently checks the exact synthetic source and quote span
// before retaining it for owner review.
type ModelProposalCandidate struct {
	Predicate        string
	Value            string
	ValueCheckStatus string
	Quote            string
	StartByte        int
	EndByte          int
	SourceID         string
	SourceSHA256     string
	ModelName        string
	ModelDigest      string
	Status           string
}

// ModelProposal records an untrusted local-model candidate. It remains
// proposal-only even when an injected synthetic repository preserves it.
type ModelProposal struct {
	ID string `json:"id"`
	// ReviewSHA256 binds the immutable proposal, source span, and model identity to one review version.
	ReviewSHA256             string                   `json:"review_sha256"`
	Predicate                string                   `json:"predicate"`
	Value                    string                   `json:"value"`
	ValueCheckStatus         string                   `json:"value_check_status"`
	Quote                    string                   `json:"quote"`
	StartByte                int                      `json:"start_byte"`
	EndByte                  int                      `json:"end_byte"`
	SourceID                 string                   `json:"source_id"`
	SourceFilename           string                   `json:"source_filename"`
	SourceSHA256             string                   `json:"source_sha256"`
	SourceByteLength         int                      `json:"source_byte_length"`
	ModelName                string                   `json:"model_name"`
	ModelDigest              string                   `json:"model_digest"`
	ModelQualificationStatus string                   `json:"model_qualification_status"`
	State                    string                   `json:"state"`
	DecisionAt               *time.Time               `json:"decision_at,omitempty"`
	DecisionHistory          []DecisionEvent          `json:"decision_history"`
	EditHistory              []ModelProposalEditEvent `json:"edit_history"`
	CreatedAt                time.Time                `json:"created_at"`
	SessionOnly              bool                     `json:"session_only"`
	ProposalOnly             bool                     `json:"proposal_only"`
}

// ModelProposalEditEvent is an append-only receipt for one owner revision.
// It does not establish trusted context, including when synthetically stored.
type ModelProposalEditEvent struct {
	ProposalID               string    `json:"proposal_id"`
	Sequence                 int       `json:"sequence"`
	PreviousReviewSHA256     string    `json:"previous_review_sha256"`
	PreviousPredicate        string    `json:"previous_predicate"`
	PreviousValue            string    `json:"previous_value"`
	PreviousValueCheckStatus string    `json:"previous_value_check_status"`
	ReviewSHA256             string    `json:"review_sha256"`
	Predicate                string    `json:"predicate"`
	Value                    string    `json:"value"`
	ValueCheckStatus         string    `json:"value_check_status"`
	OccurredAt               time.Time `json:"occurred_at"`
	SessionOnly              bool      `json:"session_only"`
	ProposalOnly             bool      `json:"proposal_only"`
}

// Effects reports the effects of one Dream action. Local inference may set
// ModelCalled while trusted-state and external-operation fields remain false.
type Effects struct {
	TrustedMemoryChanged       bool `json:"trusted_memory_changed"`
	PolicyChanged              bool `json:"policy_changed"`
	ApprovalChanged            bool `json:"approval_changed"`
	OperationCreated           bool `json:"operation_created"`
	ExternalOperationAttempted bool `json:"external_operation_attempted"`
	ModelCalled                bool `json:"model_called"`
}

// Cycle owns bounded synthetic proposal records. Its default is process-only;
// an injected repository may preserve proposal history without restoring
// grants or creating trusted facts.
type Cycle struct {
	mu             sync.Mutex
	proposals      map[string]Proposal
	order          []string
	modelProposals map[string]ModelProposal
	modelOrder     []string
	repository     Repository
	storeID        string
	revision       uint64
	persistence    string
}

func NewCycle() *Cycle {
	return &Cycle{
		proposals:      make(map[string]Proposal),
		modelProposals: make(map[string]ModelProposal),
		persistence:    PersistenceSessionOnly,
	}
}

// NewCycleWithRepository restores exact proposal and decision history from an
// injected repository. It never restores model grants or authorizes inference.
func NewCycleWithRepository(ctx context.Context, repository Repository) (*Cycle, error) {
	if ctx == nil || repository == nil {
		return nil, ErrRepositoryUnavailable
	}
	snapshot, err := repository.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	if snapshot.Persistence != repository.PersistenceMode() || ValidateCycleSnapshot(snapshot) != nil {
		return nil, ErrSnapshotCorrupt
	}
	cycle := NewCycle()
	cycle.repository = repository
	cycle.installSnapshot(snapshot)
	return cycle, nil
}

// PersistenceMode reports whether this cycle is volatile or uses the
// explicitly unqualified synthetic privatepersonal candidate.
func (c *Cycle) PersistenceMode() string {
	if c == nil {
		return "unavailable"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.persistence == "" {
		return "unavailable"
	}
	return c.persistence
}

// Snapshot returns a deep copy of current proposal-only state.
func (c *Cycle) Snapshot() CycleSnapshot {
	if c == nil {
		return CycleSnapshot{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

func (c *Cycle) sessionOnly() bool {
	return c.persistence == PersistenceSessionOnly
}

func (c *Cycle) snapshotLocked() CycleSnapshot {
	snapshot := CycleSnapshot{
		SchemaVersion: CycleSnapshotSchemaVersion, StoreID: c.storeID, Revision: c.revision,
		Persistence: c.persistence, Proposals: make([]Proposal, 0, len(c.order)),
		ModelProposals: make([]ModelProposal, 0, len(c.modelOrder)),
	}
	for _, id := range c.order {
		snapshot.Proposals = append(snapshot.Proposals, cloneProposal(c.proposals[id]))
	}
	for _, id := range c.modelOrder {
		snapshot.ModelProposals = append(snapshot.ModelProposals, cloneModelProposal(c.modelProposals[id]))
	}
	return snapshot
}

func (c *Cycle) installSnapshot(snapshot CycleSnapshot) {
	c.storeID = snapshot.StoreID
	c.revision = snapshot.Revision
	c.persistence = snapshot.Persistence
	c.proposals = make(map[string]Proposal, len(snapshot.Proposals))
	c.order = make([]string, 0, len(snapshot.Proposals))
	for _, proposal := range snapshot.Proposals {
		c.proposals[proposal.ID] = cloneProposal(proposal)
		c.order = append(c.order, proposal.ID)
	}
	c.modelProposals = make(map[string]ModelProposal, len(snapshot.ModelProposals))
	c.modelOrder = make([]string, 0, len(snapshot.ModelProposals))
	for _, proposal := range snapshot.ModelProposals {
		c.modelProposals[proposal.ID] = cloneModelProposal(proposal)
		c.modelOrder = append(c.modelOrder, proposal.ID)
	}
}

func (c *Cycle) commitSnapshotLocked(ctx context.Context, snapshot CycleSnapshot) (CycleSnapshot, error) {
	if ctx == nil {
		return CycleSnapshot{}, ErrRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return CycleSnapshot{}, err
	}
	if c.repository == nil {
		return snapshot, nil
	}
	expected := snapshot
	expected.Revision = c.revision + 1
	expectedPayload, err := json.Marshal(expected)
	if err != nil {
		return CycleSnapshot{}, ErrSnapshotCorrupt
	}
	committed, err := c.repository.Commit(ctx, c.storeID, c.revision, snapshot)
	if err != nil {
		return CycleSnapshot{}, err
	}
	if committed.StoreID != c.storeID || committed.Revision != c.revision+1 || committed.Persistence != c.persistence || ValidateCycleSnapshot(committed) != nil {
		return CycleSnapshot{}, ErrSnapshotCorrupt
	}
	committedPayload, err := json.Marshal(committed)
	if err != nil || !bytes.Equal(committedPayload, expectedPayload) {
		return CycleSnapshot{}, ErrSnapshotCorrupt
	}
	return committed, nil
}

// SyntheticAcceptedEvidence returns one fixed, clearly synthetic fixture. Its
// digest and byte offsets are computed from the exact UTF-8 source bytes.
func SyntheticAcceptedEvidence() Evidence {
	text := SyntheticSource()
	quote := "The monthly service cap is USD 400 per billing month."
	start := strings.Index(string(text), quote)
	digest := sha256.Sum256(text)
	return Evidence{
		FixtureID: SyntheticFixtureID,
		SourceID:  "src-dream-synthetic-001", SourceFilename: "synthetic-dream-agreement.txt",
		SourceSHA256: hex.EncodeToString(digest[:]), SourceByteLength: len(text),
		AssertionID: "ast-dream-synthetic-001", AssertionVersion: 1, OwnerValidation: "accepted_by_owner",
		Predicate: "Monthly service cap", Value: "USD 400 per billing month", EffectiveDate: "2026-11-03",
		SpanID: "span-dream-synthetic-001", StartByte: start, EndByte: start + len([]byte(quote)), Quote: quote,
		RecordedAt: time.Date(2026, time.November, 3, 12, 0, 0, 0, time.UTC),
	}
}

// SyntheticSource returns the fixed source bytes used by the Dream example.
// A fresh slice prevents callers from mutating the package's source constant.
func SyntheticSource() []byte {
	return []byte("SYNTHETIC AGREEMENT\nThe monthly service cap is USD 400 per billing month.\nThis training fixture is not a real agreement.\n")
}

// RetainModelProposals stores validated local-model candidates for owner
// review. The source, model identity, and quote spans must match the fixed
// synthetic input exactly; no grant or trusted record is retained.
func (c *Cycle) RetainModelProposals(runID, modelName, modelDigest string, candidates []ModelProposalCandidate) ([]ModelProposal, error) {
	return c.RetainModelProposalsContext(context.Background(), runID, modelName, modelDigest, candidates)
}

// RetainModelProposalsContext persists validated proposals using the request's
// cancellation and deadline when the cycle has a repository.
func (c *Cycle) RetainModelProposalsContext(ctx context.Context, runID, modelName, modelDigest string, candidates []ModelProposalCandidate) ([]ModelProposal, error) {
	if ctx == nil {
		return nil, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil || runID == "" || !safeReviewText(modelName, 200) || !validDigest(modelDigest) || len(candidates) > 5 {
		return nil, ErrInvalidRequest
	}
	evidence := SyntheticAcceptedEvidence()
	source := SyntheticSource()
	if sha256Hex(source) != evidence.SourceSHA256 {
		return nil, ErrInvalidRequest
	}
	prepared := make([]ModelProposal, 0, len(candidates))
	for _, candidate := range candidates {
		if !safeReviewText(candidate.Predicate, 120) || !safeReviewText(candidate.Value, 1000) || !safeReviewText(candidate.Quote, 2048) ||
			candidate.ValueCheckStatus == "" || candidate.Status != "untrusted_proposal" || candidate.SourceID != evidence.SourceID ||
			!strings.EqualFold(candidate.SourceSHA256, evidence.SourceSHA256) || candidate.ModelName != modelName ||
			!strings.EqualFold(candidate.ModelDigest, modelDigest) || candidate.StartByte < 0 || candidate.EndByte <= candidate.StartByte ||
			candidate.EndByte > len(source) || !bytes.Equal(source[candidate.StartByte:candidate.EndByte], []byte(candidate.Quote)) {
			return nil, ErrInvalidRequest
		}
		if candidate.ValueCheckStatus != learning.CheckProposalValueMarkersInSource(
			candidate.Value, candidate.Quote, source, candidate.StartByte, candidate.EndByte,
		) {
			return nil, ErrInvalidRequest
		}
		proposal := ModelProposal{
			ID: modelProposalID(runID, candidate), Predicate: candidate.Predicate, Value: candidate.Value,
			ValueCheckStatus: candidate.ValueCheckStatus, Quote: candidate.Quote, StartByte: candidate.StartByte,
			EndByte: candidate.EndByte, SourceID: evidence.SourceID, SourceFilename: evidence.SourceFilename,
			SourceSHA256: evidence.SourceSHA256, SourceByteLength: evidence.SourceByteLength,
			ModelName: modelName, ModelDigest: strings.ToLower(modelDigest), ModelQualificationStatus: "not_qualified",
			State: StatePending, DecisionHistory: []DecisionEvent{}, EditHistory: []ModelProposalEditEvent{},
			CreatedAt: time.Now().UTC(), SessionOnly: true, ProposalOnly: true,
		}
		proposal.ReviewSHA256 = modelProposalReviewSHA256(proposal)
		prepared = append(prepared, proposal)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	for index := range prepared {
		prepared[index].SessionOnly = c.sessionOnly()
		prepared[index].ReviewSHA256 = modelProposalReviewSHA256(prepared[index])
	}
	next := c.snapshotLocked()
	byID := make(map[string]ModelProposal, len(next.ModelProposals))
	for _, proposal := range next.ModelProposals {
		byID[proposal.ID] = proposal
	}
	newCount := 0
	result := make([]ModelProposal, 0, len(prepared))
	for _, proposal := range prepared {
		if existing, exists := byID[proposal.ID]; exists {
			result = append(result, cloneModelProposal(existing))
			continue
		}
		byID[proposal.ID] = proposal
		next.ModelProposals = append(next.ModelProposals, cloneModelProposal(proposal))
		result = append(result, cloneModelProposal(proposal))
		newCount++
	}
	if len(next.Proposals)+len(next.ModelProposals) > MaxSessionProposals {
		return nil, ErrSessionFull
	}
	if newCount == 0 {
		return result, nil
	}
	committed, err := c.commitSnapshotLocked(ctx, next)
	if err != nil {
		return nil, err
	}
	c.installSnapshot(committed)
	return result, nil
}

func (c *Cycle) ListModelProposals() []ModelProposal {
	if c == nil {
		return []ModelProposal{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	proposals := make([]ModelProposal, 0, len(c.modelOrder))
	for _, id := range c.modelOrder {
		proposals = append(proposals, cloneModelProposal(c.modelProposals[id]))
	}
	return proposals
}

// EditModelProposal records an owner-authored revision against the exact
// pending review digest. Source quote/span and source/model identity are fixed.
// An exact retry of the most recent edit returns its original outcome without
// appending a duplicate event; stale or mismatched retries fail closed.
func (c *Cycle) EditModelProposal(id, expectedReviewSHA256, predicate, value string) (ModelProposal, error) {
	return c.EditModelProposalContext(context.Background(), id, expectedReviewSHA256, predicate, value)
}

// EditModelProposalContext records an owner-authored revision with request
// cancellation propagated to the durable repository.
func (c *Cycle) EditModelProposalContext(ctx context.Context, id, expectedReviewSHA256, predicate, value string) (ModelProposal, error) {
	if ctx == nil {
		return ModelProposal{}, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return ModelProposal{}, err
	}
	if c == nil || id == "" || !validReviewDigest(expectedReviewSHA256) ||
		!safeReviewText(predicate, 120) || strings.TrimSpace(predicate) == "" ||
		!safeReviewText(value, 1000) || strings.TrimSpace(value) == "" {
		return ModelProposal{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	proposal, ok := c.modelProposals[id]
	if !ok {
		return ModelProposal{}, ErrNotFound
	}
	currentReviewSHA256 := modelProposalReviewSHA256(proposal)
	if !modelProposalMatchesSyntheticBinding(proposal, c.sessionOnly()) || !validModelProposalEditHistory(proposal, c.sessionOnly()) ||
		!strings.EqualFold(proposal.ReviewSHA256, currentReviewSHA256) {
		return ModelProposal{}, ErrStaleReview
	}

	if !strings.EqualFold(expectedReviewSHA256, currentReviewSHA256) {
		if len(proposal.EditHistory) > 0 {
			last := proposal.EditHistory[len(proposal.EditHistory)-1]
			if proposal.State == StatePending && len(proposal.DecisionHistory) == 0 && proposal.DecisionAt == nil &&
				strings.EqualFold(last.PreviousReviewSHA256, expectedReviewSHA256) &&
				last.Predicate == predicate && last.Value == value &&
				proposal.Predicate == last.Predicate && proposal.Value == last.Value &&
				proposal.ValueCheckStatus == last.ValueCheckStatus &&
				strings.EqualFold(proposal.ReviewSHA256, last.ReviewSHA256) {
				return cloneModelProposal(proposal), nil
			}
		}
		return ModelProposal{}, ErrStaleReview
	}
	if proposal.State != StatePending {
		return ModelProposal{}, ErrDecisionConflict
	}
	if proposal.Predicate == predicate && proposal.Value == value {
		return cloneModelProposal(proposal), nil
	}
	if len(proposal.EditHistory) >= MaxModelProposalEditEvents {
		return ModelProposal{}, ErrEditLimit
	}

	previousReviewSHA256 := proposal.ReviewSHA256
	previousPredicate := proposal.Predicate
	previousValue := proposal.Value
	previousValueCheckStatus := proposal.ValueCheckStatus
	proposal.Predicate = predicate
	proposal.Value = value
	proposal.ValueCheckStatus = learning.CheckProposalValueMarkersInSource(
		value, proposal.Quote, SyntheticSource(), proposal.StartByte, proposal.EndByte,
	)
	proposal.ReviewSHA256 = modelProposalReviewSHA256(proposal)
	event := ModelProposalEditEvent{
		ProposalID: proposal.ID, Sequence: len(proposal.EditHistory) + 1,
		PreviousReviewSHA256: previousReviewSHA256,
		PreviousPredicate:    previousPredicate, PreviousValue: previousValue,
		PreviousValueCheckStatus: previousValueCheckStatus,
		ReviewSHA256:             proposal.ReviewSHA256, Predicate: predicate, Value: value,
		ValueCheckStatus: proposal.ValueCheckStatus, OccurredAt: time.Now().UTC(),
		SessionOnly: c.sessionOnly(), ProposalOnly: true,
	}
	proposal.EditHistory = append(proposal.EditHistory, event)
	next := c.snapshotLocked()
	for index := range next.ModelProposals {
		if next.ModelProposals[index].ID == id {
			next.ModelProposals[index] = cloneModelProposal(proposal)
			break
		}
	}
	committed, err := c.commitSnapshotLocked(ctx, next)
	if err != nil {
		return ModelProposal{}, err
	}
	c.installSnapshot(committed)
	return cloneModelProposal(proposal), nil
}

func (c *Cycle) DecideModelProposal(id, decision, expectedReviewSHA256 string) (ModelProposal, error) {
	return c.DecideModelProposalContext(context.Background(), id, decision, expectedReviewSHA256)
}

// DecideModelProposalContext records a proposal-only decision with request
// cancellation propagated to the durable repository.
func (c *Cycle) DecideModelProposalContext(ctx context.Context, id, decision, expectedReviewSHA256 string) (ModelProposal, error) {
	if ctx == nil {
		return ModelProposal{}, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return ModelProposal{}, err
	}
	if c == nil || (decision != StateAccepted && decision != StateRejected) {
		return ModelProposal{}, ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	proposal, ok := c.modelProposals[id]
	if !ok {
		return ModelProposal{}, ErrNotFound
	}
	currentReviewSHA256 := modelProposalReviewSHA256(proposal)
	if !validModelProposalSnapshot(proposal, c.sessionOnly()) || !validReviewDigest(expectedReviewSHA256) || !strings.EqualFold(expectedReviewSHA256, currentReviewSHA256) ||
		!strings.EqualFold(proposal.ReviewSHA256, currentReviewSHA256) {
		return ModelProposal{}, ErrStaleReview
	}
	if proposal.State != StatePending {
		if proposal.State == decision {
			return cloneModelProposal(proposal), nil
		}
		return ModelProposal{}, ErrDecisionConflict
	}
	proposal.State = decision
	decisionAt := time.Now().UTC()
	proposal.DecisionAt = &decisionAt
	proposal.DecisionHistory = append(proposal.DecisionHistory, DecisionEvent{
		ProposalID: proposal.ID, Sequence: len(proposal.DecisionHistory) + 1, Decision: decision,
		ReviewSHA256: proposal.ReviewSHA256, OccurredAt: decisionAt, SessionOnly: c.sessionOnly(), ProposalOnly: true,
	})
	next := c.snapshotLocked()
	for index := range next.ModelProposals {
		if next.ModelProposals[index].ID == id {
			next.ModelProposals[index] = cloneModelProposal(proposal)
			break
		}
	}
	committed, err := c.commitSnapshotLocked(ctx, next)
	if err != nil {
		return ModelProposal{}, err
	}
	c.installSnapshot(committed)
	return cloneModelProposal(proposal), nil
}

// CreateSyntheticProposal creates or returns the idempotent proposal for the
// fixed synthetic fixture. No trusted product record is written.
func (c *Cycle) CreateSyntheticProposal() (Proposal, bool, error) {
	return c.CreateSyntheticProposalContext(context.Background())
}

// CreateSyntheticProposalContext creates the fixed fixture proposal and
// propagates request cancellation to the durable repository.
func (c *Cycle) CreateSyntheticProposalContext(ctx context.Context) (Proposal, bool, error) {
	if ctx == nil {
		return Proposal{}, false, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return Proposal{}, false, err
	}
	if c == nil {
		return Proposal{}, false, fmt.Errorf("Dream cycle is unavailable: %w", ErrInvalidRequest)
	}
	evidence := SyntheticAcceptedEvidence()
	if !validSyntheticEvidence(evidence) {
		return Proposal{}, false, ErrInvalidRequest
	}
	proposalID := proposalID(evidence)
	c.mu.Lock()
	defer c.mu.Unlock()
	proposal := Proposal{
		ID:              proposalID,
		Candidate:       fmt.Sprintf("Review whether %q should remain tracked as %q.", evidence.Predicate, evidence.Value),
		Uncertainty:     "Low confidence: this deterministic prompt is based on one synthetic accepted assertion; it does not independently verify that the term is true or current.",
		Evidence:        evidence,
		State:           StatePending,
		DecisionHistory: []DecisionEvent{},
		CreatedAt:       time.Now().UTC(),
		SessionOnly:     c.sessionOnly(),
		ProposalOnly:    true,
	}
	proposal.ReviewSHA256 = syntheticProposalReviewSHA256(proposal)

	if existing, ok := c.proposals[proposalID]; ok {
		return cloneProposal(existing), false, nil
	}
	if len(c.order)+len(c.modelOrder) >= MaxSessionProposals {
		return Proposal{}, false, ErrSessionFull
	}
	next := c.snapshotLocked()
	next.Proposals = append(next.Proposals, cloneProposal(proposal))
	committed, err := c.commitSnapshotLocked(ctx, next)
	if err != nil {
		return Proposal{}, false, err
	}
	c.installSnapshot(committed)
	return proposal, true, nil
}

func (c *Cycle) List() []Proposal {
	if c == nil {
		return []Proposal{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	proposals := make([]Proposal, 0, len(c.order))
	for _, id := range c.order {
		proposals = append(proposals, cloneProposal(c.proposals[id]))
	}
	return proposals
}

// Decide records an explicit accept-as-proposal or reject-as-proposal choice.
// Retrying the same choice is idempotent; a conflicting second choice fails.
func (c *Cycle) Decide(id, decision, expectedReviewSHA256 string) (Proposal, error) {
	return c.DecideContext(context.Background(), id, decision, expectedReviewSHA256)
}

// DecideContext records the exact proposal-only choice using the request's
// cancellation and deadline for durable repository I/O.
func (c *Cycle) DecideContext(ctx context.Context, id, decision, expectedReviewSHA256 string) (Proposal, error) {
	if ctx == nil {
		return Proposal{}, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return Proposal{}, err
	}
	if c == nil || (decision != StateAccepted && decision != StateRejected) {
		return Proposal{}, ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	proposal, ok := c.proposals[id]
	if !ok {
		return Proposal{}, ErrNotFound
	}
	currentReviewSHA256 := syntheticProposalReviewSHA256(proposal)
	if !validSyntheticProposalSnapshot(proposal, c.sessionOnly()) || !validReviewDigest(expectedReviewSHA256) || !strings.EqualFold(expectedReviewSHA256, currentReviewSHA256) ||
		!strings.EqualFold(proposal.ReviewSHA256, currentReviewSHA256) {
		return Proposal{}, ErrStaleReview
	}
	if proposal.State != StatePending {
		if proposal.State == decision {
			return cloneProposal(proposal), nil
		}
		return Proposal{}, ErrDecisionConflict
	}
	proposal.State = decision
	decisionAt := time.Now().UTC()
	proposal.DecisionAt = &decisionAt
	proposal.DecisionHistory = append(proposal.DecisionHistory, DecisionEvent{
		ProposalID: proposal.ID, Sequence: len(proposal.DecisionHistory) + 1, Decision: decision,
		ReviewSHA256: proposal.ReviewSHA256, OccurredAt: decisionAt, SessionOnly: c.sessionOnly(), ProposalOnly: true,
	})
	next := c.snapshotLocked()
	for index := range next.Proposals {
		if next.Proposals[index].ID == id {
			next.Proposals[index] = cloneProposal(proposal)
			break
		}
	}
	committed, err := c.commitSnapshotLocked(ctx, next)
	if err != nil {
		return Proposal{}, err
	}
	c.installSnapshot(committed)
	return cloneProposal(proposal), nil
}

func cloneProposal(proposal Proposal) Proposal {
	proposal.DecisionHistory = append([]DecisionEvent(nil), proposal.DecisionHistory...)
	if proposal.DecisionHistory == nil {
		proposal.DecisionHistory = []DecisionEvent{}
	}
	if proposal.DecisionAt != nil {
		decisionAt := *proposal.DecisionAt
		proposal.DecisionAt = &decisionAt
	}
	return proposal
}

func cloneModelProposal(proposal ModelProposal) ModelProposal {
	proposal.DecisionHistory = append([]DecisionEvent(nil), proposal.DecisionHistory...)
	if proposal.DecisionHistory == nil {
		proposal.DecisionHistory = []DecisionEvent{}
	}
	if proposal.DecisionAt != nil {
		decisionAt := *proposal.DecisionAt
		proposal.DecisionAt = &decisionAt
	}
	proposal.EditHistory = append([]ModelProposalEditEvent(nil), proposal.EditHistory...)
	if proposal.EditHistory == nil {
		proposal.EditHistory = []ModelProposalEditEvent{}
	}
	return proposal
}

func modelProposalMatchesSyntheticBinding(proposal ModelProposal, sessionOnly bool) bool {
	evidence := SyntheticAcceptedEvidence()
	source := SyntheticSource()
	return sha256Hex(source) == evidence.SourceSHA256 && proposal.SourceID == evidence.SourceID &&
		proposal.SourceFilename == evidence.SourceFilename && strings.EqualFold(proposal.SourceSHA256, evidence.SourceSHA256) &&
		proposal.SourceByteLength == evidence.SourceByteLength && proposal.Quote == evidence.Quote &&
		proposal.StartByte == evidence.StartByte && proposal.EndByte == evidence.EndByte &&
		proposal.StartByte >= 0 && proposal.EndByte > proposal.StartByte && proposal.EndByte <= len(source) &&
		bytes.Equal(source[proposal.StartByte:proposal.EndByte], []byte(proposal.Quote)) &&
		proposal.ValueCheckStatus == learning.CheckProposalValueMarkersInSource(
			proposal.Value, proposal.Quote, source, proposal.StartByte, proposal.EndByte,
		) &&
		safeReviewText(proposal.ModelName, 200) && validDigest(proposal.ModelDigest) &&
		proposal.ModelQualificationStatus == "not_qualified" && proposal.SessionOnly == sessionOnly && proposal.ProposalOnly
}

func validModelProposalEditHistory(proposal ModelProposal, sessionOnly bool) bool {
	if proposal.EditHistory == nil || len(proposal.EditHistory) > MaxModelProposalEditEvents {
		return false
	}
	source := SyntheticSource()
	var previousEvent *ModelProposalEditEvent
	for index := range proposal.EditHistory {
		event := &proposal.EditHistory[index]
		if event.ProposalID != proposal.ID || event.Sequence != index+1 ||
			!validReviewDigest(event.PreviousReviewSHA256) || !validReviewDigest(event.ReviewSHA256) ||
			!safeReviewText(event.PreviousPredicate, 120) || !safeReviewText(event.PreviousValue, 1000) ||
			event.PreviousValueCheckStatus == "" || !safeReviewText(event.Predicate, 120) ||
			!safeReviewText(event.Value, 1000) || event.ValueCheckStatus == "" ||
			event.OccurredAt.IsZero() || event.OccurredAt.Location() != time.UTC || event.SessionOnly != sessionOnly || !event.ProposalOnly ||
			(event.PreviousPredicate == event.Predicate && event.PreviousValue == event.Value) {
			return false
		}
		if event.PreviousValueCheckStatus != learning.CheckProposalValueMarkersInSource(
			event.PreviousValue, proposal.Quote, source, proposal.StartByte, proposal.EndByte,
		) || event.ValueCheckStatus != learning.CheckProposalValueMarkersInSource(
			event.Value, proposal.Quote, source, proposal.StartByte, proposal.EndByte,
		) {
			return false
		}
		if previousEvent != nil && (event.PreviousReviewSHA256 != previousEvent.ReviewSHA256 ||
			event.PreviousPredicate != previousEvent.Predicate || event.PreviousValue != previousEvent.Value ||
			event.PreviousValueCheckStatus != previousEvent.ValueCheckStatus) {
			return false
		}
		before := proposal
		before.Predicate = event.PreviousPredicate
		before.Value = event.PreviousValue
		before.ValueCheckStatus = event.PreviousValueCheckStatus
		after := proposal
		after.Predicate = event.Predicate
		after.Value = event.Value
		after.ValueCheckStatus = event.ValueCheckStatus
		if modelProposalReviewSHA256(before) != event.PreviousReviewSHA256 || modelProposalReviewSHA256(after) != event.ReviewSHA256 {
			return false
		}
		previousEvent = event
	}
	if previousEvent == nil {
		return true
	}
	return previousEvent.ReviewSHA256 == proposal.ReviewSHA256 &&
		previousEvent.Predicate == proposal.Predicate && previousEvent.Value == proposal.Value &&
		previousEvent.ValueCheckStatus == proposal.ValueCheckStatus
}

func validSyntheticEvidence(evidence Evidence) bool {
	decoded, err := hex.DecodeString(evidence.SourceSHA256)
	return err == nil && evidence.FixtureID == SyntheticFixtureID && evidence.SourceID != "" &&
		evidence.SourceFilename != "" && len(decoded) == sha256.Size &&
		evidence.SourceByteLength > evidence.EndByte && evidence.AssertionID != "" &&
		evidence.AssertionVersion == 1 && evidence.OwnerValidation == "accepted_by_owner" &&
		evidence.Predicate != "" && evidence.Value != "" && evidence.SpanID != "" &&
		evidence.StartByte >= 0 && evidence.EndByte > evidence.StartByte &&
		evidence.EndByte-evidence.StartByte == len([]byte(evidence.Quote)) && evidence.Quote != "" &&
		evidence.EffectiveDate != "" && !evidence.RecordedAt.IsZero()
}

type syntheticProposalReview struct {
	ID           string    `json:"id"`
	Candidate    string    `json:"candidate"`
	Uncertainty  string    `json:"uncertainty"`
	Evidence     Evidence  `json:"evidence"`
	CreatedAt    time.Time `json:"created_at"`
	SessionOnly  bool      `json:"session_only"`
	ProposalOnly bool      `json:"proposal_only"`
}

type modelProposalReview struct {
	ID                       string    `json:"id"`
	Predicate                string    `json:"predicate"`
	Value                    string    `json:"value"`
	ValueCheckStatus         string    `json:"value_check_status"`
	Quote                    string    `json:"quote"`
	StartByte                int       `json:"start_byte"`
	EndByte                  int       `json:"end_byte"`
	SourceID                 string    `json:"source_id"`
	SourceFilename           string    `json:"source_filename"`
	SourceSHA256             string    `json:"source_sha256"`
	SourceByteLength         int       `json:"source_byte_length"`
	ModelName                string    `json:"model_name"`
	ModelDigest              string    `json:"model_digest"`
	ModelQualificationStatus string    `json:"model_qualification_status"`
	CreatedAt                time.Time `json:"created_at"`
	SessionOnly              bool      `json:"session_only"`
	ProposalOnly             bool      `json:"proposal_only"`
}

func syntheticProposalReviewSHA256(proposal Proposal) string {
	return reviewSHA256(syntheticProposalReview{
		ID: proposal.ID, Candidate: proposal.Candidate, Uncertainty: proposal.Uncertainty,
		Evidence: proposal.Evidence, CreatedAt: proposal.CreatedAt, SessionOnly: proposal.SessionOnly,
		ProposalOnly: proposal.ProposalOnly,
	})
}

func modelProposalReviewSHA256(proposal ModelProposal) string {
	return reviewSHA256(modelProposalReview{
		ID: proposal.ID, Predicate: proposal.Predicate, Value: proposal.Value, ValueCheckStatus: proposal.ValueCheckStatus,
		Quote: proposal.Quote, StartByte: proposal.StartByte, EndByte: proposal.EndByte, SourceID: proposal.SourceID,
		SourceFilename: proposal.SourceFilename, SourceSHA256: proposal.SourceSHA256, SourceByteLength: proposal.SourceByteLength,
		ModelName: proposal.ModelName, ModelDigest: proposal.ModelDigest, ModelQualificationStatus: proposal.ModelQualificationStatus,
		CreatedAt: proposal.CreatedAt, SessionOnly: proposal.SessionOnly, ProposalOnly: proposal.ProposalOnly,
	})
}

func reviewSHA256(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func validReviewDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func proposalID(evidence Evidence) string {
	identity := strings.Join([]string{
		evidence.FixtureID, evidence.SourceID, evidence.SourceSHA256,
		evidence.AssertionID, fmt.Sprint(evidence.AssertionVersion), evidence.SpanID,
	}, "\n")
	digest := sha256.Sum256([]byte(identity))
	return "dream-proposal-" + hex.EncodeToString(digest[:12])
}

func modelProposalID(runID string, candidate ModelProposalCandidate) string {
	identity := strings.Join([]string{
		runID, candidate.SourceID, strings.ToLower(candidate.SourceSHA256), candidate.ModelName,
		strings.ToLower(candidate.ModelDigest), candidate.Predicate, candidate.Value,
		fmt.Sprint(candidate.StartByte), fmt.Sprint(candidate.EndByte), candidate.Quote,
	}, "\n")
	digest := sha256.Sum256([]byte(identity))
	return "dream-model-proposal-" + hex.EncodeToString(digest[:12])
}

func validDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func safeReviewText(value string, maxBytes int) bool {
	if value == "" || len(value) > maxBytes || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) && character != '\n' && character != '\t' {
			return false
		}
	}
	return true
}

func sha256Hex(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func BoundaryEffects() Effects { return Effects{} }
