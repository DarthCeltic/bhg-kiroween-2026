package execution

import (
	"context"
	"net/http"
	"strings"
	"time"
)

const paypalQualificationEvidenceMaxAge = 24 * time.Hour

const (
	paypalQualificationEvidenceMissing     = "missing"
	paypalQualificationEvidenceStale       = "stale"
	paypalQualificationEvidenceMismatched  = "mismatched"
	paypalQualificationEvidenceUnknown     = "unknown"
	paypalQualificationEvidenceUnavailable = "unavailable"
	paypalQualificationEvidenceCandidate   = "current_candidate"
)

// PayPalQualificationEvidenceBinding is the locally verified context the latest
// Sandbox report must match. Credential fingerprints are hashes, never secrets.
type PayPalQualificationEvidenceBinding struct {
	Build                       PayPalQualificationBuildIdentity
	AccountReference            string
	CredentialFingerprintSHA256 string
	Operation                   string
	IdentityCheckID             string
	ScopeCheckID                string
	InvoiceReadCheckID          string
}

// PayPalQualificationEvidenceAssessment is a redacted, read-only result. A
// candidate is bound to its qualification operation and payload; it cannot be
// reused for a later invoice draft or treated as merchant-role evidence.
type PayPalQualificationEvidenceAssessment struct {
	Status           string
	Reason           string
	RunID            string
	EvidenceSHA256   string
	AccountReference string
	OperationID      string
	PayloadSHA256    string
	UpdatedAt        time.Time
}

// AssessLatestEvidence compares the retained qualification report with the
// current package, linked Sandbox business account, app credential and operation.
// It performs only local receipt, ledger and protected credential reads.
func (q *PayPalSandboxQualification) AssessLatestEvidence(ctx context.Context) PayPalQualificationEvidenceAssessment {
	now := time.Now().UTC()
	if q == nil {
		return unavailableQualificationEvidence(now, "The qualification evidence service is unavailable; the adapter gate stays closed.")
	}
	if q.now != nil {
		now = q.now().UTC()
	}
	preflight, err := q.preflight(ctx)
	if err != nil {
		return unavailableQualificationEvidence(now, "The current build and Sandbox evidence context could not be read; the adapter gate stays closed.")
	}
	if !preflight.readiness.LedgerIntegrityVerified || preflight.readiness.LedgerQuarantined ||
		preflight.client == nil || preflight.client.baseURL != paypalSandboxBaseURL ||
		!preflight.identity.VerifiedAccount || preflight.identity.AccountType != "BUSINESS" ||
		!preflight.scope.InvoiceRead || !preflight.scope.InvoiceManage ||
		!preflight.read.EndpointAccessible || preflight.read.ProbeMatchedExistingInvoice {
		return unavailableQualificationEvidence(now, "Current build, app, merchant, or read-only permission evidence is incomplete; the adapter gate stays closed.")
	}
	binding := PayPalQualificationEvidenceBinding{
		Build:                       preflight.readiness.Build,
		AccountReference:            preflight.identity.AccountReference,
		CredentialFingerprintSHA256: preflight.client.credentialFingerprintValue(),
		Operation:                   paypalQualificationOperation,
		IdentityCheckID:             preflight.identity.CheckID,
		ScopeCheckID:                preflight.scope.CheckID,
		InvoiceReadCheckID:          preflight.read.CheckID,
	}
	runs, err := q.ListRuns(ctx, 20)
	if err != nil {
		return unavailableQualificationEvidence(now, "Saved Sandbox qualification receipts could not be read; the adapter gate stays closed.")
	}
	return AssessPayPalQualificationEvidence(runs, binding, now)
}

// AssessPayPalQualificationEvidence validates the latest retained run against
// its current execution context. It never qualifies the adapter gate.
func AssessPayPalQualificationEvidence(runs PayPalSandboxQualificationRuns, binding PayPalQualificationEvidenceBinding, now time.Time) PayPalQualificationEvidenceAssessment {
	now = now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !runs.ReadOnly {
		return unavailableQualificationEvidence(now, "Qualification history did not confirm read-only access; the adapter gate stays closed.")
	}
	if len(runs.Runs) == 0 {
		return PayPalQualificationEvidenceAssessment{
			Status:    paypalQualificationEvidenceMissing,
			Reason:    "No retained Sandbox qualification report matches this execution; the adapter gate stays closed.",
			UpdatedAt: now,
		}
	}
	if !validQualificationEvidenceBinding(binding) {
		return unavailableQualificationEvidence(now, "The current package, Sandbox account, app, or operation binding is incomplete; the adapter gate stays closed.")
	}
	// Callers normally receive ListRuns' sorted results, but select by the
	// retained report timestamps here as well so an out-of-order slice cannot
	// make us fall back to an older candidate. Integrity is checked across the
	// full list before selection, so no unreadable report is silently skipped.
	var run PayPalSandboxQualificationRunSummary
	for _, candidate := range runs.Runs {
		if !candidate.ReceiptIntegrityVerified || candidate.State == "receipt_integrity_failed" {
			return PayPalQualificationEvidenceAssessment{
				Status: paypalQualificationEvidenceUnknown,
				Reason: "A retained qualification report is unreadable or failed integrity verification; the adapter gate stays closed instead of falling back to an older report.",
				RunID:  candidate.RunID, UpdatedAt: now,
			}
		}
		if qualificationRunInconclusive(candidate) && candidate.UpdatedAt.IsZero() {
			return PayPalQualificationEvidenceAssessment{
				Status: paypalQualificationEvidenceUnknown,
				Reason: "A retained qualification report is incomplete and has no trustworthy ordering timestamp; the adapter gate stays closed.",
				RunID:  candidate.RunID, UpdatedAt: now,
			}
		}
		if run.RunID == "" || candidate.UpdatedAt.After(run.UpdatedAt) ||
			(candidate.UpdatedAt.Equal(run.UpdatedAt) && qualificationRunInconclusive(candidate) && !qualificationRunInconclusive(run)) {
			run = candidate
		}
	}
	assessment := PayPalQualificationEvidenceAssessment{
		RunID: run.RunID, AccountReference: binding.AccountReference, OperationID: run.OperationID,
		PayloadSHA256: run.PayloadSHA256, UpdatedAt: run.UpdatedAt.UTC(),
	}
	if !run.ReceiptIntegrityVerified || run.State == "unknown" || run.State == "incomplete" ||
		run.State == "receipt_integrity_failed" || !run.Finished {
		assessment.Status = paypalQualificationEvidenceUnknown
		assessment.Reason = "The latest qualification report is UNKNOWN or incomplete; reconcile it before another Sandbox operation. The adapter gate stays closed."
		return assessment
	}
	if run.UpdatedAt.IsZero() || run.UpdatedAt.After(now) {
		assessment.Status = paypalQualificationEvidenceMismatched
		assessment.Reason = "The latest qualification report has an invalid timestamp; the adapter gate stays closed."
		return assessment
	}
	if now.Sub(run.UpdatedAt) > paypalQualificationEvidenceMaxAge {
		assessment.Status = paypalQualificationEvidenceStale
		assessment.Reason = "The latest qualification report is more than 24 hours old; refresh and review it before dispatch. The adapter gate stays closed."
		return assessment
	}
	if run.State != "candidate_pass" || !run.ProviderStateChangeAttempted || run.InvoiceAPICalls == 0 ||
		run.NormalDispatchEnabled || run.AdapterGate != "not_qualified" || run.MaxPossibleDrafts != 2 ||
		!operationIDPattern.MatchString(run.OperationID) || !isSHA256Hex(run.PayloadSHA256) ||
		!hasCompleteQualificationObservation(run) ||
		run.CapabilityObservation.OperationID != run.OperationID ||
		run.CapabilityObservation.PayloadSHA256 != run.PayloadSHA256 ||
		!isSHA256Hex(run.CapabilityObservation.EvidenceSHA256) ||
		run.ReceiptReference != "paypal-sandbox-qualification:"+run.RunID ||
		run.CapabilityObservation.ReceiptReference != run.ReceiptReference {
		assessment.Status = paypalQualificationEvidenceMismatched
		assessment.Reason = "The latest report is not a complete bounded candidate for this operation; the adapter gate stays closed."
		return assessment
	}
	if !sameQualificationBuild(run.Build, binding.Build) || run.AccountReference != binding.AccountReference ||
		run.CapabilityObservation.AccountReference != binding.AccountReference ||
		run.CapabilityObservation.Status != paypalQualificationObserved ||
		run.CapabilityObservation.CredentialFingerprintSHA256 != binding.CredentialFingerprintSHA256 ||
		run.CapabilityObservation.Operation != binding.Operation ||
		run.CapabilityObservation.IntegrationMode != paypalQualificationDirectMode ||
		run.CapabilityObservation.IdentityAccountType != "BUSINESS" ||
		run.CapabilityObservation.IdentityCheckID != binding.IdentityCheckID ||
		run.CapabilityObservation.ScopeCheckID != binding.ScopeCheckID ||
		run.CapabilityObservation.InvoiceReadCheckID != binding.InvoiceReadCheckID ||
		run.CapabilityObservation.MerchantRoleEvidence != paypalQualificationRoleMissing ||
		run.CapabilityObservation.MerchantRoleQualified {
		assessment.Status = paypalQualificationEvidenceMismatched
		assessment.Reason = "The latest report belongs to a different build, Sandbox merchant, app, or operation; the adapter gate stays closed."
		return assessment
	}
	assessment.Status = paypalQualificationEvidenceCandidate
	assessment.EvidenceSHA256 = run.CapabilityObservation.EvidenceSHA256
	assessment.Reason = "The report records one exact invoice.draft.create operation and payload for the current build, Sandbox merchant and app. It is operation-scoped only; it is not merchant-role evidence or authority for another draft. The adapter gate stays closed."
	return assessment
}

// hasCompleteQualificationObservation ensures a candidate report contains the
// bounded Create, same-ID readback, idempotency observation, and final search
// that the qualification runner requires before it can report candidate_pass.
// Read-only calls may have one failed transient attempt before their success;
// Create and replay are never retried here.
func hasCompleteQualificationObservation(run PayPalSandboxQualificationRunSummary) bool {
	if len(run.Steps) < 5 || len(run.Steps) > 8 || run.InvoiceAPICalls != len(run.Steps) {
		return false
	}

	type expectedStep struct {
		name          string
		maxAttempts   int
		successStatus int
	}
	expected := [...]expectedStep{
		{name: "initial_exact_search", maxAttempts: 2, successStatus: http.StatusOK},
		{name: "create", maxAttempts: 1, successStatus: http.StatusCreated},
		{name: "exact_readback", maxAttempts: 2, successStatus: http.StatusOK},
		{name: "same_key_idempotency_replay", maxAttempts: 1, successStatus: http.StatusCreated},
		{name: "final_exact_draft_search", maxAttempts: 2, successStatus: http.StatusOK},
	}

	stepIndex := 0
	for _, expectedStep := range expected {
		start := stepIndex
		for stepIndex < len(run.Steps) && run.Steps[stepIndex].Name == expectedStep.name {
			stepIndex++
		}
		attemptCount := stepIndex - start
		if attemptCount == 0 || attemptCount > expectedStep.maxAttempts {
			return false
		}
		for attempt := 0; attempt < attemptCount; attempt++ {
			step := run.Steps[start+attempt]
			if step.Attempts != attempt+1 {
				return false
			}
			if attempt == attemptCount-1 {
				if step.Outcome != "passed" || step.HTTPStatus != expectedStep.successStatus {
					return false
				}
			} else if step.Outcome != "failed" {
				return false
			}
		}

		last := run.Steps[stepIndex-1]
		switch expectedStep.name {
		case "initial_exact_search":
			if last.ResultCount != 0 {
				return false
			}
		case "exact_readback":
			if last.ReadbackMatches == nil || !last.ReadbackMatches.allMatch() {
				return false
			}
		case "same_key_idempotency_replay":
			if last.SameProviderID == nil || !*last.SameProviderID {
				return false
			}
		case "final_exact_draft_search":
			if last.ResultCount != 1 {
				return false
			}
		}
	}

	return stepIndex == len(run.Steps)
}

func qualificationRunInconclusive(run PayPalSandboxQualificationRunSummary) bool {
	return run.State == "unknown" || run.State == "incomplete" || !run.Finished
}

// DispatchGateEvaluation converts the report assessment into a fail-closed
// execution receipt. Even current candidate evidence is insufficient to pass.
func (assessment PayPalQualificationEvidenceAssessment) DispatchGateEvaluation(now time.Time) DispatchGateEvaluation {
	outcome := DispatchGateEvaluationUnavailable
	switch assessment.Status {
	case paypalQualificationEvidenceMissing:
		outcome = DispatchGateEvaluationMissing
	case paypalQualificationEvidenceStale:
		outcome = DispatchGateEvaluationStale
	case paypalQualificationEvidenceMismatched:
		outcome = DispatchGateEvaluationContradictory
	}
	reason := assessment.Reason
	if reason == "" {
		reason = "Qualification evidence could not be trusted; the adapter gate stays closed."
	}
	return DispatchGateEvaluation{
		GateCode: gateAdapterQualified, EvaluatorID: "paypal_adapter_qualification_v1",
		Outcome: outcome, Reason: reason, Blocker: reason, EvaluatedAt: now.UTC(),
	}
}

func validQualificationEvidenceBinding(binding PayPalQualificationEvidenceBinding) bool {
	return binding.Build.Commit != "" && !binding.Build.Modified &&
		isSHA256Hex(binding.Build.ExecutableSHA256) && binding.Build.APIContractVersion > 0 &&
		binding.AccountReference != "" && isSHA256Hex(binding.CredentialFingerprintSHA256) &&
		binding.Operation == paypalQualificationOperation && binding.IdentityCheckID != "" &&
		binding.ScopeCheckID != "" && binding.InvoiceReadCheckID != ""
}

func sameQualificationBuild(run, current PayPalQualificationBuildIdentity) bool {
	return run.Commit == current.Commit && !run.Modified && !current.Modified &&
		strings.EqualFold(run.ExecutableSHA256, current.ExecutableSHA256) &&
		run.APIContractVersion == current.APIContractVersion && run.APIContractVersion > 0
}

func unavailableQualificationEvidence(now time.Time, reason string) PayPalQualificationEvidenceAssessment {
	return PayPalQualificationEvidenceAssessment{Status: paypalQualificationEvidenceUnavailable, Reason: reason, UpdatedAt: now.UTC()}
}
