//go:build bhg_synthetic_integration

package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// TestSyntheticDraftApprovalChallengeDiesWhenOwnerCredentialIsRevoked follows
// the real service-owned ownerauth.Manager through its recovery API. The
// software authenticator is protocol-valid synthetic data; no physical owner
// presence, installed-service boundary, or provider access is exercised.
func TestSyntheticDraftApprovalChallengeDiesWhenOwnerCredentialIsRevoked(t *testing.T) {
	root := t.TempDir()
	ownerRoot := filepath.Join(root, "owner")
	markerRoot := filepath.Join(root, "runtime-marker")
	if err := os.MkdirAll(ownerRoot, 0o700); err != nil {
		t.Fatalf("create synthetic owner store root: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated runtime-marker root: %v", err)
	}
	manager, err := ownerauth.Open(filepath.Join(ownerRoot, "owner-auth.db"), "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("open synthetic ownerauth manager: %v", err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(filepath.Join(root, "database", "execution.db"), markerRoot)
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("synthetic handler type = %T; want closeable test handler", handler)
	}
	t.Cleanup(closeable.Close)
	identity := &countingSyntheticDraftApprovalIdentity{
		syntheticSourceToResultIdentity: &syntheticSourceToResultIdentity{ledger: ledger},
	}
	closeable.api.paypalIdentity = identity
	closeable.api.ownerVerification = manager

	authenticator, err := newDraftApprovalProtocolAuthenticator()
	if err != nil {
		t.Fatalf("create synthetic software authenticator: %v", err)
	}
	userID := enrollSyntheticDraftApprovalCredential(t, handler, authenticator)
	operationID := createSyntheticPendingDraftForApprovalChallenge(t, handler,
		"synthetic-revoked-credential.txt", "project-revoked-credential", "agreement-revoked-credential", "75.25")
	approvalPath := "/api/v1/execution/operations/" + operationID + "/approval"
	optionsResponse := apiJSON(t, handler, http.MethodPost, approvalPath+"/options", `{"confirm_exact_action":true}`)
	if optionsResponse.Code != http.StatusCreated {
		t.Fatalf("begin exact draft owner challenge = %d %s; want 201", optionsResponse.Code, optionsResponse.Body.String())
	}
	var draftOptions ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &draftOptions); err != nil {
		t.Fatalf("decode exact draft owner challenge: %v", err)
	}
	if draftOptions.CeremonyID == "" || draftOptions.Options == nil || draftOptions.Options.Response.UserVerification != "required" {
		t.Fatalf("draft challenge options = %+v; want service-issued UV-required challenge", draftOptions)
	}
	staleAssertion, err := authenticator.assertionResponse("bhg.local", "https://bhg.local",
		draftOptions.Options.Response.Challenge.String(), userID)
	if err != nil {
		t.Fatalf("create synthetic assertion for pending draft challenge: %v", err)
	}

	recoveryOptionsResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/owner-verification/credentials/recovery/options", `{}`)
	if recoveryOptionsResponse.Code != http.StatusOK {
		t.Fatalf("begin exact credential recovery = %d %s; want 200", recoveryOptionsResponse.Code, recoveryOptionsResponse.Body.String())
	}
	var recoveryOptions ownerauth.CredentialRecoveryOptions
	if err := json.Unmarshal(recoveryOptionsResponse.Body.Bytes(), &recoveryOptions); err != nil {
		t.Fatalf("decode credential recovery options: %v", err)
	}
	if recoveryOptions.CeremonyID == "" || recoveryOptions.CredentialCount != 1 || len(recoveryOptions.CredentialFingerprints) != 1 ||
		recoveryOptions.Options == nil || recoveryOptions.Options.Response.UserVerification != "required" {
		t.Fatalf("credential recovery options = %+v; want one exact credential and UV-required ceremony", recoveryOptions)
	}
	recoveryAssertion, err := authenticator.assertionResponse("bhg.local", "https://bhg.local",
		recoveryOptions.Options.Response.Challenge.String(), userID)
	if err != nil {
		t.Fatalf("create synthetic credential recovery assertion: %v", err)
	}
	recoveryResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/owner-verification/credentials/recovery/complete", mustMarshalWorkflowJSON(t, map[string]any{
			"ceremony_id": recoveryOptions.CeremonyID, "assertion": json.RawMessage(recoveryAssertion),
		}))
	if recoveryResponse.Code != http.StatusOK {
		t.Fatalf("complete exact credential recovery = %d %s; want 200", recoveryResponse.Code, recoveryResponse.Body.String())
	}
	var recovery ownerauth.CredentialRecoveryResult
	if err := json.Unmarshal(recoveryResponse.Body.Bytes(), &recovery); err != nil {
		t.Fatalf("decode credential recovery receipt: %v", err)
	}
	if recovery.RevokedCredentialCount != 1 || !recovery.ReEnrollmentAvailable {
		t.Fatalf("credential recovery result = %+v; want one credential revoked and re-enrollment available", recovery)
	}
	statusResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/owner-verification/status", "")
	var status ownerauth.Status
	if statusResponse.Code != http.StatusOK || json.Unmarshal(statusResponse.Body.Bytes(), &status) != nil || status.Enrolled {
		t.Fatalf("owner status after credential recovery = %d %+v %s; want no enrolled credential", statusResponse.Code, status, statusResponse.Body.String())
	}

	for attempt := 1; attempt <= 2; attempt++ {
		completeResponse := apiJSON(t, handler, http.MethodPost, approvalPath+"/complete", mustMarshalWorkflowJSON(t, map[string]any{
			"ceremony_id": draftOptions.CeremonyID, "assertion": json.RawMessage(staleAssertion),
		}))
		if completeResponse.Code != http.StatusConflict || identity.approvalCalls != 0 {
			t.Fatalf("complete revoked-credential draft challenge attempt %d = %d approvals=%d %s; want 409 and no approval callback", attempt, completeResponse.Code, identity.approvalCalls, completeResponse.Body.String())
		}
	}
	assertNoDraftApprovalOrProviderAttempt(t, context.Background(), ledger, operationID)
}

func enrollSyntheticDraftApprovalCredential(t *testing.T, handler http.Handler, authenticator *draftApprovalProtocolAuthenticator) []byte {
	t.Helper()
	response := apiJSON(t, handler, http.MethodPost, "/api/v1/owner-verification/enrollment/options", `{}`)
	if response.Code != http.StatusOK {
		t.Fatalf("begin first owner credential enrollment = %d %s; want 200", response.Code, response.Body.String())
	}
	var registration ownerauth.RegistrationOptions
	if err := json.Unmarshal(response.Body.Bytes(), &registration); err != nil {
		t.Fatalf("decode owner registration options: %v", err)
	}
	userIDText, ok := registration.Options.Response.User.ID.(string)
	if !ok {
		t.Fatalf("registration user ID type = %T; want base64url string", registration.Options.Response.User.ID)
	}
	userID, err := base64.RawURLEncoding.DecodeString(userIDText)
	if err != nil {
		t.Fatalf("decode registration user ID: %v", err)
	}
	credential, err := authenticator.registrationResponse(registration.Options.Response.RelyingParty.ID,
		"https://bhg.local", registration.Options.Response.Challenge.String())
	if err != nil {
		t.Fatalf("create synthetic first credential: %v", err)
	}
	completed := apiJSON(t, handler, http.MethodPost, "/api/v1/owner-verification/enrollment/complete", mustMarshalWorkflowJSON(t, map[string]any{
		"ceremony_id": registration.CeremonyID, "credential": json.RawMessage(credential),
	}))
	if completed.Code != http.StatusOK {
		t.Fatalf("complete first owner credential enrollment = %d %s; want 200", completed.Code, completed.Body.String())
	}
	return userID
}
