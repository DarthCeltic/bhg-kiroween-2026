package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

var ErrPlaidSandboxOwnerFlowRouteUnavailable = errors.New("Plaid Sandbox owner flow route is unavailable")

type plaidSandboxPublicTokenRequest struct {
	PublicToken string `json:"public_token"`
}

type plaidSandboxItemResponse struct {
	ItemID          string `json:"item_id"`
	TokenGeneration uint64 `json:"token_generation"`
	SyncRevision    uint64 `json:"sync_revision"`
	PageCount       int    `json:"page_count"`
	LastSyncedAt    string `json:"last_synced_at,omitempty"`
}

type plaidSandboxItemsResponse struct {
	Items []plaidSandboxItemResponse `json:"items"`
}

type plaidSandboxSyncResponse struct {
	Revision         uint64 `json:"revision"`
	PageCount        int    `json:"page_count"`
	AddedCount       int    `json:"added_count"`
	ModifiedCount    int    `json:"modified_count"`
	RemovedCount     int    `json:"removed_count"`
	MutationRestarts int    `json:"mutation_restarts"`
	CursorAdvanced   bool   `json:"cursor_advanced"`
}

type plaidSandboxTransactionResponse struct {
	Date           string `json:"date"`
	Name           string `json:"name"`
	MerchantName   string `json:"merchant_name,omitempty"`
	Amount         string `json:"amount"`
	CurrencyCode   string `json:"currency_code"`
	Pending        bool   `json:"pending"`
	AuthorizedDate string `json:"authorized_date,omitempty"`
}

type plaidSandboxTransactionsResponse struct {
	ItemID       string                            `json:"item_id"`
	SyncRevision uint64                            `json:"sync_revision"`
	Transactions []plaidSandboxTransactionResponse `json:"transactions"`
}

// ConfigurePlaidSandboxOwnerFlow attaches the protected service-owned flow to
// an already registered API. Its routes still require the current packaged
// owner session; the Link and transaction data never enter general logs.
func ConfigurePlaidSandboxOwnerFlow(candidate http.Handler, flow *execution.PlaidSandboxOwnerFlow) error {
	handler, ok := candidate.(*closeableHandler)
	if !ok || handler == nil || handler.api == nil || handler.Handler == nil || flow == nil {
		return ErrPlaidSandboxOwnerFlowRouteUnavailable
	}
	if handler.api.plaidSandboxOwnerFlow != nil {
		return ErrPlaidSandboxOwnerFlowRouteUnavailable
	}
	handler.api.plaidSandboxOwnerFlow = flow
	return nil
}

func (h *Handler) plaidSandboxItems(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	flow := h.plaidSandboxFlow(w)
	if flow == nil {
		return
	}
	items, err := flow.Items(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Plaid item registry could not be read")
		return
	}
	response := plaidSandboxItemsResponse{Items: make([]plaidSandboxItemResponse, 0, len(items))}
	for _, item := range items {
		response.Items = append(response.Items, plaidSandboxItemResponse{
			ItemID: item.ItemID, TokenGeneration: item.TokenGeneration, SyncRevision: item.SyncRevision,
			PageCount: item.PageCount, LastSyncedAt: item.LastSyncedAt,
		})
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) createPlaidSandboxLinkToken(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	flow := h.plaidSandboxFlow(w)
	if flow == nil {
		return
	}
	token, err := flow.LinkToken(r.Context())
	if err != nil {
		if errors.Is(err, execution.ErrPlaidSandboxCredentialUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "the protected Plaid Sandbox app credential slot is not configured; no provider request was made")
			return
		}
		writeError(w, http.StatusBadGateway, "Plaid Sandbox did not provide a usable Link token")
		return
	}
	writeJSON(w, http.StatusCreated, token)
}

func (h *Handler) exchangePlaidSandboxPublicToken(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	flow := h.plaidSandboxFlow(w)
	if flow == nil {
		return
	}
	var request plaidSandboxPublicTokenRequest
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if request.PublicToken == "" || len(request.PublicToken) > 512 {
		writeError(w, http.StatusBadRequest, "the short-lived Plaid Link public token is invalid")
		return
	}
	item, err := flow.ExchangePublicToken(r.Context(), request.PublicToken)
	request.PublicToken = ""
	if err != nil {
		writeError(w, http.StatusBadGateway, "Plaid Sandbox could not exchange the owner-approved Link result into protected Item storage")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"item_id": item.ItemID})
}

func (h *Handler) syncPlaidSandboxItem(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	flow := h.plaidSandboxFlow(w)
	if flow == nil {
		return
	}
	result, err := flow.SyncTransactions(r.Context(), r.PathValue("itemID"))
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrPlaidSandboxTokenChanged), errors.Is(err, execution.ErrPlaidSandboxSyncConflict):
			writeError(w, http.StatusConflict, "the protected Plaid Item or cursor changed during sync; no partial batch was applied")
		case errors.Is(err, execution.ErrPlaidSandboxSyncUnknown):
			writeError(w, http.StatusServiceUnavailable, "the Plaid transaction commit outcome is unknown; inspect local sync state before retrying")
		default:
			writeError(w, http.StatusBadGateway, "Plaid Sandbox sync did not complete; no incomplete page batch was applied")
		}
		return
	}
	writeJSON(w, http.StatusOK, plaidSandboxSyncResponse{
		Revision: result.Revision, PageCount: result.PageCount, AddedCount: result.AddedCount,
		ModifiedCount: result.ModifiedCount, RemovedCount: result.RemovedCount,
		MutationRestarts: result.MutationRestarts, CursorAdvanced: result.CursorAdvanced,
	})
}

func (h *Handler) plaidSandboxTransactions(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	flow := h.plaidSandboxFlow(w)
	if flow == nil {
		return
	}
	itemID := r.PathValue("itemID")
	transactions, err := flow.Transactions(r.Context(), itemID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Plaid transaction view is unavailable")
		return
	}
	items, err := flow.Items(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Plaid item registry could not be read")
		return
	}
	var revision uint64
	for _, item := range items {
		if item.ItemID == itemID {
			revision = item.SyncRevision
			break
		}
	}
	response := plaidSandboxTransactionsResponse{ItemID: itemID, SyncRevision: revision, Transactions: make([]plaidSandboxTransactionResponse, 0, len(transactions))}
	for _, transaction := range transactions {
		response.Transactions = append(response.Transactions, plaidSandboxTransactionResponse{
			Date: transaction.Date, Name: transaction.Name, MerchantName: transaction.MerchantName,
			Amount: string(transaction.Amount), CurrencyCode: transaction.CurrencyCode, Pending: transaction.Pending,
			AuthorizedDate: transaction.AuthorizedDate,
		})
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) forgetPlaidSandboxItem(w http.ResponseWriter, r *http.Request) {
	h.plaidSandboxNoStore(w)
	flow := h.plaidSandboxFlow(w)
	if flow == nil {
		return
	}
	var request struct {
		Confirm bool `json:"confirm_local_forget"`
	}
	if !decodeStrictJSON(w, r, &request) {
		return
	}
	if !request.Confirm {
		writeError(w, http.StatusBadRequest, "confirm removal of this Item token, local transaction data and sync cursor")
		return
	}
	if err := flow.ForgetItem(r.Context(), r.PathValue("itemID")); err != nil {
		writeError(w, http.StatusConflict, "the protected Plaid Item could not be safely forgotten locally")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forgotten_locally": true, "provider_access_revoked": false})
}

func (h *Handler) plaidSandboxFlow(w http.ResponseWriter) *execution.PlaidSandboxOwnerFlow {
	if h.plaidSandboxOwnerFlow == nil {
		writeError(w, http.StatusServiceUnavailable, "the protected Plaid Sandbox owner flow is not configured in this build")
		return nil
	}
	return h.plaidSandboxOwnerFlow
}

func (*Handler) plaidSandboxNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}
