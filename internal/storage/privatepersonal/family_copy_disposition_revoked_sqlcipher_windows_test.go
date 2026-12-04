//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This candidate storage test covers the revoked-grant copy-clear path across
// SQLCipher reopen. Identities and content are synthetic; neither secure
// erasure nor deletion of another copy is claimed.
func TestSyntheticFamilyCopyDispositionForRevokedGrantSurvivesPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-revoked-copy-disposition.sqlcipher")
	key := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	now := time.Date(2026, time.November, 6, 19, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	store, connector := openFamilySharingSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, store)
	first, err := newFamilySharingRepository(store, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	sharer, err := first.Overview(ctx, "adult-synth-revoked-copy-a")
	if err != nil {
		t.Fatalf("Overview(sharer) error = %v", err)
	}
	recipient, err := first.Overview(ctx, "adult-synth-revoked-copy-b")
	if err != nil || sharer.AdultID == recipient.AdultID || sharer.CompartmentID == recipient.CompartmentID {
		t.Fatalf("synthetic adult overviews = %+v / %+v, error %v; want separate principals and compartments", sharer, recipient, err)
	}

	const title = "SYNTHETIC_REVOKED_COPY_DISPOSITION_TITLE"
	const body = "Synthetic owner wording remains unchanged after recipient reports local panel copy cleared."
	item, err := first.CreateItem(ctx, sharer.AdultID, title, body, true)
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
	revoked, err := first.RevokeGrant(ctx, sharer.AdultID, grant.ID, true)
	if err != nil || revoked.State != "revoked" {
		t.Fatalf("RevokeGrant(exact sharer grant) = %+v, error %v; want revoked grant", revoked, err)
	}
	ownerItemBefore, err := first.ReadItem(ctx, sharer.AdultID, sharer.CompartmentID, item.ID)
	if err != nil {
		t.Fatalf("ReadItem(owner before copy-clear receipt) error = %v", err)
	}
	receipt, created, err := first.AcknowledgeRecipientPanelCopyClear(ctx, recipient.AdultID, grant.ID,
		item.CompartmentID, item.ID, item.ContentSHA256, true)
	if err != nil || !created || receipt.GrantStateAtClear != "revoked" ||
		receipt.RecipientAdultID != recipient.AdultID || receipt.SharerAdultID != sharer.AdultID ||
		receipt.GrantID != grant.ID || receipt.InvitationID != invitation.ID ||
		receipt.CompartmentID != item.CompartmentID || receipt.ItemID != item.ID || receipt.ContentSHA256 != item.ContentSHA256 ||
		receipt.SecureErasure != "not_claimed_or_verified" || receipt.RemoteDeletion != "not_claimed_or_verified" {
		t.Fatalf("AcknowledgeRecipientPanelCopyClear(revoked grant) = %+v, created %v, error %v; want exact metadata-only revoked receipt", receipt, created, err)
	}
	encodedReceipt, err := json.Marshal(receipt)
	if err != nil || strings.Contains(string(encodedReceipt), title) || strings.Contains(string(encodedReceipt), body) {
		t.Fatalf("copy-clear receipt JSON = %s, error %v; want metadata without owner item wording", encodedReceipt, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before reopen) error = %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("store.Close(after reopen) error = %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("connector.Close(after reopen) error = %v", err)
		}
	}()
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after reopen) error = %v", err)
	}
	replayed, created, err := reopened.AcknowledgeRecipientPanelCopyClear(ctx, recipient.AdultID, grant.ID,
		item.CompartmentID, item.ID, item.ContentSHA256, true)
	if err != nil || created || replayed.ID != receipt.ID || !replayed.AcknowledgedAt.Equal(receipt.AcknowledgedAt) ||
		replayed.GrantStateAtClear != "revoked" || replayed.RecipientAdultID != recipient.AdultID ||
		replayed.SharerAdultID != sharer.AdultID || replayed.ItemID != item.ID || replayed.ContentSHA256 != item.ContentSHA256 ||
		replayed.SecureErasure != "not_claimed_or_verified" || replayed.RemoteDeletion != "not_claimed_or_verified" {
		t.Fatalf("copy-clear receipt replay after SQLCipher reopen = %+v, created %v, error %v; want identical revoked metadata receipt", replayed, created, err)
	}
	if _, _, err := reopened.AcknowledgeRecipientPanelCopyClear(ctx, recipient.AdultID, grant.ID,
		item.CompartmentID, item.ID, strings.Repeat("0", 64), true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("copy-clear replay with changed item digest after reopen error = %v; want conflict", err)
	}
	ownerItemAfter, err := reopened.ReadItem(ctx, sharer.AdultID, sharer.CompartmentID, item.ID)
	if err != nil || ownerItemAfter != ownerItemBefore {
		t.Fatalf("ReadItem(owner after revoke and copy-clear reopen) = %+v, error %v; want original item unchanged: %+v", ownerItemAfter, err, ownerItemBefore)
	}
	if _, err := reopened.ReadItem(ctx, recipient.AdultID, item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadItem(recipient direct after reopen) error = %v; want cross-compartment denial", err)
	}
	if _, err := reopened.ReadGrantedItem(ctx, recipient.AdultID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadGrantedItem(recipient after revoked grant/reopen) error = %v; want grant denial", err)
	}
}
