//go:build windows

package winprobe

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/contract"
)

func TestCurrentUserDPAPIKeyWrapSurvivesFileReopenWithoutPlaintextKey(t *testing.T) {
	key := bytes.Repeat([]byte{0xa5}, contract.ExpectedSyntheticKeyLength)
	defer wipeBytes(key)

	blob, err := ProtectCurrentUser(key)
	if err != nil {
		t.Fatalf("ProtectCurrentUser(synthetic): %v", err)
	}
	defer wipeBytes(blob)
	if bytes.Contains(blob, key) {
		t.Fatal("DPAPI output contains the synthetic plaintext key")
	}

	path := filepath.Join(t.TempDir(), "synthetic-key-envelope.dpapi")
	if err := os.WriteFile(path, blob, 0o600); err != nil {
		t.Fatalf("write synthetic DPAPI envelope: %v", err)
	}
	wipeBytes(blob)

	reopenedBlob, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read synthetic DPAPI envelope after reopen: %v", err)
	}
	defer wipeBytes(reopenedBlob)
	if bytes.Contains(reopenedBlob, key) {
		t.Fatal("persisted DPAPI envelope contains the synthetic plaintext key")
	}
	recovered, err := UnprotectCurrentUser(reopenedBlob)
	if err != nil {
		t.Fatalf("UnprotectCurrentUser(reopened synthetic envelope): %v", err)
	}
	defer wipeBytes(recovered)
	if !bytes.Equal(recovered, key) {
		t.Fatal("reopened DPAPI envelope did not recover the exact synthetic key")
	}
}

func TestCurrentUserDPAPIRejectsMachineScopeAndMalformedState(t *testing.T) {
	if err := contract.ValidateProtectFlags(CryptProtectUIForbidden | CryptProtectLocalMachine); err == nil {
		t.Fatal("DPAPI contract accepted CRYPTPROTECT_LOCAL_MACHINE")
	}
	if err := contract.ValidateProtectFlags(CryptProtectUIForbidden); err != nil {
		t.Fatalf("DPAPI current-user scope contract rejected its required flags: %v", err)
	}

	for _, test := range []struct {
		name string
		blob []byte
	}{
		{name: "empty", blob: nil},
		{name: "truncated", blob: []byte{0x01, 0x02}},
		{name: "oversized", blob: bytes.Repeat([]byte{0x5a}, maxDPAPIBytes+1)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if key, err := UnprotectCurrentUser(test.blob); err == nil {
				wipeBytes(key)
				t.Fatal("UnprotectCurrentUser accepted malformed synthetic state")
			}
		})
	}
}

func TestCurrentUserDPAPIRejectsTamperedEnvelopeWithoutReplacingIt(t *testing.T) {
	key := bytes.Repeat([]byte{0x3c}, contract.ExpectedSyntheticKeyLength)
	defer wipeBytes(key)
	blob, err := ProtectCurrentUser(key)
	if err != nil {
		t.Fatalf("ProtectCurrentUser(synthetic): %v", err)
	}
	defer wipeBytes(blob)

	path := filepath.Join(t.TempDir(), "synthetic-tampered-envelope.dpapi")
	if err := os.WriteFile(path, blob, 0o600); err != nil {
		t.Fatalf("write synthetic DPAPI envelope: %v", err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read synthetic DPAPI envelope: %v", err)
	}
	defer wipeBytes(stored)
	if len(stored) == 0 {
		t.Fatal("DPAPI returned an empty synthetic envelope")
	}
	stored[len(stored)/2] ^= 0x80
	if err := os.WriteFile(path, stored, 0o600); err != nil {
		t.Fatalf("write tampered synthetic DPAPI envelope: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read tampered envelope before unprotect: %v", err)
	}
	defer wipeBytes(before)
	if recovered, err := UnprotectCurrentUser(before); err == nil {
		wipeBytes(recovered)
		t.Fatal("UnprotectCurrentUser accepted a tampered DPAPI envelope")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read tampered envelope after failed unprotect: %v", err)
	}
	defer wipeBytes(after)
	if !bytes.Equal(before, after) {
		t.Fatal("failed unprotect changed or replaced the corrupt envelope")
	}
}
