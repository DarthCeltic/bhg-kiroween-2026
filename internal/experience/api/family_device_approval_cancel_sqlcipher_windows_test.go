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

// This covers persisted cancellation of one synthetic device-approval
// challenge. Reopened reads suppress any result payload and never replay the
// operation. The fixture identities/devices are not qualified credentials.
func TestSyntheticFamilyDeviceApprovalAPIRecoversCancelledChallengeAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-device-approval-cancel.sqlcipher")
	key := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"cancel-session-a": "adult-synth-device-cancel-a",
		"cancel-session-b": "adult-synth-device-cancel-b",
	}}
	var executeRequests int32
	firstServer := newFamilyDeviceApprovalCandidateServer(t, store, authenticator, &executeRequests)
	owner := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "cancel-session-a"}
	otherAdult := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "cancel-session-b"}
	ownerOverview := familySharingGetOverview(t, owner)
	otherOverview := familySharingGetOverview(t, otherAdult)
	if ownerOverview.AdultID == otherOverview.AdultID || ownerOverview.CompartmentID == otherOverview.CompartmentID ||
		ownerOverview.Retention != agentcontext.FamilySharingRetentionStoreCandidate ||
		ownerOverview.Recovery != agentcontext.FamilySharingRecoveryStoreCandidate {
		t.Fatalf("synthetic adult overviews = %+v / %+v; want distinct compartments and unqualified candidate labels", ownerOverview, otherOverview)
	}

	const baseTitle = "SYNTHETIC_F23_CANCEL_BASE"
	const baseBody = "Synthetic approval cancellation baseline; no real personal data."
	created := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  baseTitle,
		"body":                   baseBody,
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != ownerOverview.CompartmentID || itemEnvelope.Item.Version != 1 {
		t.Fatalf("POST synthetic baseline item = %d body %s; want version one in owner compartment", created.Code, created.Body.String())
	}
	requester := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic cancel requester")
	approver := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic cancel approver")
	if requester.ID == approver.ID || requester.CompartmentID != ownerOverview.CompartmentID || approver.CompartmentID != ownerOverview.CompartmentID {
		t.Fatalf("synthetic challenge devices = %+v / %+v; want distinct records in the bound owner compartment", requester, approver)
	}

	const operationID = "fsyncop_00000000000000000000000000000091"
	const proposedTitle = "SYNTHETIC_F23_CANCELLED_ACTION"
	const proposedBody = "This synthetic proposal must remain unexecuted after cancellation."
	prepared := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"approver_device_id":   approver.ID,
		"operation_id":         operationID,
		"item_id":              itemEnvelope.Item.ID,
		"base_version":         itemEnvelope.Item.Version,
		"title":                proposedTitle,
		"body":                 proposedBody,
		"confirm_exact_action": true,
	})
	var preparedEnvelope familyDeviceApprovalResponse
	if prepared.Code != http.StatusCreated || json.Unmarshal(prepared.Body.Bytes(), &preparedEnvelope) != nil ||
		preparedEnvelope.Approval.State != "pending" || preparedEnvelope.Approval.ActionSHA256 == "" ||
		preparedEnvelope.Approval.ExpectedContentSHA256 != itemEnvelope.Item.ContentSHA256 ||
		preparedEnvelope.Approval.Result != nil {
		t.Fatalf("POST exact approval challenge = %d body %s; want pending exact action without result", prepared.Code, prepared.Body.String())
	}
	approval := preparedEnvelope.Approval
	approvalPath := familySharingAPIPrefix + "/device-approvals/" + approval.ID
	operationPath := familySharingAPIPrefix + "/device-approvals/operations/" + operationID
	revoked := familySharingAPICall(t, owner, http.MethodPost, approvalPath+"/revoke", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"actor_device_id":      requester.ID,
		"action_sha256":        approval.ActionSHA256,
		"confirm_exact_action": true,
	})
	var revokedEnvelope familyDeviceApprovalResponse
	if revoked.Code != http.StatusOK || json.Unmarshal(revoked.Body.Bytes(), &revokedEnvelope) != nil ||
		revokedEnvelope.Approval.ID != approval.ID || revokedEnvelope.Approval.OperationID != operationID ||
		revokedEnvelope.Approval.ActionSHA256 != approval.ActionSHA256 ||
		revokedEnvelope.Approval.State != "revoked" || revokedEnvelope.Approval.RevokedAt == nil ||
		revokedEnvelope.Approval.Result != nil || strings.Contains(revoked.Body.String(), `"result":`) {
		t.Fatalf("POST exact challenge cancellation = %d body %s; want revoked exact challenge with result withheld", revoked.Code, revoked.Body.String())
	}

	deniedExecute := familySharingAPICall(t, owner, http.MethodPost, approvalPath+"/execute", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"action_sha256":        approval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if deniedExecute.Code != http.StatusGone || strings.Contains(deniedExecute.Body.String(), proposedBody) {
		t.Fatalf("POST execute cancelled action = %d body %s; want content-free 410", deniedExecute.Code, deniedExecute.Body.String())
	}
	if missing := familySharingAPICall(t, owner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/operations/"+operationID, nil); missing.Code != http.StatusNotFound {
		t.Fatalf("GET operation receipt after cancellation = %d body %s; want no operation receipt", missing.Code, missing.Body.String())
	}
	unchanged := familySharingAPICall(t, owner, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+itemEnvelope.Item.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	var unchangedEnvelope familySharingItemResponse
	if unchanged.Code != http.StatusOK || json.Unmarshal(unchanged.Body.Bytes(), &unchangedEnvelope) != nil ||
		unchangedEnvelope.Item.Version != 1 || unchangedEnvelope.Item.Title != baseTitle || unchangedEnvelope.Item.Body != baseBody ||
		atomic.LoadInt32(&executeRequests) != 1 {
		t.Fatalf("item/readback after cancellation = %d body %s, execute requests %d; want original item and no operation beyond denied attempt", unchanged.Code, unchanged.Body.String(), atomic.LoadInt32(&executeRequests))
	}

	firstServer.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store after cancellation: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector after cancellation: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, reopenedStore)
	var reopenedExecuteRequests int32
	reopenedServer := newFamilyDeviceApprovalCandidateServer(t, reopenedStore, authenticator, &reopenedExecuteRequests)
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
	reopenedOtherAdult := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: otherAdult.session}
	for _, path := range []string{approvalPath, operationPath} {
		response := familySharingAPICall(t, reopenedOwner, http.MethodGet, path, nil)
		var recovered familyDeviceApprovalResponse
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &recovered) != nil ||
			recovered.ContractVersion != agentcontext.FamilyDeviceApprovalContractVersion ||
			recovered.Approval.ID != revokedEnvelope.Approval.ID || recovered.Approval.OperationID != operationID ||
			recovered.Approval.RequesterDeviceID != requester.ID || recovered.Approval.ApproverDeviceID != approver.ID ||
			recovered.Approval.ItemID != itemEnvelope.Item.ID || recovered.Approval.BaseVersion != 1 ||
			recovered.Approval.ExpectedContentSHA256 != itemEnvelope.Item.ContentSHA256 ||
			recovered.Approval.ProposedTitle != proposedTitle || recovered.Approval.ProposedBody != proposedBody ||
			recovered.Approval.ActionSHA256 != approval.ActionSHA256 || recovered.Approval.State != "revoked" ||
			!recovered.Approval.CreatedAt.Equal(approval.CreatedAt) || !recovered.Approval.ExpiresAt.Equal(approval.ExpiresAt) ||
			recovered.Approval.RevokedAt == nil || !recovered.Approval.RevokedAt.Equal(*revokedEnvelope.Approval.RevokedAt) ||
			recovered.Approval.Result != nil || strings.Contains(response.Body.String(), `"result":`) {
			t.Fatalf("GET persisted exact challenge %s = %d body %s; want same revoked binding and no result", path, response.Code, response.Body.String())
		}
	}
	if foreign := familySharingAPICall(t, reopenedOtherAdult, http.MethodGet, operationPath, nil); foreign.Code != http.StatusNotFound ||
		strings.Contains(foreign.Body.String(), proposedBody) {
		t.Fatalf("other synthetic adult GET challenge operation = %d body %s; want content-neutral denial", foreign.Code, foreign.Body.String())
	}
	if missing := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/operations/"+operationID, nil); missing.Code != http.StatusNotFound {
		t.Fatalf("GET operation receipt after reopen = %d body %s; cancelled challenge must not produce an operation receipt", missing.Code, missing.Body.String())
	}
	reopenedItem := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+itemEnvelope.Item.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	var reopenedItemEnvelope familySharingItemResponse
	if reopenedItem.Code != http.StatusOK || json.Unmarshal(reopenedItem.Body.Bytes(), &reopenedItemEnvelope) != nil ||
		reopenedItemEnvelope.Item.Version != 1 || reopenedItemEnvelope.Item.Body != baseBody ||
		atomic.LoadInt32(&reopenedExecuteRequests) != 0 {
		t.Fatalf("read-only reopen recovery = %d body %s, execute requests %d; want original item and no rerun", reopenedItem.Code, reopenedItem.Body.String(), atomic.LoadInt32(&reopenedExecuteRequests))
	}
	if finalStatus, err := reopenedStore.Status(ctx); err != nil || finalStatus.State != "synthetic-only-unqualified" || finalStatus.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want real-data import disabled", finalStatus, err)
	}
}
