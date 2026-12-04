//go:build windows && cgo && bhg_sqlcipher

package privatepersonal

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/execution"
	"github.com/DarthCeltic/brain-housing-group/internal/finance"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestPlaidSandboxProtectedBatchTokenAndCursorSurvivePinnedSQLCipherReopen(t *testing.T) {
	ctx := context.Background()
	const itemID = "AbC123Qw9"
	databasePath := filepath.Join(t.TempDir(), "plaid-sync.sqlcipher")
	key := bytes.Repeat([]byte{0x51}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openPassportSQLCipherStore(t, ctx, databasePath, key, false)
	ownerID := householdPlanTestOwnerID("plaid-sync-sqlcipher-owner")
	adapter, err := newPlaidSandboxSyncStoreAdapter(store, ownerID)
	if err != nil {
		t.Fatalf("new SQLCipher Plaid adapter: %v", err)
	}
	if generation, err := adapter.SavePlaidSandboxItemToken(ctx, itemID, []byte("access-sandbox-synthetic")); err != nil || generation != 1 {
		t.Fatalf("save SQLCipher Item token = generation %d, error %v; want generation 1", generation, err)
	}
	initial, err := adapter.LoadPlaidSandboxTransactionSyncState(ctx, itemID)
	if err != nil || initial.TokenGeneration != 1 {
		t.Fatalf("initial SQLCipher sync state = %+v, %v; want token generation 1", initial, err)
	}
	commit := plaidSyncCommitFixture(itemID, initial)
	receipt, err := adapter.CommitPlaidSandboxTransactionSyncBatch(ctx, commit)
	if err != nil || receipt.ItemID != itemID || receipt.Revision != 1 || receipt.Cursor != "cursor-after" || receipt.TokenGeneration != 1 {
		t.Fatalf("SQLCipher batch commit = %+v, %v; want committed cursor and exact revision", receipt, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close SQLCipher store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x51}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	reopenedAdapter, err := newPlaidSandboxSyncStoreAdapter(reopenedStore, ownerID)
	if err != nil {
		t.Fatalf("new reopened SQLCipher Plaid adapter: %v", err)
	}
	token, err := reopenedAdapter.LoadPlaidSandboxItemToken(ctx, itemID)
	tokenMatches := bytes.Equal(token.Value, []byte("access-sandbox-synthetic"))
	if err != nil || token.Generation != 1 || !tokenMatches {
		wipe(token.Value)
		t.Fatalf("Item token after SQLCipher reopen = generation %d, value match %t, error %v", token.Generation, tokenMatches, err)
	}
	wipe(token.Value)
	state, err := reopenedAdapter.LoadPlaidSandboxTransactionSyncState(ctx, itemID)
	if err != nil || state.Revision != receipt.Revision || state.Cursor != receipt.Cursor || state.TokenGeneration != receipt.TokenGeneration {
		t.Fatalf("sync state after SQLCipher reopen = %+v, %v; want exact cursor receipt", state, err)
	}
	transactions, err := reopenedAdapter.Transactions(ctx, itemID)
	want := []finance.PlaidTransaction{commit.Changes.Added[0], commit.Changes.Modified[0]}
	if err != nil || !reflect.DeepEqual(transactions, want) {
		t.Fatalf("transactions after SQLCipher reopen = %+v, %v; want exact active synthetic rows %+v", transactions, err, want)
	}
	if _, err := reopenedAdapter.CommitPlaidSandboxTransactionSyncBatch(ctx, commit); !errors.Is(err, finance.ErrPlaidSyncConflict) {
		t.Fatalf("stale commit after SQLCipher reopen = %v; want compare-and-swap conflict", err)
	}
	if err := reopenedStore.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher store: %v", err)
	}
	if err := reopenedConnector.Close(); err != nil {
		t.Fatalf("close reopened SQLCipher connector: %v", err)
	}
}

func TestPlaidSandboxCredentialSlotSurvivesPinnedSQLCipherReopen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "plaid-credentials.sqlcipher")
	key := bytes.Repeat([]byte{0x52}, sqlcipher.RequiredKeyBytes)
	defer clear(key)
	store, connector := openPassportSQLCipherStore(t, ctx, databasePath, key, false)
	ownerID := householdPlanTestOwnerID("plaid-credential-sqlcipher-owner")
	slot, err := execution.NewPlaidSandboxCredentialSlot(store, ownerID)
	if err != nil {
		t.Fatalf("new Plaid Sandbox credential slot: %v", err)
	}
	clientID := []byte("synthetic-plaid-client-id")
	secret := []byte("synthetic-plaid-sandbox-secret")
	defer clear(clientID)
	defer clear(secret)
	action, err := slot.PrepareSaveAction(ctx, clientID, secret)
	if err != nil {
		t.Fatalf("prepare exact synthetic credential save: %v", err)
	}
	challenges := authority.NewOwnerChallengeStore()
	challenge, err := challenges.Issue(action, time.Minute)
	if err != nil {
		t.Fatalf("issue exact synthetic owner challenge: %v", err)
	}
	proof, err := challenges.VerifyAndConsume(ctx, challenge.ID, action, []byte("synthetic-owner-assertion"), plaidCredentialSQLCipherAssertionVerifier{})
	if err != nil {
		t.Fatalf("verify synthetic owner challenge: %v", err)
	}
	if err := slot.Save(ctx, clientID, secret, action, proof); err != nil {
		t.Fatalf("save exact owner-approved synthetic Sandbox credentials: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close credential store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x52}, sqlcipher.RequiredKeyBytes)
	reopenedStore, reopenedConnector := openPassportSQLCipherStore(t, ctx, databasePath, reopenKey, true)
	clear(reopenKey)
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened credential store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened SQLCipher connector: %v", err)
		}
	}()
	reopenedSlot, err := execution.NewPlaidSandboxCredentialSlot(reopenedStore, ownerID)
	if err != nil {
		t.Fatalf("new reopened credential slot: %v", err)
	}
	status, err := reopenedSlot.Status(ctx)
	if err != nil || !status.Configured {
		t.Fatalf("credential slot status after SQLCipher reopen = %+v, %v; want configured", status, err)
	}
	provider, err := execution.NewPlaidSandboxVaultCredentialProvider(reopenedStore, ownerID)
	if err != nil {
		t.Fatalf("new reopened Sandbox credential provider: %v", err)
	}
	loaded, err := provider.LoadPlaidSandboxCredentials(ctx)
	credentialsMatch := bytes.Equal(loaded.ClientID, clientID) && bytes.Equal(loaded.Secret, secret)
	clear(loaded.ClientID)
	clear(loaded.Secret)
	if err != nil || !credentialsMatch {
		t.Fatalf("protected Sandbox credentials after SQLCipher reopen matched synthetic values = %t, error %v", credentialsMatch, err)
	}
}

type plaidCredentialSQLCipherAssertionVerifier struct{}

func (plaidCredentialSQLCipherAssertionVerifier) VerifyOwnerAssertion(_ context.Context, challenge string, assertion []byte) ([]byte, error) {
	if challenge == "" || !bytes.Equal(assertion, []byte("synthetic-owner-assertion")) {
		return nil, authority.ErrOwnerChallengeRejected
	}
	return []byte("synthetic-plaid-owner-credential"), nil
}
