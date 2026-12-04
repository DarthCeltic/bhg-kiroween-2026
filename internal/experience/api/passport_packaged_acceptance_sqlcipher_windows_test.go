//go:build windows && cgo && bhg_sqlcipher

package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"
	_ "modernc.org/sqlite"
)

const (
	passportPackageTestRPID   = "localhost"
	passportPackageTestOrigin = PackagedUIOrigin
)

// This composed test uses a generated software credential and an injected
// verified-package context only as test evidence. It does not represent a
// physical authenticator, Windows Hello, an installed package pipe, or owner
// acceptance. The Passport payload and SQLCipher store are synthetic only.
func TestPackagedSyntheticPassportAcceptanceRecoversCitationAfterSQLCipherServiceRestart(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-packaged-passport.sqlcipher")
	key := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, store)
	repository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(store)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(first) error = %v", err)
	}

	ownerAuthPath := filepath.Join(t.TempDir(), "synthetic-owner-auth.db")
	ownerManager, authenticator := openPassportPackageTestOwnerManager(t, ownerAuthPath, true)
	ownerSession, nextCounter := completePassportPackageTestOwnerSession(t, ownerManager, authenticator, 1)
	ownerID := ownerSession.OwnerID()
	if ownerID == "" {
		t.Fatal("test owner-session manager returned an empty service owner ID")
	}
	firstHandler := newPackagedPassportAcceptanceSQLCipherHandler(t, repository, ownerID, ownerManager)
	var firstRequests []string
	call := func(sessionID, method, path string, payload any) *httptest.ResponseRecorder {
		return packagedPassportAcceptanceSQLCipherCall(t, firstHandler, sessionID, method, path, payload, &firstRequests)
	}

	status := call("", http.MethodGet, passportRestartAcceptanceBasePath+"/status", nil)
	var statusValue passportRestartAcceptanceStatus
	if status.Code != http.StatusOK || json.Unmarshal(status.Body.Bytes(), &statusValue) != nil ||
		!statusValue.Available || !statusValue.OwnerSessionRequired || statusValue.DataClass != "fixed_synthetic_fixture" ||
		statusValue.Qualification != "synthetic_only_unqualified" {
		t.Fatalf("exact packaged acceptance status = %d %s; want available fixed fixture with unqualified status", status.Code, status.Body.String())
	}

	unauthorized := call("", http.MethodGet, passportRestartAcceptanceBasePath+"/readback", nil)
	if unauthorized.Code != http.StatusUnauthorized || strings.Contains(unauthorized.Body.String(), passportRestartAcceptanceSourceText) {
		t.Fatalf("packaged readback without owner session = %d %s; want denied without source disclosure", unauthorized.Code, unauthorized.Body.String())
	}
	ownerStatus := call(ownerSession.SessionID(), http.MethodGet, "/api/v1/owner-session/status", nil)
	if ownerStatus.Code != http.StatusOK || !strings.Contains(ownerStatus.Body.String(), `"verified":true`) {
		t.Fatalf("service owner-session status = %d %s; want current test session verified", ownerStatus.Code, ownerStatus.Body.String())
	}
	initial := call(ownerSession.SessionID(), http.MethodGet, passportRestartAcceptanceBasePath+"/readback", nil)
	var initialSnapshot passportRestartAcceptanceSnapshot
	if initial.Code != http.StatusOK || json.Unmarshal(initial.Body.Bytes(), &initialSnapshot) != nil ||
		initialSnapshot.Revision != 0 || len(initialSnapshot.Items) != 0 || initialSnapshot.VaultQualification != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("initial owner-session readback = %d %s; want empty unqualified candidate", initial.Code, initial.Body.String())
	}

	optionsResponse := call("", http.MethodPost, passportRestartAcceptanceBasePath+"/options", passportRestartAcceptanceOptionsRequest{ConfirmExactAction: true})
	var options ownerauth.ActionOptions
	if optionsResponse.Code != http.StatusCreated || json.Unmarshal(optionsResponse.Body.Bytes(), &options) != nil || options.CeremonyID == "" ||
		options.Action.ActionID != "bhg.synthetic.passport.restart.v1" || options.Action.Operation != "passport.synthetic_item.save" ||
		options.Action.AccountIdentity != ownerID || options.Payload == nil || options.Evidence == nil {
		t.Fatalf("reviewed fixed action options = %d %s; want exact service-owner action and citation evidence", optionsResponse.Code, optionsResponse.Body.String())
	}
	var actionPayload passportRestartAcceptancePayload
	var actionEvidence passportRestartAcceptanceEvidence
	if json.Unmarshal(options.Payload, &actionPayload) != nil || json.Unmarshal(options.Evidence, &actionEvidence) != nil ||
		actionPayload.Title != passportRestartAcceptanceTitle || actionPayload.StoreID != initialSnapshot.StoreID ||
		actionPayload.Provenance != passportRestartAcceptanceProvenance() ||
		actionEvidence.Provenance != passportRestartAcceptanceProvenance() ||
		!strings.Contains(string(options.Evidence), "synth-passport-message-001") {
		t.Fatalf("reviewed exact options payload/evidence = %s / %s; want fixed source-linked citation", options.Payload, options.Evidence)
	}

	assertion := authenticator.assertion(t, options.Action, options.Options.Response.Challenge.String(), nextCounter)
	nextCounter++
	completeBody, err := json.Marshal(passportRestartAcceptanceCompleteRequest{
		CeremonyID: options.CeremonyID, StoreID: actionPayload.StoreID, ExpectedRevision: 0,
		ConfirmExactAction: true, Assertion: json.RawMessage(assertion),
	})
	if err != nil {
		t.Fatalf("marshal synthetic exact completion request: %v", err)
	}
	completed := call("", http.MethodPost, passportRestartAcceptanceBasePath+"/complete", json.RawMessage(completeBody))
	var saved passportRestartAcceptanceResult
	if completed.Code != http.StatusCreated || json.Unmarshal(completed.Body.Bytes(), &saved) != nil ||
		saved.Snapshot.Revision != 1 || len(saved.Snapshot.Items) != 1 ||
		!matchesPassportRestartAcceptanceItem(saved.Snapshot.Items[0]) || saved.PassportActionID != options.Action.ActionID ||
		saved.Snapshot.Items[0].Versions[0].Provenance == nil ||
		*saved.Snapshot.Items[0].Versions[0].Provenance != passportRestartAcceptanceProvenance() ||
		saved.ActionEvidence.ActionSHA256 == "" || saved.ActionEvidence.CredentialSHA256 == "" ||
		saved.ActionEvidence.ChallengeID != options.CeremonyID || saved.ActionEvidence.VerifiedAt.IsZero() {
		t.Fatalf("fixed synthetic Passport completion = %d %s; want one saved item and exact source citation", completed.Code, completed.Body.String())
	}
	if strings.Contains(completed.Body.String(), passportRestartAcceptanceSourceText) || strings.Contains(completed.Body.String(), passportRestartAcceptanceMessageText) {
		t.Fatalf("completion response exposed source/message bytes: %s", completed.Body.String())
	}
	readAfterSave := call(ownerSession.SessionID(), http.MethodGet, passportRestartAcceptanceBasePath+"/readback", nil)
	var savedReadback passportRestartAcceptanceSnapshot
	if readAfterSave.Code != http.StatusOK || json.Unmarshal(readAfterSave.Body.Bytes(), &savedReadback) != nil ||
		savedReadback.Revision != saved.Snapshot.Revision || len(savedReadback.Items) != 1 ||
		savedReadback.Items[0].ID != saved.Snapshot.Items[0].ID ||
		!matchesPassportRestartAcceptanceItem(savedReadback.Items[0]) {
		t.Fatalf("readback after save = %d %s; want exact saved item/citation", readAfterSave.Code, readAfterSave.Body.String())
	}
	completeRoute := "POST " + passportRestartAcceptanceBasePath + "/complete"
	completeCount := 0
	for _, request := range firstRequests {
		if request == completeRoute {
			completeCount++
		}
	}
	if completeCount != 1 {
		t.Fatalf("initial fixed-item completion request count = %d; want exactly one (%v)", completeCount, firstRequests)
	}

	firstHandler.Close()
	if err := ownerManager.Close(); err != nil {
		t.Fatalf("close first owner-session manager: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first SQLCipher Passport store: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x72}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	reopenedRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(reopenedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(reopened) error = %v", err)
	}
	reopenedManager, _ := openPassportPackageTestOwnerManager(t, ownerAuthPath, false)
	defer func() {
		if err := reopenedManager.Close(); err != nil {
			t.Errorf("close reopened owner-session manager: %v", err)
		}
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened SQLCipher Passport store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	if reopenedSessionStatus, err := reopenedManager.Status(ctx); err != nil || !reopenedSessionStatus.Enrolled {
		t.Fatalf("owner-auth credential status after restart = %+v, error %v; want persisted synthetic test credential", reopenedSessionStatus, err)
	}
	reopenedSession, _ := completePassportPackageTestOwnerSession(t, reopenedManager, authenticator, nextCounter)
	if reopenedSession.OwnerID() != ownerID || reopenedSession.SessionID() == ownerSession.SessionID() {
		t.Fatal("restart must preserve the service owner identity and issue a new in-memory owner session")
	}
	reopenedHandler := newPackagedPassportAcceptanceSQLCipherHandler(t, reopenedRepository, ownerID, reopenedManager)
	var reopenedRequests []string
	reopenedCall := func(sessionID, method, path string, payload any) *httptest.ResponseRecorder {
		return packagedPassportAcceptanceSQLCipherCall(t, reopenedHandler, sessionID, method, path, payload, &reopenedRequests)
	}
	restartedOldOwnerStatus := reopenedCall(ownerSession.SessionID(), http.MethodGet, "/api/v1/owner-session/status", nil)
	if restartedOldOwnerStatus.Code != http.StatusOK || !strings.Contains(restartedOldOwnerStatus.Body.String(), `"verified":false`) {
		t.Fatalf("old owner session status after service restart = %d %s; want expired in-memory session", restartedOldOwnerStatus.Code, restartedOldOwnerStatus.Body.String())
	}
	oldSessionReadback := reopenedCall(ownerSession.SessionID(), http.MethodGet, passportRestartAcceptanceBasePath+"/readback", nil)
	if oldSessionReadback.Code != http.StatusUnauthorized || strings.Contains(oldSessionReadback.Body.String(), passportRestartAcceptanceSourceText) {
		t.Fatalf("old owner-session readback after restart = %d %s; want denial before citation access", oldSessionReadback.Code, oldSessionReadback.Body.String())
	}
	restartedStatus := reopenedCall("", http.MethodGet, passportRestartAcceptanceBasePath+"/status", nil)
	if restartedStatus.Code != http.StatusOK || !strings.Contains(restartedStatus.Body.String(), `"qualification":"synthetic_only_unqualified"`) {
		t.Fatalf("packaged status after store/service restart = %d %s; want fixture still unqualified", restartedStatus.Code, restartedStatus.Body.String())
	}
	// The pinned candidate is attached only to the fixed package-bound route.
	// General Gmail, Passport-personal, and process-session Continuity routes
	// remain locked by the unqualified service boundary, even with a fresh
	// synthetic owner-session cookie.
	genericRouteRequests := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/gmail/sources?limit=100"},
		{http.MethodGet, "/api/v1/passport/data/status"},
		{http.MethodGet, "/api/v1/passport/context/items"},
		{http.MethodGet, "/api/v1/continuity/items"},
		{http.MethodPost, "/api/v1/passport/context/gmail/synthetic-source/synthetic-message"},
		{http.MethodPost, "/api/v1/continuity/items"},
	}
	var genericRequests []string
	for _, request := range genericRouteRequests {
		response := packagedPassportAcceptanceSQLCipherCall(t, reopenedHandler, reopenedSession.SessionID(), request.method, request.path, nil, &genericRequests)
		if response.Code != http.StatusConflict || strings.Contains(response.Body.String(), passportRestartAcceptanceSourceText) ||
			strings.Contains(response.Body.String(), passportRestartAcceptanceMessageText) {
			t.Fatalf("unqualified generic route %s %s = %d %s; want locked without fixed-item disclosure", request.method, request.path, response.Code, response.Body.String())
		}
	}
	if len(genericRequests) != len(genericRouteRequests) {
		t.Fatalf("generic locked-route requests = %v; want all %d probes", genericRequests, len(genericRouteRequests))
	}
	recovered := reopenedCall(reopenedSession.SessionID(), http.MethodGet, passportRestartAcceptanceBasePath+"/readback", nil)
	var recoveredSnapshot passportRestartAcceptanceSnapshot
	if recovered.Code != http.StatusOK || json.Unmarshal(recovered.Body.Bytes(), &recoveredSnapshot) != nil ||
		recoveredSnapshot.StoreID != saved.Snapshot.StoreID || recoveredSnapshot.Revision != saved.Snapshot.Revision ||
		len(recoveredSnapshot.Items) != 1 || recoveredSnapshot.Items[0].ID != saved.Snapshot.Items[0].ID ||
		!matchesPassportRestartAcceptanceItem(recoveredSnapshot.Items[0]) ||
		recoveredSnapshot.Items[0].Versions[0].Provenance == nil ||
		*recoveredSnapshot.Items[0].Versions[0].Provenance != passportRestartAcceptanceProvenance() ||
		recoveredSnapshot.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recoveredSnapshot.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate ||
		recoveredSnapshot.VaultQualification != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("exact packaged readback after service/store restart = %d %s; want same fixed item/citation and unqualified labels", recovered.Code, recovered.Body.String())
	}
	if strings.Contains(recovered.Body.String(), passportRestartAcceptanceSourceText) || strings.Contains(recovered.Body.String(), passportRestartAcceptanceMessageText) {
		t.Fatalf("restart readback exposed source/message bytes: %s", recovered.Body.String())
	}
	for _, request := range reopenedRequests {
		if !strings.HasPrefix(request, "GET ") {
			t.Fatalf("service recovery replayed a write after restart: %v", reopenedRequests)
		}
	}
	if len(reopenedRequests) != 4 {
		t.Fatalf("recovery requests after restart = %v; want old-session denial, package status, and one authorized GET", reopenedRequests)
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened Passport store status = %+v, error %v; want synthetic-only and real-data disabled", status, err)
	}
	reopenedHandler.Close()
}

func newPackagedPassportAcceptanceSQLCipherHandler(
	t *testing.T,
	repository agentcontext.ContinuityRepository,
	ownerID string,
	ownerManager *ownerauth.Manager,
) *closeableHandler {
	t.Helper()
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndQualificationAndOwnerActionAuthorizerAndOwnerVerification(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(),
		nil, nil, nil, nil, nil, nil, NewUnqualifiedWindowsServiceOwnerActionAuthorizer(), ownerManager,
		"127.0.0.1:8787", "http://127.0.0.1:5173", "http://127.0.0.1:5174",
	)
	if err != nil {
		t.Fatalf("construct packaged Passport API service: %v", err)
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatalf("packaged Passport handler type = %T; want closeable API handler", handler)
	}
	if err := ConfigurePassportRestartAcceptance(closeable, repository, ownerID, passportRestartAcceptanceTestPackageFamily); err != nil {
		closeable.Close()
		t.Fatalf("ConfigurePassportRestartAcceptance(): %v", err)
	}
	t.Cleanup(closeable.Close)
	return closeable
}

func packagedPassportAcceptanceSQLCipherCall(
	t *testing.T,
	handler http.Handler,
	sessionID, method, path string,
	payload any,
	requests *[]string,
) *httptest.ResponseRecorder {
	t.Helper()
	var encoded []byte
	if payload != nil {
		var err error
		encoded, err = json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal packaged Passport request: %v", err)
		}
	}
	if requests != nil {
		*requests = append(*requests, method+" "+path)
	}
	request := httptest.NewRequest(method, "http://127.0.0.1:8787"+path, bytes.NewReader(encoded))
	request = withPassportRestartAcceptancePackage(request, passportRestartAcceptanceTestPackageFamily)
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		request.Header.Set("Origin", "http://127.0.0.1:5173")
	}
	if sessionID != "" {
		request.AddCookie(&http.Cookie{Name: ownerSessionCookieName, Value: sessionID})
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

type passportPackageTestAuthenticator struct {
	credentialID []byte
	userID       []byte
	privateKey   *ecdsa.PrivateKey
	rpID         string
	origin       string
}

func openPassportPackageTestOwnerManager(t *testing.T, path string, seedCredential bool) (*ownerauth.Manager, passportPackageTestAuthenticator) {
	t.Helper()
	manager, err := ownerauth.Open(path, passportPackageTestRPID, passportPackageTestOrigin)
	if err != nil {
		t.Fatalf("open synthetic owner-auth manager: %v", err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	var userID []byte
	if seedCredential {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			_ = manager.Close()
			t.Fatalf("open synthetic owner-auth test database: %v", err)
		}
		if err := db.QueryRow("SELECT user_id FROM owner_authentication_user WHERE singleton=1").Scan(&userID); err != nil || len(userID) != 32 {
			_ = db.Close()
			_ = manager.Close()
			t.Fatalf("read service-generated owner handle = %d bytes, error %v; want one 32-byte test handle", len(userID), err)
		}
		privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			_ = db.Close()
			_ = manager.Close()
			t.Fatalf("generate synthetic software authenticator key: %v", err)
		}
		credentialID := make([]byte, 32)
		if _, err := rand.Read(credentialID); err != nil {
			_ = db.Close()
			_ = manager.Close()
			t.Fatalf("generate synthetic test credential ID: %v", err)
		}
		publicKey, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
			PublicKeyData: webauthncose.PublicKeyData{KeyType: int64(webauthncose.EllipticKey), Algorithm: int64(webauthncose.AlgES256)},
			Curve:         int64(webauthncose.P256),
			XCoord:        privateKey.X.FillBytes(make([]byte, 32)),
			YCoord:        privateKey.Y.FillBytes(make([]byte, 32)),
		})
		if err != nil {
			_ = db.Close()
			_ = manager.Close()
			t.Fatalf("encode synthetic test credential public key: %v", err)
		}
		credential := webauthn.Credential{
			ID: credentialID, PublicKey: publicKey,
			Authenticator: webauthn.Authenticator{SignCount: 0},
		}
		credentialJSON, err := json.Marshal(credential)
		if err != nil {
			_ = db.Close()
			_ = manager.Close()
			t.Fatalf("marshal synthetic test credential: %v", err)
		}
		createdAt := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := db.Exec(`INSERT INTO owner_webauthn_credentials
			(credential_id, user_id, credential_json, created_at_utc, updated_at_utc) VALUES (?, ?, ?, ?, ?)`,
			credentialID, userID, credentialJSON, createdAt, createdAt); err != nil {
			_ = db.Close()
			_ = manager.Close()
			t.Fatalf("seed generated test credential for actual owner-session manager: %v", err)
		}
		if err := db.Close(); err != nil {
			_ = manager.Close()
			t.Fatalf("close synthetic owner-auth test database: %v", err)
		}
		return manager, passportPackageTestAuthenticator{
			credentialID: credentialID, userID: userID, privateKey: privateKey,
			rpID: passportPackageTestRPID, origin: passportPackageTestOrigin,
		}
	}
	return manager, passportPackageTestAuthenticator{rpID: passportPackageTestRPID, origin: passportPackageTestOrigin}
}

func completePassportPackageTestOwnerSession(
	t *testing.T,
	manager *ownerauth.Manager,
	authenticator passportPackageTestAuthenticator,
	counter uint32,
) (ownerauth.OwnerSession, uint32) {
	t.Helper()
	options, err := manager.BeginOwnerSession(context.Background())
	if err != nil {
		t.Fatalf("BeginOwnerSession(test manager): %v", err)
	}
	assertion := authenticator.assertion(t, options.Action, options.Options.Response.Challenge.String(), counter)
	session, err := manager.CompleteOwnerSession(context.Background(), options.CeremonyID, assertion)
	if err != nil {
		t.Fatalf("CompleteOwnerSession(synthetic software assertion): %v", err)
	}
	return session, counter + 1
}

func (authenticator passportPackageTestAuthenticator) assertion(
	t *testing.T,
	action authority.OwnerAction,
	challenge string,
	counter uint32,
) []byte {
	t.Helper()
	if len(authenticator.credentialID) == 0 || len(authenticator.userID) != 32 || authenticator.privateKey == nil {
		t.Fatal("synthetic owner-session test authenticator is not initialized")
	}
	clientData, err := json.Marshal(struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}{Type: "webauthn.get", Challenge: challenge, Origin: authenticator.origin, CrossOrigin: false})
	if err != nil {
		t.Fatalf("marshal synthetic owner assertion client data: %v", err)
	}
	rpHash := sha256.Sum256([]byte(authenticator.rpID))
	authenticatorData := make([]byte, 37)
	copy(authenticatorData[:32], rpHash[:])
	authenticatorData[32] = byte(protocol.FlagUserPresent | protocol.FlagUserVerified)
	binary.BigEndian.PutUint32(authenticatorData[33:37], counter)
	clientDataHash := sha256.Sum256(clientData)
	signedData := append(append([]byte(nil), authenticatorData...), clientDataHash[:]...)
	signedDataHash := sha256.Sum256(signedData)
	signature, err := ecdsa.SignASN1(rand.Reader, authenticator.privateKey, signedDataHash[:])
	if err != nil {
		t.Fatalf("sign synthetic owner assertion for action %s: %v", action.ActionID, err)
	}
	credentialID := base64.RawURLEncoding.EncodeToString(authenticator.credentialID)
	assertion, err := json.Marshal(map[string]any{
		"id": credentialID, "rawId": credentialID, "type": "public-key",
		"clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authenticatorData),
			"signature":         base64.RawURLEncoding.EncodeToString(signature),
			"userHandle":        base64.RawURLEncoding.EncodeToString(authenticator.userID),
		},
	})
	if err != nil {
		t.Fatalf("marshal synthetic owner assertion: %v", err)
	}
	return assertion
}
