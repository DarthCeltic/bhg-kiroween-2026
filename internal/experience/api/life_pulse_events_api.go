package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func (h *Handler) searchLifePulseEvents(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.lifePulseEvents == nil {
		writeError(w, http.StatusServiceUnavailable, "the optional Ticketmaster Discovery event reader is not configured in this runtime")
		return
	}
	var query execution.LifePulseEventsQuery
	if !decodeStrictJSON(w, r, &query) {
		return
	}
	result, err := h.lifePulseEvents.Search(r.Context(), query)
	switch {
	case errors.Is(err, execution.ErrLifePulseEventsQuery):
		writeError(w, http.StatusBadRequest, "choose one city and country, a date window of at most 31 days, and at least one interest")
	case errors.Is(err, execution.ErrLifePulseNewsRateLimited):
		writeError(w, http.StatusTooManyRequests, "the events source is rate limiting this read; wait before trying again")
	case errors.Is(err, execution.ErrLifePulseEventsUnavailable):
		writeError(w, http.StatusBadGateway, "the configured events source is unavailable for this read")
	case errors.Is(err, execution.ErrLifePulseEventsInvalid):
		writeError(w, http.StatusBadGateway, "the configured events source returned an invalid response")
	case err != nil:
		writeError(w, http.StatusBadGateway, "the event lookup could not be completed")
	default:
		writeJSON(w, http.StatusOK, result)
	}
}
