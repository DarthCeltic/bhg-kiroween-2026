package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const paypalDraftCapability = "invoice.draft.create"

// SyntheticPayPalDraftApprovalAction returns the server-built exact action
// only when the current qualified credential, Sandbox identity, and local
// BHG capability still match the reserved synthetic draft. It does not create
// an approval or contact PayPal.
func (linker *PayPalSandboxIdentityLinker) SyntheticPayPalDraftApprovalAction(ctx context.Context, operationID string) (authority.OwnerAction, error) {
	action, _, _, err := linker.syntheticPayPalDraftApprovalBinding(ctx, operationID)
	return action, err
}

func (linker *PayPalSandboxIdentityLinker) syntheticPayPalDraftApprovalBinding(ctx context.Context, operationID string) (authority.OwnerAction, string, PayPalSandboxAccountIdentityStatus, error) {
	if linker == nil || linker.Ledger == nil {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, ErrLedgerUnavailable
	}
	client, _, err := linker.clientFromEnvironment()
	if err != nil {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, err
	}
	if err := client.requireExternalRequests(); err != nil {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, err
	}
	credentialFingerprint := client.credentialFingerprintValue()
	identity, err := linker.Ledger.latestPayPalSandboxAccountIdentity(ctx, credentialFingerprint)
	if err != nil || !identity.VerifiedAccount {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, ErrPayPalDraftReviewCapabilityRequired
	}
	capability, err := linker.Ledger.currentPayPalDraftCapability(ctx, credentialFingerprint, identity)
	if err != nil {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, err
	}
	if !capability.Active {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, ErrPayPalDraftReviewCapabilityRequired
	}
	review, err := linker.Ledger.LoadSyntheticPayPalDraftReview(ctx, operationID)
	if err != nil {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, err
	}
	if review.accountIdentity != payPalOperationAccountIdentity(identity.accountFingerprintSHA256) {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, ErrPayPalDraftReviewCapabilityRequired
	}
	action, err := review.OwnerAction()
	if err != nil {
		return authority.OwnerAction{}, "", PayPalSandboxAccountIdentityStatus{}, err
	}
	return action, credentialFingerprint, identity, nil
}

// ApproveSyntheticPayPalDraft records a one-use approval only after the owner
// proof matches the latest account-bound action and active BHG capability.
// Dispatch remains governed by the independent six-gate readiness checks.
func (linker *PayPalSandboxIdentityLinker) ApproveSyntheticPayPalDraft(ctx context.Context, operationID string, proof authority.VerifiedOwnerAction) (PayPalDraftApprovalReceipt, error) {
	action, credentialFingerprint, identity, err := linker.syntheticPayPalDraftApprovalBinding(ctx, operationID)
	if err != nil {
		return PayPalDraftApprovalReceipt{}, err
	}
	if !proof.Matches(action) {
		return PayPalDraftApprovalReceipt{}, ErrApprovalRejected
	}
	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	validateBinding := func(ctx context.Context, tx *sql.Tx, operation storedOperation) error {
		if tx == nil || operation.accountIdentity != payPalOperationAccountIdentity(identity.accountFingerprintSHA256) {
			return ErrPayPalDraftReviewCapabilityRequired
		}
		if err := requireCurrentIdentityReceipt(ctx, tx, credentialFingerprint, identity); err != nil {
			return err
		}
		var latestCheckID string
		if err := tx.QueryRowContext(ctx, `SELECT check_id FROM paypal_account_identity_checks
			WHERE environment='sandbox' AND credential_fingerprint_sha256=?
			ORDER BY checked_at DESC, check_id DESC LIMIT 1`, credentialFingerprint).Scan(&latestCheckID); err != nil || latestCheckID != identity.CheckID {
			return ErrPayPalDraftCapabilityIdentityRequired
		}
		capability, err := loadPayPalDraftCapability(ctx, tx, credentialFingerprint, identity.accountFingerprintSHA256)
		if err != nil || !capability.Active || capability.GrantID == "" || capability.IdentityCheckID != identity.CheckID {
			return ErrPayPalDraftReviewCapabilityRequired
		}
		return appendCurrentPayPalDraftCapabilityReceiptTx(ctx, tx, operation, credentialFingerprint, identity, capability, expiresAt)
	}
	approval, err := linker.Ledger.approveDraftWithVerifiedOwnerAction(ctx, operationID, expiresAt, proof, validateBinding)
	if err != nil {
		return PayPalDraftApprovalReceipt{}, err
	}
	return PayPalDraftApprovalReceipt{
		OperationID: operationID, ApprovalID: approval.ApprovalID,
		AccountReference: payPalOperationAccountReference(payPalOperationAccountIdentity(identity.accountFingerprintSHA256)),
		Authorization:    "approved", Execution: "pending",
		CreatedAt: approval.CreatedAt, ExpiresAt: approval.ExpiresAt, ProviderContacted: false,
		DispatchReadiness: ReadDispatchReadiness(),
	}, nil
}

// ApproveAndCreateSyntheticPayPalDraft is the ordinary execution-owned
// one-click completion path. The owner proof binds the same exact action as
// the review; approval, its hash-only nonce, current receipts, and the
// may_have_sent attempt are committed atomically before the provider boundary.
func (linker *PayPalSandboxIdentityLinker) ApproveAndCreateSyntheticPayPalDraft(ctx context.Context, operationID string, proof authority.VerifiedOwnerAction) (PayPalDraftCreateReceipt, error) {
	var empty PayPalDraftCreateReceipt
	action, credentialFingerprint, identity, err := linker.syntheticPayPalDraftApprovalBinding(ctx, operationID)
	if err != nil {
		return empty, err
	}
	if !proof.Matches(action) {
		return empty, ErrApprovalRejected
	}
	client, _, err := linker.clientFromEnvironment()
	if err != nil {
		return empty, err
	}
	defer client.clearTransientState()
	if err := client.requireExternalRequests(); err != nil {
		return empty, err
	}
	review, err := linker.Ledger.LoadSyntheticPayPalDraftReview(ctx, operationID)
	if err != nil {
		return empty, err
	}
	client.requireProviderPermissionRecheck = true
	client.providerPermissionRecheck = func(ctx context.Context, dispatch frozenDraftDispatch) error {
		if dispatch.OperationID != operationID || dispatch.PayloadSHA256 != review.PayloadSHA256 ||
			dispatch.AccountReference != payPalAccountReference(identity.accountFingerprintSHA256) {
			return ErrDraftNotReady
		}
		return linker.verifyPayPalCompositePermissionAtDispatch(ctx, dispatch, identity.accountFingerprintSHA256, time.Now().UTC())
	}
	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	validateBinding := func(ctx context.Context, tx *sql.Tx, operation storedOperation) error {
		if tx == nil || operation.accountIdentity != payPalOperationAccountIdentity(identity.accountFingerprintSHA256) {
			return ErrPayPalDraftReviewCapabilityRequired
		}
		if err := requireCurrentIdentityReceipt(ctx, tx, credentialFingerprint, identity); err != nil {
			return err
		}
		var latestCheckID string
		if err := tx.QueryRowContext(ctx, `SELECT check_id FROM paypal_account_identity_checks
			WHERE environment='sandbox' AND credential_fingerprint_sha256=?
			ORDER BY checked_at DESC, check_id DESC LIMIT 1`, credentialFingerprint).Scan(&latestCheckID); err != nil || latestCheckID != identity.CheckID {
			return ErrPayPalDraftCapabilityIdentityRequired
		}
		capability, err := loadPayPalDraftCapability(ctx, tx, credentialFingerprint, identity.accountFingerprintSHA256)
		if err != nil || !capability.Active || capability.GrantID == "" || capability.IdentityCheckID != identity.CheckID {
			return ErrPayPalDraftReviewCapabilityRequired
		}
		return appendCurrentPayPalDraftCapabilityReceiptTx(ctx, tx, operation, credentialFingerprint, identity, capability, expiresAt)
	}
	invoice, approvalID, err := linker.Ledger.approveAndDispatchDraftWithVerifiedOwnerAction(
		ctx, client, operationID, expiresAt, proof, validateBinding,
		payPalOperationAccountIdentity(identity.accountFingerprintSHA256),
	)
	if err != nil {
		return empty, err
	}
	return PayPalDraftCreateReceipt{
		OperationID: operationID, ApprovalID: approvalID,
		AccountReference:  payPalOperationAccountReference(payPalOperationAccountIdentity(identity.accountFingerprintSHA256)),
		ProviderInvoiceID: invoice.ID, InvoiceNumber: invoice.Detail.InvoiceNumber,
		ProviderStatus: invoice.Status, PayloadSHA256: review.PayloadSHA256,
		ReadbackVerified: true, ProviderContacted: true, CompletedAt: time.Now().UTC(),
	}, nil
}

var (
	ErrPayPalDraftCapabilityConsentRequired  = errors.New("explicit BHG capability consent is required")
	ErrPayPalDraftCapabilityIdentityRequired = errors.New("a linked Sandbox account identity is required")
	ErrPayPalDraftCapabilityNotFound         = errors.New("PayPal draft capability grant was not found")
)

type PayPalDraftCapabilityStatus struct {
	Configured       bool       `json:"configured"`
	LinkedAccount    bool       `json:"linked_account"`
	Capability       string     `json:"capability"`
	Environment      string     `json:"environment"`
	Active           bool       `json:"active"`
	GrantID          string     `json:"grant_id,omitempty"`
	AccountReference string     `json:"account_reference,omitempty"`
	IdentityCheckID  string     `json:"identity_check_id,omitempty"`
	EvidenceSHA256   string     `json:"evidence_sha256,omitempty"`
	GrantedAt        *time.Time `json:"granted_at,omitempty"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
}

type paypalDraftCapabilityGrantMaterial struct {
	Domain                   string `json:"domain"`
	Version                  int    `json:"version"`
	GrantID                  string `json:"grant_id"`
	Capability               string `json:"capability"`
	Environment              string `json:"environment"`
	CredentialFingerprintSHA string `json:"credential_fingerprint_sha256"`
	AccountFingerprintSHA    string `json:"account_fingerprint_sha256"`
	IdentityCheckID          string `json:"identity_check_id"`
	IdentityEvidenceSHA256   string `json:"identity_evidence_sha256"`
	GrantedAt                string `json:"granted_at"`
}

type paypalDraftCapabilityRevocationMaterial struct {
	Domain              string `json:"domain"`
	Version             int    `json:"version"`
	RevocationID        string `json:"revocation_id"`
	GrantID             string `json:"grant_id"`
	GrantEvidenceSHA256 string `json:"grant_evidence_sha256"`
	RevokedAt           string `json:"revoked_at"`
}

func (l *Ledger) grantPayPalDraftCapability(ctx context.Context, credentialFingerprint string, identity PayPalSandboxAccountIdentityStatus, confirmed bool) (PayPalDraftCapabilityStatus, error) {
	if !confirmed {
		return PayPalDraftCapabilityStatus{}, ErrPayPalDraftCapabilityConsentRequired
	}
	if l == nil || l.db == nil || l.lock == nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	if !isSHA256(credentialFingerprint) || !payPalIdentityCheckIDPattern.MatchString(identity.CheckID) ||
		!isSHA256(identity.accountFingerprintSHA256) || identity.AccountReference != payPalAccountReference(identity.accountFingerprintSHA256) ||
		!isSHA256(identity.EvidenceSHA256) || identity.CheckedAt.IsZero() || !validPayPalAccountType(identity.AccountType) ||
		identity.EvidenceSHA256 != payPalIdentityEvidenceDigest(identity, credentialFingerprint) {
		return PayPalDraftCapabilityStatus{}, ErrPayPalDraftCapabilityIdentityRequired
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	if _, err := l.VerifyExecutionReceiptChain(ctx); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("begin PayPal draft capability grant: %w", ErrLedgerUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireCurrentIdentityReceipt(ctx, tx, credentialFingerprint, identity); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	current, err := loadPayPalDraftCapability(ctx, tx, credentialFingerprint, identity.accountFingerprintSHA256)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	if current.Active {
		return current, nil
	}
	grantID, err := newExecutionID("cap")
	if err != nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	now := time.Now().UTC()
	grantedAt := now.Format(time.RFC3339Nano)
	material := paypalDraftCapabilityGrantMaterial{
		Domain: "bhg.paypal.draft-capability.grant", Version: 1, GrantID: grantID,
		Capability: paypalDraftCapability, Environment: "sandbox",
		CredentialFingerprintSHA: credentialFingerprint, AccountFingerprintSHA: identity.accountFingerprintSHA256,
		IdentityCheckID: identity.CheckID, IdentityEvidenceSHA256: identity.EvidenceSHA256, GrantedAt: grantedAt,
	}
	evidenceSHA, err := digestJSON(material)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "paypal.draft_capability.granted", grantID, evidenceSHA, grantedAt)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("record PayPal draft capability grant: %w", ErrLedgerUnavailable)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO paypal_draft_capability_grants(
		grant_id, capability, environment, credential_fingerprint_sha256, account_fingerprint_sha256,
		identity_check_id, identity_evidence_sha256, evidence_sha256, history_sequence, granted_at
	) VALUES (?, ?, 'sandbox', ?, ?, ?, ?, ?, ?, ?)`, grantID, paypalDraftCapability,
		credentialFingerprint, identity.accountFingerprintSHA256, identity.CheckID, identity.EvidenceSHA256,
		evidenceSHA, historySequence, grantedAt); err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("store PayPal draft capability grant: %w", ErrLedgerUnavailable)
	}
	if err := tx.Commit(); err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("commit PayPal draft capability grant: %w", ErrLedgerUnavailable)
	}
	return PayPalDraftCapabilityStatus{
		Configured: true, LinkedAccount: true, Capability: paypalDraftCapability, Environment: "sandbox",
		Active: true, GrantID: grantID, AccountReference: identity.AccountReference,
		IdentityCheckID: identity.CheckID, EvidenceSHA256: evidenceSHA, GrantedAt: &now,
	}, nil
}

func (l *Ledger) revokePayPalDraftCapability(ctx context.Context, grantID string, confirmed bool) (PayPalDraftCapabilityStatus, error) {
	if !confirmed {
		return PayPalDraftCapabilityStatus{}, ErrPayPalDraftCapabilityConsentRequired
	}
	if l == nil || l.db == nil || l.lock == nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	if _, err := l.VerifyExecutionReceiptChain(ctx); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("begin PayPal draft capability revocation: %w", ErrLedgerUnavailable)
	}
	defer func() { _ = tx.Rollback() }()
	var status PayPalDraftCapabilityStatus
	var credentialFingerprint, accountFingerprint, identityCheckID, identityEvidenceSHA, evidenceSHA, grantedAt string
	var revocationID, revokedAt sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT grant.capability, grant.environment, grant.credential_fingerprint_sha256,
		grant.account_fingerprint_sha256, grant.identity_check_id, grant.identity_evidence_sha256,
		grant.evidence_sha256, grant.granted_at, revocation.revocation_id, revocation.revoked_at
		FROM paypal_draft_capability_grants AS grant
		LEFT JOIN paypal_draft_capability_revocations AS revocation ON revocation.grant_id=grant.grant_id
		WHERE grant.grant_id=?`, grantID).Scan(&status.Capability, &status.Environment,
		&credentialFingerprint, &accountFingerprint, &identityCheckID, &identityEvidenceSHA,
		&evidenceSHA, &grantedAt, &revocationID, &revokedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PayPalDraftCapabilityStatus{}, ErrPayPalDraftCapabilityNotFound
		}
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	status.Configured = true
	status.LinkedAccount = true
	status.GrantID = grantID
	status.AccountReference = payPalAccountReference(accountFingerprint)
	status.IdentityCheckID = identityCheckID
	status.EvidenceSHA256 = evidenceSHA
	parsedGrantedAt, err := time.Parse(time.RFC3339Nano, grantedAt)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, ErrExecutionReceiptIntegrity
	}
	status.GrantedAt = &parsedGrantedAt
	if revocationID.Valid {
		parsedRevokedAt, err := time.Parse(time.RFC3339Nano, revokedAt.String)
		if err != nil {
			return PayPalDraftCapabilityStatus{}, ErrExecutionReceiptIntegrity
		}
		status.RevokedAt = &parsedRevokedAt
		return status, nil
	}
	revocationIDText, err := newExecutionID("rev")
	if err != nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	now := time.Now().UTC()
	revokedAtText := now.Format(time.RFC3339Nano)
	revocationDigest, err := digestJSON(paypalDraftCapabilityRevocationMaterial{
		Domain: "bhg.paypal.draft-capability.revocation", Version: 1,
		RevocationID: revocationIDText, GrantID: grantID, GrantEvidenceSHA256: evidenceSHA,
		RevokedAt: revokedAtText,
	})
	if err != nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "paypal.draft_capability.revoked", revocationIDText, revocationDigest, revokedAtText)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("record PayPal draft capability revocation: %w", ErrLedgerUnavailable)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO paypal_draft_capability_revocations(
		revocation_id, grant_id, evidence_sha256, history_sequence, revoked_at
	) VALUES (?, ?, ?, ?, ?)`, revocationIDText, grantID, revocationDigest, historySequence, revokedAtText); err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("store PayPal draft capability revocation: %w", ErrLedgerUnavailable)
	}
	if err := revokePayPalDraftCapabilityGateReceiptsTx(ctx, tx, grantID, accountFingerprint, revocationDigest, now); err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("revoke operation-scoped PayPal capability receipts: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return PayPalDraftCapabilityStatus{}, fmt.Errorf("commit PayPal draft capability revocation: %w", ErrLedgerUnavailable)
	}
	status.Active = false
	status.RevokedAt = &now
	return status, nil
}

// appendCurrentPayPalDraftCapabilityReceiptTx binds the latest verified local
// grant to this one draft operation. It does not alter read-only global gate
// readiness or qualify any other execution gate.
func appendCurrentPayPalDraftCapabilityReceiptTx(
	ctx context.Context,
	tx *sql.Tx,
	operation storedOperation,
	credentialFingerprint string,
	identity PayPalSandboxAccountIdentityStatus,
	capability PayPalDraftCapabilityStatus,
	approvalExpiresAt time.Time,
) error {
	if tx == nil || !isSHA256(credentialFingerprint) || !isSHA256(identity.accountFingerprintSHA256) ||
		operation.operationType != "invoice.draft.create" || operation.environment != SandboxEnvironment ||
		operation.accountIdentity != payPalOperationAccountIdentity(identity.accountFingerprintSHA256) ||
		!capability.Active || capability.GrantID == "" || capability.IdentityCheckID != identity.CheckID ||
		!isSHA256Hex(capability.EvidenceSHA256) || capability.GrantedAt == nil || capability.GrantedAt.IsZero() {
		return ErrPayPalDraftReviewCapabilityRequired
	}
	if _, _, err := verifyPayPalDraftCapabilityHistory(ctx, tx); err != nil {
		return err
	}
	if err := requireCurrentIdentityReceipt(ctx, tx, credentialFingerprint, identity); err != nil {
		return err
	}
	var latestCheckID string
	if err := tx.QueryRowContext(ctx, `SELECT check_id FROM paypal_account_identity_checks
		WHERE environment='sandbox' AND credential_fingerprint_sha256=?
		ORDER BY checked_at DESC, check_id DESC LIMIT 1`, credentialFingerprint).Scan(&latestCheckID); err != nil || latestCheckID != identity.CheckID {
		return ErrPayPalDraftCapabilityIdentityRequired
	}
	latest, err := loadPayPalDraftCapability(ctx, tx, credentialFingerprint, identity.accountFingerprintSHA256)
	if err != nil || !latest.Active || latest.GrantID != capability.GrantID ||
		latest.IdentityCheckID != identity.CheckID || latest.EvidenceSHA256 != capability.EvidenceSHA256 ||
		latest.GrantedAt == nil || !latest.GrantedAt.Equal(*capability.GrantedAt) {
		return ErrPayPalDraftReviewCapabilityRequired
	}
	now := time.Now().UTC()
	approvalExpiresAt = approvalExpiresAt.UTC()
	if !approvalExpiresAt.After(now) || capability.GrantedAt.After(now) {
		return ErrPayPalDraftReviewCapabilityRequired
	}
	expiresAt := approvalExpiresAt
	if freshUntil := now.Add(5 * time.Minute); freshUntil.Before(expiresAt) {
		expiresAt = freshUntil
	}
	policy, ok := dispatchGateEvaluationPolicyFor(gateUserCapability)
	if !ok {
		return ErrDraftNotReady
	}
	checkedAt := capability.GrantedAt.UTC()
	_, err = appendDispatchGateEvaluationTx(ctx, tx, operation, DispatchGateEvaluation{
		GateCode: gateUserCapability, EvaluatorID: policy.evaluatorID,
		Outcome:     DispatchGateEvaluationQualified,
		Reason:      "A history-verified BHG-local invoice-draft grant is active for this exact operation and account; provider permission and every other gate remain independent.",
		Blocker:     "This local capability receipt does not authorize provider dispatch.",
		EvaluatedAt: now, ExpiresAt: &expiresAt,
		Evidence: &DispatchGateEvidence{
			GateCode: gateUserCapability, Type: policy.evidenceType,
			Label:     "Current local BHG capability grant",
			Summary:   "Active local invoice.draft.create grant for this linked Sandbox account; not provider permission.",
			ReceiptID: capability.GrantID, EvidenceSHA256: capability.EvidenceSHA256,
			CheckedAt: &checkedAt,
		},
	})
	if err != nil {
		return err
	}
	return nil
}

// revokePayPalDraftCapabilityGateReceiptsTx revokes only per-operation
// user_capability receipts that reference this exact local grant and account.
// It leaves other gate projections and read-only readiness wiring untouched.
func revokePayPalDraftCapabilityGateReceiptsTx(
	ctx context.Context,
	tx *sql.Tx,
	grantID string,
	accountFingerprint string,
	revocationEvidenceSHA string,
	at time.Time,
) error {
	if tx == nil || grantID == "" || !isSHA256(accountFingerprint) ||
		!isSHA256Hex(revocationEvidenceSHA) || at.IsZero() {
		return ErrDraftNotReady
	}
	grantDigest := sha256.Sum256([]byte(grantID))
	accountIdentityDigest := sha256.Sum256([]byte(payPalOperationAccountIdentity(accountFingerprint)))
	rows, err := tx.QueryContext(ctx, `SELECT gate_receipt_id FROM dispatch_gate_receipts
		WHERE gate_code=? AND evidence_receipt_sha256=? AND account_identity_sha256=?
		ORDER BY history_sequence`, gateUserCapability, hex.EncodeToString(grantDigest[:]),
		hex.EncodeToString(accountIdentityDigest[:]))
	if err != nil {
		return ErrLedgerUnavailable
	}
	var receiptIDs []string
	for rows.Next() {
		var receiptID string
		if err := rows.Scan(&receiptID); err != nil {
			_ = rows.Close()
			return ErrLedgerUnavailable
		}
		receiptIDs = append(receiptIDs, receiptID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return ErrLedgerUnavailable
	}
	if err := rows.Close(); err != nil {
		return ErrLedgerUnavailable
	}
	for _, receiptID := range receiptIDs {
		if err := revokeDispatchGateReceiptTx(ctx, tx, receiptID, "capability_revoked", revocationEvidenceSHA, at); err != nil {
			return err
		}
	}
	return nil
}

func (l *Ledger) currentPayPalDraftCapability(ctx context.Context, credentialFingerprint string, identity PayPalSandboxAccountIdentityStatus) (PayPalDraftCapabilityStatus, error) {
	status := PayPalDraftCapabilityStatus{
		Configured: true, LinkedAccount: true, Capability: paypalDraftCapability, Environment: "sandbox",
		AccountReference: identity.AccountReference, IdentityCheckID: identity.CheckID,
	}
	if l == nil || l.db == nil || l.lock == nil || !isSHA256(credentialFingerprint) || !isSHA256(identity.accountFingerprintSHA256) {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	if err := requireAvailableLedger(ctx, l); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	if _, err := l.VerifyExecutionReceiptChain(ctx); err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	grant, err := loadPayPalDraftCapability(ctx, l.db, credentialFingerprint, identity.accountFingerprintSHA256)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, err
	}
	if grant.GrantID != "" {
		grant.Configured = true
		grant.LinkedAccount = true
		grant.Capability = paypalDraftCapability
		grant.Environment = "sandbox"
		grant.AccountReference = identity.AccountReference
		return grant, nil
	}
	return status, nil
}

func loadPayPalDraftCapability(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, credentialFingerprint, accountFingerprint string) (PayPalDraftCapabilityStatus, error) {
	var status PayPalDraftCapabilityStatus
	var evidenceSHA, identityCheckID, grantedAt string
	var revocationID, revokedAt sql.NullString
	var storedCredentialFingerprint, storedAccountFingerprint, identityEvidenceSHA string
	err := queryer.QueryRowContext(ctx, `SELECT grant.grant_id, grant.credential_fingerprint_sha256,
		grant.account_fingerprint_sha256, grant.identity_check_id, grant.identity_evidence_sha256,
		grant.evidence_sha256, grant.granted_at, revocation.revocation_id, revocation.revoked_at
		FROM paypal_draft_capability_grants AS grant
		LEFT JOIN paypal_draft_capability_revocations AS revocation ON revocation.grant_id=grant.grant_id
		WHERE grant.credential_fingerprint_sha256=? AND grant.account_fingerprint_sha256=?
		ORDER BY grant.granted_at DESC, grant.grant_id DESC LIMIT 1`, credentialFingerprint, accountFingerprint).
		Scan(&status.GrantID, &storedCredentialFingerprint, &storedAccountFingerprint,
			&identityCheckID, &identityEvidenceSHA, &evidenceSHA, &grantedAt, &revocationID, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PayPalDraftCapabilityStatus{}, nil
	}
	if err != nil {
		return PayPalDraftCapabilityStatus{}, ErrLedgerUnavailable
	}
	parsedGrantedAt, err := time.Parse(time.RFC3339Nano, grantedAt)
	if err != nil {
		return PayPalDraftCapabilityStatus{}, ErrExecutionReceiptIntegrity
	}
	status.Configured = true
	status.LinkedAccount = true
	status.Capability = paypalDraftCapability
	status.Environment = "sandbox"
	status.AccountReference = payPalAccountReference(storedAccountFingerprint)
	status.IdentityCheckID = identityCheckID
	status.EvidenceSHA256 = evidenceSHA
	status.GrantedAt = &parsedGrantedAt
	status.Active = !revocationID.Valid
	if revocationID.Valid {
		parsedRevokedAt, err := time.Parse(time.RFC3339Nano, revokedAt.String)
		if err != nil {
			return PayPalDraftCapabilityStatus{}, ErrExecutionReceiptIntegrity
		}
		status.RevokedAt = &parsedRevokedAt
	}
	if !isSHA256(storedCredentialFingerprint) || !isSHA256(storedAccountFingerprint) ||
		!payPalIdentityCheckIDPattern.MatchString(identityCheckID) || !isSHA256(identityEvidenceSHA) || !isSHA256(evidenceSHA) {
		return PayPalDraftCapabilityStatus{}, ErrExecutionReceiptIntegrity
	}
	return status, nil
}

func requireCurrentIdentityReceipt(ctx context.Context, tx *sql.Tx, credentialFingerprint string, identity PayPalSandboxAccountIdentityStatus) error {
	var accountFingerprint, evidenceSHA string
	if err := tx.QueryRowContext(ctx, `SELECT account_fingerprint_sha256, evidence_sha256
		FROM paypal_account_identity_checks WHERE check_id=? AND credential_fingerprint_sha256=?`,
		identity.CheckID, credentialFingerprint).Scan(&accountFingerprint, &evidenceSHA); err != nil {
		return ErrPayPalDraftCapabilityIdentityRequired
	}
	if accountFingerprint != identity.accountFingerprintSHA256 || evidenceSHA != identity.EvidenceSHA256 {
		return ErrPayPalDraftCapabilityIdentityRequired
	}
	return nil
}

func requireAvailableLedger(ctx context.Context, ledger *Ledger) error {
	quarantined, err := ledger.RestoreQuarantined(ctx)
	if err != nil {
		return fmt.Errorf("check execution ledger quarantine: %w", ErrLedgerUnavailable)
	}
	if quarantined {
		return ErrLedgerQuarantined
	}
	return nil
}

func verifyPayPalDraftCapabilityHistory(ctx context.Context, tx *sql.Tx) (int, int, error) {
	grantRows, err := tx.QueryContext(ctx, `SELECT grant.grant_id, grant.capability, grant.environment,
		grant.credential_fingerprint_sha256, grant.account_fingerprint_sha256, grant.identity_check_id,
		grant.identity_evidence_sha256, grant.evidence_sha256, grant.history_sequence, grant.granted_at,
		COALESCE(identity.credential_fingerprint_sha256, ''), COALESCE(identity.account_fingerprint_sha256, ''),
		COALESCE(identity.account_type, ''), COALESCE(identity.verified_account, -1),
		COALESCE(identity.evidence_sha256, ''), COALESCE(identity.checked_at, ''),
		COALESCE(event.event_kind, ''), COALESCE(event.entity_id, ''), COALESCE(event.detail_sha256, ''), COALESCE(event.occurred_at, '')
		FROM paypal_draft_capability_grants AS grant
		LEFT JOIN paypal_account_identity_checks AS identity ON identity.check_id=grant.identity_check_id
		LEFT JOIN history_events AS event ON event.sequence=grant.history_sequence
		ORDER BY grant.history_sequence`)
	if err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	grantsChecked := 0
	for grantRows.Next() {
		var grantID, capability, environment, credentialFingerprint, accountFingerprint string
		var identityCheckID, identityEvidenceSHA, evidenceSHA, grantedAt string
		var identityCredentialFingerprint, identityAccountFingerprint, identityAccountType, actualIdentityEvidenceSHA, identityCheckedAt string
		var identityVerified int
		var eventKind, eventEntity, eventDetailSHA, eventAt string
		var historySequence int64
		if err := grantRows.Scan(&grantID, &capability, &environment, &credentialFingerprint, &accountFingerprint,
			&identityCheckID, &identityEvidenceSHA, &evidenceSHA, &historySequence, &grantedAt,
			&identityCredentialFingerprint, &identityAccountFingerprint, &identityAccountType, &identityVerified,
			&actualIdentityEvidenceSHA, &identityCheckedAt,
			&eventKind, &eventEntity, &eventDetailSHA, &eventAt); err != nil {
			_ = grantRows.Close()
			return 0, 0, ErrLedgerUnavailable
		}
		expectedSHA, digestErr := digestJSON(paypalDraftCapabilityGrantMaterial{
			Domain: "bhg.paypal.draft-capability.grant", Version: 1, GrantID: grantID,
			Capability: capability, Environment: environment,
			CredentialFingerprintSHA: credentialFingerprint, AccountFingerprintSHA: accountFingerprint,
			IdentityCheckID: identityCheckID, IdentityEvidenceSHA256: identityEvidenceSHA, GrantedAt: grantedAt,
		})
		checkedAt, checkedAtErr := time.Parse(time.RFC3339Nano, identityCheckedAt)
		identityStatus := PayPalSandboxAccountIdentityStatus{
			CheckID: identityCheckID, CheckedAt: checkedAt, AccountReference: payPalAccountReference(identityAccountFingerprint),
			AccountType: identityAccountType, VerifiedAccount: identityVerified == 1,
			EvidenceSHA256: actualIdentityEvidenceSHA, accountFingerprintSHA256: identityAccountFingerprint,
		}
		identityEvidenceValid := checkedAtErr == nil && (identityVerified == 0 || identityVerified == 1) &&
			validPayPalAccountType(identityAccountType) &&
			actualIdentityEvidenceSHA == payPalIdentityEvidenceDigest(identityStatus, identityCredentialFingerprint)
		if digestErr != nil || grantID == "" || capability != paypalDraftCapability || environment != "sandbox" ||
			!isSHA256(credentialFingerprint) || !isSHA256(accountFingerprint) ||
			!payPalIdentityCheckIDPattern.MatchString(identityCheckID) || !isSHA256(identityEvidenceSHA) ||
			!isSHA256(evidenceSHA) || historySequence <= 0 || grantedAt == "" || expectedSHA != evidenceSHA ||
			identityCredentialFingerprint != credentialFingerprint || identityAccountFingerprint != accountFingerprint ||
			actualIdentityEvidenceSHA != identityEvidenceSHA || !identityEvidenceValid || eventKind != "paypal.draft_capability.granted" ||
			eventEntity != grantID || eventDetailSHA != evidenceSHA || eventAt != grantedAt {
			_ = grantRows.Close()
			return 0, 0, ErrExecutionReceiptIntegrity
		}
		grantsChecked++
	}
	if err := grantRows.Err(); err != nil {
		_ = grantRows.Close()
		return 0, 0, ErrLedgerUnavailable
	}
	if err := grantRows.Close(); err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	var orphanedGrants int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN paypal_draft_capability_grants AS grant ON grant.history_sequence=event.sequence
		WHERE event.event_kind='paypal.draft_capability.granted' AND grant.grant_id IS NULL`).Scan(&orphanedGrants); err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	if orphanedGrants != 0 {
		return 0, 0, ErrExecutionReceiptIntegrity
	}

	revocationRows, err := tx.QueryContext(ctx, `SELECT revocation.revocation_id, revocation.grant_id,
		revocation.evidence_sha256, revocation.history_sequence, revocation.revoked_at,
		grant.evidence_sha256, grant.history_sequence, COALESCE(event.event_kind, ''),
		COALESCE(event.entity_id, ''), COALESCE(event.detail_sha256, ''), COALESCE(event.occurred_at, '')
		FROM paypal_draft_capability_revocations AS revocation
		LEFT JOIN paypal_draft_capability_grants AS grant ON grant.grant_id=revocation.grant_id
		LEFT JOIN history_events AS event ON event.sequence=revocation.history_sequence
		ORDER BY revocation.history_sequence`)
	if err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	revocationsChecked := 0
	for revocationRows.Next() {
		var revocationID, grantID, evidenceSHA, revokedAt, grantEvidenceSHA string
		var eventKind, eventEntity, eventDetailSHA, eventAt string
		var historySequence, grantSequence int64
		if err := revocationRows.Scan(&revocationID, &grantID, &evidenceSHA, &historySequence, &revokedAt,
			&grantEvidenceSHA, &grantSequence, &eventKind, &eventEntity, &eventDetailSHA, &eventAt); err != nil {
			_ = revocationRows.Close()
			return 0, 0, ErrLedgerUnavailable
		}
		expectedSHA, digestErr := digestJSON(paypalDraftCapabilityRevocationMaterial{
			Domain: "bhg.paypal.draft-capability.revocation", Version: 1,
			RevocationID: revocationID, GrantID: grantID, GrantEvidenceSHA256: grantEvidenceSHA, RevokedAt: revokedAt,
		})
		if digestErr != nil || revocationID == "" || grantID == "" || !isSHA256(evidenceSHA) ||
			historySequence <= grantSequence || grantSequence <= 0 || !isSHA256(grantEvidenceSHA) ||
			revokedAt == "" || expectedSHA != evidenceSHA || eventKind != "paypal.draft_capability.revoked" ||
			eventEntity != revocationID || eventDetailSHA != evidenceSHA || eventAt != revokedAt {
			_ = revocationRows.Close()
			return 0, 0, ErrExecutionReceiptIntegrity
		}
		revocationsChecked++
	}
	if err := revocationRows.Err(); err != nil {
		_ = revocationRows.Close()
		return 0, 0, ErrLedgerUnavailable
	}
	if err := revocationRows.Close(); err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	var orphanedRevocations int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN paypal_draft_capability_revocations AS revocation ON revocation.history_sequence=event.sequence
		WHERE event.event_kind='paypal.draft_capability.revoked' AND revocation.revocation_id IS NULL`).Scan(&orphanedRevocations); err != nil {
		return 0, 0, ErrLedgerUnavailable
	}
	if orphanedRevocations != 0 {
		return 0, 0, ErrExecutionReceiptIntegrity
	}
	return grantsChecked, revocationsChecked, nil
}
