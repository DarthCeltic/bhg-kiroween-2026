package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

var ErrExecutionReceiptIntegrity = errors.New("execution receipt integrity check failed")

type ExecutionReceiptVerification struct {
	Verified                                bool `json:"verified"`
	ReceiptsChecked                         int  `json:"receipts_checked"`
	HistoryEventsChecked                    int  `json:"history_events_checked"`
	SourceScopeClassificationsChecked       int  `json:"source_scope_classifications_checked"`
	SourceScopeProofReceiptsChecked         int  `json:"source_scope_proof_receipts_checked"`
	SourceScopeProofInvalidationsChecked    int  `json:"source_scope_proof_invalidations_checked"`
	SyntheticSessionSourcesChecked          int  `json:"synthetic_session_sources_checked"`
	SyntheticSessionAssertionsChecked       int  `json:"synthetic_session_assertions_checked"`
	SourceExtractionEventsChecked           int  `json:"source_extraction_events_checked"`
	PayPalDraftCapabilityGrantsChecked      int  `json:"paypal_draft_capability_grants_checked"`
	PayPalDraftCapabilityRevocationsChecked int  `json:"paypal_draft_capability_revocations_checked"`
	ApprovalsChecked                        int  `json:"approvals_checked"`
	TerminalAttemptsWithoutReceipts         int  `json:"terminal_attempts_without_receipts"`
}

type executionReceiptMaterial struct {
	Domain        string `json:"domain"`
	Version       int    `json:"version"`
	AttemptID     string `json:"attempt_id"`
	OperationID   string `json:"operation_id"`
	OperationType string `json:"operation_type"`
	Environment   string `json:"environment"`
	PayloadSHA256 string `json:"payload_sha256"`
	Status        string `json:"status"`
	TerminalHash  string `json:"terminal_history_hash"`
}

type executionReceiptHashMaterial struct {
	Domain          string `json:"domain"`
	ReceiptID       string `json:"receipt_id"`
	AttemptID       string `json:"attempt_id"`
	HistorySequence int64  `json:"history_sequence"`
	ReceiptSHA256   string `json:"receipt_sha256"`
	PreviousHash    string `json:"previous_hash"`
	CreatedAt       string `json:"created_at"`
}

// createExecutionReceipt adds a redacted, hash-linked receipt to the same
// transaction that records a terminal attempt outcome. Its digest binds the
// frozen payload digest and the terminal event hash, not provider content.
func createExecutionReceipt(ctx context.Context, tx *sql.Tx, dispatch frozenDraftDispatch, status string, terminalSequence int64, createdAt string) error {
	if tx == nil || terminalSequence <= 0 || createdAt == "" || !receiptStatusHasTerminalEvent(status) {
		return ErrExecutionReceiptIntegrity
	}
	var operationType, environment, payloadSHA, operationStatus, attemptStatus, operationID string
	if err := tx.QueryRowContext(ctx, `
		SELECT operation.operation_type, operation.environment, operation.payload_sha256,
		       operation.execution_status, attempt.status, attempt.operation_id
		FROM operations AS operation
		JOIN execution_attempts AS attempt ON attempt.operation_id=operation.operation_id
		WHERE operation.operation_id=? AND attempt.attempt_id=?`, dispatch.OperationID, dispatch.AttemptID).
		Scan(&operationType, &environment, &payloadSHA, &operationStatus, &attemptStatus, &operationID); err != nil {
		return ErrExecutionReceiptIntegrity
	}
	if operationID != dispatch.OperationID || operationStatus != status || attemptStatus != status || !isSHA256Hex(payloadSHA) {
		return ErrExecutionReceiptIntegrity
	}
	var terminalKind, terminalEntity, terminalHash, terminalAt string
	if err := tx.QueryRowContext(ctx, `SELECT event_kind, entity_id, hash, occurred_at FROM history_events WHERE sequence=?`, terminalSequence).
		Scan(&terminalKind, &terminalEntity, &terminalHash, &terminalAt); err != nil {
		return ErrExecutionReceiptIntegrity
	}
	if terminalEntity != dispatch.AttemptID || terminalAt != createdAt || !isSHA256Hex(terminalHash) || !terminalEventMatchesStatus(terminalKind, status) {
		return ErrExecutionReceiptIntegrity
	}
	material := executionReceiptMaterial{
		Domain: "bhg.execution.receipt", Version: 1, AttemptID: dispatch.AttemptID,
		OperationID: operationID, OperationType: operationType, Environment: environment,
		PayloadSHA256: payloadSHA, Status: status, TerminalHash: terminalHash,
	}
	receiptDigest, err := digestJSON(material)
	if err != nil {
		return ErrExecutionReceiptIntegrity
	}
	previousHash := ""
	err = tx.QueryRowContext(ctx, `SELECT hash FROM receipts ORDER BY history_sequence DESC LIMIT 1`).Scan(&previousHash)
	if (err != nil && !errors.Is(err, sql.ErrNoRows)) || (previousHash != "" && !isSHA256Hex(previousHash)) {
		return ErrExecutionReceiptIntegrity
	}
	receiptID, err := newExecutionID("rcp")
	if err != nil {
		return ErrExecutionReceiptIntegrity
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "attempt.receipt_created", dispatch.AttemptID, receiptDigest, createdAt)
	if err != nil {
		return ErrExecutionReceiptIntegrity
	}
	receiptHash, err := digestJSON(executionReceiptHashMaterial{
		Domain: "bhg.execution.receipt.hash", ReceiptID: receiptID, AttemptID: dispatch.AttemptID,
		HistorySequence: historySequence, ReceiptSHA256: receiptDigest,
		PreviousHash: previousHash, CreatedAt: createdAt,
	})
	if err != nil {
		return ErrExecutionReceiptIntegrity
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO receipts(
		receipt_id, attempt_id, history_sequence, receipt_sha256, previous_hash, hash, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?)`, receiptID, dispatch.AttemptID, historySequence, receiptDigest, previousHash, receiptHash, createdAt); err != nil {
		return ErrExecutionReceiptIntegrity
	}
	return nil
}

func receiptStatusHasTerminalEvent(status string) bool {
	return status == "verified" || status == "mismatch" || status == "failed_definitive"
}

func terminalEventMatchesStatus(eventKind, status string) bool {
	switch {
	case eventKind == "provider.readback_verified":
		return status == "verified"
	case eventKind == "provider.readback_mismatch", eventKind == "provider.search_multiple_matches", eventKind == "provider.search_invalid_match":
		return status == "mismatch"
	case eventKind == "attempt.failed_definitive":
		return status == "failed_definitive"
	default:
		return false
	}
}

func digestJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func isSHA256Hex(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(decoded) == value
}

// VerifyExecutionReceiptChain checks the complete local history hash chain and
// every retained operation receipt. It is read-only and remains available for
// inspection while the ledger is quarantined.
func (l *Ledger) VerifyExecutionReceiptChain(ctx context.Context) (ExecutionReceiptVerification, error) {
	if l == nil || l.db == nil {
		return ExecutionReceiptVerification{}, ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ExecutionReceiptVerification{}, ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	return verifyExecutionReceiptChainTx(ctx, tx)
}

func verifyExecutionReceiptChainTx(ctx context.Context, tx *sql.Tx) (ExecutionReceiptVerification, error) {
	verified := ExecutionReceiptVerification{Verified: true}
	var err error
	verified.HistoryEventsChecked, err = verifyExecutionHistoryHashChain(ctx, tx)
	if err != nil {
		return ExecutionReceiptVerification{}, err
	}
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		return ExecutionReceiptVerification{}, err
	}
	verified.SourceScopeClassificationsChecked, err = verifySourceScopeClassificationHistory(ctx, tx)
	if err != nil {
		return ExecutionReceiptVerification{}, err
	}
	verified.SourceScopeProofReceiptsChecked, verified.SourceScopeProofInvalidationsChecked, err = verifySourceScopeProofHistory(ctx, tx)
	if err != nil {
		return ExecutionReceiptVerification{}, err
	}
	verified.SyntheticSessionSourcesChecked, err = verifySyntheticSessionSourceLinks(ctx, tx)
	if err != nil {
		return ExecutionReceiptVerification{}, err
	}
	verified.SyntheticSessionAssertionsChecked, err = verifySyntheticSessionAssertionLinks(ctx, tx)
	if err != nil {
		return ExecutionReceiptVerification{}, err
	}
	if err := verifyAssertionRetractionHistory(ctx, tx); err != nil {
		return ExecutionReceiptVerification{}, err
	}
	verified.SourceExtractionEventsChecked, err = verifySourceExtractionStatusHistory(ctx, tx)
	if err != nil {
		return ExecutionReceiptVerification{}, err
	}
	verified.PayPalDraftCapabilityGrantsChecked, verified.PayPalDraftCapabilityRevocationsChecked, err = verifyPayPalDraftCapabilityHistory(ctx, tx)
	if err != nil {
		return ExecutionReceiptVerification{}, err
	}
	verified.ApprovalsChecked, err = verifyApprovalOwnerActionHistory(ctx, tx)
	if err != nil {
		return ExecutionReceiptVerification{}, err
	}
	receiptRows, err := tx.QueryContext(ctx, `
		SELECT receipt.receipt_id, receipt.attempt_id, receipt.history_sequence,
		       receipt.receipt_sha256, receipt.previous_hash, receipt.hash, receipt.created_at,
		       COALESCE(receipt_event.event_kind, ''), COALESCE(receipt_event.entity_id, ''), COALESCE(receipt_event.detail_sha256, ''),
		       COALESCE(receipt_event.previous_hash, ''), COALESCE(receipt_event.occurred_at, ''),
		       COALESCE(terminal.event_kind, ''), COALESCE(terminal.entity_id, ''), COALESCE(terminal.hash, ''), COALESCE(terminal.occurred_at, ''),
		       COALESCE(attempt.operation_id, ''), COALESCE(attempt.status, ''), COALESCE(attempt.updated_at, ''),
		       COALESCE(operation.operation_type, ''), COALESCE(operation.environment, ''), COALESCE(operation.payload_sha256, ''),
		       COALESCE(operation.execution_status, ''), COALESCE(operation.updated_at, '')
		FROM receipts AS receipt
		LEFT JOIN history_events AS receipt_event ON receipt_event.sequence=receipt.history_sequence
		LEFT JOIN history_events AS terminal ON terminal.sequence=receipt.history_sequence-1
		LEFT JOIN execution_attempts AS attempt ON attempt.attempt_id=receipt.attempt_id
		LEFT JOIN operations AS operation ON operation.operation_id=attempt.operation_id
		ORDER BY receipt.history_sequence`)
	if err != nil {
		return ExecutionReceiptVerification{}, ErrLedgerUnavailable
	}
	previousReceiptHash := ""
	for receiptRows.Next() {
		var receiptID, attemptID, receiptSHA, receiptPrevious, receiptHash, createdAt string
		var eventKind, eventEntity, eventDetailSHA, eventPrevious, eventAt string
		var terminalKind, terminalEntity, terminalHash, terminalAt string
		var operationID, attemptStatus, attemptUpdated, operationType, environment, payloadSHA, operationStatus, operationUpdated string
		var sequence int64
		if err := receiptRows.Scan(&receiptID, &attemptID, &sequence, &receiptSHA, &receiptPrevious, &receiptHash, &createdAt,
			&eventKind, &eventEntity, &eventDetailSHA, &eventPrevious, &eventAt,
			&terminalKind, &terminalEntity, &terminalHash, &terminalAt,
			&operationID, &attemptStatus, &attemptUpdated, &operationType, &environment, &payloadSHA, &operationStatus, &operationUpdated); err != nil {
			_ = receiptRows.Close()
			return ExecutionReceiptVerification{}, ErrLedgerUnavailable
		}
		if sequence <= 1 || receiptID == "" || attemptID == "" || !isSHA256Hex(receiptSHA) ||
			receiptPrevious != previousReceiptHash || !isSHA256Hex(receiptHash) || createdAt == "" ||
			eventKind != "attempt.receipt_created" || eventEntity != attemptID || eventDetailSHA != receiptSHA ||
			eventPrevious != terminalHash || eventAt != createdAt || terminalEntity != attemptID || terminalAt != createdAt ||
			operationID == "" || attemptStatus != operationStatus || attemptUpdated != createdAt || operationUpdated != createdAt ||
			!receiptStatusHasTerminalEvent(attemptStatus) || !terminalEventMatchesStatus(terminalKind, attemptStatus) ||
			!isSHA256Hex(terminalHash) || !isSHA256Hex(payloadSHA) {
			_ = receiptRows.Close()
			return ExecutionReceiptVerification{}, ErrExecutionReceiptIntegrity
		}
		expectedReceiptSHA, err := digestJSON(executionReceiptMaterial{
			Domain: "bhg.execution.receipt", Version: 1, AttemptID: attemptID,
			OperationID: operationID, OperationType: operationType, Environment: environment,
			PayloadSHA256: payloadSHA, Status: attemptStatus, TerminalHash: terminalHash,
		})
		if err != nil || expectedReceiptSHA != receiptSHA {
			_ = receiptRows.Close()
			return ExecutionReceiptVerification{}, ErrExecutionReceiptIntegrity
		}
		expectedHash, err := digestJSON(executionReceiptHashMaterial{
			Domain: "bhg.execution.receipt.hash", ReceiptID: receiptID, AttemptID: attemptID,
			HistorySequence: sequence, ReceiptSHA256: receiptSHA,
			PreviousHash: receiptPrevious, CreatedAt: createdAt,
		})
		if err != nil || expectedHash != receiptHash {
			_ = receiptRows.Close()
			return ExecutionReceiptVerification{}, ErrExecutionReceiptIntegrity
		}
		previousReceiptHash = receiptHash
		verified.ReceiptsChecked++
	}
	if err := receiptRows.Err(); err != nil {
		_ = receiptRows.Close()
		return ExecutionReceiptVerification{}, ErrLedgerUnavailable
	}
	if err := receiptRows.Close(); err != nil {
		return ExecutionReceiptVerification{}, ErrLedgerUnavailable
	}
	var orphanReceiptEvents int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN receipts AS receipt ON receipt.history_sequence=event.sequence
		WHERE event.event_kind='attempt.receipt_created' AND receipt.receipt_id IS NULL`).Scan(&orphanReceiptEvents); err != nil {
		return ExecutionReceiptVerification{}, ErrLedgerUnavailable
	}
	if orphanReceiptEvents != 0 {
		return ExecutionReceiptVerification{}, ErrExecutionReceiptIntegrity
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts AS attempt
		WHERE attempt.status IN ('verified', 'mismatch', 'failed_definitive')
		AND NOT EXISTS (SELECT 1 FROM receipts AS receipt WHERE receipt.attempt_id=attempt.attempt_id)`).Scan(&verified.TerminalAttemptsWithoutReceipts); err != nil {
		return ExecutionReceiptVerification{}, ErrLedgerUnavailable
	}
	return verified, nil
}

// verifyApprovalOwnerActionHistory ties every immutable approval to the
// one-use owner-action proof and the history event created in the same ledger
// transaction. Missing legacy or damaged proof data fails closed.
func verifyApprovalOwnerActionHistory(ctx context.Context, tx *sql.Tx) (int, error) {
	if tx == nil {
		return 0, ErrLedgerUnavailable
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT
			a.approval_id, a.operation_id, a.operation_type, a.environment, a.account_identity,
			a.payload_sha256, a.evidence_sha256, a.policy_id, a.policy_version,
			a.nonce_sha256, a.expires_at, a.approved_at,
			o.canonical_payload, o.payload_sha256, o.policy_id, o.policy_version,
			COALESCE(proof.action_sha256, ''), COALESCE(proof.challenge_id, ''),
			COALESCE(proof.credential_sha256, ''), COALESCE(proof.verified_at, ''),
			COALESCE(proof.challenge_expires_at, ''), COALESCE(proof.proof_sha256, ''),
			COALESCE(event.event_kind, ''), COALESCE(event.entity_id, ''),
			COALESCE(event.detail_sha256, ''), COALESCE(event.occurred_at, ''), COUNT(event.sequence)
		FROM approvals AS a
		JOIN operations AS o ON o.operation_id=a.operation_id
		LEFT JOIN approval_owner_action_proofs AS proof ON proof.approval_id=a.approval_id
		LEFT JOIN history_events AS event ON event.event_kind='approval.created' AND event.entity_id=a.approval_id
		GROUP BY a.approval_id
		ORDER BY a.approved_at, a.approval_id`)
	if err != nil {
		return 0, ErrLedgerUnavailable
	}
	defer rows.Close()
	checked := 0
	for rows.Next() {
		var approval storedApproval
		var operation storedOperation
		var historyKind, historyEntity, historyDetailSHA, historyAt string
		var historyMatches int
		if err := rows.Scan(
			&approval.approvalID, &approval.operationID, &approval.operationType,
			&approval.environment, &approval.accountIdentity, &approval.payloadSHA256,
			&approval.evidenceSHA256, &approval.policyID, &approval.policyVersion,
			&approval.nonceSHA256, &approval.expiresAt, &approval.approvedAt,
			&operation.payload, &operation.payloadSHA256, &operation.policyID, &operation.policyVersion,
			&approval.ownerActionSHA256, &approval.ownerChallengeID, &approval.ownerCredentialSHA256,
			&approval.ownerVerifiedAt, &approval.ownerChallengeExpiresAt, &approval.ownerProofSHA256,
			&historyKind, &historyEntity, &historyDetailSHA, &historyAt, &historyMatches); err != nil {
			return 0, ErrLedgerUnavailable
		}
		operation.operationID = approval.operationID
		operation.operationType = approval.operationType
		operation.environment = approval.environment
		operation.accountIdentity = approval.accountIdentity
		operation.policyID = approval.policyID
		operation.policyVersion = approval.policyVersion
		if historyMatches != 1 || historyKind != "approval.created" || historyEntity != approval.approvalID ||
			historyDetailSHA == "" || historyAt != approval.approvedAt ||
			approval.operationType != "invoice.draft.create" || approval.environment != "sandbox" ||
			approval.payloadSHA256 != operation.payloadSHA256 || approval.policyID != operation.policyID ||
			approval.policyVersion != operation.policyVersion || !verifyDraftReviewPayload(operation.payload, operation.payloadSHA256) {
			return 0, ErrExecutionReceiptIntegrity
		}
		if err := validateApprovalOwnerActionProof(approval, operation, approval.evidenceSHA256); err != nil {
			return 0, ErrExecutionReceiptIntegrity
		}
		envelopeSHA, err := hashApprovalEnvelope(approval)
		if err != nil || !isSHA256Hex(historyDetailSHA) || envelopeSHA != historyDetailSHA {
			return 0, ErrExecutionReceiptIntegrity
		}
		checked++
	}
	if err := rows.Err(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	var orphanProofs int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM approval_owner_action_proofs AS proof
		LEFT JOIN approvals AS approval ON approval.approval_id=proof.approval_id
		WHERE approval.approval_id IS NULL`).Scan(&orphanProofs); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if orphanProofs != 0 {
		return 0, ErrExecutionReceiptIntegrity
	}
	var orphanApprovalEvents int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN approvals AS approval ON approval.approval_id=event.entity_id
		WHERE event.event_kind='approval.created' AND approval.approval_id IS NULL`).Scan(&orphanApprovalEvents); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if orphanApprovalEvents != 0 {
		return 0, ErrExecutionReceiptIntegrity
	}
	return checked, nil
}

func verifyExecutionHistoryHashChain(ctx context.Context, tx *sql.Tx) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT sequence, event_kind, entity_id, detail_sha256, previous_hash, hash, occurred_at FROM history_events ORDER BY sequence`)
	if err != nil {
		return 0, ErrLedgerUnavailable
	}
	defer rows.Close()
	var previousHash string
	var expectedSequence int64 = 1
	checked := 0
	for rows.Next() {
		var sequence int64
		var eventKind, entityID, detailSHA, eventPrevious, eventHash, occurredAt string
		if err := rows.Scan(&sequence, &eventKind, &entityID, &detailSHA, &eventPrevious, &eventHash, &occurredAt); err != nil {
			return 0, ErrLedgerUnavailable
		}
		if sequence != expectedSequence || eventKind == "" || entityID == "" || occurredAt == "" ||
			!isSHA256Hex(detailSHA) || eventPrevious != previousHash || !isSHA256Hex(eventHash) ||
			computeHistoryHash(sequence, eventKind, entityID, detailSHA, occurredAt, previousHash) != eventHash {
			return 0, ErrExecutionReceiptIntegrity
		}
		previousHash = eventHash
		expectedSequence++
		checked++
	}
	if err := rows.Err(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	return checked, nil
}

func verifySourceScopeClassificationHistory(ctx context.Context, tx *sql.Tx) (int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT scope.scope_event_id, scope.source_id, scope.version, COALESCE(scope.supersedes_event_id, ''),
		       scope.project_id, scope.agreement_id, scope.recorded_at, scope.history_sequence, scope.event_sha256,
		       COALESCE(source.sha256, ''), COALESCE(event.event_kind, ''), COALESCE(event.entity_id, ''),
		       COALESCE(event.detail_sha256, ''), COALESCE(event.occurred_at, '')
		FROM source_scope_events AS scope
		LEFT JOIN sources AS source ON source.source_id=scope.source_id
		LEFT JOIN history_events AS event ON event.sequence=scope.history_sequence
		ORDER BY scope.source_id, scope.version`)
	if err != nil {
		return 0, ErrLedgerUnavailable
	}
	defer rows.Close()

	checked := 0
	previousSourceID := ""
	previousEventID := ""
	previousVersion := 0
	for rows.Next() {
		var eventID, sourceID, supersedesEventID, projectID, agreementID, recordedAt string
		var eventSHA, sourceSHA, historyKind, historyEntity, historyDetailSHA, historyAt string
		var version int
		var historySequence int64
		if err := rows.Scan(&eventID, &sourceID, &version, &supersedesEventID, &projectID, &agreementID,
			&recordedAt, &historySequence, &eventSHA, &sourceSHA, &historyKind, &historyEntity, &historyDetailSHA, &historyAt); err != nil {
			return 0, ErrLedgerUnavailable
		}
		expectedVersion := previousVersion + 1
		expectedSupersedes := previousEventID
		if sourceID != previousSourceID {
			expectedVersion = 1
			expectedSupersedes = ""
		}
		material := sourceScopeClassificationMaterial{
			EventID: eventID, SourceID: sourceID, SourceSHA256: sourceSHA,
			Version: version, SupersedesEvent: supersedesEventID,
			ProjectID: projectID, AgreementID: agreementID, RecordedAt: recordedAt,
		}
		expectedSHA, digestErr := digestJSON(material)
		if eventID == "" || sourceID == "" || version != expectedVersion || supersedesEventID != expectedSupersedes ||
			projectID == "" || recordedAt == "" || historySequence <= 0 || !isSHA256Hex(sourceSHA) ||
			!isSHA256Hex(eventSHA) || digestErr != nil || expectedSHA != eventSHA ||
			historyKind != "source.scope.classified" || historyEntity != eventID || historyDetailSHA != eventSHA || historyAt != recordedAt {
			return 0, ErrExecutionReceiptIntegrity
		}
		previousSourceID = sourceID
		previousEventID = eventID
		previousVersion = version
		checked++
	}
	if err := rows.Err(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return 0, ErrLedgerUnavailable
	}
	var orphaned int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN source_scope_events AS scope ON scope.history_sequence=event.sequence
		WHERE event.event_kind='source.scope.classified' AND scope.scope_event_id IS NULL`).Scan(&orphaned); err != nil {
		return 0, ErrLedgerUnavailable
	}
	if orphaned != 0 {
		return 0, ErrExecutionReceiptIntegrity
	}
	if _, _, err := verifySourceScopeProofHistory(ctx, tx); err != nil {
		return 0, err
	}
	if _, err := verifySyntheticSessionAssertionLinks(ctx, tx); err != nil {
		return 0, err
	}
	return checked, nil
}

func computeHistoryHash(sequence int64, kind, entityID, detailSHA256, occurredAt, previousHash string) string {
	material := fmt.Sprintf("%d\n%s\n%s\n%s\n%s\n%s", sequence, kind, entityID, detailSHA256, occurredAt, previousHash)
	digest := sha256.Sum256([]byte(material))
	return hex.EncodeToString(digest[:])
}
