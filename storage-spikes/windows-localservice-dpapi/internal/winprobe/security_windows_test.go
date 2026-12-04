//go:build windows

package winprobe

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/contract"
	"golang.org/x/sys/windows"
)

func TestVerifyTokenPrivilegeState(t *testing.T) {
	t.Parallel()

	want := []windows.LUIDAndAttributes{{
		Luid:       windows.LUID{LowPart: 7, HighPart: 2},
		Attributes: windows.SE_PRIVILEGE_ENABLED_BY_DEFAULT,
	}}

	tests := []struct {
		name string
		got  []TokenPrivilege
		want string
	}{
		{name: "exact prior state", got: []TokenPrivilege{{LUIDLowPart: 7, LUIDHighPart: 2, Attributes: windows.SE_PRIVILEGE_ENABLED_BY_DEFAULT}}},
		{name: "enabled bit remains changed", got: []TokenPrivilege{{LUIDLowPart: 7, LUIDHighPart: 2, Attributes: windows.SE_PRIVILEGE_ENABLED}}, want: "attributes"},
		{name: "privilege disappeared", got: nil, want: "missing"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := verifyTokenPrivilegeState(test.got, want)
			if test.want == "" && err != nil {
				t.Fatalf("verifyTokenPrivilegeState() error = %v, want nil", err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("verifyTokenPrivilegeState() error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestWriteRestrictedFileSetsDeclaredOwnerAndDACLBeforeReturning(t *testing.T) {
	if !hasTokenPrivilege(t, "SeRestorePrivilege") {
		t.Skip("current token does not contain SeRestorePrivilege; hosted qualification exercises this Windows-only path")
	}
	runnerSID, err := CurrentUserSID()
	if err != nil {
		t.Fatalf("CurrentUserSID() error = %v, want nil", err)
	}
	createDACL := fmt.Sprintf("O:%sD:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;;FA;;;%s)(A;;0x%08x;;;%s)",
		contract.LocalSystemSID, contract.LocalSystemSID, contract.FileWriteDataAccessMask, runnerSID)
	finalDACL := fmt.Sprintf("O:%sD:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;;FA;;;%s)(A;;0x%08x;;;%s)",
		contract.LocalSystemSID, contract.LocalSystemSID, contract.FileReadAccessMask, runnerSID)
	path := filepath.Join(t.TempDir(), "synthetic-protected-image.bin")
	t.Cleanup(func() {
		cleanupDACL := fmt.Sprintf("D:P(A;;FA;;;%s)", runnerSID)
		if err := SetProtectedDACLWithRestorePrivilege(path, cleanupDACL); err == nil {
			_ = os.Remove(path)
		}
	})
	data := []byte("synthetic image bytes")
	if err := WriteRestrictedFileWithRestorePrivilege(path, createDACL, finalDACL, data); err != nil {
		t.Fatalf("WriteRestrictedFileWithRestorePrivilege(%q) error = %v, want nil", path, err)
	}
	gotOwner, err := ObjectOwnerSID(path)
	if err != nil {
		t.Fatalf("ObjectOwnerSID(%q) error = %v, want nil", path, err)
	}
	if !strings.EqualFold(gotOwner, contract.LocalSystemSID) {
		t.Errorf("ObjectOwnerSID(%q) = %q, want LocalSystem SID %s", path, gotOwner, contract.LocalSystemSID)
	}
	gotSDDL, gotACEs, err := ObjectSecurityDescriptor(path)
	if err != nil {
		t.Fatalf("ObjectSecurityDescriptor(%q) error = %v, want nil", path, err)
	}
	gotDACL, err := CanonicalDACL(gotSDDL)
	if err != nil {
		t.Fatalf("CanonicalDACL(observed %q) error = %v, want nil", gotSDDL, err)
	}
	wantDACL, err := CanonicalDACL(finalDACL)
	if err != nil {
		t.Fatalf("CanonicalDACL(expected %q) error = %v, want nil", finalDACL, err)
	}
	if gotACEs != 4 || !strings.EqualFold(gotDACL, wantDACL) {
		t.Errorf("ObjectSecurityDescriptor(%q) = %q with %d ACEs, want %q with 4 ACEs", path, gotDACL, gotACEs, wantDACL)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v, want nil for the read-only runner grant", path, err)
	}
	if string(got) != string(data) {
		t.Errorf("protected file bytes = %q, want %q", got, data)
	}
	if err := TryOpenAccess(path, contract.FileWriteDataAccessMask); NativeErrorCode(err) != contract.AccessDeniedWin32Code {
		t.Errorf("TryOpenAccess(%q, FILE_WRITE_DATA) error = %v, Win32 %d, want ERROR_ACCESS_DENIED (%d)", path, err, NativeErrorCode(err), contract.AccessDeniedWin32Code)
	}
}

func TestWithRestorePrivilegeRestoresPriorStateAfterCallbackError(t *testing.T) {
	if !hasTokenPrivilege(t, "SeRestorePrivilege") {
		t.Skip("current token does not contain SeRestorePrivilege; hosted qualification exercises this Windows-only path")
	}
	before, err := tokenPrivileges(windows.GetCurrentProcessToken())
	if err != nil {
		t.Fatalf("tokenPrivileges(before) error = %v, want nil", err)
	}
	var callbackSawEnabled bool
	wantErr := errors.New("synthetic callback failure")
	gotErr := withRestorePrivilege(func() error {
		privileges, err := tokenPrivileges(windows.GetCurrentProcessToken())
		if err != nil {
			return fmt.Errorf("read callback token privileges: %w", err)
		}
		callbackSawEnabled = tokenPrivilegeEnabled(t, privileges, "SeRestorePrivilege")
		return wantErr
	})
	if !errors.Is(gotErr, wantErr) {
		t.Fatalf("withRestorePrivilege(callback error) = %v, want wrapped %v", gotErr, wantErr)
	}
	if !callbackSawEnabled {
		t.Errorf("withRestorePrivilege callback saw SeRestorePrivilege disabled, want enabled")
	}
	after, err := tokenPrivileges(windows.GetCurrentProcessToken())
	if err != nil {
		t.Fatalf("tokenPrivileges(after) error = %v, want nil", err)
	}
	if gotEnabled := tokenPrivilegeEnabled(t, after, "SeRestorePrivilege"); gotEnabled != tokenPrivilegeEnabled(t, before, "SeRestorePrivilege") {
		t.Errorf("SeRestorePrivilege enabled after callback = %t, want prior state %t", gotEnabled, tokenPrivilegeEnabled(t, before, "SeRestorePrivilege"))
	}
}

func hasTokenPrivilege(t *testing.T, name string) bool {
	t.Helper()
	privileges, err := tokenPrivileges(windows.GetCurrentProcessToken())
	if err != nil {
		t.Fatalf("tokenPrivileges() error = %v, want nil", err)
	}
	_, exists := tokenPrivilegeAttributes(t, privileges, name)
	return exists
}

func tokenPrivilegeEnabled(t *testing.T, privileges []TokenPrivilege, name string) bool {
	t.Helper()
	attributes, exists := tokenPrivilegeAttributes(t, privileges, name)
	return exists && attributes&windows.SE_PRIVILEGE_ENABLED != 0
}

func tokenPrivilegeAttributes(t *testing.T, privileges []TokenPrivilege, name string) (uint32, bool) {
	t.Helper()
	privilegeName, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatalf("UTF16PtrFromString(%q) error = %v, want nil", name, err)
	}
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, privilegeName, &luid); err != nil {
		t.Fatalf("LookupPrivilegeValue(%q) error = %v, want nil", name, err)
	}
	for _, privilege := range privileges {
		if privilege.LUIDLowPart == luid.LowPart && privilege.LUIDHighPart == luid.HighPart {
			return privilege.Attributes, true
		}
	}
	return 0, false
}

func TestCanonicalSecurityDescriptorNormalizesWellKnownSIDAliases(t *testing.T) {
	t.Parallel()

	serviceSID := "S-1-5-80-1-2-3-4-5"
	withSID := "O:" + serviceSID + "D:P(A;;FA;;;S-1-5-18)(A;;FA;;;" + serviceSID + ")"
	withAlias := "O:" + serviceSID + "D:P(A;;FA;;;SY)(A;;FA;;;" + serviceSID + ")"

	gotSID, err := CanonicalSecurityDescriptor(withSID)
	if err != nil {
		t.Fatalf("CanonicalSecurityDescriptor(%q) error = %v, want nil", withSID, err)
	}
	gotAlias, err := CanonicalSecurityDescriptor(withAlias)
	if err != nil {
		t.Fatalf("CanonicalSecurityDescriptor(%q) error = %v, want nil", withAlias, err)
	}
	if !strings.EqualFold(gotAlias, gotSID) {
		t.Errorf("CanonicalSecurityDescriptor(alias) = %q, want SID form %q", gotAlias, gotSID)
	}
}

func TestCanonicalDACLIgnoresOwnerAndNormalizesWellKnownSIDAliases(t *testing.T) {
	t.Parallel()

	withSID := "O:S-1-5-32-544D:P(A;;FA;;;S-1-5-18)(A;;0x001200a9;;;S-1-5-80-1-2-3-4-5)"
	withAliases := "O:BAD:P(A;;FA;;;SY)(A;;0x001200a9;;;S-1-5-80-1-2-3-4-5)"

	gotSID, err := CanonicalDACL(withSID)
	if err != nil {
		t.Fatalf("CanonicalDACL(%q) error = %v, want nil", withSID, err)
	}
	gotAliases, err := CanonicalDACL(withAliases)
	if err != nil {
		t.Fatalf("CanonicalDACL(%q) error = %v, want nil", withAliases, err)
	}
	if !strings.EqualFold(gotAliases, gotSID) {
		t.Errorf("CanonicalDACL(alias) = %q, want SID form %q", gotAliases, gotSID)
	}
}

func TestCanonicalDACLIgnoresWindowsAutoInheritedMetadata(t *testing.T) {
	t.Parallel()

	withoutAutoInherited := "D:P(A;;FA;;;SY)(A;;0x001200a9;;;S-1-5-80-1-2-3-4-5)"
	withAutoInherited := "D:PAI(A;;FA;;;S-1-5-18)(A;;0x001200a9;;;S-1-5-80-1-2-3-4-5)"

	gotWithout, err := CanonicalDACL(withoutAutoInherited)
	if err != nil {
		t.Fatalf("CanonicalDACL(without AUTO_INHERITED) error = %v, want nil", err)
	}
	gotWith, err := CanonicalDACL(withAutoInherited)
	if err != nil {
		t.Fatalf("CanonicalDACL(with AUTO_INHERITED) error = %v, want nil", err)
	}
	if !strings.EqualFold(gotWith, gotWithout) {
		t.Errorf("CanonicalDACL(with AUTO_INHERITED) = %q, want exact ACE policy %q", gotWith, gotWithout)
	}
}
