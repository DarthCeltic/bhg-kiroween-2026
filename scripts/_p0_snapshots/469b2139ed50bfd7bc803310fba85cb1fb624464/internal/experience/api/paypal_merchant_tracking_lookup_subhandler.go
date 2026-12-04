package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalMerchantTrackingLookupPath = "/api/v1/execution/paypal/merchant-integrations/find-seller"
const paypalMerchantTrackingLookupRoute = "POST " + paypalMerchantTrackingLookupPath

type paypalMerchantTrackingLookupRequest struct {
	ConfirmSyntheticRead   bool `json:"confirm_synthetic_read"`
	AcknowledgeManageScope bool `json:"acknowledge_manage_seller_scope"`
}

type paypalMerchantTrackingLookupAPI struct {
	service *execution.PayPalMerchantTrackingLookupService
}

// registerPayPalMerchantTrackingLookupRoutes mounts a fixed, redacted synthetic
// seller tracking lookup behind the existing verified-owner boundary.
func (h *Handler) registerPayPalMerchantTrackingLookupRoutes(mux *http.ServeMux) {
	api := paypalMerchantTrackingLookupAPI{service: execution.NewSyntheticPayPalMerchantTrackingLookupService()}
	mux.HandleFunc(paypalMerchantTrackingLookupRoute, h.requireSensitiveAuthorizationFor(api.find))
}

func (api paypalMerchantTrackingLookupAPI) find(w http.ResponseWriter, r *http.Request) {
	setPayPalMerchantTrackingLookupSecurityHeaders(w)
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local seller tracking lookup")
		return
	}
	if api.service == nil {
		writePayPalMerchantTrackingLookupUnknown(w)
		return
	}
	var request paypalMerchantTrackingLookupRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !request.AcknowledgeManageScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic seller tracking lookup and acknowledge the broad Manage seller resources scope")
		return
	}
	result, err := api.service.Find(r.Context(),
		execution.PayPalMerchantTrackingLookupQuery{
			PartnerAlias:  execution.PayPalMerchantTrackingPartnerAlias,
			TrackingAlias: execution.PayPalMerchantTrackingAlias,
		},
		execution.PayPalMerchantTrackingLookupPermission{
			Operation:              execution.PayPalMerchantTrackingLookupOperation,
			ExactOAuthScope:        execution.PayPalMerchantTrackingLookupScope,
			ReadOnly:               true,
			OwnerConfirmed:         request.ConfirmSyntheticRead,
			BroadScopeAcknowledged: request.AcknowledgeManageScope,
		},
	)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalMerchantTrackingPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic seller tracking lookup boundary is unavailable")
		case errors.Is(err, execution.ErrPayPalMerchantTrackingQuery):
			writeError(w, http.StatusBadRequest, "only the fixed synthetic partner and tracking aliases are supported")
		default:
			writePayPalMerchantTrackingLookupUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func setPayPalMerchantTrackingLookupSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writePayPalMerchantTrackingLookupUnknown(w http.ResponseWriter) {
	setPayPalMerchantTrackingLookupSecurityHeaders(w)
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe synthetic seller tracking result is available; current state is UNKNOWN."})
}
