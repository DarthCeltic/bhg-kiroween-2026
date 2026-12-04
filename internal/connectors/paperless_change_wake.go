package connectors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const (
	PaperlessChangeWakeKind   = "source.snapshot_comparison.changed"
	PaperlessChangeWakeSource = "local.import"
	paperlessChangeCursor     = "paperless-synthetic-change-page-v1"
)

var (
	ErrPaperlessChangeWakeUnavailable  = errors.New("synthetic Paperless change wake is unavailable")
	ErrPaperlessChangeMalformed        = errors.New("synthetic Paperless change is malformed")
	ErrPaperlessChangeNoSubscribers    = errors.New("no agent is explicitly subscribed to source-change events")
	ErrPaperlessChangeWakeCancellation = errors.New("queued synthetic Paperless wake could not be cancelled")
)

// PaperlessDocumentChange contains only the exact synthetic version transition
// needed to construct a redacted source-change event. It has no title or
// document bytes.
type PaperlessDocumentChange struct {
	DocumentID    string    `json:"document_id"`
	FromVersionID string    `json:"from_version_id"`
	FromSHA256    string    `json:"from_sha256"`
	ToVersionID   string    `json:"to_version_id"`
	ToSHA256      string    `json:"to_sha256"`
	Cursor        string    `json:"cursor"`
	OccurredAt    time.Time `json:"occurred_at"`
}

type PaperlessDocumentChangePage struct {
	Changes    []PaperlessDocumentChange
	NextCursor string
}

// PaperlessChangeSyncReceipt reports only source-change event receipts and
// session connector metadata. It never returns document titles or contents.
type PaperlessChangeSyncReceipt struct {
	Connector             Snapshot       `json:"connector"`
	Mode                  string         `json:"mode"`
	CheckpointPersistence string         `json:"checkpoint_persistence"`
	Accepted              int            `json:"accepted"`
	Duplicates            int            `json:"duplicates"`
	Events                []EventReceipt `json:"events"`
}

// ValidatePaperlessReferenceWakeCheckpoint accepts only the fixed synthetic
// Paperless connector and its opaque digest-derived change IDs. This prevents
// a generic repository from persisting Gmail identifiers, arbitrary event
// text, document passages, or real provider cursor values.
func ValidatePaperlessReferenceWakeCheckpoint(checkpoint ReferenceWakeCheckpoint) error {
	if validateReferenceWakeCheckpoint(checkpoint) != nil || checkpoint.ConnectorID != PaperlessSyntheticID ||
		checkpoint.EventSource != PaperlessSyntheticSource ||
		(checkpoint.Cursor != "" && !validPaperlessChangeCursor(checkpoint.Cursor)) {
		return ErrReferenceWakeRepositoryCorrupt
	}
	for _, cursor := range checkpoint.CursorHistory {
		if !validPaperlessChangeCursor(cursor) {
			return ErrReferenceWakeRepositoryCorrupt
		}
	}
	for _, entry := range checkpoint.Seen {
		if !validPaperlessChangeExternalID(entry.ExternalID) || !validSyntheticWakeEventID(entry.Receipt.EventID) {
			return ErrReferenceWakeRepositoryCorrupt
		}
	}
	for _, entry := range checkpoint.Pending {
		if !validPaperlessChangeExternalID(entry.ExternalID) || entry.Cursor != "paperless-change:v2" {
			return ErrReferenceWakeRepositoryCorrupt
		}
	}
	return nil
}

type paperlessChangeProvider interface {
	ID() string
	DisplayName() string
	EventSource() string
	CheckPermission(context.Context) (PermissionState, error)
	FetchDocumentChanges(context.Context, string) (PaperlessDocumentChangePage, error)
	withPermissionAtDocumentChangeCommit(context.Context, func() error) error
	findDocumentChangeByExternalIDLocked(string) (PaperlessDocumentChange, bool)
}

type paperlessChangeSeen struct {
	digest  string
	receipt EventReceipt
}

// PaperlessChangeWakeConsumer stages exact change references before routing
// them through WakeCoordinator's existing source-change subscription kind.
// Its default repository is volatile and synthetic; F13-qualified product
// persistence is not implied.
type PaperlessChangeWakeConsumer struct {
	mu         sync.Mutex
	provider   paperlessChangeProvider
	wakes      *agentcontext.WakeCoordinator
	repository ReferenceWakeStateRepository
	storeID    string
	revision   uint64
	cursor     string
	cursorHist map[string]struct{}
	seen       map[string]paperlessChangeSeen
	pending    []ReferenceWakePendingReference
	accepted   int
	duplicates int
}

func newPaperlessReferenceWakeMemoryRepository() *memoryReferenceWakeRepository {
	return &memoryReferenceWakeRepository{checkpoint: ReferenceWakeCheckpoint{
		SchemaVersion: ReferenceWakeCheckpointSchemaVersion,
		StoreID:       "synthetic-paperless-reference-wake-session",
		ConnectorID:   PaperlessSyntheticID,
		EventSource:   PaperlessSyntheticSource,
	}}
}

func newPaperlessChangeWakeConsumer(provider paperlessChangeProvider, wakes *agentcontext.WakeCoordinator, repository ReferenceWakeStateRepository) (*PaperlessChangeWakeConsumer, error) {
	return newPaperlessChangeWakeConsumerWithContext(context.Background(), provider, wakes, repository)
}

func newPaperlessChangeWakeConsumerWithContext(ctx context.Context, provider paperlessChangeProvider, wakes *agentcontext.WakeCoordinator, repository ReferenceWakeStateRepository) (*PaperlessChangeWakeConsumer, error) {
	if ctx == nil || provider == nil || provider.ID() != PaperlessSyntheticID || provider.EventSource() != PaperlessSyntheticSource || wakes == nil || repository == nil {
		return nil, ErrPaperlessChangeWakeUnavailable
	}
	consumer := &PaperlessChangeWakeConsumer{
		provider: provider, wakes: wakes, repository: repository,
		cursorHist: make(map[string]struct{}), seen: make(map[string]paperlessChangeSeen),
	}
	if err := consumer.reloadCheckpoint(ctx); err != nil {
		return nil, err
	}
	return consumer, nil
}

// SyncDocumentChanges emits one bounded metadata-only synthetic version
// comparison through the existing subscribed source-change event kind. It is
// not mounted as a real Paperless sync path.
func (pilot *PaperlessPilot) SyncDocumentChanges(ctx context.Context) (PaperlessChangeSyncReceipt, error) {
	if pilot == nil || pilot.manager == nil || pilot.changeWake == nil || ctx == nil {
		return PaperlessChangeSyncReceipt{}, ErrPaperlessChangeWakeUnavailable
	}
	pilot.mu.Lock()
	defer pilot.mu.Unlock()
	if pilot.manager.Snapshot().State != StateConnected {
		result := PaperlessChangeSyncReceipt{
			Mode: "metadata_only_source_change", CheckpointPersistence: pilot.changeWake.persistenceMode(), Events: []EventReceipt{},
		}
		result.Connector = pilot.changeWake.snapshot(ctx)
		return result, pilot.changeWake.cancelQueuedSourceChangeWakes(ErrNotConnected)
	}
	return pilot.changeWake.Sync(ctx)
}

// Sync processes one bounded synthetic page. It checks for an explicit
// source-change subscription before reading the provider, then rechecks
// permission after fetch and at every checkpoint/wake commit boundary.
func (consumer *PaperlessChangeWakeConsumer) Sync(ctx context.Context) (PaperlessChangeSyncReceipt, error) {
	if consumer == nil || consumer.provider == nil || consumer.wakes == nil || consumer.repository == nil || ctx == nil {
		return PaperlessChangeSyncReceipt{}, ErrPaperlessChangeWakeUnavailable
	}
	consumer.mu.Lock()
	defer consumer.mu.Unlock()

	result := PaperlessChangeSyncReceipt{
		Mode: "metadata_only_source_change", CheckpointPersistence: consumer.persistenceMode(), Events: []EventReceipt{},
	}
	if err := consumer.reloadCheckpoint(ctx); err != nil {
		result.Connector = consumer.unavailableSnapshot()
		return result, err
	}
	if !consumer.hasSourceChangeSubscriber() {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrPaperlessChangeNoSubscribers
	}
	permission, err := consumer.provider.CheckPermission(ctx)
	if err != nil {
		result.Connector = consumer.snapshotForPermission(PermissionUnknown)
		return result, consumer.cancelQueuedWakesAfterPermissionCheckFailure(err)
	}
	if permission != PermissionGranted {
		result.Connector = consumer.snapshotForPermission(permission)
		return result, consumer.cancelQueuedWakesAfterPermissionCheckFailure(permissionError(permission))
	}
	if err := consumer.resumePending(ctx, &result); err != nil {
		result.Connector = consumer.snapshot(ctx)
		return result, consumer.cancelQueuedWakesIfPermissionLost(err)
	}

	page, err := consumer.provider.FetchDocumentChanges(ctx, consumer.cursor)
	if err != nil {
		result.Connector = consumer.snapshot(ctx)
		return result, consumer.cancelQueuedWakesIfPermissionLost(err)
	}
	// An empty page can still carry a high-water cursor, so permission is
	// checked again before any page cursor is accepted.
	permission, err = consumer.provider.CheckPermission(ctx)
	if err != nil {
		result.Connector = consumer.snapshotForPermission(PermissionUnknown)
		return result, consumer.cancelQueuedWakesAfterPermissionCheckFailure(err)
	}
	if permission != PermissionGranted {
		result.Connector = consumer.snapshotForPermission(permission)
		return result, consumer.cancelQueuedWakesAfterPermissionCheckFailure(permissionError(permission))
	}
	if len(page.Changes) > MaxSessionEvents {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrSessionLimit
	}
	if page.NextCursor != "" && !validCursor(page.NextCursor) {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrInvalidCursor
	}

	changes := make([]PaperlessDocumentChange, len(page.Changes))
	newChanges := make(map[string]string, len(page.Changes))
	newCursors := make(map[string]struct{})
	for index, raw := range page.Changes {
		change, err := normalizePaperlessDocumentChange(raw)
		if err != nil {
			result.Connector = consumer.snapshot(ctx)
			return result, err
		}
		if err := consumer.providerChangeMatches(ctx, change); err != nil {
			result.Connector = consumer.snapshot(ctx)
			return result, consumer.cancelQueuedWakesIfPermissionLost(err)
		}
		changes[index] = change
		id := paperlessChangeExternalID(change)
		digest := paperlessChangeDigest(change)
		if previous, known := consumer.seen[id]; known && previous.digest != digest {
			result.Connector = consumer.snapshot(ctx)
			return result, ErrReplayConflict
		}
		if previous, known := newChanges[id]; known && previous != digest {
			result.Connector = consumer.snapshot(ctx)
			return result, ErrReplayConflict
		}
		newChanges[id] = digest
		if _, known := consumer.cursorHist[change.Cursor]; !known {
			newCursors[change.Cursor] = struct{}{}
		}
	}
	if len(consumer.seen)+len(consumer.pending)+len(newChanges) > MaxSessionEvents {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrSessionLimit
	}
	if page.NextCursor != "" {
		if _, known := consumer.cursorHist[page.NextCursor]; !known {
			newCursors[page.NextCursor] = struct{}{}
		}
	}
	if len(consumer.cursorHist)+len(newCursors) > MaxSessionEvents*4 {
		result.Connector = consumer.snapshot(ctx)
		return result, ErrCursorHistoryLimit
	}

	for _, change := range changes {
		id := paperlessChangeExternalID(change)
		if previous, known := consumer.seen[id]; known {
			receipt := previous.receipt
			receipt.Duplicate = true
			if err := consumer.commitDuplicate(ctx, change.Cursor); err != nil {
				result.Connector = consumer.snapshot(ctx)
				return result, consumer.cancelQueuedWakesIfPermissionLost(err)
			}
			result.Events = append(result.Events, receipt)
			result.Duplicates++
			continue
		}
		pending := ReferenceWakePendingReference{
			ExternalID: id, Digest: paperlessChangeDigest(change),
			Cursor: change.Cursor, OccurredAt: change.OccurredAt.UTC(),
		}
		if err := consumer.stageAndResolve(ctx, pending, &result); err != nil {
			result.Connector = consumer.snapshot(ctx)
			return result, consumer.cancelQueuedWakesIfPermissionLost(err)
		}
	}
	if page.NextCursor != "" {
		if err := consumer.commitPageCursor(ctx, page.NextCursor); err != nil {
			result.Connector = consumer.snapshot(ctx)
			return result, consumer.cancelQueuedWakesIfPermissionLost(err)
		}
	}
	result.Connector = consumer.snapshot(ctx)
	return result, nil
}

func (consumer *PaperlessChangeWakeConsumer) cancelQueuedWakesAfterPermissionCheckFailure(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return consumer.cancelQueuedSourceChangeWakes(err)
}

func (consumer *PaperlessChangeWakeConsumer) cancelQueuedWakesIfPermissionLost(err error) error {
	if err == nil || (!errors.Is(err, ErrNotConnected) && !errors.Is(err, ErrPermissionRequired) &&
		!errors.Is(err, ErrPermissionExpired) && !errors.Is(err, ErrPermissionRevoked) && !errors.Is(err, ErrPermissionUnknown)) {
		return err
	}
	return consumer.cancelQueuedSourceChangeWakes(err)
}

// cancelQueuedSourceChangeWakes revokes only still-queued wakes whose runtime
// metadata identifies this synthetic Paperless source-change family. Runtime
// projections contain opaque IDs and metadata only, never document content.
func (consumer *PaperlessChangeWakeConsumer) cancelQueuedSourceChangeWakes(cause error) error {
	if consumer == nil || consumer.wakes == nil {
		return fmt.Errorf("%w: wake coordinator is unavailable", ErrPaperlessChangeWakeCancellation)
	}
	snapshot := consumer.wakes.RuntimeSnapshot()
	eventIDs := make(map[string]struct{})
	for _, event := range snapshot.EventMetadata {
		if event.Kind == PaperlessChangeWakeKind && event.Source == PaperlessChangeWakeSource {
			eventIDs[event.ID] = struct{}{}
		}
	}
	var cancelErr error
	for _, wake := range snapshot.WakeReferences {
		if wake.State != agentcontext.WakeStateQueued {
			continue
		}
		if _, ok := eventIDs[wake.EventID]; !ok {
			continue
		}
		if _, err := consumer.wakes.CancelWakeRequest(wake.ID); err == nil {
			continue
		}
		cancelErr = fmt.Errorf("%w: a Paperless source-change wake left the pre-runtime queue", ErrPaperlessChangeWakeCancellation)
	}
	if cancelErr != nil {
		if cause != nil {
			return fmt.Errorf("%w (permission-loss cause: %v)", cancelErr, cause)
		}
		return cancelErr
	}
	return cause
}

func (consumer *PaperlessChangeWakeConsumer) hasSourceChangeSubscriber() bool {
	preview, err := consumer.wakes.PreviewRecipients(PaperlessChangeWakeKind)
	if err != nil {
		return false
	}
	for _, profile := range preview.Profiles {
		if profile.WillMatch {
			return true
		}
	}
	return false
}

func (consumer *PaperlessChangeWakeConsumer) resumePending(ctx context.Context, result *PaperlessChangeSyncReceipt) error {
	pending := append([]ReferenceWakePendingReference(nil), consumer.pending...)
	for _, item := range pending {
		if err := consumer.provider.withPermissionAtDocumentChangeCommit(ctx, func() error {
			return consumer.resolvePendingLocked(ctx, item.ExternalID, result)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (consumer *PaperlessChangeWakeConsumer) stageAndResolve(ctx context.Context, pending ReferenceWakePendingReference, result *PaperlessChangeSyncReceipt) error {
	return consumer.provider.withPermissionAtDocumentChangeCommit(ctx, func() error {
		next := consumer.makeCheckpoint()
		next.Pending = append(next.Pending, pending)
		if err := consumer.commitCheckpoint(ctx, next); err != nil {
			return err
		}
		return consumer.resolvePendingLocked(ctx, pending.ExternalID, result)
	})
}

// resolvePendingLocked is called only while the provider permission lock is
// held. This makes the final synthetic permission check and event commit one
// testable boundary without implying an external provider transaction.
func (consumer *PaperlessChangeWakeConsumer) resolvePendingLocked(ctx context.Context, externalID string, result *PaperlessChangeSyncReceipt) error {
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
	if !consumer.hasSourceChangeSubscriber() {
		return ErrPaperlessChangeNoSubscribers
	}
	change, ok := consumer.provider.findDocumentChangeByExternalIDLocked(externalID)
	if !ok {
		return ErrReferenceWakeRepositoryCorrupt
	}
	change, err := normalizePaperlessDocumentChange(change)
	if err != nil || paperlessChangeDigest(change) != pending.Digest || change.Cursor != pending.Cursor || !change.OccurredAt.Equal(pending.OccurredAt) {
		return ErrReferenceWakeRepositoryCorrupt
	}
	input, err := paperlessChangeEventInput(change)
	if err != nil {
		return err
	}
	wake, err := consumer.wakes.Receive(input)
	if err != nil {
		return err
	}
	if len(wake.WakeRequests) == 0 {
		return ErrPaperlessChangeNoSubscribers
	}
	if wake.Event.Kind != PaperlessChangeWakeKind || wake.Event.Source != PaperlessChangeWakeSource || wake.Event.ExternalID != externalID ||
		wake.Event.Subject != input.Subject || wake.Event.Body != input.Body || wake.Event.ReferenceOnly || wake.Event.ReferencedPayloadSHA256 != "" || wake.Event.Trust != "untrusted_event_content" ||
		!validPayloadSHA256(wake.Event.PayloadHash) {
		return ErrSourceReferenceMismatch
	}
	receipt := EventReceipt{
		EventID: wake.Event.ID, PayloadSHA256: wake.Event.PayloadHash, OccurredAt: change.OccurredAt,
		WakeCount: len(wake.WakeRequests), Duplicate: wake.Duplicate,
	}
	next := consumer.makeCheckpoint()
	next.Pending = append(next.Pending[:index], next.Pending[index+1:]...)
	next.Seen = append(next.Seen, ReferenceWakeCheckpointEntry{ExternalID: externalID, Digest: pending.Digest, Receipt: receipt})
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

func (consumer *PaperlessChangeWakeConsumer) commitDuplicate(ctx context.Context, cursor string) error {
	return consumer.provider.withPermissionAtDocumentChangeCommit(ctx, func() error {
		next := consumer.makeCheckpoint()
		next.Duplicates = boundedReferenceWakeCount(next.Duplicates)
		advanceReferenceWakeCheckpoint(&next, cursor)
		return consumer.commitCheckpoint(ctx, next)
	})
}

func (consumer *PaperlessChangeWakeConsumer) commitPageCursor(ctx context.Context, cursor string) error {
	return consumer.provider.withPermissionAtDocumentChangeCommit(ctx, func() error {
		next := consumer.makeCheckpoint()
		if !advanceReferenceWakeCheckpoint(&next, cursor) {
			return nil
		}
		return consumer.commitCheckpoint(ctx, next)
	})
}

func (consumer *PaperlessChangeWakeConsumer) commitCheckpoint(ctx context.Context, next ReferenceWakeCheckpoint) error {
	next.StoreID = consumer.storeID
	next.Revision = consumer.revision
	next.ConnectorID = PaperlessSyntheticID
	next.EventSource = PaperlessSyntheticSource
	committed, err := consumer.repository.Commit(ctx, consumer.storeID, consumer.revision, next)
	if err != nil {
		return classifyReferenceWakeRepositoryError(err)
	}
	if committed.StoreID != consumer.storeID || committed.Revision != consumer.revision+1 || ValidatePaperlessReferenceWakeCheckpoint(committed) != nil {
		return ErrReferenceWakeRepositoryCorrupt
	}
	consumer.installCheckpoint(committed)
	return nil
}

func (consumer *PaperlessChangeWakeConsumer) reloadCheckpoint(ctx context.Context) error {
	checkpoint, err := consumer.repository.Snapshot(ctx)
	if err != nil {
		return classifyReferenceWakeRepositoryError(err)
	}
	if err := ValidatePaperlessReferenceWakeCheckpoint(checkpoint); err != nil ||
		(consumer.storeID != "" && checkpoint.StoreID != consumer.storeID) {
		return ErrReferenceWakeRepositoryCorrupt
	}
	consumer.installCheckpoint(checkpoint)
	return nil
}

func (consumer *PaperlessChangeWakeConsumer) makeCheckpoint() ReferenceWakeCheckpoint {
	checkpoint := ReferenceWakeCheckpoint{
		SchemaVersion: ReferenceWakeCheckpointSchemaVersion, StoreID: consumer.storeID, Revision: consumer.revision,
		ConnectorID: PaperlessSyntheticID, EventSource: PaperlessSyntheticSource,
		Cursor: consumer.cursor, CursorHistory: make([]string, 0, len(consumer.cursorHist)),
		Seen: make([]ReferenceWakeCheckpointEntry, 0, len(consumer.seen)), Pending: append([]ReferenceWakePendingReference(nil), consumer.pending...),
		Accepted: consumer.accepted, Duplicates: consumer.duplicates,
	}
	for cursor := range consumer.cursorHist {
		checkpoint.CursorHistory = append(checkpoint.CursorHistory, cursor)
	}
	sort.Strings(checkpoint.CursorHistory)
	for externalID, entry := range consumer.seen {
		checkpoint.Seen = append(checkpoint.Seen, ReferenceWakeCheckpointEntry{ExternalID: externalID, Digest: entry.digest, Receipt: entry.receipt})
	}
	sort.Slice(checkpoint.Seen, func(left, right int) bool {
		return checkpoint.Seen[left].ExternalID < checkpoint.Seen[right].ExternalID
	})
	return checkpoint
}

func (consumer *PaperlessChangeWakeConsumer) installCheckpoint(checkpoint ReferenceWakeCheckpoint) {
	consumer.storeID = checkpoint.StoreID
	consumer.revision = checkpoint.Revision
	consumer.cursor = checkpoint.Cursor
	consumer.cursorHist = make(map[string]struct{}, len(checkpoint.CursorHistory))
	for _, cursor := range checkpoint.CursorHistory {
		consumer.cursorHist[cursor] = struct{}{}
	}
	consumer.seen = make(map[string]paperlessChangeSeen, len(checkpoint.Seen))
	for _, entry := range checkpoint.Seen {
		consumer.seen[entry.ExternalID] = paperlessChangeSeen{digest: entry.Digest, receipt: entry.Receipt}
	}
	consumer.pending = append([]ReferenceWakePendingReference(nil), checkpoint.Pending...)
	consumer.accepted = checkpoint.Accepted
	consumer.duplicates = checkpoint.Duplicates
}

func (consumer *PaperlessChangeWakeConsumer) providerChangeMatches(ctx context.Context, change PaperlessDocumentChange) error {
	return consumer.provider.withPermissionAtDocumentChangeCommit(ctx, func() error {
		stored, ok := consumer.provider.findDocumentChangeByExternalIDLocked(paperlessChangeExternalID(change))
		if !ok {
			return ErrPaperlessChangeMalformed
		}
		stored, err := normalizePaperlessDocumentChange(stored)
		if err != nil || paperlessChangeDigest(stored) != paperlessChangeDigest(change) {
			return ErrPaperlessChangeMalformed
		}
		return nil
	})
}

func (consumer *PaperlessChangeWakeConsumer) snapshot(ctx context.Context) Snapshot {
	permission, err := consumer.provider.CheckPermission(ctx)
	if err != nil {
		permission = PermissionUnknown
	}
	return consumer.snapshotForPermission(permission)
}

func (consumer *PaperlessChangeWakeConsumer) persistenceMode() string {
	if consumer == nil || consumer.repository == nil {
		return "unavailable"
	}
	if reporter, ok := consumer.repository.(ReferenceWakePersistenceReporter); ok {
		mode := reporter.ReferenceWakePersistenceMode()
		if mode != "" {
			return mode
		}
	}
	return "unspecified"
}

func validPaperlessChangeExternalID(value string) bool {
	const prefix = "paperless-change:"
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	return validPayloadSHA256(strings.TrimPrefix(value, prefix))
}

func validPaperlessChangeCursor(value string) bool {
	return value == paperlessChangeCursor || value == "paperless-change:v2"
}

func validSyntheticWakeEventID(value string) bool {
	const prefix = "evt_"
	if len(value) != len(prefix)+16*2 || !strings.HasPrefix(value, prefix) {
		return false
	}
	decoded, err := hex.DecodeString(strings.TrimPrefix(value, prefix))
	return err == nil && len(decoded) == 16 && strings.ToLower(value) == value
}

func (consumer *PaperlessChangeWakeConsumer) snapshotForPermission(permission PermissionState) Snapshot {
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
		ID: PaperlessSyntheticID, DisplayName: "Synthetic Paperless-ngx fixture", State: state, Permission: permission,
		SessionOnly: true, CredentialsLoaded: false, CursorAvailable: consumer.cursor != "",
		AcceptedEventCount: consumer.accepted, DuplicateEventCount: consumer.duplicates,
	}
}

func (consumer *PaperlessChangeWakeConsumer) unavailableSnapshot() Snapshot {
	snapshot := consumer.snapshotForPermission(PermissionUnknown)
	snapshot.CursorAvailable = false
	snapshot.AcceptedEventCount = 0
	snapshot.DuplicateEventCount = 0
	return snapshot
}

type paperlessChangeEventMetadata struct {
	SchemaVersion int    `json:"schema_version"`
	ConnectorID   string `json:"connector_id"`
	DocumentID    string `json:"document_id"`
	FromVersionID string `json:"from_version_id"`
	FromSHA256    string `json:"from_sha256"`
	ToVersionID   string `json:"to_version_id"`
	ToSHA256      string `json:"to_sha256"`
}

func paperlessChangeEventInput(change PaperlessDocumentChange) (agentcontext.EventInput, error) {
	metadata := paperlessChangeEventMetadata{
		SchemaVersion: 1, ConnectorID: PaperlessSyntheticID, DocumentID: change.DocumentID,
		FromVersionID: change.FromVersionID, FromSHA256: change.FromSHA256,
		ToVersionID: change.ToVersionID, ToSHA256: change.ToSHA256,
	}
	body, err := json.Marshal(metadata)
	if err != nil {
		return agentcontext.EventInput{}, fmt.Errorf("encode synthetic Paperless change reference: %w", err)
	}
	return agentcontext.EventInput{
		Kind: PaperlessChangeWakeKind, Source: PaperlessChangeWakeSource,
		ExternalID: paperlessChangeExternalID(change),
		Subject:    "A synthetic Paperless document version changed", Body: string(body),
	}, nil
}

func normalizePaperlessDocumentChange(change PaperlessDocumentChange) (PaperlessDocumentChange, error) {
	change.DocumentID = strings.TrimSpace(change.DocumentID)
	change.FromVersionID = strings.TrimSpace(change.FromVersionID)
	change.ToVersionID = strings.TrimSpace(change.ToVersionID)
	change.Cursor = strings.TrimSpace(change.Cursor)
	change.FromSHA256 = strings.ToLower(strings.TrimSpace(change.FromSHA256))
	change.ToSHA256 = strings.ToLower(strings.TrimSpace(change.ToSHA256))
	change.OccurredAt = change.OccurredAt.UTC()
	if !validCheckpointString(change.DocumentID, 128) || !validCheckpointString(change.FromVersionID, 128) ||
		!validCheckpointString(change.ToVersionID, 128) || change.FromVersionID == change.ToVersionID ||
		!validPayloadSHA256(change.FromSHA256) || !validPayloadSHA256(change.ToSHA256) || change.FromSHA256 == change.ToSHA256 ||
		!validCursor(change.Cursor) || change.OccurredAt.IsZero() {
		return PaperlessDocumentChange{}, ErrPaperlessChangeMalformed
	}
	return change, nil
}

func paperlessChangeExternalID(change PaperlessDocumentChange) string {
	material := change.DocumentID + "\n" + change.FromVersionID + "\n" + change.ToVersionID
	digest := sha256.Sum256([]byte(material))
	return "paperless-change:" + hex.EncodeToString(digest[:])
}

// paperlessChangeDigest is the digest of the canonical version-transition
// metadata, not of document content. It binds the pending reference to both
// exact source-version digests without copying either source's bytes.
func paperlessChangeDigest(change PaperlessDocumentChange) string {
	metadata := paperlessChangeEventMetadata{
		SchemaVersion: 1, ConnectorID: PaperlessSyntheticID, DocumentID: change.DocumentID,
		FromVersionID: change.FromVersionID, FromSHA256: change.FromSHA256,
		ToVersionID: change.ToVersionID, ToSHA256: change.ToSHA256,
	}
	encoded, _ := json.Marshal(metadata)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func (provider *syntheticPaperlessProvider) FetchDocumentChanges(ctx context.Context, cursor string) (PaperlessDocumentChangePage, error) {
	if provider == nil || ctx == nil {
		return PaperlessDocumentChangePage{}, ErrPaperlessChangeWakeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return PaperlessDocumentChangePage{}, err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if !provider.connected {
		return PaperlessDocumentChangePage{}, ErrNotConnected
	}
	if provider.permission != PermissionGranted {
		return PaperlessDocumentChangePage{}, permissionError(provider.permission)
	}
	if cursor == paperlessChangeCursor {
		return PaperlessDocumentChangePage{Changes: []PaperlessDocumentChange{}, NextCursor: cursor}, nil
	}
	if cursor != "" && !validPaperlessChangeCursor(cursor) {
		return PaperlessDocumentChangePage{}, ErrInvalidCursor
	}
	changes := provider.documentChangesLocked()
	return PaperlessDocumentChangePage{Changes: changes, NextCursor: paperlessChangeCursor}, nil
}

func (provider *syntheticPaperlessProvider) documentChangesLocked() []PaperlessDocumentChange {
	documents := make([]paperlessDocument, 0, len(provider.documents))
	for _, document := range provider.documents {
		documents = append(documents, document)
	}
	sort.Slice(documents, func(left, right int) bool { return documents[left].ID < documents[right].ID })
	changes := make([]PaperlessDocumentChange, 0)
	for _, document := range documents {
		for index := 1; index < len(document.Versions); index++ {
			before := document.Versions[index-1].summary
			current := document.Versions[index].summary
			if !current.Changed {
				continue
			}
			changes = append(changes, PaperlessDocumentChange{
				DocumentID: document.ID, FromVersionID: before.VersionID, FromSHA256: before.SourceSHA256,
				ToVersionID: current.VersionID, ToSHA256: current.SourceSHA256,
				Cursor:     "paperless-change:" + current.VersionID,
				OccurredAt: time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC),
			})
		}
	}
	return changes
}

// withPermissionAtDocumentChangeCommit is the fake provider's linearized
// permission/receipt boundary. It is deliberately not an external account
// permission implementation.
func (provider *syntheticPaperlessProvider) withPermissionAtDocumentChangeCommit(ctx context.Context, commit func() error) error {
	if provider == nil || ctx == nil || commit == nil {
		return ErrPaperlessChangeWakeUnavailable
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

// findDocumentChangeByExternalIDLocked requires the fake provider state lock.
func (provider *syntheticPaperlessProvider) findDocumentChangeByExternalIDLocked(externalID string) (PaperlessDocumentChange, bool) {
	for _, change := range provider.documentChangesLocked() {
		if paperlessChangeExternalID(change) == externalID {
			return change, true
		}
	}
	return PaperlessDocumentChange{}, false
}
