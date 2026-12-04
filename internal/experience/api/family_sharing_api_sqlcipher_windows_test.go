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

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// This exercises the API family-sharing contract over the synthetic SQLCipher
// candidate. Its test identities are fixtures, not independently verified
// adults; the candidate store and handler do not establish installed-product
// or real-family acceptance.
func TestSyntheticFamilySharingAPIRecoversRevocationReceiptAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-sharing-api.sqlcipher")
	key := bytes.Repeat([]byte{0x6c}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	store, connector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{
		"family-owner-session":     {PassportOwnerID: "passport-owner-synth-family-a", AdultID: "adult-synth-family-a", IdentityRevision: 4},
		"family-recipient-session": {PassportOwnerID: "passport-owner-synth-family-b", AdultID: "adult-synth-family-b", IdentityRevision: 9},
	}}
	firstHandler := newFamilySharingSQLCipherCandidateHandler(t, store, authenticator)
	var firstRequests []string
	call := func(session, method, path string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, firstHandler, session, method, path, payload, &firstRequests)
	}
	owner := familySharingSQLCipherCandidateOverview(t, call, "family-owner-session")
	recipient := familySharingSQLCipherCandidateOverview(t, call, "family-recipient-session")
	if owner.AdultID != "adult-synth-family-a" || recipient.AdultID != "adult-synth-family-b" ||
		owner.CompartmentID == recipient.CompartmentID || owner.Retention != agentcontext.FamilySharingRetentionStoreCandidate ||
		owner.Recovery != agentcontext.FamilySharingRecoveryStoreCandidate {
		t.Fatalf("synthetic family overviews = %+v / %+v; want separate compartments and unqualified candidate labels", owner, recipient)
	}

	const itemTitle = "SYNTHETIC_F22_API_SHARE_TITLE"
	const itemBody = "Synthetic exact-item API grant fixture; no real family data."
	created := call("family-owner-session", http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "title": itemTitle,
		"body": itemBody, "confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != owner.CompartmentID || itemEnvelope.Item.Version != 1 || itemEnvelope.Item.ContentSHA256 == "" {
		t.Fatalf("POST exact synthetic item = %d body %s; want version one in owner compartment", created.Code, created.Body.String())
	}
	ownerItemPath := familySharingAPIPrefix + "/compartments/" + itemEnvelope.Item.CompartmentID + "/items/" + itemEnvelope.Item.ID
	if denied := call("family-recipient-session", http.MethodGet, ownerItemPath, nil); denied.Code != http.StatusNotFound ||
		strings.Contains(denied.Body.String(), itemBody) {
		t.Fatalf("recipient direct item read before invitation = %d body %s; want content-free denial", denied.Code, denied.Body.String())
	}

	const unsharedItemTitle = "SYNTHETIC_F22_API_UNSHARED_TITLE"
	const unsharedItemBody = "Synthetic sharer-only item outside the consented grant."
	unsharedCreated := call("family-owner-session", http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "title": unsharedItemTitle,
		"body": unsharedItemBody, "confirm_synthetic_only": true,
	})
	var unsharedEnvelope familySharingItemResponse
	if unsharedCreated.Code != http.StatusCreated || json.Unmarshal(unsharedCreated.Body.Bytes(), &unsharedEnvelope) != nil ||
		unsharedEnvelope.Item.CompartmentID != owner.CompartmentID || unsharedEnvelope.Item.ID == itemEnvelope.Item.ID {
		t.Fatalf("POST second synthetic owner item = %d body %s; want a distinct private owner item", unsharedCreated.Code, unsharedCreated.Body.String())
	}

	const recipientItemTitle = "SYNTHETIC_F22_API_RECIPIENT_PRIVATE_TITLE"
	const recipientItemBody = "Synthetic recipient-owned private record; no real family data."
	recipientCreated := call("family-recipient-session", http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "title": recipientItemTitle,
		"body": recipientItemBody, "confirm_synthetic_only": true,
	})
	var recipientItemEnvelope familySharingItemResponse
	if recipientCreated.Code != http.StatusCreated || json.Unmarshal(recipientCreated.Body.Bytes(), &recipientItemEnvelope) != nil ||
		recipientItemEnvelope.Item.CompartmentID != recipient.CompartmentID ||
		recipientItemEnvelope.Item.CompartmentID == owner.CompartmentID || recipientItemEnvelope.Item.ID == itemEnvelope.Item.ID {
		t.Fatalf("POST synthetic recipient-owned item = %d body %s; want item in recipient's separate private compartment", recipientCreated.Code, recipientCreated.Body.String())
	}
	unsharedItemPath := familySharingAPIPrefix + "/compartments/" + unsharedEnvelope.Item.CompartmentID + "/items/" + unsharedEnvelope.Item.ID
	recipientItemPath := familySharingAPIPrefix + "/compartments/" + recipientItemEnvelope.Item.CompartmentID + "/items/" + recipientItemEnvelope.Item.ID
	if denied := call("family-recipient-session", http.MethodGet, unsharedItemPath, nil); denied.Code != http.StatusNotFound ||
		strings.Contains(denied.Body.String(), unsharedItemBody) {
		t.Fatalf("recipient read of unshared owner item before consent = %d body %s; want content-free denial", denied.Code, denied.Body.String())
	}
	if denied := call("family-owner-session", http.MethodGet, recipientItemPath, nil); denied.Code != http.StatusNotFound ||
		strings.Contains(denied.Body.String(), recipientItemBody) {
		t.Fatalf("owner read of recipient private item before consent = %d body %s; want content-free compartment denial", denied.Code, denied.Body.String())
	}

	createdInvitation := call("family-owner-session", http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": recipient.AdultID,
		"item_id": itemEnvelope.Item.ID, "expected_item_version": itemEnvelope.Item.Version,
		"expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead, "purpose": "Review one synthetic item",
		"expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if createdInvitation.Code != http.StatusCreated || json.Unmarshal(createdInvitation.Body.Bytes(), &invitationEnvelope) != nil ||
		invitationEnvelope.Invitation.ItemID != itemEnvelope.Item.ID {
		t.Fatalf("POST exact invitation = %d body %s; want invitation for exact item", createdInvitation.Code, createdInvitation.Body.String())
	}
	review := familySharingSQLCipherCandidateOverview(t, call, "family-recipient-session")
	if len(review.IncomingInvites) != 1 || review.IncomingInvites[0].ID != invitationEnvelope.Invitation.ID ||
		review.IncomingInvites[0].SharerAdultID != owner.AdultID || review.IncomingInvites[0].RecipientAdultID != recipient.AdultID ||
		review.IncomingInvites[0].CompartmentID != owner.CompartmentID || review.IncomingInvites[0].ItemID != itemEnvelope.Item.ID ||
		review.IncomingInvites[0].ItemVersion != itemEnvelope.Item.Version ||
		review.IncomingInvites[0].ItemContentSHA256 != itemEnvelope.Item.ContentSHA256 ||
		review.IncomingInvites[0].Scope != agentcontext.FamilySharingScopePassportItemRead ||
		review.IncomingInvites[0].State != "pending" || strings.Contains(mustFamilySharingSQLCipherCandidateJSON(t, review), itemBody) {
		t.Fatalf("recipient review before acceptance = %+v; want exact pending item/version/digest scope without item body", review)
	}

	accepted := call("family-recipient-session", http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
		})
	var acceptedEnvelope familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &acceptedEnvelope) != nil ||
		acceptedEnvelope.Grant.InvitationID != invitationEnvelope.Invitation.ID ||
		acceptedEnvelope.Grant.SharerAdultID != owner.AdultID || acceptedEnvelope.Grant.RecipientAdultID != recipient.AdultID ||
		acceptedEnvelope.Grant.CompartmentID != owner.CompartmentID || acceptedEnvelope.Grant.ItemID != itemEnvelope.Item.ID ||
		acceptedEnvelope.Grant.Scope != agentcontext.FamilySharingScopePassportItemRead || acceptedEnvelope.Grant.State != "active" ||
		strings.Contains(accepted.Body.String(), itemBody) {
		t.Fatalf("POST exact invitation acceptance = %d body %s; want metadata-only active single-item grant", accepted.Code, accepted.Body.String())
	}
	grant := acceptedEnvelope.Grant
	sharedItemPath := familySharingAPIPrefix + "/grants/" + grant.ID + "/items/" + itemEnvelope.Item.ID
	sharedRead := call("family-recipient-session", http.MethodGet, sharedItemPath, nil)
	var sharedEnvelope familySharingItemResponse
	if sharedRead.Code != http.StatusOK || json.Unmarshal(sharedRead.Body.Bytes(), &sharedEnvelope) != nil ||
		sharedEnvelope.Access != agentcontext.FamilySharingScopePassportItemRead || sharedEnvelope.Item.ID != itemEnvelope.Item.ID ||
		sharedEnvelope.Item.Version != itemEnvelope.Item.Version || sharedEnvelope.Item.ContentSHA256 != itemEnvelope.Item.ContentSHA256 ||
		sharedEnvelope.Item.Body != itemBody {
		t.Fatalf("GET exact granted item = %d body %s; want only the reviewed synthetic item", sharedRead.Code, sharedRead.Body.String())
	}
	if denied := call("family-recipient-session", http.MethodGet,
		familySharingAPIPrefix+"/grants/"+grant.ID+"/items/"+unsharedEnvelope.Item.ID, nil); denied.Code != http.StatusNotFound ||
		strings.Contains(denied.Body.String(), unsharedItemBody) {
		t.Fatalf("GET unshared owner item through exact grant = %d body %s; want content-free denial", denied.Code, denied.Body.String())
	}

	revoked := call("family-owner-session", http.MethodPost, familySharingAPIPrefix+"/grants/"+grant.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_grant": true,
	})
	var revokedEnvelope familySharingGrantResponse
	if revoked.Code != http.StatusOK || json.Unmarshal(revoked.Body.Bytes(), &revokedEnvelope) != nil ||
		revokedEnvelope.Grant.ID != grant.ID || revokedEnvelope.Grant.State != "revoked" || revokedEnvelope.Grant.RevokedAt == nil ||
		revokedEnvelope.Grant.ItemID != itemEnvelope.Item.ID || strings.Contains(revoked.Body.String(), itemBody) {
		t.Fatalf("POST exact grant revoke = %d body %s; want metadata-only revoked receipt", revoked.Code, revoked.Body.String())
	}
	if denied := call("family-recipient-session", http.MethodGet, sharedItemPath, nil); denied.Code != http.StatusNotFound ||
		strings.Contains(denied.Body.String(), itemBody) {
		t.Fatalf("GET granted item after revoke = %d body %s; want content-free denial", denied.Code, denied.Body.String())
	}
	revocationReadback := familySharingSQLCipherCandidateOverview(t, call, "family-recipient-session")
	if len(revocationReadback.IncomingGrants) != 1 || revocationReadback.IncomingGrants[0].ID != grant.ID ||
		revocationReadback.IncomingGrants[0].State != "revoked" ||
		strings.Contains(mustFamilySharingSQLCipherCandidateJSON(t, revocationReadback), itemBody) {
		t.Fatalf("recipient revoke readback before reopen = %+v; want redacted exact revoked grant", revocationReadback)
	}

	firstHandler.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close first synthetic family store: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x6c}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	reopenedHandler := newFamilySharingSQLCipherCandidateHandler(t, reopenedStore, authenticator)
	defer reopenedHandler.Close()
	var reopenedRequests []string
	reopenedCall := func(session, method, path string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, reopenedHandler, session, method, path, payload, &reopenedRequests)
	}
	recoveredRecipient := familySharingSQLCipherCandidateOverview(t, reopenedCall, "family-recipient-session")
	if recoveredRecipient.AdultID != recipient.AdultID || recoveredRecipient.CompartmentID != recipient.CompartmentID ||
		recoveredRecipient.Retention != agentcontext.FamilySharingRetentionStoreCandidate ||
		recoveredRecipient.Recovery != agentcontext.FamilySharingRecoveryStoreCandidate || len(recoveredRecipient.Items) != 1 ||
		recoveredRecipient.Items[0].ID != recipientItemEnvelope.Item.ID ||
		recoveredRecipient.Items[0].Version != recipientItemEnvelope.Item.Version ||
		recoveredRecipient.Items[0].ContentSHA256 != recipientItemEnvelope.Item.ContentSHA256 ||
		len(recoveredRecipient.IncomingGrants) != 1 || recoveredRecipient.Revision != revocationReadback.Revision {
		t.Fatalf("recipient overview after reopen = %+v; want its own exact private item and redacted grant receipt", recoveredRecipient)
	}
	recoveredGrant := recoveredRecipient.IncomingGrants[0]
	if recoveredGrant.ID != revokedEnvelope.Grant.ID || recoveredGrant.InvitationID != revokedEnvelope.Grant.InvitationID ||
		recoveredGrant.SharerAdultID != owner.AdultID || recoveredGrant.RecipientAdultID != recipient.AdultID ||
		recoveredGrant.CompartmentID != owner.CompartmentID || recoveredGrant.ItemID != itemEnvelope.Item.ID ||
		recoveredGrant.Scope != agentcontext.FamilySharingScopePassportItemRead || recoveredGrant.State != "revoked" ||
		recoveredGrant.RevokedAt == nil || !recoveredGrant.RevokedAt.Equal(*revokedEnvelope.Grant.RevokedAt) {
		t.Fatalf("revoked grant receipt after reopen = %+v; want exact metadata-only revoke readback %+v", recoveredGrant, revokedEnvelope.Grant)
	}
	if recoveredOverviewJSON := mustFamilySharingSQLCipherCandidateJSON(t, recoveredRecipient); strings.Contains(recoveredOverviewJSON, itemBody) {
		t.Fatalf("reopened recipient overview disclosed item body: %s", recoveredOverviewJSON)
	}
	for _, path := range []string{
		sharedItemPath,
		familySharingAPIPrefix + "/compartments/" + itemEnvelope.Item.CompartmentID + "/items/" + itemEnvelope.Item.ID,
		familySharingAPIPrefix + "/grants/" + grant.ID + "/items/" + unsharedEnvelope.Item.ID,
		unsharedItemPath,
	} {
		denied := reopenedCall("family-recipient-session", http.MethodGet, path, nil)
		if denied.Code != http.StatusNotFound || strings.Contains(denied.Body.String(), itemBody) {
			t.Errorf("recipient GET %s after SQLCipher reopen = %d body %s; want content-free denial", path, denied.Code, denied.Body.String())
		}
	}
	// Revocation removes only the recipient's grant. The original owner compartment
	// and exact source item must remain recoverable after the same SQLCipher reopen.
	recoveredOwner := familySharingSQLCipherCandidateOverview(t, reopenedCall, "family-owner-session")
	if recoveredOwner.AdultID != owner.AdultID || recoveredOwner.CompartmentID != owner.CompartmentID ||
		len(recoveredOwner.Items) != 2 {
		t.Fatalf("owner overview after revoke/reopen = %+v; want both exact private owner items", recoveredOwner)
	}
	foundSharedOwnerItem, foundUnsharedOwnerItem := false, false
	for _, ownerItem := range recoveredOwner.Items {
		switch ownerItem.ID {
		case itemEnvelope.Item.ID:
			foundSharedOwnerItem = ownerItem.Version == itemEnvelope.Item.Version && ownerItem.ContentSHA256 == itemEnvelope.Item.ContentSHA256
		case unsharedEnvelope.Item.ID:
			foundUnsharedOwnerItem = ownerItem.Version == unsharedEnvelope.Item.Version && ownerItem.ContentSHA256 == unsharedEnvelope.Item.ContentSHA256
		}
	}
	if !foundSharedOwnerItem || !foundUnsharedOwnerItem {
		t.Fatalf("owner items after revoke/reopen = %+v; want exact versions/digests for both the shared and unshared private items", recoveredOwner.Items)
	}
	ownerReadback := reopenedCall("family-owner-session", http.MethodGet, ownerItemPath, nil)
	var ownerItemEnvelope familySharingItemResponse
	if ownerReadback.Code != http.StatusOK || json.Unmarshal(ownerReadback.Body.Bytes(), &ownerItemEnvelope) != nil ||
		ownerItemEnvelope.Access != "owner_compartment" || ownerItemEnvelope.Item.ID != itemEnvelope.Item.ID ||
		ownerItemEnvelope.Item.CompartmentID != owner.CompartmentID || ownerItemEnvelope.Item.Version != itemEnvelope.Item.Version ||
		ownerItemEnvelope.Item.ContentSHA256 != itemEnvelope.Item.ContentSHA256 || ownerItemEnvelope.Item.Body != itemBody {
		t.Fatalf("owner exact item read after revoke/reopen = %d body %s; want the unchanged original source item", ownerReadback.Code, ownerReadback.Body.String())
	}
	recipientPrivateReadback := reopenedCall("family-recipient-session", http.MethodGet, recipientItemPath, nil)
	var recipientPrivateEnvelope familySharingItemResponse
	if recipientPrivateReadback.Code != http.StatusOK || json.Unmarshal(recipientPrivateReadback.Body.Bytes(), &recipientPrivateEnvelope) != nil ||
		recipientPrivateEnvelope.Access != "owner_compartment" || recipientPrivateEnvelope.Item.ID != recipientItemEnvelope.Item.ID ||
		recipientPrivateEnvelope.Item.CompartmentID != recipient.CompartmentID ||
		recipientPrivateEnvelope.Item.Version != recipientItemEnvelope.Item.Version ||
		recipientPrivateEnvelope.Item.ContentSHA256 != recipientItemEnvelope.Item.ContentSHA256 ||
		recipientPrivateEnvelope.Item.Body != recipientItemBody {
		t.Fatalf("recipient private item after revoke/reopen = %d body %s; want its unchanged exact private record", recipientPrivateReadback.Code, recipientPrivateReadback.Body.String())
	}
	if denied := reopenedCall("family-owner-session", http.MethodGet, recipientItemPath, nil); denied.Code != http.StatusNotFound ||
		strings.Contains(denied.Body.String(), recipientItemBody) {
		t.Fatalf("owner cross-compartment read after reopen = %d body %s; want content-free denial", denied.Code, denied.Body.String())
	}
	for _, request := range reopenedRequests {
		if !strings.HasPrefix(request, http.MethodGet+" ") {
			t.Fatalf("recovery issued a non-read request %q; it must recover the receipt without repeating writes", request)
		}
	}
	if len(reopenedRequests) != 9 {
		t.Fatalf("requests after reopen = %v; want recipient overview, four denied recipient reads, owner overview, owner and recipient private item reads, and owner cross-compartment denial without replaying accept/revoke", reopenedRequests)
	}
	if finalStatus, err := reopenedStore.Status(ctx); err != nil || finalStatus.State != "synthetic-only-unqualified" || finalStatus.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v, error %v; want real-data import disabled", finalStatus, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close reopened synthetic family store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
}

func newFamilySharingSQLCipherCandidateHandler(
	t *testing.T,
	store privatepersonal.Store,
	authenticator familySharingTestAuthenticator,
) *closeableHandler {
	t.Helper()
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizer(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		nil, nil, nil, nil, nil, nil, authenticator,
		"127.0.0.1:8787", "http://127.0.0.1:5173", "http://127.0.0.1:5174",
	)
	if err != nil {
		t.Fatalf("construct synthetic family API handler: %v", err)
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("constructed family API handler type is %T; want closeable handler", handler)
	}
	closeable.api.passportStore = store
	return closeable
}

func familySharingSQLCipherCandidateCall(
	t *testing.T,
	handler http.Handler,
	session, method, path string,
	payload any,
	requests *[]string,
) *httptest.ResponseRecorder {
	t.Helper()
	if requests != nil {
		*requests = append(*requests, method+" "+path)
	}
	var body *bytes.Reader
	if payload == nil {
		body = bytes.NewReader(nil)
	} else {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal family API payload: %v", err)
		}
		body = bytes.NewReader(encoded)
	}
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, body)
	request.Header.Set(familySyntheticSessionHeader, session)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		request.Header.Set("Origin", "http://127.0.0.1:5173")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func familySharingSQLCipherCandidateOverview(
	t *testing.T,
	call func(string, string, string, any) *httptest.ResponseRecorder,
	session string,
) agentcontext.FamilySharingOverview {
	t.Helper()
	response := call(session, http.MethodGet, familySharingAPIPrefix+"/me", nil)
	var overview agentcontext.FamilySharingOverview
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &overview) != nil {
		t.Fatalf("GET family overview as %s = %d body %s; want JSON overview", session, response.Code, response.Body.String())
	}
	return overview
}

func mustFamilySharingSQLCipherCandidateJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal family metadata: %v", err)
	}
	return string(encoded)
}
