package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalPartnerReferralShowPath = "/api/v1/execution/paypal/partner-referrals/show"
const paypalPartnerReferralShowRoute = "POST " + paypalPartnerReferralShowPath

type paypalPartnerReferralShowRequest struct {
	ConfirmReadOnlyShow       bool `json:"confirm_read_only_show"`
	AcknowledgeReadwriteScope bool `json:"acknowledge_readwrite_scope"`
}

type paypalPartnerReferralReadAPI struct {
	service *execution.PayPalPartnerReferralReadService
}

// registerPayPalPartnerReferralReadRoutes mounts an owner-authenticated
// synthetic-only detail preview. It has no provider credentials or transport.
func (h *Handler) registerPayPalPartnerReferralReadRoutes(mux *http.ServeMux) {
	api := paypalPartnerReferralReadAPI{service: execution.NewSyntheticPayPalPartnerReferralReadService()}
	mux.HandleFunc(paypalPartnerReferralShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalPartnerReferralReadAPI) show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local referral-detail read")
		return
	}
	if api.service == nil {
		writePayPalPartnerReferralUnknown(w)
		return
	}
	var request paypalPartnerReferralShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyShow || !request.AcknowledgeReadwriteScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic referral detail and acknowledge the documented readwrite scope")
		return
	}
	result, err := api.service.Show(r.Context(), execution.PayPalPartnerReferralReadPermission{
		Operation: execution.PayPalPartnerReferralShowOperation, ExactOAuthScope: execution.PayPalPartnerReferralReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmReadOnlyShow, ScopeAcknowledged: request.AcknowledgeReadwriteScope,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalPartnerReferralPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic partner-referral read boundary is unavailable")
		default:
			writePayPalPartnerReferralUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writePayPalPartnerReferralUnknown(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe synthetic partner-referral detail is available; current state is UNKNOWN."})
}
