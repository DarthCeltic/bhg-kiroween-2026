package agents

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

const localAgentStepTestText = "Synthetic proposal for owner review only."

func TestRuntimeLocalAgentStepUsesExactMetadataPacketAndConsumesConsentOnce(t *testing.T) {
	t.Parallel()
	fixture := newLocalAgentStepFixture(t, true)
	preview, grant := fixture.previewAndGrant(t)
	modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)

	proposal, err := fixture.runtime.ProposeLocalAgentStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, preview.PacketSHA256, fixture.model, fixture.grants, modelProvider)
	if err != nil {
		t.Fatalf("Runtime.ProposeLocalAgentStep(exact synthetic grant) error = %v, want nil", err)
	}
	if proposal.Status != "untrusted_proposal" || proposal.Text != localAgentStepTestText || proposal.PacketSHA256 != preview.PacketSHA256 {
		t.Errorf("Runtime.ProposeLocalAgentStep() = %+v, want exact-digest ephemeral untrusted proposal", proposal)
	}
	gotPacket, gotDigest, calls := modelProvider.request()
	if !bytes.Equal(gotPacket, []byte(preview.PacketJSON)) || gotDigest != preview.PacketSHA256 || calls != 1 {
		t.Errorf("AgentStepProposer request = (%q, %q, %d calls), want exact reviewed packet %q, digest %q, one call", gotPacket, gotDigest, calls, preview.PacketJSON, preview.PacketSHA256)
	}
	for _, marker := range []string{"SYNTHETIC-PRIVATE-EXTERNAL-ID", "SYNTHETIC-PRIVATE-SUBJECT", "SYNTHETIC-PRIVATE-BODY"} {
		if strings.Contains(string(gotPacket), marker) {
			t.Errorf("AgentStepProposer packet exposed %q: %s", marker, gotPacket)
		}
	}
	current, err := fixture.runtime.Get(fixture.session.ID)
	if err != nil {
		t.Fatalf("Runtime.Get(%q) after proposal error = %v, want nil", fixture.session.ID, err)
	}
	if current.Step != 0 || current.Result != nil || current.State != StateRunning {
		t.Errorf("Runtime.Get(%q) after proposal = state %q step %d result %#v, want running step 0 with no persisted proposal", fixture.session.ID, current.State, current.Step, current.Result)
	}
	if _, err := fixture.runtime.ProposeLocalAgentStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, preview.PacketSHA256, fixture.model, fixture.grants, modelProvider); !errors.Is(err, ErrInferenceGrantDenied) {
		t.Errorf("Runtime.ProposeLocalAgentStep(replayed grant) error = %v, want ErrInferenceGrantDenied", err)
	}
	if _, _, calls = modelProvider.request(); calls != 1 {
		t.Errorf("AgentStepProposer calls after replay = %d, want 1", calls)
	}
}

func TestRuntimeLocalAgentStepRequiresExplicitToolScopeAndExactGrant(t *testing.T) {
	t.Parallel()
	fixture := newLocalAgentStepFixture(t, false)
	modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)
	if _, err := fixture.runtime.PreviewLocalAgentStep(fixture.session.ID, fixture.session.Grant.ID); !errors.Is(err, ErrInferenceScopeDenied) {
		t.Errorf("Runtime.PreviewLocalAgentStep(without local proposal tool) error = %v, want ErrInferenceScopeDenied", err)
	}
	if _, err := fixture.runtime.ProposeLocalAgentStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, "missing-grant", strings.Repeat("a", 64), fixture.model, fixture.grants, modelProvider); !errors.Is(err, ErrInferenceScopeDenied) {
		t.Errorf("Runtime.ProposeLocalAgentStep(without local proposal tool) error = %v, want ErrInferenceScopeDenied", err)
	}
	if _, _, calls := modelProvider.request(); calls != 0 {
		t.Errorf("AgentStepProposer calls without explicit tool scope = %d, want 0", calls)
	}

	fixture = newLocalAgentStepFixture(t, true)
	preview, grant := fixture.previewAndGrant(t)
	wrongDigest := strings.Repeat("f", 64)
	if _, err := fixture.runtime.ProposeLocalAgentStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, wrongDigest, fixture.model, fixture.grants, modelProvider); !errors.Is(err, ErrInferenceChanged) {
		t.Errorf("Runtime.ProposeLocalAgentStep(wrong reviewed packet digest %q) error = %v, want ErrInferenceChanged (packet %q)", wrongDigest, err, preview.PacketSHA256)
	}
	if _, _, calls := modelProvider.request(); calls != 0 {
		t.Errorf("AgentStepProposer calls for mismatched packet digest = %d, want 0", calls)
	}
}

func TestRuntimeLocalAgentStepDiscardsOutputAfterSessionCancellation(t *testing.T) {
	t.Parallel()
	fixture := newLocalAgentStepFixture(t, true)
	preview, grant := fixture.previewAndGrant(t)
	modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)
	started := make(chan struct{})
	release := make(chan struct{})
	modelProvider.propose = func(context.Context, learning.Model, []byte, string) (string, error) {
		close(started)
		<-release // Intentionally ignore cancellation to test late-output discard.
		return localAgentStepTestText, nil
	}
	result := fixture.startProposal(preview, grant, modelProvider)
	waitLocalAgentStep(t, started, "AgentStepProposer start")
	if _, err := fixture.runtime.Cancel(fixture.session.ID); err != nil {
		t.Fatalf("Runtime.Cancel(%q) during inference error = %v, want nil", fixture.session.ID, err)
	}
	close(release)
	got := waitLocalAgentStepResult(t, result)
	if got.proposal.Text != "" || !errors.Is(got.err, ErrInferenceRevoked) {
		t.Errorf("Runtime.ProposeLocalAgentStep(after session cancellation) = (%q, %v), want empty output and ErrInferenceRevoked", got.proposal.Text, got.err)
	}
}

func TestRuntimeLocalAgentStepDiscardsOutputAfterInferenceGrantRevocation(t *testing.T) {
	t.Parallel()
	fixture := newLocalAgentStepFixture(t, true)
	preview, grant := fixture.previewAndGrant(t)
	modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)
	started := make(chan struct{})
	release := make(chan struct{})
	modelProvider.propose = func(context.Context, learning.Model, []byte, string) (string, error) {
		close(started)
		<-release // Intentionally ignore cancellation to test late-output discard.
		return localAgentStepTestText, nil
	}
	result := fixture.startProposal(preview, grant, modelProvider)
	waitLocalAgentStep(t, started, "AgentStepProposer start")
	if _, err := fixture.runtime.RevokeLocalAgentStepInference(fixture.session.ID, fixture.session.Grant.ID, grant.ID, fixture.grants); err != nil {
		t.Fatalf("Runtime.RevokeLocalAgentStepInference(%q) during inference error = %v, want nil", grant.ID, err)
	}
	close(release)
	got := waitLocalAgentStepResult(t, result)
	if got.proposal.Text != "" || !errors.Is(got.err, ErrInferenceRevoked) {
		t.Errorf("Runtime.ProposeLocalAgentStep(after model-grant revocation) = (%q, %v), want empty output and ErrInferenceRevoked", got.proposal.Text, got.err)
	}
}

func TestRuntimeLocalAgentStepDiscardsOutputAfterSessionScopeRevocation(t *testing.T) {
	t.Parallel()
	fixture := newLocalAgentStepFixture(t, true)
	preview, grant := fixture.previewAndGrant(t)
	modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)
	started := make(chan struct{})
	release := make(chan struct{})
	modelProvider.propose = func(context.Context, learning.Model, []byte, string) (string, error) {
		close(started)
		<-release // Intentionally ignore cancellation to test late-output discard.
		return localAgentStepTestText, nil
	}
	result := fixture.startProposal(preview, grant, modelProvider)
	waitLocalAgentStep(t, started, "AgentStepProposer start")
	if _, err := fixture.runtime.Revoke(fixture.session.ID, fixture.session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Revoke(%q) during inference error = %v, want nil", fixture.session.Grant.ID, err)
	}
	close(release)
	got := waitLocalAgentStepResult(t, result)
	if got.proposal.Text != "" || !errors.Is(got.err, ErrInferenceRevoked) {
		t.Errorf("Runtime.ProposeLocalAgentStep(after session-scope revocation) = (%q, %v), want empty output and ErrInferenceRevoked", got.proposal.Text, got.err)
	}
}

func TestRuntimeLocalAgentStepDiscardsOutputAfterSessionPause(t *testing.T) {
	t.Parallel()
	fixture := newLocalAgentStepFixture(t, true)
	preview, grant := fixture.previewAndGrant(t)
	modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)
	started := make(chan struct{})
	release := make(chan struct{})
	modelProvider.propose = func(context.Context, learning.Model, []byte, string) (string, error) {
		close(started)
		<-release // Intentionally ignore cancellation to test late-output discard.
		return localAgentStepTestText, nil
	}
	result := fixture.startProposal(preview, grant, modelProvider)
	waitLocalAgentStep(t, started, "AgentStepProposer start")
	if _, err := fixture.runtime.Pause(fixture.session.ID, fixture.session.Grant.ID); err != nil {
		t.Fatalf("Runtime.Pause(%q) during inference error = %v, want nil", fixture.session.ID, err)
	}
	close(release)
	got := waitLocalAgentStepResult(t, result)
	if got.proposal.Text != "" || !errors.Is(got.err, ErrInferenceRevoked) {
		t.Errorf("Runtime.ProposeLocalAgentStep(after session pause) = (%q, %v), want empty output and ErrInferenceRevoked", got.proposal.Text, got.err)
	}
}

func TestRuntimeLocalAgentStepDiscardsOutputAfterWakeAndModelChange(t *testing.T) {
	t.Parallel()
	t.Run("wake cancelled", func(t *testing.T) {
		t.Parallel()
		fixture := newLocalAgentStepFixture(t, true)
		preview, grant := fixture.previewAndGrant(t)
		modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)
		started := make(chan struct{})
		release := make(chan struct{})
		modelProvider.propose = func(context.Context, learning.Model, []byte, string) (string, error) {
			close(started)
			<-release
			return localAgentStepTestText, nil
		}
		result := fixture.startProposal(preview, grant, modelProvider)
		waitLocalAgentStep(t, started, "AgentStepProposer start")
		if _, err := fixture.wakes.CancelWakeRequest(fixture.session.WakeID); err != nil {
			t.Fatalf("WakeCoordinator.CancelWakeRequest(%q) during inference error = %v, want nil", fixture.session.WakeID, err)
		}
		close(release)
		got := waitLocalAgentStepResult(t, result)
		if got.proposal.Text != "" || !errors.Is(got.err, ErrWakeNotQueued) {
			t.Errorf("Runtime.ProposeLocalAgentStep(after wake cancellation) = (%q, %v), want empty output and ErrWakeNotQueued", got.proposal.Text, got.err)
		}
	})
	t.Run("model digest changed", func(t *testing.T) {
		t.Parallel()
		fixture := newLocalAgentStepFixture(t, true)
		preview, grant := fixture.previewAndGrant(t)
		modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)
		modelProvider.propose = func(context.Context, learning.Model, []byte, string) (string, error) {
			modelProvider.setDigest(strings.Repeat("b", 64))
			return localAgentStepTestText, nil
		}
		proposal, err := fixture.runtime.ProposeLocalAgentStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, preview.PacketSHA256, fixture.model, fixture.grants, modelProvider)
		if proposal.Text != "" || !errors.Is(err, ErrInferenceChanged) {
			t.Errorf("Runtime.ProposeLocalAgentStep(after model digest change) = (%q, %v), want empty output and ErrInferenceChanged", proposal.Text, err)
		}
		if _, _, calls := modelProvider.request(); calls != 1 {
			t.Errorf("AgentStepProposer calls before model digest revalidation = %d, want 1", calls)
		}
	})
	t.Run("packet metadata changed", func(t *testing.T) {
		t.Parallel()
		fixture := newLocalAgentStepFixture(t, true)
		mutableCatalog := &mutableLocalAgentWakeCatalog{WakeCatalog: fixture.wakes}
		fixture.runtime.wakes = mutableCatalog
		preview, grant := fixture.previewAndGrant(t)
		modelProvider := newFakeAgentStepModel(fixture.model, localAgentStepTestText)
		modelProvider.propose = func(context.Context, learning.Model, []byte, string) (string, error) {
			mutableCatalog.changePayloadDigest()
			return localAgentStepTestText, nil
		}
		proposal, err := fixture.runtime.ProposeLocalAgentStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, preview.PacketSHA256, fixture.model, fixture.grants, modelProvider)
		if proposal.Text != "" || !errors.Is(err, ErrInferenceChanged) {
			t.Errorf("Runtime.ProposeLocalAgentStep(after packet metadata changed) = (%q, %v), want empty output and ErrInferenceChanged", proposal.Text, err)
		}
	})
}

type localAgentStepFixture struct {
	runtime *Runtime
	wakes   *agentcontext.WakeCoordinator
	session Session
	grants  *authority.LocalModelGrantStore
	model   learning.Model
}

func newLocalAgentStepFixture(t *testing.T, includeLocalProposal bool) *localAgentStepFixture {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	receipt, err := wakes.Receive(agentcontext.EventInput{
		Kind:       "email.message.received",
		Source:     "synthetic.email",
		ExternalID: "SYNTHETIC-PRIVATE-EXTERNAL-ID-DO-NOT-EXPOSE",
		Subject:    "SYNTHETIC-PRIVATE-SUBJECT-DO-NOT-EXPOSE",
		Body:       "SYNTHETIC-PRIVATE-BODY-DO-NOT-EXPOSE",
	})
	if err != nil || len(receipt.WakeRequests) == 0 {
		t.Fatalf("WakeCoordinator.Receive(synthetic event) = (%+v, %v), want at least one synthetic wake and nil error", receipt, err)
	}
	tools := []string{ToolWakeStatusRead, ToolEventMetadataRead}
	if includeLocalProposal {
		tools = append(tools, ToolLocalProposal)
	}
	runtime := NewRuntime(wakes, SyntheticAdapter{})
	session, err := runtime.Queue(QueueRequest{
		WakeID:            receipt.WakeRequests[0].ID,
		ContextScope:      []string{ScopeWakeReference, ScopeEventMetadata},
		ToolScope:         tools,
		ConfirmExactScope: true,
	})
	if err != nil {
		t.Fatalf("Runtime.Queue(synthetic local proposal scope) error = %v, want nil", err)
	}
	started, err := runtime.Start(session.ID, session.Grant.ID)
	if err != nil || started.State != StateRunning {
		t.Fatalf("Runtime.Start(%q) = state %q, error %v, want running and nil", session.ID, started.State, err)
	}
	return &localAgentStepFixture{
		runtime: runtime,
		wakes:   wakes,
		session: started,
		grants:  authority.NewLocalModelGrantStore(),
		model: learning.Model{
			Name:      "qwen3:4b",
			Digest:    strings.Repeat("a", 64),
			SizeBytes: 1024,
		},
	}
}

func (fixture *localAgentStepFixture) previewAndGrant(t *testing.T) (LocalAgentStepPreview, authority.LocalModelGrant) {
	t.Helper()
	preview, err := fixture.runtime.PreviewLocalAgentStep(fixture.session.ID, fixture.session.Grant.ID)
	if err != nil {
		t.Fatalf("Runtime.PreviewLocalAgentStep(%q) error = %v, want nil", fixture.session.ID, err)
	}
	grant, err := fixture.grants.GrantForPurposeAtDestination(
		LocalAgentStepGrantSourceID(fixture.session.ID, fixture.session.Grant.ID, preview.Packet.EventID),
		preview.PacketSHA256,
		fixture.model.Name,
		fixture.model.Digest,
		authority.AgentRuntimeProposalPurpose,
		learning.OllamaBaseURL,
	)
	if err != nil {
		t.Fatalf("LocalModelGrantStore.GrantForPurposeAtDestination(exact runtime packet) error = %v, want nil", err)
	}
	return preview, grant
}

func (fixture *localAgentStepFixture) startProposal(preview LocalAgentStepPreview, grant authority.LocalModelGrant, provider *fakeAgentStepModel) <-chan localAgentStepResult {
	result := make(chan localAgentStepResult, 1)
	go func() {
		proposal, err := fixture.runtime.ProposeLocalAgentStep(context.Background(), fixture.session.ID, fixture.session.Grant.ID, grant.ID, preview.PacketSHA256, fixture.model, fixture.grants, provider)
		result <- localAgentStepResult{proposal: proposal, err: err}
	}()
	return result
}

type localAgentStepResult struct {
	proposal LocalAgentStepProposal
	err      error
}

type fakeAgentStepModel struct {
	mu      sync.Mutex
	model   learning.Model
	text    string
	packet  []byte
	digest  string
	calls   int
	propose func(context.Context, learning.Model, []byte, string) (string, error)
}

type mutableLocalAgentWakeCatalog struct {
	WakeCatalog
	mu            sync.Mutex
	changePayload bool
}

func (catalog *mutableLocalAgentWakeCatalog) RuntimeSnapshot() agentcontext.RuntimeSnapshot {
	snapshot := catalog.WakeCatalog.RuntimeSnapshot()
	catalog.mu.Lock()
	changePayload := catalog.changePayload
	catalog.mu.Unlock()
	if changePayload && len(snapshot.EventMetadata) != 0 {
		changed := strings.Repeat("0", 64)
		if snapshot.EventMetadata[0].PayloadHash == changed {
			changed = strings.Repeat("1", 64)
		}
		snapshot.EventMetadata[0].PayloadHash = changed
	}
	return snapshot
}

func (catalog *mutableLocalAgentWakeCatalog) changePayloadDigest() {
	catalog.mu.Lock()
	catalog.changePayload = true
	catalog.mu.Unlock()
}

func newFakeAgentStepModel(model learning.Model, text string) *fakeAgentStepModel {
	return &fakeAgentStepModel{model: model, text: text}
}

func (provider *fakeAgentStepModel) Destination() string {
	return learning.OllamaBaseURL
}

func (provider *fakeAgentStepModel) Scan(ctx context.Context) (learning.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return learning.Catalog{}, err
	}
	provider.mu.Lock()
	model := provider.model
	provider.mu.Unlock()
	return learning.Catalog{
		Runtime:   "ollama-local",
		Available: true,
		ScannedAt: time.Now().UTC(),
		Models:    []learning.Model{model},
	}, nil
}

func (provider *fakeAgentStepModel) ProposeAgentStep(ctx context.Context, model learning.Model, packet []byte, digest string) (string, error) {
	provider.mu.Lock()
	provider.calls++
	provider.packet = append([]byte(nil), packet...)
	provider.digest = digest
	proposal := provider.text
	callback := provider.propose
	provider.mu.Unlock()
	if callback != nil {
		return callback(ctx, model, append([]byte(nil), packet...), digest)
	}
	return proposal, nil
}

func (provider *fakeAgentStepModel) request() ([]byte, string, int) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return append([]byte(nil), provider.packet...), provider.digest, provider.calls
}

func (provider *fakeAgentStepModel) setDigest(digest string) {
	provider.mu.Lock()
	provider.model.Digest = digest
	provider.mu.Unlock()
}

func waitLocalAgentStep(t *testing.T, channel <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-channel:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s did not occur within the bounded test interval", label)
	}
}

func waitLocalAgentStepResult(t *testing.T, channel <-chan localAgentStepResult) localAgentStepResult {
	t.Helper()
	select {
	case result := <-channel:
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("Runtime.ProposeLocalAgentStep did not return within the bounded test interval")
		return localAgentStepResult{}
	}
}
