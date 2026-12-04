//go:build !windows && !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package processlock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAcquireReportsUnsupportedTarget(t *testing.T) {
	if lock, err := Acquire(filepath.Join(t.TempDir(), "state.lock")); lock != nil || !errors.Is(err, ErrProcessLockUnsupported) {
		if lock != nil {
			_ = lock.Close()
		}
		t.Fatalf("Acquire(unsupported target) = (%v, %v), want (nil, ErrProcessLockUnsupported)", lock, err)
	}
}
