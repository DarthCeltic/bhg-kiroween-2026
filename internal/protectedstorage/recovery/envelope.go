// Package recovery implements the versioned, authenticated key envelope used
// for owner-managed portable archives. It does not persist recovery keys or
// decide whether an archive is fresh enough to activate.
package recovery

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	EnvelopeSchemaVersion = 1
	RecoveryKeyBytes      = 32
	VaultKeyBytes         = 32
	maxEnvelopeBytes      = 2048
	recoveryKeyDomain     = "BHG portable vault key envelope v1"
)

var (
	ErrRecoveryKeyInvalid     = errors.New("portable recovery key is invalid")
	ErrEnvelopeInvalid        = errors.New("portable recovery envelope is invalid")
	ErrEnvelopeUnsupported    = errors.New("portable recovery envelope version is unsupported")
	ErrEnvelopeBinding        = errors.New("portable recovery envelope does not match the selected archive")
	ErrEnvelopeAuthentication = errors.New("portable recovery key could not authenticate the envelope")
	recoveryTokenPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	recoveryDigestPattern     = regexp.MustCompile(`^[a-f0-9]{64}$`)
	recoveryKeyEncoding       = base64.RawURLEncoding.Strict()
)

// Binding contains only non-sensitive archive identity and integrity fields.
// The encrypted payload digest binds the key envelope to the vault bytes before
// the envelope is assembled into the archive.
type Binding struct {
	ArchiveID          string
	VaultID            string
	Generation         uint64
	VaultPayloadSHA256 string
}

// Envelope wraps one 256-bit vault key to one fresh, owner-held recovery key.
// RecoveryKey is deliberately absent: callers must display it once and never
// persist it in BHG or beside the archive.
type Envelope struct {
	SchemaVersion      int    `json:"schema_version"`
	ArchiveID          string `json:"archive_id"`
	VaultID            string `json:"vault_id"`
	Generation         uint64 `json:"generation"`
	VaultPayloadSHA256 string `json:"vault_payload_sha256"`
	Nonce              string `json:"nonce"`
	WrappedKey         string `json:"wrapped_key"`
}

type envelopeAAD struct {
	Domain             string `json:"domain"`
	SchemaVersion      int    `json:"schema_version"`
	ArchiveID          string `json:"archive_id"`
	VaultID            string `json:"vault_id"`
	Generation         uint64 `json:"generation"`
	VaultPayloadSHA256 string `json:"vault_payload_sha256"`
}

// NewEnvelope creates a fresh random recovery key for one archive and returns
// only its display form plus the encrypted envelope. The returned key is never
// written by this package. Callers must expose it once, require acknowledgement,
// and avoid keeping it in logs, settings, backups, or normal application state.
func NewEnvelope(binding Binding, vaultKey []byte) (Envelope, []byte, error) {
	return newEnvelope(rand.Reader, binding, vaultKey)
}

func newEnvelope(randomSource io.Reader, binding Binding, vaultKey []byte) (Envelope, []byte, error) {
	if randomSource == nil {
		return Envelope{}, nil, ErrRecoveryKeyInvalid
	}
	if err := validateBinding(binding); err != nil {
		return Envelope{}, nil, err
	}
	if len(vaultKey) != VaultKeyBytes {
		return Envelope{}, nil, ErrEnvelopeInvalid
	}

	recoveryKey := make([]byte, RecoveryKeyBytes)
	if _, err := io.ReadFull(randomSource, recoveryKey); err != nil {
		wipe(recoveryKey)
		return Envelope{}, nil, fmt.Errorf("generate portable recovery key: %w", err)
	}
	displayKey := make([]byte, recoveryKeyEncoding.EncodedLen(len(recoveryKey)))
	recoveryKeyEncoding.Encode(displayKey, recoveryKey)
	defer wipe(recoveryKey)

	block, err := aes.NewCipher(recoveryKey)
	if err != nil {
		wipe(displayKey)
		return Envelope{}, nil, fmt.Errorf("initialize portable recovery envelope: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		wipe(displayKey)
		return Envelope{}, nil, fmt.Errorf("initialize portable recovery authentication: %w", err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(randomSource, nonce); err != nil {
		wipe(displayKey)
		return Envelope{}, nil, fmt.Errorf("generate portable recovery nonce: %w", err)
	}
	associatedData, err := canonicalAAD(binding)
	if err != nil {
		wipe(displayKey)
		return Envelope{}, nil, err
	}
	wrapped := aead.Seal(nil, nonce, vaultKey, associatedData)
	return Envelope{
		SchemaVersion:      EnvelopeSchemaVersion,
		ArchiveID:          binding.ArchiveID,
		VaultID:            binding.VaultID,
		Generation:         binding.Generation,
		VaultPayloadSHA256: binding.VaultPayloadSHA256,
		Nonce:              recoveryKeyEncoding.EncodeToString(nonce),
		WrappedKey:         recoveryKeyEncoding.EncodeToString(wrapped),
	}, displayKey, nil
}

// OpenEnvelope authenticates the exact archive binding before returning the
// vault key. A wrong key, changed ciphertext, or changed binding fails closed.
func OpenEnvelope(displayKey []byte, envelope Envelope, expected Binding) ([]byte, error) {
	if err := validateBinding(expected); err != nil {
		return nil, err
	}
	if err := validateEnvelope(envelope); err != nil {
		return nil, err
	}
	if envelope.ArchiveID != expected.ArchiveID || envelope.VaultID != expected.VaultID ||
		envelope.Generation != expected.Generation || envelope.VaultPayloadSHA256 != expected.VaultPayloadSHA256 {
		return nil, ErrEnvelopeBinding
	}
	if len(displayKey) != recoveryKeyEncoding.EncodedLen(RecoveryKeyBytes) {
		return nil, ErrRecoveryKeyInvalid
	}
	recoveryKey := make([]byte, RecoveryKeyBytes)
	decoded, err := recoveryKeyEncoding.Decode(recoveryKey, displayKey)
	canonical := make([]byte, recoveryKeyEncoding.EncodedLen(RecoveryKeyBytes))
	if err != nil || decoded != RecoveryKeyBytes {
		wipe(recoveryKey)
		return nil, ErrRecoveryKeyInvalid
	}
	recoveryKeyEncoding.Encode(canonical, recoveryKey)
	if !bytes.Equal(canonical, displayKey) {
		wipe(canonical)
		wipe(recoveryKey)
		return nil, ErrRecoveryKeyInvalid
	}
	wipe(canonical)
	defer wipe(recoveryKey)

	nonce, err := recoveryKeyEncoding.DecodeString(envelope.Nonce)
	if err != nil {
		return nil, ErrEnvelopeInvalid
	}
	wrapped, err := recoveryKeyEncoding.DecodeString(envelope.WrappedKey)
	if err != nil {
		return nil, ErrEnvelopeInvalid
	}
	block, err := aes.NewCipher(recoveryKey)
	if err != nil {
		return nil, ErrRecoveryKeyInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil || len(nonce) != aead.NonceSize() || len(wrapped) != VaultKeyBytes+aead.Overhead() {
		return nil, ErrEnvelopeInvalid
	}
	associatedData, err := canonicalAAD(expected)
	if err != nil {
		return nil, err
	}
	vaultKey, err := aead.Open(nil, nonce, wrapped, associatedData)
	if err != nil {
		return nil, ErrEnvelopeAuthentication
	}
	return vaultKey, nil
}

// MarshalEnvelope returns the small strict JSON representation for storage in
// the archive. It contains no plaintext recovery key or personal metadata.
func MarshalEnvelope(envelope Envelope) ([]byte, error) {
	if err := validateEnvelope(envelope); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(envelope)
	if err != nil || len(encoded) > maxEnvelopeBytes {
		return nil, ErrEnvelopeInvalid
	}
	return encoded, nil
}

// ParseEnvelope rejects duplicate and unknown fields, trailing values, invalid
// encodings, and unsupported versions before any key operation occurs.
func ParseEnvelope(encoded []byte) (Envelope, error) {
	if len(encoded) == 0 || len(encoded) > maxEnvelopeBytes {
		return Envelope{}, ErrEnvelopeInvalid
	}
	var envelope Envelope
	if err := strictjson.Decode(encoded, &envelope); err != nil {
		return Envelope{}, fmt.Errorf("decode portable recovery envelope: %w", ErrEnvelopeInvalid)
	}
	if envelope.SchemaVersion != EnvelopeSchemaVersion {
		return Envelope{}, ErrEnvelopeUnsupported
	}
	if err := validateEnvelope(envelope); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}

func validateEnvelope(envelope Envelope) error {
	if envelope.SchemaVersion != EnvelopeSchemaVersion {
		return ErrEnvelopeUnsupported
	}
	binding := Binding{
		ArchiveID: envelope.ArchiveID, VaultID: envelope.VaultID,
		Generation: envelope.Generation, VaultPayloadSHA256: envelope.VaultPayloadSHA256,
	}
	if err := validateBinding(binding); err != nil {
		return ErrEnvelopeInvalid
	}
	if len(envelope.Nonce) != 16 || len(envelope.WrappedKey) != 64 {
		return ErrEnvelopeInvalid
	}
	nonce, nonceErr := recoveryKeyEncoding.DecodeString(envelope.Nonce)
	wrapped, wrappedErr := recoveryKeyEncoding.DecodeString(envelope.WrappedKey)
	if nonceErr != nil || wrappedErr != nil || len(nonce) != 12 || len(wrapped) != VaultKeyBytes+16 ||
		recoveryKeyEncoding.EncodeToString(nonce) != envelope.Nonce || recoveryKeyEncoding.EncodeToString(wrapped) != envelope.WrappedKey {
		return ErrEnvelopeInvalid
	}
	return nil
}

func validateBinding(binding Binding) error {
	if !recoveryTokenPattern.MatchString(binding.ArchiveID) || !recoveryTokenPattern.MatchString(binding.VaultID) ||
		binding.Generation == 0 || !recoveryDigestPattern.MatchString(binding.VaultPayloadSHA256) {
		return ErrEnvelopeBinding
	}
	return nil
}

func canonicalAAD(binding Binding) ([]byte, error) {
	encoded, err := json.Marshal(envelopeAAD{
		Domain: recoveryKeyDomain, SchemaVersion: EnvelopeSchemaVersion,
		ArchiveID: binding.ArchiveID, VaultID: binding.VaultID,
		Generation: binding.Generation, VaultPayloadSHA256: binding.VaultPayloadSHA256,
	})
	if err != nil {
		return nil, fmt.Errorf("encode portable recovery binding: %w", err)
	}
	return encoded, nil
}

func wipe(value []byte) {
	for index := range value {
		value[index] = 0
	}
	runtime.KeepAlive(value)
}
