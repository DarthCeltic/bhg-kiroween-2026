package evidence

import (
	"reflect"
	"testing"
	"time"
)

func TestAssertionsAsKnownAtUsesValidAndRecordedTime(t *testing.T) {
	baseRecordedAt := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC)
	changeRecordedAt := time.Date(2026, time.February, 1, 9, 30, 0, 0, time.UTC)
	retractedAt := time.Date(2026, time.March, 5, 16, 0, 0, 0, time.UTC)
	assertions := []Assertion{
		{
			ID: "base", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "payment term",
			Value: "net 30", Version: 1, RecordedAt: baseRecordedAt,
		},
		{
			ID: "amendment", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "payment term",
			Value: "net 14", Version: 2, ValidFrom: "2026-02-01", ValidUntil: "2026-03-01",
			SupersedesAssertion: "base", RecordedAt: changeRecordedAt,
		},
	}
	retractions := []AssertionRetraction{{AssertionID: "amendment", AssertionVersion: 2, RetractedAt: retractedAt}}
	originalAssertions := append([]Assertion(nil), assertions...)
	originalRetractions := append([]AssertionRetraction(nil), retractions...)

	tests := []struct {
		name      string
		validDate string
		asKnownAt time.Time
		wantID    string
	}{
		{name: "before amendment was known", validDate: "2026-02-10", asKnownAt: changeRecordedAt.Add(-time.Nanosecond), wantID: "base"},
		{name: "amendment applies at included start", validDate: "2026-02-01", asKnownAt: changeRecordedAt, wantID: "amendment"},
		{name: "base returns at exclusive end", validDate: "2026-03-01", asKnownAt: retractedAt.Add(-time.Nanosecond), wantID: "base"},
		{name: "later retraction does not rewrite earlier knowledge", validDate: "2026-02-10", asKnownAt: retractedAt.Add(-time.Nanosecond), wantID: "amendment"},
		{name: "retraction is effective at its recorded time", validDate: "2026-02-10", asKnownAt: retractedAt, wantID: "base"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := AssertionsAsKnownAt(assertions, retractions, AssertionKnowledgeQuery{
				Scope:     AssertionScope{ProjectID: "project-a", AgreementID: "agreement-a"},
				Predicate: "payment term",
				ValidDate: test.validDate,
				AsKnownAt: test.asKnownAt,
			})
			if err != nil {
				t.Fatalf("AssertionsAsKnownAt() error = %v", err)
			}
			if len(result.Assertions) != 1 || result.Assertions[0].ID != test.wantID {
				t.Fatalf("selected assertions = %+v, want only %q", result.Assertions, test.wantID)
			}
			if result.Conflict {
				t.Fatal("Conflict = true, want false")
			}
			if !result.AsKnownAt.Equal(test.asKnownAt.UTC()) {
				t.Fatalf("AsKnownAt = %s, want %s", result.AsKnownAt, test.asKnownAt.UTC())
			}
		})
	}

	if !reflect.DeepEqual(assertions, originalAssertions) || !reflect.DeepEqual(retractions, originalRetractions) {
		t.Fatal("temporal query mutated its input snapshots")
	}
}

func TestAssertionsAsKnownAtReportsConflictAndEmptyHistory(t *testing.T) {
	knownAt := time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC)
	assertions := []Assertion{
		{ID: "first", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 100", RecordedAt: knownAt.Add(-time.Hour)},
		{ID: "second", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 120", RecordedAt: knownAt.Add(-time.Minute)},
		{ID: "later", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 999", RecordedAt: knownAt.Add(time.Minute)},
	}
	query := AssertionKnowledgeQuery{
		Scope: AssertionScope{ProjectID: "project-a", AgreementID: "agreement-a"}, Predicate: "rate",
		ValidDate: "2026-04-10", AsKnownAt: knownAt,
	}
	result, err := AssertionsAsKnownAt(assertions, nil, query)
	if err != nil {
		t.Fatalf("AssertionsAsKnownAt() error = %v", err)
	}
	if len(result.Assertions) != 2 || !result.Conflict || result.Outcome != AssertionKnowledgeConflictingValues || result.DistinctValueCount != 2 {
		t.Fatalf("result = %+v, want two conflicting assertions known at cutoff", result)
	}

	query.AsKnownAt = knownAt.Add(-24 * time.Hour)
	result, err = AssertionsAsKnownAt(assertions, nil, query)
	if err != nil {
		t.Fatalf("AssertionsAsKnownAt(before all records) error = %v", err)
	}
	if len(result.Assertions) != 0 || result.Conflict || result.Assertions == nil || result.Outcome != AssertionKnowledgeUnknown || result.DistinctValueCount != 0 {
		t.Fatalf("empty result = %+v, want a non-nil empty assertion list and no conflict", result)
	}
}

func TestAssertionsAsKnownAtReturnsExplicitOutcomeAndStableClaims(t *testing.T) {
	firstRecordedAt := time.Date(2026, time.April, 1, 9, 0, 0, 0, time.UTC)
	secondRecordedAt := firstRecordedAt.Add(time.Hour)
	assertions := []Assertion{
		{ID: "ast-second", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 90", RecordedAt: secondRecordedAt},
		{ID: "ast-first", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: "USD 75", RecordedAt: firstRecordedAt},
		{ID: "ast-same-value", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate", Value: " USD 75 ", RecordedAt: secondRecordedAt},
	}
	query := AssertionKnowledgeQuery{
		Scope:     AssertionScope{ProjectID: "project-a", AgreementID: "agreement-a"},
		Predicate: "rate", ValidDate: "2026-04-01", AsKnownAt: secondRecordedAt,
	}
	tests := []struct {
		name             string
		assertions       []Assertion
		asKnownAt        time.Time
		wantOutcome      AssertionKnowledgeOutcome
		wantValueCount   int
		wantAssertionIDs []string
	}{
		{
			name:             "unknown before first record",
			assertions:       assertions,
			asKnownAt:        firstRecordedAt.Add(-time.Nanosecond),
			wantOutcome:      AssertionKnowledgeUnknown,
			wantAssertionIDs: []string{},
		},
		{
			name:             "one value",
			assertions:       assertions[:1],
			asKnownAt:        secondRecordedAt,
			wantOutcome:      AssertionKnowledgeSingleValue,
			wantValueCount:   1,
			wantAssertionIDs: []string{"ast-second"},
		},
		{
			name:             "same-value corroborating claims",
			assertions:       []Assertion{assertions[1], assertions[2]},
			asKnownAt:        secondRecordedAt,
			wantOutcome:      AssertionKnowledgeSingleValue,
			wantValueCount:   1,
			wantAssertionIDs: []string{"ast-first", "ast-same-value"},
		},
		{
			name:             "conflicting values",
			assertions:       assertions,
			asKnownAt:        secondRecordedAt,
			wantOutcome:      AssertionKnowledgeConflictingValues,
			wantValueCount:   2,
			wantAssertionIDs: []string{"ast-first", "ast-same-value", "ast-second"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			query.AsKnownAt = test.asKnownAt
			for _, reverse := range []bool{false, true} {
				input := append([]Assertion(nil), test.assertions...)
				if reverse {
					for left, right := 0, len(input)-1; left < right; left, right = left+1, right-1 {
						input[left], input[right] = input[right], input[left]
					}
				}

				result, err := AssertionsAsKnownAt(input, nil, query)
				if err != nil {
					t.Fatalf("AssertionsAsKnownAt(reverse=%t) error = %v", reverse, err)
				}
				if result.Outcome != test.wantOutcome || result.DistinctValueCount != test.wantValueCount {
					t.Errorf("AssertionsAsKnownAt(reverse=%t) outcome/count = %q/%d, want %q/%d", reverse, result.Outcome, result.DistinctValueCount, test.wantOutcome, test.wantValueCount)
				}
				if result.Conflict != (test.wantOutcome == AssertionKnowledgeConflictingValues) {
					t.Errorf("AssertionsAsKnownAt(reverse=%t) conflict = %t, want %t", reverse, result.Conflict, test.wantOutcome == AssertionKnowledgeConflictingValues)
				}
				gotIDs := make([]string, len(result.Assertions))
				for i, assertion := range result.Assertions {
					gotIDs[i] = assertion.ID
				}
				if !reflect.DeepEqual(gotIDs, test.wantAssertionIDs) {
					t.Errorf("AssertionsAsKnownAt(reverse=%t) claim IDs = %v, want %v", reverse, gotIDs, test.wantAssertionIDs)
				}
			}
		})
	}
}

func TestAssertionsAsKnownAtRejectsInvalidCutoffs(t *testing.T) {
	validQuery := AssertionKnowledgeQuery{
		Scope: AssertionScope{ProjectID: "project-a"}, Predicate: "rate",
		ValidDate: "2026-04-10", AsKnownAt: time.Date(2026, time.April, 10, 0, 0, 0, 0, time.UTC),
	}
	tests := []struct {
		name   string
		change func(*AssertionKnowledgeQuery)
	}{
		{name: "malformed valid date", change: func(query *AssertionKnowledgeQuery) { query.ValidDate = "2026-4-10" }},
		{name: "missing predicate", change: func(query *AssertionKnowledgeQuery) { query.Predicate = "  " }},
		{name: "missing as-known time", change: func(query *AssertionKnowledgeQuery) { query.AsKnownAt = time.Time{} }},
		{name: "control character in scope", change: func(query *AssertionKnowledgeQuery) { query.Scope.ProjectID = "project\nother" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			query := validQuery
			test.change(&query)
			if _, err := AssertionsAsKnownAt(nil, nil, query); err == nil {
				t.Fatal("AssertionsAsKnownAt() error = nil, want invalid cutoff error")
			}
		})
	}
}
