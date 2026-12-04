package context

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strings"
	"time"
)

const (
	FamilyDeviceApprovalContractVersion = "bhg.family-device-approval.v1"
	FamilyDeviceApprovalLifetime        = 2 * time.Minute
	maxFamilyDeviceApprovals            = 256
	familyDeviceApprovalPending         = "pending"
	familyDeviceApprovalApproved        = "approved"
	familyDeviceApprovalRevoked         = "revoked"
	familyDeviceApprovalConsumed        = "consumed"
	familyDeviceApprovalExpired         = "expired"
)

// FamilyDeviceActionApproval binds a synthetic two-device approval rehearsal
// to one item, one base version, one exact replacement, and one sync operation.
// Device IDs are records only; they are not credentials or proof of possession.
type FamilyDeviceActionApproval struct {
	ID                    string                  `json:"id"`
	AdultID               string                  `json:"adult_id"`
	RequesterDeviceID     string                  `json:"requester_device_id"`
	ApproverDeviceID      string                  `json:"approver_device_id"`
	OperationID           string                  `json:"operation_id"`
	ItemID                string                  `json:"item_id"`
	BaseVersion           int                     `json:"base_version"`
	ExpectedContentSHA256 string                  `json:"expected_content_sha256"`
	ProposedTitle         string                  `json:"proposed_title"`
	ProposedBody          string                  `json:"proposed_body"`
	ActionSHA256          string                  `json:"action_sha256"`
	State                 string                  `json:"state"`
	CreatedAt             time.Time               `json:"created_at"`
	ExpiresAt             time.Time               `json:"expires_at"`
	ApprovedAt            *time.Time              `json:"approved_at,omitempty"`
	RevokedAt             *time.Time              `json:"revoked_at,omitempty"`
	ConsumedAt            *time.Time              `json:"consumed_at,omitempty"`
	Result                *FamilyDeviceSyncResult `json:"result,omitempty"`
}

// FamilyDeviceActionApprovalRequest contains the exact action to be shown to
// the second synthetic device before it can be approved.
type FamilyDeviceActionApprovalRequest struct {
	RequesterDeviceID string `json:"requester_device_id"`
	ApproverDeviceID  string `json:"approver_device_id"`
	OperationID       string `json:"operation_id"`
	ItemID            string `json:"item_id"`
	BaseVersion       int    `json:"base_version"`
	Title             string `json:"title"`
	Body              string `json:"body"`
}

// PrepareDeviceActionApproval records a two-minute synthetic approval
// challenge for exactly one existing Passport item version and replacement.
func (s *FamilySharingStore) PrepareDeviceActionApproval(adultID string, request FamilyDeviceActionApprovalRequest, confirmed bool) (FamilyDeviceActionApproval, error) {
	request.Title = strings.TrimSpace(request.Title)
	request.Body = strings.TrimSpace(request.Body)
	if s == nil || !validSyntheticAdultID(adultID) || !confirmed ||
		!validFamilyID(request.RequesterDeviceID, "fdevice") || !validFamilyID(request.ApproverDeviceID, "fdevice") ||
		request.RequesterDeviceID == request.ApproverDeviceID || !validFamilyID(request.OperationID, "fsyncop") ||
		!validFamilyID(request.ItemID, "fitem") || request.BaseVersion < 1 ||
		!validFamilySharingText(request.Title, maxFamilyTitleRunes, false) || !validFamilySharingText(request.Body, maxFamilyBodyRunes, true) {
		return FamilyDeviceActionApproval{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.householdExits[adultID].AdultID != "" {
		return FamilyDeviceActionApproval{}, ErrFamilySharingAccessDenied
	}

	requester, requesterOK := s.devices[request.RequesterDeviceID]
	approver, approverOK := s.devices[request.ApproverDeviceID]
	if !requesterOK || !approverOK {
		return FamilyDeviceActionApproval{}, ErrFamilyDeviceNotFound
	}
	if requester.AdultID != adultID || approver.AdultID != adultID || requester.CompartmentID != approver.CompartmentID {
		return FamilyDeviceActionApproval{}, ErrFamilySharingAccessDenied
	}
	if requester.State != "active" || approver.State != "active" {
		return FamilyDeviceActionApproval{}, ErrFamilyDeviceRevoked
	}
	compartment := s.compartments[requester.CompartmentID]
	if compartment == nil || compartment.AdultID != adultID {
		return FamilyDeviceActionApproval{}, ErrFamilySharingConflict
	}
	item, exists := compartment.Items[request.ItemID]
	if !exists {
		for _, other := range s.compartments {
			if _, found := other.Items[request.ItemID]; found {
				return FamilyDeviceActionApproval{}, ErrFamilySharingAccessDenied
			}
		}
		return FamilyDeviceActionApproval{}, ErrFamilySharingNotFound
	}
	for _, previous := range s.deviceApprovals {
		if previous.OperationID == request.OperationID {
			sameRequest := previous.AdultID == adultID && previous.RequesterDeviceID == request.RequesterDeviceID &&
				previous.ApproverDeviceID == request.ApproverDeviceID && previous.ItemID == request.ItemID &&
				previous.BaseVersion == request.BaseVersion && previous.ProposedTitle == request.Title && previous.ProposedBody == request.Body
			if !sameRequest {
				return FamilyDeviceActionApproval{}, ErrFamilySharingConflict
			}
			return stateFamilyDeviceActionApproval(previous, s.now()), nil
		}
	}
	if item.Version != request.BaseVersion {
		return FamilyDeviceActionApproval{}, ErrFamilyDeviceSyncConflict
	}
	if _, exists := s.deviceOps[request.OperationID]; exists {
		return FamilyDeviceActionApproval{}, ErrFamilySharingConflict
	}
	if len(s.deviceApprovals) >= maxFamilyDeviceApprovals || s.revision == math.MaxUint64 {
		return FamilyDeviceActionApproval{}, ErrFamilySharingLimit
	}
	id, err := randomID("fapproval")
	if err != nil {
		return FamilyDeviceActionApproval{}, err
	}
	now := s.now().UTC()
	approval := FamilyDeviceActionApproval{
		ID: id, AdultID: adultID, RequesterDeviceID: requester.ID, ApproverDeviceID: approver.ID,
		OperationID: request.OperationID, ItemID: item.ID, BaseVersion: item.Version,
		ExpectedContentSHA256: item.ContentSHA256, ProposedTitle: request.Title, ProposedBody: request.Body,
		State: familyDeviceApprovalPending, CreatedAt: now, ExpiresAt: now.Add(FamilyDeviceApprovalLifetime),
	}
	approval.ActionSHA256 = familyDeviceApprovalDigest(approval)
	s.deviceApprovals[approval.ID] = approval
	s.revision++
	return cloneFamilyDeviceActionApproval(approval), nil
}

// ReadDeviceActionApproval returns only a challenge owned by the authenticated
// synthetic adult. Expiry is derived from the injected store clock.
func (s *FamilySharingStore) ReadDeviceActionApproval(adultID, approvalID string) (FamilyDeviceActionApproval, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(approvalID, "fapproval") {
		return FamilyDeviceActionApproval{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	approval, ok := s.deviceApprovals[approvalID]
	if !ok {
		return FamilyDeviceActionApproval{}, ErrFamilySharingNotFound
	}
	if approval.AdultID != adultID {
		return FamilyDeviceActionApproval{}, ErrFamilySharingAccessDenied
	}
	return stateFamilyDeviceActionApproval(approval, s.now()), nil
}

// ReadDeviceActionApprovalByOperation resolves one exact synthetic operation
// for the authenticated adult. The operation ID is a lookup handle, not
// authority; another adult receives the same not-found result as an unknown
// operation so the endpoint does not disclose whether it exists.
func (s *FamilySharingStore) ReadDeviceActionApprovalByOperation(adultID, operationID string) (FamilyDeviceActionApproval, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(operationID, "fsyncop") {
		return FamilyDeviceActionApproval{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, approval := range s.deviceApprovals {
		if approval.OperationID != operationID {
			continue
		}
		if approval.AdultID != adultID {
			return FamilyDeviceActionApproval{}, ErrFamilySharingNotFound
		}
		return stateFamilyDeviceActionApproval(approval, s.now()), nil
	}
	return FamilyDeviceActionApproval{}, ErrFamilySharingNotFound
}

// ApproveDeviceAction records the designated synthetic approver's explicit
// confirmation after rechecking the exact base item version and digest.
func (s *FamilySharingStore) ApproveDeviceAction(adultID, approvalID, approverDeviceID, actionSHA256 string, confirmed bool) (FamilyDeviceActionApproval, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(approvalID, "fapproval") ||
		!validFamilyID(approverDeviceID, "fdevice") || !validFamilyDigest(actionSHA256) || !confirmed {
		return FamilyDeviceActionApproval{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approval, ok := s.deviceApprovals[approvalID]
	if !ok {
		return FamilyDeviceActionApproval{}, ErrFamilySharingNotFound
	}
	if approval.AdultID != adultID {
		return FamilyDeviceActionApproval{}, ErrFamilySharingAccessDenied
	}
	if actionSHA256 != approval.ActionSHA256 {
		return FamilyDeviceActionApproval{}, ErrFamilySharingConflict
	}
	if !s.now().Before(approval.ExpiresAt) {
		return FamilyDeviceActionApproval{}, ErrFamilySharingExpired
	}
	if approval.State == familyDeviceApprovalApproved && approval.ApproverDeviceID == approverDeviceID {
		if _, _, err := s.activeApprovalDevicesLocked(approval); err != nil {
			return FamilyDeviceActionApproval{}, err
		}
		if err := s.currentApprovalItemLocked(approval); err != nil {
			return FamilyDeviceActionApproval{}, err
		}
		return cloneFamilyDeviceActionApproval(approval), nil
	}
	if approval.State != familyDeviceApprovalPending {
		return FamilyDeviceActionApproval{}, ErrFamilySharingConflict
	}
	if approverDeviceID != approval.ApproverDeviceID {
		return FamilyDeviceActionApproval{}, ErrFamilySharingAccessDenied
	}
	if _, _, err := s.activeApprovalDevicesLocked(approval); err != nil {
		return FamilyDeviceActionApproval{}, err
	}
	if err := s.currentApprovalItemLocked(approval); err != nil {
		return FamilyDeviceActionApproval{}, err
	}
	if s.revision == math.MaxUint64 {
		return FamilyDeviceActionApproval{}, ErrFamilySharingLimit
	}
	now := s.now().UTC()
	approval.State = familyDeviceApprovalApproved
	approval.ApprovedAt = &now
	s.deviceApprovals[approval.ID] = approval
	s.revision++
	return cloneFamilyDeviceActionApproval(approval), nil
}

// RevokeDeviceActionApproval cancels one still-live challenge. Either exact
// participant can revoke it; the action digest must match the reviewed card.
func (s *FamilySharingStore) RevokeDeviceActionApproval(adultID, approvalID, actorDeviceID, actionSHA256 string, confirmed bool) (FamilyDeviceActionApproval, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(approvalID, "fapproval") ||
		!validFamilyID(actorDeviceID, "fdevice") || !validFamilyDigest(actionSHA256) || !confirmed {
		return FamilyDeviceActionApproval{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approval, ok := s.deviceApprovals[approvalID]
	if !ok {
		return FamilyDeviceActionApproval{}, ErrFamilySharingNotFound
	}
	if approval.AdultID != adultID {
		return FamilyDeviceActionApproval{}, ErrFamilySharingAccessDenied
	}
	if actionSHA256 != approval.ActionSHA256 {
		return FamilyDeviceActionApproval{}, ErrFamilySharingConflict
	}
	if actorDeviceID != approval.RequesterDeviceID && actorDeviceID != approval.ApproverDeviceID {
		return FamilyDeviceActionApproval{}, ErrFamilySharingAccessDenied
	}
	if approval.State == familyDeviceApprovalRevoked {
		return cloneFamilyDeviceActionApproval(approval), nil
	}
	if !s.now().Before(approval.ExpiresAt) {
		return FamilyDeviceActionApproval{}, ErrFamilySharingExpired
	}
	if approval.State != familyDeviceApprovalPending && approval.State != familyDeviceApprovalApproved {
		return FamilyDeviceActionApproval{}, ErrFamilySharingConflict
	}
	if _, _, err := s.activeApprovalDevicesLocked(approval); err != nil {
		return FamilyDeviceActionApproval{}, err
	}
	if s.revision == math.MaxUint64 {
		return FamilyDeviceActionApproval{}, ErrFamilySharingLimit
	}
	now := s.now().UTC()
	approval.State = familyDeviceApprovalRevoked
	approval.RevokedAt = &now
	s.deviceApprovals[approval.ID] = approval
	s.revision++
	return cloneFamilyDeviceActionApproval(approval), nil
}

// ExecuteDeviceActionApproval consumes an approved exact action and its
// reserved sync operation under the same lock. No local offline queue exists.
func (s *FamilySharingStore) ExecuteDeviceActionApproval(adultID, approvalID, requesterDeviceID, actionSHA256 string, confirmed bool) (FamilyDeviceSyncResult, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(approvalID, "fapproval") ||
		!validFamilyID(requesterDeviceID, "fdevice") || !validFamilyDigest(actionSHA256) || !confirmed {
		return FamilyDeviceSyncResult{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approval, ok := s.deviceApprovals[approvalID]
	if !ok {
		return FamilyDeviceSyncResult{}, ErrFamilySharingNotFound
	}
	if approval.AdultID != adultID {
		return FamilyDeviceSyncResult{}, ErrFamilySharingAccessDenied
	}
	if requesterDeviceID != approval.RequesterDeviceID || actionSHA256 != approval.ActionSHA256 {
		return FamilyDeviceSyncResult{}, ErrFamilySharingAccessDenied
	}
	if approval.State == familyDeviceApprovalRevoked {
		return FamilyDeviceSyncResult{}, ErrFamilyDeviceRevoked
	}
	if approval.State == familyDeviceApprovalConsumed {
		if _, _, err := s.activeApprovalDevicesLocked(approval); err != nil {
			return FamilyDeviceSyncResult{}, err
		}
		if approval.Result == nil {
			return FamilyDeviceSyncResult{}, ErrFamilySharingInvalid
		}
		result := *approval.Result
		result.Replayed = true
		return result, nil
	}
	if !s.now().Before(approval.ExpiresAt) {
		return FamilyDeviceSyncResult{}, ErrFamilySharingExpired
	}
	if approval.State != familyDeviceApprovalApproved {
		return FamilyDeviceSyncResult{}, ErrFamilySharingConflict
	}
	if _, _, err := s.activeApprovalDevicesLocked(approval); err != nil {
		return FamilyDeviceSyncResult{}, err
	}
	if err := s.currentApprovalItemLocked(approval); err != nil {
		return FamilyDeviceSyncResult{}, err
	}
	if math.MaxUint64-s.revision < 2 {
		return FamilyDeviceSyncResult{}, ErrFamilySharingLimit
	}
	result, err := s.syncDeviceItemLocked(adultID, approval.RequesterDeviceID, approval.OperationID, approval.ItemID,
		approval.BaseVersion, approval.ProposedTitle, approval.ProposedBody, approval.ID)
	if err != nil {
		return FamilyDeviceSyncResult{}, err
	}
	now := s.now().UTC()
	approval.State = familyDeviceApprovalConsumed
	approval.ConsumedAt = &now
	approval.Result = &result
	s.deviceApprovals[approval.ID] = approval
	s.revision++
	return result, nil
}

func (s *FamilySharingStore) activeApprovalDevicesLocked(approval FamilyDeviceActionApproval) (FamilySharingDevice, FamilySharingDevice, error) {
	requester, requesterOK := s.devices[approval.RequesterDeviceID]
	approver, approverOK := s.devices[approval.ApproverDeviceID]
	if !requesterOK || !approverOK {
		return FamilySharingDevice{}, FamilySharingDevice{}, ErrFamilyDeviceNotFound
	}
	if requester.AdultID != approval.AdultID || approver.AdultID != approval.AdultID ||
		requester.CompartmentID != approver.CompartmentID || requester.CompartmentID == "" {
		return FamilySharingDevice{}, FamilySharingDevice{}, ErrFamilySharingAccessDenied
	}
	if requester.State != "active" || approver.State != "active" {
		return FamilySharingDevice{}, FamilySharingDevice{}, ErrFamilyDeviceRevoked
	}
	return requester, approver, nil
}

func (s *FamilySharingStore) currentApprovalItemLocked(approval FamilyDeviceActionApproval) error {
	compartment := s.compartments[s.devices[approval.RequesterDeviceID].CompartmentID]
	item, exists := compartmentItem(compartment, approval.ItemID)
	if !exists || item.Version != approval.BaseVersion || item.ContentSHA256 != approval.ExpectedContentSHA256 {
		return ErrFamilyDeviceSyncConflict
	}
	return nil
}

func familyDeviceApprovalDigest(approval FamilyDeviceActionApproval) string {
	payload, _ := json.Marshal(struct {
		AdultID               string `json:"adult_id"`
		RequesterDeviceID     string `json:"requester_device_id"`
		ApproverDeviceID      string `json:"approver_device_id"`
		OperationID           string `json:"operation_id"`
		ItemID                string `json:"item_id"`
		BaseVersion           int    `json:"base_version"`
		ExpectedContentSHA256 string `json:"expected_content_sha256"`
		Title                 string `json:"title"`
		Body                  string `json:"body"`
	}{approval.AdultID, approval.RequesterDeviceID, approval.ApproverDeviceID, approval.OperationID,
		approval.ItemID, approval.BaseVersion, approval.ExpectedContentSHA256, approval.ProposedTitle, approval.ProposedBody})
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}

func stateFamilyDeviceActionApproval(approval FamilyDeviceActionApproval, now time.Time) FamilyDeviceActionApproval {
	approval = cloneFamilyDeviceActionApproval(approval)
	if (approval.State == familyDeviceApprovalPending || approval.State == familyDeviceApprovalApproved) && !now.Before(approval.ExpiresAt) {
		approval.State = familyDeviceApprovalExpired
	}
	return approval
}

func cloneFamilyDeviceActionApproval(approval FamilyDeviceActionApproval) FamilyDeviceActionApproval {
	if approval.ApprovedAt != nil {
		approvedAt := *approval.ApprovedAt
		approval.ApprovedAt = &approvedAt
	}
	if approval.RevokedAt != nil {
		revokedAt := *approval.RevokedAt
		approval.RevokedAt = &revokedAt
	}
	if approval.ConsumedAt != nil {
		consumedAt := *approval.ConsumedAt
		approval.ConsumedAt = &consumedAt
	}
	if approval.Result != nil {
		result := *approval.Result
		approval.Result = &result
	}
	return approval
}

func restoreFamilyDeviceApprovals(store *FamilySharingStore, snapshot FamilySharingStoreSnapshot, minimumRevision *uint64) error {
	if snapshot.DeviceApprovalVersion == 0 {
		return nil
	}
	if len(snapshot.DeviceApprovals) > maxFamilyDeviceApprovals {
		return ErrFamilySharingInvalid
	}
	operationIDs := make(map[string]struct{}, len(snapshot.DeviceApprovals))
	for _, approval := range snapshot.DeviceApprovals {
		requester, requesterOK := store.devices[approval.RequesterDeviceID]
		approver, approverOK := store.devices[approval.ApproverDeviceID]
		compartment := store.compartments[requester.CompartmentID]
		item, itemOK := compartmentItem(compartment, approval.ItemID)
		if !validFamilyID(approval.ID, "fapproval") || !validSyntheticAdultID(approval.AdultID) ||
			!requesterOK || !approverOK || approval.RequesterDeviceID == approval.ApproverDeviceID ||
			requester.AdultID != approval.AdultID || approver.AdultID != approval.AdultID || requester.CompartmentID != approver.CompartmentID ||
			compartment == nil || compartment.AdultID != approval.AdultID || !itemOK ||
			!validFamilyID(approval.OperationID, "fsyncop") || !validFamilyID(approval.ItemID, "fitem") || approval.BaseVersion < 1 ||
			!validFamilyDigest(approval.ExpectedContentSHA256) || !validFamilySharingText(approval.ProposedTitle, maxFamilyTitleRunes, false) ||
			!validFamilySharingText(approval.ProposedBody, maxFamilyBodyRunes, true) || !validFamilyDigest(approval.ActionSHA256) ||
			approval.ActionSHA256 != familyDeviceApprovalDigest(approval) || approval.CreatedAt.IsZero() || approval.ExpiresAt.IsZero() ||
			!approval.ExpiresAt.Equal(approval.CreatedAt.Add(FamilyDeviceApprovalLifetime)) || store.deviceApprovals[approval.ID].ID != "" {
			return ErrFamilySharingInvalid
		}
		if _, duplicateOperation := operationIDs[approval.OperationID]; duplicateOperation {
			return ErrFamilySharingInvalid
		}
		operationIDs[approval.OperationID] = struct{}{}
		operation, operationExists := store.deviceOps[approval.OperationID]
		if approval.State != familyDeviceApprovalConsumed && operationExists {
			return ErrFamilySharingInvalid
		}
		if item.Version < approval.BaseVersion || !hasFamilyDeviceItemVersion(store, approval.AdultID, approval.ItemID, approval.BaseVersion, approval.ExpectedContentSHA256) {
			return ErrFamilySharingInvalid
		}
		if approval.State == familyDeviceApprovalConsumed && (item.ID != approval.ItemID || item.Version < approval.BaseVersion+1) {
			return ErrFamilySharingInvalid
		}
		if (approval.State == familyDeviceApprovalPending || approval.State == familyDeviceApprovalApproved) &&
			((requester.State == "revoked" && requester.RevokedAt.Before(approval.ExpiresAt)) ||
				(approver.State == "revoked" && approver.RevokedAt.Before(approval.ExpiresAt))) {
			return ErrFamilySharingInvalid
		}
		switch approval.State {
		case familyDeviceApprovalPending:
			if approval.ApprovedAt != nil || approval.RevokedAt != nil || approval.ConsumedAt != nil || approval.Result != nil {
				return ErrFamilySharingInvalid
			}
		case familyDeviceApprovalApproved:
			if approval.ApprovedAt == nil || approval.ApprovedAt.Before(approval.CreatedAt) || !approval.ApprovedAt.Before(approval.ExpiresAt) ||
				approval.RevokedAt != nil || approval.ConsumedAt != nil || approval.Result != nil {
				return ErrFamilySharingInvalid
			}
		case familyDeviceApprovalRevoked:
			if approval.RevokedAt == nil || approval.RevokedAt.Before(approval.CreatedAt) || !approval.RevokedAt.Before(approval.ExpiresAt) || approval.ConsumedAt != nil || approval.Result != nil ||
				approval.ApprovedAt != nil && (approval.ApprovedAt.Before(approval.CreatedAt) || approval.ApprovedAt.After(*approval.RevokedAt)) {
				return ErrFamilySharingInvalid
			}
		case familyDeviceApprovalConsumed:
			if approval.ApprovedAt == nil || approval.ConsumedAt == nil || approval.Result == nil || approval.RevokedAt != nil || !operationExists ||
				approval.ApprovedAt.Before(approval.CreatedAt) || !approval.ApprovedAt.Before(approval.ExpiresAt) ||
				approval.ConsumedAt.Before(*approval.ApprovedAt) || !approval.ConsumedAt.Before(approval.ExpiresAt) ||
				approval.Result.ContractVersion != FamilyDeviceSyncContractVersion || !sameFamilySharingItem(approval.Result.Item, operation.Item) ||
				approval.Result.Cursor != operation.Cursor || approval.Result.Replayed || operation.AdultID != approval.AdultID ||
				operation.DeviceID != approval.RequesterDeviceID || operation.ItemID != approval.ItemID || operation.BaseVersion != approval.BaseVersion ||
				operation.RequestSHA256 != familyDeviceSyncRequestDigest(approval.RequesterDeviceID, approval.ItemID, approval.BaseVersion, approval.ProposedTitle, approval.ProposedBody) {
				return ErrFamilySharingInvalid
			}
		default:
			return ErrFamilySharingInvalid
		}
		*minimumRevision = *minimumRevision + 1
		if approval.ApprovedAt != nil {
			*minimumRevision = *minimumRevision + 1
		}
		if approval.RevokedAt != nil || approval.ConsumedAt != nil {
			*minimumRevision = *minimumRevision + 1
		}
		store.deviceApprovals[approval.ID] = cloneFamilyDeviceActionApproval(approval)
	}
	return nil
}

func hasFamilyDeviceItemVersion(store *FamilySharingStore, adultID, itemID string, version int, digest string) bool {
	for _, event := range store.deviceEvents {
		if event.AdultID == adultID && event.Item.ID == itemID && event.Item.Version == version && event.Item.ContentSHA256 == digest {
			return true
		}
	}
	return false
}
