package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestFamilySharingCopyDispositionV2AfterExitIsExactAndReplayReadable(t *testing.T) {
	store := agentcontext.NewFamilySharingStore()
	authenticator := familySharingTestAuthenticator{principalBySession: map[string]string{
		"test-session-a": "adult-synth-a",
		"test-session-b": "adult-synth-b",
	}}
	server := newFamilySharingTestServer(t, store, authenticator)
	clientA := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-a"}
	clientB := familySharingTestClient{http: server.Client(), baseURL: server.URL, session: "test-session-b"}
	owner := familySharingGetOverview(t, clientA)
	recipient := familySharingGetOverview(t, clientB)

	created := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_EXIT_COPY_TITLE",
		"body":                   "Synthetic source retained by the owner; never placed in the acknowledgement.",
		"confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil {
		t.Fatalf("POST owner item = %d body=%s; want synthetic source item", created.Code, created.Body.String())
	}
	item := itemEnvelope.Item
	invitationResponse := familySharingAPICall(t, clientA, http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           recipient.AdultID,
		"item_id":                      item.ID,
		"expected_item_version":        item.Version,
		"expected_item_content_sha256": item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Clear one synthetic recipient panel copy after exit",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if invitationResponse.Code != http.StatusCreated || json.Unmarshal(invitationResponse.Body.Bytes(), &invitationEnvelope) != nil {
		t.Fatalf("POST exact invitation = %d body=%s", invitationResponse.Code, invitationResponse.Body.String())
	}
	accepted := familySharingAPICall(t, clientB, http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
		})
	var grantEnvelope familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &grantEnvelope) != nil {
		t.Fatalf("POST accept invitation = %d body=%s", accepted.Code, accepted.Body.String())
	}
	grant := grantEnvelope.Grant

	// A private recipient item is not the shared copy and must survive their exit.
	recipientPrivate := familySharingAPICall(t, clientB, http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version":       agentcontext.FamilySharingContractVersion,
		"title":                  "SYNTHETIC_RECIPIENT_PRIVATE_TITLE",
		"body":                   "Private recipient item retained by its owner.",
		"confirm_synthetic_only": true,
	})
	var recipientPrivateEnvelope familySharingItemResponse
	if recipientPrivate.Code != http.StatusCreated || json.Unmarshal(recipientPrivate.Body.Bytes(), &recipientPrivateEnvelope) != nil ||
		recipientPrivateEnvelope.Item.CompartmentID != recipient.CompartmentID {
		t.Fatalf("POST recipient private item = %d body=%s; want its separate compartment", recipientPrivate.Code, recipientPrivate.Body.String())
	}

	impactResponse := familySharingAPICall(t, clientB, http.MethodGet, familySharingAPIPrefix+"/household-exit/impact", nil)
	var impactEnvelope familySharingHouseholdExitImpactResponse
	if impactResponse.Code != http.StatusOK || json.Unmarshal(impactResponse.Body.Bytes(), &impactEnvelope) != nil ||
		impactEnvelope.Impact.CompartmentID != recipient.CompartmentID {
		t.Fatalf("GET recipient exit impact = %d body=%s", impactResponse.Code, impactResponse.Body.String())
	}
	exitResponse := familySharingAPICall(t, clientB, http.MethodPost, familySharingAPIPrefix+"/household-exit", map[string]any{
		"contract_version":   agentcontext.FamilySharingHouseholdExitContractVersion,
		"reviewed_revision":  impactEnvelope.Impact.Revision,
		"confirm_exact_exit": true,
	})
	var exitEnvelope familySharingHouseholdExitReceiptResponse
	if exitResponse.Code != http.StatusOK || json.Unmarshal(exitResponse.Body.Bytes(), &exitEnvelope) != nil || exitEnvelope.Receipt == nil ||
		exitEnvelope.Receipt.CompartmentID != recipient.CompartmentID || exitEnvelope.Receipt.State != agentcontext.FamilySharingHouseholdExitStateExited {
		t.Fatalf("POST recipient household exit = %d body=%s", exitResponse.Code, exitResponse.Body.String())
	}
	recipient = familySharingGetOverview(t, clientB)
	if recipient.CompartmentID != exitEnvelope.Receipt.CompartmentID || recipient.Revision != exitEnvelope.Receipt.Revision ||
		len(recipient.IncomingGrants) != 1 || recipient.IncomingGrants[0].ID != grant.ID || recipient.IncomingGrants[0].State != "revoked" {
		t.Fatalf("recipient overview after exit = %+v; want exact exited compartment and revoked grant", recipient)
	}

	path := familySharingAPIPrefix + "/grants/" + grant.ID + "/copy-disposition"
	operationID := "fcopyop_" + strings.Repeat("a", 32)
	payload := map[string]any{
		"contract_version":           agentcontext.FamilySharingCopyDispositionContractVersionV2,
		"compartment_id":             item.CompartmentID,
		"recipient_compartment_id":   recipient.CompartmentID,
		"item_id":                    item.ID,
		"item_version":               invitationEnvelope.Invitation.ItemVersion,
		"content_sha256":             invitationEnvelope.Invitation.ItemContentSHA256,
		"reviewed_revision":          recipient.Revision,
		"operation_id":               operationID,
		"confirm_panel_copy_cleared": true,
	}
	wrongAdult := familySharingAPICall(t, clientA, http.MethodPost, path, payload)
	if wrongAdult.Code != http.StatusNotFound || strings.Contains(wrongAdult.Body.String(), item.Title) {
		t.Fatalf("POST v2 disposition as sharer = %d body=%s; want content-free denial", wrongAdult.Code, wrongAdult.Body.String())
	}
	badCompartment := cloneJSONMap(payload)
	badCompartment["recipient_compartment_id"] = owner.CompartmentID
	if response := familySharingAPICall(t, clientB, http.MethodPost, path, badCompartment); response.Code != http.StatusNotFound {
		t.Fatalf("POST v2 disposition with sharer compartment as recipient = %d body=%s; want content-free denial", response.Code, response.Body.String())
	}
	badVersion := cloneJSONMap(payload)
	badVersion["item_version"] = item.Version + 1
	if response := familySharingAPICall(t, clientB, http.MethodPost, path, badVersion); response.Code != http.StatusConflict {
		t.Fatalf("POST v2 disposition with changed item version = %d body=%s; want stale conflict", response.Code, response.Body.String())
	}
	badRevision := cloneJSONMap(payload)
	badRevision["reviewed_revision"] = recipient.Revision - 1
	if response := familySharingAPICall(t, clientB, http.MethodPost, path, badRevision); response.Code != http.StatusConflict {
		t.Fatalf("POST v2 disposition with stale revision = %d body=%s; want stale conflict", response.Code, response.Body.String())
	}
	badOperationID := cloneJSONMap(payload)
	badOperationID["operation_id"] = "not-an-operation-id"
	if response := familySharingAPICall(t, clientB, http.MethodPost, path, badOperationID); response.Code != http.StatusBadRequest {
		t.Fatalf("POST v2 disposition with malformed operation ID = %d body=%s; want 400", response.Code, response.Body.String())
	}

	acknowledged := familySharingAPICall(t, clientB, http.MethodPost, path, payload)
	var receiptEnvelope familyCopyDispositionResponse
	if acknowledged.Code != http.StatusCreated || json.Unmarshal(acknowledged.Body.Bytes(), &receiptEnvelope) != nil ||
		receiptEnvelope.ContractVersion != agentcontext.FamilySharingCopyDispositionContractVersionV2 ||
		receiptEnvelope.Receipt.RecipientAdultID != recipient.AdultID || receiptEnvelope.Receipt.RecipientCompartmentID != recipient.CompartmentID ||
		receiptEnvelope.Receipt.CompartmentID != item.CompartmentID || receiptEnvelope.Receipt.ItemID != item.ID ||
		receiptEnvelope.Receipt.ItemVersion != item.Version || receiptEnvelope.Receipt.ContentSHA256 != item.ContentSHA256 ||
		receiptEnvelope.Receipt.ReviewedRevision != recipient.Revision || receiptEnvelope.Receipt.OperationID != operationID ||
		receiptEnvelope.Receipt.SecureErasure != "not_claimed_or_verified" || receiptEnvelope.Receipt.RemoteDeletion != "not_claimed_or_verified" ||
		strings.Contains(acknowledged.Body.String(), item.Title) || strings.Contains(acknowledged.Body.String(), "Synthetic source retained") {
		t.Fatalf("POST v2 copy disposition = %d body=%s; want exact metadata-only recipient report", acknowledged.Code, acknowledged.Body.String())
	}
	revisionAfterReceipt := store.SnapshotState().Revision
	readPath := path + "/operations/" + operationID
	readback := familySharingAPICall(t, clientB, http.MethodGet, readPath, nil)
	var readbackEnvelope familyCopyDispositionResponse
	if readback.Code != http.StatusOK || json.Unmarshal(readback.Body.Bytes(), &readbackEnvelope) != nil ||
		readbackEnvelope.Receipt.ID != receiptEnvelope.Receipt.ID || readbackEnvelope.Receipt.OperationID != operationID ||
		readbackEnvelope.Receipt.RecipientCompartmentID != recipient.CompartmentID || store.SnapshotState().Revision != revisionAfterReceipt {
		t.Fatalf("GET v2 operation readback = %d body=%s; want same exact redacted receipt without mutation", readback.Code, readback.Body.String())
	}
	wrongAdultRead := familySharingAPICall(t, clientA, http.MethodGet, readPath, nil)
	wrongGrantRead := familySharingAPICall(t, clientB, http.MethodGet,
		familySharingAPIPrefix+"/grants/fgrant_"+strings.Repeat("9", 32)+"/copy-disposition/operations/"+operationID, nil)
	if wrongAdultRead.Code != http.StatusNotFound || wrongGrantRead.Code != http.StatusNotFound {
		t.Fatalf("cross-adult/grant receipt read = %d / %d; want content-free 404s", wrongAdultRead.Code, wrongGrantRead.Code)
	}
	replay := familySharingAPICall(t, clientB, http.MethodPost, path, payload)
	var replayEnvelope familyCopyDispositionResponse
	if replay.Code != http.StatusOK || json.Unmarshal(replay.Body.Bytes(), &replayEnvelope) != nil ||
		replayEnvelope.Receipt.ID != receiptEnvelope.Receipt.ID || store.SnapshotState().Revision != revisionAfterReceipt {
		t.Fatalf("same-operation replay = %d body=%s; want same receipt/no mutation", replay.Code, replay.Body.String())
	}
	changedOperation := cloneJSONMap(payload)
	changedOperation["operation_id"] = "fcopyop_" + strings.Repeat("b", 32)
	if response := familySharingAPICall(t, clientB, http.MethodPost, path, changedOperation); response.Code != http.StatusConflict {
		t.Fatalf("same grant with new operation ID = %d body=%s; want conflict", response.Code, response.Body.String())
	}

	ownerRead := familySharingAPICall(t, clientA, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+item.CompartmentID+"/items/"+item.ID, nil)
	if ownerRead.Code != http.StatusOK || !strings.Contains(ownerRead.Body.String(), "Synthetic source retained") {
		t.Fatalf("GET owner source after recipient ack = %d body=%s; want original owner item retained", ownerRead.Code, ownerRead.Body.String())
	}
	deniedRead := familySharingAPICall(t, clientB, http.MethodGet,
		familySharingAPIPrefix+"/grants/"+grant.ID+"/items/"+grant.ItemID, nil)
	if deniedRead.Code != http.StatusNotFound || strings.Contains(deniedRead.Body.String(), "Synthetic source retained") {
		t.Fatalf("GET recipient source after exit = %d body=%s; want denied without content", deniedRead.Code, deniedRead.Body.String())
	}
	privateRead := familySharingAPICall(t, clientB, http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+recipientPrivateEnvelope.Item.CompartmentID+"/items/"+recipientPrivateEnvelope.Item.ID, nil)
	if privateRead.Code != http.StatusOK || !strings.Contains(privateRead.Body.String(), "Private recipient item retained") {
		t.Fatalf("GET recipient's own private item after ack = %d body=%s; want intact", privateRead.Code, privateRead.Body.String())
	}
}

func cloneJSONMap(source map[string]any) map[string]any {
	clone := make(map[string]any, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}
