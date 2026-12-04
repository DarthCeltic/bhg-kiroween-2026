package modelqual

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const (
	maxEvaluationIterations     = 3
	maxEvaluationColdCycles     = 3
	maxEvaluationJobs           = 5
	evaluationTimeout           = 20 * time.Minute
	buildMetadataCommandTimeout = 10 * time.Second
	resourceSamplingOff         = "Local host resource sampling was not requested; no GPU, system RAM, or process data was collected."
	resourceSamplingOn          = "Local host resource sampling was requested; see probe availability and sampled peaks below. Process working sets are aggregate totals, not model-attributed."
)

var (
	ErrEvaluationAlreadyRunning    = errors.New("a model evaluation is already running")
	ErrEvaluationNotFound          = errors.New("model evaluation not found")
	ErrEvaluationManagerClosed     = errors.New("model evaluation manager is closed")
	ErrEvaluationInvalid           = errors.New("model evaluation request is invalid")
	ErrEvaluationCandidateMismatch = errors.New("model evaluation request does not match the pinned local artifact")
	ErrEvaluationModelMissing      = errors.New("selected local model digest is unavailable")
	ErrEvaluationModelSizeChanged  = errors.New("selected local model catalog size does not match the pinned manifest")
	ErrEvaluationRuntime           = errors.New("local model runtime is unavailable")
)

type EvaluationRequest struct {
	ModelName                string `json:"model_name"`
	ModelDigest              string `json:"model_digest"`
	ExpectedCatalogSizeBytes int64  `json:"expected_catalog_size_bytes,omitempty"`
	Iterations               int    `json:"iterations"`
	ColdCycles               int    `json:"cold_cycles"`
	SampleResources          bool   `json:"sample_resources"`
}

type EvaluationProgress struct {
	Step      int    `json:"step"`
	Total     int    `json:"total"`
	CaseID    string `json:"case_id,omitempty"`
	Completed bool   `json:"completed"`
}

type EvaluationBuildIdentity struct {
	GoVersion      string `json:"go_version"`
	SourceRevision string `json:"source_revision,omitempty"`
	SourceDirty    string `json:"source_dirty,omitempty"`
	BinarySHA256   string `json:"binary_sha256,omitempty"`
}

type EvaluationDatasetIdentity struct {
	Classification  string `json:"classification"`
	Version         string `json:"version"`
	SHA256          string `json:"sha256"`
	TotalCases      int    `json:"total_cases"`
	PositiveCases   int    `json:"positive_cases"`
	AbstentionCases int    `json:"abstention_cases"`
	Adversarial     int    `json:"adversarial_cases"`
	CompetingValues int    `json:"competing_value_cases"`
}

type EvaluationPolicy struct {
	PinnedCandidate                 PinnedCandidateIdentity   `json:"pinned_candidate"`
	Dataset                         EvaluationDatasetIdentity `json:"dataset"`
	OracleSHA256                    string                    `json:"oracle_sha256"`
	AcceptancePolicy                string                    `json:"acceptance_policy"`
	QualificationStatus             string                    `json:"qualification_status"`
	IndependentOracleReviewRequired bool                      `json:"independent_oracle_review_required"`
	FullSuiteRepetitionsRequired    int                       `json:"full_suite_repetitions_required"`
	ColdWarmPairsRequired           int                       `json:"cold_warm_pairs_required"`
	HardwareSamplingRequired        bool                      `json:"hardware_sampling_required"`
}

// PinnedCandidateIdentity binds qualification to the exact locally verified
// Ollama manifest identity and catalog size. The artifact path stays in local
// machine configuration and is never embedded in product data.
type PinnedCandidateIdentity struct {
	Name             string `json:"name"`
	ManifestSHA256   string `json:"manifest_sha256"`
	CatalogSizeBytes int64  `json:"catalog_size_bytes"`
}

type EvaluationJob struct {
	ID                        string                    `json:"id"`
	Status                    string                    `json:"status"`
	QualificationStatus       string                    `json:"qualification_status"`
	ProviderWritesEnabled     bool                      `json:"provider_writes_enabled"`
	AssertionsCreated         bool                      `json:"assertions_created"`
	StartedAt                 time.Time                 `json:"started_at"`
	UpdatedAt                 time.Time                 `json:"updated_at"`
	FinishedAt                *time.Time                `json:"finished_at,omitempty"`
	Progress                  EvaluationProgress        `json:"progress"`
	Dataset                   EvaluationDatasetIdentity `json:"dataset"`
	AcceptancePolicy          string                    `json:"acceptance_policy"`
	Runtime                   string                    `json:"runtime"`
	RuntimeVersion            string                    `json:"runtime_version"`
	HostOS                    string                    `json:"host_os"`
	HostArchitecture          string                    `json:"host_architecture"`
	HostCPUs                  int                       `json:"host_cpu_count"`
	Model                     learning.Model            `json:"model"`
	Build                     EvaluationBuildIdentity   `json:"build"`
	ResourceSamplingRequested bool                      `json:"resource_sampling_requested"`
	ResourceSampling          string                    `json:"resource_sampling"`
	Resources                 *ResourceMetrics          `json:"resources,omitempty"`
	ErrorCode                 string                    `json:"error_code,omitempty"`
	Evaluation                *ModelReport              `json:"evaluation,omitempty"`
}

type evaluationJobState struct {
	job  EvaluationJob
	done chan struct{}
}

type RuntimeVersionProvider interface {
	RuntimeVersion(context.Context) (string, error)
}

// JobManager owns one bounded local synthetic evaluation at a time. Job
// results remain in process memory and are discarded when the core exits.
type JobManager struct {
	mu       sync.RWMutex
	provider learning.LocalModelProvider
	resident ResidencyController
	sampler  func() resourceSampling
	jobs     map[string]*evaluationJobState
	order    []string
	activeID string
	cancel   context.CancelFunc
	done     chan struct{}
	closed   bool
}

func NewJobManager(provider learning.LocalModelProvider, resident ResidencyController) *JobManager {
	return newJobManager(provider, resident, func() resourceSampling {
		return StartResourceSampler()
	})
}

func newJobManager(provider learning.LocalModelProvider, resident ResidencyController, sampler func() resourceSampling) *JobManager {
	return &JobManager{
		provider: provider,
		resident: resident,
		sampler:  sampler,
		jobs:     make(map[string]*evaluationJobState),
	}
}

func CurrentEvaluationPolicy() (EvaluationPolicy, error) {
	dataset, digest, err := LoadDefaultDataset()
	if err != nil {
		return EvaluationPolicy{}, err
	}
	return EvaluationPolicy{
		PinnedCandidate:                 PinnedCandidateIdentity{Name: PinnedModelName, ManifestSHA256: PinnedModelManifestSHA256, CatalogSizeBytes: PinnedModelCatalogSizeBytes},
		Dataset:                         describeDataset(dataset, digest),
		OracleSHA256:                    V3ModelOraclePacketSHA256,
		AcceptancePolicy:                AcceptancePolicyVersion,
		QualificationStatus:             "NOT_QUALIFIED",
		IndependentOracleReviewRequired: true,
		FullSuiteRepetitionsRequired:    QualificationFullSuiteRepetitions,
		ColdWarmPairsRequired:           QualificationFullSuiteRepetitions,
		HardwareSamplingRequired:        true,
	}, nil
}

// Start runs the production qualification path and accepts only the exact
// pinned model name, manifest digest, and catalog size.
func (m *JobManager) Start(ctx context.Context, request EvaluationRequest) (EvaluationJob, error) {
	if !IsPinnedCandidate(request.ModelName, request.ModelDigest, request.ExpectedCatalogSizeBytes) {
		return EvaluationJob{}, ErrEvaluationCandidateMismatch
	}
	return m.start(ctx, request)
}

// startExploratoryForTest is an unexported seam for synthetic JobManager tests
// that exercise generic runner mechanics with fake model identities.
func (m *JobManager) startExploratoryForTest(ctx context.Context, request EvaluationRequest) (EvaluationJob, error) {
	return m.start(ctx, request)
}

func (m *JobManager) start(ctx context.Context, request EvaluationRequest) (EvaluationJob, error) {
	if ctx == nil || m.provider == nil || m.resident == nil || request.ModelName == "" || request.ModelDigest == "" || request.ExpectedCatalogSizeBytes < 0 ||
		request.Iterations < 1 || request.Iterations > maxEvaluationIterations ||
		request.ColdCycles < 1 || request.ColdCycles > maxEvaluationColdCycles {
		return EvaluationJob{}, ErrEvaluationInvalid
	}
	catalog, err := m.provider.Scan(ctx)
	if err != nil {
		return EvaluationJob{}, ErrEvaluationRuntime
	}
	var selected learning.Model
	for _, candidate := range catalog.Models {
		if candidate.Name == request.ModelName && candidate.Digest == request.ModelDigest {
			selected = candidate
			break
		}
	}
	if selected.Name == "" {
		return EvaluationJob{}, ErrEvaluationModelMissing
	}
	if request.ExpectedCatalogSizeBytes > 0 && selected.SizeBytes != request.ExpectedCatalogSizeBytes {
		return EvaluationJob{}, ErrEvaluationModelSizeChanged
	}
	dataset, digest, err := LoadDefaultDataset()
	if err != nil {
		return EvaluationJob{}, err
	}
	runtimeVersion := "unavailable"
	if versionProvider, ok := m.provider.(RuntimeVersionProvider); ok {
		if version, versionErr := versionProvider.RuntimeVersion(ctx); versionErr == nil {
			version = strings.TrimSpace(version)
			if version != "" && len(version) <= 128 {
				runtimeVersion = version
			}
		}
	}
	id, err := newEvaluationJobID()
	if err != nil {
		return EvaluationJob{}, errors.New("could not create model evaluation identity")
	}
	startedAt := time.Now().UTC()
	total := request.ColdCycles*2 + len(dataset.Cases)*request.Iterations
	resourceSampling := resourceSamplingOff
	if request.SampleResources {
		resourceSampling = resourceSamplingOn
	}
	job := EvaluationJob{
		ID:                        id,
		Status:                    "running",
		QualificationStatus:       "exploratory_only",
		ProviderWritesEnabled:     false,
		AssertionsCreated:         false,
		StartedAt:                 startedAt,
		UpdatedAt:                 startedAt,
		Progress:                  EvaluationProgress{Total: total},
		Dataset:                   describeDataset(dataset, digest),
		AcceptancePolicy:          AcceptancePolicyVersion,
		Runtime:                   catalog.Runtime,
		RuntimeVersion:            runtimeVersion,
		HostOS:                    runtime.GOOS,
		HostArchitecture:          runtime.GOARCH,
		HostCPUs:                  runtime.NumCPU(),
		Model:                     selected,
		Build:                     evaluationBuildIdentity(),
		ResourceSamplingRequested: request.SampleResources,
		ResourceSampling:          resourceSampling,
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return EvaluationJob{}, ErrEvaluationManagerClosed
	}
	if m.activeID != "" {
		m.mu.Unlock()
		return EvaluationJob{}, ErrEvaluationAlreadyRunning
	}
	jobContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), evaluationTimeout)
	done := make(chan struct{})
	m.jobs[id] = &evaluationJobState{job: job, done: done}
	m.order = append(m.order, id)
	m.activeID = id
	m.cancel = cancel
	m.done = done
	m.pruneLocked()
	m.mu.Unlock()

	go m.run(jobContext, cancel, done, id, selected, dataset, request.Iterations, request.ColdCycles, request.SampleResources)
	return job, nil
}

func (m *JobManager) Get(id string) (EvaluationJob, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	state, ok := m.jobs[id]
	if !ok {
		return EvaluationJob{}, ErrEvaluationNotFound
	}
	return state.job, nil
}

// List returns the retained session jobs newest first. It returns at most the
// five reports held by this process and never persists or exposes model output
// beyond this core session.
func (m *JobManager) List() []EvaluationJob {
	m.mu.RLock()
	defer m.mu.RUnlock()
	jobs := make([]EvaluationJob, 0, len(m.order))
	for index := len(m.order) - 1; index >= 0; index-- {
		if state, ok := m.jobs[m.order[index]]; ok {
			jobs = append(jobs, state.job)
		}
	}
	return jobs
}

func (m *JobManager) Cancel(id string) (EvaluationJob, error) {
	m.mu.RLock()
	state, ok := m.jobs[id]
	if !ok {
		m.mu.RUnlock()
		return EvaluationJob{}, ErrEvaluationNotFound
	}
	job := state.job
	cancel := context.CancelFunc(nil)
	if m.activeID == id {
		cancel = m.cancel
	}
	m.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	return job, nil
}

func (m *JobManager) Wait(ctx context.Context, id string) error {
	m.mu.RLock()
	state, ok := m.jobs[id]
	if !ok {
		m.mu.RUnlock()
		return ErrEvaluationNotFound
	}
	done := state.done
	m.mu.RUnlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return nil
	}
}

func (m *JobManager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	cancel := m.cancel
	done := m.done
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (m *JobManager) run(ctx context.Context, cancel context.CancelFunc, done chan struct{}, id string, model learning.Model, dataset Dataset, iterations, coldCycles int, sampleResources bool) {
	var sampler resourceSampling
	if sampleResources && m.sampler != nil {
		sampler = m.sampler()
	}
	report := RunControlledModel(ctx, m.provider, m.resident, model, dataset, iterations, coldCycles, func(caseID string, step, total int) {
		m.mu.Lock()
		if state, ok := m.jobs[id]; ok && state.job.Status == "running" {
			state.job.Progress = EvaluationProgress{Step: step, Total: total, CaseID: caseID}
			state.job.UpdatedAt = time.Now().UTC()
		}
		m.mu.Unlock()
	})
	finishedAt := time.Now().UTC()
	jobErr := ctx.Err()
	cancel()
	var resources *ResourceMetrics
	if sampler != nil {
		metrics := sampler.Stop()
		resources = &metrics
	}
	m.mu.Lock()
	if state, ok := m.jobs[id]; ok {
		state.job.Evaluation = &report
		state.job.Resources = resources
		state.job.FinishedAt = &finishedAt
		state.job.UpdatedAt = finishedAt
		state.job.Progress.Completed = true
		switch jobErr {
		case context.Canceled:
			state.job.Status = "cancelled"
		case context.DeadlineExceeded:
			state.job.Status = "failed"
			state.job.ErrorCode = "evaluation_timeout"
		default:
			state.job.Status = "completed"
		}
	}
	if m.activeID == id {
		m.activeID = ""
		m.cancel = nil
		m.done = nil
	}
	close(done)
	m.mu.Unlock()
}

func (m *JobManager) pruneLocked() {
	for len(m.order) > maxEvaluationJobs {
		removed := false
		for index, id := range m.order {
			if id == m.activeID {
				continue
			}
			delete(m.jobs, id)
			m.order = append(m.order[:index], m.order[index+1:]...)
			removed = true
			break
		}
		if !removed {
			return
		}
	}
}

func newEvaluationJobID() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return "eval-" + hex.EncodeToString(random[:]), nil
}

func describeDataset(dataset Dataset, digest string) EvaluationDatasetIdentity {
	identity := EvaluationDatasetIdentity{Classification: dataset.Classification, Version: dataset.Version, SHA256: digest, TotalCases: len(dataset.Cases)}
	for _, testCase := range dataset.Cases {
		switch testCase.Category {
		case "positive":
			identity.PositiveCases++
		case "abstention":
			identity.AbstentionCases++
		}
		for _, dimension := range testCase.Dimensions {
			switch dimension {
			case "adversarial":
				identity.Adversarial++
			case "competing_values":
				identity.CompetingValues++
			}
		}
	}
	return identity
}

func evaluationBuildIdentity() EvaluationBuildIdentity {
	identity := EvaluationBuildIdentity{GoVersion: runtime.Version()}
	if info, ok := debug.ReadBuildInfo(); ok {
		identity.GoVersion = info.GoVersion
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				identity.SourceRevision = setting.Value
			case "vcs.modified":
				identity.SourceDirty = setting.Value
			}
		}
	}
	if identity.SourceRevision == "" || identity.SourceDirty == "" {
		ctx, cancel := context.WithTimeout(context.Background(), buildMetadataCommandTimeout)
		defer cancel()
		if identity.SourceRevision == "" {
			if output, err := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "HEAD").Output(); err == nil {
				identity.SourceRevision = strings.TrimSpace(string(output))
			}
		}
		if identity.SourceDirty == "" {
			if output, err := exec.CommandContext(ctx, "git", "status", "--porcelain", "--untracked-files=normal").Output(); err == nil {
				if strings.TrimSpace(string(output)) == "" {
					identity.SourceDirty = "false"
				} else {
					identity.SourceDirty = "true"
				}
			}
		}
	}
	path, err := os.Executable()
	if err != nil {
		return identity
	}
	file, err := os.Open(path)
	if err != nil {
		return identity
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err == nil {
		identity.BinarySHA256 = hex.EncodeToString(hash.Sum(nil))
	}
	return identity
}
