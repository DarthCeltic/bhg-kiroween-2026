package execution

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/paypalcredentialstore"
)

type syntheticSlotVerifier func(context.Context, string, []byte) ([]byte, error)

func (verify syntheticSlotVerifier) VerifyOwnerAssertion(ctx context.Context, challenge string, assertion []byte) ([]byte, error) {
	return verify(ctx, challenge, assertion)
}

type syntheticCredentialSlotStore struct {
	binding credentialvault.Binding
	value   []byte
}

func (store *syntheticCredentialSlotStore) Load(_ context.Context, binding credentialvault.Binding) ([]byte, error) {
	if binding != store.binding {
		return nil, credentialvault.ErrBindingInvalid
	}
	if len(store.value) == 0 {
		return nil, credentialvault.ErrNotFound
	}
	return append([]byte(nil), store.value...), nil
}

func (*syntheticCredentialSlotStore) Save(context.Context, credentialvault.Binding, []byte) error {
	return paypalcredentialstore.ErrOwnerActionRequired
}

func (*syntheticCredentialSlotStore) Delete(context.Context, credentialvault.Binding) error {
	return paypalcredentialstore.ErrOwnerActionRequired
}

func (store *syntheticCredentialSlotStore) PayloadCommitment(_ context.Context, binding credentialvault.Binding, value []byte) (string, error) {
	if binding != store.binding {
		return "", credentialvault.ErrBindingInvalid
	}
	mac := hmac.New(sha256.New, []byte("synthetic-only-test-commitment-key"))
	_, _ = mac.Write(value)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (store *syntheticCredentialSlotStore) Status(_ context.Context, binding credentialvault.Binding) (paypalcredentialstore.SlotStatus, error) {
	if binding != store.binding {
		return paypalcredentialstore.SlotStatus{}, credentialvault.ErrBindingInvalid
	}
	material := []byte("synthetic-slot-state\n")
	material = append(material, store.value...)
	digest := sha256.Sum256(material)
	clear(material)
	return paypalcredentialstore.SlotStatus{Configured: len(store.value) != 0, StateSHA256: hex.EncodeToString(digest[:])}, nil
}

func (store *syntheticCredentialSlotStore) SaveWithOwnerAction(
	_ context.Context,
	binding credentialvault.Binding,
	value []byte,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	status, err := store.Status(context.Background(), binding)
	if err != nil || !proof.Matches(action) || action.Operation != paypalcredentialstore.SaveOperation ||
		action.PayloadSHA256 != syntheticCommitment(value) || action.EvidenceSHA256 != status.StateSHA256 {
		return paypalcredentialstore.ErrOwnerActionInvalid
	}
	store.value = append(store.value[:0], value...)
	return nil
}

func (store *syntheticCredentialSlotStore) DeleteWithOwnerAction(
	_ context.Context,
	binding credentialvault.Binding,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	status, err := store.Status(context.Background(), binding)
	if err != nil || !proof.Matches(action) || action.Operation != paypalcredentialstore.DeleteOperation ||
		action.PayloadSHA256 != paypalcredentialstore.DeletePayloadDigest(binding) || action.EvidenceSHA256 != status.StateSHA256 {
		return paypalcredentialstore.ErrOwnerActionInvalid
	}
	clear(store.value)
	store.value = nil
	return nil
}

func syntheticCommitment(value []byte) string {
	mac := hmac.New(sha256.New, []byte("synthetic-only-test-commitment-key"))
	_, _ = mac.Write(value)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestPayPalSandboxCredentialSlotRequiresFreshExactActionForSaveReplaceAndDelete(t *testing.T) {
	ctx := context.Background()
	store := &syntheticCredentialSlotStore{binding: syntheticPayPalSlotBinding(t)}
	slot, err := NewPayPalSandboxCredentialSlot(store, syntheticPayPalOwnerID, syntheticPayPalRedirect)
	if err != nil {
		t.Fatalf("NewPayPalSandboxCredentialSlot(synthetic store): %v", err)
	}
	firstClientID := []byte("SYNTHETIC-SANDBOX-CLIENT-ID-ONE")
	firstSecret := []byte("SYNTHETIC-ONLY-CLIENT-SECRET-ONE")
	firstAction, err := slot.PrepareSaveAction(ctx, firstClientID, firstSecret)
	if err != nil {
		t.Fatalf("PrepareSaveAction(first): %v", err)
	}
	plainSecretHash := sha256.Sum256(firstSecret)
	if firstAction.PayloadSHA256 == hex.EncodeToString(plainSecretHash[:]) {
		t.Fatal("owner action exposes an unkeyed client-secret hash")
	}
	firstProof := syntheticCredentialSlotProof(t, firstAction)
	if err := slot.Save(ctx, firstClientID, firstSecret, firstAction, firstProof); err != nil {
		t.Fatalf("Save(first exact owner action): %v", err)
	}
	status, err := slot.Status(ctx)
	if err != nil || !status.Configured {
		t.Fatalf("Status(after first save) = %+v, %v; want configured", status, err)
	}

	secondClientID := []byte("SYNTHETIC-SANDBOX-CLIENT-ID-TWO")
	secondSecret := []byte("SYNTHETIC-ONLY-CLIENT-SECRET-TWO")
	secondAction, err := slot.PrepareSaveAction(ctx, secondClientID, secondSecret)
	if err != nil {
		t.Fatalf("PrepareSaveAction(replacement): %v", err)
	}
	secondProof := syntheticCredentialSlotProof(t, secondAction)
	if err := slot.Save(ctx, secondClientID, secondSecret, secondAction, secondProof); err != nil {
		t.Fatalf("Save(replacement exact owner action): %v", err)
	}
	if err := slot.Save(ctx, firstClientID, firstSecret, firstAction, firstProof); !errors.Is(err, ErrPayPalCredentialSlotAction) {
		t.Fatalf("Save(replay stale first action) = %v, want stale exact-action refusal", err)
	}

	deleteAction, err := slot.PrepareDeleteAction(ctx)
	if err != nil {
		t.Fatalf("PrepareDeleteAction: %v", err)
	}
	deleteProof := syntheticCredentialSlotProof(t, deleteAction)
	if err := slot.Delete(ctx, deleteAction, deleteProof); err != nil {
		t.Fatalf("Delete(fresh exact owner action): %v", err)
	}
	status, err = slot.Status(ctx)
	if err != nil || status.Configured {
		t.Fatalf("Status(after delete) = %+v, %v; want absent", status, err)
	}
	if len(store.value) != 0 {
		t.Fatal("synthetic store retained credential bytes after deletion")
	}
}

func TestPayPalSandboxCredentialSlotRejectsWrongBindingAndChangedPayload(t *testing.T) {
	ctx := context.Background()
	store := &syntheticCredentialSlotStore{binding: syntheticPayPalSlotBinding(t)}
	slot, err := NewPayPalSandboxCredentialSlot(store, syntheticPayPalOwnerID, syntheticPayPalRedirect)
	if err != nil {
		t.Fatalf("NewPayPalSandboxCredentialSlot(synthetic store): %v", err)
	}
	clientID := []byte("SYNTHETIC-SANDBOX-CLIENT-ID")
	secret := []byte("SYNTHETIC-ONLY-CLIENT-SECRET")
	action, err := slot.PrepareSaveAction(ctx, clientID, secret)
	if err != nil {
		t.Fatalf("PrepareSaveAction: %v", err)
	}
	proof := syntheticCredentialSlotProof(t, action)
	changedSecret := []byte("SYNTHETIC-ONLY-CHANGED-SECRET")
	if err := slot.Save(ctx, clientID, changedSecret, action, proof); !errors.Is(err, ErrPayPalCredentialSlotAction) {
		t.Fatalf("Save(changed payload) = %v, want exact-action refusal", err)
	}
	wrongBinding := store.binding
	wrongBinding.OwnerID = "bhg-owner:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, err := store.Status(ctx, wrongBinding); !errors.Is(err, credentialvault.ErrBindingInvalid) {
		t.Fatalf("Status(wrong owner binding) = %v, want binding denial", err)
	}
}

func syntheticPayPalSlotBinding(t *testing.T) credentialvault.Binding {
	t.Helper()
	binding, err := PayPalSandboxCredentialVaultBinding(syntheticPayPalOwnerID)
	if err != nil {
		t.Fatalf("PayPalSandboxCredentialVaultBinding(synthetic owner): %v", err)
	}
	return binding
}

func syntheticCredentialSlotProof(t *testing.T, action authority.OwnerAction) authority.VerifiedOwnerAction {
	t.Helper()
	store := authority.NewOwnerChallengeStore()
	challenge, err := store.Issue(action, time.Minute)
	if err != nil {
		t.Fatalf("Issue(synthetic owner challenge): %v", err)
	}
	proof, err := store.VerifyAndConsume(context.Background(), challenge.ID, action, []byte("synthetic-only-owner-assertion"), syntheticSlotVerifier(
		func(context.Context, string, []byte) ([]byte, error) { return []byte("synthetic-credential-id"), nil },
	))
	if err != nil {
		t.Fatalf("VerifyAndConsume(synthetic challenge): %v", err)
	}
	return proof
}
