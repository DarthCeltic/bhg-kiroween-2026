//go:build windows

package winprobe

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type IdentitySnapshot struct {
	UserSID                        string           `json:"user_sid"`
	ServiceSID                     string           `json:"service_sid"`
	ServiceSIDEnabled              bool             `json:"service_sid_enabled_in_token"`
	TokenElevated                  bool             `json:"token_elevated"`
	TokenGroups                    []TokenGroup     `json:"token_groups"`
	TokenPrivileges                []TokenPrivilege `json:"token_privileges_luid_and_attributes"`
	ProfileDirectory               string           `json:"profile_directory,omitempty"`
	ProfileDirectoryExists         bool             `json:"profile_directory_exists"`
	ProfileLookupErrorCode         uint32           `json:"profile_lookup_error_code,omitempty"`
	ProfileDirectoryErrorCode      uint32           `json:"profile_directory_error_code,omitempty"`
	ProfileHiveLoaded              bool             `json:"profile_hive_loaded"`
	ProfileHiveErrorCode           uint32           `json:"profile_hive_error_code,omitempty"`
	DPAPIProtectDirectory          string           `json:"dpapi_protect_directory,omitempty"`
	DPAPIProtectDirectoryExists    bool             `json:"dpapi_protect_directory_exists"`
	DPAPIProtectDirectoryErrorCode uint32           `json:"dpapi_protect_directory_error_code,omitempty"`
}

type TokenGroup struct {
	SID        string `json:"sid"`
	Attributes uint32 `json:"attributes"`
}

type TokenPrivilege struct {
	LUIDLowPart  uint32 `json:"luid_low_part"`
	LUIDHighPart int32  `json:"luid_high_part"`
	Attributes   uint32 `json:"attributes"`
}

// PrivilegeState records whether the current thread's effective token holds
// and has enabled one named Windows privilege.
type PrivilegeState struct {
	Present    bool   `json:"present"`
	Enabled    bool   `json:"enabled"`
	LUIDLow    uint32 `json:"luid_low_part"`
	LUIDHigh   int32  `json:"luid_high_part"`
	Attributes uint32 `json:"attributes"`
}

// CurrentThreadPrivilegeState snapshots one privilege on the effective thread
// token at the point of an access probe. This is diagnostic metadata only.
func CurrentThreadPrivilegeState(name string) (PrivilegeState, error) {
	if name == "" {
		return PrivilegeState{}, fmt.Errorf("privilege name is required")
	}
	name16, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return PrivilegeState{}, fmt.Errorf("encode privilege name: %w", err)
	}
	var want windows.LUID
	if err := windows.LookupPrivilegeValue(nil, name16, &want); err != nil {
		return PrivilegeState{}, fmt.Errorf("look up %s: %w", name, err)
	}
	privileges, err := tokenPrivileges(windows.GetCurrentThreadEffectiveToken())
	if err != nil {
		return PrivilegeState{}, fmt.Errorf("query effective token privileges: %w", err)
	}
	state := PrivilegeState{LUIDLow: want.LowPart, LUIDHigh: want.HighPart}
	for _, privilege := range privileges {
		if privilege.LUIDLowPart != want.LowPart || privilege.LUIDHighPart != want.HighPart {
			continue
		}
		state.Present = true
		state.Attributes = privilege.Attributes
		state.Enabled = privilege.Attributes&windows.SE_PRIVILEGE_ENABLED != 0
		return state, nil
	}
	return state, nil
}

// CurrentProcessCreationFileTime100ns returns the process creation FILETIME
// as 100-nanosecond ticks since 1601 UTC.
func CurrentProcessCreationFileTime100ns() (uint64, error) {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &creation, &exit, &kernel, &user); err != nil {
		return 0, err
	}
	return uint64(creation.HighDateTime)<<32 | uint64(creation.LowDateTime), nil
}

// SnapshotIdentity records only nonsecret identity/profile metadata.
func SnapshotIdentity(serviceSIDText string) (IdentitySnapshot, error) {
	result := IdentitySnapshot{ServiceSID: serviceSIDText}
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return result, fmt.Errorf("query token user: %w", err)
	}
	result.UserSID = user.User.Sid.String()
	result.TokenElevated = token.IsElevated()
	groups, err := token.GetTokenGroups()
	if err != nil {
		return result, fmt.Errorf("query token groups: %w", err)
	}
	result.TokenGroups = make([]TokenGroup, 0, len(groups.AllGroups()))
	for _, group := range groups.AllGroups() {
		result.TokenGroups = append(result.TokenGroups, TokenGroup{SID: group.Sid.String(), Attributes: group.Attributes})
	}
	privileges, err := tokenPrivileges(token)
	if err != nil {
		return result, fmt.Errorf("query token privileges: %w", err)
	}
	result.TokenPrivileges = privileges
	if serviceSIDText != "" {
		serviceSID, sidErr := windows.StringToSid(serviceSIDText)
		if sidErr != nil {
			return result, fmt.Errorf("parse service SID: %w", sidErr)
		}
		result.ServiceSIDEnabled, err = token.IsMember(serviceSID)
		if err != nil {
			return result, fmt.Errorf("query service SID membership: %w", err)
		}
	}
	profileDir, err := token.GetUserProfileDirectory()
	if err != nil {
		result.ProfileLookupErrorCode = NativeErrorCode(err)
		return result, fmt.Errorf("get profile directory: %w", err)
	}
	result.ProfileDirectory = profileDir
	if info, statErr := os.Stat(profileDir); statErr == nil && info.IsDir() {
		result.ProfileDirectoryExists = true
	} else if statErr != nil {
		result.ProfileDirectoryErrorCode = NativeErrorCode(statErr)
	}
	result.DPAPIProtectDirectory = filepath.Join(profileDir, "AppData", "Roaming", "Microsoft", "Protect", result.UserSID)
	if info, statErr := os.Stat(result.DPAPIProtectDirectory); statErr == nil && info.IsDir() {
		result.DPAPIProtectDirectoryExists = true
	} else if statErr != nil {
		result.DPAPIProtectDirectoryErrorCode = NativeErrorCode(statErr)
	}
	key, _ := windows.UTF16PtrFromString(result.UserSID)
	var hive windows.Handle
	if hiveErr := windows.RegOpenKeyEx(windows.HKEY_USERS, key, 0, windows.KEY_READ, &hive); hiveErr == nil {
		result.ProfileHiveLoaded = true
		_ = windows.RegCloseKey(hive)
	} else {
		result.ProfileHiveErrorCode = NativeErrorCode(hiveErr)
	}
	return result, nil
}

func tokenPrivileges(token windows.Token) ([]TokenPrivilege, error) {
	var required uint32
	err := windows.GetTokenInformation(token, windows.TokenPrivileges, nil, 0, &required)
	if err != windows.ERROR_INSUFFICIENT_BUFFER {
		return nil, err
	}
	buffer := make([]byte, required)
	if err := windows.GetTokenInformation(token, windows.TokenPrivileges, &buffer[0], required, &required); err != nil {
		return nil, err
	}
	info := (*windows.Tokenprivileges)(unsafe.Pointer(&buffer[0]))
	result := make([]TokenPrivilege, 0, info.PrivilegeCount)
	for _, privilege := range info.AllPrivileges() {
		result = append(result, TokenPrivilege{
			LUIDLowPart: privilege.Luid.LowPart, LUIDHighPart: privilege.Luid.HighPart,
			Attributes: privilege.Attributes,
		})
	}
	return result, nil
}

// WriteRestrictedEnvelope creates a new file with an explicit service-only DACL.
func WriteRestrictedEnvelope(path, sddl string, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("refusing to write an empty envelope")
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse envelope DACL: %w", err)
	}
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("encode envelope path: %w", err)
	}
	h, err := windows.CreateFile(path16, windows.GENERIC_WRITE, 0, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	writeErr := writeAll(h, data)
	if writeErr == nil {
		writeErr = windows.FlushFileBuffers(h)
	}
	closeErr := windows.CloseHandle(h)
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
}

func writeAll(h windows.Handle, data []byte) error {
	for len(data) > 0 {
		var written uint32
		if err := windows.WriteFile(h, data, &written, nil); err != nil {
			return err
		}
		if written == 0 {
			return fmt.Errorf("WriteFile returned no progress")
		}
		data = data[written:]
	}
	return nil
}

// ObjectSecurityDescriptor reports the observed DACL/owner and ACE count.
func ObjectSecurityDescriptor(path string) (string, uint16, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return "", 0, err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return "", 0, err
	}
	if dacl == nil {
		return sd.String(), 0, fmt.Errorf("envelope has a null DACL")
	}
	return sd.String(), dacl.AceCount, nil
}

// ObjectOwnerSID returns only the observed owner SID for a filesystem object.
func ObjectOwnerSID(path string) (string, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	if sd == nil {
		return "", fmt.Errorf("security query returned no descriptor")
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return "", err
	}
	if owner == nil {
		return "", fmt.Errorf("security descriptor has no owner")
	}
	return owner.String(), nil
}

// CanonicalSecurityDescriptor parses an SDDL descriptor and returns the
// platform's canonical SDDL representation. Windows may render well-known
// SIDs as aliases such as SY, so callers should compare canonical forms rather
// than search for literal SID strings.
func CanonicalSecurityDescriptor(sddl string) (string, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return "", fmt.Errorf("parse security descriptor SDDL: %w", err)
	}
	canonical := sd.String()
	if canonical == "" {
		return "", fmt.Errorf("convert security descriptor to canonical SDDL")
	}
	return canonical, nil
}

// CanonicalDACL returns a canonical SDDL representation of only the DACL and
// its protected-inheritance bit. Windows may set AUTO_INHERITED while applying
// a protected DACL; that bookkeeping bit does not change the ACE policy.
// Ignoring owner and AUTO_INHERITED allows exact ACE comparison without
// conflating descriptor metadata with granted access.
func CanonicalDACL(sddl string) (string, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return "", fmt.Errorf("parse security descriptor SDDL: %w", err)
	}
	dacl, defaulted, err := sd.DACL()
	if err != nil {
		return "", fmt.Errorf("read descriptor DACL: %w", err)
	}
	if dacl == nil {
		return "", fmt.Errorf("security descriptor has a null DACL")
	}
	daclOnly, err := windows.NewSecurityDescriptor()
	if err != nil {
		return "", fmt.Errorf("create DACL-only security descriptor: %w", err)
	}
	if err := daclOnly.SetDACL(dacl, true, defaulted); err != nil {
		return "", fmt.Errorf("copy DACL into comparison descriptor: %w", err)
	}
	control, _, err := sd.Control()
	if err != nil {
		return "", fmt.Errorf("read descriptor control bits: %w", err)
	}
	const daclControl = windows.SE_DACL_PROTECTED
	if err := daclOnly.SetControl(daclControl, control&daclControl); err != nil {
		return "", fmt.Errorf("copy DACL control bits: %w", err)
	}
	selfRelative, err := daclOnly.ToSelfRelative()
	if err != nil {
		return "", fmt.Errorf("convert comparison descriptor to self-relative form: %w", err)
	}
	canonical := selfRelative.String()
	if !strings.HasPrefix(canonical, "D:") {
		return "", fmt.Errorf("convert DACL to canonical SDDL")
	}
	return canonical, nil
}

func CreateRestrictedDirectory(path, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse protected-directory DACL: %w", err)
	}
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("encode protected-directory path: %w", err)
	}
	return windows.CreateDirectory(path16, &sa)
}

// CreateRestrictedDirectoryWithRestorePrivilege creates a directory with the
// supplied owner and protected DACL in the creation call. This avoids a window
// in which a newly created runner-owned directory is exposed before hardening.
func CreateRestrictedDirectoryWithRestorePrivilege(path, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse protected-directory descriptor: %w", err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return fmt.Errorf("read protected-directory owner: %w", err)
	}
	if owner == nil {
		return fmt.Errorf("protected-directory descriptor has no owner")
	}
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("encode protected-directory path: %w", err)
	}
	return withRestorePrivilege(func() error {
		if err := windows.CreateDirectory(path16, &sa); err != nil {
			return err
		}
		return setProtectedOwnerAndDACL(path, owner.String(), sddl)
	})
}

// WriteRestrictedFileWithRestorePrivilege creates a new synthetic file with a
// short-lived write-data grant, replaces that grant with the final DACL while
// retaining a no-write/no-delete sharing handle, then writes and flushes the
// bytes through the already-open handle.
func WriteRestrictedFileWithRestorePrivilege(path, createSDDL, finalSDDL string, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("refusing to create an empty protected file")
	}
	createSD, err := windows.SecurityDescriptorFromString(createSDDL)
	if err != nil {
		return fmt.Errorf("parse protected-file creation descriptor: %w", err)
	}
	finalSD, err := windows.SecurityDescriptorFromString(finalSDDL)
	if err != nil {
		return fmt.Errorf("parse protected-file final descriptor: %w", err)
	}
	owner, _, err := finalSD.Owner()
	if err != nil {
		return fmt.Errorf("read protected-file final owner: %w", err)
	}
	if owner == nil {
		return fmt.Errorf("protected-file final descriptor has no owner")
	}
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("encode protected-file path: %w", err)
	}
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: createSD,
	}
	return withRestorePrivilege(func() error {
		h, err := windows.CreateFile(path16, windows.FILE_WRITE_DATA, windows.FILE_SHARE_READ,
			&sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			return fmt.Errorf("create protected file with bounded write access: %w", err)
		}
		aclErr := setProtectedOwnerAndDACL(path, owner.String(), finalSDDL)
		if aclErr != nil {
			_ = windows.CloseHandle(h)
			return fmt.Errorf("apply final protected-file owner and DACL before writing: %w", aclErr)
		}
		writeErr := writeAll(h, data)
		if writeErr == nil {
			writeErr = windows.FlushFileBuffers(h)
		}
		closeErr := windows.CloseHandle(h)
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
		return nil
	})
}

func CurrentUserSID() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

func SetProtectedDACL(path, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse DACL: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read DACL: %w", err)
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
}

// SetProtectedDACLWithRestorePrivilege changes a disposable runner-owned
// object's DACL while temporarily enabling SeRestorePrivilege. It always
// restores the token's previous privilege state before returning.
func SetProtectedDACLWithRestorePrivilege(path, sddl string) (retErr error) {
	return withRestorePrivilege(func() error { return SetProtectedDACL(path, sddl) })
}

// SetProtectedOwnerAndDACLWithRestorePrivilege assigns the trusted owner and
// protected DACL in one operation while temporarily enabling SeRestorePrivilege.
func SetProtectedOwnerAndDACLWithRestorePrivilege(path, ownerSID, sddl string) error {
	return withRestorePrivilege(func() error {
		return setProtectedOwnerAndDACL(path, ownerSID, sddl)
	})
}

func setProtectedOwnerAndDACL(path, ownerSID, sddl string) error {
	owner, err := windows.StringToSid(ownerSID)
	if err != nil {
		return fmt.Errorf("parse requested protected-object owner: %w", err)
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse owner and DACL descriptor: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("read owner and DACL descriptor: %w", err)
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil)
}

func withRestorePrivilege(apply func() error) (retErr error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return fmt.Errorf("open process token for bounded privilege change: %w", err)
	}
	defer token.Close()
	privilegeName, err := windows.UTF16PtrFromString("SeRestorePrivilege")
	if err != nil {
		return fmt.Errorf("encode SeRestorePrivilege: %w", err)
	}
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, privilegeName, &luid); err != nil {
		return fmt.Errorf("look up SeRestorePrivilege: %w", err)
	}
	newState := windows.Tokenprivileges{PrivilegeCount: 1}
	newState.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
	var previous windows.Tokenprivileges
	var previousLength uint32
	if err := windows.AdjustTokenPrivileges(token, false, &newState, uint32(unsafe.Sizeof(previous)), &previous, &previousLength); err != nil {
		return fmt.Errorf("temporarily enable SeRestorePrivilege: %w", err)
	}
	defer func() {
		if previous.PrivilegeCount == 0 {
			return
		}
		if err := windows.AdjustTokenPrivileges(token, false, &previous, 0, nil, nil); err != nil {
			restoreErr := fmt.Errorf("restore the prior token privilege state: %w", err)
			if retErr == nil {
				retErr = restoreErr
			} else {
				retErr = fmt.Errorf("%w; %v", retErr, restoreErr)
			}
			return
		}
		restored, err := tokenPrivileges(token)
		if err != nil {
			restoreErr := fmt.Errorf("verify restored token privilege state: %w", err)
			if retErr == nil {
				retErr = restoreErr
			} else {
				retErr = fmt.Errorf("%w; %v", retErr, restoreErr)
			}
			return
		}
		if err := verifyTokenPrivilegeState(restored, previous.AllPrivileges()); err != nil {
			restoreErr := fmt.Errorf("verify restored token privilege state: %w", err)
			if retErr == nil {
				retErr = restoreErr
			} else {
				retErr = fmt.Errorf("%w; %v", retErr, restoreErr)
			}
		}
	}()
	if previousLength > uint32(unsafe.Sizeof(previous)) {
		return fmt.Errorf("AdjustTokenPrivileges returned %d bytes for a %d-byte previous-state buffer", previousLength, unsafe.Sizeof(previous))
	}
	privileges, err := tokenPrivileges(token)
	if err != nil {
		return fmt.Errorf("verify temporary SeRestorePrivilege state: %w", err)
	}
	privilegeEnabled := false
	for _, privilege := range privileges {
		if privilege.LUIDLowPart == luid.LowPart && privilege.LUIDHighPart == luid.HighPart &&
			privilege.Attributes&windows.SE_PRIVILEGE_ENABLED != 0 {
			privilegeEnabled = true
			break
		}
	}
	if !privilegeEnabled {
		return fmt.Errorf("SeRestorePrivilege is not available in the runner token")
	}
	return apply()
}

func verifyTokenPrivilegeState(actual []TokenPrivilege, expected []windows.LUIDAndAttributes) error {
	for _, want := range expected {
		found := false
		for _, got := range actual {
			if got.LUIDLowPart != want.Luid.LowPart || got.LUIDHighPart != want.Luid.HighPart {
				continue
			}
			found = true
			if got.Attributes != want.Attributes {
				return fmt.Errorf("privilege LUID %d:%d attributes = 0x%x, want restored 0x%x",
					got.LUIDHighPart, got.LUIDLowPart, got.Attributes, want.Attributes)
			}
			break
		}
		if !found {
			return fmt.Errorf("privilege LUID %d:%d is missing after restoration", want.Luid.HighPart, want.Luid.LowPart)
		}
	}
	return nil
}

// TryOpenRead requests GENERIC_READ without backup semantics or impersonation.
func TryOpenRead(path string) error {
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(path16, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	if err := windows.CloseHandle(h); err != nil {
		return err
	}
	return fmt.Errorf("CreateFileW unexpectedly granted GENERIC_READ")
}

// TryOpenAccess requests an exact access mask without changing the object.
func TryOpenAccess(path string, accessMask uint32) error {
	granted, win32Code, err := OpenAccessProbe(path, accessMask)
	if err != nil {
		return err
	}
	if !granted {
		return windows.Errno(win32Code)
	}
	return fmt.Errorf("CreateFileW unexpectedly granted access mask 0x%08x", accessMask)
}

// OpenAccessProbe attempts one exact CreateFileW access mask and closes any
// successful handle without reading or changing the target. The returned
// error code is the native CreateFileW failure code; a granted handle is
// reported separately so callers can distinguish it from an API failure.
func OpenAccessProbe(path string, accessMask uint32) (granted bool, win32Code uint32, retErr error) {
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, 0, fmt.Errorf("encode access-probe path: %w", err)
	}
	h, err := windows.CreateFile(path16, accessMask,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return false, NativeErrorCode(err), nil
	}
	if err := windows.CloseHandle(h); err != nil {
		return true, 0, fmt.Errorf("close access-probe handle: %w", err)
	}
	return true, 0, nil
}

// OpenVerifiedReadLock opens a file for read with sharing that prevents any
// other process from opening it for write or delete. The caller keeps the file
// open through the protected operation that consumes the pathname.
func OpenVerifiedReadLock(path, expectedSHA256 string) (*os.File, string, error) {
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, "", err
	}
	h, err := windows.CreateFile(path16, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, "", err
	}
	file := os.NewFile(uintptr(h), path)
	if file == nil {
		_ = windows.CloseHandle(h)
		return nil, "", fmt.Errorf("wrap verified service image handle")
	}
	actual, err := HashOpenFile(file)
	if err != nil {
		_ = file.Close()
		return nil, "", fmt.Errorf("hash locked file: %w", err)
	}
	if expectedSHA256 == "" || !strings.EqualFold(actual, expectedSHA256) {
		_ = file.Close()
		return nil, actual, fmt.Errorf("locked file SHA-256 %s does not match expected %s", actual, expectedSHA256)
	}
	return file, actual, nil
}

func SHA256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return HashOpenFile(file)
}

// HashOpenFile hashes the bytes represented by an already-open file handle and
// rewinds it for subsequent hashing or normal reads.
func HashOpenFile(file *os.File) (string, error) {
	if file == nil {
		return "", fmt.Errorf("file handle is nil")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func TryEnumerateDirectory(path string) error {
	_, err := os.ReadDir(path)
	if err == nil {
		return fmt.Errorf("ReadDir unexpectedly enumerated protected directory")
	}
	return err
}

func TryDeleteFile(path string) error {
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.DeleteFile(path16)
}

func TryReplaceFile(path string) error {
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(path16, windows.GENERIC_WRITE, 0, nil,
		windows.CREATE_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	_ = windows.CloseHandle(h)
	return fmt.Errorf("CreateFileW unexpectedly replaced the protected envelope")
}

func TryRemoveDirectory(path string) error {
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.RemoveDirectory(path16); err != nil {
		return err
	}
	return fmt.Errorf("RemoveDirectoryW unexpectedly removed protected directory")
}
