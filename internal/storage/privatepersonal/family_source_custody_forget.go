package privatepersonal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// SyntheticFamilySourceForgetPreview identifies one exact source row and its
// linked family state at the reviewed revisions. It contains no source bytes or
// item wording. A pending invitation or active grant must be ended separately.
type SyntheticFamilySourceForgetPreview struct {
	AdultID              string   `json:"adult_id"`
	CompartmentID        string   `json:"compartment_id"`
	SourceID             string   `json:"source_id"`
	SourceRef            string   `json:"source_ref"`
	SourceSHA256         string   `json:"source_sha256"`
	StoreID              string   `json:"store_id"`
	StoreRevision        uint64   `json:"store_revision"`
	FamilyRevision       uint64   `json:"family_revision"`
	LinkedItemIDs        []string `json:"linked_item_ids"`
	ActiveGrantIDs       []string `json:"active_grant_ids"`
	PendingInvitationIDs []string `json:"pending_invitation_ids"`
}

// SyntheticFamilySourceForgetResult reports logical removal from this active
// store only. Family items and prior recipient copies are not erased.
type SyntheticFamilySourceForgetResult struct {
	SourceID                    string   `json:"source_id"`
	SourceRef                   string   `json:"source_ref"`
	SourceRemoved               bool     `json:"source_removed"`
	SourceAbsentFromActiveStore bool     `json:"source_absent_from_active_store"`
	LinkedItemIDsRetained       []string `json:"linked_item_ids_retained"`
	StoreRevision               uint64   `json:"store_revision"`
	Scope                       string   `json:"scope"`
	BackupClaim                 string   `json:"backup_claim"`
	ErasureClaim                string   `json:"erasure_claim"`
	RecipientCopies             string   `json:"recipient_copies"`
}

// SyntheticFamilySourceStatus is a metadata-only readback of one compartment's
// exact source row. A missing extension or unreadable store is an error, never
// a successful absence result.
type SyntheticFamilySourceStatus struct {
	AdultID       string `json:"adult_id"`
	CompartmentID string `json:"compartment_id"`
	SourceID      string `json:"source_id"`
	SourceRef     string `json:"source_ref"`
	StoreID       string `json:"store_id"`
	StoreRevision uint64 `json:"store_revision"`
	SourcePresent bool   `json:"source_present"`
	Scope         string `json:"scope"`
}

// ReadSyntheticFamilySourceStatus distinguishes an absent exact row from an
// unavailable or damaged custody table without returning any source bytes.
func (d *durableSyntheticFamilySourceCustody) ReadSyntheticFamilySourceStatus(ctx context.Context, adultID, sourceID, sourceRef string) (SyntheticFamilySourceStatus, error) {
	if d == nil || d.store == nil {
		return SyntheticFamilySourceStatus{}, ErrUnavailable
	}
	if !validSyntheticFamilySourceReference(sourceID) || !validSyntheticFamilySourceReference(sourceRef) {
		return SyntheticFamilySourceStatus{}, agentcontext.ErrFamilySharingInvalid
	}
	repository := &familySharingRepository{store: d.store, now: time.Now}
	return familySharingCallWithTx(repository, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (SyntheticFamilySourceStatus, error) {
		overview, err := state.Overview(adultID)
		if err != nil {
			return SyntheticFamilySourceStatus{}, err
		}
		storeID, revision, err := d.store.currentStoreID(ctx, tx)
		if err != nil {
			return SyntheticFamilySourceStatus{}, err
		}
		if err := ensureSyntheticFamilySourceSchema(ctx, tx, storeID, false); err != nil {
			return SyntheticFamilySourceStatus{}, err
		}
		status, _, err := d.syntheticFamilySourceStatusTx(ctx, tx, adultID, overview.CompartmentID, storeID, revision, sourceID, sourceRef)
		return status, err
	})
}

func (d *durableSyntheticFamilySourceCustody) syntheticFamilySourceStatusTx(
	ctx context.Context, tx *sql.Tx, adultID, compartmentID, storeID string, revision uint64, sourceID, sourceRef string,
) (SyntheticFamilySourceStatus, []byte, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_family_sources
		WHERE compartment_id = ? AND source_id = ? AND source_ref = ?`,
		compartmentID, sourceID, sourceRef).Scan(&count); err != nil {
		return SyntheticFamilySourceStatus{}, nil, fmt.Errorf("%w: inspect synthetic family source presence: %v", ErrUnavailable, err)
	}
	if count > 1 {
		return SyntheticFamilySourceStatus{}, nil, fmt.Errorf("%w: synthetic family source is ambiguous", ErrCorruptStore)
	}
	var sourceBytes []byte
	if count == 1 {
		source, err := d.loadSyntheticFamilySourceTx(ctx, tx, compartmentID, sourceID, sourceRef)
		if err != nil {
			return SyntheticFamilySourceStatus{}, nil, err
		}
		sourceBytes = source.Bytes
	}
	return SyntheticFamilySourceStatus{
		AdultID: adultID, CompartmentID: compartmentID,
		SourceID: sourceID, SourceRef: sourceRef, StoreID: storeID, StoreRevision: revision,
		SourcePresent: count == 1, Scope: "active_store_only",
	}, sourceBytes, nil
}

// ListSyntheticFamilyCitedSourceStatuses discovers only this owner's retained
// cited references. An absent row is current active-store state, not a deletion
// receipt or attribution to a request. No item wording, quote, or source bytes
// leave the service.
func (d *durableSyntheticFamilySourceCustody) ListSyntheticFamilyCitedSourceStatuses(ctx context.Context, adultID string) ([]SyntheticFamilySourceStatus, error) {
	if d == nil || d.store == nil {
		return nil, ErrUnavailable
	}
	repository := &familySharingRepository{store: d.store, now: time.Now}
	return familySharingCallWithTx(repository, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) ([]SyntheticFamilySourceStatus, error) {
		overview, err := state.Overview(adultID)
		if err != nil {
			return nil, err
		}
		storeID, revision, err := d.store.currentStoreID(ctx, tx)
		if err != nil {
			return nil, err
		}
		if err := ensureSyntheticFamilySourceSchema(ctx, tx, storeID, false); err != nil {
			return nil, err
		}
		type sourceKey struct{ id, ref string }
		citations := make(map[sourceKey][]agentcontext.FamilySharingSourceCitation)
		for _, compartment := range state.SnapshotState().Compartments {
			if compartment.ID != overview.CompartmentID || compartment.AdultID != adultID {
				continue
			}
			for _, item := range compartment.Items {
				citation := item.FamilySharingSourceCitation
				if citation.SourceID == "" {
					continue
				}
				if !validSyntheticFamilySourceReference(citation.SourceID) || !validSyntheticFamilySourceReference(citation.SourceRef) {
					return nil, fmt.Errorf("%w: retained family source reference is invalid", ErrCorruptStore)
				}
				key := sourceKey{citation.SourceID, citation.SourceRef}
				if prior := citations[key]; len(prior) > 0 && prior[0].SourceSHA256 != citation.SourceSHA256 {
					return nil, fmt.Errorf("%w: retained family source digests disagree", ErrCorruptStore)
				}
				citations[key] = append(citations[key], citation)
			}
		}
		keys := make([]sourceKey, 0, len(citations))
		for key := range citations {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].id != keys[j].id {
				return keys[i].id < keys[j].id
			}
			return keys[i].ref < keys[j].ref
		})
		statuses := make([]SyntheticFamilySourceStatus, 0, len(keys))
		for _, key := range keys {
			status, sourceBytes, err := d.syntheticFamilySourceStatusTx(ctx, tx, adultID, overview.CompartmentID, storeID, revision, key.id, key.ref)
			if err != nil {
				return nil, err
			}
			if status.SourcePresent {
				for _, citation := range citations[key] {
					if !agentcontext.FamilySharingCitationMatchesSourceBytes(citation, sourceBytes) {
						return nil, fmt.Errorf("%w: retained family citation does not match source custody", ErrCorruptStore)
					}
				}
			}
			statuses = append(statuses, status)
		}
		return statuses, nil
	})
}

// PreviewSyntheticFamilySourceForget collects the exact active-store impact
// without changing the source row. The caller must use an exact fresh preview
// with a separate confirmation to remove the source.
func (d *durableSyntheticFamilySourceCustody) PreviewSyntheticFamilySourceForget(ctx context.Context, adultID, sourceID, sourceRef string) (SyntheticFamilySourceForgetPreview, error) {
	if d == nil || d.store == nil {
		return SyntheticFamilySourceForgetPreview{}, ErrUnavailable
	}
	if !validSyntheticFamilySourceReference(sourceID) || !validSyntheticFamilySourceReference(sourceRef) {
		return SyntheticFamilySourceForgetPreview{}, agentcontext.ErrFamilySharingInvalid
	}
	repository := &familySharingRepository{store: d.store, now: time.Now}
	return familySharingCallWithTx(repository, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (SyntheticFamilySourceForgetPreview, error) {
		return d.previewSyntheticFamilySourceForgetTx(ctx, state, tx, adultID, sourceID, sourceRef)
	})
}

func (d *durableSyntheticFamilySourceCustody) previewSyntheticFamilySourceForgetTx(
	ctx context.Context, state *agentcontext.FamilySharingStore, tx *sql.Tx, adultID, sourceID, sourceRef string,
) (SyntheticFamilySourceForgetPreview, error) {
	overview, err := state.Overview(adultID)
	if err != nil {
		return SyntheticFamilySourceForgetPreview{}, err
	}
	storeID, storeRevision, err := d.store.currentStoreID(ctx, tx)
	if err != nil {
		return SyntheticFamilySourceForgetPreview{}, err
	}
	source, err := d.loadSyntheticFamilySourceTx(ctx, tx, overview.CompartmentID, sourceID, sourceRef)
	if err != nil {
		return SyntheticFamilySourceForgetPreview{}, err
	}
	digest := sha256.Sum256(source.Bytes)
	preview := SyntheticFamilySourceForgetPreview{
		AdultID: adultID, CompartmentID: overview.CompartmentID,
		SourceID: sourceID, SourceRef: sourceRef, SourceSHA256: hex.EncodeToString(digest[:]),
		StoreID: storeID, StoreRevision: storeRevision, FamilyRevision: overview.Revision,
		LinkedItemIDs: make([]string, 0), ActiveGrantIDs: make([]string, 0), PendingInvitationIDs: make([]string, 0),
	}
	linked := make(map[string]bool)
	for _, compartment := range state.SnapshotState().Compartments {
		if compartment.ID != overview.CompartmentID {
			continue
		}
		for _, item := range compartment.Items {
			if item.SourceID != sourceID || item.SourceRef != sourceRef {
				continue
			}
			if !agentcontext.FamilySharingCitationMatchesSourceBytes(item.FamilySharingSourceCitation, source.Bytes) {
				return SyntheticFamilySourceForgetPreview{}, fmt.Errorf("%w: linked family citation does not match source custody", ErrCorruptStore)
			}
			linked[item.ID] = true
			preview.LinkedItemIDs = append(preview.LinkedItemIDs, item.ID)
		}
	}
	for _, grant := range overview.OutgoingGrants {
		if linked[grant.ItemID] && grant.State == "active" {
			preview.ActiveGrantIDs = append(preview.ActiveGrantIDs, grant.ID)
		}
	}
	for _, invitation := range overview.OutgoingInvites {
		if linked[invitation.ItemID] && invitation.State == "pending" {
			preview.PendingInvitationIDs = append(preview.PendingInvitationIDs, invitation.ID)
		}
	}
	sort.Strings(preview.LinkedItemIDs)
	sort.Strings(preview.ActiveGrantIDs)
	sort.Strings(preview.PendingInvitationIDs)
	return preview, nil
}

// ForgetSyntheticFamilySource removes exactly the previewed source row after
// the owner has separately revoked every active grant and cancelled each
// pending invitation for linked items. It retains the item records and their
// citations; subsequent source-linked reads fail closed while custody is absent.
func (d *durableSyntheticFamilySourceCustody) ForgetSyntheticFamilySource(ctx context.Context, reviewed SyntheticFamilySourceForgetPreview, confirmed bool) (SyntheticFamilySourceForgetResult, error) {
	if d == nil || d.store == nil {
		return SyntheticFamilySourceForgetResult{}, ErrUnavailable
	}
	if !confirmed || !validSyntheticFamilySourceReference(reviewed.SourceID) || !validSyntheticFamilySourceReference(reviewed.SourceRef) {
		return SyntheticFamilySourceForgetResult{}, agentcontext.ErrFamilySharingInvalid
	}
	repository := &familySharingRepository{store: d.store, now: time.Now}
	return familySharingCallWithTx(repository, ctx, func(state *agentcontext.FamilySharingStore, tx *sql.Tx) (SyntheticFamilySourceForgetResult, error) {
		current, err := d.previewSyntheticFamilySourceForgetTx(ctx, state, tx, reviewed.AdultID, reviewed.SourceID, reviewed.SourceRef)
		if err != nil {
			return SyntheticFamilySourceForgetResult{}, err
		}
		if !sameSyntheticFamilySourceForgetPreview(current, reviewed) {
			return SyntheticFamilySourceForgetResult{}, agentcontext.ErrFamilySharingConflict
		}
		if len(current.ActiveGrantIDs) != 0 || len(current.PendingInvitationIDs) != 0 {
			return SyntheticFamilySourceForgetResult{}, fmt.Errorf("%w: revoke linked grants and cancel pending invitations first", agentcontext.ErrFamilySharingConflict)
		}
		deleted, err := tx.ExecContext(ctx, `DELETE FROM bhg_private_personal_family_sources
			WHERE compartment_id = ? AND source_id = ? AND source_ref = ? AND store_id = ? AND source_sha256 = ?`,
			current.CompartmentID, current.SourceID, current.SourceRef, current.StoreID, current.SourceSHA256)
		if err != nil {
			return SyntheticFamilySourceForgetResult{}, fmt.Errorf("%w: delete synthetic family source: %v", ErrUnavailable, err)
		}
		count, err := deleted.RowsAffected()
		if err != nil || count != 1 {
			return SyntheticFamilySourceForgetResult{}, fmt.Errorf("%w: synthetic family source changed during forget", ErrCorruptStore)
		}
		newRevision, err := incrementRevision(current.StoreRevision)
		if err != nil {
			return SyntheticFamilySourceForgetResult{}, err
		}
		if err := updateRevision(ctx, tx, current.StoreRevision, newRevision); err != nil {
			return SyntheticFamilySourceForgetResult{}, err
		}
		var remaining int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_family_sources
			WHERE compartment_id = ? AND source_id = ? AND source_ref = ?`,
			current.CompartmentID, current.SourceID, current.SourceRef).Scan(&remaining); err != nil {
			return SyntheticFamilySourceForgetResult{}, fmt.Errorf("%w: verify synthetic family source absence: %v", ErrUnavailable, err)
		}
		if remaining != 0 {
			return SyntheticFamilySourceForgetResult{}, fmt.Errorf("%w: synthetic family source remains after forget", ErrCorruptStore)
		}
		return SyntheticFamilySourceForgetResult{
			SourceID: current.SourceID, SourceRef: current.SourceRef,
			SourceRemoved: true, SourceAbsentFromActiveStore: true,
			LinkedItemIDsRetained: append([]string{}, current.LinkedItemIDs...), StoreRevision: newRevision,
			Scope: "active_store_only", BackupClaim: "not_managed_or_verified", ErasureClaim: "not_securely_erased",
			RecipientCopies: "not_claimed_or_verified",
		}, nil
	})
}

func sameSyntheticFamilySourceForgetPreview(a, b SyntheticFamilySourceForgetPreview) bool {
	return a.AdultID == b.AdultID && a.CompartmentID == b.CompartmentID &&
		a.SourceID == b.SourceID && a.SourceRef == b.SourceRef && a.SourceSHA256 == b.SourceSHA256 &&
		a.StoreID == b.StoreID && a.StoreRevision == b.StoreRevision && a.FamilyRevision == b.FamilyRevision &&
		slices.Equal(a.LinkedItemIDs, b.LinkedItemIDs) && slices.Equal(a.ActiveGrantIDs, b.ActiveGrantIDs) &&
		slices.Equal(a.PendingInvitationIDs, b.PendingInvitationIDs)
}
