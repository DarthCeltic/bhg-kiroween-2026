package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookSubscriptionDetailReadRoute = "POST /api/v1/execution/paypal/webhooks/subscriptions/show"

type paypalWebhookSubscriptionDetailReadRequest struct {
	SyntheticAlias                    string `json:"synthetic_alias"`
	ConfirmSyntheticRead              bool   `json:"confirm_synthetic_read"`
	AcknowledgeBroadWriteCapableScope bool   `json:"acknowledge_broad_write_capable_scope"`
}

type paypalWebhookSubscriptionDetailReadAPI struct {
	service *execution.PayPalWebhookSubscriptionDetailReadService
}

// registerPayPalWebhookSubscriptionDetailReadRoutes mounts an owner-verified
// sub-handler backed only by a fixed offline synthetic fixture.
func (h *Handler) registerPayPalWebhookSubscriptionDetailReadRoutes(mux *http.ServeMux) {
	api := paypalWebhookSubscriptionDetailReadAPI{
		service: execution.NewSyntheticPayPalWebhookSubscriptionDetailReadService(),
	}
	mux.HandleFunc(paypalWebhookSubscriptionDetailReadRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalWebhookSubscriptionDetailReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic webhook detail is unavailable")
		return
	}
	var request paypalWebhookSubscriptionDetailReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.SyntheticAlias != execution.PayPalWebhookSubscriptionDetailSyntheticAlias ||
		!request.ConfirmSyntheticRead || !request.AcknowledgeBroadWriteCapableScope {
		writeError(w, http.StatusBadRequest, "select the fixed synthetic webhook and acknowledge its broad write-capable scope")
		return
	}
	permission := execution.PayPalWebhookSubscriptionDetailReadPermission{
		Operation:                         execution.PayPalWebhookSubscriptionDetailReadOperation,
		ExactOAuthScope:                   execution.PayPalWebhookSubscriptionDetailReadScope,
		ReadOnly:                          true,
		SyntheticReadConfirmed:            request.ConfirmSyntheticRead,
		AcknowledgeBroadWriteCapableScope: request.AcknowledgeBroadWriteCapableScope,
	}
	result, err := api.service.Show(r.Context(), execution.PayPalWebhookSubscriptionDetailReadQuery{
		SyntheticAlias: request.SyntheticAlias,
	}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalWebhookSubscriptionDetailPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic webhook detail permission was not confirmed")
		case errors.Is(err, execution.ErrPayPalWebhookSubscriptionDetailQuery):
			writeError(w, http.StatusBadRequest, "select the fixed synthetic webhook detail")
		case errors.Is(err, execution.ErrPayPalWebhookSubscriptionDetailNotFound):
			writeError(w, http.StatusNotFound, "the fixed synthetic webhook fixture was not found")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic webhook detail did not return a safe result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
