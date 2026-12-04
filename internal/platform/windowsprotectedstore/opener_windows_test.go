//go:build windows && cgo && bhg_sqlcipher

package windowsprotectedstore

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestKeyEnvelopeReadbackAndMalformedInput(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, keyFileName)
	blob := []byte("SYNTHETIC-WRAPPED-KEY-BLOB")
	if err := writeKeyEnvelope(path, blob); err != nil {
		t.Fatalf("writeKeyEnvelope(): %v", err)
	}
	got, err := readKeyEnvelope(path)
	if err != nil || !bytes.Equal(got, blob) {
		t.Fatalf("readKeyEnvelope() = %q, %v; want the exact synthetic blob", got, err)
	}
	wipe(got)
	if err := os.WriteFile(filepath.Join(directory, "extra.bin"), []byte("synthetic"), 0o600); err != nil {
		t.Fatalf("write unexpected fixture: %v", err)
	}
	if err := validateVaultDirectoryContents(directory, true); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("validateVaultDirectoryContents(extra file) = %v, want ErrUnsafePath", err)
	}
}

func TestVaultInventoryRequiresDatabaseAndKeyForNewVault(t *testing.T) {
	directory := t.TempDir()
	if err := validateVaultDirectoryContents(directory, false); !errors.Is(err, ErrPartialState) {
		t.Fatalf("validateVaultDirectoryContents(empty staging directory) = %v, want ErrPartialState", err)
	}
	if err := os.WriteFile(filepath.Join(directory, databaseFileName), []byte("synthetic encrypted database"), 0o600); err != nil {
		t.Fatalf("write synthetic database fixture: %v", err)
	}
	if err := validateVaultDirectoryContents(directory, false); !errors.Is(err, ErrPartialState) {
		t.Fatalf("validateVaultDirectoryContents(staging directory without wrapped key) = %v, want ErrPartialState", err)
	}
	if err := os.WriteFile(filepath.Join(directory, keyFileName), []byte("synthetic wrapped key"), 0o600); err != nil {
		t.Fatalf("write synthetic wrapped-key fixture: %v", err)
	}
	if err := validateVaultDirectoryContents(directory, false); err != nil {
		t.Fatalf("validateVaultDirectoryContents(complete synthetic staging directory) = %v, want nil", err)
	}
}

func TestKeyEnvelopeRejectsCorruptLengthAndReparseFiles(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, keyFileName)
	if err := os.WriteFile(path, []byte(keyEnvelopeMagic+"\x20\x00\x00\x00short"), 0o600); err != nil {
		t.Fatalf("write corrupt synthetic envelope: %v", err)
	}
	if _, err := readKeyEnvelope(path); err == nil {
		t.Fatal("readKeyEnvelope(corrupt length) succeeded")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(directory, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Skipf("symlink creation not available in this test account: %v", err)
	}
	if err := verifyRegularSingleLink(link, true); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("verifyRegularSingleLink(reparse point) = %v, want ErrUnsafePath", err)
	}
}

func TestOpenerRejectsNonLocalServiceBeforeCreatingAnyPath(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read current test identity: %v", err)
	}
	if user.User.Sid.String() == "S-1-5-19" {
		t.Skip("LocalService acceptance is exercised by the dedicated service-hosted test")
	}
	root := filepath.Join(t.TempDir(), "must-not-be-created")
	opener := New("S-1-5-21-111111111-222222222-333333333-1001")
	if _, err := opener.OpenProtectedStore(context.Background(), root); !errors.Is(err, ErrWrongIdentity) {
		t.Fatalf("OpenProtectedStore(ordinary process) = %v, want ErrWrongIdentity", err)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("protected data root after identity denial = %v, want no directory created", err)
	}
}
