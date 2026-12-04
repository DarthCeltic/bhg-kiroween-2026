package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	lifePulsePreferencesCurrentSchemaVersion = 1
	lifePulsePreferencesSchemaMarkerColumn   = "life_pulse_preferences_schema_version"
	lifePulsePreferencesTable                = "bhg_private_personal_life_pulse_preferences"
)

const createLifePulsePreferencesTable = `CREATE TABLE bhg_private_personal_life_pulse_preferences (
	owner_id TEXT PRIMARY KEY,
	schema_version INTEGER NOT NULL CHECK (schema_version = 1),
	preference_revision INTEGER NOT NULL CHECK (preference_revision > 0),
	store_revision INTEGER NOT NULL CHECK (store_revision > 0),
	payload BLOB NOT NULL CHECK (length(payload) <= 8192),
	canonical_sha256 TEXT NOT NULL CHECK (length(canonical_sha256) = 64),
	recorded_at TEXT NOT NULL
) WITHOUT ROWID`

func ensureLifePulsePreferencesSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect Life Pulse preference migration marker: %v", ErrCorruptStore, err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, declaredType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read Life Pulse preference migration marker: %v", ErrCorruptStore, err)
		}
		if name != lifePulsePreferencesSchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: Life Pulse preference migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate Life Pulse preference migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close Life Pulse preference migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN life_pulse_preferences_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (life_pulse_preferences_schema_version IN (0, 1))`); err != nil {
		return fmt.Errorf("%w: add Life Pulse preference migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateLifePulsePreferencesSchema(ctx context.Context, tx *sql.Tx, version int) error {
	var installedSQL string
	err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, lifePulsePreferencesTable).Scan(&installedSQL)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: inspect Life Pulse preferences schema: %v", ErrCorruptStore, err)
	}
	switch version {
	case 0:
		if err == nil {
			return fmt.Errorf("%w: Life Pulse preference table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createLifePulsePreferencesTable); err != nil {
			return fmt.Errorf("%w: create Life Pulse preference schema: %v", ErrUnavailable, err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET life_pulse_preferences_schema_version = ? WHERE singleton = 1 AND life_pulse_preferences_schema_version = 0`, lifePulsePreferencesCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record Life Pulse preference schema migration: %v", ErrUnavailable, err)
		}
		rows, err := result.RowsAffected()
		if err != nil || rows != 1 {
			return fmt.Errorf("%w: Life Pulse preference migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case lifePulsePreferencesCurrentSchemaVersion:
		if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(installedSQL) != strings.TrimSpace(createLifePulsePreferencesTable) {
			return fmt.Errorf("%w: Life Pulse preference table is missing or changed", ErrCorruptStore)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported Life Pulse preference schema version", ErrCorruptStore)
	}
}
