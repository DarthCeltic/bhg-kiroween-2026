package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalDailySummaryReadRoute = "POST /api/v1/execution/paypal/reporting/daily-summary/read"

type paypalDailySummaryReadRequest struct {
	FromDate            string `json:"from_date"`
	ToDate              string `json:"to_date"`
	Locale              string `json:"locale"`
	ConfirmReadOnlyRead bool   `json:"confirm_read_only_read"`
}

type paypalDailySummaryReadAPI struct {
	service *execution.PayPalDailySummaryReadService
}

// registerPayPalDailySummaryReadRoutes mounts an owner-verified sub-handler
// backed only by the deterministic offline fake. It never reads PayPal
// configuration or creates a provider network client.
func (h *Handler) registerPayPalDailySummaryReadRoutes(mux *http.ServeMux) {
	api := paypalDailySummaryReadAPI{service: execution.NewSyntheticPayPalDailySummaryReadService()}
	mux.HandleFunc(paypalDailySummaryReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalDailySummaryReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic daily summary is unavailable")
		return
	}
	var request paypalDailySummaryReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyRead {
		writeError(w, http.StatusBadRequest, "confirm the read-only synthetic daily summary before continuing")
		return
	}
	permission := execution.PayPalDailySummaryReadPermission{
		Operation:       execution.PayPalDailySummaryReadOperation,
		ExactOAuthScope: execution.PayPalDailySummaryReadScope,
		ReadOnly:        true,
		OwnerConfirmed:  request.ConfirmReadOnlyRead,
	}
	result, err := api.service.Read(r.Context(), execution.PayPalDailySummaryReadQuery{
		FromDate: request.FromDate,
		ToDate:   request.ToDate,
		Locale:   request.Locale,
	}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalDailySummaryReadPermission):
			writeError(w, http.StatusForbidden, "the exact read-only daily-summary permission is unavailable")
		case errors.Is(err, execution.ErrPayPalDailySummaryReadQuery):
			writeError(w, http.StatusBadRequest, "provide a valid locale and a date range no longer than 31 days")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic daily-summary provider did not return a safe result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
