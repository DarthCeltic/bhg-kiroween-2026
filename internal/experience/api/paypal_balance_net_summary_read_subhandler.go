package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalBalanceNetSummaryReadRoute = "POST /api/v1/execution/paypal/reporting/balance-net-summary/read"

type paypalBalanceNetSummaryReadRequest struct {
	FromDate            string `json:"from_date"`
	ToDate              string `json:"to_date"`
	Locale              string `json:"locale"`
	ConfirmReadOnlyRead bool   `json:"confirm_read_only_read"`
}

type paypalBalanceNetSummaryReadAPI struct {
	service *execution.PayPalBalanceNetSummaryReadService
}

// registerPayPalBalanceNetSummaryReadRoutes mounts a protected sub-handler
// backed only by the deterministic offline fake. It never opens a PayPal
// client or reads provider credentials.
func (h *Handler) registerPayPalBalanceNetSummaryReadRoutes(mux *http.ServeMux) {
	api := paypalBalanceNetSummaryReadAPI{service: execution.NewSyntheticPayPalBalanceNetSummaryReadService()}
	mux.HandleFunc(paypalBalanceNetSummaryReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalBalanceNetSummaryReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic balance/net summary is unavailable")
		return
	}
	var request paypalBalanceNetSummaryReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyRead {
		writeError(w, http.StatusBadRequest, "confirm the synthetic-only read-only balance/net summary before continuing")
		return
	}
	permission := execution.PayPalBalanceNetSummaryReadPermission{
		Operation:       execution.PayPalBalanceNetSummaryReadOperation,
		ExactOAuthScope: execution.PayPalBalanceNetSummaryReadScope,
		ReadOnly:        true,
		OwnerConfirmed:  request.ConfirmReadOnlyRead,
	}
	result, err := api.service.Read(r.Context(), execution.PayPalBalanceNetSummaryReadQuery{
		FromDate: request.FromDate,
		ToDate:   request.ToDate,
		Locale:   request.Locale,
	}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalBalanceNetSummaryReadPermission):
			writeError(w, http.StatusForbidden, "the exact read-only balance/net-summary permission is unavailable")
		case errors.Is(err, execution.ErrPayPalBalanceNetSummaryReadQuery):
			writeError(w, http.StatusBadRequest, "provide a valid locale and a date range no longer than 31 days")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic balance/net-summary provider did not return a safe result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
