package context

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilyItemForgetPreservesSiblingEventAndOlderSnapshotReadability(t *testing.T) {
	now := time.Date(2026, time.November, 7, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	const ownerID = "adult-synth-item-forget-owner"
	const recipientID = "adult-synth-item-forget-recipient"
	const pendingID = "adult-synth-item-forget-pending"
	owner, err := store.Overview(ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Overview(recipientID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Overview(pendingID); err != nil {
		t.Fatal(err)
	}
	source := []byte("Synthetic source: target private quote; sibling surviving quote.")
	targetQuote := []byte("target private quote")
	siblingQuote := []byte("sibling surviving quote")
	create := func(title, body string, quote []byte) FamilySharingItem {
		t.Helper()
		start := bytes.Index(source, quote)
		if start < 0 {
			t.Fatal("synthetic quote absent")
		}
		item, err := store.CreateSourceLinkedItem(ownerID, title, body, FamilySharingSyntheticSourceInput{
			SourceID: "synth-item-forget-source", SourceRef: "synth-item-forget-ref", SourceBytes: source,
			StartByte: start, EndByte: start + len(quote),
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	target := create("TARGET_SECRET_TITLE", "TARGET_SECRET_BODY", targetQuote)
	sibling := create("Sibling title", "Sibling body", siblingQuote)
	before := store.SnapshotState()
	if len(before.DeviceEvents) != 2 {
		t.Fatalf("initial event count = %d", len(before.DeviceEvents))
	}
	legacy := before
	legacy.DeviceSyncVersion = familyDeviceSyncAckStateVersion
	if restored, err := NewFamilySharingStoreFromSnapshot(legacy, func() time.Time { return now }); err != nil || restored == nil {
		t.Fatalf("older v2 device snapshot restore = %v", err)
	}
	siblingEvent := before.DeviceEvents[1]
	invitation, err := store.CreateInvitation(ownerID, recipientID, target.ID, target.Version, target.ContentSHA256, "Synthetic share", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.AcceptInvitation(recipientID, invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := store.CreateInvitation(ownerID, pendingID, target.ID, target.Version, target.ContentSHA256, "Synthetic pending", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewItemForget(ownerID, owner.CompartmentID, target.ID)
	if err != nil || len(preview.ActiveGrantIDs) != 1 || preview.ActiveGrantIDs[0] != grant.ID ||
		len(preview.PendingInvitationIDs) != 1 || preview.PendingInvitationIDs[0] != pending.ID {
		t.Fatalf("exact preview = %+v, %v", preview, err)
	}
	if _, err := store.PreviewItemForget(recipientID, owner.CompartmentID, target.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("other adult preview = %v; want denial", err)
	}
	if _, err := store.ForgetItem(preview, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("forget while shared = %v; want conflict", err)
	}
	if _, err := store.RevokeGrant(ownerID, grant.ID, true); err != nil {
		t.Fatal(err)
	}
	copyReceipt, created, err := store.AcknowledgeRecipientPanelCopyClear(recipientID, grant.ID, owner.CompartmentID, target.ID, target.ContentSHA256, true)
	if err != nil || !created || copyReceipt.GrantID != grant.ID {
		t.Fatalf("recipient copy disposition before forget = %+v, created=%t, %v", copyReceipt, created, err)
	}
	if _, err := store.CancelInvitation(ownerID, pending.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ForgetItem(preview, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("stale preview = %v; want conflict", err)
	}
	preview, err = store.PreviewItemForget(ownerID, owner.CompartmentID, target.ID)
	if err != nil || len(preview.ActiveGrantIDs) != 0 || len(preview.PendingInvitationIDs) != 0 ||
		len(preview.CopyDispositionGrantIDs) != 1 || preview.CopyDispositionGrantIDs[0] != grant.ID {
		t.Fatalf("closed share preview = %+v, %v", preview, err)
	}
	result, err := store.ForgetItem(preview, true)
	if err != nil || result.ItemID != target.ID || len(result.ClosedGrantIDs) != 1 || result.ClosedGrantIDs[0] != grant.ID {
		t.Fatalf("forget result = %+v, %v", result, err)
	}
	snapshot := store.SnapshotState()
	payload, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{target.Title, target.Body, string(targetQuote)} {
		if strings.Contains(string(payload), secret) {
			t.Fatalf("forgotten item wording persists in active snapshot: %q", secret)
		}
	}
	if len(snapshot.DeviceEvents) != 2 || snapshot.DeviceEvents[0].ForgottenItemID != target.ID ||
		snapshot.DeviceEvents[0].Item != (FamilySharingItem{}) ||
		snapshot.DeviceEvents[1].EventID != siblingEvent.EventID || snapshot.DeviceEvents[1].Cursor != siblingEvent.Cursor ||
		!sameFamilySharingItem(snapshot.DeviceEvents[1].Item, siblingEvent.Item) || len(snapshot.CopyDispositions) != 0 {
		t.Fatalf("event history changed outside the target tombstone: %+v", snapshot.DeviceEvents)
	}
	reopened, err := NewFamilySharingStoreFromSnapshot(snapshot, func() time.Time { return now })
	if err != nil {
		t.Fatalf("reopen forgotten state: %v", err)
	}
	if _, err := reopened.ReadItem(ownerID, owner.CompartmentID, target.ID); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Fatalf("owner target read after reopen = %v; want absent", err)
	}
	if _, err := reopened.ReadGrantedItem(recipientID, grant.ID, target.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient target read after reopen = %v; want denial", err)
	}
	if got, err := reopened.ReadItem(ownerID, owner.CompartmentID, sibling.ID); err != nil ||
		got.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation || got.Body != sibling.Body {
		t.Fatalf("sibling exact citation after reopen = %+v, %v", got, err)
	}
	recoveredDevice, err := reopened.RegisterDevice(ownerID, "Synthetic after-forget device", true)
	if err != nil {
		t.Fatalf("register later synthetic device: %v", err)
	}
	batch, err := reopened.ReadDeviceChanges(ownerID, recoveredDevice.ID)
	if err != nil || len(batch.Events) != 2 || batch.Events[0].ForgottenItemID != target.ID ||
		batch.Events[0].Item != (FamilySharingItem{}) || batch.Events[1].Item.ID != sibling.ID {
		t.Fatalf("later device tombstone and sibling batch = %+v, %v", batch, err)
	}
	reopened.deviceEvents[0].EventID = "fdevsync_" + strings.Repeat("e", 32)
	if _, err := reopened.ReadDeviceChanges(ownerID, recoveredDevice.ID); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Fatalf("unknown tombstone event ID read = %v; want conflict", err)
	}
	reopened.deviceEvents[0].EventID = batch.Events[0].EventID
	reopened.deviceEvents[0].Item.Body = "injected body"
	if _, err := reopened.ReadDeviceChanges(ownerID, recoveredDevice.ID); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Fatalf("unredacted tombstone read = %v; want conflict", err)
	}
	reopened.deviceEvents[0].Item.Body = ""
	if _, err := reopened.AcknowledgeDeviceChanges(ownerID, recoveredDevice.ID, batch.AfterCursor, batch.NextCursor,
		strings.Repeat("0", 64), true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Fatalf("mismatched batch digest = %v; want conflict", err)
	}
	if acknowledged, err := reopened.AcknowledgeDeviceChanges(ownerID, recoveredDevice.ID, batch.AfterCursor,
		batch.NextCursor, batch.BatchSHA256, true); err != nil || acknowledged.Device.Cursor != batch.NextCursor {
		t.Fatalf("acknowledge tombstone and sibling batch = %+v, %v", acknowledged, err)
	}
	recoveredSnapshot := reopened.SnapshotState()
	recoveredAgain, err := NewFamilySharingStoreFromSnapshot(recoveredSnapshot, func() time.Time { return now })
	if err != nil {
		t.Fatalf("restore acknowledged tombstone batch: %v", err)
	}
	if receipt, err := recoveredAgain.ReadDeviceAckReceipt(ownerID, recoveredDevice.ID, owner.CompartmentID,
		batch.AfterCursor, batch.NextCursor, batch.BatchSHA256); err != nil || !receipt.Replayed {
		t.Fatalf("exact tombstone receipt after restore = %+v, %v", receipt, err)
	}
	const unrelatedID = "adult-synth-item-forget-unrelated"
	if _, err := reopened.Overview(unrelatedID); err != nil {
		t.Fatal(err)
	}
	unrelatedDevice, err := reopened.RegisterDevice(unrelatedID, "Synthetic unrelated device", true)
	if err != nil {
		t.Fatalf("unrelated adult device registration: %v", err)
	}
	if batch, err := reopened.ReadDeviceChanges(unrelatedID, unrelatedDevice.ID); err != nil || len(batch.Events) != 0 {
		t.Fatalf("unrelated adult device batch = %+v, %v", batch, err)
	}
	deviceStore := NewFamilySharingStoreWithClock(func() time.Time { return now })
	deviceOwner, err := deviceStore.Overview("adult-synth-item-forget-device-owner")
	if err != nil {
		t.Fatal(err)
	}
	deviceItem, err := deviceStore.CreateItem(deviceOwner.AdultID, "Device item", "Synthetic private body", true)
	if err != nil {
		t.Fatal(err)
	}
	device, err := deviceStore.RegisterDevice(deviceOwner.AdultID, "Synthetic retained device", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deviceStore.PreviewItemForget(deviceOwner.AdultID, deviceOwner.CompartmentID, deviceItem.ID); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("forget with active device history = %v; want conflict", err)
	}
	if _, err := deviceStore.RevokeDevice(deviceOwner.AdultID, device.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := deviceStore.PreviewItemForget(deviceOwner.AdultID, deviceOwner.CompartmentID, deviceItem.ID); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("forget with retained revoked device history = %v; want conflict", err)
	}
	tampered := snapshot
	tampered.DeviceEvents = append([]FamilyDeviceSyncEvent(nil), snapshot.DeviceEvents...)
	tampered.DeviceEvents[0].Item.Body = "injected"
	if _, err := NewFamilySharingStoreFromSnapshot(tampered, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("tombstone with retained text = %v; want rejection", err)
	}
	oldFormat := snapshot
	oldFormat.DeviceSyncVersion = familyDeviceSyncAckStateVersion
	if _, err := NewFamilySharingStoreFromSnapshot(oldFormat, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("tombstone in old device format = %v; want rejection", err)
	}
}
