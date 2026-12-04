//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/recovery"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

func TestCreateAndListLocalBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	vaultPath, backupDirectory, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()

	status, err := store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("Status() = %+v, error %v; want synthetic-only and real-data-import-disabled", status, err)
	}
	verificationDB := connector.OpenDB()
	verificationDB.SetMaxOpenConns(1)
	engineVersion, verifyErr := verifyPrivatePersonalDatabase(ctx, verificationDB)
	closeErr := verificationDB.Close()
	if err := errors.Join(verifyErr, closeErr); err != nil || !strings.Contains(engineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("verifyPrivatePersonalDatabase() = %q, error %v; want the pinned SQLCipher candidate", engineVersion, err)
	}
	item, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic backup marker",
			Body:  "Synthetic only; not a real personal record.",
			Topic: "backup-test",
		},
	})
	if err != nil || revision != 1 || item.ID == "" {
		t.Fatalf("Create(synthetic note) = item=%+v revision=%d error=%v; want revision 1", item, revision, err)
	}
	storeExtensionDB := connector.OpenDB()
	if _, err := storeExtensionDB.ExecContext(ctx, "CREATE TABLE bhg_private_personal_synthetic_extension (value TEXT NOT NULL)"); err != nil {
		t.Fatalf("create recognized optional privatepersonal table: %v", err)
	}
	if err := storeExtensionDB.Close(); err != nil {
		t.Fatalf("close optional privatepersonal schema connection: %v", err)
	}

	createdAt := time.Date(2026, time.November, 4, 19, 30, 45, 123456789, time.UTC)
	const backupID = "0123456789abcdef0123456789abcdef"
	metadata, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, backupID, createdAt, maxLocalBackupBytes)
	if err != nil {
		t.Fatalf("createLocalBackupSnapshot(): %v", err)
	}
	metadata = persistSyntheticBackupReceipt(t, backupDirectory, metadata, 0, 0)
	afterBackup, err := store.Snapshot(ctx)
	if err != nil || afterBackup.Revision != 1 || afterBackup.StoreID == "" || len(afterBackup.Items) != 1 || afterBackup.Items[0].ID != item.ID {
		t.Fatalf("source Snapshot(after backup) = %+v, error %v; backup must leave source state unchanged", afterBackup, err)
	}
	if metadata.ID != backupID || !metadata.CreatedAt.Equal(createdAt) || metadata.SizeBytes <= 0 ||
		len(metadata.SHA256) != sha256.Size*2 || !strings.Contains(metadata.EngineVersion, privatepersonal.RequiredSQLCipherVersion) {
		t.Fatalf("backup metadata = %+v; want bounded identity/time/size/digest/engine metadata", metadata)
	}

	path := filepath.Join(backupDirectory, localBackupFileName(createdAt, backupID))
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read encrypted backup: %v", err)
	}
	digest := sha256.Sum256(content)
	if metadata.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("backup digest = %s, want sha256 %s", metadata.SHA256, hex.EncodeToString(digest[:]))
	}
	if bytes.Contains(content, []byte("Synthetic backup marker")) || bytes.Contains(content, []byte("not a real personal record")) {
		t.Fatal("synthetic private-store content appears in the encrypted SQLCipher backup in plaintext")
	}

	inventory, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil || !inventory.Complete || len(inventory.Backups) != 1 || inventory.Backups[0].ID != metadata.ID ||
		!inventory.Backups[0].CreatedAt.Equal(metadata.CreatedAt) || inventory.Backups[0].SizeBytes != metadata.SizeBytes ||
		inventory.Backups[0].SHA256 != metadata.SHA256 || inventory.Backups[0].EngineVersion != metadata.EngineVersion ||
		inventory.Backups[0].Receipt == nil || inventory.Backups[0].Availability != "verified" {
		t.Fatalf("readLocalBackupInventory() = %+v, error %v; want the verified backup metadata", inventory, err)
	}
	serialized, err := json.Marshal(inventory)
	if err != nil {
		t.Fatalf("marshal backup inventory: %v", err)
	}
	if bytes.Contains(serialized, []byte("Synthetic backup marker")) || bytes.Contains(serialized, []byte("not a real personal record")) ||
		bytes.Contains(serialized, []byte(filepath.Clean(vaultPath))) || bytes.Contains(serialized, []byte("account")) {
		t.Fatalf("backup inventory exposes private data or its path: %s", serialized)
	}

	readback, err := connector.OpenEncryptedSnapshot(path)
	if err != nil {
		t.Fatalf("OpenEncryptedSnapshot(readback): %v", err)
	}
	readbackDB := sql.OpenDB(readback)
	readbackDB.SetMaxOpenConns(1)
	if _, err := readbackDB.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		t.Fatalf("set readback connection query-only: %v", err)
	}
	var recoveredRevision int64
	if err := readbackDB.QueryRowContext(ctx, "SELECT revision FROM bhg_private_personal_meta WHERE singleton=1").Scan(&recoveredRevision); err != nil || recoveredRevision != 1 {
		t.Fatalf("readback revision = %d, error %v; want the exact revision 1", recoveredRevision, err)
	}
	var recoveredItemID string
	var recoveredPayload []byte
	if err := readbackDB.QueryRowContext(ctx, "SELECT item_id, payload FROM bhg_private_personal_continuity").Scan(&recoveredItemID, &recoveredPayload); err != nil ||
		recoveredItemID != item.ID || !bytes.Contains(recoveredPayload, []byte("Synthetic backup marker")) {
		t.Fatalf("readback item = %q, payload %q, error %v; want exact synthetic item", recoveredItemID, recoveredPayload, err)
	}
	if err := readbackDB.Close(); err != nil {
		t.Fatalf("close readback database: %v", err)
	}
	if err := readback.Close(); err != nil {
		t.Fatalf("close readback connector: %v", err)
	}

	if _, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, backupID, createdAt, maxLocalBackupBytes); !errors.Is(err, ErrBackupExists) {
		t.Fatalf("createLocalBackupSnapshot(existing): %v; want ErrBackupExists", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("original backup after overwrite refusal: %v", err)
	}
}

func TestSyntheticPortableExportArchiveReopensSQLCipherSnapshot(t *testing.T) {
	ctx := context.Background()
	_, backupDirectory, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()

	if _, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic portable recovery note",
			Body:  "Portable recovery fixture only; this is not a personal record.",
			Topic: "portable-recovery-test",
		},
	}); err != nil || revision != 1 {
		t.Fatalf("Create(synthetic portable recovery note) revision = %d, error %v; want revision 1", revision, err)
	}
	initial, err := store.Snapshot(ctx)
	if err != nil || !validPrivatePersonalStoreID(initial.StoreID) || initial.Revision != 1 || len(initial.Items) != 1 {
		t.Fatalf("synthetic source Snapshot() = %+v, error %v; want identified store with one synthetic item", initial, err)
	}
	const backupID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	createdAt := time.Date(2026, time.November, 19, 15, 0, 0, 0, time.UTC)
	metadata, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, backupID, createdAt, maxLocalBackupBytes)
	if err != nil {
		t.Fatalf("createLocalBackupSnapshot(synthetic portable source): %v", err)
	}
	metadata = persistSyntheticBackupReceipt(t, backupDirectory, metadata, 0, 0)
	payload, err := os.ReadFile(filepath.Join(backupDirectory, localBackupFileName(metadata.CreatedAt, metadata.ID)))
	if err != nil {
		t.Fatalf("read synthetic encrypted SQLCipher snapshot: %v", err)
	}
	defer wipe(payload)

	vaultKey := bytes.Repeat([]byte{0x4d}, sqlcipher.RequiredKeyBytes)
	defer wipe(vaultKey)
	portable, err := recovery.BuildPortableArchive(initial.StoreID, initial.Revision+1, vaultKey, payload)
	if err != nil {
		t.Fatalf("BuildPortableArchive(synthetic SQLCipher snapshot): %v", err)
	}
	defer wipe(portable.Archive)
	defer wipe(portable.RecoveryKey)
	candidate, err := protectedarchive.Parse(bytes.NewReader(portable.Archive), int64(len(portable.Archive)))
	if err != nil {
		t.Fatalf("Parse(synthetic portable archive): %v", err)
	}
	defer candidate.Close()
	if candidate.State() != protectedarchive.StateQuarantined {
		t.Fatalf("Parse(synthetic portable archive) state = %q; want quarantined candidate", candidate.State())
	}
	entries := candidate.Entries()
	defer func() {
		for index := range entries {
			wipe(entries[index].Data)
		}
	}()
	if len(entries) != 2 || entries[0].Path != "payload/recovery-envelope.json" || entries[1].Path != "payload/store.db" || !bytes.Equal(entries[1].Data, payload) {
		t.Fatalf("portable archive entry list did not contain the recovery envelope and exact encrypted snapshot")
	}
	envelope, err := recovery.ParseEnvelope(entries[0].Data)
	if err != nil {
		t.Fatalf("ParseEnvelope(synthetic portable archive): %v", err)
	}
	binding := recovery.Binding{
		ArchiveID: envelope.ArchiveID, VaultID: initial.StoreID,
		Generation: initial.Revision + 1, VaultPayloadSHA256: metadata.SHA256,
	}
	openedVaultKey, err := recovery.OpenEnvelope(portable.RecoveryKey, envelope, binding)
	keyMatches := bytes.Equal(openedVaultKey, vaultKey)
	if err != nil || !keyMatches {
		wipe(openedVaultKey)
		t.Fatalf("OpenEnvelope(synthetic portable export) matched vault key = %t, error %v; want exact key", keyMatches, err)
	}
	defer wipe(openedVaultKey)

	restoredPath := filepath.Join(t.TempDir(), "synthetic-portable-snapshot.db")
	if err := os.WriteFile(restoredPath, entries[1].Data, 0o600); err != nil {
		t.Fatalf("write extracted synthetic snapshot to isolated test path: %v", err)
	}
	reopened, err := sqlcipher.OpenExistingConnector(restoredPath, openedVaultKey)
	if err != nil {
		t.Fatalf("OpenExistingConnector(extracted portable snapshot): %v", err)
	}
	reopenedDB := sql.OpenDB(reopened)
	reopenedDB.SetMaxOpenConns(1)
	reopenedDB.SetMaxIdleConns(1)
	engineVersion, verifyErr := verifyPrivatePersonalDatabase(ctx, reopenedDB)
	var storeID string
	var revision int64
	if verifyErr == nil {
		verifyErr = reopenedDB.QueryRowContext(ctx, "SELECT store_id, revision FROM bhg_private_personal_meta WHERE singleton=1").Scan(&storeID, &revision)
	}
	closeErr := errors.Join(reopenedDB.Close(), reopened.Close())
	if err := errors.Join(verifyErr, closeErr); err != nil ||
		!strings.Contains(engineVersion, privatepersonal.RequiredSQLCipherVersion) || storeID != initial.StoreID || revision != int64(initial.Revision) {
		t.Fatalf("portable SQLCipher readback = engine %q, store %q, revision %d, error %v; want original synthetic store", engineVersion, storeID, revision, err)
	}
}

func TestLocalBackupRetentionPrunesOnlyAfterCompleteVerifiedInventory(t *testing.T) {
	ctx := context.Background()
	_, backupDirectory, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()

	base := time.Date(2026, time.November, 4, 12, 0, 0, 0, time.UTC)
	metadata := make([]LocalBackupMetadata, 0, 8)
	for index := 0; index < 8; index++ {
		id := fmt.Sprintf("%032x", index+1)
		createdAt := base.Add(time.Duration(index) * time.Hour)
		backup, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, id, createdAt, maxLocalBackupBytes)
		if err != nil {
			t.Fatalf("createLocalBackupSnapshot(synthetic backup %d) error = %v, want nil", index+1, err)
		}
		var previousBytes int64
		for _, prior := range metadata {
			previousBytes += prior.SizeBytes
		}
		backup = persistSyntheticBackupReceipt(t, backupDirectory, backup, len(metadata), previousBytes)
		metadata = append(metadata, backup)
	}

	remaining, err := enforceLocalBackupRetention(ctx, backupDirectory, connector, metadata[len(metadata)-1].ID)
	if err != nil {
		t.Fatalf("enforceLocalBackupRetention(eight verified same-day snapshots) error = %v, want nil", err)
	}
	if len(remaining) != 1 || remaining[0].ID != metadata[len(metadata)-1].ID {
		t.Fatalf("enforceLocalBackupRetention(eight verified same-day snapshots) = %+v, want only newest verified snapshot %q", remaining, metadata[len(metadata)-1].ID)
	}
	for _, backup := range metadata[:len(metadata)-1] {
		path := filepath.Join(backupDirectory, localBackupFileName(backup.CreatedAt, backup.ID))
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("enforceLocalBackupRetention(expired backup %q) stat error = %v, want os.ErrNotExist", backup.ID, err)
		}
	}
	newestPath := filepath.Join(backupDirectory, localBackupFileName(metadata[len(metadata)-1].CreatedAt, metadata[len(metadata)-1].ID))
	if _, err := os.Stat(newestPath); err != nil {
		t.Errorf("enforceLocalBackupRetention(newest verified backup) stat error = %v, want nil", err)
	}

	for index := 0; index < 3; index++ {
		id := fmt.Sprintf("%032x", index+101)
		createdAt := base.AddDate(0, 0, index+1)
		backup, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, id, createdAt, maxLocalBackupBytes)
		if err != nil {
			t.Fatalf("createLocalBackupSnapshot(pre-failure synthetic backup %d) error = %v, want nil", index+1, err)
		}
		backup = persistSyntheticBackupReceipt(t, backupDirectory, backup, 0, 0)
		_ = backup
	}
	unknownPath := filepath.Join(backupDirectory, "unexpected.synthetic")
	if err := os.WriteFile(unknownPath, []byte("synthetic unknown inventory entry"), 0o600); err != nil {
		t.Fatalf("write synthetic unknown inventory entry: %v", err)
	}
	beforeFailure, err := os.ReadDir(backupDirectory)
	if err != nil {
		t.Fatalf("ReadDir(before invalid-inventory check): %v", err)
	}
	if _, err := enforceLocalBackupRetention(ctx, backupDirectory, connector, metadata[0].ID); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("enforceLocalBackupRetention(invalid inventory) error = %v, want ErrUnsafePath", err)
	}
	afterFailure, err := os.ReadDir(backupDirectory)
	if err != nil {
		t.Fatalf("ReadDir(after invalid-inventory check): %v", err)
	}
	if len(afterFailure) != len(beforeFailure) {
		t.Errorf("enforceLocalBackupRetention(invalid inventory) entry count = %d, want unchanged count %d", len(afterFailure), len(beforeFailure))
	}
}

func TestLocalBackupStageDiscardRequiresExactDigestAndReadback(t *testing.T) {
	ctx := context.Background()
	_, backupDirectory, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()
	const backupID = "56565656565656565656565656565656"
	snapshotName := localBackupStagePrefix + backupID + ".db"
	receiptName := localBackupReceiptStage + backupID + ".json"
	snapshotBytes := []byte("synthetic incomplete SQLCipher snapshot stage")
	receiptBytes := []byte("synthetic incomplete receipt stage")
	if err := os.WriteFile(filepath.Join(backupDirectory, snapshotName), snapshotBytes, 0o600); err != nil {
		t.Fatalf("write synthetic snapshot stage: %v", err)
	}
	if err := os.WriteFile(filepath.Join(backupDirectory, receiptName), receiptBytes, 0o600); err != nil {
		t.Fatalf("write synthetic receipt stage: %v", err)
	}
	snapshotDigest := sha256.Sum256(snapshotBytes)
	receiptDigest := sha256.Sum256(receiptBytes)
	snapshotSHA256 := hex.EncodeToString(snapshotDigest[:])
	receiptSHA256 := hex.EncodeToString(receiptDigest[:])

	inventory, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil || inventory.Complete || len(inventory.PendingStages) != 1 ||
		inventory.PendingStages[0].SnapshotSHA256 != snapshotSHA256 || inventory.PendingStages[0].ReceiptSHA256 != receiptSHA256 {
		t.Fatalf("read staged backup inventory = %+v, %v; want one digest-bound pending stage", inventory, err)
	}
	if _, err := discardStagedLocalBackupArtifacts(ctx, backupDirectory, connector, backupID, strings.Repeat("0", 64), receiptSHA256); !errors.Is(err, ErrBackupInventoryIncomplete) {
		t.Fatalf("discard with changed snapshot digest = %v; want ErrBackupInventoryIncomplete", err)
	}
	for _, name := range []string{snapshotName, receiptName} {
		if _, err := os.Stat(filepath.Join(backupDirectory, name)); err != nil {
			t.Fatalf("stage artifact %q after digest mismatch = %v; both artifacts must remain", name, err)
		}
	}

	result, err := discardStagedLocalBackupArtifacts(ctx, backupDirectory, connector, backupID, snapshotSHA256, receiptSHA256)
	if err != nil || result.BackupID != backupID || !result.SnapshotRemoved || !result.ReceiptRemoved || !result.ReadbackVerified || result.RemainingStageCount != 0 {
		t.Fatalf("discard exact pending stage = %+v, %v; want both artifacts removed and verified", result, err)
	}
	after, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil || !after.Complete || len(after.PendingStages) != 0 {
		t.Fatalf("inventory after exact stage discard = %+v, %v; want complete empty inventory", after, err)
	}

	const emptyBackupID = "78787878787878787878787878787878"
	emptySnapshotName := localBackupStagePrefix + emptyBackupID + ".db"
	emptyReceiptName := localBackupReceiptStage + emptyBackupID + ".json"
	for _, name := range []string{emptySnapshotName, emptyReceiptName} {
		if err := os.WriteFile(filepath.Join(backupDirectory, name), []byte{}, 0o600); err != nil {
			t.Fatalf("write synthetic empty stage %q: %v", name, err)
		}
	}
	emptyDigest := sha256.Sum256(nil)
	emptySHA256 := hex.EncodeToString(emptyDigest[:])
	emptyInventory, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil || emptyInventory.Complete || len(emptyInventory.PendingStages) != 1 ||
		emptyInventory.PendingStages[0].SnapshotSizeBytes != 0 || emptyInventory.PendingStages[0].SnapshotSHA256 != emptySHA256 ||
		emptyInventory.PendingStages[0].ReceiptSizeBytes != 0 || emptyInventory.PendingStages[0].ReceiptSHA256 != emptySHA256 {
		t.Fatalf("read empty synthetic stages = %+v, %v; want two zero-byte stages with SHA-256 of empty content", emptyInventory, err)
	}
	emptyResult, err := discardStagedLocalBackupArtifacts(ctx, backupDirectory, connector, emptyBackupID, emptySHA256, emptySHA256)
	if err != nil || !emptyResult.SnapshotRemoved || !emptyResult.ReceiptRemoved || !emptyResult.ReadbackVerified || emptyResult.RemainingStageCount != 0 {
		t.Fatalf("discard exact empty synthetic stages = %+v, %v; want both zero-byte artifacts removed and verified", emptyResult, err)
	}
}

func TestLocalBackupRestorePreviewCopiesIntoReadOnlyQuarantine(t *testing.T) {
	ctx := context.Background()
	vaultPath, backupDirectory, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()

	item, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "Synthetic restore marker",
			Body:  "Only synthetic storage test content.",
			Topic: "restore-test",
		},
	})
	if err != nil || revision != 1 || item.ID == "" {
		t.Fatalf("Create(synthetic restore note) = item=%+v revision=%d error=%v; want revision 1", item, revision, err)
	}
	createdAt := time.Date(2026, time.November, 4, 21, 10, 0, 0, time.UTC)
	const backupID = "12121212121212121212121212121212"
	metadata, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, backupID, createdAt, maxLocalBackupBytes)
	if err != nil {
		t.Fatalf("createLocalBackupSnapshot(): %v", err)
	}
	metadata = persistSyntheticBackupReceipt(t, backupDirectory, metadata, 0, 0)
	backupPath := filepath.Join(backupDirectory, localBackupFileName(createdAt, backupID))
	quarantineDirectory := filepath.Join(vaultPath, restoreQuarantineDirectoryName)
	if err := os.Mkdir(quarantineDirectory, 0o700); err != nil {
		t.Fatalf("create synthetic restore quarantine: %v", err)
	}
	candidatePath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+backupID+".db")
	if err := copyLocalBackupToQuarantine(backupPath, candidatePath, metadata.SizeBytes); err != nil {
		t.Fatalf("copyLocalBackupToQuarantine(): %v", err)
	}
	preview, err := buildLocalRestorePreview(ctx, connector, candidatePath, metadata)
	if err != nil {
		t.Fatalf("buildLocalRestorePreview(): %v", err)
	}
	if preview.QuarantineID != backupID || preview.Backup.ID != backupID || preview.State != "quarantined" ||
		preview.DatabaseIntegrity != "verified-read-only" || preview.SchemaVersion != 1 || preview.StoreRevision != 1 ||
		preview.ItemCount != 1 || preview.DeletionCheckpointStatus != "not-qualified" || preview.ActivationAllowed ||
		preview.Restored || !preview.SyntheticOnly || len(preview.Blockers) < 3 {
		t.Fatalf("buildLocalRestorePreview() = %+v; want synthetic one-item candidate quarantined, read-only, and not activatable", preview)
	}
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		t.Fatalf("validateRestoreQuarantineInventory(normal candidate) = %v; want nil", err)
	}
	after, err := store.Snapshot(ctx)
	if err != nil || after.Revision != 1 || len(after.Items) != 1 || after.Items[0].ID != item.ID {
		t.Fatalf("active Snapshot(after preview) = %+v, error %v; preview must not alter active state", after, err)
	}
	contents, err := os.ReadFile(candidatePath)
	if err != nil {
		t.Fatalf("read synthetic encrypted quarantine candidate: %v", err)
	}
	if bytes.Contains(contents, []byte("Synthetic restore marker")) || bytes.Contains(contents, []byte("Only synthetic storage test content")) {
		t.Fatal("quarantined SQLCipher candidate contains synthetic marker in plaintext")
	}
}

func TestRestoreQuarantineRejectsUnsafeAndPartialInventory(t *testing.T) {
	directory := t.TempDir()
	if err := validateRestoreQuarantineInventory(directory); err != nil {
		t.Fatalf("validateRestoreQuarantineInventory(empty) = %v; want nil", err)
	}
	const id = "34343434343434343434343434343434"
	stagePath := filepath.Join(directory, restoreStagePrefix+id+".db")
	if err := os.WriteFile(stagePath, []byte("synthetic staged candidate"), 0o600); err != nil {
		t.Fatalf("write synthetic interrupted candidate: %v", err)
	}
	if err := validateRestoreQuarantineInventory(directory); err != nil {
		t.Fatalf("validateRestoreQuarantineInventory(one interrupted candidate) = %v; want the isolated incomplete state to remain inspectable", err)
	}
	finalPath := filepath.Join(directory, restoreCandidatePrefix+id+".db")
	if err := os.WriteFile(finalPath, []byte("synthetic duplicate candidate"), 0o600); err != nil {
		t.Fatalf("write synthetic duplicate published candidate: %v", err)
	}
	if err := validateRestoreQuarantineInventory(directory); !errors.Is(err, ErrPartialState) {
		t.Fatalf("validateRestoreQuarantineInventory(staged and published duplicate) = %v; want ErrPartialState", err)
	}
	if err := os.Remove(stagePath); err != nil {
		t.Fatalf("remove synthetic staged candidate: %v", err)
	}
	if err := os.Remove(finalPath); err != nil {
		t.Fatalf("remove synthetic published candidate: %v", err)
	}
	if err := os.WriteFile(filepath.Join(directory, "unexpected.bin"), []byte("synthetic"), 0o600); err != nil {
		t.Fatalf("write unknown quarantine entry: %v", err)
	}
	if err := validateRestoreQuarantineInventory(directory); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("validateRestoreQuarantineInventory(unknown entry) = %v; want ErrUnsafePath", err)
	}
}

func TestLocalBackupRejectsWrongKeyCorruptionAndUnknownFiles(t *testing.T) {
	ctx := context.Background()
	_, backupDirectory, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()
	createdAt := time.Date(2026, time.November, 4, 20, 0, 0, 0, time.UTC)
	const backupID = "abcdef0123456789abcdef0123456789"
	metadata, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, backupID, createdAt, maxLocalBackupBytes)
	if err != nil {
		t.Fatalf("createLocalBackupSnapshot(): %v", err)
	}
	_ = persistSyntheticBackupReceipt(t, backupDirectory, metadata, 0, 0)
	path := filepath.Join(backupDirectory, localBackupFileName(createdAt, backupID))

	wrongKey := bytes.Repeat([]byte{0x71}, sqlcipher.RequiredKeyBytes)
	wrongConnector, err := sqlcipher.OpenExistingConnector(filepath.Join(filepath.Dir(backupDirectory), databaseFileName), wrongKey)
	wipe(wrongKey)
	if err != nil {
		t.Fatalf("OpenExistingConnector(wrong source key): %v", err)
	}
	wrongInventory, err := readLocalBackupInventory(ctx, backupDirectory, wrongConnector)
	if err != nil || wrongInventory.Complete || wrongInventory.UnavailableCount != 1 {
		t.Fatalf("readLocalBackupInventory(wrong key) = %+v, %v; want one unavailable row", wrongInventory, err)
	}
	if err := wrongConnector.Close(); err != nil {
		t.Fatalf("close wrong-key connector: %v", err)
	}

	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open backup for synthetic ciphertext tamper: %v", err)
	}
	info, err := file.Stat()
	if err != nil || info.Size() < 2 {
		t.Fatalf("stat encrypted backup: info=%+v error=%v", info, err)
	}
	var original [1]byte
	if _, err := file.ReadAt(original[:], info.Size()/2); err != nil {
		t.Fatalf("read synthetic ciphertext byte: %v", err)
	}
	changed := []byte{original[0] ^ 0x80}
	if _, err := file.WriteAt(changed, info.Size()/2); err != nil {
		t.Fatalf("tamper synthetic ciphertext byte: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close tampered backup: %v", err)
	}
	corruptInventory, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil || corruptInventory.Complete || corruptInventory.UnavailableCount != 1 {
		t.Fatalf("readLocalBackupInventory(corrupt backup) = %+v, %v; want one unavailable row", corruptInventory, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove tampered fixture before unknown-entry check: %v", err)
	}
	missingMediaInventory, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil || missingMediaInventory.Complete || missingMediaInventory.UnavailableCount != 1 ||
		missingMediaInventory.Issue != "backup_media_missing" || len(missingMediaInventory.Backups) != 1 ||
		missingMediaInventory.Backups[0].Availability != "unavailable" ||
		missingMediaInventory.Backups[0].AvailabilityReason != "backup_media_missing" ||
		missingMediaInventory.Retention.CanCreate {
		t.Fatalf("readLocalBackupInventory(missing snapshot media) = %+v, %v; want one explicit unavailable item and creation blocked", missingMediaInventory, err)
	}

	if err := os.WriteFile(filepath.Join(backupDirectory, "unexpected.bin"), []byte("synthetic"), 0o600); err != nil {
		t.Fatalf("write unknown synthetic inventory entry: %v", err)
	}
	if _, err := readLocalBackupInventory(ctx, backupDirectory, connector); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("readLocalBackupInventory(unknown file) = %v; want ErrUnsafePath", err)
	}
}

func TestLocalBackupInventoryRejectsReparseAndHardlinkedFiles(t *testing.T) {
	ctx := context.Background()
	_, backupDirectory, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()

	validTime := time.Date(2026, time.November, 4, 20, 15, 0, 0, time.UTC)
	validID := "11111111111111111111111111111111"
	if _, err := createLocalBackupSnapshot(ctx, connector, backupDirectory, validID, validTime, maxLocalBackupBytes); err != nil {
		t.Fatalf("createLocalBackupSnapshot(): %v", err)
	}
	validMetadata, err := inspectLocalBackupFile(ctx, backupDirectory, localBackupFileName(validTime, validID), connector)
	if err != nil {
		t.Fatalf("inspect synthetic backup for receipt: %v", err)
	}
	_ = persistSyntheticBackupReceipt(t, backupDirectory, validMetadata, 0, 0)
	validPath := filepath.Join(backupDirectory, localBackupFileName(validTime, validID))
	hardLinkID := "33333333333333333333333333333333"
	hardLinkPath := filepath.Join(backupDirectory, localBackupFileName(validTime.Add(time.Second), hardLinkID))
	if err := os.Link(validPath, hardLinkPath); err == nil {
		if _, err := readLocalBackupInventory(ctx, backupDirectory, connector); !errors.Is(err, ErrUnsafePath) {
			t.Fatalf("readLocalBackupInventory(hard-linked file) = %v; want ErrUnsafePath", err)
		}
		if err := os.Remove(hardLinkPath); err != nil {
			t.Fatalf("remove synthetic hard link: %v", err)
		}
	} else {
		t.Logf("hard-link creation unavailable in this test account: %v", err)
	}

	linkID := "22222222222222222222222222222222"
	linkPath := filepath.Join(backupDirectory, localBackupFileName(validTime.Add(time.Second), linkID))
	if err := os.Symlink(validPath, linkPath); err != nil {
		t.Skipf("symlink creation is unavailable in this test account: %v", err)
	}
	if _, err := readLocalBackupInventory(ctx, backupDirectory, connector); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("readLocalBackupInventory(reparse file) = %v; want ErrUnsafePath", err)
	}
	if err := os.Remove(linkPath); err != nil {
		t.Fatalf("remove synthetic reparse entry: %v", err)
	}
}

func TestLocalBackupInventoryRejectsBoundOverflow(t *testing.T) {
	ctx := context.Background()
	_, backupDirectory, connector, store := openSyntheticBackupSource(t)
	defer store.Close()
	defer connector.Close()
	validTime := time.Date(2026, time.November, 4, 20, 15, 0, 0, time.UTC)
	for index := 0; index <= maxLocalBackupCount; index++ {
		id := fmt.Sprintf("%032x", index+1)
		createdAt := validTime.Add(time.Duration(index) * time.Second)
		if err := os.WriteFile(filepath.Join(backupDirectory, localBackupFileName(createdAt, id)), []byte("x"), 0o600); err != nil {
			t.Fatalf("write bounded inventory fixture %d: %v", index, err)
		}
	}
	if _, err := readLocalBackupInventory(ctx, backupDirectory, connector); !errors.Is(err, ErrBackupInventoryLimit) {
		t.Fatalf("readLocalBackupInventory(over limit) = %v; want ErrBackupInventoryLimit", err)
	}
}

func TestVaultAllowsOnlyNormalBackupDirectory(t *testing.T) {
	vaultPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(vaultPath, databaseFileName), []byte("synthetic encrypted database"), 0o600); err != nil {
		t.Fatalf("write synthetic database fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(vaultPath, keyFileName), []byte("synthetic wrapped key"), 0o600); err != nil {
		t.Fatalf("write synthetic key fixture: %v", err)
	}
	if err := os.Mkdir(filepath.Join(vaultPath, backupDirectoryName), 0o700); err != nil {
		t.Fatalf("create normal backup directory: %v", err)
	}
	if err := validateVaultDirectoryContents(vaultPath, true); err != nil {
		t.Fatalf("validateVaultDirectoryContents(normal backup directory) = %v; want nil", err)
	}
	if err := os.Mkdir(filepath.Join(vaultPath, restoreQuarantineDirectoryName), 0o700); err != nil {
		t.Fatalf("create normal restore quarantine directory: %v", err)
	}
	if err := validateVaultDirectoryContents(vaultPath, true); err != nil {
		t.Fatalf("validateVaultDirectoryContents(normal restore quarantine) = %v; want nil", err)
	}
	if err := os.WriteFile(filepath.Join(vaultPath, "unexpected.bin"), []byte("synthetic"), 0o600); err != nil {
		t.Fatalf("write unexpected vault entry: %v", err)
	}
	if err := validateVaultDirectoryContents(vaultPath, true); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("validateVaultDirectoryContents(unexpected entry) = %v; want ErrUnsafePath", err)
	}
}

func TestVaultRejectsReparseBackupDirectory(t *testing.T) {
	vaultPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(vaultPath, databaseFileName), []byte("synthetic encrypted database"), 0o600); err != nil {
		t.Fatalf("write synthetic database fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(vaultPath, keyFileName), []byte("synthetic wrapped key"), 0o600); err != nil {
		t.Fatalf("write synthetic key fixture: %v", err)
	}
	backupTarget := t.TempDir()
	if err := os.Symlink(backupTarget, filepath.Join(vaultPath, backupDirectoryName)); err != nil {
		t.Skipf("symlink creation is unavailable in this test account: %v", err)
	}
	if err := validateVaultDirectoryContents(vaultPath, true); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("validateVaultDirectoryContents(reparse backup directory) = %v; want ErrUnsafePath", err)
	}
}

func TestBackupAPIsRejectNonLocalServiceWithoutCreatingPaths(t *testing.T) {
	processUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read test process identity: %v", err)
	}
	if processUser.User.Sid.String() == "S-1-5-19" {
		t.Skip("LocalService acceptance is exercised by the dedicated service-hosted test")
	}
	root := filepath.Join(t.TempDir(), "not-created")
	opener := New("S-1-5-21-111111111-222222222-333333333-1001")
	if _, err := opener.CreateLocalBackup(context.Background(), root); !errors.Is(err, ErrWrongIdentity) {
		t.Fatalf("CreateLocalBackup(ordinary process) = %v; want ErrWrongIdentity", err)
	}
	if _, err := opener.ListLocalBackups(context.Background(), root); !errors.Is(err, ErrWrongIdentity) {
		t.Fatalf("ListLocalBackups(ordinary process) = %v; want ErrWrongIdentity", err)
	}
	if _, err := opener.PreviewLocalBackupRestore(context.Background(), root, "12121212121212121212121212121212"); !errors.Is(err, ErrWrongIdentity) {
		t.Fatalf("PreviewLocalBackupRestore(ordinary process) = %v; want ErrWrongIdentity", err)
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup root after identity denial = %v; want absent", err)
	}
}

func openSyntheticBackupSource(t *testing.T) (string, string, *sqlcipher.Connector, privatepersonal.Store) {
	t.Helper()
	root := t.TempDir()
	vaultPath := filepath.Join(root, vaultDirectoryName)
	if err := os.Mkdir(vaultPath, 0o700); err != nil {
		t.Fatalf("create synthetic vault: %v", err)
	}
	backupDirectory := filepath.Join(vaultPath, backupDirectoryName)
	if err := os.Mkdir(backupDirectory, 0o700); err != nil {
		t.Fatalf("create synthetic backup directory: %v", err)
	}
	key := bytes.Repeat([]byte{0x4d}, sqlcipher.RequiredKeyBytes)
	connector, err := sqlcipher.NewConnector(filepath.Join(vaultPath, databaseFileName), key)
	wipe(key)
	if err != nil {
		t.Fatalf("NewConnector(synthetic source): %v", err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(context.Background(), privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		_ = database.Close()
		_ = connector.Close()
		t.Fatalf("Open(synthetic-only privatepersonal source): %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
		_ = connector.Close()
	})
	return vaultPath, backupDirectory, connector, store
}

func persistSyntheticBackupReceipt(
	t *testing.T,
	directory string,
	metadata LocalBackupMetadata,
	priorCount int,
	priorBytes int64,
) LocalBackupMetadata {
	t.Helper()
	receipt := makeLocalBackupReceipt(metadata, "verified", "", priorCount, priorBytes, metadata.CreatedAt.Add(time.Second))
	if err := writeLocalBackupReceipt(directory, receipt); err != nil {
		t.Fatalf("write synthetic backup receipt: %v", err)
	}
	readback, err := readLocalBackupReceipt(directory, localBackupReceiptPrefix+metadata.ID+".json")
	if err != nil || readback.ReceiptID != receipt.ReceiptID {
		t.Fatalf("read synthetic backup receipt = %+v, %v; want exact verified receipt", readback, err)
	}
	metadata.Availability = "verified"
	metadata.Receipt = &readback
	return metadata
}
