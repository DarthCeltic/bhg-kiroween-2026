package privatepersonal

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const (
	watchWakeGrantsCurrentSchemaVersion = 1
	watchWakeGrantsTableName            = "bhg_private_personal_watch_wake_grants"
	watchWakeGrantsSchemaMarkerColumn   = "watch_wake_grants_schema_version"
)

const createWatchWakeGrantsTable = `CREATE TABLE bhg_private_personal_watch_wake_grants (
	grant_id TEXT NOT NULL PRIMARY KEY CHECK (typeof(grant_id) = 'text' AND length(CAST(grant_id AS BLOB)) = 38),
	owner_id TEXT NOT NULL CHECK (typeof(owner_id) = 'text' AND length(CAST(owner_id AS BLOB)) = 74),
	event_id TEXT NOT NULL CHECK (typeof(event_id) = 'text' AND length(CAST(event_id AS BLOB)) = 76),
	content_sha256 TEXT NOT NULL CHECK (typeof(content_sha256) = 'text' AND length(CAST(content_sha256 AS BLOB)) = 64),
	expires_at_utc TEXT NOT NULL CHECK (typeof(expires_at_utc) = 'text' AND length(CAST(expires_at_utc AS BLOB)) BETWEEN 1 AND 30),
	revoked INTEGER NOT NULL DEFAULT 0 CHECK (typeof(revoked) = 'integer' AND revoked IN (0, 1))
)`

func ensureWatchWakeGrantsSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect Watch wake grants migration marker: %v", ErrCorruptStore, err)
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
			return fmt.Errorf("%w: read Watch wake grants migration marker: %v", ErrCorruptStore, err)
		}
		if name != watchWakeGrantsSchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: Watch wake grants migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate Watch wake grants migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close Watch wake grants migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	_, err = tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN watch_wake_grants_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (watch_wake_grants_schema_version IN (0, 1))`)
	if err != nil {
		return fmt.Errorf("%w: add Watch wake grants migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateWatchWakeGrantsSchema(ctx context.Context, tx *sql.Tx, version int) error {
	exists, err := watchWakeGrantsTableExists(ctx, tx)
	if err != nil {
		return err
	}
	switch version {
	case 0:
		if exists {
			return fmt.Errorf("%w: Watch wake grants table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createWatchWakeGrantsTable); err != nil {
			return fmt.Errorf("%w: create Watch wake grants schema: %v", ErrUnavailable, err)
		}
		if err := validateWatchWakeGrantsTableSchema(ctx, tx); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET watch_wake_grants_schema_version = ? WHERE singleton = 1 AND watch_wake_grants_schema_version = 0`, watchWakeGrantsCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record Watch wake grants schema migration: %v", ErrUnavailable, err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected != 1 {
			return fmt.Errorf("%w: Watch wake grants migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case watchWakeGrantsCurrentSchemaVersion:
		if !exists {
			return fmt.Errorf("%w: Watch wake grants table is missing after migration", ErrCorruptStore)
		}
		return validateWatchWakeGrantsTableSchema(ctx, tx)
	default:
		return fmt.Errorf("%w: unsupported Watch wake grants schema version", ErrCorruptStore)
	}
}

func watchWakeGrantsTableExists(ctx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, watchWakeGrantsTableName).Scan(&count); err != nil {
		return false, fmt.Errorf("%w: inspect Watch wake grants table: %v", ErrCorruptStore, err)
	}
	if count < 0 || count > 1 {
		return false, fmt.Errorf("%w: Watch wake grants table catalog is contradictory", ErrCorruptStore)
	}
	return count == 1, nil
}

func validateWatchWakeGrantsTableSchema(ctx context.Context, tx *sql.Tx) error {
	type column struct {
		name    string
		kind    string
		notNull int
		primary int
	}
	want := []column{
		{name: "grant_id", kind: "TEXT", notNull: 1, primary: 1},
		{name: "owner_id", kind: "TEXT", notNull: 1},
		{name: "event_id", kind: "TEXT", notNull: 1},
		{name: "content_sha256", kind: "TEXT", notNull: 1},
		{name: "expires_at_utc", kind: "TEXT", notNull: 1},
		{name: "revoked", kind: "INTEGER", notNull: 1},
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_watch_wake_grants)`)
	if err != nil {
		return fmt.Errorf("%w: inspect Watch wake grants schema: %v", ErrCorruptStore, err)
	}
	index := 0
	for rows.Next() {
		var cid int
		var name string
		var declaredType string
		var notNull int
		var defaultValue sql.NullString
		var primary int
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primary); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read Watch wake grants schema: %v", ErrCorruptStore, err)
		}
		if index >= len(want) || name != want[index].name || !strings.EqualFold(declaredType, want[index].kind) || notNull != want[index].notNull || primary != want[index].primary {
			_ = rows.Close()
			return fmt.Errorf("%w: Watch wake grants schema is unsupported", ErrCorruptStore)
		}
		index++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate Watch wake grants schema: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close Watch wake grants schema: %v", ErrUnavailable, err)
	}
	if index != len(want) {
		return fmt.Errorf("%w: Watch wake grants schema is incomplete", ErrCorruptStore)
	}
	return nil
}
