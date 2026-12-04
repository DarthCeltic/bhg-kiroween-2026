package context

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilyDeviceSyncBatchDigestCoversExactReviewedIdentity(t *testing.T) {
	const adultID = "adult-synth-ack-digest"
	store := NewFamilySharingStoreWithClock(func() time.Time { return time.Date(2026, time.November, 6, 13, 0, 0, 0, time.UTC) })
	item, err := store.CreateItem(adultID, "SYNTHETIC_ACK_DIGEST", "Digest binding fixture", true)
	if err != nil {
		t.Fatal(err)
	}
	device, err := store.RegisterDevice(adultID, "Synthetic digest device", true)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := store.ReadDeviceChanges(adultID, device.ID)
	if err != nil || len(batch.Events) != 1 {
		t.Fatalf("ReadDeviceChanges(digest fixture) = %#v, %v; want one exact event", batch, err)
	}
	base := familyDeviceSyncBatchDigest(adultID, batch.Device, batch.AfterCursor, batch.NextCursor, batch.Events)
	mutatedEvent := func(change func(*FamilyDeviceSyncEvent)) []FamilyDeviceSyncEvent {
		copyEvents := append([]FamilyDeviceSyncEvent(nil), batch.Events...)
		change(&copyEvents[0])
		return copyEvents
	}
	tests := []struct {
		name   string
		adult  string
		device FamilySharingDevice
		after  uint64
		next   uint64
		events []FamilyDeviceSyncEvent
	}{
		{name: "adult", adult: "adult-synth-other", device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor, events: batch.Events},
		{name: "device", adult: adultID, device: FamilySharingDevice{ID: "fdevice_00000000000000000000000000000002", CompartmentID: batch.Device.CompartmentID}, after: batch.AfterCursor, next: batch.NextCursor, events: batch.Events},
		{name: "compartment", adult: adultID, device: FamilySharingDevice{ID: batch.Device.ID, CompartmentID: "fcomp_00000000000000000000000000000002"}, after: batch.AfterCursor, next: batch.NextCursor, events: batch.Events},
		{name: "after cursor", adult: adultID, device: batch.Device, after: batch.AfterCursor + 1, next: batch.NextCursor, events: batch.Events},
		{name: "next cursor", adult: adultID, device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor + 1, events: batch.Events},
		{name: "event id", adult: adultID, device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor, events: mutatedEvent(func(event *FamilyDeviceSyncEvent) { event.EventID = "fdevsync_00000000000000000000000000000002" })},
		{name: "source device id", adult: adultID, device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor, events: mutatedEvent(func(event *FamilyDeviceSyncEvent) { event.DeviceID = "fdevice_00000000000000000000000000000002" })},
		{name: "operation id", adult: adultID, device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor, events: mutatedEvent(func(event *FamilyDeviceSyncEvent) { event.OperationID = "fsyncop_00000000000000000000000000000002" })},
		{name: "item id", adult: adultID, device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor, events: mutatedEvent(func(event *FamilyDeviceSyncEvent) { event.Item.ID = "fitem_00000000000000000000000000000002" })},
		{name: "item compartment", adult: adultID, device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor, events: mutatedEvent(func(event *FamilyDeviceSyncEvent) {
			event.Item.CompartmentID = "fcomp_00000000000000000000000000000002"
		})},
		{name: "item version", adult: adultID, device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor, events: mutatedEvent(func(event *FamilyDeviceSyncEvent) { event.Item.Version++ })},
		{name: "item content digest", adult: adultID, device: batch.Device, after: batch.AfterCursor, next: batch.NextCursor, events: mutatedEvent(func(event *FamilyDeviceSyncEvent) { event.Item.ContentSHA256 = strings.Repeat("0", 64) })},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.adult == "" {
				test.adult = adultID
			}
			digest := familyDeviceSyncBatchDigest(test.adult, test.device, test.after, test.next, test.events)
			if digest == base {
				t.Fatalf("familyDeviceSyncBatchDigest(%s) = %s; want identity change to alter %s", test.name, digest, base)
			}
		})
	}
	if batch.Events[0].Item.ID != item.ID {
		t.Fatalf("batch item ID = %q; want exact source item %q", batch.Events[0].Item.ID, item.ID)
	}
}

func TestFamilyDeviceSyncAckBindsExactBatchAndKeepsDeviceCursorsIndependent(t *testing.T) {
	now := time.Date(2026, time.November, 6, 14, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	owner, err := store.Overview("adult-synth-ack-owner")
	if err != nil {
		t.Fatal(err)
	}
	otherAdult, err := store.Overview("adult-synth-ack-other")
	if err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem(owner.AdultID, "SYNTHETIC_ACK_ITEM", "Synthetic item for exact cursor acknowledgement", true)
	if err != nil {
		t.Fatal(err)
	}
	deviceA, err := store.RegisterDevice(owner.AdultID, "Synthetic cursor device A", true)
	if err != nil {
		t.Fatal(err)
	}
	deviceB, err := store.RegisterDevice(owner.AdultID, "Synthetic cursor device B", true)
	if err != nil {
		t.Fatal(err)
	}
	otherDevice, err := store.RegisterDevice(otherAdult.AdultID, "Synthetic other adult device", true)
	if err != nil {
		t.Fatal(err)
	}

	batchA, err := store.ReadDeviceChanges(owner.AdultID, deviceA.ID)
	if err != nil {
		t.Fatalf("ReadDeviceChanges(A) error = %v", err)
	}
	batchB, err := store.ReadDeviceChanges(owner.AdultID, deviceB.ID)
	if err != nil {
		t.Fatalf("ReadDeviceChanges(B) error = %v", err)
	}
	if batchA.BatchSHA256 == batchB.BatchSHA256 || batchA.Events[0].EventID == "" || batchA.Events[0].EventID != batchB.Events[0].EventID {
		t.Fatalf("ReadDeviceChanges(A/B) digests/event IDs = %q/%q, %q/%q; want device-bound batch digests and same adult event ID",
			batchA.BatchSHA256, batchB.BatchSHA256, batchA.Events[0].EventID, batchB.Events[0].EventID)
	}
	if _, err := store.AcknowledgeDeviceChanges(otherAdult.AdultID, deviceA.ID, batchA.AfterCursor, batchA.NextCursor, batchA.BatchSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("AcknowledgeDeviceChanges(other adult, A) error = %v; want compartment denial", err)
	}
	if _, err := store.AcknowledgeDeviceChanges(owner.AdultID, otherDevice.ID, batchA.AfterCursor, batchA.NextCursor, batchA.BatchSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("AcknowledgeDeviceChanges(owner, other adult device) error = %v; want device-owner denial", err)
	}

	ack, err := store.AcknowledgeDeviceChanges(owner.AdultID, deviceA.ID, batchA.AfterCursor, batchA.NextCursor, batchA.BatchSHA256, true)
	if err != nil || ack.Replayed || ack.Device.Cursor != batchA.NextCursor || ack.Receipt.AdultID != owner.AdultID ||
		ack.Receipt.DeviceID != deviceA.ID || ack.Receipt.CompartmentID != item.CompartmentID ||
		ack.Receipt.AfterCursor != batchA.AfterCursor || ack.Receipt.NextCursor != batchA.NextCursor ||
		ack.Receipt.BatchSHA256 != batchA.BatchSHA256 || ack.Receipt.NoOp {
		t.Fatalf("AcknowledgeDeviceChanges(A exact batch) = %#v, %v; want first metadata receipt for exactly A's reviewed batch", ack, err)
	}
	beforeReplayRevision := store.SnapshotState().Revision
	replay, err := store.AcknowledgeDeviceChanges(owner.AdultID, deviceA.ID, batchA.AfterCursor, batchA.NextCursor, batchA.BatchSHA256, true)
	if err != nil || !replay.Replayed || replay.Device.Cursor != batchA.NextCursor || replay.Receipt != ack.Receipt || store.SnapshotState().Revision != beforeReplayRevision {
		t.Fatalf("AcknowledgeDeviceChanges(A exact retry) = %#v, %v; want same read-only receipt and unchanged revision %d", replay, err, beforeReplayRevision)
	}
	afterA, err := store.ReadDeviceChanges(owner.AdultID, deviceA.ID)
	if err != nil || afterA.AfterCursor != 1 || afterA.NextCursor != 1 || len(afterA.Events) != 0 || afterA.BatchSHA256 == batchA.BatchSHA256 {
		t.Fatalf("ReadDeviceChanges(A after ack) = %#v, %v; want A at cursor 1 with a new empty-batch digest", afterA, err)
	}
	afterB, err := store.ReadDeviceChanges(owner.AdultID, deviceB.ID)
	if err != nil || afterB.AfterCursor != 0 || afterB.NextCursor != 1 || len(afterB.Events) != 1 || afterB.Events[0].Item.ID != item.ID {
		t.Fatalf("ReadDeviceChanges(B after A ack) = %#v, %v; want B's independent cursor still at zero", afterB, err)
	}
	if _, err := store.AcknowledgeDeviceChanges(owner.AdultID, deviceB.ID, batchA.AfterCursor, batchA.NextCursor, batchA.BatchSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("AcknowledgeDeviceChanges(B with A's digest) error = %v; want device-bound conflict", err)
	}

	secondItem, err := store.CreateItem(owner.AdultID, "SYNTHETIC_ACK_ITEM_V2", "A new event after A's prior receipt", true)
	if err != nil {
		t.Fatal(err)
	}
	batchA2, err := store.ReadDeviceChanges(owner.AdultID, deviceA.ID)
	if err != nil || batchA2.AfterCursor != 1 || batchA2.NextCursor != 2 || len(batchA2.Events) != 1 || batchA2.Events[0].Item.ID != secondItem.ID {
		t.Fatalf("ReadDeviceChanges(A next batch) = %#v, %v; want next exact event", batchA2, err)
	}
	ackA2, err := store.AcknowledgeDeviceChanges(owner.AdultID, deviceA.ID, batchA2.AfterCursor, batchA2.NextCursor, batchA2.BatchSHA256, true)
	if err != nil || ackA2.Device.Cursor != 2 {
		t.Fatalf("AcknowledgeDeviceChanges(A next batch) = %#v, %v; want cursor 2", ackA2, err)
	}
	if _, err := store.AcknowledgeDeviceChanges(owner.AdultID, deviceA.ID, batchA.AfterCursor, batchA.NextCursor, batchA.BatchSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("AcknowledgeDeviceChanges(A stale prior batch repeat) error = %v; want stale repeat conflict", err)
	}
	if _, err := store.RevokeDevice(owner.AdultID, deviceA.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcknowledgeDeviceChanges(owner.AdultID, deviceA.ID, batchA2.AfterCursor, batchA2.NextCursor, batchA2.BatchSHA256, true); !errors.Is(err, ErrFamilyDeviceRevoked) {
		t.Errorf("AcknowledgeDeviceChanges(A after revoke) error = %v; want revoked-device denial", err)
	}
}

func TestFamilyDeviceSyncAckRejectsChangedBatchDigestAndCursorScope(t *testing.T) {
	now := time.Date(2026, time.November, 6, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	const adultID = "adult-synth-ack-stale"
	if _, err := store.CreateItem(adultID, "SYNTHETIC_ACK_STALE_ONE", "First exact batch event", true); err != nil {
		t.Fatal(err)
	}
	device, err := store.RegisterDevice(adultID, "Synthetic stale-batch device", true)
	if err != nil {
		t.Fatal(err)
	}
	previewed, err := store.ReadDeviceChanges(adultID, device.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateItem(adultID, "SYNTHETIC_ACK_STALE_TWO", "Added after the batch was reviewed", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcknowledgeDeviceChanges(adultID, device.ID, previewed.AfterCursor, previewed.NextCursor, previewed.BatchSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("AcknowledgeDeviceChanges(stale preview after added event) error = %v; want conflict", err)
	}
	current, err := store.ReadDeviceChanges(adultID, device.ID)
	if err != nil || current.AfterCursor != 0 || current.NextCursor != 2 || len(current.Events) != 2 || current.Events[1].Cursor != 2 {
		t.Fatalf("ReadDeviceChanges(after stale ack) = %#v, %v; want both events still pending", current, err)
	}
	if _, err := store.AcknowledgeDeviceChanges(adultID, device.ID, current.AfterCursor, current.NextCursor, strings.Repeat("0", 64), true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("AcknowledgeDeviceChanges(wrong digest) error = %v; want conflict", err)
	}
	if _, err := store.AcknowledgeDeviceChanges(adultID, device.ID, current.AfterCursor, current.NextCursor-1, current.BatchSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("AcknowledgeDeviceChanges(cursor jump/partial range) error = %v; want conflict", err)
	}
	if _, err := store.AcknowledgeDeviceChanges(adultID, device.ID, current.AfterCursor+1, current.NextCursor, current.BatchSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("AcknowledgeDeviceChanges(stale after_cursor) error = %v; want conflict", err)
	}
	if _, err := store.AcknowledgeDeviceChanges(adultID, device.ID, current.AfterCursor, current.NextCursor, "not-a-digest", true); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("AcknowledgeDeviceChanges(malformed digest) error = %v; want invalid input", err)
	}
	checkpoint, err := store.Overview(adultID)
	if err != nil || checkpoint.Devices[0].Cursor != 0 || checkpoint.SyncCursor != 2 {
		t.Fatalf("Overview(after denied stale acknowledgements) = %#v, %v; want cursor unchanged at zero with both service events retained", checkpoint, err)
	}
}

func TestFamilyDeviceSyncAckNoOpReceiptReplaySurvivesLaterEvent(t *testing.T) {
	now := time.Date(2026, time.November, 6, 16, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	const adultID = "adult-synth-ack-noop"
	device, err := store.RegisterDevice(adultID, "Synthetic no-op device", true)
	if err != nil {
		t.Fatal(err)
	}
	staleDevice, err := store.RegisterDevice(adultID, "Synthetic stale no-op device", true)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := store.ReadDeviceChanges(adultID, device.ID)
	if err != nil || empty.AfterCursor != 0 || empty.NextCursor != 0 || len(empty.Events) != 0 || !validFamilyDigest(empty.BatchSHA256) {
		t.Fatalf("ReadDeviceChanges(empty) = %#v, %v; want an exact empty batch", empty, err)
	}
	staleEmpty, err := store.ReadDeviceChanges(adultID, staleDevice.ID)
	if err != nil || staleEmpty.AfterCursor != 0 || staleEmpty.NextCursor != 0 || len(staleEmpty.Events) != 0 {
		t.Fatalf("ReadDeviceChanges(stale device empty) = %#v, %v; want an exact empty batch", staleEmpty, err)
	}
	ack, err := store.AcknowledgeDeviceChanges(adultID, device.ID, empty.AfterCursor, empty.NextCursor, empty.BatchSHA256, true)
	if err != nil || ack.Replayed || !ack.Receipt.NoOp || ack.Device.Cursor != 0 {
		t.Fatalf("AcknowledgeDeviceChanges(empty batch) = %#v, %v; want persisted no-op receipt without cursor movement", ack, err)
	}
	snapshot := store.SnapshotState()
	reloaded, err := NewFamilySharingStoreFromSnapshot(snapshot, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(after empty ack) error = %v", err)
	}
	replay, err := reloaded.AcknowledgeDeviceChanges(adultID, device.ID, empty.AfterCursor, empty.NextCursor, empty.BatchSHA256, true)
	if err != nil || !replay.Replayed || !replay.Receipt.NoOp || replay.Receipt != ack.Receipt || replay.Device.Cursor != 0 {
		t.Fatalf("AcknowledgeDeviceChanges(empty exact replay after reload) = %#v, %v; want same read-only no-op receipt", replay, err)
	}
	if _, err := reloaded.CreateItem(adultID, "SYNTHETIC_AFTER_NOOP", "A new event follows the prior empty receipt", true); err != nil {
		t.Fatal(err)
	}
	postEvent, err := NewFamilySharingStoreFromSnapshot(reloaded.SnapshotState(), func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(after event following no-op receipt) error = %v", err)
	}
	beforeReplayRevision := postEvent.SnapshotState().Revision
	laterReplay, err := postEvent.AcknowledgeDeviceChanges(adultID, device.ID, empty.AfterCursor, empty.NextCursor, empty.BatchSHA256, true)
	if err != nil || !laterReplay.Replayed || laterReplay.Receipt != ack.Receipt || laterReplay.Device.Cursor != 0 || postEvent.SnapshotState().Revision != beforeReplayRevision {
		t.Fatalf("AcknowledgeDeviceChanges(prior empty receipt after later event) = %#v, %v; want historical read-only receipt with no cursor/revision change", laterReplay, err)
	}
	if _, err := postEvent.AcknowledgeDeviceChanges(adultID, staleDevice.ID, staleEmpty.AfterCursor, staleEmpty.NextCursor, staleEmpty.BatchSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("AcknowledgeDeviceChanges(first stale empty ack after new event) error = %v; want conflict", err)
	}
	current, err := postEvent.ReadDeviceChanges(adultID, staleDevice.ID)
	if err != nil || current.NextCursor != 1 || len(current.Events) != 1 || current.AfterCursor != 0 {
		t.Fatalf("ReadDeviceChanges(after stale empty ack) = %#v, %v; want new event still pending", current, err)
	}
}

func TestFamilyDeviceSyncAckSnapshotRejectsCorruptBindingsAndMigratesV1EventIDs(t *testing.T) {
	now := time.Date(2026, time.November, 6, 17, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	const adultID = "adult-synth-ack-snapshot"
	item, err := store.CreateItem(adultID, "SYNTHETIC_ACK_SNAPSHOT", "Synthetic state used for binding validation", true)
	if err != nil {
		t.Fatal(err)
	}
	device, err := store.RegisterDevice(adultID, "Synthetic snapshot device", true)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := store.ReadDeviceChanges(adultID, device.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcknowledgeDeviceChanges(adultID, device.ID, batch.AfterCursor, batch.NextCursor, batch.BatchSHA256, true); err != nil {
		t.Fatal(err)
	}
	corruptReceipt := store.SnapshotState()
	corruptReceipt.DeviceAckReceipts[0].BatchSHA256 = strings.Repeat("0", 64)
	if _, err := NewFamilySharingStoreFromSnapshot(corruptReceipt, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("NewFamilySharingStoreFromSnapshot(corrupt ack digest) error = %v; want invalid snapshot", err)
	}
	corruptEvent := store.SnapshotState()
	corruptEvent.DeviceEvents[0].EventID = "fdevsync_00000000000000000000000000000000"
	if _, err := NewFamilySharingStoreFromSnapshot(corruptEvent, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("NewFamilySharingStoreFromSnapshot(corrupt event ID) error = %v; want invalid snapshot", err)
	}

	legacy := store.SnapshotState()
	legacy.DeviceSyncVersion = familyDeviceSyncPreviousStateVersion
	legacy.DeviceAckReceipts = nil
	for index := range legacy.DeviceEvents {
		legacy.DeviceEvents[index].EventID = ""
	}
	legacyStore, err := NewFamilySharingStoreFromSnapshot(legacy, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(v1 device sync state) error = %v; want deterministic event ID upgrade", err)
	}
	upgraded := legacyStore.SnapshotState()
	if upgraded.DeviceSyncVersion != FamilyDeviceSyncStateVersion || upgraded.DeviceEvents[0].EventID != familyDeviceSyncEventID(adultID, 1) ||
		len(upgraded.DeviceAckReceipts) != 0 || upgraded.DeviceEvents[0].Item.ID != item.ID {
		t.Fatalf("SnapshotState(after v1 upgrade) = %#v; want v2 event ID without invented ack receipt", upgraded)
	}
}
