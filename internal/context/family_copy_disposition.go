package context

import (
	"strings"
	"time"
)

const (
	familyCopyDispositionAcknowledgement = "recipient_reported_local_panel_copy_cleared"
	familyCopyDispositionUnverified      = "not_claimed_or_verified"
	maxFamilyCopyDispositions            = 500
)

// FamilySharingCopyDispositionReceipt is metadata for a synthetic recipient
// report after a one-item grant ended. It is not proof of secure erasure or
// deletion of another copy.
type FamilySharingCopyDispositionReceipt struct {
	ID                     string    `json:"id"`
	ContractVersion        string    `json:"contract_version"`
	Acknowledgement        string    `json:"acknowledgement"`
	GrantID                string    `json:"grant_id"`
	InvitationID           string    `json:"invitation_id"`
	SharerAdultID          string    `json:"sharer_adult_id"`
	RecipientAdultID       string    `json:"recipient_adult_id"`
	CompartmentID          string    `json:"compartment_id"`
	ItemID                 string    `json:"item_id"`
	ContentSHA256          string    `json:"content_sha256"`
	Scope                  string    `json:"scope"`
	GrantStateAtClear      string    `json:"grant_state_at_clear"`
	AcknowledgedAt         time.Time `json:"acknowledged_at"`
	SecureErasure          string    `json:"secure_erasure"`
	RemoteDeletion         string    `json:"remote_deletion"`
	RecipientCompartmentID string    `json:"recipient_compartment_id,omitempty"`
	ItemVersion            int       `json:"item_version,omitempty"`
	ReviewedRevision       uint64    `json:"reviewed_revision,omitempty"`
	OperationID            string    `json:"operation_id,omitempty"`
}

// AcknowledgeRecipientPanelCopyClear records the recipient's metadata-only
// assertion for one exact copy after its exact grant was revoked or
// surrendered. This method consults grant and invitation metadata only; it
// never reads or writes the sharer's compartment or item.
func (s *FamilySharingStore) AcknowledgeRecipientPanelCopyClear(
	adultID, grantID, compartmentID, itemID, contentSHA256 string,
	confirmed bool,
) (FamilySharingCopyDispositionReceipt, bool, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(grantID, "fgrant") ||
		!validFamilyID(compartmentID, "fcomp") || !validFamilyID(itemID, "fitem") ||
		!validFamilySHA256(contentSHA256) || !confirmed {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingInvalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	grant, ok := s.grants[grantID]
	if !ok {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingNotFound
	}
	if grant.RecipientAdultID != adultID {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingAccessDenied
	}
	if grant.CompartmentID != compartmentID || grant.ItemID != itemID {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingAccessDenied
	}
	invitation, ok := s.invitations[grant.InvitationID]
	if !ok || invitation.State != "accepted" || invitation.GrantID != grant.ID || invitation.RecipientAdultID != adultID ||
		invitation.SharerAdultID != grant.SharerAdultID || invitation.CompartmentID != grant.CompartmentID ||
		invitation.ItemID != grant.ItemID || invitation.Scope != FamilySharingScopePassportItemRead ||
		invitation.Scope != grant.Scope || invitation.Purpose != grant.Purpose ||
		!invitation.ExpiresAt.Equal(grant.ExpiresAt) || invitation.ItemContentSHA256 != contentSHA256 {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}

	now := s.now().UTC()
	grant = stateFamilyGrant(grant, now)
	if grant.State == "expired" {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingExpired
	}
	if grant.State != "revoked" && grant.State != FamilySharingGrantStateSurrendered {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}
	endedAt := grant.RevokedAt
	if grant.State == FamilySharingGrantStateSurrendered {
		if grant.SurrenderedAt == nil || grant.RevokedAt != nil {
			return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
		}
		endedAt = grant.SurrenderedAt
	} else if grant.RevokedAt == nil || grant.SurrenderedAt != nil {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}
	if endedAt == nil || endedAt.IsZero() || endedAt.Before(grant.GrantedAt) || !endedAt.Before(grant.ExpiresAt) || now.Before(*endedAt) {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}

	if receipt, exists := s.copyDispositions[grantID]; exists {
		if !copyDispositionMatches(receipt, grant, invitation, adultID, contentSHA256) {
			return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
		}
		return receipt, false, nil
	}
	if len(s.copyDispositions) >= maxFamilyCopyDispositions {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingLimit
	}
	receiptID, err := randomID("fcopydisp")
	if err != nil {
		return FamilySharingCopyDispositionReceipt{}, false, err
	}
	receipt := FamilySharingCopyDispositionReceipt{
		ID: receiptID, ContractVersion: FamilySharingCopyDispositionContractVersion,
		Acknowledgement: familyCopyDispositionAcknowledgement, GrantID: grant.ID,
		InvitationID: invitation.ID, SharerAdultID: grant.SharerAdultID,
		RecipientAdultID: grant.RecipientAdultID, CompartmentID: grant.CompartmentID,
		ItemID: grant.ItemID, ContentSHA256: contentSHA256, Scope: grant.Scope,
		GrantStateAtClear: grant.State, AcknowledgedAt: now,
		SecureErasure: familyCopyDispositionUnverified, RemoteDeletion: familyCopyDispositionUnverified,
	}
	s.copyDispositions[grantID] = receipt
	s.revision++
	return receipt, true, nil
}

// AcknowledgeRecipientPanelCopyClearV2 records a recipient-only report bound
// to the recipient's exact compartment, accepted item version and digest, the
// current family-store revision, and one operation ID. The receipt is not
// proof of secure erasure or deletion of another copy.
func (s *FamilySharingStore) AcknowledgeRecipientPanelCopyClearV2(
	adultID, grantID, sourceCompartmentID, recipientCompartmentID, itemID string,
	itemVersion int,
	contentSHA256 string,
	reviewedRevision uint64,
	operationID string,
	confirmed bool,
) (FamilySharingCopyDispositionReceipt, bool, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(grantID, "fgrant") ||
		!validFamilyID(sourceCompartmentID, "fcomp") || !validFamilyID(recipientCompartmentID, "fcomp") ||
		!validFamilyID(itemID, "fitem") || itemVersion < 1 || !validFamilySHA256(contentSHA256) ||
		reviewedRevision == 0 || !validFamilyID(operationID, "fcopyop") || !confirmed {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingInvalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	grant, ok := s.grants[grantID]
	if !ok {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingNotFound
	}
	if grant.RecipientAdultID != adultID {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingAccessDenied
	}
	if grant.CompartmentID != sourceCompartmentID || grant.ItemID != itemID {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingAccessDenied
	}
	recipientCompartment := s.compartments[recipientCompartmentID]
	if recipientCompartment == nil || recipientCompartment.AdultID != adultID || s.byAdult[adultID] != recipientCompartmentID {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingAccessDenied
	}
	exitReceipt, exited := s.householdExits[adultID]
	if !exited || exitReceipt.State != FamilySharingHouseholdExitStateExited ||
		exitReceipt.CompartmentID != recipientCompartmentID || reviewedRevision < exitReceipt.Revision {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}
	invitation, ok := s.invitations[grant.InvitationID]
	if !ok || invitation.State != "accepted" || invitation.GrantID != grant.ID || invitation.RecipientAdultID != adultID ||
		invitation.SharerAdultID != grant.SharerAdultID || invitation.CompartmentID != grant.CompartmentID ||
		invitation.ItemID != grant.ItemID || invitation.Scope != FamilySharingScopePassportItemRead ||
		invitation.Scope != grant.Scope || invitation.Purpose != grant.Purpose ||
		!invitation.ExpiresAt.Equal(grant.ExpiresAt) || invitation.ItemVersion != itemVersion ||
		invitation.ItemContentSHA256 != contentSHA256 {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}

	now := s.now().UTC()
	grant = stateFamilyGrant(grant, now)
	if grant.State == "expired" {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingExpired
	}
	if grant.State != "revoked" && grant.State != FamilySharingGrantStateSurrendered {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}
	endedAt := grant.RevokedAt
	if grant.State == FamilySharingGrantStateSurrendered {
		if grant.SurrenderedAt == nil || grant.RevokedAt != nil {
			return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
		}
		endedAt = grant.SurrenderedAt
	} else if grant.RevokedAt == nil || grant.SurrenderedAt != nil {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}
	if endedAt == nil || endedAt.IsZero() || endedAt.Before(grant.GrantedAt) || !endedAt.Before(grant.ExpiresAt) || now.Before(*endedAt) {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}

	if receipt, exists := s.copyDispositions[grantID]; exists {
		if !copyDispositionV2Matches(receipt, grant, invitation, adultID, recipientCompartmentID, itemVersion,
			contentSHA256, reviewedRevision, operationID) {
			return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
		}
		return receipt, false, nil
	}
	if reviewedRevision != s.revision {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
	}
	if s.revision >= uint64(1<<63-1) {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingLimit
	}
	for _, receipt := range s.copyDispositions {
		if receipt.OperationID == operationID {
			return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingConflict
		}
	}
	if len(s.copyDispositions) >= maxFamilyCopyDispositions {
		return FamilySharingCopyDispositionReceipt{}, false, ErrFamilySharingLimit
	}
	receiptID, err := randomID("fcopydisp")
	if err != nil {
		return FamilySharingCopyDispositionReceipt{}, false, err
	}
	receipt := FamilySharingCopyDispositionReceipt{
		ID: receiptID, ContractVersion: FamilySharingCopyDispositionContractVersionV2,
		Acknowledgement: familyCopyDispositionAcknowledgement, GrantID: grant.ID,
		InvitationID: invitation.ID, SharerAdultID: grant.SharerAdultID,
		RecipientAdultID: grant.RecipientAdultID, CompartmentID: grant.CompartmentID,
		ItemID: grant.ItemID, ContentSHA256: contentSHA256, Scope: grant.Scope,
		GrantStateAtClear: grant.State, AcknowledgedAt: now,
		SecureErasure: familyCopyDispositionUnverified, RemoteDeletion: familyCopyDispositionUnverified,
		RecipientCompartmentID: recipientCompartmentID, ItemVersion: itemVersion,
		ReviewedRevision: reviewedRevision, OperationID: operationID,
	}
	s.copyDispositions[grantID] = receipt
	s.revision++
	return receipt, true, nil
}

// ReadRecipientPanelCopyDispositionV2 returns only the exact recipient's
// redacted receipt for an operation. It never reads the source item body.
func (s *FamilySharingStore) ReadRecipientPanelCopyDispositionV2(
	adultID, grantID, operationID string,
) (FamilySharingCopyDispositionReceipt, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(grantID, "fgrant") || !validFamilyID(operationID, "fcopyop") {
		return FamilySharingCopyDispositionReceipt{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, receipt := range s.copyDispositions {
		if receipt.OperationID != operationID {
			continue
		}
		if receipt.ContractVersion != FamilySharingCopyDispositionContractVersionV2 ||
			receipt.RecipientAdultID != adultID || receipt.GrantID != grantID {
			return FamilySharingCopyDispositionReceipt{}, ErrFamilySharingNotFound
		}
		return receipt, nil
	}
	return FamilySharingCopyDispositionReceipt{}, ErrFamilySharingNotFound
}

func copyDispositionMatches(
	receipt FamilySharingCopyDispositionReceipt,
	grant FamilySharingGrant,
	invitation FamilySharingInvitation,
	adultID, contentSHA256 string,
) bool {
	return receipt.ContractVersion == FamilySharingCopyDispositionContractVersion &&
		receipt.Acknowledgement == familyCopyDispositionAcknowledgement &&
		receipt.GrantID == grant.ID && receipt.InvitationID == invitation.ID &&
		receipt.SharerAdultID == grant.SharerAdultID && receipt.RecipientAdultID == adultID &&
		receipt.CompartmentID == grant.CompartmentID && receipt.ItemID == grant.ItemID &&
		receipt.ContentSHA256 == contentSHA256 && receipt.Scope == grant.Scope &&
		receipt.GrantStateAtClear == grant.State && !receipt.AcknowledgedAt.IsZero() &&
		receipt.SecureErasure == familyCopyDispositionUnverified &&
		receipt.RemoteDeletion == familyCopyDispositionUnverified
}

func copyDispositionV2Matches(
	receipt FamilySharingCopyDispositionReceipt,
	grant FamilySharingGrant,
	invitation FamilySharingInvitation,
	adultID, recipientCompartmentID string,
	itemVersion int,
	contentSHA256 string,
	reviewedRevision uint64,
	operationID string,
) bool {
	return receipt.ContractVersion == FamilySharingCopyDispositionContractVersionV2 &&
		receipt.Acknowledgement == familyCopyDispositionAcknowledgement &&
		receipt.GrantID == grant.ID && receipt.InvitationID == invitation.ID &&
		receipt.SharerAdultID == grant.SharerAdultID && receipt.RecipientAdultID == adultID &&
		receipt.CompartmentID == grant.CompartmentID && receipt.RecipientCompartmentID == recipientCompartmentID &&
		receipt.ItemID == grant.ItemID && receipt.ItemVersion == itemVersion &&
		receipt.ContentSHA256 == contentSHA256 && receipt.Scope == grant.Scope &&
		receipt.GrantStateAtClear == grant.State && receipt.ReviewedRevision == reviewedRevision &&
		receipt.OperationID == operationID && !receipt.AcknowledgedAt.IsZero() &&
		receipt.SecureErasure == familyCopyDispositionUnverified &&
		receipt.RemoteDeletion == familyCopyDispositionUnverified
}

func restoreFamilySharingCopyDispositions(
	store *FamilySharingStore,
	snapshot FamilySharingStoreSnapshot,
	minimumRevision *uint64,
) error {
	if store == nil || minimumRevision == nil {
		return ErrFamilySharingInvalid
	}
	if snapshot.Version < familySharingCopyDispositionStateVersion && len(snapshot.CopyDispositions) != 0 {
		return ErrFamilySharingInvalid
	}
	seenReceiptIDs := make(map[string]struct{}, len(snapshot.CopyDispositions))
	seenOperationIDs := make(map[string]struct{}, len(snapshot.CopyDispositions))
	for _, receipt := range snapshot.CopyDispositions {
		grant, grantOK := store.grants[receipt.GrantID]
		invitation, invitationOK := store.invitations[receipt.InvitationID]
		if !validFamilyID(receipt.ID, "fcopydisp") ||
			receipt.Acknowledgement != familyCopyDispositionAcknowledgement || !grantOK || !invitationOK ||
			receipt.RecipientAdultID != grant.RecipientAdultID || receipt.SharerAdultID != grant.SharerAdultID ||
			receipt.CompartmentID != grant.CompartmentID || receipt.ItemID != grant.ItemID ||
			receipt.GrantID != grant.ID || receipt.InvitationID != grant.InvitationID ||
			receipt.GrantStateAtClear != grant.State || receipt.AcknowledgedAt.IsZero() ||
			receipt.SecureErasure != familyCopyDispositionUnverified || receipt.RemoteDeletion != familyCopyDispositionUnverified ||
			store.copyDispositions[receipt.GrantID].GrantID != "" {
			return ErrFamilySharingInvalid
		}
		switch receipt.ContractVersion {
		case FamilySharingCopyDispositionContractVersion:
			if receipt.RecipientCompartmentID != "" || receipt.ItemVersion != 0 || receipt.ReviewedRevision != 0 || receipt.OperationID != "" ||
				receipt.Scope != grant.Scope || receipt.ContentSHA256 != invitation.ItemContentSHA256 ||
				!copyDispositionMatches(receipt, grant, invitation, grant.RecipientAdultID, invitation.ItemContentSHA256) {
				return ErrFamilySharingInvalid
			}
		case FamilySharingCopyDispositionContractVersionV2:
			recipientCompartment := store.compartments[receipt.RecipientCompartmentID]
			if snapshot.Version < familySharingCopyDispositionV2StateVersion || recipientCompartment == nil ||
				recipientCompartment.AdultID != receipt.RecipientAdultID || store.byAdult[receipt.RecipientAdultID] != receipt.RecipientCompartmentID ||
				receipt.ItemVersion != invitation.ItemVersion || receipt.ContentSHA256 != invitation.ItemContentSHA256 ||
				receipt.ReviewedRevision == 0 || receipt.ReviewedRevision >= snapshot.Revision ||
				!validFamilyID(receipt.OperationID, "fcopyop") ||
				!copyDispositionV2Matches(receipt, grant, invitation, grant.RecipientAdultID, receipt.RecipientCompartmentID,
					receipt.ItemVersion, invitation.ItemContentSHA256, receipt.ReviewedRevision, receipt.OperationID) {
				return ErrFamilySharingInvalid
			}
			if _, exists := seenOperationIDs[receipt.OperationID]; exists {
				return ErrFamilySharingInvalid
			}
			seenOperationIDs[receipt.OperationID] = struct{}{}
		default:
			return ErrFamilySharingInvalid
		}
		if _, exists := seenReceiptIDs[receipt.ID]; exists {
			return ErrFamilySharingInvalid
		}
		endedAt := grant.RevokedAt
		if grant.State == FamilySharingGrantStateSurrendered {
			endedAt = grant.SurrenderedAt
		}
		if (grant.State != "revoked" && grant.State != FamilySharingGrantStateSurrendered) || endedAt == nil || endedAt.IsZero() ||
			receipt.AcknowledgedAt.Before(*endedAt) || receipt.AcknowledgedAt.Before(grant.GrantedAt) {
			return ErrFamilySharingInvalid
		}
		store.copyDispositions[receipt.GrantID] = receipt
		seenReceiptIDs[receipt.ID] = struct{}{}
		*minimumRevision += 1
	}
	return nil
}

func validFamilySHA256(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}
