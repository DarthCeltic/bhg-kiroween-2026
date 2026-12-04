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

// This tests productService and Workbench runtime composition using the same
// tagged synthetic identity/status adapters as the F24 product test. It does
// not enable real family identity, source import, or physical erasure.
func TestProductServiceFamilyItemAndExclusiveSourceForgetSurvivesSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	serviceRoot, markerRoot, dataRoot := filepath.Join(root, "service"), filepath.Join(root, "runtime"), filepath.Join(root, "protected")
	for _, directory := range []string{serviceRoot, markerRoot, dataRoot} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatalf("create synthetic product directory: %v", err)
		}
	}
	path := filepath.Join(dataRoot, "private-personal.sqlcipher")
	key := bytes.Repeat([]byte{0x75}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	open := func(existing bool) (*workbenchRuntime, privatepersonal.Store, *sqlcipher.Connector, *httptest.Server, *http.Client) {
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
			t.Fatalf("compose product service synthetic family store: %v", err)
		}
		if runtime.protectedWorkflows == nil || runtime.syntheticPassportStore != nil {
			t.Fatal("product startup did not mount the normal family/store API composition")
		}
		server := httptest.NewServer(runtime.handler)
		t.Cleanup(server.Close)
		return runtime, store, connector, server, server.Client()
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

	first, firstStore, firstConnector, firstServer, firstClient := open(false)
	ownerSession, recipientSession := "f24-product-owner-first", "f24-product-other-first"
	call := func(session, method, route string, payload any) f24ProductResponse {
		return f24ProductRequest(t, firstClient, firstServer.URL, session, method, f24ProductFamilyPath+route, payload)
	}
	var owner, recipient agentcontext.FamilySharingOverview
	f24ProductDecode(t, call(ownerSession, http.MethodGet, "/me", nil), http.StatusOK, &owner)
	f24ProductDecode(t, call(recipientSession, http.MethodGet, "/me", nil), http.StatusOK, &recipient)
	if owner.AdultID == recipient.AdultID || owner.CompartmentID == recipient.CompartmentID {
		t.Fatal("synthetic owner and recipient must have distinct private compartments")
	}

	const targetSourceID = "synth-product-forget-target-source"
	const targetSourceRef = "synth-product-forget-target-reference"
	const siblingSourceID = "synth-product-forget-sibling-source"
	const siblingSourceRef = "synth-product-forget-sibling-reference"
	targetBytes := []byte("Synthetic target source has one exact reviewed passage.")
	siblingBytes := []byte("Synthetic sibling source has a separate exact cited passage.")
	targetQuote, siblingQuote := []byte("exact reviewed passage"), []byte("separate exact cited passage")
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
			t.Fatalf("save independent synthetic family source: %v", err)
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
			t.Fatalf("create source-cited family item: %v", err)
		}
		return item
	}
	target := createCited("Synthetic product forgotten item", "Synthetic target interpretation", targetSourceID,
		targetSourceRef, targetStart, targetStart+len(targetQuote))
	sibling := createCited("Synthetic product surviving sibling", "Synthetic sibling interpretation", siblingSourceID,
		siblingSourceRef, siblingStart, siblingStart+len(siblingQuote))
	if target.CitationSHA256 == "" || sibling.CitationSHA256 == "" || target.SourceID == sibling.SourceID {
		t.Fatalf("synthetic target and sibling need independent exact citations: target=%+v sibling=%+v", target, sibling)
	}
	var invited struct {
		Invitation agentcontext.FamilySharingInvitation `json:"invitation"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, "/invitations", map[string]any{
		"contract_version":   agentcontext.FamilySharingContractVersion,
		"recipient_adult_id": recipient.AdultID, "item_id": target.ID,
		"expected_item_version": target.Version, "expected_item_content_sha256": target.ContentSHA256,
		"scope":   agentcontext.FamilySharingScopePassportItemRead,
		"purpose": "Synthetic exact target citation review", "expires_in_seconds": 3600,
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
		t.Fatalf("recipient was not limited to exact shared target citation: %+v", shared.Item)
	}
	var revoked struct {
		Grant agentcontext.FamilySharingGrant `json:"grant"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, "/grants/"+accepted.Grant.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_grant": true,
	}), http.StatusOK, &revoked)
	if revoked.Grant.State != "revoked" {
		t.Fatalf("exact synthetic recipient grant was not revoked: %+v", revoked.Grant)
	}
	if denied := call(recipientSession, http.MethodGet, grantRoute, nil); denied.status != http.StatusNotFound ||
		denied.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("recipient access after explicit revocation=%d; want no-store 404", denied.status)
	}
	previewRoute, confirmRoute := "/item-forget/preview", "/item-forget/confirm"
	var review struct {
		Preview privatepersonal.SyntheticFamilyItemForgetPreview `json:"preview"`
	}
	f24ProductDecode(t, call(ownerSession, http.MethodPost, previewRoute, map[string]any{
		"adult_id": owner.AdultID, "compartment_id": owner.CompartmentID, "item_id": target.ID,
	}), http.StatusOK, &review)
	preview := review.Preview
	if preview.AdultID != owner.AdultID || preview.CompartmentID != owner.CompartmentID ||
		preview.ItemID != target.ID || preview.ItemCitationSHA256 != target.CitationSHA256 ||
		preview.SourceID != targetSourceID || preview.SourceRef != targetSourceRef ||
		preview.SourceDisposition != "remove_exclusive" || len(preview.SourceSiblingItemIDs) != 0 ||
		len(preview.ActiveGrantIDs) != 0 || len(preview.PendingInvitationIDs) != 0 ||
		len(preview.LinkedGrantIDs) != 1 || preview.LinkedGrantIDs[0] != accepted.Grant.ID {
		t.Fatalf("exact reviewed item/source/closed-grant preview=%+v", preview)
	}
	var forgotten struct {
		Result privatepersonal.SyntheticFamilyItemForgetResult `json:"result"`
	}
	forgetResponse := call(ownerSession, http.MethodPost, confirmRoute, map[string]any{
		"contract_version": "bhg.family-item-forget.v1", "preview": preview, "confirmed": true,
	})
	f24ProductDecode(t, forgetResponse, http.StatusOK, &forgotten)
	if forgotten.Result.ItemID != target.ID || !forgotten.Result.ItemAbsentFromActiveStore ||
		forgotten.Result.SourceDisposition != "remove_exclusive" || !forgotten.Result.SourceAbsentFromActiveStore ||
		forgotten.Result.Scope != "active_store_only" || forgotten.Result.ErasureClaim != "not_securely_erased" ||
		forgotten.Result.RecipientCopies != "not_claimed_or_verified" ||
		strings.Contains(string(forgetResponse.body), target.Body) || strings.Contains(string(forgetResponse.body), target.Quote) {
		t.Fatalf("confirmed synthetic item/source forget did not return bounded redacted result: %+v", forgotten.Result)
	}
	closeService(first, firstConnector, firstServer)

	second, secondStore, secondConnector, secondServer, secondClient := open(true)
	defer closeService(second, secondConnector, secondServer)
	freshOwner, freshRecipient := "f24-product-owner-fresh", "f24-product-other-fresh"
	reads := 0
	read := func(session, route string) f24ProductResponse {
		reads++
		return f24ProductRequest(t, secondClient, secondServer.URL, session, http.MethodGet, f24ProductFamilyPath+route, nil)
	}
	var recovered agentcontext.FamilySharingOverview
	f24ProductDecode(t, read(freshOwner, "/me"), http.StatusOK, &recovered)
	if recovered.AdultID != owner.AdultID || recovered.CompartmentID != owner.CompartmentID ||
		len(recovered.Items) != 1 || recovered.Items[0].ID != sibling.ID ||
		recovered.Items[0].ContentSHA256 != sibling.ContentSHA256 {
		t.Fatalf("reopened product owner item inventory=%+v; want only intact sibling", recovered)
	}
	var recoveredSibling struct {
		Item agentcontext.FamilySharingItem `json:"item"`
	}
	f24ProductDecode(t, read(freshOwner, "/compartments/"+owner.CompartmentID+"/items/"+sibling.ID),
		http.StatusOK, &recoveredSibling)
	if !reflect.DeepEqual(recoveredSibling.Item, sibling) {
		t.Fatalf("reopened product sibling item/citation=%+v; want exact citation %+v", recoveredSibling.Item, sibling)
	}
	targetRead := read(freshOwner, "/compartments/"+owner.CompartmentID+"/items/"+target.ID)
	recipientRead := read(freshRecipient, grantRoute)
	for label, response := range map[string]f24ProductResponse{
		"forgotten owner item":     targetRead,
		"revoked former recipient": recipientRead,
	} {
		if response.status != http.StatusNotFound || response.header.Get("Cache-Control") != "no-store" ||
			strings.Contains(string(response.body), target.Body) || strings.Contains(string(response.body), target.Quote) {
			t.Fatalf("%s after product restart=%d %s; want content-free no-store 404", label, response.status, response.body)
		}
	}
	statusRoute := func(id, ref string) string { return "/sources/" + id + "/references/" + ref + "/status" }
	readStatus := func(id, ref string) privatepersonal.SyntheticFamilySourceStatus {
		t.Helper()
		var envelope struct {
			Status privatepersonal.SyntheticFamilySourceStatus `json:"status"`
		}
		f24ProductDecode(t, read(freshOwner, statusRoute(id, ref)), http.StatusOK, &envelope)
		return envelope.Status
	}
	targetStatus := readStatus(targetSourceID, targetSourceRef)
	siblingStatus := readStatus(siblingSourceID, siblingSourceRef)
	if targetStatus.SourcePresent || !siblingStatus.SourcePresent ||
		targetStatus.AdultID != owner.AdultID || siblingStatus.AdultID != owner.AdultID ||
		targetStatus.CompartmentID != owner.CompartmentID || siblingStatus.CompartmentID != owner.CompartmentID ||
		targetStatus.StoreID != siblingStatus.StoreID || targetStatus.StoreRevision != siblingStatus.StoreRevision {
		t.Fatalf("reopened product source states target=%+v sibling=%+v", targetStatus, siblingStatus)
	}
	if reads != 6 {
		t.Fatalf("reopened product readback issued %d requests; want GET overview, sibling, owner/recipient denial, and two statuses", reads)
	}
	reopenedCustody, err := privatepersonal.NewSyntheticFamilySourceCustody(secondStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, targetSourceID, targetSourceRef); !errors.Is(err, privatepersonal.ErrUnavailable) {
		t.Fatalf("target source bytes remained in active SQLCipher store: %v", err)
	}
	retained, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, siblingSourceID, siblingSourceRef)
	if err != nil || !bytes.Equal(retained.Bytes, siblingBytes) || retained.CompartmentID != owner.CompartmentID {
		t.Fatalf("sibling source custody did not survive SQLCipher reopen: source=%+v error=%v", retained, err)
	}
	if status, err := secondStore.Status(ctx); err != nil || status.RealDataImportAllowed {
		t.Fatalf("reopened underlying SQLCipher store enabled real-data import: status=%+v error=%v", status, err)
	}
}
