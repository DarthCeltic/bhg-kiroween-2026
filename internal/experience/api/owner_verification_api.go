package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
)

type ownerVerificationWorkflow interface {
	Status(context.Context) (ownerauth.Status, error)
	ProtectedSyntheticAction(context.Context) (ownerauth.SyntheticActionRecord, bool, error)
	BeginRegistration(context.Context) (ownerauth.RegistrationOptions, error)
	FinishRegistration(context.Context, string, []byte) (ownerauth.Status, error)
	BeginProtectedSyntheticAction(context.Context) (ownerauth.ActionOptions, error)
	CompleteProtectedSyntheticAction(context.Context, string, []byte) (ownerauth.SyntheticActionRecord, error)
	CancelProtectedSyntheticAction(context.Context, string) error
	BeginCredentialRecovery(context.Context) (ownerauth.CredentialRecoveryOptions, error)
	CompleteCredentialRecovery(context.Context, string, []byte) (ownerauth.CredentialRecoveryResult, error)
	CancelCredentialRecovery(context.Context, string) error
}

type syntheticPassportWorkflow interface {
	BeginSyntheticPassportSave(context.Context) (ownerauth.SyntheticPassportSaveOptions, error)
	CompleteSyntheticPassportSave(context.Context, string, []byte) (ownerauth.SyntheticPassportItem, error)
	CancelSyntheticPassportSave(context.Context, string) error
	SyntheticPassportItem(context.Context) (ownerauth.SyntheticPassportItem, bool, error)
}

type ownerVerificationStatusResponse struct {
	Available                bool                             `json:"available"`
	Enrolled                 bool                             `json:"enrolled"`
	RPID                     string                           `json:"rp_id,omitempty"`
	Origin                   string                           `json:"origin,omitempty"`
	ServiceStartedAt         string                           `json:"service_started_at,omitempty"`
	SyntheticActionCompleted bool                             `json:"synthetic_action_completed"`
	SyntheticAction          *protectedSyntheticActionStatus  `json:"synthetic_action,omitempty"`
	SyntheticPassportItem    *ownerauth.SyntheticPassportItem `json:"synthetic_passport_item,omitempty"`
}

type protectedSyntheticActionStatus struct {
	ActionID   string          `json:"action_id"`
	Payload    json.RawMessage `json:"payload"`
	Evidence   json.RawMessage `json:"evidence"`
	RecordedAt string          `json:"recorded_at"`
}

type ownerRegistrationCompleteRequest struct {
	CeremonyID string          `json:"ceremony_id"`
	Credential json.RawMessage `json:"credential"`
}

type protectedSyntheticActionCompleteRequest struct {
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

type protectedSyntheticActionCancelRequest struct {
	CeremonyID string `json:"ceremony_id"`
}

type ownerCredentialRecoveryCompleteRequest struct {
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

func (h *Handler) ownerVerificationStatus(w http.ResponseWriter, r *http.Request) {
	if h.ownerVerification == nil {
		writeJSON(w, http.StatusOK, ownerVerificationStatusResponse{})
		return
	}
	status, err := h.ownerVerification.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "owner verification status is unavailable")
		return
	}
	record, completed, err := h.ownerVerification.ProtectedSyntheticAction(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "protected synthetic workflow status is unavailable")
		return
	}
	response := ownerVerificationStatusResponse{
		Available: true, Enrolled: status.Enrolled, RPID: status.RPID, Origin: status.Origin,
		SyntheticActionCompleted: completed,
	}
	if !h.serviceStartedAt.IsZero() {
		response.ServiceStartedAt = h.serviceStartedAt.UTC().Format(time.RFC3339Nano)
	}
	if completed {
		response.SyntheticAction = summarizeProtectedSyntheticAction(record)
	}
	if workflow, ok := h.ownerVerification.(syntheticPassportWorkflow); ok {
		item, saved, err := workflow.SyntheticPassportItem(r.Context())
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "synthetic Passport status is unavailable")
			return
		}
		if saved {
			response.SyntheticPassportItem = &item
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) ownerRegistrationOptions(w http.ResponseWriter, r *http.Request) {
	options, err := h.ownerVerification.BeginRegistration(r.Context())
	if err != nil {
		if errors.Is(err, ownerauth.ErrEnrollmentClosed) {
			writeError(w, http.StatusConflict, "owner credential enrollment is already closed")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "owner credential enrollment could not start")
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *Handler) completeOwnerRegistration(w http.ResponseWriter, r *http.Request) {
	var request ownerRegistrationCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || !validJSONCredential(request.Credential) {
		writeError(w, http.StatusBadRequest, "a current ceremony and WebAuthn credential response are required")
		return
	}
	status, err := h.ownerVerification.FinishRegistration(r.Context(), request.CeremonyID, request.Credential)
	if err != nil {
		writeError(w, http.StatusConflict, "owner credential enrollment was not accepted; restart the ceremony")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) protectedSyntheticActionOptions(w http.ResponseWriter, r *http.Request) {
	options, err := h.ownerVerification.BeginProtectedSyntheticAction(r.Context())
	if err != nil {
		if errors.Is(err, ownerauth.ErrCredentialNotEnrolled) {
			writeError(w, http.StatusConflict, "register an owner credential before confirming the synthetic workflow")
			return
		}
		writeError(w, http.StatusConflict, "the protected synthetic workflow is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *Handler) completeProtectedSyntheticAction(w http.ResponseWriter, r *http.Request) {
	var request protectedSyntheticActionCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a current ceremony and WebAuthn assertion are required")
		return
	}
	record, err := h.ownerVerification.CompleteProtectedSyntheticAction(r.Context(), request.CeremonyID, request.Assertion)
	if err != nil {
		if errors.Is(err, ownerauth.ErrSyntheticActionAlreadyCompleted) {
			writeError(w, http.StatusConflict, "the protected synthetic workflow is already complete")
			return
		}
		writeError(w, http.StatusConflict, "owner verification did not confirm the exact synthetic workflow")
		return
	}
	writeJSON(w, http.StatusOK, summarizeProtectedSyntheticAction(record))
}

func (h *Handler) cancelProtectedSyntheticAction(w http.ResponseWriter, r *http.Request) {
	var request protectedSyntheticActionCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" {
		writeError(w, http.StatusBadRequest, "a service-issued synthetic action ceremony is required")
		return
	}
	if err := h.ownerVerification.CancelProtectedSyntheticAction(r.Context(), request.CeremonyID); err != nil {
		if errors.Is(err, ownerauth.ErrOwnerActionRejected) {
			writeError(w, http.StatusConflict, "the synthetic action ceremony is unknown or no longer available")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "the synthetic action ceremony could not be canceled")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) syntheticPassportSaveOptions(w http.ResponseWriter, r *http.Request) {
	workflow, ok := h.ownerVerification.(syntheticPassportWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "the synthetic Passport workflow is unavailable")
		return
	}
	options, err := workflow.BeginSyntheticPassportSave(r.Context())
	if err != nil {
		if errors.Is(err, ownerauth.ErrCredentialNotEnrolled) {
			writeError(w, http.StatusConflict, "enroll an owner credential before saving the synthetic Passport item")
			return
		}
		if errors.Is(err, ownerauth.ErrSyntheticPassportAlreadySaved) || errors.Is(err, ownerauth.ErrSyntheticPassportSavePending) || errors.Is(err, ownerauth.ErrOwnerActionRejected) {
			writeError(w, http.StatusConflict, "the fixed synthetic Passport save is already complete or another save challenge is active")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "BHG could not prepare the service-owned Passport save; refresh owner status or restart BHG Protected State")
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *Handler) completeSyntheticPassportSave(w http.ResponseWriter, r *http.Request) {
	workflow, ok := h.ownerVerification.(syntheticPassportWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "the synthetic Passport workflow is unavailable")
		return
	}
	var request protectedSyntheticActionCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a current Passport save ceremony and WebAuthn assertion are required")
		return
	}
	item, err := workflow.CompleteSyntheticPassportSave(r.Context(), request.CeremonyID, request.Assertion)
	if err != nil {
		if errors.Is(err, ownerauth.ErrSyntheticPassportAlreadySaved) {
			writeError(w, http.StatusConflict, "the synthetic Passport item was already saved; refresh status instead of repeating the action")
			return
		}
		if errors.Is(err, ownerauth.ErrOwnerActionRejected) || errors.Is(err, ownerauth.ErrCredentialNotEnrolled) {
			writeError(w, http.StatusConflict, "owner verification did not confirm the exact synthetic Passport item")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "BHG could not confirm the Passport save outcome; refresh owner status and preserve the service data if it remains unavailable")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) cancelSyntheticPassportSave(w http.ResponseWriter, r *http.Request) {
	workflow, ok := h.ownerVerification.(syntheticPassportWorkflow)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "the synthetic Passport workflow is unavailable")
		return
	}
	var request protectedSyntheticActionCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" {
		writeError(w, http.StatusBadRequest, "a service-issued Passport save ceremony is required")
		return
	}
	if err := workflow.CancelSyntheticPassportSave(r.Context(), request.CeremonyID); err != nil {
		if errors.Is(err, ownerauth.ErrOwnerActionRejected) {
			writeError(w, http.StatusConflict, "the Passport save challenge is unknown or no longer available")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "the Passport save challenge could not be canceled")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ownerCredentialRecoveryOptions(w http.ResponseWriter, r *http.Request) {
	options, err := h.ownerVerification.BeginCredentialRecovery(r.Context())
	if err != nil {
		if errors.Is(err, ownerauth.ErrCredentialNotEnrolled) {
			writeError(w, http.StatusConflict, "no enrolled owner credential is available to authorize recovery")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "owner credential recovery could not start; stored credentials were not changed")
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *Handler) completeOwnerCredentialRecovery(w http.ResponseWriter, r *http.Request) {
	var request ownerCredentialRecoveryCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "a current recovery ceremony and WebAuthn assertion are required")
		return
	}
	result, err := h.ownerVerification.CompleteCredentialRecovery(r.Context(), request.CeremonyID, request.Assertion)
	if err != nil {
		if errors.Is(err, ownerauth.ErrOwnerActionRejected) || errors.Is(err, ownerauth.ErrCredentialNotEnrolled) {
			writeError(w, http.StatusConflict, "owner verification did not authorize recovery; existing credentials were preserved")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "owner credential recovery outcome could not be confirmed; refresh service status before re-enrolling")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) cancelOwnerCredentialRecovery(w http.ResponseWriter, r *http.Request) {
	var request protectedSyntheticActionCancelRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.CeremonyID == "" {
		writeError(w, http.StatusBadRequest, "a service-issued credential recovery ceremony is required")
		return
	}
	if err := h.ownerVerification.CancelCredentialRecovery(r.Context(), request.CeremonyID); err != nil {
		if errors.Is(err, ownerauth.ErrOwnerActionRejected) || errors.Is(err, ownerauth.ErrCredentialNotEnrolled) {
			writeError(w, http.StatusConflict, "the credential recovery ceremony is unknown or no longer available")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "the credential recovery ceremony could not be canceled")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func summarizeProtectedSyntheticAction(record ownerauth.SyntheticActionRecord) *protectedSyntheticActionStatus {
	return &protectedSyntheticActionStatus{
		ActionID: record.Action.ActionID, Payload: append(json.RawMessage(nil), record.Payload...),
		Evidence: append(json.RawMessage(nil), record.Evidence...), RecordedAt: record.RecordedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
	}
}

func validJSONCredential(value json.RawMessage) bool {
	trimmed := bytes.TrimSpace(value)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}
