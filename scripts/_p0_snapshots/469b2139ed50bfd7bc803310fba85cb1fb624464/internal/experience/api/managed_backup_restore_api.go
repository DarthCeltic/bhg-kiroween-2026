package api

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

type managedLocalBackupsResponse struct {
	SyntheticOnly     bool                                 `json:"synthetic_only"`
	ActivationAllowed bool                                 `json:"activation_allowed"`
	Backups           []privatepersonal.ManagedLocalBackup `json:"backups"`
}

type managedLocalBackupRestorePreviewRequest struct {
	ConfirmSyntheticOnly bool `json:"confirm_synthetic_only"`
}

func (h *Handler) listManagedLocalBackups(w http.ResponseWriter, r *http.Request) {
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		store, ok := h.managedLocalBackupStore(r.Context(), w)
		if !ok {
			return
		}
		backups, err := store.ListManagedLocalBackups(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the service could not verify its synthetic local backup inventory")
			return
		}
		writeJSON(w, http.StatusOK, managedLocalBackupsResponse{
			SyntheticOnly: true, ActivationAllowed: false, Backups: backups,
		})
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
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		writeError(w, http.StatusServiceUnavailable, "local backup preview is available only for the synthetic-only, unqualified storage candidate")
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

func validManagedLocalRestorePreview(preview privatepersonal.LocalRestorePreview, requestedBackupID string) bool {
	backup := preview.Backup
	if preview.QuarantineID != requestedBackupID || backup.ID != requestedBackupID ||
		!validManagedLocalBackupID(backup.ID) || backup.CreatedAt.IsZero() || backup.SizeBytes <= 0 ||
		len(backup.SHA256) != 64 || strings.ToLower(backup.SHA256) != backup.SHA256 || strings.TrimSpace(backup.EngineVersion) == "" ||
		preview.QuarantinedAt.IsZero() || preview.QuarantinedAt.Before(backup.CreatedAt) ||
		preview.State != "quarantined" || preview.DatabaseIntegrity != "verified-read-only" || preview.SchemaVersion < 1 ||
		preview.ItemCount < 0 || preview.DeletionCheckpointStatus != "not-qualified" || preview.ActivationAllowed ||
		preview.Restored || !preview.SyntheticOnly || len(preview.Blockers) == 0 {
		return false
	}
	if decoded, err := hex.DecodeString(backup.SHA256); err != nil || len(decoded) != 32 {
		return false
	}
	for _, blocker := range preview.Blockers {
		if strings.TrimSpace(blocker) == "" {
			return false
		}
	}
	return true
}
