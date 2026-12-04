package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalTrackingShowRoute = "POST /api/v1/execution/paypal/shipping/trackers/show"

type paypalTrackingShowRequest struct {
	TrackerID           string `json:"tracker_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalTrackingReadAPI struct {
	service *execution.PayPalTrackingReadService
}

// registerPayPalTrackingReadRoutes mounts one owner-authorized synthetic
// tracker reader. It does not read credentials or create a network client.
func (h *Handler) registerPayPalTrackingReadRoutes(mux *http.ServeMux) {
	api := paypalTrackingReadAPI{service: execution.NewSyntheticPayPalTrackingReadService()}
	mux.HandleFunc(paypalTrackingShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalTrackingReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic tracking detail is unavailable")
		return
	}
	var request paypalTrackingShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only tracking review before continuing")
		return
	}
	permission := execution.PayPalTrackingReadPermission{
		Operation: execution.PayPalTrackingShowOperation, ExactOAuthScope: execution.PayPalTrackingReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalTrackingShowQuery{TrackerID: request.TrackerID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalTrackingPermission):
			writeError(w, http.StatusForbidden, "the exact read-only tracking detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalTrackingQuery):
			writeError(w, http.StatusBadRequest, "select the tracker ID from the synthetic fixture")
		case errors.Is(err, execution.ErrPayPalTrackingNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic tracker fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic tracking provider did not return a safe summary")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
