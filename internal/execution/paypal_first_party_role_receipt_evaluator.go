package execution

import (
	"strings"
	"time"
)

// firstPartyMerchantRoleReceipt is a normalized, internal candidate contract.
// A future trusted producer must verify a documented PayPal-origin statement
// and its append-only history before constructing one. No such producer is
// connected today, so product evaluation always supplies nil and stays closed.
type firstPartyMerchantRoleReceipt struct {
	reference              ReceiptReference
	identityReference      ReceiptReference
	scopeReference         ReceiptReference
	ownerActionReference   ReceiptReference
	environment            string
	accountFingerprint     string
	credentialFingerprint  string
	operation              string
	state                  PermissionState
	checkedAt              time.Time
	expiresAt              time.Time
	revocation             *RevocationEvidence
	providerOriginVerified bool
}

type firstPartyMerchantRoleAssessment struct {
	outcome    Outcome
	reason     string
	blocker    string
	freshUntil time.Time
}

// assessFirstPartyMerchantRoleReceipt checks a candidate only after the
// existing identity, app-scope, and exact owner-action policy is sufficient.
// A positive outcome is advisory. It cannot be passed to the dispatch-gate
// applier and does not establish a qualified PayPal receipt producer.
func assessFirstPartyMerchantRoleReceipt(
	target Target,
	evidence EvidenceBundle,
	policy FreshnessPolicy,
	receipt *firstPartyMerchantRoleReceipt,
	now time.Time,
) firstPartyMerchantRoleAssessment {
	finish := func(outcome Outcome, reason, blocker string, until time.Time) firstPartyMerchantRoleAssessment {
		return firstPartyMerchantRoleAssessment{outcome: outcome, reason: reason, blocker: blocker, freshUntil: until}
	}
	prerequisites := AssessConnectedAccountInvoicePermission(target, evidence, policy, now)
	if prerequisites.Outcome != EvidenceSufficient {
		return finish(prerequisites.Outcome, prerequisites.Reason,
			strings.Join(prerequisites.Blockers, " "), time.Time{})
	}
	if receipt == nil {
		return finish(EvidenceMissing, "No trusted PayPal-origin first-party merchant-role receipt is retained.",
			"Obtain a verified provider-origin merchant-role receipt for the exact linked Sandbox account and invoice.draft.create action.", time.Time{})
	}
	if !receipt.providerOriginVerified || !validReference(receipt.reference, "pfr") ||
		receipt.reference.HistorySequence <= evidence.Permission.Reference.HistorySequence ||
		receipt.reference.HistorySequence <= evidence.Identity.Reference.HistorySequence ||
		receipt.reference.HistorySequence <= evidence.Scopes.Reference.HistorySequence ||
		receipt.identityReference != evidence.Identity.Reference ||
		receipt.scopeReference != evidence.Scopes.Reference ||
		receipt.ownerActionReference != evidence.Permission.Reference {
		return finish(EvidenceContradictory, "The candidate merchant-role receipt has no verified provider origin or exact retained provenance.",
			"Verify the provider statement and its identity, scope, owner-action, and append-only receipt links before evaluating authority.", time.Time{})
	}
	if receipt.environment != SandboxEnvironment || receipt.operation != PermissionInvoiceDraftCreate {
		return finish(EvidenceContradictory, "The candidate merchant-role receipt is outside the first-party Sandbox draft policy.",
			"Require the exact Sandbox invoice.draft.create operation from an adopted provider-origin contract.", time.Time{})
	}
	if receipt.accountFingerprint != target.AccountFingerprintSHA256 ||
		receipt.accountFingerprint != evidence.Identity.AccountFingerprintSHA256 {
		return finish(EvidenceWrongAccount, "The candidate merchant-role receipt belongs to a different Sandbox merchant.",
			"Re-read provider-origin authority for the currently linked first-party merchant account.", time.Time{})
	}
	if receipt.credentialFingerprint != target.CredentialFingerprintSHA256 ||
		receipt.credentialFingerprint != evidence.Scopes.CredentialFingerprintSHA256 {
		return finish(EvidenceWrongCredential, "The candidate merchant-role receipt belongs to a different app credential.",
			"Re-read provider-origin authority for the current service-owned Sandbox app.", time.Time{})
	}
	if receipt.checkedAt.IsZero() || receipt.checkedAt.After(now) ||
		receipt.checkedAt.Before(evidence.Permission.CheckedAt) || receipt.expiresAt.IsZero() ||
		receipt.expiresAt.Before(receipt.checkedAt) {
		return finish(EvidenceContradictory, "The candidate merchant-role receipt has contradictory observation or expiry times.",
			"Verify a history-ordered provider observation and bounded expiry.", time.Time{})
	}
	if receipt.revocation != nil {
		if receipt.state != PermissionRevoked || !validReference(receipt.revocation.Reference, "prv") ||
			receipt.revocation.PermissionReference != receipt.reference ||
			receipt.revocation.Reference.HistorySequence <= receipt.reference.HistorySequence ||
			receipt.revocation.RevokedAt.Before(receipt.checkedAt) ||
			receipt.revocation.RevokedAt.After(now) {
			return finish(EvidenceContradictory, "The candidate merchant-role revocation is malformed or does not bind this receipt.",
				"Re-read the exact provider-role revocation from verified append-only history.", time.Time{})
		}
		return finish(EvidenceRevoked, "The first-party merchant-role receipt was revoked.",
			"Obtain fresh provider-origin role evidence after revocation; the old receipt cannot be replayed.", time.Time{})
	}
	if receipt.state == PermissionRevoked {
		return finish(EvidenceContradictory, "The merchant role is marked revoked without an exact revocation receipt.",
			"Restore the verified provider-role revocation link before evaluating this state.", time.Time{})
	}
	if receipt.state == PermissionDenied {
		return finish(EvidencePermissionDenied, "The current merchant-role receipt denies the draft operation.",
			"An authorized first-party merchant administrator must resolve the denial in PayPal.", time.Time{})
	}
	if receipt.state != PermissionGranted {
		return finish(EvidenceContradictory, "The candidate merchant-role receipt has an unsupported state.",
			"Re-read the provider-origin role state using a documented contract.", time.Time{})
	}
	until, valid := freshnessDeadline(receipt.checkedAt, &receipt.expiresAt, policy.PermissionMaxAge)
	if !valid {
		return finish(EvidenceContradictory, "The candidate merchant-role receipt has invalid freshness metadata.",
			"Verify the provider observation and expiry before evaluating authority.", time.Time{})
	}
	if !now.Before(until) {
		return finish(EvidenceStale, "The candidate merchant-role receipt expired or exceeded its freshness window.",
			"Obtain a new provider-origin role receipt for this exact merchant and operation.", until)
	}
	return finish(EvidenceSufficient, "The candidate first-party merchant-role receipt matches the exact local policy snapshot.",
		"This advisory match cannot qualify the provider-permission gate until a documented PayPal-origin producer and trusted gate consumer are adopted.", until)
}
