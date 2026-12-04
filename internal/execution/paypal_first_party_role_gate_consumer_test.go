package execution

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestCurrentPayPalPermissionGateRequiresProviderOriginMerchantRoleEvidence
// exercises the service-owned gate consumer with realistic synthetic ledger
// receipts. A fresh verified owner action is positive local-attestation
// evidence only; it cannot stand in for PayPal-origin merchant-role proof.
func TestCurrentPayPalPermissionGateRequiresProviderOriginMerchantRoleEvidence(t *testing.T) {
	tests := []struct {
		name          string
		recordOwner   bool
		changeAccount bool
		stale         bool
		wantOutcome   Outcome
		wantText      string
	}{
		{
			name:        "provider role receipt absent",
			wantOutcome: EvidenceMissing,
			wantText:    "owner-attested invoice-draft permission receipt is missing",
		},
		{
			name:        "fresh exact owner receipt is not provider role proof",
			recordOwner: true,
			wantOutcome: EvidenceMissing,
			wantText:    "local owner attestation, not paypal merchant-role evidence",
		},
		{
			name:        "stale local owner receipt",
			recordOwner: true,
			stale:       true,
			wantOutcome: EvidenceStale,
			wantText:    "freshness window",
		},
		{
			name:          "receipt for prior account cannot qualify current account",
			recordOwner:   true,
			changeAccount: true,
			wantOutcome:   EvidenceWrongAccount,
			wantText:      "different sandbox merchant",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			ledger, _, linker, target := newPayPalPermissionAssessmentServiceFixture(t)
			policy := testFreshnessPolicy()
			seedPayPalMerchantAuthorityPrerequisites(t, ledger, target, time.Now().UTC().Add(-time.Minute), true)

			var ownerReceipt PayPalMerchantAuthorityReceipt
			if testCase.recordOwner {
				action, err := linker.PreparePayPalMerchantAuthorityAction(ctx, policy)
				if err != nil {
					t.Fatalf("prepare synthetic exact owner action: %v", err)
				}
				ownerReceipt, err = linker.RecordPayPalMerchantAuthority(ctx, action, mintSyntheticMerchantAuthorityProof(t, action), policy)
				if err != nil {
					t.Fatalf("record synthetic exact owner receipt: %v", err)
				}
				if ownerReceipt.AuthoritySource != payPalMerchantAuthoritySource || ownerReceipt.Operation != PermissionInvoiceDraftCreate {
					t.Fatalf("local owner receipt source/operation = %q/%q; want %q/%q", ownerReceipt.AuthoritySource,
						ownerReceipt.Operation, payPalMerchantAuthoritySource, PermissionInvoiceDraftCreate)
				}
			}

			evaluatedAt := time.Now().UTC().Add(time.Second)
			if testCase.stale {
				evaluatedAt = ownerReceipt.CheckedAt.Add(policy.PermissionMaxAge + time.Second)
			}
			if testCase.changeAccount {
				otherAccount := target
				otherAccount.AccountFingerprintSHA256 = strings.Repeat("c", 64)
				if _, err := persistSyntheticPermissionIdentity(ctx, ledger, otherAccount, evaluatedAt.Add(-time.Second)); err != nil {
					t.Fatalf("append identity for new synthetic Sandbox account: %v", err)
				}
			}

			// The normal gate path resolves the current account and consumes only
			// history-verified service-owned receipts. Any client-construction hook
			// would indicate an unintended PayPal client/network path.
			clientHookCalls := 0
			linker.newClient = func() (*paypalClient, string, error) {
				clientHookCalls++
				return nil, "", ErrPayPalCredentialUnavailable
			}
			var historyBefore int
			if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyBefore); err != nil {
				t.Fatalf("count history before read-only gate evaluation: %v", err)
			}

			snapshot := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, policy, evaluatedAt)
			if snapshot.Assessment.Outcome != testCase.wantOutcome || snapshot.GateStatus != payPalPermissionAssessmentGateNotQualified ||
				snapshot.ProviderWritesEnabled || snapshot.Assessment.ProviderWritesEnabled || !snapshot.Assessment.ReadOnly {
				t.Fatalf("current provider permission snapshot = %#v; want %q and a read-only, closed gate", snapshot, testCase.wantOutcome)
			}
			assessmentText := strings.ToLower(snapshot.Assessment.Reason + " " + strings.Join(snapshot.Assessment.Blockers, " "))
			if !strings.Contains(assessmentText, testCase.wantText) {
				t.Fatalf("snapshot explanation = %q; want %q", assessmentText, testCase.wantText)
			}

			readiness := ReadDispatchReadiness()
			gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
			if linker.ApplyCurrentPayPalPermissionGate(ctx, policy, evaluatedAt, gate) || gate.Status != "not_qualified" ||
				gate.CheckedAt != nil || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" || readiness.ProviderWritesEnabled {
				t.Fatalf("first-party provider gate changed without provider role proof: gate=%#v readiness=%#v", gate, readiness)
			}
			if clientHookCalls != 0 {
				t.Fatalf("PayPal client-construction hook called %d times; want zero", clientHookCalls)
			}
			var historyAfter int
			if err := ledger.db.QueryRowContext(ctx, "SELECT count(*) FROM history_events").Scan(&historyAfter); err != nil {
				t.Fatalf("count history after read-only gate evaluation: %v", err)
			}
			if historyAfter != historyBefore {
				t.Fatalf("read-only gate evaluation changed history count from %d to %d", historyBefore, historyAfter)
			}
		})
	}
}

func TestPayPalPermissionGateRejectsWrongCapabilityReceiptClaim(t *testing.T) {
	now := time.Date(2026, time.November, 6, 18, 0, 0, 0, time.UTC)
	target := testTarget()
	evidence := testEvidence(target, now)
	// The current first-party receipt producer is fixed to invoice.draft.create.
	// A synthetic invoice.send claim is unsupported and must never qualify the
	// draft-create provider-permission gate.
	evidence.Permission.Permission = "invoice.send"

	assessment := AssessConnectedAccountInvoicePermission(target, evidence, testFreshnessPolicy(), now)
	if assessment.Outcome != EvidenceContradictory ||
		!strings.Contains(strings.ToLower(assessment.Reason+" "+strings.Join(assessment.Blockers, " ")), "different operation") {
		t.Fatalf("wrong-capability synthetic permission assessment = %#v; want contradictory operation mismatch", assessment)
	}
	evaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(newPayPalPermissionAssessmentSnapshot(assessment, nil), now)
	if evaluation.GateCode != gateProviderPermission || evaluation.Outcome != DispatchGateEvaluationContradictory {
		t.Fatalf("wrong-capability provider gate evaluation = %#v; want exact provider gate contradictory", evaluation)
	}
	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
	if ApplyDispatchGateEvaluation(gate, evaluation, now) || gate.Status != "not_qualified" || readiness.ProviderWritesEnabled {
		t.Fatalf("wrong-capability receipt claim qualified provider gate: gate=%#v readiness=%#v", gate, readiness)
	}
}
