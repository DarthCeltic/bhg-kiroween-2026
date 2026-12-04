package privatepersonal

import (
	"context"
	"errors"
	"fmt"
	"strings"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

type continuityStorePort interface {
	Snapshot(context.Context) (Snapshot, error)
	CreateBound(context.Context, string, uint64, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error)
	Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error)
	Forget(context.Context, string, uint64, string, int) (ForgetResult, error)
}

// ContinuityRepositoryAdapter maps the synthetic privatepersonal candidate to
// the API-owned context repository port. It does not open the database or
// qualify the store for real personal data.
type ContinuityRepositoryAdapter struct {
	store continuityStorePort
}

var _ agentcontext.ContinuityRepository = (*ContinuityRepositoryAdapter)(nil)

// NewSyntheticContinuityRepositoryAdapter binds the Continuity API port to an
// already-open synthetic-only store. The caller owns and closes the store.
func NewSyntheticContinuityRepositoryAdapter(store Store) (*ContinuityRepositoryAdapter, error) {
	if store == nil {
		return nil, ErrUnavailable
	}
	return &ContinuityRepositoryAdapter{store: store}, nil
}

// NewQualifiedContinuityRepositoryAdapter binds the Continuity API to a store
// only after that store independently reports that protected personal-data use
// is unlocked and qualified. The current SQLCipher candidate deliberately
// fails this gate; a successful constructor is not a substitute for the
// platform's separate owner-isolation, recovery, deletion, and acceptance
// evidence.
func NewQualifiedContinuityRepositoryAdapter(ctx context.Context, store Store) (*ContinuityRepositoryAdapter, error) {
	if ctx == nil || store == nil {
		return nil, ErrUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: read protected store qualification status: %w", ErrUnavailable, err)
	}
	if status.Locked || !status.RealDataImportAllowed {
		return nil, ErrEngineUnqualified
	}
	return &ContinuityRepositoryAdapter{store: store}, nil
}

func (a *ContinuityRepositoryAdapter) Snapshot(ctx context.Context) (agentcontext.ContinuityRepositorySnapshot, error) {
	if a == nil || a.store == nil || ctx == nil {
		return agentcontext.ContinuityRepositorySnapshot{}, agentcontext.ErrContinuityRepositoryUnavailable
	}
	snapshot, err := a.store.Snapshot(ctx)
	if err != nil {
		return agentcontext.ContinuityRepositorySnapshot{}, adaptContinuityRepositoryError(err)
	}
	if strings.TrimSpace(snapshot.StoreID) == "" {
		return agentcontext.ContinuityRepositorySnapshot{}, errors.Join(agentcontext.ErrContinuityRepositoryCorrupt, ErrCorruptStore)
	}
	return agentcontext.ContinuityRepositorySnapshot{StoreID: snapshot.StoreID, Revision: snapshot.Revision, Items: snapshot.Items}, nil
}

func (a *ContinuityRepositoryAdapter) Create(ctx context.Context, expectedStoreID string, expectedRevision uint64, input agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error) {
	if a == nil || a.store == nil || ctx == nil || strings.TrimSpace(expectedStoreID) == "" {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
	}
	item, revision, err := a.store.CreateBound(ctx, expectedStoreID, expectedRevision, input)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, adaptContinuityRepositoryError(err)
	}
	return item, revision, nil
}

func (a *ContinuityRepositoryAdapter) Revise(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, input agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	if a == nil || a.store == nil || ctx == nil || strings.TrimSpace(expectedStoreID) == "" {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
	}
	item, revision, err := a.store.Revise(ctx, expectedStoreID, expectedRevision, itemID, input)
	if err != nil {
		return agentcontext.ContinuityItem{}, revision, adaptContinuityRepositoryError(err)
	}
	return item, revision, nil
}

func (a *ContinuityRepositoryAdapter) Correct(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, expectedVersion int, confirmed bool, input agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error) {
	if a == nil || a.store == nil || ctx == nil || strings.TrimSpace(expectedStoreID) == "" || strings.TrimSpace(itemID) == "" || expectedVersion < 1 || !confirmed {
		return agentcontext.ContinuityItem{}, 0, agentcontext.ErrContinuityInvalid
	}
	snapshot, err := a.Snapshot(ctx)
	if err != nil {
		return agentcontext.ContinuityItem{}, 0, err
	}
	if snapshot.StoreID != expectedStoreID {
		return agentcontext.ContinuityItem{}, snapshot.Revision, agentcontext.ErrContinuityStoreMismatch
	}
	if snapshot.Revision != expectedRevision {
		return agentcontext.ContinuityItem{}, snapshot.Revision, agentcontext.ErrContinuityStale
	}
	var current *agentcontext.ContinuityItem
	for index := range snapshot.Items {
		if snapshot.Items[index].ID == itemID {
			current = &snapshot.Items[index]
			break
		}
	}
	if current == nil {
		return agentcontext.ContinuityItem{}, snapshot.Revision, agentcontext.ErrContinuityNotFound
	}
	if len(current.Versions) == 0 || current.Versions[len(current.Versions)-1].Number != expectedVersion {
		return agentcontext.ContinuityItem{}, snapshot.Revision, agentcontext.ErrContinuityStale
	}
	if input.Provenance == nil {
		previous := current.Versions[len(current.Versions)-1].Provenance
		if previous != nil {
			provenance := *previous
			provenance.ReviewState = "owner_corrected"
			input.Provenance = &provenance
		}
	}
	return a.Revise(ctx, expectedStoreID, expectedRevision, itemID, input)
}

func (a *ContinuityRepositoryAdapter) Forget(ctx context.Context, expectedStoreID string, expectedRevision uint64, itemID string, expectedVersion int, confirmed bool) (agentcontext.ContinuityForgetOutcome, error) {
	if a == nil || a.store == nil || ctx == nil || strings.TrimSpace(expectedStoreID) == "" || strings.TrimSpace(itemID) == "" || expectedVersion < 1 || !confirmed {
		return agentcontext.ContinuityForgetOutcome{}, agentcontext.ErrContinuityInvalid
	}
	result, err := a.store.Forget(ctx, expectedStoreID, expectedRevision, itemID, expectedVersion)
	if err != nil {
		return agentcontext.ContinuityForgetOutcome{}, adaptContinuityRepositoryError(err)
	}
	return agentcontext.ContinuityForgetOutcome{
		ItemID:          result.ItemID,
		Removed:         result.Removed,
		AbsentFromStore: result.AbsentFromStore,
		Revision:        result.Revision,
		RemainingItems:  result.RemainingItems,
		Retention:       result.Retention,
		Recovery:        result.Recovery,
		Vault:           result.Vault,
		Erasure:         result.Erasure,
	}, nil
}

func adaptContinuityRepositoryError(err error) error {
	switch {
	case errors.Is(err, ErrStoreMismatch):
		return errors.Join(agentcontext.ErrContinuityStoreMismatch, err)
	case errors.Is(err, ErrCorruptStore):
		return errors.Join(agentcontext.ErrContinuityRepositoryCorrupt, err)
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrLocked), errors.Is(err, ErrStoreClosed):
		return errors.Join(agentcontext.ErrContinuityRepositoryUnavailable, err)
	default:
		return err
	}
}
