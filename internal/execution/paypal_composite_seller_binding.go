package execution

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"sort"
	"time"
)

// These types describe a protected composite projection. The dashboard review
// and owner-selected exact-invoice GET have durable producers and
// history-verified loaders. The composite is not a PayPal-origin role
// statement. A separate operation-bound verifier may use it as the adopted
// provider_permission gate alternative for one current Sandbox draft only;
// it never qualifies any other gate or enables provider writes by itself.
type paypalDashboardSellerAppReview struct {
	Reference                 ReceiptReference
	IdentityReference         ReceiptReference
	ScopeReference            ReceiptReference
	Environment               string
	SellerAccountFingerprint  string
	SellerAccountType         string
	CredentialFingerprint     string
	AppIDFingerprint          string
	InvoicingEnabled          bool
	ArtifactSHA256            string
	ReviewVersion             int
	SupersedesReviewID        string
	OwnerActionSHA256         string
	OwnerActionPayloadSHA256  string
	OwnerActionEvidenceSHA256 string
	OwnerChallengeID          string
	OwnerCredentialSHA256     string
	OwnerVerifiedAt           time.Time
	OwnerChallengeExpiresAt   time.Time
	FreshnessPolicyID         string
	PermissionMaxAgeNS        int64
	ReviewedAt                time.Time
	ExpiresAt                 time.Time
}

type paypalLIPPIdentityBinding struct {
	Evidence                 AccountIdentityEvidence
	AccountType              string
	PayerIDFingerprintSHA256 string
	BindingEvidenceSHA256    string
}

type paypalFirstPartyInvoiceReadReceipt struct {
	Reference                  ReceiptReference
	DashboardReference         ReceiptReference
	IdentityReference          ReceiptReference
	ScopeReference             ReceiptReference
	Environment                string
	SellerAccountFingerprint   string
	AppIDFingerprint           string
	CredentialFingerprint      string
	Method                     string
	Path                       string
	HTTPStatus                 int
	InvoiceIDFingerprintSHA256 string
	ReadOnly                   bool
	State                      PermissionState
	CheckedAt                  time.Time
	ExpiresAt                  time.Time
	Revocation                 *RevocationEvidence
	OwnerActionSHA256          string
	OwnerActionPayloadSHA256   string
	OwnerActionEvidenceSHA256  string
	OwnerChallengeID           string
	OwnerCredentialSHA256      string
	OwnerVerifiedAt            time.Time
	OwnerChallengeExpiresAt    time.Time
}

var payPalFirstPartyInvoiceReadIDPattern = regexp.MustCompile(`^ppr_[a-f0-9]{32}$`)

type paypalFirstPartyCompositeCurrentReferences struct {
	Dashboard  ReceiptReference
	Identity   ReceiptReference
	Scopes     ReceiptReference
	Permission ReceiptReference
	Revocation *ReceiptReference
}

// PayPalFirstPartyCompositeAssessment is deliberately distinct from
// DispatchGateEvaluation. A successful assessment establishes a current,
// owner-reviewed seller/app binding. Only the operation-bound execution-plane
// verifier may turn it into a provider_permission receipt; the assessment
// itself cannot qualify a gate or authorize dispatch.
type PayPalFirstPartyCompositeAssessment struct {
	Outcome                       Outcome            `json:"outcome"`
	Reason                        string             `json:"reason"`
	Blockers                      []string           `json:"blockers"`
	CheckedAt                     time.Time          `json:"checked_at"`
	FreshUntil                    *time.Time         `json:"fresh_until,omitempty"`
	EvidenceReferences            []ReceiptReference `json:"evidence_references"`
	EvidenceSHA256                string             `json:"evidence_sha256"`
	ReadEvidenceSufficient        bool               `json:"read_evidence_sufficient"`
	InvoiceReadScopeObserved      bool               `json:"invoice_read_scope_observed"`
	InvoiceReadWriteScopeObserved bool               `json:"invoice_readwrite_scope_observed"`
	WriteAuthorityVerified        bool               `json:"write_authority_verified"`
	DispatchGateQualified         bool               `json:"dispatch_gate_qualified"`
	ProviderWritesEnabled         bool               `json:"provider_writes_enabled"`
}

// assessPayPalFirstPartyCompositeBinding recomputes each candidate receipt
// digest, links all receipts to the selected Sandbox seller/app, and requires
// exact current references supplied by the history-verifying protected
// loader. It performs no I/O and never changes dispatch readiness.
func assessPayPalFirstPartyCompositeBinding(
	target Target,
	dashboard *paypalDashboardSellerAppReview,
	identity *paypalLIPPIdentityBinding,
	scopes *InvoiceScopeEvidence,
	permission *paypalFirstPartyInvoiceReadReceipt,
	current paypalFirstPartyCompositeCurrentReferences,
	policy FreshnessPolicy,
	now time.Time,
) PayPalFirstPartyCompositeAssessment {
	a := PayPalFirstPartyCompositeAssessment{
		Outcome: EvidenceUnavailable, CheckedAt: now.UTC(), Blockers: []string{},
		EvidenceReferences: []ReceiptReference{}, ProviderWritesEnabled: false,
	}
	finish := func(outcome Outcome, reason string, blockers []string, until *time.Time) PayPalFirstPartyCompositeAssessment {
		a.Outcome = outcome
		a.Reason = reason
		a.Blockers = append([]string(nil), blockers...)
		a.FreshUntil = cloneTime(until)
		a.EvidenceReferences = a.EvidenceReferences[:0]
		if dashboard != nil {
			a.EvidenceReferences = append(a.EvidenceReferences, dashboard.Reference)
		}
		if identity != nil {
			a.EvidenceReferences = append(a.EvidenceReferences, identity.Evidence.Reference)
		}
		if scopes != nil {
			a.EvidenceReferences = append(a.EvidenceReferences, scopes.Reference)
		}
		if permission != nil {
			a.EvidenceReferences = append(a.EvidenceReferences, permission.Reference)
			if permission.Revocation != nil {
				a.EvidenceReferences = append(a.EvidenceReferences, permission.Revocation.Reference)
			}
		}
		a.EvidenceSHA256 = paypalCompositeAssessmentDigest(target, dashboard, identity, scopes, permission, current, a)
		return a
	}
	if now.IsZero() || target.Environment != SandboxEnvironment || !validFingerprint(target.AccountFingerprintSHA256) ||
		!validFingerprint(target.CredentialFingerprintSHA256) || policy.ID != FreshnessPolicyID ||
		policy.IdentityMaxAge <= 0 || policy.ScopeMaxAge <= 0 || policy.PermissionMaxAge <= 0 {
		return finish(EvidenceUnavailable, "The trusted Sandbox target or versioned freshness policy is incomplete.",
			[]string{"Resolve the current target and freshness policy inside the protected execution plane."}, nil)
	}
	if scopes != nil {
		a.InvoiceReadScopeObserved = scopes.InvoiceRead
		a.InvoiceReadWriteScopeObserved = scopes.InvoiceManage
	}
	if outcome, reason, blockers, until, invalid := validateAvailablePayPalCompositeInputs(
		target, identity, scopes, current, policy, now,
	); invalid {
		return finish(outcome, reason, blockers, until)
	}
	if dashboard == nil || identity == nil || scopes == nil || permission == nil {
		missing := make([]string, 0, 4)
		if dashboard == nil {
			missing = append(missing, "A protected owner-reviewed dashboard artifact binding the exact Sandbox seller, REST app, and Invoicing-enabled fact is not retained.")
		}
		if identity == nil {
			missing = append(missing, "A current history-verified LIPP identity receipt is not retained.")
		}
		if scopes == nil {
			missing = append(missing, "A current history-verified client-credentials app_id and Invoicing scope receipt is not retained.")
		}
		if permission == nil {
			missing = append(missing, "A bounded exact-invoice GET receipt linked to the current seller, app, identity, and scopes is not retained.")
		}
		return finish(EvidenceMissing, "The first-party seller/app read binding is incomplete; local owner intent and app scopes do not replace missing evidence.", missing, nil)
	}

	d := dashboard
	i := identity.Evidence
	s := scopes
	p := permission
	if !validReference(d.Reference, "pda") || !validReference(i.Reference, "pai") ||
		!validReference(s.Reference, "psc") || !validReference(p.Reference, "ppr") {
		return finish(EvidenceContradictory, "A composite receipt reference or history witness is malformed.",
			[]string{"Re-read the immutable receipt references from the protected history verifier."}, nil)
	}
	if d.Reference.EvidenceSHA256 != paypalDashboardReviewDigest(*d) ||
		i.Reference.EvidenceSHA256 != paypalCompositeLIPPEvidenceDigest(identity.Evidence, identity.AccountType) ||
		identity.BindingEvidenceSHA256 != paypalCompositeIdentityDigest(*identity) ||
		s.Reference.EvidenceSHA256 != paypalScopeEvidenceDigest(*s) ||
		p.Reference.EvidenceSHA256 != paypalInvoiceReadReceiptDigest(*p) {
		return finish(EvidenceContradictory, "A composite receipt digest does not match its normalized evidence fields.",
			[]string{"Recompute each referenced receipt from its immutable protected record; do not trust caller-provided summaries."}, nil)
	}
	if current.Dashboard != d.Reference || current.Identity != i.Reference || current.Scopes != s.Reference || current.Permission != p.Reference {
		return finish(EvidenceStale, "At least one referenced dashboard, identity, scope, or invoice-read receipt is no longer current.",
			[]string{"Reload the latest non-revoked receipts from verified append-only history and reassess the exact set."}, nil)
	}
	if d.IdentityReference != i.Reference || d.ScopeReference != s.Reference {
		return finish(EvidenceContradictory, "The dashboard review is not bound to the exact current LIPP identity and app-scope receipts.",
			[]string{"Re-review the dashboard artifact against the current protected seller identity and REST app scope receipts."}, nil)
	}
	if d.Reference.HistorySequence <= i.Reference.HistorySequence || d.Reference.HistorySequence <= s.Reference.HistorySequence {
		return finish(EvidenceContradictory, "The owner-reviewed dashboard binding does not follow the identity and OAuth observations it references.",
			[]string{"Capture a fresh dashboard review after the selected Sandbox identity and app scopes are retained."}, nil)
	}
	if len(uniqueReceiptSequences(d.Reference, i.Reference, s.Reference, p.Reference)) != 4 ||
		p.Reference.HistorySequence <= d.Reference.HistorySequence ||
		p.Reference.HistorySequence <= i.Reference.HistorySequence ||
		p.Reference.HistorySequence <= s.Reference.HistorySequence {
		return finish(EvidenceContradictory, "The invoice-read receipt does not follow the exact dashboard, identity, and scope evidence it claims to bind.",
			[]string{"Require distinct verified history events with the permission check retained after its linked evidence."}, nil)
	}
	if d.Environment != SandboxEnvironment || i.Environment != SandboxEnvironment || s.Environment != SandboxEnvironment || p.Environment != SandboxEnvironment {
		return finish(EvidenceContradictory, "The candidate seller/app evidence mixes Sandbox and another environment.",
			[]string{"All four receipts must be explicitly bound to the same Sandbox environment."}, nil)
	}
	if d.SellerAccountType != "BUSINESS" || identity.AccountType != "BUSINESS" || !d.InvoicingEnabled {
		return finish(EvidenceContradictory, "The reviewed seller is not a confirmed Business account with Invoicing enabled.",
			[]string{"Re-review the exact Sandbox seller and REST app in PayPal dashboard; retain the protected review artifact and owner proof."}, nil)
	}
	if d.SellerAccountFingerprint != target.AccountFingerprintSHA256 ||
		i.AccountFingerprintSHA256 != target.AccountFingerprintSHA256 ||
		identity.PayerIDFingerprintSHA256 != target.AccountFingerprintSHA256 ||
		p.SellerAccountFingerprint != target.AccountFingerprintSHA256 {
		return finish(EvidenceWrongAccount, "The dashboard seller, LIPP payer ID, and current linked Sandbox account do not match.",
			[]string{"Bind the dashboard seller to the exact payer/account fingerprint returned by the current protected LIPP identity receipt."}, nil)
	}
	if d.AppIDFingerprint == "" || !validFingerprint(d.AppIDFingerprint) ||
		d.CredentialFingerprint != target.CredentialFingerprintSHA256 ||
		s.AppIDFingerprintSHA256 != d.AppIDFingerprint || p.AppIDFingerprint != d.AppIDFingerprint {
		return finish(EvidenceWrongCredential, "The dashboard REST app, OAuth token app_id, and invoice-read credential do not match.",
			[]string{"Reconcile the exact protected REST app fingerprint across dashboard review, client-credentials token, and read-only invoice check."}, nil)
	}
	if i.CredentialFingerprintSHA256 != target.CredentialFingerprintSHA256 ||
		s.CredentialFingerprintSHA256 != target.CredentialFingerprintSHA256 ||
		p.CredentialFingerprint != target.CredentialFingerprintSHA256 {
		return finish(EvidenceWrongCredential, "The identity, OAuth scope, and invoice-read evidence belongs to a different configured Sandbox credential.",
			[]string{"Refresh all credential-bound observations for the exact protected app configuration."}, nil)
	}
	if !i.VerifiedAccount || !validFingerprint(identity.PayerIDFingerprintSHA256) {
		return finish(EvidenceWrongAccount, "The current LIPP receipt does not verify the exact seller account.",
			[]string{"Obtain a fresh protected LIPP identity receipt with verified-account status and matching payer fingerprint."}, nil)
	}
	if !s.InvoiceRead {
		return finish(EvidenceInsufficientScope, "The current OAuth token observation lacks the exact Invoicing read scope.",
			[]string{"Obtain a fresh client-credentials scope receipt containing https://uri.paypal.com/services/invoicing/invoices/read for the selected app."}, nil)
	}
	if !s.InvoiceManage {
		return finish(EvidenceInsufficientScope, "The current OAuth token observation lacks the Invoicing read-write scope required for draft creation.",
			[]string{"Obtain a fresh token observation for the selected app with both Invoicing read and read-write scopes; read access alone cannot qualify the provider-permission gate for draft creation."}, nil)
	}
	if s.Reference != p.ScopeReference || d.Reference != p.DashboardReference || i.Reference != p.IdentityReference {
		return finish(EvidenceContradictory, "The invoice permission receipt references a different dashboard, identity, or scope receipt.",
			[]string{"Re-read the invoice check linked to this exact current seller/app evidence set."}, nil)
	}
	if p.Method != "GET" || p.Path != "/v2/invoicing/invoices/{invoice_id}" || p.HTTPStatus != 200 ||
		!p.ReadOnly || !validFingerprint(p.InvoiceIDFingerprintSHA256) {
		return finish(EvidenceContradictory, "The invoice permission evidence is not a successful bounded read-only GET.",
			[]string{"Require one redacted GET /v2/invoicing/invoices/{invoice_id} success receipt; no search, mutation, or retained invoice body."}, nil)
	}
	if p.Revocation != nil {
		revocation := p.Revocation
		if current.Revocation == nil || *current.Revocation != revocation.Reference ||
			!validReference(revocation.Reference, "prv") || revocation.PermissionReference != p.Reference ||
			revocation.Reference.HistorySequence <= p.Reference.HistorySequence ||
			revocation.RevokedAt.Before(p.CheckedAt) || revocation.RevokedAt.After(now) {
			return finish(EvidenceContradictory, "The invoice-read revocation does not bind the exact current permission receipt.",
				[]string{"Re-read the revocation from verified history and bind it to the exact invoice-read receipt."}, nil)
		}
		return finish(EvidenceRevoked, "The read permission has an exact current revocation.",
			[]string{"Obtain current seller/app permission evidence after resolving the revocation; the prior receipt cannot be reused."}, nil)
	}
	if current.Revocation != nil {
		return finish(EvidenceContradictory, "Verified current history contains a revocation absent from the supplied permission receipt.",
			[]string{"Reload the permission receipt and exact revocation from verified history."}, nil)
	}
	if p.State == PermissionRevoked {
		return finish(EvidenceContradictory, "The invoice-read permission is marked revoked without an exact revocation receipt.",
			[]string{"Reload the permission state and exact revocation link from verified append-only history."}, nil)
	}
	if p.State != PermissionGranted {
		return finish(EvidencePermissionDenied, "The read-only invoice permission check did not grant access.",
			[]string{"Resolve the seller/app permission denial in the selected Sandbox account, then repeat the bounded read check."}, nil)
	}
	if !d.OwnerChallengeExpiresAt.After(d.OwnerVerifiedAt) ||
		d.OwnerChallengeExpiresAt.Sub(d.OwnerVerifiedAt) > payPalMerchantAuthorityMaxProof ||
		d.OwnerVerifiedAt.After(d.ReviewedAt) ||
		!payPalOwnerChallengeIDPattern.MatchString(d.OwnerChallengeID) ||
		!validFingerprint(d.OwnerActionSHA256) || d.OwnerActionSHA256 != paypalDashboardReviewActionDigest(*d) ||
		!validFingerprint(d.OwnerActionPayloadSHA256) || !validFingerprint(d.OwnerActionEvidenceSHA256) ||
		!validFingerprint(d.OwnerCredentialSHA256) ||
		!validFingerprint(d.ArtifactSHA256) || d.ReviewVersion <= 0 || d.FreshnessPolicyID != FreshnessPolicyID ||
		d.PermissionMaxAgeNS <= 0 {
		return finish(EvidenceContradictory, "The dashboard artifact lacks a valid exact protected owner-review binding.",
			[]string{"Retain the dashboard artifact digest with a fresh verified owner challenge, exact review action, and reviewing credential fingerprint."}, nil)
	}
	if d.ReviewedAt.IsZero() || d.ReviewedAt.After(now) || d.ExpiresAt.IsZero() || !d.ExpiresAt.After(d.ReviewedAt) {
		return finish(EvidenceContradictory, "The dashboard review has invalid observation or expiry metadata.",
			[]string{"Re-review the exact seller/app facts with bounded freshness metadata."}, nil)
	}
	if p.CheckedAt.After(now) || p.ExpiresAt.IsZero() || !p.ExpiresAt.After(p.CheckedAt) {
		return finish(EvidenceContradictory, "The invoice-read permission receipt has invalid observation or expiry metadata.",
			[]string{"Repeat the read-only invoice permission check and retain its bounded expiry."}, nil)
	}
	if !payPalOwnerChallengeIDPattern.MatchString(p.OwnerChallengeID) || !validFingerprint(p.OwnerActionSHA256) ||
		p.OwnerActionSHA256 != paypalExactInvoiceReadActionDigest(*p) ||
		!validFingerprint(p.OwnerActionPayloadSHA256) || !validFingerprint(p.OwnerActionEvidenceSHA256) ||
		!validFingerprint(p.OwnerCredentialSHA256) || p.OwnerVerifiedAt.IsZero() ||
		!p.OwnerVerifiedAt.Before(p.OwnerChallengeExpiresAt) ||
		p.OwnerChallengeExpiresAt.Sub(p.OwnerVerifiedAt) > payPalMerchantAuthorityMaxProof {
		return finish(EvidenceContradictory, "The exact invoice-read receipt lacks a valid owner-challenge binding.",
			[]string{"Retain the read receipt with its exact one-use owner action and verified challenge fields."}, nil)
	}

	deadlines := make([]time.Time, 0, 4)
	for _, item := range []struct {
		checked time.Time
		expires *time.Time
		maxAge  time.Duration
	}{
		{i.CheckedAt, i.ExpiresAt, policy.IdentityMaxAge},
		{s.CheckedAt, s.ExpiresAt, policy.ScopeMaxAge},
		{d.ReviewedAt, &d.ExpiresAt, policy.PermissionMaxAge},
		{p.CheckedAt, &p.ExpiresAt, policy.PermissionMaxAge},
	} {
		if item.checked.After(now) {
			return finish(EvidenceContradictory, "A linked receipt was observed in the future.",
				[]string{"Require owner and provider observations no later than the protected evaluator's current time."}, nil)
		}
		deadline, valid := freshnessDeadline(item.checked, item.expires, item.maxAge)
		if !valid {
			return finish(EvidenceContradictory, "A linked receipt has invalid freshness metadata.",
				[]string{"Re-read all four linked receipts under the current versioned freshness policy."}, nil)
		}
		if !now.Before(deadline) {
			return finish(EvidenceStale, "At least one linked seller/app receipt is expired or outside its freshness window.",
				[]string{"Refresh the expired dashboard review, LIPP identity, app scope, or invoice-read permission receipt."}, &deadline)
		}
		deadlines = append(deadlines, deadline)
	}
	until := minTime(deadlines...)
	a.ReadEvidenceSufficient = true
	a.InvoiceReadScopeObserved = s.InvoiceRead
	a.InvoiceReadWriteScopeObserved = s.InvoiceManage
	a.WriteAuthorityVerified = false
	a.DispatchGateQualified = false
	a.ProviderWritesEnabled = false
	return finish(EvidenceSufficient, "The current owner-reviewed Sandbox seller/app binding, both Invoicing scopes, and exact read-only invoice access match.",
		[]string{"This composite is not a PayPal-origin merchant-role statement. It can support only the separately verified provider_permission gate for the exact matching draft, account, app, and freshness window; adapter qualification, owner capability, approver authority, exact-action approval, and durable reconciliation remain independent."}, &until)
}

// validateAvailablePayPalCompositeInputs checks every present, history-verified
// input even when the dashboard artifact or exact GET receipt is still absent.
// Missing sources must not mask a stale, malformed, wrong-account, or
// wrong-credential identity/scope receipt.
func validateAvailablePayPalCompositeInputs(
	target Target,
	identity *paypalLIPPIdentityBinding,
	scopes *InvoiceScopeEvidence,
	current paypalFirstPartyCompositeCurrentReferences,
	policy FreshnessPolicy,
	now time.Time,
) (Outcome, string, []string, *time.Time, bool) {
	if identity != nil {
		evidence := identity.Evidence
		if !validReference(evidence.Reference, "pai") ||
			evidence.Reference.EvidenceSHA256 != paypalCompositeLIPPEvidenceDigest(evidence, identity.AccountType) ||
			identity.BindingEvidenceSHA256 != paypalCompositeIdentityDigest(*identity) {
			return EvidenceContradictory, "The available LIPP identity receipt or payer binding failed digest verification.",
				[]string{"Re-read the exact LIPP identity row and its verified history event from the protected ledger."}, nil, true
		}
		if current.Identity != evidence.Reference {
			return EvidenceStale, "The available LIPP identity receipt is no longer the current verified reference.",
				[]string{"Reload the latest non-revoked LIPP identity receipt from the verified history snapshot."}, nil, true
		}
		if evidence.Environment != SandboxEnvironment || evidence.CredentialFingerprintSHA256 != target.CredentialFingerprintSHA256 {
			return EvidenceWrongCredential, "The available LIPP identity receipt belongs to a different environment or protected app credential.",
				[]string{"Refresh identity from the selected protected Sandbox app configuration."}, nil, true
		}
		if evidence.AccountFingerprintSHA256 != target.AccountFingerprintSHA256 ||
			identity.PayerIDFingerprintSHA256 != target.AccountFingerprintSHA256 ||
			identity.AccountType != "BUSINESS" || !evidence.VerifiedAccount {
			return EvidenceWrongAccount, "The available LIPP identity does not verify the selected Business seller account.",
				[]string{"Re-link the intended verified Sandbox Business seller and compare its payer fingerprint to the reviewed dashboard artifact."}, nil, true
		}
		if evidence.CheckedAt.IsZero() || evidence.CheckedAt.After(now) {
			return EvidenceContradictory, "The available LIPP identity receipt has invalid observation time metadata.",
				[]string{"Retain a fresh LIPP identity observation from the protected execution plane."}, nil, true
		}
		deadline, valid := freshnessDeadline(evidence.CheckedAt, evidence.ExpiresAt, policy.IdentityMaxAge)
		if !valid {
			return EvidenceContradictory, "The available LIPP identity receipt has invalid freshness metadata.",
				[]string{"Re-read identity under the current versioned freshness policy."}, nil, true
		}
		if !now.Before(deadline) {
			return EvidenceStale, "The available LIPP identity receipt is expired or outside its freshness window.",
				[]string{"Refresh the protected LIPP identity receipt before assessing seller/app binding."}, &deadline, true
		}
	}
	if scopes != nil {
		if !validReference(scopes.Reference, "psc") || scopes.Reference.EvidenceSHA256 != paypalScopeEvidenceDigest(*scopes) {
			return EvidenceContradictory, "The available app-scope receipt failed digest verification.",
				[]string{"Re-read the exact OAuth scope row and its verified history event from the protected ledger."}, nil, true
		}
		if current.Scopes != scopes.Reference {
			return EvidenceStale, "The available app-scope receipt is no longer the current verified reference.",
				[]string{"Reload the latest token app_id and scope observation from the verified history snapshot."}, nil, true
		}
		if scopes.Environment != SandboxEnvironment || scopes.CredentialFingerprintSHA256 != target.CredentialFingerprintSHA256 {
			return EvidenceWrongCredential, "The available OAuth scope receipt belongs to a different environment or protected app credential.",
				[]string{"Refresh OAuth scope evidence from the selected protected Sandbox app configuration."}, nil, true
		}
		if scopes.AppIDFingerprintSHA256 == "" {
			return EvidenceMissing, "The current OAuth scope receipt does not retain the token response app_id fingerprint.",
				[]string{"Obtain a new protected client-credentials token observation that binds app_id to the selected REST app."}, nil, true
		}
		if !validFingerprint(scopes.AppIDFingerprintSHA256) {
			return EvidenceContradictory, "The current OAuth scope receipt has a malformed app_id fingerprint.",
				[]string{"Re-read the token app_id and retain its normalized fingerprint in a verified scope receipt."}, nil, true
		}
		if !scopes.InvoiceRead {
			return EvidenceInsufficientScope, "The current OAuth token observation lacks the exact Invoicing read scope.",
				[]string{"Obtain a fresh token scope receipt containing https://uri.paypal.com/services/invoicing/invoices/read."}, nil, true
		}
		if scopes.CheckedAt.IsZero() || scopes.CheckedAt.After(now) {
			return EvidenceContradictory, "The available app-scope receipt has invalid observation time metadata.",
				[]string{"Retain a fresh client-credentials observation from the protected execution plane."}, nil, true
		}
		deadline, valid := freshnessDeadline(scopes.CheckedAt, scopes.ExpiresAt, policy.ScopeMaxAge)
		if !valid {
			return EvidenceContradictory, "The available app-scope receipt has invalid freshness metadata.",
				[]string{"Re-read token scope under the current versioned freshness policy."}, nil, true
		}
		if !now.Before(deadline) {
			return EvidenceStale, "The available app-scope receipt is expired or outside its freshness window.",
				[]string{"Refresh the protected token app_id and Invoicing scope receipt before assessing seller/app binding."}, &deadline, true
		}
	}
	return "", "", nil, nil, false
}

func paypalDashboardReviewDigest(receipt paypalDashboardSellerAppReview) string {
	material := paypalDashboardReviewRecordMaterial{
		Domain: "bhg.paypal.dashboard-seller-app-review.receipt", Version: 1,
		ReceiptID: receipt.Reference.ReceiptID, Environment: receipt.Environment,
		SellerFingerprint: receipt.SellerAccountFingerprint, SellerAccountType: receipt.SellerAccountType,
		CredentialFingerprint: receipt.CredentialFingerprint, AppFingerprint: receipt.AppIDFingerprint,
		InvoicingEnabled: receipt.InvoicingEnabled, ArtifactSHA256: receipt.ArtifactSHA256,
		IdentityReference: receipt.IdentityReference, ScopeReference: receipt.ScopeReference,
		ReviewVersion: receipt.ReviewVersion, SupersedesReviewID: receipt.SupersedesReviewID,
		OwnerActionPayloadSHA256:  receipt.OwnerActionPayloadSHA256,
		OwnerActionEvidenceSHA256: receipt.OwnerActionEvidenceSHA256,
		OwnerActionSHA256:         receipt.OwnerActionSHA256, OwnerChallengeID: receipt.OwnerChallengeID,
		ActorCredentialSHA256:   receipt.OwnerCredentialSHA256,
		OwnerVerifiedAt:         receipt.OwnerVerifiedAt.UTC().Format(time.RFC3339Nano),
		OwnerChallengeExpiresAt: receipt.OwnerChallengeExpiresAt.UTC().Format(time.RFC3339Nano),
		FreshnessPolicyID:       receipt.FreshnessPolicyID, PermissionMaxAgeNS: receipt.PermissionMaxAgeNS,
		ReviewedAt: receipt.ReviewedAt.UTC().Format(time.RFC3339Nano),
		ExpiresAt:  receipt.ExpiresAt.UTC().Format(time.RFC3339Nano),
	}
	digest, err := digestJSON(material)
	if err != nil {
		return ""
	}
	return digest
}

func paypalDashboardReviewActionDigest(receipt paypalDashboardSellerAppReview) string {
	intent := paypalDashboardReviewIntent{
		Domain: "bhg.paypal.dashboard-seller-app-review.owner-intent", Version: 1,
		ReceiptID: receipt.Reference.ReceiptID, Environment: receipt.Environment,
		SellerFingerprint: receipt.SellerAccountFingerprint, SellerAccountType: receipt.SellerAccountType,
		CredentialFingerprint: receipt.CredentialFingerprint, AppFingerprint: receipt.AppIDFingerprint,
		InvoicingEnabled: receipt.InvoicingEnabled, ArtifactSHA256: receipt.ArtifactSHA256,
		IdentityReference: receipt.IdentityReference, ScopeReference: receipt.ScopeReference,
		ReviewVersion: receipt.ReviewVersion, SupersedesReviewID: receipt.SupersedesReviewID,
		FreshnessPolicyID: receipt.FreshnessPolicyID, PermissionMaxAgeNS: receipt.PermissionMaxAgeNS,
	}
	action, err := payPalDashboardReviewOwnerAction(intent)
	if err != nil {
		return ""
	}
	digest, err := action.DigestSHA256()
	if err != nil {
		return ""
	}
	return digest
}

func paypalCompositeIdentityDigest(binding paypalLIPPIdentityBinding) string {
	return paypalCompositeDigest("bhg/paypal-lipp-identity-binding/v1", struct {
		IdentityReceiptID, IdentityEvidenceSHA256 string
		AccountType, PayerIDFingerprintSHA256     string
	}{binding.Evidence.Reference.ReceiptID, binding.Evidence.Reference.EvidenceSHA256,
		binding.AccountType, binding.PayerIDFingerprintSHA256})
}

func paypalCompositeLIPPEvidenceDigest(evidence AccountIdentityEvidence, accountType string) string {
	status := PayPalSandboxAccountIdentityStatus{
		CheckID: evidence.Reference.ReceiptID, AccountType: accountType, VerifiedAccount: evidence.VerifiedAccount,
		CheckedAt: evidence.CheckedAt, accountFingerprintSHA256: evidence.AccountFingerprintSHA256,
	}
	return payPalIdentityEvidenceDigest(status, evidence.CredentialFingerprintSHA256)
}

func paypalScopeEvidenceDigest(evidence InvoiceScopeEvidence) string {
	return payPalScopeEvidenceDigest(PayPalSandboxScopeStatus{
		CheckID: evidence.Reference.ReceiptID, CheckedAt: evidence.CheckedAt, InvoiceRead: evidence.InvoiceRead,
		InvoiceManage: evidence.InvoiceManage, AppIDFingerprintSHA256: evidence.AppIDFingerprintSHA256,
	}, evidence.CredentialFingerprintSHA256)
}

func paypalInvoiceReadReceiptDigest(receipt paypalFirstPartyInvoiceReadReceipt) string {
	var revocationID, revocationSHA, revokedPermissionID, revokedPermissionSHA, revokedEventSHA string
	var revokedSequence int64
	var revokedAt string
	if receipt.Revocation != nil {
		revocationID = receipt.Revocation.Reference.ReceiptID
		revocationSHA = receipt.Revocation.Reference.EvidenceSHA256
		revokedSequence = receipt.Revocation.Reference.HistorySequence
		revokedEventSHA = receipt.Revocation.Reference.HistoryEventSHA256
		revokedPermissionID = receipt.Revocation.PermissionReference.ReceiptID
		revokedPermissionSHA = receipt.Revocation.PermissionReference.EvidenceSHA256
		revokedAt = receipt.Revocation.RevokedAt.UTC().Format(time.RFC3339Nano)
	}
	return paypalCompositeDigest("bhg/paypal-invoice-read-permission/v1", struct {
		ID                                                                                string
		DashboardID, DashboardSHA                                                         string
		IdentityID, IdentitySHA                                                           string
		ScopeID, ScopeSHA                                                                 string
		Environment, SellerFingerprint, AppFingerprint, CredentialFingerprint             string
		Method, Path                                                                      string
		HTTPStatus                                                                        int
		InvoiceIDFingerprint                                                              string
		ReadOnly                                                                          bool
		State                                                                             PermissionState
		CheckedAt, ExpiresAt                                                              string
		RevocationID, RevocationSHA, RevokedEventSHA                                      string
		RevocationSequence                                                                int64
		RevokedPermissionID, RevokedPermissionSHA, RevokedAt                              string
		OwnerActionSHA256, OwnerActionPayloadSHA256, OwnerActionEvidenceSHA256            string
		OwnerChallengeID, OwnerCredentialSHA256, OwnerVerifiedAt, OwnerChallengeExpiresAt string
	}{receipt.Reference.ReceiptID, receipt.DashboardReference.ReceiptID, receipt.DashboardReference.EvidenceSHA256,
		receipt.IdentityReference.ReceiptID, receipt.IdentityReference.EvidenceSHA256,
		receipt.ScopeReference.ReceiptID, receipt.ScopeReference.EvidenceSHA256,
		receipt.Environment, receipt.SellerAccountFingerprint, receipt.AppIDFingerprint, receipt.CredentialFingerprint,
		receipt.Method, receipt.Path, receipt.HTTPStatus, receipt.InvoiceIDFingerprintSHA256, receipt.ReadOnly,
		receipt.State, receipt.CheckedAt.UTC().Format(time.RFC3339Nano), receipt.ExpiresAt.UTC().Format(time.RFC3339Nano),
		revocationID, revocationSHA, revokedEventSHA, revokedSequence,
		revokedPermissionID, revokedPermissionSHA, revokedAt,
		receipt.OwnerActionSHA256, receipt.OwnerActionPayloadSHA256, receipt.OwnerActionEvidenceSHA256,
		receipt.OwnerChallengeID, receipt.OwnerCredentialSHA256,
		receipt.OwnerVerifiedAt.UTC().Format(time.RFC3339Nano), receipt.OwnerChallengeExpiresAt.UTC().Format(time.RFC3339Nano)})
}

func paypalExactInvoiceReadActionDigest(receipt paypalFirstPartyInvoiceReadReceipt) string {
	intent := paypalExactInvoiceReadIntent{
		Domain: "bhg.paypal.exact-invoice-read.owner-intent", Version: 1,
		ReceiptID: receipt.Reference.ReceiptID, Environment: receipt.Environment,
		SellerAccountFingerprint: receipt.SellerAccountFingerprint, AppIDFingerprint: receipt.AppIDFingerprint,
		CredentialFingerprint:      receipt.CredentialFingerprint,
		InvoiceIDFingerprintSHA256: receipt.InvoiceIDFingerprintSHA256,
		DashboardReference:         receipt.DashboardReference, IdentityReference: receipt.IdentityReference,
		ScopeReference: receipt.ScopeReference,
	}
	action, err := paypalExactInvoiceReadOwnerAction(intent)
	if err != nil {
		return ""
	}
	digest, err := action.DigestSHA256()
	if err != nil {
		return ""
	}
	return digest
}

func paypalCompositeAssessmentDigest(target Target, dashboard *paypalDashboardSellerAppReview, identity *paypalLIPPIdentityBinding,
	scopes *InvoiceScopeEvidence, permission *paypalFirstPartyInvoiceReadReceipt,
	current paypalFirstPartyCompositeCurrentReferences, assessment PayPalFirstPartyCompositeAssessment) string {
	refs := append([]ReceiptReference(nil), assessment.EvidenceReferences...)
	sort.Slice(refs, func(i, j int) bool { return refs[i].HistorySequence < refs[j].HistorySequence })
	var dashboardDigest, identityDigest, scopeDigest, permissionDigest string
	if dashboard != nil {
		dashboardDigest = paypalDashboardReviewDigest(*dashboard)
	}
	if identity != nil {
		identityDigest = paypalCompositeIdentityDigest(*identity)
	}
	if scopes != nil {
		scopeDigest = paypalScopeEvidenceDigest(*scopes)
	}
	if permission != nil {
		permissionDigest = paypalInvoiceReadReceiptDigest(*permission)
	}
	return paypalCompositeDigest("bhg/paypal-first-party-composite-assessment/v1", struct {
		Environment, AccountFingerprint, CredentialFingerprint         string
		Outcome                                                        Outcome
		CheckedAt                                                      string
		References                                                     []ReceiptReference
		Current                                                        paypalFirstPartyCompositeCurrentReferences
		DashboardDigest, IdentityDigest, ScopeDigest, PermissionDigest string
	}{target.Environment, target.AccountFingerprintSHA256, target.CredentialFingerprintSHA256,
		assessment.Outcome, assessment.CheckedAt.UTC().Format(time.RFC3339Nano), refs, current,
		dashboardDigest, identityDigest, scopeDigest, permissionDigest})
}

func paypalCompositeDigest(domain string, value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256([]byte(domain + "\n" + string(encoded)))
	return hex.EncodeToString(digest[:])
}

func uniqueReceiptSequences(references ...ReceiptReference) map[int64]struct{} {
	sequences := make(map[int64]struct{}, len(references))
	for _, reference := range references {
		sequences[reference.HistorySequence] = struct{}{}
	}
	return sequences
}
