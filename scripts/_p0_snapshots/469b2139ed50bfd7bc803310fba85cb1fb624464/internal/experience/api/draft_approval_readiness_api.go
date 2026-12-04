package api

import (
	"errors"
	"net/http"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

func (h *Handler) readExactActionApprovalReadiness(w http.ResponseWriter, r *http.Request) {
	reader, ok := h.activity.(ExecutionExactActionApprovalReadinessReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "operation-bound exact approval verification is not configured in this build")
		return
	}
	operationID := r.PathValue("operationID")
	readiness, err := reader.ReadExactActionApprovalReadiness(r.Context(), operationID)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrDraftNotReady):
			writeError(w, http.StatusNotFound, "the requested operation is not a persisted synthetic Sandbox invoice draft")
		case errors.Is(err, execution.ErrLedgerQuarantined):
			writeError(w, http.StatusConflict, "the execution ledger is quarantined; exact approval readiness cannot be verified")
		case errors.Is(err, execution.ErrExecutionReceiptIntegrity):
			writeError(w, http.StatusConflict, "the execution ledger or owner-proof history failed integrity verification")
		case errors.Is(err, execution.ErrLedgerUnavailable):
			writeError(w, http.StatusServiceUnavailable, "the local execution ledger is unavailable")
		default:
			writeError(w, http.StatusServiceUnavailable, "exact approval readiness could not be verified")
		}
		return
	}
	if readiness.OperationID != operationID || !readiness.ReadOnly || readiness.ProviderWritesEnabled {
		writeError(w, http.StatusConflict, "the exact approval readiness reader returned an invalid or write-enabled status")
		return
	}
	writeJSON(w, http.StatusOK, readiness)
}
