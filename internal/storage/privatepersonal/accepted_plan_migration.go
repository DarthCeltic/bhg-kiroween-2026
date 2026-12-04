package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	acceptedPlanCurrentSchemaVersion         = 1
	acceptedPlanSchemaMarkerColumn           = "accepted_plan_schema_version"
	acceptedPlanTable                        = "bhg_private_personal_accepted_plans"
	acceptedPlanProposalCurrentSchemaVersion = 1
	acceptedPlanProposalSchemaMarkerColumn   = "accepted_plan_proposal_schema_version"
	acceptedPlanProposalTable                = "bhg_private_personal_accepted_plan_proposals"
)

const createAcceptedPlanTable = `CREATE TABLE bhg_private_personal_accepted_plans (
	owner_id TEXT NOT NULL,
	plan_id TEXT NOT NULL,
	schema_version INTEGER NOT NULL CHECK (schema_version = 1),
	plan_revision INTEGER NOT NULL CHECK (plan_revision > 0),
	store_revision INTEGER NOT NULL CHECK (store_revision > 0),
	payload BLOB NOT NULL CHECK (length(payload) <= 2097152),
	canonical_sha256 TEXT NOT NULL CHECK (length(canonical_sha256) = 64),
	recorded_at TEXT NOT NULL,
	PRIMARY KEY (owner_id, plan_revision)
) WITHOUT ROWID`

const createAcceptedPlanProposalTable = `CREATE TABLE bhg_private_personal_accepted_plan_proposals (
	owner_id TEXT PRIMARY KEY,
	plan_id TEXT NOT NULL,
	schema_version INTEGER NOT NULL CHECK (schema_version = 1),
	proposal_revision INTEGER NOT NULL CHECK (proposal_revision > 0),
	base_plan_revision INTEGER NOT NULL CHECK (base_plan_revision >= 0),
	store_revision INTEGER NOT NULL CHECK (store_revision > 0),
	payload BLOB NOT NULL CHECK (length(payload) <= 2097152),
	canonical_sha256 TEXT NOT NULL CHECK (length(canonical_sha256) = 64),
	recorded_at TEXT NOT NULL
) WITHOUT ROWID`

func ensureAcceptedPlanSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect accepted plan migration marker: %v", ErrCorruptStore, err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, declaredType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read accepted plan migration marker: %v", ErrCorruptStore, err)
		}
		if name != acceptedPlanSchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: accepted plan migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate accepted plan migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close accepted plan migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN accepted_plan_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (accepted_plan_schema_version IN (0, 1))`); err != nil {
		return fmt.Errorf("%w: add accepted plan migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateAcceptedPlanSchema(ctx context.Context, tx *sql.Tx, version int) error {
	var installedSQL string
	err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, acceptedPlanTable).Scan(&installedSQL)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: inspect accepted plan schema: %v", ErrCorruptStore, err)
	}
	switch version {
	case 0:
		if err == nil {
			return fmt.Errorf("%w: accepted plan table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createAcceptedPlanTable); err != nil {
			return fmt.Errorf("%w: create accepted plan schema: %v", ErrUnavailable, err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET accepted_plan_schema_version = ? WHERE singleton = 1 AND accepted_plan_schema_version = 0`, acceptedPlanCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record accepted plan schema migration: %v", ErrUnavailable, err)
		}
		rows, err := result.RowsAffected()
		if err != nil || rows != 1 {
			return fmt.Errorf("%w: accepted plan migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case acceptedPlanCurrentSchemaVersion:
		if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(installedSQL) != strings.TrimSpace(createAcceptedPlanTable) {
			return fmt.Errorf("%w: accepted plan table is missing or changed", ErrCorruptStore)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported accepted plan schema version", ErrCorruptStore)
	}
}

func ensureAcceptedPlanProposalSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect accepted plan proposal migration marker: %v", ErrCorruptStore, err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, declaredType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read accepted plan proposal migration marker: %v", ErrCorruptStore, err)
		}
		if name != acceptedPlanProposalSchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: accepted plan proposal migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate accepted plan proposal migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close accepted plan proposal migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN accepted_plan_proposal_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (accepted_plan_proposal_schema_version IN (0, 1))`); err != nil {
		return fmt.Errorf("%w: add accepted plan proposal migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateAcceptedPlanProposalSchema(ctx context.Context, tx *sql.Tx, version int) error {
	var installedSQL string
	err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, acceptedPlanProposalTable).Scan(&installedSQL)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: inspect accepted plan proposal schema: %v", ErrCorruptStore, err)
	}
	switch version {
	case 0:
		if err == nil {
			return fmt.Errorf("%w: accepted plan proposal table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createAcceptedPlanProposalTable); err != nil {
			return fmt.Errorf("%w: create accepted plan proposal schema: %v", ErrUnavailable, err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET accepted_plan_proposal_schema_version = ? WHERE singleton = 1 AND accepted_plan_proposal_schema_version = 0`, acceptedPlanProposalCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record accepted plan proposal schema migration: %v", ErrUnavailable, err)
		}
		rows, err := result.RowsAffected()
		if err != nil || rows != 1 {
			return fmt.Errorf("%w: accepted plan proposal migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case acceptedPlanProposalCurrentSchemaVersion:
		if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(installedSQL) != strings.TrimSpace(createAcceptedPlanProposalTable) {
			return fmt.Errorf("%w: accepted plan proposal table is missing or changed", ErrCorruptStore)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported accepted plan proposal schema version", ErrCorruptStore)
	}
}
