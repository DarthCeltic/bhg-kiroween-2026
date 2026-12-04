package execution

import (
	"context"
	"errors"

	"github.com/DarthCeltic/brain-housing-group/internal/finance"
)

const (
	plaidSandboxSyncMaximumPages     = 20
	plaidSandboxSyncMaximumRecords   = plaidSandboxSyncMaximumPages * plaidSandboxSyncPageSize
	plaidSandboxSyncMutationRestarts = 2
)

var (
	ErrPlaidSandboxSyncConflict     = finance.ErrPlaidSyncConflict
	ErrPlaidSandboxSyncNotCommitted = finance.ErrPlaidSyncNotCommitted
	ErrPlaidSandboxSyncUnknown      = finance.ErrPlaidSyncUnknown
)

type PlaidSandboxTransactionSyncState = finance.PlaidTransactionSyncState
type PlaidSandboxTransactionSyncChanges = finance.PlaidTransactionSyncChanges
type PlaidSandboxTransactionSyncCommit = finance.PlaidTransactionSyncCommit

// PlaidSandboxTransactionSyncReceipt is the exact store readback after a
// compare-and-swap transaction applies all changes and advances the cursor.
type PlaidSandboxTransactionSyncReceipt = finance.PlaidTransactionSyncReceipt

// PlaidSandboxTransactionSyncStore must apply the entire batch and cursor in
// one transaction, idempotently keyed by Item and transaction identity.
// Commit returns only after exact state readback; a revision or cursor mismatch
// must return ErrPlaidSandboxSyncConflict without a write.
type PlaidSandboxTransactionSyncStore interface {
	finance.PlaidTransactionSyncStore
}

type PlaidSandboxTransactionSyncCoordinator struct {
	client *PlaidSandboxClient
	store  PlaidSandboxTransactionSyncStore
}

type PlaidSandboxTransactionSyncResult struct {
	Revision         uint64
	PageCount        int
	AddedCount       int
	ModifiedCount    int
	RemovedCount     int
	MutationRestarts int
	CursorAdvanced   bool
}

type plaidSandboxCollectedChanges struct {
	changes    PlaidSandboxTransactionSyncChanges
	nextCursor string
	pageCount  int
}

func NewPlaidSandboxTransactionSyncCoordinator(client *PlaidSandboxClient, store PlaidSandboxTransactionSyncStore) (*PlaidSandboxTransactionSyncCoordinator, error) {
	if client == nil || store == nil {
		return nil, ErrPlaidSandboxUnavailable
	}
	return &PlaidSandboxTransactionSyncCoordinator{client: client, store: store}, nil
}

// SyncTransactions collects every page from the saved cursor, restarts a
// changed pagination batch from that original cursor, then submits one atomic
// store compare-and-swap. It returns counts only; provider transaction content
// and the new cursor stay inside the execution/store boundary.
func (coordinator *PlaidSandboxTransactionSyncCoordinator) SyncTransactions(ctx context.Context, itemID string) (PlaidSandboxTransactionSyncResult, error) {
	if coordinator == nil || coordinator.client == nil || coordinator.store == nil || ctx == nil ||
		!finance.ValidPlaidItemID(itemID) {
		return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxInput
	}

	state, err := coordinator.store.LoadPlaidSandboxTransactionSyncState(ctx, itemID)
	if err != nil || len(state.Cursor) > 4096 {
		return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxUnavailable
	}
	if err := ctx.Err(); err != nil {
		return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxUnavailable
	}
	if state.Revision == ^uint64(0) {
		return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxSyncConflict
	}
	lease, err := coordinator.client.captureItemToken(ctx, itemID)
	if err != nil {
		return PlaidSandboxTransactionSyncResult{}, err
	}
	defer clear(lease.value)
	if state.TokenGeneration != lease.generation {
		return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxTokenChanged
	}

	for mutationRestarts := 0; ; mutationRestarts++ {
		collected, err := coordinator.collectFromCursor(ctx, itemID, state.Cursor, lease)
		if errors.Is(err, ErrPlaidSandboxMutation) {
			if mutationRestarts < plaidSandboxSyncMutationRestarts {
				continue
			}
			return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxMutation
		}
		if err != nil {
			return PlaidSandboxTransactionSyncResult{}, err
		}
		collected.changes, err = finance.NormalizePlaidTransactionSyncChanges(collected.changes)
		if err != nil {
			return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxResponse
		}

		addedCount := len(collected.changes.Added)
		modifiedCount := len(collected.changes.Modified)
		removedCount := len(collected.changes.Removed)
		if collected.nextCursor == state.Cursor && addedCount+modifiedCount+removedCount == 0 {
			return PlaidSandboxTransactionSyncResult{Revision: state.Revision, PageCount: collected.pageCount, MutationRestarts: mutationRestarts}, nil
		}
		if collected.nextCursor == state.Cursor {
			return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxResponse
		}
		if err := ctx.Err(); err != nil {
			return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxUnavailable
		}
		if err := coordinator.client.validateItemTokenLease(ctx, lease); err != nil {
			return PlaidSandboxTransactionSyncResult{}, err
		}

		commit := PlaidSandboxTransactionSyncCommit{
			ItemID: itemID, ExpectedRevision: state.Revision, ExpectedCursor: state.Cursor,
			TokenGeneration: lease.generation, NextCursor: collected.nextCursor, PageCount: collected.pageCount,
			Changes: clonePlaidSandboxTransactionSyncChanges(collected.changes),
		}
		receipt, err := coordinator.store.CommitPlaidSandboxTransactionSyncBatch(ctx, commit)
		if err != nil {
			if errors.Is(err, ErrPlaidSandboxSyncConflict) || errors.Is(err, ErrPlaidSandboxSyncNotCommitted) || errors.Is(err, ErrPlaidSandboxSyncUnknown) {
				return PlaidSandboxTransactionSyncResult{}, err
			}
			// A storage error may follow a successful commit. Preserve uncertainty
			// unless the store can prove that its compare-and-swap wrote nothing.
			return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxSyncUnknown
		}
		if !plaidSandboxSyncReceiptMatches(receipt, commit, state.Revision+1, addedCount, modifiedCount, removedCount) {
			return PlaidSandboxTransactionSyncResult{}, ErrPlaidSandboxSyncUnknown
		}
		return PlaidSandboxTransactionSyncResult{
			Revision: receipt.Revision, PageCount: collected.pageCount,
			AddedCount: addedCount, ModifiedCount: modifiedCount, RemovedCount: removedCount,
			MutationRestarts: mutationRestarts, CursorAdvanced: true,
		}, nil
	}
}

func (coordinator *PlaidSandboxTransactionSyncCoordinator) collectFromCursor(ctx context.Context, itemID, originalCursor string, lease plaidSandboxItemTokenLease) (plaidSandboxCollectedChanges, error) {
	collected := plaidSandboxCollectedChanges{changes: PlaidSandboxTransactionSyncChanges{}}
	cursor := originalCursor
	seenCursors := map[string]struct{}{originalCursor: {}}
	for pageNumber := 0; pageNumber < plaidSandboxSyncMaximumPages; pageNumber++ {
		if err := ctx.Err(); err != nil {
			return plaidSandboxCollectedChanges{}, ErrPlaidSandboxUnavailable
		}
		page, err := coordinator.client.syncTransactionsPageWithLease(ctx, lease, cursor)
		if err != nil {
			return plaidSandboxCollectedChanges{}, err
		}
		if page.HasMore {
			if page.NextCursor == "" {
				return plaidSandboxCollectedChanges{}, ErrPlaidSandboxResponse
			}
			if _, seen := seenCursors[page.NextCursor]; seen {
				return plaidSandboxCollectedChanges{}, ErrPlaidSandboxResponse
			}
			seenCursors[page.NextCursor] = struct{}{}
		}
		currentRecordCount := len(collected.changes.Added) + len(collected.changes.Modified) + len(collected.changes.Removed)
		pageRecordCount := len(page.Added) + len(page.Modified) + len(page.Removed)
		if currentRecordCount+pageRecordCount > plaidSandboxSyncMaximumRecords {
			return plaidSandboxCollectedChanges{}, ErrPlaidSandboxResponse
		}
		collected.changes.Added = append(collected.changes.Added, page.Added...)
		collected.changes.Modified = append(collected.changes.Modified, page.Modified...)
		collected.changes.Removed = append(collected.changes.Removed, page.Removed...)
		collected.pageCount++
		cursor = page.NextCursor
		if !page.HasMore {
			collected.nextCursor = page.NextCursor
			return collected, nil
		}
	}
	return plaidSandboxCollectedChanges{}, ErrPlaidSandboxResponse
}

func clonePlaidSandboxTransactionSyncChanges(changes PlaidSandboxTransactionSyncChanges) PlaidSandboxTransactionSyncChanges {
	return PlaidSandboxTransactionSyncChanges{
		Added:    append([]PlaidSandboxTransaction(nil), changes.Added...),
		Modified: append([]PlaidSandboxTransaction(nil), changes.Modified...),
		Removed:  append([]PlaidSandboxRemovedTransaction(nil), changes.Removed...),
	}
}

func plaidSandboxSyncReceiptMatches(receipt PlaidSandboxTransactionSyncReceipt, commit PlaidSandboxTransactionSyncCommit, nextRevision uint64, addedCount, modifiedCount, removedCount int) bool {
	return receipt.ItemID == commit.ItemID && receipt.Revision == nextRevision && receipt.Cursor == commit.NextCursor &&
		receipt.TokenGeneration == commit.TokenGeneration &&
		receipt.PageCount == commit.PageCount && receipt.AddedCount == addedCount &&
		receipt.ModifiedCount == modifiedCount && receipt.RemovedCount == removedCount
}
