//go:build windows

package processlock

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// Acquire opens or creates path and obtains an exclusive, nonblocking lock.
func Acquire(path string) (*Lock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	var overlapped windows.Overlapped
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	err = windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &overlapped)
	if err != nil {
		_ = file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrProcessLockHeld
		}
		return nil, fmt.Errorf("lock execution ledger file: %w", err)
	}
	return &Lock{
		file: file,
		release: func() error {
			return windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlapped)
		},
	}, nil
}
