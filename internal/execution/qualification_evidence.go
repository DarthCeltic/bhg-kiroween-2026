// Provider-permission assessment is advisory and read-only. It does not read
// credentials, call providers, or mutate execution gates. Callers must build
// inputs from current, append-only ledger receipts whose history is verified.
package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

const (
	// ProviderPermissionGateCode names the exact gate this assessment concerns.
	ProviderPermissionGateCode = "provider_permission"
	// ConnectedAccountPermissionEvidenceType is the persisted evidence type
	// expected by the provider-permission gate.
	ConnectedAccountPermissionEvidenceType = "paypal_connected_account_permission"
	// EvaluatorID versions the advisory connected-account permission policy.
	EvaluatorID = "paypal_account_permission_v1"
	// FreshnessPolicyID versions the explicit evidence-age limits supplied by
	// the trusted execution-plane caller.
	FreshnessPolicyID = "paypal_account_permission_freshness_v1"
	// SandboxEnvironment is the only environment evaluated by this P0 slice.
	SandboxEnvironment = "sandbox"
	// PermissionInvoiceDraftCreate is the BHG operation permission represented
	// by merchant account-level evidence.
	PermissionInvoiceDraftCreate = "invoice.draft.create"
)

var (
	receiptIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]{1,7}_[a-f0-9]{32}$`)
	sha256Pattern    = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Outcome describes evidence sufficiency only. EvidenceSufficient is not a
// DispatchGate qualification result and cannot be submitted to the execution
// gate applier.
type Outcome string

const (
	EvidenceSufficient        Outcome = "evidence_sufficient"
	EvidenceMissing           Outcome = "missing"
	EvidenceStale             Outcome = "stale"
	EvidenceContradictory     Outcome = "contradictory"
	EvidenceWrongAccount      Outcome = "wrong_account"
	EvidenceWrongCredential   Outcome = "wrong_credential"
	EvidenceInsufficientScope Outcome = "insufficient_scope"
	EvidencePermissionDenied  Outcome = "permission_denied"
	EvidenceRevoked           Outcome = "revoked"
	EvidenceUnavailable       Outcome = "unavailable"
)

// ReceiptReference identifies one exact immutable receipt and the verified
// hash-chain event that retained it. A trusted ledger adapter must verify that
// HistoryEventSHA256 belongs to HistorySequence and that the event binds
// ReceiptID to EvidenceSHA256 before it constructs the assessment input.
type ReceiptReference struct {
	ReceiptID          string `json:"receipt_id"`
	EvidenceSHA256     string `json:"evidence_sha256"`
	HistorySequence    int64  `json:"history_sequence"`
	HistoryEventSHA256 string `json:"history_event_sha256"`
}

// Target is resolved inside the execution plane from the current linked
// Sandbox identity and service-owned credential configuration. It must never
// be accepted from an HTTP request or imported fixture.
type Target struct {
	Environment                 string `json:"environment"`
	AccountFingerprintSHA256    string `json:"account_fingerprint_sha256"`
	CredentialFingerprintSHA256 string `json:"credential_fingerprint_sha256"`
}

// AccountIdentityEvidence is a redacted projection of a verified local
// account-identity receipt. The receipt reference carries provenance; no raw
// merchant identifier or credential is part of this contract.
type AccountIdentityEvidence struct {
	Reference                   ReceiptReference `json:"reference"`
	Environment                 string           `json:"environment"`
	AccountType                 string           `json:"account_type"`
	AccountFingerprintSHA256    string           `json:"account_fingerprint_sha256"`
	CredentialFingerprintSHA256 string           `json:"credential_fingerprint_sha256"`
	VerifiedAccount             bool             `json:"verified_account"`
	CheckedAt                   time.Time        `json:"checked_at"`
	ExpiresAt                   *time.Time       `json:"expires_at,omitempty"`
}

// InvoiceScopeEvidence is a redacted projection of an app-scope receipt. It
// proves app OAuth scopes only; it does not prove connected-merchant role or
// authority. The merchant-permission receipt must bind this exact reference.
type InvoiceScopeEvidence struct {
	Reference                   ReceiptReference `json:"reference"`
	Environment                 string           `json:"environment"`
	CredentialFingerprintSHA256 string           `json:"credential_fingerprint_sha256"`
	InvoiceRead                 bool             `json:"invoice_read"`
	InvoiceManage               bool             `json:"invoice_manage"`
	AppIDFingerprintSHA256      string           `json:"app_id_fingerprint_sha256,omitempty"`
	CheckedAt                   time.Time        `json:"checked_at"`
	ExpiresAt                   *time.Time       `json:"expires_at,omitempty"`
}

// PermissionState is the current account-level permission assertion retained
// by a trusted local evidence source.
type PermissionState string

const (
	PermissionGranted PermissionState = "granted"
	PermissionDenied  PermissionState = "denied"
	PermissionRevoked PermissionState = "revoked"
)

// RevocationEvidence records the exact append-only event that revoked a
// merchant permission assertion.
type RevocationEvidence struct {
	Reference           ReceiptReference `json:"reference"`
	PermissionReference ReceiptReference `json:"permission_reference"`
	RevokedAt           time.Time        `json:"revoked_at"`
}

// MerchantPermissionEvidence represents account-level permission evidence.
// A source adapter must not construct it from the app-scope receipt alone.
type MerchantPermissionEvidence struct {
	Reference                   ReceiptReference    `json:"reference"`
	Environment                 string              `json:"environment"`
	AccountFingerprintSHA256    string              `json:"account_fingerprint_sha256"`
	CredentialFingerprintSHA256 string              `json:"credential_fingerprint_sha256"`
	Permission                  string              `json:"permission"`
	State                       PermissionState     `json:"state"`
	AuthoritySource             string              `json:"authority_source"`
	ActionSHA256                string              `json:"action_sha256"`
	ChallengeID                 string              `json:"challenge_id"`
	ActorCredentialSHA256       string              `json:"actor_credential_sha256"`
	OwnerChallengeExpiresAt     *time.Time          `json:"owner_challenge_expires_at,omitempty"`
	IdentityReference           ReceiptReference    `json:"identity_reference"`
	ScopeReference              ReceiptReference    `json:"scope_reference"`
	CheckedAt                   time.Time           `json:"checked_at"`
	ExpiresAt                   *time.Time          `json:"expires_at,omitempty"`
	Revocation                  *RevocationEvidence `json:"revocation,omitempty"`
}

// EvidenceBundle contains only retained evidence projections. A missing
// merchant permission receipt is a blocker even when account identity and
// OAuth app scopes are present.
type EvidenceBundle struct {
	Identity   *AccountIdentityEvidence    `json:"identity,omitempty"`
	Scopes     *InvoiceScopeEvidence       `json:"scopes,omitempty"`
	Permission *MerchantPermissionEvidence `json:"permission,omitempty"`
}

// FreshnessPolicy is supplied by trusted execution-plane code, never by an
// API request. Every maximum age must be positive and the policy version must
// be recognized; otherwise the assessment is unavailable.
type FreshnessPolicy struct {
	ID               string        `json:"id"`
	IdentityMaxAge   time.Duration `json:"identity_max_age"`
	ScopeMaxAge      time.Duration `json:"scope_max_age"`
	PermissionMaxAge time.Duration `json:"permission_max_age"`
}

// Assessment reports evidence sufficiency for one exact gate. Its distinct
// type intentionally cannot be passed to ApplyDispatchGateEvaluation. A
// separate trusted integrator must decide whether and how advisory evidence
// maps into any gate state.
type Assessment struct {
	GateCode              string             `json:"gate_code"`
	EvidenceType          string             `json:"evidence_type"`
	EvaluatorID           string             `json:"evaluator_id"`
	Outcome               Outcome            `json:"outcome"`
	Reason                string             `json:"reason"`
	Blockers              []string           `json:"blockers"`
	CheckedAt             time.Time          `json:"checked_at"`
	FreshUntil            *time.Time         `json:"fresh_until,omitempty"`
	EvidenceReferences    []ReceiptReference `json:"evidence_references"`
	EvidenceSHA256        string             `json:"evidence_sha256"`
	ReadOnly              bool               `json:"read_only"`
	ProviderWritesEnabled bool               `json:"provider_writes_enabled"`
}

// AssessConnectedAccountInvoicePermission evaluates persisted identity,
// invoice-scope, and merchant-role evidence without I/O. A sufficient result
// means only that the supplied evidence satisfies this policy snapshot; it
// does not qualify a gate, approve an action, or enable provider writes.
func AssessConnectedAccountInvoicePermission(
	target Target,
	evidence EvidenceBundle,
	policy FreshnessPolicy,
	now time.Time,
) Assessment {
	assessment := Assessment{
		GateCode:              ProviderPermissionGateCode,
		EvidenceType:          ConnectedAccountPermissionEvidenceType,
		EvaluatorID:           EvaluatorID,
		Outcome:               EvidenceUnavailable,
		Blockers:              []string{},
		CheckedAt:             now.UTC(),
		EvidenceReferences:    collectEvidenceReferences(evidence),
		ReadOnly:              true,
		ProviderWritesEnabled: false,
	}
	finish := func(outcome Outcome, reason string, blockers []string, freshUntil *time.Time) Assessment {
		assessment.Outcome = outcome
		assessment.Reason = reason
		assessment.Blockers = append([]string(nil), blockers...)
		assessment.FreshUntil = cloneTime(freshUntil)
		assessment.EvidenceSHA256 = assessmentDigest(target, evidence, policy, assessment)
		return assessment
	}
	if now.IsZero() || target.Environment != SandboxEnvironment || !validFingerprint(target.AccountFingerprintSHA256) ||
		!validFingerprint(target.CredentialFingerprintSHA256) {
		return finish(EvidenceUnavailable, "The trusted Sandbox target binding is incomplete or invalid.", []string{"Resolve the current Sandbox account and credential fingerprints inside the execution plane."}, nil)
	}
	if policy.ID != FreshnessPolicyID || policy.IdentityMaxAge <= 0 || policy.ScopeMaxAge <= 0 || policy.PermissionMaxAge <= 0 {
		return finish(EvidenceUnavailable, "A versioned evidence-freshness policy is unavailable.", []string{"Provide the trusted versioned freshness limits for identity, app scopes, and merchant permission."}, nil)
	}
	missing := make([]string, 0, 3)
	if evidence.Identity == nil {
		missing = append(missing, "The current linked Sandbox account-identity receipt is missing.")
	}
	if evidence.Scopes == nil {
		missing = append(missing, "The current Sandbox invoice-scope receipt is missing.")
	}
	if evidence.Permission == nil {
		missing = append(missing, "A current owner-attested invoice-draft permission receipt is missing; app OAuth scopes and account identity do not establish local owner authorization.")
	}
	if len(missing) > 0 {
		return finish(EvidenceMissing, "Required retained provider-permission evidence is incomplete.", missing, nil)
	}

	identity := evidence.Identity
	scopes := evidence.Scopes
	permission := evidence.Permission
	if !validReference(identity.Reference, "pai") || !validReference(scopes.Reference, "psc") || !validReference(permission.Reference, "pmp") {
		return finish(EvidenceContradictory, "A retained receipt reference or its provenance is malformed.", []string{"Re-read the immutable receipt and its verified ledger-history reference."}, nil)
	}
	if permission.AuthoritySource != payPalMerchantAuthoritySource || !validFingerprint(permission.ActionSHA256) ||
		!payPalOwnerChallengeIDPattern.MatchString(permission.ChallengeID) || !validFingerprint(permission.ActorCredentialSHA256) ||
		permission.OwnerChallengeExpiresAt == nil || permission.OwnerChallengeExpiresAt.IsZero() ||
		permission.OwnerChallengeExpiresAt.Before(permission.CheckedAt) ||
		permission.OwnerChallengeExpiresAt.Sub(permission.CheckedAt) > payPalMerchantAuthorityMaxProof {
		return finish(EvidenceContradictory, "The merchant-permission receipt lacks a valid exact owner-action and actor reference.", []string{"Re-read a fresh, exact owner-verified merchant-authority receipt from the append-only ledger."}, nil)
	}
	if identity.Environment != target.Environment || scopes.Environment != target.Environment || permission.Environment != target.Environment {
		return finish(EvidenceContradictory, "The retained permission evidence mixes Sandbox and another environment.", []string{"All identity, scope, and merchant-permission receipts must name the same Sandbox environment."}, nil)
	}
	if identity.AccountFingerprintSHA256 != target.AccountFingerprintSHA256 || permission.AccountFingerprintSHA256 != target.AccountFingerprintSHA256 {
		return finish(EvidenceWrongAccount, "The retained account permission is bound to a different Sandbox merchant.", []string{"Repeat the consented identity check and obtain permission evidence for the currently linked merchant."}, nil)
	}
	if identity.CredentialFingerprintSHA256 != target.CredentialFingerprintSHA256 ||
		scopes.CredentialFingerprintSHA256 != target.CredentialFingerprintSHA256 ||
		permission.CredentialFingerprintSHA256 != target.CredentialFingerprintSHA256 {
		return finish(EvidenceWrongCredential, "The retained permission evidence is bound to a different PayPal app credential identity.", []string{"Refresh the identity, app-scope, and merchant-permission evidence for the current service-owned app configuration."}, nil)
	}
	if permission.IdentityReference != identity.Reference || permission.ScopeReference != scopes.Reference {
		return finish(EvidenceContradictory, "The merchant-permission receipt references different identity or scope evidence.", []string{"Re-evaluate using one exact, mutually linked set of retained receipts."}, nil)
	}
	if identity.Reference.HistorySequence == scopes.Reference.HistorySequence ||
		permission.Reference.HistorySequence <= identity.Reference.HistorySequence ||
		permission.Reference.HistorySequence <= scopes.Reference.HistorySequence {
		return finish(EvidenceContradictory, "The merchant-permission receipt predates identity or scope evidence that it claims to bind.", []string{"Re-read one history-ordered identity, scope, and merchant-permission evidence set."}, nil)
	}
	if !identity.VerifiedAccount {
		return finish(EvidenceWrongAccount, "The linked Sandbox identity receipt does not verify the selected merchant.", []string{"Complete the consented identity check for the intended Sandbox merchant."}, nil)
	}
	if permission.Permission != PermissionInvoiceDraftCreate {
		return finish(EvidenceContradictory, "The merchant-permission receipt describes a different operation.", []string{"Obtain permission evidence explicitly bound to invoice.draft.create."}, nil)
	}
	if scopes.InvoiceRead == false || scopes.InvoiceManage == false {
		blockers := make([]string, 0, 2)
		if !scopes.InvoiceRead {
			blockers = append(blockers, "The current app scope receipt does not include invoice read permission required for readback.")
		}
		if !scopes.InvoiceManage {
			blockers = append(blockers, "The current app scope receipt does not include invoice manage permission required for draft creation.")
		}
		return finish(EvidenceInsufficientScope, "The app-level OAuth scopes are insufficient for the selected draft workflow.", blockers, nil)
	}
	if permission.Revocation != nil {
		if permission.State != PermissionRevoked || !validReference(permission.Revocation.Reference, "pvr") ||
			permission.Revocation.PermissionReference != permission.Reference ||
			permission.Revocation.Reference.HistorySequence <= permission.Reference.HistorySequence ||
			permission.Revocation.RevokedAt.IsZero() || permission.Revocation.RevokedAt.Before(permission.CheckedAt) ||
			permission.Revocation.RevokedAt.After(now) {
			return finish(EvidenceContradictory, "Permission and revocation evidence conflict or lack valid provenance.", []string{"Reconcile the merchant-permission state with its append-only revocation event."}, nil)
		}
		return finish(EvidenceRevoked, "The connected merchant's invoice permission has been revoked.", []string{"Obtain a new, owner-authorized merchant permission record before evaluating again."}, nil)
	}
	if permission.State == PermissionRevoked {
		return finish(EvidenceContradictory, "The permission is marked revoked but its revocation receipt is missing.", []string{"Restore the exact append-only revocation reference before evaluating this state."}, nil)
	}
	if permission.State != PermissionGranted && permission.State != PermissionDenied {
		return finish(EvidenceContradictory, "The merchant-permission receipt has an unsupported state.", []string{"Re-read the retained account-permission state using the versioned evidence contract."}, nil)
	}
	if permission.State == PermissionDenied {
		return finish(EvidencePermissionDenied, "The connected merchant's current permission evidence denies invoice draft creation.", []string{"An authorized merchant administrator must grant the required invoice permission."}, nil)
	}

	if identity.CheckedAt.IsZero() || scopes.CheckedAt.IsZero() || permission.CheckedAt.IsZero() ||
		identity.CheckedAt.After(now) || scopes.CheckedAt.After(now) || permission.CheckedAt.After(now) ||
		permission.CheckedAt.Before(identity.CheckedAt) || permission.CheckedAt.Before(scopes.CheckedAt) {
		return finish(EvidenceContradictory, "Receipt timestamps are missing, future-dated, or out of evidence order.", []string{"Re-read the identity, scope, and merchant-permission receipts from one consistent ledger snapshot."}, nil)
	}
	identityExpiry, identityValid := freshnessDeadline(identity.CheckedAt, identity.ExpiresAt, policy.IdentityMaxAge)
	scopeExpiry, scopeValid := freshnessDeadline(scopes.CheckedAt, scopes.ExpiresAt, policy.ScopeMaxAge)
	permissionExpiry, permissionValid := freshnessDeadline(permission.CheckedAt, permission.ExpiresAt, policy.PermissionMaxAge)
	if !identityValid || !scopeValid || !permissionValid {
		return finish(EvidenceContradictory, "A receipt expiry precedes its check time.", []string{"Repair the malformed expiry metadata in the trusted receipt reader."}, nil)
	}
	freshUntil := minTime(identityExpiry, scopeExpiry, permissionExpiry)
	if !now.Before(freshUntil) {
		return finish(EvidenceStale, "One or more retained provider-permission receipts exceed their current freshness window.", []string{"Refresh account identity, app scopes, and merchant-role permission evidence."}, &freshUntil)
	}
	return finish(EvidenceSufficient, "Current, mutually bound identity, app-scope, and exact owner-attested permission evidence satisfies the local advisory policy; PayPal's external merchant-role configuration remains unverified.", []string{"This owner attestation is not independent PayPal merchant-role evidence and cannot qualify the provider-permission dispatch gate."}, &freshUntil)
}

func collectEvidenceReferences(evidence EvidenceBundle) []ReceiptReference {
	refs := make([]ReceiptReference, 0, 4)
	if evidence.Identity != nil {
		refs = append(refs, evidence.Identity.Reference)
	}
	if evidence.Scopes != nil {
		refs = append(refs, evidence.Scopes.Reference)
	}
	if evidence.Permission != nil {
		refs = append(refs, evidence.Permission.Reference)
		if evidence.Permission.Revocation != nil {
			refs = append(refs, evidence.Permission.Revocation.Reference)
		}
	}
	return refs
}

func validReference(reference ReceiptReference, expectedPrefix string) bool {
	return receiptIDPattern.MatchString(reference.ReceiptID) && strings.HasPrefix(reference.ReceiptID, expectedPrefix+"_") &&
		validFingerprint(reference.EvidenceSHA256) &&
		reference.HistorySequence > 0 && validFingerprint(reference.HistoryEventSHA256)
}

func validFingerprint(value string) bool { return sha256Pattern.MatchString(value) }

func freshnessDeadline(checkedAt time.Time, expiresAt *time.Time, maxAge time.Duration) (time.Time, bool) {
	if checkedAt.IsZero() || maxAge <= 0 {
		return time.Time{}, false
	}
	deadline := checkedAt.UTC().Add(maxAge)
	if expiresAt != nil {
		if expiresAt.IsZero() || expiresAt.Before(checkedAt) {
			return time.Time{}, false
		}
		if expiresAt.Before(deadline) {
			deadline = expiresAt.UTC()
		}
	}
	return deadline, true
}

func minTime(values ...time.Time) time.Time {
	minimum := values[0]
	for _, value := range values[1:] {
		if value.Before(minimum) {
			minimum = value
		}
	}
	return minimum
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}

func assessmentDigest(target Target, evidence EvidenceBundle, policy FreshnessPolicy, assessment Assessment) string {
	canonical := struct {
		GateCode     string          `json:"gate_code"`
		EvidenceType string          `json:"evidence_type"`
		EvaluatorID  string          `json:"evaluator_id"`
		Target       Target          `json:"target"`
		Policy       FreshnessPolicy `json:"policy"`
		Evidence     EvidenceBundle  `json:"evidence"`
		Outcome      Outcome         `json:"outcome"`
		Reason       string          `json:"reason"`
		Blockers     []string        `json:"blockers"`
		CheckedAt    time.Time       `json:"checked_at"`
		FreshUntil   *time.Time      `json:"fresh_until,omitempty"`
	}{
		GateCode: ProviderPermissionGateCode, EvidenceType: ConnectedAccountPermissionEvidenceType,
		EvaluatorID: EvaluatorID, Target: target, Policy: policy, Evidence: evidence,
		Outcome: assessment.Outcome, Reason: assessment.Reason, Blockers: assessment.Blockers,
		CheckedAt: assessment.CheckedAt, FreshUntil: assessment.FreshUntil,
	}
	encoded, _ := json.Marshal(canonical)
	digest := sha256.Sum256(encoded)
	return strings.ToLower(hex.EncodeToString(digest[:]))
}
