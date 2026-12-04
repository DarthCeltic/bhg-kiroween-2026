package context

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilyDeviceSyncPreservesCitedItemAndBindsBatchAcrossRestore(t *testing.T) {
	now := time.Date(2026, time.November, 7, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	store := NewFamilySharingStoreWithClock(clock)
	for _, adultID := range []string{"adult-synth-cited-owner", "adult-synth-cited-recipient"} {
		if _, err := store.Overview(adultID); err != nil {
			t.Fatal(err)
		}
	}
	deviceA, err := store.RegisterDevice("adult-synth-cited-owner", "Synthetic device A", true)
	if err != nil {
		t.Fatal(err)
	}
	deviceB, err := store.RegisterDevice("adult-synth-cited-owner", "Synthetic device B", true)
	if err != nil {
		t.Fatal(err)
	}
	sourceBytes := []byte("Synthetic source has a café passage for the cited note.")
	start := strings.Index(string(sourceBytes), "café passage")
	item, err := store.CreateSourceLinkedItem("adult-synth-cited-owner", "Synthetic cited note", "Initial synthetic interpretation",
		FamilySharingSyntheticSourceInput{
			SourceID: "synth-device-source-001", SourceRef: "synth-device-ref-001", SourceBytes: sourceBytes,
			StartByte: start, EndByte: start + len("café passage"),
		}, true)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := store.CreateInvitation("adult-synth-cited-owner", "adult-synth-cited-recipient", item.ID, item.Version,
		item.ContentSHA256, "Review one cited synthetic note", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.AcceptInvitation("adult-synth-cited-recipient", invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	const operationID = "fsyncop_11111111111111111111111111111111"
	updated, err := store.SyncDeviceItem("adult-synth-cited-owner", deviceA.ID, operationID, item.ID, item.Version,
		item.Title, "Corrected synthetic interpretation", true)
	if err != nil || updated.Item.Version != item.Version+1 || updated.Item.Body == item.Body ||
		updated.Item.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("content-only device revision = %+v, %v; want next version with exact citation preserved", updated, err)
	}
	if denied, err := store.ReadGrantedItem("adult-synth-cited-recipient", grant.ID, item.ID); !errors.Is(err, ErrFamilySharingConflict) || denied.SourceID != "" {
		t.Fatalf("old recipient grant after revised version = %+v, %v; want content-free conflict", denied, err)
	}
	batch, err := store.ReadDeviceChanges("adult-synth-cited-owner", deviceB.ID)
	if err != nil || len(batch.Events) != 2 || batch.Events[1].Item.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("second-device batch = %+v, %v; want both source-bound item versions", batch, err)
	}
	changedEvents := append([]FamilyDeviceSyncEvent(nil), batch.Events...)
	changedEvents[1].Item.CitationSHA256 = strings.Repeat("0", 64)
	if changed := familyDeviceSyncBatchDigest("adult-synth-cited-owner", batch.Device, batch.AfterCursor, batch.NextCursor, changedEvents); changed == batch.BatchSHA256 {
		t.Fatal("changing the cited item digest left the reviewed batch identity unchanged")
	}

	restored, err := NewFamilySharingStoreFromSnapshot(store.SnapshotState(), clock)
	if err != nil {
		t.Fatalf("restore cited device state: %v", err)
	}
	ownerRead, err := restored.ReadItem("adult-synth-cited-owner", item.CompartmentID, item.ID)
	if err != nil || ownerRead.Body != updated.Item.Body || ownerRead.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("owner item after restore = %+v, %v; want exact correction and retained citation", ownerRead, err)
	}
	if denied, err := restored.ReadGrantedItem("adult-synth-cited-recipient", grant.ID, item.ID); !errors.Is(err, ErrFamilySharingConflict) || denied.SourceID != "" {
		t.Fatalf("old grant after restore = %+v, %v; want content-free conflict", denied, err)
	}
	recoveredBatch, err := restored.ReadDeviceChanges("adult-synth-cited-owner", deviceB.ID)
	if err != nil || recoveredBatch.BatchSHA256 != batch.BatchSHA256 || recoveredBatch.Events[1].Item.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("second-device batch after restore = %+v, %v; want identical cited batch identity", recoveredBatch, err)
	}
	beforeReplay := restored.SnapshotState().Revision
	replay, err := restored.SyncDeviceItem("adult-synth-cited-owner", deviceA.ID, operationID, item.ID, item.Version,
		item.Title, "Corrected synthetic interpretation", true)
	if err != nil || !replay.Replayed || replay.Item.FamilySharingSourceCitation != item.FamilySharingSourceCitation ||
		restored.SnapshotState().Revision != beforeReplay {
		t.Fatalf("device operation replay after restore = %+v, %v; want one retained citation and no new revision", replay, err)
	}
}
