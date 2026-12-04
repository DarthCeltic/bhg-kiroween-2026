package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookEventReadRoute = "POST /api/v1/execution/paypal/webhooks/events/read"

type paypalWebhookEventReadRequest struct {
	StartTime                         string `json:"start_time"`
	EndTime                           string `json:"end_time"`
	ConfirmSyntheticRead              bool   `json:"confirm_synthetic_read"`
	AcknowledgeBroadWriteCapableScope bool   `json:"acknowledge_broad_write_capable_scope"`
}

type paypalWebhookEventReadAPI struct {
	service *execution.PayPalWebhookEventReadService
}

// registerPayPalWebhookEventReadRoutes mounts an owner-verified sub-handler
// backed only by an offline fake. It does not contact PayPal or expose event
// IDs, summaries, resource payloads, or provider links.
func (h *Handler) registerPayPalWebhookEventReadRoutes(mux *http.ServeMux) {
	api := paypalWebhookEventReadAPI{service: execution.NewSyntheticPayPalWebhookEventReadService()}
	mux.HandleFunc(paypalWebhookEventReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalWebhookEventReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic webhook event read is unavailable")
		return
	}
	var request paypalWebhookEventReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !request.AcknowledgeBroadWriteCapableScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic-only read and acknowledge the broader write-capable PayPal scope")
		return
	}
	permission := execution.PayPalWebhookEventReadPermission{
		Operation:                         execution.PayPalWebhookEventReadOperation,
		ExactOAuthScope:                   execution.PayPalWebhookEventReadScope,
		ReadOnly:                          true,
		SyntheticReadConfirmed:            request.ConfirmSyntheticRead,
		AcknowledgeBroadWriteCapableScope: request.AcknowledgeBroadWriteCapableScope,
	}
	result, err := api.service.Read(r.Context(), execution.PayPalWebhookEventReadQuery{StartTime: request.StartTime, EndTime: request.EndTime}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalWebhookEventPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic webhook-event permission was not confirmed")
		case errors.Is(err, execution.ErrPayPalWebhookEventQuery):
			writeError(w, http.StatusBadRequest, "provide valid UTC start/end times in a range no longer than seven days")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic webhook-event provider did not return a safe result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
