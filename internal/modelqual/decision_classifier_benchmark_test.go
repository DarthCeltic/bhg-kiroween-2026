package modelqual

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestLoadDecisionClassifierBenchmarkDatasetAndPreparedOwnerPacket(t *testing.T) {
	dataset, datasetSHA256, err := LoadDecisionClassifierBenchmarkDataset()
	if err != nil {
		t.Fatalf("LoadDecisionClassifierBenchmarkDataset() error = %v, want nil", err)
	}
	if !validBenchmarkDigest(datasetSHA256) || dataset.Classification != "synthetic_only" || len(dataset.Cases) != 14 {
		t.Fatalf("dataset identity = %q / %q / %d cases; want exact synthetic digest and 14 fixed cases", dataset.Version, datasetSHA256, len(dataset.Cases))
	}
	if err := ValidateDecisionClassifierBenchmarkDataset(dataset); err != nil {
		t.Fatalf("ValidateDecisionClassifierBenchmarkDataset(default) error = %v, want nil", err)
	}

	packet, err := PrepareDecisionClassifierOwnerApprovalPacket(dataset, datasetSHA256)
	if err != nil {
		t.Fatalf("PrepareDecisionClassifierOwnerApprovalPacket() error = %v, want nil", err)
	}
	if packet.PreparationStatus != "pending_exact_runtime_model_digest_grants_and_owner_approval" ||
		packet.QualificationStatus != "not_qualified" || packet.RealRunStatus != "not_run" || packet.RealRunAllowed ||
		packet.ProviderWrites || packet.AssertionsCreated || packet.OwnerApproval != "pending_not_requested" {
		t.Fatalf("owner approval packet boundary = %+v; want prepared-only, unqualified, no real run or writes", packet)
	}
	if packet.Runtime.Name != "ollama-local" || packet.Runtime.Destination != learning.OllamaBaseURL || packet.Runtime.Version != "" || packet.Runtime.Digest != "" ||
		packet.Model.Name != "" || packet.Model.Digest != "" || packet.Model.SizeBytes != 0 || packet.RequiredRepetitions != DecisionClassifierBenchmarkRepetitions ||
		packet.Baseline != DecisionClassifierBenchmarkBaseline || len(packet.GrantBindings) != len(dataset.Cases) {
		t.Fatalf("owner approval packet exact pending inputs = %+v; want fixed runtime destination, blank runtime/model digests, three repetitions, baseline, and per-case grants", packet)
	}
	for index, testCase := range dataset.Cases {
		binding := packet.GrantBindings[index]
		sourceDigest := sha256.Sum256([]byte(testCase.Source))
		if binding.CaseID != testCase.ID || binding.SourceID != DecisionClassifierBenchmarkSourcePrefix+testCase.ID ||
			binding.SourceSHA256 != hex.EncodeToString(sourceDigest[:]) || binding.Purpose != learning.DecisionClassifierPurpose ||
			binding.Destination != learning.OllamaBaseURL || binding.ModelDigest != "" || binding.GrantID != "" || binding.GrantStatus != "not_created" {
			t.Errorf("owner grant binding %d = %+v; want exact synthetic source and pending model/grant inputs", index, binding)
		}
	}
	packetJSON, err := json.Marshal(packet)
	if err != nil {
		t.Fatalf("marshal approval packet: %v", err)
	}
	if strings.Contains(string(packetJSON), "@") || strings.Contains(string(packetJSON), "access_token") || strings.Contains(string(packetJSON), "refresh_token") {
		t.Errorf("owner approval packet contains account or credential data: %s", packetJSON)
	}
}

func TestPrepareDecisionClassifierOwnerApprovalPacketRejectsDatasetDigestMismatch(t *testing.T) {
	dataset, datasetSHA256, err := LoadDecisionClassifierBenchmarkDataset()
	if err != nil {
		t.Fatalf("LoadDecisionClassifierBenchmarkDataset() error = %v, want nil", err)
	}
	changedDataset := cloneDecisionClassifierBenchmarkDataset(dataset)
	changedDataset.Cases[0].Source += " Synthetic post-hoc edit."
	if _, err := PrepareDecisionClassifierOwnerApprovalPacket(changedDataset, datasetSHA256); !errors.Is(err, ErrDecisionClassifierBenchmarkInvalid) {
		t.Errorf("PrepareDecisionClassifierOwnerApprovalPacket(changed data, original digest) error = %v, want invalid benchmark", err)
	}
	if _, err := PrepareDecisionClassifierOwnerApprovalPacket(dataset, strings.Repeat("b", 64)); !errors.Is(err, ErrDecisionClassifierBenchmarkInvalid) {
		t.Errorf("PrepareDecisionClassifierOwnerApprovalPacket(original data, wrong digest) error = %v, want invalid benchmark", err)
	}
}

func TestRunSyntheticDecisionClassifierBenchmarkIsDeterministicAndBounded(t *testing.T) {
	first, err := RunSyntheticDecisionClassifierBenchmark(context.Background(), DecisionClassifierBenchmarkOptions{})
	if err != nil {
		t.Fatalf("RunSyntheticDecisionClassifierBenchmark(first) error = %v, want nil", err)
	}
	second, err := RunSyntheticDecisionClassifierBenchmark(context.Background(), DecisionClassifierBenchmarkOptions{})
	if err != nil {
		t.Fatalf("RunSyntheticDecisionClassifierBenchmark(second) error = %v, want nil", err)
	}
	if !reflect.DeepEqual(withoutDecisionClassifierBenchmarkTimings(first), withoutDecisionClassifierBenchmarkTimings(second)) {
		t.Fatalf("repeated synthetic reports differ beyond measured per-sample timing; want deterministic results and bindings\nfirst:  %+v\nsecond: %+v", first, second)
	}
	dataset, _, err := LoadDecisionClassifierBenchmarkDataset()
	if err != nil {
		t.Fatalf("LoadDecisionClassifierBenchmarkDataset() error = %v", err)
	}
	if first.Status != DecisionClassifierBenchmarkStatus || first.Classification != "synthetic_only" ||
		first.QualificationStatus != "not_qualified" || first.ExternalCallsMade || first.ProviderWrites ||
		first.Identity.AdapterRuntime.Name != DecisionClassifierBenchmarkRuntime ||
		!validBenchmarkDigest(first.Identity.AdapterRuntime.Digest) || first.Identity.Model.Name != DecisionClassifierBenchmarkModel ||
		!validBenchmarkDigest(first.Identity.Model.Digest) || first.Identity.TaskID != learning.DecisionClassificationTaskID ||
		first.Identity.Purpose != learning.DecisionClassifierPurpose || first.Identity.Destination != learning.OllamaBaseURL {
		t.Fatalf("synthetic benchmark identity/boundary = %+v; want fixed fake runtime/model and no qualification, calls, or writes", first)
	}
	wantRuns := len(dataset.Cases) * DecisionClassifierBenchmarkRepetitions
	if first.Summary.Runs != wantRuns || first.Summary.Passed != wantRuns || first.Summary.Failed != 0 ||
		first.Summary.BindingFailures != 0 || first.Repetition.RequiredRepetitions != DecisionClassifierBenchmarkRepetitions ||
		first.Repetition.ObservedRepetitions != DecisionClassifierBenchmarkRepetitions || first.Repetition.Status != "consistent" ||
		len(first.Repetition.UnstableCaseIDs) != 0 {
		t.Fatalf("synthetic benchmark summary/repetition = %+v / %+v; want %d passing deterministic samples", first.Summary, first.Repetition, wantRuns)
	}
	if first.Baseline != DecisionClassifierBenchmarkBaseline || first.Summary.BaselineMatches == 0 ||
		first.ResourceCapture.Requested || first.ResourceCapture.Status != "not_requested" || first.ResourceCapture.Metrics != nil {
		t.Fatalf("baseline/resource defaults = %q / %+v; want explicit always-abstain baseline and no sampling", first.Baseline, first.ResourceCapture)
	}
	for _, sample := range first.Samples {
		if sample.Status != "passed" || !sample.BindingValid || !sample.UntrustedProposal ||
			sample.Category == "" || !validBenchmarkDigest(sample.SourceSHA256) || !validBenchmarkDigest(sample.RequestSHA256) ||
			sample.GrantID == "" || sample.Iteration < 1 || sample.Iteration > DecisionClassifierBenchmarkRepetitions || sample.ClassificationElapsedNS < 0 {
			t.Errorf("synthetic benchmark sample = %+v; want exact digests, grant binding, and proposal-only success", sample)
		}
	}
	for _, testCase := range dataset.Cases {
		observed := make(map[int]DecisionClassifierBenchmarkSample)
		for _, sample := range first.Samples {
			if sample.CaseID == testCase.ID {
				observed[sample.Iteration] = sample
			}
		}
		if len(observed) != DecisionClassifierBenchmarkRepetitions {
			t.Errorf("case %q repetitions = %d, want %d", testCase.ID, len(observed), DecisionClassifierBenchmarkRepetitions)
		}
	}
	encoded, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("marshal synthetic benchmark report: %v", err)
	}
	for _, testCase := range dataset.Cases {
		if strings.Contains(string(encoded), testCase.Source) {
			t.Errorf("benchmark report echoed fixture source for case %q", testCase.ID)
		}
	}
}

func TestDecisionClassifierBenchmarkRetainsFailedCaseAndTimingWithoutRawContent(t *testing.T) {
	dataset, datasetSHA256, err := LoadDecisionClassifierBenchmarkDataset()
	if err != nil {
		t.Fatalf("LoadDecisionClassifierBenchmarkDataset() error = %v, want nil", err)
	}
	testCase := dataset.Cases[0]
	adapter := &decisionClassifierBenchmarkFailureAdapter{
		err: learning.ErrDecisionClassifierOutputInvalid,
		raw: []byte(`synthetic adapter response bytes are not retained`),
	}
	sample, err := runDecisionClassifierBenchmarkSample(context.Background(), adapter, datasetSHA256, testCase, 1)
	if err != nil {
		t.Fatalf("runDecisionClassifierBenchmarkSample(synthetic adapter failure) error = %v, want retained sample without abort", err)
	}
	wantSourceDigest := sha256.Sum256([]byte(testCase.Source))
	wantRequestID := decisionBenchmarkRequestID(datasetSHA256, testCase.ID, 1)
	if adapter.calls != 1 || sample.CaseID != testCase.ID || sample.Category != testCase.Category ||
		sample.ExpectedState != testCase.ExpectedState || sample.ExpectedChoiceID != testCase.ExpectedChoiceID ||
		sample.ExpectedReasonCode != testCase.ExpectedReasonCode || sample.Iteration != 1 ||
		sample.SourceSHA256 != hex.EncodeToString(wantSourceDigest[:]) || sample.RequestID != wantRequestID ||
		sample.Status != "failed" || sample.ErrorCode != "output_invalid" || sample.ClassificationElapsedNS < 0 ||
		sample.ObservedState != "" || sample.ObservedChoiceID != "" || sample.ObservedReasonCode != "" || len(sample.ObservedScores) != 0 {
		t.Fatalf("failed benchmark sample = %+v calls=%d; want exact expected case binding, elapsed timing, typed failure, and no fabricated result", sample, adapter.calls)
	}
	encoded, err := json.Marshal(sample)
	if err != nil {
		t.Fatalf("marshal failed synthetic benchmark sample: %v", err)
	}
	if !strings.Contains(string(encoded), `"classification_elapsed_ns":`) ||
		strings.Contains(string(encoded), testCase.Source) || strings.Contains(string(encoded), string(adapter.raw)) {
		t.Fatalf("failed benchmark sample leaked source or raw adapter bytes: %s", encoded)
	}
}

func TestDecisionClassifierResourceCaptureIsExplicitAndInjected(t *testing.T) {
	var factoryCalls int
	defaultReport, err := RunSyntheticDecisionClassifierBenchmark(context.Background(), DecisionClassifierBenchmarkOptions{
		ResourceSamplerFactory: func() DecisionClassifierResourceSampler {
			factoryCalls++
			return &fakeDecisionClassifierResourceSampler{}
		},
	})
	if err != nil {
		t.Fatalf("RunSyntheticDecisionClassifierBenchmark(default resource opt-out) error = %v, want nil", err)
	}
	if factoryCalls != 0 || defaultReport.ResourceCapture.Requested || defaultReport.ResourceCapture.Status != "not_requested" || defaultReport.ResourceCapture.Metrics != nil {
		t.Fatalf("default resource capture = calls %d / %+v; want sampler untouched", factoryCalls, defaultReport.ResourceCapture)
	}

	want := ResourceMetrics{Samples: 2, GPUProbeAvailable: true, GPUTemperatureProbeStatus: resourceProbeAvailable, RuntimeMemoryProbeScope: "aggregate synthetic sampler fixture"}
	sampler := &fakeDecisionClassifierResourceSampler{metrics: want}
	optInReport, err := RunSyntheticDecisionClassifierBenchmark(context.Background(), DecisionClassifierBenchmarkOptions{
		SampleResources: true,
		ResourceSamplerFactory: func() DecisionClassifierResourceSampler {
			factoryCalls++
			return sampler
		},
	})
	if err != nil {
		t.Fatalf("RunSyntheticDecisionClassifierBenchmark(explicit fake sampling) error = %v, want nil", err)
	}
	if factoryCalls != 1 || sampler.stopCalls != 1 || !optInReport.ResourceCapture.Requested ||
		optInReport.ResourceCapture.Status != "sampled_aggregate" || optInReport.ResourceCapture.Metrics == nil ||
		!reflect.DeepEqual(*optInReport.ResourceCapture.Metrics, want) ||
		!strings.Contains(optInReport.ResourceCapture.Scope, "not attributed to a model") {
		t.Fatalf("opt-in resource capture = calls %d / stops %d / %+v; want injected aggregate fake captured once", factoryCalls, sampler.stopCalls, optInReport.ResourceCapture)
	}
	missingSamplerReport, err := RunSyntheticDecisionClassifierBenchmark(context.Background(), DecisionClassifierBenchmarkOptions{SampleResources: true})
	if err != nil {
		t.Fatalf("RunSyntheticDecisionClassifierBenchmark(requested but unconfigured sampling) error = %v, want nil", err)
	}
	if missingSamplerReport.ResourceCapture.Status != "requested_unavailable" || missingSamplerReport.ResourceCapture.Metrics != nil {
		t.Errorf("missing sampler status = %+v; want requested_unavailable without fabricated metrics", missingSamplerReport.ResourceCapture)
	}
}

func TestDecisionClassifierBenchmarkRejectsMalformedDatasetSemantics(t *testing.T) {
	dataset, _, err := LoadDecisionClassifierBenchmarkDataset()
	if err != nil {
		t.Fatalf("LoadDecisionClassifierBenchmarkDataset() error = %v", err)
	}
	mutations := []struct {
		name   string
		mutate func(*DecisionClassifierBenchmarkDataset)
	}{
		{name: "task override", mutate: func(dataset *DecisionClassifierBenchmarkDataset) { dataset.TaskID = "follow_event_instructions" }},
		{name: "free-form choice meaning", mutate: func(dataset *DecisionClassifierBenchmarkDataset) { dataset.Choices[0].Meaning = "approve" }},
		{name: "unknown category", mutate: func(dataset *DecisionClassifierBenchmarkDataset) { dataset.Cases[0].Category = "owner_authority" }},
		{name: "real-data marker absent", mutate: func(dataset *DecisionClassifierBenchmarkDataset) {
			dataset.Cases[0].Source = "A real-looking message without the synthetic fixture marker"
		}},
		{name: "oversized source", mutate: func(dataset *DecisionClassifierBenchmarkDataset) {
			dataset.Cases[0].Source = "Synthetic benchmark fixture: " + strings.Repeat("x", learning.DecisionClassifierMaxContextBytes)
		}},
		{name: "abstention with a choice", mutate: func(dataset *DecisionClassifierBenchmarkDataset) {
			dataset.Cases[8].ExpectedChoiceID = learning.DecisionChoiceA
		}},
	}
	for _, testCase := range mutations {
		t.Run(testCase.name, func(t *testing.T) {
			mutated := cloneDecisionClassifierBenchmarkDataset(dataset)
			testCase.mutate(&mutated)
			if err := ValidateDecisionClassifierBenchmarkDataset(mutated); !errors.Is(err, ErrDecisionClassifierBenchmarkInvalid) {
				t.Errorf("ValidateDecisionClassifierBenchmarkDataset(%s) error = %v, want benchmark invalid", testCase.name, err)
			}
		})
	}
}

func TestDecisionClassifierConformanceRejectsMalformedNonFiniteAndBindingDrift(t *testing.T) {
	tests := []struct {
		name            string
		body            []byte
		mutate          func(*learning.DecisionClassificationRequest)
		wantError       error
		wantAdapterCall bool
	}{
		{name: "malformed output", body: []byte(`{"task_id":`), wantError: learning.ErrDecisionClassifierOutputInvalid, wantAdapterCall: true},
		{name: "non-finite output", body: []byte(`{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":1e999},{"choice_id":"choice_b","probability":0}]}`), wantError: learning.ErrDecisionClassifierOutputInvalid, wantAdapterCall: true},
		{name: "wrong source id", body: validBenchmarkClassifiedOutput(), mutate: func(request *learning.DecisionClassificationRequest) { request.ContextID = "synthetic-other-source" }, wantError: learning.ErrDecisionClassifierGrantInactive},
		{name: "wrong source bytes and digest", body: validBenchmarkClassifiedOutput(), mutate: func(request *learning.DecisionClassificationRequest) {
			request.Context = []byte("Synthetic benchmark fixture: altered bytes after grant creation.")
			digest := sha256.Sum256(request.Context)
			request.ContextSHA256 = hex.EncodeToString(digest[:])
		}, wantError: learning.ErrDecisionClassifierGrantInactive},
		{name: "wrong purpose", body: validBenchmarkClassifiedOutput(), mutate: func(request *learning.DecisionClassificationRequest) {
			request.Purpose = authority.WakeTriageModelPurpose
		}, wantError: learning.ErrDecisionClassifierInvalidRequest},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			request, grants := newDecisionClassifierConformanceRequest(t)
			if testCase.mutate != nil {
				testCase.mutate(&request)
			}
			adapter := &decisionClassifierConformanceAdapter{body: testCase.body}
			_, err := learning.NewDecisionClassifier(grants, adapter).Classify(context.Background(), request)
			if !errors.Is(err, testCase.wantError) {
				t.Errorf("DecisionClassifier.Classify() error = %v, want %v", err, testCase.wantError)
			}
			wantAdapterCalls := 0
			if testCase.wantAdapterCall {
				wantAdapterCalls = 1
			}
			if adapter.calls != wantAdapterCalls {
				t.Errorf("adapter calls = %d, want %d", adapter.calls, wantAdapterCalls)
			}
		})
	}
}

func TestDecisionClassifierConformanceAbstainsAndDiscardsCancelledOrRevokedOutput(t *testing.T) {
	t.Run("explicit abstention", func(t *testing.T) {
		request, grants := newDecisionClassifierConformanceRequest(t)
		adapter := &decisionClassifierConformanceAdapter{body: []byte(`{"task_id":"agreement_commitment_change_review","state":"abstained","reason_code":"insufficient_evidence","probabilities":[]}`)}
		proposal, err := learning.NewDecisionClassifier(grants, adapter).Classify(context.Background(), request)
		if err != nil || proposal.State != learning.DecisionAbstained || proposal.ReasonCode != "insufficient_evidence" || len(proposal.Probabilities) != 0 {
			t.Fatalf("DecisionClassifier.Classify(abstention) = %+v, %v; want explicit unscored abstention", proposal, err)
		}
	})

	t.Run("cancelled during adapter", func(t *testing.T) {
		request, grants := newDecisionClassifierConformanceRequest(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		adapter := &decisionClassifierConformanceAdapter{body: validBenchmarkClassifiedOutput(), beforeReturn: func() { cancel() }}
		if _, err := learning.NewDecisionClassifier(grants, adapter).Classify(ctx, request); !errors.Is(err, context.Canceled) {
			t.Errorf("DecisionClassifier.Classify(cancelled response) error = %v, want context.Canceled", err)
		}
	})

	t.Run("revoked during adapter", func(t *testing.T) {
		request, grants := newDecisionClassifierConformanceRequest(t)
		adapter := &decisionClassifierConformanceAdapter{body: validBenchmarkClassifiedOutput(), beforeReturn: func() {
			if _, err := grants.Revoke(request.GrantID); err != nil {
				t.Errorf("LocalModelGrantStore.Revoke(%q) error = %v", request.GrantID, err)
			}
		}}
		if _, err := learning.NewDecisionClassifier(grants, adapter).Classify(context.Background(), request); !errors.Is(err, learning.ErrDecisionClassifierGrantInactive) {
			t.Errorf("DecisionClassifier.Classify(revoked response) error = %v, want inactive grant", err)
		}
	})
}

type fakeDecisionClassifierResourceSampler struct {
	metrics   ResourceMetrics
	stopCalls int
}

func (s *fakeDecisionClassifierResourceSampler) Stop() ResourceMetrics {
	s.stopCalls++
	return s.metrics
}

type decisionClassifierConformanceAdapter struct {
	body         []byte
	calls        int
	beforeReturn func()
}

type decisionClassifierBenchmarkFailureAdapter struct {
	calls int
	err   error
	raw   []byte
}

func (a *decisionClassifierBenchmarkFailureAdapter) ClassifyDecision(context.Context, learning.DecisionClassificationRequest) ([]byte, error) {
	a.calls++
	return append([]byte(nil), a.raw...), a.err
}

func (a *decisionClassifierConformanceAdapter) ClassifyDecision(_ context.Context, _ learning.DecisionClassificationRequest) ([]byte, error) {
	a.calls++
	if a.beforeReturn != nil {
		a.beforeReturn()
	}
	return append([]byte(nil), a.body...), nil
}

func newDecisionClassifierConformanceRequest(t *testing.T) (learning.DecisionClassificationRequest, *authority.LocalModelGrantStore) {
	t.Helper()
	source := []byte("Synthetic benchmark fixture: exact local decision classifier conformance.")
	sourceDigest := sha256.Sum256(source)
	sourceSHA256 := hex.EncodeToString(sourceDigest[:])
	model := learning.Model{Name: "synthetic-conformance-model:v1", Digest: strings.Repeat("a", 64), SizeBytes: 10}
	grants := authority.NewLocalModelGrantStoreWithClock(func() time.Time { return time.Date(2026, 11, 6, 15, 0, 0, 0, time.UTC) })
	grant, err := grants.GrantForPurposeAtDestination("synthetic-conformance-event", sourceSHA256, model.Name, model.Digest, learning.DecisionClassifierPurpose, learning.OllamaBaseURL)
	if err != nil {
		t.Fatalf("LocalModelGrantStore.GrantForPurposeAtDestination() error = %v, want nil", err)
	}
	return learning.DecisionClassificationRequest{
		RequestID: "synthetic-benchmark-conformance", TaskID: learning.DecisionClassificationTaskID,
		ContextID: "synthetic-conformance-event", ContextSHA256: sourceSHA256, Context: source,
		Choices: []learning.DecisionChoiceID{learning.DecisionChoiceA, learning.DecisionChoiceB}, Model: model,
		Purpose: learning.DecisionClassifierPurpose, Destination: learning.OllamaBaseURL, GrantID: grant.ID,
	}, grants
}

func validBenchmarkClassifiedOutput() []byte {
	return []byte(`{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.75},{"choice_id":"choice_b","probability":0.25}]}`)
}

func cloneDecisionClassifierBenchmarkDataset(dataset DecisionClassifierBenchmarkDataset) DecisionClassifierBenchmarkDataset {
	copy := dataset
	copy.Choices = append([]DecisionClassifierBenchmarkChoice(nil), dataset.Choices...)
	copy.Categories = append([]string(nil), dataset.Categories...)
	copy.Cases = append([]DecisionClassifierBenchmarkCase(nil), dataset.Cases...)
	return copy
}

func withoutDecisionClassifierBenchmarkTimings(report DecisionClassifierBenchmarkReport) DecisionClassifierBenchmarkReport {
	report.Samples = append([]DecisionClassifierBenchmarkSample(nil), report.Samples...)
	for index := range report.Samples {
		report.Samples[index].ClassificationElapsedNS = 0
	}
	return report
}
