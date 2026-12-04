package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalInvoiceConditionalRuleDetailReadRoute = "POST /api/v1/execution/paypal/invoices/conditional-rules/detail/read"

type paypalInvoiceConditionalRuleDetailReadRequest struct {
	InvoiceID            string   `json:"invoice_id"`
	ConditionalRuleID    string   `json:"conditional_rule_id"`
	ConfirmSyntheticRead bool     `json:"confirm_synthetic_read"`
	AcknowledgeScopes    []string `json:"acknowledge_documented_scopes"`
}

type paypalInvoiceConditionalRuleDetailReadAPI struct {
	service *execution.PayPalInvoiceConditionalRuleDetailReadService
}

// registerPayPalInvoiceConditionalRuleDetailReadRoutes mounts the exact-pair,
// owner-gated synthetic detail read. It never constructs a live provider.
func (h *Handler) registerPayPalInvoiceConditionalRuleDetailReadRoutes(mux *http.ServeMux) {
	api := paypalInvoiceConditionalRuleDetailReadAPI{service: execution.NewSyntheticPayPalInvoiceConditionalRuleDetailReadService()}
	mux.HandleFunc(paypalInvoiceConditionalRuleDetailReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalInvoiceConditionalRuleDetailReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local read")
		return
	}
	if api.service == nil {
		writePayPalInvoiceConditionalRuleDetailUnknown(w)
		return
	}
	var request paypalInvoiceConditionalRuleDetailReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.InvoiceID != execution.PayPalInvoiceConditionalRuleDetailReadInvoiceID ||
		request.ConditionalRuleID != execution.PayPalInvoiceConditionalRuleDetailReadRuleID ||
		!request.ConfirmSyntheticRead ||
		!samePayPalInvoiceConditionalRuleDetailScopes(request.AcknowledgeScopes, execution.PayPalInvoiceConditionalRuleDetailReadScopes()) {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic invoice/rule IDs and acknowledge the documented invoice-read scope")
		return
	}
	result, err := api.service.Read(r.Context(), execution.PayPalInvoiceConditionalRuleDetailReadPermission{
		Operation: execution.PayPalInvoiceConditionalRuleDetailReadOperation, InvoiceID: request.InvoiceID,
		ConditionalRuleID: request.ConditionalRuleID, DocumentedScopes: append([]string(nil), request.AcknowledgeScopes...),
		ReadOnly: true, OwnerConfirmed: request.ConfirmSyntheticRead,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalInvoiceConditionalRuleDetailPermission):
			writeError(w, http.StatusForbidden, "the exact invoice conditional-rule detail boundary is unavailable")
		default:
			writePayPalInvoiceConditionalRuleDetailUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalInvoiceConditionalRuleDetailUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe detail result is available; current state is UNKNOWN."})
}

func samePayPalInvoiceConditionalRuleDetailScopes(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range want {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}
