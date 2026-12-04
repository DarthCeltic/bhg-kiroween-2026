package execution

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

var (
	ErrPlaidSandboxCredentialSlotUnavailable = errors.New("Plaid Sandbox credential slot is unavailable")
	ErrPlaidSandboxCredentialSlotAction      = errors.New("Plaid Sandbox credential slot action is invalid or stale")
)

const (
	plaidCredentialSlotSaveOperation   = "plaid.sandbox.credential_slot.save"
	plaidCredentialSlotDeleteOperation = "plaid.sandbox.credential_slot.delete"
	plaidCredentialSlotPolicy          = "plaid-sandbox-credential-slot-v1"
	plaidCredentialSlotIdentity        = "BHG Plaid Sandbox app credential slot"
	plaidCredentialSlotRecordMaximum   = 16 << 10
)

type plaidCredentialSlotStorage interface {
	credentialvault.Store
}

type PlaidSandboxCredentialSlotStatus struct {
	Configured bool `json:"configured"`
}

// PlaidSandboxCredentialSlot requires a fresh verified owner action for each
// fixed Sandbox-only credential save or deletion. It never returns the record.
type PlaidSandboxCredentialSlot struct {
	mu            sync.Mutex
	store         plaidCredentialSlotStorage
	ownerID       string
	binding       credentialvault.Binding
	commitmentKey [32]byte
}

var _ fmt.Stringer = (*PlaidSandboxCredentialSlot)(nil)

func NewPlaidSandboxCredentialSlot(store credentialvault.Store, ownerID string) (*PlaidSandboxCredentialSlot, error) {
	if nilPlaidCredentialVault(store) || !plaidSandboxOwnerIDPattern.MatchString(ownerID) {
		return nil, ErrPlaidSandboxCredentialSlotUnavailable
	}
	binding, err := PlaidSandboxCredentialVaultBinding(ownerID)
	if err != nil {
		return nil, ErrPlaidSandboxCredentialSlotUnavailable
	}
	var commitmentKey [32]byte
	if _, err := rand.Read(commitmentKey[:]); err != nil {
		clear(commitmentKey[:])
		return nil, ErrPlaidSandboxCredentialSlotUnavailable
	}
	return &PlaidSandboxCredentialSlot{store: store, ownerID: ownerID, binding: binding, commitmentKey: commitmentKey}, nil
}

func (slot *PlaidSandboxCredentialSlot) String() string {
	return fmt.Sprintf("PlaidSandboxCredentialSlot{owner:[redacted], configured:%t}", slot != nil && slot.store != nil)
}

func (slot *PlaidSandboxCredentialSlot) Status(ctx context.Context) (PlaidSandboxCredentialSlotStatus, error) {
	if err := slot.validate(); err != nil || ctx == nil || ctx.Err() != nil {
		return PlaidSandboxCredentialSlotStatus{}, ErrPlaidSandboxCredentialSlotUnavailable
	}
	encoded, err := slot.store.Load(ctx, slot.binding)
	defer clear(encoded)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return PlaidSandboxCredentialSlotStatus{Configured: false}, nil
	}
	if err != nil || len(encoded) == 0 || len(encoded) > plaidCredentialSlotRecordMaximum {
		return PlaidSandboxCredentialSlotStatus{}, ErrPlaidSandboxCredentialSlotUnavailable
	}
	provider, err := NewPlaidSandboxVaultCredentialProvider(slot.store, slot.ownerID)
	if err != nil {
		return PlaidSandboxCredentialSlotStatus{}, ErrPlaidSandboxCredentialSlotUnavailable
	}
	credentials, err := provider.LoadPlaidSandboxCredentials(ctx)
	clear(credentials.ClientID)
	clear(credentials.Secret)
	if err != nil {
		return PlaidSandboxCredentialSlotStatus{}, ErrPlaidSandboxCredentialSlotUnavailable
	}
	return PlaidSandboxCredentialSlotStatus{Configured: true}, nil
}

func (slot *PlaidSandboxCredentialSlot) PrepareSaveAction(ctx context.Context, clientID, secret []byte) (authority.OwnerAction, error) {
	record, err := slot.encodeRecord(clientID, secret)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	defer clear(record)
	stateDigest, _, err := slot.currentStateDigest(ctx)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	payloadDigest := slot.commitment(record)
	return authority.OwnerAction{
		ActionID:  "plaid_slot_save_" + payloadDigest[:24] + "_" + stateDigest[:16],
		Operation: plaidCredentialSlotSaveOperation, AccountIdentity: plaidCredentialSlotIdentity,
		PayloadSHA256: payloadDigest, EvidenceSHA256: stateDigest,
		PolicyID: plaidCredentialSlotPolicy, PolicyVersion: 1,
	}, nil
}

func (slot *PlaidSandboxCredentialSlot) Save(ctx context.Context, clientID, secret []byte, action authority.OwnerAction, proof authority.VerifiedOwnerAction) error {
	if slot == nil {
		return ErrPlaidSandboxCredentialSlotUnavailable
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	record, err := slot.encodeRecord(clientID, secret)
	if err != nil {
		return err
	}
	defer clear(record)
	expected, err := slot.PrepareSaveAction(ctx, clientID, secret)
	if err != nil || expected != action || !proof.Matches(action) || !time.Now().Before(proof.ExpiresAt()) {
		return ErrPlaidSandboxCredentialSlotAction
	}
	if err := slot.store.Save(ctx, slot.binding, record); err != nil {
		return ErrPlaidSandboxCredentialWriteUnknown
	}
	readback, err := slot.store.Load(ctx, slot.binding)
	if err != nil {
		clear(readback)
		return ErrPlaidSandboxCredentialWriteUnknown
	}
	defer clear(readback)
	if !hmac.Equal(readback, record) {
		return ErrPlaidSandboxCredentialWriteUnknown
	}
	return nil
}

func (slot *PlaidSandboxCredentialSlot) PrepareDeleteAction(ctx context.Context) (authority.OwnerAction, error) {
	stateDigest, configured, err := slot.currentStateDigest(ctx)
	if err != nil || !configured {
		return authority.OwnerAction{}, ErrPlaidSandboxCredentialSlotUnavailable
	}
	payloadDigest := slot.commitment([]byte("bhg/plaid-sandbox-credential-delete/v1"))
	return authority.OwnerAction{
		ActionID:  "plaid_slot_delete_" + stateDigest[:32],
		Operation: plaidCredentialSlotDeleteOperation, AccountIdentity: plaidCredentialSlotIdentity,
		PayloadSHA256: payloadDigest, EvidenceSHA256: stateDigest,
		PolicyID: plaidCredentialSlotPolicy, PolicyVersion: 1,
	}, nil
}

func (slot *PlaidSandboxCredentialSlot) Delete(ctx context.Context, action authority.OwnerAction, proof authority.VerifiedOwnerAction) error {
	if slot == nil {
		return ErrPlaidSandboxCredentialSlotUnavailable
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	expected, err := slot.PrepareDeleteAction(ctx)
	if err != nil || expected != action || !proof.Matches(action) || !time.Now().Before(proof.ExpiresAt()) {
		return ErrPlaidSandboxCredentialSlotAction
	}
	if err := slot.store.Delete(ctx, slot.binding); err != nil {
		return ErrPlaidSandboxCredentialWriteUnknown
	}
	encoded, err := slot.store.Load(ctx, slot.binding)
	defer clear(encoded)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return nil
	}
	return ErrPlaidSandboxCredentialWriteUnknown
}

func (slot *PlaidSandboxCredentialSlot) encodeRecord(clientID, secret []byte) ([]byte, error) {
	if err := slot.validate(); err != nil || !validPlaidSandboxCredential(clientID, 256) || !validPlaidSandboxCredential(secret, 512) {
		return nil, ErrPlaidSandboxCredentialSlotUnavailable
	}
	envelope := plaidSandboxCredentialEnvelope{
		Version: 1, Environment: "sandbox", APIOrigin: plaidSandboxOrigin,
		OwnerID: slot.ownerID, ProviderID: slot.binding.ProviderID,
		AccountFingerprint: slot.binding.AccountFingerprint, Purpose: slot.binding.Purpose,
		ClientID: append([]byte(nil), clientID...), Secret: append([]byte(nil), secret...),
	}
	defer envelope.clear()
	encoded, err := json.Marshal(envelope)
	if err != nil || len(encoded) == 0 || len(encoded) > plaidCredentialSlotRecordMaximum {
		clear(encoded)
		return nil, ErrPlaidSandboxCredentialSlotUnavailable
	}
	return encoded, nil
}

func (slot *PlaidSandboxCredentialSlot) currentStateDigest(ctx context.Context) (string, bool, error) {
	if err := slot.validate(); err != nil || ctx == nil || ctx.Err() != nil {
		return "", false, ErrPlaidSandboxCredentialSlotUnavailable
	}
	encoded, err := slot.store.Load(ctx, slot.binding)
	defer clear(encoded)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return slot.commitment([]byte("bhg/plaid-sandbox-credential-empty/v1")), false, nil
	}
	if err != nil || len(encoded) == 0 || len(encoded) > plaidCredentialSlotRecordMaximum {
		return "", false, ErrPlaidSandboxCredentialSlotUnavailable
	}
	return slot.commitment(encoded), true, nil
}

func (slot *PlaidSandboxCredentialSlot) commitment(value []byte) string {
	mac := hmac.New(sha256.New, slot.commitmentKey[:])
	_, _ = mac.Write(value)
	return hex.EncodeToString(mac.Sum(nil))
}

func (slot *PlaidSandboxCredentialSlot) validate() error {
	if slot == nil || nilPlaidCredentialVault(slot.store) || !plaidSandboxOwnerIDPattern.MatchString(slot.ownerID) ||
		slot.binding.OwnerID != slot.ownerID || slot.binding.Validate() != nil || slot.binding.ProviderID != "plaid_sandbox" ||
		slot.binding.Purpose != "plaid_sandbox_client_credentials" {
		return ErrPlaidSandboxCredentialSlotUnavailable
	}
	return nil
}
