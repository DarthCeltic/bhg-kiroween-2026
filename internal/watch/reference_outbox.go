package watch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInvalidReference    = errors.New("invalid Watch change reference")
	ErrWatchUnavailable    = errors.New("Watch is missing or not active")
	ErrReferenceConflict   = errors.New("Watch event identity was reused with different reference data")
	ErrCursorConflict      = errors.New("Watch event sequence does not follow the committed cursor")
	ErrDeliveryUnavailable = errors.New("Watch reference delivery is unavailable")
)

const (
	DeliveryPending   = "pending"
	DeliveryDelivered = "delivered"
)

// ChangeReference contains only opaque references and a source digest. It
// intentionally has no filename, URL, excerpt, source body, or event metadata.
type ChangeReference struct {
	WatchID      string `json:"watch_id"`
	SourceID     string `json:"source_id"`
	VersionID    string `json:"version_id"`
	Sequence     uint64 `json:"sequence"`
	SourceSHA256 string `json:"source_sha256"`
}

// EventID is stable for one Watch cursor position. Reusing that position for
// different source data is detected by ReferenceDigest and rejected.
func (r ChangeReference) EventID() string {
	material := "bhg.watch.change.v1\x00" + r.WatchID + "\x00" + fmt.Sprint(r.Sequence)
	digest := sha256.Sum256([]byte(material))
	return "watch-change-" + hex.EncodeToString(digest[:])
}

// ReferenceDigest binds the event identity to the exact opaque source/version
// reference and its content digest.
func (r ChangeReference) ReferenceDigest() string {
	material := "bhg.watch.reference.v1\x00" + r.WatchID + "\x00" + r.SourceID + "\x00" + r.VersionID + "\x00" + fmt.Sprint(r.Sequence) + "\x00" + r.SourceSHA256
	digest := sha256.Sum256([]byte(material))
	return hex.EncodeToString(digest[:])
}

func (r ChangeReference) Validate() error {
	if !validOpaqueReference(r.WatchID, 160) || !validOpaqueReference(r.SourceID, 160) ||
		!validOpaqueReference(r.VersionID, 160) || r.Sequence == 0 || !validSourceIdentity(r.SourceID, r.SourceSHA256) {
		return ErrInvalidReference
	}
	return nil
}

// Cursor is the committed position for an explicitly registered Watch.
type Cursor struct {
	WatchID     string `json:"watch_id"`
	State       string `json:"state"`
	Sequence    uint64 `json:"sequence"`
	LastEventID string `json:"last_event_id,omitempty"`
}

// Delivery stores only the exact reference and a minimal wake receipt.
type Delivery struct {
	EventID         string          `json:"event_id"`
	ReferenceDigest string          `json:"reference_digest"`
	Reference       ChangeReference `json:"reference"`
	State           string          `json:"state"`
	WakeIDs         []string        `json:"wake_ids"`
}

// ReferenceRepository is the persistence boundary for cursor and outbox
// updates. Each method must be atomic across processes in a production
// adapter; this package includes no production storage implementation.
type ReferenceRepository interface {
	Register(context.Context, string) error
	SetState(context.Context, string, string) error
	Prepare(context.Context, ChangeReference) (Delivery, bool, error)
	Get(context.Context, string) (Delivery, error)
	Pending(context.Context, string) ([]Delivery, error)
	Complete(context.Context, string, []string) (Delivery, error)
	Cursor(context.Context, string) (Cursor, error)
}

// WakeSink must deduplicate by reference.EventID() and return the same wake
// IDs on every exact replay. This makes a crash after enqueue but before
// repository acknowledgement safe to retry.
type WakeSink interface {
	EnqueueWatchChange(context.Context, ChangeReference) ([]string, error)
}

// ReferenceConsumer persists a privacy-minimal event reference before
// enqueueing its wake. A retry reuses the same event key; the repository
// cursor advances only after the sink acknowledges delivery.
type ReferenceConsumer struct {
	repository ReferenceRepository
	sink       WakeSink
}

type ConsumeResult struct {
	Delivery Delivery `json:"delivery"`
	Cursor   Cursor   `json:"cursor"`
	Replay   bool     `json:"replay"`
}

func NewReferenceConsumer(repository ReferenceRepository, sink WakeSink) (*ReferenceConsumer, error) {
	if repository == nil || sink == nil {
		return nil, ErrDeliveryUnavailable
	}
	return &ReferenceConsumer{repository: repository, sink: sink}, nil
}

func (c *ReferenceConsumer) Consume(ctx context.Context, reference ChangeReference) (ConsumeResult, error) {
	if c == nil || c.repository == nil || c.sink == nil {
		return ConsumeResult{}, ErrDeliveryUnavailable
	}
	if reference.Validate() != nil {
		return ConsumeResult{}, ErrInvalidReference
	}
	delivery, created, err := c.repository.Prepare(ctx, reference)
	if err != nil {
		return ConsumeResult{}, err
	}
	if delivery.State == DeliveryDelivered {
		cursor, err := c.repository.Cursor(ctx, reference.WatchID)
		if err != nil {
			return ConsumeResult{}, err
		}
		return ConsumeResult{Delivery: cloneDelivery(delivery), Cursor: cursor, Replay: !created}, nil
	}
	if delivery.State != DeliveryPending {
		return ConsumeResult{}, ErrDeliveryUnavailable
	}
	wakeIDs, err := c.sink.EnqueueWatchChange(ctx, delivery.Reference)
	if err != nil {
		return ConsumeResult{}, fmt.Errorf("enqueue Watch change wake: %w", err)
	}
	if !validWakeIDs(wakeIDs) {
		return ConsumeResult{}, ErrDeliveryUnavailable
	}
	delivery, err = c.repository.Complete(ctx, delivery.EventID, wakeIDs)
	if err != nil {
		return ConsumeResult{}, fmt.Errorf("commit Watch delivery cursor: %w", err)
	}
	cursor, err := c.repository.Cursor(ctx, reference.WatchID)
	if err != nil {
		return ConsumeResult{}, err
	}
	return ConsumeResult{Delivery: cloneDelivery(delivery), Cursor: cursor, Replay: !created}, nil
}

// RecoverPending retries persisted outbox entries in sequence order. A paused
// or revoked Watch fails at Consume's repository recheck and does not reach
// the wake sink.
func (c *ReferenceConsumer) RecoverPending(ctx context.Context, watchID string) ([]ConsumeResult, error) {
	if c == nil || c.repository == nil || c.sink == nil || !validOpaqueReference(watchID, 160) {
		return nil, ErrDeliveryUnavailable
	}
	pending, err := c.repository.Pending(ctx, watchID)
	if err != nil {
		return nil, err
	}
	results := make([]ConsumeResult, 0, len(pending))
	for _, delivery := range pending {
		result, err := c.Consume(ctx, delivery.Reference)
		if err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, nil
}

func validOpaqueReference(value string, max int) bool {
	trimmed := strings.TrimSpace(value)
	if value != trimmed || value == "" || len(value) > max || strings.ContainsAny(value, "\\/\r\n\x00") {
		return false
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == ':') {
			return false
		}
	}
	return true
}

func validWakeIDs(ids []string) bool {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !validOpaqueReference(id, 200) {
			return false
		}
		if _, ok := seen[id]; ok {
			return false
		}
		seen[id] = struct{}{}
	}
	return true
}

func cloneDelivery(delivery Delivery) Delivery {
	delivery.WakeIDs = append([]string(nil), delivery.WakeIDs...)
	return delivery
}
