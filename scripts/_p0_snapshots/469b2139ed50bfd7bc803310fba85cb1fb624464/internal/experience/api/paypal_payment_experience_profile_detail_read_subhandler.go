package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalPaymentExperienceProfileDetailShowRoute = "POST /api/v1/execution/paypal/payment-experience/profiles/show"

type paypalPaymentExperienceProfileDetailShowRequest struct {
	ProfileID               string `json:"profile_id"`
	ConfirmReadOnlyShow     bool   `json:"confirm_read_only_show"`
	AcknowledgePaymentScope bool   `json:"acknowledge_payment_scope"`
}

type paypalPaymentExperienceProfileDetailReadAPI struct {
	service *execution.PayPalPaymentExperienceProfileDetailReadService
}

// registerPayPalPaymentExperienceProfileDetailReadRoutes mounts one fixed,
// owner-verified synthetic detail read. It has no provider credentials/client.
func (h *Handler) registerPayPalPaymentExperienceProfileDetailReadRoutes(mux *http.ServeMux) {
	api := paypalPaymentExperienceProfileDetailReadAPI{
		service: execution.NewSyntheticPayPalPaymentExperienceProfileDetailReadService(),
	}
	ownerVerified := h.requireSensitiveAuthorizationFor(api.show)
	mux.HandleFunc(paypalPaymentExperienceProfileDetailShowRoute, func(w http.ResponseWriter, r *http.Request) {
		setPayPalPaymentExperienceProfileDetailReadHeaders(w)
		ownerVerified(w, r)
	})
}

func (api paypalPaymentExperienceProfileDetailReadAPI) show(w http.ResponseWriter, r *http.Request) {
	setPayPalPaymentExperienceProfileDetailReadHeaders(w)
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local profile-detail read")
		return
	}
	if api.service == nil {
		writePayPalPaymentExperienceProfileDetailUnknown(w)
		return
	}
	var request paypalPaymentExperienceProfileDetailShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.ProfileID != execution.PayPalPaymentExperienceProfileDetailID {
		writeError(w, http.StatusBadRequest, "select the fixed synthetic Payment Experience profile from the local list")
		return
	}
	if !request.ConfirmReadOnlyShow || !request.AcknowledgePaymentScope {
		writeError(w, http.StatusBadRequest, "confirm this synthetic profile detail and acknowledge the write-capable payments/payment scope")
		return
	}
	result, err := api.service.Show(r.Context(), execution.PayPalPaymentExperienceProfileDetailReadQuery{
		ProfileID: request.ProfileID,
	}, execution.PayPalPaymentExperienceProfileDetailReadPermission{
		Operation:       execution.PayPalPaymentExperienceProfileDetailOperation,
		ExactOAuthScope: execution.PayPalPaymentExperienceProfileDetailScope,
		ReadOnly:        true, OwnerConfirmed: request.ConfirmReadOnlyShow,
		ScopeAcknowledged: request.AcknowledgePaymentScope,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalPaymentExperienceProfileDetailPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic profile-detail read boundary is unavailable")
		case errors.Is(err, execution.ErrPayPalPaymentExperienceProfileDetailQuery):
			writeError(w, http.StatusBadRequest, "select the fixed synthetic Payment Experience profile from the local list")
		case errors.Is(err, execution.ErrPayPalPaymentExperienceProfileDetailNotFound):
			writeError(w, http.StatusNotFound, "the requested synthetic Payment Experience profile was not found")
		default:
			writePayPalPaymentExperienceProfileDetailUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func setPayPalPaymentExperienceProfileDetailReadHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writePayPalPaymentExperienceProfileDetailUnknown(w http.ResponseWriter) {
	setPayPalPaymentExperienceProfileDetailReadHeaders(w)
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe synthetic Payment Experience profile detail is available; current state is UNKNOWN."})
}
