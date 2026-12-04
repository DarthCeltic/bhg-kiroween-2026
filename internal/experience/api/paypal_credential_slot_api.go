package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type PayPalSandboxCredentialSlotWorkflow interface {
	Status(context.Context) (execution.PayPalSandboxCredentialSlotStatus, error)
	PrepareSaveAction(context.Context, []byte, []byte) (authority.OwnerAction, error)
	Save(context.Context, []byte, []byte, authority.OwnerAction, authority.VerifiedOwnerAction) error
	PrepareDeleteAction(context.Context) (authority.OwnerAction, error)
	Delete(context.Context, authority.OwnerAction, authority.VerifiedOwnerAction) error
}

type paypalCredentialSlotStatusResponse struct {
	Configured bool   `json:"configured"`
	Slot       string `json:"slot"`
}

type paypalCredentialSlotSaveOptionsRequest struct {
	ClientID     []byte `json:"client_id_base64"`
	ClientSecret []byte `json:"client_secret_base64"`
	Confirm      bool   `json:"confirm_exact_sandbox_slot_save"`
}

type paypalCredentialSlotSaveCompleteRequest struct {
	ActionID     string          `json:"action_id"`
	CeremonyID   string          `json:"ceremony_id"`
	Assertion    json.RawMessage `json:"assertion"`
	ClientID     []byte          `json:"client_id_base64"`
	ClientSecret []byte          `json:"client_secret_base64"`
}

type paypalCredentialSlotDeleteOptionsRequest struct {
	Confirm bool `json:"confirm_exact_sandbox_slot_delete"`
}

type paypalCredentialSlotDeleteCompleteRequest struct {
	ActionID   string          `json:"action_id"`
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

func (h *Handler) paypalSandboxCredentialSlotStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	workflow, ok := h.paypalCredentialSlot.(PayPalSandboxCredentialSlotWorkflow)
	if !ok || nilPayPalAPIConfiguration(workflow) {
		writeError(w, http.StatusServiceUnavailable, "the protected Sandbox credential slot is unavailable")
		return
	}
	status, err := workflow.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Sandbox credential slot status is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, paypalCredentialSlotStatusResponse{Configured: status.Configured, Slot: "fixed Sandbox REST app"})
}

func (h *Handler) beginPayPalSandboxCredentialSave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request paypalCredentialSlotSaveOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	defer clear(request.ClientID)
	defer clear(request.ClientSecret)
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "confirm the exact fixed Sandbox app credential slot before owner verification")
		return
	}
	workflow, ceremony, ok := h.paypalCredentialSlotDependencies(w)
	if !ok {
		return
	}
	action, err := workflow.PrepareSaveAction(r.Context(), request.ClientID, request.ClientSecret)
	if err != nil {
		writePayPalCredentialSlotError(w, err)
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.CeremonyID == "" {
		writeError(w, http.StatusConflict, "fresh owner verification for the exact Sandbox credential payload could not start")
		return
	}
	options.Payload = nil
	options.Evidence = []byte(`{"slot":"fixed Sandbox REST app","secret_returned":false}`)
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) completePayPalSandboxCredentialSave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request paypalCredentialSlotSaveCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	defer clear(request.ClientID)
	defer clear(request.ClientSecret)
	defer clear(request.Assertion)
	request.ActionID = strings.TrimSpace(request.ActionID)
	request.CeremonyID = strings.TrimSpace(request.CeremonyID)
	if request.ActionID == "" || request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "the current exact Sandbox credential challenge and owner assertion are required")
		return
	}
	workflow, ceremony, ok := h.paypalCredentialSlotDependencies(w)
	if !ok {
		return
	}
	action, err := workflow.PrepareSaveAction(r.Context(), request.ClientID, request.ClientSecret)
	if err != nil || action.ActionID != request.ActionID {
		writeError(w, http.StatusConflict, "the Sandbox credential payload changed or its exact owner challenge is stale; no credential was saved")
		return
	}
	var saveErr error
	_, err = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		saveErr = workflow.Save(r.Context(), request.ClientID, request.ClientSecret, action, proof)
		return saveErr
	})
	if err != nil || saveErr != nil {
		writePayPalCredentialSlotError(w, errors.Join(err, saveErr))
		return
	}
	writeJSON(w, http.StatusCreated, paypalCredentialSlotStatusResponse{Configured: true, Slot: "fixed Sandbox REST app"})
}

func (h *Handler) beginPayPalSandboxCredentialDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request paypalCredentialSlotDeleteOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "confirm deletion of the exact fixed Sandbox app credential slot")
		return
	}
	workflow, ceremony, ok := h.paypalCredentialSlotDependencies(w)
	if !ok {
		return
	}
	action, err := workflow.PrepareDeleteAction(r.Context())
	if err != nil {
		writePayPalCredentialSlotError(w, err)
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.CeremonyID == "" {
		writeError(w, http.StatusConflict, "fresh owner verification for the exact Sandbox credential deletion could not start")
		return
	}
	options.Payload = nil
	options.Evidence = []byte(`{"slot":"fixed Sandbox REST app","delete_only":true}`)
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) completePayPalSandboxCredentialDelete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var request paypalCredentialSlotDeleteCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	defer clear(request.Assertion)
	request.ActionID = strings.TrimSpace(request.ActionID)
	request.CeremonyID = strings.TrimSpace(request.CeremonyID)
	if request.ActionID == "" || request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "the current exact Sandbox credential deletion challenge and owner assertion are required")
		return
	}
	workflow, ceremony, ok := h.paypalCredentialSlotDependencies(w)
	if !ok {
		return
	}
	action, err := workflow.PrepareDeleteAction(r.Context())
	if err != nil || action.ActionID != request.ActionID {
		writeError(w, http.StatusConflict, "the Sandbox credential slot changed or its exact deletion challenge is stale; no credential was deleted")
		return
	}
	var deleteErr error
	_, err = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		deleteErr = workflow.Delete(r.Context(), action, proof)
		return deleteErr
	})
	if err != nil || deleteErr != nil {
		writePayPalCredentialSlotError(w, errors.Join(err, deleteErr))
		return
	}
	writeJSON(w, http.StatusOK, paypalCredentialSlotStatusResponse{Configured: false, Slot: "fixed Sandbox REST app"})
}

func (h *Handler) paypalCredentialSlotDependencies(w http.ResponseWriter) (PayPalSandboxCredentialSlotWorkflow, ownerActionCeremonyWorkflow, bool) {
	workflow, ok := h.paypalCredentialSlot.(PayPalSandboxCredentialSlotWorkflow)
	if !ok || nilPayPalAPIConfiguration(workflow) {
		writeError(w, http.StatusServiceUnavailable, "the protected Sandbox credential slot is unavailable")
		return nil, nil, false
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || nilPayPalAPIConfiguration(ceremony) {
		writeError(w, http.StatusServiceUnavailable, "the protected owner-verification ceremony is unavailable")
		return nil, nil, false
	}
	return workflow, ceremony, true
}

func writePayPalCredentialSlotError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, execution.ErrPayPalCredentialSlotAction), errors.Is(err, execution.ErrPayPalCredentialSlotUnavailable):
		writeError(w, http.StatusConflict, "the Sandbox credential slot is unavailable or its exact owner action is stale; no secret was returned")
	default:
		writeError(w, http.StatusServiceUnavailable, "the protected Sandbox credential slot operation failed; no secret was returned")
	}
}
