package privatepersonal

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/DarthCeltic/brain-housing-group/internal/dream"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	dreamProposalTableName     = "bhg_private_personal_dream_proposals"
	dreamProposalMaxBytes      = 4 << 20
	dreamProposalSchemaVersion = 1
)

var (
	ErrDreamRepositoryCorrupt     = errors.New("Dream proposal repository is corrupt or unsupported")
	ErrDreamRepositoryUnavailable = errors.New("Dream proposal repository is unavailable")
	ErrDreamRepositoryConflict    = errors.New("Dream proposal repository revision changed")
	dreamProposalStoreMu          sync.Mutex
)

const createDreamProposalTable = `CREATE TABLE bhg_private_personal_dream_proposals (
	singleton INTEGER NOT NULL PRIMARY KEY CHECK (typeof(singleton) = 'integer' AND singleton = 1),
	schema_version INTEGER NOT NULL CHECK (typeof(schema_version) = 'integer' AND schema_version = 1),
	store_id TEXT NOT NULL CHECK (typeof(store_id) = 'text' AND length(CAST(store_id AS BLOB)) BETWEEN 1 AND 128),
	revision INTEGER NOT NULL CHECK (typeof(revision) = 'integer' AND revision >= 0),
	payload BLOB NOT NULL CHECK (typeof(payload) = 'blob' AND length(payload) BETWEEN 1 AND 4194304),
	payload_sha256 TEXT NOT NULL CHECK (typeof(payload_sha256) = 'text' AND length(CAST(payload_sha256 AS BLOB)) = 64 AND payload_sha256 = lower(payload_sha256))
)`

// DreamProposalRepository stores only synthetic proposal, edit, and decision
// history in the privatepersonal candidate. Model grants, credentials, and
// trusted facts are outside this payload. This is not a storage qualification.
type DreamProposalRepository struct {
	store *store
}

var _ dream.Repository = (*DreamProposalRepository)(nil)

// NewDreamProposalRepository binds the proposal repository to an already-open
// synthetic-only store. It does not open a database or enable real data import.
func NewDreamProposalRepository(ctx context.Context, candidate Store) (*DreamProposalRepository, error) {
	if ctx == nil || candidate == nil {
		return nil, ErrDreamRepositoryUnavailable
	}
	underlying, ok := candidate.(*store)
	if !ok || underlying == nil || underlying.db == nil || underlying.conn == nil || underlying.closed.Load() {
		return nil, ErrDreamRepositoryUnavailable
	}
	status, err := candidate.Status(ctx)
	if err != nil {
		return nil, errors.Join(ErrDreamRepositoryUnavailable, err)
	}
	if status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		return nil, ErrDreamRepositoryUnavailable
	}
	return &DreamProposalRepository{store: underlying}, nil
}

func (*DreamProposalRepository) PersistenceMode() string {
	return dream.PersistencePrivatePersonal
}

// Snapshot initializes an empty extension row on first use and otherwise
// verifies its store binding, revision, digest, strict JSON, and Dream history.
func (repository *DreamProposalRepository) Snapshot(ctx context.Context) (dream.CycleSnapshot, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return dream.CycleSnapshot{}, err
	}
	dreamProposalStoreMu.Lock()
	defer dreamProposalStoreMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return dream.CycleSnapshot{}, err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "begin snapshot read", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryStoreError(err)
	}
	exists, err := dreamProposalTableExists(ctx, tx)
	if err != nil {
		return dream.CycleSnapshot{}, err
	}
	if !exists {
		if _, err := tx.ExecContext(ctx, createDreamProposalTable); err != nil {
			return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "create proposal extension", err)
		}
		if err := validateDreamProposalTableSchema(ctx, tx); err != nil {
			return dream.CycleSnapshot{}, err
		}
		initial := emptyDreamCycleSnapshot(storeID)
		payload, digest, err := encodeDreamCycleSnapshot(initial)
		if err != nil {
			return dream.CycleSnapshot{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_dream_proposals(singleton, schema_version, store_id, revision, payload, payload_sha256) VALUES (1, ?, ?, 0, ?, ?)`, dreamProposalSchemaVersion, storeID, payload, digest); err != nil {
			return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "initialize proposal snapshot", err)
		}
	} else if err := validateDreamProposalTableSchema(ctx, tx); err != nil {
		return dream.CycleSnapshot{}, err
	}
	snapshot, _, err := readDreamCycleSnapshot(ctx, tx, storeID)
	if err != nil {
		return dream.CycleSnapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "commit snapshot read", err)
	}
	committed = true
	return snapshot, nil
}

// Commit atomically advances one exact store/revision-bound proposal snapshot.
func (repository *DreamProposalRepository) Commit(ctx context.Context, expectedStoreID string, expectedRevision uint64, next dream.CycleSnapshot) (dream.CycleSnapshot, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return dream.CycleSnapshot{}, err
	}
	if expectedRevision >= uint64(1<<63-1) || !validStoreID(expectedStoreID) ||
		next.StoreID != expectedStoreID || next.Revision != expectedRevision ||
		next.Persistence != dream.PersistencePrivatePersonal || dream.ValidateCycleSnapshot(next) != nil {
		return dream.CycleSnapshot{}, ErrDreamRepositoryCorrupt
	}
	dreamProposalStoreMu.Lock()
	defer dreamProposalStoreMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return dream.CycleSnapshot{}, err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "begin snapshot commit", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryStoreError(err)
	}
	if storeID != expectedStoreID {
		return dream.CycleSnapshot{}, ErrStoreMismatch
	}
	exists, err := dreamProposalTableExists(ctx, tx)
	if err != nil {
		return dream.CycleSnapshot{}, err
	}
	if !exists {
		return dream.CycleSnapshot{}, ErrDreamRepositoryConflict
	}
	if err := validateDreamProposalTableSchema(ctx, tx); err != nil {
		return dream.CycleSnapshot{}, err
	}
	_, currentDigest, err := readDreamCycleSnapshot(ctx, tx, storeID)
	if err != nil {
		return dream.CycleSnapshot{}, err
	}
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `SELECT revision FROM bhg_private_personal_dream_proposals WHERE singleton = 1`).Scan(&currentRevision); err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "read proposal revision", err)
	}
	if currentRevision < 0 || uint64(currentRevision) != expectedRevision {
		return dream.CycleSnapshot{}, ErrDreamRepositoryConflict
	}
	next.Revision = expectedRevision + 1
	if dream.ValidateCycleSnapshot(next) != nil {
		return dream.CycleSnapshot{}, ErrDreamRepositoryCorrupt
	}
	payload, digest, err := encodeDreamCycleSnapshot(next)
	if err != nil {
		return dream.CycleSnapshot{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_dream_proposals
		SET schema_version = ?, store_id = ?, revision = ?, payload = ?, payload_sha256 = ?
		WHERE singleton = 1 AND schema_version = ? AND store_id = ? AND revision = ? AND payload_sha256 = ?`,
		dreamProposalSchemaVersion, storeID, next.Revision, payload, digest,
		dreamProposalSchemaVersion, storeID, expectedRevision, currentDigest)
	if err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "update proposal snapshot", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "read proposal compare-and-swap result", err)
	}
	if updated == 0 {
		return dream.CycleSnapshot{}, ErrDreamRepositoryConflict
	}
	if updated != 1 {
		return dream.CycleSnapshot{}, ErrDreamRepositoryCorrupt
	}
	if err := tx.Commit(); err != nil {
		return dream.CycleSnapshot{}, dreamRepositoryDatabaseError(ctx, "commit proposal snapshot", err)
	}
	committed = true
	return next, nil
}

func (repository *DreamProposalRepository) ensureOpen(ctx context.Context) error {
	if repository == nil || repository.store == nil {
		return ErrDreamRepositoryUnavailable
	}
	if err := repository.store.ensureOpen(ctx); err != nil {
		return errors.Join(ErrDreamRepositoryUnavailable, err)
	}
	return nil
}

func emptyDreamCycleSnapshot(storeID string) dream.CycleSnapshot {
	return dream.CycleSnapshot{
		SchemaVersion: dream.CycleSnapshotSchemaVersion, StoreID: storeID, Revision: 0,
		Persistence: dream.PersistencePrivatePersonal, Proposals: []dream.Proposal{}, ModelProposals: []dream.ModelProposal{},
	}
}

func encodeDreamCycleSnapshot(snapshot dream.CycleSnapshot) ([]byte, string, error) {
	if dream.ValidateCycleSnapshot(snapshot) != nil {
		return nil, "", ErrDreamRepositoryCorrupt
	}
	payload, err := json.Marshal(snapshot)
	if err != nil || len(payload) == 0 || len(payload) > dreamProposalMaxBytes {
		return nil, "", ErrDreamRepositoryCorrupt
	}
	digest := sha256.Sum256(payload)
	return payload, hex.EncodeToString(digest[:]), nil
}

func readDreamCycleSnapshot(ctx context.Context, tx *sql.Tx, expectedStoreID string) (dream.CycleSnapshot, string, error) {
	var schemaVersion int
	var storeID string
	var revision int64
	var payload []byte
	var storedDigest string
	err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision, payload, payload_sha256 FROM bhg_private_personal_dream_proposals WHERE singleton = 1`).Scan(&schemaVersion, &storeID, &revision, &payload, &storedDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return dream.CycleSnapshot{}, "", ErrDreamRepositoryCorrupt
	}
	if err != nil {
		return dream.CycleSnapshot{}, "", dreamRepositoryDatabaseError(ctx, "read proposal snapshot", err)
	}
	if schemaVersion != dreamProposalSchemaVersion || !validStoreID(expectedStoreID) || storeID != expectedStoreID ||
		revision < 0 || len(payload) == 0 || len(payload) > dreamProposalMaxBytes || len(storedDigest) != sha256.Size*2 {
		return dream.CycleSnapshot{}, "", ErrDreamRepositoryCorrupt
	}
	actual := sha256.Sum256(payload)
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(actual[:])), []byte(storedDigest)) != 1 {
		return dream.CycleSnapshot{}, "", ErrDreamRepositoryCorrupt
	}
	var snapshot dream.CycleSnapshot
	if err := strictjson.Decode(payload, &snapshot); err != nil || dream.ValidateCycleSnapshot(snapshot) != nil ||
		snapshot.Persistence != dream.PersistencePrivatePersonal || snapshot.StoreID != storeID || snapshot.Revision != uint64(revision) {
		return dream.CycleSnapshot{}, "", ErrDreamRepositoryCorrupt
	}
	return snapshot, storedDigest, nil
}

func dreamProposalTableExists(ctx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, dreamProposalTableName).Scan(&count); err != nil {
		return false, dreamRepositoryDatabaseError(ctx, "inspect proposal extension", err)
	}
	if count != 0 && count != 1 {
		return false, ErrDreamRepositoryCorrupt
	}
	return count == 1, nil
}

func validateDreamProposalTableSchema(ctx context.Context, tx *sql.Tx) error {
	type column struct {
		name, kind       string
		notNull, primary int
	}
	want := []column{
		{name: "singleton", kind: "INTEGER", notNull: 1, primary: 1},
		{name: "schema_version", kind: "INTEGER", notNull: 1},
		{name: "store_id", kind: "TEXT", notNull: 1},
		{name: "revision", kind: "INTEGER", notNull: 1},
		{name: "payload", kind: "BLOB", notNull: 1},
		{name: "payload_sha256", kind: "TEXT", notNull: 1},
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_dream_proposals)`)
	if err != nil {
		return dreamRepositoryDatabaseError(ctx, "inspect proposal extension schema", err)
	}
	index := 0
	for rows.Next() {
		var cid, notNull, primary int
		var name, kind string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primary); err != nil {
			_ = rows.Close()
			return ErrDreamRepositoryCorrupt
		}
		if index >= len(want) || name != want[index].name || !strings.EqualFold(kind, want[index].kind) || notNull != want[index].notNull || primary != want[index].primary {
			_ = rows.Close()
			return ErrDreamRepositoryCorrupt
		}
		index++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return dreamRepositoryDatabaseError(ctx, "enumerate proposal extension schema", err)
	}
	if err := rows.Close(); err != nil {
		return dreamRepositoryDatabaseError(ctx, "close proposal extension schema", err)
	}
	if index != len(want) {
		return ErrDreamRepositoryCorrupt
	}
	return nil
}

func dreamRepositoryStoreError(err error) error {
	if errors.Is(err, ErrCorruptStore) || errors.Is(err, ErrStoreMismatch) {
		return errors.Join(ErrDreamRepositoryCorrupt, err)
	}
	return errors.Join(ErrDreamRepositoryUnavailable, err)
}

func dreamRepositoryDatabaseError(ctx context.Context, stage string, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch coded.Code() & 0xff {
		case 1, 11, 26: // SQLITE_ERROR, SQLITE_CORRUPT, SQLITE_NOTADB.
			return fmt.Errorf("%w: %s", ErrDreamRepositoryCorrupt, stage)
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED.
			return ErrDreamRepositoryConflict
		}
	}
	return fmt.Errorf("%w: %s", ErrDreamRepositoryUnavailable, stage)
}
