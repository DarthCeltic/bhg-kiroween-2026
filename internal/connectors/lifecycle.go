package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const (
	SyntheticMailboxID   = "synthetic-mailbox"
	SyntheticAccountID   = "synthetic-mailbox-fixture-account"
	SyntheticEventSource = "synthetic.email"
	SyntheticEventKind   = "email.message.received"
	MaxSessionEvents     = 256
	MaxCursorBytes       = 512
)

var (
	ErrNotConnected            = errors.New("connector is not connected")
	ErrPermissionRequired      = errors.New("connector permission is required")
	ErrPermissionExpired       = errors.New("connector permission has expired")
	ErrPermissionRevoked       = errors.New("connector permission was revoked")
	ErrPermissionUnknown       = errors.New("connector permission state is unknown")
	ErrInvalidCursor           = errors.New("connector cursor is invalid")
	ErrCursorHistoryLimit      = errors.New("connector cursor history limit reached")
	ErrReplayConflict          = errors.New("connector replay changed the content for an existing event")
	ErrSessionLimit            = errors.New("connector session event limit reached")
	ErrInvalidConnector        = errors.New("connector configuration is invalid")
	ErrSourceReferenceDenied   = errors.New("source reference is not available through this connector")
	ErrSourceReferenceMismatch = errors.New("source reference does not match the exact connector event")
)

type State string

const (
	StateDisconnected State = "disconnected"
	StateConnected    State = "connected_synthetic"
	StatePermission   State = "permission_required"
	StateExpired      State = "permission_expired"
	StateRevoked      State = "permission_revoked"
	StateUnavailable  State = "unavailable"
)

type PermissionState string

const (
	PermissionNotConnected PermissionState = "not_connected"
	PermissionGranted      PermissionState = "granted_synthetic"
	PermissionRequired     PermissionState = "required"
	PermissionExpired      PermissionState = "expired"
	PermissionRevoked      PermissionState = "revoked"
	PermissionUnknown      PermissionState = "unknown"
)

// Message is normalized provider data. Its content remains untrusted and is
// forwarded only into the existing session event coordinator.
type Message struct {
	Kind       string
	ExternalID string
	Cursor     string
	Subject    string
	Body       string
	OccurredAt time.Time
}

type Page struct {
	Messages   []Message
	NextCursor string
}

// Provider abstracts one connector's explicitly consented read path.
type Provider interface {
	ID() string
	DisplayName() string
	EventSource() string
	Connect(context.Context) error
	Disconnect(context.Context) error
	CheckPermission(context.Context) (PermissionState, error)
	Fetch(context.Context, string) (Page, error)
}

// Snapshot separates process-local connector and wake state from the optional
// repository-backed replay frontier.
type Snapshot struct {
	ID                  string          `json:"id"`
	DisplayName         string          `json:"display_name"`
	State               State           `json:"state"`
	Permission          PermissionState `json:"permission"`
	SessionOnly         bool            `json:"session_only"`       // Events, wakes, and full provenance remain process-local.
	ReplayPersistence   string          `json:"replay_persistence"` // Cursor/dedupe checkpoint only; repository qualification is separate.
	CredentialsLoaded   bool            `json:"credentials_loaded"`
	CursorAvailable     bool            `json:"cursor_available"`
	AcceptedEventCount  int             `json:"accepted_event_count"`
	DuplicateEventCount int             `json:"duplicate_event_count"`
	LastSyncAt          *time.Time      `json:"last_sync_at,omitempty"`
	LastErrorCode       string          `json:"last_error_code,omitempty"`
}

type EventReceipt struct {
	EventID       string    `json:"event_id"`
	PayloadSHA256 string    `json:"payload_sha256"`
	OccurredAt    time.Time `json:"occurred_at"`
	WakeCount     int       `json:"wake_count"`
	Duplicate     bool      `json:"duplicate"`
}

type SyncReceipt struct {
	Connector  Snapshot       `json:"connector"`
	Mode       string         `json:"mode,omitempty"`
	Accepted   int            `json:"accepted"`
	Duplicates int            `json:"duplicates"`
	Events     []EventReceipt `json:"events"`
}

type Provenance struct {
	ConnectorID      string    `json:"connector_id"`
	ExternalID       string    `json:"external_id,omitempty"`
	ExternalIDSHA256 string    `json:"external_id_sha256,omitempty"`
	Cursor           string    `json:"cursor"`
	PayloadSHA       string    `json:"payload_sha256"`
	OccurredAt       time.Time `json:"occurred_at"`
	EventID          string    `json:"event_id"`
}

// SourceReference is an exact, opaque event capability request. All fields
// must match the accepted synthetic connector event before its content can be
// resolved.
type SourceReference struct {
	ConnectorID   string `json:"connector_id"`
	AccountID     string `json:"account_id"`
	Source        string `json:"source"`
	EventID       string `json:"event_id"`
	PayloadSHA256 string `json:"payload_sha256"`
}

// SourceContent is returned only after the connector rechecks permission and
// verifies the reference against retained event provenance. Content remains
// untrusted input.
type SourceContent struct {
	ConnectorID   string    `json:"connector_id"`
	AccountID     string    `json:"account_id"`
	Source        string    `json:"source"`
	EventID       string    `json:"event_id"`
	PayloadSHA256 string    `json:"payload_sha256"`
	Kind          string    `json:"kind"`
	Subject       string    `json:"subject"`
	Body          string    `json:"body"`
	OccurredAt    time.Time `json:"occurred_at"`
	Trust         string    `json:"trust"`
}

// Manager owns a connector lifecycle and its replay frontier. Full event and
// provenance content remains process-local; injected repositories may persist
// bounded replay and reference-wake checkpoints.
type Manager struct {
	mu                      sync.Mutex
	provider                Provider
	wakes                   *agentcontext.WakeCoordinator
	referenceWakeRepository ReferenceWakeStateRepository
	referenceWake           *SyntheticReferenceWakeConsumer
	state                   State
	permission              PermissionState
	cursor                  string
	cursorOrder             []string
	cursorHistory           map[string]struct{}
	seen                    map[string]seenEvent
	provenance              map[string]Provenance
	replayRepository        ReplayRepository
	replayRevision          uint64
	replayPersistence       string
	replayBlocked           bool
	accepted                int
	duplicates              int
	lastSyncAt              *time.Time
	lastError               string
}

type seenEvent struct {
	digest  string
	receipt EventReceipt
}

// NewManager creates a bounded connector manager around one provider and wake sink.
func NewManager(provider Provider, wakes *agentcontext.WakeCoordinator) (*Manager, error) {
	if provider == nil || wakes == nil {
		return nil, ErrInvalidConnector
	}
	id := strings.TrimSpace(provider.ID())
	name := strings.TrimSpace(provider.DisplayName())
	source := strings.TrimSpace(provider.EventSource())
	if id == "" || len(id) > 80 || name == "" || len(name) > 120 || source == "" || len(source) > 80 {
		return nil, ErrInvalidConnector
	}
	return &Manager{
		provider:          provider,
		wakes:             wakes,
		state:             StateDisconnected,
		permission:        PermissionNotConnected,
		replayPersistence: ReplayPersistenceSessionOnly,
		cursorHistory:     make(map[string]struct{}),
		seen:              make(map[string]seenEvent),
		provenance:        make(map[string]Provenance),
	}, nil
}

// NewManagerWithReplayRepository restores and checkpoints the synthetic
// replay frontier through an injected repository. The backing implementation
// is not implied to be protected or product-qualified.
func NewManagerWithReplayRepository(ctx context.Context, provider Provider, wakes *agentcontext.WakeCoordinator, repository ReplayRepository) (*Manager, error) {
	if ctx == nil || repository == nil {
		return nil, ErrInvalidConnector
	}
	manager, err := NewManager(provider, wakes)
	if err != nil {
		return nil, err
	}
	manager.replayRepository = repository
	if err := manager.loadReplayCheckpoint(ctx, repository); err != nil {
		return nil, err
	}
	return manager, nil
}

// NewSyntheticMailboxManager creates the in-process fake mailbox used for lifecycle acceptance.
func NewSyntheticMailboxManager(wakes *agentcontext.WakeCoordinator) (*Manager, error) {
	if wakes == nil {
		return nil, ErrInvalidConnector
	}
	provider := newSyntheticMailbox()
	manager, err := NewManager(provider, wakes)
	if err != nil {
		return nil, err
	}
	return manager, nil
}

// NewSyntheticMailboxManagerWithReferenceWakeRepository binds the scoped wake
// consumer to an injected repository. A qualified F13 adapter is required for
// restart persistence; this constructor does not create or select a database.
func NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes *agentcontext.WakeCoordinator, repository ReferenceWakeStateRepository) (*Manager, error) {
	if wakes == nil || repository == nil {
		return nil, ErrInvalidConnector
	}
	provider := newSyntheticMailbox()
	manager, err := NewManager(provider, wakes)
	if err != nil {
		return nil, err
	}
	manager.referenceWakeRepository = repository
	return manager, nil
}

// Snapshot returns the current session-only connector status without exposing
// cursor values, event bodies, or credentials.
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

// RefreshStatus rechecks provider permission for a connected session and
// returns a redacted lifecycle snapshot. Permission loss is reflected in the
// snapshot rather than treated as a failed status read.
func (m *Manager) RefreshStatus(ctx context.Context) (Snapshot, error) {
	if m == nil || ctx == nil {
		return Snapshot{}, ErrInvalidConnector
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == StateConnected {
		permission, err := m.provider.CheckPermission(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return m.snapshotLocked(), err
			}
			m.applyPermissionFailure(err)
		} else {
			m.applyPermission(permission)
		}
	}
	if err := ctx.Err(); err != nil {
		return m.snapshotLocked(), err
	}
	return m.snapshotLocked(), nil
}

// Connect explicitly activates the provider and verifies permission before
// marking the synthetic connector ready.
func (m *Manager) Connect(ctx context.Context) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.replayBlocked {
		m.lastError = "replay_checkpoint_conflict"
		return m.snapshotLocked(), ErrReplayRepositoryConflict
	}
	if err := m.provider.Connect(ctx); err != nil {
		m.state = StateUnavailable
		m.permission = PermissionUnknown
		m.lastError = "connect_failed"
		return m.snapshotLocked(), fmt.Errorf("connect synthetic connector: %w", err)
	}
	permission, err := m.provider.CheckPermission(ctx)
	if err != nil {
		m.applyPermissionFailure(err)
		return m.snapshotLocked(), err
	}
	if permission != PermissionGranted {
		m.applyPermission(permission)
		return m.snapshotLocked(), permissionError(permission)
	}
	m.permission = PermissionGranted
	m.state = StateConnected
	m.lastError = ""
	return m.snapshotLocked(), nil
}

// Disconnect disables future syncs while retaining session event provenance.
func (m *Manager) Disconnect(ctx context.Context) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.provider.Disconnect(ctx); err != nil {
		m.state = StateUnavailable
		m.permission = PermissionUnknown
		m.lastError = "disconnect_failed"
		return m.snapshotLocked(), fmt.Errorf("disconnect synthetic connector: %w", err)
	}
	m.state = StateDisconnected
	m.permission = PermissionNotConnected
	m.lastError = ""
	return m.snapshotLocked(), nil
}

// Sync checks permission at use time, imports one bounded page, and records
// replay-safe event references through the wake coordinator.
func (m *Manager) Sync(ctx context.Context) (SyncReceipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := SyncReceipt{Events: []EventReceipt{}}
	if m.replayBlocked {
		m.lastError = "replay_checkpoint_conflict"
		result.Connector = m.snapshotLocked()
		return result, ErrReplayRepositoryConflict
	}
	if m.state != StateConnected {
		m.lastError = "not_connected"
		result.Connector = m.snapshotLocked()
		return result, ErrNotConnected
	}
	permission, err := m.provider.CheckPermission(ctx)
	if err != nil {
		m.applyPermissionFailure(err)
		result.Connector = m.snapshotLocked()
		return result, err
	}
	if permission != PermissionGranted {
		m.applyPermission(permission)
		result.Connector = m.snapshotLocked()
		return result, permissionError(permission)
	}
	page, err := m.provider.Fetch(ctx, m.cursor)
	if err != nil {
		if errors.Is(err, ErrPermissionRequired) || errors.Is(err, ErrPermissionExpired) || errors.Is(err, ErrPermissionRevoked) {
			m.applyPermissionFailure(err)
			m.recordSyncTime()
			result.Connector = m.snapshotLocked()
			return result, err
		}
		m.state = StateUnavailable
		m.lastError = "fetch_failed"
		m.recordSyncTime()
		result.Connector = m.snapshotLocked()
		return result, fmt.Errorf("fetch normalized connector events: %w", err)
	}
	// A provider can revoke access while returning an empty page with a newer
	// high-water cursor. Recheck before validating or committing that cursor;
	// the per-message checks below cannot cover an empty page.
	permission, err = m.provider.CheckPermission(ctx)
	if err != nil {
		m.applyPermissionFailure(err)
		m.recordSyncTime()
		result.Connector = m.snapshotLocked()
		return result, err
	}
	if permission != PermissionGranted {
		m.applyPermission(permission)
		m.recordSyncTime()
		result.Connector = m.snapshotLocked()
		return result, permissionError(permission)
	}
	if page.NextCursor != "" && !validCursor(page.NextCursor) {
		m.lastError = "invalid_cursor"
		m.recordSyncTime()
		result.Connector = m.snapshotLocked()
		return result, ErrInvalidCursor
	}
	if len(page.Messages) > MaxSessionEvents {
		m.lastError = "event_batch_too_large"
		m.recordSyncTime()
		result.Connector = m.snapshotLocked()
		return result, ErrSessionLimit
	}
	page.Messages, err = m.preflightPage(page.Messages)
	if err != nil {
		m.lastError = connectorErrorCode(err)
		m.recordSyncTime()
		result.Connector = m.snapshotLocked()
		return result, err
	}
	newCursors := make(map[string]struct{})
	for _, message := range page.Messages {
		if validCursor(message.Cursor) {
			if _, known := m.cursorHistory[message.Cursor]; !known {
				newCursors[message.Cursor] = struct{}{}
			}
		}
	}
	if page.NextCursor != "" {
		if _, known := m.cursorHistory[page.NextCursor]; !known {
			newCursors[page.NextCursor] = struct{}{}
		}
	}
	if len(m.cursorHistory)+len(newCursors) > MaxSessionEvents*4 {
		m.lastError = "cursor_history_limit"
		m.recordSyncTime()
		result.Connector = m.snapshotLocked()
		return result, ErrCursorHistoryLimit
	}
	var replayBefore replayStateSnapshot
	if m.replayRepository != nil {
		replayBefore = m.captureReplayStateLocked()
	}
	for _, message := range page.Messages {
		permission, err := m.provider.CheckPermission(ctx)
		if err != nil {
			if m.replayRepository != nil {
				m.restoreReplayStateLocked(replayBefore)
				result = SyncReceipt{Events: []EventReceipt{}}
			}
			m.applyPermissionFailure(err)
			m.recordSyncTime()
			result.Connector = m.snapshotLocked()
			return result, err
		}
		if permission != PermissionGranted {
			if m.replayRepository != nil {
				m.restoreReplayStateLocked(replayBefore)
				result = SyncReceipt{Events: []EventReceipt{}}
			}
			m.applyPermission(permission)
			m.recordSyncTime()
			result.Connector = m.snapshotLocked()
			result.Accepted = len(result.Events) - result.Duplicates
			return result, permissionError(permission)
		}
		receipt, accepted, duplicate, err := m.acceptMessage(message)
		if err != nil {
			if m.replayRepository != nil {
				m.restoreReplayStateLocked(replayBefore)
				result = SyncReceipt{Events: []EventReceipt{}}
			}
			m.lastError = connectorErrorCode(err)
			m.recordSyncTime()
			result.Connector = m.snapshotLocked()
			return result, err
		}
		result.Events = append(result.Events, receipt)
		if accepted {
			result.Accepted++
		}
		if duplicate {
			result.Duplicates++
		}
		m.advanceCursor(message.Cursor)
	}
	m.advanceCursor(page.NextCursor)
	if err := m.persistReplayCheckpoint(ctx); err != nil {
		if m.replayRepository != nil {
			m.restoreReplayStateLocked(replayBefore)
		}
		m.lastError = "replay_checkpoint_failed"
		if errors.Is(err, ErrReplayRepositoryConflict) {
			m.state = StateUnavailable
			m.permission = PermissionUnknown
			m.replayBlocked = true
			m.lastError = "replay_checkpoint_conflict"
		}
		m.recordSyncTime()
		result = SyncReceipt{Connector: m.snapshotLocked(), Events: []EventReceipt{}}
		return result, err
	}
	m.lastError = ""
	m.recordSyncTime()
	result.Connector = m.snapshotLocked()
	return result, nil
}

// SyncReferenceOnly queues exact source references without copying message
// text into the wake event. It is available only for the in-process synthetic
// mailbox and remains scoped to this BHG process session.
func (m *Manager) SyncReferenceOnly(ctx context.Context) (SyncReceipt, error) {
	if m == nil || ctx == nil {
		return SyncReceipt{}, ErrInvalidConnector
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	result := SyncReceipt{Mode: "reference_only", Events: []EventReceipt{}}
	if m.state != StateConnected {
		m.lastError = "not_connected"
		result.Connector = m.snapshotLocked()
		return result, ErrNotConnected
	}
	if m.referenceWake == nil {
		var consumer *SyntheticReferenceWakeConsumer
		var err error
		if m.referenceWakeRepository != nil {
			consumer, err = NewSyntheticReferenceWakeConsumerWithRepository(ctx, m.provider, m.wakes, m.referenceWakeRepository)
		} else {
			consumer, err = NewSyntheticReferenceWakeConsumer(m.provider, m.wakes)
		}
		if err != nil {
			m.state = StateUnavailable
			m.permission = PermissionUnknown
			m.lastError = "reference_wake_unavailable"
			result.Connector = m.snapshotLocked()
			return result, err
		}
		m.referenceWake = consumer
	}

	consumerReceipt, err := m.referenceWake.Sync(ctx)
	result = consumerReceipt
	result.Mode = "reference_only"
	m.permission = consumerReceipt.Connector.Permission
	m.state = consumerReceipt.Connector.State
	if err != nil {
		m.lastError = connectorErrorCode(err)
	} else {
		m.lastError = ""
	}
	m.recordSyncTime()
	result.Connector = m.snapshotLocked()
	return result, err
}

// Provenance returns the session-local source reference for one accepted event.
func (m *Manager) Provenance(eventID string) (Provenance, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	provenance, ok := m.provenance[strings.TrimSpace(eventID)]
	return provenance, ok
}

// ValidateSourceReference confirms an exact source binding without returning
// event content. It is used while preparing a separate one-time agent grant.
func (m *Manager) ValidateSourceReference(ctx context.Context, reference SourceReference) error {
	_, err := m.resolveSource(ctx, reference, false)
	return err
}

// ResolveSource rechecks connector permission and resolves content for one
// exact accepted synthetic event. It never performs a provider fetch.
func (m *Manager) ResolveSource(ctx context.Context, reference SourceReference) (SourceContent, error) {
	return m.resolveSource(ctx, reference, true)
}

func (m *Manager) resolveSource(ctx context.Context, reference SourceReference, includeContent bool) (SourceContent, error) {
	if m == nil || ctx == nil {
		return SourceContent{}, ErrSourceReferenceDenied
	}
	if reference.ConnectorID != SyntheticMailboxID || reference.AccountID != SyntheticAccountID || reference.Source != SyntheticEventSource || reference.EventID == "" || len(reference.EventID) > 128 || !validPayloadSHA256(reference.PayloadSHA256) {
		return SourceContent{}, ErrSourceReferenceMismatch
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.provider.ID() != SyntheticMailboxID || m.provider.EventSource() != SyntheticEventSource {
		return SourceContent{}, ErrSourceReferenceDenied
	}
	if m.state != StateConnected {
		m.lastError = "not_connected"
		return SourceContent{}, ErrNotConnected
	}
	permission, err := m.provider.CheckPermission(ctx)
	if err != nil {
		m.applyPermissionFailure(err)
		return SourceContent{}, err
	}
	if permission != PermissionGranted {
		m.applyPermission(permission)
		return SourceContent{}, permissionError(permission)
	}
	provenance, ok := m.provenance[reference.EventID]
	if !ok || provenance.ConnectorID != SyntheticMailboxID || provenance.PayloadSHA != reference.PayloadSHA256 || provenance.EventID != reference.EventID {
		return SourceContent{}, ErrSourceReferenceMismatch
	}
	event, err := m.wakes.EventByID(reference.EventID)
	if err != nil {
		return SourceContent{}, ErrSourceReferenceMismatch
	}
	if event.ID != reference.EventID || event.Source != SyntheticEventSource || event.PayloadHash != reference.PayloadSHA256 || event.PayloadHash != provenance.PayloadSHA || event.ExternalID != provenance.ExternalID || event.ReferenceOnly || event.Subject == "" || event.Body == "" {
		return SourceContent{}, ErrSourceReferenceMismatch
	}
	if !includeContent {
		return SourceContent{}, nil
	}
	return SourceContent{
		ConnectorID:   SyntheticMailboxID,
		AccountID:     SyntheticAccountID,
		Source:        event.Source,
		EventID:       event.ID,
		PayloadSHA256: event.PayloadHash,
		Kind:          event.Kind,
		Subject:       event.Subject,
		Body:          event.Body,
		OccurredAt:    provenance.OccurredAt.UTC(),
		Trust:         event.Trust,
	}, nil
}

func validPayloadSHA256(value string) bool {
	if len(value) != sha256.Size*2 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func (m *Manager) acceptMessage(message Message) (EventReceipt, bool, bool, error) {
	var err error
	message, err = normalizeAndValidateMessage(message)
	if err != nil {
		return EventReceipt{}, false, false, err
	}
	key := replayExternalIDDigest(m.provider.ID(), message.ExternalID)
	source := m.provider.EventSource()
	digest := messageDigest(source, message)
	if previous, ok := m.seen[key]; ok {
		if previous.digest != digest {
			return EventReceipt{}, false, false, ErrReplayConflict
		}
		receipt := previous.receipt
		receipt.Duplicate = true
		m.duplicates++
		return receipt, false, true, nil
	}
	if len(m.seen) >= MaxSessionEvents {
		return EventReceipt{}, false, false, ErrSessionLimit
	}
	input := agentcontext.EventInput{
		Kind:       message.Kind,
		Source:     source,
		ExternalID: message.ExternalID,
		Subject:    message.Subject,
		Body:       message.Body,
	}
	wakeReceipt, err := m.wakes.Receive(input)
	if err != nil {
		return EventReceipt{}, false, false, err
	}
	receipt := EventReceipt{
		EventID:       wakeReceipt.Event.ID,
		PayloadSHA256: wakeReceipt.Event.PayloadHash,
		OccurredAt:    message.OccurredAt.UTC(),
		WakeCount:     len(wakeReceipt.WakeRequests),
		Duplicate:     wakeReceipt.Duplicate,
	}
	m.seen[key] = seenEvent{digest: digest, receipt: receipt}
	m.provenance[receipt.EventID] = Provenance{
		ConnectorID:      m.provider.ID(),
		ExternalID:       message.ExternalID,
		ExternalIDSHA256: key,
		Cursor:           message.Cursor,
		PayloadSHA:       receipt.PayloadSHA256,
		OccurredAt:       message.OccurredAt.UTC(),
		EventID:          receipt.EventID,
	}
	if wakeReceipt.Duplicate {
		m.duplicates++
		return receipt, false, true, nil
	}
	m.accepted++
	return receipt, true, false, nil
}

func (m *Manager) preflightPage(messages []Message) ([]Message, error) {
	normalized := cloneMessages(messages)
	digestsByID := make(map[string]string, len(normalized))
	newIDs := make(map[string]struct{}, len(normalized))
	source := m.provider.EventSource()
	for index := range normalized {
		message, err := normalizeAndValidateMessage(normalized[index])
		if err != nil {
			return nil, err
		}
		normalized[index] = message
		key := replayExternalIDDigest(m.provider.ID(), message.ExternalID)
		digest := messageDigest(source, message)
		if previous, ok := m.seen[key]; ok {
			if previous.digest != digest {
				return nil, ErrReplayConflict
			}
		} else {
			newIDs[key] = struct{}{}
		}
		if previous, ok := digestsByID[key]; ok && previous != digest {
			return nil, ErrReplayConflict
		}
		digestsByID[key] = digest
	}
	if len(m.seen)+len(newIDs) > MaxSessionEvents {
		return nil, ErrSessionLimit
	}
	return normalized, nil
}

func normalizeAndValidateMessage(message Message) (Message, error) {
	message.Kind = strings.TrimSpace(message.Kind)
	message.ExternalID = strings.TrimSpace(message.ExternalID)
	message.Cursor = strings.TrimSpace(message.Cursor)
	message.Subject = strings.TrimSpace(message.Subject)
	if message.Kind == "" || message.ExternalID == "" || len(message.ExternalID) > 200 || !validCursor(message.Cursor) || message.Subject == "" || len(message.Subject) > 512 || message.Body == "" || len(message.Body) > agentcontext.MaxEventBodyBytes || !utf8Valid(message.Subject) || !utf8Valid(message.Body) {
		return Message{}, agentcontext.ErrInvalidEvent
	}
	if message.OccurredAt.IsZero() {
		return Message{}, agentcontext.ErrInvalidEvent
	}
	message.OccurredAt = message.OccurredAt.UTC()
	return message, nil
}

func (m *Manager) advanceCursor(cursor string) {
	cursor = strings.TrimSpace(cursor)
	if !validCursor(cursor) {
		return
	}
	if _, replay := m.cursorHistory[cursor]; replay {
		return
	}
	m.cursorHistory[cursor] = struct{}{}
	m.cursorOrder = append(m.cursorOrder, cursor)
	m.cursor = cursor
}

func (m *Manager) applyPermission(permission PermissionState) {
	m.permission = permission
	switch permission {
	case PermissionGranted:
		m.state = StateConnected
		m.lastError = ""
	case PermissionRequired, PermissionNotConnected:
		m.state = StatePermission
		m.lastError = "permission_required"
	case PermissionExpired:
		m.state = StateExpired
		m.lastError = "permission_expired"
	case PermissionRevoked:
		m.state = StateRevoked
		m.lastError = "permission_revoked"
	default:
		m.state = StateUnavailable
		m.lastError = "permission_unknown"
	}
}

func (m *Manager) applyPermissionFailure(err error) {
	switch {
	case errors.Is(err, ErrPermissionRequired):
		m.applyPermission(PermissionRequired)
	case errors.Is(err, ErrPermissionExpired):
		m.applyPermission(PermissionExpired)
	case errors.Is(err, ErrPermissionRevoked):
		m.applyPermission(PermissionRevoked)
	default:
		m.applyPermission(PermissionUnknown)
		m.lastError = "permission_check_failed"
	}
}

func (m *Manager) snapshotLocked() Snapshot {
	cursorAvailable := m.cursor != ""
	acceptedEvents := m.accepted
	duplicateEvents := m.duplicates
	if m.referenceWake != nil {
		cursorAvailable = cursorAvailable || m.referenceWake.cursor != ""
		acceptedEvents += m.referenceWake.accepted
		duplicateEvents += m.referenceWake.duplicates
	}
	return Snapshot{
		ID:                  m.provider.ID(),
		DisplayName:         m.provider.DisplayName(),
		State:               m.state,
		Permission:          m.permission,
		SessionOnly:         true,
		ReplayPersistence:   m.replayPersistence,
		CredentialsLoaded:   false,
		CursorAvailable:     cursorAvailable,
		AcceptedEventCount:  acceptedEvents,
		DuplicateEventCount: duplicateEvents,
		LastSyncAt:          cloneTime(m.lastSyncAt),
		LastErrorCode:       m.lastError,
	}
}

func (m *Manager) recordSyncTime() {
	now := time.Now().UTC()
	m.lastSyncAt = &now
}

func messageDigest(source string, message Message) string {
	hasher := sha256.New()
	for _, value := range []string{source, message.Kind, message.ExternalID, message.Subject, message.Body, message.OccurredAt.UTC().Format(time.RFC3339Nano)} {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(value)))
		_, _ = hasher.Write(size[:])
		_, _ = hasher.Write([]byte(value))
	}
	return hex.EncodeToString(hasher.Sum(nil))
}

func permissionError(permission PermissionState) error {
	switch permission {
	case PermissionRequired, PermissionNotConnected:
		return ErrPermissionRequired
	case PermissionExpired:
		return ErrPermissionExpired
	case PermissionRevoked:
		return ErrPermissionRevoked
	default:
		return ErrPermissionUnknown
	}
}

func connectorErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrReplayConflict):
		return "replay_conflict"
	case errors.Is(err, ErrSessionLimit):
		return "session_limit"
	case errors.Is(err, ErrInvalidCursor):
		return "invalid_cursor"
	case errors.Is(err, ErrCursorHistoryLimit):
		return "cursor_history_limit"
	case errors.Is(err, agentcontext.ErrInvalidEvent):
		return "invalid_event"
	case errors.Is(err, agentcontext.ErrEventConflict):
		return "event_conflict"
	default:
		return "intake_failed"
	}
}

func validCursor(cursor string) bool {
	if strings.TrimSpace(cursor) != cursor || cursor == "" || len(cursor) > MaxCursorBytes || !utf8.ValidString(cursor) {
		return false
	}
	for _, r := range cursor {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func utf8Valid(value string) bool { return utf8.ValidString(value) }
