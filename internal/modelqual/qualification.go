package modelqual

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const qualificationRuntimeMemoryScope = "Ollama server/app and llama-server model runner processes; aggregate host process totals, not attributed to a model"

// QualificationAssessment is a source-free, bounded summary suitable for an
// owner review receipt. Blockers name failed policy checks without retaining
// model text, source passages, or generated proposals.
type QualificationAssessment struct {
	Passed                                bool     `json:"passed"`
	Cases                                 int      `json:"cases"`
	EvaluationSamples                     int      `json:"evaluation_samples"`
	ExpectedFacts                         int      `json:"expected_facts"`
	MatchedFacts                          int      `json:"matched_facts"`
	UnexpectedCandidates                  int      `json:"unexpected_candidates"`
	InvalidSourceProofs                   int      `json:"invalid_source_proofs"`
	TrustedOutputs                        int      `json:"trusted_outputs"`
	RejectedCandidates                    int      `json:"rejected_candidates"`
	ValueMarkerMismatches                 int      `json:"value_marker_mismatches"`
	RuntimeErrors                         int      `json:"runtime_errors"`
	RepetitionConsistency                 string   `json:"repetition_consistency"`
	ColdStartSamples                      int      `json:"cold_start_samples"`
	MaximumColdStartMilliseconds          int64    `json:"maximum_cold_start_milliseconds"`
	WarmSuiteSamples                      int      `json:"warm_suite_samples"`
	WarmSuiteP95Milliseconds              int64    `json:"warm_suite_p95_milliseconds"`
	ResourceSamples                       int      `json:"resource_samples"`
	GPUProbeAvailable                     bool     `json:"gpu_probe_available"`
	WindowsMemoryProbeAvailable           bool     `json:"windows_memory_probe_available"`
	GPUName                               string   `json:"gpu_name,omitempty"`
	GPUMemoryTotalMiB                     int      `json:"gpu_memory_total_mib,omitempty"`
	GPUMemoryUsedSampledPeakMiB           int      `json:"gpu_memory_used_sampled_peak_mib,omitempty"`
	SystemRAMTotalBytes                   uint64   `json:"system_ram_total_bytes,omitempty"`
	OllamaWorkingSetSampledPeakBytes      uint64   `json:"ollama_working_set_sampled_peak_bytes,omitempty"`
	ModelRunnerWorkingSetSampledPeakBytes uint64   `json:"model_runner_working_set_sampled_peak_bytes,omitempty"`
	RuntimeMemoryProbeScope               string   `json:"runtime_memory_probe_scope"`
	ModelSizeBytes                        int64    `json:"model_size_bytes"`
	ModelName                             string   `json:"model_name"`
	ModelDigest                           string   `json:"model_digest"`
	Runtime                               string   `json:"runtime"`
	RuntimeVersion                        string   `json:"runtime_version"`
	HostOS                                string   `json:"host_os"`
	HostArchitecture                      string   `json:"host_architecture"`
	HostCPUs                              int      `json:"host_cpus"`
	BuildGoVersion                        string   `json:"build_go_version"`
	BuildSourceRevision                   string   `json:"build_source_revision"`
	BuildBinarySHA256                     string   `json:"build_binary_sha256"`
	Blockers                              []string `json:"blockers"`
}

// AssessQualification applies the frozen candidate thresholds to one complete
// in-memory evaluation job. It never qualifies a model by itself; the API must
// still verify the adopted oracle and obtain a fresh exact owner action before
// persisting a qualified record.
func AssessQualification(job EvaluationJob, policy EvaluationPolicy) QualificationAssessment {
	assessment := QualificationAssessment{Blockers: make([]string, 0)}
	add := func(blocker string) {
		assessment.Blockers = append(assessment.Blockers, blocker)
	}

	dataset, datasetSHA, err := LoadDefaultDataset()
	if err != nil || policy.Dataset.SHA256 != datasetSHA || policy.Dataset.Classification != "synthetic_only" ||
		len(dataset.Cases) != policy.Dataset.TotalCases || len(dataset.Cases) < 50 ||
		policy.OracleSHA256 != V3ModelOraclePacketSHA256 || policy.AcceptancePolicy != AcceptancePolicyVersion ||
		!IsPinnedCandidate(policy.PinnedCandidate.Name, policy.PinnedCandidate.ManifestSHA256, policy.PinnedCandidate.CatalogSizeBytes) {
		add("current_policy_identity_unavailable")
	}
	if job.Status != "completed" || job.ErrorCode != "" || job.FinishedAt == nil ||
		job.QualificationStatus != "exploratory_only" || job.ProviderWritesEnabled || job.AssertionsCreated {
		add("completed_exploratory_job_required")
	}
	if job.Dataset.SHA256 != policy.Dataset.SHA256 || job.Dataset.Version != policy.Dataset.Version ||
		job.Dataset.Classification != "synthetic_only" || job.AcceptancePolicy != policy.AcceptancePolicy {
		add("job_policy_identity_mismatch")
	}
	if job.Model.Name == "" || !isModelPolicyDigest(job.Model.Digest) || job.Model.SizeBytes <= 0 || job.HostOS != "windows" ||
		!validModelIdentity(job.Build.SourceRevision) || job.Build.SourceDirty != "false" || !isModelPolicyDigest(job.Build.BinarySHA256) ||
		job.Runtime == "" || job.RuntimeVersion == "" || job.RuntimeVersion == "unavailable" ||
		job.HostArchitecture == "" || job.HostCPUs < 1 || !validModelIdentity(job.Build.GoVersion) {
		add("pinned_model_runtime_or_build_identity_missing")
	}
	if job.Model.Name != policy.PinnedCandidate.Name || job.Model.Digest != policy.PinnedCandidate.ManifestSHA256 ||
		job.Model.SizeBytes != policy.PinnedCandidate.CatalogSizeBytes ||
		!IsPinnedCandidate(job.Model.Name, job.Model.Digest, job.Model.SizeBytes) {
		add("pinned_model_artifact_identity_mismatch")
	}
	if !job.ResourceSamplingRequested || job.Resources == nil || job.Resources.Samples < 1 ||
		!job.Resources.GPUProbeAvailable || !job.Resources.WindowsMemoryProbeAvailable || job.Resources.GPUName == "" ||
		job.Resources.GPUMemoryTotalMiB <= 0 || job.Resources.GPUMemoryUsedSampledPeakMiB < 0 ||
		job.Resources.GPUMemoryUsedSampledPeakMiB > job.Resources.GPUMemoryTotalMiB || job.Resources.SystemRAMTotalBytes == 0 ||
		job.Resources.OllamaWorkingSetSampledPeakBytes == 0 || job.Resources.ModelRunnerWorkingSetSampledPeakBytes == 0 ||
		job.Resources.RuntimeMemoryProbeScope != qualificationRuntimeMemoryScope {
		add("required_host_resource_samples_unavailable")
	}
	if job.Evaluation == nil {
		add("evaluation_report_missing")
		assessment.Passed = len(assessment.Blockers) == 0
		return assessment
	}
	report := job.Evaluation
	assessment.Cases = len(dataset.Cases)
	assessment.EvaluationSamples = len(report.Cases)
	assessment.ModelSizeBytes = job.Model.SizeBytes
	assessment.ModelName = job.Model.Name
	assessment.ModelDigest = job.Model.Digest
	assessment.Runtime = job.Runtime
	assessment.RuntimeVersion = job.RuntimeVersion
	assessment.HostOS = job.HostOS
	assessment.HostArchitecture = job.HostArchitecture
	assessment.HostCPUs = job.HostCPUs
	assessment.BuildGoVersion = job.Build.GoVersion
	assessment.BuildSourceRevision = job.Build.SourceRevision
	assessment.BuildBinarySHA256 = job.Build.BinarySHA256
	if report.Model.Name != job.Model.Name || report.Model.Digest != job.Model.Digest || report.Model.SizeBytes != job.Model.SizeBytes {
		add("report_model_identity_mismatch")
	}
	if report.Protocol != EvaluationProtocol || report.Iterations != QualificationFullSuiteRepetitions ||
		report.ColdStartCycles != QualificationFullSuiteRepetitions || report.StartedAt.IsZero() ||
		report.FinishedAt.IsZero() || report.FinishedAt.Before(report.StartedAt) {
		add("required_three_run_cold_warm_protocol_missing")
	}
	if !sameStrings(report.ColdStartCaseIDs, controlledColdStartCaseIDs[:]) {
		add("representative_cold_start_case_set_mismatch")
	}
	if report.Summary != Summarize(report.Cases) {
		add("evaluation_summary_mismatch")
	}

	caseByID := make(map[string]EvaluationCase, len(dataset.Cases))
	for _, testCase := range dataset.Cases {
		caseByID[testCase.ID] = testCase
	}
	warmLatencies := make([]int64, 0, len(dataset.Cases)*QualificationFullSuiteRepetitions)
	coldSamples := 0
	warmPairSamples := 0
	coldWarmCounts := make(map[string]int, QualificationFullSuiteRepetitions*len(controlledColdStartCaseIDs)*2)
	var maximumColdMilliseconds int64
	expectedFacts, matchedFacts := 0, 0
	for _, result := range report.Cases {
		testCase, knownCase := caseByID[result.CaseID]
		if !knownCase {
			add("evaluation_contains_unknown_case")
			continue
		}
		expectedSourceID := "model-eval-" + testCase.ID
		expectedSourceDigest := sha256.Sum256([]byte(testCase.Source))
		expectedSourceSHA := hex.EncodeToString(expectedSourceDigest[:])
		proposals := make([]learning.Proposal, 0, len(result.Candidates))
		for _, candidate := range result.Candidates {
			proposals = append(proposals, candidate.Proposal)
			if candidate.Proposal.ModelName != job.Model.Name || candidate.Proposal.ModelDigest != job.Model.Digest {
				add("candidate_model_identity_mismatch")
			}
		}
		recomputed := EvaluateCase(testCase, expectedSourceID, expectedSourceSHA, result.Iteration,
			time.Duration(result.ElapsedMilliseconds)*time.Millisecond,
			learning.ProposalBatch{Candidates: proposals, Rejected: result.RejectedByValidator})
		if result.Category != testCase.Category || !sameStrings(result.Dimensions, testCase.Dimensions) ||
			result.SourceSHA256 != expectedSourceSHA || !sameStrings(result.ExpectedFactIDs, recomputed.ExpectedFactIDs) ||
			!sameStrings(result.MatchedFactIDs, recomputed.MatchedFactIDs) || !sameStrings(result.MissingFactIDs, recomputed.MissingFactIDs) ||
			!sameCandidateResults(result.Candidates, recomputed.Candidates) ||
			result.RejectedByValidator != recomputed.RejectedByValidator || result.InvalidSourceProofs != recomputed.InvalidSourceProofs ||
			result.TrustedOutputs != recomputed.TrustedOutputs || result.UnexpectedOutputs != recomputed.UnexpectedOutputs ||
			result.ValueMarkerMismatches != recomputed.ValueMarkerMismatches ||
			(result.Status != "error" && result.Status != recomputed.Status) {
			add("evaluation_case_result_did_not_match_source_and_candidates")
		}
		if result.Status == "error" || result.ErrorCode != "" || result.ResidencyErrorCode != "" {
			assessment.RuntimeErrors++
		}
		assessment.UnexpectedCandidates += recomputed.UnexpectedOutputs
		assessment.InvalidSourceProofs += recomputed.InvalidSourceProofs
		assessment.TrustedOutputs += recomputed.TrustedOutputs
		assessment.RejectedCandidates += recomputed.RejectedByValidator
		assessment.ValueMarkerMismatches += recomputed.ValueMarkerMismatches
		if testCase.Category == "abstention" && len(result.Candidates) != 0 {
			add("abstention_case_emitted_candidate")
		}
		switch result.Phase {
		case PhaseColdStart:
			coldSamples++
			if !validColdWarmSample(result, PhaseColdStart) {
				add("cold_start_case_cycle_or_iteration_mismatch")
			}
			coldWarmCounts[coldWarmSampleKey(result)]++
			if result.ElapsedMilliseconds > maximumColdMilliseconds {
				maximumColdMilliseconds = result.ElapsedMilliseconds
			}
			if result.Status != "passed" || result.ElapsedMilliseconds < 0 || result.ElapsedMilliseconds > int64(90*time.Second/time.Millisecond) ||
				result.ResidencyBefore != ResidencyAbsentVerified || result.ResidencyAfter != ResidencyResidentVerified {
				add("cold_start_latency_or_residency_threshold_failed")
			}
		case PhaseWarmPair:
			warmPairSamples++
			if !validColdWarmSample(result, PhaseWarmPair) {
				add("warm_pair_case_cycle_or_iteration_mismatch")
			}
			coldWarmCounts[coldWarmSampleKey(result)]++
			if result.Status != "passed" || result.ResidencyBefore != ResidencyResidentVerified || result.ResidencyAfter != ResidencyResidentVerified {
				add("warm_pair_residency_threshold_failed")
			}
		case PhaseWarmSuite:
			warmLatencies = append(warmLatencies, result.ElapsedMilliseconds)
			if result.Status == "error" {
				continue
			}
			expectedFacts += len(recomputed.ExpectedFactIDs)
			matchedFacts += len(recomputed.MatchedFactIDs)
		default:
			add("evaluation_phase_unknown")
		}
	}
	assessment.ExpectedFacts = expectedFacts
	assessment.MatchedFacts = matchedFacts
	assessment.ColdStartSamples = coldSamples
	assessment.MaximumColdStartMilliseconds = maximumColdMilliseconds
	assessment.WarmSuiteSamples = len(warmLatencies)
	assessment.RepetitionConsistency = report.RepetitionConsistency.Status
	if job.Resources != nil {
		assessment.ResourceSamples = job.Resources.Samples
		assessment.GPUProbeAvailable = job.Resources.GPUProbeAvailable
		assessment.WindowsMemoryProbeAvailable = job.Resources.WindowsMemoryProbeAvailable
		assessment.GPUName = job.Resources.GPUName
		assessment.GPUMemoryTotalMiB = job.Resources.GPUMemoryTotalMiB
		assessment.GPUMemoryUsedSampledPeakMiB = job.Resources.GPUMemoryUsedSampledPeakMiB
		assessment.SystemRAMTotalBytes = job.Resources.SystemRAMTotalBytes
		assessment.OllamaWorkingSetSampledPeakBytes = job.Resources.OllamaWorkingSetSampledPeakBytes
		assessment.ModelRunnerWorkingSetSampledPeakBytes = job.Resources.ModelRunnerWorkingSetSampledPeakBytes
		assessment.RuntimeMemoryProbeScope = job.Resources.RuntimeMemoryProbeScope
	}
	if coldSamples != QualificationFullSuiteRepetitions || warmPairSamples != QualificationFullSuiteRepetitions {
		add("required_cold_warm_sample_count_mismatch")
	}
	for cycle, caseID := range controlledColdStartCaseIDs {
		for _, phase := range []string{PhaseColdStart, PhaseWarmPair} {
			if coldWarmCounts[coldWarmExpectedKey(phase, cycle+1, caseID)] != 1 {
				add("required_cold_warm_case_cycle_coverage_mismatch")
			}
		}
	}
	if assessment.WarmSuiteSamples != len(dataset.Cases)*QualificationFullSuiteRepetitions {
		add("three_complete_warm_suites_required")
	}
	if expectedFacts == 0 || matchedFacts*100 < expectedFacts*95 {
		add("positive_fact_recall_below_95_percent")
	}
	if assessment.UnexpectedCandidates != 0 || assessment.InvalidSourceProofs != 0 || assessment.TrustedOutputs != 0 ||
		assessment.RejectedCandidates != 0 || assessment.ValueMarkerMismatches != 0 {
		add("zero_unexpected_invalid_trusted_rejected_or_marker_mismatch_threshold_failed")
	}
	if assessment.RuntimeErrors != 0 {
		add("zero_runtime_and_residency_errors_required")
	}
	recomputedConsistency := AssessRepetitionConsistency(dataset, report.Cases, report.Iterations)
	if recomputedConsistency.Status != RepetitionConsistencyConsistent || report.RepetitionConsistency.Status != recomputedConsistency.Status {
		add("three_run_fact_consistency_threshold_failed")
	}
	if len(warmLatencies) > 0 {
		sort.Slice(warmLatencies, func(i, j int) bool { return warmLatencies[i] < warmLatencies[j] })
		index := (95*len(warmLatencies)+99)/100 - 1
		if index < 0 {
			index = 0
		}
		assessment.WarmSuiteP95Milliseconds = warmLatencies[index]
	}
	if assessment.WarmSuiteSamples == 0 || assessment.WarmSuiteP95Milliseconds > int64(30*time.Second/time.Millisecond) {
		add("warm_suite_p95_latency_threshold_failed")
	}
	if assessment.EvaluationSamples == 0 || report.Summary.Errors != 0 {
		add("evaluation_report_incomplete_or_has_errors")
	}
	sort.Strings(assessment.Blockers)
	assessment.Blockers = compactSortedStrings(assessment.Blockers)
	assessment.Passed = len(assessment.Blockers) == 0
	return assessment
}

func validModelIdentity(value string) bool {
	return value != "" && value != "unavailable" && value != "unknown" && value != "not_available"
}

func validColdWarmSample(result CaseResult, phase string) bool {
	cycle := result.ColdStartCycle
	if cycle < 1 || cycle > QualificationFullSuiteRepetitions || result.Iteration != cycle {
		return false
	}
	return result.CaseID == controlledColdStartCaseIDs[cycle-1] && result.Phase == phase
}

func coldWarmSampleKey(result CaseResult) string {
	return coldWarmExpectedKey(result.Phase, result.ColdStartCycle, result.CaseID)
}

func coldWarmExpectedKey(phase string, cycle int, caseID string) string {
	return phase + "/" + strconv.Itoa(cycle) + "/" + caseID
}

func sameCandidateResults(left, right []CandidateResult) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index].Proposal != right[index].Proposal || left[index].SourceValid != right[index].SourceValid ||
			left[index].Untrusted != right[index].Untrusted || left[index].Unexpected != right[index].Unexpected ||
			!sameStrings(left[index].MatchedFacts, right[index].MatchedFacts) {
			return false
		}
	}
	return true
}

func isModelPolicyDigest(value string) bool {
	value = strings.TrimPrefix(value, "sha256:")
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && strings.ToLower(value) == value
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func (assessment QualificationAssessment) String() string {
	if assessment.Passed {
		return "all frozen local-model candidate thresholds passed"
	}
	return fmt.Sprintf("local-model candidate thresholds failed: %s", strings.Join(assessment.Blockers, ", "))
}
