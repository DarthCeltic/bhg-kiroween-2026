//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

// RestoreTransactionService connects the Opener's read-only backup preview to
// the candidate exchange and transaction coordinator. It does not enable
// activation by itself: the caller must supply independently qualified
// checkpoint and exact owner-approval authorities, and each activation still
// consumes a fresh exact-action approval. The normal OpenProtectedStore path
// continues to use the fixed vault directory until service composition is
// separately qualified to consume the exchange pointer.
type RestoreTransactionService struct {
	opener              *Opener
	dataRoot            string
	files               *FileRestoreExchangeOperations
	journal             *fileRestoreJournalOperations
	checkpoints         IndependentDeletionCheckpointAuthority
	approvals           ExactRestoreOwnerApprovalAuthority
	coordinator         *RestoreTransactionCoordinator
	now                 func() time.Time
	requireLocalService bool
}

// RestoreCandidatePreparation contains the exact read-only preview and the
// candidate/checkpoint bindings captured for owner review. ActivationAllowed
// remains false until the coordinator consumes the matching owner approval.
type RestoreCandidatePreparation struct {
	Preview                privatepersonal.LocalRestorePreview
	Prior                  RestoreVaultState
	Candidate              RestoreCandidateState
	Checkpoint             RestoreDeletionCheckpoint
	PriorDatabaseBytes     int64
	CandidateDatabaseBytes int64
	ActionSHA256           string
	ActivationAllowed      bool
}

// NewRestoreTransactionService binds the preview, file exchange, and recovery
// coordinator to the fixed product LocalService data root. No authority is
// installed by New or defaulted here. Production callers must supply providers
// that have independently passed the deletion-checkpoint, exact owner-approval,
// and retention qualifications; this constructor does not establish those
// qualifications or route the default OpenProtectedStore path through the
// exchange pointer.
func (opener *Opener) NewRestoreTransactionService(
	ctx context.Context,
	checkpoints IndependentDeletionCheckpointAuthority,
	approvals ExactRestoreOwnerApprovalAuthority,
	retention RestoreCandidateRetentionPolicy,
) (*RestoreTransactionService, error) {
	if opener == nil || ctx == nil || ctx.Err() != nil ||
		isNilRestoreDependency(checkpoints) || isNilRestoreDependency(approvals) || isNilRestoreDependency(retention) {
		return nil, ErrRestoreAuthorityUnavailable
	}
	if err := requireLocalServiceIdentity(); err != nil {
		return nil, err
	}
	journal, err := NewProductRestoreJournalOperations()
	if err != nil {
		return nil, err
	}
	fileJournal, ok := journal.(*fileRestoreJournalOperations)
	if !ok || fileJournal == nil {
		return nil, ErrRestoreAuthorityUnavailable
	}
	files, err := NewProductRestoreFileOperations(journal)
	if err != nil {
		return nil, err
	}
	service, err := newRestoreTransactionService(opener, fileJournal.root, RestoreTransactionDependencies{
		Files: files, Journal: journal, Checkpoints: checkpoints, Approvals: approvals, Retention: retention,
	})
	if err != nil {
		return nil, err
	}
	service.requireLocalService = true
	return service, nil
}

func newRestoreTransactionService(opener *Opener, dataRoot string, dependencies RestoreTransactionDependencies) (*RestoreTransactionService, error) {
	if opener == nil || strings.TrimSpace(dataRoot) != dataRoot || dataRoot == "" ||
		isNilRestoreDependency(dependencies.Files) || isNilRestoreDependency(dependencies.Journal) ||
		isNilRestoreDependency(dependencies.Checkpoints) || isNilRestoreDependency(dependencies.Approvals) ||
		isNilRestoreDependency(dependencies.Retention) {
		return nil, ErrRestoreAuthorityUnavailable
	}
	files, ok := dependencies.Files.(*FileRestoreExchangeOperations)
	if !ok || files == nil {
		return nil, ErrRestoreExchangePathInvalid
	}
	journal, ok := dependencies.Journal.(*fileRestoreJournalOperations)
	if !ok || journal == nil || files.journal != journal || !strings.EqualFold(files.root, dataRoot) || !strings.EqualFold(journal.root, dataRoot) {
		return nil, ErrRestoreExchangePathInvalid
	}
	now := dependencies.Now
	if now == nil {
		now = time.Now
	}
	return &RestoreTransactionService{
		opener: opener, dataRoot: dataRoot, files: files, journal: journal,
		checkpoints: dependencies.Checkpoints, approvals: dependencies.Approvals,
		coordinator: NewRestoreTransactionCoordinator(dependencies), now: now,
	}, nil
}

// SeedInitialActiveFromCheckpoint creates the initial immutable active
// generation only when the fixed vault bytes match a fresh independently
// verified checkpoint. The file lock is acquired before the checkpoint lease,
// matching activation's lock order. Existing or corrupt exchange state is never
// overwritten.
func (service *RestoreTransactionService) SeedInitialActiveFromCheckpoint(ctx context.Context, vaultID string) error {
	if err := service.validate(ctx); err != nil {
		return err
	}
	if !restoreTokenPattern.MatchString(vaultID) {
		return ErrRestoreCheckpointInvalid
	}
	release, err := service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	if err := requireNoPendingFullForget(ctx, service.journal.root); err != nil {
		return err
	}
	if err := service.files.requireNoRestoreTransaction(ctx); err != nil {
		return err
	}
	exists, err := restoreJournalPathExists(service.files.statePath)
	if err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if exists {
		return ErrRestoreReplay
	}
	if err := verifyClosedProductVault(service.files.vaultRoot); err != nil {
		return err
	}
	databaseSHA256, _, err := hashRestoreExchangeFile(filepath.Join(service.files.vaultRoot, restoreExchangeDatabaseName), maxRestoreExchangeFileBytes)
	if err != nil {
		return err
	}
	checkpoint, err := service.checkpoints.FreshCheckpoint(ctx, vaultID)
	if err != nil {
		return errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	if err := validateServiceCheckpoint(checkpoint, service.checkpoints.ProviderID(), vaultID, databaseSHA256, 0, service.now()); err != nil {
		return err
	}
	if err := service.checkpoints.VerifyCheckpoint(ctx, checkpoint); err != nil {
		return errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	checkpointLease, err := service.checkpoints.AcquireActivationLease(ctx, checkpoint)
	if err != nil || checkpointLease == nil {
		return errors.Join(ErrRestoreCheckpointChanged, ErrRestoreAuthorityUnavailable, err)
	}
	defer checkpointLease()
	return service.files.seedInitialActiveLocked(ctx, RestoreVaultState{
		VaultID: vaultID, SHA256: databaseSHA256, DeletionSequence: checkpoint.Sequence,
	})
}

// PrepareBackupRestore runs the existing backup preview, then captures that
// exact encrypted candidate in the immutable exchange only if the supplied
// independent checkpoint verifies the same vault digest. The preview itself
// remains non-activating and synthetic-only.
func (service *RestoreTransactionService) PrepareBackupRestore(ctx context.Context, vaultID, backupID string) (RestoreCandidatePreparation, error) {
	if err := service.validate(ctx); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if !restoreTokenPattern.MatchString(vaultID) || !restoreBackupIDPattern.MatchString(backupID) {
		return RestoreCandidatePreparation{}, ErrRestoreExchangeCandidate
	}
	preview, err := service.opener.PreviewLocalBackupRestore(ctx, service.dataRoot, backupID)
	if err != nil {
		return RestoreCandidatePreparation{}, err
	}
	return service.registerPreviewedCandidate(ctx, vaultID, preview)
}

// registerPreviewedCandidate verifies the Opener-produced exact preview against
// the independent checkpoint authority and atomically records its immutable
// copy. Keeping this method private prevents callers from fabricating preview
// status or substituting a caller-provided deletion sequence.
func (service *RestoreTransactionService) registerPreviewedCandidate(ctx context.Context, vaultID string, preview privatepersonal.LocalRestorePreview) (RestoreCandidatePreparation, error) {
	if err := service.validate(ctx); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if !restoreTokenPattern.MatchString(vaultID) || preview.State != "quarantined" ||
		!preview.SyntheticOnly || preview.ActivationAllowed || preview.Restored ||
		preview.QuarantineID != preview.Backup.ID || !restoreBackupIDPattern.MatchString(preview.Backup.ID) ||
		!isRestoreSHA256(preview.Backup.SHA256) || preview.Backup.SizeBytes <= 0 || preview.DatabaseIntegrity != "verified-read-only" {
		return RestoreCandidatePreparation{}, ErrBackupInvalid
	}
	release, err := service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return RestoreCandidatePreparation{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	if err := requireNoPendingFullForget(ctx, service.journal.root); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if err := service.files.requireNoRestoreTransaction(ctx); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	prior, err := service.files.InspectActiveVault(ctx)
	if err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if prior.VaultID != vaultID {
		return RestoreCandidatePreparation{}, ErrRestoreDigestMismatch
	}
	checkpoint, err := service.checkpoints.FreshCheckpoint(ctx, vaultID)
	if err != nil {
		return RestoreCandidatePreparation{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	if err := validateServiceCheckpoint(checkpoint, service.checkpoints.ProviderID(), vaultID, preview.Backup.SHA256, prior.DeletionSequence, service.now()); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if err := service.checkpoints.VerifyCheckpoint(ctx, checkpoint); err != nil {
		return RestoreCandidatePreparation{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	checkpointLease, err := service.checkpoints.AcquireActivationLease(ctx, checkpoint)
	if err != nil || checkpointLease == nil {
		return RestoreCandidatePreparation{}, errors.Join(ErrRestoreCheckpointChanged, ErrRestoreAuthorityUnavailable, err)
	}
	defer checkpointLease()
	candidateMetadata := RestoreCandidateState{
		VaultID: vaultID, BackupID: preview.Backup.ID, SHA256: preview.Backup.SHA256,
		KeyEnvelopeSHA256: prior.KeyEnvelopeSHA256, DeletionSequence: checkpoint.Sequence,
	}
	if err := service.files.registerQuarantinedCandidateLocked(ctx, preview.Backup.ID, candidateMetadata); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	candidate, err := service.files.InspectCandidateVault(ctx, preview.Backup.ID)
	if err != nil || candidate != candidateMetadata {
		return RestoreCandidatePreparation{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	priorDatabaseBytes, candidateDatabaseBytes, err := service.files.InspectActiveAndCandidateDatabaseBytes(ctx, preview.Backup.ID)
	if err != nil {
		return RestoreCandidatePreparation{}, err
	}
	return RestoreCandidatePreparation{
		Preview: preview, Prior: prior, Candidate: candidate, Checkpoint: checkpoint,
		PriorDatabaseBytes: priorDatabaseBytes, CandidateDatabaseBytes: candidateDatabaseBytes, ActivationAllowed: false,
	}, nil
}

// ReviewActivation returns the canonical digest for the exact action that the
// owner must approve. OwnerID must come from the service's trusted owner
// verification context. It does not consume approval or permit activation.
func (service *RestoreTransactionService) ReviewActivation(ctx context.Context, request RestoreActivationRequest) (RestoreCandidatePreparation, error) {
	if err := service.validate(ctx); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if err := validateRestoreActivationRequest(request); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	release, err := service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return RestoreCandidatePreparation{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	if err := requireNoPendingFullForget(ctx, service.journal.root); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if err := service.files.requireNoRestoreTransaction(ctx); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	prior, err := service.files.InspectActiveVault(ctx)
	if err != nil {
		return RestoreCandidatePreparation{}, err
	}
	candidate, err := service.files.InspectCandidateVault(ctx, request.CandidateID)
	if err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if err := validateRestoreVaultPair(request, prior, candidate); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	checkpoint, err := service.checkpoints.FreshCheckpoint(ctx, request.VaultID)
	if err != nil {
		return RestoreCandidatePreparation{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	if err := validateFreshRestoreCheckpoint(checkpoint, restoreCheckpointValidation{
		ProviderID: service.checkpoints.ProviderID(), Request: request, Prior: prior, Now: service.now(),
	}); err != nil {
		return RestoreCandidatePreparation{}, err
	}
	if candidate.DeletionSequence != checkpoint.Sequence {
		return RestoreCandidatePreparation{}, ErrRestoreCheckpointRollback
	}
	if err := service.checkpoints.VerifyCheckpoint(ctx, checkpoint); err != nil {
		return RestoreCandidatePreparation{}, errors.Join(ErrRestoreCheckpointInvalid, err)
	}
	if err := service.coordinator.deps.Retention.ValidateRestoreRetention(ctx, request, prior, candidate); err != nil {
		return RestoreCandidatePreparation{}, fmt.Errorf("validate selected restore retention before owner review: %w", err)
	}
	priorDatabaseBytes, candidateDatabaseBytes, err := service.files.InspectActiveAndCandidateDatabaseBytes(ctx, request.CandidateID)
	if err != nil {
		return RestoreCandidatePreparation{}, err
	}
	return RestoreCandidatePreparation{
		Prior: prior, Candidate: candidate, Checkpoint: checkpoint,
		PriorDatabaseBytes: priorDatabaseBytes, CandidateDatabaseBytes: candidateDatabaseBytes,
		ActionSHA256: RestoreApprovalActionDigest(request, prior, candidate, checkpoint), ActivationAllowed: false,
	}, nil
}

func (service *RestoreTransactionService) Activate(ctx context.Context, request RestoreActivationRequest) (RestoreTransactionResult, error) {
	if err := service.validate(ctx); err != nil {
		return RestoreTransactionResult{}, err
	}
	return service.coordinator.Activate(ctx, request)
}

func (service *RestoreTransactionService) Recover(ctx context.Context) (RestoreTransactionResult, error) {
	if err := service.validate(ctx); err != nil {
		return RestoreTransactionResult{}, err
	}
	return service.coordinator.Recover(ctx)
}

func (service *RestoreTransactionService) validate(ctx context.Context) error {
	if service == nil || ctx == nil || ctx.Err() != nil || service.coordinator == nil ||
		service.files == nil || service.journal == nil ||
		isNilRestoreDependency(service.checkpoints) || isNilRestoreDependency(service.approvals) ||
		isNilRestoreDependency(service.coordinator.deps.Retention) {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrRestoreAuthorityUnavailable
	}
	if service.requireLocalService {
		if err := requireLocalServiceIdentity(); err != nil {
			return err
		}
	}
	return nil
}

func validateServiceCheckpoint(checkpoint RestoreDeletionCheckpoint, providerID, vaultID, expectedSHA256 string, priorSequence uint64, now time.Time) error {
	return validateFreshRestoreCheckpoint(checkpoint, restoreCheckpointValidation{
		ProviderID: providerID,
		Request:    RestoreActivationRequest{VaultID: vaultID, BackupSHA256: expectedSHA256},
		Prior:      RestoreVaultState{VaultID: vaultID, SHA256: expectedSHA256, DeletionSequence: priorSequence},
		Now:        now,
	})
}
