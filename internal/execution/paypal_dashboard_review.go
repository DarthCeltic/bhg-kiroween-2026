package execution

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const payPalDashboardReviewPolicyID = "paypal_dashboard_seller_app_review_v1"

var payPalDashboardReviewIDPattern = regexp.MustCompile(`^pda_[a-f0-9]{32}$`)

var (
	ErrPayPalDashboardReviewUnavailable  = errors.New("PayPal dashboard review evidence is unavailable")
	ErrPayPalDashboardReviewPrerequisite = errors.New("current Sandbox seller identity and Invoicing read scope are required")
	ErrPayPalDashboardReviewAction       = errors.New("PayPal dashboard review action is invalid or stale")
	ErrPayPalDashboardReviewProof        = errors.New("fresh exact owner verification is required for the dashboard review")
)

// PayPalDashboardSellerAppReviewReceipt is a redacted local owner-reviewed
// observation. The digest identifies the artifact the owner reviewed; it does
// not turn a screenshot into provider-origin proof or qualify a dispatch gate.
type PayPalDashboardSellerAppReviewReceipt struct {
	Reference             ReceiptReference `json:"reference"`
	Environment           string           `json:"environment"`
	SellerAccountType     string           `json:"seller_account_type"`
	InvoicingEnabled      bool             `json:"invoicing_enabled"`
	ArtifactSHA256        string           `json:"artifact_sha256"`
	IdentityReference     ReceiptReference `json:"identity_reference"`
	ScopeReference        ReceiptReference `json:"scope_reference"`
	ReviewedAt            time.Time        `json:"reviewed_at"`
	ExpiresAt             time.Time        `json:"expires_at"`
	OwnerReviewed         bool             `json:"owner_reviewed"`
	ProviderOriginProof   bool             `json:"provider_origin_proof"`
	DispatchGateQualified bool             `json:"dispatch_gate_qualified"`
}

type paypalDashboardReviewIntent struct {
	Domain                string           `json:"domain"`
	Version               int              `json:"version"`
	ReceiptID             string           `json:"receipt_id"`
	Environment           string           `json:"environment"`
	SellerFingerprint     string           `json:"seller_fingerprint_sha256"`
	SellerAccountType     string           `json:"seller_account_type"`
	CredentialFingerprint string           `json:"credential_fingerprint_sha256"`
	AppFingerprint        string           `json:"app_id_fingerprint_sha256"`
	InvoicingEnabled      bool             `json:"invoicing_enabled"`
	ArtifactSHA256        string           `json:"artifact_sha256"`
	IdentityReference     ReceiptReference `json:"identity_reference"`
	ScopeReference        ReceiptReference `json:"scope_reference"`
	ReviewVersion         int              `json:"review_version"`
	SupersedesReviewID    string           `json:"supersedes_review_id,omitempty"`
	FreshnessPolicyID     string           `json:"freshness_policy_id"`
	PermissionMaxAgeNS    int64            `json:"permission_max_age_ns"`
}

type paypalDashboardReviewRecordMaterial struct {
	Domain                    string           `json:"domain"`
	Version                   int              `json:"version"`
	ReceiptID                 string           `json:"receipt_id"`
	Environment               string           `json:"environment"`
	SellerFingerprint         string           `json:"seller_fingerprint_sha256"`
	SellerAccountType         string           `json:"seller_account_type"`
	CredentialFingerprint     string           `json:"credential_fingerprint_sha256"`
	AppFingerprint            string           `json:"app_id_fingerprint_sha256"`
	InvoicingEnabled          bool             `json:"invoicing_enabled"`
	ArtifactSHA256            string           `json:"artifact_sha256"`
	IdentityReference         ReceiptReference `json:"identity_reference"`
	ScopeReference            ReceiptReference `json:"scope_reference"`
	ReviewVersion             int              `json:"review_version"`
	SupersedesReviewID        string           `json:"supersedes_review_id,omitempty"`
	OwnerActionSHA256         string           `json:"owner_action_sha256"`
	OwnerActionPayloadSHA256  string           `json:"owner_action_payload_sha256"`
	OwnerActionEvidenceSHA256 string           `json:"owner_action_evidence_sha256"`
	OwnerChallengeID          string           `json:"owner_challenge_id"`
	ActorCredentialSHA256     string           `json:"actor_credential_sha256"`
	OwnerVerifiedAt           string           `json:"owner_verified_at"`
	OwnerChallengeExpiresAt   string           `json:"owner_challenge_expires_at"`
	FreshnessPolicyID         string           `json:"freshness_policy_id"`
	PermissionMaxAgeNS        int64            `json:"permission_max_age_ns"`
	ReviewedAt                string           `json:"reviewed_at"`
	ExpiresAt                 string           `json:"expires_at"`
}

// PreparePayPalDashboardSellerAppReviewAction binds a fresh owner review to
// the current service-owned Sandbox seller, token app identity, LIPP receipt,
// scope receipt, and an opaque digest of the dashboard evidence. The raw
// artifact is never accepted or retained by this method.
func (linker *PayPalSandboxIdentityLinker) PreparePayPalDashboardSellerAppReviewAction(
	ctx context.Context,
	artifactSHA256 string,
	policy FreshnessPolicy,
) (authority.OwnerAction, error) {
	if !validFingerprint(artifactSHA256) {
		return authority.OwnerAction{}, ErrPayPalDashboardReviewAction
	}
	binding, err := linker.currentPayPalMerchantAuthorityBinding(ctx, policy)
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalDashboardReviewUnavailable
	}
	if !binding.identity.VerifiedAccount || binding.identity.AccountType != "BUSINESS" ||
		!binding.scope.InvoiceRead || !validFingerprint(binding.scope.AppIDFingerprintSHA256) {
		return authority.OwnerAction{}, ErrPayPalDashboardReviewPrerequisite
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalDashboardReviewUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireAvailableLedger(ctx, linker.Ledger); err != nil {
		return authority.OwnerAction{}, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return authority.OwnerAction{}, ErrExecutionReceiptIntegrity
	}
	if err := verifyCurrentPayPalMerchantAuthorityBinding(ctx, tx, binding, time.Now().UTC()); err != nil {
		return authority.OwnerAction{}, ErrPayPalDashboardReviewPrerequisite
	}
	version, supersedes, err := latestPayPalDashboardReviewVersion(ctx, tx, binding.target)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	receiptID, err := newExecutionID("pda")
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalDashboardReviewUnavailable
	}
	intent := dashboardReviewIntent(receiptID, version+1, supersedes, artifactSHA256, binding, policy)
	return payPalDashboardReviewOwnerAction(intent)
}

// RecordPayPalDashboardSellerAppReview persists a human-reviewed dashboard
// observation after the exact owner action has been verified. The resulting
// receipt is only one part of the read-only composite and never proves a
// PayPal-origin role or enables provider writes.
func (linker *PayPalSandboxIdentityLinker) RecordPayPalDashboardSellerAppReview(
	ctx context.Context,
	artifactSHA256 string,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
	policy FreshnessPolicy,
) (PayPalDashboardSellerAppReviewReceipt, error) {
	if linker == nil || linker.Ledger == nil || linker.Ledger.db == nil || linker.Ledger.lock == nil || ctx == nil || ctx.Err() != nil ||
		!validFingerprint(artifactSHA256) {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewUnavailable
	}
	binding, err := linker.currentPayPalMerchantAuthorityBinding(ctx, policy)
	if err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewUnavailable
	}
	if !binding.identity.VerifiedAccount || binding.identity.AccountType != "BUSINESS" ||
		!binding.scope.InvoiceRead || !validFingerprint(binding.scope.AppIDFingerprintSHA256) {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewPrerequisite
	}
	receiptID, ok := parsePayPalDashboardReviewActionID(action.ActionID)
	if !ok {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewAction
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireAvailableLedger(ctx, linker.Ledger); err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrExecutionReceiptIntegrity
	}
	if err := verifyCurrentPayPalMerchantAuthorityBinding(ctx, tx, binding, time.Now().UTC()); err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewPrerequisite
	}
	version, supersedes, err := latestPayPalDashboardReviewVersion(ctx, tx, binding.target)
	if err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, err
	}
	intent := dashboardReviewIntent(receiptID, version+1, supersedes, artifactSHA256, binding, policy)
	expectedAction, err := payPalDashboardReviewOwnerAction(intent)
	if err != nil || action != expectedAction || !validFreshVerifiedOwnerAction(proof, expectedAction, time.Now().UTC()) {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewProof
	}
	if err := ensurePayPalOwnerChallengeUnused(ctx, tx, proof.ChallengeID()); err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, err
	}
	reviewedAt := proof.VerifiedAt().UTC()
	expiresAt := reviewedAt.Add(policy.PermissionMaxAge)
	record := paypalDashboardReviewRecordMaterial{
		Domain: "bhg.paypal.dashboard-seller-app-review.receipt", Version: 1,
		ReceiptID: receiptID, Environment: binding.target.Environment,
		SellerFingerprint: binding.target.AccountFingerprintSHA256, SellerAccountType: binding.identity.AccountType,
		CredentialFingerprint: binding.target.CredentialFingerprintSHA256,
		AppFingerprint:        binding.scope.AppIDFingerprintSHA256, InvoicingEnabled: true,
		ArtifactSHA256: artifactSHA256, IdentityReference: binding.identity.Reference, ScopeReference: binding.scope.Reference,
		ReviewVersion: version + 1, SupersedesReviewID: supersedes,
		OwnerActionSHA256: proof.ActionSHA256(), OwnerActionPayloadSHA256: expectedAction.PayloadSHA256,
		OwnerActionEvidenceSHA256: expectedAction.EvidenceSHA256, OwnerChallengeID: proof.ChallengeID(),
		ActorCredentialSHA256: proof.CredentialSHA256(), OwnerVerifiedAt: reviewedAt.Format(time.RFC3339Nano),
		OwnerChallengeExpiresAt: proof.ExpiresAt().UTC().Format(time.RFC3339Nano),
		FreshnessPolicyID:       policy.ID, PermissionMaxAgeNS: int64(policy.PermissionMaxAge),
		ReviewedAt: reviewedAt.Format(time.RFC3339Nano), ExpiresAt: expiresAt.Format(time.RFC3339Nano),
	}
	evidenceSHA, err := digestJSON(record)
	if err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewUnavailable
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "paypal.first_party.dashboard_reviewed", receiptID, evidenceSHA, record.ReviewedAt)
	if err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewUnavailable
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO paypal_first_party_dashboard_reviews(
		review_id, environment, account_fingerprint_sha256, credential_fingerprint_sha256,
		app_id_fingerprint_sha256, seller_account_type, invoicing_enabled, artifact_sha256,
		identity_check_id, identity_evidence_sha256, identity_history_sequence,
		scope_check_id, scope_evidence_sha256, scope_history_sequence, version, supersedes_review_id,
		owner_action_sha256, owner_action_payload_sha256, owner_action_evidence_sha256, owner_challenge_id,
		actor_credential_sha256, owner_verified_at, owner_challenge_expires_at, freshness_policy_id,
		permission_max_age_ns, reviewed_at, expires_at, evidence_sha256, history_sequence
	) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		receiptID, record.Environment, record.SellerFingerprint, binding.target.CredentialFingerprintSHA256,
		record.AppFingerprint, record.SellerAccountType, record.ArtifactSHA256,
		record.IdentityReference.ReceiptID, record.IdentityReference.EvidenceSHA256, record.IdentityReference.HistorySequence,
		record.ScopeReference.ReceiptID, record.ScopeReference.EvidenceSHA256, record.ScopeReference.HistorySequence,
		record.ReviewVersion, nullableText(record.SupersedesReviewID), record.OwnerActionSHA256,
		record.OwnerActionPayloadSHA256, record.OwnerActionEvidenceSHA256, record.OwnerChallengeID,
		record.ActorCredentialSHA256, record.OwnerVerifiedAt, record.OwnerChallengeExpiresAt,
		record.FreshnessPolicyID, record.PermissionMaxAgeNS, record.ReviewedAt, record.ExpiresAt, evidenceSHA, historySequence)
	if err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewUnavailable
	}
	if err := tx.Commit(); err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrPayPalDashboardReviewUnavailable
	}
	reference, err := receiptHistoryReference(ctx, linker.Ledger.db, "paypal.first_party.dashboard_reviewed", receiptID, evidenceSHA, record.ReviewedAt, "pda")
	if err != nil {
		return PayPalDashboardSellerAppReviewReceipt{}, ErrExecutionReceiptIntegrity
	}
	review := paypalDashboardSellerAppReview{
		Reference: reference, IdentityReference: record.IdentityReference, ScopeReference: record.ScopeReference,
		Environment: record.Environment, SellerAccountFingerprint: record.SellerFingerprint,
		SellerAccountType: record.SellerAccountType, AppIDFingerprint: record.AppFingerprint,
		CredentialFingerprint: binding.target.CredentialFingerprintSHA256,
		InvoicingEnabled:      true, ArtifactSHA256: record.ArtifactSHA256,
		ReviewVersion: record.ReviewVersion, SupersedesReviewID: record.SupersedesReviewID,
		OwnerActionSHA256: record.OwnerActionSHA256, OwnerActionPayloadSHA256: record.OwnerActionPayloadSHA256,
		OwnerActionEvidenceSHA256: record.OwnerActionEvidenceSHA256,
		OwnerChallengeID:          record.OwnerChallengeID, OwnerCredentialSHA256: record.ActorCredentialSHA256,
		OwnerVerifiedAt: reviewedAt, OwnerChallengeExpiresAt: proof.ExpiresAt().UTC(), ReviewedAt: reviewedAt, ExpiresAt: expiresAt,
		FreshnessPolicyID: record.FreshnessPolicyID, PermissionMaxAgeNS: record.PermissionMaxAgeNS,
	}
	return PayPalDashboardSellerAppReviewReceipt{
		Reference: reference, Environment: review.Environment, SellerAccountType: review.SellerAccountType,
		InvoicingEnabled: true, ArtifactSHA256: review.ArtifactSHA256,
		IdentityReference: review.IdentityReference, ScopeReference: review.ScopeReference,
		ReviewedAt: review.ReviewedAt, ExpiresAt: review.ExpiresAt,
		OwnerReviewed: true, ProviderOriginProof: false, DispatchGateQualified: false,
	}, nil
}

func dashboardReviewIntent(receiptID string, version int, supersedes, artifactSHA256 string,
	binding paypalMerchantAuthorityBinding, policy FreshnessPolicy) paypalDashboardReviewIntent {
	return paypalDashboardReviewIntent{
		Domain: "bhg.paypal.dashboard-seller-app-review.owner-intent", Version: 1,
		ReceiptID: receiptID, Environment: binding.target.Environment,
		SellerFingerprint: binding.target.AccountFingerprintSHA256, SellerAccountType: binding.identity.AccountType,
		CredentialFingerprint: binding.target.CredentialFingerprintSHA256,
		AppFingerprint:        binding.scope.AppIDFingerprintSHA256, InvoicingEnabled: true,
		ArtifactSHA256: artifactSHA256, IdentityReference: binding.identity.Reference, ScopeReference: binding.scope.Reference,
		ReviewVersion: version, SupersedesReviewID: supersedes, FreshnessPolicyID: policy.ID,
		PermissionMaxAgeNS: int64(policy.PermissionMaxAge),
	}
}

func payPalDashboardReviewOwnerAction(intent paypalDashboardReviewIntent) (authority.OwnerAction, error) {
	payloadSHA, err := digestJSON(intent)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	evidenceSHA, err := digestJSON(struct {
		Domain            string           `json:"domain"`
		Version           int              `json:"version"`
		IdentityReference ReceiptReference `json:"identity_reference"`
		ScopeReference    ReceiptReference `json:"scope_reference"`
	}{"bhg.paypal.dashboard-seller-app-review.owner-evidence", 1, intent.IdentityReference, intent.ScopeReference})
	if err != nil {
		return authority.OwnerAction{}, err
	}
	return authority.OwnerAction{
		ActionID:        "paypal-dashboard-seller-app-review:" + intent.ReceiptID,
		Operation:       "paypal.dashboard.review.seller-app",
		AccountIdentity: payPalAccountReference(intent.SellerFingerprint),
		PayloadSHA256:   payloadSHA, EvidenceSHA256: evidenceSHA,
		PolicyID: payPalDashboardReviewPolicyID, PolicyVersion: 1,
	}, nil
}

func parsePayPalDashboardReviewActionID(value string) (string, bool) {
	const prefix = "paypal-dashboard-seller-app-review:"
	if len(value) != len(prefix)+36 || value[:len(prefix)] != prefix {
		return "", false
	}
	receiptID := value[len(prefix):]
	return receiptID, payPalDashboardReviewIDPattern.MatchString(receiptID)
}

func latestPayPalDashboardReviewVersion(ctx context.Context, tx *sql.Tx, target Target) (int, string, error) {
	var version int
	var supersedes string
	err := tx.QueryRowContext(ctx, `SELECT version, review_id FROM paypal_first_party_dashboard_reviews
		WHERE environment=? AND account_fingerprint_sha256=? AND credential_fingerprint_sha256=?
		ORDER BY version DESC LIMIT 1`, target.Environment, target.AccountFingerprintSHA256,
		target.CredentialFingerprintSHA256).Scan(&version, &supersedes)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	if err != nil {
		return 0, "", ErrPayPalDashboardReviewUnavailable
	}
	return version, supersedes, nil
}

func readCurrentPayPalDashboardReview(ctx context.Context, tx *sql.Tx, target Target,
	identity AccountIdentityEvidence, scopes InvoiceScopeEvidence) (*paypalDashboardSellerAppReview, error) {
	var record paypalDashboardReviewRecordMaterial
	var credentialFingerprint, ownerActionSHA, evidenceSHA string
	var identityID, identitySHA string
	var identitySequence int64
	var scopeID, scopeSHA string
	var scopeSequence int64
	var ownerChallengeExpiresAt, ownerVerifiedAt string
	var historySequence int64
	var invoicingEnabled int
	err := tx.QueryRowContext(ctx, `SELECT review_id, environment, account_fingerprint_sha256,
		credential_fingerprint_sha256, app_id_fingerprint_sha256, seller_account_type, invoicing_enabled,
		artifact_sha256, identity_check_id, identity_evidence_sha256, identity_history_sequence,
		scope_check_id, scope_evidence_sha256, scope_history_sequence, version, COALESCE(supersedes_review_id,''),
		owner_action_sha256, owner_action_payload_sha256, owner_action_evidence_sha256, owner_challenge_id,
		actor_credential_sha256, owner_verified_at, owner_challenge_expires_at, freshness_policy_id,
		permission_max_age_ns, reviewed_at, expires_at, evidence_sha256, history_sequence
		FROM paypal_first_party_dashboard_reviews WHERE environment=? AND account_fingerprint_sha256=?
		AND credential_fingerprint_sha256=? ORDER BY version DESC LIMIT 1`,
		target.Environment, target.AccountFingerprintSHA256, target.CredentialFingerprintSHA256).Scan(
		&record.ReceiptID, &record.Environment, &record.SellerFingerprint, &credentialFingerprint,
		&record.AppFingerprint, &record.SellerAccountType, &invoicingEnabled,
		&record.ArtifactSHA256, &identityID, &identitySHA, &identitySequence,
		&scopeID, &scopeSHA, &scopeSequence, &record.ReviewVersion, &record.SupersedesReviewID,
		&ownerActionSHA, &record.OwnerActionPayloadSHA256, &record.OwnerActionEvidenceSHA256, &record.OwnerChallengeID,
		&record.ActorCredentialSHA256, &ownerVerifiedAt, &ownerChallengeExpiresAt, &record.FreshnessPolicyID,
		&record.PermissionMaxAgeNS, &record.ReviewedAt, &record.ExpiresAt, &evidenceSHA, &historySequence)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, ErrPayPalDashboardReviewUnavailable
	}
	if invoicingEnabled != 1 {
		return nil, ErrExecutionReceiptIntegrity
	}
	record.Domain = "bhg.paypal.dashboard-seller-app-review.receipt"
	record.Version = 1
	record.InvoicingEnabled = true
	record.OwnerActionSHA256 = ownerActionSHA
	record.OwnerVerifiedAt = ownerVerifiedAt
	record.OwnerChallengeExpiresAt = ownerChallengeExpiresAt
	record.IdentityReference = identity.Reference
	record.ScopeReference = scopes.Reference
	record.CredentialFingerprint = credentialFingerprint
	if identityID != identity.Reference.ReceiptID || identitySHA != identity.Reference.EvidenceSHA256 ||
		identitySequence != identity.Reference.HistorySequence || scopeID != scopes.Reference.ReceiptID ||
		scopeSHA != scopes.Reference.EvidenceSHA256 || scopeSequence != scopes.Reference.HistorySequence {
		return nil, ErrPayPalDashboardReviewPrerequisite
	}
	if !payPalDashboardReviewIDPattern.MatchString(record.ReceiptID) || record.Environment != SandboxEnvironment ||
		record.SellerFingerprint != target.AccountFingerprintSHA256 || credentialFingerprint != target.CredentialFingerprintSHA256 ||
		record.AppFingerprint != scopes.AppIDFingerprintSHA256 || record.SellerAccountType != "BUSINESS" ||
		!validFingerprint(record.ArtifactSHA256) || record.FreshnessPolicyID != FreshnessPolicyID || record.PermissionMaxAgeNS <= 0 ||
		!validReference(identity.Reference, "pai") || !validReference(scopes.Reference, "psc") ||
		!payPalOwnerChallengeIDPattern.MatchString(record.OwnerChallengeID) || !validFingerprint(record.ActorCredentialSHA256) ||
		!validFingerprint(ownerActionSHA) || !validFingerprint(record.OwnerActionPayloadSHA256) || !validFingerprint(record.OwnerActionEvidenceSHA256) {
		return nil, ErrExecutionReceiptIntegrity
	}
	verifiedAt, verifiedErr := time.Parse(time.RFC3339Nano, ownerVerifiedAt)
	challengeExpiresAt, challengeErr := time.Parse(time.RFC3339Nano, ownerChallengeExpiresAt)
	reviewedAt, reviewedErr := time.Parse(time.RFC3339Nano, record.ReviewedAt)
	expiresAt, expiresErr := time.Parse(time.RFC3339Nano, record.ExpiresAt)
	if verifiedErr != nil || challengeErr != nil || reviewedErr != nil || expiresErr != nil ||
		verifiedAt.IsZero() || verifiedAt != reviewedAt || !verifiedAt.Before(challengeExpiresAt) ||
		challengeExpiresAt.Sub(verifiedAt) > payPalMerchantAuthorityMaxProof || expiresAt.Sub(reviewedAt) != time.Duration(record.PermissionMaxAgeNS) {
		return nil, ErrExecutionReceiptIntegrity
	}
	intent := paypalDashboardReviewIntent{
		Domain: "bhg.paypal.dashboard-seller-app-review.owner-intent", Version: 1,
		ReceiptID: record.ReceiptID, Environment: record.Environment,
		SellerFingerprint: record.SellerFingerprint, SellerAccountType: record.SellerAccountType,
		CredentialFingerprint: credentialFingerprint,
		AppFingerprint:        record.AppFingerprint, InvoicingEnabled: true, ArtifactSHA256: record.ArtifactSHA256,
		IdentityReference: record.IdentityReference, ScopeReference: record.ScopeReference,
		ReviewVersion: record.ReviewVersion, SupersedesReviewID: record.SupersedesReviewID,
		FreshnessPolicyID: record.FreshnessPolicyID, PermissionMaxAgeNS: record.PermissionMaxAgeNS,
	}
	expectedAction, actionErr := payPalDashboardReviewOwnerAction(intent)
	expectedActionSHA, digestErr := expectedAction.DigestSHA256()
	computedEvidenceSHA, recordErr := digestJSON(record)
	if actionErr != nil || digestErr != nil || recordErr != nil || expectedActionSHA != ownerActionSHA ||
		expectedAction.PayloadSHA256 != record.OwnerActionPayloadSHA256 ||
		expectedAction.EvidenceSHA256 != record.OwnerActionEvidenceSHA256 || computedEvidenceSHA != evidenceSHA {
		return nil, ErrExecutionReceiptIntegrity
	}
	reference, err := verifiedHistoryReference(ctx, tx, "paypal.first_party.dashboard_reviewed", record.ReceiptID,
		evidenceSHA, record.ReviewedAt, "pda")
	if err != nil || reference.HistorySequence != historySequence {
		return nil, ErrExecutionReceiptIntegrity
	}
	if record.ReviewVersion == 1 && record.SupersedesReviewID != "" || record.ReviewVersion > 1 &&
		!payPalDashboardReviewIDPattern.MatchString(record.SupersedesReviewID) {
		return nil, ErrExecutionReceiptIntegrity
	}
	return &paypalDashboardSellerAppReview{
		Reference: reference, IdentityReference: record.IdentityReference, ScopeReference: record.ScopeReference,
		Environment: record.Environment, SellerAccountFingerprint: record.SellerFingerprint,
		SellerAccountType: record.SellerAccountType, AppIDFingerprint: record.AppFingerprint,
		CredentialFingerprint: credentialFingerprint,
		InvoicingEnabled:      true, ArtifactSHA256: record.ArtifactSHA256,
		ReviewVersion: record.ReviewVersion, SupersedesReviewID: record.SupersedesReviewID,
		OwnerActionSHA256: ownerActionSHA, OwnerActionPayloadSHA256: record.OwnerActionPayloadSHA256,
		OwnerActionEvidenceSHA256: record.OwnerActionEvidenceSHA256, OwnerChallengeID: record.OwnerChallengeID,
		OwnerCredentialSHA256: record.ActorCredentialSHA256, OwnerVerifiedAt: verifiedAt,
		OwnerChallengeExpiresAt: challengeExpiresAt, ReviewedAt: reviewedAt, ExpiresAt: expiresAt,
		FreshnessPolicyID: record.FreshnessPolicyID, PermissionMaxAgeNS: record.PermissionMaxAgeNS,
	}, nil
}
