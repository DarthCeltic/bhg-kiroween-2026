package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestFamilyDeviceSyncAckReceiptGETIsExactScopedAndReadOnly(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"ack-receipt-session-a": "adult-synth-ack-receipt-a",
		"ack-receipt-session-b": "adult-synth-ack-receipt-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "ack-receipt-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "ack-receipt-session-b"}
	owner := familySharingGetOverview(t, clientA)

	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_ACK_RECEIPT_ITEM",
		"body":                   "Synthetic item content is not returned by the receipt endpoint.",
		"confirm_synthetic_only": true,
	})
	var item familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &item) != nil {
		t.Fatalf("POST synthetic item = %d body=%s; want 201", created.Code, created.Body.String())
	}
	register := func(label string) agentcontext.FamilySharingDevice {
		t.Helper()
		response := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
			"label":            label, "confirm_synthetic_only": true,
		})
		var envelope familySharingDeviceResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil {
			t.Fatalf("POST synthetic device = %d body=%s; want 201", response.Code, response.Body.String())
		}
		return envelope.Device
	}
	deviceA := register("Synthetic exact receipt reader")
	deviceWithoutReceipt := register("Synthetic device without receipt")
	batchResponse := familySharingAPICall(t, clientA, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+deviceA.ID+"/changes", nil)
	var batch agentcontext.FamilyDeviceSyncBatch
	if batchResponse.Code != http.StatusOK || json.Unmarshal(batchResponse.Body.Bytes(), &batch) != nil ||
		batch.Device.ID != deviceA.ID || batch.NextCursor != 1 || len(batch.Events) != 1 || batch.Events[0].Item.ID != item.Item.ID {
		t.Fatalf("GET exact changes = %d body=%s; want one event for the selected device", batchResponse.Code, batchResponse.Body.String())
	}

	query := func(compartmentID string, afterCursor, nextCursor uint64, digest string) string {
		t.Helper()
		values := url.Values{
			"contract_version": {agentcontext.FamilyDeviceSyncContractVersion},
			"compartment_id":   {compartmentID},
			"after_cursor":     {strconv.FormatUint(afterCursor, 10)},
			"next_cursor":      {strconv.FormatUint(nextCursor, 10)},
			"batch_sha256":     {digest},
		}
		return values.Encode()
	}
	receiptPath := familySharingAPIPrefix + "/devices/" + deviceA.ID + "/ack"
	exactQuery := query(owner.CompartmentID, batch.AfterCursor, batch.NextCursor, batch.BatchSHA256)
	missing := familySharingAPICall(t, clientA, http.MethodGet, receiptPath+"?"+exactQuery, nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("GET receipt before acknowledgement = %d body=%s; want content-neutral 404", missing.Code, missing.Body.String())
	}

	acknowledged := familySharingAPICall(t, clientA, http.MethodPost, receiptPath, map[string]any{
		"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
		"after_cursor":        batch.AfterCursor,
		"next_cursor":         batch.NextCursor,
		"batch_sha256":        batch.BatchSHA256,
		"confirm_exact_batch": true,
	})
	var first agentcontext.FamilyDeviceSyncAckResult
	if acknowledged.Code != http.StatusOK || json.Unmarshal(acknowledged.Body.Bytes(), &first) != nil || first.Replayed {
		t.Fatalf("POST exact acknowledgement = %d body=%s; want first persisted receipt", acknowledged.Code, acknowledged.Body.String())
	}
	beforeRead := store.SnapshotState()

	read := familySharingAPICall(t, clientA, http.MethodGet, receiptPath+"?"+exactQuery, nil)
	var recovered agentcontext.FamilyDeviceSyncAckResult
	if read.Code != http.StatusOK || read.Header.Get("Cache-Control") != "no-store" || json.Unmarshal(read.Body.Bytes(), &recovered) != nil ||
		!recovered.Replayed || recovered.Device != first.Device || recovered.Receipt != first.Receipt ||
		strings.Contains(read.Body.String(), item.Item.Body) {
		t.Fatalf("GET exact receipt = %d headers=%v body=%s; want no-store redacted exact receipt", read.Code, read.Header, read.Body.String())
	}
	if afterRead := store.SnapshotState(); !reflect.DeepEqual(afterRead, beforeRead) {
		t.Fatalf("store snapshot changed during receipt GET:\nbefore=%#v\nafter=%#v", beforeRead, afterRead)
	}

	wrongDigest := strings.Repeat("f", 64)
	if wrongDigest == batch.BatchSHA256 {
		wrongDigest = strings.Repeat("e", 64)
	}
	wrongAdult := familySharingAPICall(t, clientB, http.MethodGet, receiptPath+"?"+exactQuery, nil)
	wrongDevice := familySharingAPICall(t, clientA, http.MethodGet,
		familySharingAPIPrefix+"/devices/fdevice_00000000000000000000000000000000/ack?"+exactQuery, nil)
	wrongDigestRead := familySharingAPICall(t, clientA, http.MethodGet,
		receiptPath+"?"+query(owner.CompartmentID, batch.AfterCursor, batch.NextCursor, wrongDigest), nil)
	wrongCompartmentRead := familySharingAPICall(t, clientA, http.MethodGet,
		receiptPath+"?"+query("fcomp_99999999999999999999999999999999", batch.AfterCursor, batch.NextCursor, batch.BatchSHA256), nil)
	absentDeviceRead := familySharingAPICall(t, clientA, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+deviceWithoutReceipt.ID+"/ack?"+exactQuery, nil)
	for name, response := range map[string]familySharingAPIResponse{
		"wrong adult": wrongAdult, "wrong device": wrongDevice, "wrong digest": wrongDigestRead,
		"wrong compartment": wrongCompartmentRead, "absent receipt": absentDeviceRead,
	} {
		if response.Code != http.StatusNotFound || response.Body.String() != missing.Body.String() || response.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("GET receipt with %s = %d body=%s; want same content-neutral no-store 404 as absent receipt", name, response.Code, response.Body.String())
		}
	}
	malformedQuery := familySharingAPICall(t, clientA, http.MethodGet, receiptPath+"?"+exactQuery+"&unexpected=1", nil)
	if malformedQuery.Code != http.StatusBadRequest {
		t.Errorf("GET receipt with unknown query field = %d body=%s; want 400", malformedQuery.Code, malformedQuery.Body.String())
	}

	revoked := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
	})
	if revoked.Code != http.StatusOK {
		t.Fatalf("POST revoke device = %d body=%s; want 200", revoked.Code, revoked.Body.String())
	}
	revokedRead := familySharingAPICall(t, clientA, http.MethodGet, receiptPath+"?"+exactQuery, nil)
	if revokedRead.Code != http.StatusGone || strings.Contains(revokedRead.Body.String(), item.Item.Body) {
		t.Fatalf("GET receipt after device revoke = %d body=%s; want content-free 410", revokedRead.Code, revokedRead.Body.String())
	}
}
