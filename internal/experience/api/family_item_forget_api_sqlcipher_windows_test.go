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

func TestFamilyItemForgetAPIExactOwnerReviewAndRestartReadbackPinnedSQLCipher(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic-family-item-forget-api.sqlcipher")
	key := bytes.Repeat([]byte{0x5b}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	const ownerID = "adult-synth-api-item-forget-owner"
	const recipientID = "adult-synth-api-item-forget-recipient"
	const ownerSession = "api-item-forget-owner"
	const recipientSession = "api-item-forget-recipient"
	authenticator := familySharingTestAuthenticator{identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{
		ownerSession:     {PassportOwnerID: "passport-owner-synth-api-item-forget-owner", AdultID: ownerID, IdentityRevision: 1},
		recipientSession: {PassportOwnerID: "passport-owner-synth-api-item-forget-recipient", AdultID: recipientID, IdentityRevision: 1},
	}}
	store, connector := openAPIPassportSQLCipherStore(t, ctx, path, key, false)
	assertAPIPassportCandidateStatus(t, ctx, store)
	handler := newFamilySharingSQLCipherCandidateHandler(t, store, authenticator)
	call := func(session, method, route string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, handler, session, method, route, payload, nil)
	}
	owner := familySharingSQLCipherCandidateOverview(t, call, ownerSession)
	_ = familySharingSQLCipherCandidateOverview(t, call, recipientSession)
	source := []byte("Synthetic Passport source has target phrase and sibling phrase.")
	custody, err := privatepersonal.NewSyntheticFamilySourceCustody(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, ownerID, "synth-api-item-source", "synth-api-item-ref", source); err != nil {
		t.Fatal(err)
	}
	repository, err := privatepersonal.NewFamilySharingRepository(store)
	if err != nil {
		t.Fatal(err)
	}
	linked := repository.(privatepersonal.FamilySharingSourceLinkedRepository)
	create := func(title, body, quote string) agentcontext.FamilySharingItem {
		t.Helper()
		start := bytes.Index(source, []byte(quote))
		if start < 0 {
			t.Fatal("synthetic quote absent")
		}
		item, err := linked.CreateSourceLinkedItem(ctx, ownerID, title, body,
			privatepersonal.FamilySharingSourceSelection{
				SourceID: "synth-api-item-source", SourceRef: "synth-api-item-ref",
				StartByte: start, EndByte: start + len(quote),
			}, true)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	target := create("API_TARGET_PRIVATE_TITLE", "API_TARGET_PRIVATE_BODY", "target phrase")
	sibling := create("API sibling", "API sibling body", "sibling phrase")
	invitation, err := repository.CreateInvitation(ctx, ownerID, recipientID, target.ID, target.Version, target.ContentSHA256, "Synthetic API share", 3600, true)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := repository.AcceptInvitation(ctx, recipientID, invitation.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	previewRoute := familySharingAPIPrefix + "/item-forget/preview"
	confirmRoute := familySharingAPIPrefix + "/item-forget/confirm"
	previewRequest := map[string]any{"adult_id": ownerID, "compartment_id": owner.CompartmentID, "item_id": target.ID}
	if denied := call(recipientSession, http.MethodPost, previewRoute, previewRequest); denied.Code != http.StatusBadRequest || strings.Contains(denied.Body.String(), target.Body) {
		t.Fatalf("other adult exact preview = %d %s; want content-free denial", denied.Code, denied.Body.String())
	}
	readPreview := func() privatepersonal.SyntheticFamilyItemForgetPreview {
		t.Helper()
		response := call(ownerSession, http.MethodPost, previewRoute, previewRequest)
		var envelope familyItemForgetPreviewResponse
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &envelope) != nil ||
			envelope.ContractVersion != familyItemForgetContractVersion || strings.Contains(response.Body.String(), target.Body) ||
			strings.Contains(response.Body.String(), target.Quote) {
			t.Fatalf("exact metadata preview = %d %s", response.Code, response.Body.String())
		}
		return envelope.Preview
	}
	preview := readPreview()
	if preview.AdultID != ownerID || preview.CompartmentID != owner.CompartmentID || preview.ItemID != target.ID ||
		preview.ItemCitationSHA256 != target.CitationSHA256 || preview.SourceDisposition != "retain_for_sibling" ||
		len(preview.ActiveGrantIDs) != 1 || preview.ActiveGrantIDs[0] != grant.ID {
		t.Fatalf("bound preview = %+v", preview)
	}
	confirm := func(value privatepersonal.SyntheticFamilyItemForgetPreview, confirmed bool) map[string]any {
		return map[string]any{"contract_version": familyItemForgetContractVersion, "preview": value, "confirmed": confirmed}
	}
	if blocked := call(ownerSession, http.MethodPost, confirmRoute, confirm(preview, true)); blocked.Code != http.StatusConflict {
		t.Fatalf("live grant forget = %d %s; want conflict", blocked.Code, blocked.Body.String())
	}
	if revoked := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/grants/"+grant.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_grant": true,
	}); revoked.Code != http.StatusOK {
		t.Fatalf("explicit grant revocation = %d %s", revoked.Code, revoked.Body.String())
	}
	if stale := call(ownerSession, http.MethodPost, confirmRoute, confirm(preview, true)); stale.Code != http.StatusConflict {
		t.Fatalf("stale confirmation = %d %s; want conflict", stale.Code, stale.Body.String())
	}
	preview = readPreview()
	if unconfirmed := call(ownerSession, http.MethodPost, confirmRoute, confirm(preview, false)); unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed forget = %d %s; want bad request", unconfirmed.Code, unconfirmed.Body.String())
	}
	if denied := call(recipientSession, http.MethodPost, confirmRoute, confirm(preview, true)); denied.Code != http.StatusBadRequest {
		t.Fatalf("other adult confirmation = %d %s; want denial", denied.Code, denied.Body.String())
	}
	response := call(ownerSession, http.MethodPost, confirmRoute, confirm(preview, true))
	var result familyItemForgetResultResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil ||
		result.ContractVersion != familyItemForgetContractVersion || !result.Result.ItemAbsentFromActiveStore ||
		result.Result.ItemID != target.ID || result.Result.ErasureClaim != "not_securely_erased" ||
		strings.Contains(response.Body.String(), target.Body) || strings.Contains(response.Body.String(), target.Quote) {
		t.Fatalf("confirmed item forget = %d %s", response.Code, response.Body.String())
	}
	if absent := call(ownerSession, http.MethodPost, previewRoute, previewRequest); absent.Code != http.StatusNotFound {
		t.Fatalf("target preview readback = %d %s; want absent", absent.Code, absent.Body.String())
	}
	if unaffected := call(recipientSession, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"label":            "Synthetic unrelated device", "confirm_synthetic_only": true,
	}); unaffected.Code != http.StatusCreated {
		t.Fatalf("unrelated adult device registration = %d %s", unaffected.Code, unaffected.Body.String())
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := connector.Close(); err != nil {
		t.Fatal(err)
	}
	reopenKey := bytes.Repeat([]byte{0x5b}, sqlcipher.RequiredKeyBytes)
	reopenedStore, _ := openAPIPassportSQLCipherStore(t, ctx, path, reopenKey, true)
	clear(reopenKey)
	reopenedHandler := newFamilySharingSQLCipherCandidateHandler(t, reopenedStore, authenticator)
	reopenCall := func(session, method, route string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, reopenedHandler, session, method, route, payload, nil)
	}
	targetPath := familySharingAPIPrefix + "/compartments/" + owner.CompartmentID + "/items/" + target.ID
	grantPath := familySharingAPIPrefix + "/grants/" + grant.ID + "/items/" + target.ID
	siblingPath := familySharingAPIPrefix + "/compartments/" + owner.CompartmentID + "/items/" + sibling.ID
	if absent := reopenCall(ownerSession, http.MethodGet, targetPath, nil); absent.Code != http.StatusNotFound {
		t.Fatalf("target owner read after restart = %d %s", absent.Code, absent.Body.String())
	}
	if denied := reopenCall(recipientSession, http.MethodGet, grantPath, nil); denied.Code != http.StatusNotFound {
		t.Fatalf("recipient target read after restart = %d %s", denied.Code, denied.Body.String())
	}
	if got := reopenCall(ownerSession, http.MethodGet, siblingPath, nil); got.Code != http.StatusOK ||
		!strings.Contains(got.Body.String(), sibling.CitationSHA256) || !strings.Contains(got.Body.String(), sibling.Quote) {
		t.Fatalf("sibling exact citation after restart = %d %s", got.Code, got.Body.String())
	}
	registeredResponse := reopenCall(ownerSession, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"label":            "Synthetic after-reopen device", "confirm_synthetic_only": true,
	})
	var registered familySharingDeviceResponse
	if registeredResponse.Code != http.StatusCreated || json.Unmarshal(registeredResponse.Body.Bytes(), &registered) != nil ||
		registered.Device.AdultID != ownerID || registered.Device.CompartmentID != owner.CompartmentID {
		t.Fatalf("register later device after reopen = %d %s", registeredResponse.Code, registeredResponse.Body.String())
	}
	deviceRoute := familySharingAPIPrefix + "/devices/" + registered.Device.ID
	batchResponse := reopenCall(ownerSession, http.MethodGet, deviceRoute+"/changes", nil)
	var batch agentcontext.FamilyDeviceSyncBatch
	if batchResponse.Code != http.StatusOK || json.Unmarshal(batchResponse.Body.Bytes(), &batch) != nil ||
		len(batch.Events) != 2 || batch.Events[0].ForgottenItemID != target.ID ||
		batch.Events[0].Item != (agentcontext.FamilySharingItem{}) || batch.Events[1].Item.ID != sibling.ID ||
		strings.Contains(batchResponse.Body.String(), target.Body) || strings.Contains(batchResponse.Body.String(), target.Quote) {
		t.Fatalf("redacted tombstone and sibling API batch = %d %s", batchResponse.Code, batchResponse.Body.String())
	}
	ackRequest := map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"after_cursor":     batch.AfterCursor, "next_cursor": batch.NextCursor,
		"batch_sha256": strings.Repeat("0", 64), "confirm_exact_batch": true,
	}
	if mismatch := reopenCall(ownerSession, http.MethodPost, deviceRoute+"/ack", ackRequest); mismatch.Code != http.StatusConflict {
		t.Fatalf("mismatched tombstone batch digest = %d %s; want conflict", mismatch.Code, mismatch.Body.String())
	}
	ackRequest["batch_sha256"] = batch.BatchSHA256
	ackResponse := reopenCall(ownerSession, http.MethodPost, deviceRoute+"/ack", ackRequest)
	var acknowledged agentcontext.FamilyDeviceSyncAckResult
	if ackResponse.Code != http.StatusOK || json.Unmarshal(ackResponse.Body.Bytes(), &acknowledged) != nil ||
		acknowledged.Device.Cursor != batch.NextCursor || acknowledged.Receipt.BatchSHA256 != batch.BatchSHA256 {
		t.Fatalf("acknowledge exact tombstone batch = %d %s", ackResponse.Code, ackResponse.Body.String())
	}
}
