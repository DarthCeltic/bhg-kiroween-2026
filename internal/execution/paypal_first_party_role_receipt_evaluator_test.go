package execution

import (
	"strings"
	"testing"
	"time"
)

func TestFirstPartyMerchantRoleReceiptEvaluatorBindsAccountExpiryAndRevocation(t *testing.T) {
	now := time.Date(2026, time.November, 8, 18, 0, 0, 0, time.UTC)
	target := testTarget()
	evidence := testEvidence(target, now)
	base := firstPartyMerchantRoleReceipt{
		reference:              testReference("pfr", '4', 4),
		identityReference:      evidence.Identity.Reference,
		scopeReference:         evidence.Scopes.Reference,
		ownerActionReference:   evidence.Permission.Reference,
		environment:            SandboxEnvironment,
		accountFingerprint:     target.AccountFingerprintSHA256,
		credentialFingerprint:  target.CredentialFingerprintSHA256,
		operation:              PermissionInvoiceDraftCreate,
		state:                  PermissionGranted,
		checkedAt:              now.Add(-30 * time.Second),
		expiresAt:              now.Add(2 * time.Minute),
		providerOriginVerified: true,
	}
	revocation := &RevocationEvidence{
		Reference: testReference("prv", '5', 5), PermissionReference: base.reference,
		RevokedAt: now.Add(-10 * time.Second),
	}
	cases := []struct {
		name   string
		mutate func(*firstPartyMerchantRoleReceipt)
		want   Outcome
		text   string
	}{
		{name: "exact synthetic candidate", want: EvidenceSufficient, text: "matches the exact"},
		{name: "wrong linked merchant", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.accountFingerprint = repeatHex('9', 64)
		}, want: EvidenceWrongAccount, text: "different sandbox merchant"},
		{name: "changed app credential", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.credentialFingerprint = repeatHex('9', 64)
		}, want: EvidenceWrongCredential, text: "different app credential"},
		{name: "unverified provider origin", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.providerOriginVerified = false
		}, want: EvidenceContradictory, text: "no verified provider origin"},
		{name: "wrong owner action", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.ownerActionReference = testReference("pmp", '9', 9)
		}, want: EvidenceContradictory, text: "exact retained provenance"},
		{name: "replayed earlier receipt", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.reference.HistorySequence = evidence.Permission.Reference.HistorySequence
		}, want: EvidenceContradictory, text: "exact retained provenance"},
		{name: "wrong operation", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.operation = "invoice.send"
		}, want: EvidenceContradictory, text: "outside the first-party sandbox draft policy"},
		{name: "expired at evaluation", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.expiresAt = now
		}, want: EvidenceStale, text: "expired"},
		{name: "future observation", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.checkedAt = now.Add(time.Second)
		}, want: EvidenceContradictory, text: "contradictory observation"},
		{name: "provider denial", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.state = PermissionDenied
		}, want: EvidencePermissionDenied, text: "denies"},
		{name: "exact revocation", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.state = PermissionRevoked
			receipt.revocation = revocation
		}, want: EvidenceRevoked, text: "revoked"},
		{name: "revoked without event", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.state = PermissionRevoked
		}, want: EvidenceContradictory, text: "without an exact revocation receipt"},
		{name: "cross-receipt revocation", mutate: func(receipt *firstPartyMerchantRoleReceipt) {
			receipt.state = PermissionRevoked
			wrong := *revocation
			wrong.PermissionReference = testReference("pfr", '8', 8)
			receipt.revocation = &wrong
		}, want: EvidenceContradictory, text: "does not bind this receipt"},
	}
	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			receipt := base
			if scenario.mutate != nil {
				scenario.mutate(&receipt)
			}
			got := assessFirstPartyMerchantRoleReceipt(target, evidence, testFreshnessPolicy(), &receipt, now)
			if got.outcome != scenario.want || !strings.Contains(strings.ToLower(got.reason), scenario.text) || got.blocker == "" {
				t.Fatalf("merchant-role candidate = %+v; want %q with %q", got, scenario.want, scenario.text)
			}
			if got.outcome == EvidenceSufficient && (got.freshUntil.IsZero() || !now.Before(got.freshUntil)) {
				t.Fatalf("synthetic candidate lacks bounded freshness: %+v", got)
			}
		})
	}
	missing := assessFirstPartyMerchantRoleReceipt(target, evidence, testFreshnessPolicy(), nil, now)
	if missing.outcome != EvidenceMissing || !strings.Contains(missing.blocker, "provider-origin") {
		t.Fatalf("unconnected product receipt source = %+v; want explicit missing provider origin", missing)
	}
}

func TestFirstPartyMerchantRoleCandidateCannotQualifyDispatchGate(t *testing.T) {
	now := time.Date(2026, time.November, 8, 18, 0, 0, 0, time.UTC)
	target := testTarget()
	evidence := testEvidence(target, now)
	receipt := firstPartyMerchantRoleReceipt{
		reference:         testReference("pfr", '4', 4),
		identityReference: evidence.Identity.Reference, scopeReference: evidence.Scopes.Reference,
		ownerActionReference: evidence.Permission.Reference,
		environment:          SandboxEnvironment, accountFingerprint: target.AccountFingerprintSHA256,
		credentialFingerprint: target.CredentialFingerprintSHA256,
		operation:             PermissionInvoiceDraftCreate,
		state:                 PermissionGranted, checkedAt: now.Add(-time.Second), expiresAt: now.Add(time.Minute),
		providerOriginVerified: true,
	}
	if candidate := assessFirstPartyMerchantRoleReceipt(target, evidence, testFreshnessPolicy(), &receipt, now); candidate.outcome != EvidenceSufficient {
		t.Fatalf("synthetic candidate contract = %+v; want advisory shape match", candidate)
	}
	ownerAssessment := AssessConnectedAccountInvoicePermission(target, evidence, testFreshnessPolicy(), now)
	evaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(newPayPalPermissionAssessmentSnapshot(ownerAssessment, nil), now)
	if evaluation.Outcome != DispatchGateEvaluationUnavailable {
		t.Fatalf("unconnected provider-role producer changed gate evaluation: %+v", evaluation)
	}
	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
	if ApplyDispatchGateEvaluation(gate, evaluation, now) || gate.Status != "not_qualified" ||
		gate.CheckedAt != nil || gate.EvidenceSHA256 != "" || readiness.ProviderWritesEnabled ||
		readiness.TrustedEvaluatorsConnected {
		t.Fatalf("synthetic candidate qualified provider writes: gate=%+v readiness=%+v", gate, readiness)
	}
	for _, other := range readiness.Gates {
		if other.Status != "not_qualified" {
			t.Fatalf("candidate changed independent gate %q: %+v", other.Code, other)
		}
	}
}
