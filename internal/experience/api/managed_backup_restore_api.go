package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

type managedLocalBackupsResponse struct {
	SyntheticOnly     bool                                             `json:"synthetic_only"`
	ActivationAllowed bool                                             `json:"activation_allowed"`
	InventoryComplete bool                                             `json:"inventory_complete"`
	InventoryIssue    string                                           `json:"inventory_issue,omitempty"`
	UnavailableCount  int                                              `json:"unavailable_count"`
	Backups           []privatepersonal.ManagedLocalBackup             `json:"backups"`
	PendingStages     []privatepersonal.ManagedLocalBackupPendingStage `json:"pending_stages"`
	Retention         privatepersonal.ManagedLocalBackupRetention      `json:"retention"`
}

type managedLocalBackupCreateRequest struct {
	ConfirmSyntheticOnly bool `json:"confirm_synthetic_only"`
	ConfirmLocalSnapshot bool `json:"confirm_local_snapshot"`
}

type managedLocalBackupCreateResponse struct {
	SyntheticOnly     bool                               `json:"synthetic_only"`
	ActivationAllowed bool                               `json:"activation_allowed"`
	Location          string                             `json:"location"`
	Backup            privatepersonal.ManagedLocalBackup `json:"backup"`
}

type managedLocalBackupStageDiscardRequest struct {
	ConfirmSyntheticOnly   bool   `json:"confirm_synthetic_only"`
	ConfirmExactStage      bool   `json:"confirm_exact_stage"`
	ExpectedSnapshotSHA256 string `json:"expected_snapshot_sha256"`
	ExpectedReceiptSHA256  string `json:"expected_receipt_sha256"`
}

type managedLocalBackupStageDiscardResponse struct {
	SyntheticOnly       bool   `json:"synthetic_only"`
	ActivationAllowed   bool   `json:"activation_allowed"`
	BackupID            string `json:"backup_id"`
	SnapshotSHA256      string `json:"snapshot_sha256"`
	ReceiptSHA256       string `json:"receipt_sha256"`
	SnapshotRemoved     bool   `json:"snapshot_removed"`
	ReceiptRemoved      bool   `json:"receipt_removed"`
	ReadbackVerified    bool   `json:"readback_verified"`
	RemainingStageCount int    `json:"remaining_stage_count"`
}

type managedLocalBackupRestorePreviewRequest struct {
	ConfirmSyntheticOnly bool `json:"confirm_synthetic_only"`
}

type managedPortableExportRequest struct {
	ConfirmSyntheticOnly  bool `json:"confirm_synthetic_only"`
	ConfirmPortableExport bool `json:"confirm_portable_export"`
}

type managedPortableExportResponse struct {
	SyntheticOnly     bool      `json:"synthetic_only"`
	ActivationAllowed bool      `json:"activation_allowed"`
	ArchiveID         string    `json:"archive_id"`
	Filename          string    `json:"filename"`
	CreatedAt         time.Time `json:"created_at"`
	ArchiveSHA256     string    `json:"archive_sha256"`
	ArchiveBytes      []byte    `json:"archive_base64"`
	RecoveryKey       string    `json:"recovery_key"`
}

func (h *Handler) listManagedLocalBackups(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		store, ok := h.managedLocalBackupStore(r.Context(), w)
		if !ok {
			return
		}
		inventory, err := store.ListManagedLocalBackups(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the service could not verify its synthetic local backup inventory")
			return
		}
		if inventory.PendingStages == nil {
			inventory.PendingStages = []privatepersonal.ManagedLocalBackupPendingStage{}
		}
		writeJSON(w, http.StatusOK, managedLocalBackupsResponse{
			SyntheticOnly: true, ActivationAllowed: false, InventoryComplete: inventory.Complete,
			InventoryIssue: inventory.Issue, UnavailableCount: inventory.UnavailableCount,
			Backups: inventory.Backups, PendingStages: inventory.PendingStages, Retention: inventory.Retention,
		})
	})
}

func (h *Handler) discardManagedLocalBackupStage(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		backupID := r.PathValue("backupID")
		if !validManagedLocalBackupID(backupID) {
			writeError(w, http.StatusNotFound, "the requested incomplete backup stage was not found")
			return
		}
		var request managedLocalBackupStageDiscardRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmSyntheticOnly || !request.ConfirmExactStage ||
			!validOptionalManagedLocalBackupSHA256(request.ExpectedSnapshotSHA256) ||
			!validOptionalManagedLocalBackupSHA256(request.ExpectedReceiptSHA256) ||
			request.ExpectedSnapshotSHA256 == "" && request.ExpectedReceiptSHA256 == "" {
			writeError(w, http.StatusBadRequest, "confirm synthetic-only data and the exact staged snapshot and receipt digests")
			return
		}
		store, ok := h.managedLocalBackupStore(r.Context(), w)
		if !ok {
			return
		}
		before, err := store.ListManagedLocalBackups(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the service could not verify the pending backup artifacts")
			return
		}
		var selected *privatepersonal.ManagedLocalBackupPendingStage
		for index := range before.PendingStages {
			if before.PendingStages[index].BackupID == backupID {
				copy := before.PendingStages[index]
				selected = &copy
				break
			}
		}
		if selected == nil {
			writeError(w, http.StatusNotFound, "the requested incomplete backup stage was not found")
			return
		}
		if selected.SnapshotSHA256 != request.ExpectedSnapshotSHA256 || selected.ReceiptSHA256 != request.ExpectedReceiptSHA256 {
			writeError(w, http.StatusConflict, "the staged artifacts changed; refresh the inventory before confirming cleanup")
			return
		}
		discarder, ok := h.passportStore.(privatepersonal.LocalBackupStageDiscarder)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "this BHG host cannot discard exact incomplete backup artifacts")
			return
		}
		discarded, err := discarder.DiscardPendingManagedLocalBackupStage(r.Context(), backupID,
			request.ExpectedSnapshotSHA256, request.ExpectedReceiptSHA256)
		if err != nil || discarded.BackupID != backupID || discarded.SnapshotSHA256 != request.ExpectedSnapshotSHA256 ||
			discarded.ReceiptSHA256 != request.ExpectedReceiptSHA256 ||
			discarded.SnapshotRemoved != selected.SnapshotPresent || discarded.ReceiptRemoved != selected.ReceiptPresent ||
			!discarded.ReadbackVerified || discarded.RemainingStageCount < 0 {
			writeError(w, http.StatusServiceUnavailable, "BHG could not verify cleanup of the exact pending artifacts; refresh the inventory before retrying")
			return
		}
		after, err := store.ListManagedLocalBackups(r.Context())
		if err != nil || containsPendingLocalBackupStage(after.PendingStages, backupID) ||
			!sameManagedLocalBackupInventory(before.Backups, after.Backups) ||
			!sameManagedLocalBackupStagesExcept(before.PendingStages, after.PendingStages, backupID) ||
			len(after.PendingStages) != discarded.RemainingStageCount {
			writeError(w, http.StatusServiceUnavailable, "pending artifact cleanup could not be reconciled with the remaining protected inventory; refresh before retrying")
			return
		}
		writeJSON(w, http.StatusOK, managedLocalBackupStageDiscardResponse{
			SyntheticOnly: true, ActivationAllowed: false, BackupID: discarded.BackupID,
			SnapshotSHA256: discarded.SnapshotSHA256, ReceiptSHA256: discarded.ReceiptSHA256,
			SnapshotRemoved: discarded.SnapshotRemoved, ReceiptRemoved: discarded.ReceiptRemoved,
			ReadbackVerified: true, RemainingStageCount: discarded.RemainingStageCount,
		})
	})
}

func validOptionalManagedLocalBackupSHA256(value string) bool {
	return value == "" || validManagedSHA256(value)
}

func containsPendingLocalBackupStage(stages []privatepersonal.ManagedLocalBackupPendingStage, backupID string) bool {
	for _, stage := range stages {
		if stage.BackupID == backupID {
			return true
		}
	}
	return false
}

func sameManagedLocalBackupInventory(left, right []privatepersonal.ManagedLocalBackup) bool {
	if len(left) != len(right) {
		return false
	}
	leftByID := make(map[string]privatepersonal.ManagedLocalBackup, len(left))
	for _, backup := range left {
		leftByID[backup.ID] = backup
	}
	for _, backup := range right {
		previous, ok := leftByID[backup.ID]
		if !ok || previous.CreatedAt != backup.CreatedAt || previous.SizeBytes != backup.SizeBytes || previous.SHA256 != backup.SHA256 ||
			previous.EngineVersion != backup.EngineVersion || previous.Availability != backup.Availability || previous.AvailabilityReason != backup.AvailabilityReason {
			return false
		}
		if previous.Receipt == nil || backup.Receipt == nil {
			if previous.Receipt != nil || backup.Receipt != nil {
				return false
			}
		} else if previous.Receipt.ReceiptID != backup.Receipt.ReceiptID || previous.Receipt.FileSHA256 != backup.Receipt.FileSHA256 {
			return false
		}
	}
	return true
}

func sameManagedLocalBackupStagesExcept(left, right []privatepersonal.ManagedLocalBackupPendingStage, exceptID string) bool {
	leftByID := make(map[string]privatepersonal.ManagedLocalBackupPendingStage, len(left))
	rightByID := make(map[string]privatepersonal.ManagedLocalBackupPendingStage, len(right))
	for _, stage := range left {
		if stage.BackupID != exceptID {
			leftByID[stage.BackupID] = stage
		}
	}
	for _, stage := range right {
		if stage.BackupID != exceptID {
			rightByID[stage.BackupID] = stage
		}
	}
	if len(leftByID) != len(rightByID) {
		return false
	}
	for id, before := range leftByID {
		after, ok := rightByID[id]
		if !ok || before != after {
			return false
		}
	}
	return true
}

func (h *Handler) createManagedLocalBackup(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		var request managedLocalBackupCreateRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmSyntheticOnly || !request.ConfirmLocalSnapshot {
			writeError(w, http.StatusBadRequest, "confirm that this snapshot contains only synthetic test data and stays in BHG's protected local vault")
			return
		}
		previewer, ok := h.managedLocalBackupStore(r.Context(), w)
		if !ok {
			return
		}
		creator, ok := previewer.(privatepersonal.LocalBackupCreator)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "this BHG host cannot create a protected local backup")
			return
		}
		backup, err := creator.CreateManagedLocalBackup(r.Context())
		if err != nil || !validManagedLocalBackupMetadata(backup) {
			writeError(w, http.StatusServiceUnavailable, "the protected local backup could not be created and verified; refresh the inventory before retrying")
			return
		}
		writeJSON(w, http.StatusCreated, managedLocalBackupCreateResponse{
			SyntheticOnly: true, ActivationAllowed: false,
			Location: "service-owned-local-vault", Backup: backup,
		})
	})
}

func (h *Handler) createManagedPortableExport(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		var request managedPortableExportRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmSyntheticOnly || !request.ConfirmPortableExport {
			writeError(w, http.StatusBadRequest, "confirm that this export contains synthetic test data only and that you want a separate portable archive with a one-time recovery key")
			return
		}
		store, ok := h.managedLocalBackupStore(r.Context(), w)
		if !ok {
			return
		}
		creator, ok := store.(privatepersonal.PortableExportCreator)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "this BHG host cannot create a synthetic portable export")
			return
		}
		export, err := creator.CreateManagedPortableExport(r.Context())
		if err != nil {
			wipePortableExport(export)
			writeError(w, http.StatusServiceUnavailable, "the synthetic portable export could not be created and verified; refresh the local inventory before retrying")
			return
		}
		if !validManagedPortableExport(export) {
			wipePortableExport(export)
			writeError(w, http.StatusServiceUnavailable, "the synthetic portable export did not satisfy the bounded archive and one-time key contract")
			return
		}
		response := managedPortableExportResponse{
			SyntheticOnly: true, ActivationAllowed: false,
			ArchiveID: export.ArchiveID, Filename: export.Filename, CreatedAt: export.CreatedAt,
			ArchiveSHA256: export.ArchiveSHA256, ArchiveBytes: export.Archive, RecoveryKey: string(export.RecoveryKey),
		}
		writeJSON(w, http.StatusCreated, response)
		response.RecoveryKey = ""
		wipePortableExport(export)
	})
}

func (h *Handler) previewManagedLocalBackupRestore(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		var request managedLocalBackupRestorePreviewRequest
		if !decodeStrictJSON(w, r, &request) {
			return
		}
		if !request.ConfirmSyntheticOnly {
			writeError(w, http.StatusBadRequest, "confirm that the selected local backup contains synthetic test data only")
			return
		}
		backupID := r.PathValue("backupID")
		if !validManagedLocalBackupID(backupID) {
			writeError(w, http.StatusNotFound, "the requested managed local backup was not found")
			return
		}
		store, ok := h.managedLocalBackupStore(r.Context(), w)
		if !ok {
			return
		}
		preview, err := store.PreviewManagedLocalBackup(r.Context(), backupID)
		if errors.Is(err, privatepersonal.ErrManagedLocalBackupNotFound) {
			writeError(w, http.StatusNotFound, "the requested managed local backup was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the selected backup could not be verified in the protected restore quarantine")
			return
		}
		if !validManagedLocalRestorePreview(preview, backupID) {
			writeError(w, http.StatusServiceUnavailable, "the protected restore candidate did not satisfy the synthetic-only quarantine contract")
			return
		}
		writeJSON(w, http.StatusOK, preview)
	})
}

func (h *Handler) managedLocalBackupStore(ctx context.Context, w http.ResponseWriter) (privatepersonal.LocalBackupRestorePreviewer, bool) {
	if h.passportStore == nil {
		writeError(w, http.StatusServiceUnavailable, "the service-owned protected store is unavailable; no backup was opened")
		return nil, false
	}
	status, err := h.passportStore.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.Locked || status.RealDataImportAllowed {
		writeError(w, http.StatusServiceUnavailable, "storage management is available only for the synthetic-only, unqualified storage candidate")
		return nil, false
	}
	store, ok := h.passportStore.(privatepersonal.LocalBackupRestorePreviewer)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this BHG host does not expose the protected local backup candidate")
		return nil, false
	}
	return store, true
}

func validManagedLocalBackupID(value string) bool {
	if len(value) != 32 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16
}

func validManagedLocalBackupMetadata(backup privatepersonal.ManagedLocalBackup) bool {
	if !validManagedLocalBackupID(backup.ID) || backup.CreatedAt.IsZero() || backup.SizeBytes <= 0 ||
		len(backup.SHA256) != 64 || strings.ToLower(backup.SHA256) != backup.SHA256 ||
		strings.TrimSpace(backup.EngineVersion) == "" || backup.Availability != "verified" || backup.Receipt == nil {
		return false
	}
	digest, err := hex.DecodeString(backup.SHA256)
	if err != nil || len(digest) != 32 {
		return false
	}
	receipt := *backup.Receipt
	return receipt.Version == 1 && receipt.Status == "verified" && receipt.FailureCode == "" &&
		receipt.BackupID == backup.ID && receipt.CreatedAt.Equal(backup.CreatedAt) && receipt.SizeBytes == backup.SizeBytes &&
		receipt.SHA256 == backup.SHA256 && receipt.EngineVersion == backup.EngineVersion &&
		receipt.RetentionPolicyID != "" && receipt.RetentionEntryCount > 0 && receipt.RetentionPayloadBytes >= backup.SizeBytes &&
		len(receipt.ReceiptID) == 64 && privatepersonal.ManagedLocalBackupReceiptDigest(receipt) == receipt.ReceiptID
}

func validManagedLocalRestorePreview(preview privatepersonal.LocalRestorePreview, requestedBackupID string) bool {
	backup := preview.Backup
	if preview.QuarantineID != requestedBackupID || backup.ID != requestedBackupID ||
		!validManagedLocalBackupMetadata(backup) ||
		preview.QuarantinedAt.IsZero() || preview.QuarantinedAt.Before(backup.CreatedAt) ||
		preview.State != "quarantined" || preview.DatabaseIntegrity != "verified-read-only" || preview.SchemaVersion < 1 ||
		preview.ItemCount < 0 || preview.DeletionCheckpointStatus != "not-qualified" || preview.ActivationAllowed ||
		preview.Restored || !preview.SyntheticOnly || len(preview.Blockers) == 0 {
		return false
	}
	for _, blocker := range preview.Blockers {
		if strings.TrimSpace(blocker) == "" {
			return false
		}
	}
	return true
}

func validManagedPortableExport(export privatepersonal.PortableExport) bool {
	if !validManagedLocalBackupID(export.ArchiveID) || export.Filename != "BHG-portable-"+export.ArchiveID+".zip" ||
		export.CreatedAt.IsZero() || len(export.Archive) == 0 || int64(len(export.Archive)) > protectedarchive.MaxArchiveBytes ||
		!validManagedSHA256(export.ArchiveSHA256) || !validPortableRecoveryKeyDisplay(export.RecoveryKey) {
		return false
	}
	archiveDigest := sha256.Sum256(export.Archive)
	return hex.EncodeToString(archiveDigest[:]) == export.ArchiveSHA256
}

func validPortableRecoveryKeyDisplay(value []byte) bool {
	if len(value) != 43 { // 32 bytes encoded as unpadded base64url.
		return false
	}
	for _, character := range value {
		if !(character >= 'A' && character <= 'Z') && !(character >= 'a' && character <= 'z') &&
			!(character >= '0' && character <= '9') && character != '_' && character != '-' {
			return false
		}
	}
	return true
}

func validManagedSHA256(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	digest, err := hex.DecodeString(value)
	return err == nil && len(digest) == sha256.Size
}

func wipeSensitiveBytes(value []byte) {
	for index := range value {
		value[index] = 0
	}
}

func wipePortableExport(export privatepersonal.PortableExport) {
	wipeSensitiveBytes(export.Archive)
	wipeSensitiveBytes(export.RecoveryKey)
}
