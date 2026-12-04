//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// The positive lost-ACK product test reads both receipts before revocation.
// Here revocation wins before restart: an operation audit remains owner-readable,
// but a historical ACK cannot authorize another device read or acknowledgement.
func TestProductServiceFamilyAckLostThenDeviceRevokedBeforeSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, directory := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create synthetic service root: %v", err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x7b}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	open := func(existing bool) (*workbenchRuntime, privatepersonal.Store, *sqlcipher.Connector, *httptest.Server, *f24ProductRequestLog) {
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, path, key, existing)
		assertProductServicePassportStoreIsSynthetic(t, ctx, store)
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			f24ProductFamilyAuthorizer{}, "http://localhost:8787")
		if err != nil {
			t.Fatalf("create Workbench product runtime: %v", err)
		}
		service := productService{
			packageFamily: "synthetic.bhg.testfamily",
			protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
				if gotRoot != dataRoot {
					t.Fatalf("product service data root=%q, want %q", gotRoot, dataRoot)
				}
				return f24ProductTestStore{store}, nil
			}),
		}
		if err := service.configureProtectedWorkflows(ctx, runtime, dataRoot); err != nil {
			t.Fatalf("compose synthetic product service: %v", err)
		}
		if runtime.protectedWorkflows == nil || runtime.syntheticPassportStore != nil ||
			runtime.protectedWorkflows.store == nil {
			t.Fatal("product startup did not mount the ordinary protected family API")
		}
		server := httptest.NewServer(runtime.handler)
		t.Cleanup(func() { server.Close(); _ = runtime.Close(); _ = connector.Close() })
		base := server.Client().Transport
		if base == nil {
			base = http.DefaultTransport
		}
		return runtime, store, connector, server, &f24ProductRequestLog{base: base}
	}
	closeService := func(runtime *workbenchRuntime, connector *sqlcipher.Connector, server *httptest.Server) {
		server.Close()
		if err := runtime.Close(); err != nil {
			t.Fatalf("close Workbench runtime and store: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Fatalf("close SQLCipher connector: %v", err)
		}
	}

	first, _, firstConnector, firstServer, firstLog := open(false)
	firstClient := &http.Client{Transport: firstLog}
	ownerSession := "f24-product-owner-first"
	call := func(method, route string, payload any) f24ProductResponse {
		return f24ProductRequest(t, firstClient, firstServer.URL, ownerSession, method, f24ProductFamilyPath+route, payload)
	}
	var ownerBefore agentcontext.FamilySharingOverview
	f24ProductDecode(t, call(http.MethodGet, "/me", nil), http.StatusOK, &ownerBefore)
	create := func(title, body string) agentcontext.FamilySharingItem {
		t.Helper()
		var envelope struct {
			Item agentcontext.FamilySharingItem `json:"item"`
		}
		f24ProductDecode(t, call(http.MethodPost, "/items", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion,
			"title":            title, "body": body, "confirm_synthetic_only": true,
		}), http.StatusCreated, &envelope)
		return envelope.Item
	}
	target := create("Synthetic revoked-before-reopen target", "Synthetic target before paired sync.")
	sibling := create("Synthetic private sibling", "Synthetic sibling is outside the ACK action.")
	var registered struct {
		Device agentcontext.FamilySharingDevice `json:"device"`
	}
	f24ProductDecode(t, call(http.MethodPost, "/devices", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"label":            "Synthetic revoke-before-reopen device", "confirm_synthetic_only": true,
	}), http.StatusCreated, &registered)
	device := registered.Device
	const operationID = "fsyncop_0000000000000000000000000000007b"
	var revised agentcontext.FamilyDeviceSyncResult
	f24ProductDecode(t, call(http.MethodPost, "/devices/"+device.ID+"/sync", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     operationID, "item_id": target.ID, "base_version": target.Version,
		"title": target.Title, "body": "Synthetic exact paired-device replacement.", "confirm_synthetic_only": true,
	}), http.StatusOK, &revised)
	if revised.Replayed || revised.Item.ID != target.ID || revised.Item.Version != target.Version+1 {
		t.Fatalf("synthetic exact sync operation was not committed once: %+v", revised)
	}
	var batch agentcontext.FamilyDeviceSyncBatch
	f24ProductDecode(t, call(http.MethodGet, "/devices/"+device.ID+"/changes", nil), http.StatusOK, &batch)
	if batch.Device.ID != device.ID || batch.AfterCursor != 0 || batch.NextCursor != revised.Cursor ||
		len(batch.Events) != 3 || batch.Events[2].OperationID != operationID || batch.BatchSHA256 == "" {
		t.Fatalf("synthetic exact ACK batch was not reviewed: %+v", batch)
	}
	ackPath := f24ProductFamilyPath + "/devices/" + device.ID + "/ack"
	firstLog.ackPath, firstLog.loseAck = ackPath, true
	ackPayload := map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"after_cursor":     batch.AfterCursor, "next_cursor": batch.NextCursor,
		"batch_sha256": batch.BatchSHA256, "confirm_exact_batch": true,
	}
	ackBody, err := json.Marshal(ackPayload)
	if err != nil {
		t.Fatal(err)
	}
	ackRequest, err := http.NewRequest(http.MethodPost, firstServer.URL+ackPath, bytes.NewReader(ackBody))
	if err != nil {
		t.Fatal(err)
	}
	ackRequest.Host = "127.0.0.1:8787"
	ackRequest.Header.Set("Origin", "http://127.0.0.1:8787")
	ackRequest.Header.Set("Content-Type", "application/json")
	ackRequest.Header.Set("X-Test-Synthetic-Family-Session", ownerSession)
	if response, err := firstClient.Do(ackRequest); response != nil || !errors.Is(err, errF24ProductAckResponseLost) ||
		!firstLog.accepted || firstLog.ackPosts != 1 {
		t.Fatalf("one ACK was not accepted before response loss: response=%v error=%v posts=%d",
			response, err, firstLog.ackPosts)
	}
	var revoked struct {
		Device agentcontext.FamilySharingDevice `json:"device"`
	}
	f24ProductDecode(t, call(http.MethodPost, "/devices/"+device.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
	}), http.StatusOK, &revoked)
	if revoked.Device.State != "revoked" || revoked.Device.Cursor != batch.NextCursor {
		t.Fatalf("device revocation did not retain the accepted ACK cursor: %+v", revoked.Device)
	}
	var expected agentcontext.FamilySharingOverview
	f24ProductDecode(t, call(http.MethodGet, "/me", nil), http.StatusOK, &expected)
	if expected.AdultID != ownerBefore.AdultID || expected.CompartmentID != ownerBefore.CompartmentID ||
		len(expected.Devices) != 1 || expected.Devices[0].State != "revoked" ||
		expected.Devices[0].Cursor != batch.NextCursor || len(expected.Items) != 2 {
		t.Fatalf("pre-shutdown revoked checkpoint=%+v", expected)
	}
	closeService(first, firstConnector, firstServer)

	second, secondStore, secondConnector, secondServer, secondLog := open(true)
	defer closeService(second, secondConnector, secondServer)
	secondClient := &http.Client{Transport: secondLog}
	read := func(session, route string) f24ProductResponse {
		return f24ProductRequest(t, secondClient, secondServer.URL, session, http.MethodGet, f24ProductFamilyPath+route, nil)
	}
	freshOwner, freshOther := "f24-product-owner-fresh", "f24-product-other-fresh"
	var current agentcontext.FamilySharingOverview
	f24ProductDecode(t, read(freshOwner, "/me"), http.StatusOK, &current)
	if !reflect.DeepEqual(current, expected) {
		t.Fatalf("SQLCipher reopened a changed owner/device checkpoint: before=%+v after=%+v", expected, current)
	}
	operationRoute := "/devices/" + device.ID + "/operations/" + operationID
	var operation struct {
		Receipt agentcontext.FamilyDeviceSyncOperationReceipt `json:"receipt"`
	}
	operationResponse := read(freshOwner, operationRoute)
	f24ProductDecode(t, operationResponse, http.StatusOK, &operation)
	if operation.Receipt.OperationID != operationID || operation.Receipt.DeviceID != device.ID ||
		operation.Receipt.ItemID != target.ID || operation.Receipt.BaseVersion != target.Version ||
		operation.Receipt.ItemVersion != revised.Item.Version || operation.Receipt.Cursor != revised.Cursor ||
		operation.Receipt.ContentSHA256 != revised.Item.ContentSHA256 ||
		strings.Contains(string(operationResponse.body), revised.Item.Body) {
		t.Fatalf("owner audit operation receipt is not exact and redacted: %+v", operation.Receipt)
	}
	ackQuery := url.Values{
		"contract_version": {agentcontext.FamilyDeviceSyncContractVersion},
		"compartment_id":   {current.CompartmentID},
		"after_cursor":     {strconv.FormatUint(batch.AfterCursor, 10)},
		"next_cursor":      {strconv.FormatUint(batch.NextCursor, 10)},
		"batch_sha256":     {batch.BatchSHA256},
	}.Encode()
	ackRoute := "/devices/" + device.ID + "/ack?" + ackQuery
	for label, response := range map[string]f24ProductResponse{
		"revoked exact ACK": read(freshOwner, ackRoute),
		"revoked changes":   read(freshOwner, "/devices/"+device.ID+"/changes"),
	} {
		if response.status != http.StatusGone || response.header.Get("Cache-Control") != "no-store" ||
			strings.Contains(string(response.body), revised.Item.Body) {
			t.Fatalf("%s after SQLCipher reopen = %d %s; want content-free no-store 410", label, response.status, response.body)
		}
	}
	for _, item := range []agentcontext.FamilySharingItem{revised.Item, sibling} {
		var envelope struct {
			Item agentcontext.FamilySharingItem `json:"item"`
		}
		f24ProductDecode(t, read(freshOwner, "/compartments/"+current.CompartmentID+"/items/"+item.ID),
			http.StatusOK, &envelope)
		if !reflect.DeepEqual(envelope.Item, item) {
			t.Fatalf("reopened exact item or sibling changed: got=%+v want=%+v", envelope.Item, item)
		}
	}
	var after agentcontext.FamilySharingOverview
	f24ProductDecode(t, read(freshOwner, "/me"), http.StatusOK, &after)
	if !reflect.DeepEqual(current, after) || firstLog.ackPosts != 1 || secondLog.ackPosts != 0 {
		t.Fatalf("GET-only revoked recovery changed checkpoint or repeated ACK: before=%+v after=%+v first=%d reopened=%d",
			current, after, firstLog.ackPosts, secondLog.ackPosts)
	}
	for _, request := range secondLog.requests {
		if !strings.HasPrefix(request, http.MethodGet+" ") {
			t.Fatalf("revoked recovery issued a write: %s", request)
		}
	}
	// A first lookup by another synthetic adult provisions that adult's separate
	// compartment and advances the global revision. Keep the unchanged owner
	// checkpoint assertion above that independent scope bootstrap.
	for label, response := range map[string]f24ProductResponse{
		"other adult operation": read(freshOther, operationRoute),
		"other adult ACK":       read(freshOther, ackRoute),
	} {
		if response.status != http.StatusNotFound || response.header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s after SQLCipher reopen = %d; want no-store 404", label, response.status)
		}
	}
	assertProductServicePassportStoreIsSynthetic(t, ctx, secondStore)
}
