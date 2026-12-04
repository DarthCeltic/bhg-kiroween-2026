package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const (
	paypalSubscriptionListRoute = "POST /api/v1/execution/paypal/subscriptions/list"
	paypalSubscriptionShowRoute = "POST /api/v1/execution/paypal/subscriptions/show"
)

type paypalSubscriptionListRequest struct {
	Page                int  `json:"page,omitempty"`
	ConfirmReadOnlyList bool `json:"confirm_read_only_list"`
}

type paypalSubscriptionShowRequest struct {
	SubscriptionID      string `json:"subscription_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalSubscriptionReadAPI struct {
	service *execution.PayPalSubscriptionReadService
}

// registerPayPalSubscriptionReadRoutes mounts owner-verified synthetic
// handlers only. They never read credentials or create a network client.
func (h *Handler) registerPayPalSubscriptionReadRoutes(mux *http.ServeMux) {
	api := paypalSubscriptionReadAPI{service: execution.NewSyntheticPayPalSubscriptionReadService()}
	mux.HandleFunc(paypalSubscriptionListRoute, h.requireSensitiveAuthorizationFor(api.list))
	mux.HandleFunc(paypalSubscriptionShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalSubscriptionReadAPI) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic subscription list is unavailable")
		return
	}
	var request paypalSubscriptionListRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyList {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only subscription list before continuing")
		return
	}
	permission := execution.PayPalSubscriptionReadPermission{
		Operation: execution.PayPalSubscriptionListOperation, ExactOAuthScope: execution.PayPalSubscriptionReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyList,
	}
	result, err := api.service.List(r.Context(), execution.PayPalSubscriptionListQuery{Page: request.Page}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalSubscriptionPermission):
			writeError(w, http.StatusForbidden, "the exact read-only subscription-list operation is unavailable")
		case errors.Is(err, execution.ErrPayPalSubscriptionQuery):
			writeError(w, http.StatusBadRequest, "choose a subscription-list page from 1 through 5")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic subscription provider did not return a safe list")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (api paypalSubscriptionReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic subscription detail is unavailable")
		return
	}
	var request paypalSubscriptionShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only subscription detail before continuing")
		return
	}
	permission := execution.PayPalSubscriptionReadPermission{
		Operation: execution.PayPalSubscriptionShowOperation, ExactOAuthScope: execution.PayPalSubscriptionReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalSubscriptionShowQuery{SubscriptionID: request.SubscriptionID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalSubscriptionPermission):
			writeError(w, http.StatusForbidden, "the exact read-only subscription-detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalSubscriptionQuery):
			writeError(w, http.StatusBadRequest, "select a subscription ID from the synthetic fixture list")
		case errors.Is(err, execution.ErrPayPalSubscriptionNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic subscription fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic subscription provider did not return safe detail")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
