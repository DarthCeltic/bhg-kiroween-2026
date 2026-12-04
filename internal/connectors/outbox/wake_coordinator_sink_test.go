package outbox

import (
	"context"
	"errors"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestWakeCoordinatorSinkQueuesOneReferenceAndReplaysReceipt(t *testing.T) {
	t.Parallel()
	wakes, sink := newSubscribedWakeCoordinatorSink(t)
	change := validWatchChange()
	eventID, digest := eventIdentity(change)

	first, err := sink.DeliverWatchChange(context.Background(), eventID, digest, change)
	if err != nil || first.Duplicate {
		t.Fatalf("WakeCoordinatorSink.DeliverWatchChange(first) = (%+v, %v), want new receipt", first, err)
	}
	second, err := sink.DeliverWatchChange(context.Background(), eventID, digest, change)
	if err != nil || !second.Duplicate || second.WakeEventID != first.WakeEventID || second.WakePayloadSHA256 != first.WakePayloadSHA256 {
		t.Fatalf("WakeCoordinatorSink.DeliverWatchChange(replay) = (%+v, %v), want same receipt marked duplicate", second, err)
	}

	overview := wakes.Overview()
	if len(overview.Events) != 1 || len(overview.WakeRequests) != 1 || overview.Runtime != "not_configured" {
		t.Fatalf("WakeCoordinator.Overview() = %d events, %d wakes, runtime %q; want one session event and wake, runtime not configured", len(overview.Events), len(overview.WakeRequests), overview.Runtime)
	}
	event := overview.Events[0]
	if event.ID != first.WakeEventID || event.PayloadHash != first.WakePayloadSHA256 || !event.ReferenceOnly || event.ReferencedPayloadSHA256 != change.CurrentSHA256 ||
		event.Kind != KindWatchSourceChanged || event.Source != SourceLocalWatch || overview.WakeRequests[0].EventID != event.ID {
		t.Errorf("coordinator event or wake does not match redacted receipt: event=%+v wake=%+v receipt=%+v", event, overview.WakeRequests[0], first)
	}
	if len(sink.receipts) != 1 {
		t.Errorf("sink retained %d receipt entries, want one redacted metadata entry", len(sink.receipts))
	}
}

func TestWakeCoordinatorSinkRejectsDigestAndContentMismatch(t *testing.T) {
	t.Parallel()
	wakes, sink := newSubscribedWakeCoordinatorSink(t)
	change := validWatchChange()
	eventID, digest := eventIdentity(change)
	if _, err := sink.DeliverWatchChange(context.Background(), eventID, digest, change); err != nil {
		t.Fatalf("WakeCoordinatorSink.DeliverWatchChange(first) error = %v, want nil", err)
	}

	if _, err := sink.DeliverWatchChange(context.Background(), eventID, "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", change); !errors.Is(err, ErrEventConflict) {
		t.Errorf("WakeCoordinatorSink.DeliverWatchChange(wrong digest) error = %v, want ErrEventConflict", err)
	}
	changed := change
	changed.BaselineSHA256 = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	changedEventID, changedDigest := eventIdentity(changed)
	if changedEventID != eventID {
		t.Fatalf("eventIdentity(changed reference) = %q, want stable event ID %q", changedEventID, eventID)
	}
	if _, err := sink.DeliverWatchChange(context.Background(), changedEventID, changedDigest, changed); !errors.Is(err, ErrEventConflict) {
		t.Errorf("WakeCoordinatorSink.DeliverWatchChange(changed reference) error = %v, want ErrEventConflict", err)
	}

	// A second sink uses the coordinator lookup to reject changed content too.
	secondSink, err := NewWakeCoordinatorSink(wakes)
	if err != nil {
		t.Fatalf("NewWakeCoordinatorSink(second sink) error = %v, want nil", err)
	}
	if _, err := secondSink.DeliverWatchChange(context.Background(), changedEventID, changedDigest, changed); !errors.Is(err, ErrEventConflict) {
		t.Errorf("second sink DeliverWatchChange(changed reference) error = %v, want ErrEventConflict", err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Errorf("WakeCoordinator.Overview() after conflicts = %d events, %d wakes; want unchanged single event/wake", len(overview.Events), len(overview.WakeRequests))
	}
}

func TestWakeCoordinatorSinkRequiresSubscribersAndRetriesAfterSubscription(t *testing.T) {
	t.Parallel()
	wakes := agentcontext.NewWakeCoordinator()
	sink, err := NewWakeCoordinatorSink(wakes)
	if err != nil {
		t.Fatalf("NewWakeCoordinatorSink() error = %v, want nil", err)
	}
	change := validWatchChange()
	eventID, digest := eventIdentity(change)
	if _, err := sink.DeliverWatchChange(context.Background(), eventID, digest, change); !errors.Is(err, agentcontext.ErrNoWakeSubscribers) {
		t.Fatalf("WakeCoordinatorSink.DeliverWatchChange(no subscriber) error = %v, want ErrNoWakeSubscribers", err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("WakeCoordinator.Overview() after no-subscriber attempt = %d events, %d wakes; want none", len(overview.Events), len(overview.WakeRequests))
	}
	if len(sink.receipts) != 0 {
		t.Fatalf("sink retained %d receipts after no-subscriber attempt, want none", len(sink.receipts))
	}
	if _, err := wakes.SetAgentSubscriptions("event-triage", []string{KindWatchSourceChanged}); err != nil {
		t.Fatalf("WakeCoordinator.SetAgentSubscriptions() error = %v, want nil", err)
	}
	if receipt, err := sink.DeliverWatchChange(context.Background(), eventID, digest, change); err != nil || receipt.WakeEventID == "" || receipt.Duplicate {
		t.Errorf("WakeCoordinatorSink.DeliverWatchChange(after subscription) = (%+v, %v), want new queued receipt", receipt, err)
	}
}

func TestWakeCoordinatorSinkHonorsCancellationBeforeQueueing(t *testing.T) {
	t.Parallel()
	wakes, sink := newSubscribedWakeCoordinatorSink(t)
	change := validWatchChange()
	eventID, digest := eventIdentity(change)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sink.DeliverWatchChange(ctx, eventID, digest, change); !errors.Is(err, context.Canceled) {
		t.Fatalf("WakeCoordinatorSink.DeliverWatchChange(cancelled context) error = %v, want context.Canceled", err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Errorf("WakeCoordinator.Overview() after cancellation = %d events, %d wakes; want none", len(overview.Events), len(overview.WakeRequests))
	}
	if len(sink.receipts) != 0 {
		t.Errorf("sink retained %d receipts after cancellation, want none", len(sink.receipts))
	}

	inflightCtx, cancelDuringLookup := context.WithCancel(context.Background())
	coordinator := &cancellingWatchWakeCoordinator{cancel: cancelDuringLookup}
	inflightSink := newWakeCoordinatorSink(coordinator)
	if _, err := inflightSink.DeliverWatchChange(inflightCtx, eventID, digest, change); !errors.Is(err, context.Canceled) {
		t.Errorf("WakeCoordinatorSink.DeliverWatchChange(cancel during lookup) error = %v, want context.Canceled", err)
	}
	if coordinator.receiveCalls != 0 || len(inflightSink.receipts) != 0 {
		t.Errorf("coordinator receive calls after cancellation = %d, cached receipts %d; want no queue attempt or receipt", coordinator.receiveCalls, len(inflightSink.receipts))
	}
}

func TestWakeCoordinatorSinkReturnsCoordinatorFailuresWithoutCaching(t *testing.T) {
	t.Parallel()
	coordinatorErr := errors.New("synthetic coordinator failure")
	coordinator := &failingWatchWakeCoordinator{receiveErr: coordinatorErr}
	sink := newWakeCoordinatorSink(coordinator)
	change := validWatchChange()
	eventID, digest := eventIdentity(change)
	if _, err := sink.DeliverWatchChange(context.Background(), eventID, digest, change); !errors.Is(err, coordinatorErr) || !errors.Is(err, ErrWakeSinkUnavailable) {
		t.Fatalf("WakeCoordinatorSink.DeliverWatchChange(coordinator failure) error = %v, want wrapped coordinator and sink errors", err)
	}
	if coordinator.findCalls != 1 || coordinator.receiveCalls != 1 || len(sink.receipts) != 0 {
		t.Errorf("coordinator calls = (%d find, %d receive), cached receipts %d; want one lookup, one failed receive, and no receipt", coordinator.findCalls, coordinator.receiveCalls, len(sink.receipts))
	}
}

func newSubscribedWakeCoordinatorSink(t *testing.T) (*agentcontext.WakeCoordinator, *WakeCoordinatorSink) {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("event-triage", []string{KindWatchSourceChanged}); err != nil {
		t.Fatalf("WakeCoordinator.SetAgentSubscriptions() error = %v, want nil", err)
	}
	sink, err := NewWakeCoordinatorSink(wakes)
	if err != nil {
		t.Fatalf("NewWakeCoordinatorSink() error = %v, want nil", err)
	}
	return wakes, sink
}

type failingWatchWakeCoordinator struct {
	findCalls    int
	receiveCalls int
	findErr      error
	receiveErr   error
}

type cancellingWatchWakeCoordinator struct {
	cancel       context.CancelFunc
	receiveCalls int
}

func (coordinator *cancellingWatchWakeCoordinator) FindWatchSourceChanged(agentcontext.WatchSourceChangedInput) (agentcontext.WakeReceipt, bool, error) {
	coordinator.cancel()
	return agentcontext.WakeReceipt{}, false, nil
}

func (coordinator *cancellingWatchWakeCoordinator) ReceiveWatchSourceChanged(agentcontext.WatchSourceChangedInput) (agentcontext.WakeReceipt, error) {
	coordinator.receiveCalls++
	return agentcontext.WakeReceipt{}, nil
}

func (coordinator *failingWatchWakeCoordinator) FindWatchSourceChanged(agentcontext.WatchSourceChangedInput) (agentcontext.WakeReceipt, bool, error) {
	coordinator.findCalls++
	return agentcontext.WakeReceipt{}, false, coordinator.findErr
}

func (coordinator *failingWatchWakeCoordinator) ReceiveWatchSourceChanged(agentcontext.WatchSourceChangedInput) (agentcontext.WakeReceipt, error) {
	coordinator.receiveCalls++
	return agentcontext.WakeReceipt{}, coordinator.receiveErr
}
