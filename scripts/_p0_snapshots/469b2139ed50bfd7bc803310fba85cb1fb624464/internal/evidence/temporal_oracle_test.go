package evidence

import (
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// This test uses a deliberately small, direct reference implementation rather
// than the production selection helpers. Its fixture checks that the public
// bitemporal query applies scope, valid-date, recorded-time, supersession, and
// retraction rules together instead of treating any one timestamp as a latest
// value shortcut.
func TestAssertionsAsKnownAtMatchesIndependentTemporalOracle(t *testing.T) {
	baseAt := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC)
	amendmentAt := time.Date(2026, time.February, 1, 9, 30, 0, 0, time.UTC)
	retractionAt := time.Date(2026, time.March, 5, 16, 0, 0, 0, time.UTC)
	futureAt := time.Date(2026, time.April, 1, 8, 0, 0, 0, time.UTC)
	assertions := []Assertion{
		{ID: "base-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: " USD 75 ", RecordedAt: baseAt},
		{ID: "same-rate-source", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "RATE", Value: "USD 75", RecordedAt: baseAt.Add(time.Minute)},
		{ID: "amended-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 90", ValidFrom: "2026-02-01", ValidUntil: "2026-03-01", SupersedesAssertion: "base-rate", RecordedAt: amendmentAt},
		{ID: "later-rate-conflict", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 80", ValidFrom: "2026-04-01", ValidUntil: "2026-05-01", RecordedAt: baseAt.Add(2 * time.Minute)},
		{ID: "retracted-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 70", Version: 1, ValidFrom: "2026-01-01", ValidUntil: "2026-04-01", RecordedAt: baseAt.Add(3 * time.Minute)},
		{ID: "future-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 999", Version: 1, RecordedAt: futureAt},
		{ID: "other-project", ProjectID: "project-b", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 1", SupersedesAssertion: "base-rate", RecordedAt: baseAt},
		{ID: "other-agreement", ProjectID: "project-a", AgreementID: "agreement-b", Predicate: "rate", Value: "USD 2", RecordedAt: baseAt},
		{ID: "other-predicate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "term", Value: "net 30", RecordedAt: baseAt},
	}
	retractions := []AssertionRetraction{
		{AssertionID: "retracted-rate", AssertionVersion: 1, RetractedAt: retractionAt},
		{AssertionID: "future-rate", AssertionVersion: 1, RetractedAt: futureAt.Add(time.Hour)},
	}
	validDates := []string{"2026-01-31", "2026-02-01", "2026-02-28", "2026-03-01", "2026-04-01", "2026-04-30", "2026-05-01"}
	knownCutoffs := []time.Time{
		baseAt.Add(-time.Nanosecond), baseAt, baseAt.Add(2 * time.Minute),
		amendmentAt.Add(-time.Nanosecond), amendmentAt, amendmentAt.Add(time.Minute),
		retractionAt.Add(-time.Nanosecond), retractionAt, futureAt.Add(time.Nanosecond),
		futureAt.Add(2 * time.Hour),
	}
	permutations := [][]Assertion{
		append([]Assertion(nil), assertions...),
		reverseAssertions(assertions),
	}

	for permutationIndex, input := range permutations {
		for _, validDate := range validDates {
			for _, asKnownAt := range knownCutoffs {
				query := AssertionKnowledgeQuery{
					Scope:     AssertionScope{ProjectID: "project-a", AgreementID: "agreement-a"},
					Predicate: "rate", ValidDate: validDate, AsKnownAt: asKnownAt,
				}
				want := independentTemporalExpectation(input, retractions, query)
				got, err := AssertionsAsKnownAt(input, retractions, query)
				if err != nil {
					t.Fatalf("AssertionsAsKnownAt(permutation=%d, valid=%s, known=%s): %v", permutationIndex, validDate, asKnownAt.Format(time.RFC3339Nano), err)
				}
				gotIDs := make([]string, len(got.Assertions))
				for index, assertion := range got.Assertions {
					gotIDs[index] = assertion.ID
				}
				if !reflect.DeepEqual(gotIDs, want.ids) || got.Conflict != want.conflict || got.DistinctValueCount != want.distinctValues || got.Outcome != want.outcome {
					t.Errorf("AssertionsAsKnownAt(permutation=%d, valid=%s, known=%s) = ids %v conflict %t values %d outcome %q; independent oracle expects ids %v conflict %t values %d outcome %q",
						permutationIndex, validDate, asKnownAt.Format(time.RFC3339Nano), gotIDs, got.Conflict, got.DistinctValueCount, got.Outcome,
						want.ids, want.conflict, want.distinctValues, want.outcome)
				}
			}
		}
	}
}

func TestAssertionsAsKnownAtDoesNotFollowCrossPredicateSupersessionChain(t *testing.T) {
	baseAt := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC)
	assertions := []Assertion{
		{ID: "base-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 75", RecordedAt: baseAt},
		// These links cannot be created through Store.AcceptAssertion. They model
		// a malformed snapshot supplied to the temporal query and must not hide a rate claim.
		{ID: "cross-predicate-term", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "term", Value: "net 30", SupersedesAssertion: "base-rate", RecordedAt: baseAt.Add(time.Minute)},
		{ID: "cross-predicate-successor", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 90", SupersedesAssertion: "cross-predicate-term", RecordedAt: baseAt.Add(2 * time.Minute)},
	}
	query := AssertionKnowledgeQuery{
		Scope:     AssertionScope{ProjectID: "project-a", AgreementID: "agreement-a"},
		Predicate: "rate", ValidDate: "2026-04-01", AsKnownAt: baseAt.Add(time.Hour),
	}
	want := independentTemporalExpectation(assertions, nil, query)
	got, err := AssertionsAsKnownAt(assertions, nil, query)
	if err != nil {
		t.Fatalf("AssertionsAsKnownAt(cross-predicate supersession chain) error = %v, want a visible conflicting result", err)
	}
	if !reflect.DeepEqual(temporalOracleIDs(got.Assertions), want.ids) ||
		!got.Conflict || got.DistinctValueCount != 2 || got.Outcome != AssertionKnowledgeConflictingValues {
		t.Errorf("AssertionsAsKnownAt(cross-predicate supersession chain) = ids %v conflict %t values %d outcome %q; independent oracle expects ids %v conflict %t values %d outcome %q",
			temporalOracleIDs(got.Assertions), got.Conflict, got.DistinctValueCount, got.Outcome,
			want.ids, want.conflict, want.distinctValues, want.outcome)
	}
}

type temporalOracleExpectation struct {
	ids            []string
	conflict       bool
	distinctValues int
	outcome        AssertionKnowledgeOutcome
}

func independentTemporalExpectation(assertions []Assertion, retractions []AssertionRetraction, query AssertionKnowledgeQuery) temporalOracleExpectation {
	validDate, _ := time.Parse("2006-01-02", query.ValidDate)
	date := validDate.Format("2006-01-02")
	withdrawn := make(map[string]map[int]bool)
	for _, retraction := range retractions {
		if !retraction.RetractedAt.After(query.AsKnownAt) {
			versions := withdrawn[retraction.AssertionID]
			if versions == nil {
				versions = make(map[int]bool)
				withdrawn[retraction.AssertionID] = versions
			}
			versions[retraction.AssertionVersion] = true
		}
	}

	known := make(map[string]Assertion, len(assertions))
	candidates := make([]Assertion, 0, len(assertions))
	for _, assertion := range assertions {
		if assertion.RecordedAt.After(query.AsKnownAt) || withdrawn[assertion.ID][assertion.Version] {
			continue
		}
		known[assertion.ID] = assertion
		if assertion.ProjectID != query.Scope.ProjectID || assertion.AgreementID != query.Scope.AgreementID ||
			!strings.EqualFold(assertion.Predicate, query.Predicate) ||
			(assertion.ValidFrom != "" && date < assertion.ValidFrom) ||
			(assertion.ValidUntil != "" && date >= assertion.ValidUntil) {
			continue
		}
		candidates = append(candidates, assertion)
	}

	selected := make([]Assertion, 0, len(candidates))
	for _, candidate := range candidates {
		superseded := false
		for _, possibleSuccessor := range candidates {
			if possibleSuccessor.ID == candidate.ID {
				continue
			}
			visited := make(map[string]bool)
			current := possibleSuccessor
			for current.SupersedesAssertion != "" {
				predecessorID := current.SupersedesAssertion
				if visited[predecessorID] {
					break
				}
				visited[predecessorID] = true
				predecessor, ok := known[predecessorID]
				if !ok || !sameOracleLink(current, predecessor) {
					break
				}
				if predecessorID == candidate.ID {
					superseded = true
					break
				}
				current = predecessor
			}
			if superseded {
				break
			}
		}
		if !superseded {
			selected = append(selected, candidate)
		}
	}

	sort.Slice(selected, func(i, j int) bool {
		if !selected[i].RecordedAt.Equal(selected[j].RecordedAt) {
			return selected[i].RecordedAt.Before(selected[j].RecordedAt)
		}
		return selected[i].ID < selected[j].ID
	})
	values := make(map[string]struct{})
	ids := make([]string, len(selected))
	for index, assertion := range selected {
		ids[index] = assertion.ID
		values[strings.TrimSpace(assertion.Value)] = struct{}{}
	}
	conflict := len(values) > 1
	outcome := AssertionKnowledgeSingleValue
	if len(selected) == 0 {
		outcome = AssertionKnowledgeUnknown
	} else if conflict {
		outcome = AssertionKnowledgeConflictingValues
	}
	return temporalOracleExpectation{ids: ids, conflict: conflict, distinctValues: len(values), outcome: outcome}
}

func sameOracleLink(first, second Assertion) bool {
	return first.ProjectID == second.ProjectID && first.AgreementID == second.AgreementID &&
		strings.EqualFold(first.Predicate, second.Predicate)
}

func temporalOracleIDs(assertions []Assertion) []string {
	ids := make([]string, len(assertions))
	for index, assertion := range assertions {
		ids[index] = assertion.ID
	}
	return ids
}

func reverseAssertions(assertions []Assertion) []Assertion {
	reversed := append([]Assertion(nil), assertions...)
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}
	return reversed
}
