package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const (
	portableRestoreApprovalTTL = 2 * time.Minute
	maxPortablePendingRestores = 8
	portableRestorePolicyID    = "portable-recovery-owner-restore-v1"
)

type portableRestoreReviewRequest struct {
	ConfirmExactRestore bool   `json:"confirm_exact_restore"`
	RetentionChoice     string `json:"retention_choice"`
}

type portableRestoreReviewResponse struct {
	Review        privatepersonal.PortableRestoreReview `json:"review"`
	TransactionID string                                `json:"transaction_id"`
	ApprovalID    string                                `json:"approval_id"`
	OwnerApproval ownerauth.ActionOptions               `json:"owner_approval"`
}

type portableRestoreActivationRequest struct {
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

type portableRestoreStatusRequest struct {
	CandidateID   string `json:"candidate_id"`
	TransactionID string `json:"transaction_id"`
	ApprovalID    string `json:"approval_id"`
	Retention     string `json:"retention_choice"`
}

type portableRestoreReconcileRequest struct {
	CandidateID     string `json:"candidate_id"`
	TransactionID   string `json:"transaction_id"`
	ApprovalID      string `json:"approval_id"`
	Retention       string `json:"retention_choice"`
	ConfirmContinue bool   `json:"confirm_continue_exact_transaction"`
}

type portablePendingRestoreRecord struct {
	ownerID       string
	sessionID     string
	candidateID   string
	transactionID string
	approvalID    string
	retention     string
	ceremonyID    string
	action        authority.OwnerAction
	review        privatepersonal.PortableRestoreReview
	expiresAt     time.Time
	inFlight      bool
}

func (h *Handler) reviewPortableRestoreOwnerAction(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(ownerSession gmail.OwnerSession) {
		candidateID := r.PathValue("candidateID")
		if !validManagedLocalBackupID(candidateID) {
			writeError(w, http.StatusBadRequest, "select the exact authenticated quarantine candidate")
			return
		}
		var request portableRestoreReviewRequest
		if !decodeStrictJSONLimit(w, r, &request, maxJSONBody) {
			return
		}
		if !request.ConfirmExactRestore || request.RetentionChoice != "keep-displaced-encrypted-generation" {
			writeError(w, http.StatusBadRequest, "confirm the exact restore and choose to retain the displaced encrypted generation")
			return
		}
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the service-owned exact owner-verification ceremony is unavailable")
			return
		}
		transactionID, err := newPortableRestoreToken()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "BHG could not create a service-owned restore transaction")
			return
		}
		approvalID, err := newPortableRestoreToken()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "BHG could not create a service-owned restore approval identity")
			return
		}
		review, err := owner.ReviewPortableRestore(r.Context(), candidateID, ownerSession.OwnerID,
			transactionID, approvalID, request.RetentionChoice)
		if err != nil || !validPortableRestoreOwnerReview(review, candidateID) {
			writeError(w, http.StatusConflict, "the exact restore candidate, active vault, checkpoint, and retention policy could not be revalidated")
			return
		}
		action, err := privatepersonal.PortableRestoreOwnerAction(ownerSession.OwnerID, transactionID, review)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the exact restore owner action could not be bound")
			return
		}
		digest, err := action.DigestSHA256()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the exact restore owner action could not be hashed")
			return
		}
		options, err := ceremony.BeginOwnerAction(r.Context(), action)
		if err != nil || options.Action != action || options.ActionSHA256 != digest ||
			options.CeremonyID == "" || !options.ExpiresAt.After(time.Now().UTC()) {
			writeError(w, http.StatusConflict, "a fresh owner challenge for this exact restore could not be prepared")
			return
		}
		options.Payload, err = json.Marshal(review)
		if err == nil {
			options.Evidence, err = json.Marshal(struct {
				CheckpointSHA256      string `json:"checkpoint_sha256"`
				RetentionPolicySHA256 string `json:"retention_policy_sha256"`
				PriorVaultSizeBytes   int64  `json:"prior_vault_size_bytes"`
				CandidateSizeBytes    int64  `json:"candidate_size_bytes"`
			}{review.CheckpointSHA256, review.RetentionPolicySHA256, review.PriorVaultSizeBytes, review.CandidateSizeBytes})
		}
		if err != nil || !h.rememberPortablePendingRestore(ownerSession, candidateID, transactionID,
			approvalID, request.RetentionChoice, action, review, options) {
			_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
			writeError(w, http.StatusServiceUnavailable, "BHG could not retain this short-lived owner challenge; no restore was activated")
			return
		}
		writeJSON(w, http.StatusCreated, portableRestoreReviewResponse{
			Review: review, TransactionID: transactionID, ApprovalID: approvalID, OwnerApproval: options,
		})
	})
}

func (h *Handler) activatePortableRestoreOwnerAction(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(ownerSession gmail.OwnerSession) {
		candidateID := r.PathValue("candidateID")
		if !validManagedLocalBackupID(candidateID) {
			writeError(w, http.StatusBadRequest, "select the exact reviewed restore candidate")
			return
		}
		var request portableRestoreActivationRequest
		if !decodeStrictJSONLimit(w, r, &request, 96<<10) {
			return
		}
		if request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
			writeError(w, http.StatusBadRequest, "a fresh assertion for the exact restore review is required")
			return
		}
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		recorder, ok := owner.(privatepersonal.PortableRestoreOwnerAuthorizationRecorder)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the durable exact restore-authorization authority is unavailable")
			return
		}
		ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
		if !ok {
			wipePortableRecoveryBytes(request.Assertion)
			writeError(w, http.StatusServiceUnavailable, "the service-owned exact owner-verification ceremony is unavailable")
			return
		}
		record, ok := h.beginPortablePendingRestore(ownerSession, candidateID, request.CeremonyID)
		if !ok {
			wipePortableRecoveryBytes(request.Assertion)
			writeError(w, http.StatusConflict, "this exact restore review is missing, expired, already used, or belongs to another owner session; review the current candidate again")
			return
		}
		authorized := false
		_, err := ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, record.action, request.Assertion,
			func(proof authority.VerifiedOwnerAction) error {
				if !proof.Matches(record.action) || proof.ChallengeID() != request.CeremonyID ||
					!time.Now().UTC().Before(proof.ExpiresAt()) {
					return errors.New("portable restore owner proof does not match this exact challenge")
				}
				if err := recorder.RecordPortableRestoreOwnerAuthorization(r.Context(), record.candidateID,
					record.ownerID, record.transactionID, record.approvalID, record.retention,
					record.action, proof); err != nil {
					return err
				}
				authorized = true
				return nil
			})
		wipePortableRecoveryBytes(request.Assertion)
		h.finishPortablePendingRestore(request.CeremonyID, record)
		if err != nil || !authorized {
			writeError(w, http.StatusConflict, "the exact owner authorization could not be durably recorded; review the current candidate and prepare a fresh challenge")
			return
		}
		activation, err := owner.ActivatePortableRestore(r.Context(), record.candidateID, record.ownerID,
			record.transactionID, record.approvalID, record.retention)
		if err != nil {
			writeJSON(w, http.StatusConflict, struct {
				Error         string `json:"error"`
				TransactionID string `json:"transaction_id"`
				ApprovalID    string `json:"approval_id"`
				Outcome       string `json:"outcome"`
			}{"the owner action was durably recorded, but restore activation needs exact status reconciliation", record.transactionID, record.approvalID, "unknown"})
			return
		}
		writeJSON(w, http.StatusOK, struct {
			TransactionID string                                    `json:"transaction_id"`
			ApprovalID    string                                    `json:"approval_id"`
			Activation    privatepersonal.PortableRestoreActivation `json:"activation"`
		}{record.transactionID, record.approvalID, activation})
	})
}

func (h *Handler) readPortableRestoreOwnerActionStatus(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(ownerSession gmail.OwnerSession) {
		var request portableRestoreStatusRequest
		if !decodeStrictJSONLimit(w, r, &request, maxJSONBody) {
			return
		}
		if !validPortableRestoreStatusRequest(request) {
			writeError(w, http.StatusBadRequest, "provide the exact server-issued candidate, transaction, approval, and retention selection")
			return
		}
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		reader, ok := owner.(privatepersonal.PortableRestoreOwnerActionStatusReader)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the durable restore transaction status reader is unavailable")
			return
		}
		status, err := reader.ReadPortableRestoreOwnerActionStatus(r.Context(), request.CandidateID,
			ownerSession.OwnerID, request.TransactionID, request.ApprovalID, request.Retention)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "BHG could not read the exact restore authorization and transaction state")
			return
		}
		if status.CandidateID != request.CandidateID || status.TransactionID != request.TransactionID ||
			status.ApprovalID != request.ApprovalID || status.State == "" {
			writeError(w, http.StatusServiceUnavailable, "BHG returned incomplete exact restore transaction status")
			return
		}
		writeJSON(w, http.StatusOK, status)
	})
}

func (h *Handler) reconcilePortableRestoreOwnerAction(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	h.withPassportOwner(w, r, func(ownerSession gmail.OwnerSession) {
		var request portableRestoreReconcileRequest
		if !decodeStrictJSONLimit(w, r, &request, maxJSONBody) {
			return
		}
		statusRequest := portableRestoreStatusRequest{
			CandidateID: request.CandidateID, TransactionID: request.TransactionID,
			ApprovalID: request.ApprovalID, Retention: request.Retention,
		}
		if !request.ConfirmContinue || !validPortableRestoreStatusRequest(statusRequest) {
			writeError(w, http.StatusBadRequest, "explicitly confirm continuation of the exact server-issued restore transaction")
			return
		}
		owner, ok := h.portableRecoveryOwnerForRequest(w, r.Context())
		if !ok {
			return
		}
		reconciler, ok := owner.(privatepersonal.PortableRestoreOwnerActionReconciler)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the exact restore transaction reconciler is unavailable")
			return
		}
		reader, ok := owner.(privatepersonal.PortableRestoreOwnerActionStatusReader)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "the durable restore transaction status reader is unavailable")
			return
		}
		status, err := reader.ReadPortableRestoreOwnerActionStatus(
			r.Context(), request.CandidateID, ownerSession.OwnerID, request.TransactionID, request.ApprovalID, request.Retention)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "BHG could not re-read the exact restore transaction before reconciliation")
			return
		}
		if status.State == "committed" {
			writeJSON(w, http.StatusOK, status)
			return
		}
		if status.State != "recovery-required" && status.State != "authorization-pending-no-journal" {
			writeJSON(w, http.StatusConflict, status)
			return
		}
		activation, err := reconciler.ReconcilePortableRestoreOwnerAction(r.Context(), request.CandidateID,
			ownerSession.OwnerID, request.TransactionID, request.ApprovalID, request.Retention)
		if err != nil {
			latest, readErr := reader.ReadPortableRestoreOwnerActionStatus(
				r.Context(), request.CandidateID, ownerSession.OwnerID, request.TransactionID, request.ApprovalID, request.Retention)
			if readErr == nil {
				writeJSON(w, http.StatusConflict, latest)
				return
			}
			writeError(w, http.StatusConflict, "the exact transaction remains unresolved; do not prepare another action until its status is readable")
			return
		}
		writeJSON(w, http.StatusOK, struct {
			CandidateID   string                                    `json:"candidate_id"`
			TransactionID string                                    `json:"transaction_id"`
			ApprovalID    string                                    `json:"approval_id"`
			State         string                                    `json:"state"`
			Activation    privatepersonal.PortableRestoreActivation `json:"activation"`
		}{request.CandidateID, request.TransactionID, request.ApprovalID, "committed", activation})
	})
}

func validPortableRestoreStatusRequest(request portableRestoreStatusRequest) bool {
	return validManagedLocalBackupID(request.CandidateID) && len(request.TransactionID) == 32 &&
		isLowercaseHex(request.TransactionID) && len(request.ApprovalID) == 32 &&
		isLowercaseHex(request.ApprovalID) && request.Retention == "keep-displaced-encrypted-generation"
}

func isLowercaseHex(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if !(character >= '0' && character <= '9' || character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

func (h *Handler) rememberPortablePendingRestore(
	owner gmail.OwnerSession,
	candidateID, transactionID, approvalID, retention string,
	action authority.OwnerAction,
	review privatepersonal.PortableRestoreReview,
	options ownerauth.ActionOptions,
) bool {
	if h == nil || owner.OwnerID == "" || owner.SessionID == "" || options.CeremonyID == "" ||
		!options.ExpiresAt.After(time.Now().UTC()) || !validPortableRestoreOwnerReview(review, candidateID) ||
		action.AccountIdentity != owner.OwnerID || action.PayloadSHA256 != review.ActionSHA256 {
		return false
	}
	now := time.Now().UTC()
	expiresAt := options.ExpiresAt
	if expiresAt.After(now.Add(portableRestoreApprovalTTL)) {
		expiresAt = now.Add(portableRestoreApprovalTTL)
	}
	h.portablePendingRestoreMu.Lock()
	defer h.portablePendingRestoreMu.Unlock()
	if h.portablePendingRestores == nil {
		h.portablePendingRestores = make(map[string]*portablePendingRestoreRecord)
	}
	for id, record := range h.portablePendingRestores {
		if record == nil || !record.expiresAt.After(now) {
			delete(h.portablePendingRestores, id)
		}
	}
	if len(h.portablePendingRestores) >= maxPortablePendingRestores || h.portablePendingRestores[options.CeremonyID] != nil {
		return false
	}
	h.portablePendingRestores[options.CeremonyID] = &portablePendingRestoreRecord{
		ownerID: owner.OwnerID, sessionID: owner.SessionID, candidateID: candidateID,
		transactionID: transactionID, approvalID: approvalID, retention: retention,
		ceremonyID: options.CeremonyID, action: action, review: review, expiresAt: expiresAt,
	}
	return true
}

func (h *Handler) beginPortablePendingRestore(owner gmail.OwnerSession, candidateID, ceremonyID string) (*portablePendingRestoreRecord, bool) {
	if h == nil || owner.OwnerID == "" || owner.SessionID == "" || ceremonyID == "" {
		return nil, false
	}
	h.portablePendingRestoreMu.Lock()
	defer h.portablePendingRestoreMu.Unlock()
	record := h.portablePendingRestores[ceremonyID]
	if record == nil || record.inFlight || !record.expiresAt.After(time.Now().UTC()) ||
		record.ownerID != owner.OwnerID || record.sessionID != owner.SessionID ||
		record.candidateID != candidateID || record.ceremonyID != ceremonyID {
		if record != nil && !record.expiresAt.After(time.Now().UTC()) {
			delete(h.portablePendingRestores, ceremonyID)
		}
		return nil, false
	}
	record.inFlight = true
	return record, true
}

func (h *Handler) finishPortablePendingRestore(ceremonyID string, record *portablePendingRestoreRecord) {
	if h == nil || record == nil {
		return
	}
	h.portablePendingRestoreMu.Lock()
	defer h.portablePendingRestoreMu.Unlock()
	if h.portablePendingRestores[ceremonyID] == record {
		delete(h.portablePendingRestores, ceremonyID)
	}
}

func newPortableRestoreToken() (string, error) {
	token := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, token); err != nil {
		wipePortableRecoveryBytes(token)
		return "", err
	}
	result := hex.EncodeToString(token)
	wipePortableRecoveryBytes(token)
	return result, nil
}

func validPortableRestoreOwnerReview(review privatepersonal.PortableRestoreReview, candidateID string) bool {
	return review.CandidateID == candidateID && review.VaultID != "" &&
		validSHA256(review.SnapshotSHA256) && validSHA256(review.PriorVaultSHA256) &&
		review.PriorVaultSizeBytes > 0 && review.CandidateSizeBytes > 0 &&
		review.CheckpointSequence > 0 && validSHA256(review.CheckpointSHA256) &&
		review.RetentionPolicyID == "bhg.portable-restore-retention" && review.RetentionPolicyVersion == 1 &&
		review.RetentionChoice == "keep-displaced-encrypted-generation" &&
		validSHA256(review.RetentionPolicySHA256) && validSHA256(review.ActionSHA256) &&
		!review.ActivationAllowed && !review.ReviewedAt.IsZero()
}
