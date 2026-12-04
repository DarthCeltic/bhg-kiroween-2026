package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const (
	payPalMerchantAuthorityOperation = PermissionInvoiceDraftCreate
	payPalMerchantAuthoritySource    = "verified_owner_action"
	payPalMerchantAuthorityPolicyID  = "paypal_connected_account_permission_v1"
	payPalMerchantAuthorityMaxProof  = 5 * time.Minute
)

var (
	payPalMerchantAuthorityReceiptIDPattern    = regexp.MustCompile(`^pmp_[a-f0-9]{32}$`)
	payPalMerchantAuthorityRevocationIDPattern = regexp.MustCompile(`^pvr_[a-f0-9]{32}$`)
	payPalOwnerChallengeIDPattern              = regexp.MustCompile(`^[a-f0-9]{32}$`)

	ErrPayPalMerchantAuthorityUnavailable    = errors.New("PayPal merchant-authority evidence is unavailable")
	ErrPayPalMerchantAuthorityPrerequisite   = errors.New("current linked PayPal identity and app-scope evidence is required")
	ErrPayPalMerchantAuthorityAction         = errors.New("PayPal merchant-authority owner action is invalid or stale")
	ErrPayPalMerchantAuthorityProof          = errors.New("fresh exact owner verification is required for PayPal merchant authority")
	ErrPayPalMerchantAuthorityNotFound       = errors.New("PayPal merchant-authority receipt was not found")
	ErrPayPalMerchantAuthorityAlreadyRevoked = errors.New("PayPal merchant-authority receipt is already revoked")
)

// PayPalMerchantAuthorityReceipt is a redacted reference to an immutable
// owner-attested permission record. It is evidence of this local owner's
// exact action, not independent proof of PayPal's external merchant-role
// configuration. The provider-permission dispatch gate remains unqualified.
type PayPalMerchantAuthorityReceipt struct {
	Reference           ReceiptReference `json:"reference"`
	Environment         string           `json:"environment"`
	Operation           string           `json:"operation"`
	State               PermissionState  `json:"state"`
	AuthoritySource     string           `json:"authority_source"`
	Version             int              `json:"version"`
	SupersedesReceiptID string           `json:"supersedes_receipt_id,omitempty"`
	IdentityReference   ReceiptReference `json:"identity_reference"`
	ScopeReference      ReceiptReference `json:"scope_reference"`
	CheckedAt           time.Time        `json:"checked_at"`
	ExpiresAt           time.Time        `json:"expires_at"`
}

// PayPalMerchantAuthorityRevocation is a redacted reference to an immutable
// owner-authorized revocation of one exact merchant-authority receipt.
type PayPalMerchantAuthorityRevocation struct {
	Reference           ReceiptReference `json:"reference"`
	PermissionReference ReceiptReference `json:"permission_reference"`
	RevokedAt           time.Time        `json:"revoked_at"`
}

type paypalMerchantAuthorityIntentMaterial struct {
	Domain                string           `json:"domain"`
	Version               int              `json:"version"`
	ActionKind            string           `json:"action_kind"`
	ReceiptID             string           `json:"receipt_id"`
	Environment           string           `json:"environment"`
	AccountFingerprint    string           `json:"account_fingerprint_sha256"`
	CredentialFingerprint string           `json:"credential_fingerprint_sha256"`
	Operation             string           `json:"operation"`
	PermissionState       PermissionState  `json:"permission_state"`
	AuthoritySource       string           `json:"authority_source"`
	ReceiptVersion        int              `json:"receipt_version"`
	SupersedesReceiptID   string           `json:"supersedes_receipt_id,omitempty"`
	IdentityReference     ReceiptReference `json:"identity_reference"`
	ScopeReference        ReceiptReference `json:"scope_reference"`
	FreshnessPolicyID     string           `json:"freshness_policy_id"`
	PermissionMaxAgeNS    int64            `json:"permission_max_age_ns"`
}

type paypalMerchantAuthorityReceiptMaterial struct {
	Domain                    string           `json:"domain"`
	Version                   int              `json:"version"`
	ReceiptID                 string           `json:"receipt_id"`
	Environment               string           `json:"environment"`
	AccountFingerprint        string           `json:"account_fingerprint_sha256"`
	CredentialFingerprint     string           `json:"credential_fingerprint_sha256"`
	Operation                 string           `json:"operation"`
	PermissionState           PermissionState  `json:"permission_state"`
	AuthoritySource           string           `json:"authority_source"`
	ReceiptVersion            int              `json:"receipt_version"`
	SupersedesReceiptID       string           `json:"supersedes_receipt_id,omitempty"`
	IdentityReference         ReceiptReference `json:"identity_reference"`
	ScopeReference            ReceiptReference `json:"scope_reference"`
	OwnerActionSHA256         string           `json:"owner_action_sha256"`
	OwnerActionPayloadSHA256  string           `json:"owner_action_payload_sha256"`
	OwnerActionEvidenceSHA256 string           `json:"owner_action_evidence_sha256"`
	OwnerChallengeID          string           `json:"owner_challenge_id"`
	ActorCredentialSHA256     string           `json:"actor_credential_sha256"`
	OwnerVerifiedAt           string           `json:"owner_verified_at"`
	OwnerChallengeExpiresAt   string           `json:"owner_challenge_expires_at"`
	FreshnessPolicyID         string           `json:"freshness_policy_id"`
	PermissionMaxAgeNS        int64            `json:"permission_max_age_ns"`
	CheckedAt                 string           `json:"checked_at"`
	ExpiresAt                 string           `json:"expires_at"`
}

type paypalMerchantAuthorityRevocationIntentMaterial struct {
	Domain                string           `json:"domain"`
	Version               int              `json:"version"`
	ActionKind            string           `json:"action_kind"`
	RevocationID          string           `json:"revocation_id"`
	ReceiptReference      ReceiptReference `json:"receipt_reference"`
	Environment           string           `json:"environment"`
	AccountFingerprint    string           `json:"account_fingerprint_sha256"`
	CredentialFingerprint string           `json:"credential_fingerprint_sha256"`
	Operation             string           `json:"operation"`
	AuthoritySource       string           `json:"authority_source"`
}

type paypalMerchantAuthorityRevocationMaterial struct {
	Domain                    string `json:"domain"`
	Version                   int    `json:"version"`
	RevocationID              string `json:"revocation_id"`
	ReceiptID                 string `json:"receipt_id"`
	ReceiptEvidenceSHA256     string `json:"receipt_evidence_sha256"`
	OwnerActionSHA256         string `json:"owner_action_sha256"`
	OwnerActionPayloadSHA256  string `json:"owner_action_payload_sha256"`
	OwnerActionEvidenceSHA256 string `json:"owner_action_evidence_sha256"`
	OwnerChallengeID          string `json:"owner_challenge_id"`
	ActorCredentialSHA256     string `json:"actor_credential_sha256"`
	OwnerVerifiedAt           string `json:"owner_verified_at"`
	OwnerChallengeExpiresAt   string `json:"owner_challenge_expires_at"`
	RevokedAt                 string `json:"revoked_at"`
}

type paypalMerchantAuthorityBinding struct {
	target   Target
	identity AccountIdentityEvidence
	scope    InvoiceScopeEvidence
	policy   FreshnessPolicy
}

// PreparePayPalMerchantAuthorityAction resolves the current service-owned
// Sandbox app identity and the exact current identity/scope receipts, then
// creates the owner action that a trusted authenticator UI must display.
// Callers must supply the versioned freshness policy from trusted service
// composition; it must never come from a renderer or request body.
func (linker *PayPalSandboxIdentityLinker) PreparePayPalMerchantAuthorityAction(
	ctx context.Context,
	policy FreshnessPolicy,
) (authority.OwnerAction, error) {
	binding, err := linker.currentPayPalMerchantAuthorityBinding(ctx, policy)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	if !binding.identity.VerifiedAccount || !binding.scope.InvoiceRead || !binding.scope.InvoiceManage {
		return authority.OwnerAction{}, ErrPayPalMerchantAuthorityPrerequisite
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalMerchantAuthorityUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		return authority.OwnerAction{}, err
	}
	if err := verifyCurrentPayPalMerchantAuthorityBinding(ctx, tx, binding, time.Now().UTC()); err != nil {
		return authority.OwnerAction{}, err
	}
	version, supersedes, err := latestPayPalMerchantAuthorityVersion(ctx, tx, binding.target)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	receiptID, err := newExecutionID("pmp")
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalMerchantAuthorityUnavailable
	}
	intent := paypalMerchantAuthorityIntentMaterial{
		Domain: "bhg.paypal.merchant-authority.owner-intent", Version: 1, ActionKind: "grant",
		ReceiptID: receiptID, Environment: binding.target.Environment,
		AccountFingerprint:    binding.target.AccountFingerprintSHA256,
		CredentialFingerprint: binding.target.CredentialFingerprintSHA256,
		Operation:             payPalMerchantAuthorityOperation, PermissionState: PermissionGranted,
		AuthoritySource: payPalMerchantAuthoritySource, ReceiptVersion: version + 1,
		SupersedesReceiptID: supersedes, IdentityReference: binding.identity.Reference,
		ScopeReference: binding.scope.Reference, FreshnessPolicyID: policy.ID,
		PermissionMaxAgeNS: int64(policy.PermissionMaxAge),
	}
	return payPalMerchantAuthorityOwnerAction(intent)
}

// RecordPayPalMerchantAuthority persists one fresh exact owner-authorized
// permission action. Account, app, and receipt bindings are re-resolved by the
// service and compared with the action; no renderer-supplied fact is trusted.
// This receipt records local owner attestation only, not PayPal-verified role
// data, and does not qualify the dispatch gate.
func (linker *PayPalSandboxIdentityLinker) RecordPayPalMerchantAuthority(
	ctx context.Context,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
	policy FreshnessPolicy,
) (PayPalMerchantAuthorityReceipt, error) {
	if linker == nil || linker.Ledger == nil || linker.Ledger.db == nil || linker.Ledger.lock == nil || ctx == nil {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityUnavailable
	}
	binding, err := linker.currentPayPalMerchantAuthorityBinding(ctx, policy)
	if err != nil {
		return PayPalMerchantAuthorityReceipt{}, err
	}
	if !binding.identity.VerifiedAccount || !binding.scope.InvoiceRead || !binding.scope.InvoiceManage {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityPrerequisite
	}
	receiptID, ok := parsePayPalMerchantAuthorityActionID(action.ActionID, "grant")
	if !ok {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityAction
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireAvailableLedger(ctx, linker.Ledger); err != nil {
		return PayPalMerchantAuthorityReceipt{}, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return PayPalMerchantAuthorityReceipt{}, ErrExecutionReceiptIntegrity
	}
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		return PayPalMerchantAuthorityReceipt{}, err
	}
	if err := verifyCurrentPayPalMerchantAuthorityBinding(ctx, tx, binding, time.Now().UTC()); err != nil {
		return PayPalMerchantAuthorityReceipt{}, err
	}
	version, supersedes, err := latestPayPalMerchantAuthorityVersion(ctx, tx, binding.target)
	if err != nil {
		return PayPalMerchantAuthorityReceipt{}, err
	}
	intent := paypalMerchantAuthorityIntentMaterial{
		Domain: "bhg.paypal.merchant-authority.owner-intent", Version: 1, ActionKind: "grant",
		ReceiptID: receiptID, Environment: binding.target.Environment,
		AccountFingerprint:    binding.target.AccountFingerprintSHA256,
		CredentialFingerprint: binding.target.CredentialFingerprintSHA256,
		Operation:             payPalMerchantAuthorityOperation, PermissionState: PermissionGranted,
		AuthoritySource: payPalMerchantAuthoritySource, ReceiptVersion: version + 1,
		SupersedesReceiptID: supersedes, IdentityReference: binding.identity.Reference,
		ScopeReference: binding.scope.Reference, FreshnessPolicyID: policy.ID,
		PermissionMaxAgeNS: int64(policy.PermissionMaxAge),
	}
	expectedAction, err := payPalMerchantAuthorityOwnerAction(intent)
	if err != nil || action != expectedAction || !validFreshVerifiedOwnerAction(proof, expectedAction, time.Now().UTC()) {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityProof
	}
	if err := ensurePayPalOwnerChallengeUnused(ctx, tx, proof.ChallengeID()); err != nil {
		return PayPalMerchantAuthorityReceipt{}, err
	}
	checkedAt := proof.VerifiedAt().UTC()
	expiresAt := checkedAt.Add(policy.PermissionMaxAge)
	material := paypalMerchantAuthorityReceiptMaterial{
		Domain: "bhg.paypal.merchant-authority.receipt", Version: 1,
		ReceiptID: receiptID, Environment: binding.target.Environment,
		AccountFingerprint:    binding.target.AccountFingerprintSHA256,
		CredentialFingerprint: binding.target.CredentialFingerprintSHA256,
		Operation:             payPalMerchantAuthorityOperation, PermissionState: PermissionGranted,
		AuthoritySource: payPalMerchantAuthoritySource, ReceiptVersion: intent.ReceiptVersion,
		SupersedesReceiptID: supersedes, IdentityReference: binding.identity.Reference,
		ScopeReference: binding.scope.Reference, OwnerActionSHA256: proof.ActionSHA256(),
		OwnerActionPayloadSHA256:  expectedAction.PayloadSHA256,
		OwnerActionEvidenceSHA256: expectedAction.EvidenceSHA256,
		OwnerChallengeID:          proof.ChallengeID(), ActorCredentialSHA256: proof.CredentialSHA256(),
		OwnerVerifiedAt:         checkedAt.Format(time.RFC3339Nano),
		OwnerChallengeExpiresAt: proof.ExpiresAt().UTC().Format(time.RFC3339Nano),
		FreshnessPolicyID:       policy.ID, PermissionMaxAgeNS: int64(policy.PermissionMaxAge),
		CheckedAt: checkedAt.Format(time.RFC3339Nano), ExpiresAt: expiresAt.Format(time.RFC3339Nano),
	}
	evidenceSHA, err := digestJSON(material)
	if err != nil {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityUnavailable
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "paypal.merchant_authority.recorded", receiptID, evidenceSHA, material.CheckedAt)
	if err != nil {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityUnavailable
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO paypal_merchant_authority_receipts(
		receipt_id, environment, account_fingerprint_sha256, credential_fingerprint_sha256,
		operation, permission_state, authority_source, version, supersedes_receipt_id,
		identity_check_id, identity_evidence_sha256, identity_history_sequence,
		scope_check_id, scope_evidence_sha256, scope_history_sequence,
		owner_action_sha256, owner_action_payload_sha256, owner_action_evidence_sha256,
		owner_challenge_id, actor_credential_sha256, owner_verified_at, owner_challenge_expires_at,
		freshness_policy_id, permission_max_age_ns, checked_at, expires_at, evidence_sha256, history_sequence
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		receiptID, binding.target.Environment, binding.target.AccountFingerprintSHA256,
		binding.target.CredentialFingerprintSHA256, payPalMerchantAuthorityOperation, PermissionGranted,
		payPalMerchantAuthoritySource, intent.ReceiptVersion, nullableText(supersedes),
		binding.identity.Reference.ReceiptID, binding.identity.Reference.EvidenceSHA256, binding.identity.Reference.HistorySequence,
		binding.scope.Reference.ReceiptID, binding.scope.Reference.EvidenceSHA256, binding.scope.Reference.HistorySequence,
		proof.ActionSHA256(), expectedAction.PayloadSHA256, expectedAction.EvidenceSHA256,
		proof.ChallengeID(), proof.CredentialSHA256(), material.OwnerVerifiedAt, material.OwnerChallengeExpiresAt,
		policy.ID, int64(policy.PermissionMaxAge), material.CheckedAt, material.ExpiresAt, evidenceSHA, historySequence,
	)
	if err != nil {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityUnavailable
	}
	if err := tx.Commit(); err != nil {
		return PayPalMerchantAuthorityReceipt{}, ErrPayPalMerchantAuthorityUnavailable
	}
	ref, err := receiptHistoryReference(ctx, linker.Ledger.db, "paypal.merchant_authority.recorded", receiptID, evidenceSHA, material.CheckedAt, "pmp")
	if err != nil {
		return PayPalMerchantAuthorityReceipt{}, ErrExecutionReceiptIntegrity
	}
	return PayPalMerchantAuthorityReceipt{
		Reference: ref, Environment: binding.target.Environment, Operation: payPalMerchantAuthorityOperation,
		State: PermissionGranted, AuthoritySource: payPalMerchantAuthoritySource,
		Version: intent.ReceiptVersion, SupersedesReceiptID: supersedes,
		IdentityReference: binding.identity.Reference, ScopeReference: binding.scope.Reference,
		CheckedAt: checkedAt, ExpiresAt: expiresAt,
	}, nil
}

// PreparePayPalMerchantAuthorityRevocationAction constructs an exact action
// for one retained receipt. It accepts the opaque receipt ID only; all
// merchant, app, operation, and evidence fields are read from verified ledger
// rows before the action is returned.
func (linker *PayPalSandboxIdentityLinker) PreparePayPalMerchantAuthorityRevocationAction(
	ctx context.Context,
	receiptID string,
) (authority.OwnerAction, error) {
	if linker == nil || linker.Ledger == nil || linker.Ledger.db == nil || ctx == nil || !payPalMerchantAuthorityReceiptIDPattern.MatchString(receiptID) {
		return authority.OwnerAction{}, ErrPayPalMerchantAuthorityNotFound
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalMerchantAuthorityUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireAvailableLedger(ctx, linker.Ledger); err != nil {
		return authority.OwnerAction{}, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return authority.OwnerAction{}, ErrExecutionReceiptIntegrity
	}
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		return authority.OwnerAction{}, err
	}
	row, err := loadPayPalMerchantAuthorityReceipt(ctx, tx, receiptID)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	if row.revocation != nil {
		return authority.OwnerAction{}, ErrPayPalMerchantAuthorityAlreadyRevoked
	}
	if err := requireLatestPayPalMerchantAuthorityReceipt(ctx, tx, row); err != nil {
		return authority.OwnerAction{}, err
	}
	revocationID, err := newExecutionID("pvr")
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalMerchantAuthorityUnavailable
	}
	intent := paypalMerchantAuthorityRevocationIntentMaterial{
		Domain: "bhg.paypal.merchant-authority.revocation-intent", Version: 1,
		ActionKind: "revoke", RevocationID: revocationID, ReceiptReference: row.receipt.Reference,
		Environment: row.receipt.Environment, AccountFingerprint: row.accountFingerprint,
		CredentialFingerprint: row.credentialFingerprint, Operation: row.receipt.Operation,
		AuthoritySource: row.receipt.AuthoritySource,
	}
	return payPalMerchantAuthorityRevocationOwnerAction(intent)
}

// RevokePayPalMerchantAuthority appends a proof-bound revocation for the
// exact latest receipt. A second revocation or stale action is rejected.
func (linker *PayPalSandboxIdentityLinker) RevokePayPalMerchantAuthority(
	ctx context.Context,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) (PayPalMerchantAuthorityRevocation, error) {
	if linker == nil || linker.Ledger == nil || linker.Ledger.db == nil || linker.Ledger.lock == nil || ctx == nil {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityUnavailable
	}
	revocationID, receiptID, ok := parsePayPalMerchantAuthorityRevocationActionID(action.ActionID)
	if !ok {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityAction
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireAvailableLedger(ctx, linker.Ledger); err != nil {
		return PayPalMerchantAuthorityRevocation{}, err
	}
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil || quarantined != 0 {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityUnavailable
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return PayPalMerchantAuthorityRevocation{}, ErrExecutionReceiptIntegrity
	}
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		return PayPalMerchantAuthorityRevocation{}, err
	}
	row, err := loadPayPalMerchantAuthorityReceipt(ctx, tx, receiptID)
	if err != nil {
		return PayPalMerchantAuthorityRevocation{}, err
	}
	if row.revocation != nil {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityAlreadyRevoked
	}
	if err := requireLatestPayPalMerchantAuthorityReceipt(ctx, tx, row); err != nil {
		return PayPalMerchantAuthorityRevocation{}, err
	}
	intent := paypalMerchantAuthorityRevocationIntentMaterial{
		Domain: "bhg.paypal.merchant-authority.revocation-intent", Version: 1,
		ActionKind: "revoke", RevocationID: revocationID, ReceiptReference: row.receipt.Reference,
		Environment: row.receipt.Environment, AccountFingerprint: row.accountFingerprint,
		CredentialFingerprint: row.credentialFingerprint, Operation: row.receipt.Operation,
		AuthoritySource: row.receipt.AuthoritySource,
	}
	expectedAction, err := payPalMerchantAuthorityRevocationOwnerAction(intent)
	if err != nil || action != expectedAction || !validFreshVerifiedOwnerAction(proof, expectedAction, time.Now().UTC()) {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityProof
	}
	if err := ensurePayPalOwnerChallengeUnused(ctx, tx, proof.ChallengeID()); err != nil {
		return PayPalMerchantAuthorityRevocation{}, err
	}
	verifiedAt := proof.VerifiedAt().UTC().Format(time.RFC3339Nano)
	challengeExpiresAt := proof.ExpiresAt().UTC().Format(time.RFC3339Nano)
	material := paypalMerchantAuthorityRevocationMaterial{
		Domain: "bhg.paypal.merchant-authority.revocation", Version: 1,
		RevocationID: revocationID, ReceiptID: row.receipt.Reference.ReceiptID,
		ReceiptEvidenceSHA256: row.receipt.Reference.EvidenceSHA256,
		OwnerActionSHA256:     proof.ActionSHA256(), OwnerActionPayloadSHA256: expectedAction.PayloadSHA256,
		OwnerActionEvidenceSHA256: expectedAction.EvidenceSHA256, OwnerChallengeID: proof.ChallengeID(),
		ActorCredentialSHA256: proof.CredentialSHA256(), OwnerVerifiedAt: verifiedAt,
		OwnerChallengeExpiresAt: challengeExpiresAt, RevokedAt: verifiedAt,
	}
	evidenceSHA, err := digestJSON(material)
	if err != nil {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityUnavailable
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "paypal.merchant_authority.revoked", revocationID, evidenceSHA, verifiedAt)
	if err != nil {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityUnavailable
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO paypal_merchant_authority_revocations(
		revocation_id, receipt_id, receipt_evidence_sha256, owner_action_sha256,
		owner_action_payload_sha256, owner_action_evidence_sha256, owner_challenge_id,
		actor_credential_sha256, owner_verified_at, owner_challenge_expires_at,
		revoked_at, evidence_sha256, history_sequence
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		revocationID, row.receipt.Reference.ReceiptID, row.receipt.Reference.EvidenceSHA256,
		proof.ActionSHA256(), expectedAction.PayloadSHA256, expectedAction.EvidenceSHA256,
		proof.ChallengeID(), proof.CredentialSHA256(), verifiedAt, challengeExpiresAt,
		verifiedAt, evidenceSHA, historySequence)
	if err != nil {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityUnavailable
	}
	if err := tx.Commit(); err != nil {
		return PayPalMerchantAuthorityRevocation{}, ErrPayPalMerchantAuthorityUnavailable
	}
	ref, err := receiptHistoryReference(ctx, linker.Ledger.db, "paypal.merchant_authority.revoked", revocationID, evidenceSHA, verifiedAt, "pvr")
	if err != nil {
		return PayPalMerchantAuthorityRevocation{}, ErrExecutionReceiptIntegrity
	}
	return PayPalMerchantAuthorityRevocation{
		Reference: ref, PermissionReference: row.receipt.Reference,
		RevokedAt: proof.VerifiedAt().UTC(),
	}, nil
}

func (linker *PayPalSandboxIdentityLinker) currentPayPalMerchantAuthorityBinding(
	ctx context.Context,
	policy FreshnessPolicy,
) (paypalMerchantAuthorityBinding, error) {
	var binding paypalMerchantAuthorityBinding
	if linker == nil || linker.Ledger == nil || linker.Ledger.db == nil || linker.Ledger.lock == nil || ctx == nil || ctx.Err() != nil ||
		nilPayPalCredentialProvider(linker.credentialProvider) || linker.redirectURI == "" ||
		policy.ID != FreshnessPolicyID || policy.IdentityMaxAge <= 0 || policy.ScopeMaxAge <= 0 || policy.PermissionMaxAge <= 0 {
		return binding, ErrPayPalMerchantAuthorityUnavailable
	}
	if err := requireAvailableLedger(ctx, linker.Ledger); err != nil {
		return binding, err
	}
	client, _, err := newPayPalSandboxFromCredentialProviderAt(ctx, linker.ownerID, linker.credentialProvider, linker.redirectURI)
	if err != nil || client == nil {
		return binding, ErrPayPalMerchantAuthorityUnavailable
	}
	defer client.clearTransientState()
	now := time.Now().UTC()
	credentialFingerprint := client.credentialFingerprintValue()
	if !validFingerprint(credentialFingerprint) {
		return binding, ErrPayPalMerchantAuthorityUnavailable
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return binding, ErrPayPalMerchantAuthorityUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return binding, ErrExecutionReceiptIntegrity
	}
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		return binding, err
	}
	identity, err := readCurrentPayPalIdentityEvidence(ctx, tx, credentialFingerprint)
	if err != nil || identity == nil {
		return binding, ErrPayPalMerchantAuthorityPrerequisite
	}
	scopes, err := readCurrentPayPalScopeEvidence(ctx, tx, credentialFingerprint)
	if err != nil || scopes == nil {
		return binding, ErrPayPalMerchantAuthorityPrerequisite
	}
	if !identity.VerifiedAccount || !validFingerprint(identity.AccountFingerprintSHA256) ||
		identity.CredentialFingerprintSHA256 != credentialFingerprint || scopes.CredentialFingerprintSHA256 != credentialFingerprint ||
		scopes.Environment != SandboxEnvironment {
		return binding, ErrPayPalMerchantAuthorityPrerequisite
	}
	identityDeadline, identityValid := freshnessDeadline(identity.CheckedAt, identity.ExpiresAt, policy.IdentityMaxAge)
	scopeDeadline, scopeValid := freshnessDeadline(scopes.CheckedAt, scopes.ExpiresAt, policy.ScopeMaxAge)
	if !identityValid || !scopeValid || !now.Before(identityDeadline) || !now.Before(scopeDeadline) {
		return binding, ErrPayPalMerchantAuthorityPrerequisite
	}
	target := Target{
		Environment: SandboxEnvironment, AccountFingerprintSHA256: identity.AccountFingerprintSHA256,
		CredentialFingerprintSHA256: credentialFingerprint,
	}
	return paypalMerchantAuthorityBinding{
		target: target, identity: *identity, scope: *scopes, policy: policy,
	}, nil
}

func payPalMerchantAuthorityOwnerAction(intent paypalMerchantAuthorityIntentMaterial) (authority.OwnerAction, error) {
	payloadSHA, err := digestJSON(intent)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	evidenceSHA, err := digestJSON(struct {
		Domain            string           `json:"domain"`
		Version           int              `json:"version"`
		IdentityReference ReceiptReference `json:"identity_reference"`
		ScopeReference    ReceiptReference `json:"scope_reference"`
	}{"bhg.paypal.merchant-authority.owner-evidence", 1, intent.IdentityReference, intent.ScopeReference})
	if err != nil {
		return authority.OwnerAction{}, err
	}
	return authority.OwnerAction{
		ActionID:  "paypal-merchant-authority:grant:" + intent.ReceiptID,
		Operation: intent.Operation, AccountIdentity: payPalAccountReference(intent.AccountFingerprint),
		PayloadSHA256: payloadSHA, EvidenceSHA256: evidenceSHA,
		PolicyID: payPalMerchantAuthorityPolicyID, PolicyVersion: 1,
	}, nil
}

func payPalMerchantAuthorityRevocationOwnerAction(intent paypalMerchantAuthorityRevocationIntentMaterial) (authority.OwnerAction, error) {
	payloadSHA, err := digestJSON(intent)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	evidenceSHA, err := digestJSON(struct {
		Domain           string           `json:"domain"`
		Version          int              `json:"version"`
		ReceiptReference ReceiptReference `json:"receipt_reference"`
	}{"bhg.paypal.merchant-authority.revocation-evidence", 1, intent.ReceiptReference})
	if err != nil {
		return authority.OwnerAction{}, err
	}
	return authority.OwnerAction{
		ActionID:  "paypal-merchant-authority:revoke:" + intent.RevocationID + ":" + intent.ReceiptReference.ReceiptID,
		Operation: intent.Operation, AccountIdentity: payPalAccountReference(intent.AccountFingerprint),
		PayloadSHA256: payloadSHA, EvidenceSHA256: evidenceSHA,
		PolicyID: payPalMerchantAuthorityPolicyID, PolicyVersion: 1,
	}, nil
}

func validFreshVerifiedOwnerAction(proof authority.VerifiedOwnerAction, action authority.OwnerAction, now time.Time) bool {
	verifiedAt, expiresAt := proof.VerifiedAt().UTC(), proof.ExpiresAt().UTC()
	return proof.Matches(action) && payPalOwnerChallengeIDPattern.MatchString(proof.ChallengeID()) &&
		validFingerprint(proof.CredentialSHA256()) && !verifiedAt.IsZero() && !expiresAt.IsZero() &&
		!verifiedAt.After(now) && now.Before(expiresAt) && expiresAt.After(verifiedAt) &&
		expiresAt.Sub(verifiedAt) <= payPalMerchantAuthorityMaxProof &&
		now.Sub(verifiedAt) <= payPalMerchantAuthorityMaxProof
}

func parsePayPalMerchantAuthorityActionID(actionID, actionKind string) (string, bool) {
	prefix := "paypal-merchant-authority:" + actionKind + ":"
	if !strings.HasPrefix(actionID, prefix) {
		return "", false
	}
	value := strings.TrimPrefix(actionID, prefix)
	if actionKind == "grant" && payPalMerchantAuthorityReceiptIDPattern.MatchString(value) {
		return value, true
	}
	if actionKind == "revoke" && payPalMerchantAuthorityRevocationIDPattern.MatchString(value) {
		return value, true
	}
	return "", false
}

func parsePayPalMerchantAuthorityRevocationActionID(actionID string) (string, string, bool) {
	const prefix = "paypal-merchant-authority:revoke:"
	if !strings.HasPrefix(actionID, prefix) {
		return "", "", false
	}
	parts := strings.Split(strings.TrimPrefix(actionID, prefix), ":")
	if len(parts) != 2 || !payPalMerchantAuthorityRevocationIDPattern.MatchString(parts[0]) ||
		!payPalMerchantAuthorityReceiptIDPattern.MatchString(parts[1]) {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func latestPayPalMerchantAuthorityVersion(ctx context.Context, tx *sql.Tx, target Target) (int, string, error) {
	var version int
	var receiptID string
	err := tx.QueryRowContext(ctx, `SELECT version, receipt_id FROM paypal_merchant_authority_receipts
		WHERE environment=? AND account_fingerprint_sha256=? AND credential_fingerprint_sha256=? AND operation=?
		ORDER BY version DESC LIMIT 1`, target.Environment, target.AccountFingerprintSHA256,
		target.CredentialFingerprintSHA256, payPalMerchantAuthorityOperation).Scan(&version, &receiptID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", ErrPayPalMerchantAuthorityUnavailable
	}
	return version, receiptID, nil
}

func ensurePayPalOwnerChallengeUnused(ctx context.Context, tx *sql.Tx, challengeID string) error {
	if !payPalOwnerChallengeIDPattern.MatchString(challengeID) {
		return ErrPayPalMerchantAuthorityProof
	}
	var used int
	if err := tx.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM paypal_merchant_authority_receipts WHERE owner_challenge_id=?) +
		(SELECT count(*) FROM paypal_merchant_authority_revocations WHERE owner_challenge_id=?) +
		(SELECT count(*) FROM paypal_first_party_dashboard_reviews WHERE owner_challenge_id=?) +
		(SELECT count(*) FROM paypal_first_party_invoice_read_receipts WHERE owner_challenge_id=?)`,
		challengeID, challengeID, challengeID, challengeID).Scan(&used); err != nil {
		return ErrPayPalMerchantAuthorityUnavailable
	}
	if used != 0 {
		return ErrPayPalMerchantAuthorityProof
	}
	return nil
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

type storedPayPalMerchantAuthorityReceipt struct {
	receipt                   PayPalMerchantAuthorityReceipt
	accountFingerprint        string
	credentialFingerprint     string
	ownerActionSHA256         string
	ownerActionPayloadSHA256  string
	ownerActionEvidenceSHA256 string
	ownerChallengeID          string
	actorCredentialSHA256     string
	ownerChallengeExpiresAt   time.Time
	freshnessPolicyID         string
	permissionMaxAge          time.Duration
	evidenceSHA256            string
	historySequence           int64
	permissionReference       ReceiptReference
	revocation                *PayPalMerchantAuthorityRevocation
	revocationID              string
	revocationEvidenceSHA256  string
	revocationSequence        int64
	revocationTime            time.Time
	revocationRef             ReceiptReference
}

func loadPayPalMerchantAuthorityReceipt(ctx context.Context, tx *sql.Tx, receiptID string) (storedPayPalMerchantAuthorityReceipt, error) {
	var row storedPayPalMerchantAuthorityReceipt
	var state, checkedAt, expiresAt, challengeExpiresAt, supersedes string
	var version int
	var identitySequence, scopeSequence int64
	var identityID, identitySHA, scopeID, scopeSHA string
	var permissionMaxAgeNS int64
	var revocationID, revocationSHA, revokedAt sql.NullString
	var revocationSequence sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT receipt.environment, receipt.account_fingerprint_sha256,
		receipt.credential_fingerprint_sha256, receipt.operation, receipt.permission_state,
		receipt.authority_source, receipt.version, COALESCE(receipt.supersedes_receipt_id,''),
		receipt.identity_check_id, receipt.identity_evidence_sha256, receipt.identity_history_sequence,
		receipt.scope_check_id, receipt.scope_evidence_sha256, receipt.scope_history_sequence,
		receipt.owner_action_sha256, receipt.owner_action_payload_sha256, receipt.owner_action_evidence_sha256,
		receipt.owner_challenge_id, receipt.actor_credential_sha256, receipt.owner_challenge_expires_at,
		receipt.freshness_policy_id, receipt.permission_max_age_ns, receipt.checked_at, receipt.expires_at,
		receipt.evidence_sha256, receipt.history_sequence,
		revocation.revocation_id, revocation.evidence_sha256, revocation.history_sequence, revocation.revoked_at
		FROM paypal_merchant_authority_receipts AS receipt
		LEFT JOIN paypal_merchant_authority_revocations AS revocation ON revocation.receipt_id=receipt.receipt_id
		WHERE receipt.receipt_id=?`, receiptID).Scan(
		&row.receipt.Environment, &row.accountFingerprint, &row.credentialFingerprint,
		&row.receipt.Operation, &state, &row.receipt.AuthoritySource, &version, &supersedes,
		&identityID, &identitySHA, &identitySequence, &scopeID, &scopeSHA, &scopeSequence,
		&row.ownerActionSHA256, &row.ownerActionPayloadSHA256, &row.ownerActionEvidenceSHA256,
		&row.ownerChallengeID, &row.actorCredentialSHA256, &challengeExpiresAt,
		&row.freshnessPolicyID, &permissionMaxAgeNS, &checkedAt, &expiresAt,
		&row.evidenceSHA256, &row.historySequence,
		&revocationID, &revocationSHA, &revocationSequence, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return row, ErrPayPalMerchantAuthorityNotFound
	}
	if err != nil {
		return row, ErrPayPalMerchantAuthorityUnavailable
	}
	row.receipt.Reference = ReceiptReference{ReceiptID: receiptID, EvidenceSHA256: row.evidenceSHA256, HistorySequence: row.historySequence}
	row.receipt.Reference, err = linkedReceiptHistoryReference(ctx, tx, "paypal.merchant_authority.recorded", receiptID,
		row.evidenceSHA256, row.historySequence, "pmp")
	if err != nil {
		return row, ErrExecutionReceiptIntegrity
	}
	row.receipt.State = stateValue(state)
	row.receipt.Version = version
	row.receipt.SupersedesReceiptID = supersedes
	row.receipt.CheckedAt, err = time.Parse(time.RFC3339Nano, checkedAt)
	if err != nil {
		return row, ErrExecutionReceiptIntegrity
	}
	row.receipt.ExpiresAt, err = time.Parse(time.RFC3339Nano, expiresAt)
	if err != nil {
		return row, ErrExecutionReceiptIntegrity
	}
	row.ownerChallengeExpiresAt, err = time.Parse(time.RFC3339Nano, challengeExpiresAt)
	if err != nil {
		return row, ErrExecutionReceiptIntegrity
	}
	row.permissionMaxAge = time.Duration(permissionMaxAgeNS)
	row.receipt.IdentityReference, err = linkedReceiptHistoryReference(ctx, tx, "paypal.account_identity_checked", identityID, identitySHA, identitySequence, "pai")
	if err != nil {
		return row, ErrExecutionReceiptIntegrity
	}
	row.receipt.ScopeReference, err = linkedReceiptHistoryReference(ctx, tx, "paypal.scope_check_recorded", scopeID, scopeSHA, scopeSequence, "psc")
	if err != nil {
		return row, ErrExecutionReceiptIntegrity
	}
	row.permissionReference = row.receipt.Reference
	if revocationID.Valid {
		row.revocationSequence = revocationSequence.Int64
		row.revocationEvidenceSHA256 = revocationSHA.String
		row.revocationID = revocationID.String
		row.revocationTime, err = time.Parse(time.RFC3339Nano, revokedAt.String)
		if err != nil {
			return row, ErrExecutionReceiptIntegrity
		}
		row.revocationRef, err = verifiedHistoryReference(ctx, tx, "paypal.merchant_authority.revoked", row.revocationID,
			row.revocationEvidenceSHA256, revokedAt.String, "pvr")
		if err != nil {
			return row, ErrExecutionReceiptIntegrity
		}
		row.revocation = &PayPalMerchantAuthorityRevocation{
			Reference: row.revocationRef, PermissionReference: row.permissionReference,
			RevokedAt: row.revocationTime,
		}
	}
	return row, nil
}

func stateValue(value string) PermissionState { return PermissionState(value) }

func requireLatestPayPalMerchantAuthorityReceipt(ctx context.Context, tx *sql.Tx, row storedPayPalMerchantAuthorityReceipt) error {
	var latestID string
	err := tx.QueryRowContext(ctx, `SELECT receipt_id FROM paypal_merchant_authority_receipts
		WHERE environment=? AND account_fingerprint_sha256=? AND credential_fingerprint_sha256=? AND operation=?
		ORDER BY version DESC LIMIT 1`, row.receipt.Environment, row.accountFingerprint,
		row.credentialFingerprint, row.receipt.Operation).Scan(&latestID)
	if err != nil || latestID != row.receipt.Reference.ReceiptID {
		return ErrPayPalMerchantAuthorityAction
	}
	return nil
}

func verifyCurrentPayPalMerchantAuthorityBinding(
	ctx context.Context,
	tx *sql.Tx,
	binding paypalMerchantAuthorityBinding,
	now time.Time,
) error {
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil || quarantined != 0 {
		return ErrPayPalMerchantAuthorityUnavailable
	}
	identity, err := readCurrentPayPalIdentityEvidence(ctx, tx, binding.target.CredentialFingerprintSHA256)
	if err != nil || identity == nil || identity.Reference != binding.identity.Reference {
		return ErrPayPalMerchantAuthorityAction
	}
	scope, err := readCurrentPayPalScopeEvidence(ctx, tx, binding.target.CredentialFingerprintSHA256)
	if err != nil || scope == nil || scope.Reference != binding.scope.Reference {
		return ErrPayPalMerchantAuthorityAction
	}
	if identity.AccountFingerprintSHA256 != binding.target.AccountFingerprintSHA256 ||
		identity.CredentialFingerprintSHA256 != binding.target.CredentialFingerprintSHA256 ||
		scope.CredentialFingerprintSHA256 != binding.target.CredentialFingerprintSHA256 ||
		!identity.VerifiedAccount || !scope.InvoiceRead || !scope.InvoiceManage {
		return ErrPayPalMerchantAuthorityAction
	}
	identityDeadline, identityValid := freshnessDeadline(identity.CheckedAt, identity.ExpiresAt, binding.policy.IdentityMaxAge)
	scopeDeadline, scopeValid := freshnessDeadline(scope.CheckedAt, scope.ExpiresAt, binding.policy.ScopeMaxAge)
	if !identityValid || !scopeValid || !now.Before(identityDeadline) || !now.Before(scopeDeadline) {
		return ErrPayPalMerchantAuthorityAction
	}
	return nil
}

func readLatestPayPalMerchantAuthorityEvidence(
	ctx context.Context,
	tx *sql.Tx,
	target Target,
) (*MerchantPermissionEvidence, error) {
	var receiptID string
	err := tx.QueryRowContext(ctx, `SELECT receipt_id FROM paypal_merchant_authority_receipts
		WHERE environment=? AND credential_fingerprint_sha256=? AND operation=?
		ORDER BY history_sequence DESC LIMIT 1`, target.Environment,
		target.CredentialFingerprintSHA256, payPalMerchantAuthorityOperation).Scan(&receiptID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrPayPalMerchantAuthorityUnavailable
	}
	row, err := loadPayPalMerchantAuthorityReceipt(ctx, tx, receiptID)
	if err != nil {
		return nil, err
	}
	permission := &MerchantPermissionEvidence{
		Reference: row.receipt.Reference, Environment: row.receipt.Environment,
		AccountFingerprintSHA256: row.accountFingerprint, CredentialFingerprintSHA256: row.credentialFingerprint,
		Permission: row.receipt.Operation, State: row.receipt.State,
		IdentityReference: row.receipt.IdentityReference, ScopeReference: row.receipt.ScopeReference,
		AuthoritySource: row.receipt.AuthoritySource, ActionSHA256: row.ownerActionSHA256,
		ChallengeID: row.ownerChallengeID, ActorCredentialSHA256: row.actorCredentialSHA256,
		CheckedAt: row.receipt.CheckedAt.UTC(), ExpiresAt: cloneTime(&row.receipt.ExpiresAt),
		OwnerChallengeExpiresAt: cloneTime(&row.ownerChallengeExpiresAt),
	}
	if row.revocation != nil {
		permission.State = PermissionRevoked
		permission.Revocation = &RevocationEvidence{
			Reference: row.revocation.Reference, PermissionReference: row.receipt.Reference,
			RevokedAt: row.revocation.RevokedAt.UTC(),
		}
	}
	return permission, nil
}

// verifyPayPalMerchantAuthorityHistory validates all append-only authority
// and revocation rows, their exact action digests, current identity/scope
// references, unique owner challenges, version chains, and history events.
// It intentionally returns integrity failure rather than skipping malformed
// or orphaned evidence.
func verifyPayPalMerchantAuthorityHistory(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT receipt_id FROM paypal_merchant_authority_receipts ORDER BY environment, account_fingerprint_sha256, credential_fingerprint_sha256, operation, version`)
	if err != nil {
		return ErrPayPalMerchantAuthorityUnavailable
	}
	type versionState struct {
		version int
		id      string
	}
	previous := make(map[string]versionState)
	challengeIDs := make(map[string]struct{})
	receiptCount := 0
	for rows.Next() {
		var receiptID string
		if err := rows.Scan(&receiptID); err != nil {
			_ = rows.Close()
			return ErrPayPalMerchantAuthorityUnavailable
		}
		row, loadErr := loadPayPalMerchantAuthorityReceipt(ctx, tx, receiptID)
		if loadErr != nil {
			_ = rows.Close()
			return loadErr
		}
		key := row.receipt.Environment + "\n" + row.accountFingerprint + "\n" + row.credentialFingerprint + "\n" + row.receipt.Operation
		prior := previous[key]
		wantVersion, wantSupersedes := prior.version+1, prior.id
		if prior.version == 0 {
			wantSupersedes = ""
		}
		checkedAt := row.receipt.CheckedAt.UTC().Format(time.RFC3339Nano)
		challengeExpiresAt := row.ownerChallengeExpiresAt.UTC().Format(time.RFC3339Nano)
		maxAge := row.permissionMaxAge
		wantExpiresAt := row.receipt.CheckedAt.UTC().Add(maxAge).Format(time.RFC3339Nano)
		intent := paypalMerchantAuthorityIntentMaterial{
			Domain: "bhg.paypal.merchant-authority.owner-intent", Version: 1, ActionKind: "grant",
			ReceiptID: receiptID, Environment: row.receipt.Environment,
			AccountFingerprint: row.accountFingerprint, CredentialFingerprint: row.credentialFingerprint,
			Operation: row.receipt.Operation, PermissionState: row.receipt.State,
			AuthoritySource: row.receipt.AuthoritySource, ReceiptVersion: row.receipt.Version,
			SupersedesReceiptID: row.receipt.SupersedesReceiptID,
			IdentityReference:   row.receipt.IdentityReference, ScopeReference: row.receipt.ScopeReference,
			FreshnessPolicyID: row.freshnessPolicyID, PermissionMaxAgeNS: int64(maxAge),
		}
		action, actionErr := payPalMerchantAuthorityOwnerAction(intent)
		actionDigest, actionDigestErr := action.DigestSHA256()
		material := paypalMerchantAuthorityReceiptMaterial{
			Domain: "bhg.paypal.merchant-authority.receipt", Version: 1,
			ReceiptID: receiptID, Environment: row.receipt.Environment,
			AccountFingerprint: row.accountFingerprint, CredentialFingerprint: row.credentialFingerprint,
			Operation: row.receipt.Operation, PermissionState: row.receipt.State,
			AuthoritySource: row.receipt.AuthoritySource, ReceiptVersion: row.receipt.Version,
			SupersedesReceiptID: row.receipt.SupersedesReceiptID,
			IdentityReference:   row.receipt.IdentityReference, ScopeReference: row.receipt.ScopeReference,
			OwnerActionSHA256: row.ownerActionSHA256, OwnerActionPayloadSHA256: row.ownerActionPayloadSHA256,
			OwnerActionEvidenceSHA256: row.ownerActionEvidenceSHA256,
			OwnerChallengeID:          row.ownerChallengeID, ActorCredentialSHA256: row.actorCredentialSHA256,
			OwnerVerifiedAt: checkedAt, OwnerChallengeExpiresAt: challengeExpiresAt,
			FreshnessPolicyID: row.freshnessPolicyID, PermissionMaxAgeNS: int64(maxAge),
			CheckedAt: checkedAt, ExpiresAt: row.receipt.ExpiresAt.UTC().Format(time.RFC3339Nano),
		}
		digest, digestErr := digestJSON(material)
		identityCredential, identityAccount, identitySHA, scopeCredential, scopeEnvironment, scopeSHA, scopeRead, scopeManage, bindErr := linkedMerchantAuthorityFacts(ctx, tx, row)
		if actionErr != nil || actionDigestErr != nil || actionDigest != row.ownerActionSHA256 ||
			action.PayloadSHA256 != row.ownerActionPayloadSHA256 || action.EvidenceSHA256 != row.ownerActionEvidenceSHA256 {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s owner action does not match its retained intent: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if digestErr != nil || digest != row.evidenceSHA256 {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s evidence digest does not match its row: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if !payPalMerchantAuthorityReceiptIDPattern.MatchString(receiptID) ||
			row.receipt.Environment != SandboxEnvironment || row.receipt.Operation != payPalMerchantAuthorityOperation ||
			row.receipt.State != PermissionGranted || row.receipt.AuthoritySource != payPalMerchantAuthoritySource ||
			row.receipt.Version != wantVersion || row.receipt.SupersedesReceiptID != wantSupersedes {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s has invalid environment, operation, state, source, or version linkage: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if !isSHA256Hex(row.accountFingerprint) || !isSHA256Hex(row.credentialFingerprint) ||
			!isSHA256Hex(row.ownerActionSHA256) || !isSHA256Hex(row.ownerActionPayloadSHA256) || !isSHA256Hex(row.ownerActionEvidenceSHA256) ||
			!payPalOwnerChallengeIDPattern.MatchString(row.ownerChallengeID) || !isSHA256Hex(row.actorCredentialSHA256) ||
			row.freshnessPolicyID != FreshnessPolicyID || maxAge <= 0 || row.receipt.CheckedAt.IsZero() ||
			row.receipt.CheckedAt.After(row.ownerChallengeExpiresAt) || row.ownerChallengeExpiresAt.Sub(row.receipt.CheckedAt) <= 0 ||
			row.ownerChallengeExpiresAt.Sub(row.receipt.CheckedAt) > payPalMerchantAuthorityMaxProof ||
			row.receipt.ExpiresAt.Format(time.RFC3339Nano) != wantExpiresAt ||
			checkedAt != row.receipt.CheckedAt.UTC().Format(time.RFC3339Nano) {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s has invalid freshness or owner-proof metadata: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if bindErr != nil {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s references malformed identity or scope rows: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if identityCredential != row.credentialFingerprint {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s identity app binding does not match its target: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if identityAccount != row.accountFingerprint {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s identity merchant binding does not match its target: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if identitySHA != row.receipt.IdentityReference.EvidenceSHA256 {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s identity digest does not match its reference: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if scopeCredential != row.credentialFingerprint || scopeEnvironment != row.receipt.Environment || scopeSHA != row.receipt.ScopeReference.EvidenceSHA256 {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s app-scope receipt does not match its target: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if !scopeRead || !scopeManage {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s is linked to insufficient app scopes: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		if _, exists := challengeIDs[row.ownerChallengeID]; exists {
			_ = rows.Close()
			return ErrExecutionReceiptIntegrity
		}
		challengeIDs[row.ownerChallengeID] = struct{}{}
		eventRef, refErr := linkedReceiptHistoryReference(ctx, tx, "paypal.merchant_authority.recorded", receiptID,
			row.evidenceSHA256, row.historySequence, "pmp")
		eventAt, eventAtErr := historyEventOccurredAt(ctx, tx, row.historySequence)
		if refErr != nil || eventAtErr != nil || eventAt != checkedAt || eventRef != row.receipt.Reference {
			_ = rows.Close()
			return fmt.Errorf("PayPal merchant-authority receipt %s history event does not match its row: %w", receiptID, ErrExecutionReceiptIntegrity)
		}
		previous[key] = versionState{version: row.receipt.Version, id: receiptID}
		receiptCount++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return ErrPayPalMerchantAuthorityUnavailable
	}
	if err := rows.Close(); err != nil {
		return ErrPayPalMerchantAuthorityUnavailable
	}
	var orphanedReceipts int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN paypal_merchant_authority_receipts AS receipt ON receipt.history_sequence=event.sequence
		WHERE event.event_kind='paypal.merchant_authority.recorded' AND receipt.receipt_id IS NULL`).Scan(&orphanedReceipts); err != nil {
		return ErrPayPalMerchantAuthorityUnavailable
	}
	if orphanedReceipts != 0 {
		return ErrExecutionReceiptIntegrity
	}
	revocations, err := tx.QueryContext(ctx, `SELECT revocation.revocation_id, revocation.receipt_id,
		revocation.receipt_evidence_sha256, revocation.owner_action_sha256,
		revocation.owner_action_payload_sha256, revocation.owner_action_evidence_sha256,
		revocation.owner_challenge_id, revocation.actor_credential_sha256,
		revocation.owner_verified_at, revocation.owner_challenge_expires_at, revocation.revoked_at,
		revocation.evidence_sha256, revocation.history_sequence,
		receipt.environment, receipt.account_fingerprint_sha256, receipt.credential_fingerprint_sha256,
		receipt.operation, receipt.authority_source, receipt.evidence_sha256, receipt.history_sequence
		FROM paypal_merchant_authority_revocations AS revocation
		LEFT JOIN paypal_merchant_authority_receipts AS receipt ON receipt.receipt_id=revocation.receipt_id
		ORDER BY revocation.history_sequence`)
	if err != nil {
		return ErrPayPalMerchantAuthorityUnavailable
	}
	revocationCount := 0
	for revocations.Next() {
		var revocationID, receiptID, receiptSHA, actionSHA, payloadSHA, actionEvidenceSHA string
		var challengeID, actorSHA, ownerVerifiedAt, challengeExpiresAt, revokedAt, evidenceSHA string
		var environment, accountFingerprint, credentialFingerprint, operation, source, linkedReceiptSHA string
		var historySequence, receiptHistorySequence int64
		if err := revocations.Scan(&revocationID, &receiptID, &receiptSHA, &actionSHA, &payloadSHA,
			&actionEvidenceSHA, &challengeID, &actorSHA, &ownerVerifiedAt, &challengeExpiresAt, &revokedAt,
			&evidenceSHA, &historySequence, &environment, &accountFingerprint, &credentialFingerprint,
			&operation, &source, &linkedReceiptSHA, &receiptHistorySequence); err != nil {
			_ = revocations.Close()
			return ErrPayPalMerchantAuthorityUnavailable
		}
		row, loadErr := loadPayPalMerchantAuthorityReceipt(ctx, tx, receiptID)
		if loadErr != nil {
			_ = revocations.Close()
			return loadErr
		}
		verifiedAt, parseVerified := time.Parse(time.RFC3339Nano, ownerVerifiedAt)
		challengeExpires, parseExpiry := time.Parse(time.RFC3339Nano, challengeExpiresAt)
		revokedTime, parseRevoked := time.Parse(time.RFC3339Nano, revokedAt)
		intent := paypalMerchantAuthorityRevocationIntentMaterial{
			Domain: "bhg.paypal.merchant-authority.revocation-intent", Version: 1,
			ActionKind: "revoke", RevocationID: revocationID, ReceiptReference: row.receipt.Reference,
			Environment: environment, AccountFingerprint: accountFingerprint,
			CredentialFingerprint: credentialFingerprint, Operation: operation, AuthoritySource: source,
		}
		expectedAction, actionErr := payPalMerchantAuthorityRevocationOwnerAction(intent)
		actionDigest, actionDigestErr := expectedAction.DigestSHA256()
		material := paypalMerchantAuthorityRevocationMaterial{
			Domain: "bhg.paypal.merchant-authority.revocation", Version: 1,
			RevocationID: revocationID, ReceiptID: receiptID, ReceiptEvidenceSHA256: receiptSHA,
			OwnerActionSHA256: actionSHA, OwnerActionPayloadSHA256: payloadSHA,
			OwnerActionEvidenceSHA256: actionEvidenceSHA, OwnerChallengeID: challengeID,
			ActorCredentialSHA256: actorSHA, OwnerVerifiedAt: ownerVerifiedAt,
			OwnerChallengeExpiresAt: challengeExpiresAt, RevokedAt: revokedAt,
		}
		expectedDigest, digestErr := digestJSON(material)
		if actionErr != nil || actionDigestErr != nil || actionDigest != actionSHA ||
			expectedAction.PayloadSHA256 != payloadSHA || expectedAction.EvidenceSHA256 != actionEvidenceSHA ||
			!payPalMerchantAuthorityRevocationIDPattern.MatchString(revocationID) || !payPalMerchantAuthorityReceiptIDPattern.MatchString(receiptID) ||
			!isSHA256Hex(receiptSHA) || receiptSHA != linkedReceiptSHA || !isSHA256Hex(actionSHA) || !isSHA256Hex(payloadSHA) ||
			!isSHA256Hex(actionEvidenceSHA) || !payPalOwnerChallengeIDPattern.MatchString(challengeID) || !isSHA256Hex(actorSHA) ||
			parseVerified != nil || parseExpiry != nil || parseRevoked != nil || verifiedAt.IsZero() || revokedTime != verifiedAt ||
			!verifiedAt.Before(challengeExpires) || challengeExpires.Sub(verifiedAt) > payPalMerchantAuthorityMaxProof ||
			revokedTime.Before(row.receipt.CheckedAt) ||
			row.historySequence >= historySequence || historySequence <= receiptHistorySequence || expectedDigest != evidenceSHA || digestErr != nil {
			_ = revocations.Close()
			return ErrExecutionReceiptIntegrity
		}
		if _, exists := challengeIDs[challengeID]; exists {
			_ = revocations.Close()
			return ErrExecutionReceiptIntegrity
		}
		challengeIDs[challengeID] = struct{}{}
		if _, refErr := linkedReceiptHistoryReference(ctx, tx, "paypal.merchant_authority.revoked", revocationID,
			evidenceSHA, historySequence, "pvr"); refErr != nil {
			_ = revocations.Close()
			return ErrExecutionReceiptIntegrity
		}
		eventAt, eventAtErr := historyEventOccurredAt(ctx, tx, historySequence)
		if eventAtErr != nil || eventAt != revokedAt {
			_ = revocations.Close()
			return ErrExecutionReceiptIntegrity
		}
		revocationCount++
	}
	if err := revocations.Err(); err != nil {
		_ = revocations.Close()
		return ErrPayPalMerchantAuthorityUnavailable
	}
	if err := revocations.Close(); err != nil {
		return ErrPayPalMerchantAuthorityUnavailable
	}
	var orphanedRevocations int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM history_events AS event
		LEFT JOIN paypal_merchant_authority_revocations AS revocation ON revocation.history_sequence=event.sequence
		WHERE event.event_kind='paypal.merchant_authority.revoked' AND revocation.revocation_id IS NULL`).Scan(&orphanedRevocations); err != nil {
		return ErrPayPalMerchantAuthorityUnavailable
	}
	if orphanedRevocations != 0 || receiptCount < 0 || revocationCount < 0 {
		return ErrExecutionReceiptIntegrity
	}
	return nil
}

func linkedMerchantAuthorityFacts(ctx context.Context, tx *sql.Tx, row storedPayPalMerchantAuthorityReceipt) (string, string, string, string, string, string, bool, bool, error) {
	var identityEnvironment, identityCredential, identityAccount, identityType, identitySHA, identityCheckedAt string
	var identityVerified, scopeRead, scopeManage int
	err := tx.QueryRowContext(ctx, `SELECT environment, credential_fingerprint_sha256,
		account_fingerprint_sha256, account_type, verified_account, evidence_sha256, checked_at
		FROM paypal_account_identity_checks WHERE check_id=?`, row.receipt.IdentityReference.ReceiptID).Scan(
		&identityEnvironment, &identityCredential, &identityAccount, &identityType, &identityVerified, &identitySHA, &identityCheckedAt)
	if err != nil {
		return "", "", "", "", "", "", false, false, ErrExecutionReceiptIntegrity
	}
	identityTime, parseErr := time.Parse(time.RFC3339Nano, identityCheckedAt)
	identityEventAt, identityEventErr := historyEventOccurredAt(ctx, tx, row.receipt.IdentityReference.HistorySequence)
	identityStatus := PayPalSandboxAccountIdentityStatus{
		CheckID: row.receipt.IdentityReference.ReceiptID, CheckedAt: identityTime,
		AccountType: identityType, VerifiedAccount: identityVerified == 1,
		accountFingerprintSHA256: identityAccount,
	}
	identityStatus.AccountReference = payPalAccountReference(identityAccount)
	if parseErr != nil || identityEventErr != nil || identityEventAt != identityCheckedAt || identityEnvironment != SandboxEnvironment || identityVerified != 1 ||
		!validPayPalAccountType(identityType) || identitySHA != payPalIdentityEvidenceDigest(identityStatus, identityCredential) {
		return "", "", "", "", "", "", false, false, ErrExecutionReceiptIntegrity
	}
	var scopeCredential, scopeEnvironment, appIDFingerprint, scopeSHA, scopeCheckedAt string
	err = tx.QueryRowContext(ctx, `SELECT environment, credential_fingerprint_sha256,
		invoice_read, invoice_manage, app_id_fingerprint_sha256, evidence_sha256, checked_at
		FROM paypal_scope_checks WHERE check_id=?`, row.receipt.ScopeReference.ReceiptID).Scan(
		&scopeEnvironment, &scopeCredential, &scopeRead, &scopeManage, &appIDFingerprint, &scopeSHA, &scopeCheckedAt)
	if err != nil || (scopeRead != 0 && scopeRead != 1) || (scopeManage != 0 && scopeManage != 1) {
		return "", "", "", "", "", "", false, false, ErrExecutionReceiptIntegrity
	}
	scopeTime, parseErr := time.Parse(time.RFC3339Nano, scopeCheckedAt)
	scopeEventAt, scopeEventErr := historyEventOccurredAt(ctx, tx, row.receipt.ScopeReference.HistorySequence)
	scopeStatus := PayPalSandboxScopeStatus{
		CheckID: row.receipt.ScopeReference.ReceiptID, CheckedAt: scopeTime,
		InvoiceRead: scopeRead == 1, InvoiceManage: scopeManage == 1,
		AppIDFingerprintSHA256:      appIDFingerprint,
		credentialFingerprintSHA256: scopeCredential,
	}
	if parseErr != nil || scopeEventErr != nil || scopeEventAt != scopeCheckedAt || scopeEnvironment != SandboxEnvironment ||
		(appIDFingerprint != "" && !isSHA256(appIDFingerprint)) ||
		scopeSHA != payPalScopeEvidenceDigest(scopeStatus, scopeCredential) {
		return "", "", "", "", "", "", false, false, ErrExecutionReceiptIntegrity
	}
	return identityCredential, identityAccount, identitySHA, scopeCredential, scopeEnvironment, scopeSHA,
		scopeRead == 1, scopeManage == 1, nil
}

func receiptHistoryReference(ctx context.Context, db *sql.DB, kind, receiptID, evidenceSHA, occurredAt, prefix string) (ReceiptReference, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ReceiptReference{}, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT sequence, hash, occurred_at FROM history_events
		WHERE event_kind=? AND entity_id=? AND detail_sha256=?`, kind, receiptID, evidenceSHA)
	if err != nil {
		return ReceiptReference{}, ErrLedgerUnavailable
	}
	defer rows.Close()
	if !rows.Next() {
		return ReceiptReference{}, ErrExecutionReceiptIntegrity
	}
	var reference ReceiptReference
	var recordedAt string
	reference.ReceiptID, reference.EvidenceSHA256 = receiptID, evidenceSHA
	if err := rows.Scan(&reference.HistorySequence, &reference.HistoryEventSHA256, &recordedAt); err != nil {
		return ReceiptReference{}, ErrLedgerUnavailable
	}
	if rows.Next() || rows.Err() != nil || reference.HistorySequence <= 0 || recordedAt != occurredAt ||
		!validReference(reference, prefix) {
		return ReceiptReference{}, ErrExecutionReceiptIntegrity
	}
	return reference, nil
}

func linkedReceiptHistoryReference(ctx context.Context, tx *sql.Tx, kind, receiptID, evidenceSHA string, sequence int64, prefix string) (ReceiptReference, error) {
	var reference ReceiptReference
	var eventKind, entityID, detailSHA, occurredAt string
	if tx == nil || sequence <= 0 {
		return reference, ErrExecutionReceiptIntegrity
	}
	err := tx.QueryRowContext(ctx, `SELECT hash, event_kind, entity_id, detail_sha256, occurred_at
		FROM history_events WHERE sequence=?`, sequence).Scan(
		&reference.HistoryEventSHA256, &eventKind, &entityID, &detailSHA, &occurredAt)
	if err != nil {
		return reference, ErrExecutionReceiptIntegrity
	}
	if eventKind != kind || entityID != receiptID || detailSHA != evidenceSHA || !isSHA256Hex(reference.HistoryEventSHA256) {
		return ReceiptReference{}, ErrExecutionReceiptIntegrity
	}
	reference.ReceiptID, reference.EvidenceSHA256, reference.HistorySequence = receiptID, evidenceSHA, sequence
	if !validReference(reference, prefix) {
		return ReceiptReference{}, ErrExecutionReceiptIntegrity
	}
	return reference, nil
}

func historyEventOccurredAt(ctx context.Context, tx *sql.Tx, sequence int64) (string, error) {
	var occurredAt string
	if tx == nil || sequence <= 0 {
		return "", ErrExecutionReceiptIntegrity
	}
	if err := tx.QueryRowContext(ctx, `SELECT occurred_at FROM history_events WHERE sequence=?`, sequence).Scan(&occurredAt); err != nil {
		return "", ErrExecutionReceiptIntegrity
	}
	return occurredAt, nil
}
