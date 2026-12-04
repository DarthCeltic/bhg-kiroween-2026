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

// This synthetic SQLCipher API case proves that a cancelled exact challenge
// stays terminal after reopen, while a separately reviewed fresh challenge can
// proceed. The test identities and device records are not qualified accounts.
func TestSyntheticFamilyDeviceApprovalReopenRequiresFreshChallengeAfterRevoke(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-device-approval-revoked-reopen.sqlcipher")
	key := bytes.Repeat([]byte{0x76}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"fresh-challenge-session": "adult-synth-fresh-challenge",
	}}
	var initialExecutePosts int32
	firstServer := newFamilyDeviceApprovalCandidateServer(t, store, authenticator, &initialExecutePosts)
	owner := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "fresh-challenge-session"}

	created := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_F23_REVOKE_BASE",
		"body":                   "Synthetic item for challenge-reopen regression; no real data.",
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil || itemEnvelope.Item.Version != 1 {
		t.Fatalf("POST synthetic base item = %d body %s; want one version-1 candidate item", created.Code, created.Body.String())
	}
	requester := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic requester")
	approver := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic approver")
	if requester.ID == approver.ID || requester.CompartmentID != itemEnvelope.Item.CompartmentID || approver.CompartmentID != itemEnvelope.Item.CompartmentID {
		t.Fatalf("synthetic approval devices = %+v / %+v; want distinct records in the exact item compartment", requester, approver)
	}

	const oldOperationID = "fsyncop_00000000000000000000000000000076"
	const oldTitle = "SYNTHETIC_F23_CANCELLED_TITLE"
	const oldBody = "This cancelled synthetic action must never execute after reopen."
	oldPrepared := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"approver_device_id":   approver.ID,
		"operation_id":         oldOperationID,
		"item_id":              itemEnvelope.Item.ID,
		"base_version":         itemEnvelope.Item.Version,
		"title":                oldTitle,
		"body":                 oldBody,
		"confirm_exact_action": true,
	})
	var oldPreparedEnvelope familyDeviceApprovalResponse
	if oldPrepared.Code != http.StatusCreated || json.Unmarshal(oldPrepared.Body.Bytes(), &oldPreparedEnvelope) != nil ||
		oldPreparedEnvelope.Approval.State != "pending" || oldPreparedEnvelope.Approval.Result != nil {
		t.Fatalf("POST original challenge = %d body %s; want pending exact action", oldPrepared.Code, oldPrepared.Body.String())
	}
	oldApproval := oldPreparedEnvelope.Approval
	oldApprovalPath := familySharingAPIPrefix + "/device-approvals/" + oldApproval.ID
	oldReceiptPath := familySharingAPIPrefix + "/devices/" + requester.ID + "/operations/" + oldOperationID
	revoked := familySharingAPICall(t, owner, http.MethodPost, oldApprovalPath+"/revoke", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"actor_device_id":      requester.ID,
		"action_sha256":        oldApproval.ActionSHA256,
		"confirm_exact_action": true,
	})
	var revokedEnvelope familyDeviceApprovalResponse
	if revoked.Code != http.StatusOK || json.Unmarshal(revoked.Body.Bytes(), &revokedEnvelope) != nil ||
		revokedEnvelope.Approval.State != "revoked" || revokedEnvelope.Approval.Result != nil {
		t.Fatalf("POST revoke exact challenge = %d body %s; want terminal revoked state without result", revoked.Code, revoked.Body.String())
	}
	firstServer.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store after revoke: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector after revoke: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x76}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, reopenedStore)
	var reopenedExecutePosts int32
	reopenedServer := newFamilyDeviceApprovalCandidateServer(t, reopenedStore, authenticator, &reopenedExecutePosts)
	defer reopenedServer.Close()
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	reopenedOwner := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: owner.session}

	oldRetry := familySharingAPICall(t, reopenedOwner, http.MethodPost, oldApprovalPath+"/execute", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"action_sha256":        oldApproval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if oldRetry.Code != http.StatusGone || strings.Contains(oldRetry.Body.String(), oldBody) {
		t.Fatalf("POST execute old revoked challenge after reopen = %d body %s; want content-neutral terminal denial", oldRetry.Code, oldRetry.Body.String())
	}
	if receipt := familySharingAPICall(t, reopenedOwner, http.MethodGet, oldReceiptPath, nil); receipt.Code != http.StatusNotFound || strings.Contains(receipt.Body.String(), oldBody) {
		t.Fatalf("GET operation receipt for revoked challenge after reopen = %d body %s; want no receipt", receipt.Code, receipt.Body.String())
	}
	var recoveredOld familyDeviceApprovalResponse
	oldReadback := familySharingAPICall(t, reopenedOwner, http.MethodGet, oldApprovalPath, nil)
	if oldReadback.Code != http.StatusOK || json.Unmarshal(oldReadback.Body.Bytes(), &recoveredOld) != nil ||
		recoveredOld.Approval.ID != oldApproval.ID || recoveredOld.Approval.State != "revoked" || recoveredOld.Approval.Result != nil {
		t.Fatalf("GET old challenge after denied retry = %d body %s; want same revoked state and no result", oldReadback.Code, oldReadback.Body.String())
	}
	if atomic.LoadInt32(&initialExecutePosts) != 0 || atomic.LoadInt32(&reopenedExecutePosts) != 1 {
		t.Fatalf("execute POST attempts before/after reopen = %d/%d; want no pre-reopen execute and one denied stale retry", atomic.LoadInt32(&initialExecutePosts), atomic.LoadInt32(&reopenedExecutePosts))
	}

	const freshOperationID = "fsyncop_00000000000000000000000000000077"
	const freshTitle = "SYNTHETIC_F23_FRESH_TITLE"
	const freshBody = "Only this separately reviewed fresh challenge may proceed."
	freshPrepared := familySharingAPICall(t, reopenedOwner, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"approver_device_id":   approver.ID,
		"operation_id":         freshOperationID,
		"item_id":              itemEnvelope.Item.ID,
		"base_version":         itemEnvelope.Item.Version,
		"title":                freshTitle,
		"body":                 freshBody,
		"confirm_exact_action": true,
	})
	var freshPreparedEnvelope familyDeviceApprovalResponse
	if freshPrepared.Code != http.StatusCreated || json.Unmarshal(freshPrepared.Body.Bytes(), &freshPreparedEnvelope) != nil ||
		freshPreparedEnvelope.Approval.ID == oldApproval.ID || freshPreparedEnvelope.Approval.OperationID != freshOperationID ||
		freshPreparedEnvelope.Approval.ActionSHA256 == oldApproval.ActionSHA256 || freshPreparedEnvelope.Approval.State != "pending" {
		t.Fatalf("POST fresh challenge after reopen = %d body %s; want a distinct pending exact challenge", freshPrepared.Code, freshPrepared.Body.String())
	}
	freshApproval := freshPreparedEnvelope.Approval
	freshApprovalPath := familySharingAPIPrefix + "/device-approvals/" + freshApproval.ID
	approved := familySharingAPICall(t, reopenedOwner, http.MethodPost, freshApprovalPath+"/approve", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"actor_device_id":      approver.ID,
		"action_sha256":        freshApproval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"state":"approved"`) {
		t.Fatalf("POST approve fresh challenge = %d body %s; want only the fresh action approved", approved.Code, approved.Body.String())
	}
	executed := familySharingAPICall(t, reopenedOwner, http.MethodPost, freshApprovalPath+"/execute", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"action_sha256":        freshApproval.ActionSHA256,
		"confirm_exact_action": true,
	})
	var executedEnvelope familyDeviceApprovalExecutionResponse
	if executed.Code != http.StatusOK || json.Unmarshal(executed.Body.Bytes(), &executedEnvelope) != nil ||
		executedEnvelope.Result.Replayed || executedEnvelope.Result.Item.Version != 2 || executedEnvelope.Result.Item.Title != freshTitle ||
		executedEnvelope.Result.Item.Body != freshBody || atomic.LoadInt32(&reopenedExecutePosts) != 2 {
		t.Fatalf("POST execute fresh challenge = %d body %s, execute POST attempts %d; want one new version-2 result after the denied stale retry", executed.Code, executed.Body.String(), atomic.LoadInt32(&reopenedExecutePosts))
	}
	if oldReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet, oldReceiptPath, nil); oldReceipt.Code != http.StatusNotFound {
		t.Fatalf("GET old operation receipt after fresh challenge = %d body %s; want old revoked operation still receipt-free", oldReceipt.Code, oldReceipt.Body.String())
	}
	freshReceiptPath := familySharingAPIPrefix + "/devices/" + requester.ID + "/operations/" + freshOperationID
	freshReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet, freshReceiptPath, nil)
	var freshReceiptEnvelope familyDeviceSyncOperationReceiptResponse
	if freshReceipt.Code != http.StatusOK || json.Unmarshal(freshReceipt.Body.Bytes(), &freshReceiptEnvelope) != nil ||
		freshReceiptEnvelope.Receipt.OperationID != freshOperationID || freshReceiptEnvelope.Receipt.ItemID != itemEnvelope.Item.ID ||
		freshReceiptEnvelope.Receipt.ItemVersion != 2 || strings.Contains(freshReceipt.Body.String(), freshBody) {
		t.Fatalf("GET fresh operation receipt = %d body %s; want metadata-only receipt for the new action", freshReceipt.Code, freshReceipt.Body.String())
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want synthetic-only candidate with real-data import disabled", status, err)
	}
}
