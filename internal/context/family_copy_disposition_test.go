package context

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilyCopyDispositionIsExactRecipientOnlyAndIdempotent(t *testing.T) {
	now := time.Date(2026, time.November, 5, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	item, invitation, grant := newCopyDispositionGrant(t, store)

	if _, _, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, item.CompartmentID, item.ID, item.ContentSHA256, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("acknowledge active grant error = %v; want conflict", err)
	}
	if _, _, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-a", grant.ID, item.CompartmentID, item.ID, item.ContentSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("acknowledge as sharer error = %v; want access denied", err)
	}
	if _, _, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, "fcomp_00000000000000000000000000000000", item.ID, item.ContentSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("acknowledge wrong compartment error = %v; want access denied", err)
	}
	if _, _, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, item.CompartmentID, "fitem_00000000000000000000000000000000", item.ContentSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("acknowledge wrong item error = %v; want access denied", err)
	}
	if _, _, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, item.CompartmentID, item.ID, "f", true); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("acknowledge malformed digest error = %v; want invalid", err)
	}
	if _, _, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, item.CompartmentID, item.ID, "b"+item.ContentSHA256[1:], true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("acknowledge changed digest error = %v; want conflict", err)
	}

	if _, err := store.SurrenderGrant("adult-synth-b", grant.ID, true); err != nil {
		t.Fatalf("SurrenderGrant(recipient) error = %v", err)
	}
	beforeItem, err := store.ReadItem("adult-synth-a", item.CompartmentID, item.ID)
	if err != nil {
		t.Fatalf("ReadItem(owner before acknowledgement) error = %v", err)
	}
	beforeRevision := store.SnapshotState().Revision
	first, created, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, item.CompartmentID, item.ID, invitation.ItemContentSHA256, true)
	if err != nil || !created {
		t.Fatalf("AcknowledgeRecipientPanelCopyClear() = %#v, created %v, error %v; want a new exact receipt", first, created, err)
	}
	if first.GrantStateAtClear != FamilySharingGrantStateSurrendered || first.RecipientAdultID != "adult-synth-b" ||
		first.SharerAdultID != "adult-synth-a" || first.GrantID != grant.ID || first.InvitationID != invitation.ID ||
		first.CompartmentID != item.CompartmentID || first.ItemID != item.ID || first.ContentSHA256 != item.ContentSHA256 ||
		first.SecureErasure != "not_claimed_or_verified" || first.RemoteDeletion != "not_claimed_or_verified" {
		t.Fatalf("copy-disposition receipt = %#v; want exact recipient/grant/item metadata and unverified erasure/deletion", first)
	}
	if store.SnapshotState().Revision != beforeRevision+1 {
		t.Fatalf("revision after first acknowledgement = %d; want %d", store.SnapshotState().Revision, beforeRevision+1)
	}
	replay, created, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, item.CompartmentID, item.ID, invitation.ItemContentSHA256, true)
	if err != nil || created || replay.ID != first.ID || !replay.AcknowledgedAt.Equal(first.AcknowledgedAt) || store.SnapshotState().Revision != beforeRevision+1 {
		t.Fatalf("idempotent replay = %#v, created %v, error %v, revision %d; want same receipt and unchanged revision %d", replay, created, err, store.SnapshotState().Revision, beforeRevision+1)
	}
	if _, err := store.ReadGrantedItem("adult-synth-b", grant.ID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadGrantedItem(after surrender/acknowledgement) error = %v; want denied", err)
	}
	afterItem, err := store.ReadItem("adult-synth-a", item.CompartmentID, item.ID)
	if err != nil || afterItem != beforeItem {
		t.Fatalf("owner item after recipient acknowledgement = %#v, error %v; want unchanged original item %#v", afterItem, err, beforeItem)
	}

	encoded, err := json.Marshal(first)
	if err != nil || containsAny(string(encoded), item.Title, item.Body) {
		t.Fatalf("receipt JSON = %s, error %v; want metadata only", encoded, err)
	}
	snapshot := store.SnapshotState()
	if snapshot.Version != FamilySharingStateVersion || len(snapshot.CopyDispositions) != 1 {
		t.Fatalf("snapshot copy-dispositions = %#v; want one receipt in current snapshot version %d", snapshot.CopyDispositions, FamilySharingStateVersion)
	}
	restored, err := NewFamilySharingStoreFromSnapshot(snapshot, func() time.Time { return now })
	if err != nil {
		t.Fatalf("restore copy-disposition snapshot error = %v", err)
	}
	reopenedReceipt, created, err := restored.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, item.CompartmentID, item.ID, item.ContentSHA256, true)
	if err != nil || created || reopenedReceipt.ID != first.ID || !reopenedReceipt.AcknowledgedAt.Equal(first.AcknowledgedAt) {
		t.Fatalf("replay after snapshot reopen = %#v, created %v, error %v; want same receipt", reopenedReceipt, created, err)
	}
	legacyWithoutReceipt := snapshot
	legacyWithoutReceipt.Version = familySharingSurrenderStateVersion
	legacyWithoutReceipt.Revision--
	legacyWithoutReceipt.CopyDispositions = nil
	upgradedLegacy, err := NewFamilySharingStoreFromSnapshot(legacyWithoutReceipt, func() time.Time { return now })
	if err != nil || upgradedLegacy.SnapshotState().Version != FamilySharingStateVersion {
		t.Fatalf("restore version %d snapshot before copy-disposition field = %#v, error %v; want compatibility upgrade to version %d", familySharingSurrenderStateVersion, upgradedLegacy, err, FamilySharingStateVersion)
	}
	tampered := snapshot
	tampered.CopyDispositions = append([]FamilySharingCopyDispositionReceipt(nil), snapshot.CopyDispositions...)
	tampered.CopyDispositions[0].ContentSHA256 = "c" + tampered.CopyDispositions[0].ContentSHA256[1:]
	if _, err := NewFamilySharingStoreFromSnapshot(tampered, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("restore tampered copy-disposition snapshot error = %v; want invalid", err)
	}
}

func TestFamilyCopyDispositionAcceptsExactRevocationWithoutChangingItem(t *testing.T) {
	now := time.Date(2026, time.November, 5, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	item, _, grant := newCopyDispositionGrant(t, store)
	if _, err := store.RevokeGrant("adult-synth-a", grant.ID, true); err != nil {
		t.Fatalf("RevokeGrant(sharer) error = %v", err)
	}
	before, err := store.ReadItem("adult-synth-a", item.CompartmentID, item.ID)
	if err != nil {
		t.Fatalf("ReadItem(owner before acknowledgement) error = %v", err)
	}
	receipt, created, err := store.AcknowledgeRecipientPanelCopyClear("adult-synth-b", grant.ID, item.CompartmentID, item.ID, item.ContentSHA256, true)
	if err != nil || !created || receipt.GrantStateAtClear != "revoked" {
		t.Fatalf("AcknowledgeRecipientPanelCopyClear(after revoke) = %#v, created %v, error %v; want new revoked receipt", receipt, created, err)
	}
	after, err := store.ReadItem("adult-synth-a", item.CompartmentID, item.ID)
	if err != nil || after != before {
		t.Fatalf("owner item after acknowledgement = %#v, error %v; want unchanged original %#v", after, err, before)
	}
}

func newCopyDispositionGrant(t *testing.T, store *FamilySharingStore) (FamilySharingItem, FamilySharingInvitation, FamilySharingGrant) {
	t.Helper()
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("Overview(sharer) error = %v", err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatalf("Overview(recipient) error = %v", err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_COPY_DISPOSITION_TITLE", "Synthetic owner item; the acknowledgement must not expose or rewrite this body.", true)
	if err != nil {
		t.Fatalf("CreateItem() error = %v", err)
	}
	invitation, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", item.ID, item.Version, item.ContentSHA256, "Review one synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("CreateInvitation() error = %v", err)
	}
	grant, err := store.AcceptInvitation("adult-synth-b", invitation.ID, true)
	if err != nil {
		t.Fatalf("AcceptInvitation() error = %v", err)
	}
	return item, invitation, grant
}

func containsAny(value string, values ...string) bool {
	for _, candidate := range values {
		if candidate != "" && strings.Contains(value, candidate) {
			return true
		}
	}
	return false
}
