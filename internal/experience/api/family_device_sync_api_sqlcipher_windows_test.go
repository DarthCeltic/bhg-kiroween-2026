//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This API/store test uses only test identities and synthetic device records.
// It does not establish a real device credential or expiry policy.
func TestSyntheticFamilyDeviceSyncAPIReopensRedactedReceiptAndRevokedDenial(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-device-sync-api.sqlcipher")
	key := bytes.Repeat([]byte{0x79}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceSyncAPIStore(t, ctx, databasePath, key, false)
	assertFamilyDeviceSyncAPIStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"sync-session-a": "adult-synth-device-sync-a",
		"sync-session-b": "adult-synth-device-sync-b",
	}}
	firstServer := newFamilyDeviceSyncAPIServer(t, store, authenticator)
	owner := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "sync-session-a"}
	otherAdult := familySharingTestClient{http: firstServer.Client(), baseURL: firstServer.URL, session: "sync-session-b"}
	ownerOverview := familySharingGetOverview(t, owner)
	otherOverview := familySharingGetOverview(t, otherAdult)
	if ownerOverview.AdultID == otherOverview.AdultID || ownerOverview.CompartmentID == otherOverview.CompartmentID ||
		ownerOverview.Retention != agentcontext.FamilySharingRetentionStoreCandidate ||
		ownerOverview.Recovery != agentcontext.FamilySharingRecoveryStoreCandidate ||
		ownerOverview.DevicePairing != agentcontext.FamilySharingDevicePairingStatus {
		t.Fatalf("synthetic adult overviews = %+v / %+v; want distinct compartments and unqualified candidate state", ownerOverview, otherOverview)
	}

	const baseTitle = "SYNTHETIC_F24_SYNC_BASE"
	const baseBody = "Synthetic F24 device-sync base; no real personal data."
	created := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  baseTitle,
		"body":                   baseBody,
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != ownerOverview.CompartmentID || itemEnvelope.Item.Version != 1 {
		t.Fatalf("POST synthetic base item = %d body %s; want version 1 in exact owner compartment", created.Code, created.Body.String())
	}
	deviceA := registerFamilyDeviceSyncAPIDevice(t, owner, "Synthetic device A")
	deviceB := registerFamilyDeviceSyncAPIDevice(t, owner, "Synthetic device B")
	if deviceA.ID == deviceB.ID || deviceA.CompartmentID != ownerOverview.CompartmentID ||
		deviceB.CompartmentID != ownerOverview.CompartmentID || deviceA.AdultID != ownerOverview.AdultID || deviceB.AdultID != ownerOverview.AdultID {
		t.Fatalf("device records = %+v / %+v; want distinct devices bound to the owner compartment", deviceA, deviceB)
	}

	const operationID = "fsyncop_00000000000000000000000000000081"
	const changedTitle = "SYNTHETIC_F24_SYNC_VERSION_TWO"
	const changedBody = "Synthetic exact device update, retained only in the candidate store."
	updated := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA.ID+"/sync", map[string]any{
		"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":           operationID,
		"item_id":                itemEnvelope.Item.ID,
		"base_version":           itemEnvelope.Item.Version,
		"title":                  changedTitle,
		"body":                   changedBody,
		"confirm_synthetic_only": true,
	})
	var updateResult agentcontext.FamilyDeviceSyncResult
	if updated.Code != http.StatusOK || json.Unmarshal(updated.Body.Bytes(), &updateResult) != nil ||
		updateResult.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion || updateResult.Item.ID != itemEnvelope.Item.ID ||
		updateResult.Item.CompartmentID != ownerOverview.CompartmentID || updateResult.Item.Version != 2 ||
		updateResult.Item.Title != changedTitle || updateResult.Item.Body != changedBody || updateResult.Cursor != 2 || updateResult.Replayed {
		t.Fatalf("POST exact synthetic device sync = %d body %s; want one version-2 write at cursor 2", updated.Code, updated.Body.String())
	}
	stale := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceB.ID+"/sync", map[string]any{
		"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":           "fsyncop_00000000000000000000000000000082",
		"item_id":                itemEnvelope.Item.ID,
		"base_version":           1,
		"title":                  "SYNTHETIC_STALE_DEVICE_TITLE",
		"body":                   "Must remain blocked as stale offline data.",
		"confirm_synthetic_only": true,
	})
	if stale.Code != http.StatusConflict || strings.Contains(stale.Body.String(), "Must remain blocked as stale offline data.") {
		t.Fatalf("POST stale device sync = %d body %s; want content-free conflict", stale.Code, stale.Body.String())
	}
	batchAResponse := familySharingAPICall(t, owner, http.MethodGet, familySharingAPIPrefix+"/devices/"+deviceA.ID+"/changes", nil)
	var batchA agentcontext.FamilyDeviceSyncBatch
	if batchAResponse.Code != http.StatusOK || json.Unmarshal(batchAResponse.Body.Bytes(), &batchA) != nil ||
		batchA.Device.ID != deviceA.ID || batchA.AfterCursor != 0 || batchA.NextCursor != 2 || len(batchA.Events) != 2 ||
		batchA.Events[1].OperationID != operationID || batchA.Events[1].Item.Version != 2 ||
		batchA.Events[1].Item.ContentSHA256 != updateResult.Item.ContentSHA256 {
		t.Fatalf("GET device A exact batch = %d body %s; want its current version-two event", batchAResponse.Code, batchAResponse.Body.String())
	}
	ackAResponse := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA.ID+"/ack", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
		"after_cursor":        batchA.AfterCursor,
		"next_cursor":         batchA.NextCursor,
		"batch_sha256":        batchA.BatchSHA256,
		"confirm_exact_batch": true,
	})
	var ackA agentcontext.FamilyDeviceSyncAckResult
	if ackAResponse.Code != http.StatusOK || json.Unmarshal(ackAResponse.Body.Bytes(), &ackA) != nil ||
		ackA.Device.Cursor != 2 || ackA.Receipt.DeviceID != deviceA.ID || ackA.Receipt.BatchSHA256 != batchA.BatchSHA256 {
		t.Fatalf("POST device A exact batch ack = %d body %s; want persisted cursor 2", ackAResponse.Code, ackAResponse.Body.String())
	}

	batchResponse := familySharingAPICall(t, owner, http.MethodGet, familySharingAPIPrefix+"/devices/"+deviceB.ID+"/changes", nil)
	var batch agentcontext.FamilyDeviceSyncBatch
	if batchResponse.Code != http.StatusOK || json.Unmarshal(batchResponse.Body.Bytes(), &batch) != nil ||
		batch.Device.ID != deviceB.ID || batch.AfterCursor != 0 || batch.NextCursor != 2 || len(batch.Events) != 2 ||
		batch.Events[1].OperationID != operationID || batch.Events[1].Item.Version != 2 ||
		batch.Events[1].Item.ContentSHA256 != updateResult.Item.ContentSHA256 {
		t.Fatalf("GET exact device change batch = %d body %s; want the approved version-2 event through device B", batchResponse.Code, batchResponse.Body.String())
	}
	ackResponse := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceB.ID+"/ack", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
		"after_cursor":        batch.AfterCursor,
		"next_cursor":         batch.NextCursor,
		"batch_sha256":        batch.BatchSHA256,
		"confirm_exact_batch": true,
	})
	var ack agentcontext.FamilyDeviceSyncAckResult
	if ackResponse.Code != http.StatusOK || json.Unmarshal(ackResponse.Body.Bytes(), &ack) != nil ||
		ack.Device.Cursor != 2 || ack.Receipt.DeviceID != deviceB.ID || ack.Receipt.AdultID != ownerOverview.AdultID ||
		ack.Receipt.CompartmentID != ownerOverview.CompartmentID || ack.Receipt.BatchSHA256 != batch.BatchSHA256 {
		t.Fatalf("POST reviewed exact batch ack = %d body %s; want cursor-2 receipt bound to device and compartment", ackResponse.Code, ackResponse.Body.String())
	}

	receiptPath := familySharingAPIPrefix + "/devices/" + deviceA.ID + "/operations/" + operationID
	firstReceipt := familySharingAPICall(t, owner, http.MethodGet, receiptPath, nil)
	var firstReceiptEnvelope familyDeviceSyncOperationReceiptResponse
	if firstReceipt.Code != http.StatusOK || json.Unmarshal(firstReceipt.Body.Bytes(), &firstReceiptEnvelope) != nil ||
		firstReceiptEnvelope.Receipt.OperationID != operationID || firstReceiptEnvelope.Receipt.DeviceID != deviceA.ID ||
		firstReceiptEnvelope.Receipt.ItemID != itemEnvelope.Item.ID || firstReceiptEnvelope.Receipt.ItemVersion != 2 ||
		firstReceiptEnvelope.Receipt.Cursor != updateResult.Cursor || firstReceiptEnvelope.Receipt.ContentSHA256 != updateResult.Item.ContentSHA256 ||
		strings.Contains(firstReceipt.Body.String(), changedBody) {
		t.Fatalf("GET exact sync receipt before reopen = %d body %s; want content-redacted version/cursor/digest proof", firstReceipt.Code, firstReceipt.Body.String())
	}

	revoked := familySharingAPICall(t, owner, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceB.ID+"/revoke", map[string]any{
		"contract_version":     agentcontext.FamilyDeviceSyncContractVersion,
		"confirm_exact_device": true,
	})
	if revoked.Code != http.StatusOK || !strings.Contains(revoked.Body.String(), `"state":"revoked"`) {
		t.Fatalf("POST exact device revoke = %d body %s; want explicit revoked record", revoked.Code, revoked.Body.String())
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
	reopenedOwner := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: owner.session}
	reopenedOtherAdult := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: otherAdult.session}

	reopenedOverview := familySharingGetOverview(t, reopenedOwner)
	if reopenedOverview.AdultID != ownerOverview.AdultID || reopenedOverview.CompartmentID != ownerOverview.CompartmentID ||
		len(reopenedOverview.Items) != 1 || reopenedOverview.Items[0].ID != itemEnvelope.Item.ID ||
		reopenedOverview.Items[0].Version != 2 || len(reopenedOverview.Devices) != 2 {
		t.Fatalf("owner overview after reopen = %+v; want exact item, compartment, and two device records", reopenedOverview)
	}
	if reopenedOverviewOther := familySharingGetOverview(t, reopenedOtherAdult); reopenedOverviewOther.CompartmentID == reopenedOverview.CompartmentID {
		t.Fatalf("other adult overview after reopen = %+v; compartments must remain distinct", reopenedOverviewOther)
	}
	var reopenedDeviceA, reopenedDeviceB *agentcontext.FamilySharingDevice
	for index := range reopenedOverview.Devices {
		switch reopenedOverview.Devices[index].ID {
		case deviceA.ID:
			reopenedDeviceA = &reopenedOverview.Devices[index]
		case deviceB.ID:
			reopenedDeviceB = &reopenedOverview.Devices[index]
		}
	}
	if reopenedDeviceA == nil || reopenedDeviceA.State != "active" || reopenedDeviceA.Cursor != 2 ||
		reopenedDeviceB == nil || reopenedDeviceB.State != "revoked" || reopenedDeviceB.Cursor != 2 {
		t.Fatalf("device states after reopen = %+v; want A active and B revoked at cursor 2", reopenedOverview.Devices)
	}
	operationReceipt := familySharingAPICall(t, reopenedOwner, http.MethodGet, receiptPath, nil)
	var reopenedReceipt familyDeviceSyncOperationReceiptResponse
	if operationReceipt.Code != http.StatusOK || json.Unmarshal(operationReceipt.Body.Bytes(), &reopenedReceipt) != nil ||
		reopenedReceipt.Receipt != firstReceiptEnvelope.Receipt || strings.Contains(operationReceipt.Body.String(), changedBody) {
		t.Fatalf("GET exact operation receipt after reopen = %d body %s; want same content-redacted receipt", operationReceipt.Code, operationReceipt.Body.String())
	}
	currentItem := familySharingAPICall(t, reopenedOwner, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+ownerOverview.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	var currentItemEnvelope familySharingItemResponse
	if currentItem.Code != http.StatusOK || json.Unmarshal(currentItem.Body.Bytes(), &currentItemEnvelope) != nil ||
		currentItemEnvelope.Item.Version != 2 || currentItemEnvelope.Item.Title != changedTitle ||
		currentItemEnvelope.Item.Body != changedBody || currentItemEnvelope.Item.ContentSHA256 != firstReceiptEnvelope.Receipt.ContentSHA256 {
		t.Fatalf("GET current item after reopen = %d body %s; want exact version-two state", currentItem.Code, currentItem.Body.String())
	}

	deniedRead := familySharingAPICall(t, reopenedOwner, http.MethodGet, familySharingAPIPrefix+"/devices/"+deviceB.ID+"/changes", nil)
	deniedWrite := familySharingAPICall(t, reopenedOwner, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceB.ID+"/sync", map[string]any{
		"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":           "fsyncop_00000000000000000000000000000083",
		"item_id":                itemEnvelope.Item.ID,
		"base_version":           2,
		"title":                  "SYNTHETIC_REVOKED_DEVICE_WRITE",
		"body":                   "This must not be accepted or disclosed in a denial.",
		"confirm_synthetic_only": true,
	})
	deniedAck := familySharingAPICall(t, reopenedOwner, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceB.ID+"/ack", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceSyncContractVersion,
		"after_cursor":        batch.AfterCursor,
		"next_cursor":         batch.NextCursor,
		"batch_sha256":        batch.BatchSHA256,
		"confirm_exact_batch": true,
	})
	for _, denied := range []familySharingAPIResponse{deniedRead, deniedWrite, deniedAck} {
		if denied.Code != http.StatusGone || strings.Contains(denied.Body.String(), changedBody) ||
			strings.Contains(denied.Body.String(), "This must not be accepted") || strings.Contains(denied.Body.String(), "SYNTHETIC_REVOKED_DEVICE_WRITE") {
			t.Errorf("revoked device response = %d body %s; want content-free 410", denied.Code, denied.Body.String())
		}
	}
	foreignRead := familySharingAPICall(t, reopenedOtherAdult, http.MethodGet,
		familySharingAPIPrefix+"/devices/"+deviceA.ID+"/changes", nil)
	if foreignRead.Code != http.StatusNotFound || strings.Contains(foreignRead.Body.String(), changedBody) {
		t.Fatalf("other adult GET device changes = %d body %s; want content-free denial", foreignRead.Code, foreignRead.Body.String())
	}
	if finalStatus, err := reopenedStore.Status(ctx); err != nil || finalStatus.State != "synthetic-only-unqualified" || finalStatus.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want real-data import disabled", finalStatus, err)
	}
}

func registerFamilyDeviceSyncAPIDevice(t *testing.T, client familySharingTestClient, label string) agentcontext.FamilySharingDevice {
	t.Helper()
	response := familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
		"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
		"label":                  label,
		"confirm_synthetic_only": true,
	})
	var envelope familySharingDeviceResponse
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil || envelope.Device.ID == "" || envelope.Device.State != "active" {
		t.Fatalf("POST synthetic device registration = %d body %s; want active device record", response.Code, response.Body.String())
	}
	return envelope.Device
}

func openFamilyDeviceSyncAPIStore(t *testing.T, ctx context.Context, databasePath string, key []byte, existing bool) (privatepersonal.Store, *sqlcipher.Connector) {
	t.Helper()
	var connector *sqlcipher.Connector
	var err error
	if existing {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("open SQLCipher connector(existing=%t): %v", existing, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("open synthetic-only family store(existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return store, connector
}

func assertFamilyDeviceSyncAPIStatus(t *testing.T, ctx context.Context, store privatepersonal.Store) {
	t.Helper()
	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed ||
		!strings.HasPrefix(status.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("candidate status = %+v, error %v; want pinned SQLCipher and real-data import disabled", status, err)
	}
}

func newFamilyDeviceSyncAPIServer(t *testing.T, store privatepersonal.Store, authenticator familySharingTestAuthenticator) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	registerFamilySharingRoutes(mux, &Handler{passportStore: store, ownerActionAuthorizer: authenticator})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}
