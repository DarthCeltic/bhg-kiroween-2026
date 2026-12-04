package watch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
)

func TestReferenceConsumerDeduplicatesReplaysAndRecoversCursorAfterReopen(t *testing.T) {
	ctx := context.Background()
	disk := newSyntheticWatchDisk()
	repository := openSyntheticWatchRepository(disk)
	if err := repository.Register(ctx, "watch-opaque-1"); err != nil {
		t.Fatal(err)
	}
	sink := newIdempotentWatchSink()
	consumer, err := NewReferenceConsumer(repository, sink)
	if err != nil {
		t.Fatal(err)
	}
	ref := changedReference(1, strings.Repeat("a", 64))

	first, err := consumer.Consume(ctx, ref)
	if err != nil || first.Replay || first.Cursor.Sequence != 1 || first.Delivery.State != DeliveryDelivered || len(first.Delivery.WakeIDs) != 1 {
		t.Fatalf("Consume(first) = (%+v, %v), want one delivered reference and cursor 1", first, err)
	}
	replay, err := consumer.Consume(ctx, ref)
	if err != nil || !replay.Replay || replay.Cursor.Sequence != 1 || replay.Delivery.EventID != first.Delivery.EventID {
		t.Fatalf("Consume(replay) = (%+v, %v), want existing delivery/cursor", replay, err)
	}
	if sink.calls != 1 || sink.uniqueWakeCount() != 1 {
		t.Fatalf("sink calls=%d unique wakes=%d, want 1 and 1", sink.calls, sink.uniqueWakeCount())
	}

	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openSyntheticWatchRepository(disk)
	recoveredCursor, err := reopened.Cursor(ctx, ref.WatchID)
	if err != nil || recoveredCursor.Sequence != 1 || recoveredCursor.LastEventID != ref.EventID() || recoveredCursor.State != StateActive {
		t.Fatalf("Cursor(after reopen) = (%+v, %v), want active cursor 1 and exact event", recoveredCursor, err)
	}
	consumer, err = NewReferenceConsumer(reopened, sink)
	if err != nil {
		t.Fatal(err)
	}
	replay, err = consumer.Consume(ctx, ref)
	if err != nil || !replay.Replay || replay.Cursor.Sequence != 1 || sink.calls != 1 || sink.uniqueWakeCount() != 1 {
		t.Fatalf("Consume(reopened replay) = (%+v, %v), sink calls=%d unique=%d; want recovered no-op", replay, err, sink.calls, sink.uniqueWakeCount())
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReferenceConsumerRetriesAckLossWithStableWakeIdentityAfterReopen(t *testing.T) {
	ctx := context.Background()
	disk := newSyntheticWatchDisk()
	repository := openSyntheticWatchRepository(disk)
	if err := repository.Register(ctx, "watch-opaque-1"); err != nil {
		t.Fatal(err)
	}
	sink := newIdempotentWatchSink()
	repository.FailNextComplete()
	consumer, err := NewReferenceConsumer(repository, sink)
	if err != nil {
		t.Fatal(err)
	}
	ref := changedReference(1, strings.Repeat("b", 64))
	if _, err := consumer.Consume(ctx, ref); err == nil {
		t.Fatal("Consume(ack-loss) error = nil, want simulated repository acknowledgement failure")
	}
	pending, err := repository.Get(ctx, ref.EventID())
	if err != nil || pending.State != DeliveryPending {
		t.Fatalf("Get(pending) = (%+v, %v), want pending outbox record", pending, err)
	}
	if cursor, err := repository.Cursor(ctx, ref.WatchID); err != nil || cursor.Sequence != 0 {
		t.Fatalf("Cursor(before recovery) = (%+v, %v), want unadvanced cursor", cursor, err)
	}
	if sink.calls != 1 || sink.uniqueWakeCount() != 1 {
		t.Fatalf("first sink calls=%d unique=%d, want one accepted wake", sink.calls, sink.uniqueWakeCount())
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openSyntheticWatchRepository(disk)
	consumer, err = NewReferenceConsumer(reopened, sink)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := consumer.RecoverPending(ctx, ref.WatchID)
	if err != nil || len(recovered) != 1 || !recovered[0].Replay || recovered[0].Cursor.Sequence != 1 || recovered[0].Delivery.State != DeliveryDelivered {
		t.Fatalf("RecoverPending(after reopen) = (%+v, %v), want one delivered pending event and cursor 1", recovered, err)
	}
	if sink.calls != 2 || sink.uniqueWakeCount() != 1 {
		t.Fatalf("recovery sink calls=%d unique wakes=%d, want retry with one wake total", sink.calls, sink.uniqueWakeCount())
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReferenceConsumerRejectsConflictingReplayAndOutOfOrderSequence(t *testing.T) {
	ctx := context.Background()
	repository := openSyntheticWatchRepository(newSyntheticWatchDisk())
	if err := repository.Register(ctx, "watch-opaque-1"); err != nil {
		t.Fatal(err)
	}
	sink := newIdempotentWatchSink()
	consumer, _ := NewReferenceConsumer(repository, sink)
	original := changedReference(1, strings.Repeat("c", 64))
	if _, err := consumer.Consume(ctx, original); err != nil {
		t.Fatal(err)
	}
	conflict := original
	conflict.SourceSHA256 = strings.Repeat("d", 64)
	if _, err := consumer.Consume(ctx, conflict); !errors.Is(err, ErrReferenceConflict) {
		t.Fatalf("Consume(conflicting reference) error = %v, want ErrReferenceConflict", err)
	}
	outOfOrder := changedReference(3, strings.Repeat("e", 64))
	if _, err := consumer.Consume(ctx, outOfOrder); !errors.Is(err, ErrCursorConflict) {
		t.Fatalf("Consume(out-of-order) error = %v, want ErrCursorConflict", err)
	}
	if sink.uniqueWakeCount() != 1 {
		t.Fatalf("sink unique wakes=%d, want conflict and gap not to enqueue", sink.uniqueWakeCount())
	}
}

func TestReferenceConsumerRequiresActiveWatchAndValidReference(t *testing.T) {
	ctx := context.Background()
	for _, state := range []string{StatePaused, StateRevoked} {
		t.Run(state, func(t *testing.T) {
			repository := openSyntheticWatchRepository(newSyntheticWatchDisk())
			if err := repository.Register(ctx, "watch-opaque-1"); err != nil {
				t.Fatal(err)
			}
			if err := repository.SetState(ctx, "watch-opaque-1", state); err != nil {
				t.Fatal(err)
			}
			sink := newIdempotentWatchSink()
			consumer, _ := NewReferenceConsumer(repository, sink)
			if _, err := consumer.Consume(ctx, changedReference(1, strings.Repeat("f", 64))); !errors.Is(err, ErrWatchUnavailable) {
				t.Fatalf("Consume(%s) error = %v, want ErrWatchUnavailable", state, err)
			}
			if sink.calls != 0 {
				t.Fatalf("sink calls=%d, want no wake for %s Watch", sink.calls, state)
			}
		})
	}
	consumer, _ := NewReferenceConsumer(openSyntheticWatchRepository(newSyntheticWatchDisk()), newIdempotentWatchSink())
	for _, sourceID := range []string{"C:\\private\\agreement.pdf", "private.pdf", "source with spaces"} {
		invalid := changedReference(1, strings.Repeat("a", 64))
		invalid.SourceID = sourceID
		if _, err := consumer.Consume(ctx, invalid); !errors.Is(err, ErrInvalidReference) {
			t.Errorf("Consume(non-opaque source reference %q) error = %v, want ErrInvalidReference", sourceID, err)
		}
	}
}

func TestWatchDeliveryReceiptContainsReferencesOnly(t *testing.T) {
	repository := openSyntheticWatchRepository(newSyntheticWatchDisk())
	ctx := context.Background()
	if err := repository.Register(ctx, "watch-opaque-1"); err != nil {
		t.Fatal(err)
	}
	consumer, _ := NewReferenceConsumer(repository, newIdempotentWatchSink())
	result, err := consumer.Consume(ctx, changedReference(1, strings.Repeat("1", 64)))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"source body", "private.pdf", "quote", "filename", "recipient@example.test"} {
		if strings.Contains(strings.ToLower(string(encoded)), forbidden) {
			t.Fatalf("receipt exposed forbidden content %q: %s", forbidden, encoded)
		}
	}
}

type syntheticWatchDisk struct {
	mu           sync.Mutex
	watches      map[string]Cursor
	deliveries   map[string]Delivery
	failComplete bool
}

func newSyntheticWatchDisk() *syntheticWatchDisk {
	return &syntheticWatchDisk{watches: make(map[string]Cursor), deliveries: make(map[string]Delivery)}
}

type syntheticWatchRepository struct {
	disk   *syntheticWatchDisk
	closed bool
}

func openSyntheticWatchRepository(disk *syntheticWatchDisk) *syntheticWatchRepository {
	return &syntheticWatchRepository{disk: disk}
}

func (r *syntheticWatchRepository) Close() error {
	r.closed = true
	return nil
}

func (r *syntheticWatchRepository) FailNextComplete() {
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	r.disk.failComplete = true
}

func (r *syntheticWatchRepository) Register(_ context.Context, watchID string) error {
	if err := r.ready(); err != nil {
		return err
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	if !validOpaqueReference(watchID, 160) {
		return ErrInvalidReference
	}
	if _, exists := r.disk.watches[watchID]; exists {
		return ErrStateConflict
	}
	r.disk.watches[watchID] = Cursor{WatchID: watchID, State: StateActive}
	return nil
}

func (r *syntheticWatchRepository) SetState(_ context.Context, watchID, state string) error {
	if err := r.ready(); err != nil {
		return err
	}
	if state != StateActive && state != StatePaused && state != StateRevoked {
		return ErrInvalidRequest
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	cursor, ok := r.disk.watches[watchID]
	if !ok {
		return ErrNotFound
	}
	if cursor.State == StateRevoked && state != StateRevoked {
		return ErrStateConflict
	}
	cursor.State = state
	r.disk.watches[watchID] = cursor
	return nil
}

func (r *syntheticWatchRepository) Prepare(_ context.Context, reference ChangeReference) (Delivery, bool, error) {
	if err := r.ready(); err != nil {
		return Delivery{}, false, err
	}
	if err := reference.Validate(); err != nil {
		return Delivery{}, false, err
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	cursor, exists := r.disk.watches[reference.WatchID]
	if !exists || cursor.State != StateActive {
		return Delivery{}, false, ErrWatchUnavailable
	}
	eventID := reference.EventID()
	if existing, exists := r.disk.deliveries[eventID]; exists {
		if existing.ReferenceDigest != reference.ReferenceDigest() || existing.Reference != reference {
			return Delivery{}, false, ErrReferenceConflict
		}
		return cloneDelivery(existing), false, nil
	}
	if reference.Sequence != cursor.Sequence+1 {
		return Delivery{}, false, ErrCursorConflict
	}
	delivery := Delivery{EventID: eventID, ReferenceDigest: reference.ReferenceDigest(), Reference: reference, State: DeliveryPending, WakeIDs: []string{}}
	r.disk.deliveries[eventID] = delivery
	return cloneDelivery(delivery), true, nil
}

func (r *syntheticWatchRepository) Get(_ context.Context, eventID string) (Delivery, error) {
	if err := r.ready(); err != nil {
		return Delivery{}, err
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	delivery, exists := r.disk.deliveries[eventID]
	if !exists {
		return Delivery{}, ErrNotFound
	}
	return cloneDelivery(delivery), nil
}

func (r *syntheticWatchRepository) Pending(_ context.Context, watchID string) ([]Delivery, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	if _, exists := r.disk.watches[watchID]; !exists {
		return nil, ErrNotFound
	}
	pending := make([]Delivery, 0)
	for _, delivery := range r.disk.deliveries {
		if delivery.Reference.WatchID == watchID && delivery.State == DeliveryPending {
			pending = append(pending, cloneDelivery(delivery))
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		return pending[i].Reference.Sequence < pending[j].Reference.Sequence
	})
	return pending, nil
}

func (r *syntheticWatchRepository) Complete(_ context.Context, eventID string, wakeIDs []string) (Delivery, error) {
	if err := r.ready(); err != nil {
		return Delivery{}, err
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	if r.disk.failComplete {
		r.disk.failComplete = false
		return Delivery{}, errors.New("synthetic commit acknowledgement lost")
	}
	delivery, exists := r.disk.deliveries[eventID]
	if !exists {
		return Delivery{}, ErrNotFound
	}
	if delivery.State == DeliveryDelivered {
		if !equalStrings(delivery.WakeIDs, wakeIDs) {
			return Delivery{}, ErrReferenceConflict
		}
		return cloneDelivery(delivery), nil
	}
	if delivery.State != DeliveryPending || !validWakeIDs(wakeIDs) {
		return Delivery{}, ErrDeliveryUnavailable
	}
	cursor, exists := r.disk.watches[delivery.Reference.WatchID]
	if !exists || delivery.Reference.Sequence != cursor.Sequence+1 {
		return Delivery{}, ErrCursorConflict
	}
	delivery.State = DeliveryDelivered
	delivery.WakeIDs = append([]string(nil), wakeIDs...)
	r.disk.deliveries[eventID] = delivery
	cursor.Sequence = delivery.Reference.Sequence
	cursor.LastEventID = eventID
	r.disk.watches[cursor.WatchID] = cursor
	return cloneDelivery(delivery), nil
}

func (r *syntheticWatchRepository) Cursor(_ context.Context, watchID string) (Cursor, error) {
	if err := r.ready(); err != nil {
		return Cursor{}, err
	}
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	cursor, exists := r.disk.watches[watchID]
	if !exists {
		return Cursor{}, ErrNotFound
	}
	return cursor, nil
}

func (r *syntheticWatchRepository) ready() error {
	if r == nil || r.disk == nil || r.closed {
		return ErrDeliveryUnavailable
	}
	return nil
}

type idempotentWatchSink struct {
	mu      sync.Mutex
	calls   int
	byEvent map[string]sinkReceipt
}

type sinkReceipt struct {
	digest  string
	wakeIDs []string
}

func newIdempotentWatchSink() *idempotentWatchSink {
	return &idempotentWatchSink{byEvent: make(map[string]sinkReceipt)}
}

func (s *idempotentWatchSink) EnqueueWatchChange(_ context.Context, reference ChangeReference) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	eventID := reference.EventID()
	digest := reference.ReferenceDigest()
	if prior, exists := s.byEvent[eventID]; exists {
		if prior.digest != digest {
			return nil, ErrReferenceConflict
		}
		return append([]string(nil), prior.wakeIDs...), nil
	}
	wakeIDs := []string{"wake-" + fmt.Sprintf("%x", sha256Short(eventID))}
	s.byEvent[eventID] = sinkReceipt{digest: digest, wakeIDs: wakeIDs}
	return append([]string(nil), wakeIDs...), nil
}

func (s *idempotentWatchSink) uniqueWakeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.byEvent)
}

func changedReference(sequence uint64, digest string) ChangeReference {
	return ChangeReference{WatchID: "watch-opaque-1", SourceID: "source-opaque-1", VersionID: fmt.Sprintf("version-%d", sequence), Sequence: sequence, SourceSHA256: digest}
}

func sha256Short(value string) [8]byte {
	full := sha256.Sum256([]byte(value))
	var short [8]byte
	copy(short[:], full[:8])
	return short
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
