package execution

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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
	ledgerBusyTimeout           = 5000
	ledgerConnections           = 4
	ledgerInitializationTimeout = 60 * time.Second
	ledgerFirstMigration        = "0001_initial.sql"
	ledgerCurrentMigration      = "0018_bhg_owner_approver_evidence.sql"
)

var (
	ErrInvalidLedgerPath        = errors.New("invalid execution ledger path")
	ErrInvalidRuntimeMarkerRoot = errors.New("invalid execution runtime marker root")
	ErrLedgerAlreadyOpen        = errors.New("execution ledger is already open in another process")
	ErrUnsupportedSchema        = errors.New("execution ledger schema is newer or has changed")
	ErrLedgerQuarantined        = errors.New("execution ledger is quarantined")
)

// Ledger owns the durable execution database, any injected connector, and the
// process lock for their lifetime. Provider credentials and network clients
// are deliberately absent.
type Ledger struct {
	db              *sql.DB
	path            string
	markerPath      string
	lock            *processlock.Lock
	connectorCloser io.Closer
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
	return openLedgerWithRuntimeMarkerRoot(path, markerRoot, nil)
}

// OpenLedgerWithRuntimeMarkerRootConnector opens a ledger through a closeable
// database/sql connector and applies the ledger's connection-local safety
// pragmas to every physical connection it creates. The returned Ledger takes
// ownership of the connector and closes the database before closing it. On
// open failure, both are closed in that order. OpenLedger and
// OpenLedgerWithRuntimeMarkerRoot continue to use the default SQLite driver.
func OpenLedgerWithRuntimeMarkerRootConnector(path, markerRoot string, connector driver.Connector) (*Ledger, error) {
	if connector == nil {
		return nil, errors.New("execution ledger connector is required")
	}
	closer, ok := connector.(io.Closer)
	if !ok {
		return nil, errors.New("execution ledger connector must be closeable")
	}
	db := sql.OpenDB(ledgerPragmaConnector{base: connector})
	ledger, err := openLedgerWithRuntimeMarkerRoot(path, markerRoot, db)
	if err != nil {
		if closeErr := closer.Close(); closeErr != nil {
			return nil, errors.Join(err, fmt.Errorf("close execution ledger connector after open failure: %w", closeErr))
		}
		return nil, err
	}
	ledger.connectorCloser = closer
	return ledger, nil
}

func openLedgerWithRuntimeMarkerRoot(path, markerRoot string, injectedDB *sql.DB) (_ *Ledger, returnErr error) {
	databaseTransferred := false
	defer func() {
		if injectedDB != nil && !databaseTransferred {
			if err := injectedDB.Close(); err != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("close execution ledger database after open failure: %w", err))
			}
		}
	}()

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
	databaseTransferred = true
	return openLedgerWithDB(path, markerPath, injectedDB)
}

// openLedger accepts a marker override for isolated synthetic tests. Runtime
// callers use OpenLedger, which stores the marker outside the ledger directory.
func openLedger(path, markerPathOverride string) (*Ledger, error) {
	return openLedgerWithDB(path, markerPathOverride, nil)
}

// openLedgerWithDB is a private composition seam for database/sql drivers that
// require an explicit Connector. A non-nil database is transferred to the
// returned Ledger, or closed if the ledger cannot be opened.
func openLedgerWithDB(path, markerPathOverride string, injectedDB *sql.DB) (_ *Ledger, returnErr error) {
	databaseTransferred := false
	defer func() {
		if injectedDB != nil && !databaseTransferred {
			if err := injectedDB.Close(); err != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("close execution ledger database after open failure: %w", err))
			}
		}
	}()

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
	if injectedDB == nil {
		file, err := os.OpenFile(absolutePath, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, fmt.Errorf("create execution ledger file: %w", err)
		}
		if err := file.Close(); err != nil {
			return nil, fmt.Errorf("close execution ledger file: %w", err)
		}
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
	databaseTransferred = true
	if err := ledger.openDatabaseWithDB(injectedDB); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return ledger, nil
}

func (l *Ledger) openDatabase() error {
	return l.openDatabaseWithDB(nil)
}

func (l *Ledger) openDatabaseWithDB(injectedDB *sql.DB) (returnErr error) {
	db := injectedDB
	if db == nil {
		dsn, err := ledgerDSN(l.path)
		if err != nil {
			return err
		}
		db, err = sql.Open("sqlite", dsn)
		if err != nil {
			return fmt.Errorf("open execution ledger: %w", err)
		}
	}
	l.db = db
	defer func() {
		if returnErr != nil {
			if err := db.Close(); err != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("close execution ledger database after initialization failure: %w", err))
			}
			l.db = nil
		}
	}()

	db.SetMaxOpenConns(ledgerConnections)
	db.SetMaxIdleConns(ledgerConnections)
	// A fresh ledger applies the full ordered migration set. Keep startup bounded,
	// but do not make the entire set share a timeout sized for one database call.
	ctx, cancel := context.WithTimeout(context.Background(), ledgerInitializationTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("connect to execution ledger: %w", err)
	}
	if injectedDB != nil {
		if err := configureLedgerPragmas(ctx, db); err != nil {
			return err
		}
	}
	if err := verifyLedgerPragmas(ctx, db); err != nil {
		return err
	}
	fresh, err := l.migrate(ctx)
	if err != nil {
		return err
	}
	if err := l.recoverUnresolvedAttempts(ctx, fresh); err != nil {
		return fmt.Errorf("recover unresolved execution attempts: %w", err)
	}
	var startupEpoch int64
	if err := db.QueryRowContext(ctx, `SELECT startup_epoch FROM runtime_state WHERE id=1`).Scan(&startupEpoch); err != nil {
		return fmt.Errorf("read execution startup epoch: %w", err)
	}
	if err := writeRuntimeMarker(l.markerPath, l.path, startupEpoch); err != nil {
		return fmt.Errorf("persist execution runtime marker: %w", err)
	}
	return nil
}

func configureLedgerPragmas(ctx context.Context, db *sql.DB) error {
	connections := make([]*sql.Conn, 0, ledgerConnections)
	defer func() {
		for _, connection := range connections {
			_ = connection.Close()
		}
	}()
	for i := 0; i < ledgerConnections; i++ {
		connection, err := db.Conn(ctx)
		if err != nil {
			return fmt.Errorf("open execution ledger connection for safety configuration: %w", err)
		}
		connections = append(connections, connection)
	}
	var journalMode string
	if err := connections[0].QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&journalMode); err != nil {
		return fmt.Errorf("enable execution ledger WAL mode: %w", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		return fmt.Errorf("execution ledger refused WAL mode: got %q", journalMode)
	}
	for _, connection := range connections {
		for _, pragma := range []string{"PRAGMA synchronous=FULL", "PRAGMA foreign_keys=ON", fmt.Sprintf("PRAGMA busy_timeout=%d", ledgerBusyTimeout)} {
			if _, err := connection.ExecContext(ctx, pragma); err != nil {
				return fmt.Errorf("configure execution ledger safety pragma %q: %w", pragma, err)
			}
		}
	}
	return nil
}

type ledgerPragmaConnector struct {
	base driver.Connector
}

func (connector ledgerPragmaConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if connector.base == nil {
		return nil, errors.New("execution ledger connector is required")
	}
	connection, err := connector.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if connection == nil {
		return nil, errors.New("execution ledger connector returned a nil connection")
	}
	if err := configureLedgerDriverConnection(ctx, connection); err != nil {
		return nil, errors.Join(fmt.Errorf("configure execution ledger connection: %w", err), connection.Close())
	}
	return connection, nil
}

func (connector ledgerPragmaConnector) Driver() driver.Driver {
	if connector.base == nil {
		return nil
	}
	return connector.base.Driver()
}

func configureLedgerDriverConnection(ctx context.Context, connection driver.Conn) error {
	executor, ok := connection.(driver.ExecerContext)
	if !ok {
		return errors.New("execution ledger connector does not support context-aware connection execution")
	}
	for _, pragma := range []string{"PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL", "PRAGMA foreign_keys=ON", fmt.Sprintf("PRAGMA busy_timeout=%d", ledgerBusyTimeout)} {
		if _, err := executor.ExecContext(ctx, pragma, nil); err != nil {
			return fmt.Errorf("apply safety pragma %q: %w", pragma, err)
		}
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
			return fmt.Errorf("SQLite safety pragmas are not configured on every connection (journal %q, synchronous %d, foreign_keys %d, busy_timeout %d)", journalMode, synchronous, foreignKeys, busyTimeout)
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
	statements, err := splitMigrationStatements(migration.schema)
	if err != nil {
		return fmt.Errorf("split migration statements: %w", err)
	}
	for index, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("execute migration statement %d: %w", index+1, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, sha256, applied_at)
		VALUES (?, ?, ?, ?)`, migration.version, migration.name, migration.checksum, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("record migration checksum: %w", err)
	}
	return nil
}

// splitMigrationStatements separates an embedded SQLite migration into
// individual statements. Trigger bodies are kept intact, including internal
// semicolons and CASE expressions, for drivers that reject multi-statement
// Exec calls.
func splitMigrationStatements(schema []byte) ([]string, error) {
	const (
		sqlNormal = iota
		sqlSingleQuoted
		sqlDoubleQuoted
		sqlBacktickQuoted
		sqlBracketQuoted
		sqlLineComment
		sqlBlockComment
	)

	statements := make([]string, 0)
	statementStart := 0
	statementHasCode := false
	state := sqlNormal
	var token strings.Builder
	statementWords := make([]string, 0, 8)
	triggerStatement := false
	triggerBodyStarted := false
	triggerBodyDepth := 0
	triggerCaseDepth := 0

	flushToken := func() {
		if token.Len() == 0 {
			return
		}
		word := strings.ToUpper(token.String())
		token.Reset()
		statementWords = append(statementWords, word)
		if len(statementWords) == 2 && statementWords[0] == "CREATE" && statementWords[1] == "TRIGGER" {
			triggerStatement = true
		} else if len(statementWords) == 3 && statementWords[0] == "CREATE" &&
			(statementWords[1] == "TEMP" || statementWords[1] == "TEMPORARY") && statementWords[2] == "TRIGGER" {
			triggerStatement = true
		}
		if !triggerStatement {
			return
		}
		if !triggerBodyStarted && word == "BEGIN" {
			triggerBodyStarted = true
			triggerBodyDepth = 1
			return
		}
		if !triggerBodyStarted {
			return
		}
		switch word {
		case "CASE":
			triggerCaseDepth++
		case "END":
			if triggerCaseDepth > 0 {
				triggerCaseDepth--
			} else if triggerBodyDepth > 0 {
				triggerBodyDepth--
			}
		}
	}
	appendStatement := func(end int) {
		if !statementHasCode {
			return
		}
		statement := strings.TrimSpace(string(schema[statementStart:end]))
		if statement != "" {
			statements = append(statements, statement)
		}
	}
	resetStatement := func(nextStart int) {
		statementStart = nextStart
		statementHasCode = false
		statementWords = statementWords[:0]
		triggerStatement = false
		triggerBodyStarted = false
		triggerBodyDepth = 0
		triggerCaseDepth = 0
	}

	for index := 0; index < len(schema); index++ {
		character := schema[index]
		switch state {
		case sqlSingleQuoted:
			if character == '\'' {
				if index+1 < len(schema) && schema[index+1] == '\'' {
					index++
				} else {
					state = sqlNormal
				}
			}
			continue
		case sqlDoubleQuoted:
			if character == '"' {
				if index+1 < len(schema) && schema[index+1] == '"' {
					index++
				} else {
					state = sqlNormal
				}
			}
			continue
		case sqlBacktickQuoted:
			if character == '`' {
				if index+1 < len(schema) && schema[index+1] == '`' {
					index++
				} else {
					state = sqlNormal
				}
			}
			continue
		case sqlBracketQuoted:
			if character == ']' {
				state = sqlNormal
			}
			continue
		case sqlLineComment:
			if character == '\n' || character == '\r' {
				state = sqlNormal
			}
			continue
		case sqlBlockComment:
			if character == '*' && index+1 < len(schema) && schema[index+1] == '/' {
				index++
				state = sqlNormal
			}
			continue
		}

		if character == '-' && index+1 < len(schema) && schema[index+1] == '-' {
			flushToken()
			index++
			state = sqlLineComment
			continue
		}
		if character == '/' && index+1 < len(schema) && schema[index+1] == '*' {
			flushToken()
			index++
			state = sqlBlockComment
			continue
		}
		switch character {
		case '\'':
			flushToken()
			statementHasCode = true
			state = sqlSingleQuoted
		case '"':
			flushToken()
			statementHasCode = true
			state = sqlDoubleQuoted
		case '`':
			flushToken()
			statementHasCode = true
			state = sqlBacktickQuoted
		case '[':
			flushToken()
			statementHasCode = true
			state = sqlBracketQuoted
		case ';':
			flushToken()
			if !triggerBodyStarted || triggerBodyDepth == 0 {
				appendStatement(index + 1)
				resetStatement(index + 1)
			}
		case 'A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M', 'N', 'O', 'P', 'Q', 'R', 'S', 'T', 'U', 'V', 'W', 'X', 'Y', 'Z',
			'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o', 'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', '_', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			token.WriteByte(character)
			statementHasCode = true
		default:
			flushToken()
			if character > ' ' {
				statementHasCode = true
			}
		}
	}
	flushToken()
	if state == sqlSingleQuoted || state == sqlDoubleQuoted || state == sqlBacktickQuoted || state == sqlBracketQuoted || state == sqlBlockComment || (triggerBodyStarted && (triggerBodyDepth != 0 || triggerCaseDepth != 0)) {
		return nil, errors.New("migration contains an unterminated SQL literal, comment, or trigger body")
	}
	appendStatement(len(schema))
	return statements, nil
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
	status      string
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
	rows, err := tx.QueryContext(ctx, `SELECT attempt_id, operation_id, status
		FROM execution_attempts WHERE status IN ('may_have_sent', 'observed')
		ORDER BY linearization_sequence`)
	if err != nil {
		return err
	}
	var unresolved []unresolvedAttempt
	for rows.Next() {
		var attempt unresolvedAttempt
		if err := rows.Scan(&attempt.attemptID, &attempt.operationID, &attempt.status); err != nil {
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
		if err := updateAttemptAndOperationFrom(ctx, tx, frozenDraftDispatch{
			OperationID: attempt.operationID,
			AttemptID:   attempt.attemptID,
		}, attempt.status, "unknown", now); err != nil {
			return err
		}
		eventKind := "attempt.recovered_unknown"
		detailText := "startup recovery marked attempt unknown: " + attempt.attemptID
		if attempt.status == "observed" {
			eventKind = "attempt.recovered_observed_unknown"
			detailText = "startup recovery marked observed attempt unknown: " + attempt.attemptID
		}
		detail := sha256.Sum256([]byte(detailText))
		if _, err := appendLedgerHistory(ctx, tx, eventKind, attempt.attemptID, hex.EncodeToString(detail[:]), now); err != nil {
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
	if l.connectorCloser != nil {
		if err := l.connectorCloser.Close(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
		l.connectorCloser = nil
	}
	if l.lock != nil {
		if err := l.lock.Close(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
		l.lock = nil
	}
	return closeErr
}
