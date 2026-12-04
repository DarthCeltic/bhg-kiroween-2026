package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestFamilySharingHouseholdExitPersistsAtomicallyAcrossCandidateReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "family-household-exit-candidate.db")
	now := time.Date(2026, time.November, 6, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	firstExit := requireHouseholdExitRepository(t, first)
	adultA, err := first.Overview(ctx, "adult-synth-a")
	if err != nil {
		t.Fatal(err)
	}
	adultB, err := first.Overview(ctx, "adult-synth-b")
	if err != nil {
		t.Fatal(err)
	}
	itemA, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_EXIT_OWNER_ITEM", "Owner's private synthetic text", true)
	if err != nil {
		t.Fatal(err)
	}
	itemB, err := first.CreateItem(ctx, "adult-synth-b", "SYNTHETIC_OTHER_OWNER_ITEM", "Other adult's private synthetic text", true)
	if err != nil {
		t.Fatal(err)
	}
	activeInvite, err := first.CreateInvitation(ctx, "adult-synth-a", "adult-synth-b", itemA.ID, itemA.Version, itemA.ContentSHA256, "Synthetic exact item review", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.AcceptInvitation(ctx, "adult-synth-b", activeInvite.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	pendingInvite, err := first.CreateInvitation(ctx, "adult-synth-b", "adult-synth-a", itemB.ID, itemB.Version, itemB.ContentSHA256, "Synthetic pending reverse share", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	requester, err := first.RegisterDevice(ctx, "adult-synth-a", "Synthetic exit requester", true)
	if err != nil {
		t.Fatal(err)
	}
	approver, err := first.RegisterDevice(ctx, "adult-synth-a", "Synthetic exit approver", true)
	if err != nil {
		t.Fatal(err)
	}
	approval, err := first.PrepareDeviceActionApproval(ctx, "adult-synth-a", agentcontext.FamilyDeviceActionApprovalRequest{
		RequesterDeviceID: requester.ID,
		ApproverDeviceID:  approver.ID,
		OperationID:       "fsyncop_dddddddddddddddddddddddddddddddd",
		ItemID:            itemA.ID,
		BaseVersion:       itemA.Version,
		Title:             "SYNTHETIC_EXIT_OWNER_ITEM corrected",
		Body:              "Owner's private synthetic text, corrected",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	before, err := firstExit.PreviewHouseholdExit(ctx, "adult-synth-a")
	if err != nil {
		t.Fatal(err)
	}
	if before.PendingInvitations != 1 || before.ActiveGrants != 1 || before.ActiveDevices != 2 || before.LiveDeviceActions != 1 ||
		before.PrivateItemsPreserved != 1 || before.CompartmentID != adultA.CompartmentID ||
		before.RecipientCopies != agentcontext.FamilySharingHouseholdExitCopiesMayRemain {
		t.Fatalf("exit impact = %#v; want one pending and active share each, two devices, one action and one retained owner item", before)
	}
	if _, err := firstExit.ExitAdult(ctx, "adult-synth-a", before.Revision, false); !errors.Is(err, agentcontext.ErrFamilySharingInvalid) {
		t.Fatalf("unconfirmed exit error = %v; want denied", err)
	}
	if _, err := first.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, itemA.ID); err != nil {
		t.Fatalf("grant after unconfirmed exit error = %v; want still readable", err)
	}
	receipt, err := firstExit.ExitAdult(ctx, "adult-synth-a", before.Revision, true)
	if err != nil {
		t.Fatalf("confirmed exit error = %v", err)
	}
	if receipt.PendingInvitationsCancelled != 1 || receipt.ActiveGrantsRevoked != 1 || receipt.DevicesRevoked != 2 || receipt.DeviceActionsRevoked != 1 ||
		receipt.PrivateItemsPreserved != 1 || receipt.Revision <= receipt.ReviewedRevision ||
		receipt.DeletionStatus != agentcontext.FamilySharingHouseholdExitDeletionNotPerformed ||
		receipt.SecureErasureStatus != agentcontext.FamilySharingHouseholdExitSecureErasureNotClaimed {
		t.Fatalf("exit receipt = %#v; want atomic redacted receipt without deletion claim", receipt)
	}
	if _, err := first.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, itemA.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient after exit error = %v; want future read denied", err)
	}
	if got, err := first.ReadItem(ctx, "adult-synth-a", itemA.CompartmentID, itemA.ID); err != nil || got.Body != itemA.Body {
		t.Fatalf("owner's private item after exit = %#v, %v; want retained item", got, err)
	}
	if _, err := first.ReadItem(ctx, "adult-synth-a", itemB.CompartmentID, itemB.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("owner A direct read of B item = %v; want compartment denial", err)
	}
	if got, err := first.ReadDeviceActionApproval(ctx, "adult-synth-a", approval.ID); err != nil || got.State != "revoked" {
		t.Fatalf("device action after exit = %#v, %v; want revoked", got, err)
	}
	if _, err := firstExit.ReadHouseholdExitReceipt(ctx, "adult-synth-a"); err != nil {
		t.Fatalf("exit receipt readback = %v", err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	reopenedExit := requireHouseholdExitRepository(t, reopened)
	defer reopenedStore.Close()
	reopenedReceipt, err := reopenedExit.ReadHouseholdExitReceipt(ctx, "adult-synth-a")
	if err != nil || reopenedReceipt != receipt {
		t.Fatalf("receipt after candidate reopen = %#v, %v; want exact receipt %#v", reopenedReceipt, err, receipt)
	}
	if _, err := reopened.ReadGrantedItem(ctx, "adult-synth-b", grant.ID, itemA.ID); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("recipient read after candidate reopen error = %v; want denied", err)
	}
	ownerReadback, err := reopened.ReadItem(ctx, "adult-synth-a", itemA.CompartmentID, itemA.ID)
	if err != nil || ownerReadback.ID != itemA.ID || ownerReadback.Version != itemA.Version || ownerReadback.ContentSHA256 != itemA.ContentSHA256 || ownerReadback.Body != itemA.Body {
		t.Fatalf("private owner item after candidate reopen = %#v, %v; want exact item retained", ownerReadback, err)
	}
	otherReadback, err := reopened.ReadItem(ctx, "adult-synth-b", itemB.CompartmentID, itemB.ID)
	if err != nil || otherReadback.ID != itemB.ID || otherReadback.Body != itemB.Body {
		t.Fatalf("other adult private item after candidate reopen = %#v, %v; want its own item retained", otherReadback, err)
	}
	if _, err := reopened.AcceptInvitation(ctx, "adult-synth-a", pendingInvite.ID, true); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("exited adult accepting pending invitation after reopen error = %v; want denied", err)
	}
	if _, err := reopened.CreateInvitation(ctx, "adult-synth-b", "adult-synth-a", itemB.ID, itemB.Version, itemB.ContentSHA256, "No re-entry without a separate process", 3600, true); !errors.Is(err, agentcontext.ErrFamilySharingAccessDenied) {
		t.Fatalf("new invite to exited adult after reopen error = %v; want denied", err)
	}
	otherOverview, err := reopened.Overview(ctx, "adult-synth-b")
	if err != nil || otherOverview.CompartmentID != adultB.CompartmentID || otherOverview.IncomingGrants[0].State != "revoked" {
		t.Fatalf("other adult overview after reopen = %#v, %v; want distinct compartment and revoked share metadata", otherOverview, err)
	}
}

func requireHouseholdExitRepository(t *testing.T, candidate FamilySharingRepository) FamilySharingHouseholdExitRepository {
	t.Helper()
	exitRepository, ok := candidate.(FamilySharingHouseholdExitRepository)
	if !ok {
		t.Fatalf("repository %T does not expose household-exit capability", candidate)
	}
	return exitRepository
}
