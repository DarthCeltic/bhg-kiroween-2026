package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const (
	continuityFullForgetScope      = "one-active-continuity-item-and-all-bhg-managed-backup-and-retained-generation-copies"
	continuityFullForgetActionID   = "bhg.storage.full-forget.v1"
	continuityFullForgetOperation  = "storage.full_forget_exact_scope"
	continuityFullForgetPolicyID   = "bhg.storage.full-forget.exact-scope.v1"
	continuityFullForgetPendingTTL = 5 * time.Minute
	continuityFullForgetMaxPending = 32
)

// ContinuityFullForgetWorkflow is an optional service-owned facade over the
// protected-storage coordinator. A runtime must leave it unconfigured until
// both the storage adapter and exact owner-approval authority are qualified.
// Confirm receives the proof minted by the existing, single-use owner-action
// ceremony so an adapter can bind coordinator approval to that exact action.
type ContinuityFullForgetWorkflow interface {
	Status(context.Context) (ContinuityFullForgetStatus, error)
	Review(context.Context, string, string, string) (ContinuityFullForgetReview, error)
	Confirm(context.Context, string, string, ContinuityFullForgetReview, authority.OwnerAction, authority.VerifiedOwnerAction) (ContinuityFullForgetReceipt, error)
	OperationStatus(context.Context, string, string) (ContinuityFullForgetOperationStatus, error)
	Reconcile(context.Context, string, string, authority.OwnerAction, authority.VerifiedOwnerAction) (ContinuityFullForgetReceipt, error)
}

type ContinuityFullForgetStatus struct {
	Available              bool     `json:"available"`
	StorageQualified       bool     `json:"storage_qualified"`
	OwnerApprovalQualified bool     `json:"owner_approval_qualified"`
	SyntheticOnly          bool     `json:"synthetic_only"`
	Blockers               []string `json:"blockers"`
}

// ContinuityFullForgetReview is metadata only. The owner-session digest binds
// the review to a service session but is omitted from renderer responses.
type ContinuityFullForgetReview struct {
	OperationID                   string `json:"operation_id"`
	OwnerSessionSHA256            string `json:"-"`
	StoreID                       string `json:"store_id"`
	StoreRevision                 uint64 `json:"store_revision"`
	ItemID                        string `json:"item_id"`
	ItemVersion                   int    `json:"item_version"`
	ItemSHA256                    string `json:"item_sha256"`
	InventorySHA256               string `json:"inventory_sha256"`
	BackupCount                   int    `json:"backup_count"`
	RetainedGenerationCount       int    `json:"retained_generation_count"`
	RetainedGenerationTargetCount int    `json:"retained_generation_target_count"`
	ActionSHA256                  string `json:"action_sha256"`
	Scope                         string `json:"scope"`
}

type ContinuityFullForgetReceipt struct {
	Version                                 int       `json:"version"`
	OperationID                             string    `json:"operation_id"`
	Scope                                   string    `json:"scope"`
	StoreID                                 string    `json:"store_id"`
	StoreRevisionBefore                     uint64    `json:"store_revision_before"`
	StoreRevisionAfter                      uint64    `json:"store_revision_after"`
	ItemID                                  string    `json:"item_id"`
	ItemSHA256                              string    `json:"item_sha256"`
	InventorySHA256Before                   string    `json:"inventory_sha256_before"`
	InventorySHA256After                    string    `json:"inventory_sha256_after"`
	BackupCopiesReviewed                    int       `json:"backup_copies_reviewed"`
	BackupCopiesRewritten                   int       `json:"backup_copies_rewritten"`
	RetainedGenerationsReviewed             int       `json:"retained_generations_reviewed"`
	RetainedGenerationsRewritten            int       `json:"retained_generations_rewritten"`
	ActiveItemAbsent                        bool      `json:"active_item_absent"`
	TargetAbsentFromEveryBackup             bool      `json:"target_absent_from_every_backup"`
	TargetAbsentFromEveryRetainedGeneration bool      `json:"target_absent_from_every_retained_generation"`
	InventoryComplete                       bool      `json:"inventory_complete"`
	ExternalCopiesAffected                  bool      `json:"external_copies_affected"`
	SecureErasure                           bool      `json:"secure_erasure"`
	RollbackProtection                      bool      `json:"rollback_protection"`
	IndependentFreshnessQualified           bool      `json:"independent_freshness_qualified"`
	CompletedAt                             time.Time `json:"completed_at"`
	ReceiptSHA256                           string    `json:"receipt_sha256"`
}

type ContinuityFullForgetOperationStatus struct {
	State              string                       `json:"state"`
	Review             ContinuityFullForgetReview   `json:"review"`
	Receipt            *ContinuityFullForgetReceipt `json:"receipt,omitempty"`
	OwnerBindingSHA256 string                       `json:"-"`
}

type fullForgetPendingRecord struct {
	ownerSessionID     string
	ownerBindingSHA256 string
	review             ContinuityFullForgetReview
	action             authority.OwnerAction
	ceremonyID         string
	expiresAt          time.Time
	reconciliation     bool
}

type fullForgetReviewRequest struct {
	ItemID            string `json:"item_id"`
	ExpectedVersion   int    `json:"expected_version"`
	ConfirmExactScope bool   `json:"confirm_exact_scope"`
}

type fullForgetOperationRequest struct {
	OperationID       string `json:"operation_id"`
	ConfirmExactScope bool   `json:"confirm_exact_scope"`
}

type fullForgetCompleteRequest struct {
	OperationID       string          `json:"operation_id"`
	CeremonyID        string          `json:"ceremony_id"`
	ConfirmExactScope bool            `json:"confirm_exact_scope"`
	Assertion         json.RawMessage `json:"assertion"`
}

type fullForgetCancelRequest struct {
	OperationID string `json:"operation_id"`
	CeremonyID  string `json:"ceremony_id"`
}

type fullForgetReconcileRequest struct {
	OperationID       string `json:"operation_id"`
	ConfirmExactScope bool   `json:"confirm_exact_scope"`
}

type fullForgetReviewResponse struct {
	Review ContinuityFullForgetReview `json:"review"`
}

type fullForgetCompleteResponse struct {
	Receipt ContinuityFullForgetReceipt `json:"receipt"`
}

// ConfigureContinuityFullForgetWorkflow attaches a qualified service-owned
// workflow before the API is exposed. Normal product startup deliberately
// does not call this while owner-approval qualification is outstanding.
func ConfigureContinuityFullForgetWorkflow(handler http.Handler, workflow ContinuityFullForgetWorkflow) error {
	if nilContinuityFullForgetWorkflow(workflow) {
		return errors.New("a service-owned full-forget workflow is required")
	}
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable == nil || closeable.api == nil {
		return errors.New("full-forget requires a service-owned BHG API handler")
	}
	if !nilContinuityFullForgetWorkflow(closeable.api.fullForgetWorkflow) {
		return errors.New("BHG full-forget is already configured")
	}
	closeable.api.fullForgetWorkflow = workflow
	closeable.api.fullForgetPending = make(map[string]*fullForgetPendingRecord)
	return nil
}

func nilContinuityFullForgetWorkflow(workflow ContinuityFullForgetWorkflow) bool {
	if workflow == nil {
		return true
	}
	value := reflect.ValueOf(workflow)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func (h *Handler) fullForgetStatus(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	if _, ok := h.fullForgetRequestOwnerSessionID(w, r); !ok {
		return
	}
	status := ContinuityFullForgetStatus{
		Available: false, StorageQualified: false, OwnerApprovalQualified: false,
		Blockers: []string{"protected full-forget coordinator is not configured", "exact production owner-approval authority is not qualified"},
	}
	if !nilContinuityFullForgetWorkflow(h.fullForgetWorkflow) {
		configured, err := h.fullForgetWorkflow.Status(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "the protected full-forget qualification status is unavailable")
			return
		}
		status = configured
		if status.Blockers == nil {
			status.Blockers = []string{}
		}
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) reviewFullForget(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	sessionID, ok := h.fullForgetRequestOwnerSessionID(w, r)
	if !ok {
		return
	}
	var request fullForgetReviewRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmExactScope || !validFullForgetItemID(request.ItemID) || request.ExpectedVersion < 1 {
		writeError(w, http.StatusBadRequest, "select the current item and confirm review of its exact active, backup, and retained-generation scope")
		return
	}
	workflow, ok := h.readyFullForgetWorkflow(w, r.Context())
	if !ok {
		return
	}
	ownerBindingSHA256, ok := h.fullForgetRequestOwnerBindingSHA256(w, r)
	if !ok {
		return
	}
	operationID, err := newFullForgetOperationID()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "BHG could not create a full-forget review handle")
		return
	}
	review, err := workflow.Review(r.Context(), operationID, sessionID, request.ItemID)
	if err != nil || !validContinuityFullForgetReview(review) || review.OperationID != operationID ||
		review.OwnerSessionSHA256 != fullForgetOwnerSessionDigest(sessionID) || review.ItemID != request.ItemID || review.ItemVersion != request.ExpectedVersion {
		writeError(w, http.StatusConflict, "the exact current item and complete managed-copy inventory could not be reviewed; no removal was authorized")
		return
	}
	if !h.rememberFullForgetReview(sessionID, ownerBindingSHA256, review, false) {
		writeError(w, http.StatusServiceUnavailable, "full-forget review capacity is full; no removal was authorized")
		return
	}
	writeJSON(w, http.StatusCreated, fullForgetReviewResponse{Review: review})
}

func (h *Handler) fullForgetOperationStatus(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	if _, ok := h.fullForgetRequestOwnerSessionID(w, r); !ok {
		return
	}
	ownerBindingSHA256, ok := h.fullForgetRequestOwnerBindingSHA256(w, r)
	if !ok {
		return
	}
	if nilContinuityFullForgetWorkflow(h.fullForgetWorkflow) {
		writeError(w, http.StatusServiceUnavailable, "the protected full-forget operation journal is unavailable")
		return
	}
	operationID := strings.TrimSpace(r.URL.Query().Get("operation_id"))
	if operationID != "" && !validManagedLocalBackupID(operationID) {
		writeError(w, http.StatusBadRequest, "provide a valid exact saved full-forget operation ID")
		return
	}
	status, err := h.fullForgetWorkflow.OperationStatus(r.Context(), ownerBindingSHA256, operationID)
	if err != nil {
		// Do not distinguish an absent operation from a record bound to another owner.
		writeError(w, http.StatusNotFound, "no recoverable full-forget operation is available for this owner")
		return
	}
	if !validContinuityFullForgetOperationStatus(status, ownerBindingSHA256, operationID) {
		writeError(w, http.StatusServiceUnavailable, "the protected full-forget operation status could not be verified")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func validContinuityFullForgetOperationStatus(status ContinuityFullForgetOperationStatus, ownerBindingSHA256, operationID string) bool {
	if status.OwnerBindingSHA256 != ownerBindingSHA256 || !validContinuityFullForgetReview(status.Review) ||
		(operationID != "" && status.Review.OperationID != operationID) {
		return false
	}
	switch status.State {
	case "prepared", "active-removed", "backups-rewriting", "verified", "complete", "journal-recovery-pending":
	default:
		return false
	}
	if status.State == "complete" {
		return status.Receipt != nil && validContinuityFullForgetReceipt(*status.Receipt, status.Review)
	}
	return status.Receipt == nil
}

func (h *Handler) beginFullForget(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	sessionID, ok := h.fullForgetRequestOwnerSessionID(w, r)
	if !ok {
		return
	}
	var request fullForgetOperationRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmExactScope || !validManagedLocalBackupID(request.OperationID) {
		writeError(w, http.StatusBadRequest, "confirm owner verification for the exact reviewed full-forget operation")
		return
	}
	record, ok := h.fullForgetReviewForSession(sessionID, request.OperationID)
	if !ok || !record.ceremonyIDIsEmpty() {
		writeError(w, http.StatusConflict, "the exact full-forget review expired or already has an owner challenge; refresh the scope")
		return
	}
	if _, ok := h.readyFullForgetWorkflow(w, r.Context()); !ok {
		return
	}
	if !h.prepareFullForgetOwnerChallenge(w, r, sessionID, record.review) {
		h.finishFullForgetReview(sessionID, request.OperationID, "")
	}
}

func (h *Handler) beginFullForgetReconciliation(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	sessionID, ok := h.fullForgetRequestOwnerSessionID(w, r)
	if !ok {
		return
	}
	ownerBindingSHA256, ok := h.fullForgetRequestOwnerBindingSHA256(w, r)
	if !ok {
		return
	}
	var request fullForgetReconcileRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmExactScope || !validManagedLocalBackupID(request.OperationID) {
		writeError(w, http.StatusBadRequest, "confirm owner verification for the exact saved full-forget operation")
		return
	}
	workflow, ok := h.readyFullForgetWorkflow(w, r.Context())
	if !ok {
		return
	}
	status, err := workflow.OperationStatus(r.Context(), ownerBindingSHA256, request.OperationID)
	if err != nil || !validContinuityFullForgetOperationStatus(status, ownerBindingSHA256, request.OperationID) {
		writeError(w, http.StatusNotFound, "no recoverable full-forget operation is available for this owner")
		return
	}
	if status.State == "complete" || status.Receipt != nil {
		writeError(w, http.StatusConflict, "the saved full-forget operation is already complete; read its verified receipt")
		return
	}
	if !h.rememberFullForgetReview(sessionID, ownerBindingSHA256, status.Review, true) {
		writeError(w, http.StatusServiceUnavailable, "full-forget review capacity is full; no reconciliation was authorized")
		return
	}
	if !h.prepareFullForgetOwnerChallenge(w, r, sessionID, status.Review) {
		h.finishFullForgetReview(sessionID, status.Review.OperationID, "")
		return
	}
}

func (h *Handler) prepareFullForgetOwnerChallenge(w http.ResponseWriter, r *http.Request, sessionID string, review ContinuityFullForgetReview) bool {
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || ceremony == nil {
		writeError(w, http.StatusServiceUnavailable, "the exact owner-action ceremony is unavailable; no item was removed")
		return false
	}
	action := fullForgetOwnerAction(review)
	actionDigest, err := action.DigestSHA256()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the exact full-forget owner action could not be bound")
		return false
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.ActionSHA256 != actionDigest || options.CeremonyID == "" || !options.ExpiresAt.After(time.Now().UTC()) {
		writeError(w, http.StatusConflict, "a fresh owner challenge for this exact full-forget scope could not be prepared")
		return false
	}
	options.Payload, err = json.Marshal(review)
	if err != nil {
		_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
		writeError(w, http.StatusInternalServerError, "the exact full-forget review could not be displayed")
		return false
	}
	options.Evidence, err = json.Marshal(struct {
		InventorySHA256         string `json:"inventory_sha256"`
		BackupCount             int    `json:"backup_count"`
		RetainedGenerationCount int    `json:"retained_generation_count"`
		Scope                   string `json:"scope"`
	}{review.InventorySHA256, review.BackupCount, review.RetainedGenerationCount, review.Scope})
	if err != nil {
		_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
		writeError(w, http.StatusInternalServerError, "the exact full-forget inventory evidence could not be displayed")
		return false
	}
	if !h.bindFullForgetChallenge(sessionID, review.OperationID, options.CeremonyID, action) {
		_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
		writeError(w, http.StatusConflict, "the exact full-forget review expired before its owner challenge was prepared")
		return false
	}
	writeJSON(w, http.StatusCreated, options)
	return true
}

func (h *Handler) completeFullForget(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	sessionID, ok := h.fullForgetRequestOwnerSessionID(w, r)
	if !ok {
		return
	}
	var request fullForgetCompleteRequest
	if !decodeStrictJSONLimit(w, r, &request, 96<<10) {
		return
	}
	if !request.ConfirmExactScope || !validManagedLocalBackupID(request.OperationID) || request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "confirm the exact reviewed scope and provide its fresh owner assertion")
		return
	}
	record, ok := h.fullForgetReviewForSession(sessionID, request.OperationID)
	if !ok || record.ceremonyID != request.CeremonyID {
		writeError(w, http.StatusConflict, "the full-forget challenge is missing, expired, already used, or belongs to another owner session")
		return
	}
	workflow, ok := h.readyFullForgetWorkflow(w, r.Context())
	if !ok {
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || ceremony == nil {
		writeError(w, http.StatusServiceUnavailable, "the exact owner-action ceremony is unavailable; no item was removed")
		return
	}
	var receipt ContinuityFullForgetReceipt
	proof, err := ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, record.action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		if !proof.Matches(record.action) || proof.ChallengeID() != request.CeremonyID || !time.Now().Before(proof.ExpiresAt()) {
			return errors.New("owner-action proof does not match the live full-forget challenge")
		}
		var verified ContinuityFullForgetReceipt
		var err error
		if record.reconciliation {
			verified, err = workflow.Reconcile(r.Context(), record.ownerBindingSHA256, request.OperationID, record.action, proof)
		} else {
			verified, err = workflow.Confirm(r.Context(), sessionID, record.ownerBindingSHA256, record.review, record.action, proof)
		}
		if err != nil || !validContinuityFullForgetReceipt(verified, record.review) {
			return errors.New("full-forget coordinator did not verify the exact reviewed scope")
		}
		receipt = verified
		return nil
	})
	if err != nil || !proof.Matches(record.action) || !validContinuityFullForgetReceipt(receipt, record.review) {
		h.finishFullForgetReview(sessionID, request.OperationID, request.CeremonyID)
		writeError(w, http.StatusConflict, "the exact owner approval or full-forget readback failed; reload the current item list before another review")
		return
	}
	h.finishFullForgetReview(sessionID, request.OperationID, request.CeremonyID)
	writeJSON(w, http.StatusOK, fullForgetCompleteResponse{Receipt: receipt})
}

func (h *Handler) cancelFullForget(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	sessionID, ok := h.fullForgetRequestOwnerSessionID(w, r)
	if !ok {
		return
	}
	var request fullForgetCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !validManagedLocalBackupID(request.OperationID) || request.CeremonyID == "" {
		writeError(w, http.StatusBadRequest, "provide the exact pending full-forget review and ceremony")
		return
	}
	record, ok := h.fullForgetReviewForSession(sessionID, request.OperationID)
	if !ok || record.ceremonyID != request.CeremonyID {
		writeError(w, http.StatusConflict, "the exact full-forget challenge is no longer pending")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || ceremony == nil || ceremony.CancelOwnerAction(r.Context(), request.CeremonyID, record.action) != nil {
		writeError(w, http.StatusConflict, "the exact full-forget challenge could not be cancelled")
		return
	}
	h.finishFullForgetReview(sessionID, request.OperationID, request.CeremonyID)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) fullForgetRequestOwnerSessionID(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r != nil {
		if sessionID, ok := r.Context().Value(activeOwnerSessionIDContextKey{}).(string); ok && sessionID != "" {
			return sessionID, true
		}
	}
	sessionID, err := h.currentOwnerSessionID(r.Context(), r)
	if err != nil || sessionID == "" {
		writeError(w, http.StatusUnauthorized, "a current BHG owner session is required for full-forget review")
		return "", false
	}
	return sessionID, true
}

func (h *Handler) fullForgetRequestOwnerBindingSHA256(w http.ResponseWriter, r *http.Request) (string, bool) {
	session, err := h.currentOwnerSession(r.Context(), r)
	if err != nil || session.OwnerID() == "" {
		writeError(w, http.StatusUnauthorized, "a current BHG owner session is required for full-forget recovery")
		return "", false
	}
	return fullForgetOwnerBindingDigest(session.OwnerID()), true
}

func (h *Handler) readyFullForgetWorkflow(w http.ResponseWriter, ctx context.Context) (ContinuityFullForgetWorkflow, bool) {
	if nilContinuityFullForgetWorkflow(h.fullForgetWorkflow) {
		writeError(w, http.StatusServiceUnavailable, "the protected full-forget coordinator and qualified owner-approval authority are unavailable")
		return nil, false
	}
	status, err := h.fullForgetWorkflow.Status(ctx)
	if err != nil || !status.Available || !status.StorageQualified || !status.OwnerApprovalQualified || len(status.Blockers) > 0 {
		writeError(w, http.StatusServiceUnavailable, "full-forget is unavailable until protected storage and exact owner-approval authority are qualified")
		return nil, false
	}
	return h.fullForgetWorkflow, true
}

func (h *Handler) rememberFullForgetReview(ownerSessionID, ownerBindingSHA256 string, review ContinuityFullForgetReview, reconciliation bool) bool {
	if h == nil || !validSHA256(ownerBindingSHA256) {
		return false
	}
	h.fullForgetPendingMu.Lock()
	defer h.fullForgetPendingMu.Unlock()
	if h.fullForgetPending == nil {
		h.fullForgetPending = make(map[string]*fullForgetPendingRecord)
	}
	now := time.Now()
	for id, pending := range h.fullForgetPending {
		if pending == nil || !now.Before(pending.expiresAt) {
			delete(h.fullForgetPending, id)
		}
	}
	if len(h.fullForgetPending) >= continuityFullForgetMaxPending {
		return false
	}
	if _, exists := h.fullForgetPending[review.OperationID]; exists {
		return false
	}
	h.fullForgetPending[review.OperationID] = &fullForgetPendingRecord{
		ownerSessionID: ownerSessionID, ownerBindingSHA256: ownerBindingSHA256, review: review,
		expiresAt: now.Add(continuityFullForgetPendingTTL), reconciliation: reconciliation,
	}
	return true
}

func (h *Handler) fullForgetReviewForSession(ownerSessionID, operationID string) (*fullForgetPendingRecord, bool) {
	if h == nil || ownerSessionID == "" || operationID == "" {
		return nil, false
	}
	h.fullForgetPendingMu.Lock()
	defer h.fullForgetPendingMu.Unlock()
	record := h.fullForgetPending[operationID]
	if record == nil || record.ownerSessionID != ownerSessionID || !time.Now().Before(record.expiresAt) {
		delete(h.fullForgetPending, operationID)
		return nil, false
	}
	copy := *record
	return &copy, true
}

func (h *Handler) bindFullForgetChallenge(ownerSessionID, operationID, ceremonyID string, action authority.OwnerAction) bool {
	h.fullForgetPendingMu.Lock()
	defer h.fullForgetPendingMu.Unlock()
	record := h.fullForgetPending[operationID]
	if record == nil || record.ownerSessionID != ownerSessionID || !time.Now().Before(record.expiresAt) || record.ceremonyID != "" {
		return false
	}
	record.ceremonyID = ceremonyID
	record.action = action
	return true
}

func (h *Handler) finishFullForgetReview(ownerSessionID, operationID, ceremonyID string) {
	h.fullForgetPendingMu.Lock()
	defer h.fullForgetPendingMu.Unlock()
	if record := h.fullForgetPending[operationID]; record != nil && record.ownerSessionID == ownerSessionID && record.ceremonyID == ceremonyID {
		delete(h.fullForgetPending, operationID)
	}
}

func (record *fullForgetPendingRecord) ceremonyIDIsEmpty() bool {
	return record != nil && record.ceremonyID == ""
}

func newFullForgetOperationID() (string, error) {
	var value [16]byte
	if _, err := io.ReadFull(rand.Reader, value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func fullForgetOwnerAction(review ContinuityFullForgetReview) authority.OwnerAction {
	return authority.OwnerAction{
		ActionID: continuityFullForgetActionID, Operation: continuityFullForgetOperation,
		AccountIdentity: "bhg-protected-vault:" + review.StoreID,
		PayloadSHA256:   review.ActionSHA256, EvidenceSHA256: review.InventorySHA256,
		PolicyID: continuityFullForgetPolicyID, PolicyVersion: 1,
	}
}

func fullForgetOwnerSessionDigest(sessionID string) string {
	digest := sha256.Sum256([]byte(sessionID))
	return hex.EncodeToString(digest[:])
}

func fullForgetOwnerBindingDigest(ownerID string) string {
	digest := sha256.Sum256([]byte("bhg.storage.full-forget.owner-binding.v1\x00" + ownerID))
	return hex.EncodeToString(digest[:])
}

func validContinuityFullForgetReview(review ContinuityFullForgetReview) bool {
	return validManagedLocalBackupID(review.OperationID) && validSHA256(review.OwnerSessionSHA256) &&
		strings.TrimSpace(review.StoreID) == review.StoreID && review.StoreID != "" && len(review.StoreID) <= 128 &&
		review.StoreRevision > 0 && validFullForgetItemID(review.ItemID) && review.ItemVersion > 0 &&
		validSHA256(review.ItemSHA256) && validSHA256(review.InventorySHA256) &&
		review.BackupCount >= 0 && review.BackupCount <= 64 &&
		review.RetainedGenerationCount >= 0 && review.RetainedGenerationCount <= 64 &&
		review.RetainedGenerationTargetCount >= 0 && review.RetainedGenerationTargetCount <= review.RetainedGenerationCount &&
		validSHA256(review.ActionSHA256) && review.Scope == continuityFullForgetScope
}

func validFullForgetItemID(value string) bool {
	return strings.TrimSpace(value) == value && value != "" && len(value) <= 128 && !strings.ContainsAny(value, "\x00\r\n")
}

func validContinuityFullForgetReceipt(receipt ContinuityFullForgetReceipt, review ContinuityFullForgetReview) bool {
	return receipt.Version == 3 && receipt.OperationID == review.OperationID && receipt.Scope == review.Scope &&
		receipt.StoreID == review.StoreID && receipt.StoreRevisionBefore == review.StoreRevision && receipt.StoreRevisionAfter > review.StoreRevision &&
		receipt.ItemID == review.ItemID && receipt.ItemSHA256 == review.ItemSHA256 &&
		receipt.InventorySHA256Before == review.InventorySHA256 && validSHA256(receipt.InventorySHA256After) &&
		receipt.BackupCopiesReviewed == review.BackupCount && receipt.BackupCopiesRewritten >= 0 && receipt.BackupCopiesRewritten <= review.BackupCount &&
		receipt.RetainedGenerationsReviewed == review.RetainedGenerationCount &&
		receipt.RetainedGenerationsRewritten == review.RetainedGenerationTargetCount &&
		receipt.ActiveItemAbsent && receipt.TargetAbsentFromEveryBackup && receipt.TargetAbsentFromEveryRetainedGeneration &&
		receipt.InventoryComplete && !receipt.ExternalCopiesAffected && !receipt.SecureErasure && !receipt.RollbackProtection &&
		!receipt.IndependentFreshnessQualified && !receipt.CompletedAt.IsZero() && validSHA256(receipt.ReceiptSHA256)
}
