//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// Synthetic device records are not proof of physical pairing or another person's consent.
func TestSyntheticFamilyPendingApprovalRevokedWithApproverDeviceAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pending-approver-device-revoked.sqlcipher")
	key := bytes.Repeat([]byte{0x8d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, path, key, false)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, store)
	auth := familySharingTestAuthenticator{principalBySession: map[string]string{
		"pending-device-first": "adult-synth-pending-device",
		"pending-device-fresh": "adult-synth-pending-device",
	}}
	var firstExecutePosts int32
	server := newFamilyDeviceApprovalCandidateServer(t, store, auth, &firstExecutePosts)
	owner := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "pending-device-first"}
	compartmentID := familySharingGetOverview(t, owner).CompartmentID
	create := func(title, body string) agentcontext.FamilySharingItem {
		t.Helper()
		response := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion,
			"title":            title, "body": body, "confirm_synthetic_only": true,
		})
		var envelope familySharingItemResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil ||
			envelope.Item.CompartmentID != compartmentID || envelope.Item.Version != 1 {
			t.Fatalf("create synthetic item = %d; want version-one item in exact owner compartment", response.Code)
		}
		return envelope.Item
	}
	target := create("SYNTHETIC_F23_PENDING_TARGET", "Synthetic pending action target.")
	sibling := create("SYNTHETIC_F23_PRIVATE_SIBLING", "Synthetic sibling stays unchanged.")
	requester := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic requester record")
	approver := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic approver record")
	if requester.ID == approver.ID || requester.CompartmentID != compartmentID || approver.CompartmentID != compartmentID {
		t.Fatal("approval device records must be distinct and bound to the target compartment")
	}

	const operationID = "fsyncop_0000000000000000000000000000008d"
	const proposedBody = "Synthetic action must never execute after approver revocation."
	prepared := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id": requester.ID, "approver_device_id": approver.ID,
		"operation_id": operationID, "item_id": target.ID, "base_version": target.Version,
		"title": "SYNTHETIC_F23_UNEXECUTED", "body": proposedBody, "confirm_exact_action": true,
	})
	var challenge familyDeviceApprovalResponse
	if prepared.Code != http.StatusCreated || json.Unmarshal(prepared.Body.Bytes(), &challenge) != nil ||
		challenge.Approval.State != "pending" || challenge.Approval.ItemID != target.ID ||
		challenge.Approval.ExpectedContentSHA256 != target.ContentSHA256 ||
		challenge.Approval.ActionSHA256 == "" || challenge.Approval.Result != nil {
		t.Fatalf("prepare exact target challenge = %d; want pending action bound to original digest", prepared.Code)
	}
	approval := challenge.Approval
	approvalPath := familySharingAPIPrefix + "/device-approvals/" + approval.ID
	operationPath := familySharingAPIPrefix + "/devices/" + requester.ID + "/operations/" + operationID

	revoked := familySharingAPICall(t, owner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+approver.ID+"/revoke", map[string]any{
			"contract_version":     agentcontext.FamilyDeviceSyncContractVersion,
			"confirm_exact_device": true,
		})
	var revokedDevice familySharingDeviceResponse
	if revoked.Code != http.StatusOK || json.Unmarshal(revoked.Body.Bytes(), &revokedDevice) != nil ||
		revokedDevice.Device.ID != approver.ID || revokedDevice.Device.State != "revoked" ||
		revokedDevice.Device.RevokedAt == nil {
		t.Fatalf("revoke exact pending approver device = %d; want revoked device receipt", revoked.Code)
	}
	if atomic.LoadInt32(&firstExecutePosts) != 0 {
		t.Fatal("no action execution POST may precede the full reopen")
	}
	server.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close first candidate store: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x8d}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, path, reopenKey, true)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, reopenedStore)
	defer func() { _ = reopenedStore.Close(); _ = reopenedConnector.Close() }()
	var reopenedExecutePosts int32
	reopenedServer := newFamilyDeviceApprovalCandidateServer(t, reopenedStore, auth, &reopenedExecutePosts)
	defer reopenedServer.Close()
	freshOwner := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: "pending-device-fresh"}
	beforeDenied := familySharingGetOverview(t, freshOwner)
	if beforeDenied.CompartmentID != compartmentID || len(beforeDenied.Items) != 2 {
		t.Fatal("fresh owner session must recover the exact compartment and both items")
	}
	foundRevokedDevice := false
	for _, device := range beforeDenied.Devices {
		if device.ID == approver.ID && device.State == "revoked" && device.RevokedAt != nil {
			foundRevokedDevice = true
		}
	}
	if !foundRevokedDevice {
		t.Fatal("fresh owner overview did not recover revoked approver device")
	}
	for _, readPath := range []string{approvalPath, familySharingAPIPrefix + "/device-approvals/operations/" + operationID} {
		readback := familySharingAPICall(t, freshOwner, http.MethodGet, readPath, nil)
		var recovered familyDeviceApprovalResponse
		if readback.Code != http.StatusOK || json.Unmarshal(readback.Body.Bytes(), &recovered) != nil ||
			recovered.Approval.ID != approval.ID || recovered.Approval.OperationID != operationID ||
			recovered.Approval.ActionSHA256 != approval.ActionSHA256 ||
			recovered.Approval.State != "revoked" || recovered.Approval.RevokedAt == nil ||
			recovered.Approval.Result != nil {
			t.Fatalf("fresh GET exact challenge = %d; want persisted revoked state without result", readback.Code)
		}
	}
	deniedApproval := familySharingAPICall(t, freshOwner, http.MethodPost, approvalPath+"/approve", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion,
		"actor_device_id":  approver.ID, "action_sha256": approval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if deniedApproval.Code != http.StatusConflict || strings.Contains(deniedApproval.Body.String(), proposedBody) {
		t.Fatalf("approve revoked pending challenge after reopen = %d; want content-neutral conflict", deniedApproval.Code)
	}
	deniedExecute := familySharingAPICall(t, freshOwner, http.MethodPost, approvalPath+"/execute", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id": requester.ID, "action_sha256": approval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if deniedExecute.Code != http.StatusGone || strings.Contains(deniedExecute.Body.String(), proposedBody) {
		t.Fatalf("execute revoked pending challenge after reopen = %d; want content-neutral terminal denial", deniedExecute.Code)
	}
	if receipt := familySharingAPICall(t, freshOwner, http.MethodGet, operationPath, nil); receipt.Code != http.StatusNotFound {
		t.Fatalf("operation receipt after denied execution = %d; want no committed operation", receipt.Code)
	}
	for _, item := range []agentcontext.FamilySharingItem{target, sibling} {
		readback := familySharingAPICall(t, freshOwner, http.MethodGet,
			familySharingAPIPrefix+"/compartments/"+compartmentID+"/items/"+item.ID, nil)
		var envelope familySharingItemResponse
		if readback.Code != http.StatusOK || json.Unmarshal(readback.Body.Bytes(), &envelope) != nil ||
			envelope.Item.Version != item.Version || envelope.Item.ContentSHA256 != item.ContentSHA256 ||
			envelope.Item.Body != item.Body {
			t.Fatalf("reopened item %s = %d; want unchanged exact content and version", item.ID, readback.Code)
		}
	}
	afterDenied := familySharingGetOverview(t, freshOwner)
	if afterDenied.Revision != beforeDenied.Revision || afterDenied.SyncCursor != beforeDenied.SyncCursor ||
		len(afterDenied.Items) != 2 || atomic.LoadInt32(&reopenedExecutePosts) != 1 {
		t.Fatalf("denied POSTs changed family state: revision %d/%d cursor %d/%d items %d execute attempts %d",
			beforeDenied.Revision, afterDenied.Revision, beforeDenied.SyncCursor, afterDenied.SyncCursor,
			len(afterDenied.Items), atomic.LoadInt32(&reopenedExecutePosts))
	}
}
