//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

var errSyntheticFamilyAckResponseLost = errors.New("synthetic ACK response lost")

type familyAckPostTrackingTransport struct {
	base         http.RoundTripper
	posts        *int
	loseResponse bool
	accepted     *bool
}

func (transport familyAckPostTrackingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, "/ack") {
		(*transport.posts)++
		response, err := transport.base.RoundTrip(request)
		if err != nil || !transport.loseResponse {
			return response, err
		}
		*transport.accepted = response.StatusCode == http.StatusOK
		response.Body.Close()
		return nil, errSyntheticFamilyAckResponseLost
	}
	return transport.base.RoundTrip(request)
}

// The accepted ACK response is deliberately discarded before closing the
// handler and database. A fresh synthetic session may reconcile by GET only.
func TestSyntheticFamilyDeviceAckLostResponseRecoversByGETAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-device-ack-lost-response.sqlcipher")
	key := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceSyncAPIStore(t, ctx, path, key, false)
	assertFamilyDeviceSyncAPIStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"ack-lost-owner-first": "adult-synth-ack-lost-owner",
		"ack-lost-owner-fresh": "adult-synth-ack-lost-owner",
		"ack-lost-other-first": "adult-synth-ack-lost-other",
		"ack-lost-other-fresh": "adult-synth-ack-lost-other",
	}}
	server := newFamilyDeviceSyncAPIServer(t, store, authenticator)
	ackPosts := 0
	serviceAccepted := false
	trackAckPosts := func(client *http.Client, loseResponse bool) *http.Client {
		transport := client.Transport
		if transport == nil {
			transport = http.DefaultTransport
		}
		client.Transport = familyAckPostTrackingTransport{
			base: transport, posts: &ackPosts, loseResponse: loseResponse, accepted: &serviceAccepted,
		}
		return client
	}
	owner := familySharingTestClient{http: trackAckPosts(server.Client(), true), baseURL: server.URL, session: "ack-lost-owner-first"}
	other := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "ack-lost-other-first"}
	ownerScope := familySharingGetOverview(t, owner)
	otherScope := familySharingGetOverview(t, other)
	if ownerScope.CompartmentID == otherScope.CompartmentID || ownerScope.AdultID == otherScope.AdultID {
		t.Fatal("synthetic owner and other adult must have distinct private compartments")
	}
	const ownerBody = "Synthetic owner source event before ACK response loss."
	const revisedBody = "Synthetic exact device revision before ACK response loss."
	const siblingBody = "Synthetic other-adult sibling stays in its own compartment."
	create := func(client familySharingTestClient, title, body string) familySharingItemResponse {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion,
			"title":            title, "body": body, "confirm_synthetic_only": true,
		})
		var envelope familySharingItemResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil {
			t.Fatalf("create synthetic item = %d", response.Code)
		}
		return envelope
	}
	item := create(owner, "Synthetic ACK lost owner item", ownerBody)
	sibling := create(other, "Synthetic ACK lost sibling item", siblingBody)
	device := registerFamilyDeviceSyncAPIDevice(t, owner, "Synthetic lost-response paired device")
	const operationID = "fsyncop_00000000000000000000000000000073"
	updated := familySharingAPICall(t, owner, http.MethodPost,
		familySharingAPIPrefix+"/devices/"+device.ID+"/sync", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
			"operation_id":     operationID, "item_id": item.Item.ID, "base_version": item.Item.Version,
			"title": item.Item.Title, "body": revisedBody, "confirm_synthetic_only": true,
		})
	var revision agentcontext.FamilyDeviceSyncResult
	if updated.Code != http.StatusOK || json.Unmarshal(updated.Body.Bytes(), &revision) != nil ||
		revision.Replayed || revision.Item.ID != item.Item.ID || revision.Item.Version != 2 ||
		revision.Item.CompartmentID != ownerScope.CompartmentID || revision.Item.Body != revisedBody {
		t.Fatalf("synthetic device revision before ACK = %d", updated.Code)
	}
	changes := familySharingAPICall(t, owner, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+device.ID+"/changes", nil)
	var batch agentcontext.FamilyDeviceSyncBatch
	if changes.Code != http.StatusOK || json.Unmarshal(changes.Body.Bytes(), &batch) != nil ||
		batch.Device.ID != device.ID || batch.AfterCursor != 0 || batch.NextCursor != 2 ||
		len(batch.Events) != 2 || batch.Events[1].OperationID != operationID ||
		batch.Events[1].Item.ID != item.Item.ID || batch.Events[1].Item.Version != 2 ||
		batch.Events[1].Item.ContentSHA256 != revision.Item.ContentSHA256 {
		t.Fatalf("exact reviewed operation batch before ACK = %d", changes.Code)
	}
	ackPath := familySharingAPIPrefix + "/devices/" + device.ID + "/ack"
	ackBody, err := json.Marshal(map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"after_cursor":     batch.AfterCursor, "next_cursor": batch.NextCursor,
		"batch_sha256": batch.BatchSHA256, "confirm_exact_batch": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ackRequest, err := http.NewRequest(http.MethodPost, owner.baseURL+ackPath, bytes.NewReader(ackBody))
	if err != nil {
		t.Fatal(err)
	}
	ackRequest.Header.Set(familySyntheticSessionHeader, owner.session)
	ackRequest.Header.Set("Content-Type", "application/json")
	response, err := owner.http.Do(ackRequest)
	if response != nil {
		response.Body.Close()
	}
	if !errors.Is(err, errSyntheticFamilyAckResponseLost) || !serviceAccepted || ackPosts != 1 {
		t.Fatalf("first exact ACK response was not lost after service acceptance: accepted %v posts %d error %v", serviceAccepted, ackPosts, err)
	}
	// No status read occurs before the service and SQLCipher connection close.
	server.Close()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := connector.Close(); err != nil {
		t.Fatal(err)
	}

	reopenKey := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openFamilyDeviceSyncAPIStore(t, ctx, path, reopenKey, true)
	clear(reopenKey)
	assertFamilyDeviceSyncAPIStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened connector: %v", err)
		}
	}()
	reopenedServer := newFamilyDeviceSyncAPIServer(t, reopenedStore, authenticator)
	defer reopenedServer.Close()
	freshOwner := familySharingTestClient{http: trackAckPosts(reopenedServer.Client(), false), baseURL: reopenedServer.URL, session: "ack-lost-owner-fresh"}
	freshOther := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: "ack-lost-other-fresh"}
	readOnly := func(client familySharingTestClient, route string) familySharingAPIResponse {
		t.Helper()
		return familySharingAPICall(t, client, http.MethodGet, route, nil)
	}
	before := familySharingGetOverview(t, freshOwner)
	if before.AdultID != ownerScope.AdultID || before.CompartmentID != ownerScope.CompartmentID ||
		len(before.Devices) != 1 || before.Devices[0].ID != device.ID || before.Devices[0].Cursor != batch.NextCursor ||
		len(before.Items) != 1 || before.Items[0].ID != item.Item.ID || before.Items[0].Version != 2 ||
		before.Items[0].ContentSHA256 != revision.Item.ContentSHA256 {
		t.Fatalf("reopened exact owner/device checkpoint = %+v", before)
	}
	query := func(compartmentID string, afterCursor, nextCursor uint64, digest string) string {
		return url.Values{
			"contract_version": {agentcontext.FamilyDeviceSyncContractVersion},
			"compartment_id":   {compartmentID},
			"after_cursor":     {strconv.FormatUint(afterCursor, 10)},
			"next_cursor":      {strconv.FormatUint(nextCursor, 10)},
			"batch_sha256":     {digest},
		}.Encode()
	}
	ackGET := ackPath + "?" + query(ownerScope.CompartmentID, batch.AfterCursor, batch.NextCursor, batch.BatchSHA256)
	recoveredResponse := readOnly(freshOwner, ackGET)
	var recovered agentcontext.FamilyDeviceSyncAckResult
	if recoveredResponse.Code != http.StatusOK || recoveredResponse.Header.Get("Cache-Control") != "no-store" ||
		json.Unmarshal(recoveredResponse.Body.Bytes(), &recovered) != nil || !recovered.Replayed ||
		recovered.Receipt.AdultID != ownerScope.AdultID || recovered.Receipt.DeviceID != device.ID ||
		recovered.Receipt.CompartmentID != ownerScope.CompartmentID ||
		recovered.Receipt.AfterCursor != batch.AfterCursor || recovered.Receipt.NextCursor != batch.NextCursor ||
		recovered.Receipt.BatchSHA256 != batch.BatchSHA256 || recovered.Receipt.NoOp ||
		recovered.Receipt.AcknowledgedAt.IsZero() ||
		recovered.Device.Cursor != batch.NextCursor || strings.Contains(recoveredResponse.Body.String(), revisedBody) {
		t.Fatalf("read-only exact ACK receipt after lost response/reopen = %d", recoveredResponse.Code)
	}
	operation := readOnly(freshOwner, familySharingAPIPrefix+"/devices/"+device.ID+"/operations/"+operationID)
	var operationReceipt familyDeviceSyncOperationReceiptResponse
	if operation.Code != http.StatusOK || json.Unmarshal(operation.Body.Bytes(), &operationReceipt) != nil ||
		operationReceipt.Receipt.OperationID != operationID || operationReceipt.Receipt.DeviceID != device.ID ||
		operationReceipt.Receipt.ItemID != item.Item.ID || operationReceipt.Receipt.BaseVersion != item.Item.Version ||
		operationReceipt.Receipt.ItemVersion != 2 || operationReceipt.Receipt.Cursor != batch.NextCursor ||
		operationReceipt.Receipt.ContentSHA256 != revision.Item.ContentSHA256 ||
		strings.Contains(operation.Body.String(), revisedBody) {
		t.Fatalf("exact operation receipt after lost ACK response/reopen = %d", operation.Code)
	}
	wrongDigest := strings.Repeat("f", 64)
	if wrongDigest == batch.BatchSHA256 {
		wrongDigest = strings.Repeat("e", 64)
	}
	for name, response := range map[string]familySharingAPIResponse{
		"wrong digest":      readOnly(freshOwner, ackPath+"?"+query(ownerScope.CompartmentID, batch.AfterCursor, batch.NextCursor, wrongDigest)),
		"wrong adult":       readOnly(freshOther, ackGET),
		"wrong compartment": readOnly(freshOwner, ackPath+"?"+query(otherScope.CompartmentID, batch.AfterCursor, batch.NextCursor, batch.BatchSHA256)),
		"wrong device": readOnly(freshOwner, familySharingAPIPrefix+
			"/devices/fdevice_00000000000000000000000000000000/ack?"+
			query(ownerScope.CompartmentID, batch.AfterCursor, batch.NextCursor, batch.BatchSHA256)),
		"wrong cursor": readOnly(freshOwner, ackPath+"?"+
			query(ownerScope.CompartmentID, batch.AfterCursor+1, batch.NextCursor+1, batch.BatchSHA256)),
	} {
		if response.Code != http.StatusNotFound || response.Header.Get("Cache-Control") != "no-store" ||
			strings.Contains(response.Body.String(), revisedBody) {
			t.Errorf("%s readback = %d; want content-free no-store 404", name, response.Code)
		}
	}
	after := familySharingGetOverview(t, freshOwner)
	if after.Revision != before.Revision || after.SyncCursor != before.SyncCursor ||
		len(after.Devices) != 1 || after.Devices[0].Cursor != batch.NextCursor ||
		len(after.Items) != 1 || after.Items[0] != before.Items[0] || ackPosts != 1 {
		t.Fatalf("GET-only ACK reconciliation changed owner state or issued a second POST: before=%+v after=%+v posts=%d", before, after, ackPosts)
	}
	siblingRead := readOnly(freshOther, familySharingAPIPrefix+"/compartments/"+otherScope.CompartmentID+"/items/"+sibling.Item.ID)
	var retained familySharingItemResponse
	if siblingRead.Code != http.StatusOK || json.Unmarshal(siblingRead.Body.Bytes(), &retained) != nil ||
		retained.Item.ID != sibling.Item.ID || retained.Item.CompartmentID != otherScope.CompartmentID ||
		retained.Item.Body != siblingBody || retained.Item.ContentSHA256 != sibling.Item.ContentSHA256 {
		t.Fatalf("other adult's private sibling after ACK recovery = %d", siblingRead.Code)
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want synthetic-only with real import disabled", status, err)
	}
}
