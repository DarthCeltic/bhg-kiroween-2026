package modelqual

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type controlledResidencyFake struct {
	resident   bool
	failProbe  bool
	unloadErr  error
	unloadCall int
}

func (r *controlledResidencyFake) ModelResident(context.Context, learning.Model) (bool, error) {
	if r.failProbe {
		return false, errors.New("synthetic residency probe failure")
	}
	return r.resident, nil
}

func (r *controlledResidencyFake) UnloadModel(context.Context, learning.Model) error {
	r.unloadCall++
	if r.unloadErr != nil {
		return r.unloadErr
	}
	r.resident = false
	return nil
}

type controlledProviderFake struct {
	residency *controlledResidencyFake
	calls     int
}

func (p *controlledProviderFake) Scan(context.Context) (learning.Catalog, error) {
	return learning.Catalog{}, nil
}

func (p *controlledProviderFake) Propose(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
	p.calls++
	p.residency.resident = true
	return learning.ProposalBatch{Candidates: []learning.Proposal{}}, nil
}

func controlledFixtureDataset() Dataset {
	return Dataset{
		Version:        "controlled-test-v1",
		Classification: "synthetic_only",
		Cases: []EvaluationCase{
			{ID: "rate-and-scope", Source: "Synthetic test rate: USD 10 per hour."},
			{ID: "negated-rate-abstention", Source: "Synthetic test says no rate is agreed."},
			{ID: "two-rates-with-change-date", Source: "Synthetic test old USD 10; current USD 11."},
		},
	}
}

func TestRunControlledModelLabelsPairedColdAndWarmSamples(t *testing.T) {
	residency := &controlledResidencyFake{resident: true}
	provider := &controlledProviderFake{residency: residency}
	var progressSteps []int
	report := RunControlledModel(
		context.Background(),
		provider,
		residency,
		learning.Model{Name: "qwen3:test", Digest: strings.Repeat("a", 64), SizeBytes: 1024},
		controlledFixtureDataset(),
		1,
		3,
		func(_ string, step, _ int) { progressSteps = append(progressSteps, step) },
	)
	if report.Protocol != EvaluationProtocol || report.ColdStartCycles != 3 || len(report.ColdStartCaseIDs) != 3 {
		t.Fatalf("controlled protocol metadata = %+v", report)
	}
	if report.Summary.Runs != 9 || report.Summary.Passed != 9 || report.Summary.Errors != 0 || provider.calls != 9 || residency.unloadCall != 3 {
		t.Fatalf("controlled protocol totals = %+v, calls=%d unloads=%d", report.Summary, provider.calls, residency.unloadCall)
	}
	for index, result := range report.Cases {
		if result.Status != "passed" {
			t.Fatalf("controlled case %d failed: %+v", index, result)
		}
		if index < 6 {
			wantPhase := PhaseColdStart
			wantBefore := ResidencyAbsentVerified
			if index%2 == 1 {
				wantPhase = PhaseWarmPair
				wantBefore = ResidencyResidentVerified
			}
			if result.Phase != wantPhase || result.ResidencyBefore != wantBefore || result.ResidencyAfter != ResidencyResidentVerified {
				t.Fatalf("paired sample %d labels = phase %q, before %q, after %q", index, result.Phase, result.ResidencyBefore, result.ResidencyAfter)
			}
		} else if result.Phase != PhaseWarmSuite || result.ResidencyBefore != ResidencyResidentVerified || result.ResidencyAfter != ResidencyResidentVerified {
			t.Fatalf("warm-suite sample %d labels = %+v", index, result)
		}
	}
	if len(progressSteps) != 9 || progressSteps[len(progressSteps)-1] != 9 {
		t.Fatalf("progress steps = %v, want 1..9", progressSteps)
	}
}

func TestRunControlledModelFailsClosedWithoutResidencyProof(t *testing.T) {
	residency := &controlledResidencyFake{resident: true, failProbe: true}
	provider := &controlledProviderFake{residency: residency}
	report := RunControlledModel(
		context.Background(),
		provider,
		residency,
		learning.Model{Name: "qwen3:test", Digest: strings.Repeat("a", 64), SizeBytes: 1024},
		controlledFixtureDataset(),
		1,
		3,
		nil,
	)
	if provider.calls != 0 || report.Summary.Runs != 9 || report.Summary.Errors != 9 {
		t.Fatalf("unverified residency sent prompts or was not fully recorded: calls=%d summary=%+v", provider.calls, report.Summary)
	}
	for index, result := range report.Cases {
		if result.Status != "error" || result.ResidencyBefore != ResidencyUnverified {
			t.Fatalf("unverified case %d = %+v", index, result)
		}
	}
}
