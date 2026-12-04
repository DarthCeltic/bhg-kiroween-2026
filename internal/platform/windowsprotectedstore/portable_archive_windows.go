//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

const (
	portableArchiveVersion     = 1
	portableArchiveMagic       = "BHGPR001"
	portableArchiveKeyBytes    = 32
	portableArchiveManifestMax = 64 << 10
	portableArchiveMaxBytes    = maxLocalBackupBytes + (1 << 20)
)

var ErrPortableArchiveInvalid = errors.New("portable recovery archive is invalid or cannot be authenticated")

type portableArchiveManifest struct {
	Version           int                       `json:"version"`
	ID                string                    `json:"id"`
	CreatedAt         time.Time                 `json:"created_at"`
	VaultID           string                    `json:"vault_id"`
	SnapshotSize      int64                     `json:"snapshot_size_bytes"`
	SnapshotSHA256    string                    `json:"snapshot_sha256"`
	DatabaseKeySHA256 string                    `json:"database_key_sha256"`
	EngineVersion     string                    `json:"engine_version"`
	SchemaVersion     int                       `json:"schema_version"`
	Checkpoint        RestoreDeletionCheckpoint `json:"checkpoint"`
}

type decodedPortableArchive struct {
	Manifest    portableArchiveManifest
	Snapshot    []byte
	DatabaseKey []byte
	Metadata    privatepersonal.PortableArchiveMetadata
}

func encodePortableArchive(manifest portableArchiveManifest, snapshot, databaseKey, recoveryKey []byte) ([]byte, privatepersonal.PortableArchiveMetadata, error) {
	if err := validatePortableArchiveManifest(manifest); err != nil ||
		int64(len(snapshot)) != manifest.SnapshotSize || len(snapshot) == 0 || len(snapshot) > maxLocalBackupBytes ||
		len(databaseKey) != sqlcipher.RequiredKeyBytes || len(recoveryKey) != portableArchiveKeyBytes {
		return nil, privatepersonal.PortableArchiveMetadata{}, ErrPortableArchiveInvalid
	}
	snapshotDigest := sha256.Sum256(snapshot)
	keyDigest := sha256.Sum256(databaseKey)
	if hex.EncodeToString(snapshotDigest[:]) != manifest.SnapshotSHA256 || hex.EncodeToString(keyDigest[:]) != manifest.DatabaseKeySHA256 {
		return nil, privatepersonal.PortableArchiveMetadata{}, ErrPortableArchiveInvalid
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil || len(manifestBytes) == 0 || len(manifestBytes) > portableArchiveManifestMax {
		return nil, privatepersonal.PortableArchiveMetadata{}, errors.Join(ErrPortableArchiveInvalid, err)
	}
	if len(manifestBytes) > int(^uint32(0)) {
		return nil, privatepersonal.PortableArchiveMetadata{}, ErrPortableArchiveInvalid
	}
	plaintext := make([]byte, 4+len(manifestBytes)+len(snapshot)+len(databaseKey))
	defer wipe(plaintext)
	binary.BigEndian.PutUint32(plaintext[:4], uint32(len(manifestBytes)))
	copy(plaintext[4:], manifestBytes)
	copy(plaintext[4+len(manifestBytes):], snapshot)
	copy(plaintext[len(plaintext)-len(databaseKey):], databaseKey)

	block, err := aes.NewCipher(recoveryKey)
	if err != nil {
		return nil, privatepersonal.PortableArchiveMetadata{}, ErrPortableArchiveInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, privatepersonal.PortableArchiveMetadata{}, ErrPortableArchiveInvalid
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, privatepersonal.PortableArchiveMetadata{}, fmt.Errorf("generate portable archive nonce: %w", err)
	}
	ciphertext := aead.Seal(nil, nonce, plaintext, []byte(portableArchiveMagic))
	archive := make([]byte, 0, len(portableArchiveMagic)+len(nonce)+len(ciphertext))
	archive = append(archive, portableArchiveMagic...)
	archive = append(archive, nonce...)
	archive = append(archive, ciphertext...)
	if len(archive) > portableArchiveMaxBytes {
		wipe(archive)
		return nil, privatepersonal.PortableArchiveMetadata{}, ErrBackupInventoryLimit
	}
	archiveDigest := sha256.Sum256(archive)
	return archive, privatepersonal.PortableArchiveMetadata{
		ID:                  manifest.ID,
		CreatedAt:           manifest.CreatedAt.UTC(),
		ArchiveSizeBytes:    int64(len(archive)),
		ArchiveSHA256:       hex.EncodeToString(archiveDigest[:]),
		SnapshotSizeBytes:   manifest.SnapshotSize,
		SnapshotSHA256:      manifest.SnapshotSHA256,
		EngineVersion:       manifest.EngineVersion,
		CheckpointSequence:  manifest.Checkpoint.Sequence,
		CheckpointSHA256:    manifest.Checkpoint.SHA256,
		SourceVaultSHA256:   manifest.Checkpoint.SourceVaultSHA256,
		FreshnessStatus:     "current-at-export",
		OwnerActionRequired: true,
	}, nil
}

func generatePortableRecoveryKey() ([]byte, error) {
	key := make([]byte, portableArchiveKeyBytes)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		wipe(key)
		return nil, fmt.Errorf("generate one-time portable recovery key: %w", err)
	}
	return key, nil
}

func decodePortableArchive(archive, recoveryKey []byte) (decodedPortableArchive, error) {
	if len(archive) < len(portableArchiveMagic)+12+16 || len(archive) > portableArchiveMaxBytes ||
		len(recoveryKey) != portableArchiveKeyBytes || !bytes.Equal(archive[:len(portableArchiveMagic)], []byte(portableArchiveMagic)) {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	block, err := aes.NewCipher(recoveryKey)
	if err != nil {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	minimum := len(portableArchiveMagic) + aead.NonceSize() + aead.Overhead()
	if len(archive) < minimum {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	nonceStart := len(portableArchiveMagic)
	ciphertextStart := nonceStart + aead.NonceSize()
	plaintext, err := aead.Open(nil, archive[nonceStart:ciphertextStart], archive[ciphertextStart:], []byte(portableArchiveMagic))
	if err != nil {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	defer wipe(plaintext)
	if len(plaintext) < 4+portableArchiveKeyBytes {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	manifestLength := int(binary.BigEndian.Uint32(plaintext[:4]))
	if manifestLength < 1 || manifestLength > portableArchiveManifestMax || 4+manifestLength+portableArchiveKeyBytes > len(plaintext) {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	var manifest portableArchiveManifest
	if err := strictjson.Decode(plaintext[4:4+manifestLength], &manifest); err != nil || validatePortableArchiveManifest(manifest) != nil {
		return decodedPortableArchive{}, errors.Join(ErrPortableArchiveInvalid, err)
	}
	keyStart := len(plaintext) - portableArchiveKeyBytes
	snapshotStart := 4 + manifestLength
	if keyStart < snapshotStart || int64(keyStart-snapshotStart) != manifest.SnapshotSize {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	snapshot := append([]byte(nil), plaintext[snapshotStart:keyStart]...)
	databaseKey := append([]byte(nil), plaintext[keyStart:]...)
	snapshotDigest := sha256.Sum256(snapshot)
	databaseKeyDigest := sha256.Sum256(databaseKey)
	if hex.EncodeToString(snapshotDigest[:]) != manifest.SnapshotSHA256 || hex.EncodeToString(databaseKeyDigest[:]) != manifest.DatabaseKeySHA256 {
		wipe(snapshot)
		wipe(databaseKey)
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	archiveDigest := sha256.Sum256(archive)
	return decodedPortableArchive{
		Manifest:    manifest,
		Snapshot:    snapshot,
		DatabaseKey: databaseKey,
		Metadata: privatepersonal.PortableArchiveMetadata{
			ID: manifest.ID, CreatedAt: manifest.CreatedAt.UTC(), ArchiveSizeBytes: int64(len(archive)),
			ArchiveSHA256: hex.EncodeToString(archiveDigest[:]), SnapshotSizeBytes: manifest.SnapshotSize,
			SnapshotSHA256: manifest.SnapshotSHA256, EngineVersion: manifest.EngineVersion,
			CheckpointSequence: manifest.Checkpoint.Sequence, CheckpointSHA256: manifest.Checkpoint.SHA256,
			SourceVaultSHA256: manifest.Checkpoint.SourceVaultSHA256, FreshnessStatus: "awaiting-current-checkpoint",
			OwnerActionRequired: true,
		},
	}, nil
}

func validatePortableArchiveManifest(manifest portableArchiveManifest) error {
	checkpoint := manifest.Checkpoint
	if manifest.Version != portableArchiveVersion || !restoreBackupIDPattern.MatchString(manifest.ID) ||
		manifest.CreatedAt.IsZero() || !restoreTokenPattern.MatchString(manifest.VaultID) ||
		manifest.SnapshotSize <= 0 || manifest.SnapshotSize > maxLocalBackupBytes ||
		!isRestoreSHA256(manifest.SnapshotSHA256) || !isRestoreSHA256(manifest.DatabaseKeySHA256) ||
		!strings.HasPrefix(manifest.EngineVersion, "SQLCipher "+privatepersonal.RequiredSQLCipherVersion) || manifest.SchemaVersion < 1 ||
		checkpoint.VaultID != manifest.VaultID || checkpoint.VaultSHA256 != manifest.SnapshotSHA256 ||
		!isRestoreSHA256(checkpoint.SourceVaultSHA256) || checkpoint.Sequence == 0 ||
		!restoreTokenPattern.MatchString(checkpoint.AuthorityID) || !restoreTokenPattern.MatchString(checkpoint.CheckpointID) ||
		checkpoint.IssuedAt.IsZero() || !checkpoint.ExpiresAt.After(checkpoint.IssuedAt) ||
		checkpoint.SHA256 != RestoreDeletionCheckpointDigest(checkpoint) || !isRestoreSHA256(checkpoint.SHA256) || !validRestoreProof(checkpoint.Proof) {
		return ErrPortableArchiveInvalid
	}
	return nil
}
