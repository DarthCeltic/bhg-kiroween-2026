package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"reflect"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	paypalSandboxCredentialProviderID = "paypal_sandbox"
	paypalSandboxCredentialPurpose    = "paypal_sandbox_client_credentials"
	paypalSandboxCredentialSlotLabel  = "bhg/paypal-sandbox-credential-slot/v1"
	paypalSandboxCredentialRecordMax  = 16 << 10
)

// PayPalSandboxVaultCredentialProvider adapts the service-supplied credential
// store to the PayPal execution credential contract. It pins one service owner,
// one Sandbox application slot, and the callback contract supplied by trusted
// execution setup. Its strict JSON v1 record includes the exact credentialvault
// binding, Sandbox environment/API origin, callback, and base64-encoded client
// ID/secret byte fields; no extra scope or fields are accepted. This adapter
// does not qualify or enable provider requests.
type PayPalSandboxVaultCredentialProvider struct {
	store       credentialvault.Store
	ownerID     string
	redirectURI string
	binding     credentialvault.Binding
}

var _ PayPalSandboxCredentialProvider = (*PayPalSandboxVaultCredentialProvider)(nil)

type payPalSandboxVaultEnvelope struct {
	Version            int    `json:"version"`
	Environment        string `json:"environment"`
	APIOrigin          string `json:"api_origin"`
	OwnerID            string `json:"owner_id"`
	ProviderID         string `json:"provider_id"`
	AccountFingerprint string `json:"account_fingerprint"`
	Purpose            string `json:"purpose"`
	RedirectURI        string `json:"redirect_uri"`
	ClientID           []byte `json:"client_id_base64"`
	ClientSecret       []byte `json:"client_secret_base64"`
}

// NewPayPalSandboxVaultCredentialProvider pins the store lookup to one
// service-derived owner and one canonical callback. The callback must be
// supplied by trusted execution setup; this constructor never reads process
// environment variables.
func NewPayPalSandboxVaultCredentialProvider(
	store credentialvault.Store,
	serviceOwnerID string,
	expectedRedirectURI string,
) (*PayPalSandboxVaultCredentialProvider, error) {
	if nilPayPalCredentialStore(store) {
		return nil, ErrPayPalCredentialProviderUnavailable
	}
	if !payPalOwnerIDPattern.MatchString(serviceOwnerID) {
		return nil, ErrPayPalCredentialOwnerMismatch
	}
	parsedRedirect, err := url.Parse(expectedRedirectURI)
	if err != nil || parsedRedirect.Host == "" || !validPayPalIdentityRedirect(expectedRedirectURI, parsedRedirect.Host) {
		return nil, ErrPayPalCredentialUnavailable
	}
	binding, err := PayPalSandboxCredentialVaultBinding(serviceOwnerID)
	if err != nil {
		return nil, err
	}
	return &PayPalSandboxVaultCredentialProvider{
		store: store, ownerID: serviceOwnerID, redirectURI: expectedRedirectURI, binding: binding,
	}, nil
}

// PayPalSandboxCredentialVaultBinding returns the one fixed credential-store
// key for this service owner. Trusted service provisioning code can use this
// binding with Store.Save; the credential adapter itself remains read-only.
// ProviderID is paypal_sandbox, Purpose is paypal_sandbox_client_credentials,
// and AccountFingerprint is SHA-256 of the fixed slot label, not a merchant ID.
func PayPalSandboxCredentialVaultBinding(serviceOwnerID string) (credentialvault.Binding, error) {
	if !payPalOwnerIDPattern.MatchString(serviceOwnerID) {
		return credentialvault.Binding{}, ErrPayPalCredentialOwnerMismatch
	}
	binding := credentialvault.Binding{
		OwnerID:            serviceOwnerID,
		ProviderID:         paypalSandboxCredentialProviderID,
		AccountFingerprint: paypalSandboxCredentialSlotFingerprint(),
		Purpose:            paypalSandboxCredentialPurpose,
	}
	if err := binding.Validate(); err != nil {
		return credentialvault.Binding{}, ErrPayPalCredentialUnavailable
	}
	return binding, nil
}

// LoadPayPalSandboxCredentials retrieves the single fixed Sandbox app record.
// Returned buffers are copied into opaque execution-plane material and cleared
// before this method returns. Store failures never include raw provider errors.
func (provider *PayPalSandboxVaultCredentialProvider) LoadPayPalSandboxCredentials(
	ctx context.Context,
	requestedOwnerID string,
) (PayPalSandboxCredentialMaterial, error) {
	if provider == nil || nilPayPalCredentialStore(provider.store) {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialProviderUnavailable
	}
	if requestedOwnerID != provider.ownerID {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialOwnerMismatch
	}
	if ctx == nil {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}
	if err := ctx.Err(); err != nil {
		return PayPalSandboxCredentialMaterial{}, err
	}
	if err := provider.binding.Validate(); err != nil {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}

	encoded, err := provider.store.Load(ctx, provider.binding)
	defer clear(encoded)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return PayPalSandboxCredentialMaterial{}, err
		}
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialProviderUnavailable
	}
	if len(encoded) == 0 || len(encoded) > paypalSandboxCredentialRecordMax {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}

	var envelope payPalSandboxVaultEnvelope
	if err := strictjson.Decode(encoded, &envelope); err != nil {
		envelope.clear()
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}
	defer envelope.clear()

	if envelope.OwnerID != provider.ownerID {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialOwnerMismatch
	}
	if envelope.Version != 1 || envelope.Environment != "sandbox" || envelope.APIOrigin != paypalSandboxBaseURL ||
		envelope.ProviderID != provider.binding.ProviderID || envelope.AccountFingerprint != provider.binding.AccountFingerprint ||
		envelope.Purpose != provider.binding.Purpose || envelope.RedirectURI != provider.redirectURI ||
		!validPayPalCredentialBytes(envelope.ClientID, 256) || !validPayPalCredentialBytes(envelope.ClientSecret, 4096) {
		return PayPalSandboxCredentialMaterial{}, ErrPayPalCredentialUnavailable
	}

	return NewPayPalSandboxCredentialMaterial(provider.ownerID, envelope.ClientID, envelope.ClientSecret, provider.redirectURI), nil
}

func (envelope *payPalSandboxVaultEnvelope) clear() {
	if envelope == nil {
		return
	}
	clear(envelope.ClientID)
	clear(envelope.ClientSecret)
	envelope.ClientID = nil
	envelope.ClientSecret = nil
	envelope.OwnerID = ""
	envelope.ProviderID = ""
	envelope.AccountFingerprint = ""
	envelope.Purpose = ""
	envelope.RedirectURI = ""
	envelope.Environment = ""
	envelope.APIOrigin = ""
	envelope.Version = 0
}

func paypalSandboxCredentialSlotFingerprint() string {
	digest := sha256.Sum256([]byte(paypalSandboxCredentialSlotLabel))
	return hex.EncodeToString(digest[:])
}

func nilPayPalCredentialStore(store credentialvault.Store) bool {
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
