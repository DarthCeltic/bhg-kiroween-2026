package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestReadExactActionApprovalReadinessReportsCurrentOwnerProof(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	assertExactOwnerGateReceipts(t, ledger, reserved.OperationID, approval.ApprovalID)
	var historyBefore int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events`).Scan(&historyBefore); err != nil {
		t.Fatalf("scan history count before readiness check: %v", err)
	}

	readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
	if err != nil {
		t.Fatalf("ReadExactActionApprovalReadiness(%q) error = %v, want nil", reserved.OperationID, err)
	}
	expectedAccountReference := payPalOperationAccountReference(reserved.AccountIdentity)
	if readiness.OperationID != reserved.OperationID || readiness.AccountReference != expectedAccountReference || readiness.Status != "current" || !readiness.Current ||
		!readiness.OwnerProofVerified || readiness.ApprovalID != approval.ApprovalID || readiness.ApprovedAt == nil ||
		readiness.ExpiresAt == nil || !readiness.ReadOnly || readiness.ProviderWritesEnabled || len(readiness.Blockers) != 0 {
		t.Fatalf("ReadExactActionApprovalReadiness(%q) = %#v, want proof-verified current exact approval with dispatch closed", reserved.OperationID, readiness)
	}
	var historyAfter, attempts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events`).Scan(&historyAfter); err != nil {
		t.Fatalf("read history count after readiness check: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count attempts after readiness check: %v", err)
	}
	if historyAfter != historyBefore || attempts != 0 {
		t.Errorf("readiness check changed history or created attempts = %d/%d, want %d/0", historyAfter, attempts, historyBefore)
	}
}

func TestReadExactActionApprovalReadinessByIDPreservesOlderApprovalIdentity(t *testing.T) {
	ctx := context.Background()
	ledger, reserved, older := prepareApprovedSyntheticDraft(t)
	amendment, successor := syntheticDraftAmendmentFixture()
	if _, err := ledger.ImportSyntheticSessionSourceWithAssertions(ctx, amendment, []SyntheticSessionAssertion{successor}, "extracted", true); err != nil {
		t.Fatalf("apply real synthetic source amendment: %v", err)
	}
	newInput := testDraftInput()
	newInput.OperationID = "op_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	newInput.Items[0].UnitAmountMinor = 17500
	newReserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: newInput, AccountIdentity: reserved.AccountIdentity, PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: successor.AssertionID, Version: successor.Version}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve fresh operation for amended evidence: %v", err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, newReserved.OperationID)
	if err != nil {
		t.Fatalf("mint fresh synthetic owner proof: %v", err)
	}
	newer, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, newReserved.OperationID,
		time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("create fresh exact approval after amendment: %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, newReserved.OperationID); err != nil {
		t.Fatalf("seed fresh synthetic dispatch gate receipts: %v", err)
	}
	if newer.ApprovalID == older.ApprovalID {
		t.Fatalf("second approval reused ID %q", newer.ApprovalID)
	}

	readiness, err := ledger.ReadExactActionApprovalReadinessByID(ctx, older.ApprovalID)
	if err != nil {
		t.Fatalf("ReadExactActionApprovalReadinessByID(older %q): %v", older.ApprovalID, err)
	}
	if readiness.OperationID != reserved.OperationID || readiness.ApprovalID != older.ApprovalID ||
		readiness.Status != "stale" || readiness.Current || !readiness.OwnerProofVerified ||
		readiness.ApprovedAt == nil || !readiness.ApprovedAt.Equal(older.CreatedAt) ||
		readiness.ExpiresAt == nil || !readiness.ExpiresAt.Equal(older.ExpiresAt) ||
		len(readiness.Blockers) == 0 || readiness.ProviderWritesEnabled {
		t.Fatalf("older approval readiness = %#v; want stale readback preserving requested ID/timestamps and closed writes", readiness)
	}

	latestReadiness, err := ledger.ReadExactActionApprovalReadinessByID(ctx, newer.ApprovalID)
	if err != nil || latestReadiness.OperationID != newReserved.OperationID || latestReadiness.ApprovalID != newer.ApprovalID || latestReadiness.Status != "current" || !latestReadiness.Current {
		t.Fatalf("latest approval readiness = %#v, %v; want current exact approval", latestReadiness, err)
	}
}

func TestReadExactActionApprovalReadinessReportsMissingExpiredStaleAndRevoked(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		ledger := seedSyntheticExecutionLedger(t, "", "")
		input := testDraftInput()
		reserved, err := ledger.reserveDraft(context.Background(), draftReservation{
			Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test",
			PolicyVersion: 1, Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
		})
		if err != nil {
			t.Fatalf("reserve synthetic operation without approval: %v", err)
		}
		readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
		if err != nil || readiness.AccountReference != payPalOperationAccountReference(reserved.AccountIdentity) || readiness.Status != "missing" || readiness.Current || readiness.OwnerProofVerified || len(readiness.Blockers) == 0 {
			t.Fatalf("ReadExactActionApprovalReadiness(unapproved %q) = %#v, %v; want explicit missing blocker", reserved.OperationID, readiness, err)
		}
	})

	t.Run("expired", func(t *testing.T) {
		ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
		checkedAt := approval.ExpiresAt.Add(time.Second)
		readiness, err := ledger.readExactActionApprovalReadinessAt(context.Background(), reserved.OperationID, checkedAt)
		if err != nil || readiness.Status != "expired" || readiness.Current || !readiness.OwnerProofVerified || len(readiness.Blockers) == 0 {
			t.Fatalf("readExactActionApprovalReadinessAt(expired %q) = %#v, %v; want verified proof but expired approval blocker", reserved.OperationID, readiness, err)
		}
	})

	t.Run("stale source evidence", func(t *testing.T) {
		ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
		source := makeSyntheticSessionSource("src_pending_after_approval")
		if _, err := ledger.ImportSyntheticSessionSource(context.Background(), source, "pending", true); err != nil {
			t.Fatalf("ImportSyntheticSessionSource(after approval): %v", err)
		}
		readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
		if err != nil || readiness.Status != "stale" || readiness.Current || !readiness.OwnerProofVerified || !strings.Contains(strings.Join(readiness.Blockers, " "), "matching") {
			t.Fatalf("ReadExactActionApprovalReadiness(stale %q) = %#v, %v; want stale-source blocker", reserved.OperationID, readiness, err)
		}
		for _, gateCode := range []string{gateApproverAuthority, gateExactActionApproved} {
			var status string
			if err := ledger.db.QueryRow(`SELECT gate_status FROM operation_gate_state WHERE operation_id=? AND gate_code=?`,
				reserved.OperationID, gateCode).Scan(&status); err != nil || status != "blocked" {
				t.Errorf("stale approval gate %q status = %q, %v; want blocked", gateCode, status, err)
			}
		}
	})

	t.Run("revoked without stale-evidence event", func(t *testing.T) {
		ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
		if _, err := ledger.db.Exec(`UPDATE operations SET authorization_status='revoked', execution_status='blocked' WHERE operation_id=?`, reserved.OperationID); err != nil {
			t.Fatalf("prepare synthetic revoked-operation state: %v", err)
		}
		readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
		if err != nil || readiness.Status != "revoked" || readiness.Current || !readiness.OwnerProofVerified || len(readiness.Blockers) == 0 {
			t.Fatalf("ReadExactActionApprovalReadiness(revoked %q) = %#v, %v; want revoked blocker", reserved.OperationID, readiness, err)
		}
	})

	t.Run("blocked for unrelated reason is not mislabeled revoked", func(t *testing.T) {
		ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
		if _, err := ledger.db.Exec(`UPDATE operations SET execution_status='blocked' WHERE operation_id=?`, reserved.OperationID); err != nil {
			t.Fatalf("prepare synthetic unrelated blocked state: %v", err)
		}
		readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
		if err != nil || readiness.Status != "unverified" || readiness.Current || readiness.OwnerProofVerified ||
			!strings.Contains(strings.Join(readiness.Blockers, " "), "not recorded as stale evidence") {
			t.Fatalf("ReadExactActionApprovalReadiness(blocked %q) = %#v, %v; want unverified blocker for unrelated blocked state", reserved.OperationID, readiness, err)
		}
	})
}

func assertExactOwnerGateReceipts(t *testing.T, ledger *Ledger, operationID, approvalID string) {
	t.Helper()
	tx, err := ledger.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("begin exact owner gate receipt check: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	operation, err := loadOperation(context.Background(), tx, operationID)
	if err != nil {
		t.Fatalf("load exact draft for owner gate receipts: %v", err)
	}
	receipts, err := loadCurrentDispatchGateReceiptsTx(context.Background(), tx, operation, approvalID)
	if err != nil || len(receipts) != len(requiredDispatchGates) {
		t.Fatalf("load current six dispatch gate receipts = %d, %v; want all six bound to current approval", len(receipts), err)
	}
	approvalDigest := sha256.Sum256([]byte(approvalID))
	for _, gateCode := range []string{gateApproverAuthority, gateExactActionApproved} {
		found := false
		for _, receipt := range receipts {
			if receipt.GateCode != gateCode {
				continue
			}
			found = true
			policy, ok := dispatchGateEvaluationPolicyFor(gateCode)
			var evidenceType, evidenceReceiptSHA256 string
			if err := tx.QueryRow(`SELECT evidence_type, evidence_receipt_sha256 FROM dispatch_gate_receipts WHERE gate_receipt_id=?`,
				receipt.GateReceiptID).Scan(&evidenceType, &evidenceReceiptSHA256); err != nil {
				t.Errorf("read %s immutable receipt evidence: %v", gateCode, err)
				continue
			}
			if !ok || evidenceType != policy.evidenceType || evidenceReceiptSHA256 != hex.EncodeToString(approvalDigest[:]) {
				t.Errorf("%s receipt evidence = %q/%q; want policy evidence bound to approval %q", gateCode, evidenceType, evidenceReceiptSHA256, approvalID)
			}
			if gateCode == gateApproverAuthority && strings.Contains(strings.ToLower(evidenceType), "merchant") {
				t.Errorf("BHG approver receipt type %q must not claim PayPal merchant authority", evidenceType)
			}
		}
		if !found {
			t.Errorf("current dispatch decision omitted %q owner-action receipt", gateCode)
		}
	}
}

func TestReadExactActionApprovalReadinessFailsClosedOnOwnerActionMismatch(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	if _, err := ledger.db.Exec(`DROP TRIGGER approval_owner_action_proofs_no_update`); err != nil {
		t.Fatalf("drop append-only trigger in isolated tamper fixture: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE approval_owner_action_proofs SET action_sha256=? WHERE approval_id=?`, strings.Repeat("b", 64), approval.ApprovalID); err != nil {
		t.Fatalf("prepare synthetic mismatched owner-action proof: %v", err)
	}
	readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
	if err != nil {
		t.Fatalf("ReadExactActionApprovalReadiness(mismatched %q) error = %v, want bounded mismatch result", reserved.OperationID, err)
	}
	if readiness.Status != "mismatched" || readiness.Current || readiness.OwnerProofVerified || readiness.ApprovalID != approval.ApprovalID ||
		!strings.Contains(strings.Join(readiness.Blockers, " "), "different action") || readiness.ProviderWritesEnabled {
		t.Errorf("ReadExactActionApprovalReadiness(mismatched proof) = %#v, want explicit action mismatch and closed writes", readiness)
	}
}

func TestReadExactActionApprovalReadinessFailsClosedWithoutLedger(t *testing.T) {
	var ledger *Ledger
	if _, err := ledger.ReadExactActionApprovalReadiness(context.Background(), "op_0123456789abcdef0123456789abcdef"); !errors.Is(err, ErrLedgerUnavailable) {
		t.Fatalf("ReadExactActionApprovalReadiness(nil ledger) error = %v, want ErrLedgerUnavailable", err)
	}
}
