package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/finance"
)

func TestPlaidSandboxSyncCoordinatorCommitsCompleteSyntheticBatchOnce(t *testing.T) {
	var cursors []string
	client := newPlaidSandboxCoordinatorTestClient(t, func(requestCursor string) (*http.Response, error) {
		cursors = append(cursors, requestCursor)
		switch requestCursor {
		case "cursor-before":
			return plaidTestResponse(http.StatusOK, `{"added":[{"account_id":"account-synthetic-01","transaction_id":"transaction-added-01","amount":12.34,"iso_currency_code":"USD","date":"2026-11-18","name":"Synthetic grocery","pending":false}],"modified":[{"account_id":"account-synthetic-01","transaction_id":"transaction-modified-01","amount":8.5,"iso_currency_code":"USD","date":"2026-11-18","name":"Synthetic fuel","pending":false}],"removed":[{"transaction_id":"transaction-removed-01"}],"next_cursor":"cursor-page-1","has_more":true}`), nil
		case "cursor-page-1":
			return plaidTestResponse(http.StatusOK, `{"added":[{"account_id":"account-synthetic-01","transaction_id":"transaction-added-02","amount":3.25,"iso_currency_code":"USD","date":"2026-11-19","name":"Synthetic coffee","pending":true}],"modified":[],"removed":[],"next_cursor":"cursor-after","has_more":false}`), nil
		default:
			return nil, fmt.Errorf("unexpected synthetic cursor %q", requestCursor)
		}
	})
	store := &plaidSandboxCoordinatorTestStore{state: PlaidSandboxTransactionSyncState{Revision: 7, Cursor: "cursor-before", TokenGeneration: 1}}
	coordinator := newPlaidSandboxCoordinator(t, client, store)

	result, err := coordinator.SyncTransactions(context.Background(), "item-synthetic-01")
	if err != nil {
		t.Fatalf("SyncTransactions(synthetic two-page batch) error = %v, want nil", err)
	}
	if fmt.Sprint(cursors) != "[cursor-before cursor-page-1]" {
		t.Errorf("Plaid sync request cursors = %v, want original cursor followed by page cursor", cursors)
	}
	if store.commitCount != 1 || store.commit.ExpectedRevision != 7 || store.commit.ExpectedCursor != "cursor-before" ||
		store.commit.NextCursor != "cursor-after" || store.commit.PageCount != 2 ||
		len(store.commit.Changes.Added) != 2 || len(store.commit.Changes.Modified) != 1 || len(store.commit.Changes.Removed) != 1 {
		t.Errorf("atomic synthetic commit = count %d, %+v; want one complete two-page batch", store.commitCount, store.commit)
	}
	if result.Revision != 8 || result.PageCount != 2 || result.AddedCount != 2 || result.ModifiedCount != 1 ||
		result.RemovedCount != 1 || !result.CursorAdvanced || result.MutationRestarts != 0 {
		t.Errorf("SyncTransactions result = %+v, want count-only receipt for one complete batch", result)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal count-only synthetic result: %v", err)
	}
	for _, privateValue := range []string{"Synthetic grocery", "transaction-added-01", "cursor-after", "access-sandbox-synthetic"} {
		if strings.Contains(string(encoded), privateValue) {
			t.Errorf("count-only result leaked %q: %s", privateValue, encoded)
		}
	}
}

func TestPlaidSandboxSyncCoordinatorPreservesOpaqueMixedCaseItemID(t *testing.T) {
	const itemID = "AbC123Qw9"
	client := newPlaidSandboxCoordinatorTestClientForItem(t, itemID, func(requestCursor string) (*http.Response, error) {
		if requestCursor != "cursor-before" {
			return nil, fmt.Errorf("unexpected synthetic cursor %q", requestCursor)
		}
		return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-after","has_more":false}`), nil
	})
	store := &plaidSandboxCoordinatorTestStore{state: PlaidSandboxTransactionSyncState{Revision: 3, Cursor: "cursor-before", TokenGeneration: 1}}
	coordinator := newPlaidSandboxCoordinator(t, client, store)

	if _, err := coordinator.SyncTransactions(context.Background(), itemID); err != nil {
		t.Fatalf("SyncTransactions(mixed-case provider Item ID) error = %v, want nil", err)
	}
	if store.commit.ItemID != itemID {
		t.Fatalf("committed Item ID = %q, want the exact provider value %q", store.commit.ItemID, itemID)
	}
}

func TestPlaidSandboxSyncCoordinatorRetiresPendingWhenPostedReplacementArrives(t *testing.T) {
	client := newPlaidSandboxCoordinatorTestClient(t, func(requestCursor string) (*http.Response, error) {
		if requestCursor != "cursor-before" {
			return nil, fmt.Errorf("unexpected synthetic cursor %q", requestCursor)
		}
		return plaidTestResponse(http.StatusOK, `{"added":[{"account_id":"account-synthetic-01","transaction_id":"transaction-posted-01","pending_transaction_id":"transaction-pending-01","amount":32.00,"iso_currency_code":"USD","date":"2026-11-19","name":"Synthetic posted purchase","pending":false}],"modified":[],"removed":[],"next_cursor":"cursor-after","has_more":false}`), nil
	})
	store := &plaidSandboxCoordinatorTestStore{state: PlaidSandboxTransactionSyncState{Revision: 2, Cursor: "cursor-before", TokenGeneration: 1}}
	coordinator := newPlaidSandboxCoordinator(t, client, store)

	result, err := coordinator.SyncTransactions(context.Background(), "item-synthetic-01")
	if err != nil {
		t.Fatalf("SyncTransactions(synthetic pending replacement) error = %v, want nil", err)
	}
	if store.commitCount != 1 || len(store.commit.Changes.Added) != 1 || len(store.commit.Changes.Removed) != 1 ||
		store.commit.Changes.Removed[0].TransactionID != "transaction-pending-01" {
		t.Fatalf("normalized synthetic commit = %+v, want posted row plus pending tombstone", store.commit)
	}
	if result.AddedCount != 1 || result.RemovedCount != 1 || result.ModifiedCount != 0 {
		t.Fatalf("normalized sync counts = %+v, want one posted add and one pending removal", result)
	}
}

func TestPlaidSandboxSyncCoordinatorDiscardsMutationBatchAndRestartsOriginalCursor(t *testing.T) {
	var cursors []string
	call := 0
	client := newPlaidSandboxCoordinatorTestClient(t, func(requestCursor string) (*http.Response, error) {
		call++
		cursors = append(cursors, requestCursor)
		switch call {
		case 1:
			return plaidTestResponse(http.StatusOK, `{"added":[{"account_id":"account-synthetic-01","transaction_id":"transaction-discarded-01","amount":1,"iso_currency_code":"USD","date":"2026-11-18","name":"Discard this page","pending":false}],"modified":[],"removed":[],"next_cursor":"cursor-page-1","has_more":true}`), nil
		case 2:
			return plaidTestResponse(http.StatusBadRequest, `{"error_code":"TRANSACTIONS_SYNC_MUTATION_DURING_PAGINATION"}`), nil
		case 3:
			return plaidTestResponse(http.StatusOK, `{"added":[{"account_id":"account-synthetic-01","transaction_id":"transaction-kept-01","amount":2,"iso_currency_code":"USD","date":"2026-11-19","name":"Keep this page","pending":false}],"modified":[],"removed":[],"next_cursor":"cursor-after","has_more":false}`), nil
		default:
			return nil, fmt.Errorf("unexpected synthetic call %d", call)
		}
	})
	store := &plaidSandboxCoordinatorTestStore{state: PlaidSandboxTransactionSyncState{Revision: 3, Cursor: "cursor-before", TokenGeneration: 1}}
	coordinator := newPlaidSandboxCoordinator(t, client, store)

	result, err := coordinator.SyncTransactions(context.Background(), "item-synthetic-01")
	if err != nil {
		t.Fatalf("SyncTransactions(synthetic mutation restart) error = %v, want nil", err)
	}
	if fmt.Sprint(cursors) != "[cursor-before cursor-page-1 cursor-before]" {
		t.Errorf("Plaid sync cursors after mutation = %v, want restart from original cursor", cursors)
	}
	if store.commitCount != 1 || len(store.commit.Changes.Added) != 1 ||
		store.commit.Changes.Added[0].TransactionID != "transaction-kept-01" || result.MutationRestarts != 1 {
		t.Errorf("post-mutation commit/result = %+v / %+v, want only the restarted complete batch", store.commit, result)
	}
}

func TestPlaidSandboxSyncCoordinatorDoesNotCommitPartialOrCyclicBatch(t *testing.T) {
	tests := []struct {
		name    string
		handler func(string) (*http.Response, error)
		wantErr error
	}{
		{
			name: "provider failure after first page",
			handler: func(cursor string) (*http.Response, error) {
				if cursor == "cursor-before" {
					return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-page-1","has_more":true}`), nil
				}
				return plaidTestResponse(http.StatusInternalServerError, `{}`), nil
			},
			wantErr: ErrPlaidSandboxUnavailable,
		},
		{
			name: "cursor cycle",
			handler: func(cursor string) (*http.Response, error) {
				if cursor == "cursor-before" {
					return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-page-1","has_more":true}`), nil
				}
				return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-before","has_more":true}`), nil
			},
			wantErr: ErrPlaidSandboxResponse,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			store := &plaidSandboxCoordinatorTestStore{state: PlaidSandboxTransactionSyncState{Revision: 2, Cursor: "cursor-before", TokenGeneration: 1}}
			coordinator := newPlaidSandboxCoordinator(t, newPlaidSandboxCoordinatorTestClient(t, testCase.handler), store)
			if _, err := coordinator.SyncTransactions(context.Background(), "item-synthetic-01"); !errors.Is(err, testCase.wantErr) {
				t.Errorf("SyncTransactions(failed batch) error = %v, want %v", err, testCase.wantErr)
			}
			if store.commitCount != 0 {
				t.Errorf("atomic commit count after %s = %d, want zero", testCase.name, store.commitCount)
			}
		})
	}
}

func TestPlaidSandboxSyncCoordinatorRejectsTokenReplacementOrRevocationDuringCollection(t *testing.T) {
	tests := []struct {
		name    string
		respond func(*plaidTestTokenStore, string) (*http.Response, error)
	}{
		{
			name: "replacement before next page",
			respond: func(tokens *plaidTestTokenStore, cursor string) (*http.Response, error) {
				if cursor == "cursor-before" {
					clear(tokens.token)
					tokens.token = []byte("access-sandbox-replacement")
					tokens.generation++
					return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-page-1","has_more":true}`), nil
				}
				return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-after","has_more":false}`), nil
			},
		},
		{
			name: "revoked after final page response",
			respond: func(tokens *plaidTestTokenStore, _ string) (*http.Response, error) {
				clear(tokens.token)
				tokens.token = nil
				return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-after","has_more":false}`), nil
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			tokens := &plaidTestTokenStore{itemID: "item-synthetic-01", token: []byte("access-sandbox-synthetic"), generation: 1}
			client, err := NewPlaidSandboxClient(&http.Client{Transport: plaidTestRoundTripper(func(request *http.Request) (*http.Response, error) {
				var payload struct {
					Cursor string `json:"cursor"`
				}
				if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
					return nil, err
				}
				return testCase.respond(tokens, payload.Cursor)
			})}, plaidTestCredentials{}, tokens)
			if err != nil {
				t.Fatalf("NewPlaidSandboxClient(synthetic token-change transport) error = %v", err)
			}
			store := &plaidSandboxCoordinatorTestStore{state: PlaidSandboxTransactionSyncState{Revision: 4, Cursor: "cursor-before", TokenGeneration: 1}}
			coordinator := newPlaidSandboxCoordinator(t, client, store)
			if _, err := coordinator.SyncTransactions(context.Background(), "item-synthetic-01"); !errors.Is(err, ErrPlaidSandboxTokenChanged) {
				t.Errorf("SyncTransactions(after token %s) error = %v, want ErrPlaidSandboxTokenChanged", testCase.name, err)
			}
			if store.commitCount != 0 {
				t.Errorf("atomic commit count after token %s = %d, want zero", testCase.name, store.commitCount)
			}
		})
	}
}

func TestPlaidSandboxSyncCoordinatorSkipsNoOpAndRejectsInexactCommitReadback(t *testing.T) {
	t.Run("no change", func(t *testing.T) {
		store := &plaidSandboxCoordinatorTestStore{state: PlaidSandboxTransactionSyncState{Revision: 5, Cursor: "cursor-before", TokenGeneration: 1}}
		coordinator := newPlaidSandboxCoordinator(t, newPlaidSandboxCoordinatorTestClient(t, func(string) (*http.Response, error) {
			return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-before","has_more":false}`), nil
		}), store)
		result, err := coordinator.SyncTransactions(context.Background(), "item-synthetic-01")
		if err != nil || result.Revision != 5 || result.PageCount != 1 || result.CursorAdvanced || store.commitCount != 0 {
			t.Errorf("no-op sync = %+v, %v, commits %d; want unchanged revision and no write", result, err, store.commitCount)
		}
	})

	t.Run("wrong cursor readback", func(t *testing.T) {
		store := &plaidSandboxCoordinatorTestStore{state: PlaidSandboxTransactionSyncState{Revision: 5, Cursor: "cursor-before", TokenGeneration: 1}, wrongReceiptCursor: true}
		coordinator := newPlaidSandboxCoordinator(t, newPlaidSandboxCoordinatorTestClient(t, func(string) (*http.Response, error) {
			return plaidTestResponse(http.StatusOK, `{"added":[],"modified":[],"removed":[],"next_cursor":"cursor-after","has_more":false}`), nil
		}), store)
		if _, err := coordinator.SyncTransactions(context.Background(), "item-synthetic-01"); !errors.Is(err, ErrPlaidSandboxSyncUnknown) {
			t.Errorf("SyncTransactions(inexact commit readback) error = %v, want ErrPlaidSandboxSyncUnknown", err)
		}
		if store.commitCount != 1 {
			t.Errorf("atomic commit count after inexact readback = %d, want one potentially-applied commit", store.commitCount)
		}
	})
}

func newPlaidSandboxCoordinatorTestClient(t *testing.T, respond func(string) (*http.Response, error)) *PlaidSandboxClient {
	return newPlaidSandboxCoordinatorTestClientForItem(t, "item-synthetic-01", respond)
}

func newPlaidSandboxCoordinatorTestClientForItem(t *testing.T, itemID string, respond func(string) (*http.Response, error)) *PlaidSandboxClient {
	t.Helper()
	client, err := NewPlaidSandboxClient(&http.Client{Transport: plaidTestRoundTripper(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/transactions/sync" {
			return nil, fmt.Errorf("unexpected synthetic route %q", request.URL.Path)
		}
		var payload struct {
			Cursor string `json:"cursor"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			return nil, fmt.Errorf("decode synthetic sync request: %w", err)
		}
		return respond(payload.Cursor)
	})}, plaidTestCredentials{}, &plaidTestTokenStore{itemID: itemID, token: []byte("access-sandbox-synthetic"), generation: 1})
	if err != nil {
		t.Fatalf("NewPlaidSandboxClient(synthetic coordinator transport) error = %v, want nil", err)
	}
	return client
}

func newPlaidSandboxCoordinator(t *testing.T, client *PlaidSandboxClient, store *plaidSandboxCoordinatorTestStore) *PlaidSandboxTransactionSyncCoordinator {
	t.Helper()
	coordinator, err := NewPlaidSandboxTransactionSyncCoordinator(client, store)
	if err != nil {
		t.Fatalf("NewPlaidSandboxTransactionSyncCoordinator(synthetic seams) error = %v, want nil", err)
	}
	return coordinator
}

type plaidSandboxCoordinatorTestStore struct {
	state              PlaidSandboxTransactionSyncState
	commit             PlaidSandboxTransactionSyncCommit
	commitCount        int
	wrongReceiptCursor bool
}

func (store *plaidSandboxCoordinatorTestStore) LoadPlaidSandboxTransactionSyncState(_ context.Context, _ string) (PlaidSandboxTransactionSyncState, error) {
	return store.state, nil
}

func (store *plaidSandboxCoordinatorTestStore) ListPlaidSandboxItems(context.Context) ([]finance.PlaidItemSummary, error) {
	return nil, nil
}

func (store *plaidSandboxCoordinatorTestStore) CommitPlaidSandboxTransactionSyncBatch(_ context.Context, commit PlaidSandboxTransactionSyncCommit) (PlaidSandboxTransactionSyncReceipt, error) {
	store.commitCount++
	store.commit = PlaidSandboxTransactionSyncCommit{
		ItemID: commit.ItemID, ExpectedRevision: commit.ExpectedRevision, ExpectedCursor: commit.ExpectedCursor,
		NextCursor: commit.NextCursor, PageCount: commit.PageCount, Changes: clonePlaidSandboxTransactionSyncChanges(commit.Changes),
	}
	store.state = PlaidSandboxTransactionSyncState{Revision: commit.ExpectedRevision + 1, Cursor: commit.NextCursor, TokenGeneration: commit.TokenGeneration}
	receiptCursor := store.state.Cursor
	if store.wrongReceiptCursor {
		receiptCursor = "cursor-wrong-readback"
	}
	return PlaidSandboxTransactionSyncReceipt{
		ItemID: commit.ItemID, Revision: store.state.Revision, Cursor: receiptCursor, TokenGeneration: commit.TokenGeneration, PageCount: commit.PageCount,
		AddedCount: len(commit.Changes.Added), ModifiedCount: len(commit.Changes.Modified), RemovedCount: len(commit.Changes.Removed),
	}, nil
}
