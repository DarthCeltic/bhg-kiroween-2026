// Package privatepersonal contains the first product-shaped implementation
// candidate for protected personal data. It accepts only a live SQLCipher
// 4.20.0 database built with SQLITE_TEMP_STORE=3. A successful open is not
// product qualification: the service identity, key owner, same-user boundary,
// backup/restore, deletion, and redaction gates remain external requirements.
package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

const (
	RequiredSQLCipherVersion = "4.20.0"
	RequiredSQLiteVersion    = "3.54.1"
	RequiredTempStoreOption  = "SQLITE_TEMP_STORE=3"
	RequiredTempStorePragma  = "TEMP_STORE=3"
	schemaVersion            = 1
)

var (
	ErrUnavailable       = errors.New("protected personal store is unavailable")
	ErrStoreUninitialized = errors.New("protected personal store is not initialized")
	ErrPortablePreflightVaultPresent = errors.New("portable archive preflight requires a device without an existing vault")
	ErrEngineUnqualified = errors.New("database engine does not meet the pinned SQLCipher requirements")
	ErrCorruptStore      = errors.New("protected personal store is corrupt or unsupported")
	ErrLocked            = errors.New("protected personal store key is unavailable or invalid")
	ErrStoreClosed       = errors.New("protected personal store is closed")
	ErrStoreMismatch     = errors.New("protected personal store identity does not match")
	ErrCredentialInvalid = errors.New("credential value is invalid")
)

// Snapshot is one consistent persisted Continuity view. StoreID and Revision
// are stable across process restarts; callers bind writes to both values.
type Snapshot struct {
	StoreID  string                        `json:"store_id"`
	Revision uint64                        `json:"revision"`
	Items    []agentcontext.ContinuityItem `json:"items"`
}

// Status deliberately keeps real-data import disabled. SQLCipher evidence is
// only one of several required platform and recovery qualifications.
type Status struct {
	State                 string `json:"state"`
	EngineVersion         string `json:"engine_version,omitempty"`
	Locked                bool   `json:"locked"`
	RealDataImportAllowed bool   `json:"real_data_import_allowed"`
	Reason                string `json:"reason"`
}

// ForgetResult confirms current-store logical removal. It makes no claim about
// secure erasure, copied values, backups, or rollback resistance.
type ForgetResult struct {
	ItemID          string `json:"item_id"`
	Removed         bool   `json:"removed"`
	AbsentFromStore bool   `json:"absent_from_store"`
	Revision        uint64 `json:"revision"`
	RemainingItems  int    `json:"remaining_items"`
	Retention       string `json:"retention"`
	Recovery        string `json:"recovery"`
	Vault           string `json:"vault_qualification"`
	Erasure         string `json:"erasure_guarantee"`
}

// Store is the API/UI-facing persistence contract. Writes require the store
// identity and the exact observed revision. It also implements the existing
// credentialvault contract with owner/account/purpose-bound keys.
type Store interface {
	credentialvault.Store
	Status(context.Context) (Status, error)
	Snapshot(context.Context) (Snapshot, error)
	Create(context.Context, uint64, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error)
	CreateBound(context.Context, string, uint64, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, error)
	CreateGmailContextOnce(context.Context, string, uint64, string, string, agentcontext.ContinuityInput) (agentcontext.ContinuityItem, uint64, bool, error)
	ReplayGmailContextCreate(context.Context, string, string, string) (agentcontext.ContinuityItem, uint64, bool, error)
	Revise(context.Context, string, uint64, string, agentcontext.ContinuityVersionInput) (agentcontext.ContinuityItem, uint64, error)
	Forget(context.Context, string, uint64, string, int) (ForgetResult, error)
	ForgetCapturedGmailSource(context.Context, string, uint64, string, string, string) (GmailSourceForgetResult, error)
	gmail.ProtectedMailboxStore
	Close() error
}

// StoreConfig requires explicit synthetic-only use. Real personal-data use is
// unavailable until the database/sql driver and Windows LocalService boundary
// are qualified. The caller remains responsible for opening SQLCipher with a
// service-owned key. On failure, the caller retains ownership of DB.
type StoreConfig struct {
	DB            *sql.DB
	SyntheticOnly bool
}

// store is a transaction-oriented private-data repository. It never retains
// database keys or provider credentials in process fields.
type store struct {
	db               *sql.DB
	conn             *sql.Conn
	engine           engineInfo
	testOnly         bool
	gmailSchemaMu    sync.Mutex
	watchRegistryMu  sync.Mutex
	watchWakeGrantMu sync.Mutex
	referenceWakeMu  sync.Mutex
	gmailSchemaReady bool
	closed           atomic.Bool
}

// Open is an explicitly synthetic-only candidate constructor. It checks the
// live database runtime and keeps all work on the same reserved connection.
// Real personal-data use remains unavailable until a product SQLCipher driver
// and the Windows LocalService key-owner boundary have qualified.
func Open(ctx context.Context, config StoreConfig) (Store, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: context is required", ErrUnavailable)
	}
	if !config.SyntheticOnly {
		return nil, fmt.Errorf("%w: this candidate store is restricted to synthetic fixtures", ErrUnavailable)
	}
	if config.DB == nil {
		return nil, fmt.Errorf("%w: database handle is required", ErrUnavailable)
	}
	config.DB.SetMaxOpenConns(1)
	config.DB.SetMaxIdleConns(1)
	conn, err := config.DB.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: reserve protected database connection: %v", ErrUnavailable, err)
	}
	engine, err := inspectEngine(ctx, conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return initializeStore(ctx, config.DB, conn, engine, false)
}

func openStore(ctx context.Context, db *sql.DB, engine engineInfo, testOnly bool) (*store, error) {
	if ctx == nil {
		return nil, fmt.Errorf("%w: context is required", ErrUnavailable)
	}
	if db == nil {
		return nil, fmt.Errorf("%w: database handle is required", ErrUnavailable)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: reserve protected database connection: %v", ErrUnavailable, err)
	}
	return initializeStore(ctx, db, conn, engine, testOnly)
}

func initializeStore(ctx context.Context, db *sql.DB, conn *sql.Conn, engine engineInfo, testOnly bool) (*store, error) {
	s := &store{db: db, conn: conn, engine: engine, testOnly: testOnly}
	if err := s.applyPragmas(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := s.migrate(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return s, nil
}

type engineQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func inspectEngine(ctx context.Context, db engineQueryer) (engineInfo, error) {
	var info engineInfo
	if err := db.QueryRowContext(ctx, "PRAGMA cipher_version").Scan(&info.CipherVersion); err != nil {
		return engineInfo{}, classifyEngineProbeFailure("read SQLCipher runtime version", err)
	}
	if !exactVersion(info.CipherVersion, RequiredSQLCipherVersion) {
		return engineInfo{}, fmt.Errorf("%w: SQLCipher version %q, require %s", ErrEngineUnqualified, info.CipherVersion, RequiredSQLCipherVersion)
	}
	if err := db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&info.SQLiteVersion); err != nil {
		return engineInfo{}, classifyEngineProbeFailure("read SQLite runtime version", err)
	}
	if info.SQLiteVersion != RequiredSQLiteVersion {
		return engineInfo{}, fmt.Errorf("%w: SQLite version %q, require %s", ErrEngineUnqualified, info.SQLiteVersion, RequiredSQLiteVersion)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA compile_options")
	if err != nil {
		return engineInfo{}, classifyEngineProbeFailure("read SQLite compile options", err)
	}
	defer rows.Close()
	var compileOptions []string
	for rows.Next() {
		var option string
		if err := rows.Scan(&option); err != nil {
			return engineInfo{}, classifyEngineProbeFailure("read SQLite compile option", err)
		}
		compileOptions = append(compileOptions, option)
	}
	if err := rows.Err(); err != nil {
		return engineInfo{}, classifyEngineProbeFailure("enumerate SQLite compile options", err)
	}
	if err := rows.Close(); err != nil {
		return engineInfo{}, classifyEngineProbeFailure("close SQLite compile option results", err)
	}
	info.TempStoreMemory = hasRequiredTempStoreOption(compileOptions)
	if !info.TempStoreMemory {
		return engineInfo{}, fmt.Errorf("%w: compile option %s is required", ErrEngineUnqualified, RequiredTempStoreOption)
	}
	// Force a page read now. SQLCipher reports a wrong or unavailable key here,
	// before any BHG operation can observe or mutate store state.
	var ignored int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&ignored); err != nil {
		return engineInfo{}, classifyKeyCheckFailure(err)
	}
	return info, nil
}

func hasRequiredTempStoreOption(options []string) bool {
	for _, option := range options {
		if option == RequiredTempStoreOption || option == RequiredTempStorePragma {
			return true
		}
	}
	return false
}

func classifyEngineProbeFailure(stage string, err error) error {
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch coded.Code() & 0xff {
		case 11: // SQLITE_CORRUPT
			return fmt.Errorf("%w: %s: %v", ErrCorruptStore, stage, err)
		case 26: // SQLITE_NOTADB, commonly returned when the SQLCipher key is wrong.
			return fmt.Errorf("%w: %s: %v", ErrLocked, stage, err)
		}
	}
	return fmt.Errorf("%w: %s: %v", ErrEngineUnqualified, stage, err)
}

func classifyKeyCheckFailure(err error) error {
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch coded.Code() & 0xff {
		case 11: // SQLITE_CORRUPT
			return fmt.Errorf("%w: encrypted page or schema integrity check failed: %v", ErrCorruptStore, err)
		case 26: // SQLITE_NOTADB, commonly returned when the SQLCipher key is wrong.
			return fmt.Errorf("%w: encrypted database authentication check failed: %v", ErrLocked, err)
		}
	}
	return fmt.Errorf("%w: encrypted database key or schema check failed: %v", ErrUnavailable, err)
}

type engineInfo struct {
	CipherVersion   string
	SQLiteVersion   string
	TempStoreMemory bool
}

func exactVersion(actual, required string) bool {
	return actual == required || strings.HasPrefix(actual, required+" ")
}

func (s *store) applyPragmas(ctx context.Context) error {
	for _, statement := range []string{
		"PRAGMA foreign_keys=ON",
		"PRAGMA trusted_schema=OFF",
		"PRAGMA secure_delete=ON",
		"PRAGMA busy_timeout=5000",
		"PRAGMA synchronous=FULL",
	} {
		if _, err := s.conn.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("%w: set required database mode: %v", ErrUnavailable, err)
		}
	}
	var journalMode string
	if err := s.conn.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&journalMode); err != nil {
		return fmt.Errorf("%w: request WAL journal mode: %v", ErrUnavailable, err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		return fmt.Errorf("%w: journal mode readback is %q, require WAL", ErrUnavailable, journalMode)
	}
	return nil
}

func (s *store) migrate(ctx context.Context) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: start private-store migration: %v", ErrUnavailable, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS bhg_private_personal_meta (
			singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
			schema_version INTEGER NOT NULL,
			store_id TEXT NOT NULL,
			revision INTEGER NOT NULL CHECK (revision >= 0),
			watch_outbox_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (watch_outbox_schema_version IN (0, 1)),
			watch_wake_grants_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (watch_wake_grants_schema_version IN (0, 1)),
			watch_registry_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (watch_registry_schema_version IN (0, 1)),
			reference_wake_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (reference_wake_schema_version IN (0, 1)),
			gmail_passport_create_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (gmail_passport_create_schema_version IN (0, 1)),
			household_plan_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (household_plan_schema_version IN (0, 1)),
			accepted_plan_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (accepted_plan_schema_version IN (0, 1)),
			accepted_plan_proposal_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (accepted_plan_proposal_schema_version IN (0, 1)),
			life_pulse_preferences_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (life_pulse_preferences_schema_version IN (0, 1)),
			plaid_sandbox_sync_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (plaid_sandbox_sync_schema_version IN (0, 1))
		)`,
		`CREATE TABLE IF NOT EXISTS bhg_private_personal_continuity (
			item_id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			payload BLOB NOT NULL,
			updated_revision INTEGER NOT NULL CHECK (updated_revision > 0)
		)`,
		`CREATE TABLE IF NOT EXISTS bhg_private_personal_credentials (
			owner_id TEXT NOT NULL,
			provider_id TEXT NOT NULL,
			account_fingerprint TEXT NOT NULL,
			purpose TEXT NOT NULL,
			secret BLOB NOT NULL,
			PRIMARY KEY (owner_id, provider_id, account_fingerprint, purpose)
		)`,
		`CREATE TABLE IF NOT EXISTS bhg_private_synthetic_continuity_demo_meta (
			singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
			schema_version INTEGER NOT NULL CHECK (schema_version = 1),
			store_id TEXT NOT NULL,
			revision INTEGER NOT NULL CHECK (revision >= 0),
			scope TEXT NOT NULL CHECK (scope = 'fixed_synthetic_continuity_demo'),
			synthetic_only INTEGER NOT NULL CHECK (synthetic_only = 1)
		)`,
		`CREATE TABLE IF NOT EXISTS bhg_private_synthetic_continuity_demo (
			slot TEXT PRIMARY KEY CHECK (slot = 'community_room_booking'),
			item_id TEXT NOT NULL UNIQUE,
			kind TEXT NOT NULL CHECK (kind = 'note'),
			payload BLOB NOT NULL,
			updated_revision INTEGER NOT NULL CHECK (updated_revision > 0),
			synthetic_only INTEGER NOT NULL CHECK (synthetic_only = 1)
		)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("%w: create private-store schema: %v", ErrUnavailable, err)
		}
	}
	if err := ensureWatchOutboxSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensureWatchWakeGrantsSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensureWatchRegistrySchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensureReferenceWakeSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensureGmailPassportCreateSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensureHouseholdPlanSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensureAcceptedPlanSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensureAcceptedPlanProposalSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensureLifePulsePreferencesSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	if err := ensurePlaidSyncSchemaMarkerColumn(ctx, tx); err != nil {
		return err
	}
	var version int
	var storeID string
	var revision int64
	var watchOutboxVersion int
	var watchWakeGrantsVersion int
	var watchRegistryVersion int
	var referenceWakeVersion int
	var gmailPassportCreateVersion int
	var householdPlanVersion int
	var acceptedPlanVersion int
	var acceptedPlanProposalVersion int
	var lifePulsePreferencesVersion int
	var plaidSyncVersion int
	err = tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision, watch_outbox_schema_version, watch_wake_grants_schema_version, watch_registry_schema_version, reference_wake_schema_version, gmail_passport_create_schema_version, household_plan_schema_version, accepted_plan_schema_version, accepted_plan_proposal_schema_version, life_pulse_preferences_schema_version, plaid_sandbox_sync_schema_version FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&version, &storeID, &revision, &watchOutboxVersion, &watchWakeGrantsVersion, &watchRegistryVersion, &referenceWakeVersion, &gmailPassportCreateVersion, &householdPlanVersion, &acceptedPlanVersion, &acceptedPlanProposalVersion, &lifePulsePreferencesVersion, &plaidSyncVersion)
	if errors.Is(err, sql.ErrNoRows) {
		var otherTables int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT IN ('bhg_private_personal_meta','bhg_private_personal_continuity','bhg_private_personal_credentials','bhg_private_synthetic_continuity_demo_meta','bhg_private_synthetic_continuity_demo')`).Scan(&otherTables); err != nil {
			return fmt.Errorf("%w: inspect database before initializing private store: %v", ErrCorruptStore, err)
		}
		if otherTables != 0 {
			return fmt.Errorf("%w: refusing to initialize into a database with unrecognized tables", ErrCorruptStore)
		}
		var orphanedRows int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM bhg_private_personal_continuity) + (SELECT count(*) FROM bhg_private_personal_credentials) + (SELECT count(*) FROM bhg_private_synthetic_continuity_demo) + (SELECT count(*) FROM bhg_private_synthetic_continuity_demo_meta)`).Scan(&orphanedRows); err != nil || orphanedRows != 0 {
			return fmt.Errorf("%w: refusing to initialize over orphaned private-store rows", ErrCorruptStore)
		}
		storeID, err = newStoreID()
		if err != nil {
			return fmt.Errorf("%w: create private-store identity: %v", ErrUnavailable, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_meta(singleton, schema_version, store_id, revision, watch_outbox_schema_version, watch_registry_schema_version) VALUES (1, ?, ?, 0, 0, 0)`, schemaVersion, storeID); err != nil {
			return fmt.Errorf("%w: initialize private-store metadata: %v", ErrUnavailable, err)
		}
	} else if err != nil {
		return fmt.Errorf("%w: read private-store metadata: %v", ErrCorruptStore, err)
	} else {
		if version != schemaVersion || !validStoreID(storeID) || revision < 0 {
			return fmt.Errorf("%w: unsupported schema version or invalid metadata", ErrCorruptStore)
		}
		if watchOutboxVersion < 0 || watchOutboxVersion > watchOutboxCurrentSchemaVersion ||
			watchWakeGrantsVersion < 0 || watchWakeGrantsVersion > watchWakeGrantsCurrentSchemaVersion ||
			watchRegistryVersion < 0 || watchRegistryVersion > watchRegistryCurrentSchemaVersion ||
			referenceWakeVersion < 0 || referenceWakeVersion > referenceWakeCurrentSchemaVersion ||
			gmailPassportCreateVersion < 0 || gmailPassportCreateVersion > gmailPassportCreateCurrentSchemaVersion ||
			householdPlanVersion < 0 || householdPlanVersion > householdPlanCurrentSchemaVersion ||
			acceptedPlanVersion < 0 || acceptedPlanVersion > acceptedPlanCurrentSchemaVersion ||
			acceptedPlanProposalVersion < 0 || acceptedPlanProposalVersion > acceptedPlanProposalCurrentSchemaVersion ||
			lifePulsePreferencesVersion < 0 || lifePulsePreferencesVersion > lifePulsePreferencesCurrentSchemaVersion ||
			plaidSyncVersion < 0 || plaidSyncVersion > plaidSyncCurrentSchemaVersion {
			return fmt.Errorf("%w: unsupported private-store extension schema version", ErrCorruptStore)
		}
		var missingTables int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('bhg_private_personal_continuity','bhg_private_personal_credentials','bhg_private_synthetic_continuity_demo_meta','bhg_private_synthetic_continuity_demo')`).Scan(&missingTables); err != nil || missingTables != 4 {
			return fmt.Errorf("%w: required private-store tables are missing", ErrCorruptStore)
		}
	}
	if err := initializeSyntheticContinuityDemoMeta(ctx, tx); err != nil {
		return err
	}
	if err := migrateWatchOutboxSchema(ctx, tx, watchOutboxVersion); err != nil {
		return err
	}
	if err := migrateWatchWakeGrantsSchema(ctx, tx, watchWakeGrantsVersion); err != nil {
		return err
	}
	if err := migrateWatchRegistrySchema(ctx, tx, watchRegistryVersion, storeID); err != nil {
		return err
	}
	if err := migrateReferenceWakeSchema(ctx, tx, referenceWakeVersion, storeID); err != nil {
		return err
	}
	if err := migrateGmailPassportCreateSchema(ctx, tx, gmailPassportCreateVersion); err != nil {
		return err
	}
	if err := migrateHouseholdPlanSchema(ctx, tx, householdPlanVersion); err != nil {
		return err
	}
	if err := migrateAcceptedPlanSchema(ctx, tx, acceptedPlanVersion); err != nil {
		return err
	}
	if err := migrateAcceptedPlanProposalSchema(ctx, tx, acceptedPlanProposalVersion); err != nil {
		return err
	}
	if err := migrateLifePulsePreferencesSchema(ctx, tx, lifePulsePreferencesVersion); err != nil {
		return err
	}
	if err := migratePlaidSyncSchema(ctx, tx, plaidSyncVersion); err != nil {
		return err
	}
	var householdPlanTables int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'bhg_private_personal_household_plans'`).Scan(&householdPlanTables); err != nil || householdPlanTables != 1 {
		return fmt.Errorf("%w: required household plan table is missing", ErrCorruptStore)
	}
	var acceptedPlanTables int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, acceptedPlanTable).Scan(&acceptedPlanTables); err != nil || acceptedPlanTables != 1 {
		return fmt.Errorf("%w: required accepted plan table is missing", ErrCorruptStore)
	}
	var acceptedPlanProposalTables int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, acceptedPlanProposalTable).Scan(&acceptedPlanProposalTables); err != nil || acceptedPlanProposalTables != 1 {
		return fmt.Errorf("%w: required accepted plan proposal table is missing", ErrCorruptStore)
	}
	var lifePulsePreferencesTables int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, lifePulsePreferencesTable).Scan(&lifePulsePreferencesTables); err != nil || lifePulsePreferencesTables != 1 {
		return fmt.Errorf("%w: required Life Pulse preference table is missing", ErrCorruptStore)
	}
	for _, table := range []string{plaidItemsTable, plaidSyncStateTable, plaidTransactionsTable} {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count); err != nil || count != 1 {
			return fmt.Errorf("%w: required Plaid Sandbox sync table %s is missing", ErrCorruptStore, table)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: commit private-store schema: %v", ErrUnavailable, err)
	}
	committed = true
	return nil
}

func (s *store) currentStoreID(ctx context.Context, tx *sql.Tx) (string, uint64, error) {
	if s.closed.Load() {
		return "", 0, ErrStoreClosed
	}
	var storeID string
	var revision int64
	if err := tx.QueryRowContext(ctx, `SELECT store_id, revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&storeID, &revision); err != nil {
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, fmt.Errorf("%w: private-store metadata is missing", ErrCorruptStore)
		}
		return "", 0, fmt.Errorf("%w: read private-store revision: %v", ErrUnavailable, err)
	}
	if !validStoreID(storeID) || revision < 0 {
		return "", 0, fmt.Errorf("%w: read private-store revision", ErrCorruptStore)
	}
	return storeID, uint64(revision), nil
}

func (s *store) ensureOpen(ctx context.Context) error {
	if s == nil || s.db == nil || s.conn == nil || s.closed.Load() {
		return ErrStoreClosed
	}
	if ctx == nil {
		return ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var one int
	if err := s.conn.QueryRowContext(ctx, `SELECT 1`).Scan(&one); err != nil {
		return fmt.Errorf("%w: reserved database connection failed: %v", ErrUnavailable, err)
	}
	return nil
}

func (s *store) Close() error {
	if s == nil || s.db == nil || !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	var closeErrors []error
	if s.conn != nil {
		if err := s.conn.Close(); err != nil {
			closeErrors = append(closeErrors, err)
		}
	}
	if err := s.db.Close(); err != nil {
		closeErrors = append(closeErrors, err)
	}
	if len(closeErrors) != 0 {
		return fmt.Errorf("%w: close protected database: %v", ErrUnavailable, errors.Join(closeErrors...))
	}
	return nil
}

var _ Store = (*store)(nil)
