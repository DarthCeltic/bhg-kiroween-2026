package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/migrations"
)

func TestOpenLedgerMigratesAndConfiguresEverySQLiteConnection(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(synthetic test path) error = %v", err)
	}
	defer ledger.Close()

	var version int
	var migrationName string
	if err := ledger.db.QueryRow("SELECT version, name FROM schema_migrations ORDER BY version DESC LIMIT 1").Scan(&version, &migrationName); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if version != 14 || migrationName != ledgerCurrentMigration {
		t.Fatalf("latest migration = %d/%q, want 14/%q", version, migrationName, ledgerCurrentMigration)
	}

	connections := make([]*sql.Conn, 0, ledgerConnections)
	defer func() {
		for _, conn := range connections {
			_ = conn.Close()
		}
	}()
	for i := 0; i < ledgerConnections; i++ {
		conn, err := ledger.db.Conn(context.Background())
		if err != nil {
			t.Fatalf("acquire pooled SQLite connection %d: %v", i, err)
		}
		connections = append(connections, conn)
	}
	for i, conn := range connections {
		var journal string
		var synchronous, foreignKeys, busyTimeout int
		if err := conn.QueryRowContext(context.Background(), "PRAGMA journal_mode").Scan(&journal); err != nil {
			t.Fatalf("connection %d journal mode: %v", i, err)
		}
		if err := conn.QueryRowContext(context.Background(), "PRAGMA synchronous").Scan(&synchronous); err != nil {
			t.Fatalf("connection %d synchronous mode: %v", i, err)
		}
		if err := conn.QueryRowContext(context.Background(), "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
			t.Fatalf("connection %d foreign keys: %v", i, err)
		}
		if err := conn.QueryRowContext(context.Background(), "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
			t.Fatalf("connection %d busy timeout: %v", i, err)
		}
		if !strings.EqualFold(journal, "wal") || synchronous != 2 || foreignKeys != 1 || busyTimeout != ledgerBusyTimeout {
			t.Errorf("connection %d pragmas = journal %q, synchronous %d, foreign_keys %d, busy_timeout %d", i, journal, synchronous, foreignKeys, busyTimeout)
		}
	}

	var integrity string
	if err := connections[0].QueryRowContext(context.Background(), "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("SQLite integrity_check = %q, err %v; want ok", integrity, err)
	}
	var triggerCount int
	if err := connections[0].QueryRowContext(context.Background(), "SELECT count(*) FROM sqlite_master WHERE type='trigger'").Scan(&triggerCount); err != nil {
		t.Fatalf("count append-only triggers: %v", err)
	}
	if triggerCount < 10 {
		t.Fatalf("append-only triggers = %d, want at least 10", triggerCount)
	}
}

func TestOpenLedgerUpgradesVersionOneThroughAllPayPalReceiptMigrations(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	dsn, err := ledgerDSN(ledgerPath)
	if err != nil {
		t.Fatalf("ledgerDSN(version-one fixture) error = %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("sql.Open(version-one fixture) error = %v", err)
	}
	initialSchema, err := migrations.Files.ReadFile(ledgerFirstMigration)
	if err != nil {
		t.Fatalf("read initial schema fixture: %v", err)
	}
	digest := sha256.Sum256(initialSchema)
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, sha256 TEXT NOT NULL, applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create version-one migration history: %v", err)
	}
	if _, err := db.Exec(string(initialSchema)); err != nil {
		t.Fatalf("apply version-one schema fixture: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, name, sha256, applied_at) VALUES (1, ?, ?, ?)`,
		ledgerFirstMigration, hex.EncodeToString(digest[:]), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("record version-one migration: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close version-one fixture: %v", err)
	}
	if err := writeRuntimeMarker(ledgerPath+".runtime-marker.json", ledgerPath, 0); err != nil {
		t.Fatalf("write matching version-one runtime marker: %v", err)
	}

	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(version-one upgrade) error = %v", err)
	}
	defer ledger.Close()
	var version int
	var migrationName string
	if err := ledger.db.QueryRow("SELECT version, name FROM schema_migrations ORDER BY version DESC LIMIT 1").Scan(&version, &migrationName); err != nil {
		t.Fatalf("read upgraded migration: %v", err)
	}
	if version != 14 || migrationName != ledgerCurrentMigration {
		t.Fatalf("upgraded migration = %d/%q, want 14/%q", version, migrationName, ledgerCurrentMigration)
	}
	var tableCount int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='paypal_scope_checks'`).Scan(&tableCount); err != nil {
		t.Fatalf("check upgraded PayPal scope receipt table: %v", err)
	}
	if tableCount != 1 {
		t.Fatalf("PayPal scope receipt table count = %d, want 1", tableCount)
	}
	if err := ledger.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='paypal_invoice_read_checks'`).Scan(&tableCount); err != nil {
		t.Fatalf("check upgraded PayPal invoice-read receipt table: %v", err)
	}
	if tableCount != 1 {
		t.Fatalf("PayPal invoice-read receipt table count = %d, want 1", tableCount)
	}
	var invoiceManageColumnCount int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM pragma_table_info('paypal_scope_checks') WHERE name='invoice_manage'`).Scan(&invoiceManageColumnCount); err != nil {
		t.Fatalf("check upgraded PayPal invoice-manage scope column: %v", err)
	}
	if invoiceManageColumnCount != 1 {
		t.Fatalf("PayPal invoice-manage column count = %d, want 1", invoiceManageColumnCount)
	}
	for _, table := range []string{"paypal_merchant_authority_receipts", "paypal_merchant_authority_revocations"} {
		if err := ledger.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&tableCount); err != nil || tableCount != 1 {
			t.Fatalf("PayPal authority table %q count = %d, err %v; want 1", table, tableCount, err)
		}
	}
}

func TestOpenLedgerUpgradesVersionTwelveThroughSourceScopeProofSchemaFourteen(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	dsn, err := ledgerDSN(ledgerPath)
	if err != nil {
		t.Fatalf("ledgerDSN(version-twelve fixture) error = %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("sql.Open(version-twelve fixture) error = %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, sha256 TEXT NOT NULL, applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create migration history: %v", err)
	}
	available, err := availableMigrations()
	if err != nil {
		t.Fatalf("availableMigrations(version-twelve fixture) error = %v", err)
	}
	migrationTime := time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	for _, migration := range available {
		if migration.version > 12 {
			break
		}
		if _, err := db.Exec(string(migration.schema)); err != nil {
			t.Fatalf("apply migration %s: %v", migration.name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, name, sha256, applied_at) VALUES (?, ?, ?, ?)`,
			migration.version, migration.name, migration.checksum, migrationTime); err != nil {
			t.Fatalf("record migration %s: %v", migration.name, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close version-twelve fixture: %v", err)
	}
	if err := writeRuntimeMarker(ledgerPath+".runtime-marker.json", ledgerPath, 0); err != nil {
		t.Fatalf("write matching version-twelve runtime marker: %v", err)
	}

	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(version-twelve upgrade) error = %v", err)
	}
	defer ledger.Close()
	var version int
	var migrationName string
	if err := ledger.db.QueryRow(`SELECT version, name FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&version, &migrationName); err != nil {
		t.Fatalf("read upgraded migration: %v", err)
	}
	if version != 14 || migrationName != ledgerCurrentMigration {
		t.Fatalf("upgraded migration = %d/%q, want 14/%q", version, migrationName, ledgerCurrentMigration)
	}
	for _, table := range []string{"paypal_merchant_authority_receipts", "paypal_merchant_authority_revocations"} {
		var count int
		if err := ledger.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&count); err != nil || count != 1 {
			t.Fatalf("upgraded authority table %q count = %d, err %v; want 1", table, count, err)
		}
	}
}

func TestOpenLedgerUpgradesVersionThirteenToSourceScopeProofSchemaFourteen(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	dsn, err := ledgerDSN(ledgerPath)
	if err != nil {
		t.Fatalf("ledgerDSN(version-thirteen fixture) error = %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("sql.Open(version-thirteen fixture) error = %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, sha256 TEXT NOT NULL, applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create version-thirteen migration history: %v", err)
	}
	available, err := availableMigrations()
	if err != nil {
		t.Fatalf("availableMigrations(version-thirteen fixture) error = %v", err)
	}
	migrationTime := time.Date(2026, time.November, 6, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	for _, migration := range available {
		if migration.version > 13 {
			break
		}
		if _, err := db.Exec(string(migration.schema)); err != nil {
			t.Fatalf("apply migration %s: %v", migration.name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, name, sha256, applied_at) VALUES (?, ?, ?, ?)`,
			migration.version, migration.name, migration.checksum, migrationTime); err != nil {
			t.Fatalf("record migration %s: %v", migration.name, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close version-thirteen fixture: %v", err)
	}
	if err := writeRuntimeMarker(ledgerPath+".runtime-marker.json", ledgerPath, 0); err != nil {
		t.Fatalf("write matching version-thirteen runtime marker: %v", err)
	}

	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(version-thirteen upgrade) error = %v", err)
	}
	defer ledger.Close()
	var version int
	var migrationName string
	if err := ledger.db.QueryRow(`SELECT version, name FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&version, &migrationName); err != nil {
		t.Fatalf("read upgraded migration: %v", err)
	}
	if version != 14 || migrationName != ledgerCurrentMigration {
		t.Fatalf("upgraded migration = %d/%q, want 14/%q", version, migrationName, ledgerCurrentMigration)
	}
	for _, table := range []string{"source_scope_proof_receipts", "source_scope_proof_invalidations"} {
		var count int
		if err := ledger.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&count); err != nil || count != 1 {
			t.Fatalf("upgraded proof table %q count = %d, err %v; want 1", table, count, err)
		}
	}
}

func TestOpenLedgerProjectScopeMigrationPreservesLegacyEvidenceReferences(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	dsn, err := ledgerDSN(ledgerPath)
	if err != nil {
		t.Fatalf("ledgerDSN(project-scope fixture) error = %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("sql.Open(project-scope fixture) error = %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, sha256 TEXT NOT NULL, applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create migration history: %v", err)
	}
	migrationTime := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	available, err := availableMigrations()
	if err != nil {
		t.Fatalf("availableMigrations(project-scope fixture) error = %v", err)
	}
	for _, migration := range available {
		if migration.version > 5 {
			break
		}
		if _, err := db.Exec(string(migration.schema)); err != nil {
			t.Fatalf("apply migration %s: %v", migration.name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, name, sha256, applied_at) VALUES (?, ?, ?, ?)`,
			migration.version, migration.name, migration.checksum, migrationTime); err != nil {
			t.Fatalf("record migration %s: %v", migration.name, err)
		}
	}

	legacyBytes := []byte("Legacy synthetic project-scoped evidence.")
	legacyDigest := sha256.Sum256(legacyBytes)
	legacySHA := hex.EncodeToString(legacyDigest[:])
	if _, err := db.Exec(`INSERT INTO sources(
		source_id, filename, content_type, raw_bytes, byte_length, sha256, extraction_state,
		counterparty_hint, agreement_id, created_at
	) VALUES ('src_legacy', 'legacy.txt', 'text/plain', ?, ?, ?, 'extracted', '', 'shared-agreement', ?)`,
		legacyBytes, len(legacyBytes), legacySHA, migrationTime); err != nil {
		t.Fatalf("insert legacy source: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO source_spans(span_id, source_id, start_byte, end_byte, quote_text, created_at)
		VALUES ('spn_legacy', 'src_legacy', 0, ?, ?, ?)`, len(legacyBytes), string(legacyBytes), migrationTime); err != nil {
		t.Fatalf("insert legacy source span: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO assertions(
		assertion_id, agreement_id, predicate, predicate_key, value_text, version, valid_from, valid_until,
		supersedes_assertion_id, owner_validation, evidence_span_id, source_id, source_sha256, recorded_at
	) VALUES ('ast_legacy', 'shared-agreement', 'hourly rate', 'hourly_rate', 'USD 75', 1, '', '', NULL,
		'accepted_by_owner', 'spn_legacy', 'src_legacy', ?, ?)`, legacySHA, migrationTime); err != nil {
		t.Fatalf("insert legacy assertion: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO conflicts(conflict_id, agreement_id, predicate_key, status, created_at)
		VALUES ('cnf_legacy', 'shared-agreement', 'hourly_rate', 'open', ?)`, migrationTime); err != nil {
		t.Fatalf("insert legacy conflict: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO conflict_assertions(conflict_id, assertion_id)
		VALUES ('cnf_legacy', 'ast_legacy')`); err != nil {
		t.Fatalf("bind legacy conflict assertion: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close pre-migration fixture: %v", err)
	}
	if err := writeRuntimeMarker(ledgerPath+".runtime-marker.json", ledgerPath, 0); err != nil {
		t.Fatalf("write matching pre-migration runtime marker: %v", err)
	}

	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(project-scope upgrade) error = %v", err)
	}
	defer ledger.Close()
	var sourceProject, assertionProject, conflictProject string
	if err := ledger.db.QueryRow(`SELECT project_id FROM sources WHERE source_id='src_legacy'`).Scan(&sourceProject); err != nil {
		t.Fatalf("read migrated source project: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT project_id FROM assertions WHERE assertion_id='ast_legacy'`).Scan(&assertionProject); err != nil {
		t.Fatalf("read migrated assertion project: %v", err)
	}
	if err := ledger.db.QueryRow(`SELECT project_id FROM conflicts WHERE conflict_id='cnf_legacy'`).Scan(&conflictProject); err != nil {
		t.Fatalf("read migrated conflict project: %v", err)
	}
	if sourceProject != "" || assertionProject != "" || conflictProject != "" {
		t.Fatalf("legacy project values = %q/%q/%q, want empty legacy scope", sourceProject, assertionProject, conflictProject)
	}
	var preservedRelations int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM conflict_assertions AS ca
		JOIN assertions AS a ON a.assertion_id=ca.assertion_id
		JOIN conflicts AS c ON c.conflict_id=ca.conflict_id
		WHERE ca.conflict_id='cnf_legacy' AND a.assertion_id='ast_legacy'`).Scan(&preservedRelations); err != nil || preservedRelations != 1 {
		t.Fatalf("preserved assertion/conflict relation = %d, error %v; want 1", preservedRelations, err)
	}

	insertProjectAssertion := func(sourceID, spanID, assertionID, projectID, value string) {
		t.Helper()
		content := []byte("Synthetic source for " + projectID)
		digest := sha256.Sum256(content)
		sha := hex.EncodeToString(digest[:])
		if _, err := ledger.db.Exec(`INSERT INTO sources(
			source_id, filename, content_type, raw_bytes, byte_length, sha256, extraction_state,
			counterparty_hint, project_id, agreement_id, created_at
		) VALUES (?, 'project.txt', 'text/plain', ?, ?, ?, 'extracted', '', ?, 'shared-agreement', ?)`,
			sourceID, content, len(content), sha, projectID, migrationTime); err != nil {
			t.Fatalf("insert source for %s: %v", projectID, err)
		}
		if _, err := ledger.db.Exec(`INSERT INTO source_spans(span_id, source_id, start_byte, end_byte, quote_text, created_at)
			VALUES (?, ?, 0, ?, ?, ?)`, spanID, sourceID, len(content), string(content), migrationTime); err != nil {
			t.Fatalf("insert span for %s: %v", projectID, err)
		}
		if _, err := ledger.db.Exec(`INSERT INTO assertions(
			assertion_id, project_id, agreement_id, predicate, predicate_key, value_text, version, valid_from,
			valid_until, supersedes_assertion_id, owner_validation, evidence_span_id, source_id, source_sha256, recorded_at
		) VALUES (?, ?, 'shared-agreement', 'hourly rate', 'hourly_rate', ?, 1, '', '', NULL, 'accepted_by_owner', ?, ?, ?, ?)`,
			assertionID, projectID, value, spanID, sourceID, sha, migrationTime); err != nil {
			t.Fatalf("insert assertion for %s: %v", projectID, err)
		}
	}
	insertProjectAssertion("src_alpha", "spn_alpha", "ast_alpha", "project-alpha", "USD 90")
	insertProjectAssertion("src_beta", "spn_beta", "ast_beta", "project-beta", "USD 120")
	var isolatedAssertions int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM assertions WHERE agreement_id='shared-agreement' AND predicate_key='hourly_rate' AND version=1`).Scan(&isolatedAssertions); err != nil || isolatedAssertions != 3 {
		t.Fatalf("same agreement/predicate/version across legacy and projects = %d, error %v; want 3", isolatedAssertions, err)
	}
	rows, err := ledger.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatalf("check migrated foreign keys: %v", err)
	}
	defer rows.Close()
	if rows.Next() {
		var table string
		var rowID sql.NullInt64
		var parent string
		var foreignKeyID int
		if err := rows.Scan(&table, &rowID, &parent, &foreignKeyID); err != nil {
			t.Fatalf("read foreign-key violation: %v", err)
		}
		t.Fatalf("migration left foreign-key violation in %s referencing %s (row %v, key %d)", table, parent, rowID, foreignKeyID)
	}
}

func TestOpenLedgerPreservesPayPalScopeReceiptWhenRenamingDraftCreate(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	dsn, err := ledgerDSN(ledgerPath)
	if err != nil {
		t.Fatalf("ledgerDSN(version-four fixture) error = %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("sql.Open(version-four fixture) error = %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, sha256 TEXT NOT NULL, applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create version-four migration history: %v", err)
	}
	migrationTime := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	migrationsToApply, err := availableMigrations()
	if err != nil {
		t.Fatalf("availableMigrations(version-four fixture) error = %v", err)
	}
	for _, migration := range migrationsToApply {
		if migration.version > 4 {
			break
		}
		if _, err := db.Exec(string(migration.schema)); err != nil {
			t.Fatalf("apply version-four fixture migration %s: %v", migration.name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, name, sha256, applied_at) VALUES (?, ?, ?, ?)`,
			migration.version, migration.name, migration.checksum, migrationTime); err != nil {
			t.Fatalf("record version-four fixture migration %s: %v", migration.name, err)
		}
	}
	const checkID = "psc_00000000000000000000000000000001"
	credentialSHA := paypalCredentialFingerprint("synthetic-client-id")
	status := PayPalSandboxScopeStatus{
		CheckID: checkID, CheckedAt: time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC),
		InvoiceRead: true, InvoiceManage: true, credentialFingerprintSHA256: credentialSHA,
	}
	status.EvidenceSHA256 = payPalScopeEvidenceDigest(status, credentialSHA)
	if _, err := db.Exec(`INSERT INTO paypal_scope_checks(
		check_id, environment, credential_fingerprint_sha256, invoice_read, draft_create, evidence_sha256, checked_at
	) VALUES (?, 'sandbox', ?, ?, ?, ?, ?)`, checkID, credentialSHA,
		boolAsSQLiteInt(status.InvoiceRead), boolAsSQLiteInt(status.InvoiceManage), status.EvidenceSHA256,
		status.CheckedAt.Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("insert synthetic legacy PayPal scope receipt: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close version-four fixture: %v", err)
	}
	if err := writeRuntimeMarker(ledgerPath+".runtime-marker.json", ledgerPath, 0); err != nil {
		t.Fatalf("write matching version-four runtime marker: %v", err)
	}

	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(version-four scope migration) error = %v", err)
	}
	defer ledger.Close()
	got, err := ledger.latestPayPalSandboxScopeCheck(context.Background(), credentialSHA)
	if err != nil {
		t.Fatalf("latestPayPalSandboxScopeCheck(migrated legacy receipt) error = %v, want the prior receipt to remain verifiable", err)
	}
	if got.CheckID != status.CheckID || !got.InvoiceRead || !got.InvoiceManage || got.EvidenceSHA256 != status.EvidenceSHA256 {
		t.Errorf("latestPayPalSandboxScopeCheck(migrated legacy receipt) = %#v, want preserved booleans, receipt identity, and digest", got)
	}
}

func TestOpenLedgerStoresRuntimeMarkerOutsideDatabaseDirectory(t *testing.T) {
	configRoot := filepath.Join(t.TempDir(), "isolated-user-config")
	switch runtime.GOOS {
	case "windows":
		t.Setenv("APPDATA", configRoot)
	case "darwin":
		t.Setenv("HOME", configRoot)
	default:
		t.Setenv("XDG_CONFIG_HOME", configRoot)
	}
	ledgerPath := filepath.Join(t.TempDir(), "database", "execution.db")
	ledger, err := OpenLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(default runtime marker path) error = %v", err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close synthetic ledger: %v", err)
	}
	markerPath, err := runtimeMarkerPath(ledgerPath)
	if err != nil {
		t.Fatalf("resolve runtime marker path: %v", err)
	}
	if strings.HasPrefix(strings.ToLower(markerPath), strings.ToLower(filepath.Dir(ledgerPath))+string(os.PathSeparator)) {
		t.Fatalf("runtime marker %q is inside the database directory", markerPath)
	}
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("runtime marker was not persisted at %q: %v", markerPath, err)
	}
}

func TestOpenLedgerWithRuntimeMarkerRootUsesPreprovisionedSibling(t *testing.T) {
	root := t.TempDir()
	ledgerDirectory := filepath.Join(root, "BHGProtectedService")
	markerRoot := filepath.Join(root, "BHGProtectedServiceRuntime")
	if err := os.MkdirAll(ledgerDirectory, 0o700); err != nil {
		t.Fatalf("create ledger directory: %v", err)
	}
	if err := os.MkdirAll(markerRoot, 0o700); err != nil {
		t.Fatalf("create marker root: %v", err)
	}
	ledgerPath := filepath.Join(ledgerDirectory, "execution.db")
	ledger, err := OpenLedgerWithRuntimeMarkerRoot(ledgerPath, markerRoot)
	if err != nil {
		t.Fatalf("OpenLedgerWithRuntimeMarkerRoot() error = %v", err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger: %v", err)
	}
	absoluteLedgerPath, err := filepath.Abs(ledgerPath)
	if err != nil {
		t.Fatalf("resolve ledger path: %v", err)
	}
	markerPath := filepath.Join(markerRoot, executionLedgerPathDigest(absoluteLedgerPath)+".json")
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("runtime marker was not persisted in its pre-provisioned root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ledgerDirectory, filepath.Base(markerPath))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("runtime marker unexpectedly appeared in the database directory: %v", err)
	}
}

func TestOpenLedgerWithRuntimeMarkerRootRejectsUnprovisionedOrNestedRoots(t *testing.T) {
	root := t.TempDir()
	ledgerDirectory := filepath.Join(root, "BHGProtectedService")
	if err := os.MkdirAll(ledgerDirectory, 0o700); err != nil {
		t.Fatalf("create ledger directory: %v", err)
	}
	ledgerPath := filepath.Join(ledgerDirectory, "execution.db")
	missingMarkerRoot := filepath.Join(root, "BHGProtectedServiceRuntime")
	if _, err := OpenLedgerWithRuntimeMarkerRoot(ledgerPath, missingMarkerRoot); err == nil {
		t.Fatal("OpenLedgerWithRuntimeMarkerRoot() accepted a missing marker root")
	}
	if _, err := os.Stat(missingMarkerRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening ledger created its marker root: %v", err)
	}

	nestedMarkerRoot := filepath.Join(ledgerDirectory, "runtime")
	if err := os.MkdirAll(nestedMarkerRoot, 0o700); err != nil {
		t.Fatalf("create nested marker root: %v", err)
	}
	if _, err := OpenLedgerWithRuntimeMarkerRoot(ledgerPath, nestedMarkerRoot); !errors.Is(err, ErrInvalidRuntimeMarkerRoot) {
		t.Fatalf("OpenLedgerWithRuntimeMarkerRoot(nested root) error = %v, want ErrInvalidRuntimeMarkerRoot", err)
	}
}

func TestLedgerSerializesProcessesAndRecoversMayHaveSentAsUnknown(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(first process) error = %v", err)
	}
	t.Cleanup(func() { _ = ledger.Close() })
	if _, err := openSyntheticLedger(ledgerPath); !errors.Is(err, ErrLedgerAlreadyOpen) {
		t.Fatalf("OpenLedger(second process) error = %v, want ErrLedgerAlreadyOpen", err)
	}
	seedMayHaveSentAttempt(t, ledger)
	if _, err := ledger.db.Exec(`UPDATE execution_attempts SET status='verified' WHERE attempt_id='att_synthetic'`); err == nil {
		t.Fatal("attempt state jumped from may_have_sent directly to verified")
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close first ledger: %v", err)
	}

	restarted, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(restarted process) error = %v", err)
	}
	defer restarted.Close()
	var attemptStatus, operationStatus string
	if err := restarted.db.QueryRow(`SELECT status FROM execution_attempts WHERE attempt_id='att_synthetic'`).Scan(&attemptStatus); err != nil {
		t.Fatalf("read recovered attempt: %v", err)
	}
	if err := restarted.db.QueryRow(`SELECT execution_status FROM operations WHERE operation_id='op_synthetic'`).Scan(&operationStatus); err != nil {
		t.Fatalf("read recovered operation: %v", err)
	}
	if attemptStatus != "unknown" || operationStatus != "unknown" {
		t.Fatalf("recovered status = attempt %q operation %q, want unknown/unknown", attemptStatus, operationStatus)
	}
	var recoveryEvents, startupEpoch, restoreQuarantined int
	if err := restarted.db.QueryRow(`SELECT count(*) FROM history_events WHERE event_kind='attempt.recovered_unknown'`).Scan(&recoveryEvents); err != nil {
		t.Fatalf("count recovery history events: %v", err)
	}
	if err := restarted.db.QueryRow(`SELECT startup_epoch FROM runtime_state WHERE id=1`).Scan(&startupEpoch); err != nil {
		t.Fatalf("read startup epoch: %v", err)
	}
	if err := restarted.db.QueryRow(`SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&restoreQuarantined); err != nil {
		t.Fatalf("read restore quarantine state: %v", err)
	}
	if recoveryEvents != 1 || startupEpoch != 2 || restoreQuarantined != 0 {
		t.Fatalf("recovery events/epoch/quarantine = %d/%d/%d, want 1/2/0", recoveryEvents, startupEpoch, restoreQuarantined)
	}
	verifyHistoryChain(t, restarted.db)
}

func TestLedgerRestoreQuarantinesWhenDatabaseEpochRollsBack(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	markerPath := ledgerPath + ".runtime-marker.json"
	first, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("open initial synthetic ledger: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close initial synthetic ledger: %v", err)
	}
	backup, err := os.ReadFile(ledgerPath)
	if err != nil {
		t.Fatalf("read synthetic database backup: %v", err)
	}

	second, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("open synthetic ledger before rollback: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatalf("close synthetic ledger before rollback: %v", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(ledgerPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("remove SQLite sidecar %s: %v", suffix, err)
		}
	}
	if err := os.WriteFile(ledgerPath, backup, 0o600); err != nil {
		t.Fatalf("restore synthetic database snapshot: %v", err)
	}

	restored, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("open restored synthetic ledger: %v", err)
	}
	defer restored.Close()
	var quarantined int
	var reason string
	if err := restored.db.QueryRow(`SELECT restore_quarantined, quarantine_reason FROM runtime_state WHERE id=1`).Scan(&quarantined, &reason); err != nil {
		t.Fatalf("read restored ledger quarantine: %v", err)
	}
	if quarantined != 1 || reason != "database startup epoch differs from runtime high-water mark" {
		t.Fatalf("restored ledger quarantine = %d/%q", quarantined, reason)
	}
	var events int
	if err := restored.db.QueryRow(`SELECT count(*) FROM history_events WHERE event_kind='runtime.restore_quarantined'`).Scan(&events); err != nil || events != 1 {
		t.Fatalf("restore quarantine history events = %d, err %v; want 1", events, err)
	}
	verifyHistoryChain(t, restored.db)
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("runtime high-water marker missing after quarantine: %v", err)
	}
}

func TestLedgerMissingRuntimeMarkerQuarantinesExistingDatabase(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("open synthetic ledger: %v", err)
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close synthetic ledger: %v", err)
	}
	if err := os.Remove(ledgerPath + ".runtime-marker.json"); err != nil {
		t.Fatalf("remove synthetic runtime marker: %v", err)
	}

	reopened, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("reopen synthetic ledger with missing marker: %v", err)
	}
	defer reopened.Close()
	var quarantined int
	var reason string
	if err := reopened.db.QueryRow(`SELECT restore_quarantined, quarantine_reason FROM runtime_state WHERE id=1`).Scan(&quarantined, &reason); err != nil {
		t.Fatalf("read missing-marker quarantine: %v", err)
	}
	if quarantined != 1 || reason != "runtime marker missing; restore state cannot be established" {
		t.Fatalf("missing-marker quarantine = %d/%q", quarantined, reason)
	}
	status, err := reopened.RestoreQuarantined(context.Background())
	if err != nil || !status {
		t.Fatalf("RestoreQuarantined() = %t, err %v; want true/nil", status, err)
	}
}

func TestLedgerRejectsChangesToImmutableEvidenceAndDetectsMigrationDrift(t *testing.T) {
	ledgerPath := filepath.Join(t.TempDir(), "execution.db")
	ledger, err := openSyntheticLedger(ledgerPath)
	if err != nil {
		t.Fatalf("OpenLedger(synthetic test path) error = %v", err)
	}
	content := []byte("Synthetic owner-provided terms.")
	digest := sha256.Sum256(content)
	_, err = ledger.db.Exec(`INSERT INTO sources(source_id, filename, content_type, raw_bytes, byte_length, sha256, extraction_state, created_at)
		VALUES ('src_synthetic', 'terms.txt', 'text/plain; charset=utf-8', ?, ?, ?, 'extracted', ?)`, content, len(content), hex.EncodeToString(digest[:]), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatalf("insert synthetic source: %v", err)
	}
	if _, err := ledger.db.Exec(`UPDATE sources SET filename='changed.txt' WHERE source_id='src_synthetic'`); err == nil {
		t.Fatal("updating immutable source metadata unexpectedly succeeded")
	}
	if _, err := ledger.db.Exec(`UPDATE sources SET extraction_state='failed' WHERE source_id='src_synthetic'`); err != nil {
		t.Fatalf("record extraction state transition: %v", err)
	}
	var extractionEvents int
	if err := ledger.db.QueryRow(`SELECT count(*) FROM source_extraction_events WHERE source_id='src_synthetic'`).Scan(&extractionEvents); err != nil || extractionEvents != 1 {
		t.Fatalf("source extraction transition events = %d, err %v; want 1 event", extractionEvents, err)
	}
	if _, err := ledger.db.Exec(`DELETE FROM sources WHERE source_id='src_synthetic'`); err == nil {
		t.Fatal("deleting retained source unexpectedly succeeded")
	}
	if err := ledger.Close(); err != nil {
		t.Fatalf("close ledger before migration drift probe: %v", err)
	}

	dsn, err := ledgerDSN(ledgerPath)
	if err != nil {
		t.Fatalf("create synthetic SQLite test DSN: %v", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open synthetic SQLite test DB: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET sha256=? WHERE version=1`, strings.Repeat("0", 64)); err != nil {
		t.Fatalf("inject synthetic migration checksum drift: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close synthetic drift probe: %v", err)
	}
	if _, err := openSyntheticLedger(ledgerPath); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("OpenLedger(migration checksum drift) error = %v, want ErrUnsupportedSchema", err)
	}
}

func TestPermittedDispatchRequiresEvidenceForAllSixGates(t *testing.T) {
	ledger, err := openSyntheticLedger(filepath.Join(t.TempDir(), "execution.db"))
	if err != nil {
		t.Fatalf("OpenLedger(synthetic test path) error = %v", err)
	}
	defer ledger.Close()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	digest := strings.Repeat("b", 64)
	if _, err := ledger.db.Exec(`INSERT INTO policies(policy_id, version, canonical_json, sha256, recorded_at)
		VALUES ('policy_gate_test', 1, '{}', ?, ?)`, digest, now); err != nil {
		t.Fatalf("insert synthetic policy: %v", err)
	}
	if _, err := ledger.db.Exec(`INSERT INTO operations(operation_id, operation_type, canonical_payload, payload_sha256, policy_id, policy_version, environment,
		account_identity, currency_code, currency_exponent, total_minor, authorization_status, execution_status, created_at, updated_at)
		VALUES ('op_gate_test', 'invoice.draft.create', '{}', ?, 'policy_gate_test', 1, 'sandbox', 'sandbox-account', 'USD', 2, 100, 'approved', 'pending', ?, ?)`, digest, now, now); err != nil {
		t.Fatalf("insert synthetic operation: %v", err)
	}
	if _, err := ledger.db.Exec(`INSERT INTO approvals(approval_id, operation_id, operation_type, environment, account_identity,
		payload_sha256, evidence_sha256, policy_id, policy_version, nonce_sha256, expires_at, approved_at)
		VALUES ('apr_gate_test', 'op_gate_test', 'invoice.draft.create', 'sandbox', 'sandbox-account', ?, ?, 'policy_gate_test', 1,
		?, ?, ?)`, digest, digest, digest, now, now); err != nil {
		t.Fatalf("insert synthetic approval: %v", err)
	}
	if _, err := ledger.db.Exec(`INSERT INTO approvals(approval_id, operation_id, operation_type, environment, account_identity,
		payload_sha256, evidence_sha256, policy_id, policy_version, nonce_sha256, expires_at, approved_at)
		VALUES ('apr_duplicate_nonce', 'op_gate_test', 'invoice.draft.create', 'sandbox', 'sandbox-account', ?, ?, 'policy_gate_test', 1,
		?, ?, ?)`, digest, digest, digest, now, now); err == nil {
		t.Fatal("duplicate approval nonce digest unexpectedly succeeded")
	}
	if _, err := ledger.db.Exec(`INSERT INTO dispatch_decisions(decision_id, operation_id, approval_id, decision, reason_digest, decided_at)
		VALUES ('dec_gate_test', 'op_gate_test', 'apr_gate_test', 'permitted', ?, ?)`, digest, now); err == nil {
		t.Fatal("permitted dispatch without six passing gates unexpectedly succeeded")
	}
}

func seedMayHaveSentAttempt(t *testing.T, ledger *Ledger) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	digest := strings.Repeat("a", 64)
	_, err := ledger.db.Exec(`INSERT INTO policies(policy_id, version, canonical_json, sha256, recorded_at)
		VALUES ('policy_synthetic', 1, '{}', ?, ?)`, digest, now)
	if err != nil {
		t.Fatalf("insert synthetic policy: %v", err)
	}
	_, err = ledger.db.Exec(`INSERT INTO operations(operation_id, operation_type, canonical_payload, payload_sha256, policy_id, policy_version, environment,
		account_identity, currency_code, currency_exponent, total_minor, authorization_status, execution_status, created_at, updated_at)
		VALUES ('op_synthetic', 'invoice.draft.create', '{}', ?, 'policy_synthetic', 1, 'sandbox', 'sandbox-account', 'USD', 2, 100, 'consumed', 'may_have_sent', ?, ?)`, digest, now, now)
	if err != nil {
		t.Fatalf("insert synthetic operation: %v", err)
	}
	_, err = ledger.db.Exec(`INSERT INTO approvals(approval_id, operation_id, operation_type, environment, account_identity,
		payload_sha256, evidence_sha256, policy_id, policy_version, nonce_sha256, expires_at, approved_at)
		VALUES ('apr_synthetic', 'op_synthetic', 'invoice.draft.create', 'sandbox', 'sandbox-account', ?, ?, 'policy_synthetic', 1,
		?, ?, ?)`, digest, digest, digest, now, now)
	if err != nil {
		t.Fatalf("insert synthetic approval: %v", err)
	}
	gateCodes := []string{
		"adapter_qualified",
		"provider_permission",
		"approver_authority",
		"user_capability",
		"exact_action_approved",
		"durable_reconciliation_ready",
	}
	for _, gateCode := range gateCodes {
		_, err = ledger.db.Exec(`INSERT INTO operation_gate_state(operation_id, gate_code, gate_status, evidence_sha256, checked_at)
			VALUES ('op_synthetic', ?, 'passed', ?, ?)`, gateCode, digest, now)
		if err != nil {
			t.Fatalf("insert synthetic passing gate %s: %v", gateCode, err)
		}
	}
	_, err = ledger.db.Exec(`INSERT INTO dispatch_decisions(decision_id, operation_id, approval_id, decision, reason_digest, decided_at)
		VALUES ('dec_synthetic', 'op_synthetic', 'apr_synthetic', 'permitted', ?, ?)`, digest, now)
	if err != nil {
		t.Fatalf("insert synthetic dispatch decision: %v", err)
	}
	_, err = ledger.db.Exec(`INSERT INTO approval_consumptions(approval_id, decision_id, consumed_at)
		VALUES ('apr_synthetic', 'dec_synthetic', ?)`, now)
	if err != nil {
		t.Fatalf("insert synthetic approval consumption: %v", err)
	}
	_, err = ledger.db.Exec(`INSERT INTO execution_attempts(attempt_id, operation_id, decision_id, linearization_sequence, payload_sha256,
		provider_request_id, invoice_number, status, started_at, updated_at)
		VALUES ('att_synthetic', 'op_synthetic', 'dec_synthetic', 1, ?, 'op_synthetic', 'BHG-aaaaaaaaaaaaaaaaaaaa', 'may_have_sent', ?, ?)`, digest, now, now)
	if err != nil {
		t.Fatalf("insert synthetic may_have_sent attempt: %v", err)
	}
}

func openSyntheticLedger(path string) (*Ledger, error) {
	return openLedger(path, path+".runtime-marker.json")
}

func verifyHistoryChain(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`SELECT sequence, event_kind, entity_id, detail_sha256, previous_hash, hash, occurred_at
		FROM history_events ORDER BY sequence`)
	if err != nil {
		t.Fatalf("read history chain: %v", err)
	}
	defer rows.Close()
	var previous string
	var expectedSequence int64 = 1
	for rows.Next() {
		var sequence int64
		var kind, entityID, detail, storedPrevious, storedHash, occurredAt string
		if err := rows.Scan(&sequence, &kind, &entityID, &detail, &storedPrevious, &storedHash, &occurredAt); err != nil {
			t.Fatalf("scan history chain: %v", err)
		}
		if sequence != expectedSequence || storedPrevious != previous {
			t.Fatalf("history sequence/hash link = %d/%q, want %d/%q", sequence, storedPrevious, expectedSequence, previous)
		}
		material := fmt.Sprintf("%d\n%s\n%s\n%s\n%s\n%s", sequence, kind, entityID, detail, occurredAt, previous)
		digest := sha256.Sum256([]byte(material))
		if got := hex.EncodeToString(digest[:]); got != storedHash {
			t.Fatalf("history event %d hash = %s, want %s", sequence, storedHash, got)
		}
		previous = storedHash
		expectedSequence++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate history chain: %v", err)
	}
}
