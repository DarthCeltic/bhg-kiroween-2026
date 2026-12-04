package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

const (
	// ReplayCheckpointVersion identifies the synthetic connector replay schema.
	ReplayCheckpointVersion = 1
	// MaxReplayCursorHistory bounds the observed opaque cursor frontier.
	MaxReplayCursorHistory = MaxSessionEvents * 4
	// MaxReplayCheckpointBytes bounds repository snapshots before persistence.
	MaxReplayCheckpointBytes = 1 << 20

	ReplayPersistenceSessionOnly                 = "process_session_only"
	ReplayPersistenceRepositoryBackedUnqualified = "repository_backed_unqualified"
)

var (
	ErrReplayRepositoryUnavailable = errors.New("connector replay repository is unavailable")
	ErrReplayRepositoryConflict    = errors.New("connector replay repository revision conflict")
	ErrReplayCheckpointCorrupt     = errors.New("connector replay checkpoint is corrupt")
	ErrReplayCheckpointTooLarge    = errors.New("connector replay checkpoint exceeds its size limit")
)

// ReplayEventCheckpoint contains only deduplication hashes, a cursor and a
// redacted event receipt. It must never contain provider content or raw IDs.
type ReplayEventCheckpoint struct {
	ExternalIDSHA256 string       `json:"external_id_sha256"`
	ContentSHA256    string       `json:"content_sha256"`
	Cursor           string       `json:"cursor"`
	Receipt          EventReceipt `json:"receipt"`
}

// ReplayCheckpoint is the bounded connector replay frontier. Cursor values
// are opaque provider tokens and must be protected by the backing repository.
// The type deliberately excludes credentials, subjects, bodies and raw IDs.
type ReplayCheckpoint struct {
	Version             int                     `json:"version"`
	ConnectorID         string                  `json:"connector_id"`
	Revision            uint64                  `json:"revision"`
	Cursor              string                  `json:"cursor"`
	CursorHistory       []string                `json:"cursor_history"`
	Events              []ReplayEventCheckpoint `json:"events"`
	AcceptedEventCount  int                     `json:"accepted_event_count"`
	DuplicateEventCount int                     `json:"duplicate_event_count"`
}

// ReplayRepository is the atomic persistence seam for connector cursor and
// deduplication state. Load must strictly decode within MaxReplayCheckpointBytes
// and return an empty version-1 checkpoint at revision zero when connectorID
// has no saved state. CompareAndSwap must make the complete next checkpoint
// durable atomically or leave the prior revision unchanged. A product
// implementation must use the qualified protected store; this interface does
// not qualify a plaintext or process-local implementation. This checkpoint
// transaction is not atomic with WakeCoordinator; after a failed write a
// session wake may already exist, so retries rely on the coordinator's exact
// event deduplication. Product use requires a qualified atomic outbox or an
// equivalent durable idempotent wake boundary.
type ReplayRepository interface {
	Load(ctx context.Context, connectorID string) (ReplayCheckpoint, error)
	CompareAndSwap(ctx context.Context, connectorID string, expectedRevision uint64, next ReplayCheckpoint) error
}

func validateReplayCheckpoint(connectorID string, checkpoint ReplayCheckpoint) error {
	if connectorID == "" || len(connectorID) > 80 || strings.TrimSpace(connectorID) != connectorID ||
		checkpoint.Version != ReplayCheckpointVersion || checkpoint.ConnectorID != connectorID {
		return ErrReplayCheckpointCorrupt
	}
	if len(checkpoint.CursorHistory) > MaxReplayCursorHistory || len(checkpoint.Events) > MaxSessionEvents ||
		checkpoint.AcceptedEventCount < 0 || checkpoint.AcceptedEventCount > len(checkpoint.Events) ||
		checkpoint.DuplicateEventCount < 0 {
		return ErrReplayCheckpointCorrupt
	}
	if checkpoint.Cursor == "" {
		if len(checkpoint.CursorHistory) != 0 || len(checkpoint.Events) != 0 {
			return ErrReplayCheckpointCorrupt
		}
	} else if !validCursor(checkpoint.Cursor) || len(checkpoint.CursorHistory) == 0 || checkpoint.CursorHistory[len(checkpoint.CursorHistory)-1] != checkpoint.Cursor {
		return ErrReplayCheckpointCorrupt
	}
	if checkpoint.Revision == 0 && (checkpoint.Cursor != "" || len(checkpoint.CursorHistory) != 0 || len(checkpoint.Events) != 0 || checkpoint.AcceptedEventCount != 0 || checkpoint.DuplicateEventCount != 0) {
		return ErrReplayCheckpointCorrupt
	}

	cursors := make(map[string]struct{}, len(checkpoint.CursorHistory))
	for _, cursor := range checkpoint.CursorHistory {
		if !validCursor(cursor) {
			return ErrReplayCheckpointCorrupt
		}
		if _, exists := cursors[cursor]; exists {
			return ErrReplayCheckpointCorrupt
		}
		cursors[cursor] = struct{}{}
	}

	seen := make(map[string]struct{}, len(checkpoint.Events))
	lastExternalIDDigest := ""
	for _, event := range checkpoint.Events {
		if !validSHA256(event.ExternalIDSHA256) || !validSHA256(event.ContentSHA256) || !validCursor(event.Cursor) ||
			event.Receipt.EventID == "" || len(event.Receipt.EventID) > 128 || strings.TrimSpace(event.Receipt.EventID) != event.Receipt.EventID ||
			!validSHA256(event.Receipt.PayloadSHA256) || event.Receipt.OccurredAt.IsZero() || event.Receipt.WakeCount < 0 || event.Receipt.WakeCount > MaxSessionEvents {
			return ErrReplayCheckpointCorrupt
		}
		if _, exists := cursors[event.Cursor]; !exists {
			return ErrReplayCheckpointCorrupt
		}
		if _, exists := seen[event.ExternalIDSHA256]; exists || (lastExternalIDDigest != "" && event.ExternalIDSHA256 <= lastExternalIDDigest) {
			return ErrReplayCheckpointCorrupt
		}
		seen[event.ExternalIDSHA256] = struct{}{}
		lastExternalIDDigest = event.ExternalIDSHA256
	}
	if checkpoint.AcceptedEventCount > len(checkpoint.Events) {
		return ErrReplayCheckpointCorrupt
	}
	encoded, err := json.Marshal(checkpoint)
	if err != nil || len(encoded) > MaxReplayCheckpointBytes {
		return ErrReplayCheckpointTooLarge
	}
	return nil
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(decoded) == value
}

func cloneReplayCheckpoint(checkpoint ReplayCheckpoint) ReplayCheckpoint {
	checkpoint.CursorHistory = append([]string(nil), checkpoint.CursorHistory...)
	checkpoint.Events = append([]ReplayEventCheckpoint(nil), checkpoint.Events...)
	return checkpoint
}

func (m *Manager) loadReplayCheckpoint(ctx context.Context, repository ReplayRepository) error {
	checkpoint, err := repository.Load(ctx, m.provider.ID())
	if err != nil {
		if errors.Is(err, ErrReplayCheckpointCorrupt) || errors.Is(err, ErrReplayCheckpointTooLarge) {
			return fmt.Errorf("%w: %w", ErrReplayCheckpointCorrupt, err)
		}
		return fmt.Errorf("%w: %v", ErrReplayRepositoryUnavailable, err)
	}
	if err := validateReplayCheckpoint(m.provider.ID(), checkpoint); err != nil {
		return fmt.Errorf("%w: %w", ErrReplayCheckpointCorrupt, err)
	}
	m.replayRevision = checkpoint.Revision
	m.cursor = checkpoint.Cursor
	m.cursorOrder = append([]string(nil), checkpoint.CursorHistory...)
	for _, cursor := range checkpoint.CursorHistory {
		m.cursorHistory[cursor] = struct{}{}
	}
	for _, event := range checkpoint.Events {
		m.seen[event.ExternalIDSHA256] = seenEvent{digest: event.ContentSHA256, receipt: event.Receipt}
		m.provenance[event.Receipt.EventID] = Provenance{
			ConnectorID:      checkpoint.ConnectorID,
			ExternalIDSHA256: event.ExternalIDSHA256,
			Cursor:           event.Cursor,
			PayloadSHA:       event.Receipt.PayloadSHA256,
			OccurredAt:       event.Receipt.OccurredAt,
			EventID:          event.Receipt.EventID,
		}
	}
	m.accepted = checkpoint.AcceptedEventCount
	m.duplicates = checkpoint.DuplicateEventCount
	m.replayPersistence = ReplayPersistenceRepositoryBackedUnqualified
	return nil
}

func (m *Manager) replayCheckpoint(nextRevision uint64) ReplayCheckpoint {
	checkpoint := ReplayCheckpoint{
		Version:             ReplayCheckpointVersion,
		ConnectorID:         m.provider.ID(),
		Revision:            nextRevision,
		Cursor:              m.cursor,
		CursorHistory:       append([]string(nil), m.cursorOrder...),
		Events:              make([]ReplayEventCheckpoint, 0, len(m.seen)),
		AcceptedEventCount:  m.accepted,
		DuplicateEventCount: m.duplicates,
	}
	keys := make([]string, 0, len(m.seen))
	for key := range m.seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		seen := m.seen[key]
		checkpoint.Events = append(checkpoint.Events, ReplayEventCheckpoint{
			ExternalIDSHA256: key,
			ContentSHA256:    seen.digest,
			Cursor:           m.provenance[seen.receipt.EventID].Cursor,
			Receipt:          seen.receipt,
		})
	}
	return checkpoint
}

func (m *Manager) persistReplayCheckpoint(ctx context.Context) error {
	if m.replayRepository == nil {
		return nil
	}
	if m.replayRevision == ^uint64(0) {
		return ErrReplayRepositoryConflict
	}
	next := m.replayCheckpoint(m.replayRevision + 1)
	if err := validateReplayCheckpoint(m.provider.ID(), next); err != nil {
		return fmt.Errorf("%w: %w", ErrReplayCheckpointCorrupt, err)
	}
	if err := m.replayRepository.CompareAndSwap(ctx, m.provider.ID(), m.replayRevision, next); err != nil {
		if errors.Is(err, ErrReplayRepositoryConflict) {
			return fmt.Errorf("%w: %v", ErrReplayRepositoryConflict, err)
		}
		return fmt.Errorf("%w: %v", ErrReplayRepositoryUnavailable, err)
	}
	m.replayRevision = next.Revision
	return nil
}

type replayStateSnapshot struct {
	cursor        string
	cursorOrder   []string
	cursorHistory map[string]struct{}
	seen          map[string]seenEvent
	provenance    map[string]Provenance
	accepted      int
	duplicates    int
	revision      uint64
}

func (m *Manager) captureReplayStateLocked() replayStateSnapshot {
	state := replayStateSnapshot{
		cursor:        m.cursor,
		cursorOrder:   append([]string(nil), m.cursorOrder...),
		cursorHistory: make(map[string]struct{}, len(m.cursorHistory)),
		seen:          make(map[string]seenEvent, len(m.seen)),
		provenance:    make(map[string]Provenance, len(m.provenance)),
		accepted:      m.accepted,
		duplicates:    m.duplicates,
		revision:      m.replayRevision,
	}
	for key := range m.cursorHistory {
		state.cursorHistory[key] = struct{}{}
	}
	for key, value := range m.seen {
		state.seen[key] = value
	}
	for key, value := range m.provenance {
		state.provenance[key] = value
	}
	return state
}

func (m *Manager) restoreReplayStateLocked(state replayStateSnapshot) {
	m.cursor = state.cursor
	m.cursorOrder = append([]string(nil), state.cursorOrder...)
	m.cursorHistory = make(map[string]struct{}, len(state.cursorHistory))
	for key := range state.cursorHistory {
		m.cursorHistory[key] = struct{}{}
	}
	m.seen = make(map[string]seenEvent, len(state.seen))
	for key, value := range state.seen {
		m.seen[key] = value
	}
	m.provenance = make(map[string]Provenance, len(state.provenance))
	for key, value := range state.provenance {
		m.provenance[key] = value
	}
	m.accepted = state.accepted
	m.duplicates = state.duplicates
	m.replayRevision = state.revision
}

func replayExternalIDDigest(connectorID, externalID string) string {
	hasher := sha256.New()
	for _, value := range []string{"bhg.connector.replay-key.v1", connectorID, externalID} {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(value)))
		_, _ = hasher.Write(size[:])
		_, _ = hasher.Write([]byte(value))
	}
	return hex.EncodeToString(hasher.Sum(nil))
}
