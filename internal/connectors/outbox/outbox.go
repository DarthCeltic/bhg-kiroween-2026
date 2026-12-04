package outbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const (
	// KindWatchSourceChanged is the only accepted event kind.
	KindWatchSourceChanged = agentcontext.EventKindWatchSourceChanged
	// SourceLocalWatch marks these local reference-only events.
	SourceLocalWatch = agentcontext.EventSourceLocalWatch
	// MaxDeliveryBatch bounds one replay operation.
	MaxDeliveryBatch = 128
)

var (
	ErrInvalidEvent             = errors.New("reference-only Watch event is invalid")
	ErrEventConflict            = errors.New("outbox event ID is bound to different content or grant")
	ErrGrantDenied              = errors.New("Watch wake grant is not active for this exact event")
	ErrGrantExpired             = errors.New("Watch wake grant has expired")
	ErrGrantRevoked             = errors.New("Watch wake grant was revoked")
	ErrRepositoryCorrupt        = errors.New("outbox repository record is malformed or contradictory")
	ErrRepositoryUnavailable    = errors.New("outbox repository is unavailable")
	ErrGrantVerifierUnavailable = errors.New("outbox grant verifier is unavailable")
	ErrWakeSinkUnavailable      = errors.New("reference-only wake sink is unavailable")
	ErrInvalidReceipt           = errors.New("wake sink returned an invalid receipt")
	ErrInvalidBatchLimit        = errors.New("outbox delivery batch limit is invalid")
)

type Status string

const (
	StatusPending   Status = "pending"
	StatusDelivered Status = "delivered"
)

// WatchChange is the only accepted event input. It contains opaque IDs and
// exact digests, never source text, filenames, quotes, or provider bodies.
type WatchChange struct {
	WatchID           string `json:"watch_id"`
	BaselineVersionID string `json:"baseline_version_id"`
	BaselineSourceID  string `json:"baseline_source_id"`
	BaselineSHA256    string `json:"baseline_sha256"`
	CurrentVersionID  string `json:"current_version_id"`
	CurrentSourceID   string `json:"current_source_id"`
	CurrentSHA256     string `json:"current_sha256"`
}

// Event is a durable outbox record. Its shape intentionally has no event body
// or subject field; product repositories must persist only these references.
type Event struct {
	EventID           string      `json:"event_id"`
	Kind              string      `json:"kind"`
	Source            string      `json:"source"`
	Change            WatchChange `json:"reference"`
	GrantID           string      `json:"grant_id"`
	ContentSHA256     string      `json:"content_sha256"`
	Status            Status      `json:"status"`
	WakeEventID       string      `json:"wake_event_id,omitempty"`
	WakePayloadSHA256 string      `json:"wake_payload_sha256,omitempty"`
	WakeDuplicate     bool        `json:"wake_duplicate,omitempty"`
	CreatedAt         time.Time   `json:"created_at"`
	DeliveredAt       *time.Time  `json:"delivered_at,omitempty"`
}

// Repository is the storage contract for the outbox. Enqueue must atomically
// insert by EventID, return an exact duplicate when content and GrantID match,
// and return ErrEventConflict for any differing digest or grant. Pending must
// return stable, cloned records. MarkDelivered must compare EventID and digest
// and be idempotent only for an identical receipt. A product adapter has not
// yet been qualified for F13 protected storage.
type Repository interface {
	Enqueue(context.Context, Event) (stored Event, duplicate bool, err error)
	Pending(context.Context, int) ([]Event, error)
	MarkDelivered(context.Context, string, string, WakeDelivery, time.Time) (Event, error)
}

// GrantVerifier must verify an active, unexpired, unrevoked grant bound to the
// exact event ID and content digest, then serialize revocation against the
// supplied operation. It must invoke operation at most once and only while the
// grant remains valid. Product verification is not wired here.
type GrantVerifier interface {
	WithActiveWatchWakeGrant(context.Context, string, string, string, func() error) error
}

// WakeDelivery is the minimal, redacted receipt returned by a local wake sink.
type WakeDelivery struct {
	WakeEventID       string
	WakePayloadSHA256 string
	Duplicate         bool
}

// WakeSink accepts only a typed Watch reference and a stable outbox identity.
// It must return the same wake identity for the same event ID and digest after
// its own restart, and reject the same event ID with a different digest.
type WakeSink interface {
	DeliverWatchChange(context.Context, string, string, WatchChange) (WakeDelivery, error)
}

// DeliveryResult reports only identifiers and queue replay state.
type DeliveryResult struct {
	OutboxEventID string `json:"outbox_event_id"`
	WakeEventID   string `json:"wake_event_id"`
	Duplicate     bool   `json:"duplicate"`
}

// Outbox mediates durable reference enqueue and replay-safe wake delivery.
type Outbox struct {
	repository Repository
	grants     GrantVerifier
	now        func() time.Time
}

// New creates an outbox with the system clock.
func New(repository Repository, grants GrantVerifier) (*Outbox, error) {
	return NewWithClock(repository, grants, time.Now)
}

// NewWithClock accepts a trusted clock for deterministic synthetic tests.
func NewWithClock(repository Repository, grants GrantVerifier, now func() time.Time) (*Outbox, error) {
	if repository == nil {
		return nil, ErrRepositoryUnavailable
	}
	if grants == nil {
		return nil, ErrGrantVerifierUnavailable
	}
	if now == nil {
		now = time.Now
	}
	return &Outbox{repository: repository, grants: grants, now: now}, nil
}

// Enqueue normalizes and authorizes one exact reference-only Watch change.
// Replays are deduplicated by a stable event ID; changed content or grant
// bindings fail closed at the repository boundary.
func (outbox *Outbox) Enqueue(ctx context.Context, grantID string, change WatchChange) (Event, bool, error) {
	if outbox == nil || outbox.repository == nil || ctx == nil {
		return Event{}, false, ErrRepositoryUnavailable
	}
	if outbox.grants == nil {
		return Event{}, false, ErrGrantVerifierUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Event{}, false, err
	}
	grantID = strings.TrimSpace(grantID)
	if !validGrantID(grantID) {
		return Event{}, false, ErrInvalidEvent
	}
	change, err := normalizeWatchChange(change)
	if err != nil {
		return Event{}, false, err
	}
	eventID, contentDigest := eventIdentity(change)
	record := Event{
		EventID:       eventID,
		Kind:          KindWatchSourceChanged,
		Source:        SourceLocalWatch,
		Change:        change,
		GrantID:       grantID,
		ContentSHA256: contentDigest,
		Status:        StatusPending,
		CreatedAt:     outbox.now().UTC(),
	}
	var stored Event
	var duplicate bool
	err = outbox.withGrant(ctx, grantID, eventID, contentDigest, func() error {
		var repositoryErr error
		stored, duplicate, repositoryErr = outbox.repository.Enqueue(ctx, record)
		return repositoryErr
	})
	if err != nil {
		return Event{}, false, err
	}
	if err := validateEvent(stored); err != nil || stored.EventID != record.EventID || stored.ContentSHA256 != record.ContentSHA256 || stored.GrantID != record.GrantID {
		return Event{}, false, ErrRepositoryCorrupt
	}
	return cloneEvent(stored), duplicate, nil
}

// DeliverPending retries pending records at least once. The sink must dedupe
// by the same Watch change identity; if repository acknowledgement fails after
// a successful sink call, replay is safe and the wake ID remains stable.
func (outbox *Outbox) DeliverPending(ctx context.Context, sink WakeSink, limit int) ([]DeliveryResult, error) {
	if outbox == nil || outbox.repository == nil || ctx == nil || sink == nil {
		return nil, ErrWakeSinkUnavailable
	}
	if outbox.grants == nil {
		return nil, ErrGrantVerifierUnavailable
	}
	if limit < 1 || limit > MaxDeliveryBatch {
		return nil, ErrInvalidBatchLimit
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pending, err := outbox.repository.Pending(ctx, limit)
	if err != nil {
		return nil, err
	}
	if len(pending) > limit {
		return nil, ErrRepositoryCorrupt
	}
	results := make([]DeliveryResult, 0, len(pending))
	seen := make(map[string]struct{}, len(pending))
	for _, event := range pending {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		if err := validateEvent(event); err != nil || event.Status != StatusPending {
			return results, ErrRepositoryCorrupt
		}
		if _, duplicate := seen[event.EventID]; duplicate {
			return results, ErrRepositoryCorrupt
		}
		seen[event.EventID] = struct{}{}
		var delivery WakeDelivery
		var stored Event
		err := outbox.withGrant(ctx, event.GrantID, event.EventID, event.ContentSHA256, func() error {
			var sinkErr error
			delivery, sinkErr = sink.DeliverWatchChange(ctx, event.EventID, event.ContentSHA256, event.Change)
			if sinkErr != nil {
				return sinkErr
			}
			if !validWakeDelivery(delivery) {
				return ErrInvalidReceipt
			}
			var repositoryErr error
			stored, repositoryErr = outbox.repository.MarkDelivered(ctx, event.EventID, event.ContentSHA256, delivery, outbox.now().UTC())
			return repositoryErr
		})
		if err != nil {
			return results, err
		}
		if err := validateEvent(stored); err != nil || stored.Status != StatusDelivered || stored.EventID != event.EventID || stored.ContentSHA256 != event.ContentSHA256 ||
			stored.WakeEventID != delivery.WakeEventID || stored.WakePayloadSHA256 != delivery.WakePayloadSHA256 {
			return results, ErrRepositoryCorrupt
		}
		results = append(results, DeliveryResult{OutboxEventID: stored.EventID, WakeEventID: stored.WakeEventID, Duplicate: delivery.Duplicate})
	}
	return results, nil
}

func (outbox *Outbox) withGrant(ctx context.Context, grantID, eventID, contentDigest string, operation func() error) error {
	var operationErr error
	grantErr := outbox.grants.WithActiveWatchWakeGrant(ctx, grantID, eventID, contentDigest, func() error {
		if operation == nil {
			return ErrGrantDenied
		}
		operationErr = operation()
		return operationErr
	})
	if operationErr != nil {
		return operationErr
	}
	if grantErr != nil {
		return errors.Join(ErrGrantDenied, grantErr)
	}
	return nil
}

func normalizeWatchChange(change WatchChange) (WatchChange, error) {
	change.WatchID = strings.TrimSpace(change.WatchID)
	change.BaselineVersionID = strings.TrimSpace(change.BaselineVersionID)
	change.BaselineSourceID = strings.TrimSpace(change.BaselineSourceID)
	change.BaselineSHA256 = strings.TrimSpace(change.BaselineSHA256)
	change.CurrentVersionID = strings.TrimSpace(change.CurrentVersionID)
	change.CurrentSourceID = strings.TrimSpace(change.CurrentSourceID)
	change.CurrentSHA256 = strings.TrimSpace(change.CurrentSHA256)
	if !validOpaqueID(change.WatchID, "watch-") || !validOpaqueID(change.BaselineVersionID, "version-") || !validOpaqueID(change.CurrentVersionID, "version-") ||
		!validOpaqueID(change.BaselineSourceID, "src_") || !validOpaqueID(change.CurrentSourceID, "src_") ||
		change.BaselineVersionID == change.CurrentVersionID || change.BaselineSourceID == change.CurrentSourceID ||
		!validDigest(change.BaselineSHA256) || !validDigest(change.CurrentSHA256) || change.BaselineSHA256 == change.CurrentSHA256 {
		return WatchChange{}, ErrInvalidEvent
	}
	return change, nil
}

func eventIdentity(change WatchChange) (string, string) {
	identity := sha256.Sum256([]byte(change.WatchID + "\n" + change.CurrentVersionID))
	contentMaterial := strings.Join([]string{
		KindWatchSourceChanged, SourceLocalWatch, change.WatchID,
		change.BaselineVersionID, change.BaselineSourceID, change.BaselineSHA256,
		change.CurrentVersionID, change.CurrentSourceID, change.CurrentSHA256,
	}, "\n")
	content := sha256.Sum256([]byte(contentMaterial))
	return "watch-event:" + hex.EncodeToString(identity[:]), hex.EncodeToString(content[:])
}

func validateEvent(event Event) error {
	change, err := normalizeWatchChange(event.Change)
	if err != nil || change != event.Change || event.EventID == "" || !validGrantID(event.GrantID) ||
		event.Kind != KindWatchSourceChanged || event.Source != SourceLocalWatch || !validDigest(event.ContentSHA256) || event.CreatedAt.IsZero() {
		return ErrRepositoryCorrupt
	}
	expectedID, expectedDigest := eventIdentity(change)
	if event.EventID != expectedID || event.ContentSHA256 != expectedDigest {
		return ErrRepositoryCorrupt
	}
	switch event.Status {
	case StatusPending:
		if event.WakeEventID != "" || event.WakePayloadSHA256 != "" || event.WakeDuplicate || event.DeliveredAt != nil {
			return ErrRepositoryCorrupt
		}
	case StatusDelivered:
		if !validWakeEventID(event.WakeEventID) || !validDigest(event.WakePayloadSHA256) || event.DeliveredAt == nil || event.DeliveredAt.IsZero() {
			return ErrRepositoryCorrupt
		}
	default:
		return ErrRepositoryCorrupt
	}
	return nil
}

func validWakeDelivery(delivery WakeDelivery) bool {
	return validWakeEventID(delivery.WakeEventID) && validDigest(delivery.WakePayloadSHA256)
}

func validWakeEventID(value string) bool {
	return validOpaqueID(value, "evt_")
}

func validOpaqueID(value, prefix string) bool {
	if !strings.HasPrefix(value, prefix) || len(value) != len(prefix)+32 {
		return false
	}
	_, err := hex.DecodeString(value[len(prefix):])
	return err == nil && value[len(prefix):] == strings.ToLower(value[len(prefix):])
}

func validDigest(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validGrantID(value string) bool {
	const prefix = "grant_"
	if !strings.HasPrefix(value, prefix) || len(value) != len(prefix)+32 {
		return false
	}
	_, err := hex.DecodeString(value[len(prefix):])
	return err == nil && value[len(prefix):] == strings.ToLower(value[len(prefix):])
}

func cloneEvent(event Event) Event {
	if event.DeliveredAt != nil {
		deliveredAt := *event.DeliveredAt
		event.DeliveredAt = &deliveredAt
	}
	return event
}
