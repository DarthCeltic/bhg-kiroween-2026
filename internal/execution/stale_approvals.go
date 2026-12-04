package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const maxApprovedDraftFreshnessSweep = 256

// invalidateStaleApprovedDraftsTx runs after an evidence, source, or scope
// mutation while that mutation's immediate transaction is still open. This
// makes the approval state visible as revoked in the same committed snapshot
// that introduces the stale evidence. Dispatch repeats the checks independently.
func invalidateStaleApprovedDraftsTx(ctx context.Context, tx *sql.Tx) error {
	if tx == nil {
		return ErrLedgerUnavailable
	}
	rows, err := tx.QueryContext(ctx, `SELECT
		o.operation_id, o.operation_type, o.canonical_payload, o.payload_sha256, o.policy_id, o.policy_version,
		o.environment, o.account_identity, o.currency_code, o.currency_exponent, o.total_minor,
		o.authorization_status, o.execution_status, o.created_at,
		a.approval_id, a.operation_id, a.operation_type, a.environment, a.account_identity,
		a.payload_sha256, a.evidence_sha256, a.policy_id, a.policy_version, a.nonce_sha256, a.expires_at, a.approved_at,
		COALESCE(proof.action_sha256, ''), COALESCE(proof.challenge_id, ''),
		COALESCE(proof.credential_sha256, ''), COALESCE(proof.verified_at, ''),
		COALESCE(proof.challenge_expires_at, ''), COALESCE(proof.proof_sha256, '')
		FROM operations AS o
		JOIN approvals AS a ON a.approval_id=(
			SELECT latest.approval_id FROM approvals AS latest WHERE latest.operation_id=o.operation_id
			ORDER BY latest.approved_at DESC, latest.approval_id DESC LIMIT 1
		)
		LEFT JOIN approval_owner_action_proofs AS proof ON proof.approval_id=a.approval_id
		WHERE o.authorization_status='approved' AND o.execution_status='pending'
			AND NOT EXISTS (SELECT 1 FROM approval_consumptions AS consumed WHERE consumed.approval_id=a.approval_id)
		ORDER BY o.operation_id LIMIT ?`, maxApprovedDraftFreshnessSweep+1)
	if err != nil {
		return fmt.Errorf("list active approvals for evidence freshness check: %w", ErrLedgerUnavailable)
	}
	type candidate struct {
		operation storedOperation
		approval  storedApproval
	}
	candidates := make([]candidate, 0)
	for rows.Next() {
		var item candidate
		if err := rows.Scan(
			&item.operation.operationID, &item.operation.operationType, &item.operation.payload, &item.operation.payloadSHA256,
			&item.operation.policyID, &item.operation.policyVersion, &item.operation.environment, &item.operation.accountIdentity,
			&item.operation.currencyCode, &item.operation.currencyExponent, &item.operation.totalMinor,
			&item.operation.authorization, &item.operation.execution, &item.operation.createdAt,
			&item.approval.approvalID, &item.approval.operationID, &item.approval.operationType,
			&item.approval.environment, &item.approval.accountIdentity, &item.approval.payloadSHA256,
			&item.approval.evidenceSHA256, &item.approval.policyID, &item.approval.policyVersion,
			&item.approval.nonceSHA256, &item.approval.expiresAt, &item.approval.approvedAt,
			&item.approval.ownerActionSHA256, &item.approval.ownerChallengeID,
			&item.approval.ownerCredentialSHA256, &item.approval.ownerVerifiedAt,
			&item.approval.ownerChallengeExpiresAt, &item.approval.ownerProofSHA256); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read active approval for evidence freshness check: %w", ErrLedgerUnavailable)
		}
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate active approvals for evidence freshness check: %w", ErrLedgerUnavailable)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close active approval freshness rows: %w", ErrLedgerUnavailable)
	}
	if len(candidates) > maxApprovedDraftFreshnessSweep {
		return fmt.Errorf("active approval freshness sweep exceeds %d rows: %w", maxApprovedDraftFreshnessSweep, ErrDraftNotReady)
	}
	for _, item := range candidates {
		reason, err := staleApprovedDraftReason(ctx, tx, item.operation, item.approval)
		if err != nil {
			return fmt.Errorf("verify active draft approval against changed evidence: %w", err)
		}
		if reason == "" {
			continue
		}
		if err := invalidateStaleDraftApprovalTx(ctx, tx, item.operation, item.approval, reason); err != nil {
			return fmt.Errorf("invalidate stale approval during evidence mutation: %w", err)
		}
	}
	return nil
}

func staleApprovedDraftReason(ctx context.Context, tx *sql.Tx, operation storedOperation, approval storedApproval) (string, error) {
	if operation.operationID == "" || approval.approvalID == "" || approval.operationID != operation.operationID ||
		operation.authorization != "approved" || operation.execution != "pending" ||
		!verifyDraftReviewPayload(operation.payload, operation.payloadSHA256) || approval.payloadSHA256 != operation.payloadSHA256 {
		return "", ErrExecutionReceiptIntegrity
	}
	if err := validateApprovalOwnerActionProof(approval, operation, approval.evidenceSHA256); err != nil {
		return "", ErrExecutionReceiptIntegrity
	}
	invoiceDate, ok := invoiceDateFromPayload(operation.payload)
	if !ok {
		return "", ErrExecutionReceiptIntegrity
	}
	bindings, err := loadCurrentEvidence(ctx, tx, operation.operationID)
	if err != nil {
		if errors.Is(err, ErrDraftEvidenceStale) {
			return "assertion_retracted", nil
		}
		return "", err
	}
	if !evidenceCoversInvoiceDate(bindings, invoiceDate) {
		return "evidence_date_coverage_changed", nil
	}
	evidenceDigest, err := hashEvidenceBindings(bindings)
	if err != nil {
		return "", err
	}
	if evidenceDigest != approval.evidenceSHA256 {
		return "evidence_binding_changed", nil
	}
	if err := rejectConflictedOrSupersededEvidence(ctx, tx, operation.operationID, invoiceDate); err != nil {
		if errors.Is(err, ErrDraftEvidenceStale) {
			return staleDraftEvidenceReason(err), nil
		}
		return "", err
	}
	if err := requireDraftSourceFrontierClear(ctx, tx, bindings); err != nil {
		if errors.Is(err, ErrDraftEvidenceStale) {
			return staleDraftEvidenceReason(err), nil
		}
		return "", err
	}
	return "", nil
}
