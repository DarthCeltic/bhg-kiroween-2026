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
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	protectorTwinHistorySchemaVersion        = 1
	protectorTwinHistoryTableName            = "bhg_private_personal_twin_history"
	ProtectorTwinHistoryMaxRecords           = 1000
	ProtectorTwinHistoryMaxEvents            = 4
	ProtectorTwinHistoryMaxBytes             = 8 << 20
	ProtectorTwinHistoryPersistenceCandidate = "privatepersonal-synthetic-candidate-unqualified"
)

var (
	ErrProtectorTwinHistoryCorrupt     = errors.New("Protector Twin history is corrupt or unsupported")
	ErrProtectorTwinHistoryUnavailable = errors.New("Protector Twin history repository is unavailable")
	ErrProtectorTwinHistoryConflict    = errors.New("Protector Twin history revision changed")
	ErrProtectorTwinHistoryLimit       = errors.New("Protector Twin history reached its bounded storage limit")
	protectorTwinHistoryStoreMu        sync.Mutex
)

const createProtectorTwinHistoryTable = `CREATE TABLE bhg_private_personal_twin_history (
	singleton INTEGER NOT NULL PRIMARY KEY CHECK (typeof(singleton) = 'integer' AND singleton = 1),
	schema_version INTEGER NOT NULL CHECK (typeof(schema_version) = 'integer' AND schema_version = 1),
	store_id TEXT NOT NULL CHECK (typeof(store_id) = 'text' AND length(CAST(store_id AS BLOB)) BETWEEN 1 AND 128),
	revision INTEGER NOT NULL CHECK (typeof(revision) = 'integer' AND revision >= 0),
	payload BLOB NOT NULL CHECK (typeof(payload) = 'blob' AND length(payload) BETWEEN 1 AND 8388608),
	payload_sha256 TEXT NOT NULL CHECK (typeof(payload_sha256) = 'text' AND length(CAST(payload_sha256 AS BLOB)) = 64 AND payload_sha256 = lower(payload_sha256))
)`

// ProtectorTwinHistorySnapshot contains only selected assertion/source/span
// digests and redacted event metadata. It cannot represent source text,
// assertion wording, grants, credentials, or provider capabilities.
type ProtectorTwinHistorySnapshot struct {
	SchemaVersion int                          `json:"schema_version"`
	StoreID       string                       `json:"store_id"`
	Revision      uint64                       `json:"revision"`
	Records       []ProtectorTwinHistoryRecord `json:"records"`
}

// ProtectorTwinHistoryRecord is the redacted projection used by the F12
// history view. It intentionally excludes all source excerpts and assertion
// wording. Event hashes are local integrity metadata, not authenticated proof.
type ProtectorTwinHistoryRecord struct {
	AssertionID      string                      `json:"assertion_id"`
	AssertionVersion int                         `json:"assertion_version"`
	AssertionSHA256  string                      `json:"assertion_sha256"`
	SourceID         string                      `json:"source_id"`
	SourceSHA256     string                      `json:"source_sha256"`
	SourceByteLength int                         `json:"source_byte_length"`
	SpanID           string                      `json:"span_id"`
	SpanSourceID     string                      `json:"span_source_id"`
	SpanStartByte    int                         `json:"span_start_byte"`
	SpanEndByte      int                         `json:"span_end_byte"`
	QuoteSHA256      string                      `json:"quote_sha256"`
	Events           []ProtectorTwinHistoryEvent `json:"events"`
}

// ProtectorTwinHistoryEvent retains only the sequence, type, entity ID,
// timestamp, and digests from one verified history event.
type ProtectorTwinHistoryEvent struct {
	Sequence     uint64    `json:"sequence"`
	Kind         string    `json:"kind"`
	EntityType   string    `json:"entity_type"`
	EntityID     string    `json:"entity_id"`
	OccurredAt   time.Time `json:"occurred_at"`
	DetailSHA256 string    `json:"detail_sha256"`
	PreviousHash string    `json:"previous_event_sha256,omitempty"`
	Hash         string    `json:"event_sha256"`
}

// ProtectorTwinHistoryRepository stores synthetic-only redacted F12 history
// in the unqualified privatepersonal candidate. It does not enable real-data
// import or qualify the product vault.
type ProtectorTwinHistoryRepository struct {
	store *store
}

var _ ProtectorTwinHistoryPersistence = (*ProtectorTwinHistoryRepository)(nil)

// ProtectorTwinHistoryPersistence is the API adapter's narrow repository port.
type ProtectorTwinHistoryPersistence interface {
	Snapshot(context.Context) (ProtectorTwinHistorySnapshot, error)
	Append(context.Context, string, uint64, ProtectorTwinHistoryRecord) (ProtectorTwinHistorySnapshot, error)
	PersistenceMode() string
}

// NewProtectorTwinHistoryRepository binds the history extension to an already
// open synthetic-only store. It never creates another database or enables
// real personal-data import.
func NewProtectorTwinHistoryRepository(ctx context.Context, candidate Store) (*ProtectorTwinHistoryRepository, error) {
	if ctx == nil || candidate == nil {
		return nil, ErrProtectorTwinHistoryUnavailable
	}
	underlying, ok := candidate.(*store)
	if !ok || underlying == nil || underlying.db == nil || underlying.conn == nil || underlying.closed.Load() {
		return nil, ErrProtectorTwinHistoryUnavailable
	}
	status, err := candidate.Status(ctx)
	if err != nil {
		return nil, errors.Join(ErrProtectorTwinHistoryUnavailable, err)
	}
	if status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		return nil, ErrProtectorTwinHistoryUnavailable
	}
	return &ProtectorTwinHistoryRepository{store: underlying}, nil
}

func (*ProtectorTwinHistoryRepository) PersistenceMode() string {
	return ProtectorTwinHistoryPersistenceCandidate
}

// Snapshot creates an empty extension row on first use and otherwise verifies
// schema, store identity, revision, payload digest, strict JSON, and history.
func (repository *ProtectorTwinHistoryRepository) Snapshot(ctx context.Context) (ProtectorTwinHistorySnapshot, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	protectorTwinHistoryStoreMu.Lock()
	defer protectorTwinHistoryStoreMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "begin history read", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryStoreError(err)
	}
	exists, err := protectorTwinHistoryTableExists(ctx, tx)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if !exists {
		if _, err := tx.ExecContext(ctx, createProtectorTwinHistoryTable); err != nil {
			return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "create history extension", err)
		}
		if err := validateProtectorTwinHistoryTableSchema(ctx, tx); err != nil {
			return ProtectorTwinHistorySnapshot{}, err
		}
		initial := emptyProtectorTwinHistorySnapshot(storeID)
		payload, digest, err := encodeProtectorTwinHistorySnapshot(initial)
		if err != nil {
			return ProtectorTwinHistorySnapshot{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_twin_history(singleton, schema_version, store_id, revision, payload, payload_sha256) VALUES (1, ?, ?, 0, ?, ?)`, protectorTwinHistorySchemaVersion, storeID, payload, digest); err != nil {
			return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "initialize history snapshot", err)
		}
	} else if err := validateProtectorTwinHistoryTableSchema(ctx, tx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	snapshot, _, err := readProtectorTwinHistorySnapshot(ctx, tx, storeID)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "commit history read", err)
	}
	committed = true
	return snapshot, nil
}

// Append adds one exact assertion history or one new redacted retraction event
// to an existing record. Existing fields and earlier events cannot be changed.
func (repository *ProtectorTwinHistoryRepository) Append(ctx context.Context, expectedStoreID string, expectedRevision uint64, record ProtectorTwinHistoryRecord) (ProtectorTwinHistorySnapshot, error) {
	if err := repository.ensureOpen(ctx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if !validStoreID(expectedStoreID) || expectedRevision >= uint64(1<<63-1) || ValidateProtectorTwinHistoryRecord(record) != nil {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryCorrupt
	}
	protectorTwinHistoryStoreMu.Lock()
	defer protectorTwinHistoryStoreMu.Unlock()
	if err := repository.ensureOpen(ctx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	tx, err := repository.store.conn.BeginTx(ctx, nil)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "begin history append", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	storeID, _, err := repository.store.currentStoreID(ctx, tx)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryStoreError(err)
	}
	if storeID != expectedStoreID {
		return ProtectorTwinHistorySnapshot{}, ErrStoreMismatch
	}
	exists, err := protectorTwinHistoryTableExists(ctx, tx)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if !exists {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
	}
	if err := validateProtectorTwinHistoryTableSchema(ctx, tx); err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	current, currentDigest, err := readProtectorTwinHistorySnapshot(ctx, tx, storeID)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	if current.Revision != expectedRevision {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
	}
	updated := false
	match := -1
	for index := range current.Records {
		if current.Records[index].AssertionID == record.AssertionID && current.Records[index].AssertionVersion == record.AssertionVersion {
			if match != -1 {
				return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryCorrupt
			}
			match = index
		}
	}
	if match >= 0 {
		existing := current.Records[match]
		if equalProtectorTwinHistoryRecord(existing, record) {
			if err := tx.Commit(); err != nil {
				return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "commit history replay", err)
			}
			committed = true
			return current, nil
		}
		if !sameProtectorTwinHistoryBinding(existing, record) || len(record.Events) != len(existing.Events)+1 ||
			!protectorTwinHistoryEventsPrefix(existing.Events, record.Events) || record.Events[len(record.Events)-1].Kind != "assertion.retracted" {
			return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
		}
		current.Records[match] = cloneProtectorTwinHistoryRecord(record)
		updated = true
	} else {
		if len(current.Records) >= ProtectorTwinHistoryMaxRecords {
			return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryLimit
		}
		current.Records = append(current.Records, cloneProtectorTwinHistoryRecord(record))
		sort.Slice(current.Records, func(left, right int) bool {
			if current.Records[left].AssertionID == current.Records[right].AssertionID {
				return current.Records[left].AssertionVersion < current.Records[right].AssertionVersion
			}
			return current.Records[left].AssertionID < current.Records[right].AssertionID
		})
		updated = true
	}
	if !updated {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
	}
	current.Revision = expectedRevision + 1
	payload, digest, err := encodeProtectorTwinHistorySnapshot(current)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_twin_history
		SET schema_version = ?, store_id = ?, revision = ?, payload = ?, payload_sha256 = ?
		WHERE singleton = 1 AND schema_version = ? AND store_id = ? AND revision = ? AND payload_sha256 = ?`,
		protectorTwinHistorySchemaVersion, storeID, current.Revision, payload, digest,
		protectorTwinHistorySchemaVersion, storeID, expectedRevision, currentDigest)
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "update history snapshot", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "read history compare-and-swap result", err)
	}
	if rows == 0 {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryConflict
	}
	if rows != 1 {
		return ProtectorTwinHistorySnapshot{}, ErrProtectorTwinHistoryCorrupt
	}
	if err := tx.Commit(); err != nil {
		return ProtectorTwinHistorySnapshot{}, protectorTwinHistoryDatabaseError(ctx, "commit history append", err)
	}
	committed = true
	return current, nil
}

// ValidateProtectorTwinHistoryRecord rejects unbounded, noncanonical, or
// content-bearing records and verifies each retained event's local digest.
func ValidateProtectorTwinHistoryRecord(record ProtectorTwinHistoryRecord) error {
	if !validTwinHistoryText(record.AssertionID, 128) || record.AssertionVersion < 1 ||
		!canonicalTwinHistoryDigest(record.AssertionSHA256) || !validTwinHistoryText(record.SourceID, 128) ||
		!canonicalTwinHistoryDigest(record.SourceSHA256) || record.SourceByteLength < 1 || record.SourceByteLength > 1<<20 ||
		!validTwinHistoryText(record.SpanID, 128) || record.SpanSourceID != record.SourceID ||
		record.SpanStartByte < 0 || record.SpanEndByte <= record.SpanStartByte || record.SpanEndByte > record.SourceByteLength ||
		!canonicalTwinHistoryDigest(record.QuoteSHA256) || record.Events == nil ||
		(len(record.Events) != 3 && len(record.Events) != 4) {
		return ErrProtectorTwinHistoryCorrupt
	}
	sourceKind := record.Events[0].Kind
	wantKinds := []string{sourceKind, "evidence.span.recorded", "assertion.accepted_by_owner"}
	if sourceKind != "source.imported" && sourceKind != "source.imported_from_event" {
		return ErrProtectorTwinHistoryCorrupt
	}
	if len(record.Events) == 4 {
		wantKinds = append(wantKinds, "assertion.retracted")
	}
	previousSequence := uint64(0)
	previousHash := ""
	for index, event := range record.Events {
		wantEntityType, wantEntityID := "", ""
		switch index {
		case 0:
			wantEntityType, wantEntityID = "source", record.SourceID
		case 1:
			wantEntityType, wantEntityID = "evidence_span", record.SpanID
		case 2, 3:
			wantEntityType, wantEntityID = "assertion", record.AssertionID
		}
		if event.Sequence <= previousSequence || event.Kind != wantKinds[index] || event.EntityType != wantEntityType || event.EntityID != wantEntityID ||
			event.OccurredAt.IsZero() || event.OccurredAt.Location() != time.UTC || !canonicalTwinHistoryDigest(event.DetailSHA256) ||
			event.PreviousHash != previousHash || !canonicalTwinHistoryDigest(event.Hash) ||
			twinHistoryEventDigest(event) != event.Hash {
			return ErrProtectorTwinHistoryCorrupt
		}
		previousSequence = event.Sequence
		previousHash = event.Hash
	}
	if record.Events[0].Kind == "source.imported" && record.Events[0].DetailSHA256 != record.SourceSHA256 {
		return ErrProtectorTwinHistoryCorrupt
	}
	return nil
}

// ValidateProtectorTwinHistorySnapshot validates all records and rejects
// duplicates or noncanonical ordering before state is returned or committed.
func ValidateProtectorTwinHistorySnapshot(snapshot ProtectorTwinHistorySnapshot) error {
	if snapshot.SchemaVersion != protectorTwinHistorySchemaVersion || !validStoreID(snapshot.StoreID) || snapshot.Records == nil ||
		len(snapshot.Records) > ProtectorTwinHistoryMaxRecords || len(snapshot.Records) > 0 && snapshot.Revision == 0 {
		return ErrProtectorTwinHistoryCorrupt
	}
	previousID, previousVersion := "", 0
	for index, record := range snapshot.Records {
		if ValidateProtectorTwinHistoryRecord(record) != nil {
			return ErrProtectorTwinHistoryCorrupt
		}
		if index > 0 && (record.AssertionID < previousID || record.AssertionID == previousID && record.AssertionVersion <= previousVersion) {
			return ErrProtectorTwinHistoryCorrupt
		}
		previousID, previousVersion = record.AssertionID, record.AssertionVersion
	}
	return nil
}

func (repository *ProtectorTwinHistoryRepository) ensureOpen(ctx context.Context) error {
	if repository == nil || repository.store == nil {
		return ErrProtectorTwinHistoryUnavailable
	}
	if err := repository.store.ensureOpen(ctx); err != nil {
		return errors.Join(ErrProtectorTwinHistoryUnavailable, err)
	}
	return nil
}

func emptyProtectorTwinHistorySnapshot(storeID string) ProtectorTwinHistorySnapshot {
	return ProtectorTwinHistorySnapshot{SchemaVersion: protectorTwinHistorySchemaVersion, StoreID: storeID, Revision: 0, Records: []ProtectorTwinHistoryRecord{}}
}

func encodeProtectorTwinHistorySnapshot(snapshot ProtectorTwinHistorySnapshot) ([]byte, string, error) {
	if ValidateProtectorTwinHistorySnapshot(snapshot) != nil {
		return nil, "", ErrProtectorTwinHistoryCorrupt
	}
	payload, err := json.Marshal(snapshot)
	if err != nil || len(payload) == 0 || len(payload) > ProtectorTwinHistoryMaxBytes {
		return nil, "", ErrProtectorTwinHistoryCorrupt
	}
	digest := sha256.Sum256(payload)
	return payload, hex.EncodeToString(digest[:]), nil
}

func readProtectorTwinHistorySnapshot(ctx context.Context, tx *sql.Tx, expectedStoreID string) (ProtectorTwinHistorySnapshot, string, error) {
	var schemaVersion int
	var singletonType, schemaVersionType, revisionType, payloadType string
	var storeIDType string
	var storeIDBytes []byte
	var revision int64
	var storeIDLength, payloadLength, digestLength int64
	var digestType string
	var digestBytes []byte
	err := tx.QueryRowContext(ctx, `SELECT typeof(singleton), typeof(schema_version), schema_version,
		typeof(store_id), substr(CAST(store_id AS BLOB), 1, 129), typeof(revision), revision,
		typeof(payload), length(payload), typeof(payload_sha256), substr(CAST(payload_sha256 AS BLOB), 1, 65),
		length(CAST(store_id AS BLOB)), length(CAST(payload_sha256 AS BLOB))
		FROM bhg_private_personal_twin_history WHERE singleton = 1`).Scan(
		&singletonType, &schemaVersionType, &schemaVersion, &storeIDType, &storeIDBytes, &revisionType, &revision,
		&payloadType, &payloadLength, &digestType, &digestBytes, &storeIDLength, &digestLength)
	if errors.Is(err, sql.ErrNoRows) {
		return ProtectorTwinHistorySnapshot{}, "", ErrProtectorTwinHistoryCorrupt
	}
	if err != nil {
		return ProtectorTwinHistorySnapshot{}, "", protectorTwinHistoryDatabaseError(ctx, "read history snapshot", err)
	}
	if singletonType != "integer" || schemaVersionType != "integer" || schemaVersion != protectorTwinHistorySchemaVersion ||
		!validStoreID(expectedStoreID) || storeIDType != "text" || revisionType != "integer" || payloadType != "blob" ||
		storeIDLength < 1 || storeIDLength > 128 || int64(len(storeIDBytes)) != storeIDLength || string(storeIDBytes) != expectedStoreID ||
		revision < 0 || payloadLength < 1 || payloadLength > ProtectorTwinHistoryMaxBytes ||
		digestType != "text" || digestLength != sha256.Size*2 || int64(len(digestBytes)) != digestLength {
		return ProtectorTwinHistorySnapshot{}, "", ErrProtectorTwinHistoryCorrupt
	}
	storeID := string(storeIDBytes)
	storedDigest := string(digestBytes)
	var payload []byte
	if err := tx.QueryRowContext(ctx, `SELECT payload FROM bhg_private_personal_twin_history WHERE singleton = 1`).Scan(&payload); err != nil {
		return ProtectorTwinHistorySnapshot{}, "", protectorTwinHistoryDatabaseError(ctx, "read history payload", err)
	}
	if int64(len(payload)) != payloadLength {
		return ProtectorTwinHistorySnapshot{}, "", ErrProtectorTwinHistoryCorrupt
	}
	actual := sha256.Sum256(payload)
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(actual[:])), []byte(storedDigest)) != 1 {
		return ProtectorTwinHistorySnapshot{}, "", ErrProtectorTwinHistoryCorrupt
	}
	var snapshot ProtectorTwinHistorySnapshot
	if err := strictjson.Decode(payload, &snapshot); err != nil || ValidateProtectorTwinHistorySnapshot(snapshot) != nil ||
		snapshot.StoreID != storeID || snapshot.Revision != uint64(revision) {
		return ProtectorTwinHistorySnapshot{}, "", ErrProtectorTwinHistoryCorrupt
	}
	return snapshot, storedDigest, nil
}

func protectorTwinHistoryTableExists(ctx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, protectorTwinHistoryTableName).Scan(&count); err != nil {
		return false, protectorTwinHistoryDatabaseError(ctx, "inspect history extension", err)
	}
	if count != 0 && count != 1 {
		return false, ErrProtectorTwinHistoryCorrupt
	}
	return count == 1, nil
}

func validateProtectorTwinHistoryTableSchema(ctx context.Context, tx *sql.Tx) error {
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
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(bhg_private_personal_twin_history)`)
	if err != nil {
		return protectorTwinHistoryDatabaseError(ctx, "inspect history extension schema", err)
	}
	index := 0
	for rows.Next() {
		var cid, notNull, primary int
		var name, kind string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primary); err != nil {
			_ = rows.Close()
			return ErrProtectorTwinHistoryCorrupt
		}
		if index >= len(want) || name != want[index].name || !strings.EqualFold(kind, want[index].kind) || notNull != want[index].notNull || primary != want[index].primary {
			_ = rows.Close()
			return ErrProtectorTwinHistoryCorrupt
		}
		index++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return protectorTwinHistoryDatabaseError(ctx, "enumerate history extension schema", err)
	}
	if err := rows.Close(); err != nil {
		return protectorTwinHistoryDatabaseError(ctx, "close history extension schema", err)
	}
	if index != len(want) {
		return ErrProtectorTwinHistoryCorrupt
	}
	return nil
}

func validTwinHistoryText(value string, maxBytes int) bool {
	if value == "" || len(value) > maxBytes || strings.TrimSpace(value) != value {
		return false
	}
	for _, character := range value {
		if character <= 0x20 || character == 0x7f {
			return false
		}
	}
	return true
}

func canonicalTwinHistoryDigest(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func twinHistoryEventDigest(event ProtectorTwinHistoryEvent) string {
	material := fmt.Sprintf("%d\n%s\n%s\n%s\n%s\n%s", event.Sequence, event.Kind, event.EntityID,
		event.DetailSHA256, event.OccurredAt.UTC().Format(time.RFC3339Nano), event.PreviousHash)
	digest := sha256.Sum256([]byte(material))
	return hex.EncodeToString(digest[:])
}

func equalProtectorTwinHistoryRecord(left, right ProtectorTwinHistoryRecord) bool {
	leftBytes, leftErr := json.Marshal(left)
	rightBytes, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftBytes) == string(rightBytes)
}

func sameProtectorTwinHistoryBinding(left, right ProtectorTwinHistoryRecord) bool {
	return left.AssertionID == right.AssertionID && left.AssertionVersion == right.AssertionVersion && left.AssertionSHA256 == right.AssertionSHA256 &&
		left.SourceID == right.SourceID && left.SourceSHA256 == right.SourceSHA256 && left.SourceByteLength == right.SourceByteLength &&
		left.SpanID == right.SpanID && left.SpanSourceID == right.SpanSourceID && left.SpanStartByte == right.SpanStartByte &&
		left.SpanEndByte == right.SpanEndByte && left.QuoteSHA256 == right.QuoteSHA256
}

func protectorTwinHistoryEventsPrefix(previous, next []ProtectorTwinHistoryEvent) bool {
	if len(next) <= len(previous) {
		return false
	}
	for index := range previous {
		if previous[index] != next[index] {
			return false
		}
	}
	return true
}

func cloneProtectorTwinHistoryRecord(record ProtectorTwinHistoryRecord) ProtectorTwinHistoryRecord {
	record.Events = append([]ProtectorTwinHistoryEvent(nil), record.Events...)
	if record.Events == nil {
		record.Events = []ProtectorTwinHistoryEvent{}
	}
	return record
}

func protectorTwinHistoryStoreError(err error) error {
	if errors.Is(err, ErrCorruptStore) || errors.Is(err, ErrStoreMismatch) {
		return errors.Join(ErrProtectorTwinHistoryCorrupt, err)
	}
	return errors.Join(ErrProtectorTwinHistoryUnavailable, err)
}

func protectorTwinHistoryDatabaseError(ctx context.Context, stage string, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		switch coded.Code() & 0xff {
		case 1, 11, 26: // SQLITE_ERROR, SQLITE_CORRUPT, SQLITE_NOTADB.
			return fmt.Errorf("%w: %s", ErrProtectorTwinHistoryCorrupt, stage)
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED.
			return ErrProtectorTwinHistoryConflict
		}
	}
	return fmt.Errorf("%w: %s", ErrProtectorTwinHistoryUnavailable, stage)
}
