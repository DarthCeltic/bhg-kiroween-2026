package connectors

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

var ErrReferenceWakeUnavailable = errors.New("synthetic reference wake consumer is unavailable")

// SyntheticReferenceWakeConsumer demonstrates cursor-driven, reference-only
// wake delivery with the deterministic mailbox fixture. Its default state is
// process-local; restart recovery requires an injected qualified repository.
type SyntheticReferenceWakeConsumer struct {
	mu            sync.Mutex
	provider      referenceWakeCommitProvider
	wakes         *agentcontext.WakeCoordinator
	repository    ReferenceWakeStateRepository
	connectorID   string
	eventSource   string
	storeID       string
	revision      uint64
	cursor        string
	cursorHistory map[string]struct{}
	seen          map[string]referenceWakeSeen
	pending       []ReferenceWakePendingReference
	accepted      int
	duplicates    int
}

type referenceWakeCommitProvider interface {
	Provider
	withPermissionAtCommit(context.Context, func() error) error
}

type referenceWakeSeen struct {
	digest  string
	receipt EventReceipt
}

// NewSyntheticReferenceWakeConsumer accepts only BHG's deterministic
// synthetic mailbox and BHG's session-memory wake coordinator. It uses a new
// volatile repository and therefore does not persist state across consumers.
func NewSyntheticReferenceWakeConsumer(provider Provider, wakes *agentcontext.WakeCoordinator) (*SyntheticReferenceWakeConsumer, error) {
	return NewSyntheticReferenceWakeConsumerWithRepository(context.Background(), provider, wakes, newMemoryReferenceWakeRepository())
}

// NewSyntheticReferenceWakeConsumerWithRepository binds the synthetic
// consumer to one injected cursor/dedup repository. A later consumer can reopen
// the same repository and resume exact event receipts; production use still
// requires an F13-qualified adapter.
func NewSyntheticReferenceWakeConsumerWithRepository(ctx context.Context, provider Provider, wakes *agentcontext.WakeCoordinator, repository ReferenceWakeStateRepository) (*SyntheticReferenceWakeConsumer, error) {
	committer, ok := provider.(referenceWakeCommitProvider)
	if ctx == nil || !ok || committer.ID() != SyntheticMailboxID || committer.EventSource() != SyntheticEventSource || wakes == nil || repository == nil {
		return nil, ErrReferenceWakeUnavailable
	}
	consumer := &SyntheticReferenceWakeConsumer{
		provider:      committer,
		wakes:         wakes,
		repository:    repository,
		connectorID:   committer.ID(),
		eventSource:   committer.EventSource(),
		cursorHistory: make(map[string]struct{}),
		seen:          make(map[string]referenceWakeSeen),
	}
	if err := consumer.reloadCheckpoint(ctx); err != nil {
		return nil, err
	}
	return consumer, nil
}

// Sync fetches one bounded fixture page. A pending reference is checkpointed
// before calling the wake sink. If the receipt write then fails, replaying the
// same reference is safe because the wake coordinator deduplicates its exact
// source and digest.
func (consumer *SyntheticReferenceWakeConsumer) Sync(ctx context.Context) (SyncReceipt, error) {
	if consumer == nil || consumer.provider == nil || consumer.wakes == nil || consumer.repository == nil || ctx == nil {
		return SyncReceipt{}, ErrReferenceWakeUnavailable
	}
	consumer.mu.Lock()
	defer consumer.mu.Unlock()
	result := SyncReceipt{Events: []EventReceipt{}}
	if err := consumer.reloadCheckpoint(ctx); err != nil {
		result.Connector = consumer.unavailableSnapshot()
		return result, err
	}
	permission, err := consumer.provider.CheckPermission(ctx)
	if err != nil {
		result.Connector = consumer.snapshotForPermission(PermissionUnknown)
		return result, err
	}
	if permission != PermissionGranted {
		result.Connector = consumer.snapshotForPermission(permission)
		return result, permissionError(permission)
	}
	if err := consumer.resumePending(ctx, &result); err != nil {
		result.Connector = consumer.snapshot(ctx)
		return result, err
	}
	page, err := consumer.provider.Fetch(ctx, consumer.cursor)
	if err != nil {
		result.Connector = consumer.snapshot(ctx)
		return result, err
	}
	if len(page.Messages) > MaxSessionEvents {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrSessionLimit
	}
	if page.NextCursor != "" && !validCursor(page.NextCursor) {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrInvalidCursor
	}
	for _, message := range page.Messages {
		if err := validateReferenceWakeMessage(message); err != nil {
			result.Connector = consumer.snapshot(ctx)
			return result, err
		}
	}
	newCursors := make(map[string]struct{})
	newReferences := make(map[string]string)
	for _, message := range page.Messages {
		digest := messageDigest(consumer.provider.EventSource(), message)
		if _, known := consumer.cursorHistory[message.Cursor]; !known {
			newCursors[message.Cursor] = struct{}{}
		}
		if previous, known := consumer.seen[message.ExternalID]; known {
			if previous.digest != digest {
				result.Connector = consumer.snapshot(ctx)
				return result, ErrReplayConflict
			}
		}
		if previous, known := newReferences[message.ExternalID]; known {
			if previous != digest {
				result.Connector = consumer.snapshot(ctx)
				return result, ErrReplayConflict
			}
		} else {
			newReferences[message.ExternalID] = digest
		}
	}
	if len(consumer.seen)+len(consumer.pending)+len(newReferences) > MaxSessionEvents {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrSessionLimit
	}
	if page.NextCursor != "" {
		if _, known := consumer.cursorHistory[page.NextCursor]; !known {
			newCursors[page.NextCursor] = struct{}{}
		}
	}
	if len(consumer.cursorHistory)+len(newCursors) > MaxSessionEvents*4 {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrCursorHistoryLimit
	}

	for _, message := range page.Messages {
		digest := messageDigest(consumer.provider.EventSource(), message)
		if previous, known := consumer.seen[message.ExternalID]; known {
			receipt := previous.receipt
			receipt.Duplicate = true
			if err := consumer.commitDuplicate(ctx, message.Cursor); err != nil {
				result.Connector = consumer.snapshot(ctx)
				return result, err
			}
			result.Events = append(result.Events, receipt)
			result.Duplicates++
			continue
		}
		pending := ReferenceWakePendingReference{
			ExternalID: message.ExternalID,
			Digest:     digest,
			Cursor:     message.Cursor,
			OccurredAt: message.OccurredAt.UTC(),
		}
		if err := consumer.stageAndResolve(ctx, pending, &result); err != nil {
			result.Connector = consumer.snapshot(ctx)
			return result, err
		}
	}
	if page.NextCursor != "" {
		if err := consumer.commitPageCursor(ctx, page.NextCursor); err != nil {
			result.Connector = consumer.snapshot(ctx)
			return result, err
		}
	}
	result.Connector = consumer.snapshot(ctx)
	return result, nil
}

func (consumer *SyntheticReferenceWakeConsumer) resumePending(ctx context.Context, result *SyncReceipt) error {
	pending := append([]ReferenceWakePendingReference(nil), consumer.pending...)
	for _, item := range pending {
		err := consumer.provider.withPermissionAtCommit(ctx, func() error {
			return consumer.resolvePendingLocked(ctx, item.ExternalID, result)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (consumer *SyntheticReferenceWakeConsumer) stageAndResolve(ctx context.Context, pending ReferenceWakePendingReference, result *SyncReceipt) error {
	return consumer.provider.withPermissionAtCommit(ctx, func() error {
		next := consumer.makeCheckpoint()
		next.Pending = append(next.Pending, pending)
		if err := consumer.commitCheckpoint(ctx, next); err != nil {
			return err
		}
		return consumer.resolvePendingLocked(ctx, pending.ExternalID, result)
	})
}

func (consumer *SyntheticReferenceWakeConsumer) resolvePendingLocked(ctx context.Context, externalID string, result *SyncReceipt) error {
	var pending ReferenceWakePendingReference
	index := -1
	for candidate, entry := range consumer.pending {
		if entry.ExternalID == externalID {
			pending = entry
			index = candidate
			break
		}
	}
	if index < 0 {
		return ErrReferenceWakeRepositoryCorrupt
	}
	wake, err := consumer.wakes.ReceiveSourceReference(agentcontext.SourceReferenceInput{
		SourceRef: pending.ExternalID, SourceSHA256: pending.Digest,
	})
	if err != nil {
		return err
	}
	if !wake.Event.ReferenceOnly || wake.Event.Body != "" || wake.Event.Kind != SyntheticEventKind ||
		wake.Event.Source != "gmail.connector" || wake.Event.ExternalID != pending.ExternalID ||
		wake.Event.ReferencedPayloadSHA256 != pending.Digest || !validPayloadSHA256(wake.Event.PayloadHash) {
		return ErrSourceReferenceMismatch
	}
	receipt := EventReceipt{
		EventID: wake.Event.ID, PayloadSHA256: wake.Event.PayloadHash,
		OccurredAt: pending.OccurredAt.UTC(), WakeCount: len(wake.WakeRequests), Duplicate: wake.Duplicate,
	}
	next := consumer.makeCheckpoint()
	next.Pending = append(next.Pending[:index], next.Pending[index+1:]...)
	next.Seen = append(next.Seen, ReferenceWakeCheckpointEntry{
		ExternalID: pending.ExternalID, Digest: pending.Digest, Receipt: receipt,
	})
	if wake.Duplicate {
		next.Duplicates = boundedReferenceWakeCount(next.Duplicates)
	} else {
		next.Accepted = boundedReferenceWakeCount(next.Accepted)
	}
	advanceReferenceWakeCheckpoint(&next, pending.Cursor)
	if err := consumer.commitCheckpoint(ctx, next); err != nil {
		return err
	}
	result.Events = append(result.Events, receipt)
	if receipt.Duplicate {
		result.Duplicates++
	} else {
		result.Accepted++
	}
	return nil
}

func (consumer *SyntheticReferenceWakeConsumer) commitDuplicate(ctx context.Context, cursor string) error {
	return consumer.provider.withPermissionAtCommit(ctx, func() error {
		next := consumer.makeCheckpoint()
		next.Duplicates = boundedReferenceWakeCount(next.Duplicates)
		advanceReferenceWakeCheckpoint(&next, cursor)
		return consumer.commitCheckpoint(ctx, next)
	})
}

func (consumer *SyntheticReferenceWakeConsumer) commitPageCursor(ctx context.Context, cursor string) error {
	return consumer.provider.withPermissionAtCommit(ctx, func() error {
		next := consumer.makeCheckpoint()
		if !advanceReferenceWakeCheckpoint(&next, cursor) {
			return nil
		}
		return consumer.commitCheckpoint(ctx, next)
	})
}

func (consumer *SyntheticReferenceWakeConsumer) commitCheckpoint(ctx context.Context, next ReferenceWakeCheckpoint) error {
	next.StoreID = consumer.storeID
	next.Revision = consumer.revision
	next.ConnectorID = consumer.connectorID
	next.EventSource = consumer.eventSource
	committed, err := consumer.repository.Commit(ctx, consumer.storeID, consumer.revision, next)
	if err != nil {
		return classifyReferenceWakeRepositoryError(err)
	}
	if committed.StoreID != consumer.storeID || committed.Revision != consumer.revision+1 || validateReferenceWakeCheckpoint(committed) != nil {
		return ErrReferenceWakeRepositoryCorrupt
	}
	consumer.installCheckpoint(committed)
	return nil
}

func (consumer *SyntheticReferenceWakeConsumer) reloadCheckpoint(ctx context.Context) error {
	checkpoint, err := consumer.repository.Snapshot(ctx)
	if err != nil {
		return classifyReferenceWakeRepositoryError(err)
	}
	if err := validateReferenceWakeCheckpoint(checkpoint); err != nil {
		return ErrReferenceWakeRepositoryCorrupt
	}
	if checkpoint.ConnectorID != consumer.connectorID || checkpoint.EventSource != consumer.eventSource {
		return ErrReferenceWakeRepositoryCorrupt
	}
	if consumer.storeID != "" && checkpoint.StoreID != consumer.storeID {
		return ErrReferenceWakeRepositoryCorrupt
	}
	consumer.installCheckpoint(checkpoint)
	return nil
}

func (consumer *SyntheticReferenceWakeConsumer) makeCheckpoint() ReferenceWakeCheckpoint {
	checkpoint := ReferenceWakeCheckpoint{
		SchemaVersion: ReferenceWakeCheckpointSchemaVersion,
		StoreID:       consumer.storeID, Revision: consumer.revision,
		ConnectorID: consumer.connectorID, EventSource: consumer.eventSource,
		Cursor: consumer.cursor, CursorHistory: make([]string, 0, len(consumer.cursorHistory)),
		Seen:     make([]ReferenceWakeCheckpointEntry, 0, len(consumer.seen)),
		Pending:  append([]ReferenceWakePendingReference(nil), consumer.pending...),
		Accepted: consumer.accepted, Duplicates: consumer.duplicates,
	}
	for cursor := range consumer.cursorHistory {
		checkpoint.CursorHistory = append(checkpoint.CursorHistory, cursor)
	}
	sort.Strings(checkpoint.CursorHistory)
	for externalID, entry := range consumer.seen {
		checkpoint.Seen = append(checkpoint.Seen, ReferenceWakeCheckpointEntry{
			ExternalID: externalID, Digest: entry.digest, Receipt: entry.receipt,
		})
	}
	sort.Slice(checkpoint.Seen, func(left, right int) bool {
		return checkpoint.Seen[left].ExternalID < checkpoint.Seen[right].ExternalID
	})
	return checkpoint
}

func (consumer *SyntheticReferenceWakeConsumer) installCheckpoint(checkpoint ReferenceWakeCheckpoint) {
	consumer.storeID = checkpoint.StoreID
	consumer.revision = checkpoint.Revision
	consumer.cursor = checkpoint.Cursor
	consumer.cursorHistory = make(map[string]struct{}, len(checkpoint.CursorHistory))
	for _, cursor := range checkpoint.CursorHistory {
		consumer.cursorHistory[cursor] = struct{}{}
	}
	consumer.seen = make(map[string]referenceWakeSeen, len(checkpoint.Seen))
	for _, entry := range checkpoint.Seen {
		consumer.seen[entry.ExternalID] = referenceWakeSeen{digest: entry.Digest, receipt: entry.Receipt}
	}
	consumer.pending = append([]ReferenceWakePendingReference(nil), checkpoint.Pending...)
	consumer.accepted = checkpoint.Accepted
	consumer.duplicates = checkpoint.Duplicates
}

func advanceReferenceWakeCheckpoint(checkpoint *ReferenceWakeCheckpoint, cursor string) bool {
	if checkpoint == nil || !validCursor(cursor) {
		return false
	}
	for _, existing := range checkpoint.CursorHistory {
		if existing == cursor {
			return false
		}
	}
	checkpoint.CursorHistory = append(checkpoint.CursorHistory, cursor)
	checkpoint.Cursor = cursor
	return true
}

func boundedReferenceWakeCount(value int) int {
	if value < MaxSessionEvents*4 {
		return value + 1
	}
	return value
}

func (consumer *SyntheticReferenceWakeConsumer) snapshot(ctx context.Context) Snapshot {
	permission, err := consumer.provider.CheckPermission(ctx)
	if err != nil {
		permission = PermissionUnknown
	}
	return consumer.snapshotForPermission(permission)
}

func (consumer *SyntheticReferenceWakeConsumer) snapshotForPermission(permission PermissionState) Snapshot {
	state := StateUnavailable
	switch permission {
	case PermissionGranted:
		state = StateConnected
	case PermissionNotConnected:
		state = StateDisconnected
	case PermissionRequired:
		state = StatePermission
	case PermissionExpired:
		state = StateExpired
	case PermissionRevoked:
		state = StateRevoked
	}
	return Snapshot{
		ID: consumer.provider.ID(), DisplayName: consumer.provider.DisplayName(), State: state,
		Permission: permission, SessionOnly: true, CredentialsLoaded: false,
		CursorAvailable: consumer.cursor != "", AcceptedEventCount: consumer.accepted, DuplicateEventCount: consumer.duplicates,
	}
}

func (consumer *SyntheticReferenceWakeConsumer) unavailableSnapshot() Snapshot {
	snapshot := consumer.snapshotForPermission(PermissionUnknown)
	snapshot.CursorAvailable = false
	snapshot.AcceptedEventCount = 0
	snapshot.DuplicateEventCount = 0
	return snapshot
}

func validateReferenceWakeMessage(message Message) error {
	if message.Kind != SyntheticEventKind || message.ExternalID == "" || len(message.ExternalID) > 128 || message.ExternalID != strings.TrimSpace(message.ExternalID) ||
		!validCursor(message.Cursor) || message.Subject == "" || len(message.Subject) > 512 || message.Body == "" ||
		len(message.Body) > agentcontext.MaxEventBodyBytes || !utf8Valid(message.Subject) || !utf8Valid(message.Body) || message.OccurredAt.IsZero() {
		return agentcontext.ErrInvalidEvent
	}
	return nil
}

// withPermissionAtCommit is available only on the deterministic synthetic
// fixture. Holding its state lock across the callback makes the final
// permission decision and local reference commit one boundary in tests.
func (provider *syntheticMailbox) withPermissionAtCommit(ctx context.Context, commit func() error) error {
	if provider == nil || ctx == nil || commit == nil {
		return ErrReferenceWakeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if !provider.connected {
		return ErrNotConnected
	}
	if provider.permission != PermissionGranted {
		return permissionError(provider.permission)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return commit()
}
