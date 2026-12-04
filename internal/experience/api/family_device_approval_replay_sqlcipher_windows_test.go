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

// This test proves exact consumed-action retries against the synthetic SQLCipher
// candidate only. The route performs a local synthetic item sync; no wake or
// provider executor is mounted, and the test identities are not real devices.
func TestSyntheticFamilyDeviceApprovalConsumedReplayAfterSQLCipherReopenDoesNotDuplicateSync(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-device-approval-replay.sqlcipher")
	key := bytes.Repeat([]byte{0x74}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, key, false)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"replay-session-owner": "adult-synth-approval-replay-owner",
		"replay-session-other": "adult-synth-approval-replay-other",
	}}
	var firstExecutePosts int32
	firstServer := newFamilyDeviceApprovalCandidateServer(t, store, authenticator, &firstExecutePosts)
	owner := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "replay-session-owner"}
	otherAdult := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "replay-session-other"}
	ownerOverview := familySharingGetOverview(t, owner)
	otherOverview := familySharingGetOverview(t, otherAdult)
	if ownerOverview.AdultID == otherOverview.AdultID || ownerOverview.CompartmentID == otherOverview.CompartmentID {
		t.Fatalf("synthetic owner/other overviews = %+v / %+v; want separate adults and compartments", ownerOverview, otherOverview)
	}

	const baseTitle = "SYNTHETIC_F23_REPLAY_BASE"
	const baseBody = "Synthetic device approval replay baseline; no real personal data."
	created := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  baseTitle,
		"body":                   baseBody,
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != ownerOverview.CompartmentID || itemEnvelope.Item.Version != 1 {
		t.Fatalf("POST synthetic baseline = %d body %s; want version 1 in the owner's compartment", created.Code, created.Body.String())
	}
	requester := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic replay requester")
	approver := registerFamilyDeviceApprovalCandidateDevice(t, owner, "Synthetic replay approver")
	if requester.ID == approver.ID || requester.CompartmentID != ownerOverview.CompartmentID || approver.CompartmentID != ownerOverview.CompartmentID {
		t.Fatalf("synthetic requester/approver = %+v / %+v; want two device records in the owner's compartment", requester, approver)
	}

	const operationID = "fsyncop_00000000000000000000000000000074"
	const proposedTitle = "SYNTHETIC_F23_REPLAY_ACTION"
	const proposedBody = "Synthetic approved action should create one sync event only."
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
		preparedEnvelope.Approval.RequesterDeviceID != requester.ID || preparedEnvelope.Approval.ApproverDeviceID != approver.ID ||
		preparedEnvelope.Approval.ItemID != itemEnvelope.Item.ID || preparedEnvelope.Approval.ExpectedContentSHA256 != itemEnvelope.Item.ContentSHA256 {
		t.Fatalf("POST exact synthetic action = %d body %s; want challenge bound to both devices and the exact item", prepared.Code, prepared.Body.String())
	}
	approval := preparedEnvelope.Approval
	approvalPath := familySharingAPIPrefix + "/device-approvals/" + approval.ID
	approved := familySharingAPICall(t, owner, http.MethodPost, approvalPath+"/approve", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"actor_device_id":      approver.ID,
		"action_sha256":        approval.ActionSHA256,
		"confirm_exact_action": true,
	})
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"state":"approved"`) {
		t.Fatalf("POST exact approval = %d body %s; want approved challenge", approved.Code, approved.Body.String())
	}
	executePayload := map[string]any{
		"contract_version":     agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id":  requester.ID,
		"action_sha256":        approval.ActionSHA256,
		"confirm_exact_action": true,
	}
	firstExecute := familySharingAPICall(t, owner, http.MethodPost, approvalPath+"/execute", executePayload)
	var firstResult familyDeviceApprovalExecutionResponse
	if firstExecute.Code != http.StatusOK || json.Unmarshal(firstExecute.Body.Bytes(), &firstResult) != nil ||
		firstResult.Result.Replayed || firstResult.Result.Item.ID != itemEnvelope.Item.ID ||
		firstResult.Result.Item.CompartmentID != ownerOverview.CompartmentID || firstResult.Result.Item.Version != 2 ||
		firstResult.Result.Item.Body != proposedBody || firstResult.Result.Cursor != 2 || atomic.LoadInt32(&firstExecutePosts) != 1 {
		t.Fatalf("POST first exact execute = %d body %s, execute posts %d; want one version-2 sync at cursor 2", firstExecute.Code, firstExecute.Body.String(), atomic.LoadInt32(&firstExecutePosts))
	}
	committedOverview := familySharingGetOverview(t, owner)
	if len(committedOverview.Items) != 1 || committedOverview.Items[0].ID != itemEnvelope.Item.ID ||
		committedOverview.Items[0].Version != 2 {
		t.Fatalf("owner overview after first execute = %+v; want one committed version-2 item", committedOverview)
	}

	firstServer.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store after first execute: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector after first execute: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x74}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceApprovalSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertFamilyDeviceApprovalCandidateStatus(t, ctx, reopenedStore)
	var retryExecutePosts int32
	reopenedServer := newFamilyDeviceApprovalCandidateServer(t, reopenedStore, authenticator, &retryExecutePosts)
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
	reopenedOther := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: otherAdult.session}
	beforeRetries := familySharingGetOverview(t, reopenedOwner)
	if beforeRetries.AdultID != ownerOverview.AdultID || beforeRetries.CompartmentID != ownerOverview.CompartmentID ||
		beforeRetries.Revision != committedOverview.Revision || len(beforeRetries.Items) != 1 || beforeRetries.Items[0].Version != 2 {
		t.Fatalf("owner overview after reopen = %+v; want the same compartment and one committed version-2 item", beforeRetries)
	}

	for attempt := 0; attempt < 2; attempt++ {
		replay := familySharingAPICall(t, reopenedOwner, http.MethodPost, approvalPath+"/execute", executePayload)
		var replayEnvelope familyDeviceApprovalExecutionResponse
		if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayEnvelope) != nil ||
			!replayEnvelope.Result.Replayed || replayEnvelope.Result.Item.ID != firstResult.Result.Item.ID ||
			replayEnvelope.Result.Item.Version != firstResult.Result.Item.Version ||
			replayEnvelope.Result.Item.ContentSHA256 != firstResult.Result.Item.ContentSHA256 ||
			replayEnvelope.Result.Cursor != firstResult.Result.Cursor || replayEnvelope.Result.Item.Body != proposedBody {
			t.Fatalf("POST exact consumed replay attempt %d = %d body %s; want same idempotent result without another sync", attempt+1, replay.Code, replay.Body.String())
		}
	}
	if got := atomic.LoadInt32(&retryExecutePosts); got != 2 {
		t.Fatalf("exact replay POST count after reopen = %d, want 2 explicit retry attempts", got)
	}
	foreignExecute := familySharingAPICall(t, reopenedOther, http.MethodPost, approvalPath+"/execute", executePayload)
	if foreignExecute.Code != http.StatusNotFound || strings.Contains(foreignExecute.Body.String(), proposedBody) ||
		strings.Contains(foreignExecute.Body.String(), proposedTitle) {
		t.Fatalf("cross-adult execute replay = %d body %s; want content-neutral denial", foreignExecute.Code, foreignExecute.Body.String())
	}
	if got := atomic.LoadInt32(&retryExecutePosts); got != 3 {
		t.Fatalf("execute POST count including cross-adult denial = %d, want two exact retries and one denied foreign attempt", got)
	}

	afterRetries := familySharingGetOverview(t, reopenedOwner)
	if afterRetries.Revision != beforeRetries.Revision || len(afterRetries.Items) != 1 ||
		afterRetries.Items[0].ID != itemEnvelope.Item.ID || afterRetries.Items[0].Version != 2 ||
		afterRetries.Items[0].ContentSHA256 != firstResult.Result.Item.ContentSHA256 {
		t.Fatalf("owner overview after retries = %+v; want unchanged revision and exact single version-2 item", afterRetries)
	}
	changes := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/changes", nil)
	var batch agentcontext.FamilyDeviceSyncBatch
	if changes.Code != http.StatusOK || json.Unmarshal(changes.Body.Bytes(), &batch) != nil ||
		batch.Device.ID != requester.ID || batch.NextCursor != firstResult.Result.Cursor || len(batch.Events) != 2 {
		t.Fatalf("GET sync changes after retries = %d body %s; want exactly two events through the single committed cursor", changes.Code, changes.Body.String())
	}
	matchingOperationEvents := 0
	for _, event := range batch.Events {
		if event.OperationID == operationID {
			matchingOperationEvents++
		}
	}
	if matchingOperationEvents != 1 {
		t.Fatalf("sync events for operation %q = %d in batch %+v; want exactly one", operationID, matchingOperationEvents, batch.Events)
	}

	ownerItemRead := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+ownerOverview.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	var currentItem familySharingItemResponse
	if ownerItemRead.Code != http.StatusOK || json.Unmarshal(ownerItemRead.Body.Bytes(), &currentItem) != nil ||
		currentItem.Item.Version != 2 || currentItem.Item.Body != proposedBody ||
		currentItem.Item.ContentSHA256 != firstResult.Result.Item.ContentSHA256 {
		t.Fatalf("GET owner item after retries = %d body %s; want unchanged single version-2 item", ownerItemRead.Code, ownerItemRead.Body.String())
	}
	foreignItemRead := familySharingAPICall(t, reopenedOther, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+ownerOverview.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	if foreignItemRead.Code != http.StatusNotFound || strings.Contains(foreignItemRead.Body.String(), proposedBody) {
		t.Fatalf("cross-adult item read after retries = %d body %s; want content-neutral denial", foreignItemRead.Code, foreignItemRead.Body.String())
	}
	beforeParticipantRevocation := familySharingGetOverview(t, reopenedOwner)
	revokedApprover := familySharingAPICall(t, reopenedOwner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+approver.ID+"/revoke", map[string]any{
			"contract_version":     agentcontext.FamilyDeviceSyncContractVersion,
			"confirm_exact_device": true,
		})
	var revokedApproverEnvelope familySharingDeviceResponse
	if revokedApprover.Code != http.StatusOK || json.Unmarshal(revokedApprover.Body.Bytes(), &revokedApproverEnvelope) != nil ||
		revokedApproverEnvelope.Device.ID != approver.ID || revokedApproverEnvelope.Device.State != "revoked" {
		t.Fatalf("POST revoke exact approver device = %d body %s; want approver device revoked after result recovery", revokedApprover.Code, revokedApprover.Body.String())
	}
	revokedReplay := familySharingAPICall(t, reopenedOwner, http.MethodPost, approvalPath+"/execute", executePayload)
	if revokedReplay.Code != http.StatusGone || strings.Contains(revokedReplay.Body.String(), proposedTitle) ||
		strings.Contains(revokedReplay.Body.String(), proposedBody) {
		t.Fatalf("POST exact consumed replay after approver revocation = %d body %s; want content-neutral device denial", revokedReplay.Code, revokedReplay.Body.String())
	}
	if got := atomic.LoadInt32(&retryExecutePosts); got != 4 {
		t.Fatalf("execute POST attempts after revoked replay = %d, want two exact retries, one foreign denial, and one revoked-device denial", got)
	}
	afterParticipantRevocation := familySharingGetOverview(t, reopenedOwner)
	var reopenedRequester, reopenedApprover *agentcontext.FamilySharingDevice
	for index := range afterParticipantRevocation.Devices {
		device := &afterParticipantRevocation.Devices[index]
		switch device.ID {
		case requester.ID:
			reopenedRequester = device
		case approver.ID:
			reopenedApprover = device
		}
	}
	if reopenedRequester == nil || reopenedRequester.State != "active" || reopenedApprover == nil || reopenedApprover.State != "revoked" ||
		afterParticipantRevocation.SyncCursor != firstResult.Result.Cursor || len(afterParticipantRevocation.Items) != 1 ||
		afterParticipantRevocation.Items[0].ID != itemEnvelope.Item.ID || afterParticipantRevocation.Items[0].Version != 2 ||
		afterParticipantRevocation.Items[0].ContentSHA256 != firstResult.Result.Item.ContentSHA256 {
		t.Fatalf("overview after revoked replay = %+v; want unchanged result/item/cursor and only approver device revoked", afterParticipantRevocation)
	}
	if afterParticipantRevocation.Revision != beforeParticipantRevocation.Revision+1 {
		t.Fatalf("revision after device revoke and denied replay = %d; want only one increment for the revoke from %d",
			afterParticipantRevocation.Revision, beforeParticipantRevocation.Revision)
	}
	recoveredReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/operations/"+operationID, nil)
	var recoveredReceiptEnvelope familyDeviceSyncOperationReceiptResponse
	if recoveredReceipt.Code != http.StatusOK || json.Unmarshal(recoveredReceipt.Body.Bytes(), &recoveredReceiptEnvelope) != nil ||
		recoveredReceiptEnvelope.Receipt.OperationID != operationID || recoveredReceiptEnvelope.Receipt.DeviceID != requester.ID ||
		recoveredReceiptEnvelope.Receipt.ItemID != itemEnvelope.Item.ID || recoveredReceiptEnvelope.Receipt.ItemVersion != 2 ||
		recoveredReceiptEnvelope.Receipt.Cursor != firstResult.Result.Cursor ||
		recoveredReceiptEnvelope.Receipt.ContentSHA256 != firstResult.Result.Item.ContentSHA256 ||
		strings.Contains(recoveredReceipt.Body.String(), proposedTitle) || strings.Contains(recoveredReceipt.Body.String(), proposedBody) {
		t.Fatalf("GET original result receipt after revoked replay = %d body %s; want same redacted persisted receipt", recoveredReceipt.Code, recoveredReceipt.Body.String())
	}
	postRevocationChanges := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+requester.ID+"/changes", nil)
	var postRevocationBatch agentcontext.FamilyDeviceSyncBatch
	if postRevocationChanges.Code != http.StatusOK || json.Unmarshal(postRevocationChanges.Body.Bytes(), &postRevocationBatch) != nil ||
		postRevocationBatch.Device.ID != requester.ID || postRevocationBatch.NextCursor != firstResult.Result.Cursor || len(postRevocationBatch.Events) != 2 {
		t.Fatalf("GET requester events after revoked replay = %d body %s; want unchanged two-event history", postRevocationChanges.Code, postRevocationChanges.Body.String())
	}
	postRevocationOperationEvents := 0
	for _, event := range postRevocationBatch.Events {
		if event.OperationID == operationID {
			postRevocationOperationEvents++
		}
	}
	if postRevocationOperationEvents != 1 {
		t.Fatalf("events for consumed operation %q after revoked replay = %d; want one retained operation event", operationID, postRevocationOperationEvents)
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want synthetic-only state and real-data import disabled", status, err)
	}
}
