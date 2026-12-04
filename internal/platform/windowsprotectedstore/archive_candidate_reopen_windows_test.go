//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

// A malformed encrypted candidate must remain in quarantine across restart,
// while the live SQLCipher snapshot and its synthetic item remain unchanged.
func TestMalformedSQLCipherArchiveCandidateStaysQuarantinedAcrossReopen(t *testing.T) {
	ctx := context.Background()
	vaultPath, _, connector, store := openSyntheticBackupSource(t)
	databasePath := filepath.Join(vaultPath, databaseFileName)
	liveItem, revision, err := store.Create(ctx, 0, agentcontext.ContinuityInput{
		Kind: "note",
		ContinuityVersionInput: agentcontext.ContinuityVersionInput{
			Title: "SYNTHETIC_LIVE_STORE_MARKER",
			Body:  "Synthetic live item must survive malformed restore preview and reopen.",
			Topic: "synthetic-restore-reopen",
		},
	})
	if err != nil || revision != 1 || liveItem.ID == "" {
		t.Fatalf("Create(synthetic live item) = item=%+v revision=%d error=%v; want revision 1", liveItem, revision, err)
	}
	activeBefore, err := store.Snapshot(ctx)
	if err != nil || activeBefore.Revision != 1 || len(activeBefore.Items) != 1 || activeBefore.Items[0].ID != liveItem.ID {
		t.Fatalf("active Snapshot(before malformed candidate) = %+v, error %v; want exact live item", activeBefore, err)
	}

	databaseBytes := writeSyntheticArchiveSnapshot(t, connector, vaultPath)
	if len(databaseBytes) <= 100 {
		t.Fatalf("synthetic SQLCipher snapshot size = %d; want enough bytes to alter an encrypted page", len(databaseBytes))
	}
	databaseBytes[100] ^= 0x40
	candidate := parseSyntheticArchiveVaultCandidate(t, databaseBytes, archiveVaultDatabaseEntry)
	quarantineID := candidate.ArchiveSHA256()[:32]
	quarantineDirectory := filepath.Join(vaultPath, restoreQuarantineDirectoryName)
	stagePath := filepath.Join(quarantineDirectory, restoreStagePrefix+quarantineID+".db")
	candidatePath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+quarantineID+".db")

	if _, err := previewArchiveVaultCandidateInQuarantine(ctx, connector, vaultPath, candidate); !errors.Is(err, ErrBackupInvalid) {
		t.Fatalf("previewArchiveVaultCandidateInQuarantine(ciphertext tamper with matching archive digest) error = %v; want ErrBackupInvalid", err)
	}
	assertMalformedRestoreCandidateQuarantined(t, quarantineDirectory, stagePath, candidatePath, databaseBytes)
	activeAfterFailure, err := store.Snapshot(ctx)
	if err != nil || !reflect.DeepEqual(activeAfterFailure, activeBefore) {
		t.Fatalf("active Snapshot(after malformed preview) = %+v, error %v; want unchanged live snapshot", activeAfterFailure, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close live SQLCipher store before reopen: %v", err)
	}
	if err := connector.Close(); err != nil {
		t.Fatalf("close live SQLCipher connector before reopen: %v", err)
	}

	reopenKey := bytes.Repeat([]byte{0x4d}, sqlcipher.RequiredKeyBytes)
	defer wipe(reopenKey)
	reopenedConnector, err := sqlcipher.OpenExistingConnector(databasePath, reopenKey)
	if err != nil {
		t.Fatalf("OpenExistingConnector(live SQLCipher store after malformed preview) error = %v", err)
	}
	reopenedDB := reopenedConnector.OpenDB()
	reopenedDB.SetMaxOpenConns(1)
	reopenedDB.SetMaxIdleConns(1)
	reopenedStore, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: reopenedDB, SyntheticOnly: true})
	if err != nil {
		_ = reopenedDB.Close()
		_ = reopenedConnector.Close()
		t.Fatalf("Open(synthetic live store after malformed preview) error = %v", err)
	}
	defer func() {
		if err := reopenedStore.Close(); err != nil {
			t.Errorf("close reopened live SQLCipher store: %v", err)
		}
		if err := reopenedConnector.Close(); err != nil {
			t.Errorf("close reopened live SQLCipher connector: %v", err)
		}
	}()
	status, err := reopenedStore.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		t.Fatalf("reopened store status = %+v, error %v; want synthetic-only with real-data import disabled", status, err)
	}
	activeAfterReopen, err := reopenedStore.Snapshot(ctx)
	if err != nil || !reflect.DeepEqual(activeAfterReopen, activeBefore) {
		t.Fatalf("active Snapshot(after reopen) = %+v, error %v; want exact original live SQLCipher record", activeAfterReopen, err)
	}

	if _, err := previewArchiveVaultCandidateInQuarantine(ctx, reopenedConnector, vaultPath, candidate); !errors.Is(err, ErrBackupInvalid) {
		t.Fatalf("previewArchiveVaultCandidateInQuarantine(after reopen) error = %v; want continued ErrBackupInvalid", err)
	}
	assertMalformedRestoreCandidateQuarantined(t, quarantineDirectory, stagePath, candidatePath, databaseBytes)
	activeAfterRetry, err := reopenedStore.Snapshot(ctx)
	if err != nil || !reflect.DeepEqual(activeAfterRetry, activeAfterReopen) {
		t.Fatalf("active Snapshot(after reopened malformed-candidate retry) = %+v, error %v; want unchanged live item", activeAfterRetry, err)
	}
}

func assertMalformedRestoreCandidateQuarantined(t *testing.T, directory, stagePath, candidatePath string, wantBytes []byte) {
	t.Helper()
	if err := validateRestoreQuarantineInventory(directory); err != nil {
		t.Fatalf("validateRestoreQuarantineInventory(malformed candidate) error = %v; want structurally bounded quarantine state", err)
	}
	staged, err := os.ReadFile(stagePath)
	if err != nil || !bytes.Equal(staged, wantBytes) {
		t.Fatalf("read quarantined malformed stage = %d bytes, error %v; want exact tampered SQLCipher candidate", len(staged), err)
	}
	if _, err := os.Lstat(candidatePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("published restore candidate after integrity refusal = %v; want no published candidate", err)
	}
}
