package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type durableReconciliationEvidenceMaterial struct {
	Domain                         string `json:"domain"`
	OperationID                    string `json:"operation_id"`
	PayloadSHA256                  string `json:"payload_sha256"`
	HistoryHeadSequence            int64  `json:"history_head_sequence"`
	HistoryHeadSHA256              string `json:"history_head_sha256"`
	HistoryEventsChecked           int    `json:"history_events_checked"`
	ReceiptsChecked                int    `json:"receipts_checked"`
	ApprovalsChecked               int    `json:"approvals_checked"`
	TerminalAttemptsWithoutReceipt int    `json:"terminal_attempts_without_receipt"`
	UnresolvedAttempts             int    `json:"unresolved_attempts"`
	CheckedAt                      string `json:"checked_at"`
}

// EvaluateCurrentDraftDurableReconciliationGate performs a read-only check of
// the exact pending draft and current ledger. The evidence points to the real
// verified history head and is not a provider receipt or an UNKNOWN override.
func (l *Ledger) EvaluateCurrentDraftDurableReconciliationGate(
	ctx context.Context,
	operationID string,
	now time.Time,
) (DispatchGateEvaluation, error) {
	evaluation := unavailableDurableReconciliationEvaluation(now)
	if l == nil || l.db == nil || !operationIDPattern.MatchString(operationID) || now.IsZero() {
		return evaluation, ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return evaluation, ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()

	operation, err := loadOperation(ctx, tx, operationID)
	if err != nil || operation.operationType != "invoice.draft.create" || operation.environment != SandboxEnvironment ||
		operation.authorization != "pending" || operation.execution != "draft" {
		evaluation.Outcome = DispatchGateEvaluationMissing
		evaluation.Reason = "The selected operation is not a pending synthetic Sandbox invoice draft."
		evaluation.Blocker = "Refresh the exact draft review before requesting owner verification."
		return evaluation, nil
	}
	evaluation, err = currentDurableReconciliationEvaluationTx(ctx, tx, operation, now)
	if err != nil {
		if errors.Is(err, ErrExecutionReceiptIntegrity) || errors.Is(err, ErrLedgerQuarantined) {
			return evaluation, nil
		}
		return evaluation, fmt.Errorf("evaluate current ledger reconciliation state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return evaluation, ErrLedgerUnavailable
	}
	return evaluation, nil
}

func unavailableDurableReconciliationEvaluation(now time.Time) DispatchGateEvaluation {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return DispatchGateEvaluation{
		GateCode: gateDurableReconciliation, EvaluatorID: "bhg_durable_reconciliation_v1",
		Outcome: DispatchGateEvaluationUnavailable, Reason: "The current execution ledger could not be verified.",
		Blocker:     "Keep the durable-reconciliation gate closed until the local ledger is readable and verified.",
		EvaluatedAt: now.UTC(),
	}
}

func currentDurableReconciliationEvaluationTx(
	ctx context.Context,
	tx *sql.Tx,
	operation storedOperation,
	now time.Time,
) (DispatchGateEvaluation, error) {
	evaluation := unavailableDurableReconciliationEvaluation(now)
	if tx == nil || operation.operationID == "" || !isSHA256Hex(operation.payloadSHA256) || now.IsZero() {
		return evaluation, ErrDraftNotReady
	}
	verification, err := verifyExecutionReceiptChainTx(ctx, tx)
	if err != nil || !verification.Verified || verification.TerminalAttemptsWithoutReceipts != 0 {
		evaluation.Reason = "The execution ledger history or retained receipts did not verify cleanly."
		evaluation.Blocker = "Keep draft execution closed while ledger integrity or receipt recovery remains unresolved."
		return evaluation, ErrExecutionReceiptIntegrity
	}
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		return evaluation, ErrLedgerUnavailable
	}
	if quarantined != 0 {
		evaluation.Reason = "The execution ledger is quarantined."
		evaluation.Blocker = "Complete the separate owner-authorized ledger recovery before preparing this exact action."
		return evaluation, ErrLedgerQuarantined
	}
	var unresolvedAttempts, unresolvedOperations, operationAttempts int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts
		WHERE status IN ('may_have_sent', 'observed', 'unknown')`).Scan(&unresolvedAttempts); err != nil {
		return evaluation, ErrLedgerUnavailable
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM operations
		WHERE execution_status IN ('may_have_sent', 'unknown', 'observed')`).Scan(&unresolvedOperations); err != nil {
		return evaluation, ErrLedgerUnavailable
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, operation.operationID).Scan(&operationAttempts); err != nil {
		return evaluation, ErrLedgerUnavailable
	}
	if unresolvedAttempts != 0 || unresolvedOperations != 0 || operationAttempts != 0 {
		evaluation.Outcome = DispatchGateEvaluationUnavailable
		evaluation.Reason = "The ledger contains an unresolved provider attempt or the selected operation already has an attempt."
		evaluation.Blocker = "Reconcile the exact UNKNOWN operation before preparing another draft; BHG will not clear or replay it."
		return evaluation, nil
	}
	var headSequence int64
	var headSHA256 string
	if err := tx.QueryRowContext(ctx, `SELECT sequence, hash FROM history_events ORDER BY sequence DESC LIMIT 1`).Scan(&headSequence, &headSHA256); err != nil ||
		headSequence <= 0 || !isSHA256Hex(headSHA256) {
		return evaluation, ErrExecutionReceiptIntegrity
	}
	checkedAt := now.UTC()
	expiresAt := checkedAt.Add(2 * time.Minute)
	material := durableReconciliationEvidenceMaterial{
		Domain: "bhg.durable-reconciliation.snapshot.v1", OperationID: operation.operationID,
		PayloadSHA256: operation.payloadSHA256, HistoryHeadSequence: headSequence,
		HistoryHeadSHA256: headSHA256, HistoryEventsChecked: verification.HistoryEventsChecked,
		ReceiptsChecked: verification.ReceiptsChecked, ApprovalsChecked: verification.ApprovalsChecked,
		TerminalAttemptsWithoutReceipt: verification.TerminalAttemptsWithoutReceipts,
		UnresolvedAttempts:             0, CheckedAt: checkedAt.Format(time.RFC3339Nano),
	}
	evidenceSHA256, err := digestJSON(material)
	if err != nil || !isSHA256Hex(evidenceSHA256) {
		return evaluation, ErrExecutionReceiptIntegrity
	}
	policy, ok := dispatchGateEvaluationPolicyFor(gateDurableReconciliation)
	if !ok {
		return evaluation, ErrDraftNotReady
	}
	evaluation = DispatchGateEvaluation{
		GateCode: gateDurableReconciliation, EvaluatorID: policy.evaluatorID,
		Outcome:     DispatchGateEvaluationQualified,
		Reason:      "The selected draft is bound to a verified, unquarantined ledger with no unresolved provider attempts.",
		Blocker:     "This fresh ledger observation does not clear UNKNOWN or qualify another execution gate.",
		EvaluatedAt: checkedAt, ExpiresAt: &expiresAt,
		Evidence: &DispatchGateEvidence{
			GateCode: gateDurableReconciliation, Type: policy.evidenceType,
			Label:          "Current clean-ledger verification",
			Summary:        "History and retained receipts verified; no unresolved attempt exists. The evidence reference is the actual ledger history head.",
			ReceiptID:      fmt.Sprintf("history-head-%d-%s", headSequence, headSHA256),
			EvidenceSHA256: evidenceSHA256, CheckedAt: &checkedAt,
		},
	}
	return evaluation, nil
}

func appendCurrentDurableReconciliationGateTx(ctx context.Context, tx *sql.Tx, operation storedOperation, now time.Time) error {
	evaluation, err := currentDurableReconciliationEvaluationTx(ctx, tx, operation, now)
	if err != nil || evaluation.Outcome != DispatchGateEvaluationQualified || evaluation.Evidence == nil {
		return ErrDraftNotReady
	}
	if _, err := appendDispatchGateEvaluationTx(ctx, tx, operation, evaluation); err != nil {
		return err
	}
	return nil
}
