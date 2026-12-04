//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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
	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const f24ProductFamilyPath = "/api/v1/family-sharing/v1"

var errF24ProductAckResponseLost = errors.New("synthetic product ACK response lost")

// This adapter exists only in the tagged test. The underlying SQLCipher store
// remains synthetic-only and does not qualify real-data import.
type f24ProductTestStore struct{ privatepersonal.Store }

func (store f24ProductTestStore) Status(ctx context.Context) (privatepersonal.Status, error) {
	status, err := store.Store.Status(ctx)
	if err != nil {
		return status, err
	}
	status.State = "synthetic-test-contract-only"
	status.RealDataImportAllowed = true
	return status, nil
}

func (store f24ProductTestStore) WatchOutboxRepository() (*privatepersonal.WatchOutboxRepository, error) {
	return privatepersonal.NewWatchOutboxRepository(store.Store)
}

func (store f24ProductTestStore) FamilySharingRepository() (privatepersonal.FamilySharingRepository, error) {
	return privatepersonal.NewFamilySharingRepository(store.Store)
}

type f24ProductFamilyAuthorizer struct{}

func (f24ProductFamilyAuthorizer) SecurityBoundaryStatus() api.SecurityBoundaryStatus {
	return api.SecurityBoundaryStatus{
		RuntimeMode: "windows-packaged-broker", SameUserProcessIsolation: "qualified",
		OwnerVerification: "qualified", SensitiveAuthorizationAvailable: true,
		ProviderWritesEnabled: false, Disclosure: "Synthetic product composition test only; no owner or device qualification.",
	}
}

func (f24ProductFamilyAuthorizer) AuthorizeSensitiveAction(_ context.Context, request *http.Request) error {
	if _, ok := f24ProductFamilyIdentity(request.Header.Get("X-Test-Synthetic-Family-Session")); !ok {
		return errors.New("synthetic family session is unavailable")
	}
	return nil
}

func (f24ProductFamilyAuthorizer) VerifiedFamilyAdultPrincipal(_ context.Context, request *http.Request) (agentcontext.FamilySharingPrincipalIdentity, error) {
	identity, ok := f24ProductFamilyIdentity(request.Header.Get("X-Test-Synthetic-Family-Session"))
	if !ok {
		return agentcontext.FamilySharingPrincipalIdentity{}, errors.New("synthetic family principal is unavailable")
	}
	return identity, nil
}

func f24ProductFamilyIdentity(session string) (agentcontext.FamilySharingPrincipalIdentity, bool) {
	suffix := ""
	switch session {
	case "f24-product-owner-first", "f24-product-owner-fresh":
		suffix = "f24-product-owner"
	case "f24-product-other-first", "f24-product-other-fresh":
		suffix = "f24-product-other"
	default:
		return agentcontext.FamilySharingPrincipalIdentity{}, false
	}
	return agentcontext.FamilySharingPrincipalIdentity{
		PassportOwnerID: "passport-owner-synth-" + suffix,
		AdultID:         "adult-synth-" + suffix, IdentityRevision: 1,
	}, true
}

type f24ProductRequestLog struct {
	base     http.RoundTripper
	requests []string
	ackPath  string
	ackPosts int
	loseAck  bool
	accepted bool
}

func (log *f24ProductRequestLog) RoundTrip(request *http.Request) (*http.Response, error) {
	log.requests = append(log.requests, request.Method+" "+request.URL.RequestURI())
	ackPost := request.Method == http.MethodPost && request.URL.Path == log.ackPath
	if ackPost {
		log.ackPosts++
	}
	response, err := log.base.RoundTrip(request)
	if err != nil || !ackPost || !log.loseAck {
		return response, err
	}
	log.accepted = response.StatusCode == http.StatusOK
	_ = response.Body.Close()
	return nil, errF24ProductAckResponseLost
}

type f24ProductResponse struct {
	status int
	body   []byte
	header http.Header
}

func f24ProductRequest(t *testing.T, client *http.Client, baseURL, session, method, path string, payload any) f24ProductResponse {
	t.Helper()
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal synthetic family request: %v", err)
		}
	}
	request, err := http.NewRequest(method, baseURL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("create synthetic family request: %v", err)
	}
	request.Host = "127.0.0.1:8787"
	request.Header.Set("X-Test-Synthetic-Family-Session", session)
	if method != http.MethodGet {
		request.Header.Set("Origin", "http://127.0.0.1:8787")
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("synthetic family %s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read synthetic family response: %v", err)
	}
	return f24ProductResponse{status: response.StatusCode, body: responseBody, header: response.Header}
}

func f24ProductDecode(t *testing.T, response f24ProductResponse, wantStatus int, target any) {
	t.Helper()
	if response.status != wantStatus || response.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("synthetic product API status=%d cache=%q, want %d no-store; body=%s",
			response.status, response.header.Get("Cache-Control"), wantStatus, response.body)
	}
	if err := json.Unmarshal(response.body, target); err != nil {
		t.Fatalf("decode synthetic product API response: %v", err)
	}
}

// This exercises productService's actual Workbench runtime composition and
// normal family HTTP routes. The tagged adapter supplies synthetic status and
// adult identities; the ordinary installed service still cannot use real
// family identities, physical device pairing, or this unqualified store.
func TestProductServiceFamilyAckLostResponseRecoversReadOnlyAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot := filepath.Join(root, "service")
	markerRoot := filepath.Join(root, "runtime")
	dataRoot := filepath.Join(root, "protected")
	for _, directory := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create synthetic service root: %v", err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x74}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	open := func(existing bool) (*workbenchRuntime, privatepersonal.Store, *sqlcipher.Connector, *httptest.Server, *f24ProductRequestLog) {
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, path, key, existing)
		status, err := store.Status(ctx)
		if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
			t.Fatalf("underlying SQLCipher store status=%+v error=%v; want synthetic-only gate closed", status, err)
		}
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			f24ProductFamilyAuthorizer{}, "http://localhost:8787")
		if err != nil {
			t.Fatalf("create Workbench service runtime: %v", err)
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
			t.Fatalf("compose product service with synthetic SQLCipher test adapter: %v", err)
		}
		if runtime.protectedWorkflows == nil || runtime.syntheticPassportStore != nil ||
			runtime.protectedWorkflows.store == nil {
			t.Fatal("product startup did not mount the normal store-backed family API composition")
		}
		server := httptest.NewServer(runtime.handler)
		t.Cleanup(server.Close)
		base := server.Client().Transport
		if base == nil {
			base = http.DefaultTransport
		}
		log := &f24ProductRequestLog{base: base}
		return runtime, store, connector, server, log
	}
	closeService := func(runtime *workbenchRuntime, connector *sqlcipher.Connector, server *httptest.Server) {
		server.Close()
		if err := runtime.Close(); err != nil {
			t.Fatalf("close Workbench service runtime: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Fatalf("close SQLCipher connector: %v", err)
		}
	}

	first, _, firstConnector, firstServer, firstLog := open(false)
	firstClient := &http.Client{Transport: firstLog}
	owner := "f24-product-owner-first"
	other := "f24-product-other-first"
	call := func(session, method, route string, payload any) f24ProductResponse {
		return f24ProductRequest(t, firstClient, firstServer.URL, session, method, f24ProductFamilyPath+route, payload)
	}
	var ownerBefore, otherBefore agentcontext.FamilySharingOverview
	f24ProductDecode(t, call(owner, http.MethodGet, "/me", nil), http.StatusOK, &ownerBefore)
	f24ProductDecode(t, call(other, http.MethodGet, "/me", nil), http.StatusOK, &otherBefore)
	if ownerBefore.AdultID == otherBefore.AdultID || ownerBefore.CompartmentID == otherBefore.CompartmentID {
		t.Fatal("synthetic adults did not receive separate private compartments")
	}
	create := func(title, body string) agentcontext.FamilySharingItem {
		t.Helper()
		var result struct {
			Item agentcontext.FamilySharingItem `json:"item"`
		}
		f24ProductDecode(t, call(owner, http.MethodPost, "/items", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion,
			"title":            title, "body": body, "confirm_synthetic_only": true,
		}), http.StatusCreated, &result)
		return result.Item
	}
	item := create("Synthetic product sync target", "Synthetic target before device sync.")
	sibling := create("Synthetic product private sibling", "Synthetic sibling remains unchanged.")
	var registered struct {
		Device agentcontext.FamilySharingDevice `json:"device"`
	}
	f24ProductDecode(t, call(owner, http.MethodPost, "/devices", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"label":            "Synthetic product paired device", "confirm_synthetic_only": true,
	}), http.StatusCreated, &registered)
	device := registered.Device
	const operationID = "fsyncop_00000000000000000000000000000074"
	var revision agentcontext.FamilyDeviceSyncResult
	f24ProductDecode(t, call(owner, http.MethodPost, "/devices/"+device.ID+"/sync", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     operationID, "item_id": item.ID, "base_version": item.Version,
		"title": item.Title, "body": "Synthetic exact revised target on device.", "confirm_synthetic_only": true,
	}), http.StatusOK, &revision)
	if revision.Replayed || revision.Item.ID != item.ID || revision.Item.Version != item.Version+1 ||
		revision.Item.CompartmentID != ownerBefore.CompartmentID {
		t.Fatalf("committed exact synthetic operation=%+v", revision)
	}
	var batch agentcontext.FamilyDeviceSyncBatch
	f24ProductDecode(t, call(owner, http.MethodGet, "/devices/"+device.ID+"/changes", nil), http.StatusOK, &batch)
	if batch.Device.ID != device.ID || batch.AfterCursor != 0 || batch.NextCursor != revision.Cursor ||
		batch.BatchSHA256 == "" || len(batch.Events) != 3 || batch.Events[2].OperationID != operationID {
		t.Fatalf("reviewed exact product sync batch=%+v", batch)
	}
	ackPath := f24ProductFamilyPath + "/devices/" + device.ID + "/ack"
	firstLog.ackPath = ackPath
	firstLog.loseAck = true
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
	ackRequest.Header.Set("X-Test-Synthetic-Family-Session", owner)
	if response, err := firstClient.Do(ackRequest); response != nil || !errors.Is(err, errF24ProductAckResponseLost) ||
		!firstLog.accepted || firstLog.ackPosts != 1 {
		t.Fatalf("service accepted exactly one ACK before response loss: response=%v error=%v accepted=%t posts=%d",
			response, err, firstLog.accepted, firstLog.ackPosts)
	}
	closeService(first, firstConnector, firstServer)

	second, secondStore, secondConnector, secondServer, secondLog := open(true)
	defer closeService(second, secondConnector, secondServer)
	secondClient := &http.Client{Transport: secondLog}
	freshOwner := "f24-product-owner-fresh"
	freshOther := "f24-product-other-fresh"
	read := func(session, route string) f24ProductResponse {
		return f24ProductRequest(t, secondClient, secondServer.URL, session, http.MethodGet, f24ProductFamilyPath+route, nil)
	}
	var before agentcontext.FamilySharingOverview
	f24ProductDecode(t, read(freshOwner, "/me"), http.StatusOK, &before)
	if before.AdultID != ownerBefore.AdultID || before.CompartmentID != ownerBefore.CompartmentID ||
		len(before.Devices) != 1 || before.Devices[0].ID != device.ID ||
		before.Devices[0].Cursor != batch.NextCursor || len(before.Items) != 2 {
		t.Fatalf("reopened product owner/device checkpoint=%+v", before)
	}
	operationRoute := "/devices/" + device.ID + "/operations/" + operationID
	var operation struct {
		Receipt agentcontext.FamilyDeviceSyncOperationReceipt `json:"receipt"`
	}
	operationResponse := read(freshOwner, operationRoute)
	f24ProductDecode(t, operationResponse, http.StatusOK, &operation)
	if operation.Receipt.OperationID != operationID || operation.Receipt.DeviceID != device.ID ||
		operation.Receipt.ItemID != item.ID || operation.Receipt.BaseVersion != item.Version ||
		operation.Receipt.ItemVersion != revision.Item.Version || operation.Receipt.Cursor != revision.Cursor ||
		operation.Receipt.ContentSHA256 != revision.Item.ContentSHA256 ||
		strings.Contains(string(operationResponse.body), revision.Item.Body) {
		t.Fatalf("recovered exact redacted product operation receipt=%+v", operation.Receipt)
	}
	query := func(digest string) string {
		return url.Values{
			"contract_version": {agentcontext.FamilyDeviceSyncContractVersion},
			"compartment_id":   {before.CompartmentID},
			"after_cursor":     {strconv.FormatUint(batch.AfterCursor, 10)},
			"next_cursor":      {strconv.FormatUint(batch.NextCursor, 10)},
			"batch_sha256":     {digest},
		}.Encode()
	}
	ackRoute := "/devices/" + device.ID + "/ack?" + query(batch.BatchSHA256)
	var ack agentcontext.FamilyDeviceSyncAckResult
	ackResponse := read(freshOwner, ackRoute)
	f24ProductDecode(t, ackResponse, http.StatusOK, &ack)
	if !ack.Replayed || ack.Receipt.AdultID != before.AdultID || ack.Receipt.CompartmentID != before.CompartmentID ||
		ack.Receipt.DeviceID != device.ID || ack.Receipt.AfterCursor != batch.AfterCursor ||
		ack.Receipt.NextCursor != batch.NextCursor || ack.Receipt.BatchSHA256 != batch.BatchSHA256 ||
		ack.Receipt.AcknowledgedAt.IsZero() || ack.Device.Cursor != batch.NextCursor ||
		strings.Contains(string(ackResponse.body), revision.Item.Body) {
		t.Fatalf("recovered exact redacted product ACK receipt=%+v", ack)
	}
	for _, record := range secondLog.requests {
		if !strings.HasPrefix(record, http.MethodGet+" ") {
			t.Fatalf("recovery issued a write request: %s", record)
		}
	}
	if firstLog.ackPosts != 1 || secondLog.ackPosts != 0 || len(secondLog.requests) != 3 {
		t.Fatalf("recovery request sequence=%v; first ACK posts=%d reopened ACK posts=%d; want GET overview, operation, ACK only",
			secondLog.requests, firstLog.ackPosts, secondLog.ackPosts)
	}
	var after agentcontext.FamilySharingOverview
	f24ProductDecode(t, read(freshOwner, "/me"), http.StatusOK, &after)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("GET-only product recovery changed owner/item/device checkpoint: before=%+v after=%+v", before, after)
	}
	for _, expected := range []agentcontext.FamilySharingItem{revision.Item, sibling} {
		var got struct {
			Item agentcontext.FamilySharingItem `json:"item"`
		}
		f24ProductDecode(t, read(freshOwner, "/compartments/"+before.CompartmentID+"/items/"+expected.ID),
			http.StatusOK, &got)
		if !reflect.DeepEqual(got.Item, expected) {
			t.Fatalf("reopened product item=%+v, want exact target/sibling=%+v", got.Item, expected)
		}
	}
	wrongDigest := strings.Repeat("f", 64)
	if wrongDigest == batch.BatchSHA256 {
		wrongDigest = strings.Repeat("e", 64)
	}
	for label, response := range map[string]f24ProductResponse{
		"stale digest":          read(freshOwner, "/devices/"+device.ID+"/ack?"+query(wrongDigest)),
		"other adult ACK":       read(freshOther, ackRoute),
		"other adult operation": read(freshOther, operationRoute),
	} {
		if response.status != http.StatusNotFound || response.header.Get("Cache-Control") != "no-store" ||
			strings.Contains(string(response.body), revision.Item.Body) {
			t.Fatalf("%s readback status=%d body=%s; want content-free no-store 404", label, response.status, response.body)
		}
	}
	var revoked struct {
		Device agentcontext.FamilySharingDevice `json:"device"`
	}
	f24ProductDecode(t, f24ProductRequest(t, secondClient, secondServer.URL, freshOwner, http.MethodPost,
		f24ProductFamilyPath+"/devices/"+device.ID+"/revoke", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
		}), http.StatusOK, &revoked)
	if revoked.Device.State != "revoked" {
		t.Fatalf("synthetic product device revocation=%+v", revoked.Device)
	}
	// The owner may still inspect the redacted committed operation for audit.
	// Revocation denies ACK recovery and any future device read/write; the
	// operation receipt itself does not act as a device credential.
	retainedOperation := read(freshOwner, operationRoute)
	var retained struct {
		Receipt agentcontext.FamilyDeviceSyncOperationReceipt `json:"receipt"`
	}
	f24ProductDecode(t, retainedOperation, http.StatusOK, &retained)
	if retained.Receipt != operation.Receipt || strings.Contains(string(retainedOperation.body), revision.Item.Body) {
		t.Fatalf("owner's revoked-device operation audit receipt changed: %+v", retained.Receipt)
	}
	for _, route := range []string{ackRoute, "/devices/" + device.ID + "/changes"} {
		response := read(freshOwner, route)
		if response.status != http.StatusGone || response.header.Get("Cache-Control") != "no-store" {
			t.Fatalf("revoked device route %s = %d; want no-store 410", route, response.status)
		}
	}
	if denied := f24ProductRequest(t, secondClient, secondServer.URL, freshOwner, http.MethodPost,
		f24ProductFamilyPath+"/devices/"+device.ID+"/sync", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
			"operation_id":     operationID, "item_id": item.ID, "base_version": item.Version,
			"title": item.Title, "body": revision.Item.Body, "confirm_synthetic_only": true,
		}); denied.status != http.StatusGone {
		t.Fatalf("explicit revoked-device sync replay = %d; want 410", denied.status)
	}
	var final agentcontext.FamilySharingOverview
	f24ProductDecode(t, read(freshOwner, "/me"), http.StatusOK, &final)
	if len(final.Items) != 2 || len(final.Devices) != 1 || final.Items[0].ID != before.Items[0].ID ||
		final.Items[1].ID != before.Items[1].ID || final.SyncCursor != before.SyncCursor ||
		final.Devices[0].Cursor != before.Devices[0].Cursor {
		t.Fatalf("revocation changed target/sibling or cursor: before=%+v final=%+v", before, final)
	}
	if status, err := secondStore.Status(ctx); err != nil || status.RealDataImportAllowed {
		t.Fatalf("underlying reopened store allowed real-data import: status=%+v error=%v", status, err)
	}
}
