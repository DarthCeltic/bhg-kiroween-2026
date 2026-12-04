package evidence

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestAssertionResolutionIsExactAppendOnlyAndDateScoped(t *testing.T) {
	store, first, second := syntheticAssertionConflict(t)
	date := "2026-11-02"
	claims := currentResolutionClaims(t, store, date)
	knownAt := time.Now().UTC().Add(time.Second)
	query := AssertionKnowledgeQuery{
		Scope:     AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: date, AsKnownAt: knownAt,
	}
	before, err := store.QueryAssertionsAsKnownAt(query)
	if err != nil || before.Outcome != AssertionKnowledgeConflictingValues || before.ResolutionState != AssertionResolutionStateUnresolved {
		t.Fatalf("QueryAssertionsAsKnownAt(before resolution) = (%+v, %v), want unresolved conflict", before, err)
	}

	selected, err := store.RecordAssertionResolution(AssertionResolutionInput{
		Scope: query.Scope, Predicate: query.Predicate, ValidDate: date,
		Action: AssertionResolutionActionSelected, SelectedAssertionID: second.ID, Claims: claims, ActorProof: testResolutionActorProof(1),
	})
	if err != nil {
		t.Fatalf("RecordAssertionResolution(select %q) error = %v", second.ID, err)
	}
	if selected.Action != AssertionResolutionActionSelected || selected.SelectedAssertionID != second.ID || selected.Version != 1 || selected.SupersedesEventID != "" || len(selected.Claims) != 2 {
		t.Fatalf("RecordAssertionResolution() = %+v, want version-one selection bound to both claims", selected)
	}
	for _, claim := range selected.Claims {
		if !validSHA256(claim.AssertionSHA256) {
			t.Errorf("resolution claim %q digest = %q, want SHA-256", claim.AssertionID, claim.AssertionSHA256)
		}
	}
	staleChoice := AssertionResolutionInput{
		Scope: query.Scope, Predicate: query.Predicate, ValidDate: date,
		Action: AssertionResolutionActionSelected, SelectedAssertionID: first.ID, Claims: claims, ActorProof: testResolutionActorProof(2),
	}
	if _, err := store.RecordAssertionResolution(staleChoice); !errors.Is(err, ErrAssertionResolutionConflict) {
		t.Fatalf("RecordAssertionResolution(stale competing choice) error = %v, want stale-resolution conflict", err)
	}
	historyAfterSelection := len(store.Overview().History)
	repeated, err := store.RecordAssertionResolution(AssertionResolutionInput{
		Scope: query.Scope, Predicate: query.Predicate, ValidDate: date,
		Action: AssertionResolutionActionSelected, SelectedAssertionID: second.ID, Claims: claims,
		ActorProof: testResolutionActorProof(3),
	})
	if err != nil || repeated.ID != selected.ID || len(store.Overview().History) != historyAfterSelection {
		t.Fatalf("repeated RecordAssertionResolution() = (%+v, %v), history %d; want idempotent event %q and no new history", repeated, err, len(store.Overview().History), selected.ID)
	}

	query.AsKnownAt = selected.RecordedAt.Add(-time.Nanosecond)
	beforeEvent, err := store.QueryAssertionsAsKnownAt(query)
	if err != nil || beforeEvent.ResolutionState != AssertionResolutionStateUnresolved || beforeEvent.Resolution != nil {
		t.Fatalf("QueryAssertionsAsKnownAt(before event time) = (%+v, %v), want unresolved and no visible resolution", beforeEvent, err)
	}
	query.AsKnownAt = selected.RecordedAt
	selectedView, err := store.QueryAssertionsAsKnownAt(query)
	if err != nil || selectedView.Outcome != AssertionKnowledgeConflictingValues || selectedView.ResolutionState != AssertionResolutionStateOwnerSelected || selectedView.Resolution == nil || selectedView.Resolution.SelectedAssertionID != second.ID || len(selectedView.Assertions) != 2 || len(selectedView.ResolutionHistory) != 1 {
		t.Fatalf("QueryAssertionsAsKnownAt(at event time) = (%+v, %v), want both claims plus an owner selection", selectedView, err)
	}

	withdrawn, err := store.RecordAssertionResolution(AssertionResolutionInput{
		Scope: query.Scope, Predicate: query.Predicate, ValidDate: date,
		Action: AssertionResolutionActionWithdrawn, ExpectedEventID: selected.ID, Claims: claims,
		ActorProof: testResolutionActorProof(4),
	})
	if err != nil {
		t.Fatalf("RecordAssertionResolution(withdraw) error = %v", err)
	}
	if withdrawn.Action != AssertionResolutionActionWithdrawn || withdrawn.SelectedAssertionID != "" || withdrawn.Version != 2 || withdrawn.SupersedesEventID != selected.ID {
		t.Fatalf("withdrawal event = %+v, want version two superseding the selection", withdrawn)
	}
	query.AsKnownAt = withdrawn.RecordedAt
	withdrawnView, err := store.QueryAssertionsAsKnownAt(query)
	if err != nil || withdrawnView.ResolutionState != AssertionResolutionStateWithdrawn || withdrawnView.Outcome != AssertionKnowledgeConflictingValues || len(withdrawnView.ResolutionHistory) != 2 {
		t.Fatalf("QueryAssertionsAsKnownAt(after withdrawal) = (%+v, %v), want unresolved conflict with withdrawn choice", withdrawnView, err)
	}
	query.AsKnownAt = selected.RecordedAt
	historicalView, err := store.QueryAssertionsAsKnownAt(query)
	if err != nil || historicalView.ResolutionState != AssertionResolutionStateOwnerSelected || historicalView.Resolution == nil || historicalView.Resolution.ID != selected.ID || len(historicalView.ResolutionHistory) != 1 {
		t.Fatalf("QueryAssertionsAsKnownAt(historical cutoff) = (%+v, %v), want the prior immutable selection", historicalView, err)
	}

	third := addResolutionClaim(t, store, "USD 110 per hour")
	query.AsKnownAt = time.Now().UTC().Add(time.Second)
	staleView, err := store.QueryAssertionsAsKnownAt(query)
	if err != nil || staleView.Outcome != AssertionKnowledgeConflictingValues || staleView.ResolutionState != AssertionResolutionStateStale || staleView.Resolution == nil || len(staleView.Assertions) != 3 || len(staleView.ResolutionHistory) != 2 {
		t.Fatalf("QueryAssertionsAsKnownAt(after new claim %q) = (%+v, %v), want stale choice and three current claims", third.ID, staleView, err)
	}
	newClaims := currentResolutionClaims(t, store, date)
	replacement, err := store.RecordAssertionResolution(AssertionResolutionInput{
		Scope: query.Scope, Predicate: query.Predicate, ValidDate: date,
		Action: AssertionResolutionActionSelected, SelectedAssertionID: first.ID, ExpectedEventID: withdrawn.ID, Claims: newClaims,
		ActorProof: testResolutionActorProof(5),
	})
	if err != nil {
		t.Fatalf("RecordAssertionResolution(replace stale event) error = %v", err)
	}
	if replacement.Version != 3 || replacement.SupersedesEventID != withdrawn.ID || len(replacement.Claims) != 3 {
		t.Fatalf("replacement event = %+v, want version three bound to the new three-claim set", replacement)
	}
	query.AsKnownAt = replacement.RecordedAt
	replacementView, err := store.QueryAssertionsAsKnownAt(query)
	if err != nil || replacementView.ResolutionState != AssertionResolutionStateOwnerSelected || len(replacementView.ResolutionHistory) != 3 {
		t.Fatalf("QueryAssertionsAsKnownAt(after replacement) = (%+v, %v), want the full three-event chain", replacementView, err)
	}
}

func TestAssertionResolutionRejectsStaleIncompleteAndOutOfScopeChoices(t *testing.T) {
	store, first, second := syntheticAssertionConflict(t)
	claims := currentResolutionClaims(t, store, "2026-11-02")
	base := AssertionResolutionInput{
		Scope:     AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: "2026-11-02", Action: AssertionResolutionActionSelected,
		SelectedAssertionID: first.ID, Claims: claims,
		ActorProof: testResolutionActorProof(10),
	}
	tests := []struct {
		name   string
		change func(*AssertionResolutionInput)
		want   error
	}{
		{name: "missing claim", change: func(input *AssertionResolutionInput) { input.Claims = input.Claims[:1] }, want: ErrInvalid},
		{name: "oversized claim set", change: func(input *AssertionResolutionInput) {
			input.Claims = make([]AssertionResolutionClaim, MaxAssertionResolutionClaims+1)
		}, want: ErrInvalid},
		{name: "stale digest", change: func(input *AssertionResolutionInput) {
			input.Claims[0].AssertionSHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		}, want: ErrAssertionResolutionConflict},
		{name: "selected claim outside current conflict", change: func(input *AssertionResolutionInput) { input.SelectedAssertionID = "ast_outside_scope" }, want: ErrInvalid},
		{name: "wrong scope", change: func(input *AssertionResolutionInput) { input.Scope.ProjectID = "project-other" }, want: ErrAssertionResolutionConflict},
		{name: "invalid action", change: func(input *AssertionResolutionInput) { input.Action = "automatic" }, want: ErrInvalid},
		{name: "withdrawal with selected claim", change: func(input *AssertionResolutionInput) { input.Action = AssertionResolutionActionWithdrawn }, want: ErrInvalid},
		{name: "invalid effective date", change: func(input *AssertionResolutionInput) { input.ValidDate = "2026-11-2" }, want: ErrInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := base
			input.Claims = append([]AssertionResolutionClaim(nil), base.Claims...)
			test.change(&input)
			if _, err := store.RecordAssertionResolution(input); !errors.Is(err, test.want) {
				t.Errorf("RecordAssertionResolution(%s) error = %v, want %v", test.name, err, test.want)
			}
		})
	}

	if len(store.Overview().AssertionResolutionEvents) != 0 {
		t.Fatal("rejected resolution requests appended an event")
	}
	if _, err := store.RecordAssertionResolution(base); err != nil {
		t.Fatalf("RecordAssertionResolution(valid conflict) error = %v", err)
	}
	if _, err := store.RetractAssertion(second.ID, second.Version); err != nil {
		t.Fatal(err)
	}
	stale := base
	stale.Claims = append([]AssertionResolutionClaim(nil), claims...)
	stale.ActorProof = testResolutionActorProof(11)
	if _, err := store.RecordAssertionResolution(stale); !errors.Is(err, ErrAssertionResolutionConflict) {
		t.Fatalf("RecordAssertionResolution(after retraction) error = %v, want stale-conflict error", err)
	}
}

func TestAssertionResolutionEventsAndOverviewDoNotShareClaimSlices(t *testing.T) {
	store, first, _ := syntheticAssertionConflict(t)
	event, err := store.RecordAssertionResolution(AssertionResolutionInput{
		Scope:     AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: "2026-11-02", Action: AssertionResolutionActionSelected,
		SelectedAssertionID: first.ID, Claims: currentResolutionClaims(t, store, "2026-11-02"),
		ActorProof: testResolutionActorProof(20),
	})
	if err != nil {
		t.Fatal(err)
	}
	event.Claims[0].AssertionID = "mutated-return-value"
	overview := store.Overview()
	if overview.AssertionResolutionEvents[0].Claims[0].AssertionID == "mutated-return-value" {
		t.Fatal("returned assertion-resolution event shared mutable claim storage with the store")
	}
	overview.AssertionResolutionEvents[0].Claims[0].AssertionID = "mutated-overview"
	if store.Overview().AssertionResolutionEvents[0].Claims[0].AssertionID == "mutated-overview" {
		t.Fatal("Overview() shared mutable assertion-resolution claim storage with the store")
	}
}

func TestAssertionResolutionRequiresFreshChallengePerNewEvent(t *testing.T) {
	store, first, _ := syntheticAssertionConflict(t)
	claims := currentResolutionClaims(t, store, "2026-11-02")
	selected, err := store.RecordAssertionResolution(AssertionResolutionInput{
		Scope: AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: "2026-11-02", Action: AssertionResolutionActionSelected,
		SelectedAssertionID: first.ID, Claims: claims, ActorProof: testResolutionActorProof(30),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.RecordAssertionResolution(AssertionResolutionInput{
		Scope: AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: "2026-11-02", Action: AssertionResolutionActionWithdrawn,
		ExpectedEventID: selected.ID, Claims: claims, ActorProof: selected.ActorProof,
	})
	if !errors.Is(err, ErrInvalid) || len(store.Overview().AssertionResolutionEvents) != 1 {
		t.Fatalf("resolution with reused challenge = %v/events %d, want rejected with event count unchanged", err, len(store.Overview().AssertionResolutionEvents))
	}
}

func TestAssertionResolutionRejectsMissingActorProof(t *testing.T) {
	store, first, _ := syntheticAssertionConflict(t)
	_, err := store.RecordAssertionResolution(AssertionResolutionInput{
		Scope: AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		Predicate: "hourly rate", ValidDate: "2026-11-02", Action: AssertionResolutionActionSelected,
		SelectedAssertionID: first.ID, Claims: currentResolutionClaims(t, store, "2026-11-02"),
	})
	if !errors.Is(err, ErrInvalid) || len(store.Overview().AssertionResolutionEvents) != 0 {
		t.Fatalf("resolution without actor proof = %v/events %d, want rejection and no event", err, len(store.Overview().AssertionResolutionEvents))
	}
}

func testResolutionActorProof(challenge int) AssertionResolutionActorProof {
	verifiedAt := time.Now().UTC()
	return AssertionResolutionActorProof{
		ActionSHA256: fmt.Sprintf("%064x", 1), ChallengeID: fmt.Sprintf("%032x", challenge),
		CredentialSHA256: fmt.Sprintf("%064x", 2), VerifiedAt: verifiedAt, ExpiresAt: verifiedAt.Add(5 * time.Minute),
	}
}

func syntheticAssertionConflict(t *testing.T) (*Store, Assertion, Assertion) {
	t.Helper()
	store := NewStore()
	first := addResolutionClaim(t, store, "USD 75 per hour")
	second := addResolutionClaim(t, store, "USD 90 per hour")
	return store, first, second
}

func addResolutionClaim(t *testing.T, store *Store, value string) Assertion {
	t.Helper()
	content := []byte("Synthetic agreement states rate " + value + ".")
	source, err := store.ImportWithScope(content, "synthetic-rate.txt", "text/plain", "", "project-resolution", "agreement-resolution")
	if err != nil {
		t.Fatalf("ImportWithScope(synthetic source) error = %v", err)
	}
	span, err := store.CreateSpan(source.ID, 0, len(content))
	if err != nil {
		t.Fatalf("CreateSpan(synthetic source) error = %v", err)
	}
	assertion, err := store.AcceptAssertion(AssertionInput{
		SpanID: span.ID, ProjectID: "project-resolution", AgreementID: "agreement-resolution",
		Predicate: "hourly rate", Value: value, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if err != nil {
		t.Fatalf("AcceptAssertion(synthetic claim %q) error = %v", value, err)
	}
	return assertion
}

func currentResolutionClaims(t *testing.T, store *Store, validDate string) []AssertionResolutionClaim {
	t.Helper()
	date, err := parseValidDate(validDate)
	if err != nil {
		t.Fatal(err)
	}
	overview := store.Overview()
	current, conflict := CurrentAssertionsForDateInScope(overview.Assertions,
		AssertionScope{ProjectID: "project-resolution", AgreementID: "agreement-resolution"},
		"hourly rate", date, overview.AssertionRetractions)
	if !conflict {
		t.Fatal("CurrentAssertionsForDateInScope() conflict = false, want synthetic conflicting claims")
	}
	claims, err := assertionResolutionClaims(current)
	if err != nil {
		t.Fatalf("assertionResolutionClaims() error = %v", err)
	}
	return claims
}
