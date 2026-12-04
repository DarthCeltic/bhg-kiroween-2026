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

// This candidate API test models a lost revoke response by dropping the local
// HTTP response after the route has run. It then recovers only through fresh
// reads after closing and reopening the SQLCipher store.
// The fixtures are synthetic identities and content; this is not installed
// service or real-family acceptance.
func TestSyntheticFamilySharingLostRevokeResponseRecoversAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-sharing-lost-revoke.sqlcipher")
	key := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	var store privatepersonal.Store
	var connector *sqlcipher.Connector
	var handler *closeableHandler
	t.Cleanup(func() {
		if handler != nil {
			handler.Close()
		}
		if store != nil {
			if err := store.Close(); err != nil {
				t.Errorf("close synthetic family store during cleanup: %v", err)
			}
		}
		if connector != nil {
			if err := connector.Close(); err != nil {
				t.Errorf("close synthetic family SQLCipher connector during cleanup: %v", err)
			}
		}
	})

	store, connector = openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{
		"lost-revoke-owner-session":     {PassportOwnerID: "passport-owner-synth-lost-revoke-a", AdultID: "adult-synth-lost-revoke-a", IdentityRevision: 3},
		"lost-revoke-recipient-session": {PassportOwnerID: "passport-owner-synth-lost-revoke-b", AdultID: "adult-synth-lost-revoke-b", IdentityRevision: 7},
	}}
	handler = newFamilySharingSQLCipherCandidateHandler(t, store, authenticator)
	var initialRequests []string
	call := func(session, method, path string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, handler, session, method, path, payload, &initialRequests)
	}
	ownerSession := "lost-revoke-owner-session"
	recipientSession := "lost-revoke-recipient-session"
	owner := familySharingSQLCipherCandidateOverview(t, call, ownerSession)
	recipient := familySharingSQLCipherCandidateOverview(t, call, recipientSession)
	if owner.AdultID == recipient.AdultID || owner.CompartmentID == recipient.CompartmentID {
		t.Fatalf("synthetic family overviews = %+v / %+v; want distinct adults and private compartments", owner, recipient)
	}

	const title = "SYNTHETIC_F22_LOST_REVOKE_TITLE"
	const body = "Synthetic exact-item wording displayed before a lost revoke response."
	created := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  title,
		"body":                   body,
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != owner.CompartmentID || itemEnvelope.Item.Version != 1 ||
		itemEnvelope.Item.ContentSHA256 == "" {
		t.Fatalf("POST exact synthetic item = %d body %s; want version one in the owner's compartment", created.Code, created.Body.String())
	}

	invitations := call(ownerSession, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           recipient.AdultID,
		"item_id":                      itemEnvelope.Item.ID,
		"expected_item_version":        itemEnvelope.Item.Version,
		"expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Review this one synthetic item",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if invitations.Code != http.StatusCreated || json.Unmarshal(invitations.Body.Bytes(), &invitationEnvelope) != nil ||
		invitationEnvelope.Invitation.ItemID != itemEnvelope.Item.ID ||
		invitationEnvelope.Invitation.ItemVersion != itemEnvelope.Item.Version ||
		invitationEnvelope.Invitation.ItemContentSHA256 != itemEnvelope.Item.ContentSHA256 {
		t.Fatalf("POST exact version invitation = %d body %s; want the reviewed item ID, version, and digest", invitations.Code, invitations.Body.String())
	}
	accepted := call(recipientSession,
		http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept",
		map[string]any{
			"contract_version":    agentcontext.FamilySharingContractVersion,
			"confirm_exact_scope": true,
		},
	)
	var grantEnvelope familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &grantEnvelope) != nil ||
		grantEnvelope.Grant.State != "active" || grantEnvelope.Grant.ItemID != itemEnvelope.Item.ID ||
		grantEnvelope.Grant.Scope != agentcontext.FamilySharingScopePassportItemRead ||
		grantEnvelope.Grant.SharerAdultID != owner.AdultID || grantEnvelope.Grant.RecipientAdultID != recipient.AdultID {
		t.Fatalf("POST exact invitation acceptance = %d body %s; want the active reviewed grant for distinct adults", accepted.Code, accepted.Body.String())
	}
	grant := grantEnvelope.Grant
	sharedItemPath := familySharingAPIPrefix + "/grants/" + grant.ID + "/items/" + itemEnvelope.Item.ID
	sharedRead := call(recipientSession, http.MethodGet, sharedItemPath, nil)
	var sharedEnvelope familySharingItemResponse
	if sharedRead.Code != http.StatusOK || json.Unmarshal(sharedRead.Body.Bytes(), &sharedEnvelope) != nil ||
		sharedEnvelope.Access != agentcontext.FamilySharingScopePassportItemRead ||
		sharedEnvelope.Item.ID != itemEnvelope.Item.ID || sharedEnvelope.Item.Version != itemEnvelope.Item.Version ||
		sharedEnvelope.Item.ContentSHA256 != itemEnvelope.Item.ContentSHA256 || sharedEnvelope.Item.Body != body {
		t.Fatalf("GET active exact grant = %d body %s; want the one explicitly approved synthetic item", sharedRead.Code, sharedRead.Body.String())
	}
	previouslyDisplayedBody := sharedEnvelope.Item.Body
	if previouslyDisplayedBody != body {
		t.Fatalf("recipient display readback = %q; want the exact synthetic body before revocation", previouslyDisplayedBody)
	}

	revokePath := familySharingAPIPrefix + "/grants/" + grant.ID + "/revoke"
	// The route commits the revoke, but the synthetic transport consumes and
	// drops the response so the caller observes an uncertain outcome.
	revokePayload, err := json.Marshal(map[string]any{
		"contract_version":    agentcontext.FamilySharingContractVersion,
		"confirm_exact_grant": true,
	})
	if err != nil {
		t.Fatalf("marshal synthetic exact revoke payload: %v", err)
	}
	revokeRequest, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+revokePath, bytes.NewReader(revokePayload))
	if err != nil {
		t.Fatalf("construct synthetic exact revoke request: %v", err)
	}
	revokeRequest.Header.Set(familySyntheticSessionHeader, ownerSession)
	revokeRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	revokeRequest.Header.Set("Content-Type", "application/json")
	lostResponseTransport := &familySharingDropResponseTransport{
		handler: handler,
		method:  http.MethodPost,
		path:    revokePath,
	}
	revokeClient := &http.Client{Transport: lostResponseTransport}
	response, err := revokeClient.Do(revokeRequest)
	if response != nil {
		_ = response.Body.Close()
	}
	if err == nil || lostResponseTransport.dropped != 1 || lostResponseTransport.statusCode != http.StatusOK {
		t.Fatalf("revoke request with dropped response = response %v, error %v, drops %d, server status %d; want one committed 200 response dropped at the transport boundary", response, err, lostResponseTransport.dropped, lostResponseTransport.statusCode)
	}

	handler.Close()
	handler = nil
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store after lost revoke response: %v", err)
	}
	store = nil
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector after lost revoke response: %v", err)
	}
	connector = nil

	reopenKey := bytes.Repeat([]byte{0x73}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	store, connector = openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, store)
	handler = newFamilySharingSQLCipherCandidateHandler(t, store, authenticator)
	var recoveryRequests []string
	recover := func(session, method, path string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, handler, session, method, path, payload, &recoveryRequests)
	}

	recoveredRecipient := familySharingSQLCipherCandidateOverview(t, recover, recipientSession)
	if recoveredRecipient.AdultID != recipient.AdultID || recoveredRecipient.CompartmentID != recipient.CompartmentID ||
		recoveredRecipient.CompartmentID == owner.CompartmentID || len(recoveredRecipient.IncomingGrants) != 1 {
		t.Fatalf("recipient overview after lost-response reopen = %+v; want its own compartment and one revoked grant", recoveredRecipient)
	}
	recoveredGrant := recoveredRecipient.IncomingGrants[0]
	if recoveredGrant.ID != grant.ID || recoveredGrant.InvitationID != invitationEnvelope.Invitation.ID ||
		recoveredGrant.SharerAdultID != owner.AdultID || recoveredGrant.RecipientAdultID != recipient.AdultID ||
		recoveredGrant.CompartmentID != owner.CompartmentID || recoveredGrant.ItemID != itemEnvelope.Item.ID ||
		recoveredGrant.State != "revoked" || recoveredGrant.RevokedAt == nil {
		t.Fatalf("redacted grant after lost-response reopen = %+v; want exact revoked receipt metadata", recoveredGrant)
	}
	recipientOverviewJSON := mustFamilySharingSQLCipherCandidateJSON(t, recoveredRecipient)
	if strings.Contains(recipientOverviewJSON, previouslyDisplayedBody) {
		t.Fatalf("recipient overview after lost-response reopen exposed previously displayed wording: %s", recipientOverviewJSON)
	}

	denied := recover(recipientSession, http.MethodGet, sharedItemPath, nil)
	if denied.Code != http.StatusNotFound || strings.Contains(denied.Body.String(), previouslyDisplayedBody) {
		t.Fatalf("recipient GET after lost-response reopen = %d body %s; want content-free denial without replaying revoke", denied.Code, denied.Body.String())
	}
	ownerRead := recover(ownerSession, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+owner.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	var ownerEnvelope familySharingItemResponse
	if ownerRead.Code != http.StatusOK || json.Unmarshal(ownerRead.Body.Bytes(), &ownerEnvelope) != nil ||
		ownerEnvelope.Access != "owner_compartment" || ownerEnvelope.Item.ID != itemEnvelope.Item.ID ||
		ownerEnvelope.Item.CompartmentID != owner.CompartmentID || ownerEnvelope.Item.Version != itemEnvelope.Item.Version ||
		ownerEnvelope.Item.ContentSHA256 != itemEnvelope.Item.ContentSHA256 || ownerEnvelope.Item.Body != previouslyDisplayedBody {
		t.Fatalf("owner source read after lost-response reopen = %d body %s; want unchanged exact source item in the owner's compartment", ownerRead.Code, ownerRead.Body.String())
	}
	for _, request := range recoveryRequests {
		if !strings.HasPrefix(request, http.MethodGet+" ") {
			t.Fatalf("read-only recovery request = %q; want GET-only receipt/read recovery and no repeated revoke", request)
		}
	}
	if len(recoveryRequests) != 3 {
		t.Fatalf("requests after lost-response reopen = %v; want recipient overview, denied exact read, and owner source read only", recoveryRequests)
	}
	if status, err := store.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("candidate store status after lost-response recovery = %+v, error %v; want synthetic-only with real-data import disabled", status, err)
	}
}

type familySharingDropResponseTransport struct {
	handler    http.Handler
	method     string
	path       string
	dropped    int
	statusCode int
}

func (transport *familySharingDropResponseTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	transport.handler.ServeHTTP(recorder, request)
	if request.Method == transport.method && request.URL.Path == transport.path {
		transport.dropped++
		transport.statusCode = recorder.Code
		return nil, errors.New("synthetic transport dropped the response after the revoke handler returned")
	}
	return recorder.Result(), nil
}
