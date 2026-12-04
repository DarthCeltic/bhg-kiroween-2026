package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	householdPlanCurrentSchemaVersion = 1
	householdPlanSchemaMarkerColumn   = "household_plan_schema_version"
)

const createHouseholdPlanTable = `CREATE TABLE bhg_private_personal_household_plans (
	owner_id TEXT PRIMARY KEY,
	schema_version INTEGER NOT NULL CHECK (schema_version = 1),
	plan_revision INTEGER NOT NULL CHECK (plan_revision > 0),
	store_revision INTEGER NOT NULL CHECK (store_revision > 0),
	payload BLOB NOT NULL,
	canonical_sha256 TEXT NOT NULL CHECK (length(canonical_sha256) = 64)
) WITHOUT ROWID`

func ensureHouseholdPlanSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect household plan migration marker: %v", ErrCorruptStore, err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, declaredType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read household plan migration marker: %v", ErrCorruptStore, err)
		}
		if name != householdPlanSchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: household plan migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate household plan migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close household plan migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN household_plan_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (household_plan_schema_version IN (0, 1))`); err != nil {
		return fmt.Errorf("%w: add household plan migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateHouseholdPlanSchema(ctx context.Context, tx *sql.Tx, version int) error {
	var installedSQL string
	err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, householdPlanTable).Scan(&installedSQL)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: inspect household plan schema: %v", ErrCorruptStore, err)
	}
	switch version {
	case 0:
		if err == nil {
			return fmt.Errorf("%w: household plan table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createHouseholdPlanTable); err != nil {
			return fmt.Errorf("%w: create household plan schema: %v", ErrUnavailable, err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET household_plan_schema_version = ? WHERE singleton = 1 AND household_plan_schema_version = 0`, householdPlanCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record household plan schema migration: %v", ErrUnavailable, err)
		}
		rows, err := result.RowsAffected()
		if err != nil || rows != 1 {
			return fmt.Errorf("%w: household plan migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case householdPlanCurrentSchemaVersion:
		if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(installedSQL) != strings.TrimSpace(createHouseholdPlanTable) {
			return fmt.Errorf("%w: household plan table is missing or changed", ErrCorruptStore)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported household plan schema version", ErrCorruptStore)
	}
}
