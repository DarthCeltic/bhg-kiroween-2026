package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalPaymentExperienceProfilesListRoute = "POST /api/v1/execution/paypal/payment-experience/profiles/list"

type paypalPaymentExperienceProfilesListRequest struct {
	ConfirmReadOnlyList          bool `json:"confirm_read_only_list"`
	AcknowledgeScopeAlternatives bool `json:"acknowledge_scope_alternatives"`
}

type paypalPaymentExperienceProfilesReadAPI struct {
	service *execution.PayPalPaymentExperienceProfilesReadService
}

// registerPayPalPaymentExperienceProfilesReadRoutes mounts a single
// owner-verified synthetic list. It has no credential or provider transport.
func (h *Handler) registerPayPalPaymentExperienceProfilesReadRoutes(mux *http.ServeMux) {
	api := paypalPaymentExperienceProfilesReadAPI{service: execution.NewSyntheticPayPalPaymentExperienceProfilesReadService()}
	mux.HandleFunc(paypalPaymentExperienceProfilesListRoute, h.requireSensitiveAuthorizationFor(api.list))
}

func (api paypalPaymentExperienceProfilesReadAPI) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local profile-list read")
		return
	}
	if api.service == nil {
		writePayPalPaymentExperienceProfilesUnknown(w)
		return
	}
	var request paypalPaymentExperienceProfilesListRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyList || !request.AcknowledgeScopeAlternatives {
		writeError(w, http.StatusBadRequest, "confirm the synthetic profile list and acknowledge the broad documented scope alternatives")
		return
	}
	result, err := api.service.List(r.Context(), execution.PayPalPaymentExperienceProfilesListQuery{
		MaximumResults: execution.PayPalPaymentExperienceProfileMaxResults,
	}, execution.PayPalPaymentExperienceProfilesReadPermission{
		Operation: execution.PayPalPaymentExperienceProfileListOperation,
		ReadOnly:  true, OwnerConfirmed: request.ConfirmReadOnlyList,
		ScopeAlternativesAcknowledged: request.AcknowledgeScopeAlternatives,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalPaymentExperienceProfilesPermission):
			writeError(w, http.StatusForbidden, "the exact read-only Payment Experience profile-list boundary is unavailable")
		default:
			writePayPalPaymentExperienceProfilesUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalPaymentExperienceProfilesUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe Payment Experience profile list is available; current state is UNKNOWN."})
}
