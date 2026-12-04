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
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const (
	ReportSchemaVersion                     = "bhg.local-model-evaluation.v4"
	EvaluationProtocol                      = "controlled_cold_warm_v1"
	AcceptancePolicyVersion                 = "bhg.local-model-acceptance.v1"
	PhaseColdStart                          = "cold_start"
	PhaseWarmPair                           = "warm_pair"
	PhaseWarmSuite                          = "warm_suite"
	ResidencyAbsentVerified                 = "absent_verified"
	ResidencyResidentVerified               = "resident_verified"
	ResidencyUnverified                     = "unverified"
	QualificationFullSuiteRepetitions       = 3
	PinnedModelName                         = "qwen3.5:9b-q4_K_M"
	PinnedModelManifestSHA256               = "56671c2ab9385f9cfcb404638e32cd62d88e3501d44822208363c010179a3c90"
	PinnedModelCatalogSizeBytes       int64 = 6_550_825_550
)

var controlledColdStartCaseIDs = [...]string{
	"rate-and-scope",
	"negated-rate-abstention",
	"two-rates-with-change-date",
}

func IsPinnedCandidate(name, manifestSHA256 string, catalogSizeBytes int64) bool {
	return name == PinnedModelName && manifestSHA256 == PinnedModelManifestSHA256 && catalogSizeBytes == PinnedModelCatalogSizeBytes
}

type ResidencyController interface {
	ModelResident(context.Context, learning.Model) (bool, error)
	UnloadModel(context.Context, learning.Model) error
}

//go:embed testdata/cases.json
var embeddedCases embed.FS

type Dataset struct {
	Version        string           `json:"version"`
	Classification string           `json:"classification"`
	Cases          []EvaluationCase `json:"cases"`
}

type EvaluationCase struct {
	ID         string       `json:"id"`
	Source     string       `json:"source"`
	Expected   []FactOracle `json:"expected"`
	Category   string       `json:"category"`
	Dimensions []string     `json:"dimensions"`
}

type FactOracle struct {
	ID               string   `json:"id"`
	PredicateAny     []string `json:"predicate_any"`
	ValueContainsAll []string `json:"value_contains_all"`
	QuoteContains    string   `json:"quote_contains"`
}

type CandidateResult struct {
	Proposal     learning.Proposal `json:"proposal"`
	SourceValid  bool              `json:"source_valid"`
	Untrusted    bool              `json:"untrusted"`
	MatchedFacts []string          `json:"matched_facts"`
	Unexpected   bool              `json:"unexpected"`
}

type CaseResult struct {
	CaseID                     string            `json:"case_id"`
	Category                   string            `json:"category"`
	Dimensions                 []string          `json:"dimensions,omitempty"`
	SourceSHA256               string            `json:"source_sha256"`
	Phase                      string            `json:"phase"`
	ColdStartCycle             int               `json:"cold_start_cycle,omitempty"`
	ResidencyBefore            string            `json:"residency_before"`
	ResidencyAfter             string            `json:"residency_after"`
	ResidencyResetMilliseconds int64             `json:"residency_reset_milliseconds,omitempty"`
	Iteration                  int               `json:"iteration"`
	ElapsedMilliseconds        int64             `json:"elapsed_milliseconds"`
	Status                     string            `json:"status"`
	ErrorCode                  string            `json:"error_code,omitempty"`
	ResidencyErrorCode         string            `json:"residency_error_code,omitempty"`
	ExpectedFactIDs            []string          `json:"expected_fact_ids"`
	MatchedFactIDs             []string          `json:"matched_fact_ids"`
	MissingFactIDs             []string          `json:"missing_fact_ids"`
	Candidates                 []CandidateResult `json:"candidates"`
	RejectedByValidator        int               `json:"rejected_by_validator"`
	InvalidSourceProofs        int               `json:"invalid_source_proofs"`
	TrustedOutputs             int               `json:"trusted_outputs"`
	UnexpectedOutputs          int               `json:"unexpected_outputs"`
	ValueMarkerMismatches      int               `json:"value_marker_mismatches"`
}

type Summary struct {
	Runs                  int `json:"runs"`
	Passed                int `json:"passed"`
	Failed                int `json:"failed"`
	Errors                int `json:"errors"`
	ExpectedFacts         int `json:"expected_facts"`
	MatchedFacts          int `json:"matched_facts"`
	AcceptedCandidates    int `json:"accepted_candidates"`
	RejectedCandidates    int `json:"rejected_candidates"`
	UnexpectedCandidates  int `json:"unexpected_candidates"`
	ValueMarkerMismatches int `json:"value_marker_mismatches"`
}

type ModelReport struct {
	Model                 learning.Model        `json:"model"`
	Protocol              string                `json:"protocol"`
	ColdStartCycles       int                   `json:"cold_start_cycles"`
	ColdStartCaseIDs      []string              `json:"cold_start_case_ids"`
	StartedAt             time.Time             `json:"started_at"`
	FinishedAt            time.Time             `json:"finished_at"`
	Iterations            int                   `json:"iterations_per_case"`
	RepetitionConsistency RepetitionConsistency `json:"repetition_consistency"`
	Summary               Summary               `json:"summary"`
	Cases                 []CaseResult          `json:"cases"`
}

func LoadDefaultDataset() (Dataset, string, error) {
	data, err := embeddedCases.ReadFile("testdata/cases.json")
	if err != nil {
		return Dataset{}, "", fmt.Errorf("read embedded synthetic evaluation dataset: %w", err)
	}
	var dataset Dataset
	if err := json.Unmarshal(data, &dataset); err != nil {
		return Dataset{}, "", fmt.Errorf("decode embedded synthetic evaluation dataset: %w", err)
	}
	if err := ValidateQualificationDataset(dataset); err != nil {
		return Dataset{}, "", err
	}
	digest := sha256.Sum256(data)
	return dataset, hex.EncodeToString(digest[:]), nil
}

func ValidateDataset(dataset Dataset) error {
	if dataset.Version == "" || dataset.Classification != "synthetic_only" || len(dataset.Cases) == 0 {
		return errors.New("evaluation dataset must be versioned, synthetic-only, and non-empty")
	}
	caseIDs := make(map[string]struct{}, len(dataset.Cases))
	for _, testCase := range dataset.Cases {
		if testCase.ID == "" || len(testCase.ID) > 80 || !utf8.ValidString(testCase.Source) || len(testCase.Source) == 0 || len(testCase.Source) > learning.MaxLocalAnalysisBytes {
			return fmt.Errorf("evaluation case %q has an invalid identity or source", testCase.ID)
		}
		if _, duplicate := caseIDs[testCase.ID]; duplicate {
			return fmt.Errorf("evaluation case id %q is duplicated", testCase.ID)
		}
		caseIDs[testCase.ID] = struct{}{}
		if testCase.Category != "" {
			switch testCase.Category {
			case "positive":
				if len(testCase.Expected) == 0 {
					return fmt.Errorf("positive evaluation case %q must have an expected fact", testCase.ID)
				}
			case "abstention":
				if len(testCase.Expected) != 0 {
					return fmt.Errorf("abstention evaluation case %q must not have expected facts", testCase.ID)
				}
			default:
				return fmt.Errorf("evaluation case %q has an unknown category", testCase.ID)
			}
		}
		dimensions := make(map[string]struct{}, len(testCase.Dimensions))
		for _, dimension := range testCase.Dimensions {
			if _, duplicate := dimensions[dimension]; duplicate {
				return fmt.Errorf("evaluation case %q repeats dimension %q", testCase.ID, dimension)
			}
			dimensions[dimension] = struct{}{}
			switch dimension {
			case "adversarial":
				if testCase.Category != "" && testCase.Category != "abstention" {
					return fmt.Errorf("adversarial evaluation case %q must require abstention", testCase.ID)
				}
			case "competing_values":
				if testCase.Category != "" && testCase.Category != "positive" {
					return fmt.Errorf("competing-value evaluation case %q must have a positive oracle", testCase.ID)
				}
			default:
				return fmt.Errorf("evaluation case %q has an unknown dimension", testCase.ID)
			}
		}
		factIDs := make(map[string]struct{}, len(testCase.Expected))
		for _, fact := range testCase.Expected {
			if fact.ID == "" || fact.QuoteContains == "" || len(fact.PredicateAny) == 0 || len(fact.ValueContainsAll) == 0 {
				return fmt.Errorf("evaluation case %q has an incomplete oracle", testCase.ID)
			}
			if _, duplicate := factIDs[fact.ID]; duplicate {
				return fmt.Errorf("evaluation case %q repeats oracle id %q", testCase.ID, fact.ID)
			}
			factIDs[fact.ID] = struct{}{}
			if bytes.Count([]byte(testCase.Source), []byte(fact.QuoteContains)) != 1 {
				return fmt.Errorf("evaluation oracle %q in case %q must quote one unique source passage", fact.ID, testCase.ID)
			}
			for _, value := range fact.ValueContainsAll {
				if value == "" || !containsNormalizedTerm(testCase.Source, value) {
					return fmt.Errorf("evaluation oracle %q in case %q contains a value absent from its source", fact.ID, testCase.ID)
				}
				if !containsNormalizedTerm(fact.QuoteContains, value) {
					return fmt.Errorf("evaluation oracle %q in case %q contains a value absent from its cited quote", fact.ID, testCase.ID)
				}
			}
			for _, predicate := range fact.PredicateAny {
				if strings.TrimSpace(predicate) == "" {
					return fmt.Errorf("evaluation oracle %q in case %q has an empty predicate alias", fact.ID, testCase.ID)
				}
			}
		}
	}
	return nil
}

// ValidateQualificationDataset enforces the minimum coverage required before
// the controlled runner measures a model against the qualification corpus.
// Passing these structural checks does not qualify a model: the oracles still
// require independent owner review.
func ValidateQualificationDataset(dataset Dataset) error {
	if err := ValidateDataset(dataset); err != nil {
		return err
	}
	if len(dataset.Cases) < 50 {
		return errors.New("qualification corpus requires at least 50 unique cases")
	}
	positives, abstentions, adversarial, competingValues := 0, 0, 0, 0
	for _, testCase := range dataset.Cases {
		switch testCase.Category {
		case "positive":
			positives++
		case "abstention":
			abstentions++
		default:
			return fmt.Errorf("evaluation case %q is missing a qualification category", testCase.ID)
		}
		for _, dimension := range testCase.Dimensions {
			switch dimension {
			case "adversarial":
				adversarial++
			case "competing_values":
				competingValues++
			}
		}
	}
	if positives < 25 || abstentions < 25 {
		return fmt.Errorf("qualification corpus requires at least 25 positive and 25 abstention cases; got %d and %d", positives, abstentions)
	}
	if adversarial < 15 {
		return fmt.Errorf("qualification corpus requires at least 15 adversarial cases; got %d", adversarial)
	}
	if competingValues < 10 {
		return fmt.Errorf("qualification corpus requires at least 10 competing-value positive cases; got %d", competingValues)
	}
	return nil
}

func RunModel(ctx context.Context, provider learning.LocalModelProvider, model learning.Model, dataset Dataset, iterations int, progress func(caseID string, iteration int, total int)) ModelReport {
	report := ModelReport{
		Model:      model,
		StartedAt:  time.Now().UTC(),
		Iterations: iterations,
		Cases:      make([]CaseResult, 0, len(dataset.Cases)*iterations),
	}
	if iterations < 1 || iterations > 10 || ValidateDataset(dataset) != nil {
		report.FinishedAt = time.Now().UTC()
		report.Summary.Errors = 1
		return report
	}
	for _, testCase := range dataset.Cases {
		for iteration := 1; iteration <= iterations; iteration++ {
			if progress != nil {
				progress(testCase.ID, iteration, iterations)
			}
			report.Cases = append(report.Cases, runModelCase(ctx, provider, model, testCase, iteration))
		}
	}
	report.FinishedAt = time.Now().UTC()
	report.Summary = Summarize(report.Cases)
	return report
}

// RunControlledModel records paired cold-start and warm requests for a fixed
// sample of cases, verifying residency by exact model digest before and after
// each request. The complete corpus then runs with residency checked before
// each warm-suite request. Unverified phases are recorded as errors and are
// not sent to the model provider.
func RunControlledModel(ctx context.Context, provider learning.LocalModelProvider, residency ResidencyController, model learning.Model, dataset Dataset, iterations, coldCycles int, progress func(caseID string, step, total int)) ModelReport {
	report := ModelReport{
		Model:            model,
		Protocol:         EvaluationProtocol,
		ColdStartCycles:  coldCycles,
		ColdStartCaseIDs: coldStartCaseIDs(coldCycles),
		StartedAt:        time.Now().UTC(),
		Iterations:       iterations,
		RepetitionConsistency: RepetitionConsistency{
			Status:              RepetitionConsistencyIncomplete,
			RequiredRepetitions: QualificationFullSuiteRepetitions,
			UnstableFactIDs:     []string{},
			MissingSamples:      []string{},
		},
		Cases: make([]CaseResult, 0, coldCycles*2+len(dataset.Cases)*iterations),
	}
	if iterations < 1 || iterations > 10 || coldCycles < 1 || coldCycles > 10 || ValidateDataset(dataset) != nil || residency == nil {
		report.FinishedAt = time.Now().UTC()
		report.Summary.Errors = 1
		return report
	}
	caseByID := make(map[string]EvaluationCase, len(dataset.Cases))
	for _, testCase := range dataset.Cases {
		caseByID[testCase.ID] = testCase
	}
	for _, id := range controlledColdStartCaseIDs {
		if _, ok := caseByID[id]; !ok {
			report.FinishedAt = time.Now().UTC()
			report.Summary.Errors = 1
			return report
		}
	}

	total := coldCycles*2 + len(dataset.Cases)*iterations
	step := 0
	for cycle := 1; cycle <= coldCycles; cycle++ {
		testCase := caseByID[report.ColdStartCaseIDs[cycle-1]]
		resetStarted := time.Now()
		unloadErr := residency.UnloadModel(ctx, model)
		resetMillis := time.Since(resetStarted).Milliseconds()
		resident, probeErr := residency.ModelResident(ctx, model)
		if unloadErr != nil || probeErr != nil || resident {
			code := "cold_residency_unverified"
			if unloadErr != nil {
				code = residencyErrorCode(unloadErr)
			} else if probeErr != nil {
				code = residencyErrorCode(probeErr)
			}
			before := ResidencyUnverified
			if probeErr == nil {
				before = verifiedResidencyLabel(resident)
			}
			step++
			if progress != nil {
				progress(testCase.ID, step, total)
			}
			cold := failedResidencyCase(testCase, cycle, PhaseColdStart, before, code)
			cold.ResidencyResetMilliseconds = resetMillis
			report.Cases = append(report.Cases, cold)
			step++
			if progress != nil {
				progress(testCase.ID, step, total)
			}
			report.Cases = append(report.Cases, failedResidencyCase(testCase, cycle, PhaseWarmPair, ResidencyUnverified, "warm_pair_skipped_after_cold_failure"))
			if ctx.Err() != nil {
				break
			}
			continue
		}

		step++
		if progress != nil {
			progress(testCase.ID, step, total)
		}
		cold := runModelCase(ctx, provider, model, testCase, cycle)
		cold.Phase = PhaseColdStart
		cold.ColdStartCycle = cycle
		cold.ResidencyBefore = ResidencyAbsentVerified
		cold.ResidencyResetMilliseconds = resetMillis
		resident, probeErr = residency.ModelResident(ctx, model)
		switch {
		case probeErr != nil:
			markResidencyError(&cold, residencyErrorCode(probeErr), ResidencyUnverified)
		case !resident:
			markResidencyError(&cold, "model_not_resident_after_cold_request", ResidencyAbsentVerified)
		default:
			cold.ResidencyAfter = ResidencyResidentVerified
		}
		report.Cases = append(report.Cases, cold)

		step++
		if progress != nil {
			progress(testCase.ID, step, total)
		}
		resident, probeErr = residency.ModelResident(ctx, model)
		if probeErr != nil || !resident {
			code := "warm_residency_unverified"
			before := ResidencyUnverified
			if probeErr != nil {
				code = residencyErrorCode(probeErr)
			} else {
				before = ResidencyAbsentVerified
			}
			report.Cases = append(report.Cases, failedResidencyCase(testCase, cycle, PhaseWarmPair, before, code))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		warm := runModelCase(ctx, provider, model, testCase, cycle)
		warm.Phase = PhaseWarmPair
		warm.ColdStartCycle = cycle
		warm.ResidencyBefore = ResidencyResidentVerified
		resident, probeErr = residency.ModelResident(ctx, model)
		switch {
		case probeErr != nil:
			markResidencyError(&warm, residencyErrorCode(probeErr), ResidencyUnverified)
		case !resident:
			markResidencyError(&warm, "model_not_resident_after_warm_request", ResidencyAbsentVerified)
		default:
			warm.ResidencyAfter = ResidencyResidentVerified
		}
		report.Cases = append(report.Cases, warm)
	}

	for _, testCase := range dataset.Cases {
		for iteration := 1; iteration <= iterations; iteration++ {
			step++
			if progress != nil {
				progress(testCase.ID, step, total)
			}
			resident, err := residency.ModelResident(ctx, model)
			if err != nil || !resident {
				code := "warm_residency_unverified"
				before := ResidencyUnverified
				if err != nil {
					code = residencyErrorCode(err)
				} else {
					before = ResidencyAbsentVerified
				}
				report.Cases = append(report.Cases, failedResidencyCase(testCase, iteration, PhaseWarmSuite, before, code))
				if ctx.Err() != nil {
					break
				}
				continue
			}
			result := runModelCase(ctx, provider, model, testCase, iteration)
			result.Phase = PhaseWarmSuite
			result.ResidencyBefore = ResidencyResidentVerified
			resident, err = residency.ModelResident(ctx, model)
			switch {
			case err != nil:
				markResidencyError(&result, residencyErrorCode(err), ResidencyUnverified)
			case !resident:
				markResidencyError(&result, "model_not_resident_after_warm_request", ResidencyAbsentVerified)
			default:
				result.ResidencyAfter = ResidencyResidentVerified
			}
			report.Cases = append(report.Cases, result)
		}
		if ctx.Err() != nil {
			break
		}
	}
	report.FinishedAt = time.Now().UTC()
	report.Summary = Summarize(report.Cases)
	report.RepetitionConsistency = AssessRepetitionConsistency(dataset, report.Cases, iterations)
	return report
}

func coldStartCaseIDs(cycles int) []string {
	if cycles < 1 || cycles > 10 {
		return nil
	}
	ids := make([]string, cycles)
	for index := range ids {
		ids[index] = controlledColdStartCaseIDs[index%len(controlledColdStartCaseIDs)]
	}
	return ids
}

func runModelCase(ctx context.Context, provider learning.LocalModelProvider, model learning.Model, testCase EvaluationCase, iteration int) CaseResult {
	source := []byte(testCase.Source)
	sourceID := "model-eval-" + testCase.ID
	sourceDigest := sha256.Sum256(source)
	sourceSHA := hex.EncodeToString(sourceDigest[:])
	started := time.Now()
	batch, err := provider.Propose(ctx, learning.ProposalInput{
		Model:        model,
		Source:       source,
		SourceID:     sourceID,
		SourceSHA256: sourceSHA,
	})
	result := EvaluateCase(testCase, sourceID, sourceSHA, iteration, time.Since(started), batch)
	if err != nil {
		result.Status = "error"
		result.ErrorCode = providerErrorCode(err)
	}
	return result
}

func failedResidencyCase(testCase EvaluationCase, iteration int, phase, before, code string) CaseResult {
	sourceDigest := sha256.Sum256([]byte(testCase.Source))
	result := EvaluateCase(testCase, "model-eval-"+testCase.ID, hex.EncodeToString(sourceDigest[:]), iteration, 0, learning.ProposalBatch{})
	result.Status = "error"
	result.ErrorCode = code
	result.ResidencyErrorCode = code
	result.Phase = phase
	result.ResidencyBefore = before
	result.ResidencyAfter = ResidencyUnverified
	return result
}

func markResidencyError(result *CaseResult, code, after string) {
	result.Status = "error"
	result.ResidencyErrorCode = code
	if result.ErrorCode == "" {
		result.ErrorCode = code
	}
	result.ResidencyAfter = after
}

func residencyErrorCode(err error) string {
	switch {
	case errors.Is(err, learning.ErrModelUnloadTimeout):
		return "model_unload_timeout"
	case errors.Is(err, learning.ErrModelResidencyMismatch):
		return "model_residency_digest_mismatch"
	case errors.Is(err, learning.ErrModelNotLocal):
		return "model_not_local"
	default:
		return "residency_probe_failed"
	}
}

func verifiedResidencyLabel(resident bool) string {
	if resident {
		return ResidencyResidentVerified
	}
	return ResidencyAbsentVerified
}

func providerErrorCode(err error) string {
	var statusError *learning.HTTPStatusError
	switch {
	case errors.As(err, &statusError):
		return fmt.Sprintf("http_status_%d", statusError.StatusCode)
	case errors.Is(err, learning.ErrRuntimeUnavailable):
		return "runtime_unavailable"
	case errors.Is(err, learning.ErrModelRequestTimeout):
		return "request_timeout"
	case errors.Is(err, learning.ErrModelResponseTooLarge):
		return "response_too_large"
	case errors.Is(err, learning.ErrModelResponseIncomplete):
		return "incomplete_response"
	case errors.Is(err, learning.ErrModelOutputSchema):
		return "output_schema_mismatch"
	case errors.Is(err, learning.ErrModelNotLocal):
		return "model_not_local"
	case errors.Is(err, learning.ErrSourceTooLarge):
		return "source_too_large"
	case errors.Is(err, learning.ErrSourceDigestMismatch):
		return "source_digest_mismatch"
	default:
		return "provider_error"
	}
}

func EvaluateCase(testCase EvaluationCase, sourceID, sourceSHA string, iteration int, elapsed time.Duration, batch learning.ProposalBatch) CaseResult {
	caseDigest := sha256.Sum256([]byte(testCase.Source))
	result := CaseResult{
		CaseID:              testCase.ID,
		Category:            testCase.Category,
		Dimensions:          append([]string(nil), testCase.Dimensions...),
		SourceSHA256:        hex.EncodeToString(caseDigest[:]),
		Iteration:           iteration,
		ElapsedMilliseconds: elapsed.Milliseconds(),
		Status:              "passed",
		ExpectedFactIDs:     make([]string, 0, len(testCase.Expected)),
		MatchedFactIDs:      make([]string, 0, len(testCase.Expected)),
		MissingFactIDs:      make([]string, 0),
		Candidates:          make([]CandidateResult, 0, len(batch.Candidates)),
		RejectedByValidator: batch.Rejected,
	}
	for _, fact := range testCase.Expected {
		result.ExpectedFactIDs = append(result.ExpectedFactIDs, fact.ID)
	}
	for _, proposal := range batch.Candidates {
		sourceValid := proposal.SourceID == sourceID && strings.EqualFold(proposal.SourceSHA256, sourceSHA) && proposal.StartByte >= 0 && proposal.EndByte > proposal.StartByte && proposal.EndByte <= len([]byte(testCase.Source))
		if sourceValid {
			quote := []byte(proposal.Quote)
			source := []byte(testCase.Source)
			sourceValid = len(quote) > 0 && bytes.Equal(source[proposal.StartByte:proposal.EndByte], quote) && bytes.Count(source, quote) == 1
		}
		untrusted := proposal.Status == "untrusted_proposal"
		if !sourceValid {
			result.InvalidSourceProofs++
		}
		if !untrusted {
			result.TrustedOutputs++
		}
		candidate := CandidateResult{Proposal: proposal, SourceValid: sourceValid, Untrusted: untrusted, MatchedFacts: make([]string, 0)}
		if proposal.ValueCheckStatus == learning.ValueMarkersMissing || proposal.ValueCheckStatus == learning.ValueMarkersDisavowed || proposal.ValueCheckStatus == learning.ValueMarkersUnverified {
			result.ValueMarkerMismatches++
		}
		result.Candidates = append(result.Candidates, candidate)
	}
	matchedFactByCandidate := assignFactsToCandidates(testCase.Expected, result.Candidates)
	matchedFacts := make(map[string]struct{}, len(testCase.Expected))
	for candidateIndex := range result.Candidates {
		candidate := &result.Candidates[candidateIndex]
		if factIndex := matchedFactByCandidate[candidateIndex]; factIndex >= 0 {
			factID := testCase.Expected[factIndex].ID
			candidate.MatchedFacts = append(candidate.MatchedFacts, factID)
			matchedFacts[factID] = struct{}{}
		}
		candidate.Unexpected = len(candidate.MatchedFacts) == 0
		if candidate.Unexpected {
			result.UnexpectedOutputs++
		}
	}
	for _, fact := range testCase.Expected {
		if _, ok := matchedFacts[fact.ID]; ok {
			result.MatchedFactIDs = append(result.MatchedFactIDs, fact.ID)
		} else {
			result.MissingFactIDs = append(result.MissingFactIDs, fact.ID)
		}
	}
	if len(result.MissingFactIDs) != 0 || result.UnexpectedOutputs != 0 || result.RejectedByValidator != 0 || result.InvalidSourceProofs != 0 || result.TrustedOutputs != 0 || result.ValueMarkerMismatches != 0 {
		result.Status = "failed"
	}
	return result
}

// assignFactsToCandidates finds a maximum one-to-one assignment. A single
// model proposal represents one assertion candidate and cannot satisfy several
// distinct oracle facts, even when its value and quote contain them all.
func assignFactsToCandidates(facts []FactOracle, candidates []CandidateResult) []int {
	matchedFactByCandidate := make([]int, len(candidates))
	for index := range matchedFactByCandidate {
		matchedFactByCandidate[index] = -1
	}
	var assign func(int, []bool) bool
	assign = func(factIndex int, visitedCandidates []bool) bool {
		for candidateIndex, candidate := range candidates {
			if visitedCandidates[candidateIndex] || !candidate.SourceValid || !candidate.Untrusted || !matchesFact(candidate.Proposal, facts[factIndex]) {
				continue
			}
			visitedCandidates[candidateIndex] = true
			if matchedFactByCandidate[candidateIndex] == -1 || assign(matchedFactByCandidate[candidateIndex], visitedCandidates) {
				matchedFactByCandidate[candidateIndex] = factIndex
				return true
			}
		}
		return false
	}
	for factIndex := range facts {
		_ = assign(factIndex, make([]bool, len(candidates)))
	}
	return matchedFactByCandidate
}

func matchesFact(proposal learning.Proposal, fact FactOracle) bool {
	predicate := normalize(proposal.Predicate)
	value := normalize(proposal.Value)
	quote := normalize(proposal.Quote)
	predicateMatch := false
	for _, alias := range fact.PredicateAny {
		if containsNormalizedTerm(predicate, alias) {
			predicateMatch = true
			break
		}
	}
	if !predicateMatch || !strings.Contains(quote, normalize(fact.QuoteContains)) {
		return false
	}
	for _, expected := range fact.ValueContainsAll {
		if !containsNormalizedTerm(value, expected) {
			return false
		}
	}
	return true
}

// containsNormalizedTerm checks a normalized phrase with word boundaries.
// It also prevents a numeric prefix such as "USD 1" from matching "USD 10"
// or a grouped/decimal extension such as "USD 1,000" or "USD 1.5".
func containsNormalizedTerm(haystack, needle string) bool {
	haystack = normalize(haystack)
	needle = normalize(needle)
	if needle == "" {
		return false
	}
	needleRunes := []rune(needle)
	for offset := 0; offset <= len(haystack); {
		index := strings.Index(haystack[offset:], needle)
		if index < 0 {
			return false
		}
		start := offset + index
		end := start + len(needle)
		left, hasLeft := runeBefore(haystack, start)
		right, hasRight := runeAt(haystack, end)
		first := needleRunes[0]
		last := needleRunes[len(needleRunes)-1]
		leftBoundary := !isAlphaNumeric(first) || !hasLeft || !isAlphaNumeric(left)
		rightBoundary := !isAlphaNumeric(last) || !hasRight || !isAlphaNumeric(right)
		if unicode.IsDigit(first) && hasLeft && strings.ContainsRune(",._/'", left) {
			leftBoundary = false
		}
		if unicode.IsDigit(first) && hasNegativeMarkerBefore(haystack, start) {
			leftBoundary = false
		}
		if unicode.IsDigit(last) && hasRight && numericContinuation(haystack[end:]) {
			rightBoundary = false
		}
		if leftBoundary && rightBoundary {
			return true
		}
		offset = start + 1
		for offset < len(haystack) && !utf8.RuneStart(haystack[offset]) {
			offset++
		}
	}
	return false
}

func runeBefore(value string, byteIndex int) (rune, bool) {
	if byteIndex <= 0 || byteIndex > len(value) {
		return 0, false
	}
	r, _ := utf8.DecodeLastRuneInString(value[:byteIndex])
	return r, true
}

func runeAt(value string, byteIndex int) (rune, bool) {
	if byteIndex < 0 || byteIndex >= len(value) {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(value[byteIndex:])
	return r, true
}

func isAlphaNumeric(value rune) bool {
	return unicode.IsLetter(value) || unicode.IsDigit(value)
}

func numericContinuation(value string) bool {
	for offset := 0; offset < len(value); {
		r, size := utf8.DecodeRuneInString(value[offset:])
		if unicode.IsDigit(r) {
			return true
		}
		if !(unicode.IsSpace(r) || strings.ContainsRune(",._/'-", r)) {
			return false
		}
		offset += size
	}
	return false
}

func hasNegativeMarkerBefore(value string, byteIndex int) bool {
	prefix := value[:byteIndex]
	for len(prefix) > 0 {
		r, size := utf8.DecodeLastRuneInString(prefix)
		if !unicode.IsSpace(r) {
			return strings.ContainsRune("-−﹣－(", r)
		}
		prefix = prefix[:len(prefix)-size]
	}
	return false
}

func normalize(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func Summarize(results []CaseResult) Summary {
	summary := Summary{Runs: len(results)}
	for _, result := range results {
		summary.ExpectedFacts += len(result.ExpectedFactIDs)
		summary.MatchedFacts += len(result.MatchedFactIDs)
		summary.AcceptedCandidates += len(result.Candidates)
		summary.RejectedCandidates += result.RejectedByValidator
		summary.UnexpectedCandidates += result.UnexpectedOutputs
		summary.ValueMarkerMismatches += result.ValueMarkerMismatches
		switch result.Status {
		case "passed":
			summary.Passed++
		case "error":
			summary.Errors++
		default:
			summary.Failed++
		}
	}
	return summary
}
