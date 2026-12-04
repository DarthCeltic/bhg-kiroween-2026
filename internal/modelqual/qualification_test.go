package modelqual

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestAssessQualificationRequiresCompleteExploratoryEvidence(t *testing.T) {
	policy, err := CurrentEvaluationPolicy()
	if err != nil {
		t.Fatalf("CurrentEvaluationPolicy() error = %v", err)
	}
	assessment := AssessQualification(EvaluationJob{Status: "running", QualificationStatus: "exploratory_only"}, policy)
	if assessment.Passed || len(assessment.Blockers) == 0 {
		t.Fatalf("AssessQualification(incomplete job) = %+v; want fail-closed blockers", assessment)
	}
	if !containsBlocker(assessment.Blockers, "required_host_resource_samples_unavailable") {
		t.Errorf("AssessQualification(incomplete job) blockers = %v; want missing host resource sample blocker", assessment.Blockers)
	}
	for _, blocker := range assessment.Blockers {
		if strings.Contains(blocker, "source_text") || strings.Contains(blocker, "source_quote") ||
			strings.Contains(blocker, "proposal_value") || strings.Contains(blocker, "raw_model_output") {
			t.Errorf("assessment blocker contains source or output detail %q", blocker)
		}
	}
}

func TestCurrentEvaluationPolicyPinsVerifiedQwenManifestWithoutQualification(t *testing.T) {
	policy, err := CurrentEvaluationPolicy()
	if err != nil {
		t.Fatalf("CurrentEvaluationPolicy() error = %v", err)
	}
	want := PinnedCandidateIdentity{
		Name: PinnedModelName, ManifestSHA256: PinnedModelManifestSHA256,
		CatalogSizeBytes: PinnedModelCatalogSizeBytes,
	}
	if policy.PinnedCandidate != want || policy.QualificationStatus != "NOT_QUALIFIED" {
		t.Fatalf("policy candidate/status = %+v/%q, want exact local manifest pin and NOT_QUALIFIED", policy.PinnedCandidate, policy.QualificationStatus)
	}
}

func TestAssessQualificationPassesOnlyExactSyntheticThresholdFixture(t *testing.T) {
	policy, err := CurrentEvaluationPolicy()
	if err != nil {
		t.Fatalf("CurrentEvaluationPolicy() error = %v", err)
	}
	job := completeQualificationFixture(t, policy)
	dataset, _, err := LoadDefaultDataset()
	if err != nil {
		t.Fatalf("LoadDefaultDataset() error = %v", err)
	}
	assessment := AssessQualification(job, policy)
	if !assessment.Passed || len(assessment.Blockers) != 0 {
		t.Fatalf("AssessQualification(complete synthetic fixture) = %+v; want frozen thresholds to pass", assessment)
	}
	if assessment.Cases != policy.Dataset.TotalCases || assessment.EvaluationSamples != 162 ||
		assessment.ExpectedFacts == 0 || assessment.ExpectedFacts != assessment.MatchedFacts ||
		assessment.ColdStartSamples != 3 || assessment.WarmSuiteSamples != policy.Dataset.TotalCases*3 ||
		assessment.GPUName != "Synthetic GPU fixture" || !assessment.WindowsMemoryProbeAvailable ||
		assessment.ModelName != job.Model.Name || assessment.ModelDigest != job.Model.Digest ||
		assessment.Runtime != job.Runtime || assessment.RuntimeVersion != job.RuntimeVersion ||
		assessment.BuildSourceRevision != job.Build.SourceRevision || assessment.BuildBinarySHA256 != job.Build.BinarySHA256 ||
		assessment.RuntimeMemoryProbeScope != qualificationRuntimeMemoryScope {
		t.Fatalf("qualification summary = %+v; want exact facts, repeats, and sampled host metadata", assessment)
	}

	for _, scenario := range []struct {
		name   string
		mutate func([]CaseResult) []CaseResult
	}{
		{
			name: "missing cold warm pair",
			mutate: func(cases []CaseResult) []CaseResult {
				remaining := make([]CaseResult, 0, len(cases)-2)
				for _, result := range cases {
					if result.ColdStartCycle == 2 && (result.Phase == PhaseColdStart || result.Phase == PhaseWarmPair) {
						continue
					}
					remaining = append(remaining, result)
				}
				return remaining
			},
		},
		{
			name: "duplicate cold warm pair",
			mutate: func(cases []CaseResult) []CaseResult {
				duplicated := make([]CaseResult, 0, len(cases)+2)
				for _, result := range cases {
					duplicated = append(duplicated, result)
					if result.ColdStartCycle == 2 && (result.Phase == PhaseColdStart || result.Phase == PhaseWarmPair) {
						duplicated = append(duplicated, result)
					}
				}
				return duplicated
			},
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			badSchedule := job
			badReport := *job.Evaluation
			badReport.Cases = scenario.mutate(append([]CaseResult(nil), job.Evaluation.Cases...))
			badReport.Summary = Summarize(badReport.Cases)
			badReport.RepetitionConsistency = AssessRepetitionConsistency(dataset, badReport.Cases, QualificationFullSuiteRepetitions)
			badSchedule.Evaluation = &badReport
			badAssessment := AssessQualification(badSchedule, policy)
			if badAssessment.Passed || !containsBlocker(badAssessment.Blockers, "required_cold_warm_sample_count_mismatch") ||
				!containsBlocker(badAssessment.Blockers, "required_cold_warm_case_cycle_coverage_mismatch") {
				t.Fatalf("AssessQualification(%s) = %+v; want exact three-pair schedule rejection", scenario.name, badAssessment)
			}
		})
	}

	wrongArtifact := job
	wrongArtifact.Model.Digest = strings.Repeat("a", 64)
	assessment = AssessQualification(wrongArtifact, policy)
	if assessment.Passed || !containsBlocker(assessment.Blockers, "pinned_model_artifact_identity_mismatch") {
		t.Fatalf("AssessQualification(changed manifest) = %+v; want pinned artifact mismatch", assessment)
	}
	badColdSchedule := job
	badReport := *job.Evaluation
	badReport.Cases = append([]CaseResult(nil), job.Evaluation.Cases...)
	for index := range badReport.Cases {
		if badReport.Cases[index].Phase == PhaseColdStart {
			badReport.Cases[index].CaseID = controlledColdStartCaseIDs[(badReport.Cases[index].ColdStartCycle)%len(controlledColdStartCaseIDs)]
			break
		}
	}
	badColdSchedule.Evaluation = &badReport
	assessment = AssessQualification(badColdSchedule, policy)
	if assessment.Passed || !containsBlocker(assessment.Blockers, "cold_start_case_cycle_or_iteration_mismatch") {
		t.Fatalf("AssessQualification(misassigned cold sample) = %+v; want exact representative case/cycle rejection", assessment)
	}

	dirty := job
	dirty.Build.SourceDirty = "true"
	assessment = AssessQualification(dirty, policy)
	if assessment.Passed || !containsBlocker(assessment.Blockers, "pinned_model_runtime_or_build_identity_missing") {
		t.Fatalf("AssessQualification(dirty source) = %+v; want build identity rejection", assessment)
	}

	noMemory := job
	resourceCopy := *job.Resources
	resourceCopy.WindowsMemoryProbeAvailable = false
	noMemory.Resources = &resourceCopy
	assessment = AssessQualification(noMemory, policy)
	if assessment.Passed || !containsBlocker(assessment.Blockers, "required_host_resource_samples_unavailable") {
		t.Fatalf("AssessQualification(missing host probe) = %+v; want resource-gate rejection", assessment)
	}
}

func completeQualificationFixture(t *testing.T, policy EvaluationPolicy) EvaluationJob {
	t.Helper()
	dataset, _, err := LoadDefaultDataset()
	if err != nil {
		t.Fatalf("LoadDefaultDataset() error = %v", err)
	}
	started := time.Date(2026, time.November, 11, 12, 0, 0, 0, time.UTC)
	finished := started.Add(2 * time.Minute)
	model := learning.Model{Name: PinnedModelName, Digest: PinnedModelManifestSHA256, SizeBytes: PinnedModelCatalogSizeBytes}
	report := ModelReport{
		Model: model, Protocol: EvaluationProtocol, ColdStartCycles: 3,
		ColdStartCaseIDs: append([]string(nil), controlledColdStartCaseIDs[:]...),
		StartedAt:        started, FinishedAt: finished, Iterations: 3,
		Cases: make([]CaseResult, 0, len(dataset.Cases)*3+6),
	}
	for cycle := 1; cycle <= 3; cycle++ {
		caseID := controlledColdStartCaseIDs[cycle-1]
		for _, phase := range []string{PhaseColdStart, PhaseWarmPair} {
			result := syntheticQualificationCaseResult(t, dataset, caseID, model, cycle)
			result.Phase = phase
			result.ColdStartCycle = cycle
			before, after := ResidencyAbsentVerified, ResidencyResidentVerified
			if phase == PhaseWarmPair {
				before = ResidencyResidentVerified
			}
			result.Iteration = cycle
			result.ElapsedMilliseconds = 1000
			result.ResidencyBefore = before
			result.ResidencyAfter = after
			report.Cases = append(report.Cases, result)
		}
	}
	for _, testCase := range dataset.Cases {
		for repetition := 1; repetition <= 3; repetition++ {
			result := syntheticQualificationCaseResult(t, dataset, testCase.ID, model, repetition)
			result.Phase = PhaseWarmSuite
			result.ElapsedMilliseconds = 500
			report.Cases = append(report.Cases, result)
		}
	}
	report.Summary = Summarize(report.Cases)
	report.RepetitionConsistency = AssessRepetitionConsistency(dataset, report.Cases, 3)
	resources := &ResourceMetrics{
		Samples: 5, GPUName: "Synthetic GPU fixture", GPUMemoryTotalMiB: 8192,
		GPUMemoryUsedSampledPeakMiB: 4096, SystemRAMTotalBytes: 32 << 30,
		OllamaWorkingSetSampledPeakBytes: 2 << 30, ModelRunnerWorkingSetSampledPeakBytes: 4 << 30,
		RuntimeMemoryProbeScope: qualificationRuntimeMemoryScope,
		GPUProbeAvailable:       true, WindowsMemoryProbeAvailable: true,
	}
	return EvaluationJob{
		ID: "eval-synthetic-qualification-fixture", Status: "completed", QualificationStatus: "exploratory_only",
		ProviderWritesEnabled: false, AssertionsCreated: false, StartedAt: started, UpdatedAt: finished,
		FinishedAt: &finished, Dataset: policy.Dataset, AcceptancePolicy: policy.AcceptancePolicy,
		Runtime: "ollama-local", RuntimeVersion: "0.40.13", HostOS: "windows", HostArchitecture: "amd64", HostCPUs: 8,
		Model: model, Build: EvaluationBuildIdentity{GoVersion: "go1.test", SourceRevision: strings.Repeat("b", 40), SourceDirty: "false", BinarySHA256: strings.Repeat("c", 64)},
		ResourceSamplingRequested: true, Resources: resources, Evaluation: &report,
	}
}

func syntheticQualificationCaseResult(t *testing.T, dataset Dataset, caseID string, model learning.Model, iteration int) CaseResult {
	t.Helper()
	var testCase EvaluationCase
	for _, candidate := range dataset.Cases {
		if candidate.ID == caseID {
			testCase = candidate
			break
		}
	}
	if testCase.ID == "" {
		t.Fatalf("synthetic fixture case %q missing from corpus", caseID)
	}
	source := []byte(testCase.Source)
	sourceDigest := sha256.Sum256(source)
	sourceSHA := hex.EncodeToString(sourceDigest[:])
	sourceID := "model-eval-" + caseID
	candidates := make([]learning.Proposal, 0, len(testCase.Expected))
	for _, fact := range testCase.Expected {
		candidates = append(candidates, learning.Proposal{
			Predicate: fact.PredicateAny[0], Value: strings.Join(fact.ValueContainsAll, " "), Quote: testCase.Source,
			ValueCheckStatus: learning.ValueMarkersMatch, StartByte: 0, EndByte: len(source),
			SourceID: sourceID, SourceSHA256: sourceSHA, ModelName: model.Name, ModelDigest: model.Digest,
			Status: "untrusted_proposal",
		})
	}
	return EvaluateCase(testCase, sourceID, sourceSHA, iteration, time.Millisecond*500,
		learning.ProposalBatch{Candidates: candidates, ModelName: model.Name})
}

func containsBlocker(blockers []string, expected string) bool {
	for _, blocker := range blockers {
		if blocker == expected {
			return true
		}
	}
	return false
}
