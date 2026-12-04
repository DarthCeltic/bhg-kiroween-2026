package evidence

import (
	"reflect"
	"testing"
	"time"
)

func TestBitemporalConflictOracleSeparatesRecordedKnowledgeFromValidity(t *testing.T) {
	t.Parallel()

	utc := func(month time.Month, day, hour int) time.Time {
		return time.Date(2026, month, day, hour, 0, 0, 0, time.UTC)
	}
	claims := []Assertion{
		{
			ID: "base-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "hourly rate",
			Value: "USD 100", Version: 1, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
			RecordedAt: utc(time.January, 2, 9),
		},
		{
			ID: "independent-early-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "hourly rate",
			Value: "USD 110", Version: 1, ValidFrom: "2026-05-01", ValidUntil: "2026-09-01",
			RecordedAt: utc(time.February, 15, 9),
		},
		{
			ID: "amendment-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "hourly rate",
			Value: "USD 125", Version: 2, ValidFrom: "2026-04-01", ValidUntil: "2026-06-01",
			SupersedesAssertion: "base-rate", RecordedAt: utc(time.March, 1, 10),
		},
		{
			ID: "independent-latest-rate", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "hourly rate",
			Value: "USD 130", Version: 1, ValidFrom: "2026-05-15", ValidUntil: "2026-07-01",
			RecordedAt: utc(time.April, 1, 9),
		},
		{
			ID: "other-project-decoy", ProjectID: "project-b", AgreementID: "agreement-a", Predicate: "hourly rate",
			Value: "USD 999", Version: 1, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
			RecordedAt: utc(time.January, 3, 9),
		},
		{
			ID: "other-predicate-decoy", ProjectID: "project-a", AgreementID: "agreement-a", Predicate: "monthly rate",
			Value: "USD 1", Version: 1, ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
			RecordedAt: utc(time.January, 4, 9),
		},
	}

	tests := []struct {
		name               string
		validDate          string
		asKnownAt          time.Time
		wantIDs            []string
		wantValues         []string
		wantOutcome        AssertionKnowledgeOutcome
		wantDistinctValues int
	}{
		{
			name:      "amendment is not known before its recorded instant",
			validDate: "2026-04-01", asKnownAt: utc(time.March, 1, 9),
			wantIDs: []string{"base-rate"}, wantValues: []string{"USD 100"},
			wantOutcome: AssertionKnowledgeSingleValue, wantDistinctValues: 1,
		},
		{
			name:      "validity start and recorded cutoff are inclusive",
			validDate: "2026-04-01", asKnownAt: utc(time.March, 1, 10),
			wantIDs: []string{"amendment-rate"}, wantValues: []string{"USD 125"},
			wantOutcome: AssertionKnowledgeSingleValue, wantDistinctValues: 1,
		},
		{
			name:      "independent claim creates conflict at overlap start",
			validDate: "2026-05-01", asKnownAt: utc(time.April, 1, 9),
			wantIDs:     []string{"independent-early-rate", "amendment-rate"},
			wantValues:  []string{"USD 110", "USD 125"},
			wantOutcome: AssertionKnowledgeConflictingValues, wantDistinctValues: 2,
		},
		{
			name:      "latest recorded independent claim does not win by recency",
			validDate: "2026-05-20", asKnownAt: utc(time.April, 1, 9),
			wantIDs:     []string{"independent-early-rate", "amendment-rate", "independent-latest-rate"},
			wantValues:  []string{"USD 110", "USD 125", "USD 130"},
			wantOutcome: AssertionKnowledgeConflictingValues, wantDistinctValues: 3,
		},
		{
			name:      "amendment end is exclusive and the base returns",
			validDate: "2026-06-01", asKnownAt: utc(time.April, 1, 9),
			wantIDs:     []string{"base-rate", "independent-early-rate", "independent-latest-rate"},
			wantValues:  []string{"USD 100", "USD 110", "USD 130"},
			wantOutcome: AssertionKnowledgeConflictingValues, wantDistinctValues: 3,
		},
		{
			name:      "later intervals ending exclusively leave the base claim",
			validDate: "2026-09-01", asKnownAt: utc(time.April, 1, 9),
			wantIDs: []string{"base-rate"}, wantValues: []string{"USD 100"},
			wantOutcome: AssertionKnowledgeSingleValue, wantDistinctValues: 1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := AssertionsAsKnownAt(claims, nil, AssertionKnowledgeQuery{
				Scope:     AssertionScope{ProjectID: "project-a", AgreementID: "agreement-a"},
				Predicate: "hourly rate",
				ValidDate: test.validDate,
				AsKnownAt: test.asKnownAt,
			})
			if err != nil {
				t.Fatalf("AssertionsAsKnownAt(validDate=%s, asKnownAt=%s) error = %v, want nil", test.validDate, test.asKnownAt.Format(time.RFC3339), err)
			}

			gotIDs := make([]string, len(got.Assertions))
			gotValues := make([]string, len(got.Assertions))
			for i, assertion := range got.Assertions {
				gotIDs[i] = assertion.ID
				gotValues[i] = assertion.Value
			}
			if !reflect.DeepEqual(gotIDs, test.wantIDs) {
				t.Errorf("AssertionsAsKnownAt(validDate=%s, asKnownAt=%s) assertion IDs = %v, want %v", test.validDate, test.asKnownAt.Format(time.RFC3339), gotIDs, test.wantIDs)
			}
			if !reflect.DeepEqual(gotValues, test.wantValues) {
				t.Errorf("AssertionsAsKnownAt(validDate=%s, asKnownAt=%s) values = %v, want %v", test.validDate, test.asKnownAt.Format(time.RFC3339), gotValues, test.wantValues)
			}
			if got.Outcome != test.wantOutcome {
				t.Errorf("AssertionsAsKnownAt(validDate=%s, asKnownAt=%s) outcome = %q, want %q", test.validDate, test.asKnownAt.Format(time.RFC3339), got.Outcome, test.wantOutcome)
			}
			if got.Conflict != (test.wantOutcome == AssertionKnowledgeConflictingValues) {
				t.Errorf("AssertionsAsKnownAt(validDate=%s, asKnownAt=%s) conflict = %t, want %t", test.validDate, test.asKnownAt.Format(time.RFC3339), got.Conflict, test.wantOutcome == AssertionKnowledgeConflictingValues)
			}
			if got.DistinctValueCount != test.wantDistinctValues {
				t.Errorf("AssertionsAsKnownAt(validDate=%s, asKnownAt=%s) distinctValueCount = %d, want %d", test.validDate, test.asKnownAt.Format(time.RFC3339), got.DistinctValueCount, test.wantDistinctValues)
			}
		})
	}
}
