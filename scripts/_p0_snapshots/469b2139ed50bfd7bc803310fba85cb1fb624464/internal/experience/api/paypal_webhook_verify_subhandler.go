package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalWebhookVerifySyntheticRoute = "POST /api/v1/execution/paypal/webhooks/signature/verify-synthetic"

type paypalWebhookVerifySyntheticRequest struct {
	Variant              string `json:"variant"`
	ConfirmSyntheticOnly bool   `json:"confirm_synthetic_only"`
}

type paypalWebhookVerifySyntheticAPI struct {
	verifier *execution.PayPalWebhookSignatureVerifier
	initErr  error
}

// registerPayPalWebhookVerifySyntheticRoutes mounts an owner-gated local demo.
// The caller supplies only a fixed variant; raw body, headers, and certificate
// material are held by the offline verifier and never accepted from the client.
func (h *Handler) registerPayPalWebhookVerifySyntheticRoutes(mux *http.ServeMux) {
	verifier, err := execution.NewSyntheticPayPalWebhookSignatureVerifier()
	api := paypalWebhookVerifySyntheticAPI{verifier: verifier, initErr: err}
	mux.HandleFunc(paypalWebhookVerifySyntheticRoute, h.requireSensitiveAuthorizationFor(api.verify))
}

func (api paypalWebhookVerifySyntheticAPI) verify(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.initErr != nil || api.verifier == nil {
		writeError(w, http.StatusServiceUnavailable, "the pinned synthetic webhook verifier is unavailable")
		return
	}
	var request paypalWebhookVerifySyntheticRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticOnly {
		writeError(w, http.StatusBadRequest, "confirm the synthetic-only signature demonstration")
		return
	}
	result, err := api.verifier.VerifySyntheticFixture(r.Context(), request.Variant)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalWebhookVerifyNotSynthetic):
			writeError(w, http.StatusBadRequest, "select a supported fixed synthetic verifier demonstration")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic webhook verifier could not complete the check")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
