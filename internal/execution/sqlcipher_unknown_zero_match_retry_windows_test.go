//go:build windows && cgo && bhg_sqlcipher

package execution

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSQLCipherUnknownZeroMatchPersistsAcrossReopenForExplicitReadOnlyRetry(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databaseDirectory := filepath.Join(root, "ledger")
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(databaseDirectory, 0o700); err != nil {
		t.Fatalf("create isolated SQLCipher ledger directory: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated rollback-marker directory: %v", err)
	}
	databasePath := filepath.Join(databaseDirectory, "execution.db")
	key := bytes.Repeat([]byte{0x63}, sqlcipher.RequiredKeyBytes)
	reopenKey := bytes.Clone(key)
	finalKey := bytes.Clone(key)
	defer clear(key)
	defer clear(reopenKey)
	defer clear(finalKey)

	ledger, _ := openSQLCipherLedgerForTest(t, databasePath, markerRoot, key, false)
	clear(key)
	reserved, approval := prepareApprovedSyntheticDraftOnLedger(t, ledger)
	creator := &recordingDraftCreator{
		ledger: ledger, expectedPayload: reserved.Payload,
		createError: &paypalRequestError{operation: "draft creation", outcomeUnknown: true},
	}
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("dispatchDraft(lost synthetic create response) = %v, want ErrPayPalOutcomeUnknown", err)
	}
	if creator.calls != 1 || creator.searchCalls != 0 || creator.readbackCalls != 0 {
		t.Fatalf("fake calls after ambiguous create = create %d/search %d/readback %d, want 1/0/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	creator.createError = nil
	creator.searchResponse = paypalInvoiceSearchResponse{}
	if _, err := ledger.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("reconcileUnknownOperation(zero matches) = %v, want ErrPayPalOutcomeUnknown", err)
	}
	assertSQLCipherReconciliationRetryState(t, ledger, reserved.OperationID, "unknown", 0, 1, 0)
	if creator.calls != 1 || creator.searchCalls != 1 || creator.readbackCalls != 0 {
		t.Fatalf("fake calls after first read-only no-match = create %d/search %d/readback %d, want 1/1/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close SQLCipher ledger while operation remains UNKNOWN: %v", err)
	}

	reopened, _ := openSQLCipherLedgerForTest(t, databasePath, markerRoot, reopenKey, true)
	creator.ledger = reopened
	assertSQLCipherReconciliationRetryState(t, reopened, reserved.OperationID, "unknown", 0, 1, 0)
	if creator.calls != 1 || creator.searchCalls != 1 || creator.readbackCalls != 0 {
		t.Fatalf("calls during SQLCipher reopen = create %d/search %d/readback %d, want unchanged 1/1/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}

	creator.searchResponse = syntheticSearchResponse(reserved, "INV2-SYNTHETIC-001")
	invoice, err := reopened.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity)
	if err != nil || invoice.ID != "INV2-SYNTHETIC-001" || invoice.Status != "DRAFT" {
		t.Fatalf("explicit post-reopen exact read-only retry = %+v, %v; want same synthetic DRAFT", invoice, err)
	}
	assertSQLCipherReconciliationRetryState(t, reopened, reserved.OperationID, "verified", 1, 2, 1)
	if creator.calls != 1 || creator.searchCalls != 2 || creator.readbackCalls != 1 {
		t.Fatalf("fake calls after exact retry = create %d/search %d/readback %d, want 1/2/1", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	verification, err := reopened.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ReceiptsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after read-only retry) = %+v, %v; want one verified receipt", verification, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close SQLCipher ledger after exact reconciliation: %v", err)
	}

	finalLedger, _ := openSQLCipherLedgerForTest(t, databasePath, markerRoot, finalKey, true)
	defer func() {
		if err := finalLedger.Close(); err != nil {
			t.Errorf("close final SQLCipher ledger: %v", err)
		}
	}()
	creator.ledger = finalLedger
	assertSQLCipherReconciliationRetryState(t, finalLedger, reserved.OperationID, "verified", 1, 2, 1)
	verification, err = finalLedger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ReceiptsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after terminal reopen) = %+v, %v; want same one verified receipt", verification, err)
	}
	if _, err := finalLedger.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reconcileUnknownOperation(terminal replay) = %v, want ErrDraftNotReady before provider read", err)
	}
	if _, err := finalLedger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(consumed approval replay) = %v, want ErrApprovalRejected before provider entry", err)
	}
	if creator.calls != 1 || creator.searchCalls != 2 || creator.readbackCalls != 1 {
		t.Fatalf("fake calls after terminal read/write replay = create %d/search %d/readback %d, want unchanged 1/2/1", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	assertSQLCipherReconciliationRetryState(t, finalLedger, reserved.OperationID, "verified", 1, 2, 1)
}

func assertSQLCipherReconciliationRetryState(
	t *testing.T,
	ledger *Ledger,
	operationID string,
	wantStatus string,
	wantReceipts, wantSearches, wantReadbacks int,
) {
	t.Helper()
	var operationStatus string
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, operationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read SQLCipher operation state: %v", err)
	}
	var attemptID, attemptStatus string
	if err := ledger.db.QueryRow(`SELECT attempt_id, status FROM execution_attempts WHERE operation_id=?`, operationID).Scan(&attemptID, &attemptStatus); err != nil {
		t.Fatalf("read SQLCipher attempt state: %v", err)
	}
	var attempts, receipts, searches, readbacks, consumed int
	checks := []struct {
		query string
		args  []any
		count *int
	}{
		{`SELECT count(*) FROM execution_attempts WHERE operation_id=?`, []any{operationID}, &attempts},
		{`SELECT count(*) FROM receipts WHERE attempt_id=?`, []any{attemptID}, &receipts},
		{`SELECT count(*) FROM provider_observations WHERE attempt_id=? AND observation_kind='search_result'`, []any{attemptID}, &searches},
		{`SELECT count(*) FROM provider_observations WHERE attempt_id=? AND observation_kind='readback'`, []any{attemptID}, &readbacks},
		{`SELECT count(*) FROM approval_consumptions WHERE approval_id=(SELECT approval_id FROM execution_attempts WHERE attempt_id=?)`, []any{attemptID}, &consumed},
	}
	for _, check := range checks {
		if err := ledger.db.QueryRow(check.query, check.args...).Scan(check.count); err != nil {
			t.Fatalf("read SQLCipher reconciliation state count: %v", err)
		}
	}
	if operationStatus != wantStatus || attemptStatus != wantStatus || attempts != 1 || receipts != wantReceipts ||
		searches != wantSearches || readbacks != wantReadbacks || consumed != 1 {
		t.Fatalf("SQLCipher state operation/attempt=%q/%q attempts=%d receipts=%d search=%d readback=%d consumed=%d; want %q/%q/1/%d/%d/%d/1",
			operationStatus, attemptStatus, attempts, receipts, searches, readbacks, consumed,
			wantStatus, wantStatus, wantReceipts, wantSearches, wantReadbacks)
	}
	if wantStatus == "unknown" && wantReceipts != 0 {
		t.Fatal("UNKNOWN SQLCipher operation has a completion receipt")
	}
	if wantStatus == "verified" && wantReceipts != 1 {
		t.Fatal("verified SQLCipher operation does not have exactly one completion receipt")
	}
	if _, err := ledger.VerifyExecutionReceiptChain(context.Background()); err != nil {
		t.Fatalf("verify SQLCipher history at %s state: %v", wantStatus, err)
	}
}
