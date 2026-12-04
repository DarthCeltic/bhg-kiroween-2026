package context

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilyCopyDispositionV2BindsRecipientCompartmentRevisionAndOperation(t *testing.T) {
	now := time.Date(2026, time.November, 7, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	item, invitation, grant := newCopyDispositionGrant(t, store)
	recipientPrivateItem, err := store.CreateItem("adult-synth-b", "SYNTHETIC_RECIPIENT_PRIVATE_TITLE", "Recipient private source is separate from the shared copy.", true)
	if err != nil {
		t.Fatalf("CreateItem(recipient private source) error = %v", err)
	}
	exitImpact, err := store.PreviewHouseholdExit("adult-synth-b")
	if err != nil {
		t.Fatalf("PreviewHouseholdExit(recipient) error = %v", err)
	}
	exitReceipt, err := store.ExitAdult("adult-synth-b", exitImpact.Revision, true)
	if err != nil || exitReceipt.CompartmentID != recipientPrivateItem.CompartmentID || exitReceipt.Revision <= exitImpact.Revision {
		t.Fatalf("ExitAdult() = %+v, error %v; want exact recipient compartment exit", exitReceipt, err)
	}
	recipient, err := store.Overview("adult-synth-b")
	if err != nil {
		t.Fatalf("Overview(recipient after surrender) error = %v", err)
	}
	reviewedRevision := recipient.Revision
	operationID := "fcopyop_" + strings.Repeat("a", 32)

	acknowledge := func(recipientCompartmentID string, itemVersion int, digest string, revision uint64, opID string) (FamilySharingCopyDispositionReceipt, bool, error) {
		return store.AcknowledgeRecipientPanelCopyClearV2("adult-synth-b", grant.ID, item.CompartmentID,
			recipientCompartmentID, item.ID, itemVersion, digest, revision, opID, true)
	}
	if _, _, err := acknowledge("fcomp_00000000000000000000000000000000", item.Version, invitation.ItemContentSHA256, reviewedRevision, operationID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("wrong recipient compartment error = %v; want access denied", err)
	}
	if _, _, err := acknowledge(recipient.CompartmentID, item.Version+1, invitation.ItemContentSHA256, reviewedRevision, operationID); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("changed item version error = %v; want conflict", err)
	}
	if _, _, err := acknowledge(recipient.CompartmentID, item.Version, invitation.ItemContentSHA256, reviewedRevision-1, operationID); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("stale reviewed revision error = %v; want conflict", err)
	}
	if _, _, err := acknowledge(recipient.CompartmentID, item.Version, "b"+invitation.ItemContentSHA256[1:], reviewedRevision, operationID); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("changed digest error = %v; want conflict", err)
	}
	if _, _, err := store.AcknowledgeRecipientPanelCopyClearV2("adult-synth-b", grant.ID, item.CompartmentID,
		recipient.CompartmentID, item.ID, item.Version, item.ContentSHA256, reviewedRevision, "bad-operation", true); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("malformed operation ID error = %v; want invalid", err)
	}

	ownerItem, err := store.ReadItem("adult-synth-a", item.CompartmentID, item.ID)
	if err != nil {
		t.Fatalf("ReadItem(owner before ack) error = %v", err)
	}
	receipt, created, err := acknowledge(recipient.CompartmentID, item.Version, invitation.ItemContentSHA256, reviewedRevision, operationID)
	if err != nil || !created {
		t.Fatalf("AcknowledgeRecipientPanelCopyClearV2() = %+v, created %v, error %v; want new exact receipt", receipt, created, err)
	}
	if receipt.ContractVersion != FamilySharingCopyDispositionContractVersionV2 || receipt.RecipientCompartmentID != recipient.CompartmentID ||
		receipt.CompartmentID != item.CompartmentID || receipt.ItemVersion != item.Version || receipt.ContentSHA256 != item.ContentSHA256 ||
		receipt.ReviewedRevision != reviewedRevision || receipt.OperationID != operationID || receipt.RecipientAdultID != recipient.AdultID ||
		receipt.SecureErasure != familyCopyDispositionUnverified || receipt.RemoteDeletion != familyCopyDispositionUnverified {
		t.Fatalf("V2 receipt = %+v; want exact recipient review tuple and non-erasure claims", receipt)
	}
	stateRevision := store.SnapshotState().Revision
	replay, created, err := acknowledge(recipient.CompartmentID, item.Version, invitation.ItemContentSHA256, reviewedRevision, operationID)
	if err != nil || created || replay.ID != receipt.ID || replay.OperationID != receipt.OperationID || store.SnapshotState().Revision != stateRevision {
		t.Fatalf("exact replay = %+v, created %v, err %v, revision %d; want same receipt and no mutation at %d", replay, created, err, store.SnapshotState().Revision, stateRevision)
	}
	if _, _, err := acknowledge(recipient.CompartmentID, item.Version, invitation.ItemContentSHA256, reviewedRevision, "fcopyop_"+strings.Repeat("b", 32)); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("same grant with another operation ID error = %v; want conflict", err)
	}
	currentOwnerItem, err := store.ReadItem("adult-synth-a", item.CompartmentID, item.ID)
	if err != nil || currentOwnerItem != ownerItem {
		t.Fatalf("source owner's item after recipient report = %+v, err %v; want original %+v", currentOwnerItem, err, ownerItem)
	}
	if _, err := store.ReadGrantedItem("adult-synth-b", grant.ID, item.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient read after surrender/report error = %v; want denied", err)
	}

	snapshot := store.SnapshotState()
	if snapshot.Version != familySharingCopyDispositionV2StateVersion || len(snapshot.CopyDispositions) != 1 {
		t.Fatalf("V2 snapshot = version %d, receipts %d; want version %d and one receipt", snapshot.Version, len(snapshot.CopyDispositions), familySharingCopyDispositionV2StateVersion)
	}
	reopened, err := NewFamilySharingStoreFromSnapshot(snapshot, func() time.Time { return now })
	if err != nil {
		t.Fatalf("restore V2 snapshot error = %v", err)
	}
	recovered, created, err := reopened.AcknowledgeRecipientPanelCopyClearV2("adult-synth-b", grant.ID, item.CompartmentID,
		recipient.CompartmentID, item.ID, item.Version, invitation.ItemContentSHA256, reviewedRevision, operationID, true)
	if err != nil || created || recovered.ID != receipt.ID || recovered.OperationID != operationID {
		t.Fatalf("exact replay after reopen = %+v, created %v, error %v; want original receipt", recovered, created, err)
	}

	for name, mutate := range map[string]func(*FamilySharingStoreSnapshot){
		"recipient compartment": func(value *FamilySharingStoreSnapshot) {
			value.CopyDispositions[0].RecipientCompartmentID = item.CompartmentID
		},
		"item version":    func(value *FamilySharingStoreSnapshot) { value.CopyDispositions[0].ItemVersion++ },
		"review revision": func(value *FamilySharingStoreSnapshot) { value.CopyDispositions[0].ReviewedRevision++ },
		"operation ID": func(value *FamilySharingStoreSnapshot) {
			value.CopyDispositions[0].OperationID = "invalid"
		},
	} {
		t.Run(name, func(t *testing.T) {
			corrupt := snapshot
			corrupt.CopyDispositions = append([]FamilySharingCopyDispositionReceipt(nil), snapshot.CopyDispositions...)
			mutate(&corrupt)
			if _, err := NewFamilySharingStoreFromSnapshot(corrupt, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
				t.Fatalf("restore tampered %s receipt error = %v; want invalid", name, err)
			}
		})
	}
}
