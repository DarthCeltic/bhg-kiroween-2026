//go:build windows

package spike

import (
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var dpapiEntropy = []byte("BHG protected-storage feasibility spike v1")

func protectCurrentUser(plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, errors.New("cannot protect an empty key")
	}
	in := windows.DataBlob{Size: uint32(len(plaintext)), Data: &plaintext[0]}
	entropy := windows.DataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	name, err := windows.UTF16PtrFromString("BHG protected storage spike")
	if err != nil {
		return nil, err
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, name, &entropy, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	runtime.KeepAlive(plaintext)
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}

func unprotectCurrentUser(ciphertext []byte) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, errors.New("cannot unprotect an empty key blob")
	}
	in := windows.DataBlob{Size: uint32(len(ciphertext)), Data: &ciphertext[0]}
	entropy := windows.DataBlob{Size: uint32(len(dpapiEntropy)), Data: &dpapiEntropy[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, &entropy, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	runtime.KeepAlive(ciphertext)
	plaintext := append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...)
	zero(unsafe.Slice(out.Data, int(out.Size)))
	return plaintext, nil
}
