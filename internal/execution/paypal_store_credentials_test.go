package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/paypalcredentialstore"
)

const syntheticOtherPayPalOwnerID = "bhg-owner:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

type fakePayPalCredentialVault struct {
	value          []byte
	loadErr        error
	loadCalls      int
	loadedBinding  credentialvault.Binding
	lastLoadedData []byte
	saveCalls      int
	deleteCalls    int
}

func (store *fakePayPalCredentialVault) Load(_ context.Context, binding credentialvault.Binding) ([]byte, error) {
	store.loadCalls++
	store.loadedBinding = binding
	store.lastLoadedData = append([]byte(nil), store.value...)
	return store.lastLoadedData, store.loadErr
}

func (store *fakePayPalCredentialVault) Save(_ context.Context, _ credentialvault.Binding, _ []byte) error {
	store.saveCalls++
	return nil
}

func (store *fakePayPalCredentialVault) Delete(_ context.Context, _ credentialvault.Binding) error {
	store.deleteCalls++
	return nil
}

func validSyntheticPayPalVaultEnvelope(ownerID, redirectURI string) payPalSandboxVaultEnvelope {
	return payPalSandboxVaultEnvelope{
		Version: 1, Environment: "sandbox", APIOrigin: paypalSandboxBaseURL,
		OwnerID: ownerID, ProviderID: paypalcredentialstore.ProviderID,
		AccountFingerprint: paypalSandboxCredentialSlotFingerprint(),
		Purpose:            paypalcredentialstore.Purpose, RedirectURI: redirectURI,
		ClientID: []byte(syntheticPayPalClientID), ClientSecret: []byte(syntheticPayPalClientSecret),
	}
}

func encodedSyntheticPayPalVaultEnvelope(t *testing.T, envelope payPalSandboxVaultEnvelope) []byte {
	t.Helper()
	encoded, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic PayPal credential envelope) error = %v, want nil", err)
	}
	return encoded
}

func newSyntheticPayPalVaultProvider(t *testing.T, envelope payPalSandboxVaultEnvelope) (*PayPalSandboxVaultCredentialProvider, *fakePayPalCredentialVault) {
	t.Helper()
	store := &fakePayPalCredentialVault{value: encodedSyntheticPayPalVaultEnvelope(t, envelope)}
	t.Cleanup(func() {
		clear(store.value)
		clear(store.lastLoadedData)
	})
	provider, err := NewPayPalSandboxVaultCredentialProvider(store, syntheticPayPalOwnerID, syntheticPayPalRedirect)
	if err != nil {
		t.Fatalf("NewPayPalSandboxVaultCredentialProvider(synthetic inputs) error = %v, want nil", err)
	}
	return provider, store
}

func TestPayPalSandboxVaultCredentialProviderLoadsExactOwnerSlotAndWipesBuffers(t *testing.T) {
	// The adapter must use the trusted callback argument and never consult this
	// unrelated process setting.
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:9999")
	provider, store := newSyntheticPayPalVaultProvider(t, validSyntheticPayPalVaultEnvelope(syntheticPayPalOwnerID, syntheticPayPalRedirect))
	material, err := provider.LoadPayPalSandboxCredentials(context.Background(), syntheticPayPalOwnerID)
	if err != nil {
		t.Fatalf("LoadPayPalSandboxCredentials(valid vault record) error = %v, want nil", err)
	}
	if material.ownerID != syntheticPayPalOwnerID || !bytes.Equal(material.clientID, []byte(syntheticPayPalClientID)) ||
		!bytes.Equal(material.clientSecret, []byte(syntheticPayPalClientSecret)) || material.redirectURI != syntheticPayPalRedirect {
		t.Fatalf("PayPal vault credential material owner/client/callback mismatch: owner=%t client=%t secret=%t callback=%q",
			material.ownerID == syntheticPayPalOwnerID, bytes.Equal(material.clientID, []byte(syntheticPayPalClientID)),
			bytes.Equal(material.clientSecret, []byte(syntheticPayPalClientSecret)), material.redirectURI)
	}
	slotDigest := sha256.Sum256([]byte(paypalcredentialstore.SlotLabel))
	wantFingerprint := hex.EncodeToString(slotDigest[:])
	wantBinding := credentialvault.Binding{
		OwnerID: syntheticPayPalOwnerID, ProviderID: paypalcredentialstore.ProviderID,
		AccountFingerprint: wantFingerprint, Purpose: paypalcredentialstore.Purpose,
	}
	if store.loadCalls != 1 || store.loadedBinding != wantBinding {
		t.Fatalf("credentialvault.Store.Load calls/binding = %d/%+v, want 1/%+v", store.loadCalls, store.loadedBinding, wantBinding)
	}
	if !allZero(store.lastLoadedData) {
		t.Fatal("PayPalSandboxVaultCredentialProvider.LoadPayPalSandboxCredentials did not wipe the mutable Store.Load buffer")
	}
	if store.saveCalls != 0 || store.deleteCalls != 0 {
		t.Fatalf("credential adapter wrote to vault: Save=%d Delete=%d, want 0/0", store.saveCalls, store.deleteCalls)
	}
	if !bytes.Equal(material.clientSecret, []byte(syntheticPayPalClientSecret)) {
		t.Fatalf("returned execution material secret buffer preserved=%t, want true", bytes.Equal(material.clientSecret, []byte(syntheticPayPalClientSecret)))
	}
	materialClientID, materialClientSecret := material.clientID, material.clientSecret
	material.clear()
	if !allZero(materialClientSecret) || !allZero(materialClientID) {
		t.Fatal("PayPalSandboxCredentialMaterial.clear did not wipe returned execution buffers")
	}
}

func TestPayPalSandboxVaultCredentialProviderPinsOwnerBeforeStoreAccess(t *testing.T) {
	provider, store := newSyntheticPayPalVaultProvider(t, validSyntheticPayPalVaultEnvelope(syntheticPayPalOwnerID, syntheticPayPalRedirect))
	if _, err := provider.LoadPayPalSandboxCredentials(context.Background(), syntheticOtherPayPalOwnerID); !errors.Is(err, ErrPayPalCredentialOwnerMismatch) {
		t.Fatalf("LoadPayPalSandboxCredentials(other owner) error = %v, want ErrPayPalCredentialOwnerMismatch", err)
	}
	if store.loadCalls != 0 {
		t.Fatalf("owner-mismatched request performed %d vault loads, want 0", store.loadCalls)
	}
}

func TestPayPalSandboxVaultCredentialProviderDoesNotEnableProviderRequests(t *testing.T) {
	t.Setenv("BHG_LISTEN_ADDR", "127.0.0.1:8787")
	provider, store := newSyntheticPayPalVaultProvider(t, validSyntheticPayPalVaultEnvelope(syntheticPayPalOwnerID, syntheticPayPalRedirect))
	client, _, err := newPayPalSandboxFromCredentialProvider(context.Background(), syntheticPayPalOwnerID, provider)
	if err != nil {
		t.Fatalf("newPayPalSandboxFromCredentialProvider(synthetic vault) error = %v, want nil", err)
	}
	defer client.clearTransientState()
	if client.allowExternalRequests {
		t.Fatal("credential vault adapter enabled external provider requests, want disabled")
	}
	if _, err := client.bearerToken(context.Background()); !errors.Is(err, ErrPayPalLocalIsolationNotQualified) {
		t.Fatalf("paypalClient.bearerToken(unqualified store adapter) error = %v, want ErrPayPalLocalIsolationNotQualified", err)
	}
	if store.saveCalls != 0 || store.deleteCalls != 0 {
		t.Fatalf("credential adapter mutated the vault: Save=%d Delete=%d, want 0/0", store.saveCalls, store.deleteCalls)
	}
}

func TestPayPalSandboxVaultCredentialProviderRejectsUnavailableAndMissingStores(t *testing.T) {
	if _, err := NewPayPalSandboxVaultCredentialProvider(nil, syntheticPayPalOwnerID, syntheticPayPalRedirect); !errors.Is(err, ErrPayPalCredentialProviderUnavailable) {
		t.Fatalf("NewPayPalSandboxVaultCredentialProvider(nil, valid owner/callback) error = %v, want ErrPayPalCredentialProviderUnavailable", err)
	}
	var typedNilStore *fakePayPalCredentialVault
	if _, err := NewPayPalSandboxVaultCredentialProvider(typedNilStore, syntheticPayPalOwnerID, syntheticPayPalRedirect); !errors.Is(err, ErrPayPalCredentialProviderUnavailable) {
		t.Fatalf("NewPayPalSandboxVaultCredentialProvider(typed nil store) error = %v, want ErrPayPalCredentialProviderUnavailable", err)
	}
	if _, err := NewPayPalSandboxVaultCredentialProvider(&fakePayPalCredentialVault{}, "renderer-owner", syntheticPayPalRedirect); !errors.Is(err, ErrPayPalCredentialOwnerMismatch) {
		t.Fatalf("NewPayPalSandboxVaultCredentialProvider(invalid owner) error = %v, want ErrPayPalCredentialOwnerMismatch", err)
	}
	if _, err := NewPayPalSandboxVaultCredentialProvider(&fakePayPalCredentialVault{}, syntheticPayPalOwnerID, "https://attacker.example/callback"); !errors.Is(err, ErrPayPalCredentialUnavailable) {
		t.Fatalf("NewPayPalSandboxVaultCredentialProvider(invalid callback) error = %v, want ErrPayPalCredentialUnavailable", err)
	}

	for _, test := range []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "missing credential", storeErr: credentialvault.ErrNotFound, wantErr: ErrPayPalCredentialUnavailable},
		{name: "locked or unavailable credential store", storeErr: errors.New("synthetic store lock detail"), wantErr: ErrPayPalCredentialProviderUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider, store := newSyntheticPayPalVaultProvider(t, validSyntheticPayPalVaultEnvelope(syntheticPayPalOwnerID, syntheticPayPalRedirect))
			store.loadErr = test.storeErr
			if _, err := provider.LoadPayPalSandboxCredentials(context.Background(), syntheticPayPalOwnerID); !errors.Is(err, test.wantErr) {
				t.Fatalf("LoadPayPalSandboxCredentials(store error) error = %v, want errors.Is(_, %v)", err, test.wantErr)
			} else if strings.Contains(err.Error(), "synthetic store lock detail") || strings.Contains(err.Error(), syntheticPayPalClientSecret) {
				t.Fatalf("LoadPayPalSandboxCredentials(store error) leaked detail: %v", err)
			}
			if !allZero(store.lastLoadedData) {
				t.Fatal("LoadPayPalSandboxCredentials(store error) did not clear the returned mutable buffer")
			}
		})
	}
}

func TestPayPalSandboxVaultCredentialProviderRejectsMalformedAndOutOfScopeRecords(t *testing.T) {
	base := validSyntheticPayPalVaultEnvelope(syntheticPayPalOwnerID, syntheticPayPalRedirect)
	tests := []struct {
		name  string
		value func(t *testing.T) []byte
		want  error
	}{
		{name: "wrong owner", value: func(t *testing.T) []byte {
			record := base
			record.OwnerID = syntheticOtherPayPalOwnerID
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialOwnerMismatch},
		{name: "wrong provider binding", value: func(t *testing.T) []byte {
			record := base
			record.ProviderID = "paypal_live"
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "wrong credential slot binding", value: func(t *testing.T) []byte {
			record := base
			record.AccountFingerprint = strings.Repeat("b", 64)
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "wrong purpose scope", value: func(t *testing.T) []byte {
			record := base
			record.Purpose = "paypal_invoice_send"
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "unsupported record version", value: func(t *testing.T) []byte {
			record := base
			record.Version = 2
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "live environment", value: func(t *testing.T) []byte {
			record := base
			record.Environment = "live"
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "production API origin", value: func(t *testing.T) []byte {
			record := base
			record.APIOrigin = "https://api-m.paypal.com"
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "unexpected callback", value: func(t *testing.T) []byte {
			record := base
			record.RedirectURI = "http://127.0.0.1:8788" + paypalIdentityCallbackPath
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "empty client id", value: func(t *testing.T) []byte {
			record := base
			record.ClientID = nil
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "empty secret", value: func(t *testing.T) []byte {
			record := base
			record.ClientSecret = nil
			return encodedSyntheticPayPalVaultEnvelope(t, record)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "malformed JSON", value: func(t *testing.T) []byte {
			encoded := encodedSyntheticPayPalVaultEnvelope(t, base)
			return encoded[:len(encoded)-2]
		}, want: ErrPayPalCredentialUnavailable},
		{name: "oversized record", value: func(t *testing.T) []byte {
			return bytes.Repeat([]byte("x"), paypalSandboxCredentialRecordMax+1)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "duplicate JSON key", value: func(t *testing.T) []byte {
			encoded := string(encodedSyntheticPayPalVaultEnvelope(t, base))
			return []byte(strings.Replace(encoded, `"version":1`, `"version":1,"version":1`, 1))
		}, want: ErrPayPalCredentialUnavailable},
		{name: "invalid base64 secret", value: func(t *testing.T) []byte {
			encoded := string(encodedSyntheticPayPalVaultEnvelope(t, base))
			validSecret := base64.StdEncoding.EncodeToString([]byte(syntheticPayPalClientSecret))
			return []byte(strings.Replace(encoded, `"client_secret_base64":"`+validSecret+`"`, `"client_secret_base64":"bad?base64"`, 1))
		}, want: ErrPayPalCredentialUnavailable},
		{name: "unexpected scope field", value: func(t *testing.T) []byte {
			encoded := string(encodedSyntheticPayPalVaultEnvelope(t, base))
			return []byte(strings.TrimSuffix(encoded, "}") + `,"scope":"invoice.send"}`)
		}, want: ErrPayPalCredentialUnavailable},
		{name: "unknown record field", value: func(t *testing.T) []byte {
			encoded := string(encodedSyntheticPayPalVaultEnvelope(t, base))
			return []byte(strings.TrimSuffix(encoded, "}") + `,"unexpected":"value"}`)
		}, want: ErrPayPalCredentialUnavailable},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &fakePayPalCredentialVault{value: test.value(t)}
			t.Cleanup(func() {
				clear(store.value)
				clear(store.lastLoadedData)
			})
			provider, err := NewPayPalSandboxVaultCredentialProvider(store, syntheticPayPalOwnerID, syntheticPayPalRedirect)
			if err != nil {
				t.Fatalf("NewPayPalSandboxVaultCredentialProvider(valid contract) error = %v, want nil", err)
			}
			material, err := provider.LoadPayPalSandboxCredentials(context.Background(), syntheticPayPalOwnerID)
			if !errors.Is(err, test.want) {
				material.clear()
				t.Fatalf("LoadPayPalSandboxCredentials(%s record) error = %v, want errors.Is(_, %v)", test.name, err, test.want)
			}
			material.clear()
			if store.loadCalls != 1 || !allZero(store.lastLoadedData) {
				t.Fatalf("rejected record load count/buffer-cleared = %d/%t, want 1/true", store.loadCalls, allZero(store.lastLoadedData))
			}
		})
	}
}

func TestPayPalSandboxVaultCredentialProviderHonorsCancellationBeforeStoreAccess(t *testing.T) {
	provider, store := newSyntheticPayPalVaultProvider(t, validSyntheticPayPalVaultEnvelope(syntheticPayPalOwnerID, syntheticPayPalRedirect))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.LoadPayPalSandboxCredentials(ctx, syntheticPayPalOwnerID); !errors.Is(err, context.Canceled) {
		t.Fatalf("LoadPayPalSandboxCredentials(cancelled context) error = %v, want context.Canceled", err)
	}
	if store.loadCalls != 0 {
		t.Fatalf("cancelled credential load called Store.Load %d times, want 0", store.loadCalls)
	}
}
