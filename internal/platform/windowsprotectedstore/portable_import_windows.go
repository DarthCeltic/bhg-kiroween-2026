//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/recovery"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

var _ privatepersonal.PortableArchivePreviewer = (*managedStore)(nil)

// PreviewManagedPortableArchive imports only into the protected read-only
// quarantine. The recovery key and unwrapped database key are transient and
// never returned to the API caller or written to disk.
func (store *managedStore) PreviewManagedPortableArchive(
	ctx context.Context,
	archive []byte,
	recoveryKey []byte,
) (privatepersonal.PortableArchivePreview, error) {
	if store == nil || store.Store == nil || store.opener == nil || store.dataRoot == "" || ctx == nil || ctx.Err() != nil {
		return privatepersonal.PortableArchivePreview{}, privatepersonal.ErrUnavailable
	}
	status, err := store.Store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.Locked || status.RealDataImportAllowed {
		return privatepersonal.PortableArchivePreview{}, errors.Join(privatepersonal.ErrUnavailable, err)
	}
	return store.opener.PreviewPortableArchive(ctx, store.dataRoot, archive, recoveryKey)
}

// PreviewPortableArchive authenticates and inspects a portable archive while
// holding the protected vault lease. It publishes only encrypted SQLCipher
// bytes to quarantine and opens them read-only with the recovered key.
func (opener *Opener) PreviewPortableArchive(
	ctx context.Context,
	dataRoot string,
	archive []byte,
	recoveryKey []byte,
) (preview privatepersonal.PortableArchivePreview, resultErr error) {
	if opener == nil || ctx == nil || ctx.Err() != nil || len(archive) == 0 ||
		int64(len(archive)) > protectedarchive.MaxArchiveBytes || len(recoveryKey) != 43 {
		return privatepersonal.PortableArchivePreview{}, privatepersonal.ErrUnavailable
	}
	keyCopy := append([]byte(nil), recoveryKey...)
	defer wipe(keyCopy)
	candidate, err := recovery.InspectPortableArchive(bytes.NewReader(archive), int64(len(archive)), keyCopy)
	if err != nil {
		return privatepersonal.PortableArchivePreview{}, errors.Join(ErrBackupInvalid, err)
	}
	defer candidate.Close()
	if candidate == nil || candidate.ActivationAllowed || candidate.State != "quarantined" ||
		candidate.DeletionCheckpointStatus != "not-qualified" || !validLocalBackupID(candidate.ArchiveID) {
		return privatepersonal.PortableArchivePreview{}, ErrBackupInvalid
	}

	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	releaseJournalLease, journal, err := acquireProtectedVaultSharedLease(ctx, dataRoot)
	if err != nil {
		return privatepersonal.PortableArchivePreview{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, releaseJournalLease()) }()

	active, vaultPath, err := opener.openVaultForBackup(ctx, dataRoot, journal)
	if err != nil {
		return privatepersonal.PortableArchivePreview{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, active.Close()) }()
	return previewPortableArchiveCandidateInQuarantine(ctx, vaultPath, candidate)
}

func previewPortableArchiveCandidateInQuarantine(
	ctx context.Context,
	vaultPath string,
	candidate *recovery.PortableArchiveCandidate,
) (privatepersonal.PortableArchivePreview, error) {
	if ctx == nil || candidate == nil || ctx.Err() != nil {
		return privatepersonal.PortableArchivePreview{}, privatepersonal.ErrUnavailable
	}
	if vaultPath == "" || !filepath.IsAbs(vaultPath) || filepath.Clean(vaultPath) != vaultPath {
		return privatepersonal.PortableArchivePreview{}, ErrUnsafePath
	}
	if err := ensureNormalDirectory(vaultPath); err != nil {
		return privatepersonal.PortableArchivePreview{}, err
	}
	if !validLocalBackupID(candidate.ArchiveID) || !validArchiveSHA256(candidate.ArchiveSHA256) ||
		!validArchiveSHA256(candidate.VaultPayloadSHA256) || len(candidate.EncryptedPayload) == 0 || len(candidate.VaultKey) != sqlcipher.RequiredKeyBytes {
		return privatepersonal.PortableArchivePreview{}, ErrBackupInvalid
	}

	payload := archiveVaultPayload{
		archiveSHA256:  candidate.ArchiveSHA256,
		quarantineID:   candidate.ArchiveID,
		databaseSHA256: candidate.VaultPayloadSHA256,
		data:           candidate.EncryptedPayload,
	}
	quarantineDirectory := filepath.Join(vaultPath, restoreQuarantineDirectoryName)
	if filepath.Dir(quarantineDirectory) != vaultPath || filepath.Base(quarantineDirectory) != restoreQuarantineDirectoryName {
		return privatepersonal.PortableArchivePreview{}, ErrUnsafePath
	}
	if _, err := os.Lstat(quarantineDirectory); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(quarantineDirectory, 0o700); err != nil {
			return privatepersonal.PortableArchivePreview{}, fmt.Errorf("create protected portable restore quarantine: %w", err)
		}
	} else if err != nil {
		return privatepersonal.PortableArchivePreview{}, fmt.Errorf("inspect protected portable restore quarantine: %w", err)
	}
	if err := ensureNormalDirectory(quarantineDirectory); err != nil {
		return privatepersonal.PortableArchivePreview{}, err
	}
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		return privatepersonal.PortableArchivePreview{}, err
	}
	candidatePath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+candidate.ArchiveID+".db")
	stagePath := filepath.Join(quarantineDirectory, restoreStagePrefix+candidate.ArchiveID+".db")
	if filepath.Dir(candidatePath) != quarantineDirectory || filepath.Dir(stagePath) != quarantineDirectory {
		return privatepersonal.PortableArchivePreview{}, ErrUnsafePath
	}
	candidateExists, err := archiveCandidateFileMatches(candidatePath, payload)
	if err != nil {
		return privatepersonal.PortableArchivePreview{}, err
	}
	if !candidateExists {
		stageExists, err := archiveCandidateFileMatches(stagePath, payload)
		if err != nil {
			return privatepersonal.PortableArchivePreview{}, err
		}
		if !stageExists {
			if err := writeArchiveCandidateStage(ctx, stagePath, payload.data); err != nil {
				return privatepersonal.PortableArchivePreview{}, err
			}
			if _, err := archiveCandidateFileMatches(stagePath, payload); err != nil {
				return privatepersonal.PortableArchivePreview{}, err
			}
		}
		if _, err := inspectPortableArchiveDatabase(ctx, stagePath, payload, candidate); err != nil {
			return privatepersonal.PortableArchivePreview{}, err
		}
		if err := ctx.Err(); err != nil {
			return privatepersonal.PortableArchivePreview{}, err
		}
		stagePointer, err := windows.UTF16PtrFromString(stagePath)
		if err != nil {
			return privatepersonal.PortableArchivePreview{}, ErrUnsafePath
		}
		candidatePointer, err := windows.UTF16PtrFromString(candidatePath)
		if err != nil {
			return privatepersonal.PortableArchivePreview{}, ErrUnsafePath
		}
		if err := windows.MoveFileEx(stagePointer, candidatePointer, windows.MOVEFILE_WRITE_THROUGH); err != nil {
			return privatepersonal.PortableArchivePreview{}, fmt.Errorf("publish portable SQLCipher candidate without replacement: %w", err)
		}
	}
	if _, err := archiveCandidateFileMatches(candidatePath, payload); err != nil {
		return privatepersonal.PortableArchivePreview{}, err
	}
	verified, err := inspectPortableArchiveDatabase(ctx, candidatePath, payload, candidate)
	if err != nil {
		return privatepersonal.PortableArchivePreview{}, err
	}
	return privatepersonal.PortableArchivePreview{
		ArchiveID: candidate.ArchiveID, VaultID: candidate.VaultID, Generation: candidate.Generation,
		ArchiveSHA256: candidate.ArchiveSHA256, VaultPayloadSHA256: candidate.VaultPayloadSHA256,
		QuarantineID: candidate.ArchiveID, QuarantinedAt: time.Now().UTC(), State: "quarantined",
		DatabaseIntegrity: "verified-read-only", EngineVersion: verified.engineVersion,
		SchemaVersion: verified.schemaVersion, StoreRevision: uint64(verified.revision), ItemCount: int(verified.itemCount),
		ContentClassification: "unverified", DeletionCheckpointStatus: "not-qualified", ActivationAllowed: false,
		Blockers: []string{
			"Archive authentication verifies the encrypted snapshot and key envelope, not the archive's origin.",
			"The archive contents are not proven synthetic by cryptographic authentication.",
			"This preview requires an available device-local protected vault; clean-device recovery is not implemented.",
			"An independent rollback-resistant deletion checkpoint is not qualified; archive freshness cannot be established.",
			"Quarantine cleanup and retention for imported candidates are not implemented.",
			"Restore activation and the required fresh export/key-after-restore workflow remain unavailable.",
		},
	}, nil
}

func inspectPortableArchiveDatabase(
	ctx context.Context,
	path string,
	payload archiveVaultPayload,
	candidate *recovery.PortableArchiveCandidate,
) (inspection archiveVaultDatabaseInspection, resultErr error) {
	if ctx == nil || candidate == nil || ctx.Err() != nil {
		return archiveVaultDatabaseInspection{}, privatepersonal.ErrUnavailable
	}
	if exists, err := archiveCandidateFileMatches(path, payload); err != nil || !exists {
		return archiveVaultDatabaseInspection{}, errors.Join(ErrBackupInvalid, err)
	}
	connector, err := sqlcipher.OpenReadOnlyConnector(path, candidate.VaultKey)
	if err != nil {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("open portable SQLCipher candidate read-only: %w: %v", ErrBackupInvalid, err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	defer func() { resultErr = errors.Join(resultErr, database.Close(), connector.Close()) }()
	if _, err := database.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("set portable candidate query-only: %w", ErrBackupInvalid)
	}
	var queryOnly int
	if err := database.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil || queryOnly != 1 {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("portable candidate is not query-only: %w", ErrBackupInvalid)
	}
	engineVersion, err := verifyPrivatePersonalDatabase(ctx, database)
	if err != nil {
		return archiveVaultDatabaseInspection{}, errors.Join(fmt.Errorf("verify portable candidate engine, schema, and integrity: %w", ErrBackupInvalid), err)
	}
	var schemaVersion int
	var storeID string
	var revision int64
	if err := database.QueryRowContext(ctx, `SELECT schema_version, store_id, revision FROM bhg_private_personal_meta WHERE singleton = 1`).Scan(&schemaVersion, &storeID, &revision); err != nil {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("read portable candidate metadata: %w", ErrBackupInvalid)
	}
	var itemCount int64
	if err := database.QueryRowContext(ctx, `SELECT count(*) FROM bhg_private_personal_continuity`).Scan(&itemCount); err != nil {
		return archiveVaultDatabaseInspection{}, fmt.Errorf("count portable candidate items: %w", ErrBackupInvalid)
	}
	if !validPrivatePersonalStoreID(storeID) || storeID != candidate.VaultID || revision < 0 || uint64(revision)+1 != candidate.Generation ||
		schemaVersion < 1 || itemCount < 0 || itemCount > maxRestoreItems {
		return archiveVaultDatabaseInspection{}, ErrBackupInvalid
	}
	if err := ctx.Err(); err != nil {
		return archiveVaultDatabaseInspection{}, err
	}
	return archiveVaultDatabaseInspection{
		engineVersion: engineVersion, schemaVersion: schemaVersion, revision: revision, itemCount: itemCount,
	}, nil
}
