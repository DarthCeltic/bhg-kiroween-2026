package outbox

import (
	"context"
	"errors"
	"sync"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

type watchWakeCoordinator interface {
	ReceiveWatchSourceChanged(agentcontext.WatchSourceChangedInput) (agentcontext.WakeReceipt, error)
	FindWatchSourceChanged(agentcontext.WatchSourceChangedInput) (agentcontext.WakeReceipt, bool, error)
}

type wakeReceiptMetadata struct {
	contentSHA256     string
	wakeEventID       string
	wakePayloadSHA256 string
}

// WakeCoordinatorSink adapts the session-memory Watch wake coordinator to the
// reference-only outbox sink. It retains only event identity and digest receipt
// metadata; it does not make coordinator state durable across process restart.
type WakeCoordinatorSink struct {
	coordinator watchWakeCoordinator
	mu          sync.Mutex
	receipts    map[string]wakeReceiptMetadata
}

var _ WakeSink = (*WakeCoordinatorSink)(nil)

// NewWakeCoordinatorSink creates an in-process sink for one Watch coordinator.
// This does not provide restart-stable wake recovery or production grant checks.
func NewWakeCoordinatorSink(coordinator *agentcontext.WakeCoordinator) (*WakeCoordinatorSink, error) {
	if coordinator == nil {
		return nil, ErrWakeSinkUnavailable
	}
	return newWakeCoordinatorSink(coordinator), nil
}

func newWakeCoordinatorSink(coordinator watchWakeCoordinator) *WakeCoordinatorSink {
	return &WakeCoordinatorSink{
		coordinator: coordinator,
		receipts:    make(map[string]wakeReceiptMetadata),
	}
}

// DeliverWatchChange queues one exact Watch reference and returns only its
// session event ID and payload digest. Same-content retries reuse that receipt.
func (sink *WakeCoordinatorSink) DeliverWatchChange(ctx context.Context, eventID, digest string, change WatchChange) (WakeDelivery, error) {
	if sink == nil || sink.coordinator == nil || ctx == nil {
		return WakeDelivery{}, ErrWakeSinkUnavailable
	}
	if err := ctx.Err(); err != nil {
		return WakeDelivery{}, err
	}
	normalized, err := normalizeWatchChange(change)
	if err != nil || normalized != change {
		return WakeDelivery{}, ErrInvalidEvent
	}
	expectedEventID, expectedDigest := eventIdentity(change)
	if eventID != expectedEventID || digest != expectedDigest {
		return WakeDelivery{}, ErrEventConflict
	}
	input := watchCoordinatorInput(change)

	sink.mu.Lock()
	defer sink.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return WakeDelivery{}, err
	}
	if existing, ok := sink.receipts[eventID]; ok {
		if existing.contentSHA256 != digest {
			return WakeDelivery{}, ErrEventConflict
		}
		return wakeDeliveryFromMetadata(existing, true), nil
	}

	retained, found, err := sink.coordinator.FindWatchSourceChanged(input)
	if err != nil {
		return WakeDelivery{}, coordinatorSinkError(err)
	}
	if err := ctx.Err(); err != nil {
		return WakeDelivery{}, err
	}
	if found {
		metadata, err := wakeReceiptMetadataFromCoordinator(retained, change, eventID, digest)
		if err != nil {
			return WakeDelivery{}, err
		}
		sink.receipts[eventID] = metadata
		return wakeDeliveryFromMetadata(metadata, true), nil
	}

	if err := ctx.Err(); err != nil {
		return WakeDelivery{}, err
	}
	created, err := sink.coordinator.ReceiveWatchSourceChanged(input)
	if err != nil {
		return WakeDelivery{}, coordinatorSinkError(err)
	}
	metadata, err := wakeReceiptMetadataFromCoordinator(created, change, eventID, digest)
	if err != nil {
		return WakeDelivery{}, err
	}
	sink.receipts[eventID] = metadata
	return wakeDeliveryFromMetadata(metadata, created.Duplicate), nil
}

func watchCoordinatorInput(change WatchChange) agentcontext.WatchSourceChangedInput {
	return agentcontext.WatchSourceChangedInput{
		WatchID:           change.WatchID,
		BaselineVersionID: change.BaselineVersionID,
		BaselineSourceID:  change.BaselineSourceID,
		BaselineSHA256:    change.BaselineSHA256,
		CurrentVersionID:  change.CurrentVersionID,
		CurrentSourceID:   change.CurrentSourceID,
		CurrentSHA256:     change.CurrentSHA256,
	}
}

func wakeReceiptMetadataFromCoordinator(receipt agentcontext.WakeReceipt, change WatchChange, eventID, digest string) (wakeReceiptMetadata, error) {
	event := receipt.Event
	expectedEventID := "watch-change:" + eventID[len("watch-event:"):]
	if !validWakeEventID(event.ID) || !validDigest(event.PayloadHash) ||
		event.Kind != KindWatchSourceChanged || event.Source != SourceLocalWatch || !event.ReferenceOnly ||
		event.ExternalID != expectedEventID || event.ReferencedPayloadSHA256 != change.CurrentSHA256 || len(receipt.WakeRequests) == 0 {
		return wakeReceiptMetadata{}, ErrInvalidReceipt
	}
	return wakeReceiptMetadata{
		contentSHA256:     digest,
		wakeEventID:       event.ID,
		wakePayloadSHA256: event.PayloadHash,
	}, nil
}

func wakeDeliveryFromMetadata(metadata wakeReceiptMetadata, duplicate bool) WakeDelivery {
	return WakeDelivery{
		WakeEventID:       metadata.wakeEventID,
		WakePayloadSHA256: metadata.wakePayloadSHA256,
		Duplicate:         duplicate,
	}
}

func coordinatorSinkError(err error) error {
	if errors.Is(err, agentcontext.ErrInvalidEvent) {
		return ErrInvalidEvent
	}
	if errors.Is(err, agentcontext.ErrEventConflict) {
		return ErrEventConflict
	}
	if errors.Is(err, agentcontext.ErrNoWakeSubscribers) {
		return err
	}
	return errors.Join(ErrWakeSinkUnavailable, err)
}
