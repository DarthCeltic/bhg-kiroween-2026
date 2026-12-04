package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const (
	familyItemSourceNone          = "none"
	familyItemSourceRetainSibling = "retain_for_sibling"
	familyItemSourceRemoveExact   = "remove_exclusive"
)

// SyntheticFamilyItemForgetPreview binds the exact item, family revision,
// store revision, and source custody state reviewed by the owner. No item body,
// citation quote, or source bytes are returned.
type SyntheticFamilyItemForgetPreview struct {
	agentcontext.FamilyItemForgetPreview
	StoreID              string   `json:"store_id"`
	StoreRevision        uint64   `json:"store_revision"`
	SourceID             string   `json:"source_id,omitempty"`
	SourceRef            string   `json:"source_ref,omitempty"`
	SourceSHA256         string   `json:"source_sha256,omitempty"`
	SourceSiblingItemIDs []string `json:"source_sibling_item_ids"`
	SourceDisposition    string   `json:"source_disposition"`
}

// SyntheticFamilyItemForgetResult describes logical removal from this active
// store only. Recipient copies, backups, and physical erasure are unverified.
type SyntheticFamilyItemForgetResult struct {
	agentcontext.FamilyItemForgetResult
	ItemAbsentFromActiveStore   bool   `json:"item_absent_from_active_store"`
	SourceDisposition           string `json:"source_disposition"`
	SourceAbsentFromActiveStore bool   `json:"source_absent_from_active_store"`
	StoreRevision               uint64 `json:"store_revision"`
	Scope                       string `json:"scope"`
	BackupClaim                 string `json:"backup_claim"`
	ErasureClaim                string `json:"erasure_claim"`
	RecipientCopies             string `json:"recipient_copies"`
}

// FamilySharingItemForgetRepository is an exact-owner synthetic candidate
// capability on the ordinary family repository.
type FamilySharingItemForgetRepository interface {
	PreviewSyntheticFamilyItemForget(context.Context, string, string, string) (SyntheticFamilyItemForgetPreview, error)
	ForgetSyntheticFamilyItem(context.Context, SyntheticFamilyItemForgetPreview, bool) (SyntheticFamilyItemForgetResult, error)
}

var _ FamilySharingItemForgetRepository = (*familySharingRepository)(nil)

func (r *familySharingRepository) PreviewSyntheticFamilyItemForget(ctx context.Context, adultID, compartmentID, itemID string) (SyntheticFamilyItemForgetPreview, error) {
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (SyntheticFamilyItemForgetPreview, error) {
		return r.previewSyntheticFamilyItemForgetTx(ctx, state, tx, adultID, compartmentID, itemID)
	})
}

func (r *familySharingRepository) previewSyntheticFamilyItemForgetTx(
	ctx context.Context, state *agentcontext.FamilySharingStore, tx *sql.Tx, adultID, compartmentID, itemID string,
) (SyntheticFamilyItemForgetPreview, error) {
	familyPreview, err := state.PreviewItemForget(adultID, compartmentID, itemID)
	if err != nil {
		return SyntheticFamilyItemForgetPreview{}, err
	}
	item, err := state.ReadItem(adultID, compartmentID, itemID)
	if err != nil {
		return SyntheticFamilyItemForgetPreview{}, err
	}
	storeID, storeRevision, err := r.store.currentStoreID(ctx, tx)
	if err != nil {
		return SyntheticFamilyItemForgetPreview{}, err
	}
	preview := SyntheticFamilyItemForgetPreview{
		FamilyItemForgetPreview: familyPreview, StoreID: storeID, StoreRevision: storeRevision,
		SourceSiblingItemIDs: make([]string, 0), SourceDisposition: familyItemSourceNone,
	}
	if item.SourceID == "" {
		return preview, nil
	}
	// Source-linked deletion needs the service-owned durable adapter so the
	// exact row can be removed atomically with the family snapshot.
	if _, ok := r.sourceReader.(*durableSyntheticFamilySourceCustody); !ok {
		return SyntheticFamilyItemForgetPreview{}, ErrUnavailable
	}
	bytes, err := r.loadFamilySource(ctx, tx, compartmentID, item.SourceID, item.SourceRef)
	if err != nil {
		return SyntheticFamilyItemForgetPreview{}, err
	}
	if !agentcontext.FamilySharingCitationMatchesSourceBytes(item.FamilySharingSourceCitation, bytes) {
		return SyntheticFamilyItemForgetPreview{}, fmt.Errorf("%w: forgotten item citation differs from source custody", ErrCorruptStore)
	}
	preview.SourceID, preview.SourceRef, preview.SourceSHA256 = item.SourceID, item.SourceRef, item.SourceSHA256
	preview.SourceDisposition = familyItemSourceRemoveExact
	for _, compartment := range state.SnapshotState().Compartments {
		if compartment.ID != compartmentID {
			continue
		}
		for _, sibling := range compartment.Items {
			if sibling.ID == itemID || sibling.SourceID != item.SourceID || sibling.SourceRef != item.SourceRef {
				continue
			}
			if !agentcontext.FamilySharingCitationMatchesSourceBytes(sibling.FamilySharingSourceCitation, bytes) {
				return SyntheticFamilyItemForgetPreview{}, fmt.Errorf("%w: sibling citation differs from source custody", ErrCorruptStore)
			}
			preview.SourceSiblingItemIDs = append(preview.SourceSiblingItemIDs, sibling.ID)
		}
	}
	sort.Strings(preview.SourceSiblingItemIDs)
	if len(preview.SourceSiblingItemIDs) > 0 {
		preview.SourceDisposition = familyItemSourceRetainSibling
	}
	return preview, nil
}

func (r *familySharingRepository) ForgetSyntheticFamilyItem(ctx context.Context, reviewed SyntheticFamilyItemForgetPreview, confirmed bool) (SyntheticFamilyItemForgetResult, error) {
	if !confirmed {
		return SyntheticFamilyItemForgetResult{}, agentcontext.ErrFamilySharingInvalid
	}
	return familySharingCallWithTx(r, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (SyntheticFamilyItemForgetResult, error) {
		current, err := r.previewSyntheticFamilyItemForgetTx(ctx, state, tx, reviewed.AdultID, reviewed.CompartmentID, reviewed.ItemID)
		if err != nil {
			return SyntheticFamilyItemForgetResult{}, err
		}
		if !sameSyntheticFamilyItemForgetPreview(current, reviewed) {
			return SyntheticFamilyItemForgetResult{}, agentcontext.ErrFamilySharingConflict
		}
		forgotten, err := state.ForgetItem(current.FamilyItemForgetPreview, true)
		if err != nil {
			return SyntheticFamilyItemForgetResult{}, err
		}
		newStoreRevision := current.StoreRevision
		if current.SourceDisposition == familyItemSourceRemoveExact {
			deleted, err := tx.ExecContext(ctx, `DELETE FROM bhg_private_personal_family_sources
				WHERE compartment_id = ? AND source_id = ? AND source_ref = ? AND store_id = ? AND source_sha256 = ?`,
				current.CompartmentID, current.SourceID, current.SourceRef, current.StoreID, current.SourceSHA256)
			if err != nil {
				return SyntheticFamilyItemForgetResult{}, fmt.Errorf("%w: remove exact synthetic source row: %v", ErrUnavailable, err)
			}
			count, err := deleted.RowsAffected()
			if err != nil || count != 1 {
				return SyntheticFamilyItemForgetResult{}, fmt.Errorf("%w: exact synthetic source row changed", ErrCorruptStore)
			}
			newStoreRevision, err = incrementRevision(current.StoreRevision)
			if err != nil {
				return SyntheticFamilyItemForgetResult{}, err
			}
			if err := updateRevision(ctx, tx, current.StoreRevision, newStoreRevision); err != nil {
				return SyntheticFamilyItemForgetResult{}, err
			}
			var remaining int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_family_sources
				WHERE compartment_id = ? AND source_id = ? AND source_ref = ?`,
				current.CompartmentID, current.SourceID, current.SourceRef).Scan(&remaining); err != nil {
				return SyntheticFamilyItemForgetResult{}, fmt.Errorf("%w: inspect source removal: %v", ErrUnavailable, err)
			}
			if remaining != 0 {
				return SyntheticFamilyItemForgetResult{}, fmt.Errorf("%w: source row remains after removal", ErrCorruptStore)
			}
		}
		if _, err := state.ReadItem(current.AdultID, current.CompartmentID, current.ItemID); !errors.Is(err, agentcontext.ErrFamilySharingNotFound) {
			return SyntheticFamilyItemForgetResult{}, fmt.Errorf("%w: selected item remains after removal", ErrCorruptStore)
		}
		return SyntheticFamilyItemForgetResult{
			FamilyItemForgetResult: forgotten, ItemAbsentFromActiveStore: true,
			SourceDisposition:           current.SourceDisposition,
			SourceAbsentFromActiveStore: current.SourceDisposition == familyItemSourceRemoveExact,
			StoreRevision:               newStoreRevision, Scope: "active_store_only",
			BackupClaim: "not_managed_or_verified", ErasureClaim: "not_securely_erased",
			RecipientCopies: "not_claimed_or_verified",
		}, nil
	})
}

func sameSyntheticFamilyItemForgetPreview(left, right SyntheticFamilyItemForgetPreview) bool {
	a, b := left.FamilyItemForgetPreview, right.FamilyItemForgetPreview
	return a.AdultID == b.AdultID && a.CompartmentID == b.CompartmentID &&
		a.ItemID == b.ItemID && a.ItemTitle == b.ItemTitle && a.ItemVersion == b.ItemVersion &&
		a.ItemCreatedAt.Equal(b.ItemCreatedAt) && a.ItemContentSHA256 == b.ItemContentSHA256 &&
		a.ItemCitationSHA256 == b.ItemCitationSHA256 && a.FamilyRevision == b.FamilyRevision &&
		slices.Equal(a.ActiveGrantIDs, b.ActiveGrantIDs) && slices.Equal(a.PendingInvitationIDs, b.PendingInvitationIDs) &&
		slices.Equal(a.LinkedInvitationIDs, b.LinkedInvitationIDs) && slices.Equal(a.LinkedGrantIDs, b.LinkedGrantIDs) &&
		slices.Equal(a.CopyDispositionGrantIDs, b.CopyDispositionGrantIDs) &&
		left.StoreID == right.StoreID && left.StoreRevision == right.StoreRevision &&
		left.SourceID == right.SourceID && left.SourceRef == right.SourceRef && left.SourceSHA256 == right.SourceSHA256 &&
		left.SourceDisposition == right.SourceDisposition && slices.Equal(left.SourceSiblingItemIDs, right.SourceSiblingItemIDs)
}
