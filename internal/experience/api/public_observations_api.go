package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func (h *Handler) readNWSHourlyForecast(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.nwsHourlyForecast == nil {
		writeError(w, http.StatusServiceUnavailable, "the fixed public forecast reader is unavailable")
		return
	}
	result, err := h.nwsHourlyForecast.Read(r.Context())
	if err != nil {
		if errors.Is(err, execution.ErrPublicObservationUnavailable) {
			writeError(w, http.StatusBadGateway, publicObservationErrorMessage("public forecast", err))
			return
		}
		writeError(w, http.StatusBadGateway, "the public forecast response was invalid")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) readNWSLocationHourlyForecast(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h == nil || h.nwsLocationHourlyForecast == nil {
		writeError(w, http.StatusServiceUnavailable, "the public forecast reader is unavailable")
		return
	}
	var request struct {
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.Latitude == nil || request.Longitude == nil {
		writeError(w, http.StatusBadRequest, "enter a valid latitude and longitude for a forecast point")
		return
	}
	result, err := h.nwsLocationHourlyForecast.ReadAt(r.Context(), *request.Latitude, *request.Longitude)
	switch {
	case errors.Is(err, execution.ErrNWSForecastLocationInvalid):
		writeError(w, http.StatusBadRequest, "enter a valid latitude and longitude for a forecast point")
		return
	case errors.Is(err, execution.ErrPublicObservationUnavailable):
		writeError(w, http.StatusBadGateway, publicObservationErrorMessage("public forecast", err))
		return
	case err != nil:
		writeError(w, http.StatusBadGateway, "the public forecast response was invalid")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) readLifePulseNWSAlerts(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.nwsActiveAlerts == nil {
		writeError(w, http.StatusServiceUnavailable, "the National Weather Service alert reader is unavailable")
		return
	}
	var request struct {
		Area string `json:"area"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	result, err := h.nwsActiveAlerts.Read(r.Context(), request.Area)
	switch {
	case errors.Is(err, execution.ErrNWSAlertAreaInvalid):
		writeError(w, http.StatusBadRequest, "choose one valid two-letter U.S. state or territory code; BHG sends only that selection to the National Weather Service")
		return
	case errors.Is(err, execution.ErrPublicObservationUnavailable):
		writeError(w, http.StatusBadGateway, publicObservationErrorMessage("National Weather Service active-alert feed", err))
		return
	case err != nil:
		writeError(w, http.StatusBadGateway, "the National Weather Service active-alert response was invalid")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) readNYCTrafficSample(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.nycTrafficSpeed == nil {
		writeError(w, http.StatusServiceUnavailable, "the fixed public traffic reader is unavailable")
		return
	}
	result, err := h.nycTrafficSpeed.Read(r.Context())
	if err != nil {
		if errors.Is(err, execution.ErrPublicObservationUnavailable) {
			writeError(w, http.StatusBadGateway, publicObservationErrorMessage("public traffic feed", err))
			return
		}
		writeError(w, http.StatusBadGateway, "the public traffic response was invalid")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func publicObservationErrorMessage(source string, err error) string {
	var transportErr *execution.PublicObservationTransportError
	if !errors.As(err, &transportErr) {
		return "the " + source + " could not be read"
	}
	phase := transportErr.PhaseName()
	if transportErr.TimedOut() {
		return "the " + source + " request timed out during transport phase " + phase
	}
	return "the " + source + " request failed during transport phase " + phase
}
