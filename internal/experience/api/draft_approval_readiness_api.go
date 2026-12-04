package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

// syntheticDraftPreChallengeReady admits only prerequisites that exist before
// the selected draft's owner challenge. BHG owner authority and exact-action
// approval are created from the successful challenge; all six gates are still
// required in the execution-owned transaction before provider transport.
func syntheticDraftPreChallengeReady(readiness execution.DispatchReadiness) bool {
	if readiness.Operation != "invoice.draft.create" || readiness.Environment != execution.SandboxEnvironment ||
		readiness.ProviderWritesEnabled || len(readiness.Gates) != 6 {
		return false
	}
	required := map[string]bool{
		"adapter_qualified": true, "provider_permission": true, "approver_authority": true,
		"user_capability": true, "exact_action_approved": true, "durable_reconciliation_ready": true,
	}
	independent := map[string]bool{
		"adapter_qualified": true, "provider_permission": true,
		"user_capability": true, "durable_reconciliation_ready": true,
	}
	ownerGates := map[string]bool{"approver_authority": true, "exact_action_approved": true}
	for _, gate := range readiness.Gates {
		if !required[gate.Code] {
			return false
		}
		delete(required, gate.Code)
		if !independent[gate.Code] {
			if ownerGates[gate.Code] && (gate.Status == "qualified" || len(gate.Evidence) != 0) {
				return false
			}
			continue
		}
		if gate.Status != "qualified" || len(gate.Evidence) == 0 {
			return false
		}
		for _, evidence := range gate.Evidence {
			if evidence.GateCode != gate.Code || evidence.ReceiptID == "" || len(evidence.EvidenceSHA256) != 64 ||
				!isLowerHexSHA256(evidence.EvidenceSHA256) {
				return false
			}
		}
	}
	return len(required) == 0
}

func isLowerHexSHA256(value string) bool {
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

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
	if readiness.OperationID != operationID || !validPayPalReadinessAccountReference(readiness.AccountReference) ||
		!readiness.ReadOnly || readiness.ProviderWritesEnabled {
		writeError(w, http.StatusConflict, "the exact approval readiness reader returned an invalid or write-enabled status")
		return
	}
	writeJSON(w, http.StatusOK, readiness)
}

func (h *Handler) readExactActionApprovalReadinessByID(w http.ResponseWriter, r *http.Request) {
	reader, ok := h.activity.(ExecutionExactActionApprovalByIDReadinessReader)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "approval-ID-bound exact approval verification is not configured in this build")
		return
	}
	approvalID := r.PathValue("approvalID")
	readiness, err := reader.ReadExactActionApprovalReadinessByID(r.Context(), approvalID)
	if err != nil {
		switch {
		case errors.Is(err, execution.ErrDraftNotReady):
			writeError(w, http.StatusNotFound, "the requested approval is not a persisted synthetic Sandbox invoice approval")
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
	if readiness.ApprovalID != approvalID || !validPayPalReadinessAccountReference(readiness.AccountReference) ||
		!readiness.ReadOnly || readiness.ProviderWritesEnabled {
		writeError(w, http.StatusConflict, "the exact approval readiness reader returned an invalid or write-enabled status")
		return
	}
	writeJSON(w, http.StatusOK, readiness)
}

func validPayPalReadinessAccountReference(value string) bool {
	if len(value) != len("acct-")+16 || !strings.HasPrefix(value, "acct-") || value != strings.ToLower(value) {
		return false
	}
	for _, char := range value[len("acct-"):] {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}
