package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalPayoutBatchShowRoute = "POST /api/v1/execution/paypal/payouts/batch/show"

type paypalPayoutBatchShowRequest struct {
	BatchID             string `json:"batch_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalPayoutBatchReadAPI struct {
	service *execution.PayPalPayoutBatchReadService
}

// registerPayPalPayoutBatchReadRoutes mounts only an owner-authorized local
// synthetic fixture reader. It never reads credentials or creates a network client.
func (h *Handler) registerPayPalPayoutBatchReadRoutes(mux *http.ServeMux) {
	api := paypalPayoutBatchReadAPI{service: execution.NewSyntheticPayPalPayoutBatchReadService()}
	mux.HandleFunc(paypalPayoutBatchShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalPayoutBatchReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic PayPal payout batch detail is unavailable")
		return
	}
	var request paypalPayoutBatchShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only payout batch detail before continuing")
		return
	}
	permission := execution.PayPalPayoutBatchReadPermission{
		Operation: execution.PayPalPayoutBatchShowOperation, ExactOAuthScope: execution.PayPalPayoutsReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalPayoutBatchShowQuery{BatchID: request.BatchID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalPayoutBatchPermission):
			writeError(w, http.StatusForbidden, "the exact read-only payout batch detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalPayoutBatchQuery):
			writeError(w, http.StatusBadRequest, "select the payout batch ID from the synthetic fixture")
		case errors.Is(err, execution.ErrPayPalPayoutBatchNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic payout batch fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic payout batch provider did not return a safe summary")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
