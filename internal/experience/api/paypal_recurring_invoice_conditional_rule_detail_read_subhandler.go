package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalRecurringInvoiceConditionalRuleDetailReadRoute = "POST /api/v1/execution/paypal/recurring-invoices/conditional-rules/detail/read"

type paypalRecurringInvoiceConditionalRuleDetailReadRequest struct {
	ConfirmSyntheticRead bool     `json:"confirm_synthetic_read"`
	ConditionalRuleID    string   `json:"conditional_rule_id"`
	AcknowledgeScopes    []string `json:"acknowledge_documented_scopes"`
}

type paypalRecurringInvoiceConditionalRuleDetailReadAPI struct {
	service *execution.PayPalRecurringInvoiceConditionalRuleDetailReadService
}

// registerPayPalRecurringInvoiceConditionalRuleDetailReadRoutes mounts the
// exact-ID, owner-gated detail read against deterministic synthetic data only.
func (h *Handler) registerPayPalRecurringInvoiceConditionalRuleDetailReadRoutes(mux *http.ServeMux) {
	api := paypalRecurringInvoiceConditionalRuleDetailReadAPI{service: execution.NewSyntheticPayPalRecurringInvoiceConditionalRuleDetailReadService()}
	mux.HandleFunc(paypalRecurringInvoiceConditionalRuleDetailReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalRecurringInvoiceConditionalRuleDetailReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local read")
		return
	}
	if api.service == nil {
		writePayPalRecurringInvoiceConditionalRuleDetailUnknown(w)
		return
	}
	var request paypalRecurringInvoiceConditionalRuleDetailReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || request.ConditionalRuleID != execution.PayPalRecurringInvoiceConditionalRuleDetailReadRuleID ||
		!samePayPalRecurringInvoiceConditionalRulesReadStrings(request.AcknowledgeScopes, execution.PayPalRecurringInvoiceConditionalRulesReadScopes()) {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic conditional-rule ID and acknowledge all three documented scopes")
		return
	}
	result, err := api.service.Read(r.Context(), execution.PayPalRecurringInvoiceConditionalRuleDetailReadPermission{
		Operation:         execution.PayPalRecurringInvoiceConditionalRuleDetailReadOperation,
		ConditionalRuleID: request.ConditionalRuleID,
		DocumentedScopes:  append([]string(nil), request.AcknowledgeScopes...), ReadOnly: true, OwnerConfirmed: request.ConfirmSyntheticRead,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalRecurringInvoiceConditionalRuleDetailPermission):
			writeError(w, http.StatusForbidden, "the exact recurring conditional-rule detail read boundary is unavailable")
		default:
			writePayPalRecurringInvoiceConditionalRuleDetailUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalRecurringInvoiceConditionalRuleDetailUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe detail result is available; current state is UNKNOWN."})
}
