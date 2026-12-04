package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalRecurringInvoiceSeriesReadRoute = "POST /api/v1/execution/paypal/recurring-invoices/show"

type paypalRecurringInvoiceSeriesReadRequest struct {
	SeriesID             string   `json:"series_id"`
	ConfirmSyntheticRead bool     `json:"confirm_synthetic_read"`
	AcknowledgeScopes    []string `json:"acknowledge_documented_scopes"`
}

type paypalRecurringInvoiceSeriesReadAPI struct {
	service *execution.PayPalRecurringInvoiceSeriesReadService
}

// registerPayPalRecurringInvoiceSeriesReadRoutes mounts the isolated,
// owner-gated synthetic detail read. It never resolves provider credentials or
// constructs an external client.
func (h *Handler) registerPayPalRecurringInvoiceSeriesReadRoutes(mux *http.ServeMux) {
	api := paypalRecurringInvoiceSeriesReadAPI{service: execution.NewSyntheticPayPalRecurringInvoiceSeriesReadService()}
	mux.HandleFunc(paypalRecurringInvoiceSeriesReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalRecurringInvoiceSeriesReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to submit an explicitly confirmed local read request")
		return
	}
	if api.service == nil {
		writePayPalRecurringInvoiceSeriesReadUnknown(w, "the local recurring-series reader is unavailable")
		return
	}
	var request paypalRecurringInvoiceSeriesReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !samePayPalRecurringInvoiceSeriesReadStrings(request.AcknowledgeScopes, execution.PayPalRecurringInvoiceSeriesReadScopes()) {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic recurring-series read and acknowledge both documented scopes")
		return
	}
	result, err := api.service.Read(r.Context(), execution.PayPalRecurringInvoiceSeriesReadQuery{SeriesID: request.SeriesID}, execution.PayPalRecurringInvoiceSeriesReadPermission{
		Operation:        execution.PayPalRecurringInvoiceSeriesReadOperation,
		DocumentedScopes: append([]string(nil), request.AcknowledgeScopes...),
		ReadOnly:         true,
		OwnerConfirmed:   request.ConfirmSyntheticRead,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesReadPermission):
			writeError(w, http.StatusForbidden, "the exact recurring-series detail read boundary is unavailable")
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesReadQuery):
			writeError(w, http.StatusBadRequest, "series_id must match the documented 20-character RI identifier format")
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesReadProvider), errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesReadResult), errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesReadNotFound):
			writePayPalRecurringInvoiceSeriesReadUnknown(w, "no safe recurring-series detail is available; current state is UNKNOWN")
		default:
			writePayPalRecurringInvoiceSeriesReadUnknown(w, "no safe recurring-series detail is available; current state is UNKNOWN")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalRecurringInvoiceSeriesReadUnknown(w http.ResponseWriter, message string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: message})
}

func samePayPalRecurringInvoiceSeriesReadStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range right {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
