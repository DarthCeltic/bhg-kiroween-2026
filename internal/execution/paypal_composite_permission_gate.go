package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PayPalCompositePermissionGateResult is the redacted, exact-operation result
// of the adopted seller/app evidence alternative. A qualified result is only
// one of the six required draft gates; it never enables writes on its own.
type PayPalCompositePermissionGateResult struct {
	OperationID           string             `json:"operation_id"`
	GateStatus            string             `json:"gate_status"`
	Outcome               Outcome            `json:"outcome"`
	Reason                string             `json:"reason"`
	Blockers              []string           `json:"blockers"`
	EvidenceReferences    []ReceiptReference `json:"evidence_references"`
	EvidenceReceiptID     string             `json:"evidence_receipt_id,omitempty"`
	EvidenceSHA256        string             `json:"evidence_sha256"`
	GateReceipt           *ReceiptReference  `json:"gate_receipt,omitempty"`
	CheckedAt             time.Time          `json:"checked_at"`
	ExpiresAt             *time.Time         `json:"expires_at,omitempty"`
	ProviderWritesEnabled bool               `json:"provider_writes_enabled"`
}

// RecordCurrentPayPalCompositePermissionGateForDraft rechecks the current
// service-owned Sandbox app and immutable seller/app receipts against one
// exact pending draft, then persists only that operation's provider_permission
// gate receipt. It uses no PayPal transport and does not consume the distinct
// one-DRAFT operation-proof receipt as authority.
func (linker *PayPalSandboxIdentityLinker) RecordCurrentPayPalCompositePermissionGateForDraft(
	ctx context.Context,
	operationID string,
	policy FreshnessPolicy,
	now time.Time,
) (PayPalCompositePermissionGateResult, error) {
	result := unavailablePayPalCompositePermissionGateResult(operationID, now,
		"The trusted service-owned Sandbox app binding is unavailable.",
		"Restore the protected credential provider and current execution ledger before evaluating this exact draft.")
	if linker == nil || linker.Ledger == nil || ctx == nil || ctx.Err() != nil || now.IsZero() ||
		!operationIDPattern.MatchString(operationID) || nilPayPalCredentialProvider(linker.credentialProvider) || linker.redirectURI == "" {
		return result, ErrLedgerUnavailable
	}
	if policy.ID != FreshnessPolicyID || policy.IdentityMaxAge <= 0 || policy.ScopeMaxAge <= 0 || policy.PermissionMaxAge <= 0 {
		result.Outcome = EvidenceUnavailable
		result.Reason = "The versioned seller/app evidence freshness policy is unavailable."
		result.Blockers = []string{"Use the code-owned freshness policy for the protected execution assessment."}
		return result, nil
	}
	client, _, err := newPayPalSandboxFromCredentialProviderAt(ctx, linker.ownerID, linker.credentialProvider, linker.redirectURI)
	if err != nil || client == nil {
		result.Outcome = EvidenceUnavailable
		result.Reason = "The service-owned Sandbox app credential could not be resolved."
		result.Blockers = []string{"Restore the protected Sandbox credential slot; environment credentials and caller-supplied app identity are not used."}
		return result, nil
	}
	defer client.clearTransientState()
	if client.baseURL != paypalSandboxBaseURL {
		result.Outcome = EvidenceContradictory
		result.Reason = "The service-owned credential resolved to an unapproved PayPal environment."
		result.Blockers = []string{"The composite provider-permission path is restricted to the fixed PayPal Sandbox origin."}
		return result, nil
	}
	credentialFingerprint := client.credentialFingerprintValue()
	if !validFingerprint(credentialFingerprint) {
		result.Outcome = EvidenceUnavailable
		result.Reason = "The protected Sandbox app fingerprint is invalid."
		result.Blockers = []string{"Resolve the current app from the service-owned credential slot."}
		return result, nil
	}
	return linker.Ledger.recordCurrentPayPalCompositePermissionGateForDraft(
		ctx, operationID, credentialFingerprint, policy, now.UTC(),
	)
}

func (l *Ledger) recordCurrentPayPalCompositePermissionGateForDraft(
	ctx context.Context,
	operationID string,
	credentialFingerprint string,
	policy FreshnessPolicy,
	now time.Time,
) (PayPalCompositePermissionGateResult, error) {
	result := unavailablePayPalCompositePermissionGateResult(operationID, now,
		"Current first-party seller/app evidence is unavailable for this draft.",
		"Retain a current owner-reviewed dashboard binding, LIPP identity, OAuth app/scope observation, and exact read-only invoice GET.")
	if l == nil || l.db == nil || l.lock == nil || ctx == nil || ctx.Err() != nil ||
		!operationIDPattern.MatchString(operationID) || !validFingerprint(credentialFingerprint) || now.IsZero() {
		return result, ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return result, ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		return result, ErrLedgerUnavailable
	}
	if quarantined != 0 {
		return result, ErrLedgerQuarantined
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return result, ErrExecutionReceiptIntegrity
	}
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		return result, ErrExecutionReceiptIntegrity
	}
	operation, err := loadOperation(ctx, tx, operationID)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrDraftNotReady
	}
	if err != nil {
		return result, ErrLedgerUnavailable
	}
	if operation.operationType != "invoice.draft.create" || operation.environment != SandboxEnvironment ||
		operation.authorization != "pending" || operation.execution != "draft" {
		return result, ErrDraftNotReady
	}
	payloadDigest := sha256.Sum256(operation.payload)
	if hex.EncodeToString(payloadDigest[:]) != operation.payloadSHA256 {
		return result, ErrExecutionReceiptIntegrity
	}
	var syntheticOnly, tombstoned int
	if err := tx.QueryRowContext(ctx, `SELECT synthetic_only_confirmed,
		EXISTS(SELECT 1 FROM tombstones WHERE entity_type='operation' AND entity_id=?)
		FROM operations WHERE operation_id=?`, operationID, operationID).Scan(&syntheticOnly, &tombstoned); err != nil {
		return result, ErrLedgerUnavailable
	}
	if syntheticOnly != 1 || tombstoned != 0 || !currentOperationUsesFingerprint(operation.accountIdentity) {
		return result, ErrDraftNotReady
	}
	if err := requireCurrentPolicy(ctx, tx, operation.policyID, operation.policyVersion); err != nil {
		return result, ErrDraftNotReady
	}
	targetAccount := strings.TrimPrefix(operation.accountIdentity, "paypal-sandbox:")
	target := Target{
		Environment: SandboxEnvironment, AccountFingerprintSHA256: targetAccount,
		CredentialFingerprintSHA256: credentialFingerprint,
	}
	composite, err := l.currentPayPalCompositePermissionAssessmentTx(ctx, tx, target, policy, now)
	if err != nil {
		return result, ErrExecutionReceiptIntegrity
	}
	evaluation, qualified := payPalCompositePermissionGateEvaluation(operation, target, composite, now)
	if !qualified {
		if evaluation.Reason == "" {
			evaluation.Reason = "Current seller/app evidence did not qualify provider permission for this exact draft."
		}
		if evaluation.Blocker == "" {
			evaluation.Blocker = strings.Join(composite.Blockers, " ")
		}
		blockedReceipt, appendErr := appendDispatchGateEvaluationTx(ctx, tx, operation, evaluation)
		if appendErr != nil {
			return result, fmt.Errorf("persist blocked exact provider-permission evaluation: %w", ErrDraftNotReady)
		}
		blockedReference, referenceErr := linkedReceiptHistoryReference(
			ctx, tx, "dispatch_gate.evaluated", blockedReceipt.ReceiptID, blockedReceipt.ReceiptSHA256,
			blockedReceipt.HistorySequence, "dgr",
		)
		if referenceErr != nil {
			return result, ErrExecutionReceiptIntegrity
		}
		if err := tx.Commit(); err != nil {
			return result, ErrLedgerUnavailable
		}
		result.Outcome = composite.Outcome
		result.Reason = composite.Reason
		result.Blockers = append([]string(nil), composite.Blockers...)
		result.EvidenceReferences = append([]ReceiptReference(nil), composite.EvidenceReferences...)
		result.EvidenceSHA256 = composite.EvidenceSHA256
		result.GateReceipt = &blockedReference
		return result, nil
	}
	receipt, err := appendDispatchGateEvaluationTx(ctx, tx, operation, evaluation)
	if err != nil {
		return result, fmt.Errorf("persist exact provider-permission gate receipt: %w", ErrDraftNotReady)
	}
	receiptReference, referenceErr := linkedReceiptHistoryReference(
		ctx, tx, "dispatch_gate.evaluated", receipt.ReceiptID, receipt.ReceiptSHA256,
		receipt.HistorySequence, "dgr",
	)
	if referenceErr != nil {
		return result, ErrExecutionReceiptIntegrity
	}
	if err := tx.Commit(); err != nil {
		return result, ErrLedgerUnavailable
	}
	return PayPalCompositePermissionGateResult{
		OperationID: operationID, GateStatus: "qualified", Outcome: EvidenceSufficient,
		Reason: evaluation.Reason, Blockers: []string{}, EvidenceReferences: append([]ReceiptReference(nil), composite.EvidenceReferences...),
		EvidenceReceiptID: evaluation.Evidence.ReceiptID, EvidenceSHA256: composite.EvidenceSHA256, GateReceipt: &receiptReference,
		CheckedAt: now.UTC(), ExpiresAt: cloneTime(evaluation.ExpiresAt), ProviderWritesEnabled: false,
	}, nil
}

func (l *Ledger) currentPayPalCompositePermissionAssessmentTx(
	ctx context.Context,
	tx *sql.Tx,
	target Target,
	policy FreshnessPolicy,
	now time.Time,
) (PayPalFirstPartyCompositeAssessment, error) {
	evidence, err := readCurrentPayPalPermissionEvidence(ctx, tx, target)
	if err != nil {
		return PayPalFirstPartyCompositeAssessment{}, err
	}
	var dashboard *paypalDashboardSellerAppReview
	var invoiceRead *paypalFirstPartyInvoiceReadReceipt
	if evidence.Identity != nil && evidence.Scopes != nil {
		dashboard, err = readCurrentPayPalDashboardReview(ctx, tx, target, *evidence.Identity, *evidence.Scopes)
		if err != nil {
			return PayPalFirstPartyCompositeAssessment{}, err
		}
		invoiceRead, err = l.readCurrentPayPalFirstPartyInvoiceReadReceipt(
			ctx, tx, target, dashboard, *evidence.Identity, *evidence.Scopes,
		)
		if err != nil {
			return PayPalFirstPartyCompositeAssessment{}, err
		}
	}
	var identity *paypalLIPPIdentityBinding
	if evidence.Identity != nil {
		identity = &paypalLIPPIdentityBinding{
			Evidence: *evidence.Identity, AccountType: evidence.Identity.AccountType,
			PayerIDFingerprintSHA256: evidence.Identity.AccountFingerprintSHA256,
		}
		identity.BindingEvidenceSHA256 = paypalCompositeIdentityDigest(*identity)
	}
	current := paypalFirstPartyCompositeCurrentReferences{}
	if dashboard != nil {
		current.Dashboard = dashboard.Reference
	}
	if evidence.Identity != nil {
		current.Identity = evidence.Identity.Reference
	}
	if evidence.Scopes != nil {
		current.Scopes = evidence.Scopes.Reference
	}
	if invoiceRead != nil {
		current.Permission = invoiceRead.Reference
	}
	return assessPayPalFirstPartyCompositeBinding(
		target, dashboard, identity, evidence.Scopes, invoiceRead, current, policy, now,
	), nil
}

// verifyPayPalCompositePermissionAtDispatch revalidates the same composite
// evidence immediately before the invoice POST. The durable dispatch decision
// still owns the six-gate entry; this last check only refuses a changed,
// revoked, or expired provider_permission receipt before network I/O.
func (linker *PayPalSandboxIdentityLinker) verifyPayPalCompositePermissionAtDispatch(
	ctx context.Context,
	dispatch frozenDraftDispatch,
	accountFingerprint string,
	now time.Time,
) error {
	if linker == nil || linker.Ledger == nil || ctx == nil || ctx.Err() != nil ||
		!operationIDPattern.MatchString(dispatch.OperationID) || !dispatchDecisionIDPattern.MatchString(dispatch.DecisionID) ||
		!validFingerprint(accountFingerprint) || now.IsZero() ||
		dispatch.AccountReference != payPalAccountReference(accountFingerprint) || !isSHA256Hex(dispatch.PayloadSHA256) {
		return ErrDraftNotReady
	}
	if nilPayPalCredentialProvider(linker.credentialProvider) || linker.redirectURI == "" {
		return ErrPayPalNotConfigured
	}
	client, _, err := newPayPalSandboxFromCredentialProviderAt(ctx, linker.ownerID, linker.credentialProvider, linker.redirectURI)
	if err != nil || client == nil {
		return ErrPayPalNotConfigured
	}
	defer client.clearTransientState()
	if client.baseURL != paypalSandboxBaseURL || client.credentialFingerprintValue() == "" {
		return ErrPayPalSandboxOnly
	}
	return linker.Ledger.verifyPayPalCompositePermissionAtDispatch(
		ctx, dispatch, accountFingerprint, client.credentialFingerprintValue(), payPalCompositePermissionFreshnessPolicy(), now.UTC(),
	)
}

func payPalCompositePermissionFreshnessPolicy() FreshnessPolicy {
	return FreshnessPolicy{
		ID: FreshnessPolicyID, IdentityMaxAge: 10 * time.Minute,
		ScopeMaxAge: 10 * time.Minute, PermissionMaxAge: 10 * time.Minute,
	}
}

func (l *Ledger) verifyPayPalCompositePermissionAtDispatch(
	ctx context.Context,
	dispatch frozenDraftDispatch,
	accountFingerprint string,
	credentialFingerprint string,
	policy FreshnessPolicy,
	now time.Time,
) error {
	if l == nil || l.db == nil || l.lock == nil || ctx == nil || ctx.Err() != nil || now.IsZero() ||
		!validFingerprint(accountFingerprint) || !validFingerprint(credentialFingerprint) {
		return ErrLedgerUnavailable
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return ErrExecutionReceiptIntegrity
	}
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		return ErrExecutionReceiptIntegrity
	}
	operation, err := loadOperation(ctx, tx, dispatch.OperationID)
	if err != nil || operation.operationType != "invoice.draft.create" || operation.environment != SandboxEnvironment ||
		operation.accountIdentity != payPalOperationAccountIdentity(accountFingerprint) ||
		operation.authorization != "consumed" || operation.execution != "may_have_sent" ||
		operation.payloadSHA256 != dispatch.PayloadSHA256 || !isSHA256Hex(operation.payloadSHA256) ||
		dispatch.ProviderRequestID != operation.operationID ||
		dispatch.InvoiceNumber != "BHG-"+strings.TrimPrefix(operation.operationID, "op_")[:20] {
		return ErrDraftNotReady
	}
	payloadDigest := sha256.Sum256(operation.payload)
	dispatchPayloadDigest := sha256.Sum256(dispatch.Payload)
	if hex.EncodeToString(payloadDigest[:]) != operation.payloadSHA256 || hex.EncodeToString(dispatchPayloadDigest[:]) != operation.payloadSHA256 {
		return ErrExecutionReceiptIntegrity
	}
	var attemptCount int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts WHERE attempt_id=? AND operation_id=?
		AND decision_id=? AND payload_sha256=? AND status='may_have_sent'`,
		dispatch.AttemptID, operation.operationID, dispatch.DecisionID, operation.payloadSHA256).Scan(&attemptCount); err != nil || attemptCount != 1 {
		return ErrDraftNotReady
	}
	var decisionOperationID, approvalID, decision string
	if err := tx.QueryRowContext(ctx, `SELECT operation_id, approval_id, decision FROM dispatch_decisions WHERE decision_id=?`,
		dispatch.DecisionID).Scan(&decisionOperationID, &approvalID, &decision); err != nil ||
		decisionOperationID != operation.operationID || decision != "permitted" || strings.TrimSpace(approvalID) == "" {
		return ErrDraftNotReady
	}
	currentGateReceipts, err := loadCurrentDispatchGateReceiptsTx(ctx, tx, operation, approvalID)
	if err != nil || !dispatchDecisionGateReceiptsMatchTx(ctx, tx, dispatch.DecisionID, currentGateReceipts) {
		return ErrDraftNotReady
	}
	composite, err := l.currentPayPalCompositePermissionAssessmentTx(ctx, tx, Target{
		Environment: SandboxEnvironment, AccountFingerprintSHA256: accountFingerprint,
		CredentialFingerprintSHA256: credentialFingerprint,
	}, policy, now)
	if err != nil {
		return ErrExecutionReceiptIntegrity
	}
	evaluation, qualified := payPalCompositePermissionGateEvaluation(operation, Target{
		Environment: SandboxEnvironment, AccountFingerprintSHA256: accountFingerprint,
		CredentialFingerprintSHA256: credentialFingerprint,
	}, composite, now)
	if !qualified || evaluation.Evidence == nil {
		return ErrPayPalQualificationEvidenceBlocked
	}
	var receipt dispatchGateReceipt
	if err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id, operation_id, gate_code, operation_type, environment,
		account_identity_sha256, payload_sha256, policy_id, policy_version, evaluator_id, outcome, reason_sha256,
		evidence_type, evidence_receipt_sha256, evidence_sha256, evidence_checked_at, evaluated_at, evaluated_at_unix_ns,
		expires_at, expires_at_unix_ns, receipt_sha256, history_sequence
		FROM dispatch_gate_receipts WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`,
		operation.operationID, gateProviderPermission).Scan(
		&receipt.ReceiptID, &receipt.OperationID, &receipt.GateCode, &receipt.OperationType, &receipt.Environment,
		&receipt.AccountIdentitySHA256, &receipt.PayloadSHA256, &receipt.PolicyID, &receipt.PolicyVersion,
		&receipt.EvaluatorID, &receipt.Outcome, &receipt.ReasonSHA256, &receipt.EvidenceType,
		&receipt.EvidenceReceiptSHA256, &receipt.EvidenceSHA256, &receipt.EvidenceCheckedAt, &receipt.EvaluatedAt,
		&receipt.EvaluatedAtUnixNS, &receipt.ExpiresAt, &receipt.ExpiresAtUnixNS,
		&receipt.ReceiptSHA256, &receipt.HistorySequence); err != nil {
		return ErrDraftNotReady
	}
	evidenceReceiptDigest := sha256.Sum256([]byte(evaluation.Evidence.ReceiptID))
	if receipt.EvidenceSHA256 != composite.EvidenceSHA256 ||
		receipt.EvidenceReceiptSHA256 != hex.EncodeToString(evidenceReceiptDigest[:]) {
		return ErrPayPalQualificationEvidenceBlocked
	}
	var boundID, boundSHA string
	if err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id, receipt_sha256 FROM dispatch_decision_gate_receipts
		WHERE decision_id=? AND gate_code=?`, dispatch.DecisionID, gateProviderPermission).Scan(&boundID, &boundSHA); err != nil ||
		boundID != receipt.ReceiptID || boundSHA != receipt.ReceiptSHA256 {
		return ErrPayPalQualificationEvidenceBlocked
	}
	return nil
}

func dispatchDecisionGateReceiptsMatchTx(
	ctx context.Context,
	tx *sql.Tx,
	decisionID string,
	current []dispatchDecisionGateReceipt,
) bool {
	if tx == nil || !dispatchDecisionIDPattern.MatchString(decisionID) || len(current) != len(requiredDispatchGates) {
		return false
	}
	bound := make(map[string]dispatchDecisionGateReceipt, len(requiredDispatchGates))
	rows, err := tx.QueryContext(ctx, `SELECT gate_code, gate_receipt_id, receipt_sha256
		FROM dispatch_decision_gate_receipts WHERE decision_id=?`, decisionID)
	if err != nil {
		return false
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var gateCode string
		var receipt dispatchDecisionGateReceipt
		if err := rows.Scan(&gateCode, &receipt.GateReceiptID, &receipt.ReceiptSHA256); err != nil {
			return false
		}
		receipt.GateCode = gateCode
		if _, exists := bound[gateCode]; exists {
			return false
		}
		bound[gateCode] = receipt
	}
	if rows.Err() != nil || len(bound) != len(requiredDispatchGates) {
		return false
	}
	for _, receipt := range current {
		prior, ok := bound[receipt.GateCode]
		if !ok || prior.GateReceiptID != receipt.GateReceiptID || prior.ReceiptSHA256 != receipt.ReceiptSHA256 {
			return false
		}
	}
	return true
}

// ApplyPayPalCompositePermissionGateResult applies the service-owned result to
// one in-memory provider_permission gate for the exact operation. It cannot
// alter any other gate or the overall provider-write boundary.
func ApplyPayPalCompositePermissionGateResult(
	gate *DispatchGate,
	operationID string,
	result PayPalCompositePermissionGateResult,
	now time.Time,
) bool {
	if gate == nil || gate.Code != gateProviderPermission || operationID == "" ||
		result.OperationID != operationID || result.GateStatus != "qualified" || result.Outcome != EvidenceSufficient ||
		result.ProviderWritesEnabled || result.GateReceipt == nil || !validReference(*result.GateReceipt, "dgr") ||
		!isSHA256Hex(result.EvidenceSHA256) || result.EvidenceReceiptID == "" ||
		result.CheckedAt.IsZero() || result.ExpiresAt == nil || !result.ExpiresAt.After(now) {
		return false
	}
	evaluation := DispatchGateEvaluation{
		GateCode: gateProviderPermission, EvaluatorID: EvaluatorID,
		Outcome: DispatchGateEvaluationQualified, Reason: result.Reason,
		Blocker:     "This result qualifies only provider_permission for the exact operation; the other five gates remain independent.",
		EvaluatedAt: result.CheckedAt.UTC(), ExpiresAt: cloneTime(result.ExpiresAt),
		Evidence: &DispatchGateEvidence{
			GateCode: gateProviderPermission, Type: ConnectedAccountPermissionEvidenceType,
			Label:     "Current owner-reviewed Sandbox seller/app binding",
			Summary:   "Dashboard Invoicing review, verified Business seller identity, matching REST app and Invoicing scopes, and exact read-only invoice access.",
			ReceiptID: result.EvidenceReceiptID, EvidenceSHA256: result.EvidenceSHA256,
			CheckedAt: timePointer(result.CheckedAt.UTC()),
		},
	}
	return ApplyDispatchGateEvaluation(gate, evaluation, now)
}

func payPalCompositePermissionGateEvaluation(
	operation storedOperation,
	target Target,
	composite PayPalFirstPartyCompositeAssessment,
	now time.Time,
) (DispatchGateEvaluation, bool) {
	evaluation := DispatchGateEvaluation{
		GateCode: gateProviderPermission, EvaluatorID: EvaluatorID,
		Outcome: DispatchGateEvaluationMissing, EvaluatedAt: now.UTC(),
		Reason: composite.Reason, Blocker: strings.Join(composite.Blockers, " "),
	}
	if operation.operationType != "invoice.draft.create" || operation.environment != SandboxEnvironment ||
		!operationIDPattern.MatchString(operation.operationID) || !validFingerprint(target.AccountFingerprintSHA256) ||
		!currentOperationUsesFingerprint(operation.accountIdentity) ||
		strings.TrimPrefix(operation.accountIdentity, "paypal-sandbox:") != target.AccountFingerprintSHA256 {
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The exact draft account does not match the selected current Sandbox seller."
		evaluation.Blocker = "Recheck seller identity for the operation's immutable account binding; do not reuse evidence from another merchant."
		return evaluation, false
	}
	payloadDigest := sha256.Sum256(operation.payload)
	if !isSHA256Hex(operation.payloadSHA256) || hex.EncodeToString(payloadDigest[:]) != operation.payloadSHA256 {
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The exact draft payload failed integrity verification."
		evaluation.Blocker = "Reload the immutable operation payload from the protected execution ledger."
		return evaluation, false
	}
	if composite.Outcome != EvidenceSufficient {
		evaluation.Outcome = payPalCompositeOutcomeToDispatchOutcome(composite.Outcome)
		return evaluation, false
	}
	if now.IsZero() || composite.CheckedAt.IsZero() || composite.CheckedAt.After(now) ||
		composite.FreshUntil == nil || !composite.FreshUntil.After(now) ||
		!composite.ReadEvidenceSufficient || !composite.InvoiceReadScopeObserved ||
		!composite.InvoiceReadWriteScopeObserved || composite.WriteAuthorityVerified ||
		composite.DispatchGateQualified || composite.ProviderWritesEnabled ||
		!isSHA256Hex(composite.EvidenceSHA256) || len(composite.EvidenceReferences) != 4 {
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The composite seller/app evidence is incomplete, stale, or outside its read-only policy boundary."
		evaluation.Blocker = "Rebuild the current four-receipt seller/app composite for this exact draft; operation-proof receipts cannot substitute for these sources."
		return evaluation, false
	}
	var exactReadReceiptID string
	seen := make(map[string]bool, 4)
	for _, reference := range composite.EvidenceReferences {
		prefix := strings.SplitN(reference.ReceiptID, "_", 2)[0]
		if !validReference(reference, prefix) || seen[prefix] {
			evaluation.Outcome = DispatchGateEvaluationContradictory
			evaluation.Reason = "The composite seller/app receipt set is malformed or ambiguous."
			evaluation.Blocker = "Require one history-verified dashboard, LIPP identity, OAuth scope, and exact-invoice GET receipt."
			return evaluation, false
		}
		seen[prefix] = true
		if prefix == "ppr" {
			exactReadReceiptID = reference.ReceiptID
		}
	}
	for _, prefix := range []string{"pda", "pai", "psc", "ppr"} {
		if !seen[prefix] {
			evaluation.Outcome = DispatchGateEvaluationMissing
			evaluation.Reason = "A required owner-reviewed seller/app receipt is missing."
			evaluation.Blocker = "Require the exact current dashboard, LIPP, token app/scope, and selected-invoice read evidence set."
			return evaluation, false
		}
	}
	if exactReadReceiptID == "" {
		evaluation.Outcome = DispatchGateEvaluationMissing
		evaluation.Reason = "The exact selected-invoice GET receipt is missing."
		evaluation.Blocker = "Complete a fresh owner-consented read of the exact selected Sandbox invoice before evaluating this draft."
		return evaluation, false
	}
	checkedAt := composite.CheckedAt.UTC()
	evaluation.Outcome = DispatchGateEvaluationQualified
	evaluation.Reason = "The current owner-reviewed Sandbox seller/app composite matches this exact draft's merchant and app, with both Invoicing scopes and an exact successful read-only invoice GET."
	evaluation.Blocker = "This receipt qualifies only provider_permission for this exact operation and freshness window; the other five gates and a separate exact-action approval remain required."
	evaluation.ExpiresAt = cloneTime(composite.FreshUntil)
	evaluation.Evidence = &DispatchGateEvidence{
		GateCode: gateProviderPermission, Type: ConnectedAccountPermissionEvidenceType,
		Label:     "Current owner-reviewed Sandbox seller/app binding",
		Summary:   "Dashboard Invoicing review, verified Business seller identity, matching REST app and Invoicing scopes, and exact read-only invoice access; no PayPal-origin role assertion.",
		ReceiptID: exactReadReceiptID, EvidenceSHA256: composite.EvidenceSHA256, CheckedAt: &checkedAt,
	}
	return evaluation, true
}

func payPalCompositeOutcomeToDispatchOutcome(outcome Outcome) DispatchGateEvaluationOutcome {
	switch outcome {
	case EvidenceMissing:
		return DispatchGateEvaluationMissing
	case EvidenceStale:
		return DispatchGateEvaluationStale
	case EvidenceContradictory, EvidenceWrongAccount, EvidenceWrongCredential, EvidenceInsufficientScope,
		EvidencePermissionDenied, EvidenceRevoked:
		return DispatchGateEvaluationContradictory
	default:
		return DispatchGateEvaluationUnavailable
	}
}

func currentOperationUsesFingerprint(accountIdentity string) bool {
	const prefix = "paypal-sandbox:"
	return strings.HasPrefix(accountIdentity, prefix) && validFingerprint(strings.TrimPrefix(accountIdentity, prefix))
}

func unavailablePayPalCompositePermissionGateResult(operationID string, now time.Time, reason, blocker string) PayPalCompositePermissionGateResult {
	return PayPalCompositePermissionGateResult{
		OperationID: operationID, GateStatus: "not_qualified", Outcome: EvidenceUnavailable,
		Reason: reason, Blockers: []string{blocker}, EvidenceReferences: []ReceiptReference{},
		CheckedAt: now.UTC(), ProviderWritesEnabled: false,
	}
}
