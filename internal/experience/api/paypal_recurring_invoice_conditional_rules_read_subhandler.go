package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalRecurringInvoiceConditionalRulesReadRoute = "POST /api/v1/execution/paypal/recurring-invoices/conditional-rules/read"

type paypalRecurringInvoiceConditionalRulesReadRequest struct {
	ConfirmSyntheticRead bool     `json:"confirm_synthetic_read"`
	AcknowledgeScopes    []string `json:"acknowledge_documented_scopes"`
}

type paypalRecurringInvoiceConditionalRulesReadAPI struct {
	service *execution.PayPalRecurringInvoiceConditionalRulesReadService
}

// registerPayPalRecurringInvoiceConditionalRulesReadRoutes mounts the isolated,
// owner-gated read against a fixed synthetic series ID. It never resolves
// credentials or constructs a live provider client.
func (h *Handler) registerPayPalRecurringInvoiceConditionalRulesReadRoutes(mux *http.ServeMux) {
	api := paypalRecurringInvoiceConditionalRulesReadAPI{service: execution.NewSyntheticPayPalRecurringInvoiceConditionalRulesReadService()}
	mux.HandleFunc(paypalRecurringInvoiceConditionalRulesReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalRecurringInvoiceConditionalRulesReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to submit an explicitly confirmed local read request")
		return
	}
	if api.service == nil {
		writePayPalRecurringInvoiceConditionalRulesReadUnknown(w, "the local recurring conditional-rules reader is unavailable")
		return
	}
	var request paypalRecurringInvoiceConditionalRulesReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !samePayPalRecurringInvoiceConditionalRulesReadStrings(request.AcknowledgeScopes, execution.PayPalRecurringInvoiceConditionalRulesReadScopes()) {
		writeError(w, http.StatusBadRequest, "confirm the fixed synthetic read and acknowledge all three documented scopes, including the legacy invoicing scope")
		return
	}
	result, err := api.service.Read(r.Context(), execution.PayPalRecurringInvoiceConditionalRulesReadPermission{
		Operation:        execution.PayPalRecurringInvoiceConditionalRulesReadOperation,
		DocumentedScopes: append([]string(nil), request.AcknowledgeScopes...),
		ReadOnly:         true,
		OwnerConfirmed:   request.ConfirmSyntheticRead,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceConditionalRulesPermission):
			writeError(w, http.StatusForbidden, "the exact recurring conditional-rules read boundary is unavailable")
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceConditionalRulesProvider), errors.Is(err, execution.ErrPayPalRecurringInvoiceConditionalRulesResult):
			writePayPalRecurringInvoiceConditionalRulesReadUnknown(w, "no safe recurring conditional-rules result is available; current state is UNKNOWN")
		default:
			writePayPalRecurringInvoiceConditionalRulesReadUnknown(w, "no safe recurring conditional-rules result is available; current state is UNKNOWN")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalRecurringInvoiceConditionalRulesReadUnknown(w http.ResponseWriter, message string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: message})
}

func samePayPalRecurringInvoiceConditionalRulesReadStrings(left, right []string) bool {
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
