package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const (
	paypalBillingPlanListRoute = "POST /api/v1/execution/paypal/billing-plans/list"
	paypalBillingPlanShowRoute = "POST /api/v1/execution/paypal/billing-plans/show"
)

type paypalBillingPlanListRequest struct {
	Page                int  `json:"page,omitempty"`
	ConfirmReadOnlyList bool `json:"confirm_read_only_list"`
}

type paypalBillingPlanShowRequest struct {
	PlanID              string `json:"plan_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalBillingPlanReadAPI struct {
	service *execution.PayPalBillingPlanReadService
}

// registerPayPalBillingPlanReadRoutes mounts owner-verified synthetic
// handlers only. They never read credentials or create a network client.
func (h *Handler) registerPayPalBillingPlanReadRoutes(mux *http.ServeMux) {
	api := paypalBillingPlanReadAPI{service: execution.NewSyntheticPayPalBillingPlanReadService()}
	mux.HandleFunc(paypalBillingPlanListRoute, h.requireSensitiveAuthorizationFor(api.list))
	mux.HandleFunc(paypalBillingPlanShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalBillingPlanReadAPI) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic billing plan list is unavailable")
		return
	}
	var request paypalBillingPlanListRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyList {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only billing plan list before continuing")
		return
	}
	permission := execution.PayPalBillingPlanReadPermission{
		Operation: execution.PayPalBillingPlanListOperation, ExactOAuthScope: execution.PayPalBillingPlanReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyList,
	}
	result, err := api.service.List(r.Context(), execution.PayPalBillingPlanListQuery{Page: request.Page}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalBillingPlanPermission):
			writeError(w, http.StatusForbidden, "the exact read-only billing plan list operation is unavailable")
		case errors.Is(err, execution.ErrPayPalBillingPlanQuery):
			writeError(w, http.StatusBadRequest, "choose a billing plan list page from 1 through 5")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic billing plan provider did not return a safe list")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (api paypalBillingPlanReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic billing plan detail is unavailable")
		return
	}
	var request paypalBillingPlanShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only billing plan detail before continuing")
		return
	}
	permission := execution.PayPalBillingPlanReadPermission{
		Operation: execution.PayPalBillingPlanShowOperation, ExactOAuthScope: execution.PayPalBillingPlanReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalBillingPlanShowQuery{PlanID: request.PlanID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalBillingPlanPermission):
			writeError(w, http.StatusForbidden, "the exact read-only billing plan detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalBillingPlanQuery):
			writeError(w, http.StatusBadRequest, "select a billing plan ID from the synthetic fixture list")
		case errors.Is(err, execution.ErrPayPalBillingPlanNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic billing plan fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic billing plan provider did not return safe detail")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
