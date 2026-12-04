//go:build windows && cgo && bhg_sqlcipher

// Package windowsprotectedstore opens the service-owned encrypted personal
// store candidate. Real-data use remains disabled until F13 qualification.
package windowsprotectedstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowscredentialstore"
	"github.com/DarthCeltic/brain-housing-group/internal/storage/privatepersonal"
	"github.com/DarthCeltic/brain-housing-group/storage/sqlcipher"
	"golang.org/x/sys/windows"
)

const (
	vaultDirectoryName             = "personal-vault"
	databaseFileName               = "store.db"
	keyFileName                    = "key.dpapi"
	backupDirectoryName            = "backups"
	restoreQuarantineDirectoryName = "restore-quarantine"
	keyEnvelopeMagic               = "BHGPK01\x00"
	maximumKeyBlobSize             = 64 << 10
)

var (
	ErrWrongIdentity = errors.New("protected personal store requires the restricted LocalService identity")
)

// Opener binds a LocalService DPAPI-wrapped SQLCipher key to one interactive
// owner SID. It opens only the fixed service-owned vault location.
type Opener struct {
	ownerSID  string
	protector personalDatabaseKeyProtector
}

type personalDatabaseKeyProtector interface {
	ProtectForOwner(context.Context, string, []byte) ([]byte, error)
	UnprotectForOwner(context.Context, string, []byte) ([]byte, error)
}

func New(ownerSID string) *Opener {
	return &Opener{ownerSID: ownerSID, protector: windowscredentialstore.New()}
}

// OpenProtectedStore opens the encrypted candidate at a fixed path below the
// service's ACL-protected data root. It creates a new empty vault only when no
// vault or interrupted bootstrap state exists. The store is still marked
// synthetic-only by privatepersonal; it can back the fixed package-bound
// synthetic Passport acceptance flow, but cannot enable Gmail or general
// real-data Passport workflows.
func (opener *Opener) OpenProtectedStore(ctx context.Context, dataRoot string) (result privatepersonal.Store, resultErr error) {
	return opener.openProtectedStore(ctx, dataRoot, true)
}

// OpenExistingProtectedStore opens an existing protected vault without
// creating one. A missing vault is returned as ErrStoreUninitialized so the
// packaged owner can choose read-only archive preflight or explicit first-run
// initialization before any personal-vault files are created.
func (opener *Opener) OpenExistingProtectedStore(ctx context.Context, dataRoot string) (privatepersonal.Store, error) {
	return opener.openProtectedStore(ctx, dataRoot, false)
}

func (opener *Opener) openProtectedStore(ctx context.Context, dataRoot string, initializeMissing bool) (result privatepersonal.Store, resultErr error) {
	if opener == nil || ctx == nil || ctx.Err() != nil {
		return nil, privatepersonal.ErrUnavailable
	}
	if err := requireLocalServiceIdentity(); err != nil {
		return nil, err
	}
	root, err := validateDataRoot(dataRoot)
	if err != nil {
		return nil, err
	}
	releaseJournalLease, journal, err := acquireProtectedVaultSharedLease(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("protect active SQLCipher store from restore exchange: %w", err)
	}
	leaseTransferred := false
	defer func() {
		if !leaseTransferred {
			resultErr = errors.Join(resultErr, releaseJournalLease())
		}
	}()
	if err := rejectInterruptedBootstrap(root); err != nil {
		return nil, err
	}
	paths, err := resolveActiveVaultPaths(ctx, root, journal)
	if err != nil {
		return nil, fmt.Errorf("resolve protected active SQLCipher generation: %w", err)
	}
	var store privatepersonal.Store
	if paths.exchanged {
		if err := ensureNormalDirectory(paths.vaultRoot); err != nil {
			return nil, err
		}
		if err := validateVaultSupportDirectoryContents(paths.vaultRoot); err != nil {
			return nil, err
		}
		store, err = opener.openExistingFiles(ctx, paths.databasePath, paths.keyPath, root)
		if err != nil {
			return nil, err
		}
	} else if _, err := os.Lstat(paths.vaultRoot); errors.Is(err, os.ErrNotExist) {
		if err := rejectNoVaultPortablePreflightState(root); err != nil {
			return nil, err
		}
		if !initializeMissing {
			return nil, privatepersonal.ErrStoreUninitialized
		}
		if err := opener.bootstrap(ctx, root, paths.vaultRoot); err != nil {
			return nil, err
		}
		store, err = opener.openExisting(ctx, paths.vaultRoot)
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("inspect protected personal vault: %w", err)
	} else {
		store, err = opener.openExisting(ctx, paths.vaultRoot)
		if err != nil {
			return nil, err
		}
	}
	managed, ok := store.(*managedStore)
	if !ok {
		return nil, errors.Join(errors.New("protected store did not provide its managed SQLCipher lifetime"), store.Close())
	}
	managed.restoreJournalLease = releaseJournalLease
	leaseTransferred = true
	return managed, nil
}

func acquireProtectedVaultSharedLease(ctx context.Context, dataRoot string) (func() error, *fileRestoreJournalOperations, error) {
	if ctx == nil {
		return nil, nil, privatepersonal.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := requireLocalServiceIdentity(); err != nil {
		return nil, nil, err
	}
	root, err := validateDataRoot(dataRoot)
	if err != nil {
		return nil, nil, err
	}
	operations, err := NewProductRestoreJournalOperations()
	if err != nil {
		return nil, nil, err
	}
	fileOperations, ok := operations.(*fileRestoreJournalOperations)
	if !ok || !strings.EqualFold(root, fileOperations.root) {
		return nil, nil, ErrUnsafePath
	}
	release, err := fileOperations.acquireSharedLease(ctx)
	if err != nil {
		return nil, nil, err
	}
	if err := requireNoPendingFullForget(ctx, root); err != nil {
		return nil, nil, errors.Join(err, release())
	}
	return release, fileOperations, nil
}

func (opener *Opener) bootstrap(ctx context.Context, root, vaultPath string) (resultErr error) {
	stagingPath, err := os.MkdirTemp(root, ".bhg-personal-vault-init-")
	if err != nil {
		return fmt.Errorf("create protected personal vault staging directory: %w", err)
	}
	published := false
	defer func() {
		if published {
			return
		}
		if cleanupErr := removeOwnedStagingDirectory(root, stagingPath); cleanupErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("clean failed protected vault initialization: %w", cleanupErr))
		}
	}()
	if err := ensureNormalDirectory(stagingPath); err != nil {
		return err
	}

	key := make([]byte, windowscredentialstore.DatabaseKeyBytes)
	defer wipe(key)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("generate protected personal database key: %w", err)
	}
	blob, err := opener.protector.ProtectForOwner(ctx, opener.ownerSID, key)
	if err != nil {
		return fmt.Errorf("protect SQLCipher key for the configured owner: %w", err)
	}
	defer wipe(blob)
	if err := writeKeyEnvelope(filepath.Join(stagingPath, keyFileName), blob); err != nil {
		return err
	}

	store, err := opener.openWithKey(ctx, stagingPath, key, true)
	if err != nil {
		return fmt.Errorf("initialize encrypted protected personal store: %w", err)
	}
	status, statusErr := store.Status(ctx)
	closeErr := store.Close()
	if statusErr != nil || status.State != "synthetic-only-unqualified" || status.RealDataImportAllowed {
		return errors.Join(errors.New("new protected store did not remain synthetic-only and unqualified"), statusErr, closeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close initialized protected personal store: %w", closeErr)
	}
	if err := validateVaultDirectoryContents(stagingPath, false); err != nil {
		return fmt.Errorf("validate initialized protected personal store files: %w", err)
	}
	stagingPointer, err := windows.UTF16PtrFromString(stagingPath)
	if err != nil {
		return fmt.Errorf("encode protected vault staging path: %w", err)
	}
	vaultPointer, err := windows.UTF16PtrFromString(vaultPath)
	if err != nil {
		return fmt.Errorf("encode protected vault destination path: %w", err)
	}
	if err := windows.MoveFileEx(stagingPointer, vaultPointer, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return fmt.Errorf("publish initialized protected personal vault without replacement: %w", err)
	}
	published = true
	return nil
}

func (opener *Opener) openExisting(ctx context.Context, vaultPath string) (privatepersonal.Store, error) {
	if err := ensureNormalDirectory(vaultPath); err != nil {
		return nil, err
	}
	if err := validateVaultDirectoryContents(vaultPath, true); err != nil {
		return nil, err
	}
	return opener.openExistingFiles(ctx, filepath.Join(vaultPath, databaseFileName), filepath.Join(vaultPath, keyFileName), filepath.Dir(vaultPath))
}

func (opener *Opener) openExistingFiles(ctx context.Context, databasePath, keyPath, dataRoot string) (privatepersonal.Store, error) {
	if err := verifyRegularSingleLink(databasePath, false); err != nil {
		return nil, err
	}
	if err := verifyRegularSingleLink(keyPath, false); err != nil {
		return nil, err
	}
	blob, err := readKeyEnvelope(keyPath)
	if err != nil {
		return nil, err
	}
	defer wipe(blob)
	key, err := opener.protector.UnprotectForOwner(ctx, opener.ownerSID, blob)
	if err != nil {
		return nil, fmt.Errorf("unlock protected personal database key: %w", err)
	}
	defer wipe(key)
	return opener.openWithDatabasePath(ctx, databasePath, dataRoot, key, false)
}

func (opener *Opener) openWithKey(ctx context.Context, directory string, key []byte, create bool) (privatepersonal.Store, error) {
	return opener.openWithDatabasePath(ctx, filepath.Join(directory, databaseFileName), filepath.Dir(directory), key, create)
}

func (opener *Opener) openWithDatabasePath(ctx context.Context, databasePath, dataRoot string, key []byte, create bool) (privatepersonal.Store, error) {
	var connector *sqlcipher.Connector
	var err error
	if create {
		connector, err = sqlcipher.NewConnector(databasePath, key)
	} else {
		connector, err = sqlcipher.OpenExistingConnector(databasePath, key)
	}
	if err != nil {
		return nil, fmt.Errorf("configure encrypted database connection: %w", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	store, err := privatepersonal.Open(ctx, privatepersonal.StoreConfig{DB: db, SyntheticOnly: true})
	if err != nil {
		closeDBErr := db.Close()
		closeConnectorErr := connector.Close()
		return nil, errors.Join(fmt.Errorf("open synthetic-only SQLCipher store: %w", err), closeDBErr, closeConnectorErr)
	}
	return &managedStore{Store: store, connector: connector, opener: opener, dataRoot: dataRoot}, nil
}

type managedStore struct {
	privatepersonal.Store
	connector           *sqlcipher.Connector
	opener              *Opener
	dataRoot            string
	restoreJournalLease func() error
	once                sync.Once
	closeErr            error
}

var _ privatepersonal.WatchOutboxRepositoryProvider = (*managedStore)(nil)
var _ privatepersonal.WatchRegistryRepositoryProvider = (*managedStore)(nil)
var _ privatepersonal.PaperlessReferenceWakeRepositoryProvider = (*managedStore)(nil)
var _ privatepersonal.SyntheticContinuityDemoRepositoryProvider = (*managedStore)(nil)

// FixedSyntheticContinuityDemoRepository binds the fixed, synthetic-only
// Continuity demo to the private store owned by this service wrapper. It does
// not expose the general Continuity adapter or qualify real personal data.
func (store *managedStore) FixedSyntheticContinuityDemoRepository() (agentcontext.ContinuityRepository, error) {
	if store == nil || store.Store == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	return privatepersonal.NewSyntheticContinuityDemoRepository(store.Store)
}

// WatchOutboxRepository keeps the outbox bound to the same privatepersonal
// store and reserved SQLCipher connection that this wrapper owns. It does not
// expose or replace the database handle outside the service.
func (store *managedStore) WatchOutboxRepository() (*privatepersonal.WatchOutboxRepository, error) {
	if store == nil || store.Store == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	return privatepersonal.NewWatchOutboxRepository(store.Store)
}

// WatchRegistryRepository keeps the F19 registry bound to the same
// privatepersonal store and reserved SQLCipher connection owned by this
// wrapper. The returned repository remains subject to the separate F13
// qualification gate before product reads or writes are enabled.
func (store *managedStore) WatchRegistryRepository() (*privatepersonal.WatchRegistryRepository, error) {
	if store == nil || store.Store == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	return privatepersonal.NewWatchRegistryRepository(store.Store)
}

// PaperlessReferenceWakeRepository keeps the synthetic document-change cursor
// on the same service-owned SQLCipher connection. The repository stores only
// fixed synthetic IDs, source digests, and wake receipts; it is not a real
// document connector or an F13 qualification claim.
func (store *managedStore) PaperlessReferenceWakeRepository() (*privatepersonal.PaperlessReferenceWakeRepository, error) {
	if store == nil || store.Store == nil {
		return nil, privatepersonal.ErrUnavailable
	}
	return privatepersonal.NewPaperlessReferenceWakeRepository(store.Store)
}

func (store *managedStore) Close() error {
	if store == nil {
		return nil
	}
	store.once.Do(func() {
		store.closeErr = errors.Join(store.Store.Close(), store.connector.Close())
		if store.restoreJournalLease != nil {
			store.closeErr = errors.Join(store.closeErr, store.restoreJournalLease())
			store.restoreJournalLease = nil
		}
	})
	return store.closeErr
}

func validateDataRoot(dataRoot string) (string, error) {
	if strings.TrimSpace(dataRoot) != dataRoot || dataRoot == "" || !filepath.IsAbs(dataRoot) || filepath.Clean(dataRoot) != dataRoot {
		return "", fmt.Errorf("%w: service data root must be an absolute canonical path", ErrUnsafePath)
	}
	if err := ensureNormalDirectory(dataRoot); err != nil {
		return "", err
	}
	return dataRoot, nil
}

func ensureNormalDirectory(path string) error {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("%w: encode protected directory path", ErrUnsafePath)
	}
	attributes, err := windows.GetFileAttributes(pathPointer)
	if err != nil {
		return fmt.Errorf("inspect protected directory: %w", err)
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("%w: protected directory is not a normal directory", ErrUnsafePath)
	}
	return nil
}

func rejectInterruptedBootstrap(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("inspect protected personal data root: %w", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".bhg-personal-vault-init-") {
			return fmt.Errorf("%w: interrupted initialization directory requires explicit recovery", ErrPartialState)
		}
	}
	return nil
}

func validateVaultDirectoryContents(directory string, existing bool) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read protected vault inventory: %w", err)
	}
	allowed := map[string]bool{databaseFileName: true, keyFileName: true, backupDirectoryName: true, restoreQuarantineDirectoryName: true}
	for _, entry := range entries {
		name := entry.Name()
		if name == backupDirectoryName {
			if err := ensureNormalDirectory(filepath.Join(directory, name)); err != nil {
				return err
			}
			delete(allowed, name)
			continue
		}
		if name == restoreQuarantineDirectoryName {
			if err := ensureNormalDirectory(filepath.Join(directory, name)); err != nil {
				return err
			}
			delete(allowed, name)
			continue
		}
		if name == databaseFileName+"-wal" || name == databaseFileName+"-shm" || name == databaseFileName+"-journal" {
			allowed[name] = true
		}
		if !allowed[name] {
			return fmt.Errorf("%w: unexpected file in protected vault inventory", ErrUnsafePath)
		}
		allowEmpty := name != databaseFileName && name != keyFileName
		if err := verifyRegularSingleLink(filepath.Join(directory, name), allowEmpty); err != nil {
			return err
		}
		delete(allowed, name)
	}
	if allowed[databaseFileName] || allowed[keyFileName] {
		if existing {
			return fmt.Errorf("%w: encrypted database or wrapped key is missing", ErrPartialState)
		}
		return fmt.Errorf("%w: initialized vault is missing its encrypted database or wrapped key", ErrPartialState)
	}
	return nil
}

// validateVaultSupportDirectoryContents protects the stable backup and restore
// locations when the current SQLCipher database lives in an immutable
// generation directory. The fixed vault may retain legacy database/key files
// for recovery, but they are not opened as the active store.
func validateVaultSupportDirectoryContents(directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read protected vault support inventory: %w", err)
	}
	allowed := map[string]bool{
		databaseFileName: true, keyFileName: true,
		backupDirectoryName: true, restoreQuarantineDirectoryName: true,
		databaseFileName + "-wal": true, databaseFileName + "-shm": true, databaseFileName + "-journal": true,
	}
	for _, entry := range entries {
		name := entry.Name()
		if !allowed[name] {
			return fmt.Errorf("%w: unexpected file in protected vault support inventory", ErrUnsafePath)
		}
		delete(allowed, name)
		path := filepath.Join(directory, name)
		if name == backupDirectoryName || name == restoreQuarantineDirectoryName {
			if err := ensureNormalDirectory(path); err != nil {
				return err
			}
			continue
		}
		if err := verifyRegularSingleLink(path, true); err != nil {
			return err
		}
	}
	return nil
}

func verifyRegularSingleLink(path string, allowEmpty bool) error {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("%w: encode protected file path", ErrUnsafePath)
	}
	handle, err := windows.CreateFile(pathPointer, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN, 0)
	if err != nil {
		return fmt.Errorf("inspect protected vault file: %w", err)
	}
	defer windows.CloseHandle(handle)
	var information windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &information); err != nil {
		return fmt.Errorf("read protected vault file identity: %w", err)
	}
	if information.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 || information.NumberOfLinks != 1 {
		return fmt.Errorf("%w: protected vault file is not a normal single-link file", ErrUnsafePath)
	}
	if !allowEmpty && information.FileSizeHigh == 0 && information.FileSizeLow == 0 {
		return fmt.Errorf("%w: protected vault file is empty", ErrPartialState)
	}
	return nil
}

func writeKeyEnvelope(path string, blob []byte) error {
	return writeKeyEnvelopeWithMagic(path, keyEnvelopeMagic, blob)
}

func writeKeyEnvelopeWithMagic(path, magic string, blob []byte) error {
	if len(magic) != len(keyEnvelopeMagic) {
		return errors.New("protected key envelope magic has an invalid length")
	}
	if len(blob) == 0 || len(blob) > maximumKeyBlobSize {
		return windowscredentialstore.ErrInvalidKey
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("encode protected key path: %w", err)
	}
	handle, err := windows.CreateFile(pathPointer, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		return fmt.Errorf("create protected key envelope without replacement: %w", err)
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return errors.New("wrap protected key file handle")
	}
	data := make([]byte, len(magic)+4+len(blob))
	copy(data, magic)
	binary.LittleEndian.PutUint32(data[len(magic):], uint32(len(blob)))
	copy(data[len(magic)+4:], blob)
	defer wipe(data)
	written, writeErr := file.Write(data)
	if writeErr != nil || written != len(data) {
		if writeErr == nil {
			writeErr = io.ErrShortWrite
		}
		return errors.Join(fmt.Errorf("write protected key envelope: %w", writeErr), file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(fmt.Errorf("flush protected key envelope: %w", err), file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close protected key envelope: %w", err)
	}
	return verifyRegularSingleLink(path, false)
}

func readKeyEnvelope(path string) ([]byte, error) {
	return readKeyEnvelopeWithMagic(path, keyEnvelopeMagic)
}

func readKeyEnvelopeWithMagic(path, magic string) ([]byte, error) {
	if len(magic) != len(keyEnvelopeMagic) {
		return nil, errors.New("protected key envelope magic has an invalid length")
	}
	if err := verifyRegularSingleLink(path, false); err != nil {
		return nil, err
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, fmt.Errorf("encode protected key path: %w", err)
	}
	handle, err := windows.CreateFile(pathPointer, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN, 0)
	if err != nil {
		return nil, fmt.Errorf("open protected key envelope: %w", err)
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, errors.New("wrap protected key input handle")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(len(magic)+4+maximumKeyBlobSize+1)))
	if err != nil {
		return nil, fmt.Errorf("read protected key envelope: %w", err)
	}
	defer wipe(data)
	if len(data) < len(magic)+4 || len(data) > len(magic)+4+maximumKeyBlobSize ||
		!bytes.Equal(data[:len(magic)], []byte(magic)) {
		return nil, fmt.Errorf("%w: protected key envelope format is invalid", privatepersonal.ErrCorruptStore)
	}
	length := int(binary.LittleEndian.Uint32(data[len(magic):]))
	if length == 0 || length != len(data)-len(magic)-4 {
		return nil, fmt.Errorf("%w: protected key envelope length is invalid", privatepersonal.ErrCorruptStore)
	}
	return append([]byte(nil), data[len(magic)+4:]...), nil
}

func requireLocalServiceIdentity() error {
	processUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || processUser.User.Sid == nil || processUser.User.Sid.String() != "S-1-5-19" {
		return fmt.Errorf("%w: process token is not LocalService", ErrWrongIdentity)
	}
	threadUser, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if err != nil || threadUser.User.Sid == nil || threadUser.User.Sid.String() != "S-1-5-19" {
		return fmt.Errorf("%w: effective thread token is not LocalService", ErrWrongIdentity)
	}
	return nil
}

func removeOwnedStagingDirectory(root, stagingPath string) error {
	root = filepath.Clean(root)
	stagingPath = filepath.Clean(stagingPath)
	if filepath.Dir(stagingPath) != root || !strings.HasPrefix(filepath.Base(stagingPath), ".bhg-personal-vault-init-") {
		return ErrUnsafePath
	}
	if err := ensureNormalDirectory(stagingPath); err != nil {
		return err
	}
	entries, err := os.ReadDir(stagingPath)
	if err != nil {
		return err
	}
	allowed := map[string]bool{databaseFileName: true, keyFileName: true, databaseFileName + "-wal": true, databaseFileName + "-shm": true, databaseFileName + "-journal": true}
	for _, entry := range entries {
		if !allowed[entry.Name()] {
			return fmt.Errorf("%w: refuse to remove unexpected staging file", ErrUnsafePath)
		}
		child := filepath.Join(stagingPath, entry.Name())
		if err := verifyRegularSingleLink(child, true); err != nil {
			return err
		}
		if err := os.Remove(child); err != nil {
			return fmt.Errorf("remove failed protected vault staging file: %w", err)
		}
	}
	if err := os.Remove(stagingPath); err != nil {
		return fmt.Errorf("remove failed protected vault staging directory: %w", err)
	}
	return nil
}

func wipe(value []byte) {
	for index := range value {
		value[index] = 0
	}
}
