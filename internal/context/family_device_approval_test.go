package context

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilyDeviceApprovalExecutesExactActionOnceAndSurvivesSnapshotRestore(t *testing.T) {
	now := time.Date(2026, time.November, 4, 16, 0, 0, 0, time.UTC)
	store, item, requester, approver := newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
	approval := prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)
	if approval.State != familyDeviceApprovalPending || approval.BaseVersion != 1 || approval.ExpectedContentSHA256 != item.ContentSHA256 ||
		approval.ProposedTitle != "SYNTHETIC_APPROVED_TITLE" || approval.ProposedBody != "Synthetic approved replacement" ||
		approval.ExpiresAt.Sub(approval.CreatedAt) != FamilyDeviceApprovalLifetime || approval.ActionSHA256 == "" {
		t.Fatalf("PrepareDeviceActionApproval() = %#v; want exact pending two-minute action challenge", approval)
	}
	preparedReplay, err := store.PrepareDeviceActionApproval("adult-synth-approval", FamilyDeviceActionApprovalRequest{
		RequesterDeviceID: requester.ID, ApproverDeviceID: approver.ID,
		OperationID: approval.OperationID, ItemID: item.ID, BaseVersion: item.Version,
		Title: approval.ProposedTitle, Body: approval.ProposedBody,
	}, true)
	if err != nil || preparedReplay.ID != approval.ID || preparedReplay.ActionSHA256 != approval.ActionSHA256 {
		t.Fatalf("PrepareDeviceActionApproval(same operation replay) = %#v, %v; want original exact challenge", preparedReplay, err)
	}

	approved, err := store.ApproveDeviceAction("adult-synth-approval", approval.ID, approver.ID, approval.ActionSHA256, true)
	if err != nil || approved.State != familyDeviceApprovalApproved || approved.ApprovedAt == nil {
		t.Fatalf("ApproveDeviceAction(%q) = %#v, %v; want explicit approval by the designated synthetic device", approval.ID, approved, err)
	}
	result, err := store.ExecuteDeviceActionApproval("adult-synth-approval", approval.ID, requester.ID, approval.ActionSHA256, true)
	if err != nil || result.Item.Version != 2 || result.Item.Title != "SYNTHETIC_APPROVED_TITLE" || result.Item.Body != "Synthetic approved replacement" || result.Replayed {
		t.Fatalf("ExecuteDeviceActionApproval(%q) = %#v, %v; want one exact version-2 write", approval.ID, result, err)
	}
	replay, err := store.ExecuteDeviceActionApproval("adult-synth-approval", approval.ID, requester.ID, approval.ActionSHA256, true)
	if err != nil || !replay.Replayed || replay.Cursor != result.Cursor || !sameFamilySharingItem(replay.Item, result.Item) {
		t.Fatalf("ExecuteDeviceActionApproval(replay %q) = %#v, %v; want same committed operation and cursor", approval.ID, replay, err)
	}

	reopened, err := NewFamilySharingStoreFromSnapshot(store.SnapshotState(), func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(consumed challenge) error = %v; want valid approval and operation recovery", err)
	}
	restoredApproval, err := reopened.ReadDeviceActionApproval("adult-synth-approval", approval.ID)
	if err != nil || restoredApproval.State != familyDeviceApprovalConsumed || restoredApproval.Result == nil || !sameFamilySharingItem(restoredApproval.Result.Item, result.Item) {
		t.Fatalf("ReadDeviceActionApproval(%q) after restore = %#v, %v; want consumed exact action result", approval.ID, restoredApproval, err)
	}
	replayedAfterRestore, err := reopened.ExecuteDeviceActionApproval("adult-synth-approval", approval.ID, requester.ID, approval.ActionSHA256, true)
	if err != nil || !replayedAfterRestore.Replayed || replayedAfterRestore.Cursor != result.Cursor {
		t.Fatalf("ExecuteDeviceActionApproval(%q) after restore = %#v, %v; want idempotent receipt without a second cursor", approval.ID, replayedAfterRestore, err)
	}
}

// The IDs and device records here are synthetic, and the approval/result live
// only in this in-memory store. This does not prove physical pairing or durable recovery.
func TestFamilyDeviceApprovalConsumedReplayIsDeniedAfterParticipantRevocation(t *testing.T) {
	for _, testCase := range []struct {
		name string
		role string
	}{
		{name: "requester revoked", role: "requester"},
		{name: "approver revoked", role: "approver"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			now := time.Date(2026, time.November, 5, 21, 0, 0, 0, time.UTC)
			store, item, requester, approver := newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
			approval := prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)
			if _, err := store.ApproveDeviceAction("adult-synth-approval", approval.ID, approver.ID, approval.ActionSHA256, true); err != nil {
				t.Fatalf("ApproveDeviceAction(exact synthetic action) error = %v; want approved challenge", err)
			}
			result, err := store.ExecuteDeviceActionApproval("adult-synth-approval", approval.ID, requester.ID, approval.ActionSHA256, true)
			if err != nil || result.Replayed || result.Item.Version != 2 || result.Cursor == 0 {
				t.Fatalf("ExecuteDeviceActionApproval(first delivery) = %#v, %v; want one committed result before revocation", result, err)
			}

			revokedDevice := requester
			if testCase.role == "approver" {
				revokedDevice = approver
			}
			if _, err := store.RevokeDevice("adult-synth-approval", revokedDevice.ID, true); err != nil {
				t.Fatalf("RevokeDevice(%s) error = %v; want revoked synthetic participant device", testCase.role, err)
			}
			if _, err := store.ExecuteDeviceActionApproval("adult-synth-approval", approval.ID, requester.ID, approval.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceRevoked) {
				t.Errorf("ExecuteDeviceActionApproval(replay after %s revocation) error = %v; want ErrFamilyDeviceRevoked", testCase.role, err)
			}
			stored, err := store.ReadDeviceActionApproval("adult-synth-approval", approval.ID)
			if err != nil || stored.State != familyDeviceApprovalConsumed || stored.Result == nil || stored.Result.Cursor != result.Cursor {
				t.Errorf("ReadDeviceActionApproval(after revoked replay) = %#v, %v; want original consumed receipt and cursor retained", stored, err)
			}
			current, err := store.ReadItem("adult-synth-approval", item.CompartmentID, item.ID)
			if err != nil || current.Version != result.Item.Version || current.ContentSHA256 != result.Item.ContentSHA256 {
				t.Errorf("ReadItem(after revoked replay) = %#v, %v; want no second item revision", current, err)
			}
		})
	}
}

func TestFamilyDeviceApprovalLookupByOperationIsAdultScoped(t *testing.T) {
	now := time.Date(2026, time.November, 4, 16, 30, 0, 0, time.UTC)
	store, item, requester, approver := newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
	approval := prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)

	got, err := store.ReadDeviceActionApprovalByOperation("adult-synth-approval", approval.OperationID)
	if err != nil || got.ID != approval.ID || got.OperationID != approval.OperationID || got.ActionSHA256 != approval.ActionSHA256 {
		t.Fatalf("ReadDeviceActionApprovalByOperation(owner) = %#v, %v; want exact prepared challenge", got, err)
	}
	if _, err := store.ReadDeviceActionApprovalByOperation("adult-synth-other", approval.OperationID); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Errorf("ReadDeviceActionApprovalByOperation(other adult) error = %v, want content-neutral not found", err)
	}
	if _, err := store.ReadDeviceActionApprovalByOperation("adult-synth-approval", "fsyncop_00000000000000000000000000000000"); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Errorf("ReadDeviceActionApprovalByOperation(unknown) error = %v, want not found", err)
	}
	if _, err := store.ReadDeviceActionApprovalByOperation("adult-synth-approval", "bad-operation-id"); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("ReadDeviceActionApprovalByOperation(malformed) error = %v, want invalid input", err)
	}
}

func TestFamilyDeviceApprovalRejectsWrongIdentityActionExpiryAndStaleBase(t *testing.T) {
	now := time.Date(2026, time.November, 4, 17, 0, 0, 0, time.UTC)
	store, item, requester, approver := newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
	approval := prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)

	if _, err := store.ApproveDeviceAction("adult-synth-approval", approval.ID, requester.ID, approval.ActionSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("ApproveDeviceAction(requester as approver) error = %v, want ErrFamilySharingAccessDenied", err)
	}
	if _, err := store.ApproveDeviceAction("adult-synth-approval", approval.ID, approver.ID, strings.Repeat("0", 64), true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("ApproveDeviceAction(wrong exact-action digest) error = %v, want ErrFamilySharingConflict", err)
	}
	if _, err := store.ApproveDeviceAction("adult-synth-other", approval.ID, approver.ID, approval.ActionSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("ApproveDeviceAction(wrong adult) error = %v, want ErrFamilySharingAccessDenied", err)
	}

	if _, err := store.SyncDeviceItem("adult-synth-approval", requester.ID, "fsyncop_00000000000000000000000000000021", item.ID, 1,
		"SYNTHETIC COMPETING TITLE", "Synthetic competing offline edit", true); err != nil {
		t.Fatalf("SyncDeviceItem(competing edit) error = %v; want version-2 synthetic edit", err)
	}
	if _, err := store.ApproveDeviceAction("adult-synth-approval", approval.ID, approver.ID, approval.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("ApproveDeviceAction(stale base version) error = %v, want ErrFamilyDeviceSyncConflict", err)
	}
	if got, err := store.ReadItem("adult-synth-approval", item.CompartmentID, item.ID); err != nil || got.Version != 2 || got.Body != "Synthetic competing offline edit" {
		t.Errorf("ReadItem after rejected stale approval = %#v, %v; want only competing version-2 edit", got, err)
	}
	if _, err := NewFamilySharingStoreFromSnapshot(store.SnapshotState(), func() time.Time { return now }); err != nil {
		t.Errorf("NewFamilySharingStoreFromSnapshot(stale pending challenge) error = %v; want recoverable challenge that will fail closed on use", err)
	}

	store, item, requester, approver = newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
	approved := prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)
	if _, err := store.ApproveDeviceAction("adult-synth-approval", approved.ID, approver.ID, approved.ActionSHA256, true); err != nil {
		t.Fatalf("ApproveDeviceAction(before competing offline edit) error = %v; want approved challenge", err)
	}
	if _, err := store.SyncDeviceItem("adult-synth-approval", requester.ID, "fsyncop_00000000000000000000000000000022", item.ID, 1,
		"SYNTHETIC COMPETING APPROVED TITLE", "Synthetic edit after approval", true); err != nil {
		t.Fatalf("SyncDeviceItem(competing edit after approval) error = %v; want version-2 competing edit", err)
	}
	if _, err := store.ApproveDeviceAction("adult-synth-approval", approved.ID, approver.ID, approved.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("ApproveDeviceAction(replay after item changed) error = %v, want ErrFamilyDeviceSyncConflict", err)
	}
	if _, err := store.ExecuteDeviceActionApproval("adult-synth-approval", approved.ID, requester.ID, approved.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("ExecuteDeviceActionApproval(after item changed) error = %v, want ErrFamilyDeviceSyncConflict", err)
	}
}

func TestFamilyDeviceApprovalExpiryRevocationAndDeviceRevocationFailClosed(t *testing.T) {
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	store, item, requester, approver := newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
	approvedChallenge := prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)
	if _, err := store.ApproveDeviceAction("adult-synth-approval", approvedChallenge.ID, approver.ID, approvedChallenge.ActionSHA256, true); err != nil {
		t.Fatalf("ApproveDeviceAction() error = %v; want approved challenge for revocation test", err)
	}
	if _, err := store.RevokeDevice("adult-synth-approval", approver.ID, true); err != nil {
		t.Fatalf("RevokeDevice(approver) error = %v; want device revocation", err)
	}
	revoked, err := store.ReadDeviceActionApproval("adult-synth-approval", approvedChallenge.ID)
	if err != nil || revoked.State != familyDeviceApprovalRevoked || revoked.RevokedAt == nil {
		t.Fatalf("ReadDeviceActionApproval(%q) after participant revoke = %#v, %v; want cascaded revocation", approvedChallenge.ID, revoked, err)
	}
	if _, err := NewFamilySharingStoreFromSnapshot(store.SnapshotState(), func() time.Time { return now }); err != nil {
		t.Errorf("NewFamilySharingStoreFromSnapshot(device-revoked approval) error = %v; want valid terminal challenge recovery", err)
	}
	if _, err := store.ExecuteDeviceActionApproval("adult-synth-approval", approvedChallenge.ID, requester.ID, approvedChallenge.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceRevoked) {
		t.Errorf("ExecuteDeviceActionApproval(after approver revoke) error = %v, want ErrFamilyDeviceRevoked", err)
	}

	store, item, requester, approver = newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
	expiredChallenge := prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)
	now = now.Add(FamilyDeviceApprovalLifetime)
	expired, err := store.ReadDeviceActionApproval("adult-synth-approval", expiredChallenge.ID)
	if err != nil || expired.State != familyDeviceApprovalExpired {
		t.Fatalf("ReadDeviceActionApproval(%q) at expiry = %#v, %v; want derived expired state", expiredChallenge.ID, expired, err)
	}
	if _, err := store.ApproveDeviceAction("adult-synth-approval", expiredChallenge.ID, approver.ID, expiredChallenge.ActionSHA256, true); !errors.Is(err, ErrFamilySharingExpired) {
		t.Errorf("ApproveDeviceAction(expired) error = %v, want ErrFamilySharingExpired", err)
	}
	if _, err := store.SyncDeviceItem("adult-synth-approval", requester.ID, expiredChallenge.OperationID, item.ID, 1,
		expiredChallenge.ProposedTitle, expiredChallenge.ProposedBody, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("SyncDeviceItem(expired approval operation bypass) error = %v, want ErrFamilySharingConflict", err)
	}
	if got, err := store.ReadItem("adult-synth-approval", item.CompartmentID, item.ID); err != nil || got.Version != 1 {
		t.Errorf("ReadItem after expired approval = %#v, %v; want unchanged version 1", got, err)
	}

	store, item, requester, approver = newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
	revocable := prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)
	if _, err := store.RevokeDeviceActionApproval("adult-synth-approval", revocable.ID, requester.ID, revocable.ActionSHA256, true); err != nil {
		t.Fatalf("RevokeDeviceActionApproval() error = %v; want requester cancellation", err)
	}
	if _, err := store.ExecuteDeviceActionApproval("adult-synth-approval", revocable.ID, requester.ID, revocable.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceRevoked) {
		t.Errorf("ExecuteDeviceActionApproval(revoked challenge) error = %v, want ErrFamilyDeviceRevoked", err)
	}
	if _, err := store.SyncDeviceItem("adult-synth-approval", requester.ID, revocable.OperationID, item.ID, 1,
		revocable.ProposedTitle, revocable.ProposedBody, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("SyncDeviceItem(revoked challenge operation bypass) error = %v, want ErrFamilySharingConflict", err)
	}
}

func TestFamilyDeviceApprovalSnapshotRejectsTamperedActionDigest(t *testing.T) {
	now := time.Date(2026, time.November, 4, 19, 0, 0, 0, time.UTC)
	store, item, requester, approver := newFamilyDeviceApprovalFixture(t, func() time.Time { return now })
	prepareFamilyDeviceApprovalForTest(t, store, item, requester, approver)
	snapshot := store.SnapshotState()
	snapshot.DeviceApprovals[0].ProposedBody = "Tampered approval payload"
	if _, err := NewFamilySharingStoreFromSnapshot(snapshot, func() time.Time { return now }); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Fatalf("NewFamilySharingStoreFromSnapshot(tampered action) error = %v, want ErrFamilySharingInvalid", err)
	}
}

func newFamilyDeviceApprovalFixture(t *testing.T, now func() time.Time) (*FamilySharingStore, FamilySharingItem, FamilySharingDevice, FamilySharingDevice) {
	t.Helper()
	store := NewFamilySharingStoreWithClock(now)
	item, err := store.CreateItem("adult-synth-approval", "SYNTHETIC_BASE_TITLE", "Synthetic base content", true)
	if err != nil {
		t.Fatalf("CreateItem(synthetic approval fixture) error = %v; want item", err)
	}
	requester, err := store.RegisterDevice("adult-synth-approval", "Synthetic requester device", true)
	if err != nil {
		t.Fatalf("RegisterDevice(requester) error = %v; want active synthetic requester", err)
	}
	approver, err := store.RegisterDevice("adult-synth-approval", "Synthetic approver device", true)
	if err != nil {
		t.Fatalf("RegisterDevice(approver) error = %v; want distinct active synthetic approver", err)
	}
	return store, item, requester, approver
}

func prepareFamilyDeviceApprovalForTest(t *testing.T, store *FamilySharingStore, item FamilySharingItem, requester, approver FamilySharingDevice) FamilyDeviceActionApproval {
	t.Helper()
	approval, err := store.PrepareDeviceActionApproval("adult-synth-approval", FamilyDeviceActionApprovalRequest{
		RequesterDeviceID: requester.ID, ApproverDeviceID: approver.ID,
		OperationID: "fsyncop_00000000000000000000000000000020", ItemID: item.ID, BaseVersion: item.Version,
		Title: "SYNTHETIC_APPROVED_TITLE", Body: "Synthetic approved replacement",
	}, true)
	if err != nil {
		t.Fatalf("PrepareDeviceActionApproval(exact synthetic item) error = %v; want pending challenge", err)
	}
	return approval
}
