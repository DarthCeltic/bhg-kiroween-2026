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

// This test composes the existing synthetic family API over the candidate
// SQLCipher store. The adult identities are fixtures, not real authenticated
// adults, and this does not qualify installed-product storage or erasure.
func TestSyntheticFamilyCopyDispositionAPIReceiptRecoversAfterSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-family-copy-disposition-api.sqlcipher")
	key := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	store, connector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, store)
	authenticator := familySharingTestAuthenticator{identityBySession: map[string]agentcontext.FamilySharingPrincipalIdentity{
		"copy-owner-session":     {PassportOwnerID: "passport-owner-synth-copy-a", AdultID: "adult-synth-copy-a", IdentityRevision: 3},
		"copy-recipient-session": {PassportOwnerID: "passport-owner-synth-copy-b", AdultID: "adult-synth-copy-b", IdentityRevision: 7},
	}}
	firstHandler := newFamilySharingSQLCipherCandidateHandler(t, store, authenticator)
	var firstRequests []string
	call := func(session, method, path string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, firstHandler, session, method, path, payload, &firstRequests)
	}
	owner := familySharingSQLCipherCandidateOverview(t, call, "copy-owner-session")
	recipient := familySharingSQLCipherCandidateOverview(t, call, "copy-recipient-session")
	if owner.AdultID != "adult-synth-copy-a" || recipient.AdultID != "adult-synth-copy-b" ||
		owner.CompartmentID == recipient.CompartmentID || owner.Retention != agentcontext.FamilySharingRetentionStoreCandidate ||
		owner.Recovery != agentcontext.FamilySharingRecoveryStoreCandidate {
		t.Fatalf("synthetic family overviews = %+v / %+v; want separate candidate compartments", owner, recipient)
	}

	const title = "SYNTHETIC_F22_COPY_RECEIPT_TITLE"
	const body = "Synthetic source stays with its owner; it is not part of the recipient receipt."
	created := call("copy-owner-session", http.MethodPost, familySharingAPIPrefix+"/items", map[string]any{
		"contract_version": agentcontext.FamilySharingContractVersion,
		"title":            title, "body": body, "confirm_synthetic_only": true,
	})
	var itemEnvelope familySharingItemResponse
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &itemEnvelope) != nil ||
		itemEnvelope.Item.CompartmentID != owner.CompartmentID || itemEnvelope.Item.Version != 1 || itemEnvelope.Item.ContentSHA256 == "" {
		t.Fatalf("POST synthetic owner item = %d body %s; want exact version-one owner item", created.Code, created.Body.String())
	}
	item := itemEnvelope.Item
	// This independent owner item has its own exact source custody and citation.
	// Clearing the recipient's panel copy must leave it readable after reopen.
	const siblingSourceID = "synth-copy-owner-sibling-source"
	const siblingSourceRef = "synth-copy-owner-sibling-ref"
	siblingSource := []byte("Synthetic owner sibling source contains a cited phrase.")
	siblingQuote := []byte("cited phrase")
	siblingStart := bytes.Index(siblingSource, siblingQuote)
	if siblingStart < 0 {
		t.Fatal("synthetic sibling quote is absent")
	}
	custody, err := privatepersonal.NewSyntheticFamilySourceCustody(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := custody.SaveSyntheticFamilySource(ctx, owner.AdultID, siblingSourceID, siblingSourceRef, siblingSource); err != nil {
		t.Fatal(err)
	}
	repository, err := privatepersonal.NewFamilySharingRepository(store)
	if err != nil {
		t.Fatal(err)
	}
	linked := repository.(privatepersonal.FamilySharingSourceLinkedRepository)
	sibling, err := linked.CreateSourceLinkedItem(ctx, owner.AdultID,
		"Synthetic cited owner sibling", "Synthetic private sibling interpretation",
		privatepersonal.FamilySharingSourceSelection{SourceID: siblingSourceID, SourceRef: siblingSourceRef,
			StartByte: siblingStart, EndByte: siblingStart + len(siblingQuote)}, true)
	if err != nil || sibling.CitationSHA256 == "" {
		t.Fatalf("CreateSourceLinkedItem(sibling) = %+v, %v; want exact cited sibling", sibling, err)
	}

	invitationResponse := call("copy-owner-session", http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           recipient.AdultID,
		"item_id":                      item.ID,
		"expected_item_version":        item.Version,
		"expected_item_content_sha256": item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Review one exact synthetic item and clear its recipient panel copy after revocation",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	var invitationEnvelope familySharingInvitationResponse
	if invitationResponse.Code != http.StatusCreated || json.Unmarshal(invitationResponse.Body.Bytes(), &invitationEnvelope) != nil ||
		invitationEnvelope.Invitation.ItemVersion != item.Version || invitationEnvelope.Invitation.ItemContentSHA256 != item.ContentSHA256 {
		t.Fatalf("POST exact invitation = %d body %s; want captured source version and digest", invitationResponse.Code, invitationResponse.Body.String())
	}
	accepted := call("copy-recipient-session", http.MethodPost,
		familySharingAPIPrefix+"/invitations/"+invitationEnvelope.Invitation.ID+"/accept", map[string]any{
			"contract_version": agentcontext.FamilySharingContractVersion, "confirm_exact_scope": true,
		})
	var grantEnvelope familySharingGrantResponse
	if accepted.Code != http.StatusOK || json.Unmarshal(accepted.Body.Bytes(), &grantEnvelope) != nil ||
		grantEnvelope.Grant.RecipientAdultID != recipient.AdultID || grantEnvelope.Grant.ItemID != item.ID {
		t.Fatalf("POST recipient acceptance = %d body %s; want only the exact recipient grant", accepted.Code, accepted.Body.String())
	}
	grant := grantEnvelope.Grant
	sharedRead := call("copy-recipient-session", http.MethodGet,
		familySharingAPIPrefix+"/grants/"+grant.ID+"/items/"+item.ID, nil)
	var sharedEnvelope familySharingItemResponse
	if sharedRead.Code != http.StatusOK || json.Unmarshal(sharedRead.Body.Bytes(), &sharedEnvelope) != nil ||
		sharedEnvelope.Access != agentcontext.FamilySharingScopePassportItemRead || sharedEnvelope.Item.ID != item.ID ||
		sharedEnvelope.Item.Version != item.Version || sharedEnvelope.Item.ContentSHA256 != item.ContentSHA256 || sharedEnvelope.Item.Body != body {
		t.Fatalf("GET exact recipient grant = %d body %s; want source only before revocation", sharedRead.Code, sharedRead.Body.String())
	}

	exitImpactResponse := call("copy-recipient-session", http.MethodGet,
		familySharingAPIPrefix+"/household-exit/impact", nil)
	var exitImpact familySharingHouseholdExitImpactResponse
	if exitImpactResponse.Code != http.StatusOK || json.Unmarshal(exitImpactResponse.Body.Bytes(), &exitImpact) != nil ||
		exitImpact.Impact.AdultID != recipient.AdultID || exitImpact.Impact.CompartmentID != recipient.CompartmentID {
		t.Fatalf("GET exact recipient exit impact = %d body %s; want recipient's own compartment", exitImpactResponse.Code, exitImpactResponse.Body.String())
	}
	exit := call("copy-recipient-session", http.MethodPost, familySharingAPIPrefix+"/household-exit", map[string]any{
		"contract_version":   agentcontext.FamilySharingHouseholdExitContractVersion,
		"reviewed_revision":  exitImpact.Impact.Revision,
		"confirm_exact_exit": true,
	})
	var exitEnvelope familySharingHouseholdExitReceiptResponse
	if exit.Code != http.StatusOK || json.Unmarshal(exit.Body.Bytes(), &exitEnvelope) != nil || exitEnvelope.Receipt == nil ||
		exitEnvelope.Receipt.AdultID != recipient.AdultID || exitEnvelope.Receipt.CompartmentID != recipient.CompartmentID ||
		exitEnvelope.Receipt.State != agentcontext.FamilySharingHouseholdExitStateExited ||
		exitEnvelope.Receipt.DeletionStatus != agentcontext.FamilySharingHouseholdExitDeletionNotPerformed {
		t.Fatalf("POST exact synthetic household exit = %d body %s; want recipient-only exit with deletion unclaimed", exit.Code, exit.Body.String())
	}
	revokedRead := call("copy-recipient-session", http.MethodGet,
		familySharingAPIPrefix+"/grants/"+grant.ID+"/items/"+item.ID, nil)
	if revokedRead.Code != http.StatusNotFound || strings.Contains(revokedRead.Body.String(), body) {
		t.Fatalf("GET recipient content after revoke = %d body %s; want content-free denial", revokedRead.Code, revokedRead.Body.String())
	}
	recipientAfterRevoke := familySharingSQLCipherCandidateOverview(t, call, "copy-recipient-session")
	if recipientAfterRevoke.CompartmentID != recipient.CompartmentID || len(recipientAfterRevoke.IncomingGrants) != 1 ||
		recipientAfterRevoke.IncomingGrants[0].ID != grant.ID || recipientAfterRevoke.IncomingGrants[0].State != "revoked" {
		t.Fatalf("recipient overview after exit = %+v; want exact ended grant in recipient compartment", recipientAfterRevoke)
	}

	const operationID = "fcopyop_6d6d6d6d6d6d6d6d6d6d6d6d6d6d6d6d"
	copyDispositionPath := familySharingAPIPrefix + "/grants/" + grant.ID + "/copy-disposition"
	operationPath := copyDispositionPath + "/operations/" + operationID
	payload := map[string]any{
		"contract_version":           agentcontext.FamilySharingCopyDispositionContractVersionV2,
		"compartment_id":             item.CompartmentID,
		"recipient_compartment_id":   recipient.CompartmentID,
		"item_id":                    item.ID,
		"item_version":               item.Version,
		"content_sha256":             item.ContentSHA256,
		"reviewed_revision":          recipientAfterRevoke.Revision,
		"operation_id":               operationID,
		"confirm_panel_copy_cleared": true,
	}
	// Model a response lost to the recipient: submit once, discard its body,
	// then recover solely from the exact operation GET after full reopen.
	_ = call("copy-recipient-session", http.MethodPost, copyDispositionPath, payload)

	firstHandler.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close candidate store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	reopenedHandler := newFamilySharingSQLCipherCandidateHandler(t, reopenedStore, authenticator)
	defer reopenedHandler.Close()
	var recoveryRequests []string
	recover := func(session, method, path string, payload any) *httptest.ResponseRecorder {
		return familySharingSQLCipherCandidateCall(t, reopenedHandler, session, method, path, payload, &recoveryRequests)
	}

	recoveredRecipient := familySharingSQLCipherCandidateOverview(t, recover, "copy-recipient-session")
	if recoveredRecipient.AdultID != recipient.AdultID || recoveredRecipient.CompartmentID != recipient.CompartmentID ||
		len(recoveredRecipient.IncomingGrants) != 1 || recoveredRecipient.IncomingGrants[0].ID != grant.ID ||
		recoveredRecipient.IncomingGrants[0].State != "revoked" {
		t.Fatalf("recipient overview after reopen = %+v; want same private compartment and revoked grant", recoveredRecipient)
	}
	recoveredResponse := recover("copy-recipient-session", http.MethodGet, operationPath, nil)
	var recoveredEnvelope familyCopyDispositionResponse
	if recoveredResponse.Code != http.StatusOK || json.Unmarshal(recoveredResponse.Body.Bytes(), &recoveredEnvelope) != nil ||
		recoveredEnvelope.ContractVersion != agentcontext.FamilySharingCopyDispositionContractVersionV2 ||
		recoveredEnvelope.Receipt.RecipientAdultID != recipient.AdultID ||
		recoveredEnvelope.Receipt.RecipientCompartmentID != recipient.CompartmentID ||
		recoveredEnvelope.Receipt.SharerAdultID != owner.AdultID ||
		recoveredEnvelope.Receipt.CompartmentID != owner.CompartmentID ||
		recoveredEnvelope.Receipt.ItemID != item.ID || recoveredEnvelope.Receipt.ItemVersion != item.Version ||
		recoveredEnvelope.Receipt.ContentSHA256 != item.ContentSHA256 ||
		recoveredEnvelope.Receipt.ReviewedRevision != recipientAfterRevoke.Revision ||
		recoveredEnvelope.Receipt.OperationID != operationID ||
		recoveredEnvelope.Receipt.SecureErasure != "not_claimed_or_verified" ||
		recoveredEnvelope.Receipt.RemoteDeletion != "not_claimed_or_verified" ||
		strings.Contains(recoveredResponse.Body.String(), title) || strings.Contains(recoveredResponse.Body.String(), body) {
		t.Fatalf("GET exact copy-clear receipt after reopen = %d body %s; want exact metadata-only receipt", recoveredResponse.Code, recoveredResponse.Body.String())
	}
	receipt := recoveredEnvelope.Receipt
	if len(recoveryRequests) != 2 || recoveryRequests[0] != http.MethodGet+" "+familySharingAPIPrefix+"/me" ||
		recoveryRequests[1] != http.MethodGet+" "+operationPath {
		t.Fatalf("initial post-reopen recovery requests = %v; want only overview and exact receipt GETs", recoveryRequests)
	}
	if wrongAdult := recover("copy-owner-session", http.MethodGet, operationPath, nil); wrongAdult.Code != http.StatusNotFound {
		t.Fatalf("cross-adult receipt read after reopen = %d body %s; want hidden not-found", wrongAdult.Code, wrongAdult.Body.String())
	}
	if wrongGrant := recover("copy-recipient-session", http.MethodGet,
		familySharingAPIPrefix+"/grants/fgrant_"+strings.Repeat("9", 32)+"/copy-disposition/operations/"+operationID, nil); wrongGrant.Code != http.StatusNotFound {
		t.Fatalf("cross-grant receipt read after reopen = %d body %s; want hidden not-found", wrongGrant.Code, wrongGrant.Body.String())
	}

	revisionBeforeReplay := recoveredRecipient.Revision
	replayed := recover("copy-recipient-session", http.MethodPost, copyDispositionPath, payload)
	var replayEnvelope familyCopyDispositionResponse
	if replayed.Code != http.StatusOK || json.Unmarshal(replayed.Body.Bytes(), &replayEnvelope) != nil ||
		replayEnvelope.Receipt != receipt {
		t.Fatalf("same-operation replay after reopen = %d body %s; want original receipt without new write", replayed.Code, replayed.Body.String())
	}
	postReplayOverview := familySharingSQLCipherCandidateOverview(t, recover, "copy-recipient-session")
	if postReplayOverview.Revision != revisionBeforeReplay {
		t.Fatalf("recipient revision changed across exact replay: before %d after %d", revisionBeforeReplay, postReplayOverview.Revision)
	}
	changedOperation := cloneJSONMap(payload)
	changedOperation["operation_id"] = "fcopyop_7d7d7d7d7d7d7d7d7d7d7d7d7d7d7d7d"
	if changed := recover("copy-recipient-session", http.MethodPost, copyDispositionPath, changedOperation); changed.Code != http.StatusConflict {
		t.Fatalf("changed operation after reopen = %d body %s; want conflict", changed.Code, changed.Body.String())
	}
	deniedAfterReopen := recover("copy-recipient-session", http.MethodGet,
		familySharingAPIPrefix+"/grants/"+grant.ID+"/items/"+item.ID, nil)
	if deniedAfterReopen.Code != http.StatusNotFound || strings.Contains(deniedAfterReopen.Body.String(), body) {
		t.Fatalf("recipient source read after reopen = %d body %s; want content-free denial", deniedAfterReopen.Code, deniedAfterReopen.Body.String())
	}
	ownerRead := recover("copy-owner-session", http.MethodGet,
		familySharingAPIPrefix+"/compartments/"+owner.CompartmentID+"/items/"+item.ID, nil)
	var ownerEnvelope familySharingItemResponse
	if ownerRead.Code != http.StatusOK || json.Unmarshal(ownerRead.Body.Bytes(), &ownerEnvelope) != nil ||
		ownerEnvelope.Access != "owner_compartment" || ownerEnvelope.Item.ID != item.ID || ownerEnvelope.Item.Version != item.Version ||
		ownerEnvelope.Item.ContentSHA256 != item.ContentSHA256 || ownerEnvelope.Item.Body != body {
		t.Fatalf("owner source read after reopen = %d body %s; want unchanged source item in its own compartment", ownerRead.Code, ownerRead.Body.String())
	}
	siblingRoute := familySharingAPIPrefix + "/compartments/" + owner.CompartmentID + "/items/" + sibling.ID
	siblingRead := recover("copy-owner-session", http.MethodGet, siblingRoute, nil)
	var siblingEnvelope familySharingItemResponse
	if siblingRead.Code != http.StatusOK || json.Unmarshal(siblingRead.Body.Bytes(), &siblingEnvelope) != nil ||
		siblingEnvelope.Item.ID != sibling.ID || siblingEnvelope.Item.Body != sibling.Body ||
		siblingEnvelope.Item.FamilySharingSourceCitation != sibling.FamilySharingSourceCitation {
		t.Fatalf("owner cited sibling after SQLCipher reopen = %d body %s; want exact unchanged citation", siblingRead.Code, siblingRead.Body.String())
	}
	if hiddenSibling := recover("copy-recipient-session", http.MethodGet, siblingRoute, nil); hiddenSibling.Code != http.StatusNotFound {
		t.Fatalf("recipient read of owner cited sibling after reopen = %d body %s; want compartment denial", hiddenSibling.Code, hiddenSibling.Body.String())
	}
	if len(recoveredRecipient.Items) != 0 {
		t.Fatalf("recipient active-store item list after reopen = %+v; the shared panel copy must not become a private stored item", recoveredRecipient.Items)
	}
	exitRead := recover("copy-recipient-session", http.MethodGet, familySharingAPIPrefix+"/household-exit/receipt", nil)
	var recoveredExit familySharingHouseholdExitReceiptResponse
	if exitRead.Code != http.StatusOK || json.Unmarshal(exitRead.Body.Bytes(), &recoveredExit) != nil ||
		recoveredExit.Receipt == nil || *recoveredExit.Receipt != *exitEnvelope.Receipt {
		t.Fatalf("recipient exit receipt after reopen = %d body %s; want exact fresh recipient confirmation", exitRead.Code, exitRead.Body.String())
	}
	// Exited adults cannot receive a new grant. A later invitation therefore
	// cannot revive the forgotten panel copy or bypass the ended exact grant.
	regrant := recover("copy-owner-session", http.MethodPost, familySharingAPIPrefix+"/invitations", map[string]any{
		"contract_version":             agentcontext.FamilySharingContractVersion,
		"recipient_adult_id":           recipient.AdultID,
		"item_id":                      item.ID,
		"expected_item_version":        item.Version,
		"expected_item_content_sha256": item.ContentSHA256,
		"scope":                        agentcontext.FamilySharingScopePassportItemRead,
		"purpose":                      "Synthetic regrant after recipient exit must remain denied",
		"expires_in_seconds":           3600,
		"confirm_exact_share":          true,
	})
	if regrant.Code != http.StatusNotFound || strings.Contains(regrant.Body.String(), body) {
		t.Fatalf("new invitation to exited recipient = %d body %s; want content-neutral denial", regrant.Code, regrant.Body.String())
	}
	if finalStatus, err := reopenedStore.Status(ctx); err != nil || finalStatus.State != "synthetic-only-unqualified" || finalStatus.RealDataImportAllowed {
		t.Fatalf("candidate status after copy receipt recovery = %+v, error %v; want synthetic-only with real-data import disabled", finalStatus, err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close reopened candidate store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
}
