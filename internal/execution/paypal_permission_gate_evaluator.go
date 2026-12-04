package execution

import (
	"context"
	"strings"
	"time"
)

// EvaluateCurrentPayPalPermissionGate resolves the service-owned current
// Sandbox app identity and evaluates only locally retained, history-verified
// receipts. The current ledger has no trusted merchant-role receipt source,
// so this evaluator cannot qualify provider permission.
func (linker *PayPalSandboxIdentityLinker) EvaluateCurrentPayPalPermissionGate(
	ctx context.Context,
	policy FreshnessPolicy,
	now time.Time,
) DispatchGateEvaluation {
	snapshot := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, policy, now)
	return dispatchGateEvaluationFromPayPalPermissionSnapshot(snapshot, now)
}

// ApplyCurrentPayPalPermissionGate applies the current trusted evaluation to
// exactly the provider-permission gate through the in-process six-gate seam.
// It never performs provider I/O or enables provider writes.
func (linker *PayPalSandboxIdentityLinker) ApplyCurrentPayPalPermissionGate(
	ctx context.Context,
	policy FreshnessPolicy,
	now time.Time,
	gate *DispatchGate,
) bool {
	if gate == nil || gate.Code != gateProviderPermission {
		return false
	}
	evaluation := linker.EvaluateCurrentPayPalPermissionGate(ctx, policy, now)
	return ApplyDispatchGateEvaluation(gate, evaluation, now)
}

func dispatchGateEvaluationFromPayPalPermissionSnapshot(
	snapshot PayPalPermissionAssessmentSnapshot,
	now time.Time,
) DispatchGateEvaluation {
	evaluation := DispatchGateEvaluation{
		GateCode:    gateProviderPermission,
		EvaluatorID: EvaluatorID,
		Outcome:     DispatchGateEvaluationUnavailable,
		Reason:      "The trusted provider-permission evaluation is unavailable.",
		Blocker:     "Restore the trusted local account-permission receipt reader before evaluating this gate.",
		EvaluatedAt: now.UTC(),
	}
	assessment := snapshot.Assessment
	if now.IsZero() || assessment.CheckedAt.IsZero() || assessment.CheckedAt.After(now) ||
		assessment.GateCode != ProviderPermissionGateCode || assessment.EvidenceType != ConnectedAccountPermissionEvidenceType ||
		assessment.EvaluatorID != EvaluatorID || !assessment.ReadOnly || assessment.ProviderWritesEnabled ||
		snapshot.GateStatus != "not_qualified" || snapshot.ProviderWritesEnabled || !validFingerprint(assessment.EvidenceSHA256) {
		evaluation.Reason = "The provider-permission snapshot is malformed or contradicts the closed, read-only boundary."
		evaluation.Blocker = "Re-read the current provider-permission evidence using the exact trusted execution-plane contract."
		return evaluation
	}
	evaluation.Reason = assessment.Reason
	evaluation.Blocker = strings.Join(assessment.Blockers, " ")
	if assessment.Outcome != EvidenceSufficient && (evaluation.Reason == "" || evaluation.Blocker == "") {
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The provider-permission evaluator returned incomplete evidence status."
		evaluation.Blocker = "The exact trusted evaluator result must include a concrete blocker."
		return evaluation
	}

	switch assessment.Outcome {
	case EvidenceMissing:
		evaluation.Outcome = DispatchGateEvaluationMissing
	case EvidenceStale:
		evaluation.Outcome = DispatchGateEvaluationStale
	case EvidenceContradictory, EvidenceWrongAccount, EvidenceWrongCredential,
		EvidenceInsufficientScope, EvidencePermissionDenied, EvidenceRevoked:
		evaluation.Outcome = DispatchGateEvaluationContradictory
	case EvidenceSufficient:
		// Even a verified owner-attested receipt is not a qualified gate result.
		// A separate trusted integrator must be approved and connected before
		// this advisory evidence can change dispatch state.
		evaluation.Outcome = DispatchGateEvaluationUnavailable
		evaluation.Reason = "Owner-attested merchant-authority evidence is retained, but no trusted provider-permission gate integrator is qualified."
		evaluation.Blocker = "The receipt records only local owner attestation; PayPal merchant-role evidence and an independently qualified gate consumer are required before dispatch can use it."
	case EvidenceUnavailable:
		evaluation.Outcome = DispatchGateEvaluationUnavailable
	default:
		evaluation.Outcome = DispatchGateEvaluationUnavailable
		evaluation.Reason = "The provider-permission evaluator returned an unsupported outcome."
		evaluation.Blocker = "Re-read the current provider-permission evidence using the exact trusted execution-plane contract."
	}
	return evaluation
}
