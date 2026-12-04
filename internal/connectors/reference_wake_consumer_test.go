package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestSyntheticReferenceWakeConsumerReplaysOnlyExactReferences(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newSyntheticMailbox()
	if err := provider.Connect(ctx); err != nil {
		t.Fatalf("synthetic provider Connect() error = %v, want nil", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	consumer, err := NewSyntheticReferenceWakeConsumer(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumer() error = %v, want deterministic fixture consumer", err)
	}

	first, err := consumer.Sync(ctx)
	if err != nil || first.Accepted != 1 || first.Duplicates != 0 || len(first.Events) != 1 {
		t.Fatalf("consumer.Sync(first page) = (%+v, %v), want one accepted synthetic reference", first, err)
	}
	firstEvent, err := wakes.EventByID(first.Events[0].EventID)
	if err != nil {
		t.Fatalf("WakeCoordinator.EventByID(%q) error = %v, want queued reference-only event", first.Events[0].EventID, err)
	}
	wantSourceDigest := messageDigest(SyntheticEventSource, provider.messages[0])
	if !firstEvent.ReferenceOnly || firstEvent.Body != "" || firstEvent.Source != "gmail.connector" ||
		firstEvent.ExternalID != "synthetic-mailbox-message-001" || firstEvent.ReferencedPayloadSHA256 != wantSourceDigest {
		t.Fatalf("queued wake event = %+v, want opaque synthetic source reference, matching digest, and no body", firstEvent)
	}
	encoded := firstEvent.Kind + "\n" + firstEvent.Source + "\n" + firstEvent.ExternalID + "\n" + firstEvent.Subject + "\n" + firstEvent.Body
	for _, privateFixtureValue := range []string{"Synthetic agreement message", "BHG connector lifecycle sample"} {
		if strings.Contains(encoded, privateFixtureValue) {
			t.Errorf("reference-only wake exposed fixture content %q: %s", privateFixtureValue, encoded)
		}
	}
	overview := wakes.Overview()
	var wakeRequestID string
	for _, wake := range overview.WakeRequests {
		if wake.EventID == first.Events[0].EventID {
			wakeRequestID = wake.ID
			break
		}
	}
	if wakeRequestID == "" {
		t.Fatal("WakeCoordinator.Overview() has no wake request for the accepted synthetic reference")
	}
	if _, err := wakes.WakeAnalysisPacket(wakeRequestID); !errors.Is(err, agentcontext.ErrWakeAnalysisReferenceOnly) {
		t.Errorf("WakeCoordinator.WakeAnalysisPacket(reference-only wake) error = %v, want ErrWakeAnalysisReferenceOnly", err)
	}

	provider.replayNextFetch()
	replayed, err := consumer.Sync(ctx)
	if err != nil || replayed.Accepted != 0 || replayed.Duplicates != 1 || len(replayed.Events) != 1 ||
		!replayed.Events[0].Duplicate || replayed.Events[0].EventID != first.Events[0].EventID {
		t.Fatalf("consumer.Sync(replayed page) = (%+v, %v), want same event/digest as duplicate", replayed, err)
	}
	if _, cursorKnown := consumer.cursorHistory[consumer.cursor]; consumer.cursor != "synthetic-cursor-001" || !cursorKnown {
		t.Errorf("consumer cursor after replay = %q; want original cursor retained", consumer.cursor)
	}

	// A new consumer starts at an empty cursor, but the existing wake coordinator
	// still deduplicates the exact source reference and digest.
	restarted, err := NewSyntheticReferenceWakeConsumer(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumer(restarted) error = %v, want nil", err)
	}
	recovered, err := restarted.Sync(ctx)
	if err != nil || recovered.Accepted != 0 || recovered.Duplicates != 1 || len(recovered.Events) != 1 ||
		!recovered.Events[0].Duplicate || recovered.Events[0].EventID != first.Events[0].EventID {
		t.Fatalf("restarted.Sync(replayed fixture page) = (%+v, %v), want coordinator-level exact dedup", recovered, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 {
		t.Errorf("WakeCoordinator.Overview() after both replays has %d events, want one", len(overview.Events))
	}
}

func TestSyntheticReferenceWakeConsumerNormalizesDeduplicatesAndReplaysPage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	occurredAt := time.Date(2026, time.November, 3, 8, 0, 0, 0, time.FixedZone("synthetic-offset", -4*60*60))
	const externalID = "synthetic-normalized-message-001"
	const subject = "Synthetic normalized agreement"
	const body = "[SYNTHETIC FIXTURE] repeated normalized page body"
	provider := newSyntheticMailboxWithMessages([]Message{
		{
			Kind:       " " + SyntheticEventKind + " ",
			ExternalID: " " + externalID + " ",
			Cursor:     " synthetic-normalized-cursor-001 ",
			Subject:    " " + subject + " ",
			Body:       body,
			OccurredAt: occurredAt,
		},
		{
			Kind:       SyntheticEventKind,
			ExternalID: externalID,
			Cursor:     "synthetic-normalized-cursor-002",
			Subject:    subject,
			Body:       body,
			OccurredAt: occurredAt.UTC(),
		},
	})
	if err := provider.Connect(ctx); err != nil {
		t.Fatalf("synthetic provider Connect() error = %v, want nil", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	consumer, err := NewSyntheticReferenceWakeConsumer(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumer() error = %v, want nil", err)
	}

	first, err := consumer.Sync(ctx)
	if err != nil || first.Accepted != 1 || first.Duplicates != 1 || len(first.Events) != 2 {
		t.Fatalf("consumer.Sync(normalized duplicate page) = (%+v, %v), want one accepted event and one duplicate", first, err)
	}
	if first.Events[0].EventID == "" || first.Events[0].EventID != first.Events[1].EventID ||
		first.Events[0].PayloadSHA256 != first.Events[1].PayloadSHA256 || first.Events[0].Duplicate || !first.Events[1].Duplicate {
		t.Fatalf("same-page duplicate receipts = %+v; want one stable event and digest", first.Events)
	}
	if first.Events[0].OccurredAt.Location() != time.UTC || !first.Events[0].OccurredAt.Equal(occurredAt) ||
		consumer.cursor != "synthetic-normalized-cursor-002" || len(consumer.cursorHistory) != 2 {
		t.Fatalf("normalized time/cursor = %s cursor=%q history=%d; want UTC time, last cursor, and two seen cursors", first.Events[0].OccurredAt.Location(), consumer.cursor, len(consumer.cursorHistory))
	}
	wantDigest := messageDigest(SyntheticEventSource, Message{
		Kind: SyntheticEventKind, ExternalID: externalID, Cursor: "synthetic-normalized-cursor-001",
		Subject: subject, Body: body, OccurredAt: occurredAt.UTC(),
	})
	firstEvent, err := wakes.EventByID(first.Events[0].EventID)
	if err != nil {
		t.Fatalf("WakeCoordinator.EventByID(%q) = %v, want one reference-only event", first.Events[0].EventID, err)
	}
	encodedEvent, err := json.Marshal(firstEvent)
	if err != nil {
		t.Fatalf("marshal reference-only event: %v", err)
	}
	if !firstEvent.ReferenceOnly || firstEvent.Body != "" || firstEvent.Subject != "A protected Gmail source is available for owner-authorized review" ||
		firstEvent.ReferencedPayloadSHA256 != wantDigest || strings.Contains(string(encodedEvent), body) || strings.Contains(string(encodedEvent), subject) {
		t.Fatalf("wake event = %+v; want digest-bound opaque reference with no fixture content", firstEvent)
	}
	if first.Events[0].PayloadSHA256 == "" || first.Events[0].PayloadSHA256 != first.Events[1].PayloadSHA256 {
		t.Fatalf("normalized wake payload digests = %q and %q; want the same stable event digest", first.Events[0].PayloadSHA256, first.Events[1].PayloadSHA256)
	}
	firstOverview := wakes.Overview()
	if len(firstOverview.Events) != 1 || first.Events[0].WakeCount < 1 || len(firstOverview.WakeRequests) != first.Events[0].WakeCount {
		t.Fatalf("WakeCoordinator after first page = events:%d requests:%d; want one event and the receipt's %d scoped requests", len(firstOverview.Events), len(firstOverview.WakeRequests), first.Events[0].WakeCount)
	}

	provider.replayNextFetch()
	replayed, err := consumer.Sync(ctx)
	if err != nil || replayed.Accepted != 0 || replayed.Duplicates != 2 || len(replayed.Events) != 2 {
		t.Fatalf("consumer.Sync(exact page replay) = (%+v, %v), want two duplicates and no new acceptance", replayed, err)
	}
	for _, receipt := range replayed.Events {
		if !receipt.Duplicate || receipt.EventID != first.Events[0].EventID || receipt.PayloadSHA256 != first.Events[0].PayloadSHA256 {
			t.Errorf("replay receipt = %+v, want same event/digest marked duplicate", receipt)
		}
	}
	if consumer.cursor != "synthetic-normalized-cursor-002" || len(consumer.cursorHistory) != 2 {
		t.Errorf("cursor after exact replay = %q history=%d; want no backward/duplicate cursor movement", consumer.cursor, len(consumer.cursorHistory))
	}
	if overview := wakes.Overview(); len(overview.Events) != len(firstOverview.Events) || len(overview.WakeRequests) != len(firstOverview.WakeRequests) {
		t.Errorf("WakeCoordinator after duplicate page and replay has %d events and %d wake requests; want unchanged counts %d/%d", len(overview.Events), len(overview.WakeRequests), len(firstOverview.Events), len(firstOverview.WakeRequests))
	}
}

func TestSyntheticReferenceWakeConsumerRejectsPermissionLossAtCommit(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name             string
		permissionBefore PermissionState
		permissionAfter  PermissionState
		loseAfterFetch   bool
		wantErr          error
	}{
		{name: "revoked before fetch", permissionBefore: PermissionRevoked, wantErr: ErrPermissionRevoked},
		{name: "expired before fetch", permissionBefore: PermissionExpired, wantErr: ErrPermissionExpired},
		{name: "revoked after fetch before commit", loseAfterFetch: true, permissionAfter: PermissionRevoked, wantErr: ErrPermissionRevoked},
		{name: "expired after fetch before commit", loseAfterFetch: true, permissionAfter: PermissionExpired, wantErr: ErrPermissionExpired},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			fixture := newSyntheticMailbox()
			if err := fixture.Connect(ctx); err != nil {
				t.Fatalf("synthetic provider Connect() error = %v, want nil", err)
			}
			var provider Provider = fixture
			if testCase.loseAfterFetch {
				provider = &permissionCommitTestProvider{syntheticMailbox: fixture, afterFetchPermission: testCase.permissionAfter}
			} else {
				fixture.setPermissionForTest(testCase.permissionBefore)
			}
			wakes := agentcontext.NewWakeCoordinator()
			consumer, err := NewSyntheticReferenceWakeConsumer(provider, wakes)
			if err != nil {
				t.Fatalf("NewSyntheticReferenceWakeConsumer() error = %v, want synthetic permission-commit provider", err)
			}
			result, err := consumer.Sync(ctx)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("consumer.Sync() error = %v, want %v", err, testCase.wantErr)
			}
			if result.Accepted != 0 || result.Duplicates != 0 || len(result.Events) != 0 || consumer.cursor != "" || len(consumer.seen) != 0 {
				t.Errorf("consumer.Sync() after permission denial = %+v cursor=%q seen=%d; want no wake, cursor commit, or event", result, consumer.cursor, len(consumer.seen))
			}
			if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
				t.Errorf("WakeCoordinator after permission denial has %d events and %d wakes, want none", len(overview.Events), len(overview.WakeRequests))
			}
		})
	}
}

func TestSyntheticReferenceWakeConsumerPermissionLossOnEmptyPageCannotAdvanceCursor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newSyntheticMailboxWithMessages(nil)
	if err := provider.Connect(ctx); err != nil {
		t.Fatalf("synthetic provider Connect() error = %v, want nil", err)
	}
	provider.setNextCursorForTest("cursor-after-empty-page")
	provider.revokeAfterNextFetch()
	wakes := agentcontext.NewWakeCoordinator()
	consumer, err := NewSyntheticReferenceWakeConsumer(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumer() error = %v, want nil", err)
	}
	result, err := consumer.Sync(ctx)
	if !errors.Is(err, ErrPermissionRevoked) {
		t.Fatalf("consumer.Sync(empty page after revocation) error = %v, want ErrPermissionRevoked", err)
	}
	if result.Accepted != 0 || result.Duplicates != 0 || len(result.Events) != 0 || consumer.cursor != "" || len(consumer.cursorHistory) != 0 {
		t.Errorf("consumer.Sync(empty page after revocation) = %+v cursor=%q history=%d; want no cursor advance", result, consumer.cursor, len(consumer.cursorHistory))
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Errorf("WakeCoordinator after empty-page permission loss has %d events and %d wakes, want none", len(overview.Events), len(overview.WakeRequests))
	}
}

func TestSyntheticReferenceWakeConsumerRejectsChangedReplayWithoutCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newSyntheticMailbox()
	if err := provider.Connect(ctx); err != nil {
		t.Fatalf("synthetic provider Connect() error = %v, want nil", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	consumer, err := NewSyntheticReferenceWakeConsumer(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumer() error = %v, want nil", err)
	}
	first, err := consumer.Sync(ctx)
	if err != nil || len(first.Events) != 1 {
		t.Fatalf("consumer.Sync(first page) = (%+v, %v), want one reference", first, err)
	}
	provider.replaceMessagesForTest([]Message{{
		Kind: SyntheticEventKind, ExternalID: "synthetic-mailbox-message-001", Cursor: "synthetic-cursor-002",
		Subject: "Changed synthetic subject", Body: "Changed synthetic body.", OccurredAt: first.Events[0].OccurredAt,
	}})
	provider.replayNextFetch()
	result, err := consumer.Sync(ctx)
	if !errors.Is(err, ErrReplayConflict) {
		t.Fatalf("consumer.Sync(changed replay) error = %v, want ErrReplayConflict", err)
	}
	if result.Accepted != 0 || result.Duplicates != 0 || len(result.Events) != 0 || consumer.cursor != "synthetic-cursor-001" || len(consumer.seen) != 1 {
		t.Errorf("consumer.Sync(changed replay) = %+v cursor=%q seen=%d; want original cursor and receipt retained", result, consumer.cursor, len(consumer.seen))
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 {
		t.Errorf("WakeCoordinator after changed replay has %d events, want original only", len(overview.Events))
	}
}

func TestSyntheticReferenceWakeConsumerRejectsNonSyntheticProvider(t *testing.T) {
	t.Parallel()
	provider := &nonSyntheticReferenceWakeProvider{syntheticMailbox: newSyntheticMailbox()}
	if consumer, err := NewSyntheticReferenceWakeConsumer(provider, agentcontext.NewWakeCoordinator()); consumer != nil || !errors.Is(err, ErrReferenceWakeUnavailable) {
		t.Fatalf("NewSyntheticReferenceWakeConsumer(non-synthetic provider) = (%v, %v), want unavailable", consumer, err)
	}
}

func TestSyntheticReferenceWakeConsumerRejectsOversizedSourceBeforeCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newSyntheticMailboxWithMessages([]Message{{
		Kind: SyntheticEventKind, ExternalID: "synthetic-oversized-message-001", Cursor: "synthetic-cursor-oversized",
		Subject: "Synthetic message", Body: strings.Repeat("x", agentcontext.MaxEventBodyBytes+1),
		OccurredAt: syntheticMessage("synthetic-oversized-message-001", "synthetic-cursor-oversized", "x").OccurredAt,
	}})
	if err := provider.Connect(ctx); err != nil {
		t.Fatalf("synthetic provider Connect() error = %v, want nil", err)
	}
	wakes := agentcontext.NewWakeCoordinator()
	consumer, err := NewSyntheticReferenceWakeConsumer(provider, wakes)
	if err != nil {
		t.Fatalf("NewSyntheticReferenceWakeConsumer() error = %v, want nil", err)
	}
	result, err := consumer.Sync(ctx)
	if !errors.Is(err, agentcontext.ErrInvalidEvent) {
		t.Fatalf("consumer.Sync(oversized synthetic body) error = %v, want ErrInvalidEvent", err)
	}
	if result.Accepted != 0 || len(result.Events) != 0 || consumer.cursor != "" || len(consumer.seen) != 0 {
		t.Errorf("consumer.Sync(oversized source) = %+v cursor=%q seen=%d; want no commit", result, consumer.cursor, len(consumer.seen))
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 {
		t.Errorf("WakeCoordinator after oversized source has %d events, want none", len(overview.Events))
	}
}

type permissionCommitTestProvider struct {
	*syntheticMailbox
	afterFetchPermission PermissionState
}

type nonSyntheticReferenceWakeProvider struct{ *syntheticMailbox }

func (*nonSyntheticReferenceWakeProvider) ID() string { return "live-gmail" }

func (provider *permissionCommitTestProvider) Fetch(ctx context.Context, cursor string) (Page, error) {
	page, err := provider.syntheticMailbox.Fetch(ctx, cursor)
	if err == nil {
		provider.syntheticMailbox.setPermissionForTest(provider.afterFetchPermission)
	}
	return page, err
}

func (provider *permissionCommitTestProvider) withPermissionAtCommit(ctx context.Context, commit func() error) error {
	return provider.syntheticMailbox.withPermissionAtCommit(ctx, commit)
}
