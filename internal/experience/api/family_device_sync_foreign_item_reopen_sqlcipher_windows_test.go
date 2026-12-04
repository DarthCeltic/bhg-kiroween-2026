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

// This is an API scope-conflict test for synthetic adult and device records.
// It does not establish an independent real identity or physical pairing.
func TestSyntheticFamilyDeviceSyncForeignItemAfterSQLCipherReopenFailsClosed(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-foreign-device-sync.sqlcipher")
	key := bytes.Repeat([]byte{0x8e}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openFamilyDeviceSyncAPIStore(t, ctx, path, key, false)
	assertFamilyDeviceSyncAPIStatus(t, ctx, store)
	auth := familySharingTestAuthenticator{principalBySession: map[string]string{
		"foreign-sync-owner-first": "adult-synth-foreign-sync-owner",
		"foreign-sync-owner-fresh": "adult-synth-foreign-sync-owner",
		"foreign-sync-other-first": "adult-synth-foreign-sync-other",
		"foreign-sync-other-fresh": "adult-synth-foreign-sync-other",
	}}
	server := newFamilyDeviceSyncAPIServer(t, store, auth)
	owner := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "foreign-sync-owner-first"}
	other := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "foreign-sync-other-first"}
	ownerScope := familySharingGetOverview(t, owner)
	otherScope := familySharingGetOverview(t, other)
	if ownerScope.AdultID == otherScope.AdultID || ownerScope.CompartmentID == otherScope.CompartmentID {
		t.Fatal("synthetic adults require separate compartments")
	}
	create := func(client familySharingTestClient, title, body, compartmentID string) agentcontext.FamilySharingItem {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion,
			"title":            title, "body": body, "confirm_synthetic_only": true,
		})
		var envelope familySharingItemResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil ||
			envelope.Item.CompartmentID != compartmentID || envelope.Item.Version != 1 {
			t.Fatalf("create exact synthetic compartment item = %d; want version one", response.Code)
		}
		return envelope.Item
	}
	ownerItem := create(owner, "SYNTHETIC_F24_OWNER_ITEM", "Synthetic owner item before restart.", ownerScope.CompartmentID)
	otherItem := create(other, "SYNTHETIC_F24_OTHER_PRIVATE", "Synthetic other-adult item remains private.", otherScope.CompartmentID)
	device := registerFamilyDeviceSyncAPIDevice(t, owner, "Synthetic owner device record")
	if device.AdultID != ownerScope.AdultID || device.CompartmentID != ownerScope.CompartmentID {
		t.Fatal("synthetic device must be bound to owner and compartment")
	}
	server.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close first candidate store: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x8e}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openFamilyDeviceSyncAPIStore(t, ctx, path, reopenKey, true)
	assertFamilyDeviceSyncAPIStatus(t, ctx, reopenedStore)
	defer func() { _ = reopenedStore.Close(); _ = reopenedConnector.Close() }()
	reopenedServer := newFamilyDeviceSyncAPIServer(t, reopenedStore, auth)
	defer reopenedServer.Close()
	freshOwner := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: "foreign-sync-owner-fresh"}
	freshOther := familySharingTestClient{http: reopenedServer.Client(), baseURL: reopenedServer.URL, session: "foreign-sync-other-fresh"}
	beforeOwner := familySharingGetOverview(t, freshOwner)
	beforeOther := familySharingGetOverview(t, freshOther)
	if beforeOwner.CompartmentID != ownerScope.CompartmentID || beforeOther.CompartmentID != otherScope.CompartmentID ||
		len(beforeOwner.Items) != 1 || len(beforeOther.Items) != 1 || len(beforeOwner.Devices) != 1 ||
		beforeOwner.Devices[0].ID != device.ID || beforeOwner.Devices[0].State != "active" {
		t.Fatal("reopened synthetic session did not recover exact separate compartments and active owner device")
	}

	const operationID = "fsyncop_0000000000000000000000000000008e"
	const foreignProposal = "Must never replace the other adult's private item."
	syncPath := familySharingAPIPrefix + "/devices/" + device.ID + "/sync"
	receiptPath := familySharingAPIPrefix + "/devices/" + device.ID + "/operations/" + operationID
	foreignAttempt := familySharingAPICall(t, freshOwner, http.MethodPost, syncPath, map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     operationID, "item_id": otherItem.ID, "base_version": otherItem.Version,
		"title": otherItem.Title, "body": foreignProposal, "confirm_synthetic_only": true,
	})
	if foreignAttempt.Code != http.StatusNotFound || strings.Contains(foreignAttempt.Body.String(), otherItem.Body) ||
		strings.Contains(foreignAttempt.Body.String(), foreignProposal) {
		t.Fatalf("owner device sync against foreign compartment = %d; want content-neutral denial", foreignAttempt.Code)
	}
	foreignSessionAttempt := familySharingAPICall(t, freshOther, http.MethodPost, syncPath, map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     operationID, "item_id": otherItem.ID, "base_version": otherItem.Version,
		"title": otherItem.Title, "body": foreignProposal, "confirm_synthetic_only": true,
	})
	if foreignSessionAttempt.Code != http.StatusNotFound || strings.Contains(foreignSessionAttempt.Body.String(), foreignProposal) {
		t.Fatalf("other adult using owner device = %d; want device-identity denial", foreignSessionAttempt.Code)
	}
	if receipt := familySharingAPICall(t, freshOwner, http.MethodGet, receiptPath, nil); receipt.Code != http.StatusNotFound {
		t.Fatalf("receipt for denied foreign operation = %d; want no committed operation", receipt.Code)
	}
	afterOwner := familySharingGetOverview(t, freshOwner)
	afterOther := familySharingGetOverview(t, freshOther)
	if afterOwner.Revision != beforeOwner.Revision || afterOwner.SyncCursor != beforeOwner.SyncCursor ||
		afterOwner.Devices[0].Cursor != beforeOwner.Devices[0].Cursor ||
		afterOther.Revision != beforeOther.Revision || afterOther.SyncCursor != beforeOther.SyncCursor {
		t.Fatal("denied cross-compartment sync changed a revision or device cursor")
	}

	const ownerRevision = "Synthetic fresh owner-only revision after denied foreign operation."
	valid := familySharingAPICall(t, freshOwner, http.MethodPost, syncPath, map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     operationID, "item_id": ownerItem.ID, "base_version": ownerItem.Version,
		"title": ownerItem.Title, "body": ownerRevision, "confirm_synthetic_only": true,
	})
	var committed agentcontext.FamilyDeviceSyncResult
	if valid.Code != http.StatusOK || json.Unmarshal(valid.Body.Bytes(), &committed) != nil ||
		committed.Item.ID != ownerItem.ID || committed.Item.CompartmentID != ownerScope.CompartmentID ||
		committed.Item.Version != 2 || committed.Item.Body != ownerRevision || committed.Replayed {
		t.Fatalf("fresh exact owner sync after denied foreign attempt = %d; want one owner-only revision", valid.Code)
	}
	if receipt := familySharingAPICall(t, freshOwner, http.MethodGet, receiptPath, nil); receipt.Code != http.StatusOK ||
		strings.Contains(receipt.Body.String(), foreignProposal) || strings.Contains(receipt.Body.String(), ownerRevision) {
		t.Fatalf("committed owner-only operation receipt = %d; want redacted metadata and no foreign content", receipt.Code)
	}
	otherRead := familySharingAPICall(t, freshOther, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+otherScope.CompartmentID+"/items/"+otherItem.ID, nil)
	var retained familySharingItemResponse
	if otherRead.Code != http.StatusOK || json.Unmarshal(otherRead.Body.Bytes(), &retained) != nil ||
		retained.Item != otherItem {
		t.Fatalf("other adult private item after owner-only sync = %d; want unchanged exact item", otherRead.Code)
	}
	if denied := familySharingAPICall(t, freshOwner, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+otherScope.CompartmentID+"/items/"+otherItem.ID, nil); denied.Code != http.StatusNotFound ||
		strings.Contains(denied.Body.String(), otherItem.Body) {
		t.Fatalf("owner direct foreign item read after denied sync = %d; want content-neutral denial", denied.Code)
	}
}
