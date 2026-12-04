package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalTransactionReconciliationPreviewRoute = "POST /api/v1/execution/paypal/transactions/reconciliation-preview"

type paypalTransactionReconciliationPreviewRequest struct {
	ConfirmReadOnlyReconciliation bool `json:"confirm_read_only_reconciliation"`
}

type paypalTransactionReconciliationPreviewAPI struct {
	service *execution.PayPalTransactionReconciliationPreviewService
}

// registerPayPalTransactionReconciliationPreviewRoutes mounts an owner-gated
// synthetic-only comparison. It accepts no caller-selected transaction IDs,
// criteria, or action fields and never constructs a provider client.
func (h *Handler) registerPayPalTransactionReconciliationPreviewRoutes(mux *http.ServeMux) {
	api := paypalTransactionReconciliationPreviewAPI{
		service: execution.NewSyntheticPayPalTransactionReconciliationPreviewService(),
	}
	mux.HandleFunc(paypalTransactionReconciliationPreviewRoute, h.requireSensitiveAuthorizationFor(api.preview))
}

func (api paypalTransactionReconciliationPreviewAPI) preview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic transaction reconciliation preview is unavailable")
		return
	}
	var request paypalTransactionReconciliationPreviewRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlyReconciliation {
		writeError(w, http.StatusBadRequest, "confirm the synthetic read-only reconciliation preview before continuing")
		return
	}
	permission := execution.PayPalTransactionReconciliationPermission{
		Operation:       execution.PayPalTransactionReconciliationOperation,
		ExactOAuthScope: execution.PayPalTransactionSearchScope,
		ReadOnly:        true, OwnerConfirmed: request.ConfirmReadOnlyReconciliation,
	}
	result, err := api.service.Preview(r.Context(), permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalTransactionReconciliationPermission):
			writeError(w, http.StatusForbidden, "the exact read-only transaction reconciliation operation is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic reconciliation preview could not be prepared")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
