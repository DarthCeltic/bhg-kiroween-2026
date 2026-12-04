package api

import (
	"context"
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

type fakeLegacyZIPPreviewStore struct {
	*fakeManagedLocalBackupStore
	preview privatepersonal.PortableArchivePreview
	calls   int
	key     string
}

func (store *fakeLegacyZIPPreviewStore) PreviewManagedPortableArchive(_ context.Context, archive, recoveryKey []byte) (privatepersonal.PortableArchivePreview, error) {
	store.calls++
	store.key = string(recoveryKey)
	digest := sha256.Sum256(archive)
	store.preview.ArchiveSHA256 = hex.EncodeToString(digest[:])
	return store.preview, nil
}

func TestPortableImportRouteRetiresLegacyZIP(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
	if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/storage/portable-import-preview", "{}"))
	if response.Code != http.StatusGone || !strings.Contains(response.Body.String(), "legacy-zip/preview") {
		t.Fatalf("POST retired portable import = %d %s; want explicit 410 with read-only legacy route guidance", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "portable_import_preview") || response.Header().Get("Cache-Control") != "no-store, no-cache, must-revalidate" {
		t.Fatalf("legacy import response exposed route data or remained cacheable: %d %s headers=%v", response.Code, response.Body.String(), response.Header())
	}
}

func TestLegacyZIPPreviewRoutePreservesReadOnlyInspectionForEarlierExports(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	archive := []byte("synthetic legacy ZIP fixture bytes")
	archiveDigest := sha256.Sum256(archive)
	store := &fakeLegacyZIPPreviewStore{
		fakeManagedLocalBackupStore: &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()},
		preview: privatepersonal.PortableArchivePreview{
			ArchiveID: "00112233445566778899aabbccddeeff", VaultID: "synthetic-vault", Generation: 2,
			ArchiveSHA256: hex.EncodeToString(archiveDigest[:]), VaultPayloadSHA256: strings.Repeat("b", 64),
			QuarantineID: "00112233445566778899aabbccddeeff", QuarantinedAt: time.Date(2026, time.November, 20, 12, 0, 0, 0, time.UTC),
			State: "quarantined", DatabaseIntegrity: "verified-read-only", EngineVersion: "synthetic-sqlcipher-4",
			SchemaVersion: 1, StoreRevision: 4, ItemCount: 2, ContentClassification: "unverified",
			DeletionCheckpointStatus: "not-qualified", ActivationAllowed: false,
			Blockers: []string{"legacy ZIP has no qualified deletion-freshness checkpoint"},
		},
	}
	if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	request := localWriteRequest(http.MethodPost, "/api/v1/storage/legacy-zip/preview", string(archive))
	request.Header.Set("Content-Type", "application/zip")
	request.Header.Set(portableImportRecoveryKeyHeader, strings.Repeat("A", 43))
	request.Header.Set(portableImportSyntheticHeader, "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || store.calls != 1 || store.key != strings.Repeat("A", 43) {
		t.Fatalf("POST legacy ZIP preview = %d %s, calls %d, key accepted %t; want one owner-bound read-only preview", response.Code, response.Body.String(), store.calls, store.key == strings.Repeat("A", 43))
	}
	var result privatepersonal.PortableArchivePreview
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal legacy ZIP preview: %v", err)
	}
	if result.ActivationAllowed || result.DeletionCheckpointStatus != "not-qualified" || result.State != "quarantined" ||
		result.ArchiveSHA256 != hex.EncodeToString(archiveDigest[:]) || response.Header().Get("Cache-Control") != "no-store, no-cache, must-revalidate" {
		t.Fatalf("legacy ZIP response = %+v, cache %q; want exact archive, quarantined, non-activating, non-cacheable metadata", result, response.Header().Get("Cache-Control"))
	}
	if strings.Contains(response.Body.String(), "synthetic legacy ZIP fixture bytes") || strings.Contains(response.Body.String(), "recovery_key") {
		t.Fatalf("legacy ZIP preview disclosed source bytes or recovery material: %s", response.Body.String())
	}
}
