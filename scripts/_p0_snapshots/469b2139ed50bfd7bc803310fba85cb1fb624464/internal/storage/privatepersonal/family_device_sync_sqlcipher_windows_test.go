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

func TestSyntheticFamilyDeviceSyncReceiptConflictAndRevocationSurvivePinnedSQLCipherReopens(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-device-sync.sqlcipher")
	key := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	now := time.Date(2026, time.November, 5, 19, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	const adultID = "adult-synth-device-sqlcipher"
	const initialTitle = "SYNTHETIC_SQLCIPHER_DEVICE_ITEM"
	const initialBody = "Synthetic Passport version one; not a real personal record."
	const operationID = "fsyncop_00000000000000000000000000000051"
	const offlineOperationID = "fsyncop_00000000000000000000000000000052"
	const revokedOperationID = "fsyncop_00000000000000000000000000000053"
	const correctedBody = "Synthetic Passport version two from device A."

	store, connector := openFamilySharingSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, store)
	first, err := newFamilySharingRepository(store, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(first) error = %v", err)
	}
	owner, err := first.Overview(ctx, adultID)
	if err != nil {
		t.Fatalf("Overview(owner) error = %v", err)
	}
	item, err := first.CreateItem(ctx, owner.AdultID, initialTitle, initialBody, true)
	if err != nil {
		t.Fatalf("CreateItem(synthetic Passport item) error = %v", err)
	}
	deviceA, err := first.RegisterDevice(ctx, owner.AdultID, "Synthetic SQLCipher workstation A", true)
	if err != nil {
		t.Fatalf("RegisterDevice(A) error = %v", err)
	}
	deviceB, err := first.RegisterDevice(ctx, owner.AdultID, "Synthetic SQLCipher workstation B", true)
	if err != nil || deviceA.ID == deviceB.ID || deviceA.CompartmentID != owner.CompartmentID ||
		deviceB.CompartmentID != owner.CompartmentID || deviceA.CompartmentID != deviceB.CompartmentID {
		t.Fatalf("RegisterDevice(B) = %+v, error %v; want two distinct synthetic devices in the owner's compartment", deviceB, err)
	}
	for _, device := range []agentcontext.FamilySharingDevice{deviceA, deviceB} {
		batch, err := first.ReadDeviceChanges(ctx, owner.AdultID, device.ID)
		if err != nil || batch.AfterCursor != 0 || batch.NextCursor != 1 || len(batch.Events) != 1 ||
			batch.Events[0].Item.ID != item.ID || batch.Events[0].Item.Version != 1 {
			t.Fatalf("ReadDeviceChanges(%s, initial) = %+v, error %v; want the exact version-one event", device.ID, batch, err)
		}
		acked, err := first.AcknowledgeDeviceChanges(ctx, owner.AdultID, device.ID, batch.AfterCursor, batch.NextCursor, batch.BatchSHA256, true)
		if err != nil || acked.Device.Cursor != batch.NextCursor || acked.Receipt.BatchSHA256 != batch.BatchSHA256 {
			t.Fatalf("AcknowledgeDeviceChanges(%s, %d, %s) = %+v, error %v; want exact cursor-1 batch receipt", device.ID, batch.NextCursor, batch.BatchSHA256, acked, err)
		}
	}

	updated, err := first.SyncDeviceItem(ctx, owner.AdultID, deviceA.ID, operationID, item.ID, 1, item.Title, correctedBody, true)
	if err != nil || updated.Item.ID != item.ID || updated.Item.Version != 2 || updated.Item.Body != correctedBody ||
		updated.Cursor != 2 || updated.Replayed {
		t.Fatalf("SyncDeviceItem(A, exact operation) = %+v, error %v; want committed version 2 at cursor 2", updated, err)
	}
	initialReceipt, err := first.ReadDeviceSyncOperation(ctx, owner.AdultID, deviceA.ID, operationID)
	if err != nil || initialReceipt.OperationID != operationID || initialReceipt.DeviceID != deviceA.ID ||
		initialReceipt.ItemID != item.ID || initialReceipt.BaseVersion != 1 || initialReceipt.ItemVersion != 2 ||
		initialReceipt.Cursor != updated.Cursor || initialReceipt.ContentSHA256 != updated.Item.ContentSHA256 || initialReceipt.CommittedAt.IsZero() {
		t.Fatalf("ReadDeviceSyncOperation(before reopen) = %+v, error %v; want exact content-redacted commit receipt", initialReceipt, err)
	}

	stale, staleErr := first.SyncDeviceItem(ctx, owner.AdultID, deviceB.ID, offlineOperationID, item.ID, 1, item.Title, "Synthetic stale offline edit from device B", true)
	if !errors.Is(staleErr, agentcontext.ErrFamilyDeviceSyncConflict) || stale.Item.ID != "" {
		t.Fatalf("SyncDeviceItem(B, stale base) = %+v, error %v; want blocked conflict with no item result", stale, staleErr)
	}
	batchA, err := first.ReadDeviceChanges(ctx, owner.AdultID, deviceA.ID)
	if err != nil || batchA.AfterCursor != 1 || batchA.NextCursor != 2 || len(batchA.Events) != 1 ||
		batchA.Events[0].OperationID != operationID || batchA.Events[0].Item.ID != item.ID ||
		batchA.Events[0].Item.Version != 2 || batchA.Events[0].Item.ContentSHA256 != updated.Item.ContentSHA256 {
		t.Fatalf("ReadDeviceChanges(A, version-two event) = %+v, error %v; want exact event at cursor 2", batchA, err)
	}
	ackedA, err := first.AcknowledgeDeviceChanges(ctx, owner.AdultID, deviceA.ID, batchA.AfterCursor, batchA.NextCursor, batchA.BatchSHA256, true)
	if err != nil || ackedA.Device.Cursor != updated.Cursor || ackedA.Receipt.BatchSHA256 != batchA.BatchSHA256 || ackedA.Replayed {
		t.Fatalf("AcknowledgeDeviceChanges(A, %d, %s) = %+v, error %v; want exact cursor-2 batch receipt", batchA.NextCursor, batchA.BatchSHA256, ackedA, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close(before first reopen) error = %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("connector.Close(before first reopen) error = %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, reopenedStore)
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after first reopen) error = %v", err)
	}
	beforeAckReplay, err := reopened.Overview(ctx, owner.AdultID)
	if err != nil {
		t.Fatalf("Overview(before exact ack replay after reopen) error = %v", err)
	}
	ackReplay, err := reopened.AcknowledgeDeviceChanges(ctx, owner.AdultID, deviceA.ID, batchA.AfterCursor, batchA.NextCursor, batchA.BatchSHA256, true)
	if err != nil || !ackReplay.Replayed || ackReplay.Device.Cursor != batchA.NextCursor || ackReplay.Receipt != ackedA.Receipt {
		t.Fatalf("AcknowledgeDeviceChanges(A exact replay after reopen) = %+v, error %v; want persisted read-only receipt %+v", ackReplay, err, ackedA.Receipt)
	}
	afterAckReplay, err := reopened.Overview(ctx, owner.AdultID)
	if err != nil || afterAckReplay.Revision != beforeAckReplay.Revision {
		t.Fatalf("Overview(after exact ack replay) revision = %d, error %v; want unchanged revision %d", afterAckReplay.Revision, err, beforeAckReplay.Revision)
	}
	recoveredItem, err := reopened.ReadItem(ctx, owner.AdultID, owner.CompartmentID, item.ID)
	if err != nil || recoveredItem.ID != item.ID || recoveredItem.Version != 2 || recoveredItem.Body != correctedBody ||
		recoveredItem.ContentSHA256 != updated.Item.ContentSHA256 {
		t.Fatalf("ReadItem(after first reopen) = %+v, error %v; want exact committed Passport version 2", recoveredItem, err)
	}
	recoveredReceipt, err := reopened.ReadDeviceSyncOperation(ctx, owner.AdultID, deviceA.ID, operationID)
	if err != nil || recoveredReceipt.OperationID != initialReceipt.OperationID || recoveredReceipt.DeviceID != initialReceipt.DeviceID ||
		recoveredReceipt.ItemID != initialReceipt.ItemID || recoveredReceipt.BaseVersion != initialReceipt.BaseVersion ||
		recoveredReceipt.ItemVersion != initialReceipt.ItemVersion || recoveredReceipt.Cursor != initialReceipt.Cursor ||
		recoveredReceipt.ContentSHA256 != initialReceipt.ContentSHA256 || !recoveredReceipt.CommittedAt.Equal(initialReceipt.CommittedAt) {
		t.Fatalf("ReadDeviceSyncOperation(after first reopen) = %+v, error %v; want exact original operation receipt", recoveredReceipt, err)
	}
	replay, err := reopened.SyncDeviceItem(ctx, owner.AdultID, deviceA.ID, operationID, item.ID, 1, item.Title, correctedBody, true)
	if err != nil || !replay.Replayed || replay.Cursor != updated.Cursor || replay.Item.ID != updated.Item.ID ||
		replay.Item.CompartmentID != updated.Item.CompartmentID || replay.Item.Title != updated.Item.Title ||
		replay.Item.Body != updated.Item.Body || replay.Item.Version != updated.Item.Version ||
		replay.Item.ContentSHA256 != updated.Item.ContentSHA256 {
		t.Fatalf("SyncDeviceItem(A, exact replay after reopen) = %+v, error %v; want same result and cursor without a second write", replay, err)
	}
	staleAfterReopen, staleAfterReopenErr := reopened.SyncDeviceItem(ctx, owner.AdultID, deviceB.ID, offlineOperationID, item.ID, 1, item.Title, "Synthetic stale offline edit from device B", true)
	if !errors.Is(staleAfterReopenErr, agentcontext.ErrFamilyDeviceSyncConflict) || staleAfterReopen.Item.ID != "" {
		t.Fatalf("SyncDeviceItem(B, stale base after reopen) = %+v, error %v; want conflict to remain blocked", staleAfterReopen, staleAfterReopenErr)
	}
	if _, err := reopened.ReadDeviceSyncOperation(ctx, owner.AdultID, deviceB.ID, offlineOperationID); !errors.Is(err, agentcontext.ErrFamilySharingNotFound) {
		t.Fatalf("ReadDeviceSyncOperation(B stale attempt) error = %v; want no committed receipt", err)
	}
	devicesAfterReopen, err := reopened.Overview(ctx, owner.AdultID)
	if err != nil || len(devicesAfterReopen.Devices) != 2 {
		t.Fatalf("Overview(after first reopen) = %+v, error %v; want both device records", devicesAfterReopen, err)
	}
	var recoveredDeviceA, recoveredDeviceB *agentcontext.FamilySharingDevice
	for index := range devicesAfterReopen.Devices {
		switch devicesAfterReopen.Devices[index].ID {
		case deviceA.ID:
			recoveredDeviceA = &devicesAfterReopen.Devices[index]
		case deviceB.ID:
			recoveredDeviceB = &devicesAfterReopen.Devices[index]
		}
	}
	if recoveredDeviceA == nil || recoveredDeviceA.State != "active" || recoveredDeviceA.Cursor != updated.Cursor ||
		recoveredDeviceB == nil || recoveredDeviceB.State != "active" || recoveredDeviceB.Cursor != 1 {
		t.Fatalf("devices after first reopen = %+v; want A active at cursor 2 and offline B active at cursor 1", devicesAfterReopen.Devices)
	}
	batchB, err := reopened.ReadDeviceChanges(ctx, owner.AdultID, deviceB.ID)
	if err != nil || batchB.AfterCursor != 1 || batchB.NextCursor != updated.Cursor || len(batchB.Events) != 1 ||
		batchB.Events[0].OperationID != operationID || batchB.Events[0].Item.ID != item.ID ||
		batchB.Events[0].Item.Version != 2 || batchB.Events[0].Item.ContentSHA256 != updated.Item.ContentSHA256 {
		t.Fatalf("ReadDeviceChanges(B after reopen) = %+v, error %v; want exact recovered version-two event", batchB, err)
	}
	ackedB, err := reopened.AcknowledgeDeviceChanges(ctx, owner.AdultID, deviceB.ID, batchB.AfterCursor, batchB.NextCursor, batchB.BatchSHA256, true)
	if err != nil || ackedB.Device.Cursor != updated.Cursor || ackedB.Receipt.BatchSHA256 != batchB.BatchSHA256 {
		t.Fatalf("AcknowledgeDeviceChanges(B after reopen, %d, %s) = %+v, error %v; want exact reconciled cursor receipt", batchB.NextCursor, batchB.BatchSHA256, ackedB, err)
	}

	revoked, err := reopened.RevokeDevice(ctx, owner.AdultID, deviceB.ID, true)
	if err != nil || revoked.ID != deviceB.ID || revoked.State != "revoked" {
		t.Fatalf("RevokeDevice(B) = %+v, error %v; want persisted revocation", revoked, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("store.Close(before revocation reopen) error = %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("connector.Close(before revocation reopen) error = %v", err)
	}

	revocationKey := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
	finalStore, finalConnector := openFamilySharingSQLCipherStore(t, ctx, databasePath, revocationKey, true)
	clear(revocationKey)
	assertFamilySharingSQLCipherSyntheticStatus(t, ctx, finalStore)
	final, err := newFamilySharingRepository(finalStore, clock)
	if err != nil {
		t.Fatalf("newFamilySharingRepository(after revocation reopen) error = %v", err)
	}
	finalOwner, err := final.Overview(ctx, owner.AdultID)
	if err != nil || len(finalOwner.Devices) != 2 {
		t.Fatalf("Overview(after revocation reopen) = %+v, error %v; want both device records", finalOwner, err)
	}
	var finalDeviceA, finalDeviceB *agentcontext.FamilySharingDevice
	for index := range finalOwner.Devices {
		switch finalOwner.Devices[index].ID {
		case deviceA.ID:
			finalDeviceA = &finalOwner.Devices[index]
		case deviceB.ID:
			finalDeviceB = &finalOwner.Devices[index]
		}
	}
	if finalDeviceA == nil || finalDeviceA.State != "active" || finalDeviceA.Cursor != updated.Cursor ||
		finalDeviceB == nil || finalDeviceB.State != "revoked" || finalDeviceB.Cursor != updated.Cursor {
		t.Fatalf("devices after revocation reopen = %+v; want A active and B revoked at cursor %d", finalOwner.Devices, updated.Cursor)
	}
	finalItem, err := final.ReadItem(ctx, owner.AdultID, owner.CompartmentID, item.ID)
	if err != nil || finalItem.ID != item.ID || finalItem.Version != 2 || finalItem.Body != correctedBody ||
		finalItem.ContentSHA256 != updated.Item.ContentSHA256 {
		t.Fatalf("ReadItem(after revocation reopen) = %+v, error %v; want unchanged Passport version 2", finalItem, err)
	}
	if _, err := final.ReadDeviceChanges(ctx, owner.AdultID, deviceB.ID); !errors.Is(err, agentcontext.ErrFamilyDeviceRevoked) {
		t.Fatalf("ReadDeviceChanges(revoked B after reopen) error = %v; want revoked-device denial", err)
	}
	if _, err := final.SyncDeviceItem(ctx, owner.AdultID, deviceB.ID, revokedOperationID, item.ID, 2, item.Title, "Must not write after device revocation", true); !errors.Is(err, agentcontext.ErrFamilyDeviceRevoked) {
		t.Fatalf("SyncDeviceItem(revoked B after reopen) error = %v; want no new device write", err)
	}
	if _, err := final.AcknowledgeDeviceChanges(ctx, owner.AdultID, deviceB.ID, batchB.AfterCursor, batchB.NextCursor, batchB.BatchSHA256, true); !errors.Is(err, agentcontext.ErrFamilyDeviceRevoked) {
		t.Fatalf("AcknowledgeDeviceChanges(revoked B after reopen) error = %v; want no cursor write", err)
	}
	activeBatch, err := final.ReadDeviceChanges(ctx, owner.AdultID, deviceA.ID)
	if err != nil || activeBatch.AfterCursor != updated.Cursor || activeBatch.NextCursor != updated.Cursor || len(activeBatch.Events) != 0 {
		t.Fatalf("ReadDeviceChanges(active A after B revoke) = %+v, error %v; want active device read preserved at exact cursor", activeBatch, err)
	}
	activeReplay, err := final.SyncDeviceItem(ctx, owner.AdultID, deviceA.ID, operationID, item.ID, 1, item.Title, correctedBody, true)
	if err != nil || !activeReplay.Replayed || activeReplay.Cursor != updated.Cursor || activeReplay.Item.Version != 2 || activeReplay.Item.Body != correctedBody {
		t.Fatalf("SyncDeviceItem(active A replay after B revoke) = %+v, error %v; want same idempotent result and no second version", activeReplay, err)
	}
	finalItemAfterDeniedWrites, err := final.ReadItem(ctx, owner.AdultID, owner.CompartmentID, item.ID)
	if err != nil || finalItemAfterDeniedWrites.Version != 2 || finalItemAfterDeniedWrites.Body != correctedBody ||
		finalItemAfterDeniedWrites.ContentSHA256 != updated.Item.ContentSHA256 {
		t.Fatalf("ReadItem(after denied revoked-device operations) = %+v, error %v; want no changed Passport content", finalItemAfterDeniedWrites, err)
	}
	if err := finalStore.Close(); err != nil {
		t.Fatalf("store.Close(after revocation reopen) error = %v", err)
	}
	if err := finalConnector.Close(); err != nil {
		t.Fatalf("connector.Close(after revocation reopen) error = %v", err)
	}
}
