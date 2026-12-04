package execution

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestExecutionReceiptChainCoversTerminalSyntheticAttempts(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	firstCreator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), firstCreator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
		t.Fatalf("dispatch verified synthetic draft: %v", err)
	}

	var firstReceiptID, firstDigest, firstPrevious, firstHash string
	var firstSequence int64
	if err := ledger.db.QueryRow(`SELECT receipt_id, history_sequence, receipt_sha256, previous_hash, hash FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).
		Scan(&firstReceiptID, &firstSequence, &firstDigest, &firstPrevious, &firstHash); err != nil {
		t.Fatalf("read verified attempt receipt: %v", err)
	}
	if firstReceiptID == "" || firstSequence <= 1 || !isSHA256Hex(firstDigest) || firstPrevious != "" || !isSHA256Hex(firstHash) {
		t.Fatalf("first receipt fields = %q/%d/%q/%q/%q", firstReceiptID, firstSequence, firstDigest, firstPrevious, firstHash)
	}
	activity, err := ledger.ListOperationActivity(context.Background(), OperationActivityLimit)
	if err != nil || len(activity) != 1 || activity[0].ReceiptID != firstReceiptID || activity[0].ReceiptSHA256 != firstDigest {
		t.Fatalf("redacted activity receipt = %#v, error %v; want the persisted receipt metadata", activity, err)
	}
	var receiptFields string
	if err := ledger.db.QueryRow(`SELECT receipt_id || attempt_id || receipt_sha256 || previous_hash || hash || created_at FROM receipts WHERE receipt_id=?`, firstReceiptID).Scan(&receiptFields); err != nil {
		t.Fatalf("read redacted receipt fields: %v", err)
	}
	for _, sensitive := range []string{"jamie@example.test", "alex@example.test", "INV2-SYNTHETIC-001", "paypal-sandbox:synthetic-merchant"} {
		if strings.Contains(receiptFields, sensitive) {
			t.Fatalf("receipt row contains unredacted value %q", sensitive)
		}
	}
	if _, err := ledger.db.Exec(`UPDATE receipts SET receipt_sha256=? WHERE receipt_id=?`, strings.Repeat("0", 64), firstReceiptID); err == nil {
		t.Fatal("receipt UPDATE unexpectedly succeeded; append-only trigger should reject it")
	}
	if _, err := ledger.db.Exec(`DELETE FROM receipts WHERE receipt_id=?`, firstReceiptID); err == nil {
		t.Fatal("receipt DELETE unexpectedly succeeded; retention trigger should reject it")
	}

	secondInput := testDraftInput()
	secondInput.OperationID = "op_" + strings.Repeat("b", 32)
	second, err := ledger.reserveDraft(context.Background(), draftReservation{
		Input: secondInput, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: "ast_synthetic", Version: 1}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve second synthetic draft: %v", err)
	}
	secondProof, err := syntheticDraftOwnerProof(context.Background(), ledger, second.OperationID)
	if err != nil {
		t.Fatalf("create test-only exact owner proof for second draft: %v", err)
	}
	secondApproval, err := ledger.approveDraftWithVerifiedOwnerAction(context.Background(), second.OperationID, time.Now().UTC().Add(5*time.Minute), secondProof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve second synthetic draft with exact owner proof: %v", err)
	}
	for _, gate := range requiredDispatchGates {
		if gate == gateExactActionApproved {
			continue
		}
		if _, err := ledger.db.Exec(`INSERT INTO operation_gate_state(operation_id, gate_code, gate_status, evidence_sha256, checked_at)
			VALUES (?, ?, 'passed', ?, ?)`, second.OperationID, gate, strings.Repeat("d", 64), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			t.Fatalf("insert synthetic gate evidence for second draft %s: %v", gate, err)
		}
	}
	secondCreator := &recordingDraftCreator{ledger: ledger, expectedPayload: second.Payload, createError: ErrPayPalPermissionMissing}
	if _, err := ledger.dispatchDraft(context.Background(), secondCreator, secondApproval.ApprovalID, secondApproval.Nonce, "paypal-sandbox:synthetic-merchant"); !errors.Is(err, ErrPayPalPermissionMissing) {
		t.Fatalf("dispatch definitive synthetic preflight failure: %v", err)
	}
	var secondPrevious string
	if err := ledger.db.QueryRow(`SELECT previous_hash FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, second.OperationID).Scan(&secondPrevious); err != nil {
		t.Fatalf("read second receipt link: %v", err)
	}
	if secondPrevious != firstHash {
		t.Fatalf("second receipt previous hash = %s, want first receipt hash %s", secondPrevious, firstHash)
	}

	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil {
		t.Fatalf("VerifyExecutionReceiptChain(valid synthetic ledger): %v", err)
	}
	if !verification.Verified || verification.ReceiptsChecked != 2 || verification.HistoryEventsChecked < 4 || verification.TerminalAttemptsWithoutReceipts != 0 {
		t.Fatalf("receipt verification = %#v, want verified, two receipts, and complete history", verification)
	}
}

func TestExecutionReceiptVerifierBindsOwnerApprovalProofAndHistory(t *testing.T) {
	ledger, reserved, _ := prepareApprovedSyntheticDraft(t)
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.ApprovalsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(valid exact owner approval) = %#v, %v; want one verified owner proof", verification, err)
	}

	if _, err := ledger.db.Exec(`UPDATE approval_owner_action_proofs SET action_sha256=? WHERE approval_id=(SELECT approval_id FROM approvals WHERE operation_id=?)`, strings.Repeat("0", 64), reserved.OperationID); err == nil {
		t.Fatal("owner action proof UPDATE unexpectedly succeeded; proof table must be append-only")
	}
	if _, err := ledger.db.Exec(`DROP TRIGGER approval_owner_action_proofs_no_update`); err != nil {
		t.Fatalf("drop append-only trigger in isolated tamper fixture: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE approval_owner_action_proofs SET action_sha256=? WHERE approval_id=(SELECT approval_id FROM approvals WHERE operation_id=?)`, strings.Repeat("0", 64), reserved.OperationID); err != nil {
		t.Fatalf("tamper isolated owner proof fixture: %v", err)
	}
	if _, err := ledger.VerifyExecutionReceiptChain(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("VerifyExecutionReceiptChain(tampered owner proof) = %v, want integrity rejection", err)
	}
}

func TestExecutionReceiptVerifierRejectsOrphanOwnerApprovalHistory(t *testing.T) {
	ledger := seedSyntheticExecutionLedger(t, "", "")
	tx, err := ledger.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin orphan approval-history fixture: %v", err)
	}
	if _, err := appendLedgerHistory(context.Background(), tx, "approval.created", "apr_orphan_synthetic", strings.Repeat("a", 64), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		_ = tx.Rollback()
		t.Fatalf("append orphan approval event fixture: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit orphan approval-history fixture: %v", err)
	}
	if _, err := ledger.VerifyExecutionReceiptChain(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("VerifyExecutionReceiptChain(orphan approval event) = %v, want integrity rejection", err)
	}
}

func TestUnknownAttemptDoesNotReceiveCompletionReceipt(t *testing.T) {
	ledger, reserved, _, attemptID := prepareUnknownSyntheticDraft(t)
	var receipts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=?`, attemptID).Scan(&receipts); err != nil {
		t.Fatalf("count unknown attempt receipts: %v", err)
	}
	if receipts != 0 {
		t.Fatalf("unknown attempt has %d receipt(s), want no completion receipt", receipts)
	}
	assertDraftState(t, ledger, reserved.OperationID, "unknown")
	verification, err := ledger.VerifyExecutionReceiptChain(context.Background())
	if err != nil || !verification.Verified || verification.ReceiptsChecked != 0 || verification.TerminalAttemptsWithoutReceipts != 0 {
		t.Fatalf("verify unresolved synthetic ledger = %#v, %v; want valid chain with no receipts", verification, err)
	}
}

func TestExecutionReceiptVerifierRejectsReceiptEventWithoutRetainedReceipt(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
		t.Fatalf("dispatch verified synthetic draft: %v", err)
	}
	for _, trigger := range []string{"receipts_no_delete"} {
		if _, err := ledger.db.Exec(`DROP TRIGGER ` + trigger); err != nil {
			t.Fatalf("disable append-only guard for isolated tamper fixture: %v", err)
		}
	}
	if _, err := ledger.db.Exec(`DELETE FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID); err != nil {
		t.Fatalf("remove receipt row from isolated tamper fixture: %v", err)
	}
	if _, err := ledger.VerifyExecutionReceiptChain(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("VerifyExecutionReceiptChain(orphaned receipt event) error = %v, want ErrExecutionReceiptIntegrity", err)
	}
}

func TestExecutionReceiptVerifierRejectsBrokenHistoryHash(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(context.Background(), creator, approval.ApprovalID, approval.Nonce, "paypal-sandbox:synthetic-merchant"); err != nil {
		t.Fatalf("dispatch verified synthetic draft: %v", err)
	}
	if _, err := ledger.db.Exec(`DROP TRIGGER history_events_no_update`); err != nil {
		t.Fatalf("disable append-only guard for isolated tamper fixture: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE history_events SET hash=lower(hex(randomblob(32))) WHERE sequence=?`, 1); err != nil {
		t.Fatalf("corrupt isolated history fixture: %v", err)
	}
	if _, err := ledger.VerifyExecutionReceiptChain(context.Background()); !errors.Is(err, ErrExecutionReceiptIntegrity) {
		t.Fatalf("VerifyExecutionReceiptChain(corrupted history) error = %v, want ErrExecutionReceiptIntegrity", err)
	}
}

func TestExecutionReceiptHashDomainIsDeterministic(t *testing.T) {
	material := executionReceiptMaterial{
		Domain: "bhg.execution.receipt", Version: 1, AttemptID: "att_synthetic", OperationID: "op_synthetic",
		OperationType: "invoice.draft.create", Environment: "sandbox", PayloadSHA256: strings.Repeat("a", 64),
		Status: "verified", TerminalHash: strings.Repeat("b", 64),
	}
	first, err := digestJSON(material)
	if err != nil {
		t.Fatal(err)
	}
	second, err := digestJSON(material)
	if err != nil || first != second || !isSHA256Hex(first) {
		t.Fatalf("canonical receipt digest = %s / %s, error %v", first, second, err)
	}
	material.Status = "mismatch"
	third, err := digestJSON(material)
	if err != nil || first == third {
		t.Fatalf("receipt digest did not bind outcome state: %s / %s, error %v", first, third, err)
	}
}
