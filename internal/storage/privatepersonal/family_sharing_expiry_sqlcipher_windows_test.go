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

// This synthetic repository test proves an exact item-read grant expires
// across SQLCipher candidate close/reopen. Adult identities and records are
// fixtures; this is not qualified family protection or installed acceptance.
func TestSyntheticFamilySharingExpiredExactGrantRemainsDeniedAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-sharing-expiry.sqlcipher")
	key := bytes.Repeat([]byte{0x6a}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	now := time.Date(2026, time.November, 7, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	store, connector := openFamilySharingSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, store)
	repository, err := newFamilySharingRepository(store, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	owner, err := repository.Overview(ctx, "adult-synth-expiry-owner")
	if err != nil {
		t.Fatalf("owner overview = %+v, %v", owner, err)
	}
	recipient, err := repository.Overview(ctx, "adult-synth-expiry-recipient")
	if err != nil || owner.AdultID == recipient.AdultID || owner.CompartmentID == recipient.CompartmentID {
		t.Fatalf("synthetic adult compartments = %+v / %+v, error %v; want separate adults and private spaces", owner, recipient, err)
	}
	sharedItem, err := repository.CreateItem(ctx, owner.AdultID, "SYNTHETIC_EXPIRING_SHARED_ITEM", "Synthetic item explicitly shared for one minute.", true)
	if err != nil {
		t.Fatalf("create exact shared item: %v", err)
	}
	unsharedItem, err := repository.CreateItem(ctx, owner.AdultID, "SYNTHETIC_UNSHARED_OWNER_ITEM", "Synthetic owner-only sibling item.", true)
	if err != nil {
		t.Fatalf("create unshared owner item: %v", err)
	}
	recipientItem, err := repository.CreateItem(ctx, recipient.AdultID, "SYNTHETIC_RECIPIENT_PRIVATE_ITEM", "Synthetic recipient-owned private item.", true)
	if err != nil {
		t.Fatalf("create recipient-private item: %v", err)
	}
	invitation, err := repository.CreateInvitation(ctx, owner.AdultID, recipient.AdultID, sharedItem.ID,
		sharedItem.Version, sharedItem.ContentSHA256, "Review one expiring synthetic item.",
		agentcontext.FamilySharingMinInviteSeconds, true)
	if err != nil || invitation.ItemID != sharedItem.ID || invitation.CompartmentID != owner.CompartmentID ||
		invitation.ItemVersion != sharedItem.Version || invitation.ItemContentSHA256 != sharedItem.ContentSHA256 {
		t.Fatalf("create exact short invitation = %+v, error %v; want only the reviewed item/version/digest", invitation, err)
	}
	grant, err := repository.AcceptInvitation(ctx, recipient.AdultID, invitation.ID, true)
	if err != nil || grant.State != "active" || grant.ItemID != sharedItem.ID || grant.RecipientAdultID != recipient.AdultID ||
		grant.CompartmentID != owner.CompartmentID || grant.ExpiresAt != invitation.ExpiresAt {
		t.Fatalf("accept exact short invitation = %+v, error %v; want explicit recipient-only read grant", grant, err)
	}
	allowed, err := repository.ReadGrantedItem(ctx, recipient.AdultID, grant.ID, sharedItem.ID)
	if err != nil || allowed.ID != sharedItem.ID || allowed.ContentSHA256 != sharedItem.ContentSHA256 || allowed.Body != sharedItem.Body {
		t.Fatalf("read exact item before expiry = %+v, error %v; want only the reviewed source item", allowed, err)
	}
	if denied, err := repository.ReadGrantedItem(ctx, recipient.AdultID, grant.ID, unsharedItem.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" || denied.Body != "" {
		t.Fatalf("read sibling owner item through exact grant = %+v, error %v; want content-free denial", denied, err)
	}
	if denied, err := repository.ReadItem(ctx, recipient.AdultID, owner.CompartmentID, sharedItem.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" || denied.Body != "" {
		t.Fatalf("direct cross-compartment read before reopen = %+v, error %v; want content-free denial", denied, err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store before expiry/reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before expiry/reopen: %v", err)
	}
	now = now.Add(time.Duration(agentcontext.FamilySharingMinInviteSeconds)*time.Second + time.Second)
	reopenKey := bytes.Repeat([]byte{0x6a}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after reopen) error = %v", err)
	}
	reopenedOwner, err := reopened.Overview(ctx, owner.AdultID)
	if err != nil || reopenedOwner.CompartmentID != owner.CompartmentID || len(reopenedOwner.Items) != 2 {
		t.Fatalf("owner overview after expiry/reopen = %+v, error %v; want both unchanged owner-private items", reopenedOwner, err)
	}
	reopenedRecipient, err := reopened.Overview(ctx, recipient.AdultID)
	if err != nil || reopenedRecipient.CompartmentID != recipient.CompartmentID || len(reopenedRecipient.Items) != 1 ||
		reopenedRecipient.Items[0].ID != recipientItem.ID || len(reopenedRecipient.IncomingGrants) != 1 ||
		reopenedRecipient.IncomingGrants[0].ID != grant.ID || reopenedRecipient.IncomingGrants[0].ItemID != sharedItem.ID ||
		reopenedRecipient.IncomingGrants[0].Scope != agentcontext.FamilySharingScopePassportItemRead ||
		reopenedRecipient.IncomingGrants[0].State != "expired" {
		t.Fatalf("recipient overview after expiry/reopen = %+v, error %v; want only its private item plus redacted expired exact grant", reopenedRecipient, err)
	}
	if len(reopenedRecipient.IncomingInvites) != 1 || reopenedRecipient.IncomingInvites[0].ID != invitation.ID ||
		reopenedRecipient.IncomingInvites[0].ItemID != sharedItem.ID ||
		reopenedRecipient.IncomingInvites[0].ItemVersion != sharedItem.Version ||
		reopenedRecipient.IncomingInvites[0].ItemContentSHA256 != sharedItem.ContentSHA256 ||
		reopenedRecipient.IncomingInvites[0].State != "accepted" {
		t.Fatalf("recipient invitation metadata after expiry/reopen = %+v; want same exact accepted item/version/digest", reopenedRecipient.IncomingInvites)
	}
	for name, itemID := range map[string]string{
		"expired shared item":   sharedItem.ID,
		"unshared sibling item": unsharedItem.ID,
	} {
		denied, err := reopened.ReadGrantedItem(ctx, recipient.AdultID, grant.ID, itemID)
		if !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" || denied.Body != "" {
			t.Errorf("ReadGrantedItem(%s) after reopen = %+v, error %v; want content-free denial", name, denied, err)
		}
	}
	if denied, err := reopened.ReadItem(ctx, recipient.AdultID, owner.CompartmentID, sharedItem.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" || denied.Body != "" {
		t.Fatalf("direct owner-compartment read after expiry/reopen = %+v, error %v; want content-free denial", denied, err)
	}
	for itemID, expected := range map[string]agentcontext.FamilySharingItem{
		sharedItem.ID:   sharedItem,
		unsharedItem.ID: unsharedItem,
	} {
		readback, err := reopened.ReadItem(ctx, owner.AdultID, owner.CompartmentID, itemID)
		if err != nil || readback != expected {
			t.Errorf("owner readback after expiry/reopen for %s = %+v, error %v; want original item unchanged", itemID, readback, err)
		}
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened store status = %+v, error %v; want synthetic-only with real-data import disabled", status, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close reopened candidate store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
}
