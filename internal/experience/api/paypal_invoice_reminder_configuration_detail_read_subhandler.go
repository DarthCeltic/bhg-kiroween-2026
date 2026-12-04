package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalInvoiceReminderConfigurationDetailReadRoute = "POST /api/v1/execution/paypal/invoice-reminder-configurations/detail/read"

type paypalInvoiceReminderConfigurationDetailReadRequest struct {
	ConfigurationID   string   `json:"configuration_id"`
	ConfirmExactRead  bool     `json:"confirm_exact_read"`
	AcknowledgeScopes []string `json:"acknowledge_documented_scopes"`
}

type paypalInvoiceReminderConfigurationDetailReadAPI struct {
	service *execution.PayPalInvoiceReminderConfigurationDetailReadService
}

// registerPayPalInvoiceReminderConfigurationDetailReadRoutes mounts an
// owner-gated local detail read against one fixed synthetic configuration.
func (h *Handler) registerPayPalInvoiceReminderConfigurationDetailReadRoutes(mux *http.ServeMux) {
	api := paypalInvoiceReminderConfigurationDetailReadAPI{service: execution.NewSyntheticPayPalInvoiceReminderConfigurationDetailReadService()}
	mux.HandleFunc(paypalInvoiceReminderConfigurationDetailReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalInvoiceReminderConfigurationDetailReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local reminder-configuration read")
		return
	}
	if api.service == nil {
		writePayPalInvoiceReminderConfigurationDetailUnknown(w)
		return
	}
	var request paypalInvoiceReminderConfigurationDetailReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ConfigurationID != execution.PayPalInvoiceReminderConfigurationDetailReadID || !request.ConfirmExactRead ||
		!sameStringSlice(request.AcknowledgeScopes, execution.PayPalInvoiceReminderConfigurationReadScopes()) {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic configuration ID and acknowledge both documented scopes")
		return
	}
	result, err := api.service.Read(r.Context(), execution.PayPalInvoiceReminderConfigurationDetailReadPermission{
		Operation:       execution.PayPalInvoiceReminderConfigurationDetailReadOperation,
		ConfigurationID: request.ConfigurationID, DocumentedScopes: append([]string(nil), request.AcknowledgeScopes...),
		ReadOnly: true, OwnerConfirmed: request.ConfirmExactRead,
	})
	if err != nil {
		if errors.Is(err, execution.ErrPayPalInvoiceReminderConfigurationDetailPermission) {
			writeError(w, http.StatusForbidden, "the exact reminder-configuration detail read boundary is unavailable")
			return
		}
		writePayPalInvoiceReminderConfigurationDetailUnknown(w)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalInvoiceReminderConfigurationDetailUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe invoice-reminder configuration detail is available; current state is UNKNOWN."})
}
