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
	status        privatepersonal.Status
	statusErr     error
	backups       []privatepersonal.ManagedLocalBackup
	inventory     privatepersonal.ManagedLocalBackupInventory
	listErr       error
	preview       privatepersonal.LocalRestorePreview
	previewErr    error
	listCalls     int
	previewCalls  int
	previewID     string
	createCalls   int
	created       privatepersonal.ManagedLocalBackup
	createErr     error
	portable      privatepersonal.PortableExport
	portableErr   error
	portableCalls int
	stageDiscard  privatepersonal.ManagedLocalBackupStageDiscardResult
	stageErr      error
	stageCalls    int
}

func (store *fakeManagedLocalBackupStore) Status(context.Context) (privatepersonal.Status, error) {
	return store.status, store.statusErr
}

func (store *fakeManagedLocalBackupStore) ListManagedLocalBackups(context.Context) (privatepersonal.ManagedLocalBackupInventory, error) {
	store.listCalls++
	if store.inventory.Backups != nil {
		return store.inventory, store.listErr
	}
	return privatepersonal.ManagedLocalBackupInventory{Complete: true, Backups: store.backups}, store.listErr
}

func (store *fakeManagedLocalBackupStore) PreviewManagedLocalBackup(_ context.Context, backupID string) (privatepersonal.LocalRestorePreview, error) {
	store.previewCalls++
	store.previewID = backupID
	return store.preview, store.previewErr
}

func (store *fakeManagedLocalBackupStore) CreateManagedLocalBackup(context.Context) (privatepersonal.ManagedLocalBackup, error) {
	store.createCalls++
	return store.created, store.createErr
}

func (store *fakeManagedLocalBackupStore) CreateManagedPortableExport(context.Context) (privatepersonal.PortableExport, error) {
	store.portableCalls++
	export := store.portable
	export.Archive = append([]byte(nil), store.portable.Archive...)
	export.RecoveryKey = append([]byte(nil), store.portable.RecoveryKey...)
	return export, store.portableErr
}

func (store *fakeManagedLocalBackupStore) DiscardPendingManagedLocalBackupStage(_ context.Context, backupID, snapshotSHA256, receiptSHA256 string) (privatepersonal.ManagedLocalBackupStageDiscardResult, error) {
	store.stageCalls++
	if store.stageErr != nil {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, store.stageErr
	}
	result := store.stageDiscard
	result.BackupID, result.SnapshotSHA256, result.ReceiptSHA256 = backupID, snapshotSHA256, receiptSHA256
	store.inventory.PendingStages = nil
	store.inventory.Complete = true
	store.inventory.Issue = ""
	store.inventory.Retention.CanCreate = true
	return result, nil
}

func TestManagedLocalBackupStageDiscardRequiresExactSyntheticConfirmation(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	stage := privatepersonal.ManagedLocalBackupPendingStage{
		BackupID: "34343434343434343434343434343434", SnapshotPresent: true,
		SnapshotSizeBytes: 4096, SnapshotSHA256: strings.Repeat("a", 64),
	}
	store := &fakeManagedLocalBackupStore{
		status: syntheticRestoreTestStoreStatus(),
		inventory: privatepersonal.ManagedLocalBackupInventory{
			Complete: false, Issue: "pending_backup_stage", Backups: []privatepersonal.ManagedLocalBackup{},
			PendingStages: []privatepersonal.ManagedLocalBackupPendingStage{stage},
			Retention:     privatepersonal.ManagedLocalBackupRetention{PolicyID: "synthetic", AutomaticDeletion: true, CanCreate: false},
		},
		stageDiscard: privatepersonal.ManagedLocalBackupStageDiscardResult{
			SnapshotRemoved: true, ReadbackVerified: true, RemainingStageCount: 0,
		},
	}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}

	missingConfirmation := httptest.NewRecorder()
	handler.ServeHTTP(missingConfirmation, localWriteRequest(http.MethodPost,
		"/api/v1/storage/managed-backups/stages/"+stage.BackupID+"/discard", `{"confirm_synthetic_only":true}`))
	if missingConfirmation.Code != http.StatusBadRequest || store.stageCalls != 0 {
		t.Fatalf("POST discard stage without exact confirmation = %d %s, calls %d; want 400 and no delete", missingConfirmation.Code, missingConfirmation.Body.String(), store.stageCalls)
	}

	body := `{"confirm_synthetic_only":true,"confirm_exact_stage":true,"expected_snapshot_sha256":"` + stage.SnapshotSHA256 + `","expected_receipt_sha256":""}`
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost,
		"/api/v1/storage/managed-backups/stages/"+stage.BackupID+"/discard", body))
	if response.Code != http.StatusOK || store.stageCalls != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("POST exact stage discard = %d %s, calls %d; want verified 200", response.Code, response.Body.String(), store.stageCalls)
	}
	var result managedLocalBackupStageDiscardResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || !result.SyntheticOnly || result.ActivationAllowed ||
		result.BackupID != stage.BackupID || result.SnapshotSHA256 != stage.SnapshotSHA256 || result.ReceiptSHA256 != "" ||
		!result.SnapshotRemoved || result.ReceiptRemoved || !result.ReadbackVerified || result.RemainingStageCount != 0 {
		t.Fatalf("stage-discard response = %+v, error %v; want only the exact snapshot stage removed and read back", result, err)
	}
}

func TestManagedLocalBackupCreateRequiresOwnerAndExactSyntheticConfirmation(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	created := syntheticManagedLocalBackup("abababababababababababababababab", time.Date(2026, time.November, 7, 17, 0, 0, 0, time.UTC), strings.Repeat("c", 64))
	for _, testCase := range []struct {
		name     string
		session  gmail.OwnerSession
		body     string
		status   privatepersonal.Status
		created  privatepersonal.ManagedLocalBackup
		wantCode int
		calls    int
	}{
		{name: "no owner", body: `{"confirm_synthetic_only":true,"confirm_local_snapshot":true}`, status: syntheticRestoreTestStoreStatus(), created: created, wantCode: http.StatusUnauthorized},
		{name: "missing confirmation", session: owner, body: `{"confirm_synthetic_only":true}`, status: syntheticRestoreTestStoreStatus(), created: created, wantCode: http.StatusBadRequest},
		{name: "real data state", session: owner, body: `{"confirm_synthetic_only":true,"confirm_local_snapshot":true}`, status: privatepersonal.Status{State: "encrypted-on-device", RealDataImportAllowed: true}, created: created, wantCode: http.StatusServiceUnavailable},
		{name: "locked store", session: owner, body: `{"confirm_synthetic_only":true,"confirm_local_snapshot":true}`, status: privatepersonal.Status{State: "synthetic-only-unqualified", Locked: true}, created: created, wantCode: http.StatusServiceUnavailable},
		{name: "invalid metadata", session: owner, body: `{"confirm_synthetic_only":true,"confirm_local_snapshot":true}`, status: syntheticRestoreTestStoreStatus(), created: privatepersonal.ManagedLocalBackup{ID: created.ID}, wantCode: http.StatusServiceUnavailable, calls: 1},
		{name: "verified synthetic snapshot", session: owner, body: `{"confirm_synthetic_only":true,"confirm_local_snapshot":true}`, status: syntheticRestoreTestStoreStatus(), created: created, wantCode: http.StatusCreated, calls: 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			sessions := &fakeGmailOwnerSessionResolver{owner: testCase.session}
			if testCase.session.OwnerID == "" {
				sessions.err = errors.New("owner session unavailable")
			}
			handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
			store := &fakeManagedLocalBackupStore{status: testCase.status, created: testCase.created}
			if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
				t.Fatalf("ConfigurePassportAPI(): %v", err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/storage/managed-backups", testCase.body))
			if response.Code != testCase.wantCode || store.createCalls != testCase.calls ||
				response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("POST backup = %d %s, create calls %d, cache %q; want %d/%d/no-store",
					response.Code, response.Body.String(), store.createCalls, response.Header().Get("Cache-Control"), testCase.wantCode, testCase.calls)
			}
			if strings.Contains(response.Body.String(), "C:\\") || strings.Contains(response.Body.String(), "key.dpapi") {
				t.Fatalf("backup response disclosed a protected path or key filename: %s", response.Body.String())
			}
			if testCase.wantCode == http.StatusCreated {
				var result managedLocalBackupCreateResponse
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil ||
					!result.SyntheticOnly || result.ActivationAllowed || result.Location != "service-owned-local-vault" ||
					result.Backup.ID != created.ID || result.Backup.Receipt == nil || result.Backup.Receipt.ReceiptID != created.Receipt.ReceiptID {
					t.Fatalf("backup create response = %+v, error %v; want metadata-only synthetic result", result, err)
				}
			}
		})
	}
}

func TestManagedPortableExportRouteRetiresLegacyZIP(t *testing.T) {
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-owner-session"}
	sessions := &fakeGmailOwnerSessionResolver{owner: owner}
	handler := newGmailAPITestHandler(t, true, &fakeGmailService{}, sessions)
	store := &fakeManagedLocalBackupStore{status: syntheticRestoreTestStoreStatus()}
	if err := ConfigurePassportAPI(handler, store, owner.OwnerID); err != nil {
		t.Fatalf("ConfigurePassportAPI(): %v", err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, localWriteRequest(http.MethodPost, "/api/v1/storage/portable-exports", `{}`))
	if response.Code != http.StatusGone || store.portableCalls != 0 || !strings.Contains(response.Body.String(), "BHGPR001") {
		t.Fatalf("POST legacy portable export = %d %s, legacy calls %d; want explicit 410 with BHGPR001 guidance and no export", response.Code, response.Body.String(), store.portableCalls)
	}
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
	backup := syntheticManagedLocalBackup("12121212121212121212121212121212", createdAt, strings.Repeat("a", 64))
	store := &fakeManagedLocalBackupStore{
		status:  syntheticRestoreTestStoreStatus(),
		backups: []privatepersonal.ManagedLocalBackup{backup},
		preview: privatepersonal.LocalRestorePreview{
			QuarantineID:  "12121212121212121212121212121212",
			Backup:        backup,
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
	if !listed.SyntheticOnly || listed.ActivationAllowed || !listed.InventoryComplete || len(listed.Backups) != 1 || listed.Backups[0].ID != store.backups[0].ID ||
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

func syntheticManagedLocalBackup(id string, createdAt time.Time, digest string) privatepersonal.ManagedLocalBackup {
	return syntheticManagedLocalBackupWithSize(id, createdAt, 4096, digest)
}

func syntheticManagedLocalBackupWithSize(id string, createdAt time.Time, sizeBytes int64, digest string) privatepersonal.ManagedLocalBackup {
	backup := privatepersonal.ManagedLocalBackup{
		ID: id, CreatedAt: createdAt, SizeBytes: sizeBytes, SHA256: digest,
		EngineVersion: "SQLCipher 4.20.0", Availability: "verified",
	}
	receipt := &privatepersonal.ManagedLocalBackupReceipt{
		Version: 1, ReceiptID: "", BackupID: id, CreatedAt: createdAt, SizeBytes: backup.SizeBytes,
		SHA256: digest, EngineVersion: backup.EngineVersion, Status: "verified", RecordedAt: createdAt.Add(time.Second),
		RetentionPolicyID: "synthetic-test-retention-v1", RetentionMaxEntries: 64, RetentionMaxBackupBytes: 128 << 20,
		RetentionMaxTotalBytes: 512 << 20, RetentionEntryCount: 1, RetentionPayloadBytes: backup.SizeBytes,
	}
	receipt.ReceiptID = privatepersonal.ManagedLocalBackupReceiptDigest(*receipt)
	backup.Receipt = receipt
	return backup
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
