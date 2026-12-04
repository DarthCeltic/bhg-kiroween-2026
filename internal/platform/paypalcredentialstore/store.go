// Package paypalcredentialstore provides one fixed, service-owned PayPal
// Sandbox credential slot. It is separate from the synthetic SQLCipher store.
package paypalcredentialstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

var (
	ErrUnavailable         = errors.New("PayPal Sandbox credential slot is unavailable")
	ErrOwnerActionRequired = errors.New("PayPal Sandbox credential slot change requires fresh owner verification")
	ErrOwnerActionInvalid  = errors.New("PayPal Sandbox credential slot owner action is invalid or stale")
)

const (
	SlotLabel         = "bhg/paypal-sandbox-credential-slot/v1"
	ProviderID        = "paypal_sandbox"
	Purpose           = "paypal_sandbox_client_credentials"
	SaveOperation     = "paypal.sandbox.credential_slot.save"
	DeleteOperation   = "paypal.sandbox.credential_slot.delete"
	OwnerActionPolicy = "paypal-sandbox-credential-slot-v1"
	AccountIdentity   = "BHG PayPal Sandbox app credential slot"
)

// BindingForOwner returns the only credentialvault key this store accepts.
// Its account fingerprint is a digest of a fixed label, not provider data.
func BindingForOwner(ownerID string) (credentialvault.Binding, error) {
	digest := sha256.Sum256([]byte(SlotLabel))
	binding := credentialvault.Binding{
		OwnerID: ownerID, ProviderID: ProviderID,
		AccountFingerprint: hex.EncodeToString(digest[:]), Purpose: Purpose,
	}
	if err := binding.Validate(); err != nil {
		return credentialvault.Binding{}, err
	}
	return binding, nil
}

// DeletePayloadDigest is a stable digest for deleting the one fixed slot.
func DeletePayloadDigest(binding credentialvault.Binding) string {
	digest := sha256.Sum256([]byte("bhg/paypal-sandbox-credential-delete/v1\n" + binding.OwnerID + "\n" + binding.ProviderID + "\n" + binding.AccountFingerprint + "\n" + binding.Purpose))
	return hex.EncodeToString(digest[:])
}

// SaveAction creates the exact challenge action for the current slot version.
func SaveAction(binding credentialvault.Binding, payloadSHA256, currentSlotSHA256 string) (authority.OwnerAction, error) {
	if !validFixedBinding(binding) || !validDigest(payloadSHA256) || !validDigest(currentSlotSHA256) {
		return authority.OwnerAction{}, ErrOwnerActionInvalid
	}
	return authority.OwnerAction{
		ActionID:  "paypal_slot_save_" + payloadSHA256[:24] + "_" + currentSlotSHA256[:16],
		Operation: SaveOperation, AccountIdentity: AccountIdentity,
		PayloadSHA256: payloadSHA256, EvidenceSHA256: currentSlotSHA256,
		PolicyID: OwnerActionPolicy, PolicyVersion: 1,
	}, nil
}

// DeleteAction creates the exact challenge action for the current slot version.
func DeleteAction(binding credentialvault.Binding, currentSlotSHA256 string) (authority.OwnerAction, error) {
	if !validFixedBinding(binding) || !validDigest(currentSlotSHA256) {
		return authority.OwnerAction{}, ErrOwnerActionInvalid
	}
	payload := DeletePayloadDigest(binding)
	return authority.OwnerAction{
		ActionID:  "paypal_slot_delete_" + currentSlotSHA256[:32],
		Operation: DeleteOperation, AccountIdentity: AccountIdentity,
		PayloadSHA256: payload, EvidenceSHA256: currentSlotSHA256,
		PolicyID: OwnerActionPolicy, PolicyVersion: 1,
	}, nil
}

func validFixedBinding(binding credentialvault.Binding) bool {
	expected, err := BindingForOwner(binding.OwnerID)
	return err == nil && expected == binding
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

type backend interface {
	Load(context.Context, credentialvault.Binding) ([]byte, error)
	PayloadCommitment(context.Context, credentialvault.Binding, []byte) (string, error)
	SaveWithOwnerAction(context.Context, credentialvault.Binding, []byte, authority.OwnerAction, authority.VerifiedOwnerAction) error
	DeleteWithOwnerAction(context.Context, credentialvault.Binding, authority.OwnerAction, authority.VerifiedOwnerAction) error
	Status(context.Context, credentialvault.Binding) (SlotStatus, error)
	Close()
}

// SlotStatus contains only non-secret availability and the digest used to
// invalidate stale save/delete challenges. Callers must not present the digest
// as a provider identity or authority receipt.
type SlotStatus struct {
	Configured  bool
	StateSHA256 string
}

// Store exposes the credentialvault read contract while refusing unapproved
// writes. Only the typed owner-action methods may change its one fixed slot.
type Store struct{ backend backend }

var _ credentialvault.Store = (*Store)(nil)

func newStore(value backend) *Store { return &Store{backend: value} }

func (store *Store) Load(ctx context.Context, binding credentialvault.Binding) ([]byte, error) {
	if store == nil || store.backend == nil {
		return nil, ErrUnavailable
	}
	return store.backend.Load(ctx, binding)
}

// PayloadCommitment returns a keyed, process-local commitment for binding a
// fresh owner challenge to submitted credential bytes. The key never leaves
// this service and is discarded on close/restart, so a WebAuthn action does
// not publish an offline verifier for a guessed client secret.
func (store *Store) PayloadCommitment(ctx context.Context, binding credentialvault.Binding, value []byte) (string, error) {
	if store == nil || store.backend == nil {
		return "", ErrUnavailable
	}
	return store.backend.PayloadCommitment(ctx, binding, value)
}

func (store *Store) Save(context.Context, credentialvault.Binding, []byte) error {
	return ErrOwnerActionRequired
}

func (store *Store) Delete(context.Context, credentialvault.Binding) error {
	return ErrOwnerActionRequired
}

// SaveWithOwnerAction replaces the fixed slot only after the service has
// verified a fresh challenge for the exact payload and current slot version.
func (store *Store) SaveWithOwnerAction(
	ctx context.Context,
	binding credentialvault.Binding,
	value []byte,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	if store == nil || store.backend == nil {
		return ErrUnavailable
	}
	return store.backend.SaveWithOwnerAction(ctx, binding, value, action, proof)
}

// DeleteWithOwnerAction removes the fixed slot only after a fresh challenge
// bound to its current protected-file digest has been verified.
func (store *Store) DeleteWithOwnerAction(
	ctx context.Context,
	binding credentialvault.Binding,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	if store == nil || store.backend == nil {
		return ErrUnavailable
	}
	return store.backend.DeleteWithOwnerAction(ctx, binding, action, proof)
}

// Configured validates that the protected record can be opened, wipes the
// recovered bytes, and returns only whether the fixed slot is available.
func (store *Store) Configured(ctx context.Context, binding credentialvault.Binding) (bool, error) {
	status, err := store.Status(ctx, binding)
	return status.Configured, err
}

func (store *Store) Status(ctx context.Context, binding credentialvault.Binding) (SlotStatus, error) {
	if store == nil || store.backend == nil {
		return SlotStatus{}, ErrUnavailable
	}
	return store.backend.Status(ctx, binding)
}

// Close wipes the process-local commitment key. Credential plaintext is never
// retained by the store between calls.
func (store *Store) Close() {
	if store != nil && store.backend != nil {
		store.backend.Close()
	}
}
