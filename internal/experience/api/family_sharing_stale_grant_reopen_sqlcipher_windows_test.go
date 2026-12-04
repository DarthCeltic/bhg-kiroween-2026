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
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This synthetic candidate test proves an accepted exact-item grant stops
// serving its captured version after the owner changes that item, including
// after SQLCipher store and API handler close/reopen.
func TestSyntheticFamilySharingStaleGrantReadDeniedAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-sharing-stale-grant.sqlcipher")
	key := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{
		"stale-grant-owner-session":     {PassportOwnerID: "passport-owner-synth-stale-a", AdultID: "adult-synth-stale-a", IdentityRevision: 2},
		"stale-grant-recipient-session": {PassportOwnerID: "passport-owner-synth-stale-b", AdultID: "adult-synth-stale-b", IdentityRevision: 5},
	}}
	firstHandler := newFamilySharingSQLCipherCandidateHandler(t, store, authenticator)
	var firstRequests []string
	call := func(session, method, path string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, firstHandler, session, method, path, payload, &firstRequests)
	}
	ownerSession := "stale-grant-owner-session"
	recipientSession := "stale-grant-recipient-session"
	owner := familySharingSQLCipherCandidateOverview(t, call, ownerSession)
	recipient := familySharingSQLCipherCandidateOverview(t, call, recipientSession)
	if owner.AdultID == recipient.AdultID || owner.CompartmentID == recipient.CompartmentID {
		t.Fatalf("synthetic family overviews = %+v / %+v; want distinct adults and compartments", owner, recipient)
	}

	const titleV1 = "SYNTHETIC_F22_SHARED_VERSION_ONE"
	const bodyV1 = "Synthetic exact item version one; no real family data."
	created := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  titleV1,
		"body":                   bodyV1,
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != owner.CompartmentID || itemEnvelope.Item.Version != 1 || itemEnvelope.Item.ContentSHA256 == "" {
		t.Fatalf("POST exact synthetic item version 1 = %d body %s; want one item in the owner's compartment", created.Code, created.Body.String())
	}
	invited := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           recipient.AdultID,
		"item_id":                      itemEnvelope.Item.ID,
		"expected_item_version":        itemEnvelope.Item.Version,
		"expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Review this one synthetic version",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if invited.Code != http.StatusCreated || json.Unmarshal(invited.Body.Bytes(), &invitationEnvelope) != nil ||
		invitationEnvelope.Invitation.ItemVersion != 1 || invitationEnvelope.Invitation.ItemContentSHA256 != itemEnvelope.Item.ContentSHA256 {
		t.Fatalf("POST invitation to exact version = %d body %s; want captured version and digest", invited.Code, invited.Body.String())
	}
	accepted := call(recipientSession, http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
			"contract_version":    agentcontext.FamilySharingContractVersion,
			"confirm_exact_scope": true,
		})
	var grantEnvelope familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &grantEnvelope) != nil ||
		grantEnvelope.Grant.RecipientAdultID != recipient.AdultID || grantEnvelope.Grant.SharerAdultID != owner.AdultID ||
		grantEnvelope.Grant.ItemID != itemEnvelope.Item.ID || grantEnvelope.Grant.State != "active" {
		t.Fatalf("POST accept exact item invitation = %d body %s; want active grant scoped to one source item", accepted.Code, accepted.Body.String())
	}
	grant := grantEnvelope.Grant
	sharedItemPath := familySharingAPIPrefix + "/grants/" + grant.ID + "/items/" + itemEnvelope.Item.ID
	sharedRead := call(recipientSession, http.MethodGet, sharedItemPath, nil)
	var sharedReadEnvelope familySharingItemResponse
	if sharedRead.Code != http.StatusOK || json.Unmarshal(sharedRead.Body.Bytes(), &sharedReadEnvelope) != nil ||
		sharedReadEnvelope.Access != agentcontext.FamilySharingScopePassportItemRead ||
		sharedReadEnvelope.Item.Version != 1 || sharedReadEnvelope.Item.ContentSHA256 != itemEnvelope.Item.ContentSHA256 ||
		sharedReadEnvelope.Item.Body != bodyV1 {
		t.Fatalf("GET exact granted version 1 = %d body %s; want only the reviewed synthetic item", sharedRead.Code, sharedRead.Body.String())
	}

	deviceResponse := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
		"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
		"label":                  "Synthetic owner item editor",
		"confirm_synthetic_only": true,
	})
	var deviceEnvelope familySharingDeviceResponse
	if deviceResponse.Code != http.StatusCreated || json.Unmarshal(deviceResponse.Body.Bytes(), &deviceEnvelope) != nil ||
		deviceEnvelope.Device.AdultID != owner.AdultID || deviceEnvelope.Device.CompartmentID != owner.CompartmentID {
		t.Fatalf("POST synthetic owner device = %d body %s; want device bound to the source item's owner compartment", deviceResponse.Code, deviceResponse.Body.String())
	}
	const updateOperationID = "fsyncop_0000000000000000000000000000006d"
	const titleV2 = "SYNTHETIC_F22_SHARED_VERSION_TWO"
	const bodyV2 = "Synthetic owner correction; the earlier grant must not reveal this version."
	updated := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceEnvelope.Device.ID+"/sync", map[string]any{
		"contract_version":       agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":           updateOperationID,
		"item_id":                itemEnvelope.Item.ID,
		"base_version":           itemEnvelope.Item.Version,
		"title":                  titleV2,
		"body":                   bodyV2,
		"confirm_synthetic_only": true,
	})
	var updateResult agentcontext.FamilyDeviceSyncResult
	if updated.Code != http.StatusOK || json.Unmarshal(updated.Body.Bytes(), &updateResult) != nil ||
		updateResult.Item.ID != itemEnvelope.Item.ID || updateResult.Item.CompartmentID != owner.CompartmentID ||
		updateResult.Item.Version != 2 || updateResult.Item.ContentSHA256 == itemEnvelope.Item.ContentSHA256 ||
		updateResult.Item.Title != titleV2 || updateResult.Item.Body != bodyV2 {
		t.Fatalf("POST owner item update after grant = %d body %s; want exact source version 2 with changed digest", updated.Code, updated.Body.String())
	}
	staleBeforeReopen := call(recipientSession, http.MethodGet, sharedItemPath, nil)
	if staleBeforeReopen.Code != http.StatusConflict || strings.Contains(staleBeforeReopen.Body.String(), bodyV1) ||
		strings.Contains(staleBeforeReopen.Body.String(), bodyV2) {
		t.Fatalf("GET exact grant after source version drift before reopen = %d body %s; want content-free stale-scope denial", staleBeforeReopen.Code, staleBeforeReopen.Body.String())
	}

	firstHandler.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate family store after item version change: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector after item version change: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened candidate family store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	reopenedHandler := newFamilySharingSQLCipherCandidateHandler(t, reopenedStore, authenticator)
	defer reopenedHandler.Close()
	var reopenedRequests []string
	reopenedCall := func(session, method, path string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, reopenedHandler, session, method, path, payload, &reopenedRequests)
	}
	recoveredRecipient := familySharingSQLCipherCandidateOverview(t, reopenedCall, recipientSession)
	if recoveredRecipient.AdultID != recipient.AdultID || recoveredRecipient.CompartmentID != recipient.CompartmentID ||
		recoveredRecipient.CompartmentID == owner.CompartmentID || len(recoveredRecipient.IncomingGrants) != 1 ||
		recoveredRecipient.IncomingGrants[0].ID != grant.ID || recoveredRecipient.IncomingGrants[0].ItemID != itemEnvelope.Item.ID {
		t.Fatalf("recipient overview after reopen = %+v; want same private compartment and redacted exact-grant metadata", recoveredRecipient)
	}
	if recoveredRecipientJSON := mustFamilySharingSQLCipherCandidateJSON(t, recoveredRecipient); strings.Contains(recoveredRecipientJSON, bodyV1) || strings.Contains(recoveredRecipientJSON, bodyV2) {
		t.Fatalf("recipient overview after source version drift disclosed item body: %s", recoveredRecipientJSON)
	}
	staleAfterReopen := reopenedCall(recipientSession, http.MethodGet, sharedItemPath, nil)
	if staleAfterReopen.Code != http.StatusConflict || strings.Contains(staleAfterReopen.Body.String(), bodyV1) ||
		strings.Contains(staleAfterReopen.Body.String(), bodyV2) {
		t.Fatalf("GET persisted exact grant after reopen = %d body %s; want content-free stale-scope denial", staleAfterReopen.Code, staleAfterReopen.Body.String())
	}
	ownerRead := reopenedCall(ownerSession, http.MethodGet, familySharingAPIPrefix+"/compartments/"+owner.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	var ownerReadEnvelope familySharingItemResponse
	if ownerRead.Code != http.StatusOK || json.Unmarshal(ownerRead.Body.Bytes(), &ownerReadEnvelope) != nil ||
		ownerReadEnvelope.Access != "owner_compartment" || ownerReadEnvelope.Item.Version != 2 ||
		ownerReadEnvelope.Item.ContentSHA256 != updateResult.Item.ContentSHA256 || ownerReadEnvelope.Item.Body != bodyV2 {
		t.Fatalf("GET owner source item after stale grant/reopen = %d body %s; want exact current owner version preserved", ownerRead.Code, ownerRead.Body.String())
	}
	for _, request := range reopenedRequests {
		if !strings.HasPrefix(request, http.MethodGet+" ") {
			t.Fatalf("readback after reopen issued non-GET request %q; recovery must not repeat a mutation", request)
		}
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want synthetic-only store with real-data import disabled", status, err)
	}
}
