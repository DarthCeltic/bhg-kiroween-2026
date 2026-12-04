package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/protocol"
	webauthnlib "github.com/go-webauthn/webauthn/webauthn"
)

// This exercises the real service-runtime WebAuthn and persistence handlers
// with a local software authenticator. It is protocol/API evidence only: the
// fixture asserts UV in test data and cannot qualify Windows Hello, physical
// owner presence, the packaged UI, or the Windows service boundary.
func TestServiceRuntimeCompletesAndRecoversProtectedSyntheticAction(t *testing.T) {
	serviceRoot := t.TempDir()
	storageRoot := filepath.Join(serviceRoot, "BHGProtectedService")
	markerRoot := filepath.Join(serviceRoot, "BHGProtectedServiceRuntime")
	if err := os.MkdirAll(storageRoot, 0o700); err != nil {
		t.Fatalf("create service storage root: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create service marker root: %v", err)
	}

	first, err := newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("open first service runtime: %v", err)
	}
	status := ownerWorkflowRequest(t, first.api, http.MethodGet, "/api/v1/owner-verification/status", nil)
	if status.Code != http.StatusOK || !jsonFieldIs(t, status.Body.Bytes(), "enrolled", false) {
		_ = first.Close()
		t.Fatalf("initial owner status = %d %s, want an available empty store", status.Code, status.Body.String())
	}

	enrollmentResponse := ownerWorkflowRequest(t, first.api, http.MethodPost, "/api/v1/owner-verification/enrollment/options", nil)
	if enrollmentResponse.Code != http.StatusOK {
		_ = first.Close()
		t.Fatalf("owner enrollment options = %d %s, want 200", enrollmentResponse.Code, enrollmentResponse.Body.String())
	}
	var enrollment ownerauth.RegistrationOptions
	if err := json.Unmarshal(enrollmentResponse.Body.Bytes(), &enrollment); err != nil {
		_ = first.Close()
		t.Fatalf("decode owner enrollment options: %v", err)
	}
	if enrollment.CeremonyID == "" || enrollment.Options == nil || enrollment.Options.Response.AuthenticatorSelection.UserVerification != "required" {
		_ = first.Close()
		t.Fatalf("owner enrollment options are incomplete or do not require UV: %+v", enrollment)
	}
	encodedUserHandle, ok := enrollment.Options.Response.User.ID.(string)
	if !ok {
		_ = first.Close()
		t.Fatalf("service user handle has unexpected JSON type %T", enrollment.Options.Response.User.ID)
	}
	userHandle, err := base64.RawURLEncoding.DecodeString(encodedUserHandle)
	if err != nil {
		_ = first.Close()
		t.Fatalf("decode service user handle from enrollment options: %v", err)
	}
	registrationChallenge := enrollment.Options.Response.Challenge.String()
	decodedChallenge, challengeErr := base64.RawURLEncoding.DecodeString(registrationChallenge)
	if challengeErr != nil || len(decodedChallenge) < 16 {
		_ = first.Close()
		t.Fatalf("service registration challenge length=%d decoded_length=%d decode_error=%v", len(registrationChallenge), len(decodedChallenge), challengeErr)
	}

	authenticator, err := newSyntheticWebAuthnAuthenticator()
	if err != nil {
		_ = first.Close()
		t.Fatalf("create synthetic protocol authenticator: %v", err)
	}
	registration, err := authenticator.registrationResponse(
		enrollment.Options.Response.RelyingParty.ID,
		"http://localhost:8787",
		enrollment.Options.Response.Challenge.String(),
	)
	if err != nil {
		_ = first.Close()
		t.Fatalf("create synthetic registration response: %v", err)
	}
	parsedRegistration, err := protocol.ParseCredentialCreationResponseBytes(registration)
	if err != nil {
		_ = first.Close()
		t.Fatalf("parse synthetic WebAuthn registration response: %v", err)
	}
	verifier, err := webauthnlib.New(&webauthnlib.Config{RPDisplayName: "BHG", RPID: enrollment.Options.Response.RelyingParty.ID, RPOrigins: []string{"http://localhost:8787"}})
	if err != nil {
		_ = first.Close()
		t.Fatalf("create protocol verifier for synthetic registration: %v", err)
	}
	if _, err := verifier.CreateCredential(syntheticWebAuthnUser{id: userHandle}, webauthnlib.SessionData{
		Challenge: registrationChallenge, RelyingPartyID: enrollment.Options.Response.RelyingParty.ID,
		Origin: "http://localhost:8787", UserID: userHandle, Expires: time.Now().Add(time.Minute),
		UserVerification: protocol.VerificationRequired, CredParams: enrollment.Options.Response.Parameters,
	}, parsedRegistration); err != nil {
		_ = first.Close()
		t.Fatalf("verify synthetic registration fixture against WebAuthn library: %v", err)
	}
	registrationBody := map[string]any{"ceremony_id": enrollment.CeremonyID, "credential": json.RawMessage(registration)}
	registrationResult := ownerWorkflowRequest(t, first.api, http.MethodPost, "/api/v1/owner-verification/enrollment/complete", registrationBody)
	if registrationResult.Code != http.StatusOK || !jsonFieldIs(t, registrationResult.Body.Bytes(), "enrolled", true) {
		_ = first.Close()
		t.Fatalf("complete owner registration = %d %s, want enrolled 200", registrationResult.Code, registrationResult.Body.String())
	}

	passportOptionsResponse := ownerWorkflowRequest(t, first.api, http.MethodPost, "/api/v1/owner-verification/synthetic-passport/options", nil)
	if passportOptionsResponse.Code != http.StatusOK {
		_ = first.Close()
		t.Fatalf("synthetic Passport options = %d %s, want 200", passportOptionsResponse.Code, passportOptionsResponse.Body.String())
	}
	var passportOptions ownerauth.SyntheticPassportSaveOptions
	if err := json.Unmarshal(passportOptionsResponse.Body.Bytes(), &passportOptions); err != nil {
		_ = first.Close()
		t.Fatalf("decode synthetic Passport options: %v", err)
	}
	const source = "BHG SYNTHETIC AGREEMENT\n2.1 Payment Terms: Payment is due within 30 calendar days after the invoice date.\n"
	const quote = "Payment is due within 30 calendar days after the invoice date."
	startByte := strings.Index(source, quote)
	sourceDigest := sha256.Sum256([]byte(source))
	quoteDigest := sha256.Sum256([]byte(quote))
	if passportOptions.CeremonyID == "" || passportOptions.Options == nil || passportOptions.Options.Response.UserVerification != "required" ||
		passportOptions.Action.ActionID != "bhg.synthetic.passport.save.v1" || passportOptions.Action.Operation != "passport.save_synthetic_item" ||
		passportOptions.Action.AccountIdentity != "bhg-local:synthetic-passport" || passportOptions.Action.PolicyID != "bhg.owner_verified_synthetic_passport.v1" ||
		passportOptions.Item.ItemID != "passport.synthetic.payment-term.v1" || passportOptions.Item.SourceRef != "bhg://fixtures/synthetic-agreement/payment-terms-v1" ||
		passportOptions.Item.SourceSHA256 != hex.EncodeToString(sourceDigest[:]) || passportOptions.Item.Text != quote ||
		passportOptions.Item.Citation.SectionLabel != "2.1 Payment Terms" || passportOptions.Item.Citation.StartByte != startByte ||
		passportOptions.Item.Citation.EndByte != startByte+len(quote) || passportOptions.Item.Citation.Quote != quote ||
		passportOptions.Item.Citation.QuoteSHA256 != hex.EncodeToString(quoteDigest[:]) {
		_ = first.Close()
		t.Fatalf("synthetic Passport options did not bind exact source, quote, citation, and fresh UV challenge: %+v", passportOptions)
	}
	passportAssertion, err := authenticator.assertionResponse(
		enrollment.Options.Response.RelyingParty.ID,
		"http://localhost:8787",
		passportOptions.Options.Response.Challenge.String(),
		userHandle,
	)
	if err != nil {
		_ = first.Close()
		t.Fatalf("create synthetic Passport owner assertion: %v", err)
	}
	passportBody := map[string]any{"ceremony_id": passportOptions.CeremonyID, "assertion": json.RawMessage(passportAssertion)}
	passportCompleted := ownerWorkflowRequest(t, first.api, http.MethodPost, "/api/v1/owner-verification/synthetic-passport/complete", passportBody)
	if passportCompleted.Code != http.StatusOK {
		_ = first.Close()
		t.Fatalf("complete synthetic Passport save = %d %s, want one saved item", passportCompleted.Code, passportCompleted.Body.String())
	}
	var savedPassport ownerauth.SyntheticPassportItem
	if err := json.Unmarshal(passportCompleted.Body.Bytes(), &savedPassport); err != nil || savedPassport.ItemID != passportOptions.Item.ItemID ||
		savedPassport.SourceSHA256 != passportOptions.Item.SourceSHA256 || savedPassport.Citation != passportOptions.Item.Citation ||
		savedPassport.VerifiedAt == "" || savedPassport.SavedAt == "" {
		_ = first.Close()
		t.Fatalf("saved synthetic Passport item did not retain the reviewed source and citation: item=%+v err=%v", savedPassport, err)
	}
	duplicatePassport := ownerWorkflowRequest(t, first.api, http.MethodPost, "/api/v1/owner-verification/synthetic-passport/complete", passportBody)
	if duplicatePassport.Code != http.StatusConflict {
		_ = first.Close()
		t.Fatalf("duplicate synthetic Passport completion = %d %s, want 409", duplicatePassport.Code, duplicatePassport.Body.String())
	}

	actionOptionsResponse := ownerWorkflowRequest(t, first.api, http.MethodPost, "/api/v1/owner-verification/synthetic-action/options", nil)
	if actionOptionsResponse.Code != http.StatusOK {
		_ = first.Close()
		t.Fatalf("protected synthetic action options = %d %s, want 200", actionOptionsResponse.Code, actionOptionsResponse.Body.String())
	}
	var actionOptions ownerauth.ActionOptions
	if err := json.Unmarshal(actionOptionsResponse.Body.Bytes(), &actionOptions); err != nil {
		_ = first.Close()
		t.Fatalf("decode protected synthetic action options: %v", err)
	}
	if actionOptions.CeremonyID == "" || actionOptions.Options == nil || actionOptions.Options.Response.UserVerification != "required" ||
		actionOptions.Action.ActionID != "bhg.synthetic.first-protected.v1" ||
		actionOptions.Action.Operation != "synthetic.protected_workflow.record" ||
		actionOptions.Action.AccountIdentity != "bhg-local:protected-synthetic-state" ||
		actionOptions.Action.PolicyID != "bhg.owner_verified_synthetic.v1" || actionOptions.Action.PolicyVersion != 1 ||
		string(actionOptions.Payload) != `{"kind":"protected-synthetic-workflow","schema_version":1,"value":"owner-verified"}` ||
		string(actionOptions.Evidence) != `{"fixture":"built-in-synthetic","source":"BHG","value":"sample-only"}` {
		_ = first.Close()
		t.Fatalf("protected synthetic action is not exact, complete, and UV-required: %+v", actionOptions)
	}
	payloadDigest := sha256.Sum256(actionOptions.Payload)
	evidenceDigest := sha256.Sum256(actionOptions.Evidence)
	actionDigest, err := actionOptions.Action.DigestSHA256()
	if err != nil || hex.EncodeToString(payloadDigest[:]) != actionOptions.Action.PayloadSHA256 ||
		hex.EncodeToString(evidenceDigest[:]) != actionOptions.Action.EvidenceSHA256 || actionDigest != actionOptions.ActionSHA256 {
		_ = first.Close()
		t.Fatalf("owner action digest binding does not match the exact payload/evidence: payload=%x evidence=%x action=%q/%q err=%v", payloadDigest, evidenceDigest, actionDigest, actionOptions.ActionSHA256, err)
	}
	assertion, err := authenticator.assertionResponse(
		enrollment.Options.Response.RelyingParty.ID,
		"http://localhost:8787",
		actionOptions.Options.Response.Challenge.String(),
		userHandle,
	)
	if err != nil {
		_ = first.Close()
		t.Fatalf("create synthetic action assertion: %v", err)
	}
	actionBody := map[string]any{"ceremony_id": actionOptions.CeremonyID, "assertion": json.RawMessage(assertion)}
	completed := ownerWorkflowRequest(t, first.api, http.MethodPost, "/api/v1/owner-verification/synthetic-action/complete", actionBody)
	if completed.Code != http.StatusOK || !jsonFieldIs(t, completed.Body.Bytes(), "action_id", "bhg.synthetic.first-protected.v1") {
		_ = first.Close()
		t.Fatalf("complete exact protected action = %d %s, want one recorded synthetic result", completed.Code, completed.Body.String())
	}

	status = ownerWorkflowRequest(t, first.api, http.MethodGet, "/api/v1/owner-verification/status", nil)
	if status.Code != http.StatusOK || !jsonFieldIs(t, status.Body.Bytes(), "synthetic_action_completed", true) {
		_ = first.Close()
		t.Fatalf("owner status after action = %d %s, want completed record", status.Code, status.Body.String())
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close service runtime after protected action: %v", err)
	}

	second, err := newWorkbenchRuntimeWithStorageRoots(storageRoot, markerRoot, "127.0.0.1:8787", "http://localhost:8787")
	if err != nil {
		t.Fatalf("reopen service runtime after protected action: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })
	recovered := ownerWorkflowRequest(t, second.api, http.MethodGet, "/api/v1/owner-verification/status", nil)
	if recovered.Code != http.StatusOK || !jsonFieldIs(t, recovered.Body.Bytes(), "enrolled", true) || !jsonFieldIs(t, recovered.Body.Bytes(), "synthetic_action_completed", true) {
		t.Fatalf("recovered owner/action status = %d %s, want enrolled and completed after reopening the service runtime", recovered.Code, recovered.Body.String())
	}
	var recoveredStatus struct {
		SyntheticPassportItem ownerauth.SyntheticPassportItem `json:"synthetic_passport_item"`
		SyntheticAction       struct {
			ActionID string          `json:"action_id"`
			Payload  json.RawMessage `json:"payload"`
			Evidence json.RawMessage `json:"evidence"`
		} `json:"synthetic_action"`
	}
	if err := json.Unmarshal(recovered.Body.Bytes(), &recoveredStatus); err != nil {
		t.Fatalf("decode recovered synthetic action status: %v", err)
	}
	if !reflect.DeepEqual(recoveredStatus.SyntheticPassportItem, savedPassport) {
		t.Fatalf("recovered synthetic Passport item = %+v, want exact saved item/citation %+v", recoveredStatus.SyntheticPassportItem, savedPassport)
	}
	if recoveredStatus.SyntheticAction.ActionID != "bhg.synthetic.first-protected.v1" ||
		string(recoveredStatus.SyntheticAction.Payload) != string(actionOptions.Payload) ||
		string(recoveredStatus.SyntheticAction.Evidence) != string(actionOptions.Evidence) {
		t.Fatalf("recovered synthetic action = %+v, want exact prior result/evidence", recoveredStatus.SyntheticAction)
	}
	locked := ownerWorkflowRequest(t, second.api, http.MethodGet, "/api/v1/workbench", nil)
	if locked.Code != http.StatusConflict {
		t.Fatalf("general Workbench after narrow synthetic action = %d %s, want still locked", locked.Code, locked.Body.String())
	}
	// A challenge from before the runtime restart is not reusable, and the
	// already-recorded action remains visible after that denied replay.
	replayed := ownerWorkflowRequest(t, second.api, http.MethodPost, "/api/v1/owner-verification/synthetic-action/complete", actionBody)
	if replayed.Code != http.StatusConflict {
		t.Fatalf("replay pre-restart action challenge = %d %s, want 409", replayed.Code, replayed.Body.String())
	}
	stillRecovered := ownerWorkflowRequest(t, second.api, http.MethodGet, "/api/v1/owner-verification/status", nil)
	if stillRecovered.Code != http.StatusOK || !jsonFieldIs(t, stillRecovered.Body.Bytes(), "synthetic_action_completed", true) {
		t.Fatalf("status after rejected replay = %d %s, want original result preserved", stillRecovered.Code, stillRecovered.Body.String())
	}
	passportReplay := ownerWorkflowRequest(t, second.api, http.MethodPost, "/api/v1/owner-verification/synthetic-passport/complete", passportBody)
	if passportReplay.Code != http.StatusConflict {
		t.Fatalf("replay pre-restart Passport challenge = %d %s, want 409", passportReplay.Code, passportReplay.Body.String())
	}
	passportStillRecovered := ownerWorkflowRequest(t, second.api, http.MethodGet, "/api/v1/owner-verification/status", nil)
	var passportStatusAfterReplay struct {
		SyntheticPassportItem ownerauth.SyntheticPassportItem `json:"synthetic_passport_item"`
	}
	if passportStillRecovered.Code != http.StatusOK || json.Unmarshal(passportStillRecovered.Body.Bytes(), &passportStatusAfterReplay) != nil ||
		!reflect.DeepEqual(passportStatusAfterReplay.SyntheticPassportItem, savedPassport) {
		t.Fatalf("Passport state after rejected post-restart replay = %d %s, want exact original item/citation", passportStillRecovered.Code, passportStillRecovered.Body.String())
	}
	writeOwnerWorkflowEvidence(t, actionOptions, recoveredStatus.SyntheticAction, replayed.Code)
}

func writeOwnerWorkflowEvidence(t *testing.T, action ownerauth.ActionOptions, recovered struct {
	ActionID string          `json:"action_id"`
	Payload  json.RawMessage `json:"payload"`
	Evidence json.RawMessage `json:"evidence"`
}, replayStatus int) {
	t.Helper()
	path := os.Getenv("BHG_OWNER_WORKFLOW_EVIDENCE")
	if path == "" {
		return
	}
	payloadDigest := sha256.Sum256(action.Payload)
	evidenceDigest := sha256.Sum256(action.Evidence)
	revision := os.Getenv("BHG_OWNER_WORKFLOW_REVISION")
	if revision == "" {
		revision = "local-unpinned"
	}
	report := map[string]any{
		"schema_version": 1,
		"scenario":       "synthetic_owner_verified_action_runtime_recovery",
		"revision":       revision,
		"recorded_at":    time.Now().UTC().Format(time.RFC3339Nano),
		"platform":       runtime.GOOS + "/" + runtime.GOARCH,
		"authenticator": map[string]any{
			"kind":                       "synthetic_software_webauthn",
			"registration_and_assertion": "protocol-valid test fixture",
			"user_verification":          "synthetically asserted; not physical owner presence",
		},
		"request_boundary": map[string]any{
			"kind":                                "in-process packaged-request test helper",
			"installed_ui_exercised":              false,
			"installed_broker_and_service":        false,
			"windows_hello_or_fido_exercised":     false,
			"provider_contact_or_write_performed": false,
		},
		"action": map[string]any{
			"action_id":                action.Action.ActionID,
			"operation":                action.Action.Operation,
			"account_identity":         action.Action.AccountIdentity,
			"policy_id":                action.Action.PolicyID,
			"policy_version":           action.Action.PolicyVersion,
			"payload_sha256":           hex.EncodeToString(payloadDigest[:]),
			"evidence_sha256":          hex.EncodeToString(evidenceDigest[:]),
			"action_sha256":            action.ActionSHA256,
			"recorded_once":            true,
			"recovered_action_id":      recovered.ActionID,
			"recovered_payload":        json.RawMessage(recovered.Payload),
			"recovered_evidence":       json.RawMessage(recovered.Evidence),
			"replay_http_status":       replayStatus,
			"replay_rejected":          replayStatus == http.StatusConflict,
			"workbench_remains_locked": true,
		},
		"limits": []string{
			"This is automated synthetic API/runtime evidence, not rendered UI acceptance.",
			"Closing and reopening the Go runtime with the same temporary SQLite roots does not qualify the installed Windows service boundary.",
			"The synthetic UV assertion does not qualify Windows Hello, FIDO presence, or real owner verification.",
			"No PayPal or other provider endpoint was contacted; provider writes remain unqualified.",
		},
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("encode owner workflow evidence: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create owner workflow evidence directory: %v", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatalf("write owner workflow evidence: %v", err)
	}
}

func ownerWorkflowRequest(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded := ""
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal owner workflow request: %v", err)
		}
		encoded = string(data)
	}
	request := authenticatedPackagedRequest(method, path, encoded)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func jsonFieldIs(t *testing.T, data []byte, field string, expected any) bool {
	t.Helper()
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatalf("decode JSON field %q: %v; body=%s", field, err, data)
	}
	value, ok := object[field]
	if !ok {
		return false
	}
	var decoded any
	if err := json.Unmarshal(value, &decoded); err != nil {
		t.Fatalf("decode JSON field %q value: %v", field, err)
	}
	want, err := json.Marshal(expected)
	if err != nil {
		t.Fatalf("marshal expected JSON field %q: %v", field, err)
	}
	var expectedValue any
	if err := json.Unmarshal(want, &expectedValue); err != nil {
		t.Fatalf("decode expected JSON field %q: %v", field, err)
	}
	return reflect.DeepEqual(decoded, expectedValue)
}

type syntheticWebAuthnAuthenticator struct {
	privateKey   *ecdsa.PrivateKey
	credentialID []byte
	counter      uint32
}

type syntheticWebAuthnUser struct{ id []byte }

func (u syntheticWebAuthnUser) WebAuthnID() []byte                          { return append([]byte(nil), u.id...) }
func (syntheticWebAuthnUser) WebAuthnName() string                          { return "Synthetic BHG owner" }
func (syntheticWebAuthnUser) WebAuthnDisplayName() string                   { return "Synthetic BHG owner" }
func (syntheticWebAuthnUser) WebAuthnCredentials() []webauthnlib.Credential { return nil }

func newSyntheticWebAuthnAuthenticator() (*syntheticWebAuthnAuthenticator, error) {
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	credentialID := make([]byte, 32)
	if _, err := rand.Read(credentialID); err != nil {
		return nil, err
	}
	return &syntheticWebAuthnAuthenticator{privateKey: privateKey, credentialID: credentialID}, nil
}

func (a *syntheticWebAuthnAuthenticator) registrationResponse(rpID, origin, challenge string) ([]byte, error) {
	clientData, err := json.Marshal(map[string]any{
		"type": "webauthn.create", "challenge": challenge, "origin": origin, "crossOrigin": false,
	})
	if err != nil {
		return nil, err
	}
	publicKey, err := cbor.Marshal(map[int]any{
		1: 2, 3: -7, -1: 1,
		-2: a.privateKey.PublicKey.X.FillBytes(make([]byte, 32)),
		-3: a.privateKey.PublicKey.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		return nil, err
	}
	authenticatorData := webAuthnAuthenticatorData(rpID, 0x45, 0)
	attestedCredentialData := append(authenticatorData, make([]byte, 16)...)
	attestedCredentialData = append(attestedCredentialData, byte(len(a.credentialID)>>8), byte(len(a.credentialID)))
	attestedCredentialData = append(attestedCredentialData, a.credentialID...)
	attestedCredentialData = append(attestedCredentialData, publicKey...)
	attestationObject, err := cbor.Marshal(map[string]any{
		"fmt": "none", "attStmt": map[string]any{}, "authData": attestedCredentialData,
	})
	if err != nil {
		return nil, err
	}
	encodedID := base64.RawURLEncoding.EncodeToString(a.credentialID)
	return json.Marshal(map[string]any{
		"id": encodedID, "rawId": encodedID, "type": "public-key", "authenticatorAttachment": "platform",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attestationObject),
			"transports":        []string{"internal"},
		},
		"clientExtensionResults": map[string]any{},
	})
}

func (a *syntheticWebAuthnAuthenticator) assertionResponse(rpID, origin, challenge string, userHandle []byte) ([]byte, error) {
	clientData, err := json.Marshal(map[string]any{
		"type": "webauthn.get", "challenge": challenge, "origin": origin, "crossOrigin": false,
	})
	if err != nil {
		return nil, err
	}
	a.counter++
	authenticatorData := webAuthnAuthenticatorData(rpID, 0x05, a.counter)
	clientDataHash := sha256.Sum256(clientData)
	signedData := append(append([]byte(nil), authenticatorData...), clientDataHash[:]...)
	digest := sha256.Sum256(signedData)
	r, s, err := ecdsa.Sign(rand.Reader, a.privateKey, digest[:])
	if err != nil {
		return nil, err
	}
	signature, err := asn1.Marshal(struct {
		R *big.Int
		S *big.Int
	}{R: r, S: s})
	if err != nil {
		return nil, err
	}
	encodedID := base64.RawURLEncoding.EncodeToString(a.credentialID)
	return json.Marshal(map[string]any{
		"id": encodedID, "rawId": encodedID, "type": "public-key", "authenticatorAttachment": "platform",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authenticatorData),
			"signature":         base64.RawURLEncoding.EncodeToString(signature),
			"userHandle":        base64.RawURLEncoding.EncodeToString(userHandle),
		},
		"clientExtensionResults": map[string]any{},
	})
}

func webAuthnAuthenticatorData(rpID string, flags byte, counter uint32) []byte {
	data := make([]byte, 37)
	rpIDHash := sha256.Sum256([]byte(rpID))
	copy(data[:32], rpIDHash[:])
	data[32] = flags
	binary.BigEndian.PutUint32(data[33:], counter)
	return data
}
