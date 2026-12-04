package modelqual

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type evaluationJobProvider struct {
	model        learning.Model
	block        <-chan struct{}
	blockOnce    sync.Once
	onPropose    func()
	scanCalls    int
	proposeCalls int
}

func (p *evaluationJobProvider) Scan(ctx context.Context) (learning.Catalog, error) {
	p.scanCalls++
	if err := ctx.Err(); err != nil {
		return learning.Catalog{}, err
	}
	return learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{p.model}}, nil
}

func (p *evaluationJobProvider) RuntimeVersion(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "test-ollama 0.1", nil
}

func (p *evaluationJobProvider) Propose(ctx context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
	p.proposeCalls++
	if p.block != nil {
		waited := false
		p.blockOnce.Do(func() { waited = true })
		if waited {
			select {
			case <-ctx.Done():
				return learning.ProposalBatch{}, ctx.Err()
			case <-p.block:
			}
		}
	}
	if p.onPropose != nil {
		p.onPropose()
	}
	return learning.ProposalBatch{Candidates: make([]learning.Proposal, 0)}, nil
}

type evaluationJobResidency struct {
	mu       sync.Mutex
	resident bool
}

func (r *evaluationJobResidency) ModelResident(ctx context.Context, _ learning.Model) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resident, nil
}

func (r *evaluationJobResidency) UnloadModel(ctx context.Context, _ learning.Model) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	r.resident = false
	r.mu.Unlock()
	return nil
}

func (r *evaluationJobResidency) MarkResident() {
	r.mu.Lock()
	r.resident = true
	r.mu.Unlock()
}

func TestJobManagerRunsBoundedExploratoryEvaluation(t *testing.T) {
	t.Parallel()
	residency := &evaluationJobResidency{}
	proposalRelease := make(chan struct{})
	provider := &evaluationJobProvider{
		model:     learning.Model{Name: "local-test", Digest: "digest-1", SizeBytes: 1},
		block:     proposalRelease,
		onPropose: residency.MarkResident,
	}
	manager := NewJobManager(provider, residency)
	t.Cleanup(manager.Close)

	job, err := manager.startExploratoryForTest(context.Background(), EvaluationRequest{ModelName: provider.model.Name, ModelDigest: provider.model.Digest, Iterations: 1, ColdCycles: 1})
	if err != nil {
		t.Fatalf("JobManager.Start(valid request) error = %v, want nil", err)
	}
	if job.Status != "running" || job.QualificationStatus != "exploratory_only" || job.ProviderWritesEnabled || job.AssertionsCreated {
		t.Errorf("JobManager.Start(valid request) = status %q, qualification %q, writes %t, assertions %t; want running, exploratory_only, false, false", job.Status, job.QualificationStatus, job.ProviderWritesEnabled, job.AssertionsCreated)
	}
	if job.RuntimeVersion != "test-ollama 0.1" {
		t.Errorf("JobManager.Start(valid request) runtime version = %q, want the local metadata version", job.RuntimeVersion)
	}
	if job.Dataset.Classification != "synthetic_only" || job.Dataset.PositiveCases == 0 || job.Dataset.AbstentionCases == 0 {
		t.Errorf("JobManager.Start(valid request) dataset = %+v, want the fixed synthetic corpus with positive and abstention cases", job.Dataset)
	}
	listed := manager.List()
	if len(listed) != 1 || listed[0].ID != job.ID || listed[0].Status != "running" {
		t.Errorf("JobManager.List() while active = %+v, want the new running job first", listed)
	}
	// Keep the synthetic provider blocked until the active-state assertion is
	// complete; on a fast runner the evaluation can otherwise finish first.
	close(proposalRelease)
	policy, err := CurrentEvaluationPolicy()
	if err != nil {
		t.Fatalf("CurrentEvaluationPolicy() error = %v, want nil", err)
	}
	if policy.QualificationStatus != "NOT_QUALIFIED" || !policy.IndependentOracleReviewRequired || policy.FullSuiteRepetitionsRequired != 3 || policy.ColdWarmPairsRequired != 3 || !policy.HardwareSamplingRequired {
		t.Errorf("CurrentEvaluationPolicy() = %+v, want unqualified status and all review/repetition/resource prerequisites", policy)
	}
	if err := manager.Wait(context.Background(), job.ID); err != nil {
		t.Fatalf("JobManager.Wait(%q) error = %v, want nil", job.ID, err)
	}
	completed, err := manager.Get(job.ID)
	if err != nil {
		t.Fatalf("JobManager.Get(%q) error = %v, want nil", job.ID, err)
	}
	dataset, _, err := LoadDefaultDataset()
	if err != nil {
		t.Fatalf("LoadDefaultDataset() error = %v, want nil", err)
	}
	if completed.Status != "completed" || completed.Evaluation == nil || completed.Evaluation.Summary.Runs != len(dataset.Cases)+2 {
		t.Errorf("JobManager.Get(%q) = status %q, report runs %d, want completed and %d runs", job.ID, completed.Status, reportRunCount(completed.Evaluation), len(dataset.Cases)+2)
	}
	if completed.Build.SourceRevision == "" || completed.Build.SourceDirty == "" || completed.Build.BinarySHA256 == "" || completed.ResourceSampling == "" {
		t.Errorf("JobManager.Get(%q) build/resource identity = %+v / %q, want source revision, dirty state, executable identity, and explicit sampling scope", job.ID, completed.Build, completed.ResourceSampling)
	}
	if completed.ResourceSamplingRequested || completed.Resources != nil {
		t.Errorf("JobManager.Get(%q) resource sampling = requested %t, metrics %+v; want opt-in off and no collected metrics", job.ID, completed.ResourceSamplingRequested, completed.Resources)
	}
	listed = manager.List()
	if len(listed) != 1 || listed[0].ID != job.ID || listed[0].Status != "completed" || listed[0].Evaluation == nil {
		t.Errorf("JobManager.List() after completion = %+v, want the completed report retained in this session", listed)
	}
}

func TestJobManagerProductionStartRequiresPinnedManifestBeforeRuntimeScan(t *testing.T) {
	provider := &evaluationJobProvider{model: learning.Model{Name: "synthetic-local", Digest: "synthetic-digest", SizeBytes: 10}}
	manager := NewJobManager(provider, &evaluationJobResidency{})
	t.Cleanup(manager.Close)

	_, err := manager.Start(context.Background(), EvaluationRequest{
		ModelName: provider.model.Name, ModelDigest: provider.model.Digest,
		ExpectedCatalogSizeBytes: provider.model.SizeBytes, Iterations: 1, ColdCycles: 1,
	})
	if !errors.Is(err, ErrEvaluationCandidateMismatch) {
		t.Fatalf("JobManager.Start(unpinned model) error = %v, want ErrEvaluationCandidateMismatch", err)
	}
	if provider.scanCalls != 0 || provider.proposeCalls != 0 || len(manager.List()) != 0 {
		t.Fatalf("unpinned production start calls/jobs = scan %d, proposals %d, jobs %d; want all zero", provider.scanCalls, provider.proposeCalls, len(manager.List()))
	}
}

func TestJobManagerProductionStartRejectsCatalogSizeDriftBeforeInference(t *testing.T) {
	provider := &evaluationJobProvider{model: learning.Model{
		Name: PinnedModelName, Digest: PinnedModelManifestSHA256, SizeBytes: PinnedModelCatalogSizeBytes - 1,
	}}
	manager := NewJobManager(provider, &evaluationJobResidency{})
	t.Cleanup(manager.Close)

	_, err := manager.Start(context.Background(), EvaluationRequest{
		ModelName: PinnedModelName, ModelDigest: PinnedModelManifestSHA256,
		ExpectedCatalogSizeBytes: PinnedModelCatalogSizeBytes, Iterations: 1, ColdCycles: 1,
	})
	if !errors.Is(err, ErrEvaluationModelSizeChanged) {
		t.Fatalf("JobManager.Start(catalog size drift) error = %v, want ErrEvaluationModelSizeChanged", err)
	}
	if provider.scanCalls != 1 || provider.proposeCalls != 0 || len(manager.List()) != 0 {
		t.Fatalf("size-drift production start calls/jobs = scan %d, proposals %d, jobs %d; want metadata scan only", provider.scanCalls, provider.proposeCalls, len(manager.List()))
	}
}

func TestJobManagerResourceSamplingRequiresExplicitOptIn(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name            string
		sampleResources bool
	}{
		{name: "sampling disabled by default"},
		{name: "sampling enabled by request", sampleResources: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			provider := &evaluationJobProvider{model: learning.Model{Name: "local-test", Digest: "digest-1", SizeBytes: 1}}
			wantMetrics := ResourceMetrics{
				Samples:                     3,
				GPUName:                     "Synthetic GPU",
				GPUMemoryUsedSampledPeakMiB: 4096,
				ModelRunnerProcessNames:     []string{"llama-server"},
				GPUProbeAvailable:           true,
			}
			fakeSampler := &evaluationResourceSampler{metrics: wantMetrics}
			var factoryCalls atomic.Int32
			manager := newJobManager(provider, &evaluationJobResidency{}, func() resourceSampling {
				factoryCalls.Add(1)
				return fakeSampler
			})
			t.Cleanup(manager.Close)

			job, err := manager.startExploratoryForTest(context.Background(), EvaluationRequest{
				ModelName: provider.model.Name, ModelDigest: provider.model.Digest,
				Iterations: 1, ColdCycles: 1, SampleResources: test.sampleResources,
			})
			if err != nil {
				t.Fatalf("JobManager.Start(sample resources %t) error = %v, want nil", test.sampleResources, err)
			}
			if job.ResourceSamplingRequested != test.sampleResources {
				t.Errorf("JobManager.Start(sample resources %t) resource_sampling_requested = %t, want %t", test.sampleResources, job.ResourceSamplingRequested, test.sampleResources)
			}
			if err := manager.Wait(context.Background(), job.ID); err != nil {
				t.Fatalf("JobManager.Wait(%q) error = %v, want nil", job.ID, err)
			}
			completed, err := manager.Get(job.ID)
			if err != nil {
				t.Fatalf("JobManager.Get(%q) error = %v, want nil", job.ID, err)
			}
			wantCalls := int32(0)
			if test.sampleResources {
				wantCalls = 1
			}
			if got := factoryCalls.Load(); got != wantCalls {
				t.Errorf("resource sampler factory calls = %d, want %d for sample_resources %t", got, wantCalls, test.sampleResources)
			}
			if got := fakeSampler.stopCalls.Load(); got != wantCalls {
				t.Errorf("resource sampler Stop calls = %d, want %d for sample_resources %t", got, wantCalls, test.sampleResources)
			}
			if test.sampleResources {
				if completed.Resources == nil || !reflect.DeepEqual(*completed.Resources, wantMetrics) {
					t.Errorf("JobManager.Get(%q) resources = %+v, want %+v", job.ID, completed.Resources, wantMetrics)
				}
			} else if completed.Resources != nil {
				t.Errorf("JobManager.Get(%q) resources = %+v, want nil when sampling is disabled", job.ID, completed.Resources)
			}
			if completed.QualificationStatus != "exploratory_only" || completed.ProviderWritesEnabled || completed.AssertionsCreated {
				t.Errorf("JobManager.Get(%q) sampling run authority = qualification %q, provider writes %t, assertions %t; want exploratory_only, false, false", job.ID, completed.QualificationStatus, completed.ProviderWritesEnabled, completed.AssertionsCreated)
			}
		})
	}
}

type evaluationResourceSampler struct {
	metrics   ResourceMetrics
	stopCalls atomic.Int32
}

func (s *evaluationResourceSampler) Stop() ResourceMetrics {
	s.stopCalls.Add(1)
	return s.metrics
}

func TestJobManagerRejectsUnavailableDigestAndInvalidBounds(t *testing.T) {
	t.Parallel()
	provider := &evaluationJobProvider{model: learning.Model{Name: "local-test", Digest: "digest-1", SizeBytes: 1}}
	manager := NewJobManager(provider, &evaluationJobResidency{})
	t.Cleanup(manager.Close)

	if _, err := manager.startExploratoryForTest(context.Background(), EvaluationRequest{ModelName: provider.model.Name, ModelDigest: "changed-digest", Iterations: 1, ColdCycles: 1}); !errors.Is(err, ErrEvaluationModelMissing) {
		t.Errorf("JobManager.Start(changed model digest) error = %v, want %v", err, ErrEvaluationModelMissing)
	}
	for _, request := range []EvaluationRequest{
		{ModelName: provider.model.Name, ModelDigest: provider.model.Digest, Iterations: 0, ColdCycles: 1},
		{ModelName: provider.model.Name, ModelDigest: provider.model.Digest, Iterations: maxEvaluationIterations + 1, ColdCycles: 1},
		{ModelName: provider.model.Name, ModelDigest: provider.model.Digest, Iterations: 1, ColdCycles: 0},
		{ModelName: provider.model.Name, ModelDigest: provider.model.Digest, Iterations: 1, ColdCycles: maxEvaluationColdCycles + 1},
	} {
		if _, err := manager.startExploratoryForTest(context.Background(), request); !errors.Is(err, ErrEvaluationInvalid) {
			t.Errorf("JobManager.Start(%+v) error = %v, want %v", request, err, ErrEvaluationInvalid)
		}
	}
}

func TestJobManagerListRetainsFiveNewestCompletedReports(t *testing.T) {
	t.Parallel()
	provider := &evaluationJobProvider{model: learning.Model{Name: "local-test", Digest: "digest-1", SizeBytes: 1}}
	manager := NewJobManager(provider, &evaluationJobResidency{})
	t.Cleanup(manager.Close)
	var firstID, newestID string
	for index := 0; index < maxEvaluationJobs+1; index++ {
		job, err := manager.startExploratoryForTest(context.Background(), EvaluationRequest{ModelName: provider.model.Name, ModelDigest: provider.model.Digest, Iterations: 1, ColdCycles: 1})
		if err != nil {
			t.Fatalf("JobManager.Start(job %d) error = %v, want nil", index+1, err)
		}
		if index == 0 {
			firstID = job.ID
		}
		newestID = job.ID
		if err := manager.Wait(context.Background(), job.ID); err != nil {
			t.Fatalf("JobManager.Wait(%q) error = %v, want nil", job.ID, err)
		}
	}
	listed := manager.List()
	if len(listed) != maxEvaluationJobs {
		t.Fatalf("JobManager.List() returned %d jobs, want %d", len(listed), maxEvaluationJobs)
	}
	if listed[0].ID != newestID || listed[len(listed)-1].ID == firstID {
		t.Errorf("JobManager.List() newest %q, oldest %q; want newest-first order with the first job pruned", listed[0].ID, listed[len(listed)-1].ID)
	}
	if _, err := manager.Get(firstID); !errors.Is(err, ErrEvaluationNotFound) {
		t.Errorf("JobManager.Get(pruned job %q) error = %v, want %v", firstID, err, ErrEvaluationNotFound)
	}
}

func TestJobManagerCancelStopsActiveSyntheticRun(t *testing.T) {
	t.Parallel()
	residency := &evaluationJobResidency{}
	provider := &evaluationJobProvider{
		model:     learning.Model{Name: "local-test", Digest: "digest-1", SizeBytes: 1},
		block:     make(chan struct{}),
		onPropose: residency.MarkResident,
	}
	manager := NewJobManager(provider, residency)
	t.Cleanup(manager.Close)
	job, err := manager.startExploratoryForTest(context.Background(), EvaluationRequest{ModelName: provider.model.Name, ModelDigest: provider.model.Digest, Iterations: 1, ColdCycles: 1})
	if err != nil {
		t.Fatalf("JobManager.Start(valid cancellable request) error = %v, want nil", err)
	}
	if _, err := manager.Cancel(job.ID); err != nil {
		t.Fatalf("JobManager.Cancel(%q) error = %v, want nil", job.ID, err)
	}
	waitContext, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := manager.Wait(waitContext, job.ID); err != nil {
		t.Fatalf("JobManager.Wait(%q) after cancellation error = %v, want nil", job.ID, err)
	}
	finished, err := manager.Get(job.ID)
	if err != nil {
		t.Fatalf("JobManager.Get(%q) after cancellation error = %v, want nil", job.ID, err)
	}
	if finished.Status != "cancelled" || finished.Evaluation == nil {
		t.Errorf("JobManager.Get(%q) after cancellation = status %q, has report %t; want cancelled with partial report", job.ID, finished.Status, finished.Evaluation != nil)
	}
}

func reportRunCount(report *ModelReport) int {
	if report == nil {
		return 0
	}
	return report.Summary.Runs
}
