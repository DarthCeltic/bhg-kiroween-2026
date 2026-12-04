package execution

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

func TestPlaidSandboxCredentialSlotRequiresExactFreshOwnerAction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	vault := &plaidCredentialVaultMemory{records: make(map[credentialvault.Binding][]byte)}
	ownerID := "bhg-owner:" + repeatPlaidSlot("a", 64)
	slot, err := NewPlaidSandboxCredentialSlot(vault, ownerID)
	if err != nil {
		t.Fatalf("NewPlaidSandboxCredentialSlot: %v", err)
	}
	clientID := []byte("synthetic-plaid-client-id")
	secret := []byte("synthetic-plaid-sandbox-secret")
	defer clear(clientID)
	defer clear(secret)

	action, err := slot.PrepareSaveAction(ctx, clientID, secret)
	if err != nil {
		t.Fatalf("PrepareSaveAction: %v", err)
	}
	if action.Operation != plaidCredentialSlotSaveOperation || action.PolicyID != plaidCredentialSlotPolicy || action.PayloadSHA256 == "" {
		t.Fatalf("save owner action = %+v; want the fixed Plaid Sandbox save policy", action)
	}
	if err := slot.Save(ctx, clientID, secret, action, authority.VerifiedOwnerAction{}); !errors.Is(err, ErrPlaidSandboxCredentialSlotAction) {
		t.Fatalf("Save without fresh owner proof = %v, want action rejection", err)
	}
	if status, err := slot.Status(ctx); err != nil || status.Configured {
		t.Fatalf("slot status after rejected save = %+v, %v; want empty", status, err)
	}
	proof := plaidSandboxCredentialProof(t, action)
	if err := slot.Save(ctx, clientID, secret, action, proof); err != nil {
		t.Fatalf("Save with exact synthetic owner proof: %v", err)
	}
	status, err := slot.Status(ctx)
	if err != nil || !status.Configured {
		t.Fatalf("slot status after verified save = %+v, %v; want configured", status, err)
	}
	provider, err := NewPlaidSandboxVaultCredentialProvider(vault, ownerID)
	if err != nil {
		t.Fatalf("NewPlaidSandboxVaultCredentialProvider: %v", err)
	}
	loaded, err := provider.LoadPlaidSandboxCredentials(ctx)
	credentialsMatch := string(loaded.ClientID) == string(clientID) && string(loaded.Secret) == string(secret)
	if err != nil || !credentialsMatch {
		clear(loaded.ClientID)
		clear(loaded.Secret)
		t.Fatalf("protected Sandbox credential readback matched synthetic input = %t, error %v", credentialsMatch, err)
	}
	clear(loaded.ClientID)
	clear(loaded.Secret)

	changedSecret := []byte("different-synthetic-secret")
	defer clear(changedSecret)
	if err := slot.Save(ctx, clientID, changedSecret, action, proof); !errors.Is(err, ErrPlaidSandboxCredentialSlotAction) {
		t.Fatalf("Save with changed payload and stale owner proof = %v, want action rejection", err)
	}
}

func TestPlaidSandboxCredentialSlotDeleteRequiresFreshOwnerActionAndVerifiesAbsence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	vault := &plaidCredentialVaultMemory{records: make(map[credentialvault.Binding][]byte)}
	ownerID := "bhg-owner:" + repeatPlaidSlot("b", 64)
	slot, err := NewPlaidSandboxCredentialSlot(vault, ownerID)
	if err != nil {
		t.Fatalf("NewPlaidSandboxCredentialSlot: %v", err)
	}
	clientID := []byte("synthetic-client")
	secret := []byte("synthetic-secret")
	defer clear(clientID)
	defer clear(secret)
	saveAction, err := slot.PrepareSaveAction(ctx, clientID, secret)
	if err != nil {
		t.Fatalf("PrepareSaveAction: %v", err)
	}
	if err := slot.Save(ctx, clientID, secret, saveAction, plaidSandboxCredentialProof(t, saveAction)); err != nil {
		t.Fatalf("Save synthetic credential: %v", err)
	}
	deleteAction, err := slot.PrepareDeleteAction(ctx)
	if err != nil || deleteAction.Operation != plaidCredentialSlotDeleteOperation {
		t.Fatalf("PrepareDeleteAction = %+v, %v; want fixed delete action", deleteAction, err)
	}
	if err := slot.Delete(ctx, deleteAction, authority.VerifiedOwnerAction{}); !errors.Is(err, ErrPlaidSandboxCredentialSlotAction) {
		t.Fatalf("Delete without fresh owner proof = %v, want action rejection", err)
	}
	if err := slot.Delete(ctx, deleteAction, plaidSandboxCredentialProof(t, deleteAction)); err != nil {
		t.Fatalf("Delete with exact synthetic owner proof: %v", err)
	}
	if status, err := slot.Status(ctx); err != nil || status.Configured {
		t.Fatalf("slot status after verified deletion = %+v, %v; want absent", status, err)
	}
}

func TestPlaidSandboxCredentialSlotRejectsCorruptRecordWithoutReturningIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	vault := &plaidCredentialVaultMemory{records: make(map[credentialvault.Binding][]byte)}
	ownerID := "bhg-owner:" + repeatPlaidSlot("c", 64)
	slot, err := NewPlaidSandboxCredentialSlot(vault, ownerID)
	if err != nil {
		t.Fatalf("NewPlaidSandboxCredentialSlot: %v", err)
	}
	corrupt := []byte(`{"client_id_base64":"synthetic-secret-must-not-be-returned"}`)
	if err := vault.Save(ctx, slot.binding, corrupt); err != nil {
		t.Fatalf("save synthetic corrupt record: %v", err)
	}
	status, err := slot.Status(ctx)
	if err == nil || status.Configured {
		t.Fatalf("status for corrupt record = %+v, %v; want generic unavailable error", status, err)
	}
	if got := slot.String(); got == "" || got == string(corrupt) || strings.Contains(got, "synthetic-secret") {
		t.Fatalf("credential slot string exposed record content: %q", got)
	}
}

type plaidCredentialVaultMemory struct {
	mu      sync.Mutex
	records map[credentialvault.Binding][]byte
}

func (vault *plaidCredentialVaultMemory) Load(_ context.Context, binding credentialvault.Binding) ([]byte, error) {
	vault.mu.Lock()
	defer vault.mu.Unlock()
	value, ok := vault.records[binding]
	if !ok {
		return nil, credentialvault.ErrNotFound
	}
	return append([]byte(nil), value...), nil
}

func (vault *plaidCredentialVaultMemory) Save(_ context.Context, binding credentialvault.Binding, value []byte) error {
	vault.mu.Lock()
	defer vault.mu.Unlock()
	if existing := vault.records[binding]; existing != nil {
		clear(existing)
	}
	vault.records[binding] = append([]byte(nil), value...)
	return nil
}

func (vault *plaidCredentialVaultMemory) Delete(_ context.Context, binding credentialvault.Binding) error {
	vault.mu.Lock()
	defer vault.mu.Unlock()
	value, ok := vault.records[binding]
	if !ok {
		return credentialvault.ErrNotFound
	}
	clear(value)
	delete(vault.records, binding)
	return nil
}

func plaidSandboxCredentialProof(t *testing.T, action authority.OwnerAction) authority.VerifiedOwnerAction {
	t.Helper()
	challenges := authority.NewOwnerChallengeStore()
	challenge, err := challenges.Issue(action, time.Minute)
	if err != nil {
		t.Fatalf("Issue exact owner challenge: %v", err)
	}
	proof, err := challenges.VerifyAndConsume(context.Background(), challenge.ID, action, []byte("synthetic-webauthn-assertion"), plaidSandboxOwnerAssertionVerifier{})
	if err != nil {
		t.Fatalf("VerifyAndConsume synthetic owner assertion: %v", err)
	}
	return proof
}

type plaidSandboxOwnerAssertionVerifier struct{}

func (plaidSandboxOwnerAssertionVerifier) VerifyOwnerAssertion(_ context.Context, _ string, _ []byte) ([]byte, error) {
	return []byte("synthetic-owner-credential-id"), nil
}

func repeatPlaidSlot(character string, count int) string {
	result := make([]byte, count)
	for index := range result {
		result[index] = character[0]
	}
	return string(result)
}
