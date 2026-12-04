package api

import (
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const familyItemForgetContractVersion = "bhg.family-item-forget.v1"

type familyItemForgetPreviewRequest struct {
	AdultID       string `json:"adult_id"`
	CompartmentID string `json:"compartment_id"`
	ItemID        string `json:"item_id"`
}

type familyItemForgetConfirmRequest struct {
	ContractVersion string                                           `json:"contract_version"`
	Preview         privatepersonal.SyntheticFamilyItemForgetPreview `json:"preview"`
	Confirmed       bool                                             `json:"confirmed"`
}

type familyItemForgetPreviewResponse struct {
	ContractVersion string                                           `json:"contract_version"`
	Preview         privatepersonal.SyntheticFamilyItemForgetPreview `json:"preview"`
}

type familyItemForgetResultResponse struct {
	ContractVersion string                                          `json:"contract_version"`
	Result          privatepersonal.SyntheticFamilyItemForgetResult `json:"result"`
}

func registerFamilyItemForgetRoutes(mux *http.ServeMux, handler *Handler) {
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/item-forget/preview", handler.familySharingRoute(handler.previewFamilyItemForget))
	mux.HandleFunc("POST "+familySharingAPIPrefix+"/item-forget/confirm", handler.familySharingRoute(handler.confirmFamilyItemForget))
}

func (h *Handler) familyItemForgetRepository() (privatepersonal.FamilySharingItemForgetRepository, error) {
	repository, err := h.familySharingRepository()
	if err != nil {
		return nil, err
	}
	forgetter, ok := repository.(privatepersonal.FamilySharingItemForgetRepository)
	if !ok || forgetter == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	return forgetter, nil
}

func (h *Handler) previewFamilyItemForget(w http.ResponseWriter, r *http.Request, adultID string) {
	var request familyItemForgetPreviewRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if len(r.URL.Query()) != 0 || request.AdultID != adultID {
		writeError(w, http.StatusBadRequest, "review only the authenticated adult's exact compartment and item")
		return
	}
	repository, err := h.familyItemForgetRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	preview, err := repository.PreviewSyntheticFamilyItemForget(r.Context(), adultID, request.CompartmentID, request.ItemID)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familyItemForgetPreviewResponse{ContractVersion: familyItemForgetContractVersion, Preview: preview})
}

func (h *Handler) confirmFamilyItemForget(w http.ResponseWriter, r *http.Request, adultID string) {
	var request familyItemForgetConfirmRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if len(r.URL.Query()) != 0 || request.ContractVersion != familyItemForgetContractVersion ||
		!request.Confirmed || request.Preview.AdultID != adultID {
		writeError(w, http.StatusBadRequest, "confirm the authenticated adult's exact reviewed family item")
		return
	}
	repository, err := h.familyItemForgetRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	result, err := repository.ForgetSyntheticFamilyItem(r.Context(), request.Preview, true)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familyItemForgetResultResponse{ContractVersion: familyItemForgetContractVersion, Result: result})
}
