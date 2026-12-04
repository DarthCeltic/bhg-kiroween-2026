package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/outbox"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	watchregistry "github.com/DarthCeltic/brain-housing-group/internal/watch"
)

func TestWatchOutboxConsumerQueuesExactReplayAndRejectsChangedContent(t *testing.T) {
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	repository := newAPIWatchOutboxRepository()
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("event-triage", []string{agentcontext.EventKindWatchSourceChanged}); err != nil {
		t.Fatalf("SetAgentSubscriptions() error = %v, want nil", err)
	}
	sink, err := outbox.NewWakeCoordinatorSink(wakes)
	if err != nil {
		t.Fatalf("NewWakeCoordinatorSink() error = %v, want nil", err)
	}
	consumer, err := newWatchOutboxConsumerWithClock(repository, sink, apiWatchOwnerID, func() time.Time { return now })
	if err != nil {
		t.Fatalf("newWatchOutboxConsumerWithClock() error = %v, want nil", err)
	}

	change := apiWatchChange()
	duplicate, err := consumer.QueueWatchChange(context.Background(), apiWatchOwnerID, change)
	if err != nil || duplicate {
		t.Fatalf("QueueWatchChange(first) = (%t, %v), want (false, nil)", duplicate, err)
	}
	duplicate, err = consumer.QueueWatchChange(context.Background(), apiWatchOwnerID, change)
	if err != nil || !duplicate {
		t.Fatalf("QueueWatchChange(exact replay) = (%t, %v), want (true, nil)", duplicate, err)
	}
	if len(repository.events) != 1 || len(wakes.Overview().Events) != 1 || len(wakes.Overview().WakeRequests) != 1 {
		t.Fatalf("exact replay left %d records, %d wake events, and %d requests; want one each", len(repository.events), len(wakes.Overview().Events), len(wakes.Overview().WakeRequests))
	}
	if _, err := consumer.QueueWatchChange(context.Background(), "bhg-owner:"+strings.Repeat("e", 64), change); !errors.Is(err, authority.ErrWatchWakeGrantOwnerMismatch) {
		t.Fatalf("QueueWatchChange(other owner) error = %v, want owner mismatch", err)
	}
	eventID, digest, err := outbox.WatchChangeIdentity(change)
	if err != nil {
		t.Fatalf("WatchChangeIdentity() error = %v, want nil", err)
	}
	stored := repository.events[eventID]
	if stored.Change != change || stored.ContentSHA256 != digest || stored.Status != outbox.StatusDelivered {
		t.Fatalf("stored outbox record = %#v; want exact reference, canonical digest, delivered receipt", stored)
	}

	changed := change
	changed.CurrentSHA256 = strings.Repeat("d", 64)
	if duplicate, err := consumer.QueueWatchChange(context.Background(), apiWatchOwnerID, changed); !errors.Is(err, outbox.ErrEventConflict) || duplicate {
		t.Fatalf("QueueWatchChange(changed content) = (%t, %v), want (false, ErrEventConflict)", duplicate, err)
	}
	if len(repository.events) != 1 || len(wakes.Overview().Events) != 1 || len(wakes.Overview().WakeRequests) != 1 {
		t.Fatalf("changed-content replay altered state: records=%d events=%d requests=%d", len(repository.events), len(wakes.Overview().Events), len(wakes.Overview().WakeRequests))
	}
}

func TestNewWatchOutboxConsumerRequiresAndUsesPersistentGrantStore(t *testing.T) {
	ownerManager, err := ownerauth.Open(filepath.Join(t.TempDir(), "owner-auth.sqlite"), "localhost", "http://localhost")
	if err != nil {
		t.Fatalf("ownerauth.Open(synthetic owner manager) error = %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := ownerManager.Close(); err != nil {
			t.Errorf("ownerauth.Manager.Close() error = %v", err)
		}
	})
	ownerID, err := ownerManager.OwnerID()
	if err != nil {
		t.Fatalf("OwnerID() error = %v, want nil", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("event-triage", []string{agentcontext.EventKindWatchSourceChanged}); err != nil {
		t.Fatalf("SetAgentSubscriptions() error = %v, want nil", err)
	}
	if _, err := NewWatchOutboxConsumer(newAPIWatchOutboxRepository(), wakes, ownerManager); !errors.Is(err, ErrWatchOutboxConsumerUnavailable) {
		t.Fatalf("NewWatchOutboxConsumer(memory-only repository) error = %v, want ErrWatchOutboxConsumerUnavailable", err)
	}

	repository := newAPIPersistedWatchOutboxRepository()
	consumer, err := NewWatchOutboxConsumer(repository, wakes, ownerManager)
	if err != nil {
		t.Fatalf("NewWatchOutboxConsumer(persistent grant repository) error = %v, want nil", err)
	}
	change := apiWatchChange()
	if duplicate, err := consumer.QueueWatchChange(context.Background(), ownerID, change); err != nil || duplicate {
		t.Fatalf("QueueWatchChange(first) = (%t, %v), want (false, nil)", duplicate, err)
	}
	if duplicate, err := consumer.QueueWatchChange(context.Background(), ownerID, change); err != nil || !duplicate {
		t.Fatalf("QueueWatchChange(exact replay) = (%t, %v), want (true, nil)", duplicate, err)
	}
	eventID, digest, err := outbox.WatchChangeIdentity(change)
	if err != nil {
		t.Fatalf("WatchChangeIdentity() error = %v, want nil", err)
	}
	repository.mu.Lock()
	storedEvent := cloneAPIWatchOutboxEvent(repository.events[eventID])
	repository.mu.Unlock()
	repository.grantMu.Lock()
	storedGrant, exists := repository.grants[storedEvent.GrantID]
	grantCount := len(repository.grants)
	repository.grantMu.Unlock()
	if !exists || storedEvent.EventID != eventID || storedEvent.ContentSHA256 != digest || storedGrant.OwnerID != ownerID || storedGrant.EventID != eventID || storedGrant.ContentSHA256 != digest || storedGrant.Revoked {
		t.Fatalf("persisted consumer binding = (event=%#v, grant=%#v, found=%t), want exact service owner/event/digest", storedEvent, storedGrant, exists)
	}
	if grantCount != 1 {
		t.Errorf("persisted grant count after exact replay = %d, want one", grantCount)
	}
	if err := consumer.RevokeWatchWakeGrants(ownerID, change.WatchID); err != nil {
		t.Fatalf("RevokeWatchWakeGrants() error = %v, want nil", err)
	}
	if _, err := consumer.QueueWatchChange(context.Background(), ownerID, change); !errors.Is(err, outbox.ErrGrantRevoked) {
		t.Errorf("QueueWatchChange(after persisted revoke) error = %v, want ErrGrantRevoked", err)
	}
}

func TestWatchOutboxRouteDeniesMissingServiceOwnerSessionBeforeRecording(t *testing.T) {
	store := evidence.NewStore()
	baseline, err := store.Import([]byte("SYNTHETIC baseline snapshot"), "synthetic-baseline.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(baseline) error = %v", err)
	}
	changed, err := store.Import([]byte("SYNTHETIC changed snapshot"), "synthetic-changed.txt", "text/plain", "", "")
	if err != nil {
		t.Fatalf("Import(changed) error = %v", err)
	}
	repository := newAPIWatchOutboxRepository()
	consumer, err := newWatchOutboxConsumerWithClock(repository, newAPIWatchOutboxSink(), apiWatchOwnerID, time.Now)
	if err != nil {
		t.Fatalf("newWatchOutboxConsumerWithClock() error = %v, want nil", err)
	}
	handler := &Handler{
		evidence:              store,
		wakes:                 agentcontext.NewWakeCoordinator(),
		ownerActionAuthorizer: continuityLifecycleTestAuthorizer{},
	}
	if err := handler.SetWatchOutboxConsumer(consumer); err != nil {
		t.Fatalf("SetWatchOutboxConsumer() error = %v, want nil", err)
	}
	mux := http.NewServeMux()
	handler.registerWatchSessionRegistryRoutes(mux)
	register := watchRegistryRequest(mux, http.MethodPost, "/api/v1/watch/session-sources", `{"label":"Synthetic agreement","source_id":"`+baseline.ID+`","expected_sha256":"`+baseline.SHA256+`"}`)
	if register.Code != http.StatusCreated {
		t.Fatalf("Register(baseline) status = %d body %s, want 201", register.Code, register.Body.String())
	}
	var registered watchSessionRegistryResponse
	if err := json.Unmarshal(register.Body.Bytes(), &registered); err != nil || registered.Watch == nil {
		t.Fatalf("Unmarshal(Register()) = (%#v, %v), want watch", registered, err)
	}

	path := "/api/v1/watch/session-sources/" + registered.Watch.ID + "/versions"
	add := watchRegistryRequest(mux, http.MethodPost, path, `{"expected_revision":1,"source_id":"`+changed.ID+`","expected_sha256":"`+changed.SHA256+`"}`)
	if add.Code != http.StatusConflict || !strings.Contains(add.Body.String(), "service-owned owner session") {
		t.Fatalf("AddVersion(no owner session) status = %d body %s, want owner denial", add.Code, add.Body.String())
	}
	list := watchRegistryRequest(mux, http.MethodGet, "/api/v1/watch/session-sources", "")
	var listed watchSessionRegistryResponse
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil || len(listed.Watches) != 1 {
		t.Fatalf("Unmarshal(List()) = (%#v, %v), want one unchanged Watch", listed, err)
	}
	if listed.Watches[0].CurrentVersion != 1 || len(repository.events) != 0 {
		t.Fatalf("owner-denied request changed version to %d or created %d outbox records", listed.Watches[0].CurrentVersion, len(repository.events))
	}
}

func TestWatchOutboxConsumerRevocationAndExpiryFailClosed(t *testing.T) {
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	change := apiWatchChange()
	consumer, err := newWatchOutboxConsumerWithClock(newAPIWatchOutboxRepository(), newAPIWatchOutboxSink(), apiWatchOwnerID, func() time.Time { return now })
	if err != nil {
		t.Fatalf("newWatchOutboxConsumerWithClock(revocation) error = %v, want nil", err)
	}
	if _, err := consumer.QueueWatchChange(context.Background(), apiWatchOwnerID, change); err != nil {
		t.Fatalf("QueueWatchChange(before revoke) error = %v, want nil", err)
	}
	if err := consumer.RevokeWatchWakeGrants(apiWatchOwnerID, change.WatchID); err != nil {
		t.Fatalf("RevokeWatchWakeGrants() error = %v, want nil", err)
	}
	if _, err := consumer.QueueWatchChange(context.Background(), apiWatchOwnerID, change); !errors.Is(err, outbox.ErrGrantRevoked) {
		t.Fatalf("QueueWatchChange(after revoke) error = %v, want ErrGrantRevoked", err)
	}
	if err := consumer.RevokeWatchWakeGrants("bhg-owner:"+strings.Repeat("e", 64), change.WatchID); !errors.Is(err, authority.ErrWatchWakeGrantOwnerMismatch) {
		t.Fatalf("RevokeWatchWakeGrants(other owner) error = %v, want owner mismatch", err)
	}

	expiring, err := newWatchOutboxConsumerWithClock(newAPIWatchOutboxRepository(), newAPIWatchOutboxSink(), apiWatchOwnerID, func() time.Time { return now })
	if err != nil {
		t.Fatalf("newWatchOutboxConsumerWithClock(expiry) error = %v, want nil", err)
	}
	if _, err := expiring.QueueWatchChange(context.Background(), apiWatchOwnerID, change); err != nil {
		t.Fatalf("QueueWatchChange(before expiry) error = %v, want nil", err)
	}
	now = now.Add(authority.WatchWakeGrantLifetime + time.Second)
	if _, err := expiring.QueueWatchChange(context.Background(), apiWatchOwnerID, change); !errors.Is(err, outbox.ErrGrantExpired) {
		t.Fatalf("QueueWatchChange(after expiry) error = %v, want ErrGrantExpired", err)
	}
}

func TestWatchOutboxConsumerAdmissionGateTracksPauseAndRevocation(t *testing.T) {
	consumer, err := newWatchOutboxConsumerWithClock(newAPIWatchOutboxRepository(), newAPIWatchOutboxSink(), apiWatchOwnerID, time.Now)
	if err != nil {
		t.Fatalf("newWatchOutboxConsumerWithClock() error = %v, want nil", err)
	}
	watchID := apiWatchChange().WatchID
	if err := consumer.ConfirmWatchState(apiWatchOwnerID, watchID, "paused"); err != nil {
		t.Fatalf("ConfirmWatchState(paused) error = %v, want nil", err)
	}
	if release, err := consumer.BeginWatchTransition(apiWatchOwnerID, watchID); !errors.Is(err, errWatchTransitionBlocked) || release != nil {
		t.Fatalf("BeginWatchTransition(paused) returned release=%t and error=%v, want no release and blocked", release != nil, err)
	}
	if err := consumer.ConfirmWatchState(apiWatchOwnerID, watchID, "active"); err != nil {
		t.Fatalf("ConfirmWatchState(active) error = %v, want nil", err)
	}
	release, err := consumer.BeginWatchTransition(apiWatchOwnerID, watchID)
	if err != nil {
		t.Fatalf("BeginWatchTransition(active) error = %v, want nil", err)
	}
	release()
	if err := consumer.ConfirmWatchState(apiWatchOwnerID, watchID, "revoked"); err != nil {
		t.Fatalf("ConfirmWatchState(revoked) error = %v, want nil", err)
	}
	if release, err := consumer.BeginWatchTransition(apiWatchOwnerID, watchID); !errors.Is(err, errWatchTransitionBlocked) || release != nil {
		t.Fatalf("BeginWatchTransition(revoked) returned release=%t and error=%v, want no release and blocked", release != nil, err)
	}
	if err := consumer.ConfirmWatchState(apiWatchOwnerID, watchID, "active"); !errors.Is(err, errWatchTransitionBlocked) {
		t.Fatalf("ConfirmWatchState(reopen revoked) error = %v, want blocked", err)
	}
}

func TestOutboxWatchChangePreservesExactRegistryReferences(t *testing.T) {
	entry := watchregistry.SessionWatch{ID: "watch-" + strings.Repeat("1", 32)}
	previous := watchregistry.SourceVersion{
		VersionID: "version-" + strings.Repeat("2", 32), SourceID: "src_" + strings.Repeat("3", 32), SHA256: strings.Repeat("a", 64),
	}
	current := watchregistry.SourceVersion{
		VersionID: "version-" + strings.Repeat("4", 32), SourceID: "src_" + strings.Repeat("5", 32), SHA256: strings.Repeat("b", 64),
	}
	want := outbox.WatchChange{
		WatchID: entry.ID, BaselineVersionID: previous.VersionID, BaselineSourceID: previous.SourceID, BaselineSHA256: previous.SHA256,
		CurrentVersionID: current.VersionID, CurrentSourceID: current.SourceID, CurrentSHA256: current.SHA256,
	}
	if got := outboxWatchChange(entry, previous, current); got != want {
		t.Errorf("outboxWatchChange(entry, previous, current) = %#v, want %#v", got, want)
	}
}

const apiWatchOwnerID = "bhg-owner:" + "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

func apiWatchChange() outbox.WatchChange {
	return outbox.WatchChange{
		WatchID:           "watch-" + strings.Repeat("1", 32),
		BaselineVersionID: "version-" + strings.Repeat("2", 32),
		BaselineSourceID:  "src_" + strings.Repeat("3", 32),
		BaselineSHA256:    strings.Repeat("a", 64),
		CurrentVersionID:  "version-" + strings.Repeat("4", 32),
		CurrentSourceID:   "src_" + strings.Repeat("5", 32),
		CurrentSHA256:     strings.Repeat("b", 64),
	}
}

type apiWatchOutboxRepository struct {
	mu     sync.Mutex
	events map[string]outbox.Event
	order  []string
}

func newAPIWatchOutboxRepository() *apiWatchOutboxRepository {
	return &apiWatchOutboxRepository{events: make(map[string]outbox.Event)}
}

type apiPersistedWatchOutboxRepository struct {
	*apiWatchOutboxRepository
	grantMu sync.Mutex
	grants  map[string]outbox.WatchWakeGrant
}

func newAPIPersistedWatchOutboxRepository() *apiPersistedWatchOutboxRepository {
	return &apiPersistedWatchOutboxRepository{
		apiWatchOutboxRepository: newAPIWatchOutboxRepository(),
		grants:                   make(map[string]outbox.WatchWakeGrant),
	}
}

func (repository *apiPersistedWatchOutboxRepository) CreateWatchWakeGrant(ctx context.Context, grant outbox.WatchWakeGrant) error {
	if ctx == nil {
		return outbox.ErrRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if grant.Validate() != nil || grant.Revoked {
		return outbox.ErrInvalidGrant
	}
	repository.grantMu.Lock()
	defer repository.grantMu.Unlock()
	if current, exists := repository.grants[grant.GrantID]; exists {
		if !sameAPIWatchWakeGrant(current, grant) {
			return outbox.ErrGrantConflict
		}
		return nil
	}
	repository.grants[grant.GrantID] = grant
	return nil
}

func (repository *apiPersistedWatchOutboxRepository) WithActiveWatchWakeGrant(
	ctx context.Context,
	grantID, ownerID, eventID, digest string,
	now time.Time,
	operation func() error,
) error {
	if ctx == nil || operation == nil {
		return outbox.ErrInvalidGrant
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if (outbox.WatchWakeGrant{
		GrantID: grantID, OwnerID: ownerID, EventID: eventID, ContentSHA256: digest, ExpiresAt: now,
	}).Validate() != nil {
		return outbox.ErrInvalidGrant
	}
	repository.grantMu.Lock()
	defer repository.grantMu.Unlock()
	grant, exists := repository.grants[grantID]
	if !exists {
		return outbox.ErrGrantNotFound
	}
	if grant.OwnerID != ownerID {
		return outbox.ErrGrantOwnerMismatch
	}
	if grant.EventID != eventID || grant.ContentSHA256 != digest {
		return outbox.ErrEventConflict
	}
	if grant.Revoked {
		return outbox.ErrGrantRevoked
	}
	if !now.Before(grant.ExpiresAt) {
		return outbox.ErrGrantExpired
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return outbox.WrapWatchWakeGrantCallbackError(operation())
}

func (repository *apiPersistedWatchOutboxRepository) RevokeWatchWakeGrant(ctx context.Context, ownerID, grantID string) error {
	if ctx == nil {
		return outbox.ErrRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !outbox.ValidWatchWakeOwnerID(ownerID) || !outbox.ValidWatchWakeGrantID(grantID) {
		return outbox.ErrInvalidGrant
	}
	repository.grantMu.Lock()
	defer repository.grantMu.Unlock()
	grant, exists := repository.grants[grantID]
	if !exists {
		return outbox.ErrGrantNotFound
	}
	if grant.OwnerID != ownerID {
		return outbox.ErrGrantOwnerMismatch
	}
	grant.Revoked = true
	repository.grants[grantID] = grant
	return nil
}

func sameAPIWatchWakeGrant(first, second outbox.WatchWakeGrant) bool {
	return first.GrantID == second.GrantID && first.OwnerID == second.OwnerID && first.EventID == second.EventID &&
		first.ContentSHA256 == second.ContentSHA256 && first.ExpiresAt.Equal(second.ExpiresAt) && first.Revoked == second.Revoked
}

func (repository *apiWatchOutboxRepository) Enqueue(_ context.Context, event outbox.Event) (outbox.Event, bool, error) {
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if current, exists := repository.events[event.EventID]; exists {
		if current.ContentSHA256 != event.ContentSHA256 || current.GrantID != event.GrantID || current.Change != event.Change {
			return outbox.Event{}, false, outbox.ErrEventConflict
		}
		return cloneAPIWatchOutboxEvent(current), true, nil
	}
	repository.events[event.EventID] = cloneAPIWatchOutboxEvent(event)
	repository.order = append(repository.order, event.EventID)
	return cloneAPIWatchOutboxEvent(event), false, nil
}

func (repository *apiWatchOutboxRepository) Pending(_ context.Context, limit int) ([]outbox.Event, error) {
	repository.mu.Lock()
	defer repository.mu.Unlock()
	events := make([]outbox.Event, 0, limit)
	for _, eventID := range repository.order {
		event := repository.events[eventID]
		if event.Status == outbox.StatusPending {
			events = append(events, cloneAPIWatchOutboxEvent(event))
			if len(events) == limit {
				break
			}
		}
	}
	return events, nil
}

func (repository *apiWatchOutboxRepository) MarkDelivered(_ context.Context, eventID, digest string, delivery outbox.WakeDelivery, deliveredAt time.Time) (outbox.Event, error) {
	repository.mu.Lock()
	defer repository.mu.Unlock()
	event, exists := repository.events[eventID]
	if !exists || event.ContentSHA256 != digest {
		return outbox.Event{}, outbox.ErrEventConflict
	}
	if event.Status == outbox.StatusDelivered {
		if event.WakeEventID != delivery.WakeEventID || event.WakePayloadSHA256 != delivery.WakePayloadSHA256 {
			return outbox.Event{}, outbox.ErrEventConflict
		}
		return cloneAPIWatchOutboxEvent(event), nil
	}
	deliveredAtCopy := deliveredAt
	event.Status = outbox.StatusDelivered
	event.WakeEventID = delivery.WakeEventID
	event.WakePayloadSHA256 = delivery.WakePayloadSHA256
	event.WakeDuplicate = delivery.Duplicate
	event.DeliveredAt = &deliveredAtCopy
	repository.events[eventID] = event
	return cloneAPIWatchOutboxEvent(event), nil
}

type apiWatchOutboxSink struct {
	deliveries int
	receipts   map[string]apiWatchOutboxReceipt
}

type apiWatchOutboxReceipt struct {
	digest   string
	delivery outbox.WakeDelivery
}

func newAPIWatchOutboxSink() *apiWatchOutboxSink {
	return &apiWatchOutboxSink{receipts: make(map[string]apiWatchOutboxReceipt)}
}

func (sink *apiWatchOutboxSink) DeliverWatchChange(ctx context.Context, eventID, digest string, _ outbox.WatchChange) (outbox.WakeDelivery, error) {
	if err := ctx.Err(); err != nil {
		return outbox.WakeDelivery{}, err
	}
	if receipt, exists := sink.receipts[eventID]; exists {
		if receipt.digest != digest {
			return outbox.WakeDelivery{}, outbox.ErrEventConflict
		}
		receipt.delivery.Duplicate = true
		return receipt.delivery, nil
	}
	eventSum := sha256.Sum256([]byte("wake:" + eventID))
	payloadSum := sha256.Sum256([]byte("payload:" + digest))
	receipt := outbox.WakeDelivery{
		WakeEventID:       "evt_" + hex.EncodeToString(eventSum[:16]),
		WakePayloadSHA256: hex.EncodeToString(payloadSum[:]),
	}
	sink.receipts[eventID] = apiWatchOutboxReceipt{digest: digest, delivery: receipt}
	sink.deliveries++
	return receipt, nil
}

func cloneAPIWatchOutboxEvent(event outbox.Event) outbox.Event {
	if event.DeliveredAt != nil {
		deliveredAt := *event.DeliveredAt
		event.DeliveredAt = &deliveredAt
	}
	return event
}
