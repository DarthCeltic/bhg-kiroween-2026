package execution

import (
	"strings"
	"testing"
	"time"
)

func TestReadDispatchReadinessKeepsEveryProviderGateClosed(t *testing.T) {
	readiness := ReadDispatchReadiness()
	if readiness.Operation != "invoice.draft.create" || readiness.Environment != "sandbox" {
		t.Fatalf("readiness target = %s/%s, want sandbox invoice.draft.create", readiness.Environment, readiness.Operation)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Fatalf("readiness unexpectedly enables provider writes or claims connected evaluators: %#v", readiness)
	}
	if len(readiness.Gates) != len(requiredDispatchGates) {
		t.Fatalf("gate count = %d, want %d", len(readiness.Gates), len(requiredDispatchGates))
	}
	owners := map[string]string{
		gateAdapterQualified:      "engineering",
		gateProviderPermission:    "owner",
		gateApproverAuthority:     "engineering",
		gateUserCapability:        "engineering",
		gateExactActionApproved:   "engineering",
		gateDurableReconciliation: "engineering",
	}
	targets := map[string]string{
		gateProviderPermission: "paypal-identity-title",
	}
	for index, expected := range requiredDispatchGates {
		gate := readiness.Gates[index]
		if gate.Code != expected {
			t.Errorf("gate[%d].Code = %q, want %q", index, gate.Code, expected)
		}
		if gate.Status != "not_qualified" {
			t.Errorf("gate %q status = %q, want not_qualified", gate.Code, gate.Status)
		}
		if gate.Label == "" || gate.Reason == "" {
			t.Errorf("gate %q is missing an owner-readable explanation", gate.Code)
		}
		if gate.NextActionOwner != owners[expected] {
			t.Errorf("gate %q next action owner = %q, want %q", gate.Code, gate.NextActionOwner, owners[expected])
		}
		if gate.NextAction == "" {
			t.Errorf("gate %q next action is empty", gate.Code)
		}
		if gate.Code == gateExactActionApproved &&
			(!strings.Contains(gate.Reason, "durable proof") || !strings.Contains(gate.Reason, "system-level readiness view") ||
				!strings.Contains(gate.Reason, "no selected operation") || !strings.Contains(gate.NextAction, "specific operation") ||
				!strings.Contains(gate.NextAction, "other required gates")) {
			t.Errorf("exact-action gate reason/next action = %q / %q, want per-operation scope and closed dispatch boundary", gate.Reason, gate.NextAction)
		}
		if gate.ActionTargetID != targets[expected] {
			t.Errorf("gate %q action target = %q, want %q", gate.Code, gate.ActionTargetID, targets[expected])
		}
		if gate.ActionTargetID != "" && gate.ActionTargetText == "" {
			t.Errorf("gate %q has an action target without link text", gate.Code)
		}
	}
}

func TestDispatchGateEvaluationsAreIndependent(t *testing.T) {
	now := time.Date(2026, time.November, 2, 16, 0, 0, 0, time.UTC)
	evaluation := validDispatchGateEvaluationForTest(t, gateUserCapability, now)
	readiness := ReadDispatchReadiness()
	qualified := 0
	for index := range readiness.Gates {
		gate := &readiness.Gates[index]
		gotQualified := ApplyDispatchGateEvaluation(gate, evaluation, now)
		if gate.Code == gateUserCapability {
			if !gotQualified || gate.Status != "qualified" {
				t.Errorf("ApplyDispatchGateEvaluation(user capability) = %t/%q, want true/qualified", gotQualified, gate.Status)
			}
			qualified++
			continue
		}
		if gotQualified || gate.Status != "not_qualified" || !strings.Contains(gate.Reason, "different gate") {
			t.Errorf("ApplyDispatchGateEvaluation(%s, user-capability evidence) = %t/%q/%q, want closed with cross-gate blocker", gate.Code, gotQualified, gate.Status, gate.Reason)
		}
	}
	if qualified != 1 {
		t.Errorf("user-capability evaluation qualified %d gates, want exactly 1", qualified)
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Errorf("a single local gate evaluation changed aggregate readiness: writes=%t evaluators=%t, want both false", readiness.ProviderWritesEnabled, readiness.TrustedEvaluatorsConnected)
	}
}

func TestDispatchGateEvaluationFailsClosedOnInvalidOrUnqualifiedEvidence(t *testing.T) {
	now := time.Date(2026, time.November, 2, 16, 0, 0, 0, time.UTC)
	expiredAt := now
	contradictoryExpiry := now.Add(-time.Minute)
	evidenceAfterCheck := now.Add(-30 * time.Second)
	future := now.Add(time.Minute)
	missingTimestamp := time.Time{}
	wrongEvidence := DispatchGateEvidence{
		GateCode: gateProviderPermission, Type: "paypal_connected_account_permission",
		Label: "Provider permission", Summary: "Provider permission evidence", ReceiptID: "receipt_1",
		EvidenceSHA256: strings.Repeat("a", 64), CheckedAt: &now,
	}
	tests := []struct {
		name      string
		mutate    func(*DispatchGateEvaluation)
		wantBlock string
	}{
		{name: "missing evidence outcome", mutate: func(e *DispatchGateEvaluation) { e.Outcome = DispatchGateEvaluationMissing }, wantBlock: "missing"},
		{name: "stale evidence outcome", mutate: func(e *DispatchGateEvaluation) { e.Outcome = DispatchGateEvaluationStale }, wantBlock: "stale"},
		{name: "contradictory evidence outcome", mutate: func(e *DispatchGateEvaluation) { e.Outcome = DispatchGateEvaluationContradictory }, wantBlock: "contradictory"},
		{name: "unavailable evaluator", mutate: func(e *DispatchGateEvaluation) { e.Outcome = DispatchGateEvaluationUnavailable }, wantBlock: "unavailable"},
		{name: "unsupported result cannot override", mutate: func(e *DispatchGateEvaluation) { e.Outcome = "override" }, wantBlock: "unsupported outcome"},
		{name: "wrong evaluator", mutate: func(e *DispatchGateEvaluation) { e.EvaluatorID = "untrusted" }, wantBlock: "mismatched"},
		{name: "cross-gate result", mutate: func(e *DispatchGateEvaluation) { e.GateCode = gateProviderPermission }, wantBlock: "different gate"},
		{name: "evidence-free qualification", mutate: func(e *DispatchGateEvaluation) { e.Evidence = nil }, wantBlock: "no retained evidence"},
		{name: "cross-gate evidence", mutate: func(e *DispatchGateEvaluation) { e.Evidence = &wrongEvidence }, wantBlock: "not bound"},
		{name: "invalid digest", mutate: func(e *DispatchGateEvaluation) { copy := *e.Evidence; copy.EvidenceSHA256 = "bad"; e.Evidence = &copy }, wantBlock: "invalid digest"},
		{name: "missing evidence time", mutate: func(e *DispatchGateEvaluation) {
			copy := *e.Evidence
			copy.CheckedAt = &missingTimestamp
			e.Evidence = &copy
		}, wantBlock: "timestamp is missing"},
		{name: "future evidence time", mutate: func(e *DispatchGateEvaluation) { copy := *e.Evidence; copy.CheckedAt = &future; e.Evidence = &copy }, wantBlock: "timestamp is missing or from the future"},
		{name: "future evaluation time", mutate: func(e *DispatchGateEvaluation) { e.EvaluatedAt = future }, wantBlock: "evaluation timestamp is missing or from the future"},
		{name: "evidence postdates evaluator check", mutate: func(e *DispatchGateEvaluation) {
			e.EvaluatedAt = now.Add(-time.Minute)
			copy := *e.Evidence
			copy.CheckedAt = &evidenceAfterCheck
			e.Evidence = &copy
		}, wantBlock: "postdates the evaluator check"},
		{name: "expired evidence", mutate: func(e *DispatchGateEvaluation) { e.ExpiresAt = &expiredAt }, wantBlock: "evidence has expired"},
		{name: "contradictory expiry", mutate: func(e *DispatchGateEvaluation) { e.ExpiresAt = &contradictoryExpiry }, wantBlock: "expiry contradicts"},
		{name: "missing rationale", mutate: func(e *DispatchGateEvaluation) { e.Reason = "" }, wantBlock: "no qualification rationale"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gate := ReadDispatchReadiness().Gates[3]
			evaluation := validDispatchGateEvaluationForTest(t, gateUserCapability, now)
			tt.mutate(&evaluation)
			if got := ApplyDispatchGateEvaluation(&gate, evaluation, now); got {
				t.Fatalf("ApplyDispatchGateEvaluation(%s) = true, want false", tt.name)
			}
			if gate.Status != "not_qualified" || gate.Reason == "" || !strings.Contains(strings.ToLower(gate.Reason), tt.wantBlock) {
				t.Errorf("ApplyDispatchGateEvaluation(%s) status/reason = %q/%q, want not_qualified with blocker containing %q", tt.name, gate.Status, gate.Reason, tt.wantBlock)
			}
			if gate.CheckedAt != nil || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" {
				t.Errorf("ApplyDispatchGateEvaluation(%s) retained qualification metadata after rejection: %#v", tt.name, gate)
			}
		})
	}
}

func TestDispatchGateStaleReevaluationRevokesPriorQualification(t *testing.T) {
	now := time.Date(2026, time.November, 2, 16, 0, 0, 0, time.UTC)
	gate := ReadDispatchReadiness().Gates[3]
	if !ApplyDispatchGateEvaluation(&gate, validDispatchGateEvaluationForTest(t, gateUserCapability, now), now) {
		t.Fatal("ApplyDispatchGateEvaluation(valid capability evidence) = false, want true")
	}
	stale := validDispatchGateEvaluationForTest(t, gateUserCapability, now)
	stale.Outcome = DispatchGateEvaluationStale
	stale.Blocker = "the capability receipt is no longer current"
	if ApplyDispatchGateEvaluation(&gate, stale, now) {
		t.Fatal("ApplyDispatchGateEvaluation(stale capability evidence) = true, want false")
	}
	if gate.Status != "not_qualified" || gate.CheckedAt != nil || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" {
		t.Errorf("stale reevaluation left gate qualified or retained qualification metadata: %#v", gate)
	}
	if len(gate.Evidence) != 0 {
		t.Errorf("stale reevaluation retained %d obsolete capability evaluation receipts, want 0", len(gate.Evidence))
	}
	if !strings.Contains(gate.Reason, "stale or expired") || !strings.Contains(gate.Reason, stale.Blocker) {
		t.Errorf("stale reevaluation blocker = %q, want stale classification and evaluator detail %q", gate.Reason, stale.Blocker)
	}
}

func validDispatchGateEvaluationForTest(t *testing.T, gateCode string, checkedAt time.Time) DispatchGateEvaluation {
	t.Helper()
	policy, ok := dispatchGateEvaluationPolicyFor(gateCode)
	if !ok {
		t.Fatalf("dispatchGateEvaluationPolicyFor(%q) did not find test gate", gateCode)
		return DispatchGateEvaluation{}
	}
	evidenceTime := checkedAt.Add(-time.Minute)
	return DispatchGateEvaluation{
		GateCode: gateCode, EvaluatorID: policy.evaluatorID, Outcome: DispatchGateEvaluationQualified,
		Reason: "The synthetic gate-specific evaluator verified its retained receipt.", EvaluatedAt: checkedAt,
		Evidence: &DispatchGateEvidence{
			GateCode: gateCode, Type: policy.evidenceType, Label: "Synthetic qualification receipt",
			Summary: "Synthetic gate-specific retained evidence.", ReceiptID: "receipt_synthetic_1",
			EvidenceSHA256: strings.Repeat("a", 64), CheckedAt: &evidenceTime,
		},
	}
}
