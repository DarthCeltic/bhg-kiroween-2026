package context

import (
	"math"
	"time"
)

// PreviewHouseholdExit returns redacted counts for the adult's exact current
// revision. The caller must bind confirmation to this revision with ExitAdult.
func (s *FamilySharingStore) PreviewHouseholdExit(adultID string) (FamilySharingHouseholdExitImpact, error) {
	if s == nil || !validSyntheticAdultID(adultID) {
		return FamilySharingHouseholdExitImpact{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.householdExits[adultID].AdultID != "" {
		return FamilySharingHouseholdExitImpact{}, ErrFamilySharingConflict
	}
	return s.householdExitImpactLocked(adultID, s.now().UTC())
}

// ExitAdult atomically cancels the adult's pending invitations, revokes their
// active grants and devices, and revokes every still-live device approval that
// uses their devices. The exact reviewed state revision is required. Replaying
// the same confirmed request returns its original receipt without mutation.
func (s *FamilySharingStore) ExitAdult(adultID string, reviewedRevision uint64, confirmed bool) (FamilySharingHouseholdExitReceipt, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !confirmed {
		return FamilySharingHouseholdExitReceipt{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if receipt, exited := s.householdExits[adultID]; exited {
		if receipt.ReviewedRevision != reviewedRevision {
			return FamilySharingHouseholdExitReceipt{}, ErrFamilySharingConflict
		}
		return receipt, nil
	}
	if s.revision != reviewedRevision {
		return FamilySharingHouseholdExitReceipt{}, ErrFamilySharingConflict
	}
	compartmentID := s.byAdult[adultID]
	compartment := s.compartments[compartmentID]
	if compartment == nil || compartment.AdultID != adultID {
		return FamilySharingHouseholdExitReceipt{}, ErrFamilySharingNotFound
	}

	now := s.now().UTC()
	impact, err := s.householdExitImpactLocked(adultID, now)
	if err != nil {
		return FamilySharingHouseholdExitReceipt{}, err
	}
	activeGrantCount := impact.ActiveGrants
	expiredGrantCount := impact.ExpiredGrantsClosed
	deviceCount := 0
	deviceActionCount := 0
	revisionDelta := uint64(1) // the durable, idempotent exit receipt
	for _, invitation := range s.invitations {
		if invitation.State == "pending" && invitationInvolvesAdult(invitation, adultID) {
			revisionDelta++
		}
	}
	for _, grant := range s.grants {
		if grant.State != "active" || !grantInvolvesAdult(grant, adultID) {
			continue
		}
		revisionDelta++
	}
	for _, device := range s.devices {
		if device.AdultID == adultID && device.State == "active" {
			deviceCount++
			revisionDelta++
		}
	}
	for _, approval := range s.deviceApprovals {
		if approval.AdultID != adultID || (approval.State != familyDeviceApprovalPending && approval.State != familyDeviceApprovalApproved) {
			continue
		}
		if now.Before(approval.ExpiresAt) {
			deviceActionCount++
			revisionDelta++
		}
	}
	if math.MaxUint64-s.revision < revisionDelta {
		return FamilySharingHouseholdExitReceipt{}, ErrFamilySharingLimit
	}

	for invitationID, invitation := range s.invitations {
		if invitation.State == "pending" && invitationInvolvesAdult(invitation, adultID) {
			invitation.State = FamilySharingInvitationStateCancelled
			s.invitations[invitationID] = invitation
		}
	}
	for grantID, grant := range s.grants {
		if grant.State != "active" || !grantInvolvesAdult(grant, adultID) {
			continue
		}
		if now.Before(grant.ExpiresAt) {
			grant.State = "revoked"
			revokedAt := now
			grant.RevokedAt = &revokedAt
		} else {
			// Persist expiry as a terminal state so a clock rollback cannot
			// make a formerly active grant usable after household exit.
			grant.State = "expired"
		}
		s.grants[grantID] = grant
	}
	for deviceID, device := range s.devices {
		if device.AdultID == adultID && device.State == "active" {
			device.State = "revoked"
			revokedAt := now
			device.RevokedAt = &revokedAt
			s.devices[deviceID] = device
		}
	}
	for approvalID, approval := range s.deviceApprovals {
		if approval.AdultID != adultID || (approval.State != familyDeviceApprovalPending && approval.State != familyDeviceApprovalApproved) ||
			!now.Before(approval.ExpiresAt) {
			continue
		}
		approval.State = familyDeviceApprovalRevoked
		revokedAt := now
		approval.RevokedAt = &revokedAt
		s.deviceApprovals[approvalID] = approval
	}

	receipt := FamilySharingHouseholdExitReceipt{
		AdultID: adultID, CompartmentID: compartment.ID, State: FamilySharingHouseholdExitStateExited,
		ReviewedRevision: reviewedRevision, Revision: s.revision + revisionDelta, ExitedAt: now,
		PendingInvitationsCancelled: impact.PendingInvitations,
		ActiveGrantsRevoked:         activeGrantCount, ExpiredGrantsClosed: expiredGrantCount,
		DevicesRevoked: deviceCount, DeviceActionsRevoked: deviceActionCount,
		ExpiredDeviceActions:   impact.ExpiredDeviceActions,
		CompletedDeviceActions: impact.CompletedDeviceActions,
		PrivateItemsPreserved:  len(compartment.Items),
		RecipientCopies:        FamilySharingHouseholdExitCopiesMayRemain,
		DeletionStatus:         FamilySharingHouseholdExitDeletionNotPerformed,
		SecureErasureStatus:    FamilySharingHouseholdExitSecureErasureNotClaimed,
	}
	s.householdExits[adultID] = receipt
	s.revision += revisionDelta
	return receipt, nil
}

// ReadHouseholdExitReceipt returns the adult's redacted, immutable exit receipt.
func (s *FamilySharingStore) ReadHouseholdExitReceipt(adultID string) (FamilySharingHouseholdExitReceipt, error) {
	if s == nil || !validSyntheticAdultID(adultID) {
		return FamilySharingHouseholdExitReceipt{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	receipt, ok := s.householdExits[adultID]
	if !ok {
		return FamilySharingHouseholdExitReceipt{}, ErrFamilySharingNotFound
	}
	return receipt, nil
}

func (s *FamilySharingStore) householdExitImpactLocked(adultID string, now time.Time) (FamilySharingHouseholdExitImpact, error) {
	compartment := s.compartments[s.byAdult[adultID]]
	if compartment == nil || compartment.AdultID != adultID {
		return FamilySharingHouseholdExitImpact{}, ErrFamilySharingNotFound
	}
	impact := FamilySharingHouseholdExitImpact{
		AdultID: adultID, CompartmentID: compartment.ID, Revision: s.revision,
		PrivateItemsPreserved: len(compartment.Items),
		RecipientCopies:       FamilySharingHouseholdExitCopiesMayRemain,
		DeletionStatus:        FamilySharingHouseholdExitDeletionNotPerformed,
		SecureErasureStatus:   FamilySharingHouseholdExitSecureErasureNotClaimed,
	}
	for _, invitation := range s.invitations {
		if invitation.State == "pending" && invitationInvolvesAdult(invitation, adultID) {
			impact.PendingInvitations++
		}
	}
	for _, grant := range s.grants {
		if grant.State != "active" || !grantInvolvesAdult(grant, adultID) {
			continue
		}
		if now.Before(grant.ExpiresAt) {
			impact.ActiveGrants++
		} else {
			impact.ExpiredGrantsClosed++
		}
	}
	for _, device := range s.devices {
		if device.AdultID == adultID && device.State == "active" {
			impact.ActiveDevices++
		}
	}
	for _, approval := range s.deviceApprovals {
		if approval.AdultID != adultID {
			continue
		}
		switch approval.State {
		case familyDeviceApprovalPending, familyDeviceApprovalApproved:
			if now.Before(approval.ExpiresAt) {
				impact.LiveDeviceActions++
			} else {
				impact.ExpiredDeviceActions++
			}
		case familyDeviceApprovalConsumed:
			impact.CompletedDeviceActions++
		}
	}
	return impact, nil
}

func invitationInvolvesAdult(invitation FamilySharingInvitation, adultID string) bool {
	return invitation.SharerAdultID == adultID || invitation.RecipientAdultID == adultID
}

func grantInvolvesAdult(grant FamilySharingGrant, adultID string) bool {
	return grant.SharerAdultID == adultID || grant.RecipientAdultID == adultID
}

func restoreFamilySharingHouseholdExits(store *FamilySharingStore, snapshot FamilySharingStoreSnapshot, minimumRevision *uint64) error {
	if snapshot.Version < familySharingHouseholdExitStateVersion {
		return nil
	}
	for _, receipt := range snapshot.HouseholdExits {
		compartment := store.compartments[receipt.CompartmentID]
		if !validSyntheticAdultID(receipt.AdultID) || compartment == nil || compartment.AdultID != receipt.AdultID ||
			receipt.State != FamilySharingHouseholdExitStateExited || receipt.ReviewedRevision == 0 || receipt.Revision <= receipt.ReviewedRevision ||
			receipt.Revision > snapshot.Revision || receipt.ExitedAt.IsZero() || receipt.PrivateItemsPreserved < 0 ||
			receipt.PrivateItemsPreserved > len(compartment.Items) || receipt.PendingInvitationsCancelled < 0 || receipt.PendingInvitationsCancelled > maxFamilyInvitations ||
			receipt.ActiveGrantsRevoked < 0 || receipt.ActiveGrantsRevoked > maxFamilyInvitations || receipt.ExpiredGrantsClosed < 0 || receipt.ExpiredGrantsClosed > maxFamilyInvitations ||
			receipt.DevicesRevoked < 0 || receipt.DevicesRevoked > maxFamilyDevicesPerAdult || receipt.DeviceActionsRevoked < 0 || receipt.DeviceActionsRevoked > maxFamilyDeviceApprovals ||
			receipt.ExpiredDeviceActions < 0 || receipt.ExpiredDeviceActions > maxFamilyDeviceApprovals || receipt.CompletedDeviceActions < 0 || receipt.CompletedDeviceActions > maxFamilyDeviceApprovals ||
			receipt.RecipientCopies != FamilySharingHouseholdExitCopiesMayRemain || receipt.DeletionStatus != FamilySharingHouseholdExitDeletionNotPerformed ||
			receipt.SecureErasureStatus != FamilySharingHouseholdExitSecureErasureNotClaimed || store.householdExits[receipt.AdultID].AdultID != "" {
			return ErrFamilySharingInvalid
		}
		for _, invitation := range store.invitations {
			if invitation.State == "pending" && invitationInvolvesAdult(invitation, receipt.AdultID) {
				return ErrFamilySharingInvalid
			}
		}
		for _, grant := range store.grants {
			if grant.State == "active" && grantInvolvesAdult(grant, receipt.AdultID) {
				return ErrFamilySharingInvalid
			}
		}
		for _, device := range store.devices {
			if device.AdultID == receipt.AdultID && device.State != "revoked" {
				return ErrFamilySharingInvalid
			}
		}
		for _, approval := range store.deviceApprovals {
			if approval.AdultID == receipt.AdultID && (approval.State == familyDeviceApprovalPending || approval.State == familyDeviceApprovalApproved) &&
				approval.ExpiresAt.After(receipt.ExitedAt) {
				return ErrFamilySharingInvalid
			}
		}
		store.householdExits[receipt.AdultID] = receipt
		*minimumRevision = *minimumRevision + 1
	}
	return nil
}
