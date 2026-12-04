package api

import (
	"errors"
	"net/http"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

type familySharingHouseholdExitRequest struct {
	ContractVersion  string `json:"contract_version"`
	ReviewedRevision uint64 `json:"reviewed_revision"`
	ConfirmExactExit bool   `json:"confirm_exact_exit"`
}

type familySharingHouseholdExitImpactResponse struct {
	ContractVersion string                                        `json:"contract_version"`
	Impact          agentcontext.FamilySharingHouseholdExitImpact `json:"impact"`
}

type familySharingHouseholdExitReceiptResponse struct {
	ContractVersion string                                          `json:"contract_version"`
	Receipt         *agentcontext.FamilySharingHouseholdExitReceipt `json:"receipt"`
}

func registerFamilySharingHouseholdExitRoutes(mux *http.ServeMux, handler *Handler) {
	prefix := familySharingAPIPrefix + "/household-exit"
	mux.HandleFunc("GET "+prefix+"/impact", handler.familySharingRoute(handler.readFamilySharingHouseholdExitImpact))
	mux.HandleFunc("GET "+prefix+"/receipt", handler.familySharingRoute(handler.readFamilySharingHouseholdExitReceipt))
	mux.HandleFunc("POST "+prefix, handler.familySharingRoute(handler.exitFamilySharingHousehold))
}

func (h *Handler) familySharingHouseholdExitRepository() (privatepersonal.FamilySharingHouseholdExitRepository, error) {
	repository, err := h.familySharingRepository()
	if err != nil {
		return nil, err
	}
	exitRepository, ok := repository.(privatepersonal.FamilySharingHouseholdExitRepository)
	if !ok || exitRepository == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	return exitRepository, nil
}

func (h *Handler) readFamilySharingHouseholdExitImpact(w http.ResponseWriter, r *http.Request, adultID string) {
	if len(r.URL.Query()) != 0 {
		writeError(w, http.StatusBadRequest, "household exit derives the adult identity from the authenticated session")
		return
	}
	repository, err := h.familySharingHouseholdExitRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	impact, err := repository.PreviewHouseholdExit(r.Context(), adultID)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingHouseholdExitImpactResponse{
		ContractVersion: agentcontext.FamilySharingHouseholdExitContractVersion,
		Impact:          impact,
	})
}

func (h *Handler) readFamilySharingHouseholdExitReceipt(w http.ResponseWriter, r *http.Request, adultID string) {
	if len(r.URL.Query()) != 0 {
		writeError(w, http.StatusBadRequest, "household exit derives the adult identity from the authenticated session")
		return
	}
	repository, err := h.familySharingHouseholdExitRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	receipt, err := repository.ReadHouseholdExitReceipt(r.Context(), adultID)
	if errors.Is(err, agentcontext.ErrFamilySharingNotFound) {
		writeJSON(w, http.StatusOK, familySharingHouseholdExitReceiptResponse{
			ContractVersion: agentcontext.FamilySharingHouseholdExitContractVersion,
		})
		return
	}
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingHouseholdExitReceiptResponse{
		ContractVersion: agentcontext.FamilySharingHouseholdExitContractVersion,
		Receipt:         &receipt,
	})
}

func (h *Handler) exitFamilySharingHousehold(w http.ResponseWriter, r *http.Request, adultID string) {
	var request familySharingHouseholdExitRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ContractVersion != agentcontext.FamilySharingHouseholdExitContractVersion || !request.ConfirmExactExit || len(r.URL.Query()) != 0 {
		writeError(w, http.StatusBadRequest, "confirm the exact reviewed household-exit revision")
		return
	}
	repository, err := h.familySharingHouseholdExitRepository()
	if err != nil {
		h.unavailableFamilySharing(w)
		return
	}
	receipt, err := repository.ExitAdult(r.Context(), adultID, request.ReviewedRevision, true)
	if err != nil {
		writeFamilySharingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, familySharingHouseholdExitReceiptResponse{
		ContractVersion: agentcontext.FamilySharingHouseholdExitContractVersion,
		Receipt:         &receipt,
	})
}
