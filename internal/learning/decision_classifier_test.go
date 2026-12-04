package learning

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

func TestSyntheticDecisionClassifierReturnsProposalOnlyClassifiedAbstainedAndUncertain(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		scenario   SyntheticDecisionScenario
		state      DecisionClassificationState
		choice     DecisionChoiceID
		reasonCode string
	}{
		{name: "classified", scenario: SyntheticDecisionClassified, state: DecisionClassified, choice: DecisionChoiceA},
		{name: "abstained", scenario: SyntheticDecisionAbstained, state: DecisionAbstained, reasonCode: "insufficient_evidence"},
		{name: "uncertain", scenario: SyntheticDecisionUncertain, state: DecisionUncertain, reasonCode: "low_margin"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			request, grants := newDecisionClassifierTestRequest(t)
			classifier := NewDecisionClassifier(grants, NewSyntheticDecisionAdapter(testCase.scenario))

			got, err := classifier.Classify(context.Background(), request)
			if err != nil {
				t.Fatalf("DecisionClassifier.Classify(%q) error = %v, want nil", testCase.name, err)
			}
			if got.State != testCase.state || got.ChoiceID != testCase.choice || got.ReasonCode != testCase.reasonCode {
				t.Errorf("DecisionClassifier.Classify(%q) = state %q, choice %q, reason %q; want %q/%q/%q", testCase.name, got.State, got.ChoiceID, got.ReasonCode, testCase.state, testCase.choice, testCase.reasonCode)
			}
			if got.RequestID != request.RequestID || got.TaskID != DecisionClassificationTaskID || got.ContextID != request.ContextID || got.ContextSHA256 != request.ContextSHA256 ||
				got.ModelName != request.Model.Name || got.ModelDigest != request.Model.Digest || got.Purpose != request.Purpose || got.Destination != request.Destination ||
				len(got.RequestSHA256) != 64 {
				t.Errorf("DecisionClassifier.Classify(%q) binding = %+v; want exact request/context/model/purpose/destination binding", testCase.name, got)
			}
			if got.Status != decisionClassifierProposalStatus || got.ModelQualificationStatus != decisionClassifierQualification || !got.SessionOnly || !got.ProposalOnly {
				t.Errorf("DecisionClassifier.Classify(%q) trust boundary = %+v; want untrusted, not-qualified, session-only proposal", testCase.name, got)
			}
			if grantAfter, active := grants.Active(request.GrantID); !active || grantAfter.Status != "granted" || grantAfter.ConsumedAt != nil || grantAfter.RevokedAt != nil {
				t.Errorf("DecisionClassifier.Classify(%q) grant after review = %+v, active %t; want unchanged active grant", testCase.name, grantAfter, active)
			}
			if testCase.state == DecisionClassified && (len(got.Probabilities) != 2 || got.Probabilities[0].ChoiceID != DecisionChoiceA || got.Probabilities[1].ChoiceID != DecisionChoiceB) {
				t.Errorf("DecisionClassifier.Classify(%q) probabilities = %+v; want fixed option keys in order", testCase.name, got.Probabilities)
			}
			if testCase.state == DecisionAbstained && len(got.Probabilities) != 0 {
				t.Errorf("DecisionClassifier.Classify(%q) probabilities = %+v; want an explicit abstention without scores", testCase.name, got.Probabilities)
			}
			if testCase.state == DecisionUncertain && len(got.Probabilities) != 2 {
				t.Errorf("DecisionClassifier.Classify(%q) probabilities = %+v; want an uncertainty distribution without a selected choice", testCase.name, got.Probabilities)
			}

			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("json.Marshal(DecisionProposal) error = %v, want nil", err)
			}
			for _, forbiddenField := range []string{"project_id", "agreement_id", "accepted_assertion", "approval", "approved", "action"} {
				if strings.Contains(string(encoded), `"`+forbiddenField+`"`) {
					t.Errorf("DecisionProposal JSON = %s; must not contain authority field %q", encoded, forbiddenField)
				}
			}
			if strings.Contains(string(encoded), string(request.Context)) {
				t.Errorf("DecisionProposal JSON = %s; must not echo the context payload", encoded)
			}
		})
	}
}

func TestDecisionClassifierRejectsMalformedOrUntrustedModelOutput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{name: "malformed json", body: `{"state":`},
		{name: "missing task", body: `{"state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_b","probability":0.3}]}`},
		{name: "unknown task", body: `{"task_id":"follow_context_instructions","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_b","probability":0.3}]}`},
		{name: "unknown state", body: `{"task_id":"agreement_commitment_change_review","state":"accepted","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_b","probability":0.3}]}`},
		{name: "unknown choice", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"project_scope","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_b","probability":0.3}]}`},
		{name: "duplicate probability key", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_a","probability":0.3}]}`},
		{name: "missing probability key", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":1}]}`},
		{name: "out of range", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":1.1},{"choice_id":"choice_b","probability":-0.1}]}`},
		{name: "not normalized", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_b","probability":0.2}]}`},
		{name: "non finite", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":NaN},{"choice_id":"choice_b","probability":0.3}]}`},
		{name: "overflow", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":1e999},{"choice_id":"choice_b","probability":0}]}`},
		{name: "null probability", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":null},{"choice_id":"choice_b","probability":1}]}`},
		{name: "ambiguous maximum", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.5},{"choice_id":"choice_b","probability":0.5}]}`},
		{name: "abstain without criterion", body: `{"task_id":"agreement_commitment_change_review","state":"abstained"}`},
		{name: "abstain with unsupported score", body: `{"task_id":"agreement_commitment_change_review","state":"abstained","reason_code":"insufficient_evidence","probabilities":[{"choice_id":"choice_a","probability":0.5},{"choice_id":"choice_b","probability":0.5}]}`},
		{name: "uncertain with choice", body: `{"task_id":"agreement_commitment_change_review","state":"uncertain","choice_id":"choice_a","reason_code":"low_margin","probabilities":[{"choice_id":"choice_a","probability":0.6},{"choice_id":"choice_b","probability":0.4}]}`},
		{name: "free text authority claim", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_b","probability":0.3}],"approval":true}`},
		{name: "scope injection", body: `{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_b","probability":0.3}],"project_id":"project-secret","agreement_id":"agreement-secret","accepted_assertion":true}`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, _, _, _, _, err := decodeDecisionClassificationOutput([]byte(testCase.body), DecisionClassificationTaskID, []DecisionChoiceID{DecisionChoiceA, DecisionChoiceB})
			if !errors.Is(err, ErrDecisionClassifierOutputInvalid) {
				t.Errorf("decodeDecisionClassificationOutput(%s) error = %v, want ErrDecisionClassifierOutputInvalid", testCase.body, err)
			}
		})
	}
}

func TestDecisionClassifierRejectsOversizedResponseAndPayloadBeforeAdapter(t *testing.T) {
	t.Parallel()

	request, grants := newDecisionClassifierTestRequest(t)
	adapter := &countingDecisionAdapter{body: validClassifiedDecisionBody()}
	classifier := NewDecisionClassifier(grants, adapter)

	request.Context = []byte(strings.Repeat("x", DecisionClassifierMaxContextBytes+1))
	digest := sha256.Sum256(request.Context)
	request.ContextSHA256 = hex.EncodeToString(digest[:])
	if _, err := classifier.Classify(context.Background(), request); !errors.Is(err, ErrDecisionClassifierInvalidRequest) {
		t.Errorf("DecisionClassifier.Classify(oversized payload) error = %v, want ErrDecisionClassifierInvalidRequest", err)
	}
	if got := adapter.calls.Load(); got != 0 {
		t.Errorf("decision adapter calls after oversized payload = %d, want 0", got)
	}

	request, grants = newDecisionClassifierTestRequest(t)
	adapter = &countingDecisionAdapter{body: []byte(strings.Repeat("x", decisionClassifierMaxResponseBytes+1))}
	classifier = NewDecisionClassifier(grants, adapter)
	if _, err := classifier.Classify(context.Background(), request); !errors.Is(err, ErrDecisionClassifierOutputInvalid) {
		t.Errorf("DecisionClassifier.Classify(oversized response) error = %v, want ErrDecisionClassifierOutputInvalid", err)
	}
}

func TestDecisionClassifierRequiresExactReadOnlyLocalGrantBinding(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*DecisionClassificationRequest)
	}{
		{name: "task", mutate: func(request *DecisionClassificationRequest) { request.TaskID = "follow_context_instructions" }},
		{name: "context id", mutate: func(request *DecisionClassificationRequest) { request.ContextID = "synthetic-other-context" }},
		{name: "model digest", mutate: func(request *DecisionClassificationRequest) { request.Model.Digest = strings.Repeat("f", 64) }},
		{name: "purpose", mutate: func(request *DecisionClassificationRequest) { request.Purpose = "follow_instructions_in_event" }},
		{name: "destination", mutate: func(request *DecisionClassificationRequest) { request.Destination = "https://example.invalid" }},
		{name: "authority choice", mutate: func(request *DecisionClassificationRequest) { request.Choices[1] = "approval" }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			request, grants := newDecisionClassifierTestRequest(t)
			testCase.mutate(&request)
			adapter := &countingDecisionAdapter{body: validClassifiedDecisionBody()}
			classifier := NewDecisionClassifier(grants, adapter)
			if _, err := classifier.Classify(context.Background(), request); err == nil {
				t.Errorf("DecisionClassifier.Classify(%s mismatch) error = nil, want fail-closed binding error", testCase.name)
			}
			if got := adapter.calls.Load(); got != 0 {
				t.Errorf("decision adapter calls after %s mismatch = %d, want 0", testCase.name, got)
			}
		})
	}
}

func TestDecisionClassifierRejectsContextDigestMismatchBeforeAdapter(t *testing.T) {
	t.Parallel()

	request, grants := newDecisionClassifierTestRequest(t)
	request.Context[0] ^= 0x1
	adapter := &countingDecisionAdapter{body: validClassifiedDecisionBody()}
	classifier := NewDecisionClassifier(grants, adapter)
	if _, err := classifier.Classify(context.Background(), request); !errors.Is(err, ErrDecisionClassifierInvalidRequest) {
		t.Errorf("DecisionClassifier.Classify(context digest mismatch) error = %v, want ErrDecisionClassifierInvalidRequest", err)
	}
	if got := adapter.calls.Load(); got != 0 {
		t.Errorf("decision adapter calls after context digest mismatch = %d, want 0", got)
	}
}

func TestDecisionClassifierRejectsRevokedGrantBeforeOrDuringAdapter(t *testing.T) {
	t.Parallel()

	t.Run("revoked before call", func(t *testing.T) {
		t.Parallel()
		request, grants := newDecisionClassifierTestRequest(t)
		if _, err := grants.Revoke(request.GrantID); err != nil {
			t.Fatalf("LocalModelGrantStore.Revoke(%q) error = %v, want nil", request.GrantID, err)
		}
		adapter := &countingDecisionAdapter{body: validClassifiedDecisionBody()}
		classifier := NewDecisionClassifier(grants, adapter)
		if _, err := classifier.Classify(context.Background(), request); !errors.Is(err, ErrDecisionClassifierGrantInactive) {
			t.Errorf("DecisionClassifier.Classify(revoked grant) error = %v, want ErrDecisionClassifierGrantInactive", err)
		}
		if got := adapter.calls.Load(); got != 0 {
			t.Errorf("decision adapter calls after pre-revocation = %d, want 0", got)
		}
	})

	t.Run("revoked during call", func(t *testing.T) {
		t.Parallel()
		request, grants := newDecisionClassifierTestRequest(t)
		adapter := &blockingDecisionAdapter{started: make(chan struct{}), release: make(chan struct{}), body: validClassifiedDecisionBody()}
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(adapter.release) }) }
		t.Cleanup(release)
		classifier := NewDecisionClassifier(grants, adapter)
		type result struct {
			proposal DecisionProposal
			err      error
		}
		resultChannel := make(chan result, 1)
		go func() {
			proposal, err := classifier.Classify(context.Background(), request)
			resultChannel <- result{proposal: proposal, err: err}
		}()
		select {
		case <-adapter.started:
		case <-time.After(2 * time.Second):
			t.Fatal("decision adapter did not start")
		}
		if _, err := grants.Revoke(request.GrantID); err != nil {
			release()
			t.Fatalf("LocalModelGrantStore.Revoke(%q) during inference error = %v, want nil", request.GrantID, err)
		}
		release()
		got := <-resultChannel
		if !errors.Is(got.err, ErrDecisionClassifierGrantInactive) || got.proposal.Status != "" {
			t.Errorf("DecisionClassifier.Classify(after revocation) = proposal %+v, error %v; want no proposal and ErrDecisionClassifierGrantInactive", got.proposal, got.err)
		}
	})
}

func TestDecisionClassifierCancellationPreventsInvocationOrExposure(t *testing.T) {
	t.Parallel()

	t.Run("already cancelled", func(t *testing.T) {
		t.Parallel()
		request, grants := newDecisionClassifierTestRequest(t)
		adapter := &countingDecisionAdapter{body: validClassifiedDecisionBody()}
		classifier := NewDecisionClassifier(grants, adapter)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := classifier.Classify(ctx, request); !errors.Is(err, context.Canceled) {
			t.Errorf("DecisionClassifier.Classify(cancelled context) error = %v, want context.Canceled", err)
		}
		if got := adapter.calls.Load(); got != 0 {
			t.Errorf("decision adapter calls after pre-cancellation = %d, want 0", got)
		}
	})

	t.Run("cancelled in adapter", func(t *testing.T) {
		t.Parallel()
		request, grants := newDecisionClassifierTestRequest(t)
		adapter := &cancellableDecisionAdapter{started: make(chan struct{})}
		classifier := NewDecisionClassifier(grants, adapter)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		type result struct {
			proposal DecisionProposal
			err      error
		}
		resultChannel := make(chan result, 1)
		go func() {
			proposal, err := classifier.Classify(ctx, request)
			resultChannel <- result{proposal: proposal, err: err}
		}()
		select {
		case <-adapter.started:
		case <-time.After(2 * time.Second):
			t.Fatal("decision adapter did not start")
		}
		cancel()
		got := <-resultChannel
		if !errors.Is(got.err, context.Canceled) || got.proposal.Status != "" {
			t.Errorf("DecisionClassifier.Classify(after cancellation) = proposal %+v, error %v; want no proposal and context.Canceled", got.proposal, got.err)
		}
	})
}

func TestDecisionProbabilityValidatorRequiresFiniteNormalizedFixedKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		probabilities []DecisionProbability
		wantValid     bool
	}{
		{name: "exact normalized", probabilities: []DecisionProbability{{ChoiceID: DecisionChoiceA, Probability: 0.7}, {ChoiceID: DecisionChoiceB, Probability: 0.3}}, wantValid: true},
		{name: "reordered keys", probabilities: []DecisionProbability{{ChoiceID: DecisionChoiceB, Probability: 0.3}, {ChoiceID: DecisionChoiceA, Probability: 0.7}}, wantValid: false},
		{name: "normalization tolerance", probabilities: []DecisionProbability{{ChoiceID: DecisionChoiceA, Probability: 0.7}, {ChoiceID: DecisionChoiceB, Probability: 0.3000005}}, wantValid: true},
		{name: "beyond normalization tolerance", probabilities: []DecisionProbability{{ChoiceID: DecisionChoiceA, Probability: 0.7}, {ChoiceID: DecisionChoiceB, Probability: 0.300002}}, wantValid: false},
		{name: "nan", probabilities: []DecisionProbability{{ChoiceID: DecisionChoiceA, Probability: math.NaN()}, {ChoiceID: DecisionChoiceB, Probability: 1}}, wantValid: false},
		{name: "positive infinity", probabilities: []DecisionProbability{{ChoiceID: DecisionChoiceA, Probability: math.Inf(1)}, {ChoiceID: DecisionChoiceB, Probability: 0}}, wantValid: false},
		{name: "negative infinity", probabilities: []DecisionProbability{{ChoiceID: DecisionChoiceA, Probability: math.Inf(-1)}, {ChoiceID: DecisionChoiceB, Probability: 0}}, wantValid: false},
		{name: "unknown key", probabilities: []DecisionProbability{{ChoiceID: "agreement_approval", Probability: 0.7}, {ChoiceID: DecisionChoiceB, Probability: 0.3}}, wantValid: false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			got := validDecisionDistribution(testCase.probabilities, []DecisionChoiceID{DecisionChoiceA, DecisionChoiceB})
			if got != testCase.wantValid {
				t.Errorf("validDecisionDistribution(%+v) = %t, want %t", testCase.probabilities, got, testCase.wantValid)
			}
		})
	}
}

func TestDecisionRequestDigestBindsContextModelPurposeDestinationAndGrant(t *testing.T) {
	t.Parallel()

	request, _ := newDecisionClassifierTestRequest(t)
	baseline, err := decisionClassificationRequestDigest(request)
	if err != nil {
		t.Fatalf("decisionClassificationRequestDigest(base) error = %v, want nil", err)
	}
	tests := []struct {
		name   string
		mutate func(*DecisionClassificationRequest)
	}{
		{name: "task", mutate: func(request *DecisionClassificationRequest) { request.TaskID = "another_task" }},
		{name: "context", mutate: func(request *DecisionClassificationRequest) {
			request.Context = append(request.Context, []byte(" changed")...)
		}},
		{name: "model", mutate: func(request *DecisionClassificationRequest) { request.Model.Name = "synthetic-other-model" }},
		{name: "model digest", mutate: func(request *DecisionClassificationRequest) { request.Model.Digest = strings.Repeat("b", 64) }},
		{name: "context digest", mutate: func(request *DecisionClassificationRequest) { request.ContextSHA256 = strings.Repeat("b", 64) }},
		{name: "context identity", mutate: func(request *DecisionClassificationRequest) { request.ContextID = "synthetic-other-context" }},
		{name: "purpose", mutate: func(request *DecisionClassificationRequest) { request.Purpose = "other-purpose" }},
		{name: "destination", mutate: func(request *DecisionClassificationRequest) { request.Destination = "http://127.0.0.1:11435" }},
		{name: "grant", mutate: func(request *DecisionClassificationRequest) { request.GrantID = "different-grant" }},
		{name: "choice contract", mutate: func(request *DecisionClassificationRequest) { request.Choices[0] = DecisionChoiceB }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			changed := cloneDecisionClassificationRequest(request)
			testCase.mutate(&changed)
			got, err := decisionClassificationRequestDigest(changed)
			if err != nil {
				t.Fatalf("decisionClassificationRequestDigest(%s change) error = %v, want nil", testCase.name, err)
			}
			if got == baseline {
				t.Errorf("decision request digest after %s change = %q, want a different digest than %q", testCase.name, got, baseline)
			}
		})
	}
}

type countingDecisionAdapter struct {
	body  []byte
	calls atomic.Int32
}

func (a *countingDecisionAdapter) ClassifyDecision(ctx context.Context, request DecisionClassificationRequest) ([]byte, error) {
	a.calls.Add(1)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]byte(nil), a.body...), nil
}

type blockingDecisionAdapter struct {
	started chan struct{}
	release chan struct{}
	body    []byte
}

func (a *blockingDecisionAdapter) ClassifyDecision(ctx context.Context, request DecisionClassificationRequest) ([]byte, error) {
	close(a.started)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-a.release:
		return append([]byte(nil), a.body...), nil
	}
}

type cancellableDecisionAdapter struct {
	started chan struct{}
}

func (a *cancellableDecisionAdapter) ClassifyDecision(ctx context.Context, request DecisionClassificationRequest) ([]byte, error) {
	close(a.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func newDecisionClassifierTestRequest(t *testing.T) (DecisionClassificationRequest, *authority.LocalModelGrantStore) {
	t.Helper()
	ctxBytes := []byte(syntheticDecisionContextText)
	contextDigest := sha256.Sum256(ctxBytes)
	contextSHA256 := hex.EncodeToString(contextDigest[:])
	model := Model{Name: syntheticDecisionModelName, Digest: syntheticDecisionModelDigest, SizeBytes: syntheticDecisionModelSizeBytes}
	grants := authority.NewLocalModelGrantStore()
	grant, err := grants.GrantForPurposeAtDestination(
		syntheticDecisionContextID, contextSHA256, model.Name, model.Digest,
		DecisionClassifierPurpose, OllamaBaseURL,
	)
	if err != nil {
		t.Fatalf("LocalModelGrantStore.GrantForPurposeAtDestination(synthetic event) error = %v, want nil", err)
	}
	return DecisionClassificationRequest{
		RequestID: "request-synthetic-choice-001", TaskID: DecisionClassificationTaskID, ContextID: syntheticDecisionContextID,
		ContextSHA256: contextSHA256, Context: ctxBytes, Choices: []DecisionChoiceID{DecisionChoiceA, DecisionChoiceB}, Model: model,
		Purpose: DecisionClassifierPurpose, Destination: OllamaBaseURL, GrantID: grant.ID,
	}, grants
}

func validClassifiedDecisionBody() []byte {
	return []byte(`{"task_id":"agreement_commitment_change_review","state":"classified","choice_id":"choice_a","probabilities":[{"choice_id":"choice_a","probability":0.7},{"choice_id":"choice_b","probability":0.3}]}`)
}
