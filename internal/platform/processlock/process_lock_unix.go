//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package processlock

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// Acquire opens or creates path and obtains an exclusive, nonblocking lock.
func Acquire(path string) (*Lock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrProcessLockHeld
		}
		return nil, fmt.Errorf("lock execution ledger file: %w", err)
	}
	return &Lock{
		file: file,
		release: func() error {
			return syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		},
	}, nil
}
