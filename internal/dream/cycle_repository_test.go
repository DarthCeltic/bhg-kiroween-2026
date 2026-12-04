package dream

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// syntheticCycleRepository is a deterministic persistence adapter. It has no
// model or provider dependency and can return a valid but substituted commit.
type syntheticCycleRepository struct {
	snapshot       CycleSnapshot
	commits        int
	substituteNext bool
}

var _ Repository = (*syntheticCycleRepository)(nil)

func newSyntheticCycleRepository() *syntheticCycleRepository {
	return &syntheticCycleRepository{snapshot: CycleSnapshot{
		SchemaVersion: CycleSnapshotSchemaVersion, StoreID: "dream-synthetic-store",
		Persistence: PersistencePrivatePersonal, Proposals: []Proposal{}, ModelProposals: []ModelProposal{},
	}}
}

func (repository *syntheticCycleRepository) PersistenceMode() string {
	return PersistencePrivatePersonal
}

func (repository *syntheticCycleRepository) Snapshot(ctx context.Context) (CycleSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return CycleSnapshot{}, err
	}
	return copySyntheticCycleSnapshot(repository.snapshot), nil
}

func (repository *syntheticCycleRepository) Commit(ctx context.Context, storeID string, revision uint64, next CycleSnapshot) (CycleSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return CycleSnapshot{}, err
	}
	if storeID != repository.snapshot.StoreID || revision != repository.snapshot.Revision ||
		next.StoreID != storeID || next.Revision != revision || ValidateCycleSnapshot(next) != nil {
		return CycleSnapshot{}, ErrRepositoryConflict
	}
	next.Revision++
	if repository.substituteNext {
		repository.substituteNext = false
		// A valid pending snapshot with the expected revision can still omit the
		// owner's decision. The cycle must not acknowledge that substituted reply.
		next = copySyntheticCycleSnapshot(repository.snapshot)
		next.Revision++
	}
	repository.snapshot = copySyntheticCycleSnapshot(next)
	repository.commits++
	return copySyntheticCycleSnapshot(next), nil
}

func copySyntheticCycleSnapshot(snapshot CycleSnapshot) CycleSnapshot {
	copy := snapshot
	copy.Proposals = make([]Proposal, 0, len(snapshot.Proposals))
	for _, proposal := range snapshot.Proposals {
		copy.Proposals = append(copy.Proposals, cloneProposal(proposal))
	}
	copy.ModelProposals = make([]ModelProposal, 0, len(snapshot.ModelProposals))
	for _, proposal := range snapshot.ModelProposals {
		copy.ModelProposals = append(copy.ModelProposals, cloneModelProposal(proposal))
	}
	return copy
}

func retainSyntheticModelProposal(t *testing.T, cycle *Cycle) ModelProposal {
	t.Helper()
	evidence := SyntheticAcceptedEvidence()
	modelDigest := strings.Repeat("a", 64)
	proposals, err := cycle.RetainModelProposals("synthetic-run", "synthetic-local-model", modelDigest, []ModelProposalCandidate{{
		Predicate: "monthly service cap", Value: "USD 400 per billing month", ValueCheckStatus: "markers_match",
		Quote: evidence.Quote, StartByte: evidence.StartByte, EndByte: evidence.EndByte,
		SourceID: evidence.SourceID, SourceSHA256: evidence.SourceSHA256,
		ModelName: "synthetic-local-model", ModelDigest: modelDigest, Status: "untrusted_proposal",
	}})
	if err != nil || len(proposals) != 1 {
		t.Fatalf("RetainModelProposals(synthetic adapter candidate) = %+v, %v; want one", proposals, err)
	}
	return proposals[0]
}

func TestCycleRepositoryReplayPreservesExactCitationAndDecisionWithoutWrites(t *testing.T) {
	repository := newSyntheticCycleRepository()
	cycle, err := NewCycleWithRepository(context.Background(), repository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(initial): %v", err)
	}
	proposal := retainSyntheticModelProposal(t, cycle)
	accepted, err := cycle.DecideModelProposal(proposal.ID, StateAccepted, proposal.ReviewSHA256)
	if err != nil {
		t.Fatalf("DecideModelProposal(accept): %v", err)
	}
	want := cycle.Snapshot()
	commitsBeforeReplay := repository.commits
	reopened, err := NewCycleWithRepository(context.Background(), repository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(reopen): %v", err)
	}
	if got := reopened.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reopened Dream snapshot = %+v; want exact source, citation and decision %+v", got, want)
	}
	if accepted.SourceSHA256 != SyntheticAcceptedEvidence().SourceSHA256 || accepted.Quote != SyntheticAcceptedEvidence().Quote ||
		accepted.State != StateAccepted || len(accepted.DecisionHistory) != 1 || accepted.DecisionHistory[0].ReviewSHA256 != proposal.ReviewSHA256 {
		t.Fatalf("accepted synthetic proposal lost citation or review-bound decision: %+v", accepted)
	}
	if replayed, err := reopened.DecideModelProposal(proposal.ID, StateAccepted, proposal.ReviewSHA256); err != nil || !reflect.DeepEqual(replayed, accepted) {
		t.Fatalf("replayed owner decision = %+v, %v; want exact idempotent decision %+v", replayed, err, accepted)
	}
	if _, err := reopened.DecideModelProposal(proposal.ID, StateAccepted, strings.Repeat("f", 64)); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("stale review after reopen = %v; want ErrStaleReview", err)
	}
	if _, err := reopened.DecideModelProposal(proposal.ID, StateRejected, proposal.ReviewSHA256); !errors.Is(err, ErrDecisionConflict) {
		t.Fatalf("conflicting decision after reopen = %v; want ErrDecisionConflict", err)
	}
	if repository.commits != commitsBeforeReplay || BoundaryEffects() != (Effects{}) {
		t.Fatalf("replay changed repository or operation effects: commits %d to %d, effects %+v", commitsBeforeReplay, repository.commits, BoundaryEffects())
	}
}

func TestCycleRepositoryRejectsForgedValueCheckStatusAcrossReopen(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		mutate func(*ModelProposal)
	}{
		{
			name: "current review and decision",
			mutate: func(proposal *ModelProposal) {
				proposal.ValueCheckStatus = "markers_match"
				proposal.ReviewSHA256 = modelProposalReviewSHA256(*proposal)
				proposal.EditHistory[0].ValueCheckStatus = proposal.ValueCheckStatus
				proposal.EditHistory[0].ReviewSHA256 = proposal.ReviewSHA256
				proposal.DecisionHistory[0].ReviewSHA256 = proposal.ReviewSHA256
			},
		},
		{
			name: "earlier owner review",
			mutate: func(proposal *ModelProposal) {
				event := &proposal.EditHistory[0]
				event.PreviousValueCheckStatus = "markers_missing"
				before := *proposal
				before.Predicate = event.PreviousPredicate
				before.Value = event.PreviousValue
				before.ValueCheckStatus = event.PreviousValueCheckStatus
				event.PreviousReviewSHA256 = modelProposalReviewSHA256(before)
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			repository := newSyntheticCycleRepository()
			cycle, err := NewCycleWithRepository(context.Background(), repository)
			if err != nil {
				t.Fatalf("NewCycleWithRepository(initial): %v", err)
			}
			original := retainSyntheticModelProposal(t, cycle)
			edited, err := cycle.EditModelProposal(original.ID, original.ReviewSHA256, "Owner-reviewed monthly cap", "USD 900 per billing month")
			if err != nil || edited.ValueCheckStatus != "markers_missing" || len(edited.EditHistory) != 1 {
				t.Fatalf("EditModelProposal() = %+v, %v; want one source-checked owner edit", edited, err)
			}
			accepted, err := cycle.DecideModelProposal(edited.ID, StateAccepted, edited.ReviewSHA256)
			if err != nil || accepted.State != StateAccepted || len(accepted.DecisionHistory) != 1 {
				t.Fatalf("DecideModelProposal() = %+v, %v; want one proposal-only decision", accepted, err)
			}
			commitsBeforeReplay := repository.commits
			proposal := &repository.snapshot.ModelProposals[0]
			testCase.mutate(proposal)
			if err := ValidateCycleSnapshot(repository.snapshot); !errors.Is(err, ErrSnapshotCorrupt) {
				t.Fatalf("ValidateCycleSnapshot(forged %s status) = %v; want ErrSnapshotCorrupt", testCase.name, err)
			}
			if reopened, err := NewCycleWithRepository(context.Background(), repository); !errors.Is(err, ErrSnapshotCorrupt) || reopened != nil {
				t.Fatalf("NewCycleWithRepository(forged %s status) = %+v, %v; want no reopened review", testCase.name, reopened, err)
			}
			if repository.commits != commitsBeforeReplay || BoundaryEffects() != (Effects{}) {
				t.Fatalf("forged reopen changed repository or operation effects: commits %d to %d, effects %+v", commitsBeforeReplay, repository.commits, BoundaryEffects())
			}
		})
	}
}

func TestCycleRepositoryRejectsSubstitutedDecisionCommitReply(t *testing.T) {
	repository := newSyntheticCycleRepository()
	cycle, err := NewCycleWithRepository(context.Background(), repository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(initial): %v", err)
	}
	proposal := retainSyntheticModelProposal(t, cycle)
	repository.substituteNext = true
	if decided, err := cycle.DecideModelProposal(proposal.ID, StateAccepted, proposal.ReviewSHA256); !errors.Is(err, ErrSnapshotCorrupt) || decided.ID != "" {
		t.Fatalf("substituted decision commit = %+v, %v; want no acknowledged decision and ErrSnapshotCorrupt", decided, err)
	}
	if got := cycle.ListModelProposals(); len(got) != 1 || got[0].State != StatePending || len(got[0].DecisionHistory) != 0 {
		t.Fatalf("cycle after substituted commit = %+v; want unchanged pending review", got)
	}
	reopened, err := NewCycleWithRepository(context.Background(), repository)
	if err != nil {
		t.Fatalf("NewCycleWithRepository(substituted persisted state): %v", err)
	}
	if got := reopened.ListModelProposals(); len(got) != 1 || got[0].State != StatePending || len(got[0].DecisionHistory) != 0 {
		t.Fatalf("reopened substituted state = %+v; want pending review, never an accepted decision", got)
	}
}
