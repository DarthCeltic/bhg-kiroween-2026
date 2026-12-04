//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestFamilySourceForgetLostResponseReconcilesAfterSQLCipherRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-lost-source-forget.sqlcipher")
	key := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	const ownerSession = "synthetic-lost-forget-owner-session"
	const recipientSession = "synthetic-lost-forget-recipient-session"
	const ownerID = "adult-synth-lost-forget-owner"
	const recipientID = "adult-synth-lost-forget-recipient"
	const targetSourceID = "synth-lost-forget-target-source"
	const targetSourceRef = "synth-lost-forget-target-reference"
	const siblingSourceID = "synth-lost-forget-sibling-source"
	const siblingSourceRef = "synth-lost-forget-sibling-reference"
	targetBytes := []byte("Synthetic target source holds a selected cited passage.")
	targetQuote := []byte("selected cited passage")
	siblingBytes := []byte("Synthetic sibling source retains an independent cited passage.")
	siblingQuote := []byte("independent cited passage")
	targetStart := bytes.Index(targetBytes, targetQuote)
	siblingStart := bytes.Index(siblingBytes, siblingQuote)
	if targetStart < 0 || siblingStart < 0 {
		t.Fatal("synthetic cited source fixture has no exact quote")
	}
	const ownerReopenSession = "synthetic-lost-forget-owner-reopened-session"
	const recipientReopenSession = "synthetic-lost-forget-recipient-reopened-session"
	authenticator := familySharingTestAuthenticator{identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{
		ownerSession:           {PassportOwnerID: "passport-owner-synth-lost-forget", AdultID: ownerID, IdentityRevision: 1},
		recipientSession:       {PassportOwnerID: "passport-owner-synth-lost-recipient", AdultID: recipientID, IdentityRevision: 1},
		ownerReopenSession:     {PassportOwnerID: "passport-owner-synth-lost-forget", AdultID: ownerID, IdentityRevision: 1},
		recipientReopenSession: {PassportOwnerID: "passport-owner-synth-lost-recipient", AdultID: recipientID, IdentityRevision: 1},
	}}
	store, connector := openAPIPassportSQLCipherStore(t, ctx, path, key, false)
	handler := newFamilySharingSQLCipherCandidateHandler(t, store, authenticator)
	forgetPosts := 0
	callWith := func(current http.Handler, session, method, route string, payload any) *httptest.ResponseRecorder {
		if method == http.MethodPost && strings.HasSuffix(route, "/forget") {
			forgetPosts++
		}
		return familySharingSQLCipherCandidateCall(t, current, session, method, route, payload, nil)
	}
	call := func(session, method, route string, payload any) *httptest.ResponseRecorder {
		return callWith(handler, session, method, route, payload)
	}
	owner := familySharingSQLCipherCandidateOverview(t, call, ownerSession)
	_ = familySharingSQLCipherCandidateOverview(t, call, recipientSession)
	custody, err := privatepersonal.NewSyntheticFamilySourceCustody(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []struct {
		id, ref string
		data    []byte
	}{
		{targetSourceID, targetSourceRef, targetBytes},
		{siblingSourceID, siblingSourceRef, siblingBytes},
	} {
		if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, source.id, source.ref, source.data); err != nil {
			t.Fatal(err)
		}
	}
	repository, err := privatepersonal.NewFamilySharingRepository(store)
	if err != nil {
		t.Fatal(err)
	}
	linked := repository.(privatepersonal.FamilySharingSourceLinkedRepository)
	target, err := linked.CreateSourceLinkedItem(ctx, ownerID, "Synthetic lost-response target", "Synthetic target interpretation",
		privatepersonal.FamilySharingSourceSelection{SourceID: targetSourceID, SourceRef: targetSourceRef,
			StartByte: targetStart, EndByte: targetStart + len(targetQuote)}, true)
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := linked.CreateSourceLinkedItem(ctx, ownerID, "Synthetic durable sibling", "Synthetic sibling interpretation",
		privatepersonal.FamilySharingSourceSelection{SourceID: siblingSourceID, SourceRef: siblingSourceRef,
			StartByte: siblingStart, EndByte: siblingStart + len(siblingQuote)}, true)
	if err != nil {
		t.Fatal(err)
	}
	invited := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": recipientID,
		"item_id": target.ID, "expected_item_version": target.Version, "expected_item_content_sha256": target.ContentSHA256,
		"scope": agentcontext.FamilySharingScopePassportItemRead, "purpose": "Synthetic one-item read before forget",
		"expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	var invitation familySharingInvitationResponse
	if invited.Code != http.StatusCreated || json.Unmarshal(invited.Body.Bytes(), &invitation) != nil {
		t.Fatalf("synthetic invitation = %d", invited.Code)
	}
	accepted := call(recipientSession, http.MethodPost, familySharingAPIPrefix+"/invitations/"+invitation.Invitation.ID+"/accept", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	})
	var grant familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &grant) != nil {
		t.Fatalf("synthetic grant acceptance = %d", accepted.Code)
	}
	grantedRoute := familySharingAPIPrefix + "/grants/" + grant.Grant.ID + "/items/" + target.ID
	if read := call(recipientSession, http.MethodGet, grantedRoute, nil); read.Code != http.StatusOK {
		t.Fatalf("recipient read before revocation = %d", read.Code)
	}
	if revoked := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/grants/"+grant.Grant.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_grant": true,
	}); revoked.Code != http.StatusOK {
		t.Fatalf("exact grant revocation = %d", revoked.Code)
	}
	sourceRoute := familySharingAPIPrefix + "/sources/" + targetSourceID + "/references/" + targetSourceRef
	previewResponse := call(ownerSession, http.MethodGet, sourceRoute+"/forget/preview", nil)
	var preview familySourceForgetPreviewResponse
	if previewResponse.Code != http.StatusOK || json.Unmarshal(previewResponse.Body.Bytes(), &preview) != nil ||
		preview.Preview.AdultID != ownerID || preview.Preview.CompartmentID != owner.CompartmentID ||
		preview.Preview.SourceID != targetSourceID || preview.Preview.SourceRef != targetSourceRef ||
		len(preview.Preview.LinkedItemIDs) != 1 || preview.Preview.LinkedItemIDs[0] != target.ID ||
		len(preview.Preview.ActiveGrantIDs) != 0 || len(preview.Preview.PendingInvitationIDs) != 0 {
		t.Fatalf("exact closed-share source preview = %d", previewResponse.Code)
	}
	// The service accepts the exact POST, but the app loses its response and
	// restarts before any status read. The response body is intentionally unused.
	committed := call(ownerSession, http.MethodPost, sourceRoute+"/forget", map[string]any{
		"contract_version": familySourceForgetContractVersion, "preview": preview.Preview,
		"confirm_exact_source_forget": true,
	})
	if committed.Code != http.StatusOK || forgetPosts != 1 {
		t.Fatalf("synthetic forget was not committed exactly once: status %d posts %d", committed.Code, forgetPosts)
	}
	handler.Close()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := connector.Close(); err != nil {
		t.Fatal(err)
	}

	reopenKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, path, reopenKey, true)
	clear(reopenKey)
	reopenedHandler := newFamilySharingSQLCipherCandidateHandler(t, reopenedStore, authenticator)
	reopenCall := func(session, method, route string, payload any) *httptest.ResponseRecorder {
		if method != http.MethodGet {
			t.Fatalf("lost-response reconciliation attempted %s; want GET only", method)
		}
		return callWith(reopenedHandler, session, method, route, payload)
	}
	statusResponse := reopenCall(ownerReopenSession, http.MethodGet, sourceRoute+"/status", nil)
	var targetStatus familySourceStatusResponse
	if statusResponse.Code != http.StatusOK || json.Unmarshal(statusResponse.Body.Bytes(), &targetStatus) != nil ||
		targetStatus.ContractVersion != familySourceForgetContractVersion || targetStatus.Status.SourcePresent ||
		targetStatus.Status.AdultID != ownerID || targetStatus.Status.CompartmentID != owner.CompartmentID ||
		targetStatus.Status.SourceID != targetSourceID || targetStatus.Status.SourceRef != targetSourceRef ||
		targetStatus.Status.StoreID != preview.Preview.StoreID ||
		targetStatus.Status.StoreRevision <= preview.Preview.StoreRevision ||
		strings.Contains(statusResponse.Body.String(), string(targetQuote)) {
		t.Fatalf("read-only target absence after lost response/restart = %d", statusResponse.Code)
	}
	siblingRoute := familySharingAPIPrefix + "/sources/" + siblingSourceID + "/references/" + siblingSourceRef
	siblingStatusResponse := reopenCall(ownerReopenSession, http.MethodGet, siblingRoute+"/status", nil)
	var siblingStatus familySourceStatusResponse
	if siblingStatusResponse.Code != http.StatusOK || json.Unmarshal(siblingStatusResponse.Body.Bytes(), &siblingStatus) != nil ||
		!siblingStatus.Status.SourcePresent || siblingStatus.Status.StoreID != targetStatus.Status.StoreID ||
		siblingStatus.Status.SourceID != siblingSourceID || siblingStatus.Status.SourceRef != siblingSourceRef ||
		siblingStatus.Status.AdultID != ownerID || siblingStatus.Status.CompartmentID != owner.CompartmentID {
		t.Fatalf("independent sibling source status after restart = %d", siblingStatusResponse.Code)
	}
	cited := reopenCall(ownerReopenSession, http.MethodGet, familySharingAPIPrefix+"/sources/cited-status", nil)
	var citedStatuses familyCitedSourceStatusesResponse
	if cited.Code != http.StatusOK || json.Unmarshal(cited.Body.Bytes(), &citedStatuses) != nil ||
		citedStatuses.ContractVersion != familySourceForgetContractVersion || len(citedStatuses.CitedSources) != 2 ||
		strings.Contains(cited.Body.String(), string(targetQuote)) || strings.Contains(cited.Body.String(), string(siblingQuote)) {
		t.Fatalf("metadata-only Family cited-source readback after restart = %d", cited.Code)
	}
	seen := map[string]bool{}
	for _, row := range citedStatuses.CitedSources {
		if row.AdultID != ownerID || row.CompartmentID != owner.CompartmentID || row.StoreID != preview.Preview.StoreID {
			t.Fatalf("cited-source row escaped exact owner/store scope: %+v", row)
		}
		seen[row.SourceID+"/"+row.SourceRef] = row.SourcePresent
	}
	targetPresent, targetFound := seen[targetSourceID+"/"+targetSourceRef]
	siblingPresent, siblingFound := seen[siblingSourceID+"/"+siblingSourceRef]
	if len(seen) != 2 || !targetFound || targetPresent || !siblingFound || !siblingPresent {
		t.Fatalf("reopened Family source-status rows do not identify absent target and surviving sibling: %+v", seen)
	}
	if hidden := reopenCall(recipientReopenSession, http.MethodGet, familySharingAPIPrefix+"/sources/cited-status", nil); hidden.Code != http.StatusOK ||
		strings.Contains(hidden.Body.String(), targetSourceID) || strings.Contains(hidden.Body.String(), siblingSourceID) {
		t.Fatalf("recipient source-status readback exposed owner's references = %d", hidden.Code)
	}
	siblingItemRoute := familySharingAPIPrefix + "/compartments/" + owner.CompartmentID + "/items/" + sibling.ID
	siblingRead := reopenCall(ownerReopenSession, http.MethodGet, siblingItemRoute, nil)
	var recoveredSibling familySharingItemResponse
	if siblingRead.Code != http.StatusOK || json.Unmarshal(siblingRead.Body.Bytes(), &recoveredSibling) != nil ||
		recoveredSibling.Item.ID != sibling.ID || recoveredSibling.Item.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation ||
		recoveredSibling.Item.Body != sibling.Body {
		t.Fatalf("exact cited sibling after restart = %d", siblingRead.Code)
	}
	if denied := reopenCall(recipientReopenSession, http.MethodGet, grantedRoute, nil); (denied.Code != http.StatusGone && denied.Code != http.StatusNotFound) ||
		strings.Contains(denied.Body.String(), target.Body) || strings.Contains(denied.Body.String(), string(targetQuote)) {
		t.Fatalf("revoked recipient cited read after restart = %d", denied.Code)
	}
	if denied := reopenCall(ownerReopenSession, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+owner.CompartmentID+"/items/"+target.ID, nil); denied.Code != http.StatusServiceUnavailable ||
		strings.Contains(denied.Body.String(), target.Body) {
		t.Fatalf("forgotten target citation read after restart = %d", denied.Code)
	}
	reopenedCustody, err := privatepersonal.NewSyntheticFamilySourceCustody(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, targetSourceID, targetSourceRef); !errors.Is(err, privatepersonal.ErrUnavailable) {
		t.Fatalf("forgotten source row after restart: %v", err)
	}
	retained, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, siblingSourceID, siblingSourceRef)
	if err != nil || retained.CompartmentID != owner.CompartmentID || retained.SourceID != siblingSourceID ||
		retained.SourceRef != siblingSourceRef || !bytes.Equal(retained.Bytes, siblingBytes) {
		t.Fatalf("sibling source bytes after restart: %v", err)
	}
	if forgetPosts != 1 {
		t.Fatalf("reconciliation replayed source deletion: posts %d", forgetPosts)
	}
	reopenedHandler.Close()
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatal(err)
	}
}
