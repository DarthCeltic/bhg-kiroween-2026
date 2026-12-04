package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalInvoiceReminderConfigurationReadRoute = "POST /api/v1/execution/paypal/invoice-reminder-configurations/list"

type paypalInvoiceReminderConfigurationReadRequest struct {
	FilterType           string   `json:"filter_type,omitempty"`
	ConfirmSyntheticRead bool     `json:"confirm_synthetic_read"`
	AcknowledgeScopes    []string `json:"acknowledge_documented_scopes"`
}

type paypalInvoiceReminderConfigurationReadAPI struct {
	service *execution.PayPalInvoiceReminderConfigurationReadService
}

// registerPayPalInvoiceReminderConfigurationReadRoutes mounts the isolated,
// owner-gated synthetic sub-handler. It never resolves PayPal credentials or
// constructs a network client.
func (h *Handler) registerPayPalInvoiceReminderConfigurationReadRoutes(mux *http.ServeMux) {
	api := paypalInvoiceReminderConfigurationReadAPI{service: execution.NewSyntheticPayPalInvoiceReminderConfigurationReadService()}
	mux.HandleFunc(paypalInvoiceReminderConfigurationReadRoute, h.requireSensitiveAuthorizationFor(api.list))
}

func (api paypalInvoiceReminderConfigurationReadAPI) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writePayPalInvoiceReminderConfigurationUnknown(w, "the local reminder-configuration reader is unavailable")
		return
	}
	var request paypalInvoiceReminderConfigurationReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !sameStringSlice(request.AcknowledgeScopes, execution.PayPalInvoiceReminderConfigurationReadScopes()) {
		writeError(w, http.StatusBadRequest, "confirm the synthetic reminder read and acknowledge the exact documented scope set")
		return
	}
	result, err := api.service.List(r.Context(), execution.PayPalInvoiceReminderConfigurationReadQuery{Type: request.FilterType}, execution.PayPalInvoiceReminderConfigurationReadPermission{
		Operation:        execution.PayPalInvoiceReminderConfigurationReadOperation,
		DocumentedScopes: append([]string(nil), request.AcknowledgeScopes...),
		ReadOnly:         true,
		OwnerConfirmed:   request.ConfirmSyntheticRead,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalInvoiceReminderConfigurationPermission):
			writeError(w, http.StatusForbidden, "the exact reminder-configuration read boundary is unavailable")
		case errors.Is(err, execution.ErrPayPalInvoiceReminderConfigurationQuery):
			writeError(w, http.StatusBadRequest, "filter_type must be empty, BEFORE_DUE, or AFTER_DUE")
		case errors.Is(err, execution.ErrPayPalInvoiceReminderConfigurationProvider), errors.Is(err, execution.ErrPayPalInvoiceReminderConfigurationResult):
			writePayPalInvoiceReminderConfigurationUnknown(w, "no safe reminder-configuration result is available; current state is unknown")
		default:
			writePayPalInvoiceReminderConfigurationUnknown(w, "no safe reminder-configuration result is available; current state is unknown")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalInvoiceReminderConfigurationUnknown(w http.ResponseWriter, message string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: message})
}

func sameStringSlice(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
