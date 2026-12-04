package modelqual

import (
	"sort"
	"strconv"
)

const (
	RepetitionConsistencyIncomplete   = "incomplete"
	RepetitionConsistencyConsistent   = "consistent"
	RepetitionConsistencyInconsistent = "inconsistent"
)

// RepetitionConsistency compares expected-fact outcomes across the fixed
// number of complete warm-suite repetitions. It is diagnostic evidence only;
// it does not qualify a model or replace the policy thresholds.
type RepetitionConsistency struct {
	Status              string   `json:"status"`
	RequiredRepetitions int      `json:"required_repetitions"`
	ObservedRepetitions int      `json:"observed_repetitions"`
	UnstableFactIDs     []string `json:"unstable_fact_ids"`
	MissingSamples      []string `json:"missing_samples"`
}

// AssessRepetitionConsistency reports whether each expected fact had the same
// matched/unmatched result in all three complete full-suite repetitions.
// Cold/warm representative samples are excluded because they are separate
// latency and residency measurements, not repetitions of the full suite.
func AssessRepetitionConsistency(dataset Dataset, results []CaseResult, requestedRepetitions int) RepetitionConsistency {
	assessment := RepetitionConsistency{
		Status:              RepetitionConsistencyIncomplete,
		RequiredRepetitions: QualificationFullSuiteRepetitions,
		UnstableFactIDs:     make([]string, 0),
		MissingSamples:      make([]string, 0),
	}
	if requestedRepetitions < 1 || requestedRepetitions > 10 || ValidateDataset(dataset) != nil {
		assessment.MissingSamples = append(assessment.MissingSamples, "invalid_dataset_or_repetition_count")
		return assessment
	}

	caseByID := make(map[string]EvaluationCase, len(dataset.Cases))
	for _, testCase := range dataset.Cases {
		caseByID[testCase.ID] = testCase
	}
	observedIterations := make(map[int]struct{}, QualificationFullSuiteRepetitions)
	perCase := make(map[string]map[int][]CaseResult, len(dataset.Cases))
	for _, result := range results {
		if result.Phase != PhaseWarmSuite {
			continue
		}
		if _, ok := caseByID[result.CaseID]; !ok || result.Iteration < 1 || result.Iteration > QualificationFullSuiteRepetitions {
			assessment.MissingSamples = append(assessment.MissingSamples, result.CaseID+"/invalid_iteration")
			continue
		}
		observedIterations[result.Iteration] = struct{}{}
		if perCase[result.CaseID] == nil {
			perCase[result.CaseID] = make(map[int][]CaseResult, QualificationFullSuiteRepetitions)
		}
		perCase[result.CaseID][result.Iteration] = append(perCase[result.CaseID][result.Iteration], result)
	}
	assessment.ObservedRepetitions = len(observedIterations)

	for _, testCase := range dataset.Cases {
		matchedByIteration := make(map[int]map[string]bool, QualificationFullSuiteRepetitions)
		for iteration := 1; iteration <= QualificationFullSuiteRepetitions; iteration++ {
			key := repetitionSampleKey(testCase.ID, iteration)
			repetitions := perCase[testCase.ID][iteration]
			if len(repetitions) != 1 || (repetitions[0].Status != "passed" && repetitions[0].Status != "failed") {
				assessment.MissingSamples = append(assessment.MissingSamples, key)
				continue
			}
			matched := make(map[string]bool, len(repetitions[0].MatchedFactIDs))
			for _, factID := range repetitions[0].MatchedFactIDs {
				matched[factID] = true
			}
			matchedByIteration[iteration] = matched
		}
		for _, fact := range testCase.Expected {
			firstMatches, firstOK := matchedByIteration[1]
			if !firstOK {
				continue
			}
			first := firstMatches[fact.ID]
			for iteration := 2; iteration <= QualificationFullSuiteRepetitions; iteration++ {
				currentMatches, ok := matchedByIteration[iteration]
				if ok && currentMatches[fact.ID] != first {
					assessment.UnstableFactIDs = append(assessment.UnstableFactIDs, testCase.ID+"/"+fact.ID)
					break
				}
			}
		}
	}

	sort.Strings(assessment.UnstableFactIDs)
	assessment.UnstableFactIDs = compactSortedStrings(assessment.UnstableFactIDs)
	sort.Strings(assessment.MissingSamples)
	assessment.MissingSamples = compactSortedStrings(assessment.MissingSamples)
	if requestedRepetitions != QualificationFullSuiteRepetitions || len(assessment.MissingSamples) != 0 || assessment.ObservedRepetitions != QualificationFullSuiteRepetitions {
		return assessment
	}
	if len(assessment.UnstableFactIDs) != 0 {
		assessment.Status = RepetitionConsistencyInconsistent
		return assessment
	}
	assessment.Status = RepetitionConsistencyConsistent
	return assessment
}

func repetitionSampleKey(caseID string, iteration int) string {
	return caseID + "/warm_suite/" + strconv.Itoa(iteration)
}

func compactSortedStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	write := 1
	for read := 1; read < len(values); read++ {
		if values[read] == values[write-1] {
			continue
		}
		values[write] = values[read]
		write++
	}
	return values[:write]
}
