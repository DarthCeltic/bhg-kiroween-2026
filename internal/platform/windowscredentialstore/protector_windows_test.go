//go:build windows

package windowscredentialstore

import (
	"context"
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

func TestProtectorRequiresLocalServiceAndRejectsOtherProcessIdentity(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read current process identity: %v", err)
	}
	protector := New()
	key := []byte("synthetic-db-key-material-000000")
	if len(key) != DatabaseKeyBytes {
		t.Fatalf("synthetic test key length = %d, want %d", len(key), DatabaseKeyBytes)
	}
	ownerSID := "S-1-5-21-111111111-222222222-333333333-1001"
	if user.User.Sid.String() != localServiceSID {
		if _, err := protector.ProtectForOwner(context.Background(), ownerSID, key); !errors.Is(err, ErrNotLocalService) {
			t.Fatalf("ProtectForOwner(ordinary process) error = %v, want ErrNotLocalService", err)
		}
		if _, err := protector.UnprotectForOwner(context.Background(), ownerSID, []byte("SYNTHETIC-BOGUS-DPAPI-BLOB")); !errors.Is(err, ErrNotLocalService) {
			t.Fatalf("UnprotectForOwner(ordinary process) error = %v, want ErrNotLocalService", err)
		}
		t.Log("current process is not LocalService; key protection was denied before calling DPAPI")
		return
	}
	blob, err := protector.ProtectForOwner(context.Background(), ownerSID, key)
	if err != nil {
		t.Fatalf("ProtectForOwner(LocalService synthetic key): %v", err)
	}
	plain, err := protector.UnprotectForOwner(context.Background(), ownerSID, blob)
	if err != nil {
		t.Fatalf("UnprotectForOwner(LocalService synthetic key): %v", err)
	}
	if string(plain) != string(key) {
		wipe(plain)
		t.Fatal("UnprotectForOwner(LocalService synthetic key) did not recover the exact key")
	}
	wipe(plain)
	if _, err := protector.UnprotectForOwner(context.Background(), "S-1-5-21-111111111-222222222-333333333-1002", blob); !errors.Is(err, ErrLocked) {
		t.Fatalf("UnprotectForOwner(wrong owner) error = %v, want ErrLocked", err)
	}
}

func TestWipeThenReleaseClearsNativeKeyBeforeFreeAndKeepsCallerCopy(t *testing.T) {
	nativePlaintext := []byte("SYNTHETIC-DPAPI-PLAINTEXT-KEY")
	callerCopy := append([]byte(nil), nativePlaintext...)
	released := false
	wipeThenRelease(func() { wipe(nativePlaintext) }, func() {
		for index, value := range nativePlaintext {
			if value != 0 {
				t.Fatalf("native plaintext byte %d = %d at release time, want zero", index, value)
			}
		}
		released = true
	})
	if !released {
		t.Fatal("release callback was not called")
	}
	if string(callerCopy) != "SYNTHETIC-DPAPI-PLAINTEXT-KEY" {
		t.Fatalf("caller-owned copy after native wipe = %q, want preserved copy", callerCopy)
	}
}

func TestWipeDPAPIPlaintextClearsFullLengthAcrossChunks(t *testing.T) {
	plaintext := make([]byte, 8193)
	for index := range plaintext {
		plaintext[index] = 0xA5
	}
	wipeDPAPIPlaintext(&plaintext[0], uint32(len(plaintext)))
	for index, value := range plaintext {
		if value != 0 {
			t.Fatalf("plaintext byte %d = %d after wipe, want zero", index, value)
		}
	}
}
