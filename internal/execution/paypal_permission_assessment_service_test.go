package execution

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPayPalPermissionAssessmentResolvesCurrentTargetAndReturnsExactMissingDependencies(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	ledger, provider, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
	if _, err := persistSyntheticPermissionIdentity(ctx, ledger, target, now.Add(-2*time.Minute)); err != nil {
		t.Fatalf("persist synthetic identity receipt: %v", err)
	}
	if _, err := persistSyntheticPermissionScopes(ctx, ledger, target, now.Add(-time.Minute)); err != nil {
		t.Fatalf("persist synthetic app-scope receipt: %v", err)
	}
	var legacyClientHookCalls int
	linker.newClient = func() (*paypalClient, string, error) {
		legacyClientHookCalls++
		return nil, "", ErrPayPalCredentialUnavailable
	}
	var historyBefore int
	if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyBefore); err != nil {
		t.Fatalf("count history before assessment: %v", err)
	}

	result := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, testFreshnessPolicy(), now)
	if result.Assessment.Outcome != EvidenceMissing || result.Assessment.GateCode != ProviderPermissionGateCode ||
		result.Assessment.EvidenceType != ConnectedAccountPermissionEvidenceType || result.Assessment.EvaluatorID != EvaluatorID {
		t.Fatalf("AssessCurrentPayPalConnectedAccountPermission() = %#v; want missing account-level permission", result)
	}
	if result.GateStatus != "not_qualified" || result.ProviderWritesEnabled || result.Assessment.ProviderWritesEnabled || !result.Assessment.ReadOnly {
		t.Fatalf("permission assessment boundary = %#v; want read-only, not-qualified, and writes disabled", result)
	}
	if binding := result.FirstPartyReadBinding; binding == nil || binding.Outcome != EvidenceMissing ||
		binding.ReadEvidenceSufficient || binding.WriteAuthorityVerified || binding.DispatchGateQualified || binding.ProviderWritesEnabled ||
		len(binding.EvidenceReferences) != 2 || !binding.InvoiceReadScopeObserved || !strings.Contains(strings.Join(binding.Blockers, " "), "dashboard artifact") ||
		!strings.Contains(strings.Join(binding.Blockers, " "), "exact-invoice GET receipt") {
		t.Fatalf("first-party read binding = %#v; want verified identity/scopes loaded, missing dashboard/exact-GET evidence, and all write flags closed", binding)
	}
	if len(result.EvidenceDependencies) != 2 || len(result.Assessment.EvidenceReferences) != 2 ||
		result.EvidenceDependencies[0] != result.Assessment.EvidenceReferences[0] ||
		result.EvidenceDependencies[1] != result.Assessment.EvidenceReferences[1] {
		t.Fatalf("evidence dependencies = %#v, assessment refs %#v; want exact verified identity/scope references", result.EvidenceDependencies, result.Assessment.EvidenceReferences)
	}
	if !strings.Contains(strings.ToLower(strings.Join(result.Assessment.Blockers, " ")), "owner-attested invoice-draft permission receipt is missing") {
		t.Errorf("assessment blockers = %#v; want explicit missing owner-attested permission receipt", result.Assessment.Blockers)
	}
	if len(result.SourceErrors) != 1 || result.SourceErrors[0] != (PayPalPermissionAssessmentSourceError{
		Source: PayPalPermissionSourceMerchantPermission, Code: PayPalPermissionErrorReceiptMissing,
	}) {
		t.Errorf("source errors = %#v; want the unimplemented account-level permission receipt contract", result.SourceErrors)
	}
	if provider.calls != 1 {
		t.Errorf("service credential provider calls = %d, want one current service-owned target resolution", provider.calls)
	}
	if legacyClientHookCalls != 0 {
		t.Errorf("legacy client hook calls = %d, want zero on trusted permission readiness path", legacyClientHookCalls)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal permission assessment: %v", err)
	}
	for _, private := range []string{target.AccountFingerprintSHA256, target.CredentialFingerprintSHA256, syntheticPayPalClientSecret} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("assessment disclosed private target or credential material %q", private)
		}
	}
	var historyAfter int
	if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyAfter); err != nil {
		t.Fatalf("count history after assessment: %v", err)
	}
	if historyAfter != historyBefore {
		t.Errorf("read-only assessment changed history count from %d to %d", historyBefore, historyAfter)
	}
}

func TestPayPalPermissionAssessmentClassifiesMissingStaleQuarantinedAndCorruptSources(t *testing.T) {
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		seed       bool
		checkedAge time.Duration
		quarantine bool
		corrupt    bool
		want       Outcome
		wantSource PayPalPermissionAssessmentSourceError
	}{
		{
			name: "linked account receipt missing", want: EvidenceMissing,
			wantSource: PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceAccountIdentity, Code: PayPalPermissionErrorReceiptMissing},
		},
		{
			name: "current identity and scope are stale", seed: true, checkedAge: 11 * time.Minute, want: EvidenceStale,
			wantSource: PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceAccountIdentity, Code: PayPalPermissionErrorStale},
		},
		{
			name: "ledger quarantined", seed: true, quarantine: true, want: EvidenceUnavailable,
			wantSource: PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorQuarantined},
		},
		{
			name: "history integrity corrupted", seed: true, corrupt: true, want: EvidenceUnavailable,
			wantSource: PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceExecutionLedger, Code: PayPalPermissionErrorIntegrityFailed},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			ledger, _, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
			if testCase.seed {
				checkedAt := now.Add(-time.Minute)
				if testCase.checkedAge > 0 {
					checkedAt = now.Add(-testCase.checkedAge)
				}
				if _, err := persistSyntheticPermissionIdentity(ctx, ledger, target, checkedAt); err != nil {
					t.Fatalf("persist synthetic identity receipt: %v", err)
				}
				if _, err := persistSyntheticPermissionScopes(ctx, ledger, target, checkedAt); err != nil {
					t.Fatalf("persist synthetic app-scope receipt: %v", err)
				}
			}
			if testCase.quarantine {
				if _, err := ledger.db.ExecContext(ctx, "UPDATE runtime_state SET restore_quarantined=1 WHERE id=1"); err != nil {
					t.Fatalf("set synthetic ledger quarantine: %v", err)
				}
			}
			if testCase.corrupt {
				if _, err := ledger.db.ExecContext(ctx, "DROP TRIGGER history_events_no_update"); err != nil {
					t.Fatalf("drop synthetic history trigger: %v", err)
				}
				if _, err := ledger.db.ExecContext(ctx, "UPDATE history_events SET detail_sha256=? WHERE sequence=1", strings.Repeat("f", 64)); err != nil {
					t.Fatalf("corrupt synthetic history event: %v", err)
				}
			}

			result := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, testFreshnessPolicy(), now)
			if result.Assessment.Outcome != testCase.want || result.GateStatus != "not_qualified" || result.ProviderWritesEnabled || result.Assessment.ProviderWritesEnabled {
				t.Fatalf("AssessCurrentPayPalConnectedAccountPermission() = %#v; want outcome %q with gate closed", result, testCase.want)
			}
			found := false
			for _, sourceError := range result.SourceErrors {
				if sourceError == testCase.wantSource {
					found = true
				}
			}
			if !found {
				t.Errorf("source errors = %#v; want exact source error %#v", result.SourceErrors, testCase.wantSource)
			}
		})
	}
}

func TestPayPalPermissionAssessmentDoesNotUseEnvironmentFallback(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "permission-assessment-no-provider.db"))
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	linker := NewPayPalSandboxIdentityLinker(ledger)
	result := linker.AssessCurrentPayPalConnectedAccountPermission(context.Background(), testFreshnessPolicy(), time.Now().UTC())
	if result.Assessment.Outcome != EvidenceUnavailable || result.GateStatus != "not_qualified" || result.ProviderWritesEnabled {
		t.Fatalf("assessment without service credential provider = %#v; want unavailable, not-qualified, writes disabled", result)
	}
	want := PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCredentialProvider, Code: PayPalPermissionErrorNotConfigured}
	if len(result.SourceErrors) != 1 || result.SourceErrors[0] != want {
		t.Errorf("source errors = %#v; want no environment fallback with %v", result.SourceErrors, want)
	}
}

func TestPayPalPermissionLedgerAssessmentRejectsResolvedTargetMismatch(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	ledger, _, _, target := newPayPalPermissionAssessmentServiceFixture(t)
	if _, err := persistSyntheticPermissionIdentity(ctx, ledger, target, now.Add(-time.Minute)); err != nil {
		t.Fatalf("persist synthetic identity receipt: %v", err)
	}
	if _, err := persistSyntheticPermissionScopes(ctx, ledger, target, now.Add(-time.Minute)); err != nil {
		t.Fatalf("persist synthetic app-scope receipt: %v", err)
	}
	otherTarget := target
	otherTarget.AccountFingerprintSHA256 = strings.Repeat("c", 64)
	result := ledger.readCurrentPayPalConnectedAccountPermission(ctx, otherTarget, testFreshnessPolicy(), now, false)
	if result.Assessment.Outcome != EvidenceWrongAccount || result.GateStatus != "not_qualified" || result.ProviderWritesEnabled {
		t.Fatalf("assessment with a target mismatch = %#v; want wrong-account and closed gate", result)
	}
	want := PayPalPermissionAssessmentSourceError{Source: PayPalPermissionSourceCurrentTarget, Code: PayPalPermissionErrorTargetMismatch}
	if len(result.SourceErrors) != 1 || result.SourceErrors[0] != want {
		t.Errorf("target mismatch source errors = %#v; want %v", result.SourceErrors, want)
	}
}

func newPayPalPermissionAssessmentServiceFixture(t *testing.T) (*Ledger, *syntheticPayPalCredentialProvider, *PayPalSandboxIdentityLinker, Target) {
	t.Helper()
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "provider-permission.db"))
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	provider := newSyntheticPayPalCredentialProvider()
	linker, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
		ledger, syntheticPayPalOwnerID, provider, syntheticPayPalRedirect,
	)
	if err != nil {
		t.Fatalf("construct service-owned synthetic identity linker: %v", err)
	}
	credentialFingerprint := paypalCredentialFingerprint(syntheticPayPalClientID)
	target := Target{
		Environment: SandboxEnvironment, CredentialFingerprintSHA256: credentialFingerprint,
		AccountFingerprintSHA256: payPalAccountFingerprint("synthetic-linked-merchant", credentialFingerprint),
	}
	return ledger, provider, linker, target
}
