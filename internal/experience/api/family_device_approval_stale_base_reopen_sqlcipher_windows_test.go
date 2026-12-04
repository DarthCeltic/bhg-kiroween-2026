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

// A pending challenge is durable metadata, not a promise that its reviewed
// base is still current. This synthetic SQLCipher API case advances the item
// while the challenge is pending, reopens the store, and proves the stale
// challenge stays unusable until a separate current-version challenge is made.
func TestSyntheticFamilyDeviceApprovalStaleBaseAfterSQLCipherReopenRequiresFreshChallenge(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-device-approval-stale-base.sqlcipher")
	key := bytes.Repeat([]byte{0x79}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"stale-base-owner-session": "adult-synth-stale-base-owner",
	}}
	var firstExecutePosts int32
	firstServer := newFamilyDeviceApprovalCandidateServer(t, store, authenticator, &firstExecutePosts)
	defer firstServer.Close()
	owner := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "stale-base-owner-session"}
	ownerOverview := familySharingGetOverview(t, owner)

	created := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_F23_STALE_BASE_TITLE_V1",
		"body":                   "Synthetic initial item version; no real data.",
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != ownerOverview.CompartmentID || itemEnvelope.Item.Version != 1 {
		t.Fatalf("POST synthetic base item = %d body %s; want version one in the owner compartment", created.Code, created.Body.String())
	}
	requester := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic stale-base requester")
	approver := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic stale-base approver")
	if requester.ID == approver.ID || requester.CompartmentID != ownerOverview.CompartmentID || approver.CompartmentID != ownerOverview.CompartmentID {
		t.Fatalf("synthetic device records = %+v / %+v; want two distinct records in the owner's compartment", requester, approver)
	}

	const oldOperationID = "fsyncop_000000000000000000000000000000a1"
	const oldProposedBody = "Synthetic action bound to version one must become stale."
	oldPrepared := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"approver_device_id":   approver.ID,
		"operation_id":         oldOperationID,
		"item_id":              itemEnvelope.Item.ID,
		"base_version":         itemEnvelope.Item.Version,
		"title":                "SYNTHETIC_F23_STALE_ACTION",
		"body":                 oldProposedBody,
		"confirm_exact_action": true,
	})
	var oldPreparedEnvelope familyDeviceApprovalResponse
	if oldPrepared.Code != http.StatusCreated || json.Unmarshal(oldPrepared.Body.Bytes(), &oldPreparedEnvelope) != nil ||
		oldPreparedEnvelope.Approval.State != "pending" || oldPreparedEnvelope.Approval.BaseVersion != 1 ||
		oldPreparedEnvelope.Approval.ExpectedContentSHA256 != itemEnvelope.Item.ContentSHA256 ||
		oldPreparedEnvelope.Approval.ActionSHA256 == "" || oldPreparedEnvelope.Approval.Result != nil {
		t.Fatalf("POST pending exact challenge = %d body %s; want version-one action binding without result", oldPrepared.Code, oldPrepared.Body.String())
	}
	oldApproval := oldPreparedEnvelope.Approval

	const baseAdvanceOperationID = "fsyncop_000000000000000000000000000000a2"
	const advancedBody = "Synthetic version two written while the old challenge is pending."
	advanced := familySharingAPICall(t, owner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/sync", map[string]any{
			"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
			"operation_id":           baseAdvanceOperationID,
			"item_id":                itemEnvelope.Item.ID,
			"base_version":           itemEnvelope.Item.Version,
			"title":                  "SYNTHETIC_F23_STALE_BASE_TITLE_V2",
			"body":                   advancedBody,
			"confirm_synthetic_only": true,
		})
	var advancedResult agentcontext.FamilyDeviceSyncResult
	if advanced.Code != http.StatusOK || json.Unmarshal(advanced.Body.Bytes(), &advancedResult) != nil ||
		advancedResult.Item.ID != itemEnvelope.Item.ID || advancedResult.Item.CompartmentID != ownerOverview.CompartmentID ||
		advancedResult.Item.Version != 2 || advancedResult.Item.Body != advancedBody ||
		advancedResult.Item.ContentSHA256 == itemEnvelope.Item.ContentSHA256 {
		t.Fatalf("POST synthetic base advance = %d body %s; want the same item at version two with a changed digest", advanced.Code, advanced.Body.String())
	}

	firstServer.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x79}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, reopenedStore)
	var reopenedExecutePosts int32
	reopenedServer := newFamilyDeviceApprovalCandidateServer(t, reopenedStore, authenticator, &reopenedExecutePosts)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	defer reopenedServer.Close()
	reopenedOwner := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: owner.session}

	oldApprovalPath := familySharingAPIPrefix + "/device-approvals/" + oldApproval.ID
	oldRead := familySharingAPICall(t, reopenedOwner, http.MethodGet, oldApprovalPath, nil)
	var oldReadEnvelope familyDeviceApprovalResponse
	if oldRead.Code != http.StatusOK || oldRead.Header.Get("Cache-Control") != "no-store" ||
		json.Unmarshal(oldRead.Body.Bytes(), &oldReadEnvelope) != nil || oldReadEnvelope.Approval.ID != oldApproval.ID ||
		oldReadEnvelope.Approval.State != "pending" || oldReadEnvelope.Approval.BaseVersion != 1 ||
		oldReadEnvelope.Approval.ExpectedContentSHA256 != itemEnvelope.Item.ContentSHA256 ||
		oldReadEnvelope.Approval.ActionSHA256 != oldApproval.ActionSHA256 || oldReadEnvelope.Approval.Result != nil {
		t.Fatalf("GET old challenge after reopen = %d body %s; want exact pending version-one reference", oldRead.Code, oldRead.Body.String())
	}
	beforeStaleApprove := familySharingGetOverview(t, reopenedOwner)
	staleApprove := familySharingAPICall(t, reopenedOwner, http.MethodPost, oldApprovalPath+"/approve", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"actor_device_id":      approver.ID,
		"action_sha256":        oldApproval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if staleApprove.Code != http.StatusConflict || strings.Contains(staleApprove.Body.String(), oldProposedBody) ||
		atomic.LoadInt32(&reopenedExecutePosts) != 0 {
		t.Fatalf("POST old challenge approval after item advance = %d body %s, execute posts %d; want stale conflict and no execution", staleApprove.Code, staleApprove.Body.String(), atomic.LoadInt32(&reopenedExecutePosts))
	}
	afterStaleApprove := familySharingGetOverview(t, reopenedOwner)
	if afterStaleApprove.Revision != beforeStaleApprove.Revision {
		t.Fatalf("owner revision changed after stale approval was denied: before %d after %d", beforeStaleApprove.Revision, afterStaleApprove.Revision)
	}
	oldOperationReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/operations/"+oldOperationID, nil)
	if oldOperationReceipt.Code != http.StatusNotFound || strings.Contains(oldOperationReceipt.Body.String(), oldProposedBody) {
		t.Fatalf("GET old challenge operation receipt = %d body %s; want content-neutral absence", oldOperationReceipt.Code, oldOperationReceipt.Body.String())
	}

	currentItemRead := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+ownerOverview.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	var currentItemEnvelope familySharingItemResponse
	if currentItemRead.Code != http.StatusOK || json.Unmarshal(currentItemRead.Body.Bytes(), &currentItemEnvelope) != nil ||
		currentItemEnvelope.Item.Version != 2 || currentItemEnvelope.Item.Body != advancedBody ||
		currentItemEnvelope.Item.ContentSHA256 != advancedResult.Item.ContentSHA256 {
		t.Fatalf("GET exact current item after reopen = %d body %s; want unchanged version-two base", currentItemRead.Code, currentItemRead.Body.String())
	}

	const freshOperationID = "fsyncop_000000000000000000000000000000a3"
	const freshTitle = "SYNTHETIC_F23_FRESH_CHALLENGE_TITLE"
	const freshBody = "Freshly reviewed synthetic action bound to current version two."
	freshPrepared := familySharingAPICall(t, reopenedOwner, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"approver_device_id":   approver.ID,
		"operation_id":         freshOperationID,
		"item_id":              currentItemEnvelope.Item.ID,
		"base_version":         currentItemEnvelope.Item.Version,
		"title":                freshTitle,
		"body":                 freshBody,
		"confirm_exact_action": true,
	})
	var freshPreparedEnvelope familyDeviceApprovalResponse
	if freshPrepared.Code != http.StatusCreated || json.Unmarshal(freshPrepared.Body.Bytes(), &freshPreparedEnvelope) != nil ||
		freshPreparedEnvelope.Approval.ID == oldApproval.ID || freshPreparedEnvelope.Approval.State != "pending" ||
		freshPreparedEnvelope.Approval.OperationID != freshOperationID || freshPreparedEnvelope.Approval.BaseVersion != 2 ||
		freshPreparedEnvelope.Approval.ExpectedContentSHA256 != currentItemEnvelope.Item.ContentSHA256 ||
		freshPreparedEnvelope.Approval.ActionSHA256 == oldApproval.ActionSHA256 {
		t.Fatalf("POST fresh exact challenge = %d body %s; want distinct action bound to current version-two digest", freshPrepared.Code, freshPrepared.Body.String())
	}
	freshApproval := freshPreparedEnvelope.Approval
	approved := familySharingAPICall(t, reopenedOwner, http.MethodPost,
		familySharingAPIPrefix+"/device-approvals/"+freshApproval.ID+"/approve", map[string]any{
			"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
			"actor_device_id":      approver.ID,
			"action_sha256":        freshApproval.ActionSHA256,
			"confirm_exact_action": true,
		})
	var approvedEnvelope familyDeviceApprovalResponse
	if approved.Code != http.StatusOK || json.Unmarshal(approved.Body.Bytes(), &approvedEnvelope) != nil ||
		approvedEnvelope.Approval.ID != freshApproval.ID || approvedEnvelope.Approval.State != "approved" {
		t.Fatalf("POST approval for fresh challenge = %d body %s; want exact current action approved", approved.Code, approved.Body.String())
	}
	executed := familySharingAPICall(t, reopenedOwner, http.MethodPost,
		familySharingAPIPrefix+"/device-approvals/"+freshApproval.ID+"/execute", map[string]any{
			"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
			"requester_device_id":  requester.ID,
			"action_sha256":        freshApproval.ActionSHA256,
			"confirm_exact_action": true,
		})
	var executedEnvelope familyDeviceApprovalExecutionResponse
	if executed.Code != http.StatusOK || json.Unmarshal(executed.Body.Bytes(), &executedEnvelope) != nil ||
		executedEnvelope.Result.Replayed || executedEnvelope.Result.Item.ID != itemEnvelope.Item.ID ||
		executedEnvelope.Result.Item.Version != 3 || executedEnvelope.Result.Item.Title != freshTitle ||
		executedEnvelope.Result.Item.Body != freshBody || atomic.LoadInt32(&reopenedExecutePosts) != 1 {
		t.Fatalf("POST execute fresh challenge = %d body %s, execute posts %d; want one version-three action", executed.Code, executed.Body.String(), atomic.LoadInt32(&reopenedExecutePosts))
	}
	oldReceiptAfterFresh := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/operations/"+oldOperationID, nil)
	if oldReceiptAfterFresh.Code != http.StatusNotFound || strings.Contains(oldReceiptAfterFresh.Body.String(), oldProposedBody) {
		t.Fatalf("GET stale operation receipt after fresh action = %d body %s; stale action must remain unexecuted", oldReceiptAfterFresh.Code, oldReceiptAfterFresh.Body.String())
	}
	finalOverview := familySharingGetOverview(t, reopenedOwner)
	if finalOverview.Revision != beforeStaleApprove.Revision+4 || len(finalOverview.Items) != 1 ||
		finalOverview.Items[0].Version != 3 || finalOverview.Items[0].Title != freshTitle ||
		finalOverview.Items[0].ContentSHA256 != executedEnvelope.Result.Item.ContentSHA256 {
		t.Fatalf("final overview after fresh challenge = %+v; want only fresh prepare/approve/execute transitions and version three", finalOverview)
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want synthetic-only with real-data import disabled", status, err)
	}
}
