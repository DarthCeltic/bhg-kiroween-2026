// Package windowscredentialstore provides a narrow current-user DPAPI wrapper
// for a SQLCipher database key. DPAPI wraps the key; it does not encrypt the
// database. Persistence, service-owned ACLs, backup recovery, and same-user
// process isolation remain separate qualification requirements.
package windowscredentialstore

import (
	"context"
	"crypto/sha256"
	"errors"
	"strconv"
	"strings"
)

const DatabaseKeyBytes = 32

var (
	ErrUnavailable     = errors.New("Windows protected key service is unavailable")
	ErrNotLocalService = errors.New("protected key operation requires the LocalService identity")
	ErrLocked          = errors.New("database key blob could not be recovered for this identity")
	ErrInvalidKey      = errors.New("database key or protected key blob is invalid")
	ErrInvalidOwnerSID = errors.New("protected key owner SID is invalid")
)

const ownerEntropyDomain = "BHG/private-personal/sqlcipher-key/v1\x00"

// Protector applies Windows DPAPI current-user scope only. It never requests
// machine scope and never persists plaintext key material.
type Protector struct{}

func New() Protector { return Protector{} }

// ProtectForOwner wraps one database key for the calling LocalService
// identity and binds the protected blob to the configured interactive owner
// SID. The caller owns persistence of the returned blob.
func (Protector) ProtectForOwner(ctx context.Context, ownerSID string, key []byte) ([]byte, error) {
	if err := validateContextAndLength(ctx, key, DatabaseKeyBytes); err != nil {
		return nil, err
	}
	entropy, err := ownerBoundEntropy(ownerSID)
	if err != nil {
		return nil, err
	}
	return protectCurrentServiceUser(key, entropy)
}

// UnprotectForOwner unwraps a LocalService DPAPI blob only for its bound
// interactive owner SID. The caller must wipe the returned key after use.
func (Protector) UnprotectForOwner(ctx context.Context, ownerSID string, blob []byte) ([]byte, error) {
	if err := validateContextAndLength(ctx, blob, 1); err != nil {
		return nil, err
	}
	entropy, err := ownerBoundEntropy(ownerSID)
	if err != nil {
		return nil, err
	}
	return unprotectCurrentServiceUser(blob, entropy)
}

func ownerBoundEntropy(ownerSID string) ([]byte, error) {
	canonical, err := canonicalOwnerSID(ownerSID)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(ownerEntropyDomain + canonical))
	return digest[:], nil
}

// canonicalOwnerSID accepts only canonical decimal SID text. The Windows
// service startup path parses the SID with Windows itself; this additional
// check keeps the key-binding input deterministic on every platform.
func canonicalOwnerSID(ownerSID string) (string, error) {
	if ownerSID == "" || len(ownerSID) > 184 || strings.TrimSpace(ownerSID) != ownerSID {
		return "", ErrInvalidOwnerSID
	}
	parts := strings.Split(ownerSID, "-")
	if len(parts) < 5 || len(parts) > 17 || parts[0] != "S" {
		return "", ErrInvalidOwnerSID
	}
	revision, err := strconv.ParseUint(parts[1], 10, 8)
	if err != nil || revision != 1 || strconv.FormatUint(revision, 10) != parts[1] {
		return "", ErrInvalidOwnerSID
	}
	authority, err := strconv.ParseUint(parts[2], 10, 48)
	if err != nil || strconv.FormatUint(authority, 10) != parts[2] {
		return "", ErrInvalidOwnerSID
	}
	if strings.Join(parts, "-") == "S-1-5-18" || strings.Join(parts, "-") == "S-1-5-19" || strings.Join(parts, "-") == "S-1-5-20" {
		return "", ErrInvalidOwnerSID
	}
	for _, part := range parts[3:] {
		value, parseErr := strconv.ParseUint(part, 10, 32)
		if parseErr != nil || strconv.FormatUint(value, 10) != part {
			return "", ErrInvalidOwnerSID
		}
	}
	return ownerSID, nil
}

func validateContextAndLength(ctx context.Context, value []byte, minimum int) error {
	if ctx == nil {
		return ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(value) < minimum || len(value) > 64<<10 {
		return ErrInvalidKey
	}
	return nil
}
