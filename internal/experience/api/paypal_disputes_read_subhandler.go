package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const (
	paypalDisputesListRoute = "POST /api/v1/execution/paypal/disputes/list"
	paypalDisputesShowRoute = "POST /api/v1/execution/paypal/disputes/show"
)

type paypalDisputesListRequest struct {
	Page                int  `json:"page,omitempty"`
	ConfirmReadOnlyList bool `json:"confirm_read_only_list"`
}

type paypalDisputesShowRequest struct {
	DisputeID           string `json:"dispute_id"`
	ConfirmReadOnlyShow bool   `json:"confirm_read_only_show"`
}

type paypalDisputesReadAPI struct {
	service *execution.PayPalDisputesReadService
}

// registerPayPalDisputesReadRoutes mounts owner-verified synthetic handlers.
// They never read credentials or create a network client.
func (h *Handler) registerPayPalDisputesReadRoutes(mux *http.ServeMux) {
	api := paypalDisputesReadAPI{service: execution.NewSyntheticPayPalDisputesReadService()}
	mux.HandleFunc(paypalDisputesListRoute, h.requireSensitiveAuthorizationFor(api.list))
	mux.HandleFunc(paypalDisputesShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalDisputesReadAPI) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic Disputes list is unavailable")
		return
	}
	var request paypalDisputesListRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyList {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only dispute list before continuing")
		return
	}
	permission := execution.PayPalDisputesReadPermission{
		Operation: execution.PayPalDisputesListOperation, ExactOAuthScope: execution.PayPalDisputesReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyList,
	}
	result, err := api.service.List(r.Context(), execution.PayPalDisputesListQuery{Page: request.Page}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalDisputesPermission):
			writeError(w, http.StatusForbidden, "the exact read-only dispute-list operation is unavailable")
		case errors.Is(err, execution.ErrPayPalDisputesQuery):
			writeError(w, http.StatusBadRequest, "choose a dispute-list page from 1 through 5")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic dispute provider did not return a safe list")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (api paypalDisputesReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic Disputes detail is unavailable")
		return
	}
	var request paypalDisputesShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only dispute detail before continuing")
		return
	}
	permission := execution.PayPalDisputesReadPermission{
		Operation: execution.PayPalDisputesShowOperation, ExactOAuthScope: execution.PayPalDisputesReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalDisputeShowQuery{DisputeID: request.DisputeID}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalDisputesPermission):
			writeError(w, http.StatusForbidden, "the exact read-only dispute-detail operation is unavailable")
		case errors.Is(err, execution.ErrPayPalDisputesQuery):
			writeError(w, http.StatusBadRequest, "select a dispute ID from the synthetic fixture list")
		case errors.Is(err, execution.ErrPayPalDisputesNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic dispute fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic dispute provider did not return safe detail")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
