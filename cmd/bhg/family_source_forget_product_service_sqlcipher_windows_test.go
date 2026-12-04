//go:build windows && cgo && bhg_sqlcipher

package main

import (
	"bytes"
	"context"
	"errors"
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

// The mounted FamilySourceForgetPanel uses these normal routes. Its synthetic
// SQLCipher status adapter exercises productService composition with separate
// recipient and device revocation, but neither adult identity nor pairing is qualified.
func TestProductServiceFamilySourceForgetRevocationReadbackSurvivesSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, directory := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create synthetic product directory: %v", err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x79}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	open := func(existing bool) (*workbenchRuntime, privatepersonal.Store, *sqlcipher.Connector, *httptest.Server) {
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, path, key, existing)
		assertProductServicePassportStoreIsSynthetic(t, ctx, store)
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			f24ProductFamilyAuthorizer{}, "http://localhost:8787")
		if err != nil {
			t.Fatalf("start synthetic Workbench product runtime: %v", err)
		}
		t.Cleanup(func() { _ = runtime.Close() })
		service := productService{
			packageFamily: "synthetic.bhg.testfamily",
			protectedWorkflowOpener: productServiceProtectedWorkflowOpenerFunc(func(_ context.Context, gotRoot string) (privatepersonal.Store, error) {
				if gotRoot != dataRoot {
					t.Fatalf("product service data root=%q, want %q", gotRoot, dataRoot)
				}
				return f24ProductTestStore{Store: store}, nil
			}),
		}
		if err := service.configureProtectedWorkflows(ctx, runtime, dataRoot); err != nil {
			t.Fatalf("compose productService source-forget routes: %v", err)
		}
		if runtime.protectedWorkflows == nil || runtime.syntheticPassportStore != nil {
			t.Fatal("product startup did not mount normal store-backed family API")
		}
		server := httptest.NewServer(runtime.handler)
		t.Cleanup(server.Close)
		return runtime, store, connector, server
	}
	closeService := func(runtime *workbenchRuntime, connector *sqlcipher.Connector, server *httptest.Server) {
		server.Close()
		if err := runtime.Close(); err != nil {
			t.Fatalf("close productService runtime: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Fatalf("close SQLCipher connector: %v", err)
		}
	}

	first, firstStore, firstConnector, firstServer := open(false)
	ownerSession, recipientSession := "f24-product-owner-first", "f24-product-other-first"
	call := func(session, method, route string, payload any) f24ProductResponse {
		return f24ProductRequest(t, firstServer.Client(), firstServer.URL, session, method, f24ProductFamilyPath+route, payload)
	}
	var owner, recipient agentcontext.FamilySharingOverview
	f24ProductDecode(t, call(ownerSession, http.MethodGet, "/me", nil), http.StatusOK, &owner)
	f24ProductDecode(t, call(recipientSession, http.MethodGet, "/me", nil), http.StatusOK, &recipient)
	if owner.AdultID == recipient.AdultID || owner.CompartmentID == recipient.CompartmentID {
		t.Fatal("synthetic owner and recipient need distinct compartments")
	}
	const targetSourceID = "synth-product-source-only-target"
	const targetSourceRef = "synth-product-source-only-reference"
	const siblingSourceID = "synth-product-source-only-sibling"
	const siblingSourceRef = "synth-product-sibling-reference"
	targetBytes := []byte("Synthetic shared source contains one exact selected passage.")
	siblingBytes := []byte("Synthetic private sibling source preserves its separate cited passage.")
	targetQuote, siblingQuote := []byte("exact selected passage"), []byte("separate cited passage")
	targetStart, siblingStart := bytes.Index(targetBytes, targetQuote), bytes.Index(siblingBytes, siblingQuote)
	if targetStart < 0 || siblingStart < 0 {
		t.Fatal("synthetic source fixture lacks its cited passage")
	}
	custody, err := privatepersonal.NewSyntheticFamilySourceCustody(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []struct {
		id, ref string
		body    []byte
	}{
		{targetSourceID, targetSourceRef, targetBytes},
		{siblingSourceID, siblingSourceRef, siblingBytes},
	} {
		if _, err := custody.SaveSyntheticFamilySource(ctx, owner.AdultID, source.id, source.ref, source.body); err != nil {
			t.Fatalf("save independent synthetic source: %v", err)
		}
	}
	repository, err := privatepersonal.NewFamilySharingRepository(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	linked := repository.(privatepersonal.FamilySharingSourceLinkedRepository)
	createCited := func(title, body, sourceID, sourceRef string, start, end int) agentcontext.FamilySharingItem {
		t.Helper()
		item, err := linked.CreateSourceLinkedItem(ctx, owner.AdultID, title, body,
			privatepersonal.FamilySharingSourceSelection{SourceID: sourceID, SourceRef: sourceRef,
				StartByte: start, EndByte: end}, true)
		if err != nil {
			t.Fatalf("create synthetic cited item: %v", err)
		}
		return item
	}
	target := createCited("Synthetic product source-only target", "Synthetic retained target interpretation",
		targetSourceID, targetSourceRef, targetStart, targetStart+len(targetQuote))
	sibling := createCited("Synthetic product cited sibling", "Synthetic private sibling interpretation",
		siblingSourceID, siblingSourceRef, siblingStart, siblingStart+len(siblingQuote))
	if target.CitationSHA256 == "" || sibling.CitationSHA256 == "" || target.SourceID == sibling.SourceID {
		t.Fatal("target and sibling need distinct exact synthetic citations")
	}
	var invited struct {
		Invitation agentcontext.FamilySharingInvitation `json:"invitation"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, "/invitations", map[string]any{
		"contract_version":   agentcontext.FamilySharingContractVersion,
		"recipient_adult_id": recipient.AdultID, "item_id": target.ID,
		"expected_item_version": target.Version, "expected_item_content_sha256": target.ContentSHA256,
		"scope":   agentcontext.FamilySharingScopePassportItemRead,
		"purpose": "Synthetic exact source-cited item review", "expires_in_seconds": 3600,
		"confirm_exact_share": true,
	}), http.StatusCreated, &invited)
	var accepted struct {
		Grant agentcontext.FamilySharingGrant `json:"grant"`
	}
	f24ProductDecode(t, call(recipientSession, http.MethodPost, "/invitations/"+invited.Invitation.ID+"/accept", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	}), http.StatusOK, &accepted)
	grantRoute := "/grants/" + accepted.Grant.ID + "/items/" + target.ID
	var shared struct {
		Item agentcontext.FamilySharingItem `json:"item"`
	}
	f24ProductDecode(t, call(recipientSession, http.MethodGet, grantRoute, nil), http.StatusOK, &shared)
	if shared.Item.ID != target.ID || shared.Item.FamilySharingSourceCitation != target.FamilySharingSourceCitation {
		t.Fatalf("recipient read did not return only the exact target citation: %+v", shared.Item)
	}
	var registeredDevice struct {
		Device agentcontext.FamilySharingDevice `json:"device"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, "/devices", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"label":            "Synthetic source-forget device", "confirm_synthetic_only": true,
	}), http.StatusCreated, &registeredDevice)
	if registeredDevice.Device.State != "active" || registeredDevice.Device.AdultID != owner.AdultID ||
		registeredDevice.Device.CompartmentID != owner.CompartmentID {
		t.Fatalf("synthetic device was not scoped to the exact owner: %+v", registeredDevice.Device)
	}
	sourceRoute := "/sources/" + targetSourceID + "/references/" + targetSourceRef
	readPreview := func() privatepersonal.SyntheticFamilySourceForgetPreview {
		t.Helper()
		var envelope struct {
			ContractVersion string                                             `json:"contract_version"`
			Preview         privatepersonal.SyntheticFamilySourceForgetPreview `json:"preview"`
		}
		response := call(ownerSession, http.MethodGet, sourceRoute+"/forget/preview", nil)
		f24ProductDecode(t, response, http.StatusOK, &envelope)
		if envelope.ContractVersion != "bhg.family-source-forget.v1" ||
			strings.Contains(string(response.body), string(targetQuote)) {
			t.Fatal("source-forget preview did not have the exact metadata-only UI contract")
		}
		return envelope.Preview
	}
	beforeRevoke := readPreview()
	if beforeRevoke.AdultID != owner.AdultID || beforeRevoke.CompartmentID != owner.CompartmentID ||
		beforeRevoke.SourceID != targetSourceID || beforeRevoke.SourceRef != targetSourceRef ||
		len(beforeRevoke.LinkedItemIDs) != 1 || beforeRevoke.LinkedItemIDs[0] != target.ID ||
		len(beforeRevoke.ActiveGrantIDs) != 1 || beforeRevoke.ActiveGrantIDs[0] != accepted.Grant.ID {
		t.Fatalf("product source preview did not bind exact active share: %+v", beforeRevoke)
	}
	forgetPayload := func(preview privatepersonal.SyntheticFamilySourceForgetPreview) map[string]any {
		return map[string]any{"contract_version": "bhg.family-source-forget.v1",
			"preview": preview, "confirm_exact_source_forget": true}
	}
	if blocked := call(ownerSession, http.MethodPost, sourceRoute+"/forget", forgetPayload(beforeRevoke)); blocked.status != http.StatusConflict {
		t.Fatalf("source forget with active recipient grant = %d; want conflict", blocked.status)
	}
	var revoked struct {
		Grant agentcontext.FamilySharingGrant `json:"grant"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, "/grants/"+accepted.Grant.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_grant": true,
	}), http.StatusOK, &revoked)
	if revoked.Grant.State != "revoked" {
		t.Fatalf("explicit owner revocation was not retained: %+v", revoked.Grant)
	}
	var revokedDevice struct {
		Device agentcontext.FamilySharingDevice `json:"device"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, "/devices/"+registeredDevice.Device.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
	}), http.StatusOK, &revokedDevice)
	if revokedDevice.Device.ID != registeredDevice.Device.ID || revokedDevice.Device.State != "revoked" ||
		revokedDevice.Device.RevokedAt == nil {
		t.Fatalf("explicit owner device revocation was not retained: %+v", revokedDevice.Device)
	}
	if stale := call(ownerSession, http.MethodPost, sourceRoute+"/forget", forgetPayload(beforeRevoke)); stale.status != http.StatusConflict {
		t.Fatalf("pre-revocation preview stayed writable after grant changed = %d", stale.status)
	}
	preview := readPreview()
	if preview.StoreID != beforeRevoke.StoreID || preview.StoreRevision != beforeRevoke.StoreRevision ||
		preview.FamilyRevision <= beforeRevoke.FamilyRevision || len(preview.ActiveGrantIDs) != 0 ||
		len(preview.PendingInvitationIDs) != 0 || len(preview.LinkedItemIDs) != 1 || preview.LinkedItemIDs[0] != target.ID {
		t.Fatalf("source preview after grant revoke = %+v; want current exact scope", preview)
	}
	var forgotten struct {
		ContractVersion string                                            `json:"contract_version"`
		Result          privatepersonal.SyntheticFamilySourceForgetResult `json:"result"`
	}
	response := call(ownerSession, http.MethodPost, sourceRoute+"/forget", forgetPayload(preview))
	f24ProductDecode(t, response, http.StatusOK, &forgotten)
	if forgotten.ContractVersion != "bhg.family-source-forget.v1" ||
		!forgotten.Result.SourceRemoved || !forgotten.Result.SourceAbsentFromActiveStore ||
		forgotten.Result.SourceID != targetSourceID || forgotten.Result.SourceRef != targetSourceRef ||
		len(forgotten.Result.LinkedItemIDsRetained) != 1 || forgotten.Result.LinkedItemIDsRetained[0] != target.ID ||
		forgotten.Result.Scope != "active_store_only" || forgotten.Result.BackupClaim != "not_managed_or_verified" ||
		forgotten.Result.ErasureClaim != "not_securely_erased" || forgotten.Result.RecipientCopies != "not_claimed_or_verified" ||
		strings.Contains(string(response.body), target.Body) || strings.Contains(string(response.body), string(targetQuote)) {
		t.Fatalf("source-only forget result was not exact and redacted: %+v", forgotten.Result)
	}
	closeService(first, firstConnector, firstServer)

	second, secondStore, secondConnector, secondServer := open(true)
	defer closeService(second, secondConnector, secondServer)
	reads := 0
	read := func(session, route string) f24ProductResponse {
		reads++
		return f24ProductRequest(t, secondServer.Client(), secondServer.URL, session, http.MethodGet, f24ProductFamilyPath+route, nil)
	}
	freshOwner, freshRecipient := "f24-product-owner-fresh", "f24-product-other-fresh"
	var ownerReadback agentcontext.FamilySharingOverview
	f24ProductDecode(t, read(freshOwner, "/me"), http.StatusOK, &ownerReadback)
	if ownerReadback.AdultID != owner.AdultID || ownerReadback.CompartmentID != owner.CompartmentID ||
		len(ownerReadback.Items) != 2 || len(ownerReadback.OutgoingGrants) != 1 ||
		ownerReadback.OutgoingGrants[0].ID != accepted.Grant.ID || ownerReadback.OutgoingGrants[0].State != "revoked" ||
		len(ownerReadback.Devices) != 1 || !reflect.DeepEqual(ownerReadback.Devices[0], revokedDevice.Device) {
		t.Fatalf("reopened owner lost retained item metadata or revoked grant: %+v", ownerReadback)
	}
	seen := map[string]bool{}
	for _, item := range ownerReadback.Items {
		seen[item.ID] = true
	}
	if !seen[target.ID] || !seen[sibling.ID] {
		t.Fatalf("source-only forget removed target or sibling metadata: %+v", ownerReadback.Items)
	}
	var recoveredSibling struct {
		Item agentcontext.FamilySharingItem `json:"item"`
	}
	f24ProductDecode(t, read(freshOwner, "/compartments/"+owner.CompartmentID+"/items/"+sibling.ID),
		http.StatusOK, &recoveredSibling)
	if !reflect.DeepEqual(recoveredSibling.Item, sibling) {
		t.Fatalf("sibling wording/citation changed after product restart: %+v", recoveredSibling.Item)
	}
	for label, denied := range map[string]f24ProductResponse{
		"owner cited target": read(freshOwner, "/compartments/"+owner.CompartmentID+"/items/"+target.ID),
		"revoked recipient":  read(freshRecipient, grantRoute),
		"revoked device":     read(freshOwner, "/devices/"+registeredDevice.Device.ID+"/changes"),
	} {
		want := http.StatusServiceUnavailable
		if label == "revoked recipient" {
			want = http.StatusNotFound
		} else if label == "revoked device" {
			want = http.StatusGone
		}
		if denied.status != want || denied.header.Get("Cache-Control") != "no-store" ||
			strings.Contains(string(denied.body), target.Body) || strings.Contains(string(denied.body), string(targetQuote)) {
			t.Fatalf("%s after product restart = %d %s; want content-free denial %d", label, denied.status, denied.body, want)
		}
	}
	statusRoute := func(id, ref string) string { return "/sources/" + id + "/references/" + ref + "/status" }
	readStatus := func(id, ref string) privatepersonal.SyntheticFamilySourceStatus {
		t.Helper()
		var envelope struct {
			ContractVersion string                                      `json:"contract_version"`
			Status          privatepersonal.SyntheticFamilySourceStatus `json:"status"`
		}
		f24ProductDecode(t, read(freshOwner, statusRoute(id, ref)), http.StatusOK, &envelope)
		if envelope.ContractVersion != "bhg.family-source-forget.v1" {
			t.Fatalf("reopened source status contract = %q", envelope.ContractVersion)
		}
		return envelope.Status
	}
	targetStatus, siblingStatus := readStatus(targetSourceID, targetSourceRef), readStatus(siblingSourceID, siblingSourceRef)
	if targetStatus.SourcePresent || !siblingStatus.SourcePresent ||
		targetStatus.AdultID != owner.AdultID || siblingStatus.AdultID != owner.AdultID ||
		targetStatus.CompartmentID != owner.CompartmentID || siblingStatus.CompartmentID != owner.CompartmentID ||
		targetStatus.StoreID != preview.StoreID || siblingStatus.StoreID != preview.StoreID ||
		targetStatus.StoreRevision != siblingStatus.StoreRevision || targetStatus.StoreRevision < forgotten.Result.StoreRevision {
		t.Fatalf("reopened exact source statuses target=%+v sibling=%+v", targetStatus, siblingStatus)
	}
	var cited struct {
		ContractVersion string                                        `json:"contract_version"`
		CitedSources    []privatepersonal.SyntheticFamilySourceStatus `json:"cited_sources"`
	}
	citedResponse := read(freshOwner, "/sources/cited-status")
	f24ProductDecode(t, citedResponse, http.StatusOK, &cited)
	if cited.ContractVersion != "bhg.family-source-forget.v1" || len(cited.CitedSources) != 2 ||
		strings.Contains(string(citedResponse.body), string(targetQuote)) ||
		strings.Contains(string(citedResponse.body), string(siblingQuote)) {
		t.Fatalf("product UI cited-source listing was not two metadata-only rows: %s", citedResponse.body)
	}
	statusBySource := make(map[string]privatepersonal.SyntheticFamilySourceStatus, len(cited.CitedSources))
	for _, status := range cited.CitedSources {
		statusBySource[status.SourceID+"/"+status.SourceRef] = status
	}
	if len(statusBySource) != 2 ||
		!reflect.DeepEqual(statusBySource[targetSourceID+"/"+targetSourceRef], targetStatus) ||
		!reflect.DeepEqual(statusBySource[siblingSourceID+"/"+siblingSourceRef], siblingStatus) {
		t.Fatalf("product UI cited-source listing changed exact target/sibling status: %+v", cited.CitedSources)
	}
	if reads != 8 {
		t.Fatalf("reopened readback made %d requests; want eight GETs and no write", reads)
	}
	reopenedCustody, err := privatepersonal.NewSyntheticFamilySourceCustody(secondStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, targetSourceID, targetSourceRef); !errors.Is(err, privatepersonal.ErrUnavailable) {
		t.Fatalf("target source bytes remained in active SQLCipher store: %v", err)
	}
	retained, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, siblingSourceID, siblingSourceRef)
	if err != nil || retained.CompartmentID != owner.CompartmentID || !bytes.Equal(retained.Bytes, siblingBytes) {
		t.Fatalf("sibling source custody did not survive SQLCipher reopen: source=%+v error=%v", retained, err)
	}
	assertProductServicePassportStoreIsSynthetic(t, ctx, secondStore)
}
