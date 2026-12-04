package gmail

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"
)

// Observe the exact slices handed to the store without changing its copy and
// commit behavior. The synthetic mailbox clones committed source bytes.
type observingHistoryMailbox struct {
	ProtectedMailboxStore
	observed           [][]byte
	original           [][]byte
	beforeSourceCommit func()
	failSourceCommit   error
}

func (store *observingHistoryMailbox) CommitHistoryPage(ctx context.Context, ownerID, fingerprint string, expected, next HistoryState, sources []SourceRecord) (int, error) {
	if len(sources) > 0 {
		for _, source := range sources {
			store.observed = append(store.observed, source.RawResponse)
			store.original = append(store.original, append([]byte(nil), source.RawResponse...))
		}
		if store.beforeSourceCommit != nil {
			hook := store.beforeSourceCommit
			store.beforeSourceCommit = nil
			hook()
		}
		if store.failSourceCommit != nil {
			err := store.failSourceCommit
			store.failSourceCommit = nil
			return 0, err
		}
	}
	return store.ProtectedMailboxStore.CommitHistoryPage(ctx, ownerID, fingerprint, expected, next, sources)
}

func requireWipedHistoryResponses(t *testing.T, store *observingHistoryMailbox, want int) {
	t.Helper()
	if len(store.observed) != want || len(store.original) != want {
		t.Fatalf("observed source commits=%d original copies=%d, want %d", len(store.observed), len(store.original), want)
	}
	for index, raw := range store.observed {
		original := store.original[index]
		if len(raw) == 0 || len(raw) != len(original) || bytes.Equal(original, make([]byte, len(original))) {
			t.Fatalf("source %d had no captured synthetic bytes before commit", index)
		}
		if !bytes.Equal(raw, make([]byte, len(raw))) {
			t.Fatalf("source %d retained raw message bytes after commit outcome", index)
		}
	}
}

func TestHistorySyncWipesRawSourceBytesAndPreservesCursorOnCommitOutcomes(t *testing.T) {
	for _, outcome := range []string{"success", "store_failure", "cancellation"} {
		t.Run(outcome, func(t *testing.T) {
			client, google, _, mailbox, _, _, _ := newAuthenticatedTestClient(t)
			account, err := mailbox.LoadConnectedAccount(context.Background(), testOwner.OwnerID)
			if err != nil {
				t.Fatal(err)
			}
			before, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
			if err != nil {
				t.Fatal(err)
			}
			google.mu.Lock()
			google.profileHistoryID = "102"
			google.historyPages = []string{`{"historyId":"102","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}}]}]}`}
			google.mu.Unlock()

			observing := &observingHistoryMailbox{ProtectedMailboxStore: mailbox}
			client.mailbox = observing
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch outcome {
			case "store_failure":
				observing.failSourceCommit = errors.New("synthetic source commit failure")
			case "cancellation":
				observing.beforeSourceCommit = cancel
			}

			receipt, syncErr := client.SyncHistory(ctx, testOwner, testSelection())
			requireWipedHistoryResponses(t, observing, 1)
			if outcome == "success" {
				if syncErr != nil || receipt.Captured != 1 || receipt.Duplicates != 0 || receipt.More {
					t.Fatalf("successful synthetic history sync = %+v, %v; want one capture", receipt, syncErr)
				}
			} else {
				if !errors.Is(syncErr, ErrProtectedMailboxUnavailable) || receipt != (HistoryReceipt{}) || mailbox.sourceCount() != 0 {
					t.Fatalf("failed synthetic history sync = %+v, %v, sources=%d; want no capture or partial receipt", receipt, syncErr, mailbox.sourceCount())
				}
				pending, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
				wantPending := cloneHistoryState(before)
				wantPending.TargetHistoryID = "102"
				wantPending.PendingThreadIDs = []string{"thread-1"}
				if err != nil || !reflect.DeepEqual(pending, wantPending) {
					t.Fatalf("failed source commit cursor = %+v, %v; want exact pending thread %+v", pending, err, wantPending)
				}
				google.mu.Lock()
				historyCalls := google.historyCalls
				google.mu.Unlock()
				retry, err := client.SyncHistory(context.Background(), testOwner, testSelection())
				if err != nil || retry.Captured != 1 || retry.Duplicates != 0 || retry.More {
					t.Fatalf("retry after %s = %+v, %v; want one recovered source", outcome, retry, err)
				}
				requireWipedHistoryResponses(t, observing, 2)
				google.mu.Lock()
				afterRetryCalls := google.historyCalls
				google.mu.Unlock()
				if afterRetryCalls != historyCalls {
					t.Fatalf("history page refetched after %s: calls %d -> %d", outcome, historyCalls, afterRetryCalls)
				}
			}

			final, err := mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
			if err != nil || final.StartHistoryID != "102" || final.TargetHistoryID != "" || len(final.PendingThreadIDs) != 0 || mailbox.sourceCount() != 1 {
				t.Fatalf("final history cursor = %+v, %v, sources=%d; want one source and cursor 102", final, err, mailbox.sourceCount())
			}
			sources, err := client.ListSources(context.Background(), testOwner, 10)
			if err != nil || len(sources) != 1 {
				t.Fatalf("protected synthetic source index = %+v, %v; want one source", sources, err)
			}
			readback, err := client.ReadSource(context.Background(), testOwner, account.Fingerprint, sources[0].SourceRef)
			if err != nil || readback.SHA256 != sources[0].SHA256 || len(readback.Messages) != 1 || readback.Messages[0].BodyText != "[SYNTHETIC] Hello from a bounded local fixture." {
				t.Fatalf("saved synthetic source readback = %+v, %v; want intact content and digest", readback, err)
			}

			google.mu.Lock()
			google.profileHistoryID = "103"
			google.historyPages = []string{`{"historyId":"103","history":[{"messagesAdded":[{"message":{"id":"message-1","threadId":"thread-1"}}]}]}`}
			google.mu.Unlock()
			replay, err := client.SyncHistory(context.Background(), testOwner, testSelection())
			if err != nil || replay.Captured != 0 || replay.Duplicates != 1 || mailbox.sourceCount() != 1 {
				t.Fatalf("exact synthetic replay = %+v, %v, sources=%d; want deduplication", replay, err, mailbox.sourceCount())
			}
			wantObservations := 2
			if outcome != "success" {
				wantObservations = 3
			}
			requireWipedHistoryResponses(t, observing, wantObservations)
			final, err = mailbox.LoadHistoryState(context.Background(), testOwner.OwnerID, account.Fingerprint)
			if err != nil || final.StartHistoryID != "103" || final.TargetHistoryID != "" || len(final.PendingThreadIDs) != 0 {
				t.Fatalf("replay history cursor = %+v, %v; want complete cursor 103", final, err)
			}
		})
	}
}
