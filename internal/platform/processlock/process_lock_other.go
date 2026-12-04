//go:build !windows && !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package processlock

// Acquire returns ErrProcessLockUnsupported on targets without a supported
// file-lock implementation.
func Acquire(string) (*Lock, error) {
	return nil, ErrProcessLockUnsupported
}
