package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const familySyntheticSessionHeader = "X-Test-Synthetic-Family-Session"

type familySharingTestAuthenticator struct {
	principalBySession map[string]string
	identityBySession  map[string]agentcontext.FamilySharingPrincipalIdentity
}

func (a familySharingTestAuthenticator) SecurityBoundaryStatus() SecurityBoundaryStatus {
	return SecurityBoundaryStatus{
		RuntimeMode: qualifiedWindowsBrokerRuntime, SameUserProcessIsolation: "qualified",
		OwnerVerification: "qualified", SensitiveAuthorizationAvailable: true,
	}
}

func (a familySharingTestAuthenticator) AuthorizeSensitiveAction(_ context.Context, request *http.Request) error {
	if !a.hasSyntheticSession(request.Header.Get(familySyntheticSessionHeader)) {
		return errors.New("synthetic session not recognized")
	}
	return nil
}

func (a familySharingTestAuthenticator) VerifiedFamilyAdultPrincipal(_ context.Context, request *http.Request) (agentcontext.FamilySharingPrincipalIdentity, error) {
	session := request.Header.Get(familySyntheticSessionHeader)
	if identity, ok := a.identityBySession[session]; ok {
		return identity, nil
	}
	principal, ok := a.principalBySession[session]
	if !ok {
		return agentcontext.FamilySharingPrincipalIdentity{}, errors.New("synthetic adult session not recognized")
	}
	if principal == "" {
		return agentcontext.FamilySharingPrincipalIdentity{}, nil
	}
	return agentcontext.FamilySharingPrincipalIdentity{
		PassportOwnerID: "passport-owner-synth-" + strings.TrimPrefix(principal, "adult-synth-"),
		AdultID:         principal, IdentityRevision: 1,
	}, nil
}

func (a familySharingTestAuthenticator) hasSyntheticSession(session string) bool {
	if _, ok := a.principalBySession[session]; ok {
		return true
	}
	_, ok := a.identityBySession[session]
	return ok
}

func TestFamilySharingAPIRequiresSeparateAuthenticatedAdultsAndExactScopedGrant(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	store := agentcontext.NewFamilySharingStoreWithClock(func() time.Time { return now })
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}

	adultA := familySharingGetOverview(t, clientA)
	adultB := familySharingGetOverview(t, clientB)
	if adultA.AdultID != "adult-synth-a" || adultB.AdultID != "adult-synth-b" || adultA.CompartmentID == adultB.CompartmentID ||
		adultA.ContractVersion != agentcontext.FamilySharingContractVersion || adultA.Retention != agentcontext.FamilySharingRetentionSessionOnly ||
		adultA.Recovery != agentcontext.FamilySharingRecoverySessionOnly || adultA.DevicePairing != agentcontext.FamilySharingDevicePairingStatus {
		t.Fatalf("GET /me for two synthetic API clients = %#v / %#v; want distinct private mock compartments and unqualified pairing", adultA, adultB)
	}

	const privateTitle = "SYNTHETIC_PRIVATE_ADULT_A_TITLE"
	const privateBody = "SYNTHETIC_PRIVATE_ADULT_A_BODY"
	createdA := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion,
		"title":            privateTitle, "body": privateBody, "confirm_synthetic_only": true,
	})
	if createdA.Code != http.StatusCreated || createdA.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("POST /items as adult A = %d headers=%v body=%s; want 201 no-store", createdA.Code, createdA.Header, createdA.Body)
	}
	var createdItemResponse familySharingItemResponse
	if err := json.Unmarshal(createdA.Body.Bytes(), &createdItemResponse); err != nil || createdItemResponse.ContractVersion != agentcontext.FamilySharingContractVersion ||
		createdItemResponse.Access != "owner_compartment" || createdItemResponse.Item.Title != privateTitle || createdItemResponse.Item.Body != privateBody {
		t.Fatalf("POST /items response = %#v decode error %v; want exact synthetic owner item", createdItemResponse, err)
	}
	item := createdItemResponse.Item
	itemPath := familySharingAPIPrefix + "/compartments/" + item.CompartmentID + "/items/" + item.ID
	ownerRead := familySharingAPICall(t, clientA, http.MethodGet, itemPath, nil)
	var ownerReadEnvelope familySharingItemResponse
	if ownerRead.Code != http.StatusOK || json.Unmarshal(ownerRead.Body.Bytes(), &ownerReadEnvelope) != nil || ownerReadEnvelope.Access != "owner_compartment" ||
		ownerReadEnvelope.Item.ID != item.ID || ownerReadEnvelope.Item.Version != item.Version || ownerReadEnvelope.Item.ContentSHA256 != item.ContentSHA256 || ownerReadEnvelope.Item.Body != privateBody {
		t.Fatalf("GET own exact item = %d body=%s; want authenticated owner readback", ownerRead.Code, ownerRead.Body.String())
	}

	deniedRead := familySharingAPICall(t, clientB, http.MethodGet, itemPath, nil)
	if deniedRead.Code != http.StatusNotFound || strings.Contains(deniedRead.Body.String(), privateTitle) || strings.Contains(deniedRead.Body.String(), privateBody) {
		t.Fatalf("GET adult A item as adult B without grant = %d body=%s; want content-free 404", deniedRead.Code, deniedRead.Body.String())
	}
	bOverview := familySharingGetOverview(t, clientB)
	if len(bOverview.Items) != 0 || strings.Contains(mustJSON(t, bOverview), privateBody) {
		t.Fatalf("GET /me as adult B = %#v; want only B's own empty compartment", bOverview)
	}

	wrongVersion := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": "bhg.family-sharing.v0", "title": "SYNTHETIC_WRONG_VERSION", "body": "Must not be saved.", "confirm_synthetic_only": true,
	})
	if wrongVersion.Code != http.StatusBadRequest || strings.Contains(wrongVersion.Body.String(), "Must not be saved") {
		t.Fatalf("POST /items with unsupported contract = %d body=%s; want content-free 400", wrongVersion.Code, wrongVersion.Body.String())
	}
	clientIdentityOverride := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "adult_id": "adult-synth-b",
		"title": "SYNTHETIC_OVERRIDE", "body": "Must not be saved.", "confirm_synthetic_only": true,
	})
	if clientIdentityOverride.Code != http.StatusBadRequest {
		t.Fatalf("POST /items with client-controlled adult identity = %d body=%s; want strict-schema 400", clientIdentityOverride.Code, clientIdentityOverride.Body.String())
	}

	inviteResponse := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":   agentcontext.FamilySharingContractVersion,
		"recipient_adult_id": adultB.AdultID, "item_id": item.ID, "scope": agentcontext.FamilySharingScopePassportItemRead,
		"expected_item_version": item.Version, "expected_item_content_sha256": item.ContentSHA256,
		"purpose": "Review this one synthetic item", "expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	if inviteResponse.Code != http.StatusCreated {
		t.Fatalf("POST /invitations as adult A = %d body=%s; want 201", inviteResponse.Code, inviteResponse.Body.String())
	}
	var inviteEnvelope familySharingInvitationResponse
	if err := json.Unmarshal(inviteResponse.Body.Bytes(), &inviteEnvelope); err != nil || inviteEnvelope.ContractVersion != agentcontext.FamilySharingContractVersion ||
		inviteEnvelope.Invitation.State != "pending" || inviteEnvelope.Invitation.Scope != agentcontext.FamilySharingScopePassportItemRead ||
		inviteEnvelope.Invitation.ItemID != item.ID || inviteEnvelope.Invitation.ItemContentSHA256 != item.ContentSHA256 {
		t.Fatalf("POST /invitations response = %#v decode error %v; want exact one-item pending invitation", inviteEnvelope, err)
	}
	invitationID := inviteEnvelope.Invitation.ID
	stillDenied := familySharingAPICall(t, clientB, http.MethodGet, itemPath, nil)
	if stillDenied.Code != http.StatusNotFound || strings.Contains(stillDenied.Body.String(), privateBody) {
		t.Fatalf("GET adult A item by invite recipient before acceptance = %d body=%s; want content-free 404", stillDenied.Code, stillDenied.Body.String())
	}
	wrongScope := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": adultB.AdultID,
		"item_id": item.ID, "scope": "passport.compartment.read", "purpose": "Too broad", "expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	if wrongScope.Code != http.StatusBadRequest {
		t.Fatalf("POST /invitations with broad scope = %d body=%s; want 400", wrongScope.Code, wrongScope.Body.String())
	}

	acceptPath := familySharingAPIPrefix + "/invitations/" + invitationID + "/accept"
	unconfirmed := familySharingAPICall(t, clientB, http.MethodPost, acceptPath, map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": false,
	})
	if unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("POST /invitations/{id}/accept without explicit confirmation = %d body=%s; want 400", unconfirmed.Code, unconfirmed.Body.String())
	}
	wrongRecipient := familySharingAPICall(t, clientA, http.MethodPost, acceptPath, map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	})
	if wrongRecipient.Code != http.StatusNotFound {
		t.Fatalf("POST /invitations/{id}/accept by inviter = %d body=%s; want non-disclosing 404", wrongRecipient.Code, wrongRecipient.Body.String())
	}
	accepted := familySharingAPICall(t, clientB, http.MethodPost, acceptPath, map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	})
	if accepted.Code != http.StatusOK {
		t.Fatalf("POST /invitations/{id}/accept by recipient = %d body=%s; want 200", accepted.Code, accepted.Body.String())
	}
	var grantEnvelope familySharingGrantResponse
	if err := json.Unmarshal(accepted.Body.Bytes(), &grantEnvelope); err != nil || grantEnvelope.Grant.State != "active" ||
		grantEnvelope.Grant.Scope != agentcontext.FamilySharingScopePassportItemRead || grantEnvelope.Grant.ItemID != item.ID || grantEnvelope.Grant.CompartmentID != item.CompartmentID {
		t.Fatalf("POST /invitations/{id}/accept response = %#v decode error %v; want exact one-item active grant", grantEnvelope, err)
	}
	grantID := grantEnvelope.Grant.ID
	replayedAccept := familySharingAPICall(t, clientB, http.MethodPost, acceptPath, map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	})
	if replayedAccept.Code != http.StatusConflict {
		t.Fatalf("POST /invitations/{id}/accept replay = %d body=%s; want 409", replayedAccept.Code, replayedAccept.Body.String())
	}

	directAfterAcceptance := familySharingAPICall(t, clientB, http.MethodGet, itemPath, nil)
	if directAfterAcceptance.Code != http.StatusNotFound || strings.Contains(directAfterAcceptance.Body.String(), privateBody) {
		t.Fatalf("direct GET adult A item after invitation acceptance = %d body=%s; want content-free 404 until exact grant-bound read", directAfterAcceptance.Code, directAfterAcceptance.Body.String())
	}
	sharedPath := familySharingAPIPrefix + "/grants/" + grantID + "/items/" + item.ID
	sharedRead := familySharingAPICall(t, clientB, http.MethodGet, sharedPath, nil)
	var sharedEnvelope familySharingItemResponse
	if sharedRead.Code != http.StatusOK || json.Unmarshal(sharedRead.Body.Bytes(), &sharedEnvelope) != nil ||
		sharedEnvelope.Access != agentcontext.FamilySharingScopePassportItemRead || sharedEnvelope.Item.ID != item.ID ||
		sharedEnvelope.Item.Body != privateBody || sharedEnvelope.Item.ContentSHA256 != item.ContentSHA256 {
		t.Fatalf("GET exact shared item as accepted adult B = %d body=%s; want exact item under one-item grant", sharedRead.Code, sharedRead.Body.String())
	}

	secondItemResponse := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion,
		"title":            "SYNTHETIC_UNSHARED_TITLE", "body": "SYNTHETIC_UNSHARED_BODY", "confirm_synthetic_only": true,
	})
	var secondItemEnvelope familySharingItemResponse
	if secondItemResponse.Code != http.StatusCreated || json.Unmarshal(secondItemResponse.Body.Bytes(), &secondItemEnvelope) != nil {
		t.Fatalf("POST second private item as adult A = %d body=%s; want 201", secondItemResponse.Code, secondItemResponse.Body.String())
	}
	unsharedPath := familySharingAPIPrefix + "/compartments/" + secondItemEnvelope.Item.CompartmentID + "/items/" + secondItemEnvelope.Item.ID
	unsharedRead := familySharingAPICall(t, clientB, http.MethodGet, unsharedPath, nil)
	if unsharedRead.Code != http.StatusNotFound || strings.Contains(unsharedRead.Body.String(), "SYNTHETIC_UNSHARED_BODY") {
		t.Fatalf("GET second adult A item under grant for another item = %d body=%s; want content-free 404", unsharedRead.Code, unsharedRead.Body.String())
	}

	revoked := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/grants/"+grantID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_grant": true,
	})
	var revokedEnvelope familySharingGrantResponse
	if revoked.Code != http.StatusOK || json.Unmarshal(revoked.Body.Bytes(), &revokedEnvelope) != nil || revokedEnvelope.Grant.State != "revoked" {
		t.Fatalf("POST /grants/{id}/revoke by sharer = %d body=%s; want revoked receipt", revoked.Code, revoked.Body.String())
	}
	readAfterRevoke := familySharingAPICall(t, clientB, http.MethodGet, sharedPath, nil)
	if readAfterRevoke.Code != http.StatusNotFound || strings.Contains(readAfterRevoke.Body.String(), privateBody) {
		t.Fatalf("GET exact item after revocation = %d body=%s; want content-free 404", readAfterRevoke.Code, readAfterRevoke.Body.String())
	}
}

func TestFamilySharingAPIRequiresStablePassportOwnerCompartmentBinding(t *testing.T) {
	t.Run("two owners bind to separate compartments and sharing still needs an exact grant", func(t *testing.T) {
		store := agentcontext.NewFamilySharingStore()
		authenticator := familySharingTestAuthenticator{identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{
			"owner-session-a": {PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a", IdentityRevision: 11},
			"owner-session-b": {PassportOwnerID: "passport-owner-synth-b", AdultID: "adult-synth-b", IdentityRevision: 23},
		}}
		server := newFamilySharingTestServer(t, store, authenticator)
		clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "owner-session-a"}
		clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "owner-session-b"}
		overviewA := familySharingGetOverview(t, clientA)
		overviewB := familySharingGetOverview(t, clientB)
		if overviewA.AdultID != "adult-synth-a" || overviewB.AdultID != "adult-synth-b" || overviewA.CompartmentID == overviewB.CompartmentID {
			t.Fatalf("authenticated owner overviews = %#v / %#v; want separate exact adult compartments", overviewA, overviewB)
		}
		bindings := store.SnapshotState().PrincipalBindings
		if len(bindings) != 2 || bindings[0].CompartmentID == bindings[1].CompartmentID {
			t.Fatalf("authenticated owner bindings = %#v; want two distinct persisted candidate bindings", bindings)
		}

		created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "title": "SYNTHETIC_BINDING_PRIVATE",
			"body": "Synthetic owner A private note", "confirm_synthetic_only": true,
		})
		var itemEnvelope familySharingItemResponse
		if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
			t.Fatalf("POST private item as bound owner A = %d body=%s; want creation", created.Code, created.Body.String())
		}
		itemPath := familySharingAPIPrefix + "/compartments/" + itemEnvelope.Item.CompartmentID + "/items/" + itemEnvelope.Item.ID
		if denied := familySharingAPICall(t, clientB, http.MethodGet, itemPath, nil); denied.Code != http.StatusNotFound || strings.Contains(denied.Body.String(), itemEnvelope.Item.Body) {
			t.Fatalf("read owner A item as separately bound owner B = %d body=%s; want content-free denial until exact grant", denied.Code, denied.Body.String())
		}
	})

	t.Run("missing identity fields fail before exposing a compartment", func(t *testing.T) {
		tests := []struct {
			name     string
			identity agentcontext.FamilySharingPrincipalIdentity
		}{
			{name: "missing owner", identity: agentcontext.FamilySharingPrincipalIdentity{AdultID: "adult-synth-a", IdentityRevision: 1}},
			{name: "missing adult", identity: agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", IdentityRevision: 1}},
			{name: "missing identity revision", identity: agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a"}},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				server := newFamilySharingTestServer(t, agentcontext.NewFamilySharingStore(), familySharingTestAuthenticator{
					identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{"owner-session": test.identity},
				})
				client := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "owner-session"}
				response := familySharingAPICall(t, client, http.MethodGet, familySharingAPIPrefix+"/me", nil)
				if response.Code != http.StatusConflict || strings.Contains(response.Body.String(), "compartment_id") {
					t.Fatalf("GET /me with incomplete authenticated principal = %d body=%s; want conflict without compartment metadata", response.Code, response.Body.String())
				}
			})
		}
	})

	t.Run("stale revision, ambiguous owner, and cross-adult remapping fail closed", func(t *testing.T) {
		cases := []struct {
			name          string
			initial       agentcontext.FamilySharingPrincipalIdentity
			replacement   agentcontext.FamilySharingPrincipalIdentity
			secondSession string
		}{
			{
				name: "stale revision", initial: agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a", IdentityRevision: 1},
				replacement: agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a", IdentityRevision: 2},
			},
			{
				name: "same owner resolves to another adult", initial: agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a", IdentityRevision: 1},
				replacement: agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-b", IdentityRevision: 1},
			},
			{
				name: "second owner claims bound adult", initial: agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-a", AdultID: "adult-synth-a", IdentityRevision: 1},
				replacement: agentcontext.FamilySharingPrincipalIdentity{PassportOwnerID: "passport-owner-synth-b", AdultID: "adult-synth-a", IdentityRevision: 1}, secondSession: "other-owner-session",
			},
		}
		for _, test := range cases {
			t.Run(test.name, func(t *testing.T) {
				identities := map[string]agentcontext.FamilySharingPrincipalIdentity{
					"owner-session": test.initial,
				}
				if test.secondSession != "" {
					identities[test.secondSession] = test.replacement
				}
				server := newFamilySharingTestServer(t, agentcontext.NewFamilySharingStore(), familySharingTestAuthenticator{identityBySession: identities})
				client := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "owner-session"}
				if first := familySharingAPICall(t, client, http.MethodGet, familySharingAPIPrefix+"/me", nil); first.Code != http.StatusOK {
					t.Fatalf("initial owner binding = %d body=%s; want success", first.Code, first.Body.String())
				}
				if test.secondSession != "" {
					client.session = test.secondSession
				} else {
					identities["owner-session"] = test.replacement
				}
				response := familySharingAPICall(t, client, http.MethodGet, familySharingAPIPrefix+"/me", nil)
				if response.Code != http.StatusConflict || strings.Contains(response.Body.String(), "compartment_id") {
					t.Fatalf("GET /me with stale/ambiguous/cross-adult principal = %d body=%s; want conflict without compartment metadata", response.Code, response.Body.String())
				}
			})
		}
	})
}

func TestFamilySharingAPICrossAdultItemReadDoesNotRevealItemExistence(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultA := familySharingGetOverview(t, clientA)
	if _, err := store.Overview("adult-synth-b"); err != nil {
		t.Fatalf("Overview(adult-synth-b) error = %v, want nil", err)
	}
	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_PRIVATE_EXISTING_TITLE",
		"body":                   "SYNTHETIC_PRIVATE_EXISTING_BODY",
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST synthetic item = %d body=%s; want 201", created.Code, created.Body.String())
	}
	basePath := familySharingAPIPrefix + "/compartments/" + adultA.CompartmentID + "/items/"
	existingItemDenied := familySharingAPICall(t, clientB, http.MethodGet, basePath+itemEnvelope.Item.ID, nil)
	missingItemDenied := familySharingAPICall(t, clientB, http.MethodGet, basePath+"fitem-synthetic-missing", nil)
	if existingItemDenied.Code != http.StatusNotFound || missingItemDenied.Code != existingItemDenied.Code ||
		missingItemDenied.Body.String() != existingItemDenied.Body.String() ||
		strings.Contains(existingItemDenied.Body.String(), itemEnvelope.Item.Title) || strings.Contains(existingItemDenied.Body.String(), itemEnvelope.Item.Body) {
		t.Fatalf("cross-adult GET existing/missing item = %d %q / %d %q; want identical content-free 404 responses",
			existingItemDenied.Code, existingItemDenied.Body.String(), missingItemDenied.Code, missingItemDenied.Body.String())
	}
}

func TestFamilySharingAPIDeclineIsRecipientOnlyIdempotentAndNeverGrants(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultB := familySharingGetOverview(t, clientB)
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_DECLINE_TITLE",
		"body":                   "SYNTHETIC_DECLINE_BODY",
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST /items for decline scenario = %d body=%s, want synthetic item created", created.Code, created.Body.String())
	}
	createdInvite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           adultB.AdultID,
		"item_id":                      itemEnvelope.Item.ID,
		"expected_item_version":        itemEnvelope.Item.Version,
		"expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Review one synthetic note",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if createdInvite.Code != http.StatusCreated || json.Unmarshal(createdInvite.Body.Bytes(), &invitationEnvelope) != nil {
		t.Fatalf("POST /invitations for decline scenario = %d body=%s, want exact pending invitation", createdInvite.Code, createdInvite.Body.String())
	}
	declinePath := familySharingAPIPrefix + "/invitations/" + invitationEnvelope.Invitation.ID + "/decline"
	declinePayload := map[string]any{
		"contract_version":      agentcontext.FamilySharingContractVersion,
		"confirm_exact_decline": true,
	}
	unconfirmed := familySharingAPICall(t, clientB, http.MethodPost, declinePath, map[string]any{
		"contract_version":      agentcontext.FamilySharingContractVersion,
		"confirm_exact_decline": false,
	})
	if unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("POST /invitations/{id}/decline without confirmation = %d, want 400", unconfirmed.Code)
	}
	wrongAdult := familySharingAPICall(t, clientA, http.MethodPost, declinePath, declinePayload)
	if wrongAdult.Code != http.StatusNotFound || strings.Contains(wrongAdult.Body.String(), "SYNTHETIC_DECLINE_BODY") {
		t.Fatalf("POST /invitations/{id}/decline as sharer = %d body=%s, want content-free 404", wrongAdult.Code, wrongAdult.Body.String())
	}

	beforeDecline := familySharingGetOverview(t, clientB)
	declined := familySharingAPICall(t, clientB, http.MethodPost, declinePath, declinePayload)
	var declinedEnvelope familySharingInvitationResponse
	if declined.Code != http.StatusOK || json.Unmarshal(declined.Body.Bytes(), &declinedEnvelope) != nil ||
		declinedEnvelope.ContractVersion != agentcontext.FamilySharingContractVersion ||
		declinedEnvelope.Invitation.ID != invitationEnvelope.Invitation.ID ||
		declinedEnvelope.Invitation.State != agentcontext.FamilySharingInvitationStateDeclined || declinedEnvelope.Invitation.GrantID != "" ||
		strings.Contains(declined.Body.String(), "SYNTHETIC_DECLINE_BODY") {
		t.Fatalf("POST /invitations/{id}/decline as recipient = %d body=%s, want declined metadata-only receipt and no grant", declined.Code, declined.Body.String())
	}
	afterDecline := familySharingGetOverview(t, clientB)
	if len(afterDecline.IncomingInvites) != 1 || afterDecline.IncomingInvites[0].State != agentcontext.FamilySharingInvitationStateDeclined ||
		len(afterDecline.IncomingGrants) != 0 || afterDecline.Revision != beforeDecline.Revision+1 {
		t.Fatalf("GET /me after decline = %#v, want persisted declined invitation, no grant, and one revision", afterDecline)
	}
	replay := familySharingAPICall(t, clientB, http.MethodPost, declinePath, declinePayload)
	var replayEnvelope familySharingInvitationResponse
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayEnvelope) != nil ||
		replayEnvelope.Invitation.State != agentcontext.FamilySharingInvitationStateDeclined || replayEnvelope.Invitation.GrantID != "" {
		t.Fatalf("replayed POST /invitations/{id}/decline = %d body=%s, want same declined receipt", replay.Code, replay.Body.String())
	}
	if got := familySharingGetOverview(t, clientB).Revision; got != afterDecline.Revision {
		t.Fatalf("GET /me revision after idempotent decline replay = %d, want unchanged %d", got, afterDecline.Revision)
	}
	acceptAfterDecline := familySharingAPICall(t, clientB, http.MethodPost, familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
		"contract_version":    agentcontext.FamilySharingContractVersion,
		"confirm_exact_scope": true,
	})
	if acceptAfterDecline.Code != http.StatusConflict || strings.Contains(acceptAfterDecline.Body.String(), "SYNTHETIC_DECLINE_BODY") {
		t.Fatalf("POST /invitations/{id}/accept after decline = %d body=%s, want content-free 409 and no grant", acceptAfterDecline.Code, acceptAfterDecline.Body.String())
	}
	itemPath := familySharingAPIPrefix + "/compartments/" + itemEnvelope.Item.CompartmentID + "/items/" + itemEnvelope.Item.ID
	if read := familySharingAPICall(t, clientB, http.MethodGet, itemPath, nil); read.Code != http.StatusNotFound || strings.Contains(read.Body.String(), "SYNTHETIC_DECLINE_BODY") {
		t.Fatalf("GET declined item as recipient = %d body=%s, want content-free denial", read.Code, read.Body.String())
	}
}

func TestFamilySharingAPICancelIsSharerOnlyIdempotentAndBlocksAcceptance(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultB := familySharingGetOverview(t, clientB)
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_CANCEL_TITLE",
		"body":                   "SYNTHETIC_CANCEL_BODY",
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST /items for cancellation scenario = %d body=%s, want synthetic item created", created.Code, created.Body.String())
	}
	createdInvite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           adultB.AdultID,
		"item_id":                      itemEnvelope.Item.ID,
		"expected_item_version":        itemEnvelope.Item.Version,
		"expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Review one synthetic note",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if createdInvite.Code != http.StatusCreated || json.Unmarshal(createdInvite.Body.Bytes(), &invitationEnvelope) != nil {
		t.Fatalf("POST /invitations for cancellation scenario = %d body=%s, want pending invitation", createdInvite.Code, createdInvite.Body.String())
	}
	cancelPath := familySharingAPIPrefix + "/invitations/" + invitationEnvelope.Invitation.ID + "/cancel"
	cancelPayload := map[string]any{
		"contract_version":     agentcontext.FamilySharingContractVersion,
		"confirm_exact_cancel": true,
	}
	unconfirmed := familySharingAPICall(t, clientA, http.MethodPost, cancelPath, map[string]any{
		"contract_version":     agentcontext.FamilySharingContractVersion,
		"confirm_exact_cancel": false,
	})
	if unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("POST /invitations/{id}/cancel without confirmation = %d, want 400", unconfirmed.Code)
	}
	wrongAdult := familySharingAPICall(t, clientB, http.MethodPost, cancelPath, cancelPayload)
	if wrongAdult.Code != http.StatusNotFound || strings.Contains(wrongAdult.Body.String(), "SYNTHETIC_CANCEL_BODY") {
		t.Fatalf("POST /invitations/{id}/cancel as recipient = %d body=%s, want content-free 404", wrongAdult.Code, wrongAdult.Body.String())
	}
	beforeCancel := familySharingGetOverview(t, clientA)
	cancelled := familySharingAPICall(t, clientA, http.MethodPost, cancelPath, cancelPayload)
	var cancelledEnvelope familySharingInvitationResponse
	if cancelled.Code != http.StatusOK || json.Unmarshal(cancelled.Body.Bytes(), &cancelledEnvelope) != nil ||
		cancelledEnvelope.ContractVersion != agentcontext.FamilySharingContractVersion ||
		cancelledEnvelope.Invitation.ID != invitationEnvelope.Invitation.ID ||
		cancelledEnvelope.Invitation.State != agentcontext.FamilySharingInvitationStateCancelled || cancelledEnvelope.Invitation.GrantID != "" ||
		strings.Contains(cancelled.Body.String(), "SYNTHETIC_CANCEL_BODY") {
		t.Fatalf("POST /invitations/{id}/cancel as sharer = %d body=%s, want cancelled metadata-only receipt and no grant", cancelled.Code, cancelled.Body.String())
	}
	afterCancel := familySharingGetOverview(t, clientA)
	if len(afterCancel.OutgoingInvites) != 1 || afterCancel.OutgoingInvites[0].State != agentcontext.FamilySharingInvitationStateCancelled ||
		len(afterCancel.IncomingGrants) != 0 || afterCancel.Revision != beforeCancel.Revision+1 {
		t.Fatalf("GET /me after cancel = %#v, want cancelled invitation, no grant, and one revision", afterCancel)
	}
	replay := familySharingAPICall(t, clientA, http.MethodPost, cancelPath, cancelPayload)
	var replayEnvelope familySharingInvitationResponse
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayEnvelope) != nil ||
		replayEnvelope.Invitation.State != agentcontext.FamilySharingInvitationStateCancelled || replayEnvelope.Invitation.GrantID != "" {
		t.Fatalf("replayed POST /invitations/{id}/cancel = %d body=%s, want same cancelled receipt", replay.Code, replay.Body.String())
	}
	if got := familySharingGetOverview(t, clientA).Revision; got != afterCancel.Revision {
		t.Fatalf("GET /me revision after idempotent cancellation replay = %d, want unchanged %d", got, afterCancel.Revision)
	}
	acceptAfterCancel := familySharingAPICall(t, clientB, http.MethodPost, familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
		"contract_version":    agentcontext.FamilySharingContractVersion,
		"confirm_exact_scope": true,
	})
	if acceptAfterCancel.Code != http.StatusConflict || strings.Contains(acceptAfterCancel.Body.String(), "SYNTHETIC_CANCEL_BODY") {
		t.Fatalf("POST /invitations/{id}/accept after cancellation = %d body=%s, want content-free 409", acceptAfterCancel.Code, acceptAfterCancel.Body.String())
	}
	for _, client := range []familySharingTestClient{clientA, clientB} {
		overview := familySharingGetOverview(t, client)
		var invitations []agentcontext.FamilySharingInvitation
		if overview.AdultID == "adult-synth-a" {
			invitations = overview.OutgoingInvites
		} else {
			invitations = overview.IncomingInvites
		}
		if len(invitations) != 1 || invitations[0].State != agentcontext.FamilySharingInvitationStateCancelled || len(overview.IncomingGrants) != 0 || len(overview.OutgoingGrants) != 0 {
			t.Errorf("GET /me as %s after cancel = %#v, want cancelled invitation and no grant", overview.AdultID, overview)
		}
	}
}

func TestFamilySharingAPISurrenderIsRecipientOnlyAndBlocksFutureReads(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultB := familySharingGetOverview(t, clientB)
	if _, err := store.Overview("adult-synth-a"); err != nil {
		t.Fatalf("FamilySharingStore.Overview(adult-synth-a) error = %v, want nil", err)
	}
	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_SURRENDER_TITLE",
		"body":                   "SYNTHETIC_SURRENDER_PRIVATE_BODY",
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST /items for surrender scenario = %d body=%s, want synthetic item created", created.Code, created.Body.String())
	}
	createdInvite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           adultB.AdultID,
		"item_id":                      itemEnvelope.Item.ID,
		"expected_item_version":        itemEnvelope.Item.Version,
		"expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Review one synthetic note",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if createdInvite.Code != http.StatusCreated || json.Unmarshal(createdInvite.Body.Bytes(), &invitationEnvelope) != nil {
		t.Fatalf("POST /invitations for surrender scenario = %d body=%s, want pending invitation", createdInvite.Code, createdInvite.Body.String())
	}
	accepted := familySharingAPICall(t, clientB, http.MethodPost, familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
		"contract_version":    agentcontext.FamilySharingContractVersion,
		"confirm_exact_scope": true,
	})
	var grantEnvelope familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &grantEnvelope) != nil || grantEnvelope.Grant.State != "active" {
		t.Fatalf("POST /invitations/{id}/accept = %d body=%s, want active grant", accepted.Code, accepted.Body.String())
	}
	grantID := grantEnvelope.Grant.ID
	sharedPath := familySharingAPIPrefix + "/grants/" + grantID + "/items/" + itemEnvelope.Item.ID
	read := familySharingAPICall(t, clientB, http.MethodGet, sharedPath, nil)
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), "SYNTHETIC_SURRENDER_PRIVATE_BODY") {
		t.Fatalf("GET granted item before surrender = %d body=%s, want authorized synthetic read", read.Code, read.Body.String())
	}
	surrenderPath := familySharingAPIPrefix + "/grants/" + grantID + "/surrender"
	payload := map[string]any{"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_surrender": true}
	unconfirmed := familySharingAPICall(t, clientB, http.MethodPost, surrenderPath, map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_surrender": false,
	})
	if unconfirmed.Code != http.StatusBadRequest {
		t.Fatalf("POST /grants/{id}/surrender without confirmation = %d, want 400", unconfirmed.Code)
	}
	wrongAdult := familySharingAPICall(t, clientA, http.MethodPost, surrenderPath, payload)
	if wrongAdult.Code != http.StatusNotFound || strings.Contains(wrongAdult.Body.String(), "SYNTHETIC_SURRENDER_PRIVATE_BODY") {
		t.Fatalf("POST /grants/{id}/surrender as sharer = %d body=%s, want content-free 404", wrongAdult.Code, wrongAdult.Body.String())
	}
	surrendered := familySharingAPICall(t, clientB, http.MethodPost, surrenderPath, payload)
	var surrenderedEnvelope familySharingGrantResponse
	if surrendered.Code != http.StatusOK || json.Unmarshal(surrendered.Body.Bytes(), &surrenderedEnvelope) != nil ||
		surrenderedEnvelope.ContractVersion != agentcontext.FamilySharingContractVersion || surrenderedEnvelope.Grant.ID != grantID ||
		surrenderedEnvelope.Grant.State != agentcontext.FamilySharingGrantStateSurrendered || surrenderedEnvelope.Grant.SurrenderedAt == nil ||
		surrenderedEnvelope.Grant.RevokedAt != nil || strings.Contains(surrendered.Body.String(), "SYNTHETIC_SURRENDER_PRIVATE_BODY") {
		t.Fatalf("POST /grants/{id}/surrender as recipient = %d body=%s, want exact metadata-only surrender receipt", surrendered.Code, surrendered.Body.String())
	}
	readAfterSurrender := familySharingAPICall(t, clientB, http.MethodGet, sharedPath, nil)
	if readAfterSurrender.Code != http.StatusNotFound || strings.Contains(readAfterSurrender.Body.String(), "SYNTHETIC_SURRENDER_PRIVATE_BODY") {
		t.Fatalf("GET granted item after surrender = %d body=%s, want content-free denial", readAfterSurrender.Code, readAfterSurrender.Body.String())
	}
	revisionAfterSurrender := familySharingGetOverview(t, clientA).Revision
	replay := familySharingAPICall(t, clientB, http.MethodPost, surrenderPath, payload)
	var replayEnvelope familySharingGrantResponse
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayEnvelope) != nil ||
		replayEnvelope.Grant.State != agentcontext.FamilySharingGrantStateSurrendered || replayEnvelope.Grant.SurrenderedAt == nil {
		t.Fatalf("POST /grants/{id}/surrender replay = %d body=%s, want idempotent surrender receipt", replay.Code, replay.Body.String())
	}
	for _, client := range []familySharingTestClient{clientA, clientB} {
		overview := familySharingGetOverview(t, client)
		grants := overview.OutgoingGrants
		if overview.AdultID == "adult-synth-b" {
			grants = overview.IncomingGrants
		}
		if len(grants) != 1 || grants[0].ID != grantID || grants[0].State != agentcontext.FamilySharingGrantStateSurrendered || grants[0].SurrenderedAt == nil {
			t.Errorf("GET /me as %s after surrender = %#v, want exact surrendered grant status", overview.AdultID, overview)
		}
		if overview.Revision != revisionAfterSurrender {
			t.Errorf("GET /me as %s revision after surrender replay = %d, want unchanged %d", overview.AdultID, overview.Revision, revisionAfterSurrender)
		}
	}
}

func TestFamilySharingAPICopyDispositionIsRecipientOnlyIdempotentAndMetadataOnly(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultB := familySharingGetOverview(t, clientB)
	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_COPY_DISPOSITION_TITLE",
		"body":                   "SYNTHETIC_COPY_DISPOSITION_PRIVATE_BODY",
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST /items = %d body=%s; want a synthetic sharer item", created.Code, created.Body.String())
	}
	createdInvite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           adultB.AdultID,
		"item_id":                      itemEnvelope.Item.ID,
		"expected_item_version":        itemEnvelope.Item.Version,
		"expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Review one synthetic item",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if createdInvite.Code != http.StatusCreated || json.Unmarshal(createdInvite.Body.Bytes(), &invitationEnvelope) != nil {
		t.Fatalf("POST /invitations = %d body=%s; want exact synthetic invitation", createdInvite.Code, createdInvite.Body.String())
	}
	accepted := familySharingAPICall(t, clientB, http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
		})
	var grantEnvelope familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &grantEnvelope) != nil {
		t.Fatalf("POST /invitations/{id}/accept = %d body=%s; want exact active grant", accepted.Code, accepted.Body.String())
	}
	grant := grantEnvelope.Grant
	if _, err := store.SurrenderGrant(adultB.AdultID, grant.ID, true); err != nil {
		t.Fatalf("SurrenderGrant(recipient) error = %v", err)
	}
	path := familySharingAPIPrefix + "/grants/" + grant.ID + "/copy-disposition"
	payload := map[string]any{
		"contract_version":           agentcontext.FamilySharingCopyDispositionContractVersion,
		"compartment_id":             grant.CompartmentID,
		"item_id":                    grant.ItemID,
		"content_sha256":             invitationEnvelope.Invitation.ItemContentSHA256,
		"confirm_panel_copy_cleared": true,
	}
	wrongAdult := familySharingAPICall(t, clientA, http.MethodPost, path, payload)
	if wrongAdult.Code != http.StatusNotFound || strings.Contains(wrongAdult.Body.String(), "SYNTHETIC_COPY_DISPOSITION_PRIVATE_BODY") {
		t.Fatalf("POST /copy-disposition as sharer = %d body=%s; want content-free not-found", wrongAdult.Code, wrongAdult.Body.String())
	}
	wrongScopePayload := make(map[string]any, len(payload))
	for key, value := range payload {
		wrongScopePayload[key] = value
	}
	wrongScopePayload["compartment_id"] = "fcomp_00000000000000000000000000000000"
	wrongScope := familySharingAPICall(t, clientB, http.MethodPost, path, wrongScopePayload)
	if wrongScope.Code != http.StatusNotFound || strings.Contains(wrongScope.Body.String(), "SYNTHETIC_COPY_DISPOSITION_PRIVATE_BODY") {
		t.Fatalf("POST /copy-disposition with other compartment = %d body=%s; want content-free not-found", wrongScope.Code, wrongScope.Body.String())
	}
	wrongItemPayload := make(map[string]any, len(payload))
	for key, value := range payload {
		wrongItemPayload[key] = value
	}
	wrongItemPayload["item_id"] = "fitem_00000000000000000000000000000000"
	wrongItem := familySharingAPICall(t, clientB, http.MethodPost, path, wrongItemPayload)
	if wrongItem.Code != http.StatusNotFound || strings.Contains(wrongItem.Body.String(), "SYNTHETIC_COPY_DISPOSITION_PRIVATE_BODY") {
		t.Fatalf("POST /copy-disposition with another item = %d body=%s; want content-free not-found", wrongItem.Code, wrongItem.Body.String())
	}
	wrongDigestPayload := make(map[string]any, len(payload))
	for key, value := range payload {
		wrongDigestPayload[key] = value
	}
	wrongDigestPayload["content_sha256"] = strings.Repeat("f", 64)
	wrongDigest := familySharingAPICall(t, clientB, http.MethodPost, path, wrongDigestPayload)
	if wrongDigest.Code != http.StatusConflict || strings.Contains(wrongDigest.Body.String(), "SYNTHETIC_COPY_DISPOSITION_PRIVATE_BODY") {
		t.Fatalf("POST /copy-disposition with changed digest = %d body=%s; want content-free conflict", wrongDigest.Code, wrongDigest.Body.String())
	}
	acknowledged := familySharingAPICall(t, clientB, http.MethodPost, path, payload)
	var receiptEnvelope familyCopyDispositionResponse
	if acknowledged.Code != http.StatusCreated || json.Unmarshal(acknowledged.Body.Bytes(), &receiptEnvelope) != nil ||
		receiptEnvelope.ContractVersion != agentcontext.FamilySharingCopyDispositionContractVersion ||
		receiptEnvelope.Receipt.RecipientAdultID != adultB.AdultID || receiptEnvelope.Receipt.GrantID != grant.ID ||
		receiptEnvelope.Receipt.ItemID != itemEnvelope.Item.ID || receiptEnvelope.Receipt.ContentSHA256 != itemEnvelope.Item.ContentSHA256 ||
		receiptEnvelope.Receipt.GrantStateAtClear != agentcontext.FamilySharingGrantStateSurrendered ||
		receiptEnvelope.Receipt.SecureErasure != "not_claimed_or_verified" || receiptEnvelope.Receipt.RemoteDeletion != "not_claimed_or_verified" ||
		strings.Contains(acknowledged.Body.String(), "SYNTHETIC_COPY_DISPOSITION_TITLE") || strings.Contains(acknowledged.Body.String(), "SYNTHETIC_COPY_DISPOSITION_PRIVATE_BODY") {
		t.Fatalf("POST /copy-disposition = %d body=%s; want exact metadata-only recipient report", acknowledged.Code, acknowledged.Body.String())
	}
	revisionAfterReceipt := store.SnapshotState().Revision
	replay := familySharingAPICall(t, clientB, http.MethodPost, path, payload)
	var replayEnvelope familyCopyDispositionResponse
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayEnvelope) != nil ||
		replayEnvelope.Receipt.ID != receiptEnvelope.Receipt.ID || !replayEnvelope.Receipt.AcknowledgedAt.Equal(receiptEnvelope.Receipt.AcknowledgedAt) ||
		store.SnapshotState().Revision != revisionAfterReceipt {
		t.Fatalf("POST /copy-disposition replay = %d body=%s; want exact same receipt and no revision change", replay.Code, replay.Body.String())
	}
	ownerReadPath := familySharingAPIPrefix + "/compartments/" + itemEnvelope.Item.CompartmentID + "/items/" + itemEnvelope.Item.ID
	ownerRead := familySharingAPICall(t, clientA, http.MethodGet, ownerReadPath, nil)
	if ownerRead.Code != http.StatusOK || !strings.Contains(ownerRead.Body.String(), "SYNTHETIC_COPY_DISPOSITION_PRIVATE_BODY") {
		t.Fatalf("owner read after disposition = %d body=%s; want original sharer item unchanged", ownerRead.Code, ownerRead.Body.String())
	}
	recipientRead := familySharingAPICall(t, clientB, http.MethodGet,
		familySharingAPIPrefix+"/grants/"+grant.ID+"/items/"+grant.ItemID, nil)
	if recipientRead.Code != http.StatusNotFound || strings.Contains(recipientRead.Body.String(), "SYNTHETIC_COPY_DISPOSITION_PRIVATE_BODY") {
		t.Fatalf("recipient read after surrender and disposition = %d body=%s; want content-free denial", recipientRead.Code, recipientRead.Body.String())
	}
}

func TestFamilySharingAPIExpiryAndMissingIdentityProviderFailClosed(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	store := agentcontext.NewFamilySharingStoreWithClock(func() time.Time { return now })
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a", "test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultA := familySharingGetOverview(t, clientA)
	adultB := familySharingGetOverview(t, clientB)
	itemResponse := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "title": "SYNTHETIC_EXPIRY_TITLE",
		"body": "SYNTHETIC_EXPIRY_BODY", "confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if itemResponse.Code != http.StatusCreated || json.Unmarshal(itemResponse.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST expiry fixture item = %d body=%s; want 201", itemResponse.Code, itemResponse.Body.String())
	}
	invite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": adultB.AdultID,
		"item_id": itemEnvelope.Item.ID, "scope": agentcontext.FamilySharingScopePassportItemRead,
		"expected_item_version": itemEnvelope.Item.Version, "expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"purpose": "Short synthetic review", "expires_in_seconds": agentcontext.FamilySharingMinInviteSeconds, "confirm_exact_share": true,
	})
	var inviteEnvelope familySharingInvitationResponse
	if invite.Code != http.StatusCreated || json.Unmarshal(invite.Body.Bytes(), &inviteEnvelope) != nil {
		t.Fatalf("POST short invitation = %d body=%s; want 201", invite.Code, invite.Body.String())
	}
	accept := familySharingAPICall(t, clientB, http.MethodPost, familySharingAPIPrefix+"/invitations/"+inviteEnvelope.Invitation.ID+"/accept", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	})
	var grantEnvelope familySharingGrantResponse
	if accept.Code != http.StatusOK || json.Unmarshal(accept.Body.Bytes(), &grantEnvelope) != nil {
		t.Fatalf("POST accept short invitation = %d body=%s; want 200", accept.Code, accept.Body.String())
	}
	now = now.Add(time.Duration(agentcontext.FamilySharingMinInviteSeconds) * time.Second)
	itemPath := familySharingAPIPrefix + "/grants/" + grantEnvelope.Grant.ID + "/items/" + itemEnvelope.Item.ID
	expiredRead := familySharingAPICall(t, clientB, http.MethodGet, itemPath, nil)
	if expiredRead.Code != http.StatusNotFound || strings.Contains(expiredRead.Body.String(), "SYNTHETIC_EXPIRY_BODY") {
		t.Fatalf("GET item after grant expiry = %d body=%s; want content-free 404", expiredRead.Code, expiredRead.Body.String())
	}
	expiredInviteAccept := familySharingAPICall(t, clientB, http.MethodPost, familySharingAPIPrefix+"/invitations/"+inviteEnvelope.Invitation.ID+"/accept", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	})
	if expiredInviteAccept.Code != http.StatusGone {
		t.Fatalf("POST accept expired invitation = %d body=%s; want 410", expiredInviteAccept.Code, expiredInviteAccept.Body.String())
	}
	bOverview := familySharingGetOverview(t, clientB)
	if len(bOverview.IncomingGrants) != 1 || bOverview.IncomingGrants[0].State != "expired" || bOverview.DevicePairing != agentcontext.FamilySharingDevicePairingStatus {
		t.Errorf("GET /me after expiry = %#v; want expired grant and unqualified pairing status", bOverview)
	}

	defaultHandler := newTestHandler()
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+familySharingAPIPrefix+"/me", nil)
	defaultHandler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), adultA.AdultID) {
		t.Errorf("GET /me through default API without a verified multi-adult identity provider = %d body=%s; want content-free 503", response.Code, response.Body.String())
	}
}

func TestFamilySharingAPIRejectsInvitationWhenReviewedItemVersionChanged(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a", "test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultB := familySharingGetOverview(t, clientB)
	familySharingGetOverview(t, clientA)

	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion,
		"title":            "SYNTHETIC_REVIEWED_TITLE", "body": "SYNTHETIC_REVIEWED_BODY_V1", "confirm_synthetic_only": true,
	})
	var originalEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &originalEnvelope) != nil {
		t.Fatalf("POST /items = %d body=%s; want created synthetic item", created.Code, created.Body.String())
	}
	ownerPath := familySharingAPIPrefix + "/compartments/" + originalEnvelope.Item.CompartmentID + "/items/" + originalEnvelope.Item.ID
	ownerRead := familySharingAPICall(t, clientA, http.MethodGet, ownerPath, nil)
	var reviewedEnvelope familySharingItemResponse
	if ownerRead.Code != http.StatusOK || ownerRead.Header.Get("Cache-Control") != "no-store" || json.Unmarshal(ownerRead.Body.Bytes(), &reviewedEnvelope) != nil ||
		reviewedEnvelope.Access != "owner_compartment" || reviewedEnvelope.Item.Version != originalEnvelope.Item.Version ||
		reviewedEnvelope.Item.ContentSHA256 != originalEnvelope.Item.ContentSHA256 || reviewedEnvelope.Item.Body != "SYNTHETIC_REVIEWED_BODY_V1" {
		t.Fatalf("GET exact item before sharing = %d body=%s; want current owner review", ownerRead.Code, ownerRead.Body.String())
	}
	missingReviewBinding := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": adultB.AdultID,
		"item_id": originalEnvelope.Item.ID, "scope": agentcontext.FamilySharingScopePassportItemRead,
		"purpose": "Missing exact review binding", "expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	if missingReviewBinding.Code != http.StatusBadRequest || strings.Contains(missingReviewBinding.Body.String(), "SYNTHETIC_REVIEWED_BODY_V1") {
		t.Fatalf("POST /invitations without exact item version/digest = %d body=%s; want content-free 400", missingReviewBinding.Code, missingReviewBinding.Body.String())
	}
	registered := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "label": "Synthetic concurrent editor", "confirm_synthetic_only": true,
	})
	var deviceEnvelope familySharingDeviceResponse
	if registered.Code != http.StatusCreated || json.Unmarshal(registered.Body.Bytes(), &deviceEnvelope) != nil {
		t.Fatalf("POST /devices = %d body=%s; want synthetic editor", registered.Code, registered.Body.String())
	}
	updated := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceEnvelope.Device.ID+"/sync", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     "fsyncop_00000000000000000000000000000041",
		"item_id":          originalEnvelope.Item.ID, "base_version": originalEnvelope.Item.Version,
		"title": "SYNTHETIC_REVIEWED_TITLE_V2", "body": "SYNTHETIC_REVIEWED_BODY_V2", "confirm_synthetic_only": true,
	})
	var updatedEnvelope agentcontext.FamilyDeviceSyncResult
	if updated.Code != http.StatusOK || json.Unmarshal(updated.Body.Bytes(), &updatedEnvelope) != nil || updatedEnvelope.Item.Version != 2 {
		t.Fatalf("POST /devices/{id}/sync after owner review = %d body=%s; want item version 2", updated.Code, updated.Body.String())
	}

	staleInvite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": adultB.AdultID,
		"item_id": originalEnvelope.Item.ID, "expected_item_version": reviewedEnvelope.Item.Version,
		"expected_item_content_sha256": reviewedEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead, "purpose": "Review one synthetic item",
		"expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	if staleInvite.Code != http.StatusConflict || strings.Contains(staleInvite.Body.String(), "SYNTHETIC_REVIEWED_BODY_V2") {
		t.Fatalf("POST /invitations with a stale reviewed version = %d body=%s; want content-free 409", staleInvite.Code, staleInvite.Body.String())
	}
	if overview := familySharingGetOverview(t, clientB); len(overview.IncomingInvites) != 0 || len(overview.IncomingGrants) != 0 {
		t.Fatalf("recipient state after stale invitation request = %#v; want no invitation and no grant", overview)
	}

	currentInvite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": adultB.AdultID,
		"item_id": updatedEnvelope.Item.ID, "expected_item_version": updatedEnvelope.Item.Version,
		"expected_item_content_sha256": updatedEnvelope.Item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead, "purpose": "Review the current synthetic item",
		"expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	var currentInviteEnvelope familySharingInvitationResponse
	if currentInvite.Code != http.StatusCreated || json.Unmarshal(currentInvite.Body.Bytes(), &currentInviteEnvelope) != nil ||
		currentInviteEnvelope.Invitation.ItemVersion != updatedEnvelope.Item.Version ||
		currentInviteEnvelope.Invitation.ItemContentSHA256 != updatedEnvelope.Item.ContentSHA256 || currentInviteEnvelope.Invitation.ItemTitle != updatedEnvelope.Item.Title {
		t.Fatalf("POST /invitations with current reviewed version = %d body=%s; want exact current item binding", currentInvite.Code, currentInvite.Body.String())
	}
}

func TestFamilySharingAPIShowsExpiredPendingInvitationWithoutGrant(t *testing.T) {
	now := time.Date(2026, time.November, 4, 15, 0, 0, 0, time.UTC)
	store := agentcontext.NewFamilySharingStoreWithClock(func() time.Time { return now })
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a", "test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultB := familySharingGetOverview(t, clientB)
	familySharingGetOverview(t, clientA)

	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion,
		"title":            "SYNTHETIC_EXPIRING_INVITE", "body": "SYNTHETIC_EXPIRING_BODY", "confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST /items = %d body=%s; want created synthetic item", created.Code, created.Body.String())
	}
	createdInvite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": adultB.AdultID,
		"item_id": itemEnvelope.Item.ID, "scope": agentcontext.FamilySharingScopePassportItemRead,
		"expected_item_version": itemEnvelope.Item.Version, "expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"purpose": "Short synthetic review", "expires_in_seconds": agentcontext.FamilySharingMinInviteSeconds, "confirm_exact_share": true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if createdInvite.Code != http.StatusCreated || json.Unmarshal(createdInvite.Body.Bytes(), &invitationEnvelope) != nil {
		t.Fatalf("POST /invitations = %d body=%s; want expiring pending invitation", createdInvite.Code, createdInvite.Body.String())
	}
	now = now.Add(time.Duration(agentcontext.FamilySharingMinInviteSeconds) * time.Second)

	for _, client := range []familySharingTestClient{clientA, clientB} {
		overview := familySharingGetOverview(t, client)
		var invitations []agentcontext.FamilySharingInvitation
		if overview.AdultID == invitationEnvelope.Invitation.SharerAdultID {
			invitations = overview.OutgoingInvites
		} else {
			invitations = overview.IncomingInvites
		}
		if len(invitations) != 1 || invitations[0].ID != invitationEnvelope.Invitation.ID || invitations[0].State != "expired" ||
			len(overview.IncomingGrants) != 0 || len(overview.OutgoingGrants) != 0 || strings.Contains(mustJSON(t, overview), "SYNTHETIC_EXPIRING_BODY") {
			t.Fatalf("GET /me as %s after invite expiry = %#v; want visible expired invite, no grant, and no item body", overview.AdultID, overview)
		}
	}
	accept := familySharingAPICall(t, clientB, http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
		})
	if accept.Code != http.StatusGone || strings.Contains(accept.Body.String(), "SYNTHETIC_EXPIRING_BODY") {
		t.Fatalf("POST accept expired pending invite = %d body=%s; want content-free 410", accept.Code, accept.Body.String())
	}
	decline := familySharingAPICall(t, clientB, http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/decline", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_decline": true,
		})
	if decline.Code != http.StatusGone || strings.Contains(decline.Body.String(), "SYNTHETIC_EXPIRING_BODY") {
		t.Fatalf("POST decline expired pending invite = %d body=%s; want content-free 410", decline.Code, decline.Body.String())
	}
	if recipient := familySharingGetOverview(t, clientB); len(recipient.IncomingInvites) != 1 || recipient.IncomingInvites[0].State != "expired" || len(recipient.IncomingGrants) != 0 {
		t.Fatalf("GET /me after expired acceptance and decline attempts = %#v; want expired invitation and no grant", recipient)
	}
}

func TestFamilySharingAPIRejectsAcceptanceAfterInvitedItemChanges(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a", "test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	adultB := familySharingGetOverview(t, clientB)
	familySharingGetOverview(t, clientA)

	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion,
		"title":            "SYNTHETIC_INVITED_TITLE", "body": "SYNTHETIC_INVITED_BODY", "confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST /items = %d body=%s; want created synthetic item", created.Code, created.Body.String())
	}
	invite := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "recipient_adult_id": adultB.AdultID,
		"item_id": itemEnvelope.Item.ID, "scope": agentcontext.FamilySharingScopePassportItemRead,
		"expected_item_version": itemEnvelope.Item.Version, "expected_item_content_sha256": itemEnvelope.Item.ContentSHA256,
		"purpose": "Review the exact synthetic item", "expires_in_seconds": 3600, "confirm_exact_share": true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if invite.Code != http.StatusCreated || json.Unmarshal(invite.Body.Bytes(), &invitationEnvelope) != nil {
		t.Fatalf("POST /invitations = %d body=%s; want pending exact-item invitation", invite.Code, invite.Body.String())
	}
	registered := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"label":            "Synthetic invitation editor", "confirm_synthetic_only": true,
	})
	var deviceEnvelope familySharingDeviceResponse
	if registered.Code != http.StatusCreated || json.Unmarshal(registered.Body.Bytes(), &deviceEnvelope) != nil {
		t.Fatalf("POST /devices = %d body=%s; want synthetic editor", registered.Code, registered.Body.String())
	}
	updated := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceEnvelope.Device.ID+"/sync", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     "fsyncop_00000000000000000000000000000021",
		"item_id":          itemEnvelope.Item.ID, "base_version": 1,
		"title": "SYNTHETIC_REVISED_TITLE", "body": "SYNTHETIC_REVISED_BODY",
		"confirm_synthetic_only": true,
	})
	if updated.Code != http.StatusOK {
		t.Fatalf("POST /devices/{id}/sync changing invited item = %d body=%s; want successful synthetic edit", updated.Code, updated.Body.String())
	}

	acceptPath := familySharingAPIPrefix + "/invitations/" + invitationEnvelope.Invitation.ID + "/accept"
	accepted := familySharingAPICall(t, clientB, http.MethodPost, acceptPath, map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
	})
	if accepted.Code != http.StatusConflict || strings.Contains(accepted.Body.String(), "SYNTHETIC_REVISED_BODY") {
		t.Fatalf("POST accept changed-item invitation = %d body=%s; want content-free conflict", accepted.Code, accepted.Body.String())
	}
	recipientOverview := familySharingGetOverview(t, clientB)
	if len(recipientOverview.IncomingInvites) != 1 || recipientOverview.IncomingInvites[0].ID != invitationEnvelope.Invitation.ID ||
		recipientOverview.IncomingInvites[0].State != "stale" || len(recipientOverview.IncomingGrants) != 0 ||
		strings.Contains(mustJSON(t, recipientOverview), "SYNTHETIC_REVISED_BODY") {
		t.Fatalf("GET /me after changed-item acceptance = %#v; want stale invite, no grant, and no revised body", recipientOverview)
	}
	directRead := familySharingAPICall(t, clientB, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+itemEnvelope.Item.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	if directRead.Code != http.StatusNotFound || strings.Contains(directRead.Body.String(), "SYNTHETIC_REVISED_BODY") {
		t.Fatalf("GET changed cross-compartment item without a grant = %d body=%s; want content-free denial", directRead.Code, directRead.Body.String())
	}
}

func TestFamilyDeviceSyncAPIUsesAuthenticatedAdultScopedVersionedReplay(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	overviewA := familySharingGetOverview(t, clientA)
	overviewB := familySharingGetOverview(t, clientB)
	createItem := func(client familySharingTestClient, title, body string) agentcontext.FamilySharingItem {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion,
			"title":            title, "body": body, "confirm_synthetic_only": true,
		})
		var envelope familySharingItemResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil {
			t.Fatalf("POST synthetic item = %d body=%s; want 201 exact item", response.Code, response.Body.String())
		}
		return envelope.Item
	}
	itemA := createItem(clientA, "SYNTHETIC_SYNC_ITEM_A", "Synthetic initial content")
	itemB := createItem(clientB, "SYNTHETIC_SYNC_ITEM_B", "Private to adult B")
	register := func(client familySharingTestClient, label string) agentcontext.FamilySharingDevice {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
			"label":            label, "confirm_synthetic_only": true,
		})
		var envelope familySharingDeviceResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil ||
			envelope.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion || envelope.Device.AdultID != "adult-synth-a" {
			t.Fatalf("POST /devices as %s = %d body=%s; want synthetic device scoped to authenticated adult A", client.session, response.Code, response.Body.String())
		}
		return envelope.Device
	}
	deviceA1 := register(clientA, "Synthetic workstation A")
	deviceA2 := register(clientA, "Synthetic workstation B")
	if deviceA1.ID == deviceA2.ID || deviceA1.CompartmentID != overviewA.CompartmentID || deviceA2.CompartmentID != overviewA.CompartmentID {
		t.Fatalf("registered devices = %#v / %#v; want distinct IDs bound to adult A's compartment", deviceA1, deviceA2)
	}
	if overviewA.CompartmentID == overviewB.CompartmentID {
		t.Fatalf("adult A/B compartments = %q/%q; want separate synthetic compartments", overviewA.CompartmentID, overviewB.CompartmentID)
	}
	wrongAdult := familySharingAPICall(t, clientB, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA1.ID+"/sync", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     "fsyncop_00000000000000000000000000000011", "item_id": itemA.ID,
		"base_version": 1, "title": itemA.Title, "body": "Should not cross adult identity", "confirm_synthetic_only": true,
	})
	if wrongAdult.Code != http.StatusNotFound || strings.Contains(wrongAdult.Body.String(), "Should not cross adult identity") {
		t.Fatalf("POST /devices/{id}/sync using adult B session for adult A device = %d body=%s; want content-free 404", wrongAdult.Code, wrongAdult.Body.String())
	}
	crossCompartment := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA1.ID+"/sync", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
		"operation_id":     "fsyncop_00000000000000000000000000000012", "item_id": itemB.ID,
		"base_version": 1, "title": itemB.Title, "body": "Should not cross compartment", "confirm_synthetic_only": true,
	})
	if crossCompartment.Code != http.StatusNotFound || strings.Contains(crossCompartment.Body.String(), "Should not cross compartment") {
		t.Fatalf("POST /devices/{id}/sync with another adult's item = %d body=%s; want content-free 404", crossCompartment.Code, crossCompartment.Body.String())
	}
	initialPath := familySharingAPIPrefix + "/devices/" + deviceA1.ID + "/changes"
	initial := familySharingAPICall(t, clientA, http.MethodGet, initialPath, nil)
	var initialBatch agentcontext.FamilyDeviceSyncBatch
	if initial.Code != http.StatusOK || initial.Header.Get("Cache-Control") != "no-store" || json.Unmarshal(initial.Body.Bytes(), &initialBatch) != nil ||
		initialBatch.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion || initialBatch.Device.ID != deviceA1.ID || initialBatch.AfterCursor != 0 ||
		initialBatch.NextCursor != 1 || !validFamilySharingTestDigest(initialBatch.BatchSHA256) || len(initialBatch.Events) != 1 ||
		initialBatch.Events[0].EventID == "" || initialBatch.Events[0].Item.ID != itemA.ID {
		t.Fatalf("GET /devices/{id}/changes initial = %d body=%s; want only adult A's initial item event", initial.Code, initial.Body.String())
	}
	ack := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA1.ID+"/ack", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "after_cursor": initialBatch.AfterCursor,
		"next_cursor": initialBatch.NextCursor, "batch_sha256": initialBatch.BatchSHA256, "confirm_exact_batch": true,
	})
	var ackEnvelope agentcontext.FamilyDeviceSyncAckResult
	if ack.Code != http.StatusOK || json.Unmarshal(ack.Body.Bytes(), &ackEnvelope) != nil || ackEnvelope.Device.Cursor != initialBatch.NextCursor ||
		ackEnvelope.Receipt.AdultID != "adult-synth-a" || ackEnvelope.Receipt.DeviceID != deviceA1.ID ||
		ackEnvelope.Receipt.AfterCursor != initialBatch.AfterCursor || ackEnvelope.Receipt.NextCursor != initialBatch.NextCursor ||
		ackEnvelope.Receipt.BatchSHA256 != initialBatch.BatchSHA256 || ackEnvelope.Replayed {
		t.Fatalf("POST /devices/{id}/ack = %d body=%s; want exact reviewed-batch receipt", ack.Code, ack.Body.String())
	}
	ackReplay := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA1.ID+"/ack", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "after_cursor": initialBatch.AfterCursor,
		"next_cursor": initialBatch.NextCursor, "batch_sha256": initialBatch.BatchSHA256, "confirm_exact_batch": true,
	})
	var ackReplayEnvelope agentcontext.FamilyDeviceSyncAckResult
	if ackReplay.Code != http.StatusOK || json.Unmarshal(ackReplay.Body.Bytes(), &ackReplayEnvelope) != nil || !ackReplayEnvelope.Replayed ||
		ackReplayEnvelope.Receipt != ackEnvelope.Receipt || ackReplayEnvelope.Device.Cursor != initialBatch.NextCursor {
		t.Fatalf("POST /devices/{id}/ack exact replay = %d body=%s; want read-only same receipt", ackReplay.Code, ackReplay.Body.String())
	}
	operationID := "fsyncop_00000000000000000000000000000013"
	push := func(client familySharingTestClient, deviceID, opID string, baseVersion int, body string) familySharingAPIResponse {
		t.Helper()
		return familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceID+"/sync", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
			"operation_id":     opID, "item_id": itemA.ID, "base_version": baseVersion,
			"title": itemA.Title, "body": body, "confirm_synthetic_only": true,
		})
	}
	updated := push(clientA, deviceA1.ID, operationID, 1, "Synthetic version two")
	var updateResult agentcontext.FamilyDeviceSyncResult
	if updated.Code != http.StatusOK || json.Unmarshal(updated.Body.Bytes(), &updateResult) != nil || updateResult.Item.Version != 2 || updateResult.Replayed {
		t.Fatalf("POST /devices/{id}/sync first push = %d body=%s; want version 2 receipt", updated.Code, updated.Body.String())
	}
	replayed := push(clientA, deviceA1.ID, operationID, 1, "Synthetic version two")
	var replayResult agentcontext.FamilyDeviceSyncResult
	if replayed.Code != http.StatusOK || json.Unmarshal(replayed.Body.Bytes(), &replayResult) != nil || !replayResult.Replayed || replayResult.Cursor != updateResult.Cursor {
		t.Fatalf("POST /devices/{id}/sync replay = %d body=%s; want same idempotent cursor", replayed.Code, replayed.Body.String())
	}
	receiptPath := familySharingAPIPrefix + "/devices/" + deviceA1.ID + "/operations/" + operationID
	operationReceipt := familySharingAPICall(t, clientA, http.MethodGet, receiptPath, nil)
	var operationReceiptEnvelope familyDeviceSyncOperationReceiptResponse
	if operationReceipt.Code != http.StatusOK || operationReceipt.Header.Get("Cache-Control") != "no-store" ||
		json.Unmarshal(operationReceipt.Body.Bytes(), &operationReceiptEnvelope) != nil ||
		operationReceiptEnvelope.ContractVersion != agentcontext.FamilyDeviceSyncContractVersion ||
		operationReceiptEnvelope.Receipt.OperationID != operationID || operationReceiptEnvelope.Receipt.DeviceID != deviceA1.ID ||
		operationReceiptEnvelope.Receipt.ItemID != itemA.ID || operationReceiptEnvelope.Receipt.ItemVersion != 2 ||
		operationReceiptEnvelope.Receipt.Cursor != updateResult.Cursor || operationReceiptEnvelope.Receipt.ContentSHA256 != updateResult.Item.ContentSHA256 ||
		strings.Contains(operationReceipt.Body.String(), "Synthetic version two") {
		t.Fatalf("GET committed sync operation = %d body=%s; want no-store redacted exact receipt", operationReceipt.Code, operationReceipt.Body.String())
	}
	unknownOperationReceipt := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/devices/"+deviceA1.ID+"/operations/fsyncop_00000000000000000000000000000000", nil)
	otherAdultOperationReceipt := familySharingAPICall(t, clientB, http.MethodGet, receiptPath, nil)
	wrongDeviceOperationReceipt := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/devices/"+deviceA2.ID+"/operations/"+operationID, nil)
	if unknownOperationReceipt.Code != http.StatusNotFound || otherAdultOperationReceipt.Code != http.StatusNotFound || wrongDeviceOperationReceipt.Code != http.StatusNotFound ||
		unknownOperationReceipt.Body.String() != otherAdultOperationReceipt.Body.String() || unknownOperationReceipt.Body.String() != wrongDeviceOperationReceipt.Body.String() {
		t.Fatalf("sync operation read scoping = unknown %d %s; other adult %d %s; wrong device %d %s; want equal content-neutral 404s",
			unknownOperationReceipt.Code, unknownOperationReceipt.Body.String(), otherAdultOperationReceipt.Code, otherAdultOperationReceipt.Body.String(), wrongDeviceOperationReceipt.Code, wrongDeviceOperationReceipt.Body.String())
	}
	stale := push(clientA, deviceA2.ID, "fsyncop_00000000000000000000000000000014", 1, "Synthetic stale offline edit")
	if stale.Code != http.StatusConflict || strings.Contains(stale.Body.String(), "Synthetic version two") {
		t.Fatalf("POST /devices/{id}/sync stale offline edit = %d body=%s; want content-free 409", stale.Code, stale.Body.String())
	}
	revoked := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA2.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
	})
	if revoked.Code != http.StatusOK || !strings.Contains(revoked.Body.String(), `"state":"revoked"`) {
		t.Fatalf("POST /devices/{id}/revoke = %d body=%s; want revoked receipt", revoked.Code, revoked.Body.String())
	}
	deniedRevokeSync := push(clientA, deviceA2.ID, "fsyncop_00000000000000000000000000000015", 2, "Should not write after revoke")
	if deniedRevokeSync.Code != http.StatusGone || strings.Contains(deniedRevokeSync.Body.String(), "Should not write after revoke") {
		t.Fatalf("POST /devices/{revoked}/sync = %d body=%s; want content-free 410", deniedRevokeSync.Code, deniedRevokeSync.Body.String())
	}
	revokedA1 := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceA1.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
	})
	if revokedA1.Code != http.StatusOK {
		t.Fatalf("POST /devices/{id}/revoke for operation owner = %d body=%s; want explicit revocation", revokedA1.Code, revokedA1.Body.String())
	}
	receiptAfterRevoke := familySharingAPICall(t, clientA, http.MethodGet, receiptPath, nil)
	if receiptAfterRevoke.Code != http.StatusOK || !strings.Contains(receiptAfterRevoke.Body.String(), `"operation_id":"`+operationID+`"`) || strings.Contains(receiptAfterRevoke.Body.String(), "Synthetic version two") {
		t.Fatalf("GET committed sync receipt after device revoke = %d body=%s; want owner-readable redacted history without reactivating device", receiptAfterRevoke.Code, receiptAfterRevoke.Body.String())
	}
	deniedA1Sync := push(clientA, deviceA1.ID, "fsyncop_00000000000000000000000000000016", 2, "Should not write after requester revoke")
	if deniedA1Sync.Code != http.StatusGone || strings.Contains(deniedA1Sync.Body.String(), "Should not write after requester revoke") {
		t.Fatalf("POST /devices/{revoked operation owner}/sync = %d body=%s; want new writes denied", deniedA1Sync.Code, deniedA1Sync.Body.String())
	}
}

func TestFamilyDeviceSyncAPIAckRevalidatesReviewedBatchAndReplaysHistoricalNoOp(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	register := func(client familySharingTestClient, label string) agentcontext.FamilySharingDevice {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
			"label":            label, "confirm_synthetic_only": true,
		})
		var envelope familySharingDeviceResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil {
			t.Fatalf("POST /devices label=%q = %d body=%s; want synthetic device", label, response.Code, response.Body.String())
		}
		return envelope.Device
	}
	deviceA1 := register(clientA, "Synthetic batch ack device A1")
	deviceA2 := register(clientA, "Synthetic batch ack device A2")
	deviceB := register(clientB, "Synthetic batch ack device B")
	readBatch := func(client familySharingTestClient, deviceID string) agentcontext.FamilyDeviceSyncBatch {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodGet, familySharingAPIPrefix+"/devices/"+deviceID+"/changes", nil)
		var batch agentcontext.FamilyDeviceSyncBatch
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &batch) != nil {
			t.Fatalf("GET /devices/%s/changes = %d body=%s; want exact synthetic batch", deviceID, response.Code, response.Body.String())
		}
		return batch
	}
	ack := func(client familySharingTestClient, deviceID string, batch agentcontext.FamilyDeviceSyncBatch, digest string, after, next uint64) familySharingAPIResponse {
		t.Helper()
		return familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceID+"/ack", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion,
			"after_cursor":     after, "next_cursor": next, "batch_sha256": digest, "confirm_exact_batch": true,
		})
	}
	initialA1 := readBatch(clientA, deviceA1.ID)
	initialA2 := readBatch(clientA, deviceA2.ID)
	if initialA1.AfterCursor != 0 || initialA1.NextCursor != 0 || len(initialA1.Events) != 0 ||
		initialA2.AfterCursor != 0 || initialA2.NextCursor != 0 || len(initialA2.Events) != 0 {
		t.Fatalf("initial batches A1/A2 = %#v / %#v; want separate empty reviews", initialA1, initialA2)
	}
	noOpAck := ack(clientA, deviceA1.ID, initialA1, initialA1.BatchSHA256, initialA1.AfterCursor, initialA1.NextCursor)
	var noOpReceipt agentcontext.FamilyDeviceSyncAckResult
	if noOpAck.Code != http.StatusOK || json.Unmarshal(noOpAck.Body.Bytes(), &noOpReceipt) != nil || noOpReceipt.Replayed || !noOpReceipt.Receipt.NoOp {
		t.Fatalf("POST /devices/A1/ack empty = %d body=%s; want first no-op receipt", noOpAck.Code, noOpAck.Body.String())
	}
	create := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion,
		"title":            "SYNTHETIC_POST_PREVIEW_ITEM", "body": "Appended after the empty review", "confirm_synthetic_only": true,
	})
	if create.Code != http.StatusCreated {
		t.Fatalf("POST synthetic item after batch review = %d body=%s; want new event", create.Code, create.Body.String())
	}
	noOpReplay := ack(clientA, deviceA1.ID, initialA1, initialA1.BatchSHA256, initialA1.AfterCursor, initialA1.NextCursor)
	var noOpReplayReceipt agentcontext.FamilyDeviceSyncAckResult
	if noOpReplay.Code != http.StatusOK || json.Unmarshal(noOpReplay.Body.Bytes(), &noOpReplayReceipt) != nil ||
		!noOpReplayReceipt.Replayed || noOpReplayReceipt.Receipt != noOpReceipt.Receipt || noOpReplayReceipt.Device.Cursor != 0 {
		t.Fatalf("POST /devices/A1/ack historical no-op replay = %d body=%s; want same read-only receipt after later event", noOpReplay.Code, noOpReplay.Body.String())
	}
	stale := ack(clientA, deviceA2.ID, initialA2, initialA2.BatchSHA256, initialA2.AfterCursor, initialA2.NextCursor)
	if stale.Code != http.StatusConflict {
		t.Fatalf("POST /devices/A2/ack first stale empty review = %d body=%s; want 409 without cursor movement", stale.Code, stale.Body.String())
	}
	current := readBatch(clientA, deviceA2.ID)
	if current.AfterCursor != 0 || current.NextCursor != 1 || len(current.Events) != 1 || current.Events[0].AdultID != "adult-synth-a" {
		t.Fatalf("GET current A2 changes = %#v; want one still-pending adult A event", current)
	}
	wrongDigest := ack(clientA, deviceA2.ID, current, strings.Repeat("0", 64), current.AfterCursor, current.NextCursor)
	jumped := ack(clientA, deviceA2.ID, current, current.BatchSHA256, current.AfterCursor+1, current.NextCursor)
	crossAdult := ack(clientB, deviceA2.ID, current, current.BatchSHA256, current.AfterCursor, current.NextCursor)
	if wrongDigest.Code != http.StatusConflict || jumped.Code != http.StatusConflict || crossAdult.Code != http.StatusNotFound {
		t.Fatalf("invalid acknowledgements: wrong digest %d %s, cursor jump %d %s, cross adult %d %s; want 409/409/content-neutral 404",
			wrongDigest.Code, wrongDigest.Body.String(), jumped.Code, jumped.Body.String(), crossAdult.Code, crossAdult.Body.String())
	}
	valid := ack(clientA, deviceA2.ID, current, current.BatchSHA256, current.AfterCursor, current.NextCursor)
	var validReceipt agentcontext.FamilyDeviceSyncAckResult
	if valid.Code != http.StatusOK || json.Unmarshal(valid.Body.Bytes(), &validReceipt) != nil || validReceipt.Replayed ||
		validReceipt.Receipt.BatchSHA256 != current.BatchSHA256 || validReceipt.Device.Cursor != current.NextCursor {
		t.Fatalf("POST /devices/A2/ack exact current batch = %d body=%s; want exact bound receipt", valid.Code, valid.Body.String())
	}
	if deviceB.AdultID != "adult-synth-b" || deviceB.CompartmentID == current.Events[0].Item.CompartmentID ||
		current.Events[0].AdultID != "adult-synth-a" || strings.Contains(current.Events[0].Item.Body, "adult-synth-b") {
		t.Fatalf("fixture adult/device scoping = device B %+v and event=%#v; want distinct synthetic compartments and no cross-adult payload", deviceB, current.Events[0])
	}
}

func validFamilySharingTestDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

func TestFamilyDeviceApprovalAPIRehearsesExactTwoDeviceAction(t *testing.T) {
	now := time.Date(2026, time.November, 4, 20, 0, 0, 0, time.UTC)
	store := agentcontext.NewFamilySharingStoreWithClock(func() time.Time { return now })
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}

	createItem := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion,
		"title":            "SYNTHETIC_APPROVAL_BASE", "body": "Synthetic approval base", "confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if createItem.Code != http.StatusCreated || json.Unmarshal(createItem.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST /items for approval = %d body=%s; want synthetic item", createItem.Code, createItem.Body.String())
	}
	registerFor := func(client familySharingTestClient, label string) agentcontext.FamilySharingDevice {
		t.Helper()
		response := familySharingAPICall(t, client, http.MethodPost, familySharingAPIPrefix+"/devices", map[string]any{
			"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "label": label, "confirm_synthetic_only": true,
		})
		var envelope familySharingDeviceResponse
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &envelope) != nil {
			t.Fatalf("POST /devices label=%q = %d body=%s; want registered synthetic device", label, response.Code, response.Body.String())
		}
		return envelope.Device
	}
	requester := registerFor(clientA, "Synthetic approval requester")
	approver := registerFor(clientA, "Synthetic approval reviewer")
	otherAdultDevice := registerFor(clientB, "Synthetic other adult device")
	prepare := func(operationID, title, body string, baseVersion int) familySharingAPIResponse {
		t.Helper()
		return familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
			"contract_version":    agentcontext.FamilyDeviceApprovalContractVersion,
			"requester_device_id": requester.ID, "approver_device_id": approver.ID, "operation_id": operationID,
			"item_id": itemEnvelope.Item.ID, "base_version": baseVersion, "title": title, "body": body,
			"confirm_exact_action": true,
		})
	}
	operationID := "fsyncop_00000000000000000000000000000031"
	prepared := prepare(operationID, "SYNTHETIC_APPROVED_TITLE", "Synthetic approved replacement", 1)
	var approvalEnvelope familyDeviceApprovalResponse
	if prepared.Code != http.StatusCreated || prepared.Header.Get("Cache-Control") != "no-store" || json.Unmarshal(prepared.Body.Bytes(), &approvalEnvelope) != nil ||
		approvalEnvelope.ContractVersion != agentcontext.FamilyDeviceApprovalContractVersion || approvalEnvelope.Approval.State != "pending" ||
		approvalEnvelope.Approval.RequesterDeviceID != requester.ID || approvalEnvelope.Approval.ApproverDeviceID != approver.ID ||
		approvalEnvelope.Approval.ProposedBody != "Synthetic approved replacement" || approvalEnvelope.Approval.ExpiresAt.Sub(approvalEnvelope.Approval.CreatedAt) != agentcontext.FamilyDeviceApprovalLifetime {
		t.Fatalf("POST /device-approvals = %d body=%s; want exact pending two-minute challenge", prepared.Code, prepared.Body.String())
	}
	approval := approvalEnvelope.Approval
	operationLookupPath := familySharingAPIPrefix + "/device-approvals/operations/" + operationID
	operationLookup := familySharingAPICall(t, clientA, http.MethodGet, operationLookupPath, nil)
	var operationLookupEnvelope familyDeviceApprovalResponse
	if operationLookup.Code != http.StatusOK || operationLookup.Header.Get("Cache-Control") != "no-store" ||
		json.Unmarshal(operationLookup.Body.Bytes(), &operationLookupEnvelope) != nil || operationLookupEnvelope.Approval.ID != approval.ID ||
		operationLookupEnvelope.Approval.ActionSHA256 != approval.ActionSHA256 {
		t.Fatalf("GET approval by exact operation = %d body=%s; want current adult's exact prepared challenge with no-store", operationLookup.Code, operationLookup.Body.String())
	}
	otherAdultOperationLookup := familySharingAPICall(t, clientB, http.MethodGet, operationLookupPath, nil)
	unknownOperationLookup := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/device-approvals/operations/fsyncop_00000000000000000000000000000000", nil)
	if unknownOperationLookup.Code != http.StatusNotFound || strings.Contains(unknownOperationLookup.Body.String(), approval.ProposedBody) {
		t.Fatalf("GET unknown approval operation = %d body=%s; want content-neutral 404", unknownOperationLookup.Code, unknownOperationLookup.Body.String())
	}
	if otherAdultOperationLookup.Code != http.StatusNotFound || strings.Contains(otherAdultOperationLookup.Body.String(), approval.ProposedBody) ||
		otherAdultOperationLookup.Body.String() != unknownOperationLookup.Body.String() {
		t.Fatalf("GET approval by another adult's operation = %d body=%s; want content-neutral 404", otherAdultOperationLookup.Code, otherAdultOperationLookup.Body.String())
	}
	ownRead := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/device-approvals/"+approval.ID, nil)
	if ownRead.Code != http.StatusOK || !strings.Contains(ownRead.Body.String(), approval.ActionSHA256) || !strings.Contains(ownRead.Body.String(), approval.ProposedBody) {
		t.Fatalf("GET own approval = %d body=%s; want exact action readback for owner review", ownRead.Code, ownRead.Body.String())
	}
	crossAdultApprover := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id": requester.ID, "approver_device_id": otherAdultDevice.ID,
		"operation_id": "fsyncop_00000000000000000000000000000034", "item_id": itemEnvelope.Item.ID,
		"base_version": 1, "title": "SYNTHETIC_CROSS_ADULT", "body": "Must stay adult scoped", "confirm_exact_action": true,
	})
	if crossAdultApprover.Code != http.StatusNotFound || strings.Contains(crossAdultApprover.Body.String(), "Must stay adult scoped") {
		t.Fatalf("POST device approval with another adult's device = %d body=%s; want content-free denial", crossAdultApprover.Code, crossAdultApprover.Body.String())
	}
	preparedReplay := prepare(operationID, approval.ProposedTitle, approval.ProposedBody, approval.BaseVersion)
	var replayedApprovalEnvelope familyDeviceApprovalResponse
	if preparedReplay.Code != http.StatusCreated || json.Unmarshal(preparedReplay.Body.Bytes(), &replayedApprovalEnvelope) != nil || replayedApprovalEnvelope.Approval.ID != approval.ID {
		t.Fatalf("POST same approval operation after lost response = %d body=%s; want same idempotent challenge", preparedReplay.Code, preparedReplay.Body.String())
	}
	approvalPath := familySharingAPIPrefix + "/device-approvals/" + approval.ID
	wrongAdultRead := familySharingAPICall(t, clientB, http.MethodGet, approvalPath, nil)
	if wrongAdultRead.Code != http.StatusNotFound || strings.Contains(wrongAdultRead.Body.String(), approval.ProposedBody) {
		t.Fatalf("GET device approval as another adult = %d body=%s; want content-free denial", wrongAdultRead.Code, wrongAdultRead.Body.String())
	}
	reservedDirectSync := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+requester.ID+"/sync", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "operation_id": operationID,
		"item_id": itemEnvelope.Item.ID, "base_version": 1, "title": approval.ProposedTitle, "body": approval.ProposedBody,
		"confirm_synthetic_only": true,
	})
	if reservedDirectSync.Code != http.StatusConflict {
		t.Fatalf("POST /devices/{id}/sync using approval-reserved operation = %d body=%s; want 409", reservedDirectSync.Code, reservedDirectSync.Body.String())
	}
	wrongApprover := familySharingAPICall(t, clientA, http.MethodPost, approvalPath+"/approve", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "actor_device_id": requester.ID,
		"action_sha256": approval.ActionSHA256, "confirm_exact_action": true,
	})
	if wrongApprover.Code != http.StatusNotFound {
		t.Fatalf("POST approval by requester device = %d body=%s; want designated-approver denial", wrongApprover.Code, wrongApprover.Body.String())
	}
	wrongDigest := familySharingAPICall(t, clientA, http.MethodPost, approvalPath+"/approve", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "actor_device_id": approver.ID,
		"action_sha256": strings.Repeat("0", 64), "confirm_exact_action": true,
	})
	if wrongDigest.Code != http.StatusConflict {
		t.Fatalf("POST approval with changed action digest = %d body=%s; want exact-action conflict", wrongDigest.Code, wrongDigest.Body.String())
	}
	approved := familySharingAPICall(t, clientA, http.MethodPost, approvalPath+"/approve", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "actor_device_id": approver.ID,
		"action_sha256": approval.ActionSHA256, "confirm_exact_action": true,
	})
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"state":"approved"`) {
		t.Fatalf("POST approval by designated reviewer = %d body=%s; want approved exact action", approved.Code, approved.Body.String())
	}
	execute := func() familySharingAPIResponse {
		t.Helper()
		return familySharingAPICall(t, clientA, http.MethodPost, approvalPath+"/execute", map[string]any{
			"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "requester_device_id": requester.ID,
			"action_sha256": approval.ActionSHA256, "confirm_exact_action": true,
		})
	}
	executed := execute()
	var resultEnvelope familyDeviceApprovalExecutionResponse
	if executed.Code != http.StatusOK || json.Unmarshal(executed.Body.Bytes(), &resultEnvelope) != nil || resultEnvelope.Result.Item.Version != 2 ||
		resultEnvelope.Result.Item.Body != approval.ProposedBody || resultEnvelope.Result.Replayed {
		t.Fatalf("POST approval execute = %d body=%s; want one exact version-2 write", executed.Code, executed.Body.String())
	}
	replayed := execute()
	if replayed.Code != http.StatusOK || !strings.Contains(replayed.Body.String(), `"replayed":true`) || strings.Count(replayed.Body.String(), approval.ProposedBody) != 1 {
		t.Fatalf("POST approval execute replay = %d body=%s; want same result marked replayed", replayed.Code, replayed.Body.String())
	}
	consumedChallengeLookup := familySharingAPICall(t, clientA, http.MethodGet, operationLookupPath, nil)
	if consumedChallengeLookup.Code != http.StatusOK || !strings.Contains(consumedChallengeLookup.Body.String(), `"state":"consumed"`) || strings.Contains(consumedChallengeLookup.Body.String(), `"result":`) {
		t.Fatalf("GET consumed challenge by operation = %d body=%s; want challenge state without result payload before explicit recovery", consumedChallengeLookup.Code, consumedChallengeLookup.Body.String())
	}
	consumedByID := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/device-approvals/"+approval.ID, nil)
	if consumedByID.Code != http.StatusOK || strings.Contains(consumedByID.Body.String(), `"result":`) {
		t.Fatalf("GET consumed challenge by ID = %d body=%s; want no result payload before explicit recovery", consumedByID.Code, consumedByID.Body.String())
	}
	consumedPrepareReplay := prepare(operationID, approval.ProposedTitle, approval.ProposedBody, approval.BaseVersion)
	if consumedPrepareReplay.Code != http.StatusCreated || !strings.Contains(consumedPrepareReplay.Body.String(), `"state":"consumed"`) || strings.Contains(consumedPrepareReplay.Body.String(), `"result":`) {
		t.Fatalf("POST prepare replay for consumed operation = %d body=%s; want same challenge state without result payload", consumedPrepareReplay.Code, consumedPrepareReplay.Body.String())
	}

	cancelledResponse := prepare("fsyncop_00000000000000000000000000000032", "SYNTHETIC_CANCELLED_TITLE", "Synthetic cancelled replacement", 2)
	var cancelledEnvelope familyDeviceApprovalResponse
	if cancelledResponse.Code != http.StatusCreated || json.Unmarshal(cancelledResponse.Body.Bytes(), &cancelledEnvelope) != nil {
		t.Fatalf("POST second device approval = %d body=%s; want cancellable challenge", cancelledResponse.Code, cancelledResponse.Body.String())
	}
	cancelledPath := familySharingAPIPrefix + "/device-approvals/" + cancelledEnvelope.Approval.ID
	cancelled := familySharingAPICall(t, clientA, http.MethodPost, cancelledPath+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "actor_device_id": requester.ID,
		"action_sha256": cancelledEnvelope.Approval.ActionSHA256, "confirm_exact_action": true,
	})
	if cancelled.Code != http.StatusOK || !strings.Contains(cancelled.Body.String(), `"state":"revoked"`) {
		t.Fatalf("POST device approval revoke = %d body=%s; want revoked challenge", cancelled.Code, cancelled.Body.String())
	}
	deniedCancelledExecute := familySharingAPICall(t, clientA, http.MethodPost, cancelledPath+"/execute", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "requester_device_id": requester.ID,
		"action_sha256": cancelledEnvelope.Approval.ActionSHA256, "confirm_exact_action": true,
	})
	if deniedCancelledExecute.Code != http.StatusGone {
		t.Fatalf("POST execute revoked approval = %d body=%s; want 410", deniedCancelledExecute.Code, deniedCancelledExecute.Body.String())
	}
	deniedCancelledSyncBypass := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+requester.ID+"/sync", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "operation_id": cancelledEnvelope.Approval.OperationID,
		"item_id": itemEnvelope.Item.ID, "base_version": 2, "title": cancelledEnvelope.Approval.ProposedTitle,
		"body": cancelledEnvelope.Approval.ProposedBody, "confirm_synthetic_only": true,
	})
	if deniedCancelledSyncBypass.Code != http.StatusConflict {
		t.Fatalf("POST ordinary sync with revoked approval operation = %d body=%s; want 409, no bypass", deniedCancelledSyncBypass.Code, deniedCancelledSyncBypass.Body.String())
	}

	approvedCancelResponse := prepare("fsyncop_00000000000000000000000000000035", "SYNTHETIC_APPROVED_THEN_REVOKED", "Synthetic approved then revoked", 2)
	var approvedCancelEnvelope familyDeviceApprovalResponse
	if approvedCancelResponse.Code != http.StatusCreated || json.Unmarshal(approvedCancelResponse.Body.Bytes(), &approvedCancelEnvelope) != nil {
		t.Fatalf("POST approval for approve-then-revoke = %d body=%s; want challenge", approvedCancelResponse.Code, approvedCancelResponse.Body.String())
	}
	approvedCancelPath := familySharingAPIPrefix + "/device-approvals/" + approvedCancelEnvelope.Approval.ID
	approvedCancel := familySharingAPICall(t, clientA, http.MethodPost, approvedCancelPath+"/approve", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "actor_device_id": approver.ID,
		"action_sha256": approvedCancelEnvelope.Approval.ActionSHA256, "confirm_exact_action": true,
	})
	if approvedCancel.Code != http.StatusOK || !strings.Contains(approvedCancel.Body.String(), `"state":"approved"`) {
		t.Fatalf("POST approve before revoke = %d body=%s; want approved", approvedCancel.Code, approvedCancel.Body.String())
	}
	approvedThenRevoked := familySharingAPICall(t, clientA, http.MethodPost, approvedCancelPath+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "actor_device_id": requester.ID,
		"action_sha256": approvedCancelEnvelope.Approval.ActionSHA256, "confirm_exact_action": true,
	})
	if approvedThenRevoked.Code != http.StatusOK || !strings.Contains(approvedThenRevoked.Body.String(), `"state":"revoked"`) {
		t.Fatalf("POST revoke approved challenge = %d body=%s; want revoked terminal state", approvedThenRevoked.Code, approvedThenRevoked.Body.String())
	}
	deniedApprovedThenRevoked := familySharingAPICall(t, clientA, http.MethodPost, approvedCancelPath+"/execute", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "requester_device_id": requester.ID,
		"action_sha256": approvedCancelEnvelope.Approval.ActionSHA256, "confirm_exact_action": true,
	})
	if deniedApprovedThenRevoked.Code != http.StatusGone {
		t.Fatalf("POST execute after approved challenge revoke = %d body=%s; want 410", deniedApprovedThenRevoked.Code, deniedApprovedThenRevoked.Body.String())
	}

	deviceRevocationRequester := registerFor(clientA, "Synthetic requester for revoked-device denial")
	deviceRevocationApprover := registerFor(clientA, "Synthetic approver for revoked-device denial")
	deviceRevocationPrepared := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/device-approvals", map[string]any{
		"contract_version":    agentcontext.FamilyDeviceApprovalContractVersion,
		"requester_device_id": deviceRevocationRequester.ID, "approver_device_id": deviceRevocationApprover.ID,
		"operation_id": "fsyncop_00000000000000000000000000000036", "item_id": itemEnvelope.Item.ID,
		"base_version": 2, "title": "SYNTHETIC_REVOKED_DEVICE_DENIAL", "body": "Must stay unchanged after participant revoke",
		"confirm_exact_action": true,
	})
	var deviceRevocationChallenge familyDeviceApprovalResponse
	if deviceRevocationPrepared.Code != http.StatusCreated || json.Unmarshal(deviceRevocationPrepared.Body.Bytes(), &deviceRevocationChallenge) != nil ||
		deviceRevocationChallenge.Approval.State != "pending" {
		t.Fatalf("POST approval before participant revoke = %d body=%s; want pending challenge", deviceRevocationPrepared.Code, deviceRevocationPrepared.Body.String())
	}
	deviceRevocationPath := familySharingAPIPrefix + "/device-approvals/" + deviceRevocationChallenge.Approval.ID
	deviceRevocationApproved := familySharingAPICall(t, clientA, http.MethodPost, deviceRevocationPath+"/approve", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "actor_device_id": deviceRevocationApprover.ID,
		"action_sha256": deviceRevocationChallenge.Approval.ActionSHA256, "confirm_exact_action": true,
	})
	if deviceRevocationApproved.Code != http.StatusOK || !strings.Contains(deviceRevocationApproved.Body.String(), `"state":"approved"`) {
		t.Fatalf("POST approve before participant revoke = %d body=%s; want approved challenge", deviceRevocationApproved.Code, deviceRevocationApproved.Body.String())
	}
	revokedChallengeParticipant := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/devices/"+deviceRevocationApprover.ID+"/revoke", map[string]any{
		"contract_version": agentcontext.FamilyDeviceSyncContractVersion, "confirm_exact_device": true,
	})
	if revokedChallengeParticipant.Code != http.StatusOK || !strings.Contains(revokedChallengeParticipant.Body.String(), `"state":"revoked"`) {
		t.Fatalf("POST revoke challenge participant device = %d body=%s; want revoked device receipt", revokedChallengeParticipant.Code, revokedChallengeParticipant.Body.String())
	}
	revokedChallengeRead := familySharingAPICall(t, clientA, http.MethodGet, deviceRevocationPath, nil)
	var revokedChallengeReadEnvelope familyDeviceApprovalResponse
	if revokedChallengeRead.Code != http.StatusOK || json.Unmarshal(revokedChallengeRead.Body.Bytes(), &revokedChallengeReadEnvelope) != nil ||
		revokedChallengeReadEnvelope.Approval.State != "revoked" {
		t.Fatalf("GET challenge after participant revoke = %d body=%s; want terminal revoked state", revokedChallengeRead.Code, revokedChallengeRead.Body.String())
	}
	deniedRevokedParticipantExecute := familySharingAPICall(t, clientA, http.MethodPost, deviceRevocationPath+"/execute", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "requester_device_id": deviceRevocationRequester.ID,
		"action_sha256": deviceRevocationChallenge.Approval.ActionSHA256, "confirm_exact_action": true,
	})
	if deniedRevokedParticipantExecute.Code != http.StatusGone || strings.Contains(deniedRevokedParticipantExecute.Body.String(), "Must stay unchanged") {
		t.Fatalf("POST execute after participant device revoke = %d body=%s; want 410 with no proposed content", deniedRevokedParticipantExecute.Code, deniedRevokedParticipantExecute.Body.String())
	}
	currentFamilyOverview := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/me", nil)
	var currentFamily agentcontext.FamilySharingOverview
	if currentFamilyOverview.Code != http.StatusOK || json.Unmarshal(currentFamilyOverview.Body.Bytes(), &currentFamily) != nil {
		t.Fatalf("GET current family overview after participant revoke = %d body=%s; want current synthetic device states", currentFamilyOverview.Code, currentFamilyOverview.Body.String())
	}
	participantReadBack := false
	for _, device := range currentFamily.Devices {
		if device.ID == deviceRevocationApprover.ID && device.State == "revoked" {
			participantReadBack = true
		}
	}
	if !participantReadBack {
		t.Fatalf("GET /me after participant revoke omitted the revoked exact device record: %#v", currentFamily.Devices)
	}
	itemAfterRevokedExecute := familySharingAPICall(t, clientA, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+itemEnvelope.Item.CompartmentID+"/items/"+itemEnvelope.Item.ID, nil)
	var unchangedApprovalItem familySharingItemResponse
	if itemAfterRevokedExecute.Code != http.StatusOK || json.Unmarshal(itemAfterRevokedExecute.Body.Bytes(), &unchangedApprovalItem) != nil ||
		unchangedApprovalItem.Item.Version != 2 || unchangedApprovalItem.Item.Title != "SYNTHETIC_APPROVED_TITLE" {
		t.Fatalf("GET item after revoked participant execute = %d body=%s; want original version 2 and title", itemAfterRevokedExecute.Code, itemAfterRevokedExecute.Body.String())
	}

	expiringResponse := prepare("fsyncop_00000000000000000000000000000033", "SYNTHETIC_EXPIRED_TITLE", "Synthetic expired replacement", 2)
	var expiringEnvelope familyDeviceApprovalResponse
	if expiringResponse.Code != http.StatusCreated || json.Unmarshal(expiringResponse.Body.Bytes(), &expiringEnvelope) != nil {
		t.Fatalf("POST expiring device approval = %d body=%s; want challenge", expiringResponse.Code, expiringResponse.Body.String())
	}
	now = now.Add(agentcontext.FamilyDeviceApprovalLifetime)
	expiredRead := familySharingAPICall(t, clientA, http.MethodGet, familySharingAPIPrefix+"/device-approvals/"+expiringEnvelope.Approval.ID, nil)
	if expiredRead.Code != http.StatusOK || !strings.Contains(expiredRead.Body.String(), `"state":"expired"`) {
		t.Fatalf("GET expired device approval = %d body=%s; want derived expired state", expiredRead.Code, expiredRead.Body.String())
	}
	expiredApprove := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/device-approvals/"+expiringEnvelope.Approval.ID+"/approve", map[string]any{
		"contract_version": agentcontext.FamilyDeviceApprovalContractVersion, "actor_device_id": approver.ID,
		"action_sha256": expiringEnvelope.Approval.ActionSHA256, "confirm_exact_action": true,
	})
	if expiredApprove.Code != http.StatusGone {
		t.Fatalf("POST approve expired device action = %d body=%s; want 410", expiredApprove.Code, expiredApprove.Body.String())
	}
}

func TestFamilySharingAPIFailsClosedWithoutConfiguredPrivatePersonalStore(t *testing.T) {
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{"test-session-a": "adult-synth-a"}}
	mux := http.NewServeMux()
	registerFamilySharingRoutes(mux, &Handler{
		familySharing:         agentcontext.NewFamilySharingStore(),
		ownerActionAuthorizer: authenticator,
	})
	request := httptest.NewRequest(http.MethodGet, familySharingAPIPrefix+"/me", nil)
	request.Header.Set(familySyntheticSessionHeader, "test-session-a")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "family-sharing compartment store is unavailable") || strings.Contains(response.Body.String(), "compartment_id") {
		t.Fatalf("GET /me without configured privatepersonal store = %d body=%s; want explicit fail-closed result without memory fallback", response.Code, response.Body.String())
	}
}

type familySharingTestClient struct {
	http    *http.Client
	baseURL string
	session string
}

type familySharingResponseBody string

func (body familySharingResponseBody) String() string { return string(body) }
func (body familySharingResponseBody) Bytes() []byte  { return []byte(body) }

type familySharingAPIResponse struct {
	Code   int
	Header http.Header
	Body   familySharingResponseBody
}

func newFamilySharingTestServer(t *testing.T, store *agentcontext.FamilySharingStore, authenticator familySharingTestAuthenticator) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	repository := &familySharingMemoryRepository{store: store}
	personalStore := &familySharingTestPersonalStore{
		FamilySharingRepository: repository, FamilySharingPrincipalBindingRepository: repository,
	}
	registerFamilySharingRoutes(mux, &Handler{passportStore: personalStore, ownerActionAuthorizer: authenticator})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

type familySharingTestPersonalStore struct {
	privatepersonal.Store
	privatepersonal.FamilySharingRepository
	privatepersonal.FamilySharingPrincipalBindingRepository
}

type familySharingMemoryRepository struct {
	store *agentcontext.FamilySharingStore
}

func (r *familySharingMemoryRepository) Overview(ctx context.Context, adultID string) (agentcontext.FamilySharingOverview, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingOverview{}, err
	}
	overview, err := r.store.Overview(adultID)
	return overview, err
}

func (r *familySharingMemoryRepository) BindPassportOwnerToAdult(ctx context.Context, identity agentcontext.FamilySharingPrincipalIdentity) (agentcontext.FamilySharingPrincipalBinding, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingPrincipalBinding{}, err
	}
	return r.store.BindPassportOwnerToAdult(identity)
}

func (r *familySharingMemoryRepository) CreateItem(ctx context.Context, adultID, title, body string, confirmed bool) (agentcontext.FamilySharingItem, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingItem{}, err
	}
	return r.store.CreateItem(adultID, title, body, confirmed)
}

func (r *familySharingMemoryRepository) RegisterDevice(ctx context.Context, adultID, label string, confirmed bool) (agentcontext.FamilySharingDevice, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingDevice{}, err
	}
	return r.store.RegisterDevice(adultID, label, confirmed)
}

func (r *familySharingMemoryRepository) RevokeDevice(ctx context.Context, adultID, deviceID string, confirmed bool) (agentcontext.FamilySharingDevice, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingDevice{}, err
	}
	return r.store.RevokeDevice(adultID, deviceID, confirmed)
}

func (r *familySharingMemoryRepository) SyncDeviceItem(ctx context.Context, adultID, deviceID, operationID, itemID string, baseVersion int, title, body string, confirmed bool) (agentcontext.FamilyDeviceSyncResult, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceSyncResult{}, err
	}
	return r.store.SyncDeviceItem(adultID, deviceID, operationID, itemID, baseVersion, title, body, confirmed)
}

func (r *familySharingMemoryRepository) ReadDeviceSyncOperation(ctx context.Context, adultID, deviceID, operationID string) (agentcontext.FamilyDeviceSyncOperationReceipt, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceSyncOperationReceipt{}, err
	}
	return r.store.ReadDeviceSyncOperation(adultID, deviceID, operationID)
}

func (r *familySharingMemoryRepository) PrepareDeviceActionApproval(ctx context.Context, adultID string, request agentcontext.FamilyDeviceActionApprovalRequest, confirmed bool) (agentcontext.FamilyDeviceActionApproval, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceActionApproval{}, err
	}
	return r.store.PrepareDeviceActionApproval(adultID, request, confirmed)
}

func (r *familySharingMemoryRepository) ReadDeviceActionApproval(ctx context.Context, adultID, approvalID string) (agentcontext.FamilyDeviceActionApproval, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceActionApproval{}, err
	}
	return r.store.ReadDeviceActionApproval(adultID, approvalID)
}

func (r *familySharingMemoryRepository) ReadDeviceActionApprovalByOperation(ctx context.Context, adultID, operationID string) (agentcontext.FamilyDeviceActionApproval, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceActionApproval{}, err
	}
	return r.store.ReadDeviceActionApprovalByOperation(adultID, operationID)
}

func (r *familySharingMemoryRepository) ApproveDeviceAction(ctx context.Context, adultID, approvalID, approverDeviceID, actionSHA256 string, confirmed bool) (agentcontext.FamilyDeviceActionApproval, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceActionApproval{}, err
	}
	return r.store.ApproveDeviceAction(adultID, approvalID, approverDeviceID, actionSHA256, confirmed)
}

func (r *familySharingMemoryRepository) RevokeDeviceActionApproval(ctx context.Context, adultID, approvalID, actorDeviceID, actionSHA256 string, confirmed bool) (agentcontext.FamilyDeviceActionApproval, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceActionApproval{}, err
	}
	return r.store.RevokeDeviceActionApproval(adultID, approvalID, actorDeviceID, actionSHA256, confirmed)
}

func (r *familySharingMemoryRepository) ExecuteDeviceActionApproval(ctx context.Context, adultID, approvalID, requesterDeviceID, actionSHA256 string, confirmed bool) (agentcontext.FamilyDeviceSyncResult, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceSyncResult{}, err
	}
	return r.store.ExecuteDeviceActionApproval(adultID, approvalID, requesterDeviceID, actionSHA256, confirmed)
}

func (r *familySharingMemoryRepository) ReadDeviceChanges(ctx context.Context, adultID, deviceID string) (agentcontext.FamilyDeviceSyncBatch, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceSyncBatch{}, err
	}
	return r.store.ReadDeviceChanges(adultID, deviceID)
}

func (r *familySharingMemoryRepository) AcknowledgeDeviceChanges(ctx context.Context, adultID, deviceID string, afterCursor, nextCursor uint64, batchSHA256 string, confirmed bool) (agentcontext.FamilyDeviceSyncAckResult, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilyDeviceSyncAckResult{}, err
	}
	return r.store.AcknowledgeDeviceChanges(adultID, deviceID, afterCursor, nextCursor, batchSHA256, confirmed)
}

func (r *familySharingMemoryRepository) CreateInvitation(ctx context.Context, adultID, recipientID, itemID string, expectedItemVersion int, expectedItemDigest, purpose string, expiresInSeconds int, confirmed bool) (agentcontext.FamilySharingInvitation, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingInvitation{}, err
	}
	return r.store.CreateInvitation(adultID, recipientID, itemID, expectedItemVersion, expectedItemDigest, purpose, expiresInSeconds, confirmed)
}

func (r *familySharingMemoryRepository) AcceptInvitation(ctx context.Context, adultID, invitationID string, confirmed bool) (agentcontext.FamilySharingGrant, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingGrant{}, err
	}
	return r.store.AcceptInvitation(adultID, invitationID, confirmed)
}

func (r *familySharingMemoryRepository) DeclineInvitation(ctx context.Context, adultID, invitationID string, confirmed bool) (agentcontext.FamilySharingInvitation, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingInvitation{}, err
	}
	return r.store.DeclineInvitation(adultID, invitationID, confirmed)
}

func (r *familySharingMemoryRepository) CancelInvitation(ctx context.Context, adultID, invitationID string, confirmed bool) (agentcontext.FamilySharingInvitation, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingInvitation{}, err
	}
	return r.store.CancelInvitation(adultID, invitationID, confirmed)
}

func (r *familySharingMemoryRepository) RevokeGrant(ctx context.Context, adultID, grantID string, confirmed bool) (agentcontext.FamilySharingGrant, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingGrant{}, err
	}
	return r.store.RevokeGrant(adultID, grantID, confirmed)
}

func (r *familySharingMemoryRepository) SurrenderGrant(ctx context.Context, adultID, grantID string, confirmed bool) (agentcontext.FamilySharingGrant, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingGrant{}, err
	}
	return r.store.SurrenderGrant(adultID, grantID, confirmed)
}

func (r *familySharingMemoryRepository) AcknowledgeRecipientPanelCopyClear(
	ctx context.Context,
	adultID, grantID, compartmentID, itemID, contentSHA256 string,
	confirmed bool,
) (agentcontext.FamilySharingCopyDispositionReceipt, bool, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingCopyDispositionReceipt{}, false, err
	}
	return r.store.AcknowledgeRecipientPanelCopyClear(adultID, grantID, compartmentID, itemID, contentSHA256, confirmed)
}

func (r *familySharingMemoryRepository) ReadItem(ctx context.Context, adultID, compartmentID, itemID string) (agentcontext.FamilySharingItem, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingItem{}, err
	}
	return r.store.ReadItem(adultID, compartmentID, itemID)
}

func (r *familySharingMemoryRepository) ReadGrantedItem(ctx context.Context, adultID, grantID, itemID string) (agentcontext.FamilySharingItem, error) {
	if err := ctx.Err(); err != nil {
		return agentcontext.FamilySharingItem{}, err
	}
	return r.store.ReadGrantedItem(adultID, grantID, itemID)
}

type familySharingRepositoryProviderTestStore struct {
	privatepersonal.Store
	repository privatepersonal.FamilySharingRepository
	err        error
	calls      int
}

func (s *familySharingRepositoryProviderTestStore) FamilySharingRepository() (privatepersonal.FamilySharingRepository, error) {
	s.calls++
	return s.repository, s.err
}

func TestFamilySharingRepositoryUsesManagedStoreProvider(t *testing.T) {
	repository := &familySharingMemoryRepository{store: agentcontext.NewFamilySharingStore()}
	store := &familySharingRepositoryProviderTestStore{repository: repository}
	handler := &Handler{passportStore: store}

	got, err := handler.familySharingRepository()
	if err != nil || got != repository || store.calls != 1 {
		t.Fatalf("familySharingRepository() = (%T, %v), provider calls=%d; want provider repository, nil error, one call", got, err, store.calls)
	}
}

func TestFamilySharingRepositoryProviderErrorDoesNotFallBack(t *testing.T) {
	wantErr := errors.New("managed store provider is closed")
	store := &familySharingRepositoryProviderTestStore{err: wantErr}
	handler := &Handler{passportStore: store}

	got, err := handler.familySharingRepository()
	if got != nil || !errors.Is(err, wantErr) || store.calls != 1 {
		t.Fatalf("familySharingRepository() = (%T, %v), provider calls=%d; want exact provider failure, nil repository, one call", got, err, store.calls)
	}
}

func TestFamilySharingRepositoryProviderNilRepositoryFailsClosed(t *testing.T) {
	store := &familySharingRepositoryProviderTestStore{}
	handler := &Handler{passportStore: store}

	got, err := handler.familySharingRepository()
	if got != nil || !errors.Is(err, privatepersonal.ErrUnavailable) || store.calls != 1 {
		t.Fatalf("familySharingRepository() = (%T, %v), provider calls=%d; want ErrUnavailable, nil repository, one call", got, err, store.calls)
	}
}

func familySharingAPICall(t *testing.T, client familySharingTestClient, method, path string, payload any) familySharingAPIResponse {
	t.Helper()
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal(family sharing payload) error = %v, want nil", err)
		}
		body = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequest(method, client.baseURL+path, body)
	if err != nil {
		t.Fatalf("http.NewRequest(%s %s) error = %v, want nil", method, path, err)
	}
	request.Header.Set(familySyntheticSessionHeader, client.session)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.http.Do(request)
	if err != nil {
		t.Fatalf("HTTP %s %s as synthetic session %s error = %v, want response", method, path, client.session, err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read HTTP %s %s response error = %v, want nil", method, path, err)
	}
	return familySharingAPIResponse{Code: response.StatusCode, Header: response.Header, Body: familySharingResponseBody(responseBody)}
}

func familySharingGetOverview(t *testing.T, client familySharingTestClient) agentcontext.FamilySharingOverview {
	t.Helper()
	response := familySharingAPICall(t, client, http.MethodGet, familySharingAPIPrefix+"/me", nil)
	var overview agentcontext.FamilySharingOverview
	if response.Code != http.StatusOK {
		t.Fatalf("GET /me as synthetic session %s = %d; want 200", client.session, response.Code)
	}
	if err := json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&overview); err != nil {
		t.Fatalf("decode GET /me as synthetic session %s error = %v, want nil", client.session, err)
	}
	return overview
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(test value) error = %v, want nil", err)
	}
	return string(encoded)
}
