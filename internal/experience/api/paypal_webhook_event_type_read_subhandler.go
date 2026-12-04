package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookEventTypeReadRoute = "POST /api/v1/execution/paypal/webhooks/event-types/read"

type paypalWebhookEventTypeReadRequest struct {
	ConfirmSyntheticRead        bool `json:"confirm_synthetic_read"`
	AcknowledgeUnspecifiedScope bool `json:"acknowledge_unspecified_oauth_scope"`
}

type paypalWebhookEventTypeReadAPI struct {
	service *execution.PayPalWebhookEventTypeReadService
}

// registerPayPalWebhookEventTypeReadRoutes mounts an owner-verified handler
// backed only by a deterministic offline fake. It does not create a PayPal
// client or infer the unspecified OAuth scope for the provider operation.
func (h *Handler) registerPayPalWebhookEventTypeReadRoutes(mux *http.ServeMux) {
	api := paypalWebhookEventTypeReadAPI{service: execution.NewSyntheticPayPalWebhookEventTypeReadService()}
	mux.HandleFunc(paypalWebhookEventTypeReadRoute, h.requireSensitiveAuthorizationFor(api.read))
}

func (api paypalWebhookEventTypeReadAPI) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic webhook event catalog is unavailable")
		return
	}
	var request paypalWebhookEventTypeReadRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !request.AcknowledgeUnspecifiedScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic-only catalog and acknowledge that the operation scope is not specified")
		return
	}
	result, err := api.service.Read(r.Context(), execution.PayPalWebhookEventTypeReadPermission{
		Operation:              execution.PayPalWebhookEventTypeReadOperation,
		Endpoint:               execution.PayPalWebhookEventTypeReadEndpoint,
		ScopeDeclaration:       execution.PayPalWebhookEventTypeReadScopeStatus,
		ReadOnly:               true,
		SyntheticReadConfirmed: request.ConfirmSyntheticRead,
		AcknowledgeScopeGap:    request.AcknowledgeUnspecifiedScope,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalWebhookEventTypePermission):
			writeError(w, http.StatusForbidden, "the synthetic event catalog and scope gap were not acknowledged")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic webhook event catalog did not return a safe result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
