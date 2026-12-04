//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSyntheticFamilyDeviceSyncRevokedOperationReplayDeniedAfterPinnedSQLCipherReopen(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-revoked-sync-replay.sqlcipher")
	key := bytes.Repeat([]byte{0x4d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	clock := func() time.Time { return time.Date(2026, time.November, 7, 15, 30, 0, 0, time.UTC) }
	const ownerAdultID = "adult-synth-revoked-replay-owner"
	const otherAdultID = "adult-synth-revoked-replay-other"
	const itemTitle = "SYNTHETIC_REVOKED_REPLAY_ITEM"
	const itemBodyV1 = "Synthetic owner-only source item version one."
	const itemBodyV2 = "Synthetic owner-only source item version two."
	const otherTitle = "SYNTHETIC_OTHER_COMPARTMENT_ITEM"
	const otherBody = "A separate synthetic adult compartment remains unchanged."
	const operationID = "fsyncop_00000000000000000000000000000081"

	store, connector := openFamilySharingSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, store)
	first, err := newFamilySharingRepository(store, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	owner, err := first.Overview(ctx, ownerAdultID)
	if err != nil {
		t.Fatalf("Overview(synthetic owner) error = %v", err)
	}
	other, err := first.Overview(ctx, otherAdultID)
	if err != nil || owner.AdultID == other.AdultID || owner.CompartmentID == other.CompartmentID {
		t.Fatalf("Overview(synthetic owner, other) = %+v / %+v, error %v; want distinct synthetic adult compartments", owner, other, err)
	}
	item, err := first.CreateItem(ctx, owner.AdultID, itemTitle, itemBodyV1, true)
	if err != nil {
		t.Fatalf("CreateItem(synthetic owner item) error = %v", err)
	}
	otherItem, err := first.CreateItem(ctx, other.AdultID, otherTitle, otherBody, true)
	if err != nil || otherItem.CompartmentID != other.CompartmentID || otherItem.CompartmentID == item.CompartmentID {
		t.Fatalf("CreateItem(other adult item) = %+v, error %v; want the other private compartment", otherItem, err)
	}
	device, err := first.RegisterDevice(ctx, owner.AdultID, "Synthetic owner device", true)
	if err != nil || device.CompartmentID != owner.CompartmentID {
		t.Fatalf("RegisterDevice(synthetic owner device) = %+v, error %v; want owner-compartment-bound device", device, err)
	}

	committed, err := first.SyncDeviceItem(ctx, owner.AdultID, device.ID, operationID, item.ID, item.Version,
		item.Title, itemBodyV2, true)
	if err != nil || committed.Replayed || committed.Item.ID != item.ID || committed.Item.CompartmentID != owner.CompartmentID ||
		committed.Item.Version != 2 || committed.Item.Body != itemBodyV2 || committed.Cursor != 2 {
		t.Fatalf("SyncDeviceItem(owner exact operation) = %+v, error %v; want one synthetic version-two commit", committed, err)
	}
	committedReceipt, err := first.ReadDeviceSyncOperation(ctx, owner.AdultID, device.ID, operationID)
	if err != nil || committedReceipt.OperationID != operationID || committedReceipt.DeviceID != device.ID ||
		committedReceipt.ItemID != item.ID || committedReceipt.BaseVersion != 1 || committedReceipt.ItemVersion != 2 ||
		committedReceipt.Cursor != committed.Cursor || committedReceipt.ContentSHA256 != committed.Item.ContentSHA256 || committedReceipt.CommittedAt.IsZero() {
		t.Fatalf("ReadDeviceSyncOperation(before revocation) = %+v, error %v; want exact redacted operation receipt", committedReceipt, err)
	}
	encodedReceipt, err := json.Marshal(committedReceipt)
	if err != nil || bytes.Contains(encodedReceipt, []byte(itemBodyV2)) || bytes.Contains(encodedReceipt, []byte(itemTitle)) {
		t.Fatalf("json.Marshal(redacted operation receipt) = %q, error %v; want metadata only without item title/body", encodedReceipt, err)
	}

	revoked, err := first.RevokeDevice(ctx, owner.AdultID, device.ID, true)
	if err != nil || revoked.ID != device.ID || revoked.State != "revoked" {
		t.Fatalf("RevokeDevice(committed operation owner) = %+v, error %v; want the operation device revoked", revoked, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before reopen) error = %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x4d}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after reopen) error = %v", err)
	}

	ownerAfterReopen, err := reopened.Overview(ctx, owner.AdultID)
	if err != nil {
		t.Fatalf("Overview(owner after reopen) error = %v", err)
	}
	otherAfterReopen, err := reopened.Overview(ctx, other.AdultID)
	if err != nil || ownerAfterReopen.CompartmentID != owner.CompartmentID || otherAfterReopen.CompartmentID != other.CompartmentID ||
		ownerAfterReopen.CompartmentID == otherAfterReopen.CompartmentID || len(ownerAfterReopen.Items) != 1 ||
		ownerAfterReopen.Items[0].ID != item.ID || ownerAfterReopen.Items[0].CompartmentID != owner.CompartmentID ||
		ownerAfterReopen.Items[0].Title != itemTitle || ownerAfterReopen.Items[0].Version != 2 ||
		ownerAfterReopen.Items[0].ContentSHA256 != committed.Item.ContentSHA256 || len(otherAfterReopen.Items) != 1 ||
		otherAfterReopen.Items[0].ID != otherItem.ID || otherAfterReopen.Items[0].CompartmentID != other.CompartmentID ||
		otherAfterReopen.Items[0].Title != otherTitle || otherAfterReopen.Items[0].Version != otherItem.Version ||
		otherAfterReopen.Items[0].ContentSHA256 != otherItem.ContentSHA256 {
		t.Fatalf("Overview(after reopen) = %+v / %+v, error %v; want preserved separate compartments and exact item state", ownerAfterReopen, otherAfterReopen, err)
	}
	ownerItemAfterReopen, err := reopened.ReadItem(ctx, owner.AdultID, owner.CompartmentID, item.ID)
	if err != nil || ownerItemAfterReopen.Version != 2 || ownerItemAfterReopen.Title != itemTitle ||
		ownerItemAfterReopen.Body != itemBodyV2 || ownerItemAfterReopen.ContentSHA256 != committed.Item.ContentSHA256 {
		t.Fatalf("ReadItem(owner after reopen) = %+v, error %v; want the exact committed synthetic version-two item", ownerItemAfterReopen, err)
	}
	otherItemAfterReopen, err := reopened.ReadItem(ctx, other.AdultID, other.CompartmentID, otherItem.ID)
	if err != nil || otherItemAfterReopen != otherItem {
		t.Fatalf("ReadItem(other adult after reopen) = %+v, error %v; want the unchanged separate-compartment item %+v", otherItemAfterReopen, err, otherItem)
	}
	var reopenedDevice *agentcontext.FamilySharingDevice
	for index := range ownerAfterReopen.Devices {
		if ownerAfterReopen.Devices[index].ID == device.ID {
			reopenedDevice = &ownerAfterReopen.Devices[index]
		}
	}
	if reopenedDevice == nil || reopenedDevice.State != "revoked" || reopenedDevice.Cursor != 0 || ownerAfterReopen.SyncCursor != committed.Cursor {
		t.Fatalf("device and sync cursors after reopen = %+v / (%d, %d); want revoked device cursor 0 and unchanged service cursor %d", reopenedDevice, device.Cursor, ownerAfterReopen.SyncCursor, committed.Cursor)
	}

	recoveredReceipt, err := reopened.ReadDeviceSyncOperation(ctx, owner.AdultID, device.ID, operationID)
	if err != nil || recoveredReceipt != committedReceipt {
		t.Fatalf("ReadDeviceSyncOperation(owner after revocation and reopen) = %+v, error %v; want the same redacted committed receipt %+v", recoveredReceipt, err, committedReceipt)
	}
	if _, err := reopened.ReadDeviceSyncOperation(ctx, other.AdultID, device.ID, operationID); !errors.Is(err, agentcontext.ErrFamilySharingNotFound) {
		t.Errorf("ReadDeviceSyncOperation(other adult) error = %v; want content-neutral not found", err)
	}

	replay, replayErr := reopened.SyncDeviceItem(ctx, owner.AdultID, device.ID, operationID, item.ID, 1, item.Title, itemBodyV2, true)
	if !errors.Is(replayErr, agentcontext.ErrFamilyDeviceRevoked) || replay.Item.ID != "" || replay.Cursor != 0 || replay.Replayed {
		t.Errorf("SyncDeviceItem(exact replay by revoked device after reopen) = %+v, error %v; want fail-closed revoked denial and no item result", replay, replayErr)
	}
	if _, err := reopened.ReadDeviceChanges(ctx, owner.AdultID, device.ID); !errors.Is(err, agentcontext.ErrFamilyDeviceRevoked) {
		t.Errorf("ReadDeviceChanges(revoked device after reopen) error = %v; want revoked-device denial", err)
	}
	ownerAfterDeniedReplay, err := reopened.Overview(ctx, owner.AdultID)
	if err != nil || ownerAfterDeniedReplay.Revision != ownerAfterReopen.Revision || ownerAfterDeniedReplay.SyncCursor != ownerAfterReopen.SyncCursor ||
		len(ownerAfterDeniedReplay.Items) != 1 || ownerAfterDeniedReplay.Items[0].Version != 2 ||
		ownerAfterDeniedReplay.Items[0].ContentSHA256 != committed.Item.ContentSHA256 {
		t.Errorf("Overview(after denied replay) = %+v, error %v; want unchanged revision, cursor, and committed item", ownerAfterDeniedReplay, err)
	}
	otherItemAfterDeniedReplay, err := reopened.ReadItem(ctx, other.AdultID, other.CompartmentID, otherItem.ID)
	if err != nil || otherItemAfterDeniedReplay != otherItem {
		t.Errorf("ReadItem(other adult compartment after denied replay) = %+v, error %v; want the unrelated private item unchanged", otherItemAfterDeniedReplay, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("store.Close(after assertions) error = %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after assertions) error = %v", err)
	}
}
