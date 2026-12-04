package privatepersonal

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

const (
	watchRegistryCurrentSchemaVersion = 1
	watchRegistryTableName            = "bhg_private_personal_watch_registry"
	watchRegistrySchemaMarkerColumn   = "watch_registry_schema_version"
)

const createWatchRegistryTable = `CREATE TABLE bhg_private_personal_watch_registry (
	singleton INTEGER NOT NULL PRIMARY KEY CHECK (typeof(singleton) = 'integer' AND singleton = 1),
	schema_version INTEGER NOT NULL CHECK (typeof(schema_version) = 'integer' AND schema_version = 1),
	store_id TEXT NOT NULL CHECK (typeof(store_id) = 'text' AND length(CAST(store_id AS BLOB)) = 35),
	revision INTEGER NOT NULL CHECK (typeof(revision) = 'integer' AND revision >= 0),
	payload BLOB NOT NULL CHECK (typeof(payload) = 'blob' AND length(payload) BETWEEN 1 AND 8388608),
	payload_sha256 TEXT NOT NULL CHECK (typeof(payload_sha256) = 'text' AND length(CAST(payload_sha256 AS BLOB)) = 64 AND payload_sha256 = lower(payload_sha256))
)`

func ensureWatchRegistrySchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect Watch registry migration marker: %v", ErrCorruptStore, err)
	}
	found := false
	for rows.Next() {
		var cid int
		var name string
		var declaredType string
		var notNull int
		var defaultValue sql.NullString
		var primaryKey int
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read Watch registry migration marker: %v", ErrCorruptStore, err)
		}
		if name != watchRegistrySchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: Watch registry migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate Watch registry migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close Watch registry migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	_, err = tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN watch_registry_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (watch_registry_schema_version IN (0, 1))`)
	if err != nil {
		return fmt.Errorf("%w: add Watch registry migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateWatchRegistrySchema(ctx context.Context, tx *sql.Tx, version int, storeID string) error {
	exists, err := watchRegistryTableExists(ctx, tx)
	if err != nil {
		return err
	}
	switch version {
	case 0:
		if exists {
			return fmt.Errorf("%w: Watch registry table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createWatchRegistryTable); err != nil {
			return fmt.Errorf("%w: create Watch registry schema: %v", ErrUnavailable, err)
		}
		if err := validateWatchRegistryTableSchema(ctx, tx); err != nil {
			return err
		}
		checkpoint := watch.RegistryCheckpoint{SchemaVersion: watch.RegistryCheckpointVersion, Revision: 0, Watches: []watch.RepositoryWatch{}}
		payload, digest, err := encodeWatchRegistryCheckpoint(checkpoint)
		if err != nil {
			return fmt.Errorf("%w: create the initial empty Watch registry checkpoint: %v", ErrCorruptStore, err)
		}
		if !validStoreID(storeID) {
			return fmt.Errorf("%w: Watch registry migration has an invalid store identity", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_watch_registry(singleton, schema_version, store_id, revision, payload, payload_sha256) VALUES (1, ?, ?, 0, ?, ?)`, watchRegistryCurrentSchemaVersion, storeID, payload, digest); err != nil {
			return fmt.Errorf("%w: initialize Watch registry checkpoint: %v", ErrUnavailable, err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET watch_registry_schema_version = ? WHERE singleton = 1 AND watch_registry_schema_version = 0`, watchRegistryCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record Watch registry schema migration: %v", ErrUnavailable, err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected != 1 {
			return fmt.Errorf("%w: Watch registry migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case watchRegistryCurrentSchemaVersion:
		if !exists {
			return fmt.Errorf("%w: Watch registry table is missing after migration", ErrCorruptStore)
		}
		if err := validateWatchRegistryTableSchema(ctx, tx); err != nil {
			return err
		}
		if _, _, err := readWatchRegistryCheckpoint(ctx, tx, storeID); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported Watch registry schema version", ErrCorruptStore)
	}
}

func watchRegistryTableExists(ctx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, watchRegistryTableName).Scan(&count); err != nil {
		return false, fmt.Errorf("%w: inspect Watch registry table: %v", ErrCorruptStore, err)
	}
	if count < 0 || count > 1 {
		return false, fmt.Errorf("%w: Watch registry table catalog is contradictory", ErrCorruptStore)
	}
	return count == 1, nil
}

func validateWatchRegistryTableSchema(ctx context.Context, tx *sql.Tx) error {
	type column struct {
		name    string
		kind    string
		notNull int
		primary int
	}
	want := []column{
		{name: "singleton", kind: "INTEGER", notNull: 1, primary: 1},
		{name: "schema_version", kind: "INTEGER", notNull: 1},
		{name: "store_id", kind: "TEXT", notNull: 1},
		{name: "revision", kind: "INTEGER", notNull: 1},
		{name: "payload", kind: "BLOB", notNull: 1},
		{name: "payload_sha256", kind: "TEXT", notNull: 1},
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_watch_registry)`)
	if err != nil {
		return fmt.Errorf("%w: inspect Watch registry schema: %v", ErrCorruptStore, err)
	}
	index := 0
	for rows.Next() {
		var cid int
		var name string
		var declaredType string
		var notNull int
		var defaultValue sql.NullString
		var primaryKey int
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read Watch registry schema: %v", ErrCorruptStore, err)
		}
		if index >= len(want) || name != want[index].name || !strings.EqualFold(declaredType, want[index].kind) || notNull != want[index].notNull || primaryKey != want[index].primary {
			_ = rows.Close()
			return fmt.Errorf("%w: Watch registry schema is unsupported", ErrCorruptStore)
		}
		index++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate Watch registry schema: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close Watch registry schema: %v", ErrUnavailable, err)
	}
	if index != len(want) {
		return fmt.Errorf("%w: Watch registry schema has missing columns", ErrCorruptStore)
	}
	return nil
}
