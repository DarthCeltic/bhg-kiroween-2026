package execution

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const (
	payPalPermissionAssessmentGateNotQualified = "not_qualified"

	// PayPalPermissionSourceCurrentTarget identifies the service-resolved target source.
	PayPalPermissionSourceCurrentTarget = "current_target"
	// PayPalPermissionSourceCredentialProvider identifies the service-owned credential source.
	PayPalPermissionSourceCredentialProvider = "credential_provider"
	// PayPalPermissionSourceAccountIdentity identifies the retained account-identity receipt source.
	PayPalPermissionSourceAccountIdentity = "account_identity_receipt"
	// PayPalPermissionSourceAppScopes identifies the retained app-scope receipt source.
	PayPalPermissionSourceAppScopes = "app_scope_receipt"
	// PayPalPermissionSourceMerchantPermission identifies the account-permission receipt source.
	PayPalPermissionSourceMerchantPermission = "merchant_permission_receipt"
	// PayPalPermissionSourceExecutionLedger identifies the local execution-ledger source.
	PayPalPermissionSourceExecutionLedger = "execution_ledger"
	// PayPalPermissionSourceFreshnessPolicy identifies the trusted freshness-policy source.
	PayPalPermissionSourceFreshnessPolicy = "freshness_policy"

	// PayPalPermissionErrorNotConfigured indicates a required source is not configured.
	PayPalPermissionErrorNotConfigured = "not_configured"
	// PayPalPermissionErrorUnavailable indicates a required source could not be read.
	PayPalPermissionErrorUnavailable = "unavailable"
	// PayPalPermissionErrorQuarantined indicates the evidence ledger is quarantined.
	PayPalPermissionErrorQuarantined = "quarantined"
	// PayPalPermissionErrorIntegrityFailed indicates integrity verification failed.
	PayPalPermissionErrorIntegrityFailed = "integrity_failed"
	// PayPalPermissionErrorReceiptMissing indicates a required retained receipt is absent.
	PayPalPermissionErrorReceiptMissing = "receipt_missing"
	// PayPalPermissionErrorContractMissing indicates no supported receipt contract exists.
	PayPalPermissionErrorContractMissing = "contract_missing"
	// PayPalPermissionErrorProviderAuthorityUnverified indicates the retained
	// owner attestation is not independent provider-side merchant-role proof.
	PayPalPermissionErrorProviderAuthorityUnverified = "provider_authority_unverified"
	// PayPalPermissionErrorStale indicates a retained prerequisite exceeded its age limit.
	PayPalPermissionErrorStale = "stale"
	// PayPalPermissionErrorTargetMismatch indicates receipt and current target bindings differ.
	PayPalPermissionErrorTargetMismatch = "target_mismatch"
	// PayPalPermissionErrorPolicyUnavailable indicates trusted freshness limits are unavailable.
	PayPalPermissionErrorPolicyUnavailable = "policy_unavailable"
)

// PayPalPermissionAssessmentSourceError is a redacted source failure code.
// It deliberately omits raw errors, account identifiers, and credentials.
type PayPalPermissionAssessmentSourceError struct {
	Source string `json:"source"`
	Code   string `json:"code"`
}

// PayPalPermissionAssessmentSnapshot is an advisory read-only result. The
// assessment can never open a dispatch gate; gate status and provider writes
// remain closed until a separate trusted gate integrator is qualified.
type PayPalPermissionAssessmentSnapshot struct {
	Assessment            Assessment                              `json:"assessment"`
	FirstPartyReadBinding *PayPalFirstPartyCompositeAssessment    `json:"first_party_read_binding,omitempty"`
	GateStatus            string                                  `json:"gate_status"`
	EvidenceDependencies  []ReceiptReference                      `json:"evidence_dependencies"`
	SourceErrors          []PayPalPermissionAssessmentSourceError `json:"source_errors"`
	ProviderWritesEnabled bool                                    `json:"provider_writes_enabled"`
}

func newPayPalPermissionAssessmentSnapshot(
	assessment Assessment,
	sourceErrors []PayPalPermissionAssessmentSourceError,
) PayPalPermissionAssessmentSnapshot {
	assessment.ReadOnly = true
	assessment.ProviderWritesEnabled = false
	dependencies := make([]ReceiptReference, len(assessment.EvidenceReferences))
	copy(dependencies, assessment.EvidenceReferences)
	redactedErrors := make([]PayPalPermissionAssessmentSourceError, len(sourceErrors))
	copy(redactedErrors, sourceErrors)
	return PayPalPermissionAssessmentSnapshot{
		Assessment: assessment, GateStatus: payPalPermissionAssessmentGateNotQualified,
		EvidenceDependencies:  dependencies,
		SourceErrors:          redactedErrors,
		ProviderWritesEnabled: false,
	}
}

// AssessCurrentPayPalConnectedAccountPermission builds an advisory assessment
// from the latest locally retained Sandbox account-identity and app-scope
// receipts. It verifies the execution history and each receipt's exact history
// event in one read-only snapshot. A local owner-attested permission receipt
// is now retained, but it does not prove PayPal's external merchant-role
// configuration and cannot qualify the dispatch gate.
//
// The caller must resolve Target inside the execution plane from the current
// service-owned configuration. This method reads no credentials, calls no
// provider, and cannot qualify or mutate a DispatchGate.
func (l *Ledger) AssessCurrentPayPalConnectedAccountPermission(
	ctx context.Context,
	target Target,
	policy FreshnessPolicy,
	now time.Time,
) Assessment {
	return l.readCurrentPayPalConnectedAccountPermission(ctx, target, policy, now, false).Assessment
}

func (l *Ledger) readCurrentPayPalConnectedAccountPermissionForCredential(
	ctx context.Context,
	credentialFingerprint string,
	policy FreshnessPolicy,
	now time.Time,
) PayPalPermissionAssessmentSnapshot {
	return l.readCurrentPayPalConnectedAccountPermission(ctx, Target{
		Environment: SandboxEnvironment, CredentialFingerprintSHA256: credentialFingerprint,
	}, policy, now, true)
}

func (l *Ledger) readCurrentPayPalConnectedAccountPermission(
	ctx context.Context,
	target Target,
	policy FreshnessPolicy,
	now time.Time,
	resolveAccountFromLedger bool,
) PayPalPermissionAssessmentSnapshot {
	var firstPartyReadBinding *PayPalFirstPartyCompositeAssessment
	finish := func(assessment Assessment, sourceErrors ...PayPalPermissionAssessmentSourceError) PayPalPermissionAssessmentSnapshot {
		snapshot := newPayPalPermissionAssessmentSnapshot(assessment, sourceErrors)
		snapshot.FirstPartyReadBinding = firstPartyReadBinding
		return snapshot
	}
	if now.IsZero() || target.Environment != SandboxEnvironment ||
		(!resolveAccountFromLedger && !validFingerprint(target.AccountFingerprintSHA256)) || !validFingerprint(target.CredentialFingerprintSHA256) {
		assessment := AssessConnectedAccountInvoicePermission(target, EvidenceBundle{}, policy, now)
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCurrentTarget, Code: PayPalPermissionErrorUnavailable})
	}
	if policy.ID != FreshnessPolicyID || policy.IdentityMaxAge <= 0 || policy.ScopeMaxAge <= 0 || policy.PermissionMaxAge <= 0 {
		assessment := AssessConnectedAccountInvoicePermission(target, EvidenceBundle{}, policy, now)
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceFreshnessPolicy, Code: PayPalPermissionErrorPolicyUnavailable})
	}
	if l == nil || l.db == nil || l.lock == nil {
		assessment := unavailablePayPalPermissionAssessment(target, policy, now, "The local execution ledger is unavailable.",
			"Restore a trusted local ledger reader before assessing provider permissions.")
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorUnavailable})
	}
	if ctx == nil || ctx.Err() != nil {
		assessment := unavailablePayPalPermissionAssessment(target, policy, now, "The local evidence snapshot was canceled or unavailable.",
			"Retry only after trusted local evidence access is available.")
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorUnavailable})
	}
	tx, err := l.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		assessment := unavailablePayPalPermissionAssessment(target, policy, now, "A consistent read-only evidence snapshot could not be opened.",
			"Restore trusted local evidence access before assessing provider permissions.")
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorUnavailable})
	}
	defer func() { _ = tx.Rollback() }()
	var quarantined int
	if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		assessment := unavailablePayPalPermissionAssessment(target, policy, now, "The execution-ledger state could not be checked.",
			"Restore trusted read access to the local execution ledger.")
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorUnavailable})
	}
	if quarantined != 0 {
		assessment := unavailablePayPalPermissionAssessment(target, policy, now, "The execution ledger is quarantined.",
			"Resolve the ledger quarantine through its qualified owner workflow before evaluating provider-permission evidence.")
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorQuarantined})
	}
	if _, err := verifyExecutionHistoryHashChain(ctx, tx); err != nil {
		assessment := unavailablePayPalPermissionAssessment(target, policy, now, "The local evidence history failed integrity verification.",
			"Repair or recover the execution-ledger history before assessing provider permissions.")
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorIntegrityFailed})
	}
	if err := verifyPayPalMerchantAuthorityHistory(ctx, tx); err != nil {
		assessment := unavailablePayPalPermissionAssessment(target, policy, now, "The retained merchant-authority evidence failed integrity verification.",
			"Restore the exact append-only owner-action, receipt, revocation, and history links before reassessing.")
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceMerchantPermission, Code: PayPalPermissionErrorIntegrityFailed})
	}

	evidence, err := readCurrentPayPalPermissionEvidence(ctx, tx, target)
	if err != nil {
		assessment := unavailablePayPalPermissionAssessmentWithEvidence(target, evidence, policy, now,
			"A retained account or app-scope receipt could not be verified.",
			"Reconcile its exact receipt row with the verified append-only history before reassessing.")
		code := PayPalPermissionErrorIntegrityFailed
		if !errors.Is(err, ErrExecutionReceiptIntegrity) {
			code = PayPalPermissionErrorUnavailable
		}
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: code})
	}
	if resolveAccountFromLedger && evidence.Identity != nil {
		target.AccountFingerprintSHA256 = evidence.Identity.AccountFingerprintSHA256
	}
	var dashboardReview *paypalDashboardSellerAppReview
	var invoiceReadReceipt *paypalFirstPartyInvoiceReadReceipt
	if evidence.Identity != nil && evidence.Scopes != nil {
		dashboardReview, err = readCurrentPayPalDashboardReview(ctx, tx, target, *evidence.Identity, *evidence.Scopes)
		if err != nil {
			assessment := unavailablePayPalPermissionAssessmentWithEvidence(target, evidence, policy, now,
				"The retained owner-reviewed dashboard app/seller evidence could not be integrity-checked.",
				"Reconcile the immutable dashboard review row against its exact current identity, scope, owner action, and history links.")
			return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorIntegrityFailed})
		}
		invoiceReadReceipt, err = l.readCurrentPayPalFirstPartyInvoiceReadReceipt(
			ctx, tx, target, dashboardReview, *evidence.Identity, *evidence.Scopes)
		if err != nil {
			assessment := unavailablePayPalPermissionAssessmentWithEvidence(target, evidence, policy, now,
				"The retained exact selected-invoice read receipt could not be integrity-checked.",
				"Reconcile its exact owner proof, seller/app references, row digest, and history event before reassessing.")
			return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorIntegrityFailed})
		}
	}
	firstPartyReadBinding = assessCurrentPayPalFirstPartyReadBinding(target, evidence, dashboardReview, invoiceReadReceipt, policy, now)
	if evidence.Identity == nil {
		// A current target cannot be qualified without a linked identity. This
		// also keeps a caller-supplied account fingerprint from becoming the
		// authority for the current service account.
		blockers := []string{"The current linked Sandbox account-identity receipt is missing.", "A current owner-attested invoice-draft permission receipt is missing; app OAuth scopes and account identity do not establish local owner authorization."}
		assessment := payPalPermissionAssessmentForOutcome(target, evidence, policy, now, EvidenceMissing,
			"Required retained provider-permission evidence is incomplete.", blockers, nil)
		sourceErrors := []PayPalPermissionAssessmentSourceError{
			{Source: PayPalPermissionSourceAccountIdentity, Code: PayPalPermissionErrorReceiptMissing},
			{Source: PayPalPermissionSourceMerchantPermission, Code: PayPalPermissionErrorReceiptMissing},
		}
		if evidence.Scopes == nil {
			sourceErrors = append(sourceErrors, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceAppScopes, Code: PayPalPermissionErrorReceiptMissing})
		}
		return finish(assessment, sourceErrors...)
	}
	if evidence.Identity.AccountFingerprintSHA256 != target.AccountFingerprintSHA256 {
		assessment := payPalPermissionAssessmentForOutcome(target, evidence, policy, now, EvidenceWrongAccount,
			"The latest verified identity receipt is bound to a different Sandbox merchant than the resolved target.",
			[]string{"Re-resolve the current linked merchant and assess only receipts bound to that account."}, nil)
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCurrentTarget, Code: PayPalPermissionErrorTargetMismatch})
	}
	if evidence.Identity.VerifiedAccount == false {
		assessment := payPalPermissionAssessmentForOutcome(target, evidence, policy, now, EvidenceWrongAccount,
			"The latest verified identity receipt does not verify the selected Sandbox merchant.",
			[]string{"Complete a new consented identity check for the intended Sandbox merchant."}, nil)
		return finish(assessment, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceAccountIdentity, Code: PayPalPermissionErrorTargetMismatch})
	}
	if evidence.Permission == nil && evidence.Identity != nil && evidence.Scopes != nil {
		if assessment, staleSources := stalePayPalPermissionPrerequisites(target, evidence, policy, now); assessment != nil {
			return finish(*assessment, staleSources...)
		}
	}
	assessment := AssessConnectedAccountInvoicePermission(target, evidence, policy, now)
	sourceErrors := make([]PayPalPermissionAssessmentSourceError, 0, 3)
	if evidence.Scopes == nil {
		sourceErrors = append(sourceErrors, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceAppScopes, Code: PayPalPermissionErrorReceiptMissing})
	}
	if evidence.Permission == nil {
		sourceErrors = append(sourceErrors, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceMerchantPermission, Code: PayPalPermissionErrorReceiptMissing})
	} else {
		if assessment.Outcome == EvidenceSufficient {
			// The retained permission receipt is an exact owner attestation. It
			// records local intent but is not provider-origin evidence of the
			// merchant's role. No trusted PayPal-origin receipt producer is
			// connected, so the role evaluator receives nil and cannot promote
			// the provider-permission gate. Keep the owner receipt visible only
			// as a dependency.
			role := assessFirstPartyMerchantRoleReceipt(target, evidence, policy, nil, now)
			assessment = payPalPermissionAssessmentForOutcome(target, evidence, policy, now, role.outcome,
				"Current Sandbox account-level invoice permission is unproven: the retained permission receipt is a local owner attestation, not PayPal merchant-role evidence.",
				[]string{
					role.blocker,
					"The local owner action and app OAuth scopes cannot satisfy account-level merchant authority; obtain fresh provider-origin evidence bound to this Sandbox account and operation.",
				}, assessment.FreshUntil)
		}
		sourceErrors = append(sourceErrors, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceMerchantPermission, Code: PayPalPermissionErrorProviderAuthorityUnverified})
	}
	return finish(assessment, sourceErrors...)
}

// assessCurrentPayPalFirstPartyReadBinding projects the verified identity,
// app-scope, dashboard review, and history-verified exact-invoice GET receipt
// into the advisory composite evaluator. The dashboard review is a local
// owner-reviewed observation, not a PayPal-origin role assertion. This generic
// projection never qualifies a dispatch gate. The separate operation-bound
// verifier may use the composite only for provider_permission on one exact
// draft; the other five gates and final network-boundary recheck remain
// independent.
func assessCurrentPayPalFirstPartyReadBinding(
	target Target,
	evidence EvidenceBundle,
	dashboard *paypalDashboardSellerAppReview,
	permission *paypalFirstPartyInvoiceReadReceipt,
	policy FreshnessPolicy,
	now time.Time,
) *PayPalFirstPartyCompositeAssessment {
	if evidence.Identity == nil || evidence.Scopes == nil {
		return nil
	}
	identity := &paypalLIPPIdentityBinding{
		Evidence: *evidence.Identity, AccountType: evidence.Identity.AccountType,
		PayerIDFingerprintSHA256: evidence.Identity.AccountFingerprintSHA256,
	}
	identity.BindingEvidenceSHA256 = paypalCompositeIdentityDigest(*identity)
	current := paypalFirstPartyCompositeCurrentReferences{
		Identity: evidence.Identity.Reference,
		Scopes:   evidence.Scopes.Reference,
	}
	if dashboard != nil {
		current.Dashboard = dashboard.Reference
	}
	if permission != nil {
		current.Permission = permission.Reference
	}
	assessment := assessPayPalFirstPartyCompositeBinding(
		target, dashboard, identity, evidence.Scopes, permission, current, policy, now,
	)
	return &assessment
}

// AssessCurrentPayPalConnectedAccountPermission resolves the credential
// fingerprint through the service-owned protected credential provider, then
// resolves the current linked account from verified ledger receipts. It does
// not use environment credentials, accept a target from a caller, or contact
// PayPal. Its result remains advisory and never qualifies a dispatch gate.
func (linker *PayPalSandboxIdentityLinker) AssessCurrentPayPalConnectedAccountPermission(
	ctx context.Context,
	policy FreshnessPolicy,
	now time.Time,
) PayPalPermissionAssessmentSnapshot {
	target := Target{Environment: SandboxEnvironment}
	if now.IsZero() {
		return unavailablePayPalPermissionSnapshot(target, policy, now,
			PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCurrentTarget, Code: PayPalPermissionErrorUnavailable},
			"The trusted assessment time is unavailable.", "Use a trusted current execution-plane clock before evaluating provider permission.")
	}
	if linker == nil || linker.Ledger == nil {
		return unavailablePayPalPermissionSnapshot(target, policy, now,
			PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorUnavailable},
			"The local execution ledger is unavailable.", "Restore a trusted local ledger reader before assessing provider permissions.")
	}
	if ctx == nil || ctx.Err() != nil {
		return unavailablePayPalPermissionSnapshot(target, policy, now,
			PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCredentialProvider, Code: PayPalPermissionErrorUnavailable},
			"The service-owned credential lookup was canceled or unavailable.", "Retry only after the service-owned credential provider is available.")
	}
	if nilPayPalCredentialProvider(linker.credentialProvider) || linker.redirectURI == "" {
		return unavailablePayPalPermissionSnapshot(target, policy, now,
			PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCredentialProvider, Code: PayPalPermissionErrorNotConfigured},
			"A service-owned protected credential provider and fixed callback are required for the current Sandbox app.",
			"Configure the qualified service-owned credential provider and callback; the unpackaged environment fallback is not used by this evaluator.")
	}
	// Call the injected-provider constructor directly. clientForOwner has a
	// package-local test hook and an environment fallback for legacy callers;
	// neither belongs on this readiness path.
	client, _, err := newPayPalSandboxFromCredentialProviderAt(ctx, linker.ownerID, linker.credentialProvider, linker.redirectURI)
	if err != nil || client == nil {
		code := PayPalPermissionErrorUnavailable
		if errors.Is(err, ErrPayPalNotConfigured) || errors.Is(err, ErrPayPalCredentialUnavailable) || errors.Is(err, ErrPayPalIdentityNotConfigured) {
			code = PayPalPermissionErrorNotConfigured
		}
		return unavailablePayPalPermissionSnapshot(target, policy, now,
			PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCredentialProvider, Code: code},
			"The current service-owned Sandbox credential could not be resolved.",
			"Restore trusted service-owned credential access before assessing provider permissions.")
	}
	defer client.clearTransientState()
	target.CredentialFingerprintSHA256 = client.credentialFingerprintValue()
	if !validFingerprint(target.CredentialFingerprintSHA256) {
		return unavailablePayPalPermissionSnapshot(target, policy, now,
			PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCurrentTarget, Code: PayPalPermissionErrorUnavailable},
			"The current Sandbox app credential identity is invalid.", "Resolve the service-owned current Sandbox app identity before assessing permissions.")
	}
	return linker.Ledger.readCurrentPayPalConnectedAccountPermissionForCredential(
		ctx, target.CredentialFingerprintSHA256, policy, now,
	)
}

func stalePayPalPermissionPrerequisites(
	target Target,
	evidence EvidenceBundle,
	policy FreshnessPolicy,
	now time.Time,
) (*Assessment, []PayPalPermissionAssessmentSourceError) {
	var freshUntil *time.Time
	blockers := []string{"A current owner-attested invoice-draft permission receipt is missing; app OAuth scopes and account identity do not establish local owner authorization."}
	sourceErrors := make([]PayPalPermissionAssessmentSourceError, 0, 2)
	stale := false
	for _, prerequisite := range []struct {
		name    string
		source  string
		checked time.Time
		maxAge  time.Duration
	}{
		{name: "account-identity", source: PayPalPermissionSourceAccountIdentity, checked: evidence.Identity.CheckedAt, maxAge: policy.IdentityMaxAge},
		{name: "app-scope", source: PayPalPermissionSourceAppScopes, checked: evidence.Scopes.CheckedAt, maxAge: policy.ScopeMaxAge},
	} {
		if prerequisite.checked.IsZero() || prerequisite.checked.After(now) {
			assessment := payPalPermissionAssessmentForOutcome(target, evidence, policy, now, EvidenceContradictory,
				"A retained identity or app-scope receipt has missing or future-dated time metadata.",
				[]string{"Re-read the exact current receipt from the integrity-verified execution ledger."}, nil)
			return &assessment, []PayPalPermissionAssessmentSourceError{{Source: prerequisite.source, Code: PayPalPermissionErrorIntegrityFailed}}
		}
		deadline, valid := freshnessDeadline(prerequisite.checked, nil, prerequisite.maxAge)
		if !valid {
			assessment := payPalPermissionAssessmentForOutcome(target, evidence, policy, now, EvidenceContradictory,
				"The trusted freshness policy could not produce a valid receipt deadline.",
				[]string{"Restore the versioned provider-permission freshness policy before reassessing."}, nil)
			return &assessment, []PayPalPermissionAssessmentSourceError{{Source: PayPalPermissionSourceFreshnessPolicy, Code: PayPalPermissionErrorPolicyUnavailable}}
		}
		if freshUntil == nil || deadline.Before(*freshUntil) {
			freshUntil = cloneTime(&deadline)
		}
		if !now.Before(deadline) {
			stale = true
			blockers = append(blockers, "The retained "+prerequisite.name+" receipt exceeds its configured freshness window.")
			sourceErrors = append(sourceErrors, PayPalPermissionAssessmentSourceError{Source: prerequisite.source, Code: PayPalPermissionErrorStale})
		}
	}
	if !stale {
		return nil, nil
	}
	assessment := payPalPermissionAssessmentForOutcome(target, evidence, policy, now, EvidenceStale,
		"Current provider-permission prerequisites are stale and account-level permission evidence is missing.", blockers, freshUntil)
	sourceErrors = append(sourceErrors, PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceMerchantPermission, Code: PayPalPermissionErrorReceiptMissing})
	return &assessment, sourceErrors
}

func payPalPermissionAssessmentForOutcome(
	target Target,
	evidence EvidenceBundle,
	policy FreshnessPolicy,
	now time.Time,
	outcome Outcome,
	reason string,
	blockers []string,
	freshUntil *time.Time,
) Assessment {
	assessment := Assessment{
		GateCode: ProviderPermissionGateCode, EvidenceType: ConnectedAccountPermissionEvidenceType,
		EvaluatorID: EvaluatorID, Outcome: outcome, Reason: reason,
		Blockers: append([]string(nil), blockers...), CheckedAt: now.UTC(), FreshUntil: cloneTime(freshUntil),
		EvidenceReferences: collectEvidenceReferences(evidence), ReadOnly: true, ProviderWritesEnabled: false,
	}
	assessment.EvidenceSHA256 = assessmentDigest(target, evidence, policy, assessment)
	return assessment
}

func unavailablePayPalPermissionAssessmentWithEvidence(
	target Target,
	evidence EvidenceBundle,
	policy FreshnessPolicy,
	now time.Time,
	reason string,
	blocker string,
) Assessment {
	assessment := unavailablePayPalPermissionAssessment(target, policy, now, reason, blocker)
	assessment.EvidenceReferences = collectEvidenceReferences(evidence)
	assessment.EvidenceSHA256 = assessmentDigest(target, evidence, policy, assessment)
	return assessment
}

func unavailablePayPalPermissionSnapshot(
	target Target,
	policy FreshnessPolicy,
	now time.Time,
	sourceError PayPalPermissionAssessmentSourceError,
	reason string,
	blocker string,
) PayPalPermissionAssessmentSnapshot {
	assessment := unavailablePayPalPermissionAssessment(target, policy, now, reason, blocker)
	return newPayPalPermissionAssessmentSnapshot(assessment, []PayPalPermissionAssessmentSourceError{sourceError})
}

func unavailablePayPalPermissionAssessment(
	target Target,
	policy FreshnessPolicy,
	now time.Time,
	reason string,
	blocker string,
) Assessment {
	assessment := Assessment{
		GateCode:              ProviderPermissionGateCode,
		EvidenceType:          ConnectedAccountPermissionEvidenceType,
		EvaluatorID:           EvaluatorID,
		Outcome:               EvidenceUnavailable,
		Reason:                reason,
		Blockers:              []string{blocker},
		CheckedAt:             now.UTC(),
		EvidenceReferences:    []ReceiptReference{},
		ReadOnly:              true,
		ProviderWritesEnabled: false,
	}
	assessment.EvidenceSHA256 = assessmentDigest(target, EvidenceBundle{}, policy, assessment)
	return assessment
}

func readCurrentPayPalPermissionEvidence(ctx context.Context, tx *sql.Tx, target Target) (EvidenceBundle, error) {
	var bundle EvidenceBundle
	identity, err := readCurrentPayPalIdentityEvidence(ctx, tx, target.CredentialFingerprintSHA256)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return bundle, err
	}
	if identity != nil {
		bundle.Identity = identity
	}
	scopes, err := readCurrentPayPalScopeEvidence(ctx, tx, target.CredentialFingerprintSHA256)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return bundle, err
	}
	if scopes != nil {
		bundle.Scopes = scopes
	}
	permission, err := readLatestPayPalMerchantAuthorityEvidence(ctx, tx, target)
	if err != nil {
		return bundle, err
	}
	if permission != nil {
		bundle.Permission = permission
	}
	return bundle, nil
}

func readCurrentPayPalIdentityEvidence(
	ctx context.Context,
	tx *sql.Tx,
	credentialFingerprint string,
) (*AccountIdentityEvidence, error) {
	var status PayPalSandboxAccountIdentityStatus
	var verified int
	var checkedAt string
	err := tx.QueryRowContext(ctx, `SELECT check_id, account_fingerprint_sha256, account_type,
		verified_account, evidence_sha256, checked_at
		FROM paypal_account_identity_checks
		WHERE environment='sandbox' AND credential_fingerprint_sha256=?
		ORDER BY checked_at DESC, check_id DESC LIMIT 1`, credentialFingerprint).Scan(
		&status.CheckID, &status.accountFingerprintSHA256, &status.AccountType, &verified, &status.EvidenceSHA256, &checkedAt)
	if err != nil {
		return nil, err
	}
	status.CheckedAt, err = time.Parse(time.RFC3339Nano, checkedAt)
	status.VerifiedAccount = verified == 1
	status.AccountReference = payPalAccountReference(status.accountFingerprintSHA256)
	if err != nil || (verified != 0 && verified != 1) || !payPalIdentityCheckIDPattern.MatchString(status.CheckID) ||
		!validFingerprint(status.accountFingerprintSHA256) || !validPayPalAccountType(status.AccountType) || status.CheckedAt.IsZero() ||
		status.EvidenceSHA256 != payPalIdentityEvidenceDigest(status, credentialFingerprint) {
		return nil, ErrExecutionReceiptIntegrity
	}
	reference, err := verifiedHistoryReference(ctx, tx, "paypal.account_identity_checked", status.CheckID,
		status.EvidenceSHA256, status.CheckedAt.UTC().Format("2006-01-02T15:04:05.000000000Z"), "pai")
	if err != nil {
		return nil, err
	}
	return &AccountIdentityEvidence{
		Reference: reference, Environment: SandboxEnvironment,
		AccountType:              status.AccountType,
		AccountFingerprintSHA256: status.accountFingerprintSHA256, CredentialFingerprintSHA256: credentialFingerprint,
		VerifiedAccount: status.VerifiedAccount, CheckedAt: status.CheckedAt.UTC(),
	}, nil
}

func readCurrentPayPalScopeEvidence(
	ctx context.Context,
	tx *sql.Tx,
	credentialFingerprint string,
) (*InvoiceScopeEvidence, error) {
	var status PayPalSandboxScopeStatus
	var invoiceRead, invoiceManage int
	var checkedAt string
	err := tx.QueryRowContext(ctx, `SELECT check_id, invoice_read, invoice_manage,
		app_id_fingerprint_sha256, evidence_sha256, checked_at
		FROM paypal_scope_checks
		WHERE environment='sandbox' AND credential_fingerprint_sha256=?
		ORDER BY checked_at DESC, check_id DESC LIMIT 1`, credentialFingerprint).Scan(
		&status.CheckID, &invoiceRead, &invoiceManage, &status.AppIDFingerprintSHA256, &status.EvidenceSHA256, &checkedAt)
	if err != nil {
		return nil, err
	}
	status.CheckedAt, err = time.Parse(time.RFC3339Nano, checkedAt)
	status.InvoiceRead = invoiceRead == 1
	status.InvoiceManage = invoiceManage == 1
	status.credentialFingerprintSHA256 = credentialFingerprint
	if err != nil || (invoiceRead != 0 && invoiceRead != 1) || (invoiceManage != 0 && invoiceManage != 1) ||
		(status.AppIDFingerprintSHA256 != "" && !isSHA256(status.AppIDFingerprintSHA256)) ||
		!payPalScopeCheckIDPattern.MatchString(status.CheckID) || status.CheckedAt.IsZero() ||
		status.EvidenceSHA256 != payPalScopeEvidenceDigest(status, credentialFingerprint) {
		return nil, ErrExecutionReceiptIntegrity
	}
	reference, err := verifiedHistoryReference(ctx, tx, "paypal.scope_check_recorded", status.CheckID,
		status.EvidenceSHA256, status.CheckedAt.UTC().Format(time.RFC3339Nano), "psc")
	if err != nil {
		return nil, err
	}
	return &InvoiceScopeEvidence{
		Reference: reference, Environment: SandboxEnvironment, CredentialFingerprintSHA256: credentialFingerprint,
		InvoiceRead: status.InvoiceRead, InvoiceManage: status.InvoiceManage,
		AppIDFingerprintSHA256: status.AppIDFingerprintSHA256, CheckedAt: status.CheckedAt.UTC(),
	}, nil
}

func verifiedHistoryReference(
	ctx context.Context,
	tx *sql.Tx,
	eventKind string,
	receiptID string,
	evidenceSHA256 string,
	checkedAt string,
	expectedPrefix string,
) (ReceiptReference, error) {
	rows, err := tx.QueryContext(ctx, `SELECT sequence, hash, occurred_at FROM history_events
		WHERE event_kind=? AND entity_id=? AND detail_sha256=?`, eventKind, receiptID, evidenceSHA256)
	if err != nil {
		return ReceiptReference{}, ErrLedgerUnavailable
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return ReceiptReference{}, ErrExecutionReceiptIntegrity
	}
	var reference ReceiptReference
	var occurredAt string
	reference.ReceiptID = receiptID
	reference.EvidenceSHA256 = evidenceSHA256
	if err := rows.Scan(&reference.HistorySequence, &reference.HistoryEventSHA256, &occurredAt); err != nil {
		return ReceiptReference{}, ErrLedgerUnavailable
	}
	if rows.Next() || rows.Err() != nil || reference.HistorySequence <= 0 ||
		!validFingerprint(reference.HistoryEventSHA256) || occurredAt != checkedAt ||
		!validReference(reference, expectedPrefix) {
		return ReceiptReference{}, ErrExecutionReceiptIntegrity
	}
	return reference, nil
}
