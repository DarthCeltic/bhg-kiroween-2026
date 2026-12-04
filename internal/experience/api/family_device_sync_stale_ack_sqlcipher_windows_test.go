//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This SQLCipher candidate test covers stale-batch conflict at the API boundary
// after reopen, while preserving two synthetic adults' separate compartments.
// It proves component behavior only; no backup restore or real device is used.
func TestSyntheticFamilyDeviceSyncStaleAckAfterSQLCipherReopenDoesNotChangeEitherCompartment(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-device-sync-stale-ack.sqlcipher")
	key := bytes.Repeat([]byte{0x75}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceSyncAPIStore(t, ctx, databasePath, key, false)
	assertFamilyDeviceSyncAPIStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"stale-ack-session-a": "adult-synth-stale-ack-a",
		"stale-ack-session-b": "adult-synth-stale-ack-b",
	}}
	firstServer := newFamilyDeviceSyncAPIServer(t, store, authenticator)
	adultA := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "stale-ack-session-a"}
	adultB := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "stale-ack-session-b"}
	overviewA := familySharingGetOverview(t, adultA)
	overviewB := familySharingGetOverview(t, adultB)
	if overviewA.AdultID == overviewB.AdultID || overviewA.CompartmentID == overviewB.CompartmentID {
		t.Fatalf("synthetic adult overviews = %+v / %+v; want distinct adult and compartment identities", overviewA, overviewB)
	}

	const itemATitle = "SYNTHETIC_F24_STALE_ACK_A"
	const itemABodyV1 = "Synthetic adult A item before device sync."
	createdA := familySharingAPICall(t, adultA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  itemATitle,
		"body":                   itemABodyV1,
		"confirm_synthetic_only": true,
	})
	var itemAEnvelope familySharingItemResponse
	if createdA.Code != http.StatusCreated || json.Unmarshal(createdA.Body.Bytes(), &itemAEnvelope) != nil ||
		itemAEnvelope.Item.CompartmentID != overviewA.CompartmentID || itemAEnvelope.Item.Version != 1 {
		t.Fatalf("POST adult A synthetic item = %d body %s; want version 1 in adult A's compartment", createdA.Code, createdA.Body.String())
	}
	const itemBTitle = "SYNTHETIC_F24_STALE_ACK_B"
	const itemBBody = "Synthetic adult B private item; it must not be replaced by adult A's sync."
	createdB := familySharingAPICall(t, adultB, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  itemBTitle,
		"body":                   itemBBody,
		"confirm_synthetic_only": true,
	})
	var itemBEnvelope familySharingItemResponse
	if createdB.Code != http.StatusCreated || json.Unmarshal(createdB.Body.Bytes(), &itemBEnvelope) != nil ||
		itemBEnvelope.Item.CompartmentID != overviewB.CompartmentID || itemBEnvelope.Item.CompartmentID == overviewA.CompartmentID ||
		itemBEnvelope.Item.Version != 1 {
		t.Fatalf("POST adult B synthetic item = %d body %s; want version 1 in adult B's separate compartment", createdB.Code, createdB.Body.String())
	}
	deviceA := registerFamilyDeviceSyncAPIDevice(t, adultA, "Synthetic stale-ack device A")
	deviceB := registerFamilyDeviceSyncAPIDevice(t, adultA, "Synthetic stale-ack device B")
	if deviceA.ID == deviceB.ID || deviceA.AdultID != overviewA.AdultID || deviceB.AdultID != overviewA.AdultID ||
		deviceA.CompartmentID != overviewA.CompartmentID || deviceB.CompartmentID != overviewA.CompartmentID {
		t.Fatalf("adult A devices = %+v / %+v; want distinct devices bound only to adult A's compartment", deviceA, deviceB)
	}

	staleBatchResponse := familySharingAPICall(t, adultA, http.MethodGet, familySharingAPIPrefix+"/devices/"+deviceB.ID+"/changes", nil)
	var staleBatch agentcontext.FamilyDeviceSyncBatch
	if staleBatchResponse.Code != http.StatusOK || json.Unmarshal(staleBatchResponse.Body.Bytes(), &staleBatch) != nil ||
		staleBatch.Device.AdultID != overviewA.AdultID || staleBatch.Device.ID != deviceB.ID || staleBatch.AfterCursor != 0 ||
		staleBatch.NextCursor != 1 || len(staleBatch.Events) != 1 || staleBatch.Events[0].Item.ID != itemAEnvelope.Item.ID ||
		staleBatch.Events[0].Item.Version != 1 {
		t.Fatalf("GET device B reviewed batch before concurrent sync = %d body %s; want exact cursor-0-to-1 snapshot", staleBatchResponse.Code, staleBatchResponse.Body.String())
	}

	const operationID = "fsyncop_00000000000000000000000000000075"
	const itemABodyV2 = "Synthetic adult A device update after adult B reviewed its old batch."
	syncPayload := map[string]any{
		"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":           operationID,
		"item_id":                itemAEnvelope.Item.ID,
		"base_version":           itemAEnvelope.Item.Version,
		"title":                  itemATitle,
		"body":                   itemABodyV2,
		"confirm_synthetic_only": true,
	}
	firstSync := familySharingAPICall(t, adultA, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+deviceA.ID+"/sync", syncPayload)
	var firstResult agentcontext.FamilyDeviceSyncResult
	if firstSync.Code != http.StatusOK || json.Unmarshal(firstSync.Body.Bytes(), &firstResult) != nil ||
		firstResult.Replayed || firstResult.Item.ID != itemAEnvelope.Item.ID || firstResult.Item.CompartmentID != overviewA.CompartmentID ||
		firstResult.Item.Version != 2 || firstResult.Item.Body != itemABodyV2 || firstResult.Cursor != 2 {
		t.Fatalf("POST adult A exact sync = %d body %s; want one version-2 event at cursor 2", firstSync.Code, firstSync.Body.String())
	}

	firstServer.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x75}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceSyncAPIStore(t, ctx, databasePath, reopenKey, true)
	assertFamilyDeviceSyncAPIStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	reopenedServer := newFamilyDeviceSyncAPIServer(t, reopenedStore, authenticator)
	defer reopenedServer.Close()
	reopenedA := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: adultA.session}
	reopenedB := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: adultB.session}

	beforeStaleAck := familySharingGetOverview(t, reopenedA)
	beforeStaleAckB := familySharingGetOverview(t, reopenedB)
	if beforeStaleAck.AdultID != overviewA.AdultID || beforeStaleAck.CompartmentID != overviewA.CompartmentID ||
		beforeStaleAck.SyncCursor != firstResult.Cursor || len(beforeStaleAck.Items) != 1 ||
		beforeStaleAck.Items[0].ID != itemAEnvelope.Item.ID || beforeStaleAck.Items[0].Version != 2 ||
		beforeStaleAckB.AdultID != overviewB.AdultID || beforeStaleAckB.CompartmentID != overviewB.CompartmentID ||
		len(beforeStaleAckB.Items) != 1 || beforeStaleAckB.Items[0].ID != itemBEnvelope.Item.ID ||
		beforeStaleAckB.Items[0].Version != 1 || beforeStaleAckB.Items[0].ContentSHA256 != itemBEnvelope.Item.ContentSHA256 {
		t.Fatalf("adult overviews before stale ack = %+v / %+v; want exact separate recovered compartments and records", beforeStaleAck, beforeStaleAckB)
	}
	var reviewedDeviceB *agentcontext.FamilySharingDevice
	for index := range beforeStaleAck.Devices {
		if beforeStaleAck.Devices[index].ID == deviceB.ID {
			reviewedDeviceB = &beforeStaleAck.Devices[index]
		}
	}
	if reviewedDeviceB == nil || reviewedDeviceB.Cursor != 0 {
		t.Fatalf("adult A device B after reopen = %+v; want cursor still at the reviewed before-state 0", reviewedDeviceB)
	}

	staleAck := familySharingAPICall(t, reopenedA, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+deviceB.ID+"/ack", map[string]any{
			"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
			"after_cursor":        staleBatch.AfterCursor,
			"next_cursor":         staleBatch.NextCursor,
			"batch_sha256":        staleBatch.BatchSHA256,
			"confirm_exact_batch": true,
		})
	if staleAck.Code != http.StatusConflict || strings.Contains(staleAck.Body.String(), itemABodyV2) ||
		strings.Contains(staleAck.Body.String(), itemBBody) {
		t.Fatalf("POST stale reviewed ack after reopen = %d body %s; want content-free conflict and no cursor advance", staleAck.Code, staleAck.Body.String())
	}
	afterStaleAck := familySharingGetOverview(t, reopenedA)
	if afterStaleAck.Revision != beforeStaleAck.Revision || afterStaleAck.SyncCursor != beforeStaleAck.SyncCursor {
		t.Fatalf("overview after stale ack = revision %d sync cursor %d; want unchanged revision/cursor %d/%d",
			afterStaleAck.Revision, afterStaleAck.SyncCursor, beforeStaleAck.Revision, beforeStaleAck.SyncCursor)
	}
	currentBatchResponse := familySharingAPICall(t, reopenedA, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+deviceB.ID+"/changes", nil)
	var currentBatch agentcontext.FamilyDeviceSyncBatch
	if currentBatchResponse.Code != http.StatusOK || json.Unmarshal(currentBatchResponse.Body.Bytes(), &currentBatch) != nil ||
		currentBatch.AfterCursor != 0 || currentBatch.NextCursor != 2 || len(currentBatch.Events) != 2 ||
		currentBatch.BatchSHA256 == staleBatch.BatchSHA256 || currentBatch.Events[0].Item.Version != 1 ||
		currentBatch.Events[1].OperationID != operationID || currentBatch.Events[1].Item.Version != 2 ||
		currentBatch.Events[1].Item.ContentSHA256 != firstResult.Item.ContentSHA256 {
		t.Fatalf("GET current device B changes after stale ack = %d body %s; want both exact events still pending", currentBatchResponse.Code, currentBatchResponse.Body.String())
	}
	operationEvents := 0
	for _, event := range currentBatch.Events {
		if event.OperationID == operationID {
			operationEvents++
		}
	}
	if operationEvents != 1 {
		t.Fatalf("pending events for operation %q after stale ack = %d; want one sync event", operationID, operationEvents)
	}

	replay := familySharingAPICall(t, reopenedA, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+deviceA.ID+"/sync", syncPayload)
	var replayResult agentcontext.FamilyDeviceSyncResult
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayResult) != nil ||
		!replayResult.Replayed || replayResult.Item.ID != firstResult.Item.ID || replayResult.Item.Version != firstResult.Item.Version ||
		replayResult.Item.ContentSHA256 != firstResult.Item.ContentSHA256 || replayResult.Cursor != firstResult.Cursor ||
		replayResult.Item.Body != itemABodyV2 {
		t.Fatalf("POST exact sync replay after stale ack = %d body %s; want same idempotent version-2 result", replay.Code, replay.Body.String())
	}
	afterReplay := familySharingGetOverview(t, reopenedA)
	if afterReplay.Revision != beforeStaleAck.Revision || afterReplay.SyncCursor != firstResult.Cursor || len(afterReplay.Items) != 1 ||
		afterReplay.Items[0].Version != 2 || afterReplay.Items[0].ContentSHA256 != firstResult.Item.ContentSHA256 {
		t.Fatalf("overview after exact replay = %+v; want unchanged revision, cursor, and single version-2 item", afterReplay)
	}
	postReplayBatchResponse := familySharingAPICall(t, reopenedA, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+deviceA.ID+"/changes", nil)
	var postReplayBatch agentcontext.FamilyDeviceSyncBatch
	if postReplayBatchResponse.Code != http.StatusOK || json.Unmarshal(postReplayBatchResponse.Body.Bytes(), &postReplayBatch) != nil ||
		postReplayBatch.NextCursor != firstResult.Cursor || len(postReplayBatch.Events) != 2 {
		t.Fatalf("GET device A changes after exact replay = %d body %s; want unchanged cursor and two events", postReplayBatchResponse.Code, postReplayBatchResponse.Body.String())
	}
	postReplayOperationEvents := 0
	for _, event := range postReplayBatch.Events {
		if event.OperationID == operationID {
			postReplayOperationEvents++
		}
	}
	if postReplayOperationEvents != 1 {
		t.Fatalf("device A events for operation %q after replay = %d; want one sync event", operationID, postReplayOperationEvents)
	}

	itemARead := familySharingAPICall(t, reopenedA, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+overviewA.CompartmentID+"/items/"+itemAEnvelope.Item.ID, nil)
	var itemAReadEnvelope familySharingItemResponse
	if itemARead.Code != http.StatusOK || json.Unmarshal(itemARead.Body.Bytes(), &itemAReadEnvelope) != nil ||
		itemAReadEnvelope.Item.Version != 2 || itemAReadEnvelope.Item.Body != itemABodyV2 ||
		itemAReadEnvelope.Item.ContentSHA256 != firstResult.Item.ContentSHA256 {
		t.Fatalf("GET adult A item after conflict/replay = %d body %s; want exact current version 2", itemARead.Code, itemARead.Body.String())
	}
	itemBRead := familySharingAPICall(t, reopenedB, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+overviewB.CompartmentID+"/items/"+itemBEnvelope.Item.ID, nil)
	var itemBReadEnvelope familySharingItemResponse
	if itemBRead.Code != http.StatusOK || json.Unmarshal(itemBRead.Body.Bytes(), &itemBReadEnvelope) != nil ||
		itemBReadEnvelope.Item.Version != 1 || itemBReadEnvelope.Item.Body != itemBBody ||
		itemBReadEnvelope.Item.ContentSHA256 != itemBEnvelope.Item.ContentSHA256 {
		t.Fatalf("GET adult B private item after adult A conflict/replay = %d body %s; want unchanged exact version 1", itemBRead.Code, itemBRead.Body.String())
	}
	foreignChanges := familySharingAPICall(t, reopenedB, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+deviceB.ID+"/changes", nil)
	if foreignChanges.Code != http.StatusNotFound || strings.Contains(foreignChanges.Body.String(), itemABodyV2) ||
		strings.Contains(foreignChanges.Body.String(), itemBBody) {
		t.Fatalf("GET adult A device changes as adult B = %d body %s; want content-neutral denial", foreignChanges.Code, foreignChanges.Body.String())
	}
	foreignAck := familySharingAPICall(t, reopenedB, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+deviceB.ID+"/ack", map[string]any{
			"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
			"after_cursor":        currentBatch.AfterCursor,
			"next_cursor":         currentBatch.NextCursor,
			"batch_sha256":        currentBatch.BatchSHA256,
			"confirm_exact_batch": true,
		})
	if foreignAck.Code != http.StatusNotFound || strings.Contains(foreignAck.Body.String(), itemABodyV2) ||
		strings.Contains(foreignAck.Body.String(), itemBBody) {
		t.Fatalf("POST adult A exact batch ack as adult B = %d body %s; want content-neutral denial", foreignAck.Code, foreignAck.Body.String())
	}
	finalOverviewA := familySharingGetOverview(t, reopenedA)
	var finalDeviceB *agentcontext.FamilySharingDevice
	for index := range finalOverviewA.Devices {
		if finalOverviewA.Devices[index].ID == deviceB.ID {
			finalDeviceB = &finalOverviewA.Devices[index]
		}
	}
	if finalDeviceB == nil || finalDeviceB.Cursor != 0 {
		t.Fatalf("adult A device B after foreign ack attempt = %+v; want cursor unchanged at 0", finalDeviceB)
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want synthetic-only and real-data import disabled", status, err)
	}
}
