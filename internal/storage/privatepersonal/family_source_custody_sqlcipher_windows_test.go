//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestDurableSyntheticFamilySourceCustodyPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-family-source.sqlcipher")
	key := bytes.Repeat([]byte{0x54}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	sourceBytes := []byte("Synthetic Passport source has one exact café citation.")
	quote := []byte("café citation")
	start := bytes.Index(sourceBytes, quote)
	if start < 0 {
		t.Fatal("synthetic source quote is absent")
	}
	const ownerID = "adult-synth-sqlcipher-source-owner"
	const recipientID = "adult-synth-sqlcipher-source-recipient"
	const sourceID = "synth-sqlcipher-family-source"
	const sourceRef = "synth-sqlcipher-family-ref"

	firstStore, firstConnector := openFamilySharingSQLCipherStore(t, ctx, path, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, firstStore)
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
	if _, err := first.Overview(ctx, recipientID); err != nil {
		t.Fatal(err)
	}
	if _, err := firstCustody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sourceBytes); err != nil {
		t.Fatal(err)
	}
	linked := first.(FamilySharingSourceLinkedRepository)
	item, err := linked.CreateSourceLinkedItem(ctx, ownerID, "Synthetic cited item", "Synthetic family wording",
		FamilySharingSourceSelection{SourceID: sourceID, SourceRef: sourceRef, StartByte: start, EndByte: start + len(quote)}, true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := first.CreateInvitation(ctx, ownerID, recipientID, item.ID, item.Version, item.ContentSHA256, "Synthetic exact citation review", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation(ctx, recipientID, invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatal(err)
	}

	reopenKey := bytes.Repeat([]byte{0x54}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, path, reopenKey, true)
	clear(reopenKey)
	reopenedCustody, err := NewSyntheticFamilySourceCustody(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewFamilySharingRepositoryWithSourceReader(reopenedStore, reopenedCustody)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID); err != nil || got.Body != item.Body ||
		got.FamilySharingSourceCitation != item.FamilySharingSourceCitation || got.CompartmentID != owner.CompartmentID {
		t.Fatalf("SQLCipher cited granted read after reopen = %+v, %v", got, err)
	}
	if _, err := reopened.RevokeGrant(ctx, ownerID, grant.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatal(err)
	}

	finalKey := bytes.Repeat([]byte{0x54}, sqlcipher.RequiredKeyBytes)
	finalStore, _ := openFamilySharingSQLCipherStore(t, ctx, path, finalKey, true)
	clear(finalKey)
	finalCustody, err := NewSyntheticFamilySourceCustody(finalStore)
	if err != nil {
		t.Fatal(err)
	}
	final, err := NewFamilySharingRepositoryWithSourceReader(finalStore, finalCustody)
	if err != nil {
		t.Fatal(err)
	}
	if denied, err := final.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" {
		t.Fatalf("SQLCipher granted read after revocation/reopen = %+v, %v; want denial", denied, err)
	}
}

func TestOrdinaryFamilySourceForgetPinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-family-forget.sqlcipher")
	key := bytes.Repeat([]byte{0x58}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	const ownerID = "adult-synth-forget-owner"
	const recipientID = "adult-synth-forget-recipient"
	const pendingID = "adult-synth-forget-pending"
	const sourceID = "synth-forget-source"
	const sourceRef = "synth-forget-reference"
	const siblingSourceID = "synth-forget-sibling-source"
	const siblingSourceRef = "synth-forget-sibling-reference"
	sourceBytes := []byte("Synthetic family source: exact cited words.")
	siblingBytes := []byte("Synthetic sibling source: private words persist.")
	quote := []byte("exact cited words")
	siblingQuote := []byte("private words persist")
	start := bytes.Index(sourceBytes, quote)
	siblingStart := bytes.Index(siblingBytes, siblingQuote)
	if start < 0 || siblingStart < 0 {
		t.Fatal("synthetic citation fixture is absent")
	}

	firstStore, firstConnector := openFamilySharingSQLCipherStore(t, ctx, path, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, firstStore)
	first, err := NewFamilySharingRepository(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	custody, err := NewSyntheticFamilySourceCustody(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := first.Overview(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, recipientID); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, pendingID); err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sourceBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, siblingSourceID, siblingSourceRef, siblingBytes); err != nil {
		t.Fatal(err)
	}
	linked := first.(FamilySharingSourceLinkedRepository)
	item, err := linked.CreateSourceLinkedItem(ctx, ownerID, "Cited item", "Synthetic shared wording",
		FamilySharingSourceSelection{SourceID: sourceID, SourceRef: sourceRef, StartByte: start, EndByte: start + len(quote)}, true)
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := linked.CreateSourceLinkedItem(ctx, ownerID, "Private sibling", "Synthetic private wording",
		FamilySharingSourceSelection{SourceID: siblingSourceID, SourceRef: siblingSourceRef,
			StartByte: siblingStart, EndByte: siblingStart + len(siblingQuote)}, true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := first.CreateInvitation(ctx, ownerID, recipientID, item.ID, item.Version, item.ContentSHA256,
		"Synthetic exact citation review", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation(ctx, recipientID, invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := first.CreateInvitation(ctx, ownerID, pendingID, item.ID, item.Version, item.ContentSHA256,
		"Synthetic pending citation review", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatal(err)
	}

	reopenKey := bytes.Repeat([]byte{0x58}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, path, reopenKey, true)
	clear(reopenKey)
	reopened, err := NewFamilySharingRepository(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	reopenedCustody, err := NewSyntheticFamilySourceCustody(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID); err != nil ||
		got.FamilySharingSourceCitation != item.FamilySharingSourceCitation || got.Body != item.Body {
		t.Fatalf("ordinary cited recipient read after reopen = %+v, %v", got, err)
	}
	if denied, err := reopened.ReadGrantedItem(ctx, recipientID, grant.ID, sibling.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" {
		t.Fatalf("sibling read through exact grant = %+v, %v; want denial", denied, err)
	}
	preview, err := reopenedCustody.PreviewSyntheticFamilySourceForget(ctx, ownerID, sourceID, sourceRef)
	if err != nil || len(preview.LinkedItemIDs) != 1 || preview.LinkedItemIDs[0] != item.ID ||
		len(preview.ActiveGrantIDs) != 1 || preview.ActiveGrantIDs[0] != grant.ID ||
		len(preview.PendingInvitationIDs) != 1 || preview.PendingInvitationIDs[0] != pending.ID {
		t.Fatalf("exact source-forget preview = %+v, %v", preview, err)
	}
	if denied, err := reopenedCustody.PreviewSyntheticFamilySourceForget(ctx, recipientID, sourceID, sourceRef); !errors.Is(err, ErrUnavailable) || denied.SourceID != "" {
		t.Fatalf("other adult source-forget preview = %+v, %v; want denial", denied, err)
	}
	if _, err := reopenedCustody.ForgetSyntheticFamilySource(ctx, preview, false); !errors.Is(err, agentcontext.ErrFamilySharingInvalid) {
		t.Fatalf("unconfirmed source forget = %v; want invalid", err)
	}
	if _, err := reopenedCustody.ForgetSyntheticFamilySource(ctx, preview, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("source forget with live shares = %v; want conflict", err)
	}
	if _, err := reopened.RevokeGrant(ctx, ownerID, grant.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := reopenedCustody.ForgetSyntheticFamilySource(ctx, preview, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("source forget with stale preview = %v; want conflict", err)
	}
	preview, err = reopenedCustody.PreviewSyntheticFamilySourceForget(ctx, ownerID, sourceID, sourceRef)
	if err != nil || len(preview.ActiveGrantIDs) != 0 || len(preview.PendingInvitationIDs) != 1 {
		t.Fatalf("preview after revocation = %+v, %v", preview, err)
	}
	if _, err := reopenedCustody.ForgetSyntheticFamilySource(ctx, preview, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("source forget with pending invitation = %v; want conflict", err)
	}
	if _, err := reopened.CancelInvitation(ctx, ownerID, pending.ID, true); err != nil {
		t.Fatal(err)
	}
	preview, err = reopenedCustody.PreviewSyntheticFamilySourceForget(ctx, ownerID, sourceID, sourceRef)
	if err != nil || len(preview.ActiveGrantIDs) != 0 || len(preview.PendingInvitationIDs) != 0 {
		t.Fatalf("preview after revocation and cancellation = %+v, %v", preview, err)
	}
	altered := preview
	altered.SourceSHA256 = sibling.SourceSHA256
	if _, err := reopenedCustody.ForgetSyntheticFamilySource(ctx, altered, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("changed digest confirmation = %v; want conflict", err)
	}
	result, err := reopenedCustody.ForgetSyntheticFamilySource(ctx, preview, true)
	if err != nil || !result.SourceRemoved || !result.SourceAbsentFromActiveStore ||
		len(result.LinkedItemIDsRetained) != 1 || result.LinkedItemIDsRetained[0] != item.ID ||
		result.Scope != "active_store_only" || result.ErasureClaim != "not_securely_erased" {
		t.Fatalf("confirmed source forget result = %+v, %v", result, err)
	}
	if _, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, sourceID, sourceRef); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("source readback after forget = %v; want absent", err)
	}
	if _, err := reopened.CreateInvitation(ctx, ownerID, recipientID, item.ID, item.Version, item.ContentSHA256,
		"Must not share without retained source", 3600, true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("new share of uncustodied cited item = %v; want unavailable", err)
	}
	if got, err := reopened.ReadItem(ctx, ownerID, owner.CompartmentID, sibling.ID); err != nil || got.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation {
		t.Fatalf("sibling citation after scoped forget = %+v, %v", got, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatal(err)
	}

	finalKey := bytes.Repeat([]byte{0x58}, sqlcipher.RequiredKeyBytes)
	finalStore, _ := openFamilySharingSQLCipherStore(t, ctx, path, finalKey, true)
	clear(finalKey)
	final, err := NewFamilySharingRepository(finalStore)
	if err != nil {
		t.Fatal(err)
	}
	if denied, err := final.ReadItem(ctx, ownerID, owner.CompartmentID, item.ID); !errors.Is(err, ErrUnavailable) || denied.ID != "" {
		t.Fatalf("forgotten cited owner read after restart = %+v, %v; want unavailable", denied, err)
	}
	if denied, err := final.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" {
		t.Fatalf("revoked recipient read after restart = %+v, %v; want denial", denied, err)
	}
	if got, err := final.ReadItem(ctx, ownerID, owner.CompartmentID, sibling.ID); err != nil ||
		got.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation || got.Body != sibling.Body {
		t.Fatalf("sibling cited item after restart = %+v, %v", got, err)
	}
	finalCustody, err := NewSyntheticFamilySourceCustody(finalStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := finalCustody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sourceBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := finalCustody.ForgetSyntheticFamilySource(ctx, preview, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("replayed preview after exact source reimport = %v; want conflict", err)
	}
	if denied, err := final.ReadGrantedItem(ctx, recipientID, grant.ID, item.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ID != "" {
		t.Fatalf("revoked recipient read after exact source reimport = %+v, %v; want denial", denied, err)
	}
}
