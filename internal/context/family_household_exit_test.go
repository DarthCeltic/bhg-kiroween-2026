package context

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilySharingHouseholdExitAtomicallyRevokesPermissionAndPreservesPrivateItems(t *testing.T) {
	now := time.Date(2026, time.November, 6, 15, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	itemA, err := store.CreateItem("adult-synth-a", "SYNTHETIC_A_ITEM", "Synthetic private A wording", true)
	if err != nil {
		t.Fatal(err)
	}
	itemB, err := store.CreateItem("adult-synth-b", "SYNTHETIC_B_ITEM", "Synthetic private B wording", true)
	if err != nil {
		t.Fatal(err)
	}

	pendingAtoB, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", itemA.ID, itemA.Version, itemA.ContentSHA256, "Synthetic pending A to B", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	pendingBtoA, err := store.CreateInvitation("adult-synth-b", "adult-synth-a", itemB.ID, itemB.Version, itemB.ContentSHA256, "Synthetic pending B to A", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	activeAtoB, err := createAcceptedHouseholdExitGrant(t, store, "adult-synth-a", "adult-synth-b", itemA)
	if err != nil {
		t.Fatal(err)
	}
	activeBtoA, err := createAcceptedHouseholdExitGrant(t, store, "adult-synth-b", "adult-synth-a", itemB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadGrantedItem("adult-synth-b", activeAtoB.ID, itemA.ID); err != nil {
		t.Fatalf("read before exit: %v", err)
	}

	deviceA1 := registerHouseholdExitDevice(t, store, "adult-synth-a", "Synthetic A requester")
	deviceA2 := registerHouseholdExitDevice(t, store, "adult-synth-a", "Synthetic A approver")
	deviceB1 := registerHouseholdExitDevice(t, store, "adult-synth-b", "Synthetic B requester")
	deviceB2 := registerHouseholdExitDevice(t, store, "adult-synth-b", "Synthetic B approver")
	approvalA1 := prepareHouseholdExitApproval(t, store, "adult-synth-a", deviceA1, deviceA2, itemA, "fsyncop_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	approvalA2 := prepareHouseholdExitApproval(t, store, "adult-synth-a", deviceA1, deviceA2, itemA, "fsyncop_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	if _, err := store.ApproveDeviceAction("adult-synth-a", approvalA2.ID, deviceA2.ID, approvalA2.ActionSHA256, true); err != nil {
		t.Fatalf("approve second adult A action: %v", err)
	}
	approvalB := prepareHouseholdExitApproval(t, store, "adult-synth-b", deviceB1, deviceB2, itemB, "fsyncop_cccccccccccccccccccccccccccccccc")

	impact, err := store.PreviewHouseholdExit("adult-synth-a")
	if err != nil {
		t.Fatalf("preview exit: %v", err)
	}
	if impact.PendingInvitations != 2 || impact.ActiveGrants != 2 || impact.ActiveDevices != 2 || impact.LiveDeviceActions != 2 ||
		impact.PrivateItemsPreserved != 1 || impact.RecipientCopies != FamilySharingHouseholdExitCopiesMayRemain ||
		impact.DeletionStatus != FamilySharingHouseholdExitDeletionNotPerformed || impact.SecureErasureStatus != FamilySharingHouseholdExitSecureErasureNotClaimed {
		t.Fatalf("impact = %#v; want exact redacted permission counts and explicit preservation/deletion limits", impact)
	}
	beforeUnconfirmed := store.SnapshotState().Revision
	if _, err := store.ExitAdult("adult-synth-a", impact.Revision, false); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("ExitAdult(unconfirmed) error = %v; want invalid request", err)
	}
	if got := store.SnapshotState().Revision; got != beforeUnconfirmed {
		t.Fatalf("revision after unconfirmed exit = %d; want unchanged %d", got, beforeUnconfirmed)
	}
	if _, err := store.CreateItem("adult-synth-b", "SYNTHETIC_B_REVISION", "Change unrelated state after preview", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ExitAdult("adult-synth-a", impact.Revision, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("ExitAdult(stale preview) error = %v; want conflict", err)
	}
	if _, err := store.ReadGrantedItem("adult-synth-b", activeAtoB.ID, itemA.ID); err != nil {
		t.Fatalf("stale preview must not revoke grant; read error = %v", err)
	}

	current, err := store.PreviewHouseholdExit("adult-synth-a")
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := store.ExitAdult("adult-synth-a", current.Revision, true)
	if err != nil {
		t.Fatalf("ExitAdult(confirmed exact preview) error = %v", err)
	}
	if receipt.State != FamilySharingHouseholdExitStateExited || receipt.ReviewedRevision != current.Revision || receipt.PendingInvitationsCancelled != 2 ||
		receipt.ActiveGrantsRevoked != 2 || receipt.DevicesRevoked != 2 || receipt.DeviceActionsRevoked != 2 || receipt.PrivateItemsPreserved != 1 ||
		receipt.RecipientCopies != FamilySharingHouseholdExitCopiesMayRemain || receipt.DeletionStatus != FamilySharingHouseholdExitDeletionNotPerformed ||
		receipt.SecureErasureStatus != FamilySharingHouseholdExitSecureErasureNotClaimed {
		t.Fatalf("exit receipt = %#v; want revoked share/device state, retained items, and no deletion/erasure claim", receipt)
	}
	if receipt.Revision != store.SnapshotState().Revision {
		t.Fatalf("receipt revision = %d, snapshot revision = %d", receipt.Revision, store.SnapshotState().Revision)
	}
	if _, err := store.ReadGrantedItem("adult-synth-b", activeAtoB.ID, itemA.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient read after owner exit error = %v; want denied", err)
	}
	if _, err := store.ReadGrantedItem("adult-synth-a", activeBtoA.ID, itemB.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("exiting recipient read after exit error = %v; want denied", err)
	}
	if got, err := store.ReadItem("adult-synth-a", itemA.CompartmentID, itemA.ID); err != nil || got.Body != itemA.Body {
		t.Fatalf("owner item after exit = %#v, %v; want retained original item", got, err)
	}
	if _, err := store.ReadItem("adult-synth-b", itemA.CompartmentID, itemA.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("cross-compartment read after exit error = %v; want denied", err)
	}
	for _, invitation := range []FamilySharingInvitation{pendingAtoB, pendingBtoA} {
		state := store.invitations[invitation.ID]
		if state.State != FamilySharingInvitationStateCancelled {
			t.Errorf("invitation %s state = %q; want cancelled", invitation.ID, state.State)
		}
	}
	for _, device := range []FamilySharingDevice{deviceA1, deviceA2} {
		if got := store.devices[device.ID]; got.State != "revoked" || got.RevokedAt == nil {
			t.Errorf("adult A device %s = %#v; want revoked", device.ID, got)
		}
	}
	if got := store.devices[deviceB1.ID]; got.State != "active" {
		t.Errorf("adult B device state = %q; want unaffected active device", got.State)
	}
	for _, approval := range []FamilyDeviceActionApproval{approvalA1, approvalA2} {
		got := store.deviceApprovals[approval.ID]
		if got.State != familyDeviceApprovalRevoked || got.RevokedAt == nil {
			t.Errorf("adult A action %s = %#v; want revoked", approval.ID, got)
		}
	}
	if got := store.deviceApprovals[approvalB.ID]; got.State != familyDeviceApprovalPending {
		t.Errorf("adult B action state = %q; want unaffected pending action", got.State)
	}
	if _, err := store.CreateInvitation("adult-synth-a", "adult-synth-b", itemA.ID, itemA.Version, itemA.ContentSHA256, "Not allowed after exit", 3600, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("new invite by exited adult error = %v; want denied", err)
	}
	if _, err := store.CreateInvitation("adult-synth-b", "adult-synth-a", itemB.ID, itemB.Version, itemB.ContentSHA256, "Not allowed to exited adult", 3600, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("new invite to exited adult error = %v; want denied", err)
	}
	if _, err := store.RegisterDevice("adult-synth-a", "Synthetic post-exit device", true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("new device after exit error = %v; want denied", err)
	}

	afterExit := store.SnapshotState().Revision
	replayed, err := store.ExitAdult("adult-synth-a", current.Revision, true)
	if err != nil || replayed != receipt || store.SnapshotState().Revision != afterExit {
		t.Fatalf("ExitAdult(exact replay) = %#v, %v at revision %d; want same receipt and unchanged revision %d", replayed, err, store.SnapshotState().Revision, afterExit)
	}
	if _, err := store.ExitAdult("adult-synth-a", current.Revision+1, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("ExitAdult(changed replay binding) error = %v; want conflict", err)
	}

	reopened, err := NewFamilySharingStoreFromSnapshot(store.SnapshotState(), func() time.Time { return now })
	if err != nil {
		t.Fatalf("restore after adult exit: %v", err)
	}
	readback, err := reopened.ReadHouseholdExitReceipt("adult-synth-a")
	if err != nil || readback != receipt {
		t.Fatalf("exit readback = %#v, %v; want exact persisted receipt", readback, err)
	}
	if got, err := reopened.ReadItem("adult-synth-a", itemA.CompartmentID, itemA.ID); err != nil || got.Body != itemA.Body {
		t.Fatalf("private item after snapshot reopen = %#v, %v; want retained", got, err)
	}
	if _, err := reopened.ReadGrantedItem("adult-synth-b", activeAtoB.ID, itemA.ID); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient read after snapshot reopen error = %v; want denied", err)
	}
	if got, err := reopened.ReadItem("adult-synth-b", itemB.CompartmentID, itemB.ID); err != nil || got.Body != itemB.Body {
		t.Fatalf("other adult item after reopen = %#v, %v; want independent private item", got, err)
	}
	if got := reopened.deviceApprovals[approvalB.ID]; got.State != familyDeviceApprovalPending {
		t.Errorf("unexiting adult action after snapshot reopen state = %q; want pending", got.State)
	}
}

func TestFamilySharingHouseholdExitRejectsUnconfirmedAndTamperedSnapshots(t *testing.T) {
	now := time.Date(2026, time.November, 6, 16, 0, 0, 0, time.UTC)
	store := NewFamilySharingStoreWithClock(func() time.Time { return now })
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateItem("adult-synth-a", "SYNTHETIC_EXIT_ITEM", "Private synthetic body", true); err != nil {
		t.Fatal(err)
	}
	impact, err := store.PreviewHouseholdExit("adult-synth-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ExitAdult("adult-synth-a", impact.Revision, false); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("unconfirmed exit error = %v; want invalid", err)
	}
	if _, err := store.ReadHouseholdExitReceipt("adult-synth-a"); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Fatalf("receipt after unconfirmed request error = %v; want absent", err)
	}
	receipt, err := store.ExitAdult("adult-synth-a", impact.Revision, true)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := store.SnapshotState()
	mutations := []struct {
		name string
		edit func(*FamilySharingStoreSnapshot)
	}{
		{name: "secure erasure falsely claimed", edit: func(state *FamilySharingStoreSnapshot) { state.HouseholdExits[0].SecureErasureStatus = "erased" }},
		{name: "receipt version missing", edit: func(state *FamilySharingStoreSnapshot) { state.Version = familySharingCopyDispositionStateVersion }},
		{name: "active device restored", edit: func(state *FamilySharingStoreSnapshot) {
			state.Devices = append(state.Devices, FamilySharingDevice{ID: "fdevice_00000000000000000000000000000001", AdultID: "adult-synth-a", CompartmentID: receipt.CompartmentID, Label: "Synthetic device", State: "active", CreatedAt: now})
		}},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			candidate := snapshot
			candidate.HouseholdExits = append([]FamilySharingHouseholdExitReceipt(nil), snapshot.HouseholdExits...)
			candidate.Devices = append([]FamilySharingDevice(nil), snapshot.Devices...)
			mutation.edit(&candidate)
			if _, err := NewFamilySharingStoreFromSnapshot(candidate, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
				t.Fatalf("restore tampered exit snapshot error = %v; want invalid", err)
			}
		})
	}
}

func createAcceptedHouseholdExitGrant(t *testing.T, store *FamilySharingStore, sharerID, recipientID string, item FamilySharingItem) (FamilySharingGrant, error) {
	t.Helper()
	invitation, err := store.CreateInvitation(sharerID, recipientID, item.ID, item.Version, item.ContentSHA256, "Synthetic active household exit grant", 3600, true)
	if err != nil {
		return FamilySharingGrant{}, err
	}
	return store.AcceptInvitation(recipientID, invitation.ID, true)
}

func registerHouseholdExitDevice(t *testing.T, store *FamilySharingStore, adultID, label string) FamilySharingDevice {
	t.Helper()
	device, err := store.RegisterDevice(adultID, label, true)
	if err != nil {
		t.Fatalf("register synthetic device: %v", err)
	}
	return device
}

func prepareHouseholdExitApproval(t *testing.T, store *FamilySharingStore, adultID string, requester, approver FamilySharingDevice, item FamilySharingItem, operationID string) FamilyDeviceActionApproval {
	t.Helper()
	approval, err := store.PrepareDeviceActionApproval(adultID, FamilyDeviceActionApprovalRequest{
		RequesterDeviceID: requester.ID, ApproverDeviceID: approver.ID, OperationID: operationID,
		ItemID: item.ID, BaseVersion: item.Version, Title: item.Title + " revised", Body: item.Body + " revised",
	}, true)
	if err != nil {
		t.Fatalf("prepare synthetic device action: %v", err)
	}
	return approval
}

func TestFamilySharingHouseholdExitDoesNotClaimRecipientCopyRemoval(t *testing.T) {
	store := NewFamilySharingStore()
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateItem("adult-synth-a", "SYNTHETIC_COPY_BOUNDARY", "Synthetic content may have been read already", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := createAcceptedHouseholdExitGrant(t, store, "adult-synth-a", "adult-synth-b", item); err != nil {
		t.Fatal(err)
	}
	impact, err := store.PreviewHouseholdExit("adult-synth-a")
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := store.ExitAdult("adult-synth-a", impact.Revision, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(receipt.RecipientCopies), "deleted") || strings.Contains(strings.ToLower(receipt.SecureErasureStatus), "verified") ||
		receipt.RecipientCopies != FamilySharingHouseholdExitCopiesMayRemain || receipt.DeletionStatus != FamilySharingHouseholdExitDeletionNotPerformed {
		t.Fatalf("receipt copy/deletion status = %q / %q / %q; must state copies may remain and no deletion was performed", receipt.RecipientCopies, receipt.DeletionStatus, receipt.SecureErasureStatus)
	}
}
