package privatepersonal

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

// ContinuityItemDigest contains only an exact item identity, its current
// version and a canonical payload digest. It is suitable for binding an owner
// review without returning the item body.
type ContinuityItemDigest struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

// ContinuityDigestSnapshot is the read-only identity/revision and item-digest
// view used by the synthetic full-forget candidate. The caller must supply a
// query-only or read-only SQLCipher database handle. The function never writes
// to the database and exposes no continuity content.
type ContinuityDigestSnapshot struct {
	StoreID  string                 `json:"store_id"`
	Revision uint64                 `json:"revision"`
	Items    []ContinuityItemDigest `json:"items"`
}

// InspectContinuityDigestSnapshot reads and validates every continuity row in
// one read-only transaction. Missing, malformed or inconsistent rows fail the
// whole read; callers must not treat an incomplete view as an empty scope.
func InspectContinuityDigestSnapshot(ctx context.Context, db *sql.DB) (ContinuityDigestSnapshot, error) {
	if ctx == nil || db == nil {
		return ContinuityDigestSnapshot{}, fmt.Errorf("%w: continuity digest inspection requires a context and database", ErrUnavailable)
	}
	if err := ctx.Err(); err != nil {
		return ContinuityDigestSnapshot{}, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ContinuityDigestSnapshot{}, fmt.Errorf("%w: begin read-only continuity digest inspection: %v", ErrUnavailable, err)
	}
	defer tx.Rollback()
	var schema int
	var snapshot ContinuityDigestSnapshot
	var revision int64
	if err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&schema, &snapshot.StoreID, &revision); err != nil {
		return ContinuityDigestSnapshot{}, fmt.Errorf("%w: read continuity store identity: %v", ErrUnavailable, err)
	}
	if schema != schemaVersion || !validStoreID(snapshot.StoreID) || revision < 0 {
		return ContinuityDigestSnapshot{}, fmt.Errorf("%w: continuity store identity or revision is invalid", ErrCorruptStore)
	}
	snapshot.Revision = uint64(revision)
	rows, err := tx.QueryContext(ctx, `SELECT item_id, kind, payload, updated_revision FROM bhg_private_personal_continuity ORDER BY item_id ASC`)
	if err != nil {
		return ContinuityDigestSnapshot{}, fmt.Errorf("%w: read continuity item digests: %v", ErrUnavailable, err)
	}
	for rows.Next() {
		var rowID, kind string
		var payload []byte
		var itemRevision int64
		if err := rows.Scan(&rowID, &kind, &payload, &itemRevision); err != nil {
			_ = rows.Close()
			return ContinuityDigestSnapshot{}, fmt.Errorf("%w: read continuity item digest row: %v", ErrCorruptStore, err)
		}
		item, err := decodeContinuityItem(payload)
		if err != nil {
			_ = rows.Close()
			return ContinuityDigestSnapshot{}, err
		}
		if item.ID != rowID || item.Kind != kind || itemRevision < 1 || uint64(itemRevision) > snapshot.Revision || len(item.Versions) == 0 {
			_ = rows.Close()
			return ContinuityDigestSnapshot{}, fmt.Errorf("%w: continuity row metadata does not match its payload", ErrCorruptStore)
		}
		if err := validatePersistedItem(item); err != nil {
			_ = rows.Close()
			return ContinuityDigestSnapshot{}, err
		}
		itemDigest, err := ContinuityItemSHA256(item)
		if err != nil {
			_ = rows.Close()
			return ContinuityDigestSnapshot{}, err
		}
		snapshot.Items = append(snapshot.Items, ContinuityItemDigest{
			ID: item.ID, Kind: item.Kind, Version: item.Versions[len(item.Versions)-1].Number, SHA256: itemDigest,
		})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return ContinuityDigestSnapshot{}, fmt.Errorf("%w: enumerate continuity item digest rows: %v", ErrUnavailable, err)
	}
	if err := rows.Close(); err != nil {
		return ContinuityDigestSnapshot{}, fmt.Errorf("%w: close continuity item digest rows: %v", ErrUnavailable, err)
	}
	sort.Slice(snapshot.Items, func(i, j int) bool { return snapshot.Items[i].ID < snapshot.Items[j].ID })
	if err := tx.Commit(); err != nil {
		return ContinuityDigestSnapshot{}, fmt.Errorf("%w: finish read-only continuity digest inspection: %v", ErrUnavailable, err)
	}
	return snapshot, nil
}

// ContinuityItemSHA256 hashes the canonical JSON representation of one
// validated continuity item. Callers must not persist the item body alongside
// the digest.
func ContinuityItemSHA256(item agentcontext.ContinuityItem) (string, error) {
	if err := validatePersistedItem(item); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(item)
	if err != nil {
		return "", fmt.Errorf("%w: encode continuity item digest: %v", ErrCorruptStore, err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}
