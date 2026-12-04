package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ApplyExactActionApprovalGate evaluates the durable owner proof for one
// synthetic draft operation and applies it only to that operation's
// exact-action gate. The caller must select the operation on the trusted
// execution plane; this method accepts no renderer-supplied evaluation or
// evidence. It does not qualify any other gate or enable provider writes.
func (l *Ledger) ApplyExactActionApprovalGate(
	ctx context.Context,
	operationID string,
	now time.Time,
	gate *DispatchGate,
) bool {
	if gate == nil || gate.Code != gateExactActionApproved {
		return false
	}
	evaluation := l.evaluateExactActionApprovalGate(ctx, operationID, now)
	return ApplyDispatchGateEvaluation(gate, evaluation, now)
}

func (l *Ledger) evaluateExactActionApprovalGate(
	ctx context.Context,
	operationID string,
	now time.Time,
) DispatchGateEvaluation {
	evaluation := DispatchGateEvaluation{
		GateCode:    gateExactActionApproved,
		EvaluatorID: "bhg_exact_action_approval_v1",
		Outcome:     DispatchGateEvaluationUnavailable,
		Reason:      "The exact-action approval evaluator is unavailable.",
		Blocker:     "Re-read the selected operation through the trusted execution ledger.",
		EvaluatedAt: now.UTC(),
	}
	if now.IsZero() || !operationIDPattern.MatchString(operationID) {
		evaluation.Outcome = DispatchGateEvaluationMissing
		evaluation.Reason = "The selected synthetic operation is missing or invalid."
		evaluation.Blocker = "Select one existing synthetic invoice-draft operation with a valid opaque operation ID."
		return evaluation
	}
	if l == nil || l.db == nil {
		evaluation.Blocker = "The execution ledger is unavailable; no owner approval can be considered current."
		return evaluation
	}

	readiness, err := l.readExactActionApprovalReadinessAt(ctx, operationID, now)
	if err != nil {
		return exactActionApprovalGateFailure(evaluation, err)
	}
	if readiness.OperationID != operationID || !readiness.ReadOnly || readiness.ProviderWritesEnabled {
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The exact-action readiness result contradicts the selected operation or read-only boundary."
		evaluation.Blocker = "Re-read the exact operation from one verified execution-ledger snapshot."
		return evaluation
	}
	if readiness.Status != "current" {
		return exactActionApprovalGateStatus(evaluation, readiness)
	}
	if !exactActionApprovalReadinessIsCurrent(readiness, operationID, now) {
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The exact-action approval readiness record is incomplete or internally inconsistent."
		evaluation.Blocker = "Require a current, proof-verified, unconsumed approval with a valid expiry for this exact operation."
		return evaluation
	}

	evidenceSHA256, err := l.readExactActionApprovalEnvelopeDigest(ctx, operationID, readiness.ApprovalID)
	if err != nil {
		return exactActionApprovalGateFailure(evaluation, err)
	}
	// Re-read after loading the retained envelope digest so an approval that
	// changed or became stale during the lookup cannot qualify this result.
	current, err := l.readExactActionApprovalReadinessAt(ctx, operationID, now)
	if err != nil {
		return exactActionApprovalGateFailure(evaluation, err)
	}
	if !exactActionApprovalReadinessRecheckMatches(readiness, current, operationID, now) {
		evaluation.Outcome = DispatchGateEvaluationStale
		evaluation.Reason = "The exact-action approval changed while its retained evidence was being evaluated."
		evaluation.Blocker = "Refresh the operation and obtain a new exact owner review before relying on its approval."
		return evaluation
	}

	evaluation.Outcome = DispatchGateEvaluationQualified
	evaluation.Reason = "A current verified owner proof is bound to this exact synthetic operation; the other five gates remain independent."
	evaluation.Blocker = "This exact-action gate alone does not authorize provider dispatch."
	evaluation.ExpiresAt = cloneTime(current.ExpiresAt)
	evaluation.Evidence = &DispatchGateEvidence{
		GateCode:       gateExactActionApproved,
		Type:           "bhg_exact_action_approval",
		Label:          "Exact-action owner approval",
		Summary:        fmt.Sprintf("Verified owner proof for exact synthetic operation %s; provider permission remains separate.", operationID),
		ReceiptID:      current.ApprovalID,
		EvidenceSHA256: evidenceSHA256,
		CheckedAt:      timePointer(current.ApprovedAt.UTC()),
	}
	return evaluation
}

func exactActionApprovalReadinessIsCurrent(
	readiness ExactActionApprovalReadiness,
	operationID string,
	now time.Time,
) bool {
	if now.IsZero() || readiness.OperationID != operationID || readiness.Status != "current" ||
		!readiness.Current || !readiness.OwnerProofVerified || !readiness.ReadOnly || readiness.ProviderWritesEnabled ||
		readiness.ApprovalID == "" || readiness.CheckedAt.IsZero() || !readiness.CheckedAt.Equal(now.UTC()) ||
		readiness.ApprovedAt == nil || readiness.ExpiresAt == nil ||
		readiness.ApprovedAt.IsZero() || readiness.ExpiresAt.IsZero() ||
		readiness.ApprovedAt.After(readiness.CheckedAt) || !readiness.ExpiresAt.After(*readiness.ApprovedAt) ||
		!readiness.CheckedAt.Before(*readiness.ExpiresAt) || !now.Before(*readiness.ExpiresAt) || len(readiness.Blockers) != 0 {
		return false
	}
	return true
}

// exactActionApprovalReadinessRecheckMatches is the final post-digest guard.
// Keeping it pure lets the race boundary be tested with a synthetic changed
// second read without requiring an unreliable concurrent database mutation.
func exactActionApprovalReadinessRecheckMatches(
	initial ExactActionApprovalReadiness,
	current ExactActionApprovalReadiness,
	operationID string,
	now time.Time,
) bool {
	return exactActionApprovalReadinessIsCurrent(initial, operationID, now) &&
		exactActionApprovalReadinessIsCurrent(current, operationID, now) &&
		initial.ApprovalID == current.ApprovalID &&
		initial.OperationID == current.OperationID &&
		initial.CheckedAt.Equal(current.CheckedAt) &&
		initial.ApprovedAt.Equal(*current.ApprovedAt) &&
		initial.ExpiresAt.Equal(*current.ExpiresAt)
}

func exactActionApprovalGateStatus(
	evaluation DispatchGateEvaluation,
	readiness ExactActionApprovalReadiness,
) DispatchGateEvaluation {
	blocker := strings.Join(readiness.Blockers, " ")
	if blocker == "" {
		blocker = "Refresh the selected operation's exact owner-approval status from the execution ledger."
	}
	evaluation.Blocker = blocker
	switch readiness.Status {
	case "missing":
		evaluation.Outcome = DispatchGateEvaluationMissing
		evaluation.Reason = "No current exact-action owner approval exists for this operation."
	case "stale", "expired":
		evaluation.Outcome = DispatchGateEvaluationStale
		evaluation.Reason = "The exact-action approval is stale or expired and cannot qualify this operation."
	case "revoked", "consumed", "mismatched":
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The exact-action approval is revoked, consumed, or mismatched and cannot be reused."
	default:
		evaluation.Outcome = DispatchGateEvaluationUnavailable
		evaluation.Reason = "The exact-action approval could not be independently verified from the current ledger."
	}
	return evaluation
}

func exactActionApprovalGateFailure(evaluation DispatchGateEvaluation, err error) DispatchGateEvaluation {
	switch {
	case errors.Is(err, ErrDraftNotReady):
		evaluation.Outcome = DispatchGateEvaluationMissing
		evaluation.Reason = "The selected synthetic draft operation or its approval is missing."
		evaluation.Blocker = "Select an existing synthetic invoice-draft operation with a retained exact owner approval."
	case errors.Is(err, ErrExecutionReceiptIntegrity):
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The exact-action owner proof or retained history is contradictory."
		evaluation.Blocker = "Repair the ledger through its supported recovery workflow, then review the exact operation again."
	default:
		evaluation.Outcome = DispatchGateEvaluationUnavailable
		evaluation.Reason = "The exact-action approval could not be read from the execution ledger."
		evaluation.Blocker = "Restore a healthy, verified execution ledger before evaluating exact approval."
	}
	return evaluation
}

func (l *Ledger) readExactActionApprovalEnvelopeDigest(
	ctx context.Context,
	operationID string,
	approvalID string,
) (string, error) {
	if l == nil || l.db == nil || !operationIDPattern.MatchString(operationID) || approvalID == "" {
		return "", ErrDraftNotReady
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return "", err
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	verification, err := verifyExecutionReceiptChainTx(ctx, tx)
	if err != nil {
		return "", err
	}
	if !verification.Verified {
		return "", ErrExecutionReceiptIntegrity
	}
	op, err := loadOperation(ctx, tx, operationID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrDraftNotReady
	}
	if err != nil {
		return "", ErrLedgerUnavailable
	}
	if op.operationType != "invoice.draft.create" || op.environment != "sandbox" {
		return "", ErrDraftNotReady
	}
	approval, found, tombstoned, err := loadLatestApprovalForOperation(ctx, tx, operationID)
	if err != nil {
		return "", err
	}
	if !found || tombstoned || approval.approvalID != approvalID || approval.operationID != operationID {
		return "", ErrExecutionReceiptIntegrity
	}
	if err := verifyOperationExactApprovalGate(ctx, tx, operationID, approval); err != nil {
		return "", ErrExecutionReceiptIntegrity
	}
	digest, err := hashApprovalEnvelope(approval)
	if err != nil || !isSHA256Hex(digest) {
		return "", ErrExecutionReceiptIntegrity
	}
	return digest, nil
}
