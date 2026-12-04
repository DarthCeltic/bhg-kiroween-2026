package context

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// FamilySharingContractVersion versions the synthetic adult-compartment API.
	FamilySharingContractVersion                  = "bhg.family-sharing.v1"
	FamilySharingHouseholdExitContractVersion     = "bhg.family-sharing.household-exit.v1"
	FamilySharingCopyDispositionContractVersion   = "bhg.family-sharing.copy-disposition.v1"
	FamilySharingCopyDispositionContractVersionV2 = "bhg.family-sharing.copy-disposition.v2"
	FamilyDeviceSyncContractVersion               = "bhg.family-device-sync.v2"
	// FamilySharingScopePassportItemRead is deliberately limited to one exact item.
	FamilySharingScopePassportItemRead         = "passport.item.read"
	FamilySharingRetentionSessionOnly          = "process_session_only"
	FamilySharingRecoverySessionOnly           = "not_recovered_after_restart"
	FamilySharingRetentionStoreCandidate       = "service_owned_privatepersonal_candidate_unqualified"
	FamilySharingRecoveryStoreCandidate        = "close_reopen_readback_candidate_platform_unqualified"
	FamilySharingDevicePairingStatus           = "not_qualified"
	FamilySharingStateVersion                  = 8
	FamilySharingInvitationStateDeclined       = "declined"
	FamilySharingInvitationStateCancelled      = "cancelled"
	FamilySharingGrantStateSurrendered         = "surrendered"
	FamilyDeviceApprovalStateVersion           = 1
	FamilySharingMaxInviteSeconds              = 30 * 24 * 60 * 60
	FamilySharingMinInviteSeconds              = 60
	maxFamilyCompartments                      = 32
	maxFamilyItemsPerCompartment               = 100
	maxFamilyInvitations                       = 500
	maxFamilyTitleRunes                        = 120
	maxFamilyBodyRunes                         = 8000
	maxFamilyPurposeRunes                      = 160
	maxFamilySyntheticSourceBytes              = 64 << 10
	maxFamilyCitationBytes                     = 4 << 10
	familySharingLegacyStateVersion            = 1
	familySharingPreviousStateVersion          = 2
	familySharingCancellationStateVersion      = 3
	familySharingSurrenderStateVersion         = 4
	familySharingCopyDispositionStateVersion   = 5
	familySharingHouseholdExitStateVersion     = 6
	familySharingPrincipalBindingStateVersion  = 7
	familySharingCopyDispositionV2StateVersion = 8
)

// FamilySharingMaxSyntheticSourceBytes bounds exact synthetic source bytes
// supplied by an independent reader before they are copied or cited.
const FamilySharingMaxSyntheticSourceBytes = maxFamilySyntheticSourceBytes

var (
	ErrFamilySharingInvalid      = errors.New("invalid family sharing request")
	ErrFamilySharingNotFound     = errors.New("family sharing item or invitation not found")
	ErrFamilySharingAccessDenied = errors.New("family sharing access denied")
	ErrFamilySharingConflict     = errors.New("family sharing state changed")
	ErrFamilySharingExpired      = errors.New("family sharing grant expired")
	ErrFamilySharingLimit        = errors.New("family sharing session capacity reached")
)

// FamilySharingOverview exposes only the authenticated adult's private
// compartment plus metadata for invitations and grants addressed to them.
// Item content is returned only by ReadFamilySharingItem.
type FamilySharingOverview struct {
	ContractVersion string                     `json:"contract_version"`
	AdultID         string                     `json:"adult_id"`
	CompartmentID   string                     `json:"compartment_id"`
	Retention       string                     `json:"retention"`
	Recovery        string                     `json:"recovery"`
	DevicePairing   string                     `json:"device_pairing"`
	Revision        uint64                     `json:"revision"`
	Items           []FamilySharingItemSummary `json:"items"`
	Devices         []FamilySharingDevice      `json:"devices"`
	SyncCursor      uint64                     `json:"sync_cursor"`
	IncomingInvites []FamilySharingInvitation  `json:"incoming_invitations"`
	OutgoingInvites []FamilySharingInvitation  `json:"outgoing_invitations"`
	IncomingGrants  []FamilySharingGrant       `json:"incoming_grants"`
	OutgoingGrants  []FamilySharingGrant       `json:"outgoing_grants"`
}

// FamilySharingItemSummary does not include the saved wording.
type FamilySharingItemSummary struct {
	ID            string    `json:"id"`
	CompartmentID string    `json:"compartment_id"`
	Title         string    `json:"title"`
	ContentSHA256 string    `json:"content_sha256"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
}

// FamilySharingItem is synthetic owner-entered Passport content. The store
// itself is in memory; the privatepersonal candidate can persist its snapshot.
type FamilySharingItem struct {
	ID            string    `json:"id"`
	CompartmentID string    `json:"compartment_id"`
	Title         string    `json:"title"`
	Body          string    `json:"body"`
	ContentSHA256 string    `json:"content_sha256"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	FamilySharingSourceCitation
}

// FamilySharingSourceCitation records one exact synthetic UTF-8 source span.
// Its source bytes are not retained by the family store; the reference and
// hashes do not establish source authenticity or real owner review.
type FamilySharingSourceCitation struct {
	SourceID       string `json:"source_id,omitempty"`
	SourceRef      string `json:"source_ref,omitempty"`
	SourceSHA256   string `json:"source_sha256,omitempty"`
	StartByte      int    `json:"citation_start_byte,omitempty"`
	EndByte        int    `json:"citation_end_byte,omitempty"`
	Quote          string `json:"citation_quote,omitempty"`
	QuoteSHA256    string `json:"citation_quote_sha256,omitempty"`
	CitationSHA256 string `json:"citation_sha256,omitempty"`
}

// FamilySharingSyntheticSourceInput is checked against exact source bytes at
// creation. It cannot import a provider source or qualify a durable source link.
type FamilySharingSyntheticSourceInput struct {
	SourceID    string
	SourceRef   string
	SourceBytes []byte
	StartByte   int
	EndByte     int
}

// FamilySharingInvitation is scoped to one item and one verified synthetic adult.
type FamilySharingInvitation struct {
	ID                 string    `json:"id"`
	SharerAdultID      string    `json:"sharer_adult_id"`
	RecipientAdultID   string    `json:"recipient_adult_id"`
	CompartmentID      string    `json:"compartment_id"`
	ItemID             string    `json:"item_id"`
	ItemTitle          string    `json:"item_title"`
	ItemVersion        int       `json:"item_version"` // Zero is legacy metadata and never authorizes acceptance.
	ItemContentSHA256  string    `json:"item_content_sha256"`
	ItemCitationSHA256 string    `json:"item_citation_sha256,omitempty"`
	Scope              string    `json:"scope"`
	Purpose            string    `json:"purpose"`
	State              string    `json:"state"`
	CreatedAt          time.Time `json:"created_at"`
	ExpiresAt          time.Time `json:"expires_at"`
	GrantID            string    `json:"grant_id,omitempty"`
}

// FamilySharingGrant authorizes a recipient to read one exact item until its
// expiry or either adult ends the share. It cannot authorize a compartment listing.
type FamilySharingGrant struct {
	ID               string     `json:"id"`
	InvitationID     string     `json:"invitation_id"`
	SharerAdultID    string     `json:"sharer_adult_id"`
	RecipientAdultID string     `json:"recipient_adult_id"`
	CompartmentID    string     `json:"compartment_id"`
	ItemID           string     `json:"item_id"`
	Scope            string     `json:"scope"`
	Purpose          string     `json:"purpose"`
	State            string     `json:"state"`
	GrantedAt        time.Time  `json:"granted_at"`
	ExpiresAt        time.Time  `json:"expires_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	SurrenderedAt    *time.Time `json:"surrendered_at,omitempty"`
}

// FamilySharingHouseholdExitImpact is a redacted point-in-time preview for
// one synthetic adult. Counts describe the exact state revision reviewed;
// item wording and recipient copies are never returned.
type FamilySharingHouseholdExitImpact struct {
	AdultID                string `json:"adult_id"`
	CompartmentID          string `json:"compartment_id"`
	Revision               uint64 `json:"revision"`
	PendingInvitations     int    `json:"pending_invitations"`
	ActiveGrants           int    `json:"active_grants"`
	ExpiredGrantsClosed    int    `json:"expired_grants_closed"`
	ActiveDevices          int    `json:"active_devices"`
	LiveDeviceActions      int    `json:"live_device_actions"`
	ExpiredDeviceActions   int    `json:"expired_device_actions"`
	CompletedDeviceActions int    `json:"completed_device_actions"`
	PrivateItemsPreserved  int    `json:"private_items_preserved"`
	RecipientCopies        string `json:"recipient_copies"`
	DeletionStatus         string `json:"deletion_status"`
	SecureErasureStatus    string `json:"secure_erasure_status"`
}

// FamilySharingHouseholdExitReceipt records one confirmed synthetic adult
// exit. It is a redacted metadata receipt, not evidence of remote copy removal
// or secure erasure.
type FamilySharingHouseholdExitReceipt struct {
	AdultID                     string    `json:"adult_id"`
	CompartmentID               string    `json:"compartment_id"`
	State                       string    `json:"state"`
	ReviewedRevision            uint64    `json:"reviewed_revision"`
	Revision                    uint64    `json:"revision"`
	ExitedAt                    time.Time `json:"exited_at"`
	PendingInvitationsCancelled int       `json:"pending_invitations_cancelled"`
	ActiveGrantsRevoked         int       `json:"active_grants_revoked"`
	ExpiredGrantsClosed         int       `json:"expired_grants_closed"`
	DevicesRevoked              int       `json:"devices_revoked"`
	DeviceActionsRevoked        int       `json:"device_actions_revoked"`
	ExpiredDeviceActions        int       `json:"expired_device_actions"`
	CompletedDeviceActions      int       `json:"completed_device_actions_retained"`
	PrivateItemsPreserved       int       `json:"private_items_preserved"`
	RecipientCopies             string    `json:"recipient_copies"`
	DeletionStatus              string    `json:"deletion_status"`
	SecureErasureStatus         string    `json:"secure_erasure_status"`
}

// FamilySharingPrincipalIdentity is returned only by the authenticated
// family-principal resolver. Both identifiers are synthetic until a separate
// adult-identity provider is qualified; IdentityRevision prevents a stale
// resolver result from reusing a previously bound compartment.
type FamilySharingPrincipalIdentity struct {
	PassportOwnerID  string
	AdultID          string
	IdentityRevision uint64
}

// FamilySharingPrincipalBinding permanently binds one synthetic Passport
// owner principal and identity revision to one adult's private compartment.
// It grants no cross-compartment read access.
type FamilySharingPrincipalBinding struct {
	PassportOwnerID  string `json:"passport_owner_id"`
	AdultID          string `json:"adult_id"`
	CompartmentID    string `json:"compartment_id"`
	IdentityRevision uint64 `json:"identity_revision"`
}

const (
	FamilySharingHouseholdExitStateExited             = "exited"
	FamilySharingHouseholdExitCopiesMayRemain         = "recipient_copies_may_remain_outside_bhg_control"
	FamilySharingHouseholdExitDeletionNotPerformed    = "no_copy_deletion_performed"
	FamilySharingHouseholdExitSecureErasureNotClaimed = "not_claimed"
)

type familySharingCompartment struct {
	ID      string
	AdultID string
	Items   map[string]FamilySharingItem
}

// FamilySharingStoreSnapshot is the versioned state format used by the
// service-owned privatepersonal candidate. It contains synthetic adult IDs,
// item text, exact invitations, grants, device sync, and approval challenges.
// It must never be exposed as a raw API response or treated as proof of
// qualified storage, device pairing, or identity.
type FamilySharingStoreSnapshot struct {
	Version               int                                   `json:"version"`
	DeviceSyncVersion     int                                   `json:"device_sync_version,omitempty"`
	DeviceApprovalVersion int                                   `json:"device_approval_version,omitempty"`
	Revision              uint64                                `json:"revision"`
	Compartments          []FamilySharingCompartmentRecord      `json:"compartments"`
	Invitations           []FamilySharingInvitation             `json:"invitations"`
	Grants                []FamilySharingGrant                  `json:"grants"`
	Devices               []FamilySharingDevice                 `json:"devices,omitempty"`
	DeviceEvents          []FamilyDeviceSyncEvent               `json:"device_events,omitempty"`
	DeviceOperations      []FamilyDeviceSyncOperation           `json:"device_operations,omitempty"`
	DeviceCursors         []FamilyDeviceCursor                  `json:"device_cursors,omitempty"`
	DeviceAckReceipts     []FamilyDeviceSyncAckReceipt          `json:"device_ack_receipts,omitempty"`
	DeviceApprovals       []FamilyDeviceActionApproval          `json:"device_approvals,omitempty"`
	CopyDispositions      []FamilySharingCopyDispositionReceipt `json:"copy_dispositions,omitempty"`
	HouseholdExits        []FamilySharingHouseholdExitReceipt   `json:"household_exits,omitempty"`
	PrincipalBindings     []FamilySharingPrincipalBinding       `json:"principal_bindings,omitempty"`
}

type FamilySharingCompartmentRecord struct {
	ID      string              `json:"id"`
	AdultID string              `json:"adult_id"`
	Items   []FamilySharingItem `json:"items"`
}

// FamilySharingStore is an in-memory synthetic two-adult rehearsal. It has no
// persistence, pairing, custody policy, or identity provider of its own.
type FamilySharingStore struct {
	mu                sync.RWMutex
	now               func() time.Time
	compartments      map[string]*familySharingCompartment
	byAdult           map[string]string
	invitations       map[string]FamilySharingInvitation
	grants            map[string]FamilySharingGrant
	devices           map[string]FamilySharingDevice
	deviceEvents      []FamilyDeviceSyncEvent
	deviceOps         map[string]FamilyDeviceSyncOperation
	deviceCursors     map[string]uint64
	deviceAckReceipts map[string]FamilyDeviceSyncAckReceipt
	deviceApprovals   map[string]FamilyDeviceActionApproval
	copyDispositions  map[string]FamilySharingCopyDispositionReceipt
	householdExits    map[string]FamilySharingHouseholdExitReceipt
	principalBindings map[string]FamilySharingPrincipalBinding
	ownerByAdult      map[string]string
	revision          uint64
}

func NewFamilySharingStore() *FamilySharingStore {
	return NewFamilySharingStoreWithClock(time.Now)
}

// NewFamilySharingStoreWithClock provides deterministic expiry checks in tests.
func NewFamilySharingStoreWithClock(now func() time.Time) *FamilySharingStore {
	if now == nil {
		now = time.Now
	}
	return &FamilySharingStore{
		now:               now,
		compartments:      make(map[string]*familySharingCompartment),
		byAdult:           make(map[string]string),
		invitations:       make(map[string]FamilySharingInvitation),
		grants:            make(map[string]FamilySharingGrant),
		devices:           make(map[string]FamilySharingDevice),
		deviceEvents:      make([]FamilyDeviceSyncEvent, 0),
		deviceOps:         make(map[string]FamilyDeviceSyncOperation),
		deviceCursors:     make(map[string]uint64),
		deviceAckReceipts: make(map[string]FamilyDeviceSyncAckReceipt),
		deviceApprovals:   make(map[string]FamilyDeviceActionApproval),
		copyDispositions:  make(map[string]FamilySharingCopyDispositionReceipt),
		householdExits:    make(map[string]FamilySharingHouseholdExitReceipt),
		principalBindings: make(map[string]FamilySharingPrincipalBinding),
		ownerByAdult:      make(map[string]string),
	}
}

// SnapshotState returns a detached, versioned persistence representation. It
// preserves exact compartment ownership and grant scope while avoiding maps so
// the encoding remains stable across process close/reopen.
func (s *FamilySharingStore) SnapshotState() FamilySharingStoreSnapshot {
	if s == nil {
		return FamilySharingStoreSnapshot{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	state := FamilySharingStoreSnapshot{
		Version: FamilySharingStateVersion, DeviceSyncVersion: FamilyDeviceSyncStateVersion,
		DeviceApprovalVersion: FamilyDeviceApprovalStateVersion, Revision: s.revision,
		Compartments:      make([]FamilySharingCompartmentRecord, 0, len(s.compartments)),
		Invitations:       make([]FamilySharingInvitation, 0, len(s.invitations)),
		Grants:            make([]FamilySharingGrant, 0, len(s.grants)),
		Devices:           make([]FamilySharingDevice, 0, len(s.devices)),
		DeviceEvents:      append([]FamilyDeviceSyncEvent(nil), s.deviceEvents...),
		DeviceOperations:  make([]FamilyDeviceSyncOperation, 0, len(s.deviceOps)),
		DeviceCursors:     make([]FamilyDeviceCursor, 0, len(s.deviceCursors)),
		DeviceAckReceipts: make([]FamilyDeviceSyncAckReceipt, 0, len(s.deviceAckReceipts)),
		DeviceApprovals:   make([]FamilyDeviceActionApproval, 0, len(s.deviceApprovals)),
		CopyDispositions:  make([]FamilySharingCopyDispositionReceipt, 0, len(s.copyDispositions)),
		HouseholdExits:    make([]FamilySharingHouseholdExitReceipt, 0, len(s.householdExits)),
		PrincipalBindings: make([]FamilySharingPrincipalBinding, 0, len(s.principalBindings)),
	}
	for _, compartment := range s.compartments {
		record := FamilySharingCompartmentRecord{ID: compartment.ID, AdultID: compartment.AdultID, Items: make([]FamilySharingItem, 0, len(compartment.Items))}
		for _, item := range compartment.Items {
			record.Items = append(record.Items, item)
		}
		sort.Slice(record.Items, func(i, j int) bool { return record.Items[i].ID < record.Items[j].ID })
		state.Compartments = append(state.Compartments, record)
	}
	for _, invitation := range s.invitations {
		state.Invitations = append(state.Invitations, invitation)
	}
	for _, grant := range s.grants {
		state.Grants = append(state.Grants, cloneFamilyGrant(grant))
	}
	for _, device := range s.devices {
		state.Devices = append(state.Devices, cloneFamilyDevice(device))
	}
	for _, operation := range s.deviceOps {
		state.DeviceOperations = append(state.DeviceOperations, operation)
	}
	for adultID, cursor := range s.deviceCursors {
		state.DeviceCursors = append(state.DeviceCursors, FamilyDeviceCursor{AdultID: adultID, Cursor: cursor})
	}
	for _, receipt := range s.deviceAckReceipts {
		state.DeviceAckReceipts = append(state.DeviceAckReceipts, receipt)
	}
	for _, approval := range s.deviceApprovals {
		state.DeviceApprovals = append(state.DeviceApprovals, cloneFamilyDeviceActionApproval(approval))
	}
	for _, receipt := range s.copyDispositions {
		state.CopyDispositions = append(state.CopyDispositions, receipt)
	}
	for _, receipt := range s.householdExits {
		state.HouseholdExits = append(state.HouseholdExits, receipt)
	}
	for _, binding := range s.principalBindings {
		state.PrincipalBindings = append(state.PrincipalBindings, binding)
	}
	sort.Slice(state.Compartments, func(i, j int) bool { return state.Compartments[i].ID < state.Compartments[j].ID })
	sort.Slice(state.Invitations, func(i, j int) bool { return state.Invitations[i].ID < state.Invitations[j].ID })
	sort.Slice(state.Grants, func(i, j int) bool { return state.Grants[i].ID < state.Grants[j].ID })
	sort.Slice(state.Devices, func(i, j int) bool { return state.Devices[i].ID < state.Devices[j].ID })
	sort.Slice(state.DeviceEvents, func(i, j int) bool {
		if state.DeviceEvents[i].AdultID == state.DeviceEvents[j].AdultID {
			return state.DeviceEvents[i].Cursor < state.DeviceEvents[j].Cursor
		}
		return state.DeviceEvents[i].AdultID < state.DeviceEvents[j].AdultID
	})
	sort.Slice(state.DeviceOperations, func(i, j int) bool { return state.DeviceOperations[i].ID < state.DeviceOperations[j].ID })
	sort.Slice(state.DeviceCursors, func(i, j int) bool { return state.DeviceCursors[i].AdultID < state.DeviceCursors[j].AdultID })
	sort.Slice(state.DeviceAckReceipts, func(i, j int) bool { return state.DeviceAckReceipts[i].DeviceID < state.DeviceAckReceipts[j].DeviceID })
	sort.Slice(state.DeviceApprovals, func(i, j int) bool { return state.DeviceApprovals[i].ID < state.DeviceApprovals[j].ID })
	sort.Slice(state.CopyDispositions, func(i, j int) bool { return state.CopyDispositions[i].GrantID < state.CopyDispositions[j].GrantID })
	sort.Slice(state.HouseholdExits, func(i, j int) bool { return state.HouseholdExits[i].AdultID < state.HouseholdExits[j].AdultID })
	sort.Slice(state.PrincipalBindings, func(i, j int) bool {
		return state.PrincipalBindings[i].PassportOwnerID < state.PrincipalBindings[j].PassportOwnerID
	})
	return state
}

// NewFamilySharingStoreFromSnapshot restores candidate state after a store
// reopen. It validates cross-references, item digests, and one-item scopes
// before making the restored state available to any caller.
func NewFamilySharingStoreFromSnapshot(snapshot FamilySharingStoreSnapshot, now func() time.Time) (*FamilySharingStore, error) {
	if snapshot.Version != FamilySharingStateVersion && snapshot.Version != familySharingPrincipalBindingStateVersion && snapshot.Version != familySharingHouseholdExitStateVersion && snapshot.Version != familySharingCopyDispositionStateVersion && snapshot.Version != familySharingSurrenderStateVersion && snapshot.Version != familySharingCancellationStateVersion &&
		snapshot.Version != familySharingPreviousStateVersion && snapshot.Version != familySharingLegacyStateVersion ||
		len(snapshot.Compartments) > maxFamilyCompartments || len(snapshot.CopyDispositions) > maxFamilyInvitations ||
		len(snapshot.Invitations) > maxFamilyInvitations || len(snapshot.Grants) > maxFamilyInvitations || len(snapshot.HouseholdExits) > maxFamilyCompartments ||
		len(snapshot.PrincipalBindings) > maxFamilyCompartments {
		return nil, ErrFamilySharingInvalid
	}
	if snapshot.Version < familySharingCopyDispositionStateVersion && len(snapshot.CopyDispositions) != 0 ||
		snapshot.Version < familySharingHouseholdExitStateVersion && len(snapshot.HouseholdExits) != 0 ||
		snapshot.Version < familySharingPrincipalBindingStateVersion && len(snapshot.PrincipalBindings) != 0 {
		return nil, ErrFamilySharingInvalid
	}
	if snapshot.DeviceSyncVersion != 0 && snapshot.DeviceSyncVersion != familyDeviceSyncPreviousStateVersion &&
		snapshot.DeviceSyncVersion != familyDeviceSyncAckStateVersion && snapshot.DeviceSyncVersion != FamilyDeviceSyncStateVersion ||
		snapshot.DeviceSyncVersion == 0 && (len(snapshot.Devices) != 0 || len(snapshot.DeviceEvents) != 0 || len(snapshot.DeviceOperations) != 0 || len(snapshot.DeviceCursors) != 0) ||
		snapshot.DeviceSyncVersion < familyDeviceSyncAckStateVersion && len(snapshot.DeviceAckReceipts) != 0 {
		return nil, ErrFamilySharingInvalid
	}
	if snapshot.DeviceApprovalVersion != 0 && snapshot.DeviceApprovalVersion != FamilyDeviceApprovalStateVersion ||
		snapshot.DeviceApprovalVersion == 0 && len(snapshot.DeviceApprovals) != 0 {
		return nil, ErrFamilySharingInvalid
	}
	legacyDeviceState := snapshot.DeviceSyncVersion == 0
	store := NewFamilySharingStoreWithClock(now)
	store.revision = snapshot.Revision
	minimumRevision := uint64(len(snapshot.Compartments) + len(snapshot.Invitations) + len(snapshot.Grants))
	for _, record := range snapshot.Compartments {
		if !validFamilyID(record.ID, "fcomp") || !validSyntheticAdultID(record.AdultID) || len(record.Items) > maxFamilyItemsPerCompartment ||
			store.compartments[record.ID] != nil || store.byAdult[record.AdultID] != "" {
			return nil, ErrFamilySharingInvalid
		}
		compartment := &familySharingCompartment{ID: record.ID, AdultID: record.AdultID, Items: make(map[string]FamilySharingItem, len(record.Items))}
		for _, item := range record.Items {
			if legacyDeviceState {
				if item.Version == 0 {
					item.Version = 1
				}
				if item.UpdatedAt.IsZero() {
					item.UpdatedAt = item.CreatedAt
				}
				if item.Version != 1 {
					return nil, ErrFamilySharingInvalid
				}
			}
			if !validFamilyID(item.ID, "fitem") || item.CompartmentID != record.ID || !validFamilySharingText(item.Title, maxFamilyTitleRunes, false) ||
				!validFamilySharingText(item.Body, maxFamilyBodyRunes, true) || item.ContentSHA256 != familySharingDigest(item.Title, item.Body) ||
				!validFamilySourceCitation(item.FamilySharingSourceCitation) ||
				item.Version < 1 || item.CreatedAt.IsZero() || item.UpdatedAt.IsZero() || item.UpdatedAt.Before(item.CreatedAt) || compartment.Items[item.ID] != (FamilySharingItem{}) {
				return nil, ErrFamilySharingInvalid
			}
			minimumRevision += uint64(item.Version)
			for _, existing := range store.compartments {
				if _, exists := existing.Items[item.ID]; exists {
					return nil, ErrFamilySharingInvalid
				}
			}
			compartment.Items[item.ID] = item
		}
		store.compartments[record.ID] = compartment
		store.byAdult[record.AdultID] = record.ID
	}
	for _, binding := range snapshot.PrincipalBindings {
		compartment := store.compartments[binding.CompartmentID]
		if !validSyntheticPassportOwnerID(binding.PassportOwnerID) || !validSyntheticAdultID(binding.AdultID) ||
			binding.IdentityRevision == 0 || binding.IdentityRevision > uint64(1<<63-1) || compartment == nil || compartment.AdultID != binding.AdultID ||
			store.principalBindings[binding.PassportOwnerID].PassportOwnerID != "" || store.ownerByAdult[binding.AdultID] != "" {
			return nil, ErrFamilySharingInvalid
		}
		store.principalBindings[binding.PassportOwnerID] = binding
		store.ownerByAdult[binding.AdultID] = binding.PassportOwnerID
		minimumRevision++
	}
	for _, invitation := range snapshot.Invitations {
		if !validFamilyID(invitation.ID, "finvite") || !validSyntheticAdultID(invitation.SharerAdultID) || !validSyntheticAdultID(invitation.RecipientAdultID) ||
			invitation.SharerAdultID == invitation.RecipientAdultID || invitation.Scope != FamilySharingScopePassportItemRead ||
			invitation.ItemVersion < 0 || invitation.ItemCitationSHA256 != "" && !validFamilyDigest(invitation.ItemCitationSHA256) ||
			!validFamilySharingText(invitation.Purpose, maxFamilyPurposeRunes, false) || invitation.CreatedAt.IsZero() || invitation.ExpiresAt.IsZero() ||
			!invitation.ExpiresAt.After(invitation.CreatedAt) || store.invitations[invitation.ID].ID != "" {
			return nil, ErrFamilySharingInvalid
		}
		compartment := store.compartments[invitation.CompartmentID]
		if compartment == nil || compartment.AdultID != invitation.SharerAdultID {
			return nil, ErrFamilySharingInvalid
		}
		item, ok := compartment.Items[invitation.ItemID]
		if !ok {
			return nil, ErrFamilySharingInvalid
		}
		invitationContentMatchesCurrentItem := item.Title == invitation.ItemTitle && item.ContentSHA256 == invitation.ItemContentSHA256 &&
			item.CitationSHA256 == invitation.ItemCitationSHA256
		// Versionless legacy invitations remain loadable, but are stale at recipient readback and fail acceptance.
		invitationVersionMatchesCurrentItem := invitation.ItemVersion == 0 || item.Version == invitation.ItemVersion
		invitationMatchesCurrentItem := invitationContentMatchesCurrentItem && invitationVersionMatchesCurrentItem
		switch invitation.State {
		case "pending":
			if !invitationMatchesCurrentItem || invitation.GrantID != "" {
				return nil, ErrFamilySharingInvalid
			}
		case "stale":
			if (invitation.ItemVersion > 0 && invitationMatchesCurrentItem) || invitation.GrantID != "" {
				return nil, ErrFamilySharingInvalid
			}
			minimumRevision++
		case "expired":
			if invitation.GrantID != "" {
				return nil, ErrFamilySharingInvalid
			}
			minimumRevision++
		case FamilySharingInvitationStateDeclined:
			if snapshot.Version < familySharingPreviousStateVersion || invitation.GrantID != "" {
				return nil, ErrFamilySharingInvalid
			}
			minimumRevision++
		case FamilySharingInvitationStateCancelled:
			if snapshot.Version < familySharingCancellationStateVersion || invitation.GrantID != "" {
				return nil, ErrFamilySharingInvalid
			}
			minimumRevision++
		case "accepted":
			if !validFamilyID(invitation.GrantID, "fgrant") {
				return nil, ErrFamilySharingInvalid
			}
		default:
			return nil, ErrFamilySharingInvalid
		}
		store.invitations[invitation.ID] = invitation
	}
	for _, grant := range snapshot.Grants {
		if !validFamilyID(grant.ID, "fgrant") || !validFamilyID(grant.InvitationID, "finvite") || !validSyntheticAdultID(grant.SharerAdultID) ||
			!validSyntheticAdultID(grant.RecipientAdultID) || grant.SharerAdultID == grant.RecipientAdultID || grant.Scope != FamilySharingScopePassportItemRead ||
			!validFamilySharingText(grant.Purpose, maxFamilyPurposeRunes, false) || grant.GrantedAt.IsZero() || grant.ExpiresAt.IsZero() ||
			!grant.ExpiresAt.After(grant.GrantedAt) || store.grants[grant.ID].ID != "" {
			return nil, ErrFamilySharingInvalid
		}
		invitation, ok := store.invitations[grant.InvitationID]
		if !ok || invitation.State != "accepted" || invitation.GrantID != grant.ID || invitation.SharerAdultID != grant.SharerAdultID ||
			invitation.RecipientAdultID != grant.RecipientAdultID || invitation.CompartmentID != grant.CompartmentID || invitation.ItemID != grant.ItemID ||
			invitation.Scope != grant.Scope || invitation.Purpose != grant.Purpose || !invitation.ExpiresAt.Equal(grant.ExpiresAt) {
			return nil, ErrFamilySharingInvalid
		}
		if grant.State != "active" && grant.State != "revoked" && grant.State != "expired" && grant.State != FamilySharingGrantStateSurrendered {
			return nil, ErrFamilySharingInvalid
		}
		if grant.State == "revoked" && (grant.RevokedAt == nil || grant.RevokedAt.IsZero()) || grant.State != "revoked" && grant.RevokedAt != nil ||
			grant.State == FamilySharingGrantStateSurrendered && (snapshot.Version < familySharingSurrenderStateVersion || grant.SurrenderedAt == nil || grant.SurrenderedAt.IsZero()) ||
			grant.State != FamilySharingGrantStateSurrendered && grant.SurrenderedAt != nil {
			return nil, ErrFamilySharingInvalid
		}
		if grant.GrantedAt.Before(invitation.CreatedAt) || !grant.GrantedAt.Before(invitation.ExpiresAt) ||
			grant.State == "revoked" && (grant.RevokedAt.Before(grant.GrantedAt) || !grant.RevokedAt.Before(grant.ExpiresAt)) ||
			grant.State == FamilySharingGrantStateSurrendered && (grant.SurrenderedAt.Before(grant.GrantedAt) || !grant.SurrenderedAt.Before(grant.ExpiresAt)) {
			return nil, ErrFamilySharingInvalid
		}
		if grant.State == "revoked" || grant.State == FamilySharingGrantStateSurrendered {
			minimumRevision++
		}
		store.grants[grant.ID] = cloneFamilyGrant(grant)
	}
	if err := restoreFamilySharingCopyDispositions(store, snapshot, &minimumRevision); err != nil {
		return nil, err
	}
	for _, invitation := range store.invitations {
		if invitation.State == "accepted" {
			grant, ok := store.grants[invitation.GrantID]
			if !ok || grant.InvitationID != invitation.ID {
				return nil, ErrFamilySharingInvalid
			}
		}
	}
	if err := restoreFamilyDeviceSyncState(store, snapshot, legacyDeviceState, snapshot.DeviceSyncVersion, &minimumRevision); err != nil {
		return nil, err
	}
	if err := restoreFamilyDeviceApprovals(store, snapshot, &minimumRevision); err != nil {
		return nil, err
	}
	if err := restoreFamilySharingHouseholdExits(store, snapshot, &minimumRevision); err != nil {
		return nil, err
	}
	if snapshot.Revision < minimumRevision {
		return nil, ErrFamilySharingInvalid
	}
	return store, nil
}

func (s *FamilySharingStore) Overview(adultID string) (FamilySharingOverview, error) {
	if s == nil || !validSyntheticAdultID(adultID) {
		return FamilySharingOverview{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	compartment, err := s.ensureCompartmentLocked(adultID)
	if err != nil {
		return FamilySharingOverview{}, err
	}
	now := s.now().UTC()
	result := FamilySharingOverview{
		ContractVersion: FamilySharingContractVersion,
		AdultID:         adultID,
		CompartmentID:   compartment.ID,
		Retention:       FamilySharingRetentionSessionOnly,
		Recovery:        FamilySharingRecoverySessionOnly,
		DevicePairing:   FamilySharingDevicePairingStatus,
		Revision:        s.revision,
		Items:           make([]FamilySharingItemSummary, 0, len(compartment.Items)),
		Devices:         make([]FamilySharingDevice, 0),
		SyncCursor:      s.deviceCursors[adultID],
		IncomingInvites: make([]FamilySharingInvitation, 0),
		OutgoingInvites: make([]FamilySharingInvitation, 0),
		IncomingGrants:  make([]FamilySharingGrant, 0),
		OutgoingGrants:  make([]FamilySharingGrant, 0),
	}
	for _, item := range compartment.Items {
		result.Items = append(result.Items, summarizeFamilyItem(item))
	}
	for _, device := range s.devices {
		if device.AdultID == adultID {
			result.Devices = append(result.Devices, cloneFamilyDevice(device))
		}
	}
	for _, invitation := range s.invitations {
		if invitation.State == "pending" && !now.Before(invitation.ExpiresAt) {
			invitation.State = "expired"
		} else if invitation.State == "pending" {
			compartment := s.compartments[invitation.CompartmentID]
			item, exists := FamilySharingItem{}, false
			if compartment != nil {
				item, exists = compartment.Items[invitation.ItemID]
			}
			if !exists || !familyInvitationMatchesExactItem(invitation, item) {
				invitation.State = "stale"
			}
		}
		if invitation.RecipientAdultID == adultID {
			result.IncomingInvites = append(result.IncomingInvites, invitation)
		}
		if invitation.SharerAdultID == adultID {
			result.OutgoingInvites = append(result.OutgoingInvites, invitation)
		}
	}
	for _, grant := range s.grants {
		grant = stateFamilyGrant(grant, now)
		if grant.RecipientAdultID == adultID {
			result.IncomingGrants = append(result.IncomingGrants, cloneFamilyGrant(grant))
		}
		if grant.SharerAdultID == adultID {
			result.OutgoingGrants = append(result.OutgoingGrants, cloneFamilyGrant(grant))
		}
	}
	sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].CreatedAt.After(result.Items[j].CreatedAt) })
	sort.Slice(result.Devices, func(i, j int) bool { return result.Devices[i].CreatedAt.Before(result.Devices[j].CreatedAt) })
	sort.Slice(result.IncomingInvites, func(i, j int) bool {
		return result.IncomingInvites[i].CreatedAt.After(result.IncomingInvites[j].CreatedAt)
	})
	sort.Slice(result.OutgoingInvites, func(i, j int) bool {
		return result.OutgoingInvites[i].CreatedAt.After(result.OutgoingInvites[j].CreatedAt)
	})
	sort.Slice(result.IncomingGrants, func(i, j int) bool {
		return result.IncomingGrants[i].GrantedAt.After(result.IncomingGrants[j].GrantedAt)
	})
	sort.Slice(result.OutgoingGrants, func(i, j int) bool {
		return result.OutgoingGrants[i].GrantedAt.After(result.OutgoingGrants[j].GrantedAt)
	})
	return result, nil
}

// BindPassportOwnerToAdult resolves an authenticated synthetic Passport owner
// to exactly one adult compartment. The binding is immutable for that owner
// and identity revision. A different owner cannot claim an already-bound
// adult, and a changed revision or adult identity fails closed.
func (s *FamilySharingStore) BindPassportOwnerToAdult(identity FamilySharingPrincipalIdentity) (FamilySharingPrincipalBinding, error) {
	if s == nil || !validSyntheticPassportOwnerID(identity.PassportOwnerID) || !validSyntheticAdultID(identity.AdultID) ||
		identity.IdentityRevision == 0 || identity.IdentityRevision > uint64(1<<63-1) {
		return FamilySharingPrincipalBinding{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, ok := s.principalBindings[identity.PassportOwnerID]; ok {
		if existing.AdultID != identity.AdultID {
			return FamilySharingPrincipalBinding{}, ErrFamilySharingAccessDenied
		}
		if existing.IdentityRevision != identity.IdentityRevision {
			return FamilySharingPrincipalBinding{}, ErrFamilySharingConflict
		}
		compartment := s.compartments[existing.CompartmentID]
		if compartment == nil || compartment.AdultID != existing.AdultID || s.byAdult[existing.AdultID] != existing.CompartmentID {
			return FamilySharingPrincipalBinding{}, ErrFamilySharingConflict
		}
		return existing, nil
	}
	if owner := s.ownerByAdult[identity.AdultID]; owner != "" && owner != identity.PassportOwnerID {
		return FamilySharingPrincipalBinding{}, ErrFamilySharingAccessDenied
	}
	compartment, err := s.ensureCompartmentLocked(identity.AdultID)
	if err != nil {
		return FamilySharingPrincipalBinding{}, err
	}
	binding := FamilySharingPrincipalBinding{
		PassportOwnerID: identity.PassportOwnerID, AdultID: identity.AdultID,
		CompartmentID: compartment.ID, IdentityRevision: identity.IdentityRevision,
	}
	s.principalBindings[identity.PassportOwnerID] = binding
	s.ownerByAdult[identity.AdultID] = identity.PassportOwnerID
	s.revision++
	return binding, nil
}

func (s *FamilySharingStore) CreateItem(adultID, title, body string, confirmSyntheticOnly bool) (FamilySharingItem, error) {
	return s.createItem(adultID, title, body, FamilySharingSourceCitation{}, confirmSyntheticOnly)
}

// CreateSourceLinkedItem captures one exact passage from caller-supplied
// synthetic source bytes. The family store retains only the quote and source
// reference/digests, so a future product source adapter must verify custody.
func (s *FamilySharingStore) CreateSourceLinkedItem(adultID, title, body string, source FamilySharingSyntheticSourceInput, confirmSyntheticOnly bool) (FamilySharingItem, error) {
	if len(source.SourceBytes) == 0 || len(source.SourceBytes) > maxFamilySyntheticSourceBytes {
		return FamilySharingItem{}, ErrFamilySharingInvalid
	}
	sourceBytes := append([]byte(nil), source.SourceBytes...)
	if !validSyntheticContinuityReference(source.SourceID) || !validSyntheticContinuityReference(source.SourceRef) ||
		!utf8.Valid(sourceBytes) || source.StartByte < 0 || source.EndByte <= source.StartByte || source.EndByte > len(sourceBytes) ||
		source.EndByte-source.StartByte > maxFamilyCitationBytes || !utf8.Valid(sourceBytes[:source.StartByte]) ||
		!utf8.Valid(sourceBytes[source.StartByte:source.EndByte]) {
		return FamilySharingItem{}, ErrFamilySharingInvalid
	}
	sourceDigest := sha256.Sum256(sourceBytes)
	quote := sourceBytes[source.StartByte:source.EndByte]
	quoteDigest := sha256.Sum256(quote)
	citation := FamilySharingSourceCitation{
		SourceID: source.SourceID, SourceRef: source.SourceRef, SourceSHA256: hex.EncodeToString(sourceDigest[:]),
		StartByte: source.StartByte, EndByte: source.EndByte, Quote: string(quote), QuoteSHA256: hex.EncodeToString(quoteDigest[:]),
	}
	citation.CitationSHA256 = familySourceCitationDigest(citation)
	return s.createItem(adultID, title, body, citation, confirmSyntheticOnly)
}

func (s *FamilySharingStore) createItem(adultID, title, body string, citation FamilySharingSourceCitation, confirmSyntheticOnly bool) (FamilySharingItem, error) {
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if s == nil || !validSyntheticAdultID(adultID) || !confirmSyntheticOnly || !validFamilySharingText(title, maxFamilyTitleRunes, false) ||
		!validFamilySharingText(body, maxFamilyBodyRunes, true) || !validFamilySourceCitation(citation) {
		return FamilySharingItem{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	compartment, err := s.ensureCompartmentLocked(adultID)
	if err != nil {
		return FamilySharingItem{}, err
	}
	if len(compartment.Items) >= maxFamilyItemsPerCompartment {
		return FamilySharingItem{}, ErrFamilySharingLimit
	}
	id, err := randomID("fitem")
	if err != nil {
		return FamilySharingItem{}, err
	}
	for _, current := range compartment.Items {
		if current.ID == id {
			return FamilySharingItem{}, ErrFamilySharingConflict
		}
	}
	item := FamilySharingItem{
		ID:                          id,
		CompartmentID:               compartment.ID,
		Title:                       title,
		Body:                        body,
		ContentSHA256:               familySharingDigest(title, body),
		CreatedAt:                   s.now().UTC(),
		Version:                     1,
		FamilySharingSourceCitation: citation,
	}
	item.UpdatedAt = item.CreatedAt
	if _, err := s.appendFamilyDeviceSyncEventLocked(adultID, "", "", item); err != nil {
		return FamilySharingItem{}, err
	}
	compartment.Items[item.ID] = item
	s.revision++
	return item, nil
}

func (s *FamilySharingStore) CreateInvitation(adultID, recipientID, itemID string, expectedItemVersion int, expectedItemDigest, purpose string, expiresInSeconds int, confirmed bool) (FamilySharingInvitation, error) {
	purpose = strings.TrimSpace(purpose)
	if s == nil || !validSyntheticAdultID(adultID) || !validSyntheticAdultID(recipientID) || adultID == recipientID ||
		strings.TrimSpace(itemID) == "" || expectedItemVersion < 1 || !validFamilyDigest(expectedItemDigest) ||
		!validFamilySharingText(purpose, maxFamilyPurposeRunes, false) ||
		expiresInSeconds < FamilySharingMinInviteSeconds || expiresInSeconds > FamilySharingMaxInviteSeconds || !confirmed {
		return FamilySharingInvitation{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.householdExits[adultID].AdultID != "" || s.householdExits[recipientID].AdultID != "" {
		return FamilySharingInvitation{}, ErrFamilySharingAccessDenied
	}
	compartment, err := s.ensureCompartmentLocked(adultID)
	if err != nil {
		return FamilySharingInvitation{}, err
	}
	item, ok := compartment.Items[itemID]
	if !ok {
		return FamilySharingInvitation{}, ErrFamilySharingNotFound
	}
	if item.Version != expectedItemVersion || item.ContentSHA256 != expectedItemDigest || !validFamilySourceCitation(item.FamilySharingSourceCitation) {
		return FamilySharingInvitation{}, ErrFamilySharingConflict
	}
	if len(s.invitations) >= maxFamilyInvitations {
		return FamilySharingInvitation{}, ErrFamilySharingLimit
	}
	id, err := randomID("finvite")
	if err != nil {
		return FamilySharingInvitation{}, err
	}
	now := s.now().UTC()
	invitation := FamilySharingInvitation{
		ID:                 id,
		SharerAdultID:      adultID,
		RecipientAdultID:   recipientID,
		CompartmentID:      compartment.ID,
		ItemID:             item.ID,
		ItemTitle:          item.Title,
		ItemVersion:        item.Version,
		ItemContentSHA256:  item.ContentSHA256,
		ItemCitationSHA256: item.CitationSHA256,
		Scope:              FamilySharingScopePassportItemRead,
		Purpose:            purpose,
		State:              "pending",
		CreatedAt:          now,
		ExpiresAt:          now.Add(time.Duration(expiresInSeconds) * time.Second),
	}
	s.invitations[invitation.ID] = invitation
	s.revision++
	return invitation, nil
}

func (s *FamilySharingStore) AcceptInvitation(adultID, invitationID string, confirmExactScope bool) (FamilySharingGrant, error) {
	if s == nil || !validSyntheticAdultID(adultID) || strings.TrimSpace(invitationID) == "" || !confirmExactScope {
		return FamilySharingGrant{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.householdExits[adultID].AdultID != "" {
		return FamilySharingGrant{}, ErrFamilySharingAccessDenied
	}
	invitation, ok := s.invitations[invitationID]
	if !ok {
		return FamilySharingGrant{}, ErrFamilySharingNotFound
	}
	if invitation.RecipientAdultID != adultID {
		return FamilySharingGrant{}, ErrFamilySharingAccessDenied
	}
	now := s.now().UTC()
	if invitation.State == "accepted" && !now.Before(invitation.ExpiresAt) {
		return FamilySharingGrant{}, ErrFamilySharingExpired
	}
	if invitation.State != "pending" {
		return FamilySharingGrant{}, ErrFamilySharingConflict
	}
	if !now.Before(invitation.ExpiresAt) {
		return FamilySharingGrant{}, ErrFamilySharingExpired
	}
	compartment := s.compartments[invitation.CompartmentID]
	item, itemExists := FamilySharingItem{}, false
	if compartment != nil {
		item, itemExists = compartment.Items[invitation.ItemID]
	}
	if !itemExists || !familyInvitationMatchesExactItem(invitation, item) {
		return FamilySharingGrant{}, ErrFamilySharingConflict
	}
	grantID, err := randomID("fgrant")
	if err != nil {
		return FamilySharingGrant{}, err
	}
	grant := FamilySharingGrant{
		ID:               grantID,
		InvitationID:     invitation.ID,
		SharerAdultID:    invitation.SharerAdultID,
		RecipientAdultID: invitation.RecipientAdultID,
		CompartmentID:    invitation.CompartmentID,
		ItemID:           invitation.ItemID,
		Scope:            invitation.Scope,
		Purpose:          invitation.Purpose,
		State:            "active",
		GrantedAt:        now,
		ExpiresAt:        invitation.ExpiresAt,
	}
	invitation.State = "accepted"
	invitation.GrantID = grant.ID
	s.invitations[invitationID] = invitation
	s.grants[grant.ID] = grant
	s.revision++
	return cloneFamilyGrant(grant), nil
}

// DeclineInvitation records the recipient's explicit refusal. Repeating the
// same decline is idempotent and never creates a grant.
func (s *FamilySharingStore) DeclineInvitation(adultID, invitationID string, confirmExactDecline bool) (FamilySharingInvitation, error) {
	if s == nil || !validSyntheticAdultID(adultID) || strings.TrimSpace(invitationID) == "" || !confirmExactDecline {
		return FamilySharingInvitation{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	invitation, ok := s.invitations[invitationID]
	if !ok {
		return FamilySharingInvitation{}, ErrFamilySharingNotFound
	}
	if invitation.RecipientAdultID != adultID {
		return FamilySharingInvitation{}, ErrFamilySharingAccessDenied
	}
	if invitation.State == FamilySharingInvitationStateDeclined {
		return invitation, nil
	}
	if invitation.State != "pending" {
		return FamilySharingInvitation{}, ErrFamilySharingConflict
	}
	if !s.now().UTC().Before(invitation.ExpiresAt) {
		return FamilySharingInvitation{}, ErrFamilySharingExpired
	}

	invitation.State = FamilySharingInvitationStateDeclined
	s.invitations[invitationID] = invitation
	s.revision++
	return invitation, nil
}

// CancelInvitation lets the sharer withdraw a pending invitation. Repeating
// the same cancellation is idempotent and never revokes an accepted grant.
func (s *FamilySharingStore) CancelInvitation(adultID, invitationID string, confirmExactCancel bool) (FamilySharingInvitation, error) {
	if s == nil || !validSyntheticAdultID(adultID) || strings.TrimSpace(invitationID) == "" || !confirmExactCancel {
		return FamilySharingInvitation{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	invitation, ok := s.invitations[invitationID]
	if !ok {
		return FamilySharingInvitation{}, ErrFamilySharingNotFound
	}
	if invitation.SharerAdultID != adultID {
		return FamilySharingInvitation{}, ErrFamilySharingAccessDenied
	}
	if invitation.State == FamilySharingInvitationStateCancelled {
		return invitation, nil
	}
	if invitation.State != "pending" {
		return FamilySharingInvitation{}, ErrFamilySharingConflict
	}
	if !s.now().UTC().Before(invitation.ExpiresAt) {
		return FamilySharingInvitation{}, ErrFamilySharingExpired
	}

	invitation.State = FamilySharingInvitationStateCancelled
	s.invitations[invitationID] = invitation
	s.revision++
	return invitation, nil
}

func (s *FamilySharingStore) RevokeGrant(adultID, grantID string, confirmExactGrant bool) (FamilySharingGrant, error) {
	if s == nil || !validSyntheticAdultID(adultID) || strings.TrimSpace(grantID) == "" || !confirmExactGrant {
		return FamilySharingGrant{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	grant, ok := s.grants[grantID]
	if !ok {
		return FamilySharingGrant{}, ErrFamilySharingNotFound
	}
	if grant.SharerAdultID != adultID {
		return FamilySharingGrant{}, ErrFamilySharingAccessDenied
	}
	now := s.now().UTC()
	grant = stateFamilyGrant(grant, now)
	if grant.State == "expired" {
		return FamilySharingGrant{}, ErrFamilySharingExpired
	}
	if grant.State != "active" {
		return FamilySharingGrant{}, ErrFamilySharingConflict
	}
	revokedAt := now
	grant.State = "revoked"
	grant.RevokedAt = &revokedAt
	s.grants[grant.ID] = grant
	s.revision++
	return cloneFamilyGrant(grant), nil
}

// SurrenderGrant lets the recipient end their own exact-item access. A prior
// read may have left a copy outside BHG's control, so this only blocks future
// BHG reads and never claims to erase that copy.
func (s *FamilySharingStore) SurrenderGrant(adultID, grantID string, confirmExactSurrender bool) (FamilySharingGrant, error) {
	if s == nil || !validSyntheticAdultID(adultID) || strings.TrimSpace(grantID) == "" || !confirmExactSurrender {
		return FamilySharingGrant{}, ErrFamilySharingInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	grant, ok := s.grants[grantID]
	if !ok {
		return FamilySharingGrant{}, ErrFamilySharingNotFound
	}
	if grant.RecipientAdultID != adultID {
		return FamilySharingGrant{}, ErrFamilySharingAccessDenied
	}
	if grant.State == FamilySharingGrantStateSurrendered {
		return cloneFamilyGrant(grant), nil
	}
	now := s.now().UTC()
	grant = stateFamilyGrant(grant, now)
	if grant.State == "expired" {
		return FamilySharingGrant{}, ErrFamilySharingExpired
	}
	if grant.State != "active" {
		return FamilySharingGrant{}, ErrFamilySharingConflict
	}
	endedAt := now
	grant.State = FamilySharingGrantStateSurrendered
	grant.SurrenderedAt = &endedAt
	s.grants[grant.ID] = grant
	s.revision++
	return cloneFamilyGrant(grant), nil
}

func (s *FamilySharingStore) ReadItem(adultID, compartmentID, itemID string) (FamilySharingItem, error) {
	if s == nil || !validSyntheticAdultID(adultID) || strings.TrimSpace(compartmentID) == "" || strings.TrimSpace(itemID) == "" {
		return FamilySharingItem{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	compartment := s.compartments[compartmentID]
	if compartment == nil {
		return FamilySharingItem{}, ErrFamilySharingNotFound
	}
	if compartment.AdultID != adultID {
		return FamilySharingItem{}, ErrFamilySharingAccessDenied
	}
	item, ok := compartment.Items[itemID]
	if !ok {
		return FamilySharingItem{}, ErrFamilySharingNotFound
	}
	return item, nil
}

// ReadGrantedItem binds the read to the accepted invitation's exact active grant,
// item version, content digest, and recipient.
func (s *FamilySharingStore) ReadGrantedItem(adultID, grantID, itemID string) (FamilySharingItem, error) {
	if s == nil || !validSyntheticAdultID(adultID) || strings.TrimSpace(grantID) == "" || strings.TrimSpace(itemID) == "" {
		return FamilySharingItem{}, ErrFamilySharingInvalid
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	grant, ok := s.grants[grantID]
	if !ok || grant.RecipientAdultID != adultID || grant.ItemID != itemID || grant.Scope != FamilySharingScopePassportItemRead {
		return FamilySharingItem{}, ErrFamilySharingAccessDenied
	}
	now := s.now().UTC()
	if stateFamilyGrant(grant, now).State != "active" {
		return FamilySharingItem{}, ErrFamilySharingAccessDenied
	}
	invitation, ok := s.invitations[grant.InvitationID]
	if !ok || !familyInvitationMatchesGrant(invitation, grant) {
		return FamilySharingItem{}, ErrFamilySharingAccessDenied
	}
	compartment := s.compartments[grant.CompartmentID]
	if compartment == nil {
		return FamilySharingItem{}, ErrFamilySharingNotFound
	}
	if compartment.AdultID != grant.SharerAdultID {
		return FamilySharingItem{}, ErrFamilySharingAccessDenied
	}
	item, ok := compartment.Items[itemID]
	if !ok {
		return FamilySharingItem{}, ErrFamilySharingNotFound
	}
	if !familyInvitationMatchesExactItem(invitation, item) || item.ContentSHA256 != familySharingDigest(item.Title, item.Body) {
		return FamilySharingItem{}, ErrFamilySharingConflict
	}
	return item, nil
}

func (s *FamilySharingStore) ensureCompartmentLocked(adultID string) (*familySharingCompartment, error) {
	if !validSyntheticAdultID(adultID) {
		return nil, ErrFamilySharingInvalid
	}
	if id := s.byAdult[adultID]; id != "" {
		if compartment := s.compartments[id]; compartment != nil {
			return compartment, nil
		}
		return nil, ErrFamilySharingConflict
	}
	if len(s.compartments) >= maxFamilyCompartments {
		return nil, ErrFamilySharingLimit
	}
	id, err := randomID("fcomp")
	if err != nil {
		return nil, err
	}
	compartment := &familySharingCompartment{ID: id, AdultID: adultID, Items: make(map[string]FamilySharingItem)}
	s.compartments[id] = compartment
	s.byAdult[adultID] = id
	s.revision++
	return compartment, nil
}

func summarizeFamilyItem(item FamilySharingItem) FamilySharingItemSummary {
	return FamilySharingItemSummary{ID: item.ID, CompartmentID: item.CompartmentID, Title: item.Title, ContentSHA256: item.ContentSHA256, Version: item.Version, CreatedAt: item.CreatedAt}
}

func familyInvitationMatchesExactItem(invitation FamilySharingInvitation, item FamilySharingItem) bool {
	return invitation.ItemVersion > 0 && item.ID == invitation.ItemID && item.Version == invitation.ItemVersion &&
		item.Title == invitation.ItemTitle && item.ContentSHA256 == invitation.ItemContentSHA256 &&
		item.CitationSHA256 == invitation.ItemCitationSHA256 && validFamilySourceCitation(item.FamilySharingSourceCitation)
}

func familyInvitationMatchesGrant(invitation FamilySharingInvitation, grant FamilySharingGrant) bool {
	return invitation.ID == grant.InvitationID && invitation.GrantID == grant.ID && invitation.State == "accepted" &&
		invitation.SharerAdultID == grant.SharerAdultID && invitation.RecipientAdultID == grant.RecipientAdultID &&
		invitation.CompartmentID == grant.CompartmentID && invitation.ItemID == grant.ItemID &&
		invitation.Scope == grant.Scope && invitation.Purpose == grant.Purpose && invitation.ExpiresAt.Equal(grant.ExpiresAt)
}

func stateFamilyGrant(grant FamilySharingGrant, now time.Time) FamilySharingGrant {
	if grant.State == "active" && !now.Before(grant.ExpiresAt) {
		grant.State = "expired"
	}
	return grant
}

func cloneFamilyGrant(grant FamilySharingGrant) FamilySharingGrant {
	if grant.RevokedAt != nil {
		revokedAt := *grant.RevokedAt
		grant.RevokedAt = &revokedAt
	}
	if grant.SurrenderedAt != nil {
		surrenderedAt := *grant.SurrenderedAt
		grant.SurrenderedAt = &surrenderedAt
	}
	return grant
}

func validSyntheticAdultID(value string) bool {
	if !strings.HasPrefix(value, "adult-synth-") || len(value) > 96 || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) || unicode.IsSpace(character) {
			return false
		}
	}
	return true
}

func validSyntheticPassportOwnerID(value string) bool {
	if !strings.HasPrefix(value, "passport-owner-synth-") || len(value) > 96 || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) || unicode.IsSpace(character) {
			return false
		}
	}
	return true
}

func validFamilyID(value, prefix string) bool {
	if !strings.HasPrefix(value, prefix+"_") || len(value) != len(prefix)+1+32 {
		return false
	}
	for _, character := range value[len(prefix)+1:] {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

func validFamilySharingText(value string, maxRunes int, allowLines bool) bool {
	if strings.TrimSpace(value) == "" || len([]rune(value)) > maxRunes {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) && !(allowLines && (character == '\n' || character == '\t')) {
			return false
		}
	}
	return true
}

func familySharingDigest(title, body string) string {
	digest := sha256.Sum256([]byte(title + "\x00" + body))
	return hex.EncodeToString(digest[:])
}

func familySourceCitationDigest(citation FamilySharingSourceCitation) string {
	citation.CitationSHA256 = ""
	encoded, _ := json.Marshal(citation) // Fixed string and integer fields cannot fail to encode.
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func validFamilySourceCitation(citation FamilySharingSourceCitation) bool {
	if citation.SourceID == "" {
		return citation == (FamilySharingSourceCitation{})
	}
	if !validSyntheticContinuityReference(citation.SourceID) || !validSyntheticContinuityReference(citation.SourceRef) ||
		!validFamilyDigest(citation.SourceSHA256) || !validFamilyDigest(citation.QuoteSHA256) || !validFamilyDigest(citation.CitationSHA256) ||
		citation.StartByte < 0 || citation.EndByte <= citation.StartByte || citation.EndByte > maxFamilySyntheticSourceBytes ||
		len(citation.Quote) == 0 || len(citation.Quote) > maxFamilyCitationBytes ||
		len(citation.Quote) != citation.EndByte-citation.StartByte || !utf8.ValidString(citation.Quote) {
		return false
	}
	quoteDigest := sha256.Sum256([]byte(citation.Quote))
	return citation.QuoteSHA256 == hex.EncodeToString(quoteDigest[:]) &&
		citation.CitationSHA256 == familySourceCitationDigest(citation)
}

// FamilySharingCitationMatchesSourceBytes rechecks a stored synthetic citation
// against independently retained source bytes. A digest or exact-span mismatch
// must block disclosure; this does not establish that the source is authentic.
func FamilySharingCitationMatchesSourceBytes(citation FamilySharingSourceCitation, sourceBytes []byte) bool {
	if !validFamilySourceCitation(citation) || citation.SourceID == "" ||
		len(sourceBytes) == 0 || len(sourceBytes) > maxFamilySyntheticSourceBytes || !utf8.Valid(sourceBytes) ||
		citation.EndByte > len(sourceBytes) || !utf8.Valid(sourceBytes[:citation.StartByte]) {
		return false
	}
	sourceDigest := sha256.Sum256(sourceBytes)
	return citation.SourceSHA256 == hex.EncodeToString(sourceDigest[:]) &&
		citation.Quote == string(sourceBytes[citation.StartByte:citation.EndByte])
}
