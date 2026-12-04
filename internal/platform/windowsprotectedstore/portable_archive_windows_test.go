//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

func TestPortableArchiveRoundTripKeepsOneTimeKeyOutOfArchiveMetadata(t *testing.T) {
	manifest, snapshot, databaseKey := portableArchiveTestFixture()
	recoveryKey, err := generatePortableRecoveryKey()
	if err != nil {
		t.Fatalf("generatePortableRecoveryKey() error = %v", err)
	}
	defer wipe(recoveryKey)

	archive, metadata, err := encodePortableArchive(manifest, snapshot, databaseKey, recoveryKey)
	if err != nil {
		t.Fatalf("encodePortableArchive() error = %v", err)
	}
	if bytes.Contains(archive, recoveryKey) || bytes.Contains(archive, databaseKey) || bytes.Contains(archive, snapshot) {
		t.Fatal("portable archive contains unencrypted recovery key, database key, or snapshot bytes")
	}
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		t.Fatalf("marshal portable metadata: %v", err)
	}
	if bytes.Contains(metadataJSON, []byte("recovery_key")) || bytes.Contains(metadataJSON, recoveryKey) {
		t.Fatal("portable archive metadata contains the one-time recovery key")
	}

	decoded, err := decodePortableArchive(archive, recoveryKey)
	if err != nil {
		t.Fatalf("decodePortableArchive(round trip) error = %v", err)
	}
	defer wipe(decoded.Snapshot)
	defer wipe(decoded.DatabaseKey)
	if !bytes.Equal(decoded.Snapshot, snapshot) || !bytes.Equal(decoded.DatabaseKey, databaseKey) {
		t.Fatal("portable archive round trip changed the authenticated snapshot or database key")
	}
	if decoded.Manifest.Checkpoint.SourceVaultSHA256 != manifest.Checkpoint.SourceVaultSHA256 {
		t.Fatal("portable archive lost the checkpoint binding to its source vault digest")
	}
}

func TestPortableArchiveUsesFreshRandomKeyPerArchive(t *testing.T) {
	first, err := generatePortableRecoveryKey()
	if err != nil {
		t.Fatalf("generate first portable recovery key: %v", err)
	}
	defer wipe(first)
	second, err := generatePortableRecoveryKey()
	if err != nil {
		t.Fatalf("generate second portable recovery key: %v", err)
	}
	defer wipe(second)
	if len(first) != portableArchiveKeyBytes || len(second) != portableArchiveKeyBytes {
		t.Fatalf("generated key lengths = %d/%d, want %d bytes each", len(first), len(second), portableArchiveKeyBytes)
	}
	if bytes.Equal(first, second) {
		t.Fatal("two archive exports reused the same recovery key")
	}
}

func TestPortableArchiveDeliveryReadbackIsRepeatableAndDoesNotAdvanceCheckpoint(t *testing.T) {
	manifest, snapshot, databaseKey := portableArchiveTestFixture()
	oldCheckpoint := manifest.Checkpoint
	recoveryKey, err := generatePortableRecoveryKey()
	if err != nil {
		t.Fatalf("generatePortableRecoveryKey() error = %v", err)
	}
	defer wipe(recoveryKey)
	archive, metadata, err := encodePortableArchive(manifest, snapshot, databaseKey, recoveryKey)
	if err != nil {
		t.Fatalf("encodePortableArchive() error = %v", err)
	}
	archiveDigest := sha256.Sum256(archive)
	archiveSHA256 := hex.EncodeToString(archiveDigest[:])
	for attempt := 1; attempt <= 2; attempt++ {
		decoded, decodeErr := decodePortableArchiveDelivery(metadata.ID, archiveSHA256, archive, recoveryKey)
		if decodeErr != nil {
			t.Fatalf("decodePortableArchiveDelivery(retry %d) error = %v", attempt, decodeErr)
		}
		if decoded.Manifest.Checkpoint.Sequence != oldCheckpoint.Sequence ||
			decoded.Manifest.Checkpoint.SHA256 != oldCheckpoint.SHA256 ||
			decoded.Metadata.ArchiveSHA256 != archiveSHA256 {
			wipe(decoded.Snapshot)
			wipe(decoded.DatabaseKey)
			t.Fatalf("readback %d returned a different archive/checkpoint binding: %+v", attempt, decoded.Metadata)
		}
		wipe(decoded.Snapshot)
		wipe(decoded.DatabaseKey)
	}
	if manifest.Checkpoint != oldCheckpoint {
		t.Fatal("repeat saved-pair authentication advanced or rewrote the prior checkpoint")
	}

	wrongKey := append([]byte(nil), recoveryKey...)
	wrongKey[0] ^= 0xff
	defer wipe(wrongKey)
	if _, err := decodePortableArchiveDelivery(metadata.ID, archiveSHA256, archive, wrongKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Fatalf("decodePortableArchiveDelivery(wrong key) error = %v, want ErrPortableArchiveInvalid", err)
	}
	if _, err := decodePortableArchiveDelivery(strings.Repeat("2", 32), archiveSHA256, archive, recoveryKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Fatalf("decodePortableArchiveDelivery(wrong ID) error = %v, want ErrPortableArchiveInvalid", err)
	}
	if _, err := decodePortableArchiveDelivery(metadata.ID, strings.Repeat("a", 64), archive, recoveryKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Fatalf("decodePortableArchiveDelivery(wrong digest) error = %v, want ErrPortableArchiveInvalid", err)
	}
	if manifest.Checkpoint != oldCheckpoint {
		t.Fatal("failed saved-pair authentication changed the prior checkpoint")
	}
}

func TestPortableArchiveCheckpointAfterRestoreMustAdvanceAndBindExactDigests(t *testing.T) {
	manifest, _, _ := portableArchiveTestFixture()
	checkpoint := manifest.Checkpoint
	if err := validatePortableArchiveCheckpoint(checkpoint, checkpoint.VaultSHA256, checkpoint.SourceVaultSHA256, checkpoint.Sequence-1, true); err != nil {
		t.Fatalf("validatePortableArchiveCheckpoint(advanced exact checkpoint) error = %v; want nil", err)
	}
	tests := []struct {
		name       string
		checkpoint RestoreDeletionCheckpoint
		snapshot   string
		source     string
		prior      uint64
	}{
		{name: "same sequence does not invalidate old archives", checkpoint: checkpoint, snapshot: checkpoint.VaultSHA256, source: checkpoint.SourceVaultSHA256, prior: checkpoint.Sequence},
		{name: "wrong snapshot digest", checkpoint: checkpoint, snapshot: strings.Repeat("b", 64), source: checkpoint.SourceVaultSHA256, prior: checkpoint.Sequence - 1},
		{name: "wrong restored source digest", checkpoint: checkpoint, snapshot: checkpoint.VaultSHA256, source: strings.Repeat("c", 64), prior: checkpoint.Sequence - 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if err := validatePortableArchiveCheckpoint(testCase.checkpoint, testCase.snapshot, testCase.source, testCase.prior, true); !errors.Is(err, ErrRestoreCheckpointInvalid) {
				t.Fatalf("validatePortableArchiveCheckpoint() error = %v; want ErrRestoreCheckpointInvalid", err)
			}
		})
	}
}

func TestPortableArchiveRejectsWrongKeyTamperAndHostileBounds(t *testing.T) {
	manifest, snapshot, databaseKey := portableArchiveTestFixture()
	recoveryKey, err := generatePortableRecoveryKey()
	if err != nil {
		t.Fatalf("generatePortableRecoveryKey() error = %v", err)
	}
	defer wipe(recoveryKey)
	archive, _, err := encodePortableArchive(manifest, snapshot, databaseKey, recoveryKey)
	if err != nil {
		t.Fatalf("encodePortableArchive() error = %v", err)
	}

	wrongKey := append([]byte(nil), recoveryKey...)
	wrongKey[0] ^= 0xff
	defer wipe(wrongKey)
	if _, err := decodePortableArchive(archive, wrongKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Errorf("decodePortableArchive(wrong key) error = %v, want ErrPortableArchiveInvalid", err)
	}

	tampered := append([]byte(nil), archive...)
	tampered[len(tampered)-1] ^= 0x01
	if _, err := decodePortableArchive(tampered, recoveryKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Errorf("decodePortableArchive(tampered) error = %v, want ErrPortableArchiveInvalid", err)
	}
	if _, err := decodePortableArchive(archive[:len(archive)-1], recoveryKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Errorf("decodePortableArchive(truncated) error = %v, want ErrPortableArchiveInvalid", err)
	}
	badMagic := append([]byte(nil), archive...)
	badMagic[0] ^= 0xff
	if _, err := decodePortableArchive(badMagic, recoveryKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Errorf("decodePortableArchive(bad magic) error = %v, want ErrPortableArchiveInvalid", err)
	}

	oversize := manifest
	oversize.SnapshotSize = maxLocalBackupBytes + 1
	if _, _, err := encodePortableArchive(oversize, snapshot, databaseKey, recoveryKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Errorf("encodePortableArchive(oversize snapshot manifest) error = %v, want ErrPortableArchiveInvalid", err)
	}
	if _, err := decodePortableArchive(portableArchiveWithOversizeManifestLength(recoveryKey), recoveryKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Errorf("decodePortableArchive(oversize authenticated manifest length) error = %v, want ErrPortableArchiveInvalid", err)
	}
	if _, err := decodePortableArchive(make([]byte, portableArchiveMaxBytes+1), recoveryKey); !errors.Is(err, ErrPortableArchiveInvalid) {
		t.Errorf("decodePortableArchive(archive beyond byte limit) error = %v, want ErrPortableArchiveInvalid", err)
	}
}

func portableArchiveWithOversizeManifestLength(recoveryKey []byte) []byte {
	block, err := aes.NewCipher(recoveryKey)
	if err != nil {
		panic(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	plaintext := make([]byte, 4+portableArchiveKeyBytes)
	binary.BigEndian.PutUint32(plaintext[:4], portableArchiveManifestMax+1)
	nonce := make([]byte, aead.NonceSize())
	archive := append([]byte(nil), []byte(portableArchiveMagic)...)
	archive = append(archive, nonce...)
	archive = append(archive, aead.Seal(nil, nonce, plaintext, []byte(portableArchiveMagic))...)
	wipe(plaintext)
	return archive
}

func portableArchiveTestFixture() (portableArchiveManifest, []byte, []byte) {
	snapshot := []byte("synthetic encrypted SQLCipher snapshot bytes for portable archive tests")
	databaseKey := bytes.Repeat([]byte{0x5a}, sqlcipher.RequiredKeyBytes)
	snapshotDigest := sha256.Sum256(snapshot)
	databaseKeyDigest := sha256.Sum256(databaseKey)
	checkpoint := RestoreDeletionCheckpoint{
		AuthorityID:       "checkpoint-provider-synth-01",
		CheckpointID:      "checkpoint-synth-01",
		VaultID:           "vault-synth-01",
		VaultSHA256:       hex.EncodeToString(snapshotDigest[:]),
		SourceVaultSHA256: strings.Repeat("a", sha256.Size*2),
		Sequence:          9,
		IssuedAt:          time.Date(2026, time.November, 16, 12, 0, 0, 0, time.UTC),
		ExpiresAt:         time.Date(2026, time.November, 16, 12, 4, 0, 0, time.UTC),
		Proof:             "synthetic-checkpoint-proof",
	}
	checkpoint.SHA256 = RestoreDeletionCheckpointDigest(checkpoint)
	manifest := portableArchiveManifest{
		Version:           portableArchiveVersion,
		ID:                strings.Repeat("1", 32),
		CreatedAt:         time.Date(2026, time.November, 16, 12, 0, 0, 0, time.UTC),
		VaultID:           checkpoint.VaultID,
		SnapshotSize:      int64(len(snapshot)),
		SnapshotSHA256:    hex.EncodeToString(snapshotDigest[:]),
		DatabaseKeySHA256: hex.EncodeToString(databaseKeyDigest[:]),
		EngineVersion:     "SQLCipher " + privatepersonal.RequiredSQLCipherVersion,
		SchemaVersion:     1,
		Checkpoint:        checkpoint,
	}
	return manifest, snapshot, databaseKey
}

type portableRecoveryStatusStore struct {
	status privatepersonal.Status
	err    error
}

func (store portableRecoveryStatusStore) Status(context.Context) (privatepersonal.Status, error) {
	return store.status, store.err
}

func TestPortableRecoveryOwnerWorkflowRequiresSyntheticStoreStatus(t *testing.T) {
	workspace := &PortableRecoveryWorkspace{}
	tests := []struct {
		name   string
		status privatepersonal.Status
		err    error
		wantOK bool
	}{
		{
			name: "synthetic-only store",
			status: privatepersonal.Status{
				State: "synthetic-only-unqualified",
			},
			wantOK: true,
		},
		{
			name: "real-data state",
			status: privatepersonal.Status{
				State:                 "qualified",
				RealDataImportAllowed: true,
			},
		},
		{
			name: "locked synthetic store",
			status: privatepersonal.Status{
				State:  "synthetic-only-unqualified",
				Locked: true,
			},
		},
		{
			name: "status authority unavailable",
			status: privatepersonal.Status{
				State: "synthetic-only-unqualified",
			},
			err: errors.New("synthetic status read failure"),
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			workspace.store = portableRecoveryStatusStore{status: testCase.status, err: testCase.err}
			err := workspace.validateSyntheticStore(context.Background())
			if testCase.wantOK && err != nil {
				t.Fatalf("validateSyntheticStore() error = %v, want nil", err)
			}
			if !testCase.wantOK && err == nil {
				t.Fatal("validateSyntheticStore() error = nil, want fail-closed rejection")
			}
		})
	}
}
