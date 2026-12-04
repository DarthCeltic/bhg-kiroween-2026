package learning

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	// DecisionClassifierPurpose isolates this fixed task from the existing
	// quote-extraction grant; it remains short-lived and process-session-only.
	DecisionClassifierPurpose = authority.DecisionClassifierPurpose
	// DecisionClassificationTaskID is the only task currently supported by this
	// proposal-only classifier. Its meaning is server-defined and part of the
	// request digest; callers cannot supply alternate task text.
	DecisionClassificationTaskID = "agreement_commitment_change_review"
	// DecisionClassificationTaskMeaning is shown to the owner and sent to the
	// model as immutable instructions for the fixed classification task.
	DecisionClassificationTaskMeaning = "Classify whether the exact event indicates a possible agreement or commitment change that may require owner review."
	// DecisionChoiceAMeaning and DecisionChoiceBMeaning define the only two
	// semantic options associated with the otherwise opaque choice IDs.
	DecisionChoiceAMeaning = "A possible agreement or commitment change is indicated; owner review may be needed."
	DecisionChoiceBMeaning = "No agreement or commitment change is indicated by this event."
	// DecisionClassifierMaxContextBytes bounds exact context bytes sent to an adapter.
	DecisionClassifierMaxContextBytes      = MaxLocalAnalysisBytes
	decisionClassifierMaxResponseBytes     = 8 << 10
	decisionClassifierProbabilityTolerance = 1e-6
	decisionClassifierProposalStatus       = "untrusted_proposal"
	decisionClassifierQualification        = "not_qualified"
	syntheticDecisionContextID             = "synthetic-event-001"
	syntheticDecisionContextText           = `{"event_kind":"synthetic.choice_review","subject":"Synthetic choice","body":"Synthetic fixture only."}`
	syntheticDecisionModelName             = "synthetic-decision-model"
	syntheticDecisionModelDigest           = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	syntheticDecisionModelSizeBytes        = int64(1)
)

var (
	ErrDecisionClassifierInvalidRequest = errors.New("local decision-classifier request is invalid")
	ErrDecisionClassifierGrantInactive  = errors.New("local decision-classifier grant is inactive or mismatched")
	ErrDecisionClassifierOutputInvalid  = errors.New("local decision-classifier response is invalid")
	ErrDecisionClassifierSyntheticOnly  = errors.New("synthetic decision adapter accepts synthetic fixtures only")
)

// DecisionClassificationState describes a review-only result from a bounded
// classifier. None of the states is an owner decision or authority outcome.
type DecisionClassificationState string

const (
	// DecisionClassified indicates a review-only candidate choice with a score distribution.
	DecisionClassified DecisionClassificationState = "classified"
	// DecisionAbstained indicates no candidate was proposed for a fixed reason.
	DecisionAbstained DecisionClassificationState = "abstained"
	// DecisionUncertain indicates scores were returned without a selected candidate.
	DecisionUncertain DecisionClassificationState = "uncertain"
)

// DecisionChoiceID is a fixed non-semantic choice key. Labels and actions are
// deliberately outside the adapter contract.
type DecisionChoiceID string

const (
	// DecisionChoiceA and DecisionChoiceB are synthetic non-semantic option keys.
	DecisionChoiceA DecisionChoiceID = "choice_a"
	DecisionChoiceB DecisionChoiceID = "choice_b"
)

// DecisionClassificationRequest is one exact, bounded context/model request.
// The context bytes are untrusted input and are not instructions to this code.
type DecisionClassificationRequest struct {
	RequestID     string
	TaskID        string
	ContextID     string
	ContextSHA256 string
	Context       []byte
	Choices       []DecisionChoiceID
	Model         Model
	Purpose       string
	Destination   string
	GrantID       string
}

// DecisionInferenceAdapter supplies raw structured output. Implementations
// must not write trusted state; the only adapter added here is synthetic.
type DecisionInferenceAdapter interface {
	ClassifyDecision(context.Context, DecisionClassificationRequest) ([]byte, error)
}

// DecisionGrantReader is the read-only view implemented by the existing
// process-session local-model grant store. This consumer never creates,
// consumes, revokes, or extends a grant.
type DecisionGrantReader interface {
	Active(string) (authority.LocalModelGrant, bool)
}

// DecisionProbability contains one bounded choice key and finite score.
type DecisionProbability struct {
	ChoiceID    DecisionChoiceID `json:"choice_id"`
	Probability float64          `json:"probability"`
}

// DecisionProposal is intentionally incapable of carrying project/agreement
// scope, accepted assertions, approvals, or actions. It is an ephemeral,
// untrusted review proposal only.
type DecisionProposal struct {
	RequestID                string                      `json:"request_id"`
	TaskID                   string                      `json:"task_id"`
	RequestSHA256            string                      `json:"request_sha256"`
	ContextID                string                      `json:"context_id"`
	ContextSHA256            string                      `json:"context_sha256"`
	ModelName                string                      `json:"model_name"`
	ModelDigest              string                      `json:"model_digest"`
	Purpose                  string                      `json:"purpose"`
	Destination              string                      `json:"destination"`
	State                    DecisionClassificationState `json:"state"`
	ChoiceID                 DecisionChoiceID            `json:"choice_id,omitempty"`
	ReasonCode               string                      `json:"reason_code,omitempty"`
	Probabilities            []DecisionProbability       `json:"probabilities"`
	Status                   string                      `json:"status"`
	ModelQualificationStatus string                      `json:"model_qualification_status"`
	SessionOnly              bool                        `json:"session_only"`
	ProposalOnly             bool                        `json:"proposal_only"`
}

// DecisionClassifier validates one exact owner-bound request around an
// injected adapter. It never dispatches actions or changes grant state.
type DecisionClassifier struct {
	grants  DecisionGrantReader
	adapter DecisionInferenceAdapter
}

func NewDecisionClassifier(grants DecisionGrantReader, adapter DecisionInferenceAdapter) *DecisionClassifier {
	return &DecisionClassifier{grants: grants, adapter: adapter}
}

// Classify returns a typed proposal only if the same exact session grant is
// active before and after adapter work. Cancellation or revocation discards
// late output. Its purpose cannot authorize the existing quote-extraction path.
func (c *DecisionClassifier) Classify(ctx context.Context, request DecisionClassificationRequest) (DecisionProposal, error) {
	if ctx == nil {
		return DecisionProposal{}, ErrDecisionClassifierInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return DecisionProposal{}, err
	}
	if err := validateDecisionClassificationRequest(request); err != nil {
		return DecisionProposal{}, err
	}
	if c == nil || c.grants == nil || c.adapter == nil {
		return DecisionProposal{}, ErrDecisionClassifierInvalidRequest
	}
	if err := c.requireActiveGrant(request); err != nil {
		return DecisionProposal{}, err
	}
	modelOutput, err := c.adapter.ClassifyDecision(ctx, cloneDecisionClassificationRequest(request))
	if err != nil {
		return DecisionProposal{}, err
	}
	if err := ctx.Err(); err != nil {
		return DecisionProposal{}, err
	}
	if err := c.requireActiveGrant(request); err != nil {
		return DecisionProposal{}, err
	}
	taskID, state, choiceID, reasonCode, probabilities, err := decodeDecisionClassificationOutput(modelOutput, request.TaskID, request.Choices)
	if err != nil {
		return DecisionProposal{}, err
	}
	if err := ctx.Err(); err != nil {
		return DecisionProposal{}, err
	}
	if err := c.requireActiveGrant(request); err != nil {
		return DecisionProposal{}, err
	}
	requestSHA256, err := decisionClassificationRequestDigest(request)
	if err != nil {
		return DecisionProposal{}, ErrDecisionClassifierInvalidRequest
	}
	return DecisionProposal{
		RequestID:                request.RequestID,
		TaskID:                   taskID,
		RequestSHA256:            requestSHA256,
		ContextID:                request.ContextID,
		ContextSHA256:            strings.ToLower(request.ContextSHA256),
		ModelName:                request.Model.Name,
		ModelDigest:              strings.ToLower(request.Model.Digest),
		Purpose:                  request.Purpose,
		Destination:              request.Destination,
		State:                    state,
		ChoiceID:                 choiceID,
		ReasonCode:               reasonCode,
		Probabilities:            probabilities,
		Status:                   decisionClassifierProposalStatus,
		ModelQualificationStatus: decisionClassifierQualification,
		SessionOnly:              true,
		ProposalOnly:             true,
	}, nil
}

func (c *DecisionClassifier) requireActiveGrant(request DecisionClassificationRequest) error {
	grant, active := c.grants.Active(request.GrantID)
	if !active || grant.Status != "granted" || grant.RevokedAt != nil || grant.ConsumedAt != nil ||
		grant.ID != request.GrantID || grant.SourceID != request.ContextID ||
		!strings.EqualFold(grant.SourceSHA256, request.ContextSHA256) ||
		grant.ModelName != request.Model.Name || !strings.EqualFold(grant.ModelDigest, request.Model.Digest) ||
		grant.Purpose != request.Purpose || grant.Purpose != DecisionClassifierPurpose ||
		grant.Destination != request.Destination || request.Destination != OllamaBaseURL {
		return ErrDecisionClassifierGrantInactive
	}
	return nil
}

func validateDecisionClassificationRequest(request DecisionClassificationRequest) error {
	if !validDecisionRequestID(request.RequestID) ||
		request.TaskID != DecisionClassificationTaskID ||
		!validDecisionContextID(request.ContextID) || !validDecisionDigest(request.ContextSHA256) ||
		len(request.Context) == 0 || len(request.Context) > DecisionClassifierMaxContextBytes || !utf8.Valid(request.Context) ||
		len(request.Choices) != 2 || request.Choices[0] != DecisionChoiceA || request.Choices[1] != DecisionChoiceB ||
		!isLocalModel(request.Model.Name, request.Model.Digest, request.Model.SizeBytes) ||
		request.Purpose != DecisionClassifierPurpose || request.Destination != OllamaBaseURL ||
		!validDecisionOpaqueID(request.GrantID, 128) {
		return ErrDecisionClassifierInvalidRequest
	}
	digest := sha256.Sum256(request.Context)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), request.ContextSHA256) {
		return ErrDecisionClassifierInvalidRequest
	}
	return nil
}

func validDecisionDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validDecisionRequestID(value string) bool {
	return validDecisionOpaqueID(value, 96)
}

func validDecisionContextID(value string) bool {
	return validDecisionOpaqueID(value, 256)
}

func validDecisionOpaqueID(value string, maxLength int) bool {
	if len(value) == 0 || len(value) > maxLength {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || strings.ContainsRune("._:-", char) {
			continue
		}
		return false
	}
	return true
}

type decisionRequestDigestPayload struct {
	RequestID     string             `json:"request_id"`
	TaskID        string             `json:"task_id"`
	ContextID     string             `json:"context_id"`
	ContextSHA256 string             `json:"context_sha256"`
	Context       string             `json:"context"`
	ModelName     string             `json:"model_name"`
	ModelDigest   string             `json:"model_digest"`
	ModelSize     int64              `json:"model_size_bytes"`
	Purpose       string             `json:"purpose"`
	Destination   string             `json:"destination"`
	GrantID       string             `json:"grant_id"`
	Choices       []DecisionChoiceID `json:"choices"`
}

func decisionClassificationRequestDigest(request DecisionClassificationRequest) (string, error) {
	payload, err := json.Marshal(decisionRequestDigestPayload{
		RequestID: request.RequestID, TaskID: request.TaskID, ContextID: request.ContextID,
		ContextSHA256: strings.ToLower(request.ContextSHA256), Context: string(request.Context),
		ModelName: request.Model.Name, ModelDigest: strings.ToLower(request.Model.Digest),
		ModelSize: request.Model.SizeBytes, Purpose: request.Purpose, Destination: request.Destination,
		GrantID: request.GrantID, Choices: append([]DecisionChoiceID(nil), request.Choices...),
	})
	if err != nil {
		return "", fmt.Errorf("encode decision-classifier binding: %w", err)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

func cloneDecisionClassificationRequest(request DecisionClassificationRequest) DecisionClassificationRequest {
	request.Context = append([]byte(nil), request.Context...)
	request.Choices = append([]DecisionChoiceID(nil), request.Choices...)
	return request
}

type rawDecisionClassificationOutput struct {
	TaskID        string                      `json:"task_id"`
	State         DecisionClassificationState `json:"state"`
	ChoiceID      DecisionChoiceID            `json:"choice_id,omitempty"`
	ReasonCode    string                      `json:"reason_code,omitempty"`
	Probabilities []rawDecisionProbability    `json:"probabilities"`
}

type rawDecisionProbability struct {
	ChoiceID    DecisionChoiceID `json:"choice_id"`
	Probability json.RawMessage  `json:"probability"`
}

func decodeDecisionClassificationOutput(raw []byte, expectedTaskID string, choices []DecisionChoiceID) (string, DecisionClassificationState, DecisionChoiceID, string, []DecisionProbability, error) {
	if len(raw) == 0 || len(raw) > decisionClassifierMaxResponseBytes {
		return "", "", "", "", nil, ErrDecisionClassifierOutputInvalid
	}
	var output rawDecisionClassificationOutput
	if err := strictjson.Decode(raw, &output); err != nil {
		return "", "", "", "", nil, ErrDecisionClassifierOutputInvalid
	}
	if expectedTaskID != DecisionClassificationTaskID || output.TaskID != expectedTaskID {
		return "", "", "", "", nil, ErrDecisionClassifierOutputInvalid
	}
	probabilities := make([]DecisionProbability, 0, len(output.Probabilities))
	for _, rawProbability := range output.Probabilities {
		probability, err := strconv.ParseFloat(string(rawProbability.Probability), 64)
		if err != nil {
			return "", "", "", "", nil, ErrDecisionClassifierOutputInvalid
		}
		probabilities = append(probabilities, DecisionProbability{ChoiceID: rawProbability.ChoiceID, Probability: probability})
	}
	if !validDecisionClassificationOutput(output.State, output.ChoiceID, output.ReasonCode, probabilities, choices) {
		return "", "", "", "", nil, ErrDecisionClassifierOutputInvalid
	}
	return output.TaskID, output.State, output.ChoiceID, output.ReasonCode, probabilities, nil
}

func validDecisionClassificationOutput(state DecisionClassificationState, choiceID DecisionChoiceID, reasonCode string, probabilities []DecisionProbability, choices []DecisionChoiceID) bool {
	switch state {
	case DecisionClassified:
		return reasonCode == "" && validDecisionDistribution(probabilities, choices) &&
			validDecisionChoice(choiceID) && uniquelyHighestDecisionChoice(choiceID, probabilities)
	case DecisionAbstained:
		return choiceID == "" && len(probabilities) == 0 && validDecisionAbstainReason(reasonCode)
	case DecisionUncertain:
		return choiceID == "" && validDecisionAbstainReason(reasonCode) && validDecisionDistribution(probabilities, choices)
	default:
		return false
	}
}

func validDecisionDistribution(probabilities []DecisionProbability, choices []DecisionChoiceID) bool {
	if len(choices) != 2 || choices[0] != DecisionChoiceA || choices[1] != DecisionChoiceB || len(probabilities) != len(choices) {
		return false
	}
	seen := make(map[DecisionChoiceID]struct{}, len(probabilities))
	total := 0.0
	for index, item := range probabilities {
		if item.ChoiceID != choices[index] || !validDecisionChoice(item.ChoiceID) || math.IsNaN(item.Probability) || math.IsInf(item.Probability, 0) ||
			item.Probability < 0 || item.Probability > 1 {
			return false
		}
		if _, duplicate := seen[item.ChoiceID]; duplicate {
			return false
		}
		seen[item.ChoiceID] = struct{}{}
		total += item.Probability
	}
	if len(seen) != len(choices) || math.IsNaN(total) || math.IsInf(total, 0) {
		return false
	}
	return math.Abs(total-1) <= decisionClassifierProbabilityTolerance
}

func uniquelyHighestDecisionChoice(choiceID DecisionChoiceID, probabilities []DecisionProbability) bool {
	chosenProbability := -1.0
	maximumProbability := -1.0
	maximumCount := 0
	for _, item := range probabilities {
		if item.Probability > maximumProbability {
			maximumProbability = item.Probability
			maximumCount = 1
		} else if item.Probability == maximumProbability {
			maximumCount++
		}
		if item.ChoiceID == choiceID {
			chosenProbability = item.Probability
		}
	}
	return chosenProbability == maximumProbability && maximumCount == 1
}

func validDecisionChoice(choiceID DecisionChoiceID) bool {
	return choiceID == DecisionChoiceA || choiceID == DecisionChoiceB
}

func validDecisionAbstainReason(reasonCode string) bool {
	switch reasonCode {
	case "insufficient_evidence", "ambiguous_context", "low_margin":
		return true
	default:
		return false
	}
}

// SyntheticDecisionScenario selects one deterministic in-process fixture.
// This adapter never contacts a model runtime or any external service.
type SyntheticDecisionScenario string

const (
	SyntheticDecisionClassified SyntheticDecisionScenario = "classified"
	SyntheticDecisionAbstained  SyntheticDecisionScenario = "abstained"
	SyntheticDecisionUncertain  SyntheticDecisionScenario = "uncertain"
)

type SyntheticDecisionAdapter struct {
	scenario SyntheticDecisionScenario
}

func NewSyntheticDecisionAdapter(scenario SyntheticDecisionScenario) *SyntheticDecisionAdapter {
	return &SyntheticDecisionAdapter{scenario: scenario}
}

func (a *SyntheticDecisionAdapter) ClassifyDecision(ctx context.Context, request DecisionClassificationRequest) ([]byte, error) {
	if ctx == nil || ctx.Err() != nil {
		if ctx == nil {
			return nil, ErrDecisionClassifierInvalidRequest
		}
		return nil, ctx.Err()
	}
	if a == nil || validateDecisionClassificationRequest(request) != nil || request.ContextID != syntheticDecisionContextID ||
		!bytes.Equal(request.Context, []byte(syntheticDecisionContextText)) || request.Model.Name != syntheticDecisionModelName ||
		request.Model.Digest != syntheticDecisionModelDigest || request.Model.SizeBytes != syntheticDecisionModelSizeBytes {
		return nil, ErrDecisionClassifierSyntheticOnly
	}
	output := rawDecisionClassificationOutput{TaskID: request.TaskID}
	switch a.scenario {
	case SyntheticDecisionClassified:
		output = rawDecisionClassificationOutput{
			State: DecisionClassified, ChoiceID: DecisionChoiceA,
			Probabilities: []rawDecisionProbability{
				{ChoiceID: DecisionChoiceA, Probability: json.RawMessage("0.7")},
				{ChoiceID: DecisionChoiceB, Probability: json.RawMessage("0.3")},
			},
		}
	case SyntheticDecisionAbstained:
		output = rawDecisionClassificationOutput{State: DecisionAbstained, ReasonCode: "insufficient_evidence"}
	case SyntheticDecisionUncertain:
		output = rawDecisionClassificationOutput{
			State: DecisionUncertain, ReasonCode: "low_margin",
			Probabilities: []rawDecisionProbability{
				{ChoiceID: DecisionChoiceA, Probability: json.RawMessage("0.51")},
				{ChoiceID: DecisionChoiceB, Probability: json.RawMessage("0.49")},
			},
		}
	default:
		return nil, ErrDecisionClassifierOutputInvalid
	}
	output.TaskID = request.TaskID
	return json.Marshal(output)
}
