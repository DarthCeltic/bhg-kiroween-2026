package recovery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"

	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
)

func TestInspectPortableArchiveAuthenticatesAndKeepsCandidateQuarantined(t *testing.T) {
	vaultKey := bytes.Repeat([]byte{0x51}, VaultKeyBytes)
	payload := []byte("synthetic encrypted SQLCipher snapshot")
	exported, err := BuildPortableArchive("pp-00112233445566778899aabbccddeeff", 12, vaultKey, payload)
	if err != nil {
		t.Fatalf("BuildPortableArchive(synthetic import fixture): %v", err)
	}
	defer wipe(exported.Archive)
	defer wipe(exported.RecoveryKey)

	candidate, err := InspectPortableArchive(bytes.NewReader(exported.Archive), int64(len(exported.Archive)), exported.RecoveryKey)
	if err != nil {
		t.Fatalf("InspectPortableArchive(valid synthetic archive): %v", err)
	}
	if candidate.ArchiveID != exported.ArchiveID || candidate.VaultID != "pp-00112233445566778899aabbccddeeff" ||
		candidate.Generation != 12 || candidate.State != "quarantined" || candidate.DeletionCheckpointStatus != "not-qualified" ||
		candidate.ActivationAllowed || candidate.ArchiveSHA256 != exported.ArchiveSHA256 || !bytes.Equal(candidate.EncryptedPayload, payload) || !bytes.Equal(candidate.VaultKey, vaultKey) {
		t.Fatalf("portable archive candidate = %+v; want exact authenticated metadata, encrypted payload, and quarantined state", candidate)
	}
	payloadDigest := sha256.Sum256(payload)
	if candidate.VaultPayloadSHA256 != hex.EncodeToString(payloadDigest[:]) {
		t.Fatalf("candidate payload digest = %s; want %x", candidate.VaultPayloadSHA256, payloadDigest)
	}
	serialized, err := json.Marshal(candidate)
	if err != nil {
		t.Fatalf("Marshal(portable archive metadata): %v", err)
	}
	if bytes.Contains(serialized, candidate.VaultKey) || bytes.Contains(serialized, candidate.EncryptedPayload) {
		t.Fatalf("portable archive metadata serialized key or payload bytes: %s", serialized)
	}
	keyBacking := candidate.VaultKey
	payloadBacking := candidate.EncryptedPayload
	candidate.Close()
	if candidate.State != "unavailable" || candidate.ActivationAllowed || candidate.VaultKey != nil || candidate.EncryptedPayload != nil ||
		!allZero(keyBacking) || !allZero(payloadBacking) {
		t.Fatal("Close(portable archive candidate) did not wipe sensitive buffers and make the candidate unavailable")
	}
	candidate.Close()
}

func TestInspectPortableArchiveRejectsWrongKeyTamperingAndExtraEntries(t *testing.T) {
	vaultKey := bytes.Repeat([]byte{0x33}, VaultKeyBytes)
	exported, err := BuildPortableArchive("pp-ffeeddccbbaa99887766554433221100", 4, vaultKey, []byte("synthetic encrypted SQLCipher snapshot"))
	if err != nil {
		t.Fatalf("BuildPortableArchive(synthetic inspection fixture): %v", err)
	}
	defer wipe(exported.Archive)
	defer wipe(exported.RecoveryKey)

	wrongKey := bytes.Repeat([]byte{'A'}, len(exported.RecoveryKey))
	if candidate, err := InspectPortableArchive(bytes.NewReader(exported.Archive), int64(len(exported.Archive)), wrongKey); candidate != nil || !errors.Is(err, ErrEnvelopeAuthentication) {
		if candidate != nil {
			candidate.Close()
		}
		t.Fatalf("InspectPortableArchive(wrong key) = candidate %v, error %v; want nil and ErrEnvelopeAuthentication", candidate != nil, err)
	}
	if candidate, err := InspectPortableArchive(bytes.NewReader(exported.Archive), int64(len(exported.Archive)), []byte("short")); candidate != nil || !errors.Is(err, ErrRecoveryKeyInvalid) {
		t.Fatalf("InspectPortableArchive(malformed recovery key) = candidate %v, error %v; want nil and ErrRecoveryKeyInvalid", candidate != nil, err)
	}

	parsed, err := protectedarchive.Parse(bytes.NewReader(exported.Archive), int64(len(exported.Archive)))
	if err != nil {
		t.Fatalf("Parse(synthetic archive for tamper cases): %v", err)
	}
	entries := parsed.Entries()
	parsed.Close()
	defer func() {
		for index := range entries {
			wipe(entries[index].Data)
		}
	}()

	tamperedPayload := append([]byte(nil), entries[1].Data...)
	tamperedPayload[0] ^= 0x80
	tamperedArchive, err := protectedarchive.Build([]protectedarchive.PayloadEntry{
		{Path: portableEnvelopeEntry, Data: entries[0].Data},
		{Path: portableDatabaseEntry, Data: tamperedPayload},
	})
	if err != nil {
		t.Fatalf("Build(tampered synthetic archive with valid member digest): %v", err)
	}
	defer wipe(tamperedArchive)
	if candidate, err := InspectPortableArchive(bytes.NewReader(tamperedArchive), int64(len(tamperedArchive)), exported.RecoveryKey); candidate != nil || !errors.Is(err, ErrEnvelopeBinding) {
		if candidate != nil {
			candidate.Close()
		}
		t.Fatalf("InspectPortableArchive(payload tamper) = candidate %v, error %v; want nil and ErrEnvelopeBinding", candidate != nil, err)
	}
	wipe(tamperedPayload)

	extraArchive, err := protectedarchive.Build([]protectedarchive.PayloadEntry{
		{Path: portableEnvelopeEntry, Data: entries[0].Data},
		{Path: portableDatabaseEntry, Data: entries[1].Data},
		{Path: "payload/extra.bin", Data: []byte("synthetic extra entry")},
	})
	if err != nil {
		t.Fatalf("Build(extra-entry synthetic archive): %v", err)
	}
	defer wipe(extraArchive)
	if candidate, err := InspectPortableArchive(bytes.NewReader(extraArchive), int64(len(extraArchive)), exported.RecoveryKey); candidate != nil || !errors.Is(err, ErrPortableArchiveInvalid) {
		if candidate != nil {
			candidate.Close()
		}
		t.Fatalf("InspectPortableArchive(extra entry) = candidate %v, error %v; want nil and ErrPortableArchiveInvalid", candidate != nil, err)
	}
}

func allZero(value []byte) bool {
	for _, current := range value {
		if current != 0 {
			return false
		}
	}
	return true
}
