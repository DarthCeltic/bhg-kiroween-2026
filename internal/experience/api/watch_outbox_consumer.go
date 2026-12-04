package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

const watchOutboxOperationTimeout = 3 * time.Second

var (
	ErrWatchOutboxConsumerUnavailable = errors.New("Watch outbox consumer is unavailable")
	ErrWatchOutboxAlreadyConfigured   = errors.New("Watch outbox consumer is already configured")
	errWatchOwnerSessionUnavailable   = errors.New("a live service-owned owner session is required for Watch wake grants")
	errWatchTransitionBlocked         = errors.New("Watch intake is paused or revoked")
)

type watchWakeGrantBinding struct {
	grantID string
	digest  string
	watchID string
}

type watchTransitionGate struct {
	blocked bool
	revoked bool
	active  int
	drained chan struct{}
}

// WatchOutboxConsumer connects the session Watch route to a reference-only
// outbox and the session-memory wake coordinator. It retains only opaque grant
// references and canonical digests. Its repository may persist synthetic grant
// records, but this does not qualify production grant verification or wake
// recovery.
type WatchOutboxConsumer struct {
	mu             sync.Mutex
	serviceOwnerID string
	queue          *outbox.Outbox
	grants         *authority.WatchWakeGrantEvaluator
	sink           outbox.WakeSink
	bindings       map[string]watchWakeGrantBinding
	gates          map[string]*watchTransitionGate
}

// NewWatchOutboxConsumer derives the owner binding from the service-owned
// owner manager and requires a repository that also persists Watch wake grants.
// Wake delivery still uses the existing session-memory coordinator.
func NewWatchOutboxConsumer(repository outbox.Repository, coordinator *agentcontext.WakeCoordinator, ownerManager *ownerauth.Manager) (*WatchOutboxConsumer, error) {
	grantStore, ok := repository.(outbox.WatchWakeGrantStore)
	if !ok || ownerManager == nil {
		return nil, ErrWatchOutboxConsumerUnavailable
	}
	serviceOwnerID, err := ownerManager.OwnerID()
	if err != nil {
		return nil, err
	}
	sink, err := outbox.NewWakeCoordinatorSink(coordinator)
	if err != nil {
		return nil, err
	}
	return newWatchOutboxConsumerWithGrantStore(repository, grantStore, sink, serviceOwnerID, time.Now)
}

func newWatchOutboxConsumerWithClock(repository outbox.Repository, sink outbox.WakeSink, serviceOwnerID string, now func() time.Time) (*WatchOutboxConsumer, error) {
	if sink == nil {
		return nil, ErrWatchOutboxConsumerUnavailable
	}
	grants, err := authority.NewWatchWakeGrantEvaluatorWithClock(serviceOwnerID, now)
	if err != nil {
		return nil, err
	}
	return newWatchOutboxConsumerWithGrants(repository, sink, grants, serviceOwnerID, now)
}

func newWatchOutboxConsumerWithGrantStore(
	repository outbox.Repository,
	grantStore outbox.WatchWakeGrantStore,
	sink outbox.WakeSink,
	serviceOwnerID string,
	now func() time.Time,
) (*WatchOutboxConsumer, error) {
	if sink == nil || grantStore == nil {
		return nil, ErrWatchOutboxConsumerUnavailable
	}
	grants, err := authority.NewWatchWakeGrantEvaluatorWithStore(serviceOwnerID, grantStore, now)
	if err != nil {
		return nil, err
	}
	return newWatchOutboxConsumerWithGrants(repository, sink, grants, serviceOwnerID, now)
}

func newWatchOutboxConsumerWithGrants(repository outbox.Repository, sink outbox.WakeSink, grants *authority.WatchWakeGrantEvaluator, serviceOwnerID string, now func() time.Time) (*WatchOutboxConsumer, error) {
	if sink == nil || grants == nil {
		return nil, ErrWatchOutboxConsumerUnavailable
	}
	queue, err := outbox.NewWithClock(repository, grants, now)
	if err != nil {
		return nil, err
	}
	return &WatchOutboxConsumer{
		serviceOwnerID: serviceOwnerID,
		queue:          queue,
		grants:         grants,
		sink:           sink,
		bindings:       make(map[string]watchWakeGrantBinding),
		gates:          make(map[string]*watchTransitionGate),
	}, nil
}

// SetWatchOutboxConsumer injects the repository-backed Watch consumer before
// the handler serves requests. Per-watch admission gates drain active route
// operations before pause or revocation, without holding the registry lock
// across repository or wake-sink work.
func (h *Handler) SetWatchOutboxConsumer(consumer *WatchOutboxConsumer) error {
	if h == nil || consumer == nil {
		return ErrWatchOutboxConsumerUnavailable
	}
	h.watchTransitionMu.Lock()
	defer h.watchTransitionMu.Unlock()
	if h.watchOutbox != nil && h.watchOutbox != consumer {
		return ErrWatchOutboxAlreadyConfigured
	}
	h.watchOutbox = consumer
	return nil
}

func (h *Handler) watchOutboxConsumer() *WatchOutboxConsumer {
	if h == nil {
		return nil
	}
	h.watchTransitionMu.RLock()
	defer h.watchTransitionMu.RUnlock()
	return h.watchOutbox
}

// BeginWatchTransition reserves one route-driven source or wake operation.
// The returned release function holds no mutex while repository I/O runs.
func (consumer *WatchOutboxConsumer) BeginWatchTransition(ownerID, watchID string) (func(), error) {
	if consumer == nil || consumer.grants == nil || watchID == "" {
		return nil, ErrWatchOutboxConsumerUnavailable
	}
	if ownerID != consumer.serviceOwnerID {
		return nil, authority.ErrWatchWakeGrantOwnerMismatch
	}
	consumer.mu.Lock()
	gate := consumer.gates[watchID]
	if gate == nil {
		gate = &watchTransitionGate{}
		consumer.gates[watchID] = gate
	}
	if gate.blocked || gate.revoked {
		consumer.mu.Unlock()
		return nil, errWatchTransitionBlocked
	}
	if gate.active == 0 {
		gate.drained = make(chan struct{})
	}
	gate.active++
	consumer.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			consumer.mu.Lock()
			gate.active--
			if gate.active == 0 {
				close(gate.drained)
				if !gate.blocked && consumer.gates[watchID] == gate {
					delete(consumer.gates, watchID)
				}
			}
			consumer.mu.Unlock()
		})
	}, nil
}

// BlockWatchTransitions prevents new route operations and waits for existing
// ones to finish before the registry changes state. It returns the prior gate
// state so a failed registry mutation can restore it.
func (consumer *WatchOutboxConsumer) BlockWatchTransitions(ctx context.Context, ownerID, watchID string) (bool, error) {
	if consumer == nil || consumer.grants == nil || ctx == nil || watchID == "" {
		return false, ErrWatchOutboxConsumerUnavailable
	}
	if ownerID != consumer.serviceOwnerID {
		return false, authority.ErrWatchWakeGrantOwnerMismatch
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	consumer.mu.Lock()
	gate := consumer.gates[watchID]
	if gate == nil {
		gate = &watchTransitionGate{}
		consumer.gates[watchID] = gate
	}
	wasBlocked := gate.blocked
	gate.blocked = true
	if gate.active == 0 {
		consumer.mu.Unlock()
		return wasBlocked, nil
	}
	drained := gate.drained
	consumer.mu.Unlock()

	select {
	case <-drained:
		return wasBlocked, nil
	case <-ctx.Done():
		consumer.restoreWatchTransitions(ownerID, watchID, wasBlocked)
		return wasBlocked, ctx.Err()
	}
}

// RestoreWatchTransitions restores the prior gate state after a failed state
// update. A permanently revoked gate cannot be reopened.
func (consumer *WatchOutboxConsumer) RestoreWatchTransitions(ownerID, watchID string, wasBlocked bool) {
	consumer.restoreWatchTransitions(ownerID, watchID, wasBlocked)
}

func (consumer *WatchOutboxConsumer) restoreWatchTransitions(ownerID, watchID string, wasBlocked bool) {
	if consumer == nil || ownerID != consumer.serviceOwnerID {
		return
	}
	consumer.mu.Lock()
	defer consumer.mu.Unlock()
	gate := consumer.gates[watchID]
	if gate == nil || gate.revoked {
		return
	}
	gate.blocked = wasBlocked
	if !gate.blocked && gate.active == 0 {
		delete(consumer.gates, watchID)
	}
}

// ConfirmWatchState records the successful route state transition in the
// in-memory admission gate. Revoked watches remain permanently blocked.
func (consumer *WatchOutboxConsumer) ConfirmWatchState(ownerID, watchID, state string) error {
	if consumer == nil || consumer.grants == nil || watchID == "" {
		return ErrWatchOutboxConsumerUnavailable
	}
	if ownerID != consumer.serviceOwnerID {
		return authority.ErrWatchWakeGrantOwnerMismatch
	}
	consumer.mu.Lock()
	defer consumer.mu.Unlock()
	gate := consumer.gates[watchID]
	if gate == nil {
		gate = &watchTransitionGate{}
		consumer.gates[watchID] = gate
	}
	switch state {
	case "active":
		if gate.revoked {
			return errWatchTransitionBlocked
		}
		gate.blocked = false
		if gate.active == 0 {
			delete(consumer.gates, watchID)
		}
	case "paused":
		gate.blocked = true
	case "revoked":
		gate.blocked = true
		gate.revoked = true
	default:
		return errWatchTransitionBlocked
	}
	return nil
}

// QueueWatchChange grants and enqueues one canonical Watch reference, then
// attempts bounded delivery. Exact retries reuse the original grant and
// outbox identity; changed content for the same logical event fails closed.
func (consumer *WatchOutboxConsumer) QueueWatchChange(ctx context.Context, ownerID string, change outbox.WatchChange) (bool, error) {
	if consumer == nil || consumer.queue == nil || consumer.grants == nil || consumer.sink == nil || ctx == nil {
		return false, ErrWatchOutboxConsumerUnavailable
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	boundedContext, cancel := context.WithTimeout(ctx, watchOutboxOperationTimeout)
	defer cancel()
	if err := boundedContext.Err(); err != nil {
		return false, err
	}
	if ownerID != consumer.serviceOwnerID {
		return false, authority.ErrWatchWakeGrantOwnerMismatch
	}
	eventID, digest, err := outbox.WatchChangeIdentity(change)
	if err != nil {
		return false, err
	}

	consumer.mu.Lock()
	if err := boundedContext.Err(); err != nil {
		consumer.mu.Unlock()
		return false, err
	}
	binding, exists := consumer.bindings[eventID]
	if exists && binding.digest != digest {
		consumer.mu.Unlock()
		return false, outbox.ErrEventConflict
	}
	if !exists {
		grantID, grantErr := consumer.grants.Grant(ownerID, eventID, digest)
		if grantErr != nil {
			consumer.mu.Unlock()
			return false, grantErr
		}
		binding = watchWakeGrantBinding{grantID: grantID, digest: digest, watchID: change.WatchID}
		consumer.bindings[eventID] = binding
	}
	consumer.mu.Unlock()

	event, duplicate, err := consumer.queue.Enqueue(boundedContext, binding.grantID, change)
	if err != nil {
		return duplicate, err
	}
	if event.EventID != eventID || event.ContentSHA256 != digest || event.GrantID != binding.grantID {
		return duplicate, outbox.ErrRepositoryCorrupt
	}
	_, err = consumer.queue.DeliverPending(boundedContext, consumer.sink, outbox.MaxDeliveryBatch)
	if errors.Is(err, agentcontext.ErrNoWakeSubscribers) {
		return duplicate, nil
	}
	return duplicate, err
}

// RevokeWatchWakeGrants revokes all event grants for one watch after the API
// gate has drained its route-driven queue and delivery operations.
func (consumer *WatchOutboxConsumer) RevokeWatchWakeGrants(ownerID, watchID string) error {
	if consumer == nil || consumer.grants == nil || watchID == "" {
		return ErrWatchOutboxConsumerUnavailable
	}
	if ownerID != consumer.serviceOwnerID {
		return authority.ErrWatchWakeGrantOwnerMismatch
	}
	consumer.mu.Lock()
	defer consumer.mu.Unlock()
	eventIDs := make([]string, 0, len(consumer.bindings))
	for eventID, binding := range consumer.bindings {
		if binding.watchID == watchID {
			eventIDs = append(eventIDs, eventID)
		}
	}
	sort.Strings(eventIDs)
	for _, eventID := range eventIDs {
		if err := consumer.grants.Revoke(ownerID, consumer.bindings[eventID].grantID); err != nil {
			return err
		}
	}
	return nil
}

func (*WatchOutboxConsumer) String() string {
	return "WatchOutboxConsumer{state:[redacted]}"
}

func (consumer *WatchOutboxConsumer) GoString() string {
	return consumer.String()
}

func (h *Handler) watchOutboxOwnerID(r *http.Request) (string, error) {
	if h == nil || r == nil {
		return "", ErrWatchOutboxConsumerUnavailable
	}
	workflow, ok := h.ownerSessions.(ownerSessionWorkflow)
	if !ok || workflow == nil {
		return "", errWatchOwnerSessionUnavailable
	}
	cookie, err := r.Cookie(ownerSessionCookieName)
	if err != nil || cookie.Value == "" {
		return "", errWatchOwnerSessionUnavailable
	}
	session, err := workflow.ResolveOwnerSession(r.Context(), cookie.Value)
	if err != nil || session.SessionID() == "" || session.OwnerID() == "" || !time.Now().Before(session.ExpiresAt()) {
		return "", errWatchOwnerSessionUnavailable
	}
	return session.OwnerID(), nil
}
