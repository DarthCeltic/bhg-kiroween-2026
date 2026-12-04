package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalAuthorizationShowRoute = "POST /api/v1/execution/paypal/payments/authorizations/show"

type paypalAuthorizationShowRequest struct {
	AuthorizationID     string `json:"authorization_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalAuthorizationReadAPI struct {
	service *execution.PayPalAuthorizationReadService
}

// registerPayPalAuthorizationReadRoutes mounts one owner-authorized local
// synthetic authorization reader. The fixture provider is deterministic and
// cannot read credentials or contact PayPal.
func (h *Handler) registerPayPalAuthorizationReadRoutes(mux *http.ServeMux) {
	api := paypalAuthorizationReadAPI{service: execution.NewSyntheticPayPalAuthorizationReadService()}
	mux.HandleFunc(paypalAuthorizationShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalAuthorizationReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic authorized-payment detail is unavailable")
		return
	}
	var request paypalAuthorizationShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only authorized-payment detail before continuing")
		return
	}
	permission := execution.PayPalAuthorizationReadPermission{
		Operation: execution.PayPalAuthorizationShowOperation, ExactOAuthScope: execution.PayPalPaymentAuthCaptureScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalAuthorizationShowQuery{AuthorizationID: request.AuthorizationID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalAuthorizationPermission):
			writeError(w, http.StatusForbidden, "the exact read-only authorized-payment detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalAuthorizationQuery):
			writeError(w, http.StatusBadRequest, "select the authorization ID from the synthetic fixture")
		case errors.Is(err, execution.ErrPayPalAuthorizationNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic authorization fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic authorized-payment provider did not return a safe summary")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
