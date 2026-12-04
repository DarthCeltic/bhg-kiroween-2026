package watch

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestRunOnceWakeConsumerQueuesChangedDigestAndDeduplicatesReplay(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))

	first, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil {
		t.Fatalf("ConsumeScheduledCheck(first changed tick) error = %v, want nil", err)
	}
	if first.Check.Classification != ClassificationChanged || first.Disposition != RunOnceDispositionQueued ||
		!first.WakeQueued || first.Replay || first.Cursor != 1 || first.Retention != RegistryRetentionLabel {
		t.Fatalf("ConsumeScheduledCheck(first) = %+v, want changed, queued, cursor 1, and synthetic retention", first)
	}
	if first.Check.ComparisonSourceID != fixture.runOnce.request.ComparisonSourceID || fixture.sink.uniqueWakeCount() != 1 {
		t.Fatalf("first result/source/wakes = (%+v, %d), want exact source and one wake", first, fixture.sink.uniqueWakeCount())
	}

	replayed, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || !replayed.Replay || !replayed.WakeQueued || replayed.Cursor != 1 {
		t.Fatalf("ConsumeScheduledCheck(exact replay) = (%+v, %v), want replay of cursor 1", replayed, err)
	}
	if fixture.runOnce.snapshots.calls != 1 || fixture.runOnce.impacts.calls != 1 || fixture.sink.calls != 1 || fixture.sink.uniqueWakeCount() != 1 {
		t.Fatalf("replay reads=(%d snapshot, %d impact), sink=(%d calls, %d unique); want one exact read and one wake", fixture.runOnce.snapshots.calls, fixture.runOnce.impacts.calls, fixture.sink.calls, fixture.sink.uniqueWakeCount())
	}

	fixture.runOnce.verifier.err = errors.New("synthetic grant revoked")
	if _, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); err == nil {
		t.Fatal("ConsumeScheduledCheck(revoked replay grant) error = nil, want delivery denial")
	}
	if fixture.sink.calls != 1 || fixture.sink.uniqueWakeCount() != 1 {
		t.Fatalf("revoked replay queued another wake: calls=%d unique=%d", fixture.sink.calls, fixture.sink.uniqueWakeCount())
	}
}

func TestRunOnceWakeConsumerRequiresSeparateCurrentWakeOptIn(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	fixture.wakeGate.SetAllowed(false)

	if _, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); !errors.Is(err, ErrRunOnceWakeConsentDenied) {
		t.Fatalf("ConsumeScheduledCheck(without wake opt-in) error = %v, want ErrRunOnceWakeConsentDenied", err)
	}
	if fixture.sink.calls != 0 || fixture.sink.uniqueWakeCount() != 0 {
		t.Fatalf("without wake opt-in sink=(%d, %d), want no wake", fixture.sink.calls, fixture.sink.uniqueWakeCount())
	}

	fixture.wakeGate.SetAllowed(true)
	retry, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || !retry.Replay || !retry.WakeQueued || retry.Cursor != 1 {
		t.Fatalf("ConsumeScheduledCheck(after opt-in) = (%+v, %v), want reauthorized replay at cursor 1", retry, err)
	}
	if fixture.runOnce.snapshots.calls != 1 || fixture.sink.uniqueWakeCount() != 1 {
		t.Fatalf("consent retry source reads=%d unique wakes=%d, want no reread and one wake", fixture.runOnce.snapshots.calls, fixture.sink.uniqueWakeCount())
	}
}

func TestRunOnceWakeConsumerRevalidatesGrantBeforeFirstWake(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	fixture.runOnce.verifier.denyAtCall = 6 // five checks classify; the next check authorizes delivery.

	if _, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); !errors.Is(err, ErrRunOnceGrantDenied) {
		t.Fatalf("ConsumeScheduledCheck(revoked after classification) error = %v, want ErrRunOnceGrantDenied", err)
	}
	entry, err := fixture.runOnce.registry.Get(context.Background(), fixture.runOnce.entry.ID)
	if err != nil || entry.CurrentVersion != 2 || len(entry.Changes) != 1 {
		t.Fatalf("classification after grant revocation = (%+v, %v), want retained classification only", entry, err)
	}
	if fixture.sink.calls != 0 || fixture.sink.uniqueWakeCount() != 0 {
		t.Fatalf("revoked grant wake calls=%d unique=%d, want no delivery", fixture.sink.calls, fixture.sink.uniqueWakeCount())
	}
}

func TestRunOnceWakeConsumerUnchangedDigestDoesNotQueueWake(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("a", 64))

	result, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || result.Check.Classification != ClassificationUnchanged || result.Disposition != RunOnceDispositionUnchanged || result.WakeQueued || result.Cursor != 0 {
		t.Fatalf("ConsumeScheduledCheck(unchanged) = (%+v, %v), want no wake and cursor 0", result, err)
	}
	if fixture.sink.calls != 0 || fixture.sink.uniqueWakeCount() != 0 {
		t.Fatalf("unchanged tick wake calls=%d unique=%d, want 0/0", fixture.sink.calls, fixture.sink.uniqueWakeCount())
	}
}

func TestRunOnceWakeConsumerPausedOrRevokedDoesNotReadOrQueue(t *testing.T) {
	for _, state := range []string{StatePaused, StateRevoked} {
		t.Run(state, func(t *testing.T) {
			fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
			updated, err := fixture.runOnce.registry.SetState(context.Background(), fixture.runOnce.entry.ID, fixture.runOnce.entry.Revision, state)
			if err != nil {
				t.Fatalf("SetState(%q) error = %v", state, err)
			}
			fixture.gate.SetState(state)
			if err := fixture.outbox.SetState(context.Background(), fixture.runOnce.entry.ID, state); err != nil {
				t.Fatalf("outbox SetState(%q) error = %v", state, err)
			}
			fixture.runOnce.request.ExpectedRevision = updated.Revision

			if _, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); !errors.Is(err, ErrStateConflict) {
				t.Fatalf("ConsumeScheduledCheck(%s) error = %v, want ErrStateConflict", state, err)
			}
			if fixture.runOnce.verifier.calls != 0 || fixture.runOnce.snapshots.calls != 0 || fixture.runOnce.impacts.calls != 0 || fixture.sink.calls != 0 {
				t.Fatalf("inactive tick calls=(grant %d, snapshot %d, impact %d, sink %d), want all zero", fixture.runOnce.verifier.calls, fixture.runOnce.snapshots.calls, fixture.runOnce.impacts.calls, fixture.sink.calls)
			}
		})
	}
}

func TestRunOnceWakeConsumerRetainedChangeDeniesPausedOrRevokedReplayAfterReopen(t *testing.T) {
	for _, state := range []string{StatePaused, StateRevoked} {
		t.Run(state, func(t *testing.T) {
			fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
			fixture.wakeGate.SetAllowed(false)
			if _, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); !errors.Is(err, ErrRunOnceWakeConsentDenied) {
				t.Fatalf("ConsumeScheduledCheck(before state change) error = %v, want wake opt-in denial after classification", err)
			}
			classified, err := fixture.runOnce.registry.Get(context.Background(), fixture.runOnce.entry.ID)
			if err != nil || classified.CurrentVersion != 2 || len(classified.Changes) != 1 || fixture.sink.calls != 0 {
				t.Fatalf("retained classification = (entry %+v, err %v, sink calls %d), want one change without a wake", classified, err, fixture.sink.calls)
			}
			inactive, err := fixture.runOnce.registry.SetState(context.Background(), classified.ID, classified.Revision, state)
			if err != nil || inactive.State != state {
				t.Fatalf("SetState(%s) = (%+v, %v), want persisted inactive state", state, inactive, err)
			}
			checkpointRevision := syntheticRegistryRevision(t, fixture.registryDisk)
			grantCalls := fixture.runOnce.verifier.calls

			// Leave the outbox and synthetic activity gate active. The recovered
			// registry state must independently deny the retained classification.
			fixture.wakeGate.SetAllowed(true)
			consumer, outbox := reopenRunOnceWakeConsumer(t, fixture, fixture.gate, fixture.wakeGate)
			if _, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request); !errors.Is(err, ErrStateConflict) {
				t.Fatalf("ConsumeScheduledCheck(%s after reopen) error = %v, want persisted state denial", state, err)
			}
			cursor, err := outbox.Cursor(context.Background(), classified.ID)
			if err != nil || cursor.State != StateActive || cursor.Sequence != 0 || cursor.LastEventID != "" {
				t.Fatalf("Cursor(%s after denied replay) = (%+v, %v), want still-active empty outbox", state, cursor, err)
			}
			pending, err := outbox.Pending(context.Background(), classified.ID)
			if err != nil || len(pending) != 0 {
				t.Fatalf("Pending(%s after denied replay) = (%+v, %v), want no prepared delivery", state, pending, err)
			}
			if fixture.sink.calls != 0 || fixture.runOnce.snapshots.calls != 1 || fixture.runOnce.impacts.calls != 1 ||
				fixture.runOnce.verifier.calls != grantCalls || syntheticRegistryRevision(t, fixture.registryDisk) != checkpointRevision {
				t.Fatalf("%s replay effects = (sink %d, source %d, impact %d, grants %d, checkpoint %d), want no new work after retained change", state,
					fixture.sink.calls, fixture.runOnce.snapshots.calls, fixture.runOnce.impacts.calls, fixture.runOnce.verifier.calls,
					syntheticRegistryRevision(t, fixture.registryDisk))
			}
		})
	}
}

func TestRunOnceWakeConsumerCompletedChangeReplayAfterReopenDoesNotDuplicateWake(t *testing.T) {
	fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
	first, err := fixture.consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || !first.WakeQueued || first.Replay || first.Cursor != 1 {
		t.Fatalf("ConsumeScheduledCheck(first) = (%+v, %v), want one queued changed wake", first, err)
	}
	firstCursor, err := fixture.outbox.Cursor(context.Background(), fixture.runOnce.entry.ID)
	if err != nil || firstCursor.LastEventID == "" {
		t.Fatalf("Cursor(first) = (%+v, %v), want committed event identity", firstCursor, err)
	}
	checkpointRevision := syntheticRegistryRevision(t, fixture.registryDisk)
	consumer, outbox := reopenRunOnceWakeConsumer(t, fixture, fixture.gate, fixture.wakeGate)
	replayed, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
	if err != nil || !replayed.Replay || !replayed.WakeQueued || replayed.Cursor != first.Cursor ||
		replayed.Check.ComparisonSourceID != first.Check.ComparisonSourceID || replayed.Check.ComparisonSHA256 != first.Check.ComparisonSHA256 {
		t.Fatalf("ConsumeScheduledCheck(exact replay after reopen) = (%+v, %v), want retained exact source and cursor", replayed, err)
	}
	cursor, err := outbox.Cursor(context.Background(), fixture.runOnce.entry.ID)
	if err != nil || cursor.Sequence != 1 || cursor.LastEventID != firstCursor.LastEventID {
		t.Fatalf("Cursor(after replay) = (%+v, %v), want original committed wake identity", cursor, err)
	}
	if fixture.sink.calls != 1 || fixture.sink.uniqueWakeCount() != 1 || fixture.runOnce.snapshots.calls != 1 ||
		fixture.runOnce.impacts.calls != 1 || syntheticRegistryRevision(t, fixture.registryDisk) != checkpointRevision {
		t.Fatalf("reopen replay effects = (sink %d, unique %d, source %d, impact %d, checkpoint %d), want one original wake and no new classification",
			fixture.sink.calls, fixture.sink.uniqueWakeCount(), fixture.runOnce.snapshots.calls, fixture.runOnce.impacts.calls,
			syntheticRegistryRevision(t, fixture.registryDisk))
	}
}

func TestRunOnceWakeConsumerCancellationAndRestartReplay(t *testing.T) {
	t.Run("cancel during source read commits nothing", func(t *testing.T) {
		fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
		ctx, cancel := context.WithCancel(context.Background())
		fixture.runOnce.snapshots.onRead = cancel

		if _, err := fixture.consumer.ConsumeScheduledCheck(ctx, fixture.runOnce.request); !errors.Is(err, context.Canceled) {
			t.Fatalf("ConsumeScheduledCheck(cancel during read) error = %v, want context.Canceled", err)
		}
		entry, err := fixture.runOnce.registry.Get(context.Background(), fixture.runOnce.entry.ID)
		if err != nil || entry.Revision != fixture.runOnce.entry.Revision || len(entry.Changes) != 0 || fixture.sink.calls != 0 {
			t.Fatalf("state after cancellation = (entry %+v, err %v, sink %d), want no classification or wake", entry, err, fixture.sink.calls)
		}
	})

	t.Run("cancel before outbox prepare replays after reopen without a second read", func(t *testing.T) {
		fixture := newRunOnceWakeFixture(t, strings.Repeat("a", 64), strings.Repeat("b", 64))
		ctx, cancel := context.WithCancel(context.Background())
		cancellingRepo := &cancelBeforePrepareRepository{ReferenceRepository: fixture.outbox, cancel: cancel}
		refs, err := NewReferenceConsumer(cancellingRepo, fixture.sink)
		if err != nil {
			t.Fatal(err)
		}
		consumer, err := NewRunOnceWakeConsumer(fixture.runOnce.scheduler, fixture.runOnce.registry, refs, fixture.gate, fixture.wakeGate)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := consumer.ConsumeScheduledCheck(ctx, fixture.runOnce.request); !errors.Is(err, context.Canceled) {
			t.Fatalf("ConsumeScheduledCheck(cancel before prepare) error = %v, want context.Canceled", err)
		}
		entry, err := fixture.runOnce.registry.Get(context.Background(), fixture.runOnce.entry.ID)
		if err != nil || entry.CurrentVersion != 2 || len(entry.Changes) != 1 || fixture.sink.calls != 0 {
			t.Fatalf("state after outbox cancellation = (entry %+v, err %v, sink %d), want classified version and no wake", entry, err, fixture.sink.calls)
		}

		if err := fixture.registryRepo.Close(); err != nil {
			t.Fatal(err)
		}
		reopenedRegistry, err := OpenRepositoryRegistry(context.Background(), openSyntheticRegistryRepository(fixture.registryDisk))
		if err != nil {
			t.Fatalf("OpenRepositoryRegistry(after cancellation) error = %v", err)
		}
		reopenedOutbox := openSyntheticWatchRepository(fixture.outboxDisk)
		refs, err = NewReferenceConsumer(reopenedOutbox, fixture.sink)
		if err != nil {
			t.Fatal(err)
		}
		scheduler, err := NewRunOnceScheduler(reopenedRegistry, fixture.runOnce.verifier, fixture.runOnce.snapshots, fixture.runOnce.impacts)
		if err != nil {
			t.Fatal(err)
		}
		scheduler.now = fixture.runOnce.scheduler.now
		consumer, err = NewRunOnceWakeConsumer(scheduler, reopenedRegistry, refs, fixture.gate, fixture.wakeGate)
		if err != nil {
			t.Fatal(err)
		}
		recovered, err := consumer.ConsumeScheduledCheck(context.Background(), fixture.runOnce.request)
		if err != nil || !recovered.Replay || !recovered.WakeQueued || recovered.Cursor != 1 {
			t.Fatalf("ConsumeScheduledCheck(after reopen) = (%+v, %v), want recovered replay at cursor 1", recovered, err)
		}
		if fixture.runOnce.snapshots.calls != 1 || fixture.runOnce.impacts.calls != 1 || fixture.sink.uniqueWakeCount() != 1 {
			t.Fatalf("reopen replay reads=(%d snapshot, %d impact), unique wakes=%d; want one source read and one wake", fixture.runOnce.snapshots.calls, fixture.runOnce.impacts.calls, fixture.sink.uniqueWakeCount())
		}
		cursor, err := reopenedOutbox.Cursor(context.Background(), fixture.runOnce.entry.ID)
		if err != nil || cursor.Sequence != 1 || cursor.LastEventID == "" {
			t.Fatalf("Cursor(after recovery) = (%+v, %v), want durable synthetic cursor 1", cursor, err)
		}
		_ = reopenedOutbox.Close()
	})
}

type runOnceWakeFixture struct {
	runOnce      runOnceFixture
	consumer     *RunOnceWakeConsumer
	gate         *syntheticRunOnceGate
	wakeGate     *syntheticWakeGate
	outboxDisk   *syntheticWatchDisk
	registryDisk *syntheticRegistryDisk
	registryRepo *syntheticRegistryRepository
	outbox       *syntheticWatchRepository
	sink         *idempotentWatchSink
}

func newRunOnceWakeFixture(t *testing.T, baselineDigest, comparisonDigest string) runOnceWakeFixture {
	t.Helper()
	runOnce := newRunOnceFixture(t, baselineDigest, comparisonDigest)
	registryRepo, ok := runOnce.registry.repository.(*syntheticRegistryRepository)
	if !ok {
		t.Fatal("RunOnce fixture repository is not synthetic")
	}
	outboxDisk := newSyntheticWatchDisk()
	outbox := openSyntheticWatchRepository(outboxDisk)
	if err := outbox.Register(context.Background(), runOnce.entry.ID); err != nil {
		t.Fatalf("register synthetic outbox Watch: %v", err)
	}
	sink := newIdempotentWatchSink()
	repo := ReferenceRepository(outbox)
	references, err := NewReferenceConsumer(repo, sink)
	if err != nil {
		t.Fatalf("NewReferenceConsumer() error = %v", err)
	}
	gate := &syntheticRunOnceGate{state: StateActive}
	wakeGate := &syntheticWakeGate{allowed: true}
	consumer, err := NewRunOnceWakeConsumer(runOnce.scheduler, runOnce.registry, references, gate, wakeGate)
	if err != nil {
		t.Fatalf("NewRunOnceWakeConsumer() error = %v", err)
	}
	return runOnceWakeFixture{
		runOnce: runOnce, consumer: consumer, gate: gate, wakeGate: wakeGate,
		outboxDisk: outboxDisk, registryDisk: registryRepo.disk,
		registryRepo: registryRepo, outbox: outbox, sink: sink,
	}
}

func reopenRunOnceWakeConsumer(
	t *testing.T,
	fixture runOnceWakeFixture,
	gate WatchRunOnceActivityGate,
	wakeGate WatchReferenceWakeGate,
) (*RunOnceWakeConsumer, *syntheticWatchRepository) {
	t.Helper()
	if err := fixture.registryRepo.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fixture.outbox.Close(); err != nil {
		t.Fatal(err)
	}
	repository := openSyntheticRegistryRepository(fixture.registryDisk)
	registry, err := OpenRepositoryRegistry(context.Background(), repository)
	if err != nil {
		t.Fatalf("OpenRepositoryRegistry(after reopen) error = %v", err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	outbox := openSyntheticWatchRepository(fixture.outboxDisk)
	t.Cleanup(func() { _ = outbox.Close() })
	references, err := NewReferenceConsumer(outbox, fixture.sink)
	if err != nil {
		t.Fatal(err)
	}
	scheduler, err := NewRunOnceScheduler(registry, fixture.runOnce.verifier, fixture.runOnce.snapshots, fixture.runOnce.impacts)
	if err != nil {
		t.Fatal(err)
	}
	scheduler.now = fixture.runOnce.scheduler.now
	consumer, err := NewRunOnceWakeConsumer(scheduler, registry, references, gate, wakeGate)
	if err != nil {
		t.Fatal(err)
	}
	return consumer, outbox
}

type syntheticWakeGate struct {
	mu      sync.Mutex
	allowed bool
}

func (g *syntheticWakeGate) WithAuthorizedReferenceWake(ctx context.Context, _ ChangeReference, action func() error) error {
	if ctx == nil || action == nil {
		return ErrRunOnceWakeConsumerUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.allowed {
		return ErrRunOnceWakeConsentDenied
	}
	return action()
}

func (g *syntheticWakeGate) SetAllowed(allowed bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.allowed = allowed
}

type syntheticRunOnceGate struct {
	mu    sync.Mutex
	state string
}

func (g *syntheticRunOnceGate) WithActiveWatch(ctx context.Context, _ string, action func() error) error {
	if ctx == nil || action == nil {
		return ErrRunOnceWakeConsumerUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state != StateActive {
		return ErrStateConflict
	}
	return action()
}

func (g *syntheticRunOnceGate) SetState(state string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state = state
}

type cancelBeforePrepareRepository struct {
	ReferenceRepository
	cancel context.CancelFunc
	once   sync.Once
}

func (r *cancelBeforePrepareRepository) Prepare(ctx context.Context, reference ChangeReference) (Delivery, bool, error) {
	r.once.Do(r.cancel)
	if err := ctx.Err(); err != nil {
		return Delivery{}, false, err
	}
	return r.ReferenceRepository.Prepare(ctx, reference)
}
