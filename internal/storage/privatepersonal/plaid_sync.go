package privatepersonal

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority/ownerauth"
	"github.com/DarthCeltic/brain-housing-group/internal/finance"
)

const plaidSyncMaximumRecords = 10_000

var (
	plaidStoredOpaqueID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	plaidStoredAmount   = regexp.MustCompile(`^-?(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)
	plaidStoredCurrency = regexp.MustCompile(`^[A-Z]{3}$`)
	plaidStoredToken    = regexp.MustCompile(`^access-sandbox-[A-Za-z0-9_-]{1,496}$`)
)

// PlaidSandboxSyncStoreAdapter binds every Item, token and sync operation to
// one authenticated service owner. Synthetic-only stores remain explicitly
// unqualified for real personal data.
type PlaidSandboxSyncStoreAdapter struct {
	store   plaidSyncStorePort
	ownerID string
}

type plaidSyncStorePort interface {
	loadPlaidItemToken(context.Context, string, string) (finance.PlaidItemToken, error)
	savePlaidItemToken(context.Context, string, string, []byte) (uint64, error)
	deletePlaidItemToken(context.Context, string, string) error
	loadPlaidSyncState(context.Context, string, string) (finance.PlaidTransactionSyncState, error)
	commitPlaidSyncBatch(context.Context, string, finance.PlaidTransactionSyncCommit) (finance.PlaidTransactionSyncReceipt, error)
	listPlaidItems(context.Context, string) ([]finance.PlaidItemSummary, error)
	listPlaidTransactions(context.Context, string, string) ([]finance.PlaidTransaction, error)
	forgetPlaidItem(context.Context, string, string) error
}

var _ finance.PlaidTransactionSyncStore = (*PlaidSandboxSyncStoreAdapter)(nil)

func NewSyntheticPlaidSandboxSyncStoreAdapter(ctx context.Context, store Store, session ownerauth.OwnerSession) (*PlaidSandboxSyncStoreAdapter, error) {
	if ctx == nil || store == nil || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, ErrUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil || status.Locked || status.RealDataImportAllowed || status.State != "synthetic-only-unqualified" {
		return nil, ErrEngineUnqualified
	}
	return newPlaidSandboxSyncStoreAdapter(store, session.OwnerID())
}

func NewQualifiedPlaidSandboxSyncStoreAdapter(ctx context.Context, store Store, session ownerauth.OwnerSession) (*PlaidSandboxSyncStoreAdapter, error) {
	if ctx == nil || store == nil || session.OwnerID() == "" || session.SessionID() == "" {
		return nil, ErrUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil || status.Locked || !status.RealDataImportAllowed {
		return nil, ErrEngineUnqualified
	}
	return newPlaidSandboxSyncStoreAdapter(store, session.OwnerID())
}

// NewQualifiedPlaidSandboxSyncStoreAdapterForServiceOwner binds the protected
// SQLCipher store to the owner identity resolved by trusted service startup.
// Request handlers still require a current owner session before reaching it.
func NewQualifiedPlaidSandboxSyncStoreAdapterForServiceOwner(ctx context.Context, store Store, ownerID string) (*PlaidSandboxSyncStoreAdapter, error) {
	if ctx == nil || store == nil || !validHouseholdPlanOwnerID(ownerID) {
		return nil, ErrUnavailable
	}
	status, err := store.Status(ctx)
	if err != nil || status.Locked || !status.RealDataImportAllowed {
		return nil, ErrEngineUnqualified
	}
	return newPlaidSandboxSyncStoreAdapter(store, ownerID)
}

func newPlaidSandboxSyncStoreAdapter(store Store, ownerID string) (*PlaidSandboxSyncStoreAdapter, error) {
	if nilProtectedPersonalStore(store) || !validHouseholdPlanOwnerID(ownerID) {
		return nil, ErrUnavailable
	}
	port, ok := store.(plaidSyncStorePort)
	if !ok || port == nil {
		return nil, ErrUnavailable
	}
	return &PlaidSandboxSyncStoreAdapter{store: port, ownerID: ownerID}, nil
}

func (adapter *PlaidSandboxSyncStoreAdapter) SavePlaidSandboxItemToken(ctx context.Context, itemID string, token []byte) (uint64, error) {
	if adapter == nil || adapter.store == nil || ctx == nil || !finance.ValidPlaidItemID(itemID) || !plaidStoredToken.Match(token) {
		return 0, finance.ErrPlaidItemTokenMissing
	}
	copyToken := append([]byte(nil), token...)
	defer wipe(copyToken)
	return adapter.store.savePlaidItemToken(ctx, adapter.ownerID, itemID, copyToken)
}

func (adapter *PlaidSandboxSyncStoreAdapter) LoadPlaidSandboxItemToken(ctx context.Context, itemID string) (finance.PlaidItemToken, error) {
	if adapter == nil || adapter.store == nil || ctx == nil || !finance.ValidPlaidItemID(itemID) {
		return finance.PlaidItemToken{}, finance.ErrPlaidItemTokenMissing
	}
	return adapter.store.loadPlaidItemToken(ctx, adapter.ownerID, itemID)
}

func (adapter *PlaidSandboxSyncStoreAdapter) DeletePlaidSandboxItemToken(ctx context.Context, itemID string) error {
	if adapter == nil || adapter.store == nil || ctx == nil || !finance.ValidPlaidItemID(itemID) {
		return finance.ErrPlaidItemTokenMissing
	}
	return adapter.store.deletePlaidItemToken(ctx, adapter.ownerID, itemID)
}

func (adapter *PlaidSandboxSyncStoreAdapter) LoadPlaidSandboxTransactionSyncState(ctx context.Context, itemID string) (finance.PlaidTransactionSyncState, error) {
	if adapter == nil || adapter.store == nil || ctx == nil || !finance.ValidPlaidItemID(itemID) {
		return finance.PlaidTransactionSyncState{}, finance.ErrPlaidSyncConflict
	}
	return adapter.store.loadPlaidSyncState(ctx, adapter.ownerID, itemID)
}

func (adapter *PlaidSandboxSyncStoreAdapter) CommitPlaidSandboxTransactionSyncBatch(ctx context.Context, commit finance.PlaidTransactionSyncCommit) (finance.PlaidTransactionSyncReceipt, error) {
	if adapter == nil || adapter.store == nil || ctx == nil || !finance.ValidPlaidItemID(commit.ItemID) {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	return adapter.store.commitPlaidSyncBatch(ctx, adapter.ownerID, commit)
}

func (adapter *PlaidSandboxSyncStoreAdapter) ListPlaidSandboxItems(ctx context.Context) ([]finance.PlaidItemSummary, error) {
	if adapter == nil || adapter.store == nil || ctx == nil {
		return nil, ErrUnavailable
	}
	return adapter.store.listPlaidItems(ctx, adapter.ownerID)
}

func (adapter *PlaidSandboxSyncStoreAdapter) Transactions(ctx context.Context, itemID string) ([]finance.PlaidTransaction, error) {
	if adapter == nil || adapter.store == nil || ctx == nil || !finance.ValidPlaidItemID(itemID) {
		return nil, ErrUnavailable
	}
	return adapter.store.listPlaidTransactions(ctx, adapter.ownerID, itemID)
}

// ForgetItem removes local transaction material, cursor and token, then keeps a
// revoked generation tombstone so a late in-flight sync cannot commit.
func (adapter *PlaidSandboxSyncStoreAdapter) ForgetItem(ctx context.Context, itemID string) error {
	if adapter == nil || adapter.store == nil || ctx == nil || !finance.ValidPlaidItemID(itemID) {
		return finance.ErrPlaidSyncNotCommitted
	}
	return adapter.store.forgetPlaidItem(ctx, adapter.ownerID, itemID)
}

func (s *store) savePlaidItemToken(ctx context.Context, ownerID, itemID string, token []byte) (uint64, error) {
	if err := s.ensureOpen(ctx); err != nil || !validHouseholdPlanOwnerID(ownerID) || !finance.ValidPlaidItemID(itemID) || !plaidStoredToken.Match(token) {
		return 0, finance.ErrPlaidItemTokenMissing
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, finance.ErrPlaidTokenWriteUnknown
	}
	var currentGeneration int64
	err = tx.QueryRowContext(ctx, `SELECT token_generation FROM bhg_private_personal_plaid_items WHERE owner_id = ? AND item_id = ?`, ownerID, itemID).Scan(&currentGeneration)
	if errors.Is(err, sql.ErrNoRows) {
		currentGeneration = 0
		err = nil
	}
	if err != nil || currentGeneration < 0 || currentGeneration >= int64(^uint64(0)>>1) {
		_ = tx.Rollback()
		return 0, finance.ErrPlaidTokenWriteUnknown
	}
	nextGeneration := currentGeneration + 1
	copyToken := append([]byte(nil), token...)
	defer wipe(copyToken)
	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_plaid_items(owner_id, item_id, environment, token_generation, access_token, revoked, updated_at)
		VALUES (?, ?, 'sandbox', ?, ?, 0, ?) ON CONFLICT(owner_id, item_id) DO UPDATE SET
		environment = excluded.environment, token_generation = excluded.token_generation, access_token = excluded.access_token, revoked = 0, updated_at = excluded.updated_at`,
		ownerID, itemID, nextGeneration, copyToken, updatedAt)
	if err != nil {
		_ = tx.Rollback()
		return 0, finance.ErrPlaidTokenWriteUnknown
	}
	if err := tx.Commit(); err != nil {
		return 0, finance.ErrPlaidTokenWriteUnknown
	}
	readback, err := s.loadPlaidItemToken(ctx, ownerID, itemID)
	if err != nil || readback.Generation != uint64(nextGeneration) || !bytes.Equal(readback.Value, token) {
		wipe(readback.Value)
		return 0, finance.ErrPlaidTokenWriteUnknown
	}
	wipe(readback.Value)
	return uint64(nextGeneration), nil
}

func (s *store) loadPlaidItemToken(ctx context.Context, ownerID, itemID string) (finance.PlaidItemToken, error) {
	if err := s.ensureOpen(ctx); err != nil || !validHouseholdPlanOwnerID(ownerID) || !finance.ValidPlaidItemID(itemID) {
		return finance.PlaidItemToken{}, finance.ErrPlaidItemTokenMissing
	}
	var generation int64
	var token []byte
	var revoked int
	err := s.conn.QueryRowContext(ctx, `SELECT token_generation, access_token, revoked FROM bhg_private_personal_plaid_items WHERE owner_id = ? AND item_id = ? AND environment = 'sandbox'`, ownerID, itemID).Scan(&generation, &token, &revoked)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (generation <= 0 || revoked != 0 || !plaidStoredToken.Match(token)) {
		wipe(token)
		return finance.PlaidItemToken{}, finance.ErrPlaidItemTokenMissing
	}
	if err != nil || generation <= 0 {
		wipe(token)
		return finance.PlaidItemToken{}, ErrCorruptStore
	}
	value := append([]byte(nil), token...)
	wipe(token)
	return finance.PlaidItemToken{ItemID: itemID, Generation: uint64(generation), Value: value}, nil
}

func (s *store) deletePlaidItemToken(ctx context.Context, ownerID, itemID string) error {
	if err := s.ensureOpen(ctx); err != nil || !validHouseholdPlanOwnerID(ownerID) || !finance.ValidPlaidItemID(itemID) {
		return finance.ErrPlaidItemTokenMissing
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return finance.ErrPlaidSyncNotCommitted
	}
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_plaid_items SET token_generation = token_generation + 1, access_token = NULL, revoked = 1, updated_at = ?
		WHERE owner_id = ? AND item_id = ? AND revoked = 0`, time.Now().UTC().Format(time.RFC3339Nano), ownerID, itemID)
	if err != nil {
		_ = tx.Rollback()
		return finance.ErrPlaidSyncNotCommitted
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		_ = tx.Rollback()
		return finance.ErrPlaidItemTokenMissing
	}
	if err := tx.Commit(); err != nil {
		return finance.ErrPlaidSyncUnknown
	}
	var generation int64
	var token []byte
	var revoked int
	err = s.conn.QueryRowContext(ctx, `SELECT token_generation, access_token, revoked FROM bhg_private_personal_plaid_items WHERE owner_id = ? AND item_id = ?`, ownerID, itemID).Scan(&generation, &token, &revoked)
	wipe(token)
	if err != nil || generation <= 1 || revoked != 1 {
		return finance.ErrPlaidSyncUnknown
	}
	return nil
}

func (s *store) loadPlaidSyncState(ctx context.Context, ownerID, itemID string) (finance.PlaidTransactionSyncState, error) {
	if err := s.ensureOpen(ctx); err != nil || !validHouseholdPlanOwnerID(ownerID) || !finance.ValidPlaidItemID(itemID) {
		return finance.PlaidTransactionSyncState{}, finance.ErrPlaidSyncConflict
	}
	tx, err := s.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return finance.PlaidTransactionSyncState{}, ErrUnavailable
	}
	defer tx.Rollback()
	var generation int64
	var revoked int
	if err := tx.QueryRowContext(ctx, `SELECT token_generation, revoked FROM bhg_private_personal_plaid_items WHERE owner_id = ? AND item_id = ?`, ownerID, itemID).Scan(&generation, &revoked); err != nil || generation <= 0 || revoked != 0 {
		return finance.PlaidTransactionSyncState{}, finance.ErrPlaidItemTokenMissing
	}
	storeID, _, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return finance.PlaidTransactionSyncState{}, err
	}
	var state finance.PlaidTransactionSyncState
	var storedStoreID string
	var revision int64
	err = tx.QueryRowContext(ctx, `SELECT store_id, revision, cursor, token_generation FROM bhg_private_personal_plaid_sync_state WHERE owner_id = ? AND item_id = ?`, ownerID, itemID).Scan(&storedStoreID, &revision, &state.Cursor, &state.TokenGeneration)
	if errors.Is(err, sql.ErrNoRows) {
		return finance.PlaidTransactionSyncState{TokenGeneration: uint64(generation)}, nil
	}
	if err != nil || storedStoreID != storeID || revision < 0 || state.TokenGeneration <= 0 || len(state.Cursor) > 4096 {
		return finance.PlaidTransactionSyncState{}, ErrCorruptStore
	}
	state.Revision = uint64(revision)
	if state.TokenGeneration != uint64(generation) {
		return finance.PlaidTransactionSyncState{}, finance.ErrPlaidItemTokenChanged
	}
	return state, nil
}

func (s *store) commitPlaidSyncBatch(ctx context.Context, ownerID string, commit finance.PlaidTransactionSyncCommit) (finance.PlaidTransactionSyncReceipt, error) {
	if err := s.ensureOpen(ctx); err != nil || !validHouseholdPlanOwnerID(ownerID) || !finance.ValidPlaidItemID(commit.ItemID) {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	normalized, err := finance.NormalizePlaidTransactionSyncChanges(commit.Changes)
	if err != nil {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	commit.Changes = normalized
	if !validPlaidSyncCommit(commit) {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	serialized, err := serializePlaidSyncChanges(commit.Changes)
	if err != nil {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	defer func() {
		for index := range serialized.payloads {
			wipe(serialized.payloads[index])
		}
	}()
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	var generation int64
	var revoked int
	if err := tx.QueryRowContext(ctx, `SELECT token_generation, revoked FROM bhg_private_personal_plaid_items WHERE owner_id = ? AND item_id = ?`, ownerID, commit.ItemID).Scan(&generation, &revoked); err != nil {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidItemTokenChanged
	}
	if revoked != 0 || generation <= 0 || uint64(generation) != commit.TokenGeneration {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidItemTokenChanged
	}
	storeID, _, err := s.currentStoreID(ctx, tx)
	if err != nil {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	var revision int64
	var cursor string
	var storedStoreID string
	err = tx.QueryRowContext(ctx, `SELECT store_id, revision, cursor FROM bhg_private_personal_plaid_sync_state WHERE owner_id = ? AND item_id = ?`, ownerID, commit.ItemID).Scan(&storedStoreID, &revision, &cursor)
	if errors.Is(err, sql.ErrNoRows) {
		revision, cursor = 0, ""
		err = nil
	}
	if err != nil || storedStoreID != "" && storedStoreID != storeID || revision < 0 {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncUnknown
	}
	if uint64(revision) != commit.ExpectedRevision || cursor != commit.ExpectedCursor {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_plaid_sync_state(owner_id, item_id, store_id, revision, cursor, token_generation, page_count, updated_at)
		VALUES (?, ?, ?, 0, '', ?, 0, ?) ON CONFLICT(owner_id, item_id) DO NOTHING`, ownerID, commit.ItemID, storeID, commit.TokenGeneration, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	result, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_plaid_sync_state SET revision = ?, cursor = ?, token_generation = ?, page_count = ?, updated_at = ?
		WHERE owner_id = ? AND item_id = ? AND store_id = ? AND revision = ? AND cursor = ? AND token_generation = ?`,
		commit.ExpectedRevision+1, commit.NextCursor, commit.TokenGeneration, commit.PageCount, time.Now().UTC().Format(time.RFC3339Nano),
		ownerID, commit.ItemID, storeID, commit.ExpectedRevision, commit.ExpectedCursor, commit.TokenGeneration)
	if err != nil {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncConflict
	}
	for index, transaction := range serialized.transactions {
		_, err = tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_plaid_transactions(owner_id, item_id, transaction_id, state, payload, updated_revision)
			VALUES (?, ?, ?, 'active', ?, ?) ON CONFLICT(owner_id, item_id, transaction_id) DO UPDATE SET state = 'active', payload = excluded.payload, updated_revision = excluded.updated_revision`,
			ownerID, commit.ItemID, transaction.TransactionID, serialized.payloads[index], commit.ExpectedRevision+1)
		if err != nil {
			return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
		}
	}
	for _, removed := range commit.Changes.Removed {
		_, err = tx.ExecContext(ctx, `INSERT INTO bhg_private_personal_plaid_transactions(owner_id, item_id, transaction_id, state, payload, updated_revision)
			VALUES (?, ?, ?, 'removed', NULL, ?) ON CONFLICT(owner_id, item_id, transaction_id) DO UPDATE SET state = 'removed', payload = NULL, updated_revision = excluded.updated_revision`,
			ownerID, commit.ItemID, removed.TransactionID, commit.ExpectedRevision+1)
		if err != nil {
			return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncNotCommitted
		}
	}
	if err := tx.Commit(); err != nil {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncUnknown
	}
	committed = true
	return s.verifyPlaidSyncCommit(ctx, ownerID, storeID, commit, serialized)
}

type serializedPlaidChanges struct {
	transactions []finance.PlaidTransaction
	payloads     [][]byte
	removed      map[string]struct{}
}

func serializePlaidSyncChanges(changes finance.PlaidTransactionSyncChanges) (serializedPlaidChanges, error) {
	result := serializedPlaidChanges{transactions: make([]finance.PlaidTransaction, 0, len(changes.Added)+len(changes.Modified)), payloads: make([][]byte, 0, len(changes.Added)+len(changes.Modified)), removed: make(map[string]struct{}, len(changes.Removed))}
	for _, group := range [][]finance.PlaidTransaction{changes.Added, changes.Modified} {
		for _, transaction := range group {
			if !validStoredPlaidTransaction(transaction) {
				return serializedPlaidChanges{}, ErrCredentialInvalid
			}
			if _, already := result.removed[transaction.TransactionID]; already {
				return serializedPlaidChanges{}, ErrCredentialInvalid
			}
			payload, err := json.Marshal(transaction)
			if err != nil || len(payload) > 8192 {
				wipe(payload)
				return serializedPlaidChanges{}, ErrCredentialInvalid
			}
			result.transactions = append(result.transactions, transaction)
			result.payloads = append(result.payloads, payload)
		}
	}
	for _, removed := range changes.Removed {
		if !plaidStoredOpaqueID.MatchString(removed.TransactionID) {
			return serializedPlaidChanges{}, ErrCredentialInvalid
		}
		if _, exists := result.removed[removed.TransactionID]; exists {
			return serializedPlaidChanges{}, ErrCredentialInvalid
		}
		result.removed[removed.TransactionID] = struct{}{}
	}
	return result, nil
}

func validPlaidSyncCommit(commit finance.PlaidTransactionSyncCommit) bool {
	count := len(commit.Changes.Added) + len(commit.Changes.Modified) + len(commit.Changes.Removed)
	return finance.ValidPlaidItemID(commit.ItemID) && commit.ExpectedRevision < uint64(^uint64(0)>>1) &&
		len(commit.ExpectedCursor) <= 4096 && len(commit.NextCursor) > 0 && len(commit.NextCursor) <= 4096 &&
		commit.NextCursor != commit.ExpectedCursor && commit.TokenGeneration > 0 && commit.PageCount >= 1 && commit.PageCount <= 20 && count <= plaidSyncMaximumRecords
}

func validStoredPlaidTransaction(transaction finance.PlaidTransaction) bool {
	return plaidStoredOpaqueID.MatchString(transaction.AccountID) && plaidStoredOpaqueID.MatchString(transaction.TransactionID) &&
		plaidStoredAmount.MatchString(string(transaction.Amount)) && plaidStoredCurrency.MatchString(transaction.CurrencyCode) &&
		isStoredPlaidDate(transaction.Date) && (transaction.AuthorizedDate == "" || isStoredPlaidDate(transaction.AuthorizedDate)) &&
		len(transaction.Name) <= 500 && len(transaction.MerchantName) <= 500 &&
		(transaction.PendingTransactionID == "" || plaidStoredOpaqueID.MatchString(transaction.PendingTransactionID))
}

func isStoredPlaidDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func (s *store) verifyPlaidSyncCommit(ctx context.Context, ownerID, storeID string, commit finance.PlaidTransactionSyncCommit, serialized serializedPlaidChanges) (finance.PlaidTransactionSyncReceipt, error) {
	var state finance.PlaidTransactionSyncReceipt
	var storedStoreID string
	var revision int64
	err := s.conn.QueryRowContext(ctx, `SELECT store_id, revision, cursor, token_generation, page_count FROM bhg_private_personal_plaid_sync_state WHERE owner_id = ? AND item_id = ?`, ownerID, commit.ItemID).
		Scan(&storedStoreID, &revision, &state.Cursor, &state.TokenGeneration, &state.PageCount)
	if err != nil || storedStoreID != storeID || revision != int64(commit.ExpectedRevision+1) || state.Cursor != commit.NextCursor || state.TokenGeneration != commit.TokenGeneration || state.PageCount != commit.PageCount {
		return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncUnknown
	}
	state.ItemID = commit.ItemID
	state.Revision = uint64(revision)
	for index, transaction := range serialized.transactions {
		var storedState string
		var payload []byte
		var updatedRevision int64
		err := s.conn.QueryRowContext(ctx, `SELECT state, payload, updated_revision FROM bhg_private_personal_plaid_transactions WHERE owner_id = ? AND item_id = ? AND transaction_id = ?`, ownerID, commit.ItemID, transaction.TransactionID).Scan(&storedState, &payload, &updatedRevision)
		if err != nil || storedState != "active" || updatedRevision != revision || !bytes.Equal(payload, serialized.payloads[index]) {
			wipe(payload)
			return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncUnknown
		}
		wipe(payload)
	}
	for _, removed := range commit.Changes.Removed {
		var storedState string
		var payload []byte
		var updatedRevision int64
		err := s.conn.QueryRowContext(ctx, `SELECT state, payload, updated_revision FROM bhg_private_personal_plaid_transactions WHERE owner_id = ? AND item_id = ? AND transaction_id = ?`, ownerID, commit.ItemID, removed.TransactionID).Scan(&storedState, &payload, &updatedRevision)
		wipe(payload)
		if err != nil || storedState != "removed" || updatedRevision != revision {
			return finance.PlaidTransactionSyncReceipt{}, finance.ErrPlaidSyncUnknown
		}
	}
	state.AddedCount = len(commit.Changes.Added)
	state.ModifiedCount = len(commit.Changes.Modified)
	state.RemovedCount = len(commit.Changes.Removed)
	return state, nil
}

func (s *store) listPlaidTransactions(ctx context.Context, ownerID, itemID string) ([]finance.PlaidTransaction, error) {
	state, err := s.loadPlaidSyncState(ctx, ownerID, itemID)
	if err != nil {
		return nil, err
	}
	rows, err := s.conn.QueryContext(ctx, `SELECT payload FROM bhg_private_personal_plaid_transactions WHERE owner_id = ? AND item_id = ? AND state = 'active' ORDER BY transaction_id LIMIT ?`, ownerID, itemID, plaidSyncMaximumRecords+1)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer rows.Close()
	transactions := make([]finance.PlaidTransaction, 0)
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			wipe(payload)
			return nil, ErrCorruptStore
		}
		var transaction finance.PlaidTransaction
		decodeErr := json.Unmarshal(payload, &transaction)
		wipe(payload)
		if decodeErr != nil || !validStoredPlaidTransaction(transaction) {
			return nil, ErrCorruptStore
		}
		transactions = append(transactions, transaction)
		if len(transactions) > plaidSyncMaximumRecords {
			return nil, ErrCorruptStore
		}
	}
	if err := rows.Err(); err != nil {
		return nil, ErrUnavailable
	}
	_ = state
	return transactions, nil
}

func (s *store) listPlaidItems(ctx context.Context, ownerID string) ([]finance.PlaidItemSummary, error) {
	if err := s.ensureOpen(ctx); err != nil || !validHouseholdPlanOwnerID(ownerID) {
		return nil, ErrUnavailable
	}
	rows, err := s.conn.QueryContext(ctx, `SELECT items.item_id, items.token_generation,
		COALESCE(sync_state.revision, 0), COALESCE(sync_state.page_count, 0), COALESCE(sync_state.updated_at, '')
		FROM bhg_private_personal_plaid_items AS items
		LEFT JOIN bhg_private_personal_plaid_sync_state AS sync_state ON sync_state.owner_id = items.owner_id AND sync_state.item_id = items.item_id
		WHERE items.owner_id = ? AND items.environment = 'sandbox' AND items.revoked = 0 ORDER BY items.updated_at DESC, items.item_id LIMIT 100`, ownerID)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer rows.Close()
	items := make([]finance.PlaidItemSummary, 0)
	for rows.Next() {
		var item finance.PlaidItemSummary
		var generation, revision int64
		if err := rows.Scan(&item.ItemID, &generation, &revision, &item.PageCount, &item.LastSyncedAt); err != nil ||
			!finance.ValidPlaidItemID(item.ItemID) || generation <= 0 || revision < 0 || item.PageCount < 0 || item.PageCount > 20 {
			return nil, ErrCorruptStore
		}
		item.TokenGeneration = uint64(generation)
		item.SyncRevision = uint64(revision)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, ErrUnavailable
	}
	return items, nil
}

func (s *store) forgetPlaidItem(ctx context.Context, ownerID, itemID string) error {
	if err := s.ensureOpen(ctx); err != nil || !validHouseholdPlanOwnerID(ownerID) || !finance.ValidPlaidItemID(itemID) {
		return finance.ErrPlaidSyncNotCommitted
	}
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return finance.ErrPlaidSyncNotCommitted
	}
	var generation int64
	err = tx.QueryRowContext(ctx, `SELECT token_generation FROM bhg_private_personal_plaid_items WHERE owner_id = ? AND item_id = ?`, ownerID, itemID).Scan(&generation)
	if err != nil || generation <= 0 || generation >= int64(^uint64(0)>>1) {
		_ = tx.Rollback()
		return finance.ErrPlaidItemTokenMissing
	}
	newGeneration := generation + 1
	if _, err := tx.ExecContext(ctx, `UPDATE bhg_private_personal_plaid_items SET token_generation = ?, access_token = NULL, revoked = 1, updated_at = ? WHERE owner_id = ? AND item_id = ?`, newGeneration, time.Now().UTC().Format(time.RFC3339Nano), ownerID, itemID); err != nil {
		_ = tx.Rollback()
		return finance.ErrPlaidSyncNotCommitted
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM bhg_private_personal_plaid_transactions WHERE owner_id = ? AND item_id = ?`, ownerID, itemID); err != nil {
		_ = tx.Rollback()
		return finance.ErrPlaidSyncNotCommitted
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM bhg_private_personal_plaid_sync_state WHERE owner_id = ? AND item_id = ?`, ownerID, itemID); err != nil {
		_ = tx.Rollback()
		return finance.ErrPlaidSyncNotCommitted
	}
	if err := tx.Commit(); err != nil {
		return finance.ErrPlaidSyncUnknown
	}
	var remainingTransactions int
	var remainingStates int
	var token []byte
	var revoked int
	var readbackGeneration int64
	if s.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_plaid_transactions WHERE owner_id = ? AND item_id = ?`, ownerID, itemID).Scan(&remainingTransactions) != nil ||
		s.conn.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_plaid_sync_state WHERE owner_id = ? AND item_id = ?`, ownerID, itemID).Scan(&remainingStates) != nil ||
		s.conn.QueryRowContext(ctx, `SELECT access_token, revoked, token_generation FROM bhg_private_personal_plaid_items WHERE owner_id = ? AND item_id = ?`, ownerID, itemID).Scan(&token, &revoked, &readbackGeneration) != nil {
		wipe(token)
		return finance.ErrPlaidSyncUnknown
	}
	wipe(token)
	if remainingTransactions != 0 || remainingStates != 0 || revoked != 1 || readbackGeneration != newGeneration {
		return finance.ErrPlaidSyncUnknown
	}
	return nil
}

func (adapter *PlaidSandboxSyncStoreAdapter) String() string {
	return fmt.Sprintf("PlaidSandboxSyncStoreAdapter{owner:[redacted], store:%t}", adapter != nil && adapter.store != nil)
}

func nilProtectedPersonalStore(store Store) bool {
	if store == nil {
		return true
	}
	value := reflect.ValueOf(store)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
