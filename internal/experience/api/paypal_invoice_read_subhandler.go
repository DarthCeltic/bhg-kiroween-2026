package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const (
	paypalInvoiceListReadRoute   = "POST /api/v1/execution/paypal/invoices/list"
	paypalInvoiceSearchReadRoute = "POST /api/v1/execution/paypal/invoices/search"
	paypalInvoiceShowReadRoute   = "POST /api/v1/execution/paypal/invoices/show"
)

type paypalInvoiceListReadRequest struct {
	Page                int  `json:"page,omitempty"`
	ConfirmReadOnlyList bool `json:"confirm_read_only_list"`
}

type paypalInvoiceSearchReadRequest struct {
	Page                  int    `json:"page,omitempty"`
	Status                string `json:"status,omitempty"`
	InvoiceNumber         string `json:"invoice_number,omitempty"`
	ConfirmReadOnlySearch bool   `json:"confirm_read_only_search"`
}

type paypalInvoiceShowReadRequest struct {
	InvoiceID           string `json:"invoice_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalInvoiceReadAPI struct {
	service *execution.PayPalInvoiceReadService
}

// registerPayPalInvoiceReadRoutes mounts a protected synthetic-only read
// surface. It never opens credentials or constructs a network client.
func (h *Handler) registerPayPalInvoiceReadRoutes(mux *http.ServeMux) {
	api := paypalInvoiceReadAPI{service: execution.NewSyntheticPayPalInvoiceReadService()}
	mux.HandleFunc(paypalInvoiceListReadRoute, h.requireSensitiveAuthorizationFor(api.list))
	mux.HandleFunc(paypalInvoiceSearchReadRoute, h.requireSensitiveAuthorizationFor(api.search))
	mux.HandleFunc(paypalInvoiceShowReadRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalInvoiceReadAPI) list(w http.ResponseWriter, r *http.Request) {
	setPayPalInvoiceReadHeaders(w)
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic invoice list is unavailable")
		return
	}
	var request paypalInvoiceListReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyList {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic read-only invoice list before continuing")
		return
	}
	result, err := api.service.List(r.Context(), execution.PayPalInvoiceListReadQuery{Page: request.Page}, paypalInvoiceReadPermission(execution.PayPalInvoiceListReadOperation, request.ConfirmReadOnlyList))
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalInvoiceReadPermission):
			writeError(w, http.StatusForbidden, "the exact invoice list-read permission is unavailable")
		case errors.Is(err, execution.ErrPayPalInvoiceReadQuery):
			writeError(w, http.StatusBadRequest, "choose an invoice list page from 1 through 3")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic invoice provider did not return a safe list")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (api paypalInvoiceReadAPI) search(w http.ResponseWriter, r *http.Request) {
	setPayPalInvoiceReadHeaders(w)
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic invoice search is unavailable")
		return
	}
	var request paypalInvoiceSearchReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlySearch {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic read-only invoice search before continuing")
		return
	}
	result, err := api.service.Search(r.Context(), execution.PayPalInvoiceSearchReadQuery{
		Page: request.Page, Status: request.Status, InvoiceNumber: request.InvoiceNumber,
	}, paypalInvoiceReadPermission(execution.PayPalInvoiceSearchReadOperation, request.ConfirmReadOnlySearch))
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalInvoiceReadPermission):
			writeError(w, http.StatusForbidden, "the exact invoice search-read permission is unavailable")
		case errors.Is(err, execution.ErrPayPalInvoiceReadQuery):
			writeError(w, http.StatusBadRequest, "choose an allowed synthetic invoice status or invoice number and a page from 1 through 3")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic invoice provider did not return a safe search result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (api paypalInvoiceReadAPI) show(w http.ResponseWriter, r *http.Request) {
	setPayPalInvoiceReadHeaders(w)
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic invoice detail is unavailable")
		return
	}
	var request paypalInvoiceShowReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic read-only invoice detail before continuing")
		return
	}
	result, err := api.service.Show(r.Context(), execution.PayPalInvoiceShowReadQuery{InvoiceID: request.InvoiceID}, paypalInvoiceReadPermission(execution.PayPalInvoiceShowReadOperation, request.ConfirmReadOnlyShow))
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalInvoiceReadPermission):
			writeError(w, http.StatusForbidden, "the exact invoice detail-read permission is unavailable")
		case errors.Is(err, execution.ErrPayPalInvoiceReadQuery):
			writeError(w, http.StatusBadRequest, "select an invoice ID from the synthetic list")
		case errors.Is(err, execution.ErrPayPalInvoiceReadNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic invoice fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic invoice provider did not return safe detail")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func setPayPalInvoiceReadHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func paypalInvoiceReadPermission(operation string, confirmed bool) execution.PayPalInvoiceReadPermission {
	return execution.PayPalInvoiceReadPermission{
		Operation: operation, ExactOAuthScope: execution.PayPalInvoiceReadScope,
		ReadOnly: true, OwnerConfirmed: confirmed,
	}
}
