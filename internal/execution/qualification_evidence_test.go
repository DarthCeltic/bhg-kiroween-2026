package execution

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLedgerProviderPermissionHookUsesOnlyVerifiedLocalReceiptsAndStaysMissing(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	target := testTarget()
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "provider-permission.db"))
	if err != nil {
		t.Fatalf("openSyntheticLedger(provider permission) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })

	identity, err := persistSyntheticPermissionIdentity(ctx, ledger, target, now.Add(-2*time.Minute))
	if err != nil {
		t.Fatalf("persistSyntheticPermissionIdentity() error = %v, want nil", err)
	}
	scopes, err := persistSyntheticPermissionScopes(ctx, ledger, target, now.Add(-time.Minute))
	if err != nil {
		t.Fatalf("persistSyntheticPermissionScopes() error = %v, want nil", err)
	}
	var historyBefore int
	if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyBefore); err != nil {
		t.Fatalf("count synthetic history before assessment: %v", err)
	}

	assessment := ledger.AssessCurrentPayPalConnectedAccountPermission(ctx, target, testFreshnessPolicy(), now)
	if assessment.Outcome != EvidenceMissing || assessment.GateCode != ProviderPermissionGateCode ||
		assessment.EvidenceType != ConnectedAccountPermissionEvidenceType || assessment.EvaluatorID != EvaluatorID {
		t.Fatalf("AssessCurrentPayPalConnectedAccountPermission() = %#v; want missing account-level permission for the exact advisory gate", assessment)
	}
	if len(assessment.EvidenceReferences) != 2 {
		t.Fatalf("assessment evidence references = %#v; want only the verified identity/scope receipts", assessment.EvidenceReferences)
	}
	if !assessment.ReadOnly || assessment.ProviderWritesEnabled || assessment.EvidenceSHA256 == "" ||
		assessment.EvidenceReferences[0].ReceiptID != identity.CheckID || assessment.EvidenceReferences[1].ReceiptID != scopes.CheckID {
		t.Errorf("assessment boundary/references = %#v; want read-only, writes closed, and only the verified identity/scope receipts", assessment)
	}
	if len(assessment.Blockers) != 1 || !strings.Contains(assessment.Blockers[0], "A current owner-attested invoice-draft permission receipt is missing") {
		t.Errorf("assessment blockers = %#v; want the missing merchant-authority receipt clearly identified", assessment.Blockers)
	}
	if assessment.EvidenceReferences[0].HistorySequence <= 0 || assessment.EvidenceReferences[1].HistorySequence <= 0 ||
		assessment.EvidenceReferences[0].HistorySequence == assessment.EvidenceReferences[1].HistorySequence ||
		!validFingerprint(assessment.EvidenceReferences[0].HistoryEventSHA256) ||
		!validFingerprint(assessment.EvidenceReferences[1].HistoryEventSHA256) {
		t.Errorf("assessment history provenance = %#v; want two distinct verified history events", assessment.EvidenceReferences)
	}
	var historyAfter int
	if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyAfter); err != nil {
		t.Fatalf("count synthetic history after assessment: %v", err)
	}
	if historyAfter != historyBefore {
		t.Errorf("AssessCurrentPayPalConnectedAccountPermission() changed history count from %d to %d, want read-only", historyBefore, historyAfter)
	}
}

func TestLedgerProviderPermissionHookFailsClosedOnQuarantineAndHistoryTampering(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	target := testTarget()
	tests := []struct {
		name  string
		setup func(*testing.T, *Ledger)
		want  string
	}{
		{
			name: "quarantine",
			setup: func(t *testing.T, ledger *Ledger) {
				if _, err := ledger.db.ExecContext(ctx, "UPDATE runtime_state SET restore_quarantined=1 WHERE id=1"); err != nil {
					t.Fatalf("set synthetic quarantine: %v", err)
				}
			},
			want: "quarantined",
		},
		{
			name: "history tampering",
			setup: func(t *testing.T, ledger *Ledger) {
				if _, err := ledger.db.ExecContext(ctx, "DROP TRIGGER history_events_no_update"); err != nil {
					t.Fatalf("drop synthetic history immutability trigger: %v", err)
				}
				if _, err := ledger.db.ExecContext(ctx, "UPDATE history_events SET detail_sha256=? WHERE sequence=1", strings.Repeat("f", 64)); err != nil {
					t.Fatalf("tamper synthetic history event: %v", err)
				}
			},
			want: "integrity verification",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "provider-permission.db"))
			if err != nil {
				t.Fatalf("openSyntheticLedger(%s) error = %v, want nil", testCase.name, err)
			}
			t.Cleanup(func() { _ = ledger.Close() })
			if testCase.name == "history tampering" {
				if _, err := persistSyntheticPermissionIdentity(ctx, ledger, target, now.Add(-time.Minute)); err != nil {
					t.Fatalf("persist synthetic history before tampering: %v", err)
				}
			}
			testCase.setup(t, ledger)
			assessment := ledger.AssessCurrentPayPalConnectedAccountPermission(ctx, target, testFreshnessPolicy(), now)
			if assessment.Outcome != EvidenceUnavailable || assessment.ProviderWritesEnabled || !assessment.ReadOnly ||
				!strings.Contains(strings.ToLower(assessment.Reason), testCase.want) {
				t.Errorf("AssessCurrentPayPalConnectedAccountPermission(%s) = %#v; want unavailable, read-only, writes closed, and reason containing %q", testCase.name, assessment, testCase.want)
			}
		})
	}
}

func persistSyntheticPermissionIdentity(ctx context.Context, ledger *Ledger, target Target, checkedAt time.Time) (PayPalSandboxAccountIdentityStatus, error) {
	checkID, err := newExecutionID("pai")
	if err != nil {
		return PayPalSandboxAccountIdentityStatus{}, err
	}
	status := PayPalSandboxAccountIdentityStatus{
		CheckID: checkID, CheckedAt: checkedAt.UTC(), AccountType: "BUSINESS", VerifiedAccount: true,
		AccountReference:         payPalAccountReference(target.AccountFingerprintSHA256),
		accountFingerprintSHA256: target.AccountFingerprintSHA256,
	}
	status.EvidenceSHA256 = payPalIdentityEvidenceDigest(status, target.CredentialFingerprintSHA256)
	err = ledger.recordPayPalSandboxAccountIdentity(ctx, status, target.CredentialFingerprintSHA256)
	return status, err
}

func persistSyntheticPermissionScopes(ctx context.Context, ledger *Ledger, target Target, checkedAt time.Time) (PayPalSandboxScopeStatus, error) {
	checkID, err := newExecutionID("psc")
	if err != nil {
		return PayPalSandboxScopeStatus{}, err
	}
	status := PayPalSandboxScopeStatus{
		CheckID: checkID, CheckedAt: checkedAt.UTC(), InvoiceRead: true, InvoiceManage: true,
		credentialFingerprintSHA256: target.CredentialFingerprintSHA256,
		AppIDFingerprintSHA256:      paypalAppIDFingerprint("synthetic-rest-app-id"),
	}
	status.EvidenceSHA256 = payPalScopeEvidenceDigest(status, target.CredentialFingerprintSHA256)
	err = ledger.recordPayPalSandboxScopeCheck(ctx, status)
	return status, err
}

func TestAssessConnectedAccountInvoicePermissionIsAdvisoryAndBindsEvidence(t *testing.T) {
	now := time.Date(2026, time.November, 4, 17, 0, 0, 0, time.UTC)
	target := testTarget()
	evidence := testEvidence(target, now)
	assessment := AssessConnectedAccountInvoicePermission(target, evidence, testFreshnessPolicy(), now)
	if assessment.Outcome != EvidenceSufficient || assessment.GateCode != ProviderPermissionGateCode ||
		assessment.EvidenceType != ConnectedAccountPermissionEvidenceType || assessment.EvaluatorID != EvaluatorID {
		t.Fatalf("AssessConnectedAccountInvoicePermission(valid evidence) = %#v; want advisory sufficient evidence for the exact provider-permission gate", assessment)
	}
	if !assessment.ReadOnly || assessment.ProviderWritesEnabled || assessment.EvidenceSHA256 == "" || assessment.FreshUntil == nil {
		t.Fatalf("assessment boundary/digest = %#v; want read-only evidence with writes closed and a digest/expiry", assessment)
	}
	if len(assessment.EvidenceReferences) != 3 || assessment.EvidenceReferences[0] != evidence.Identity.Reference ||
		assessment.EvidenceReferences[1] != evidence.Scopes.Reference || assessment.EvidenceReferences[2] != evidence.Permission.Reference {
		t.Fatalf("assessment evidence references = %#v; want exact identity, scope, and permission receipts", assessment.EvidenceReferences)
	}
	if got, want := *assessment.FreshUntil, now.Add(5*time.Minute); !got.Equal(want) {
		t.Fatalf("assessment fresh-until = %s, want earliest policy/receipt deadline %s", got, want)
	}

	changed := testEvidence(target, now)
	changed.Scopes.Reference.EvidenceSHA256 = repeatHex('a', 64)
	changed.Permission.ScopeReference = changed.Scopes.Reference
	changedAssessment := AssessConnectedAccountInvoicePermission(target, changed, testFreshnessPolicy(), now)
	if changedAssessment.Outcome != EvidenceSufficient || changedAssessment.EvidenceSHA256 == assessment.EvidenceSHA256 {
		t.Errorf("assessment digest did not bind exact referenced evidence: original=%#v changed=%#v", assessment, changedAssessment)
	}
}

func TestAssessConnectedAccountInvoicePermissionFailsClosed(t *testing.T) {
	now := time.Date(2026, time.November, 4, 17, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		mutate   func(*Target, *EvidenceBundle, *FreshnessPolicy)
		want     Outcome
		contains string
	}{
		{
			name: "missing merchant role evidence",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Permission = nil
			},
			want: EvidenceMissing, contains: "owner-attested invoice-draft permission receipt is missing",
		},
		{
			name: "stale identity evidence",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Identity.CheckedAt = now.Add(-11 * time.Minute)
			},
			want: EvidenceStale, contains: "freshness window",
		},
		{
			name: "expired merchant permission",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				expired := now
				evidence.Permission.ExpiresAt = &expired
			},
			want: EvidenceStale, contains: "freshness window",
		},
		{
			name: "wrong merchant account",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Permission.AccountFingerprintSHA256 = repeatHex('c', 64)
			},
			want: EvidenceWrongAccount, contains: "different Sandbox merchant",
		},
		{
			name: "identity receipt for a different merchant",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Identity.AccountFingerprintSHA256 = repeatHex('c', 64)
			},
			want: EvidenceWrongAccount, contains: "different Sandbox merchant",
		},
		{
			name: "wrong app credential identity",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Scopes.CredentialFingerprintSHA256 = repeatHex('d', 64)
			},
			want: EvidenceWrongCredential, contains: "different PayPal app credential",
		},
		{
			name: "scope evidence not linked to permission receipt",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Permission.ScopeReference = testReference("psc", 'e', 4)
			},
			want: EvidenceContradictory, contains: "references different identity or scope evidence",
		},
		{
			name: "missing verified history provenance",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Scopes.Reference.HistorySequence = 0
			},
			want: EvidenceContradictory, contains: "receipt reference or its provenance is malformed",
		},
		{
			name: "receipt ID type conflicts with evidence kind",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Identity.Reference.ReceiptID = "psc_" + strings.Repeat("a", 32)
			},
			want: EvidenceContradictory, contains: "receipt reference or its provenance is malformed",
		},
		{
			name: "insufficient invoice manage scope",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Scopes.InvoiceManage = false
			},
			want: EvidenceInsufficientScope, contains: "invoice manage permission",
		},
		{
			name: "permission explicitly denied",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Permission.State = PermissionDenied
			},
			want: EvidencePermissionDenied, contains: "denies invoice draft creation",
		},
		{
			name: "permission revoked with retained event",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Permission.State = PermissionRevoked
				revokedAt := now.Add(-time.Second)
				evidence.Permission.Revocation = &RevocationEvidence{
					Reference: testReference("pvr", 'f', 4), PermissionReference: evidence.Permission.Reference, RevokedAt: revokedAt,
				}
			},
			want: EvidenceRevoked, contains: "has been revoked",
		},
		{
			name: "revoked state without provenance",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Permission.State = PermissionRevoked
			},
			want: EvidenceContradictory, contains: "revocation receipt is missing",
		},
		{
			name: "revocation references another permission receipt",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Permission.State = PermissionRevoked
				revokedAt := now.Add(-time.Second)
				evidence.Permission.Revocation = &RevocationEvidence{
					Reference: testReference("pvr", 'f', 4), PermissionReference: testReference("pmp", 'e', 3), RevokedAt: revokedAt,
				}
			},
			want: EvidenceContradictory, contains: "revocation evidence conflict",
		},
		{
			name: "missing freshness policy",
			mutate: func(_ *Target, _ *EvidenceBundle, policy *FreshnessPolicy) {
				policy.ScopeMaxAge = 0
			},
			want: EvidenceUnavailable, contains: "freshness limits",
		},
		{
			name: "future-dated identity receipt",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Identity.CheckedAt = now.Add(time.Second)
			},
			want: EvidenceContradictory, contains: "future-dated",
		},
		{
			name: "unverified account identity",
			mutate: func(_ *Target, evidence *EvidenceBundle, _ *FreshnessPolicy) {
				evidence.Identity.VerifiedAccount = false
			},
			want: EvidenceWrongAccount, contains: "does not verify",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			target := testTarget()
			evidence := testEvidence(target, now)
			policy := testFreshnessPolicy()
			testCase.mutate(&target, &evidence, &policy)
			assessment := AssessConnectedAccountInvoicePermission(target, evidence, policy, now)
			messages := append(append([]string(nil), assessment.Blockers...), assessment.Reason)
			if assessment.Outcome != testCase.want || len(assessment.Blockers) == 0 || !containsFold(messages, testCase.contains) {
				t.Fatalf("AssessConnectedAccountInvoicePermission(%s) = %#v; want outcome %q with blocker containing %q", testCase.name, assessment, testCase.want, testCase.contains)
			}
			if assessment.ProviderWritesEnabled || !assessment.ReadOnly || assessment.EvidenceSHA256 == "" {
				t.Errorf("failed assessment boundary/digest = %#v; want read-only, no writes, and a retained-reference digest", assessment)
			}
		})
	}
}

func testTarget() Target {
	return Target{
		Environment: SandboxEnvironment, AccountFingerprintSHA256: repeatHex('1', 64),
		CredentialFingerprintSHA256: repeatHex('2', 64),
	}
}

func testFreshnessPolicy() FreshnessPolicy {
	return FreshnessPolicy{
		ID: FreshnessPolicyID, IdentityMaxAge: 10 * time.Minute,
		ScopeMaxAge: 10 * time.Minute, PermissionMaxAge: 10 * time.Minute,
	}
}

func testEvidence(target Target, now time.Time) EvidenceBundle {
	identityRef := testReference("pai", 'a', 1)
	scopeRef := testReference("psc", 'b', 2)
	permissionRef := testReference("pmp", 'c', 3)
	identityChecked := now.Add(-4 * time.Minute)
	scopeChecked := now.Add(-3 * time.Minute)
	permissionChecked := now.Add(-time.Minute)
	permissionExpiry := now.Add(5 * time.Minute)
	ownerChallengeExpiry := permissionChecked.Add(2 * time.Minute)
	return EvidenceBundle{
		Identity: &AccountIdentityEvidence{
			Reference: identityRef, Environment: target.Environment, AccountFingerprintSHA256: target.AccountFingerprintSHA256,
			CredentialFingerprintSHA256: target.CredentialFingerprintSHA256, VerifiedAccount: true, CheckedAt: identityChecked,
		},
		Scopes: &InvoiceScopeEvidence{
			Reference: scopeRef, Environment: target.Environment, CredentialFingerprintSHA256: target.CredentialFingerprintSHA256,
			InvoiceRead: true, InvoiceManage: true, CheckedAt: scopeChecked,
		},
		Permission: &MerchantPermissionEvidence{
			Reference: permissionRef, Environment: target.Environment, AccountFingerprintSHA256: target.AccountFingerprintSHA256,
			CredentialFingerprintSHA256: target.CredentialFingerprintSHA256, Permission: PermissionInvoiceDraftCreate,
			State: PermissionGranted, AuthoritySource: payPalMerchantAuthoritySource,
			ActionSHA256: repeatHex('d', 64), ChallengeID: strings.Repeat("e", 32),
			ActorCredentialSHA256: repeatHex('f', 64), OwnerChallengeExpiresAt: &ownerChallengeExpiry,
			IdentityReference: identityRef, ScopeReference: scopeRef,
			CheckedAt: permissionChecked, ExpiresAt: &permissionExpiry,
		},
	}
}

func testReference(prefix string, hexByte rune, sequence int64) ReceiptReference {
	digit := strings.Repeat(string(hexByte), 32)
	return ReceiptReference{
		ReceiptID: prefix + "_" + digit, EvidenceSHA256: repeatHex(hexByte, 64),
		HistorySequence: sequence, HistoryEventSHA256: repeatHex(nextHex(hexByte), 64),
	}
}

func repeatHex(value rune, length int) string { return strings.Repeat(string(value), length) }

func nextHex(value rune) rune {
	if value == 'f' {
		return '0'
	}
	return value + 1
}

func containsFold(values []string, fragment string) bool {
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), strings.ToLower(fragment)) {
			return true
		}
	}
	return false
}
