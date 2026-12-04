package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalRecurringInvoiceSeriesSearchRoute = "POST /api/v1/execution/paypal/recurring-invoices/search"

type paypalRecurringInvoiceSeriesSearchRequest struct {
	FilterStatus         string   `json:"filter_status,omitempty"`
	ConfirmSyntheticRead bool     `json:"confirm_synthetic_read"`
	AcknowledgeScopes    []string `json:"acknowledge_documented_scopes"`
}

type paypalRecurringInvoiceSeriesSearchAPI struct {
	service *execution.PayPalRecurringInvoiceSeriesSearchService
}

// registerPayPalRecurringInvoiceSeriesSearchRoutes mounts the isolated,
// owner-gated synthetic search. It never resolves PayPal credentials or
// constructs an external client.
func (h *Handler) registerPayPalRecurringInvoiceSeriesSearchRoutes(mux *http.ServeMux) {
	api := paypalRecurringInvoiceSeriesSearchAPI{service: execution.NewSyntheticPayPalRecurringInvoiceSeriesSearchService()}
	mux.HandleFunc(paypalRecurringInvoiceSeriesSearchRoute, h.requireSensitiveAuthorizationFor(api.search))
}

func (api paypalRecurringInvoiceSeriesSearchAPI) search(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writePayPalRecurringInvoiceSeriesSearchUnknown(w, "the local recurring-series reader is unavailable")
		return
	}
	var request paypalRecurringInvoiceSeriesSearchRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !samePayPalRecurringInvoiceSeriesStrings(request.AcknowledgeScopes, execution.PayPalRecurringInvoiceSeriesSearchScopes()) {
		writeError(w, http.StatusBadRequest, "confirm the synthetic recurring-series search and acknowledge the exact documented scope set")
		return
	}
	result, err := api.service.Search(r.Context(), execution.PayPalRecurringInvoiceSeriesSearchQuery{Status: request.FilterStatus}, execution.PayPalRecurringInvoiceSeriesSearchPermission{
		Operation:        execution.PayPalRecurringInvoiceSeriesSearchOperation,
		DocumentedScopes: append([]string(nil), request.AcknowledgeScopes...),
		ReadOnly:         true,
		OwnerConfirmed:   request.ConfirmSyntheticRead,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesPermission):
			writeError(w, http.StatusForbidden, "the exact recurring-series search boundary is unavailable")
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesQuery):
			writeError(w, http.StatusBadRequest, "filter_status must be empty, DRAFT, ACTIVE, CANCELLED, or EXPIRED")
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesProvider), errors.Is(err, execution.ErrPayPalRecurringInvoiceSeriesResult):
			writePayPalRecurringInvoiceSeriesSearchUnknown(w, "no safe recurring-series result is available; current state is unknown")
		default:
			writePayPalRecurringInvoiceSeriesSearchUnknown(w, "no safe recurring-series result is available; current state is unknown")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalRecurringInvoiceSeriesSearchUnknown(w http.ResponseWriter, message string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: message})
}

func samePayPalRecurringInvoiceSeriesStrings(left, right []string) bool {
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
