package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type payPalQualificationPrepareRequest struct {
	Draft execution.PayPalQualificationDraftInput `json:"draft"`
}

type payPalQualificationRunResponse struct {
	Result execution.PayPalSandboxQualificationResult `json:"result"`
	Error  string                                     `json:"error,omitempty"`
}

func (h *Handler) payPalQualificationReadiness(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalQualification
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox qualification is unavailable in this core")
		return
	}
	readiness, err := service.Readiness(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox qualification readiness could not be checked")
		return
	}
	writeJSON(w, http.StatusOK, readiness)
}

func (h *Handler) listPayPalQualificationRuns(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalQualification
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox qualification is unavailable in this core")
		return
	}
	runs, err := service.ListRuns(r.Context(), 20)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Saved Sandbox qualification receipts could not be read")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (h *Handler) preparePayPalQualification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalQualification
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox qualification is unavailable in this core")
		return
	}
	var body payPalQualificationPrepareRequest
	if !decodeStrictJSON(w, r, &body) {
		return
	}
	plan, err := service.Prepare(r.Context(), body.Draft)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalQualificationBlocked):
			writeError(w, http.StatusConflict, "PayPal Sandbox qualification prerequisites are not satisfied")
		case errors.Is(err, execution.ErrInvalidPayPalDraft):
			writeError(w, http.StatusBadRequest, "Use the generated PayPal Sandbox business and personal test-account addresses")
		default:
			writeError(w, http.StatusServiceUnavailable, "A synthetic Sandbox qualification plan could not be prepared")
		}
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) cancelPayPalQualification(w http.ResponseWriter, r *http.Request) {
	service := h.paypalQualification
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox qualification is unavailable in this core")
		return
	}
	service.Cancel(r.PathValue("runID"))
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) runPayPalQualification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service := h.paypalQualification
	if service == nil {
		writeError(w, http.StatusServiceUnavailable, "PayPal Sandbox qualification is unavailable in this core")
		return
	}
	var confirmation execution.PayPalSandboxQualificationConfirmation
	if !decodeStrictJSON(w, r, &confirmation) {
		return
	}
	runID := r.PathValue("runID")
	result, err := service.Run(r.Context(), runID, confirmation)
	if err == nil || result.ReceiptPathReference != "" || result.ProviderStateChangeAttempted {
		writeJSON(w, http.StatusOK, payPalQualificationRunResponse{Result: result})
		return
	}
	switch {
	case errors.Is(err, execution.ErrPayPalQualificationConfirmation):
		writeError(w, http.StatusBadRequest, "Confirm the exact run, account, callback, payload digest, and phrase shown in the review")
	case errors.Is(err, execution.ErrPayPalQualificationPlanExpired):
		writeError(w, http.StatusGone, "This review expired; prepare and confirm a fresh Sandbox run")
	case errors.Is(err, execution.ErrPayPalQualificationBlocked):
		writeError(w, http.StatusConflict, "Qualification evidence changed or a required precondition is missing; no run was started")
	default:
		writeError(w, http.StatusServiceUnavailable, "The Sandbox qualification run could not start")
	}
}

var _ PayPalSandboxQualificationService = (*execution.PayPalSandboxQualification)(nil)
