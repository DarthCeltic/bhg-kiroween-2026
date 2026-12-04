package context

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFamilyDualAdultApprovalRequiresAndBindsBothParticipants(t *testing.T) {
	now := time.Date(2026, time.November, 5, 15, 0, 0, 0, time.UTC)
	store, evaluator, item, requester, approver := newFamilyDualAdultFixture(t, func() time.Time { return now })
	request := familyDualAdultRequest(item, requester, approver, "fsyncop_00000000000000000000000000000031")

	pending, err := evaluator.Prepare("adult-synth-requester", request, true)
	if err != nil {
		t.Fatalf("Prepare(exact synthetic action) error = %v; want pending challenge", err)
	}
	if pending.State != familyDualAdultApprovalPending || pending.RequesterAdultID == pending.ApproverAdultID ||
		pending.RequesterDeviceID == pending.ApproverDeviceID || pending.RequesterCompartmentID == pending.ApproverCompartmentID ||
		pending.ApproverCompartmentID != item.CompartmentID || pending.RequesterConsent.State != familyDualAdultConsentConfirmed ||
		pending.RequesterConsent.ActionSHA256 != pending.ActionSHA256 || pending.RequesterConsent.Purpose != pending.Purpose ||
		pending.ActionSHA256 != familyDualAdultApprovalDigest(pending) || pending.ExpiresAt.Sub(pending.CreatedAt) != FamilyDualAdultApprovalLifetime {
		t.Fatalf("Prepare() = %#v; want exact two-adult, two-device, compartment-scoped requester consent", pending)
	}
	if _, err := evaluator.Read("adult-synth-other", pending.ID); !errors.Is(err, ErrFamilySharingNotFound) {
		t.Errorf("Read(unrelated adult) error = %v; want content-neutral not found", err)
	}

	altered := pending
	altered.ProposedBody += " altered"
	if familyDualAdultApprovalDigest(altered) == pending.ActionSHA256 {
		t.Fatal("changing the proposed body did not change the action digest")
	}
	if _, err := evaluator.Approve("adult-synth-approver", pending.ID, approver.ID, strings.Repeat("0", 64), true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Fatalf("Approve(wrong exact-action digest) error = %v; want conflict", err)
	}
	if _, err := evaluator.Approve("adult-synth-requester", pending.ID, requester.ID, pending.ActionSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Fatalf("Approve(requester as owner) error = %v; want access denied", err)
	}
	approved, err := evaluator.Approve("adult-synth-approver", pending.ID, approver.ID, pending.ActionSHA256, true)
	if err != nil {
		t.Fatalf("Approve(owner exact action) error = %v; want approved challenge", err)
	}
	if approved.State != familyDualAdultApprovalApproved || approved.ApproverConsent == nil ||
		approved.ApproverConsent.AdultID != approved.ApproverAdultID || approved.ApproverConsent.DeviceID != approved.ApproverDeviceID ||
		approved.ApproverConsent.CompartmentID != approved.ApproverCompartmentID || approved.ApproverConsent.Purpose != approved.Purpose ||
		approved.ApproverConsent.ActionSHA256 != approved.ActionSHA256 {
		t.Fatalf("Approve() = %#v; want a separate exact-action consent from the item owner", approved)
	}
	if _, err := evaluator.Approve("adult-synth-approver", approved.ID, approver.ID, approved.ActionSHA256, true); !errors.Is(err, ErrFamilyDualAdultApprovalReplay) {
		t.Errorf("Approve(replay before consumption) error = %v; want replay denial", err)
	}

	receipt, err := evaluator.Consume("adult-synth-requester", approved.ID, requester.ID, approved.ActionSHA256, true)
	if err != nil {
		t.Fatalf("Consume(one-use synthetic receipt) error = %v; want receipt", err)
	}
	if receipt.ContractVersion != FamilyDualAdultApprovalContractVersion || receipt.ApprovalID != approved.ID ||
		receipt.RequesterAdultID == receipt.ApproverAdultID || receipt.RequesterDeviceID == receipt.ApproverDeviceID ||
		receipt.RequesterCompartmentID == receipt.ApproverCompartmentID || receipt.ItemID != item.ID || receipt.ActionSHA256 != approved.ActionSHA256 {
		t.Fatalf("Consume() receipt = %#v; want redacted metadata bound to the exact two-party action", receipt)
	}
	receiptJSON, err := json.Marshal(receipt)
	if err != nil || strings.Contains(string(receiptJSON), approved.ProposedTitle) || strings.Contains(string(receiptJSON), approved.ProposedBody) {
		t.Errorf("Consume() receipt JSON = %s, %v; want metadata without proposed item text", receiptJSON, err)
	}
	if _, err := evaluator.Consume("adult-synth-requester", approved.ID, requester.ID, approved.ActionSHA256, true); !errors.Is(err, ErrFamilyDualAdultApprovalReplay) {
		t.Errorf("Consume(replay) error = %v; want replay denial", err)
	}
	if _, err := evaluator.Approve("adult-synth-approver", approved.ID, approver.ID, approved.ActionSHA256, true); !errors.Is(err, ErrFamilyDualAdultApprovalReplay) {
		t.Errorf("Approve(replay after consumption) error = %v; want replay denial", err)
	}
	if _, err := evaluator.Prepare("adult-synth-requester", request, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("Prepare(duplicate operation) error = %v; want replay/conflict denial", err)
	}
	unchanged, err := store.ReadItem("adult-synth-approver", item.CompartmentID, item.ID)
	if err != nil || unchanged.Version != item.Version || unchanged.ContentSHA256 != item.ContentSHA256 {
		t.Errorf("ReadItem after approval rehearsal = %#v, %v; want unchanged item and no proposed write", unchanged, err)
	}
}

// This is process-memory contract evidence with synthetic IDs only. It does
// not authenticate adults, prove device possession, or qualify durable consent.
func TestFamilyDualAdultApprovalRequiresDistinctPrincipalsAndCurrentAction(t *testing.T) {
	now := time.Date(2026, time.November, 5, 20, 0, 0, 0, time.UTC)
	store, evaluator, item, requester, approver := newFamilyDualAdultFixture(t, func() time.Time { return now })
	request := familyDualAdultRequest(item, requester, approver, "fsyncop_00000000000000000000000000000041")
	pending, err := evaluator.Prepare("adult-synth-requester", request, true)
	if err != nil {
		t.Fatalf("Prepare(one exact synthetic action) error = %v; want pending approval", err)
	}
	if pending.RequesterAdultID == pending.ApproverAdultID || pending.RequesterDeviceID == pending.ApproverDeviceID {
		t.Fatalf("Prepare() principals/devices = (%q, %q)/(%q, %q); want distinct synthetic participant records", pending.RequesterAdultID, pending.ApproverAdultID, pending.RequesterDeviceID, pending.ApproverDeviceID)
	}
	if _, err := evaluator.Approve(pending.RequesterAdultID, pending.ID, approver.ID, pending.ActionSHA256, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("Approve(requester principal using exact owner device) error = %v; want principal-bound access denial", err)
	}
	changedAction := pending
	changedAction.ProposedBody += " substituted after requester review"
	changedDigest := familyDualAdultApprovalDigest(changedAction)
	if changedDigest == pending.ActionSHA256 {
		t.Fatal("familyDualAdultApprovalDigest(changed proposed action) did not change")
	}
	if _, err := evaluator.Approve(pending.ApproverAdultID, pending.ID, approver.ID, changedDigest, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("Approve(changed action digest) error = %v; want the original participant pair to reject the substituted action", err)
	}
	approved, err := evaluator.Approve(pending.ApproverAdultID, pending.ID, approver.ID, pending.ActionSHA256, true)
	if err != nil || approved.State != familyDualAdultApprovalApproved {
		t.Fatalf("Approve(owner exact action) = %#v, %v; want exact original action approved", approved, err)
	}
	if _, err := evaluator.Approve(approved.ApproverAdultID, approved.ID, approver.ID, approved.ActionSHA256, true); !errors.Is(err, ErrFamilyDualAdultApprovalReplay) {
		t.Errorf("Approve(duplicate owner approval) error = %v; want replay denial", err)
	}
	if _, err := evaluator.Prepare("adult-synth-requester", request, true); !errors.Is(err, ErrFamilySharingConflict) {
		t.Errorf("Prepare(duplicate operation ID) error = %v; want duplicate approval denial", err)
	}

	staleRequest := familyDualAdultRequest(item, requester, approver, "fsyncop_00000000000000000000000000000042")
	stalePending, err := evaluator.Prepare("adult-synth-requester", staleRequest, true)
	if err != nil {
		t.Fatalf("Prepare(source-change case) error = %v; want second exact synthetic challenge", err)
	}
	if _, err := store.SyncDeviceItem("adult-synth-approver", approver.ID, "fsyncop_00000000000000000000000000000043", item.ID, item.Version,
		"SYNTHETIC_CHANGED_SOURCE_TITLE", "Synthetic source content changed after the requester's consent.", true); err != nil {
		t.Fatalf("SyncDeviceItem(change exact item after requester consent) error = %v", err)
	}
	if _, err := evaluator.Approve(stalePending.ApproverAdultID, stalePending.ID, approver.ID, stalePending.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("Approve(after exact source version/digest changed) error = %v; want stale action pair denial", err)
	}
	unchangedChallenge, err := evaluator.Read(stalePending.RequesterAdultID, stalePending.ID)
	if err != nil || unchangedChallenge.State != familyDualAdultApprovalPending || unchangedChallenge.ApproverConsent != nil {
		t.Errorf("Read(challenge after stale-action denial) = %#v, %v; want no owner consent recorded", unchangedChallenge, err)
	}
}

func TestFamilyDualAdultApprovalDeniesSameAdultAndWrongCompartment(t *testing.T) {
	now := time.Date(2026, time.November, 5, 16, 0, 0, 0, time.UTC)
	store, evaluator, item, requester, approver := newFamilyDualAdultFixture(t, func() time.Time { return now })

	requesterItem, err := store.CreateItem("adult-synth-requester", "SYNTHETIC_SAME_ADULT_ITEM", "Synthetic same-adult item", true)
	if err != nil {
		t.Fatalf("CreateItem(same-adult case) error = %v", err)
	}
	secondRequesterDevice, err := store.RegisterDevice("adult-synth-requester", "Synthetic second requester device", true)
	if err != nil {
		t.Fatalf("RegisterDevice(second requester device) error = %v", err)
	}
	sameAdult := familyDualAdultRequest(requesterItem, requester, secondRequesterDevice, "fsyncop_00000000000000000000000000000032")
	sameAdult.ApproverAdultID = "adult-synth-requester"
	if _, err := evaluator.Prepare("adult-synth-requester", sameAdult, true); !errors.Is(err, ErrFamilySharingInvalid) {
		t.Errorf("Prepare(same adult with distinct devices) error = %v; want invalid request", err)
	}

	wrongCompartment := familyDualAdultRequest(item, requester, approver, "fsyncop_00000000000000000000000000000033")
	wrongCompartment.ItemCompartmentID = requester.CompartmentID
	if _, err := evaluator.Prepare("adult-synth-requester", wrongCompartment, true); !errors.Is(err, ErrFamilySharingAccessDenied) {
		t.Errorf("Prepare(requester's compartment for owner's item) error = %v; want access denied", err)
	}
}

func TestFamilyDualAdultApprovalDeniesExpiryAndCancellation(t *testing.T) {
	now := time.Date(2026, time.November, 5, 17, 0, 0, 0, time.UTC)
	_, evaluator, item, requester, approver := newFamilyDualAdultFixture(t, func() time.Time { return now })
	expiring, err := evaluator.Prepare("adult-synth-requester", familyDualAdultRequest(item, requester, approver,
		"fsyncop_00000000000000000000000000000034"), true)
	if err != nil {
		t.Fatalf("Prepare(expiry case) error = %v", err)
	}
	now = now.Add(FamilyDualAdultApprovalLifetime)
	if _, err := evaluator.Approve("adult-synth-approver", expiring.ID, approver.ID, expiring.ActionSHA256, true); !errors.Is(err, ErrFamilySharingExpired) {
		t.Errorf("Approve(expired) error = %v; want expired", err)
	}
	if got, err := evaluator.Read("adult-synth-requester", expiring.ID); err != nil || got.State != "expired" {
		t.Errorf("Read(expired) = %#v, %v; want derived expired state", got, err)
	}

	now = now.Add(time.Minute)
	cancelled, err := evaluator.Prepare("adult-synth-requester", familyDualAdultRequest(item, requester, approver,
		"fsyncop_00000000000000000000000000000035"), true)
	if err != nil {
		t.Fatalf("Prepare(cancellation case) error = %v", err)
	}
	cancelled, err = evaluator.Cancel("adult-synth-requester", cancelled.ID, requester.ID, cancelled.ActionSHA256, true)
	if err != nil || cancelled.State != familyDualAdultApprovalCancelled || cancelled.CancelledByAdultID != "adult-synth-requester" {
		t.Fatalf("Cancel(requester) = %#v, %v; want cancelled exact challenge", cancelled, err)
	}
	if _, err := evaluator.Approve("adult-synth-approver", cancelled.ID, approver.ID, cancelled.ActionSHA256, true); !errors.Is(err, ErrFamilyDualAdultApprovalCancelled) {
		t.Errorf("Approve(cancelled) error = %v; want cancellation denial", err)
	}
	if _, err := evaluator.Consume("adult-synth-requester", cancelled.ID, requester.ID, cancelled.ActionSHA256, true); !errors.Is(err, ErrFamilyDualAdultApprovalCancelled) {
		t.Errorf("Consume(cancelled) error = %v; want cancellation denial", err)
	}
}

func TestFamilyDualAdultApprovalRevocationFailsClosed(t *testing.T) {
	now := time.Date(2026, time.November, 5, 18, 0, 0, 0, time.UTC)
	store, evaluator, item, requester, approver := newFamilyDualAdultFixture(t, func() time.Time { return now })

	prepared, err := evaluator.Prepare("adult-synth-requester", familyDualAdultRequest(item, requester, approver,
		"fsyncop_00000000000000000000000000000036"), true)
	if err != nil {
		t.Fatalf("Prepare(consent revoke case) error = %v", err)
	}
	approved, err := evaluator.Approve("adult-synth-approver", prepared.ID, approver.ID, prepared.ActionSHA256, true)
	if err != nil {
		t.Fatalf("Approve(consent revoke case) error = %v", err)
	}
	revoked, err := evaluator.RevokeConsent("adult-synth-approver", approved.ID, approver.ID, approved.ApproverConsent.ID, true)
	if err != nil || revoked.State != familyDualAdultApprovalRevoked || revoked.ApproverConsent.State != familyDualAdultConsentRevoked {
		t.Fatalf("RevokeConsent(owner) = %#v, %v; want revoked owner consent and challenge", revoked, err)
	}
	if _, err := evaluator.Consume("adult-synth-requester", revoked.ID, requester.ID, revoked.ActionSHA256, true); !errors.Is(err, ErrFamilyDualAdultApprovalRevoked) {
		t.Errorf("Consume(after owner consent revocation) error = %v; want revoked denial", err)
	}

	prepared, err = evaluator.Prepare("adult-synth-requester", familyDualAdultRequest(item, requester, approver,
		"fsyncop_00000000000000000000000000000037"), true)
	if err != nil {
		t.Fatalf("Prepare(device revoke case) error = %v", err)
	}
	if _, err := store.RevokeDevice("adult-synth-approver", approver.ID, true); err != nil {
		t.Fatalf("RevokeDevice(owner device) error = %v", err)
	}
	if _, err := evaluator.Approve("adult-synth-approver", prepared.ID, approver.ID, prepared.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceRevoked) {
		t.Errorf("Approve(after approver device revoke) error = %v; want revoked device denial", err)
	}
}

func TestFamilyDualAdultApprovalDeniesStaleItemAtOwnerApproval(t *testing.T) {
	now := time.Date(2026, time.November, 5, 19, 0, 0, 0, time.UTC)
	store, evaluator, item, requester, approver := newFamilyDualAdultFixture(t, func() time.Time { return now })
	prepared, err := evaluator.Prepare("adult-synth-requester", familyDualAdultRequest(item, requester, approver,
		"fsyncop_00000000000000000000000000000038"), true)
	if err != nil {
		t.Fatalf("Prepare(stale item case) error = %v", err)
	}
	if _, err := store.SyncDeviceItem("adult-synth-approver", approver.ID, "fsyncop_00000000000000000000000000000039", item.ID, 1,
		"SYNTHETIC_COMPETING_TITLE", "Synthetic competing content", true); err != nil {
		t.Fatalf("SyncDeviceItem(competing owner edit) error = %v", err)
	}
	if _, err := evaluator.Approve("adult-synth-approver", prepared.ID, approver.ID, prepared.ActionSHA256, true); !errors.Is(err, ErrFamilyDeviceSyncConflict) {
		t.Errorf("Approve(stale item) error = %v; want version/digest conflict", err)
	}
}

func newFamilyDualAdultFixture(t *testing.T, now func() time.Time) (*FamilySharingStore, *FamilyDualAdultApprovalEvaluator, FamilySharingItem, FamilySharingDevice, FamilySharingDevice) {
	t.Helper()
	store := NewFamilySharingStoreWithClock(now)
	if _, err := store.CreateItem("adult-synth-requester", "SYNTHETIC_REQUESTER_ITEM", "Synthetic requester item", true); err != nil {
		t.Fatalf("CreateItem(requester compartment) error = %v", err)
	}
	item, err := store.CreateItem("adult-synth-approver", "SYNTHETIC_OWNER_ITEM", "Synthetic owner item", true)
	if err != nil {
		t.Fatalf("CreateItem(approver compartment) error = %v", err)
	}
	requester, err := store.RegisterDevice("adult-synth-requester", "Synthetic requester device", true)
	if err != nil {
		t.Fatalf("RegisterDevice(requester) error = %v", err)
	}
	approver, err := store.RegisterDevice("adult-synth-approver", "Synthetic owner device", true)
	if err != nil {
		t.Fatalf("RegisterDevice(approver) error = %v", err)
	}
	evaluator := NewFamilyDualAdultApprovalEvaluator(store, now)
	return store, evaluator, item, requester, approver
}

func familyDualAdultRequest(item FamilySharingItem, requester, approver FamilySharingDevice, operationID string) FamilyDualAdultApprovalRequest {
	return FamilyDualAdultApprovalRequest{
		ApproverAdultID: "adult-synth-approver", RequesterDeviceID: requester.ID, ApproverDeviceID: approver.ID,
		ItemCompartmentID: item.CompartmentID, OperationID: operationID, ItemID: item.ID,
		BaseVersion: item.Version, ExpectedContentSHA256: item.ContentSHA256,
		Purpose: "Review exact synthetic Passport correction", ProposedTitle: "SYNTHETIC_REVISED_TITLE",
		ProposedBody: "Synthetic corrected replacement",
	}
}
