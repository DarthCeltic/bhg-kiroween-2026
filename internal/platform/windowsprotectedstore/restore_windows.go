//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

const (
	maxRestoreCandidates = 32
	maxRestoreItems      = 1_000_000
)

var ErrBackupNotFound = privatepersonal.ErrManagedLocalBackupNotFound

// PreviewLocalBackupRestore copies one verified service-managed backup into a
// separate quarantine directory and reopens it read-only. Activation is
// intentionally unavailable until deletion-checkpoint and crash-safe swap
// authorities are qualified.
func (opener *Opener) PreviewLocalBackupRestore(ctx context.Context, dataRoot, backupID string) (preview privatepersonal.LocalRestorePreview, resultErr error) {
	if !validLocalBackupID(backupID) {
		return privatepersonal.LocalRestorePreview{}, ErrBackupNotFound
	}
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	releaseJournalLease, journal, err := acquireProtectedVaultSharedLease(ctx, dataRoot)
	if err != nil {
		return privatepersonal.LocalRestorePreview{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, releaseJournalLease()) }()

	connector, vaultPath, err := opener.openVaultForBackup(ctx, dataRoot, journal)
	if err != nil {
		return privatepersonal.LocalRestorePreview{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, connector.Close()) }()

	backupDirectory, exists, err := localBackupDirectory(vaultPath, false)
	if err != nil {
		return privatepersonal.LocalRestorePreview{}, err
	}
	if !exists {
		return privatepersonal.LocalRestorePreview{}, ErrBackupNotFound
	}
	inventory, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil {
		return privatepersonal.LocalRestorePreview{}, err
	}
	var selected *privatepersonal.ManagedLocalBackup
	for index := range inventory.Backups {
		if inventory.Backups[index].ID == backupID {
			copy := inventory.Backups[index]
			selected = &copy
			break
		}
	}
	if selected == nil {
		return privatepersonal.LocalRestorePreview{}, ErrBackupNotFound
	}
	if !inventory.Complete || selected.Availability != "verified" || selected.Receipt == nil || selected.Receipt.Status != "verified" {
		return privatepersonal.LocalRestorePreview{}, ErrBackupInventoryIncomplete
	}
	if len(inventory.Backups) > maxRestoreCandidates {
		return privatepersonal.LocalRestorePreview{}, ErrBackupInventoryLimit
	}

	quarantineDirectory := filepath.Join(vaultPath, restoreQuarantineDirectoryName)
	if _, err := os.Lstat(quarantineDirectory); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(quarantineDirectory, 0o700); err != nil {
			return privatepersonal.LocalRestorePreview{}, fmt.Errorf("create protected restore quarantine: %w", err)
		}
	} else if err != nil {
		return privatepersonal.LocalRestorePreview{}, fmt.Errorf("inspect protected restore quarantine: %w", err)
	}
	if err := ensureNormalDirectory(quarantineDirectory); err != nil {
		return privatepersonal.LocalRestorePreview{}, err
	}
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		return privatepersonal.LocalRestorePreview{}, err
	}

	backupPath := filepath.Join(backupDirectory, localBackupFileName(selected.CreatedAt, selected.ID))
	candidatePath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+selected.ID+".db")
	stagePath := filepath.Join(quarantineDirectory, restoreStagePrefix+selected.ID+".db")
	if filepath.Dir(candidatePath) != quarantineDirectory || filepath.Dir(stagePath) != quarantineDirectory {
		return privatepersonal.LocalRestorePreview{}, ErrUnsafePath
	}
	if _, err := os.Lstat(candidatePath); err == nil {
		return buildLocalRestorePreview(ctx, connector, candidatePath, *selected)
	} else if !errors.Is(err, os.ErrNotExist) {
		return privatepersonal.LocalRestorePreview{}, fmt.Errorf("inspect protected restore candidate: %w", err)
	}
	if _, err := os.Lstat(stagePath); errors.Is(err, os.ErrNotExist) {
		if err := copyLocalBackupToQuarantine(backupPath, stagePath, selected.SizeBytes); err != nil {
			return privatepersonal.LocalRestorePreview{}, err
		}
	} else if err != nil {
		return privatepersonal.LocalRestorePreview{}, fmt.Errorf("inspect interrupted restore candidate: %w", err)
	}

	stageSize, stageDigest, err := hashLocalBackupFile(stagePath)
	if err != nil || stageSize != selected.SizeBytes || stageDigest != selected.SHA256 {
		return privatepersonal.LocalRestorePreview{}, errors.Join(fmt.Errorf("%w: quarantined copy does not match the selected backup", ErrBackupInvalid), err)
	}
	if _, err := buildLocalRestorePreview(ctx, connector, stagePath, *selected); err != nil {
		return privatepersonal.LocalRestorePreview{}, err
	}
	stagePointer, err := windows.UTF16PtrFromString(stagePath)
	if err != nil {
		return privatepersonal.LocalRestorePreview{}, ErrUnsafePath
	}
	candidatePointer, err := windows.UTF16PtrFromString(candidatePath)
	if err != nil {
		return privatepersonal.LocalRestorePreview{}, ErrUnsafePath
	}
	if err := windows.MoveFileEx(stagePointer, candidatePointer, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return privatepersonal.LocalRestorePreview{}, fmt.Errorf("publish read-only restore candidate without replacement: %w", err)
	}
	return buildLocalRestorePreview(ctx, connector, candidatePath, *selected)
}

func copyLocalBackupToQuarantine(sourcePath, destinationPath string, expectedSize int64) (resultErr error) {
	return copyLocalBackupToQuarantineWith(sourcePath, destinationPath, expectedSize, io.CopyN)
}

func copyLocalBackupToQuarantineWith(sourcePath, destinationPath string, expectedSize int64, copyBytes restoreQuarantineCopyFunc) (resultErr error) {
	if copyBytes == nil {
		return errors.New("copy selected encrypted backup into quarantine: copy operation is unavailable")
	}
	source, size, err := openLocalBackupFile(sourcePath)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, source.Close()) }()
	if size != expectedSize || size > maxLocalBackupBytes {
		return ErrBackupInvalid
	}
	return copyRestoreQuarantineStage(destinationPath, source, size, copyBytes, verifyRegularSingleLink)
}

func buildLocalRestorePreview(ctx context.Context, active *sqlcipher.Connector, candidatePath string, backup privatepersonal.ManagedLocalBackup) (privatepersonal.LocalRestorePreview, error) {
	if ctx == nil || active == nil || ctx.Err() != nil {
		return privatepersonal.LocalRestorePreview{}, privatepersonal.ErrUnavailable
	}
	if backup.Availability != "verified" || backup.Receipt == nil || backup.Receipt.Status != "verified" ||
		!receiptMatchesBackup(*backup.Receipt, backup) {
		return privatepersonal.LocalRestorePreview{}, ErrBackupInventoryIncomplete
	}
	if err := verifyRegularSingleLink(candidatePath, false); err != nil {
		return privatepersonal.LocalRestorePreview{}, err
	}
	size, digest, err := hashLocalBackupFile(candidatePath)
	if err != nil || size != backup.SizeBytes || digest != backup.SHA256 {
		return privatepersonal.LocalRestorePreview{}, errors.Join(fmt.Errorf("%w: restore candidate differs from the selected backup", ErrBackupInvalid), err)
	}
	snapshot, err := active.OpenEncryptedSnapshot(candidatePath)
	if err != nil {
		return privatepersonal.LocalRestorePreview{}, fmt.Errorf("%w: open quarantined candidate read-only: %v", ErrBackupInvalid, err)
	}
	database := sql.OpenDB(snapshot)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	engineVersion, verifyErr := verifyPrivatePersonalDatabase(ctx, database)
	var schemaVersion int
	var revision int64
	var itemCount int64
	if verifyErr == nil {
		verifyErr = database.QueryRowContext(ctx, `SELECT schema_version, revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&schemaVersion, &revision)
	}
	if verifyErr == nil {
		verifyErr = database.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_continuity`).Scan(&itemCount)
	}
	closeErr := errors.Join(database.Close(), snapshot.Close())
	if err := errors.Join(verifyErr, closeErr); err != nil {
		return privatepersonal.LocalRestorePreview{}, errors.Join(fmt.Errorf("%w: verify quarantined synthetic private-store candidate", ErrBackupInvalid), err)
	}
	if engineVersion != backup.EngineVersion || schemaVersion < 1 || revision < 0 || itemCount < 0 || itemCount > maxRestoreItems {
		return privatepersonal.LocalRestorePreview{}, ErrBackupInvalid
	}
	return privatepersonal.LocalRestorePreview{
		QuarantineID:             backup.ID,
		Backup:                   backup,
		QuarantinedAt:            time.Now().UTC(),
		State:                    "quarantined",
		DatabaseIntegrity:        "verified-read-only",
		SchemaVersion:            schemaVersion,
		StoreRevision:            uint64(revision),
		ItemCount:                int(itemCount),
		DeletionCheckpointStatus: "not-qualified",
		ActivationAllowed:        false,
		Restored:                 false,
		SyntheticOnly:            true,
		Blockers: []string{
			"This protected-store candidate is synthetic-only and unqualified for personal data.",
			"An independent rollback-resistant deletion checkpoint is not qualified.",
			"Crash-safe activation and exact owner approval of the reviewed candidate are not implemented.",
		},
	}, nil
}
