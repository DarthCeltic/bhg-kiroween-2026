package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalPayoutItemShowRoute = "POST /api/v1/execution/paypal/payouts/item/show"

type paypalPayoutItemShowRequest struct {
	PayoutItemID           string `json:"payout_item_id"`
	ConfirmReadOnlyShow    bool   `json:"confirm_read_only_show"`
	AcknowledgePayoutScope bool   `json:"acknowledge_payout_scope"`
}

type paypalPayoutItemReadAPI struct {
	service *execution.PayPalPayoutItemReadService
}

// registerPayPalPayoutItemReadRoutes mounts the synthetic exact-item reader
// behind the product's sensitive owner authorization boundary.
func (h *Handler) registerPayPalPayoutItemReadRoutes(mux *http.ServeMux) {
	api := paypalPayoutItemReadAPI{service: execution.NewSyntheticPayPalPayoutItemReadService()}
	mux.HandleFunc(paypalPayoutItemShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalPayoutItemReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local payout-item read")
		return
	}
	if api.service == nil {
		writePayPalPayoutItemUnknown(w)
		return
	}
	var request paypalPayoutItemShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.PayoutItemID != execution.PayPalPayoutItemReadID || !request.ConfirmReadOnlyShow || !request.AcknowledgePayoutScope {
		writeError(w, http.StatusBadRequest, "confirm the exact synthetic payout item and acknowledge the payout scope")
		return
	}
	result, err := api.service.Show(r.Context(), execution.PayPalPayoutItemReadQuery{PayoutItemID: request.PayoutItemID}, execution.PayPalPayoutItemReadPermission{
		Operation: execution.PayPalPayoutItemShowOperation, ExactOAuthScope: execution.PayPalPayoutsReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalPayoutItemPermission):
			writeError(w, http.StatusForbidden, "the exact read-only payout-item operation is unavailable")
		case errors.Is(err, execution.ErrPayPalPayoutItemQuery):
			writeError(w, http.StatusBadRequest, "select the fixed synthetic payout-item ID")
		case errors.Is(err, execution.ErrPayPalPayoutItemNotFound):
			writePayPalPayoutItemUnknown(w)
		default:
			writePayPalPayoutItemUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalPayoutItemUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe payout-item detail is available; current state is UNKNOWN."})
}
