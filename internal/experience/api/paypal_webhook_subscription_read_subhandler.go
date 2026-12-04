package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookSubscriptionReadRoute = "POST /api/v1/execution/paypal/webhooks/subscriptions/read"

type paypalWebhookSubscriptionReadRequest struct {
	ConfirmSyntheticRead              bool `json:"confirm_synthetic_read"`
	AcknowledgeBroadWriteCapableScope bool `json:"acknowledge_broad_write_capable_scope"`
}

type paypalWebhookSubscriptionReadAPI struct {
	service *execution.PayPalWebhookSubscriptionReadService
}

// registerPayPalWebhookSubscriptionReadRoutes mounts an owner-verified
// sub-handler backed only by an offline deterministic fake. It does not read
// PayPal configuration or create a provider client.
func (h *Handler) registerPayPalWebhookSubscriptionReadRoutes(mux *http.ServeMux) {
	api := paypalWebhookSubscriptionReadAPI{service: execution.NewSyntheticPayPalWebhookSubscriptionReadService()}
	mux.HandleFunc(paypalWebhookSubscriptionReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalWebhookSubscriptionReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic webhook inventory is unavailable")
		return
	}
	var request paypalWebhookSubscriptionReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !request.AcknowledgeBroadWriteCapableScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic-only read and acknowledge the broader write-capable PayPal scope")
		return
	}
	permission := execution.PayPalWebhookSubscriptionReadPermission{
		Operation:                         execution.PayPalWebhookSubscriptionReadOperation,
		ExactOAuthScope:                   execution.PayPalWebhookSubscriptionReadScope,
		ReadOnly:                          true,
		SyntheticReadConfirmed:            request.ConfirmSyntheticRead,
		AcknowledgeBroadWriteCapableScope: request.AcknowledgeBroadWriteCapableScope,
	}
	result, err := api.service.Read(r.Context(), permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalWebhookSubscriptionPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic webhook inventory permission was not confirmed")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic webhook inventory did not return a safe result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
