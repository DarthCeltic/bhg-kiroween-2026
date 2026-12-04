package privatepersonal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestFamilyDeviceApprovalLookupByOperationSurvivesStoreReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "device-approval-recovery.db")
	now := time.Date(2026, time.November, 4, 21, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	firstStore := openSyntheticStore(t, openTestDatabase(t, path))
	first, err := newFamilySharingRepository(firstStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Overview(ctx, "adult-synth-b"); err != nil {
		t.Fatal(err)
	}
	item, err := first.CreateItem(ctx, "adult-synth-a", "SYNTHETIC_RECOVERY_BASE", "Synthetic recovery base", true)
	if err != nil {
		t.Fatal(err)
	}
	requester, err := first.RegisterDevice(ctx, "adult-synth-a", "Synthetic recovery requester", true)
	if err != nil {
		t.Fatal(err)
	}
	approver, err := first.RegisterDevice(ctx, "adult-synth-a", "Synthetic recovery approver", true)
	if err != nil {
		t.Fatal(err)
	}
	const operationID = "fsyncop_00000000000000000000000000000041"
	approval, err := first.PrepareDeviceActionApproval(ctx, "adult-synth-a", agentcontext.FamilyDeviceActionApprovalRequest{
		RequesterDeviceID: requester.ID, ApproverDeviceID: approver.ID, OperationID: operationID,
		ItemID: item.ID, BaseVersion: item.Version, Title: "SYNTHETIC_RECOVERY_NEXT", Body: "Synthetic recovery wording",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.ApproveDeviceAction(ctx, "adult-synth-a", approval.ID, approver.ID, approval.ActionSHA256, true); err != nil {
		t.Fatalf("approve exact synthetic action: %v", err)
	}
	result, err := first.ExecuteDeviceActionApproval(ctx, "adult-synth-a", approval.ID, requester.ID, approval.ActionSHA256, true)
	if err != nil || result.Item.Version != 2 || result.Replayed {
		t.Fatalf("execute exact synthetic action = %#v, %v; want one version-2 write", result, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close initial synthetic store: %v", err)
	}

	reopenedStore := openSyntheticStore(t, openTestDatabase(t, path))
	defer reopenedStore.Close()
	reopened, err := newFamilySharingRepository(reopenedStore, clock)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.ReadDeviceActionApprovalByOperation(ctx, "adult-synth-a", operationID)
	if err != nil || recovered.ID != approval.ID || recovered.ActionSHA256 != approval.ActionSHA256 || recovered.ProposedBody != approval.ProposedBody ||
		recovered.State != "consumed" || recovered.Result == nil || recovered.Result.Cursor != result.Cursor || recovered.Result.Item.ContentSHA256 != result.Item.ContentSHA256 {
		t.Fatalf("ReadDeviceActionApprovalByOperation after reopen = %#v, %v; want the exact consumed challenge and stored result", recovered, err)
	}
	if _, err := reopened.ReadDeviceActionApprovalByOperation(ctx, "adult-synth-b", operationID); !errors.Is(err, agentcontext.ErrFamilySharingNotFound) {
		t.Fatalf("ReadDeviceActionApprovalByOperation from another adult after reopen error = %v; want content-neutral not found", err)
	}
	replayed, err := reopened.ExecuteDeviceActionApproval(ctx, "adult-synth-a", approval.ID, requester.ID, approval.ActionSHA256, true)
	if err != nil || !replayed.Replayed || replayed.Cursor != result.Cursor || replayed.Item.Version != 2 {
		t.Fatalf("ExecuteDeviceActionApproval after operation lookup/reopen = %#v, %v; want the same persisted result with no new version", replayed, err)
	}
}
