package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalBalanceReadRoute = "POST /api/v1/execution/paypal/balances/read"

type paypalBalanceReadRequest struct {
	AsOfTime            *time.Time `json:"as_of_time,omitempty"`
	CurrencyCode        string     `json:"currency_code,omitempty"`
	ConfirmReadOnlyRead bool       `json:"confirm_read_only_read"`
}

type paypalBalanceReadAPI struct {
	service *execution.PayPalBalanceReadService
}

// registerPayPalBalanceReadRoutes mounts a dedicated owner-verified
// sub-handler using only the deterministic offline fake. It never reads
// PayPal configuration or creates a provider network client.
func (h *Handler) registerPayPalBalanceReadRoutes(mux *http.ServeMux) {
	api := paypalBalanceReadAPI{service: execution.NewSyntheticPayPalBalanceReadService()}
	mux.HandleFunc(paypalBalanceReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalBalanceReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic balance snapshot is unavailable")
		return
	}
	var request paypalBalanceReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyRead {
		writeError(w, http.StatusBadRequest, "confirm the read-only synthetic balance snapshot before continuing")
		return
	}
	permission := execution.PayPalBalanceReadPermission{
		Operation:       execution.PayPalBalanceReadOperation,
		ExactOAuthScope: execution.PayPalBalanceReadScope,
		ReadOnly:        true,
		OwnerConfirmed:  request.ConfirmReadOnlyRead,
	}
	result, err := api.service.Read(r.Context(), execution.PayPalBalanceReadQuery{
		AsOfTime:     request.AsOfTime,
		CurrencyCode: request.CurrencyCode,
	}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalBalanceReadPermission):
			writeError(w, http.StatusForbidden, "the exact read-only balance permission is unavailable")
		case errors.Is(err, execution.ErrPayPalBalanceReadQuery):
			writeError(w, http.StatusBadRequest, "provide a valid currency and an optional timestamp from the previous three years")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic balance provider did not return a safe snapshot")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
