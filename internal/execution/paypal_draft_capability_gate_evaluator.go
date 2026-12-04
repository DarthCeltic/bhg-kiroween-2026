package execution

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"
)

var payPalDraftCapabilityGrantIDPattern = regexp.MustCompile(`^cap_[a-f0-9]{32}$`)

// ApplyCurrentDraftCapabilityGate evaluates only the BHG-local capability
// gate from the service-owned, history-verified current grant. It reads no
// provider endpoint and cannot qualify the other five gates or enable writes.
func (linker *PayPalSandboxIdentityLinker) ApplyCurrentDraftCapabilityGate(
	ctx context.Context, now time.Time, gate *DispatchGate,
) bool {
	if gate == nil || gate.Code != gateUserCapability {
		return false
	}
	return ApplyDispatchGateEvaluation(gate, linker.EvaluateCurrentDraftCapabilityGate(ctx, now), now)
}

// EvaluateCurrentDraftCapabilityGate resolves the account-bound local grant
// inside the execution plane, then reads it again before returning an active
// result. A changed account, grant, revocation, or receipt digest fails closed.
func (linker *PayPalSandboxIdentityLinker) EvaluateCurrentDraftCapabilityGate(
	ctx context.Context, now time.Time,
) DispatchGateEvaluation {
	evaluation := DispatchGateEvaluation{
		GateCode: gateUserCapability, EvaluatorID: DispatchGateEvaluatorUserCapability,
		Outcome:     DispatchGateEvaluationUnavailable,
		Reason:      "The current local draft-capability grant could not be verified.",
		Blocker:     "Restore the trusted execution ledger and linked Sandbox identity before reviewing local capability.",
		EvaluatedAt: now.UTC(),
	}
	if now.IsZero() || ctx == nil {
		return evaluation
	}
	first, err := linker.CurrentDraftCapability(ctx)
	if err != nil {
		return draftCapabilityGateReadFailure(evaluation, err)
	}
	if !first.Configured || !first.LinkedAccount || !first.Active {
		evaluation.Outcome = DispatchGateEvaluationMissing
		evaluation.Reason = "No active BHG-local invoice-draft capability grant exists for the current linked Sandbox account."
		evaluation.Blocker = "Review and grant this exact local capability for the current Sandbox account before a draft action."
		if first.GrantID != "" && first.RevokedAt != nil {
			evaluation.Outcome = DispatchGateEvaluationStale
			evaluation.Reason = "The retained BHG-local draft-capability grant was revoked."
			evaluation.Blocker = "Obtain a new explicit local capability grant for the current linked Sandbox account."
		}
		return evaluation
	}
	if !validCurrentDraftCapabilityGateStatus(first, now) {
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The current local draft-capability status is incomplete or contradicts its account and grant receipt."
		evaluation.Blocker = "Re-read the exact current grant and its verified identity/history before relying on capability."
		return evaluation
	}
	second, err := linker.CurrentDraftCapability(ctx)
	if err != nil {
		return draftCapabilityGateReadFailure(evaluation, err)
	}
	if !validCurrentDraftCapabilityGateStatus(second, now) || !sameCurrentDraftCapabilityGateStatus(first, second) {
		evaluation.Outcome = DispatchGateEvaluationStale
		evaluation.Reason = "The local draft-capability grant or linked account changed during evaluation."
		evaluation.Blocker = "Refresh the current linked account and obtain a new exact local capability readback."
		return evaluation
	}

	evaluation.Outcome = DispatchGateEvaluationQualified
	evaluation.Reason = "A history-verified BHG-local grant is active for invoice.draft.create on the current linked Sandbox account; PayPal permission and the other gates remain independent."
	evaluation.Blocker = "This local capability alone does not authorize provider dispatch."
	evaluation.Evidence = &DispatchGateEvidence{
		GateCode: gateUserCapability, Type: "bhg_user_capability", Label: "Local BHG capability grant",
		Summary:   fmt.Sprintf("Exact local invoice-draft capability grant for Sandbox account %s; provider permission remains separate.", first.AccountReference),
		ReceiptID: first.GrantID, EvidenceSHA256: first.EvidenceSHA256,
		CheckedAt: timePointer(first.GrantedAt.UTC()),
	}
	return evaluation
}

func validCurrentDraftCapabilityGateStatus(status PayPalDraftCapabilityStatus, now time.Time) bool {
	return status.Configured && status.LinkedAccount && status.Active &&
		status.Capability == paypalDraftCapability && status.Environment == SandboxEnvironment &&
		payPalDraftCapabilityGrantIDPattern.MatchString(status.GrantID) &&
		isPayPalAccountReference(status.AccountReference) &&
		payPalIdentityCheckIDPattern.MatchString(status.IdentityCheckID) &&
		isSHA256Hex(status.EvidenceSHA256) && status.GrantedAt != nil &&
		!status.GrantedAt.IsZero() && !status.GrantedAt.After(now) && status.RevokedAt == nil
}

func sameCurrentDraftCapabilityGateStatus(first, second PayPalDraftCapabilityStatus) bool {
	return first.GrantID == second.GrantID && first.AccountReference == second.AccountReference &&
		first.IdentityCheckID == second.IdentityCheckID && first.EvidenceSHA256 == second.EvidenceSHA256 &&
		first.Capability == second.Capability && first.Environment == second.Environment &&
		first.GrantedAt != nil && second.GrantedAt != nil && first.GrantedAt.Equal(*second.GrantedAt) &&
		first.RevokedAt == nil && second.RevokedAt == nil && first.Active && second.Active
}

func draftCapabilityGateReadFailure(evaluation DispatchGateEvaluation, err error) DispatchGateEvaluation {
	if errors.Is(err, ErrExecutionReceiptIntegrity) {
		evaluation.Outcome = DispatchGateEvaluationContradictory
		evaluation.Reason = "The local capability or its retained history failed integrity verification."
		evaluation.Blocker = "Inspect and recover the exact execution ledger before relying on any local grant."
	}
	return evaluation
}
