//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	protectedarchive "github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/archive"
	"github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/recovery"
	"github.com/DarthCeltic/brain-housing-group/internal/protectedstorage/retention"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

const (
	localBackupNameLayout       = "20060102T150405.000000000Z"
	localBackupFilePrefix       = "backup-"
	localBackupStagePrefix      = ".bhg-local-backup-pending-"
	localBackupReceiptPrefix    = "receipt-"
	localBackupReceiptStage     = ".bhg-local-backup-receipt-pending-"
	maxLocalBackupCount         = 64
	maxLocalBackupBytes         = 128 << 20
	maxLocalBackupInventorySize = 512 << 20
	maxLocalBackupReceiptBytes  = 16 << 10
	localBackupSchemaVersion    = 1
	localBackupRetentionPolicy  = "managed-local-7-4-3-v1"
)

var (
	ErrBackupInventoryIncomplete  = errors.New("protected local backup inventory is incomplete")
	ErrBackupInvalid              = errors.New("protected local backup is invalid or cannot be verified")
	ErrBackupExists               = errors.New("protected local backup already exists")
	localBackupNamePattern        = regexp.MustCompile(`^backup-(\d{8}T\d{6}\.\d{9}Z)-([a-f0-9]{32})\.db$`)
	localBackupReceiptNamePattern = regexp.MustCompile(`^receipt-([a-f0-9]{32})\.json$`)
	localBackupOperationMu        sync.Mutex
)

// LocalBackupMetadata is the complete inventory row. It deliberately omits
// file paths, private-store contents, account identifiers, and credentials.
// The filename timestamp and SHA-256 are local inventory aids, not an
// authenticated origin manifest or a rollback-resistant deletion checkpoint.
type LocalBackupMetadata = privatepersonal.ManagedLocalBackup

var _ privatepersonal.LocalBackupCreator = (*managedStore)(nil)
var _ privatepersonal.PortableExportCreator = (*managedStore)(nil)

// CreateLocalBackup creates a service-owned SQLCipher snapshot in the fixed
// vault backup directory. The Windows LocalService candidate, protected key,
// and privatepersonal store must all be available. This does not qualify real
// personal-data use or provide restore, retention, or deletion guarantees.
func (opener *Opener) CreateLocalBackup(ctx context.Context, dataRoot string) (metadata LocalBackupMetadata, resultErr error) {
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	releaseJournalLease, journal, err := acquireProtectedVaultSharedLease(ctx, dataRoot)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, releaseJournalLease()) }()

	connector, vaultPath, err := opener.openVaultForBackup(ctx, dataRoot, journal)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, connector.Close()) }()

	backupDirectory, _, err := localBackupDirectory(vaultPath, true)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	inventory, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	if !inventory.Complete {
		return LocalBackupMetadata{}, ErrBackupInventoryIncomplete
	}
	if len(inventory.Backups) >= maxLocalBackupCount {
		return LocalBackupMetadata{}, ErrBackupInventoryLimit
	}
	existingBytes := inventory.Retention.PayloadBytes
	if existingBytes >= maxLocalBackupInventorySize {
		return LocalBackupMetadata{}, ErrBackupInventoryLimit
	}
	remainingBytes := maxLocalBackupInventorySize - existingBytes
	if remainingBytes > maxLocalBackupBytes {
		remainingBytes = maxLocalBackupBytes
	}

	var idBytes [16]byte
	if _, err := io.ReadFull(rand.Reader, idBytes[:]); err != nil {
		return LocalBackupMetadata{}, fmt.Errorf("generate local backup identifier: %w", err)
	}
	metadata, err = createLocalBackupSnapshot(ctx, connector, backupDirectory, hex.EncodeToString(idBytes[:]), time.Now().UTC(), remainingBytes)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	receipt := makeLocalBackupReceipt(metadata, "verified", "", len(inventory.Backups), existingBytes, time.Now().UTC())
	if err := writeLocalBackupReceipt(backupDirectory, receipt); err != nil {
		return LocalBackupMetadata{}, fmt.Errorf("persist verified local backup receipt: %w", err)
	}
	verifiedReceipt, err := readLocalBackupReceipt(backupDirectory, localBackupReceiptPrefix+metadata.ID+".json")
	if err != nil {
		return LocalBackupMetadata{}, fmt.Errorf("verify persisted local backup receipt: %w", err)
	}
	metadata.Availability = "verified"
	metadata.Receipt = &verifiedReceipt
	if _, err := enforceLocalBackupRetention(ctx, backupDirectory, connector, metadata.ID); err != nil {
		return metadata, err
	}
	return metadata, nil
}

func enforceLocalBackupRetention(
	ctx context.Context,
	directory string,
	connector *sqlcipher.Connector,
	newestBackupID string,
) ([]LocalBackupMetadata, error) {
	inventory, err := readLocalBackupInventory(ctx, directory, connector)
	if err != nil {
		return nil, err
	}
	if !inventory.Complete {
		return nil, ErrBackupInventoryIncomplete
	}
	retentionBackups := make([]retention.Backup, 0, len(inventory.Backups))
	for _, backup := range inventory.Backups {
		if backup.Availability != "verified" || backup.Receipt == nil || !validateLocalBackupReceipt(*backup.Receipt) ||
			!receiptMatchesBackup(*backup.Receipt, backup) {
			return nil, ErrBackupInventoryIncomplete
		}
		retentionBackups = append(retentionBackups, retention.Backup{ID: backup.ID, CreatedAt: backup.CreatedAt, Verified: true})
	}
	plan, err := retention.PlanLocalBackups(retentionBackups)
	if err != nil {
		return nil, err
	}
	keep := make(map[string]struct{}, len(plan.KeepIDs))
	for _, id := range plan.KeepIDs {
		keep[id] = struct{}{}
	}
	if _, newestRetained := keep[newestBackupID]; !newestRetained {
		return nil, ErrBackupInvalid
	}

	for _, backup := range inventory.Backups {
		if _, retain := keep[backup.ID]; retain {
			continue
		}
		if err := removeVerifiedLocalBackupPair(directory, backup); err != nil {
			return nil, fmt.Errorf("apply conservative local-backup retention: %w", err)
		}
	}

	remaining, err := readLocalBackupInventory(ctx, directory, connector)
	if err != nil {
		return nil, err
	}
	if !remaining.Complete {
		return nil, ErrBackupInventoryIncomplete
	}
	remainingIDs := make(map[string]struct{}, len(remaining.Backups))
	for _, backup := range remaining.Backups {
		if _, planned := keep[backup.ID]; !planned {
			return nil, ErrBackupInvalid
		}
		remainingIDs[backup.ID] = struct{}{}
	}
	if len(remaining.Backups) != len(keep) {
		return nil, ErrBackupInvalid
	}
	if _, newestPresent := remainingIDs[newestBackupID]; !newestPresent {
		return nil, ErrBackupInvalid
	}
	return remaining.Backups, nil
}

// ListLocalBackups verifies every bounded inventory entry by reopening it with
// the active service-owned SQLCipher key and checking the candidate engine,
// privatepersonal schema, and SQLite integrity result through query-only SQL.
// It never changes or removes backup contents.
func (opener *Opener) ListLocalBackups(ctx context.Context, dataRoot string) (inventory privatepersonal.ManagedLocalBackupInventory, resultErr error) {
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	releaseJournalLease, journal, err := acquireProtectedVaultSharedLease(ctx, dataRoot)
	if err != nil {
		return privatepersonal.ManagedLocalBackupInventory{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, releaseJournalLease()) }()

	connector, vaultPath, err := opener.openVaultForBackup(ctx, dataRoot, journal)
	if err != nil {
		return privatepersonal.ManagedLocalBackupInventory{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, connector.Close()) }()

	backupDirectory, exists, err := localBackupDirectory(vaultPath, false)
	if err != nil {
		return privatepersonal.ManagedLocalBackupInventory{}, err
	}
	if !exists {
		return newLocalBackupInventoryWithPayload([]LocalBackupMetadata{}, "", 0, 0), nil
	}
	return readLocalBackupInventory(ctx, backupDirectory, connector)
}

// ListManagedLocalBackups implements the UI-safe optional backup capability
// exposed by the service-owned store wrapper. It returns metadata only.
func (store *managedStore) ListManagedLocalBackups(ctx context.Context) (privatepersonal.ManagedLocalBackupInventory, error) {
	if store == nil || store.opener == nil || store.dataRoot == "" {
		return privatepersonal.ManagedLocalBackupInventory{}, privatepersonal.ErrUnavailable
	}
	return store.opener.ListLocalBackups(ctx, store.dataRoot)
}

// CreateManagedLocalBackup writes and reopens one encrypted synthetic snapshot
// inside the fixed service-owned vault. The opener enforces LocalService
// identity, path safety, and the bounded backup inventory.
func (store *managedStore) CreateManagedLocalBackup(ctx context.Context) (privatepersonal.ManagedLocalBackup, error) {
	if store == nil || store.Store == nil || store.opener == nil || store.dataRoot == "" {
		return privatepersonal.ManagedLocalBackup{}, privatepersonal.ErrUnavailable
	}
	status, err := store.Store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.Locked || status.RealDataImportAllowed {
		return privatepersonal.ManagedLocalBackup{}, privatepersonal.ErrUnavailable
	}
	return store.opener.CreateLocalBackup(ctx, store.dataRoot)
}

func (store *managedStore) DiscardPendingManagedLocalBackupStage(
	ctx context.Context,
	backupID string,
	expectedSnapshotSHA256 string,
	expectedReceiptSHA256 string,
) (privatepersonal.ManagedLocalBackupStageDiscardResult, error) {
	if store == nil || store.Store == nil || store.opener == nil || store.dataRoot == "" {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, privatepersonal.ErrUnavailable
	}
	status, err := store.Store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.Locked || status.RealDataImportAllowed {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, privatepersonal.ErrUnavailable
	}
	return store.opener.DiscardPendingLocalBackupStage(ctx, store.dataRoot, backupID, expectedSnapshotSHA256, expectedReceiptSHA256)
}

// DiscardPendingLocalBackupStage removes only the exact digest-bound stage
// artifacts shown in the current inventory. It never targets a published
// backup, receipt, restore candidate, or active vault file.
func (opener *Opener) DiscardPendingLocalBackupStage(
	ctx context.Context,
	dataRoot string,
	backupID string,
	expectedSnapshotSHA256 string,
	expectedReceiptSHA256 string,
) (result privatepersonal.ManagedLocalBackupStageDiscardResult, resultErr error) {
	if ctx == nil || ctx.Err() != nil || !validLocalBackupID(backupID) ||
		!validOptionalLocalBackupSHA256(expectedSnapshotSHA256) || !validOptionalLocalBackupSHA256(expectedReceiptSHA256) ||
		expectedSnapshotSHA256 == "" && expectedReceiptSHA256 == "" {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, ErrBackupInvalid
	}
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	releaseJournalLease, journal, err := acquireProtectedVaultSharedLease(ctx, dataRoot)
	if err != nil {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, releaseJournalLease()) }()
	if err := requireNoPendingFullForget(ctx, journal.root); err != nil {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, err
	}
	connector, vaultPath, err := opener.openVaultForBackup(ctx, dataRoot, journal)
	if err != nil {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, connector.Close()) }()
	directory, exists, err := localBackupDirectory(vaultPath, false)
	if err != nil {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, err
	}
	if !exists {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, privatepersonal.ErrManagedLocalBackupNotFound
	}
	return discardStagedLocalBackupArtifacts(ctx, directory, connector, backupID, expectedSnapshotSHA256, expectedReceiptSHA256)
}

func discardStagedLocalBackupArtifacts(
	ctx context.Context,
	directory string,
	connector *sqlcipher.Connector,
	backupID string,
	expectedSnapshotSHA256 string,
	expectedReceiptSHA256 string,
) (privatepersonal.ManagedLocalBackupStageDiscardResult, error) {
	before, err := readLocalBackupInventory(ctx, directory, connector)
	if err != nil {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, err
	}
	var selected *privatepersonal.ManagedLocalBackupPendingStage
	for index := range before.PendingStages {
		if before.PendingStages[index].BackupID == backupID {
			copy := before.PendingStages[index]
			selected = &copy
			break
		}
	}
	if selected == nil {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, privatepersonal.ErrManagedLocalBackupNotFound
	}
	if selected.SnapshotSHA256 != expectedSnapshotSHA256 || selected.ReceiptSHA256 != expectedReceiptSHA256 {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, ErrBackupInventoryIncomplete
	}
	if selected.SnapshotPresent {
		if err := removeExactLocalBackupStageArtifact(directory, localBackupStagePrefix+backupID+".db", maxLocalBackupBytes, expectedSnapshotSHA256); err != nil {
			return privatepersonal.ManagedLocalBackupStageDiscardResult{}, err
		}
	}
	if selected.ReceiptPresent {
		if err := removeExactLocalBackupStageArtifact(directory, localBackupReceiptStage+backupID+".json", maxLocalBackupReceiptBytes, expectedReceiptSHA256); err != nil {
			return privatepersonal.ManagedLocalBackupStageDiscardResult{}, err
		}
	}
	after, err := readLocalBackupInventory(ctx, directory, connector)
	if err != nil {
		return privatepersonal.ManagedLocalBackupStageDiscardResult{}, err
	}
	for _, stage := range after.PendingStages {
		if stage.BackupID == backupID {
			return privatepersonal.ManagedLocalBackupStageDiscardResult{}, ErrBackupInventoryIncomplete
		}
	}
	return privatepersonal.ManagedLocalBackupStageDiscardResult{
		BackupID: backupID, SnapshotSHA256: expectedSnapshotSHA256, ReceiptSHA256: expectedReceiptSHA256,
		SnapshotRemoved: selected.SnapshotPresent, ReceiptRemoved: selected.ReceiptPresent,
		ReadbackVerified: true, RemainingStageCount: len(after.PendingStages),
	}, nil
}

func removeExactLocalBackupStageArtifact(directory, name string, maxBytes int64, expectedSHA256 string) error {
	if filepath.Base(name) != name || filepath.Dir(filepath.Join(directory, name)) != directory || !validArchiveSHA256(expectedSHA256) {
		return ErrUnsafePath
	}
	validSnapshot := strings.HasPrefix(name, localBackupStagePrefix) && strings.HasSuffix(name, ".db")
	validReceipt := strings.HasPrefix(name, localBackupReceiptStage) && strings.HasSuffix(name, ".json")
	if !validSnapshot && !validReceipt {
		return ErrUnsafePath
	}
	path := filepath.Join(directory, name)
	_, digest, err := hashLocalBackupArtifact(path, maxBytes)
	if err != nil || digest != expectedSHA256 {
		return errors.Join(ErrBackupInventoryIncomplete, err)
	}
	if err := verifyRegularSingleLink(path, true); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("discard exact pending local backup artifact: %w", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.Join(ErrBackupInventoryIncomplete, err)
	}
	return nil
}

func validOptionalLocalBackupSHA256(value string) bool {
	return value == "" || validArchiveSHA256(value)
}

// CreateManagedPortableExport assembles one bounded synthetic-only portable
// archive. It returns the fresh recovery key only to the immediate API caller;
// no archive or recovery key is persisted by BHG.
func (store *managedStore) CreateManagedPortableExport(ctx context.Context) (privatepersonal.PortableExport, error) {
	if store == nil || store.Store == nil || store.opener == nil || store.dataRoot == "" {
		return privatepersonal.PortableExport{}, privatepersonal.ErrUnavailable
	}
	status, err := store.Store.Status(ctx)
	if err != nil || status.State != "synthetic-only-unqualified" || status.Locked || status.RealDataImportAllowed {
		return privatepersonal.PortableExport{}, privatepersonal.ErrUnavailable
	}
	return store.opener.CreatePortableLocalExport(ctx, store.dataRoot)
}

// CreatePortableLocalExport creates a verified service-owned snapshot and
// packages its encrypted bytes with a fresh recovery-key envelope. The archive
// is returned in memory for one explicit owner response; BHG does not retain
// the exported file or key.
func (opener *Opener) CreatePortableLocalExport(ctx context.Context, dataRoot string) (result privatepersonal.PortableExport, resultErr error) {
	backup, err := opener.CreateLocalBackup(ctx, dataRoot)
	if err != nil {
		return privatepersonal.PortableExport{}, err
	}
	if ctx == nil || ctx.Err() != nil {
		return privatepersonal.PortableExport{}, privatepersonal.ErrUnavailable
	}
	localBackupOperationMu.Lock()
	defer localBackupOperationMu.Unlock()
	releaseJournalLease, journal, err := acquireProtectedVaultSharedLease(ctx, dataRoot)
	if err != nil {
		return privatepersonal.PortableExport{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, releaseJournalLease()) }()

	connector, vaultPath, vaultKey, err := opener.openVaultForBackupWithKey(ctx, dataRoot, journal)
	if err != nil {
		return privatepersonal.PortableExport{}, err
	}
	defer func() { resultErr = errors.Join(resultErr, connector.Close()) }()
	defer wipe(vaultKey)

	backupDirectory, exists, err := localBackupDirectory(vaultPath, false)
	if err != nil || !exists {
		return privatepersonal.PortableExport{}, errors.Join(ErrBackupInvalid, err)
	}
	inventory, err := readLocalBackupInventory(ctx, backupDirectory, connector)
	if err != nil {
		return privatepersonal.PortableExport{}, err
	}
	if !inventory.Complete {
		return privatepersonal.PortableExport{}, ErrBackupInventoryIncomplete
	}
	var verified *LocalBackupMetadata
	for index := range inventory.Backups {
		if inventory.Backups[index].ID == backup.ID {
			copy := inventory.Backups[index]
			verified = &copy
			break
		}
	}
	if verified == nil || !sameManagedLocalBackup(*verified, backup) || verified.Receipt == nil ||
		verified.Availability != "verified" || !receiptMatchesBackup(*verified.Receipt, *verified) {
		return privatepersonal.PortableExport{}, ErrBackupInvalid
	}
	if verified.SizeBytes > int64(protectedarchive.MaxEntryBytes) {
		return privatepersonal.PortableExport{}, protectedarchive.ErrEntryTooLarge
	}
	snapshotPath := filepath.Join(backupDirectory, localBackupFileName(verified.CreatedAt, verified.ID))
	if filepath.Dir(snapshotPath) != backupDirectory || filepath.Base(snapshotPath) != localBackupFileName(verified.CreatedAt, verified.ID) {
		return privatepersonal.PortableExport{}, ErrUnsafePath
	}
	snapshot, snapshotSize, err := openLocalBackupFile(snapshotPath)
	if err != nil {
		return privatepersonal.PortableExport{}, err
	}
	encryptedPayload, readErr := io.ReadAll(io.LimitReader(snapshot, snapshotSize+1))
	closeErr := snapshot.Close()
	if readErr != nil || closeErr != nil || int64(len(encryptedPayload)) != snapshotSize {
		wipe(encryptedPayload)
		return privatepersonal.PortableExport{}, errors.Join(ErrBackupInvalid, readErr, closeErr)
	}
	defer wipe(encryptedPayload)
	payloadDigest := sha256.Sum256(encryptedPayload)
	if int64(len(encryptedPayload)) != verified.SizeBytes || hex.EncodeToString(payloadDigest[:]) != verified.SHA256 {
		return privatepersonal.PortableExport{}, ErrBackupInvalid
	}
	vaultID, generation, err := inspectPortableSnapshotIdentity(ctx, connector, snapshotPath)
	if err != nil {
		return privatepersonal.PortableExport{}, err
	}
	portable, err := recovery.BuildPortableArchive(vaultID, generation, vaultKey, encryptedPayload)
	if err != nil {
		return privatepersonal.PortableExport{}, err
	}
	if len(portable.Archive) == 0 || len(portable.Archive) > int(protectedarchive.MaxArchiveBytes) ||
		len(portable.ArchiveSHA256) != sha256.Size*2 || !validArchiveSHA256(portable.ArchiveSHA256) {
		wipe(portable.Archive)
		return privatepersonal.PortableExport{}, protectedarchive.ErrInvalidArchive
	}
	return privatepersonal.PortableExport{
		ArchiveID: portable.ArchiveID, Filename: "BHG-portable-" + portable.ArchiveID + ".zip",
		ArchiveSHA256: portable.ArchiveSHA256, CreatedAt: verified.CreatedAt,
		Archive: portable.Archive, RecoveryKey: portable.RecoveryKey,
	}, nil
}

func inspectPortableSnapshotIdentity(ctx context.Context, source *sqlcipher.Connector, snapshotPath string) (string, uint64, error) {
	if ctx == nil || source == nil || snapshotPath == "" || ctx.Err() != nil {
		return "", 0, privatepersonal.ErrUnavailable
	}
	snapshot, err := source.OpenEncryptedSnapshot(snapshotPath)
	if err != nil {
		return "", 0, err
	}
	database := snapshot.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	_, verifyErr := verifyPrivatePersonalDatabase(ctx, database)
	var storeID string
	var revision int64
	if verifyErr == nil {
		verifyErr = database.QueryRowContext(ctx, `SELECT store_id, revision FROM bhg_private_personal_meta WHERE singleton=1`).Scan(&storeID, &revision)
	}
	closeErr := errors.Join(database.Close(), snapshot.Close())
	if err := errors.Join(verifyErr, closeErr); err != nil {
		return "", 0, errors.Join(ErrBackupInvalid, err)
	}
	if !validPrivatePersonalStoreID(storeID) || revision < 0 {
		return "", 0, ErrBackupInvalid
	}
	return storeID, uint64(revision) + 1, nil
}

// PreviewManagedLocalBackup creates or reopens a read-only SQLCipher copy in
// the service-owned restore quarantine. The active store is never changed.
func (store *managedStore) PreviewManagedLocalBackup(ctx context.Context, backupID string) (privatepersonal.LocalRestorePreview, error) {
	if store == nil || store.opener == nil || store.dataRoot == "" {
		return privatepersonal.LocalRestorePreview{}, privatepersonal.ErrUnavailable
	}
	return store.opener.PreviewLocalBackupRestore(ctx, store.dataRoot, backupID)
}

func (opener *Opener) openVaultForBackup(ctx context.Context, dataRoot string, journal *fileRestoreJournalOperations) (*sqlcipher.Connector, string, error) {
	connector, vaultPath, key, err := opener.openVaultForBackupWithKey(ctx, dataRoot, journal)
	wipe(key)
	return connector, vaultPath, err
}

func (opener *Opener) openVaultForBackupWithKey(ctx context.Context, dataRoot string, journal *fileRestoreJournalOperations) (*sqlcipher.Connector, string, []byte, error) {
	return opener.openVaultForBackupWithIdentity(ctx, dataRoot, journal, true)
}

// openVaultForBackupWithServiceIdentity allows synthetic package tests to
// exercise the readback path without impersonating LocalService. Product
// callers always require the service identity through openVaultForBackup.
func (opener *Opener) openVaultForBackupWithServiceIdentity(ctx context.Context, dataRoot string, journal *fileRestoreJournalOperations, requireServiceIdentity bool) (*sqlcipher.Connector, string, error) {
	connector, vaultPath, key, err := opener.openVaultForBackupWithIdentity(ctx, dataRoot, journal, requireServiceIdentity)
	wipe(key)
	return connector, vaultPath, err
}

func (opener *Opener) openVaultForBackupWithIdentity(ctx context.Context, dataRoot string, journal *fileRestoreJournalOperations, requireServiceIdentity bool) (*sqlcipher.Connector, string, []byte, error) {
	if opener == nil || ctx == nil || ctx.Err() != nil {
		return nil, "", nil, privatepersonal.ErrUnavailable
	}
	if requireServiceIdentity {
		if err := requireLocalServiceIdentity(); err != nil {
			return nil, "", nil, err
		}
	}
	root, err := validateDataRoot(dataRoot)
	if err != nil {
		return nil, "", nil, err
	}
	if err := rejectInterruptedBootstrap(root); err != nil {
		return nil, "", nil, err
	}
	vaultPath := filepath.Join(root, vaultDirectoryName)
	if _, err := os.Lstat(vaultPath); errors.Is(err, os.ErrNotExist) {
		return nil, "", nil, ErrPartialState
	} else if err != nil {
		return nil, "", nil, fmt.Errorf("inspect protected personal vault for backup: %w", err)
	}
	if err := ensureNormalDirectory(vaultPath); err != nil {
		return nil, "", nil, err
	}
	paths, err := resolveActiveVaultPaths(ctx, root, journal)
	if err != nil {
		return nil, "", nil, fmt.Errorf("resolve protected active SQLCipher generation for backup: %w", err)
	}
	if paths.exchanged {
		err = validateVaultSupportDirectoryContents(vaultPath)
	} else {
		err = validateVaultDirectoryContents(vaultPath, true)
	}
	if err != nil {
		return nil, "", nil, err
	}
	blob, err := readKeyEnvelope(paths.keyPath)
	if err != nil {
		return nil, "", nil, err
	}
	defer wipe(blob)
	key, err := opener.protector.UnprotectForOwner(ctx, opener.ownerSID, blob)
	if err != nil {
		return nil, "", nil, fmt.Errorf("unlock protected personal database key for backup: %w", err)
	}
	connector, err := sqlcipher.OpenExistingConnector(paths.databasePath, key)
	if err != nil {
		wipe(key)
		return nil, "", nil, fmt.Errorf("open protected SQLCipher database for backup: %w", err)
	}
	database := connector.OpenDB()
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	engineVersion, verifyErr := verifyPrivatePersonalDatabase(ctx, database)
	databaseCloseErr := database.Close()
	if err := errors.Join(verifyErr, databaseCloseErr); err != nil {
		wipe(key)
		return nil, "", nil, errors.Join(fmt.Errorf("verify existing synthetic-only SQLCipher candidate before backup: %w", err), connector.Close())
	}
	if !strings.HasPrefix(engineVersion, "SQLCipher "+privatepersonal.RequiredSQLCipherVersion) {
		wipe(key)
		return nil, "", nil, errors.Join(errors.New("protected store is not the expected pinned SQLCipher candidate"), connector.Close())
	}
	return connector, vaultPath, key, nil
}

func localBackupDirectory(vaultPath string, create bool) (string, bool, error) {
	if err := ensureNormalDirectory(vaultPath); err != nil {
		return "", false, err
	}
	directory := filepath.Join(vaultPath, backupDirectoryName)
	if filepath.Dir(directory) != vaultPath || filepath.Base(directory) != backupDirectoryName {
		return "", false, ErrUnsafePath
	}
	if _, err := os.Lstat(directory); errors.Is(err, os.ErrNotExist) {
		if !create {
			return directory, false, nil
		}
		if err := os.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", false, fmt.Errorf("create protected local backup directory: %w", err)
		}
	} else if err != nil {
		return "", false, fmt.Errorf("inspect protected local backup directory: %w", err)
	}
	if err := ensureNormalDirectory(directory); err != nil {
		return "", false, err
	}
	return directory, true, nil
}

func createLocalBackupSnapshot(
	ctx context.Context,
	connector *sqlcipher.Connector,
	backupDirectory string,
	id string,
	createdAt time.Time,
	maxBytes int64,
) (metadata LocalBackupMetadata, resultErr error) {
	if ctx == nil || connector == nil || ctx.Err() != nil || !validLocalBackupID(id) || createdAt.IsZero() || maxBytes <= 0 {
		return LocalBackupMetadata{}, ErrBackupInvalid
	}
	if err := ensureNormalDirectory(backupDirectory); err != nil {
		return LocalBackupMetadata{}, err
	}
	createdAt = createdAt.UTC().Round(0)
	stagePath := filepath.Join(backupDirectory, localBackupStagePrefix+id+".db")
	finalPath := filepath.Join(backupDirectory, localBackupFileName(createdAt, id))
	if _, err := os.Lstat(finalPath); err == nil {
		return LocalBackupMetadata{}, ErrBackupExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return LocalBackupMetadata{}, fmt.Errorf("inspect protected local backup destination: %w", err)
	}
	if err := connector.WriteEncryptedSnapshotInChildDirectoryWithLimit(ctx, backupDirectory, stagePath, maxBytes); err != nil {
		return LocalBackupMetadata{}, fmt.Errorf("write protected local SQLCipher backup snapshot: %w", err)
	}
	published := false
	defer func() {
		if !published {
			if cleanupErr := removeOwnedBackupFile(backupDirectory, filepath.Base(stagePath)); cleanupErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove incomplete local backup staging file: %w", cleanupErr))
			}
		}
	}()

	if _, _, err := hashLocalBackupFile(stagePath); err != nil {
		return LocalBackupMetadata{}, err
	}
	if _, err := verifyLocalBackupDatabase(ctx, connector, stagePath); err != nil {
		return LocalBackupMetadata{}, err
	}
	stagingSize, stagingDigest, err := hashLocalBackupFile(stagePath)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	stagingPointer, err := windows.UTF16PtrFromString(stagePath)
	if err != nil {
		return LocalBackupMetadata{}, ErrUnsafePath
	}
	finalPointer, err := windows.UTF16PtrFromString(finalPath)
	if err != nil {
		return LocalBackupMetadata{}, ErrUnsafePath
	}
	if err := windows.MoveFileEx(stagingPointer, finalPointer, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
			return LocalBackupMetadata{}, ErrBackupExists
		}
		return LocalBackupMetadata{}, fmt.Errorf("publish verified local backup without replacement: %w", err)
	}
	published = true

	metadata, err = inspectLocalBackupFile(ctx, backupDirectory, filepath.Base(finalPath), connector)
	if err != nil {
		cleanupErr := removeOwnedBackupFile(backupDirectory, filepath.Base(finalPath))
		return LocalBackupMetadata{}, errors.Join(err, cleanupErr)
	}
	if metadata.SizeBytes != stagingSize || metadata.SHA256 != stagingDigest {
		cleanupErr := removeOwnedBackupFile(backupDirectory, filepath.Base(finalPath))
		return LocalBackupMetadata{}, errors.Join(ErrBackupInvalid, cleanupErr)
	}
	return metadata, nil
}

func readLocalBackupInventory(ctx context.Context, directory string, connector *sqlcipher.Connector) (privatepersonal.ManagedLocalBackupInventory, error) {
	if connector == nil {
		return privatepersonal.ManagedLocalBackupInventory{}, privatepersonal.ErrUnavailable
	}
	return readLocalBackupInventoryWithSnapshotOpener(ctx, directory, connector.OpenEncryptedSnapshot)
}

func readLocalBackupInventoryWithKey(ctx context.Context, directory string, key []byte) (privatepersonal.ManagedLocalBackupInventory, error) {
	if ctx == nil || ctx.Err() != nil || len(key) != sqlcipher.RequiredKeyBytes {
		return privatepersonal.ManagedLocalBackupInventory{}, privatepersonal.ErrUnavailable
	}
	return readLocalBackupInventoryWithSnapshotOpener(ctx, directory, func(path string) (*sqlcipher.Connector, error) {
		return sqlcipher.OpenReadOnlyConnector(path, key)
	})
}

func readLocalBackupInventoryWithSnapshotOpener(
	ctx context.Context,
	directory string,
	openSnapshot func(string) (*sqlcipher.Connector, error),
) (privatepersonal.ManagedLocalBackupInventory, error) {
	if ctx == nil || openSnapshot == nil || ctx.Err() != nil {
		return privatepersonal.ManagedLocalBackupInventory{}, privatepersonal.ErrUnavailable
	}
	if err := ensureNormalDirectory(directory); err != nil {
		return privatepersonal.ManagedLocalBackupInventory{}, err
	}
	root, err := os.Open(directory)
	if err != nil {
		return privatepersonal.ManagedLocalBackupInventory{}, fmt.Errorf("open protected local backup inventory: %w", err)
	}
	entries, readErr := root.ReadDir(maxLocalBackupCount*4 + 1)
	closeErr := root.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return privatepersonal.ManagedLocalBackupInventory{}, errors.Join(fmt.Errorf("read protected local backup inventory: %w", readErr), closeErr)
	}
	if closeErr != nil {
		return privatepersonal.ManagedLocalBackupInventory{}, fmt.Errorf("close protected local backup inventory: %w", closeErr)
	}
	if len(entries) > maxLocalBackupCount*4 {
		return privatepersonal.ManagedLocalBackupInventory{}, ErrBackupInventoryLimit
	}

	dataEntries := make(map[string]string, maxLocalBackupCount)
	receiptEntries := make(map[string]string, maxLocalBackupCount)
	stageEntries := make(map[string]*privatepersonal.ManagedLocalBackupPendingStage, maxLocalBackupCount)
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return privatepersonal.ManagedLocalBackupInventory{}, fmt.Errorf("%w: local backup inventory contains a directory or reparse entry", ErrUnsafePath)
		}
		name := entry.Name()
		if _, id, ok := parseLocalBackupFileName(name); ok {
			if _, exists := dataEntries[id]; exists {
				return privatepersonal.ManagedLocalBackupInventory{}, fmt.Errorf("%w: backup identifier appears under multiple filenames", ErrUnsafePath)
			}
			dataEntries[id] = name
			continue
		}
		if match := localBackupReceiptNamePattern.FindStringSubmatch(name); len(match) == 2 && validLocalBackupID(match[1]) {
			if _, exists := receiptEntries[match[1]]; exists {
				return privatepersonal.ManagedLocalBackupInventory{}, fmt.Errorf("%w: duplicate local backup receipt", ErrUnsafePath)
			}
			receiptEntries[match[1]] = name
			continue
		}
		stageID := strings.TrimSuffix(strings.TrimPrefix(name, localBackupStagePrefix), ".db")
		receiptStageID := strings.TrimSuffix(strings.TrimPrefix(name, localBackupReceiptStage), ".json")
		stageKind, id := "", ""
		if name == localBackupStagePrefix+stageID+".db" && validLocalBackupID(stageID) {
			stageKind, id = "snapshot", stageID
		} else if name == localBackupReceiptStage+receiptStageID+".json" && validLocalBackupID(receiptStageID) {
			stageKind, id = "receipt", receiptStageID
		} else {
			return privatepersonal.ManagedLocalBackupInventory{}, fmt.Errorf("%w: protected local backup inventory contains an unknown file", ErrUnsafePath)
		}
		stage := stageEntries[id]
		if stage == nil {
			stage = &privatepersonal.ManagedLocalBackupPendingStage{BackupID: id}
			stageEntries[id] = stage
		}
		path := filepath.Join(directory, name)
		maxBytes := int64(maxLocalBackupBytes)
		if stageKind == "receipt" {
			maxBytes = maxLocalBackupReceiptBytes
		}
		stageSize, stageDigest, stageErr := hashLocalBackupArtifact(path, maxBytes)
		if stageErr != nil {
			return privatepersonal.ManagedLocalBackupInventory{}, stageErr
		}
		if stageKind == "snapshot" {
			if stage.SnapshotPresent {
				return privatepersonal.ManagedLocalBackupInventory{}, fmt.Errorf("%w: duplicate staged snapshot", ErrUnsafePath)
			}
			stage.SnapshotPresent, stage.SnapshotSizeBytes, stage.SnapshotSHA256 = true, stageSize, stageDigest
		} else {
			if stage.ReceiptPresent {
				return privatepersonal.ManagedLocalBackupInventory{}, fmt.Errorf("%w: duplicate staged receipt", ErrUnsafePath)
			}
			stage.ReceiptPresent, stage.ReceiptSizeBytes, stage.ReceiptSHA256 = true, stageSize, stageDigest
		}
	}

	ids := make(map[string]struct{}, len(dataEntries)+len(receiptEntries))
	for id := range dataEntries {
		ids[id] = struct{}{}
	}
	for id := range receiptEntries {
		ids[id] = struct{}{}
	}
	entryCount := len(ids)
	for id := range stageEntries {
		if _, exists := ids[id]; !exists {
			entryCount++
		}
	}
	if entryCount > maxLocalBackupCount {
		return privatepersonal.ManagedLocalBackupInventory{}, ErrBackupInventoryLimit
	}
	orderedIDs := make([]string, 0, len(ids))
	for id := range ids {
		orderedIDs = append(orderedIDs, id)
	}
	sort.Strings(orderedIDs)
	backups := make([]LocalBackupMetadata, 0, len(ids))
	issue := ""
	if len(stageEntries) != 0 {
		issue = "pending_backup_stage"
	}
	var totalBytes int64
	for _, id := range orderedIDs {
		var receipt *privatepersonal.ManagedLocalBackupReceipt
		if receiptName, exists := receiptEntries[id]; exists {
			loaded, receiptErr := readLocalBackupReceipt(directory, receiptName)
			if receiptErr == nil {
				receipt = &loaded
			} else {
				issue = firstInventoryIssue(issue, "durable_receipt_invalid")
			}
		}
		dataName, hasData := dataEntries[id]
		if !hasData {
			metadata := backupMetadataFromReceiptOrName(receipt, id, time.Time{})
			metadata.Availability, metadata.AvailabilityReason, metadata.Receipt = "unavailable", "backup_media_missing", receipt
			backups = append(backups, metadata)
			issue = firstInventoryIssue(issue, "backup_media_missing")
			continue
		}
		createdAt, _, _ := parseLocalBackupFileName(dataName)
		path := filepath.Join(directory, dataName)
		fileSize, sizeErr := localBackupFileSize(path)
		if sizeErr != nil {
			if errors.Is(sizeErr, ErrUnsafePath) {
				return privatepersonal.ManagedLocalBackupInventory{}, sizeErr
			}
			metadata := backupMetadataFromReceiptOrName(receipt, id, createdAt)
			metadata.Availability, metadata.AvailabilityReason, metadata.Receipt = "unavailable", "backup_media_readback_failed", receipt
			backups = append(backups, metadata)
			issue = firstInventoryIssue(issue, "backup_media_readback_failed")
			continue
		}
		if totalBytes+fileSize > maxLocalBackupInventorySize {
			return privatepersonal.ManagedLocalBackupInventory{}, ErrBackupInventoryLimit
		}
		metadata, inspectErr := inspectLocalBackupFileWithSnapshotOpener(ctx, directory, dataName, openSnapshot)
		if inspectErr != nil {
			if errors.Is(inspectErr, ErrUnsafePath) {
				return privatepersonal.ManagedLocalBackupInventory{}, inspectErr
			}
			_, digest, digestErr := hashLocalBackupFile(path)
			if digestErr != nil {
				return privatepersonal.ManagedLocalBackupInventory{}, digestErr
			}
			metadata = backupMetadataFromReceiptOrName(receipt, id, createdAt)
			metadata.SizeBytes, metadata.SHA256 = fileSize, digest
			metadata.Availability, metadata.AvailabilityReason = "unavailable", "backup_media_readback_failed"
			metadata.Receipt = receipt
			issue = firstInventoryIssue(issue, "backup_media_readback_failed")
		} else if metadata.SizeBytes != fileSize {
			metadata.Availability, metadata.AvailabilityReason = "unavailable", "backup_media_changed_during_readback"
			metadata.Receipt = receipt
			issue = firstInventoryIssue(issue, "backup_media_changed_during_readback")
		} else if receipt == nil {
			metadata.Availability, metadata.AvailabilityReason = "unavailable", "durable_receipt_missing_or_invalid"
			issue = firstInventoryIssue(issue, "durable_receipt_missing_or_invalid")
		} else if receipt.Status != "verified" || !receiptMatchesBackup(*receipt, metadata) {
			metadata.Availability, metadata.AvailabilityReason = "unavailable", "durable_receipt_binding_mismatch"
			metadata.Receipt = receipt
			issue = firstInventoryIssue(issue, "durable_receipt_binding_mismatch")
		} else {
			metadata.Availability, metadata.AvailabilityReason, metadata.Receipt = "verified", "", receipt
		}
		totalBytes += fileSize
		backups = append(backups, metadata)
	}
	sort.Slice(backups, func(left, right int) bool {
		if backups[left].CreatedAt.Equal(backups[right].CreatedAt) {
			return backups[left].ID < backups[right].ID
		}
		return backups[left].CreatedAt.After(backups[right].CreatedAt)
	})
	inventory := newLocalBackupInventoryWithPayload(backups, issue, totalBytes, entryCount)
	inventory.PendingStages = make([]privatepersonal.ManagedLocalBackupPendingStage, 0, len(stageEntries))
	for _, stage := range stageEntries {
		inventory.PendingStages = append(inventory.PendingStages, *stage)
	}
	sort.Slice(inventory.PendingStages, func(left, right int) bool {
		return inventory.PendingStages[left].BackupID < inventory.PendingStages[right].BackupID
	})
	return inventory, nil
}

func makeLocalBackupReceipt(
	metadata LocalBackupMetadata,
	status string,
	failureCode string,
	priorCount int,
	priorBytes int64,
	recordedAt time.Time,
) privatepersonal.ManagedLocalBackupReceipt {
	receipt := privatepersonal.ManagedLocalBackupReceipt{
		Version: 1, BackupID: metadata.ID, CreatedAt: metadata.CreatedAt, SizeBytes: metadata.SizeBytes,
		SHA256: metadata.SHA256, EngineVersion: metadata.EngineVersion, Status: status, FailureCode: failureCode,
		RecordedAt: recordedAt.UTC().Round(0), RetentionPolicyID: localBackupRetentionPolicy,
		RetentionMaxEntries: maxLocalBackupCount, RetentionMaxBackupBytes: maxLocalBackupBytes,
		RetentionMaxTotalBytes: maxLocalBackupInventorySize, RetentionEntryCount: priorCount + 1,
		RetentionPayloadBytes: priorBytes + metadata.SizeBytes,
	}
	receipt.ReceiptID = localBackupReceiptDigest(receipt)
	return receipt
}

func localBackupReceiptDigest(receipt privatepersonal.ManagedLocalBackupReceipt) string {
	return privatepersonal.ManagedLocalBackupReceiptDigest(receipt)
}

func validateLocalBackupReceipt(receipt privatepersonal.ManagedLocalBackupReceipt) bool {
	if receipt.Version != 1 || !validLocalBackupID(receipt.BackupID) || receipt.CreatedAt.IsZero() ||
		receipt.SizeBytes <= 0 || receipt.SizeBytes > maxLocalBackupBytes || !validArchiveSHA256(receipt.SHA256) ||
		strings.TrimSpace(receipt.EngineVersion) == "" || receipt.RecordedAt.IsZero() ||
		receipt.RetentionPolicyID != localBackupRetentionPolicy || receipt.RetentionMaxEntries != maxLocalBackupCount ||
		receipt.RetentionMaxBackupBytes != maxLocalBackupBytes || receipt.RetentionMaxTotalBytes != maxLocalBackupInventorySize ||
		receipt.RetentionEntryCount < 1 || receipt.RetentionEntryCount > maxLocalBackupCount ||
		receipt.RetentionPayloadBytes < receipt.SizeBytes || receipt.RetentionPayloadBytes > maxLocalBackupInventorySize {
		return false
	}
	if receipt.Status != "verified" || receipt.FailureCode != "" {
		return false
	}
	return len(receipt.ReceiptID) == sha256.Size*2 && receipt.ReceiptID == localBackupReceiptDigest(receipt)
}

func writeLocalBackupReceipt(directory string, receipt privatepersonal.ManagedLocalBackupReceipt) error {
	if !validateLocalBackupReceipt(receipt) {
		return ErrBackupInvalid
	}
	if err := ensureNormalDirectory(directory); err != nil {
		return err
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return fmt.Errorf("encode protected local backup receipt: %w", err)
	}
	if len(encoded) == 0 || len(encoded) > maxLocalBackupReceiptBytes {
		return ErrBackupInventoryLimit
	}
	stageName := localBackupReceiptStage + receipt.BackupID + ".json"
	finalName := localBackupReceiptPrefix + receipt.BackupID + ".json"
	stagePath, finalPath := filepath.Join(directory, stageName), filepath.Join(directory, finalName)
	if filepath.Dir(stagePath) != directory || filepath.Dir(finalPath) != directory {
		return ErrUnsafePath
	}
	file, err := os.OpenFile(stagePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create protected local backup receipt stage: %w", err)
	}
	written, writeErr := file.Write(encoded)
	if writeErr == nil && written != len(encoded) {
		writeErr = io.ErrShortWrite
	}
	syncErr, closeErr := file.Sync(), file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return fmt.Errorf("persist protected local backup receipt stage: %w", err)
	}
	if err := verifyRegularSingleLink(stagePath, false); err != nil {
		return err
	}
	stagePointer, err := windows.UTF16PtrFromString(stagePath)
	if err != nil {
		return ErrUnsafePath
	}
	finalPointer, err := windows.UTF16PtrFromString(finalPath)
	if err != nil {
		return ErrUnsafePath
	}
	if err := windows.MoveFileEx(stagePointer, finalPointer, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return fmt.Errorf("publish protected local backup receipt without replacement: %w", err)
	}
	readback, err := readLocalBackupReceipt(directory, finalName)
	if err != nil || readback.ReceiptID != receipt.ReceiptID {
		return errors.Join(ErrBackupInvalid, err)
	}
	return nil
}

func readLocalBackupReceipt(directory, name string) (privatepersonal.ManagedLocalBackupReceipt, error) {
	match := localBackupReceiptNamePattern.FindStringSubmatch(name)
	if len(match) != 2 || !validLocalBackupID(match[1]) || filepath.Base(name) != name {
		return privatepersonal.ManagedLocalBackupReceipt{}, ErrUnsafePath
	}
	path := filepath.Join(directory, name)
	if filepath.Dir(path) != directory {
		return privatepersonal.ManagedLocalBackupReceipt{}, ErrUnsafePath
	}
	file, size, err := openLocalBackupReceiptFile(path)
	if err != nil {
		return privatepersonal.ManagedLocalBackupReceipt{}, err
	}
	encoded, readErr := io.ReadAll(io.LimitReader(file, maxLocalBackupReceiptBytes+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return privatepersonal.ManagedLocalBackupReceipt{}, err
	}
	if int64(len(encoded)) != size || len(encoded) > maxLocalBackupReceiptBytes {
		return privatepersonal.ManagedLocalBackupReceipt{}, ErrBackupInvalid
	}
	var receipt privatepersonal.ManagedLocalBackupReceipt
	if strictjson.Decode(encoded, &receipt) != nil || receipt.BackupID != match[1] || !validateLocalBackupReceipt(receipt) {
		return privatepersonal.ManagedLocalBackupReceipt{}, ErrBackupInvalid
	}
	digest := sha256.Sum256(encoded)
	receipt.FileSHA256 = hex.EncodeToString(digest[:])
	return receipt, nil
}

func openLocalBackupReceiptFile(path string) (*os.File, int64, error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, 0, ErrUnsafePath
	}
	handle, err := windows.CreateFile(pathPointer, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN, 0)
	if err != nil {
		return nil, 0, fmt.Errorf("open protected local backup receipt without following reparse points: %w", err)
	}
	var information windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &information); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, 0, fmt.Errorf("read protected local backup receipt identity: %w", err)
	}
	if information.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 || information.NumberOfLinks != 1 {
		_ = windows.CloseHandle(handle)
		return nil, 0, fmt.Errorf("%w: local backup receipt is not a normal single-link file", ErrUnsafePath)
	}
	size := int64(information.FileSizeHigh)<<32 | int64(information.FileSizeLow)
	if size <= 0 || size > maxLocalBackupReceiptBytes {
		_ = windows.CloseHandle(handle)
		return nil, 0, ErrBackupInventoryLimit
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, 0, errors.New("wrap protected local backup receipt file handle")
	}
	return file, size, nil
}

func backupMetadataFromReceiptOrName(receipt *privatepersonal.ManagedLocalBackupReceipt, id string, createdAt time.Time) LocalBackupMetadata {
	if receipt != nil && receipt.BackupID == id {
		metadata := LocalBackupMetadata{
			ID: receipt.BackupID, CreatedAt: receipt.CreatedAt, SizeBytes: receipt.SizeBytes, SHA256: receipt.SHA256,
			EngineVersion: receipt.EngineVersion, Availability: "verified", Receipt: receipt,
		}
		return metadata
	}
	return LocalBackupMetadata{ID: id, CreatedAt: createdAt}
}

func receiptMatchesBackup(receipt privatepersonal.ManagedLocalBackupReceipt, backup LocalBackupMetadata) bool {
	return validateLocalBackupReceipt(receipt) && receipt.BackupID == backup.ID && receipt.CreatedAt.Equal(backup.CreatedAt) &&
		receipt.SizeBytes == backup.SizeBytes && receipt.SHA256 == backup.SHA256 && receipt.EngineVersion == backup.EngineVersion
}

func firstInventoryIssue(current, next string) string {
	if current != "" {
		return current
	}
	return next
}

func newLocalBackupInventoryWithPayload(backups []LocalBackupMetadata, issue string, payloadBytes int64, entryCount int) privatepersonal.ManagedLocalBackupInventory {
	if backups == nil {
		backups = []LocalBackupMetadata{}
	}
	unavailable := 0
	for _, backup := range backups {
		if backup.Availability != "verified" {
			unavailable++
		}
	}
	complete := issue == "" && unavailable == 0 && entryCount <= maxLocalBackupCount && payloadBytes <= maxLocalBackupInventorySize
	if entryCount > maxLocalBackupCount || payloadBytes > maxLocalBackupInventorySize {
		issue = firstInventoryIssue(issue, "retention_scope_exceeded")
		complete = false
	}
	remaining := int64(0)
	if payloadBytes < maxLocalBackupInventorySize {
		remaining = maxLocalBackupInventorySize - payloadBytes
	}
	retentionInfo := privatepersonal.ManagedLocalBackupRetention{
		PolicyID: localBackupRetentionPolicy, AutomaticDeletion: true, MaxEntries: maxLocalBackupCount,
		MaxBackupBytes: maxLocalBackupBytes, MaxTotalBytes: maxLocalBackupInventorySize, EntryCount: entryCount,
		PayloadBytes: payloadBytes, RemainingBytes: remaining,
		CanCreate: complete && entryCount < maxLocalBackupCount && payloadBytes < maxLocalBackupInventorySize,
	}
	return privatepersonal.ManagedLocalBackupInventory{
		Complete: complete, Issue: issue, UnavailableCount: unavailable, Backups: backups,
		PendingStages: []privatepersonal.ManagedLocalBackupPendingStage{}, Retention: retentionInfo,
	}
}

func sameManagedLocalBackup(left, right LocalBackupMetadata) bool {
	if left.ID != right.ID || !left.CreatedAt.Equal(right.CreatedAt) || left.SizeBytes != right.SizeBytes ||
		left.SHA256 != right.SHA256 || left.EngineVersion != right.EngineVersion || left.Availability != right.Availability {
		return false
	}
	if left.Receipt == nil || right.Receipt == nil {
		return left.Receipt == nil && right.Receipt == nil
	}
	return left.Receipt.ReceiptID == right.Receipt.ReceiptID && left.Receipt.FileSHA256 == right.Receipt.FileSHA256
}

func removeVerifiedLocalBackupPair(directory string, backup LocalBackupMetadata) error {
	if backup.Availability != "verified" || backup.Receipt == nil || !receiptMatchesBackup(*backup.Receipt, backup) || backup.Receipt.FileSHA256 == "" {
		return ErrBackupInventoryIncomplete
	}
	name := localBackupFileName(backup.CreatedAt, backup.ID)
	path := filepath.Join(directory, name)
	if filepath.Dir(path) != directory || filepath.Base(path) != name {
		return ErrUnsafePath
	}
	_, digest, err := hashLocalBackupFile(path)
	if err != nil || digest != backup.SHA256 {
		return errors.Join(ErrBackupInventoryIncomplete, err)
	}
	receiptName := localBackupReceiptPrefix + backup.ID + ".json"
	currentReceipt, err := readLocalBackupReceipt(directory, receiptName)
	if err != nil || currentReceipt.FileSHA256 != backup.Receipt.FileSHA256 || currentReceipt.ReceiptID != backup.Receipt.ReceiptID {
		return errors.Join(ErrBackupInventoryIncomplete, err)
	}
	if err := removeOwnedBackupFile(directory, name); err != nil {
		return err
	}
	if err := removeOwnedLocalBackupReceipt(directory, receiptName, backup.Receipt.FileSHA256); err != nil {
		return err
	}
	return nil
}

func removeOwnedLocalBackupReceipt(directory, name, expectedSHA256 string) error {
	match := localBackupReceiptNamePattern.FindStringSubmatch(name)
	if len(match) != 2 || !validLocalBackupID(match[1]) || filepath.Base(name) != name || expectedSHA256 == "" {
		return ErrUnsafePath
	}
	current, err := readLocalBackupReceipt(directory, name)
	if err != nil || current.FileSHA256 != expectedSHA256 {
		return errors.Join(ErrBackupInventoryIncomplete, err)
	}
	path := filepath.Join(directory, name)
	if filepath.Dir(path) != directory {
		return ErrUnsafePath
	}
	if err := verifyRegularSingleLink(path, true); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove retired local backup receipt: %w", err)
	}
	return nil
}

func hashLocalBackupArtifact(path string, maxBytes int64) (int64, string, error) {
	file, size, err := openLocalBackupFileWithBounds(path, 0, maxBytes)
	if err != nil {
		return 0, "", err
	}
	hasher := sha256.New()
	readSize, readErr := io.CopyN(hasher, file, size)
	closeErr := file.Close()
	if readErr != nil || readSize != size || closeErr != nil {
		return 0, "", errors.Join(ErrBackupInvalid, readErr, closeErr)
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), nil
}

func inspectLocalBackupFile(ctx context.Context, directory, name string, connector *sqlcipher.Connector) (LocalBackupMetadata, error) {
	if connector == nil {
		return LocalBackupMetadata{}, privatepersonal.ErrUnavailable
	}
	return inspectLocalBackupFileWithSnapshotOpener(ctx, directory, name, connector.OpenEncryptedSnapshot)
}

func inspectLocalBackupFileWithSnapshotOpener(
	ctx context.Context,
	directory, name string,
	openSnapshot func(string) (*sqlcipher.Connector, error),
) (LocalBackupMetadata, error) {
	createdAt, id, ok := parseLocalBackupFileName(name)
	if !ok {
		return LocalBackupMetadata{}, fmt.Errorf("%w: protected local backup inventory contains an unknown file", ErrUnsafePath)
	}
	path := filepath.Join(directory, name)
	if filepath.Dir(path) != directory || filepath.Base(path) != name {
		return LocalBackupMetadata{}, ErrUnsafePath
	}
	size, digest, err := hashLocalBackupFile(path)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	engineVersion, err := verifyLocalBackupDatabaseWithSnapshotOpener(ctx, openSnapshot, path)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	readbackSize, readbackDigest, err := hashLocalBackupFile(path)
	if err != nil {
		return LocalBackupMetadata{}, err
	}
	if size != readbackSize || digest != readbackDigest {
		return LocalBackupMetadata{}, ErrBackupInvalid
	}
	return LocalBackupMetadata{
		ID: id, CreatedAt: createdAt, SizeBytes: size, SHA256: digest, EngineVersion: engineVersion,
	}, nil
}

func verifyLocalBackupDatabase(ctx context.Context, source *sqlcipher.Connector, path string) (engineVersion string, resultErr error) {
	if source == nil {
		return "", privatepersonal.ErrUnavailable
	}
	return verifyLocalBackupDatabaseWithSnapshotOpener(ctx, source.OpenEncryptedSnapshot, path)
}

func verifyLocalBackupDatabaseWithSnapshotOpener(
	ctx context.Context,
	openSnapshot func(string) (*sqlcipher.Connector, error),
	path string,
) (engineVersion string, resultErr error) {
	if ctx == nil || openSnapshot == nil || ctx.Err() != nil {
		return "", privatepersonal.ErrUnavailable
	}
	snapshot, err := openSnapshot(path)
	if err != nil {
		return "", fmt.Errorf("%w: reopen snapshot with the service-owned key: %v", ErrBackupInvalid, err)
	}
	database := sql.OpenDB(snapshot)
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	defer func() { resultErr = errors.Join(resultErr, database.Close(), snapshot.Close()) }()
	return verifyPrivatePersonalDatabase(ctx, database)
}

func verifyPrivatePersonalDatabase(ctx context.Context, database *sql.DB) (string, error) {
	if ctx == nil || database == nil || ctx.Err() != nil {
		return "", privatepersonal.ErrUnavailable
	}
	if _, err := database.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		return "", fmt.Errorf("%w: set backup verification connection read-only: %v", ErrBackupInvalid, err)
	}
	var queryOnly int
	if err := database.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil || queryOnly != 1 {
		return "", fmt.Errorf("%w: backup verification connection is not read-only: %v", ErrBackupInvalid, err)
	}
	var objectCount int
	if err := database.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&objectCount); err != nil {
		return "", fmt.Errorf("%w: verify SQLCipher key and schema pages: %v", ErrBackupInvalid, err)
	}
	var cipherVersion string
	if err := database.QueryRowContext(ctx, "PRAGMA cipher_version").Scan(&cipherVersion); err != nil || !matchesRequiredVersion(cipherVersion, privatepersonal.RequiredSQLCipherVersion) {
		return "", fmt.Errorf("%w: SQLCipher version is unsupported: %v", ErrBackupInvalid, err)
	}
	var sqliteVersion string
	if err := database.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&sqliteVersion); err != nil || sqliteVersion != privatepersonal.RequiredSQLiteVersion {
		return "", fmt.Errorf("%w: SQLite version is unsupported: %v", ErrBackupInvalid, err)
	}
	if err := verifyBackupCompileOptions(ctx, database); err != nil {
		return "", err
	}
	if err := verifyPrivatePersonalSchema(ctx, database); err != nil {
		return "", err
	}
	if err := verifyBackupIntegrity(ctx, database); err != nil {
		return "", err
	}
	return fmt.Sprintf("SQLCipher %s; SQLite %s; %s", strings.TrimSpace(cipherVersion), sqliteVersion,
		privatepersonal.RequiredTempStoreOption), nil
}

func verifyBackupCompileOptions(ctx context.Context, database *sql.DB) error {
	rows, err := database.QueryContext(ctx, "PRAGMA compile_options")
	if err != nil {
		return fmt.Errorf("%w: read backup engine compile options: %v", ErrBackupInvalid, err)
	}
	defer rows.Close()
	tempStoreMemory := false
	for rows.Next() {
		var option string
		if err := rows.Scan(&option); err != nil {
			return fmt.Errorf("%w: read backup engine compile option: %v", ErrBackupInvalid, err)
		}
		if option == privatepersonal.RequiredTempStoreOption || option == privatepersonal.RequiredTempStorePragma {
			tempStoreMemory = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%w: enumerate backup engine compile options: %v", ErrBackupInvalid, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close backup engine compile options: %v", ErrBackupInvalid, err)
	}
	if !tempStoreMemory {
		return fmt.Errorf("%w: backup engine does not report %s", ErrBackupInvalid, privatepersonal.RequiredTempStoreOption)
	}
	return nil
}

func verifyPrivatePersonalSchema(ctx context.Context, database *sql.DB) error {
	const expectedTables = 5
	var expectedCount int
	if err := database.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN
		('bhg_private_personal_meta','bhg_private_personal_continuity','bhg_private_personal_credentials',
		 'bhg_private_synthetic_continuity_demo_meta','bhg_private_synthetic_continuity_demo')`).Scan(&expectedCount); err != nil {
		return fmt.Errorf("%w: read required privatepersonal schema: %v", ErrBackupInvalid, err)
	}
	var unknownObjectCount int
	if err := database.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type IN ('table','index','view','trigger')
		AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'bhg_private_personal_%'
		AND name NOT IN ('bhg_private_synthetic_continuity_demo_meta','bhg_private_synthetic_continuity_demo')`).Scan(&unknownObjectCount); err != nil {
		return fmt.Errorf("%w: inspect privatepersonal schema objects: %v", ErrBackupInvalid, err)
	}
	if expectedCount != expectedTables || unknownObjectCount != 0 {
		return fmt.Errorf("%w: backup lacks the required privatepersonal schema or contains an unknown object", ErrBackupInvalid)
	}
	var schemaVersion int
	var storeID string
	var revision int64
	if err := database.QueryRowContext(ctx, `SELECT schema_version, store_id, revision FROM bhg_private_personal_meta WHERE singleton=1`).Scan(&schemaVersion, &storeID, &revision); err != nil {
		return fmt.Errorf("%w: read privatepersonal backup metadata: %v", ErrBackupInvalid, err)
	}
	if schemaVersion != localBackupSchemaVersion || !validPrivatePersonalStoreID(storeID) || revision < 0 {
		return fmt.Errorf("%w: privatepersonal backup metadata is unsupported", ErrBackupInvalid)
	}
	return nil
}

func verifyBackupIntegrity(ctx context.Context, database *sql.DB) error {
	rows, err := database.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("%w: run SQLite backup integrity check: %v", ErrBackupInvalid, err)
	}
	defer rows.Close()
	if !rows.Next() {
		return fmt.Errorf("%w: SQLite backup integrity check returned no result: %v", ErrBackupInvalid, rows.Err())
	}
	var result string
	if err := rows.Scan(&result); err != nil || result != "ok" {
		return fmt.Errorf("%w: SQLite backup integrity check failed: %v", ErrBackupInvalid, err)
	}
	if rows.Next() {
		return fmt.Errorf("%w: SQLite backup integrity check returned multiple results", ErrBackupInvalid)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%w: read SQLite backup integrity result: %v", ErrBackupInvalid, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("%w: close SQLite backup integrity result: %v", ErrBackupInvalid, err)
	}
	return nil
}

func localBackupFileSize(path string) (int64, error) {
	file, size, err := openLocalBackupFile(path)
	if err != nil {
		return 0, err
	}
	if err := file.Close(); err != nil {
		return 0, fmt.Errorf("close protected local backup after size check: %w", err)
	}
	return size, nil
}

func hashLocalBackupFile(path string) (int64, string, error) {
	file, size, err := openLocalBackupFile(path)
	if err != nil {
		return 0, "", err
	}
	hasher := sha256.New()
	readSize, readErr := io.CopyN(hasher, file, size)
	if readErr != nil || readSize != size {
		return 0, "", errors.Join(fmt.Errorf("%w: read encrypted backup bytes: %v", ErrBackupInvalid, readErr), file.Close())
	}
	var extra [1]byte
	read, extraErr := file.Read(extra[:])
	if read != 0 || !errors.Is(extraErr, io.EOF) {
		return 0, "", errors.Join(fmt.Errorf("%w: encrypted backup size changed while hashing", ErrBackupInvalid), file.Close())
	}
	if err := file.Close(); err != nil {
		return 0, "", fmt.Errorf("close encrypted backup file: %w", err)
	}
	return size, hex.EncodeToString(hasher.Sum(nil)), nil
}

func openLocalBackupFile(path string) (*os.File, int64, error) {
	return openLocalBackupFileWithBounds(path, 1, maxLocalBackupBytes)
}

func openLocalBackupFileWithBounds(path string, minBytes, maxBytes int64) (*os.File, int64, error) {
	if minBytes < 0 || maxBytes < minBytes || maxBytes > maxLocalBackupBytes {
		return nil, 0, ErrBackupInventoryLimit
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, 0, ErrUnsafePath
	}
	handle, err := windows.CreateFile(pathPointer, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN, 0)
	if err != nil {
		return nil, 0, fmt.Errorf("open protected local backup without following reparse points: %w", err)
	}
	var information windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &information); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, 0, fmt.Errorf("read protected local backup file identity: %w", err)
	}
	if information.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 || information.NumberOfLinks != 1 {
		_ = windows.CloseHandle(handle)
		return nil, 0, fmt.Errorf("%w: local backup is not a normal single-link file", ErrUnsafePath)
	}
	size := int64(information.FileSizeHigh)<<32 | int64(information.FileSizeLow)
	if size < minBytes || size > maxBytes {
		_ = windows.CloseHandle(handle)
		return nil, 0, ErrBackupInventoryLimit
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, 0, errors.New("wrap protected local backup file handle")
	}
	return file, size, nil
}

func removeOwnedBackupFile(directory, name string) error {
	if name == "" || filepath.Base(name) != name || filepath.Dir(filepath.Join(directory, name)) != directory {
		return ErrUnsafePath
	}
	stageID := strings.TrimSuffix(strings.TrimPrefix(name, localBackupStagePrefix), ".db")
	_, _, isFinalBackup := parseLocalBackupFileName(name)
	if (!strings.HasPrefix(name, localBackupStagePrefix) || !strings.HasSuffix(name, ".db") || !validLocalBackupID(stageID)) && !isFinalBackup {
		return ErrUnsafePath
	}
	if err := ensureNormalDirectory(directory); err != nil {
		return err
	}
	path := filepath.Join(directory, name)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := verifyRegularSingleLink(path, true); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove incomplete local backup file: %w", err)
	}
	return nil
}

func localBackupFileName(createdAt time.Time, id string) string {
	return localBackupFilePrefix + createdAt.UTC().Format(localBackupNameLayout) + "-" + id + ".db"
}

func parseLocalBackupFileName(name string) (time.Time, string, bool) {
	match := localBackupNamePattern.FindStringSubmatch(name)
	if len(match) != 3 || !validLocalBackupID(match[2]) {
		return time.Time{}, "", false
	}
	createdAt, err := time.Parse(localBackupNameLayout, match[1])
	if err != nil || createdAt.IsZero() {
		return time.Time{}, "", false
	}
	return createdAt.UTC(), match[2], true
}

func validLocalBackupID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, character := range id {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

func validPrivatePersonalStoreID(id string) bool {
	if len(id) != 35 || !strings.HasPrefix(id, "pp-") {
		return false
	}
	for _, character := range id[3:] {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

func matchesRequiredVersion(actual, required string) bool {
	return actual == required || strings.HasPrefix(actual, required+" ")
}
