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

func TestSQLCipherUnknownMismatchedReadbackIsTerminalAndCannotReplayAfterReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databaseDirectory := filepath.Join(root, "ledger")
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated marker root: %v", err)
	}
	databasePath := filepath.Join(databaseDirectory, "execution.db")
	key := bytes.Repeat([]byte{0x52}, sqlcipher.RequiredKeyBytes)
	reopenKey := bytes.Clone(key)
	finalKey := bytes.Clone(key)
	defer clear(key)
	defer clear(reopenKey)
	defer clear(finalKey)

	ledger, connector := openSQLCipherLedgerForTest(t, databasePath, markerRoot, key, false)
	reserved, approval := prepareApprovedSyntheticDraftOnLedger(t, ledger)

	// Reuse the repository's deterministic fake readback shape, changing only
	// the total so the remote search matches while the provider details fail the
	// exact approved-payload comparison.
	fixtureBuilder := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload, mismatch: true}
	remoteInvoice, err := fixtureBuilder.showInvoice(ctx, "INV2-SYNTHETIC-MISMATCH-001")
	if err != nil {
		t.Fatalf("construct mismatched synthetic provider readback: %v", err)
	}
	fixtureBuilder.readbackCalls = 0
	remoteInvoice.Detail.InvoiceNumber = reserved.InvoiceNumber
	if err := comparePayPalReadback(reserved.Payload, remoteInvoice.ID, remoteInvoice); !errors.Is(err, ErrPayPalReadbackMismatch) {
		t.Fatalf("comparePayPalReadback(synthetic amount mismatch) = %v, want ErrPayPalReadbackMismatch", err)
	}
	provider := &sqlCipherMismatchRecoveryProvider{
		operationID: reserved.OperationID,
		invoice:     remoteInvoice,
	}
	if _, err := ledger.dispatchDraft(ctx, provider, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrPayPalOutcomeUnknown) {
		t.Fatalf("dispatchDraft(lost synthetic create response) = %v, want ErrPayPalOutcomeUnknown", err)
	}
	if provider.createCalls != 1 || provider.searchCalls != 0 || provider.readbackCalls != 0 {
		t.Fatalf("provider calls after lost response = create %d/search %d/readback %d, want 1/0/0", provider.createCalls, provider.searchCalls, provider.readbackCalls)
	}
	assertSQLCipherUnknownMismatchState(t, ledger, reserved.OperationID, "unknown", "unknown", 0)
	if err := ledger.Close(); err != nil {
		t.Fatalf("close SQLCipher ledger with unresolved UNKNOWN: %v", err)
	}
	assertSQLCipherConnectorClosed(t, connector)

	ledger, connector = openSQLCipherLedgerForTest(t, databasePath, markerRoot, reopenKey, true)
	assertSQLCipherUnknownMismatchState(t, ledger, reserved.OperationID, "unknown", "unknown", 0)
	if _, err := ledger.reconcileUnknownOperation(ctx, provider, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrPayPalReadbackMismatch) {
		t.Fatalf("reconcileUnknownOperation(unique search with mismatched readback) = %v, want ErrPayPalReadbackMismatch", err)
	}
	if provider.createCalls != 1 || provider.searchCalls != 1 || provider.readbackCalls != 1 {
		t.Fatalf("provider calls after mismatched readback = create %d/search %d/readback %d, want 1/1/1", provider.createCalls, provider.searchCalls, provider.readbackCalls)
	}
	assertSQLCipherUnknownMismatchState(t, ledger, reserved.OperationID, "mismatch", "mismatch", 1)
	verification, err := ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ReceiptsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(mismatched readback) = %+v, %v; want one valid non-verified mismatch receipt", verification, err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close SQLCipher ledger after terminal mismatch: %v", err)
	}
	assertSQLCipherConnectorClosed(t, connector)

	ledger, connector = openSQLCipherLedgerForTest(t, databasePath, markerRoot, finalKey, true)
	defer func() {
		if err := ledger.Close(); err != nil {
			t.Errorf("close final SQLCipher ledger: %v", err)
		}
		assertSQLCipherConnectorClosed(t, connector)
	}()
	assertSQLCipherUnknownMismatchState(t, ledger, reserved.OperationID, "mismatch", "mismatch", 1)
	verification, err = ledger.VerifyExecutionReceiptChain(ctx)
	if err != nil || !verification.Verified || verification.ReceiptsChecked != 1 {
		t.Fatalf("VerifyExecutionReceiptChain(after mismatch reopen) = %+v, %v; want the same one valid mismatch receipt", verification, err)
	}

	if _, err := ledger.reconcileUnknownOperation(ctx, provider, reserved.OperationID, reserved.AccountIdentity); !errors.Is(err, ErrDraftNotReady) {
		t.Fatalf("reconcileUnknownOperation(terminal mismatch replay) = %v, want ErrDraftNotReady before provider read", err)
	}
	if _, err := ledger.dispatchDraft(ctx, provider, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); err == nil {
		t.Fatal("dispatchDraft(consumed approval after mismatch reopen) succeeded, want denial before provider entry")
	}
	if provider.createCalls != 1 || provider.searchCalls != 1 || provider.readbackCalls != 1 {
		t.Fatalf("provider calls after read/write replay attempts = create %d/search %d/readback %d, want unchanged 1/1/1", provider.createCalls, provider.searchCalls, provider.readbackCalls)
	}
	assertSQLCipherUnknownMismatchState(t, ledger, reserved.OperationID, "mismatch", "mismatch", 1)
}

func assertSQLCipherUnknownMismatchState(t *testing.T, ledger *Ledger, operationID, wantOperation, wantAttempt string, wantReceipts int) {
	t.Helper()
	var gotOperation, gotAttempt string
	if err := ledger.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id=?`, operationID).Scan(&gotOperation); err != nil {
		t.Fatalf("read SQLCipher operation %s state: %v", operationID, err)
	}
	if err := ledger.db.QueryRow(`SELECT status FROM execution_attempts WHERE operation_id=?`, operationID).Scan(&gotAttempt); err != nil {
		t.Fatalf("read SQLCipher attempt for %s: %v", operationID, err)
	}
	var gotReceipts, readbackMismatchEvents int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, operationID).Scan(&gotReceipts); err != nil {
		t.Fatalf("count SQLCipher receipts for %s: %v", operationID, err)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM history_events WHERE entity_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?) AND event_kind='provider.readback_mismatch'`, operationID).Scan(&readbackMismatchEvents); err != nil {
		t.Fatalf("count SQLCipher readback-mismatch history for %s: %v", operationID, err)
	}
	if gotOperation != wantOperation || gotAttempt != wantAttempt || gotReceipts != wantReceipts {
		t.Fatalf("SQLCipher state for %s = operation %q/attempt %q/receipts %d, want %q/%q/%d", operationID, gotOperation, gotAttempt, gotReceipts, wantOperation, wantAttempt, wantReceipts)
	}
	if wantOperation == "mismatch" && readbackMismatchEvents != 1 {
		t.Fatalf("SQLCipher mismatch history for %s = %d events, want one conclusive readback-mismatch event", operationID, readbackMismatchEvents)
	}
}

type sqlCipherMismatchRecoveryProvider struct {
	operationID   string
	invoice       paypalInvoice
	created       bool
	createCalls   int
	searchCalls   int
	readbackCalls int
}

func (provider *sqlCipherMismatchRecoveryProvider) createDraftPayload(_ context.Context, dispatch frozenDraftDispatch) (paypalInvoice, error) {
	provider.createCalls++
	if provider.createCalls != 1 || dispatch.OperationID != provider.operationID || dispatch.InvoiceNumber != provider.invoice.Detail.InvoiceNumber {
		return paypalInvoice{}, ErrPayPalOutcomeUnknown
	}
	// The fake records one remote draft and simulates losing the create reply.
	provider.created = true
	return paypalInvoice{}, ErrPayPalOutcomeUnknown
}

func (provider *sqlCipherMismatchRecoveryProvider) searchInvoices(_ context.Context, criteria paypalInvoiceSearchCriteria) (paypalInvoiceSearchResponse, error) {
	provider.searchCalls++
	if !provider.created || criteria.InvoiceNumber != provider.invoice.Detail.InvoiceNumber || criteria.RecipientEmail != "jamie@example.test" ||
		criteria.CurrencyCode != "USD" || criteria.TotalAmount != "150.00" {
		return paypalInvoiceSearchResponse{}, ErrPayPalReconciliationReview
	}
	item := paypalInvoiceSearchItem{ID: provider.invoice.ID, Status: provider.invoice.Status}
	item.Detail.InvoiceNumber = provider.invoice.Detail.InvoiceNumber
	return paypalInvoiceSearchResponse{TotalItems: 1, TotalPages: 1, Items: []paypalInvoiceSearchItem{item}}, nil
}

func (provider *sqlCipherMismatchRecoveryProvider) showInvoice(_ context.Context, invoiceID string) (paypalInvoice, error) {
	provider.readbackCalls++
	if !provider.created || invoiceID != provider.invoice.ID {
		return paypalInvoice{}, ErrPayPalUnavailable
	}
	return provider.invoice, nil
}

var _ draftCreator = (*sqlCipherMismatchRecoveryProvider)(nil)
var _ draftReconciliationClient = (*sqlCipherMismatchRecoveryProvider)(nil)
