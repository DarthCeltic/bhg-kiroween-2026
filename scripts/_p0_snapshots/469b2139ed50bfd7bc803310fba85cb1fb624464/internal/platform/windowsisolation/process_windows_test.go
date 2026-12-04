//go:build windows

package windowsisolation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestPackageSIDFromTokenGroups(t *testing.T) {
	newGroup := func(value string, attributes uint32) windows.SIDAndAttributes {
		t.Helper()
		sid, err := windows.StringToSid(value)
		if err != nil {
			t.Fatalf("parse test SID %q: %v", value, err)
		}
		return windows.SIDAndAttributes{Sid: sid, Attributes: attributes}
	}

	tests := []struct {
		name    string
		groups  []windows.SIDAndAttributes
		wantSID string
		wantErr string
	}{
		{
			name: "unique enabled package SID",
			groups: []windows.SIDAndAttributes{
				newGroup("S-1-5-21-100-200-300-1001", windows.SE_GROUP_ENABLED),
				newGroup("S-1-15-2-1", windows.SE_GROUP_ENABLED),
				newGroup("S-1-15-2-2", windows.SE_GROUP_ENABLED),
				newGroup("S-1-15-2-12345-67890-22222", windows.SE_GROUP_ENABLED),
			},
			wantSID: "S-1-15-2-12345-67890-22222",
		},
		{
			name: "no enabled package SID",
			groups: []windows.SIDAndAttributes{
				newGroup("S-1-15-2-12345-67890-22222", 0),
				newGroup("S-1-15-2-1", windows.SE_GROUP_ENABLED),
			},
			wantErr: "contains 0 enabled package SID candidates",
		},
		{
			name: "ambiguous package SIDs fail closed",
			groups: []windows.SIDAndAttributes{
				newGroup("S-1-15-2-12345-67890-22222", windows.SE_GROUP_ENABLED),
				newGroup("S-1-15-2-34567-89012-33333", windows.SE_GROUP_ENABLED),
			},
			wantErr: "contains 2 enabled package SID candidates",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := packageSIDFromTokenGroups(test.groups)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("packageSIDFromTokenGroups() error = %v, want text %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("packageSIDFromTokenGroups() error = %v", err)
			}
			if got != test.wantSID {
				t.Fatalf("packageSIDFromTokenGroups() = %q, want %q", got, test.wantSID)
			}
		})
	}
}

func TestPackageFamilyNameFromQuery(t *testing.T) {
	want := "DarthCeltic.BHG_abcdef"
	calls := 0
	query := func(length *uint32, family []uint16) uint32 {
		calls++
		if len(family) == 0 {
			*length = uint32(len(utf16.Encode([]rune(want))) + 1)
			return win32ErrorInsufficientBuffer
		}
		encoded := utf16.Encode([]rune(want + "\x00"))
		if uint32(len(encoded)) > *length {
			return win32ErrorInsufficientBuffer
		}
		copy(family, encoded)
		return 0
	}

	got, err := packageFamilyNameFromQuery(query)
	if err != nil || got != want || calls != 2 {
		t.Fatalf("packageFamilyNameFromQuery() = (%q, %v), calls=%d; want (%q, nil), calls=2", got, err, calls, want)
	}
}

func TestPackageFamilyNameFromQueryRejectsMissingOrMalformedIdentity(t *testing.T) {
	tests := []struct {
		name  string
		query func(*uint32, []uint16) uint32
		want  string
	}{
		{name: "nil query", want: "query is unavailable"},
		{name: "unpackaged process", query: func(*uint32, []uint16) uint32 { return appModelErrorNoPackage }, want: "no package identity"},
		{name: "unexpected first result", query: func(*uint32, []uint16) uint32 { return 5 }, want: "returned Windows error 5"},
		{name: "invalid required length", query: func(length *uint32, _ []uint16) uint32 {
			*length = 257
			return win32ErrorInsufficientBuffer
		}, want: "invalid package family length"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := packageFamilyNameFromQuery(test.query)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("packageFamilyNameFromQuery() = (%q, %v), want error containing %q", got, err, test.want)
			}
		})
	}
}

func TestCurrentPackageFamilyNameUsesSupportedProcessAPI(t *testing.T) {
	family, err := currentPackageFamilyName()
	if err == nil {
		if family == "" {
			t.Fatal("currentPackageFamilyName() returned an empty identity")
		}
		return
	}
	if !strings.Contains(err.Error(), "no package identity") {
		t.Fatalf("currentPackageFamilyName() error = %v, want an OS-reported identity or the documented no-package result", err)
	}
}

func TestLaunchAppContainerProcessValidatesInput(t *testing.T) {
	tests := []struct {
		name   string
		launch AppContainerLaunch
		want   string
	}{
		{
			name: "relative executable path",
			launch: AppContainerLaunch{
				ExecutablePath:  `cmd.exe`,
				AppContainerSID: testPackageSID,
			},
			want: "must be absolute",
		},
		{
			name: "ordinary user SID",
			launch: AppContainerLaunch{
				ExecutablePath:  filepath.Join(t.TempDir(), "missing.exe"),
				AppContainerSID: "S-1-5-21-100-200-300-1001",
			},
			want: ErrInvalidAppContainerSID.Error(),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			process, err := LaunchAppContainerProcess(test.launch)
			if process != nil {
				if closeErr := process.Close(); closeErr != nil {
					t.Errorf("close unexpected process binding: %v", closeErr)
				}
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("LaunchAppContainerProcess error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestLaunchPackagedAppContainerValidatesIdentity(t *testing.T) {
	tests := []struct {
		name              string
		packageFamilyName string
		appUserModelID    string
		want              string
	}{
		{name: "missing package family", appUserModelID: "BHG.Package_123!App", want: "valid package family name"},
		{name: "invalid package family", packageFamilyName: `BHG\Package_123`, appUserModelID: `BHG\Package_123!App`, want: "valid package family name"},
		{name: "different package family", packageFamilyName: "BHG.Package_123", appUserModelID: "Other.Package_123!App", want: "must belong to the supplied package family"},
		{name: "empty app identifier", packageFamilyName: "BHG.Package_123", appUserModelID: "BHG.Package_123!", want: "must belong to the supplied package family"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			process, err := LaunchPackagedAppContainer(test.packageFamilyName, test.appUserModelID, nil)
			if process != nil {
				if closeErr := process.Close(); closeErr != nil {
					t.Errorf("close unexpected packaged process: %v", closeErr)
				}
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("LaunchPackagedAppContainer(%q, %q) error = %v, want text %q", test.packageFamilyName, test.appUserModelID, err, test.want)
			}
		})
	}
}

func TestAppContainerWaitHonorsCancellation(t *testing.T) {
	packageSID := createTestAppContainerProfile(t)
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		t.Fatal(err)
	}
	process, err := LaunchAppContainerProcess(AppContainerLaunch{
		ExecutablePath:  filepath.Join(root, "System32", "cmd.exe"),
		Arguments:       []string{"/d", "/c", "timeout /t 2 /nobreak >nul"},
		AppContainerSID: packageSID,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := process.Wait(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("wait for cancellation probe cleanup: %v", err)
		}
		if err := process.Close(); err != nil {
			t.Errorf("close cancellation probe binding: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := process.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait cancellation error = %v, want deadline exceeded", err)
	}
	if process.PID() == 0 {
		t.Fatal("AppContainer process binding lost PID after wait cancellation")
	}
	state, err := windows.WaitForSingleObject(process.process, 0)
	if err != nil {
		t.Fatalf("check AppContainer process after wait cancellation: %v", err)
	}
	if state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("AppContainer process state after wait cancellation = %#x, want WAIT_TIMEOUT while process remains live", state)
	}
	completed, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	if _, err := process.Wait(completed); err != nil {
		t.Fatalf("wait for AppContainer process completion: %v", err)
	}
}

func TestAppContainerLaunchDoesNotInheritBrokerEnvironment(t *testing.T) {
	packageSID := createTestAppContainerProfile(t)
	key := "BHG_TEST_BROKER_SECRET_SENTINEL"
	previous, existed := os.LookupEnv(key)
	if err := os.Setenv(key, "synthetic-secret-sentinel"); err != nil {
		t.Fatalf("set synthetic broker environment sentinel: %v", err)
	}
	t.Cleanup(func() {
		if existed {
			if err := os.Setenv(key, previous); err != nil {
				t.Errorf("restore test environment sentinel: %v", err)
			}
		} else if err := os.Unsetenv(key); err != nil {
			t.Errorf("remove test environment sentinel: %v", err)
		}
	})

	root, err := windows.GetWindowsDirectory()
	if err != nil {
		t.Fatal(err)
	}
	process, err := LaunchAppContainerProcess(AppContainerLaunch{
		ExecutablePath:  filepath.Join(root, "System32", "cmd.exe"),
		Arguments:       []string{"/d", "/c", "if defined " + key + " exit /b 9 & timeout /t 1 /nobreak >nul"},
		AppContainerSID: packageSID,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := process.Close(); err != nil {
			t.Errorf("close AppContainer environment probe: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	exitCode, err := process.Wait(ctx)
	if err != nil {
		t.Fatalf("wait for AppContainer environment probe: %v", err)
	}
	if exitCode != 0 {
		t.Fatalf("AppContainer inherited broker environment sentinel (child exit code %d)", exitCode)
	}
}

func createTestAppContainerProfile(t *testing.T) string {
	t.Helper()
	profileNameText := fmt.Sprintf("BHGIsolationTest_%d_%d", os.Getpid(), time.Now().UnixNano())
	profileName, err := windows.UTF16PtrFromString(profileNameText)
	if err != nil {
		t.Fatal(err)
	}
	displayName, err := windows.UTF16PtrFromString("BHG process isolation test")
	if err != nil {
		t.Fatal(err)
	}
	description, err := windows.UTF16PtrFromString("Temporary synthetic AppContainer profile for a BHG component test")
	if err != nil {
		t.Fatal(err)
	}
	userenv := windows.NewLazySystemDLL("userenv.dll")
	createProfile := userenv.NewProc("CreateAppContainerProfile")
	if err := createProfile.Find(); err != nil {
		t.Fatalf("resolve CreateAppContainerProfile: %v", err)
	}
	deleteProfile := userenv.NewProc("DeleteAppContainerProfile")
	if err := deleteProfile.Find(); err != nil {
		t.Fatalf("resolve DeleteAppContainerProfile: %v", err)
	}
	var sid *windows.SID
	result, _, callErr := createProfile.Call(
		uintptr(unsafe.Pointer(profileName)),
		uintptr(unsafe.Pointer(displayName)),
		uintptr(unsafe.Pointer(description)),
		0,
		0,
		uintptr(unsafe.Pointer(&sid)),
	)
	if result != 0 {
		t.Fatalf("create temporary AppContainer profile failed (HRESULT %#x): %v", uint32(result), callErr)
	}
	t.Cleanup(func() {
		result, _, callErr := deleteProfile.Call(uintptr(unsafe.Pointer(profileName)))
		if result != 0 {
			t.Errorf("delete temporary AppContainer profile failed (HRESULT %#x): %v", uint32(result), callErr)
		}
	})
	if sid == nil || !sid.IsValid() {
		if sid != nil {
			_ = windows.FreeSid(sid)
		}
		t.Fatal("CreateAppContainerProfile returned an invalid SID")
	}
	packageSID := sid.String()
	if err := windows.FreeSid(sid); err != nil {
		t.Fatalf("free temporary AppContainer SID: %v", err)
	}
	derivedSID, err := deriveAppContainerSID(profileNameText)
	if err != nil {
		t.Fatalf("deriveAppContainerSID(%q) for a created profile: %v", profileNameText, err)
	}
	if got := derivedSID.String(); got != packageSID {
		t.Fatalf("deriveAppContainerSID(%q) = %q, want created profile SID %q", profileNameText, got, packageSID)
	}
	return packageSID
}
