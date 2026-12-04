package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type dispatchGateReceipt struct {
	ReceiptID             string
	OperationID           string
	GateCode              string
	OperationType         string
	Environment           string
	AccountIdentitySHA256 string
	PayloadSHA256         string
	PolicyID              string
	PolicyVersion         int
	EvaluatorID           string
	Outcome               DispatchGateEvaluationOutcome
	ReasonSHA256          string
	EvidenceType          string
	EvidenceReceiptSHA256 string
	EvidenceSHA256        string
	EvidenceCheckedAt     string
	EvaluatedAt           string
	EvaluatedAtUnixNS     int64
	ExpiresAt             string
	ExpiresAtUnixNS       int64
	ReceiptSHA256         string
	HistorySequence       int64
}

type dispatchDecisionGateReceipt struct {
	GateCode       string `json:"gate_code"`
	GateReceiptID  string `json:"gate_receipt_id"`
	ReceiptSHA256  string `json:"receipt_sha256"`
	EvidenceSHA256 string `json:"evidence_sha256"`
}

type dispatchGateReceiptDigestMaterial struct {
	ReceiptID             string                        `json:"receipt_id"`
	OperationID           string                        `json:"operation_id"`
	GateCode              string                        `json:"gate_code"`
	OperationType         string                        `json:"operation_type"`
	Environment           string                        `json:"environment"`
	AccountIdentitySHA256 string                        `json:"account_identity_sha256"`
	PayloadSHA256         string                        `json:"payload_sha256"`
	PolicyID              string                        `json:"policy_id"`
	PolicyVersion         int                           `json:"policy_version"`
	EvaluatorID           string                        `json:"evaluator_id"`
	Outcome               DispatchGateEvaluationOutcome `json:"outcome"`
	ReasonSHA256          string                        `json:"reason_sha256"`
	EvidenceType          string                        `json:"evidence_type"`
	EvidenceReceiptSHA256 string                        `json:"evidence_receipt_sha256"`
	EvidenceSHA256        string                        `json:"evidence_sha256"`
	EvidenceCheckedAt     string                        `json:"evidence_checked_at"`
	EvaluatedAt           string                        `json:"evaluated_at"`
	EvaluatedAtUnixNS     int64                         `json:"evaluated_at_unix_ns"`
	ExpiresAt             string                        `json:"expires_at"`
	ExpiresAtUnixNS       int64                         `json:"expires_at_unix_ns"`
}

type dispatchGateRevocationDigestMaterial struct {
	RevocationID string `json:"revocation_id"`
	ReceiptID    string `json:"gate_receipt_id"`
	GateCode     string `json:"gate_code"`
	Reason       string `json:"reason"`
	Invalidated  string `json:"invalidated_at"`
	EvidenceSHA  string `json:"evidence_sha256"`
}

// appendDispatchGateEvaluationTx persists only a result produced by the
// gate-specific evaluator selected in code. It deliberately has no HTTP or
// user-payload caller. A receipt binds the exact immutable operation fields;
// qualified receipts always expire and later evaluations supersede earlier
// ones by hash-chain order.
func appendDispatchGateEvaluationTx(ctx context.Context, tx *sql.Tx, operation storedOperation, evaluation DispatchGateEvaluation) (dispatchGateReceipt, error) {
	if tx == nil || operation.operationID == "" || evaluation.GateCode == "" {
		return dispatchGateReceipt{}, ErrDraftNotReady
	}
	persistedOperation, err := loadOperation(ctx, tx, operation.operationID)
	if err != nil || persistedOperation.operationType != operation.operationType ||
		persistedOperation.environment != operation.environment || persistedOperation.accountIdentity != operation.accountIdentity ||
		persistedOperation.payloadSHA256 != operation.payloadSHA256 || persistedOperation.policyID != operation.policyID ||
		persistedOperation.policyVersion != operation.policyVersion {
		return dispatchGateReceipt{}, ErrDraftNotReady
	}
	payloadDigest := sha256.Sum256(persistedOperation.payload)
	if hex.EncodeToString(payloadDigest[:]) != persistedOperation.payloadSHA256 {
		return dispatchGateReceipt{}, ErrDraftNotReady
	}
	operation = persistedOperation
	policy, ok := dispatchGateEvaluationPolicyFor(evaluation.GateCode)
	if !ok || evaluation.EvaluatorID != policy.evaluatorID || evaluation.EvaluatedAt.IsZero() {
		return dispatchGateReceipt{}, ErrDraftNotReady
	}
	now := time.Now().UTC()
	evaluatedAt := evaluation.EvaluatedAt.UTC()
	if evaluatedAt.After(now) {
		return dispatchGateReceipt{}, ErrDraftNotReady
	}
	if evaluation.Outcome != DispatchGateEvaluationQualified && evaluation.Outcome != DispatchGateEvaluationMissing &&
		evaluation.Outcome != DispatchGateEvaluationStale && evaluation.Outcome != DispatchGateEvaluationContradictory &&
		evaluation.Outcome != DispatchGateEvaluationUnavailable {
		return dispatchGateReceipt{}, ErrDraftNotReady
	}
	if evaluation.Reason == "" && evaluation.Blocker == "" {
		return dispatchGateReceipt{}, ErrDraftNotReady
	}
	reasonDigest := sha256.Sum256([]byte(evaluation.Reason + "\n" + evaluation.Blocker))
	receiptID, err := newExecutionID("dgr")
	if err != nil {
		return dispatchGateReceipt{}, ErrLedgerUnavailable
	}
	accountDigest := sha256.Sum256([]byte(operation.accountIdentity))
	receipt := dispatchGateReceipt{
		ReceiptID: receiptID, OperationID: operation.operationID, GateCode: evaluation.GateCode,
		OperationType: operation.operationType, Environment: operation.environment,
		AccountIdentitySHA256: hex.EncodeToString(accountDigest[:]), PayloadSHA256: operation.payloadSHA256,
		PolicyID: operation.policyID, PolicyVersion: operation.policyVersion, EvaluatorID: evaluation.EvaluatorID,
		Outcome: evaluation.Outcome, ReasonSHA256: hex.EncodeToString(reasonDigest[:]), EvidenceType: policy.evidenceType,
		EvaluatedAt: evaluatedAt.Format(time.RFC3339Nano), EvaluatedAtUnixNS: evaluatedAt.UnixNano(),
	}
	if evaluation.ExpiresAt != nil {
		expiresAt := evaluation.ExpiresAt.UTC()
		if expiresAt.Before(evaluatedAt) {
			return dispatchGateReceipt{}, ErrDraftNotReady
		}
		receipt.ExpiresAt = expiresAt.Format(time.RFC3339Nano)
		receipt.ExpiresAtUnixNS = expiresAt.UnixNano()
	}
	if evaluation.Evidence != nil {
		evidence := *evaluation.Evidence
		if evidence.GateCode != evaluation.GateCode || evidence.Type != policy.evidenceType || evidence.ReceiptID == "" ||
			!isSHA256Hex(evidence.EvidenceSHA256) || evidence.CheckedAt == nil || evidence.CheckedAt.IsZero() ||
			evidence.CheckedAt.After(evaluatedAt) || evidence.CheckedAt.After(now) {
			return dispatchGateReceipt{}, ErrDraftNotReady
		}
		receipt.EvidenceType = evidence.Type
		evidenceReceiptDigest := sha256.Sum256([]byte(evidence.ReceiptID))
		receipt.EvidenceReceiptSHA256 = hex.EncodeToString(evidenceReceiptDigest[:])
		receipt.EvidenceSHA256 = evidence.EvidenceSHA256
		receipt.EvidenceCheckedAt = evidence.CheckedAt.UTC().Format(time.RFC3339Nano)
	}
	if evaluation.Outcome == DispatchGateEvaluationQualified {
		if evaluation.ExpiresAt == nil || !now.Before(evaluation.ExpiresAt.UTC()) || !isSHA256Hex(receipt.EvidenceReceiptSHA256) {
			return dispatchGateReceipt{}, ErrDraftNotReady
		}
		gate := DispatchGate{Code: evaluation.GateCode}
		if !ApplyDispatchGateEvaluation(&gate, evaluation, now) {
			return dispatchGateReceipt{}, ErrDraftNotReady
		}
	}
	receipt.ReceiptSHA256, err = hashDispatchGateReceipt(receipt)
	if err != nil {
		return dispatchGateReceipt{}, ErrDraftNotReady
	}
	sequence, err := appendLedgerHistory(ctx, tx, "dispatch_gate.evaluated", receipt.ReceiptID,
		receipt.ReceiptSHA256, receipt.EvaluatedAt)
	if err != nil {
		return dispatchGateReceipt{}, fmt.Errorf("append dispatch gate evaluation history: %w", ErrLedgerUnavailable)
	}
	receipt.HistorySequence = sequence
	_, err = tx.ExecContext(ctx, `INSERT INTO dispatch_gate_receipts(
		gate_receipt_id, operation_id, gate_code, operation_type, environment, account_identity_sha256,
		payload_sha256, policy_id, policy_version, evaluator_id, outcome, reason_sha256, evidence_type,
		evidence_receipt_sha256, evidence_sha256, evidence_checked_at, evaluated_at, evaluated_at_unix_ns,
		expires_at, expires_at_unix_ns, receipt_sha256, history_sequence
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		receipt.ReceiptID, receipt.OperationID, receipt.GateCode, receipt.OperationType, receipt.Environment,
		receipt.AccountIdentitySHA256, receipt.PayloadSHA256, receipt.PolicyID, receipt.PolicyVersion,
		receipt.EvaluatorID, receipt.Outcome, receipt.ReasonSHA256, receipt.EvidenceType,
		receipt.EvidenceReceiptSHA256, receipt.EvidenceSHA256, receipt.EvidenceCheckedAt, receipt.EvaluatedAt,
		receipt.EvaluatedAtUnixNS, receipt.ExpiresAt, receipt.ExpiresAtUnixNS, receipt.ReceiptSHA256, receipt.HistorySequence)
	if err != nil {
		return dispatchGateReceipt{}, fmt.Errorf("append immutable dispatch gate receipt: %w", ErrDraftNotReady)
	}
	gateStatus := "blocked"
	evidenceSHA := ""
	if evaluation.Outcome == DispatchGateEvaluationQualified {
		gateStatus = "passed"
		evidenceSHA = receipt.EvidenceSHA256
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO operation_gate_state(operation_id, gate_code, gate_status, evidence_sha256, checked_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(operation_id, gate_code) DO UPDATE SET gate_status=excluded.gate_status,
			evidence_sha256=excluded.evidence_sha256, checked_at=excluded.checked_at`,
		operation.operationID, evaluation.GateCode, gateStatus, evidenceSHA, receipt.EvaluatedAt); err != nil {
		return dispatchGateReceipt{}, fmt.Errorf("update dispatch gate projection from immutable receipt: %w", ErrDraftNotReady)
	}
	return receipt, nil
}

func hashDispatchGateReceipt(receipt dispatchGateReceipt) (string, error) {
	material := dispatchGateReceiptDigestMaterial{
		ReceiptID: receipt.ReceiptID, OperationID: receipt.OperationID, GateCode: receipt.GateCode,
		OperationType: receipt.OperationType, Environment: receipt.Environment,
		AccountIdentitySHA256: receipt.AccountIdentitySHA256, PayloadSHA256: receipt.PayloadSHA256,
		PolicyID: receipt.PolicyID, PolicyVersion: receipt.PolicyVersion, EvaluatorID: receipt.EvaluatorID,
		Outcome: receipt.Outcome, ReasonSHA256: receipt.ReasonSHA256, EvidenceType: receipt.EvidenceType,
		EvidenceReceiptSHA256: receipt.EvidenceReceiptSHA256, EvidenceSHA256: receipt.EvidenceSHA256,
		EvidenceCheckedAt: receipt.EvidenceCheckedAt, EvaluatedAt: receipt.EvaluatedAt,
		EvaluatedAtUnixNS: receipt.EvaluatedAtUnixNS, ExpiresAt: receipt.ExpiresAt, ExpiresAtUnixNS: receipt.ExpiresAtUnixNS,
	}
	encoded, err := json.Marshal(material)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func loadCurrentDispatchGateReceiptsTx(ctx context.Context, tx *sql.Tx, operation storedOperation, approvalID string) ([]dispatchDecisionGateReceipt, error) {
	if tx == nil {
		return nil, ErrDraftNotReady
	}
	now := time.Now().UTC()
	result := make([]dispatchDecisionGateReceipt, 0, len(requiredDispatchGates))
	for _, gateCode := range requiredDispatchGates {
		var receipt dispatchGateReceipt
		err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id, operation_id, gate_code, operation_type, environment,
			account_identity_sha256, payload_sha256, policy_id, policy_version, evaluator_id, outcome, reason_sha256,
			evidence_type, evidence_receipt_sha256, evidence_sha256, evidence_checked_at, evaluated_at, evaluated_at_unix_ns,
			expires_at, expires_at_unix_ns, receipt_sha256, history_sequence
			FROM dispatch_gate_receipts WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`,
			operation.operationID, gateCode).Scan(
			&receipt.ReceiptID, &receipt.OperationID, &receipt.GateCode, &receipt.OperationType, &receipt.Environment,
			&receipt.AccountIdentitySHA256, &receipt.PayloadSHA256, &receipt.PolicyID, &receipt.PolicyVersion,
			&receipt.EvaluatorID, &receipt.Outcome, &receipt.ReasonSHA256, &receipt.EvidenceType,
			&receipt.EvidenceReceiptSHA256, &receipt.EvidenceSHA256, &receipt.EvidenceCheckedAt, &receipt.EvaluatedAt,
			&receipt.EvaluatedAtUnixNS, &receipt.ExpiresAt, &receipt.ExpiresAtUnixNS,
			&receipt.ReceiptSHA256, &receipt.HistorySequence)
		if err != nil {
			return nil, ErrDraftNotReady
		}
		policy, ok := dispatchGateEvaluationPolicyFor(gateCode)
		accountDigest := sha256.Sum256([]byte(operation.accountIdentity))
		if !ok || receipt.GateCode != gateCode || receipt.OperationID != operation.operationID ||
			receipt.OperationType != operation.operationType || receipt.Environment != operation.environment ||
			receipt.AccountIdentitySHA256 != hex.EncodeToString(accountDigest[:]) || receipt.PayloadSHA256 != operation.payloadSHA256 ||
			receipt.PolicyID != operation.policyID || receipt.PolicyVersion != operation.policyVersion ||
			receipt.EvaluatorID != policy.evaluatorID || receipt.EvidenceType != policy.evidenceType ||
			receipt.Outcome != DispatchGateEvaluationQualified || !isSHA256Hex(receipt.EvidenceSHA256) ||
			!isSHA256Hex(receipt.EvidenceReceiptSHA256) || receipt.ReceiptSHA256 != mustHashDispatchGateReceipt(receipt) {
			return nil, ErrDraftNotReady
		}
		if gateCode == gateApproverAuthority || gateCode == gateExactActionApproved {
			approvalDigest := sha256.Sum256([]byte(approvalID))
			if approvalID == "" || receipt.EvidenceReceiptSHA256 != hex.EncodeToString(approvalDigest[:]) {
				return nil, ErrDraftNotReady
			}
		}
		evaluatedAt, evalErr := time.Parse(time.RFC3339Nano, receipt.EvaluatedAt)
		expiresAt, expiryErr := time.Parse(time.RFC3339Nano, receipt.ExpiresAt)
		checkedAt, checkedErr := time.Parse(time.RFC3339Nano, receipt.EvidenceCheckedAt)
		if evalErr != nil || expiryErr != nil || checkedErr != nil || evaluatedAt.After(now) ||
			evaluatedAt.UnixNano() != receipt.EvaluatedAtUnixNS || expiresAt.UnixNano() != receipt.ExpiresAtUnixNS ||
			checkedAt.After(evaluatedAt) || !now.Before(expiresAt) || !expiresAt.After(evaluatedAt) {
			return nil, ErrDraftNotReady
		}
		if err := verifyDispatchGateReceiptHistoryTx(ctx, tx, receipt); err != nil {
			return nil, err
		}
		var revoked int
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM dispatch_gate_receipt_revocations WHERE gate_receipt_id=?)`, receipt.ReceiptID).Scan(&revoked); err != nil || revoked != 0 {
			return nil, ErrDraftNotReady
		}
		var gateStatus, gateEvidence, gateCheckedAt string
		if err := tx.QueryRowContext(ctx, `SELECT gate_status, evidence_sha256, checked_at FROM operation_gate_state WHERE operation_id=? AND gate_code=?`,
			receipt.OperationID, receipt.GateCode).Scan(&gateStatus, &gateEvidence, &gateCheckedAt); err != nil ||
			gateStatus != "passed" || gateEvidence != receipt.EvidenceSHA256 || gateCheckedAt != receipt.EvaluatedAt {
			return nil, ErrDraftNotReady
		}
		result = append(result, dispatchDecisionGateReceipt{
			GateCode: receipt.GateCode, GateReceiptID: receipt.ReceiptID,
			ReceiptSHA256: receipt.ReceiptSHA256, EvidenceSHA256: receipt.EvidenceSHA256,
		})
	}
	return result, nil
}

func mustHashDispatchGateReceipt(receipt dispatchGateReceipt) string {
	digest, err := hashDispatchGateReceipt(receipt)
	if err != nil {
		return ""
	}
	return digest
}

func verifyDispatchGateReceiptHistoryTx(ctx context.Context, tx *sql.Tx, receipt dispatchGateReceipt) error {
	var eventKind, entityID, detailSHA, occurredAt, previousHash, eventHash string
	if err := tx.QueryRowContext(ctx, `SELECT event_kind, entity_id, detail_sha256, occurred_at, previous_hash, hash
		FROM history_events WHERE sequence=?`, receipt.HistorySequence).
		Scan(&eventKind, &entityID, &detailSHA, &occurredAt, &previousHash, &eventHash); err != nil {
		return ErrDraftNotReady
	}
	if eventKind != "dispatch_gate.evaluated" || entityID != receipt.ReceiptID || detailSHA != receipt.ReceiptSHA256 ||
		occurredAt != receipt.EvaluatedAt || computeHistoryHash(receipt.HistorySequence, eventKind, entityID, detailSHA, occurredAt, previousHash) != eventHash {
		return ErrDraftNotReady
	}
	return nil
}

func hashDispatchDecisionGateSet(receipts []dispatchDecisionGateReceipt) (string, error) {
	if len(receipts) != len(requiredDispatchGates) {
		return "", ErrDraftNotReady
	}
	ordered := make([]dispatchDecisionGateReceipt, 0, len(requiredDispatchGates))
	for _, gateCode := range requiredDispatchGates {
		found := false
		for _, receipt := range receipts {
			if receipt.GateCode == gateCode {
				ordered = append(ordered, receipt)
				found = true
				break
			}
		}
		if !found {
			return "", ErrDraftNotReady
		}
	}
	encoded, err := json.Marshal(ordered)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func revokeDispatchGateReceiptTx(ctx context.Context, tx *sql.Tx, receiptID, reason, evidenceSHA string, at time.Time) error {
	if tx == nil || receiptID == "" || !isSHA256Hex(evidenceSHA) || at.IsZero() {
		return ErrDraftNotReady
	}
	var gateCode string
	err := tx.QueryRowContext(ctx, `SELECT gate_code FROM dispatch_gate_receipts WHERE gate_receipt_id=?`, receiptID).Scan(&gateCode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return ErrLedgerUnavailable
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM dispatch_gate_receipt_revocations WHERE gate_receipt_id=?)`, receiptID).Scan(&exists); err != nil {
		return ErrLedgerUnavailable
	}
	if exists != 0 {
		return nil
	}
	allowed := map[string]bool{
		"stale_approval": true, "owner_revoked": true, "provider_permission_revoked": true,
		"capability_revoked": true, "evidence_stale": true, "integrity_failure": true, "superseded": true,
	}
	if !allowed[reason] {
		return ErrDraftNotReady
	}
	revocationID, err := newExecutionID("dgrv")
	if err != nil {
		return ErrLedgerUnavailable
	}
	invalidatedAt := at.UTC().Format(time.RFC3339Nano)
	material, err := json.Marshal(dispatchGateRevocationDigestMaterial{
		RevocationID: revocationID, ReceiptID: receiptID, GateCode: gateCode, Reason: reason,
		Invalidated: invalidatedAt, EvidenceSHA: evidenceSHA,
	})
	if err != nil {
		return ErrLedgerUnavailable
	}
	detail := sha256.Sum256(material)
	detailSHA := hex.EncodeToString(detail[:])
	sequence, err := appendLedgerHistory(ctx, tx, "dispatch_gate.revoked", revocationID, detailSHA, invalidatedAt)
	if err != nil {
		return ErrLedgerUnavailable
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO dispatch_gate_receipt_revocations(
		revocation_id, gate_receipt_id, gate_code, reason, invalidated_at, evidence_sha256, history_sequence
	) VALUES (?, ?, ?, ?, ?, ?, ?)`, revocationID, receiptID, gateCode, reason, invalidatedAt, evidenceSHA, sequence); err != nil {
		return ErrDraftNotReady
	}
	return nil
}

func revokeLatestDispatchGateReceiptTx(ctx context.Context, tx *sql.Tx, operationID, gateCode, reason, evidenceSHA string, at time.Time) error {
	var receiptID string
	err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id FROM dispatch_gate_receipts
		WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`, operationID, gateCode).Scan(&receiptID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return ErrLedgerUnavailable
	}
	return revokeDispatchGateReceiptTx(ctx, tx, receiptID, reason, evidenceSHA, at)
}
