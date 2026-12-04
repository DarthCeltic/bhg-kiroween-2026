package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalMerchantIntegrationStatusShowPath = "/api/v1/execution/paypal/merchant-integrations/show-status"
const paypalMerchantIntegrationStatusShowRoute = "POST " + paypalMerchantIntegrationStatusShowPath

type paypalMerchantIntegrationStatusShowRequest struct {
	ConfirmSyntheticRead   bool `json:"confirm_synthetic_read"`
	AcknowledgeManageScope bool `json:"acknowledge_manage_seller_scope"`
}

type paypalMerchantIntegrationStatusReadAPI struct {
	service *execution.PayPalMerchantIntegrationStatusReadService
}

// registerPayPalMerchantIntegrationStatusReadRoutes mounts a synthetic-only,
// redacted status projection behind the ordinary verified-owner boundary.
func (h *Handler) registerPayPalMerchantIntegrationStatusReadRoutes(mux *http.ServeMux) {
	api := paypalMerchantIntegrationStatusReadAPI{
		service: execution.NewSyntheticPayPalMerchantIntegrationStatusReadService(),
	}
	mux.HandleFunc(paypalMerchantIntegrationStatusShowRoute, h.requireSensitiveAuthorizationFor(api.show))
}

func (api paypalMerchantIntegrationStatusReadAPI) show(w http.ResponseWriter, r *http.Request) {
	setPayPalMerchantIntegrationStatusSecurityHeaders(w)
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST to confirm this exact local seller-status read")
		return
	}
	if api.service == nil {
		writePayPalMerchantIntegrationStatusUnknown(w)
		return
	}
	var request paypalMerchantIntegrationStatusShowRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmSyntheticRead || !request.AcknowledgeManageScope {
		writeError(w, http.StatusBadRequest, "confirm the synthetic seller-status read and acknowledge the broad Manage seller resources scope")
		return
	}
	result, err := api.service.Show(r.Context(),
		execution.PayPalMerchantIntegrationStatusReadQuery{
			PartnerAlias: execution.PayPalMerchantIntegrationPartnerAlias,
			SellerAlias:  execution.PayPalMerchantIntegrationSellerAlias,
		},
		execution.PayPalMerchantIntegrationStatusReadPermission{
			Operation:              execution.PayPalMerchantIntegrationStatusReadOperation,
			ExactOAuthScope:        execution.PayPalMerchantIntegrationStatusReadScope,
			ReadOnly:               true,
			OwnerConfirmed:         request.ConfirmSyntheticRead,
			BroadScopeAcknowledged: request.AcknowledgeManageScope,
		},
	)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalMerchantIntegrationStatusPermission):
			writeError(w, http.StatusForbidden, "the exact synthetic seller-status read boundary is unavailable")
		case errors.Is(err, execution.ErrPayPalMerchantIntegrationStatusQuery):
			writeError(w, http.StatusBadRequest, "only the fixed synthetic partner and seller aliases are supported")
		default:
			writePayPalMerchantIntegrationStatusUnknown(w)
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func setPayPalMerchantIntegrationStatusSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writePayPalMerchantIntegrationStatusUnknown(w http.ResponseWriter) {
	setPayPalMerchantIntegrationStatusSecurityHeaders(w)
	writeJSON(w, http.StatusServiceUnavailable, struct {
		State string `json:"state"`
		Error string `json:"error"`
	}{State: "UNKNOWN", Error: "No safe synthetic seller status is available; current state is UNKNOWN."})
}
