package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type ownerActionCeremonyWorkflow interface {
	BeginOwnerAction(context.Context, authority.OwnerAction) (ownerauth.ActionOptions, error)
	CompleteOwnerActionWithCommit(context.Context, string, authority.OwnerAction, []byte, func(authority.VerifiedOwnerAction) error) (authority.VerifiedOwnerAction, error)
	CancelOwnerAction(context.Context, string, authority.OwnerAction) error
}

type draftApprovalOptionsRequest struct {
	ConfirmExactAction bool `json:"confirm_exact_action"`
}

type draftApprovalCompleteRequest struct {
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

type draftApprovalCancelRequest struct {
	CeremonyID string `json:"ceremony_id"`
}

func (h *Handler) beginSyntheticPayPalDraftApproval(w http.ResponseWriter, r *http.Request) {
	var request draftApprovalOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmExactAction {
		writeError(w, http.StatusBadRequest, "confirm that you have reviewed this exact synthetic Sandbox draft before starting fresh owner verification")
		return
	}
	_, ceremony, review, action, ok := h.syntheticDraftApprovalDependencies(w, r)
	if !ok {
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action {
		writeError(w, http.StatusConflict, "a fresh owner-verification challenge for this exact draft could not be prepared")
		return
	}
	options.Payload = append(json.RawMessage(nil), review.Payload...)
	options.Evidence, err = json.Marshal(review.Evidence)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the exact draft review could not be prepared for owner verification")
		return
	}
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) completeSyntheticPayPalDraftApproval(w http.ResponseWriter, r *http.Request) {
	var request draftApprovalCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a current service-issued challenge and WebAuthn assertion are required")
		return
	}
	workflow, ceremony, review, action, ok := h.syntheticDraftApprovalDependencies(w, r)
	if !ok {
		return
	}
	var receipt execution.PayPalDraftApprovalReceipt
	var approvalErr error
	frontierBlocked := false
	frontierEvidence := make([]draftPreviewEvidence, 0, len(review.Evidence))
	for _, evidence := range review.Evidence {
		frontierEvidence = append(frontierEvidence, draftPreviewEvidence{
			AssertionID: evidence.AssertionID, Version: evidence.Version, ProjectID: evidence.ProjectID,
			AgreementID: evidence.AgreementID, Predicate: evidence.Predicate, Value: evidence.Value,
			SourceID: evidence.SourceID, SourceSHA: evidence.SourceSHA256, Quote: evidence.Quote,
		})
	}
	proofErr := h.withCurrentSourceScopeProofs(r.Context(), func() error {
		status, blockers, _ := previewSourceFrontier(r.Context(), h.activity, frontierEvidence)
		if status != "checked" || len(blockers) != 0 {
			frontierBlocked = true
			return nil
		}
		_, approvalErr = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
			var approveErr error
			receipt, approveErr = workflow.ApproveSyntheticPayPalDraft(r.Context(), r.PathValue("operationID"), proof)
			return approveErr
		})
		return approvalErr
	})
	if frontierBlocked {
		writeError(w, http.StatusConflict, "current source-scope evidence no longer supports this exact draft; the owner challenge was not consumed and no approval was recorded")
		return
	}
	if proofErr != nil && approvalErr == nil {
		writeSourceScopeProofRevalidationError(w, proofErr)
		return
	}
	if approvalErr != nil {
		writeDraftApprovalError(w, approvalErr)
		return
	}
	writeJSON(w, http.StatusCreated, receipt)
}

func (h *Handler) cancelSyntheticPayPalDraftApproval(w http.ResponseWriter, r *http.Request) {
	var request draftApprovalCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" {
		writeError(w, http.StatusBadRequest, "a service-issued exact-draft challenge is required")
		return
	}
	_, ceremony, _, action, ok := h.syntheticDraftApprovalDependencies(w, r)
	if !ok {
		return
	}
	if err := ceremony.CancelOwnerAction(r.Context(), request.CeremonyID, action); err != nil {
		writeError(w, http.StatusConflict, "the exact-draft challenge could not be canceled; it expires automatically within two minutes")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) syntheticDraftApprovalDependencies(w http.ResponseWriter, r *http.Request) (PayPalDraftApprovalWorkflow, ownerActionCeremonyWorkflow, execution.PayPalDraftReview, authority.OwnerAction, bool) {
	workflow, ok := h.paypalIdentity.(PayPalDraftApprovalWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "the account-bound Sandbox draft approval workflow is not configured")
		return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "the service-owned owner-verification ceremony is not configured")
		return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
	}
	reviewer, ok := h.activity.(ExecutionDraftReviewReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "the exact local draft review is unavailable")
		return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
	}
	review, err := reviewer.LoadSyntheticPayPalDraftReview(r.Context(), r.PathValue("operationID"))
	if err != nil && writeDraftEvidenceConflictError(w, err) {
		return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
	}
	if err != nil || review.AuthorizationStatus != "pending" || review.ExecutionStatus != "draft" ||
		!review.SyntheticOnlyConfirmed || !review.ReadOnly {
		writeError(w, http.StatusConflict, "the synthetic draft is no longer pending or its exact evidence cannot be verified")
		return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
	}
	reviewAction, err := review.OwnerAction()
	if err != nil {
		writeError(w, http.StatusConflict, "the saved synthetic draft cannot be bound to an exact owner action")
		return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
	}
	currentAction, err := workflow.SyntheticPayPalDraftApprovalAction(r.Context(), review.OperationID)
	if err != nil {
		writeDraftApprovalError(w, err)
		return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
	}
	if currentAction != reviewAction {
		writeError(w, http.StatusConflict, "the linked Sandbox account or source evidence changed; refresh the exact draft review before approval")
		return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
	}
	return workflow, ceremony, review, currentAction, true
}

func writeDraftApprovalError(w http.ResponseWriter, err error) {
	if writeDraftEvidenceConflictError(w, err) {
		return
	}
	switch {
	case errors.Is(err, execution.ErrPayPalLocalIsolationNotQualified):
		writeError(w, http.StatusConflict, "same-user process isolation is not qualified; no owner approval or provider request was recorded")
	case errors.Is(err, execution.ErrPayPalNotConfigured), errors.Is(err, execution.ErrPayPalAccountIdentityNotFound),
		errors.Is(err, execution.ErrPayPalDraftReviewCapabilityRequired):
		writeError(w, http.StatusConflict, "the current Sandbox identity and active local BHG draft capability are required")
	case errors.Is(err, execution.ErrLedgerQuarantined), errors.Is(err, execution.ErrExecutionReceiptIntegrity):
		writeError(w, http.StatusConflict, "ledger or owner-proof integrity could not be verified; approval details remain unavailable")
	case errors.Is(err, ownerauth.ErrOwnerActionRejected), errors.Is(err, authority.ErrOwnerChallengeRejected):
		writeError(w, http.StatusConflict, "the fresh owner challenge was canceled, expired, replayed, or did not match; no approval or provider request was recorded")
	case errors.Is(err, execution.ErrDraftNotReady), errors.Is(err, execution.ErrApprovalRejected):
		writeError(w, http.StatusConflict, "the exact draft changed, is no longer pending, or its fresh owner verification did not match; no provider request was made")
	default:
		writeError(w, http.StatusServiceUnavailable, "the exact synthetic draft approval could not be committed; no provider request was made")
	}
}
