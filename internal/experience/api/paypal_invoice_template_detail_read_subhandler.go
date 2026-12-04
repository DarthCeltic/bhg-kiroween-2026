package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalInvoiceTemplateDetailReadRoute = "POST /api/v1/execution/paypal/invoice-templates/detail/read"

type paypalInvoiceTemplateDetailReadRequest struct {
	TemplateID       string `json:"template_id"`
	ConfirmExactRead bool   `json:"confirm_exact_read"`
	AcknowledgeScope bool   `json:"acknowledge_exact_scope"`
}

type paypalInvoiceTemplateDetailReadAPI struct {
	service *execution.PayPalInvoiceTemplateDetailReadService
}

// registerPayPalInvoiceTemplateDetailReadRoutes mounts a sensitive-owner-gated
// local detail projection backed only by deterministic synthetic data.
func (h *Handler) registerPayPalInvoiceTemplateDetailReadRoutes(mux *http.ServeMux) {
	api := paypalInvoiceTemplateDetailReadAPI{service: execution.NewSyntheticPayPalInvoiceTemplateDetailReadService()}
	mux.HandleFunc(paypalInvoiceTemplateDetailReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalInvoiceTemplateDetailReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local template read")
		return
	}
	if api.service == nil {
		writePayPalInvoiceTemplateDetailUnknown(w)
		return
	}
	var request paypalInvoiceTemplateDetailReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.TemplateID != execution.PayPalInvoiceTemplateDetailReadTemplateID || !request.ConfirmExactRead || !request.AcknowledgeScope {
		writeError(w, http.StatusBadRequest, "confirm the exact fixed synthetic template ID and acknowledge the documented read scope")
		return
	}
	result, err := api.service.Read(r.Context(), execution.PayPalInvoiceTemplateDetailReadPermission{
		Operation: execution.PayPalInvoiceTemplateDetailReadOperation, TemplateID: request.TemplateID,
		ExactOAuthScope: execution.PayPalInvoiceTemplateDetailReadScope, ReadOnly: true, OwnerConfirmed: request.ConfirmExactRead,
	})
	if err != nil {
		if errors.Is(err, execution.ErrPayPalInvoiceTemplateDetailPermission) {
			writeError(w, http.StatusForbidden, "the exact invoice-template detail read boundary is unavailable")
			return
		}
		writePayPalInvoiceTemplateDetailUnknown(w)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalInvoiceTemplateDetailUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe invoice-template detail is available; current state is UNKNOWN."})
}
