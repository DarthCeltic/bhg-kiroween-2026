package processlock

import (
	"errors"
	"os"
	"sync"
)

var (
	// ErrProcessLockHeld indicates another process already holds the lock.
	ErrProcessLockHeld        = errors.New("execution ledger process lock is held")
	// ErrProcessLockUnsupported indicates the host has no lock implementation.
	ErrProcessLockUnsupported = errors.New("execution ledger process locks are unsupported on this platform")
)

// Lock holds an exclusive process lock until Close releases the OS lock and
// closes its backing file.
type Lock struct {
	file    *os.File
	release func() error
	mu      sync.Mutex
	closed  bool
}

// Close releases the process lock and closes its backing file. Repeated calls
// are safe.
func (l *Lock) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	var err error
	if l.release != nil {
		err = l.release()
	}
	if l.file != nil {
		if closeErr := l.file.Close(); closeErr != nil {
			if err == nil {
				err = closeErr
			} else {
				err = errors.Join(err, closeErr)
			}
		}
	}
	return err
}
