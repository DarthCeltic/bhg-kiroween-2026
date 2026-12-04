package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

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
	readiness, blocker := h.currentSyntheticDraftPreChallengeReadiness(r, r.PathValue("operationID"))
	if blocker != "" {
		writeError(w, http.StatusConflict, blocker+" No owner challenge was prepared and no provider request was made.")
		return
	}
	if !syntheticDraftPreChallengeReady(readiness) {
		writeError(w, http.StatusConflict, "the four independent current execution prerequisites are not qualified for this exact draft; no owner challenge was prepared")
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
	h.completeSyntheticPayPalDraftAction(w, r, false)
}

func (h *Handler) completeSyntheticPayPalDraftCreate(w http.ResponseWriter, r *http.Request) {
	h.completeSyntheticPayPalDraftAction(w, r, true)
}

func (h *Handler) completeSyntheticPayPalDraftAction(w http.ResponseWriter, r *http.Request, create bool) {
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
	readiness, blocker := h.currentSyntheticDraftPreChallengeReadiness(r, r.PathValue("operationID"))
	if blocker != "" {
		writeError(w, http.StatusConflict, blocker+" The owner challenge was not consumed and no provider request was made.")
		return
	}
	if !syntheticDraftPreChallengeReady(readiness) {
		writeError(w, http.StatusConflict, "the four independent current execution prerequisites are no longer qualified for this exact draft; the owner challenge was not consumed and no approval or provider request was committed")
		return
	}
	var createWorkflow PayPalDraftCreateWorkflow
	if create {
		var configured bool
		createWorkflow, configured = workflow.(PayPalDraftCreateWorkflow)
		if !configured {
			writeError(w, http.StatusServiceUnavailable, "the execution-owned Sandbox draft create workflow is not configured")
			return
		}
	}
	var receipt execution.PayPalDraftApprovalReceipt
	var createReceipt *execution.PayPalDraftCreateReceipt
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
			if create {
				created, err := createWorkflow.ApproveAndCreateSyntheticPayPalDraft(r.Context(), r.PathValue("operationID"), proof)
				if err != nil {
					return err
				}
				createReceipt = &created
				return nil
			}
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
		if create {
			writeDraftCreateError(w, approvalErr)
		} else {
			writeDraftApprovalError(w, approvalErr)
		}
		return
	}
	if createReceipt != nil {
		writeJSON(w, http.StatusCreated, createReceipt)
		return
	}
	writeJSON(w, http.StatusCreated, receipt)
}

func (h *Handler) currentSyntheticDraftPreChallengeReadiness(
	r *http.Request,
	operationID string,
) (execution.DispatchReadiness, string) {
	readiness := h.currentDispatchReadiness(r)
	now := time.Now().UTC()
	var firstBlocker string
	if blocker := h.applyCurrentPayPalCompositePermissionForDraft(r, operationID, &readiness); blocker != "" {
		applySyntheticPreChallengeGateBlocker(&readiness, "provider_permission", "paypal_account_permission_v1", blocker, now)
		firstBlocker = blocker
	}
	evaluator, ok := h.activity.(interface {
		EvaluateCurrentDraftDurableReconciliationGate(context.Context, string, time.Time) (execution.DispatchGateEvaluation, error)
	})
	if !ok {
		blocker := "The execution ledger does not provide a trusted current durable-reconciliation check; no owner challenge was prepared."
		applySyntheticPreChallengeGateBlocker(&readiness, "durable_reconciliation_ready", "bhg_durable_reconciliation_v1", blocker, now)
		if firstBlocker == "" {
			firstBlocker = blocker
		}
		return readiness, firstBlocker
	}
	evaluation, err := evaluator.EvaluateCurrentDraftDurableReconciliationGate(r.Context(), operationID, now)
	if err != nil {
		blocker := "The execution ledger could not verify current durable-reconciliation readiness; no owner challenge was prepared."
		applySyntheticPreChallengeGateBlocker(&readiness, "durable_reconciliation_ready", "bhg_durable_reconciliation_v1", blocker, now)
		if firstBlocker == "" {
			firstBlocker = blocker
		}
		return readiness, firstBlocker
	}
	durableGateFound := false
	for index := range readiness.Gates {
		gate := &readiness.Gates[index]
		if gate.Code == "durable_reconciliation_ready" {
			durableGateFound = true
			if !execution.ApplyDispatchGateEvaluation(gate, evaluation, now) {
				if firstBlocker == "" {
					firstBlocker = gate.Reason
				}
			}
			break
		}
	}
	if !durableGateFound {
		if firstBlocker == "" {
			firstBlocker = "The durable-reconciliation gate is missing from this build; no owner challenge was prepared."
		}
		return readiness, firstBlocker
	}
	if firstBlocker != "" {
		return readiness, firstBlocker
	}
	if !syntheticDraftPreChallengeReady(readiness) {
		return readiness, syntheticDraftPreChallengeBlocker(readiness)
	}
	return readiness, ""
}

func applySyntheticPreChallengeGateBlocker(
	readiness *execution.DispatchReadiness,
	gateCode string,
	evaluatorID string,
	blocker string,
	now time.Time,
) {
	if readiness == nil || blocker == "" || now.IsZero() {
		return
	}
	for index := range readiness.Gates {
		gate := &readiness.Gates[index]
		if gate.Code != gateCode {
			continue
		}
		execution.ApplyDispatchGateEvaluation(gate, execution.DispatchGateEvaluation{
			GateCode: gateCode, EvaluatorID: evaluatorID, Outcome: execution.DispatchGateEvaluationUnavailable,
			Reason: blocker, Blocker: blocker, EvaluatedAt: now.UTC(),
		}, now.UTC())
		return
	}
}

func syntheticDraftPreChallengeBlocker(readiness execution.DispatchReadiness) string {
	for _, gate := range readiness.Gates {
		switch gate.Code {
		case "adapter_qualified", "provider_permission", "user_capability", "durable_reconciliation_ready":
			if gate.Status != "qualified" {
				if gate.Reason != "" {
					return gate.Reason
				}
				return "A required exact-draft prerequisite is not qualified; no owner challenge was prepared."
			}
		}
	}
	return "A required exact-draft prerequisite is missing or duplicated; no owner challenge was prepared."
}

// applyCurrentPayPalCompositePermissionForDraft refreshes only the exact
// provider_permission prerequisite before an owner challenge or approval
// completion. The service reopens and verifies the current protected evidence;
// this helper never calls a provider or changes another gate.
func (h *Handler) applyCurrentPayPalCompositePermissionForDraft(
	r *http.Request,
	operationID string,
	readiness *execution.DispatchReadiness,
) string {
	if h == nil || readiness == nil || operationID == "" {
		return "The exact draft identity is unavailable; provider permission remains unqualified."
	}
	recorder, ok := h.paypalIdentity.(paypalCompositePermissionGateRecorder)
	if !ok || nilPayPalAPIConfiguration(recorder) {
		// Keep test/alternate evaluators on their existing six-gate contract.
		// The installed service's trusted PayPal identity linker implements this
		// operation-bound verifier; absent it, the ordinary readiness check below
		// still has to provide a qualified provider_permission gate.
		return ""
	}
	result, err := recorder.RecordCurrentPayPalCompositePermissionGateForDraft(
		r.Context(), operationID, paypalPermissionAssessmentFreshnessPolicy(), time.Now().UTC(),
	)
	if err != nil {
		return "The current seller/app evidence could not be verified for this exact draft; provider permission remains unqualified."
	}
	var gate *execution.DispatchGate
	for index := range readiness.Gates {
		if readiness.Gates[index].Code == "provider_permission" {
			gate = &readiness.Gates[index]
			break
		}
	}
	if gate == nil || !execution.ApplyPayPalCompositePermissionGateResult(gate, operationID, result, time.Now().UTC()) {
		if len(result.Blockers) != 0 {
			return strings.Join(result.Blockers, " ")
		}
		return "The current seller/app evidence did not qualify provider permission for this exact draft."
	}
	return ""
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
		if h.writeStaleApprovalPrecheck(w, r.Context(), review.OperationID) {
			return nil, nil, execution.PayPalDraftReview{}, authority.OwnerAction{}, false
		}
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

// writeStaleApprovalPrecheck resolves the exact saved approval ID from the
// read-only operation status and asks the ledger to verify that ID directly.
// This keeps stale-amendment refusal ahead of owner challenge and transport;
// the UI never receives or needs the one-use nonce.
func (h *Handler) writeStaleApprovalPrecheck(w http.ResponseWriter, ctx context.Context, operationID string) bool {
	byOperation, ok := h.activity.(ExecutionExactActionApprovalReadinessReader)
	byID, byIDOK := h.activity.(ExecutionExactActionApprovalByIDReadinessReader)
	if !ok || !byIDOK || operationID == "" {
		return false
	}
	readiness, err := byOperation.ReadExactActionApprovalReadiness(ctx, operationID)
	if err != nil || readiness.ApprovalID == "" || readiness.Status != "stale" {
		return false
	}
	exact, err := byID.ReadExactActionApprovalReadinessByID(ctx, readiness.ApprovalID)
	if err != nil || exact.ApprovalID != readiness.ApprovalID || exact.Status != "stale" || len(exact.Blockers) == 0 {
		return false
	}
	writeError(w, http.StatusConflict, exact.Blockers[0]+" No provider request was made; refresh the corrected draft and require fresh owner approval.")
	return true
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
		writeError(w, http.StatusConflict, "the fresh owner challenge was canceled, expired, replayed, or did not match; no invoice Create request was sent")
	case errors.Is(err, execution.ErrDraftNotReady), errors.Is(err, execution.ErrApprovalRejected):
		writeError(w, http.StatusConflict, "the exact draft changed, is no longer pending, or its fresh owner verification did not match; no invoice Create request was sent")
	default:
		writeError(w, http.StatusServiceUnavailable, "the exact synthetic draft approval could not be committed; no invoice Create request was sent")
	}
}

func writeDraftCreateError(w http.ResponseWriter, err error) {
	if execution.PayPalDraftOutcomePersistenceFailed(err) {
		if execution.PayPalDraftCreateWasDefinitivelyRejected(err) {
			writeError(w, http.StatusServiceUnavailable, "PayPal definitively responded to the invoice Create request, but BHG could not confirm the durable outcome record; do not retry or start another operation until the saved activity is reconciled")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "the invoice Create outcome may have reached PayPal, but BHG could not confirm its durable outcome record; do not retry. Stop and reconcile the exact operation before another action")
		return
	}
	if errors.Is(err, execution.ErrPayPalQualificationBlockedBeforeAttempt) {
		writeError(w, http.StatusConflict, "PayPal Sandbox qualification evidence is missing, stale, or mismatched. The combined approval/Create transaction rolled back before an approval or attempt was committed, and no provider request was made. Qualification review and consent are separate; resolve them, then start a fresh owner-verification ceremony")
		return
	}
	if execution.PayPalDraftCreateMayHaveReachedProvider(err) {
		writeError(w, http.StatusConflict, "the create outcome is UNKNOWN and may have reached PayPal; do not retry. Refresh activity and use read-only exact reconciliation before taking another action")
		return
	}
	if errors.Is(err, execution.ErrPayPalReadbackMismatch) {
		writeError(w, http.StatusConflict, "PayPal returned a draft whose exact readback did not match; do not retry. Review the saved operation activity and reconcile its provider status")
		return
	}
	if execution.PayPalDraftCreateWasDefinitivelyRejected(err) {
		writeError(w, http.StatusConflict, "PayPal definitively rejected the invoice Create request; the failed attempt is recorded. Do not retry this operation; review the provider response and obtain fresh owner approval for any new attempt")
		return
	}
	if errors.Is(err, execution.ErrPayPalQualificationEvidenceBlocked) {
		writeError(w, http.StatusConflict, "PayPal Sandbox qualification evidence is missing, stale, or mismatched at the final execution boundary; no invoice Create request was sent. Refresh activity and complete the separate qualification review before starting a fresh owner-verification ceremony")
		return
	}
	writeDraftApprovalError(w, err)
}
