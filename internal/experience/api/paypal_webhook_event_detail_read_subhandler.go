package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookEventDetailReadRoute = "POST /api/v1/execution/paypal/webhooks/events/detail/read"

type paypalWebhookEventDetailReadRequest struct {
	SyntheticAlias                    string `json:"synthetic_alias"`
	ConfirmSyntheticRead              bool   `json:"confirm_synthetic_read"`
	AcknowledgeBroadWriteCapableScope bool   `json:"acknowledge_broad_write_capable_scope"`
}

type paypalWebhookEventDetailReadAPI struct {
	service *execution.PayPalWebhookEventDetailReadService
}

// registerPayPalWebhookEventDetailReadRoutes mounts an owner-verified
// sub-handler backed only by a fixed offline fixture and synthetic aliases.
func (h *Handler) registerPayPalWebhookEventDetailReadRoutes(mux *http.ServeMux) {
	api := paypalWebhookEventDetailReadAPI{service: execution.NewSyntheticPayPalWebhookEventDetailReadService()}
	mux.HandleFunc(paypalWebhookEventDetailReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalWebhookEventDetailReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic webhook event detail is unavailable")
		return
	}
	var request paypalWebhookEventDetailReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !request.AcknowledgeBroadWriteCapableScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic-only read and acknowledge the broader write-capable PayPal scope")
		return
	}
	permission := execution.PayPalWebhookEventDetailReadPermission{
		Operation:                         execution.PayPalWebhookEventDetailReadOperation,
		ExactOAuthScope:                   execution.PayPalWebhookEventDetailReadScope,
		ReadOnly:                          true,
		SyntheticReadConfirmed:            request.ConfirmSyntheticRead,
		AcknowledgeBroadWriteCapableScope: request.AcknowledgeBroadWriteCapableScope,
	}
	result, err := api.service.Read(r.Context(), execution.PayPalWebhookEventDetailReadQuery{SyntheticAlias: request.SyntheticAlias}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalWebhookEventDetailPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic webhook-event detail permission was not confirmed")
		case errors.Is(err, execution.ErrPayPalWebhookEventDetailQuery):
			writeError(w, http.StatusBadRequest, "select one of the fixed synthetic webhook event aliases")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic webhook-event detail provider did not return a safe result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
