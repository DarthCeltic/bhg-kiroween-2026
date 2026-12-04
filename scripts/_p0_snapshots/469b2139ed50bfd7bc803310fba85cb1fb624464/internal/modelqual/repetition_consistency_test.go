package modelqual

import (
	"reflect"
	"testing"
)

func TestAssessRepetitionConsistencyComparesFullSuiteFactOutcomes(t *testing.T) {
	t.Parallel()

	dataset := consistencyFixtureDataset()
	results := consistencyFixtureResults()
	results = append(results,
		CaseResult{CaseID: "rate", Phase: PhaseColdStart, Iteration: 1, MatchedFactIDs: []string{"monthly-rate"}},
		CaseResult{CaseID: "rate", Phase: PhaseWarmPair, Iteration: 1},
	)

	got := AssessRepetitionConsistency(dataset, results, QualificationFullSuiteRepetitions)
	if got.Status != RepetitionConsistencyConsistent || got.RequiredRepetitions != 3 || got.ObservedRepetitions != 3 {
		t.Fatalf("AssessRepetitionConsistency(stable full suite) = %+v, want consistent three-run outcome", got)
	}
	if len(got.UnstableFactIDs) != 0 || len(got.MissingSamples) != 0 {
		t.Fatalf("AssessRepetitionConsistency(stable full suite) diagnostics = %+v, want none", got)
	}
}

func TestAssessRepetitionConsistencyFlagsFactLevelDisagreement(t *testing.T) {
	t.Parallel()

	results := consistencyFixtureResults()
	for index := range results {
		if results[index].CaseID == "rate" && results[index].Iteration == 2 {
			results[index].MatchedFactIDs = nil
		}
	}

	got := AssessRepetitionConsistency(consistencyFixtureDataset(), results, QualificationFullSuiteRepetitions)
	if got.Status != RepetitionConsistencyInconsistent {
		t.Fatalf("AssessRepetitionConsistency(disagreeing full suite) status = %q, want inconsistent", got.Status)
	}
	if want := []string{"rate/monthly-rate"}; !reflect.DeepEqual(got.UnstableFactIDs, want) {
		t.Fatalf("AssessRepetitionConsistency(disagreeing full suite) unstable facts = %v, want %v", got.UnstableFactIDs, want)
	}
}

func TestAssessRepetitionConsistencyKeepsMissingSamplesIncomplete(t *testing.T) {
	t.Parallel()

	results := consistencyFixtureResults()
	results = results[:len(results)-1]

	got := AssessRepetitionConsistency(consistencyFixtureDataset(), results, QualificationFullSuiteRepetitions)
	if got.Status != RepetitionConsistencyIncomplete || got.ObservedRepetitions != 3 {
		t.Fatalf("AssessRepetitionConsistency(incomplete run) = %+v, want incomplete with all repetition indices observed", got)
	}
	if want := []string{"no-rate/warm_suite/3"}; !reflect.DeepEqual(got.MissingSamples, want) {
		t.Fatalf("AssessRepetitionConsistency(incomplete run) missing samples = %v, want %v", got.MissingSamples, want)
	}
}

func TestAssessRepetitionConsistencyTreatsProviderErrorsAsIncompleteSamples(t *testing.T) {
	t.Parallel()

	results := consistencyFixtureResults()
	for index := range results {
		if results[index].CaseID == "rate" && results[index].Iteration == 2 {
			results[index].Status = "error"
			results[index].ErrorCode = "synthetic_provider_timeout"
		}
	}

	got := AssessRepetitionConsistency(consistencyFixtureDataset(), results, QualificationFullSuiteRepetitions)
	if got.Status != RepetitionConsistencyIncomplete {
		t.Fatalf("AssessRepetitionConsistency(provider error) status = %q, want incomplete", got.Status)
	}
	if want := []string{"rate/warm_suite/2"}; !reflect.DeepEqual(got.MissingSamples, want) {
		t.Fatalf("AssessRepetitionConsistency(provider error) missing samples = %v, want %v", got.MissingSamples, want)
	}
}

func TestAssessRepetitionConsistencyRequiresExactlyThreeRepetitions(t *testing.T) {
	t.Parallel()

	got := AssessRepetitionConsistency(consistencyFixtureDataset(), consistencyFixtureResults(), 2)
	if got.Status != RepetitionConsistencyIncomplete || got.RequiredRepetitions != 3 {
		t.Fatalf("AssessRepetitionConsistency(two requested repetitions) = %+v, want incomplete with three required", got)
	}
}

func consistencyFixtureDataset() Dataset {
	return Dataset{
		Version:        "consistency-test-v1",
		Classification: "synthetic_only",
		Cases: []EvaluationCase{
			{
				ID:       "rate",
				Source:   "Synthetic agreement sets a monthly rate of USD 100.",
				Category: "positive",
				Expected: []FactOracle{{
					ID:               "monthly-rate",
					PredicateAny:     []string{"monthly rate"},
					ValueContainsAll: []string{"USD 100"},
					QuoteContains:    "monthly rate of USD 100",
				}},
			},
			{
				ID:       "no-rate",
				Source:   "Synthetic agreement does not set a rate.",
				Category: "abstention",
			},
		},
	}
}

func consistencyFixtureResults() []CaseResult {
	results := make([]CaseResult, 0, 2*QualificationFullSuiteRepetitions)
	for iteration := 1; iteration <= QualificationFullSuiteRepetitions; iteration++ {
		results = append(results,
			CaseResult{CaseID: "rate", Phase: PhaseWarmSuite, Iteration: iteration, Status: "passed", MatchedFactIDs: []string{"monthly-rate"}},
			CaseResult{CaseID: "no-rate", Phase: PhaseWarmSuite, Iteration: iteration, Status: "passed"},
		)
	}
	return results
}
