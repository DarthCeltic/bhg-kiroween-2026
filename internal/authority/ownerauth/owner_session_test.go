package ownerauth

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"
)

func TestOwnerSessionUsesFreshFixedWebAuthnActionAndCannotApproveMutation(t *testing.T) {
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ctx := context.Background()

	options, session := completeTestOwnerSession(t, manager, authenticator)
	if options.Action != ownerSessionEstablishmentAction() {
		t.Fatalf("BeginOwnerSession().Action = %+v, want fixed session-establishment action", options.Action)
	}
	if options.Options.Response.UserVerification != protocol.VerificationRequired {
		t.Fatalf("BeginOwnerSession() user verification = %q, want required", options.Options.Response.UserVerification)
	}
	if !json.Valid(options.Payload) || !json.Valid(options.Evidence) || string(options.Payload) != ownerSessionPayload || string(options.Evidence) != ownerSessionEvidence {
		t.Fatalf("BeginOwnerSession() payload/evidence = (%s, %s), want fixed owner-session action details", options.Payload, options.Evidence)
	}
	if options.Options.Response.Challenge.String() == "" || options.CeremonyID == "" {
		t.Fatalf("BeginOwnerSession() = %+v, want a fresh nonempty ceremony challenge", options)
	}
	if session.OwnerID() != ownerIDForHandle(manager.userID) || !strings.HasPrefix(session.OwnerID(), "bhg-owner:") {
		t.Fatalf("OwnerSession.OwnerID() = %q, want service-derived opaque owner ID", session.OwnerID())
	}
	decodedID, err := base64.RawURLEncoding.DecodeString(session.SessionID())
	if err != nil || len(decodedID) != ownerSessionIDBytes || !validOwnerSessionID(session.SessionID()) {
		t.Fatalf("OwnerSession.SessionID() = %q, decoded bytes %d, error %v; want 32-byte URL-safe random ID", session.SessionID(), len(decodedID), err)
	}
	if session.IssuedAt().IsZero() || session.ExpiresAt().Sub(session.IssuedAt()) != ownerSessionLifetime {
		t.Fatalf("OwnerSession times = (%s, %s), want exact short lifetime %s", session.IssuedAt(), session.ExpiresAt(), ownerSessionLifetime)
	}
	if err := manager.ValidateOwnerSession(ctx, session.OwnerID(), session.SessionID()); err != nil {
		t.Fatalf("ValidateOwnerSession(valid) error = %v, want nil", err)
	}
	resolved, err := manager.ResolveOwnerSession(ctx, session.SessionID())
	if err != nil {
		t.Fatalf("ResolveOwnerSession(valid bearer) error = %v, want nil", err)
	}
	if resolved.OwnerID() != session.OwnerID() || resolved.SessionID() != session.SessionID() ||
		!resolved.IssuedAt().Equal(session.IssuedAt()) || !resolved.ExpiresAt().Equal(session.ExpiresAt()) {
		t.Fatalf("ResolveOwnerSession() = %s, want manager-held owner and exact session timestamps", resolved)
	}

	// A session is not a VerifiedOwnerAction. Even when a separate exact action
	// challenge exists, the bearer session cannot be submitted as its WebAuthn
	// assertion.
	protected, err := manager.BeginOwnerAction(ctx, testOwnerAction())
	if err != nil {
		t.Fatalf("BeginOwnerAction(test action): %v", err)
	}
	if _, err := manager.VerifyOwnerAction(ctx, protected.CeremonyID, testOwnerAction(), []byte(session.SessionID())); !errors.Is(err, ErrOwnerActionRejected) {
		t.Fatalf("VerifyOwnerAction(session ID as assertion) error = %v, want action rejection", err)
	}

	encodedSession, err := json.Marshal(session)
	if err != nil {
		t.Fatalf("json.Marshal(OwnerSession): %v", err)
	}
	if bytes.Contains(encodedSession, []byte(session.SessionID())) || bytes.Contains(encodedSession, []byte(session.OwnerID())) {
		t.Fatalf("JSON unexpectedly exposes session/owner identifiers: %s", encodedSession)
	}
	if string(encodedSession) != "{}" {
		t.Fatalf("JSON serialization of opaque OwnerSession = %s, want no fields", encodedSession)
	}
	if formatted := fmt.Sprintf("%+v", session); strings.Contains(formatted, session.SessionID()) {
		t.Fatalf("formatted OwnerSession leaks its bearer ID: %s", formatted)
	}
}

func TestOwnerSessionRejectsWrongOwnerForgedAndUnknownIDs(t *testing.T) {
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ctx := context.Background()
	_, session := completeTestOwnerSession(t, manager, authenticator)

	if err := manager.ValidateOwnerSession(ctx, "bhg-owner:"+strings.Repeat("0", 64), session.SessionID()); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ValidateOwnerSession(wrong owner) error = %v, want rejected", err)
	}
	if err := manager.ValidateOwnerSession(ctx, session.OwnerID(), "forged"); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ValidateOwnerSession(malformed ID) error = %v, want rejected", err)
	}
	if _, err := manager.ResolveOwnerSession(ctx, "forged"); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ResolveOwnerSession(malformed ID) error = %v, want rejected", err)
	}
	unknown := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x5a}, ownerSessionIDBytes))
	if err := manager.ValidateOwnerSession(ctx, session.OwnerID(), unknown); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ValidateOwnerSession(well-formed unknown ID) error = %v, want rejected", err)
	}
	if _, err := manager.ResolveOwnerSession(ctx, unknown); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ResolveOwnerSession(well-formed unknown ID) error = %v, want rejected", err)
	}
	if err := manager.RevokeOwnerSession(ctx, "bhg-owner:"+strings.Repeat("0", 64), session.SessionID()); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("RevokeOwnerSession(wrong owner) error = %v, want rejected", err)
	}
	if err := manager.ValidateOwnerSession(ctx, session.OwnerID(), session.SessionID()); err != nil {
		t.Fatalf("wrong-owner attempts invalidated legitimate session: %v", err)
	}
}

func TestOwnerSessionExpiryFailsClosedAndRemovesExpiredState(t *testing.T) {
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ctx := context.Background()
	_, session := completeTestOwnerSession(t, manager, authenticator)

	// This is an internal state-seeded component test; the accepted session was
	// created through real WebAuthn assertion verification above.
	manager.mu.Lock()
	state := manager.ownerSessions[session.SessionID()]
	state.expiresAt = time.Now().Add(-time.Second)
	manager.ownerSessions[session.SessionID()] = state
	manager.mu.Unlock()

	if _, err := manager.ResolveOwnerSession(ctx, session.SessionID()); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ResolveOwnerSession(expired) error = %v, want rejected", err)
	}
	manager.mu.Lock()
	_, remains := manager.ownerSessions[session.SessionID()]
	manager.mu.Unlock()
	if remains {
		t.Fatal("expired owner session remained in the in-memory session map")
	}
}

func TestOwnerSessionRevocationInvalidatesExactSession(t *testing.T) {
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ctx := context.Background()
	_, session := completeTestOwnerSession(t, manager, authenticator)

	if err := manager.RevokeOwnerSession(ctx, session.OwnerID(), session.SessionID()); err != nil {
		t.Fatalf("RevokeOwnerSession(exact session) error = %v, want nil", err)
	}
	if err := manager.ValidateOwnerSession(ctx, session.OwnerID(), session.SessionID()); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ValidateOwnerSession(revoked) error = %v, want rejected", err)
	}
	if _, err := manager.ResolveOwnerSession(ctx, session.SessionID()); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ResolveOwnerSession(revoked) error = %v, want rejected", err)
	}
	if err := manager.RevokeOwnerSession(ctx, session.OwnerID(), session.SessionID()); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("RevokeOwnerSession(replay) error = %v, want rejected", err)
	}
}

func TestOwnerSessionCommitLeaseOrdersRevocation(t *testing.T) {
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	_, session := completeTestOwnerSession(t, manager, authenticator)
	ctx := context.Background()
	commitStarted, releaseCommit, commitDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	defer func() {
		select {
		case <-releaseCommit:
		default:
			close(releaseCommit)
		}
	}()
	go func() {
		commitDone <- manager.WithValidOwnerSession(ctx, session.OwnerID(), session.SessionID(), func() error {
			close(commitStarted)
			<-releaseCommit
			return nil
		})
	}()
	select {
	case <-commitStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("owner session commit lease did not begin")
	}
	revokeStarted, revokeDone := make(chan struct{}), make(chan error, 1)
	go func() {
		close(revokeStarted)
		revokeDone <- manager.RevokeOwnerSession(ctx, session.OwnerID(), session.SessionID())
	}()
	<-revokeStarted
	select {
	case err := <-revokeDone:
		t.Fatalf("revocation completed before leased commit: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(releaseCommit)
	if err := <-commitDone; err != nil {
		t.Fatalf("commit-wins lease = %v", err)
	}
	if err := <-revokeDone; err != nil {
		t.Fatalf("revocation after commit = %v", err)
	}
	called := false
	if err := manager.WithValidOwnerSession(ctx, session.OwnerID(), session.SessionID(), func() error {
		called = true
		return nil
	}); !errors.Is(err, ErrOwnerSessionRejected) || called {
		t.Fatalf("revocation-wins lease = %v, called=%t; want rejection before callback", err, called)
	}
}

func TestOwnerSessionAssertionIsSingleUse(t *testing.T) {
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ctx := context.Background()
	options, err := manager.BeginOwnerSession(ctx)
	if err != nil {
		t.Fatalf("BeginOwnerSession(): %v", err)
	}
	assertion := authenticator.assertion(t, manager, options.Action, options.Options.Response.Challenge.String(), 1)
	session, err := manager.CompleteOwnerSession(ctx, options.CeremonyID, assertion)
	if err != nil {
		t.Fatalf("CompleteOwnerSession(first use): %v", err)
	}
	if _, err := manager.CompleteOwnerSession(ctx, options.CeremonyID, assertion); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("CompleteOwnerSession(replay) error = %v, want rejection", err)
	}
	if err := manager.ValidateOwnerSession(ctx, session.OwnerID(), session.SessionID()); err != nil {
		t.Fatalf("ValidateOwnerSession(after replay attempt) error = %v, want original session still valid", err)
	}
}

func TestOwnerSessionRejectsAssertionBoundToDifferentAction(t *testing.T) {
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ctx := context.Background()
	otherAction := testOwnerAction()
	options, err := manager.BeginOwnerAction(ctx, otherAction)
	if err != nil {
		t.Fatalf("BeginOwnerAction(other action): %v", err)
	}
	assertion := authenticator.assertion(t, manager, otherAction, options.Options.Response.Challenge.String(), 1)
	if _, err := manager.CompleteOwnerSession(ctx, options.CeremonyID, assertion); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("CompleteOwnerSession(other-action assertion) error = %v, want rejection", err)
	}
	manager.mu.Lock()
	count := len(manager.ownerSessions)
	manager.mu.Unlock()
	if count != 0 {
		t.Fatalf("owner session count after mismatched-action assertion = %d, want 0", count)
	}
}

func TestOwnerSessionCloseAndRestartInvalidatesSessionsWithoutPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner-auth.db")
	manager, err := Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	_, session := completeTestOwnerSession(t, manager, authenticator)
	ownerID := session.OwnerID()
	sessionID := session.SessionID()

	var sessionTables int
	if err := manager.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name LIKE '%owner_session%'").Scan(&sessionTables); err != nil || sessionTables != 0 {
		t.Fatalf("owner-session table count = (%d, %v), want no session persistence table", sessionTables, err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("Manager.Close(): %v", err)
	}
	if err := manager.ValidateOwnerSession(context.Background(), ownerID, sessionID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ValidateOwnerSession(after Close) error = %v, want unavailable", err)
	}
	if _, err := manager.ResolveOwnerSession(context.Background(), sessionID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ResolveOwnerSession(after Close) error = %v, want unavailable", err)
	}

	databaseBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read closed owner database: %v", err)
	}
	if bytes.Contains(databaseBytes, []byte(sessionID)) {
		t.Fatal("closed owner database contains the in-memory session identifier")
	}

	reopened, err := Open(path, "bhg.local", "https://bhg.local")
	if err != nil {
		t.Fatalf("Open(%q) after close: %v", path, err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if got := ownerIDForHandle(reopened.userID); got != ownerID {
		t.Fatalf("service owner ID after reopen = %q, want stable ID %q", got, ownerID)
	}
	if err := reopened.ValidateOwnerSession(context.Background(), ownerID, sessionID); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ValidateOwnerSession(after restart) error = %v, want unknown/rejected", err)
	}
	if _, err := reopened.ResolveOwnerSession(context.Background(), sessionID); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ResolveOwnerSession(after restart) error = %v, want unknown/rejected", err)
	}
}

func TestOwnerSessionCredentialRecoveryRevokesAllSessions(t *testing.T) {
	manager := openTestManager(t)
	authenticator := seedVirtualOwnerAuthenticator(t, manager)
	ctx := context.Background()
	_, session := completeTestOwnerSession(t, manager, authenticator)

	recovery, err := manager.BeginCredentialRecovery(ctx)
	if err != nil {
		t.Fatalf("BeginCredentialRecovery(): %v", err)
	}
	assertion := authenticator.assertion(t, manager, recovery.Action, recovery.Options.Response.Challenge.String(), 2)
	if _, err := manager.CompleteCredentialRecovery(ctx, recovery.CeremonyID, assertion); err != nil {
		t.Fatalf("CompleteCredentialRecovery(virtual authenticator): %v", err)
	}
	if err := manager.ValidateOwnerSession(ctx, session.OwnerID(), session.SessionID()); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ValidateOwnerSession(after credential recovery) error = %v, want rejected", err)
	}
	if _, err := manager.ResolveOwnerSession(ctx, session.SessionID()); !errors.Is(err, ErrOwnerSessionRejected) {
		t.Fatalf("ResolveOwnerSession(after credential recovery) error = %v, want rejected", err)
	}
}

type virtualOwnerAuthenticator struct {
	credentialID []byte
	privateKey   *ecdsa.PrivateKey
}

func seedVirtualOwnerAuthenticator(t *testing.T, manager *Manager) virtualOwnerAuthenticator {
	t.Helper()
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate virtual authenticator P-256 key: %v", err)
	}
	credentialID := make([]byte, 32)
	if _, err := rand.Read(credentialID); err != nil {
		t.Fatalf("generate synthetic WebAuthn credential ID: %v", err)
	}
	publicKey, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{
			KeyType:   int64(webauthncose.EllipticKey),
			Algorithm: int64(webauthncose.AlgES256),
		},
		Curve:  int64(webauthncose.P256),
		XCoord: privateKey.X.FillBytes(make([]byte, 32)),
		YCoord: privateKey.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		t.Fatalf("encode virtual authenticator COSE public key: %v", err)
	}
	credential := &webauthn.Credential{
		ID: credentialID, PublicKey: publicKey,
		Authenticator: webauthn.Authenticator{SignCount: 0},
	}
	if err := manager.insertFirstCredential(context.Background(), credential, manager.userID); err != nil {
		t.Fatalf("seed synthetic virtual-authenticator credential: %v", err)
	}
	return virtualOwnerAuthenticator{credentialID: credentialID, privateKey: privateKey}
}

func completeTestOwnerSession(t *testing.T, manager *Manager, authenticator virtualOwnerAuthenticator) (ActionOptions, OwnerSession) {
	t.Helper()
	options, err := manager.BeginOwnerSession(context.Background())
	if err != nil {
		t.Fatalf("BeginOwnerSession(): %v", err)
	}
	assertion := authenticator.assertion(t, manager, options.Action, options.Options.Response.Challenge.String(), 1)
	session, err := manager.CompleteOwnerSession(context.Background(), options.CeremonyID, assertion)
	if err != nil {
		t.Fatalf("CompleteOwnerSession(real virtual-authenticator assertion): %v", err)
	}
	return options, session
}

func (a virtualOwnerAuthenticator) assertion(t *testing.T, manager *Manager, action authority.OwnerAction, challenge string, counter uint32) []byte {
	t.Helper()
	switch action.ActionID {
	case ownerSessionActionID, ownerCredentialRecoveryID, testOwnerAction().ActionID:
	default:
		// The helper signs any supplied challenge. This check prevents an
		// accidental future test from silently treating arbitrary real-user
		// material as a fixture action.
		t.Fatalf("virtual authenticator asked to sign an unexpected synthetic action: %+v", action)
	}
	clientData, err := json.Marshal(struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}{Type: "webauthn.get", Challenge: challenge, Origin: manager.origin, CrossOrigin: false})
	if err != nil {
		t.Fatalf("marshal virtual authenticator client data: %v", err)
	}
	rpHash := sha256.Sum256([]byte(manager.rpID))
	authenticatorData := make([]byte, 37)
	copy(authenticatorData[:32], rpHash[:])
	authenticatorData[32] = byte(protocol.FlagUserPresent | protocol.FlagUserVerified)
	binary.BigEndian.PutUint32(authenticatorData[33:37], counter)
	clientDataHash := sha256.Sum256(clientData)
	signedData := append(append([]byte(nil), authenticatorData...), clientDataHash[:]...)
	signedDataHash := sha256.Sum256(signedData)
	signature, err := ecdsa.SignASN1(rand.Reader, a.privateKey, signedDataHash[:])
	if err != nil {
		t.Fatalf("sign virtual authenticator assertion: %v", err)
	}
	encodedCredentialID := base64.RawURLEncoding.EncodeToString(a.credentialID)
	assertion, err := json.Marshal(map[string]any{
		"id":                      encodedCredentialID,
		"rawId":                   encodedCredentialID,
		"type":                    "public-key",
		"authenticatorAttachment": "platform",
		"clientExtensionResults":  map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authenticatorData),
			"signature":         base64.RawURLEncoding.EncodeToString(signature),
			"userHandle":        base64.RawURLEncoding.EncodeToString(manager.userID),
		},
	})
	if err != nil {
		t.Fatalf("marshal virtual authenticator assertion: %v", err)
	}
	return assertion
}
