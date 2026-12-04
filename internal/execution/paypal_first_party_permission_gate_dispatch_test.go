package execution

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestUnprovenPayPalCapabilityCannotEnterExactSixGateDraftPath ties the
// fail-closed first-party permission evaluation to the durable draft entry
// boundary. The local owner receipt and exact draft approval are synthetic;
// neither is provider-origin merchant-role evidence.
func TestUnprovenPayPalCapabilityCannotEnterExactSixGateDraftPath(t *testing.T) {
	tests := []struct {
		name                      string
		addAmbiguousProviderClaim bool
		revokeLocalOwnerReceipt   bool
	}{
		{name: "provider-origin capability missing"},
		{name: "unrecognized provider-origin capability claim", addAmbiguousProviderClaim: true},
		{name: "revoked local owner receipt is not provider-role proof", revokeLocalOwnerReceipt: true},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
			if reserved.OperationID == "" || approval.ApprovalID == "" {
				t.Fatal("synthetic exact draft reservation/approval is incomplete")
			}

			credentialFingerprint := paypalCredentialFingerprint(syntheticPayPalClientID)
			target := Target{
				Environment: SandboxEnvironment, CredentialFingerprintSHA256: credentialFingerprint,
				AccountFingerprintSHA256: payPalAccountFingerprint("synthetic-linked-merchant", credentialFingerprint),
			}
			seedPayPalMerchantAuthorityPrerequisites(t, ledger, target, time.Now().UTC().Add(-time.Minute), true)
			credentialProvider := newSyntheticPayPalCredentialProvider()
			linker, err := NewPayPalSandboxIdentityLinkerWithCredentialProviderAt(
				ledger, syntheticPayPalOwnerID, credentialProvider, syntheticPayPalRedirect,
			)
			if err != nil {
				t.Fatalf("construct synthetic current-account linker: %v", err)
			}
			action, err := linker.PreparePayPalMerchantAuthorityAction(ctx, testFreshnessPolicy())
			if err != nil {
				t.Fatalf("prepare synthetic exact local-owner action: %v", err)
			}
			ownerReceipt, err := linker.RecordPayPalMerchantAuthority(
				ctx, action, mintSyntheticMerchantAuthorityProof(t, action), testFreshnessPolicy(),
			)
			if err != nil {
				t.Fatalf("record synthetic local-owner receipt: %v", err)
			}
			if ownerReceipt.AuthoritySource != payPalMerchantAuthoritySource ||
				ownerReceipt.Operation != PermissionInvoiceDraftCreate {
				t.Fatalf("local owner receipt = source %q operation %q; want owner-attested draft scope",
					ownerReceipt.AuthoritySource, ownerReceipt.Operation)
			}
			now := ownerReceipt.CheckedAt.Add(time.Second)
			if testCase.revokeLocalOwnerReceipt {
				revocationAction, err := linker.PreparePayPalMerchantAuthorityRevocationAction(ctx, ownerReceipt.Reference.ReceiptID)
				if err != nil {
					t.Fatalf("prepare synthetic exact local-owner revocation: %v", err)
				}
				if _, err := linker.RevokePayPalMerchantAuthority(ctx, revocationAction,
					mintSyntheticMerchantAuthorityProof(t, revocationAction)); err != nil {
					t.Fatalf("append synthetic exact local-owner revocation: %v", err)
				}
				now = time.Now().UTC().Add(time.Second)
			}

			clientHookCalls := 0
			linker.newClient = func() (*paypalClient, string, error) {
				clientHookCalls++
				return nil, "", ErrPayPalCredentialUnavailable
			}
			snapshot := linker.AssessCurrentPayPalConnectedAccountPermission(ctx, testFreshnessPolicy(), now)
			wantAssessmentOutcome := EvidenceMissing
			wantGateOutcome := DispatchGateEvaluationMissing
			if testCase.revokeLocalOwnerReceipt {
				wantAssessmentOutcome = EvidenceRevoked
				wantGateOutcome = DispatchGateEvaluationContradictory
			}
			if snapshot.Assessment.Outcome != wantAssessmentOutcome || snapshot.GateStatus != payPalPermissionAssessmentGateNotQualified ||
				snapshot.Assessment.ProviderWritesEnabled || snapshot.ProviderWritesEnabled || !snapshot.Assessment.ReadOnly {
				t.Fatalf("current first-party snapshot = %#v; want %q provider-origin role evidence state, read-only and closed",
					snapshot, wantAssessmentOutcome)
			}
			assessmentText := strings.ToLower(snapshot.Assessment.Reason + " " + strings.Join(snapshot.Assessment.Blockers, " "))
			if testCase.revokeLocalOwnerReceipt {
				if !strings.Contains(assessmentText, "revoked") {
					t.Fatalf("revoked owner receipt explanation = %q; want explicit revoked state", assessmentText)
				}
			} else if !strings.Contains(assessmentText, "local owner attestation") ||
				!strings.Contains(assessmentText, "paypal merchant-role evidence") {
				t.Fatalf("owner receipt explanation = %q; want the owner/provider distinction", assessmentText)
			}

			providerEvaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(snapshot, now)
			if providerEvaluation.GateCode != gateProviderPermission ||
				providerEvaluation.Outcome != wantGateOutcome {
				t.Fatalf("provider gate result = %#v; want %q provider-permission evidence", providerEvaluation, wantGateOutcome)
			}
			readiness := ReadDispatchReadiness()
			if readiness.Operation != PermissionInvoiceDraftCreate || readiness.Environment != SandboxEnvironment ||
				readiness.ProviderWritesEnabled || len(readiness.Gates) != 6 {
				t.Fatalf("exact draft readiness = %#v; want six closed Sandbox invoice-draft gates", readiness)
			}
			gate := dispatchGateForTest(t, &readiness, gateProviderPermission)
			if ApplyDispatchGateEvaluation(gate, providerEvaluation, now) || gate.Status != "not_qualified" ||
				gate.CheckedAt != nil || gate.EvidenceSHA256 != "" {
				t.Fatalf("missing provider evidence changed the gate: %#v", gate)
			}
			for _, current := range readiness.Gates {
				if current.Status != "not_qualified" {
					t.Fatalf("synthetic evidence qualified six-gate prerequisite %q: %#v", current.Code, current)
				}
			}

			if testCase.addAmbiguousProviderClaim {
				// A renderer/test claim naming a hypothetical PayPal role endpoint has
				// no trusted producer contract and is contradictory, not sufficient.
				ambiguous := testEvidence(target, now)
				ambiguous.Permission.AuthoritySource = "paypal_account_role_api_v1"
				assessment := AssessConnectedAccountInvoicePermission(target, ambiguous, testFreshnessPolicy(), now)
				if assessment.Outcome != EvidenceContradictory {
					t.Fatalf("unrecognized provider-origin claim outcome = %q; want contradictory", assessment.Outcome)
				}
				evaluation := dispatchGateEvaluationFromPayPalPermissionSnapshot(
					newPayPalPermissionAssessmentSnapshot(assessment, nil), now,
				)
				if evaluation.GateCode != gateProviderPermission || evaluation.Outcome != DispatchGateEvaluationContradictory {
					t.Fatalf("ambiguous provider-origin claim gate result = %#v; want contradictory provider gate", evaluation)
				}
				ambiguousReadiness := ReadDispatchReadiness()
				ambiguousGate := dispatchGateForTest(t, &ambiguousReadiness, gateProviderPermission)
				if ApplyDispatchGateEvaluation(ambiguousGate, evaluation, now) || ambiguousGate.Status != "not_qualified" ||
					ambiguousGate.EvidenceSummary != "" || ambiguousGate.EvidenceSHA256 != "" {
					t.Fatalf("ambiguous provider claim changed the gate: %#v", ambiguousGate)
				}
			}

			// The test fixture began with synthetic passes for independent gates;
			// remove only provider_permission to model the result above. The exact
			// owner approval stays durable, but entry must stop before adapter entry.
			if _, err := ledger.db.ExecContext(ctx, `DELETE FROM operation_gate_state WHERE operation_id=? AND gate_code=?`,
				reserved.OperationID, gateProviderPermission); err != nil {
				t.Fatalf("remove untrusted synthetic provider gate state: %v", err)
			}
			var passingGates int
			if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM operation_gate_state WHERE operation_id=? AND gate_status='passed'`,
				reserved.OperationID).Scan(&passingGates); err != nil || passingGates != len(requiredDispatchGates)-1 {
				t.Fatalf("persisted gate count = %d, %v; want exactly five of six gates", passingGates, err)
			}
			creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
			if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
				t.Fatalf("dispatchDraft without provider-origin capability evidence = %v; want ErrDraftNotReady", err)
			}
			if creator.calls != 0 || creator.readbackCalls != 0 || creator.searchCalls != 0 {
				t.Fatalf("fake PayPal adapter was entered: create=%d readback=%d search=%d; want zero", creator.calls, creator.readbackCalls, creator.searchCalls)
			}
			var attempts int
			if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts WHERE operation_id=?`,
				reserved.OperationID).Scan(&attempts); err != nil || attempts != 0 {
				t.Fatalf("provider attempt count = %d, %v; want zero", attempts, err)
			}
			var authorization, execution string
			if err := ledger.db.QueryRowContext(ctx, `SELECT authorization_status, execution_status FROM operations WHERE operation_id=?`,
				reserved.OperationID).Scan(&authorization, &execution); err != nil || authorization != "approved" || execution != "pending" {
				t.Fatalf("operation after denied entry = %s/%s, %v; want approved/pending", authorization, execution, err)
			}
			if clientHookCalls != 0 {
				t.Fatalf("PayPal client-construction hook called %d times; want zero", clientHookCalls)
			}
		})
	}
}
