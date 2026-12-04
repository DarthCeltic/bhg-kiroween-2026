package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type lifePulseNewsSearchRequest struct {
	Topics []execution.LifePulseTopic `json:"topics"`
}

func requireLocalExplicitRead(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-BHG-Owner-Started") != "true" {
			writeError(w, http.StatusForbidden, "this public read requires an explicit owner-started request from the BHG interface")
			return
		}
		next.ServeHTTP(w, r)
	}
}

func (h *Handler) searchLifePulseNews(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.lifePulseNews == nil {
		writeError(w, http.StatusServiceUnavailable, "the Life Pulse public-news reader is unavailable")
		return
	}
	var request lifePulseNewsSearchRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	result, err := h.lifePulseNews.Search(r.Context(), request.Topics)
	switch {
	case errors.Is(err, execution.ErrLifePulseNewsQueryInvalid):
		writeError(w, http.StatusBadRequest, "choose one to thirty-two supported topics and keep the encoded search query within 4096 bytes")
		return
	case errors.Is(err, execution.ErrLifePulseNewsRateLimited):
		writeError(w, http.StatusTooManyRequests, "the public news index is rate limiting searches; wait before retrying")
		return
	case errors.Is(err, execution.ErrLifePulseNewsUnavailable):
		writeError(w, http.StatusBadGateway, "the public news index is unavailable for this search")
		return
	case errors.Is(err, execution.ErrLifePulseNewsInvalid):
		writeError(w, http.StatusBadGateway, "the public news index returned an invalid response")
		return
	case err != nil:
		writeError(w, http.StatusBadGateway, "the public news search could not be completed")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
