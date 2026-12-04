package dream

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestSyntheticProposalBindsQuoteToExactFixtureAndOnlyProposalState(t *testing.T) {
	t.Parallel()
	cycle := NewCycle()

	proposal, created, err := cycle.CreateSyntheticProposal()
	if err != nil {
		t.Fatalf("CreateSyntheticProposal() error = %v, want nil", err)
	}
	if !created || proposal.State != StatePending || !proposal.SessionOnly || !proposal.ProposalOnly {
		t.Fatalf("CreateSyntheticProposal() = created %t proposal %+v, want a new session-only pending proposal", created, proposal)
	}
	if !validReviewDigest(proposal.ReviewSHA256) || proposal.ReviewSHA256 != syntheticProposalReviewSHA256(proposal) {
		t.Errorf("proposal review binding = %q, want digest of exact source/assertion review", proposal.ReviewSHA256)
	}
	if proposal.Evidence.FixtureID != SyntheticFixtureID || proposal.Evidence.OwnerValidation != "accepted_by_owner" || proposal.Evidence.AssertionVersion != 1 {
		t.Errorf("proposal evidence = %+v, want exact accepted synthetic fixture identity/version", proposal.Evidence)
	}
	if proposal.Evidence.EndByte-proposal.Evidence.StartByte != len([]byte(proposal.Evidence.Quote)) || len(proposal.Evidence.SourceSHA256) != 64 {
		t.Errorf("proposal evidence span/digest = %d/%d/%q, want exact UTF-8 quote byte range and SHA-256", proposal.Evidence.StartByte, proposal.Evidence.EndByte, proposal.Evidence.SourceSHA256)
	}
	fixtureText := "SYNTHETIC AGREEMENT\nThe monthly service cap is USD 400 per billing month.\nThis training fixture is not a real agreement.\n"
	wantStart := strings.Index(fixtureText, proposal.Evidence.Quote)
	wantDigest := sha256.Sum256([]byte(fixtureText))
	if proposal.Evidence.SourceSHA256 != hex.EncodeToString(wantDigest[:]) || proposal.Evidence.SourceByteLength != len([]byte(fixtureText)) ||
		proposal.Evidence.StartByte != wantStart || proposal.Evidence.EndByte != wantStart+len([]byte(proposal.Evidence.Quote)) {
		t.Errorf("proposal source binding = digest %q length %d span %d:%d, want exact synthetic UTF-8 fixture digest/length/span", proposal.Evidence.SourceSHA256, proposal.Evidence.SourceByteLength, proposal.Evidence.StartByte, proposal.Evidence.EndByte)
	}
	if proposal.Candidate == "" || !strings.Contains(proposal.Uncertainty, "Low confidence") || !strings.Contains(proposal.Uncertainty, "does not independently verify") {
		t.Errorf("proposal candidate/uncertainty = %q/%q, want bounded candidate and explicit uncertainty", proposal.Candidate, proposal.Uncertainty)
	}
	if effects := BoundaryEffects(); effects != (Effects{}) {
		t.Errorf("BoundaryEffects() = %+v, want every mutation/external effect false", effects)
	}

	replayed, created, err := cycle.CreateSyntheticProposal()
	if err != nil || created || replayed.ID != proposal.ID || replayed.State != StatePending {
		t.Errorf("CreateSyntheticProposal() replay = (%+v, %t, %v), want same pending proposal without a new record", replayed, created, err)
	}
}

func TestSyntheticProposalDecisionIsProposalOnlyIdempotentAndConflictSafe(t *testing.T) {
	t.Parallel()
	cycle := NewCycle()
	proposal, _, err := cycle.CreateSyntheticProposal()
	if err != nil {
		t.Fatalf("CreateSyntheticProposal() error = %v, want nil", err)
	}

	accepted, err := cycle.Decide(proposal.ID, StateAccepted, proposal.ReviewSHA256)
	if err != nil || accepted.State != StateAccepted || accepted.DecisionAt == nil || accepted.DecisionAt.IsZero() {
		t.Fatalf("Decide(%q, %q) = (%+v, %v), want proposal accepted as proposal", proposal.ID, StateAccepted, accepted, err)
	}
	if accepted.ReviewSHA256 != proposal.ReviewSHA256 {
		t.Errorf("review digest after decision = %q, want unchanged immutable digest %q", accepted.ReviewSHA256, proposal.ReviewSHA256)
	}
	if len(accepted.DecisionHistory) != 1 {
		t.Fatalf("Decide(%q, %q) decision history = %+v, want one session-only receipt", proposal.ID, StateAccepted, accepted.DecisionHistory)
	}
	event := accepted.DecisionHistory[0]
	if event.ProposalID != proposal.ID || event.Sequence != 1 || event.Decision != StateAccepted || event.ReviewSHA256 != proposal.ReviewSHA256 ||
		!event.OccurredAt.Equal(*accepted.DecisionAt) || !event.SessionOnly || !event.ProposalOnly {
		t.Errorf("Decide(%q, %q) receipt = %+v, want exact proposal/review decision binding in this session", proposal.ID, StateAccepted, event)
	}
	retry, err := cycle.Decide(proposal.ID, StateAccepted, proposal.ReviewSHA256)
	if err != nil || retry.State != StateAccepted || retry.DecisionAt == nil || accepted.DecisionAt == nil || !retry.DecisionAt.Equal(*accepted.DecisionAt) || len(retry.DecisionHistory) != 1 || retry.DecisionHistory[0] != event {
		t.Errorf("Decide(%q, %q) retry = (%+v, %v), want idempotent same decision", proposal.ID, StateAccepted, retry, err)
	}
	if _, err := cycle.Decide(proposal.ID, StateRejected, proposal.ReviewSHA256); !errors.Is(err, ErrDecisionConflict) {
		t.Errorf("Decide(%q, %q) after acceptance error = %v, want ErrDecisionConflict", proposal.ID, StateRejected, err)
	}
	accepted.DecisionHistory[0].Decision = StateRejected
	if got := cycle.List(); len(got) != 1 || got[0].State != StateAccepted || len(got[0].DecisionHistory) != 1 || got[0].DecisionHistory[0] != event {
		t.Errorf("List() after proposal decision = %+v, want one accepted-as-proposal session record", got)
	}
}

func TestSyntheticProposalDecisionRejectsStaleEvidenceReviewWithoutMutation(t *testing.T) {
	t.Parallel()
	cycle := NewCycle()
	proposal, _, err := cycle.CreateSyntheticProposal()
	if err != nil {
		t.Fatalf("CreateSyntheticProposal() error = %v", err)
	}
	if _, err := cycle.Decide(proposal.ID, StateAccepted, strings.Repeat("f", 64)); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("Decide() with unrelated review digest error = %v, want ErrStaleReview", err)
	}
	cycle.mu.Lock()
	changed := cycle.proposals[proposal.ID]
	changed.Evidence.AssertionVersion++
	changed.ReviewSHA256 = syntheticProposalReviewSHA256(changed)
	cycle.proposals[proposal.ID] = changed
	cycle.mu.Unlock()

	if _, err := cycle.Decide(proposal.ID, StateAccepted, proposal.ReviewSHA256); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("Decide() after evidence version changed error = %v, want ErrStaleReview", err)
	}
	if got := cycle.List(); len(got) != 1 || got[0].State != StatePending || got[0].DecisionAt != nil {
		t.Fatalf("List() after stale decision = %+v, want unchanged pending proposal", got)
	}
}

func TestSyntheticProposalConcurrentCreateIsIdempotent(t *testing.T) {
	t.Parallel()
	cycle := NewCycle()
	var wait sync.WaitGroup
	ids := make(chan string, 12)
	errs := make(chan error, 12)
	for range 12 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			proposal, _, err := cycle.CreateSyntheticProposal()
			if err != nil {
				errs <- err
				return
			}
			ids <- proposal.ID
		}()
	}
	wait.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Errorf("CreateSyntheticProposal() concurrent error = %v, want nil", err)
	}
	wantID := ""
	for id := range ids {
		if wantID == "" {
			wantID = id
			continue
		}
		if id != wantID {
			t.Errorf("CreateSyntheticProposal() concurrent ID = %q, want idempotent %q", id, wantID)
		}
	}
	if got := len(cycle.List()); got != 1 {
		t.Errorf("List() after concurrent create = %d records, want one idempotent proposal", got)
	}
}

func TestModelProposalMustMatchExactSyntheticSourceAndIsRetainedForReview(t *testing.T) {
	t.Parallel()
	cycle := NewCycle()
	source := SyntheticSource()
	quote := []byte("The monthly service cap is USD 400 per billing month.")
	start := bytes.Index(source, quote)
	modelDigest := strings.Repeat("a", 64)
	candidates := []ModelProposalCandidate{
		{
			Predicate: "monthly service cap", Value: "USD 400 per billing month", ValueCheckStatus: "markers_match",
			Quote: string(quote), StartByte: start, EndByte: start + len(quote),
			SourceID: "src-dream-synthetic-001", SourceSHA256: SyntheticAcceptedEvidence().SourceSHA256,
			ModelName: "qwen-local", ModelDigest: modelDigest, Status: "untrusted_proposal",
		},
	}
	proposals, err := cycle.RetainModelProposals("grant-run-1", "qwen-local", modelDigest, candidates)
	if err != nil || len(proposals) != 1 {
		t.Fatalf("RetainModelProposals(exact synthetic candidate) = %d proposals, %v; want one retained proposal", len(proposals), err)
	}
	proposal := proposals[0]
	if proposal.State != StatePending || !proposal.SessionOnly || !proposal.ProposalOnly || proposal.ModelQualificationStatus != "not_qualified" ||
		proposal.SourceSHA256 != SyntheticAcceptedEvidence().SourceSHA256 || proposal.ModelDigest != modelDigest || proposal.ValueCheckStatus != "markers_match" {
		t.Errorf("retained Dream model proposal = %+v; want exact source/model provenance, unqualified pending proposal-only state", proposal)
	}
	if !validReviewDigest(proposal.ReviewSHA256) || proposal.ReviewSHA256 != modelProposalReviewSHA256(proposal) {
		t.Errorf("model proposal review binding = %q, want digest of exact source/model/quote review", proposal.ReviewSHA256)
	}
	if got := cycle.ListModelProposals(); len(got) != 1 || got[0].ID != proposal.ID {
		t.Errorf("ListModelProposals() = %+v; want the retained proposal by exact identity", got)
	}
	accepted, err := cycle.DecideModelProposal(proposal.ID, StateAccepted, proposal.ReviewSHA256)
	if err != nil || accepted.State != StateAccepted || accepted.DecisionAt == nil {
		t.Errorf("DecideModelProposal(%q, %q) = %+v, %v; want an accepted-as-proposal session result", proposal.ID, StateAccepted, accepted, err)
	}
	if len(accepted.DecisionHistory) != 1 || accepted.DecisionHistory[0].ProposalID != proposal.ID ||
		accepted.DecisionHistory[0].Decision != StateAccepted || accepted.DecisionHistory[0].ReviewSHA256 != proposal.ReviewSHA256 ||
		!accepted.DecisionHistory[0].SessionOnly || !accepted.DecisionHistory[0].ProposalOnly {
		t.Errorf("DecideModelProposal(%q, %q) decision history = %+v, want source/model-bound session-only proposal receipt", proposal.ID, StateAccepted, accepted.DecisionHistory)
	}
	if accepted.ReviewSHA256 != proposal.ReviewSHA256 {
		t.Errorf("model review digest after decision = %q, want unchanged immutable digest %q", accepted.ReviewSHA256, proposal.ReviewSHA256)
	}
	replay, err := cycle.DecideModelProposal(proposal.ID, StateAccepted, proposal.ReviewSHA256)
	if err != nil || replay.State != StateAccepted || len(replay.DecisionHistory) != 1 || replay.DecisionHistory[0] != accepted.DecisionHistory[0] {
		t.Errorf("DecideModelProposal(%q, same choice) = %+v, %v; want idempotent accepted result", proposal.ID, replay, err)
	}
	if _, err := cycle.DecideModelProposal(proposal.ID, StateRejected, proposal.ReviewSHA256); !errors.Is(err, ErrDecisionConflict) {
		t.Errorf("DecideModelProposal(%q, conflicting choice) error = %v; want ErrDecisionConflict", proposal.ID, err)
	}
}

func TestModelProposalDecisionHistoryCopiesCannotMutateSessionReceipt(t *testing.T) {
	t.Parallel()
	cycle := NewCycle()
	source := SyntheticSource()
	quote := []byte("The monthly service cap is USD 400 per billing month.")
	start := bytes.Index(source, quote)
	proposals, err := cycle.RetainModelProposals("grant-run-copy", "qwen-local", strings.Repeat("a", 64), []ModelProposalCandidate{{
		Predicate: "monthly service cap", Value: "USD 400 per billing month", ValueCheckStatus: "markers_match",
		Quote: string(quote), StartByte: start, EndByte: start + len(quote), SourceID: SyntheticAcceptedEvidence().SourceID,
		SourceSHA256: SyntheticAcceptedEvidence().SourceSHA256, ModelName: "qwen-local", ModelDigest: strings.Repeat("a", 64), Status: "untrusted_proposal",
	}})
	if err != nil || len(proposals) != 1 {
		t.Fatalf("RetainModelProposals(exact synthetic candidate) = %d proposals, %v; want one", len(proposals), err)
	}
	decided, err := cycle.DecideModelProposal(proposals[0].ID, StateRejected, proposals[0].ReviewSHA256)
	if err != nil || len(decided.DecisionHistory) != 1 {
		t.Fatalf("DecideModelProposal(%q, %q) = %+v, %v; want one receipt", proposals[0].ID, StateRejected, decided, err)
	}
	want := decided.DecisionHistory[0]
	decided.DecisionHistory[0].ReviewSHA256 = strings.Repeat("f", 64)
	listed := cycle.ListModelProposals()
	if len(listed) != 1 || len(listed[0].DecisionHistory) != 1 || listed[0].DecisionHistory[0] != want {
		t.Errorf("ListModelProposals() after modifying returned decision receipt = %+v, want untouched session receipt %+v", listed, want)
	}
}

func TestModelProposalDecisionRejectsStaleSourceOrModelReviewWithoutMutation(t *testing.T) {
	t.Parallel()
	cycle := NewCycle()
	source := SyntheticSource()
	quote := []byte("The monthly service cap is USD 400 per billing month.")
	start := bytes.Index(source, quote)
	proposals, err := cycle.RetainModelProposals("grant-run-stale", "qwen-local", strings.Repeat("a", 64), []ModelProposalCandidate{{
		Predicate: "monthly service cap", Value: "USD 400 per billing month", ValueCheckStatus: "markers_match",
		Quote: string(quote), StartByte: start, EndByte: start + len(quote), SourceID: SyntheticAcceptedEvidence().SourceID,
		SourceSHA256: SyntheticAcceptedEvidence().SourceSHA256, ModelName: "qwen-local", ModelDigest: strings.Repeat("a", 64), Status: "untrusted_proposal",
	}})
	if err != nil || len(proposals) != 1 {
		t.Fatalf("RetainModelProposals() = %d proposals, %v; want one", len(proposals), err)
	}
	proposal := proposals[0]
	if _, err := cycle.DecideModelProposal(proposal.ID, StateAccepted, strings.Repeat("f", 64)); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("DecideModelProposal() with wrong digest error = %v, want ErrStaleReview", err)
	}
	cycle.mu.Lock()
	changed := cycle.modelProposals[proposal.ID]
	changed.ModelDigest = strings.Repeat("b", 64)
	changed.ReviewSHA256 = modelProposalReviewSHA256(changed)
	cycle.modelProposals[proposal.ID] = changed
	cycle.mu.Unlock()

	if _, err := cycle.DecideModelProposal(proposal.ID, StateAccepted, proposal.ReviewSHA256); !errors.Is(err, ErrStaleReview) {
		t.Fatalf("DecideModelProposal() after model binding changed error = %v, want ErrStaleReview", err)
	}
	if got := cycle.ListModelProposals(); len(got) != 1 || got[0].State != StatePending || got[0].DecisionAt != nil {
		t.Fatalf("ListModelProposals() after stale decision = %+v, want unchanged pending proposal", got)
	}
}

func TestModelProposalRejectsMisboundOrForgedCandidateWithoutRetention(t *testing.T) {
	t.Parallel()
	source := SyntheticSource()
	quote := []byte("The monthly service cap is USD 400 per billing month.")
	start := bytes.Index(source, quote)
	valid := ModelProposalCandidate{
		Predicate: "monthly service cap", Value: "USD 400 per billing month", ValueCheckStatus: "markers_match",
		Quote: string(quote), StartByte: start, EndByte: start + len(quote),
		SourceID: "src-dream-synthetic-001", SourceSHA256: SyntheticAcceptedEvidence().SourceSHA256,
		ModelName: "qwen-local", ModelDigest: strings.Repeat("b", 64), Status: "untrusted_proposal",
	}
	for _, testCase := range []struct {
		name   string
		mutate func(*ModelProposalCandidate)
	}{
		{name: "wrong source digest", mutate: func(candidate *ModelProposalCandidate) { candidate.SourceSHA256 = strings.Repeat("c", 64) }},
		{name: "wrong model digest", mutate: func(candidate *ModelProposalCandidate) { candidate.ModelDigest = strings.Repeat("d", 64) }},
		{name: "forged quote span", mutate: func(candidate *ModelProposalCandidate) { candidate.Quote = "Not present in fixture." }},
		{name: "forged matching value markers", mutate: func(candidate *ModelProposalCandidate) { candidate.Value = "USD 900 per billing month" }},
		{name: "forged missing value markers", mutate: func(candidate *ModelProposalCandidate) { candidate.ValueCheckStatus = "markers_missing" }},
		{name: "candidate cannot assert authority", mutate: func(candidate *ModelProposalCandidate) { candidate.Status = "accepted" }},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			cycle := NewCycle()
			candidate := valid
			testCase.mutate(&candidate)
			got, err := cycle.RetainModelProposals("grant-run-2", "qwen-local", strings.Repeat("b", 64), []ModelProposalCandidate{candidate})
			if !errors.Is(err, ErrInvalidRequest) || len(got) != 0 || len(cycle.ListModelProposals()) != 0 {
				t.Errorf("RetainModelProposals(%s) = %+v, %v; want fail closed with no retained proposal", testCase.name, got, err)
			}
		})
	}
}

func TestModelProposalOwnerEditIsReviewBoundAndExactRetryIsIdempotent(t *testing.T) {
	t.Parallel()
	cycle, original := retainedModelProposalForTest(t, "owner-edit")
	updatedPredicate := "Owner-reviewed monthly service cap"
	updatedValue := "USD 900 per billing month"

	updated, err := cycle.EditModelProposal(original.ID, original.ReviewSHA256, updatedPredicate, updatedValue)
	if err != nil {
		t.Fatalf("EditModelProposal(%q, exact review, owner wording) = %+v, %v; want one revised session proposal", original.ID, updated, err)
	}
	if updated.Predicate != updatedPredicate || updated.Value != updatedValue || updated.ReviewSHA256 == original.ReviewSHA256 ||
		updated.ValueCheckStatus != "markers_missing" || updated.State != StatePending || !updated.SessionOnly || !updated.ProposalOnly {
		t.Errorf("EditModelProposal() result = %+v; want edited pending proposal, recomputed marker warning, and session/proposal-only flags", updated)
	}
	if updated.Quote != original.Quote || updated.StartByte != original.StartByte || updated.EndByte != original.EndByte ||
		updated.SourceID != original.SourceID || updated.SourceFilename != original.SourceFilename || updated.SourceSHA256 != original.SourceSHA256 ||
		updated.SourceByteLength != original.SourceByteLength || updated.ModelName != original.ModelName || updated.ModelDigest != original.ModelDigest ||
		updated.ModelQualificationStatus != original.ModelQualificationStatus {
		t.Errorf("EditModelProposal() changed immutable source/model binding: got %+v, original %+v", updated, original)
	}
	if len(updated.EditHistory) != 1 {
		t.Fatalf("EditModelProposal() edit history = %+v, want one append-only edit event", updated.EditHistory)
	}
	event := updated.EditHistory[0]
	if event.ProposalID != updated.ID || event.Sequence != 1 || event.PreviousReviewSHA256 != original.ReviewSHA256 ||
		event.PreviousPredicate != original.Predicate || event.PreviousValue != original.Value ||
		event.PreviousValueCheckStatus != original.ValueCheckStatus || event.ReviewSHA256 != updated.ReviewSHA256 ||
		event.Predicate != updatedPredicate || event.Value != updatedValue || event.ValueCheckStatus != updated.ValueCheckStatus ||
		event.OccurredAt.IsZero() || !event.SessionOnly || !event.ProposalOnly {
		t.Errorf("EditModelProposal() receipt = %+v; want exact old/new review, owner text, and session-only proposal-only flags", event)
	}

	replay, err := cycle.EditModelProposal(original.ID, original.ReviewSHA256, updatedPredicate, updatedValue)
	if err != nil || !reflect.DeepEqual(replay, updated) {
		t.Errorf("EditModelProposal() exact retry = %+v, %v; want identical original outcome %+v", replay, err, updated)
	}
	if _, err := cycle.EditModelProposal(original.ID, original.ReviewSHA256, updatedPredicate, "USD 400"); !errors.Is(err, ErrStaleReview) {
		t.Errorf("EditModelProposal() mismatched retry on old review error = %v; want ErrStaleReview", err)
	}
	current := cycle.ListModelProposals()
	if len(current) != 1 || !reflect.DeepEqual(current[0], updated) {
		t.Errorf("ListModelProposals() after replay/mismatch = %+v; want unchanged exact revised proposal %+v", current, updated)
	}
	if _, err := cycle.EditModelProposal(original.ID, updated.ReviewSHA256, updatedPredicate, "USD 900 per billing month"); err != nil {
		t.Errorf("EditModelProposal() no-op retry with current digest error = %v; want same outcome without another event", err)
	}
	current = cycle.ListModelProposals()
	if len(current[0].EditHistory) != 1 {
		t.Errorf("ListModelProposals() after no-op retry has %d edit events, want one", len(current[0].EditHistory))
	}
	if _, err := cycle.DecideModelProposal(original.ID, StateAccepted, original.ReviewSHA256); !errors.Is(err, ErrStaleReview) {
		t.Errorf("DecideModelProposal() with pre-edit review error = %v; want ErrStaleReview", err)
	}
	accepted, err := cycle.DecideModelProposal(original.ID, StateAccepted, updated.ReviewSHA256)
	if err != nil || accepted.State != StateAccepted || len(accepted.EditHistory) != 1 || accepted.DecisionHistory[0].ReviewSHA256 != updated.ReviewSHA256 {
		t.Errorf("DecideModelProposal() on fresh edited review = %+v, %v; want separate decision bound to edited digest", accepted, err)
	}
}

func TestModelProposalEditRejectsChangedQuoteSourceOrModelBinding(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name   string
		mutate func(*ModelProposal)
	}{
		{name: "quote bytes", mutate: func(proposal *ModelProposal) { proposal.Quote = "forged synthetic quote" }},
		{name: "quote span", mutate: func(proposal *ModelProposal) { proposal.StartByte++ }},
		{name: "source identity", mutate: func(proposal *ModelProposal) { proposal.SourceID = "src-other" }},
		{name: "source digest", mutate: func(proposal *ModelProposal) { proposal.SourceSHA256 = strings.Repeat("b", 64) }},
		{name: "qualification", mutate: func(proposal *ModelProposal) { proposal.ModelQualificationStatus = "qualified" }},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			cycle, original := retainedModelProposalForTest(t, "binding-"+testCase.name)
			cycle.mu.Lock()
			corrupted := cycle.modelProposals[original.ID]
			testCase.mutate(&corrupted)
			corrupted.ReviewSHA256 = modelProposalReviewSHA256(corrupted)
			cycle.modelProposals[original.ID] = corrupted
			cycle.mu.Unlock()

			if _, err := cycle.EditModelProposal(original.ID, original.ReviewSHA256, "Owner edit", "USD 400"); !errors.Is(err, ErrStaleReview) {
				t.Fatalf("EditModelProposal() after %s changed = %v, want ErrStaleReview", testCase.name, err)
			}
			got := cycle.ListModelProposals()
			if len(got) != 1 || !reflect.DeepEqual(got[0], corrupted) {
				t.Errorf("ListModelProposals() after %s mismatch = %+v; want unchanged corrupted session record %+v", testCase.name, got, corrupted)
			}
		})
	}
}

func TestModelProposalEditAndDecisionRejectCorruptEditHistory(t *testing.T) {
	t.Parallel()
	cycle, original := retainedModelProposalForTest(t, "corrupt-edit-history")
	updated, err := cycle.EditModelProposal(original.ID, original.ReviewSHA256, "Owner-reviewed monthly cap", "USD 900")
	if err != nil || len(updated.EditHistory) != 1 {
		t.Fatalf("EditModelProposal() before history corruption = %+v, %v; want one edit", updated, err)
	}
	cycle.mu.Lock()
	corrupted := cycle.modelProposals[original.ID]
	corrupted.EditHistory[0].PreviousValue = "USD 999 per billing month"
	cycle.modelProposals[original.ID] = corrupted
	cycle.mu.Unlock()

	if _, err := cycle.EditModelProposal(original.ID, updated.ReviewSHA256, "Second owner edit", "USD 400"); !errors.Is(err, ErrStaleReview) {
		t.Errorf("EditModelProposal() after edit-history tamper = %v, want ErrStaleReview", err)
	}
	if _, err := cycle.DecideModelProposal(original.ID, StateAccepted, updated.ReviewSHA256); !errors.Is(err, ErrStaleReview) {
		t.Errorf("DecideModelProposal() after edit-history tamper = %v, want ErrStaleReview", err)
	}
	got := cycle.ListModelProposals()
	if len(got) != 1 || !reflect.DeepEqual(got[0], corrupted) {
		t.Errorf("ListModelProposals() after failed corrupt-history operations = %+v; want unchanged session record %+v", got, corrupted)
	}
}

func TestModelProposalEditHistoryCopiesCannotMutateSessionReceipt(t *testing.T) {
	t.Parallel()
	cycle, original := retainedModelProposalForTest(t, "edit-history-copy")
	edited, err := cycle.EditModelProposal(original.ID, original.ReviewSHA256, "Owner wording", "USD 400")
	if err != nil || len(edited.EditHistory) != 1 {
		t.Fatalf("EditModelProposal() = %+v, %v; want one edit receipt", edited, err)
	}
	want := edited.EditHistory[0]
	edited.EditHistory[0].Value = "mutated caller copy"
	edited.EditHistory[0].ReviewSHA256 = strings.Repeat("f", 64)
	listed := cycle.ListModelProposals()
	if len(listed) != 1 || len(listed[0].EditHistory) != 1 || listed[0].EditHistory[0] != want {
		t.Errorf("ListModelProposals() after changing returned edit history = %+v; want unchanged session event %+v", listed, want)
	}
}

func retainedModelProposalForTest(t *testing.T, runID string) (*Cycle, ModelProposal) {
	t.Helper()
	cycle := NewCycle()
	source := SyntheticSource()
	quote := SyntheticAcceptedEvidence().Quote
	start := bytes.Index(source, []byte(quote))
	proposals, err := cycle.RetainModelProposals(runID, "qwen-local", strings.Repeat("a", 64), []ModelProposalCandidate{{
		Predicate: "monthly service cap", Value: "USD 400 per billing month", ValueCheckStatus: "markers_match",
		Quote: quote, StartByte: start, EndByte: start + len([]byte(quote)),
		SourceID: SyntheticAcceptedEvidence().SourceID, SourceSHA256: SyntheticAcceptedEvidence().SourceSHA256,
		ModelName: "qwen-local", ModelDigest: strings.Repeat("a", 64), Status: "untrusted_proposal",
	}})
	if err != nil || len(proposals) != 1 {
		t.Fatalf("RetainModelProposals(%q, exact synthetic candidate) = %+v, %v; want one retained proposal", runID, proposals, err)
	}
	return cycle, proposals[0]
}
