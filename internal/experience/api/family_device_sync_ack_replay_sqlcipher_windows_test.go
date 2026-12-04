//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This candidate API test proves an exact reviewed batch acknowledgement is
// recovered and replayed read-only after SQLCipher reopen. The actors, items,
// and device are synthetic; this does not qualify installed sync or pairing.
func TestSyntheticFamilyDeviceSyncAckReplayAfterSQLCipherReopenIsReadOnly(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-device-sync-ack-replay.sqlcipher")
	key := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	store, connector := openFamilyDeviceSyncAPIStore(t, ctx, databasePath, key, false)
	assertFamilyDeviceSyncAPIStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"ack-replay-session":       "adult-synth-device-sync-ack-replay",
		"ack-replay-other-session": "adult-synth-device-sync-ack-other",
	}}
	server := newFamilyDeviceSyncAPIServer(t, store, authenticator)
	owner := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "ack-replay-session"}
	overview := familySharingGetOverview(t, owner)

	const firstTitle = "SYNTHETIC_F24_ACK_REPLAY_V1"
	const firstBody = "Synthetic event reviewed before SQLCipher reopen."
	created := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  firstTitle,
		"body":                   firstBody,
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != overview.CompartmentID || itemEnvelope.Item.Version != 1 {
		t.Fatalf("POST first synthetic item = %d body %s; want version one in the exact owner compartment", created.Code, created.Body.String())
	}
	device := registerFamilyDeviceSyncAPIDevice(t, owner, "Synthetic ack replay device")

	batchResponse := familySharingAPICall(t, owner, http.MethodGet, familySharingAPIPrefix+"/devices/"+device.ID+"/changes", nil)
	var batch agentcontext.FamilyDeviceSyncBatch
	if batchResponse.Code != http.StatusOK || json.Unmarshal(batchResponse.Body.Bytes(), &batch) != nil ||
		batch.Device.ID != device.ID || batch.AfterCursor != 0 || batch.NextCursor != 1 || len(batch.Events) != 1 ||
		batch.Events[0].Item.ID != itemEnvelope.Item.ID || batch.Events[0].Item.Version != 1 ||
		batch.Events[0].Item.ContentSHA256 != itemEnvelope.Item.ContentSHA256 {
		t.Fatalf("GET first exact sync batch = %d body %s; want device-bound cursor 0-to-1 batch for the saved item", batchResponse.Code, batchResponse.Body.String())
	}
	ackPayload := map[string]any{
		"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
		"after_cursor":        batch.AfterCursor,
		"next_cursor":         batch.NextCursor,
		"batch_sha256":        batch.BatchSHA256,
		"confirm_exact_batch": true,
	}
	firstAckResponse := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/devices/"+device.ID+"/ack", ackPayload)
	var firstAck agentcontext.FamilyDeviceSyncAckResult
	if firstAckResponse.Code != http.StatusOK || json.Unmarshal(firstAckResponse.Body.Bytes(), &firstAck) != nil ||
		firstAck.Replayed || firstAck.Device.Cursor != batch.NextCursor || firstAck.Receipt.DeviceID != device.ID ||
		firstAck.Receipt.AdultID != overview.AdultID || firstAck.Receipt.CompartmentID != overview.CompartmentID ||
		firstAck.Receipt.AfterCursor != batch.AfterCursor || firstAck.Receipt.NextCursor != batch.NextCursor ||
		firstAck.Receipt.BatchSHA256 != batch.BatchSHA256 || firstAck.Receipt.NoOp {
		t.Fatalf("POST first exact batch acknowledgement = %d body %s; want one persisted cursor-1 receipt", firstAckResponse.Code, firstAckResponse.Body.String())
	}

	server.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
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
	reopenedOwner := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: owner.session}
	defer reopenedServer.Close()
	otherAdult := familySharingTestClient{
		http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: "ack-replay-other-session",
	}
	otherOverview := familySharingGetOverview(t, otherAdult)
	if otherOverview.AdultID == overview.AdultID || otherOverview.CompartmentID == overview.CompartmentID || len(otherOverview.Items) != 0 {
		t.Fatalf("second synthetic adult overview after reopen = %+v; want a distinct empty compartment", otherOverview)
	}

	beforeReplay := familySharingGetOverview(t, reopenedOwner)
	if beforeReplay.AdultID != overview.AdultID || beforeReplay.CompartmentID != overview.CompartmentID ||
		beforeReplay.SyncCursor != 1 || len(beforeReplay.Items) != 1 || beforeReplay.Items[0].ID != itemEnvelope.Item.ID ||
		beforeReplay.Items[0].Version != 1 || beforeReplay.Items[0].ContentSHA256 != itemEnvelope.Item.ContentSHA256 {
		t.Fatalf("owner overview after SQLCipher reopen = %+v; want same item, compartment, and event cursor", beforeReplay)
	}
	if len(beforeReplay.Devices) != 1 || beforeReplay.Devices[0].ID != device.ID || beforeReplay.Devices[0].Cursor != 1 {
		t.Fatalf("device checkpoint after SQLCipher reopen = %+v; want exact acknowledged cursor 1", beforeReplay.Devices)
	}

	replayedResponse := familySharingAPICall(t, reopenedOwner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack", ackPayload)
	var replayed agentcontext.FamilyDeviceSyncAckResult
	if replayedResponse.Code != http.StatusOK || json.Unmarshal(replayedResponse.Body.Bytes(), &replayed) != nil ||
		!replayed.Replayed || replayed.Device.Cursor != firstAck.Device.Cursor || replayed.Receipt.AdultID != firstAck.Receipt.AdultID ||
		replayed.Receipt.DeviceID != firstAck.Receipt.DeviceID || replayed.Receipt.CompartmentID != firstAck.Receipt.CompartmentID ||
		replayed.Receipt.AfterCursor != firstAck.Receipt.AfterCursor || replayed.Receipt.NextCursor != firstAck.Receipt.NextCursor ||
		replayed.Receipt.BatchSHA256 != firstAck.Receipt.BatchSHA256 || !replayed.Receipt.AcknowledgedAt.Equal(firstAck.Receipt.AcknowledgedAt) {
		t.Fatalf("POST exact acknowledgement replay after reopen = %d body %s; want same read-only receipt", replayedResponse.Code, replayedResponse.Body.String())
	}
	receiptQuery := url.Values{
		"contract_version": {agentcontext.FamilyDeviceSyncContractVersion},
		"compartment_id":   {overview.CompartmentID},
		"after_cursor":     {strconv.FormatUint(batch.AfterCursor, 10)},
		"next_cursor":      {strconv.FormatUint(batch.NextCursor, 10)},
		"batch_sha256":     {batch.BatchSHA256},
	}.Encode()
	beforeReceiptRead := familySharingGetOverview(t, reopenedOwner)
	receiptReadResponse := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack?"+receiptQuery, nil)
	var receiptRead agentcontext.FamilyDeviceSyncAckResult
	if receiptReadResponse.Code != http.StatusOK || receiptReadResponse.Header.Get("Cache-Control") != "no-store" ||
		json.Unmarshal(receiptReadResponse.Body.Bytes(), &receiptRead) != nil || !receiptRead.Replayed ||
		receiptRead.Receipt != firstAck.Receipt || receiptRead.Device != firstAck.Device ||
		strings.Contains(receiptReadResponse.Body.String(), firstBody) {
		t.Fatalf("GET exact acknowledgement receipt after reopen = %d body %s; want same no-store read-only receipt", receiptReadResponse.Code, receiptReadResponse.Body.String())
	}
	afterReceiptRead := familySharingGetOverview(t, reopenedOwner)
	if afterReceiptRead.Revision != beforeReceiptRead.Revision || afterReceiptRead.SyncCursor != beforeReceiptRead.SyncCursor ||
		len(afterReceiptRead.Devices) != len(beforeReceiptRead.Devices) || afterReceiptRead.Devices[0].Cursor != beforeReceiptRead.Devices[0].Cursor {
		t.Fatalf("overview after GET exact receipt = %+v; want unchanged revision and cursors", afterReceiptRead)
	}
	afterReplay := familySharingGetOverview(t, reopenedOwner)
	if afterReplay.Revision != beforeReplay.Revision || afterReplay.SyncCursor != beforeReplay.SyncCursor ||
		len(afterReplay.Items) != 1 || afterReplay.Items[0].Version != 1 || afterReplay.Devices[0].Cursor != 1 {
		t.Fatalf("overview after exact ack replay = %+v; want unchanged revision, item, event cursor, and device cursor", afterReplay)
	}

	makeReceiptQuery := func(compartmentID string, afterCursor, nextCursor uint64, digest string) string {
		return url.Values{
			"contract_version": {agentcontext.FamilyDeviceSyncContractVersion},
			"compartment_id":   {compartmentID},
			"after_cursor":     {strconv.FormatUint(afterCursor, 10)},
			"next_cursor":      {strconv.FormatUint(nextCursor, 10)},
			"batch_sha256":     {digest},
		}.Encode()
	}
	wrongDigest := strings.Repeat("0", 64)
	if wrongDigest == batch.BatchSHA256 {
		wrongDigest = strings.Repeat("1", 64)
	}
	absentReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack?"+makeReceiptQuery(overview.CompartmentID, batch.AfterCursor, batch.NextCursor, wrongDigest), nil)
	if absentReceipt.Code != http.StatusNotFound || absentReceipt.Header.Get("Cache-Control") != "no-store" ||
		strings.Contains(absentReceipt.Body.String(), firstBody) {
		t.Fatalf("GET reopened receipt with unrecorded digest = %d body %s; want content-free no-store 404", absentReceipt.Code, absentReceipt.Body.String())
	}
	wrongAdultReceipt := familySharingAPICall(t, otherAdult, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack?"+receiptQuery, nil)
	wrongDeviceReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/fdevice_00000000000000000000000000000000/ack?"+receiptQuery, nil)
	wrongCompartmentReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack?"+makeReceiptQuery("fcomp_99999999999999999999999999999999", batch.AfterCursor, batch.NextCursor, batch.BatchSHA256), nil)
	wrongCursorReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack?"+makeReceiptQuery(overview.CompartmentID, batch.AfterCursor+1, batch.NextCursor+1, batch.BatchSHA256), nil)
	for name, response := range map[string]familySharingAPIResponse{
		"wrong adult": wrongAdultReceipt, "wrong device": wrongDeviceReceipt,
		"wrong compartment": wrongCompartmentReceipt, "wrong cursor": wrongCursorReceipt,
	} {
		if response.Code != http.StatusNotFound || response.Body.String() != absentReceipt.Body.String() ||
			response.Header.Get("Cache-Control") != "no-store" || strings.Contains(response.Body.String(), firstBody) {
			t.Errorf("GET reopened receipt with %s = %d body %s; want same content-neutral no-store 404 as absent receipt", name, response.Code, response.Body.String())
		}
	}
	afterScopeChecks := familySharingGetOverview(t, reopenedOwner)
	if afterScopeChecks.Revision != afterReplay.Revision || afterScopeChecks.SyncCursor != afterReplay.SyncCursor ||
		len(afterScopeChecks.Items) != 1 || afterScopeChecks.Items[0].ID != afterReplay.Items[0].ID ||
		len(afterScopeChecks.Devices) != 1 || afterScopeChecks.Devices[0].Cursor != afterReplay.Devices[0].Cursor {
		t.Fatalf("owner overview after wrong-scope receipt queries = %+v; want no owner item/cursor/revision mutation", afterScopeChecks)
	}

	const secondTitle = "SYNTHETIC_F24_ACK_REPLAY_V2"
	const secondBody = "A later event must remain pending until its own exact batch is acknowledged."
	secondItem := familySharingAPICall(t, reopenedOwner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  secondTitle,
		"body":                   secondBody,
		"confirm_synthetic_only": true,
	})
	var secondEnvelope familySharingItemResponse
	if secondItem.Code != http.StatusCreated || json.Unmarshal(secondItem.Body.Bytes(), &secondEnvelope) != nil ||
		secondEnvelope.Item.CompartmentID != overview.CompartmentID || secondEnvelope.Item.Version != 1 {
		t.Fatalf("POST later synthetic item = %d body %s; want one item in the same private compartment", secondItem.Code, secondItem.Body.String())
	}
	// A historical exact retry remains read-only even when newer work is pending.
	beforeHistoricalReplay := familySharingGetOverview(t, reopenedOwner)
	historicalReplayResponse := familySharingAPICall(t, reopenedOwner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack", ackPayload)
	var historicalReplay agentcontext.FamilyDeviceSyncAckResult
	if historicalReplayResponse.Code != http.StatusOK || json.Unmarshal(historicalReplayResponse.Body.Bytes(), &historicalReplay) != nil ||
		!historicalReplay.Replayed || historicalReplay.Receipt.BatchSHA256 != firstAck.Receipt.BatchSHA256 ||
		historicalReplay.Device.Cursor != firstAck.Device.Cursor {
		t.Fatalf("POST prior exact ack with later event pending = %d body %s; want same read-only historical receipt", historicalReplayResponse.Code, historicalReplayResponse.Body.String())
	}
	afterHistoricalReplay := familySharingGetOverview(t, reopenedOwner)
	if afterHistoricalReplay.Revision != beforeHistoricalReplay.Revision || afterHistoricalReplay.Devices[0].Cursor != 1 ||
		afterHistoricalReplay.SyncCursor != 2 {
		t.Fatalf("overview after historical ack replay = %+v; want no revision/cursor mutation and the later event retained", afterHistoricalReplay)
	}

	currentBatchResponse := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/changes", nil)
	var currentBatch agentcontext.FamilyDeviceSyncBatch
	if currentBatchResponse.Code != http.StatusOK || json.Unmarshal(currentBatchResponse.Body.Bytes(), &currentBatch) != nil ||
		currentBatch.AfterCursor != 1 || currentBatch.NextCursor != 2 || len(currentBatch.Events) != 1 ||
		currentBatch.Events[0].Item.ID != secondEnvelope.Item.ID || currentBatch.Events[0].Item.ContentSHA256 != secondEnvelope.Item.ContentSHA256 {
		t.Fatalf("GET pending exact batch after reopen = %d body %s; want only the later cursor-2 item", currentBatchResponse.Code, currentBatchResponse.Body.String())
	}
	changedDigest := strings.Repeat("0", 64)
	if changedDigest == currentBatch.BatchSHA256 {
		changedDigest = strings.Repeat("1", 64)
	}
	changedBatchAck := familySharingAPICall(t, reopenedOwner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack", map[string]any{
			"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
			"after_cursor":        currentBatch.AfterCursor,
			"next_cursor":         currentBatch.NextCursor,
			"batch_sha256":        changedDigest,
			"confirm_exact_batch": true,
		})
	if changedBatchAck.Code != http.StatusConflict || strings.Contains(changedBatchAck.Body.String(), secondBody) {
		t.Fatalf("POST changed-batch acknowledgement = %d body %s; want content-free conflict", changedBatchAck.Code, changedBatchAck.Body.String())
	}
	afterChangedBatch := familySharingGetOverview(t, reopenedOwner)
	if afterChangedBatch.Revision != afterHistoricalReplay.Revision || afterChangedBatch.Devices[0].Cursor != 1 ||
		afterChangedBatch.SyncCursor != 2 {
		t.Fatalf("overview after changed batch denial = %+v; want unchanged revision/cursors", afterChangedBatch)
	}
	stillPendingResponse := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/changes", nil)
	var stillPending agentcontext.FamilyDeviceSyncBatch
	if stillPendingResponse.Code != http.StatusOK || json.Unmarshal(stillPendingResponse.Body.Bytes(), &stillPending) != nil ||
		stillPending.BatchSHA256 != currentBatch.BatchSHA256 || len(stillPending.Events) != 1 ||
		stillPending.Events[0].Item.ID != secondEnvelope.Item.ID {
		t.Fatalf("GET batch after changed-digest denial = %d body %s; want identical unconsumed event and digest", stillPendingResponse.Code, stillPendingResponse.Body.String())
	}

	finalAckResponse := familySharingAPICall(t, reopenedOwner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+device.ID+"/ack", map[string]any{
			"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
			"after_cursor":        currentBatch.AfterCursor,
			"next_cursor":         currentBatch.NextCursor,
			"batch_sha256":        currentBatch.BatchSHA256,
			"confirm_exact_batch": true,
		})
	var finalAck agentcontext.FamilyDeviceSyncAckResult
	if finalAckResponse.Code != http.StatusOK || json.Unmarshal(finalAckResponse.Body.Bytes(), &finalAck) != nil ||
		finalAck.Replayed || finalAck.Device.Cursor != currentBatch.NextCursor || finalAck.Receipt.BatchSHA256 != currentBatch.BatchSHA256 {
		t.Fatalf("POST exact current batch after denied mutation = %d body %s; want one cursor advance to 2", finalAckResponse.Code, finalAckResponse.Body.String())
	}
	finalBatchResponse := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/changes", nil)
	var finalBatch agentcontext.FamilyDeviceSyncBatch
	if finalBatchResponse.Code != http.StatusOK || json.Unmarshal(finalBatchResponse.Body.Bytes(), &finalBatch) != nil ||
		finalBatch.AfterCursor != 2 || finalBatch.NextCursor != 2 || len(finalBatch.Events) != 0 {
		t.Fatalf("GET changes after exact current ack = %d body %s; want empty cursor-2 batch and no duplicate event", finalBatchResponse.Code, finalBatchResponse.Body.String())
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("candidate status after ack recovery = %+v, error %v; want synthetic-only with real-data import disabled", status, err)
	}
}
