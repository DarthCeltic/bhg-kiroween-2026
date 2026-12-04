package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalInvoiceConditionalRulesReadRoute = "POST /api/v1/execution/paypal/invoices/conditional-rules/read"

type paypalInvoiceConditionalRulesReadRequest struct {
	InvoiceID            string   `json:"invoice_id"`
	ConfirmSyntheticRead bool     `json:"confirm_synthetic_read"`
	AcknowledgeScopes    []string `json:"acknowledge_documented_scopes"`
}

type paypalInvoiceConditionalRulesReadAPI struct {
	service *execution.PayPalInvoiceConditionalRulesReadService
}

// registerPayPalInvoiceConditionalRulesReadRoutes mounts the isolated,
// owner-gated synthetic preview. This path never resolves credentials or
// constructs a live PayPal client.
func (h *Handler) registerPayPalInvoiceConditionalRulesReadRoutes(mux *http.ServeMux) {
	api := paypalInvoiceConditionalRulesReadAPI{service: execution.NewSyntheticPayPalInvoiceConditionalRulesReadService()}
	mux.HandleFunc(paypalInvoiceConditionalRulesReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalInvoiceConditionalRulesReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to submit an explicitly confirmed local read request")
		return
	}
	if api.service == nil {
		writePayPalInvoiceConditionalRulesReadUnknown(w, "the local conditional-rules reader is unavailable")
		return
	}
	var request paypalInvoiceConditionalRulesReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !samePayPalInvoiceConditionalRulesStrings(request.AcknowledgeScopes, execution.PayPalInvoiceConditionalRulesReadScopes()) {
		writeError(w, http.StatusBadRequest, "confirm the synthetic invoice read and acknowledge the exact documented invoice-read scope")
		return
	}
	result, err := api.service.Read(r.Context(), execution.PayPalInvoiceConditionalRulesReadQuery{InvoiceID: request.InvoiceID}, execution.PayPalInvoiceConditionalRulesReadPermission{
		Operation:        execution.PayPalInvoiceConditionalRulesReadOperation,
		DocumentedScopes: append([]string(nil), request.AcknowledgeScopes...),
		ReadOnly:         true,
		OwnerConfirmed:   request.ConfirmSyntheticRead,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalInvoiceConditionalRulesPermission):
			writeError(w, http.StatusForbidden, "the exact invoice conditional-rules read boundary is unavailable")
		case errors.Is(err, execution.ErrPayPalInvoiceConditionalRulesQuery):
			writeError(w, http.StatusBadRequest, "invoice_id must match the documented INV2 invoice identifier format")
		case errors.Is(err, execution.ErrPayPalInvoiceConditionalRulesProvider), errors.Is(err, execution.ErrPayPalInvoiceConditionalRulesResult):
			writePayPalInvoiceConditionalRulesReadUnknown(w, "no safe conditional-rules result is available; current state is UNKNOWN")
		default:
			writePayPalInvoiceConditionalRulesReadUnknown(w, "no safe conditional-rules result is available; current state is UNKNOWN")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalInvoiceConditionalRulesReadUnknown(w http.ResponseWriter, message string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: message})
}

func samePayPalInvoiceConditionalRulesStrings(left, right []string) bool {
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
