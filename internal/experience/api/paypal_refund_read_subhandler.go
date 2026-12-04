package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalRefundShowRoute = "POST /api/v1/execution/paypal/payments/refunds/show"

type paypalRefundShowRequest struct {
	RefundID            string `json:"refund_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalRefundReadAPI struct {
	service *execution.PayPalRefundReadService
}

// registerPayPalRefundReadRoutes mounts only an owner-authorized local
// synthetic refund reader. It never reads credentials or creates a network client.
func (h *Handler) registerPayPalRefundReadRoutes(mux *http.ServeMux) {
	api := paypalRefundReadAPI{service: execution.NewSyntheticPayPalRefundReadService()}
	mux.HandleFunc(paypalRefundShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalRefundReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic refund detail is unavailable")
		return
	}
	var request paypalRefundShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only refund detail before continuing")
		return
	}
	permission := execution.PayPalRefundReadPermission{
		Operation: execution.PayPalRefundShowOperation, ExactOAuthScope: execution.PayPalRefundScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalRefundShowQuery{RefundID: request.RefundID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalRefundPermission):
			writeError(w, http.StatusForbidden, "the exact read-only refund detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalRefundQuery):
			writeError(w, http.StatusBadRequest, "select the refund ID from the synthetic fixture")
		case errors.Is(err, execution.ErrPayPalRefundNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic refund fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic refund provider did not return a safe summary")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
