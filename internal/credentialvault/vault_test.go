package credentialvault

import (
	"errors"
	"testing"
)

func TestBindingRequiresOpaqueAccountFingerprintAndCanonicalFields(t *testing.T) {
	valid := Binding{
		OwnerID:            "sid:S-1-5-21-100-200-300-1001",
		ProviderID:         "google_gmail",
		AccountFingerprint: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Purpose:            "gmail_oauth_token_bundle",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("Binding.Validate(valid) error = %v, want nil", err)
	}

	tests := []struct {
		name    string
		binding Binding
	}{
		{name: "email is not an opaque account fingerprint", binding: Binding{OwnerID: valid.OwnerID, ProviderID: valid.ProviderID, AccountFingerprint: "owner@example.test", Purpose: valid.Purpose}},
		{name: "missing account binding", binding: Binding{OwnerID: valid.OwnerID, ProviderID: valid.ProviderID, Purpose: valid.Purpose}},
		{name: "missing owner binding", binding: Binding{ProviderID: valid.ProviderID, AccountFingerprint: valid.AccountFingerprint, Purpose: valid.Purpose}},
		{name: "trimmed owner is rejected", binding: Binding{OwnerID: " " + valid.OwnerID, ProviderID: valid.ProviderID, AccountFingerprint: valid.AccountFingerprint, Purpose: valid.Purpose}},
		{name: "control character is rejected", binding: Binding{OwnerID: valid.OwnerID, ProviderID: "google\ngmail", AccountFingerprint: valid.AccountFingerprint, Purpose: valid.Purpose}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.binding.Validate(); !errors.Is(err, ErrBindingInvalid) {
				t.Fatalf("Binding.Validate() error = %v, want ErrBindingInvalid", err)
			}
		})
	}
}
