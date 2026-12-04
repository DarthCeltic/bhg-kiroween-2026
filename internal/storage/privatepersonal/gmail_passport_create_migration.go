package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	gmailPassportCreateCurrentSchemaVersion = 1
	gmailPassportCreateTableName            = "bhg_private_personal_gmail_passport_creates"
	gmailPassportCreateSchemaMarkerColumn   = "gmail_passport_create_schema_version"
)

const createGmailPassportCreateTable = `CREATE TABLE bhg_private_personal_gmail_passport_creates (
	operation_key TEXT NOT NULL PRIMARY KEY CHECK (length(CAST(operation_key AS BLOB)) = 64),
	request_sha256 TEXT NOT NULL CHECK (length(CAST(request_sha256 AS BLOB)) = 64),
	item_id TEXT NOT NULL,
	created_revision INTEGER NOT NULL CHECK (created_revision > 0),
	item_sha256 TEXT NOT NULL CHECK (length(CAST(item_sha256 AS BLOB)) = 64)
) WITHOUT ROWID`

func ensureGmailPassportCreateSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect Gmail Passport create migration marker: %v", ErrCorruptStore, err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, declaredType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read Gmail Passport create migration marker: %v", ErrCorruptStore, err)
		}
		if name == gmailPassportCreateSchemaMarkerColumn {
			found = true
			if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
				_ = rows.Close()
				return fmt.Errorf("%w: Gmail Passport create migration marker has an unsupported definition", ErrCorruptStore)
			}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate Gmail Passport create migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close Gmail Passport create migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN gmail_passport_create_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (gmail_passport_create_schema_version IN (0, 1))`); err != nil {
		return fmt.Errorf("%w: add Gmail Passport create migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migrateGmailPassportCreateSchema(ctx context.Context, tx *sql.Tx, version int) error {
	var installedSQL string
	err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, gmailPassportCreateTableName).Scan(&installedSQL)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: inspect Gmail Passport create schema: %v", ErrCorruptStore, err)
	}
	switch version {
	case 0:
		if err == nil {
			return fmt.Errorf("%w: Gmail Passport create table exists without its migration marker", ErrCorruptStore)
		}
		if _, err := tx.ExecContext(ctx, createGmailPassportCreateTable); err != nil {
			return fmt.Errorf("%w: create Gmail Passport idempotency schema: %v", ErrUnavailable, err)
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET gmail_passport_create_schema_version = ? WHERE singleton = 1 AND gmail_passport_create_schema_version = 0`, gmailPassportCreateCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record Gmail Passport create migration: %v", ErrUnavailable, err)
		}
		rows, err := result.RowsAffected()
		if err != nil || rows != 1 {
			return fmt.Errorf("%w: Gmail Passport create migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case gmailPassportCreateCurrentSchemaVersion:
		if errors.Is(err, sql.ErrNoRows) || strings.TrimSpace(installedSQL) != strings.TrimSpace(createGmailPassportCreateTable) {
			return fmt.Errorf("%w: Gmail Passport create journal schema is missing or changed", ErrCorruptStore)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported Gmail Passport create schema version", ErrCorruptStore)
	}
}
