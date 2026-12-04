package privatepersonal

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestDurableSyntheticFamilySourceCustodyGrantReopenRevoke(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "durable-synthetic-family-source.db")
	const ownerID = "adult-synth-durable-owner"
	const recipientID = "adult-synth-durable-recipient"
	const otherID = "adult-synth-durable-other"
	const sourceID = "synth-durable-family-source-001"
	const sourceRef = "synth-durable-family-reference-001"
	sourceBytes := []byte("Synthetic receipt: café passage is cited. Another passage remains private.")
	quote := []byte("café passage")
	start := bytes.Index(sourceBytes, quote)
	if start < 0 {
		t.Fatal("synthetic quote is absent")
	}

	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	firstCustody, err := NewSyntheticFamilySourceCustody(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	first, err := NewFamilySharingRepositoryWithSourceReader(firstStore, firstCustody)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := first.Overview(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	recipient, err := first.Overview(ctx, recipientID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, otherID); err != nil {
		t.Fatal(err)
	}
	legacy, err := first.CreateItem(ctx, ownerID, "Unlinked synthetic note", "Older family data stays readable", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := firstCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, sourceID, sourceRef); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("source load before lazy migration = %v, want unavailable", err)
	}
	record, err := firstCustody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sourceBytes)
	if err != nil || record.CompartmentID != owner.CompartmentID || !bytes.Equal(record.Bytes, sourceBytes) {
		t.Fatalf("durable synthetic source save = %+v, %v", record, err)
	}
	if repeated, err := firstCustody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sourceBytes); err != nil || !bytes.Equal(repeated.Bytes, sourceBytes) {
		t.Fatalf("exact source save retry = %+v, %v; want idempotent", repeated, err)
	}
	if _, err := firstCustody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, []byte("Changed synthetic source")); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("changed bytes under one reference = %v, want conflict", err)
	}
	if _, err := firstCustody.LoadSyntheticFamilySource(ctx, recipient.CompartmentID, sourceID, sourceRef); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("other adult source lookup = %v, want unavailable", err)
	}
	if _, err := firstCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, sourceID, "synth-other-reference"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("wrong source reference lookup = %v, want unavailable", err)
	}
	linked := first.(FamilySharingSourceLinkedRepository)
	item, err := linked.CreateSourceLinkedItem(ctx, ownerID, "Cited synthetic note", "Owner-reviewed synthetic interpretation",
		FamilySharingSourceSelection{SourceID: sourceID, SourceRef: sourceRef, StartByte: start, EndByte: start + len(quote)}, true)
	if err != nil || item.CompartmentID != owner.CompartmentID || item.Quote != string(quote) || item.SourceSHA256 == "" {
		t.Fatalf("source-linked item from durable custody = %+v, %v", item, err)
	}
	if _, err := first.ReadItem(ctx, recipientID, owner.CompartmentID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient direct read before grant = %v, want access denied", err)
	}
	invitation, err := first.CreateInvitation(ctx, ownerID, recipientID, item.ID, item.Version, item.ContentSHA256, "Review cited synthetic note", 3600, true)
	if err != nil || invitation.ItemCitationSHA256 != item.CitationSHA256 {
		t.Fatalf("exact cited invitation = %+v, %v", invitation, err)
	}
	grant, err := first.AcceptInvitation(ctx, recipientID, invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	if _, err := NewFamilySharingRepositoryWithSourceReader(reopenedStore, firstCustody); !errors.Is(err, ErrStoreMismatch) {
		t.Fatalf("source reader bound to another store = %v, want store-mismatch refusal", err)
	}
	reopenedCustody, err := NewSyntheticFamilySourceCustody(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewFamilySharingRepositoryWithSourceReader(reopenedStore, reopenedCustody)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.ReadItem(ctx, ownerID, owner.CompartmentID, legacy.ID); err != nil || got.Body != legacy.Body {
		t.Fatalf("older unlinked item after source migration/reopen = %+v, %v", got, err)
	}
	assertGranted := func() {
		t.Helper()
		got, err := reopened.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID)
		if err != nil || got.ID != item.ID || got.Body != item.Body || got.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
			t.Fatalf("recipient exact cited read after reopen = %+v, %v", got, err)
		}
	}
	assertGranted()
	if denied, err := reopened.ReadGrantedItem(ctx, otherID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" {
		t.Fatalf("other adult grant read = %+v, %v; want content-free denial", denied, err)
	}
	if denied, err := reopened.ReadGrantedItem(ctx, recipientID, grant.ID, legacy.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" {
		t.Fatalf("recipient unshared sibling read = %+v, %v; want content-free denial", denied, err)
	}
	if _, err := reopenedStore.conn.ExecContext(ctx, `UPDATE bhg_private_personal_family_sources SET source_bytes = ?
		WHERE compartment_id = ? AND source_id = ? AND source_ref = ?`, []byte("Changed synthetic receipt"), owner.CompartmentID, sourceID, sourceRef); err != nil {
		t.Fatal(err)
	}
	if denied, err := reopened.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID); !errors.Is(err, ErrCorruptStore) || denied.ID != "" {
		t.Fatalf("recipient read after durable byte tamper = %+v, %v; want corrupt-source denial", denied, err)
	}
	if _, err := reopenedStore.conn.ExecContext(ctx, `UPDATE bhg_private_personal_family_sources SET source_bytes = ?
		WHERE compartment_id = ? AND source_id = ? AND source_ref = ?`, sourceBytes, owner.CompartmentID, sourceID, sourceRef); err != nil {
		t.Fatal(err)
	}
	assertGranted()
	if _, err := reopenedStore.conn.ExecContext(ctx, `DELETE FROM bhg_private_personal_family_sources
		WHERE compartment_id = ? AND source_id = ? AND source_ref = ?`, owner.CompartmentID, sourceID, sourceRef); err != nil {
		t.Fatal(err)
	}
	if denied, err := reopened.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID); !errors.Is(err, ErrUnavailable) || denied.ID != "" {
		t.Fatalf("recipient read after source removal = %+v, %v; want unavailable denial", denied, err)
	}
	if _, err := reopened.RevokeGrant(ctx, ownerID, grant.ID, true); err != nil {
		t.Fatalf("owner revocation with missing source: %v", err)
	}
	if _, err := reopenedCustody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sourceBytes); err != nil {
		t.Fatalf("restore synthetic source after revoked grant: %v", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}

	finalStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer finalStore.Close()
	finalCustody, err := NewSyntheticFamilySourceCustody(finalStore)
	if err != nil {
		t.Fatal(err)
	}
	final, err := NewFamilySharingRepositoryWithSourceReader(finalStore, finalCustody)
	if err != nil {
		t.Fatal(err)
	}
	if denied, err := final.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" {
		t.Fatalf("recipient read after revocation/reopen = %+v, %v; want content-free denial", denied, err)
	}
	if got, err := final.ReadItem(ctx, ownerID, owner.CompartmentID, item.ID); err != nil || got.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("owner cited item after revocation/reopen = %+v, %v", got, err)
	}
	if _, err := finalStore.conn.ExecContext(ctx, `DROP TABLE bhg_private_personal_family_source_anchor`); err != nil {
		t.Fatal(err)
	}
	if denied, err := final.ReadItem(ctx, ownerID, owner.CompartmentID, item.ID); !errors.Is(err, ErrCorruptStore) || denied.ID != "" {
		t.Fatalf("owner read with orphaned source table = %+v, %v; want corrupt-schema denial", denied, err)
	}
}

func TestOrdinaryFamilyRepositoryLegacyCitationRequiresExactCustody(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy-cited-family.db")
	const ownerID = "adult-synth-legacy-citation-owner"
	const sourceID = "synth-legacy-family-source"
	const sourceRef = "synth-legacy-family-reference"
	sourceBytes := []byte("Synthetic older family source cites one exact passage.")
	quote := []byte("one exact passage")
	start := bytes.Index(sourceBytes, quote)
	if start < 0 {
		t.Fatal("synthetic quote is absent")
	}

	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	legacyReader := newSyntheticFamilySourceCustody()
	legacy, err := NewFamilySharingRepositoryWithSourceReader(firstStore, legacyReader)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := legacy.Overview(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	legacyReader.put(owner.CompartmentID, sourceID, sourceRef, sourceBytes)
	item, err := legacy.(FamilySharingSourceLinkedRepository).CreateSourceLinkedItem(ctx, ownerID,
		"Older cited item", "Older synthetic wording", FamilySharingSourceSelection{
			SourceID: sourceID, SourceRef: sourceRef, StartByte: start, EndByte: start + len(quote),
		}, true)
	if err != nil {
		t.Fatal(err)
	}
	unlinked, err := legacy.CreateItem(ctx, ownerID, "Older private item", "Unlinked synthetic wording", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	ordinary, err := NewFamilySharingRepository(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if denied, err := ordinary.ReadItem(ctx, ownerID, owner.CompartmentID, item.ID); !errors.Is(err, ErrUnavailable) || denied.ID != "" {
		t.Fatalf("legacy cited item without durable source = %+v, %v; want fail-closed denial", denied, err)
	}
	if got, err := ordinary.ReadItem(ctx, ownerID, owner.CompartmentID, unlinked.ID); err != nil || got.Body != unlinked.Body {
		t.Fatalf("legacy unlinked item after ordinary repository reopen = %+v, %v", got, err)
	}
	custody, err := NewSyntheticFamilySourceCustody(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sourceBytes); err != nil {
		t.Fatal(err)
	}
	if got, err := ordinary.ReadItem(ctx, ownerID, owner.CompartmentID, item.ID); err != nil ||
		got.FamilySharingSourceCitation != item.FamilySharingSourceCitation || got.Body != item.Body {
		t.Fatalf("legacy cited item after exact source import = %+v, %v", got, err)
	}
}
