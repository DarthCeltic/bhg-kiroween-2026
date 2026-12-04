//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
)

var (
	_ privatepersonal.PortableRestoreCandidateInventoryReader = (*PortableRecoveryWorkspace)(nil)
	_ privatepersonal.PortableRestoreCandidateDiscarder       = (*PortableRecoveryWorkspace)(nil)
)

func (workspace *PortableRecoveryWorkspace) ReadPortableRestoreCandidateInventory(
	ctx context.Context,
) (privatepersonal.PortableRestoreCandidateInventory, error) {
	if workspace == nil || workspace.service == nil || ctx == nil || ctx.Err() != nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, privatepersonal.ErrUnavailable
	}
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, err
	}
	if err := workspace.service.validate(ctx); err != nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, err
	}
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	release, err := workspace.service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	inventory, _, _, err := workspace.readPortableRestoreCandidateInventoryLocked(ctx)
	return inventory, err
}

func (workspace *PortableRecoveryWorkspace) DiscardPortableRestoreCandidate(
	ctx context.Context,
	candidateID string,
	expectedDatabaseSHA256 string,
	expectedQuarantineKeySHA256 string,
) (privatepersonal.PortableRestoreCandidateDiscardResult, error) {
	if workspace == nil || workspace.service == nil || ctx == nil || ctx.Err() != nil {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, privatepersonal.ErrUnavailable
	}
	if err := workspace.validateSyntheticStore(ctx); err != nil {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, err
	}
	if err := workspace.service.validate(ctx); err != nil {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, err
	}
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	release, err := workspace.service.journal.AcquireExclusive(ctx)
	if err != nil || release == nil {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, errors.Join(ErrRestoreAuthorityUnavailable, err)
	}
	defer release()
	inventory, state, active, err := workspace.readPortableRestoreCandidateInventoryLocked(ctx)
	if err != nil {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, err
	}
	var selected *privatepersonal.PortableRestoreCandidate
	for index := range inventory.Candidates {
		if inventory.Candidates[index].CandidateID == candidateID {
			copy := inventory.Candidates[index]
			selected = &copy
			break
		}
	}
	if selected == nil || !selected.CanDiscard || selected.Role != restoreCandidateRoleQuarantined ||
		selected.DatabaseSHA256 != expectedDatabaseSHA256 ||
		selected.QuarantineDatabaseSHA256 != expectedDatabaseSHA256 ||
		selected.QuarantineKeySHA256 != expectedQuarantineKeySHA256 {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, ErrRestoreExchangeCandidate
	}
	generationID := state.CandidateGeneration[candidateID]
	generation, err := workspace.service.files.readGeneration(generationID)
	if err != nil || generation.ID == active.ID {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, errors.Join(ErrRestoreExchangeCandidate, err)
	}
	expected := restoreCandidateStateFromGeneration(generation)
	if err := workspace.service.files.discardUnactivatedCandidateLocked(
		ctx, candidateID, expected, selected.QuarantineDatabaseSHA256, selected.QuarantineKeySHA256,
	); err != nil {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, err
	}
	remaining, readbackState, activeAfter, err := workspace.readPortableRestoreCandidateInventoryLocked(ctx)
	if err != nil || readbackState.CandidateGeneration[candidateID] != "" || activeAfter.DatabaseSHA256 != active.DatabaseSHA256 {
		return privatepersonal.PortableRestoreCandidateDiscardResult{}, errors.Join(ErrRestoreStateUnknown, err)
	}
	return privatepersonal.PortableRestoreCandidateDiscardResult{
		CandidateID: candidateID, DatabaseSHA256: selected.DatabaseSHA256,
		QuarantineKeySHA256: selected.QuarantineKeySHA256,
		Removed:             true, ReadbackVerified: true, ActiveVaultChanged: false,
		SecureErasure: false, ExternalArchivesAffected: false,
		RemainingCandidateCount: len(remaining.Candidates),
	}, nil
}

func (workspace *PortableRecoveryWorkspace) readPortableRestoreCandidateInventoryLocked(
	ctx context.Context,
) (privatepersonal.PortableRestoreCandidateInventory, restoreExchangeState, restoreExchangeGeneration, error) {
	if err := workspace.service.files.requireNoRestoreTransaction(ctx); err != nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, errors.Join(ErrRestoreRecoveryRequired, err)
	}
	if err := requireNoPendingFullForget(ctx, workspace.service.dataRoot); err != nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, errors.Join(ErrRestoreRecoveryRequired, err)
	}
	state, active, err := workspace.service.files.loadStateLocked(ctx)
	if err != nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, err
	}
	quarantineDirectory := filepath.Join(workspace.service.files.vaultRoot, restoreExchangeQuarantine)
	if err := validateRestoreQuarantineStateInventory(quarantineDirectory, state); err != nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, err
	}
	if err := ctx.Err(); err != nil {
		return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, err
	}
	inventory := privatepersonal.PortableRestoreCandidateInventory{
		Complete: true, Candidates: make([]privatepersonal.PortableRestoreCandidate, 0, len(state.CandidateGeneration)),
	}
	for _, candidateID := range sortedRestoreExchangeCandidateIDs(state.CandidateGeneration) {
		generationID := state.CandidateGeneration[candidateID]
		generation, err := workspace.service.files.readGeneration(generationID)
		if err != nil || generation.VaultID != active.VaultID || generation.ID == active.ID {
			return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
		}
		candidate := privatepersonal.PortableRestoreCandidate{
			CandidateID: candidateID, Role: restoreExchangeCandidateRole(state, candidateID),
			DatabaseSHA256: generation.DatabaseSHA256, DatabaseSizeBytes: generation.databaseBytes,
			KeyEnvelopeSHA256: generation.KeyEnvelopeSHA256, KeyEnvelopeSizeBytes: generation.keyBytes,
			DiscardBlockers: make([]string, 0, 2),
		}
		databasePath := filepath.Join(quarantineDirectory, restoreExchangeCandidatePrefix+candidateID+".db")
		candidate.QuarantineDatabasePresent, err = restoreExchangeFileExists(databasePath)
		if err != nil {
			return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, err
		}
		if candidate.QuarantineDatabasePresent {
			candidate.QuarantineDatabaseSHA256, candidate.QuarantineDatabaseSizeBytes, err = hashRestoreExchangeFile(databasePath, maxRestoreExchangeFileBytes)
			if err != nil {
				return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, err
			}
		} else {
			candidate.DiscardBlockers = append(candidate.DiscardBlockers, "quarantine-database-copy-missing")
		}
		keyPath := filepath.Join(quarantineDirectory, restoreExchangeCandidatePrefix+candidateID+restoreExchangeCandidateKeySuffix)
		candidate.QuarantineKeyPresent, err = restoreExchangeFileExists(keyPath)
		if err != nil {
			return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, err
		}
		if candidate.QuarantineKeyPresent {
			candidate.QuarantineKeySHA256, candidate.QuarantineKeySizeBytes, err = hashRestoreExchangeFile(keyPath, restoreExchangeKeyEnvelopeLimit)
			if err != nil {
				return privatepersonal.PortableRestoreCandidateInventory{}, restoreExchangeState{}, restoreExchangeGeneration{}, err
			}
			if candidate.QuarantineKeySHA256 != generation.KeyEnvelopeSHA256 || candidate.QuarantineKeySizeBytes != generation.keyBytes {
				candidate.DiscardBlockers = append(candidate.DiscardBlockers, "quarantine-key-copy-mismatch")
			}
		} else if generation.KeyEnvelopeSHA256 != active.KeyEnvelopeSHA256 {
			candidate.DiscardBlockers = append(candidate.DiscardBlockers, "quarantine-key-copy-missing")
		}
		if candidate.QuarantineDatabasePresent &&
			(candidate.QuarantineDatabaseSHA256 != generation.DatabaseSHA256 || candidate.QuarantineDatabaseSizeBytes != generation.databaseBytes) {
			candidate.DiscardBlockers = append(candidate.DiscardBlockers, "quarantine-database-copy-mismatch")
		}
		if candidate.Role != restoreCandidateRoleQuarantined {
			candidate.DiscardBlockers = append(candidate.DiscardBlockers, "candidate-was-activated-or-has-unknown-history")
		}
		candidate.CanDiscard = candidate.Role == restoreCandidateRoleQuarantined &&
			candidate.QuarantineDatabasePresent && candidate.QuarantineDatabaseSHA256 == generation.DatabaseSHA256 &&
			candidate.QuarantineDatabaseSizeBytes == generation.databaseBytes &&
			(candidate.QuarantineKeyPresent && candidate.QuarantineKeySHA256 == generation.KeyEnvelopeSHA256 &&
				candidate.QuarantineKeySizeBytes == generation.keyBytes ||
				!candidate.QuarantineKeyPresent && generation.KeyEnvelopeSHA256 == active.KeyEnvelopeSHA256) &&
			len(candidate.DiscardBlockers) == 0
		inventory.Candidates = append(inventory.Candidates, candidate)
	}
	return inventory, state, active, nil
}
