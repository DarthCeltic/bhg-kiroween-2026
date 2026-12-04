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

func TestFamilySourceForgetAPIExactPreviewAndRestartReadbackPinnedSQLCipher(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-family-source-forget-api.sqlcipher")
	key := bytes.Repeat([]byte{0x59}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	const ownerSession = "source-owner-session"
	const recipientSession = "source-recipient-session"
	const pendingSession = "source-pending-session"
	const ownerID = "adult-synth-source-owner"
	const recipientID = "adult-synth-source-recipient"
	const pendingID = "adult-synth-source-pending"
	const sourceID = "synth-api-source-001"
	const sourceRef = "synth-api-reference-001"
	const siblingSourceID = "synth-api-sibling-source-001"
	const siblingSourceRef = "synth-api-sibling-reference-001"
	sourceBytes := []byte("Synthetic retained source contains one exact cited phrase.")
	quote := []byte("one exact cited phrase")
	start := bytes.Index(sourceBytes, quote)
	if start < 0 {
		t.Fatal("synthetic quote is absent")
	}
	siblingSourceBytes := []byte("Synthetic independent source preserves this sibling citation after a selected source is forgotten.")
	siblingQuote := []byte("this sibling citation")
	siblingStart := bytes.Index(siblingSourceBytes, siblingQuote)
	if siblingStart < 0 {
		t.Fatal("synthetic sibling quote is absent")
	}
	authenticator := familySharingTestAuthenticator{identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{
		ownerSession:     {PassportOwnerID: "passport-owner-synth-source-owner", AdultID: ownerID, IdentityRevision: 1},
		recipientSession: {PassportOwnerID: "passport-owner-synth-source-recipient", AdultID: recipientID, IdentityRevision: 1},
		pendingSession:   {PassportOwnerID: "passport-owner-synth-source-pending", AdultID: pendingID, IdentityRevision: 1},
	}}
	store, connector := openAPIPassportSQLCipherStore(t, ctx, path, key, false)
	assertAPIPassportCandidateStatus(t, ctx, store)
	handler := newFamilySharingSQLCipherCandidateHandler(t, store, authenticator)
	call := func(session, method, route string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, handler, session, method, route, payload, nil)
	}
	owner := familySharingSQLCipherCandidateOverview(t, call, ownerSession)
	_ = familySharingSQLCipherCandidateOverview(t, call, recipientSession)
	_ = familySharingSQLCipherCandidateOverview(t, call, pendingSession)
	custody, err := privatepersonal.NewSyntheticFamilySourceCustody(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, sourceID, sourceRef, sourceBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, siblingSourceID, siblingSourceRef, siblingSourceBytes); err != nil {
		t.Fatal(err)
	}
	repository, err := privatepersonal.NewFamilySharingRepository(store)
	if err != nil {
		t.Fatal(err)
	}
	linked := repository.(privatepersonal.FamilySharingSourceLinkedRepository)
	item, err := linked.CreateSourceLinkedItem(ctx, ownerID,
		"Synthetic API cited item", "Synthetic shared interpretation",
		privatepersonal.FamilySharingSourceSelection{SourceID: sourceID, SourceRef: sourceRef, StartByte: start, EndByte: start + len(quote)}, true)
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := linked.CreateSourceLinkedItem(ctx, ownerID,
		"Synthetic cited sibling", "Synthetic sibling interpretation",
		privatepersonal.FamilySharingSourceSelection{SourceID: siblingSourceID, SourceRef: siblingSourceRef,
			StartByte: siblingStart, EndByte: siblingStart + len(siblingQuote)}, true)
	if err != nil {
		t.Fatal(err)
	}
	sourceRoute := familySharingAPIPrefix + "/sources/" + sourceID + "/references/" + sourceRef
	citedStatusRoute := familySharingAPIPrefix + "/sources/cited-status"
	previewRoute := sourceRoute + "/forget/preview"
	statusRoute := sourceRoute + "/status"
	ownerItemRoute := familySharingAPIPrefix + "/compartments/" + owner.CompartmentID + "/items/" + item.ID
	siblingStatusRoute := familySharingAPIPrefix + "/sources/" + siblingSourceID + "/references/" + siblingSourceRef + "/status"
	siblingItemRoute := familySharingAPIPrefix + "/compartments/" + owner.CompartmentID + "/items/" + sibling.ID

	if denied := call(recipientSession, http.MethodGet, previewRoute, nil); denied.Code != http.StatusServiceUnavailable || strings.Contains(denied.Body.String(), item.Body) {
		t.Fatalf("other adult source preview = %d body %s; want content-free refusal", denied.Code, denied.Body.String())
	}
	invitationResponse := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": recipientID,
		"item_id": item.ID, "expected_item_version": item.Version, "expected_item_content_sha256": item.ContentSHA256,
		"scope": agentcontext.FamilySharingScopePassportItemRead, "purpose": "Synthetic exact source review",
		"expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	var invitation familySharingInvitationResponse
	if invitationResponse.Code != http.StatusCreated || json.Unmarshal(invitationResponse.Body.Bytes(), &invitation) != nil {
		t.Fatalf("source-linked invitation = %d body %s", invitationResponse.Code, invitationResponse.Body.String())
	}
	grantResponse := call(recipientSession, http.MethodPost, familySharingAPIPrefix+"/invitations/"+invitation.Invitation.ID+"/accept", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	})
	var grant familySharingGrantResponse
	if grantResponse.Code != http.StatusOK || json.Unmarshal(grantResponse.Body.Bytes(), &grant) != nil {
		t.Fatalf("source-linked grant = %d body %s", grantResponse.Code, grantResponse.Body.String())
	}
	pendingResponse := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": pendingID,
		"item_id": item.ID, "expected_item_version": item.Version, "expected_item_content_sha256": item.ContentSHA256,
		"scope": agentcontext.FamilySharingScopePassportItemRead, "purpose": "Synthetic pending source review",
		"expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	var pending familySharingInvitationResponse
	if pendingResponse.Code != http.StatusCreated || json.Unmarshal(pendingResponse.Body.Bytes(), &pending) != nil {
		t.Fatalf("pending source-linked invitation = %d body %s", pendingResponse.Code, pendingResponse.Body.String())
	}
	grantedRoute := familySharingAPIPrefix + "/grants/" + grant.Grant.ID + "/items/" + item.ID
	grantedRead := call(recipientSession, http.MethodGet, grantedRoute, nil)
	var grantedItem familySharingItemResponse
	if grantedRead.Code != http.StatusOK || json.Unmarshal(grantedRead.Body.Bytes(), &grantedItem) != nil ||
		grantedItem.Item.ID != item.ID || grantedItem.Item.Body != item.Body ||
		grantedItem.Item.FamilySharingSourceCitation != item.FamilySharingSourceCitation {
		t.Fatalf("recipient exact cited read before deletion = %d", grantedRead.Code)
	}
	beforeCited := call(ownerSession, http.MethodGet, citedStatusRoute, nil)
	var cited familyCitedSourceStatusesResponse
	if beforeCited.Code != http.StatusOK || json.Unmarshal(beforeCited.Body.Bytes(), &cited) != nil ||
		cited.ContractVersion != familySourceForgetContractVersion || len(cited.CitedSources) != 2 ||
		!cited.CitedSources[0].SourcePresent || !cited.CitedSources[1].SourcePresent ||
		strings.Contains(beforeCited.Body.String(), item.Body) || strings.Contains(beforeCited.Body.String(), string(quote)) {
		t.Fatalf("owner cited-source status before forget = %d body %s; want two metadata-only present rows", beforeCited.Code, beforeCited.Body.String())
	}
	if other := call(recipientSession, http.MethodGet, citedStatusRoute, nil); other.Code != http.StatusOK ||
		json.Unmarshal(other.Body.Bytes(), &cited) != nil || len(cited.CitedSources) != 0 ||
		strings.Contains(other.Body.String(), sourceID) {
		t.Fatalf("other adult cited-source listing = %d body %s; want no owner references", other.Code, other.Body.String())
	}
	if spoofed := call(recipientSession, http.MethodGet, citedStatusRoute+"?adult_id="+ownerID, nil); spoofed.Code != http.StatusBadRequest ||
		strings.Contains(spoofed.Body.String(), sourceID) {
		t.Fatalf("recipient query-spoofed cited-source listing = %d body %s; want refusal", spoofed.Code, spoofed.Body.String())
	}

	readPreview := func() privatepersonal.SyntheticFamilySourceForgetPreview {
		t.Helper()
		response := call(ownerSession, http.MethodGet, previewRoute, nil)
		var envelope familySourceForgetPreviewResponse
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &envelope) != nil ||
			envelope.ContractVersion != familySourceForgetContractVersion || strings.Contains(response.Body.String(), string(quote)) {
			t.Fatalf("source preview = %d body %s; want metadata-only exact response", response.Code, response.Body.String())
		}
		return envelope.Preview
	}
	preview := readPreview()
	if preview.AdultID != ownerID || preview.CompartmentID != owner.CompartmentID || preview.SourceID != sourceID || preview.SourceRef != sourceRef ||
		len(preview.LinkedItemIDs) != 1 || preview.LinkedItemIDs[0] != item.ID ||
		len(preview.ActiveGrantIDs) != 1 || preview.ActiveGrantIDs[0] != grant.Grant.ID ||
		len(preview.PendingInvitationIDs) != 1 || preview.PendingInvitationIDs[0] != pending.Invitation.ID {
		t.Fatalf("source preview scope = %+v", preview)
	}
	forgetPayload := func(value privatepersonal.SyntheticFamilySourceForgetPreview) map[string]any {
		return map[string]any{"contract_version": familySourceForgetContractVersion, "preview": value, "confirm_exact_source_forget": true}
	}
	if denied := call(recipientSession, http.MethodPost, sourceRoute+"/forget", forgetPayload(preview)); denied.Code != http.StatusBadRequest {
		t.Fatalf("other adult confirms owner preview = %d body %s; want identity refusal", denied.Code, denied.Body.String())
	}
	if blocked := call(ownerSession, http.MethodPost, sourceRoute+"/forget", forgetPayload(preview)); blocked.Code != http.StatusConflict {
		t.Fatalf("forget with active grant and pending invitation = %d body %s; want conflict", blocked.Code, blocked.Body.String())
	}
	if revoked := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/grants/"+grant.Grant.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_grant": true,
	}); revoked.Code != http.StatusOK {
		t.Fatalf("explicit owner grant revoke = %d body %s", revoked.Code, revoked.Body.String())
	}
	if stale := call(ownerSession, http.MethodPost, sourceRoute+"/forget", forgetPayload(preview)); stale.Code != http.StatusConflict {
		t.Fatalf("forget with stale preview after revocation = %d body %s; want conflict", stale.Code, stale.Body.String())
	}
	preview = readPreview()
	if len(preview.ActiveGrantIDs) != 0 || len(preview.PendingInvitationIDs) != 1 {
		t.Fatalf("preview after revoke = %+v", preview)
	}
	if blocked := call(ownerSession, http.MethodPost, sourceRoute+"/forget", forgetPayload(preview)); blocked.Code != http.StatusConflict {
		t.Fatalf("forget with pending invitation = %d body %s; want conflict", blocked.Code, blocked.Body.String())
	}
	if cancelled := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/invitations/"+pending.Invitation.ID+"/cancel", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_cancel": true,
	}); cancelled.Code != http.StatusOK {
		t.Fatalf("explicit owner invitation cancellation = %d body %s", cancelled.Code, cancelled.Body.String())
	}
	preview = readPreview()
	if len(preview.ActiveGrantIDs) != 0 || len(preview.PendingInvitationIDs) != 0 {
		t.Fatalf("preview after explicit share closure = %+v", preview)
	}
	if unconfirmed := call(ownerSession, http.MethodPost, sourceRoute+"/forget", map[string]any{
		"contract_version": familySourceForgetContractVersion, "preview": preview, "confirm_exact_source_forget": false,
	}); unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed source deletion = %d body %s; want 400", unconfirmed.Code, unconfirmed.Body.String())
	}
	confirmed := call(ownerSession, http.MethodPost, sourceRoute+"/forget", forgetPayload(preview))
	var result familySourceForgetResultResponse
	if confirmed.Code != http.StatusOK || json.Unmarshal(confirmed.Body.Bytes(), &result) != nil ||
		result.ContractVersion != familySourceForgetContractVersion || !result.Result.SourceAbsentFromActiveStore ||
		len(result.Result.LinkedItemIDsRetained) != 1 || result.Result.LinkedItemIDsRetained[0] != item.ID ||
		result.Result.ErasureClaim != "not_securely_erased" || strings.Contains(confirmed.Body.String(), string(quote)) {
		t.Fatalf("confirmed source forget = %d body %s; want bounded metadata receipt", confirmed.Code, confirmed.Body.String())
	}
	statusResponse := call(ownerSession, http.MethodGet, statusRoute, nil)
	var status familySourceStatusResponse
	if statusResponse.Code != http.StatusOK || json.Unmarshal(statusResponse.Body.Bytes(), &status) != nil ||
		status.ContractVersion != familySourceForgetContractVersion || status.Status.SourcePresent ||
		status.Status.StoreID != preview.StoreID || status.Status.StoreRevision < result.Result.StoreRevision {
		t.Fatalf("source absence readback = %d body %s", statusResponse.Code, statusResponse.Body.String())
	}
	if denied := call(ownerSession, http.MethodGet, ownerItemRoute, nil); denied.Code != http.StatusServiceUnavailable || strings.Contains(denied.Body.String(), item.Body) {
		t.Fatalf("owner cited read after deletion = %d body %s; want content-free denial", denied.Code, denied.Body.String())
	}
	if siblingStatus := call(ownerSession, http.MethodGet, siblingStatusRoute, nil); siblingStatus.Code != http.StatusOK ||
		json.Unmarshal(siblingStatus.Body.Bytes(), &status) != nil || !status.Status.SourcePresent ||
		status.Status.SourceID != siblingSourceID || status.Status.SourceRef != siblingSourceRef || status.Status.StoreID != preview.StoreID {
		t.Fatalf("independent sibling source after selected deletion = %d body %s", siblingStatus.Code, siblingStatus.Body.String())
	}
	handler.Close()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := connector.Close(); err != nil {
		t.Fatal(err)
	}

	reopenKey := bytes.Repeat([]byte{0x59}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, path, reopenKey, true)
	clear(reopenKey)
	reopenedCustody, err := privatepersonal.NewSyntheticFamilySourceCustody(reopenedStore)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, sourceID, sourceRef); !errors.Is(err, privatepersonal.ErrUnavailable) {
		t.Fatalf("selected source row after SQLCipher reopen: want unavailable, got %v", err)
	}
	recoveredSource, err := reopenedCustody.LoadSyntheticFamilySource(ctx, owner.CompartmentID, siblingSourceID, siblingSourceRef)
	if err != nil || recoveredSource.CompartmentID != owner.CompartmentID ||
		recoveredSource.SourceID != siblingSourceID || recoveredSource.SourceRef != siblingSourceRef ||
		!bytes.Equal(recoveredSource.Bytes, siblingSourceBytes) {
		t.Fatalf("independent sibling source binding or bytes after SQLCipher reopen: %v", err)
	}
	reopenedHandler := newFamilySharingSQLCipherCandidateHandler(t, reopenedStore, authenticator)
	reopenCall := func(session, method, route string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, reopenedHandler, session, method, route, payload, nil)
	}
	if denied := reopenCall(recipientSession, http.MethodGet, grantedRoute, nil); (denied.Code != http.StatusGone && denied.Code != http.StatusNotFound) ||
		strings.Contains(denied.Body.String(), item.Body) || strings.Contains(denied.Body.String(), string(quote)) {
		t.Fatalf("revoked recipient cited read after restart = %d body %s; want denial", denied.Code, denied.Body.String())
	}
	if denied := reopenCall(ownerSession, http.MethodGet, ownerItemRoute, nil); denied.Code != http.StatusServiceUnavailable || strings.Contains(denied.Body.String(), item.Body) {
		t.Fatalf("owner cited read after restart = %d body %s; want content-free denial", denied.Code, denied.Body.String())
	}
	if afterRestart := reopenCall(ownerSession, http.MethodGet, statusRoute, nil); afterRestart.Code != http.StatusOK ||
		json.Unmarshal(afterRestart.Body.Bytes(), &status) != nil || status.Status.SourcePresent ||
		status.Status.SourceID != sourceID || status.Status.SourceRef != sourceRef || status.Status.StoreID != preview.StoreID {
		t.Fatalf("source absence after restart = %d body %s", afterRestart.Code, afterRestart.Body.String())
	}
	if afterRestart := reopenCall(ownerSession, http.MethodGet, siblingStatusRoute, nil); afterRestart.Code != http.StatusOK ||
		json.Unmarshal(afterRestart.Body.Bytes(), &status) != nil || !status.Status.SourcePresent ||
		status.Status.SourceID != siblingSourceID || status.Status.SourceRef != siblingSourceRef || status.Status.StoreID != preview.StoreID {
		t.Fatalf("independent sibling source after restart = %d body %s", afterRestart.Code, afterRestart.Body.String())
	}
	recoveredCited := reopenCall(ownerSession, http.MethodGet, citedStatusRoute, nil)
	if recoveredCited.Code != http.StatusOK || json.Unmarshal(recoveredCited.Body.Bytes(), &cited) != nil ||
		cited.ContractVersion != familySourceForgetContractVersion || len(cited.CitedSources) != 2 ||
		strings.Contains(recoveredCited.Body.String(), item.Body) || strings.Contains(recoveredCited.Body.String(), sibling.Body) ||
		strings.Contains(recoveredCited.Body.String(), string(quote)) || strings.Contains(recoveredCited.Body.String(), string(siblingQuote)) {
		t.Fatalf("durable cited-source status after restart = %d body %s; want two metadata-only rows", recoveredCited.Code, recoveredCited.Body.String())
	}
	found := map[string]privatepersonal.SyntheticFamilySourceStatus{}
	for _, entry := range cited.CitedSources {
		if entry.AdultID != ownerID || entry.CompartmentID != owner.CompartmentID || entry.StoreID != preview.StoreID ||
			entry.Scope != "active_store_only" {
			t.Fatalf("recovered cited-source owner/store scope = %+v", entry)
		}
		found[entry.SourceID+"/"+entry.SourceRef] = entry
	}
	if len(found) != 2 || found[sourceID+"/"+sourceRef].SourcePresent ||
		!found[siblingSourceID+"/"+siblingSourceRef].SourcePresent {
		t.Fatalf("recovered target and sibling source statuses = %+v", found)
	}
	if other := reopenCall(recipientSession, http.MethodGet, citedStatusRoute, nil); other.Code != http.StatusOK ||
		json.Unmarshal(other.Body.Bytes(), &cited) != nil || len(cited.CitedSources) != 0 ||
		strings.Contains(other.Body.String(), sourceID) {
		t.Fatalf("other adult cited-source listing after restart = %d body %s; want no owner references", other.Code, other.Body.String())
	}
	siblingRead := reopenCall(ownerSession, http.MethodGet, siblingItemRoute, nil)
	var recoveredSibling familySharingItemResponse
	if siblingRead.Code != http.StatusOK || json.Unmarshal(siblingRead.Body.Bytes(), &recoveredSibling) != nil ||
		recoveredSibling.ContractVersion != agentcontext.FamilySharingContractVersion ||
		recoveredSibling.Item.ID != sibling.ID || recoveredSibling.Item.Body != sibling.Body ||
		recoveredSibling.Item.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation {
		t.Fatalf("exact cited sibling API read after selected-source restart = %d body %s", siblingRead.Code, siblingRead.Body.String())
	}
	if denied := reopenCall(recipientSession, http.MethodGet, siblingItemRoute, nil); denied.Code == http.StatusOK ||
		strings.Contains(denied.Body.String(), sibling.Body) || strings.Contains(denied.Body.String(), string(siblingQuote)) {
		t.Fatalf("revoked recipient direct sibling read after restart = %d body %s; want compartment denial", denied.Code, denied.Body.String())
	}
	beforeReshare := familySharingSQLCipherCandidateOverview(t, reopenCall, ownerSession)
	targetReshare := reopenCall(ownerSession, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": recipientID,
		"item_id": item.ID, "expected_item_version": item.Version, "expected_item_content_sha256": item.ContentSHA256,
		"scope": agentcontext.FamilySharingScopePassportItemRead, "purpose": "Synthetic forgotten source cannot be reshared",
		"expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	if targetReshare.Code != http.StatusServiceUnavailable || strings.Contains(targetReshare.Body.String(), item.Body) ||
		strings.Contains(targetReshare.Body.String(), string(quote)) {
		t.Fatalf("reshare after selected source forget = %d body %s; want content-free refusal", targetReshare.Code, targetReshare.Body.String())
	}
	afterFailedReshare := familySharingSQLCipherCandidateOverview(t, reopenCall, ownerSession)
	if afterFailedReshare.Revision != beforeReshare.Revision ||
		len(afterFailedReshare.OutgoingInvites) != len(beforeReshare.OutgoingInvites) {
		t.Fatalf("failed target reshare changed owner revision or invitation count: %d/%d, %d/%d",
			beforeReshare.Revision, afterFailedReshare.Revision,
			len(beforeReshare.OutgoingInvites), len(afterFailedReshare.OutgoingInvites))
	}
	siblingReshare := reopenCall(ownerSession, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": recipientID,
		"item_id": sibling.ID, "expected_item_version": sibling.Version,
		"expected_item_content_sha256": sibling.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead, "purpose": "Synthetic independent sibling citation only",
		"expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	var siblingInvitation familySharingInvitationResponse
	if siblingReshare.Code != http.StatusCreated || json.Unmarshal(siblingReshare.Body.Bytes(), &siblingInvitation) != nil ||
		siblingInvitation.Invitation.ItemID != sibling.ID ||
		siblingInvitation.Invitation.ItemCitationSHA256 != sibling.CitationSHA256 {
		t.Fatalf("share surviving cited sibling after restart = %d body %s; want exact sibling invitation", siblingReshare.Code, siblingReshare.Body.String())
	}
	siblingAccepted := reopenCall(recipientSession, http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+siblingInvitation.Invitation.ID+"/accept", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
		})
	var siblingGrant familySharingGrantResponse
	if siblingAccepted.Code != http.StatusOK || json.Unmarshal(siblingAccepted.Body.Bytes(), &siblingGrant) != nil ||
		siblingGrant.Grant.ItemID != sibling.ID {
		t.Fatalf("accept surviving sibling citation = %d body %s; want item-scoped grant", siblingAccepted.Code, siblingAccepted.Body.String())
	}
	siblingGrantedRead := reopenCall(recipientSession, http.MethodGet,
		familySharingAPIPrefix+"/grants/"+siblingGrant.Grant.ID+"/items/"+sibling.ID, nil)
	var sharedSibling familySharingItemResponse
	if siblingGrantedRead.Code != http.StatusOK || json.Unmarshal(siblingGrantedRead.Body.Bytes(), &sharedSibling) != nil ||
		sharedSibling.Item.ID != sibling.ID || sharedSibling.Item.Body != sibling.Body ||
		sharedSibling.Item.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation {
		t.Fatalf("recipient surviving sibling citation read = %d body %s; want exact cited sibling", siblingGrantedRead.Code, siblingGrantedRead.Body.String())
	}
	if denied := reopenCall(recipientSession, http.MethodGet, grantedRoute, nil); (denied.Code != http.StatusGone && denied.Code != http.StatusNotFound) ||
		strings.Contains(denied.Body.String(), item.Body) || strings.Contains(denied.Body.String(), string(quote)) {
		t.Fatalf("old revoked target grant after sibling share = %d body %s; want durable denial", denied.Code, denied.Body.String())
	}
	reopenedHandler.Close()
	if err := reopenedStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatal(err)
	}
}
