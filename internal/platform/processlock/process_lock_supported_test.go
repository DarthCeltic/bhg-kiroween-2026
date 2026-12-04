//go:build windows || linux || darwin || freebsd || openbsd || netbsd || dragonfly

package processlock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAcquireExcludesSecondOpenAndReleasesOnClose(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "state.lock")

	first, err := Acquire(path)
	if err != nil {
		t.Fatalf("Acquire(%q) = %v, want a held lock", path, err)
	}
	t.Cleanup(func() { _ = first.Close() })

	if second, err := Acquire(path); !errors.Is(err, ErrProcessLockHeld) {
		if second != nil {
			_ = second.Close()
		}
		t.Fatalf("Acquire(%q) while first lock is held = %v, want ErrProcessLockHeld", path, err)
	}

	if err := first.Close(); err != nil {
		t.Fatalf("Lock.Close() = %v, want nil", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Lock.Close() after close = %v, want nil", err)
	}

	second, err := Acquire(path)
	if err != nil {
		t.Fatalf("Acquire(%q) after release = %v, want a new lock", path, err)
	}
	if err := second.Close(); err != nil {
		t.Fatalf("second Lock.Close() = %v, want nil", err)
	}
}
