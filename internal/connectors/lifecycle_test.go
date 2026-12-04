package connectors

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticMailboxConnectSyncNormalizesAndRetainsProvenance(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	manager, err := NewSyntheticMailboxManager(wakes)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManager() error = %v, want nil", err)
	}
	if got, err := manager.Connect(context.Background()); err != nil || got.State != StateConnected || !got.SessionOnly || got.ReplayPersistence != ReplayPersistenceSessionOnly || got.CredentialsLoaded {
		t.Fatalf("Manager.Connect() = (%+v, %v), want connected process-only synthetic state with no credentials", got, err)
	}
	receipt, err := manager.Sync(context.Background())
	if err != nil {
		t.Fatalf("Manager.Sync() error = %v, want nil", err)
	}
	if receipt.Accepted != 1 || receipt.Duplicates != 0 || len(receipt.Events) != 1 {
		t.Fatalf("Manager.Sync() counts = accepted %d, duplicates %d, events %d; want 1, 0, 1", receipt.Accepted, receipt.Duplicates, len(receipt.Events))
	}
	event, err := wakes.EventByID(receipt.Events[0].EventID)
	if err != nil {
		t.Fatalf("WakeCoordinator.EventByID(%q) error = %v, want nil", receipt.Events[0].EventID, err)
	}
	if event.Kind != SyntheticEventKind || event.Source != SyntheticEventSource || event.Trust != "untrusted_event_content" || event.ExternalID != "synthetic-mailbox-message-001" {
		t.Errorf("normalized event = %+v, want kind %q, source %q, untrusted content, and the synthetic external ID", event, SyntheticEventKind, SyntheticEventSource)
	}
	provenance, ok := manager.Provenance(event.ID)
	if !ok || provenance.ConnectorID != SyntheticMailboxID || provenance.ExternalID != event.ExternalID || provenance.PayloadSHA != event.PayloadHash || provenance.EventID != event.ID {
		t.Errorf("Manager.Provenance(%q) = (%+v, %t), want matching connector, source ID, digest, and event ID", event.ID, provenance, ok)
	}
	snapshot := manager.Snapshot()
	if snapshot.AcceptedEventCount != 1 || snapshot.State != StateConnected || snapshot.Permission != PermissionGranted || !snapshot.CursorAvailable || !snapshot.SessionOnly || snapshot.ReplayPersistence != ReplayPersistenceSessionOnly || snapshot.CredentialsLoaded {
		t.Errorf("Manager.Snapshot() = %+v, want one session-only synthetic event and replay cursor with no credentials", snapshot)
	}
}

func TestManagerRefreshStatusTracksProviderRevocationAndExpiryWithoutSync(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		permission PermissionState
		wantState  State
		wantError  string
	}{
		{name: "revoked", permission: PermissionRevoked, wantState: StateRevoked, wantError: "permission_revoked"},
		{name: "expired", permission: PermissionExpired, wantState: StateExpired, wantError: "permission_expired"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			manager, err := NewSyntheticMailboxManager(agentcontext.NewWakeCoordinator())
			if err != nil {
				t.Fatalf("NewSyntheticMailboxManager() error = %v", err)
			}
			if _, err := manager.Connect(context.Background()); err != nil {
				t.Fatalf("Manager.Connect() error = %v", err)
			}
			manager.provider.(*syntheticMailbox).setPermissionForTest(testCase.permission)

			snapshot, err := manager.RefreshStatus(context.Background())
			if err != nil || snapshot.State != testCase.wantState || snapshot.Permission != testCase.permission || snapshot.LastErrorCode != testCase.wantError {
				t.Fatalf("Manager.RefreshStatus() = (%+v, %v), want current %s permission without a sync", snapshot, err, testCase.permission)
			}
			if snapshot.AcceptedEventCount != 0 || snapshot.CursorAvailable {
				t.Errorf("status refresh changed connector data: %+v; want no sync, event, or cursor mutation", snapshot)
			}
		})
	}
}

func TestNormalizeAndValidateMessageCanonicalizesTimestampToUTC(t *testing.T) {
	occurredAt := time.Date(2026, time.November, 3, 8, 0, 0, 0, time.FixedZone("synthetic-offset", -4*60*60))
	normalized, err := normalizeAndValidateMessage(Message{
		Kind:       " " + SyntheticEventKind + " ",
		ExternalID: " synthetic-normalized-message-001 ",
		Cursor:     " synthetic-normalized-cursor-001 ",
		Subject:    " Synthetic normalized agreement ",
		Body:       "[SYNTHETIC FIXTURE] normalized body",
		OccurredAt: occurredAt,
	})
	if err != nil {
		t.Fatalf("normalizeAndValidateMessage(synthetic event) = (%+v, %v), want valid normalized message", normalized, err)
	}
	if normalized.Kind != SyntheticEventKind || normalized.ExternalID != "synthetic-normalized-message-001" ||
		normalized.Cursor != "synthetic-normalized-cursor-001" || normalized.Subject != "Synthetic normalized agreement" ||
		normalized.OccurredAt.Location() != time.UTC || !normalized.OccurredAt.Equal(occurredAt) {
		t.Fatalf("normalized message = %+v; want trimmed fields and the same instant in UTC", normalized)
	}
}

func TestManagerReferenceOnlySyncQueuesOpaqueWakeAndRechecksConnection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	wakes := agentcontext.NewWakeCoordinator()
	manager, err := NewSyntheticMailboxManager(wakes)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManager() error = %v, want nil", err)
	}
	if _, err := manager.Connect(ctx); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}

	first, err := manager.SyncReferenceOnly(ctx)
	if err != nil || first.Mode != "reference_only" || first.Accepted != 1 || first.Duplicates != 0 || len(first.Events) != 1 {
		t.Fatalf("Manager.SyncReferenceOnly(first) = (%+v, %v), want one reference-only wake", first, err)
	}
	event, err := wakes.EventByID(first.Events[0].EventID)
	if err != nil {
		t.Fatalf("WakeCoordinator.EventByID(%q) error = %v, want the queued wake", first.Events[0].EventID, err)
	}
	if !event.ReferenceOnly || event.Body != "" || event.ReferencedPayloadSHA256 == "" || event.ExternalID != "synthetic-mailbox-message-001" {
		t.Fatalf("reference-only event = %+v, want exact opaque source ID and digest without message body", event)
	}
	if strings.Contains(event.Subject+"\n"+event.Body, "BHG connector lifecycle sample") {
		t.Fatal("reference-only event contains synthetic message body text")
	}
	if first.Connector.AcceptedEventCount != 1 || !first.Connector.CursorAvailable {
		t.Fatalf("connector snapshot after reference-only sync = %+v, want one accepted event and an opaque cursor", first.Connector)
	}

	provider, ok := manager.provider.(*syntheticMailbox)
	if !ok {
		t.Fatal("manager provider is not the deterministic synthetic mailbox")
	}
	provider.replayNextFetch()
	replayed, err := manager.SyncReferenceOnly(ctx)
	if err != nil || replayed.Accepted != 0 || replayed.Duplicates != 1 || len(replayed.Events) != 1 || !replayed.Events[0].Duplicate {
		t.Fatalf("Manager.SyncReferenceOnly(replay) = (%+v, %v), want exact duplicate and no new wake", replayed, err)
	}
	if replayed.Connector.DuplicateEventCount != 1 {
		t.Fatalf("connector duplicate count after replay = %d, want 1", replayed.Connector.DuplicateEventCount)
	}

	if _, err := manager.Disconnect(ctx); err != nil {
		t.Fatalf("Manager.Disconnect() error = %v, want nil", err)
	}
	if _, err := manager.SyncReferenceOnly(ctx); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Manager.SyncReferenceOnly(disconnected) error = %v, want ErrNotConnected", err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 {
		t.Fatalf("WakeCoordinator.Overview() after replay and disconnect has %d events, want exactly one", len(overview.Events))
	}
}

func TestManagerReferenceOnlyCheckpointRetryAndReplayDoNotDuplicateScopedWake(t *testing.T) {
	ctx := context.Background()
	wakes := agentcontext.NewWakeCoordinator()
	repository := newFakeReferenceWakeRepository()
	manager, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository() = %v, want nil", err)
	}
	if _, err := manager.Connect(ctx); err != nil {
		t.Fatalf("Manager.Connect() = %v, want nil", err)
	}

	// The pending checkpoint succeeds and the scoped wake is dispatched, then
	// receipt persistence fails. The replay frontier must remain behind until
	// the exact wake receipt can be committed.
	repository.failCommitAt(2)
	uncertain, err := manager.SyncReferenceOnly(ctx)
	if !errors.Is(err, ErrReferenceWakeRepositoryUnavailable) || uncertain.Connector.CursorAvailable {
		t.Fatalf("Manager.SyncReferenceOnly(failed receipt checkpoint) = (%+v, %v), want unavailable with no advanced cursor", uncertain, err)
	}
	checkpoint := repository.storedCheckpoint()
	if checkpoint.Cursor != "" || len(checkpoint.Pending) != 1 || len(checkpoint.Seen) != 0 || checkpoint.Revision != 1 {
		t.Fatalf("checkpoint after failed receipt write = %+v; want pending reference and unchanged cursor", checkpoint)
	}
	firstWakeState := wakes.Overview()
	if len(firstWakeState.Events) != 1 || len(firstWakeState.WakeRequests) == 0 {
		t.Fatalf("wake state after ambiguous dispatch = events:%d wakes:%d; want one scoped synthetic wake", len(firstWakeState.Events), len(firstWakeState.WakeRequests))
	}

	recovered, err := manager.SyncReferenceOnly(ctx)
	if err != nil || recovered.Accepted != 0 || recovered.Duplicates != 1 || len(recovered.Events) != 1 || !recovered.Events[0].Duplicate {
		t.Fatalf("Manager.SyncReferenceOnly(pending recovery) = (%+v, %v), want the prior scoped wake as one duplicate receipt", recovered, err)
	}
	if !recovered.Connector.CursorAvailable || manager.Snapshot().AcceptedEventCount != 0 || manager.Snapshot().DuplicateEventCount != 1 {
		t.Fatalf("manager snapshot after successful recovery = %+v, want cursor advanced only after receipt persistence", manager.Snapshot())
	}

	provider, ok := manager.provider.(*syntheticMailbox)
	if !ok {
		t.Fatal("manager provider is not the deterministic synthetic mailbox")
	}
	provider.replayNextFetch()
	replayed, err := manager.SyncReferenceOnly(ctx)
	if err != nil || replayed.Accepted != 0 || replayed.Duplicates != 1 || len(replayed.Events) != 1 || !replayed.Events[0].Duplicate ||
		replayed.Events[0].EventID != recovered.Events[0].EventID {
		t.Fatalf("Manager.SyncReferenceOnly(exact replay) = (%+v, %v), want same event as one duplicate", replayed, err)
	}
	afterReplay := wakes.Overview()
	if len(afterReplay.Events) != len(firstWakeState.Events) || len(afterReplay.WakeRequests) != len(firstWakeState.WakeRequests) {
		t.Fatalf("wake state after exact replay = events:%d wakes:%d; want unchanged events:%d wakes:%d", len(afterReplay.Events), len(afterReplay.WakeRequests), len(firstWakeState.Events), len(firstWakeState.WakeRequests))
	}
	if final := repository.storedCheckpoint(); final.Cursor != "synthetic-cursor-001" || len(final.Seen) != 1 || len(final.Pending) != 0 || final.Accepted != 0 || final.Duplicates != 2 {
		t.Fatalf("final reference-wake checkpoint = %+v; want one retained event, two replay receipts, and committed cursor", final)
	}
}

func TestManagerReferenceOnlySyncRefusesExpiredAndRevokedPermission(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		permission PermissionState
		wantErr    error
		wantState  State
	}{
		{name: "expired", permission: PermissionExpired, wantErr: ErrPermissionExpired, wantState: StateExpired},
		{name: "revoked", permission: PermissionRevoked, wantErr: ErrPermissionRevoked, wantState: StateRevoked},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			wakes := agentcontext.NewWakeCoordinator()
			repository := newFakeReferenceWakeRepository()
			manager, err := NewSyntheticMailboxManagerWithReferenceWakeRepository(wakes, repository)
			if err != nil {
				t.Fatalf("NewSyntheticMailboxManagerWithReferenceWakeRepository() = %v, want nil", err)
			}
			if _, err := manager.Connect(ctx); err != nil {
				t.Fatalf("Manager.Connect() = %v, want nil", err)
			}
			manager.provider.(*syntheticMailbox).setPermissionForTest(testCase.permission)

			receipt, err := manager.SyncReferenceOnly(ctx)
			if !errors.Is(err, testCase.wantErr) || receipt.Connector.State != testCase.wantState || receipt.Connector.CursorAvailable {
				t.Fatalf("Manager.SyncReferenceOnly(%s) = (%+v, %v), want refusal, state %s, and no cursor", testCase.name, receipt, err, testCase.wantState)
			}
			if checkpoint := repository.storedCheckpoint(); checkpoint.Revision != 0 || checkpoint.Cursor != "" || len(checkpoint.Pending) != 0 || len(checkpoint.Seen) != 0 {
				t.Errorf("checkpoint after %s permission loss = %+v; want no persistence", testCase.name, checkpoint)
			}
			if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
				t.Errorf("wake state after %s permission loss = events:%d wakes:%d; want none", testCase.name, len(overview.Events), len(overview.WakeRequests))
			}
		})
	}
}

func TestSyntheticSourceReadRequiresExactReferenceAndLivePermission(t *testing.T) {
	t.Parallel()

	newFixture := func(t *testing.T) (*Manager, *syntheticMailbox, SourceReference) {
		t.Helper()
		wakes := agentcontext.NewWakeCoordinator()
		manager, err := NewSyntheticMailboxManager(wakes)
		if err != nil {
			t.Fatalf("NewSyntheticMailboxManager() error = %v, want nil", err)
		}
		if _, err := manager.Connect(context.Background()); err != nil {
			t.Fatalf("Manager.Connect() error = %v, want nil", err)
		}
		receipt, err := manager.Sync(context.Background())
		if err != nil || len(receipt.Events) != 1 {
			t.Fatalf("Manager.Sync() = (%+v, %v), want one event and nil error", receipt, err)
		}
		return manager, manager.provider.(*syntheticMailbox), SourceReference{
			ConnectorID: SyntheticMailboxID, AccountID: SyntheticAccountID,
			Source: SyntheticEventSource, EventID: receipt.Events[0].EventID,
			PayloadSHA256: receipt.Events[0].PayloadSHA256,
		}
	}

	t.Run("authorized exact event resolves synthetic content", func(t *testing.T) {
		manager, _, reference := newFixture(t)
		if err := manager.ValidateSourceReference(context.Background(), reference); err != nil {
			t.Fatalf("Manager.ValidateSourceReference(exact) error = %v, want nil", err)
		}
		content, err := manager.ResolveSource(context.Background(), reference)
		if err != nil {
			t.Fatalf("Manager.ResolveSource(exact) error = %v, want nil", err)
		}
		if content.EventID != reference.EventID || content.PayloadSHA256 != reference.PayloadSHA256 || content.Source != reference.Source || content.Body == "" || content.Trust != "untrusted_event_content" {
			t.Fatalf("Manager.ResolveSource(exact) = %+v, want the exact untrusted synthetic event content", content)
		}
	})

	for _, test := range []struct {
		name   string
		mutate func(*Manager, *syntheticMailbox, *SourceReference)
		want   error
	}{
		{name: "wrong connector account", mutate: func(_ *Manager, _ *syntheticMailbox, reference *SourceReference) {
			reference.AccountID = "another-account"
		}, want: ErrSourceReferenceMismatch},
		{name: "wrong source", mutate: func(_ *Manager, _ *syntheticMailbox, reference *SourceReference) { reference.Source = "another.source" }, want: ErrSourceReferenceMismatch},
		{name: "wrong payload digest", mutate: func(_ *Manager, _ *syntheticMailbox, reference *SourceReference) {
			reference.PayloadSHA256 = strings.Repeat("0", 64)
		}, want: ErrSourceReferenceMismatch},
		{name: "disconnected connector", mutate: func(manager *Manager, _ *syntheticMailbox, _ *SourceReference) {
			_, _ = manager.Disconnect(context.Background())
		}, want: ErrNotConnected},
		{name: "expired connector permission", mutate: func(_ *Manager, provider *syntheticMailbox, _ *SourceReference) {
			provider.setPermissionForTest(PermissionExpired)
		}, want: ErrPermissionExpired},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager, provider, reference := newFixture(t)
			test.mutate(manager, provider, &reference)
			if _, err := manager.ResolveSource(context.Background(), reference); !errors.Is(err, test.want) {
				t.Fatalf("Manager.ResolveSource(denied) error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestSyntheticMailboxManagerRejectsMissingWakeCoordinator(t *testing.T) {
	if manager, err := NewSyntheticMailboxManager(nil); manager != nil || !errors.Is(err, ErrInvalidConnector) {
		t.Fatalf("NewSyntheticMailboxManager(nil) = (%v, %v), want nil manager and ErrInvalidConnector", manager, err)
	}
}

func TestReplayUsesSameEventAndDoesNotMoveCursorBackwards(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	provider := newSyntheticMailbox()
	manager, err := NewManager(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManager() error = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	first, err := manager.Sync(context.Background())
	if err != nil {
		t.Fatalf("Manager.Sync(first) error = %v, want nil", err)
	}
	provider.replayNextFetch()
	second, err := manager.Sync(context.Background())
	if err != nil {
		t.Fatalf("Manager.Sync(replayed page) error = %v, want nil", err)
	}
	if second.Accepted != 0 || second.Duplicates != 1 || len(second.Events) != 1 || !second.Events[0].Duplicate || second.Events[0].EventID != first.Events[0].EventID {
		t.Errorf("Manager.Sync(replayed page) = %+v, want the original event as one duplicate and no new event", second)
	}
	if got := manager.Snapshot(); got.AcceptedEventCount != 1 || got.DuplicateEventCount != 1 || !got.CursorAvailable {
		t.Errorf("Manager.Snapshot() after replay = %+v, want accepted=1, duplicate=1, and retained cursor", got)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 2 {
		t.Errorf("WakeCoordinator.Overview() after replay has %d events and %d wakes, want 1 event and the original 2 wakes", len(overview.Events), len(overview.WakeRequests))
	}
}

func TestChangedReplayFailsWithoutAdvancingCursor(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	firstMessage := syntheticMessage("message-1", "cursor-1", "original synthetic body")
	provider := newSyntheticMailboxWithMessages([]Message{firstMessage})
	manager, err := NewManager(provider, wakes)
	if err != nil {
		t.Fatalf("NewManager() error = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("Manager.Sync(first page) error = %v, want nil", err)
	}
	provider.replaceMessagesForTest([]Message{syntheticMessage("message-1", "cursor-2", "changed synthetic body")})
	provider.replayNextFetch()
	if _, err := manager.Sync(context.Background()); !errors.Is(err, ErrReplayConflict) {
		t.Errorf("Manager.Sync(changed replay) error = %v, want ErrReplayConflict", err)
	}
	if got := manager.Snapshot(); got.CursorAvailable != true || got.LastErrorCode != "replay_conflict" || got.AcceptedEventCount != 1 {
		t.Errorf("Manager.Snapshot() after changed replay = %+v, want retained cursor, replay_conflict, accepted=1", got)
	}
	if manager.cursor != "cursor-1" {
		t.Errorf("Manager.cursor after changed replay = %q, want %q", manager.cursor, "cursor-1")
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 {
		t.Errorf("WakeCoordinator.Overview() after changed replay has %d events, want 1", len(overview.Events))
	}
}

func TestManagerSyncPreflightsChangedReplayBeforeAnyWake(t *testing.T) {
	ctx := context.Background()
	wakes := agentcontext.NewWakeCoordinator()
	first := syntheticMessage("message-1", "cursor-1", "original synthetic body")
	provider := newSyntheticMailboxWithMessages([]Message{first})
	manager, err := NewManager(provider, wakes)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	if _, err := manager.Connect(ctx); err != nil {
		t.Fatalf("Manager.Connect() error = %v", err)
	}
	initial, err := manager.Sync(ctx)
	if err != nil || initial.Accepted != 1 || len(initial.Events) != 1 {
		t.Fatalf("Manager.Sync(initial) = (%+v, %v), want one accepted event", initial, err)
	}
	before := wakes.Overview()

	provider.replayNextFetch()
	duplicate, err := manager.Sync(ctx)
	if err != nil || duplicate.Accepted != 0 || duplicate.Duplicates != 1 || len(duplicate.Events) != 1 ||
		!duplicate.Events[0].Duplicate || duplicate.Events[0].EventID != initial.Events[0].EventID ||
		duplicate.Events[0].PayloadSHA256 != initial.Events[0].PayloadSHA256 {
		t.Fatalf("Manager.Sync(exact replay) = (%+v, %v), want original event and digest without a new wake", duplicate, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != len(before.Events) || len(overview.WakeRequests) != len(before.WakeRequests) {
		t.Fatalf("wake state after exact replay = events:%d wakes:%d, want unchanged events:%d wakes:%d",
			len(overview.Events), len(overview.WakeRequests), len(before.Events), len(before.WakeRequests))
	}

	// A new message preceding a changed replay must not be delivered before the
	// page-wide conflict is found. The original event identity stays unchanged.
	provider.replaceMessagesForTest([]Message{
		syntheticMessage("message-2", "cursor-2", "new synthetic body"),
		syntheticMessage("message-1", "cursor-3", "changed synthetic body"),
	})
	provider.replayNextFetch()
	conflict, err := manager.Sync(ctx)
	if !errors.Is(err, ErrReplayConflict) {
		t.Fatalf("Manager.Sync(mixed changed replay) error = %v, want ErrReplayConflict", err)
	}
	if conflict.Accepted != 0 || conflict.Duplicates != 0 || len(conflict.Events) != 0 {
		t.Errorf("Manager.Sync(mixed changed replay) receipt = %+v, want no partial page receipt", conflict)
	}
	if got := manager.Snapshot(); got.AcceptedEventCount != 1 || got.DuplicateEventCount != 1 || got.LastErrorCode != "replay_conflict" || manager.cursor != "cursor-1" {
		t.Errorf("connector after mixed changed replay = snapshot:%+v cursor:%q, want original cursor, event, and duplicate count", got, manager.cursor)
	}
	if overview := wakes.Overview(); len(overview.Events) != len(before.Events) || len(overview.WakeRequests) != len(before.WakeRequests) {
		t.Errorf("wake state after mixed changed replay = events:%d wakes:%d, want unchanged events:%d wakes:%d",
			len(overview.Events), len(overview.WakeRequests), len(before.Events), len(before.WakeRequests))
	}
}

func TestManagerSyncRejectsConflictingDuplicateWithinPageBeforeCommit(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	firstMessage := syntheticMessage("message-duplicate", "cursor-1", "original synthetic body")
	conflictingMessage := syntheticMessage("message-duplicate", "cursor-2", "changed synthetic body")
	provider := newSyntheticMailboxWithMessages([]Message{firstMessage, conflictingMessage})
	manager, err := NewManager(provider, wakes)
	if err != nil {
		t.Fatalf("NewManager(synthetic duplicate page) error = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}

	receipt, err := manager.Sync(context.Background())
	if !errors.Is(err, ErrReplayConflict) {
		t.Fatalf("Manager.Sync(page with conflicting duplicate) error = %v, want ErrReplayConflict", err)
	}
	if receipt.Accepted != 0 || receipt.Duplicates != 0 || len(receipt.Events) != 0 {
		t.Errorf("Manager.Sync(page with conflicting duplicate) receipt = %+v, want no accepted, duplicate, or returned events", receipt)
	}
	if snapshot := manager.Snapshot(); snapshot.CursorAvailable || snapshot.AcceptedEventCount != 0 || snapshot.DuplicateEventCount != 0 || snapshot.LastErrorCode != "replay_conflict" {
		t.Errorf("Manager.Snapshot() after conflicting page = %+v, want no cursor/events and replay_conflict", snapshot)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Errorf("WakeCoordinator.Overview() after conflicting page has %d events and %d wakes, want none", len(overview.Events), len(overview.WakeRequests))
	}
}

func TestManagerSyncDeduplicatesExactDuplicateWithinPageAndAdvancesCursor(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	firstMessage := syntheticMessage("message-duplicate", "cursor-1", "same synthetic body")
	secondMessage := firstMessage
	secondMessage.Cursor = "cursor-2"
	provider := newSyntheticMailboxWithMessages([]Message{firstMessage, secondMessage})
	manager, err := NewManager(provider, wakes)
	if err != nil {
		t.Fatalf("NewManager(synthetic exact duplicate page) error = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}

	receipt, err := manager.Sync(context.Background())
	if err != nil {
		t.Fatalf("Manager.Sync(page with exact duplicate) error = %v, want nil", err)
	}
	if receipt.Accepted != 1 || receipt.Duplicates != 1 || len(receipt.Events) != 2 || !receipt.Events[1].Duplicate || receipt.Events[0].EventID != receipt.Events[1].EventID {
		t.Errorf("Manager.Sync(page with exact duplicate) receipt = %+v, want one new event and one duplicate of its event ID", receipt)
	}
	if manager.cursor != "cursor-2" {
		t.Errorf("Manager cursor after exact duplicate page = %q, want %q", manager.cursor, "cursor-2")
	}
	if snapshot := manager.Snapshot(); snapshot.AcceptedEventCount != 1 || snapshot.DuplicateEventCount != 1 {
		t.Errorf("Manager.Snapshot() after exact duplicate page = %+v, want accepted=1 and duplicates=1", snapshot)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 {
		t.Errorf("WakeCoordinator.Overview() after exact duplicate page has %d events, want one", len(overview.Events))
	}
}

func TestPermissionExpiryAndRevocationFailClosedBeforeEventDelivery(t *testing.T) {
	tests := []struct {
		name       string
		prepare    func(*syntheticMailbox)
		wantErr    error
		wantState  State
		wantStatus PermissionState
	}{
		{
			name: "expired before sync",
			prepare: func(provider *syntheticMailbox) {
				provider.setPermissionForTest(PermissionExpired)
			},
			wantErr:    ErrPermissionExpired,
			wantState:  StateExpired,
			wantStatus: PermissionExpired,
		},
		{
			name: "revoked after page fetch",
			prepare: func(provider *syntheticMailbox) {
				provider.revokeAfterNextFetch()
			},
			wantErr:    ErrPermissionRevoked,
			wantState:  StateRevoked,
			wantStatus: PermissionRevoked,
		},
		{
			name: "unknown permission",
			prepare: func(provider *syntheticMailbox) {
				provider.setPermissionForTest(PermissionUnknown)
			},
			wantErr:    ErrPermissionUnknown,
			wantState:  StateUnavailable,
			wantStatus: PermissionUnknown,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			wakes := agentcontext.NewWakeCoordinator()
			provider := newSyntheticMailbox()
			manager, err := NewManager(provider, wakes)
			if err != nil {
				t.Fatalf("NewManager() error = %v, want nil", err)
			}
			if _, err := manager.Connect(context.Background()); err != nil {
				t.Fatalf("Manager.Connect() error = %v, want nil", err)
			}
			test.prepare(provider)
			if _, err := manager.Sync(context.Background()); !errors.Is(err, test.wantErr) {
				t.Errorf("Manager.Sync() error = %v, want %v", err, test.wantErr)
			}
			if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
				t.Errorf("WakeCoordinator.Overview() after denied sync has %d events and %d wakes, want 0 and 0", len(overview.Events), len(overview.WakeRequests))
			}
			if got := manager.Snapshot(); got.State != test.wantState || got.Permission != test.wantStatus {
				t.Errorf("Manager.Snapshot() after denied sync = %+v, want state %q and permission %q", got, test.wantState, test.wantStatus)
			}
		})
	}
}

func TestRevocationOnEmptyPagePreventsCursorAdvance(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	provider := newSyntheticMailbox()
	manager, err := NewManager(provider, wakes)
	if err != nil {
		t.Fatalf("NewManager() error = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	provider.replaceMessagesForTest(nil)
	provider.setNextCursorForTest("cursor-after-empty-page")
	provider.revokeAfterNextFetch()

	receipt, err := manager.Sync(context.Background())
	if !errors.Is(err, ErrPermissionRevoked) {
		t.Fatalf("Manager.Sync(empty page after revocation) error = %v, want ErrPermissionRevoked", err)
	}
	if receipt.Accepted != 0 || receipt.Duplicates != 0 || len(receipt.Events) != 0 || receipt.Connector.State != StateRevoked || receipt.Connector.Permission != PermissionRevoked {
		t.Errorf("Manager.Sync(empty page after revocation) = %+v, want denied receipt with no events and revoked state", receipt)
	}
	if got := manager.Snapshot(); got.CursorAvailable || got.AcceptedEventCount != 0 || got.LastErrorCode != "permission_revoked" {
		t.Errorf("Manager.Snapshot() after empty-page revocation = %+v, want no cursor/events and permission_revoked", got)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Errorf("WakeCoordinator.Overview() after empty-page revocation has %d events and %d wakes; want none", len(overview.Events), len(overview.WakeRequests))
	}
}

func TestDisconnectStopsFutureSyncAndKeepsSessionHistoryVisible(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	manager, err := NewSyntheticMailboxManager(wakes)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManager() error = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	if _, err := manager.Sync(context.Background()); err != nil {
		t.Fatalf("Manager.Sync() error = %v, want nil", err)
	}
	if got, err := manager.Disconnect(context.Background()); err != nil || got.State != StateDisconnected || got.AcceptedEventCount != 1 {
		t.Errorf("Manager.Disconnect() = (%+v, %v), want disconnected with one session event retained", got, err)
	}
	if _, err := manager.Sync(context.Background()); !errors.Is(err, ErrNotConnected) {
		t.Errorf("Manager.Sync() after disconnect error = %v, want ErrNotConnected", err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 {
		t.Errorf("WakeCoordinator.Overview() after disconnect has %d events, want the prior session event retained", len(overview.Events))
	}
}

func TestProviderFailureDoesNotAdvanceCursor(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	provider := newSyntheticMailbox()
	manager, err := NewManager(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManager() error = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	provider.setFetchErrorForTest(errors.New("synthetic failure"))
	if _, err := manager.Sync(context.Background()); !errors.Is(err, ErrSyntheticFetch) {
		t.Errorf("Manager.Sync() provider error = %v, want ErrSyntheticFetch", err)
	}
	if got := manager.Snapshot(); got.CursorAvailable || got.LastErrorCode != "fetch_failed" || got.AcceptedEventCount != 0 {
		t.Errorf("Manager.Snapshot() after provider failure = %+v, want no cursor, no events, and fetch_failed", got)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 {
		t.Errorf("WakeCoordinator.Overview() after provider failure has %d events, want 0", len(overview.Events))
	}
}

func TestInvalidNextCursorFailsBeforeImport(t *testing.T) {
	wakes := agentcontext.NewWakeCoordinator()
	provider := newSyntheticMailbox()
	manager, err := NewManager(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticMailboxManager() error = %v, want nil", err)
	}
	if _, err := manager.Connect(context.Background()); err != nil {
		t.Fatalf("Manager.Connect() error = %v, want nil", err)
	}
	provider.setNextCursorForTest("invalid\x00cursor")
	if _, err := manager.Sync(context.Background()); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("Manager.Sync() error = %v, want ErrInvalidCursor", err)
	}
	if got := manager.Snapshot(); got.CursorAvailable || got.AcceptedEventCount != 0 || got.LastErrorCode != "invalid_cursor" {
		t.Errorf("Manager.Snapshot() after invalid cursor = %+v, want no imported event, no cursor, and invalid_cursor", got)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 {
		t.Errorf("WakeCoordinator.Overview() after invalid cursor has %d events, want 0", len(overview.Events))
	}
}

func syntheticMessage(externalID, cursor, body string) Message {
	return Message{
		Kind:       SyntheticEventKind,
		ExternalID: externalID,
		Cursor:     cursor,
		Subject:    "Synthetic message",
		Body:       body,
		OccurredAt: time.Date(2026, time.November, 3, 12, 30, 0, 0, time.UTC),
	}
}

func TestMessageDigestSeparatesFieldBoundaries(t *testing.T) {
	occurred := time.Date(2026, time.November, 3, 12, 30, 0, 0, time.UTC)
	first := Message{Kind: SyntheticEventKind, ExternalID: "message-1", Cursor: "cursor-1", Subject: "a\nb", Body: "c", OccurredAt: occurred}
	second := Message{Kind: SyntheticEventKind, ExternalID: "message-1", Cursor: "cursor-1", Subject: "a", Body: "b\nc", OccurredAt: occurred}
	if messageDigest(SyntheticEventSource, first) == messageDigest(SyntheticEventSource, second) {
		t.Fatal("messageDigest() collided after a newline moved between fields")
	}
}

func ExampleManager_Sync() {
	manager, _ := NewSyntheticMailboxManager(agentcontext.NewWakeCoordinator())
	_, _ = manager.Connect(context.Background())
	receipt, _ := manager.Sync(context.Background())
	fmt.Printf("accepted=%d; external credentials=%t; durable=%t\n", receipt.Accepted, receipt.Connector.CredentialsLoaded, !receipt.Connector.SessionOnly)
	// Output: accepted=1; external credentials=false; durable=false
}
