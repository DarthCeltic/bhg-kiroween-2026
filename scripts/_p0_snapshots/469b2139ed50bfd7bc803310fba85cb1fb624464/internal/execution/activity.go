package execution

import (
	"context"
	"fmt"
	"strconv"
)

const OperationActivityLimit = 50

// OperationActivity is a redacted, read-only view of one local execution
// operation. It intentionally excludes canonical payloads, account identity,
// provider invoice identifiers, raw provider status, approval nonces, and
// other customer or credential data.
type OperationActivity struct {
	OperationID            string `json:"operation_id"`
	OperationType          string `json:"operation_type"`
	Environment            string `json:"environment"`
	CurrencyCode           string `json:"currency_code"`
	CurrencyExponent       int    `json:"currency_exponent"`
	TotalMinor             string `json:"total_minor"`
	AuthorizationStatus    string `json:"authorization_status"`
	ExecutionStatus        string `json:"execution_status"`
	SyntheticOnlyConfirmed bool   `json:"synthetic_only_confirmed"`
	PayloadSHA256          string `json:"payload_sha256"`
	CreatedAt              string `json:"created_at"`
	UpdatedAt              string `json:"updated_at"`
	ApprovalAt             string `json:"approval_at,omitempty"`
	ApprovalExpiresAt      string `json:"approval_expires_at,omitempty"`
	AttemptStatus          string `json:"attempt_status,omitempty"`
	AttemptStartedAt       string `json:"attempt_started_at,omitempty"`
	AttemptUpdatedAt       string `json:"attempt_updated_at,omitempty"`
	ObservationKind        string `json:"observation_kind,omitempty"`
	ObservationAt          string `json:"observation_at,omitempty"`
	ReceiptID              string `json:"receipt_id,omitempty"`
	ReceiptSHA256          string `json:"receipt_sha256,omitempty"`
	ReceiptAt              string `json:"receipt_at,omitempty"`
}

// ListOperationActivity returns at most OperationActivityLimit newest
// operations. It refuses to expose ledger state while startup recovery is
// quarantined, and it never changes ledger state.
func (l *Ledger) ListOperationActivity(ctx context.Context, limit int) ([]OperationActivity, error) {
	if l == nil || l.db == nil {
		return nil, ErrLedgerUnavailable
	}
	quarantined, err := l.RestoreQuarantined(ctx)
	if err != nil {
		return nil, fmt.Errorf("read execution activity quarantine state: %w", err)
	}
	if quarantined {
		return nil, ErrLedgerQuarantined
	}
	if limit <= 0 {
		limit = OperationActivityLimit
	}
	if limit > OperationActivityLimit {
		limit = OperationActivityLimit
	}

	rows, err := l.db.QueryContext(ctx, `
		SELECT operation.operation_id, operation.operation_type, operation.environment,
			operation.currency_code, operation.currency_exponent, operation.total_minor,
			operation.authorization_status, operation.execution_status, operation.synthetic_only_confirmed, operation.payload_sha256,
			operation.created_at, operation.updated_at,
			COALESCE((SELECT approval.approved_at FROM approvals AS approval
				WHERE approval.operation_id=operation.operation_id
				AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='approval' AND entity_id=approval.approval_id)
				ORDER BY approval.approved_at DESC, approval.approval_id DESC LIMIT 1), ''),
			COALESCE((SELECT approval.expires_at FROM approvals AS approval
				WHERE approval.operation_id=operation.operation_id
				AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='approval' AND entity_id=approval.approval_id)
				ORDER BY approval.approved_at DESC, approval.approval_id DESC LIMIT 1), ''),
			COALESCE(attempt.status, ''), COALESCE(attempt.started_at, ''), COALESCE(attempt.updated_at, ''),
			COALESCE((SELECT observation.observation_kind FROM provider_observations AS observation
				WHERE observation.attempt_id=attempt.attempt_id
				AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='observation' AND entity_id=observation.observation_id)
				ORDER BY COALESCE((SELECT MAX(history.sequence) FROM history_events AS history
					WHERE history.entity_id=observation.attempt_id
					AND history.detail_sha256=observation.response_sha256
					AND history.occurred_at=observation.observed_at
					AND ((observation.observation_kind='create_response' AND history.event_kind='provider.create_response_observed')
						OR (observation.observation_kind='readback' AND history.event_kind IN ('provider.readback_verified', 'provider.readback_mismatch'))
						OR (observation.observation_kind='search_result' AND history.event_kind IN ('provider.search_no_match', 'provider.search_single_match', 'provider.search_multiple_matches', 'provider.search_invalid_match')))), 0) DESC,
				observation.observed_at DESC, observation.observation_id DESC LIMIT 1), ''),
			COALESCE((SELECT observation.observed_at FROM provider_observations AS observation
				WHERE observation.attempt_id=attempt.attempt_id
				AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='observation' AND entity_id=observation.observation_id)
				ORDER BY COALESCE((SELECT MAX(history.sequence) FROM history_events AS history
					WHERE history.entity_id=observation.attempt_id
					AND history.detail_sha256=observation.response_sha256
					AND history.occurred_at=observation.observed_at
					AND ((observation.observation_kind='create_response' AND history.event_kind='provider.create_response_observed')
						OR (observation.observation_kind='readback' AND history.event_kind IN ('provider.readback_verified', 'provider.readback_mismatch'))
						OR (observation.observation_kind='search_result' AND history.event_kind IN ('provider.search_no_match', 'provider.search_single_match', 'provider.search_multiple_matches', 'provider.search_invalid_match')))), 0) DESC,
				observation.observed_at DESC, observation.observation_id DESC LIMIT 1), ''),
			COALESCE((SELECT receipt.receipt_id FROM receipts AS receipt
				WHERE receipt.attempt_id=attempt.attempt_id
				AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='receipt' AND entity_id=receipt.receipt_id)
				ORDER BY receipt.created_at DESC, receipt.receipt_id DESC LIMIT 1), ''),
			COALESCE((SELECT receipt.receipt_sha256 FROM receipts AS receipt
				WHERE receipt.attempt_id=attempt.attempt_id
				AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='receipt' AND entity_id=receipt.receipt_id)
				ORDER BY receipt.created_at DESC, receipt.receipt_id DESC LIMIT 1), ''),
			COALESCE((SELECT receipt.created_at FROM receipts AS receipt
				WHERE receipt.attempt_id=attempt.attempt_id
				AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='receipt' AND entity_id=receipt.receipt_id)
				ORDER BY receipt.created_at DESC, receipt.receipt_id DESC LIMIT 1), '')
		FROM operations AS operation
		LEFT JOIN execution_attempts AS attempt ON attempt.operation_id=operation.operation_id
			AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='attempt' AND entity_id=attempt.attempt_id)
		WHERE NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=operation.operation_id)
		ORDER BY operation.created_at DESC, operation.operation_id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query redacted execution activity: %w", err)
	}
	defer rows.Close()

	activity := make([]OperationActivity, 0, limit)
	for rows.Next() {
		var item OperationActivity
		var totalMinor int64
		var syntheticOnly int
		if err := rows.Scan(
			&item.OperationID, &item.OperationType, &item.Environment, &item.CurrencyCode,
			&item.CurrencyExponent, &totalMinor, &item.AuthorizationStatus, &item.ExecutionStatus,
			&syntheticOnly, &item.PayloadSHA256, &item.CreatedAt, &item.UpdatedAt, &item.ApprovalAt, &item.ApprovalExpiresAt,
			&item.AttemptStatus, &item.AttemptStartedAt, &item.AttemptUpdatedAt, &item.ObservationKind,
			&item.ObservationAt, &item.ReceiptID, &item.ReceiptSHA256, &item.ReceiptAt,
		); err != nil {
			return nil, fmt.Errorf("scan redacted execution activity: %w", err)
		}
		item.TotalMinor = strconv.FormatInt(totalMinor, 10)
		item.SyntheticOnlyConfirmed = syntheticOnly == 1
		activity = append(activity, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate redacted execution activity: %w", err)
	}
	return activity, nil
}

var _ interface {
	ListOperationActivity(context.Context, int) ([]OperationActivity, error)
} = (*Ledger)(nil)
