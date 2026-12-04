package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
)

const (
	payPalExactInvoiceReadPolicyID = "paypal_exact_invoice_read_v1"
	payPalExactInvoiceReadPath     = "/v2/invoicing/invoices/{invoice_id}"
)

var (
	ErrPayPalExactInvoiceReadUnavailable = errors.New("protected exact Sandbox invoice read is unavailable")
	ErrPayPalExactInvoiceReadAction      = errors.New("exact Sandbox invoice read action is invalid or stale")
	ErrPayPalExactInvoiceReadProof       = errors.New("fresh exact owner verification is required for this invoice read")
)

type PayPalExactInvoiceReadReceipt struct {
	Reference                  ReceiptReference `json:"reference"`
	Environment                string           `json:"environment"`
	InvoiceIDFingerprintSHA256 string           `json:"invoice_id_fingerprint_sha256"`
	HTTPStatus                 int              `json:"http_status"`
	PermissionState            PermissionState  `json:"permission_state"`
	CheckedAt                  time.Time        `json:"checked_at"`
	ExpiresAt                  time.Time        `json:"expires_at"`
	ReadOnly                   bool             `json:"read_only"`
	ProviderWritesAttempted    bool             `json:"provider_writes_attempted"`
}

type paypalExactInvoiceReadIntent struct {
	Domain                     string           `json:"domain"`
	Version                    int              `json:"version"`
	ReceiptID                  string           `json:"receipt_id"`
	Environment                string           `json:"environment"`
	SellerAccountFingerprint   string           `json:"seller_account_fingerprint_sha256"`
	AppIDFingerprint           string           `json:"app_id_fingerprint_sha256"`
	CredentialFingerprint      string           `json:"credential_fingerprint_sha256"`
	InvoiceIDFingerprintSHA256 string           `json:"invoice_id_fingerprint_sha256"`
	DashboardReference         ReceiptReference `json:"dashboard_reference"`
	IdentityReference          ReceiptReference `json:"identity_reference"`
	ScopeReference             ReceiptReference `json:"scope_reference"`
}

type paypalExactInvoiceReadRecord struct {
	ReceiptID                  string           `json:"receipt_id"`
	Environment                string           `json:"environment"`
	SellerAccountFingerprint   string           `json:"seller_account_fingerprint_sha256"`
	AppIDFingerprint           string           `json:"app_id_fingerprint_sha256"`
	CredentialFingerprint      string           `json:"credential_fingerprint_sha256"`
	InvoiceIDFingerprintSHA256 string           `json:"invoice_id_fingerprint_sha256"`
	Method                     string           `json:"method"`
	Path                       string           `json:"path"`
	HTTPStatus                 int              `json:"http_status"`
	ReadOnly                   bool             `json:"read_only"`
	PermissionState            PermissionState  `json:"permission_state"`
	DashboardReference         ReceiptReference `json:"dashboard_reference"`
	IdentityReference          ReceiptReference `json:"identity_reference"`
	ScopeReference             ReceiptReference `json:"scope_reference"`
	OwnerActionSHA256          string           `json:"owner_action_sha256"`
	OwnerActionPayloadSHA256   string           `json:"owner_action_payload_sha256"`
	OwnerActionEvidenceSHA256  string           `json:"owner_action_evidence_sha256"`
	OwnerChallengeID           string           `json:"owner_challenge_id"`
	ActorCredentialSHA256      string           `json:"actor_credential_sha256"`
	OwnerVerifiedAt            string           `json:"owner_verified_at"`
	OwnerChallengeExpiresAt    string           `json:"owner_challenge_expires_at"`
	CheckedAt                  string           `json:"checked_at"`
	ExpiresAt                  string           `json:"expires_at"`
}

// PreparePayPalExactInvoiceReadAction binds a fresh WebAuthn action to one
// caller-selected provider invoice ID and the current seller, app, identity,
// scope, and owner-reviewed dashboard receipts. It makes no provider request.
func (linker *PayPalSandboxIdentityLinker) PreparePayPalExactInvoiceReadAction(
	ctx context.Context,
	invoiceID string,
	policy FreshnessPolicy,
) (authority.OwnerAction, error) {
	if !providerIDPattern.MatchString(invoiceID) {
		return authority.OwnerAction{}, ErrPayPalExactInvoiceReadAction
	}
	receiptID, err := newExecutionID("ppr")
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalExactInvoiceReadUnavailable
	}
	return linker.PreparePayPalExactInvoiceReadActionForReceipt(ctx, invoiceID, receiptID, policy)
}

// PreparePayPalExactInvoiceReadActionForReceipt rebuilds the exact action
// associated with an already issued one-use owner challenge. The receipt ID is
// public challenge metadata, not an authorization token; the owner ceremony
// still verifies the exact server-stored action and assertion.
func (linker *PayPalSandboxIdentityLinker) PreparePayPalExactInvoiceReadActionForReceipt(
	ctx context.Context,
	invoiceID string,
	receiptID string,
	policy FreshnessPolicy,
) (authority.OwnerAction, error) {
	if linker == nil || linker.Ledger == nil || ctx == nil || ctx.Err() != nil ||
		!providerIDPattern.MatchString(invoiceID) || !payPalFirstPartyInvoiceReadIDPattern.MatchString(receiptID) {
		return authority.OwnerAction{}, ErrPayPalExactInvoiceReadAction
	}
	binding, dashboard, err := linker.currentFirstPartyReadBinding(ctx, policy)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	intent := paypalExactInvoiceReadIntentFor(receiptID, invoiceID, binding.target, dashboard,
		binding.identity.Reference, binding.scope.Reference)
	return paypalExactInvoiceReadOwnerAction(intent)
}

// ReadExactPayPalSandboxInvoice performs one exact read-only GET only after a
// protected read capability, current exact owner action, and fresh WebAuthn
// proof are present. The response body is never persisted or logged; only a
// redacted ppr receipt is retained in append-only execution history.
func (linker *PayPalSandboxIdentityLinker) ReadExactPayPalSandboxInvoice(
	ctx context.Context,
	invoiceID string,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
	policy FreshnessPolicy,
) (PayPalExactInvoiceReadReceipt, error) {
	if linker == nil || linker.Ledger == nil || ctx == nil || ctx.Err() != nil || !providerIDPattern.MatchString(invoiceID) {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadUnavailable
	}
	client, _, err := linker.clientForOwner(ctx)
	if err != nil || client == nil {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadUnavailable
	}
	defer client.clearTransientState()
	if err := client.requireProtectedReadCapability(ctx, PayPalProtectedInvoiceRead, invoiceID); err != nil {
		return PayPalExactInvoiceReadReceipt{}, err
	}
	binding, dashboard, err := linker.currentFirstPartyReadBinding(ctx, policy)
	if err != nil {
		return PayPalExactInvoiceReadReceipt{}, err
	}
	receiptID, ok := parsePayPalExactInvoiceReadActionID(action.ActionID)
	if !ok {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadAction
	}
	intent := paypalExactInvoiceReadIntentFor(receiptID, invoiceID, binding.target, dashboard,
		binding.identity.Reference, binding.scope.Reference)
	expected, err := paypalExactInvoiceReadOwnerAction(intent)
	if err != nil || action != expected || !validFreshVerifiedOwnerAction(proof, expected, time.Now().UTC()) {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadProof
	}

	invoice, statusCode, providerErr := client.showInvoiceWithStatus(ctx, invoiceID)
	permissionState := PermissionGranted
	if providerErr != nil {
		var requestErr *paypalRequestError
		if !errors.As(providerErr, &requestErr) || (statusCode != 401 && statusCode != 403) {
			return PayPalExactInvoiceReadReceipt{}, ErrPayPalUnavailable
		}
		permissionState = PermissionDenied
	} else if invoice.ID != invoiceID {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalUnavailable
	}

	now := time.Now().UTC()
	invoiceHash := sha256.Sum256([]byte(invoiceID))
	record := paypalExactInvoiceReadRecord{
		ReceiptID: receiptID, Environment: SandboxEnvironment,
		SellerAccountFingerprint:   binding.target.AccountFingerprintSHA256,
		AppIDFingerprint:           binding.scope.AppIDFingerprintSHA256,
		CredentialFingerprint:      binding.target.CredentialFingerprintSHA256,
		InvoiceIDFingerprintSHA256: hex.EncodeToString(invoiceHash[:]),
		Method:                     "GET", Path: payPalExactInvoiceReadPath, HTTPStatus: statusCode,
		ReadOnly: true, PermissionState: permissionState,
		DashboardReference: dashboard.Reference, IdentityReference: binding.identity.Reference,
		ScopeReference:    binding.scope.Reference,
		OwnerActionSHA256: proof.ActionSHA256(), OwnerActionPayloadSHA256: expected.PayloadSHA256,
		OwnerActionEvidenceSHA256: expected.EvidenceSHA256, OwnerChallengeID: proof.ChallengeID(),
		ActorCredentialSHA256:   proof.CredentialSHA256(),
		OwnerVerifiedAt:         proof.VerifiedAt().UTC().Format(time.RFC3339Nano),
		OwnerChallengeExpiresAt: proof.ExpiresAt().UTC().Format(time.RFC3339Nano),
		CheckedAt:               now.Format(time.RFC3339Nano),
		ExpiresAt:               now.Add(policy.PermissionMaxAge).Format(time.RFC3339Nano),
	}
	return linker.recordPayPalExactInvoiceRead(ctx, binding, dashboard, record)
}

func (linker *PayPalSandboxIdentityLinker) currentFirstPartyReadBinding(
	ctx context.Context,
	policy FreshnessPolicy,
) (paypalMerchantAuthorityBinding, *paypalDashboardSellerAppReview, error) {
	binding, err := linker.currentPayPalMerchantAuthorityBinding(ctx, policy)
	if err != nil || !binding.identity.VerifiedAccount || binding.identity.AccountType != "BUSINESS" ||
		!binding.scope.InvoiceRead || !validFingerprint(binding.scope.AppIDFingerprintSHA256) {
		return paypalMerchantAuthorityBinding{}, nil, ErrPayPalDashboardReviewPrerequisite
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return paypalMerchantAuthorityBinding{}, nil, ErrPayPalExactInvoiceReadUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireAvailableLedger(ctx, linker.Ledger); err != nil {
		return paypalMerchantAuthorityBinding{}, nil, err
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return paypalMerchantAuthorityBinding{}, nil, ErrExecutionReceiptIntegrity
	}
	evidence, err := readCurrentPayPalPermissionEvidence(ctx, tx, binding.target)
	if err != nil || evidence.Identity == nil || evidence.Scopes == nil ||
		evidence.Identity.Reference != binding.identity.Reference || evidence.Scopes.Reference != binding.scope.Reference {
		return paypalMerchantAuthorityBinding{}, nil, ErrPayPalExactInvoiceReadAction
	}
	dashboard, err := readCurrentPayPalDashboardReview(ctx, tx, binding.target, *evidence.Identity, *evidence.Scopes)
	if err != nil || dashboard == nil || dashboard.SellerAccountType != "BUSINESS" || !dashboard.InvoicingEnabled ||
		dashboard.AppIDFingerprint != binding.scope.AppIDFingerprintSHA256 {
		return paypalMerchantAuthorityBinding{}, nil, ErrPayPalExactInvoiceReadAction
	}
	deadline, valid := freshnessDeadline(dashboard.ReviewedAt, &dashboard.ExpiresAt, policy.PermissionMaxAge)
	if !valid || !time.Now().UTC().Before(deadline) {
		return paypalMerchantAuthorityBinding{}, nil, ErrPayPalExactInvoiceReadAction
	}
	return binding, dashboard, nil
}

func (linker *PayPalSandboxIdentityLinker) recordPayPalExactInvoiceRead(
	ctx context.Context,
	binding paypalMerchantAuthorityBinding,
	dashboard *paypalDashboardSellerAppReview,
	record paypalExactInvoiceReadRecord,
) (PayPalExactInvoiceReadReceipt, error) {
	if linker == nil || linker.Ledger == nil || dashboard == nil || !validPayPalExactInvoiceReadRecord(record) {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadUnavailable
	}
	tx, err := linker.Ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return PayPalExactInvoiceReadReceipt{}, ErrExecutionReceiptIntegrity
	}
	currentDashboard, err := verifyCurrentPayPalFirstPartyReadBindingTx(ctx, tx, binding, dashboard, time.Now().UTC())
	if err != nil || currentDashboard == nil || currentDashboard.Reference != dashboard.Reference {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadAction
	}
	if err := ensurePayPalOwnerChallengeUnused(ctx, tx, record.OwnerChallengeID); err != nil {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadProof
	}
	evidenceSHA := payPalExactInvoiceReadRecordDigest(record)
	if evidenceSHA == "" {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadUnavailable
	}
	historySequence, err := appendLedgerHistory(ctx, tx, "paypal.first_party.invoice_read", record.ReceiptID, evidenceSHA, record.CheckedAt)
	if err != nil {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadUnavailable
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO paypal_first_party_invoice_read_receipts(
		receipt_id, environment, account_fingerprint_sha256, credential_fingerprint_sha256,
		app_id_fingerprint_sha256, invoice_id_fingerprint_sha256, method, path, http_status,
		read_only, permission_state, dashboard_review_id, dashboard_evidence_sha256, dashboard_history_sequence,
		identity_check_id, identity_evidence_sha256, identity_history_sequence, scope_check_id,
		scope_evidence_sha256, scope_history_sequence, owner_action_sha256, owner_action_payload_sha256,
		owner_action_evidence_sha256, owner_challenge_id, actor_credential_sha256, owner_verified_at,
		owner_challenge_expires_at, checked_at, expires_at, evidence_sha256, history_sequence
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		record.ReceiptID, record.Environment, record.SellerAccountFingerprint, record.CredentialFingerprint,
		record.AppIDFingerprint, record.InvoiceIDFingerprintSHA256, record.Method, record.Path, record.HTTPStatus,
		record.PermissionState, record.DashboardReference.ReceiptID, record.DashboardReference.EvidenceSHA256,
		record.DashboardReference.HistorySequence, record.IdentityReference.ReceiptID,
		record.IdentityReference.EvidenceSHA256, record.IdentityReference.HistorySequence,
		record.ScopeReference.ReceiptID, record.ScopeReference.EvidenceSHA256, record.ScopeReference.HistorySequence,
		record.OwnerActionSHA256, record.OwnerActionPayloadSHA256, record.OwnerActionEvidenceSHA256,
		record.OwnerChallengeID, record.ActorCredentialSHA256, record.OwnerVerifiedAt,
		record.OwnerChallengeExpiresAt, record.CheckedAt, record.ExpiresAt, evidenceSHA, historySequence)
	if err != nil {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadUnavailable
	}
	if err := tx.Commit(); err != nil {
		return PayPalExactInvoiceReadReceipt{}, ErrPayPalExactInvoiceReadUnavailable
	}
	ref, err := receiptHistoryReference(ctx, linker.Ledger.db, "paypal.first_party.invoice_read", record.ReceiptID,
		evidenceSHA, record.CheckedAt, "ppr")
	if err != nil {
		return PayPalExactInvoiceReadReceipt{}, ErrExecutionReceiptIntegrity
	}
	checkedAt, _ := time.Parse(time.RFC3339Nano, record.CheckedAt)
	expiresAt, _ := time.Parse(time.RFC3339Nano, record.ExpiresAt)
	return PayPalExactInvoiceReadReceipt{
		Reference: ref, Environment: record.Environment, InvoiceIDFingerprintSHA256: record.InvoiceIDFingerprintSHA256,
		HTTPStatus: record.HTTPStatus, PermissionState: record.PermissionState, CheckedAt: checkedAt,
		ExpiresAt: expiresAt, ReadOnly: true, ProviderWritesAttempted: false,
	}, nil
}

func (l *Ledger) readCurrentPayPalFirstPartyInvoiceReadReceipt(
	ctx context.Context,
	tx *sql.Tx,
	target Target,
	dashboard *paypalDashboardSellerAppReview,
	identity AccountIdentityEvidence,
	scopes InvoiceScopeEvidence,
) (*paypalFirstPartyInvoiceReadReceipt, error) {
	if dashboard == nil {
		return nil, nil
	}
	var record paypalExactInvoiceReadRecord
	var dashboardID, dashboardSHA string
	var dashboardSequence int64
	var identityID, identitySHA string
	var identitySequence int64
	var scopeID, scopeSHA string
	var scopeSequence int64
	var historySequence int64
	var evidenceSHA string
	var readOnly int
	err := tx.QueryRowContext(ctx, `SELECT receipt_id, environment, account_fingerprint_sha256,
		credential_fingerprint_sha256, app_id_fingerprint_sha256, invoice_id_fingerprint_sha256,
		method, path, http_status, read_only, permission_state, dashboard_review_id,
		dashboard_evidence_sha256, dashboard_history_sequence, identity_check_id,
		identity_evidence_sha256, identity_history_sequence, scope_check_id, scope_evidence_sha256,
		scope_history_sequence, owner_action_sha256, owner_action_payload_sha256, owner_action_evidence_sha256,
		owner_challenge_id, actor_credential_sha256, owner_verified_at, owner_challenge_expires_at,
		checked_at, expires_at, evidence_sha256, history_sequence
		FROM paypal_first_party_invoice_read_receipts WHERE environment=? AND account_fingerprint_sha256=?
		AND credential_fingerprint_sha256=? ORDER BY history_sequence DESC LIMIT 1`,
		target.Environment, target.AccountFingerprintSHA256, target.CredentialFingerprintSHA256).Scan(
		&record.ReceiptID, &record.Environment, &record.SellerAccountFingerprint, &record.CredentialFingerprint,
		&record.AppIDFingerprint, &record.InvoiceIDFingerprintSHA256, &record.Method, &record.Path,
		&record.HTTPStatus, &readOnly, &record.PermissionState, &dashboardID, &dashboardSHA, &dashboardSequence,
		&identityID, &identitySHA, &identitySequence, &scopeID, &scopeSHA, &scopeSequence,
		&record.OwnerActionSHA256, &record.OwnerActionPayloadSHA256, &record.OwnerActionEvidenceSHA256,
		&record.OwnerChallengeID, &record.ActorCredentialSHA256, &record.OwnerVerifiedAt,
		&record.OwnerChallengeExpiresAt, &record.CheckedAt, &record.ExpiresAt, &evidenceSHA, &historySequence)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	record.ReadOnly = readOnly == 1
	record.DashboardReference = dashboard.Reference
	record.IdentityReference = identity.Reference
	record.ScopeReference = scopes.Reference
	if err != nil || readOnly != 1 || dashboardID != dashboard.Reference.ReceiptID || dashboardSHA != dashboard.Reference.EvidenceSHA256 ||
		dashboardSequence != dashboard.Reference.HistorySequence || identityID != identity.Reference.ReceiptID ||
		identitySHA != identity.Reference.EvidenceSHA256 || identitySequence != identity.Reference.HistorySequence ||
		scopeID != scopes.Reference.ReceiptID || scopeSHA != scopes.Reference.EvidenceSHA256 ||
		scopeSequence != scopes.Reference.HistorySequence || !validPayPalExactInvoiceReadRecord(record) ||
		record.SellerAccountFingerprint != target.AccountFingerprintSHA256 ||
		record.CredentialFingerprint != target.CredentialFingerprintSHA256 || record.AppIDFingerprint != scopes.AppIDFingerprintSHA256 {
		return nil, ErrExecutionReceiptIntegrity
	}
	checkedAt, checkedErr := time.Parse(time.RFC3339Nano, record.CheckedAt)
	expiresAt, expiresErr := time.Parse(time.RFC3339Nano, record.ExpiresAt)
	verifiedAt, verifiedErr := time.Parse(time.RFC3339Nano, record.OwnerVerifiedAt)
	challengeExpiresAt, challengeErr := time.Parse(time.RFC3339Nano, record.OwnerChallengeExpiresAt)
	if checkedErr != nil || expiresErr != nil || verifiedErr != nil || challengeErr != nil ||
		!verifiedAt.Before(challengeExpiresAt) || challengeExpiresAt.Sub(verifiedAt) > payPalMerchantAuthorityMaxProof {
		return nil, ErrExecutionReceiptIntegrity
	}
	intent := paypalExactInvoiceReadIntent{
		Domain: "bhg.paypal.exact-invoice-read.owner-intent", Version: 1,
		ReceiptID: record.ReceiptID, Environment: record.Environment,
		SellerAccountFingerprint: record.SellerAccountFingerprint, AppIDFingerprint: record.AppIDFingerprint,
		CredentialFingerprint: record.CredentialFingerprint, InvoiceIDFingerprintSHA256: record.InvoiceIDFingerprintSHA256,
		DashboardReference: dashboard.Reference, IdentityReference: identity.Reference, ScopeReference: scopes.Reference,
	}
	action, actionErr := paypalExactInvoiceReadOwnerAction(intent)
	actionSHA, _ := action.DigestSHA256()
	computedEvidenceSHA := payPalExactInvoiceReadRecordDigest(record)
	reference, refErr := verifiedHistoryReference(ctx, tx, "paypal.first_party.invoice_read", record.ReceiptID,
		computedEvidenceSHA, record.CheckedAt, "ppr")
	if actionErr != nil || refErr != nil || reference.HistorySequence != historySequence ||
		evidenceSHA != computedEvidenceSHA ||
		actionSHA != record.OwnerActionSHA256 || action.PayloadSHA256 != record.OwnerActionPayloadSHA256 ||
		action.EvidenceSHA256 != record.OwnerActionEvidenceSHA256 {
		return nil, ErrExecutionReceiptIntegrity
	}
	return &paypalFirstPartyInvoiceReadReceipt{
		Reference: reference, DashboardReference: dashboard.Reference, IdentityReference: identity.Reference,
		ScopeReference: scopes.Reference, Environment: record.Environment,
		SellerAccountFingerprint: record.SellerAccountFingerprint, AppIDFingerprint: record.AppIDFingerprint,
		CredentialFingerprint: record.CredentialFingerprint, Method: record.Method, Path: record.Path,
		HTTPStatus: record.HTTPStatus, InvoiceIDFingerprintSHA256: record.InvoiceIDFingerprintSHA256,
		ReadOnly: true, State: record.PermissionState, CheckedAt: checkedAt, ExpiresAt: expiresAt,
		OwnerActionSHA256: record.OwnerActionSHA256, OwnerActionPayloadSHA256: record.OwnerActionPayloadSHA256,
		OwnerActionEvidenceSHA256: record.OwnerActionEvidenceSHA256, OwnerChallengeID: record.OwnerChallengeID,
		OwnerCredentialSHA256: record.ActorCredentialSHA256, OwnerVerifiedAt: verifiedAt,
		OwnerChallengeExpiresAt: challengeExpiresAt,
	}, nil
}

func paypalExactInvoiceReadIntentFor(receiptID, invoiceID string, target Target, dashboard *paypalDashboardSellerAppReview,
	identity, scopes ReceiptReference) paypalExactInvoiceReadIntent {
	invoiceHash := sha256.Sum256([]byte(invoiceID))
	return paypalExactInvoiceReadIntent{
		Domain: "bhg.paypal.exact-invoice-read.owner-intent", Version: 1,
		ReceiptID: receiptID, Environment: target.Environment,
		SellerAccountFingerprint: target.AccountFingerprintSHA256, AppIDFingerprint: dashboard.AppIDFingerprint,
		CredentialFingerprint:      target.CredentialFingerprintSHA256,
		InvoiceIDFingerprintSHA256: hex.EncodeToString(invoiceHash[:]),
		DashboardReference:         dashboard.Reference, IdentityReference: identity, ScopeReference: scopes,
	}
}

func paypalExactInvoiceReadOwnerAction(intent paypalExactInvoiceReadIntent) (authority.OwnerAction, error) {
	payloadSHA, err := digestJSON(intent)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	evidenceSHA, err := digestJSON(struct {
		Domain                      string
		Dashboard, Identity, Scopes ReceiptReference
	}{"bhg.paypal.exact-invoice-read.evidence.v1", intent.DashboardReference, intent.IdentityReference, intent.ScopeReference})
	if err != nil {
		return authority.OwnerAction{}, err
	}
	return authority.OwnerAction{
		ActionID:  "paypal-first-party-invoice-read:" + intent.ReceiptID,
		Operation: "paypal.invoice.read", AccountIdentity: payPalAccountReference(intent.SellerAccountFingerprint),
		PayloadSHA256: payloadSHA, EvidenceSHA256: evidenceSHA,
		PolicyID: payPalExactInvoiceReadPolicyID, PolicyVersion: 1,
	}, nil
}

func parsePayPalExactInvoiceReadActionID(value string) (string, bool) {
	const prefix = "paypal-first-party-invoice-read:"
	id := strings.TrimPrefix(value, prefix)
	return id, strings.HasPrefix(value, prefix) && payPalFirstPartyInvoiceReadIDPattern.MatchString(id)
}

// PayPalExactInvoiceReadReceiptID extracts the non-secret receipt ID carried by
// a previously returned exact invoice-read owner action. It validates the
// action namespace and generated receipt ID format before reuse.
func PayPalExactInvoiceReadReceiptID(actionID string) (string, bool) {
	return parsePayPalExactInvoiceReadActionID(actionID)
}

func payPalExactInvoiceReadRecordDigest(record paypalExactInvoiceReadRecord) string {
	projection := paypalFirstPartyInvoiceReadReceipt{
		Reference:          ReceiptReference{ReceiptID: record.ReceiptID},
		DashboardReference: record.DashboardReference, IdentityReference: record.IdentityReference,
		ScopeReference: record.ScopeReference, Environment: record.Environment,
		SellerAccountFingerprint: record.SellerAccountFingerprint, AppIDFingerprint: record.AppIDFingerprint,
		CredentialFingerprint: record.CredentialFingerprint, Method: record.Method, Path: record.Path,
		HTTPStatus: record.HTTPStatus, InvoiceIDFingerprintSHA256: record.InvoiceIDFingerprintSHA256,
		ReadOnly: record.ReadOnly, State: record.PermissionState,
	}
	projection.CheckedAt, _ = time.Parse(time.RFC3339Nano, record.CheckedAt)
	projection.ExpiresAt, _ = time.Parse(time.RFC3339Nano, record.ExpiresAt)
	projection.OwnerActionSHA256, projection.OwnerActionPayloadSHA256 = record.OwnerActionSHA256, record.OwnerActionPayloadSHA256
	projection.OwnerActionEvidenceSHA256, projection.OwnerChallengeID = record.OwnerActionEvidenceSHA256, record.OwnerChallengeID
	projection.OwnerCredentialSHA256 = record.ActorCredentialSHA256
	projection.OwnerVerifiedAt, _ = time.Parse(time.RFC3339Nano, record.OwnerVerifiedAt)
	projection.OwnerChallengeExpiresAt, _ = time.Parse(time.RFC3339Nano, record.OwnerChallengeExpiresAt)
	return paypalInvoiceReadReceiptDigest(projection)
}

func verifyCurrentPayPalFirstPartyReadBindingTx(
	ctx context.Context,
	tx *sql.Tx,
	binding paypalMerchantAuthorityBinding,
	expectedDashboard *paypalDashboardSellerAppReview,
	now time.Time,
) (*paypalDashboardSellerAppReview, error) {
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil || quarantined != 0 {
		return nil, ErrPayPalExactInvoiceReadUnavailable
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		return nil, ErrExecutionReceiptIntegrity
	}
	evidence, err := readCurrentPayPalPermissionEvidence(ctx, tx, binding.target)
	if err != nil || evidence.Identity == nil || evidence.Scopes == nil ||
		evidence.Identity.Reference != binding.identity.Reference || evidence.Scopes.Reference != binding.scope.Reference ||
		!evidence.Identity.VerifiedAccount || evidence.Identity.AccountType != "BUSINESS" || !evidence.Scopes.InvoiceRead ||
		evidence.Identity.AccountFingerprintSHA256 != binding.target.AccountFingerprintSHA256 ||
		evidence.Identity.CredentialFingerprintSHA256 != binding.target.CredentialFingerprintSHA256 ||
		evidence.Scopes.CredentialFingerprintSHA256 != binding.target.CredentialFingerprintSHA256 ||
		!validFingerprint(evidence.Scopes.AppIDFingerprintSHA256) {
		return nil, ErrPayPalExactInvoiceReadAction
	}
	dashboard, err := readCurrentPayPalDashboardReview(ctx, tx, binding.target, *evidence.Identity, *evidence.Scopes)
	if err != nil || dashboard == nil || dashboard.Reference != expectedDashboard.Reference ||
		dashboard.SellerAccountType != "BUSINESS" || !dashboard.InvoicingEnabled ||
		dashboard.AppIDFingerprint != evidence.Scopes.AppIDFingerprintSHA256 {
		return nil, ErrPayPalExactInvoiceReadAction
	}
	identityDeadline, identityValid := freshnessDeadline(evidence.Identity.CheckedAt, evidence.Identity.ExpiresAt, binding.policy.IdentityMaxAge)
	scopeDeadline, scopeValid := freshnessDeadline(evidence.Scopes.CheckedAt, evidence.Scopes.ExpiresAt, binding.policy.ScopeMaxAge)
	dashboardDeadline, dashboardValid := freshnessDeadline(dashboard.ReviewedAt, &dashboard.ExpiresAt, binding.policy.PermissionMaxAge)
	if !identityValid || !scopeValid || !dashboardValid || !now.Before(identityDeadline) ||
		!now.Before(scopeDeadline) || !now.Before(dashboardDeadline) {
		return nil, ErrPayPalExactInvoiceReadAction
	}
	return dashboard, nil
}

func validPayPalExactInvoiceReadRecord(record paypalExactInvoiceReadRecord) bool {
	return payPalFirstPartyInvoiceReadIDPattern.MatchString(record.ReceiptID) && record.Environment == SandboxEnvironment &&
		isSHA256(record.SellerAccountFingerprint) && isSHA256(record.AppIDFingerprint) && isSHA256(record.CredentialFingerprint) &&
		isSHA256(record.InvoiceIDFingerprintSHA256) && record.Method == "GET" && record.Path == payPalExactInvoiceReadPath &&
		(record.HTTPStatus == 200 && record.PermissionState == PermissionGranted ||
			(record.HTTPStatus == 401 || record.HTTPStatus == 403) && record.PermissionState == PermissionDenied) && record.ReadOnly &&
		validReference(record.DashboardReference, "pda") && validReference(record.IdentityReference, "pai") &&
		validReference(record.ScopeReference, "psc") && isSHA256(record.OwnerActionSHA256) &&
		isSHA256(record.OwnerActionPayloadSHA256) && isSHA256(record.OwnerActionEvidenceSHA256) &&
		payPalOwnerChallengeIDPattern.MatchString(record.OwnerChallengeID) && isSHA256(record.ActorCredentialSHA256) &&
		record.CheckedAt != "" && record.ExpiresAt != "" && record.OwnerVerifiedAt != "" && record.OwnerChallengeExpiresAt != ""
}
