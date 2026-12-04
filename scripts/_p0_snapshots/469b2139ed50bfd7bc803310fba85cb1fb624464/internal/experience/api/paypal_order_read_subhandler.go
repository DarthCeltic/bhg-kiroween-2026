package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalOrderReadRoute = "POST /api/v1/execution/paypal/orders/show"

type paypalOrderReadRequest struct {
	OrderID               string `json:"order_id"`
	ConfirmReadOnlyLookup bool   `json:"confirm_read_only_lookup"`
}

type paypalOrderReadAPI struct {
	service *execution.PayPalOrderReadService
}

// registerPayPalOrderReadRoutes mounts an owner-verified synthetic sub-handler.
// It never reads PayPal credentials or creates a provider network client.
func (h *Handler) registerPayPalOrderReadRoutes(mux *http.ServeMux) {
	api := paypalOrderReadAPI{service: execution.NewSyntheticPayPalOrderReadService()}
	mux.HandleFunc(paypalOrderReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalOrderReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic PayPal order lookup is unavailable")
		return
	}
	var request paypalOrderReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyLookup {
		writeError(w, http.StatusBadRequest, "confirm this synthetic read-only order lookup before continuing")
		return
	}
	permission := execution.PayPalOrderReadPermission{
		Operation:       execution.PayPalOrderReadOperation,
		ExactOAuthScope: execution.PayPalOrderReadScope,
		ReadOnly:        true,
		OwnerConfirmed:  request.ConfirmReadOnlyLookup,
	}
	result, err := api.service.Read(r.Context(), execution.PayPalOrderReadQuery{OrderID: request.OrderID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalOrderReadPermission):
			writeError(w, http.StatusForbidden, "the exact read-only order operation is unavailable")
		case errors.Is(err, execution.ErrPayPalOrderReadQuery):
			writeError(w, http.StatusBadRequest, "provide an uppercase alphanumeric order ID of at most 36 characters")
		case errors.Is(err, execution.ErrPayPalOrderReadNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic order sample was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic order provider did not return a safe summary")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
