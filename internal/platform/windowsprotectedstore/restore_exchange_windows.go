//go:build windows

package windowsprotectedstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	restoreExchangeDirectoryName      = "restore-exchange"
	restoreExchangeVaultName          = "personal-vault"
	restoreExchangeBackupName         = "backups"
	restoreExchangeQuarantine         = "restore-quarantine"
	restoreExchangeCandidatePrefix    = "restore-"
	restoreExchangeCandidateKeySuffix = ".key.dpapi"
	restoreExchangeGenerations        = "generations"
	restoreExchangeStateName          = "active-vault.json"
	restoreExchangeStageName          = ".active-vault.tmp"
	restoreExchangeDatabaseName       = "store.db"
	restoreExchangeKeyName            = "key.dpapi"
	restoreExchangeManifestName       = "generation.json"
	restoreExchangeVersion            = 1
	maxRestoreExchangeFileBytes       = 128 << 20
	maxRestoreExchangeStateSize       = 64 << 10
	maxRestoreExchangeCandidates      = 32
	maxRestoreExchangeInventorySize   = 512 << 20
	maxRestoreQuarantineInventorySize = 512 << 20
	restoreExchangeKeyEnvelopeLimit   = (64 << 10) + 12
)

const (
	restoreCandidateRoleQuarantined = "quarantined-unactivated"
	restoreCandidateRoleDisplaced   = "displaced-retained"
	restoreCandidateRoleUnknown     = "legacy-unknown"
)

var (
	// ErrRestoreExchangePathInvalid identifies an unsafe exchange root or entry.
	ErrRestoreExchangePathInvalid = errors.New("restore exchange path is unsafe")
	// ErrRestoreExchangeStateInvalid identifies corrupt or inconsistent exchange state.
	ErrRestoreExchangeStateInvalid = errors.New("restore exchange state is missing, corrupt, or inconsistent")
	// ErrRestoreExchangeCandidate identifies a missing or misbound candidate.
	ErrRestoreExchangeCandidate = errors.New("restore exchange candidate is unavailable or does not match the reviewed candidate")
	// ErrRestoreExchangeLockRequired means the caller does not hold the exclusive store lease.
	ErrRestoreExchangeLockRequired = errors.New("restore exchange requires the exclusive protected-store lease")
	// ErrRestoreRecoveryRequired means a durable restore transaction must be
	// reconciled before the active generation can be opened by the product.
	ErrRestoreRecoveryRequired       = errors.New("protected restore transaction requires recovery before store access")
	errRestoreExchangeCrashSimulated = errors.New("synthetic restore exchange interruption")
)

type activeVaultPaths struct {
	vaultRoot        string
	databasePath     string
	keyPath          string
	exchanged        bool
	active           RestoreVaultState
	exchangeState    restoreExchangeState
	activeGeneration restoreExchangeGeneration
}

type restoreExchangeGeneration struct {
	ID                string `json:"id"`
	VaultID           string `json:"vault_id"`
	BackupID          string `json:"backup_id,omitempty"`
	DatabaseSHA256    string `json:"database_sha256"`
	KeyEnvelopeSHA256 string `json:"key_envelope_sha256"`
	DeletionSequence  uint64 `json:"deletion_sequence"`
	databaseBytes     int64  `json:"-"`
	keyBytes          int64  `json:"-"`
}

type restoreExchangeState struct {
	Version                 int                            `json:"version"`
	ActiveGenerationID      string                         `json:"active_generation_id"`
	CandidateGeneration     map[string]string              `json:"candidate_generations"`
	CandidateRoles          map[string]string              `json:"candidate_roles,omitempty"`
	PendingCandidateDiscard *restoreCandidateDiscardIntent `json:"pending_candidate_discard,omitempty"`
}

type restoreCandidateDiscardIntent struct {
	CandidateID              string `json:"candidate_id"`
	GenerationID             string `json:"generation_id"`
	QuarantineDatabaseSHA256 string `json:"quarantine_database_sha256"`
	QuarantineDatabaseBytes  int64  `json:"quarantine_database_bytes"`
	QuarantineKeyPresent     bool   `json:"quarantine_key_present"`
	QuarantineKeySHA256      string `json:"quarantine_key_sha256,omitempty"`
	QuarantineKeyBytes       int64  `json:"quarantine_key_bytes,omitempty"`
	GenerationDatabaseSHA256 string `json:"generation_database_sha256"`
	GenerationDatabaseBytes  int64  `json:"generation_database_bytes"`
	GenerationKeySHA256      string `json:"generation_key_sha256"`
	GenerationKeyBytes       int64  `json:"generation_key_bytes"`
	GenerationManifestSHA256 string `json:"generation_manifest_sha256"`
	GenerationManifestBytes  int64  `json:"generation_manifest_bytes"`
}

type restoreExchangeFaultHook func(string) error

// FileRestoreExchangeOperations implements the restore coordinator file
// contract as an immutable-generation exchange. It has not been connected to
// Opener: the product still opens personal-vault/store.db directly. A caller
// must also supply independently sourced metadata; this component does not
// create deletion-checkpoint authority or enable activation.
type FileRestoreExchangeOperations struct {
	root           string
	vaultRoot      string
	exchangeRoot   string
	generationsDir string
	statePath      string
	stagePath      string
	journal        *fileRestoreJournalOperations
	fault          restoreExchangeFaultHook
}

var _ RestoreFileOperations = (*FileRestoreExchangeOperations)(nil)

// NewProductRestoreFileOperations returns the uninstantiated candidate
// exchange adapter for the fixed LocalService data root. It refuses a custom
// journal or root and does not create directories, seed metadata, or wire the
// coordinator into service startup.
func NewProductRestoreFileOperations(journal RestoreJournalOperations) (*FileRestoreExchangeOperations, error) {
	root, err := windowsisolation.PrepareProductServiceDataRoot(windowsisolation.ProductServiceName)
	if err != nil {
		return nil, fmt.Errorf("resolve protected restore exchange root: %w", err)
	}
	fileJournal, ok := journal.(*fileRestoreJournalOperations)
	if !ok || fileJournal == nil || !strings.EqualFold(root, fileJournal.root) {
		return nil, ErrRestoreExchangePathInvalid
	}
	return newFileRestoreExchangeOperations(root, fileJournal, nil)
}

func newFileRestoreExchangeOperations(root string, journal *fileRestoreJournalOperations, fault restoreExchangeFaultHook) (*FileRestoreExchangeOperations, error) {
	if strings.TrimSpace(root) != root || root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root || journal == nil || !strings.EqualFold(root, journal.root) {
		return nil, ErrRestoreExchangePathInvalid
	}
	if err := verifyRestoreJournalDirectory(root); err != nil {
		return nil, errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	exchangeRoot := filepath.Join(root, restoreExchangeDirectoryName)
	return &FileRestoreExchangeOperations{
		root:           root,
		vaultRoot:      filepath.Join(root, restoreExchangeVaultName),
		exchangeRoot:   exchangeRoot,
		generationsDir: filepath.Join(exchangeRoot, restoreExchangeGenerations),
		statePath:      filepath.Join(exchangeRoot, restoreExchangeStateName),
		stagePath:      filepath.Join(exchangeRoot, restoreExchangeStageName),
		journal:        journal,
		fault:          fault,
	}, nil
}

// resolveActiveVaultPaths selects the immutable active generation when a
// restore exchange has been initialized. The caller must hold the shared
// restore-journal lease for the entire time it uses the returned paths. This
// reader never removes stages or orphaned files; any incomplete exchange
// inventory fails closed. Until the first exchange pointer exists, the
// existing personal-vault files remain the active legacy store.
func resolveActiveVaultPaths(ctx context.Context, root string, journal *fileRestoreJournalOperations) (activeVaultPaths, error) {
	return resolveActiveVaultPathsForPortableExport(ctx, root, journal, nil)
}

// resolveActiveVaultPathsForPortableExport uses the same read-only pointer and
// generation inspection as the normal resolver. A committed journal is
// accepted only when the caller has just re-read and authority-verified that
// exact journal while holding the shared vault lease. The ordinary product
// opener never passes a journal receipt here.
func resolveActiveVaultPathsForPortableExport(
	ctx context.Context,
	root string,
	journal *fileRestoreJournalOperations,
	verifiedCommitted *restoreTransactionJournal,
) (activeVaultPaths, error) {
	return resolveActiveVaultPathsWithVerifiedJournal(ctx, root, journal, verifiedCommitted, false)
}

// resolveActiveVaultPathsAfterRestoreRecovery accepts either the exact
// committed transaction or a prepared transaction whose prior generation was
// retained, but only after the caller has recovered and re-read that exact
// journal while holding the shared lease.
func resolveActiveVaultPathsAfterRestoreRecovery(
	ctx context.Context,
	root string,
	journal *fileRestoreJournalOperations,
	verifiedRecovery *restoreTransactionJournal,
) (activeVaultPaths, error) {
	return resolveActiveVaultPathsWithVerifiedJournal(ctx, root, journal, verifiedRecovery, true)
}

func resolveActiveVaultPathsWithVerifiedJournal(
	ctx context.Context,
	root string,
	journal *fileRestoreJournalOperations,
	verified *restoreTransactionJournal,
	allowPreparedPrior bool,
) (activeVaultPaths, error) {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return activeVaultPaths{}, ctx.Err()
		}
		return activeVaultPaths{}, ErrRestoreExchangeStateInvalid
	}
	if strings.TrimSpace(root) != root || root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return activeVaultPaths{}, ErrRestoreExchangePathInvalid
	}
	if journal == nil || !strings.EqualFold(root, journal.root) || (!journal.hasSharedLease() && !journal.hasActiveLease()) {
		return activeVaultPaths{}, ErrRestoreJournalLockRequired
	}
	operations, err := newFileRestoreExchangeOperations(root, journal, nil)
	if err != nil {
		return activeVaultPaths{}, err
	}
	vaultRoot := operations.vaultRoot
	legacy := activeVaultPaths{
		vaultRoot:    vaultRoot,
		databasePath: filepath.Join(vaultRoot, restoreExchangeDatabaseName),
		keyPath:      filepath.Join(vaultRoot, restoreExchangeKeyName),
	}
	info, err := os.Lstat(operations.exchangeRoot)
	if errors.Is(err, os.ErrNotExist) {
		if verified != nil {
			return activeVaultPaths{}, ErrRestoreRecoveryRequired
		}
		journalExists, journalErr := operations.restoreJournalExistsReadOnly()
		if journalErr != nil {
			return activeVaultPaths{}, journalErr
		}
		if journalExists {
			return activeVaultPaths{}, ErrRestoreRecoveryRequired
		}
		return legacy, nil
	}
	if err != nil {
		return activeVaultPaths{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return activeVaultPaths{}, ErrRestoreExchangePathInvalid
	}
	if err := verifyRestoreJournalDirectory(operations.exchangeRoot); err != nil {
		return activeVaultPaths{}, errors.Join(ErrRestoreExchangePathInvalid, err)
	}

	entries, err := os.ReadDir(operations.exchangeRoot)
	if err != nil {
		return activeVaultPaths{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	allowed := map[string]bool{restoreExchangeGenerations: true, restoreExchangeStateName: true}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 || !allowed[entry.Name()] {
			// In particular, a staged pointer is never opened as if it had
			// been durably published.
			return activeVaultPaths{}, ErrRestoreExchangeStateInvalid
		}
		if entry.Name() == restoreExchangeGenerations {
			if !entry.IsDir() {
				return activeVaultPaths{}, ErrRestoreExchangeStateInvalid
			}
		} else if entry.IsDir() {
			return activeVaultPaths{}, ErrRestoreExchangeStateInvalid
		}
		allowed[entry.Name()] = false
	}
	for _, remains := range allowed {
		if remains {
			return activeVaultPaths{}, ErrRestoreExchangeStateInvalid
		}
	}
	if err := verifyRestoreJournalDirectory(operations.generationsDir); err != nil {
		return activeVaultPaths{}, errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	encoded, exists, err := readRestoreExchangeFile(operations.statePath, maxRestoreExchangeStateSize)
	if err != nil || !exists {
		return activeVaultPaths{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	var state restoreExchangeState
	if err := strictjson.Decode(encoded, &state); err != nil || validateRestoreExchangeState(state) != nil {
		return activeVaultPaths{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	// This resolver runs while callers hold a shared lease. Candidate discard
	// recovery deletes exact quarantine copies and immutable generation files,
	// so only the exclusive setup path may resume it.
	if state.PendingCandidateDiscard != nil {
		return activeVaultPaths{}, ErrRestoreRecoveryRequired
	}
	active, err := operations.readGeneration(state.ActiveGenerationID)
	if err != nil {
		return activeVaultPaths{}, err
	}
	for _, candidateID := range sortedRestoreExchangeCandidateIDs(state.CandidateGeneration) {
		if err := ctx.Err(); err != nil {
			return activeVaultPaths{}, err
		}
		candidate, err := operations.readGeneration(state.CandidateGeneration[candidateID])
		if err != nil || candidate.VaultID != active.VaultID || candidate.ID == active.ID {
			return activeVaultPaths{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
	}
	if err := operations.validateGenerationInventory(state); err != nil {
		return activeVaultPaths{}, err
	}
	if verified == nil {
		if err := operations.verifyCompletedRestoreJournal(active); err != nil {
			return activeVaultPaths{}, err
		}
	} else if allowPreparedPrior {
		if err := operations.verifyRecoveredRestoreJournal(ctx, state, active, *verified); err != nil {
			return activeVaultPaths{}, err
		}
	} else if err := operations.verifyPortableExportJournalBinding(ctx, state, active, *verified); err != nil {
		return activeVaultPaths{}, err
	}
	activeDirectory := operations.generationPath(active.ID)
	return activeVaultPaths{
		vaultRoot:        vaultRoot,
		databasePath:     filepath.Join(activeDirectory, restoreExchangeDatabaseName),
		keyPath:          filepath.Join(activeDirectory, restoreExchangeKeyName),
		exchanged:        true,
		exchangeState:    state,
		activeGeneration: active,
		active: RestoreVaultState{
			VaultID: active.VaultID, BackupID: active.BackupID, SHA256: active.DatabaseSHA256,
			KeyEnvelopeSHA256: active.KeyEnvelopeSHA256, DeletionSequence: active.DeletionSequence,
		},
	}, nil
}

func (operations *FileRestoreExchangeOperations) verifyRecoveredRestoreJournal(
	ctx context.Context,
	state restoreExchangeState,
	active restoreExchangeGeneration,
	journal restoreTransactionJournal,
) error {
	if journal.Request.CandidateID == "" {
		return ErrRestoreRecoveryRequired
	}
	priorID, exists := state.CandidateGeneration[journal.Request.CandidateID]
	if !exists {
		return ErrRestoreRecoveryRequired
	}
	prior, err := operations.readGeneration(priorID)
	if err != nil {
		return errors.Join(ErrRestoreRecoveryRequired, err)
	}
	activeState := RestoreVaultState{
		VaultID: active.VaultID, BackupID: active.BackupID, SHA256: active.DatabaseSHA256,
		KeyEnvelopeSHA256: active.KeyEnvelopeSHA256, DeletionSequence: active.DeletionSequence,
	}
	activeCandidateState := RestoreCandidateState{
		VaultID: active.VaultID, BackupID: active.BackupID, SHA256: active.DatabaseSHA256,
		KeyEnvelopeSHA256: active.KeyEnvelopeSHA256, DeletionSequence: active.DeletionSequence,
	}
	candidateSlotState := RestoreCandidateState{
		VaultID: prior.VaultID, BackupID: prior.BackupID, SHA256: prior.DatabaseSHA256,
		KeyEnvelopeSHA256: prior.KeyEnvelopeSHA256, DeletionSequence: prior.DeletionSequence,
	}
	candidateSlotPriorState := RestoreVaultState{
		VaultID: prior.VaultID, BackupID: prior.BackupID, SHA256: prior.DatabaseSHA256,
		KeyEnvelopeSHA256: prior.KeyEnvelopeSHA256, DeletionSequence: prior.DeletionSequence,
	}
	switch journal.State {
	case restoreJournalCommitted:
		if activeCandidateState != journal.Candidate || candidateSlotPriorState != journal.Prior {
			return ErrRestoreRecoveryRequired
		}
	case restoreJournalPrepared:
		if activeState != journal.Prior || candidateSlotState != journal.Candidate {
			return ErrRestoreRecoveryRequired
		}
	default:
		return ErrRestoreRecoveryRequired
	}
	return ctx.Err()
}

func (operations *FileRestoreExchangeOperations) verifyPortableExportJournalBinding(
	ctx context.Context,
	state restoreExchangeState,
	active restoreExchangeGeneration,
	journal restoreTransactionJournal,
) error {
	if journal.State != restoreJournalCommitted || journal.Request.CandidateID == "" ||
		active.VaultID != journal.Candidate.VaultID || active.BackupID != journal.Candidate.BackupID ||
		active.DatabaseSHA256 != journal.Candidate.SHA256 || active.KeyEnvelopeSHA256 != journal.Candidate.KeyEnvelopeSHA256 ||
		active.DeletionSequence != journal.Candidate.DeletionSequence {
		return ErrRestoreRecoveryRequired
	}
	priorID, exists := state.CandidateGeneration[journal.Request.CandidateID]
	if !exists {
		return ErrRestoreRecoveryRequired
	}
	prior, err := operations.readGeneration(priorID)
	if err != nil || prior.VaultID != journal.Prior.VaultID || prior.BackupID != journal.Prior.BackupID ||
		prior.DatabaseSHA256 != journal.Prior.SHA256 || prior.KeyEnvelopeSHA256 != journal.Prior.KeyEnvelopeSHA256 ||
		prior.DeletionSequence != journal.Prior.DeletionSequence {
		return errors.Join(ErrRestoreRecoveryRequired, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) restoreJournalExistsReadOnly() (bool, error) {
	stageExists, err := restoreJournalPathExists(operations.journal.stagePath)
	if err != nil {
		return false, errors.Join(ErrRestoreJournalInvalid, err)
	}
	if stageExists {
		return false, ErrRestoreRecoveryRequired
	}
	_, exists, err := readRestoreExchangeFile(operations.journal.journalPath, maxRestoreJournalBytes)
	if err != nil {
		return false, errors.Join(ErrRestoreJournalInvalid, err)
	}
	return exists, nil
}

func (operations *FileRestoreExchangeOperations) verifyCompletedRestoreJournal(active restoreExchangeGeneration) error {
	stageExists, err := restoreJournalPathExists(operations.journal.stagePath)
	if err != nil || stageExists {
		return errors.Join(ErrRestoreRecoveryRequired, err)
	}
	encoded, exists, err := readRestoreExchangeFile(operations.journal.journalPath, maxRestoreJournalBytes)
	if err != nil {
		return errors.Join(ErrRestoreJournalInvalid, err)
	}
	if exists {
		if _, err := decodeRestoreJournal(encoded); err != nil {
			return errors.Join(ErrRestoreJournalInvalid, err)
		}
		// The current product opener has no injected checkpoint or consumed-
		// approval verifier. A committed journal cannot substitute for their
		// restart-time verification, so product access remains blocked until
		// the normal startup recovery composition runs those authorities.
		return ErrRestoreRecoveryRequired
	}
	if active.BackupID != "" {
		// A generation selected from a backup must retain its authenticated
		// restore receipt. A missing journal is data loss, not a clean state.
		return ErrRestoreRecoveryRequired
	}
	return nil
}

// resolveActiveGenerationReadOnly validates and returns the active immutable
// generation. It is intentionally a no-cleanup reader for callers holding the
// shared service-store lease.
func (operations *FileRestoreExchangeOperations) resolveActiveGenerationReadOnly(ctx context.Context) (string, bool, error) {
	if operations == nil || operations.journal == nil || !operations.journal.hasSharedLease() {
		return "", false, ErrRestoreJournalLockRequired
	}
	paths, err := resolveActiveVaultPaths(ctx, operations.root, operations.journal)
	if err != nil || !paths.exchanged {
		return "", false, err
	}
	return filepath.Dir(paths.databasePath), true, nil
}

// SeedInitialActive copies the already closed fixed vault into one immutable
// generation. The metadata comes from the composition boundary and must not be
// treated as an independent deletion checkpoint. It is a one-time setup step.
func (operations *FileRestoreExchangeOperations) SeedInitialActive(ctx context.Context, metadata RestoreVaultState) error {
	release, err := operations.acquireSetupLease(ctx)
	if err != nil {
		return err
	}
	defer release()
	return operations.seedInitialActiveLocked(ctx, metadata)
}

func (operations *FileRestoreExchangeOperations) seedInitialActiveLocked(ctx context.Context, metadata RestoreVaultState) error {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	if err := operations.requireNoRestoreTransaction(ctx); err != nil {
		return err
	}
	if !restoreTokenPattern.MatchString(metadata.VaultID) || !isRestoreSHA256(metadata.SHA256) {
		return ErrRestoreExchangeStateInvalid
	}
	if err := operations.ensureExchangeDirectories(); err != nil {
		return err
	}
	if exists, err := restoreJournalPathExists(operations.statePath); err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	} else if exists {
		return ErrRestoreReplay
	}
	if stageExists, err := restoreJournalPathExists(operations.stagePath); err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	} else if stageExists {
		// Initial seeding has no published pointer yet, and the restore journal
		// was checked above. A staged pointer is never authoritative; discard it
		// before rebuilding from the unchanged fixed legacy vault.
		if err := os.Remove(operations.stagePath); err != nil {
			return errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
	}
	if err := operations.cleanupUnreferencedGenerationArtifacts(ctx, nil); err != nil {
		return err
	}
	if err := verifyClosedProductVault(operations.vaultRoot); err != nil {
		return err
	}
	databasePath := filepath.Join(operations.vaultRoot, restoreExchangeDatabaseName)
	keyPath := filepath.Join(operations.vaultRoot, restoreExchangeKeyName)
	databaseDigest, databaseSize, err := hashRestoreExchangeFile(databasePath, maxRestoreExchangeFileBytes)
	if err != nil || databaseDigest != metadata.SHA256 {
		return errors.Join(ErrRestoreDigestMismatch, err)
	}
	keyDigest, keySize, err := hashRestoreExchangeFile(keyPath, restoreExchangeKeyEnvelopeLimit)
	if err != nil || keySize == 0 {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	generation, err := randomRestoreGeneration(metadata.VaultID, "", databaseDigest, keyDigest, metadata.DeletionSequence)
	if err != nil {
		return err
	}
	if err := operations.writeGeneration(ctx, generation, databasePath, keyPath, databaseSize, keySize); err != nil {
		return operations.handleUnreferencedGenerationError(generation.ID, err)
	}
	state := restoreExchangeState{
		Version: restoreExchangeVersion, ActiveGenerationID: generation.ID,
		CandidateGeneration: map[string]string{}, CandidateRoles: map[string]string{},
	}
	if err := operations.validateGenerationInventory(state); err != nil {
		return operations.handleUnreferencedGenerationError(generation.ID, err)
	}
	if err := operations.writeStateAtomic(ctx, state, false); err != nil {
		return operations.handleUnreferencedGenerationError(generation.ID, err)
	}
	return nil
}

// RegisterQuarantinedCandidate copies the exact fixed-path quarantine file
// under an immutable generation and binds it to the currently active key
// envelope. The caller-provided sequence is only metadata; Activate still
// requires the coordinator's separately verified checkpoint authority.
func (operations *FileRestoreExchangeOperations) RegisterQuarantinedCandidate(ctx context.Context, candidateID string, metadata RestoreCandidateState) error {
	release, err := operations.acquireSetupLease(ctx)
	if err != nil {
		return err
	}
	defer release()
	return operations.registerQuarantinedCandidateLocked(ctx, candidateID, metadata)
}

func (operations *FileRestoreExchangeOperations) registerQuarantinedCandidateLocked(ctx context.Context, candidateID string, metadata RestoreCandidateState) error {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	if err := operations.requireNoRestoreTransaction(ctx); err != nil {
		return err
	}
	if !restoreBackupIDPattern.MatchString(candidateID) || !restoreBackupIDPattern.MatchString(metadata.BackupID) ||
		!isRestoreSHA256(metadata.SHA256) || !isRestoreSHA256(metadata.KeyEnvelopeSHA256) {
		return ErrRestoreExchangeCandidate
	}
	state, active, err := operations.loadStateLocked(ctx)
	if err != nil {
		return err
	}
	if metadata.VaultID != active.VaultID || metadata.DeletionSequence < active.DeletionSequence || len(state.CandidateGeneration) >= maxRestoreExchangeCandidates {
		return ErrRestoreExchangeCandidate
	}
	if _, exists := state.CandidateGeneration[candidateID]; exists {
		return ErrRestoreReplay
	}
	quarantinePath := filepath.Join(operations.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+candidateID+".db")
	if filepath.Dir(quarantinePath) != filepath.Join(operations.vaultRoot, restoreExchangeQuarantine) {
		return ErrRestoreExchangePathInvalid
	}
	databaseDigest, databaseSize, err := hashRestoreExchangeFile(quarantinePath, maxRestoreExchangeFileBytes)
	if err != nil || databaseDigest != metadata.SHA256 {
		return errors.Join(ErrRestoreDigestMismatch, err)
	}
	activeDirectory := operations.generationPath(state.ActiveGenerationID)
	activeKeyPath := filepath.Join(activeDirectory, restoreExchangeKeyName)
	keyPath := filepath.Join(operations.vaultRoot, restoreExchangeQuarantine, restoreExchangeCandidatePrefix+candidateID+restoreExchangeCandidateKeySuffix)
	keyDigest, keySize, err := hashRestoreExchangeFile(keyPath, restoreExchangeKeyEnvelopeLimit)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		keyPath = activeKeyPath
		keyDigest, keySize, err = hashRestoreExchangeFile(keyPath, restoreExchangeKeyEnvelopeLimit)
	}
	if err != nil || keyDigest != metadata.KeyEnvelopeSHA256 {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	generation, err := randomRestoreGeneration(metadata.VaultID, metadata.BackupID, databaseDigest, keyDigest, metadata.DeletionSequence)
	if err != nil {
		return err
	}
	if err := operations.writeGeneration(ctx, generation, quarantinePath, keyPath, databaseSize, keySize); err != nil {
		return operations.handleUnreferencedGenerationError(generation.ID, err)
	}
	state.CandidateGeneration[candidateID] = generation.ID
	ensureRestoreExchangeCandidateRoles(&state)
	state.CandidateRoles[candidateID] = restoreCandidateRoleQuarantined
	if err := operations.validateGenerationInventory(state); err != nil {
		return operations.handleUnreferencedGenerationError(generation.ID, err)
	}
	if err := operations.writeStateAtomic(ctx, state, true); err != nil {
		return operations.handleUnreferencedGenerationError(generation.ID, err)
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) InspectActiveVault(ctx context.Context) (RestoreVaultState, error) {
	state, active, err := operations.loadStateLocked(ctx)
	if err != nil {
		return RestoreVaultState{}, err
	}
	if active.ID != state.ActiveGenerationID {
		return RestoreVaultState{}, ErrRestoreExchangeStateInvalid
	}
	return RestoreVaultState{
		VaultID: active.VaultID, BackupID: active.BackupID, SHA256: active.DatabaseSHA256,
		KeyEnvelopeSHA256: active.KeyEnvelopeSHA256, DeletionSequence: active.DeletionSequence,
	}, nil
}

func (operations *FileRestoreExchangeOperations) InspectCandidateVault(ctx context.Context, candidateID string) (RestoreCandidateState, error) {
	if !restoreBackupIDPattern.MatchString(candidateID) {
		return RestoreCandidateState{}, ErrRestoreExchangeCandidate
	}
	state, _, err := operations.loadStateLocked(ctx)
	if err != nil {
		return RestoreCandidateState{}, err
	}
	generationID, exists := state.CandidateGeneration[candidateID]
	if !exists {
		return RestoreCandidateState{}, ErrRestoreExchangeCandidate
	}
	generation, err := operations.readGeneration(generationID)
	if err != nil {
		return RestoreCandidateState{}, err
	}
	return RestoreCandidateState{
		VaultID:           generation.VaultID,
		BackupID:          generation.BackupID,
		SHA256:            generation.DatabaseSHA256,
		KeyEnvelopeSHA256: generation.KeyEnvelopeSHA256,
		DeletionSequence:  generation.DeletionSequence,
	}, nil
}

// InspectActiveAndCandidateDatabaseBytes returns the exact database file sizes
// for owner review while the caller holds the protected-store exclusive lease.
// Sizes are display metadata and deliberately stay out of the durable restore
// journal identity and replay comparisons.
func (operations *FileRestoreExchangeOperations) InspectActiveAndCandidateDatabaseBytes(
	ctx context.Context,
	candidateID string,
) (int64, int64, error) {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return 0, 0, err
	}
	if !restoreBackupIDPattern.MatchString(candidateID) {
		return 0, 0, ErrRestoreExchangeCandidate
	}
	state, active, err := operations.loadStateLocked(ctx)
	if err != nil {
		return 0, 0, err
	}
	candidateGenerationID, exists := state.CandidateGeneration[candidateID]
	if !exists {
		return 0, 0, ErrRestoreExchangeCandidate
	}
	candidate, err := operations.readGeneration(candidateGenerationID)
	if err != nil {
		return 0, 0, err
	}
	if active.databaseBytes <= 0 || candidate.databaseBytes <= 0 {
		return 0, 0, ErrRestoreExchangeStateInvalid
	}
	return active.databaseBytes, candidate.databaseBytes, nil
}

// ExchangeActiveAndCandidate atomically replaces one protected pointer file.
// Both complete generations remain immutable on disk: after publication, the
// selected candidate is active and the old active generation occupies the
// same candidate slot for exact coordinator recovery.
func (operations *FileRestoreExchangeOperations) ExchangeActiveAndCandidate(
	ctx context.Context,
	candidateID string,
	expectedPrior RestoreVaultState,
	expectedCandidate RestoreCandidateState,
) error {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	state, active, err := operations.loadStateLocked(ctx)
	if err != nil {
		return err
	}
	candidateIDOnDisk, exists := state.CandidateGeneration[candidateID]
	if !exists {
		return ErrRestoreDigestMismatch
	}
	activeState := RestoreVaultState{
		VaultID: active.VaultID, BackupID: active.BackupID, SHA256: active.DatabaseSHA256,
		KeyEnvelopeSHA256: active.KeyEnvelopeSHA256, DeletionSequence: active.DeletionSequence,
	}
	if activeState != expectedPrior {
		return ErrRestoreDigestMismatch
	}
	candidate, err := operations.readGeneration(candidateIDOnDisk)
	if err != nil {
		return err
	}
	candidateState := RestoreCandidateState{
		VaultID: candidate.VaultID, BackupID: candidate.BackupID, SHA256: candidate.DatabaseSHA256,
		KeyEnvelopeSHA256: candidate.KeyEnvelopeSHA256, DeletionSequence: candidate.DeletionSequence,
	}
	if candidate.BackupID != expectedCandidate.BackupID || candidate.VaultID != active.VaultID ||
		candidateState != expectedCandidate || candidate.ID == active.ID {
		return ErrRestoreDigestMismatch
	}
	if err := operations.requirePreparedRestoreTransaction(ctx, candidateID, active, candidate, expectedPrior, expectedCandidate); err != nil {
		return err
	}
	state.ActiveGenerationID = candidate.ID
	state.CandidateGeneration[candidateID] = active.ID
	ensureRestoreExchangeCandidateRoles(&state)
	state.CandidateRoles[candidateID] = restoreCandidateRoleDisplaced
	if err := operations.writeStateAtomic(ctx, state, true); err != nil {
		return fmt.Errorf("atomically publish selected restore generation: %w", err)
	}
	readback, activeAfter, err := operations.loadStateLocked(ctx)
	if err != nil {
		return err
	}
	priorAfter, err := operations.readGeneration(readback.CandidateGeneration[candidateID])
	if err != nil || readback.ActiveGenerationID != candidate.ID || activeAfter != candidate ||
		priorAfter != active || readback.CandidateGeneration[candidateID] != active.ID {
		return errors.Join(ErrRestoreStateUnknown, err)
	}
	return nil
}

// DiscardUnactivatedCandidate removes one exact, never-activated candidate.
// The caller must have obtained an owner-confirmed review for every field and
// hold an unqualified synthetic-only product flow. The durable intent lets a
// reopened service finish the same deletion without substituting another ID.
func (operations *FileRestoreExchangeOperations) DiscardUnactivatedCandidate(
	ctx context.Context,
	candidateID string,
	expected RestoreCandidateState,
	expectedQuarantineDatabaseSHA256 string,
	expectedQuarantineKeySHA256 string,
) error {
	release, err := operations.acquireSetupLease(ctx)
	if err != nil {
		return err
	}
	defer release()
	return operations.discardUnactivatedCandidateLocked(ctx, candidateID, expected, expectedQuarantineDatabaseSHA256, expectedQuarantineKeySHA256)
}

func (operations *FileRestoreExchangeOperations) discardUnactivatedCandidateLocked(
	ctx context.Context,
	candidateID string,
	expected RestoreCandidateState,
	expectedQuarantineDatabaseSHA256 string,
	expectedQuarantineKeySHA256 string,
) error {
	if !restoreBackupIDPattern.MatchString(candidateID) || !restoreBackupIDPattern.MatchString(expected.BackupID) ||
		!restoreTokenPattern.MatchString(expected.VaultID) || !isRestoreSHA256(expected.SHA256) ||
		!isRestoreSHA256(expected.KeyEnvelopeSHA256) || !isRestoreSHA256(expectedQuarantineDatabaseSHA256) ||
		(expectedQuarantineKeySHA256 != "" && !isRestoreSHA256(expectedQuarantineKeySHA256)) {
		return ErrRestoreExchangeCandidate
	}
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	if err := operations.requireNoRestoreTransaction(ctx); err != nil {
		return errors.Join(ErrRestoreReplay, err)
	}
	if err := requireNoPendingFullForget(ctx, operations.root); err != nil {
		return errors.Join(ErrRestoreRecoveryRequired, err)
	}
	state, active, err := operations.loadStateLocked(ctx)
	if err != nil {
		return err
	}
	if state.PendingCandidateDiscard != nil || restoreExchangeCandidateRole(state, candidateID) != restoreCandidateRoleQuarantined {
		return ErrRestoreExchangeCandidate
	}
	generationID, exists := state.CandidateGeneration[candidateID]
	if !exists || generationID == active.ID {
		return ErrRestoreExchangeCandidate
	}
	generation, err := operations.readGeneration(generationID)
	if err != nil || restoreCandidateStateFromGeneration(generation) != expected {
		return errors.Join(ErrRestoreDigestMismatch, err)
	}
	quarantineDirectory := filepath.Join(operations.vaultRoot, restoreExchangeQuarantine)
	if filepath.Dir(quarantineDirectory) != operations.vaultRoot || filepath.Base(quarantineDirectory) != restoreExchangeQuarantine {
		return ErrRestoreExchangePathInvalid
	}
	if err := verifyRestoreJournalDirectory(quarantineDirectory); err != nil {
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	if err := validateRestoreQuarantineInventory(quarantineDirectory); err != nil {
		return err
	}
	databasePath := filepath.Join(quarantineDirectory, restoreExchangeCandidatePrefix+candidateID+".db")
	keyPath := filepath.Join(quarantineDirectory, restoreExchangeCandidatePrefix+candidateID+restoreExchangeCandidateKeySuffix)
	if filepath.Dir(databasePath) != quarantineDirectory || filepath.Dir(keyPath) != quarantineDirectory {
		return ErrRestoreExchangePathInvalid
	}
	databaseSHA, databaseBytes, err := hashRestoreExchangeFile(databasePath, maxRestoreExchangeFileBytes)
	if err != nil || databaseSHA != expectedQuarantineDatabaseSHA256 || databaseSHA != generation.DatabaseSHA256 || databaseBytes != generation.databaseBytes {
		return errors.Join(ErrRestoreDigestMismatch, err)
	}
	keyPresent, err := restoreExchangeFileExists(keyPath)
	if err != nil {
		return err
	}
	keySHA := ""
	keyBytes := int64(0)
	if keyPresent {
		keySHA, keyBytes, err = hashRestoreExchangeFile(keyPath, restoreExchangeKeyEnvelopeLimit)
		if err != nil || keySHA != expected.KeyEnvelopeSHA256 ||
			expectedQuarantineKeySHA256 == "" || keySHA != expectedQuarantineKeySHA256 ||
			keyBytes != generation.keyBytes {
			return errors.Join(ErrRestoreDigestMismatch, err)
		}
	} else if expectedQuarantineKeySHA256 != "" || generation.KeyEnvelopeSHA256 != active.KeyEnvelopeSHA256 {
		return ErrRestoreDigestMismatch
	}
	manifestSHA, manifestBytes, err := hashRestoreExchangeFile(filepath.Join(operations.generationPath(generationID), restoreExchangeManifestName), 8<<10)
	if err != nil {
		return err
	}
	intent := &restoreCandidateDiscardIntent{
		CandidateID: candidateID, GenerationID: generationID,
		QuarantineDatabaseSHA256: databaseSHA, QuarantineDatabaseBytes: databaseBytes,
		QuarantineKeyPresent: keyPresent, QuarantineKeySHA256: keySHA, QuarantineKeyBytes: keyBytes,
		GenerationDatabaseSHA256: generation.DatabaseSHA256, GenerationDatabaseBytes: generation.databaseBytes,
		GenerationKeySHA256: generation.KeyEnvelopeSHA256, GenerationKeyBytes: generation.keyBytes,
		GenerationManifestSHA256: manifestSHA, GenerationManifestBytes: manifestBytes,
	}
	state.PendingCandidateDiscard = intent
	if err := operations.writeStateAtomic(ctx, state, true); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-candidate-discard-intent"); err != nil {
		return err
	}
	return operations.recoverPendingCandidateDiscard(ctx, &state)
}

func (operations *FileRestoreExchangeOperations) recoverPendingCandidateDiscard(
	ctx context.Context,
	state *restoreExchangeState,
) error {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	if state == nil || state.PendingCandidateDiscard == nil {
		return nil
	}
	intent := *state.PendingCandidateDiscard
	if err := validateRestoreExchangeState(*state); err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	active, err := operations.readGeneration(state.ActiveGenerationID)
	if err != nil || active.ID == intent.GenerationID || state.CandidateGeneration[intent.CandidateID] != intent.GenerationID {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if restoreExchangeCandidateRole(*state, intent.CandidateID) != restoreCandidateRoleQuarantined {
		return ErrRestoreExchangeStateInvalid
	}
	quarantineDirectory := filepath.Join(operations.vaultRoot, restoreExchangeQuarantine)
	if err := verifyRestoreJournalDirectory(quarantineDirectory); err != nil {
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	if err := validateRestoreQuarantineInventoryForDiscard(quarantineDirectory, &intent); err != nil {
		return err
	}
	databasePath := filepath.Join(quarantineDirectory, restoreExchangeCandidatePrefix+intent.CandidateID+".db")
	if err := removeRestoreExchangeFileIfExact(databasePath, intent.QuarantineDatabaseSHA256, intent.QuarantineDatabaseBytes, maxRestoreExchangeFileBytes); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-candidate-discard-database"); err != nil {
		return err
	}
	keyPath := filepath.Join(quarantineDirectory, restoreExchangeCandidatePrefix+intent.CandidateID+restoreExchangeCandidateKeySuffix)
	if intent.QuarantineKeyPresent {
		if err := removeRestoreExchangeFileIfExact(keyPath, intent.QuarantineKeySHA256, intent.QuarantineKeyBytes, restoreExchangeKeyEnvelopeLimit); err != nil {
			return err
		}
	} else if exists, err := restoreExchangeFileExists(keyPath); err != nil || exists {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if err := operations.injectRestoreExchangeFault("after-candidate-discard-key"); err != nil {
		return err
	}
	if err := removePendingRestoreGeneration(operations, intent); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-candidate-discard-generation"); err != nil {
		return err
	}
	delete(state.CandidateGeneration, intent.CandidateID)
	delete(state.CandidateRoles, intent.CandidateID)
	state.PendingCandidateDiscard = nil
	if err := operations.writeStateAtomic(ctx, *state, true); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-candidate-discard-pointer"); err != nil {
		return err
	}
	return nil
}

func restoreCandidateStateFromGeneration(generation restoreExchangeGeneration) RestoreCandidateState {
	return RestoreCandidateState{
		VaultID: generation.VaultID, BackupID: generation.BackupID,
		SHA256: generation.DatabaseSHA256, KeyEnvelopeSHA256: generation.KeyEnvelopeSHA256,
		DeletionSequence: generation.DeletionSequence,
	}
}

func removeRestoreExchangeFileIfExact(path, expectedSHA256 string, expectedSize, limit int64) error {
	exists, err := restoreExchangeFileExists(path)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	digest, size, err := hashRestoreExchangeFile(path, limit)
	if err != nil || digest != expectedSHA256 || size != expectedSize {
		return errors.Join(ErrRestoreDigestMismatch, err)
	}
	if err := os.Remove(path); err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	return nil
}

func removePendingRestoreGeneration(operations *FileRestoreExchangeOperations, intent restoreCandidateDiscardIntent) error {
	generationPath := operations.generationPath(intent.GenerationID)
	exists, err := restoreExchangeFileExists(generationPath)
	if err != nil || !exists {
		return err
	}
	if filepath.Dir(generationPath) != operations.generationsDir || filepath.Base(generationPath) != "generation-"+intent.GenerationID {
		return ErrRestoreExchangePathInvalid
	}
	if err := verifyRestoreJournalDirectory(generationPath); err != nil {
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	entries, err := os.ReadDir(generationPath)
	if err != nil || len(entries) > 3 {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	allowed := map[string]bool{
		restoreExchangeDatabaseName: true,
		restoreExchangeKeyName:      true,
		restoreExchangeManifestName: true,
	}
	var databasePresent, keyPresent, manifestPresent bool
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !allowed[entry.Name()] {
			return ErrRestoreExchangeStateInvalid
		}
		allowed[entry.Name()] = false
		path := filepath.Join(generationPath, entry.Name())
		switch entry.Name() {
		case restoreExchangeDatabaseName:
			databasePresent = true
			digest, size, hashErr := hashRestoreExchangeFile(path, maxRestoreExchangeFileBytes)
			if hashErr != nil || digest != intent.GenerationDatabaseSHA256 || size != intent.GenerationDatabaseBytes {
				return errors.Join(ErrRestoreDigestMismatch, hashErr)
			}
		case restoreExchangeKeyName:
			keyPresent = true
			digest, size, hashErr := hashRestoreExchangeFile(path, restoreExchangeKeyEnvelopeLimit)
			if hashErr != nil || digest != intent.GenerationKeySHA256 || size != intent.GenerationKeyBytes {
				return errors.Join(ErrRestoreDigestMismatch, hashErr)
			}
		case restoreExchangeManifestName:
			manifestPresent = true
			digest, _, hashErr := hashRestoreExchangeFile(path, 8<<10)
			if hashErr != nil || digest != intent.GenerationManifestSHA256 {
				return errors.Join(ErrRestoreDigestMismatch, hashErr)
			}
			encoded, readExists, readErr := readRestoreExchangeFile(path, 8<<10)
			var generation restoreExchangeGeneration
			if readErr != nil || !readExists || strictjson.Decode(encoded, &generation) != nil ||
				validateRestoreExchangeGeneration(generation) != nil || generation.ID != intent.GenerationID ||
				generation.DatabaseSHA256 != intent.GenerationDatabaseSHA256 ||
				generation.KeyEnvelopeSHA256 != intent.GenerationKeySHA256 {
				return errors.Join(ErrRestoreExchangeStateInvalid, readErr)
			}
		}
	}
	if !manifestPresent && (databasePresent || keyPresent) {
		return ErrRestoreExchangeStateInvalid
	}
	if err := removeRestoreExchangeFileIfExact(
		filepath.Join(generationPath, restoreExchangeDatabaseName),
		intent.GenerationDatabaseSHA256, intent.GenerationDatabaseBytes, maxRestoreExchangeFileBytes,
	); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-candidate-discard-generation-database"); err != nil {
		return err
	}
	if err := removeRestoreExchangeFileIfExact(
		filepath.Join(generationPath, restoreExchangeKeyName),
		intent.GenerationKeySHA256, intent.GenerationKeyBytes, restoreExchangeKeyEnvelopeLimit,
	); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-candidate-discard-generation-key"); err != nil {
		return err
	}
	if err := removeRestoreExchangeFileIfExact(
		filepath.Join(generationPath, restoreExchangeManifestName),
		intent.GenerationManifestSHA256, intent.GenerationManifestBytes, 8<<10,
	); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-candidate-discard-generation-manifest"); err != nil {
		return err
	}
	remaining, err := os.ReadDir(generationPath)
	if err != nil || len(remaining) != 0 {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if err := os.Remove(generationPath); err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if exists, err := restoreExchangeFileExists(generationPath); err != nil || exists {
		return errors.Join(ErrRestoreStateUnknown, err)
	}
	return operations.injectRestoreExchangeFault("after-candidate-discard-generation-directory")
}

func restoreExchangeFileExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return false, nil
	}
	return err == nil, err
}

func (operations *FileRestoreExchangeOperations) ensureExchangeDirectories() error {
	if err := verifyRestoreJournalDirectory(operations.root); err != nil {
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	for _, directory := range []string{operations.exchangeRoot, operations.generationsDir} {
		if _, err := os.Lstat(directory); errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return fmt.Errorf("create protected restore exchange directory: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("inspect protected restore exchange directory: %w", err)
		}
		if err := verifyRestoreJournalDirectory(directory); err != nil {
			return errors.Join(ErrRestoreExchangePathInvalid, err)
		}
	}
	entries, err := os.ReadDir(operations.exchangeRoot)
	if err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 || entry.IsDir() && entry.Name() != restoreExchangeGenerations ||
			!entry.IsDir() && entry.Name() != restoreExchangeStateName && entry.Name() != restoreExchangeStageName {
			return ErrRestoreExchangeStateInvalid
		}
		if entry.Name() == restoreExchangeGenerations && !entry.IsDir() {
			return ErrRestoreExchangeStateInvalid
		}
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) loadStateLocked(ctx context.Context) (restoreExchangeState, restoreExchangeGeneration, error) {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return restoreExchangeState{}, restoreExchangeGeneration{}, err
	}
	if err := operations.ensureExchangeDirectories(); err != nil {
		return restoreExchangeState{}, restoreExchangeGeneration{}, err
	}
	if exists, err := restoreJournalPathExists(operations.stagePath); err != nil {
		return restoreExchangeState{}, restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	} else if exists {
		// The staging file is never authoritative. A complete old state or a
		// complete newly published state remains the single active pointer.
		if err := os.Remove(operations.stagePath); err != nil {
			return restoreExchangeState{}, restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
	}
	encoded, exists, err := readRestoreExchangeFile(operations.statePath, maxRestoreExchangeStateSize)
	if err != nil {
		return restoreExchangeState{}, restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if !exists {
		if err := operations.cleanupUnreferencedGenerationArtifacts(ctx, nil); err != nil {
			return restoreExchangeState{}, restoreExchangeGeneration{}, err
		}
		return restoreExchangeState{}, restoreExchangeGeneration{}, ErrRestoreExchangeStateInvalid
	}
	var state restoreExchangeState
	if err := strictjson.Decode(encoded, &state); err != nil || validateRestoreExchangeState(state) != nil {
		return restoreExchangeState{}, restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	active, err := operations.readGeneration(state.ActiveGenerationID)
	if err != nil {
		return restoreExchangeState{}, restoreExchangeGeneration{}, err
	}
	if state.PendingCandidateDiscard != nil {
		if err := operations.recoverPendingCandidateDiscard(ctx, &state); err != nil {
			return restoreExchangeState{}, restoreExchangeGeneration{}, err
		}
	}
	for _, candidateID := range sortedRestoreExchangeCandidateIDs(state.CandidateGeneration) {
		candidate, err := operations.readGeneration(state.CandidateGeneration[candidateID])
		if err != nil || candidate.VaultID != active.VaultID || candidate.ID == active.ID {
			return restoreExchangeState{}, restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
	}
	if err := operations.cleanupUnreferencedGenerationArtifacts(ctx, &state); err != nil {
		return restoreExchangeState{}, restoreExchangeGeneration{}, err
	}
	if err := operations.validateGenerationInventory(state); err != nil {
		return restoreExchangeState{}, restoreExchangeGeneration{}, err
	}
	return state, active, nil
}

func (operations *FileRestoreExchangeOperations) validateGenerationInventory(state restoreExchangeState) error {
	entries, err := os.ReadDir(operations.generationsDir)
	if err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	referenced := map[string]bool{state.ActiveGenerationID: true}
	for _, generationID := range state.CandidateGeneration {
		if referenced[generationID] {
			return ErrRestoreExchangeStateInvalid
		}
		referenced[generationID] = true
	}
	if len(entries) != len(referenced) {
		return ErrRestoreExchangeStateInvalid
	}
	var inventoryBytes int64
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !strings.HasPrefix(entry.Name(), "generation-") {
			return ErrRestoreExchangeStateInvalid
		}
		id := strings.TrimPrefix(entry.Name(), "generation-")
		if !restoreBackupIDPattern.MatchString(id) || !referenced[id] {
			return ErrRestoreExchangeStateInvalid
		}
		if err := verifyRestoreJournalDirectory(filepath.Join(operations.generationsDir, entry.Name())); err != nil {
			return errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
		generation, err := operations.readGeneration(id)
		if err != nil {
			return err
		}
		inventoryBytes += generation.databaseBytes + generation.keyBytes
		if inventoryBytes > maxRestoreExchangeInventorySize {
			return ErrRestoreExchangeStateInvalid
		}
	}
	return nil
}

// cleanupUnreferencedGenerationArtifacts removes only canonical stage or
// complete generation directories not referenced by a validated pointer. With
// no pointer, it is used only while seeding the first active generation. The
// caller must hold the exclusive store lease.
func (operations *FileRestoreExchangeOperations) cleanupUnreferencedGenerationArtifacts(ctx context.Context, state *restoreExchangeState) error {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	entries, err := os.ReadDir(operations.generationsDir)
	if err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if len(entries) > maxRestoreExchangeCandidates*2+2 {
		return ErrRestoreExchangeStateInvalid
	}
	referenced := make(map[string]bool)
	if state != nil {
		referenced[state.ActiveGenerationID] = true
		for _, generationID := range state.CandidateGeneration {
			referenced[generationID] = true
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
			return ErrRestoreExchangeStateInvalid
		}
		if strings.HasPrefix(name, ".generation-stage-") {
			id := strings.TrimPrefix(name, ".generation-stage-")
			if !restoreBackupIDPattern.MatchString(id) {
				return ErrRestoreExchangeStateInvalid
			}
			stageDirectory := filepath.Join(operations.generationsDir, name)
			if err := validateInterruptedGenerationStage(stageDirectory); err != nil {
				return errors.Join(ErrRestoreExchangeStateInvalid, err)
			}
			if err := os.RemoveAll(stageDirectory); err != nil {
				return errors.Join(ErrRestoreExchangeStateInvalid, err)
			}
			continue
		}
		if !strings.HasPrefix(name, "generation-") {
			return ErrRestoreExchangeStateInvalid
		}
		id := strings.TrimPrefix(name, "generation-")
		if !restoreBackupIDPattern.MatchString(id) {
			return ErrRestoreExchangeStateInvalid
		}
		if referenced[id] {
			continue
		}
		if _, err := operations.readGeneration(id); err != nil {
			return errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
		if err := os.RemoveAll(operations.generationPath(id)); err != nil {
			return errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
	}
	return nil
}

func validateInterruptedGenerationStage(directory string) error {
	if err := verifyRestoreJournalDirectory(directory); err != nil {
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) > 3 {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	limits := map[string]int64{
		restoreExchangeDatabaseName: maxRestoreExchangeFileBytes,
		restoreExchangeKeyName:      restoreExchangeKeyEnvelopeLimit,
		restoreExchangeManifestName: 8 << 10,
	}
	for _, entry := range entries {
		limit, allowed := limits[entry.Name()]
		if !allowed || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return ErrRestoreExchangeStateInvalid
		}
		file, information, err := openRestoreJournalFile(filepath.Join(directory, entry.Name()), windows.FILE_READ_ATTRIBUTES,
			windows.FILE_SHARE_READ, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT)
		if err != nil {
			return errors.Join(ErrRestoreExchangePathInvalid, err)
		}
		validationErr := validateRestoreJournalFileInformation(information, true)
		fileSize := restoreJournalFileSize(information)
		closeErr := file.Close()
		if err := errors.Join(validationErr, closeErr); err != nil || fileSize > limit {
			return errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) readGeneration(generationID string) (restoreExchangeGeneration, error) {
	if !restoreBackupIDPattern.MatchString(generationID) {
		return restoreExchangeGeneration{}, ErrRestoreExchangeStateInvalid
	}
	directory := operations.generationPath(generationID)
	if err := verifyRestoreJournalDirectory(directory); err != nil {
		return restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 3 {
		return restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	allowed := map[string]bool{restoreExchangeDatabaseName: true, restoreExchangeKeyName: true, restoreExchangeManifestName: true}
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !allowed[entry.Name()] {
			return restoreExchangeGeneration{}, ErrRestoreExchangeStateInvalid
		}
		allowed[entry.Name()] = false
	}
	for _, remains := range allowed {
		if remains {
			return restoreExchangeGeneration{}, ErrRestoreExchangeStateInvalid
		}
	}
	manifestBytes, exists, err := readRestoreExchangeFile(filepath.Join(directory, restoreExchangeManifestName), 8<<10)
	if err != nil || !exists {
		return restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	var generation restoreExchangeGeneration
	if err := strictjson.Decode(manifestBytes, &generation); err != nil || validateRestoreExchangeGeneration(generation) != nil || generation.ID != generationID {
		return restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	databaseDigest, databaseSize, err := hashRestoreExchangeFile(filepath.Join(directory, restoreExchangeDatabaseName), maxRestoreExchangeFileBytes)
	if err != nil || databaseDigest != generation.DatabaseSHA256 || databaseSize == 0 {
		return restoreExchangeGeneration{}, errors.Join(ErrRestoreDigestMismatch, err)
	}
	keyDigest, keySize, err := hashRestoreExchangeFile(filepath.Join(directory, restoreExchangeKeyName), restoreExchangeKeyEnvelopeLimit)
	if err != nil || keyDigest != generation.KeyEnvelopeSHA256 || keySize == 0 {
		return restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	generation.databaseBytes = databaseSize
	generation.keyBytes = keySize
	return generation, nil
}

func (operations *FileRestoreExchangeOperations) writeGeneration(ctx context.Context, generation restoreExchangeGeneration, sourceDatabasePath, sourceKeyPath string, databaseSize, keySize int64) (resultErr error) {
	if ctx == nil || validateRestoreExchangeGeneration(generation) != nil {
		return ErrRestoreExchangeStateInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := operations.ensureExchangeDirectories(); err != nil {
		return err
	}
	stageName := ".generation-stage-" + generation.ID
	stageDirectory := filepath.Join(operations.generationsDir, stageName)
	finalDirectory := operations.generationPath(generation.ID)
	if filepath.Dir(stageDirectory) != operations.generationsDir || filepath.Dir(finalDirectory) != operations.generationsDir {
		return ErrRestoreExchangePathInvalid
	}
	if err := os.Mkdir(stageDirectory, 0o700); err != nil {
		return fmt.Errorf("create protected restore generation staging directory: %w", err)
	}
	published := false
	preserveStage := false
	defer func() {
		if published || preserveStage {
			return
		}
		if err := verifyRestoreJournalDirectory(stageDirectory); err == nil {
			resultErr = errors.Join(resultErr, os.RemoveAll(stageDirectory))
		}
	}()
	if err := operations.injectRestoreExchangeFault("after-generation-stage-create"); err != nil {
		preserveStage = errors.Is(err, errRestoreExchangeCrashSimulated)
		return err
	}
	if err := copyRestoreExchangeFile(ctx, sourceDatabasePath, filepath.Join(stageDirectory, restoreExchangeDatabaseName), databaseSize, maxRestoreExchangeFileBytes); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-generation-database-copy"); err != nil {
		preserveStage = errors.Is(err, errRestoreExchangeCrashSimulated)
		return err
	}
	if err := copyRestoreExchangeFile(ctx, sourceKeyPath, filepath.Join(stageDirectory, restoreExchangeKeyName), keySize, restoreExchangeKeyEnvelopeLimit); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-generation-key-copy"); err != nil {
		preserveStage = errors.Is(err, errRestoreExchangeCrashSimulated)
		return err
	}
	manifest, err := json.Marshal(generation)
	if err != nil {
		return err
	}
	if err := createAndSyncRestoreExchangeFile(ctx, filepath.Join(stageDirectory, restoreExchangeManifestName), manifest); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("after-generation-manifest-flush"); err != nil {
		preserveStage = errors.Is(err, errRestoreExchangeCrashSimulated)
		return err
	}
	if err := verifyRestoreJournalDirectory(stageDirectory); err != nil {
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	stagePointer, err := windows.UTF16PtrFromString(stageDirectory)
	if err != nil {
		return ErrRestoreExchangePathInvalid
	}
	finalPointer, err := windows.UTF16PtrFromString(finalDirectory)
	if err != nil {
		return ErrRestoreExchangePathInvalid
	}
	if err := windows.MoveFileEx(stagePointer, finalPointer, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return fmt.Errorf("publish immutable protected restore generation: %w", err)
	}
	published = true
	if err := operations.injectRestoreExchangeFault("after-generation-directory-publish"); err != nil {
		return err
	}
	if _, err := operations.readGeneration(generation.ID); err != nil {
		return err
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) generationPath(id string) string {
	return filepath.Join(operations.generationsDir, "generation-"+id)
}

func (operations *FileRestoreExchangeOperations) removeUnreferencedGeneration(generationID string) error {
	if !restoreBackupIDPattern.MatchString(generationID) {
		return ErrRestoreExchangePathInvalid
	}
	encoded, exists, err := readRestoreExchangeFile(operations.statePath, maxRestoreExchangeStateSize)
	if err != nil {
		return err
	}
	if exists {
		var state restoreExchangeState
		if err := strictjson.Decode(encoded, &state); err != nil || validateRestoreExchangeState(state) != nil {
			return errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
		if state.ActiveGenerationID == generationID {
			return nil
		}
		for _, referencedID := range state.CandidateGeneration {
			if referencedID == generationID {
				return nil
			}
		}
	}
	path := operations.generationPath(generationID)
	if err := verifyRestoreJournalDirectory(path); err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return nil
		}
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	return os.RemoveAll(path)
}

func (operations *FileRestoreExchangeOperations) handleUnreferencedGenerationError(generationID string, cause error) error {
	if errors.Is(cause, errRestoreExchangeCrashSimulated) {
		return cause
	}
	return errors.Join(cause, operations.removeUnreferencedGeneration(generationID))
}

func (operations *FileRestoreExchangeOperations) writeStateAtomic(ctx context.Context, state restoreExchangeState, replace bool) (resultErr error) {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	if err := validateRestoreExchangeState(state); err != nil {
		return err
	}
	if err := operations.validateGenerationInventory(state); err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	return operations.writeStatePointerAtomic(ctx, state, replace)
}

// writeStateAtomicAfterFullForget publishes one complete replacement
// generation set while keeping the previously authoritative generations in
// place until the new pointer is durable. The caller must already have
// validated every rewritten encrypted database and hold the exclusive lease.
func (operations *FileRestoreExchangeOperations) writeStateAtomicAfterFullForget(
	ctx context.Context,
	current restoreExchangeState,
	next restoreExchangeState,
) error {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	if err := validateRestoreExchangeState(current); err != nil {
		return err
	}
	if err := validateRestoreExchangeState(next); err != nil {
		return err
	}
	encodedCurrent, exists, err := readRestoreExchangeFile(operations.statePath, maxRestoreExchangeStateSize)
	if err != nil || !exists {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	canonicalCurrent, err := json.Marshal(current)
	if err != nil || !equalRestoreJournalBytes(encodedCurrent, canonicalCurrent) {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if len(current.CandidateGeneration) != len(next.CandidateGeneration) {
		return ErrRestoreExchangeStateInvalid
	}
	for slotID := range current.CandidateGeneration {
		if _, exists := next.CandidateGeneration[slotID]; !exists {
			return ErrRestoreExchangeStateInvalid
		}
	}
	if err := operations.validateFullForgetGenerationUnion(current, next); err != nil {
		return err
	}
	return operations.writeStatePointerAtomic(ctx, next, true)
}

func (operations *FileRestoreExchangeOperations) validateFullForgetGenerationUnion(
	current restoreExchangeState,
	next restoreExchangeState,
) error {
	referenced := map[string]bool{current.ActiveGenerationID: true, next.ActiveGenerationID: true}
	for _, generationID := range current.CandidateGeneration {
		referenced[generationID] = true
	}
	for _, generationID := range next.CandidateGeneration {
		referenced[generationID] = true
	}
	entries, err := os.ReadDir(operations.generationsDir)
	if err != nil || len(entries) != len(referenced) {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	var inventoryBytes int64
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !strings.HasPrefix(entry.Name(), "generation-") {
			return ErrRestoreExchangeStateInvalid
		}
		generationID := strings.TrimPrefix(entry.Name(), "generation-")
		if !restoreBackupIDPattern.MatchString(generationID) || !referenced[generationID] {
			return ErrRestoreExchangeStateInvalid
		}
		generation, err := operations.readGeneration(generationID)
		if err != nil {
			return err
		}
		inventoryBytes += generation.databaseBytes + generation.keyBytes
		if inventoryBytes > 2*maxRestoreExchangeInventorySize {
			return ErrRestoreExchangeStateInvalid
		}
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) writeStatePointerAtomic(ctx context.Context, state restoreExchangeState, replace bool) (resultErr error) {
	if err := operations.requireExclusiveLease(ctx); err != nil {
		return err
	}
	if err := validateRestoreExchangeState(state); err != nil {
		return err
	}
	encoded, err := json.Marshal(state)
	if err != nil || len(encoded) == 0 || len(encoded) > maxRestoreExchangeStateSize {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if exists, err := restoreJournalPathExists(operations.stagePath); err != nil {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	} else if exists {
		return ErrRestoreExchangeStateInvalid
	}
	stateExists, err := restoreJournalPathExists(operations.statePath)
	if err != nil || (replace != stateExists) {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	if err := operations.injectRestoreExchangeFault("before-state-stage-create"); err != nil {
		return err
	}
	stagePointer, err := windows.UTF16PtrFromString(operations.stagePath)
	if err != nil {
		return ErrRestoreExchangePathInvalid
	}
	handle, err := windows.CreateFile(stagePointer, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		return fmt.Errorf("create restore exchange state staging file: %w", err)
	}
	file := os.NewFile(uintptr(handle), operations.stagePath)
	if file == nil {
		return errors.Join(ErrRestoreExchangePathInvalid, windows.CloseHandle(handle))
	}
	if err := operations.injectRestoreExchangeFault("after-state-stage-create"); err != nil {
		return errors.Join(err, file.Close())
	}
	written, writeErr := file.Write(encoded)
	if writeErr == nil && written != len(encoded) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = ctx.Err()
	}
	if writeErr == nil {
		writeErr = operations.injectRestoreExchangeFault("after-state-stage-write")
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if writeErr == nil {
		writeErr = operations.injectRestoreExchangeFault("after-state-stage-sync")
	}
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := operations.injectRestoreExchangeFault("before-state-replace"); err != nil {
		return err
	}
	statePointer, err := windows.UTF16PtrFromString(operations.statePath)
	if err != nil {
		return ErrRestoreExchangePathInvalid
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if replace {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	if err := windows.MoveFileEx(stagePointer, statePointer, flags); err != nil {
		return fmt.Errorf("atomically replace restore exchange active pointer: %w", err)
	}
	if err := operations.injectRestoreExchangeFault("after-state-replace"); err != nil {
		return err
	}
	readback, exists, err := readRestoreExchangeFile(operations.statePath, maxRestoreExchangeStateSize)
	if err != nil || !exists || !equalRestoreJournalBytes(readback, encoded) {
		return errors.Join(ErrRestoreExchangeStateInvalid, err, errors.New("restore exchange active pointer readback did not match"))
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) injectRestoreExchangeFault(boundary string) error {
	if operations.fault == nil {
		return nil
	}
	return operations.fault(boundary)
}

func (operations *FileRestoreExchangeOperations) acquireSetupLease(ctx context.Context) (func(), error) {
	if operations == nil || operations.journal == nil || ctx == nil {
		return nil, ErrRestoreExchangePathInvalid
	}
	release, err := operations.journal.AcquireExclusive(ctx)
	if err != nil {
		return nil, err
	}
	if release == nil {
		return nil, ErrRestoreAuthorityUnavailable
	}
	return release, nil
}

func (operations *FileRestoreExchangeOperations) requireNoRestoreTransaction(ctx context.Context) error {
	_, exists, err := operations.journal.ReadJournal(ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrRestoreReplay
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) requirePreparedRestoreTransaction(
	ctx context.Context,
	candidateID string,
	prior, candidate restoreExchangeGeneration,
	expectedPrior RestoreVaultState,
	expectedCandidate RestoreCandidateState,
) error {
	encoded, exists, err := operations.journal.ReadJournal(ctx)
	if err != nil || !exists {
		return errors.Join(ErrRestoreApprovalInvalid, err)
	}
	journal, err := decodeRestoreJournal(encoded)
	if err != nil {
		return err
	}
	priorState := RestoreVaultState{
		VaultID: prior.VaultID, BackupID: prior.BackupID, SHA256: prior.DatabaseSHA256,
		KeyEnvelopeSHA256: prior.KeyEnvelopeSHA256, DeletionSequence: prior.DeletionSequence,
	}
	candidateState := RestoreCandidateState{
		VaultID: candidate.VaultID, BackupID: candidate.BackupID, SHA256: candidate.DatabaseSHA256,
		KeyEnvelopeSHA256: candidate.KeyEnvelopeSHA256, DeletionSequence: candidate.DeletionSequence,
	}
	if journal.State != restoreJournalPrepared || journal.Request.CandidateID != candidateID ||
		journal.Request.BackupID != expectedCandidate.BackupID ||
		journal.Request.VaultID != prior.VaultID || journal.Request.ExpectedActiveSHA256 != expectedPrior.SHA256 ||
		journal.Request.BackupSHA256 != expectedCandidate.SHA256 || journal.Prior != expectedPrior ||
		journal.Candidate != expectedCandidate || priorState != expectedPrior || candidateState != expectedCandidate ||
		journal.Checkpoint.Sequence != expectedCandidate.DeletionSequence || journal.Checkpoint.VaultSHA256 != expectedCandidate.SHA256 {
		return ErrRestoreApprovalInvalid
	}
	return nil
}

func (operations *FileRestoreExchangeOperations) requireExclusiveLease(ctx context.Context) error {
	if operations == nil || ctx == nil || ctx.Err() != nil {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrRestoreExchangePathInvalid
	}
	if operations.journal == nil || !operations.journal.hasActiveLease() {
		return ErrRestoreExchangeLockRequired
	}
	return nil
}

func validateRestoreExchangeState(state restoreExchangeState) error {
	if state.Version != restoreExchangeVersion || !restoreBackupIDPattern.MatchString(state.ActiveGenerationID) ||
		state.CandidateGeneration == nil || len(state.CandidateGeneration) > maxRestoreExchangeCandidates ||
		(state.CandidateRoles != nil && len(state.CandidateRoles) != len(state.CandidateGeneration)) {
		return ErrRestoreExchangeStateInvalid
	}
	seen := map[string]bool{state.ActiveGenerationID: true}
	for candidateID, generationID := range state.CandidateGeneration {
		if !restoreBackupIDPattern.MatchString(candidateID) || !restoreBackupIDPattern.MatchString(generationID) || seen[generationID] {
			return ErrRestoreExchangeStateInvalid
		}
		if state.CandidateRoles != nil {
			role, exists := state.CandidateRoles[candidateID]
			if !exists || !validRestoreExchangeCandidateRole(role) {
				return ErrRestoreExchangeStateInvalid
			}
		}
		seen[generationID] = true
	}
	for candidateID := range state.CandidateRoles {
		if _, exists := state.CandidateGeneration[candidateID]; !exists {
			return ErrRestoreExchangeStateInvalid
		}
	}
	if intent := state.PendingCandidateDiscard; intent != nil {
		if !restoreBackupIDPattern.MatchString(intent.CandidateID) || !restoreBackupIDPattern.MatchString(intent.GenerationID) ||
			state.CandidateGeneration[intent.CandidateID] != intent.GenerationID ||
			restoreExchangeCandidateRole(state, intent.CandidateID) != restoreCandidateRoleQuarantined ||
			!isRestoreSHA256(intent.QuarantineDatabaseSHA256) || intent.QuarantineDatabaseBytes < 1 ||
			intent.QuarantineDatabaseBytes > maxRestoreExchangeFileBytes ||
			!isRestoreSHA256(intent.GenerationDatabaseSHA256) ||
			intent.GenerationDatabaseSHA256 != intent.QuarantineDatabaseSHA256 ||
			intent.GenerationDatabaseBytes != intent.QuarantineDatabaseBytes ||
			!isRestoreSHA256(intent.GenerationKeySHA256) || intent.GenerationKeyBytes < 1 ||
			intent.GenerationKeyBytes > restoreExchangeKeyEnvelopeLimit ||
			!isRestoreSHA256(intent.GenerationManifestSHA256) || intent.GenerationManifestBytes < 1 ||
			intent.GenerationManifestBytes > 8<<10 ||
			(intent.QuarantineKeyPresent && (!isRestoreSHA256(intent.QuarantineKeySHA256) ||
				intent.QuarantineKeySHA256 != intent.GenerationKeySHA256 ||
				intent.QuarantineKeyBytes != intent.GenerationKeyBytes || intent.QuarantineKeyBytes < 1 ||
				intent.QuarantineKeyBytes > restoreExchangeKeyEnvelopeLimit)) ||
			(!intent.QuarantineKeyPresent && (intent.QuarantineKeySHA256 != "" || intent.QuarantineKeyBytes != 0)) {
			return ErrRestoreExchangeStateInvalid
		}
	}
	return nil
}

func restoreExchangeCandidateRole(state restoreExchangeState, candidateID string) string {
	if state.CandidateRoles == nil {
		return restoreCandidateRoleUnknown
	}
	if role, exists := state.CandidateRoles[candidateID]; exists {
		return role
	}
	return restoreCandidateRoleUnknown
}

func ensureRestoreExchangeCandidateRoles(state *restoreExchangeState) {
	if state == nil {
		return
	}
	if state.CandidateRoles == nil {
		state.CandidateRoles = make(map[string]string, len(state.CandidateGeneration))
	}
	for candidateID := range state.CandidateGeneration {
		if _, exists := state.CandidateRoles[candidateID]; !exists {
			state.CandidateRoles[candidateID] = restoreCandidateRoleUnknown
		}
	}
}

func validRestoreExchangeCandidateRole(role string) bool {
	switch role {
	case restoreCandidateRoleQuarantined, restoreCandidateRoleDisplaced, restoreCandidateRoleUnknown:
		return true
	default:
		return false
	}
}

func validateRestoreExchangeGeneration(generation restoreExchangeGeneration) error {
	if !restoreBackupIDPattern.MatchString(generation.ID) || !restoreTokenPattern.MatchString(generation.VaultID) ||
		(generation.BackupID != "" && !restoreBackupIDPattern.MatchString(generation.BackupID)) ||
		!isRestoreSHA256(generation.DatabaseSHA256) || !isRestoreSHA256(generation.KeyEnvelopeSHA256) {
		return ErrRestoreExchangeStateInvalid
	}
	return nil
}

func randomRestoreGeneration(vaultID, backupID, databaseSHA256, keySHA256 string, deletionSequence uint64) (restoreExchangeGeneration, error) {
	var identifier [16]byte
	if _, err := rand.Read(identifier[:]); err != nil {
		return restoreExchangeGeneration{}, err
	}
	return restoreExchangeGeneration{
		ID:                hex.EncodeToString(identifier[:]),
		VaultID:           vaultID,
		BackupID:          backupID,
		DatabaseSHA256:    databaseSHA256,
		KeyEnvelopeSHA256: keySHA256,
		DeletionSequence:  deletionSequence,
	}, nil
}

func sortedRestoreExchangeCandidateIDs(candidates map[string]string) []string {
	ids := make([]string, 0, len(candidates))
	for id := range candidates {
		ids = append(ids, id)
	}
	// Candidate order has no security meaning; insertion-independent traversal
	// is provided by sorting their canonical identifiers.
	sort.Strings(ids)
	return ids
}

func verifyClosedProductVault(directory string) error {
	if err := verifyRestoreJournalDirectory(directory); err != nil {
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		switch name {
		case restoreExchangeDatabaseName, restoreExchangeKeyName:
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return ErrRestoreExchangePathInvalid
			}
		case restoreExchangeBackupName, restoreExchangeQuarantine:
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return ErrRestoreExchangePathInvalid
			}
			if err := verifyRestoreJournalDirectory(filepath.Join(directory, name)); err != nil {
				return errors.Join(ErrRestoreExchangePathInvalid, err)
			}
		default:
			// A live WAL/SHM/journal or an unknown file means the active store
			// was not closed cleanly. Never snapshot it as a restore generation.
			return ErrRestoreStateUnknown
		}
	}
	if _, _, err := hashRestoreExchangeFile(filepath.Join(directory, restoreExchangeDatabaseName), maxRestoreExchangeFileBytes); err != nil {
		return err
	}
	if _, _, err := hashRestoreExchangeFile(filepath.Join(directory, restoreExchangeKeyName), restoreExchangeKeyEnvelopeLimit); err != nil {
		return err
	}
	return nil
}

func hashRestoreExchangeFile(path string, limit int64) (digestHex string, size int64, resultErr error) {
	file, information, err := openRestoreJournalFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if err != nil {
		return "", 0, errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	defer func() { resultErr = errors.Join(resultErr, file.Close()) }()
	if err := validateRestoreJournalFileInformation(information, false); err != nil {
		return "", 0, err
	}
	size = restoreJournalFileSize(information)
	if size < 1 || size > limit {
		return "", 0, ErrRestoreExchangeStateInvalid
	}
	digest := sha256.New()
	count, err := io.CopyN(digest, file, size)
	if err != nil || count != size {
		return "", 0, errors.Join(ErrRestoreExchangeStateInvalid, err, io.ErrUnexpectedEOF)
	}
	var extra [1]byte
	read, readErr := file.Read(extra[:])
	if read != 0 || (readErr != nil && !errors.Is(readErr, io.EOF)) {
		return "", 0, errors.Join(ErrRestoreExchangeStateInvalid, readErr)
	}
	return hex.EncodeToString(digest.Sum(nil)), size, nil
}

func readRestoreExchangeFile(path string, limit int64) (encoded []byte, exists bool, resultErr error) {
	file, information, err := openRestoreJournalFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	defer func() { resultErr = errors.Join(resultErr, file.Close()) }()
	if err := validateRestoreJournalFileInformation(information, false); err != nil {
		return nil, false, err
	}
	size := restoreJournalFileSize(information)
	if size < 1 || size > limit {
		return nil, false, ErrRestoreExchangeStateInvalid
	}
	encoded, err = io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(encoded)) != size || int64(len(encoded)) > limit {
		return nil, false, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	return encoded, true, nil
}

func copyRestoreExchangeFile(ctx context.Context, sourcePath, destinationPath string, expectedSize, limit int64) (resultErr error) {
	if ctx == nil || expectedSize < 1 || expectedSize > limit {
		return ErrRestoreExchangeStateInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	source, information, err := openRestoreJournalFile(sourcePath, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if err != nil {
		return errors.Join(ErrRestoreExchangePathInvalid, err)
	}
	defer func() { resultErr = errors.Join(resultErr, source.Close()) }()
	if err := validateRestoreJournalFileInformation(information, false); err != nil || restoreJournalFileSize(information) != expectedSize {
		return errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	destinationPointer, err := windows.UTF16PtrFromString(destinationPath)
	if err != nil {
		return ErrRestoreExchangePathInvalid
	}
	handle, err := windows.CreateFile(destinationPointer, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		return fmt.Errorf("create immutable restore generation file: %w", err)
	}
	destination := os.NewFile(uintptr(handle), destinationPath)
	if destination == nil {
		return errors.Join(ErrRestoreExchangePathInvalid, windows.CloseHandle(handle))
	}
	count, copyErr := io.CopyN(destination, source, expectedSize)
	if copyErr == nil && count != expectedSize {
		copyErr = io.ErrUnexpectedEOF
	}
	if copyErr == nil {
		var extra [1]byte
		read, readErr := source.Read(extra[:])
		if read != 0 || !errors.Is(readErr, io.EOF) {
			copyErr = errors.Join(errors.New("restore generation source changed while copying"), readErr)
		}
	}
	if copyErr == nil {
		copyErr = ctx.Err()
	}
	if copyErr == nil {
		copyErr = destination.Sync()
	}
	closeErr := destination.Close()
	return errors.Join(copyErr, closeErr)
}

func createAndSyncRestoreExchangeFile(ctx context.Context, path string, contents []byte) error {
	if ctx == nil || len(contents) == 0 || len(contents) > 8<<10 {
		return ErrRestoreExchangeStateInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrRestoreExchangePathInvalid
	}
	handle, err := windows.CreateFile(pathPointer, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		return fmt.Errorf("create restore generation manifest: %w", err)
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		return errors.Join(ErrRestoreExchangePathInvalid, windows.CloseHandle(handle))
	}
	written, writeErr := file.Write(contents)
	if writeErr == nil && written != len(contents) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	return errors.Join(writeErr, file.Close())
}
