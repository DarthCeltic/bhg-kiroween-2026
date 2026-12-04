package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const taskContextSyntheticSourceText = "Synthetic task source contains one exact quote for a local review proposal."
const taskContextSyntheticProposal = "Synthetic task proposal remains untrusted and session-bound."

func TestRuntimeTaskContextStepCommitsRedactedReceiptAndRecoversSession(t *testing.T) {
	t.Parallel()
	fixture := newTaskContextStepFixture(t, true)
	proposal, err := fixture.runtime.ProposeTaskContextStep(
		context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID,
		fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket,
	)
	if err != nil {
		t.Fatalf("Runtime.ProposeTaskContextStep(exact synthetic grant) error = %v, want nil", err)
	}
	if proposal.SessionID != fixture.session.ID || proposal.PacketSHA256 != fixture.packet.PayloadSHA256 || proposal.Batch.ModelName != fixture.model.Name || len(proposal.Batch.Candidates) != 1 {
		t.Fatalf("Runtime.ProposeTaskContextStep() = %+v, want one proposal bound to the exact session, packet and model", proposal)
	}
	candidate := proposal.Batch.Candidates[0]
	if candidate.Status != "untrusted_proposal" || candidate.SourceID != TaskContextEgressGrantSourceID(fixture.session.ID) || candidate.SourceSHA256 != fixture.packet.PayloadSHA256 || candidate.ModelDigest != fixture.model.Digest {
		t.Errorf("task-context proposal = %+v, want normalized untrusted provenance", candidate)
	}
	if calls, source, digest := fixture.models.proposalRequest(); calls != 1 || !bytes.Equal(source, []byte(fixture.packet.PayloadJSON)) || digest != fixture.packet.PayloadSHA256 {
		t.Errorf("LocalModelProvider.Propose() = %d calls, source %q digest %q; want one exact approved packet", calls, source, digest)
	}
	grant, active := fixture.grants.Active(fixture.grant.ID)
	if active || grant.Status != "consumed" || grant.ConsumedAt == nil {
		t.Errorf("task-context egress grant after inference = %+v active %v, want consumed exactly once", grant, active)
	}

	session, err := fixture.runtime.Get(fixture.session.ID)
	if err != nil || session.State != StateRunning || session.Step != 1 || session.InFlightStep != 0 || len(session.TaskContextReceipts) != 1 {
		t.Fatalf("Runtime.Get() after proposal = state %q step %d in-flight %d receipts %d error %v; want running checkpoint 1 with one receipt", session.State, session.Step, session.InFlightStep, len(session.TaskContextReceipts), err)
	}
	if session.TaskContextReceipts[0] != proposal.Receipt || session.TaskContextReceipts[0].ScopeSHA256 != taskContextScopeDigest(session) {
		t.Errorf("stored task-context receipt = %+v, returned %+v, want exact redacted scope/packet receipt", session.TaskContextReceipts[0], proposal.Receipt)
	}
	assertTaskContextSecretAbsent(t, session)
	snapshot, err := fixture.repository.LoadAgentSessions(context.Background())
	if err != nil || len(snapshot.Sessions) != 1 {
		t.Fatalf("repository.LoadAgentSessions() = %d sessions, error %v; want one durable session", len(snapshot.Sessions), err)
	}
	assertTaskContextSecretAbsent(t, snapshot.Sessions[0])

	recovered, err := NewPersistentRuntime(context.Background(), fixture.wakes, SyntheticAdapter{}, fixture.repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime() after task-context checkpoint error = %v, want nil", err)
	}
	reopened, err := recovered.Get(fixture.session.ID)
	if err != nil || reopened.State != StatePaused || reopened.Grant.State != GrantRevoked || len(reopened.TaskContextReceipts) != 1 {
		t.Fatalf("recovered task session = state %q grant %q receipts %d error %v; want paused, revoked, and receipt retained", reopened.State, reopened.Grant.State, len(reopened.TaskContextReceipts), err)
	}
	reauthorized, err := recovered.Reauthorize(reopened.ID, true)
	if err != nil {
		t.Fatalf("Runtime.Reauthorize(%q) error = %v, want nil", reopened.ID, err)
	}
	resumed, err := recovered.Resume(reopened.ID, reauthorized.Grant.ID)
	if err != nil || resumed.State != StateRunning || len(resumed.TaskContextReceipts) != 1 {
		t.Fatalf("Runtime.Resume() after reauthorization = state %q receipts %d error %v; want running with redacted receipt", resumed.State, len(resumed.TaskContextReceipts), err)
	}
	if _, err := recovered.ProposeTaskContextStep(context.Background(), resumed.ID, resumed.Grant.ID, fixture.grant.ID, fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket); !errors.Is(err, ErrInferenceGrantDenied) {
		t.Errorf("Runtime.ProposeTaskContextStep(replayed consumed grant after resume) error = %v, want ErrInferenceGrantDenied", err)
	}
	if calls, _, _ := fixture.models.proposalRequest(); calls != 1 {
		t.Errorf("LocalModelProvider.Propose calls after recovered grant replay = %d, want 1", calls)
	}

	// A fresh preview and consent can continue the same recovered session. The
	// consumed grant is not revived across restart and cannot authorize step 2.
	fixture.grants = authority.NewLocalModelGrantStoreWithClock(func() time.Time { return fixture.clock })
	fixture.grant = fixture.newGrantFor(t, fixture.model)
	secondProposal, err := recovered.ProposeTaskContextStep(
		context.Background(), resumed.ID, resumed.Grant.ID, fixture.grant.ID,
		fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket,
	)
	if err != nil || secondProposal.Receipt.Step != 2 {
		t.Fatalf("Runtime.ProposeTaskContextStep(fresh consent after resume) = receipt step %d, error %v; want step 2 and no error", secondProposal.Receipt.Step, err)
	}
	completed, err := recovered.Get(resumed.ID)
	if err != nil || completed.State != StateCompleted || completed.Step != 2 || len(completed.TaskContextReceipts) != 2 || completed.Result == nil || completed.Result.Status != taskContextReviewOnlyStatus {
		t.Errorf("Runtime.Get() after resumed task-context proposal = state %q step %d receipts %d result %+v error %v; want review-only completion with two redacted receipts", completed.State, completed.Step, len(completed.TaskContextReceipts), completed.Result, err)
	}
	assertTaskContextSecretAbsent(t, completed)
}

func TestRuntimeTaskContextReceiptRejectsScopeDriftOnRecovery(t *testing.T) {
	t.Parallel()
	fixture := newTaskContextStepFixture(t, true)
	if _, err := fixture.runtime.ProposeTaskContextStep(
		context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID,
		fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket,
	); err != nil {
		t.Fatalf("Runtime.ProposeTaskContextStep(exact synthetic grant) error = %v, want nil", err)
	}

	fixture.repository.mu.Lock()
	session := fixture.repository.snapshot.Sessions[0]
	session.ContextScope = []string{ScopeWakeReference}
	session.ToolScope = []string{ToolWakeStatusRead}
	session.Grant.ContextScope = append([]string(nil), session.ContextScope...)
	session.Grant.ToolScope = append([]string(nil), session.ToolScope...)
	fixture.repository.snapshot.Sessions[0] = session
	fixture.repository.mu.Unlock()

	if _, err := NewPersistentRuntime(context.Background(), fixture.wakes, SyntheticAdapter{}, fixture.repository); err == nil {
		t.Fatal("NewPersistentRuntime(scope drift after task-context receipt) error = nil, want fail-closed rejection")
	}
}

func TestRuntimeTaskContextStepFailsClosedBeforeInference(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name            string
		omitSourceScope bool
		configure       func(*testing.T, *taskContextStepFixture)
		wantError       error
	}{
		{
			name:      "packet mismatch",
			wantError: ErrInferenceChanged,
		},
		{
			name:            "scope omitted",
			omitSourceScope: true,
			wantError:       ErrInferenceScopeDenied,
		},
		{
			name: "model digest does not match consent",
			configure: func(t *testing.T, fixture *taskContextStepFixture) {
				wrongModel := fixture.model
				wrongModel.Digest = strings.Repeat("b", 64)
				fixture.grant = fixture.newGrantFor(t, wrongModel)
			},
			wantError: ErrInferenceGrantDenied,
		},
		{
			name: "revoked grant",
			configure: func(t *testing.T, fixture *taskContextStepFixture) {
				if _, err := fixture.grants.Revoke(fixture.grant.ID); err != nil {
					t.Fatalf("LocalModelGrantStore.Revoke() error = %v, want nil", err)
				}
			},
			wantError: ErrInferenceGrantDenied,
		},
		{
			name: "expired grant",
			configure: func(_ *testing.T, fixture *taskContextStepFixture) {
				fixture.setNow(fixture.grant.ExpiresAt)
			},
			wantError: ErrInferenceGrantDenied,
		},
	} {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			fixture := newTaskContextStepFixture(t, !testCase.omitSourceScope)
			if testCase.configure != nil {
				testCase.configure(t, fixture)
			}
			calls := 0
			resolver := func(context.Context, string) (agentcontext.ContextPacket, error) {
				calls++
				return cloneTaskContextPacket(fixture.packet), nil
			}
			expectedDigest := fixture.packet.PayloadSHA256
			if testCase.name == "packet mismatch" {
				expectedDigest = strings.Repeat("c", 64)
			}
			_, err := fixture.runtime.ProposeTaskContextStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID, expectedDigest, fixture.model, fixture.grants, fixture.models, resolver)
			if !errors.Is(err, testCase.wantError) {
				t.Errorf("Runtime.ProposeTaskContextStep(%s) error = %v, want %v", testCase.name, err, testCase.wantError)
			}
			if providerCalls, _, _ := fixture.models.proposalRequest(); providerCalls != 0 {
				t.Errorf("LocalModelProvider.Propose calls for %s = %d, want 0", testCase.name, providerCalls)
			}
			session, getErr := fixture.runtime.Get(fixture.session.ID)
			if getErr != nil || session.InFlightStep != 0 || len(session.TaskContextReceipts) != 0 {
				t.Errorf("runtime state after %s = in-flight %d receipts %d error %v, want no reserved step or receipt", testCase.name, session.InFlightStep, len(session.TaskContextReceipts), getErr)
			}
			if testCase.omitSourceScope && calls != 0 {
				t.Errorf("packet resolver calls without source-content scope = %d, want 0", calls)
			}
			if testCase.name == "expired grant" {
				grant, active := fixture.grants.Active(fixture.grant.ID)
				if active || grant.Status != "expired" {
					t.Errorf("expired local model grant = status %q active %v, want expired and inactive", grant.Status, active)
				}
			}
		})
	}
}

func TestRuntimeTaskContextStepDiscardsStalePacketAndModelChanges(t *testing.T) {
	t.Parallel()
	t.Run("scope changed after inference", func(t *testing.T) {
		t.Parallel()
		fixture := newTaskContextStepFixture(t, true)
		var scopeUpdateErr error
		fixture.models.propose = func(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
			fixture.runtime.mu.Lock()
			defer fixture.runtime.mu.Unlock()
			session := cloneSession(fixture.runtime.sessions[fixture.session.ID])
			session.ContextScope = []string{ScopeWakeReference}
			session.ToolScope = []string{ToolWakeStatusRead}
			session.Grant.ContextScope = append([]string(nil), session.ContextScope...)
			session.Grant.ToolScope = append([]string(nil), session.ToolScope...)
			scopeUpdateErr = fixture.runtime.saveSessionLocked(&session)
			if scopeUpdateErr == nil {
				fixture.runtime.sessions[session.ID] = cloneSession(session)
			}
			return fixture.models.batchFor(fixture.packet, fixture.model), nil
		}
		proposal, err := fixture.runtime.ProposeTaskContextStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID, fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket)
		if scopeUpdateErr != nil {
			t.Fatalf("AgentSessionRepository.SaveAgentSession(scope change during inference) error = %v, want nil", scopeUpdateErr)
		}
		if proposal.SessionID != "" || !errors.Is(err, ErrInferenceRevoked) {
			t.Errorf("Runtime.ProposeTaskContextStep(after scope drift) = (%+v, %v), want discarded output and ErrInferenceRevoked", proposal, err)
		}
		assertNoTaskContextReceipt(t, fixture.runtime, fixture.session.ID)
	})
	t.Run("packet changed after inference", func(t *testing.T) {
		t.Parallel()
		fixture := newTaskContextStepFixture(t, true)
		changed := compileTaskContextPacket(t, "Synthetic task source changed during inference; the prior quote is stale.")
		var mu sync.Mutex
		calls := 0
		resolver := func(context.Context, string) (agentcontext.ContextPacket, error) {
			mu.Lock()
			defer mu.Unlock()
			calls++
			if calls >= 4 {
				return cloneTaskContextPacket(changed), nil
			}
			return cloneTaskContextPacket(fixture.packet), nil
		}
		_, err := fixture.runtime.ProposeTaskContextStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID, fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, resolver)
		if !errors.Is(err, ErrInferenceChanged) {
			t.Errorf("Runtime.ProposeTaskContextStep(after packet drift) error = %v, want ErrInferenceChanged", err)
		}
		if callsCount, _, _ := fixture.models.proposalRequest(); callsCount != 1 {
			t.Errorf("LocalModelProvider.Propose calls before stale packet rejection = %d, want 1", callsCount)
		}
		assertNoTaskContextReceipt(t, fixture.runtime, fixture.session.ID)
	})
	t.Run("model digest changed after inference", func(t *testing.T) {
		t.Parallel()
		fixture := newTaskContextStepFixture(t, true)
		fixture.models.propose = func(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
			fixture.models.setModelDigest(strings.Repeat("b", 64))
			return fixture.models.batchFor(fixture.packet, fixture.model), nil
		}
		_, err := fixture.runtime.ProposeTaskContextStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID, fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket)
		if !errors.Is(err, ErrInferenceChanged) {
			t.Errorf("Runtime.ProposeTaskContextStep(after model digest drift) error = %v, want ErrInferenceChanged", err)
		}
		assertNoTaskContextReceipt(t, fixture.runtime, fixture.session.ID)
	})
}

func TestRuntimeTaskContextStepRejectsMisboundModelOutputWithoutReceipt(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		mutate func(*learning.Proposal)
	}{
		{name: "source ID", mutate: func(candidate *learning.Proposal) { candidate.SourceID = "task-context:other-session" }},
		{name: "source digest", mutate: func(candidate *learning.Proposal) { candidate.SourceSHA256 = strings.Repeat("b", 64) }},
		{name: "model name", mutate: func(candidate *learning.Proposal) { candidate.ModelName = "other-local-model" }},
		{name: "model digest", mutate: func(candidate *learning.Proposal) { candidate.ModelDigest = strings.Repeat("b", 64) }},
		{name: "authority status", mutate: func(candidate *learning.Proposal) { candidate.Status = "accepted" }},
		{name: "missing binding", mutate: func(candidate *learning.Proposal) {
			candidate.SourceID = ""
			candidate.SourceSHA256 = ""
			candidate.ModelName = ""
			candidate.ModelDigest = ""
			candidate.Status = ""
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newTaskContextStepFixture(t, true)
			batch := fixture.models.batchFor(fixture.packet, fixture.model)
			candidate := &batch.Candidates[0]
			candidate.SourceID = TaskContextEgressGrantSourceID(fixture.session.ID)
			candidate.SourceSHA256 = fixture.packet.PayloadSHA256
			candidate.ModelName = fixture.model.Name
			candidate.ModelDigest = fixture.model.Digest
			candidate.Status = "untrusted_proposal"
			testCase.mutate(candidate)
			fixture.models.batch = batch

			proposal, err := fixture.runtime.ProposeTaskContextStep(
				context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID,
				fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket,
			)
			if !errors.Is(err, ErrInferenceOutputInvalid) || proposal.SessionID != "" {
				t.Fatalf("task-context proposal with %s mismatch = %+v, %v; want no result and ErrInferenceOutputInvalid", testCase.name, proposal, err)
			}
			assertNoTaskContextReceipt(t, fixture.runtime, fixture.session.ID)
			if grant, active := fixture.grants.Active(fixture.grant.ID); active || grant.Status != "consumed" {
				t.Errorf("egress grant after rejected model output = %+v active %t; want consumed once", grant, active)
			}
			if _, err := fixture.runtime.ProposeTaskContextStep(
				context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID,
				fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket,
			); !errors.Is(err, ErrInferenceGrantDenied) {
				t.Errorf("replayed egress grant after rejected output = %v; want ErrInferenceGrantDenied", err)
			}
			if calls, _, _ := fixture.models.proposalRequest(); calls != 1 {
				t.Errorf("local proposal calls after rejected output and retry = %d, want one", calls)
			}
		})
	}
}

func TestRuntimeTaskContextStepRevocationAndPauseDiscardInFlightOutput(t *testing.T) {
	t.Parallel()
	t.Run("egress grant revoked", func(t *testing.T) {
		t.Parallel()
		fixture := newTaskContextStepFixture(t, true)
		started := make(chan struct{})
		release := make(chan struct{})
		fixture.models.propose = func(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
			close(started)
			<-release
			return fixture.models.batchFor(fixture.packet, fixture.model), nil
		}
		result := fixture.startTaskContextStep()
		waitTaskContextSignal(t, started, "task-context inference start")
		if _, err := fixture.runtime.RevokeTaskContextInference(fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID, fixture.grants); err != nil {
			t.Fatalf("Runtime.RevokeTaskContextInference() error = %v, want nil", err)
		}
		close(release)
		got := waitTaskContextResult(t, result)
		if got.proposal.SessionID != "" || !errors.Is(got.err, ErrInferenceRevoked) {
			t.Errorf("Runtime.ProposeTaskContextStep(after egress revoke) = (%+v, %v), want discarded result and ErrInferenceRevoked", got.proposal, got.err)
		}
		assertNoTaskContextReceipt(t, fixture.runtime, fixture.session.ID)
	})
	t.Run("session paused and resumed", func(t *testing.T) {
		t.Parallel()
		fixture := newTaskContextStepFixture(t, true)
		started := make(chan struct{})
		release := make(chan struct{})
		fixture.models.propose = func(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
			close(started)
			<-release
			return fixture.models.batchFor(fixture.packet, fixture.model), nil
		}
		result := fixture.startTaskContextStep()
		waitTaskContextSignal(t, started, "task-context inference start")
		paused, err := fixture.runtime.Pause(fixture.session.ID, fixture.session.Grant.ID)
		if err != nil || paused.State != StatePaused {
			t.Fatalf("Runtime.Pause() = state %q error %v, want paused", paused.State, err)
		}
		close(release)
		got := waitTaskContextResult(t, result)
		if got.proposal.SessionID != "" || !errors.Is(got.err, ErrInferenceRevoked) {
			t.Errorf("Runtime.ProposeTaskContextStep(after pause) = (%+v, %v), want discarded result and ErrInferenceRevoked", got.proposal, got.err)
		}
		resumed, err := fixture.runtime.Resume(fixture.session.ID, fixture.session.Grant.ID)
		if err != nil || resumed.State != StateRunning {
			t.Fatalf("Runtime.Resume() = state %q error %v, want running", resumed.State, err)
		}
		if _, err := fixture.runtime.ProposeTaskContextStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID, fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket); !errors.Is(err, ErrInferenceGrantDenied) {
			t.Errorf("Runtime.ProposeTaskContextStep(replay after pause/resume) error = %v, want consumed grant denial", err)
		}
		if calls, _, _ := fixture.models.proposalRequest(); calls != 1 {
			t.Errorf("provider calls after pause/resume replay = %d, want 1", calls)
		}
		assertNoTaskContextReceipt(t, fixture.runtime, fixture.session.ID)
	})
}

type taskContextStepFixture struct {
	runtime    *Runtime
	wakes      *agentcontext.WakeCoordinator
	repository *snapshotAgentSessionRepository
	session    Session
	packet     agentcontext.ContextPacket
	grant      authority.LocalModelGrant
	grants     *authority.LocalModelGrantStore
	models     *fakeTaskContextModels
	model      learning.Model
	clock      time.Time
}

func newTaskContextStepFixture(t *testing.T, includeSourceScope bool) *taskContextStepFixture {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind: "email.message.received", Source: "synthetic.email", ExternalID: "synthetic-task-context-event",
		Subject: "Synthetic task wake", Body: "Synthetic wake content remains separate from the selected task packet.",
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) = (%+v, %v), want one queued wake and no error", receipt, err)
	}
	storeID := "pp-" + strings.Repeat("a", 32)
	repository := &snapshotAgentSessionRepository{snapshot: AgentSessionSnapshot{StoreID: storeID, Revision: 1}}
	runtime, err := NewPersistentRuntime(context.Background(), wakes, SyntheticAdapter{}, repository)
	if err != nil {
		t.Fatalf("NewPersistentRuntime(empty synthetic repository) error = %v, want nil", err)
	}
	contextScope := []string{ScopeWakeReference}
	toolScope := []string{ToolWakeStatusRead}
	if includeSourceScope {
		contextScope = append(contextScope, ScopeSourceContent)
		toolScope = append(toolScope, ToolSourceContentRead)
	}
	session, err := runtime.Queue(QueueRequest{
		WakeID: receipt.WakeRequests[0].ID, ContextScope: contextScope, ToolScope: toolScope, ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("Runtime.Queue(synthetic task scope) error = %v, want nil", err)
	}
	session, err = runtime.Start(session.ID, session.Grant.ID)
	if err != nil {
		t.Fatalf("Runtime.Start(%q) error = %v, want nil", session.ID, err)
	}
	packet := compileTaskContextPacket(t, taskContextSyntheticSourceText)
	clock := time.Now().UTC()
	model := learning.Model{Name: "qwen3:4b", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	models := &fakeTaskContextModels{model: model, destination: learning.OllamaBaseURL, sourceID: TaskContextEgressGrantSourceID(session.ID)}
	fixture := &taskContextStepFixture{
		runtime: runtime, wakes: wakes, repository: repository, session: session, packet: packet,
		models: models, model: model, clock: clock,
	}
	fixture.grants = authority.NewLocalModelGrantStoreWithClock(func() time.Time { return fixture.clock })
	fixture.grant = fixture.newGrantFor(t, model)
	models.batch = models.batchFor(packet, model)
	return fixture
}

func (fixture *taskContextStepFixture) newGrantFor(t *testing.T, model learning.Model) authority.LocalModelGrant {
	t.Helper()
	grant, err := fixture.grants.GrantForPurposeAtDestination(
		TaskContextEgressGrantSourceID(fixture.session.ID), fixture.packet.PayloadSHA256,
		model.Name, model.Digest, authority.TaskContextEgressPurpose, learning.OllamaBaseURL,
	)
	if err != nil {
		t.Fatalf("LocalModelGrantStore.GrantForPurposeAtDestination() error = %v, want nil", err)
	}
	return grant
}

func (fixture *taskContextStepFixture) setNow(now time.Time) {
	fixture.clock = now
}

func (fixture *taskContextStepFixture) resolvePacket(context.Context, string) (agentcontext.ContextPacket, error) {
	return cloneTaskContextPacket(fixture.packet), nil
}

func (fixture *taskContextStepFixture) startTaskContextStep() <-chan taskContextStepResult {
	result := make(chan taskContextStepResult, 1)
	go func() {
		proposal, err := fixture.runtime.ProposeTaskContextStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, fixture.grant.ID, fixture.packet.PayloadSHA256, fixture.model, fixture.grants, fixture.models, fixture.resolvePacket)
		result <- taskContextStepResult{proposal: proposal, err: err}
	}()
	return result
}

type taskContextStepResult struct {
	proposal TaskContextStepProposal
	err      error
}

type fakeTaskContextModels struct {
	mu             sync.Mutex
	model          learning.Model
	destination    string
	sourceID       string
	batch          learning.ProposalBatch
	propose        func(context.Context, learning.ProposalInput) (learning.ProposalBatch, error)
	proposalCalls  int
	proposalSource []byte
	proposalDigest string
}

func (models *fakeTaskContextModels) Destination() string {
	models.mu.Lock()
	defer models.mu.Unlock()
	return models.destination
}

func (models *fakeTaskContextModels) Scan(ctx context.Context) (learning.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return learning.Catalog{}, err
	}
	models.mu.Lock()
	model := models.model
	models.mu.Unlock()
	return learning.Catalog{Runtime: "ollama-local", Available: true, ScannedAt: time.Now().UTC(), Models: []learning.Model{model}}, nil
}

func (models *fakeTaskContextModels) Propose(ctx context.Context, input learning.ProposalInput) (learning.ProposalBatch, error) {
	models.mu.Lock()
	models.proposalCalls++
	models.proposalSource = append([]byte(nil), input.Source...)
	models.proposalDigest = input.SourceSHA256
	callback := models.propose
	batch := models.batch
	models.mu.Unlock()
	if callback != nil {
		return callback(ctx, input)
	}
	return batch, nil
}

func (models *fakeTaskContextModels) batchFor(packet agentcontext.ContextPacket, model learning.Model) learning.ProposalBatch {
	needle := "exact quote for a local review proposal"
	start := bytes.Index([]byte(packet.PayloadJSON), []byte(needle))
	if start < 0 {
		return learning.ProposalBatch{ModelName: model.Name}
	}
	return learning.ProposalBatch{ModelName: model.Name, Candidates: []learning.Proposal{{
		Predicate: "review status", Value: "synthetic proposal", Quote: needle,
		StartByte: start, EndByte: start + len(needle),
		SourceID: models.sourceID, SourceSHA256: packet.PayloadSHA256,
		ModelName: model.Name, ModelDigest: model.Digest, Status: "untrusted_proposal",
	}}}
}

func (models *fakeTaskContextModels) proposalRequest() (int, []byte, string) {
	models.mu.Lock()
	defer models.mu.Unlock()
	return models.proposalCalls, append([]byte(nil), models.proposalSource...), models.proposalDigest
}

func (models *fakeTaskContextModels) setModelDigest(digest string) {
	models.mu.Lock()
	models.model.Digest = digest
	models.mu.Unlock()
}

func compileTaskContextPacket(t *testing.T, sourceText string) agentcontext.ContextPacket {
	t.Helper()
	digest := sha256.Sum256([]byte(sourceText))
	reference := agentcontext.ContextSourceReference{
		ID: "source-synthetic-task", Filename: "synthetic-task.txt", ContentType: "text/plain",
		ByteLength: len(sourceText), SHA256: hex.EncodeToString(digest[:]),
	}
	packet, err := agentcontext.CompileContextPacket(agentcontext.ContextPacketInput{
		Purpose: taskContextPacketPurpose, Available: []agentcontext.ContextSourceReference{reference},
		SelectedIDs: []string{reference.ID}, Selected: []agentcontext.ContextSourceSnapshot{{
			ContextSourceReference: reference, Text: sourceText,
		}},
	})
	if err != nil {
		t.Fatalf("context.CompileContextPacket(synthetic task source) error = %v, want nil", err)
	}
	return packet
}

func cloneTaskContextPacket(packet agentcontext.ContextPacket) agentcontext.ContextPacket {
	packet.IncludedSourceIDs = append([]string(nil), packet.IncludedSourceIDs...)
	packet.IncludedAssertionIDs = append([]string(nil), packet.IncludedAssertionIDs...)
	packet.ExcludedSources = append([]agentcontext.ContextPacketExclusion(nil), packet.ExcludedSources...)
	return packet
}

func assertTaskContextSecretAbsent(t *testing.T, value any) {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(task-context state) error = %v, want nil", err)
	}
	for _, secret := range []string{taskContextSyntheticSourceText, "synthetic proposal", "exact quote for a local review proposal"} {
		if bytes.Contains(encoded, []byte(secret)) {
			t.Errorf("persisted task-context state exposed %q: %s", secret, encoded)
		}
	}
}

func assertNoTaskContextReceipt(t *testing.T, runtime *Runtime, sessionID string) {
	t.Helper()
	session, err := runtime.Get(sessionID)
	if err != nil || session.InFlightStep != 0 || len(session.TaskContextReceipts) != 0 {
		t.Errorf("task runtime after rejected proposal = in-flight %d receipts %d error %v; want no receipt", session.InFlightStep, len(session.TaskContextReceipts), err)
	}
}

func waitTaskContextSignal(t *testing.T, signal <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s did not occur within the bounded test interval", label)
	}
}

func waitTaskContextResult(t *testing.T, result <-chan taskContextStepResult) taskContextStepResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.ProposeTaskContextStep did not return within the bounded interval")
		return taskContextStepResult{}
	}
}
