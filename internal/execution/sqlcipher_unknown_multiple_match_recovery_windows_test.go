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

func TestSQLCipherUnknownMultipleSearchMatchesRemainTerminalAfterReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated rollback-marker directory: %v", err)
	}
	databasePath := filepath.Join(root, "ledger", "execution.db")
	key := bytes.Repeat([]byte{0x58}, sqlcipher.RequiredKeyBytes)
	reopenKey := bytes.Clone(key)
	finalKey := bytes.Clone(key)
	defer clear(key)
	defer clear(reopenKey)
	defer clear(finalKey)

	ledger, connector := openSQLCipherLedgerForTest(t, databasePath, markerRoot, key, false)
	reserved, approval := prepareApprovedSyntheticDraftOnLedger(t, ledger)
	creator := &recordingDraftCreator{
		ledger: ledger, expectedPayload: reserved.Payload,
		createError: &paypalRequestError{operation: "draft creation", outcomeUnknown: true},
	}
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("dispatchDraft(lost fake create response) = %v, want UNKNOWN", err)
	}
	if creator.calls != 1 || creator.searchCalls != 0 || creator.readbackCalls != 0 {
		t.Fatalf("fake calls after ambiguous create = create %d/search %d/GET %d, want 1/0/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	assertSQLCipherReconciliationRetryState(t, ledger, reserved.OperationID, "unknown", 0, 0, 0)
	if err := ledger.Close(); err != nil {
		t.Fatalf("close SQLCipher ledger with UNKNOWN attempt: %v", err)
	}
	assertSQLCipherConnectorClosed(t, connector)

	ledger, connector = openSQLCipherLedgerForTest(t, databasePath, markerRoot, reopenKey, true)
	creator.ledger = ledger
	creator.createError = nil
	creator.searchResponse = syntheticSearchResponse(reserved, "INV2-SYNTHETIC-001", "INV2-SYNTHETIC-002")
	assertSQLCipherReconciliationRetryState(t, ledger, reserved.OperationID, "unknown", 0, 0, 0)
	if _, err := ledger.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrPayPalReconciliationReview) {
		t.Fatalf("reconcileUnknownOperation(two fake search matches) = %v, want owner review", err)
	}
	if creator.calls != 1 || creator.searchCalls != 1 || creator.readbackCalls != 0 {
		t.Fatalf("fake calls after ambiguous search = create %d/search %d/GET %d, want 1/1/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	assertSQLCipherReconciliationRetryState(t, ledger, reserved.OperationID, "mismatch", 1, 1, 0)
	var terminalEvents int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events WHERE entity_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?) AND event_kind='provider.search_multiple_matches'`, reserved.OperationID).Scan(&terminalEvents); err != nil || terminalEvents != 1 {
		t.Fatalf("retained ambiguous-search history events = %d, %v; want one", terminalEvents, err)
	}
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ReceiptsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(two matches) = %+v, %v; want one valid terminal mismatch receipt", verification, err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close SQLCipher ledger with terminal mismatch: %v", err)
	}
	assertSQLCipherConnectorClosed(t, connector)

	ledger, connector = openSQLCipherLedgerForTest(t, databasePath, markerRoot, finalKey, true)
	defer func() {
		if err := ledger.Close(); err != nil {
			t.Errorf("close final SQLCipher ledger: %v", err)
		}
		assertSQLCipherConnectorClosed(t, connector)
	}()
	creator.ledger = ledger
	assertSQLCipherReconciliationRetryState(t, ledger, reserved.OperationID, "mismatch", 1, 1, 0)
	verification, err = ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ReceiptsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after second reopen) = %+v, %v; want same one terminal receipt", verification, err)
	}
	if _, err := ledger.reconcileUnknownOperation(ctx, creator, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reconcileUnknownOperation(terminal replay) = %v, want denial before search/GET", err)
	}
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatchDraft(consumed approval replay) = %v, want denial before second create", err)
	}
	if creator.calls != 1 || creator.searchCalls != 1 || creator.readbackCalls != 0 {
		t.Fatalf("fake calls after read/write replay = create %d/search %d/GET %d, want unchanged 1/1/0", creator.calls, creator.searchCalls, creator.readbackCalls)
	}
	assertSQLCipherReconciliationRetryState(t, ledger, reserved.OperationID, "mismatch", 1, 1, 0)
}
