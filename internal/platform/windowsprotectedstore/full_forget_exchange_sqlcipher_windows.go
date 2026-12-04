//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

const fullForgetGenerationStagePrefix = ".bhg-full-forget-generation-stage-"

func (storage *sqlCipherFullForgetStorage) inspectFullForgetRetainedGenerations(
	ctx context.Context,
	activePaths activeVaultPaths,
	itemID string,
	storeID string,
	activeRevision uint64,
) ([]FullForgetGenerationObservation, error) {
	if !activePaths.exchanged || activePaths.activeGeneration.ID != activePaths.exchangeState.ActiveGenerationID ||
		activePaths.activeGeneration.VaultID != activePaths.active.VaultID ||
		activePaths.activeGeneration.DatabaseSHA256 != activePaths.active.SHA256 {
		return nil, ErrRestoreExchangeStateInvalid
	}
	operations, err := newFileRestoreExchangeOperations(storage.root, storage.journal, nil)
	if err != nil {
		return nil, err
	}
	state := activePaths.exchangeState
	active := activePaths.activeGeneration
	observations := make([]FullForgetGenerationObservation, 0, len(state.CandidateGeneration))
	for _, slotID := range sortedRestoreExchangeCandidateIDs(state.CandidateGeneration) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		generation, err := operations.readGeneration(state.CandidateGeneration[slotID])
		if err != nil {
			return nil, errors.Join(ErrRestoreExchangeStateInvalid, fmt.Errorf("read generation slot %s: %w", slotID, err))
		}
		if generation.VaultID != active.VaultID || generation.ID == active.ID {
			return nil, errors.Join(ErrRestoreExchangeStateInvalid, fmt.Errorf("generation slot %s is misbound", slotID))
		}
		generationPath := operations.generationPath(generation.ID)
		key, err := storage.unprotectGenerationKey(ctx, filepath.Join(generationPath, restoreExchangeKeyName))
		if err != nil {
			return nil, err
		}
		databaseSnapshot, err := storage.inspectImmutableFullForgetGeneration(
			ctx, generation, filepath.Join(generationPath, restoreExchangeDatabaseName), key,
		)
		wipe(key)
		if err != nil {
			return nil, errors.Join(ErrBackupInvalid, err)
		}
		if databaseSnapshot.StoreID != storeID || databaseSnapshot.Revision == 0 || databaseSnapshot.Revision > activeRevision {
			return nil, ErrFullForgetConflict
		}
		observation := FullForgetGenerationObservation{
			Generation: fullForgetGenerationRef(slotID, generation),
		}
		if item, ok := findContinuityDigest(databaseSnapshot.Items, itemID); ok {
			observation.TargetItem = FullForgetItemObservation{Present: true, Version: item.Version, SHA256: item.SHA256}
		}
		observations = append(observations, observation)
	}
	sort.Slice(observations, func(i, j int) bool {
		return observations[i].Generation.SlotID < observations[j].Generation.SlotID
	})
	return observations, nil
}

func (storage *sqlCipherFullForgetStorage) inspectImmutableFullForgetGeneration(
	ctx context.Context,
	generation restoreExchangeGeneration,
	sourceDatabasePath string,
	key []byte,
) (snapshot privatepersonal.ContinuityDigestSnapshot, resultErr error) {
	if ctx == nil || validateRestoreExchangeGeneration(generation) != nil ||
		!validLocalBackupID(generation.ID) || len(key) != sqlcipher.RequiredKeyBytes {
		return snapshot, ErrRestoreExchangeStateInvalid
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return snapshot, err
	}
	scratchName := fullForgetGenerationStagePrefix + hex.EncodeToString(nonce[:]) + "-" + generation.ID
	scratchDirectory := filepath.Join(storage.root, scratchName)
	if filepath.Dir(scratchDirectory) != storage.root {
		return snapshot, ErrFullForgetStageInvalid
	}
	if err := os.Mkdir(scratchDirectory, 0o700); err != nil {
		return snapshot, errors.Join(ErrFullForgetStageInvalid, err)
	}
	defer func() {
		resultErr = errors.Join(resultErr, cleanupFullForgetGenerationStage(storage.root, scratchName))
	}()

	sourceDigest, sourceBytes, err := hashRestoreExchangeFile(sourceDatabasePath, maxRestoreExchangeFileBytes)
	if err != nil || sourceDigest != generation.DatabaseSHA256 || sourceBytes != generation.databaseBytes {
		return snapshot, errors.Join(ErrRestoreDigestMismatch, err)
	}
	stageDatabasePath := filepath.Join(scratchDirectory, databaseFileName)
	if err := copyRestoreExchangeFile(ctx, sourceDatabasePath, stageDatabasePath, generation.databaseBytes, maxRestoreExchangeFileBytes); err != nil {
		return snapshot, err
	}
	stageDigest, stageBytes, err := hashRestoreExchangeFile(stageDatabasePath, maxRestoreExchangeFileBytes)
	if err != nil || stageDigest != generation.DatabaseSHA256 || stageBytes != generation.databaseBytes {
		return snapshot, errors.Join(ErrRestoreDigestMismatch, err)
	}
	connector, err := sqlcipher.OpenReadOnlyConnector(stageDatabasePath, key)
	if err != nil {
		return snapshot, errors.Join(ErrBackupInvalid, err)
	}
	snapshot, inspectErr := inspectFullForgetDatabase(ctx, connector)
	closeErr := connector.Close()
	return snapshot, errors.Join(inspectErr, closeErr)
}

func (storage *sqlCipherFullForgetStorage) unprotectGenerationKey(ctx context.Context, path string) ([]byte, error) {
	blob, err := readKeyEnvelope(path)
	if err != nil {
		return nil, err
	}
	defer wipe(blob)
	key, err := storage.opener.protector.UnprotectForOwner(ctx, storage.opener.ownerSID, blob)
	if err != nil {
		return nil, errors.Join(privatepersonal.ErrLocked, err)
	}
	if len(key) != sqlcipher.RequiredKeyBytes {
		wipe(key)
		return nil, privatepersonal.ErrLocked
	}
	return key, nil
}

func fullForgetGenerationRef(slotID string, generation restoreExchangeGeneration) FullForgetGenerationRef {
	return FullForgetGenerationRef{
		SlotID: slotID, GenerationID: generation.ID, VaultID: generation.VaultID,
		BackupID: generation.BackupID, DatabaseSHA256: generation.DatabaseSHA256,
		KeyEnvelopeSHA256: generation.KeyEnvelopeSHA256, DeletionSequence: generation.DeletionSequence,
		DatabaseBytes: generation.databaseBytes, KeyEnvelopeBytes: generation.keyBytes,
	}
}

func (storage *sqlCipherFullForgetStorage) removeExchangedActiveAndRetainedItems(
	ctx context.Context,
	review FullForgetReview,
) (FullForgetActiveResult, error) {
	operations, err := newFileRestoreExchangeOperations(storage.root, storage.journal, nil)
	if err != nil {
		return FullForgetActiveResult{}, err
	}
	if err := operations.requireNoRestoreTransaction(ctx); err != nil {
		return FullForgetActiveResult{}, err
	}
	current, err := storage.InspectFullForget(ctx, review.ItemID)
	if err != nil || !current.InventoryComplete || current.InventoryIssue != "" || current.StoreID != review.StoreID {
		return FullForgetActiveResult{}, errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	if !current.ActiveItem.Present {
		if current.StoreRevision != review.StoreRevision+1 || len(current.RetainedGenerations) != review.RetainedGenerationCount ||
			countFullForgetTargetGenerations(current.RetainedGenerations) != 0 {
			return FullForgetActiveResult{}, ErrFullForgetConflict
		}
		return FullForgetActiveResult{
			StoreID: current.StoreID, StoreRevision: current.StoreRevision, TargetAbsent: true, ReadbackVerified: true,
			RetainedGenerationsReviewed:  review.RetainedGenerationCount,
			RetainedGenerationsRewritten: review.RetainedGenerationTargetCount,
		}, nil
	}
	if current.StoreRevision != review.StoreRevision || current.ActiveItem.Version != review.ItemVersion || current.ActiveItem.SHA256 != review.ItemSHA256 {
		return FullForgetActiveResult{}, ErrFullForgetConflict
	}
	currentInventory, err := fullForgetCompleteInventoryDigest(current.Backups, current.RetainedGenerations)
	if err != nil || currentInventory != review.InventorySHA256 ||
		len(current.RetainedGenerations) != review.RetainedGenerationCount ||
		countFullForgetTargetGenerations(current.RetainedGenerations) != review.RetainedGenerationTargetCount {
		return FullForgetActiveResult{}, errors.Join(ErrFullForgetConflict, err)
	}

	state, activeGeneration, err := operations.loadStateLocked(ctx)
	if err != nil {
		return FullForgetActiveResult{}, err
	}
	paths, err := resolveActiveVaultPaths(ctx, storage.root, storage.journal)
	if err != nil || !paths.exchanged || paths.active.SHA256 != activeGeneration.DatabaseSHA256 {
		return FullForgetActiveResult{}, errors.Join(ErrRestoreExchangeStateInvalid, err)
	}
	activeTarget := FullForgetItemObservation{Present: true, Version: review.ItemVersion, SHA256: review.ItemSHA256}
	activeKey, err := storage.unprotectGenerationKey(ctx, paths.keyPath)
	if err != nil {
		return FullForgetActiveResult{}, err
	}
	defer wipe(activeKey)
	activeGenerationPath := operations.generationPath(activeGeneration.ID)
	activeRewritten, err := storage.rewriteExchangedGeneration(
		ctx, operations, review.OperationID, activeGeneration, activeGenerationPath,
		filepath.Join(activeGenerationPath, restoreExchangeKeyName), activeKey,
		review.ItemID, activeTarget,
		current.StoreID,
	)
	if err != nil {
		return FullForgetActiveResult{}, err
	}
	next := restoreExchangeState{
		Version: restoreExchangeVersion, ActiveGenerationID: activeRewritten.ID,
		CandidateGeneration: make(map[string]string, len(state.CandidateGeneration)),
	}
	if state.CandidateRoles != nil {
		next.CandidateRoles = make(map[string]string, len(state.CandidateRoles))
		for slotID, role := range state.CandidateRoles {
			next.CandidateRoles[slotID] = role
		}
	}
	for slotID, generationID := range state.CandidateGeneration {
		next.CandidateGeneration[slotID] = generationID
	}
	for _, observed := range current.RetainedGenerations {
		if !observed.TargetItem.Present {
			continue
		}
		generationID, exists := state.CandidateGeneration[observed.Generation.SlotID]
		if !exists || generationID != observed.Generation.GenerationID {
			return FullForgetActiveResult{}, ErrFullForgetConflict
		}
		generation, err := operations.readGeneration(generationID)
		if err != nil || fullForgetGenerationRef(observed.Generation.SlotID, generation) != observed.Generation {
			return FullForgetActiveResult{}, errors.Join(ErrFullForgetConflict, err)
		}
		generationPath := operations.generationPath(generation.ID)
		key, err := storage.unprotectGenerationKey(ctx, filepath.Join(generationPath, restoreExchangeKeyName))
		if err != nil {
			return FullForgetActiveResult{}, err
		}
		rewritten, rewriteErr := storage.rewriteExchangedGeneration(
			ctx, operations, review.OperationID, generation, generationPath,
			filepath.Join(generationPath, restoreExchangeKeyName), key,
			review.ItemID, observed.TargetItem, current.StoreID,
		)
		wipe(key)
		if rewriteErr != nil {
			return FullForgetActiveResult{}, rewriteErr
		}
		next.CandidateGeneration[observed.Generation.SlotID] = rewritten.ID
	}
	if storage.fault != nil {
		if err := storage.fault("before-generation-pointer-publish"); err != nil {
			return FullForgetActiveResult{}, err
		}
	}
	if err := operations.writeStateAtomicAfterFullForget(ctx, state, next); err != nil {
		return FullForgetActiveResult{}, err
	}
	if storage.fault != nil {
		if err := storage.fault("after-generation-pointer-publish"); err != nil {
			return FullForgetActiveResult{}, err
		}
	}
	readbackState, readbackActive, err := operations.loadStateLocked(ctx)
	if err != nil || readbackState.ActiveGenerationID != next.ActiveGenerationID || readbackActive.ID != next.ActiveGenerationID {
		return FullForgetActiveResult{}, errors.Join(ErrFullForgetConflict, err)
	}
	final, err := storage.InspectFullForget(ctx, review.ItemID)
	if err != nil || !final.InventoryComplete || final.InventoryIssue != "" || final.StoreID != review.StoreID ||
		final.StoreRevision != review.StoreRevision+1 || final.ActiveItem.Present ||
		len(final.RetainedGenerations) != review.RetainedGenerationCount || countFullForgetTargetGenerations(final.RetainedGenerations) != 0 {
		return FullForgetActiveResult{}, errors.Join(ErrFullForgetConflict, err)
	}
	if storage.fault != nil {
		if err := storage.fault("after-generation-pointer-readback"); err != nil {
			return FullForgetActiveResult{}, err
		}
	}
	return FullForgetActiveResult{
		StoreID: final.StoreID, StoreRevision: final.StoreRevision, TargetAbsent: true, ReadbackVerified: true,
		RetainedGenerationsReviewed:  review.RetainedGenerationCount,
		RetainedGenerationsRewritten: review.RetainedGenerationTargetCount,
	}, nil
}

func (storage *sqlCipherFullForgetStorage) rewriteExchangedGeneration(
	ctx context.Context,
	operations *FileRestoreExchangeOperations,
	operationID string,
	generation restoreExchangeGeneration,
	generationDirectory string,
	keyPath string,
	key []byte,
	itemID string,
	expectedTarget FullForgetItemObservation,
	storeID string,
) (result restoreExchangeGeneration, resultErr error) {
	if !expectedTarget.Present || expectedTarget.Version < 1 || !isLocalBackupSHA256(expectedTarget.SHA256) ||
		len(key) != sqlcipher.RequiredKeyBytes || !validLocalBackupID(operationID) {
		return restoreExchangeGeneration{}, ErrFullForgetInvalid
	}
	scratchName := fullForgetGenerationStagePrefix + operationID + "-" + generation.ID
	scratchDirectory := filepath.Join(storage.root, scratchName)
	if filepath.Dir(scratchDirectory) != storage.root {
		return restoreExchangeGeneration{}, ErrFullForgetStageInvalid
	}
	if err := os.Mkdir(scratchDirectory, 0o700); err != nil {
		return restoreExchangeGeneration{}, errors.Join(ErrFullForgetStageInvalid, err)
	}
	defer func() {
		resultErr = errors.Join(resultErr, cleanupFullForgetGenerationStage(storage.root, scratchName))
	}()
	sourceDatabasePath := filepath.Join(generationDirectory, restoreExchangeDatabaseName)
	sourceSHA256, sourceBytes, err := hashRestoreExchangeFile(sourceDatabasePath, maxRestoreExchangeFileBytes)
	if err != nil || sourceSHA256 != generation.DatabaseSHA256 || sourceBytes != generation.databaseBytes {
		return restoreExchangeGeneration{}, errors.Join(ErrRestoreDigestMismatch, err)
	}
	sourceScratchPath := filepath.Join(scratchDirectory, fullForgetBackupStageDatabase)
	if err := copyRestoreExchangeFile(ctx, sourceDatabasePath, sourceScratchPath, generation.databaseBytes, maxRestoreExchangeFileBytes); err != nil {
		return restoreExchangeGeneration{}, err
	}
	source, err := sqlcipher.OpenReadOnlyConnector(sourceScratchPath, key)
	if err != nil {
		return restoreExchangeGeneration{}, errors.Join(ErrBackupInvalid, err)
	}
	stageDatabasePath := filepath.Join(scratchDirectory, databaseFileName)
	stageWriteErr := source.WriteEncryptedSnapshotInSameDirectoryWithLimit(ctx, stageDatabasePath, maxLocalBackupBytes)
	sourceCloseErr := source.Close()
	if err := errors.Join(stageWriteErr, sourceCloseErr); err != nil {
		return restoreExchangeGeneration{}, err
	}
	connector, err := sqlcipher.OpenExistingConnector(stageDatabasePath, key)
	if err != nil {
		return restoreExchangeGeneration{}, errors.Join(ErrBackupInvalid, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		return restoreExchangeGeneration{}, errors.Join(err, database.Close(), connector.Close())
	}
	before, err := store.Snapshot(ctx)
	if err != nil {
		return restoreExchangeGeneration{}, errors.Join(err, store.Close(), connector.Close())
	}
	if err := verifyFullForgetStoreSnapshot(before, storeID, before.Revision, itemID, expectedTarget.Version, expectedTarget.SHA256); err != nil {
		return restoreExchangeGeneration{}, errors.Join(err, store.Close(), connector.Close())
	}
	forgotten, err := store.Forget(ctx, storeID, before.Revision, itemID, expectedTarget.Version)
	if err != nil {
		return restoreExchangeGeneration{}, errors.Join(err, store.Close(), connector.Close())
	}
	if !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.ItemID != itemID || forgotten.Revision != before.Revision+1 {
		return restoreExchangeGeneration{}, errors.Join(ErrFullForgetConflict, store.Close(), connector.Close())
	}
	after, snapshotErr := store.Snapshot(ctx)
	storeCloseErr := store.Close()
	connectorCloseErr := connector.Close()
	if err := errors.Join(snapshotErr, storeCloseErr, connectorCloseErr); err != nil {
		return restoreExchangeGeneration{}, err
	}
	if err := verifyFullForgetSiblingReadback(before.Items, after.Items, itemID); err != nil {
		return restoreExchangeGeneration{}, err
	}
	if after.StoreID != storeID || after.Revision != before.Revision+1 || containsContinuityItem(after.Items, itemID) {
		return restoreExchangeGeneration{}, ErrFullForgetConflict
	}
	readback, err := sqlcipher.OpenReadOnlyConnector(stageDatabasePath, key)
	if err != nil {
		return restoreExchangeGeneration{}, errors.Join(ErrBackupInvalid, err)
	}
	readbackSnapshot, inspectErr := inspectFullForgetDatabase(ctx, readback)
	readbackCloseErr := readback.Close()
	if err := errors.Join(inspectErr, readbackCloseErr); err != nil {
		return restoreExchangeGeneration{}, err
	}
	if readbackSnapshot.StoreID != storeID || readbackSnapshot.Revision != before.Revision+1 || findDigestPresent(readbackSnapshot.Items, itemID) {
		return restoreExchangeGeneration{}, ErrFullForgetConflict
	}
	databaseSHA256, databaseBytes, err := hashRestoreExchangeFile(stageDatabasePath, maxRestoreExchangeFileBytes)
	if err != nil {
		return restoreExchangeGeneration{}, errors.Join(ErrFullForgetStageInvalid, err)
	}
	keySHA256, keyBytes, err := hashRestoreExchangeFile(keyPath, restoreExchangeKeyEnvelopeLimit)
	if err != nil || keySHA256 != generation.KeyEnvelopeSHA256 || keyBytes != generation.keyBytes {
		return restoreExchangeGeneration{}, errors.Join(ErrFullForgetStageInvalid, err)
	}
	rewritten, err := randomRestoreGeneration(
		generation.VaultID, generation.BackupID, databaseSHA256, keySHA256, generation.DeletionSequence,
	)
	if err != nil {
		return restoreExchangeGeneration{}, err
	}
	if err := operations.writeGeneration(ctx, rewritten, stageDatabasePath, keyPath, databaseBytes, keyBytes); err != nil {
		return restoreExchangeGeneration{}, operations.handleUnreferencedGenerationError(rewritten.ID, err)
	}
	verified, err := operations.readGeneration(rewritten.ID)
	if err != nil || verified.DatabaseSHA256 != databaseSHA256 || verified.KeyEnvelopeSHA256 != keySHA256 {
		return restoreExchangeGeneration{}, errors.Join(ErrFullForgetStageInvalid, err)
	}
	return verified, nil
}

func cleanupFullForgetGenerationStage(root, name string) error {
	if !strings.HasPrefix(name, fullForgetGenerationStagePrefix) {
		return ErrFullForgetStageInvalid
	}
	ids := strings.TrimPrefix(name, fullForgetGenerationStagePrefix)
	parts := strings.Split(ids, "-")
	if len(parts) != 2 || !validLocalBackupID(parts[0]) || !validLocalBackupID(parts[1]) {
		return ErrFullForgetStageInvalid
	}
	directory := filepath.Join(root, name)
	if filepath.Dir(directory) != root {
		return ErrFullForgetStageInvalid
	}
	if err := verifyRestoreJournalDirectory(directory); err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) > 8 {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return ErrFullForgetStageInvalid
		}
		limit := int64(0)
		switch entry.Name() {
		case databaseFileName, fullForgetBackupStageDatabase:
			limit = maxRestoreExchangeFileBytes
		case databaseFileName + "-wal", databaseFileName + "-journal",
			fullForgetBackupStageDatabase + "-wal", fullForgetBackupStageDatabase + "-journal":
			limit = maxRestoreExchangeFileBytes
		case databaseFileName + "-shm", fullForgetBackupStageDatabase + "-shm":
			limit = 1 << 20
		default:
			if strings.HasPrefix(entry.Name(), ".bhg-sqlcipher-snapshot-") {
				limit = maxRestoreExchangeFileBytes
			} else {
				return ErrFullForgetStageInvalid
			}
		}
		path := filepath.Join(directory, entry.Name())
		file, information, err := openRestoreJournalFile(path, windows.FILE_READ_ATTRIBUTES,
			windows.FILE_SHARE_READ, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT)
		if err != nil {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
		validationErr := validateRestoreJournalFileInformation(information, true)
		fileSize := restoreJournalFileSize(information)
		closeErr := file.Close()
		if err := errors.Join(validationErr, closeErr); err != nil || fileSize > limit {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
	}
	if err := os.RemoveAll(directory); err != nil {
		return fmt.Errorf("remove full-forget generation stage: %w", err)
	}
	return nil
}
