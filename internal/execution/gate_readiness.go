package execution

import "time"

// DispatchGateEvidence is an individual local observation shown beside a
// gate. It is not itself a qualification decision.
type DispatchGateEvidence struct {
	GateCode       string     `json:"gate_code,omitempty"`
	Type           string     `json:"type"`
	Label          string     `json:"label"`
	Summary        string     `json:"summary"`
	ReceiptID      string     `json:"receipt_id"`
	EvidenceSHA256 string     `json:"evidence_sha256"`
	CheckedAt      *time.Time `json:"checked_at,omitempty"`
}

// DispatchGateEvaluationOutcome is the result of one gate's trusted evaluator.
// Observations alone are never sufficient to qualify a gate.
type DispatchGateEvaluationOutcome string

const (
	DispatchGateEvaluationQualified     DispatchGateEvaluationOutcome = "qualified"
	DispatchGateEvaluationMissing       DispatchGateEvaluationOutcome = "missing"
	DispatchGateEvaluationStale         DispatchGateEvaluationOutcome = "stale"
	DispatchGateEvaluationContradictory DispatchGateEvaluationOutcome = "contradictory"
	DispatchGateEvaluationUnavailable   DispatchGateEvaluationOutcome = "unavailable"
)

// DispatchGateEvaluatorUserCapability identifies the sole trusted evaluator
// currently connected to the read-only readiness surface.
const DispatchGateEvaluatorUserCapability = "bhg_user_capability_v1"

// DispatchGateEvaluation is a gate-specific result from a trusted evaluator.
// EvaluatedAt describes the current evaluation; Evidence is the immutable
// receipt it checked. ExpiresAt may be omitted for a read-only status view
// whose state is re-read on every request. Persisted qualified receipts have a
// stricter contract: they require an explicit expiry and must be re-evaluated
// after that expiry before dispatch can consume them.
type DispatchGateEvaluation struct {
	GateCode    string
	EvaluatorID string
	Outcome     DispatchGateEvaluationOutcome
	Reason      string
	Blocker     string
	EvaluatedAt time.Time
	ExpiresAt   *time.Time
	Evidence    *DispatchGateEvidence
}

type dispatchGateEvaluationPolicy struct {
	evaluatorID  string
	evidenceType string
}

// ApplyDispatchGateEvaluation applies one independent evaluation to its exact
// gate. Invalid, absent, stale, contradictory, or cross-gate results keep the
// gate closed with a concrete blocker. This is an in-process helper only: no
// HTTP route or user-supplied payload may submit a DispatchGateEvaluation.
// Callers must build results only from the corresponding trusted evaluator.
func ApplyDispatchGateEvaluation(gate *DispatchGate, evaluation DispatchGateEvaluation, now time.Time) bool {
	if gate == nil {
		return false
	}
	gate.Status = "not_qualified"
	gate.EvidenceSummary = ""
	gate.EvidenceSHA256 = ""
	gate.CheckedAt = nil

	policy, ok := dispatchGateEvaluationPolicyFor(gate.Code)
	if !ok {
		gate.Reason = "No independent qualification policy is defined for this gate; it remains not qualified."
		return false
	}
	retained := gate.Evidence[:0]
	for _, item := range gate.Evidence {
		if item.GateCode == gate.Code && item.Type == policy.evidenceType {
			continue
		}
		retained = append(retained, item)
	}
	gate.Evidence = retained
	block := func(reason string) bool {
		gate.Reason = reason
		return false
	}
	if evaluation.GateCode != gate.Code {
		return block("The evaluator result is bound to a different gate; this gate remains not qualified.")
	}
	if evaluation.EvaluatorID != policy.evaluatorID {
		return block("The expected gate-specific trusted evaluator is missing or mismatched.")
	}
	switch evaluation.Outcome {
	case DispatchGateEvaluationMissing:
		return block(gateEvaluationBlocker(evaluation.Blocker, "Gate-specific qualification evidence is missing."))
	case DispatchGateEvaluationStale:
		return block(gateEvaluationBlocker(evaluation.Blocker, "Gate-specific qualification evidence is stale or expired."))
	case DispatchGateEvaluationContradictory:
		return block(gateEvaluationBlocker(evaluation.Blocker, "Gate-specific qualification evidence is contradictory."))
	case DispatchGateEvaluationUnavailable:
		return block(gateEvaluationBlocker(evaluation.Blocker, "The gate-specific trusted evaluator is unavailable."))
	case DispatchGateEvaluationQualified:
	default:
		return block("The gate-specific evaluator returned an unsupported outcome; the gate remains not qualified.")
	}
	if evaluation.Reason == "" {
		return block("The gate-specific evaluator supplied no qualification rationale.")
	}
	if now.IsZero() || evaluation.EvaluatedAt.IsZero() || evaluation.EvaluatedAt.After(now) {
		return block("The gate evaluation timestamp is missing or from the future.")
	}
	if evaluation.ExpiresAt != nil && evaluation.ExpiresAt.Before(evaluation.EvaluatedAt) {
		return block("The gate evaluation expiry contradicts its evaluation time.")
	}
	if evaluation.ExpiresAt != nil && !now.Before(*evaluation.ExpiresAt) {
		return block("The gate-specific qualification evidence has expired.")
	}
	if evaluation.Evidence == nil {
		return block("The gate-specific evaluator returned no retained evidence receipt.")
	}
	evidence := *evaluation.Evidence
	if evidence.GateCode != gate.Code || evidence.Type != policy.evidenceType {
		return block("The retained evidence is not bound to this gate's required evidence type.")
	}
	if evidence.Label == "" || evidence.Summary == "" || evidence.ReceiptID == "" || !isSHA256Hex(evidence.EvidenceSHA256) {
		return block("The retained gate evidence is incomplete or has an invalid digest.")
	}
	if evidence.CheckedAt == nil || evidence.CheckedAt.IsZero() || evidence.CheckedAt.After(now) {
		return block("The retained gate evidence timestamp is missing or from the future.")
	}
	if evidence.CheckedAt.After(evaluation.EvaluatedAt) {
		return block("The retained gate evidence postdates the evaluator check and is contradictory.")
	}
	checkedAt := evaluation.EvaluatedAt.UTC()
	evidence.CheckedAt = timePointer(evidence.CheckedAt.UTC())
	gate.Status = "qualified"
	gate.Reason = evaluation.Reason
	gate.EvidenceSummary = evidence.Summary
	gate.EvidenceSHA256 = evidence.EvidenceSHA256
	gate.CheckedAt = &checkedAt
	gate.Evidence = append(gate.Evidence, evidence)
	return true
}

func dispatchGateEvaluationPolicyFor(gateCode string) (dispatchGateEvaluationPolicy, bool) {
	switch gateCode {
	case gateAdapterQualified:
		return dispatchGateEvaluationPolicy{evaluatorID: "paypal_adapter_qualification_v1", evidenceType: "paypal_sandbox_adapter_qualification"}, true
	case gateProviderPermission:
		return dispatchGateEvaluationPolicy{evaluatorID: "paypal_account_permission_v1", evidenceType: "paypal_connected_account_permission"}, true
	case gateApproverAuthority:
		return dispatchGateEvaluationPolicy{evaluatorID: "bhg_verified_owner_action_approver_v1", evidenceType: "bhg_verified_owner_action_approver"}, true
	case gateUserCapability:
		return dispatchGateEvaluationPolicy{evaluatorID: DispatchGateEvaluatorUserCapability, evidenceType: "bhg_user_capability"}, true
	case gateExactActionApproved:
		return dispatchGateEvaluationPolicy{evaluatorID: "bhg_exact_action_approval_v1", evidenceType: "bhg_exact_action_approval"}, true
	case gateDurableReconciliation:
		return dispatchGateEvaluationPolicy{evaluatorID: "bhg_durable_reconciliation_v1", evidenceType: "bhg_durable_reconciliation"}, true
	default:
		return dispatchGateEvaluationPolicy{}, false
	}
}

func gateEvaluationBlocker(reason, fallback string) string {
	if reason != "" {
		return fallback + " " + reason
	}
	return fallback
}

func timePointer(value time.Time) *time.Time {
	return &value
}

// DispatchGate reports one independent prerequisite for an invoice draft
// provider operation. It is a status view only; it cannot open a gate.
type DispatchGate struct {
	Code             string                 `json:"code"`
	Label            string                 `json:"label"`
	Status           string                 `json:"status"`
	Reason           string                 `json:"reason"`
	NextActionOwner  string                 `json:"next_action_owner"`
	NextAction       string                 `json:"next_action"`
	ActionTargetID   string                 `json:"action_target_id,omitempty"`
	ActionTargetText string                 `json:"action_target_text,omitempty"`
	EvidenceSummary  string                 `json:"evidence_summary,omitempty"`
	EvidenceSHA256   string                 `json:"evidence_sha256,omitempty"`
	CheckedAt        *time.Time             `json:"checked_at,omitempty"`
	Evidence         []DispatchGateEvidence `json:"evidence,omitempty"`
}

// DispatchReadiness is the execution plane's current public capability
// boundary. It starts closed; runtime evidence may qualify an individual gate,
// but provider writes stay disabled until every required gate is qualified.
type DispatchReadiness struct {
	Operation                  string         `json:"operation"`
	Environment                string         `json:"environment"`
	ProviderWritesEnabled      bool           `json:"provider_writes_enabled"`
	TrustedEvaluatorsConnected bool           `json:"trusted_evaluators_connected"`
	Gates                      []DispatchGate `json:"gates"`
}

// ReadDispatchReadiness returns explicit blockers for the six required gates.
// It reads no credentials and performs no provider or ledger operation.
func ReadDispatchReadiness() DispatchReadiness {
	return DispatchReadiness{
		Operation:                  "invoice.draft.create",
		Environment:                "sandbox",
		ProviderWritesEnabled:      false,
		TrustedEvaluatorsConnected: false,
		Gates: []DispatchGate{
			{
				Code:            gateAdapterQualified,
				Label:           "Sandbox adapter qualification",
				Status:          "not_qualified",
				Reason:          "Live request-ID, duplicate-number, exact-search, and readback behavior has not been qualified.",
				NextActionOwner: "engineering",
				NextAction:      "Build and retain a bounded Sandbox qualification report for request-ID behavior, duplicate invoice numbers, exact search filters, and readback.",
			},
			{
				Code:             gateProviderPermission,
				Label:            "Connected account permission",
				Status:           "not_qualified",
				Reason:           "App OAuth scopes do not verify the connected merchant identity or account-level authority.",
				NextActionOwner:  "owner",
				NextAction:       "Complete the consented Sandbox account-identity check, then provide account-level role evidence. The identity receipt alone cannot qualify this gate.",
				ActionTargetID:   "paypal-identity-title",
				ActionTargetText: "Open account identity check",
			},
			{
				Code:            gateApproverAuthority,
				Label:           "BHG owner as exact-draft approver",
				Status:          "not_qualified",
				Reason:          "Fresh owner verification has not established BHG approver authority for a selected exact draft; it does not establish PayPal seller or merchant-role authority.",
				NextActionOwner: "owner",
				NextAction:      "Complete fresh owner verification for the exact reviewed draft after its independent prerequisites qualify; PayPal seller/app permission remains separate.",
			},
			{
				Code:            gateUserCapability,
				Label:           "User capability grant",
				Status:          "not_qualified",
				Reason:          "No BHG capability grant for this operation is active.",
				NextActionOwner: "engineering",
				NextAction:      "Connect the execution-plane local evaluator to an account-bound invoice.draft.create grant with explicit revocation and retained consent evidence.",
			},
			{
				Code:            gateExactActionApproved,
				Label:           "Exact action approval",
				Status:          "not_qualified",
				Reason:          "The exact-draft owner approval route now records durable proof, but this system-level readiness view has no selected operation to evaluate, and installed owner-path acceptance is not qualified.",
				NextActionOwner: "engineering",
				NextAction:      "Review a specific operation's current owner-proof and execution status; the execution boundary must recheck account, recipient, environment, payload, source versions, policy, expiry, and revocation. Keep provider writes disabled until the other required gates also pass.",
			},
			{
				Code:            gateDurableReconciliation,
				Label:           "Durable reconciliation readiness",
				Status:          "not_qualified",
				Reason:          "Trusted durable-reconciliation evaluation and owner-authorized quarantine release are absent; restore and live reconciliation remain unqualified.",
				NextActionOwner: "engineering",
				NextAction:      "Specify and qualify owner-authorized quarantine handling, startup recovery, and read-only reconciliation. Restore remains unsupported until separately qualified.",
			},
		},
	}
}
