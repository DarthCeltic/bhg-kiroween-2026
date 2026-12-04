package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalInvoiceTemplateReadRoute = "POST /api/v1/execution/paypal/invoice-templates/list"

type paypalInvoiceTemplateReadRequest struct {
	Page                int  `json:"page,omitempty"`
	ConfirmReadOnlyList bool `json:"confirm_read_only_list"`
}

type paypalInvoiceTemplateReadAPI struct {
	service *execution.PayPalInvoiceTemplateReadService
}

// registerPayPalInvoiceTemplateReadRoutes mounts an owner-verified, synthetic-
// only sub-handler. It never reads PayPal credentials or builds a network client.
func (h *Handler) registerPayPalInvoiceTemplateReadRoutes(mux *http.ServeMux) {
	api := paypalInvoiceTemplateReadAPI{service: execution.NewSyntheticPayPalInvoiceTemplateReadService()}
	mux.HandleFunc(paypalInvoiceTemplateReadRoute, h.requireSensitiveAuthorizationFor(api.list))
}

func (api paypalInvoiceTemplateReadAPI) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic invoice-template list is unavailable")
		return
	}
	var request paypalInvoiceTemplateReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyList {
		writeError(w, http.StatusBadRequest, "confirm the read-only synthetic invoice-template list before continuing")
		return
	}
	permission := execution.PayPalInvoiceTemplateReadPermission{
		Operation:       execution.PayPalInvoiceTemplateReadOperation,
		ExactOAuthScope: execution.PayPalInvoiceTemplateReadScope,
		ReadOnly:        true,
		OwnerConfirmed:  request.ConfirmReadOnlyList,
	}
	result, err := api.service.List(r.Context(), execution.PayPalInvoiceTemplateReadQuery{Page: request.Page}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalInvoiceTemplateReadPermission):
			writeError(w, http.StatusForbidden, "the exact read-only invoice-template permission is unavailable")
		case errors.Is(err, execution.ErrPayPalInvoiceTemplateReadQuery):
			writeError(w, http.StatusBadRequest, "provide a page from 1 through 5")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic invoice-template provider did not return a safe list")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
