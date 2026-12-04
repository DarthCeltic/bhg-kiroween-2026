package privatepersonal

import "context"

// FamilySharingSourceForgetRepository exposes synthetic source custody through
// the ordinary same-store family repository. The API supplies the authenticated
// synthetic adult; this interface does not qualify a real identity provider.
type FamilySharingSourceForgetRepository interface {
	PreviewSyntheticFamilySourceForget(context.Context, string, string, string) (SyntheticFamilySourceForgetPreview, error)
	ForgetSyntheticFamilySource(context.Context, SyntheticFamilySourceForgetPreview, bool) (SyntheticFamilySourceForgetResult, error)
	ReadSyntheticFamilySourceStatus(context.Context, string, string, string) (SyntheticFamilySourceStatus, error)
	ListSyntheticFamilyCitedSourceStatuses(context.Context, string) ([]SyntheticFamilySourceStatus, error)
}

var _ FamilySharingSourceForgetRepository = (*familySharingRepository)(nil)

func (r *familySharingRepository) durableFamilySourceCustody() (*durableSyntheticFamilySourceCustody, error) {
	if r == nil || r.store == nil {
		return nil, ErrUnavailable
	}
	custody, ok := r.sourceReader.(*durableSyntheticFamilySourceCustody)
	if !ok || custody == nil || custody.store != r.store {
		return nil, ErrUnavailable
	}
	return custody, nil
}

func (r *familySharingRepository) PreviewSyntheticFamilySourceForget(ctx context.Context, adultID, sourceID, sourceRef string) (SyntheticFamilySourceForgetPreview, error) {
	custody, err := r.durableFamilySourceCustody()
	if err != nil {
		return SyntheticFamilySourceForgetPreview{}, err
	}
	return custody.PreviewSyntheticFamilySourceForget(ctx, adultID, sourceID, sourceRef)
}

func (r *familySharingRepository) ForgetSyntheticFamilySource(ctx context.Context, preview SyntheticFamilySourceForgetPreview, confirmed bool) (SyntheticFamilySourceForgetResult, error) {
	custody, err := r.durableFamilySourceCustody()
	if err != nil {
		return SyntheticFamilySourceForgetResult{}, err
	}
	return custody.ForgetSyntheticFamilySource(ctx, preview, confirmed)
}

func (r *familySharingRepository) ReadSyntheticFamilySourceStatus(ctx context.Context, adultID, sourceID, sourceRef string) (SyntheticFamilySourceStatus, error) {
	custody, err := r.durableFamilySourceCustody()
	if err != nil {
		return SyntheticFamilySourceStatus{}, err
	}
	return custody.ReadSyntheticFamilySourceStatus(ctx, adultID, sourceID, sourceRef)
}

func (r *familySharingRepository) ListSyntheticFamilyCitedSourceStatuses(ctx context.Context, adultID string) ([]SyntheticFamilySourceStatus, error) {
	custody, err := r.durableFamilySourceCustody()
	if err != nil {
		return nil, err
	}
	return custody.ListSyntheticFamilyCitedSourceStatuses(ctx, adultID)
}
