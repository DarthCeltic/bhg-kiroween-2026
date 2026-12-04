package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/agents"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
)

func TestValidatePaperlessReferenceWakeCheckpointRejectsNonOpaqueReceiptIDs(t *testing.T) {
	checkpoint := ReferenceWakeCheckpoint{
		SchemaVersion: ReferenceWakeCheckpointSchemaVersion,
		StoreID:       "paperless-test-store",
		Revision:      1,
		ConnectorID:   PaperlessSyntheticID,
		EventSource:   PaperlessSyntheticSource,
		Cursor:        paperlessChangeCursor,
		CursorHistory: []string{paperlessChangeCursor},
		Accepted:      1,
		Seen: []ReferenceWakeCheckpointEntry{{
			ExternalID: "paperless-change:" + strings.Repeat("a", 64),
			Digest:     strings.Repeat("b", 64),
			Receipt: EventReceipt{
				EventID: "evt_00000000000000000000000000000001", PayloadSHA256: strings.Repeat("c", 64),
				OccurredAt: time.Date(2026, time.November, 5, 20, 0, 0, 0, time.UTC), WakeCount: 1,
			},
		}},
	}
	if err := ValidatePaperlessReferenceWakeCheckpoint(checkpoint); err != nil {
		t.Fatalf("ValidatePaperlessReferenceWakeCheckpoint(valid) = %v, want nil", err)
	}
	checkpoint.Seen[0].Receipt.EventID = "Caf\u00e9 technician payroll details"
	if err := ValidatePaperlessReferenceWakeCheckpoint(checkpoint); !errors.Is(err, ErrReferenceWakeRepositoryCorrupt) {
		t.Fatalf("ValidatePaperlessReferenceWakeCheckpoint(content-bearing receipt ID) = %v, want fail-closed corruption", err)
	}
}

func TestPaperlessChangeWakeRequiresSubscriptionAndEmitsOnlyVersionMetadata(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newPaperlessChangeWakeTestProvider()
	wakes := agentcontext.NewWakeCoordinator()
	repository := newPaperlessWakeTestRepository()
	consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
	if err != nil {
		t.Fatalf("newPaperlessChangeWakeConsumer() error = %v, want nil", err)
	}
	if result, err := consumer.Sync(ctx); !errors.Is(err, ErrPaperlessChangeNoSubscribers) || len(result.Events) != 0 || provider.fetchCount() != 0 {
		t.Fatalf("Sync without source-change subscription = (%+v, %v), fetch calls %d; want denial before provider read", result, err, provider.fetchCount())
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("wake coordinator before explicit subscription has events=%d wakes=%d; want none", len(overview.Events), len(overview.WakeRequests))
	}
	if _, err := wakes.SetAgentSubscriptions("commitments-reviewer", []string{PaperlessChangeWakeKind}); err != nil {
		t.Fatalf("SetAgentSubscriptions(source-change) error = %v, want nil", err)
	}

	result, err := consumer.Sync(ctx)
	if err != nil || result.Mode != "metadata_only_source_change" || result.Accepted != 1 || result.Duplicates != 0 || len(result.Events) != 1 {
		t.Fatalf("Sync(confirmed synthetic change) = (%+v, %v), want one accepted source-change event", result, err)
	}
	overview := wakes.Overview()
	if len(overview.Events) != 1 || len(overview.WakeRequests) != 1 || overview.WakeRequests[0].AgentID != "commitments-reviewer" {
		t.Fatalf("wake coordinator after sync has events=%d wakes=%+v; want one explicitly subscribed source-change wake", len(overview.Events), overview.WakeRequests)
	}
	event := overview.Events[0]
	if event.Kind != PaperlessChangeWakeKind || event.Source != PaperlessChangeWakeSource || event.ReferenceOnly || event.Trust != "untrusted_event_content" {
		t.Fatalf("Paperless change event = %+v; want existing source-change kind, local import source, and untrusted labeling", event)
	}
	var metadata paperlessChangeEventMetadata
	if err := json.Unmarshal([]byte(event.Body), &metadata); err != nil {
		t.Fatalf("decode Paperless change event metadata: %v", err)
	}
	if metadata.SchemaVersion != 1 || metadata.ConnectorID != PaperlessSyntheticID || metadata.DocumentID != "synthetic-document-a" ||
		metadata.FromVersionID != "v1" || metadata.ToVersionID != "v2" || metadata.FromSHA256 != strings.Repeat("a", 64) || metadata.ToSHA256 != strings.Repeat("b", 64) {
		t.Fatalf("Paperless change metadata = %+v; want exact synthetic version IDs/digests", metadata)
	}
	for _, forbidden := range []string{"Synthetic Caf", "$17", "source text", "passage", "title"} {
		if strings.Contains(event.Body, forbidden) {
			t.Errorf("Paperless change event body contains document content/label %q: %s", forbidden, event.Body)
		}
	}
	if event.ExternalID != paperlessChangeExternalID(provider.page.Changes[0]) || result.Events[0].PayloadSHA256 != event.PayloadHash || result.Events[0].WakeCount != 1 {
		t.Fatalf("change event receipt = %+v event = %+v; want stable exact reference/digest and one scoped wake", result.Events[0], event)
	}
	runtime := wakes.RuntimeSnapshot()
	if len(runtime.WakeReferences) != 1 || len(runtime.EventMetadata) != 1 || runtime.EventMetadata[0].Kind != PaperlessChangeWakeKind || strings.Contains(strings.ToLower(strings.TrimSpace(event.Body)), "synthetic document body") {
		t.Fatalf("runtime snapshot = %+v; want only scoped wake and event metadata", runtime)
	}
}

func TestPaperlessDocumentChangeNormalizationCanonicalizesReferenceFields(t *testing.T) {
	t.Parallel()
	canonical := newPaperlessChangeWakeTestProvider().page.Changes[0]
	input := canonical
	input.DocumentID = " " + input.DocumentID + " "
	input.FromVersionID = " " + input.FromVersionID + " "
	input.ToVersionID = " " + input.ToVersionID + " "
	input.Cursor = " " + input.Cursor + " "
	input.FromSHA256 = strings.ToUpper(input.FromSHA256)
	input.ToSHA256 = strings.ToUpper(input.ToSHA256)
	input.OccurredAt = input.OccurredAt.In(time.FixedZone("synthetic-offset", 2*60*60))
	got, err := normalizePaperlessDocumentChange(input)
	if err != nil {
		t.Fatalf("normalizePaperlessDocumentChange() error = %v, want nil", err)
	}
	if got != canonical || got.OccurredAt.Location() != time.UTC || paperlessChangeExternalID(got) != paperlessChangeExternalID(canonical) || paperlessChangeDigest(got) != paperlessChangeDigest(canonical) {
		t.Fatalf("normalized change = %+v, want canonical reference %+v", got, canonical)
	}
}

func TestPaperlessChangeWakeExactReplayAfterRepositoryReopenDoesNotWakeAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newPaperlessChangeWakeTestProvider()
	provider.repeatPage = true
	wakes := paperlessSubscribedWakeCoordinator(t)
	repository := newPaperlessWakeTestRepository()
	first, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
	if err != nil {
		t.Fatalf("newPaperlessChangeWakeConsumer(first) error = %v", err)
	}
	initial, err := first.Sync(ctx)
	if err != nil || len(initial.Events) != 1 || initial.Events[0].Duplicate {
		t.Fatalf("first Sync() = (%+v, %v), want one new event", initial, err)
	}

	reopened, err := newPaperlessChangeWakeConsumer(provider, wakes, repository.reopen())
	if err != nil {
		t.Fatalf("newPaperlessChangeWakeConsumer(reopened) error = %v", err)
	}
	replay, err := reopened.Sync(ctx)
	if err != nil || replay.Accepted != 0 || replay.Duplicates != 1 || len(replay.Events) != 1 || !replay.Events[0].Duplicate || replay.Events[0].EventID != initial.Events[0].EventID {
		t.Fatalf("reopened exact replay = (%+v, %v), want same event receipt and one duplicate", replay, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("wake coordinator after reopened replay has events=%d wakes=%d; want no second event/wake", len(overview.Events), len(overview.WakeRequests))
	}
	checkpoint := repository.snapshot()
	if checkpoint.Cursor != paperlessChangeCursor || checkpoint.Revision < 2 || len(checkpoint.Seen) != 1 || len(checkpoint.Pending) != 0 {
		t.Fatalf("reopened checkpoint = %+v; want cursor and one seen change, no pending references", checkpoint)
	}
}

func TestPaperlessChangeWakeReplayConflictAndMalformedPageDoNotAdvanceCursor(t *testing.T) {
	t.Parallel()
	t.Run("changed digest under exact version identity", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		provider := newPaperlessChangeWakeTestProvider()
		provider.repeatPage = true
		wakes := paperlessSubscribedWakeCoordinator(t)
		repository := newPaperlessWakeTestRepository()
		consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := consumer.Sync(ctx); err != nil {
			t.Fatalf("first Sync() error = %v", err)
		}
		before := repository.snapshot()
		provider.page.Changes[0].ToSHA256 = strings.Repeat("c", 64)
		provider.changes[paperlessChangeExternalID(provider.page.Changes[0])] = provider.page.Changes[0]
		if result, err := consumer.Sync(ctx); !errors.Is(err, ErrReplayConflict) || len(result.Events) != 0 {
			t.Fatalf("Sync(changed replay) = (%+v, %v), want ErrReplayConflict and no events", result, err)
		}
		after := repository.snapshot()
		if after.Revision != before.Revision || after.Cursor != before.Cursor || len(wakes.Overview().Events) != 1 || len(wakes.Overview().WakeRequests) != 1 {
			t.Fatalf("state after changed replay = rev %d->%d cursor %q->%q wakes %d; want no checkpoint/wake change", before.Revision, after.Revision, before.Cursor, after.Cursor, len(wakes.Overview().WakeRequests))
		}
	})
	t.Run("malformed digest", func(t *testing.T) {
		t.Parallel()
		provider := newPaperlessChangeWakeTestProvider()
		provider.page.Changes[0].ToSHA256 = "not-a-digest"
		wakes := paperlessSubscribedWakeCoordinator(t)
		repository := newPaperlessWakeTestRepository()
		consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
		if err != nil {
			t.Fatal(err)
		}
		if result, err := consumer.Sync(context.Background()); !errors.Is(err, ErrPaperlessChangeMalformed) || len(result.Events) != 0 {
			t.Fatalf("Sync(malformed digest) = (%+v, %v), want malformed rejection", result, err)
		}
		if checkpoint := repository.snapshot(); checkpoint.Revision != 0 || checkpoint.Cursor != "" || len(wakes.Overview().Events) != 0 {
			t.Fatalf("state after malformed change = checkpoint %+v events=%d; want no write or event", checkpoint, len(wakes.Overview().Events))
		}
	})
}

func TestPaperlessChangeWakePermissionLossBeforeAndAfterFetchBlocksCursorAndWake(t *testing.T) {
	t.Parallel()
	for _, permission := range []PermissionState{PermissionExpired, PermissionRevoked} {
		permission := permission
		t.Run(string(permission)+" before fetch", func(t *testing.T) {
			t.Parallel()
			provider := newPaperlessChangeWakeTestProvider()
			provider.permission = permission
			wakes := paperlessSubscribedWakeCoordinator(t)
			repository := newPaperlessWakeTestRepository()
			consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
			if err != nil {
				t.Fatal(err)
			}
			result, err := consumer.Sync(context.Background())
			if !errors.Is(err, permissionError(permission)) || len(result.Events) != 0 || provider.fetchCount() != 0 {
				t.Fatalf("Sync(permission %s) = (%+v, %v), fetch calls %d; want fail closed before fetch", permission, result, err, provider.fetchCount())
			}
			if checkpoint := repository.snapshot(); checkpoint.Revision != 0 || checkpoint.Cursor != "" || len(wakes.Overview().Events) != 0 || len(wakes.Overview().WakeRequests) != 0 {
				t.Fatalf("state after %s denial = checkpoint %+v wake=%+v; want no state change", permission, checkpoint, wakes.Overview())
			}
		})
		t.Run(string(permission)+" after fetch", func(t *testing.T) {
			t.Parallel()
			provider := newPaperlessChangeWakeTestProvider()
			provider.afterFetch = func() { provider.setPermission(permission) }
			wakes := paperlessSubscribedWakeCoordinator(t)
			repository := newPaperlessWakeTestRepository()
			consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
			if err != nil {
				t.Fatal(err)
			}
			result, err := consumer.Sync(context.Background())
			if !errors.Is(err, permissionError(permission)) || len(result.Events) != 0 || provider.fetchCount() != 1 {
				t.Fatalf("Sync(permission %s after fetch) = (%+v, %v), fetch calls %d; want failure before processing", permission, result, err, provider.fetchCount())
			}
			if checkpoint := repository.snapshot(); checkpoint.Revision != 0 || checkpoint.Cursor != "" || len(wakes.Overview().Events) != 0 || len(wakes.Overview().WakeRequests) != 0 {
				t.Fatalf("state after post-fetch %s denial = checkpoint %+v wake=%+v; want no state change", permission, checkpoint, wakes.Overview())
			}
		})
	}
	t.Run("revoked at commit boundary", func(t *testing.T) {
		t.Parallel()
		provider := newPaperlessChangeWakeTestProvider()
		provider.permissionAtCommit = PermissionRevoked
		wakes := paperlessSubscribedWakeCoordinator(t)
		repository := newPaperlessWakeTestRepository()
		consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
		if err != nil {
			t.Fatal(err)
		}
		result, err := consumer.Sync(context.Background())
		if !errors.Is(err, ErrPermissionRevoked) || len(result.Events) != 0 {
			t.Fatalf("Sync(revoked at commit) = (%+v, %v), want revoked refusal before persistence/wake", result, err)
		}
		if checkpoint := repository.snapshot(); checkpoint.Revision != 0 || checkpoint.Cursor != "" || len(wakes.Overview().Events) != 0 || len(wakes.Overview().WakeRequests) != 0 {
			t.Fatalf("state after commit-boundary revocation = checkpoint %+v wake=%+v; want no mutation", checkpoint, wakes.Overview())
		}
	})
}

func TestPaperlessChangeWakeReauthorizedExactReplayDoesNotResurrectCancelledWake(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newPaperlessChangeWakeTestProvider()
	provider.repeatPage = true
	wakes := paperlessSubscribedWakeCoordinator(t)
	repository := newPaperlessWakeTestRepository()
	consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
	if err != nil {
		t.Fatalf("newPaperlessChangeWakeConsumer() error = %v", err)
	}

	first, err := consumer.Sync(ctx)
	if err != nil || first.Accepted != 1 || len(first.Events) != 1 || first.Events[0].Duplicate {
		t.Fatalf("Sync(first synthetic change) = (%+v, %v); want one new version-metadata wake", first, err)
	}
	initialCheckpoint := repository.snapshot()
	initialWake := wakes.Overview()
	if len(initialWake.Events) != 1 || len(initialWake.WakeRequests) != 1 ||
		initialWake.Events[0].Kind != PaperlessChangeWakeKind || initialWake.Events[0].Source != PaperlessChangeWakeSource ||
		strings.Contains(initialWake.Events[0].Body, "synthetic document passage") {
		t.Fatalf("wake after first synthetic change = %+v; want one metadata-only event without document content", initialWake)
	}

	provider.setPermission(PermissionRevoked)
	denied, err := consumer.Sync(ctx)
	if !errors.Is(err, ErrPermissionRevoked) || len(denied.Events) != 0 || denied.Connector.Permission != PermissionRevoked {
		t.Fatalf("Sync(revoked permission) = (%+v, %v); want explicit denial without event", denied, err)
	}
	afterDenial := repository.snapshot()
	if afterDenial.Revision != initialCheckpoint.Revision || afterDenial.Cursor != initialCheckpoint.Cursor ||
		len(afterDenial.Seen) != len(initialCheckpoint.Seen) || len(afterDenial.Pending) != len(initialCheckpoint.Pending) {
		t.Fatalf("checkpoint after permission loss = %+v; want no cursor, revision, or pending-state advance from %+v", afterDenial, initialCheckpoint)
	}
	deniedRuntime := wakes.RuntimeSnapshot()
	if len(deniedRuntime.WakeReferences) != 1 || deniedRuntime.WakeReferences[0].State != agentcontext.WakeSessionCancelled {
		t.Fatalf("runtime wake references after permission loss = %+v; want original queued wake cancelled", deniedRuntime.WakeReferences)
	}

	provider.setPermission(PermissionGranted)
	replayed, err := consumer.Sync(ctx)
	if err != nil || replayed.Accepted != 0 || replayed.Duplicates != 1 || len(replayed.Events) != 1 || !replayed.Events[0].Duplicate ||
		replayed.Events[0].EventID != first.Events[0].EventID || replayed.Events[0].PayloadSHA256 != first.Events[0].PayloadSHA256 {
		t.Fatalf("Sync(exact event after synthetic permission restoration) = (%+v, %v); want duplicate receipt bound to original event", replayed, err)
	}
	finalCheckpoint := repository.snapshot()
	if finalCheckpoint.Cursor != initialCheckpoint.Cursor || len(finalCheckpoint.Seen) != 1 || len(finalCheckpoint.Pending) != 0 {
		t.Fatalf("checkpoint after exact replay = %+v; want same cursor and one committed seen reference", finalCheckpoint)
	}
	finalOverview := wakes.Overview()
	finalRuntime := wakes.RuntimeSnapshot()
	if len(finalOverview.Events) != 1 || len(finalOverview.WakeRequests) != 1 || finalOverview.Events[0].ID != first.Events[0].EventID ||
		len(finalRuntime.WakeReferences) != 1 || finalRuntime.WakeReferences[0].State != agentcontext.WakeSessionCancelled {
		t.Fatalf("event/wake state after permission restoration replay = overview:%+v runtime:%+v; want no duplicate event or reactivated wake", finalOverview, finalRuntime)
	}
}

func TestPaperlessChangeWakeSubscriptionLossBeforeCommitLeavesPendingWithoutEvent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newPaperlessChangeWakeTestProvider()
	wakes := paperlessSubscribedWakeCoordinator(t)
	provider.afterFetch = func() {
		if _, err := wakes.SetAgentSubscriptions("commitments-reviewer", []string{}); err != nil {
			t.Errorf("SetAgentSubscriptions(empty) error = %v", err)
		}
	}
	repository := newPaperlessWakeTestRepository()
	consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := consumer.Sync(ctx); !errors.Is(err, ErrPaperlessChangeNoSubscribers) || len(result.Events) != 0 {
		t.Fatalf("Sync(subscription lost after fetch) = (%+v, %v), want no event and a pending retry", result, err)
	}
	if checkpoint := repository.snapshot(); len(checkpoint.Pending) != 1 || len(checkpoint.Seen) != 0 || checkpoint.Cursor != "" {
		t.Fatalf("checkpoint after subscription loss = %+v; want pending, unseen change and unchanged cursor", checkpoint)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("wake state after subscription loss = %+v; want no retained event or wake", overview)
	}
	if _, err := wakes.SetAgentSubscriptions("commitments-reviewer", []string{PaperlessChangeWakeKind}); err != nil {
		t.Fatalf("SetAgentSubscriptions(restore source-change) error = %v", err)
	}
	recovered, err := consumer.Sync(ctx)
	if err != nil || recovered.Accepted != 1 || len(recovered.Events) != 1 {
		t.Fatalf("Sync(pending after subscription restored) = (%+v, %v), want one accepted change", recovered, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("wake state after subscription recovery = %+v; want one opted-in event/wake", overview)
	}
}

func TestPaperlessChangeWakeUncertainReceiptCommitRecoversWithoutSecondWake(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	provider := newPaperlessChangeWakeTestProvider()
	wakes := paperlessSubscribedWakeCoordinator(t)
	repository := newPaperlessWakeTestRepository()
	repository.failCommitAt(2) // stage succeeds; wake receipt checkpoint fails.
	first, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
	if err != nil {
		t.Fatalf("newPaperlessChangeWakeConsumer(first) error = %v", err)
	}
	if result, err := first.Sync(ctx); !errors.Is(err, ErrReferenceWakeRepositoryUnavailable) || len(result.Events) != 0 {
		t.Fatalf("Sync(uncertain receipt checkpoint) = (%+v, %v), want fail-closed repository error", result, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("wake state after uncertain checkpoint = events:%d wakes:%d; want one accepted synthetic event", len(overview.Events), len(overview.WakeRequests))
	}
	if checkpoint := repository.snapshot(); len(checkpoint.Pending) != 1 || len(checkpoint.Seen) != 0 || checkpoint.Cursor != "" {
		t.Fatalf("checkpoint after uncertain receipt = %+v; want one pending source reference and unchanged cursor", checkpoint)
	}

	provider.page = PaperlessDocumentChangePage{Changes: []PaperlessDocumentChange{}, NextCursor: paperlessChangeCursor}
	reopened, err := newPaperlessChangeWakeConsumer(provider, wakes, repository.reopen())
	if err != nil {
		t.Fatalf("newPaperlessChangeWakeConsumer(reopened) error = %v", err)
	}
	recovered, err := reopened.Sync(ctx)
	if err != nil || len(recovered.Events) != 1 || !recovered.Events[0].Duplicate || recovered.Events[0].WakeCount != 1 {
		t.Fatalf("Sync(recover pending) = (%+v, %v), want exact duplicate receipt and existing wake", recovered, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 {
		t.Fatalf("wake state after pending recovery = events:%d wakes:%d; want no second wake", len(overview.Events), len(overview.WakeRequests))
	}
	if checkpoint := repository.snapshot(); len(checkpoint.Pending) != 0 || len(checkpoint.Seen) != 1 {
		t.Fatalf("checkpoint after pending recovery = %+v; want committed seen reference", checkpoint)
	}
}

func TestPaperlessPilotDisconnectAndExpiredPermissionRefuseChangeSync(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	wakes := paperlessSubscribedWakeCoordinator(t)
	pilot, err := NewSyntheticPaperlessPilot(wakes)
	if err != nil {
		t.Fatalf("NewSyntheticPaperlessPilot() error = %v", err)
	}
	if _, err := pilot.Connect(ctx, true); err != nil {
		t.Fatalf("Connect(synthetic) error = %v", err)
	}
	if _, err := pilot.Disconnect(ctx); err != nil {
		t.Fatalf("Disconnect() error = %v", err)
	}
	if result, err := pilot.SyncDocumentChanges(ctx); !errors.Is(err, ErrNotConnected) || len(result.Events) != 0 {
		t.Fatalf("SyncDocumentChanges(disconnected) = (%+v, %v), want no read/event", result, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("wake state after disconnected sync = %+v; want no event/wake", overview)
	}

	if _, err := pilot.Connect(ctx, true); err != nil {
		t.Fatalf("Reconnect(synthetic) error = %v", err)
	}
	pilot.provider.setPermissionForTest(PermissionExpired)
	if result, err := pilot.SyncDocumentChanges(ctx); !errors.Is(err, ErrPermissionExpired) || len(result.Events) != 0 || result.Connector.State != StateExpired {
		t.Fatalf("SyncDocumentChanges(expired) = (%+v, %v), want explicit expired refusal", result, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 0 || len(overview.WakeRequests) != 0 {
		t.Fatalf("wake state after expired sync = %+v; want no event/wake", overview)
	}
}

func TestPaperlessChangeWakeReplayAndRevocationBlockRuntimeBeforeRun(t *testing.T) {
	t.Run("permission revoked after duplicate replay", func(t *testing.T) {
		provider := newPaperlessChangeWakeTestProvider()
		provider.repeatPage = true
		wakes := paperlessSubscribedWakeCoordinator(t)
		repository := newPaperlessWakeTestRepository()
		consumer, err := newPaperlessChangeWakeConsumer(provider, wakes, repository)
		if err != nil {
			t.Fatalf("newPaperlessChangeWakeConsumer() error = %v", err)
		}
		first, err := consumer.Sync(context.Background())
		if err != nil || first.Accepted != 1 || len(first.Events) != 1 || first.Events[0].Duplicate {
			t.Fatalf("first sync = (%+v, %v), want one normalized synthetic change", first, err)
		}
		replay, err := consumer.Sync(context.Background())
		if err != nil || replay.Accepted != 0 || replay.Duplicates != 1 || len(replay.Events) != 1 || !replay.Events[0].Duplicate ||
			replay.Events[0].EventID != first.Events[0].EventID || len(wakes.Overview().Events) != 1 || len(wakes.Overview().WakeRequests) != 1 {
			t.Fatalf("exact cursor replay = (%+v, %v), want one duplicate receipt and no additional event/wake", replay, err)
		}
		beforeRevocation := repository.snapshot()
		runtime, adapter, session := queuePaperlessWakeForRuntime(t, wakes)

		provider.setPermission(PermissionRevoked)
		denied, err := consumer.Sync(context.Background())
		if !errors.Is(err, ErrPermissionRevoked) || len(denied.Events) != 0 || denied.Connector.Permission != PermissionRevoked {
			t.Fatalf("sync after provider revocation = (%+v, %v), want explicit revoked refusal", denied, err)
		}
		afterRevocation := repository.snapshot()
		if afterRevocation.Revision != beforeRevocation.Revision || afterRevocation.Cursor != beforeRevocation.Cursor {
			t.Fatalf("revocation changed checkpoint from %+v to %+v; want no cursor or revision advance", beforeRevocation, afterRevocation)
		}
		if _, err := runtime.Start(session.ID, session.Grant.ID); !errors.Is(err, agents.ErrWakeNotQueued) {
			t.Fatalf("runtime.Start(after provider revocation) error = %v, want ErrWakeNotQueued", err)
		}
		current, err := runtime.Get(session.ID)
		if err != nil || current.State != agents.StateCancelled || current.Grant.State != agents.GrantRevoked {
			t.Fatalf("runtime session after rejected start = (%+v, %v), want cancelled/revoked", current, err)
		}
		if _, err := runtime.Advance(context.Background(), session.ID, session.Grant.ID); !errors.Is(err, agents.ErrSessionConflict) || adapter.calls != 0 {
			t.Fatalf("runtime advance after revocation = %v, adapter calls %d; want no dispatch", err, adapter.calls)
		}
		if refs := wakes.RuntimeSnapshot().WakeReferences; len(refs) != 1 || refs[0].State != agentcontext.WakeSessionCancelled {
			t.Fatalf("runtime wake projection after revocation = %+v, want cancelled pre-runtime reference", refs)
		}
		if overview := runtime.Overview(); overview.Retention != agents.SessionRetention || overview.Recovery != agents.SessionRecovery {
			t.Fatalf("runtime evidence = retention %q recovery %q; want explicit process-session-only behavior", overview.Retention, overview.Recovery)
		}
	})

	t.Run("disconnect after runtime queue", func(t *testing.T) {
		ctx := context.Background()
		wakes := paperlessSubscribedWakeCoordinator(t)
		pilot, err := NewSyntheticPaperlessPilot(wakes)
		if err != nil {
			t.Fatalf("NewSyntheticPaperlessPilot() error = %v", err)
		}
		if _, err := pilot.Connect(ctx, true); err != nil {
			t.Fatalf("Connect(synthetic) error = %v", err)
		}
		if receipt, err := pilot.SyncDocumentChanges(ctx); err != nil || receipt.Accepted != 1 || len(receipt.Events) != 1 {
			t.Fatalf("SyncDocumentChanges(before disconnect) = (%+v, %v), want one synthetic change", receipt, err)
		}
		runtime, adapter, session := queuePaperlessWakeForRuntime(t, wakes)
		if _, err := pilot.Disconnect(ctx); err != nil {
			t.Fatalf("Disconnect() = %v, want queued wake cancelled", err)
		}
		if _, err := runtime.Start(session.ID, session.Grant.ID); !errors.Is(err, agents.ErrWakeNotQueued) {
			t.Fatalf("runtime.Start(after disconnect) error = %v, want ErrWakeNotQueued", err)
		}
		current, err := runtime.Get(session.ID)
		if err != nil || current.State != agents.StateCancelled || current.Grant.State != agents.GrantRevoked || adapter.calls != 0 {
			t.Fatalf("runtime state after disconnect = (%+v, %v), adapter calls %d; want cancelled with no adapter work", current, err, adapter.calls)
		}
		if refs := wakes.RuntimeSnapshot().WakeReferences; len(refs) != 1 || refs[0].State != agentcontext.WakeSessionCancelled {
			t.Fatalf("runtime wake projection after disconnect = %+v, want cancelled pre-runtime reference", refs)
		}
	})
}

func queuePaperlessWakeForRuntime(t *testing.T, wakes *agentcontext.WakeCoordinator) (*agents.Runtime, *paperlessWakeCountingAdapter, agents.Session) {
	t.Helper()
	refs := wakes.RuntimeSnapshot().WakeReferences
	if len(refs) != 1 || refs[0].State != agentcontext.WakeStateQueued {
		t.Fatalf("runtime wake references before queue = %+v, want one queued event reference", refs)
	}
	adapter := &paperlessWakeCountingAdapter{}
	runtime := agents.NewRuntime(wakes, adapter)
	session, err := runtime.Queue(agents.QueueRequest{
		WakeID: refs[0].ID, ContextScope: []string{agents.ScopeWakeReference},
		ToolScope: []string{agents.ToolWakeStatusRead}, ConfirmExactScope: true,
	})
	if err != nil || session.State != agents.StateQueued {
		t.Fatalf("runtime.Queue(exact wake reference) = (%+v, %v), want queued session", session, err)
	}
	return runtime, adapter, session
}

type paperlessWakeCountingAdapter struct {
	calls int
}

func (adapter *paperlessWakeCountingAdapter) Advance(ctx context.Context, input agents.StepInput) (agents.StepResult, error) {
	adapter.calls++
	return (agents.SyntheticAdapter{}).Advance(ctx, input)
}

func TestPaperlessPilotSyncRoutesChangedFixtureOnlyToOptedInWake(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	wakes := paperlessSubscribedWakeCoordinator(t)
	pilot, err := NewSyntheticPaperlessPilot(wakes)
	if err != nil {
		t.Fatalf("NewSyntheticPaperlessPilot() error = %v", err)
	}
	if _, err := pilot.Connect(ctx, true); err != nil {
		t.Fatalf("Connect(synthetic) error = %v", err)
	}
	first, err := pilot.SyncDocumentChanges(ctx)
	if err != nil || first.Accepted != 1 || len(first.Events) != 1 || first.Connector.CredentialsLoaded || !first.Connector.SessionOnly {
		t.Fatalf("SyncDocumentChanges(first) = (%+v, %v), want one synthetic reference event without credentials", first, err)
	}
	if overview := wakes.Overview(); len(overview.Events) != 1 || len(overview.WakeRequests) != 1 || overview.Events[0].Kind != PaperlessChangeWakeKind || overview.Events[0].Source != PaperlessChangeWakeSource {
		t.Fatalf("wake state after Paperless sync = %+v; want one scoped source-change wake", overview)
	}
	second, err := pilot.SyncDocumentChanges(ctx)
	if err != nil || second.Accepted != 0 || len(second.Events) != 0 {
		t.Fatalf("SyncDocumentChanges(after cursor) = (%+v, %v), want empty completed page", second, err)
	}
	if snapshot := pilot.Snapshot(); snapshot.ProviderContacted || snapshot.ProviderWritesEnabled || len(snapshot.ImportedCopies) != 0 || !snapshot.Connector.CursorAvailable || snapshot.Connector.AcceptedEventCount != 1 {
		t.Fatalf("Paperless fixture snapshot after metadata sync = %+v; want fake-only and no document import side effect", snapshot)
	}
}

type paperlessChangeWakeTestProvider struct {
	mu                 sync.Mutex
	connected          bool
	permission         PermissionState
	permissionAtCommit PermissionState
	page               PaperlessDocumentChangePage
	changes            map[string]PaperlessDocumentChange
	repeatPage         bool
	fetches            int
	afterFetch         func()
}

func newPaperlessChangeWakeTestProvider() *paperlessChangeWakeTestProvider {
	change := PaperlessDocumentChange{
		DocumentID: "synthetic-document-a", FromVersionID: "v1", FromSHA256: strings.Repeat("a", 64),
		ToVersionID: "v2", ToSHA256: strings.Repeat("b", 64), Cursor: "paperless-change:v2",
		OccurredAt: time.Date(2026, time.November, 5, 12, 0, 0, 0, time.UTC),
	}
	return &paperlessChangeWakeTestProvider{
		connected: true, permission: PermissionGranted,
		page:    PaperlessDocumentChangePage{Changes: []PaperlessDocumentChange{change}, NextCursor: paperlessChangeCursor},
		changes: map[string]PaperlessDocumentChange{paperlessChangeExternalID(change): change},
	}
}

func (*paperlessChangeWakeTestProvider) ID() string { return PaperlessSyntheticID }
func (*paperlessChangeWakeTestProvider) DisplayName() string {
	return "Synthetic Paperless change test provider"
}
func (*paperlessChangeWakeTestProvider) EventSource() string { return PaperlessSyntheticSource }

func (provider *paperlessChangeWakeTestProvider) CheckPermission(ctx context.Context) (PermissionState, error) {
	if ctx == nil {
		return PermissionUnknown, ErrPaperlessChangeWakeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return PermissionUnknown, err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if !provider.connected {
		return PermissionNotConnected, nil
	}
	return provider.permission, nil
}

func (provider *paperlessChangeWakeTestProvider) FetchDocumentChanges(ctx context.Context, cursor string) (PaperlessDocumentChangePage, error) {
	if err := ctx.Err(); err != nil {
		return PaperlessDocumentChangePage{}, err
	}
	provider.mu.Lock()
	if !provider.connected {
		provider.mu.Unlock()
		return PaperlessDocumentChangePage{}, ErrNotConnected
	}
	if provider.permission != PermissionGranted {
		permission := provider.permission
		provider.mu.Unlock()
		return PaperlessDocumentChangePage{}, permissionError(permission)
	}
	provider.fetches++
	page := PaperlessDocumentChangePage{NextCursor: cursor}
	if cursor == "" || provider.repeatPage {
		page = provider.page
		page.Changes = append([]PaperlessDocumentChange(nil), page.Changes...)
	}
	hook := provider.afterFetch
	provider.afterFetch = nil
	provider.mu.Unlock()
	if hook != nil {
		hook()
	}
	return page, nil
}

func (provider *paperlessChangeWakeTestProvider) withPermissionAtDocumentChangeCommit(ctx context.Context, commit func() error) error {
	if ctx == nil || commit == nil {
		return ErrPaperlessChangeWakeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if provider.permissionAtCommit != "" {
		provider.permission = provider.permissionAtCommit
		provider.permissionAtCommit = ""
	}
	if !provider.connected {
		return ErrNotConnected
	}
	if provider.permission != PermissionGranted {
		return permissionError(provider.permission)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return commit()
}

func (provider *paperlessChangeWakeTestProvider) findDocumentChangeByExternalIDLocked(externalID string) (PaperlessDocumentChange, bool) {
	change, ok := provider.changes[externalID]
	return change, ok
}

func (provider *paperlessChangeWakeTestProvider) setPermission(permission PermissionState) {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	provider.permission = permission
}

func (provider *paperlessChangeWakeTestProvider) fetchCount() int {
	provider.mu.Lock()
	defer provider.mu.Unlock()
	return provider.fetches
}

type paperlessWakeTestRepoBacking struct {
	mu           sync.Mutex
	checkpoint   ReferenceWakeCheckpoint
	commitCalls  int
	failCommitAt int
}

type paperlessWakeTestRepository struct {
	backing *paperlessWakeTestRepoBacking
}

func newPaperlessWakeTestRepository() *paperlessWakeTestRepository {
	return &paperlessWakeTestRepository{backing: &paperlessWakeTestRepoBacking{checkpoint: ReferenceWakeCheckpoint{
		SchemaVersion: ReferenceWakeCheckpointSchemaVersion,
		StoreID:       "synthetic-paperless-test-store",
		ConnectorID:   PaperlessSyntheticID,
		EventSource:   PaperlessSyntheticSource,
	}}}
}

func (repository *paperlessWakeTestRepository) reopen() *paperlessWakeTestRepository {
	return &paperlessWakeTestRepository{backing: repository.backing}
}

func (repository *paperlessWakeTestRepository) Snapshot(ctx context.Context) (ReferenceWakeCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return ReferenceWakeCheckpoint{}, err
	}
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	return cloneReferenceWakeCheckpoint(repository.backing.checkpoint), nil
}

func (repository *paperlessWakeTestRepository) Commit(ctx context.Context, expectedStoreID string, expectedRevision uint64, next ReferenceWakeCheckpoint) (ReferenceWakeCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return ReferenceWakeCheckpoint{}, err
	}
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	repository.backing.commitCalls++
	if repository.backing.failCommitAt > 0 && repository.backing.commitCalls == repository.backing.failCommitAt {
		return ReferenceWakeCheckpoint{}, errors.New("synthetic Paperless checkpoint commit failure")
	}
	current := repository.backing.checkpoint
	if expectedStoreID != current.StoreID || expectedRevision != current.Revision || next.StoreID != current.StoreID || next.Revision != current.Revision {
		return ReferenceWakeCheckpoint{}, ErrReferenceWakeRepositoryConflict
	}
	next.Revision = current.Revision + 1
	if err := validateReferenceWakeCheckpoint(next); err != nil {
		return ReferenceWakeCheckpoint{}, err
	}
	repository.backing.checkpoint = cloneReferenceWakeCheckpoint(next)
	return cloneReferenceWakeCheckpoint(repository.backing.checkpoint), nil
}

func (repository *paperlessWakeTestRepository) failCommitAt(call int) {
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	repository.backing.failCommitAt = call
}

func (repository *paperlessWakeTestRepository) snapshot() ReferenceWakeCheckpoint {
	repository.backing.mu.Lock()
	defer repository.backing.mu.Unlock()
	return cloneReferenceWakeCheckpoint(repository.backing.checkpoint)
}

func paperlessSubscribedWakeCoordinator(t *testing.T) *agentcontext.WakeCoordinator {
	t.Helper()
	wakes := agentcontext.NewWakeCoordinator()
	if _, err := wakes.SetAgentSubscriptions("commitments-reviewer", []string{PaperlessChangeWakeKind}); err != nil {
		t.Fatalf("SetAgentSubscriptions(Paperless source-change) error = %v", err)
	}
	return wakes
}
