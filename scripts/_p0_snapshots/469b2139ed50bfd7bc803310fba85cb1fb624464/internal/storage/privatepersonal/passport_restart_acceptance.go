package privatepersonal

import (
	"context"
	"errors"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

var errPassportRestartAcceptanceFixture = errors.New("synthetic Passport restart acceptance fixture is invalid or outside its fixed scope")

// SyntheticPassportRestartAcceptanceRepository exposes one fixed, synthetic
// Passport item through the ordinary packaged owner workflow while real-data
// storage remains unqualified. It is not a general product vault adapter.
type SyntheticPassportRestartAcceptanceRepository struct {
	base agentcontext.ContinuityRepository
}

var _ agentcontext.ContinuityRepository = (*SyntheticPassportRestartAcceptanceRepository)(nil)

func NewSyntheticPassportRestartAcceptanceRepository(base agentcontext.ContinuityRepository) (*SyntheticPassportRestartAcceptanceRepository, error) {
	if base == nil {
		return nil, agentcontext.ErrContinuityRepositoryUnavailable
	}
	return &SyntheticPassportRestartAcceptanceRepository{base: base}, nil
}

func (r *SyntheticPassportRestartAcceptanceRepository) Snapshot(ctx context.Context) (agentcontext.ContinuityRepositorySnapshot, error) {
	if r == nil || r.base == nil || ctx == nil {
		return agentcontext.ContinuityRepositorySnapshot{}, agentcontext.ErrContinuityRepositoryUnavailable
	}
	snapshot, err := r.base.Snapshot(ctx)
	if err != nil {
		return agentcontext.ContinuityRepositorySnapshot{}, err
	}
	if !validPassportRestartAcceptanceSnapshot(snapshot) {
		return agentcontext.ContinuityRepositorySnapshot{}, errors.Join(agentcontext.ErrContinuityRepositoryCorrupt, errPassportRestartAcceptanceFixture)
	}
	return snapshot, nil
}

func (r *SyntheticPassportRestartAcceptanceRepository) Create(ctx context.Context, expectedStoreID string, expectedRevision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	if r == nil || r.base == nil || ctx == nil {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityRepositoryUnavailable
	}
	if !matchesPassportRestartAcceptanceInput(input) {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
	}
	snapshot, err := r.Snapshot(ctx)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, err
	}
	if snapshot.StoreID != expectedStoreID {
		return agentcontext.ContinuityItem{}, snapshot.Revision, agentcontext.ErrContinuityStoreMismatch
	}
	if snapshot.Revision != expectedRevision || len(snapshot.Items) != 0 {
		return agentcontext.ContinuityItem{}, snapshot.Revision, agentcontext.ErrContinuityStale
	}
	item, revision, err := r.base.Create(ctx, expectedStoreID, expectedRevision, input)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	after, err := r.Snapshot(ctx)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, err
	}
	if revision != expectedRevision+1 || after.Revision != revision || len(after.Items) != 1 ||
		after.Items[0].ID != item.ID || !validPassportRestartAcceptanceItem(item) {
		return agentcontext.ContinuityItem{}, revision, errors.Join(agentcontext.ErrContinuityRepositoryCorrupt, errPassportRestartAcceptanceFixture)
	}
	return item, revision, nil
}

func (*SyntheticPassportRestartAcceptanceRepository) Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
}

func (*SyntheticPassportRestartAcceptanceRepository) Correct(context.Context, string, uint64, string, int, bool, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
}

func (*SyntheticPassportRestartAcceptanceRepository) Forget(context.Context, string, uint64, string, int, bool) (agentcontext.ContinuityForgetOutcome, error) {
	return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityInvalid
}

func validPassportRestartAcceptanceSnapshot(snapshot agentcontext.ContinuityRepositorySnapshot) bool {
	if snapshot.StoreID == "" {
		return false
	}
	switch len(snapshot.Items) {
	case 0:
		return snapshot.Revision == 0
	case 1:
		return snapshot.Revision == 1 && validPassportRestartAcceptanceItem(snapshot.Items[0])
	default:
		return false
	}
}

func validPassportRestartAcceptanceItem(item agentcontext.ContinuityItem) bool {
	if item.ID == "" || item.Kind != "note" || len(item.Versions) != 1 {
		return false
	}
	version := item.Versions[0]
	return version.Number == 1 && version.Title == passportRestartAcceptanceTitle &&
		version.Body == passportRestartAcceptanceBody && version.Topic == "" &&
		version.ValidFrom == "" && version.ValidUntil == "" && !version.SavedAt.IsZero() &&
		version.Provenance != nil && *version.Provenance == passportRestartAcceptanceProvenance()
}

func matchesPassportRestartAcceptanceInput(input agentcontext.ContinuityInput) bool {
	return input.Kind == "note" && input.Title == passportRestartAcceptanceTitle &&
		input.Body == passportRestartAcceptanceBody && input.Topic == "" &&
		input.ValidFrom == "" && input.ValidUntil == "" && input.Provenance != nil &&
		*input.Provenance == passportRestartAcceptanceProvenance()
}

const (
	passportRestartAcceptanceTitle = "BHG synthetic Passport restart acceptance"
	passportRestartAcceptanceBody  = "Owner-reviewed synthetic wording retained across the packaged service restart."
)

func passportRestartAcceptanceProvenance() agentcontext.ContinuityProvenance {
	return agentcontext.ContinuityProvenance{
		SourceID: "synth-passport-source-001", SourceKind: "synthetic",
		SourceRef: "synth-passport-agreement-001", MessageRef: "synth-passport-message-001",
		SourceSHA256:  "17dca9c31c7ad3798e8d1792088007214e64867dbdf0f924e189b08d2e752315",
		MessageSHA256: "b9e8b80d22edd88eb00c296c757b6281845c5d16cae956fb9209c8a0174e6da3",
		StartByte:     26, EndByte: 54,
		QuoteSHA256: "18b89ce9eb147be668e3f0316271ec1a138b8ac26e8cea2c44ca048ec4f40262",
		CaptureMode: "owner_selected", ReviewState: "owner_reviewed",
	}
}
