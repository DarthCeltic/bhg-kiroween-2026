package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// PayPalOperationProofService is a separate one-action Sandbox observation
// service. It does not implement or modify ordinary dispatch gates.
type PayPalOperationProofService interface {
	PreparePayPalOperationProof(context.Context, execution.PayPalQualificationDraftInput) (execution.PayPalOperationProofPlan, error)
	PayPalOperationProofPlan(string) (execution.PayPalOperationProofPlan, error)
	PayPalOperationProofOwnerAction(string) (authority.OwnerAction, error)
	RunPayPalOperationProof(context.Context, string, authority.OwnerAction, authority.VerifiedOwnerAction, execution.PayPalOperationProofReadCapabilityIssuer) (execution.PayPalOperationProofReceipt, error)
	ListPayPalOperationProofs(context.Context, int) (execution.PayPalOperationProofRuns, error)
	ReadPayPalOperationProof(context.Context, string) (execution.PayPalOperationProofReceipt, error)
	CancelPayPalOperationProof(string)
}

type preparePayPalOperationProofRequest struct {
	ConfirmSyntheticAccounts bool                                    `json:"confirm_synthetic_accounts"`
	Draft                    execution.PayPalQualificationDraftInput `json:"draft"`
}

type beginPayPalOperationProofRequest struct {
	ConfirmExactAction bool   `json:"confirm_exact_action"`
	ConsentPhrase      string `json:"consent_phrase"`
}

type completePayPalOperationProofRequest struct {
	ActionID   string          `json:"action_id"`
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

func (h *Handler) preparePayPalOperationProof(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalOperationProof
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "the separate one-draft Sandbox operation-proof service is unavailable")
		return
	}
	var request preparePayPalOperationProofRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticAccounts {
		writeError(w, http.StatusBadRequest, "confirm that both generated Sandbox account addresses are synthetic before preparing the one-draft review")
		return
	}
	ownerContext, err := h.payPalOperationProofOwnerContext(r.Context())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "a current packaged BHG owner session is required to prepare this exact Sandbox operation")
		return
	}
	plan, err := service.PreparePayPalOperationProof(ownerContext, request.Draft)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalOperationProofBlocked):
			writeError(w, http.StatusConflict, "current protected Sandbox identity, app scope, invoice-read, build, and receipt prerequisites are not satisfied")
		case errors.Is(err, execution.ErrInvalidPayPalDraft):
			writeError(w, http.StatusBadRequest, "use only the generated Sandbox Business and Personal test-account addresses")
		default:
			writeError(w, http.StatusServiceUnavailable, "the one-draft synthetic Sandbox review could not be prepared")
		}
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (h *Handler) beginPayPalOperationProof(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalOperationProof
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "the separate one-draft Sandbox operation-proof service is unavailable")
		return
	}
	var request beginPayPalOperationProofRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	runID := strings.TrimSpace(r.PathValue("runID"))
	if !request.ConfirmExactAction {
		writeError(w, http.StatusBadRequest, "explicit consent to one exact synthetic USD 1.00 Sandbox DRAFT and a same-ID readback is required")
		return
	}
	plan, err := service.PayPalOperationProofPlan(runID)
	if err != nil {
		writeError(w, http.StatusGone, "this exact review expired; prepare a new one-draft operation proof")
		return
	}
	if request.ConsentPhrase != plan.ConsentPhrase {
		writeError(w, http.StatusBadRequest, "the exact one-draft consent phrase shown in this review is required")
		return
	}
	action, err := service.PayPalOperationProofOwnerAction(runID)
	if err != nil {
		writeError(w, http.StatusGone, "this exact review expired; no owner challenge was created")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || nilPayPalAPIConfiguration(ceremony) {
		writeError(w, http.StatusServiceUnavailable, "the service-owned exact owner-verification ceremony is unavailable; no provider request was made")
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.CeremonyID == "" {
		writeError(w, http.StatusConflict, "a fresh owner-verification challenge for this exact one-draft action could not be prepared")
		return
	}
	options.Payload = append(json.RawMessage(nil), plan.Payload...)
	options.Evidence, err = json.Marshal(struct {
		RunID                             string `json:"run_id"`
		InvoiceNumber                     string `json:"invoice_number"`
		PayloadSHA256                     string `json:"payload_sha256"`
		AccountReference                  string `json:"account_reference"`
		Environment                       string `json:"environment"`
		MaxPossibleDrafts                 int    `json:"max_possible_drafts"`
		ProviderDraftMayRemain            bool   `json:"provider_draft_may_remain"`
		NormalDispatchEnabled             bool   `json:"normal_dispatch_enabled"`
		SameIDReadback                    bool   `json:"same_id_readback"`
		OperationScopedOnly               bool   `json:"operation_scoped_only"`
		SameUserProcessIsolationQualified bool   `json:"same_user_process_isolation_qualified"`
	}{
		RunID: plan.RunID, InvoiceNumber: plan.InvoiceNumber, PayloadSHA256: plan.PayloadSHA256,
		AccountReference: plan.AccountReference, Environment: plan.Environment,
		MaxPossibleDrafts: 1, ProviderDraftMayRemain: true, NormalDispatchEnabled: false, SameIDReadback: true,
		OperationScopedOnly: true, SameUserProcessIsolationQualified: false,
	})
	if err != nil {
		_ = ceremony.CancelOwnerAction(r.Context(), options.CeremonyID, action)
		writeError(w, http.StatusInternalServerError, "the exact one-draft challenge could not be serialized")
		return
	}
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) completePayPalOperationProof(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalOperationProof
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "the separate one-draft Sandbox operation-proof service is unavailable")
		return
	}
	var request completePayPalOperationProofRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	request.ActionID = strings.TrimSpace(request.ActionID)
	request.CeremonyID = strings.TrimSpace(request.CeremonyID)
	runID := strings.TrimSpace(r.PathValue("runID"))
	if runID == "" || request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a current exact owner challenge and WebAuthn assertion are required")
		return
	}
	plan, err := service.PayPalOperationProofPlan(runID)
	if err != nil {
		writeError(w, http.StatusGone, "this exact review expired; no provider request was made")
		return
	}
	if request.ActionID == "" {
		writeError(w, http.StatusBadRequest, "the exact service-issued owner action ID is required")
		return
	}
	action, err := service.PayPalOperationProofOwnerAction(runID)
	if err != nil || action.ActionID != request.ActionID {
		writeError(w, http.StatusConflict, "the owner challenge does not match the current service-generated one-draft operation")
		return
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || nilPayPalAPIConfiguration(ceremony) {
		writeError(w, http.StatusServiceUnavailable, "the service-owned exact owner-verification ceremony is unavailable; no provider request was made")
		return
	}
	if plan.RunID != runID || plan.PayloadSHA256 != action.PayloadSHA256 {
		writeError(w, http.StatusConflict, "the exact operation changed after owner review; no provider request was made")
		return
	}
	var receipt execution.PayPalOperationProofReceipt
	var runErr error
	_, err = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		ownerContext, ownerErr := h.payPalOperationProofOwnerContext(r.Context())
		if ownerErr != nil {
			return execution.ErrPayPalOperationProofConsent
		}
		issueReadCapability := execution.PayPalOperationProofReadCapabilityIssuer(func(ctx context.Context, invoiceID string) (context.Context, error) {
			return h.withPayPalProtectedReadCapability(ctx, execution.PayPalProtectedInvoiceRead, invoiceID)
		})
		receipt, runErr = service.RunPayPalOperationProof(ownerContext, runID, action, proof, issueReadCapability)
		return runErr
	})
	if err != nil || runErr != nil {
		switch {
		case errors.Is(err, ownerauth.ErrOwnerActionRejected), errors.Is(err, authority.ErrOwnerChallengeRejected),
			errors.Is(runErr, execution.ErrPayPalOperationProofConsent):
			writeError(w, http.StatusConflict, "the exact owner verification was canceled, expired, replayed, or did not match; no new provider request was started")
		case errors.Is(runErr, execution.ErrPayPalOperationProofBlocked):
			writeError(w, http.StatusConflict, "protected Sandbox identity, scope, build, or account evidence changed; no provider request was started")
		case errors.Is(runErr, execution.ErrPayPalOperationProofExpired):
			writeError(w, http.StatusGone, "this exact owner-approved plan was already consumed or expired; it cannot be retried")
		case errors.Is(runErr, execution.ErrPayPalOperationProofReceipt):
			writeError(w, http.StatusServiceUnavailable, "the durable operation-proof intent or outcome could not be confirmed; do not retry. Read the saved receipt, which may show UNKNOWN")
		default:
			writeError(w, http.StatusConflict, "the exact owner challenge did not complete; inspect the redacted operation-proof receipt before taking another action")
		}
		return
	}
	writeJSON(w, http.StatusCreated, receipt)
}

func (h *Handler) payPalOperationProofOwnerContext(ctx context.Context) (context.Context, error) {
	if h == nil || ctx == nil {
		return nil, execution.ErrPayPalOperationProofConsent
	}
	session, ok := ctx.Value(activeOwnerSessionContextKey{}).(ownerauth.OwnerSession)
	if !ok {
		// Direct handler unit callers do not receive a packaged route context;
		// the execution service still rejects them for production clients.
		return ctx, nil
	}
	validator, validatorOK := h.ownerSessions.(execution.PayPalReadOwnerSessionValidator)
	if !validatorOK || validator == nil {
		return nil, execution.ErrPayPalOperationProofConsent
	}
	return execution.WithPayPalOperationProofOwnerSession(ctx, session, validator)
}

func (h *Handler) listPayPalOperationProofs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalOperationProof
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "the separate one-draft Sandbox operation-proof service is unavailable")
		return
	}
	runs, err := service.ListPayPalOperationProofs(r.Context(), 20)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected operation-proof receipt history could not be verified")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (h *Handler) readPayPalOperationProof(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalOperationProof
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "the separate one-draft Sandbox operation-proof service is unavailable")
		return
	}
	receipt, err := service.ReadPayPalOperationProof(r.Context(), strings.TrimSpace(r.PathValue("runID")))
	if err != nil {
		writeError(w, http.StatusNotFound, "this redacted operation-proof receipt is unavailable or failed integrity verification")
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

var _ PayPalOperationProofService = (*execution.PayPalSandboxQualification)(nil)
