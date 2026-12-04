//go:build windows && cgo && bhg_sqlcipher

package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestSQLCipherLedgerPreservesApprovedDraftReceiptAcrossCloseReopen(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databaseDirectory := filepath.Join(root, "ledger")
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated marker root: %v", err)
	}
	databasePath := filepath.Join(databaseDirectory, "execution.db")
	key := bytes.Repeat([]byte{0x6d}, sqlcipher.RequiredKeyBytes)
	reopenKey := bytes.Clone(key)
	defer clear(key)
	defer clear(reopenKey)

	ledger, connector := openSQLCipherLedgerForTest(t, databasePath, markerRoot, key, false)
	clear(key)
	ledger.db.SetMaxIdleConns(0)
	if openConnections := ledger.db.Stats().OpenConnections; openConnections != 0 {
		t.Fatalf("open connections after forcing the pool to discard idle handles = %d, want 0", openConnections)
	}
	replacement, err := ledger.db.Conn(ctx)
	if err != nil {
		t.Fatalf("open replacement SQLCipher connection: %v", err)
	}
	if openConnections := ledger.db.Stats().OpenConnections; openConnections != 1 {
		t.Fatalf("open connections after requesting replacement handle = %d, want 1", openConnections)
	}
	var replacementJournal string
	var replacementSynchronous, replacementForeignKeys, replacementBusyTimeout int
	if err := replacement.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&replacementJournal); err != nil {
		t.Fatalf("read replacement journal mode: %v", err)
	}
	if err := replacement.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&replacementSynchronous); err != nil {
		t.Fatalf("read replacement synchronous mode: %v", err)
	}
	if err := replacement.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&replacementForeignKeys); err != nil {
		t.Fatalf("read replacement foreign-key setting: %v", err)
	}
	if err := replacement.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&replacementBusyTimeout); err != nil {
		t.Fatalf("read replacement busy timeout: %v", err)
	}
	if !strings.EqualFold(replacementJournal, "wal") || replacementSynchronous != 2 || replacementForeignKeys != 1 || replacementBusyTimeout != ledgerBusyTimeout {
		t.Fatalf("replacement SQLCipher pragmas = journal %q, synchronous %d, foreign_keys %d, busy_timeout %d; want wal/2/1/%d",
			replacementJournal, replacementSynchronous, replacementForeignKeys, replacementBusyTimeout, ledgerBusyTimeout)
	}
	if err := replacement.Close(); err != nil {
		t.Fatalf("close replacement SQLCipher connection: %v", err)
	}
	if openConnections := ledger.db.Stats().OpenConnections; openConnections != 0 {
		t.Fatalf("open connections after returning non-idle replacement = %d, want 0", openConnections)
	}
	ledger.db.SetMaxIdleConns(ledgerConnections)

	reserved, approval := prepareApprovedSyntheticDraftOnLedger(t, ledger)
	creator := &recordingDraftCreator{ledger: ledger, expectedPayload: reserved.Payload}
	if _, err := ledger.dispatchDraft(ctx, creator, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); err != nil {
		t.Fatalf("dispatch exact approved synthetic draft through fake adapter: %v", err)
	}
	if creator.calls != 1 || creator.readbackCalls != 1 {
		t.Fatalf("fake adapter create/readback calls = %d/%d, want 1/1", creator.calls, creator.readbackCalls)
	}
	if _, err := ledger.VerifyExecutionReceiptChain(ctx); err != nil {
		t.Fatalf("verify receipt chain before close: %v", err)
	}
	var receiptCount int
	if err := ledger.db.QueryRowContext(ctx, `SELECT count(*) FROM receipts WHERE attempt_id=(SELECT attempt_id FROM execution_attempts WHERE operation_id=?)`, reserved.OperationID).Scan(&receiptCount); err != nil {
		t.Fatalf("count operation receipts before close: %v", err)
	}
	if receiptCount == 0 {
		t.Fatal("approved synthetic operation produced no retained receipt before close")
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close first SQLCipher-backed ledger: %v", err)
	}
	assertSQLCipherConnectorClosed(t, connector)
	markerPath := filepath.Join(markerRoot, executionLedgerPathDigest(databasePath)+".json")
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("read external rollback marker after close: %v", err)
	}
	if filepath.Dir(markerPath) == filepath.Dir(databasePath) {
		t.Fatal("rollback marker is in the database directory, want the separately provisioned sibling root")
	}
	encryptedBytes, err := os.ReadFile(databasePath)
	if err != nil {
		t.Fatalf("read closed SQLCipher database header: %v", err)
	}
	if bytes.HasPrefix(encryptedBytes, []byte("SQLite format 3\x00")) {
		t.Fatal("SQLCipher database has a plaintext SQLite header")
	}
	reopened, reopenedConnector := openSQLCipherLedgerForTest(t, databasePath, markerRoot, reopenKey, true)
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Errorf("close reopened SQLCipher ledger: %v", err)
		}
		assertSQLCipherConnectorClosed(t, reopenedConnector)
	}()

	verification, err := reopened.VerifyExecutionReceiptChain(ctx)
	if err != nil {
		t.Fatalf("verify receipt chain after close/reopen: %v", err)
	}
	if verification.ReceiptsChecked < receiptCount {
		t.Fatalf("reopened receipt count = %d, want at least %d", verification.ReceiptsChecked, receiptCount)
	}
	var operationStatus, attemptStatus, invoiceID string
	if err := reopened.db.QueryRowContext(ctx, `SELECT execution_status FROM operations WHERE operation_id=?`, reserved.OperationID).Scan(&operationStatus); err != nil {
		t.Fatalf("read reopened operation status: %v", err)
	}
	if err := reopened.db.QueryRowContext(ctx, `SELECT attempt.status, observation.provider_invoice_id
		FROM execution_attempts AS attempt
		JOIN provider_observations AS observation ON observation.attempt_id=attempt.attempt_id
		WHERE attempt.operation_id=? AND observation.observation_kind='readback'`, reserved.OperationID).Scan(&attemptStatus, &invoiceID); err != nil {
		t.Fatalf("read reopened attempt result: %v", err)
	}
	if operationStatus != "verified" || attemptStatus != "verified" || invoiceID != "INV2-SYNTHETIC-001" {
		t.Fatalf("reopened synthetic result = operation %q, attempt %q, invoice %q; want verified/verified/INV2-SYNTHETIC-001", operationStatus, attemptStatus, invoiceID)
	}

	replay := &recordingDraftCreator{ledger: reopened, expectedPayload: reserved.Payload}
	if _, err := reopened.dispatchDraft(ctx, replay, approval.ApprovalID, approval.Nonce, reserved.AccountIdentity); !errors.Is(err, ErrApprovalRejected) {
		t.Fatalf("dispatch after close/reopen = %v, want ErrApprovalRejected", err)
	}
	if replay.calls != 0 || replay.readbackCalls != 0 {
		t.Fatalf("replayed fake adapter calls after reopen = create %d/readback %d, want 0/0", replay.calls, replay.readbackCalls)
	}
	if _, err := reopened.VerifyExecutionReceiptChain(ctx); err != nil {
		t.Fatalf("verify receipt chain after denied replay: %v", err)
	}
}

func TestSQLCipherExistingLedgerDoesNotCreateMissingDatabase(t *testing.T) {
	root := t.TempDir()
	databaseDirectory := filepath.Join(root, "ledger")
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated marker root: %v", err)
	}
	databasePath := filepath.Join(databaseDirectory, "missing.db")
	key := bytes.Repeat([]byte{0x3a}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	baseConnector, err := sqlcipher.OpenExistingConnector(databasePath, key)
	if err != nil {
		t.Fatalf("construct open-existing SQLCipher connector: %v", err)
	}
	connector := newObservingSQLCipherConnector(baseConnector)
	if _, err := OpenLedgerWithRuntimeMarkerRootConnector(databasePath, markerRoot, connector); err == nil {
		t.Fatal("open ledger with strict existing connector succeeded for missing file")
	}
	assertSQLCipherConnectorClosed(t, connector)
	if _, err := os.Lstat(databasePath); !os.IsNotExist(err) {
		t.Fatalf("missing ledger path after rejected reopen = %v, want it to remain absent", err)
	}
}

func TestSQLCipherLedgerClosesConnectorAfterMigrationFailure(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	databaseDirectory := filepath.Join(root, "ledger")
	markerRoot := filepath.Join(root, "markers")
	if err := os.MkdirAll(databaseDirectory, 0o700); err != nil {
		t.Fatalf("create isolated ledger directory: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create isolated marker root: %v", err)
	}
	databasePath := filepath.Join(databaseDirectory, "execution.db")
	key := bytes.Repeat([]byte{0x27}, sqlcipher.RequiredKeyBytes)
	defer clear(key)

	seedConnector, err := sqlcipher.NewConnector(databasePath, key)
	if err != nil {
		t.Fatalf("construct SQLCipher seed connector: %v", err)
	}
	seedDB := seedConnector.OpenDB()
	if _, err := seedDB.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		sha256 TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		_ = seedDB.Close()
		_ = seedConnector.Close()
		t.Fatalf("create synthetic migration ledger: %v", err)
	}
	if _, err := seedDB.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, sha256, applied_at)
		VALUES (999, 'future.sql', ?, ?)`, strings.Repeat("a", 64), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		_ = seedDB.Close()
		_ = seedConnector.Close()
		t.Fatalf("write synthetic unsupported migration: %v", err)
	}
	if err := seedDB.Close(); err != nil {
		_ = seedConnector.Close()
		t.Fatalf("close SQLCipher seed database: %v", err)
	}
	if err := seedConnector.Close(); err != nil {
		t.Fatalf("close SQLCipher seed connector: %v", err)
	}

	baseConnector, err := sqlcipher.OpenExistingConnector(databasePath, key)
	if err != nil {
		t.Fatalf("construct open-existing SQLCipher connector: %v", err)
	}
	connector := newObservingSQLCipherConnector(baseConnector)
	ledger, err := OpenLedgerWithRuntimeMarkerRootConnector(databasePath, markerRoot, connector)
	if ledger != nil {
		t.Fatalf("ledger after unsupported migration = %#v, want nil", ledger)
	}
	if !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("open ledger with unsupported migration error = %v, want ErrUnsupportedSchema", err)
	}
	assertSQLCipherConnectorClosed(t, connector)

	// A second open must reach migration validation, proving the failed open
	// released its process lock as well as closing the owned DB and connector.
	retryBaseConnector, err := sqlcipher.OpenExistingConnector(databasePath, key)
	if err != nil {
		t.Fatalf("construct retry SQLCipher connector: %v", err)
	}
	retryConnector := newObservingSQLCipherConnector(retryBaseConnector)
	retryLedger, retryErr := OpenLedgerWithRuntimeMarkerRootConnector(databasePath, markerRoot, retryConnector)
	if retryLedger != nil {
		t.Fatalf("retry ledger after unsupported migration = %#v, want nil", retryLedger)
	}
	if !errors.Is(retryErr, ErrUnsupportedSchema) {
		t.Fatalf("retry open error = %v, want ErrUnsupportedSchema rather than a held process lock", retryErr)
	}
	assertSQLCipherConnectorClosed(t, retryConnector)
}

func openSQLCipherLedgerForTest(t *testing.T, databasePath, markerRoot string, key []byte, existing bool) (*Ledger, *observingSQLCipherConnector) {
	t.Helper()
	var (
		baseConnector *sqlcipher.Connector
		err           error
	)
	if existing {
		baseConnector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	} else {
		baseConnector, err = sqlcipher.NewConnector(databasePath, key)
	}
	if err != nil {
		t.Fatalf("construct SQLCipher connector (existing=%t): %v", existing, err)
	}
	connector := newObservingSQLCipherConnector(baseConnector)
	ledger, err := OpenLedgerWithRuntimeMarkerRootConnector(databasePath, markerRoot, connector)
	if err != nil {
		assertSQLCipherConnectorClosed(t, connector)
		t.Fatalf("open ledger through SQLCipher connector (existing=%t): %v", existing, err)
	}
	t.Cleanup(func() {
		if err := ledger.Close(); err != nil {
			t.Errorf("close SQLCipher test ledger: %v", err)
		}
		assertSQLCipherConnectorClosed(t, connector)
	})
	return ledger, connector
}

func assertSQLCipherConnectorClosed(t *testing.T, connector *observingSQLCipherConnector) {
	t.Helper()
	connector.mu.Lock()
	closed := connector.closed
	openAtClose := connector.openAtClose
	connector.mu.Unlock()
	if !closed {
		t.Fatal("ledger did not close its owned SQLCipher connector")
	}
	if openAtClose != 0 {
		t.Fatalf("ledger closed SQLCipher connector with %d database connections still open", openAtClose)
	}
	if connection, err := connector.Connect(context.Background()); !errors.Is(err, sqlcipher.ErrConnectorClosed) {
		if connection != nil {
			_ = connection.Close()
		}
		t.Fatalf("SQLCipher connector after ledger close/open failure returned connection %v, error %v; want ErrConnectorClosed", connection, err)
	}
}

type observingSQLCipherConnector struct {
	base        *sqlcipher.Connector
	mu          sync.Mutex
	active      int
	openAtClose int
	closed      bool
}

func newObservingSQLCipherConnector(base *sqlcipher.Connector) *observingSQLCipherConnector {
	return &observingSQLCipherConnector{base: base}
}

func (connector *observingSQLCipherConnector) Connect(ctx context.Context) (driver.Conn, error) {
	connector.mu.Lock()
	defer connector.mu.Unlock()
	if connector.closed {
		return nil, sqlcipher.ErrConnectorClosed
	}
	connection, err := connector.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	connector.active++
	return &observingSQLCipherConn{Conn: connection, owner: connector}, nil
}

func (connector *observingSQLCipherConnector) Driver() driver.Driver {
	return connector.base.Driver()
}

func (connector *observingSQLCipherConnector) Close() error {
	connector.mu.Lock()
	defer connector.mu.Unlock()
	if connector.closed {
		return nil
	}
	connector.openAtClose = connector.active
	connector.closed = true
	return connector.base.Close()
}

type observingSQLCipherConn struct {
	driver.Conn
	owner     *observingSQLCipherConnector
	closeOnce sync.Once
	closeErr  error
}

func (connection *observingSQLCipherConn) Close() error {
	connection.closeOnce.Do(func() {
		connection.closeErr = connection.Conn.Close()
		connection.owner.mu.Lock()
		connection.owner.active--
		connection.owner.mu.Unlock()
	})
	return connection.closeErr
}

func (connection *observingSQLCipherConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	beginner, ok := connection.Conn.(driver.ConnBeginTx)
	if !ok {
		return nil, errors.New("SQLCipher connection does not support context-aware transactions")
	}
	return beginner.BeginTx(ctx, options)
}

func (connection *observingSQLCipherConn) ExecContext(ctx context.Context, query string, arguments []driver.NamedValue) (driver.Result, error) {
	execer, ok := connection.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return execer.ExecContext(ctx, query, arguments)
}

var _ driver.Connector = (*observingSQLCipherConnector)(nil)
var _ driver.Conn = (*observingSQLCipherConn)(nil)
var _ driver.ConnBeginTx = (*observingSQLCipherConn)(nil)
var _ driver.ExecerContext = (*observingSQLCipherConn)(nil)

func prepareApprovedSyntheticDraftOnLedger(t *testing.T, ledger *Ledger) (reservedDraft, draftApproval) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	input := testDraftInput()
	if _, err := ledger.db.ExecContext(ctx, `INSERT INTO policies(policy_id, version, canonical_json, sha256, recorded_at)
		VALUES ('policy_draft_test', 1, '{}', ?, ?)`, strings.Repeat("c", 64), now); err != nil {
		t.Fatalf("insert synthetic policy: %v", err)
	}
	content := []byte("Synthetic agreement evidence supports the draft.")
	sourceDigest := sha256.Sum256(content)
	sourceSHA := hex.EncodeToString(sourceDigest[:])
	source := SyntheticSessionSource{
		SourceID: "src_synthetic", Filename: "agreement.txt", ContentType: "text/plain; charset=utf-8",
		Content: content, ByteLength: len(content), SHA256: sourceSHA,
		ProjectID: "project-synthetic", AgreementID: "agreement-synthetic", CreatedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionSource(ctx, source, "extracted", true); err != nil {
		t.Fatalf("import synthetic source: %v", err)
	}
	assertion := SyntheticSessionAssertion{
		AssertionID: "ast_synthetic", Version: 1, ProjectID: "project-synthetic", AgreementID: "agreement-synthetic",
		Predicate: "Hourly rate", Value: "150 USD per hour", ValidFrom: "2026-01-01",
		OwnerValidation: "accepted_by_owner", EvidenceSpanID: "spn_synthetic", SpanStartByte: 0,
		SpanEndByte: len(content), SpanQuote: string(content), SpanCreatedAt: now,
		SourceID: source.SourceID, SourceSHA256: sourceSHA, RecordedAt: now,
	}
	if _, err := ledger.ImportSyntheticSessionAssertions(ctx, source.SourceID, []SyntheticSessionAssertion{assertion}, true); err != nil {
		t.Fatalf("import synthetic accepted assertion: %v", err)
	}
	reserved, err := ledger.reserveDraft(ctx, draftReservation{
		Input: input, AccountIdentity: "paypal-sandbox:synthetic-merchant", PolicyID: "policy_draft_test", PolicyVersion: 1,
		Evidence: []assertionVersion{{AssertionID: assertion.AssertionID, Version: assertion.Version}}, SyntheticOnlyConfirmed: true,
	})
	if err != nil {
		t.Fatalf("reserve exact synthetic draft: %v", err)
	}
	proof, err := syntheticDraftOwnerProof(ctx, ledger, reserved.OperationID)
	if err != nil {
		t.Fatalf("create one-use synthetic exact-action owner proof: %v", err)
	}
	approval, err := ledger.approveDraftWithVerifiedOwnerAction(ctx, reserved.OperationID, time.Now().UTC().Add(5*time.Minute), proof, syntheticDraftApprovalBindingValidator)
	if err != nil {
		t.Fatalf("approve synthetic exact action: %v", err)
	}
	if err := seedSyntheticDispatchGateFixtures(ctx, ledger.db, reserved.OperationID); err != nil {
		t.Fatalf("seed synthetic gate receipt fixtures: %v", err)
	}
	return reserved, approval
}

var _ draftCreator = (*recordingDraftCreator)(nil)
