package api

import (
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

const familySourceForgetContractVersion = "bhg.family-source-forget.v1"

type familySourceForgetRequest struct {
	ContractVersion          string                                             `json:"contract_version"`
	Preview                  privatepersonal.SyntheticFamilySourceForgetPreview `json:"preview"`
	ConfirmExactSourceForget bool                                               `json:"confirm_exact_source_forget"`
}

type familySourceForgetPreviewResponse struct {
	ContractVersion string                                             `json:"contract_version"`
	Preview         privatepersonal.SyntheticFamilySourceForgetPreview `json:"preview"`
}

type familySourceForgetResultResponse struct {
	ContractVersion string                                            `json:"contract_version"`
	Result          privatepersonal.SyntheticFamilySourceForgetResult `json:"result"`
}

type familySourceStatusResponse struct {
	ContractVersion string                                      `json:"contract_version"`
	Status          privatepersonal.SyntheticFamilySourceStatus `json:"status"`
}

type familyCitedSourceStatusesResponse struct {
	ContractVersion string                                        `json:"contract_version"`
	CitedSources    []privatepersonal.SyntheticFamilySourceStatus `json:"cited_sources"`
}

func registerFamilySourceForgetRoutes(mux *http.ServeMux, handler *Handler) {
	prefix := familySharingAPIPrefix + "/sources/{sourceID}/references/{sourceRef}"
	mux.HandleFunc("GET "+familySharingAPIPrefix+"/sources/cited-status", handler.familySharingRoute(handler.listFamilyCitedSourceStatuses))
	mux.HandleFunc("GET "+prefix+"/forget/preview", handler.familySharingRoute(handler.readFamilySourceForgetPreview))
	mux.HandleFunc("POST "+prefix+"/forget", handler.familySharingRoute(handler.forgetFamilySource))
	mux.HandleFunc("GET "+prefix+"/status", handler.familySharingRoute(handler.readFamilySourceStatus))
}

func (h *Handler) listFamilyCitedSourceStatuses(w http.ResponseWriter, r *http.Request, adultID string) {
	if len(r.URL.Query()) != 0 {
		writeError(w, http.StatusBadRequest, "cited source status uses only the authenticated adult")
		return
	}
	repository, err := h.familySourceForgetRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	statuses, err := repository.ListSyntheticFamilyCitedSourceStatuses(r.Context(), adultID)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familyCitedSourceStatusesResponse{ContractVersion: familySourceForgetContractVersion, CitedSources: statuses})
}

func (h *Handler) familySourceForgetRepository() (privatepersonal.FamilySharingSourceForgetRepository, error) {
	repository, err := h.familySharingRepository()
	if err != nil {
		return nil, err
	}
	forgetter, ok := repository.(privatepersonal.FamilySharingSourceForgetRepository)
	if !ok || forgetter == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	return forgetter, nil
}

func (h *Handler) readFamilySourceForgetPreview(w http.ResponseWriter, r *http.Request, adultID string) {
	if len(r.URL.Query()) != 0 {
		writeError(w, http.StatusBadRequest, "source forget uses only the authenticated adult and exact path references")
		return
	}
	repository, err := h.familySourceForgetRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	preview, err := repository.PreviewSyntheticFamilySourceForget(r.Context(), adultID, r.PathValue("sourceID"), r.PathValue("sourceRef"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySourceForgetPreviewResponse{ContractVersion: familySourceForgetContractVersion, Preview: preview})
}

func (h *Handler) forgetFamilySource(w http.ResponseWriter, r *http.Request, adultID string) {
	var request familySourceForgetRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if len(r.URL.Query()) != 0 || request.ContractVersion != familySourceForgetContractVersion ||
		!request.ConfirmExactSourceForget || request.Preview.AdultID != adultID ||
		request.Preview.SourceID != r.PathValue("sourceID") || request.Preview.SourceRef != r.PathValue("sourceRef") {
		writeError(w, http.StatusBadRequest, "confirm the authenticated adult and exact reviewed synthetic source")
		return
	}
	repository, err := h.familySourceForgetRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	result, err := repository.ForgetSyntheticFamilySource(r.Context(), request.Preview, true)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySourceForgetResultResponse{ContractVersion: familySourceForgetContractVersion, Result: result})
}

func (h *Handler) readFamilySourceStatus(w http.ResponseWriter, r *http.Request, adultID string) {
	if len(r.URL.Query()) != 0 {
		writeError(w, http.StatusBadRequest, "source status uses only the authenticated adult and exact path references")
		return
	}
	repository, err := h.familySourceForgetRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	status, err := repository.ReadSyntheticFamilySourceStatus(r.Context(), adultID, r.PathValue("sourceID"), r.PathValue("sourceRef"))
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySourceStatusResponse{ContractVersion: familySourceForgetContractVersion, Status: status})
}
