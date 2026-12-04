package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"regexp"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const plaidSandboxCredentialRecordMaximum = 16 << 10

var plaidSandboxOwnerIDPattern = regexp.MustCompile(`^bhg-owner:[a-f0-9]{64}$`)

// PlaidSandboxVaultCredentialProvider loads only a fixed, owner-bound Sandbox
// app slot from protected service storage. It has no environment or renderer
// fallback and is not itself a credential provisioning workflow.
type PlaidSandboxVaultCredentialProvider struct {
	store   credentialvault.Store
	ownerID string
	binding credentialvault.Binding
}

var _ PlaidSandboxCredentialSource = (*PlaidSandboxVaultCredentialProvider)(nil)

type plaidSandboxCredentialEnvelope struct {
	Version            int    `json:"version"`
	Environment        string `json:"environment"`
	APIOrigin          string `json:"api_origin"`
	OwnerID            string `json:"owner_id"`
	ProviderID         string `json:"provider_id"`
	AccountFingerprint string `json:"account_fingerprint"`
	Purpose            string `json:"purpose"`
	ClientID           []byte `json:"client_id_base64"`
	Secret             []byte `json:"secret_base64"`
}

func NewPlaidSandboxVaultCredentialProvider(store credentialvault.Store, ownerID string) (*PlaidSandboxVaultCredentialProvider, error) {
	if nilPlaidCredentialVault(store) {
		return nil, ErrPlaidSandboxCredentialUnavailable
	}
	binding, err := PlaidSandboxCredentialVaultBinding(ownerID)
	if err != nil {
		return nil, err
	}
	return &PlaidSandboxVaultCredentialProvider{store: store, ownerID: ownerID, binding: binding}, nil
}

func PlaidSandboxCredentialVaultBinding(ownerID string) (credentialvault.Binding, error) {
	if !plaidSandboxOwnerIDPattern.MatchString(ownerID) {
		return credentialvault.Binding{}, ErrPlaidSandboxCredentialOwnerMismatch
	}
	fingerprint := sha256.Sum256([]byte("bhg-plaid-sandbox-client-credentials-v1"))
	binding := credentialvault.Binding{
		OwnerID: ownerID, ProviderID: "plaid_sandbox",
		AccountFingerprint: hex.EncodeToString(fingerprint[:]), Purpose: "plaid_sandbox_client_credentials",
	}
	if err := binding.Validate(); err != nil {
		return credentialvault.Binding{}, ErrPlaidSandboxCredentialUnavailable
	}
	return binding, nil
}

func (provider *PlaidSandboxVaultCredentialProvider) LoadPlaidSandboxCredentials(ctx context.Context) (PlaidSandboxCredentials, error) {
	if provider == nil || nilPlaidCredentialVault(provider.store) || ctx == nil || !plaidSandboxOwnerIDPattern.MatchString(provider.ownerID) {
		return PlaidSandboxCredentials{}, ErrPlaidSandboxCredentialUnavailable
	}
	if err := ctx.Err(); err != nil {
		return PlaidSandboxCredentials{}, err
	}
	if provider.binding.OwnerID != provider.ownerID || provider.binding.Validate() != nil {
		return PlaidSandboxCredentials{}, ErrPlaidSandboxCredentialOwnerMismatch
	}
	encoded, err := provider.store.Load(ctx, provider.binding)
	defer clear(encoded)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return PlaidSandboxCredentials{}, ErrPlaidSandboxCredentialUnavailable
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return PlaidSandboxCredentials{}, err
		}
		return PlaidSandboxCredentials{}, ErrPlaidSandboxCredentialUnavailable
	}
	if len(encoded) == 0 || len(encoded) > plaidSandboxCredentialRecordMaximum {
		return PlaidSandboxCredentials{}, ErrPlaidSandboxCredentialUnavailable
	}
	var envelope plaidSandboxCredentialEnvelope
	if err := strictjson.Decode(encoded, &envelope); err != nil {
		envelope.clear()
		return PlaidSandboxCredentials{}, ErrPlaidSandboxCredentialUnavailable
	}
	defer envelope.clear()
	if envelope.Version != 1 || envelope.Environment != "sandbox" || envelope.APIOrigin != plaidSandboxOrigin ||
		envelope.OwnerID != provider.ownerID || envelope.ProviderID != provider.binding.ProviderID ||
		envelope.AccountFingerprint != provider.binding.AccountFingerprint || envelope.Purpose != provider.binding.Purpose ||
		!validPlaidSandboxCredential(envelope.ClientID, 256) || !validPlaidSandboxCredential(envelope.Secret, 512) {
		return PlaidSandboxCredentials{}, ErrPlaidSandboxCredentialUnavailable
	}
	return PlaidSandboxCredentials{ClientID: append([]byte(nil), envelope.ClientID...), Secret: append([]byte(nil), envelope.Secret...)}, nil
}

func (envelope *plaidSandboxCredentialEnvelope) clear() {
	if envelope == nil {
		return
	}
	clear(envelope.ClientID)
	clear(envelope.Secret)
	envelope.ClientID = nil
	envelope.Secret = nil
	envelope.OwnerID = ""
	envelope.ProviderID = ""
	envelope.AccountFingerprint = ""
	envelope.Purpose = ""
	envelope.Environment = ""
	envelope.APIOrigin = ""
	envelope.Version = 0
}

func nilPlaidCredentialVault(store credentialvault.Store) bool {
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
