package context

import (
	"slices"
	"sort"
	"time"
)

// FamilyItemForgetPreview binds one owner's exact item and every family
// reference that will leave the active store. It contains no body or quote.
type FamilyItemForgetPreview struct {
	AdultID                 string    `json:"adult_id"`
	CompartmentID           string    `json:"compartment_id"`
	ItemID                  string    `json:"item_id"`
	ItemTitle               string    `json:"item_title"`
	ItemVersion             int       `json:"item_version"`
	ItemCreatedAt           time.Time `json:"item_created_at"`
	ItemContentSHA256       string    `json:"item_content_sha256"`
	ItemCitationSHA256      string    `json:"item_citation_sha256"`
	FamilyRevision          uint64    `json:"family_revision"`
	ActiveGrantIDs          []string  `json:"active_grant_ids"`
	PendingInvitationIDs    []string  `json:"pending_invitation_ids"`
	LinkedInvitationIDs     []string  `json:"linked_invitation_ids"`
	LinkedGrantIDs          []string  `json:"linked_grant_ids"`
	CopyDispositionGrantIDs []string  `json:"copy_disposition_grant_ids"`
}

// FamilyItemForgetResult reports logical removal from the active family
// store. It does not represent backup or recipient-copy deletion.
type FamilyItemForgetResult struct {
	AdultID                   string   `json:"adult_id"`
	CompartmentID             string   `json:"compartment_id"`
	ItemID                    string   `json:"item_id"`
	FamilyRevision            uint64   `json:"family_revision"`
	ClosedInvitationIDs       []string `json:"closed_invitation_ids"`
	ClosedGrantIDs            []string `json:"closed_grant_ids"`
	RemovedCopyDispositionIDs []string `json:"removed_copy_disposition_grant_ids"`
}

// PreviewItemForget returns the exact owner/compartment/item binding and the
// metadata that would be removed. Device history with replay or approval
// meaning blocks this action instead of silently invalidating its records.
func (s *FamilySharingStore) PreviewItemForget(adultID, compartmentID, itemID string) (FamilyItemForgetPreview, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(compartmentID, "fcomp") || !validFamilyID(itemID, "fitem") {
		return FamilyItemForgetPreview{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.previewItemForgetLocked(adultID, compartmentID, itemID)
}

func (s *FamilySharingStore) previewItemForgetLocked(adultID, compartmentID, itemID string) (FamilyItemForgetPreview, error) {
	compartment := s.compartments[compartmentID]
	if compartment == nil {
		return FamilyItemForgetPreview{}, ErrFamilySharingNotFound
	}
	if compartment.AdultID != adultID || s.byAdult[adultID] != compartmentID {
		return FamilyItemForgetPreview{}, ErrFamilySharingAccessDenied
	}
	item, exists := compartment.Items[itemID]
	if !exists {
		return FamilyItemForgetPreview{}, ErrFamilySharingNotFound
	}
	for _, device := range s.devices {
		if device.AdultID == adultID {
			return FamilyItemForgetPreview{}, ErrFamilySharingConflict
		}
	}
	for _, receipt := range s.deviceAckReceipts {
		if receipt.AdultID == adultID {
			return FamilyItemForgetPreview{}, ErrFamilySharingConflict
		}
	}
	for _, operation := range s.deviceOps {
		if operation.AdultID == adultID && (operation.ItemID == itemID || operation.Item.ID == itemID) {
			return FamilyItemForgetPreview{}, ErrFamilySharingConflict
		}
	}
	for _, approval := range s.deviceApprovals {
		if approval.AdultID == adultID && approval.ItemID == itemID {
			return FamilyItemForgetPreview{}, ErrFamilySharingConflict
		}
	}
	createEvents := 0
	for _, event := range s.deviceEvents {
		if event.AdultID != adultID || event.Item.ID != itemID {
			continue
		}
		if event.DeviceID != "" || event.OperationID != "" || event.Item.Version != 1 || !event.Item.CreatedAt.Equal(item.CreatedAt) {
			return FamilyItemForgetPreview{}, ErrFamilySharingConflict
		}
		createEvents++
	}
	if createEvents != 1 {
		return FamilyItemForgetPreview{}, ErrFamilySharingConflict
	}
	preview := FamilyItemForgetPreview{
		AdultID: adultID, CompartmentID: compartmentID, ItemID: itemID, ItemTitle: item.Title,
		ItemVersion: item.Version, ItemCreatedAt: item.CreatedAt,
		ItemContentSHA256: item.ContentSHA256, ItemCitationSHA256: item.CitationSHA256,
		FamilyRevision: s.revision,
		ActiveGrantIDs: make([]string, 0), PendingInvitationIDs: make([]string, 0),
		LinkedInvitationIDs: make([]string, 0), LinkedGrantIDs: make([]string, 0),
		CopyDispositionGrantIDs: make([]string, 0),
	}
	now := s.now().UTC()
	for _, invitation := range s.invitations {
		if invitation.CompartmentID != compartmentID || invitation.ItemID != itemID {
			continue
		}
		preview.LinkedInvitationIDs = append(preview.LinkedInvitationIDs, invitation.ID)
		if invitation.State == "pending" && now.Before(invitation.ExpiresAt) {
			preview.PendingInvitationIDs = append(preview.PendingInvitationIDs, invitation.ID)
		}
	}
	for _, grant := range s.grants {
		if grant.CompartmentID != compartmentID || grant.ItemID != itemID {
			continue
		}
		preview.LinkedGrantIDs = append(preview.LinkedGrantIDs, grant.ID)
		if stateFamilyGrant(grant, now).State == "active" {
			preview.ActiveGrantIDs = append(preview.ActiveGrantIDs, grant.ID)
		}
		if _, exists := s.copyDispositions[grant.ID]; exists {
			preview.CopyDispositionGrantIDs = append(preview.CopyDispositionGrantIDs, grant.ID)
		}
	}
	sort.Strings(preview.ActiveGrantIDs)
	sort.Strings(preview.PendingInvitationIDs)
	sort.Strings(preview.LinkedInvitationIDs)
	sort.Strings(preview.LinkedGrantIDs)
	sort.Strings(preview.CopyDispositionGrantIDs)
	return preview, nil
}

// ForgetItem removes the selected item and its exact family metadata only
// after the owner has closed live recipient access and reviewed this revision.
func (s *FamilySharingStore) ForgetItem(reviewed FamilyItemForgetPreview, confirmed bool) (FamilyItemForgetResult, error) {
	if s == nil || !confirmed || !validSyntheticAdultID(reviewed.AdultID) ||
		!validFamilyID(reviewed.CompartmentID, "fcomp") || !validFamilyID(reviewed.ItemID, "fitem") {
		return FamilyItemForgetResult{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.previewItemForgetLocked(reviewed.AdultID, reviewed.CompartmentID, reviewed.ItemID)
	if err != nil {
		return FamilyItemForgetResult{}, err
	}
	if !sameFamilyItemForgetPreview(current, reviewed) || len(current.ActiveGrantIDs) != 0 || len(current.PendingInvitationIDs) != 0 {
		return FamilyItemForgetResult{}, ErrFamilySharingConflict
	}
	for _, id := range current.CopyDispositionGrantIDs {
		delete(s.copyDispositions, id)
	}
	for _, id := range current.LinkedGrantIDs {
		delete(s.grants, id)
	}
	for _, id := range current.LinkedInvitationIDs {
		delete(s.invitations, id)
	}
	for index, event := range s.deviceEvents {
		if event.AdultID == current.AdultID && event.Item.ID == current.ItemID {
			s.deviceEvents[index].Item = FamilySharingItem{}
			s.deviceEvents[index].ForgottenItemID = current.ItemID
		}
	}
	delete(s.compartments[current.CompartmentID].Items, current.ItemID)
	s.revision++
	return FamilyItemForgetResult{
		AdultID: current.AdultID, CompartmentID: current.CompartmentID, ItemID: current.ItemID,
		FamilyRevision: s.revision, ClosedInvitationIDs: current.LinkedInvitationIDs,
		ClosedGrantIDs: current.LinkedGrantIDs, RemovedCopyDispositionIDs: current.CopyDispositionGrantIDs,
	}, nil
}

func sameFamilyItemForgetPreview(left, right FamilyItemForgetPreview) bool {
	return left.AdultID == right.AdultID && left.CompartmentID == right.CompartmentID &&
		left.ItemID == right.ItemID && left.ItemTitle == right.ItemTitle &&
		left.ItemVersion == right.ItemVersion && left.ItemCreatedAt.Equal(right.ItemCreatedAt) &&
		left.ItemContentSHA256 == right.ItemContentSHA256 && left.ItemCitationSHA256 == right.ItemCitationSHA256 &&
		left.FamilyRevision == right.FamilyRevision &&
		slices.Equal(left.ActiveGrantIDs, right.ActiveGrantIDs) &&
		slices.Equal(left.PendingInvitationIDs, right.PendingInvitationIDs) &&
		slices.Equal(left.LinkedInvitationIDs, right.LinkedInvitationIDs) &&
		slices.Equal(left.LinkedGrantIDs, right.LinkedGrantIDs) &&
		slices.Equal(left.CopyDispositionGrantIDs, right.CopyDispositionGrantIDs)
}
