package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const (
	maxPortableArchiveRequestBytes = (128 << 20) + (1 << 20)
	portableRecoveryArchiveMIME    = "application/vnd.bhg.portable-recovery"
	portableRecoveryKeyHeader      = "X-BHG-Recovery-Key"
	portableRecoveryKeyOnceHeader  = "X-BHG-Recovery-Key-Once"
	portableArchiveMetadataHeader  = "X-BHG-Portable-Metadata"
	portableSyntheticConsentHeader = "X-BHG-Synthetic-Only"
	portableDeliveryProofTTL       = 5 * time.Minute
	maxPortableDeliveryProofs      = 32
	portableExportApprovalTTL      = 2 * time.Minute
	maxPortablePendingExports      = 2
)

// retireLegacyPortableZIPRecovery disables the previous ZIP export/import
// surface. BHGPR001 is the only restore-capable portable archive format.
func (h *Handler) retireLegacyPortableZIPRecovery(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	writeError(w, http.StatusGone, "legacy ZIP export and import endpoints are retired; use /api/v1/storage/legacy-zip/preview for read-only inspection or the staged BHGPR001 owner workflow for new archives")
}

type portableArchiveCreateRequest struct {
	ConfirmSyntheticOnly          bool `json:"confirm_synthetic_only"`
	ConfirmPortableExport         bool `json:"confirm_portable_export"`
	ConfirmExternalCopyLimitation bool `json:"confirm_external_copy_limitation"`
}

type portableArchiveCreateResponse struct {
	Archive       privatepersonal.PortableArchiveMetadata `json:"archive"`
	OwnerApproval ownerauth.ActionOptions                 `json:"owner_approval"`
}

type portableArchiveReleaseRequest struct {
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

type portableArchiveDeliveryConfirmationRequest struct {
	ArchiveSHA256             string `json:"archive_sha256"`
	ConfirmSavedArchiveAndKey bool   `json:"confirm_saved_archive_and_key"`
	VerificationToken         string `json:"verification_token"`
}

type portableArchiveDeliveryVerificationResponse struct {
	Archive           privatepersonal.PortableArchiveMetadata `json:"archive"`
	VerificationToken string                                  `json:"verification_token"`
	ExpiresAt         time.Time                               `json:"expires_at"`
}

type portableRecoveryOperationError struct {
	Error            string                                           `json:"error"`
	CheckpointStatus privatepersonal.PortableRecoveryCheckpointStatus `json:"checkpoint_status"`
}

type portableDeliveryProofRecord struct {
	ownerID   string
	sessionID string
	proof     privatepersonal.PortableArchiveDeliveryProof
	expiresAt time.Time
	inFlight  bool
	committed bool
}

type portablePendingExportRecord struct {
	ownerID    string
	sessionID  string
	ceremonyID string
	action     authority.OwnerAction
	export     privatepersonal.PortableArchiveExport
	expiresAt  time.Time
	inFlight   bool
}

type portableRecoveryRestorePreviewResponse struct {
	Archive             privatepersonal.PortableArchiveMetadata `json:"archive"`
	Preview             *privatepersonal.LocalRestorePreview    `json:"preview"`
	State               string                                  `json:"state"`
	OlderArchivesStatus string                                  `json:"older_archives_status"`
	FreshExportRequired bool                                    `json:"fresh_export_required"`
	ActivationAllowed   bool                                    `json:"activation_allowed"`
	Blockers            []string                                `json:"blockers"`
}

type portableRestoreCandidateDiscardRequest struct {
	CandidateID                       string `json:"candidate_id"`
	DatabaseSHA256                    string `json:"database_sha256"`
	QuarantineKeySHA256               string `json:"quarantine_key_sha256"`
	Confirmation                      string `json:"confirmation"`
	ConfirmBHGManagedCopiesOnly       bool   `json:"confirm_bhg_managed_copies_only"`
	ConfirmActiveVaultUnchanged       bool   `json:"confirm_active_vault_unchanged"`
	ConfirmNoSecureErasure            bool   `json:"confirm_no_secure_erasure"`
	ConfirmExternalArchivesUnaffected bool   `json:"confirm_external_archives_unaffected"`
}

type portableRestoreCandidateDiscardResponse struct {
	Result privatepersonal.PortableRestoreCandidateDiscardResult `json:"result"`
	Scope  string                                                `json:"scope"`
}

func (h *Handler) createPortableRecoveryArchive(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(ownerSession gmail.OwnerSession) {
		var request portableArchiveCreateRequest
		if !decodeStrictJSONLimit(w, r, &request, maxJSONBody) {
			return
		}
		if !request.ConfirmSyntheticOnly || !request.ConfirmPortableExport || !request.ConfirmExternalCopyLimitation {
			writeError(w, http.StatusBadRequest, "confirm that this is synthetic-only data, that you want one portable export, and that BHG cannot delete external copies")
			return
		}
		ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the exact owner-approval authority is unavailable; no recovery key or archive was released")
			return
		}
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		export, err := owner.CreatePortableArchive(r.Context())
		if err != nil {
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusServiceUnavailable, "BHG could not create and verify a portable synthetic archive; no recovery key was retained")
			return
		}
		defer wipePortableRecoveryBytes(export.RecoveryKey)
		defer wipePortableRecoveryBytes(export.Archive)
		if !validPortableArchiveExport(export) {
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusServiceUnavailable, "BHG did not receive a complete, verified portable archive and one-time recovery key")
			return
		}
		action, err := portableArchiveReleaseAction(ownerSession, export.Metadata)
		if err != nil {
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusServiceUnavailable, "the exact portable archive approval could not be bound")
			return
		}
		actionDigest, err := action.DigestSHA256()
		if err != nil {
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusServiceUnavailable, "the exact portable archive approval could not be hashed")
			return
		}
		options, err := ceremony.BeginOwnerAction(r.Context(), action)
		if err != nil || options.Action != action || options.ActionSHA256 != actionDigest ||
			options.CeremonyID == "" || !options.ExpiresAt.After(time.Now().UTC()) {
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusConflict, "a fresh owner challenge for this exact archive could not be prepared; no recovery key or archive was released")
			return
		}
		options.Payload, err = json.Marshal(export.Metadata)
		if err != nil {
			_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusInternalServerError, "the exact portable export review could not be serialized")
			return
		}
		options.Evidence, err = json.Marshal(struct {
			ArchiveSHA256    string `json:"archive_sha256"`
			SnapshotSHA256   string `json:"snapshot_sha256"`
			CheckpointSHA256 string `json:"checkpoint_sha256"`
			CheckpointSeq    uint64 `json:"checkpoint_sequence"`
		}{
			ArchiveSHA256: export.Metadata.ArchiveSHA256, SnapshotSHA256: export.Metadata.SnapshotSHA256,
			CheckpointSHA256: export.Metadata.CheckpointSHA256, CheckpointSeq: export.Metadata.CheckpointSequence,
		})
		if err != nil {
			_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusInternalServerError, "the portable export evidence could not be serialized")
			return
		}
		if !h.rememberPortablePendingExport(ownerSession, action, options, export) {
			_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusServiceUnavailable, "portable export approval capacity is full; no recovery key or archive was released")
			return
		}
		writeJSON(w, http.StatusCreated, portableArchiveCreateResponse{
			Archive: export.Metadata, OwnerApproval: options,
		})
	})
}

func (h *Handler) releasePortableRecoveryArchive(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(ownerSession gmail.OwnerSession) {
		archiveID := r.PathValue("archiveID")
		if !validManagedLocalBackupID(archiveID) {
			writeError(w, http.StatusBadRequest, "select the exact pending portable archive")
			return
		}
		var request portableArchiveReleaseRequest
		if !decodeStrictJSONLimit(w, r, &request, 96<<10) {
			return
		}
		if request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
			writeError(w, http.StatusBadRequest, "a fresh owner assertion is required for this exact archive")
			return
		}
		ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
		if !ok {
			wipePortableRecoveryBytes(request.Assertion)
			writeError(w, http.StatusServiceUnavailable, "the exact owner-approval authority is unavailable; no recovery key or archive was released")
			return
		}
		record, ok := h.beginPortablePendingExportRelease(ownerSession, archiveID, request.CeremonyID)
		if !ok {
			wipePortableRecoveryBytes(request.Assertion)
			writeError(w, http.StatusConflict, "this exact archive approval is missing, expired, already used, or belongs to another owner session; prepare a fresh export")
			return
		}
		approved := false
		proof, err := ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, record.action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
			if !proof.Matches(record.action) {
				return errors.New("portable export owner proof does not match the exact archive")
			}
			approved = true
			return nil
		})
		wipePortableRecoveryBytes(request.Assertion)
		if err != nil || !approved || !proof.Matches(record.action) {
			h.finishPortablePendingExport(archiveID, record, false)
			writeError(w, http.StatusConflict, "the exact owner approval failed or expired; no recovery key or archive was released")
			return
		}
		export, ok := h.finishPortablePendingExport(archiveID, record, true)
		if !ok || !validPortableArchiveExport(export) || export.Metadata.ID != archiveID {
			wipePortableRecoveryBytes(export.RecoveryKey)
			wipePortableRecoveryBytes(export.Archive)
			writeError(w, http.StatusConflict, "the exact approved archive is no longer available; prepare a fresh export and key")
			return
		}
		defer wipePortableRecoveryBytes(export.RecoveryKey)
		defer wipePortableRecoveryBytes(export.Archive)
		metadata, err := json.Marshal(export.Metadata)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "portable archive metadata could not be prepared")
			return
		}
		w.Header().Set("Content-Type", portableRecoveryArchiveMIME)
		w.Header().Set("Content-Disposition", "attachment; filename=\"bhg-portable-"+export.Metadata.ID+".bhgpr\"")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set(portableRecoveryKeyOnceHeader, hex.EncodeToString(export.RecoveryKey))
		w.Header().Set(portableArchiveMetadataHeader, base64.RawURLEncoding.EncodeToString(metadata))
		w.Header().Set("Content-Length", strconv.FormatInt(int64(len(export.Archive)), 10))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(export.Archive)
	})
}

func (h *Handler) confirmPortableRecoveryArchiveDelivery(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(ownerSession gmail.OwnerSession) {
		archiveID := r.PathValue("archiveID")
		if !validManagedLocalBackupID(archiveID) {
			writeError(w, http.StatusBadRequest, "select the exact pending portable archive")
			return
		}
		var request portableArchiveDeliveryConfirmationRequest
		if !decodeStrictJSONLimit(w, r, &request, maxJSONBody) {
			return
		}
		if !request.ConfirmSavedArchiveAndKey || !validSHA256(request.ArchiveSHA256) || !validPortableDeliveryToken(request.VerificationToken) {
			writeError(w, http.StatusBadRequest, "verify the saved archive and re-enter its one-time key before confirming this recovery pair")
			return
		}
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		proof, proofKey, alreadyCommitted, ok := h.beginPortableDeliveryProof(ownerSession, archiveID, request.ArchiveSHA256, request.VerificationToken)
		if !ok {
			writeError(w, http.StatusConflict, "the saved archive proof is missing, expired, already in use, or belongs to another owner session; verify the saved file and key again")
			return
		}
		if alreadyCommitted {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err := owner.ConfirmPortableArchiveExport(r.Context(), proof); err != nil {
			h.finishPortableDeliveryProof(proofKey, false)
			h.writePortableRecoveryCheckpointError(w, http.StatusServiceUnavailable, r.Context(), owner,
				"BHG could not verify confirmation of this exact archive; review the checkpoint status before retrying the saved pair")
			return
		}
		h.finishPortableDeliveryProof(proofKey, true)
		w.WriteHeader(http.StatusNoContent)
	})
}

func (h *Handler) verifyPortableRecoveryArchiveDelivery(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(ownerSession gmail.OwnerSession) {
		archiveID := r.PathValue("archiveID")
		if !validManagedLocalBackupID(archiveID) {
			writeError(w, http.StatusBadRequest, "select the exact pending portable archive")
			return
		}
		if !hasPortableRecoverySyntheticConsent(r) {
			writeError(w, http.StatusBadRequest, "confirm that the selected archive contains synthetic test data only")
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != portableRecoveryArchiveMIME && mediaType != "application/octet-stream" {
			writeError(w, http.StatusUnsupportedMediaType, "select the saved BHG portable-recovery archive")
			return
		}
		keyValues := r.Header.Values(portableRecoveryKeyHeader)
		if len(keyValues) != 1 || len(keyValues[0]) != 64 {
			writeError(w, http.StatusBadRequest, "re-enter the 64-character recovery key saved separately from this archive")
			return
		}
		recoveryKey, err := hex.DecodeString(keyValues[0])
		if err != nil || len(recoveryKey) != 32 {
			wipePortableRecoveryBytes(recoveryKey)
			writeError(w, http.StatusBadRequest, "re-enter the 64-character recovery key saved separately from this archive")
			return
		}
		defer wipePortableRecoveryBytes(recoveryKey)
		archive, ok := readPortableArchiveRequest(w, r)
		if !ok {
			return
		}
		defer wipePortableRecoveryBytes(archive)
		archiveDigest := sha256.Sum256(archive)
		archiveSHA256 := hex.EncodeToString(archiveDigest[:])
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		proof, err := owner.VerifyPortableArchiveDelivery(r.Context(), archiveID, archiveSHA256, archive, recoveryKey)
		if err != nil {
			h.writePortableRecoveryCheckpointError(w, http.StatusUnprocessableEntity, r.Context(), owner,
				"BHG could not authenticate this saved archive, key, and pending freshness checkpoint")
			return
		}
		if !validPortableArchiveMetadata(proof.Metadata) || proof.Metadata.ID != archiveID ||
			proof.Metadata.ArchiveSHA256 != archiveSHA256 || !proof.Metadata.OwnerConfirmationRequired ||
			proof.Metadata.FreshnessStatus != "awaiting-owner-confirmation" ||
			!validSHA256(proof.CheckpointSHA256) || !validSHA256(proof.SourceVaultSHA256) {
			writeError(w, http.StatusServiceUnavailable, "BHG did not return a complete proof for this pending archive")
			return
		}
		token, expiresAt, err := h.rememberPortableDeliveryProof(ownerSession, proof)
		if err != nil {
			h.writePortableRecoveryCheckpointError(w, http.StatusServiceUnavailable, r.Context(), owner,
				"BHG could not hold a short-lived owner-session proof")
			return
		}
		writeJSON(w, http.StatusOK, portableArchiveDeliveryVerificationResponse{
			Archive: proof.Metadata, VerificationToken: token, ExpiresAt: expiresAt,
		})
	})
}

func (h *Handler) writePortableRecoveryCheckpointError(
	w http.ResponseWriter,
	statusCode int,
	ctx context.Context,
	owner privatepersonal.PortableRecoveryOwner,
	message string,
) {
	status := privatepersonal.PortableRecoveryCheckpointStatus{State: "unverified"}
	reader, ok := owner.(privatepersonal.PortableRecoveryCheckpointStatusReader)
	if ok {
		observed, err := reader.ReadPortableRecoveryCheckpointStatus(ctx)
		if err == nil && observed.State == "verified-current" && observed.Sequence > 0 && validSHA256(observed.SHA256) {
			status = observed
		}
	}
	writeJSON(w, statusCode, portableRecoveryOperationError{Error: message, CheckpointStatus: status})
}

func (h *Handler) previewPortableRecoveryArchive(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		if !hasPortableRecoverySyntheticConsent(r) {
			writeError(w, http.StatusBadRequest, "confirm that the imported archive contains synthetic test data only")
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != portableRecoveryArchiveMIME && mediaType != "application/octet-stream" {
			writeError(w, http.StatusUnsupportedMediaType, "select a BHG portable-recovery archive")
			return
		}
		keyValues := r.Header.Values(portableRecoveryKeyHeader)
		if len(keyValues) != 1 || len(keyValues[0]) != 64 {
			writeError(w, http.StatusBadRequest, "enter the 64-character recovery key for this archive")
			return
		}
		recoveryKey, err := hex.DecodeString(keyValues[0])
		if err != nil || len(recoveryKey) != 32 {
			wipePortableRecoveryBytes(recoveryKey)
			writeError(w, http.StatusBadRequest, "enter the 64-character recovery key for this archive")
			return
		}
		defer wipePortableRecoveryBytes(recoveryKey)
		archive, ok := readPortableArchiveRequest(w, r)
		if !ok {
			return
		}
		defer wipePortableRecoveryBytes(archive)
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		preview, err := owner.PreviewPortableArchive(r.Context(), archive, recoveryKey)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "the archive or recovery key could not be authenticated for a synthetic quarantine preview; no active data was changed")
			return
		}
		if !validPortableRestorePreview(preview, archive) {
			writeError(w, http.StatusServiceUnavailable, "BHG did not return complete quarantine evidence for the synthetic archive")
			return
		}
		response := portableRecoveryRestorePreviewResponse{
			Archive: preview.Archive, State: preview.State, OlderArchivesStatus: preview.OlderArchivesStatus,
			FreshExportRequired: preview.FreshExportRequired, ActivationAllowed: false, Blockers: preview.Blockers,
		}
		if preview.State != "stale" {
			readOnlyPreview := preview.Preview
			response.Preview = &readOnlyPreview
		}
		writeJSON(w, http.StatusOK, response)
	})
}

func (h *Handler) listPortableRestoreCandidates(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		reader, ok := owner.(privatepersonal.PortableRestoreCandidateInventoryReader)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the service-owned candidate inventory is unavailable; no quarantine files were changed")
			return
		}
		inventory, err := reader.ReadPortableRestoreCandidateInventory(r.Context())
		if err != nil || !validPortableRestoreCandidateInventory(inventory) {
			writeError(w, http.StatusServiceUnavailable, "BHG could not verify a complete portable-restore candidate inventory")
			return
		}
		writeJSON(w, http.StatusOK, inventory)
	})
}

func (h *Handler) discardPortableRestoreCandidate(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	var request portableRestoreCandidateDiscardRequest
	if !decodeStrictJSONLimit(w, r, &request, 8<<10) {
		return
	}
	candidateID := r.PathValue("candidateID")
	if !validManagedLocalBackupID(candidateID) || request.CandidateID != candidateID ||
		!validSHA256(request.DatabaseSHA256) ||
		(request.QuarantineKeySHA256 != "" && !validSHA256(request.QuarantineKeySHA256)) ||
		request.Confirmation != "DISCARD "+candidateID || !request.ConfirmBHGManagedCopiesOnly ||
		!request.ConfirmActiveVaultUnchanged || !request.ConfirmNoSecureErasure || !request.ConfirmExternalArchivesUnaffected {
		writeError(w, http.StatusBadRequest, "review the exact candidate ID and digests, then confirm the BHG-managed-copy deletion scope")
		return
	}
	h.withPassportOwner(w, r, func(_ gmail.OwnerSession) {
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		discarder, ok := owner.(privatepersonal.PortableRestoreCandidateDiscarder)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the service-owned exact candidate discard workflow is unavailable; nothing was removed")
			return
		}
		result, err := discarder.DiscardPortableRestoreCandidate(
			r.Context(), candidateID, request.DatabaseSHA256, request.QuarantineKeySHA256,
		)
		if err != nil {
			writeError(w, http.StatusConflict, "the exact candidate could not be discarded or verified; review the quarantine inventory before any retry")
			return
		}
		if result.CandidateID != candidateID || result.DatabaseSHA256 != request.DatabaseSHA256 ||
			result.QuarantineKeySHA256 != request.QuarantineKeySHA256 || !result.Removed || !result.ReadbackVerified ||
			result.ActiveVaultChanged || result.SecureErasure || result.ExternalArchivesAffected || result.RemainingCandidateCount < 0 {
			writeError(w, http.StatusServiceUnavailable, "BHG did not return exact readback evidence for the requested candidate scope")
			return
		}
		writeJSON(w, http.StatusOK, portableRestoreCandidateDiscardResponse{
			Result: result, Scope: "bhg-managed-quarantine-and-generation-copies-only",
		})
	})
}

func (h *Handler) rememberPortableDeliveryProof(
	owner gmail.OwnerSession,
	proof privatepersonal.PortableArchiveDeliveryProof,
) (string, time.Time, error) {
	if h == nil || strings.TrimSpace(owner.OwnerID) == "" || strings.TrimSpace(owner.SessionID) == "" {
		return "", time.Time{}, errors.New("portable archive proof requires a current owner session")
	}
	tokenBytes := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, tokenBytes); err != nil {
		wipePortableRecoveryBytes(tokenBytes)
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(tokenBytes)
	tokenDigest := sha256.Sum256(tokenBytes)
	wipePortableRecoveryBytes(tokenBytes)
	key := hex.EncodeToString(tokenDigest[:])
	now := time.Now().UTC()
	expiresAt := now.Add(portableDeliveryProofTTL)
	h.portableDeliveryProofMu.Lock()
	defer h.portableDeliveryProofMu.Unlock()
	if h.portableDeliveryProofs == nil {
		h.portableDeliveryProofs = make(map[string]*portableDeliveryProofRecord)
	}
	for existingKey, record := range h.portableDeliveryProofs {
		if record == nil || !record.inFlight && !record.expiresAt.After(now) {
			delete(h.portableDeliveryProofs, existingKey)
		}
	}
	if len(h.portableDeliveryProofs) >= maxPortableDeliveryProofs {
		return "", time.Time{}, errors.New("portable archive proof capacity is full")
	}
	h.portableDeliveryProofs[key] = &portableDeliveryProofRecord{
		ownerID: owner.OwnerID, sessionID: owner.SessionID, proof: proof, expiresAt: expiresAt,
	}
	return token, expiresAt, nil
}

func (h *Handler) beginPortableDeliveryProof(
	owner gmail.OwnerSession,
	archiveID string,
	archiveSHA256 string,
	token string,
) (privatepersonal.PortableArchiveDeliveryProof, string, bool, bool) {
	if h == nil || !validPortableDeliveryToken(token) || owner.OwnerID == "" || owner.SessionID == "" {
		return privatepersonal.PortableArchiveDeliveryProof{}, "", false, false
	}
	tokenBytes, err := hex.DecodeString(token)
	if err != nil || len(tokenBytes) != 32 {
		wipePortableRecoveryBytes(tokenBytes)
		return privatepersonal.PortableArchiveDeliveryProof{}, "", false, false
	}
	tokenDigest := sha256.Sum256(tokenBytes)
	wipePortableRecoveryBytes(tokenBytes)
	key := hex.EncodeToString(tokenDigest[:])
	h.portableDeliveryProofMu.Lock()
	defer h.portableDeliveryProofMu.Unlock()
	record := h.portableDeliveryProofs[key]
	if record == nil || record.inFlight || !record.expiresAt.After(time.Now().UTC()) ||
		record.ownerID != owner.OwnerID || record.sessionID != owner.SessionID ||
		record.proof.Metadata.ID != archiveID || record.proof.Metadata.ArchiveSHA256 != archiveSHA256 {
		if record != nil && !record.expiresAt.After(time.Now().UTC()) {
			delete(h.portableDeliveryProofs, key)
		}
		return privatepersonal.PortableArchiveDeliveryProof{}, "", false, false
	}
	if record.committed {
		return record.proof, key, true, true
	}
	record.inFlight = true
	return record.proof, key, false, true
}

func (h *Handler) finishPortableDeliveryProof(key string, committed bool) {
	if h == nil || key == "" {
		return
	}
	h.portableDeliveryProofMu.Lock()
	defer h.portableDeliveryProofMu.Unlock()
	if committed {
		if record := h.portableDeliveryProofs[key]; record != nil {
			record.inFlight = false
			record.committed = true
		}
		return
	}
	if record := h.portableDeliveryProofs[key]; record != nil {
		if !record.expiresAt.After(time.Now().UTC()) {
			delete(h.portableDeliveryProofs, key)
			return
		}
		record.inFlight = false
	}
}

func validPortableDeliveryToken(token string) bool {
	if len(token) != 64 || token != strings.ToLower(token) {
		return false
	}
	decoded, err := hex.DecodeString(token)
	wipePortableRecoveryBytes(decoded)
	return err == nil && len(decoded) == 32
}

func (h *Handler) portableRecoveryOwnerForRequest(w http.ResponseWriter, ctx context.Context) (privatepersonal.PortableRecoveryOwner, bool) {
	statusStore := h.portableRecoveryStatusStore
	if statusStore == nil && h.passportStore != nil {
		statusStore = h.passportStore
	}
	if nilPortableRecoveryOwner(h.portableRecoveryOwner) || nilPortableRecoveryStatusReader(statusStore) {
		writeError(w, http.StatusServiceUnavailable, "the service-owned portable recovery workflow is unavailable; no archive was opened")
		return nil, false
	}
	status, err := statusStore.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.Locked || status.RealDataImportAllowed {
		writeError(w, http.StatusServiceUnavailable, "portable recovery is available only for the unlocked synthetic-only storage candidate")
		return nil, false
	}
	return h.portableRecoveryOwner, true
}

func readPortableArchiveRequest(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	limited := http.MaxBytesReader(w, r.Body, maxPortableArchiveRequestBytes)
	archive, err := io.ReadAll(limited)
	if err != nil {
		wipePortableRecoveryBytes(archive)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "the portable archive exceeds BHG's size limit")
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

func hasPortableRecoverySyntheticConsent(r *http.Request) bool {
	values := r.Header.Values(portableSyntheticConsentHeader)
	return len(values) == 1 && values[0] == "true"
}

func validPortableArchiveExport(export privatepersonal.PortableArchiveExport) bool {
	if len(export.RecoveryKey) != 32 || len(export.Archive) < 36 || int64(len(export.Archive)) > maxPortableArchiveRequestBytes ||
		!validPortableArchiveMetadata(export.Metadata) || export.Metadata.ArchiveSizeBytes != int64(len(export.Archive)) {
		return false
	}
	digest := sha256.Sum256(export.Archive)
	return hex.EncodeToString(digest[:]) == export.Metadata.ArchiveSHA256
}

func validPortableArchiveMetadata(metadata privatepersonal.PortableArchiveMetadata) bool {
	if len(metadata.ID) != 32 || metadata.ID != strings.ToLower(metadata.ID) || metadata.CreatedAt.IsZero() ||
		metadata.ArchiveSizeBytes <= 0 || !validSHA256(metadata.ArchiveSHA256) ||
		metadata.SnapshotSizeBytes <= 0 || metadata.SnapshotSizeBytes > 128<<20 || !validSHA256(metadata.SnapshotSHA256) ||
		strings.TrimSpace(metadata.EngineVersion) == "" || len(metadata.EngineVersion) > 128 || strings.ContainsAny(metadata.EngineVersion, "\r\n") ||
		metadata.CheckpointSequence == 0 || metadata.FreshnessStatus == "" {
		return false
	}
	if metadata.OwnerConfirmationRequired != (metadata.FreshnessStatus == "awaiting-owner-confirmation") {
		return false
	}
	_, err := hex.DecodeString(metadata.ID)
	return err == nil
}

func portableArchiveReleaseAction(
	owner gmail.OwnerSession,
	metadata privatepersonal.PortableArchiveMetadata,
) (authority.OwnerAction, error) {
	if owner.OwnerID == "" || owner.SessionID == "" || !validPortableArchiveMetadata(metadata) ||
		!metadata.OwnerConfirmationRequired || metadata.FreshnessStatus != "awaiting-owner-confirmation" ||
		!validSHA256(metadata.CheckpointSHA256) || !validSHA256(metadata.SourceVaultSHA256) {
		return authority.OwnerAction{}, errors.New("portable archive is not bound to a pending exact-pair checkpoint")
	}
	payload, err := json.Marshal(struct {
		OwnerID            string `json:"owner_id"`
		SessionID          string `json:"session_id"`
		ArchiveID          string `json:"archive_id"`
		ArchiveSHA256      string `json:"archive_sha256"`
		SnapshotSHA256     string `json:"snapshot_sha256"`
		CheckpointSHA256   string `json:"checkpoint_sha256"`
		CheckpointSequence uint64 `json:"checkpoint_sequence"`
		SourceVaultSHA256  string `json:"source_vault_sha256"`
		SyntheticOnly      bool   `json:"synthetic_only"`
		ExternalCopyNotice bool   `json:"external_copy_notice"`
	}{
		OwnerID: owner.OwnerID, SessionID: owner.SessionID, ArchiveID: metadata.ID,
		ArchiveSHA256: metadata.ArchiveSHA256, SnapshotSHA256: metadata.SnapshotSHA256,
		CheckpointSHA256: metadata.CheckpointSHA256, CheckpointSequence: metadata.CheckpointSequence,
		SourceVaultSHA256: metadata.SourceVaultSHA256, SyntheticOnly: true, ExternalCopyNotice: true,
	})
	if err != nil {
		return authority.OwnerAction{}, err
	}
	payloadDigest := sha256.Sum256(payload)
	return authority.OwnerAction{
		ActionID: "portable-export:" + metadata.ID, Operation: "release_portable_recovery_archive",
		AccountIdentity: owner.OwnerID, PayloadSHA256: hex.EncodeToString(payloadDigest[:]),
		EvidenceSHA256: metadata.CheckpointSHA256, PolicyID: "portable-recovery-owner-export-v1", PolicyVersion: 1,
	}, nil
}

func (h *Handler) rememberPortablePendingExport(
	owner gmail.OwnerSession,
	action authority.OwnerAction,
	options ownerauth.ActionOptions,
	export privatepersonal.PortableArchiveExport,
) bool {
	if h == nil || owner.OwnerID == "" || owner.SessionID == "" || options.CeremonyID == "" ||
		options.ExpiresAt.IsZero() || !options.ExpiresAt.After(time.Now().UTC()) ||
		!validPortableArchiveExport(export) {
		return false
	}
	now := time.Now().UTC()
	expiresAt := options.ExpiresAt
	if expiresAt.After(now.Add(portableExportApprovalTTL)) {
		expiresAt = now.Add(portableExportApprovalTTL)
	}
	h.portablePendingExportMu.Lock()
	defer h.portablePendingExportMu.Unlock()
	if h.portablePendingExports == nil {
		h.portablePendingExports = make(map[string]*portablePendingExportRecord)
	}
	for id, record := range h.portablePendingExports {
		if record == nil || !record.expiresAt.After(now) {
			if record != nil {
				wipePortableRecoveryBytes(record.export.RecoveryKey)
				wipePortableRecoveryBytes(record.export.Archive)
			}
			delete(h.portablePendingExports, id)
		}
	}
	if len(h.portablePendingExports) >= maxPortablePendingExports || h.portablePendingExports[export.Metadata.ID] != nil {
		return false
	}
	pendingExport := export
	pendingExport.Archive = append([]byte(nil), export.Archive...)
	pendingExport.RecoveryKey = append([]byte(nil), export.RecoveryKey...)
	h.portablePendingExports[export.Metadata.ID] = &portablePendingExportRecord{
		ownerID: owner.OwnerID, sessionID: owner.SessionID, ceremonyID: options.CeremonyID,
		action: action, export: pendingExport, expiresAt: expiresAt,
	}
	return true
}

func (h *Handler) beginPortablePendingExportRelease(
	owner gmail.OwnerSession,
	archiveID string,
	ceremonyID string,
) (*portablePendingExportRecord, bool) {
	if h == nil || owner.OwnerID == "" || owner.SessionID == "" {
		return nil, false
	}
	h.portablePendingExportMu.Lock()
	defer h.portablePendingExportMu.Unlock()
	record := h.portablePendingExports[archiveID]
	if record != nil && !record.expiresAt.After(time.Now().UTC()) {
		wipePortableRecoveryBytes(record.export.RecoveryKey)
		wipePortableRecoveryBytes(record.export.Archive)
		delete(h.portablePendingExports, archiveID)
		return nil, false
	}
	if record == nil || record.inFlight ||
		record.ownerID != owner.OwnerID || record.sessionID != owner.SessionID || record.ceremonyID != ceremonyID {
		return nil, false
	}
	record.inFlight = true
	return record, true
}

func (h *Handler) finishPortablePendingExport(
	archiveID string,
	record *portablePendingExportRecord,
	released bool,
) (privatepersonal.PortableArchiveExport, bool) {
	if h == nil || record == nil {
		return privatepersonal.PortableArchiveExport{}, false
	}
	h.portablePendingExportMu.Lock()
	if h.portablePendingExports[archiveID] != record {
		h.portablePendingExportMu.Unlock()
		return privatepersonal.PortableArchiveExport{}, false
	}
	delete(h.portablePendingExports, archiveID)
	export := record.export
	record.export = privatepersonal.PortableArchiveExport{}
	h.portablePendingExportMu.Unlock()
	if !released {
		wipePortableRecoveryBytes(export.RecoveryKey)
		wipePortableRecoveryBytes(export.Archive)
		return privatepersonal.PortableArchiveExport{}, false
	}
	return export, true
}

func validPortableRestoreCandidateInventory(inventory privatepersonal.PortableRestoreCandidateInventory) bool {
	if !inventory.Complete || inventory.Candidates == nil || len(inventory.Candidates) > 32 {
		return false
	}
	seen := make(map[string]bool, len(inventory.Candidates))
	for _, candidate := range inventory.Candidates {
		if !validManagedLocalBackupID(candidate.CandidateID) || seen[candidate.CandidateID] ||
			candidate.Role != "quarantined-unactivated" && candidate.Role != "displaced-retained" && candidate.Role != "legacy-unknown" ||
			!validSHA256(candidate.DatabaseSHA256) || candidate.DatabaseSizeBytes <= 0 || candidate.DatabaseSizeBytes > 128<<20 ||
			!validSHA256(candidate.KeyEnvelopeSHA256) || candidate.KeyEnvelopeSizeBytes <= 0 || candidate.KeyEnvelopeSizeBytes > 64<<10+12 ||
			len(candidate.DiscardBlockers) > 8 {
			return false
		}
		seen[candidate.CandidateID] = true
		if candidate.QuarantineDatabasePresent {
			if !validSHA256(candidate.QuarantineDatabaseSHA256) || candidate.QuarantineDatabaseSizeBytes <= 0 ||
				candidate.QuarantineDatabaseSizeBytes > 128<<20 {
				return false
			}
		} else if candidate.QuarantineDatabaseSHA256 != "" || candidate.QuarantineDatabaseSizeBytes != 0 {
			return false
		}
		if candidate.QuarantineKeyPresent {
			if !validSHA256(candidate.QuarantineKeySHA256) || candidate.QuarantineKeySizeBytes <= 0 || candidate.QuarantineKeySizeBytes > 64<<10+12 {
				return false
			}
		} else if candidate.QuarantineKeySHA256 != "" || candidate.QuarantineKeySizeBytes != 0 {
			return false
		}
		for _, blocker := range candidate.DiscardBlockers {
			if strings.TrimSpace(blocker) == "" || len(blocker) > 128 || strings.ContainsAny(blocker, "\r\n") {
				return false
			}
		}
		if candidate.CanDiscard && (candidate.Role != "quarantined-unactivated" || len(candidate.DiscardBlockers) != 0 ||
			!candidate.QuarantineDatabasePresent || candidate.DatabaseSHA256 != candidate.QuarantineDatabaseSHA256 ||
			candidate.DatabaseSizeBytes != candidate.QuarantineDatabaseSizeBytes ||
			candidate.QuarantineKeyPresent && (candidate.KeyEnvelopeSHA256 != candidate.QuarantineKeySHA256 ||
				candidate.KeyEnvelopeSizeBytes != candidate.QuarantineKeySizeBytes)) {
			return false
		}
	}
	return true
}

func validPortableRestorePreview(preview privatepersonal.PortableRestorePreview, archive []byte) bool {
	if !validPortableArchiveMetadata(preview.Archive) || preview.Archive.ArchiveSizeBytes != int64(len(archive)) ||
		preview.State != "quarantined" && preview.State != "stale" || preview.OlderArchivesStatus == "" ||
		preview.ActivationAllowed || len(preview.Blockers) == 0 {
		return false
	}
	for _, blocker := range preview.Blockers {
		if strings.TrimSpace(blocker) == "" || len(blocker) > 512 || strings.ContainsAny(blocker, "\r\n") {
			return false
		}
	}
	archiveDigest := sha256.Sum256(archive)
	if hex.EncodeToString(archiveDigest[:]) != preview.Archive.ArchiveSHA256 {
		return false
	}
	if preview.State == "stale" {
		return isEmptyPortableLocalRestorePreview(preview.Preview)
	}
	localPreview := preview.Preview
	return validManagedLocalBackupID(localPreview.QuarantineID) && validPortableCandidateBackupMetadata(localPreview.Backup, preview.Archive) &&
		!localPreview.QuarantinedAt.IsZero() && !localPreview.QuarantinedAt.Before(localPreview.Backup.CreatedAt) &&
		localPreview.Blockers != nil && len(localPreview.Blockers) > 0 && localPreview.State == "quarantined" &&
		localPreview.DatabaseIntegrity == "verified-read-only" && localPreview.SchemaVersion >= 1 &&
		localPreview.ItemCount >= 0 && localPreview.DeletionCheckpointStatus != "" &&
		!localPreview.ActivationAllowed && !localPreview.Restored && localPreview.SyntheticOnly &&
		portableRecoveryBlockersValid(localPreview.Blockers)
}

func validPortableCandidateBackupMetadata(backup privatepersonal.ManagedLocalBackup, archive privatepersonal.PortableArchiveMetadata) bool {
	return validManagedLocalBackupID(backup.ID) && backup.ID == archive.ID && !backup.CreatedAt.IsZero() &&
		backup.CreatedAt.Equal(archive.CreatedAt) && backup.SizeBytes == archive.SnapshotSizeBytes &&
		backup.SHA256 == archive.SnapshotSHA256 && backup.EngineVersion == archive.EngineVersion &&
		backup.Availability == "" && backup.AvailabilityReason == "" && backup.Receipt == nil
}

func isEmptyPortableLocalRestorePreview(preview privatepersonal.LocalRestorePreview) bool {
	return preview.QuarantineID == "" && preview.Backup.ID == "" && preview.Backup.CreatedAt.IsZero() &&
		preview.Backup.SizeBytes == 0 && preview.Backup.SHA256 == "" && preview.Backup.EngineVersion == "" &&
		preview.QuarantinedAt.IsZero() && preview.State == "" && preview.DatabaseIntegrity == "" &&
		preview.SchemaVersion == 0 && preview.StoreRevision == 0 && preview.ItemCount == 0 &&
		preview.DeletionCheckpointStatus == "" && !preview.ActivationAllowed && !preview.Restored &&
		!preview.SyntheticOnly && len(preview.Blockers) == 0
}

func portableRecoveryBlockersValid(blockers []string) bool {
	if len(blockers) == 0 {
		return false
	}
	for _, blocker := range blockers {
		if strings.TrimSpace(blocker) == "" || len(blocker) > 512 || strings.ContainsAny(blocker, "\r\n") {
			return false
		}
	}
	return true
}

func validSHA256(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func setNoStoreHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
}

func wipePortableRecoveryBytes(value []byte) {
	for index := range value {
		value[index] = 0
	}
}
