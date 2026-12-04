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

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSyntheticFamilyItemForgetExactSiblingAndExclusiveSourcePinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-family-item-forget.sqlcipher")
	key := bytes.Repeat([]byte{0x5a}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	const ownerID = "adult-synth-item-forget-owner"
	const recipientID = "adult-synth-item-forget-recipient"
	const sourceID = "synth-item-forget-shared-source"
	const sourceRef = "synth-item-forget-shared-ref"
	const exclusiveID = "synth-item-forget-exclusive-source"
	const exclusiveRef = "synth-item-forget-exclusive-ref"
	sharedBytes := []byte("Synthetic custody: target-only phrase and sibling-only phrase.")
	exclusiveBytes := []byte("Synthetic exclusive source: discard-only phrase.")
	firstStore, firstConnector := openFamilySharingSQLCipherStore(t, ctx, path, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, firstStore)
	repository, err := NewFamilySharingRepository(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := repository.Overview(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Overview(ctx, recipientID); err != nil {
		t.Fatal(err)
	}
	custody, err := NewSyntheticFamilySourceCustody(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sharedBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, exclusiveID, exclusiveRef, exclusiveBytes); err != nil {
		t.Fatal(err)
	}
	linked := repository.(FamilySharingSourceLinkedRepository)
	create := func(title, body, id, ref string, source, quote []byte) agentcontext.FamilySharingItem {
		t.Helper()
		start := bytes.Index(source, quote)
		if start < 0 {
			t.Fatal("synthetic quote absent")
		}
		item, err := linked.CreateSourceLinkedItem(ctx, ownerID, title, body,
			FamilySharingSourceSelection{SourceID: id, SourceRef: ref, StartByte: start, EndByte: start + len(quote)}, true)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	target := create("TARGET_PRIVATE_TITLE", "TARGET_PRIVATE_BODY", sourceID, sourceRef, sharedBytes, []byte("target-only phrase"))
	sibling := create("Sibling", "Sibling body", sourceID, sourceRef, sharedBytes, []byte("sibling-only phrase"))
	exclusive := create("Exclusive", "Exclusive body", exclusiveID, exclusiveRef, exclusiveBytes, []byte("discard-only phrase"))
	invitation, err := repository.CreateInvitation(ctx, ownerID, recipientID, target.ID, target.Version, target.ContentSHA256, "Synthetic exact grant", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := repository.AcceptInvitation(ctx, recipientID, invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := repository.ReadGrantedItem(ctx, recipientID, grant.ID, target.ID); err != nil || got.FamilySharingSourceCitation != target.FamilySharingSourceCitation {
		t.Fatalf("recipient read before forget = %+v, %v", got, err)
	}
	forgetter := repository.(FamilySharingItemForgetRepository)
	preview, err := forgetter.PreviewSyntheticFamilyItemForget(ctx, ownerID, owner.CompartmentID, target.ID)
	if err != nil || preview.SourceDisposition != familyItemSourceRetainSibling ||
		len(preview.SourceSiblingItemIDs) != 1 || preview.SourceSiblingItemIDs[0] != sibling.ID ||
		len(preview.ActiveGrantIDs) != 1 || preview.ActiveGrantIDs[0] != grant.ID {
		t.Fatalf("shared-source exact preview = %+v, %v", preview, err)
	}
	if denied, err := forgetter.PreviewSyntheticFamilyItemForget(ctx, recipientID, owner.CompartmentID, target.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) || denied.ItemID != "" {
		t.Fatalf("other-adult preview = %+v, %v; want denial", denied, err)
	}
	if _, err := forgetter.ForgetSyntheticFamilyItem(ctx, preview, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("forget while recipient active = %v; want conflict", err)
	}
	if _, err := repository.RevokeGrant(ctx, ownerID, grant.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := forgetter.ForgetSyntheticFamilyItem(ctx, preview, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("stale review after revocation = %v; want conflict", err)
	}
	preview, err = forgetter.PreviewSyntheticFamilyItemForget(ctx, ownerID, owner.CompartmentID, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	changed := preview
	changed.SourceSHA256 = exclusive.SourceSHA256
	if _, err := forgetter.ForgetSyntheticFamilyItem(ctx, changed, true); !errors.Is(err, agentcontext.ErrFamilySharingConflict) {
		t.Fatalf("changed exact source digest = %v; want conflict", err)
	}
	result, err := forgetter.ForgetSyntheticFamilyItem(ctx, preview, true)
	if err != nil || !result.ItemAbsentFromActiveStore || result.SourceDisposition != familyItemSourceRetainSibling ||
		result.SourceAbsentFromActiveStore || result.ErasureClaim != "not_securely_erased" {
		t.Fatalf("shared-source forget = %+v, %v", result, err)
	}
	if _, err := repository.ReadItem(ctx, ownerID, owner.CompartmentID, target.ID); !errors.Is(err, agentcontext.ErrFamilySharingNotFound) {
		t.Fatalf("target owner read after forget = %v; want absent", err)
	}
	if _, err := repository.ReadGrantedItem(ctx, recipientID, grant.ID, target.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient read after forget = %v; want denial", err)
	}
	if got, err := repository.ReadItem(ctx, ownerID, owner.CompartmentID, sibling.ID); err != nil || got.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation {
		t.Fatalf("sibling citation after target forget = %+v, %v", got, err)
	}
	if status, err := custody.ReadSyntheticFamilySourceStatus(ctx, ownerID, sourceID, sourceRef); err != nil || !status.SourcePresent {
		t.Fatalf("shared source status = %+v, %v; want retained", status, err)
	}
	exclusivePreview, err := forgetter.PreviewSyntheticFamilyItemForget(ctx, ownerID, owner.CompartmentID, exclusive.ID)
	if err != nil || exclusivePreview.SourceDisposition != familyItemSourceRemoveExact || len(exclusivePreview.SourceSiblingItemIDs) != 0 {
		t.Fatalf("exclusive source preview = %+v, %v", exclusivePreview, err)
	}
	exclusiveResult, err := forgetter.ForgetSyntheticFamilyItem(ctx, exclusivePreview, true)
	if err != nil || !exclusiveResult.SourceAbsentFromActiveStore || exclusiveResult.StoreRevision <= exclusivePreview.StoreRevision {
		t.Fatalf("exclusive source forget = %+v, %v", exclusiveResult, err)
	}
	if status, err := custody.ReadSyntheticFamilySourceStatus(ctx, ownerID, exclusiveID, exclusiveRef); err != nil || status.SourcePresent {
		t.Fatalf("exclusive source status = %+v, %v; want absent", status, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatal(err)
	}
	reopenKey := bytes.Repeat([]byte{0x5a}, sqlcipher.RequiredKeyBytes)
	reopenedStore, _ := openFamilySharingSQLCipherStore(t, ctx, path, reopenKey, true)
	clear(reopenKey)
	reopened, err := NewFamilySharingRepository(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ReadItem(ctx, ownerID, owner.CompartmentID, target.ID); !errors.Is(err, agentcontext.ErrFamilySharingNotFound) {
		t.Fatalf("target owner read after reopen = %v; want absent", err)
	}
	if _, err := reopened.ReadGrantedItem(ctx, recipientID, grant.ID, target.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient read after reopen = %v; want denial", err)
	}
	if got, err := reopened.ReadItem(ctx, ownerID, owner.CompartmentID, sibling.ID); err != nil ||
		got.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation || got.Body != sibling.Body {
		t.Fatalf("sibling exact citation after reopen = %+v, %v", got, err)
	}
	reopenedCustody, err := NewSyntheticFamilySourceCustody(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if status, err := reopenedCustody.ReadSyntheticFamilySourceStatus(ctx, ownerID, sourceID, sourceRef); err != nil || !status.SourcePresent {
		t.Fatalf("shared source after reopen = %+v, %v", status, err)
	}
	if status, err := reopenedCustody.ReadSyntheticFamilySourceStatus(ctx, ownerID, exclusiveID, exclusiveRef); err != nil || status.SourcePresent {
		t.Fatalf("exclusive source after reopen = %+v, %v", status, err)
	}
	paired, err := reopened.RegisterDevice(ctx, ownerID, "Synthetic recovered device", true)
	if err != nil {
		t.Fatalf("register later device after item forget: %v", err)
	}
	batch, err := reopened.ReadDeviceChanges(ctx, ownerID, paired.ID)
	if err != nil || len(batch.Events) != 3 || batch.Events[0].ForgottenItemID != target.ID ||
		batch.Events[0].Item != (agentcontext.FamilySharingItem{}) ||
		batch.Events[1].Item.ID != sibling.ID || batch.Events[1].Item.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation ||
		batch.Events[2].ForgottenItemID != exclusive.ID || batch.Events[2].Item != (agentcontext.FamilySharingItem{}) {
		t.Fatalf("recovered tombstones and sibling batch = %+v, %v", batch, err)
	}
	encoded, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{target.Title, target.Body, target.Quote, exclusive.Body, exclusive.Quote} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("forgotten wording appears in recovered device batch: %q", secret)
		}
	}
	if _, err := reopened.AcknowledgeDeviceChanges(ctx, ownerID, paired.ID, batch.AfterCursor, batch.NextCursor,
		strings.Repeat("0", 64), true); !errors.Is(err, agentcontext.ErrFamilyDeviceSyncConflict) {
		t.Fatalf("wrong recovered batch digest = %v; want conflict", err)
	}
	ack, err := reopened.AcknowledgeDeviceChanges(ctx, ownerID, paired.ID, batch.AfterCursor, batch.NextCursor, batch.BatchSHA256, true)
	if err != nil || ack.Device.Cursor != batch.NextCursor || ack.Receipt.BatchSHA256 != batch.BatchSHA256 {
		t.Fatalf("exact recovered batch acknowledgement = %+v, %v", ack, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}
	finalKey := bytes.Repeat([]byte{0x5a}, sqlcipher.RequiredKeyBytes)
	finalStore, _ := openFamilySharingSQLCipherStore(t, ctx, path, finalKey, true)
	clear(finalKey)
	final, err := NewFamilySharingRepository(finalStore)
	if err != nil {
		t.Fatal(err)
	}
	if receipt, err := final.ReadDeviceAckReceipt(ctx, ownerID, paired.ID, owner.CompartmentID,
		batch.AfterCursor, batch.NextCursor, batch.BatchSHA256); err != nil || !receipt.Replayed || receipt.Device.Cursor != batch.NextCursor {
		t.Fatalf("exact device acknowledgement after reopen = %+v, %v", receipt, err)
	}
	if got, err := final.ReadItem(ctx, ownerID, owner.CompartmentID, sibling.ID); err != nil ||
		got.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation || got.Body != sibling.Body {
		t.Fatalf("sibling citation after device acknowledgement reopen = %+v, %v", got, err)
	}
}
