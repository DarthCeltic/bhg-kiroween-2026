package privatepersonal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	plaidSyncCurrentSchemaVersion = 1
	plaidSyncSchemaMarkerColumn   = "plaid_sandbox_sync_schema_version"
	plaidItemsTable               = "bhg_private_personal_plaid_items"
	plaidSyncStateTable           = "bhg_private_personal_plaid_sync_state"
	plaidTransactionsTable        = "bhg_private_personal_plaid_transactions"
)

const createPlaidItemsTable = `CREATE TABLE bhg_private_personal_plaid_items (
	owner_id TEXT NOT NULL,
	item_id TEXT NOT NULL,
	environment TEXT NOT NULL CHECK (environment = 'sandbox'),
	token_generation INTEGER NOT NULL CHECK (token_generation > 0),
	access_token BLOB,
	revoked INTEGER NOT NULL CHECK (revoked IN (0, 1)),
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_id, item_id),
	CHECK ((revoked = 0 AND access_token IS NOT NULL AND length(access_token) BETWEEN 1 AND 512) OR (revoked = 1 AND access_token IS NULL))
) WITHOUT ROWID`

const createPlaidSyncStateTable = `CREATE TABLE bhg_private_personal_plaid_sync_state (
	owner_id TEXT NOT NULL,
	item_id TEXT NOT NULL,
	store_id TEXT NOT NULL,
	revision INTEGER NOT NULL CHECK (revision >= 0),
	cursor TEXT NOT NULL CHECK (length(cursor) <= 4096),
	token_generation INTEGER NOT NULL CHECK (token_generation > 0),
	page_count INTEGER NOT NULL CHECK (page_count BETWEEN 0 AND 20),
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_id, item_id),
	FOREIGN KEY (owner_id, item_id) REFERENCES bhg_private_personal_plaid_items(owner_id, item_id) ON DELETE CASCADE
) WITHOUT ROWID`

const createPlaidTransactionsTable = `CREATE TABLE bhg_private_personal_plaid_transactions (
	owner_id TEXT NOT NULL,
	item_id TEXT NOT NULL,
	transaction_id TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('active', 'removed')),
	payload BLOB,
	updated_revision INTEGER NOT NULL CHECK (updated_revision > 0),
	PRIMARY KEY (owner_id, item_id, transaction_id),
	FOREIGN KEY (owner_id, item_id) REFERENCES bhg_private_personal_plaid_items(owner_id, item_id) ON DELETE CASCADE,
	CHECK ((state = 'active' AND payload IS NOT NULL AND length(payload) BETWEEN 1 AND 8192) OR (state = 'removed' AND payload IS NULL))
) WITHOUT ROWID`

func ensurePlaidSyncSchemaMarkerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_meta)`)
	if err != nil {
		return fmt.Errorf("%w: inspect Plaid sync migration marker: %v", ErrCorruptStore, err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, declaredType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &declaredType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: read Plaid sync migration marker: %v", ErrCorruptStore, err)
		}
		if name != plaidSyncSchemaMarkerColumn {
			continue
		}
		found = true
		if !strings.EqualFold(declaredType, "INTEGER") || notNull != 1 || !defaultValue.Valid || defaultValue.String != "0" || primaryKey != 0 {
			_ = rows.Close()
			return fmt.Errorf("%w: Plaid sync migration marker has an unsupported definition", ErrCorruptStore)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: enumerate Plaid sync migration marker: %v", ErrCorruptStore, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close Plaid sync migration marker: %v", ErrUnavailable, err)
	}
	if found {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE bhg_private_personal_meta ADD COLUMN plaid_sandbox_sync_schema_version INTEGER NOT NULL DEFAULT 0 CHECK (plaid_sandbox_sync_schema_version IN (0, 1))`); err != nil {
		return fmt.Errorf("%w: add Plaid sync migration marker: %v", ErrUnavailable, err)
	}
	return nil
}

func migratePlaidSyncSchema(ctx context.Context, tx *sql.Tx, version int) error {
	tables := []struct {
		name string
		sql  string
	}{
		{name: plaidItemsTable, sql: createPlaidItemsTable},
		{name: plaidSyncStateTable, sql: createPlaidSyncStateTable},
		{name: plaidTransactionsTable, sql: createPlaidTransactionsTable},
	}
	installed := make([]string, len(tables))
	for index, table := range tables {
		err := tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, table.name).Scan(&installed[index])
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: inspect Plaid sync table %s: %v", ErrCorruptStore, table.name, err)
		}
	}
	switch version {
	case 0:
		for index, table := range tables {
			if strings.TrimSpace(installed[index]) != "" {
				return fmt.Errorf("%w: Plaid sync table %s exists without its migration marker", ErrCorruptStore, table.name)
			}
			if _, err := tx.ExecContext(ctx, table.sql); err != nil {
				return fmt.Errorf("%w: create Plaid sync table %s: %v", ErrUnavailable, table.name, err)
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_meta SET plaid_sandbox_sync_schema_version = ? WHERE singleton = 1 AND plaid_sandbox_sync_schema_version = 0`, plaidSyncCurrentSchemaVersion)
		if err != nil {
			return fmt.Errorf("%w: record Plaid sync schema migration: %v", ErrUnavailable, err)
		}
		rows, err := result.RowsAffected()
		if err != nil || rows != 1 {
			return fmt.Errorf("%w: Plaid sync migration marker did not advance", ErrCorruptStore)
		}
		return nil
	case plaidSyncCurrentSchemaVersion:
		for index, table := range tables {
			if strings.TrimSpace(installed[index]) != strings.TrimSpace(table.sql) {
				return fmt.Errorf("%w: Plaid sync table %s is missing or changed", ErrCorruptStore, table.name)
			}
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported Plaid sync schema version", ErrCorruptStore)
	}
}
