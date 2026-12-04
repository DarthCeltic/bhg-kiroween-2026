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

func TestSyntheticFamilyCopyDispositionReceiptSurvivesPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-copy-disposition.sqlcipher")
	key := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	now := time.Date(2026, time.November, 6, 18, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	store, connector := openFamilySharingSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, store)
	first, err := newFamilySharingRepository(store, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	sharer, err := first.Overview(ctx, "adult-synth-clear-a")
	if err != nil {
		t.Fatalf("Overview(sharer) error = %v", err)
	}
	recipient, err := first.Overview(ctx, "adult-synth-clear-b")
	if err != nil || sharer.AdultID == recipient.AdultID || sharer.CompartmentID == recipient.CompartmentID {
		t.Fatalf("synthetic adult overviews = %#v / %#v, error %v; want separate principals and compartments", sharer, recipient, err)
	}
	item, err := first.CreateItem(ctx, sharer.AdultID, "SYNTHETIC_COPY_CLEAR_ITEM", "Synthetic sharer-owned wording remains in its original compartment.", true)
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
	surrendered, err := first.SurrenderGrant(ctx, recipient.AdultID, grant.ID, true)
	if err != nil || surrendered.State != agentcontext.FamilySharingGrantStateSurrendered {
		t.Fatalf("SurrenderGrant(recipient) = %#v, error %v; want exact ended grant", surrendered, err)
	}
	sharerItemBefore, err := first.ReadItem(ctx, sharer.AdultID, sharer.CompartmentID, item.ID)
	if err != nil {
		t.Fatalf("ReadItem(sharer before receipt) error = %v", err)
	}
	receipt, created, err := first.AcknowledgeRecipientPanelCopyClear(ctx, recipient.AdultID, grant.ID,
		item.CompartmentID, item.ID, item.ContentSHA256, true)
	if err != nil || !created || receipt.GrantStateAtClear != agentcontext.FamilySharingGrantStateSurrendered ||
		receipt.RecipientAdultID != recipient.AdultID || receipt.SharerAdultID != sharer.AdultID ||
		receipt.CompartmentID != item.CompartmentID || receipt.ItemID != item.ID || receipt.ContentSHA256 != item.ContentSHA256 ||
		receipt.SecureErasure != "not_claimed_or_verified" || receipt.RemoteDeletion != "not_claimed_or_verified" {
		t.Fatalf("AcknowledgeRecipientPanelCopyClear() = %#v, created %v, error %v; want exact metadata-only surrendered receipt", receipt, created, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before reopen) error = %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after reopen) error = %v", err)
	}
	replayed, created, err := reopened.AcknowledgeRecipientPanelCopyClear(ctx, recipient.AdultID, grant.ID,
		item.CompartmentID, item.ID, item.ContentSHA256, true)
	if err != nil || created || replayed.ID != receipt.ID || replayed.AcknowledgedAt != receipt.AcknowledgedAt ||
		replayed.GrantStateAtClear != agentcontext.FamilySharingGrantStateSurrendered ||
		replayed.SecureErasure != "not_claimed_or_verified" || replayed.RemoteDeletion != "not_claimed_or_verified" {
		t.Fatalf("receipt replay after SQLCipher reopen = %#v, created %v, error %v; want same unverified metadata receipt", replayed, created, err)
	}
	sharerItemAfter, err := reopened.ReadItem(ctx, sharer.AdultID, sharer.CompartmentID, item.ID)
	if err != nil || sharerItemAfter != sharerItemBefore {
		t.Fatalf("ReadItem(sharer after reopen) = %#v, error %v; want unchanged original %#v", sharerItemAfter, err, sharerItemBefore)
	}
	if _, err := reopened.ReadItem(ctx, recipient.AdultID, item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadItem(recipient direct after reopen) error = %v; want cross-compartment denial", err)
	}
	if _, err := reopened.ReadGrantedItem(ctx, recipient.AdultID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadGrantedItem(recipient after surrender/reopen) error = %v; want grant denial", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("store.Close(after reopen checks) error = %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after reopen checks) error = %v", err)
	}
}
