package execution

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCurrentPayPalPermissionGateRemainsUnqualifiedWithoutMerchantReceiptSource(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.November, 5, 18, 0, 0, 0, time.UTC)
	ledger, provider, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
	if _, err := persistSyntheticPermissionIdentity(ctx, ledger, target, now.Add(-2*time.Minute)); err != nil {
		t.Fatalf("persist synthetic identity: %v", err)
	}
	if _, err := persistSyntheticPermissionScopes(ctx, ledger, target, now.Add(-time.Minute)); err != nil {
		t.Fatalf("persist synthetic app scopes: %v", err)
	}

	legacyClientHookCalls := 0
	linker.newClient = func() (*paypalClient, string, error) {
		legacyClientHookCalls++
		return nil, "", ErrPayPalCredentialUnavailable
	}
	var historyBefore int
	if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyBefore); err != nil {
		t.Fatalf("read history count: %v", err)
	}

	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
	if linker.ApplyCurrentPayPalPermissionGate(ctx, testFreshnessPolicy(), now, gate) {
		t.Fatal("ApplyCurrentPayPalPermissionGate() = true, want false without a trusted merchant-permission receipt")
	}
	if gate.Status != "not_qualified" || gate.CheckedAt != nil || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" {
		t.Errorf("provider-permission gate = %#v; want closed with no qualification metadata", gate)
	}
	if !strings.Contains(strings.ToLower(gate.Reason), "owner-attested invoice-draft permission receipt is missing") {
		t.Errorf("gate blocker = %q; want explicit missing merchant authority", gate.Reason)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Errorf("one unqualified evaluator changed aggregate readiness: %#v", readiness)
	}
	if provider.calls != 1 {
		t.Errorf("service-owned credential lookups = %d, want one current-target resolution", provider.calls)
	}
	if legacyClientHookCalls != 0 {
		t.Errorf("legacy PayPal client hook calls = %d, want zero", legacyClientHookCalls)
	}
	var historyAfter int
	if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyAfter); err != nil {
		t.Fatalf("read history count after evaluation: %v", err)
	}
	if historyAfter != historyBefore {
		t.Errorf("permission gate evaluation changed history count from %d to %d", historyBefore, historyAfter)
	}
	snapshot := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, testFreshnessPolicy(), now)
	merchantReceiptMissing := false
	for _, sourceError := range snapshot.SourceErrors {
		if sourceError.Source == PayPalPermissionSourceMerchantPermission && sourceError.Code == PayPalPermissionErrorReceiptMissing {
			merchantReceiptMissing = true
		}
	}
	if !merchantReceiptMissing {
		t.Errorf("merchant permission source errors = %#v; want explicit missing owner-attested receipt", snapshot.SourceErrors)
	}
	encoded, err := json.Marshal(dispatchGateEvaluationFromPayPalPermissionSnapshot(snapshot, now))
	if err != nil {
		t.Fatalf("marshal gate evaluation: %v", err)
	}
	for _, secret := range []string{target.AccountFingerprintSHA256, target.CredentialFingerprintSHA256, syntheticPayPalClientSecret} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("gate evaluation exposed private target or credential material %q", secret)
		}
	}
}

func TestApplyCurrentPayPalPermissionGateRejectsOtherGateWithoutMutation(t *testing.T) {
	now := time.Date(2026, time.November, 5, 18, 0, 0, 0, time.UTC)
	_, provider, linker, _ := newPayPalPermissionAssessmentServiceFixture(t)
	gate := DispatchGate{
		Code: gateUserCapability, Status: "qualified", Reason: "existing state",
		EvidenceSummary: "preserve", EvidenceSHA256: repeatHex('a', 64),
	}
	if linker.ApplyCurrentPayPalPermissionGate(context.Background(), testFreshnessPolicy(), now, &gate) {
		t.Fatal("ApplyCurrentPayPalPermissionGate() = true for a non-provider-permission gate")
	}
	if gate.Status != "qualified" || gate.Reason != "existing state" || gate.EvidenceSummary != "preserve" || gate.EvidenceSHA256 != repeatHex('a', 64) {
		t.Errorf("wrong gate was mutated: %#v", gate)
	}
	if provider.calls != 0 {
		t.Errorf("credential provider calls = %d, want zero for wrong gate", provider.calls)
	}
}

func TestPayPalPermissionGateFailsClosedWithoutTrustedRuntimeInputs(t *testing.T) {
	now := time.Date(2026, time.November, 7, 16, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		linker *PayPalSandboxIdentityLinker
		ctx    context.Context
	}{
		{name: "missing linker", ctx: context.Background()},
		{name: "missing ledger", linker: &PayPalSandboxIdentityLinker{}, ctx: context.Background()},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			evaluation := testCase.linker.EvaluateCurrentPayPalPermissionGate(testCase.ctx, testFreshnessPolicy(), now)
			if evaluation.GateCode != gateProviderPermission || evaluation.EvaluatorID != EvaluatorID ||
				evaluation.Outcome != DispatchGateEvaluationUnavailable || evaluation.Blocker == "" {
				t.Fatalf("EvaluateCurrentPayPalPermissionGate(%s) = %#v, want unavailable provider-permission result with blocker", testCase.name, evaluation)
			}

			readiness := ReadDispatchReadiness()
			gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
			if testCase.linker.ApplyCurrentPayPalPermissionGate(testCase.ctx, testFreshnessPolicy(), now, gate) ||
				gate.Status != "not_qualified" || gate.CheckedAt != nil || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" {
				t.Fatalf("ApplyCurrentPayPalPermissionGate(%s) changed provider gate without trusted runtime inputs: %#v", testCase.name, gate)
			}
			if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
				t.Fatalf("ReadDispatchReadiness() changed without trusted runtime inputs: %#v", readiness)
			}
			for _, otherGate := range readiness.Gates {
				if otherGate.Status != "not_qualified" {
					t.Fatalf("missing provider evaluator qualified gate %q: %#v", otherGate.Code, otherGate)
				}
			}
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, credentialProvider, linker, _ := newPayPalPermissionAssessmentServiceFixture(t)
	evaluation := linker.EvaluateCurrentPayPalPermissionGate(ctx, testFreshnessPolicy(), now)
	if evaluation.GateCode != gateProviderPermission || evaluation.EvaluatorID != EvaluatorID ||
		evaluation.Outcome != DispatchGateEvaluationUnavailable || evaluation.Blocker == "" {
		t.Fatalf("EvaluateCurrentPayPalPermissionGate(canceled context) = %#v, want unavailable provider-permission result with blocker", evaluation)
	}
	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
	if linker.ApplyCurrentPayPalPermissionGate(ctx, testFreshnessPolicy(), now, gate) || gate.Status != "not_qualified" ||
		gate.CheckedAt != nil || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" || credentialProvider.calls != 0 ||
		readiness.ProviderWritesEnabled {
		t.Fatalf("ApplyCurrentPayPalPermissionGate(canceled context) changed gate or touched credential provider: gate=%#v calls=%d readiness=%#v",
			gate, credentialProvider.calls, readiness)
	}
}

func TestPayPalPermissionGateEvaluatorMapsReceiptDefectsToClosedOutcomes(t *testing.T) {
	now := time.Date(2026, time.November, 5, 17, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		mutate      func(*EvidenceBundle)
		wantOutcome Outcome
		wantGate    DispatchGateEvaluationOutcome
		wantBlocker string
	}{
		{
			name:        "missing merchant permission receipt",
			mutate:      func(evidence *EvidenceBundle) { evidence.Permission = nil },
			wantOutcome: EvidenceMissing, wantGate: DispatchGateEvaluationMissing,
			wantBlocker: "owner-attested invoice-draft permission receipt is missing",
		},
		{
			name:        "malformed receipt provenance",
			mutate:      func(evidence *EvidenceBundle) { evidence.Permission.Reference.HistorySequence = 0 },
			wantOutcome: EvidenceContradictory, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "receipt reference or its provenance is malformed",
		},
		{
			name:        "wrong merchant binding",
			mutate:      func(evidence *EvidenceBundle) { evidence.Permission.AccountFingerprintSHA256 = repeatHex('d', 64) },
			wantOutcome: EvidenceWrongAccount, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "different Sandbox merchant",
		},
		{
			name:        "wrong app credential binding",
			mutate:      func(evidence *EvidenceBundle) { evidence.Scopes.CredentialFingerprintSHA256 = repeatHex('d', 64) },
			wantOutcome: EvidenceWrongCredential, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "different PayPal app credential",
		},
		{
			name:        "permission receipt from live environment",
			mutate:      func(evidence *EvidenceBundle) { evidence.Permission.Environment = "live" },
			wantOutcome: EvidenceContradictory, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "mixes Sandbox",
		},
		{
			name:        "wrong scope receipt binding",
			mutate:      func(evidence *EvidenceBundle) { evidence.Permission.ScopeReference = testReference("psc", 'e', 5) },
			wantOutcome: EvidenceContradictory, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "references different identity or scope evidence",
		},
		{
			name:        "missing invoice read scope",
			mutate:      func(evidence *EvidenceBundle) { evidence.Scopes.InvoiceRead = false },
			wantOutcome: EvidenceInsufficientScope, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "invoice read permission",
		},
		{
			name:        "missing required invoice manage scope",
			mutate:      func(evidence *EvidenceBundle) { evidence.Scopes.InvoiceManage = false },
			wantOutcome: EvidenceInsufficientScope, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "invoice manage permission",
		},
		{
			name:        "stale linked evidence",
			mutate:      func(evidence *EvidenceBundle) { evidence.Identity.CheckedAt = now.Add(-11 * time.Minute) },
			wantOutcome: EvidenceStale, wantGate: DispatchGateEvaluationStale,
			wantBlocker: "freshness window",
		},
		{
			name: "revoked merchant permission",
			mutate: func(evidence *EvidenceBundle) {
				evidence.Permission.State = PermissionRevoked
				revokedAt := now.Add(-time.Second)
				evidence.Permission.Revocation = &RevocationEvidence{
					Reference: testReference("pvr", 'f', 4), PermissionReference: evidence.Permission.Reference, RevokedAt: revokedAt,
				}
			},
			wantOutcome: EvidenceRevoked, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "has been revoked",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			target := testTarget()
			evidence := testEvidence(target, now)
			testCase.mutate(&evidence)
			assessment := AssessConnectedAccountInvoicePermission(target, evidence, testFreshnessPolicy(), now)
			assessmentText := strings.ToLower(assessment.Reason + " " + strings.Join(assessment.Blockers, " "))
			if assessment.Outcome != testCase.wantOutcome || !strings.Contains(assessmentText, strings.ToLower(testCase.wantBlocker)) {
				t.Fatalf("synthetic receipt assessment = %#v; want %q with blocker %q", assessment, testCase.wantOutcome, testCase.wantBlocker)
			}
			snapshot := newPayPalPermissionAssessmentSnapshot(assessment, nil)
			evaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(snapshot, now)
			if evaluation.GateCode != gateProviderPermission || evaluation.EvaluatorID != EvaluatorID || evaluation.Outcome != testCase.wantGate {
				t.Fatalf("trusted gate evaluation = %#v; want provider permission/%s/%s", evaluation, EvaluatorID, testCase.wantGate)
			}
			readiness := ReadDispatchReadiness()
			gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
			if ApplyDispatchGateEvaluation(gate, evaluation, now) {
				t.Fatal("ApplyDispatchGateEvaluation() = true for a missing, malformed, mismatched, stale, or revoked receipt")
			}
			if gate.Status != "not_qualified" || gate.CheckedAt != nil || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" {
				t.Errorf("failed gate evaluation left qualification metadata: %#v", gate)
			}
		})
	}
}

func TestPayPalPermissionGateEvaluatorRejectsWrongResolvedTarget(t *testing.T) {
	now := time.Date(2026, time.November, 5, 17, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		mutate      func(*Target)
		wantOutcome Outcome
		wantGate    DispatchGateEvaluationOutcome
		wantBlocker string
	}{
		{
			name: "target selects live environment",
			mutate: func(target *Target) {
				target.Environment = "live"
			},
			wantOutcome: EvidenceUnavailable, wantGate: DispatchGateEvaluationUnavailable,
			wantBlocker: "trusted Sandbox target binding",
		},
		{
			name: "target selects another merchant",
			mutate: func(target *Target) {
				target.AccountFingerprintSHA256 = repeatHex('d', 64)
			},
			wantOutcome: EvidenceWrongAccount, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "different Sandbox merchant",
		},
		{
			name: "target selects another app credential",
			mutate: func(target *Target) {
				target.CredentialFingerprintSHA256 = repeatHex('e', 64)
			},
			wantOutcome: EvidenceWrongCredential, wantGate: DispatchGateEvaluationContradictory,
			wantBlocker: "different PayPal app credential",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			target := testTarget()
			evidence := testEvidence(target, now)
			testCase.mutate(&target)
			assessment := AssessConnectedAccountInvoicePermission(target, evidence, testFreshnessPolicy(), now)
			assessmentText := strings.ToLower(assessment.Reason + " " + strings.Join(assessment.Blockers, " "))
			if assessment.Outcome != testCase.wantOutcome || !strings.Contains(assessmentText, strings.ToLower(testCase.wantBlocker)) {
				t.Fatalf("resolved target assessment = %#v; want %q with blocker %q", assessment, testCase.wantOutcome, testCase.wantBlocker)
			}

			evaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(newPayPalPermissionAssessmentSnapshot(assessment, nil), now)
			if evaluation.GateCode != gateProviderPermission || evaluation.Outcome != testCase.wantGate {
				t.Fatalf("wrong target gate evaluation = %#v; want provider permission/%s", evaluation, testCase.wantGate)
			}
			gate := dispatchGateForTest(t, nil, gateProviderPermission)
			if ApplyDispatchGateEvaluation(gate, evaluation, now) || gate.Status != "not_qualified" ||
				gate.CheckedAt != nil || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" {
				t.Fatalf("wrong target changed the provider gate: %#v", gate)
			}
		})
	}
}

func TestPayPalPermissionGateEvaluatorNeverPromotesAdvisorySufficiency(t *testing.T) {
	now := time.Date(2026, time.November, 5, 17, 0, 0, 0, time.UTC)
	target := testTarget()
	assessment := AssessConnectedAccountInvoicePermission(target, testEvidence(target, now), testFreshnessPolicy(), now)
	if assessment.Outcome != EvidenceSufficient {
		t.Fatalf("synthetic advisory assessment outcome = %q, want evidence_sufficient for boundary test", assessment.Outcome)
	}
	evaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(newPayPalPermissionAssessmentSnapshot(assessment, nil), now)
	if evaluation.Outcome != DispatchGateEvaluationUnavailable || !strings.Contains(strings.ToLower(evaluation.Blocker), "independently qualified gate consumer") {
		t.Fatalf("gate evaluation from advisory sufficiency = %#v; want unavailable until a trusted gate consumer is qualified", evaluation)
	}
	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
	if ApplyDispatchGateEvaluation(gate, evaluation, now) || gate.Status != "not_qualified" || readiness.ProviderWritesEnabled {
		t.Fatalf("advisory sufficiency changed provider gate or writes: gate=%#v readiness=%#v", gate, readiness)
	}
}

func TestPayPalPermissionGateRejectsUnconfiguredMerchantRoleSourceClaim(t *testing.T) {
	now := time.Date(2026, time.November, 6, 16, 0, 0, 0, time.UTC)
	target := testTarget()
	evidence := testEvidence(target, now)
	// This synthetic source label is deliberately unsupported. It must not be
	// treated as a provider receipt merely because owner-attested identity and
	// app-scope records are otherwise current and mutually linked.
	evidence.Permission.AuthoritySource = "paypal_account_role_api_v1"

	assessment := AssessConnectedAccountInvoicePermission(target, evidence, testFreshnessPolicy(), now)
	if assessment.Outcome != EvidenceContradictory ||
		!strings.Contains(strings.ToLower(assessment.Reason+" "+strings.Join(assessment.Blockers, " ")), "exact owner-action") {
		t.Fatalf("unsupported merchant-role source assessment = %#v; want contradictory until a trusted producer contract exists", assessment)
	}
	evaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(newPayPalPermissionAssessmentSnapshot(assessment, nil), now)
	if evaluation.GateCode != gateProviderPermission || evaluation.Outcome != DispatchGateEvaluationContradictory {
		t.Fatalf("unsupported merchant-role source gate evaluation = %#v; want contradictory provider-permission result", evaluation)
	}
	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
	if ApplyDispatchGateEvaluation(gate, evaluation, now) || gate.Status != "not_qualified" || gate.CheckedAt != nil ||
		gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" || readiness.ProviderWritesEnabled {
		t.Fatalf("unsupported source claim qualified provider permission: gate=%#v readiness=%#v", gate, readiness)
	}
}

func TestPayPalPermissionGateEvaluatorRejectsMalformedSnapshotMetadata(t *testing.T) {
	now := time.Date(2026, time.November, 5, 17, 0, 0, 0, time.UTC)
	target := testTarget()
	assessment := AssessConnectedAccountInvoicePermission(target, EvidenceBundle{}, testFreshnessPolicy(), now)
	base := newPayPalPermissionAssessmentSnapshot(assessment, nil)
	tests := []struct {
		name   string
		mutate func(*PayPalPermissionAssessmentSnapshot)
	}{
		{name: "wrong gate", mutate: func(snapshot *PayPalPermissionAssessmentSnapshot) { snapshot.Assessment.GateCode = gateUserCapability }},
		{name: "wrong evaluator", mutate: func(snapshot *PayPalPermissionAssessmentSnapshot) { snapshot.Assessment.EvaluatorID = "untrusted" }},
		{name: "read path claims writes", mutate: func(snapshot *PayPalPermissionAssessmentSnapshot) { snapshot.Assessment.ProviderWritesEnabled = true }},
		{name: "aggregate gate claims qualified", mutate: func(snapshot *PayPalPermissionAssessmentSnapshot) { snapshot.GateStatus = "qualified" }},
		{name: "future assessment timestamp", mutate: func(snapshot *PayPalPermissionAssessmentSnapshot) {
			snapshot.Assessment.CheckedAt = now.Add(time.Second)
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			snapshot := base
			snapshot.Assessment.Blockers = append([]string(nil), base.Assessment.Blockers...)
			testCase.mutate(&snapshot)
			evaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(snapshot, now)
			if evaluation.Outcome != DispatchGateEvaluationUnavailable || evaluation.GateCode != gateProviderPermission {
				t.Fatalf("malformed snapshot evaluation = %#v; want unavailable exact provider gate", evaluation)
			}
			gate := dispatchGateForTest(t, nil, gateProviderPermission)
			if ApplyDispatchGateEvaluation(gate, evaluation, now) || gate.Status != "not_qualified" {
				t.Fatalf("malformed snapshot changed gate: %#v", gate)
			}
		})
	}
}

func dispatchGateForTest(t *testing.T, readiness *DispatchReadiness, code string) *DispatchGate {
	t.Helper()
	if readiness == nil {
		value := ReadDispatchReadiness()
		readiness = &value
	}
	for index := range readiness.Gates {
		if readiness.Gates[index].Code == code {
			return &readiness.Gates[index]
		}
	}
	t.Fatalf("ReadDispatchReadiness() does not contain gate %q", code)
	return nil
}
