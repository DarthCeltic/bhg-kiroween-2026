//go:build windows

package windowsisolation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DeriveAppContainerSIDForPackageFamily derives the Windows AppContainer SID
// associated with a package family name. It does not verify that the package
// is installed, signed by BHG, or authorized for production use.
func DeriveAppContainerSIDForPackageFamily(packageFamilyName string) (string, error) {
	packageFamilyName = strings.TrimSpace(packageFamilyName)
	if packageFamilyName == "" || strings.ContainsAny(packageFamilyName, "\x00/\\") {
		return "", errors.New("a valid package family name is required")
	}
	sid, err := deriveAppContainerSID(packageFamilyName)
	if err != nil {
		return "", fmt.Errorf("derive AppContainer SID for package family %q: %w", packageFamilyName, err)
	}
	return sid.String(), nil
}

// AppContainerProfileFolderPath returns the OS-reported AppContainer profile
// folder for a package SID. The path is not confidential from unrelated
// processes running as the same user.
func AppContainerProfileFolderPath(packageSID string) (string, error) {
	return appContainerFolderPath(packageSID)
}

const procThreadAttributeSecurityCapabilities = 0x00020009

const clsctxLocalServer = 0x4

const (
	win32ErrorInsufficientBuffer  = 122
	appModelErrorNoPackage        = 15700
	appContainerProcessOpenAccess = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE | windows.PROCESS_TERMINATE
)

// AppContainerLaunch describes a child process that the broker will launch
// with the supplied AppContainer SID and no capabilities. ExecutablePath must
// be absolute; the child receives a package-scoped Windows environment and
// no broker environment variables or inherited handles.
//
// This is a process-isolation primitive. It does not establish that the SID
// belongs to a signed or installed BHG package.
type AppContainerLaunch struct {
	ExecutablePath  string
	Arguments       []string
	AppContainerSID string
}

type securityCapabilities struct {
	AppContainerSID *windows.SID
	Capabilities    *windows.SIDAndAttributes
	CapabilityCount uint32
	Reserved        uint32
}

// LaunchAppContainerProcess starts an executable with a token restricted to
// the requested AppContainer SID and binds the returned process handle to
// that exact live process. It grants no network, device, or other capability.
func LaunchAppContainerProcess(launch AppContainerLaunch) (*AppContainerProcess, error) {
	if !filepath.IsAbs(launch.ExecutablePath) {
		return nil, errors.New("AppContainer executable path must be absolute")
	}
	if strings.TrimSpace(launch.ExecutablePath) == "" {
		return nil, errors.New("AppContainer executable path is required")
	}
	sid, err := parseAppContainerSID(launch.AppContainerSID)
	if err != nil {
		return nil, err
	}
	executable, err := windows.UTF16PtrFromString(launch.ExecutablePath)
	if err != nil {
		return nil, fmt.Errorf("encode AppContainer executable path: %w", err)
	}
	commandLine, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{launch.ExecutablePath}, launch.Arguments...)))
	if err != nil {
		return nil, fmt.Errorf("encode AppContainer command line: %w", err)
	}
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		return nil, fmt.Errorf("resolve Windows system root: %w", err)
	}
	drive := filepath.VolumeName(root)
	if drive == "" {
		return nil, errors.New("Windows system root has no volume")
	}
	packageData, err := appContainerFolderPath(sid.String())
	if err != nil {
		return nil, fmt.Errorf("resolve AppContainer data directory: %w", err)
	}
	temporaryData := filepath.Join(packageData, "Temp")
	if err := os.MkdirAll(temporaryData, 0o700); err != nil {
		return nil, fmt.Errorf("prepare AppContainer temporary directory: %w", err)
	}
	systemDirectory, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, fmt.Errorf("resolve Windows system directory: %w", err)
	}
	environmentEntries := []string{
		"=" + drive + "=" + systemDirectory,
		"APPDATA=" + packageData,
		"ComSpec=" + filepath.Join(systemDirectory, "cmd.exe"),
		"LOCALAPPDATA=" + packageData,
		"PATH=" + systemDirectory,
		"SystemDrive=" + drive,
		"SystemRoot=" + root,
		"TEMP=" + temporaryData,
		"TMP=" + temporaryData,
		"USERPROFILE=" + packageData,
	}
	sort.Slice(environmentEntries, func(i, j int) bool {
		return strings.ToUpper(strings.SplitN(environmentEntries[i], "=", 2)[0]) < strings.ToUpper(strings.SplitN(environmentEntries[j], "=", 2)[0])
	})
	var environment []uint16
	for _, entry := range environmentEntries {
		encoded, err := windows.UTF16FromString(entry)
		if err != nil {
			return nil, fmt.Errorf("encode minimal AppContainer environment: %w", err)
		}
		environment = append(environment, encoded[:len(encoded)-1]...)
		environment = append(environment, 0)
	}
	// CreateProcessW requires a double-NUL-terminated environment block.
	environment = append(environment, 0)
	workingDirectory, err := windows.UTF16PtrFromString(filepath.Join(root, "System32"))
	if err != nil {
		return nil, fmt.Errorf("encode AppContainer working directory: %w", err)
	}

	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, fmt.Errorf("create AppContainer process attributes: %w", err)
	}
	defer attributes.Delete()
	capabilities := securityCapabilities{AppContainerSID: sid}
	if err := attributes.Update(
		procThreadAttributeSecurityCapabilities,
		unsafe.Pointer(&capabilities),
		unsafe.Sizeof(capabilities),
	); err != nil {
		return nil, fmt.Errorf("set AppContainer process identity: %w", err)
	}

	startup := windows.StartupInfoEx{
		StartupInfo:             windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfoEx{}))},
		ProcThreadAttributeList: attributes.List(),
	}
	var processInfo windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW)
	if err := windows.CreateProcess(
		executable,
		commandLine,
		nil,
		nil,
		false,
		flags,
		&environment[0],
		workingDirectory,
		&startup.StartupInfo,
		&processInfo,
	); err != nil {
		return nil, fmt.Errorf("launch AppContainer process (Windows error %#v): %w", err, err)
	}
	defer windows.CloseHandle(processInfo.Thread)
	defer windows.CloseHandle(processInfo.Process)

	bound, err := BindAppContainerProcess(processInfo.Process, sid.String())
	if err != nil {
		bindErr := fmt.Errorf("verify launched AppContainer process: %w", err)
		if stopErr := stopUnboundProcess(processInfo.Process); stopErr != nil {
			return nil, errors.Join(bindErr, fmt.Errorf("stop process without a verified AppContainer identity: %w", stopErr))
		}
		return nil, bindErr
	}
	return bound, nil
}

// LaunchPackagedAppContainer activates a registered packaged app and binds
// the returned process to the package-family SID. appUserModelID must belong
// to packageFamilyName. To guarantee a fresh process per activation, the
// package manifest must declare SupportsMultipleInstances. The package must
// be installed and run at AppContainer trust level; this function does not
// inspect that manifest property, install, sign, or qualify a package.
func LaunchPackagedAppContainer(packageFamilyName, appUserModelID string, arguments []string) (*AppContainerProcess, error) {
	packageFamilyName = strings.TrimSpace(packageFamilyName)
	if packageFamilyName == "" || strings.ContainsAny(packageFamilyName, "\x00\\/") {
		return nil, errors.New("a valid package family name is required")
	}
	packageSID, err := deriveAppContainerSID(packageFamilyName)
	if err != nil {
		return nil, fmt.Errorf("derive AppContainer SID for package family %q: %w", packageFamilyName, err)
	}
	return launchPackagedAppContainerWithSID(packageFamilyName, appUserModelID, arguments, packageSID)
}

// LaunchPackagedAppContainerWithSID activates a registered packaged app using
// a package-specific AppContainer SID supplied by the trusted caller. The
// activated process is still bound to the exact SID reported by its OS token
// before it is returned. The caller must independently verify the package
// family and the source of the configured SID before using this primitive.
func LaunchPackagedAppContainerWithSID(packageFamilyName, appUserModelID string, arguments []string, packageSIDText string) (*AppContainerProcess, error) {
	packageSID, err := parseAppContainerSID(strings.TrimSpace(packageSIDText))
	if err != nil {
		return nil, fmt.Errorf("validate caller-supplied package SID: %w", err)
	}
	return launchPackagedAppContainerWithSID(packageFamilyName, appUserModelID, arguments, packageSID)
}

func launchPackagedAppContainerWithSID(packageFamilyName, appUserModelID string, arguments []string, packageSID *windows.SID) (*AppContainerProcess, error) {
	packageFamilyName = strings.TrimSpace(packageFamilyName)
	appUserModelID = strings.TrimSpace(appUserModelID)
	if packageFamilyName == "" || strings.ContainsAny(packageFamilyName, "\x00\\/") {
		return nil, errors.New("a valid package family name is required")
	}
	appIDPrefix := packageFamilyName + "!"
	if len(appUserModelID) <= len(appIDPrefix) || !strings.HasPrefix(strings.ToLower(appUserModelID), strings.ToLower(appIDPrefix)) || strings.Contains(appUserModelID[len(appIDPrefix):], "!") {
		return nil, errors.New("application user model ID must belong to the supplied package family")
	}
	argumentLine := windows.ComposeCommandLine(arguments)
	argumentUnits, err := windows.UTF16FromString(argumentLine)
	if err != nil {
		return nil, fmt.Errorf("encode packaged application arguments: %w", err)
	}
	if len(argumentUnits) > 32767 {
		return nil, errors.New("packaged application arguments exceed the Windows command-line limit")
	}
	appID, err := windows.UTF16PtrFromString(appUserModelID)
	if err != nil {
		return nil, fmt.Errorf("encode packaged application user model ID: %w", err)
	}
	argumentsUTF16, err := windows.UTF16PtrFromString(argumentLine)
	if err != nil {
		return nil, fmt.Errorf("encode packaged application arguments: %w", err)
	}
	return activateAndBindAppContainer(appID, argumentsUTF16, packageSID)
}

func currentPackageFamilyName() (string, error) {
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	if err := kernel32.Load(); err != nil {
		return "", fmt.Errorf("load package identity API: %w", err)
	}
	getFamilyName := kernel32.NewProc("GetCurrentPackageFamilyName")
	if err := getFamilyName.Find(); err != nil {
		return "", fmt.Errorf("resolve GetCurrentPackageFamilyName: %w", err)
	}
	query := func(length *uint32, family []uint16) uint32 {
		var familyPointer uintptr
		if len(family) > 0 {
			familyPointer = uintptr(unsafe.Pointer(&family[0]))
		}
		result, _, _ := getFamilyName.Call(uintptr(unsafe.Pointer(length)), familyPointer)
		runtime.KeepAlive(family)
		return uint32(result)
	}
	return packageFamilyNameFromQuery(query)
}

func packageFamilyNameFromQuery(query func(*uint32, []uint16) uint32) (string, error) {
	if query == nil {
		return "", errors.New("package identity query is unavailable")
	}
	length := uint32(0)
	result := query(&length, nil)
	switch result {
	case appModelErrorNoPackage:
		return "", errors.New("process has no package identity")
	case win32ErrorInsufficientBuffer:
	default:
		return "", fmt.Errorf("query package family name returned Windows error %d", result)
	}
	if length < 2 || length > 256 {
		return "", fmt.Errorf("Windows returned an invalid package family length %d", length)
	}
	buffer := make([]uint16, length)
	result = query(&length, buffer)
	runtime.KeepAlive(buffer)
	if result != 0 {
		return "", fmt.Errorf("read package family name returned Windows error %d", result)
	}
	family := windows.UTF16ToString(buffer)
	if family == "" || len(family) > 255 {
		return "", errors.New("Windows returned an empty or oversized package family name")
	}
	return family, nil
}

func packageSIDFromTokenGroups(groups []windows.SIDAndAttributes) (string, error) {
	const (
		allApplicationPackagesSID           = "S-1-15-2-1"
		allRestrictedApplicationPackagesSID = "S-1-15-2-2"
	)
	var candidates []string
	for _, group := range groups {
		if group.Sid == nil || !group.Sid.IsValid() || group.Attributes&windows.SE_GROUP_ENABLED == 0 || group.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY != 0 {
			continue
		}
		value := group.Sid.String()
		if !strings.HasPrefix(value, "S-1-15-2-") || strings.EqualFold(value, allApplicationPackagesSID) || strings.EqualFold(value, allRestrictedApplicationPackagesSID) {
			continue
		}
		candidates = append(candidates, value)
	}
	if len(candidates) != 1 {
		return "", fmt.Errorf("current package token contains %d enabled package SID candidates; exactly one is required", len(candidates))
	}
	sid, err := parseAppContainerSID(candidates[0])
	if err != nil {
		return "", err
	}
	return sid.String(), nil
}

func activateAndBindAppContainer(appUserModelID, arguments *uint16, packageSID *windows.SID) (*AppContainerProcess, error) {
	// COM apartment ownership is thread-affine. Keep activation, process-handle
	// acquisition, and COM teardown on one OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	ole32 := windows.NewLazySystemDLL("ole32.dll")
	coInitialize := ole32.NewProc("CoInitializeEx")
	coUninitialize := ole32.NewProc("CoUninitialize")
	coCreateInstance := ole32.NewProc("CoCreateInstance")
	for _, proc := range []*windows.LazyProc{coInitialize, coUninitialize, coCreateInstance} {
		if err := proc.Find(); err != nil {
			return nil, fmt.Errorf("resolve Windows package activation API: %w", err)
		}
	}
	initialized, _, _ := coInitialize.Call(0, windows.COINIT_APARTMENTTHREADED)
	if int32(initialized) < 0 {
		return nil, fmt.Errorf("initialize package activation COM apartment (HRESULT %#08x)", uint32(initialized))
	}
	defer coUninitialize.Call()

	classID, err := windows.GUIDFromString("{45BA127D-10A8-46EA-8AB7-56EA9078943C}")
	if err != nil {
		return nil, fmt.Errorf("parse Windows application activation manager class ID: %w", err)
	}
	interfaceID, err := windows.GUIDFromString("{2E941141-7F97-4756-BA1D-9DECDE894A3D}")
	if err != nil {
		return nil, fmt.Errorf("parse Windows application activation manager interface ID: %w", err)
	}
	var activationManager unsafe.Pointer
	result, _, _ := coCreateInstance.Call(
		uintptr(unsafe.Pointer(&classID)),
		0,
		clsctxLocalServer,
		uintptr(unsafe.Pointer(&interfaceID)),
		uintptr(unsafe.Pointer(&activationManager)),
	)
	runtime.KeepAlive(classID)
	runtime.KeepAlive(interfaceID)
	if int32(result) < 0 {
		return nil, fmt.Errorf("create Windows application activation manager (HRESULT %#08x)", uint32(result))
	}
	if activationManager == nil {
		return nil, errors.New("Windows application activation manager returned a null interface")
	}
	defer releaseCOMObject(activationManager)

	vtable := *(*unsafe.Pointer)(activationManager)
	activateApplication := *(*uintptr)(unsafe.Add(vtable, 3*unsafe.Sizeof(uintptr(0))))
	var pid uint32
	result, _, _ = syscall.SyscallN(
		activateApplication,
		uintptr(activationManager),
		uintptr(unsafe.Pointer(appUserModelID)),
		uintptr(unsafe.Pointer(arguments)),
		0,
		uintptr(unsafe.Pointer(&pid)),
	)
	runtime.KeepAlive(appUserModelID)
	runtime.KeepAlive(arguments)
	if int32(result) < 0 {
		return nil, fmt.Errorf("activate packaged AppContainer application (HRESULT %#08x)", uint32(result))
	}
	if pid == 0 {
		return nil, errors.New("package activation returned an empty process ID")
	}
	process, err := windows.OpenProcess(appContainerProcessOpenAccess, false, pid)
	if err != nil {
		var code syscall.Errno
		win32Code := uint32(0)
		if errors.As(err, &code) {
			win32Code = uint32(code)
		}
		return nil, fmt.Errorf("open activated package process %d with access_mask=0x%08x win32_error=%d: %w", pid, appContainerProcessOpenAccess, win32Code, err)
	}
	defer windows.CloseHandle(process)
	bound, err := BindAppContainerProcess(process, packageSID.String())
	if err != nil {
		bindErr := fmt.Errorf("verify activated package process %d: %w", pid, err)
		if stopErr := stopUnboundProcess(process); stopErr != nil {
			return nil, errors.Join(bindErr, fmt.Errorf("stop package process without verified identity: %w", stopErr))
		}
		return nil, bindErr
	}
	return bound, nil
}

func releaseCOMObject(object unsafe.Pointer) {
	if object == nil {
		return
	}
	vtable := *(*unsafe.Pointer)(object)
	release := *(*uintptr)(unsafe.Add(vtable, 2*unsafe.Sizeof(uintptr(0))))
	_, _, _ = syscall.SyscallN(release, uintptr(object))
}

func deriveAppContainerSID(profileName string) (*windows.SID, error) {
	name, err := windows.UTF16PtrFromString(profileName)
	if err != nil {
		return nil, fmt.Errorf("encode package family name: %w", err)
	}
	deriveSID := windows.NewLazySystemDLL("userenv.dll").NewProc("DeriveAppContainerSidFromAppContainerName")
	if err := deriveSID.Find(); err != nil {
		return nil, fmt.Errorf("resolve DeriveAppContainerSidFromAppContainerName: %w", err)
	}
	var sidPointer unsafe.Pointer
	result, _, callErr := deriveSID.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&sidPointer)))
	runtime.KeepAlive(name)
	if int32(result) < 0 {
		return nil, fmt.Errorf("derive AppContainer SID (HRESULT %#08x): %w", uint32(result), callErr)
	}
	if sidPointer == nil {
		return nil, fmt.Errorf("derive AppContainer SID returned a null SID pointer (HRESULT %#08x)", uint32(result))
	}
	sid := (*windows.SID)(sidPointer)
	sidText := sid.String()
	freeErr := windows.FreeSid(sid)
	if sidText == "" {
		return nil, errors.Join(errors.New("derive AppContainer SID could not be converted to canonical SID text"), freeErr)
	}
	if freeErr != nil {
		return nil, fmt.Errorf("free derived AppContainer SID: %w", freeErr)
	}
	parsedSID, err := parseAppContainerSID(sidText)
	if err != nil {
		return nil, err
	}
	return parsedSID, nil
}

func stopUnboundProcess(process windows.Handle) error {
	state, err := windows.WaitForSingleObject(process, 0)
	if err != nil {
		return fmt.Errorf("check unbound AppContainer process: %w", err)
	}
	if state == uint32(windows.WAIT_TIMEOUT) {
		if err := windows.TerminateProcess(process, 1); err != nil {
			state, waitErr := windows.WaitForSingleObject(process, 0)
			if waitErr != nil || state != windows.WAIT_OBJECT_0 {
				return errors.Join(fmt.Errorf("terminate unbound AppContainer process: %w", err), waitErr)
			}
		} else {
			state, err = windows.WaitForSingleObject(process, windows.INFINITE)
			if err != nil {
				return fmt.Errorf("wait for unbound AppContainer process termination: %w", err)
			}
		}
	}
	if state != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("unbound AppContainer process did not exit (wait state %#x)", state)
	}
	return nil
}

func appContainerFolderPath(packageSID string) (string, error) {
	sid, err := parseAppContainerSID(packageSID)
	if err != nil {
		return "", err
	}
	sidString, err := windows.UTF16PtrFromString(sid.String())
	if err != nil {
		return "", fmt.Errorf("encode AppContainer SID: %w", err)
	}
	userenv := windows.NewLazySystemDLL("userenv.dll")
	getFolder := userenv.NewProc("GetAppContainerFolderPath")
	if err := getFolder.Find(); err != nil {
		return "", fmt.Errorf("resolve GetAppContainerFolderPath: %w", err)
	}
	var path *uint16
	result, _, callErr := getFolder.Call(uintptr(unsafe.Pointer(sidString)), uintptr(unsafe.Pointer(&path)))
	if result != 0 {
		return "", fmt.Errorf("get AppContainer data directory failed (HRESULT %#x): %v", uint32(result), callErr)
	}
	if path == nil {
		return "", errors.New("GetAppContainerFolderPath returned an empty path")
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	folder := windows.UTF16PtrToString(path)
	if folder == "" || !filepath.IsAbs(folder) {
		return "", errors.New("GetAppContainerFolderPath returned a non-absolute path")
	}
	return folder, nil
}

// Wait waits for the exact process retained by this binding. Cancellation
// leaves the process running; callers remain responsible for its lifecycle.
func (p *AppContainerProcess) Wait(ctx context.Context) (uint32, error) {
	if p == nil {
		return 0, errors.New("AppContainer process binding is required")
	}
	if ctx == nil {
		return 0, errors.New("wait context is required")
	}
	for {
		p.mu.RLock()
		process := p.process
		if process == 0 || process == windows.InvalidHandle {
			p.mu.RUnlock()
			return 0, errors.New("AppContainer process binding is closed")
		}
		state, err := windows.WaitForSingleObject(process, 0)
		if err != nil {
			p.mu.RUnlock()
			return 0, fmt.Errorf("check AppContainer process state: %w", err)
		}
		if state == windows.WAIT_OBJECT_0 {
			var exitCode uint32
			if err := windows.GetExitCodeProcess(process, &exitCode); err != nil {
				p.mu.RUnlock()
				return 0, fmt.Errorf("read AppContainer process exit code: %w", err)
			}
			p.mu.RUnlock()
			return exitCode, nil
		}
		if state != uint32(windows.WAIT_TIMEOUT) {
			p.mu.RUnlock()
			return 0, fmt.Errorf("unexpected AppContainer process wait state %#x", state)
		}
		p.mu.RUnlock()

		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}
