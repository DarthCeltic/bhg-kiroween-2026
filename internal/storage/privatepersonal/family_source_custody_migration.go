package privatepersonal

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const syntheticFamilySourceSchemaVersion = 1

const createSyntheticFamilySourceAnchor = `CREATE TABLE bhg_private_personal_family_source_anchor (
	singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
	schema_version INTEGER NOT NULL,
	store_id TEXT NOT NULL
)`

const createSyntheticFamilySourceTable = `CREATE TABLE bhg_private_personal_family_sources (
	compartment_id TEXT NOT NULL,
	source_id TEXT NOT NULL,
	source_ref TEXT NOT NULL,
	store_id TEXT NOT NULL,
	source_sha256 TEXT NOT NULL,
	source_bytes BLOB NOT NULL CHECK (typeof(source_bytes) = 'blob' AND length(source_bytes) BETWEEN 1 AND 65536),
	PRIMARY KEY (compartment_id, source_id, source_ref)
)`

// The source table is a lazy, versioned extension of the service-owned store.
// Existing family snapshots remain readable. A missing source table is not
// silently synthesized on reads, and a half-present extension is corruption.
func ensureSyntheticFamilySourceSchema(ctx context.Context, tx *sql.Tx, storeID string, create bool) error {
	anchorExists, anchorType, err := familySharingObject(ctx, tx, "bhg_private_personal_family_source_anchor")
	if err != nil {
		return err
	}
	sourceExists, sourceType, err := familySharingObject(ctx, tx, "bhg_private_personal_family_sources")
	if err != nil {
		return err
	}
	if !anchorExists && !sourceExists {
		if !create {
			return ErrUnavailable
		}
		if _, err := tx.ExecContext(ctx, createSyntheticFamilySourceAnchor); err != nil {
			return fmt.Errorf("%w: create synthetic family source anchor: %v", ErrUnavailable, err)
		}
		if _, err := tx.ExecContext(ctx, createSyntheticFamilySourceTable); err != nil {
			return fmt.Errorf("%w: create synthetic family source table: %v", ErrUnavailable, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_family_source_anchor(singleton, schema_version, store_id) VALUES (1, ?, ?)`, syntheticFamilySourceSchemaVersion, storeID); err != nil {
			return fmt.Errorf("%w: initialize synthetic family source anchor: %v", ErrUnavailable, err)
		}
	} else if !anchorExists || !sourceExists || anchorType != "table" || sourceType != "table" {
		return fmt.Errorf("%w: synthetic family source schema is incomplete", ErrCorruptStore)
	}
	if err := validateSyntheticFamilySourceColumns(ctx, tx, "bhg_private_personal_family_source_anchor", []familySourceColumn{
		{"singleton", "INTEGER", 0, 1}, {"schema_version", "INTEGER", 1, 0}, {"store_id", "TEXT", 1, 0},
	}); err != nil {
		return err
	}
	if err := validateSyntheticFamilySourceColumns(ctx, tx, "bhg_private_personal_family_sources", []familySourceColumn{
		{"compartment_id", "TEXT", 1, 1}, {"source_id", "TEXT", 1, 2}, {"source_ref", "TEXT", 1, 3},
		{"store_id", "TEXT", 1, 0}, {"source_sha256", "TEXT", 1, 0}, {"source_bytes", "BLOB", 1, 0},
	}); err != nil {
		return err
	}
	var count, version int
	var anchoredStoreID string
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_family_source_anchor`).Scan(&count); err != nil {
		return fmt.Errorf("%w: count synthetic family source anchors: %v", ErrCorruptStore, err)
	}
	if count != 1 {
		return fmt.Errorf("%w: synthetic family source anchor is ambiguous", ErrCorruptStore)
	}
	if err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id FROM bhg_private_personal_family_source_anchor WHERE singleton = 1`).Scan(&version, &anchoredStoreID); err != nil {
		return fmt.Errorf("%w: read synthetic family source anchor: %v", ErrCorruptStore, err)
	}
	if version != syntheticFamilySourceSchemaVersion || anchoredStoreID != storeID {
		return fmt.Errorf("%w: synthetic family source anchor does not match this store", ErrCorruptStore)
	}
	return nil
}

type familySourceColumn struct {
	name    string
	kind    string
	notNull int
	primary int
}

func validateSyntheticFamilySourceColumns(ctx context.Context, tx *sql.Tx, table string, want []familySourceColumn) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return fmt.Errorf("%w: inspect synthetic family source columns: %v", ErrCorruptStore, err)
	}
	defer rows.Close()
	index := 0
	for rows.Next() {
		var cid, notNull, primary int
		var name, kind string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primary); err != nil {
			return fmt.Errorf("%w: read synthetic family source column: %v", ErrCorruptStore, err)
		}
		if index >= len(want) || cid != index || name != want[index].name || !strings.EqualFold(kind, want[index].kind) ||
			notNull != want[index].notNull || primary != want[index].primary || defaultValue.Valid {
			return fmt.Errorf("%w: synthetic family source columns are unsupported", ErrCorruptStore)
		}
		index++
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%w: enumerate synthetic family source columns: %v", ErrCorruptStore, err)
	}
	if index != len(want) {
		return fmt.Errorf("%w: synthetic family source columns are incomplete", ErrCorruptStore)
	}
	return nil
}
