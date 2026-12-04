package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const (
	paypalCatalogProductsListRoute = "POST /api/v1/execution/paypal/catalog/products/list"
	paypalCatalogProductsShowRoute = "POST /api/v1/execution/paypal/catalog/products/show"
)

type paypalCatalogProductsListRequest struct {
	Page                int  `json:"page,omitempty"`
	ConfirmReadOnlyList bool `json:"confirm_read_only_list"`
}

type paypalCatalogProductsShowRequest struct {
	ProductID           string `json:"product_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalCatalogProductsReadAPI struct {
	service *execution.PayPalCatalogProductsReadService
}

// registerPayPalCatalogProductsReadRoutes mounts owner-verified synthetic
// handlers only. They never read credentials or create a network client.
func (h *Handler) registerPayPalCatalogProductsReadRoutes(mux *http.ServeMux) {
	api := paypalCatalogProductsReadAPI{service: execution.NewSyntheticPayPalCatalogProductsReadService()}
	mux.HandleFunc(paypalCatalogProductsListRoute, h.requireSensitiveAuthorizationFor(api.list))
	mux.HandleFunc(paypalCatalogProductsShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalCatalogProductsReadAPI) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic Catalog Products list is unavailable")
		return
	}
	var request paypalCatalogProductsListRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyList {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only product list before continuing")
		return
	}
	permission := execution.PayPalCatalogProductsReadPermission{
		Operation: execution.PayPalCatalogProductsListOperation, ExactOAuthScope: execution.PayPalCatalogProductsReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyList,
	}
	result, err := api.service.List(r.Context(), execution.PayPalCatalogProductsListQuery{Page: request.Page}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalCatalogProductsPermission):
			writeError(w, http.StatusForbidden, "the exact read-only product-list operation is unavailable")
		case errors.Is(err, execution.ErrPayPalCatalogProductsQuery):
			writeError(w, http.StatusBadRequest, "choose a product-list page from 1 through 5")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic product provider did not return a safe list")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (api paypalCatalogProductsReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic Catalog Products detail is unavailable")
		return
	}
	var request paypalCatalogProductsShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only product detail before continuing")
		return
	}
	permission := execution.PayPalCatalogProductsReadPermission{
		Operation: execution.PayPalCatalogProductsShowOperation, ExactOAuthScope: execution.PayPalCatalogProductsReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalCatalogProductShowQuery{ProductID: request.ProductID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalCatalogProductsPermission):
			writeError(w, http.StatusForbidden, "the exact read-only product-detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalCatalogProductsQuery):
			writeError(w, http.StatusBadRequest, "select a product ID from the synthetic fixture list")
		case errors.Is(err, execution.ErrPayPalCatalogProductsNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic product fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic product provider did not return safe detail")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
