package execution

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestReadExactActionApprovalReadinessReportsCurrentOwnerProof(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	var historyBefore int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events`).Scan(&historyBefore); err != nil {
		t.Fatalf("scan history count before readiness check: %v", err)
	}

	readiness, err := ledger.ReadExactActionApprovalReadiness(context.Background(), reserved.OperationID)
	if err != nil {
		t.Fatalf("ReadExactActionApprovalReadiness(%q) error = %v, want nil", reserved.OperationID, err)
	}
	if readiness.OperationID != reserved.OperationID || readiness.Status != "current" || !readiness.Current ||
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
		if err != nil || readiness.Status != "missing" || readiness.Current || readiness.OwnerProofVerified || len(readiness.Blockers) == 0 {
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
