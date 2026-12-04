package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalPayoutItemsListRoute = "POST /api/v1/execution/paypal/payouts/items/list"

type paypalPayoutItemsListRequest struct {
	BatchID                string `json:"batch_id"`
	ConfirmReadOnlyList    bool   `json:"confirm_read_only_list"`
	AcknowledgePayoutScope bool   `json:"acknowledge_payout_scope"`
}

type paypalPayoutItemsListReadAPI struct {
	service *execution.PayPalPayoutItemsListReadService
}

// registerPayPalPayoutItemsListReadRoutes mounts the exact-batch, synthetic
// item list behind the owner-sensitive authorization boundary.
func (h *Handler) registerPayPalPayoutItemsListReadRoutes(mux *http.ServeMux) {
	api := paypalPayoutItemsListReadAPI{service: execution.NewSyntheticPayPalPayoutItemsListReadService()}
	mux.HandleFunc(paypalPayoutItemsListRoute, h.requireSensitiveAuthorizationFor(api.list))
}

func (api paypalPayoutItemsListReadAPI) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local payout-item list")
		return
	}
	if api.service == nil {
		writePayPalPayoutItemsListUnknown(w)
		return
	}
	var request paypalPayoutItemsListRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.BatchID != execution.PayPalPayoutItemsListBatchID || !request.ConfirmReadOnlyList || !request.AcknowledgePayoutScope {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic payout batch and acknowledge the payout scope")
		return
	}
	result, err := api.service.List(r.Context(), execution.PayPalPayoutItemsListQuery{BatchID: request.BatchID}, execution.PayPalPayoutItemsListPermission{
		Operation: execution.PayPalPayoutItemsListOperation, ExactOAuthScope: execution.PayPalPayoutsReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyList,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalPayoutItemsListPermission):
			writeError(w, http.StatusForbidden, "the exact read-only payout-items list operation is unavailable")
		case errors.Is(err, execution.ErrPayPalPayoutItemsListQuery):
			writeError(w, http.StatusBadRequest, "select the fixed synthetic payout batch ID")
		default:
			writePayPalPayoutItemsListUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalPayoutItemsListUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe payout-item list is available; current state is UNKNOWN."})
}
