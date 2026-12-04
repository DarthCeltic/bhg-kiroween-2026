package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type lifePulseLegislationSearchRequest struct {
	Topics []execution.LifePulseTopic `json:"topics"`
}

func (h *Handler) searchLifePulseLegislation(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.lifePulseLegislation == nil {
		writeError(w, http.StatusServiceUnavailable, "the optional Congress.gov legislation reader is not configured in this runtime")
		return
	}
	var request lifePulseLegislationSearchRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	result, err := h.lifePulseLegislation.Search(r.Context(), request.Topics)
	switch {
	case errors.Is(err, execution.ErrLifePulseLegislationQuery):
		writeError(w, http.StatusBadRequest, "select at least one valid politics interest before checking federal bill actions")
	case errors.Is(err, execution.ErrLifePulseNewsRateLimited):
		writeError(w, http.StatusTooManyRequests, "Congress.gov is rate limiting this read; wait before trying again")
	case errors.Is(err, execution.ErrLifePulseLegislationUnavailable):
		writeError(w, http.StatusBadGateway, "Congress.gov is unavailable for this read")
	case errors.Is(err, execution.ErrLifePulseLegislationInvalid):
		writeError(w, http.StatusBadGateway, "Congress.gov returned an invalid response")
	case err != nil:
		writeError(w, http.StatusBadGateway, "federal bill actions could not be read")
	default:
		writeJSON(w, http.StatusOK, result)
	}
}
