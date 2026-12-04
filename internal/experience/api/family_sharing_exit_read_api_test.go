package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestFamilySharingHouseholdExitDeniesRecipientReadAfterOverviewReload(t *testing.T) {
	now := time.Date(2026, time.November, 6, 18, 0, 0, 0, time.UTC)
	state := agentcontext.NewFamilySharingStoreWithClock(func() time.Time { return now })
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"exit-session-a": "adult-synth-a",
		"exit-session-b": "adult-synth-b",
	}}
	repository := &familySharingHouseholdExitMemoryRepository{
		familySharingMemoryRepository: &familySharingMemoryRepository{store: state},
	}
	personalStore := &familySharingHouseholdExitTestPersonalStore{
		FamilySharingRepository:                 repository,
		FamilySharingPrincipalBindingRepository: repository,
		FamilySharingHouseholdExitRepository:    repository,
	}
	mux := http.NewServeMux()
	registerFamilySharingRoutes(mux, &Handler{passportStore: personalStore, ownerActionAuthorizer: authenticator})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	sharer := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "exit-session-a"}
	recipient := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "exit-session-b"}

	const title = "SYNTHETIC_EXIT_SHARED_TITLE"
	const body = "Synthetic shared wording must be unavailable after the sharer's household exit."
	created := familySharingAPICall(t, sharer, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  title,
		"body":                   body,
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.Title != title || itemEnvelope.Item.Body != body {
		t.Fatalf("POST synthetic item = %d body=%s; want exact synthetic source item", created.Code, created.Body.String())
	}
	item := itemEnvelope.Item

	createdInvitation := familySharingAPICall(t, sharer, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           "adult-synth-b",
		"item_id":                      item.ID,
		"expected_item_version":        item.Version,
		"expected_item_content_sha256": item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Read one synthetic exact item before exit",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if createdInvitation.Code != http.StatusCreated || json.Unmarshal(createdInvitation.Body.Bytes(), &invitationEnvelope) != nil ||
		invitationEnvelope.Invitation.RecipientAdultID != "adult-synth-b" || invitationEnvelope.Invitation.ItemVersion != item.Version ||
		invitationEnvelope.Invitation.ItemContentSHA256 != item.ContentSHA256 {
		t.Fatalf("POST exact invitation = %d body=%s; want captured synthetic item scope", createdInvitation.Code, createdInvitation.Body.String())
	}
	invitation := invitationEnvelope.Invitation
	accepted := familySharingAPICall(t, recipient, http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitation.ID+"/accept", map[string]any{
			"contract_version":    agentcontext.FamilySharingContractVersion,
			"confirm_exact_scope": true,
		})
	var grantEnvelope familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &grantEnvelope) != nil || grantEnvelope.Grant.State != "active" {
		t.Fatalf("POST exact acceptance = %d body=%s; want active synthetic grant", accepted.Code, accepted.Body.String())
	}
	grant := grantEnvelope.Grant
	sharedPath := familySharingAPIPrefix + "/grants/" + grant.ID + "/items/" + item.ID
	initialRead := familySharingAPICall(t, recipient, http.MethodGet, sharedPath, nil)
	var initialReadEnvelope familySharingItemResponse
	if initialRead.Code != http.StatusOK || json.Unmarshal(initialRead.Body.Bytes(), &initialReadEnvelope) != nil ||
		initialReadEnvelope.Access != agentcontext.FamilySharingScopePassportItemRead || initialReadEnvelope.Item.Body != body {
		t.Fatalf("GET granted item before exit = %d body=%s; want the exact grant-bound synthetic item", initialRead.Code, initialRead.Body.String())
	}

	impactResponse := familySharingAPICall(t, sharer, http.MethodGet, familySharingAPIPrefix+"/household-exit/impact", nil)
	var impactEnvelope familySharingHouseholdExitImpactResponse
	if impactResponse.Code != http.StatusOK || json.Unmarshal(impactResponse.Body.Bytes(), &impactEnvelope) != nil ||
		impactEnvelope.Impact.AdultID != "adult-synth-a" || impactEnvelope.Impact.ActiveGrants != 1 {
		t.Fatalf("GET exact exit impact = %d body=%s; want sharer and one active grant", impactResponse.Code, impactResponse.Body.String())
	}
	exitResponse := familySharingAPICall(t, sharer, http.MethodPost, familySharingAPIPrefix+"/household-exit", map[string]any{
		"contract_version":   agentcontext.FamilySharingHouseholdExitContractVersion,
		"reviewed_revision":  impactEnvelope.Impact.Revision,
		"confirm_exact_exit": true,
	})
	var exitEnvelope familySharingHouseholdExitReceiptResponse
	if exitResponse.Code != http.StatusOK || json.Unmarshal(exitResponse.Body.Bytes(), &exitEnvelope) != nil ||
		exitEnvelope.Receipt == nil || exitEnvelope.Receipt.AdultID != "adult-synth-a" ||
		exitEnvelope.Receipt.DeletionStatus != agentcontext.FamilySharingHouseholdExitDeletionNotPerformed ||
		exitEnvelope.Receipt.SecureErasureStatus != agentcontext.FamilySharingHouseholdExitSecureErasureNotClaimed {
		t.Fatalf("POST exact household exit = %d body=%s; want synthetic exit receipt without deletion claims", exitResponse.Code, exitResponse.Body.String())
	}
	revisionAfterExit := state.SnapshotState().Revision

	// A new recipient view recovers only the current permission overview.
	reloaded := familySharingGetOverview(t, recipient)
	if reloaded.AdultID != "adult-synth-b" || reloaded.CompartmentID == item.CompartmentID || len(reloaded.IncomingGrants) != 1 ||
		reloaded.IncomingGrants[0].ID != grant.ID || reloaded.IncomingGrants[0].State != "revoked" {
		t.Fatalf("recipient overview after exit = %#v; want its separate compartment and exact revoked grant", reloaded)
	}
	deniedRead := familySharingAPICall(t, recipient, http.MethodGet, sharedPath, nil)
	if deniedRead.Code != http.StatusNotFound || deniedRead.Header.Get("Cache-Control") != "no-store" ||
		strings.Contains(deniedRead.Body.String(), title) || strings.Contains(deniedRead.Body.String(), body) {
		t.Fatalf("GET granted item after exit = %d headers=%v body=%s; want no-store content-free denial", deniedRead.Code, deniedRead.Header, deniedRead.Body.String())
	}
	directRead := familySharingAPICall(t, recipient, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+item.CompartmentID+"/items/"+item.ID, nil)
	if directRead.Code != http.StatusNotFound || strings.Contains(directRead.Body.String(), body) {
		t.Fatalf("GET source compartment as recipient after exit = %d body=%s; want content-free compartment denial", directRead.Code, directRead.Body.String())
	}
	if got := state.SnapshotState().Revision; got != revisionAfterExit {
		t.Fatalf("read-only recipient recovery changed store revision from %d to %d", revisionAfterExit, got)
	}

	ownerRead := familySharingAPICall(t, sharer, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+item.CompartmentID+"/items/"+item.ID, nil)
	var ownerReadEnvelope familySharingItemResponse
	if ownerRead.Code != http.StatusOK || json.Unmarshal(ownerRead.Body.Bytes(), &ownerReadEnvelope) != nil ||
		ownerReadEnvelope.Item.ID != item.ID || ownerReadEnvelope.Item.Body != body {
		t.Fatalf("GET owner's private item after exit = %d body=%s; want retained owner access", ownerRead.Code, ownerRead.Body.String())
	}
}
