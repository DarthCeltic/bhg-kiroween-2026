package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

// ExactActionApprovalReadiness is a redacted, read-only check for one saved
// synthetic draft. A current approval is not dispatch readiness.
type ExactActionApprovalReadiness struct {
	OperationID           string     `json:"operation_id"`
	AccountReference      string     `json:"account_reference"`
	Status                string     `json:"status"`
	Current               bool       `json:"current"`
	OwnerProofVerified    bool       `json:"owner_proof_verified"`
	ApprovalID            string     `json:"approval_id,omitempty"`
	ApprovedAt            *time.Time `json:"approved_at,omitempty"`
	ExpiresAt             *time.Time `json:"expires_at,omitempty"`
	CheckedAt             time.Time  `json:"checked_at"`
	Blockers              []string   `json:"blockers"`
	ReadOnly              bool       `json:"read_only"`
	ProviderWritesEnabled bool       `json:"provider_writes_enabled"`
}

// ReadExactActionApprovalReadiness verifies the complete local receipt and
// owner-proof chains before reporting whether this operation's exact approval
// is current. It performs no writes, owner challenge, or provider request.
func (l *Ledger) ReadExactActionApprovalReadiness(ctx context.Context, operationID string) (ExactActionApprovalReadiness, error) {
	return l.readExactActionApprovalReadinessAt(ctx, operationID, time.Now().UTC())
}

// ReadExactActionApprovalReadinessByID resolves the saved operation from one
// approval ID, then verifies that exact approval is still the current action.
// It is a read-only precheck and never needs or returns the nonce.
func (l *Ledger) ReadExactActionApprovalReadinessByID(ctx context.Context, approvalID string) (ExactActionApprovalReadiness, error) {
	if l == nil || l.db == nil || len(strings.TrimSpace(approvalID)) != 36 {
		return ExactActionApprovalReadiness{}, ErrDraftNotReady
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return ExactActionApprovalReadiness{}, err
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	var operationID, requestedApprovedAt, requestedExpiresAt string
	if err := tx.QueryRowContext(ctx, `SELECT operation_id, approved_at, expires_at FROM approvals WHERE approval_id=?`, approvalID).
		Scan(&operationID, &requestedApprovedAt, &requestedExpiresAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ExactActionApprovalReadiness{}, ErrDraftNotReady
		}
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	readiness, err := l.readExactActionApprovalReadinessTx(ctx, tx, operationID, time.Now().UTC())
	if err != nil {
		return ExactActionApprovalReadiness{}, err
	}
	latestApprovalID := readiness.ApprovalID
	readiness.ApprovalID = approvalID
	var requestedProofExists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM approval_owner_action_proofs WHERE approval_id=?)`, approvalID).
		Scan(&requestedProofExists); err != nil {
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	readiness.OwnerProofVerified = readiness.OwnerProofVerified && requestedProofExists == 1
	approvedAt, approvedErr := time.Parse(time.RFC3339Nano, requestedApprovedAt)
	expiresAt, expiresErr := time.Parse(time.RFC3339Nano, requestedExpiresAt)
	if approvedErr != nil || expiresErr != nil || approvedAt.IsZero() || expiresAt.IsZero() {
		readiness.Status = "unverified"
		readiness.Current = false
		readiness.OwnerProofVerified = false
		readiness.ApprovedAt = nil
		readiness.ExpiresAt = nil
		readiness.Blockers = []string{"The requested approval timestamps are invalid; its exact-action status cannot be verified."}
		return readiness, nil
	}
	approvedAt = approvedAt.UTC()
	expiresAt = expiresAt.UTC()
	readiness.ApprovedAt = &approvedAt
	readiness.ExpiresAt = &expiresAt
	if latestApprovalID != approvalID {
		readiness.Status = "stale"
		readiness.Current = false
		readiness.Blockers = []string{"This saved approval is no longer the latest exact-action authorization for its operation."}
	}
	return readiness, nil
}

func (l *Ledger) readExactActionApprovalReadinessAt(ctx context.Context, operationID string, now time.Time) (ExactActionApprovalReadiness, error) {
	if l == nil || l.db == nil {
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	if !operationIDPattern.MatchString(operationID) {
		return ExactActionApprovalReadiness{}, ErrDraftNotReady
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return ExactActionApprovalReadiness{}, err
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ExactActionApprovalReadiness{}, fmt.Errorf("begin exact approval readiness read: %w", ErrLedgerUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	return l.readExactActionApprovalReadinessTx(ctx, tx, operationID, now)
}

// readExactActionApprovalReadinessTx keeps the complete chain check and all
// operation/approval reads in one SQLite snapshot. The caller owns tx.
func (l *Ledger) readExactActionApprovalReadinessTx(ctx context.Context, tx *sql.Tx, operationID string, now time.Time) (ExactActionApprovalReadiness, error) {
	if l == nil || l.db == nil || tx == nil {
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	checkedAt := now.UTC()
	readiness := ExactActionApprovalReadiness{
		OperationID: operationID, Status: "unverified", CheckedAt: checkedAt,
		Blockers: []string{}, ReadOnly: true, ProviderWritesEnabled: false,
	}
	verification, err := verifyExecutionReceiptChainTx(ctx, tx)
	if err != nil {
		if errors.Is(err, ErrExecutionReceiptIntegrity) {
			if mismatched, approvalID, mismatchErr := operationApprovalBindingMismatch(ctx, tx, operationID); mismatchErr == nil && mismatched {
				readiness.Status = "mismatched"
				readiness.ApprovalID = approvalID
				readiness.Blockers = []string{"The retained owner proof is bound to a different action or operation; no approval is considered current."}
				return readiness, nil
			}
			readiness.Blockers = []string{"Ledger or owner-proof integrity verification failed; this operation's approval cannot be considered current."}
			return readiness, nil
		}
		return ExactActionApprovalReadiness{}, err
	}
	if !verification.Verified {
		readiness.Blockers = []string{"The execution ledger did not confirm a verified owner-proof history; no approval is considered current."}
		return readiness, nil
	}

	op, err := loadOperation(ctx, tx, operationID)
	if errors.Is(err, sql.ErrNoRows) {
		return ExactActionApprovalReadiness{}, ErrDraftNotReady
	}
	if err != nil {
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	var syntheticOnly, operationTombstoned int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed,
		EXISTS(SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=?)
		FROM operations WHERE operation_id=?`, operationID, operationID).Scan(&syntheticOnly, &operationTombstoned); err != nil {
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	if syntheticOnly != 1 || operationTombstoned != 0 || op.operationType != "invoice.draft.create" || op.environment != "sandbox" {
		return ExactActionApprovalReadiness{}, ErrDraftNotReady
	}
	readiness.AccountReference = payPalOperationAccountReference(op.accountIdentity)
	if !isPayPalAccountReference(readiness.AccountReference) {
		readiness.Blockers = []string{"The linked Sandbox account reference is unavailable or invalid; account-bound approval status cannot be verified."}
		return readiness, nil
	}

	approval, found, tombstoned, err := loadLatestApprovalForOperation(ctx, tx, operationID)
	if err != nil {
		return ExactActionApprovalReadiness{}, err
	}
	readiness.OwnerProofVerified = found
	if !found {
		readiness.Status = "missing"
		readiness.Blockers = []string{"No retained exact-action owner approval exists for this operation."}
		return readiness, nil
	}
	readiness.ApprovalID = approval.approvalID
	approvedAt, err := time.Parse(time.RFC3339Nano, approval.approvedAt)
	if err != nil || approvedAt.IsZero() {
		readiness.Status = "unverified"
		readiness.OwnerProofVerified = false
		readiness.Blockers = []string{"The approval timestamp is invalid; no exact-action approval is considered current."}
		return readiness, nil
	}
	approvedAt = approvedAt.UTC()
	readiness.ApprovedAt = &approvedAt
	expiresAt, err := time.Parse(time.RFC3339Nano, approval.expiresAt)
	if err != nil || expiresAt.IsZero() {
		readiness.Status = "unverified"
		readiness.OwnerProofVerified = false
		readiness.Blockers = []string{"The approval expiry is invalid; no exact-action approval is considered current."}
		return readiness, nil
	}
	expiresAt = expiresAt.UTC()
	readiness.ExpiresAt = &expiresAt

	if tombstoned {
		readiness.Status = "revoked"
		readiness.Blockers = []string{"This approval is tombstoned and cannot authorize the operation."}
		return readiness, nil
	}
	if op.execution == "blocked" {
		staleReason, err := latestStaleApprovalReason(ctx, tx, approval.approvalID)
		if err != nil {
			return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
		}
		if staleReason != "" {
			readiness.Status = "stale"
			readiness.Blockers = []string{staleApprovalReadinessBlocker(staleReason)}
			return readiness, nil
		}
		if op.authorization != "revoked" {
			readiness.Status = "unverified"
			readiness.OwnerProofVerified = false
			readiness.Blockers = []string{"The operation is blocked for a reason not recorded as stale evidence; approval currentness cannot be verified."}
			return readiness, nil
		}
	}
	if op.authorization == "revoked" {
		readiness.Status = "revoked"
		readiness.Blockers = []string{"The operation's prior exact-action approval has been revoked and cannot be reused."}
		return readiness, nil
	}
	consumed, err := approvalIsConsumed(ctx, tx, approval.approvalID)
	if err != nil {
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	if consumed || op.authorization == "consumed" || op.execution != "pending" {
		readiness.Status = "consumed"
		readiness.Blockers = []string{"The operation is no longer awaiting this approval; the one-use authorization is not current."}
		return readiness, nil
	}
	if op.authorization != "approved" || approval.operationID != operationID || approval.operationType != op.operationType ||
		approval.environment != op.environment || approval.accountIdentity != op.accountIdentity ||
		approval.payloadSHA256 != op.payloadSHA256 || approval.policyID != op.policyID || approval.policyVersion != op.policyVersion {
		readiness.Status = "mismatched"
		readiness.Blockers = []string{"The stored approval does not match the operation's current immutable action binding."}
		return readiness, nil
	}
	if current, err := currentPolicyMatches(ctx, tx, op.policyID, op.policyVersion); err != nil {
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	} else if !current {
		readiness.Status = "stale"
		readiness.Blockers = []string{"The approval's policy version is no longer current; review and approve a new operation."}
		return readiness, nil
	}
	staleReason, err := staleApprovedDraftReason(ctx, tx, op, approval)
	if err != nil {
		if errors.Is(err, ErrExecutionReceiptIntegrity) {
			readiness.Status = "unverified"
			readiness.OwnerProofVerified = false
			readiness.Blockers = []string{"The operation's exact owner proof or current evidence could not be verified."}
			return readiness, nil
		}
		return ExactActionApprovalReadiness{}, ErrLedgerUnavailable
	}
	if staleReason != "" {
		readiness.Status = "stale"
		readiness.Blockers = []string{staleApprovalReadinessBlocker(staleReason)}
		return readiness, nil
	}
	if !now.Before(expiresAt) {
		readiness.Status = "expired"
		readiness.Blockers = []string{"The exact-action owner approval has passed its recorded expiry."}
		return readiness, nil
	}
	if err := verifyOperationExactApprovalGate(ctx, tx, op.operationID, approval); err != nil {
		readiness.Status = "mismatched"
		readiness.Blockers = []string{"The exact-action gate receipt does not match the verified approval envelope."}
		return readiness, nil
	}

	readiness.Status = "current"
	readiness.Current = true
	readiness.Blockers = []string{}
	return readiness, nil
}

func loadLatestApprovalForOperation(ctx context.Context, tx *sql.Tx, operationID string) (storedApproval, bool, bool, error) {
	var approval storedApproval
	var tombstoned int
	err := tx.QueryRowContext(ctx, `SELECT
		a.approval_id, a.operation_id, a.operation_type, a.environment, a.account_identity,
		a.payload_sha256, a.evidence_sha256, a.policy_id, a.policy_version, a.nonce_sha256,
		a.expires_at, a.approved_at, COALESCE(proof.action_sha256, ''), COALESCE(proof.challenge_id, ''),
		COALESCE(proof.credential_sha256, ''), COALESCE(proof.verified_at, ''),
		COALESCE(proof.challenge_expires_at, ''), COALESCE(proof.proof_sha256, ''),
		EXISTS(SELECT 1 FROM tombstones WHERE entity_type='approval' AND entity_id=a.approval_id)
		FROM approvals AS a LEFT JOIN approval_owner_action_proofs AS proof ON proof.approval_id=a.approval_id
		WHERE a.operation_id=? ORDER BY a.approved_at DESC, a.approval_id DESC LIMIT 1`, operationID).Scan(
		&approval.approvalID, &approval.operationID, &approval.operationType, &approval.environment, &approval.accountIdentity,
		&approval.payloadSHA256, &approval.evidenceSHA256, &approval.policyID, &approval.policyVersion, &approval.nonceSHA256,
		&approval.expiresAt, &approval.approvedAt, &approval.ownerActionSHA256, &approval.ownerChallengeID,
		&approval.ownerCredentialSHA256, &approval.ownerVerifiedAt, &approval.ownerChallengeExpiresAt, &approval.ownerProofSHA256,
		&tombstoned)
	if errors.Is(err, sql.ErrNoRows) {
		return storedApproval{}, false, false, nil
	}
	if err != nil {
		return storedApproval{}, false, false, ErrLedgerUnavailable
	}
	return approval, true, tombstoned != 0, nil
}

func operationApprovalBindingMismatch(ctx context.Context, tx *sql.Tx, operationID string) (bool, string, error) {
	op, err := loadOperation(ctx, tx, operationID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	approval, found, _, err := loadLatestApprovalForOperation(ctx, tx, operationID)
	if err != nil || !found {
		return false, "", err
	}
	if approval.operationID != op.operationID || approval.operationType != op.operationType || approval.environment != op.environment ||
		approval.accountIdentity != op.accountIdentity || approval.payloadSHA256 != op.payloadSHA256 ||
		approval.policyID != op.policyID || approval.policyVersion != op.policyVersion {
		return true, approval.approvalID, nil
	}
	action := authority.OwnerAction{
		ActionID: "paypal-draft-approval:" + op.operationID, Operation: op.operationType,
		AccountIdentity: payPalOperationAccountReference(op.accountIdentity), PayloadSHA256: op.payloadSHA256,
		EvidenceSHA256: approval.evidenceSHA256, PolicyID: op.policyID, PolicyVersion: op.policyVersion,
	}
	expectedActionSHA256, err := action.DigestSHA256()
	if err != nil {
		return false, "", nil
	}
	return expectedActionSHA256 != approval.ownerActionSHA256, approval.approvalID, nil
}

func currentPolicyMatches(ctx context.Context, tx *sql.Tx, policyID string, policyVersion int) (bool, error) {
	var currentVersion sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(version) FROM policies WHERE policy_id=?`, policyID).Scan(&currentVersion); err != nil {
		return false, err
	}
	return currentVersion.Valid && currentVersion.Int64 == int64(policyVersion), nil
}

func latestStaleApprovalReason(ctx context.Context, tx *sql.Tx, approvalID string) (string, error) {
	var eventKind string
	err := tx.QueryRowContext(ctx, `SELECT event_kind FROM history_events
		WHERE entity_id=? AND event_kind LIKE 'approval.invalidated_stale_evidence.%'
		ORDER BY sequence DESC LIMIT 1`, approvalID).Scan(&eventKind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimPrefix(eventKind, "approval.invalidated_stale_evidence."), nil
}

func approvalIsConsumed(ctx context.Context, tx *sql.Tx, approvalID string) (bool, error) {
	var consumed int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM approval_consumptions WHERE approval_id=?)`, approvalID).Scan(&consumed); err != nil {
		return false, err
	}
	return consumed != 0, nil
}

func verifyOperationExactApprovalGate(ctx context.Context, tx *sql.Tx, operationID string, approval storedApproval) error {
	envelopeSHA256, err := hashApprovalEnvelope(approval)
	if err != nil {
		return ErrExecutionReceiptIntegrity
	}
	for _, gateCode := range []string{gateApproverAuthority, gateExactActionApproved} {
		var gateStatus, gateSHA256, gateCheckedAt string
		if err := tx.QueryRowContext(ctx, `SELECT gate_status, evidence_sha256, checked_at FROM operation_gate_state
			WHERE operation_id=? AND gate_code=?`, operationID, gateCode).
			Scan(&gateStatus, &gateSHA256, &gateCheckedAt); err != nil {
			return ErrExecutionReceiptIntegrity
		}
		if gateStatus != "passed" || gateSHA256 != envelopeSHA256 || gateCheckedAt != approval.approvedAt {
			return ErrExecutionReceiptIntegrity
		}
	}
	return nil
}

func staleApprovalReadinessBlocker(reason string) string {
	switch reason {
	case "evidence_date_coverage_changed":
		return "The approved source evidence no longer covers the invoice date; this approval is stale."
	case "evidence_binding_changed":
		return "The current source-evidence versions differ from the approved action; this approval is stale."
	case "open_conflict":
		return "A source conflict opened after approval; this approval is stale."
	case "supersession":
		return "Approved source evidence was superseded; this approval is stale."
	case "assertion_retracted":
		return "The exact approved assertion version was retracted; this approval is stale. Review current source evidence before a new exact action."
	case "matching_unresolved_source":
		return "A matching pending or failed source blocks the approved operation; this approval is stale."
	case "unresolved_frontier_overflow":
		return "The source frontier exceeded its verification bound; this approval cannot be current."
	default:
		return "The source evidence or its qualification state changed after approval; this approval is stale."
	}
}
