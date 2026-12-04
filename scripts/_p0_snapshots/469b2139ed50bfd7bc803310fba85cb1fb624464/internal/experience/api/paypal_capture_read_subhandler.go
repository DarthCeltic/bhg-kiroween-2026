package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalCaptureShowRoute = "POST /api/v1/execution/paypal/payments/captures/show"

type paypalCaptureShowRequest struct {
	CaptureID           string `json:"capture_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalCaptureReadAPI struct {
	service *execution.PayPalCaptureReadService
}

// registerPayPalCaptureReadRoutes mounts owner-authorized local synthetic
// capture and authorization readers. Neither reads credentials or opens a
// network client.
func (h *Handler) registerPayPalCaptureReadRoutes(mux *http.ServeMux) {
	api := paypalCaptureReadAPI{service: execution.NewSyntheticPayPalCaptureReadService()}
	mux.HandleFunc(paypalCaptureShowRoute, h.requireSensitiveAuthorizationFor(api.show))
	h.registerPayPalAuthorizationReadRoutes(mux)
}

func (api paypalCaptureReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic captured-payment detail is unavailable")
		return
	}
	var request paypalCaptureShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only captured-payment detail before continuing")
		return
	}
	permission := execution.PayPalCaptureReadPermission{
		Operation: execution.PayPalCaptureShowOperation, ExactOAuthScope: execution.PayPalPaymentAuthCaptureScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalCaptureShowQuery{CaptureID: request.CaptureID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalCapturePermission):
			writeError(w, http.StatusForbidden, "the exact read-only captured-payment detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalCaptureQuery):
			writeError(w, http.StatusBadRequest, "select the capture ID from the synthetic fixture")
		case errors.Is(err, execution.ErrPayPalCaptureNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic capture fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic capture provider did not return a safe summary")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
