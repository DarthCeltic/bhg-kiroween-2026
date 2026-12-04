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

// This test uses a synthetic SQLCipher candidate and a generated software
// credential. It proves API behavior for an explicitly revoked in-memory
// owner session; it is not physical owner or installed-service acceptance.
func TestPackagedSyntheticPassportRevokedSessionRecoveryIsExactAndReadOnly(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "synthetic-passport-revoked-session.sqlcipher")
	key := bytes.Repeat([]byte{0x61}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	firstStore, firstConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, key, false)
	assertAPIPassportCandidateStatus(t, ctx, firstStore)
	repository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(firstStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(first) error = %v", err)
	}
	initial, err := repository.Snapshot(ctx)
	if err != nil {
		t.Fatalf("initial candidate snapshot: %v", err)
	}
	// Seed the fixed synthetic item directly so this test isolates package-bound
	// readback authorization; sibling coverage exercises the owner-reviewed save.
	savedItem, revision, err := repository.Create(ctx, initial.StoreID, initial.Revision, passportRestartAcceptanceInput())
	if err != nil || revision != 1 || !matchesPassportRestartAcceptanceItem(savedItem) {
		t.Fatalf("seed fixed synthetic Passport item = %+v revision %d error %v; want exact source-linked version 1", savedItem, revision, err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatalf("close first candidate store: %v", err)
	}
	if err := firstConnector.Close(); err != nil {
		t.Fatalf("close first SQLCipher connector: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x61}, sqlcipher.RequiredKeyBytes)
	defer clear(reopenKey)
	reopenedStore, reopenedConnector := openAPIPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	assertAPIPassportCandidateStatus(t, ctx, reopenedStore)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened candidate store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	reopenedRepository, err := privatepersonal.NewSyntheticContinuityRepositoryAdapter(reopenedStore)
	if err != nil {
		t.Fatalf("NewSyntheticContinuityRepositoryAdapter(reopened) error = %v", err)
	}

	ownerAuthPath := filepath.Join(t.TempDir(), "synthetic-revoked-owner-auth.db")
	ownerManager, authenticator := openPassportPackageTestOwnerManager(t, ownerAuthPath, true)
	defer func() {
		if err := ownerManager.Close(); err != nil {
			t.Errorf("close synthetic owner-session manager: %v", err)
		}
	}()
	ownerSession, nextCounter := completePassportPackageTestOwnerSession(t, ownerManager, authenticator, 1)
	handler := newPackagedPassportAcceptanceSQLCipherHandler(t, reopenedRepository, ownerSession.OwnerID(), ownerManager)
	var requests []string
	call := func(sessionID string) *httptest.ResponseRecorder {
		return packagedPassportAcceptanceSQLCipherCall(
			t, handler, sessionID, http.MethodGet, passportRestartAcceptanceBasePath+"/readback", nil, &requests,
		)
	}

	firstReadback := call(ownerSession.SessionID())
	var firstSnapshot passportRestartAcceptanceSnapshot
	if firstReadback.Code != http.StatusOK || json.Unmarshal(firstReadback.Body.Bytes(), &firstSnapshot) != nil ||
		firstSnapshot.StoreID != initial.StoreID || firstSnapshot.Revision != 1 || len(firstSnapshot.Items) != 1 ||
		firstSnapshot.Items[0].ID != savedItem.ID || !matchesPassportRestartAcceptanceItem(firstSnapshot.Items[0]) ||
		firstSnapshot.Items[0].Versions[0].Provenance == nil ||
		*firstSnapshot.Items[0].Versions[0].Provenance != passportRestartAcceptanceProvenance() ||
		firstSnapshot.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		firstSnapshot.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate ||
		firstSnapshot.VaultQualification != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("exact source citation readback after candidate reopen = %d %s; want the single fixed version and provenance", firstReadback.Code, firstReadback.Body.String())
	}
	if strings.Contains(firstReadback.Body.String(), passportRestartAcceptanceSourceText) ||
		strings.Contains(firstReadback.Body.String(), passportRestartAcceptanceMessageText) {
		t.Fatalf("readback exposed source/message body bytes: %s", firstReadback.Body.String())
	}

	if err := ownerManager.RevokeOwnerSession(ctx, ownerSession.OwnerID(), ownerSession.SessionID()); err != nil {
		t.Fatalf("revoke exact synthetic owner session: %v", err)
	}
	revokedReadback := call(ownerSession.SessionID())
	if revokedReadback.Code != http.StatusUnauthorized ||
		strings.Contains(revokedReadback.Body.String(), passportRestartAcceptanceTitle) ||
		strings.Contains(revokedReadback.Body.String(), "synth-passport-message-001") ||
		strings.Contains(revokedReadback.Body.String(), passportRestartAcceptanceQuote) {
		t.Fatalf("readback with revoked owner session = %d %s; want denial without item or citation disclosure", revokedReadback.Code, revokedReadback.Body.String())
	}

	newSession, _ := completePassportPackageTestOwnerSession(t, ownerManager, authenticator, nextCounter)
	if newSession.OwnerID() != ownerSession.OwnerID() || newSession.SessionID() == ownerSession.SessionID() {
		t.Fatal("fresh owner ceremony must issue a distinct live session for the same service owner")
	}
	recoveredReadback := call(newSession.SessionID())
	var recoveredSnapshot passportRestartAcceptanceSnapshot
	if recoveredReadback.Code != http.StatusOK || json.Unmarshal(recoveredReadback.Body.Bytes(), &recoveredSnapshot) != nil ||
		recoveredSnapshot.StoreID != firstSnapshot.StoreID || recoveredSnapshot.Revision != firstSnapshot.Revision ||
		len(recoveredSnapshot.Items) != 1 || recoveredSnapshot.Items[0].ID != savedItem.ID ||
		!matchesPassportRestartAcceptanceItem(recoveredSnapshot.Items[0]) ||
		recoveredSnapshot.Items[0].Versions[0].Provenance == nil ||
		*recoveredSnapshot.Items[0].Versions[0].Provenance != passportRestartAcceptanceProvenance() ||
		recoveredSnapshot.Retention != agentcontext.ContinuityRetentionPersistentCandidate ||
		recoveredSnapshot.Recovery != agentcontext.ContinuityRecoveryPersistentCandidate ||
		recoveredSnapshot.VaultQualification != agentcontext.ContinuityVaultUnqualified {
		t.Fatalf("read-only recovery with fresh owner session = %d %s; want the same exact item and citation", recoveredReadback.Code, recoveredReadback.Body.String())
	}
	if strings.Contains(recoveredReadback.Body.String(), passportRestartAcceptanceSourceText) ||
		strings.Contains(recoveredReadback.Body.String(), passportRestartAcceptanceMessageText) {
		t.Fatalf("recovery readback exposed source/message body bytes: %s", recoveredReadback.Body.String())
	}
	for _, request := range requests {
		if request != "GET "+passportRestartAcceptanceBasePath+"/readback" {
			t.Fatalf("citation recovery performed a non-read request %q; requests were %v", request, requests)
		}
	}
	if len(requests) != 3 {
		t.Fatalf("readback request count = %v; want authorized GET, revoked-session GET, fresh-session GET", requests)
	}
	final, err := reopenedRepository.Snapshot(ctx)
	if err != nil || final.Revision != 1 || len(final.Items) != 1 || final.Items[0].ID != savedItem.ID ||
		!matchesPassportRestartAcceptanceItem(final.Items[0]) {
		t.Fatalf("final SQLCipher candidate state = %+v error %v; want unchanged single source-linked item", final, err)
	}
	if status, err := reopenedStore.Status(ctx); err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened candidate status = %+v error %v; want synthetic-only with real-data import disabled", status, err)
	}
}
