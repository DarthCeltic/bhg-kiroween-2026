//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
)

var ErrRestoreFreshExportRequired = errors.New("a fresh portable export and independent checkpoint are required after restore")

// PortableRecoveryWorkspace is a per-vault owner workflow. It keeps no
// recovery key or archive bytes between calls. The production constructor
// installs only caller-supplied authorities and does not qualify them or
// connect the exchange pointer to normal product opens.
type PortableRecoveryWorkspace struct {
	service *RestoreTransactionService
	store   interface {
		Status(context.Context) (privatepersonal.Status, error)
	}
	vaultID string
}

type verifiedPortableExportVault struct {
	active  RestoreVaultState
	paths   activeVaultPaths
	journal *restoreTransactionJournal
	release func() error
}

func (vault *verifiedPortableExportVault) close() error {
	if vault == nil || vault.release == nil {
		return nil
	}
	release := vault.release
	vault.release = nil
	return release()
}

var _ privatepersonal.PortableRecoveryOwner = (*PortableRecoveryWorkspace)(nil)
var _ privatepersonal.PortableRestoreOwnerAuthorizationRecorder = (*PortableRecoveryWorkspace)(nil)
var _ privatepersonal.PortableRestoreOwnerActionStatusReader = (*PortableRecoveryWorkspace)(nil)
var _ privatepersonal.PortableRestoreOwnerActionReconciler = (*PortableRecoveryWorkspace)(nil)
var _ privatepersonal.PortableRecoveryCheckpointStatusReader = (*PortableRecoveryWorkspace)(nil)

// NewProductPortableRecoveryWorkspace constructs the gated product owner
// workflow. Checkpoint and approval authorities must already be independently
// qualified by their owners; this constructor does not establish that status.
func (opener *Opener) NewProductPortableRecoveryWorkspace(
	ctx context.Context,
	vaultID string,
	store privatepersonal.Store,
	retention RestoreCandidateRetentionPolicy,
	checkpoints IndependentDeletionCheckpointAuthority,
	approvals ExactRestoreOwnerApprovalAuthority,
) (*PortableRecoveryWorkspace, error) {
	if store == nil {
		return nil, ErrRestoreAuthorityUnavailable
	}
	service, err := opener.NewRestoreTransactionService(ctx, checkpoints, approvals, retention)
	if err != nil {
		return nil, err
	}
	if !restoreTokenPattern.MatchString(vaultID) {
		return nil, ErrRestoreCheckpointInvalid
	}
	return &PortableRecoveryWorkspace{service: service, store: store, vaultID: vaultID}, nil
}

func newPortableRecoveryWorkspace(service *RestoreTransactionService, store privatepersonal.Store, vaultID string) (*PortableRecoveryWorkspace, error) {
	if service == nil || store == nil || !restoreTokenPattern.MatchString(vaultID) || service.opener == nil {
		return nil, ErrRestoreAuthorityUnavailable
	}
	return &PortableRecoveryWorkspace{service: service, store: store, vaultID: vaultID}, nil
}

func (workspace *PortableRecoveryWorkspace) validateSyntheticStore(ctx context.Context) error {
	if workspace == nil || workspace.store == nil || ctx == nil || ctx.Err() != nil {
		return ErrRestoreAuthorityUnavailable
	}
	status, err := workspace.store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.Locked || status.RealDataImportAllowed {
		return errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	return nil
}

// acquireVerifiedPortableExportVault first reconciles any prior transaction,
// then holds one shared vault lease while it re-reads the journal and obtains
// one read-only verified generation/path snapshot. The returned paths must be
// used only until close releases that lease.
func (service *RestoreTransactionService) acquireVerifiedPortableExportVault(ctx context.Context) (*verifiedPortableExportVault, error) {
	if service == nil || service.journal == nil || ctx == nil || ctx.Err() != nil {
		return nil, ErrRestoreAuthorityUnavailable
	}
	recovered := false
	for attempt := 0; attempt < 3; attempt++ {
		release, err := service.journal.acquireSharedLease(ctx)
		if err != nil {
			return nil, err
		}
		vault := &verifiedPortableExportVault{release: release}
		fail := func(err error) (*verifiedPortableExportVault, error) {
			return nil, errors.Join(err, vault.close())
		}
		if err := requireNoPendingFullForget(ctx, service.journal.root); err != nil {
			return fail(err)
		}
		journalStageExists, err := restoreJournalPathExists(service.journal.stagePath)
		if err != nil || journalStageExists {
			return fail(errors.Join(ErrRestoreRecoveryRequired, err))
		}
		encoded, exists, err := service.journal.ReadJournalWithSharedLease(ctx)
		if err != nil {
			return fail(errors.Join(ErrRestoreJournalInvalid, err))
		}
		if exists && !recovered {
			if err := vault.close(); err != nil {
				return nil, err
			}
			recovery, err := service.Recover(ctx)
			if err != nil {
				return nil, err
			}
			if recovery.State != restoreJournalCommitted {
				return nil, ErrRestoreRecoveryRequired
			}
			recovered = true
			continue
		}
		if exists {
			journal, err := decodeRestoreJournal(encoded)
			if err != nil || journal.State != restoreJournalCommitted {
				return fail(errors.Join(ErrRestoreRecoveryRequired, err))
			}
			if err := service.coordinator.validateJournalProofs(ctx, journal); err != nil {
				return fail(errors.Join(ErrRestoreRecoveryRequired, err))
			}
			vault.journal = &journal
		}
		vault.paths, err = resolveActiveVaultPathsForPortableExport(ctx, service.dataRoot, service.journal, vault.journal)
		if err != nil {
			return fail(err)
		}
		vault.active = vault.paths.active
		if !vault.paths.exchanged || vault.active.VaultID == "" {
			return fail(ErrRestoreExchangeStateInvalid)
		}
		return vault, nil
	}
	return nil, ErrRestoreRecoveryRequired
}

// ReadPortableRecoveryCheckpointStatus reads and verifies the latest
// independently supplied checkpoint. An unavailable or invalid authority
// returns an unverified status instead of inferring that an earlier checkpoint
// is still current.
func (workspace *PortableRecoveryWorkspace) ReadPortableRecoveryCheckpointStatus(
	ctx context.Context,
) (privatepersonal.PortableRecoveryCheckpointStatus, error) {
	unknown := privatepersonal.PortableRecoveryCheckpointStatus{State: "unverified"}
	if workspace == nil || workspace.service == nil || !restoreTokenPattern.MatchString(workspace.vaultID) {
		return unknown, ErrRestoreAuthorityUnavailable
	}
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return unknown, err
	}
	service := workspace.service
	if err := service.validate(ctx); err != nil {
		return unknown, err
	}
	checkpoint, err := service.checkpoints.FreshCheckpoint(ctx, workspace.vaultID)
	if err != nil {
		return unknown, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	if err := validateFreshRestoreCheckpoint(checkpoint, restoreCheckpointValidation{
		ProviderID: service.checkpoints.ProviderID(),
		Request:    RestoreActivationRequest{VaultID: workspace.vaultID, BackupSHA256: checkpoint.VaultSHA256},
		Prior:      RestoreVaultState{VaultID: workspace.vaultID},
		Now:        service.now(),
	}); err != nil {
		return unknown, err
	}
	if err := service.checkpoints.VerifyCheckpoint(ctx, checkpoint); err != nil {
		return unknown, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	return privatepersonal.PortableRecoveryCheckpointStatus{
		State: "verified-current", Sequence: checkpoint.Sequence, SHA256: checkpoint.SHA256,
	}, nil
}

// CreatePortableArchive returns a one-time recovery key with a bounded
// AES-GCM archive. Every call generates a new random key. The key is returned
// only to the caller and is never written to BHG storage, logs, or inventory.
// Each call prepares a future independent checkpoint and registers the exact
// archive digest without advancing freshness. An owner-confirmed delivery
// commits that checkpoint.
func (workspace *PortableRecoveryWorkspace) CreatePortableArchive(ctx context.Context) (result privatepersonal.PortableArchiveExport, resultErr error) {
	if workspace == nil || workspace.service == nil || !restoreTokenPattern.MatchString(workspace.vaultID) {
		return privatepersonal.PortableArchiveExport{}, ErrRestoreAuthorityUnavailable
	}
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	service := workspace.service
	if err := service.validate(ctx); err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	verifiedVault, err := service.acquireVerifiedPortableExportVault(ctx)
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, verifiedVault.close()) }()
	paths := verifiedVault.paths
	active := verifiedVault.active
	var checkpoint RestoreDeletionCheckpoint
	var checkpointLease func()
	if verifiedVault.journal != nil {
		var leaseErr error
		checkpoint, checkpointLease, leaseErr = service.coordinator.currentCheckpointLease(ctx, *verifiedVault.journal)
		if leaseErr != nil {
			return privatepersonal.PortableArchiveExport{}, leaseErr
		}
	} else {
		checkpoint, err = service.checkpoints.FreshCheckpoint(ctx, workspace.vaultID)
		if err != nil {
			return privatepersonal.PortableArchiveExport{}, errors.Join(ErrRestoreCheckpointInvalid, err)
		}
		if err := service.checkpoints.VerifyCheckpoint(ctx, checkpoint); err != nil {
			return privatepersonal.PortableArchiveExport{}, errors.Join(ErrRestoreCheckpointInvalid, err)
		}
		checkpointLease, err = service.checkpoints.AcquireActivationLease(ctx, checkpoint)
		if err != nil || checkpointLease == nil {
			return privatepersonal.PortableArchiveExport{}, errors.Join(ErrRestoreCheckpointChanged, ErrRestoreAuthorityUnavailable, err)
		}
	}
	if checkpointLease != nil {
		defer func() {
			if checkpointLease != nil {
				checkpointLease()
			}
		}()
	}
	if !paths.exchanged || active.VaultID != workspace.vaultID {
		return privatepersonal.PortableArchiveExport{}, ErrRestoreExchangeStateInvalid
	}
	activeDigest, _, err := hashRestoreExchangeFile(paths.databasePath, maxRestoreExchangeFileBytes)
	if err != nil || activeDigest != active.SHA256 {
		return privatepersonal.PortableArchiveExport{}, errors.Join(ErrRestoreDigestMismatch, err)
	}

	if err := validatePortableExportSourceCheckpoint(checkpoint, service, active); err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	if active.BackupID != "" && checkpoint.Sequence > active.DeletionSequence && checkpoint.VaultSHA256 != active.SHA256 {
		return privatepersonal.PortableArchiveExport{}, ErrRestoreFreshExportRequired
	}
	keyEnvelope, err := readKeyEnvelope(paths.keyPath)
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	defer wipe(keyEnvelope)
	databaseKey, err := service.opener.protector.UnprotectForOwner(ctx, service.opener.ownerSID, keyEnvelope)
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, fmt.Errorf("unlock protected SQLCipher key for portable export: %w", err)
	}
	defer wipe(databaseKey)
	if len(databaseKey) != sqlcipher.RequiredKeyBytes {
		return privatepersonal.PortableArchiveExport{}, ErrBackupInvalid
	}
	connector, err := sqlcipher.OpenExistingConnector(paths.databasePath, databaseKey)
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, fmt.Errorf("open verified active SQLCipher generation for portable export: %w", err)
	}
	defer func() { resultErr = errors.Join(resultErr, connector.Close()) }()
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	engineVersionBeforeSnapshot, verifyErr := verifyPrivatePersonalDatabase(ctx, database)
	databaseCloseErr := database.Close()
	if err := errors.Join(verifyErr, databaseCloseErr); err != nil {
		return privatepersonal.PortableArchiveExport{}, errors.Join(ErrBackupInvalid, err)
	}
	if !strings.HasPrefix(engineVersionBeforeSnapshot, "SQLCipher "+privatepersonal.RequiredSQLCipherVersion) {
		return privatepersonal.PortableArchiveExport{}, ErrBackupInvalid
	}

	var archiveIDBytes [16]byte
	if _, err := io.ReadFull(rand.Reader, archiveIDBytes[:]); err != nil {
		return privatepersonal.PortableArchiveExport{}, fmt.Errorf("generate portable archive identifier: %w", err)
	}
	archiveID := hex.EncodeToString(archiveIDBytes[:])

	stageRoot := filepath.Dir(paths.databasePath)
	stageDirectory, err := os.MkdirTemp(stageRoot, ".bhg-portable-export-")
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, fmt.Errorf("create protected portable-export staging directory: %w", err)
	}
	if err := ensureNormalDirectory(stageDirectory); err != nil {
		return privatepersonal.PortableArchiveExport{}, errors.Join(err, removePortableExportStage(stageRoot, stageDirectory))
	}
	snapshotPath := filepath.Join(stageDirectory, "snapshot.db")
	defer func() {
		resultErr = errors.Join(resultErr, removePortableExportStage(stageRoot, stageDirectory))
	}()
	if err := connector.WriteEncryptedSnapshotInDirectoryWithLimit(ctx, stageDirectory, snapshotPath, maxLocalBackupBytes); err != nil {
		return privatepersonal.PortableArchiveExport{}, fmt.Errorf("create consistent SQLCipher portable snapshot: %w", err)
	}
	snapshotSize, snapshotSHA256, err := hashLocalBackupFile(snapshotPath)
	if err != nil || snapshotSize <= 0 || snapshotSize > maxLocalBackupBytes {
		return privatepersonal.PortableArchiveExport{}, errors.Join(ErrBackupInvalid, err)
	}
	snapshot, err := readBoundedPortableSnapshot(snapshotPath, snapshotSize)
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	defer wipe(snapshot)
	if checkpointLease != nil {
		checkpointLease()
		checkpointLease = nil
	}
	engineVersion, schemaVersion, err := inspectPortableSnapshot(ctx, snapshotPath, databaseKey)
	if err != nil || !strings.HasPrefix(engineVersion, "SQLCipher "+privatepersonal.RequiredSQLCipherVersion) {
		return privatepersonal.PortableArchiveExport{}, errors.Join(ErrBackupInvalid, err)
	}
	// Every archive is pending until the owner reselects the saved archive and
	// key. This keeps the previous freshness checkpoint current through first
	// export, re-export, and post-restore replacement alike.
	requiresOwnerConfirmation := true
	var archiveCheckpoint RestoreDeletionCheckpoint
	var confirmationAuthority PortableExportConfirmationAuthority
	if requiresOwnerConfirmation {
		var supported bool
		confirmationAuthority, supported = service.checkpoints.(PortableExportConfirmationAuthority)
		if !supported {
			return privatepersonal.PortableArchiveExport{}, ErrRestoreFreshExportRequired
		}
		archiveCheckpoint, err = confirmationAuthority.PrepareFreshPortableExport(ctx, checkpoint, archiveID, snapshotSHA256)
	} else {
		attestor, supported := service.checkpoints.(PortableArchiveCheckpointAuthority)
		if !supported {
			return privatepersonal.PortableArchiveExport{}, ErrRestoreAuthorityUnavailable
		}
		archiveCheckpoint, err = attestor.AttestPortableArchiveSnapshot(ctx, checkpoint, snapshotSHA256)
	}
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	if err := validatePortableArchiveCheckpoint(archiveCheckpoint, snapshotSHA256, active.SHA256, active.DeletionSequence, requiresOwnerConfirmation); err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	if err := validateFreshRestoreCheckpoint(archiveCheckpoint, restoreCheckpointValidation{
		ProviderID: service.checkpoints.ProviderID(),
		Request:    RestoreActivationRequest{VaultID: workspace.vaultID, BackupSHA256: snapshotSHA256},
		Prior:      active,
		Now:        service.now(),
	}); err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	if err := service.checkpoints.VerifyCheckpoint(ctx, archiveCheckpoint); err != nil {
		return privatepersonal.PortableArchiveExport{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	if !requiresOwnerConfirmation {
		checkpointLease, leaseErr := service.checkpoints.AcquireActivationLease(ctx, archiveCheckpoint)
		if leaseErr != nil || checkpointLease == nil {
			return privatepersonal.PortableArchiveExport{}, errors.Join(ErrRestoreCheckpointChanged, ErrRestoreAuthorityUnavailable, leaseErr)
		}
		defer checkpointLease()
	}

	recoveryKey, err := generatePortableRecoveryKey()
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	defer wipe(recoveryKey)
	keyDigest := sha256.Sum256(databaseKey)
	manifest := portableArchiveManifest{
		Version: portableArchiveVersion, ID: archiveID, CreatedAt: time.Now().UTC(), VaultID: workspace.vaultID,
		SnapshotSize: snapshotSize, SnapshotSHA256: snapshotSHA256, DatabaseKeySHA256: hex.EncodeToString(keyDigest[:]),
		EngineVersion: engineVersion, SchemaVersion: schemaVersion, Checkpoint: archiveCheckpoint,
	}
	archive, metadata, err := encodePortableArchive(manifest, snapshot, databaseKey, recoveryKey)
	if err != nil {
		return privatepersonal.PortableArchiveExport{}, err
	}
	metadata.FreshnessStatus = "current-at-export"
	if requiresOwnerConfirmation {
		binding := PortableArchiveDeliveryBinding{
			ArchiveID: archiveID, ArchiveSHA256: metadata.ArchiveSHA256,
			SnapshotSHA256: snapshotSHA256, CheckpointSHA256: archiveCheckpoint.SHA256,
			CheckpointSequence: archiveCheckpoint.Sequence, SourceVaultSHA256: archiveCheckpoint.SourceVaultSHA256,
		}
		if err := confirmationAuthority.RegisterPortableArchiveDelivery(ctx, binding); err != nil {
			wipe(archive)
			return privatepersonal.PortableArchiveExport{}, errors.Join(ErrRestoreCheckpointChanged, err)
		}
		metadata.FreshnessStatus = "awaiting-owner-confirmation"
		metadata.OwnerConfirmationRequired = true
	}
	return privatepersonal.PortableArchiveExport{
		Metadata: metadata, Archive: archive, RecoveryKey: append([]byte(nil), recoveryKey...),
	}, nil
}

// decodePortableArchiveDelivery authenticates an owner-reselected file and
// separately held key without writing a quarantine candidate or consulting a
// freshness authority. The caller must bind its result to the exact pending
// checkpoint before issuing an owner confirmation proof.
func decodePortableArchiveDelivery(
	archiveID string,
	archiveSHA256 string,
	archive []byte,
	recoveryKey []byte,
) (decodedPortableArchive, error) {
	if !restoreTokenPattern.MatchString(archiveID) || !isRestoreSHA256(archiveSHA256) ||
		len(archive) == 0 || int64(len(archive)) > portableArchiveMaxBytes || len(recoveryKey) != portableArchiveKeyBytes {
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	decoded, err := decodePortableArchive(archive, recoveryKey)
	if err != nil {
		return decodedPortableArchive{}, err
	}
	if decoded.Manifest.ID != archiveID || decoded.Metadata.ArchiveSHA256 != archiveSHA256 {
		wipe(decoded.Snapshot)
		wipe(decoded.DatabaseKey)
		return decodedPortableArchive{}, ErrPortableArchiveInvalid
	}
	return decoded, nil
}

// VerifyPortableArchiveDelivery authenticates the owner-reselected archive and
// separately held key against the exact pending checkpoint. It decodes and
// verifies the bounded payload in memory; it does not persist a second snapshot
// or advance the current checkpoint.
func (workspace *PortableRecoveryWorkspace) VerifyPortableArchiveDelivery(
	ctx context.Context,
	archiveID string,
	archiveSHA256 string,
	archive []byte,
	recoveryKey []byte,
) (privatepersonal.PortableArchiveDeliveryProof, error) {
	if workspace == nil || workspace.service == nil || !restoreTokenPattern.MatchString(archiveID) ||
		!isRestoreSHA256(archiveSHA256) {
		return privatepersonal.PortableArchiveDeliveryProof{}, ErrPortableArchiveInvalid
	}
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, err
	}
	service := workspace.service
	if err := service.validate(ctx); err != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, err
	}
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	authority, ok := service.checkpoints.(PortableExportConfirmationAuthority)
	if !ok {
		return privatepersonal.PortableArchiveDeliveryProof{}, ErrRestoreAuthorityUnavailable
	}
	decoded, err := decodePortableArchiveDelivery(archiveID, archiveSHA256, archive, recoveryKey)
	if err != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, err
	}
	defer wipe(decoded.Snapshot)
	defer wipe(decoded.DatabaseKey)
	verifiedVault, err := service.acquireVerifiedPortableExportVault(ctx)
	if err != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, err
	}
	defer verifiedVault.close()
	active := verifiedVault.active
	if active.VaultID != workspace.vaultID || active.SHA256 != decoded.Manifest.Checkpoint.SourceVaultSHA256 {
		return privatepersonal.PortableArchiveDeliveryProof{}, ErrRestoreFreshExportRequired
	}
	activeDigest, _, err := hashRestoreExchangeFile(verifiedVault.paths.databasePath, maxRestoreExchangeFileBytes)
	if err != nil || activeDigest != active.SHA256 {
		return privatepersonal.PortableArchiveDeliveryProof{}, errors.Join(ErrRestoreDigestMismatch, err)
	}
	checkpoint := decoded.Manifest.Checkpoint
	if err := validatePortableArchiveCheckpoint(checkpoint, decoded.Manifest.SnapshotSHA256, active.SHA256, active.DeletionSequence, true); err != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, err
	}
	if err := validateFreshRestoreCheckpoint(checkpoint, restoreCheckpointValidation{
		ProviderID: service.checkpoints.ProviderID(),
		Request:    RestoreActivationRequest{VaultID: workspace.vaultID, BackupSHA256: decoded.Manifest.SnapshotSHA256},
		Prior:      active,
		Now:        service.now(),
	}); err != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, err
	}
	if err := service.checkpoints.VerifyCheckpoint(ctx, checkpoint); err != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	binding := PortableArchiveDeliveryBinding{
		ArchiveID: archiveID, ArchiveSHA256: archiveSHA256, SnapshotSHA256: decoded.Manifest.SnapshotSHA256,
		CheckpointSHA256: checkpoint.SHA256, CheckpointSequence: checkpoint.Sequence,
		SourceVaultSHA256: checkpoint.SourceVaultSHA256,
	}
	if err := authority.VerifyPendingPortableArchiveDelivery(ctx, binding); err != nil {
		return privatepersonal.PortableArchiveDeliveryProof{}, errors.Join(ErrRestoreCheckpointChanged, err)
	}
	metadata := decoded.Metadata
	metadata.FreshnessStatus = "awaiting-owner-confirmation"
	metadata.OwnerConfirmationRequired = true
	return privatepersonal.PortableArchiveDeliveryProof{
		Metadata: metadata, CheckpointSHA256: checkpoint.SHA256, SourceVaultSHA256: checkpoint.SourceVaultSHA256,
	}, nil
}

// ConfirmPortableArchiveExport commits a pending freshness change only after
// the service authenticated the owner-reselected file and key. Before that
// point, previously valid external archives remain valid.
func (workspace *PortableRecoveryWorkspace) ConfirmPortableArchiveExport(
	ctx context.Context,
	proof privatepersonal.PortableArchiveDeliveryProof,
) (resultErr error) {
	metadata := proof.Metadata
	if workspace == nil || workspace.service == nil || !restoreTokenPattern.MatchString(metadata.ID) ||
		!isRestoreSHA256(metadata.ArchiveSHA256) || !isRestoreSHA256(metadata.SnapshotSHA256) ||
		!isRestoreSHA256(proof.CheckpointSHA256) || !isRestoreSHA256(proof.SourceVaultSHA256) ||
		metadata.CheckpointSequence == 0 || metadata.FreshnessStatus != "awaiting-owner-confirmation" ||
		!metadata.OwnerConfirmationRequired {
		return ErrPortableArchiveInvalid
	}
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return err
	}
	service := workspace.service
	if err := service.validate(ctx); err != nil {
		return err
	}
	authority, ok := service.checkpoints.(PortableExportConfirmationAuthority)
	if !ok {
		return ErrRestoreAuthorityUnavailable
	}

	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	verifiedVault, err := service.acquireVerifiedPortableExportVault(ctx)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, verifiedVault.close()) }()
	active := verifiedVault.active
	if active.VaultID != workspace.vaultID {
		return ErrRestoreFreshExportRequired
	}
	activeDigest, _, err := hashRestoreExchangeFile(verifiedVault.paths.databasePath, maxRestoreExchangeFileBytes)
	if err != nil || activeDigest != active.SHA256 || activeDigest != proof.SourceVaultSHA256 {
		return errors.Join(ErrRestoreDigestMismatch, err)
	}
	binding := PortableArchiveDeliveryBinding{
		ArchiveID: metadata.ID, ArchiveSHA256: metadata.ArchiveSHA256,
		SnapshotSHA256: metadata.SnapshotSHA256, CheckpointSHA256: proof.CheckpointSHA256,
		CheckpointSequence: metadata.CheckpointSequence, SourceVaultSHA256: proof.SourceVaultSHA256,
	}
	if err := authority.VerifyPendingPortableArchiveDelivery(ctx, binding); err != nil {
		return errors.Join(ErrRestoreCheckpointChanged, err)
	}
	return authority.CommitPortableArchiveDelivery(ctx, binding)
}

func validatePortableArchiveCheckpoint(checkpoint RestoreDeletionCheckpoint, snapshotSHA256, sourceVaultSHA256 string, priorSequence uint64, requireNewSequence bool) error {
	if checkpoint.VaultSHA256 != snapshotSHA256 || checkpoint.SourceVaultSHA256 != sourceVaultSHA256 ||
		checkpoint.Sequence < priorSequence || requireNewSequence && checkpoint.Sequence <= priorSequence {
		return ErrRestoreCheckpointInvalid
	}
	return nil
}

func validatePortableExportSourceCheckpoint(checkpoint RestoreDeletionCheckpoint, service *RestoreTransactionService, active RestoreVaultState) error {
	if checkpoint.VaultID != active.VaultID ||
		(checkpoint.VaultSHA256 != active.SHA256 && checkpoint.SourceVaultSHA256 != active.SHA256) {
		return ErrRestoreDigestMismatch
	}
	request := RestoreActivationRequest{VaultID: active.VaultID, BackupSHA256: checkpoint.VaultSHA256}
	return validateFreshRestoreCheckpoint(checkpoint, restoreCheckpointValidation{
		ProviderID: service.checkpoints.ProviderID(), Request: request, Prior: active, Now: service.now(),
	})
}

func readBoundedPortableSnapshot(path string, expectedSize int64) ([]byte, error) {
	if expectedSize <= 0 || expectedSize > maxLocalBackupBytes {
		return nil, ErrBackupInvalid
	}
	if err := verifyRegularSingleLink(path, false); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil || int64(len(data)) != expectedSize {
		wipe(data)
		return nil, errors.Join(ErrBackupInvalid, err)
	}
	return data, nil
}

func removePortableExportStage(root, directory string) error {
	root = filepath.Clean(root)
	directory = filepath.Clean(directory)
	if filepath.Dir(directory) != root || !strings.HasPrefix(filepath.Base(directory), ".bhg-portable-export-") {
		return ErrUnsafePath
	}
	if err := ensureNormalDirectory(directory); err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() != "snapshot.db" || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: refuse portable-export cleanup with an unexpected entry", ErrUnsafePath)
		}
		path := filepath.Join(directory, entry.Name())
		if err := verifyRegularSingleLink(path, true); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove exact portable snapshot staging file: %w", err)
		}
	}
	if err := os.Remove(directory); err != nil {
		return fmt.Errorf("remove empty portable-export staging directory: %w", err)
	}
	return nil
}

func inspectPortableSnapshot(ctx context.Context, path string, databaseKey []byte) (string, int, error) {
	connector, err := sqlcipher.OpenReadOnlyConnector(path, databaseKey)
	if err != nil {
		return "", 0, fmt.Errorf("open SQLCipher snapshot read-only: %w", err)
	}
	database := sql.OpenDB(connector)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	engineVersion, verifyErr := verifyPrivatePersonalDatabase(ctx, database)
	var schemaVersion int
	if verifyErr == nil {
		verifyErr = database.QueryRowContext(ctx, "SELECT schema_version FROM bhg_private_personal_meta WHERE singleton = 1").Scan(&schemaVersion)
	}
	closeErr := errors.Join(database.Close(), connector.Close())
	if err := errors.Join(verifyErr, closeErr); err != nil {
		return "", 0, errors.Join(ErrBackupInvalid, err)
	}
	if schemaVersion < 1 {
		return "", 0, ErrBackupInvalid
	}
	return engineVersion, schemaVersion, nil
}

func (workspace *PortableRecoveryWorkspace) ReviewPortableRestore(
	ctx context.Context,
	candidateID string,
	ownerID string,
	transactionID string,
	approvalID string,
	retentionChoice string,
) (privatepersonal.PortableRestoreReview, error) {
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return privatepersonal.PortableRestoreReview{}, err
	}
	request, err := workspace.activationRequest(ctx, candidateID, ownerID, transactionID, approvalID, retentionChoice)
	if err != nil {
		return privatepersonal.PortableRestoreReview{}, err
	}
	review, err := workspace.service.ReviewActivation(ctx, request)
	if err != nil {
		return privatepersonal.PortableRestoreReview{}, err
	}
	return privatepersonal.PortableRestoreReview{
		CandidateID: candidateID, VaultID: workspace.vaultID, SnapshotSHA256: review.Candidate.SHA256,
		PriorVaultSHA256: review.Prior.SHA256, CheckpointSequence: review.Checkpoint.Sequence,
		PriorVaultSizeBytes: review.PriorDatabaseBytes, CandidateSizeBytes: review.CandidateDatabaseBytes,
		CheckpointSHA256:  review.Checkpoint.SHA256,
		RetentionPolicyID: request.RetentionPolicyID, RetentionPolicyVersion: request.RetentionPolicyVersion,
		RetentionChoice: request.RetentionChoice, RetentionPolicySHA256: request.RetentionPolicySHA256,
		ActionSHA256: review.ActionSHA256, ActivationAllowed: review.ActivationAllowed,
		ReviewedAt: workspace.service.now().UTC(),
	}, nil
}

// RecordPortableRestoreOwnerAuthorization stores the exact verified owner
// proof in the injected approval authority. It re-reads the active vault,
// candidate, checkpoint, and retention choice immediately before registration.
func (workspace *PortableRecoveryWorkspace) RecordPortableRestoreOwnerAuthorization(
	ctx context.Context,
	candidateID string,
	ownerID string,
	transactionID string,
	approvalID string,
	retentionChoice string,
	action authority.OwnerAction,
	proof authority.VerifiedOwnerAction,
) error {
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return err
	}
	request, err := workspace.activationRequest(ctx, candidateID, ownerID, transactionID, approvalID, retentionChoice)
	if err != nil {
		return err
	}
	prepared, err := workspace.service.ReviewActivation(ctx, request)
	if err != nil {
		return err
	}
	review := privatepersonal.PortableRestoreReview{
		CandidateID: candidateID, VaultID: workspace.vaultID, SnapshotSHA256: prepared.Candidate.SHA256,
		PriorVaultSHA256: prepared.Prior.SHA256, CheckpointSequence: prepared.Checkpoint.Sequence,
		PriorVaultSizeBytes: prepared.PriorDatabaseBytes, CandidateSizeBytes: prepared.CandidateDatabaseBytes,
		CheckpointSHA256:  prepared.Checkpoint.SHA256,
		RetentionPolicyID: request.RetentionPolicyID, RetentionPolicyVersion: request.RetentionPolicyVersion,
		RetentionChoice: request.RetentionChoice, RetentionPolicySHA256: request.RetentionPolicySHA256,
		ActionSHA256: prepared.ActionSHA256, ActivationAllowed: false,
	}
	expected, err := privatepersonal.PortableRestoreOwnerAction(ownerID, transactionID, review)
	if err != nil || action != expected || !proof.Matches(expected) || proof.ChallengeID() == "" ||
		!workspace.service.now().Before(proof.ExpiresAt()) || proof.VerifiedAt().After(workspace.service.now().Add(restoreClockSkew)) {
		return ErrRestoreApprovalInvalid
	}
	return workspace.service.approvals.RecordVerifiedAuthorization(ctx, approvalID, expected, proof)
}

func (workspace *PortableRecoveryWorkspace) ActivatePortableRestore(
	ctx context.Context,
	candidateID string,
	ownerID string,
	transactionID string,
	approvalID string,
	retentionChoice string,
) (privatepersonal.PortableRestoreActivation, error) {
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return privatepersonal.PortableRestoreActivation{}, err
	}
	request, err := workspace.activationRequest(ctx, candidateID, ownerID, transactionID, approvalID, retentionChoice)
	if err != nil {
		return privatepersonal.PortableRestoreActivation{}, err
	}
	result, err := workspace.service.Activate(ctx, request)
	if err != nil {
		return privatepersonal.PortableRestoreActivation{}, err
	}
	return workspace.portableRestoreActivation(candidateID, request, result), nil
}

func (workspace *PortableRecoveryWorkspace) portableRestoreActivation(
	candidateID string,
	request RestoreActivationRequest,
	result RestoreTransactionResult,
) privatepersonal.PortableRestoreActivation {
	return privatepersonal.PortableRestoreActivation{
		State: result.State, VaultID: workspace.vaultID, CandidateID: candidateID,
		SnapshotSHA256: result.ActiveVault.SHA256, FreshExportRequired: true,
		OlderArchivesInvalidated:     false,
		OlderArchivesStatus:          "pending-independent-freshness-checkpoint",
		RetentionChoice:              request.RetentionChoice,
		RetentionPolicySHA256:        request.RetentionPolicySHA256,
		DisplacedGenerationRetained:  true,
		ActivationAvailableInProduct: false,
	}
}

// ReadPortableRestoreOwnerActionStatus is read-only. It reports a prepared
// journal for explicit recovery, a committed exact transaction, or the durable
// owner-authorization state when no restore journal was written.
func (workspace *PortableRecoveryWorkspace) ReadPortableRestoreOwnerActionStatus(
	ctx context.Context,
	candidateID string,
	ownerID string,
	transactionID string,
	approvalID string,
	retentionChoice string,
) (privatepersonal.PortableRestoreOwnerActionStatus, error) {
	status := privatepersonal.PortableRestoreOwnerActionStatus{
		CandidateID: candidateID, TransactionID: transactionID, ApprovalID: approvalID, State: "not-found",
	}
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return status, err
	}
	if !restoreBackupIDPattern.MatchString(candidateID) || !restoreTokenPattern.MatchString(ownerID) ||
		!restoreTokenPattern.MatchString(transactionID) || !restoreTokenPattern.MatchString(approvalID) ||
		retentionChoice != RestoreRetentionKeepDisplaced {
		return status, ErrRestoreApprovalInvalid
	}
	release, err := workspace.service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return status, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	if err := requireNoPendingFullForget(ctx, workspace.service.journal.root); err != nil {
		release()
		return status, err
	}
	journalBytes, exists, err := workspace.service.journal.ReadJournal(ctx)
	if err == nil && exists {
		journal, decodeErr := decodeRestoreJournal(journalBytes)
		if decodeErr != nil || journal.Request.OwnerID != ownerID ||
			journal.Request.TransactionID != transactionID || journal.Request.ApprovalID != approvalID ||
			journal.Request.CandidateID != candidateID || journal.Request.RetentionChoice != retentionChoice {
			err = errors.Join(ErrRestoreApprovalInvalid, decodeErr)
		} else if journal.State == restoreJournalPrepared {
			status.State = "recovery-required"
			status.ActionSHA256 = journal.ActionSHA256
		} else {
			active, inspectErr := workspace.service.files.InspectActiveVault(ctx)
			if inspectErr != nil {
				err = inspectErr
			} else if active.VaultID != journal.Request.VaultID || active.SHA256 != journal.Request.BackupSHA256 {
				err = ErrRestoreStateUnknown
			} else {
				activation := workspace.portableRestoreActivation(candidateID, journal.Request, RestoreTransactionResult{
					State: journal.State, ActiveVault: active,
				})
				status.State = "committed"
				status.ActionSHA256 = journal.ActionSHA256
				status.ActiveVaultSHA256 = active.SHA256
				status.Activation = &activation
			}
		}
	}
	release()
	if err != nil || exists {
		return status, err
	}
	authorization, err := workspace.service.approvals.ReadAuthorization(ctx, approvalID, ownerID)
	if err != nil {
		return status, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	if authorization.State == RestoreOwnerAuthorizationNotFound {
		return status, nil
	}
	if authorization.OwnerAction.AccountIdentity != ownerID || authorization.OwnerAction.ActionID != "portable-restore:"+transactionID ||
		authorization.OwnerAction.Operation != "activate_portable_restore" ||
		authorization.OwnerAction.PolicyID != "portable-recovery-owner-restore-v1" || authorization.OwnerAction.PolicyVersion != 1 ||
		!isRestoreSHA256(authorization.OwnerAction.PayloadSHA256) {
		return status, ErrRestoreApprovalInvalid
	}
	status.ActionSHA256 = authorization.OwnerAction.PayloadSHA256
	switch authorization.State {
	case RestoreOwnerAuthorizationPending:
		status.State = "authorization-pending-no-journal"
	case RestoreOwnerAuthorizationExpired:
		status.State = "authorization-expired"
	case RestoreOwnerAuthorizationConsumed:
		if authorization.Receipt == nil || authorization.Receipt.ApprovalID != approvalID ||
			authorization.Receipt.OwnerID != ownerID || authorization.Receipt.ActionSHA256 != status.ActionSHA256 {
			return status, ErrRestoreApprovalInvalid
		}
		status.State = "approval-spent-no-journal"
	default:
		return status, ErrRestoreApprovalInvalid
	}
	return status, nil
}

// ReconcilePortableRestoreOwnerAction resumes only an exact persisted
// authorization or a prepared journal after the caller explicitly requests it.
func (workspace *PortableRecoveryWorkspace) ReconcilePortableRestoreOwnerAction(
	ctx context.Context,
	candidateID string,
	ownerID string,
	transactionID string,
	approvalID string,
	retentionChoice string,
) (privatepersonal.PortableRestoreActivation, error) {
	status, err := workspace.ReadPortableRestoreOwnerActionStatus(ctx, candidateID, ownerID, transactionID, approvalID, retentionChoice)
	if err != nil {
		return privatepersonal.PortableRestoreActivation{}, err
	}
	switch status.State {
	case "committed":
		if status.Activation == nil {
			return privatepersonal.PortableRestoreActivation{}, ErrRestoreStateUnknown
		}
		return *status.Activation, nil
	case "authorization-pending-no-journal":
		return workspace.ActivatePortableRestore(ctx, candidateID, ownerID, transactionID, approvalID, retentionChoice)
	case "recovery-required":
		result, err := workspace.service.Recover(ctx)
		if err != nil {
			return privatepersonal.PortableRestoreActivation{}, err
		}
		if result.State != restoreJournalCommitted || result.ActiveVault.SHA256 == "" {
			return privatepersonal.PortableRestoreActivation{}, ErrRestoreStateUnknown
		}
		request := RestoreActivationRequest{
			TransactionID: transactionID, VaultID: workspace.vaultID, CandidateID: candidateID,
			BackupID: candidateID, OwnerID: ownerID, ApprovalID: approvalID,
			RetentionPolicyID: restoreRetentionPolicyID, RetentionPolicyVersion: restoreRetentionPolicyVersion,
			RetentionChoice:       retentionChoice,
			RetentionPolicySHA256: RestoreRetentionSelectionDigest(restoreRetentionPolicyID, restoreRetentionPolicyVersion, retentionChoice),
		}
		return workspace.portableRestoreActivation(candidateID, request, result), nil
	default:
		return privatepersonal.PortableRestoreActivation{}, ErrRestoreReplay
	}
}

func (workspace *PortableRecoveryWorkspace) activationRequest(
	ctx context.Context,
	candidateID string,
	ownerID string,
	transactionID string,
	approvalID string,
	retentionChoice string,
) (RestoreActivationRequest, error) {
	if workspace == nil || workspace.service == nil ||
		!restoreBackupIDPattern.MatchString(candidateID) || !restoreTokenPattern.MatchString(ownerID) ||
		!restoreTokenPattern.MatchString(transactionID) || !restoreTokenPattern.MatchString(approvalID) ||
		retentionChoice != RestoreRetentionKeepDisplaced {
		return RestoreActivationRequest{}, ErrRestoreApprovalInvalid
	}
	if err := workspace.service.validate(ctx); err != nil {
		return RestoreActivationRequest{}, err
	}
	release, err := workspace.service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return RestoreActivationRequest{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	if err := requireNoPendingFullForget(ctx, workspace.service.journal.root); err != nil {
		release()
		return RestoreActivationRequest{}, err
	}
	prior, priorErr := workspace.service.files.InspectActiveVault(ctx)
	candidate, candidateErr := workspace.service.files.InspectCandidateVault(ctx, candidateID)
	release()
	if err := errors.Join(priorErr, candidateErr); err != nil {
		return RestoreActivationRequest{}, err
	}
	if prior.VaultID != workspace.vaultID || candidate.VaultID != workspace.vaultID {
		return RestoreActivationRequest{}, ErrRestoreDigestMismatch
	}
	return RestoreActivationRequest{
		TransactionID: transactionID, VaultID: workspace.vaultID,
		CandidateID: candidateID, BackupID: candidateID, BackupSHA256: candidate.SHA256,
		ExpectedActiveSHA256: prior.SHA256, OwnerID: ownerID, ApprovalID: approvalID,
		RetentionPolicyID: restoreRetentionPolicyID, RetentionPolicyVersion: restoreRetentionPolicyVersion,
		RetentionChoice:       retentionChoice,
		RetentionPolicySHA256: RestoreRetentionSelectionDigest(restoreRetentionPolicyID, restoreRetentionPolicyVersion, retentionChoice),
	}, nil
}
