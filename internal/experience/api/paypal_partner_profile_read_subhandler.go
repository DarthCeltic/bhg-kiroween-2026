package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalPartnerProfileShowPath = "/api/v1/execution/paypal/partner-profile/show"
const paypalPartnerProfileShowRoute = "POST " + paypalPartnerProfileShowPath

type paypalPartnerProfileShowRequest struct {
	ConfirmSyntheticRead   bool `json:"confirm_synthetic_read"`
	AcknowledgeManageScope bool `json:"acknowledge_manage_seller_scope"`
}

type paypalPartnerProfileReadAPI struct {
	service *execution.PayPalPartnerProfileReadService
}

// RegisterPayPalPartnerProfileReadRoutes adds the owner-authenticated,
// synthetic-only partner profile read subhandler to a mux. It does not add
// provider credentials, network access, or write operations.
func (h *Handler) RegisterPayPalPartnerProfileReadRoutes(mux *http.ServeMux) {
	api := paypalPartnerProfileReadAPI{service: execution.NewSyntheticPayPalPartnerProfileReadService()}
	mux.HandleFunc(paypalPartnerProfileShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalPartnerProfileReadAPI) show(w http.ResponseWriter, r *http.Request) {
	setPayPalPartnerProfileSecurityHeaders(w)
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local partner-profile read")
		return
	}
	if api.service == nil {
		writePayPalPartnerProfileUnknown(w)
		return
	}
	var request paypalPartnerProfileShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !request.AcknowledgeManageScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic partner-profile read and acknowledge the broad Manage seller resources scope")
		return
	}
	result, err := api.service.Show(r.Context(), execution.PayPalPartnerProfileReadPermission{
		Operation: execution.PayPalPartnerProfileReadOperation, ExactOAuthScope: execution.PayPalPartnerProfileReadScope,
		ReadOnly: true, OwnerConfirmed: request.ConfirmSyntheticRead, BroadScopeAcknowledged: request.AcknowledgeManageScope,
	})
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalPartnerProfilePermission):
			writeError(w, http.StatusForbidden, "the exact synthetic partner-profile read boundary is unavailable")
		default:
			writePayPalPartnerProfileUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func setPayPalPartnerProfileSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writePayPalPartnerProfileUnknown(w http.ResponseWriter) {
	setPayPalPartnerProfileSecurityHeaders(w)
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe synthetic partner profile is available; current state is UNKNOWN."})
}
