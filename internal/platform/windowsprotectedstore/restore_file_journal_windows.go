//go:build windows

package windowsprotectedstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
	"golang.org/x/sys/windows"
)

const (
	restoreJournalFileName  = "restore-transaction.json"
	restoreJournalStageName = "restore-transaction.tmp"
	restoreJournalLockName  = "restore-transaction.lock"
)

var (
	ErrRestoreJournalLocked       = errors.New("restore transaction journal is locked by another process")
	ErrRestoreJournalLockRequired = errors.New("restore transaction journal requires its exclusive lease")
	ErrRestoreJournalPathInvalid  = errors.New("restore transaction journal path is unsafe")
)

var restoreJournalProcessLocks = struct {
	sync.Mutex
	states map[string]*restoreJournalProcessLockState
}{states: make(map[string]*restoreJournalProcessLockState)}

type restoreJournalProcessLockState struct {
	acquiring bool
	releasing bool
	exclusive bool
	readers   int
	lock      *restoreJournalFileLock
}

// fileRestoreJournalOperations stores the coordinator's one current
// transaction record in the already-provisioned service data root. The
// journal does not create or activate a vault, and its constructor is not
// wired into service startup.
type fileRestoreJournalOperations struct {
	root        string
	journalPath string
	stagePath   string
	lockPath    string
	stateMu     sync.Mutex
	activeLease int
	sharedLease int
	ioMu        sync.Mutex
}

var _ RestoreJournalOperations = (*fileRestoreJournalOperations)(nil)

// NewProductRestoreJournalOperations resolves the fixed, pre-provisioned BHG
// LocalService root and applies its service-SID ACL before constructing the
// journal. Callers cannot supply an alternate path. The vault root must already
// exist; this constructor never creates a user-data directory.
func NewProductRestoreJournalOperations() (RestoreJournalOperations, error) {
	root, err := windowsisolation.PrepareProductServiceDataRoot(windowsisolation.ProductServiceName)
	if err != nil {
		return nil, fmt.Errorf("resolve protected product restore journal root: %w", err)
	}
	return newFileRestoreJournalOperations(root)
}

func newFileRestoreJournalOperations(root string) (*fileRestoreJournalOperations, error) {
	if strings.TrimSpace(root) != root || root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, ErrRestoreJournalPathInvalid
	}
	if err := verifyRestoreJournalDirectory(root); err != nil {
		return nil, err
	}
	return &fileRestoreJournalOperations{
		root:        root,
		journalPath: filepath.Join(root, restoreJournalFileName),
		stagePath:   filepath.Join(root, restoreJournalStageName),
		lockPath:    filepath.Join(root, restoreJournalLockName),
	}, nil
}

func (operations *fileRestoreJournalOperations) AcquireExclusive(ctx context.Context) (func(), error) {
	if operations == nil || ctx == nil {
		return nil, ErrRestoreJournalPathInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := verifyRestoreJournalDirectory(operations.root); err != nil {
		return nil, err
	}
	releaseProcessLock, err := acquireRestoreJournalProcessLock(operations.lockPath, true)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, releaseProcessLock())
	}
	operations.stateMu.Lock()
	operations.activeLease++
	operations.stateMu.Unlock()
	var releaseOnce sync.Once
	return func() {
		releaseOnce.Do(func() {
			operations.stateMu.Lock()
			if operations.activeLease > 0 {
				operations.activeLease--
			}
			operations.stateMu.Unlock()
			_ = releaseProcessLock()
		})
	}, nil
}

// acquireSharedLease excludes restore activation while a managed service store
// or backup operation may hold an active-vault SQLCipher connection. Shared
// leases are process-refcounted so nested service operations share one native
// byte-range lock instead of trying to acquire overlapping locks repeatedly.
func (operations *fileRestoreJournalOperations) acquireSharedLease(ctx context.Context) (func() error, error) {
	if operations == nil || ctx == nil {
		return nil, ErrRestoreJournalPathInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := verifyRestoreJournalDirectory(operations.root); err != nil {
		return nil, err
	}
	release, err := acquireRestoreJournalProcessLock(operations.lockPath, false)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, release())
	}
	operations.stateMu.Lock()
	operations.sharedLease++
	operations.stateMu.Unlock()
	var releaseOnce sync.Once
	var releaseErr error
	return func() error {
		releaseOnce.Do(func() {
			operations.stateMu.Lock()
			if operations.sharedLease > 0 {
				operations.sharedLease--
			}
			operations.stateMu.Unlock()
			releaseErr = release()
		})
		return releaseErr
	}, nil
}

func (operations *fileRestoreJournalOperations) ReadJournal(ctx context.Context) ([]byte, bool, error) {
	if operations == nil || ctx == nil {
		return nil, false, ErrRestoreJournalPathInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if !operations.hasActiveLease() {
		return nil, false, ErrRestoreJournalLockRequired
	}
	operations.ioMu.Lock()
	defer operations.ioMu.Unlock()
	return operations.readJournalLocked(ctx)
}

// ReadJournalWithSharedLease is the non-mutating journal read used by owner
// export/confirmation paths. It requires the caller to hold a shared vault
// lease so restore activation and journal replacement cannot race the read.
func (operations *fileRestoreJournalOperations) ReadJournalWithSharedLease(ctx context.Context) ([]byte, bool, error) {
	if operations == nil || ctx == nil {
		return nil, false, ErrRestoreJournalPathInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if !operations.hasSharedLease() {
		return nil, false, ErrRestoreJournalLockRequired
	}
	operations.ioMu.Lock()
	defer operations.ioMu.Unlock()
	return operations.readJournalLocked(ctx)
}

func (operations *fileRestoreJournalOperations) WriteAtomicAndSync(ctx context.Context, encoded []byte) error {
	if operations == nil || ctx == nil {
		return ErrRestoreJournalPathInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !operations.hasActiveLease() {
		return ErrRestoreJournalLockRequired
	}
	if len(encoded) == 0 || len(encoded) > maxRestoreJournalBytes {
		return ErrRestoreJournalInvalid
	}
	next, err := decodeRestoreJournal(encoded)
	if err != nil {
		return err
	}
	operations.ioMu.Lock()
	defer operations.ioMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	stageExists, err := restoreJournalPathExists(operations.stagePath)
	if err != nil {
		return errors.Join(ErrRestoreJournalInvalid, err)
	}
	if stageExists {
		return ErrRestoreJournalInvalid
	}
	previousBytes, exists, err := operations.readJournalLocked(ctx)
	if err != nil {
		return err
	}
	if err := validateRestoreJournalTransition(previousBytes, exists, next); err != nil {
		return err
	}
	if err := createRestoreJournalStage(ctx, operations.stagePath, encoded); err != nil {
		return err
	}
	if err := verifyRestoreJournalPath(operations.stagePath, false); err != nil {
		return errors.Join(ErrRestoreJournalInvalid, err)
	}
	if err := publishRestoreJournalStage(operations.stagePath, operations.journalPath, exists); err != nil {
		return fmt.Errorf("publish durable restore transaction journal: %w", err)
	}
	readback, readbackExists, err := operations.readJournalLocked(ctx)
	if err != nil || !readbackExists || !equalRestoreJournalBytes(readback, encoded) {
		return errors.Join(ErrRestoreJournalInvalid, err, errors.New("restore transaction journal readback did not match the committed bytes"))
	}
	return nil
}

func (operations *fileRestoreJournalOperations) hasActiveLease() bool {
	operations.stateMu.Lock()
	defer operations.stateMu.Unlock()
	return operations.activeLease > 0
}

func (operations *fileRestoreJournalOperations) hasSharedLease() bool {
	operations.stateMu.Lock()
	defer operations.stateMu.Unlock()
	return operations.sharedLease > 0
}

func (operations *fileRestoreJournalOperations) readJournalLocked(ctx context.Context) ([]byte, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	stageExists, err := restoreJournalPathExists(operations.stagePath)
	if err != nil {
		return nil, false, errors.Join(ErrRestoreJournalInvalid, err)
	}
	if stageExists {
		return nil, false, ErrRestoreJournalInvalid
	}
	file, information, err := openRestoreJournalFile(operations.journalPath, windows.GENERIC_READ,
		windows.FILE_SHARE_READ, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("open protected restore transaction journal: %w", err)
	}
	defer file.Close()
	if err := validateRestoreJournalFileInformation(information, false); err != nil {
		return nil, false, err
	}
	size := restoreJournalFileSize(information)
	if size < 1 || size > maxRestoreJournalBytes {
		return nil, false, ErrRestoreJournalInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	contents, err := io.ReadAll(io.LimitReader(file, maxRestoreJournalBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("read protected restore transaction journal: %w", err)
	}
	if len(contents) != int(size) || len(contents) > maxRestoreJournalBytes {
		return nil, false, ErrRestoreJournalInvalid
	}
	return contents, true, nil
}

func validateRestoreJournalTransition(previousBytes []byte, exists bool, next restoreTransactionJournal) error {
	if !exists {
		if next.State != restoreJournalPrepared {
			return ErrRestoreJournalInvalid
		}
		return nil
	}
	previous, err := decodeRestoreJournal(previousBytes)
	if err != nil {
		return err
	}
	if previous.State != restoreJournalPrepared || next.State != restoreJournalCommitted {
		return ErrRestoreReplay
	}
	previous.State = restoreJournalCommitted
	if previous != next {
		return ErrRestoreJournalInvalid
	}
	return nil
}

func createRestoreJournalStage(ctx context.Context, path string, encoded []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrRestoreJournalPathInvalid
	}
	handle, err := windows.CreateFile(pathPointer, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		return fmt.Errorf("create restore journal staging file without replacement: %w", err)
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return errors.New("wrap restore journal staging handle")
	}
	written, writeErr := file.Write(encoded)
	if writeErr == nil && written != len(encoded) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = ctx.Err()
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("write and flush restore journal staging file: %w", err)
	}
	return nil
}

func publishRestoreJournalStage(stagePath, journalPath string, replace bool) error {
	stagePointer, err := windows.UTF16PtrFromString(stagePath)
	if err != nil {
		return ErrRestoreJournalPathInvalid
	}
	journalPointer, err := windows.UTF16PtrFromString(journalPath)
	if err != nil {
		return ErrRestoreJournalPathInvalid
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if replace {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	return windows.MoveFileEx(stagePointer, journalPointer, flags)
}

func equalRestoreJournalBytes(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func restoreJournalPathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := verifyRestoreJournalPath(path, true); err != nil {
		return true, err
	}
	return true, nil
}

func verifyRestoreJournalPath(path string, allowEmpty bool) error {
	file, information, err := openRestoreJournalFile(path, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if err != nil {
		return err
	}
	defer file.Close()
	return validateRestoreJournalFileInformation(information, allowEmpty)
}

func verifyRestoreJournalDirectory(path string) error {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ErrRestoreJournalPathInvalid
	}
	attributes, err := windows.GetFileAttributes(pathPointer)
	if err != nil {
		return fmt.Errorf("inspect fixed protected restore journal directory: %w", err)
	}
	if attributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrRestoreJournalPathInvalid
	}
	return nil
}

func openRestoreJournalFile(path string, access, share, creation, flags uint32) (*os.File, windows.ByHandleFileInformation, error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, windows.ByHandleFileInformation{}, ErrRestoreJournalPathInvalid
	}
	handle, err := windows.CreateFile(pathPointer, access, share, nil, creation,
		windows.FILE_ATTRIBUTE_NORMAL|flags, 0)
	if err != nil {
		return nil, windows.ByHandleFileInformation{}, err
	}
	var information windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &information); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, windows.ByHandleFileInformation{}, fmt.Errorf("inspect restore journal file identity: %w", err)
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, windows.ByHandleFileInformation{}, errors.New("wrap restore journal file handle")
	}
	return file, information, nil
}

func validateRestoreJournalFileInformation(information windows.ByHandleFileInformation, allowEmpty bool) error {
	if information.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 || information.NumberOfLinks != 1 {
		return ErrRestoreJournalPathInvalid
	}
	if !allowEmpty && restoreJournalFileSize(information) == 0 {
		return ErrRestoreJournalInvalid
	}
	return nil
}

func restoreJournalFileSize(information windows.ByHandleFileInformation) int64 {
	return int64(information.FileSizeHigh)<<32 | int64(information.FileSizeLow)
}

type restoreJournalFileLock struct {
	handle     windows.Handle
	overlapped windows.Overlapped
	mu         sync.Mutex
	closed     bool
}

func acquireRestoreJournalFileLock(path string, exclusive bool) (*restoreJournalFileLock, error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, ErrRestoreJournalPathInvalid
	}
	handle, err := windows.CreateFile(pathPointer, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, fmt.Errorf("open fixed restore journal lock file: %w", err)
	}
	var information windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &information); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("inspect restore journal lock file: %w", err)
	}
	if err := validateRestoreJournalFileInformation(information, true); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	lock := &restoreJournalFileLock{handle: handle}
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	if err := windows.LockFileEx(handle, flags, 0, 1, 0, &lock.overlapped); err != nil {
		_ = windows.CloseHandle(handle)
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrRestoreJournalLocked
		}
		return nil, fmt.Errorf("acquire cross-process restore journal lock: %w", err)
	}
	return lock, nil
}

func acquireRestoreJournalProcessLock(path string, exclusive bool) (func() error, error) {
	key := strings.ToLower(filepath.Clean(path))
	restoreJournalProcessLocks.Lock()
	state := restoreJournalProcessLocks.states[key]
	if state == nil {
		state = &restoreJournalProcessLockState{}
		restoreJournalProcessLocks.states[key] = state
	}
	if state.acquiring || state.releasing || state.exclusive || (exclusive && state.readers != 0) {
		if state.lock == nil && state.readers == 0 && !state.exclusive && !state.acquiring && !state.releasing {
			delete(restoreJournalProcessLocks.states, key)
		}
		restoreJournalProcessLocks.Unlock()
		return nil, ErrRestoreJournalLocked
	}
	if !exclusive && state.readers != 0 {
		state.readers++
		restoreJournalProcessLocks.Unlock()
		return restoreJournalProcessLockRelease(key, state, false), nil
	}
	state.acquiring = true
	restoreJournalProcessLocks.Unlock()

	lock, err := acquireRestoreJournalFileLock(path, exclusive)
	restoreJournalProcessLocks.Lock()
	state.acquiring = false
	if err != nil {
		if state.readers == 0 && !state.exclusive && state.lock == nil {
			delete(restoreJournalProcessLocks.states, key)
		}
		restoreJournalProcessLocks.Unlock()
		return nil, err
	}
	state.lock = lock
	if exclusive {
		state.exclusive = true
	} else {
		state.readers = 1
	}
	restoreJournalProcessLocks.Unlock()
	return restoreJournalProcessLockRelease(key, state, exclusive), nil
}

func restoreJournalProcessLockRelease(key string, state *restoreJournalProcessLockState, exclusive bool) func() error {
	var once sync.Once
	var closeErr error
	return func() error {
		once.Do(func() {
			restoreJournalProcessLocks.Lock()
			if exclusive {
				state.exclusive = false
			} else if state.readers > 0 {
				state.readers--
			}
			if state.readers == 0 && !state.exclusive {
				state.releasing = true
				lock := state.lock
				restoreJournalProcessLocks.Unlock()
				closeErr = lock.Close()
				restoreJournalProcessLocks.Lock()
				if restoreJournalProcessLocks.states[key] == state {
					delete(restoreJournalProcessLocks.states, key)
				}
				restoreJournalProcessLocks.Unlock()
				return
			}
			restoreJournalProcessLocks.Unlock()
		})
		return closeErr
	}
}

func (lock *restoreJournalFileLock) Close() error {
	if lock == nil {
		return nil
	}
	lock.mu.Lock()
	defer lock.mu.Unlock()
	if lock.closed {
		return nil
	}
	lock.closed = true
	unlockErr := windows.UnlockFileEx(lock.handle, 0, 1, 0, &lock.overlapped)
	closeErr := windows.CloseHandle(lock.handle)
	return errors.Join(unlockErr, closeErr)
}
