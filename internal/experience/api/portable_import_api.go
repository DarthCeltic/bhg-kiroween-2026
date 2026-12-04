package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const (
	portableImportRecoveryKeyHeader = "X-BHG-Recovery-Key"
	portableImportSyntheticHeader   = "X-BHG-Synthetic-Only"
	maxPortableImportBytes          = protectedarchive.MaxArchiveBytes
)

func (h *Handler) previewManagedPortableImport(w http.ResponseWriter, r *http.Request) {
	setPortableImportNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		if !hasPortableImportSyntheticConsent(r) {
			writeError(w, http.StatusBadRequest, "confirm that the selected archive contains synthetic test data only")
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/zip" && mediaType != "application/octet-stream" {
			writeError(w, http.StatusUnsupportedMediaType, "select an earlier BHG ZIP portable export for read-only preview")
			return
		}
		keyValues := r.Header.Values(portableImportRecoveryKeyHeader)
		if len(keyValues) != 1 || !validPortableRecoveryKeyDisplay([]byte(keyValues[0])) {
			writeError(w, http.StatusBadRequest, "enter the 43-character recovery key saved separately from this earlier ZIP export")
			return
		}
		recoveryKey := []byte(keyValues[0])
		defer wipeSensitiveBytes(recoveryKey)

		archive, ok := readPortableImportArchive(w, r)
		if !ok {
			return
		}
		defer wipeSensitiveBytes(archive)

		store, ok := h.managedLocalBackupStore(r.Context(), w)
		if !ok {
			return
		}
		previewer, ok := store.(privatepersonal.PortableArchivePreviewer)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "this BHG host cannot preview a portable archive in protected quarantine")
			return
		}
		preview, err := previewer.PreviewManagedPortableArchive(r.Context(), archive, recoveryKey)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "the archive or recovery key could not be authenticated for a read-only quarantine preview; the active vault was not changed")
			return
		}
		archiveDigest := sha256.Sum256(archive)
		if !validManagedPortableArchivePreview(preview, hex.EncodeToString(archiveDigest[:])) {
			writeError(w, http.StatusServiceUnavailable, "the protected service did not return complete metadata-only quarantine evidence")
			return
		}
		writeJSON(w, http.StatusOK, preview)
	})
}

func readPortableImportArchive(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	archive, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(maxPortableImportBytes)))
	if err != nil {
		wipeSensitiveBytes(archive)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "the portable archive exceeds BHG's bounded archive limit")
		} else {
			writeError(w, http.StatusBadRequest, "BHG could not read the selected portable archive")
		}
		return nil, false
	}
	if len(archive) == 0 {
		writeError(w, http.StatusBadRequest, "select a non-empty portable archive")
		return nil, false
	}
	return archive, true
}

func hasPortableImportSyntheticConsent(r *http.Request) bool {
	values := r.Header.Values(portableImportSyntheticHeader)
	return len(values) == 1 && values[0] == "true"
}

func validManagedPortableArchivePreview(preview privatepersonal.PortableArchivePreview, archiveSHA256 string) bool {
	if !validManagedLocalBackupID(preview.ArchiveID) || preview.QuarantineID != preview.ArchiveID ||
		strings.TrimSpace(preview.VaultID) == "" || len(preview.VaultID) > 128 || preview.Generation == 0 ||
		preview.ArchiveSHA256 != archiveSHA256 || !validManagedSHA256(preview.VaultPayloadSHA256) ||
		preview.QuarantinedAt.IsZero() || preview.State != "quarantined" ||
		preview.DatabaseIntegrity != "verified-read-only" || strings.TrimSpace(preview.EngineVersion) == "" ||
		preview.SchemaVersion < 1 || preview.ItemCount < 0 || preview.ContentClassification != "unverified" ||
		preview.DeletionCheckpointStatus != "not-qualified" || preview.ActivationAllowed || len(preview.Blockers) == 0 {
		return false
	}
	for _, blocker := range preview.Blockers {
		if strings.TrimSpace(blocker) == "" || len(blocker) > 512 || strings.ContainsAny(blocker, "\r\n") {
			return false
		}
	}
	return true
}

func setPortableImportNoStoreHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
}
