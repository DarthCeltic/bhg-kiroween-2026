package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func (h *Handler) searchLifePulseSportsSchedule(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.lifePulseSports == nil {
		writeError(w, http.StatusServiceUnavailable, "the optional SportsDataIO Global schedule reader is not configured in this runtime")
		return
	}
	var query execution.LifePulseSportsQuery
	if !decodeStrictJSON(w, r, &query) {
		return
	}
	result, err := h.lifePulseSports.SearchSchedule(r.Context(), query)
	switch {
	case errors.Is(err, execution.ErrLifePulseSportsQueryInvalid):
		writeError(w, http.StatusBadRequest, "choose a sports interest, provider sport and competition slugs, and one valid UTC date")
	case errors.Is(err, execution.ErrLifePulseNewsRateLimited):
		writeError(w, http.StatusTooManyRequests, "the sports source is rate limiting this read; wait before trying again")
	case errors.Is(err, execution.ErrLifePulseSportsUnavailable):
		writeError(w, http.StatusBadGateway, "the configured sports source is unavailable for this read")
	case errors.Is(err, execution.ErrLifePulseSportsInvalid):
		writeError(w, http.StatusBadGateway, "the configured sports source returned an invalid response")
	case err != nil:
		writeError(w, http.StatusBadGateway, "the sports schedule could not be read")
	default:
		writeJSON(w, http.StatusOK, result)
	}
}

func (h *Handler) searchLifePulseSportsResults(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.lifePulseSports == nil {
		writeError(w, http.StatusServiceUnavailable, "the optional SportsDataIO Global results reader is not configured in this runtime")
		return
	}
	var query execution.LifePulseSportsResultsQuery
	if !decodeStrictJSON(w, r, &query) {
		return
	}
	result, err := h.lifePulseSports.SearchResults(r.Context(), query)
	switch {
	case errors.Is(err, execution.ErrLifePulseSportsQueryInvalid):
		writeError(w, http.StatusBadRequest, "choose a sports interest, provider sport and competition slugs, one valid UTC date, and final or live results")
	case errors.Is(err, execution.ErrLifePulseNewsRateLimited):
		writeError(w, http.StatusTooManyRequests, "the sports source is rate limiting this read; wait before trying again")
	case errors.Is(err, execution.ErrLifePulseSportsUnavailable):
		writeError(w, http.StatusBadGateway, "the configured sports source is unavailable for this results read")
	case errors.Is(err, execution.ErrLifePulseSportsInvalid):
		writeError(w, http.StatusBadGateway, "the configured sports source returned an invalid results response")
	case err != nil:
		writeError(w, http.StatusBadGateway, "sports results could not be read")
	default:
		writeJSON(w, http.StatusOK, result)
	}
}
