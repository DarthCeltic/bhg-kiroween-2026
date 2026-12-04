package context

import (
	"errors"
	"testing"
	"time"
)

func TestFamilyDeviceSyncOperationReadbackIsRedactedAndOwnerScoped(t *testing.T) {
	now := time.Date(2026, time.November, 4, 22, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	owner, err := store.Overview("adult-synth-sync-owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Overview("adult-synth-sync-other")
	if err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem(owner.AdultID, "SYNTHETIC_SYNC_BASE", "Synthetic sync base", true)
	if err != nil {
		t.Fatal(err)
	}
	device, err := store.RegisterDevice(owner.AdultID, "Synthetic sync workstation", true)
	if err != nil {
		t.Fatal(err)
	}
	otherDevice, err := store.RegisterDevice(other.AdultID, "Synthetic other workstation", true)
	if err != nil {
		t.Fatal(err)
	}
	const operationID = "fsyncop_00000000000000000000000000000061"
	result, err := store.SyncDeviceItem(owner.AdultID, device.ID, operationID, item.ID, item.Version,
		"SYNTHETIC_SYNC_UPDATED", "Synthetic sync result body", true)
	if err != nil || result.Item.Version != 2 || result.Replayed {
		t.Fatalf("SyncDeviceItem() = %#v, %v; want one synthetic v2 result", result, err)
	}

	receipt, err := store.ReadDeviceSyncOperation(owner.AdultID, device.ID, operationID)
	if err != nil || receipt.OperationID != operationID || receipt.DeviceID != device.ID || receipt.ItemID != item.ID ||
		receipt.BaseVersion != 1 || receipt.ItemVersion != 2 || receipt.Cursor != result.Cursor || receipt.ContentSHA256 != result.Item.ContentSHA256 || receipt.CommittedAt.IsZero() {
		t.Fatalf("ReadDeviceSyncOperation(owner) = %#v, %v; want redacted exact committed receipt", receipt, err)
	}
	if _, err := store.ReadDeviceSyncOperation(other.AdultID, device.ID, operationID); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Errorf("ReadDeviceSyncOperation(other adult) error = %v; want content-neutral not found", err)
	}
	if _, err := store.ReadDeviceSyncOperation(owner.AdultID, otherDevice.ID, operationID); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Errorf("ReadDeviceSyncOperation(wrong device) error = %v; want content-neutral not found", err)
	}
	if _, err := store.ReadDeviceSyncOperation(owner.AdultID, device.ID, "fsyncop_00000000000000000000000000000000"); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Errorf("ReadDeviceSyncOperation(unknown operation) error = %v; want not found", err)
	}

	if _, err := store.RevokeDevice(owner.AdultID, device.ID, true); err != nil {
		t.Fatalf("RevokeDevice() error = %v", err)
	}
	if recovered, err := store.ReadDeviceSyncOperation(owner.AdultID, device.ID, operationID); err != nil || recovered.Cursor != result.Cursor {
		t.Errorf("ReadDeviceSyncOperation after device revocation = %#v, %v; want owner-readable committed receipt", recovered, err)
	}
	if _, err := store.SyncDeviceItem(owner.AdultID, device.ID, "fsyncop_00000000000000000000000000000062", item.ID, 2,
		"SYNTHETIC_SYNC_DENIED", "No write after revocation", true); !errors.Is(err, ErrFamilyDeviceRevoked) {
		t.Errorf("SyncDeviceItem after device revocation error = %v; want sync denied", err)
	}
}

// This test models reload with an in-memory snapshot only. The confirmation
// flag represents a synthetic review decision, not proof of a real owner action.
func TestFamilyDeviceSyncReloadReadsExactReceiptAndRequiresSameOperationReview(t *testing.T) {
	now := time.Date(2026, time.November, 5, 22, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	const adultID = "adult-synth-sync-recovery"
	if _, err := store.Overview(adultID); err != nil {
		t.Fatalf("Overview(create synthetic owner compartment) error = %v", err)
	}
	item, err := store.CreateItem(adultID, "SYNTHETIC_RECOVERY_BASE", "Synthetic recovery base", true)
	if err != nil {
		t.Fatalf("CreateItem(synthetic recovery base) error = %v", err)
	}
	requester, err := store.RegisterDevice(adultID, "Synthetic recovery requester", true)
	if err != nil {
		t.Fatalf("RegisterDevice(requester) error = %v", err)
	}
	other, err := store.RegisterDevice(adultID, "Synthetic lagging device", true)
	if err != nil {
		t.Fatalf("RegisterDevice(lagging device) error = %v", err)
	}
	baseCheckpoint, err := store.Overview(adultID)
	if err != nil {
		t.Fatalf("Overview(before device sync) error = %v", err)
	}

	first, err := store.SyncDeviceItem(adultID, requester.ID, "fsyncop_00000000000000000000000000000071", item.ID, item.Version,
		"SYNTHETIC_RECOVERY_V2", "Synthetic first accepted sync", true)
	if err != nil || first.Item.Version != 2 || first.Cursor != baseCheckpoint.SyncCursor+1 {
		t.Fatalf("SyncDeviceItem(first cursor advance) = %#v, %v; want v2 at cursor %d", first, err, baseCheckpoint.SyncCursor+1)
	}
	firstBatch, err := store.ReadDeviceChanges(adultID, requester.ID)
	if err != nil || firstBatch.NextCursor != first.Cursor || len(firstBatch.Events) != int(first.Cursor) {
		t.Fatalf("ReadDeviceChanges(requester before first acknowledgement) = %#v, %v; want full exact batch through cursor %d", firstBatch, err, first.Cursor)
	}
	firstAck, err := store.AcknowledgeDeviceChanges(adultID, requester.ID, firstBatch.AfterCursor, firstBatch.NextCursor, firstBatch.BatchSHA256, true)
	if err != nil || firstAck.Device.Cursor != first.Cursor || firstAck.Receipt.BatchSHA256 != firstBatch.BatchSHA256 {
		t.Fatalf("AcknowledgeDeviceChanges(requester batch %d..%d) = %#v, %v; want exact batch receipt", firstBatch.AfterCursor, firstBatch.NextCursor, firstAck, err)
	}

	const uncertainOperationID = "fsyncop_00000000000000000000000000000072"
	const uncertainTitle = "SYNTHETIC_RECOVERY_V3"
	const uncertainBody = "Synthetic second sync whose response was lost"
	if _, err := store.SyncDeviceItem(adultID, requester.ID, uncertainOperationID, item.ID, first.Item.Version,
		uncertainTitle, uncertainBody, true); err != nil {
		t.Fatalf("SyncDeviceItem(uncertain delivery) error = %v; want committed operation before simulated response loss", err)
	}

	reloaded, err := NewFamilySharingStoreFromSnapshot(store.SnapshotState(), func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(after uncertain delivery) error = %v; want exact synthetic state reload", err)
	}
	receipt, err := reloaded.ReadDeviceSyncOperation(adultID, requester.ID, uncertainOperationID)
	if err != nil || receipt.OperationID != uncertainOperationID || receipt.DeviceID != requester.ID || receipt.ItemID != item.ID ||
		receipt.BaseVersion != first.Item.Version || receipt.ItemVersion != first.Item.Version+1 || receipt.Cursor != first.Cursor+1 || receipt.ContentSHA256 != familySharingDigest(uncertainTitle, uncertainBody) || receipt.CommittedAt.IsZero() {
		t.Fatalf("ReadDeviceSyncOperation(after reload) = %#v, %v; want exact redacted operation receipt and cursor checkpoint", receipt, err)
	}
	checkpoint, err := reloaded.Overview(adultID)
	if err != nil || checkpoint.SyncCursor != receipt.Cursor || len(checkpoint.Items) != 1 || checkpoint.Items[0].ID != item.ID ||
		checkpoint.Items[0].Version != receipt.ItemVersion || checkpoint.Items[0].ContentSHA256 != receipt.ContentSHA256 {
		t.Fatalf("Overview(after reload) = %#v, %v; want receipt-matching current item and service cursor", checkpoint, err)
	}
	var requesterCursor, otherCursor uint64
	var requesterFound, otherFound bool
	for _, device := range checkpoint.Devices {
		switch device.ID {
		case requester.ID:
			requesterCursor, requesterFound = device.Cursor, true
		case other.ID:
			otherCursor, otherFound = device.Cursor, true
		}
	}
	if !requesterFound || !otherFound || requesterCursor != first.Cursor || otherCursor != 0 || requesterCursor == otherCursor || checkpoint.SyncCursor != receipt.Cursor {
		t.Fatalf("Overview(device/service cursors after reload) = (%d, %d, %d); want requester=%d, lagging device=0, service=%d", requesterCursor, otherCursor, checkpoint.SyncCursor, first.Cursor, receipt.Cursor)
	}
	requesterBatch, err := reloaded.ReadDeviceChanges(adultID, requester.ID)
	if err != nil || requesterBatch.AfterCursor != requesterCursor || requesterBatch.NextCursor != checkpoint.SyncCursor || len(requesterBatch.Events) != 1 || requesterBatch.Events[0].Cursor != receipt.Cursor {
		t.Fatalf("ReadDeviceChanges(requester after reload) = %#v, %v; want exact event after its cursor through service cursor", requesterBatch, err)
	}
	otherBatch, err := reloaded.ReadDeviceChanges(adultID, other.ID)
	if err != nil || otherBatch.AfterCursor != otherCursor || otherBatch.NextCursor != checkpoint.SyncCursor || uint64(len(otherBatch.Events)) != checkpoint.SyncCursor {
		t.Fatalf("ReadDeviceChanges(lagging device after reload) = %#v, %v; want all retained events across divergent cursors", otherBatch, err)
	}

	if _, err := reloaded.SyncDeviceItem(adultID, requester.ID, uncertainOperationID, item.ID, first.Item.Version,
		uncertainTitle, uncertainBody, false); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("SyncDeviceItem(replay without explicit review) error = %v; want fail-closed confirmation denial", err)
	}
	if _, err := reloaded.SyncDeviceItem(adultID, requester.ID, uncertainOperationID, item.ID, first.Item.Version,
		uncertainTitle, "Changed wording must not reuse the uncertain operation", true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("SyncDeviceItem(replay with changed payload) error = %v; want exact operation conflict", err)
	}
	replay, err := reloaded.SyncDeviceItem(adultID, requester.ID, uncertainOperationID, item.ID, first.Item.Version,
		uncertainTitle, uncertainBody, true)
	if err != nil || !replay.Replayed || replay.Cursor != receipt.Cursor || replay.Item.ID != item.ID || replay.Item.CompartmentID != item.CompartmentID ||
		replay.Item.Version != receipt.ItemVersion || replay.Item.Title != uncertainTitle || replay.Item.Body != uncertainBody || replay.Item.ContentSHA256 != receipt.ContentSHA256 {
		t.Fatalf("SyncDeviceItem(explicitly reviewed same-operation replay) = %#v, %v; want the original committed receipt without a second write", replay, err)
	}
	readbackReceipt, err := reloaded.ReadDeviceSyncOperation(adultID, requester.ID, uncertainOperationID)
	if err != nil || readbackReceipt != receipt {
		t.Errorf("ReadDeviceSyncOperation(after explicit replay) = %#v, %v; want unchanged operation receipt %#v", readbackReceipt, err, receipt)
	}
	afterReplay, err := reloaded.Overview(adultID)
	if err != nil || afterReplay.SyncCursor != checkpoint.SyncCursor || len(afterReplay.Items) != 1 || afterReplay.Items[0].Version != receipt.ItemVersion || afterReplay.Items[0].ContentSHA256 != receipt.ContentSHA256 {
		t.Fatalf("Overview(after exact replay) = %#v, %v; want unchanged cursor and item version", afterReplay, err)
	}
}
