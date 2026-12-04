package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func (h *Handler) searchLifePulseReleases(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.lifePulseReleases == nil {
		writeError(w, http.StatusServiceUnavailable, "the optional TMDB release reader is not configured in this runtime")
		return
	}
	var query execution.LifePulseReleasesQuery
	if !decodeStrictJSON(w, r, &query) {
		return
	}
	result, err := h.lifePulseReleases.Search(r.Context(), query)
	switch {
	case errors.Is(err, execution.ErrLifePulseReleasesQuery):
		writeError(w, http.StatusBadRequest, "choose a media type, two-letter region, date window of at most 31 days, and at least one interest")
	case errors.Is(err, execution.ErrLifePulseNewsRateLimited):
		writeError(w, http.StatusTooManyRequests, "TMDB is rate limiting this read; wait before trying again")
	case errors.Is(err, execution.ErrLifePulseReleasesUnavailable):
		writeError(w, http.StatusBadGateway, "the configured TMDB source is unavailable for this read")
	case errors.Is(err, execution.ErrLifePulseReleasesInvalid):
		writeError(w, http.StatusBadGateway, "TMDB returned an invalid release response")
	case err != nil:
		writeError(w, http.StatusBadGateway, "the release lookup could not be completed")
	default:
		writeJSON(w, http.StatusOK, result)
	}
}
