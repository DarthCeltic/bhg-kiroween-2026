package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

const paypalTransactionSearchRoute = "POST /api/v1/execution/paypal/transactions/search"

type paypalTransactionSearchRequest struct {
	StartDate             time.Time `json:"start_date"`
	EndDate               time.Time `json:"end_date"`
	TransactionStatus     string    `json:"transaction_status"`
	CurrencyCode          string    `json:"currency_code"`
	Limit                 int       `json:"limit"`
	ConfirmReadOnlySearch bool      `json:"confirm_read_only_search"`
}

type paypalTransactionSearchAPI struct {
	service *execution.PayPalTransactionSearchService
}

// registerPayPalTransactionSearchRoutes mounts a dedicated owner-verified
// sub-handler. The current wiring always uses the deterministic synthetic
// provider; it never opens PayPal configuration or creates a network client.
func (h *Handler) registerPayPalTransactionSearchRoutes(mux *http.ServeMux) {
	api := paypalTransactionSearchAPI{service: execution.NewSyntheticPayPalTransactionSearchService()}
	mux.HandleFunc(paypalTransactionSearchRoute, h.requireSensitiveAuthorizationFor(api.search))
}

func (api paypalTransactionSearchAPI) search(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if api.service == nil {
		writeError(w, http.StatusServiceUnavailable, "synthetic transaction search is unavailable")
		return
	}
	var request paypalTransactionSearchRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.ConfirmReadOnlySearch {
		writeError(w, http.StatusBadRequest, "confirm the read-only synthetic transaction search before continuing")
		return
	}
	permission := execution.PayPalTransactionSearchPermission{
		Operation:       execution.PayPalTransactionSearchOperation,
		ExactOAuthScope: execution.PayPalTransactionSearchScope,
		ReadOnly:        true,
		OwnerConfirmed:  request.ConfirmReadOnlySearch,
	}
	result, err := api.service.Search(r.Context(), execution.PayPalTransactionSearchQuery{
		StartDate:         request.StartDate,
		EndDate:           request.EndDate,
		TransactionStatus: request.TransactionStatus,
		CurrencyCode:      request.CurrencyCode,
		Limit:             request.Limit,
	}, permission)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPayPalTransactionSearchPermission):
			writeError(w, http.StatusForbidden, "the exact read-only transaction-search permission is unavailable")
		case errors.Is(err, execution.ErrPayPalTransactionSearchQuery):
			writeError(w, http.StatusBadRequest, "transaction search requires a valid date window of at most 31 days and no more than 25 results")
		default:
			writeError(w, http.StatusServiceUnavailable, "the synthetic transaction-search provider did not return a safe result")
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}
