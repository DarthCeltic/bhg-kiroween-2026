package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// seedSyntheticDispatchGateFixtures is available only to Go tests. It creates
// explicit synthetic receipts so the fake transport path exercises the same
// immutable contract as a future trusted evaluator. These rows are not
// provider evidence and are never compiled into the product binary.
func seedSyntheticDispatchGateFixtures(ctx context.Context, db *sql.DB, operationID string) error {
	if db == nil || operationID == "" {
		return ErrDraftNotReady
	}
	fixture := sha256.Sum256([]byte("bhg-synthetic-test-only-dispatch-gate-fixture-v1"))
	evidenceSHA := hex.EncodeToString(fixture[:])
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ErrLedgerUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	operation, err := loadOperation(ctx, tx, operationID)
	if err != nil {
		return ErrDraftNotReady
	}
	for _, gate := range requiredDispatchGates {
		if operation.authorization == "pending" &&
			(gate == gateApproverAuthority || gate == gateExactActionApproved || gate == gateDurableReconciliation) {
			// These operation-specific receipts must be produced by the verified
			// owner action and live ledger evaluator, never by pre-approval fixtures.
			continue
		}
		var existing string
		err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id FROM dispatch_gate_receipts
			WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`, operationID, gate).Scan(&existing)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ErrLedgerUnavailable
		}
		if gate == gateExactActionApproved && operation.authorization == "pending" {
			continue
		}
		evidenceReceiptID := "synthetic-gate-fixture-" + gate
		if gate == gateExactActionApproved {
			if err := tx.QueryRowContext(ctx, `SELECT approval_id FROM approvals WHERE operation_id=? ORDER BY approved_at DESC LIMIT 1`, operationID).Scan(&evidenceReceiptID); err != nil {
				return ErrDraftNotReady
			}
		}
		policy, ok := dispatchGateEvaluationPolicyFor(gate)
		if !ok {
			return ErrDraftNotReady
		}
		now := time.Now().UTC()
		expiresAt := now.Add(24 * time.Hour)
		if _, err := appendDispatchGateEvaluationTx(ctx, tx, operation, DispatchGateEvaluation{
			GateCode: gate, EvaluatorID: policy.evaluatorID, Outcome: DispatchGateEvaluationQualified,
			Reason:      "Synthetic test fixture only; this is not provider qualification.",
			EvaluatedAt: now, ExpiresAt: &expiresAt,
			Evidence: &DispatchGateEvidence{
				GateCode: gate, Type: policy.evidenceType, Label: "Synthetic test fixture",
				Summary:   "Test-only synthetic receipt; not live provider evidence.",
				ReceiptID: evidenceReceiptID, EvidenceSHA256: evidenceSHA, CheckedAt: &now,
			},
		}); err != nil {
			return fmt.Errorf("append synthetic %s gate receipt: %w", gate, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return ErrLedgerUnavailable
	}
	return nil
}

func bindSyntheticDispatchGateReceipts(ctx context.Context, tx *sql.Tx, decisionID, operationID string) error {
	if tx == nil || decisionID == "" || operationID == "" {
		return ErrDraftNotReady
	}
	for _, gate := range requiredDispatchGates {
		var receiptID, receiptSHA string
		if err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id, receipt_sha256 FROM dispatch_gate_receipts
			WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`, operationID, gate).
			Scan(&receiptID, &receiptSHA); err != nil {
			return ErrDraftNotReady
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO dispatch_decision_gate_receipts(
			decision_id, gate_code, gate_receipt_id, receipt_sha256
		) VALUES (?, ?, ?, ?)`, decisionID, gate, receiptID, receiptSHA); err != nil {
			return ErrDraftNotReady
		}
	}
	return nil
}

// TestEveryDispatchGateReceiptBlocksSandboxCreateBeforeTransport runs each
// missing-current-gate case through Ledger.dispatchDraft and the real private
// paypalClient transport adapter. Its httptest server represents the Sandbox
// HTTP boundary only; gate receipts are explicit synthetic fixtures, not live
// qualification evidence.
func TestEveryDispatchGateReceiptBlocksSandboxCreateBeforeTransport(t *testing.T) {
	for _, gateCode := range requiredDispatchGates {
		t.Run(gateCode, func(t *testing.T) {
			ctx := context.Background()
			ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
			tx, err := ledger.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatalf("begin synthetic %s receipt revocation: %v", gateCode, err)
			}
			var receiptID string
			if err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id FROM dispatch_gate_receipts
				WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`,
				reserved.OperationID, gateCode).Scan(&receiptID); err != nil {
				_ = tx.Rollback()
				t.Fatalf("load current synthetic %s receipt: %v", gateCode, err)
			}
			detail := sha256.Sum256([]byte("synthetic focused boundary revocation: " + gateCode))
			if err := revokeDispatchGateReceiptTx(ctx, tx, receiptID, "owner_revoked", hex.EncodeToString(detail[:]), time.Now().UTC()); err != nil {
				_ = tx.Rollback()
				t.Fatalf("revoke synthetic %s receipt: %v", gateCode, err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatalf("commit synthetic %s receipt revocation: %v", gateCode, err)
			}

			var mu sync.Mutex
			var providerRequests []string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				mu.Lock()
				providerRequests = append(providerRequests, request.Method+" "+request.URL.Path)
				mu.Unlock()
				http.Error(writer, "unexpected fake Sandbox request after closed gate", http.StatusInternalServerError)
			}))
			defer server.Close()

			client := newTestPayPalClient(server)
			if _, err := ledger.dispatchDraft(ctx, client, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
				t.Fatalf("Ledger.dispatchDraft(revoked %s receipt) error = %v, want ErrDraftNotReady before Sandbox transport", gateCode, err)
			}
			mu.Lock()
			gotRequests := append([]string(nil), providerRequests...)
			mu.Unlock()
			if len(gotRequests) != 0 {
				t.Fatalf("Sandbox HTTP requests with revoked %s receipt = %v, want none", gateCode, gotRequests)
			}

			var decisions, attempts, consumptions int
			if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, reserved.OperationID).Scan(&decisions); err != nil {
				t.Fatalf("count dispatch decisions with revoked %s receipt: %v", gateCode, err)
			}
			if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
				t.Fatalf("count attempts with revoked %s receipt: %v", gateCode, err)
			}
			if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM approval_consumptions WHERE approval_id=?`, approval.ApprovalID).Scan(&consumptions); err != nil {
				t.Fatalf("count approval consumptions with revoked %s receipt: %v", gateCode, err)
			}
			if decisions != 0 || attempts != 0 || consumptions != 0 {
				t.Fatalf("dispatch decisions/attempts/approval consumptions with revoked %s receipt = %d/%d/%d, want 0/0/0", gateCode, decisions, attempts, consumptions)
			}
		})
	}
}
func TestDatabaseRejectsPermittedDecisionWithoutCurrentGateReceipts(t *testing.T) {
	tests := []struct {
		name      string
		prepare   func(context.Context, *Ledger, reservedDraft) error
		skipGate  string
		wantError string
	}{
		{
			name:      "missing receipt link",
			skipGate:  gateAdapterQualified,
			wantError: "all six current gate receipts",
		},
		{
			name: "newest evaluation is stale",
			prepare: func(ctx context.Context, ledger *Ledger, reserved reservedDraft) error {
				tx, err := ledger.db.BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				defer func() { _ = tx.Rollback() }()
				operation, err := loadOperation(ctx, tx, reserved.OperationID)
				if err != nil {
					return err
				}
				var currentEvidence string
				if err := tx.QueryRowContext(ctx, `SELECT evidence_sha256 FROM operation_gate_state
					WHERE operation_id=? AND gate_code=?`, reserved.OperationID, gateAdapterQualified).Scan(&currentEvidence); err != nil {
					return err
				}
				now := time.Now().UTC()
				policy, ok := dispatchGateEvaluationPolicyFor(gateAdapterQualified)
				if !ok {
					return ErrDraftNotReady
				}
				evidence := DispatchGateEvidence{
					GateCode: gateAdapterQualified, Type: policy.evidenceType,
					Label: "Synthetic stale receipt test", Summary: "Synthetic stale result used to exercise the DB dispatch guard.",
					ReceiptID: "synthetic-stale-adapter-receipt", EvidenceSHA256: currentEvidence, CheckedAt: &now,
				}
				if _, err := appendDispatchGateEvaluationTx(ctx, tx, operation, DispatchGateEvaluation{
					GateCode: gateAdapterQualified, EvaluatorID: policy.evaluatorID,
					Outcome: DispatchGateEvaluationStale, Reason: "Synthetic stale-receipt guard fixture.",
					EvaluatedAt: now, Evidence: &evidence,
				}); err != nil {
					return err
				}
				// Keep the legacy projection passed so this fixture proves the
				// immutable receipt, by itself, blocks a direct permitted insert.
				if _, err := tx.ExecContext(ctx, `UPDATE operation_gate_state SET gate_status='passed', evidence_sha256=?, checked_at=?
					WHERE operation_id=? AND gate_code=?`, currentEvidence, now.Format(time.RFC3339Nano), reserved.OperationID, gateAdapterQualified); err != nil {
					return err
				}
				return tx.Commit()
			},
			wantError: "dispatch gate receipt is stale, revoked, or bound to another operation",
		},
		{
			name: "latest receipt revoked",
			prepare: func(ctx context.Context, ledger *Ledger, reserved reservedDraft) error {
				tx, err := ledger.db.BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				defer func() { _ = tx.Rollback() }()
				var receiptID string
				if err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id FROM dispatch_gate_receipts
					WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`, reserved.OperationID, gateAdapterQualified).Scan(&receiptID); err != nil {
					return err
				}
				detail := sha256.Sum256([]byte("synthetic explicit revocation test"))
				if err := revokeDispatchGateReceiptTx(ctx, tx, receiptID, "owner_revoked", hex.EncodeToString(detail[:]), time.Now().UTC()); err != nil {
					return err
				}
				return tx.Commit()
			},
			wantError: "dispatch gate receipt is stale, revoked, or bound to another operation",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
			ctx := context.Background()
			if test.prepare != nil {
				if err := test.prepare(ctx, ledger, reserved); err != nil {
					t.Fatalf("prepare synthetic receipt state: %v", err)
				}
			}
			tx, err := ledger.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatalf("begin direct database dispatch attempt: %v", err)
			}
			defer func() { _ = tx.Rollback() }()
			decisionID, err := newExecutionID("dec")
			if err != nil {
				t.Fatalf("create synthetic decision id: %v", err)
			}
			for _, gate := range requiredDispatchGates {
				if gate == test.skipGate {
					continue
				}
				var receiptID, receiptSHA string
				if err := tx.QueryRowContext(ctx, `SELECT gate_receipt_id, receipt_sha256 FROM dispatch_gate_receipts
					WHERE operation_id=? AND gate_code=? ORDER BY history_sequence DESC LIMIT 1`, reserved.OperationID, gate).
					Scan(&receiptID, &receiptSHA); err != nil {
					t.Fatalf("read newest synthetic %s receipt: %v", gate, err)
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO dispatch_decision_gate_receipts(
					decision_id, gate_code, gate_receipt_id, receipt_sha256
				) VALUES (?, ?, ?, ?)`, decisionID, gate, receiptID, receiptSHA); err != nil {
					t.Fatalf("link synthetic %s receipt: %v", gate, err)
				}
			}
			now := time.Now().UTC()
			_, err = tx.ExecContext(ctx, `INSERT INTO dispatch_decisions(
				decision_id, operation_id, approval_id, decision, reason_digest, decided_at, decided_at_unix_ns
			) VALUES (?, ?, ?, 'permitted', ?, ?, ?)`, decisionID, reserved.OperationID, approval.ApprovalID,
				strings.Repeat("a", 64), now.Format(time.RFC3339Nano), now.UnixNano())
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("direct permitted dispatch insert error = %v, want %q", err, test.wantError)
			}
		})
	}
}

func TestSyntheticDispatchRejectsExactActionReceiptForDifferentApprovalBeforeDecisionOrTransport(t *testing.T) {
	ledger, reserved, approval := prepareApprovedSyntheticDraft(t)
	ctx := context.Background()
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin synthetic exact-action receipt replacement: %v", err)
	}
	operation, err := loadOperation(ctx, tx, reserved.OperationID)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("load approved synthetic operation: %v", err)
	}
	var currentEnvelopeDigest string
	if err := tx.QueryRowContext(ctx, `SELECT evidence_sha256 FROM operation_gate_state
		WHERE operation_id=? AND gate_code=? AND gate_status='passed'`, reserved.OperationID, gateExactActionApproved).
		Scan(&currentEnvelopeDigest); err != nil {
		_ = tx.Rollback()
		t.Fatalf("read current synthetic approval envelope digest: %v", err)
	}
	now := time.Now().UTC()
	expiresAt := now.Add(5 * time.Minute)
	otherApprovalID := "apr_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if otherApprovalID == approval.ApprovalID {
		otherApprovalID = "apr_cccccccccccccccccccccccccccccccc"
	}
	policy, ok := dispatchGateEvaluationPolicyFor(gateExactActionApproved)
	if !ok {
		_ = tx.Rollback()
		t.Fatal("exact-action gate policy is unavailable")
	}
	if _, err := appendDispatchGateEvaluationTx(ctx, tx, operation, DispatchGateEvaluation{
		GateCode: gateExactActionApproved, EvaluatorID: policy.evaluatorID,
		Outcome:     DispatchGateEvaluationQualified,
		Reason:      "Synthetic test: envelope digest is current, but the referenced approval is different.",
		EvaluatedAt: now, ExpiresAt: &expiresAt,
		Evidence: &DispatchGateEvidence{
			GateCode: gateExactActionApproved, Type: policy.evidenceType,
			Label: "Synthetic mismatched approval receipt", Summary: "Synthetic test-only exact-action receipt.",
			ReceiptID: otherApprovalID, EvidenceSHA256: currentEnvelopeDigest, CheckedAt: &now,
		},
	}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("append synthetic receipt for different approval: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit synthetic exact-action receipt replacement: %v", err)
	}

	// The exact-action state projection still matches the saved approval
	// envelope, so this assertion exercises loadCurrentDispatchGateReceiptsTx's
	// hashed approval-reference comparison rather than an earlier stale check.
	checkTx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin synthetic receipt consumer check: %v", err)
	}
	currentOperation, err := loadOperation(ctx, checkTx, reserved.OperationID)
	if err != nil {
		_ = checkTx.Rollback()
		t.Fatalf("reload synthetic operation: %v", err)
	}
	if _, err := loadCurrentDispatchGateReceiptsTx(ctx, checkTx, currentOperation, approval.ApprovalID); !errors.Is(err, ErrDraftNotReady) {
		_ = checkTx.Rollback()
		t.Fatalf("loadCurrentDispatchGateReceiptsTx(different approval fingerprint) error = %v, want ErrDraftNotReady", err)
	}
	_ = checkTx.Rollback()

	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("dispatchDraft(synthetic wrong-approval gate receipt) error = %v, want ErrDraftNotReady", err)
	}
	var decisions, attempts int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM dispatch_decisions WHERE operation_id=?`, reserved.OperationID).Scan(&decisions); err != nil {
		t.Fatalf("count synthetic dispatch decisions: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, reserved.OperationID).Scan(&attempts); err != nil {
		t.Fatalf("count synthetic execution attempts: %v", err)
	}
	if creator.calls != 0 || decisions != 0 || attempts != 0 {
		t.Fatalf("synthetic mismatched-approval refusal side effects: transport calls=%d decisions=%d attempts=%d; want all zero", creator.calls, decisions, attempts)
	}
}
