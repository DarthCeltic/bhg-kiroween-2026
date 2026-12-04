package dream

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	CycleSnapshotSchemaVersion = 1
	PersistenceSessionOnly     = "process-session-only"
	PersistencePrivatePersonal = "privatepersonal-candidate-unqualified"
)

var (
	ErrSnapshotCorrupt       = errors.New("Dream proposal snapshot is corrupt or unsupported")
	ErrRepositoryUnavailable = errors.New("Dream proposal repository is unavailable")
	ErrRepositoryConflict    = errors.New("Dream proposal repository revision changed")
)

// CycleSnapshot is the complete proposal-only state persisted by an injected
// repository. It contains no live model grants, credentials, or trusted facts.
type CycleSnapshot struct {
	SchemaVersion  int             `json:"schema_version"`
	StoreID        string          `json:"store_id,omitempty"`
	Revision       uint64          `json:"revision"`
	Persistence    string          `json:"persistence"`
	Proposals      []Proposal      `json:"proposals"`
	ModelProposals []ModelProposal `json:"model_proposals"`
}

// Repository stores only synthetic Dream proposal and decision history. A
// commit compares the exact store ID and revision and returns the incremented
// snapshot. The privatepersonal implementation remains an unqualified
// candidate even when it successfully reopens data.
type Repository interface {
	Snapshot(context.Context) (CycleSnapshot, error)
	Commit(context.Context, string, uint64, CycleSnapshot) (CycleSnapshot, error)
	PersistenceMode() string
}

// ValidateCycleSnapshot checks identity, review digests, source/model binding,
// decision history, and every append-only edit link before a cycle accepts
// restored state.
func ValidateCycleSnapshot(snapshot CycleSnapshot) error {
	if snapshot.SchemaVersion != CycleSnapshotSchemaVersion || snapshot.Persistence != PersistenceSessionOnly && snapshot.Persistence != PersistencePrivatePersonal {
		return ErrSnapshotCorrupt
	}
	sessionOnly := snapshot.Persistence == PersistenceSessionOnly
	if sessionOnly {
		if snapshot.StoreID != "" || snapshot.Revision != 0 {
			return ErrSnapshotCorrupt
		}
	} else if !validSnapshotStoreID(snapshot.StoreID) {
		return ErrSnapshotCorrupt
	}
	if snapshot.Proposals == nil || snapshot.ModelProposals == nil || len(snapshot.Proposals)+len(snapshot.ModelProposals) > MaxSessionProposals {
		return ErrSnapshotCorrupt
	}
	seen := make(map[string]struct{}, len(snapshot.Proposals)+len(snapshot.ModelProposals))
	for _, proposal := range snapshot.Proposals {
		if !validSyntheticProposalSnapshot(proposal, sessionOnly) {
			return ErrSnapshotCorrupt
		}
		if _, exists := seen[proposal.ID]; exists {
			return ErrSnapshotCorrupt
		}
		seen[proposal.ID] = struct{}{}
	}
	for _, proposal := range snapshot.ModelProposals {
		if !validModelProposalSnapshot(proposal, sessionOnly) {
			return ErrSnapshotCorrupt
		}
		if _, exists := seen[proposal.ID]; exists {
			return ErrSnapshotCorrupt
		}
		seen[proposal.ID] = struct{}{}
	}
	return nil
}

func validSnapshotStoreID(value string) bool {
	if value == "" || len(value) > 128 || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		if character <= 0x20 || character == 0x7f {
			return false
		}
	}
	return true
}

func validSyntheticProposalSnapshot(proposal Proposal, sessionOnly bool) bool {
	evidence := SyntheticAcceptedEvidence()
	expectedCandidate := fmt.Sprintf("Review whether %q should remain tracked as %q.", evidence.Predicate, evidence.Value)
	expectedUncertainty := "Low confidence: this deterministic prompt is based on one synthetic accepted assertion; it does not independently verify that the term is true or current."
	return proposal.ID == proposalID(evidence) && proposal.Candidate == expectedCandidate && proposal.Uncertainty == expectedUncertainty &&
		proposal.Evidence == evidence && !proposal.CreatedAt.IsZero() && proposal.CreatedAt.Location() == time.UTC && proposal.SessionOnly == sessionOnly && proposal.ProposalOnly &&
		validDecisionHistory(proposal.ID, proposal.State, proposal.ReviewSHA256, proposal.DecisionAt, proposal.DecisionHistory, sessionOnly) &&
		proposal.ReviewSHA256 == syntheticProposalReviewSHA256(proposal)
}

func validModelProposalSnapshot(proposal ModelProposal, sessionOnly bool) bool {
	return validModelProposalID(proposal.ID) && modelProposalMatchesSyntheticBinding(proposal, sessionOnly) &&
		!proposal.CreatedAt.IsZero() && proposal.CreatedAt.Location() == time.UTC && validModelProposalEditHistory(proposal, sessionOnly) &&
		validDecisionHistory(proposal.ID, proposal.State, proposal.ReviewSHA256, proposal.DecisionAt, proposal.DecisionHistory, sessionOnly) &&
		proposal.ReviewSHA256 == modelProposalReviewSHA256(proposal)
}

func validModelProposalID(value string) bool {
	const prefix = "dream-model-proposal-"
	return strings.HasPrefix(value, prefix) && len(value) == len(prefix)+24 && validLowerHex(value[len(prefix):])
}

func validLowerHex(value string) bool {
	if value == "" || strings.ToLower(value) != value {
		return false
	}
	for _, character := range value {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}

func validDecisionHistory(id, state, reviewSHA256 string, decisionAt *time.Time, history []DecisionEvent, sessionOnly bool) bool {
	if history == nil || !validReviewDigest(reviewSHA256) {
		return false
	}
	switch state {
	case StatePending:
		return decisionAt == nil && len(history) == 0
	case StateAccepted, StateRejected:
		if decisionAt == nil || len(history) != 1 {
			return false
		}
		event := history[0]
		return event.ProposalID == id && event.Sequence == 1 && event.Decision == state && event.ReviewSHA256 == reviewSHA256 &&
			event.OccurredAt.Equal(*decisionAt) && !event.OccurredAt.IsZero() && event.OccurredAt.Location() == time.UTC &&
			decisionAt.Location() == time.UTC && event.SessionOnly == sessionOnly && event.ProposalOnly
	default:
		return false
	}
}
