package execution

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/paypalcredentialstore"
)

var (
	ErrPayPalCredentialSlotUnavailable = errors.New("PayPal Sandbox credential slot is unavailable")
	ErrPayPalCredentialSlotAction      = errors.New("PayPal Sandbox credential slot action is invalid, stale, or lacks fresh owner verification")
)

type payPalCredentialSlotStorage interface {
	credentialvault.Store
	PayloadCommitment(context.Context, credentialvault.Binding, []byte) (string, error)
	SaveWithOwnerAction(context.Context, credentialvault.Binding, []byte, authority.OwnerAction, authority.VerifiedOwnerAction) error
	DeleteWithOwnerAction(context.Context, credentialvault.Binding, authority.OwnerAction, authority.VerifiedOwnerAction) error
	Status(context.Context, credentialvault.Binding) (paypalcredentialstore.SlotStatus, error)
}

type PayPalSandboxCredentialSlotStatus struct {
	Configured bool `json:"configured"`
}

// PayPalSandboxCredentialSlot is the execution-owned owner-action workflow
// for the single Sandbox app credential record. The API can ask it for an
// exact action, but only a fresh VerifiedOwnerAction can persist or delete.
type PayPalSandboxCredentialSlot struct {
	store       payPalCredentialSlotStorage
	ownerID     string
	redirectURI string
	binding     credentialvault.Binding
}

func NewPayPalSandboxCredentialSlot(
	store credentialvault.Store,
	ownerID string,
	redirectURI string,
) (*PayPalSandboxCredentialSlot, error) {
	if nilPayPalCredentialStore(store) || !payPalOwnerIDPattern.MatchString(ownerID) {
		return nil, ErrPayPalCredentialSlotUnavailable
	}
	storage, ok := store.(payPalCredentialSlotStorage)
	if !ok || nilPayPalCredentialStore(storage) {
		return nil, ErrPayPalCredentialSlotUnavailable
	}
	if _, err := NewPayPalSandboxVaultCredentialProvider(store, ownerID, redirectURI); err != nil {
		return nil, ErrPayPalCredentialSlotUnavailable
	}
	binding, err := PayPalSandboxCredentialVaultBinding(ownerID)
	if err != nil {
		return nil, ErrPayPalCredentialSlotUnavailable
	}
	return &PayPalSandboxCredentialSlot{store: storage, ownerID: ownerID, redirectURI: redirectURI, binding: binding}, nil
}

func (slot *PayPalSandboxCredentialSlot) Status(ctx context.Context) (PayPalSandboxCredentialSlotStatus, error) {
	if err := slot.validateContext(ctx); err != nil {
		return PayPalSandboxCredentialSlotStatus{}, err
	}
	status, err := slot.store.Status(ctx, slot.binding)
	if err != nil {
		return PayPalSandboxCredentialSlotStatus{}, ErrPayPalCredentialSlotUnavailable
	}
	return PayPalSandboxCredentialSlotStatus{Configured: status.Configured}, nil
}

func (slot *PayPalSandboxCredentialSlot) PrepareSaveAction(
	ctx context.Context,
	clientID []byte,
	clientSecret []byte,
) (authority.OwnerAction, error) {
	record, err := slot.encodeRecord(clientID, clientSecret)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	defer clear(record)
	status, err := slot.currentStatus(ctx)
	if err != nil {
		return authority.OwnerAction{}, err
	}
	commitment, err := slot.store.PayloadCommitment(ctx, slot.binding, record)
	if err != nil {
		return authority.OwnerAction{}, ErrPayPalCredentialSlotUnavailable
	}
	return paypalcredentialstore.SaveAction(slot.binding, commitment, status.StateSHA256)
}

func (slot *PayPalSandboxCredentialSlot) Save(
	ctx context.Context,
	clientID []byte,
	clientSecret []byte,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	record, err := slot.encodeRecord(clientID, clientSecret)
	if err != nil {
		return err
	}
	defer clear(record)
	expected, err := slot.PrepareSaveAction(ctx, clientID, clientSecret)
	if err != nil || expected != action || !proof.Matches(action) || !time.Now().Before(proof.ExpiresAt()) {
		return ErrPayPalCredentialSlotAction
	}
	if err := slot.store.SaveWithOwnerAction(ctx, slot.binding, record, action, proof); err != nil {
		return ErrPayPalCredentialSlotUnavailable
	}
	return nil
}

func (slot *PayPalSandboxCredentialSlot) PrepareDeleteAction(ctx context.Context) (authority.OwnerAction, error) {
	status, err := slot.currentStatus(ctx)
	if err != nil || !status.Configured {
		return authority.OwnerAction{}, ErrPayPalCredentialSlotUnavailable
	}
	return paypalcredentialstore.DeleteAction(slot.binding, status.StateSHA256)
}

func (slot *PayPalSandboxCredentialSlot) Delete(
	ctx context.Context,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	expected, err := slot.PrepareDeleteAction(ctx)
	if err != nil || expected != action || !proof.Matches(action) || !time.Now().Before(proof.ExpiresAt()) {
		return ErrPayPalCredentialSlotAction
	}
	if err := slot.store.DeleteWithOwnerAction(ctx, slot.binding, action, proof); err != nil {
		return ErrPayPalCredentialSlotUnavailable
	}
	return nil
}

func (slot *PayPalSandboxCredentialSlot) currentStatus(ctx context.Context) (paypalcredentialstore.SlotStatus, error) {
	if err := slot.validateContext(ctx); err != nil {
		return paypalcredentialstore.SlotStatus{}, err
	}
	status, err := slot.store.Status(ctx, slot.binding)
	if err != nil || !validCredentialSlotDigest(status.StateSHA256) {
		return paypalcredentialstore.SlotStatus{}, ErrPayPalCredentialSlotUnavailable
	}
	return status, nil
}

func (slot *PayPalSandboxCredentialSlot) encodeRecord(clientID, clientSecret []byte) ([]byte, error) {
	if slot == nil || slot.ownerID == "" || !validPayPalCredentialBytes(clientID, 256) || !validPayPalCredentialBytes(clientSecret, 4096) {
		return nil, ErrPayPalCredentialSlotUnavailable
	}
	parsed, err := url.Parse(slot.redirectURI)
	if err != nil || parsed.Host == "" || !validPayPalIdentityRedirect(slot.redirectURI, parsed.Host) {
		return nil, ErrPayPalCredentialSlotUnavailable
	}
	envelope := payPalSandboxVaultEnvelope{
		Version: 1, Environment: "sandbox", APIOrigin: paypalSandboxBaseURL,
		OwnerID: slot.ownerID, ProviderID: slot.binding.ProviderID,
		AccountFingerprint: slot.binding.AccountFingerprint, Purpose: slot.binding.Purpose,
		RedirectURI: slot.redirectURI, ClientID: append([]byte(nil), clientID...),
		ClientSecret: append([]byte(nil), clientSecret...),
	}
	defer envelope.clear()
	encoded, err := json.Marshal(envelope)
	if err != nil || len(encoded) == 0 || len(encoded) > paypalSandboxCredentialRecordMax {
		clear(encoded)
		return nil, ErrPayPalCredentialSlotUnavailable
	}
	return encoded, nil
}

func (slot *PayPalSandboxCredentialSlot) validateContext(ctx context.Context) error {
	if slot == nil || nilPayPalCredentialStore(slot.store) || slot.ownerID == "" || slot.redirectURI == "" ||
		slot.binding.OwnerID != slot.ownerID || ctx == nil || ctx.Err() != nil {
		return ErrPayPalCredentialSlotUnavailable
	}
	return nil
}

func validCredentialSlotDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}
