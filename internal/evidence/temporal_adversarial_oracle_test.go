package evidence

import (
	"reflect"
	"testing"
	"time"
)

// TestTemporalAdversarialOracleSeparatesValidityKnowledgeAndCorrectionScope
// uses scenario-by-scenario expected claim IDs authored from the temporal
// contract. It deliberately does not call the production selection helpers to
// derive its expected results.
func TestTemporalAdversarialOracleSeparatesValidityKnowledgeAndCorrectionScope(t *testing.T) {
	baseRecorded := time.Date(2026, time.January, 1, 9, 0, 0, 0, time.UTC)
	correctionRecorded := time.Date(2026, time.May, 1, 10, 0, 0, 0, time.UTC)
	peerRecorded := correctionRecorded.Add(time.Minute)
	wrongRetractionRecorded := time.Date(2026, time.June, 17, 12, 0, 0, 0, time.UTC)
	exactRetractionRecorded := time.Date(2026, time.June, 21, 12, 0, 0, 0, time.UTC)
	lateCorrectionRecorded := time.Date(2026, time.August, 1, 12, 0, 0, 0, time.UTC)
	correctionRetractionRecorded := time.Date(2026, time.August, 2, 12, 0, 0, 0, time.UTC)

	assertions := []Assertion{
		{
			ID: "base-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate",
			Value: "USD 100", Version: 1, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01", RecordedAt: baseRecorded,
		},
		{
			ID: "bounded-correction", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate",
			Value: "USD 125", Version: 2, ValidFrom: "2026-06-01", ValidUntil: "2026-07-01",
			SupersedesAssertion: "base-rate", RecordedAt: correctionRecorded,
		},
		{
			ID: "overlapping-peer", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate",
			Value: "USD 120", Version: 3, ValidFrom: "2026-06-15", ValidUntil: "2026-06-20", RecordedAt: peerRecorded,
		},
		{
			ID: "wrong-agreement-correction", ProjectID: "project-a", AgreementID: "agreement-b", Predicate: "rate",
			Value: "USD 200", Version: 1, ValidFrom: "2026-06-01", ValidUntil: "2026-12-01",
			SupersedesAssertion: "base-rate", RecordedAt: correctionRecorded.Add(2 * time.Minute),
		},
		{
			ID: "wrong-project-correction", ProjectID: "project-b", AgreementID: "agreement-a", Predicate: "rate",
			Value: "USD 250", Version: 1, ValidFrom: "2026-06-01", ValidUntil: "2026-12-01",
			SupersedesAssertion: "base-rate", RecordedAt: correctionRecorded.Add(3 * time.Minute),
		},
		{
			ID: "wrong-predicate-correction", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "term",
			Value: "net 14", Version: 1, ValidFrom: "2026-06-01", ValidUntil: "2026-12-01",
			SupersedesAssertion: "base-rate", RecordedAt: correctionRecorded.Add(4 * time.Minute),
		},
		{
			ID: "late-correction", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "rate",
			Value: "USD 140", Version: 4, ValidFrom: "2026-08-01", ValidUntil: "2026-09-01",
			SupersedesAssertion: "bounded-correction", RecordedAt: lateCorrectionRecorded,
		},
	}
	retractions := []AssertionRetraction{
		// This event names the right assertion ID but the wrong immutable version.
		// It must not hide the overlapping peer or erase its conflict.
		{AssertionID: "overlapping-peer", AssertionVersion: 99, RetractedAt: wrongRetractionRecorded},
		{AssertionID: "overlapping-peer", AssertionVersion: 3, RetractedAt: exactRetractionRecorded},
		{AssertionID: "bounded-correction", AssertionVersion: 2, RetractedAt: correctionRetractionRecorded},
	}

	scopeA := AssertionScope{ProjectID: "project-a", AgreementID: "agreement-a"}
	tests := []struct {
		name        string
		scope       AssertionScope
		predicate   string
		validDate   string
		asKnownAt   time.Time
		wantIDs     []string
		wantValues  int
		wantOutcome AssertionKnowledgeOutcome
	}{
		{
			name: "correction not yet recorded", scope: scopeA, predicate: "rate", validDate: "2026-06-16",
			asKnownAt: correctionRecorded.Add(-time.Nanosecond), wantIDs: []string{"base-rate"}, wantValues: 1,
			wantOutcome: AssertionKnowledgeSingleValue,
		},
		{
			name: "effective window before overlap starts", scope: scopeA, predicate: "rate", validDate: "2026-06-01",
			asKnownAt: peerRecorded.Add(-time.Nanosecond), wantIDs: []string{"bounded-correction"}, wantValues: 1,
			wantOutcome: AssertionKnowledgeSingleValue,
		},
		{
			name: "known correction is not effective before its valid start", scope: scopeA, predicate: "rate", validDate: "2026-05-31",
			asKnownAt: peerRecorded, wantIDs: []string{"base-rate"}, wantValues: 1,
			wantOutcome: AssertionKnowledgeSingleValue,
		},
		{
			name: "validity window is half open and base returns at end", scope: scopeA, predicate: "rate", validDate: "2026-07-01",
			asKnownAt: exactRetractionRecorded, wantIDs: []string{"base-rate"}, wantValues: 1,
			wantOutcome: AssertionKnowledgeSingleValue,
		},
		{
			name: "overlap yields conflict", scope: scopeA, predicate: "rate", validDate: "2026-06-16",
			asKnownAt: peerRecorded, wantIDs: []string{"bounded-correction", "overlapping-peer"}, wantValues: 2,
			wantOutcome: AssertionKnowledgeConflictingValues,
		},
		{
			name: "wrong-version retraction cannot erase an exact claim", scope: scopeA, predicate: "rate", validDate: "2026-06-16",
			asKnownAt: wrongRetractionRecorded, wantIDs: []string{"bounded-correction", "overlapping-peer"}, wantValues: 2,
			wantOutcome: AssertionKnowledgeConflictingValues,
		},
		{
			name: "matching version retraction applies at its recorded instant", scope: scopeA, predicate: "rate", validDate: "2026-06-16",
			asKnownAt: exactRetractionRecorded, wantIDs: []string{"bounded-correction"}, wantValues: 1,
			wantOutcome: AssertionKnowledgeSingleValue,
		},
		{
			name: "retracted intermediate cannot carry a stale supersession chain", scope: scopeA, predicate: "rate", validDate: "2026-08-15",
			asKnownAt: correctionRetractionRecorded, wantIDs: []string{"base-rate", "late-correction"}, wantValues: 2,
			wantOutcome: AssertionKnowledgeConflictingValues,
		},
		{
			name: "agreement scope excludes a cross-agreement link", scope: AssertionScope{ProjectID: "project-a", AgreementID: "agreement-b"},
			predicate: "rate", validDate: "2026-06-16", asKnownAt: wrongRetractionRecorded,
			wantIDs: []string{"wrong-agreement-correction"}, wantValues: 1, wantOutcome: AssertionKnowledgeSingleValue,
		},
		{
			name: "project scope excludes a cross-project link", scope: AssertionScope{ProjectID: "project-b", AgreementID: "agreement-a"},
			predicate: "rate", validDate: "2026-06-16", asKnownAt: wrongRetractionRecorded,
			wantIDs: []string{"wrong-project-correction"}, wantValues: 1, wantOutcome: AssertionKnowledgeSingleValue,
		},
		{
			name: "cross-scope corrections cannot hide the base claim", scope: scopeA, predicate: "rate", validDate: "2026-07-01",
			asKnownAt: wrongRetractionRecorded, wantIDs: []string{"base-rate"}, wantValues: 1,
			wantOutcome: AssertionKnowledgeSingleValue,
		},
		{
			name: "cross-predicate correction cannot hide the rate claim", scope: scopeA, predicate: "rate", validDate: "2026-08-15",
			asKnownAt: wrongRetractionRecorded, wantIDs: []string{"base-rate"}, wantValues: 1,
			wantOutcome: AssertionKnowledgeSingleValue,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := AssertionsAsKnownAt(assertions, retractions, AssertionKnowledgeQuery{
				Scope: test.scope, Predicate: test.predicate, ValidDate: test.validDate, AsKnownAt: test.asKnownAt,
			})
			if err != nil {
				t.Fatalf("AssertionsAsKnownAt() error = %v", err)
			}
			gotIDs := make([]string, len(result.Assertions))
			for index, assertion := range result.Assertions {
				gotIDs[index] = assertion.ID
			}
			if !reflect.DeepEqual(gotIDs, test.wantIDs) {
				t.Errorf("claim IDs = %v, independently expected %v", gotIDs, test.wantIDs)
			}
			if result.DistinctValueCount != test.wantValues || result.Outcome != test.wantOutcome || result.Conflict != (test.wantOutcome == AssertionKnowledgeConflictingValues) {
				t.Errorf("outcome/count/conflict = %q/%d/%t, independently expected %q/%d/%t", result.Outcome, result.DistinctValueCount, result.Conflict,
					test.wantOutcome, test.wantValues, test.wantOutcome == AssertionKnowledgeConflictingValues)
			}
		})
	}
}
