//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

var ErrPortableArchiveStale = errors.New("portable recovery archive is stale under the current freshness checkpoint")
var ErrPortablePreflightVaultPresent = privatepersonal.ErrPortablePreflightVaultPresent

// PreflightPortableArchiveWithoutVault authenticates and opens an archive in a
// temporary SQLCipher file before a device-local vault exists. It refuses any
// existing or interrupted vault state, removes the exact temporary file on
// every exit, and does not verify the archive's independent freshness witness
// or authorize quarantine retention, owner approval, or activation.
func PreflightPortableArchiveWithoutVault(
	ctx context.Context,
	dataRoot string,
	archive []byte,
	recoveryKey []byte,
) (result privatepersonal.PortableArchivePreflight, resultErr error) {
	if ctx == nil || ctx.Err() != nil {
		return privatepersonal.PortableArchivePreflight{}, privatepersonal.ErrUnavailable
	}
	root, err := validateDataRoot(dataRoot)
	if err != nil {
		return privatepersonal.PortableArchivePreflight{}, err
	}
	if err := rejectNoVaultPortablePreflightState(root); err != nil {
		return privatepersonal.PortableArchivePreflight{}, err
	}
	if len(archive) == 0 || len(recoveryKey) != portableArchiveKeyBytes {
		return privatepersonal.PortableArchivePreflight{}, ErrPortableArchiveInvalid
	}
	keyCopy := append([]byte(nil), recoveryKey...)
	defer wipe(keyCopy)
	decoded, err := decodePortableArchive(archive, keyCopy)
	if err != nil {
		return privatepersonal.PortableArchivePreflight{}, err
	}
	defer wipe(decoded.Snapshot)
	defer wipe(decoded.DatabaseKey)

	temporary, err := os.CreateTemp(root, ".bhg-portable-preflight-*.db")
	if err != nil {
		return privatepersonal.PortableArchivePreflight{}, fmt.Errorf("create ephemeral portable archive preflight file: %w", err)
	}
	temporaryPath := temporary.Name()
	createdInfo, statErr := temporary.Stat()
	closed := false
	defer func() {
		if !closed {
			resultErr = errors.Join(resultErr, temporary.Close())
		}
		resultErr = errors.Join(resultErr, removePortablePreflightFile(root, temporaryPath, createdInfo))
		if resultErr != nil {
			result = privatepersonal.PortableArchivePreflight{}
		}
	}()
	if statErr != nil {
		return privatepersonal.PortableArchivePreflight{}, fmt.Errorf("inspect ephemeral portable archive preflight file: %w", statErr)
	}
	if filepath.Dir(temporaryPath) != root || filepath.Ext(temporaryPath) != ".db" ||
		!strings.HasPrefix(filepath.Base(temporaryPath), ".bhg-portable-preflight-") {
		return privatepersonal.PortableArchivePreflight{}, ErrUnsafePath
	}
	if err := ctx.Err(); err != nil {
		return privatepersonal.PortableArchivePreflight{}, err
	}
	written, err := temporary.Write(decoded.Snapshot)
	if err != nil || written != len(decoded.Snapshot) {
		if err == nil {
			err = io.ErrShortWrite
		}
		return privatepersonal.PortableArchivePreflight{}, fmt.Errorf("write ephemeral portable archive preflight snapshot: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		return privatepersonal.PortableArchivePreflight{}, fmt.Errorf("flush ephemeral portable archive preflight snapshot: %w", err)
	}
	closeErr := temporary.Close()
	closed = true
	if closeErr != nil {
		return privatepersonal.PortableArchivePreflight{}, fmt.Errorf("close ephemeral portable archive preflight snapshot: %w", closeErr)
	}
	if err := verifyRegularSingleLink(temporaryPath, false); err != nil {
		return privatepersonal.PortableArchivePreflight{}, err
	}
	preview, err := buildPortableRestorePreview(ctx, temporaryPath, decoded.DatabaseKey, decoded.Manifest)
	if err != nil {
		return privatepersonal.PortableArchivePreflight{}, err
	}
	if err := ctx.Err(); err != nil {
		return privatepersonal.PortableArchivePreflight{}, err
	}
	metadata := decoded.Metadata
	metadata.FreshnessStatus = "unverified-no-independent-witness"
	return privatepersonal.PortableArchivePreflight{
		Archive:                  metadata,
		State:                    "ephemeral-read-only-preflight",
		DatabaseIntegrity:        preview.DatabaseIntegrity,
		EngineVersion:            preview.Backup.EngineVersion,
		SchemaVersion:            preview.SchemaVersion,
		StoreRevision:            preview.StoreRevision,
		ItemCount:                preview.ItemCount,
		ContentClassification:    "unverified-owner-supplied-archive",
		DeletionCheckpointStatus: "not-verified-no-independent-witness",
		CandidatePersisted:       false,
		ActivationAllowed:        false,
		Blockers: []string{
			"This is an ephemeral SQLCipher integrity preflight; it is not a retained quarantine candidate.",
			"Archive authentication does not establish content origin or current deletion freshness.",
			"This result does not bind the archive to a previous owner or establish protected key custody or an independent freshness witness.",
			"No owner approval was requested, and this preflight cannot activate a vault.",
		},
	}, nil
}

// rejectNoVaultPortablePreflightState keeps inspection separate from an
// existing, interrupted, or partially published restore. The service's owner
// database and the persistent journal lock may exist beside an otherwise
// empty personal data root; neither is a personal vault or restore candidate.
func rejectNoVaultPortablePreflightState(root string) error {
	if err := rejectInterruptedBootstrap(root); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(root, vaultDirectoryName)); err == nil {
		return ErrPortablePreflightVaultPresent
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, name := range []string{restoreExchangeDirectoryName, restoreJournalFileName, restoreJournalStageName} {
		if _, err := os.Lstat(filepath.Join(root, name)); err == nil {
			return fmt.Errorf("%w: incomplete or existing protected restore state is present", ErrPartialState)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("inspect protected personal data root: %w", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".bhg-portable-preflight-") {
			return fmt.Errorf("%w: an earlier portable preflight left an unfinished temporary file", ErrPartialState)
		}
	}
	return nil
}

// PreflightPortableArchiveWithoutVault applies the service identity boundary
// before performing the bounded package-level inspection.
func (opener *Opener) PreflightPortableArchiveWithoutVault(
	ctx context.Context,
	dataRoot string,
	archive []byte,
	recoveryKey []byte,
) (privatepersonal.PortableArchivePreflight, error) {
	if opener == nil || ctx == nil || ctx.Err() != nil {
		return privatepersonal.PortableArchivePreflight{}, privatepersonal.ErrUnavailable
	}
	if err := requireLocalServiceIdentity(); err != nil {
		return privatepersonal.PortableArchivePreflight{}, err
	}
	return PreflightPortableArchiveWithoutVault(ctx, dataRoot, archive, recoveryKey)
}

func removePortablePreflightFile(root, path string, createdInfo os.FileInfo) error {
	if filepath.Dir(path) != root || filepath.Ext(path) != ".db" ||
		!strings.HasPrefix(filepath.Base(path), ".bhg-portable-preflight-") {
		return ErrUnsafePath
	}
	currentInfo, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !currentInfo.Mode().IsRegular() || (createdInfo != nil && !os.SameFile(createdInfo, currentInfo)) {
		return fmt.Errorf("%w: ephemeral portable preflight file changed before cleanup", ErrUnsafePath)
	}
	if err := verifyRegularSingleLink(path, true); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove exact ephemeral portable preflight file: %w", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.Join(errors.New("ephemeral portable preflight file remains after cleanup"), err)
	}
	return nil
}

func (workspace *PortableRecoveryWorkspace) PreviewPortableArchive(
	ctx context.Context,
	archive []byte,
	recoveryKey []byte,
) (privatepersonal.PortableRestorePreview, error) {
	if workspace == nil || workspace.service == nil {
		return privatepersonal.PortableRestorePreview{}, ErrRestoreAuthorityUnavailable
	}
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return privatepersonal.PortableRestorePreview{}, err
	}
	return workspace.service.preparePortableArchive(ctx, workspace.vaultID, archive, recoveryKey)
}

func (service *RestoreTransactionService) preparePortableArchive(
	ctx context.Context,
	vaultID string,
	archive []byte,
	recoveryKey []byte,
) (result privatepersonal.PortableRestorePreview, resultErr error) {
	if err := service.validate(ctx); err != nil {
		return privatepersonal.PortableRestorePreview{}, err
	}
	if !restoreTokenPattern.MatchString(vaultID) || len(archive) == 0 || len(recoveryKey) != portableArchiveKeyBytes {
		return privatepersonal.PortableRestorePreview{}, ErrPortableArchiveInvalid
	}
	keyCopy := append([]byte(nil), recoveryKey...)
	defer wipe(keyCopy)
	decoded, err := decodePortableArchive(archive, keyCopy)
	if err != nil {
		return privatepersonal.PortableRestorePreview{}, err
	}
	defer wipe(decoded.Snapshot)
	defer wipe(decoded.DatabaseKey)
	if decoded.Manifest.VaultID != vaultID {
		return privatepersonal.PortableRestorePreview{}, ErrRestoreDigestMismatch
	}
	if err := service.checkpoints.VerifyCheckpoint(ctx, decoded.Manifest.Checkpoint); err != nil {
		return privatepersonal.PortableRestorePreview{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}

	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	release, err := service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return privatepersonal.PortableRestorePreview{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer func() { release() }()
	state, active, err := service.files.loadStateLocked(ctx)
	if err != nil || active.VaultID != vaultID {
		return privatepersonal.PortableRestorePreview{}, errors.Join(ErrRestoreDigestMismatch, err)
	}
	prior := RestoreVaultState{
		VaultID: active.VaultID, BackupID: active.BackupID, SHA256: active.DatabaseSHA256,
		KeyEnvelopeSHA256: active.KeyEnvelopeSHA256, DeletionSequence: active.DeletionSequence,
	}
	current, err := service.checkpoints.FreshCheckpoint(ctx, vaultID)
	if err != nil {
		return privatepersonal.PortableRestorePreview{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	if err := service.checkpoints.VerifyCheckpoint(ctx, current); err != nil {
		return privatepersonal.PortableRestorePreview{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	checkpointLease, err := service.checkpoints.AcquireActivationLease(ctx, current)
	if err != nil || checkpointLease == nil {
		return privatepersonal.PortableRestorePreview{}, errors.Join(ErrRestoreCheckpointChanged, ErrRestoreAuthorityUnavailable, err)
	}
	defer checkpointLease()
	if err := validateServiceCheckpoint(
		current,
		service.checkpoints.ProviderID(),
		vaultID,
		current.VaultSHA256,
		prior.DeletionSequence,
		service.now(),
	); err != nil {
		return privatepersonal.PortableRestorePreview{}, err
	}
	if current.Sequence < decoded.Manifest.Checkpoint.Sequence {
		return privatepersonal.PortableRestorePreview{}, ErrRestoreCheckpointRollback
	}
	if current.Sequence > decoded.Manifest.Checkpoint.Sequence {
		return stalePortableRestorePreview(decoded.Metadata), nil
	}
	if current.VaultSHA256 != decoded.Manifest.Checkpoint.VaultSHA256 ||
		current.SourceVaultSHA256 != decoded.Manifest.Checkpoint.SourceVaultSHA256 {
		return privatepersonal.PortableRestorePreview{}, ErrRestoreCheckpointInvalid
	}
	if err := validateFreshRestoreCheckpoint(current, restoreCheckpointValidation{
		ProviderID: service.checkpoints.ProviderID(),
		Request:    RestoreActivationRequest{VaultID: vaultID, BackupSHA256: decoded.Manifest.SnapshotSHA256},
		Prior:      prior,
		Now:        service.now(),
	}); err != nil {
		if errors.Is(err, ErrRestoreDigestMismatch) || errors.Is(err, ErrRestoreCheckpointRollback) || errors.Is(err, ErrRestoreCheckpointChanged) {
			return stalePortableRestorePreview(decoded.Metadata), nil
		}
		return privatepersonal.PortableRestorePreview{}, err
	}
	// Stale classification is based only on the independently verified current
	// checkpoint. A completed earlier activation must not hide that newer
	// checkpoint; if the archive is still current, replay detection remains a
	// fail-closed gate before any candidate import or registration.
	if err := service.files.requireNoRestoreTransaction(ctx); err != nil {
		return privatepersonal.PortableRestorePreview{}, err
	}
	quarantineDirectory := filepath.Join(service.files.vaultRoot, restoreExchangeQuarantine)
	if err := validateRestoreQuarantineStateInventory(quarantineDirectory, state); err != nil {
		return privatepersonal.PortableRestorePreview{}, err
	}
	keyDigest, preview, err := service.opener.importPortableArchiveCandidateLocked(ctx, service.dataRoot, decoded, service.requireLocalService)
	if err != nil {
		return privatepersonal.PortableRestorePreview{}, err
	}
	if candidate, inspectErr := service.files.InspectCandidateVault(ctx, decoded.Manifest.ID); inspectErr == nil {
		if candidate.VaultID != vaultID || candidate.BackupID != decoded.Manifest.ID ||
			candidate.SHA256 != decoded.Manifest.SnapshotSHA256 || candidate.KeyEnvelopeSHA256 != keyDigest ||
			candidate.DeletionSequence != current.Sequence {
			return privatepersonal.PortableRestorePreview{}, ErrRestoreExchangeCandidate
		}
	} else {
		if !errors.Is(inspectErr, ErrRestoreExchangeCandidate) {
			return privatepersonal.PortableRestorePreview{}, inspectErr
		}
		candidateMetadata := RestoreCandidateState{
			VaultID: vaultID, BackupID: decoded.Manifest.ID, SHA256: decoded.Manifest.SnapshotSHA256,
			KeyEnvelopeSHA256: keyDigest, DeletionSequence: current.Sequence,
		}
		if err := service.files.registerQuarantinedCandidateLocked(ctx, decoded.Manifest.ID, candidateMetadata); err != nil {
			return privatepersonal.PortableRestorePreview{}, err
		}
		candidate, inspectErr := service.files.InspectCandidateVault(ctx, decoded.Manifest.ID)
		if inspectErr != nil || candidate != candidateMetadata {
			return privatepersonal.PortableRestorePreview{}, errors.Join(ErrRestoreExchangeStateInvalid, inspectErr)
		}
	}
	result = privatepersonal.PortableRestorePreview{
		Archive: decoded.Metadata, Preview: preview, State: "quarantined",
		OlderArchivesStatus: "compared-to-current-independent-checkpoint",
		ActivationAllowed:   false,
		Blockers: []string{
			"The authenticated SQLCipher snapshot is isolated in read-only quarantine.",
			"Exact owner approval, independent checkpoint verification, and retention policy are still required for activation.",
			"After activation, a fresh archive and a new one-time key are required; older external copies can only be invalidated by a newer checkpoint.",
		},
	}
	return result, nil
}

func stalePortableRestorePreview(metadata privatepersonal.PortableArchiveMetadata) privatepersonal.PortableRestorePreview {
	metadata.FreshnessStatus = "stale-by-current-checkpoint"
	return privatepersonal.PortableRestorePreview{
		Archive: metadata, State: "stale", OlderArchivesStatus: "invalidated-by-newer-independent-checkpoint",
		ActivationAllowed: false,
		Blockers: []string{
			"The independently verified current checkpoint no longer matches this archive.",
			"No candidate or quarantine file was created.",
			"BHG cannot delete external archive copies; it rejects them when their checkpoint is stale.",
		},
	}
}

func (opener *Opener) importPortableArchiveCandidateLocked(
	ctx context.Context,
	dataRoot string,
	decoded decodedPortableArchive,
	requireServiceIdentity bool,
) (string, privatepersonal.LocalRestorePreview, error) {
	if opener == nil || ctx == nil || ctx.Err() != nil {
		return "", privatepersonal.LocalRestorePreview{}, privatepersonal.ErrUnavailable
	}
	if requireServiceIdentity {
		if err := requireLocalServiceIdentity(); err != nil {
			return "", privatepersonal.LocalRestorePreview{}, err
		}
	}
	root, err := validateDataRoot(dataRoot)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	vaultRoot := filepath.Join(root, vaultDirectoryName)
	if err := ensureNormalDirectory(vaultRoot); err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	quarantineDirectory := filepath.Join(vaultRoot, restoreQuarantineDirectoryName)
	if _, err := os.Lstat(quarantineDirectory); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(quarantineDirectory, 0o700); err != nil {
			return "", privatepersonal.LocalRestorePreview{}, fmt.Errorf("create protected portable restore quarantine: %w", err)
		}
	} else if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	if err := ensureNormalDirectory(quarantineDirectory); err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	id := decoded.Manifest.ID
	candidatePath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+id+".db")
	keyPath := filepath.Join(quarantineDirectory, restoreCandidatePrefix+id+restoreExchangeCandidateKeySuffix)
	databaseStagePath := filepath.Join(quarantineDirectory, restoreStagePrefix+id+".db")
	keyStagePath := filepath.Join(quarantineDirectory, restoreStagePrefix+id+restoreExchangeCandidateKeySuffix)
	for _, path := range []string{candidatePath, keyPath, databaseStagePath, keyStagePath} {
		if filepath.Dir(path) != quarantineDirectory {
			return "", privatepersonal.LocalRestorePreview{}, ErrUnsafePath
		}
	}
	databaseExists, err := restorePathExists(candidatePath)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	keyExists, err := restorePathExists(keyPath)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	if databaseExists != keyExists {
		return "", privatepersonal.LocalRestorePreview{}, ErrPartialState
	}
	databaseStageExists, err := restorePathExists(databaseStagePath)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	keyStageExists, err := restorePathExists(keyStagePath)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	if databaseStageExists || keyStageExists {
		return "", privatepersonal.LocalRestorePreview{}, ErrPartialState
	}
	if databaseExists {
		databaseSize, databaseSHA, err := hashLocalBackupFile(candidatePath)
		if err != nil || databaseSize != decoded.Manifest.SnapshotSize || databaseSHA != decoded.Manifest.SnapshotSHA256 {
			return "", privatepersonal.LocalRestorePreview{}, errors.Join(ErrBackupInvalid, err)
		}
		blob, err := readKeyEnvelope(keyPath)
		if err != nil {
			return "", privatepersonal.LocalRestorePreview{}, err
		}
		defer wipe(blob)
		databaseKey, err := opener.protector.UnprotectForOwner(ctx, opener.ownerSID, blob)
		if err != nil {
			return "", privatepersonal.LocalRestorePreview{}, err
		}
		defer wipe(databaseKey)
		if subtle.ConstantTimeCompare(databaseKey, decoded.DatabaseKey) != 1 {
			return "", privatepersonal.LocalRestorePreview{}, ErrPortableArchiveInvalid
		}
		preview, err := buildPortableRestorePreview(ctx, candidatePath, databaseKey, decoded.Manifest)
		if err != nil {
			return "", privatepersonal.LocalRestorePreview{}, err
		}
		_, keyDigest, err := hashLocalBackupFile(keyPath)
		return keyDigest, preview, err
	}
	if err := copyRestoreQuarantineStage(databaseStagePath, bytes.NewReader(decoded.Snapshot), int64(len(decoded.Snapshot)), io.CopyN, verifyRegularSingleLink); err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	databaseStageInfo, err := os.Lstat(databaseStagePath)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	databaseSize, databaseSHA, err := hashLocalBackupFile(databaseStagePath)
	if err != nil || databaseSize != decoded.Manifest.SnapshotSize || databaseSHA != decoded.Manifest.SnapshotSHA256 {
		return "", privatepersonal.LocalRestorePreview{}, errors.Join(ErrPortableArchiveInvalid, err, removeOwnedPortableCandidateFile(databaseStagePath, databaseStageInfo))
	}
	preview, err := buildPortableRestorePreview(ctx, databaseStagePath, decoded.DatabaseKey, decoded.Manifest)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, errors.Join(err, removeOwnedPortableCandidateFile(databaseStagePath, databaseStageInfo))
	}
	protectedKey, err := opener.protector.ProtectForOwner(ctx, opener.ownerSID, decoded.DatabaseKey)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, errors.Join(err, removeOwnedPortableCandidateFile(databaseStagePath, databaseStageInfo))
	}
	defer wipe(protectedKey)
	if err := writeKeyEnvelope(keyStagePath, protectedKey); err != nil {
		return "", privatepersonal.LocalRestorePreview{}, errors.Join(err, removeOwnedPortableCandidateFile(databaseStagePath, databaseStageInfo))
	}
	keyStageInfo, err := os.Lstat(keyStagePath)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, errors.Join(err, removeOwnedPortableCandidateFile(databaseStagePath, databaseStageInfo))
	}
	if err := movePortableCandidateFile(keyStagePath, keyPath); err != nil {
		return "", privatepersonal.LocalRestorePreview{}, errors.Join(fmt.Errorf("publish owner-bound portable database key envelope: %w", err), removeOwnedPortableCandidateFile(databaseStagePath, databaseStageInfo), removeOwnedPortableCandidateFile(keyStagePath, keyStageInfo))
	}
	if err := movePortableCandidateFile(databaseStagePath, candidatePath); err != nil {
		return "", privatepersonal.LocalRestorePreview{}, errors.Join(fmt.Errorf("publish portable SQLCipher candidate without replacement: %w", err), removeOwnedPortableCandidateFile(databaseStagePath, databaseStageInfo), removeOwnedPortableCandidateFile(keyPath, keyStageInfo))
	}
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	_, keyDigest, err := hashLocalBackupFile(keyPath)
	if err != nil {
		return "", privatepersonal.LocalRestorePreview{}, err
	}
	return keyDigest, preview, nil
}

func restorePathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func movePortableCandidateFile(sourcePath, destinationPath string) error {
	source, err := windows.UTF16PtrFromString(sourcePath)
	if err != nil {
		return ErrUnsafePath
	}
	destination, err := windows.UTF16PtrFromString(destinationPath)
	if err != nil {
		return ErrUnsafePath
	}
	return windows.MoveFileEx(source, destination, windows.MOVEFILE_WRITE_THROUGH)
}

func removeOwnedPortableCandidateFile(path string, ownedInfo os.FileInfo) error {
	if ownedInfo == nil {
		return ErrUnsafePath
	}
	currentInfo, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(ownedInfo, currentInfo) {
		return fmt.Errorf("%w: portable candidate changed before cleanup", ErrUnsafePath)
	}
	if err := verifyRegularSingleLink(path, true); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove exact unpublished portable candidate file: %w", err)
	}
	return nil
}

func buildPortableRestorePreview(
	ctx context.Context,
	candidatePath string,
	databaseKey []byte,
	manifest portableArchiveManifest,
) (privatepersonal.LocalRestorePreview, error) {
	if ctx == nil || ctx.Err() != nil || len(databaseKey) != sqlcipher.RequiredKeyBytes {
		return privatepersonal.LocalRestorePreview{}, privatepersonal.ErrUnavailable
	}
	info, err := os.Stat(candidatePath)
	if err != nil || info.Size() != manifest.SnapshotSize {
		return privatepersonal.LocalRestorePreview{}, errors.Join(ErrPortableArchiveInvalid, err)
	}
	size, digest, err := hashLocalBackupFile(candidatePath)
	if err != nil || size != manifest.SnapshotSize || digest != manifest.SnapshotSHA256 {
		return privatepersonal.LocalRestorePreview{}, errors.Join(ErrPortableArchiveInvalid, err)
	}
	connector, err := sqlcipher.OpenReadOnlyConnector(candidatePath, databaseKey)
	if err != nil {
		return privatepersonal.LocalRestorePreview{}, fmt.Errorf("open portable SQLCipher candidate read-only: %w", err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	engineVersion, verifyErr := verifyPrivatePersonalDatabase(ctx, database)
	var schemaVersion int
	var revision int64
	var itemCount int64
	if verifyErr == nil {
		verifyErr = database.QueryRowContext(ctx, "SELECT schema_version, revision FROM bhg_private_personal_meta WHERE singleton = 1").Scan(&schemaVersion, &revision)
	}
	if verifyErr == nil {
		verifyErr = database.QueryRowContext(ctx, "SELECT count(*) FROM bhg_private_personal_continuity").Scan(&itemCount)
	}
	closeErr := errors.Join(database.Close(), connector.Close())
	if err := errors.Join(verifyErr, closeErr); err != nil {
		return privatepersonal.LocalRestorePreview{}, errors.Join(ErrPortableArchiveInvalid, err)
	}
	if engineVersion != manifest.EngineVersion || schemaVersion != manifest.SchemaVersion || revision < 0 ||
		itemCount < 0 || itemCount > maxRestoreItems {
		return privatepersonal.LocalRestorePreview{}, ErrPortableArchiveInvalid
	}
	archive := privatepersonal.ManagedLocalBackup{
		ID: manifest.ID, CreatedAt: manifest.CreatedAt.UTC(), SizeBytes: manifest.SnapshotSize,
		SHA256: manifest.SnapshotSHA256, EngineVersion: manifest.EngineVersion,
	}
	return privatepersonal.LocalRestorePreview{
		QuarantineID: manifest.ID, Backup: archive, QuarantinedAt: time.Now().UTC(),
		State: "quarantined", DatabaseIntegrity: "verified-read-only", SchemaVersion: schemaVersion,
		StoreRevision: uint64(revision), ItemCount: int(itemCount),
		DeletionCheckpointStatus: "verified-current", ActivationAllowed: false, Restored: false,
		SyntheticOnly: true,
		Blockers: []string{
			"The SQLCipher snapshot and recovery key were authenticated and verified in read-only quarantine.",
			"Activation still requires the exact owner approval and independently verified freshness checkpoint.",
		},
	}, nil
}
