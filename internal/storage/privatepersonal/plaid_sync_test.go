package privatepersonal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/finance"
)

func TestPlaidSandboxProtectedStorePersistsAtomicBatchScopesOwnerAndForgetsLocally(t *testing.T) {
	ctx := context.Background()
	db := openTestDatabase(t, filepath.Join(t.TempDir(), "plaid-sync.db"))
	store := openSyntheticStore(t, db)
	ownerA := householdPlanTestOwnerID("plaid-sync-owner-a")
	ownerB := householdPlanTestOwnerID("plaid-sync-owner-b")
	ownerAStore, err := newPlaidSandboxSyncStoreAdapter(store, ownerA)
	if err != nil {
		t.Fatalf("new owner A Plaid store adapter: %v", err)
	}
	ownerBStore, err := newPlaidSandboxSyncStoreAdapter(store, ownerB)
	if err != nil {
		t.Fatalf("new owner B Plaid store adapter: %v", err)
	}
	if generation, err := ownerAStore.SavePlaidSandboxItemToken(ctx, "item-synthetic-01", []byte("access-sandbox-synthetic")); err != nil || generation != 1 {
		t.Fatalf("SavePlaidSandboxItemToken(synthetic Item) = %d, %v; want generation 1", generation, err)
	}
	initial, err := ownerAStore.LoadPlaidSandboxTransactionSyncState(ctx, "item-synthetic-01")
	if err != nil || initial.Revision != 0 || initial.Cursor != "" || initial.TokenGeneration != 1 {
		t.Fatalf("initial protected sync state = %+v, %v; want empty cursor and generation 1", initial, err)
	}
	if _, err := ownerBStore.LoadPlaidSandboxItemToken(ctx, "item-synthetic-01"); !errors.Is(err, finance.ErrPlaidItemTokenMissing) {
		t.Fatalf("owner B token read = %v; want owner isolation", err)
	}

	commit := plaidSyncCommitFixture("item-synthetic-01", initial)
	receipt, err := ownerAStore.CommitPlaidSandboxTransactionSyncBatch(ctx, commit)
	if err != nil || receipt.Revision != 1 || receipt.Cursor != "cursor-after" || receipt.PageCount != 2 ||
		receipt.TokenGeneration != 1 || receipt.AddedCount != 1 || receipt.ModifiedCount != 1 || receipt.RemovedCount != 1 {
		t.Fatalf("CommitPlaidSandboxTransactionSyncBatch(synthetic) = %+v, %v; want exact durable receipt", receipt, err)
	}
	state, err := ownerAStore.LoadPlaidSandboxTransactionSyncState(ctx, "item-synthetic-01")
	if err != nil || state.Revision != 1 || state.Cursor != "cursor-after" || state.TokenGeneration != 1 {
		t.Fatalf("sync state after transaction commit = %+v, %v; want atomic revision/cursor", state, err)
	}
	transactions, err := ownerAStore.Transactions(ctx, "item-synthetic-01")
	if err != nil || len(transactions) != 2 || transactions[0].TransactionID != "transaction-added-01" || transactions[1].TransactionID != "transaction-modified-01" {
		t.Fatalf("active transaction readback = %+v, %v; want two current synthetic rows", transactions, err)
	}
	ownerBRows, err := ownerBStore.Transactions(ctx, "item-synthetic-01")
	if !errors.Is(err, finance.ErrPlaidItemTokenMissing) || len(ownerBRows) != 0 {
		t.Fatalf("owner B transaction readback = %+v, %v; want no owner A data", ownerBRows, err)
	}
	if _, err := ownerAStore.CommitPlaidSandboxTransactionSyncBatch(ctx, commit); !errors.Is(err, finance.ErrPlaidSyncConflict) {
		t.Fatalf("replay stale batch commit = %v; want compare-and-swap conflict", err)
	}
	if err := ownerAStore.ForgetItem(ctx, "item-synthetic-01"); err != nil {
		t.Fatalf("ForgetItem(local synthetic data): %v", err)
	}
	var remainingRows, remainingSyncState int
	if err := store.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_plaid_transactions WHERE owner_id = ? AND item_id = ?`, ownerA, "item-synthetic-01").Scan(&remainingRows); err != nil {
		t.Fatalf("count transactions after local forget: %v", err)
	}
	if err := store.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_plaid_sync_state WHERE owner_id = ? AND item_id = ?`, ownerA, "item-synthetic-01").Scan(&remainingSyncState); err != nil {
		t.Fatalf("count sync state after local forget: %v", err)
	}
	if remainingRows != 0 || remainingSyncState != 0 {
		t.Fatalf("local rows after forget = transactions %d, cursors %d; want zero", remainingRows, remainingSyncState)
	}
	if _, err := ownerAStore.LoadPlaidSandboxItemToken(ctx, "item-synthetic-01"); !errors.Is(err, finance.ErrPlaidItemTokenMissing) {
		t.Fatalf("token read after local forget = %v; want revoked token unavailable", err)
	}
}

func TestPlaidSandboxProtectedStorePreservesOpaqueMixedCaseItemID(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "plaid-opaque-item.db")))
	ownerID := householdPlanTestOwnerID("plaid-opaque-item-owner")
	adapter, err := newPlaidSandboxSyncStoreAdapter(store, ownerID)
	if err != nil {
		t.Fatalf("new Plaid adapter: %v", err)
	}
	const itemID = "AbC123Qw9"
	if generation, err := adapter.SavePlaidSandboxItemToken(ctx, itemID, []byte("access-sandbox-synthetic")); err != nil || generation != 1 {
		t.Fatalf("SavePlaidSandboxItemToken(%q) = %d, %v; want generation 1", itemID, generation, err)
	}
	items, err := adapter.ListPlaidSandboxItems(ctx)
	if err != nil || len(items) != 1 || items[0].ItemID != itemID {
		t.Fatalf("ListPlaidSandboxItems() = %+v, %v; want exact provider ID %q", items, err, itemID)
	}
	state, err := adapter.LoadPlaidSandboxTransactionSyncState(ctx, itemID)
	if err != nil || state.TokenGeneration != 1 {
		t.Fatalf("LoadPlaidSandboxTransactionSyncState(%q) = %+v, %v; want generation 1", itemID, state, err)
	}
	commit := plaidSyncCommitFixture(itemID, state)
	receipt, err := adapter.CommitPlaidSandboxTransactionSyncBatch(ctx, commit)
	if err != nil || receipt.ItemID != itemID || receipt.Revision != 1 {
		t.Fatalf("CommitPlaidSandboxTransactionSyncBatch(%q) = %+v, %v; want exact ID and revision 1", itemID, receipt, err)
	}
	if _, err := adapter.LoadPlaidSandboxItemToken(ctx, "abc123qw9"); !errors.Is(err, finance.ErrPlaidItemTokenMissing) {
		t.Fatalf("lowercased Item ID lookup error = %v; want case-sensitive miss", err)
	}
}

func TestPlaidSandboxProtectedStoreDoesNotKeepPendingAndPostedReplacementTogether(t *testing.T) {
	tests := []struct {
		name      string
		sameBatch bool
	}{
		{name: "pending already stored"},
		{name: "pending and posted arrive together", sameBatch: true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "plaid-lifecycle.db")))
			adapter, err := newPlaidSandboxSyncStoreAdapter(store, householdPlanTestOwnerID("plaid-lifecycle-owner"))
			if err != nil {
				t.Fatalf("new synthetic Plaid store adapter: %v", err)
			}
			if _, err := adapter.SavePlaidSandboxItemToken(ctx, "item-synthetic-01", []byte("access-sandbox-synthetic")); err != nil {
				t.Fatalf("save synthetic Item token: %v", err)
			}
			state, err := adapter.LoadPlaidSandboxTransactionSyncState(ctx, "item-synthetic-01")
			if err != nil {
				t.Fatalf("load initial synthetic sync state: %v", err)
			}
			pending := finance.PlaidTransaction{
				AccountID: "account-synthetic-01", TransactionID: "transaction-pending-01", Amount: json.Number("30.00"),
				CurrencyCode: "USD", Date: "2026-11-19", Name: "Synthetic pending card hold", Pending: true,
			}
			posted := finance.PlaidTransaction{
				AccountID: "account-synthetic-01", TransactionID: "transaction-posted-01", PendingTransactionID: pending.TransactionID,
				Amount: json.Number("32.00"), CurrencyCode: "USD", Date: "2026-11-19", Name: "Synthetic posted card purchase",
			}
			if !testCase.sameBatch {
				pendingCommit := finance.PlaidTransactionSyncCommit{
					ItemID: "item-synthetic-01", ExpectedRevision: state.Revision, ExpectedCursor: state.Cursor,
					TokenGeneration: state.TokenGeneration, NextCursor: "cursor-pending", PageCount: 1,
					Changes: finance.PlaidTransactionSyncChanges{Added: []finance.PlaidTransaction{pending}},
				}
				if _, err := adapter.CommitPlaidSandboxTransactionSyncBatch(ctx, pendingCommit); err != nil {
					t.Fatalf("commit initial pending synthetic transaction: %v", err)
				}
				state, err = adapter.LoadPlaidSandboxTransactionSyncState(ctx, "item-synthetic-01")
				if err != nil {
					t.Fatalf("reload synthetic sync state: %v", err)
				}
			}

			added := []finance.PlaidTransaction{posted}
			if testCase.sameBatch {
				added = []finance.PlaidTransaction{pending, posted}
			}
			commit := finance.PlaidTransactionSyncCommit{
				ItemID: "item-synthetic-01", ExpectedRevision: state.Revision, ExpectedCursor: state.Cursor,
				TokenGeneration: state.TokenGeneration, NextCursor: "cursor-posted", PageCount: 1,
				Changes: finance.PlaidTransactionSyncChanges{Added: added},
			}
			receipt, err := adapter.CommitPlaidSandboxTransactionSyncBatch(ctx, commit)
			if err != nil || receipt.AddedCount != 1 || receipt.RemovedCount != 1 {
				t.Fatalf("CommitPlaidSandboxTransactionSyncBatch(posted replacement) = %+v, %v; want one current add and one pending removal", receipt, err)
			}
			transactions, err := adapter.Transactions(ctx, "item-synthetic-01")
			if err != nil || len(transactions) != 1 || transactions[0].TransactionID != posted.TransactionID || transactions[0].Pending {
				t.Fatalf("active synthetic transactions after replacement = %+v, %v; want posted row only", transactions, err)
			}
			var pendingState string
			if err := store.conn.QueryRowContext(ctx, `SELECT state FROM bhg_private_personal_plaid_transactions WHERE item_id = ? AND transaction_id = ?`,
				"item-synthetic-01", pending.TransactionID).Scan(&pendingState); err != nil || pendingState != "removed" {
				t.Fatalf("pending predecessor tombstone = %q, %v; want removed", pendingState, err)
			}
		})
	}
}

func TestPlaidSandboxProtectedStoreRollsBackCursorAndTransactionsTogether(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "plaid-sync-rollback.db")))
	adapter, err := newPlaidSandboxSyncStoreAdapter(store, householdPlanTestOwnerID("plaid-sync-rollback-owner"))
	if err != nil {
		t.Fatalf("new synthetic Plaid store adapter: %v", err)
	}
	if _, err := adapter.SavePlaidSandboxItemToken(ctx, "item-synthetic-01", []byte("access-sandbox-synthetic")); err != nil {
		t.Fatalf("save synthetic Item token: %v", err)
	}
	initial, err := adapter.LoadPlaidSandboxTransactionSyncState(ctx, "item-synthetic-01")
	if err != nil {
		t.Fatalf("load initial sync state: %v", err)
	}
	if _, err := store.conn.ExecContext(ctx, `CREATE TRIGGER plaid_sync_fail_insert BEFORE INSERT ON bhg_private_personal_plaid_transactions BEGIN SELECT RAISE(ABORT, 'synthetic failure between cursor and transaction write'); END`); err != nil {
		t.Fatalf("install rollback trigger: %v", err)
	}
	commit := plaidSyncCommitFixture("item-synthetic-01", initial)
	if _, err := adapter.CommitPlaidSandboxTransactionSyncBatch(ctx, commit); !errors.Is(err, finance.ErrPlaidSyncNotCommitted) {
		t.Fatalf("Commit(with injected write failure) error = %v; want definite rollback", err)
	}
	var stateCount, transactionCount int
	if err := store.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_plaid_sync_state WHERE item_id = ?`, "item-synthetic-01").Scan(&stateCount); err != nil {
		t.Fatalf("count sync state after rollback: %v", err)
	}
	if err := store.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_plaid_transactions WHERE item_id = ?`, "item-synthetic-01").Scan(&transactionCount); err != nil {
		t.Fatalf("count transaction rows after rollback: %v", err)
	}
	if stateCount != 0 || transactionCount != 0 {
		t.Fatalf("rows after injected failure = state %d, transactions %d; want neither side partially written", stateCount, transactionCount)
	}
	if _, err := store.conn.ExecContext(ctx, `DROP TRIGGER plaid_sync_fail_insert`); err != nil {
		t.Fatalf("drop rollback trigger: %v", err)
	}
	if _, err := adapter.CommitPlaidSandboxTransactionSyncBatch(ctx, commit); err != nil {
		t.Fatalf("Commit(after rollback): %v; want full atomic batch", err)
	}
}

func TestPlaidSandboxProtectedStoreOnlyOneConcurrentExpectedCursorCommitWins(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "plaid-sync-cas.db")
	dbA := openTestDatabase(t, databasePath)
	storeA := openSyntheticStore(t, dbA)
	ownerID := householdPlanTestOwnerID("plaid-sync-cas-owner")
	adapterA, err := newPlaidSandboxSyncStoreAdapter(storeA, ownerID)
	if err != nil {
		t.Fatalf("new adapter A: %v", err)
	}
	if _, err := adapterA.SavePlaidSandboxItemToken(ctx, "item-synthetic-01", []byte("access-sandbox-synthetic")); err != nil {
		t.Fatalf("save synthetic Item token: %v", err)
	}
	state, err := adapterA.LoadPlaidSandboxTransactionSyncState(ctx, "item-synthetic-01")
	if err != nil {
		t.Fatalf("load expected cursor: %v", err)
	}
	storeB := openSyntheticStore(t, openTestDatabase(t, databasePath))
	adapterB, err := newPlaidSandboxSyncStoreAdapter(storeB, ownerID)
	if err != nil {
		t.Fatalf("new adapter B: %v", err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for index, adapter := range []*PlaidSandboxSyncStoreAdapter{adapterA, adapterB} {
		wait.Add(1)
		go func(index int, adapter *PlaidSandboxSyncStoreAdapter) {
			defer wait.Done()
			<-start
			commit := plaidSyncCommitFixture("item-synthetic-01", state)
			commit.Changes.Added[0].TransactionID = fmt.Sprintf("transaction-concurrent-%02d", index+1)
			_, err := adapter.CommitPlaidSandboxTransactionSyncBatch(ctx, commit)
			results <- err
		}(index, adapter)
	}
	close(start)
	wait.Wait()
	close(results)
	wins := 0
	losers := 0
	for err := range results {
		if err == nil {
			wins++
		} else if errors.Is(err, finance.ErrPlaidSyncConflict) || errors.Is(err, finance.ErrPlaidSyncNotCommitted) {
			losers++
		} else {
			t.Errorf("competing commit error = %v; want one winner and a compare-and-swap loss", err)
		}
	}
	if wins != 1 || losers != 1 {
		t.Fatalf("same-cursor commit results = %d wins, %d losers; want exactly one each", wins, losers)
	}
	final, err := adapterA.LoadPlaidSandboxTransactionSyncState(ctx, "item-synthetic-01")
	if err != nil || final.Revision != 1 || final.Cursor != "cursor-after" {
		t.Fatalf("sync state after competing commits = %+v, %v; want exactly one cursor advance", final, err)
	}
}

func TestPlaidSandboxCoordinatorRejectsRevokedProtectedTokenBeforeCommit(t *testing.T) {
	ctx := context.Background()
	store := openSyntheticStore(t, openTestDatabase(t, filepath.Join(t.TempDir(), "plaid-sync-revoked.db")))
	ownerID := householdPlanTestOwnerID("plaid-sync-revoked-owner")
	adapter, err := newPlaidSandboxSyncStoreAdapter(store, ownerID)
	if err != nil {
		t.Fatalf("new protected Plaid adapter: %v", err)
	}
	if _, err := adapter.SavePlaidSandboxItemToken(ctx, "item-synthetic-01", []byte("access-sandbox-synthetic")); err != nil {
		t.Fatalf("save synthetic token: %v", err)
	}
	client, err := execution.NewPlaidSandboxClient(&http.Client{Transport: protectedPlaidRoundTripper(func(*http.Request) (*http.Response, error) {
		if err := adapter.DeletePlaidSandboxItemToken(ctx, "item-synthetic-01"); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"added":[{"account_id":"account-synthetic-01","transaction_id":"transaction-synthetic-01","amount":1.25,"iso_currency_code":"USD","date":"2026-11-19","name":"Synthetic test row","pending":false}],"modified":[],"removed":[],"next_cursor":"cursor-after","has_more":false}`))}, nil
	})}, protectedPlaidCredentials{}, adapter)
	if err != nil {
		t.Fatalf("NewPlaidSandboxClient(protected synthetic store) = %v", err)
	}
	coordinator, err := execution.NewPlaidSandboxTransactionSyncCoordinator(client, adapter)
	if err != nil {
		t.Fatalf("NewPlaidSandboxTransactionSyncCoordinator(protected store) = %v", err)
	}
	if _, err := coordinator.SyncTransactions(ctx, "item-synthetic-01"); !errors.Is(err, finance.ErrPlaidItemTokenChanged) {
		t.Fatalf("SyncTransactions(after protected token revocation) = %v; want changed-token refusal", err)
	}
	var stateCount, transactionCount int
	if err := store.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_plaid_sync_state WHERE owner_id = ?`, ownerID).Scan(&stateCount); err != nil {
		t.Fatalf("read sync state after revoked collection: %v", err)
	}
	if err := store.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_plaid_transactions WHERE owner_id = ?`, ownerID).Scan(&transactionCount); err != nil {
		t.Fatalf("read transactions after revoked collection: %v", err)
	}
	if stateCount != 0 || transactionCount != 0 {
		t.Fatalf("protected rows after token revocation = state %d, transactions %d; want no partial or stale commit", stateCount, transactionCount)
	}
}

func plaidSyncCommitFixture(itemID string, state finance.PlaidTransactionSyncState) finance.PlaidTransactionSyncCommit {
	return finance.PlaidTransactionSyncCommit{
		ItemID: itemID, ExpectedRevision: state.Revision, ExpectedCursor: state.Cursor, TokenGeneration: state.TokenGeneration,
		NextCursor: "cursor-after", PageCount: 2,
		Changes: finance.PlaidTransactionSyncChanges{
			Added:    []finance.PlaidTransaction{{AccountID: "account-synthetic-01", TransactionID: "transaction-added-01", Amount: json.Number("12.34"), CurrencyCode: "USD", Date: "2026-11-18", Name: "Synthetic grocery"}},
			Modified: []finance.PlaidTransaction{{AccountID: "account-synthetic-01", TransactionID: "transaction-modified-01", Amount: json.Number("8.50"), CurrencyCode: "USD", Date: "2026-11-18", Name: "Synthetic fuel"}},
			Removed:  []finance.PlaidRemovedTransaction{{TransactionID: "transaction-removed-01"}},
		},
	}
}

type protectedPlaidRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip protectedPlaidRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

type protectedPlaidCredentials struct{}

func (protectedPlaidCredentials) LoadPlaidSandboxCredentials(context.Context) (execution.PlaidSandboxCredentials, error) {
	return execution.PlaidSandboxCredentials{ClientID: []byte("synthetic-client"), Secret: []byte("synthetic-secret")}, nil
}
