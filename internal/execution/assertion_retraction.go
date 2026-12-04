package execution

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	assertionRetractionEventKind = "assertion.retraction.confirmed.v1"
	maxAssertionRetractionEvents = 1000
)

// SyntheticAssertionRetractionIntent identifies an exact accepted assertion
// version whose owner-confirmed retraction is about to be recorded by the
// session Evidence store. The ledger verifies its own source/assertion link;
// renderer fields cannot create that link.
type SyntheticAssertionRetractionIntent struct {
	AssertionID  string
	Version      int
	SourceID     string
	SourceSHA256 string
}

// SyntheticAssertionRetractionResult reports only opaque IDs for operations
// whose exact approvals were invalidated. It contains no assertion/source text.
type SyntheticAssertionRetractionResult struct {
	AssertionID             string   `json:"assertion_id"`
	AssertionVersion        int      `json:"assertion_version"`
	Tracked                 bool     `json:"tracked"`
	InvalidatedOperationIDs []string `json:"invalidated_operation_ids"`
	InvalidatedApprovalIDs  []string `json:"invalidated_approval_ids"`
}

type assertionRetractionHistoryMaterial struct {
	Domain              string `json:"domain"`
	Version             int    `json:"version"`
	AssertionID         string `json:"assertion_id"`
	AssertionVersion    int    `json:"assertion_version"`
	SourceID            string `json:"source_id"`
	SourceSHA256        string `json:"source_sha256"`
	AssertionLinkSHA256 string `json:"assertion_link_sha256"`
	ConfirmedAt         string `json:"confirmed_at"`
}

// RecordSyntheticAssertionRetractionIntent appends a hash-linked exact
// retraction event and revokes every active approval whose immutable evidence
// set contains that assertion version. The transaction also makes all future
// ledger reads reject that exact version. It is idempotent and never calls a
// provider.
func (l *Ledger) RecordSyntheticAssertionRetractionIntent(ctx context.Context, intent SyntheticAssertionRetractionIntent) (SyntheticAssertionRetractionResult, error) {
	result := SyntheticAssertionRetractionResult{
		AssertionID: intent.AssertionID, AssertionVersion: intent.Version,
		InvalidatedOperationIDs: []string{}, InvalidatedApprovalIDs: []string{},
	}
	if l == nil || l.db == nil || l.lock == nil {
		return result, ErrLedgerUnavailable
	}
	if !validAssertionRetractionIntent(intent) {
		return result, ErrInvalidSyntheticAssertion
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return result, err
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return result, ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := verifyExecutionReceiptChainTx(ctx, tx); err != nil {
		return result, err
	}
	var sourceID, linkSourceSHA, assertionLinkSHA, ownerValidation, extractionState string
	err = tx.QueryRowContext(ctx, `SELECT link.source_id, link.source_sha256, link.assertion_sha256,
		assertion.owner_validation, source.extraction_state
		FROM synthetic_session_assertion_links AS link
		JOIN assertions AS assertion ON assertion.assertion_id=link.assertion_id AND assertion.version=link.assertion_version
		JOIN sources AS source ON source.source_id=link.source_id
		WHERE link.assertion_id=? AND link.assertion_version=?`, intent.AssertionID, intent.Version).
		Scan(&sourceID, &linkSourceSHA, &assertionLinkSHA, &ownerValidation, &extractionState)
	if err != nil {
		if err == sql.ErrNoRows {
			var operationReferences int
			if countErr := tx.QueryRowContext(ctx, `SELECT count(*) FROM operation_evidence
				WHERE assertion_id=? AND assertion_version=?`, intent.AssertionID, intent.Version).Scan(&operationReferences); countErr != nil {
				return result, ErrLedgerUnavailable
			}
			if operationReferences != 0 {
				return result, ErrExecutionReceiptIntegrity
			}
			return result, nil
		}
		return result, ErrLedgerUnavailable
	}
	if sourceID != intent.SourceID || linkSourceSHA != intent.SourceSHA256 || ownerValidation != "accepted_by_owner" ||
		extractionState != "extracted" || !isSHA256Hex(assertionLinkSHA) {
		return result, ErrDraftEvidenceStale
	}
	result.Tracked = true
	entityID := assertionRetractionEntityID(intent.AssertionID, intent.Version)
	var existingDetailSHA, confirmedAt string
	err = tx.QueryRowContext(ctx, `SELECT detail_sha256, occurred_at FROM history_events
		WHERE event_kind=? AND entity_id=?`, assertionRetractionEventKind, entityID).Scan(&existingDetailSHA, &confirmedAt)
	newEvent := false
	if err != nil && err != sql.ErrNoRows {
		return result, ErrLedgerUnavailable
	}
	if err == sql.ErrNoRows {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events WHERE event_kind=?`, assertionRetractionEventKind).Scan(&count); err != nil {
			return result, ErrLedgerUnavailable
		}
		if count >= maxAssertionRetractionEvents {
			return result, ErrDraftNotReady
		}
		confirmedAt = time.Now().UTC().Format(time.RFC3339Nano)
		newEvent = true
	}
	material := assertionRetractionHistoryMaterial{
		Domain: "bhg.execution.synthetic-assertion-retraction", Version: 1,
		AssertionID: intent.AssertionID, AssertionVersion: intent.Version,
		SourceID: sourceID, SourceSHA256: linkSourceSHA, AssertionLinkSHA256: assertionLinkSHA,
		ConfirmedAt: confirmedAt,
	}
	detailSHA, err := digestJSON(material)
	if err != nil {
		return result, ErrExecutionReceiptIntegrity
	}
	if newEvent {
		if _, err := appendLedgerHistory(ctx, tx, assertionRetractionEventKind, entityID, detailSHA, confirmedAt); err != nil {
			return result, ErrExecutionReceiptIntegrity
		}
	} else if existingDetailSHA != detailSHA {
		return result, ErrExecutionReceiptIntegrity
	}
	if err := invalidateApprovalsForAssertionRetraction(ctx, tx, intent.AssertionID, intent.Version, &result); err != nil {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, ErrLedgerUnavailable
	}
	return result, nil
}

func validAssertionRetractionIntent(intent SyntheticAssertionRetractionIntent) bool {
	return intent.AssertionID != "" && strings.TrimSpace(intent.AssertionID) == intent.AssertionID && len(intent.AssertionID) <= 128 &&
		utf8.ValidString(intent.AssertionID) && intent.Version > 0 && intent.SourceID != "" &&
		strings.TrimSpace(intent.SourceID) == intent.SourceID && len(intent.SourceID) <= 128 && utf8.ValidString(intent.SourceID) &&
		isSHA256Hex(intent.SourceSHA256)
}

func assertionRetractionEntityID(assertionID string, version int) string {
	return hex.EncodeToString([]byte(assertionID)) + "." + strconv.Itoa(version)
}

func parseAssertionRetractionEntityID(value string) (string, int, bool) {
	separator := strings.LastIndexByte(value, '.')
	if separator <= 0 || separator == len(value)-1 {
		return "", 0, false
	}
	encodedID, err := hex.DecodeString(value[:separator])
	if err != nil || !utf8.Valid(encodedID) {
		return "", 0, false
	}
	version, err := strconv.Atoi(value[separator+1:])
	if err != nil || version <= 0 {
		return "", 0, false
	}
	assertionID := string(encodedID)
	if assertionRetractionEntityID(assertionID, version) != value {
		return "", 0, false
	}
	return assertionID, version, true
}

func invalidateApprovalsForAssertionRetraction(ctx context.Context, tx *sql.Tx, assertionID string, version int, result *SyntheticAssertionRetractionResult) error {
	if tx == nil || result == nil {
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
		JOIN operation_evidence AS dependency ON dependency.operation_id=o.operation_id
		JOIN approvals AS a ON a.approval_id=(
			SELECT latest.approval_id FROM approvals AS latest WHERE latest.operation_id=o.operation_id
			ORDER BY latest.approved_at DESC, latest.approval_id DESC LIMIT 1
		)
		LEFT JOIN approval_owner_action_proofs AS proof ON proof.approval_id=a.approval_id
		WHERE dependency.assertion_id=? AND dependency.assertion_version=?
			AND o.authorization_status='approved' AND o.execution_status='pending'
			AND NOT EXISTS (SELECT 1 FROM approval_consumptions AS consumed WHERE consumed.approval_id=a.approval_id)
		ORDER BY o.operation_id LIMIT ?`, assertionID, version, maxApprovedDraftFreshnessSweep+1)
	if err != nil {
		return ErrLedgerUnavailable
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
			return ErrLedgerUnavailable
		}
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return ErrLedgerUnavailable
	}
	if len(candidates) > maxApprovedDraftFreshnessSweep {
		return ErrDraftNotReady
	}
	for _, item := range candidates {
		if err := invalidateStaleDraftApprovalTx(ctx, tx, item.operation, item.approval, "assertion_retracted"); err != nil {
			return fmt.Errorf("invalidate approval citing a retracted assertion: %w", err)
		}
		result.InvalidatedOperationIDs = append(result.InvalidatedOperationIDs, item.operation.operationID)
		result.InvalidatedApprovalIDs = append(result.InvalidatedApprovalIDs, item.approval.approvalID)
	}
	return nil
}

func verifyAssertionRetractionHistory(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT entity_id, detail_sha256, occurred_at FROM history_events
		WHERE event_kind=? ORDER BY sequence`, assertionRetractionEventKind)
	if err != nil {
		return ErrLedgerUnavailable
	}
	defer rows.Close()
	seen := make(map[string]struct{})
	type retainedEvent struct {
		entityID    string
		detailSHA   string
		confirmedAt string
	}
	events := make([]retainedEvent, 0)
	for rows.Next() {
		var event retainedEvent
		if err := rows.Scan(&event.entityID, &event.detailSHA, &event.confirmedAt); err != nil {
			return ErrLedgerUnavailable
		}
		assertionID, version, ok := parseAssertionRetractionEntityID(event.entityID)
		if !ok {
			return ErrExecutionReceiptIntegrity
		}
		if _, duplicate := seen[event.entityID]; duplicate {
			return ErrExecutionReceiptIntegrity
		}
		seen[event.entityID] = struct{}{}
		if version <= 0 || assertionID == "" {
			return ErrExecutionReceiptIntegrity
		}
		events = append(events, event)
	}
	if len(events) > maxAssertionRetractionEvents {
		return ErrExecutionReceiptIntegrity
	}
	if err := rows.Err(); err != nil {
		return ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return ErrLedgerUnavailable
	}
	for _, event := range events {
		assertionID, version, ok := parseAssertionRetractionEntityID(event.entityID)
		if !ok {
			return ErrExecutionReceiptIntegrity
		}
		var sourceID, sourceSHA, assertionLinkSHA string
		if err := tx.QueryRowContext(ctx, `SELECT link.source_id, link.source_sha256, link.assertion_sha256
			FROM synthetic_session_assertion_links AS link
			WHERE link.assertion_id=? AND link.assertion_version=?`, assertionID, version).
			Scan(&sourceID, &sourceSHA, &assertionLinkSHA); err != nil {
			return ErrExecutionReceiptIntegrity
		}
		material := assertionRetractionHistoryMaterial{
			Domain: "bhg.execution.synthetic-assertion-retraction", Version: 1,
			AssertionID: assertionID, AssertionVersion: version,
			SourceID: sourceID, SourceSHA256: sourceSHA, AssertionLinkSHA256: assertionLinkSHA,
			ConfirmedAt: event.confirmedAt,
		}
		expectedSHA, err := digestJSON(material)
		if err != nil || !isSHA256Hex(event.detailSHA) || expectedSHA != event.detailSHA {
			return ErrExecutionReceiptIntegrity
		}
		parsedAt, err := time.Parse(time.RFC3339Nano, event.confirmedAt)
		if err != nil || parsedAt.UTC().Format(time.RFC3339Nano) != event.confirmedAt {
			return ErrExecutionReceiptIntegrity
		}
	}
	return nil
}
