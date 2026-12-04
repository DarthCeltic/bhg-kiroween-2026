package outbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOutboxDeduplicatesExactReplayAndRejectsEventIDContentConflict(t *testing.T) {
	t.Parallel()
	fixture := newOutboxFixture(t)
	change := validWatchChange()
	fixture.grants.allow(testGrantID("exact"), change, fixture.now.Add(time.Hour))

	first, duplicate, err := fixture.outbox.Enqueue(context.Background(), testGrantID("exact"), change)
	if err != nil || duplicate || first.Status != StatusPending {
		t.Fatalf("Outbox.Enqueue(first exact Watch change) = (%+v, %t, %v), want pending, nonduplicate, nil", first, duplicate, err)
	}
	second, duplicate, err := fixture.outbox.Enqueue(context.Background(), testGrantID("exact"), change)
	if err != nil || !duplicate || second.EventID != first.EventID || second.ContentSHA256 != first.ContentSHA256 {
		t.Errorf("Outbox.Enqueue(exact replay) = (%+v, %t, %v), want same event/digest and duplicate", second, duplicate, err)
	}
	changed := change
	changed.BaselineSHA256 = strings.Repeat("c", 64)
	fixture.grants.allow(testGrantID("changed"), changed, fixture.now.Add(time.Hour))
	if _, _, err := fixture.outbox.Enqueue(context.Background(), testGrantID("changed"), changed); !errors.Is(err, ErrEventConflict) {
		t.Errorf("Outbox.Enqueue(same event ID with changed content digest) error = %v, want ErrEventConflict", err)
	}
	fixture.grants.allow(testGrantID("other"), change, fixture.now.Add(time.Hour))
	if _, _, err := fixture.outbox.Enqueue(context.Background(), testGrantID("other"), change); !errors.Is(err, ErrEventConflict) {
		t.Errorf("Outbox.Enqueue(same event with a different grant binding) error = %v, want ErrEventConflict", err)
	}
	pending, err := fixture.repository.Pending(context.Background(), MaxDeliveryBatch)
	if err != nil || len(pending) != 1 || pending[0].ContentSHA256 != first.ContentSHA256 || pending[0].GrantID != testGrantID("exact") {
		t.Errorf("Repository.Pending() after exact replay/conflicts = (%+v, %v), want one unchanged exact record", pending, err)
	}
}

func TestOutboxRecoversPendingDeliveryAfterReopeningSyntheticRepository(t *testing.T) {
	t.Parallel()
	fixture := newOutboxFixture(t)
	change := validWatchChange()
	fixture.grants.allow(testGrantID("reopen"), change, fixture.now.Add(time.Hour))
	record, _, err := fixture.outbox.Enqueue(context.Background(), testGrantID("reopen"), change)
	if err != nil {
		t.Fatalf("Outbox.Enqueue(before repository reopen) error = %v, want nil", err)
	}

	reopened, err := openSyntheticRepository(fixture.path)
	if err != nil {
		t.Fatalf("openSyntheticRepository(%q) after pending enqueue error = %v, want nil", fixture.path, err)
	}
	reopenedOutbox, err := NewWithClock(reopened, fixture.grants, func() time.Time { return fixture.now })
	if err != nil {
		t.Fatalf("NewWithClock(reopened repository) error = %v, want nil", err)
	}
	sink := newFakeWakeSink()
	results, err := reopenedOutbox.DeliverPending(context.Background(), sink, 10)
	if err != nil || len(results) != 1 || results[0].OutboxEventID != record.EventID || results[0].Duplicate {
		t.Fatalf("Outbox.DeliverPending(after reopen) = (%+v, %v), want one fresh delivery for %q", results, err, record.EventID)
	}
	if sink.callCount() != 1 {
		t.Errorf("WakeSink calls after pending recovery = %d, want 1", sink.callCount())
	}
	pending, err := reopened.Pending(context.Background(), 10)
	if err != nil || len(pending) != 0 {
		t.Errorf("Repository.Pending() after recovered delivery = (%+v, %v), want empty pending queue", pending, err)
	}
}

func TestOutboxRetriesUncertainDeliveryIdempotentlyAfterRepositoryReopen(t *testing.T) {
	t.Parallel()
	fixture := newOutboxFixture(t)
	change := validWatchChange()
	fixture.grants.allow(testGrantID("retry"), change, fixture.now.Add(time.Hour))
	if _, _, err := fixture.outbox.Enqueue(context.Background(), testGrantID("retry"), change); err != nil {
		t.Fatalf("Outbox.Enqueue(before uncertain delivery) error = %v, want nil", err)
	}
	fixture.repository.failMarkOnce = true
	sink := newFakeWakeSink()
	results, err := fixture.outbox.DeliverPending(context.Background(), sink, 10)
	if err == nil || len(results) != 0 || sink.callCount() != 1 {
		t.Fatalf("Outbox.DeliverPending(first receipt with failed mark) = (%+v, %v), sink calls %d; want repository error, no acknowledged result, one accepted sink call", results, err, sink.callCount())
	}
	if got := sink.storage.wakeCount(); got != 1 {
		t.Fatalf("synthetic durable sink wake count after lost acknowledgement = %d, want 1", got)
	}

	reopened, err := openSyntheticRepository(fixture.path)
	if err != nil {
		t.Fatalf("openSyntheticRepository(%q) after uncertain result error = %v, want nil", fixture.path, err)
	}
	reopenedOutbox, err := NewWithClock(reopened, fixture.grants, func() time.Time { return fixture.now })
	if err != nil {
		t.Fatalf("NewWithClock(reopened uncertain repository) error = %v, want nil", err)
	}
	restartedSink := reopenFakeWakeSink(sink.storage)
	results, err = reopenedOutbox.DeliverPending(context.Background(), restartedSink, 10)
	if err != nil || len(results) != 1 || !results[0].Duplicate || restartedSink.callCount() != 1 {
		t.Fatalf("Outbox.DeliverPending(replay after outbox/sink reopen) = (%+v, %v), restarted sink calls %d; want one deduplicated receipt", results, err, restartedSink.callCount())
	}
	if got := sink.storage.wakeCount(); got != 1 {
		t.Errorf("synthetic durable sink wake count after restart replay = %d, want exactly 1", got)
	}
	pending, err := reopened.Pending(context.Background(), 10)
	if err != nil || len(pending) != 0 {
		t.Errorf("Repository.Pending() after idempotent retry = (%+v, %v), want empty pending queue", pending, err)
	}
}

func TestOutboxRejectsExpiredOrRevokedGrantBeforeEnqueueAndDelivery(t *testing.T) {
	tests := []struct {
		name   string
		phase  string
		revoke bool
		expire bool
		want   error
	}{
		{name: "revoked before enqueue", phase: "enqueue", revoke: true, want: ErrGrantRevoked},
		{name: "expired before enqueue", phase: "enqueue", expire: true, want: ErrGrantExpired},
		{name: "revoked before delivery", phase: "delivery", revoke: true, want: ErrGrantRevoked},
		{name: "expired before delivery", phase: "delivery", expire: true, want: ErrGrantExpired},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := newOutboxFixture(t)
			change := validWatchChange()
			grantID := testGrantID(strings.ReplaceAll(test.name, " ", "_"))
			fixture.grants.allow(grantID, change, fixture.now.Add(time.Hour))
			if test.phase == "enqueue" {
				fixture.grants.setInactive(grantID, test.revoke, test.expire)
				if _, _, err := fixture.outbox.Enqueue(context.Background(), grantID, change); !errors.Is(err, ErrGrantDenied) || !errors.Is(err, test.want) {
					t.Errorf("Outbox.Enqueue(%s) error = %v, want ErrGrantDenied and %v", test.name, err, test.want)
				}
				pending, err := fixture.repository.Pending(context.Background(), 10)
				if err != nil || len(pending) != 0 {
					t.Errorf("Repository.Pending() after denied enqueue = (%+v, %v), want none", pending, err)
				}
				return
			}
			if _, _, err := fixture.outbox.Enqueue(context.Background(), grantID, change); err != nil {
				t.Fatalf("Outbox.Enqueue(active grant) error = %v, want nil", err)
			}
			fixture.grants.setInactive(grantID, test.revoke, test.expire)
			sink := newFakeWakeSink()
			if _, err := fixture.outbox.DeliverPending(context.Background(), sink, 10); !errors.Is(err, ErrGrantDenied) || !errors.Is(err, test.want) {
				t.Errorf("Outbox.DeliverPending(%s) error = %v, want ErrGrantDenied and %v", test.name, err, test.want)
			}
			if sink.callCount() != 0 {
				t.Errorf("WakeSink calls after denied delivery = %d, want 0", sink.callCount())
			}
			pending, err := fixture.repository.Pending(context.Background(), 10)
			if err != nil || len(pending) != 1 || pending[0].Status != StatusPending {
				t.Errorf("Repository.Pending() after denied delivery = (%+v, %v), want the blocked record retained", pending, err)
			}
		})
	}
}

func TestOutboxValidatesReferenceBeforeGrantOrRepository(t *testing.T) {
	tests := []struct {
		name   string
		change func(WatchChange) WatchChange
	}{
		{name: "malformed watch ID", change: func(change WatchChange) WatchChange { change.WatchID = "watch-invalid"; return change }},
		{name: "uppercase digest", change: func(change WatchChange) WatchChange { change.CurrentSHA256 = strings.Repeat("B", 64); return change }},
		{name: "same version IDs", change: func(change WatchChange) WatchChange {
			change.CurrentVersionID = change.BaselineVersionID
			return change
		}},
		{name: "same source digest", change: func(change WatchChange) WatchChange { change.CurrentSHA256 = change.BaselineSHA256; return change }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fixture := newOutboxFixture(t)
			if _, _, err := fixture.outbox.Enqueue(context.Background(), testGrantID("invalid"), test.change(validWatchChange())); !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("Outbox.Enqueue(%s) error = %v, want ErrInvalidEvent", test.name, err)
			}
			if fixture.grants.callCount() != 0 {
				t.Errorf("GrantVerifier calls for malformed %s = %d, want 0", test.name, fixture.grants.callCount())
			}
			pending, err := fixture.repository.Pending(context.Background(), 10)
			if err != nil || len(pending) != 0 {
				t.Errorf("Repository.Pending() after malformed %s = (%+v, %v), want none", test.name, pending, err)
			}
		})
	}
	t.Run("non-opaque grant identifier", func(t *testing.T) {
		t.Parallel()
		fixture := newOutboxFixture(t)
		if _, _, err := fixture.outbox.Enqueue(context.Background(), "synthetic-person@example.invalid", validWatchChange()); !errors.Is(err, ErrInvalidEvent) {
			t.Errorf("Outbox.Enqueue(personal identifier as grant ID) error = %v, want ErrInvalidEvent", err)
		}
		if fixture.grants.callCount() != 0 {
			t.Errorf("GrantVerifier calls for personal grant identifier = %d, want 0", fixture.grants.callCount())
		}
	})
	t.Run("noncanonical grant namespace", func(t *testing.T) {
		t.Parallel()
		fixture := newOutboxFixture(t)
		if _, _, err := fixture.outbox.Enqueue(context.Background(), "owner_"+strings.Repeat("a", 32), validWatchChange()); !errors.Is(err, ErrInvalidEvent) {
			t.Errorf("Outbox.Enqueue(noncanonical grant namespace) error = %v, want ErrInvalidEvent", err)
		}
		if fixture.grants.callCount() != 0 {
			t.Errorf("GrantVerifier calls for noncanonical grant namespace = %d, want 0", fixture.grants.callCount())
		}
	})
}

func TestOutboxStoresOnlyWatchReferencesAndExcludesGmailAndSourceContent(t *testing.T) {
	t.Parallel()
	fixture := newOutboxFixture(t)
	change := validWatchChange()
	fixture.grants.allow(testGrantID("watch-only"), change, fixture.now.Add(time.Hour))
	record, _, err := fixture.outbox.Enqueue(context.Background(), testGrantID("watch-only"), change)
	if err != nil {
		t.Fatalf("Outbox.Enqueue(typed Watch change) error = %v, want nil", err)
	}
	if record.Kind != KindWatchSourceChanged || record.Source != SourceLocalWatch || record.Change != change {
		t.Fatalf("Outbox.Enqueue() record = %+v, want fixed Watch kind/source and exact typed references", record)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatalf("json.Marshal(reference-only outbox record) error = %v, want nil", err)
	}
	for _, forbidden := range []string{"gmail.connector", "source text", "synthetic-private-filename", "synthetic-private-quote", "subject", "body", "filename"} {
		if strings.Contains(strings.ToLower(string(encoded)), strings.ToLower(forbidden)) {
			t.Errorf("reference-only outbox record exposed forbidden field/value %q: %s", forbidden, encoded)
		}
	}
}

func TestWakeSinkReceivesStableIdentityAndOnlyWatchReferences(t *testing.T) {
	t.Parallel()
	fixture := newOutboxFixture(t)
	change := validWatchChange()
	fixture.grants.allow(testGrantID("typed-sink"), change, fixture.now.Add(time.Hour))
	if _, _, err := fixture.outbox.Enqueue(context.Background(), testGrantID("typed-sink"), change); err != nil {
		t.Fatalf("Outbox.Enqueue(before typed sink) error = %v, want nil", err)
	}
	sink := newFakeWakeSink()
	results, err := fixture.outbox.DeliverPending(context.Background(), sink, 10)
	if err != nil || len(results) != 1 || results[0].WakeEventID == "" {
		t.Fatalf("Outbox.DeliverPending(typed sink) = (%+v, %v), want one delivered wake", results, err)
	}
	eventID, digest, gotChange := sink.lastRequest()
	wantID, wantDigest := eventIdentity(change)
	if eventID != wantID || digest != wantDigest || gotChange != change {
		t.Errorf("WakeSink.DeliverWatchChange() = (%q, %q, %+v), want stable identity %q, digest %q, and typed reference %+v", eventID, digest, gotChange, wantID, wantDigest, change)
	}
	encoded, err := json.Marshal(gotChange)
	if err != nil {
		t.Fatalf("json.Marshal(WakeSink reference) error = %v, want nil", err)
	}
	for _, forbidden := range []string{"gmail.connector", "synthetic-private-filename", "synthetic-private-source-body", "synthetic-private-quote", "contact@example.invalid", "body", "subject", "filename"} {
		if strings.Contains(strings.ToLower(string(encoded)), strings.ToLower(forbidden)) {
			t.Errorf("WakeSink reference included forbidden content %q: %s", forbidden, encoded)
		}
	}
	changed := change
	changed.BaselineSHA256 = strings.Repeat("c", 64)
	changedID, changedDigest := eventIdentity(changed)
	if changedID != eventID {
		t.Fatalf("eventIdentity(changed Watch reference) = %q, want stable ID %q", changedID, eventID)
	}
	if _, err := sink.DeliverWatchChange(context.Background(), changedID, changedDigest, changed); !errors.Is(err, ErrEventConflict) {
		t.Errorf("WakeSink.DeliverWatchChange(same ID with changed digest) error = %v, want ErrEventConflict", err)
	}
	if got := sink.storage.wakeCount(); got != 1 {
		t.Errorf("synthetic durable sink wake count after conflicting digest = %d, want 1", got)
	}
}

type outboxFixture struct {
	path       string
	now        time.Time
	repository *syntheticRepository
	grants     *syntheticGrantVerifier
	outbox     *Outbox
}

func newOutboxFixture(t *testing.T) *outboxFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic-outbox.json")
	repository, err := openSyntheticRepository(path)
	if err != nil {
		t.Fatalf("openSyntheticRepository(%q) error = %v, want nil", path, err)
	}
	now := time.Date(2026, time.November, 4, 18, 0, 0, 0, time.UTC)
	grants := &syntheticGrantVerifier{now: func() time.Time { return now }, records: make(map[string]syntheticGrant)}
	outbox, err := NewWithClock(repository, grants, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewWithClock(synthetic repository and grant verifier) error = %v, want nil", err)
	}
	return &outboxFixture{path: path, now: now, repository: repository, grants: grants, outbox: outbox}
}

func validWatchChange() WatchChange {
	return WatchChange{
		WatchID:           "watch-11111111111111111111111111111111",
		BaselineVersionID: "version-11111111111111111111111111111111",
		BaselineSourceID:  "src_11111111111111111111111111111111",
		BaselineSHA256:    strings.Repeat("a", 64),
		CurrentVersionID:  "version-22222222222222222222222222222222",
		CurrentSourceID:   "src_22222222222222222222222222222222",
		CurrentSHA256:     strings.Repeat("b", 64),
	}
}

func testGrantID(label string) string {
	digest := sha256.Sum256([]byte(label))
	return "grant_" + hex.EncodeToString(digest[:16])
}

type syntheticGrant struct {
	eventID string
	digest  string
	expires time.Time
	revoked bool
}

type syntheticGrantVerifier struct {
	mu      sync.Mutex
	now     func() time.Time
	records map[string]syntheticGrant
	calls   int
}

func (verifier *syntheticGrantVerifier) allow(grantID string, change WatchChange, expires time.Time) {
	verifier.mu.Lock()
	eventID, digest := eventIdentity(change)
	verifier.records[grantID] = syntheticGrant{eventID: eventID, digest: digest, expires: expires}
	verifier.mu.Unlock()
}

func (verifier *syntheticGrantVerifier) setInactive(grantID string, revoked, expired bool) {
	verifier.mu.Lock()
	grant := verifier.records[grantID]
	grant.revoked = revoked
	if expired {
		grant.expires = verifier.now().Add(-time.Second)
	}
	verifier.records[grantID] = grant
	verifier.mu.Unlock()
}

func (verifier *syntheticGrantVerifier) WithActiveWatchWakeGrant(ctx context.Context, grantID, eventID, digest string, operation func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	verifier.mu.Lock()
	defer verifier.mu.Unlock()
	verifier.calls++
	grant, ok := verifier.records[grantID]
	if !ok || grant.eventID != eventID || grant.digest != digest {
		return ErrGrantDenied
	}
	if grant.revoked {
		return ErrGrantRevoked
	}
	if !verifier.now().Before(grant.expires) {
		return ErrGrantExpired
	}
	if operation == nil {
		return ErrGrantDenied
	}
	return operation()
}

func (verifier *syntheticGrantVerifier) callCount() int {
	verifier.mu.Lock()
	defer verifier.mu.Unlock()
	return verifier.calls
}

type fakeWakeSink struct {
	storage     *fakeWakeStorage
	mu          sync.Mutex
	calls       int
	lastEventID string
	lastDigest  string
	lastChange  WatchChange
}

type fakeWakeStorage struct {
	mu      sync.Mutex
	byEvent map[string]fakeWakeRecord
}

type fakeWakeRecord struct {
	digest   string
	delivery WakeDelivery
}

func newFakeWakeSink() *fakeWakeSink {
	return reopenFakeWakeSink(&fakeWakeStorage{byEvent: make(map[string]fakeWakeRecord)})
}

func reopenFakeWakeSink(storage *fakeWakeStorage) *fakeWakeSink {
	return &fakeWakeSink{storage: storage}
}

func (sink *fakeWakeSink) DeliverWatchChange(ctx context.Context, eventID, digest string, change WatchChange) (WakeDelivery, error) {
	if err := ctx.Err(); err != nil {
		return WakeDelivery{}, err
	}
	sink.mu.Lock()
	sink.calls++
	sink.lastEventID = eventID
	sink.lastDigest = digest
	sink.lastChange = change
	sink.mu.Unlock()

	expectedEventID, expectedDigest := eventIdentity(change)
	if eventID != expectedEventID || digest != expectedDigest {
		return WakeDelivery{}, ErrEventConflict
	}
	sink.storage.mu.Lock()
	defer sink.storage.mu.Unlock()
	if existing, ok := sink.storage.byEvent[eventID]; ok {
		if existing.digest != digest {
			return WakeDelivery{}, ErrEventConflict
		}
		delivery := existing.delivery
		delivery.Duplicate = true
		return delivery, nil
	}
	identity := sha256.Sum256([]byte(eventID + "\n" + digest))
	delivery := WakeDelivery{
		WakeEventID:       "evt_" + hex.EncodeToString(identity[:16]),
		WakePayloadSHA256: digest,
	}
	sink.storage.byEvent[eventID] = fakeWakeRecord{digest: digest, delivery: delivery}
	return delivery, nil
}

func (sink *fakeWakeSink) callCount() int {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	return sink.calls
}

func (sink *fakeWakeSink) lastRequest() (string, string, WatchChange) {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	return sink.lastEventID, sink.lastDigest, sink.lastChange
}

func (storage *fakeWakeStorage) wakeCount() int {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	return len(storage.byEvent)
}

type repositorySnapshot struct {
	Events []Event `json:"events"`
}

type syntheticRepository struct {
	path         string
	mu           sync.Mutex
	failMarkOnce bool
}

func openSyntheticRepository(path string) (*syntheticRepository, error) {
	repository := &syntheticRepository{path: path}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := repository.save(repositorySnapshot{Events: []Event{}}); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else if _, err := repository.load(); err != nil {
		return nil, err
	}
	return repository, nil
}

func (repository *syntheticRepository) Enqueue(ctx context.Context, event Event) (Event, bool, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, false, err
	}
	if err := validateEvent(event); err != nil || event.Status != StatusPending {
		return Event{}, false, ErrRepositoryCorrupt
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	snapshot, err := repository.load()
	if err != nil {
		return Event{}, false, err
	}
	for _, existing := range snapshot.Events {
		if existing.EventID != event.EventID {
			continue
		}
		if existing.ContentSHA256 != event.ContentSHA256 || existing.GrantID != event.GrantID || existing.Change != event.Change {
			return Event{}, false, ErrEventConflict
		}
		return cloneEvent(existing), true, nil
	}
	snapshot.Events = append(snapshot.Events, cloneEvent(event))
	if err := repository.save(snapshot); err != nil {
		return Event{}, false, err
	}
	return cloneEvent(event), false, nil
}

func (repository *syntheticRepository) Pending(ctx context.Context, limit int) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	snapshot, err := repository.load()
	if err != nil {
		return nil, err
	}
	pending := make([]Event, 0, len(snapshot.Events))
	for _, event := range snapshot.Events {
		if err := validateEvent(event); err != nil {
			return nil, err
		}
		if event.Status == StatusPending {
			pending = append(pending, cloneEvent(event))
		}
	}
	if limit < len(pending) {
		pending = pending[:limit]
	}
	return pending, nil
}

func (repository *syntheticRepository) MarkDelivered(ctx context.Context, eventID, digest string, receipt WakeDelivery, deliveredAt time.Time) (Event, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, err
	}
	if !validWakeDelivery(receipt) || deliveredAt.IsZero() {
		return Event{}, ErrInvalidReceipt
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()
	if repository.failMarkOnce {
		repository.failMarkOnce = false
		return Event{}, errors.New("synthetic repository acknowledgement failed")
	}
	snapshot, err := repository.load()
	if err != nil {
		return Event{}, err
	}
	for index, event := range snapshot.Events {
		if event.EventID != eventID {
			continue
		}
		if event.ContentSHA256 != digest {
			return Event{}, ErrEventConflict
		}
		if event.Status == StatusDelivered {
			if event.WakeEventID != receipt.WakeEventID || event.WakePayloadSHA256 != receipt.WakePayloadSHA256 {
				return Event{}, ErrEventConflict
			}
			return cloneEvent(event), nil
		}
		if event.Status != StatusPending {
			return Event{}, ErrRepositoryCorrupt
		}
		deliveredAt = deliveredAt.UTC()
		event.Status = StatusDelivered
		event.WakeEventID = receipt.WakeEventID
		event.WakePayloadSHA256 = receipt.WakePayloadSHA256
		event.WakeDuplicate = receipt.Duplicate
		event.DeliveredAt = &deliveredAt
		snapshot.Events[index] = event
		if err := repository.save(snapshot); err != nil {
			return Event{}, err
		}
		return cloneEvent(event), nil
	}
	return Event{}, ErrRepositoryCorrupt
}

func (repository *syntheticRepository) load() (repositorySnapshot, error) {
	content, err := os.ReadFile(repository.path)
	if err != nil {
		return repositorySnapshot{}, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(content)))
	decoder.DisallowUnknownFields()
	var snapshot repositorySnapshot
	if err := decoder.Decode(&snapshot); err != nil {
		return repositorySnapshot{}, errors.Join(ErrRepositoryCorrupt, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return repositorySnapshot{}, ErrRepositoryCorrupt
	}
	if snapshot.Events == nil {
		return repositorySnapshot{}, ErrRepositoryCorrupt
	}
	return snapshot, nil
}

func (repository *syntheticRepository) save(snapshot repositorySnapshot) error {
	if err := os.MkdirAll(filepath.Dir(repository.path), 0o700); err != nil {
		return err
	}
	content, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(repository.path), "synthetic-outbox-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(content); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, repository.path)
}
