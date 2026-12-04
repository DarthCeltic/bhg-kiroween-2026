package execution

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestExactActionApprovalGateUsesVerifiedOperationBoundEnvelopeOnly(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	now := time.Now().UTC()
	readiness := ReadDispatchReadiness()
	gate := dispatchGateForTest(t, &readiness, gateExactActionApproved)

	if !ledger.ApplyExactActionApprovalGate(ctx, reserved.OperationID, now, gate) {
		t.Fatalf("ApplyExactActionApprovalGate(%q) = false, want current exact owner proof", reserved.OperationID)
	}
	if gate.Status != "qualified" || gate.Code != gateExactActionApproved || gate.EvidenceSHA256 == "" ||
		gate.EvidenceSummary == "" || gate.CheckedAt == nil || len(gate.Evidence) != 1 {
		t.Fatalf("exact-action gate = %#v, want one exact verified owner-proof receipt", gate)
	}
	evidence := gate.Evidence[0]
	if evidence.GateCode != gateExactActionApproved || evidence.Type != "bhg_exact_action_approval" ||
		evidence.ReceiptID != approval.ApprovalID || evidence.EvidenceSHA256 != gate.EvidenceSHA256 ||
		evidence.CheckedAt == nil || !strings.Contains(evidence.Summary, reserved.OperationID) {
		t.Fatalf("exact-action evidence = %#v, want operation-bound existing owner-proof envelope", evidence)
	}

	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin expected envelope read: %v", err)
	}
	stored, found, tombstoned, err := loadLatestApprovalForOperation(ctx, tx, reserved.OperationID)
	if err != nil || !found || tombstoned {
		_ = tx.Rollback()
		t.Fatalf("read retained operation approval = found %t tombstoned %t err %v", found, tombstoned, err)
	}
	expectedDigest, err := hashApprovalEnvelope(stored)
	_ = tx.Rollback()
	if err != nil || evidence.EvidenceSHA256 != expectedDigest {
		t.Fatalf("gate evidence digest = %q, expected existing approval envelope digest %q (err %v)", evidence.EvidenceSHA256, expectedDigest, err)
	}

	for _, candidate := range readiness.Gates {
		if candidate.Code != gateExactActionApproved && candidate.Status != "not_qualified" {
			t.Errorf("exact-action evidence qualified independent gate %q: %#v", candidate.Code, candidate)
		}
	}
	if readiness.ProviderWritesEnabled || readiness.TrustedEvaluatorsConnected {
		t.Errorf("one operation approval enabled aggregate dispatch: %#v", readiness)
	}
	var attempts int
	if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count provider attempts: %v", err)
	}
	if attempts != 0 {
		t.Errorf("exact-action gate evaluation created %d execution attempts, want zero", attempts)
	}
}

func TestExactActionApprovalGateFailsClosedForMissingStaleRevokedConsumedAndMismatchedProof(t *testing.T) {
	tests := []struct {
		name       string
		prepare    func(*testing.T) (*Ledger, string, time.Time)
		wantStatus DispatchGateEvaluationOutcome
		wantText   string
	}{
		{
			name: "missing approval",
			prepare: func(t *testing.T) (*Ledger, string, time.Time) {
				ledger, operationID := reserveSyntheticDraftWithoutApproval(t)
				return ledger, operationID, time.Now().UTC()
			},
			wantStatus: DispatchGateEvaluationMissing,
			wantText:   "no retained exact-action owner approval",
		},
		{
			name: "expired approval",
			prepare: func(t *testing.T) (*Ledger, string, time.Time) {
				ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
				return ledger, reserved.OperationID, approval.ExpiresAt.Add(time.Second)
			},
			wantStatus: DispatchGateEvaluationStale,
			wantText:   "expiry",
		},
		{
			name: "source amendment makes approval stale",
			prepare: func(t *testing.T) (*Ledger, string, time.Time) {
				ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
				if _, err := ledger.ImportSyntheticSessionSource(context.Background(), makeSyntheticSessionSource("src_pending_after_exact_gate"), "pending", true); err != nil {
					t.Fatalf("import matching unresolved source: %v", err)
				}
				return ledger, reserved.OperationID, time.Now().UTC()
			},
			wantStatus: DispatchGateEvaluationStale,
			wantText:   "matching",
		},
		{
			name: "revoked approval",
			prepare: func(t *testing.T) (*Ledger, string, time.Time) {
				ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
				if _, err := ledger.db.Exec(`UPDATE operations SET authorization_status='revoked', execution_status='blocked' WHERE operation_id=?`, reserved.OperationID); err != nil {
					t.Fatalf("revoke synthetic approval: %v", err)
				}
				return ledger, reserved.OperationID, time.Now().UTC()
			},
			wantStatus: DispatchGateEvaluationContradictory,
			wantText:   "revoked",
		},
		{
			name: "consumed approval cannot replay",
			prepare: func(t *testing.T) (*Ledger, string, time.Time) {
				ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
				if _, err := ledger.db.Exec(`UPDATE operations SET authorization_status='consumed' WHERE operation_id=?`, reserved.OperationID); err != nil {
					t.Fatalf("mark synthetic approval consumed: %v", err)
				}
				return ledger, reserved.OperationID, time.Now().UTC()
			},
			wantStatus: DispatchGateEvaluationContradictory,
			wantText:   "consumed",
		},
		{
			name: "mismatched owner proof",
			prepare: func(t *testing.T) (*Ledger, string, time.Time) {
				ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
				if _, err := ledger.db.Exec(`DROP TRIGGER approval_owner_action_proofs_no_update`); err != nil {
					t.Fatalf("drop append-only trigger in isolated tamper fixture: %v", err)
				}
				if _, err := ledger.db.Exec(`UPDATE approval_owner_action_proofs SET action_sha256=? WHERE approval_id=?`, strings.Repeat("b", 64), approval.ApprovalID); err != nil {
					t.Fatalf("tamper synthetic owner proof: %v", err)
				}
				return ledger, reserved.OperationID, time.Now().UTC()
			},
			wantStatus: DispatchGateEvaluationContradictory,
			wantText:   "different action",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ledger, operationID, now := testCase.prepare(t)
			evaluation := ledger.evaluateExactActionApprovalGate(context.Background(), operationID, now)
			if evaluation.GateCode != gateExactActionApproved || evaluation.EvaluatorID != "bhg_exact_action_approval_v1" || evaluation.Outcome != testCase.wantStatus {
				t.Fatalf("exact-action evaluation = %#v, want %s", evaluation, testCase.wantStatus)
			}
			if !strings.Contains(strings.ToLower(evaluation.Blocker+" "+evaluation.Reason), strings.ToLower(testCase.wantText)) {
				t.Errorf("evaluation reason/blocker = %q / %q, want %q", evaluation.Reason, evaluation.Blocker, testCase.wantText)
			}
			gate := dispatchGateForTest(t, nil, gateExactActionApproved)
			if ApplyDispatchGateEvaluation(gate, evaluation, now) || gate.Status != "not_qualified" || gate.CheckedAt != nil || gate.EvidenceSHA256 != "" {
				t.Errorf("non-current exact-action evidence qualified gate: %#v", gate)
			}
		})
	}
}

func TestExactActionApprovalGateDoesNotTrustRendererGateClaimsOrCrossOperationApproval(t *testing.T) {
	ctx := context.Background()
	ledger, first, _ := prepareApprovedSyntheticDraft(t)
	secondOperationID := reserveSyntheticDraftWithoutApprovalOnLedger(t, ledger, "op_eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee")
	now := time.Now().UTC()
	gate := DispatchGate{
		Code: gateExactActionApproved, Status: "qualified", Reason: "renderer claim",
		EvidenceSummary: "untrusted", EvidenceSHA256: strings.Repeat("f", 64),
		CheckedAt: timePtrForTest(now), Evidence: []DispatchGateEvidence{{Type: "renderer-claim", ReceiptID: "forged"}},
	}
	if ledger.ApplyExactActionApprovalGate(ctx, secondOperationID, now, &gate) {
		t.Fatal("ApplyExactActionApprovalGate(other operation) = true, want false without that operation's own proof")
	}
	if gate.Status != "not_qualified" || gate.EvidenceSummary != "" || gate.EvidenceSHA256 != "" || gate.CheckedAt != nil ||
		!strings.Contains(strings.ToLower(gate.Reason), "no retained exact-action owner approval") {
		t.Errorf("renderer/cross-operation claim survived evaluation: %#v", gate)
	}

	firstEvaluation := ledger.evaluateExactActionApprovalGate(ctx, first.OperationID, now)
	if firstEvaluation.Outcome != DispatchGateEvaluationQualified || firstEvaluation.Evidence == nil ||
		firstEvaluation.Evidence.ReceiptID == "" || firstEvaluation.Evidence.ReceiptID == secondOperationID {
		t.Fatalf("first operation evaluation = %#v, want exact first operation approval receipt", firstEvaluation)
	}
}

func TestExactActionApprovalGateRecheckRejectsChangedSecondReadAfterDigest(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
	now := time.Now().UTC()
	initial, err := ledger.readExactActionApprovalReadinessAt(ctx, reserved.OperationID, now)
	if err != nil || initial.Status != "current" || !exactActionApprovalReadinessIsCurrent(initial, reserved.OperationID, now) {
		t.Fatalf("initial exact-action readiness = %#v, %v; want current verified snapshot", initial, err)
	}
	if _, err := ledger.readExactActionApprovalEnvelopeDigest(ctx, reserved.OperationID, initial.ApprovalID); err != nil {
		t.Fatalf("read existing approval envelope digest before simulated race: %v", err)
	}
	if !exactActionApprovalReadinessRecheckMatches(initial, cloneExactActionApprovalReadiness(initial), reserved.OperationID, now) {
		t.Fatal("unchanged final readiness snapshot did not match the initial digest-bound snapshot")
	}

	tests := []struct {
		name   string
		mutate func(*ExactActionApprovalReadiness)
	}{
		{name: "operation changed", mutate: func(r *ExactActionApprovalReadiness) { r.OperationID = "op_ffffffffffffffffffffffffffffffff" }},
		{name: "approval changed", mutate: func(r *ExactActionApprovalReadiness) { r.ApprovalID = "approval_other" }},
		{name: "current flag cleared", mutate: func(r *ExactActionApprovalReadiness) { r.Current = false }},
		{name: "status changed", mutate: func(r *ExactActionApprovalReadiness) { r.Status = "stale" }},
		{name: "owner proof no longer verified", mutate: func(r *ExactActionApprovalReadiness) { r.OwnerProofVerified = false }},
		{name: "read only boundary lost", mutate: func(r *ExactActionApprovalReadiness) { r.ReadOnly = false }},
		{name: "provider writes claimed", mutate: func(r *ExactActionApprovalReadiness) { r.ProviderWritesEnabled = true }},
		{name: "blocker appeared", mutate: func(r *ExactActionApprovalReadiness) { r.Blockers = []string{"approval changed"} }},
		{name: "checked timestamp missing", mutate: func(r *ExactActionApprovalReadiness) { r.CheckedAt = time.Time{} }},
		{name: "checked timestamp changed", mutate: func(r *ExactActionApprovalReadiness) { r.CheckedAt = now.Add(-time.Second) }},
		{name: "approval timestamp missing", mutate: func(r *ExactActionApprovalReadiness) { r.ApprovedAt = nil }},
		{name: "approval timestamp changed", mutate: func(r *ExactActionApprovalReadiness) { value := r.ApprovedAt.Add(-time.Second); r.ApprovedAt = &value }},
		{name: "approval timestamp in future", mutate: func(r *ExactActionApprovalReadiness) { value := now.Add(time.Second); r.ApprovedAt = &value }},
		{name: "expiry timestamp missing", mutate: func(r *ExactActionApprovalReadiness) { r.ExpiresAt = nil }},
		{name: "expiry timestamp changed", mutate: func(r *ExactActionApprovalReadiness) { value := r.ExpiresAt.Add(time.Second); r.ExpiresAt = &value }},
		{name: "expiry no longer current", mutate: func(r *ExactActionApprovalReadiness) { value := now; r.ExpiresAt = &value }},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			finalRead := cloneExactActionApprovalReadiness(initial)
			testCase.mutate(&finalRead)
			if exactActionApprovalReadinessRecheckMatches(initial, finalRead, reserved.OperationID, now) {
				t.Fatalf("changed second readiness read passed after the digest read: %#v", finalRead)
			}
		})
	}

	initialWithBlocker := cloneExactActionApprovalReadiness(initial)
	initialWithBlocker.Blockers = []string{"pre-digest blocker"}
	if exactActionApprovalReadinessRecheckMatches(initialWithBlocker, initial, reserved.OperationID, now) {
		t.Fatal("initial readiness with an existing blocker passed final recheck")
	}
}

func reserveSyntheticDraftWithoutApproval(t *testing.T) (*Ledger, string) {
	t.Helper()
	ledger := seedSyntheticExecutionLedger(t, "", "")
	return ledger, reserveSyntheticDraftWithoutApprovalOnLedger(t, ledger, testOperationID)
}

func reserveSyntheticDraftWithoutApprovalOnLedger(t *testing.T, ledger *Ledger, operationID string) string {
	t.Helper()
	input := testDraftInput()
	input.OperationID = operationID
	reserved, err := ledger.reserveDraft(context.Background(), draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test",
		PolicyVersion: 1, Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve synthetic operation without approval: %v", err)
	}
	return reserved.OperationID
}

func timePtrForTest(value time.Time) *time.Time {
	return &value
}

func cloneExactActionApprovalReadiness(value ExactActionApprovalReadiness) ExactActionApprovalReadiness {
	cloned := value
	cloned.ApprovedAt = cloneTime(value.ApprovedAt)
	cloned.ExpiresAt = cloneTime(value.ExpiresAt)
	cloned.Blockers = append([]string(nil), value.Blockers...)
	return cloned
}
