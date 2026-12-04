// Package credentialvault defines the small credential boundary consumed by
// provider adapters. It contains no storage implementation. A production
// implementation must live behind the qualified Windows service and must
// fail closed when that service or its protected store is unavailable.
package credentialvault

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

var (
	ErrBindingInvalid = errors.New("credential binding is invalid")
	ErrNotFound       = errors.New("credential was not found")
	ErrUnavailable    = errors.New("protected credential storage is unavailable")
)

var bindingPartPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var fingerprintPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Binding prevents a credential from being reused for another BHG owner,
// provider account, or purpose. AccountFingerprint must be a one-way digest;
// it must not contain an email address or other provider identity directly.
type Binding struct {
	OwnerID            string
	ProviderID         string
	AccountFingerprint string
	Purpose            string
}

// Validate rejects incomplete, noncanonical, or identifying credential keys.
func (binding Binding) Validate() error {
	if !bindingPartPattern.MatchString(strings.TrimSpace(binding.OwnerID)) ||
		!bindingPartPattern.MatchString(strings.TrimSpace(binding.ProviderID)) ||
		!bindingPartPattern.MatchString(strings.TrimSpace(binding.Purpose)) ||
		!fingerprintPattern.MatchString(binding.AccountFingerprint) {
		return ErrBindingInvalid
	}
	if binding.OwnerID != strings.TrimSpace(binding.OwnerID) ||
		binding.ProviderID != strings.TrimSpace(binding.ProviderID) ||
		binding.Purpose != strings.TrimSpace(binding.Purpose) {
		return ErrBindingInvalid
	}
	return nil
}

// Store is the provider-consumed credential contract. Methods accept an
// explicit owner/account/purpose binding; implementations must keep values
// inside the protected broker and must never fall back to renderer storage,
// environment variables, plaintext files, or a process-memory production
// store.
type Store interface {
	Load(context.Context, Binding) ([]byte, error)
	Save(context.Context, Binding, []byte) error
	Delete(context.Context, Binding) error
}
