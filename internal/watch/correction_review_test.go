package watch

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRunOnceCorrectionReviewBlocksOnlyAffectedPendingApprovalAndReplays(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	const (
		affected  = "op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		terminal  = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		unrelated = "op_cccccccccccccccccccccccccccccccc"
	)
	impact := fixture.runOnce.impacts.impact
	impact.Operations[0].AuthorizationStatus = "approved"
	impact.Operations[0].ExecutionStatus = "pending"
	terminalReference := impact.Operations[0]
	terminalReference.OperationID = terminal
	terminalReference.AuthorizationStatus = "consumed"
	terminalReference.ExecutionStatus = "verified"
	impact.Operations = append(impact.Operations, terminalReference)
	fixture.runOnce.impacts.impact = impact
	blocker := &syntheticApprovalReviewBlocker{states: map[string]string{
		affected: "approved_pending", terminal: "consumed_verified", unrelated: "approved_pending",
	}}
	consumer := correctionReviewWakeConsumer(t, fixture, blocker)

	first, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || first.Review == nil || !first.WakeQueued || first.Cursor != 1 {
		t.Fatalf("ConsumeScheduledCheck(changed source) = (%+v, %v), want review and one reference wake", first, err)
	}
	proposal := first.Review.Proposal
	if !proposal.ReviewOnly || proposal.LineageVerified || proposal.SemanticSupportAssessed ||
		proposal.WatchID != fixture.runOnce.entry.ID || proposal.WatchRevision != first.Check.Revision ||
		proposal.BaselineSourceID != fixture.runOnce.request.BaselineSourceID || proposal.BaselineSHA256 != fixture.runOnce.request.BaselineSHA256 ||
		proposal.ComparisonSourceID != fixture.runOnce.request.ComparisonSourceID || proposal.ComparisonSHA256 != fixture.runOnce.request.ComparisonSHA256 ||
		!reflect.DeepEqual(proposal.LineagePath, impact.LineagePath) || !reflect.DeepEqual(proposal.Citations, impact.Assertions) ||
		!reflect.DeepEqual(proposal.AffectedOperations, impact.Operations) ||
		!reflect.DeepEqual(first.Review.BlockedOperationIDs, []string{affected}) {
		t.Fatalf("correction review lost exact source, citation, operation, or selective-block references: %+v", first.Review)
	}
	if blocker.states[affected] != "blocked" || blocker.states[terminal] != "consumed_verified" || blocker.states[unrelated] != "approved_pending" ||
		len(blocker.calls) != 1 || blocker.calls[0].OperationID != affected || blocker.calls[0].ProposalID != proposal.ProposalID ||
		blocker.calls[0].WatchID != proposal.WatchID || blocker.calls[0].WatchRevision != proposal.WatchRevision ||
		blocker.calls[0].ChangeEventID != proposal.ChangeEventID ||
		!reflect.DeepEqual(blocker.calls[0].LineagePath, impact.LineagePath) ||
		!reflect.DeepEqual(blocker.calls[0].Citations, impact.Assertions) ||
		!reflect.DeepEqual(blocker.calls[0].Evidence, impact.Operations[0].Evidence) {
		t.Fatalf("synthetic approval containment = (%v, %+v), want only exact affected pending approval blocked", blocker.states, blocker.calls)
	}
	encoded, err := json.Marshal(first.Review)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"Synthetic amendment body", "private quote", "recipient@example.test", "replacement wording"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("reference-only review exposed %q", forbidden)
		}
	}
	first.Review.Proposal.Citations[0].Path[0] = "src_mutated_by_caller"
	if blocker.calls[0].Citations[0].Path[0] != impact.Assertions[0].Path[0] {
		t.Fatal("mutating a returned review citation changed the exact approval-block provenance")
	}

	replayed, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || replayed.Review == nil || !replayed.Replay || !replayed.WakeQueued ||
		replayed.Review.Proposal.ProposalID != proposal.ProposalID ||
		replayed.Review.Proposal.Citations[0].Path[0] != impact.Assertions[0].Path[0] ||
		!reflect.DeepEqual(replayed.Review.BlockedOperationIDs, []string{affected}) {
		t.Fatalf("ConsumeScheduledCheck(exact replay) = (%+v, %v), want same proposal and containment", replayed, err)
	}
	if fixture.runOnce.snapshots.calls != 1 || fixture.runOnce.impacts.calls != 1 || fixture.sink.uniqueWakeCount() != 1 ||
		blocker.applied != 1 || blocker.states[unrelated] != "approved_pending" {
		t.Fatalf("replay effects = (source %d, impact %d, wakes %d, blocks %d, unrelated %q), want one each and unaffected approval",
			fixture.runOnce.snapshots.calls, fixture.runOnce.impacts.calls, fixture.sink.uniqueWakeCount(), blocker.applied, blocker.states[unrelated])
	}
	if err := fixture.registryRepo.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fixture.outbox.Close(); err != nil {
		t.Fatal(err)
	}
	reopenedRegistry, err := OpenRepositoryRegistry(context.Background(), openSyntheticRegistryRepository(fixture.registryDisk))
	if err != nil {
		t.Fatalf("reopen synthetic Watch registry: %v", err)
	}
	reopenedOutbox := openSyntheticWatchRepository(fixture.outboxDisk)
	t.Cleanup(func() { _ = reopenedOutbox.Close() })
	references, err := NewReferenceConsumer(reopenedOutbox, fixture.sink)
	if err != nil {
		t.Fatal(err)
	}
	scheduler, err := NewRunOnceScheduler(reopenedRegistry, fixture.runOnce.verifier, fixture.runOnce.snapshots, fixture.runOnce.impacts)
	if err != nil {
		t.Fatal(err)
	}
	scheduler.now = fixture.runOnce.scheduler.now
	review, err := NewCorrectionReviewConsumer(blocker)
	if err != nil {
		t.Fatal(err)
	}
	reopenedConsumer, err := NewRunOnceWakeConsumerWithCorrectionReview(scheduler, reopenedRegistry, references, fixture.gate, fixture.wakeGate, review)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopenedConsumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || recovered.Review == nil || !recovered.Replay || recovered.Review.Proposal.ProposalID != proposal.ProposalID ||
		blocker.applied != 1 || fixture.sink.uniqueWakeCount() != 1 || fixture.runOnce.snapshots.calls != 1 || fixture.runOnce.impacts.calls != 1 {
		t.Fatalf("reopened replay = (%+v, %v), blocks %d, wakes %d, reads %d/%d; want retained exact proposal and one effect",
			recovered, err, blocker.applied, fixture.sink.uniqueWakeCount(), fixture.runOnce.snapshots.calls, fixture.runOnce.impacts.calls)
	}
}

func TestRunOnceCorrectionReviewIncompleteImpactFailsClosed(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	fixture.runOnce.impacts.impact.Complete = false
	fixture.runOnce.impacts.impact.Operations[0].AuthorizationStatus = "approved"
	fixture.runOnce.impacts.impact.Operations[0].ExecutionStatus = "pending"
	blocker := &syntheticApprovalReviewBlocker{states: map[string]string{
		"op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa": "approved_pending",
	}}
	consumer := correctionReviewWakeConsumer(t, fixture, blocker)
	if _, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); !errors.Is(err, ErrCorrectionReviewIncomplete) {
		t.Fatalf("ConsumeScheduledCheck(incomplete impact) error = %v, want incomplete review denial", err)
	}
	entry, err := fixture.runOnce.registry.Get(context.Background(), fixture.runOnce.entry.ID)
	if err != nil || len(entry.Changes) != 1 || entry.Changes[0].ImpactReferences == nil || entry.Changes[0].ImpactReferences.Complete ||
		len(blocker.calls) != 0 || fixture.sink.calls != 0 {
		t.Fatalf("incomplete classification/review = (%+v, %v), holds %d, wakes %d; want retained incomplete evidence and no effects",
			entry, err, len(blocker.calls), fixture.sink.calls)
	}
}

func TestRunOnceCorrectionReviewHoldFailureReplaysWithoutSecondSourceRead(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	fixture.runOnce.impacts.impact.Operations[0].AuthorizationStatus = "approved"
	fixture.runOnce.impacts.impact.Operations[0].ExecutionStatus = "pending"
	second := fixture.runOnce.impacts.impact.Operations[0]
	second.OperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	fixture.runOnce.impacts.impact.Operations = append(fixture.runOnce.impacts.impact.Operations, second)
	blocker := &syntheticApprovalReviewBlocker{
		states: map[string]string{
			"op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa": "approved_pending",
			"op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb": "approved_pending",
		},
		failOnCall: 2,
	}
	consumer := correctionReviewWakeConsumer(t, fixture, blocker)
	if _, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); err == nil {
		t.Fatal("ConsumeScheduledCheck(hold unavailable) error = nil, want failure")
	}
	if blocker.applied != 1 || blocker.states["op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"] != "blocked" ||
		blocker.states["op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"] != "approved_pending" || fixture.sink.calls != 0 {
		t.Fatalf("effects before partial-hold retry = (blocks %d, states %v, wakes %d), want first held and no wake",
			blocker.applied, blocker.states, fixture.sink.calls)
	}
	replayed, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || replayed.Review == nil || !replayed.Replay || !replayed.WakeQueued || blocker.applied != 2 || fixture.sink.uniqueWakeCount() != 1 {
		t.Fatalf("ConsumeScheduledCheck(hold recovery) = (%+v, %v), blocks %d, wakes %d; want replay with two exact holds and one wake",
			replayed, err, blocker.applied, fixture.sink.uniqueWakeCount())
	}
	if fixture.runOnce.snapshots.calls != 1 || fixture.runOnce.impacts.calls != 1 {
		t.Fatalf("source/impact reads after hold recovery = %d/%d, want 1/1", fixture.runOnce.snapshots.calls, fixture.runOnce.impacts.calls)
	}
}

func TestRunOnceCorrectionReviewRevokedReplayGrantCannotHoldApproval(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	fixture.runOnce.impacts.impact.Operations[0].AuthorizationStatus = "approved"
	fixture.runOnce.impacts.impact.Operations[0].ExecutionStatus = "pending"
	blocker := &syntheticApprovalReviewBlocker{
		states:   map[string]string{"op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa": "approved_pending"},
		failOnce: true,
	}
	consumer := correctionReviewWakeConsumer(t, fixture, blocker)
	if _, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); err == nil {
		t.Fatal("ConsumeScheduledCheck(first unavailable hold) error = nil, want failure")
	}
	firstCalls := len(blocker.calls)
	fixture.runOnce.verifier.err = errors.New("synthetic source-read grant revoked")
	if _, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); err == nil {
		t.Fatal("ConsumeScheduledCheck(revoked replay grant) error = nil, want denial")
	}
	if len(blocker.calls) != firstCalls || blocker.applied != 0 || fixture.sink.calls != 0 ||
		blocker.states["op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"] != "approved_pending" {
		t.Fatalf("revoked replay effects = (hold calls %d, blocks %d, wakes %d, approval %q), want no new effect",
			len(blocker.calls), blocker.applied, fixture.sink.calls, blocker.states["op_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"])
	}
}

func correctionReviewWakeConsumer(t *testing.T, fixture runOnceWakeFixture, blocker ApprovalReviewBlocker) *RunOnceWakeConsumer {
	t.Helper()
	review, err := NewCorrectionReviewConsumer(blocker)
	if err != nil {
		t.Fatal(err)
	}
	consumer, err := NewRunOnceWakeConsumerWithCorrectionReview(
		fixture.runOnce.scheduler, fixture.runOnce.registry, fixture.consumer.references, fixture.gate, fixture.wakeGate, review,
	)
	if err != nil {
		t.Fatal(err)
	}
	return consumer
}

type syntheticApprovalReviewBlocker struct {
	states      map[string]string
	appliedKeys map[string]bool
	calls       []ApprovalReviewBlock
	applied     int
	failOnce    bool
	failOnCall  int
}

func (b *syntheticApprovalReviewBlocker) BlockPendingApprovalForReview(_ context.Context, block ApprovalReviewBlock) error {
	b.calls = append(b.calls, block)
	if b.failOnCall == len(b.calls) {
		return errors.New("synthetic containment unavailable")
	}
	if b.failOnce {
		b.failOnce = false
		return errors.New("synthetic containment unavailable")
	}
	key := block.ProposalID + "/" + block.OperationID
	if b.appliedKeys[key] {
		if b.states[block.OperationID] != "blocked" {
			return ErrStateConflict
		}
		return nil
	}
	if b.states[block.OperationID] != "approved_pending" {
		return ErrStateConflict
	}
	if b.appliedKeys == nil {
		b.appliedKeys = make(map[string]bool)
	}
	b.appliedKeys[key] = true
	b.states[block.OperationID] = "blocked"
	b.applied++
	return nil
}
