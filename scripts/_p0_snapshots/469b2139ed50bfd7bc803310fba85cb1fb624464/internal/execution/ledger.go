package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/processlock"
	"github.com/DarthCeltic/brain-housing-group/migrations"
	_ "modernc.org/sqlite"
)

const (
	ledgerBusyTimeout      = 5000
	ledgerConnections      = 4
	ledgerFirstMigration   = "0001_initial.sql"
	ledgerCurrentMigration = "0014_source_scope_proof_receipts.sql"
)

var (
	ErrInvalidLedgerPath        = errors.New("invalid execution ledger path")
	ErrInvalidRuntimeMarkerRoot = errors.New("invalid execution runtime marker root")
	ErrLedgerAlreadyOpen        = errors.New("execution ledger is already open in another process")
	ErrUnsupportedSchema        = errors.New("execution ledger schema is newer or has changed")
	ErrLedgerQuarantined        = errors.New("execution ledger is quarantined")
)

// Ledger owns the durable SQLite execution state and the process lock for its
// lifetime. Provider credentials and network clients are deliberately absent.
type Ledger struct {
	db         *sql.DB
	path       string
	markerPath string
	lock       *processlock.Lock
}

// OpenLedger opens a durable local ledger, applies immutable migrations,
// verifies the out-of-database startup marker, and conservatively recovers any
// request that may have reached a provider before the previous process stopped.
// Missing or rolled-back runtime state starts quarantined. Use synthetic data
// only in the P0 ledger.
func OpenLedger(path string) (*Ledger, error) {
	return openLedger(path, "")
}

// OpenLedgerWithRuntimeMarkerRoot opens a ledger whose rollback high-water
// marker is stored under an already-provisioned directory outside the
// database directory. Windows service callers use this to keep the marker in
// a separately ACL-protected service-owned root instead of the account's
// ambient user-config directory.
func OpenLedgerWithRuntimeMarkerRoot(path, markerRoot string) (*Ledger, error) {
	path = strings.TrimSpace(path)
	markerRoot = strings.TrimSpace(markerRoot)
	if path == "" || path == ":memory:" || markerRoot == "" {
		return nil, ErrInvalidRuntimeMarkerRoot
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve execution ledger path: %w", ErrInvalidLedgerPath)
	}
	absoluteMarkerRoot, err := filepath.Abs(markerRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve execution runtime marker root: %w", ErrInvalidRuntimeMarkerRoot)
	}
	markerRootInfo, err := os.Lstat(absoluteMarkerRoot)
	if err != nil {
		return nil, fmt.Errorf("inspect pre-provisioned execution runtime marker root: %w", err)
	}
	if !markerRootInfo.IsDir() || markerRootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, ErrInvalidRuntimeMarkerRoot
	}
	databaseDirectory := filepath.Dir(absolutePath)
	relativeMarkerRoot, err := filepath.Rel(databaseDirectory, absoluteMarkerRoot)
	if err != nil {
		return nil, fmt.Errorf("compare execution runtime marker and database roots: %w", ErrInvalidRuntimeMarkerRoot)
	}
	if relativeMarkerRoot == "." || (relativeMarkerRoot != ".." && !strings.HasPrefix(relativeMarkerRoot, ".."+string(os.PathSeparator))) {
		return nil, ErrInvalidRuntimeMarkerRoot
	}
	markerPath := filepath.Join(absoluteMarkerRoot, executionLedgerPathDigest(absolutePath)+".json")
	return openLedger(path, markerPath)
}

// openLedger accepts a marker override for isolated synthetic tests. Runtime
// callers use OpenLedger, which stores the marker outside the ledger directory.
func openLedger(path, markerPathOverride string) (*Ledger, error) {
	path = strings.TrimSpace(path)
	if path == "" || path == ":memory:" {
		return nil, ErrInvalidLedgerPath
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve execution ledger path: %w", ErrInvalidLedgerPath)
	}
	if err := os.MkdirAll(filepath.Dir(absolutePath), 0o700); err != nil {
		return nil, fmt.Errorf("create execution ledger directory: %w", err)
	}
	file, err := os.OpenFile(absolutePath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create execution ledger file: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close execution ledger file: %w", err)
	}
	markerPath := markerPathOverride
	if markerPath == "" {
		markerPath, err = runtimeMarkerPath(absolutePath)
		if err != nil {
			return nil, fmt.Errorf("resolve execution runtime marker: %w", err)
		}
	}

	lock, err := processlock.Acquire(absolutePath + ".lock")
	if err != nil {
		if errors.Is(err, ErrProcessLockHeld) {
			return nil, ErrLedgerAlreadyOpen
		}
		return nil, fmt.Errorf("acquire execution ledger process lock: %w", err)
	}
	ledger := &Ledger{path: absolutePath, markerPath: markerPath, lock: lock}
	if err := ledger.openDatabase(); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return ledger, nil
}

func (l *Ledger) openDatabase() error {
	dsn, err := ledgerDSN(l.path)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("open execution ledger: %w", err)
	}
	db.SetMaxOpenConns(ledgerConnections)
	db.SetMaxIdleConns(ledgerConnections)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return fmt.Errorf("connect to execution ledger: %w", err)
	}
	l.db = db
	if err := verifyLedgerPragmas(ctx, db); err != nil {
		_ = db.Close()
		l.db = nil
		return err
	}
	fresh, err := l.migrate(ctx)
	if err != nil {
		_ = db.Close()
		l.db = nil
		return err
	}
	if err := l.recoverUnresolvedAttempts(ctx, fresh); err != nil {
		_ = db.Close()
		l.db = nil
		return fmt.Errorf("recover unresolved execution attempts: %w", err)
	}
	var startupEpoch int64
	if err := db.QueryRowContext(ctx, `SELECT startup_epoch FROM runtime_state WHERE id=1`).Scan(&startupEpoch); err != nil {
		_ = db.Close()
		l.db = nil
		return fmt.Errorf("read execution startup epoch: %w", err)
	}
	if err := writeRuntimeMarker(l.markerPath, l.path, startupEpoch); err != nil {
		_ = db.Close()
		l.db = nil
		return fmt.Errorf("persist execution runtime marker: %w", err)
	}
	return nil
}

func ledgerDSN(path string) (string, error) {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return "", ErrInvalidLedgerPath
	}
	uriPath := filepath.ToSlash(absolutePath)
	if filepath.VolumeName(absolutePath) != "" {
		uriPath = "/" + uriPath
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath}).String()
	query := url.Values{}
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "synchronous(FULL)")
	query.Add("_pragma", "foreign_keys(ON)")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", ledgerBusyTimeout))
	query.Add("_txlock", "immediate")
	return uri + "?" + query.Encode(), nil
}

func verifyLedgerPragmas(ctx context.Context, db *sql.DB) error {
	connections := make([]*sql.Conn, 0, ledgerConnections)
	defer func() {
		for _, conn := range connections {
			_ = conn.Close()
		}
	}()
	for i := 0; i < ledgerConnections; i++ {
		conn, err := db.Conn(ctx)
		if err != nil {
			return fmt.Errorf("open configured SQLite connection: %w", err)
		}
		connections = append(connections, conn)
	}
	for _, conn := range connections {
		var journalMode string
		var synchronous, foreignKeys, busyTimeout int
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
			return fmt.Errorf("read SQLite journal mode: %w", err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
			return fmt.Errorf("read SQLite synchronous mode: %w", err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
			return fmt.Errorf("read SQLite foreign key setting: %w", err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
			return fmt.Errorf("read SQLite busy timeout: %w", err)
		}
		if !strings.EqualFold(journalMode, "wal") || synchronous != 2 || foreignKeys != 1 || busyTimeout != ledgerBusyTimeout {
			return fmt.Errorf("SQLite safety pragmas are not configured on every connection")
		}
	}
	return nil
}

func (l *Ledger) migrate(ctx context.Context) (bool, error) {
	available, err := availableMigrations()
	if err != nil {
		return false, err
	}
	if _, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		sha256 TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return false, fmt.Errorf("initialize migration ledger: %w", err)
	}

	rows, err := l.db.QueryContext(ctx, "SELECT version, name, sha256 FROM schema_migrations ORDER BY version")
	if err != nil {
		return false, fmt.Errorf("read SQLite migration history: %w", err)
	}
	type appliedMigration struct {
		version  int
		name     string
		checksum string
	}
	applied := make([]appliedMigration, 0, len(available))
	for rows.Next() {
		var migration appliedMigration
		if err := rows.Scan(&migration.version, &migration.name, &migration.checksum); err != nil {
			_ = rows.Close()
			return false, fmt.Errorf("read SQLite migration record: %w", err)
		}
		applied = append(applied, migration)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return false, fmt.Errorf("iterate SQLite migration history: %w", err)
	}
	if err := rows.Close(); err != nil {
		return false, fmt.Errorf("close SQLite migration history: %w", err)
	}
	if len(applied) > len(available) {
		return false, ErrUnsupportedSchema
	}
	fresh := len(applied) == 0
	for i, recorded := range applied {
		migration := available[i]
		if recorded.version != migration.version || recorded.name != migration.name || recorded.checksum != migration.checksum {
			return false, ErrUnsupportedSchema
		}
	}
	for _, migration := range available[len(applied):] {
		if err := applyMigration(ctx, l.db, migration); err != nil {
			return false, fmt.Errorf("apply SQLite migration %s: %w", migration.name, err)
		}
	}
	return fresh, nil
}

func applyMigration(ctx context.Context, db *sql.DB, migration schemaMigration) error {
	if migration.foreignKeysOff {
		return applyMigrationWithForeignKeysDisabled(ctx, db, migration)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration transaction: %w", err)
	}
	if err := executeMigration(ctx, tx, migration); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration transaction: %w", err)
	}
	return nil
}

func applyMigrationWithForeignKeysDisabled(ctx context.Context, db *sql.DB, migration schemaMigration) (returnErr error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection for table rebuild: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return fmt.Errorf("disable foreign keys for table rebuild: %w", err)
	}
	defer func() {
		if _, err := conn.ExecContext(context.Background(), "PRAGMA foreign_keys=ON"); err != nil && returnErr == nil {
			returnErr = fmt.Errorf("restore foreign keys after table rebuild: %w", err)
		}
	}()

	var foreignKeys int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return fmt.Errorf("verify foreign keys are disabled for table rebuild: %w", err)
	}
	if foreignKeys != 0 {
		return errors.New("foreign keys remain enabled for table rebuild")
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin table-rebuild transaction: %w", err)
	}
	if err := executeMigration(ctx, tx, migration); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := validateForeignKeys(ctx, tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit table-rebuild transaction: %w", err)
	}
	return nil
}

func executeMigration(ctx context.Context, tx *sql.Tx, migration schemaMigration) error {
	if _, err := tx.ExecContext(ctx, string(migration.schema)); err != nil {
		return fmt.Errorf("execute migration statements: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, sha256, applied_at)
		VALUES (?, ?, ?, ?)`, migration.version, migration.name, migration.checksum, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("record migration checksum: %w", err)
	}
	return nil
}

func validateForeignKeys(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("check rebuilt foreign keys: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate rebuilt foreign-key check: %w", err)
		}
		return nil
	}
	var table, parent string
	var rowID sql.NullInt64
	var foreignKeyID int
	if err := rows.Scan(&table, &rowID, &parent, &foreignKeyID); err != nil {
		return fmt.Errorf("read rebuilt foreign-key violation: %w", err)
	}
	return fmt.Errorf("rebuilt schema has foreign-key violation in %s referencing %s (row %v, key %d)", table, parent, rowID, foreignKeyID)
}

type schemaMigration struct {
	version        int
	name           string
	checksum       string
	schema         []byte
	foreignKeysOff bool
}

func availableMigrations() ([]schemaMigration, error) {
	entries, err := migrations.Files.ReadDir(".")
	if err != nil {
		return nil, fmt.Errorf("list embedded SQLite migrations: %w", err)
	}
	available := make([]schemaMigration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(entry.Name(), "_")
		version, parseErr := strconv.Atoi(prefix)
		if !ok || parseErr != nil || version != len(available)+1 {
			return nil, ErrUnsupportedSchema
		}
		schema, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read embedded SQLite migration %s: %w", entry.Name(), err)
		}
		digest := sha256.Sum256(schema)
		available = append(available, schemaMigration{
			version:        version,
			name:           entry.Name(),
			checksum:       hex.EncodeToString(digest[:]),
			schema:         schema,
			foreignKeysOff: strings.HasPrefix(string(schema), "-- requires-foreign-keys-off\n"),
		})
	}
	if len(available) == 0 || available[0].name != ledgerFirstMigration {
		return nil, ErrUnsupportedSchema
	}
	return available, nil
}

type unresolvedAttempt struct {
	attemptID   string
	operationID string
}

func (l *Ledger) recoverUnresolvedAttempts(ctx context.Context, fresh bool) error {
	var startupEpoch int64
	if err := l.db.QueryRowContext(ctx, `SELECT startup_epoch FROM runtime_state WHERE id=1`).Scan(&startupEpoch); err != nil {
		return err
	}
	quarantineReason, err := runtimeRestoreReason(l.markerPath, l.path, startupEpoch, fresh)
	if err != nil {
		return err
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `UPDATE runtime_state
		SET startup_epoch = startup_epoch + 1, last_startup_at = ?
		WHERE id = 1`, now); err != nil {
		return err
	}
	if quarantineReason != "" {
		var alreadyQuarantined int
		if err := tx.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&alreadyQuarantined); err != nil {
			return err
		}
		if alreadyQuarantined == 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE runtime_state
				SET restore_quarantined=1, quarantine_reason=? WHERE id=1`, quarantineReason); err != nil {
				return err
			}
			detail := sha256.Sum256([]byte("execution ledger restore quarantine: " + quarantineReason))
			if _, err := appendLedgerHistory(ctx, tx, "runtime.restore_quarantined", "runtime", hex.EncodeToString(detail[:]), now); err != nil {
				return err
			}
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT attempt_id, operation_id
		FROM execution_attempts WHERE status = 'may_have_sent'
		ORDER BY linearization_sequence`)
	if err != nil {
		return err
	}
	var unresolved []unresolvedAttempt
	for rows.Next() {
		var attempt unresolvedAttempt
		if err := rows.Scan(&attempt.attemptID, &attempt.operationID); err != nil {
			_ = rows.Close()
			return err
		}
		unresolved = append(unresolved, attempt)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, attempt := range unresolved {
		if _, err := tx.ExecContext(ctx, `UPDATE execution_attempts SET status = 'unknown', updated_at = ?
			WHERE attempt_id = ? AND status = 'may_have_sent'`, now, attempt.attemptID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE operations SET execution_status = 'unknown', updated_at = ?
			WHERE operation_id = ? AND execution_status = 'may_have_sent'`, now, attempt.operationID); err != nil {
			return err
		}
		detail := sha256.Sum256([]byte("startup recovery marked attempt unknown: " + attempt.attemptID))
		if _, err := appendLedgerHistory(ctx, tx, "attempt.recovered_unknown", attempt.attemptID, hex.EncodeToString(detail[:]), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func appendLedgerHistory(ctx context.Context, tx *sql.Tx, kind, entityID, detailSHA256, occurredAt string) (int64, error) {
	var sequence int64
	var previousHash string
	err := tx.QueryRowContext(ctx, `SELECT sequence, hash FROM history_events ORDER BY sequence DESC LIMIT 1`).Scan(&sequence, &previousHash)
	if errors.Is(err, sql.ErrNoRows) {
		sequence = 0
		previousHash = ""
	} else if err != nil {
		return 0, err
	}
	sequence++
	hash := computeHistoryHash(sequence, kind, entityID, detailSHA256, occurredAt, previousHash)
	_, err = tx.ExecContext(ctx, `INSERT INTO history_events(sequence, event_kind, entity_id, detail_sha256, previous_hash, hash, occurred_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, sequence, kind, entityID, detailSHA256, previousHash, hash, occurredAt)
	if err != nil {
		return 0, err
	}
	return sequence, nil
}

// RestoreQuarantined reports whether the ledger is blocked pending a trusted
// owner-authorized restore review.
func (l *Ledger) RestoreQuarantined(ctx context.Context) (bool, error) {
	if l == nil || l.db == nil {
		return false, ErrLedgerUnavailable
	}
	var quarantined int
	if err := l.db.QueryRowContext(ctx, `SELECT restore_quarantined FROM runtime_state WHERE id=1`).Scan(&quarantined); err != nil {
		return false, fmt.Errorf("read execution restore quarantine state: %w", err)
	}
	return quarantined != 0, nil
}

// Close releases the SQLite handles and process ownership lock.
func (l *Ledger) Close() error {
	if l == nil {
		return nil
	}
	var closeErr error
	if l.db != nil {
		closeErr = l.db.Close()
		l.db = nil
	}
	if l.lock != nil {
		if err := l.lock.Close(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
		l.lock = nil
	}
	return closeErr
}
