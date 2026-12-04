package recovery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
)

func TestBuildPortableArchiveBindsFreshKeyToExactEncryptedPayload(t *testing.T) {
	vaultKey := bytes.Repeat([]byte{0x5a}, VaultKeyBytes)
	payload := []byte("BHG-F13-SYNTHETIC:opaque encrypted SQLCipher bytes")
	first, err := BuildPortableArchive("pp-00112233445566778899aabbccddeeff", 8, vaultKey, payload)
	if err != nil {
		t.Fatalf("BuildPortableArchive(first synthetic archive) error = %v", err)
	}
	second, err := BuildPortableArchive("pp-00112233445566778899aabbccddeeff", 8, vaultKey, payload)
	if err != nil {
		t.Fatalf("BuildPortableArchive(second synthetic archive) error = %v", err)
	}
	if first.ArchiveID == second.ArchiveID || bytes.Equal(first.RecoveryKey, second.RecoveryKey) || bytes.Equal(first.Archive, second.Archive) {
		t.Fatal("separate archive exports reused an archive ID, recovery key, or archive bytes")
	}
	if bytes.Contains(first.Archive, first.RecoveryKey) || bytes.Contains(first.Archive, vaultKey) {
		t.Fatal("portable archive contains the plaintext recovery key or vault key")
	}
	archiveDigest := sha256.Sum256(first.Archive)
	if first.ArchiveSHA256 != hex.EncodeToString(archiveDigest[:]) {
		t.Fatalf("archive digest = %s; want %s", first.ArchiveSHA256, hex.EncodeToString(archiveDigest[:]))
	}
	candidate, err := protectedarchive.Parse(bytes.NewReader(first.Archive), int64(len(first.Archive)))
	if err != nil {
		t.Fatalf("Parse(portable archive) error = %v", err)
	}
	entries := candidate.Entries()
	if candidate.State() != protectedarchive.StateQuarantined || len(entries) != 2 ||
		entries[0].Path != portableEnvelopeEntry || entries[1].Path != portableDatabaseEntry || !bytes.Equal(entries[1].Data, payload) {
		t.Fatalf("parsed portable archive = state %q entries %+v; want encrypted payload and envelope in quarantine", candidate.State(), entries)
	}
	envelope, err := ParseEnvelope(entries[0].Data)
	if err != nil {
		t.Fatalf("ParseEnvelope(portable archive) error = %v", err)
	}
	payloadDigest := sha256.Sum256(payload)
	binding := Binding{
		ArchiveID: first.ArchiveID, VaultID: "pp-00112233445566778899aabbccddeeff", Generation: 8,
		VaultPayloadSHA256: hex.EncodeToString(payloadDigest[:]),
	}
	openedKey, err := OpenEnvelope(first.RecoveryKey, envelope, binding)
	if err != nil || !bytes.Equal(openedKey, vaultKey) {
		t.Fatalf("OpenEnvelope(export key) = key match %t, error %v; want exact synthetic vault key", bytes.Equal(openedKey, vaultKey), err)
	}
	wipe(openedKey)
}

func TestBuildPortableArchiveRejectsMissingOrOversizedPayload(t *testing.T) {
	vaultKey := bytes.Repeat([]byte{0x5a}, VaultKeyBytes)
	testCases := []struct {
		name    string
		payload []byte
	}{
		{name: "empty", payload: nil},
		{name: "over-entry-limit", payload: bytes.Repeat([]byte{'x'}, int(protectedarchive.MaxEntryBytes)+1)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if archiveResult, err := BuildPortableArchive("pp-00112233445566778899aabbccddeeff", 8, vaultKey, testCase.payload); !errors.Is(err, ErrPortablePayloadInvalid) || len(archiveResult.Archive) != 0 {
				t.Fatalf("BuildPortableArchive(%s) = %d archive bytes, %v; want empty and ErrPortablePayloadInvalid", testCase.name, len(archiveResult.Archive), err)
			}
		})
	}
}
