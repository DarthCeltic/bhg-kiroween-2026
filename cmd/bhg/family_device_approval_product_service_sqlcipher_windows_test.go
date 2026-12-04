//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// The real service does not qualify family adult identity or physical device
// pairing. This tagged test uses the F24 synthetic identity/status adapters to
// exercise productService's normal Workbench runtime and API composition.
func TestProductServicePendingFamilyApprovalRevokedWithDeviceAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, directory := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create synthetic service directory: %v", err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x76}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	open := func(existing bool) (*workbenchRuntime, *sqlcipher.Connector, *httptest.Server, *http.Client, *f24ProductRequestLog) {
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, path, key, existing)
		status, err := store.Status(ctx)
		if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
			t.Fatalf("underlying SQLCipher store status=%+v error=%v; want real-data gate closed", status, err)
		}
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			f24ProductFamilyAuthorizer{}, "http://localhost:8787")
		if err != nil {
			t.Fatalf("start Workbench product runtime: %v", err)
		}
		t.Cleanup(func() { _ = runtime.Close() })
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
			t.Fatalf("compose product service synthetic family API: %v", err)
		}
		if runtime.protectedWorkflows == nil || runtime.syntheticPassportStore != nil {
			t.Fatal("product startup did not mount the normal store-backed family API")
		}
		server := httptest.NewServer(runtime.handler)
		t.Cleanup(server.Close)
		base := server.Client().Transport
		if base == nil {
			base = http.DefaultTransport
		}
		log := &f24ProductRequestLog{base: base}
		return runtime, connector, server, &http.Client{Transport: log}, log
	}
	closeService := func(runtime *workbenchRuntime, connector *sqlcipher.Connector, server *httptest.Server) {
		server.Close()
		if err := runtime.Close(); err != nil {
			t.Fatalf("close Workbench runtime and SQLCipher store: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Fatalf("close SQLCipher connector: %v", err)
		}
	}

	first, firstConnector, firstServer, firstClient, firstLog := open(false)
	ownerSession := "f24-product-owner-first"
	call := func(method, route string, payload any) f24ProductResponse {
		return f24ProductRequest(t, firstClient, firstServer.URL, ownerSession, method, f24ProductFamilyPath+route, payload)
	}
	var owner agentcontext.FamilySharingOverview
	f24ProductDecode(t, call(http.MethodGet, "/me", nil), http.StatusOK, &owner)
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
	target := create("Synthetic pending approval target", "Synthetic target stays at its original version.")
	sibling := create("Synthetic private sibling", "Synthetic sibling stays unchanged.")
	register := func(label string) agentcontext.FamilySharingDevice {
		t.Helper()
		var envelope struct {
			Device agentcontext.FamilySharingDevice `json:"device"`
		}
		f24ProductDecode(t, call(http.MethodPost, "/devices", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
			"label":            label, "confirm_synthetic_only": true,
		}), http.StatusCreated, &envelope)
		return envelope.Device
	}
	requester := register("Synthetic requester record")
	approver := register("Synthetic approver record")
	if requester.ID == approver.ID || requester.CompartmentID != owner.CompartmentID ||
		approver.CompartmentID != owner.CompartmentID {
		t.Fatalf("synthetic approval participants are not distinct in the exact compartment: %+v %+v", requester, approver)
	}
	const operationID = "fsyncop_00000000000000000000000000000076"
	const proposedBody = "Synthetic stale approval must never replace the target."
	var prepared struct {
		Approval agentcontext.FamilyDeviceActionApproval `json:"approval"`
	}
	f24ProductDecode(t, call(http.MethodPost, "/device-approvals", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id": requester.ID, "approver_device_id": approver.ID,
		"operation_id": operationID, "item_id": target.ID, "base_version": target.Version,
		"title": "Synthetic blocked replacement", "body": proposedBody, "confirm_exact_action": true,
	}), http.StatusCreated, &prepared)
	challenge := prepared.Approval
	if challenge.State != "pending" || challenge.ID == "" || challenge.ActionSHA256 == "" ||
		challenge.ItemID != target.ID || challenge.ExpectedContentSHA256 != target.ContentSHA256 || challenge.Result != nil {
		t.Fatalf("product challenge was not an exact pending action: %+v", challenge)
	}
	var revoked struct {
		Device agentcontext.FamilySharingDevice `json:"device"`
	}
	f24ProductDecode(t, call(http.MethodPost, "/devices/"+approver.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
	}), http.StatusOK, &revoked)
	if revoked.Device.ID != approver.ID || revoked.Device.State != "revoked" || revoked.Device.RevokedAt == nil {
		t.Fatalf("product approver device was not revoked: %+v", revoked.Device)
	}
	var atRevoke agentcontext.FamilySharingOverview
	f24ProductDecode(t, call(http.MethodGet, "/me", nil), http.StatusOK, &atRevoke)
	for _, request := range firstLog.requests {
		if strings.HasSuffix(request, "/approve") || strings.HasSuffix(request, "/execute") {
			t.Fatalf("stale pending challenge sent an action before restart: %s", request)
		}
	}
	closeService(first, firstConnector, firstServer)

	second, secondConnector, secondServer, secondClient, secondLog := open(true)
	defer closeService(second, secondConnector, secondServer)
	freshSession := "f24-product-owner-fresh"
	read := func(route string) f24ProductResponse {
		return f24ProductRequest(t, secondClient, secondServer.URL, freshSession, http.MethodGet, f24ProductFamilyPath+route, nil)
	}
	var before agentcontext.FamilySharingOverview
	f24ProductDecode(t, read("/me"), http.StatusOK, &before)
	if before.AdultID != owner.AdultID || before.CompartmentID != owner.CompartmentID ||
		len(before.Items) != 2 || len(before.Devices) != 2 || !reflect.DeepEqual(before, atRevoke) {
		t.Fatalf("reopened product family checkpoint=%+v", before)
	}
	var foundApprover bool
	for _, device := range before.Devices {
		if device.ID == approver.ID && device.State == "revoked" && device.RevokedAt != nil {
			foundApprover = true
		}
	}
	if !foundApprover {
		t.Fatal("fresh product session did not recover revoked approver device")
	}
	approvalRoute := "/device-approvals/" + challenge.ID
	for _, route := range []string{approvalRoute, "/device-approvals/operations/" + operationID} {
		var recovered struct {
			Approval agentcontext.FamilyDeviceActionApproval `json:"approval"`
		}
		f24ProductDecode(t, read(route), http.StatusOK, &recovered)
		if recovered.Approval.ID != challenge.ID || recovered.Approval.OperationID != operationID ||
			recovered.Approval.ActionSHA256 != challenge.ActionSHA256 ||
			recovered.Approval.ApproverDeviceID != approver.ID || recovered.Approval.ItemID != target.ID ||
			recovered.Approval.State != "revoked" || recovered.Approval.RevokedAt == nil ||
			recovered.Approval.Result != nil {
			t.Fatalf("fresh product challenge readback is not terminal and exact: %+v", recovered.Approval)
		}
	}
	operationRead := read("/devices/" + requester.ID + "/operations/" + operationID)
	if operationRead.status != http.StatusNotFound || operationRead.header.Get("Cache-Control") != "no-store" ||
		strings.Contains(string(operationRead.body), proposedBody) {
		t.Fatalf("unexecuted product action has operation receipt status=%d body=%s", operationRead.status, operationRead.body)
	}
	for _, item := range []agentcontext.FamilySharingItem{target, sibling} {
		var got struct {
			Item agentcontext.FamilySharingItem `json:"item"`
		}
		f24ProductDecode(t, read("/compartments/"+owner.CompartmentID+"/items/"+item.ID), http.StatusOK, &got)
		if !reflect.DeepEqual(got.Item, item) {
			t.Fatalf("fresh product item changed after device revocation: got=%+v want=%+v", got.Item, item)
		}
	}
	var after agentcontext.FamilySharingOverview
	f24ProductDecode(t, read("/me"), http.StatusOK, &after)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("GET-only stale challenge recovery changed family item/cursor state: before=%+v after=%+v", before, after)
	}
	for _, request := range secondLog.requests {
		if !strings.HasPrefix(request, http.MethodGet+" ") || strings.Contains(request, "/approve") ||
			strings.Contains(request, "/execute") {
			t.Fatalf("fresh-session stale challenge recovery issued an action POST: %s", request)
		}
	}
	if len(secondLog.requests) != 7 {
		t.Fatalf("fresh-session recovery issued %d requests; want overview, two challenge reads, absent operation, two items, overview",
			len(secondLog.requests))
	}
}
