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

// The devices and adults here are synthetic service records. The test checks
// durable scoping and replay, not possession, pairing, or another person's consent.
func TestSyntheticFamilyDeviceApprovalSiblingStaysPrivateAfterReplayAndRevokeReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-approval-sibling.sqlcipher")
	key := bytes.Repeat([]byte{0x75}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, path, key, false)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, store)
	auth := familySharingTestAuthenticator{principalBySession: map[string]string{
		"approval-sibling-owner": "adult-synth-approval-sibling-owner",
		"approval-sibling-other": "adult-synth-approval-sibling-other",
	}}
	var firstPosts int32
	server := newFamilyDeviceApprovalCandidateServer(t, store, auth, &firstPosts)
	owner := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "approval-sibling-owner"}
	other := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "approval-sibling-other"}
	ownerScope := familySharingGetOverview(t, owner)
	otherScope := familySharingGetOverview(t, other)
	if ownerScope.CompartmentID == otherScope.CompartmentID {
		t.Fatal("synthetic adults unexpectedly share a compartment")
	}
	create := func(title, body string) agentcontext.FamilySharingItem {
		t.Helper()
		response := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "title": title, "body": body,
			"confirm_synthetic_only": true,
		})
		var envelope familySharingItemResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil ||
			envelope.Item.CompartmentID != ownerScope.CompartmentID {
			t.Fatalf("create synthetic item = %d; want exact owner compartment", response.Code)
		}
		return envelope.Item
	}
	target := create("SYNTHETIC_F23_TARGET", "Synthetic target for one paired-record approval.")
	sibling := create("SYNTHETIC_F23_PRIVATE_SIBLING", "Synthetic private sibling must survive unchanged.")
	requester := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic sibling requester")
	approver := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic sibling approver")
	const operationID = "fsyncop_00000000000000000000000000000075"
	const nextTitle = "SYNTHETIC_F23_APPROVED_TARGET"
	const nextBody = "Synthetic approved target, never the private sibling."
	prepared := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id": requester.ID, "approver_device_id": approver.ID, "operation_id": operationID,
		"item_id": target.ID, "base_version": target.Version, "title": nextTitle, "body": nextBody,
		"confirm_exact_action": true,
	})
	var challenge familyDeviceApprovalResponse
	if prepared.Code != http.StatusCreated || json.Unmarshal(prepared.Body.Bytes(), &challenge) != nil ||
		challenge.Approval.State != "pending" || challenge.Approval.ItemID != target.ID ||
		challenge.Approval.ExpectedContentSHA256 != target.ContentSHA256 || challenge.Approval.ActionSHA256 == "" {
		t.Fatalf("prepare exact target approval = %d; want pending challenge", prepared.Code)
	}
	approvalPath := familySharingAPIPrefix + "/device-approvals/" + challenge.Approval.ID
	approved := familySharingAPICall(t, owner, http.MethodPost, approvalPath+"/approve", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion,
		"actor_device_id":  approver.ID, "action_sha256": challenge.Approval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"state":"approved"`) {
		t.Fatalf("approve exact target = %d; want approved challenge", approved.Code)
	}
	executePayload := map[string]any{
		"contract_version":    agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id": requester.ID, "action_sha256": challenge.Approval.ActionSHA256,
		"confirm_exact_action": true,
	}
	first := familySharingAPICall(t, owner, http.MethodPost, approvalPath+"/execute", executePayload)
	var committed familyDeviceApprovalExecutionResponse
	if first.Code != http.StatusOK || json.Unmarshal(first.Body.Bytes(), &committed) != nil ||
		committed.Result.Replayed || committed.Result.Item.ID != target.ID || committed.Result.Item.Version != 2 ||
		committed.Result.Item.Body != nextBody || atomic.LoadInt32(&firstPosts) != 1 {
		t.Fatalf("first approved execute = %d; want one target version change", first.Code)
	}
	beforeClose := familySharingGetOverview(t, owner)
	server.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x75}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, path, reopenKey, true)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, reopenedStore)
	defer func() { _ = reopenedStore.Close(); _ = reopenedConnector.Close() }()
	var reopenedPosts int32
	reopenedServer := newFamilyDeviceApprovalCandidateServer(t, reopenedStore, auth, &reopenedPosts)
	defer reopenedServer.Close()
	reopenedOwner := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: owner.session}
	reopenedOther := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: other.session}
	readItem := func(client familySharingTestClient, itemID string) (*familySharingItemResponse, int, string) {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodGet,
			familySharingAPIPrefix+"/compartments/"+ownerScope.CompartmentID+"/items/"+itemID, nil)
		var envelope familySharingItemResponse
		if response.Code == http.StatusOK && json.Unmarshal(response.Body.Bytes(), &envelope) != nil {
			t.Fatalf("decode synthetic owner item readback: %s", response.Body.String())
		}
		return &envelope, response.Code, response.Body.String()
	}
	initialSibling, status, _ := readItem(reopenedOwner, sibling.ID)
	if status != http.StatusOK || initialSibling.Item.Version != sibling.Version ||
		initialSibling.Item.ContentSHA256 != sibling.ContentSHA256 || initialSibling.Item.Body != sibling.Body {
		t.Fatalf("private sibling after full reopen = %+v, status %d; want unchanged exact item", initialSibling.Item, status)
	}
	if _, status, body := readItem(reopenedOther, sibling.ID); status != http.StatusNotFound || strings.Contains(body, sibling.Body) {
		t.Fatalf("foreign sibling read = %d; want content-neutral denial", status)
	}
	replayed := familySharingAPICall(t, reopenedOwner, http.MethodPost, approvalPath+"/execute", executePayload)
	var replayResult familyDeviceApprovalExecutionResponse
	if replayed.Code != http.StatusOK || json.Unmarshal(replayed.Body.Bytes(), &replayResult) != nil ||
		!replayResult.Result.Replayed || replayResult.Result.Cursor != committed.Result.Cursor ||
		replayResult.Result.Item.ContentSHA256 != committed.Result.Item.ContentSHA256 {
		t.Fatalf("exact consumed replay = %d; want same committed result", replayed.Code)
	}
	if afterReplay := familySharingGetOverview(t, reopenedOwner); afterReplay.Revision != beforeClose.Revision ||
		afterReplay.SyncCursor != beforeClose.SyncCursor || len(afterReplay.Items) != 2 {
		t.Fatalf("overview after consumed replay = %+v; want unchanged revision, cursor, and both items", afterReplay)
	}
	revoked := familySharingAPICall(t, reopenedOwner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+approver.ID+"/revoke", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
		})
	if revoked.Code != http.StatusOK {
		t.Fatalf("revoke approver = %d; want exact device revoked", revoked.Code)
	}
	beforeDenied := familySharingGetOverview(t, reopenedOwner)
	denied := familySharingAPICall(t, reopenedOwner, http.MethodPost, approvalPath+"/execute", executePayload)
	if denied.Code != http.StatusGone || strings.Contains(denied.Body.String(), nextBody) {
		t.Fatalf("execute after approver revoke = %d; want content-neutral denial", denied.Code)
	}
	afterDenied := familySharingGetOverview(t, reopenedOwner)
	if afterDenied.Revision != beforeDenied.Revision || afterDenied.SyncCursor != beforeDenied.SyncCursor ||
		len(afterDenied.Items) != 2 || atomic.LoadInt32(&reopenedPosts) != 2 {
		t.Fatalf("denied replay changed state: revision %d/%d cursor %d/%d items %d posts %d",
			beforeDenied.Revision, afterDenied.Revision, beforeDenied.SyncCursor, afterDenied.SyncCursor,
			len(afterDenied.Items), atomic.LoadInt32(&reopenedPosts))
	}
	lastSibling, status, _ := readItem(reopenedOwner, sibling.ID)
	if status != http.StatusOK || lastSibling.Item.ContentSHA256 != sibling.ContentSHA256 ||
		lastSibling.Item.Body != sibling.Body || lastSibling.Item.Version != sibling.Version {
		t.Fatalf("private sibling after replay and revoke = %+v, status %d; want unchanged", lastSibling.Item, status)
	}
}
