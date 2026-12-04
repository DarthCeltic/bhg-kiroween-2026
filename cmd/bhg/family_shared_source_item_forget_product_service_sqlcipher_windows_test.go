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

// One item may be forgotten while its sibling still needs the same exact source.
// This is synthetic product composition, not a real-adult or secure-erasure test.
func TestProductServiceFamilyItemForgetRetainsSharedSourceAndSiblingAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, directory := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create synthetic product directory: %v", err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x7a}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	open := func(existing bool) (*workbenchRuntime, privatepersonal.Store, *sqlcipher.Connector, *httptest.Server, *http.Client) {
		store, connector := openProductServicePassportSQLCipherStore(t, ctx, path, key, existing)
		assertProductServicePassportStoreIsSynthetic(t, ctx, store)
		runtime, err := newWorkbenchRuntimeWithStorageRootsAndGmailServiceFactory(
			serviceRoot, markerRoot, "127.0.0.1:8787", defaultGmailServiceFactory,
			f24ProductFamilyAuthorizer{}, "http://localhost:8787")
		if err != nil {
			t.Fatalf("start synthetic product runtime: %v", err)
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
		if runtime.protectedWorkflows == nil || runtime.syntheticPassportStore != nil {
			t.Fatal("product startup did not mount normal family routes on the protected store")
		}
		server := httptest.NewServer(runtime.handler)
		t.Cleanup(func() { server.Close(); _ = runtime.Close(); _ = connector.Close() })
		return runtime, store, connector, server, server.Client()
	}
	closeService := func(runtime *workbenchRuntime, connector *sqlcipher.Connector, server *httptest.Server) {
		server.Close()
		if err := runtime.Close(); err != nil {
			t.Fatalf("close product runtime and store: %v", err)
		}
		if err := connector.Close(); err != nil {
			t.Fatalf("close SQLCipher connector: %v", err)
		}
	}

	first, firstStore, firstConnector, firstServer, firstClient := open(false)
	ownerSession, recipientSession := "f24-product-owner-first", "f24-product-other-first"
	call := func(session, method, route string, payload any) f24ProductResponse {
		return f24ProductRequest(t, firstClient, firstServer.URL, session, method, f24ProductFamilyPath+route, payload)
	}
	var owner, recipient agentcontext.FamilySharingOverview
	f24ProductDecode(t, call(ownerSession, http.MethodGet, "/me", nil), http.StatusOK, &owner)
	f24ProductDecode(t, call(recipientSession, http.MethodGet, "/me", nil), http.StatusOK, &recipient)
	if owner.AdultID == recipient.AdultID || owner.CompartmentID == recipient.CompartmentID {
		t.Fatal("synthetic owner and recipient need distinct compartments")
	}

	const sourceID = "synth-product-shared-item-source"
	const sourceRef = "synth-product-shared-item-reference"
	sourceBytes := []byte("Synthetic source holds target passage and sibling passage for separate citations.")
	targetQuote, siblingQuote := []byte("target passage"), []byte("sibling passage")
	targetStart, siblingStart := bytes.Index(sourceBytes, targetQuote), bytes.Index(sourceBytes, siblingQuote)
	if targetStart < 0 || siblingStart < 0 || targetStart == siblingStart {
		t.Fatal("synthetic source fixture needs two distinct exact passages")
	}
	custody, err := privatepersonal.NewSyntheticFamilySourceCustody(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, owner.AdultID, sourceID, sourceRef, sourceBytes); err != nil {
		t.Fatalf("save independent synthetic source custody: %v", err)
	}
	repository, err := privatepersonal.NewFamilySharingRepository(firstStore)
	if err != nil {
		t.Fatal(err)
	}
	linked := repository.(privatepersonal.FamilySharingSourceLinkedRepository)
	createCited := func(title, body string, start, end int) agentcontext.FamilySharingItem {
		t.Helper()
		item, err := linked.CreateSourceLinkedItem(ctx, owner.AdultID, title, body,
			privatepersonal.FamilySharingSourceSelection{
				SourceID: sourceID, SourceRef: sourceRef, StartByte: start, EndByte: end,
			}, true)
		if err != nil {
			t.Fatalf("save source-linked family item: %v", err)
		}
		return item
	}
	target := createCited("Synthetic shared-source target", "Synthetic target interpretation", targetStart, targetStart+len(targetQuote))
	sibling := createCited("Synthetic shared-source sibling", "Synthetic sibling interpretation", siblingStart, siblingStart+len(siblingQuote))
	if target.SourceID != sibling.SourceID || target.SourceRef != sibling.SourceRef ||
		target.CitationSHA256 == "" || sibling.CitationSHA256 == "" || target.CitationSHA256 == sibling.CitationSHA256 {
		t.Fatal("target and sibling need distinct exact citations to the same source")
	}

	var invited struct {
		Invitation agentcontext.FamilySharingInvitation `json:"invitation"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, "/invitations", map[string]any{
		"contract_version":   agentcontext.FamilySharingContractVersion,
		"recipient_adult_id": recipient.AdultID, "item_id": target.ID,
		"expected_item_version": target.Version, "expected_item_content_sha256": target.ContentSHA256,
		"scope":   agentcontext.FamilySharingScopePassportItemRead,
		"purpose": "Synthetic exact shared-source target review", "expires_in_seconds": 3600,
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
		t.Fatalf("recipient did not receive only the exact target citation: %+v", shared.Item)
	}
	previewRoute, confirmRoute := "/item-forget/preview", "/item-forget/confirm"
	previewPayload := map[string]any{"adult_id": owner.AdultID, "compartment_id": owner.CompartmentID, "item_id": target.ID}
	readPreview := func() privatepersonal.SyntheticFamilyItemForgetPreview {
		t.Helper()
		var envelope struct {
			ContractVersion string                                           `json:"contract_version"`
			Preview         privatepersonal.SyntheticFamilyItemForgetPreview `json:"preview"`
		}
		response := call(ownerSession, http.MethodPost, previewRoute, previewPayload)
		f24ProductDecode(t, response, http.StatusOK, &envelope)
		if envelope.ContractVersion != "bhg.family-item-forget.v1" ||
			strings.Contains(string(response.body), target.Body) || strings.Contains(string(response.body), target.Quote) {
			t.Fatal("item-forget preview returned unexpected contract or protected target text")
		}
		return envelope.Preview
	}
	preview := readPreview()
	if preview.AdultID != owner.AdultID || preview.CompartmentID != owner.CompartmentID ||
		preview.ItemID != target.ID || preview.ItemVersion != target.Version ||
		preview.ItemContentSHA256 != target.ContentSHA256 || preview.ItemCitationSHA256 != target.CitationSHA256 ||
		preview.SourceID != sourceID || preview.SourceRef != sourceRef || preview.SourceSHA256 != target.SourceSHA256 ||
		preview.StoreID == "" ||
		preview.SourceDisposition != "retain_for_sibling" ||
		len(preview.SourceSiblingItemIDs) != 1 || preview.SourceSiblingItemIDs[0] != sibling.ID ||
		len(preview.ActiveGrantIDs) != 1 || preview.ActiveGrantIDs[0] != accepted.Grant.ID {
		t.Fatalf("product preview did not bind exact shared source, sibling, and active grant: %+v", preview)
	}
	forgetPayload := func(review privatepersonal.SyntheticFamilyItemForgetPreview) map[string]any {
		return map[string]any{"contract_version": "bhg.family-item-forget.v1", "preview": review, "confirmed": true}
	}
	if blocked := call(ownerSession, http.MethodPost, confirmRoute, forgetPayload(preview)); blocked.status != http.StatusConflict {
		t.Fatalf("active grant item forget = %d; want conflict", blocked.status)
	}
	var revoked struct {
		Grant agentcontext.FamilySharingGrant `json:"grant"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, "/grants/"+accepted.Grant.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_grant": true,
	}), http.StatusOK, &revoked)
	if revoked.Grant.State != "revoked" {
		t.Fatalf("exact synthetic grant was not revoked: %+v", revoked.Grant)
	}
	if stale := call(ownerSession, http.MethodPost, confirmRoute, forgetPayload(preview)); stale.status != http.StatusConflict {
		t.Fatalf("pre-revocation item preview = %d; want stale conflict", stale.status)
	}
	preview = readPreview()
	if preview.SourceDisposition != "retain_for_sibling" || len(preview.ActiveGrantIDs) != 0 ||
		len(preview.SourceSiblingItemIDs) != 1 || preview.SourceSiblingItemIDs[0] != sibling.ID ||
		len(preview.LinkedGrantIDs) != 1 || preview.LinkedGrantIDs[0] != accepted.Grant.ID {
		t.Fatalf("post-revocation preview changed shared-source disposition or grant closure: %+v", preview)
	}
	var forgotten struct {
		ContractVersion string                                          `json:"contract_version"`
		Result          privatepersonal.SyntheticFamilyItemForgetResult `json:"result"`
	}
	response := call(ownerSession, http.MethodPost, confirmRoute, forgetPayload(preview))
	f24ProductDecode(t, response, http.StatusOK, &forgotten)
	if forgotten.ContractVersion != "bhg.family-item-forget.v1" ||
		forgotten.Result.ItemID != target.ID || !forgotten.Result.ItemAbsentFromActiveStore ||
		forgotten.Result.SourceDisposition != "retain_for_sibling" || forgotten.Result.SourceAbsentFromActiveStore ||
		forgotten.Result.StoreRevision != preview.StoreRevision ||
		forgotten.Result.Scope != "active_store_only" || forgotten.Result.ErasureClaim != "not_securely_erased" ||
		forgotten.Result.RecipientCopies != "not_claimed_or_verified" ||
		strings.Contains(string(response.body), target.Body) || strings.Contains(string(response.body), target.Quote) {
		t.Fatalf("product item-forget result widened its claim or disclosed target content: %+v", forgotten.Result)
	}
	closeService(first, firstConnector, firstServer)

	second, secondStore, secondConnector, secondServer, secondClient := open(true)
	defer closeService(second, secondConnector, secondServer)
	reads := 0
	read := func(session, route string) f24ProductResponse {
		reads++
		return f24ProductRequest(t, secondClient, secondServer.URL, session, http.MethodGet, f24ProductFamilyPath+route, nil)
	}
	freshOwner, freshRecipient := "f24-product-owner-fresh", "f24-product-other-fresh"
	var recovered agentcontext.FamilySharingOverview
	f24ProductDecode(t, read(freshOwner, "/me"), http.StatusOK, &recovered)
	if recovered.AdultID != owner.AdultID || recovered.CompartmentID != owner.CompartmentID ||
		len(recovered.Items) != 1 || recovered.Items[0].ID != sibling.ID ||
		recovered.Items[0].ContentSHA256 != sibling.ContentSHA256 ||
		len(recovered.OutgoingGrants) != 0 {
		t.Fatalf("reopened owner inventory=%+v; want only intact sibling and no target grant", recovered)
	}
	var recoveredSibling struct {
		Item agentcontext.FamilySharingItem `json:"item"`
	}
	f24ProductDecode(t, read(freshOwner, "/compartments/"+owner.CompartmentID+"/items/"+sibling.ID),
		http.StatusOK, &recoveredSibling)
	if !reflect.DeepEqual(recoveredSibling.Item, sibling) {
		t.Fatalf("reopened sibling changed exact item or shared-source citation: %+v", recoveredSibling.Item)
	}
	for label, denied := range map[string]f24ProductResponse{
		"forgotten owner item": read(freshOwner, "/compartments/"+owner.CompartmentID+"/items/"+target.ID),
		"revoked recipient":    read(freshRecipient, grantRoute),
	} {
		if denied.status != http.StatusNotFound || denied.header.Get("Cache-Control") != "no-store" ||
			strings.Contains(string(denied.body), target.Body) || strings.Contains(string(denied.body), target.Quote) {
			t.Fatalf("%s after SQLCipher reopen = %d %s; want content-free 404", label, denied.status, denied.body)
		}
	}
	var sourceStatus struct {
		Status privatepersonal.SyntheticFamilySourceStatus `json:"status"`
	}
	f24ProductDecode(t, read(freshOwner, "/sources/"+sourceID+"/references/"+sourceRef+"/status"),
		http.StatusOK, &sourceStatus)
	if !sourceStatus.Status.SourcePresent || sourceStatus.Status.AdultID != owner.AdultID ||
		sourceStatus.Status.CompartmentID != owner.CompartmentID ||
		sourceStatus.Status.SourceID != sourceID || sourceStatus.Status.SourceRef != sourceRef ||
		sourceStatus.Status.StoreID != preview.StoreID || sourceStatus.Status.StoreRevision < forgotten.Result.StoreRevision {
		t.Fatalf("shared sibling source custody status changed after item forget: %+v", sourceStatus.Status)
	}
	if reads != 5 {
		t.Fatalf("reopened recovery issued %d requests; want GET-only overview, sibling, two denials, and shared source", reads)
	}
	reopenedCustody, err := privatepersonal.NewSyntheticFamilySourceCustody(secondStore)
	if err != nil {
		t.Fatal(err)
	}
	retained, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, sourceID, sourceRef)
	if err != nil || retained.CompartmentID != owner.CompartmentID || !bytes.Equal(retained.Bytes, sourceBytes) {
		t.Fatalf("exact shared source bytes did not survive product store reopen: source=%+v error=%v", retained, err)
	}
	assertProductServicePassportStoreIsSynthetic(t, ctx, secondStore)
}
