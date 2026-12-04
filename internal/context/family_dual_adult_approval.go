package context

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	FamilyDualAdultApprovalContractVersion = "bhg.family-dual-adult-approval.v1"
	FamilyDualAdultApprovalLifetime        = 2 * time.Minute
	maxFamilyDualAdultApprovals            = 128

	familyDualAdultApprovalPending   = "pending"
	familyDualAdultApprovalApproved  = "approved"
	familyDualAdultApprovalConsumed  = "consumed"
	familyDualAdultApprovalCancelled = "cancelled"
	familyDualAdultApprovalRevoked   = "revoked"
	familyDualAdultConsentConfirmed  = "confirmed"
	familyDualAdultConsentRevoked    = "revoked"
)

var (
	ErrFamilyDualAdultApprovalReplay    = errors.New("dual-adult approval replay denied")
	ErrFamilyDualAdultApprovalCancelled = errors.New("dual-adult approval was cancelled")
	ErrFamilyDualAdultApprovalRevoked   = errors.New("dual-adult approval consent was revoked")
)

// FamilyDualAdultApprovalRequest describes one exact proposed change to an
// item owned by the approver adult. Adult IDs supplied to this package are
// synthetic identifiers, not proof of identity or of human participation.
type FamilyDualAdultApprovalRequest struct {
	ApproverAdultID       string `json:"approver_adult_id"`
	RequesterDeviceID     string `json:"requester_device_id"`
	ApproverDeviceID      string `json:"approver_device_id"`
	ItemCompartmentID     string `json:"item_compartment_id"`
	OperationID           string `json:"operation_id"`
	ItemID                string `json:"item_id"`
	BaseVersion           int    `json:"base_version"`
	ExpectedContentSHA256 string `json:"expected_content_sha256"`
	Purpose               string `json:"purpose"`
	ProposedTitle         string `json:"proposed_title"`
	ProposedBody          string `json:"proposed_body"`
}

// FamilyDualAdultApprovalConsent records one participant's explicit consent
// to the same digest, purpose, item, and compartment as the challenge.
type FamilyDualAdultApprovalConsent struct {
	ID            string    `json:"id"`
	AdultID       string    `json:"adult_id"`
	DeviceID      string    `json:"device_id"`
	CompartmentID string    `json:"compartment_id"`
	Purpose       string    `json:"purpose"`
	ActionSHA256  string    `json:"action_sha256"`
	State         string    `json:"state"`
	ConfirmedAt   time.Time `json:"confirmed_at"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// FamilyDualAdultApproval is an in-memory synthetic consent record. It binds
// two different adults and their distinct synthetic device records to one
// action in the approver's compartment. It does not perform the proposed write.
type FamilyDualAdultApproval struct {
	ID                     string                          `json:"id"`
	RequesterAdultID       string                          `json:"requester_adult_id"`
	ApproverAdultID        string                          `json:"approver_adult_id"`
	RequesterDeviceID      string                          `json:"requester_device_id"`
	ApproverDeviceID       string                          `json:"approver_device_id"`
	RequesterCompartmentID string                          `json:"requester_compartment_id"`
	ApproverCompartmentID  string                          `json:"approver_compartment_id"`
	OperationID            string                          `json:"operation_id"`
	ItemID                 string                          `json:"item_id"`
	BaseVersion            int                             `json:"base_version"`
	ExpectedContentSHA256  string                          `json:"expected_content_sha256"`
	Purpose                string                          `json:"purpose"`
	ProposedTitle          string                          `json:"proposed_title"`
	ProposedBody           string                          `json:"proposed_body"`
	ActionSHA256           string                          `json:"action_sha256"`
	RequesterConsent       FamilyDualAdultApprovalConsent  `json:"requester_consent"`
	ApproverConsent        *FamilyDualAdultApprovalConsent `json:"approver_consent,omitempty"`
	State                  string                          `json:"state"`
	CreatedAt              time.Time                       `json:"created_at"`
	ExpiresAt              time.Time                       `json:"expires_at"`
	ApprovedAt             *time.Time                      `json:"approved_at,omitempty"`
	ConsumedAt             *time.Time                      `json:"consumed_at,omitempty"`
	CancelledAt            *time.Time                      `json:"cancelled_at,omitempty"`
	CancelledByAdultID     string                          `json:"cancelled_by_adult_id,omitempty"`
	RevokedAt              *time.Time                      `json:"revoked_at,omitempty"`
}

// FamilyDualAdultApprovalReceipt is metadata-only readback from consuming a
// synthetic approval. It contains no saved item wording and has no provider or
// storage side effect.
type FamilyDualAdultApprovalReceipt struct {
	ContractVersion        string    `json:"contract_version"`
	ApprovalID             string    `json:"approval_id"`
	RequesterAdultID       string    `json:"requester_adult_id"`
	ApproverAdultID        string    `json:"approver_adult_id"`
	RequesterDeviceID      string    `json:"requester_device_id"`
	ApproverDeviceID       string    `json:"approver_device_id"`
	RequesterCompartmentID string    `json:"requester_compartment_id"`
	ApproverCompartmentID  string    `json:"approver_compartment_id"`
	OperationID            string    `json:"operation_id"`
	ItemID                 string    `json:"item_id"`
	BaseVersion            int       `json:"base_version"`
	ActionSHA256           string    `json:"action_sha256"`
	ConsumedAt             time.Time `json:"consumed_at"`
}

// FamilyDualAdultApprovalEvaluator coordinates a bounded, process-memory
// rehearsal. The caller must pass service-derived adult IDs; this evaluator
// only checks that those IDs match the synthetic compartment/device records.
type FamilyDualAdultApprovalEvaluator struct {
	mu         sync.Mutex
	store      *FamilySharingStore
	now        func() time.Time
	approvals  map[string]FamilyDualAdultApproval
	operations map[string]string
}

func NewFamilyDualAdultApprovalEvaluator(store *FamilySharingStore, now func() time.Time) *FamilyDualAdultApprovalEvaluator {
	if now == nil {
		now = time.Now
	}
	return &FamilyDualAdultApprovalEvaluator{
		store: store, now: now,
		approvals:  make(map[string]FamilyDualAdultApproval),
		operations: make(map[string]string),
	}
}

// Prepare records the requester's exact consent and creates a short-lived
// challenge for the distinct owner of the target item. The caller is expected
// to have shown the normalized action and purpose before passing confirmed.
func (e *FamilyDualAdultApprovalEvaluator) Prepare(requesterAdultID string, request FamilyDualAdultApprovalRequest, confirmed bool) (FamilyDualAdultApproval, error) {
	request.Purpose = strings.TrimSpace(request.Purpose)
	request.ProposedTitle = strings.TrimSpace(request.ProposedTitle)
	request.ProposedBody = strings.TrimSpace(request.ProposedBody)
	if e == nil || e.store == nil || !validSyntheticAdultID(requesterAdultID) ||
		!validSyntheticAdultID(request.ApproverAdultID) || requesterAdultID == request.ApproverAdultID || !confirmed ||
		!validFamilyID(request.RequesterDeviceID, "fdevice") || !validFamilyID(request.ApproverDeviceID, "fdevice") ||
		request.RequesterDeviceID == request.ApproverDeviceID || !validFamilyID(request.ItemCompartmentID, "fcomp") ||
		!validFamilyID(request.OperationID, "fsyncop") || !validFamilyID(request.ItemID, "fitem") || request.BaseVersion < 1 ||
		!validFamilyDigest(request.ExpectedContentSHA256) || !validFamilySharingText(request.Purpose, maxFamilyPurposeRunes, false) ||
		!validFamilySharingText(request.ProposedTitle, maxFamilyTitleRunes, false) ||
		!validFamilySharingText(request.ProposedBody, maxFamilyBodyRunes, true) {
		return FamilyDualAdultApproval{}, ErrFamilySharingInvalid
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.store.mu.RLock()
	defer e.store.mu.RUnlock()

	requester, requesterOK := e.store.devices[request.RequesterDeviceID]
	approver, approverOK := e.store.devices[request.ApproverDeviceID]
	if !requesterOK || !approverOK {
		return FamilyDualAdultApproval{}, ErrFamilyDeviceNotFound
	}
	if requester.AdultID != requesterAdultID || approver.AdultID != request.ApproverAdultID ||
		requester.AdultID == approver.AdultID || requester.CompartmentID != e.store.byAdult[requesterAdultID] ||
		approver.CompartmentID != e.store.byAdult[request.ApproverAdultID] || requester.CompartmentID == approver.CompartmentID ||
		request.ItemCompartmentID != approver.CompartmentID {
		return FamilyDualAdultApproval{}, ErrFamilySharingAccessDenied
	}
	if requester.State != "active" || approver.State != "active" {
		return FamilyDualAdultApproval{}, ErrFamilyDeviceRevoked
	}
	compartment := e.store.compartments[approver.CompartmentID]
	if compartment == nil || compartment.AdultID != request.ApproverAdultID {
		return FamilyDualAdultApproval{}, ErrFamilySharingConflict
	}
	item, itemOK := compartment.Items[request.ItemID]
	if !itemOK {
		for _, other := range e.store.compartments {
			if _, found := other.Items[request.ItemID]; found {
				return FamilyDualAdultApproval{}, ErrFamilySharingAccessDenied
			}
		}
		return FamilyDualAdultApproval{}, ErrFamilySharingNotFound
	}
	if item.CompartmentID != request.ItemCompartmentID || item.Version != request.BaseVersion ||
		item.ContentSHA256 != request.ExpectedContentSHA256 {
		return FamilyDualAdultApproval{}, ErrFamilyDeviceSyncConflict
	}
	if _, exists := e.operations[request.OperationID]; exists {
		return FamilyDualAdultApproval{}, ErrFamilySharingConflict
	}
	if len(e.approvals) >= maxFamilyDualAdultApprovals {
		return FamilyDualAdultApproval{}, ErrFamilySharingLimit
	}
	approvalID, err := randomID("fdualapproval")
	if err != nil {
		return FamilyDualAdultApproval{}, err
	}
	consentID, err := randomID("fdualconsent")
	if err != nil {
		return FamilyDualAdultApproval{}, err
	}
	now := e.now().UTC()
	approval := FamilyDualAdultApproval{
		ID: approvalID, RequesterAdultID: requesterAdultID, ApproverAdultID: request.ApproverAdultID,
		RequesterDeviceID: requester.ID, ApproverDeviceID: approver.ID,
		RequesterCompartmentID: requester.CompartmentID, ApproverCompartmentID: approver.CompartmentID,
		OperationID: request.OperationID, ItemID: item.ID, BaseVersion: item.Version,
		ExpectedContentSHA256: item.ContentSHA256, Purpose: request.Purpose,
		ProposedTitle: request.ProposedTitle, ProposedBody: request.ProposedBody,
		State: familyDualAdultApprovalPending, CreatedAt: now, ExpiresAt: now.Add(FamilyDualAdultApprovalLifetime),
	}
	approval.ActionSHA256 = familyDualAdultApprovalDigest(approval)
	approval.RequesterConsent = FamilyDualAdultApprovalConsent{
		ID: consentID, AdultID: requesterAdultID, DeviceID: requester.ID,
		CompartmentID: requester.CompartmentID, Purpose: request.Purpose,
		ActionSHA256: approval.ActionSHA256, State: familyDualAdultConsentConfirmed,
		ConfirmedAt: now, ExpiresAt: approval.ExpiresAt,
	}
	e.approvals[approval.ID] = approval
	e.operations[approval.OperationID] = approval.ID
	return cloneFamilyDualAdultApproval(approval), nil
}

// Approve records the item owner's consent to the identical action digest.
func (e *FamilyDualAdultApprovalEvaluator) Approve(approverAdultID, approvalID, approverDeviceID, actionSHA256 string, confirmed bool) (FamilyDualAdultApproval, error) {
	if e == nil || e.store == nil || !validSyntheticAdultID(approverAdultID) ||
		!validFamilyID(approvalID, "fdualapproval") || !validFamilyID(approverDeviceID, "fdevice") ||
		!validFamilyDigest(actionSHA256) || !confirmed {
		return FamilyDualAdultApproval{}, ErrFamilySharingInvalid
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	approval, ok := e.approvals[approvalID]
	if !ok {
		return FamilyDualAdultApproval{}, ErrFamilySharingNotFound
	}
	if approval.ApproverAdultID != approverAdultID || approval.ApproverDeviceID != approverDeviceID {
		return FamilyDualAdultApproval{}, ErrFamilySharingAccessDenied
	}
	if actionSHA256 != approval.ActionSHA256 {
		return FamilyDualAdultApproval{}, ErrFamilySharingConflict
	}
	if err := familyDualAdultApprovalUseStateError(approval.State); err != nil {
		return FamilyDualAdultApproval{}, err
	}
	if !e.now().Before(approval.ExpiresAt) {
		return FamilyDualAdultApproval{}, ErrFamilySharingExpired
	}
	if approval.State != familyDualAdultApprovalPending {
		return FamilyDualAdultApproval{}, ErrFamilyDualAdultApprovalReplay
	}
	e.store.mu.RLock()
	defer e.store.mu.RUnlock()
	if err := e.validateCurrentActionLocked(approval); err != nil {
		return FamilyDualAdultApproval{}, err
	}
	if !validFamilyDualAdultConsent(approval, approval.RequesterConsent) {
		return FamilyDualAdultApproval{}, ErrFamilyDualAdultApprovalRevoked
	}
	now := e.now().UTC()
	if !now.Before(approval.ExpiresAt) {
		return FamilyDualAdultApproval{}, ErrFamilySharingExpired
	}
	consentID, err := randomID("fdualconsent")
	if err != nil {
		return FamilyDualAdultApproval{}, err
	}
	consent := FamilyDualAdultApprovalConsent{
		ID: consentID, AdultID: approverAdultID, DeviceID: approverDeviceID,
		CompartmentID: approval.ApproverCompartmentID, Purpose: approval.Purpose,
		ActionSHA256: approval.ActionSHA256, State: familyDualAdultConsentConfirmed,
		ConfirmedAt: now, ExpiresAt: approval.ExpiresAt,
	}
	approval.ApproverConsent = &consent
	approval.State = familyDualAdultApprovalApproved
	approval.ApprovedAt = &now
	e.approvals[approval.ID] = approval
	return cloneFamilyDualAdultApproval(approval), nil
}

// Cancel lets either exact participant cancel a pending or approved action.
func (e *FamilyDualAdultApprovalEvaluator) Cancel(actorAdultID, approvalID, actorDeviceID, actionSHA256 string, confirmed bool) (FamilyDualAdultApproval, error) {
	if e == nil || e.store == nil || !validSyntheticAdultID(actorAdultID) ||
		!validFamilyID(approvalID, "fdualapproval") || !validFamilyID(actorDeviceID, "fdevice") ||
		!validFamilyDigest(actionSHA256) || !confirmed {
		return FamilyDualAdultApproval{}, ErrFamilySharingInvalid
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	approval, ok := e.approvals[approvalID]
	if !ok {
		return FamilyDualAdultApproval{}, ErrFamilySharingNotFound
	}
	if actionSHA256 != approval.ActionSHA256 || !familyDualAdultParticipantDevice(approval, actorAdultID, actorDeviceID) {
		return FamilyDualAdultApproval{}, ErrFamilySharingAccessDenied
	}
	if err := familyDualAdultApprovalUseStateError(approval.State); err != nil {
		return FamilyDualAdultApproval{}, err
	}
	if !e.now().Before(approval.ExpiresAt) {
		return FamilyDualAdultApproval{}, ErrFamilySharingExpired
	}
	if approval.State != familyDualAdultApprovalPending && approval.State != familyDualAdultApprovalApproved {
		return FamilyDualAdultApproval{}, ErrFamilySharingConflict
	}
	now := e.now().UTC()
	approval.State = familyDualAdultApprovalCancelled
	approval.CancelledAt = &now
	approval.CancelledByAdultID = actorAdultID
	e.approvals[approval.ID] = approval
	return cloneFamilyDualAdultApproval(approval), nil
}

// RevokeConsent invalidates a participant's consent and the associated
// pending/approved challenge. Revocation is limited to that participant's
// exact adult and device record.
func (e *FamilyDualAdultApprovalEvaluator) RevokeConsent(actorAdultID, approvalID, actorDeviceID, consentID string, confirmed bool) (FamilyDualAdultApproval, error) {
	if e == nil || e.store == nil || !validSyntheticAdultID(actorAdultID) ||
		!validFamilyID(approvalID, "fdualapproval") || !validFamilyID(actorDeviceID, "fdevice") ||
		!validFamilyID(consentID, "fdualconsent") || !confirmed {
		return FamilyDualAdultApproval{}, ErrFamilySharingInvalid
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	approval, ok := e.approvals[approvalID]
	if !ok {
		return FamilyDualAdultApproval{}, ErrFamilySharingNotFound
	}
	if err := familyDualAdultApprovalUseStateError(approval.State); err != nil {
		return FamilyDualAdultApproval{}, err
	}
	if !e.now().Before(approval.ExpiresAt) {
		return FamilyDualAdultApproval{}, ErrFamilySharingExpired
	}
	consent := familyDualAdultConsentForActor(&approval, actorAdultID, actorDeviceID, consentID)
	if consent == nil {
		return FamilyDualAdultApproval{}, ErrFamilySharingAccessDenied
	}
	consent.State = familyDualAdultConsentRevoked
	approval.State = familyDualAdultApprovalRevoked
	now := e.now().UTC()
	approval.RevokedAt = &now
	e.approvals[approval.ID] = approval
	return cloneFamilyDualAdultApproval(approval), nil
}

// Consume records a one-use, metadata-only rehearsal receipt after rechecking
// both current devices, both consents, and the exact item version/digest. It
// does not perform or authorize any external/provider write.
func (e *FamilyDualAdultApprovalEvaluator) Consume(requesterAdultID, approvalID, requesterDeviceID, actionSHA256 string, confirmed bool) (FamilyDualAdultApprovalReceipt, error) {
	if e == nil || e.store == nil || !validSyntheticAdultID(requesterAdultID) ||
		!validFamilyID(approvalID, "fdualapproval") || !validFamilyID(requesterDeviceID, "fdevice") ||
		!validFamilyDigest(actionSHA256) || !confirmed {
		return FamilyDualAdultApprovalReceipt{}, ErrFamilySharingInvalid
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	approval, ok := e.approvals[approvalID]
	if !ok {
		return FamilyDualAdultApprovalReceipt{}, ErrFamilySharingNotFound
	}
	if approval.RequesterAdultID != requesterAdultID || approval.RequesterDeviceID != requesterDeviceID {
		return FamilyDualAdultApprovalReceipt{}, ErrFamilySharingAccessDenied
	}
	if actionSHA256 != approval.ActionSHA256 {
		return FamilyDualAdultApprovalReceipt{}, ErrFamilySharingConflict
	}
	if err := familyDualAdultApprovalUseStateError(approval.State); err != nil {
		return FamilyDualAdultApprovalReceipt{}, err
	}
	if !e.now().Before(approval.ExpiresAt) {
		return FamilyDualAdultApprovalReceipt{}, ErrFamilySharingExpired
	}
	if approval.State != familyDualAdultApprovalApproved || approval.ApproverConsent == nil {
		return FamilyDualAdultApprovalReceipt{}, ErrFamilySharingConflict
	}
	e.store.mu.RLock()
	defer e.store.mu.RUnlock()
	if err := e.validateCurrentActionLocked(approval); err != nil {
		return FamilyDualAdultApprovalReceipt{}, err
	}
	if !validFamilyDualAdultConsent(approval, approval.RequesterConsent) ||
		!validFamilyDualAdultConsent(approval, *approval.ApproverConsent) {
		return FamilyDualAdultApprovalReceipt{}, ErrFamilyDualAdultApprovalRevoked
	}
	now := e.now().UTC()
	if !now.Before(approval.ExpiresAt) {
		return FamilyDualAdultApprovalReceipt{}, ErrFamilySharingExpired
	}
	approval.State = familyDualAdultApprovalConsumed
	approval.ConsumedAt = &now
	e.approvals[approval.ID] = approval
	return FamilyDualAdultApprovalReceipt{
		ContractVersion: FamilyDualAdultApprovalContractVersion, ApprovalID: approval.ID,
		RequesterAdultID: approval.RequesterAdultID, ApproverAdultID: approval.ApproverAdultID,
		RequesterDeviceID: approval.RequesterDeviceID, ApproverDeviceID: approval.ApproverDeviceID,
		RequesterCompartmentID: approval.RequesterCompartmentID, ApproverCompartmentID: approval.ApproverCompartmentID,
		OperationID: approval.OperationID, ItemID: approval.ItemID, BaseVersion: approval.BaseVersion,
		ActionSHA256: approval.ActionSHA256, ConsumedAt: now,
	}, nil
}

// Read returns the exact proposal only to one of its two participants.
func (e *FamilyDualAdultApprovalEvaluator) Read(adultID, approvalID string) (FamilyDualAdultApproval, error) {
	if e == nil || !validSyntheticAdultID(adultID) || !validFamilyID(approvalID, "fdualapproval") {
		return FamilyDualAdultApproval{}, ErrFamilySharingInvalid
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	approval, ok := e.approvals[approvalID]
	if !ok {
		return FamilyDualAdultApproval{}, ErrFamilySharingNotFound
	}
	if adultID != approval.RequesterAdultID && adultID != approval.ApproverAdultID {
		return FamilyDualAdultApproval{}, ErrFamilySharingNotFound
	}
	if (approval.State == familyDualAdultApprovalPending || approval.State == familyDualAdultApprovalApproved) && !e.now().Before(approval.ExpiresAt) {
		approval.State = "expired"
	}
	return cloneFamilyDualAdultApproval(approval), nil
}

func (e *FamilyDualAdultApprovalEvaluator) validateCurrentActionLocked(approval FamilyDualAdultApproval) error {
	requester, requesterOK := e.store.devices[approval.RequesterDeviceID]
	approver, approverOK := e.store.devices[approval.ApproverDeviceID]
	if !requesterOK || !approverOK {
		return ErrFamilyDeviceNotFound
	}
	if requester.AdultID != approval.RequesterAdultID || requester.CompartmentID != approval.RequesterCompartmentID ||
		approver.AdultID != approval.ApproverAdultID || approver.CompartmentID != approval.ApproverCompartmentID ||
		requester.CompartmentID == approver.CompartmentID ||
		e.store.byAdult[requester.AdultID] != requester.CompartmentID || e.store.byAdult[approver.AdultID] != approver.CompartmentID {
		return ErrFamilySharingAccessDenied
	}
	if requester.State != "active" || approver.State != "active" {
		return ErrFamilyDeviceRevoked
	}
	compartment := e.store.compartments[approval.ApproverCompartmentID]
	if compartment == nil || compartment.AdultID != approval.ApproverAdultID {
		return ErrFamilySharingAccessDenied
	}
	item, itemOK := compartment.Items[approval.ItemID]
	if !itemOK || item.CompartmentID != approval.ApproverCompartmentID || item.Version != approval.BaseVersion ||
		item.ContentSHA256 != approval.ExpectedContentSHA256 {
		return ErrFamilyDeviceSyncConflict
	}
	if approval.ActionSHA256 != familyDualAdultApprovalDigest(approval) {
		return ErrFamilySharingConflict
	}
	return nil
}

func familyDualAdultApprovalDigest(approval FamilyDualAdultApproval) string {
	payload, _ := json.Marshal(struct {
		RequesterAdultID       string `json:"requester_adult_id"`
		ApproverAdultID        string `json:"approver_adult_id"`
		RequesterDeviceID      string `json:"requester_device_id"`
		ApproverDeviceID       string `json:"approver_device_id"`
		RequesterCompartmentID string `json:"requester_compartment_id"`
		ApproverCompartmentID  string `json:"approver_compartment_id"`
		Purpose                string `json:"purpose"`
		OperationID            string `json:"operation_id"`
		ItemID                 string `json:"item_id"`
		BaseVersion            int    `json:"base_version"`
		ExpectedContentSHA256  string `json:"expected_content_sha256"`
		Title                  string `json:"title"`
		Body                   string `json:"body"`
	}{approval.RequesterAdultID, approval.ApproverAdultID, approval.RequesterDeviceID, approval.ApproverDeviceID,
		approval.RequesterCompartmentID, approval.ApproverCompartmentID, approval.Purpose, approval.OperationID,
		approval.ItemID, approval.BaseVersion, approval.ExpectedContentSHA256, approval.ProposedTitle, approval.ProposedBody})
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}

func familyDualAdultApprovalUseStateError(state string) error {
	switch state {
	case familyDualAdultApprovalCancelled:
		return ErrFamilyDualAdultApprovalCancelled
	case familyDualAdultApprovalRevoked:
		return ErrFamilyDualAdultApprovalRevoked
	case familyDualAdultApprovalConsumed:
		return ErrFamilyDualAdultApprovalReplay
	case "expired":
		return ErrFamilySharingExpired
	default:
		return nil
	}
}

func familyDualAdultParticipantDevice(approval FamilyDualAdultApproval, adultID, deviceID string) bool {
	return adultID == approval.RequesterAdultID && deviceID == approval.RequesterDeviceID ||
		adultID == approval.ApproverAdultID && deviceID == approval.ApproverDeviceID
}

func familyDualAdultConsentForActor(approval *FamilyDualAdultApproval, adultID, deviceID, consentID string) *FamilyDualAdultApprovalConsent {
	if approval == nil {
		return nil
	}
	if approval.RequesterConsent.ID == consentID && approval.RequesterConsent.AdultID == adultID && approval.RequesterConsent.DeviceID == deviceID {
		return &approval.RequesterConsent
	}
	if approval.ApproverConsent != nil && approval.ApproverConsent.ID == consentID && approval.ApproverConsent.AdultID == adultID && approval.ApproverConsent.DeviceID == deviceID {
		return approval.ApproverConsent
	}
	return nil
}

func validFamilyDualAdultConsent(approval FamilyDualAdultApproval, consent FamilyDualAdultApprovalConsent) bool {
	return consent.State == familyDualAdultConsentConfirmed && consent.ActionSHA256 == approval.ActionSHA256 &&
		consent.Purpose == approval.Purpose && consent.ExpiresAt.Equal(approval.ExpiresAt) &&
		((consent.AdultID == approval.RequesterAdultID && consent.DeviceID == approval.RequesterDeviceID && consent.CompartmentID == approval.RequesterCompartmentID) ||
			(consent.AdultID == approval.ApproverAdultID && consent.DeviceID == approval.ApproverDeviceID && consent.CompartmentID == approval.ApproverCompartmentID))
}

func cloneFamilyDualAdultApproval(approval FamilyDualAdultApproval) FamilyDualAdultApproval {
	if approval.ApproverConsent != nil {
		consent := *approval.ApproverConsent
		approval.ApproverConsent = &consent
	}
	if approval.ApprovedAt != nil {
		at := *approval.ApprovedAt
		approval.ApprovedAt = &at
	}
	if approval.ConsumedAt != nil {
		at := *approval.ConsumedAt
		approval.ConsumedAt = &at
	}
	if approval.CancelledAt != nil {
		at := *approval.CancelledAt
		approval.CancelledAt = &at
	}
	if approval.RevokedAt != nil {
		at := *approval.RevokedAt
		approval.RevokedAt = &at
	}
	return approval
}
