package context

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	FamilyDeviceSyncStateVersion         = 3
	familyDeviceSyncAckStateVersion      = 2
	familyDeviceSyncPreviousStateVersion = 1
	maxFamilyDevicesTotal                = 64
	maxFamilyDevicesPerAdult             = 8
	maxFamilyDeviceSyncEvents            = 128
	maxFamilyDeviceSyncOps               = 64
	maxFamilyDeviceAckReceipts           = maxFamilyDevicesTotal
	maxFamilyItemVersions                = 32
	maxFamilyDeviceLabelRunes            = 64
)

var (
	ErrFamilyDeviceNotFound     = errors.New("synthetic family device not found")
	ErrFamilyDeviceRevoked      = errors.New("synthetic family device is revoked")
	ErrFamilyDeviceSyncConflict = errors.New("synthetic device item version or cursor is stale")
)

// FamilySharingDevice is a synthetic record used to exercise sync boundaries.
// It is not a native device credential, proof of device identity, or a pairing.
type FamilySharingDevice struct {
	ID            string     `json:"id"`
	AdultID       string     `json:"adult_id"`
	CompartmentID string     `json:"compartment_id"`
	Label         string     `json:"label"`
	State         string     `json:"state"`
	Cursor        uint64     `json:"cursor"`
	CreatedAt     time.Time  `json:"created_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
}

// FamilyDeviceSyncEvent is one adult-compartment-scoped item snapshot or a
// redacted forget marker. Events retain cursor identity so a later synthetic
// device can apply a local delete before acknowledging the exact batch.
type FamilyDeviceSyncEvent struct {
	EventID     string            `json:"event_id"`
	AdultID     string            `json:"adult_id"`
	DeviceID    string            `json:"device_id,omitempty"`
	OperationID string            `json:"operation_id,omitempty"`
	Cursor      uint64            `json:"cursor"`
	Item        FamilySharingItem `json:"item"`
	// ForgottenItemID replaces only a create event after an exact owner forget.
	// It retains cursor identity without retaining the item's body or citation.
	ForgottenItemID string    `json:"forgotten_item_id,omitempty"`
	OccurredAt      time.Time `json:"occurred_at"`
}

// FamilyDeviceSyncOperation makes a push replay idempotent by binding the
// operation ID to the exact request digest and immutable result version.
type FamilyDeviceSyncOperation struct {
	ID            string            `json:"id"`
	AdultID       string            `json:"adult_id"`
	DeviceID      string            `json:"device_id"`
	ItemID        string            `json:"item_id,omitempty"`
	BaseVersion   int               `json:"base_version"`
	RequestSHA256 string            `json:"request_sha256"`
	Cursor        uint64            `json:"cursor"`
	Item          FamilySharingItem `json:"item"`
	CreatedAt     time.Time         `json:"created_at"`
}

type FamilyDeviceCursor struct {
	AdultID string `json:"adult_id"`
	Cursor  uint64 `json:"cursor"`
}

type FamilyDeviceSyncResult struct {
	ContractVersion string            `json:"contract_version"`
	Item            FamilySharingItem `json:"item"`
	Cursor          uint64            `json:"cursor"`
	Replayed        bool              `json:"replayed"`
}

// FamilyDeviceSyncOperationReceipt is a content-redacted readback of one
// committed sync operation. It confirms version and cursor without returning
// item wording; callers may separately read the current owner item.
type FamilyDeviceSyncOperationReceipt struct {
	ContractVersion string    `json:"contract_version"`
	OperationID     string    `json:"operation_id"`
	DeviceID        string    `json:"device_id"`
	ItemID          string    `json:"item_id"`
	BaseVersion     int       `json:"base_version"`
	ItemVersion     int       `json:"item_version"`
	Cursor          uint64    `json:"cursor"`
	ContentSHA256   string    `json:"content_sha256"`
	CommittedAt     time.Time `json:"committed_at"`
}

type FamilyDeviceSyncBatch struct {
	ContractVersion string                  `json:"contract_version"`
	Device          FamilySharingDevice     `json:"device"`
	AfterCursor     uint64                  `json:"after_cursor"`
	NextCursor      uint64                  `json:"next_cursor"`
	BatchSHA256     string                  `json:"batch_sha256"`
	Events          []FamilyDeviceSyncEvent `json:"events"`
}

// FamilyDeviceSyncAckReceipt binds one synthetic cursor advance to the exact
// batch a device reviewed. It is metadata only, not proof of native device
// identity or production synchronization.
type FamilyDeviceSyncAckReceipt struct {
	AdultID        string    `json:"adult_id"`
	DeviceID       string    `json:"device_id"`
	CompartmentID  string    `json:"compartment_id"`
	AfterCursor    uint64    `json:"after_cursor"`
	NextCursor     uint64    `json:"next_cursor"`
	BatchSHA256    string    `json:"batch_sha256"`
	AcknowledgedAt time.Time `json:"acknowledged_at"`
	NoOp           bool      `json:"no_op"`
}

type FamilyDeviceSyncAckResult struct {
	ContractVersion string                     `json:"contract_version"`
	Device          FamilySharingDevice        `json:"device"`
	Receipt         FamilyDeviceSyncAckReceipt `json:"receipt"`
	Replayed        bool                       `json:"replayed"`
}

func (s *FamilySharingStore) RegisterDevice(adultID, label string, confirmedSyntheticOnly bool) (FamilySharingDevice, error) {
	label = strings.TrimSpace(label)
	if s == nil || !validSyntheticAdultID(adultID) || !confirmedSyntheticOnly ||
		!validFamilySharingText(label, maxFamilyDeviceLabelRunes, false) || !strings.HasPrefix(strings.ToLower(label), "synthetic ") {
		return FamilySharingDevice{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.householdExits[adultID].AdultID != "" {
		return FamilySharingDevice{}, ErrFamilySharingAccessDenied
	}
	compartment, err := s.ensureCompartmentLocked(adultID)
	if err != nil {
		return FamilySharingDevice{}, err
	}
	if len(s.devices) >= maxFamilyDevicesTotal {
		return FamilySharingDevice{}, ErrFamilySharingLimit
	}
	count := 0
	for _, device := range s.devices {
		if device.AdultID == adultID && device.State == "active" {
			count++
		}
	}
	if count >= maxFamilyDevicesPerAdult || s.revision == math.MaxUint64 {
		return FamilySharingDevice{}, ErrFamilySharingLimit
	}
	id, err := randomID("fdevice")
	if err != nil {
		return FamilySharingDevice{}, err
	}
	device := FamilySharingDevice{
		ID: id, AdultID: adultID, CompartmentID: compartment.ID, Label: label,
		State: "active", Cursor: 0, CreatedAt: s.now().UTC(),
	}
	s.devices[id] = device
	s.revision++
	return cloneFamilyDevice(device), nil
}

func (s *FamilySharingStore) RevokeDevice(adultID, deviceID string, confirmed bool) (FamilySharingDevice, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(deviceID, "fdevice") || !confirmed {
		return FamilySharingDevice{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return FamilySharingDevice{}, ErrFamilyDeviceNotFound
	}
	if device.AdultID != adultID {
		return FamilySharingDevice{}, ErrFamilySharingAccessDenied
	}
	if device.State != "active" {
		return FamilySharingDevice{}, ErrFamilySharingConflict
	}
	revokedAt := s.now().UTC()
	approvalRevocations := 0
	for _, approval := range s.deviceApprovals {
		if (approval.State == familyDeviceApprovalPending || approval.State == familyDeviceApprovalApproved) &&
			(approval.RequesterDeviceID == device.ID || approval.ApproverDeviceID == device.ID) && revokedAt.Before(approval.ExpiresAt) {
			approvalRevocations++
		}
	}
	revisionDelta := uint64(1 + approvalRevocations)
	if math.MaxUint64-s.revision < revisionDelta {
		return FamilySharingDevice{}, ErrFamilySharingLimit
	}
	device.State = "revoked"
	device.RevokedAt = &revokedAt
	s.devices[device.ID] = device
	for approvalID, approval := range s.deviceApprovals {
		if (approval.State == familyDeviceApprovalPending || approval.State == familyDeviceApprovalApproved) &&
			(approval.RequesterDeviceID == device.ID || approval.ApproverDeviceID == device.ID) && revokedAt.Before(approval.ExpiresAt) {
			approval.State = familyDeviceApprovalRevoked
			approval.RevokedAt = &revokedAt
			s.deviceApprovals[approvalID] = approval
		}
	}
	s.revision += revisionDelta
	return cloneFamilyDevice(device), nil
}

// SyncDeviceItem creates or revises exactly one Passport item inside the
// authenticated adult's own compartment. A stale base version is rejected so
// offline edits cannot silently overwrite one another. operationID is
// replay-safe only for the same device, adult, and exact payload.
func (s *FamilySharingStore) SyncDeviceItem(adultID, deviceID, operationID, itemID string, baseVersion int, title, body string, confirmedSyntheticOnly bool) (FamilyDeviceSyncResult, error) {
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(deviceID, "fdevice") || !validFamilyID(operationID, "fsyncop") ||
		baseVersion < 0 || !confirmedSyntheticOnly || !validFamilySharingText(title, maxFamilyTitleRunes, false) ||
		!validFamilySharingText(body, maxFamilyBodyRunes, true) || itemID != "" && !validFamilyID(itemID, "fitem") {
		return FamilyDeviceSyncResult{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncDeviceItemLocked(adultID, deviceID, operationID, itemID, baseVersion, title, body, "")
}

// syncDeviceItemLocked applies the exact synthetic item operation while the
// store lock is held. approvalID is nonempty only when a separately approved
// exact-action challenge is consuming its reserved operation ID.
func (s *FamilySharingStore) syncDeviceItemLocked(adultID, deviceID, operationID, itemID string, baseVersion int, title, body, approvalID string) (FamilyDeviceSyncResult, error) {
	device, ok := s.devices[deviceID]
	if !ok {
		return FamilyDeviceSyncResult{}, ErrFamilyDeviceNotFound
	}
	if device.AdultID != adultID {
		return FamilyDeviceSyncResult{}, ErrFamilySharingAccessDenied
	}
	if device.State != "active" {
		return FamilyDeviceSyncResult{}, ErrFamilyDeviceRevoked
	}
	for _, approval := range s.deviceApprovals {
		if approval.OperationID == operationID && approval.ID != approvalID {
			if approval.State != familyDeviceApprovalConsumed {
				return FamilyDeviceSyncResult{}, ErrFamilySharingConflict
			}
		}
	}
	digest := familyDeviceSyncRequestDigest(deviceID, itemID, baseVersion, title, body)
	if previous, ok := s.deviceOps[operationID]; ok {
		if approvalID != "" {
			return FamilyDeviceSyncResult{}, ErrFamilySharingConflict
		}
		if previous.AdultID != adultID || previous.DeviceID != deviceID || previous.RequestSHA256 != digest {
			return FamilyDeviceSyncResult{}, ErrFamilySharingConflict
		}
		return FamilyDeviceSyncResult{ContractVersion: FamilyDeviceSyncContractVersion, Item: previous.Item, Cursor: previous.Cursor, Replayed: true}, nil
	}
	if len(s.deviceOps) >= maxFamilyDeviceSyncOps || len(s.deviceEvents) >= maxFamilyDeviceSyncEvents || s.revision == math.MaxUint64 {
		return FamilyDeviceSyncResult{}, ErrFamilySharingLimit
	}
	compartment := s.compartments[device.CompartmentID]
	if compartment == nil || compartment.AdultID != adultID {
		return FamilyDeviceSyncResult{}, ErrFamilySharingConflict
	}
	var item FamilySharingItem
	var currentItem FamilySharingItem
	if itemID == "" {
		if baseVersion != 0 || len(compartment.Items) >= maxFamilyItemsPerCompartment {
			return FamilyDeviceSyncResult{}, ErrFamilySharingInvalid
		}
		id, err := randomID("fitem")
		if err != nil {
			return FamilyDeviceSyncResult{}, err
		}
		for _, current := range compartment.Items {
			if current.ID == id {
				return FamilyDeviceSyncResult{}, ErrFamilySharingConflict
			}
		}
		now := s.now().UTC()
		item = FamilySharingItem{ID: id, CompartmentID: compartment.ID, Title: title, Body: body, ContentSHA256: familySharingDigest(title, body), Version: 1, CreatedAt: now, UpdatedAt: now}
	} else {
		current, exists := compartment.Items[itemID]
		if !exists {
			for _, other := range s.compartments {
				if _, found := other.Items[itemID]; found {
					return FamilyDeviceSyncResult{}, ErrFamilySharingAccessDenied
				}
			}
			return FamilyDeviceSyncResult{}, ErrFamilySharingNotFound
		}
		if current.Version != baseVersion {
			return FamilyDeviceSyncResult{}, ErrFamilyDeviceSyncConflict
		}
		if !validFamilySourceCitation(current.FamilySharingSourceCitation) {
			return FamilyDeviceSyncResult{}, ErrFamilySharingConflict
		}
		if current.Version >= maxFamilyItemVersions {
			return FamilyDeviceSyncResult{}, ErrFamilySharingLimit
		}
		currentItem = current
		item = FamilySharingItem{
			ID: current.ID, CompartmentID: current.CompartmentID, Title: title, Body: body,
			ContentSHA256: familySharingDigest(title, body), Version: current.Version + 1,
			CreatedAt: current.CreatedAt, UpdatedAt: s.now().UTC(),
			FamilySharingSourceCitation: current.FamilySharingSourceCitation,
		}
	}
	staleInvitationIDs := make([]string, 0)
	expiredInvitationIDs := make([]string, 0)
	if currentItem.ID != "" && (currentItem.Version != item.Version || currentItem.Title != item.Title || currentItem.ContentSHA256 != item.ContentSHA256) {
		now := s.now().UTC()
		for invitationID, invitation := range s.invitations {
			if invitation.State != "pending" || invitation.ItemID != item.ID {
				continue
			}
			if !now.Before(invitation.ExpiresAt) {
				expiredInvitationIDs = append(expiredInvitationIDs, invitationID)
			} else if !familyInvitationMatchesExactItem(invitation, item) {
				staleInvitationIDs = append(staleInvitationIDs, invitationID)
			}
		}
	}
	revisionDelta := uint64(1 + len(staleInvitationIDs) + len(expiredInvitationIDs))
	if math.MaxUint64-s.revision < revisionDelta {
		return FamilyDeviceSyncResult{}, ErrFamilySharingLimit
	}
	cursor, err := s.appendFamilyDeviceSyncEventLocked(adultID, deviceID, operationID, item)
	if err != nil {
		return FamilyDeviceSyncResult{}, err
	}
	compartment.Items[item.ID] = item
	for _, invitationID := range staleInvitationIDs {
		invitation := s.invitations[invitationID]
		invitation.State = "stale"
		s.invitations[invitationID] = invitation
	}
	for _, invitationID := range expiredInvitationIDs {
		invitation := s.invitations[invitationID]
		invitation.State = "expired"
		s.invitations[invitationID] = invitation
	}
	s.revision += revisionDelta
	operation := FamilyDeviceSyncOperation{ID: operationID, AdultID: adultID, DeviceID: deviceID, ItemID: itemID, BaseVersion: baseVersion, RequestSHA256: digest, Cursor: cursor, Item: item, CreatedAt: s.now().UTC()}
	s.deviceOps[operationID] = operation
	return FamilyDeviceSyncResult{ContractVersion: FamilyDeviceSyncContractVersion, Item: item, Cursor: cursor}, nil
}

// ReadDeviceSyncOperation returns a redacted receipt only to the adult and
// device records that own the exact committed operation. Device records are
// not credentials; this is an owner-session read and does not reactivate a
// revoked device or authorize another sync.
func (s *FamilySharingStore) ReadDeviceSyncOperation(adultID, deviceID, operationID string) (FamilyDeviceSyncOperationReceipt, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(deviceID, "fdevice") || !validFamilyID(operationID, "fsyncop") {
		return FamilyDeviceSyncOperationReceipt{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	operation, ok := s.deviceOps[operationID]
	if !ok || operation.AdultID != adultID || operation.DeviceID != deviceID {
		return FamilyDeviceSyncOperationReceipt{}, ErrFamilySharingNotFound
	}
	return FamilyDeviceSyncOperationReceipt{
		ContractVersion: FamilyDeviceSyncContractVersion,
		OperationID:     operation.ID,
		DeviceID:        operation.DeviceID,
		ItemID:          operation.Item.ID,
		BaseVersion:     operation.BaseVersion,
		ItemVersion:     operation.Item.Version,
		Cursor:          operation.Cursor,
		ContentSHA256:   operation.Item.ContentSHA256,
		CommittedAt:     operation.CreatedAt,
	}, nil
}

// ReadDeviceChanges returns all events after the device's durable ack cursor.
// It does not move the cursor; the caller must acknowledge only after it has
// accepted the batch, so a lost response is safely replayed.
func (s *FamilySharingStore) ReadDeviceChanges(adultID, deviceID string) (FamilyDeviceSyncBatch, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(deviceID, "fdevice") {
		return FamilyDeviceSyncBatch{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return FamilyDeviceSyncBatch{}, ErrFamilyDeviceNotFound
	}
	if device.AdultID != adultID {
		return FamilyDeviceSyncBatch{}, ErrFamilySharingAccessDenied
	}
	if device.State != "active" {
		return FamilyDeviceSyncBatch{}, ErrFamilyDeviceRevoked
	}
	return s.readDeviceChangesLocked(adultID, device)
}

func (s *FamilySharingStore) readDeviceChangesLocked(adultID string, device FamilySharingDevice) (FamilyDeviceSyncBatch, error) {
	current := s.deviceCursors[adultID]
	compartment := s.compartments[device.CompartmentID]
	if compartment == nil || compartment.AdultID != adultID || s.byAdult[adultID] != device.CompartmentID || device.Cursor > current {
		return FamilyDeviceSyncBatch{}, ErrFamilyDeviceSyncConflict
	}
	batch := FamilyDeviceSyncBatch{
		ContractVersion: FamilyDeviceSyncContractVersion, Device: cloneFamilyDevice(device),
		AfterCursor: device.Cursor, NextCursor: current, Events: make([]FamilyDeviceSyncEvent, 0),
	}
	for _, event := range s.deviceEvents {
		if event.AdultID == adultID && event.Cursor > device.Cursor {
			expectedCursor := batch.AfterCursor + uint64(len(batch.Events)) + 1
			if event.Cursor != expectedCursor || event.EventID != familyDeviceSyncEventID(adultID, expectedCursor) ||
				event.ForgottenItemID != "" && !validFamilyDeviceForgetEvent(event, compartment) {
				return FamilyDeviceSyncBatch{}, ErrFamilyDeviceSyncConflict
			}
			batch.Events = append(batch.Events, cloneFamilyDeviceEvent(event))
		}
	}
	if batch.AfterCursor+uint64(len(batch.Events)) != current {
		return FamilyDeviceSyncBatch{}, ErrFamilyDeviceSyncConflict
	}
	batch.BatchSHA256 = familyDeviceSyncBatchDigest(adultID, device, batch.AfterCursor, batch.NextCursor, batch.Events)
	return batch, nil
}

func validFamilyDeviceForgetEvent(event FamilyDeviceSyncEvent, compartment *familySharingCompartment) bool {
	if compartment == nil || !validFamilyID(event.ForgottenItemID, "fitem") || event.Item != (FamilySharingItem{}) ||
		event.DeviceID != "" || event.OperationID != "" || event.OccurredAt.IsZero() ||
		event.EventID != familyDeviceSyncEventID(event.AdultID, event.Cursor) {
		return false
	}
	_, present := compartment.Items[event.ForgottenItemID]
	return !present
}

func (s *FamilySharingStore) AcknowledgeDeviceChanges(adultID, deviceID string, afterCursor, nextCursor uint64, batchSHA256 string, confirmed bool) (FamilyDeviceSyncAckResult, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(deviceID, "fdevice") || !validFamilyDigest(batchSHA256) || !confirmed {
		return FamilyDeviceSyncAckResult{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return FamilyDeviceSyncAckResult{}, ErrFamilyDeviceNotFound
	}
	if device.AdultID != adultID {
		return FamilyDeviceSyncAckResult{}, ErrFamilySharingAccessDenied
	}
	if device.State != "active" {
		return FamilyDeviceSyncAckResult{}, ErrFamilyDeviceRevoked
	}
	if receipt, exists := s.deviceAckReceipts[deviceID]; exists && receipt.AdultID == adultID &&
		receipt.AfterCursor == afterCursor && receipt.NextCursor == nextCursor && receipt.BatchSHA256 == batchSHA256 {
		if device.Cursor != receipt.NextCursor {
			return FamilyDeviceSyncAckResult{}, ErrFamilyDeviceSyncConflict
		}
		return FamilyDeviceSyncAckResult{
			ContractVersion: FamilyDeviceSyncContractVersion,
			Device:          cloneFamilyDevice(device),
			Receipt:         receipt,
			Replayed:        true,
		}, nil
	}
	batch, err := s.readDeviceChangesLocked(adultID, device)
	if err != nil {
		return FamilyDeviceSyncAckResult{}, err
	}
	if afterCursor != batch.AfterCursor || nextCursor != batch.NextCursor || batchSHA256 != batch.BatchSHA256 || nextCursor < afterCursor {
		return FamilyDeviceSyncAckResult{}, ErrFamilyDeviceSyncConflict
	}
	noOp := afterCursor == nextCursor
	if noOp && len(batch.Events) != 0 {
		return FamilyDeviceSyncAckResult{}, ErrFamilyDeviceSyncConflict
	}
	delta := nextCursor - device.Cursor
	revisionDelta := delta
	if noOp {
		revisionDelta = 1
	}
	if math.MaxUint64-s.revision < revisionDelta {
		return FamilyDeviceSyncAckResult{}, ErrFamilySharingLimit
	}
	if !noOp {
		device.Cursor = nextCursor
		s.devices[device.ID] = device
	}
	receipt := FamilyDeviceSyncAckReceipt{
		AdultID: adultID, DeviceID: device.ID, CompartmentID: device.CompartmentID,
		AfterCursor: afterCursor, NextCursor: nextCursor, BatchSHA256: batchSHA256,
		AcknowledgedAt: s.now().UTC(), NoOp: noOp,
	}
	if s.deviceAckReceipts == nil {
		s.deviceAckReceipts = make(map[string]FamilyDeviceSyncAckReceipt)
	}
	s.deviceAckReceipts[device.ID] = receipt
	s.revision += revisionDelta
	return FamilyDeviceSyncAckResult{
		ContractVersion: FamilyDeviceSyncContractVersion,
		Device:          cloneFamilyDevice(device),
		Receipt:         receipt,
	}, nil
}

// ReadDeviceAckReceipt returns only the persisted receipt for this exact
// adult/device/compartment/cursor/digest tuple. It is read-only and requires
// the device to remain active in the same private compartment.
func (s *FamilySharingStore) ReadDeviceAckReceipt(adultID, deviceID, compartmentID string, afterCursor, nextCursor uint64, batchSHA256 string) (FamilyDeviceSyncAckResult, error) {
	if s == nil || !validSyntheticAdultID(adultID) || !validFamilyID(deviceID, "fdevice") ||
		!validFamilyID(compartmentID, "fcomp") || !validFamilyDigest(batchSHA256) || afterCursor > nextCursor {
		return FamilyDeviceSyncAckResult{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	device, ok := s.devices[deviceID]
	if !ok {
		return FamilyDeviceSyncAckResult{}, ErrFamilyDeviceNotFound
	}
	if device.AdultID != adultID {
		return FamilyDeviceSyncAckResult{}, ErrFamilySharingAccessDenied
	}
	if device.State != "active" {
		return FamilyDeviceSyncAckResult{}, ErrFamilyDeviceRevoked
	}
	if device.CompartmentID != compartmentID {
		return FamilyDeviceSyncAckResult{}, ErrFamilySharingAccessDenied
	}
	receipt, exists := s.deviceAckReceipts[deviceID]
	if !exists || receipt.AdultID != adultID || receipt.DeviceID != deviceID || receipt.CompartmentID != compartmentID ||
		receipt.AfterCursor != afterCursor || receipt.NextCursor != nextCursor || receipt.BatchSHA256 != batchSHA256 {
		return FamilyDeviceSyncAckResult{}, ErrFamilySharingNotFound
	}
	if device.Cursor != receipt.NextCursor || receipt.NoOp != (receipt.AfterCursor == receipt.NextCursor) || receipt.AcknowledgedAt.IsZero() {
		return FamilyDeviceSyncAckResult{}, ErrFamilyDeviceSyncConflict
	}
	return FamilyDeviceSyncAckResult{
		ContractVersion: FamilyDeviceSyncContractVersion,
		Device:          cloneFamilyDevice(device),
		Receipt:         receipt,
		Replayed:        true,
	}, nil
}

func (s *FamilySharingStore) appendFamilyDeviceSyncEventLocked(adultID, deviceID, operationID string, item FamilySharingItem) (uint64, error) {
	if len(s.deviceEvents) >= maxFamilyDeviceSyncEvents {
		return 0, ErrFamilySharingLimit
	}
	current := s.deviceCursors[adultID]
	if current == math.MaxUint64 {
		return 0, ErrFamilySharingLimit
	}
	cursor := current + 1
	s.deviceCursors[adultID] = cursor
	s.deviceEvents = append(s.deviceEvents, FamilyDeviceSyncEvent{
		EventID: familyDeviceSyncEventID(adultID, cursor), AdultID: adultID, DeviceID: deviceID, OperationID: operationID,
		Cursor: cursor, Item: item, OccurredAt: item.UpdatedAt,
	})
	return cursor, nil
}

func familyDeviceSyncEventID(adultID string, cursor uint64) string {
	payload, _ := json.Marshal(struct {
		AdultID string `json:"adult_id"`
		Cursor  uint64 `json:"cursor"`
	}{adultID, cursor})
	digest := sha256.Sum256(payload)
	return "fdevsync_" + hex.EncodeToString(digest[:16])
}

func familyDeviceSyncBatchDigest(adultID string, device FamilySharingDevice, afterCursor, nextCursor uint64, events []FamilyDeviceSyncEvent) string {
	type eventIdentity struct {
		EventID         string `json:"event_id"`
		AdultID         string `json:"adult_id"`
		DeviceID        string `json:"device_id"`
		OperationID     string `json:"operation_id"`
		Cursor          uint64 `json:"cursor"`
		ItemID          string `json:"item_id"`
		CompartmentID   string `json:"compartment_id"`
		ItemVersion     int    `json:"item_version"`
		ContentSHA256   string `json:"content_sha256"`
		CitationSHA256  string `json:"citation_sha256,omitempty"`
		ForgottenItemID string `json:"forgotten_item_id,omitempty"`
	}
	eventIdentities := make([]eventIdentity, len(events))
	for index, event := range events {
		eventIdentities[index] = eventIdentity{
			EventID: event.EventID, AdultID: event.AdultID, DeviceID: event.DeviceID,
			OperationID: event.OperationID, Cursor: event.Cursor, ItemID: event.Item.ID,
			CompartmentID: event.Item.CompartmentID, ItemVersion: event.Item.Version,
			ContentSHA256: event.Item.ContentSHA256, CitationSHA256: event.Item.CitationSHA256,
			ForgottenItemID: event.ForgottenItemID,
		}
	}
	payload, _ := json.Marshal(struct {
		AdultID       string          `json:"adult_id"`
		DeviceID      string          `json:"device_id"`
		CompartmentID string          `json:"compartment_id"`
		AfterCursor   uint64          `json:"after_cursor"`
		NextCursor    uint64          `json:"next_cursor"`
		Events        []eventIdentity `json:"events"`
	}{adultID, device.ID, device.CompartmentID, afterCursor, nextCursor, eventIdentities})
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}

func familyDeviceSyncRequestDigest(deviceID, itemID string, baseVersion int, title, body string) string {
	payload, _ := json.Marshal(struct {
		DeviceID    string `json:"device_id"`
		ItemID      string `json:"item_id"`
		BaseVersion int    `json:"base_version"`
		Title       string `json:"title"`
		Body        string `json:"body"`
	}{deviceID, itemID, baseVersion, title, body})
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}

func restoreFamilyDeviceSyncState(store *FamilySharingStore, snapshot FamilySharingStoreSnapshot, legacy bool, version int, minimumRevision *uint64) error {
	if legacy {
		adultIDs := make([]string, 0, len(store.compartments))
		for adultID := range store.byAdult {
			adultIDs = append(adultIDs, adultID)
		}
		sort.Strings(adultIDs)
		for _, adultID := range adultIDs {
			compartment := store.compartments[store.byAdult[adultID]]
			items := make([]FamilySharingItem, 0, len(compartment.Items))
			for _, item := range compartment.Items {
				items = append(items, item)
			}
			sort.Slice(items, func(i, j int) bool {
				if items[i].CreatedAt.Equal(items[j].CreatedAt) {
					return items[i].ID < items[j].ID
				}
				return items[i].CreatedAt.Before(items[j].CreatedAt)
			})
			for _, item := range items {
				if _, err := store.appendFamilyDeviceSyncEventLocked(adultID, "", "", item); err != nil {
					return ErrFamilySharingInvalid
				}
			}
		}
		return nil
	}
	if len(snapshot.Devices) > maxFamilyDevicesTotal || len(snapshot.DeviceEvents) > maxFamilyDeviceSyncEvents || len(snapshot.DeviceOperations) > maxFamilyDeviceSyncOps {
		return ErrFamilySharingInvalid
	}
	for _, device := range snapshot.Devices {
		compartment := store.compartments[device.CompartmentID]
		if !validFamilyID(device.ID, "fdevice") || !validSyntheticAdultID(device.AdultID) || compartment == nil || compartment.AdultID != device.AdultID ||
			!validFamilySharingText(device.Label, maxFamilyDeviceLabelRunes, false) || !strings.HasPrefix(strings.ToLower(device.Label), "synthetic ") ||
			device.CreatedAt.IsZero() || store.devices[device.ID].ID != "" || device.State != "active" && device.State != "revoked" ||
			device.State == "revoked" && (device.RevokedAt == nil || device.RevokedAt.Before(device.CreatedAt)) ||
			device.State != "revoked" && device.RevokedAt != nil {
			return ErrFamilySharingInvalid
		}
		store.devices[device.ID] = cloneFamilyDevice(device)
		*minimumRevision = *minimumRevision + 1
		if device.State == "revoked" {
			*minimumRevision = *minimumRevision + 1
		}
	}
	for _, cursor := range snapshot.DeviceCursors {
		if !validSyntheticAdultID(cursor.AdultID) || cursor.Cursor == 0 || store.deviceCursors[cursor.AdultID] != 0 {
			return ErrFamilySharingInvalid
		}
		store.deviceCursors[cursor.AdultID] = cursor.Cursor
	}
	eventByOperation := make(map[string]FamilyDeviceSyncEvent, len(snapshot.DeviceOperations))
	itemVersions := make(map[string]int)
	itemLatest := make(map[string]FamilySharingItem)
	forgottenItems := make(map[string]bool)
	lastCursor := make(map[string]uint64)
	store.deviceEvents = make([]FamilyDeviceSyncEvent, 0, len(snapshot.DeviceEvents))
	for _, event := range snapshot.DeviceEvents {
		compartment := store.compartments[store.byAdult[event.AdultID]]
		item, exists := compartmentItem(compartment, event.Item.ID)
		expectedEventID := familyDeviceSyncEventID(event.AdultID, event.Cursor)
		if version >= familyDeviceSyncAckStateVersion && event.EventID != expectedEventID ||
			version == familyDeviceSyncPreviousStateVersion && event.EventID != "" && event.EventID != expectedEventID {
			return ErrFamilySharingInvalid
		}
		if event.ForgottenItemID != "" {
			key := event.AdultID + "/" + event.ForgottenItemID
			if version != FamilyDeviceSyncStateVersion || !validSyntheticAdultID(event.AdultID) || compartment == nil ||
				event.Cursor == 0 || event.Cursor != lastCursor[event.AdultID]+1 ||
				!validFamilyDeviceForgetEvent(event, compartment) ||
				forgottenItems[key] || itemVersions[key] != 0 {
				return ErrFamilySharingInvalid
			}
			event.EventID = expectedEventID
			forgottenItems[key] = true
			lastCursor[event.AdultID] = event.Cursor
			store.deviceEvents = append(store.deviceEvents, event)
			continue
		}
		if !validSyntheticAdultID(event.AdultID) || compartment == nil || !exists || !validFamilyID(event.Item.ID, "fitem") ||
			event.Cursor == 0 || event.Cursor != lastCursor[event.AdultID]+1 || event.OccurredAt.IsZero() || !event.OccurredAt.Equal(event.Item.UpdatedAt) ||
			event.Item.CompartmentID != compartment.ID || event.Item.Version < 1 || !validFamilySharingText(event.Item.Title, maxFamilyTitleRunes, false) ||
			!validFamilySharingText(event.Item.Body, maxFamilyBodyRunes, true) || event.Item.ContentSHA256 != familySharingDigest(event.Item.Title, event.Item.Body) ||
			!validFamilySourceCitation(event.Item.FamilySharingSourceCitation) ||
			event.Item.CreatedAt.IsZero() || event.Item.UpdatedAt.IsZero() || event.Item.UpdatedAt.Before(event.Item.CreatedAt) ||
			event.Item.CreatedAt != item.CreatedAt || event.Item.Version != itemVersions[event.AdultID+"/"+event.Item.ID]+1 {
			return ErrFamilySharingInvalid
		}
		event.EventID = expectedEventID
		if event.DeviceID == "" {
			if event.OperationID != "" || event.Item.Version != 1 {
				return ErrFamilySharingInvalid
			}
		} else {
			device, ok := store.devices[event.DeviceID]
			if !ok || device.AdultID != event.AdultID || !validFamilyID(event.DeviceID, "fdevice") || !validFamilyID(event.OperationID, "fsyncop") {
				return ErrFamilySharingInvalid
			}
		}
		key := event.AdultID + "/" + event.Item.ID
		if forgottenItems[key] {
			return ErrFamilySharingInvalid
		}
		itemVersions[key] = event.Item.Version
		itemLatest[key] = event.Item
		lastCursor[event.AdultID] = event.Cursor
		if event.OperationID != "" {
			if _, exists := eventByOperation[event.OperationID]; exists {
				return ErrFamilySharingInvalid
			}
			eventByOperation[event.OperationID] = event
		}
		store.deviceEvents = append(store.deviceEvents, cloneFamilyDeviceEvent(event))
	}
	for adultID, cursor := range lastCursor {
		if store.deviceCursors[adultID] != cursor {
			return ErrFamilySharingInvalid
		}
	}
	for adultID, cursor := range store.deviceCursors {
		if lastCursor[adultID] != cursor {
			return ErrFamilySharingInvalid
		}
	}
	for key, item := range itemLatest {
		parts := strings.SplitN(key, "/", 2)
		compartment := store.compartments[store.byAdult[parts[0]]]
		current, ok := compartmentItem(compartment, item.ID)
		if !ok || current.Version != item.Version || current.Title != item.Title || current.Body != item.Body ||
			current.ContentSHA256 != item.ContentSHA256 || current.FamilySharingSourceCitation != item.FamilySharingSourceCitation ||
			!current.UpdatedAt.Equal(item.UpdatedAt) {
			return ErrFamilySharingInvalid
		}
	}
	for _, operation := range snapshot.DeviceOperations {
		device, deviceOK := store.devices[operation.DeviceID]
		event, eventOK := eventByOperation[operation.ID]
		if !validFamilyID(operation.ID, "fsyncop") || !validSyntheticAdultID(operation.AdultID) || !deviceOK || device.AdultID != operation.AdultID ||
			!validFamilyDigest(operation.RequestSHA256) || operation.Cursor == 0 || operation.CreatedAt.IsZero() || !eventOK ||
			event.AdultID != operation.AdultID || event.DeviceID != operation.DeviceID || event.Cursor != operation.Cursor ||
			!sameFamilySharingItem(event.Item, operation.Item) ||
			operation.BaseVersion < 0 || event.Item.Version != operation.BaseVersion+1 ||
			(operation.BaseVersion == 0 && operation.ItemID != "") ||
			(operation.BaseVersion > 0 && operation.ItemID != event.Item.ID) ||
			operation.RequestSHA256 != familyDeviceSyncRequestDigest(operation.DeviceID, operation.ItemID, operation.BaseVersion, event.Item.Title, event.Item.Body) ||
			store.deviceOps[operation.ID].ID != "" {
			return ErrFamilySharingInvalid
		}
		store.deviceOps[operation.ID] = operation
	}
	if len(eventByOperation) != len(store.deviceOps) {
		return ErrFamilySharingInvalid
	}
	for _, device := range store.devices {
		if activeFamilyDeviceCount(store.devices, device.AdultID) > maxFamilyDevicesPerAdult || device.Cursor > store.deviceCursors[device.AdultID] {
			return ErrFamilySharingInvalid
		}
		*minimumRevision += device.Cursor
	}
	if len(snapshot.DeviceAckReceipts) > maxFamilyDeviceAckReceipts {
		return ErrFamilySharingInvalid
	}
	for _, receipt := range snapshot.DeviceAckReceipts {
		device, ok := store.devices[receipt.DeviceID]
		if !validSyntheticAdultID(receipt.AdultID) || !ok || device.AdultID != receipt.AdultID || device.CompartmentID != receipt.CompartmentID ||
			!validFamilyID(receipt.DeviceID, "fdevice") || !validFamilyDigest(receipt.BatchSHA256) || receipt.AcknowledgedAt.IsZero() ||
			receipt.AfterCursor > receipt.NextCursor || receipt.NextCursor != device.Cursor || receipt.NextCursor > store.deviceCursors[receipt.AdultID] ||
			receipt.NoOp != (receipt.AfterCursor == receipt.NextCursor) || store.deviceAckReceipts[receipt.DeviceID].DeviceID != "" {
			return ErrFamilySharingInvalid
		}
		events := make([]FamilyDeviceSyncEvent, 0, receipt.NextCursor-receipt.AfterCursor)
		if !receipt.NoOp {
			for _, event := range store.deviceEvents {
				if event.AdultID == receipt.AdultID && event.Cursor > receipt.AfterCursor && event.Cursor <= receipt.NextCursor {
					events = append(events, event)
				}
			}
			if uint64(len(events)) != receipt.NextCursor-receipt.AfterCursor {
				return ErrFamilySharingInvalid
			}
		}
		if familyDeviceSyncBatchDigest(receipt.AdultID, device, receipt.AfterCursor, receipt.NextCursor, events) != receipt.BatchSHA256 {
			return ErrFamilySharingInvalid
		}
		store.deviceAckReceipts[receipt.DeviceID] = receipt
		if receipt.NoOp {
			*minimumRevision++
		}
	}
	return nil
}

func compartmentItem(compartment *familySharingCompartment, itemID string) (FamilySharingItem, bool) {
	if compartment == nil {
		return FamilySharingItem{}, false
	}
	item, ok := compartment.Items[itemID]
	return item, ok
}

func sameFamilySharingItem(left, right FamilySharingItem) bool {
	return left.ID == right.ID && left.CompartmentID == right.CompartmentID && left.Title == right.Title && left.Body == right.Body &&
		left.ContentSHA256 == right.ContentSHA256 && left.FamilySharingSourceCitation == right.FamilySharingSourceCitation &&
		left.Version == right.Version && left.CreatedAt.Equal(right.CreatedAt) && left.UpdatedAt.Equal(right.UpdatedAt)
}

func validFamilyDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

func activeFamilyDeviceCount(devices map[string]FamilySharingDevice, adultID string) int {
	count := 0
	for _, device := range devices {
		if device.AdultID == adultID && device.State == "active" {
			count++
		}
	}
	return count
}

func cloneFamilyDevice(device FamilySharingDevice) FamilySharingDevice {
	if device.RevokedAt != nil {
		revokedAt := *device.RevokedAt
		device.RevokedAt = &revokedAt
	}
	return device
}

func cloneFamilyDeviceEvent(event FamilyDeviceSyncEvent) FamilyDeviceSyncEvent {
	return event
}
