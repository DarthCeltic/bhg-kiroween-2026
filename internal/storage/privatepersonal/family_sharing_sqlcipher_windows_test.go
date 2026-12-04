//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSyntheticFamilySharingGrantAndRevocationSurvivePinnedSQLCipherReopens(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-sharing.sqlcipher")
	key := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	now := time.Date(2026, time.November, 5, 18, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	store, connector := openFamilySharingSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, store)
	first, err := newFamilySharingRepository(store, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	sharerBefore, err := first.Overview(ctx, "adult-synth-share-a")
	if err != nil {
		t.Fatalf("Overview(sharer before) error = %v", err)
	}
	recipientBefore, err := first.Overview(ctx, "adult-synth-share-b")
	if err != nil || sharerBefore.AdultID == recipientBefore.AdultID || sharerBefore.CompartmentID == recipientBefore.CompartmentID {
		t.Fatalf("adult overviews = %#v / %#v, error %v; want distinct synthetic adult compartments", sharerBefore, recipientBefore, err)
	}
	item, err := first.CreateItem(ctx, sharerBefore.AdultID, "SYNTHETIC_SHARE_ITEM", "Synthetic exact-item body; no real family data.", true)
	if err != nil {
		t.Fatalf("CreateItem(synthetic sharer item) error = %v", err)
	}
	if _, err := first.ReadItem(ctx, recipientBefore.AdultID, item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadItem(recipient before grant) error = %v; want compartment denial", err)
	}
	invitation, err := first.CreateInvitation(ctx, sharerBefore.AdultID, recipientBefore.AdultID, item.ID, item.Version,
		item.ContentSHA256, "Review this exact synthetic Passport item", 3600, true)
	if err != nil || invitation.ItemID != item.ID || invitation.CompartmentID != item.CompartmentID ||
		invitation.ItemVersion != item.Version || invitation.ItemContentSHA256 != item.ContentSHA256 {
		t.Fatalf("CreateInvitation(exact item) = %+v, error %v; want captured item, compartment, version, and digest", invitation, err)
	}
	grant, err := first.AcceptInvitation(ctx, recipientBefore.AdultID, invitation.ID, true)
	if err != nil || grant.InvitationID != invitation.ID || grant.SharerAdultID != sharerBefore.AdultID ||
		grant.RecipientAdultID != recipientBefore.AdultID || grant.CompartmentID != item.CompartmentID ||
		grant.ItemID != item.ID || grant.Scope != agentcontext.FamilySharingScopePassportItemRead || grant.State != "active" {
		t.Fatalf("AcceptInvitation(exact scope) = %+v, error %v; want recipient-bound read grant for one item", grant, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before first reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before first reopen) error = %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after first reopen) error = %v", err)
	}
	sharerAfter, err := reopened.Overview(ctx, sharerBefore.AdultID)
	if err != nil {
		t.Fatalf("Overview(sharer after reopen) error = %v", err)
	}
	recipientAfter, err := reopened.Overview(ctx, recipientBefore.AdultID)
	if err != nil || sharerAfter.CompartmentID != sharerBefore.CompartmentID ||
		recipientAfter.CompartmentID != recipientBefore.CompartmentID || sharerAfter.CompartmentID == recipientAfter.CompartmentID ||
		len(sharerAfter.Items) != 1 || sharerAfter.Items[0].ID != item.ID ||
		len(recipientAfter.Items) != 0 || len(recipientAfter.IncomingGrants) != 1 ||
		recipientAfter.IncomingGrants[0].ID != grant.ID || recipientAfter.IncomingGrants[0].State != "active" {
		t.Fatalf("overviews after first reopen = %#v / %#v, error %v; want both exact private compartments and active exact grant", sharerAfter, recipientAfter, err)
	}
	readback, err := reopened.ReadGrantedItem(ctx, recipientBefore.AdultID, grant.ID, item.ID)
	if err != nil || readback.ID != item.ID || readback.CompartmentID != item.CompartmentID ||
		readback.Version != item.Version || readback.ContentSHA256 != item.ContentSHA256 || readback.Body != item.Body {
		t.Fatalf("ReadGrantedItem(after first reopen) = %+v, error %v; want exact approved item through its grant", readback, err)
	}
	if _, err := reopened.ReadItem(ctx, recipientBefore.AdultID, item.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadItem(direct after first reopen) error = %v; want compartment denial", err)
	}
	if _, err := reopened.RevokeGrant(ctx, sharerBefore.AdultID, grant.ID, true); err != nil {
		t.Fatalf("RevokeGrant(sharer) error = %v", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("store.Close(before revocation reopen) error = %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(before revocation reopen) error = %v", err)
	}

	revocationReopenKey := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	finalStore, finalConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, revocationReopenKey, true)
	clear(revocationReopenKey)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, finalStore)
	final, err := newFamilySharingRepository(finalStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after revocation reopen) error = %v", err)
	}
	finalSharer, err := final.Overview(ctx, sharerBefore.AdultID)
	if err != nil {
		t.Fatalf("Overview(sharer after revocation reopen) error = %v", err)
	}
	finalRecipient, err := final.Overview(ctx, recipientBefore.AdultID)
	if err != nil || finalSharer.CompartmentID != sharerBefore.CompartmentID ||
		finalRecipient.CompartmentID != recipientBefore.CompartmentID || finalSharer.CompartmentID == finalRecipient.CompartmentID ||
		len(finalRecipient.IncomingGrants) != 1 || finalRecipient.IncomingGrants[0].ID != grant.ID ||
		finalRecipient.IncomingGrants[0].State != "revoked" {
		t.Fatalf("overviews after revocation reopen = %#v / %#v, error %v; want distinct compartments and persisted revoked grant", finalSharer, finalRecipient, err)
	}
	if _, err := final.ReadGrantedItem(ctx, recipientBefore.AdultID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadGrantedItem(after persisted revocation) error = %v; want denied", err)
	}
	if err := finalStore.Close(); err != nil {
		t.Fatalf("store.Close(after revocation reopen) error = %v", err)
	}
	if err := finalConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after revocation reopen) error = %v", err)
	}
}

func TestSyntheticPassportOwnerCompartmentBindingsSurvivePinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-owner-bindings.sqlcipher")
	key := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	now := time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	store, connector := openFamilySharingSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, store)
	first, err := newFamilySharingRepository(store, clock)
	if err != nil {
		t.Fatal(err)
	}
	binder := first.(FamilySharingPrincipalBindingRepository)
	identityA := agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-owner-a", IdentityRevision: 3}
	identityB := agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-b", AdultID: "adult-synth-owner-b", IdentityRevision: 8}
	bindingA, err := binder.BindPassportOwnerToAdult(ctx, identityA)
	if err != nil {
		t.Fatalf("bind synthetic Passport owner A: %v", err)
	}
	bindingB, err := binder.BindPassportOwnerToAdult(ctx, identityB)
	if err != nil || bindingA.CompartmentID == bindingB.CompartmentID {
		t.Fatalf("bind synthetic Passport owner B = %+v, error %v; want separate compartment", bindingB, err)
	}
	item, err := first.CreateItem(ctx, identityA.AdultID, "SYNTHETIC_OWNER_BOUND_ITEM", "Synthetic private item for exact grant test.", true)
	if err != nil {
		t.Fatalf("CreateItem(owner A) error = %v", err)
	}
	if _, err := first.ReadItem(ctx, identityB.AdultID, bindingA.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadItem(owner B before grant) error = %v; want denial despite distinct authenticated identity", err)
	}
	invitation, err := first.CreateInvitation(ctx, identityA.AdultID, identityB.AdultID, item.ID, item.Version,
		item.ContentSHA256, "Review this exact synthetic item", 3600, true)
	if err != nil {
		t.Fatalf("CreateInvitation(exact item) error = %v", err)
	}
	grant, err := first.AcceptInvitation(ctx, identityB.AdultID, invitation.ID, true)
	if err != nil {
		t.Fatalf("AcceptInvitation(exact scope) error = %v", err)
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
	defer func() {
		_ = reopenedStore.Close()
		_ = reopenedConnector.Close()
	}()
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	reopenedBinder := reopened.(FamilySharingPrincipalBindingRepository)
	if got, err := reopenedBinder.BindPassportOwnerToAdult(ctx, identityA); err != nil || got != bindingA {
		t.Fatalf("owner A binding after SQLCipher reopen = %+v, error %v; want exact persisted binding", got, err)
	}
	if got, err := reopenedBinder.BindPassportOwnerToAdult(ctx, identityB); err != nil || got != bindingB {
		t.Fatalf("owner B binding after SQLCipher reopen = %+v, error %v; want exact persisted binding", got, err)
	}
	if _, err := reopenedBinder.BindPassportOwnerToAdult(ctx, agentcontext.FamilySharingPrincipalIdentity{
		PassportOwnerID: "passport-owner-synth-c", AdultID: identityA.AdultID, IdentityRevision: 1,
	}); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("second owner claiming owner A adult after reopen error = %v; want denial", err)
	}
	if _, err := reopenedBinder.BindPassportOwnerToAdult(ctx, agentcontext.FamilySharingPrincipalIdentity{
		PassportOwnerID: identityA.PassportOwnerID, AdultID: identityA.AdultID, IdentityRevision: identityA.IdentityRevision + 1,
	}); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("stale owner A identity revision after reopen error = %v; want conflict", err)
	}
	ownerAOverview, err := reopened.Overview(ctx, identityA.AdultID)
	if err != nil || ownerAOverview.CompartmentID != bindingA.CompartmentID {
		t.Fatalf("owner A overview after reopen = %+v, error %v; want bound compartment", ownerAOverview, err)
	}
	ownerBOverview, err := reopened.Overview(ctx, identityB.AdultID)
	if err != nil || ownerBOverview.CompartmentID != bindingB.CompartmentID || ownerBOverview.CompartmentID == ownerAOverview.CompartmentID {
		t.Fatalf("owner B overview after reopen = %+v, error %v; want separate bound compartment", ownerBOverview, err)
	}
	if _, err := reopened.ReadItem(ctx, identityB.AdultID, bindingA.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("ReadItem(owner B direct after reopen) error = %v; want denial", err)
	}
	if itemReadback, err := reopened.ReadGrantedItem(ctx, identityB.AdultID, grant.ID, item.ID); err != nil || itemReadback.ContentSHA256 != item.ContentSHA256 || itemReadback.Version != item.Version {
		t.Fatalf("ReadGrantedItem(owner B exact grant after reopen) = %+v, error %v; want separately granted exact item", itemReadback, err)
	}
}

func openFamilySharingSQLCipherStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("create SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := Open(ctx, StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("Open(synthetic-only SQLCipher store, existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return store, connector
}

func assertFamilySharingSQLCipherSyntheticStatus(t *testing.T, ctx context.Context, store Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, RequiredSQLCipherVersion) {
		t.Fatalf("Status() = %+v, error %v; want SQLCipher %s, synthetic-only state, and real-data import disabled", status, err, RequiredSQLCipherVersion)
	}
}
