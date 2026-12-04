package connectors

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrReferenceWakeRepositoryUnavailable = errors.New("reference-wake checkpoint repository is unavailable")
	ErrReferenceWakeRepositoryCorrupt     = errors.New("reference-wake checkpoint repository is corrupt")
	ErrReferenceWakeRepositoryConflict    = errors.New("reference-wake checkpoint changed concurrently")
)

const (
	ReferenceWakePersistenceSessionOnly = "process-session-only"
	ReferenceWakePersistenceCandidate   = "service-store-candidate-unqualified"
)

const ReferenceWakeCheckpointSchemaVersion = 1

// ReferenceWakeCheckpoint contains only cursor and replay metadata. It must
// never contain message subjects, bodies, provider tokens, or raw payloads.
// Its schema version and provider binding are validated before use. StoreID
// and Revision bind every update to one repository instance/version.
type ReferenceWakeCheckpoint struct {
	SchemaVersion int                             `json:"schema_version"`
	StoreID       string                          `json:"store_id"`
	Revision      uint64                          `json:"revision"`
	ConnectorID   string                          `json:"connector_id"`
	EventSource   string                          `json:"event_source"`
	Cursor        string                          `json:"cursor,omitempty"`
	CursorHistory []string                        `json:"cursor_history,omitempty"`
	Seen          []ReferenceWakeCheckpointEntry  `json:"seen,omitempty"`
	Pending       []ReferenceWakePendingReference `json:"pending,omitempty"`
	Accepted      int                             `json:"accepted_event_count"`
	Duplicates    int                             `json:"duplicate_event_count"`
}

// ReferenceWakeCheckpointEntry binds an opaque event ID/digest to its
// redacted wake receipt so an exact replay can return the same identity.
type ReferenceWakeCheckpointEntry struct {
	ExternalID string       `json:"external_id"`
	Digest     string       `json:"source_sha256"`
	Receipt    EventReceipt `json:"receipt"`
}

// ReferenceWakePendingReference records an event whose opaque wake may have
// been accepted but whose receipt/cursor checkpoint is not yet committed.
// The wake sink must deduplicate this exact source reference and digest.
type ReferenceWakePendingReference struct {
	ExternalID string    `json:"external_id"`
	Digest     string    `json:"source_sha256"`
	Cursor     string    `json:"cursor"`
	OccurredAt time.Time `json:"occurred_at"`
}

// ReferenceWakeStateRepository is a provider-neutral storage port for one
// connector instance. It does not authorize real Gmail messages to enter the
// current synthetic wake stream; that needs a separately adopted scoped event
// contract. Snapshot must return a consistent state with a stable StoreID.
// Commit must atomically compare StoreID and Revision, replace the checkpoint,
// and return it with Revision incremented by one. A service-store implementation
// may persist synthetic checkpoint metadata, but that does not qualify the
// store for real personal data. The default repository remains volatile unless
// startup explicitly injects an adapter.
type ReferenceWakeStateRepository interface {
	Snapshot(context.Context) (ReferenceWakeCheckpoint, error)
	Commit(context.Context, string, uint64, ReferenceWakeCheckpoint) (ReferenceWakeCheckpoint, error)
}

// ReferenceWakePersistenceReporter lets a consumer disclose whether its
// checkpoint is volatile or stored by an unqualified candidate. It is
// intentionally separate from the repository interface so existing adapters
// cannot accidentally claim a stronger persistence guarantee.
type ReferenceWakePersistenceReporter interface {
	ReferenceWakePersistenceMode() string
}

// memoryReferenceWakeRepository preserves the historical session-only
// behavior. A new consumer receives a new instance; it is not restart storage.
type memoryReferenceWakeRepository struct {
	mu         sync.Mutex
	checkpoint ReferenceWakeCheckpoint
}

func newMemoryReferenceWakeRepository() *memoryReferenceWakeRepository {
	return &memoryReferenceWakeRepository{checkpoint: ReferenceWakeCheckpoint{
		SchemaVersion: ReferenceWakeCheckpointSchemaVersion,
		StoreID:       "synthetic-reference-wake-session",
		ConnectorID:   SyntheticMailboxID,
		EventSource:   SyntheticEventSource,
	}}
}

func (repository *memoryReferenceWakeRepository) Snapshot(ctx context.Context) (ReferenceWakeCheckpoint, error) {
	if repository == nil || ctx == nil {
		return ReferenceWakeCheckpoint{}, ErrReferenceWakeRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return ReferenceWakeCheckpoint{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	return cloneReferenceWakeCheckpoint(repository.checkpoint), nil
}

func (*memoryReferenceWakeRepository) ReferenceWakePersistenceMode() string {
	return ReferenceWakePersistenceSessionOnly
}

func (repository *memoryReferenceWakeRepository) Commit(ctx context.Context, expectedStoreID string, expectedRevision uint64, next ReferenceWakeCheckpoint) (ReferenceWakeCheckpoint, error) {
	if repository == nil || ctx == nil {
		return ReferenceWakeCheckpoint{}, ErrReferenceWakeRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return ReferenceWakeCheckpoint{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	current := repository.checkpoint
	if expectedStoreID != current.StoreID || expectedRevision != current.Revision || next.StoreID != current.StoreID || next.Revision != current.Revision {
		return ReferenceWakeCheckpoint{}, ErrReferenceWakeRepositoryConflict
	}
	next.Revision = current.Revision + 1
	repository.checkpoint = cloneReferenceWakeCheckpoint(next)
	return cloneReferenceWakeCheckpoint(repository.checkpoint), nil
}

func cloneReferenceWakeCheckpoint(checkpoint ReferenceWakeCheckpoint) ReferenceWakeCheckpoint {
	checkpoint.CursorHistory = append([]string(nil), checkpoint.CursorHistory...)
	checkpoint.Seen = append([]ReferenceWakeCheckpointEntry(nil), checkpoint.Seen...)
	checkpoint.Pending = append([]ReferenceWakePendingReference(nil), checkpoint.Pending...)
	return checkpoint
}

func validateReferenceWakeCheckpoint(checkpoint ReferenceWakeCheckpoint) error {
	if checkpoint.SchemaVersion != ReferenceWakeCheckpointSchemaVersion || !validCheckpointString(checkpoint.StoreID, 128) ||
		!validCheckpointString(checkpoint.ConnectorID, 128) || !validCheckpointString(checkpoint.EventSource, 128) ||
		len(checkpoint.CursorHistory) > MaxSessionEvents*4 || len(checkpoint.Seen) > MaxSessionEvents || len(checkpoint.Pending) > MaxSessionEvents ||
		checkpoint.Accepted < 0 || checkpoint.Accepted > MaxSessionEvents*4 || checkpoint.Duplicates < 0 || checkpoint.Duplicates > MaxSessionEvents*4 {
		return ErrReferenceWakeRepositoryCorrupt
	}
	if checkpoint.Cursor != "" && !validCursor(checkpoint.Cursor) {
		return ErrReferenceWakeRepositoryCorrupt
	}
	cursors := make(map[string]struct{}, len(checkpoint.CursorHistory))
	for _, cursor := range checkpoint.CursorHistory {
		if !validCursor(cursor) {
			return ErrReferenceWakeRepositoryCorrupt
		}
		if _, exists := cursors[cursor]; exists {
			return ErrReferenceWakeRepositoryCorrupt
		}
		cursors[cursor] = struct{}{}
	}
	if checkpoint.Cursor == "" && len(checkpoint.CursorHistory) != 0 {
		return ErrReferenceWakeRepositoryCorrupt
	}
	if checkpoint.Cursor != "" {
		if _, exists := cursors[checkpoint.Cursor]; !exists {
			return ErrReferenceWakeRepositoryCorrupt
		}
	}
	if checkpoint.Revision == 0 && (checkpoint.Cursor != "" || len(cursors) != 0 || len(checkpoint.Seen) != 0 || len(checkpoint.Pending) != 0 || checkpoint.Accepted != 0 || checkpoint.Duplicates != 0) {
		return ErrReferenceWakeRepositoryCorrupt
	}
	seenIDs := make(map[string]struct{}, len(checkpoint.Seen))
	for _, entry := range checkpoint.Seen {
		if !validCheckpointString(entry.ExternalID, 128) || !validPayloadSHA256(entry.Digest) || !validReferenceWakeReceipt(entry.Receipt) {
			return ErrReferenceWakeRepositoryCorrupt
		}
		if _, exists := seenIDs[entry.ExternalID]; exists {
			return ErrReferenceWakeRepositoryCorrupt
		}
		seenIDs[entry.ExternalID] = struct{}{}
	}
	pendingIDs := make(map[string]struct{}, len(checkpoint.Pending))
	for _, pending := range checkpoint.Pending {
		if !validCheckpointString(pending.ExternalID, 128) || !validPayloadSHA256(pending.Digest) || !validCursor(pending.Cursor) ||
			pending.OccurredAt.IsZero() || pending.OccurredAt.Location() != time.UTC {
			return ErrReferenceWakeRepositoryCorrupt
		}
		if _, exists := seenIDs[pending.ExternalID]; exists {
			return ErrReferenceWakeRepositoryCorrupt
		}
		if _, exists := pendingIDs[pending.ExternalID]; exists {
			return ErrReferenceWakeRepositoryCorrupt
		}
		pendingIDs[pending.ExternalID] = struct{}{}
	}
	if len(seenIDs)+len(pendingIDs) > MaxSessionEvents {
		return ErrReferenceWakeRepositoryCorrupt
	}
	return nil
}

func validReferenceWakeReceipt(receipt EventReceipt) bool {
	return validCheckpointString(receipt.EventID, 128) && validPayloadSHA256(receipt.PayloadSHA256) &&
		!receipt.OccurredAt.IsZero() && receipt.OccurredAt.Location() == time.UTC && receipt.WakeCount >= 0 && receipt.WakeCount <= MaxSessionEvents*4
}

func validCheckpointString(value string, maxBytes int) bool {
	if value == "" || len(value) > maxBytes || strings.TrimSpace(value) != value {
		return false
	}
	for _, char := range value {
		if char <= 0x20 || char == 0x7f {
			return false
		}
	}
	return true
}

func classifyReferenceWakeRepositoryError(err error) error {
	switch {
	case errors.Is(err, ErrReferenceWakeRepositoryCorrupt):
		return fmt.Errorf("%w: %v", ErrReferenceWakeRepositoryCorrupt, err)
	case errors.Is(err, ErrReferenceWakeRepositoryConflict):
		return fmt.Errorf("%w: %v", ErrReferenceWakeRepositoryConflict, err)
	default:
		return fmt.Errorf("%w: %v", ErrReferenceWakeRepositoryUnavailable, err)
	}
}
