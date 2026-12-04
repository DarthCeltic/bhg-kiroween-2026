package execution

import (
	"context"
	"database/sql"
	"fmt"
)

// OperationEvidenceDependencyLimit bounds the maximum number of operation
// references returned in one snapshot.
const OperationEvidenceDependencyLimit = 5000

// OperationEvidenceDependency is the minimum persisted reference needed to
// relate a changed source to a synthetic draft. It deliberately omits payload,
// account, recipient, amount, and source text.
type OperationEvidenceDependency struct {
	OperationID         string `json:"operation_id"`
	AuthorizationStatus string `json:"authorization_status"`
	ExecutionStatus     string `json:"execution_status"`
	AssertionID         string `json:"assertion_id"`
	AssertionVersion    int    `json:"assertion_version"`
	SourceID            string `json:"source_id"`
	SourceSHA256        string `json:"source_sha256"`
}

// OperationEvidenceDependencySnapshot returns bounded, read-only references
// from synthetic Sandbox invoice drafts. It verifies the retained history
// before exposing any references and fails closed when the ledger is
// unavailable, quarantined, or inconsistent.
type OperationEvidenceDependencySnapshot struct {
	References []OperationEvidenceDependency `json:"references"`
	Limit      int                           `json:"limit"`
	Truncated  bool                          `json:"truncated"`
	ReadOnly   bool                          `json:"read_only"`
}

// ListSyntheticOperationEvidenceDependencies returns bounded, read-only
// references for synthetic Sandbox invoice drafts after verifying ledger
// history and source/assertion bindings.
func (l *Ledger) ListSyntheticOperationEvidenceDependencies(ctx context.Context, limit int) (OperationEvidenceDependencySnapshot, error) {
	if l == nil || l.db == nil {
		return OperationEvidenceDependencySnapshot{}, ErrLedgerUnavailable
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return OperationEvidenceDependencySnapshot{}, err
	}
	if limit <= 0 {
		limit = OperationEvidenceDependencyLimit
	}
	if limit > OperationEvidenceDependencyLimit {
		limit = OperationEvidenceDependencyLimit
	}

	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return OperationEvidenceDependencySnapshot{}, fmt.Errorf("begin operation evidence dependency read: %w", ErrLedgerUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := verifyExecutionReceiptChainTx(ctx, tx); err != nil {
		return OperationEvidenceDependencySnapshot{}, fmt.Errorf("verify execution history before reading operation evidence dependencies: %w", err)
	}
	// A row omitted by the assertion/source joins or tombstone filters would
	// make an affected operation appear to have fewer dependencies. Check all
	// eligible drafts before applying the result bound, including drafts whose
	// every evidence row is missing or hidden.
	var incompleteEvidence int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM operations AS operation
		WHERE operation.operation_type='invoice.draft.create'
			AND operation.environment='sandbox'
			AND operation.synthetic_only_confirmed=1
			AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=operation.operation_id)
			AND (
				NOT EXISTS (SELECT 1 FROM operation_evidence WHERE operation_id=operation.operation_id)
				OR EXISTS (
					SELECT 1 FROM operation_evidence AS evidence
					LEFT JOIN assertions AS assertion ON assertion.assertion_id=evidence.assertion_id
						AND assertion.version=evidence.assertion_version
					LEFT JOIN sources AS source ON source.source_id=assertion.source_id
					WHERE evidence.operation_id=operation.operation_id
						AND (assertion.assertion_id IS NULL OR source.source_id IS NULL
							OR source.tombstoned_at IS NOT NULL
							OR EXISTS (SELECT 1 FROM tombstones WHERE entity_type='assertion' AND entity_id=assertion.assertion_id)
							OR EXISTS (SELECT 1 FROM tombstones WHERE entity_type='source' AND entity_id=source.source_id))
				)
			)
	)`).Scan(&incompleteEvidence); err != nil {
		return OperationEvidenceDependencySnapshot{}, fmt.Errorf("check synthetic draft evidence completeness: %w", ErrLedgerUnavailable)
	}
	if incompleteEvidence != 0 {
		return OperationEvidenceDependencySnapshot{}, ErrExecutionReceiptIntegrity
	}
	// The result bound may cut across operations. Verify every eligible
	// reservation before limiting references so a damaged older draft cannot
	// hide behind a newer page and make the impact read appear trustworthy.
	if err := verifyAllSyntheticDraftReservationEvidence(ctx, tx); err != nil {
		return OperationEvidenceDependencySnapshot{}, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT operation.operation_id, operation.authorization_status, operation.execution_status,
			operation_evidence.assertion_id, operation_evidence.assertion_version,
			assertion.source_id, assertion.source_sha256, source.sha256
		FROM operations AS operation
		JOIN operation_evidence ON operation_evidence.operation_id=operation.operation_id
		JOIN assertions AS assertion ON assertion.assertion_id=operation_evidence.assertion_id
			AND assertion.version=operation_evidence.assertion_version
		JOIN sources AS source ON source.source_id=assertion.source_id
		WHERE operation.operation_type='invoice.draft.create'
			AND operation.environment='sandbox'
			AND operation.synthetic_only_confirmed=1
			AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=operation.operation_id)
			AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='assertion' AND entity_id=assertion.assertion_id)
			AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='source' AND entity_id=source.source_id)
			AND source.tombstoned_at IS NULL
		ORDER BY operation.created_at DESC, operation.operation_id DESC, assertion.assertion_id
		LIMIT ?`, limit+1)
	if err != nil {
		return OperationEvidenceDependencySnapshot{}, fmt.Errorf("query operation evidence dependencies: %w", ErrLedgerUnavailable)
	}
	defer rows.Close()

	snapshot := OperationEvidenceDependencySnapshot{
		References: make([]OperationEvidenceDependency, 0, limit), Limit: limit, ReadOnly: true,
	}
	for rows.Next() {
		var reference OperationEvidenceDependency
		var assertionSourceSHA256, sourceSHA256 string
		if err := rows.Scan(&reference.OperationID, &reference.AuthorizationStatus, &reference.ExecutionStatus,
			&reference.AssertionID, &reference.AssertionVersion, &reference.SourceID, &assertionSourceSHA256, &sourceSHA256); err != nil {
			return OperationEvidenceDependencySnapshot{}, fmt.Errorf("scan operation evidence dependencies: %w", ErrLedgerUnavailable)
		}
		if assertionSourceSHA256 != sourceSHA256 {
			return OperationEvidenceDependencySnapshot{}, ErrExecutionReceiptIntegrity
		}
		reference.SourceSHA256 = sourceSHA256
		if len(snapshot.References) == limit {
			snapshot.Truncated = true
			break
		}
		snapshot.References = append(snapshot.References, reference)
	}
	if err := rows.Err(); err != nil {
		return OperationEvidenceDependencySnapshot{}, fmt.Errorf("iterate operation evidence dependencies: %w", ErrLedgerUnavailable)
	}
	if err := rows.Close(); err != nil {
		return OperationEvidenceDependencySnapshot{}, fmt.Errorf("close operation evidence dependency rows: %w", ErrLedgerUnavailable)
	}
	if err := tx.Commit(); err != nil {
		return OperationEvidenceDependencySnapshot{}, fmt.Errorf("finish operation evidence dependency read: %w", ErrLedgerUnavailable)
	}
	return snapshot, nil
}

func verifyAllSyntheticDraftReservationEvidence(ctx context.Context, tx *sql.Tx) error {
	const batchSize = 128
	lastID := ""
	for {
		rows, err := tx.QueryContext(ctx, `SELECT operation.operation_id FROM operations AS operation
			WHERE operation.operation_type='invoice.draft.create' AND operation.environment='sandbox'
				AND operation.synthetic_only_confirmed=1 AND operation.operation_id>?
				AND NOT EXISTS (SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=operation.operation_id)
			ORDER BY operation.operation_id LIMIT ?`, lastID, batchSize)
		if err != nil {
			return ErrLedgerUnavailable
		}
		// Close the cursor before checking each attestation. SQLCipher rejects
		// nested statements on the same transaction connection.
		operationIDs := make([]string, 0, batchSize)
		for rows.Next() {
			var operationID string
			if err := rows.Scan(&operationID); err != nil {
				_ = rows.Close()
				return ErrLedgerUnavailable
			}
			operationIDs = append(operationIDs, operationID)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return ErrLedgerUnavailable
		}
		if err := rows.Close(); err != nil {
			return ErrLedgerUnavailable
		}
		for _, operationID := range operationIDs {
			var payload []byte
			if err := tx.QueryRowContext(ctx, `SELECT canonical_payload FROM operations WHERE operation_id=?`, operationID).Scan(&payload); err != nil {
				return ErrLedgerUnavailable
			}
			if err := verifySyntheticDraftReservationAttestation(ctx, tx, operationID, payload); err != nil {
				return err
			}
		}
		if len(operationIDs) < batchSize {
			return nil
		}
		lastID = operationIDs[len(operationIDs)-1]
	}
}
