package privatepersonal

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	referenceWakeCurrentSchemaVersion = 1
	referenceWakeSchemaMarkerColumn   = "reference_wake_schema_version"
	referenceWakeTableName            = "bhg_private_personal_reference_wake"
	referenceWakeMaxCheckpointBytes   = 2 << 20
)

const createReferenceWakeTable = `CREATE TABLE bhg_private_personal_reference_wake (
	singleton INTEGER NOT NULL PRIMARY KEY CHECK (typeof(singleton) = 'integer' AND singleton = 1),
	schema_version INTEGER NOT NULL CHECK (typeof(schema_version) = 'integer' AND schema_version = 1),
	store_id TEXT NOT NULL CHECK (typeof(store_id) = 'text' AND length(CAST(store_id AS BLOB)) = 35),
	revision INTEGER NOT NULL CHECK (typeof(revision) = 'integer' AND revision >= 0),
	payload BLOB NOT NULL CHECK (typeof(payload) = 'blob' AND length(payload) BETWEEN 1 AND 2097152),
	payload_sha256 TEXT NOT NULL CHECK (typeof(payload_sha256) = 'text' AND length(CAST(payload_sha256 AS BLOB)) = 64 AND payload_sha256 = lower(payload_sha256))
)`

var _ connectors.ReferenceWakeStateRepository = (*PaperlessReferenceWakeRepository)(nil)
var _ connectors.ReferenceWakePersistenceReporter = (*PaperlessReferenceWakeRepository)(nil)

// PaperlessReferenceWakeRepository stores only digest-derived synthetic
// Paperless change IDs, cursors, and redacted wake receipts. It never stores
// document text, titles, provider tokens, Gmail state, or real connector data.
// Its SQLCipher backing remains an unqualified storage candidate.
type PaperlessReferenceWakeRepository struct {
	store *store
}

// PaperlessReferenceWakeRepositoryProvider exposes a repository backed by the
// same service-owned SQLCipher store and reserved connection as the caller.
type PaperlessReferenceWakeRepositoryProvider interface {
	PaperlessReferenceWakeRepository() (*PaperlessReferenceWakeRepository, error)
}

// NewPaperlessReferenceWakeRepository binds the synthetic-only checkpoint
// adapter to an already-open store. It never opens another database and does
// not enable durable storage for any real connector.
func NewPaperlessReferenceWakeRepository(candidate Store) (*PaperlessReferenceWakeRepository, error) {
	if candidate == nil {
		return nil, connectors.ErrReferenceWakeRepositoryUnavailable
	}
	if underlying, ok := candidate.(*store); ok {
		if underlying == nil || underlying.db == nil || underlying.conn == nil || underlying.closed.Load() {
			return nil, connectors.ErrReferenceWakeRepositoryUnavailable
		}
		return &PaperlessReferenceWakeRepository{store: underlying}, nil
	}
	if provider, ok := candidate.(PaperlessReferenceWakeRepositoryProvider); ok {
		repository, err := provider.PaperlessReferenceWakeRepository()
		if err != nil {
			return nil, errors.Join(connectors.ErrReferenceWakeRepositoryUnavailable, err)
		}
		if repository == nil || repository.store == nil || repository.store.closed.Load() {
			return nil, connectors.ErrReferenceWakeRepositoryUnavailable
		}
		return repository, nil
	}
	return nil, connectors.ErrReferenceWakeRepositoryUnavailable
}

func (s *store) PaperlessReferenceWakeRepository() (*PaperlessReferenceWakeRepository, error) {
	return NewPaperlessReferenceWakeRepository(s)
}

// ReferenceWakePersistenceMode is deliberately weaker than a qualification
// claim. It tells the synthetic UI that the cursor is in the service-store
// candidate while F13 acceptance remains open.
func (*PaperlessReferenceWakeRepository) ReferenceWakePersistenceMode() string {
	return connectors.ReferenceWakePersistenceCandidate
}

func (repository *PaperlessReferenceWakeRepository) Snapshot(ctx context.Context) (connectors.ReferenceWakeCheckpoint, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	repository.store.referenceWakeMu.Lock()
	defer repository.store.referenceWakeMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, referenceWakeDatabaseError(ctx, "begin checkpoint read", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	checkpoint, _, err := readReferenceWakeCheckpoint(ctx, tx, storeID)
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	if err := tx.Commit(); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, referenceWakeDatabaseError(ctx, "commit checkpoint read", err)
	}
	committed = true
	return checkpoint, nil
}

func (repository *PaperlessReferenceWakeRepository) Commit(ctx context.Context, expectedStoreID string, expectedRevision uint64, next connectors.ReferenceWakeCheckpoint) (connectors.ReferenceWakeCheckpoint, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	if expectedRevision >= uint64(1<<63-1) || next.StoreID != expectedStoreID || next.Revision != expectedRevision {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryCorrupt
	}
	repository.store.referenceWakeMu.Lock()
	defer repository.store.referenceWakeMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, referenceWakeDatabaseError(ctx, "begin checkpoint compare-and-swap", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	if storeID != expectedStoreID {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryConflict
	}
	current, currentDigest, err := readReferenceWakeCheckpoint(ctx, tx, storeID)
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	if current.Revision != expectedRevision {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryConflict
	}
	next.Revision = expectedRevision + 1
	if connectors.ValidatePaperlessReferenceWakeCheckpoint(next) != nil {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryCorrupt
	}
	payload, digest, err := encodeReferenceWakeCheckpoint(next)
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_reference_wake
		SET schema_version = ?, store_id = ?, revision = ?, payload = ?, payload_sha256 = ?
		WHERE singleton = 1 AND schema_version = ? AND store_id = ? AND revision = ? AND payload_sha256 = ?`,
		referenceWakeCurrentSchemaVersion, storeID, next.Revision, payload, digest,
		referenceWakeCurrentSchemaVersion, storeID, expectedRevision, currentDigest)
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, referenceWakeDatabaseError(ctx, "update checkpoint", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, referenceWakeDatabaseError(ctx, "read compare-and-swap result", err)
	}
	if updated == 0 {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryConflict
	}
	if updated != 1 {
		return connectors.ReferenceWakeCheckpoint{}, connectors.ErrReferenceWakeRepositoryCorrupt
	}
	if err := tx.Commit(); err != nil {
		return connectors.ReferenceWakeCheckpoint{}, referenceWakeDatabaseError(ctx, "commit checkpoint", err)
	}
	committed = true
	return next, nil
}

func (repository *PaperlessReferenceWakeRepository) ensureOpen(ctx context.Context) error {
	if repository == nil || repository.store == nil {
		return connectors.ErrReferenceWakeRepositoryUnavailable
	}
	if err := repository.store.ensureOpen(ctx); err != nil {
		return referenceWakeDatabaseError(ctx, "access protected store", err)
	}
	return nil
}

func ensureReferenceWakeSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect reference-wake migration marker: %v", ErrCorruptStore, err)
	}
	found := false
	for rows.Next() {
		var cid int
		var name, declaredType string
		var notNull, primaryKey int
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read reference-wake migration marker: %v", ErrCorruptStore, err)
		}
		if name != referenceWakeSchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: reference-wake migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate reference-wake migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close reference-wake migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN reference_wake_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (reference_wake_schema_version IN (0, 1))`); err != nil {
		return fmt.Errorf("%w: add reference-wake migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateReferenceWakeSchema(ctx context.Context, tx *sql.Tx, version int, storeID string) error {
	exists, err := referenceWakeTableExists(ctx, tx)
	if err != nil {
		return err
	}
	switch version {
	case 0:
		if exists {
			return fmt.Errorf("%w: reference-wake table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createReferenceWakeTable); err != nil {
			return fmt.Errorf("%w: create reference-wake schema: %v", ErrUnavailable, err)
		}
		if err := validateReferenceWakeTableSchema(ctx, tx); err != nil {
			return err
		}
		initial := connectors.ReferenceWakeCheckpoint{
			SchemaVersion: connectors.ReferenceWakeCheckpointSchemaVersion,
			StoreID:       storeID,
			ConnectorID:   connectors.PaperlessSyntheticID,
			EventSource:   connectors.PaperlessSyntheticSource,
		}
		payload, digest, err := encodeReferenceWakeCheckpoint(initial)
		if err != nil {
			return fmt.Errorf("%w: encode initial synthetic checkpoint: %v", ErrCorruptStore, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_reference_wake(singleton, schema_version, store_id, revision, payload, payload_sha256) VALUES (1, ?, ?, 0, ?, ?)`, referenceWakeCurrentSchemaVersion, storeID, payload, digest); err != nil {
			return fmt.Errorf("%w: initialize synthetic reference-wake checkpoint: %v", ErrUnavailable, err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET reference_wake_schema_version = ? WHERE singleton = 1 AND reference_wake_schema_version = 0`, referenceWakeCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record reference-wake schema migration: %v", ErrUnavailable, err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected != 1 {
			return fmt.Errorf("%w: reference-wake migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case referenceWakeCurrentSchemaVersion:
		if !exists {
			return fmt.Errorf("%w: reference-wake table is missing after migration", ErrCorruptStore)
		}
		if err := validateReferenceWakeTableSchema(ctx, tx); err != nil {
			return err
		}
		if _, _, err := readReferenceWakeCheckpoint(ctx, tx, storeID); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported reference-wake schema version", ErrCorruptStore)
	}
}

func referenceWakeTableExists(ctx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, referenceWakeTableName).Scan(&count); err != nil {
		return false, fmt.Errorf("%w: inspect reference-wake table: %v", ErrCorruptStore, err)
	}
	if count < 0 || count > 1 {
		return false, fmt.Errorf("%w: inspect reference-wake table: invalid table count %d", ErrCorruptStore, count)
	}
	return count == 1, nil
}

func validateReferenceWakeTableSchema(ctx context.Context, tx *sql.Tx) error {
	type column struct {
		name, kind       string
		notNull, primary int
	}
	want := []column{
		{name: "singleton", kind: "INTEGER", notNull: 1, primary: 1},
		{name: "schema_version", kind: "INTEGER", notNull: 1},
		{name: "store_id", kind: "TEXT", notNull: 1},
		{name: "revision", kind: "INTEGER", notNull: 1},
		{name: "payload", kind: "BLOB", notNull: 1},
		{name: "payload_sha256", kind: "TEXT", notNull: 1},
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_reference_wake)`)
	if err != nil {
		return fmt.Errorf("%w: inspect reference-wake schema: %v", ErrCorruptStore, err)
	}
	index := 0
	for rows.Next() {
		var cid, notNull, primary int
		var name, kind string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primary); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read reference-wake schema: %v", ErrCorruptStore, err)
		}
		if index >= len(want) || name != want[index].name || !strings.EqualFold(kind, want[index].kind) || notNull != want[index].notNull || primary != want[index].primary {
			_ = rows.Close()
			return fmt.Errorf("%w: reference-wake schema is unsupported", ErrCorruptStore)
		}
		index++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate reference-wake schema: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close reference-wake schema: %v", ErrUnavailable, err)
	}
	if index != len(want) {
		return fmt.Errorf("%w: reference-wake schema has missing columns", ErrCorruptStore)
	}
	return nil
}

func encodeReferenceWakeCheckpoint(checkpoint connectors.ReferenceWakeCheckpoint) ([]byte, string, error) {
	if connectors.ValidatePaperlessReferenceWakeCheckpoint(checkpoint) != nil {
		return nil, "", connectors.ErrReferenceWakeRepositoryCorrupt
	}
	payload, err := json.Marshal(checkpoint)
	if err != nil || len(payload) == 0 || len(payload) > referenceWakeMaxCheckpointBytes {
		return nil, "", connectors.ErrReferenceWakeRepositoryCorrupt
	}
	digest := sha256.Sum256(payload)
	return payload, hex.EncodeToString(digest[:]), nil
}

func readReferenceWakeCheckpoint(ctx context.Context, tx *sql.Tx, expectedStoreID string) (connectors.ReferenceWakeCheckpoint, string, error) {
	var schemaVersion int
	var storeID string
	var revision int64
	var payload []byte
	var storedDigest string
	err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision, payload, payload_sha256 FROM bhg_private_personal_reference_wake WHERE singleton = 1`).Scan(&schemaVersion, &storeID, &revision, &payload, &storedDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return connectors.ReferenceWakeCheckpoint{}, "", connectors.ErrReferenceWakeRepositoryCorrupt
	}
	if err != nil {
		return connectors.ReferenceWakeCheckpoint{}, "", referenceWakeDatabaseError(ctx, "read checkpoint", err)
	}
	if schemaVersion != referenceWakeCurrentSchemaVersion || !validStoreID(expectedStoreID) || storeID != expectedStoreID || revision < 0 || len(payload) == 0 || len(payload) > referenceWakeMaxCheckpointBytes || len(storedDigest) != sha256.Size*2 {
		return connectors.ReferenceWakeCheckpoint{}, "", connectors.ErrReferenceWakeRepositoryCorrupt
	}
	actual := sha256.Sum256(payload)
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(actual[:])), []byte(storedDigest)) != 1 {
		return connectors.ReferenceWakeCheckpoint{}, "", connectors.ErrReferenceWakeRepositoryCorrupt
	}
	var checkpoint connectors.ReferenceWakeCheckpoint
	if err := strictjson.Decode(payload, &checkpoint); err != nil || connectors.ValidatePaperlessReferenceWakeCheckpoint(checkpoint) != nil ||
		checkpoint.StoreID != storeID || checkpoint.Revision != uint64(revision) {
		return connectors.ReferenceWakeCheckpoint{}, "", connectors.ErrReferenceWakeRepositoryCorrupt
	}
	return checkpoint, storedDigest, nil
}

func referenceWakeDatabaseError(ctx context.Context, stage string, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch coded.Code() & 0xff {
		case 1, 11, 26: // SQLITE_ERROR, SQLITE_CORRUPT, SQLITE_NOTADB.
			return fmt.Errorf("%w: %s", connectors.ErrReferenceWakeRepositoryCorrupt, stage)
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED.
			return connectors.ErrReferenceWakeRepositoryConflict
		}
	}
	return fmt.Errorf("%w: %s", connectors.ErrReferenceWakeRepositoryUnavailable, stage)
}
