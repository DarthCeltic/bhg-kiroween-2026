//go:build windows

package winprobe

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/contract"
	"golang.org/x/sys/windows"
)

const (
	CryptProtectUIForbidden  = uint32(windows.CRYPTPROTECT_UI_FORBIDDEN)
	CryptProtectLocalMachine = uint32(windows.CRYPTPROTECT_LOCAL_MACHINE)
	maxDPAPIBytes            = 1 << 20
)

// ProtectCurrentUser protects one synthetic 32-byte key with DPAPI's default
// current-user scope and forbids UI. It intentionally omits LOCAL_MACHINE.
func ProtectCurrentUser(plaintext []byte) ([]byte, error) {
	if len(plaintext) != contract.ExpectedSyntheticKeyLength {
		return nil, fmt.Errorf("DPAPI input must be exactly %d synthetic key bytes", contract.ExpectedSyntheticKeyLength)
	}
	protectFlags := CryptProtectUIForbidden
	if err := contract.ValidateProtectFlags(protectFlags); err != nil {
		return nil, fmt.Errorf("validate current-user DPAPI flags: %w", err)
	}
	input := windows.DataBlob{Size: uint32(len(plaintext)), Data: &plaintext[0]}
	var output windows.DataBlob
	err := windows.CryptProtectData(&input, nil, nil, 0, nil, protectFlags, &output)
	defer releaseDPAPIOutput(&output)
	if err != nil {
		return nil, err
	}
	protected, err := copyDPAPIOutput(&output)
	if err != nil {
		return nil, err
	}
	return protected, nil
}

// UnprotectCurrentUser unwraps a protected 32-byte synthetic key for the
// calling identity. The returned Go slice belongs to the caller and must be
// wiped when no longer needed; the native plaintext buffer is wiped before
// LocalFree on success and error paths.
func UnprotectCurrentUser(blob []byte) ([]byte, error) {
	if len(blob) == 0 || len(blob) > maxDPAPIBytes {
		return nil, fmt.Errorf("DPAPI blob size is invalid")
	}
	unprotectFlags := CryptProtectUIForbidden
	if err := contract.ValidateUnprotectFlags(unprotectFlags); err != nil {
		return nil, fmt.Errorf("validate current-user DPAPI flags: %w", err)
	}
	input := windows.DataBlob{Size: uint32(len(blob)), Data: &blob[0]}
	var output windows.DataBlob
	var description *uint16
	err := windows.CryptUnprotectData(&input, &description, nil, 0, nil, unprotectFlags, &output)
	defer func() {
		releaseDPAPIOutput(&output)
		if description != nil {
			windows.LocalFree(windows.Handle(unsafe.Pointer(description)))
			description = nil
		}
	}()
	if err != nil {
		return nil, err
	}
	plaintext, err := copyDPAPIOutput(&output)
	if err != nil {
		return nil, err
	}
	if len(plaintext) != contract.ExpectedSyntheticKeyLength {
		wipeBytes(plaintext)
		return nil, fmt.Errorf("DPAPI plaintext must be exactly %d synthetic key bytes", contract.ExpectedSyntheticKeyLength)
	}
	return plaintext, nil
}

func copyDPAPIOutput(output *windows.DataBlob) ([]byte, error) {
	if output == nil || output.Data == nil || output.Size == 0 || output.Size > maxDPAPIBytes {
		return nil, fmt.Errorf("DPAPI returned an invalid output buffer")
	}
	return append([]byte(nil), unsafe.Slice(output.Data, int(output.Size))...), nil
}

func releaseDPAPIOutput(output *windows.DataBlob) {
	if output == nil || output.Data == nil {
		return
	}
	if output.Size > 0 && output.Size <= maxDPAPIBytes {
		wipeBytes(unsafe.Slice(output.Data, int(output.Size)))
	}
	windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	output.Data = nil
	output.Size = 0
}

func wipeBytes(value []byte) {
	clear(value)
	runtime.KeepAlive(value)
}

// NativeErrorCode extracts the Win32 code returned by a syscall wrapper.
func NativeErrorCode(err error) uint32 {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return uint32(errno)
	}
	return 0
}

func SHA256Hex(data []byte) string {
	digest := sha256.Sum256(data)
	return fmt.Sprintf("%x", digest[:])
}
