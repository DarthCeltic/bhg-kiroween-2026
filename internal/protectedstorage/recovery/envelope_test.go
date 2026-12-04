package recovery

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestPortableRecoveryEnvelopeRoundTripsArchiveBoundVaultKey(t *testing.T) {
	t.Parallel()
	binding := testBinding()
	vaultKey := bytes.Repeat([]byte{0x5a}, VaultKeyBytes)
	encodedRandom := bytes.NewReader(bytes.Repeat([]byte{0x31}, RecoveryKeyBytes+12))

	envelope, recoveryKey, err := newEnvelope(encodedRandom, binding, vaultKey)
	if err != nil {
		t.Fatalf("NewEnvelope(valid synthetic key) error = %v, want nil", err)
	}
	encodedEnvelope, err := MarshalEnvelope(envelope)
	if err != nil {
		t.Fatalf("MarshalEnvelope(valid envelope) error = %v, want nil", err)
	}
	parsed, err := ParseEnvelope(encodedEnvelope)
	if err != nil {
		t.Fatalf("ParseEnvelope(valid envelope) error = %v, want nil", err)
	}
	got, err := OpenEnvelope(recoveryKey, parsed, binding)
	if err != nil {
		t.Fatalf("OpenEnvelope(valid key and binding) error = %v, want nil", err)
	}
	defer wipe(got)
	if !bytes.Equal(got, vaultKey) {
		t.Errorf("OpenEnvelope(valid key and binding) = %x, want %x", got, vaultKey)
	}
	if strings.Contains(string(encodedEnvelope), string(recoveryKey)) {
		t.Errorf("MarshalEnvelope(envelope) contains the plaintext recovery key %q, want no recovery-key material", recoveryKey)
	}
}

func TestPortableRecoveryKeyIsFreshForEachArchive(t *testing.T) {
	t.Parallel()
	firstBinding := testBinding()
	secondBinding := firstBinding
	secondBinding.ArchiveID = "archive-2"
	firstRandom := bytes.NewReader(bytes.Repeat([]byte{0x11}, RecoveryKeyBytes+12))
	secondRandom := bytes.NewReader(bytes.Repeat([]byte{0x22}, RecoveryKeyBytes+12))

	_, firstKey, firstErr := newEnvelope(firstRandom, firstBinding, bytes.Repeat([]byte{0x33}, VaultKeyBytes))
	_, secondKey, secondErr := newEnvelope(secondRandom, secondBinding, bytes.Repeat([]byte{0x33}, VaultKeyBytes))
	if firstErr != nil || secondErr != nil {
		t.Fatalf("NewEnvelope(two synthetic archives) errors = (%v, %v), want nil", firstErr, secondErr)
	}
	if bytes.Equal(firstKey, secondKey) {
		t.Errorf("NewEnvelope(two archives) recovery keys are equal, want a separately generated key per archive")
	}
	if len(firstKey) != 43 || len(secondKey) != 43 {
		t.Errorf("NewEnvelope(two archives) recovery-key display lengths = (%d, %d), want 43 URL-safe base64 characters", len(firstKey), len(secondKey))
	}
}

func TestOpenPortableRecoveryEnvelopeRejectsWrongKeyAndBinding(t *testing.T) {
	t.Parallel()
	binding := testBinding()
	envelope, recoveryKey, err := newEnvelope(bytes.NewReader(bytes.Repeat([]byte{0x42}, RecoveryKeyBytes+12)), binding,
		bytes.Repeat([]byte{0x24}, VaultKeyBytes))
	if err != nil {
		t.Fatalf("NewEnvelope(valid synthetic key) error = %v, want nil", err)
	}
	wrongKeyEnvelope, wrongKey, err := newEnvelope(bytes.NewReader(bytes.Repeat([]byte{0x52}, RecoveryKeyBytes+12)), testBindingWithArchive("archive-other"),
		bytes.Repeat([]byte{0x24}, VaultKeyBytes))
	if err != nil {
		t.Fatalf("NewEnvelope(wrong synthetic key) error = %v, want nil", err)
	}
	if _, err := OpenEnvelope(wrongKey, envelope, binding); !errors.Is(err, ErrEnvelopeAuthentication) {
		t.Errorf("OpenEnvelope(wrong recovery key) error = %v, want %v", err, ErrEnvelopeAuthentication)
	}
	if _, err := OpenEnvelope(recoveryKey, envelope, testBindingWithArchive("archive-other")); !errors.Is(err, ErrEnvelopeBinding) {
		t.Errorf("OpenEnvelope(changed archive binding) error = %v, want %v", err, ErrEnvelopeBinding)
	}
	if _, err := OpenEnvelope(wrongKey, wrongKeyEnvelope, binding); !errors.Is(err, ErrEnvelopeBinding) {
		t.Errorf("OpenEnvelope(envelope from another archive) error = %v, want %v", err, ErrEnvelopeBinding)
	}
}

func TestOpenPortableRecoveryEnvelopeRejectsTamperedCiphertext(t *testing.T) {
	t.Parallel()
	binding := testBinding()
	envelope, recoveryKey, err := newEnvelope(bytes.NewReader(bytes.Repeat([]byte{0x63}, RecoveryKeyBytes+12)), binding,
		bytes.Repeat([]byte{0x17}, VaultKeyBytes))
	if err != nil {
		t.Fatalf("NewEnvelope(valid synthetic key) error = %v, want nil", err)
	}
	wrapped, err := recoveryKeyEncoding.DecodeString(envelope.WrappedKey)
	if err != nil {
		t.Fatalf("decode synthetic wrapped key: %v", err)
	}
	wrapped[0] ^= 0x80
	envelope.WrappedKey = recoveryKeyEncoding.EncodeToString(wrapped)

	if _, err := OpenEnvelope(recoveryKey, envelope, binding); !errors.Is(err, ErrEnvelopeAuthentication) {
		t.Errorf("OpenEnvelope(tampered ciphertext) error = %v, want %v", err, ErrEnvelopeAuthentication)
	}
}

func TestParsePortableRecoveryEnvelopeRejectsUntrustedJSON(t *testing.T) {
	t.Parallel()
	binding := testBinding()
	envelope, _, err := newEnvelope(bytes.NewReader(bytes.Repeat([]byte{0x64}, RecoveryKeyBytes+12)), binding,
		bytes.Repeat([]byte{0x18}, VaultKeyBytes))
	if err != nil {
		t.Fatalf("NewEnvelope(valid synthetic key) error = %v, want nil", err)
	}
	valid, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("json.Marshal(valid envelope) error = %v, want nil", err)
	}
	unknownField := append(append([]byte(nil), valid[:len(valid)-1]...), []byte(`,"future":"field"}`)...)
	duplicateField := append(append([]byte(nil), valid[:len(valid)-1]...), []byte(`,"schema_version":1}`)...)
	trailingValue := append(append([]byte(nil), valid...), []byte(` {}`)...)

	for _, test := range []struct {
		name  string
		input []byte
		want  error
	}{
		{name: "unknown field", input: unknownField, want: ErrEnvelopeInvalid},
		{name: "duplicate field", input: duplicateField, want: ErrEnvelopeInvalid},
		{name: "trailing value", input: trailingValue, want: ErrEnvelopeInvalid},
		{name: "unsupported version", input: replaceSchemaVersion(t, valid, 2), want: ErrEnvelopeUnsupported},
		{name: "oversized", input: bytes.Repeat([]byte{'x'}, maxEnvelopeBytes+1), want: ErrEnvelopeInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseEnvelope(test.input)
			if !errors.Is(err, test.want) {
				t.Errorf("ParseEnvelope(%s) error = %v, want %v", test.name, err, test.want)
			}
		})
	}
}

func TestOpenPortableRecoveryEnvelopeRejectsNoncanonicalRecoveryKey(t *testing.T) {
	t.Parallel()
	binding := testBinding()
	envelope, recoveryKey, err := newEnvelope(bytes.NewReader(bytes.Repeat([]byte{0x65}, RecoveryKeyBytes+12)), binding,
		bytes.Repeat([]byte{0x19}, VaultKeyBytes))
	if err != nil {
		t.Fatalf("NewEnvelope(valid synthetic key) error = %v, want nil", err)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(string(recoveryKey))
	if err != nil {
		t.Fatalf("decode generated synthetic recovery key: %v", err)
	}
	noncanonical := base64.RawURLEncoding.EncodeToString(decoded) + "="
	if _, err := OpenEnvelope([]byte(noncanonical), envelope, binding); !errors.Is(err, ErrRecoveryKeyInvalid) {
		t.Errorf("OpenEnvelope(noncanonical key %q) error = %v, want %v", noncanonical, err, ErrRecoveryKeyInvalid)
	}
	if _, err := OpenEnvelope([]byte("short"), envelope, binding); !errors.Is(err, ErrRecoveryKeyInvalid) {
		t.Errorf("OpenEnvelope(short key) error = %v, want %v", err, ErrRecoveryKeyInvalid)
	}
}

func TestNewPortableRecoveryEnvelopeRejectsInvalidInputs(t *testing.T) {
	t.Parallel()
	validBinding := testBinding()
	for _, test := range []struct {
		name    string
		binding Binding
		key     []byte
		random  []byte
	}{
		{name: "empty archive id", binding: testBindingWithArchive(""), key: bytes.Repeat([]byte{1}, VaultKeyBytes), random: bytes.Repeat([]byte{2}, RecoveryKeyBytes+12)},
		{name: "zero generation", binding: Binding{ArchiveID: validBinding.ArchiveID, VaultID: validBinding.VaultID, VaultPayloadSHA256: validBinding.VaultPayloadSHA256}, key: bytes.Repeat([]byte{1}, VaultKeyBytes), random: bytes.Repeat([]byte{2}, RecoveryKeyBytes+12)},
		{name: "short vault key", binding: validBinding, key: bytes.Repeat([]byte{1}, VaultKeyBytes-1), random: bytes.Repeat([]byte{2}, RecoveryKeyBytes+12)},
		{name: "short random source", binding: validBinding, key: bytes.Repeat([]byte{1}, VaultKeyBytes), random: bytes.Repeat([]byte{2}, RecoveryKeyBytes)},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := newEnvelope(bytes.NewReader(test.random), test.binding, test.key); err == nil {
				t.Errorf("newEnvelope(%s) error = nil, want invalid-input failure", test.name)
			}
		})
	}
}

func testBinding() Binding {
	return Binding{ArchiveID: "archive-1", VaultID: "vault-1", Generation: 7, VaultPayloadSHA256: strings.Repeat("a", 64)}
}

func testBindingWithArchive(archiveID string) Binding {
	binding := testBinding()
	binding.ArchiveID = archiveID
	return binding
}

func replaceSchemaVersion(t *testing.T, encoded []byte, version int) []byte {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(encoded, &value); err != nil {
		t.Fatalf("json.Unmarshal(synthetic envelope) error = %v, want nil", err)
	}
	value["schema_version"] = version
	changed, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(synthetic version variant) error = %v, want nil", err)
	}
	return changed
}
