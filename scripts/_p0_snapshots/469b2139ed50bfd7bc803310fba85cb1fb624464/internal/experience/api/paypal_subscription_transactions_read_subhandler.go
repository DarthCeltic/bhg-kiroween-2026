package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalSubscriptionTransactionsListRoute = "POST /api/v1/execution/paypal/subscriptions/transactions/list"

type paypalSubscriptionTransactionsListRequest struct {
	SubscriptionID        string `json:"subscription_id"`
	StartTime             string `json:"start_time"`
	EndTime               string `json:"end_time"`
	ConfirmReadOnlyList   bool   `json:"confirm_read_only_list"`
	AcknowledgeBroadScope bool   `json:"acknowledge_broad_scope"`
}

type paypalSubscriptionTransactionsReadAPI struct {
	service *execution.PayPalSubscriptionTransactionsReadService
}

// registerPayPalSubscriptionTransactionsReadRoutes mounts a fixed synthetic,
// owner-verified read route with no provider credentials or transport.
func (h *Handler) registerPayPalSubscriptionTransactionsReadRoutes(mux *http.ServeMux) {
	api := paypalSubscriptionTransactionsReadAPI{service: execution.NewSyntheticPayPalSubscriptionTransactionsReadService()}
	ownerVerified := h.requireSensitiveAuthorizationFor(api.list)
	mux.HandleFunc(paypalSubscriptionTransactionsListRoute, func(w http.ResponseWriter, r *http.Request) {
		setPayPalSubscriptionTransactionsReadHeaders(w)
		ownerVerified(w, r)
	})
}

func (api paypalSubscriptionTransactionsReadAPI) list(w http.ResponseWriter, r *http.Request) {
	setPayPalSubscriptionTransactionsReadHeaders(w)
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm the exact local subscription transaction-history read")
		return
	}
	if api.service == nil {
		writePayPalSubscriptionTransactionsReadUnknown(w)
		return
	}
	var request paypalSubscriptionTransactionsListRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.SubscriptionID != execution.PayPalSubscriptionTransactionsReadID ||
		request.StartTime != execution.PayPalSubscriptionTransactionsReadStart ||
		request.EndTime != execution.PayPalSubscriptionTransactionsReadEnd {
		writeError(w, http.StatusBadRequest, "select the fixed synthetic subscription and October 2026 time window")
		return
	}
	if !request.ConfirmReadOnlyList || !request.AcknowledgeBroadScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic history read and acknowledge the subscription-management scope")
		return
	}
	result, err := api.service.List(r.Context(), execution.PayPalSubscriptionTransactionsReadQuery{
		SubscriptionID: request.SubscriptionID,
		StartTime:      request.StartTime,
		EndTime:        request.EndTime,
	}, execution.PayPalSubscriptionTransactionsReadPermission{
		Operation:       execution.PayPalSubscriptionTransactionsReadOperation,
		ExactOAuthScope: execution.PayPalSubscriptionTransactionsReadScope,
		ReadOnly:        true, OwnerConfirmed: request.ConfirmReadOnlyList, ScopeAcknowledged: request.AcknowledgeBroadScope,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalSubscriptionTransactionsReadPermission):
			writeError(w, http.StatusForbidden, "the exact subscription transaction-history scope is unavailable")
		case errors.Is(err, execution.ErrPayPalSubscriptionTransactionsReadQuery):
			writeError(w, http.StatusBadRequest, "the fixed synthetic subscription and time window are invalid")
		default:
			writePayPalSubscriptionTransactionsReadUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func setPayPalSubscriptionTransactionsReadHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writePayPalSubscriptionTransactionsReadUnknown(w http.ResponseWriter) {
	setPayPalSubscriptionTransactionsReadHeaders(w)
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe synthetic subscription transaction history is available; current state is UNKNOWN."})
}
