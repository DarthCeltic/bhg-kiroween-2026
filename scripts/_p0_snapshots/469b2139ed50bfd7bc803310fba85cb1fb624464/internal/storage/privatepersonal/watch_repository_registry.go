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

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"github.com/DarthCeltic/brain-housing-group/internal/watch"
)

const watchRegistryMaxCheckpointBytes = 8 << 20

var (
	ErrWatchRegistryCorrupt = errors.New("protected Watch registry is corrupt")
	ErrWatchRegistryLimit   = errors.New("protected Watch registry checkpoint exceeds its storage bound")
)

// WatchRegistryRepository stores only the synthetic Watch registry checkpoint
// in the privatepersonal SQLCipher store. Watch domain records intentionally
// omit source bytes, filenames, contacts, and excerpts. This adapter remains
// synthetic-only and does not qualify F13 storage or real personal-data use.
type WatchRegistryRepository struct {
	store *store
}

// WatchRegistryRepositoryProvider exposes the adapter backed by the exact
// privatepersonal store beneath a lifecycle wrapper. A platform wrapper may
// implement this to preserve the store's existing key, connection, and lock.
type WatchRegistryRepositoryProvider interface {
	WatchRegistryRepository() (*WatchRegistryRepository, error)
}

var _ watch.RegistryRepository = (*WatchRegistryRepository)(nil)

// NewWatchRegistryRepository binds the Watch repository to an already-open
// synthetic-only privatepersonal store. It never opens another database or
// creates process-local fallback state.
func NewWatchRegistryRepository(candidate Store) (*WatchRegistryRepository, error) {
	if candidate == nil {
		return nil, watch.ErrRegistryUnavailable
	}
	if provider, ok := candidate.(WatchRegistryRepositoryProvider); ok {
		repository, err := provider.WatchRegistryRepository()
		if err != nil {
			return nil, errors.Join(watch.ErrRegistryUnavailable, err)
		}
		if repository == nil || repository.store == nil || repository.store.closed.Load() {
			return nil, watch.ErrRegistryUnavailable
		}
		return repository, nil
	}
	underlying, ok := candidate.(*store)
	if !ok || underlying == nil || underlying.db == nil || underlying.conn == nil || underlying.closed.Load() {
		return nil, watch.ErrRegistryUnavailable
	}
	return &WatchRegistryRepository{store: underlying}, nil
}

// Load verifies the private-store identity, checkpoint digest, strict JSON
// shape, and Watch domain invariants before returning any retained state.
func (repository *WatchRegistryRepository) Load(ctx context.Context) (watch.RegistryCheckpoint, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return watch.RegistryCheckpoint{}, err
	}
	repository.store.watchRegistryMu.Lock()
	defer repository.store.watchRegistryMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return watch.RegistryCheckpoint{}, err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return watch.RegistryCheckpoint{}, watchRegistryDatabaseError(ctx, "begin Watch registry read", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return watch.RegistryCheckpoint{}, err
	}
	checkpoint, _, err := readWatchRegistryCheckpoint(ctx, tx, storeID)
	if err != nil {
		return watch.RegistryCheckpoint{}, err
	}
	if err := tx.Commit(); err != nil {
		return watch.RegistryCheckpoint{}, watchRegistryDatabaseError(ctx, "commit Watch registry read", err)
	}
	committed = true
	return checkpoint, nil
}

// CompareAndSwap commits exactly one valid next checkpoint. Both the row
// revision and its previous payload digest are in the UPDATE predicate; a
// stale/concurrent writer cannot overwrite the latest registry state.
func (repository *WatchRegistryRepository) CompareAndSwap(ctx context.Context, expected uint64, checkpoint watch.RegistryCheckpoint) error {
	if err := repository.ensureOpen(ctx); err != nil {
		return err
	}
	if expected >= uint64(1<<63-1) || checkpoint.Revision != expected+1 {
		return watch.ErrRevisionConflict
	}
	payload, digest, err := encodeWatchRegistryCheckpoint(checkpoint)
	if err != nil {
		return err
	}
	repository.store.watchRegistryMu.Lock()
	defer repository.store.watchRegistryMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return watchRegistryDatabaseError(ctx, "begin Watch registry compare-and-swap", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return err
	}
	current, currentDigest, err := readWatchRegistryCheckpoint(ctx, tx, storeID)
	if err != nil {
		return err
	}
	if current.Revision != expected {
		return watch.ErrRevisionConflict
	}
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_watch_registry
		SET schema_version = ?, store_id = ?, revision = ?, payload = ?, payload_sha256 = ?
		WHERE singleton = 1 AND schema_version = ? AND store_id = ? AND revision = ? AND payload_sha256 = ?`,
		watchRegistryCurrentSchemaVersion, storeID, checkpoint.Revision, payload, digest,
		watchRegistryCurrentSchemaVersion, storeID, expected, currentDigest)
	if err != nil {
		return watchRegistryDatabaseError(ctx, "update Watch registry checkpoint", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return watchRegistryDatabaseError(ctx, "read Watch registry compare-and-swap result", err)
	}
	if updated == 0 {
		return watch.ErrRevisionConflict
	}
	if updated != 1 {
		return watchRegistryCorrupt("compare-and-swap updated more than one singleton row", nil)
	}
	if err := tx.Commit(); err != nil {
		return watchRegistryDatabaseError(ctx, "commit Watch registry compare-and-swap", err)
	}
	committed = true
	return nil
}

func (repository *WatchRegistryRepository) ensureOpen(ctx context.Context) error {
	if repository == nil || repository.store == nil {
		return watch.ErrRegistryUnavailable
	}
	return repository.store.ensureOpen(ctx)
}

func readWatchRegistryCheckpoint(ctx context.Context, tx *sql.Tx, expectedStoreID string) (watch.RegistryCheckpoint, string, error) {
	var schemaVersion int
	var storeID string
	var revision int64
	var payload []byte
	var storedDigest string
	err := tx.QueryRowContext(ctx, `SELECT schema_version, store_id, revision, payload, payload_sha256
		FROM bhg_private_personal_watch_registry WHERE singleton = 1`).Scan(&schemaVersion, &storeID, &revision, &payload, &storedDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return watch.RegistryCheckpoint{}, "", watchRegistryCorrupt("the initialized singleton checkpoint is missing", nil)
	}
	if err != nil {
		return watch.RegistryCheckpoint{}, "", watchRegistryDatabaseError(ctx, "read Watch registry checkpoint", err)
	}
	if schemaVersion != watchRegistryCurrentSchemaVersion || !validStoreID(expectedStoreID) || storeID != expectedStoreID || revision < 0 ||
		len(payload) == 0 || len(payload) > watchRegistryMaxCheckpointBytes || len(storedDigest) != sha256.Size*2 {
		return watch.RegistryCheckpoint{}, "", watchRegistryCorrupt("stored checkpoint metadata or size is invalid", nil)
	}
	actualDigest := sha256.Sum256(payload)
	actualDigestText := hex.EncodeToString(actualDigest[:])
	if subtle.ConstantTimeCompare([]byte(actualDigestText), []byte(storedDigest)) != 1 {
		return watch.RegistryCheckpoint{}, "", watchRegistryCorrupt("stored checkpoint digest does not match its payload", nil)
	}
	var checkpoint watch.RegistryCheckpoint
	if err := strictjson.Decode(payload, &checkpoint); err != nil {
		return watch.RegistryCheckpoint{}, "", watchRegistryCorrupt("stored checkpoint is not strict, supported JSON", err)
	}
	if checkpoint.SchemaVersion != schemaVersion || checkpoint.Revision != uint64(revision) {
		return watch.RegistryCheckpoint{}, "", watchRegistryCorrupt("checkpoint payload identity differs from its row metadata", nil)
	}
	if _, err := estimateWatchRegistryCheckpoint(checkpoint); err != nil {
		return watch.RegistryCheckpoint{}, "", err
	}
	if err := validateWatchRegistryCheckpoint(ctx, checkpoint); err != nil {
		return watch.RegistryCheckpoint{}, "", err
	}
	return checkpoint, storedDigest, nil
}

func encodeWatchRegistryCheckpoint(checkpoint watch.RegistryCheckpoint) ([]byte, string, error) {
	if _, err := estimateWatchRegistryCheckpoint(checkpoint); err != nil {
		return nil, "", err
	}
	if err := validateWatchRegistryCheckpoint(context.Background(), checkpoint); err != nil {
		return nil, "", err
	}
	payload, err := json.Marshal(checkpoint)
	if err != nil {
		return nil, "", watchRegistryCorrupt("checkpoint could not be encoded", err)
	}
	if len(payload) == 0 || len(payload) > watchRegistryMaxCheckpointBytes {
		return nil, "", ErrWatchRegistryLimit
	}
	digest := sha256.Sum256(payload)
	return payload, hex.EncodeToString(digest[:]), nil
}

func validateWatchRegistryCheckpoint(ctx context.Context, checkpoint watch.RegistryCheckpoint) error {
	if ctx == nil || ctx.Err() != nil {
		if ctx == nil {
			return watchRegistryCorrupt("checkpoint validation context is required", nil)
		}
		return ctx.Err()
	}
	_, err := watch.OpenRepositoryRegistry(ctx, &singleWatchCheckpointRepository{checkpoint: checkpoint})
	if err != nil {
		return watchRegistryCorrupt("checkpoint failed Watch domain validation", err)
	}
	return nil
}

type singleWatchCheckpointRepository struct {
	checkpoint watch.RegistryCheckpoint
}

func (repository *singleWatchCheckpointRepository) Load(context.Context) (watch.RegistryCheckpoint, error) {
	return repository.checkpoint, nil
}

func (*singleWatchCheckpointRepository) CompareAndSwap(context.Context, uint64, watch.RegistryCheckpoint) error {
	return watch.ErrRevisionConflict
}

func estimateWatchRegistryCheckpoint(checkpoint watch.RegistryCheckpoint) (uint64, error) {
	size := uint64(512)
	add := func(amount uint64) bool {
		if amount > watchRegistryMaxCheckpointBytes-size {
			size = watchRegistryMaxCheckpointBytes + 1
			return false
		}
		size += amount
		return true
	}
	addString := func(value string) bool {
		length := uint64(len(value))
		if length > (watchRegistryMaxCheckpointBytes-size)/6 {
			size = watchRegistryMaxCheckpointBytes + 1
			return false
		}
		return add(length*6 + 2)
	}
	for _, entry := range checkpoint.Watches {
		if !add(512) || !addString(entry.ID) || !addString(entry.Label) || !addString(entry.State) ||
			!addString(entry.LastClassification) || !addString(entry.Retention) || !add(256) {
			return 0, ErrWatchRegistryLimit
		}
		for _, version := range entry.Versions {
			if !add(320) || !addString(version.VersionID) || !addString(version.SourceID) || !addString(version.SHA256) {
				return 0, ErrWatchRegistryLimit
			}
		}
		for _, change := range entry.Changes {
			if !add(512) || !addString(change.Classification) || !addString(change.RecordedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")) {
				return 0, ErrWatchRegistryLimit
			}
			for _, version := range []watch.RepositorySourceVersion{change.Baseline, change.Comparison} {
				if !add(320) || !addString(version.VersionID) || !addString(version.SourceID) || !addString(version.SHA256) {
					return 0, ErrWatchRegistryLimit
				}
			}
			if impact := change.ImpactReferences; impact != nil {
				if !add(512) || !addString(impact.BaselineSourceID) || !addString(impact.BaselineSHA256) ||
					!addString(impact.ComparisonSourceID) || !addString(impact.ComparisonSHA256) {
					return 0, ErrWatchRegistryLimit
				}
				for _, sourceID := range impact.LineagePath {
					if !add(16) || !addString(sourceID) {
						return 0, ErrWatchRegistryLimit
					}
				}
				for _, assertion := range impact.Assertions {
					if !add(320) || !addString(assertion.AssertionID) || !addString(assertion.SourceID) ||
						!addString(assertion.SourceSHA256) || !addString(assertion.QuoteStatus) {
						return 0, ErrWatchRegistryLimit
					}
					for _, sourceID := range assertion.Path {
						if !add(16) || !addString(sourceID) {
							return 0, ErrWatchRegistryLimit
						}
					}
				}
				for _, operation := range impact.Operations {
					if !add(320) || !addString(operation.OperationID) || !addString(operation.AuthorizationStatus) || !addString(operation.ExecutionStatus) {
						return 0, ErrWatchRegistryLimit
					}
					for _, evidence := range operation.Evidence {
						if !add(320) || !addString(evidence.AssertionID) || !addString(evidence.SourceID) || !addString(evidence.SourceSHA256) {
							return 0, ErrWatchRegistryLimit
						}
					}
				}
			}
		}
	}
	if size > watchRegistryMaxCheckpointBytes {
		return 0, ErrWatchRegistryLimit
	}
	return size, nil
}

func watchRegistryCorrupt(reason string, cause error) error {
	base := errors.Join(ErrCorruptStore, ErrWatchRegistryCorrupt, watch.ErrMalformedCheckpoint)
	if cause != nil {
		return fmt.Errorf("%w: %s: %v", base, reason, cause)
	}
	return fmt.Errorf("%w: %s", base, reason)
}

func watchRegistryDatabaseError(ctx context.Context, stage string, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch coded.Code() & 0xff {
		case 1, 11, 26: // SQLITE_ERROR, SQLITE_CORRUPT, SQLITE_NOTADB.
			return watchRegistryCorrupt(stage, err)
		case 5: // SQLITE_BUSY: the caller may refresh its revision and retry.
			return watch.ErrRevisionConflict
		}
	}
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, stage, err)
}
