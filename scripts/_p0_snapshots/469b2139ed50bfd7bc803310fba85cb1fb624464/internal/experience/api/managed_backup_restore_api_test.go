package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

type fakeManagedLocalBackupStore struct {
	PassportPersonalStore
	status       privatepersonal.Status
	statusErr    error
	backups      []privatepersonal.ManagedLocalBackup
	listErr      error
	preview      privatepersonal.LocalRestorePreview
	previewErr   error
	listCalls    int
	previewCalls int
	previewID    string
}

func (store *fakeManagedLocalBackupStore) Status(context.Context) (privatepersonal.Status, error) {
	return store.status, store.statusErr
}

func (store *fakeManagedLocalBackupStore) ListManagedLocalBackups(context.Context) ([]privatepersonal.ManagedLocalBackup, error) {
	store.listCalls++
	return store.backups, store.listErr
}

func (store *fakeManagedLocalBackupStore) PreviewManagedLocalBackup(_ context.Context, backupID string) (privatepersonal.LocalRestorePreview, error) {
	store.previewCalls++
	store.previewID = backupID
	return store.preview, store.previewErr
}

func TestManagedLocalBackupRoutesRequireOwnerAndSyntheticStore(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	t.Run("unauthorized owner cannot list", func(t *testing.T) {
		sessions := &fakeGmailOwnerSessionResolver{err: errors.New("no owner session")}
		handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
		store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
		if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
			t.Fatalf("ConfigurePassportAPI(): %v", err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/storage/managed-backups", ""))
		if response.Code != http.StatusUnauthorized || store.listCalls != 0 {
			t.Fatalf("GET managed backups without owner = %d %s; list calls %d, want 401 and no store call", response.Code, response.Body.String(), store.listCalls)
		}
	})

	t.Run("real-data store remains unavailable", func(t *testing.T) {
		sessions := &fakeGmailOwnerSessionResolver{owner: owner}
		handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
		store := &fakeManagedLocalBackupStore{status: privatepersonal.Status{
			State: "encrypted-on-device", RealDataImportAllowed: true,
		}}
		if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
			t.Fatalf("ConfigurePassportAPI(): %v", err)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, localWriteRequest(http.MethodGet, "/api/v1/storage/managed-backups", ""))
		if response.Code != http.StatusServiceUnavailable || store.listCalls != 0 {
			t.Fatalf("GET managed backups for real-data store = %d %s; list calls %d, want 503 and no store call", response.Code, response.Body.String(), store.listCalls)
		}
	})
}

func TestManagedLocalBackupRoutesExposeMetadataAndPreviewOnly(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	createdAt := time.Date(2026, time.November, 4, 21, 0, 0, 0, time.UTC)
	store := &fakeManagedLocalBackupStore{
		status: syntheticRestoreTestStoreStatus(),
		backups: []privatepersonal.ManagedLocalBackup{{
			ID: "12121212121212121212121212121212", CreatedAt: createdAt, SizeBytes: 4096,
			SHA256: strings.Repeat("a", 64), EngineVersion: "SQLCipher 4.20.0",
		}},
		preview: privatepersonal.LocalRestorePreview{
			QuarantineID:  "12121212121212121212121212121212",
			Backup:        privatepersonal.ManagedLocalBackup{ID: "12121212121212121212121212121212", CreatedAt: createdAt, SizeBytes: 4096, SHA256: strings.Repeat("a", 64), EngineVersion: "SQLCipher 4.20.0"},
			QuarantinedAt: createdAt, State: "quarantined", DatabaseIntegrity: "verified-read-only", SchemaVersion: 1,
			StoreRevision: 3, ItemCount: 2, DeletionCheckpointStatus: "not-qualified", SyntheticOnly: true,
			Blockers: []string{"synthetic candidate"},
		},
	}
	if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}

	list := httptest.NewRecorder()
	handler.ServeHTTP(list, localWriteRequest(http.MethodGet, "/api/v1/storage/managed-backups", ""))
	if list.Code != http.StatusOK {
		t.Fatalf("GET managed backups = %d %s, want 200", list.Code, list.Body.String())
	}
	var listed managedLocalBackupsResponse
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil {
		t.Fatalf("unmarshal managed backup metadata: %v", err)
	}
	if !listed.SyntheticOnly || listed.ActivationAllowed || len(listed.Backups) != 1 || listed.Backups[0].ID != store.backups[0].ID ||
		strings.Contains(list.Body.String(), "\\") || list.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET managed backups response = %+v %s; want one synthetic metadata row, no paths, no-store, no activation", listed, list.Body.String())
	}

	missingConfirmation := httptest.NewRecorder()
	handler.ServeHTTP(missingConfirmation, localWriteRequest(http.MethodPost,
		"/api/v1/storage/managed-backups/12121212121212121212121212121212/restore-preview", `{"confirm_synthetic_only":false}`))
	if missingConfirmation.Code != http.StatusBadRequest || store.previewCalls != 0 {
		t.Fatalf("POST restore preview without exact confirmation = %d %s; preview calls %d, want 400 and no call", missingConfirmation.Code, missingConfirmation.Body.String(), store.previewCalls)
	}

	preview := httptest.NewRecorder()
	handler.ServeHTTP(preview, localWriteRequest(http.MethodPost,
		"/api/v1/storage/managed-backups/12121212121212121212121212121212/restore-preview", `{"confirm_synthetic_only":true}`))
	if preview.Code != http.StatusOK {
		t.Fatalf("POST restore preview = %d %s, want 200", preview.Code, preview.Body.String())
	}
	var received privatepersonal.LocalRestorePreview
	if err := json.Unmarshal(preview.Body.Bytes(), &received); err != nil {
		t.Fatalf("unmarshal restore preview: %v", err)
	}
	if store.previewCalls != 1 || store.previewID != store.backups[0].ID || !received.SyntheticOnly ||
		received.State != "quarantined" || received.DatabaseIntegrity != "verified-read-only" ||
		received.DeletionCheckpointStatus != "not-qualified" || received.ActivationAllowed || received.Restored ||
		strings.Contains(preview.Body.String(), "store.db") || strings.Contains(preview.Body.String(), "C:\\") {
		t.Fatalf("POST restore preview response = %+v %s; want path-free, non-activatable quarantined metadata", received, preview.Body.String())
	}
}

func TestManagedLocalBackupPreviewRejectsInvalidIDsAndMissingCapability(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	for _, testCase := range []struct {
		name       string
		backupID   string
		store      *fakeManagedLocalBackupStore
		wantStatus int
	}{
		{name: "invalid ID", backupID: "not-a-backup-id", store: &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}, wantStatus: http.StatusNotFound},
		{name: "missing backup", backupID: "12121212121212121212121212121212", store: &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus(), previewErr: privatepersonal.ErrManagedLocalBackupNotFound}, wantStatus: http.StatusNotFound},
		{name: "preview error", backupID: "12121212121212121212121212121212", store: &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus(), previewErr: errors.New("synthetic failure")}, wantStatus: http.StatusServiceUnavailable},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			sessions := &fakeGmailOwnerSessionResolver{owner: owner}
			handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
			if err := ConfigurePassportAPI(handler, testCase.store, owner.OwnerID); err != nil {
				t.Fatalf("ConfigurePassportAPI(): %v", err)
			}
			response := httptest.NewRecorder()
			path := "/api/v1/storage/managed-backups/" + testCase.backupID + "/restore-preview"
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, path, `{"confirm_synthetic_only":true}`))
			if response.Code != testCase.wantStatus || strings.Contains(response.Body.String(), "synthetic failure") {
				t.Fatalf("POST restore preview = %d %s, want status %d and generic error", response.Code, response.Body.String(), testCase.wantStatus)
			}
		})
	}
}

func TestManagedLocalBackupPreviewRejectsContradictoryQuarantineEvidence(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	createdAt := time.Date(2026, time.November, 4, 21, 0, 0, 0, time.UTC)
	const backupID = "12121212121212121212121212121212"
	basePreview := privatepersonal.LocalRestorePreview{
		QuarantineID: backupID,
		Backup: privatepersonal.ManagedLocalBackup{
			ID: backupID, CreatedAt: createdAt, SizeBytes: 4096, SHA256: strings.Repeat("a", 64), EngineVersion: "SQLCipher 4.20.0",
		},
		QuarantinedAt: createdAt, State: "quarantined", DatabaseIntegrity: "verified-read-only", SchemaVersion: 1,
		StoreRevision: 3, ItemCount: 2, DeletionCheckpointStatus: "not-qualified", SyntheticOnly: true,
		Blockers: []string{"An independent rollback-resistant deletion checkpoint is not qualified."},
	}
	testCases := []struct {
		name   string
		mutate func(*privatepersonal.LocalRestorePreview)
	}{
		{name: "wrong requested backup", mutate: func(preview *privatepersonal.LocalRestorePreview) {
			preview.Backup.ID = "34343434343434343434343434343434"
		}},
		{name: "wrong quarantine identity", mutate: func(preview *privatepersonal.LocalRestorePreview) {
			preview.QuarantineID = "34343434343434343434343434343434"
		}},
		{name: "checkpoint claims current without authority", mutate: func(preview *privatepersonal.LocalRestorePreview) { preview.DeletionCheckpointStatus = "current" }},
		{name: "database not verified read only", mutate: func(preview *privatepersonal.LocalRestorePreview) { preview.DatabaseIntegrity = "verified" }},
		{name: "activation enabled", mutate: func(preview *privatepersonal.LocalRestorePreview) { preview.ActivationAllowed = true }},
		{name: "already restored", mutate: func(preview *privatepersonal.LocalRestorePreview) { preview.Restored = true }},
		{name: "not synthetic", mutate: func(preview *privatepersonal.LocalRestorePreview) { preview.SyntheticOnly = false }},
		{name: "missing blockers", mutate: func(preview *privatepersonal.LocalRestorePreview) { preview.Blockers = nil }},
		{name: "malformed backup digest", mutate: func(preview *privatepersonal.LocalRestorePreview) { preview.Backup.SHA256 = "not-a-digest" }},
		{name: "empty blocker", mutate: func(preview *privatepersonal.LocalRestorePreview) { preview.Blockers = []string{"  "} }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			preview := basePreview
			preview.Blockers = append([]string(nil), basePreview.Blockers...)
			testCase.mutate(&preview)
			store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus(), preview: preview}
			sessions := &fakeGmailOwnerSessionResolver{owner: owner}
			handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
			if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
				t.Fatalf("ConfigurePassportAPI(): %v", err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost,
				"/api/v1/storage/managed-backups/"+backupID+"/restore-preview", `{"confirm_synthetic_only":true}`))
			if response.Code != http.StatusServiceUnavailable || store.previewCalls != 1 ||
				strings.Contains(response.Body.String(), backupID) || strings.Contains(response.Body.String(), strings.Repeat("a", 64)) {
				t.Fatalf("POST contradictory restore preview = %d %s; preview calls %d; want generic 503 without candidate metadata",
					response.Code, response.Body.String(), store.previewCalls)
			}
		})
	}
}

func syntheticRestoreTestStoreStatus() privatepersonal.Status {
	return privatepersonal.Status{State: "synthetic-only-unqualified", Locked: false, RealDataImportAllowed: false}
}
