package agents

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

func TestRuntimeLocalAgentStepRechecksBindingAfterModelScanBeforeDispatch(t *testing.T) {
	for _, testCase := range []struct {
		name           string
		changeMetadata bool
		wantErr        error
	}{
		{name: "wake cancelled", wantErr: ErrWakeNotQueued},
		{name: "event metadata changed", changeMetadata: true, wantErr: ErrInferenceChanged},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newLocalAgentStepFixture(t, true)
			var changeBinding func()
			if testCase.changeMetadata {
				catalog := &mutableLocalAgentWakeCatalog{WakeCatalog: fixture.wakes}
				fixture.runtime.wakes = catalog
				changeBinding = catalog.changePayloadDigest
			} else {
				changeBinding = func() {
					if _, err := fixture.wakes.CancelWakeRequest(fixture.session.WakeID); err != nil {
						t.Fatalf("cancel wake during synthetic model scan: %v", err)
					}
				}
			}
			preview, grant := fixture.previewAndGrant(t)
			provider := &blockingScanAgentStepModel{
				fakeAgentStepModel: newFakeAgentStepModel(fixture.model, localAgentStepTestText),
				observed:           make(chan struct{}),
				release:            make(chan struct{}),
			}
			var releaseOnce sync.Once
			releaseScan := func() { releaseOnce.Do(func() { close(provider.release) }) }
			t.Cleanup(releaseScan)
			result := make(chan localAgentStepResult, 1)
			go func() {
				proposal, err := fixture.runtime.ProposeLocalAgentStep(
					context.Background(), fixture.session.ID, fixture.session.Grant.ID,
					grant.ID, preview.PacketSHA256, fixture.model, fixture.grants, provider,
				)
				result <- localAgentStepResult{proposal: proposal, err: err}
			}()
			waitLocalAgentStep(t, provider.observed, "synthetic model scan")
			changeBinding()
			releaseScan()
			got := waitLocalAgentStepResult(t, result)
			if got.proposal.Text != "" || !errors.Is(got.err, testCase.wantErr) {
				t.Errorf("proposal after binding change during model scan = (%q, %v); want empty output and %v", got.proposal.Text, got.err, testCase.wantErr)
			}
			if _, _, calls := provider.request(); calls != 0 {
				t.Errorf("synthetic model dispatches after binding change = %d; want zero", calls)
			}
			if current, active := fixture.grants.Active(grant.ID); !active || current.ConsumedAt != nil {
				t.Errorf("inference consent after pre-dispatch binding change = %+v, active %t; want unconsumed", current, active)
			}
			if _, err := fixture.runtime.ProposeLocalAgentStep(
				context.Background(), fixture.session.ID, fixture.session.Grant.ID,
				grant.ID, preview.PacketSHA256, fixture.model, fixture.grants, provider,
			); !errors.Is(err, testCase.wantErr) {
				t.Errorf("proposal retry after binding change = %v; want %v", err, testCase.wantErr)
			}
			if _, _, calls := provider.request(); calls != 0 {
				t.Errorf("synthetic model dispatches after retry = %d; want zero", calls)
			}
		})
	}
}

type blockingScanAgentStepModel struct {
	*fakeAgentStepModel
	observed chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (model *blockingScanAgentStepModel) Scan(ctx context.Context) (learning.Catalog, error) {
	model.once.Do(func() {
		close(model.observed)
		<-model.release
	})
	return model.fakeAgentStepModel.Scan(ctx)
}
