package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

func TestPortableArchiveOwnerApprovalCannotCrossOwnerSession(t *testing.T) {
	ownerSession := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	archive := []byte("BHG synthetic portable archive owner-ceremony fixture")
	recoveryKey := []byte(strings.Repeat("k", 32))
	archiveDigest := sha256.Sum256(archive)
	snapshotDigest := sha256.Sum256([]byte("synthetic SQLCipher snapshot"))
	checkpointDigest := sha256.Sum256([]byte("synthetic independent-checkpoint receipt"))
	metadata := privatepersonal.PortableArchiveMetadata{
		ID: strings.Repeat("c", 32), CreatedAt: time.Date(2026, time.November, 17, 12, 0, 0, 0, time.UTC),
		ArchiveSizeBytes: int64(len(archive)), ArchiveSHA256: hex.EncodeToString(archiveDigest[:]),
		SnapshotSizeBytes: 128, SnapshotSHA256: hex.EncodeToString(snapshotDigest[:]),
		EngineVersion: "SQLCipher 4.20.0", CheckpointSequence: 7,
		CheckpointSHA256: hex.EncodeToString(checkpointDigest[:]), SourceVaultSHA256: strings.Repeat("f", 64),
		FreshnessStatus: "awaiting-owner-confirmation", OwnerActionRequired: true, OwnerConfirmationRequired: true,
	}
	owner := &fakePortableRecoveryOwner{export: privatepersonal.PortableArchiveExport{
		Metadata: metadata, Archive: archive, RecoveryKey: recoveryKey,
	}}
	sessions := &fakeGmailOwnerSessionResolver{owner: ownerSession}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	closeable, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatalf("newGmailAPITestHandler() type = %T, want closeableHandler", handler)
	}
	ceremony := &passportRestartAcceptanceTestCeremony{acceptValidSyntheticProof: true}
	closeable.api.ownerVerification = ceremony
	store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
	if err := ConfigurePassportAPI(handler, store, ownerSession.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	if err := ConfigurePortableRecoveryOwner(handler, owner); err != nil {
		t.Fatalf("ConfigurePortableRecoveryOwner(): %v", err)
	}

	prepare := httptest.NewRecorder()
	handler.ServeHTTP(prepare, localWriteRequest(http.MethodPost, "/api/v1/storage/portable-archives",
		`{"confirm_synthetic_only":true,"confirm_portable_export":true,"confirm_external_copy_limitation":true}`))
	if prepare.Code != http.StatusCreated || owner.createCalls != 1 ||
		prepare.Header().Get(portableRecoveryKeyOnceHeader) != "" || strings.Contains(prepare.Body.String(), string(recoveryKey)) {
		t.Fatalf("prepare exact synthetic archive = %d %s, CreatePortableArchive calls %d; want metadata and a pending owner challenge only", prepare.Code, prepare.Body.String(), owner.createCalls)
	}
	var prepared portableArchiveCreateResponse
	if err := json.Unmarshal(prepare.Body.Bytes(), &prepared); err != nil || prepared.Archive.ID != metadata.ID || prepared.OwnerApproval.CeremonyID == "" {
		t.Fatalf("portable archive preparation = %+v, error %v; want exact metadata and fresh owner challenge", prepared, err)
	}
	releaseBody, err := json.Marshal(portableArchiveReleaseRequest{
		CeremonyID: prepared.OwnerApproval.CeremonyID,
		Assertion:  json.RawMessage(`{"test":true}`),
	})
	if err != nil {
		t.Fatalf("marshal synthetic owner assertion: %v", err)
	}
	releasePath := "/api/v1/storage/portable-archives/" + metadata.ID + "/release"

	// The approval is bound to the session that reviewed this exact archive.
	sessions.owner.SessionID = "different-synthetic-session"
	wrongSession := httptest.NewRecorder()
	handler.ServeHTTP(wrongSession, localWriteRequest(http.MethodPost, releasePath, string(releaseBody)))
	if wrongSession.Code != http.StatusConflict || wrongSession.Header().Get(portableRecoveryKeyOnceHeader) != "" {
		t.Fatalf("release from another session = %d %s, key header %q; want denial before key release", wrongSession.Code, wrongSession.Body.String(), wrongSession.Header().Get(portableRecoveryKeyOnceHeader))
	}

	sessions.owner = ownerSession
	released := httptest.NewRecorder()
	handler.ServeHTTP(released, localWriteRequest(http.MethodPost, releasePath, string(releaseBody)))
	if released.Code != http.StatusCreated || released.Header().Get(portableRecoveryKeyOnceHeader) != hex.EncodeToString(recoveryKey) ||
		string(released.Body.Bytes()) != string(archive) {
		t.Fatalf("release from approving session = %d, key header %q, archive bytes %d; want exact one-time archive/key pair", released.Code, released.Header().Get(portableRecoveryKeyOnceHeader), released.Body.Len())
	}

	replay := httptest.NewRecorder()
	handler.ServeHTTP(replay, localWriteRequest(http.MethodPost, releasePath, string(releaseBody)))
	if replay.Code != http.StatusConflict || replay.Header().Get(portableRecoveryKeyOnceHeader) != "" {
		t.Fatalf("replay consumed owner approval = %d %s, key header %q; want denial without a second key release", replay.Code, replay.Body.String(), replay.Header().Get(portableRecoveryKeyOnceHeader))
	}
}
