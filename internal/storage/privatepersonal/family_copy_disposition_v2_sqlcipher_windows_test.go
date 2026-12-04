//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSyntheticFamilyCopyDispositionV2ExitReceiptSurvivesPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-copy-disposition-v2.sqlcipher")
	key := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	now := time.Date(2026, time.November, 7, 16, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	const operationID = "fcopyop_73737373737373737373737373737373"

	store, connector := openFamilySharingSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, store)
	first, err := newFamilySharingRepository(store, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	exitRepository, ok := first.(FamilySharingHouseholdExitRepository)
	if !ok {
		t.Fatal("family candidate is missing its household-exit capability")
	}
	copyDispositionRepository, ok := first.(FamilySharingCopyDispositionV2Repository)
	if !ok {
		t.Fatal("family candidate is missing its versioned copy-disposition capability")
	}
	sharer, err := first.Overview(ctx, "adult-synth-v2-copy-owner")
	if err != nil {
		t.Fatalf("Overview(sharer) error = %v", err)
	}
	recipient, err := first.Overview(ctx, "adult-synth-v2-copy-recipient")
	if err != nil || sharer.AdultID == recipient.AdultID || sharer.CompartmentID == recipient.CompartmentID {
		t.Fatalf("synthetic adult overviews = %+v / %+v, error %v; want separate principals and compartments", sharer, recipient, err)
	}

	item, err := first.CreateItem(ctx, sharer.AdultID, "SYNTHETIC_V2_COPY_DISPOSITION", "Synthetic owner item remains unchanged after recipient panel clear acknowledgement.", true)
	if err != nil {
		t.Fatalf("CreateItem(sharer) error = %v", err)
	}
	invitation, err := first.CreateInvitation(ctx, sharer.AdultID, recipient.AdultID, item.ID, item.Version,
		item.ContentSHA256, "Review one exact synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("CreateInvitation(exact item) error = %v", err)
	}
	grant, err := first.AcceptInvitation(ctx, recipient.AdultID, invitation.ID, true)
	if err != nil {
		t.Fatalf("AcceptInvitation(recipient) error = %v", err)
	}
	if _, err := first.ReadGrantedItem(ctx, recipient.AdultID, grant.ID, item.ID); err != nil {
		t.Fatalf("ReadGrantedItem(before exit) error = %v; want exact read before recipient exit", err)
	}
	ownerItemBefore, err := first.ReadItem(ctx, sharer.AdultID, sharer.CompartmentID, item.ID)
	if err != nil {
		t.Fatalf("ReadItem(owner before exit) error = %v", err)
	}

	exitPreview, err := exitRepository.PreviewHouseholdExit(ctx, recipient.AdultID)
	if err != nil || exitPreview.CompartmentID != recipient.CompartmentID {
		t.Fatalf("PreviewHouseholdExit(recipient) = %+v, error %v; want exact recipient compartment/revision", exitPreview, err)
	}
	exitReceipt, err := exitRepository.ExitAdult(ctx, recipient.AdultID, exitPreview.Revision, true)
	if err != nil || exitReceipt.CompartmentID != recipient.CompartmentID || exitReceipt.PrivateItemsPreserved != 0 ||
		exitReceipt.RecipientCopies != agentcontext.FamilySharingHouseholdExitCopiesMayRemain ||
		exitReceipt.DeletionStatus != agentcontext.FamilySharingHouseholdExitDeletionNotPerformed {
		t.Fatalf("ExitAdult(recipient) = %+v, error %v; want confirmed synthetic exit with copies possibly remaining", exitReceipt, err)
	}
	recipientAfterExit, err := first.Overview(ctx, recipient.AdultID)
	if err != nil || recipientAfterExit.CompartmentID != recipient.CompartmentID || recipientAfterExit.Revision != exitReceipt.Revision ||
		len(recipientAfterExit.IncomingGrants) != 1 || recipientAfterExit.IncomingGrants[0].State != "revoked" {
		t.Fatalf("Overview(recipient after exit) = %+v, error %v; want ended exact grant and reviewed revision", recipientAfterExit, err)
	}

	receipt, created, err := copyDispositionRepository.AcknowledgeRecipientPanelCopyClearV2(ctx, recipient.AdultID, grant.ID,
		item.CompartmentID, recipient.CompartmentID, item.ID, item.Version, item.ContentSHA256,
		recipientAfterExit.Revision, operationID, true)
	if err != nil || !created || receipt.ContractVersion != agentcontext.FamilySharingCopyDispositionContractVersionV2 ||
		receipt.RecipientAdultID != recipient.AdultID || receipt.SharerAdultID != sharer.AdultID ||
		receipt.RecipientCompartmentID != recipient.CompartmentID || receipt.CompartmentID != item.CompartmentID ||
		receipt.ItemID != item.ID || receipt.ItemVersion != item.Version || receipt.ContentSHA256 != item.ContentSHA256 ||
		receipt.ReviewedRevision != recipientAfterExit.Revision || receipt.OperationID != operationID ||
		receipt.SecureErasure != "not_claimed_or_verified" || receipt.RemoteDeletion != "not_claimed_or_verified" {
		t.Fatalf("AcknowledgeRecipientPanelCopyClearV2() = %+v, created %v, error %v; want exact recipient-only metadata receipt", receipt, created, err)
	}
	readback, err := copyDispositionRepository.ReadRecipientPanelCopyDispositionV2(ctx, recipient.AdultID, grant.ID, operationID)
	if err != nil || readback != receipt {
		t.Fatalf("ReadRecipientPanelCopyDispositionV2() = %+v, error %v; want exact receipt %+v", readback, err, receipt)
	}
	if _, err := copyDispositionRepository.ReadRecipientPanelCopyDispositionV2(ctx, sharer.AdultID, grant.ID, operationID); !errors.Is(err, agentcontext.ErrFamilySharingNotFound) {
		t.Fatalf("owner read of recipient-only receipt error = %v; want hidden not-found", err)
	}
	if _, _, err := copyDispositionRepository.AcknowledgeRecipientPanelCopyClearV2(ctx, sharer.AdultID, grant.ID,
		item.CompartmentID, recipient.CompartmentID, item.ID, item.Version, item.ContentSHA256,
		recipientAfterExit.Revision, operationID, true); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("cross-adult acknowledgement error = %v; want recipient authorization denial", err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before reopen) error = %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after reopen) error = %v", err)
	}
	reopenedCopyDispositionRepository, ok := reopened.(FamilySharingCopyDispositionV2Repository)
	if !ok {
		t.Fatal("reopened family candidate is missing its versioned copy-disposition capability")
	}
	recovered, err := reopenedCopyDispositionRepository.ReadRecipientPanelCopyDispositionV2(ctx, recipient.AdultID, grant.ID, operationID)
	if err != nil || recovered != receipt {
		t.Fatalf("receipt readback after reopen = %+v, error %v; want exact V2 receipt %+v", recovered, err, receipt)
	}
	replayed, created, err := reopenedCopyDispositionRepository.AcknowledgeRecipientPanelCopyClearV2(ctx, recipient.AdultID, grant.ID,
		item.CompartmentID, recipient.CompartmentID, item.ID, item.Version, item.ContentSHA256,
		recipientAfterExit.Revision, operationID, true)
	if err != nil || created || replayed != receipt {
		t.Fatalf("same-operation replay after reopen = %+v, created %v, error %v; want original receipt without mutation", replayed, created, err)
	}
	if _, _, err := reopenedCopyDispositionRepository.AcknowledgeRecipientPanelCopyClearV2(ctx, recipient.AdultID, grant.ID,
		item.CompartmentID, recipient.CompartmentID, item.ID, item.Version, item.ContentSHA256,
		recipientAfterExit.Revision, "fcopyop_74747474747474747474747474747474", true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("changed-operation retry after reopen error = %v; want conflict", err)
	}
	ownerItemAfter, err := reopened.ReadItem(ctx, sharer.AdultID, sharer.CompartmentID, item.ID)
	if err != nil || ownerItemAfter != ownerItemBefore {
		t.Fatalf("ReadItem(owner after recipient copy receipt/reopen) = %+v, error %v; want unchanged original %+v", ownerItemAfter, err, ownerItemBefore)
	}
	if _, err := reopened.ReadGrantedItem(ctx, recipient.AdultID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadGrantedItem(recipient after exit/reopen) error = %v; want future-read denial", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("store.Close(after reopen checks) error = %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after reopen checks) error = %v", err)
	}
}
