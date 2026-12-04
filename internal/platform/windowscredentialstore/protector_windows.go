//go:build windows

package windowscredentialstore

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	localServiceSID       = "S-1-5-19"
	protectUIForbidden    = uint32(windows.CRYPTPROTECT_UI_FORBIDDEN)
	maximumDPAPIOutputLen = 64 << 10
)

func protectCurrentServiceUser(key, entropy []byte) ([]byte, error) {
	if len(key) != DatabaseKeyBytes || len(entropy) != 32 {
		return nil, ErrInvalidKey
	}
	if err := requireLocalServiceIdentity(); err != nil {
		return nil, err
	}
	input := windows.DataBlob{Size: uint32(len(key)), Data: &key[0]}
	optionalEntropy := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var output windows.DataBlob
	if err := windows.CryptProtectData(&input, nil, &optionalEntropy, 0, nil, protectUIForbidden, &output); err != nil {
		return nil, fmt.Errorf("%w: current-user DPAPI protect failed: %v", ErrUnavailable, err)
	}
	runtime.KeepAlive(key)
	runtime.KeepAlive(entropy)
	if output.Data == nil || output.Size == 0 || output.Size > maximumDPAPIOutputLen {
		if output.Data != nil {
			windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
		}
		return nil, fmt.Errorf("%w: DPAPI returned an invalid protected blob", ErrUnavailable)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...), nil
}

func unprotectCurrentServiceUser(blob, entropy []byte) ([]byte, error) {
	if len(blob) == 0 || len(blob) > maximumDPAPIOutputLen || len(entropy) != 32 {
		return nil, ErrInvalidKey
	}
	if err := requireLocalServiceIdentity(); err != nil {
		return nil, err
	}
	input := windows.DataBlob{Size: uint32(len(blob)), Data: &blob[0]}
	optionalEntropy := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var output windows.DataBlob
	var description *uint16
	if err := windows.CryptUnprotectData(&input, &description, &optionalEntropy, 0, nil, protectUIForbidden, &output); err != nil {
		return nil, fmt.Errorf("%w: current-user DPAPI unprotect failed: %v", ErrLocked, err)
	}
	runtime.KeepAlive(blob)
	runtime.KeepAlive(entropy)
	if output.Data != nil {
		defer wipeThenRelease(
			func() { wipeDPAPIPlaintext(output.Data, output.Size) },
			func() { windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data))) },
		)
	}
	if description != nil {
		defer windows.LocalFree(windows.Handle(unsafe.Pointer(description)))
	}
	if output.Data == nil || output.Size != DatabaseKeyBytes {
		return nil, ErrInvalidKey
	}
	return append([]byte(nil), unsafe.Slice(output.Data, output.Size)...), nil
}

func requireLocalServiceIdentity() error {
	processUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("%w: read process token identity: %v", ErrUnavailable, err)
	}
	if processUser.User.Sid.String() != localServiceSID {
		return ErrNotLocalService
	}
	effectiveUser, err := windows.GetCurrentThreadEffectiveToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("%w: read effective thread identity: %v", ErrUnavailable, err)
	}
	if effectiveUser.User.Sid.String() != localServiceSID {
		return ErrNotLocalService
	}
	return nil
}

func wipe(value []byte) {
	for index := range value {
		value[index] = 0
	}
}

func wipeDPAPIPlaintext(data *byte, size uint32) {
	const chunkSize = 4096
	for offset := uint32(0); offset < size; {
		length := uint32(chunkSize)
		if remaining := size - offset; remaining < length {
			length = remaining
		}
		chunk := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(data), uintptr(offset))), int(length))
		wipe(chunk)
		offset += length
	}
}

func wipeThenRelease(wipeBuffer, release func()) {
	wipeBuffer()
	release()
}
