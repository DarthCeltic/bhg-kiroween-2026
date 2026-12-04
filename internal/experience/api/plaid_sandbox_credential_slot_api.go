package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const maxPlaidSandboxCredentialActionBody = 8 << 10

type plaidSandboxCredentialStatusResponse struct {
	Configured bool   `json:"configured"`
	Slot       string `json:"slot"`
}

type plaidSandboxCredentialSaveOptionsRequest struct {
	ClientID []byte `json:"client_id_base64"`
	Secret   []byte `json:"secret_base64"`
	Confirm  bool   `json:"confirm_exact_sandbox_slot_save"`
}

type plaidSandboxCredentialSaveCompleteRequest struct {
	ActionID   string          `json:"action_id"`
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
	ClientID   []byte          `json:"client_id_base64"`
	Secret     []byte          `json:"secret_base64"`
}

type plaidSandboxCredentialDeleteOptionsRequest struct {
	Confirm bool `json:"confirm_exact_sandbox_slot_delete"`
}

type plaidSandboxCredentialDeleteCompleteRequest struct {
	ActionID   string          `json:"action_id"`
	CeremonyID string          `json:"ceremony_id"`
	Assertion  json.RawMessage `json:"assertion"`
}

func ConfigurePlaidSandboxCredentialSlot(candidate http.Handler, slot *execution.PlaidSandboxCredentialSlot) error {
	handler, ok := candidate.(*closeableHandler)
	if !ok || handler == nil || handler.api == nil || handler.Handler == nil || slot == nil || handler.api.plaidSandboxCredentialSlot != nil {
		return ErrPlaidSandboxOwnerFlowRouteUnavailable
	}
	handler.api.plaidSandboxCredentialSlot = slot
	return nil
}

func (h *Handler) plaidSandboxCredentialStatus(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	if h.plaidSandboxCredentialSlot == nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Plaid Sandbox credential slot is unavailable")
		return
	}
	status, err := h.plaidSandboxCredentialSlot.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Plaid Sandbox credential slot status is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, plaidSandboxCredentialStatusResponse{Configured: status.Configured, Slot: "fixed Plaid Sandbox app"})
}

func (h *Handler) beginPlaidSandboxCredentialSave(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	var request plaidSandboxCredentialSaveOptionsRequest
	if !decodeStrictJSONLimit(w, r, &request, maxPlaidSandboxCredentialActionBody) {
		return
	}
	defer clear(request.ClientID)
	defer clear(request.Secret)
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "confirm the fixed Plaid Sandbox credential slot before owner verification")
		return
	}
	slot, ceremony, ok := h.plaidSandboxCredentialDependencies(w)
	if !ok {
		return
	}
	action, err := slot.PrepareSaveAction(r.Context(), request.ClientID, request.Secret)
	if err != nil {
		writePlaidSandboxCredentialSlotError(w, err)
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.CeremonyID == "" {
		writeError(w, http.StatusConflict, "fresh owner verification for the exact Plaid Sandbox credential payload could not start")
		return
	}
	options.Payload = nil
	options.Evidence = []byte(`{"slot":"fixed Plaid Sandbox app","secret_returned":false}`)
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) completePlaidSandboxCredentialSave(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	var request plaidSandboxCredentialSaveCompleteRequest
	if !decodeStrictJSONLimit(w, r, &request, maxPlaidSandboxCredentialActionBody) {
		return
	}
	defer clear(request.Assertion)
	defer clear(request.ClientID)
	defer clear(request.Secret)
	request.ActionID = strings.TrimSpace(request.ActionID)
	request.CeremonyID = strings.TrimSpace(request.CeremonyID)
	if request.ActionID == "" || request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "the current exact Plaid Sandbox credential challenge and owner assertion are required")
		return
	}
	slot, ceremony, ok := h.plaidSandboxCredentialDependencies(w)
	if !ok {
		return
	}
	action, err := slot.PrepareSaveAction(r.Context(), request.ClientID, request.Secret)
	if err != nil || action.ActionID != request.ActionID {
		writeError(w, http.StatusConflict, "the Plaid Sandbox credential payload changed or its exact owner challenge is stale; no credential was saved")
		return
	}
	var saveErr error
	_, err = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		saveErr = slot.Save(r.Context(), request.ClientID, request.Secret, action, proof)
		return saveErr
	})
	if err != nil || saveErr != nil {
		writePlaidSandboxCredentialSlotError(w, errors.Join(err, saveErr))
		return
	}
	writeJSON(w, http.StatusCreated, plaidSandboxCredentialStatusResponse{Configured: true, Slot: "fixed Plaid Sandbox app"})
}

func (h *Handler) beginPlaidSandboxCredentialDelete(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	var request plaidSandboxCredentialDeleteOptionsRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "confirm deletion of the fixed Plaid Sandbox credential slot")
		return
	}
	slot, ceremony, ok := h.plaidSandboxCredentialDependencies(w)
	if !ok {
		return
	}
	action, err := slot.PrepareDeleteAction(r.Context())
	if err != nil {
		writePlaidSandboxCredentialSlotError(w, err)
		return
	}
	options, err := ceremony.BeginOwnerAction(r.Context(), action)
	if err != nil || options.Action != action || options.CeremonyID == "" {
		writeError(w, http.StatusConflict, "fresh owner verification for deleting the fixed Plaid Sandbox credential slot could not start")
		return
	}
	options.Payload = nil
	options.Evidence = []byte(`{"slot":"fixed Plaid Sandbox app","delete_only":true}`)
	writeJSON(w, http.StatusCreated, options)
}

func (h *Handler) completePlaidSandboxCredentialDelete(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	var request plaidSandboxCredentialDeleteCompleteRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	defer clear(request.Assertion)
	request.ActionID = strings.TrimSpace(request.ActionID)
	request.CeremonyID = strings.TrimSpace(request.CeremonyID)
	if request.ActionID == "" || request.CeremonyID == "" || !validJSONCredential(request.Assertion) {
		writeError(w, http.StatusBadRequest, "the current exact Plaid Sandbox deletion challenge and owner assertion are required")
		return
	}
	slot, ceremony, ok := h.plaidSandboxCredentialDependencies(w)
	if !ok {
		return
	}
	action, err := slot.PrepareDeleteAction(r.Context())
	if err != nil || action.ActionID != request.ActionID {
		writeError(w, http.StatusConflict, "the Plaid Sandbox slot changed or its exact deletion challenge is stale; no credential was deleted")
		return
	}
	var deleteErr error
	_, err = ceremony.CompleteOwnerActionWithCommit(r.Context(), request.CeremonyID, action, request.Assertion, func(proof authority.VerifiedOwnerAction) error {
		deleteErr = slot.Delete(r.Context(), action, proof)
		return deleteErr
	})
	if err != nil || deleteErr != nil {
		writePlaidSandboxCredentialSlotError(w, errors.Join(err, deleteErr))
		return
	}
	writeJSON(w, http.StatusOK, plaidSandboxCredentialStatusResponse{Configured: false, Slot: "fixed Plaid Sandbox app"})
}

func (h *Handler) plaidSandboxCredentialDependencies(w http.ResponseWriter) (*execution.PlaidSandboxCredentialSlot, ownerActionCeremonyWorkflow, bool) {
	if h.plaidSandboxCredentialSlot == nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Plaid Sandbox credential slot is unavailable")
		return nil, nil, false
	}
	ceremony, ok := h.ownerVerification.(ownerActionCeremonyWorkflow)
	if !ok || nilPayPalAPIConfiguration(ceremony) {
		writeError(w, http.StatusServiceUnavailable, "the protected owner-verification ceremony is unavailable")
		return nil, nil, false
	}
	return h.plaidSandboxCredentialSlot, ceremony, true
}

func writePlaidSandboxCredentialSlotError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, execution.ErrPlaidSandboxCredentialSlotAction), errors.Is(err, execution.ErrPlaidSandboxCredentialSlotUnavailable):
		writeError(w, http.StatusConflict, "the Plaid Sandbox credential slot is unavailable or its exact owner action is stale; no secret was returned")
	default:
		writeError(w, http.StatusServiceUnavailable, "the protected Plaid Sandbox credential slot operation failed; no secret was returned")
	}
}
