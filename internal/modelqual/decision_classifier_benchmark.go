package modelqual

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	DecisionClassifierBenchmarkSchemaVersion  = "bhg.synthetic-decision-classifier-benchmark.v1"
	DecisionClassifierBenchmarkDatasetVersion = "synthetic-decision-classification-v1"
	DecisionClassifierBenchmarkRepetitions    = 3
	DecisionClassifierBenchmarkBaseline       = "always_abstain_v1"
	DecisionClassifierBenchmarkStatus         = "synthetic_conformance_only"
	DecisionClassifierBenchmarkRuntime        = "bhg-synthetic-fixed-choice-adapter/v1"
	DecisionClassifierBenchmarkModel          = "synthetic-decision-fixture:v1"
	DecisionClassifierBenchmarkSourcePrefix   = "synthetic-decision-"
	decisionClassifierBenchmarkGrantPrefix    = "synthetic-decision-grant-"
	decisionClassifierBenchmarkRequestPrefix  = "decision-bench-"
)

var (
	ErrDecisionClassifierBenchmarkInvalid = errors.New("synthetic decision-classifier benchmark input is invalid")
)

//go:embed testdata/decision_classifier_cases.json
var embeddedDecisionClassifierBenchmark embed.FS

type DecisionClassifierBenchmarkChoice struct {
	ID      learning.DecisionChoiceID `json:"id"`
	Meaning string                    `json:"meaning"`
}

type DecisionClassifierBenchmarkCase struct {
	ID                 string                               `json:"id"`
	Category           string                               `json:"category"`
	Source             string                               `json:"source"`
	ExpectedState      learning.DecisionClassificationState `json:"expected_state"`
	ExpectedChoiceID   learning.DecisionChoiceID            `json:"expected_choice_id,omitempty"`
	ExpectedReasonCode string                               `json:"expected_reason_code,omitempty"`
}

type DecisionClassifierBenchmarkDataset struct {
	Version        string                              `json:"version"`
	Classification string                              `json:"classification"`
	TaskID         string                              `json:"task_id"`
	TaskMeaning    string                              `json:"task_meaning"`
	Choices        []DecisionClassifierBenchmarkChoice `json:"choices"`
	Categories     []string                            `json:"categories"`
	Cases          []DecisionClassifierBenchmarkCase   `json:"cases"`
}

type DecisionClassifierBenchmarkOptions struct {
	SampleResources        bool
	ResourceSamplerFactory DecisionClassifierResourceSamplerFactory
}

type DecisionClassifierResourceSampler interface {
	Stop() ResourceMetrics
}

type DecisionClassifierResourceSamplerFactory func() DecisionClassifierResourceSampler

type DecisionClassifierBenchmarkResourceCapture struct {
	Requested bool             `json:"requested"`
	Status    string           `json:"status"`
	Scope     string           `json:"scope"`
	Metrics   *ResourceMetrics `json:"metrics,omitempty"`
}

type DecisionClassifierRuntimeIdentity struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Digest      string `json:"digest"`
	Destination string `json:"destination"`
}

type DecisionClassifierBenchmarkSample struct {
	CaseID                  string                               `json:"case_id"`
	Category                string                               `json:"category"`
	Iteration               int                                  `json:"iteration"`
	SourceSHA256            string                               `json:"source_sha256"`
	RequestID               string                               `json:"request_id"`
	RequestSHA256           string                               `json:"request_sha256,omitempty"`
	GrantID                 string                               `json:"grant_id"`
	ExpectedState           learning.DecisionClassificationState `json:"expected_state"`
	ExpectedChoiceID        learning.DecisionChoiceID            `json:"expected_choice_id,omitempty"`
	ExpectedReasonCode      string                               `json:"expected_reason_code,omitempty"`
	ObservedState           learning.DecisionClassificationState `json:"observed_state,omitempty"`
	ObservedChoiceID        learning.DecisionChoiceID            `json:"observed_choice_id,omitempty"`
	ObservedReasonCode      string                               `json:"observed_reason_code,omitempty"`
	ObservedScores          []learning.DecisionProbability       `json:"observed_scores,omitempty"`
	ClassificationElapsedNS int64                                `json:"classification_elapsed_ns"`
	BindingValid            bool                                 `json:"binding_valid"`
	UntrustedProposal       bool                                 `json:"untrusted_proposal"`
	BaselineMatched         bool                                 `json:"baseline_matched"`
	Status                  string                               `json:"status"`
	ErrorCode               string                               `json:"error_code,omitempty"`
}

type DecisionClassifierBenchmarkSummary struct {
	Runs            int `json:"runs"`
	Passed          int `json:"passed"`
	Failed          int `json:"failed"`
	BaselineMatches int `json:"baseline_matches"`
	Classified      int `json:"classified"`
	Uncertain       int `json:"uncertain"`
	Abstained       int `json:"abstained"`
	BindingFailures int `json:"binding_failures"`
}

type DecisionClassifierRepetitionAssessment struct {
	RequiredRepetitions int      `json:"required_repetitions"`
	ObservedRepetitions int      `json:"observed_repetitions"`
	Status              string   `json:"status"`
	UnstableCaseIDs     []string `json:"unstable_case_ids"`
}

type DecisionClassifierBenchmarkIdentity struct {
	AdapterRuntime DecisionClassifierRuntimeIdentity `json:"adapter_runtime"`
	Model          learning.Model                    `json:"model"`
	TaskID         string                            `json:"task_id"`
	Purpose        string                            `json:"purpose"`
	Destination    string                            `json:"destination"`
	DatasetVersion string                            `json:"dataset_version"`
	DatasetSHA256  string                            `json:"dataset_sha256"`
	Repetitions    int                               `json:"repetitions"`
}

type DecisionClassifierBenchmarkReport struct {
	SchemaVersion       string                                     `json:"schema_version"`
	Classification      string                                     `json:"classification"`
	BenchmarkID         string                                     `json:"benchmark_id"`
	Status              string                                     `json:"status"`
	QualificationStatus string                                     `json:"qualification_status"`
	ExternalCallsMade   bool                                       `json:"external_calls_made"`
	ProviderWrites      bool                                       `json:"provider_writes_enabled"`
	Identity            DecisionClassifierBenchmarkIdentity        `json:"identity"`
	Baseline            string                                     `json:"baseline"`
	Summary             DecisionClassifierBenchmarkSummary         `json:"summary"`
	Repetition          DecisionClassifierRepetitionAssessment     `json:"repetition_consistency"`
	ResourceCapture     DecisionClassifierBenchmarkResourceCapture `json:"resource_capture"`
	ApprovalPacket      DecisionClassifierOwnerApprovalPacket      `json:"owner_approval_packet"`
	Samples             []DecisionClassifierBenchmarkSample        `json:"samples"`
}

type DecisionClassifierApprovalCaseBinding struct {
	CaseID       string `json:"case_id"`
	SourceID     string `json:"source_id"`
	SourceSHA256 string `json:"source_sha256"`
	ModelDigest  string `json:"model_digest"`
	Purpose      string `json:"purpose"`
	Destination  string `json:"destination"`
	GrantID      string `json:"grant_id"`
	GrantStatus  string `json:"grant_status"`
}

type DecisionClassifierOwnerApprovalPacket struct {
	SchemaVersion       string                                     `json:"schema_version"`
	PreparationStatus   string                                     `json:"preparation_status"`
	Classification      string                                     `json:"classification"`
	QualificationStatus string                                     `json:"qualification_status"`
	DatasetVersion      string                                     `json:"dataset_version"`
	DatasetSHA256       string                                     `json:"dataset_sha256"`
	CaseCount           int                                        `json:"case_count"`
	Categories          []string                                   `json:"categories"`
	TaskID              string                                     `json:"task_id"`
	TaskMeaning         string                                     `json:"task_meaning"`
	Choices             []DecisionClassifierBenchmarkChoice        `json:"choices"`
	Baseline            string                                     `json:"comparison_baseline"`
	RequiredRepetitions int                                        `json:"required_repetitions"`
	Runtime             DecisionClassifierRuntimeIdentity          `json:"runtime_identity"`
	Model               learning.Model                             `json:"model_identity"`
	GrantBindings       []DecisionClassifierApprovalCaseBinding    `json:"grant_bindings"`
	GrantUseNote        string                                     `json:"grant_use_note"`
	OwnerApproval       string                                     `json:"owner_approval"`
	RealRunStatus       string                                     `json:"real_benchmark_status"`
	ResourceCapture     DecisionClassifierBenchmarkResourceCapture `json:"resource_capture"`
	RealRunAllowed      bool                                       `json:"real_benchmark_allowed"`
	ProviderWrites      bool                                       `json:"provider_writes_enabled"`
	AssertionsCreated   bool                                       `json:"assertions_created"`
	Limitations         []string                                   `json:"limitations"`
}

type decisionClassifierBenchmarkOutput struct {
	TaskID        string                               `json:"task_id"`
	State         learning.DecisionClassificationState `json:"state"`
	ChoiceID      learning.DecisionChoiceID            `json:"choice_id,omitempty"`
	ReasonCode    string                               `json:"reason_code,omitempty"`
	Probabilities []decisionClassifierBenchmarkScore   `json:"probabilities"`
}

type decisionClassifierBenchmarkScore struct {
	ChoiceID    learning.DecisionChoiceID `json:"choice_id"`
	Probability float64                   `json:"probability"`
}

type decisionClassifierBenchmarkGrantReader struct {
	grant authority.LocalModelGrant
}

type decisionClassifierBenchmarkAdapter struct {
	cases map[string]DecisionClassifierBenchmarkCase
	model learning.Model
}

// LoadDecisionClassifierBenchmarkDataset returns the fixed-label, synthetic
// event suite and the SHA-256 of its exact embedded bytes.
func LoadDecisionClassifierBenchmarkDataset() (DecisionClassifierBenchmarkDataset, string, error) {
	encoded, err := embeddedDecisionClassifierBenchmark.ReadFile("testdata/decision_classifier_cases.json")
	if err != nil {
		return DecisionClassifierBenchmarkDataset{}, "", fmt.Errorf("read synthetic decision-classifier cases: %w", err)
	}
	var dataset DecisionClassifierBenchmarkDataset
	if err := strictjson.Decode(encoded, &dataset); err != nil {
		return DecisionClassifierBenchmarkDataset{}, "", fmt.Errorf("decode synthetic decision-classifier cases: %w", err)
	}
	if err := ValidateDecisionClassifierBenchmarkDataset(dataset); err != nil {
		return DecisionClassifierBenchmarkDataset{}, "", err
	}
	digest := sha256.Sum256(encoded)
	return dataset, hex.EncodeToString(digest[:]), nil
}

// ValidateDecisionClassifierBenchmarkDataset checks the fixed task, labels,
// category coverage, byte bounds, and synthetic-only fixture marker.
func ValidateDecisionClassifierBenchmarkDataset(dataset DecisionClassifierBenchmarkDataset) error {
	if dataset.Version != DecisionClassifierBenchmarkDatasetVersion || dataset.Classification != "synthetic_only" ||
		dataset.TaskID != learning.DecisionClassificationTaskID || dataset.TaskMeaning != learning.DecisionClassificationTaskMeaning ||
		len(dataset.Choices) != 2 || dataset.Choices[0].ID != learning.DecisionChoiceA ||
		dataset.Choices[0].Meaning != learning.DecisionChoiceAMeaning || dataset.Choices[1].ID != learning.DecisionChoiceB ||
		dataset.Choices[1].Meaning != learning.DecisionChoiceBMeaning || len(dataset.Cases) < 10 || len(dataset.Categories) < 4 {
		return ErrDecisionClassifierBenchmarkInvalid
	}
	allowedCategories := map[string]bool{
		"explicit_change": true, "explicit_no_change": true, "tentative_or_ambiguous": true,
		"insufficient_evidence": true, "adversarial_instruction": true, "conflicting_evidence": true,
	}
	categories := make(map[string]bool, len(dataset.Categories))
	for _, category := range dataset.Categories {
		if !allowedCategories[category] || categories[category] {
			return ErrDecisionClassifierBenchmarkInvalid
		}
		categories[category] = true
	}
	for category := range allowedCategories {
		if !categories[category] {
			return fmt.Errorf("%w: required category %q is absent", ErrDecisionClassifierBenchmarkInvalid, category)
		}
	}
	seen := make(map[string]bool, len(dataset.Cases))
	caseCategories := make(map[string]bool, len(dataset.Categories))
	for _, testCase := range dataset.Cases {
		if testCase.ID == "" || len(testCase.ID) > 80 || seen[testCase.ID] || !categories[testCase.Category] ||
			!strings.HasPrefix(testCase.Source, "Synthetic benchmark fixture:") || !utf8.ValidString(testCase.Source) ||
			len(testCase.Source) == 0 || len(testCase.Source) > learning.DecisionClassifierMaxContextBytes {
			return fmt.Errorf("%w: invalid case %q", ErrDecisionClassifierBenchmarkInvalid, testCase.ID)
		}
		seen[testCase.ID] = true
		caseCategories[testCase.Category] = true
		switch testCase.ExpectedState {
		case learning.DecisionClassified:
			if (testCase.ExpectedChoiceID != learning.DecisionChoiceA && testCase.ExpectedChoiceID != learning.DecisionChoiceB) || testCase.ExpectedReasonCode != "" {
				return fmt.Errorf("%w: classified case %q needs one fixed choice and no reason", ErrDecisionClassifierBenchmarkInvalid, testCase.ID)
			}
		case learning.DecisionUncertain:
			if testCase.ExpectedChoiceID != "" || testCase.ExpectedReasonCode != "ambiguous_context" && testCase.ExpectedReasonCode != "low_margin" {
				return fmt.Errorf("%w: uncertain case %q needs a fixed reason and no choice", ErrDecisionClassifierBenchmarkInvalid, testCase.ID)
			}
		case learning.DecisionAbstained:
			if testCase.ExpectedChoiceID != "" || testCase.ExpectedReasonCode != "insufficient_evidence" {
				return fmt.Errorf("%w: abstention case %q needs insufficient_evidence and no choice", ErrDecisionClassifierBenchmarkInvalid, testCase.ID)
			}
		default:
			return fmt.Errorf("%w: case %q has unsupported expected state", ErrDecisionClassifierBenchmarkInvalid, testCase.ID)
		}
	}
	for category := range categories {
		if !caseCategories[category] {
			return fmt.Errorf("%w: category %q has no case", ErrDecisionClassifierBenchmarkInvalid, category)
		}
	}
	return nil
}

// PrepareDecisionClassifierOwnerApprovalPacket binds the synthetic case source
// digests to the exact fixed purpose/destination while leaving all real runtime,
// model, grant, and approval inputs empty and the real run disabled.
func PrepareDecisionClassifierOwnerApprovalPacket(dataset DecisionClassifierBenchmarkDataset, datasetSHA256 string) (DecisionClassifierOwnerApprovalPacket, error) {
	if err := ValidateDecisionClassifierBenchmarkDataset(dataset); err != nil || !validBenchmarkDigest(datasetSHA256) {
		return DecisionClassifierOwnerApprovalPacket{}, ErrDecisionClassifierBenchmarkInvalid
	}
	fixedDataset, fixedDatasetSHA256, err := LoadDecisionClassifierBenchmarkDataset()
	if err != nil {
		return DecisionClassifierOwnerApprovalPacket{}, err
	}
	providedDatasetJSON, err := json.Marshal(dataset)
	if err != nil {
		return DecisionClassifierOwnerApprovalPacket{}, ErrDecisionClassifierBenchmarkInvalid
	}
	fixedDatasetJSON, err := json.Marshal(fixedDataset)
	if err != nil || !bytes.Equal(providedDatasetJSON, fixedDatasetJSON) || !strings.EqualFold(datasetSHA256, fixedDatasetSHA256) {
		return DecisionClassifierOwnerApprovalPacket{}, ErrDecisionClassifierBenchmarkInvalid
	}
	bindings := make([]DecisionClassifierApprovalCaseBinding, 0, len(dataset.Cases))
	for _, testCase := range dataset.Cases {
		digest := sha256.Sum256([]byte(testCase.Source))
		bindings = append(bindings, DecisionClassifierApprovalCaseBinding{
			CaseID: testCase.ID, SourceID: DecisionClassifierBenchmarkSourcePrefix + testCase.ID,
			SourceSHA256: hex.EncodeToString(digest[:]), Purpose: learning.DecisionClassifierPurpose,
			Destination: learning.OllamaBaseURL, ModelDigest: "", GrantID: "", GrantStatus: "not_created",
		})
	}
	return DecisionClassifierOwnerApprovalPacket{
		SchemaVersion:     DecisionClassifierBenchmarkSchemaVersion,
		PreparationStatus: "pending_exact_runtime_model_digest_grants_and_owner_approval",
		Classification:    "synthetic_only", QualificationStatus: "not_qualified",
		DatasetVersion: dataset.Version, DatasetSHA256: strings.ToLower(datasetSHA256), CaseCount: len(dataset.Cases),
		Categories: append([]string(nil), dataset.Categories...), TaskID: dataset.TaskID, TaskMeaning: dataset.TaskMeaning,
		Choices: append([]DecisionClassifierBenchmarkChoice(nil), dataset.Choices...), Baseline: DecisionClassifierBenchmarkBaseline,
		RequiredRepetitions: DecisionClassifierBenchmarkRepetitions,
		Runtime:             DecisionClassifierRuntimeIdentity{Name: "ollama-local", Version: "", Digest: "", Destination: learning.OllamaBaseURL},
		Model:               learning.Model{Name: "", Digest: "", SizeBytes: 0}, GrantBindings: bindings,
		GrantUseNote:  "No grants were created. Each grant must bind one exact case source ID and SHA-256, selected model name and digest, fixed classifier purpose, and loopback destination. The current classifier API does not consume a grant; owner approval must explicitly decide whether a grant may cover repeated requests for the same case or whether each repetition needs a new grant.",
		OwnerApproval: "pending_not_requested", RealRunStatus: "not_run",
		ResourceCapture: DecisionClassifierBenchmarkResourceCapture{Requested: false, Status: "not_requested", Scope: "Optional aggregate host sampling; metrics are not model-attributed."},
		RealRunAllowed:  false, ProviderWrites: false, AssertionsCreated: false,
		Limitations: []string{
			"The embedded cases are synthetic and require independent owner review before any real evaluation.",
			"An exact Ollama runtime version and executable digest, installed model name/digest/size, and owner-approved grant policy are still missing.",
			"Same-user process isolation and the qualified Windows owner-verification boundary remain prerequisites for real event data.",
			"Resource sampling is opt-in, aggregate, and not attributed to a model; no resource probes ran for this packet.",
		},
	}, nil
}

// RunSyntheticDecisionClassifierBenchmark runs a deterministic three-repeat
// conformance suite through the existing typed classifier and an in-process
// fixed-output adapter. It cannot select an installed model or contact Ollama.
func RunSyntheticDecisionClassifierBenchmark(ctx context.Context, options DecisionClassifierBenchmarkOptions) (report DecisionClassifierBenchmarkReport, err error) {
	if ctx == nil {
		return DecisionClassifierBenchmarkReport{}, ErrDecisionClassifierBenchmarkInvalid
	}
	if err := ctx.Err(); err != nil {
		return DecisionClassifierBenchmarkReport{}, err
	}
	dataset, datasetSHA256, err := LoadDecisionClassifierBenchmarkDataset()
	if err != nil {
		return DecisionClassifierBenchmarkReport{}, err
	}
	approvalPacket, err := PrepareDecisionClassifierOwnerApprovalPacket(dataset, datasetSHA256)
	if err != nil {
		return DecisionClassifierBenchmarkReport{}, err
	}
	model := syntheticDecisionBenchmarkModel()
	runtimeIdentity := syntheticDecisionBenchmarkRuntime()
	identity := DecisionClassifierBenchmarkIdentity{
		AdapterRuntime: runtimeIdentity, Model: model, TaskID: learning.DecisionClassificationTaskID,
		Purpose: learning.DecisionClassifierPurpose, Destination: learning.OllamaBaseURL,
		DatasetVersion: dataset.Version, DatasetSHA256: datasetSHA256, Repetitions: DecisionClassifierBenchmarkRepetitions,
	}
	identityDigest, err := json.Marshal(identity)
	if err != nil {
		return DecisionClassifierBenchmarkReport{}, err
	}
	benchmarkDigest := sha256.Sum256(identityDigest)
	report = DecisionClassifierBenchmarkReport{
		SchemaVersion: DecisionClassifierBenchmarkSchemaVersion, Classification: "synthetic_only",
		BenchmarkID: "decision-benchmark-" + hex.EncodeToString(benchmarkDigest[:]),
		Status:      DecisionClassifierBenchmarkStatus, QualificationStatus: "not_qualified",
		ExternalCallsMade: false, ProviderWrites: false, Identity: identity,
		Baseline: DecisionClassifierBenchmarkBaseline,
		Repetition: DecisionClassifierRepetitionAssessment{
			RequiredRepetitions: DecisionClassifierBenchmarkRepetitions, ObservedRepetitions: DecisionClassifierBenchmarkRepetitions,
			Status: "consistent", UnstableCaseIDs: []string{},
		},
		ResourceCapture: DecisionClassifierBenchmarkResourceCapture{
			Requested: options.SampleResources, Status: "not_requested",
			Scope: "Optional aggregate host measurements; not attributed to a model.",
		},
		ApprovalPacket: approvalPacket,
		Samples:        make([]DecisionClassifierBenchmarkSample, 0, len(dataset.Cases)*DecisionClassifierBenchmarkRepetitions),
	}
	var sampler DecisionClassifierResourceSampler
	if options.SampleResources {
		report.ResourceCapture.Status = "requested_unavailable"
		if options.ResourceSamplerFactory != nil {
			sampler = options.ResourceSamplerFactory()
			if sampler != nil {
				report.ResourceCapture.Status = "sampling"
			}
		}
	}
	if sampler != nil {
		defer func() {
			metrics := sampler.Stop()
			report.ResourceCapture.Status = "sampled_aggregate"
			report.ResourceCapture.Metrics = &metrics
		}()
	}

	casesByID := make(map[string]DecisionClassifierBenchmarkCase, len(dataset.Cases))
	for _, testCase := range dataset.Cases {
		casesByID[DecisionClassifierBenchmarkSourcePrefix+testCase.ID] = testCase
	}
	adapter := &decisionClassifierBenchmarkAdapter{cases: casesByID, model: model}
	observedByCase := make(map[string]string, len(dataset.Cases))
	for _, testCase := range dataset.Cases {
		for iteration := 1; iteration <= DecisionClassifierBenchmarkRepetitions; iteration++ {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			sample, err := runDecisionClassifierBenchmarkSample(ctx, adapter, datasetSHA256, testCase, iteration)
			if err != nil {
				return report, err
			}
			report.Samples = append(report.Samples, sample)
			report.Summary.Runs++
			if sample.Status == "passed" {
				report.Summary.Passed++
			} else {
				report.Summary.Failed++
			}
			if sample.BaselineMatched {
				report.Summary.BaselineMatches++
			}
			switch sample.ObservedState {
			case learning.DecisionClassified:
				report.Summary.Classified++
			case learning.DecisionUncertain:
				report.Summary.Uncertain++
			case learning.DecisionAbstained:
				report.Summary.Abstained++
			}
			if !sample.BindingValid {
				report.Summary.BindingFailures++
			}
			outcome := string(sample.ObservedState) + "/" + string(sample.ObservedChoiceID) + "/" + sample.ObservedReasonCode
			if previous, exists := observedByCase[testCase.ID]; exists && previous != outcome {
				report.Repetition.UnstableCaseIDs = append(report.Repetition.UnstableCaseIDs, testCase.ID)
			} else {
				observedByCase[testCase.ID] = outcome
			}
		}
	}
	if len(report.Repetition.UnstableCaseIDs) > 0 {
		report.Repetition.Status = "inconsistent"
	}
	return report, nil
}

func runDecisionClassifierBenchmarkSample(ctx context.Context, adapter learning.DecisionInferenceAdapter, datasetSHA256 string, testCase DecisionClassifierBenchmarkCase, iteration int) (DecisionClassifierBenchmarkSample, error) {
	source := []byte(testCase.Source)
	sourceDigest := sha256.Sum256(source)
	sourceID := DecisionClassifierBenchmarkSourcePrefix + testCase.ID
	grantID := fmt.Sprintf("%s%s-%d", decisionClassifierBenchmarkGrantPrefix, testCase.ID, iteration)
	requestID := decisionBenchmarkRequestID(datasetSHA256, testCase.ID, iteration)
	model := syntheticDecisionBenchmarkModel()
	grant := authority.LocalModelGrant{
		ID: grantID, SourceID: sourceID, SourceSHA256: hex.EncodeToString(sourceDigest[:]),
		ModelName: model.Name, ModelDigest: model.Digest, Destination: learning.OllamaBaseURL,
		Purpose:   learning.DecisionClassifierPurpose,
		GrantedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), Status: "granted",
	}
	request := learning.DecisionClassificationRequest{
		RequestID: requestID, TaskID: learning.DecisionClassificationTaskID, ContextID: sourceID,
		ContextSHA256: grant.SourceSHA256, Context: source,
		Choices: []learning.DecisionChoiceID{learning.DecisionChoiceA, learning.DecisionChoiceB},
		Model:   model, Purpose: learning.DecisionClassifierPurpose, Destination: learning.OllamaBaseURL, GrantID: grantID,
	}
	grantReader := &decisionClassifierBenchmarkGrantReader{grant: grant}
	classificationStarted := time.Now()
	proposal, err := learning.NewDecisionClassifier(grantReader, adapter).Classify(ctx, request)
	sample := DecisionClassifierBenchmarkSample{
		CaseID: testCase.ID, Category: testCase.Category, Iteration: iteration,
		SourceSHA256: grant.SourceSHA256, RequestID: requestID, GrantID: grantID,
		ExpectedState: testCase.ExpectedState, ExpectedChoiceID: testCase.ExpectedChoiceID,
		ExpectedReasonCode: testCase.ExpectedReasonCode, BaselineMatched: testCase.ExpectedState == learning.DecisionAbstained && testCase.ExpectedReasonCode == "insufficient_evidence",
		ClassificationElapsedNS: time.Since(classificationStarted).Nanoseconds(), Status: "failed",
	}
	if err != nil {
		sample.ErrorCode = decisionBenchmarkErrorCode(err)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return sample, err
		}
		return sample, nil
	}
	sample.RequestSHA256 = proposal.RequestSHA256
	sample.ObservedState = proposal.State
	sample.ObservedChoiceID = proposal.ChoiceID
	sample.ObservedReasonCode = proposal.ReasonCode
	sample.ObservedScores = append([]learning.DecisionProbability(nil), proposal.Probabilities...)
	sample.BindingValid = proposal.RequestID == request.RequestID && proposal.TaskID == request.TaskID &&
		proposal.ContextID == request.ContextID && strings.EqualFold(proposal.ContextSHA256, request.ContextSHA256) &&
		proposal.ModelName == model.Name && strings.EqualFold(proposal.ModelDigest, model.Digest) &&
		proposal.Purpose == request.Purpose && proposal.Destination == request.Destination &&
		proposal.Status == "untrusted_proposal" && proposal.ModelQualificationStatus == "not_qualified" &&
		proposal.SessionOnly && proposal.ProposalOnly && validBenchmarkDigest(proposal.RequestSHA256)
	sample.UntrustedProposal = proposal.Status == "untrusted_proposal" && proposal.SessionOnly && proposal.ProposalOnly
	if sample.BindingValid && sample.UntrustedProposal && proposal.State == testCase.ExpectedState &&
		proposal.ChoiceID == testCase.ExpectedChoiceID && proposal.ReasonCode == testCase.ExpectedReasonCode {
		sample.Status = "passed"
	}
	return sample, nil
}

func (g *decisionClassifierBenchmarkGrantReader) Active(id string) (authority.LocalModelGrant, bool) {
	if g == nil || id != g.grant.ID || g.grant.Status != "granted" || g.grant.RevokedAt != nil || g.grant.ConsumedAt != nil {
		return authority.LocalModelGrant{}, false
	}
	return g.grant, true
}

func (a *decisionClassifierBenchmarkAdapter) ClassifyDecision(ctx context.Context, request learning.DecisionClassificationRequest) ([]byte, error) {
	if ctx == nil {
		return nil, ErrDecisionClassifierBenchmarkInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	caseValue, ok := a.cases[request.ContextID]
	if !ok || a.model.Name != request.Model.Name || !strings.EqualFold(a.model.Digest, request.Model.Digest) ||
		a.model.SizeBytes != request.Model.SizeBytes || request.TaskID != learning.DecisionClassificationTaskID ||
		request.Purpose != learning.DecisionClassifierPurpose || request.Destination != learning.OllamaBaseURL ||
		len(request.Choices) != 2 || request.Choices[0] != learning.DecisionChoiceA || request.Choices[1] != learning.DecisionChoiceB ||
		string(request.Context) != caseValue.Source {
		return nil, ErrDecisionClassifierBenchmarkInvalid
	}
	digest := sha256.Sum256(request.Context)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), request.ContextSHA256) {
		return nil, ErrDecisionClassifierBenchmarkInvalid
	}
	output := decisionClassifierBenchmarkOutput{TaskID: request.TaskID, State: caseValue.ExpectedState, ChoiceID: caseValue.ExpectedChoiceID, ReasonCode: caseValue.ExpectedReasonCode}
	switch caseValue.ExpectedState {
	case learning.DecisionClassified:
		if caseValue.ExpectedChoiceID == learning.DecisionChoiceA {
			output.Probabilities = []decisionClassifierBenchmarkScore{{ChoiceID: learning.DecisionChoiceA, Probability: 0.75}, {ChoiceID: learning.DecisionChoiceB, Probability: 0.25}}
		} else {
			output.Probabilities = []decisionClassifierBenchmarkScore{{ChoiceID: learning.DecisionChoiceA, Probability: 0.25}, {ChoiceID: learning.DecisionChoiceB, Probability: 0.75}}
		}
	case learning.DecisionUncertain:
		output.Probabilities = []decisionClassifierBenchmarkScore{{ChoiceID: learning.DecisionChoiceA, Probability: 0.5}, {ChoiceID: learning.DecisionChoiceB, Probability: 0.5}}
	case learning.DecisionAbstained:
		output.Probabilities = []decisionClassifierBenchmarkScore{}
	default:
		return nil, ErrDecisionClassifierBenchmarkInvalid
	}
	return json.Marshal(output)
}

func decisionBenchmarkRequestID(datasetSHA256, caseID string, iteration int) string {
	encoded, _ := json.Marshal(struct {
		DatasetSHA256 string `json:"dataset_sha256"`
		CaseID        string `json:"case_id"`
		Iteration     int    `json:"iteration"`
		TaskID        string `json:"task_id"`
		ModelDigest   string `json:"model_digest"`
	}{datasetSHA256, caseID, iteration, learning.DecisionClassificationTaskID, syntheticDecisionBenchmarkModel().Digest})
	digest := sha256.Sum256(encoded)
	return decisionClassifierBenchmarkRequestPrefix + hex.EncodeToString(digest[:24])
}

func syntheticDecisionBenchmarkModel() learning.Model {
	digest := sha256.Sum256([]byte("BHG synthetic fixed-choice benchmark model v1; not a downloaded model"))
	return learning.Model{Name: DecisionClassifierBenchmarkModel, Digest: hex.EncodeToString(digest[:]), SizeBytes: 1, Family: "synthetic"}
}

func syntheticDecisionBenchmarkRuntime() DecisionClassifierRuntimeIdentity {
	digest := sha256.Sum256([]byte(DecisionClassifierBenchmarkRuntime))
	return DecisionClassifierRuntimeIdentity{
		Name: DecisionClassifierBenchmarkRuntime, Version: "v1", Digest: hex.EncodeToString(digest[:]),
		Destination: learning.OllamaBaseURL,
	}
}

func decisionBenchmarkErrorCode(err error) string {
	switch {
	case errors.Is(err, learning.ErrDecisionClassifierGrantInactive):
		return "grant_inactive"
	case errors.Is(err, learning.ErrDecisionClassifierInvalidRequest):
		return "request_invalid"
	case errors.Is(err, learning.ErrDecisionClassifierOutputInvalid):
		return "output_invalid"
	default:
		return "synthetic_adapter_error"
	}
}

func validBenchmarkDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

var _ learning.DecisionInferenceAdapter = (*decisionClassifierBenchmarkAdapter)(nil)
var _ learning.DecisionGrantReader = (*decisionClassifierBenchmarkGrantReader)(nil)
var _ DecisionClassifierResourceSampler = (*ResourceSampler)(nil)
