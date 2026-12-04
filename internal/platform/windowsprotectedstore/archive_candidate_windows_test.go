//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/recovery"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

func TestArchiveVaultCandidatePreviewValidatesReadOnlyAndStaysQuarantined(t *testing.T) {
	ctx := context.Background()
	vaultPath, _, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()

	item, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic archive candidate marker",
			Body:  "Synthetic only; not a real private record.",
			Topic: "restore-candidate-test",
		},
	})
	if err != nil || revision != 1 || item.ID == "" {
		t.Fatalf("Create(synthetic archive source) = item=%+v revision=%d error=%v; want revision 1", item, revision, err)
	}
	databaseBytes := writeSyntheticArchiveSnapshot(t, connector, vaultPath)
	archiveBytes := mustMarshalArchiveCandidate(t, databaseBytes, archiveVaultDatabaseEntry)
	candidate := parseSyntheticArchiveBytes(t, archiveBytes)
	archiveDigest := sha256.Sum256(archiveBytes)
	databaseDigest := sha256.Sum256(databaseBytes)

	preview, err := previewArchiveVaultCandidateInQuarantine(ctx, connector, vaultPath, candidate)
	if err != nil {
		t.Fatalf("previewArchiveVaultCandidateInQuarantine(valid SQLCipher archive) error = %v, want nil", err)
	}
	if preview.ArchiveSHA256 != hex.EncodeToString(archiveDigest[:]) || preview.DatabaseSHA256 != hex.EncodeToString(databaseDigest[:]) ||
		preview.QuarantineID != hex.EncodeToString(archiveDigest[:16]) ||
		preview.DatabaseBytes != int64(len(databaseBytes)) || preview.State != "quarantined" || preview.DatabaseIntegrity != "verified-read-only" ||
		preview.SchemaVersion != 1 || preview.StoreRevision != 1 || preview.ItemCount != 1 || preview.ArchiveOriginAuthenticated ||
		preview.ContentClassification != "unverified" ||
		preview.DeletionCheckpointStatus != "not-qualified" || preview.OwnerReviewStatus != "not-approved" || preview.ActivationAllowed {
		t.Fatalf("previewArchiveVaultCandidateInQuarantine(valid SQLCipher archive) = %+v; want exact verified metadata, content provenance unverified, quarantined, and non-activating", preview)
	}
	if !strings.Contains(preview.EngineVersion, privatepersonal.RequiredSQLCipherVersion) || len(preview.Blockers) < 3 {
		t.Fatalf("archive candidate preview engine/blockers = (%q, %v); want the pinned SQLCipher version and qualification blockers", preview.EngineVersion, preview.Blockers)
	}
	quarantineDirectory := filepath.Join(vaultPath, restoreQuarantineDirectoryName)
	candidatePath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+preview.QuarantineID+".db")
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		t.Fatalf("validateRestoreQuarantineInventory(valid archive candidate) error = %v, want nil", err)
	}
	quarantinedBytes, err := os.ReadFile(candidatePath)
	if err != nil || !bytes.Equal(quarantinedBytes, databaseBytes) {
		t.Fatalf("read quarantined archive candidate = %d bytes, error %v; want the exact encrypted database snapshot", len(quarantinedBytes), err)
	}
	if bytes.Contains(quarantinedBytes, []byte("Synthetic archive candidate marker")) || bytes.Contains(quarantinedBytes, []byte("not a real private record")) {
		t.Fatal("quarantined SQLCipher archive candidate exposed synthetic database content in plaintext")
	}
	serialized, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("json.Marshal(archive candidate preview) error = %v, want nil", err)
	}
	if bytes.Contains(serialized, []byte("Synthetic archive candidate marker")) || bytes.Contains(serialized, []byte(vaultPath)) {
		t.Fatalf("marshal archive candidate preview = %s; want metadata without content or paths", serialized)
	}
	activeSnapshot, err := store.Snapshot(ctx)
	if err != nil || activeSnapshot.Revision != 1 || len(activeSnapshot.Items) != 1 || activeSnapshot.Items[0].ID != item.ID {
		t.Fatalf("active Snapshot(after archive candidate preview) = %+v, error %v; want the original active item unchanged", activeSnapshot, err)
	}
}

func TestPortableArchivePreviewAuthenticatesAndKeepsCandidateReadOnly(t *testing.T) {
	ctx := context.Background()
	vaultPath, _, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()
	item, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic portable import marker",
			Body:  "Synthetic only; this fixture is not a personal record.",
			Topic: "portable-import-test",
		},
	})
	if err != nil || revision != 1 || item.ID == "" {
		t.Fatalf("Create(synthetic portable import source) = item=%+v revision=%d error=%v; want revision 1", item, revision, err)
	}
	activeBefore, err := store.Snapshot(ctx)
	if err != nil || activeBefore.Revision != 1 || len(activeBefore.Items) != 1 {
		t.Fatalf("Snapshot(synthetic portable import source) = %+v, error %v; want one synthetic row", activeBefore, err)
	}
	databaseBytes := writeSyntheticArchiveSnapshot(t, connector, vaultPath)
	vaultKey := bytes.Repeat([]byte{0x4d}, sqlcipher.RequiredKeyBytes)
	defer wipe(vaultKey)
	exported, err := recovery.BuildPortableArchive(activeBefore.StoreID, activeBefore.Revision+1, vaultKey, databaseBytes)
	if err != nil {
		t.Fatalf("BuildPortableArchive(synthetic SQLCipher snapshot) error = %v, want nil", err)
	}
	defer wipe(exported.Archive)
	defer wipe(exported.RecoveryKey)
	candidate, err := recovery.InspectPortableArchive(bytes.NewReader(exported.Archive), int64(len(exported.Archive)), exported.RecoveryKey)
	if err != nil {
		t.Fatalf("InspectPortableArchive(synthetic portable import) error = %v, want nil", err)
	}
	defer candidate.Close()

	preview, err := previewPortableArchiveCandidateInQuarantine(ctx, vaultPath, candidate)
	if err != nil {
		t.Fatalf("previewPortableArchiveCandidateInQuarantine(synthetic archive) error = %v, want nil", err)
	}
	if preview.ArchiveID != exported.ArchiveID || preview.VaultID != activeBefore.StoreID ||
		preview.Generation != activeBefore.Revision+1 || preview.ArchiveSHA256 != exported.ArchiveSHA256 ||
		preview.VaultPayloadSHA256 != candidate.VaultPayloadSHA256 || preview.QuarantineID != exported.ArchiveID ||
		preview.State != "quarantined" || preview.DatabaseIntegrity != "verified-read-only" ||
		preview.ContentClassification != "unverified" || preview.DeletionCheckpointStatus != "not-qualified" || preview.ActivationAllowed ||
		preview.SchemaVersion != 1 || preview.StoreRevision != activeBefore.Revision || preview.ItemCount != 1 {
		t.Fatalf("portable archive preview = %+v; want authenticated synthetic metadata, read-only quarantine, and activation disabled", preview)
	}
	if !strings.Contains(preview.EngineVersion, privatepersonal.RequiredSQLCipherVersion) || len(preview.Blockers) < 4 {
		t.Fatalf("portable archive preview engine/blockers = (%q, %v); want pinned engine and open qualification blockers", preview.EngineVersion, preview.Blockers)
	}
	quarantineDirectory := filepath.Join(vaultPath, restoreQuarantineDirectoryName)
	candidatePath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+exported.ArchiveID+".db")
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		t.Fatalf("validateRestoreQuarantineInventory(portable archive candidate) error = %v, want nil", err)
	}
	quarantinedBytes, err := os.ReadFile(candidatePath)
	if err != nil || !bytes.Equal(quarantinedBytes, databaseBytes) {
		t.Fatalf("read portable candidate = %d bytes, error %v; want exact encrypted SQLCipher bytes", len(quarantinedBytes), err)
	}
	if bytes.Contains(quarantinedBytes, []byte("Synthetic portable import marker")) || bytes.Contains(quarantinedBytes, []byte("not a personal record")) {
		t.Fatal("portable quarantine candidate exposed synthetic database content in plaintext")
	}
	serialized, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("json.Marshal(portable archive preview) error = %v, want nil", err)
	}
	if bytes.Contains(serialized, candidate.VaultKey) || bytes.Contains(serialized, exported.RecoveryKey) ||
		bytes.Contains(serialized, []byte(vaultPath)) || bytes.Contains(serialized, []byte("Synthetic portable import marker")) {
		t.Fatalf("portable archive preview disclosed a key, path, or content: %s", serialized)
	}
	activeAfter, err := store.Snapshot(ctx)
	if err != nil || activeAfter.Revision != activeBefore.Revision || len(activeAfter.Items) != 1 || activeAfter.Items[0].ID != item.ID {
		t.Fatalf("active Snapshot(after portable preview) = %+v, error %v; want original active row unchanged", activeAfter, err)
	}
}

func TestArchiveVaultCandidateRejectsWrongKeyAndCiphertextTamper(t *testing.T) {
	tests := []struct {
		name        string
		makeDBBytes func(*testing.T, *sqlcipher.Connector, string) []byte
	}{
		{
			name: "wrong SQLCipher key",
			makeDBBytes: func(t *testing.T, _ *sqlcipher.Connector, _ string) []byte {
				otherDirectory := t.TempDir()
				wrongKey := bytes.Repeat([]byte{0x27}, sqlcipher.RequiredKeyBytes)
				wrongConnector, err := sqlcipher.NewConnector(filepath.Join(otherDirectory, "other.db"), wrongKey)
				wipe(wrongKey)
				if err != nil {
					t.Fatalf("NewConnector(wrong-key synthetic database) error = %v, want nil", err)
				}
				t.Cleanup(func() { _ = wrongConnector.Close() })
				database := wrongConnector.OpenDB()
				if err := database.PingContext(context.Background()); err != nil {
					_ = database.Close()
					t.Fatalf("PingContext(wrong-key synthetic database) error = %v, want nil", err)
				}
				if err := database.Close(); err != nil {
					t.Fatalf("Close(wrong-key synthetic database initializer) error = %v, want nil", err)
				}
				return writeSyntheticArchiveSnapshot(t, wrongConnector, otherDirectory)
			},
		},
		{
			name: "ciphertext tamper with matching archive digest",
			makeDBBytes: func(t *testing.T, connector *sqlcipher.Connector, vaultPath string) []byte {
				data := writeSyntheticArchiveSnapshot(t, connector, vaultPath)
				if len(data) <= 100 {
					t.Fatalf("synthetic SQLCipher snapshot size = %d; want enough bytes to alter an encrypted page", len(data))
				}
				data[100] ^= 0x40
				return data
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			vaultPath, _, connector, store := openSyntheticBackupSource(t)
			defer store.Close()
			defer connector.Close()
			databaseBytes := testCase.makeDBBytes(t, connector, vaultPath)
			candidate := parseSyntheticArchiveVaultCandidate(t, databaseBytes, archiveVaultDatabaseEntry)
			if _, err := previewArchiveVaultCandidateInQuarantine(ctx, connector, vaultPath, candidate); !errors.Is(err, ErrBackupInvalid) {
				t.Fatalf("previewArchiveVaultCandidateInQuarantine(%s) error = %v, want ErrBackupInvalid", testCase.name, err)
			}
			if err := validateRestoreQuarantineInventory(filepath.Join(vaultPath, restoreQuarantineDirectoryName)); err != nil {
				t.Fatalf("validateRestoreQuarantineInventory(rejected %s candidate) error = %v; quarantine state must remain structurally bounded", testCase.name, err)
			}
			activeSnapshot, err := store.Snapshot(ctx)
			if err != nil || activeSnapshot.Revision != 0 || len(activeSnapshot.Items) != 0 {
				t.Fatalf("active Snapshot(after rejected %s candidate) = %+v, error %v; want unchanged empty synthetic store", testCase.name, activeSnapshot, err)
			}
		})
	}
}

func TestArchiveVaultCandidateRejectsUnsafeAndUnrecognizedPayloads(t *testing.T) {
	unsafeArchive := mustMarshalArchiveCandidate(t, []byte("synthetic encrypted bytes"), "payload/../store.db")
	candidate, err := protectedarchive.Parse(bytes.NewReader(unsafeArchive), int64(len(unsafeArchive)))
	if candidate != nil || !errors.Is(err, protectedarchive.ErrUnsafePath) {
		t.Fatalf("archive.Parse(traversal member) = (%#v, %v); want nil candidate and ErrUnsafePath", candidate, err)
	}
	if candidate != nil {
		t.Fatal("archive.Parse(traversal member) returned a candidate, so it could reach the service-owned vault adapter")
	}

	otherPayload := parseSyntheticArchiveVaultCandidate(t, []byte("synthetic bytes at an unrecognized path"), "payload/state.bin")
	if _, err := archiveVaultCandidatePayload(otherPayload); !errors.Is(err, ErrBackupInvalid) {
		t.Fatalf("archiveVaultCandidatePayload(unrecognized payload role) error = %v, want ErrBackupInvalid", err)
	}
}

func TestOpenerArchiveCandidatePreviewRequiresLocalServiceIdentity(t *testing.T) {
	processUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read current test process identity: %v", err)
	}
	if processUser.User.Sid.String() == "S-1-5-19" {
		t.Skip("negative identity test requires a non-LocalService caller; positive preview requires a LocalService-hosted test with an owner-SID-bound DPAPI key")
	}

	vaultPath, _, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()
	databaseBytes := writeSyntheticArchiveSnapshot(t, connector, vaultPath)
	candidate := parseSyntheticArchiveVaultCandidate(t, databaseBytes, archiveVaultDatabaseEntry)
	dataRoot := filepath.Dir(vaultPath)
	opener := New("S-1-5-21-111111111-222222222-333333333-1001")
	if _, err := opener.PreviewArchiveVaultCandidate(context.Background(), dataRoot, candidate); !errors.Is(err, ErrWrongIdentity) {
		t.Fatalf("PreviewArchiveVaultCandidate(ordinary user) error = %v, want ErrWrongIdentity", err)
	}
	if _, err := os.Lstat(filepath.Join(vaultPath, restoreQuarantineDirectoryName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore quarantine after non-LocalService denial = %v; want no path created", err)
	}
}

func writeSyntheticArchiveSnapshot(t *testing.T, connector *sqlcipher.Connector, directory string) []byte {
	t.Helper()
	path := filepath.Join(directory, "synthetic-archive-source.db")
	if err := connector.WriteEncryptedSnapshot(context.Background(), path); err != nil {
		t.Fatalf("WriteEncryptedSnapshot(synthetic archive source) error = %v, want nil", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(synthetic archive source) error = %v, want nil", err)
	}
	return data
}

func parseSyntheticArchiveVaultCandidate(t *testing.T, data []byte, payloadPath string) *protectedarchive.Candidate {
	t.Helper()
	archiveBytes := mustMarshalArchiveCandidate(t, data, payloadPath)
	return parseSyntheticArchiveBytes(t, archiveBytes)
}

func parseSyntheticArchiveBytes(t *testing.T, archiveBytes []byte) *protectedarchive.Candidate {
	t.Helper()
	candidate, err := protectedarchive.Parse(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		t.Fatalf("archive.Parse(synthetic SQLCipher payload) error = %v, want nil", err)
	}
	return candidate
}

func mustMarshalArchiveCandidate(t *testing.T, data []byte, payloadPath string) []byte {
	t.Helper()
	databaseDigest := sha256.Sum256(data)
	manifestBytes, err := json.Marshal(protectedarchive.Manifest{
		SchemaVersion: protectedarchive.ProposedSchemaVersion,
		Entries: []protectedarchive.EntryDescriptor{{
			Path: payloadPath, Size: uint64(len(data)), SHA256: hex.EncodeToString(databaseDigest[:]),
		}},
	})
	if err != nil {
		t.Fatalf("json.Marshal(synthetic archive manifest) error = %v, want nil", err)
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	manifest, err := writer.Create(protectedarchive.ManifestName)
	if err != nil {
		t.Fatalf("zip.Create(synthetic manifest) error = %v, want nil", err)
	}
	if _, err := manifest.Write(manifestBytes); err != nil {
		t.Fatalf("write synthetic archive manifest error = %v, want nil", err)
	}
	payload, err := writer.Create(payloadPath)
	if err != nil {
		t.Fatalf("zip.Create(synthetic payload) error = %v, want nil", err)
	}
	if _, err := payload.Write(data); err != nil {
		t.Fatalf("write synthetic archive payload error = %v, want nil", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("zip.Close(synthetic archive) error = %v, want nil", err)
	}
	return output.Bytes()
}
