//go:build bhg_synthetic_integration

package api

import (
	"context"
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
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/fxamacker/cbor/v2"
)

// This test connects the production ownerauth.Manager to the exact synthetic
// draft approval route. Its software authenticator is protocol-valid test
// data, not physical owner presence or installed-service qualification.
func TestSyntheticDraftApprovalUsesServiceWebAuthnManager(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "owner"), 0o700); err != nil {
		t.Fatalf("create synthetic owner store root: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "runtime-marker"), 0o700); err != nil {
		t.Fatalf("create synthetic runtime marker root: %v", err)
	}
	manager, err := ownerauth.Open(filepath.Join(root, "owner", "owner-auth.db"), "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("open service ownerauth manager: %v", err)
	}
	managerOpen := true
	t.Cleanup(func() {
		if managerOpen {
			_ = manager.Close()
		}
	})
	ledger, err := execution.OpenLedgerWithRuntimeMarkerRoot(filepath.Join(root, "database", "execution.db"), filepath.Join(root, "runtime-marker"))
	if err != nil {
		t.Fatalf("open synthetic execution ledger: %v", err)
	}
	ledgerOpen := true
	t.Cleanup(func() {
		if ledgerOpen {
			_ = ledger.Close()
		}
	})
	handler := newSyntheticSourceToResultHandler(evidence.NewStore(), ledger)
	installSyntheticDispatchReadinessFixtureForTest(t, handler)
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("synthetic source-to-result handler does not expose its API instance")
	}
	t.Cleanup(closeable.Close)
	closeable.api.ownerVerification = manager

	contractText := "Synthetic agreement: USD 75.25 per hour for two service hours."
	source, _, _ := importWorkflowEventAsSource(t, handler, contractText)
	span := createWorkflowSpan(t, handler, source.ID, len(contractText))
	assertion := acceptWorkflowAssertion(t, handler, evidence.AssertionInput{
		SpanID: span.ID, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", Value: "USD 75.25 per hour", ValidFrom: "2026-01-01", ValidUntil: "2027-01-01",
	})
	if imported := syncWorkflowSource(t, handler, source.ID, "pending"); imported.Source.SourceID != source.ID {
		t.Fatalf("syncWorkflowSource(%q, pending) = %+v, want the same synthetic source", source.ID, imported)
	}
	classification := classifyWorkflowSource(t, handler, source.ID, assertion)
	if classification.ProjectID != "project-synthetic" || classification.AgreementID != "agreement-synthetic" {
		t.Fatalf("classifyWorkflowSource(%q) = %+v, want exact synthetic project/agreement scope", source.ID, classification)
	}
	if extracted := completeWorkflowSourceExtraction(t, handler, source.ID); extracted.ExtractionState != "extracted" {
		t.Fatalf("completeWorkflowSourceExtraction(%q) = %q, want extracted", source.ID, extracted.ExtractionState)
	}
	if imported := syncWorkflowSource(t, handler, source.ID, "extracted"); imported.AssertionVersionsLinked != 1 {
		t.Fatalf("syncWorkflowSource(%q, extracted) linked %d assertions, want 1", source.ID, imported.AssertionVersionsLinked)
	}
	draft := validPreviewRequest(assertion)
	preview := previewWorkflowDraft(t, handler, draft)
	if preview.CanApprove || preview.Preview.PayloadSHA256 == "" || preview.Preview.CandidateOperationID == "" {
		t.Fatalf("previewWorkflowDraft(synthetic draft) = can_approve %t payload %q operation %q; want complete preview held behind approval gates", preview.CanApprove, preview.Preview.PayloadSHA256, preview.Preview.CandidateOperationID)
	}
	draft.OperationID = preview.Preview.CandidateOperationID
	reservation := apiJSON(t, handler, http.MethodPost, "/api/v1/execution/drafts/reserve", mustMarshalWorkflowJSON(t, invoiceDraftReservationRequest{
		Draft: draft, ExpectedPayloadSHA256: preview.Preview.PayloadSHA256, ExpectedAccountReference: preview.Preview.AccountReference, ExpectedEvidenceSHA256: preview.EvidenceSHA256, SyntheticOnlyConfirmed: true,
	}))
	if reservation.Code != http.StatusCreated {
		t.Fatalf("POST synthetic draft reservation = %d %s, want 201", reservation.Code, reservation.Body.String())
	}
	reviewResponse := apiJSON(t, handler, http.MethodPost,
		"/api/v1/execution/operations/"+draft.OperationID+"/draft-review", `{"confirm_sensitive_review":true}`)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("POST exact synthetic draft review = %d %s, want 200", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review execution.PayPalDraftReview
	if err := json.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode exact synthetic draft review: %v", err)
	}
	if review.OperationID != draft.OperationID || review.AuthorizationStatus != "pending" || review.ExecutionStatus != "draft" || !review.SyntheticOnlyConfirmed {
		t.Fatalf("saved draft review = %+v, want this pending synthetic draft", review)
	}
	storedReview, err := ledger.LoadSyntheticPayPalDraftReview(context.Background(), draft.OperationID)
	if err != nil {
		t.Fatalf("load exact owner action from the persisted draft review: %v", err)
	}
	if string(storedReview.Payload) != string(review.Payload) || storedReview.EvidenceSHA256 != review.EvidenceSHA256 {
		t.Fatalf("persisted draft review differs from the UI response: payload_match=%t evidence_digest=%q/%q", string(storedReview.Payload) == string(review.Payload), storedReview.EvidenceSHA256, review.EvidenceSHA256)
	}
	boundAction, err := storedReview.OwnerAction()
	if err != nil {
		t.Fatalf("PayPalDraftReview.OwnerAction(%q) error = %v, want exact action", draft.OperationID, err)
	}

	authenticator, err := newDraftApprovalProtocolAuthenticator()
	if err != nil {
		t.Fatalf("create synthetic WebAuthn authenticator: %v", err)
	}
	enrollmentOptions := apiJSON(t, handler, http.MethodPost, "/api/v1/owner-verification/enrollment/options", `{}`)
	if enrollmentOptions.Code != http.StatusOK {
		t.Fatalf("POST service enrollment options = %d %s, want 200", enrollmentOptions.Code, enrollmentOptions.Body.String())
	}
	var registration ownerauth.RegistrationOptions
	if err := json.Unmarshal(enrollmentOptions.Body.Bytes(), &registration); err != nil {
		t.Fatalf("decode service enrollment options: %v", err)
	}
	encodedUserID, ok := registration.Options.Response.User.ID.(string)
	if !ok {
		t.Fatalf("registration user ID type = %T, want base64url string", registration.Options.Response.User.ID)
	}
	userID, err := base64.RawURLEncoding.DecodeString(encodedUserID)
	if err != nil {
		t.Fatalf("decode service user ID: %v", err)
	}
	credential, err := authenticator.registrationResponse(registration.Options.Response.RelyingParty.ID, "https://bhg.local", registration.Options.Response.Challenge.String())
	if err != nil {
		t.Fatalf("build synthetic WebAuthn registration response: %v", err)
	}
	enrollmentComplete := apiJSON(t, handler, http.MethodPost, "/api/v1/owner-verification/enrollment/complete", mustMarshalWorkflowJSON(t, map[string]any{
		"ceremony_id": registration.CeremonyID, "credential": json.RawMessage(credential),
	}))
	if enrollmentComplete.Code != http.StatusOK {
		t.Fatalf("POST service enrollment completion = %d %s, want 200", enrollmentComplete.Code, enrollmentComplete.Body.String())
	}

	approvalPath := "/api/v1/execution/operations/" + draft.OperationID + "/approval"
	optionsResponse := apiJSON(t, handler, http.MethodPost, approvalPath+"/options", `{"confirm_exact_action":true}`)
	if optionsResponse.Code != http.StatusCreated {
		t.Fatalf("POST exact draft approval options = %d %s, want 201", optionsResponse.Code, optionsResponse.Body.String())
	}
	var actionOptions ownerauth.ActionOptions
	if err := json.Unmarshal(optionsResponse.Body.Bytes(), &actionOptions); err != nil {
		t.Fatalf("decode exact draft owner action options: %v", err)
	}
	if actionOptions.Action != boundAction || actionOptions.ActionSHA256 == "" || actionOptions.Options == nil ||
		actionOptions.Options.Response.UserVerification != "required" || string(actionOptions.Payload) != string(review.Payload) {
		t.Fatalf("owner approval options = %+v, want exact saved action/payload and UV-required challenge", actionOptions)
	}
	computedActionDigest, err := actionOptions.Action.DigestSHA256()
	if err != nil || computedActionDigest != actionOptions.ActionSHA256 {
		t.Fatalf("owner approval action digest = %q (error %v), want service challenge digest %q", computedActionDigest, err, actionOptions.ActionSHA256)
	}
	assertionResponse, err := authenticator.assertionResponse(registration.Options.Response.RelyingParty.ID, "https://bhg.local",
		actionOptions.Options.Response.Challenge.String(), userID)
	if err != nil {
		t.Fatalf("build synthetic exact-draft assertion: %v", err)
	}
	completeRequest := mustMarshalWorkflowJSON(t, map[string]any{
		"ceremony_id": actionOptions.CeremonyID, "assertion": json.RawMessage(assertionResponse),
	})
	approvalResponse := apiJSON(t, handler, http.MethodPost, approvalPath+"/complete", completeRequest)
	if approvalResponse.Code != http.StatusCreated {
		t.Fatalf("POST exact draft approval completion = %d %s, want 201", approvalResponse.Code, approvalResponse.Body.String())
	}
	var receipt execution.PayPalDraftApprovalReceipt
	if err := json.Unmarshal(approvalResponse.Body.Bytes(), &receipt); err != nil {
		t.Fatalf("decode durable draft approval receipt: %v", err)
	}
	if receipt.OperationID != draft.OperationID || receipt.ApprovalID == "" || receipt.Authorization != "approved" ||
		receipt.Execution != "pending" || receipt.ProviderContacted || receipt.DispatchReadiness.ProviderWritesEnabled ||
		receipt.DispatchReadiness.TrustedEvaluatorsConnected || len(receipt.DispatchReadiness.Gates) != 6 {
		t.Fatalf("durable draft approval receipt = %+v; want exact pending synthetic approval with writes off and no provider contact", receipt)
	}
	for _, gate := range receipt.DispatchReadiness.Gates {
		if gate.Status == "qualified" {
			t.Errorf("synthetic owner proof unexpectedly qualified execution ledger gate %q", gate.Code)
		}
	}

	verificationResponse := apiJSON(t, handler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	var verification executionReceiptVerificationResponse
	if verificationResponse.Code != http.StatusOK || json.Unmarshal(verificationResponse.Body.Bytes(), &verification) != nil ||
		!verification.Verified || verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 0 {
		t.Fatalf("GET receipt verification = %d %+v %s; want one verified durable approval and no provider receipt", verificationResponse.Code, verification, verificationResponse.Body.String())
	}
	identity, ok := closeable.api.paypalIdentity.(*syntheticSourceToResultIdentity)
	if !ok {
		t.Fatalf("approval adapter type = %T, want synthetic source-to-result identity", closeable.api.paypalIdentity)
	}
	if identity.lastApprovalOperationID != draft.OperationID || identity.lastApprovalID != receipt.ApprovalID || identity.lastApprovalNonce == "" {
		t.Fatalf("approval adapter state = (%T, %q, %q, nonce=%t), want one approval for operation %q", closeable.api.paypalIdentity, identity.lastApprovalOperationID, identity.lastApprovalID, identity.lastApprovalNonce != "", draft.OperationID)
	}

	// A replay cannot turn the already-approved draft into another approval.
	replayResponse := apiJSON(t, handler, http.MethodPost, approvalPath+"/complete", completeRequest)
	if replayResponse.Code != http.StatusConflict {
		t.Fatalf("POST replayed exact draft approval = %d %s, want 409", replayResponse.Code, replayResponse.Body.String())
	}
	verificationResponse = apiJSON(t, handler, http.MethodGet, "/api/v1/execution/receipts/verify", "")
	if verificationResponse.Code != http.StatusOK || json.Unmarshal(verificationResponse.Body.Bytes(), &verification) != nil ||
		!verification.Verified || verification.ApprovalsChecked != 1 || verification.ReceiptsChecked != 0 {
		t.Fatalf("GET receipt verification after replay = %d %+v %s; want original single approval preserved", verificationResponse.Code, verification, verificationResponse.Body.String())
	}
	writeSyntheticDraftApprovalEvidence(t, source, assertion, draft, preview.Preview.PayloadSHA256, review,
		actionOptions, receipt, replayResponse.Code)
}

func writeSyntheticDraftApprovalEvidence(
	t *testing.T,
	source evidence.Source,
	assertion evidence.Assertion,
	draft invoiceDraftPreviewRequest,
	draftPayloadSHA256 string,
	review execution.PayPalDraftReview,
	action ownerauth.ActionOptions,
	receipt execution.PayPalDraftApprovalReceipt,
	replayStatus int,
) {
	t.Helper()
	path := os.Getenv("BHG_SYNTHETIC_DRAFT_APPROVAL_EVIDENCE")
	if path == "" {
		return
	}
	assertionBytes, err := json.Marshal(assertion)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic assertion) error = %v", err)
	}
	draftBytes, err := json.Marshal(draft)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic draft) error = %v", err)
	}
	assertionDigest := sha256.Sum256(assertionBytes)
	draftDigest := sha256.Sum256(draftBytes)
	revision := os.Getenv("BHG_SYNTHETIC_DRAFT_APPROVAL_REVISION")
	if revision == "" {
		revision = "unavailable"
	}
	type gateEvidence struct {
		Code   string `json:"code"`
		Status string `json:"status"`
	}
	gates := make([]gateEvidence, 0, len(receipt.DispatchReadiness.Gates))
	for _, gate := range receipt.DispatchReadiness.Gates {
		gates = append(gates, gateEvidence{Code: gate.Code, Status: gate.Status})
	}
	report := map[string]any{
		"schema_version": 1,
		"scenario":       "synthetic_paypal_draft_owner_approval",
		"commit_sha":     revision,
		"platform":       runtime.GOOS + "/" + runtime.GOARCH,
		"recorded_at":    time.Now().UTC().Format(time.RFC3339Nano),
		"synthetic_only": true,
		"source": map[string]any{
			"source_id": source.ID,
			"sha256":    source.SHA256,
		},
		"assertion": map[string]any{
			"assertion_id": assertion.ID,
			"version":      assertion.Version,
			"sha256":       hex.EncodeToString(assertionDigest[:]),
		},
		"draft": map[string]any{
			"operation_id":        draft.OperationID,
			"sha256":              hex.EncodeToString(draftDigest[:]),
			"payload_sha256":      draftPayloadSHA256,
			"evidence_sha256":     review.EvidenceSHA256,
			"reviewed_as_pending": review.AuthorizationStatus == "pending" && review.ExecutionStatus == "draft",
		},
		"owner_action": map[string]any{
			"action_id":       action.Action.ActionID,
			"action_sha256":   action.ActionSHA256,
			"payload_sha256":  action.Action.PayloadSHA256,
			"evidence_sha256": action.Action.EvidenceSHA256,
		},
		"approval": map[string]any{
			"receipt_id":           receipt.ApprovalID,
			"authorization_status": receipt.Authorization,
			"execution_status":     receipt.Execution,
			"provider_contacted":   receipt.ProviderContacted,
		},
		"dispatch_gates": gates,
		"replay": map[string]any{
			"http_status": replayStatus,
			"rejected":    replayStatus == http.StatusConflict,
		},
		"provider_contacted": false,
		"limits": []string{
			"Synthetic software authenticator data; no physical owner presence or Windows Hello/FIDO ceremony was performed.",
			"Automated API/runtime test; rendered UI behavior was not exercised.",
			"The test does not exercise the installed package broker or LocalService boundary.",
			"The approval remains behind unqualified dispatch gates; no provider qualification or provider request occurred.",
		},
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("json.MarshalIndent(synthetic draft approval evidence) error = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("os.MkdirAll(synthetic draft approval evidence directory) error = %v", err)
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o600); err != nil {
		t.Fatalf("os.WriteFile(synthetic draft approval evidence) error = %v", err)
	}
}

type draftApprovalProtocolAuthenticator struct {
	privateKey   *ecdsa.PrivateKey
	credentialID []byte
	counter      uint32
}

func newDraftApprovalProtocolAuthenticator() (*draftApprovalProtocolAuthenticator, error) {
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	credentialID := make([]byte, 32)
	if _, err := rand.Read(credentialID); err != nil {
		return nil, err
	}
	return &draftApprovalProtocolAuthenticator{privateKey: privateKey, credentialID: credentialID}, nil
}

func (a *draftApprovalProtocolAuthenticator) registrationResponse(rpID, origin, challenge string) ([]byte, error) {
	clientData, err := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": challenge, "origin": origin, "crossOrigin": false})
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
	authenticatorData := draftApprovalAuthenticatorData(rpID, 0x45, 0)
	attestedCredentialData := append(authenticatorData, make([]byte, 16)...)
	attestedCredentialData = append(attestedCredentialData, byte(len(a.credentialID)>>8), byte(len(a.credentialID)))
	attestedCredentialData = append(attestedCredentialData, a.credentialID...)
	attestedCredentialData = append(attestedCredentialData, publicKey...)
	attestationObject, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": attestedCredentialData})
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

func (a *draftApprovalProtocolAuthenticator) assertionResponse(rpID, origin, challenge string, userHandle []byte) ([]byte, error) {
	clientData, err := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": challenge, "origin": origin, "crossOrigin": false})
	if err != nil {
		return nil, err
	}
	a.counter++
	authenticatorData := draftApprovalAuthenticatorData(rpID, 0x05, a.counter)
	clientDataHash := sha256.Sum256(clientData)
	signedData := append(append([]byte(nil), authenticatorData...), clientDataHash[:]...)
	digest := sha256.Sum256(signedData)
	r, s, err := ecdsa.Sign(rand.Reader, a.privateKey, digest[:])
	if err != nil {
		return nil, err
	}
	signature, err := asn1.Marshal(struct{ R, S *big.Int }{R: r, S: s})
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

func draftApprovalAuthenticatorData(rpID string, flags byte, counter uint32) []byte {
	data := make([]byte, 37)
	rpIDHash := sha256.Sum256([]byte(rpID))
	copy(data[:32], rpIDHash[:])
	data[32] = flags
	binary.BigEndian.PutUint32(data[33:], counter)
	return data
}
