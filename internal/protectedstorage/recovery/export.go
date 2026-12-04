package recovery

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
)

const (
	portableDatabaseEntry = "payload/store.db"
	portableEnvelopeEntry = "payload/recovery-envelope.json"
)

var ErrPortablePayloadInvalid = errors.New("portable vault payload is invalid or exceeds the proposed archive limit")

// PortableArchive is a one-time export result. RecoveryKey is returned only
// to the immediate caller; callers must display it once and never persist it.
// Archive contains encrypted payload bytes plus the wrapped vault-key envelope.
type PortableArchive struct {
	ArchiveID     string
	ArchiveSHA256 string
	Archive       []byte
	RecoveryKey   []byte
}

// BuildPortableArchive assembles one bounded synthetic-candidate archive from
// an already-encrypted SQLCipher snapshot. It verifies the resulting archive
// and envelope in memory but does not write a file, retain the key, or qualify
// provenance, rollback protection, or restore activation.
func BuildPortableArchive(vaultID string, generation uint64, vaultKey, encryptedVaultPayload []byte) (PortableArchive, error) {
	if len(vaultKey) != VaultKeyBytes || len(encryptedVaultPayload) == 0 || uint64(len(encryptedVaultPayload)) > protectedarchive.MaxEntryBytes {
		return PortableArchive{}, ErrPortablePayloadInvalid
	}
	var archiveIDBytes [16]byte
	if _, err := io.ReadFull(rand.Reader, archiveIDBytes[:]); err != nil {
		return PortableArchive{}, fmt.Errorf("generate portable archive identifier: %w", err)
	}
	archiveID := hex.EncodeToString(archiveIDBytes[:])
	payloadDigest := sha256.Sum256(encryptedVaultPayload)
	binding := Binding{
		ArchiveID: archiveID, VaultID: vaultID, Generation: generation,
		VaultPayloadSHA256: hex.EncodeToString(payloadDigest[:]),
	}
	envelope, recoveryKey, err := NewEnvelope(binding, vaultKey)
	if err != nil {
		return PortableArchive{}, err
	}
	keepRecoveryKey := false
	defer func() {
		if !keepRecoveryKey {
			wipe(recoveryKey)
		}
	}()
	envelopeBytes, err := MarshalEnvelope(envelope)
	if err != nil {
		return PortableArchive{}, err
	}
	archiveBytes, err := protectedarchive.Build([]protectedarchive.PayloadEntry{
		{Path: portableDatabaseEntry, Data: encryptedVaultPayload},
		{Path: portableEnvelopeEntry, Data: envelopeBytes},
	})
	if err != nil {
		return PortableArchive{}, fmt.Errorf("build bounded portable archive: %w", err)
	}
	keepArchive := false
	defer func() {
		if !keepArchive {
			wipe(archiveBytes)
		}
	}()
	candidate, err := protectedarchive.Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return PortableArchive{}, fmt.Errorf("verify built portable archive: %w", err)
	}
	defer candidate.Close()
	entries := candidate.Entries()
	defer func() {
		for index := range entries {
			wipe(entries[index].Data)
		}
	}()
	if len(entries) != 2 || entries[0].Path != portableEnvelopeEntry || entries[1].Path != portableDatabaseEntry {
		return PortableArchive{}, protectedarchive.ErrInvalidArchive
	}
	parsedEnvelope, err := ParseEnvelope(entries[0].Data)
	if err != nil {
		return PortableArchive{}, err
	}
	openedKey, err := OpenEnvelope(recoveryKey, parsedEnvelope, binding)
	if err != nil {
		return PortableArchive{}, err
	}
	if !bytes.Equal(openedKey, vaultKey) {
		wipe(openedKey)
		wipe(recoveryKey)
		return PortableArchive{}, ErrEnvelopeAuthentication
	}
	wipe(openedKey)
	archiveDigest := sha256.Sum256(archiveBytes)
	keepRecoveryKey = true
	keepArchive = true
	return PortableArchive{
		ArchiveID: archiveID, ArchiveSHA256: hex.EncodeToString(archiveDigest[:]),
		Archive: archiveBytes, RecoveryKey: recoveryKey,
	}, nil
}
