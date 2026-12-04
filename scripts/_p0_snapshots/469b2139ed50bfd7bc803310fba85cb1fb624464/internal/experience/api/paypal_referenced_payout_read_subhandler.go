package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalReferencedPayoutItemShowPath = "/api/v1/execution/paypal/referenced-payouts/item/show"
const paypalReferencedPayoutItemShowRoute = "POST " + paypalReferencedPayoutItemShowPath

type paypalReferencedPayoutShowRequest struct {
	PayoutItemID     string `json:"payout_item_id"`
	ConfirmExactRead bool   `json:"confirm_exact_read"`
	AcknowledgeScope bool   `json:"acknowledge_read_scope"`
}

type paypalReferencedPayoutReadAPI struct {
	service *execution.PayPalReferencedPayoutReadService
}

// registerPayPalReferencedPayoutReadRoutes mounts a fixed synthetic read
// behind the server-side sensitive-owner authorization boundary.
func (h *Handler) registerPayPalReferencedPayoutReadRoutes(mux *http.ServeMux) {
	api := paypalReferencedPayoutReadAPI{service: execution.NewSyntheticPayPalReferencedPayoutReadService()}
	mux.HandleFunc(paypalReferencedPayoutItemShowRoute, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !h.requireSensitiveAuthorization(w, r) {
			return
		}
		api.show(w, r)
	})
}

func (api paypalReferencedPayoutReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact synthetic referenced-payout read")
		return
	}
	if api.service == nil {
		writePayPalReferencedPayoutUnknown(w)
		return
	}
	var request paypalReferencedPayoutShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.PayoutItemID != execution.PayPalReferencedPayoutItemID || !request.ConfirmExactRead || !request.AcknowledgeScope {
		writeError(w, http.StatusBadRequest, "confirm the fixed synthetic referenced-payout item and acknowledge its read scope")
		return
	}
	result, err := api.service.Show(r.Context(), execution.PayPalReferencedPayoutReadQuery{PayoutItemID: request.PayoutItemID}, execution.PayPalReferencedPayoutReadPermission{
		Operation: execution.PayPalReferencedPayoutItemShowOperation, ExactOAuthScope: execution.PayPalReferencedPayoutItemReadScope,
		ReadOnly: true,
		// This value is set only after the server-side owner authorization above;
		// the request booleans express per-read intent, not identity.
		OwnerConfirmed: true,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalReferencedPayoutPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic referenced-payout read is unavailable")
		case errors.Is(err, execution.ErrPayPalReferencedPayoutQuery):
			writeError(w, http.StatusBadRequest, "select the fixed synthetic referenced-payout item ID")
		default:
			writePayPalReferencedPayoutUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalReferencedPayoutUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe referenced-payout detail is available; current state is UNKNOWN."})
}
