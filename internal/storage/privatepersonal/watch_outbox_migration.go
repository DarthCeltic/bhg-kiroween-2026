package privatepersonal

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const (
	watchOutboxCurrentSchemaVersion = 1
	watchOutboxTableName            = "bhg_private_personal_watch_outbox"
	watchOutboxSchemaMarkerColumn   = "watch_outbox_schema_version"
)

const createWatchOutboxTable = `CREATE TABLE bhg_private_personal_watch_outbox (
	event_id TEXT NOT NULL PRIMARY KEY CHECK (typeof(event_id) = 'text' AND length(CAST(event_id AS BLOB)) = 76),
	kind TEXT NOT NULL CHECK (typeof(kind) = 'text' AND length(CAST(kind AS BLOB)) BETWEEN 1 AND 64),
	source TEXT NOT NULL CHECK (typeof(source) = 'text' AND length(CAST(source AS BLOB)) BETWEEN 1 AND 64),
	watch_id TEXT NOT NULL CHECK (typeof(watch_id) = 'text' AND length(CAST(watch_id AS BLOB)) = 38),
	baseline_version_id TEXT NOT NULL CHECK (typeof(baseline_version_id) = 'text' AND length(CAST(baseline_version_id AS BLOB)) = 40),
	baseline_source_id TEXT NOT NULL CHECK (typeof(baseline_source_id) = 'text' AND length(CAST(baseline_source_id AS BLOB)) = 36),
	baseline_sha256 TEXT NOT NULL CHECK (typeof(baseline_sha256) = 'text' AND length(CAST(baseline_sha256 AS BLOB)) = 64),
	current_version_id TEXT NOT NULL CHECK (typeof(current_version_id) = 'text' AND length(CAST(current_version_id AS BLOB)) = 40),
	current_source_id TEXT NOT NULL CHECK (typeof(current_source_id) = 'text' AND length(CAST(current_source_id AS BLOB)) = 36),
	current_sha256 TEXT NOT NULL CHECK (typeof(current_sha256) = 'text' AND length(CAST(current_sha256 AS BLOB)) = 64),
	grant_id TEXT NOT NULL CHECK (typeof(grant_id) = 'text' AND length(CAST(grant_id AS BLOB)) = 38),
	content_sha256 TEXT NOT NULL CHECK (typeof(content_sha256) = 'text' AND length(CAST(content_sha256 AS BLOB)) = 64),
	status TEXT NOT NULL CHECK (typeof(status) = 'text' AND status IN ('pending', 'delivered')),
	wake_event_id TEXT CHECK (wake_event_id IS NULL OR (typeof(wake_event_id) = 'text' AND length(CAST(wake_event_id AS BLOB)) = 36)),
	wake_payload_sha256 TEXT CHECK (wake_payload_sha256 IS NULL OR (typeof(wake_payload_sha256) = 'text' AND length(CAST(wake_payload_sha256 AS BLOB)) = 64)),
	wake_duplicate INTEGER NOT NULL DEFAULT 0 CHECK (typeof(wake_duplicate) = 'integer' AND wake_duplicate IN (0, 1)),
	created_at_utc TEXT NOT NULL CHECK (typeof(created_at_utc) = 'text' AND length(CAST(created_at_utc AS BLOB)) BETWEEN 1 AND 30),
	delivered_at_utc TEXT CHECK (delivered_at_utc IS NULL OR (typeof(delivered_at_utc) = 'text' AND length(CAST(delivered_at_utc AS BLOB)) BETWEEN 1 AND 30)),
	CHECK (
		(status = 'pending' AND wake_event_id IS NULL AND wake_payload_sha256 IS NULL AND wake_duplicate = 0 AND delivered_at_utc IS NULL)
		OR
		(status = 'delivered' AND wake_event_id IS NOT NULL AND wake_payload_sha256 IS NOT NULL AND delivered_at_utc IS NOT NULL)
	)
)`

func ensureWatchOutboxSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect private-store migration marker: %v", ErrCorruptStore, err)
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
			return fmt.Errorf("%w: read private-store migration marker: %v", ErrCorruptStore, err)
		}
		if name != watchOutboxSchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: private-store Watch outbox migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate private-store migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close private-store migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	_, err = tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN watch_outbox_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (watch_outbox_schema_version IN (0, 1))`)
	if err != nil {
		return fmt.Errorf("%w: add private-store Watch outbox migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateWatchOutboxSchema(ctx context.Context, tx *sql.Tx, version int) error {
	exists, err := watchOutboxTableExists(ctx, tx)
	if err != nil {
		return err
	}
	switch version {
	case 0:
		if exists {
			return fmt.Errorf("%w: Watch outbox table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createWatchOutboxTable); err != nil {
			return fmt.Errorf("%w: create Watch outbox schema: %v", ErrUnavailable, err)
		}
		if err := validateWatchOutboxTableSchema(ctx, tx); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET watch_outbox_schema_version = ? WHERE singleton = 1 AND watch_outbox_schema_version = 0`, watchOutboxCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record Watch outbox schema migration: %v", ErrUnavailable, err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected != 1 {
			return fmt.Errorf("%w: Watch outbox migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case watchOutboxCurrentSchemaVersion:
		if !exists {
			return fmt.Errorf("%w: Watch outbox table is missing after migration", ErrCorruptStore)
		}
		return validateWatchOutboxTableSchema(ctx, tx)
	default:
		return fmt.Errorf("%w: unsupported Watch outbox schema version", ErrCorruptStore)
	}
}

func watchOutboxTableExists(ctx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, watchOutboxTableName).Scan(&count); err != nil {
		return false, fmt.Errorf("%w: inspect Watch outbox table: %v", ErrCorruptStore, err)
	}
	if count < 0 || count > 1 {
		return false, fmt.Errorf("%w: Watch outbox table catalog is contradictory", ErrCorruptStore)
	}
	return count == 1, nil
}

func validateWatchOutboxTableSchema(ctx context.Context, tx *sql.Tx) error {
	type column struct {
		name    string
		kind    string
		notNull int
		primary int
	}

	want := []column{
		{name: "event_id", kind: "TEXT", notNull: 1, primary: 1},
		{name: "kind", kind: "TEXT", notNull: 1},
		{name: "source", kind: "TEXT", notNull: 1},
		{name: "watch_id", kind: "TEXT", notNull: 1},
		{name: "baseline_version_id", kind: "TEXT", notNull: 1},
		{name: "baseline_source_id", kind: "TEXT", notNull: 1},
		{name: "baseline_sha256", kind: "TEXT", notNull: 1},
		{name: "current_version_id", kind: "TEXT", notNull: 1},
		{name: "current_source_id", kind: "TEXT", notNull: 1},
		{name: "current_sha256", kind: "TEXT", notNull: 1},
		{name: "grant_id", kind: "TEXT", notNull: 1},
		{name: "content_sha256", kind: "TEXT", notNull: 1},
		{name: "status", kind: "TEXT", notNull: 1},
		{name: "wake_event_id", kind: "TEXT"},
		{name: "wake_payload_sha256", kind: "TEXT"},
		{name: "wake_duplicate", kind: "INTEGER", notNull: 1},
		{name: "created_at_utc", kind: "TEXT", notNull: 1},
		{name: "delivered_at_utc", kind: "TEXT"},
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_watch_outbox)`)
	if err != nil {
		return fmt.Errorf("%w: inspect Watch outbox table schema: %v", ErrCorruptStore, err)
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
			return fmt.Errorf("%w: read Watch outbox table schema: %v", ErrCorruptStore, err)
		}
		if index >= len(want) || name != want[index].name || !strings.EqualFold(declaredType, want[index].kind) || notNull != want[index].notNull || primary != want[index].primary {
			_ = rows.Close()
			return fmt.Errorf("%w: Watch outbox table schema is unsupported", ErrCorruptStore)
		}
		index++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate Watch outbox table schema: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close Watch outbox table schema: %v", ErrUnavailable, err)
	}
	if index != len(want) {
		return fmt.Errorf("%w: Watch outbox table schema is incomplete", ErrCorruptStore)
	}
	return nil
}
