//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

const (
	fullForgetBackupManifestVersion = 1
	fullForgetBackupManifestPrefix  = ".bhg-full-forget-backup-"
	fullForgetBackupStagePrefix     = ".bhg-full-forget-stage-"
	fullForgetBackupManifestLimit   = 64 << 10
	fullForgetBackupStageDatabase   = "source.db"
	fullForgetBackupStageOutput     = "rewritten.db"
)

var (
	ErrFullForgetExchangeUnsupported = errors.New("full-forget cannot safely rewrite this restore generation")
	ErrFullForgetStageInvalid        = errors.New("full-forget SQLCipher rewrite stage is unavailable or inconsistent")
)

// sqlCipherFullForgetStorage is an unwired Windows SQLCipher candidate. It
// rewrites exchanged generations through private scratch copies, then publishes
// a new pointer only after every generation has passed its readback checks.
type sqlCipherFullForgetStorage struct {
	opener              *Opener
	root                string
	journal             *fileRestoreJournalOperations
	requireLocalService bool
	now                 func() time.Time
	fault               func(string) error
}

var _ FullForgetStorage = (*sqlCipherFullForgetStorage)(nil)

func newSQLCipherFullForgetStorage(
	opener *Opener,
	root string,
	journal *fileRestoreJournalOperations,
	requireLocalService bool,
) (*sqlCipherFullForgetStorage, error) {
	if opener == nil || opener.protector == nil || !validFullForgetOwnerValue(opener.ownerSID) ||
		strings.TrimSpace(root) != root || root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root ||
		journal == nil || !strings.EqualFold(root, journal.root) {
		return nil, ErrFullForgetInvalid
	}
	return &sqlCipherFullForgetStorage{
		opener: opener, root: root, journal: journal, requireLocalService: requireLocalService,
		now: time.Now,
	}, nil
}

func (storage *sqlCipherFullForgetStorage) InspectFullForget(ctx context.Context, itemID string) (FullForgetStorageSnapshot, error) {
	if err := storage.validate(ctx, false, true); err != nil {
		return FullForgetStorageSnapshot{}, err
	}
	if !validFullForgetOwnerValue(itemID) {
		return FullForgetStorageSnapshot{}, ErrFullForgetInvalid
	}
	key, paths, err := storage.openLegacyActiveKey(ctx)
	if err != nil {
		return FullForgetStorageSnapshot{}, err
	}
	defer wipe(key)
	var active privatepersonal.ContinuityDigestSnapshot
	if paths.exchanged {
		active, err = storage.inspectImmutableFullForgetGeneration(ctx, paths.activeGeneration, paths.databasePath, key)
	} else {
		var activeConnector *sqlcipher.Connector
		activeConnector, err = sqlcipher.OpenReadOnlyConnector(paths.databasePath, key)
		if err == nil {
			active, err = inspectFullForgetDatabase(ctx, activeConnector)
			err = errors.Join(err, activeConnector.Close())
		}
	}
	if err != nil {
		return FullForgetStorageSnapshot{}, errors.Join(ErrBackupInvalid, err)
	}
	snapshot := FullForgetStorageSnapshot{
		StoreID: active.StoreID, StoreRevision: active.Revision,
		InventoryComplete: true, Backups: []FullForgetBackupObservation{},
		RetainedGenerations: []FullForgetGenerationObservation{},
	}
	if item, ok := findContinuityDigest(active.Items, itemID); ok {
		snapshot.ActiveItem = FullForgetItemObservation{Present: true, Version: item.Version, SHA256: item.SHA256}
	}
	if paths.exchanged {
		retained, retainedErr := storage.inspectFullForgetRetainedGenerations(ctx, paths, itemID, active.StoreID, active.Revision)
		if retainedErr != nil {
			snapshot.InventoryComplete = false
			snapshot.InventoryIssue = firstInventoryIssue(snapshot.InventoryIssue, "retained_generation_readback_failed")
		} else {
			snapshot.RetainedGenerations = retained
		}
	}

	backupDirectory, exists, err := localBackupDirectory(paths.vaultRoot, false)
	if err != nil {
		return FullForgetStorageSnapshot{}, errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	if !exists {
		return snapshot, nil
	}
	inventory, err := readLocalBackupInventoryWithKey(ctx, backupDirectory, key)
	if err != nil {
		snapshot.InventoryComplete = false
		snapshot.InventoryIssue = "managed_backup_inventory_unavailable"
		return snapshot, nil
	}
	if !inventory.Complete || inventory.Issue != "" || inventory.UnavailableCount != 0 {
		snapshot.InventoryComplete = false
		snapshot.InventoryIssue = "managed_backup_inventory_incomplete"
	}
	for _, backup := range inventory.Backups {
		if backup.Availability != "verified" || backup.Receipt == nil || !validateLocalBackupReceipt(*backup.Receipt) {
			snapshot.InventoryComplete = false
			snapshot.InventoryIssue = firstInventoryIssue(snapshot.InventoryIssue, "managed_backup_unverified")
			continue
		}
		observation, inspectErr := storage.inspectBackup(ctx, backupDirectory, backup, key, active.StoreID, active.Revision, itemID)
		if inspectErr != nil {
			snapshot.InventoryComplete = false
			snapshot.InventoryIssue = firstInventoryIssue(snapshot.InventoryIssue, "managed_backup_readback_failed")
			continue
		}
		snapshot.Backups = append(snapshot.Backups, observation)
	}
	sort.Slice(snapshot.Backups, func(i, j int) bool {
		return snapshot.Backups[i].Backup.BackupID < snapshot.Backups[j].Backup.BackupID
	})
	return snapshot, nil
}

func (storage *sqlCipherFullForgetStorage) RemoveActiveFullForgetItem(ctx context.Context, review FullForgetReview) (FullForgetActiveResult, error) {
	if err := storage.validate(ctx, true, true); err != nil {
		return FullForgetActiveResult{}, err
	}
	if !validFullForgetReview(review) {
		return FullForgetActiveResult{}, ErrFullForgetInvalid
	}
	if err := storage.requireOperationRecord(ctx, review.OperationID, review); err != nil {
		return FullForgetActiveResult{}, err
	}
	key, paths, err := storage.openLegacyActiveKey(ctx)
	if err != nil {
		return FullForgetActiveResult{}, err
	}
	if paths.exchanged {
		wipe(key)
		return storage.removeExchangedActiveAndRetainedItems(ctx, review)
	}
	defer wipe(key)
	beforeConnector, err := sqlcipher.OpenReadOnlyConnector(paths.databasePath, key)
	if err != nil {
		return FullForgetActiveResult{}, errors.Join(ErrBackupInvalid, err)
	}
	before, inspectErr := inspectFullForgetDatabase(ctx, beforeConnector)
	closeErr := beforeConnector.Close()
	if err := errors.Join(inspectErr, closeErr); err != nil {
		return FullForgetActiveResult{}, err
	}
	if before.StoreID != review.StoreID {
		return FullForgetActiveResult{}, privatepersonal.ErrStoreMismatch
	}
	target, targetPresent := findContinuityDigest(before.Items, review.ItemID)
	if !targetPresent {
		if before.Revision != review.StoreRevision+1 {
			return FullForgetActiveResult{}, ErrFullForgetConflict
		}
		return FullForgetActiveResult{
			StoreID: before.StoreID, StoreRevision: before.Revision, TargetAbsent: true, ReadbackVerified: true,
		}, nil
	}
	if before.Revision != review.StoreRevision || target.Version != review.ItemVersion || target.SHA256 != review.ItemSHA256 {
		return FullForgetActiveResult{}, ErrFullForgetConflict
	}

	connector, err := sqlcipher.OpenExistingConnector(paths.databasePath, key)
	if err != nil {
		return FullForgetActiveResult{}, errors.Join(ErrBackupInvalid, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		return FullForgetActiveResult{}, errors.Join(err, database.Close(), connector.Close())
	}
	preMutation, err := store.Snapshot(ctx)
	if err != nil {
		return FullForgetActiveResult{}, errors.Join(err, store.Close(), connector.Close())
	}
	if err := verifyFullForgetStoreSnapshot(preMutation, review.StoreID, review.StoreRevision, review.ItemID, review.ItemVersion, review.ItemSHA256); err != nil {
		return FullForgetActiveResult{}, errors.Join(err, store.Close(), connector.Close())
	}
	forgotten, forgetErr := store.Forget(ctx, review.StoreID, review.StoreRevision, review.ItemID, review.ItemVersion)
	if forgetErr != nil {
		return FullForgetActiveResult{}, errors.Join(forgetErr, store.Close(), connector.Close())
	}
	if !forgotten.Removed || !forgotten.AbsentFromStore || forgotten.ItemID != review.ItemID || forgotten.Revision != review.StoreRevision+1 {
		return FullForgetActiveResult{}, errors.Join(ErrFullForgetConflict, store.Close(), connector.Close())
	}
	after, snapshotErr := store.Snapshot(ctx)
	closeStoreErr := store.Close()
	closeConnectorErr := connector.Close()
	if err := errors.Join(snapshotErr, closeStoreErr, closeConnectorErr); err != nil {
		return FullForgetActiveResult{}, err
	}
	if err := verifyFullForgetSiblingReadback(preMutation.Items, after.Items, review.ItemID); err != nil {
		return FullForgetActiveResult{}, err
	}
	if after.StoreID != review.StoreID || after.Revision != review.StoreRevision+1 || containsContinuityItem(after.Items, review.ItemID) {
		return FullForgetActiveResult{}, ErrFullForgetConflict
	}
	readbackConnector, err := sqlcipher.OpenReadOnlyConnector(paths.databasePath, key)
	if err != nil {
		return FullForgetActiveResult{}, errors.Join(ErrBackupInvalid, err)
	}
	readback, readErr := inspectFullForgetDatabase(ctx, readbackConnector)
	closeReadbackErr := readbackConnector.Close()
	if err := errors.Join(readErr, closeReadbackErr); err != nil {
		return FullForgetActiveResult{}, err
	}
	if readback.StoreID != review.StoreID || readback.Revision != review.StoreRevision+1 || findDigestPresent(readback.Items, review.ItemID) {
		return FullForgetActiveResult{}, ErrFullForgetConflict
	}
	if storage.fault != nil {
		if err := storage.fault("after-active-readback"); err != nil {
			return FullForgetActiveResult{}, err
		}
	}
	return FullForgetActiveResult{
		StoreID: readback.StoreID, StoreRevision: readback.Revision, TargetAbsent: true, ReadbackVerified: true,
	}, nil
}

func (storage *sqlCipherFullForgetStorage) RecoverFullForgetStages(ctx context.Context, operationID string) error {
	if err := storage.validate(ctx, true, true); err != nil {
		return err
	}
	if !validLocalBackupID(operationID) {
		return ErrFullForgetInvalid
	}
	record, exists, err := readFullForgetOperationRecord(ctx, storage.root, false)
	if err != nil || !exists || record.Review.OperationID != operationID {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	if err := storage.recoverManifestStagesAndBackups(ctx, operationID); err != nil {
		return err
	}
	exchangeRoot := filepath.Join(storage.root, restoreExchangeDirectoryName)
	if _, err := os.Lstat(exchangeRoot); err == nil {
		operations, operationErr := newFileRestoreExchangeOperations(storage.root, storage.journal, nil)
		if operationErr != nil {
			return operationErr
		}
		if err := operations.requireNoRestoreTransaction(ctx); err != nil {
			return err
		}
		if _, _, err := operations.loadStateLocked(ctx); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	entries, err := os.ReadDir(storage.root)
	if err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), fullForgetGenerationStagePrefix) {
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return ErrFullForgetStageInvalid
			}
			if err := cleanupFullForgetGenerationStage(storage.root, entry.Name()); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(entry.Name(), fullForgetBackupStagePrefix) {
			return ErrFullForgetStageInvalid
		}
	}
	return ctx.Err()
}

func (storage *sqlCipherFullForgetStorage) EnsureFullForgetBackupTargetAbsent(
	ctx context.Context,
	operationID string,
	original FullForgetBackupRef,
	itemID string,
	activeItemSHA256 string,
) (FullForgetBackupRewriteResult, error) {
	if err := storage.validate(ctx, true, true); err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	if !validLocalBackupID(operationID) || !validFullForgetBackupRef(original) || !validFullForgetOwnerValue(itemID) || !isLocalBackupSHA256(activeItemSHA256) {
		return FullForgetBackupRewriteResult{}, ErrFullForgetInvalid
	}
	record, progress, err := storage.requireBackupOperation(ctx, operationID, original, itemID, activeItemSHA256)
	if err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	manifestPath := fullForgetBackupManifestPath(storage.root, operationID, original.BackupID)
	manifest, exists, err := readFullForgetBackupManifest(ctx, manifestPath)
	if err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	if exists {
		if manifest.OperationID != operationID || manifest.BackupID != original.BackupID || manifest.Original != original ||
			manifest.TargetItemID != itemID || manifest.ActiveItemSHA256 != activeItemSHA256 || manifest.StoreID != record.Review.StoreID {
			return FullForgetBackupRewriteResult{}, ErrFullForgetStageInvalid
		}
		if err := storage.reconcileFullForgetBackupManifest(ctx, manifestPath, manifest); err != nil {
			return FullForgetBackupRewriteResult{}, err
		}
		manifest, exists, err = readFullForgetBackupManifest(ctx, manifestPath)
		if err != nil || !exists || manifest.State != "committed" {
			return FullForgetBackupRewriteResult{}, errors.Join(ErrFullForgetStageInvalid, err)
		}
		return storage.fullForgetResult(ctx, manifest)
	}
	if !progress.TargetWasPresent {
		return FullForgetBackupRewriteResult{Backup: original, TargetAbsent: true, ReadbackVerified: true, ReceiptLineageID: original.ReceiptID}, nil
	}
	key, paths, err := storage.openLegacyActiveKey(ctx)
	if err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	defer wipe(key)
	activeConnector, err := sqlcipher.OpenReadOnlyConnector(paths.databasePath, key)
	if err != nil {
		return FullForgetBackupRewriteResult{}, errors.Join(ErrBackupInvalid, err)
	}
	defer activeConnector.Close()
	backupDirectory, exists, err := localBackupDirectory(paths.vaultRoot, false)
	if err != nil || !exists {
		return FullForgetBackupRewriteResult{}, errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	inventory, err := readLocalBackupInventoryWithKey(ctx, backupDirectory, key)
	if err != nil || !inventory.Complete || inventory.Issue != "" || inventory.UnavailableCount != 0 {
		return FullForgetBackupRewriteResult{}, errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	selected, ok := findLocalBackup(inventory.Backups, original.BackupID)
	if !ok {
		return FullForgetBackupRewriteResult{}, ErrFullForgetConflict
	}
	currentRef, err := fullForgetBackupRef(backupDirectory, selected)
	if err != nil || currentRef != original {
		return FullForgetBackupRewriteResult{}, errors.Join(ErrFullForgetConflict, err)
	}
	backupPath := filepath.Join(backupDirectory, localBackupFileName(original.CreatedAt, original.BackupID))
	if _, err := hashExactFullForgetBackup(backupPath, original.SizeBytes, original.SHA256); err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	backupReadConnector, err := sqlcipher.OpenReadOnlyConnector(backupPath, key)
	if err != nil {
		return FullForgetBackupRewriteResult{}, errors.Join(ErrBackupInvalid, err)
	}
	backupSnapshot, inspectErr := inspectFullForgetDatabase(ctx, backupReadConnector)
	closeBackupReadErr := backupReadConnector.Close()
	if err := errors.Join(inspectErr, closeBackupReadErr); err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	if backupSnapshot.StoreID != record.Review.StoreID || backupSnapshot.Revision == 0 || backupSnapshot.Revision > record.Review.StoreRevision {
		return FullForgetBackupRewriteResult{}, ErrFullForgetConflict
	}
	target, present := findContinuityDigest(backupSnapshot.Items, itemID)
	if !present || target.Version < 1 || !isLocalBackupSHA256(target.SHA256) {
		return FullForgetBackupRewriteResult{}, ErrFullForgetConflict
	}
	siblingDigest, siblingCount, err := digestContinuitySiblings(backupSnapshot.Items, itemID)
	if err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	manifest = fullForgetBackupManifest{
		Version: fullForgetBackupManifestVersion, State: "preparing", OperationID: operationID,
		BackupID: original.BackupID, Original: original, TargetItemID: itemID,
		ActiveItemSHA256: activeItemSHA256, BackupTargetVersion: target.Version,
		BackupTargetSHA256: target.SHA256, StoreID: backupSnapshot.StoreID,
		SourceRevision: backupSnapshot.Revision, SiblingDigestSHA256: siblingDigest,
		SiblingCount: siblingCount, StageDirectoryName: fullForgetBackupStageDirectoryName(operationID, original.BackupID),
		ReceiptLineageID: original.ReceiptID,
	}
	if err := writeFullForgetBackupManifest(ctx, storage.root, manifestPath, manifest); err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	if err := storage.prepareFullForgetBackupRewrite(ctx, manifestPath, manifest, backupDirectory, backupPath, selected, inventory, key); err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	manifest, exists, err = readFullForgetBackupManifest(ctx, manifestPath)
	if err != nil || !exists || manifest.State == "preparing" {
		return FullForgetBackupRewriteResult{}, errors.Join(ErrFullForgetStageInvalid, err)
	}
	if err := storage.reconcileFullForgetBackupManifest(ctx, manifestPath, manifest); err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	manifest, exists, err = readFullForgetBackupManifest(ctx, manifestPath)
	if err != nil || !exists || manifest.State != "committed" {
		return FullForgetBackupRewriteResult{}, errors.Join(ErrFullForgetStageInvalid, err)
	}
	return storage.fullForgetResult(ctx, manifest)
}

func (storage *sqlCipherFullForgetStorage) validate(ctx context.Context, requireExclusive, requireLease bool) error {
	if storage == nil || storage.opener == nil || storage.opener.protector == nil || storage.journal == nil || ctx == nil {
		return ErrFullForgetInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if requireLease && !storage.journal.hasActiveLease() && !storage.journal.hasSharedLease() {
		return ErrRestoreJournalLockRequired
	}
	if requireExclusive && !storage.journal.hasActiveLease() {
		return ErrRestoreJournalLockRequired
	}
	if storage.requireLocalService {
		if err := requireLocalServiceIdentity(); err != nil {
			return err
		}
	}
	if _, err := validateDataRoot(storage.root); err != nil {
		return err
	}
	return nil
}

func (storage *sqlCipherFullForgetStorage) openLegacyActiveKey(ctx context.Context) ([]byte, activeVaultPaths, error) {
	if err := ctx.Err(); err != nil {
		return nil, activeVaultPaths{}, err
	}
	paths, err := resolveActiveVaultPaths(ctx, storage.root, storage.journal)
	if err != nil {
		return nil, activeVaultPaths{}, err
	}
	if !paths.exchanged {
		if err := ensureNormalDirectory(paths.vaultRoot); err != nil {
			return nil, activeVaultPaths{}, err
		}
		if err := validateVaultDirectoryContents(paths.vaultRoot, true); err != nil {
			return nil, activeVaultPaths{}, err
		}
	}
	blob, err := readKeyEnvelope(paths.keyPath)
	if err != nil {
		return nil, activeVaultPaths{}, err
	}
	defer wipe(blob)
	key, err := storage.opener.protector.UnprotectForOwner(ctx, storage.opener.ownerSID, blob)
	if err != nil {
		return nil, activeVaultPaths{}, errors.Join(privatepersonal.ErrLocked, err)
	}
	if len(key) != sqlcipher.RequiredKeyBytes {
		wipe(key)
		return nil, activeVaultPaths{}, privatepersonal.ErrLocked
	}
	return key, paths, nil
}

func (storage *sqlCipherFullForgetStorage) inspectBackup(
	ctx context.Context,
	backupDirectory string,
	backup LocalBackupMetadata,
	key []byte,
	storeID string,
	activeRevision uint64,
	itemID string,
) (FullForgetBackupObservation, error) {
	ref, err := fullForgetBackupRef(backupDirectory, backup)
	if err != nil {
		return FullForgetBackupObservation{}, err
	}
	path := filepath.Join(backupDirectory, localBackupFileName(backup.CreatedAt, backup.ID))
	connector, err := sqlcipher.OpenReadOnlyConnector(path, key)
	if err != nil {
		return FullForgetBackupObservation{}, err
	}
	snapshot, inspectErr := inspectFullForgetDatabase(ctx, connector)
	closeErr := connector.Close()
	if err := errors.Join(inspectErr, closeErr); err != nil {
		return FullForgetBackupObservation{}, err
	}
	if snapshot.StoreID != storeID || snapshot.Revision == 0 || snapshot.Revision > activeRevision {
		return FullForgetBackupObservation{}, ErrFullForgetConflict
	}
	observed := FullForgetItemObservation{}
	if item, ok := findContinuityDigest(snapshot.Items, itemID); ok {
		observed = FullForgetItemObservation{Present: true, Version: item.Version, SHA256: item.SHA256}
	}
	return FullForgetBackupObservation{Backup: ref, TargetItem: observed}, nil
}

func inspectFullForgetDatabase(ctx context.Context, connector *sqlcipher.Connector) (privatepersonal.ContinuityDigestSnapshot, error) {
	if ctx == nil || connector == nil {
		return privatepersonal.ContinuityDigestSnapshot{}, ErrBackupInvalid
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	engineVersion, verifyErr := verifyPrivatePersonalDatabase(ctx, database)
	if verifyErr != nil || !strings.Contains(engineVersion, privatepersonal.RequiredSQLCipherVersion) {
		return privatepersonal.ContinuityDigestSnapshot{}, errors.Join(ErrBackupInvalid, verifyErr, database.Close())
	}
	snapshot, inspectErr := privatepersonal.InspectContinuityDigestSnapshot(ctx, database)
	closeErr := database.Close()
	if err := errors.Join(inspectErr, closeErr); err != nil {
		return privatepersonal.ContinuityDigestSnapshot{}, err
	}
	return snapshot, nil
}

func findContinuityDigest(items []privatepersonal.ContinuityItemDigest, itemID string) (privatepersonal.ContinuityItemDigest, bool) {
	index := sort.Search(len(items), func(index int) bool { return items[index].ID >= itemID })
	if index >= len(items) || items[index].ID != itemID {
		return privatepersonal.ContinuityItemDigest{}, false
	}
	return items[index], true
}

func findDigestPresent(items []privatepersonal.ContinuityItemDigest, itemID string) bool {
	_, present := findContinuityDigest(items, itemID)
	return present
}

func findLocalBackup(backups []LocalBackupMetadata, backupID string) (LocalBackupMetadata, bool) {
	for _, backup := range backups {
		if backup.ID == backupID {
			return backup, true
		}
	}
	return LocalBackupMetadata{}, false
}

func fullForgetBackupRef(directory string, backup LocalBackupMetadata) (FullForgetBackupRef, error) {
	if backup.Receipt == nil || backup.Availability != "verified" || !validateLocalBackupReceipt(*backup.Receipt) ||
		!receiptMatchesBackup(*backup.Receipt, backup) {
		return FullForgetBackupRef{}, ErrFullForgetInventoryIncomplete
	}
	receiptPath := filepath.Join(directory, localBackupReceiptPrefix+backup.ID+".json")
	receiptSize, receiptSHA, err := hashLocalBackupArtifact(receiptPath, maxLocalBackupReceiptBytes)
	if err != nil || receiptSize <= 0 {
		return FullForgetBackupRef{}, errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	return FullForgetBackupRef{
		BackupID: backup.ID, CreatedAt: backup.CreatedAt, SizeBytes: backup.SizeBytes,
		SHA256: backup.SHA256, ReceiptID: backup.Receipt.ReceiptID,
		ReceiptSHA256: receiptSHA, EngineVersion: backup.EngineVersion,
	}, nil
}

func verifyFullForgetStoreSnapshot(snapshot privatepersonal.Snapshot, storeID string, revision uint64, itemID string, itemVersion int, itemSHA256 string) error {
	if snapshot.StoreID != storeID || snapshot.Revision != revision {
		return ErrFullForgetConflict
	}
	for _, item := range snapshot.Items {
		if item.ID != itemID {
			continue
		}
		if len(item.Versions) == 0 || item.Versions[len(item.Versions)-1].Number != itemVersion {
			return ErrFullForgetConflict
		}
		digest, err := privatepersonal.ContinuityItemSHA256(item)
		if err != nil || digest != itemSHA256 {
			return errors.Join(ErrFullForgetConflict, err)
		}
		return nil
	}
	return ErrFullForgetConflict
}

func continuityItemDigestMap(items []agentcontext.ContinuityItem) (map[string]privatepersonal.ContinuityItemDigest, error) {
	result := make(map[string]privatepersonal.ContinuityItemDigest, len(items))
	for _, item := range items {
		if len(item.Versions) == 0 {
			return nil, ErrFullForgetConflict
		}
		digest, err := privatepersonal.ContinuityItemSHA256(item)
		if err != nil {
			return nil, err
		}
		if _, exists := result[item.ID]; exists {
			return nil, ErrFullForgetConflict
		}
		result[item.ID] = privatepersonal.ContinuityItemDigest{
			ID: item.ID, Kind: item.Kind, Version: item.Versions[len(item.Versions)-1].Number, SHA256: digest,
		}
	}
	return result, nil
}

func verifyFullForgetSiblingReadback(before, after []agentcontext.ContinuityItem, targetItemID string) error {
	beforeMap, err := continuityItemDigestMap(before)
	if err != nil {
		return err
	}
	afterMap, err := continuityItemDigestMap(after)
	if err != nil {
		return err
	}
	if len(beforeMap) != len(afterMap)+1 {
		return ErrFullForgetConflict
	}
	if _, exists := beforeMap[targetItemID]; !exists {
		return ErrFullForgetConflict
	}
	delete(beforeMap, targetItemID)
	if len(beforeMap) != len(afterMap) {
		return ErrFullForgetConflict
	}
	for id, beforeItem := range beforeMap {
		if afterItem, exists := afterMap[id]; !exists || afterItem != beforeItem {
			return ErrFullForgetConflict
		}
	}
	return nil
}

func containsContinuityItem(items []agentcontext.ContinuityItem, itemID string) bool {
	for _, item := range items {
		if item.ID == itemID {
			return true
		}
	}
	return false
}

func digestContinuitySiblings(items []privatepersonal.ContinuityItemDigest, targetItemID string) (string, int, error) {
	siblings := make([]privatepersonal.ContinuityItemDigest, 0, len(items))
	found := false
	for _, item := range items {
		if item.ID == targetItemID {
			if found || item.Version < 1 || !isLocalBackupSHA256(item.SHA256) {
				return "", 0, ErrFullForgetConflict
			}
			found = true
			continue
		}
		siblings = append(siblings, item)
	}
	if !found {
		return "", 0, ErrFullForgetConflict
	}
	encoded, err := json.Marshal(siblings)
	if err != nil {
		return "", 0, err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), len(siblings), nil
}

func digestContinuitySnapshotSiblings(snapshot privatepersonal.ContinuityDigestSnapshot, targetItemID string) (string, int, error) {
	siblings := make([]privatepersonal.ContinuityItemDigest, 0, len(snapshot.Items))
	for _, item := range snapshot.Items {
		if item.ID == targetItemID {
			return "", 0, ErrFullForgetConflict
		}
		siblings = append(siblings, item)
	}
	encoded, err := json.Marshal(siblings)
	if err != nil {
		return "", 0, err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), len(siblings), nil
}

func hashExactFullForgetBackup(path string, expectedSize int64, expectedSHA256 string) (int64, error) {
	size, digest, err := hashLocalBackupFile(path)
	if err != nil || size != expectedSize || digest != expectedSHA256 {
		return size, errors.Join(ErrFullForgetConflict, err)
	}
	return size, nil
}

func (storage *sqlCipherFullForgetStorage) requireOperationRecord(ctx context.Context, operationID string, review FullForgetReview) error {
	record, exists, err := readFullForgetOperationRecord(ctx, storage.root, false)
	if err != nil || !exists || record.Review != review || record.Review.OperationID != operationID {
		return errors.Join(ErrFullForgetJournalInvalid, err)
	}
	return nil
}

func (storage *sqlCipherFullForgetStorage) requireBackupOperation(
	ctx context.Context,
	operationID string,
	original FullForgetBackupRef,
	itemID string,
	activeSHA256 string,
) (fullForgetOperationRecord, fullForgetBackupProgress, error) {
	record, exists, err := readFullForgetOperationRecord(ctx, storage.root, false)
	if err != nil || !exists || record.Review.OperationID != operationID || record.Review.ItemID != itemID ||
		record.Review.ItemSHA256 != activeSHA256 {
		return fullForgetOperationRecord{}, fullForgetBackupProgress{}, errors.Join(ErrFullForgetJournalInvalid, err)
	}
	for _, progress := range record.Backups {
		if progress.Original.BackupID == original.BackupID {
			if progress.Original != original || !progress.TargetWasPresent {
				return fullForgetOperationRecord{}, fullForgetBackupProgress{}, ErrFullForgetConflict
			}
			return record, progress, nil
		}
	}
	return fullForgetOperationRecord{}, fullForgetBackupProgress{}, ErrFullForgetConflict
}

type fullForgetBackupManifest struct {
	Version             int                                       `json:"version"`
	State               string                                    `json:"state"`
	OperationID         string                                    `json:"operation_id"`
	BackupID            string                                    `json:"backup_id"`
	Original            FullForgetBackupRef                       `json:"original"`
	New                 FullForgetBackupRef                       `json:"new,omitempty"`
	TargetItemID        string                                    `json:"target_item_id"`
	ActiveItemSHA256    string                                    `json:"active_item_sha256"`
	BackupTargetVersion int                                       `json:"backup_target_version"`
	BackupTargetSHA256  string                                    `json:"backup_target_sha256"`
	StoreID             string                                    `json:"store_id"`
	SourceRevision      uint64                                    `json:"source_revision"`
	SiblingDigestSHA256 string                                    `json:"sibling_digest_sha256"`
	SiblingCount        int                                       `json:"sibling_count"`
	StageDirectoryName  string                                    `json:"stage_directory_name"`
	ReceiptLineageID    string                                    `json:"receipt_lineage_id"`
	NewReceipt          privatepersonal.ManagedLocalBackupReceipt `json:"new_receipt,omitempty"`
	IntegritySHA256     string                                    `json:"integrity_sha256"`
}

func (storage *sqlCipherFullForgetStorage) prepareFullForgetBackupRewrite(
	ctx context.Context,
	manifestPath string,
	manifest fullForgetBackupManifest,
	backupDirectory string,
	backupPath string,
	selected LocalBackupMetadata,
	inventory privatepersonal.ManagedLocalBackupInventory,
	key []byte,
) error {
	stageDirectory := filepath.Join(storage.root, manifest.StageDirectoryName)
	if filepath.Dir(stageDirectory) != storage.root || filepath.Base(stageDirectory) != manifest.StageDirectoryName {
		return ErrUnsafePath
	}
	if _, err := os.Lstat(stageDirectory); err == nil {
		return ErrFullForgetStageInvalid
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	if err := os.Mkdir(stageDirectory, 0o700); err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	if err := ensureNormalDirectory(stageDirectory); err != nil {
		return err
	}
	sourcePath := filepath.Join(stageDirectory, fullForgetBackupStageDatabase)
	outputPath := filepath.Join(stageDirectory, fullForgetBackupStageOutput)
	if err := copyExactFullForgetBackup(ctx, backupPath, sourcePath, manifest.Original.SizeBytes, manifest.Original.SHA256); err != nil {
		return err
	}
	connector, err := sqlcipher.OpenExistingConnector(sourcePath, key)
	if err != nil {
		return errors.Join(ErrBackupInvalid, err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: database, SyntheticOnly: true})
	if err != nil {
		return errors.Join(err, database.Close(), connector.Close())
	}
	before, err := store.Snapshot(ctx)
	if err != nil {
		return errors.Join(err, store.Close(), connector.Close())
	}
	if before.StoreID != manifest.StoreID || before.Revision != manifest.SourceRevision {
		return errors.Join(ErrFullForgetConflict, store.Close(), connector.Close())
	}
	target, found := continuityItemByID(before.Items, manifest.TargetItemID)
	if !found || len(target.Versions) == 0 || target.Versions[len(target.Versions)-1].Number != manifest.BackupTargetVersion {
		return errors.Join(ErrFullForgetConflict, store.Close(), connector.Close())
	}
	targetDigest, err := privatepersonal.ContinuityItemSHA256(target)
	if err != nil || targetDigest != manifest.BackupTargetSHA256 {
		return errors.Join(ErrFullForgetConflict, err, store.Close(), connector.Close())
	}
	beforeSiblingDigest, beforeSiblingCount, err := continuityItemSiblingDigest(before.Items, manifest.TargetItemID)
	if err != nil || beforeSiblingDigest != manifest.SiblingDigestSHA256 || beforeSiblingCount != manifest.SiblingCount {
		return errors.Join(ErrFullForgetConflict, err, store.Close(), connector.Close())
	}
	removed, err := store.Forget(ctx, manifest.StoreID, manifest.SourceRevision, manifest.TargetItemID, manifest.BackupTargetVersion)
	if err != nil {
		return errors.Join(err, store.Close(), connector.Close())
	}
	if !removed.Removed || !removed.AbsentFromStore || removed.Revision != manifest.SourceRevision+1 {
		return errors.Join(ErrFullForgetConflict, store.Close(), connector.Close())
	}
	after, snapshotErr := store.Snapshot(ctx)
	storeCloseErr := store.Close()
	connectorCloseErr := connector.Close()
	if err := errors.Join(snapshotErr, storeCloseErr, connectorCloseErr); err != nil {
		return err
	}
	if after.StoreID != manifest.StoreID || after.Revision != manifest.SourceRevision+1 || containsContinuityItem(after.Items, manifest.TargetItemID) {
		return ErrFullForgetConflict
	}
	if err := verifyFullForgetSiblingReadback(before.Items, after.Items, manifest.TargetItemID); err != nil {
		return err
	}
	outputConnector, err := sqlcipher.OpenExistingConnector(sourcePath, key)
	if err != nil {
		return errors.Join(ErrBackupInvalid, err)
	}
	writeErr := outputConnector.WriteEncryptedSnapshotInSameDirectoryWithLimit(ctx, outputPath, maxLocalBackupBytes)
	closeOutputErr := outputConnector.Close()
	if err := errors.Join(writeErr, closeOutputErr); err != nil {
		return errors.Join(ErrBackupInvalid, err)
	}
	readbackConnector, err := sqlcipher.OpenReadOnlyConnector(outputPath, key)
	if err != nil {
		return errors.Join(ErrBackupInvalid, err)
	}
	readback, inspectErr := inspectFullForgetDatabase(ctx, readbackConnector)
	closeReadbackErr := readbackConnector.Close()
	if err := errors.Join(inspectErr, closeReadbackErr); err != nil {
		return err
	}
	if readback.StoreID != manifest.StoreID || readback.Revision != manifest.SourceRevision+1 || findDigestPresent(readback.Items, manifest.TargetItemID) {
		return ErrFullForgetConflict
	}
	afterSiblingDigest, afterSiblingCount, err := digestContinuitySnapshotSiblings(readback, manifest.TargetItemID)
	if err != nil || afterSiblingDigest != manifest.SiblingDigestSHA256 || afterSiblingCount != manifest.SiblingCount {
		return errors.Join(ErrFullForgetConflict, err)
	}
	outputSize, outputSHA256, err := hashLocalBackupFile(outputPath)
	if err != nil || outputSize <= 0 || outputSize > maxLocalBackupBytes {
		return errors.Join(ErrBackupInvalid, err)
	}
	metadata := LocalBackupMetadata{
		ID: selected.ID, CreatedAt: selected.CreatedAt, SizeBytes: outputSize,
		SHA256: outputSHA256, EngineVersion: selected.EngineVersion,
	}
	if inventory.Retention.EntryCount < 1 || inventory.Retention.EntryCount > maxLocalBackupCount || inventory.Retention.PayloadBytes < selected.SizeBytes {
		return ErrFullForgetInventoryIncomplete
	}
	recordedAt := storage.now().UTC().Round(0)
	if recordedAt.IsZero() {
		return ErrFullForgetInvalid
	}
	newReceipt := makeLocalBackupReceipt(metadata, "verified", "", inventory.Retention.EntryCount-1,
		inventory.Retention.PayloadBytes-selected.SizeBytes, recordedAt)
	if !validateLocalBackupReceipt(newReceipt) {
		return ErrBackupInvalid
	}
	encodedReceipt, err := json.Marshal(newReceipt)
	if err != nil {
		return err
	}
	receiptDigest := sha256.Sum256(encodedReceipt)
	manifest.New = FullForgetBackupRef{
		BackupID: metadata.ID, CreatedAt: metadata.CreatedAt, SizeBytes: metadata.SizeBytes,
		SHA256: metadata.SHA256, ReceiptID: newReceipt.ReceiptID,
		ReceiptSHA256: hex.EncodeToString(receiptDigest[:]), EngineVersion: metadata.EngineVersion,
	}
	manifest.NewReceipt = newReceipt
	manifest.State = "prepared"
	if err := writeFullForgetBackupManifest(ctx, storage.root, manifestPath, manifest); err != nil {
		return err
	}
	if storage.fault != nil {
		if err := storage.fault("after-backup-output-ready"); err != nil {
			return err
		}
	}
	return nil
}

func (storage *sqlCipherFullForgetStorage) reconcileFullForgetBackupManifest(
	ctx context.Context,
	manifestPath string,
	manifest fullForgetBackupManifest,
) error {
	if !validFullForgetBackupManifest(manifest) {
		return ErrFullForgetStageInvalid
	}
	if manifest.State == "preparing" {
		if err := storage.verifyOriginalBackupPair(ctx, manifest); err != nil {
			return err
		}
		if err := cleanupFullForgetBackupStageDirectory(storage.root, manifest.StageDirectoryName); err != nil {
			return err
		}
		return removeFullForgetBackupManifest(manifestPath)
	}
	key, paths, err := storage.openLegacyActiveKey(ctx)
	if err != nil {
		return err
	}
	defer wipe(key)
	backupDirectory, exists, err := localBackupDirectory(paths.vaultRoot, false)
	if err != nil || !exists {
		return errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	backupPath := filepath.Join(backupDirectory, localBackupFileName(manifest.Original.CreatedAt, manifest.BackupID))
	receiptPath := filepath.Join(backupDirectory, localBackupReceiptPrefix+manifest.BackupID+".json")
	dataSize, dataSHA, dataErr := hashLocalBackupFile(backupPath)
	if dataErr != nil {
		return errors.Join(ErrFullForgetStageInvalid, dataErr)
	}
	currentIsOriginal := dataSize == manifest.Original.SizeBytes && dataSHA == manifest.Original.SHA256
	currentIsNew := dataSize == manifest.New.SizeBytes && dataSHA == manifest.New.SHA256
	if !currentIsOriginal && !currentIsNew {
		return ErrFullForgetStageInvalid
	}
	if currentIsOriginal {
		receipt, receiptErr := readLocalBackupReceipt(backupDirectory, localBackupReceiptPrefix+manifest.BackupID+".json")
		receiptSize, receiptSHA, hashErr := hashLocalBackupArtifact(receiptPath, maxLocalBackupReceiptBytes)
		if receiptErr != nil || hashErr != nil || receiptSize <= 0 || receiptSHA != manifest.Original.ReceiptSHA256 || receipt.ReceiptID != manifest.Original.ReceiptID {
			return errors.Join(ErrFullForgetStageInvalid, receiptErr, hashErr)
		}
		if manifest.State == "data-published" || manifest.State == "committed" {
			return ErrFullForgetStageInvalid
		}
		if err := storage.publishFullForgetBackupSnapshot(ctx, manifest, backupDirectory, backupPath); err != nil {
			return err
		}
	}
	if err := verifyExactFullForgetBackupRef(backupPath, manifest.New); err != nil {
		return err
	}
	if manifest.State == "prepared" {
		manifest.State = "data-published"
		if err := writeFullForgetBackupManifest(ctx, storage.root, manifestPath, manifest); err != nil {
			return err
		}
	}
	if err := storage.publishFullForgetBackupReceipt(ctx, manifest, backupDirectory); err != nil {
		return err
	}
	manifest.State = "committed"
	if err := writeFullForgetBackupManifest(ctx, storage.root, manifestPath, manifest); err != nil {
		return err
	}
	if err := cleanupFullForgetBackupStageDirectory(storage.root, manifest.StageDirectoryName); err != nil {
		return err
	}
	if storage.fault != nil {
		if err := storage.fault("after-backup-pair-readback"); err != nil {
			return err
		}
	}
	return storage.verifyCommittedFullForgetBackup(ctx, manifest)
}

func (storage *sqlCipherFullForgetStorage) verifyOriginalBackupPair(ctx context.Context, manifest fullForgetBackupManifest) error {
	key, paths, err := storage.openLegacyActiveKey(ctx)
	if err != nil {
		return err
	}
	defer wipe(key)
	backupDirectory, exists, err := localBackupDirectory(paths.vaultRoot, false)
	if err != nil || !exists {
		return errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	backupPath := filepath.Join(backupDirectory, localBackupFileName(manifest.Original.CreatedAt, manifest.BackupID))
	if _, err := hashExactFullForgetBackup(backupPath, manifest.Original.SizeBytes, manifest.Original.SHA256); err != nil {
		return err
	}
	receipt, err := readLocalBackupReceipt(backupDirectory, localBackupReceiptPrefix+manifest.BackupID+".json")
	if err != nil || receipt.ReceiptID != manifest.Original.ReceiptID {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	_, receiptSHA, err := hashLocalBackupArtifact(filepath.Join(backupDirectory, localBackupReceiptPrefix+manifest.BackupID+".json"), maxLocalBackupReceiptBytes)
	if err != nil || receiptSHA != manifest.Original.ReceiptSHA256 {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	return nil
}

func (storage *sqlCipherFullForgetStorage) publishFullForgetBackupSnapshot(
	ctx context.Context,
	manifest fullForgetBackupManifest,
	backupDirectory string,
	backupPath string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	stageDirectory := filepath.Join(storage.root, manifest.StageDirectoryName)
	outputPath := filepath.Join(stageDirectory, fullForgetBackupStageOutput)
	stageName := localBackupStagePrefix + manifest.BackupID + ".db"
	backupStagePath := filepath.Join(backupDirectory, stageName)
	if _, err := os.Lstat(backupStagePath); err == nil {
		if _, hashErr := hashExactFullForgetBackup(backupStagePath, manifest.New.SizeBytes, manifest.New.SHA256); hashErr != nil {
			return ErrFullForgetStageInvalid
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.Join(ErrFullForgetStageInvalid, err)
	} else {
		if _, err := os.Lstat(outputPath); err != nil {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
		if _, err := hashExactFullForgetBackup(outputPath, manifest.New.SizeBytes, manifest.New.SHA256); err != nil {
			return err
		}
		if err := moveFullForgetFile(outputPath, backupStagePath, false); err != nil {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
	}
	if _, err := hashExactFullForgetBackup(backupStagePath, manifest.New.SizeBytes, manifest.New.SHA256); err != nil {
		return err
	}
	if err := verifyOriginalBackupPair(ctx, backupDirectory, manifest); err != nil {
		return err
	}
	if err := moveFullForgetFile(backupStagePath, backupPath, true); err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	if err := verifyExactFullForgetBackupRef(backupPath, manifest.New); err != nil {
		return err
	}
	if storage.fault != nil {
		if err := storage.fault("after-backup-data-publish"); err != nil {
			return err
		}
	}
	return nil
}

func verifyOriginalBackupPair(ctx context.Context, backupDirectory string, manifest fullForgetBackupManifest) error {
	backupPath := filepath.Join(backupDirectory, localBackupFileName(manifest.Original.CreatedAt, manifest.BackupID))
	if _, err := hashExactFullForgetBackup(backupPath, manifest.Original.SizeBytes, manifest.Original.SHA256); err != nil {
		return err
	}
	receipt, err := readLocalBackupReceipt(backupDirectory, localBackupReceiptPrefix+manifest.BackupID+".json")
	if err != nil || receipt.ReceiptID != manifest.Original.ReceiptID {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	_, receiptSHA, err := hashLocalBackupArtifact(filepath.Join(backupDirectory, localBackupReceiptPrefix+manifest.BackupID+".json"), maxLocalBackupReceiptBytes)
	if err != nil || receiptSHA != manifest.Original.ReceiptSHA256 {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	return ctx.Err()
}

func (storage *sqlCipherFullForgetStorage) publishFullForgetBackupReceipt(
	ctx context.Context,
	manifest fullForgetBackupManifest,
	backupDirectory string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	finalName := localBackupReceiptPrefix + manifest.BackupID + ".json"
	finalPath := filepath.Join(backupDirectory, finalName)
	stageName := localBackupReceiptStage + manifest.BackupID + ".json"
	stagePath := filepath.Join(backupDirectory, stageName)
	_, currentSHA, hashErr := hashLocalBackupArtifact(finalPath, maxLocalBackupReceiptBytes)
	if hashErr == nil && currentSHA == manifest.New.ReceiptSHA256 {
		receipt, err := readLocalBackupReceipt(backupDirectory, finalName)
		if err != nil || receipt.ReceiptID != manifest.NewReceipt.ReceiptID {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
		return nil
	}
	if hashErr != nil {
		return errors.Join(ErrFullForgetStageInvalid, hashErr)
	}
	if currentSHA != manifest.Original.ReceiptSHA256 {
		return ErrFullForgetStageInvalid
	}
	if _, err := os.Lstat(stagePath); errors.Is(err, os.ErrNotExist) {
		if err := writeFullForgetReceiptStage(stagePath, manifest.NewReceipt, manifest.New.ReceiptSHA256); err != nil {
			return err
		}
	} else if err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	} else {
		_, stageSHA, err := hashLocalBackupArtifact(stagePath, maxLocalBackupReceiptBytes)
		if err != nil || stageSHA != manifest.New.ReceiptSHA256 {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
	}
	if err := moveFullForgetFile(stagePath, finalPath, true); err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	readback, err := readLocalBackupReceipt(backupDirectory, finalName)
	_, readbackSHA, hashErr := hashLocalBackupArtifact(finalPath, maxLocalBackupReceiptBytes)
	if err != nil || hashErr != nil || readback.ReceiptID != manifest.NewReceipt.ReceiptID || readbackSHA != manifest.New.ReceiptSHA256 {
		return errors.Join(ErrFullForgetStageInvalid, err, hashErr)
	}
	return nil
}

func (storage *sqlCipherFullForgetStorage) verifyCommittedFullForgetBackup(ctx context.Context, manifest fullForgetBackupManifest) error {
	if manifest.State != "committed" {
		return ErrFullForgetStageInvalid
	}
	key, paths, err := storage.openLegacyActiveKey(ctx)
	if err != nil {
		return err
	}
	defer wipe(key)
	activeConnector, err := sqlcipher.OpenReadOnlyConnector(paths.databasePath, key)
	if err != nil {
		return errors.Join(ErrBackupInvalid, err)
	}
	defer activeConnector.Close()
	backupDirectory, exists, err := localBackupDirectory(paths.vaultRoot, false)
	if err != nil || !exists {
		return errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	inventory, err := readLocalBackupInventoryWithKey(ctx, backupDirectory, key)
	if err != nil || !inventory.Complete || inventory.Issue != "" || inventory.UnavailableCount != 0 {
		return errors.Join(ErrFullForgetInventoryIncomplete, err)
	}
	selected, found := findLocalBackup(inventory.Backups, manifest.BackupID)
	if !found {
		return ErrFullForgetInventoryIncomplete
	}
	ref, err := fullForgetBackupRef(backupDirectory, selected)
	if err != nil || ref != manifest.New {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	backupPath := filepath.Join(backupDirectory, localBackupFileName(manifest.New.CreatedAt, manifest.New.BackupID))
	connector, err := sqlcipher.OpenReadOnlyConnector(backupPath, key)
	if err != nil {
		return errors.Join(ErrBackupInvalid, err)
	}
	snapshot, inspectErr := inspectFullForgetDatabase(ctx, connector)
	closeErr := connector.Close()
	if err := errors.Join(inspectErr, closeErr); err != nil {
		return err
	}
	if snapshot.StoreID != manifest.StoreID || snapshot.Revision != manifest.SourceRevision+1 || findDigestPresent(snapshot.Items, manifest.TargetItemID) {
		return ErrFullForgetStageInvalid
	}
	siblingDigest, siblingCount, err := digestContinuitySnapshotSiblings(snapshot, manifest.TargetItemID)
	if err != nil || siblingDigest != manifest.SiblingDigestSHA256 || siblingCount != manifest.SiblingCount {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	return nil
}

func (storage *sqlCipherFullForgetStorage) fullForgetResult(ctx context.Context, manifest fullForgetBackupManifest) (FullForgetBackupRewriteResult, error) {
	if err := storage.verifyCommittedFullForgetBackup(ctx, manifest); err != nil {
		return FullForgetBackupRewriteResult{}, err
	}
	return FullForgetBackupRewriteResult{
		Backup: manifest.New, TargetAbsent: true, ReadbackVerified: true,
		ReceiptLineageID: manifest.ReceiptLineageID,
	}, nil
}

func (storage *sqlCipherFullForgetStorage) recoverManifestStages(ctx context.Context) error {
	entries, err := os.ReadDir(storage.root)
	if err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, fullForgetBackupManifestPrefix) || !strings.HasSuffix(name, ".tmp") {
			continue
		}
		finalName := strings.TrimSuffix(name, ".tmp")
		operationID, backupID, ok := parseFullForgetBackupManifestName(finalName)
		if !ok || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return ErrFullForgetStageInvalid
		}
		manifestPath := filepath.Join(storage.root, finalName)
		stagePath := filepath.Join(storage.root, name)
		staged, stagedExists, err := readFullForgetBackupManifest(ctx, stagePath)
		if err != nil || !stagedExists || staged.OperationID != operationID || staged.BackupID != backupID {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
		current, exists, err := readFullForgetBackupManifest(ctx, manifestPath)
		if err != nil {
			return err
		}
		if exists {
			if err := validateFullForgetBackupManifestTransition(current, true, staged); err != nil {
				return err
			}
		}
		if err := moveFullForgetFile(stagePath, manifestPath, exists); err != nil {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
		readback, readbackExists, err := readFullForgetBackupManifest(ctx, manifestPath)
		if err != nil || !readbackExists || !reflect.DeepEqual(readback, staged) {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
	}
	return ctx.Err()
}

func (storage *sqlCipherFullForgetStorage) verifyCommittedFullForgetBackupForCleanup(ctx context.Context, manifest fullForgetBackupManifest) error {
	return storage.verifyCommittedFullForgetBackup(ctx, manifest)
}

func fullForgetBackupManifestPath(root, operationID, backupID string) string {
	return filepath.Join(root, fullForgetBackupManifestName(operationID, backupID))
}

func fullForgetBackupManifestName(operationID, backupID string) string {
	return fullForgetBackupManifestPrefix + operationID + "-" + backupID + ".json"
}

func fullForgetBackupStageDirectoryName(operationID, backupID string) string {
	return fullForgetBackupStagePrefix + operationID + "-" + backupID
}

func parseFullForgetBackupManifestName(name string) (string, string, bool) {
	if filepath.Base(name) != name || !strings.HasPrefix(name, fullForgetBackupManifestPrefix) || !strings.HasSuffix(name, ".json") {
		return "", "", false
	}
	value := strings.TrimSuffix(strings.TrimPrefix(name, fullForgetBackupManifestPrefix), ".json")
	if len(value) != 65 || value[32] != '-' {
		return "", "", false
	}
	operationID, backupID := value[:32], value[33:]
	return operationID, backupID, validLocalBackupID(operationID) && validLocalBackupID(backupID)
}

func readFullForgetBackupManifest(ctx context.Context, path string) (fullForgetBackupManifest, bool, error) {
	if ctx == nil || ctx.Err() != nil || path == "" || filepath.Clean(path) != path || filepath.Base(path) == "." || filepath.Base(path) == ".." {
		if ctx != nil && ctx.Err() != nil {
			return fullForgetBackupManifest{}, false, ctx.Err()
		}
		return fullForgetBackupManifest{}, false, ErrFullForgetStageInvalid
	}
	file, info, err := openRestoreJournalFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return fullForgetBackupManifest{}, false, nil
	}
	if err != nil {
		return fullForgetBackupManifest{}, false, errors.Join(ErrFullForgetStageInvalid, err)
	}
	defer file.Close()
	if err := validateRestoreJournalFileInformation(info, false); err != nil {
		return fullForgetBackupManifest{}, false, errors.Join(ErrFullForgetStageInvalid, err)
	}
	size := restoreJournalFileSize(info)
	if size < 1 || size > fullForgetBackupManifestLimit {
		return fullForgetBackupManifest{}, false, ErrFullForgetStageInvalid
	}
	encoded, err := io.ReadAll(io.LimitReader(file, fullForgetBackupManifestLimit+1))
	if err != nil || int64(len(encoded)) != size || len(encoded) > fullForgetBackupManifestLimit {
		return fullForgetBackupManifest{}, false, errors.Join(ErrFullForgetStageInvalid, err)
	}
	var manifest fullForgetBackupManifest
	if err := strictjson.Decode(encoded, &manifest); err != nil || !validFullForgetBackupManifest(manifest) {
		return fullForgetBackupManifest{}, false, errors.Join(ErrFullForgetStageInvalid, err)
	}
	manifestName := filepath.Base(path)
	if strings.HasSuffix(manifestName, ".tmp") {
		manifestName = strings.TrimSuffix(manifestName, ".tmp")
	}
	nameOperationID, nameBackupID, ok := parseFullForgetBackupManifestName(manifestName)
	if !ok || manifest.OperationID != nameOperationID || manifest.BackupID != nameBackupID {
		return fullForgetBackupManifest{}, false, ErrFullForgetStageInvalid
	}
	return manifest, true, nil
}

func writeFullForgetBackupManifest(ctx context.Context, root, path string, next fullForgetBackupManifest) error {
	if ctx == nil || ctx.Err() != nil {
		if ctx != nil {
			return ctx.Err()
		}
		return ErrFullForgetStageInvalid
	}
	if filepath.Dir(path) != root || path != fullForgetBackupManifestPath(root, next.OperationID, next.BackupID) ||
		!validFullForgetBackupManifestWithoutIntegrity(next) {
		return ErrFullForgetStageInvalid
	}
	previous, exists, err := readFullForgetBackupManifest(ctx, path)
	if err != nil {
		return err
	}
	if err := validateFullForgetBackupManifestTransition(previous, exists, next); err != nil {
		return err
	}
	next.IntegritySHA256 = fullForgetBackupManifestDigest(next)
	encoded, err := json.Marshal(next)
	if err != nil || len(encoded) == 0 || len(encoded) > fullForgetBackupManifestLimit {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	stagePath := path + ".tmp"
	if exists, err := restoreJournalPathExists(stagePath); err != nil || exists {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	file, err := os.OpenFile(stagePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	written, writeErr := file.Write(encoded)
	if writeErr == nil && written != len(encoded) {
		writeErr = io.ErrShortWrite
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	if err := verifyRegularSingleLink(stagePath, false); err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	if err := moveFullForgetFile(stagePath, path, exists); err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	readback, readbackExists, err := readFullForgetBackupManifest(ctx, path)
	if err != nil || !readbackExists || !reflect.DeepEqual(readback, next) {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	return nil
}

func validFullForgetBackupManifestWithoutIntegrity(manifest fullForgetBackupManifest) bool {
	if manifest.Version != fullForgetBackupManifestVersion || !validLocalBackupID(manifest.OperationID) ||
		!validLocalBackupID(manifest.BackupID) || manifest.BackupID != manifest.Original.BackupID ||
		!validFullForgetBackupRef(manifest.Original) || manifest.TargetItemID == "" || !validFullForgetOwnerValue(manifest.TargetItemID) ||
		!isLocalBackupSHA256(manifest.ActiveItemSHA256) || manifest.BackupTargetVersion < 1 ||
		!isLocalBackupSHA256(manifest.BackupTargetSHA256) || !validFullForgetStoreID(manifest.StoreID) ||
		manifest.SourceRevision == 0 || manifest.SiblingCount < 0 || manifest.SiblingCount > 100000 ||
		!isLocalBackupSHA256(manifest.SiblingDigestSHA256) || manifest.StageDirectoryName != fullForgetBackupStageDirectoryName(manifest.OperationID, manifest.BackupID) ||
		manifest.ReceiptLineageID != manifest.Original.ReceiptID {
		return false
	}
	switch manifest.State {
	case "preparing":
		if manifest.New != (FullForgetBackupRef{}) || manifest.NewReceipt != (privatepersonal.ManagedLocalBackupReceipt{}) {
			return false
		}
	case "prepared", "data-published", "committed":
		if !validFullForgetBackupRef(manifest.New) || manifest.New.BackupID != manifest.BackupID ||
			!manifest.New.CreatedAt.Equal(manifest.Original.CreatedAt) || manifest.New.ReceiptID == manifest.Original.ReceiptID ||
			!validateLocalBackupReceipt(manifest.NewReceipt) || manifest.NewReceipt.BackupID != manifest.BackupID ||
			manifest.NewReceipt.ReceiptID != manifest.New.ReceiptID || !receiptMatchesBackup(manifest.NewReceipt, LocalBackupMetadata{
			ID: manifest.New.BackupID, CreatedAt: manifest.New.CreatedAt, SizeBytes: manifest.New.SizeBytes,
			SHA256: manifest.New.SHA256, EngineVersion: manifest.New.EngineVersion,
		}) {
			return false
		}
		encodedReceipt, err := json.Marshal(manifest.NewReceipt)
		if err != nil {
			return false
		}
		receiptDigest := sha256.Sum256(encodedReceipt)
		if manifest.New.ReceiptSHA256 != hex.EncodeToString(receiptDigest[:]) {
			return false
		}
	default:
		return false
	}
	return true
}

func validFullForgetBackupManifest(manifest fullForgetBackupManifest) bool {
	return validFullForgetBackupManifestWithoutIntegrity(manifest) && isLocalBackupSHA256(manifest.IntegritySHA256) &&
		manifest.IntegritySHA256 == fullForgetBackupManifestDigest(manifest)
}

func fullForgetBackupManifestDigest(manifest fullForgetBackupManifest) string {
	manifest.IntegritySHA256 = ""
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func validateFullForgetBackupManifestTransition(previous fullForgetBackupManifest, exists bool, next fullForgetBackupManifest) error {
	if !validFullForgetBackupManifestWithoutIntegrity(next) {
		return ErrFullForgetStageInvalid
	}
	if !exists {
		if next.State != "preparing" {
			return ErrFullForgetStageInvalid
		}
		return nil
	}
	if !validFullForgetBackupManifest(previous) || previous.OperationID != next.OperationID || previous.BackupID != next.BackupID ||
		previous.Original != next.Original || previous.TargetItemID != next.TargetItemID ||
		previous.ActiveItemSHA256 != next.ActiveItemSHA256 || previous.BackupTargetVersion != next.BackupTargetVersion ||
		previous.BackupTargetSHA256 != next.BackupTargetSHA256 || previous.StoreID != next.StoreID ||
		previous.SourceRevision != next.SourceRevision || previous.SiblingDigestSHA256 != next.SiblingDigestSHA256 ||
		previous.SiblingCount != next.SiblingCount || previous.StageDirectoryName != next.StageDirectoryName ||
		previous.ReceiptLineageID != next.ReceiptLineageID {
		return ErrFullForgetStageInvalid
	}
	previousRank, nextRank := fullForgetBackupManifestRank(previous.State), fullForgetBackupManifestRank(next.State)
	if nextRank < previousRank || nextRank == 0 || nextRank > previousRank+1 {
		return ErrFullForgetStageInvalid
	}
	if previous.State != "preparing" && (previous.New != next.New || previous.NewReceipt != next.NewReceipt) {
		return ErrFullForgetStageInvalid
	}
	if previous.State == "preparing" && next.State != "prepared" && next.State != "preparing" {
		return ErrFullForgetStageInvalid
	}
	return nil
}

func fullForgetBackupManifestRank(state string) int {
	switch state {
	case "preparing":
		return 1
	case "prepared":
		return 2
	case "data-published":
		return 3
	case "committed":
		return 4
	default:
		return 0
	}
}

func moveFullForgetFile(source, destination string, replace bool) error {
	if source == "" || destination == "" || filepath.Clean(source) != source || filepath.Clean(destination) != destination {
		return ErrUnsafePath
	}
	if err := verifyRegularSingleLink(source, true); err != nil {
		return err
	}
	if err := ensureNormalDirectory(filepath.Dir(source)); err != nil {
		return err
	}
	if err := ensureNormalDirectory(filepath.Dir(destination)); err != nil {
		return err
	}
	sourcePointer, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return ErrUnsafePath
	}
	destinationPointer, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return ErrUnsafePath
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if replace {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	return windows.MoveFileEx(sourcePointer, destinationPointer, flags)
}

func writeFullForgetReceiptStage(path string, receipt privatepersonal.ManagedLocalBackupReceipt, expectedSHA256 string) error {
	if !validateLocalBackupReceipt(receipt) || !isLocalBackupSHA256(expectedSHA256) || filepath.Base(path) != localBackupReceiptStage+receipt.BackupID+".json" {
		return ErrBackupInvalid
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(encoded)
	if hex.EncodeToString(digest[:]) != expectedSHA256 {
		return ErrBackupInvalid
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	written, writeErr := file.Write(encoded)
	if writeErr == nil && written != len(encoded) {
		writeErr = io.ErrShortWrite
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	return verifyRegularSingleLink(path, false)
}

func copyExactFullForgetBackup(ctx context.Context, sourcePath, destinationPath string, expectedSize int64, expectedSHA256 string) error {
	if ctx == nil || expectedSize <= 0 || expectedSize > maxLocalBackupBytes || !isLocalBackupSHA256(expectedSHA256) ||
		filepath.Dir(destinationPath) == "" || filepath.Base(destinationPath) != fullForgetBackupStageDatabase {
		return ErrFullForgetStageInvalid
	}
	source, size, err := openLocalBackupFile(sourcePath)
	if err != nil || size != expectedSize {
		return errors.Join(ErrFullForgetConflict, err)
	}
	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err, source.Close())
	}
	hasher := sha256.New()
	limited := io.LimitReader(source, expectedSize+1)
	reader := &fullForgetContextReader{ctx: ctx, reader: limited}
	written, copyErr := io.Copy(io.MultiWriter(destination, hasher), reader)
	syncErr := destination.Sync()
	closeDestinationErr := destination.Close()
	closeSourceErr := source.Close()
	if err := errors.Join(copyErr, syncErr, closeDestinationErr, closeSourceErr); err != nil || written != expectedSize || hex.EncodeToString(hasher.Sum(nil)) != expectedSHA256 {
		return errors.Join(ErrFullForgetConflict, err)
	}
	return verifyRegularSingleLink(destinationPath, false)
}

type fullForgetContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader *fullForgetContextReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(buffer)
}

func cleanupFullForgetBackupStageDirectory(root, name string) error {
	if !strings.HasPrefix(name, fullForgetBackupStagePrefix) || filepath.Base(name) != name {
		return ErrUnsafePath
	}
	value := strings.TrimPrefix(name, fullForgetBackupStagePrefix)
	if len(value) != 65 || value[32] != '-' || !validLocalBackupID(value[:32]) || !validLocalBackupID(value[33:]) {
		return ErrUnsafePath
	}
	directory := filepath.Join(root, name)
	if filepath.Dir(directory) != root {
		return ErrUnsafePath
	}
	if _, err := os.Lstat(directory); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := ensureNormalDirectory(directory); err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) > 16 {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		allowed := name == fullForgetBackupStageDatabase || name == fullForgetBackupStageOutput ||
			name == fullForgetBackupStageDatabase+"-wal" || name == fullForgetBackupStageDatabase+"-shm" ||
			name == fullForgetBackupStageDatabase+"-journal" || strings.HasPrefix(name, ".bhg-sqlcipher-snapshot-")
		if !allowed || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return ErrFullForgetStageInvalid
		}
		path := filepath.Join(directory, name)
		if err := verifyRegularSingleLink(path, true); err != nil {
			return err
		}
		size, err := localBackupFileSize(path)
		if err != nil || size > maxLocalBackupBytes {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
		paths = append(paths, path)
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
	}
	if err := os.Remove(directory); err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	return nil
}

func removeFullForgetBackupManifest(path string) error {
	operationID, backupID, ok := parseFullForgetBackupManifestName(filepath.Base(path))
	if !ok || filepath.Dir(path) == "" || filepath.Clean(path) != path || fullForgetBackupManifestPath(filepath.Dir(path), operationID, backupID) != path {
		return ErrUnsafePath
	}
	if err := verifyRegularSingleLink(path, false); err != nil {
		return err
	}
	return os.Remove(path)
}

func continuityItemByID(items []agentcontext.ContinuityItem, itemID string) (agentcontext.ContinuityItem, bool) {
	for _, item := range items {
		if item.ID == itemID {
			return item, true
		}
	}
	return agentcontext.ContinuityItem{}, false
}

func continuityItemSiblingDigest(items []agentcontext.ContinuityItem, targetItemID string) (string, int, error) {
	siblings := make([]privatepersonal.ContinuityItemDigest, 0, len(items))
	found := false
	for _, item := range items {
		if item.ID == targetItemID {
			if found {
				return "", 0, ErrFullForgetConflict
			}
			found = true
			continue
		}
		if len(item.Versions) == 0 {
			return "", 0, ErrFullForgetConflict
		}
		digest, err := privatepersonal.ContinuityItemSHA256(item)
		if err != nil {
			return "", 0, err
		}
		siblings = append(siblings, privatepersonal.ContinuityItemDigest{
			ID: item.ID, Kind: item.Kind, Version: item.Versions[len(item.Versions)-1].Number, SHA256: digest,
		})
	}
	if !found {
		return "", 0, ErrFullForgetConflict
	}
	sort.Slice(siblings, func(i, j int) bool { return siblings[i].ID < siblings[j].ID })
	encoded, err := json.Marshal(siblings)
	if err != nil {
		return "", 0, err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), len(siblings), nil
}

func verifyExactFullForgetBackupRef(path string, ref FullForgetBackupRef) error {
	if _, err := hashExactFullForgetBackup(path, ref.SizeBytes, ref.SHA256); err != nil {
		return err
	}
	return nil
}

func (storage *sqlCipherFullForgetStorage) recoverManifestStagesAndBackups(ctx context.Context, operationID string) error {
	if err := storage.recoverManifestStages(ctx); err != nil {
		return err
	}
	entries, err := os.ReadDir(storage.root)
	if err != nil {
		return errors.Join(ErrFullForgetStageInvalid, err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), fullForgetBackupManifestPrefix) || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		manifestPath := filepath.Join(storage.root, entry.Name())
		manifest, manifestExists, err := readFullForgetBackupManifest(ctx, manifestPath)
		if err != nil || !manifestExists {
			return errors.Join(ErrFullForgetStageInvalid, err)
		}
		if manifest.OperationID != operationID {
			if manifest.State != "committed" {
				return ErrFullForgetPending
			}
			if err := cleanupFullForgetBackupStageDirectory(storage.root, manifest.StageDirectoryName); err != nil {
				return err
			}
			if err := removeFullForgetBackupManifest(manifestPath); err != nil {
				return err
			}
			continue
		}
		if err := storage.reconcileFullForgetBackupManifest(ctx, manifestPath, manifest); err != nil {
			return err
		}
	}
	return nil
}
