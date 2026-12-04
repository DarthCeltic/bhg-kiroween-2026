// Package finance contains provider-neutral financial activity state shared by
// execution adapters and protected persistence.
package finance

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
)

var plaidItemIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ValidPlaidItemID reports whether an opaque, case-sensitive provider Item ID
// fits the path-safe format BHG persists and returns without normalization.
func ValidPlaidItemID(itemID string) bool {
	return plaidItemIDPattern.MatchString(itemID)
}

var (
	ErrPlaidSyncConflict       = errors.New("Plaid transaction sync state changed during collection")
	ErrPlaidSyncNotCommitted   = errors.New("Plaid transaction sync batch was not committed")
	ErrPlaidSyncUnknown        = errors.New("Plaid transaction sync commit outcome is unknown")
	ErrPlaidItemTokenChanged   = errors.New("Plaid Item token changed during transaction sync")
	ErrPlaidItemTokenMissing   = errors.New("Plaid Item token is unavailable or revoked")
	ErrPlaidTokenWriteUnknown  = errors.New("Plaid Item token write outcome is unknown")
	ErrPlaidSyncInvalidChanges = errors.New("Plaid transaction sync changes are inconsistent")
)

type PlaidTransaction struct {
	AccountID            string      `json:"account_id"`
	TransactionID        string      `json:"transaction_id"`
	PendingTransactionID string      `json:"pending_transaction_id,omitempty"`
	Amount               json.Number `json:"amount"`
	CurrencyCode         string      `json:"iso_currency_code,omitempty"`
	Date                 string      `json:"date"`
	AuthorizedDate       string      `json:"authorized_date,omitempty"`
	Name                 string      `json:"name"`
	MerchantName         string      `json:"merchant_name,omitempty"`
	Pending              bool        `json:"pending"`
}

type PlaidRemovedTransaction struct {
	TransactionID string `json:"transaction_id"`
}

type PlaidTransactionSyncChanges struct {
	Added    []PlaidTransaction
	Modified []PlaidTransaction
	Removed  []PlaidRemovedTransaction
}

type PlaidTransactionSyncState struct {
	Revision        uint64
	Cursor          string
	TokenGeneration uint64
}

type PlaidTransactionSyncCommit struct {
	ItemID           string
	ExpectedRevision uint64
	ExpectedCursor   string
	TokenGeneration  uint64
	NextCursor       string
	PageCount        int
	Changes          PlaidTransactionSyncChanges
}

type PlaidTransactionSyncReceipt struct {
	ItemID          string
	Revision        uint64
	Cursor          string
	TokenGeneration uint64
	PageCount       int
	AddedCount      int
	ModifiedCount   int
	RemovedCount    int
}

// PlaidTransactionSyncStore commits transaction patches and the matching
// provider cursor atomically under an owner-bound Item and token generation.
type PlaidTransactionSyncStore interface {
	LoadPlaidSandboxTransactionSyncState(context.Context, string) (PlaidTransactionSyncState, error)
	CommitPlaidSandboxTransactionSyncBatch(context.Context, PlaidTransactionSyncCommit) (PlaidTransactionSyncReceipt, error)
	ListPlaidSandboxItems(context.Context) ([]PlaidItemSummary, error)
}

type PlaidItemToken struct {
	ItemID     string
	Generation uint64
	Value      []byte
}

type PlaidItemSummary struct {
	ItemID          string
	TokenGeneration uint64
	SyncRevision    uint64
	PageCount       int
	LastSyncedAt    string
}

type PlaidItemTokenStore interface {
	SavePlaidItemToken(context.Context, string, []byte) (uint64, error)
	LoadPlaidItemToken(context.Context, string) (PlaidItemToken, error)
	DeletePlaidItemToken(context.Context, string) error
}

// NormalizePlaidTransactionSyncChanges resolves pending-to-posted lineage into
// one current transaction set. A posted row that names a pending predecessor
// retires that predecessor even when the same provider batch omits its removed
// entry. Expected deposits and cleared balances are separate plan concepts and
// are intentionally not synthesized from transaction patches here.
func NormalizePlaidTransactionSyncChanges(changes PlaidTransactionSyncChanges) (PlaidTransactionSyncChanges, error) {
	added := append([]PlaidTransaction(nil), changes.Added...)
	modified := append([]PlaidTransaction(nil), changes.Modified...)
	removed := append([]PlaidRemovedTransaction(nil), changes.Removed...)
	updates := make(map[string]PlaidTransaction, len(added)+len(modified))
	replacements := make(map[string]string)
	for _, group := range [][]PlaidTransaction{added, modified} {
		for _, transaction := range group {
			if transaction.TransactionID == "" {
				return PlaidTransactionSyncChanges{}, ErrPlaidSyncInvalidChanges
			}
			if _, exists := updates[transaction.TransactionID]; exists {
				return PlaidTransactionSyncChanges{}, ErrPlaidSyncInvalidChanges
			}
			updates[transaction.TransactionID] = transaction
			if transaction.PendingTransactionID == "" {
				continue
			}
			if transaction.Pending || transaction.PendingTransactionID == transaction.TransactionID {
				return PlaidTransactionSyncChanges{}, ErrPlaidSyncInvalidChanges
			}
			if replacement, exists := replacements[transaction.PendingTransactionID]; exists && replacement != transaction.TransactionID {
				return PlaidTransactionSyncChanges{}, ErrPlaidSyncInvalidChanges
			}
			replacements[transaction.PendingTransactionID] = transaction.TransactionID
		}
	}

	removedIDs := make(map[string]struct{}, len(removed)+len(replacements))
	for _, transaction := range removed {
		if transaction.TransactionID == "" {
			return PlaidTransactionSyncChanges{}, ErrPlaidSyncInvalidChanges
		}
		if _, exists := removedIDs[transaction.TransactionID]; exists {
			return PlaidTransactionSyncChanges{}, ErrPlaidSyncInvalidChanges
		}
		removedIDs[transaction.TransactionID] = struct{}{}
	}
	for pendingID := range replacements {
		if transaction, exists := updates[pendingID]; exists && !transaction.Pending {
			return PlaidTransactionSyncChanges{}, ErrPlaidSyncInvalidChanges
		}
		removedIDs[pendingID] = struct{}{}
	}

	filterCurrent := func(transactions []PlaidTransaction) []PlaidTransaction {
		if transactions == nil {
			return nil
		}
		current := make([]PlaidTransaction, 0, len(transactions))
		for _, transaction := range transactions {
			if _, retired := removedIDs[transaction.TransactionID]; retired {
				continue
			}
			current = append(current, transaction)
		}
		return current
	}
	added = filterCurrent(added)
	modified = filterCurrent(modified)

	newlyRemoved := make([]string, 0, len(replacements))
	for pendingID := range replacements {
		alreadyRemoved := false
		for _, transaction := range changes.Removed {
			if transaction.TransactionID == pendingID {
				alreadyRemoved = true
				break
			}
		}
		if !alreadyRemoved {
			newlyRemoved = append(newlyRemoved, pendingID)
		}
	}
	sort.Strings(newlyRemoved)
	for _, pendingID := range newlyRemoved {
		removed = append(removed, PlaidRemovedTransaction{TransactionID: pendingID})
	}
	return PlaidTransactionSyncChanges{Added: added, Modified: modified, Removed: removed}, nil
}
