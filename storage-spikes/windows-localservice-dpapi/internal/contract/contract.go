package contract

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	LocalServiceSID            = "S-1-5-19"
	LocalSystemSID             = "S-1-5-18"
	CryptProtectUIForbidden    = uint32(0x00000001)
	CryptProtectLocalMachine   = uint32(0x00000004)
	ExpectedProtectFlags       = CryptProtectUIForbidden
	ExpectedUnprotectFlags     = CryptProtectUIForbidden
	ServiceSIDTypeUnrestricted = uint32(0x00000001)
	AccessDeniedWin32Code      = uint32(5)
	ExpectedSyntheticKeyLength = 32
	EvidenceSchemaVersion      = 2
	// QualificationSchemaVersion tracks the runner manifest independently of service receipts.
	QualificationSchemaVersion   = 5
	GenericReadAccessMask        = uint32(0x80000000)
	GenericWriteAccessMask       = uint32(0x40000000)
	FileReadExecuteAccessMask    = uint32(0x001200a9)
	FileReadAccessMask           = uint32(0x00120089)
	FileWriteDataAccessMask      = uint32(0x00000002)
	FileListDirectoryAccessMask  = uint32(0x00000001)
	DeleteAccessMask             = uint32(0x00010000)
	WriteDACLAccessMask          = uint32(0x00040000)
	WriteOwnerAccessMask         = uint32(0x00080000)
	FileDeleteChildAccessMask    = uint32(0x00000040)
	SharedControllerAccessMask   = uint32(0x001201bb)
	ExpectedServiceAccountName   = `NT AUTHORITY\LocalService`
	DefaultCurrentUserDPAPIScope = "CurrentUser/default"
	QualificationStatePrefix     = "bhg-localservice-dpapi-state-"
	QualificationParentPrefix    = "bhg-localservice-dpapi-parent-"
	QualificationEvidenceName    = "bhg-localservice-dpapi-evidence"
	QualificationParentDenyMask  = DeleteAccessMask | FileDeleteChildAccessMask | WriteDACLAccessMask | WriteOwnerAccessMask
)

// ValidateQualificationPaths restricts destructive cleanup to a fresh state
// directory beneath a dedicated parent and a separate evidence directory.
func ValidateQualificationPaths(tempRoot, stateDir, evidenceDir string) (string, string, error) {
	if tempRoot == "" || stateDir == "" || evidenceDir == "" {
		return "", "", fmt.Errorf("temporary root, state directory, and evidence directory are required")
	}
	root, err := filepath.Abs(tempRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve temporary root: %w", err)
	}
	root = filepath.Clean(root)
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", "", fmt.Errorf("inspect temporary root: %w", err)
	}
	if !rootInfo.IsDir() {
		return "", "", fmt.Errorf("temporary root is not a directory")
	}

	state, err := filepath.Abs(stateDir)
	if err != nil {
		return "", "", fmt.Errorf("resolve state directory: %w", err)
	}
	evidence, err := filepath.Abs(evidenceDir)
	if err != nil {
		return "", "", fmt.Errorf("resolve evidence directory: %w", err)
	}
	state = filepath.Clean(state)
	evidence = filepath.Clean(evidence)

	stateParent := filepath.Dir(state)
	parentRelative, err := filepath.Rel(root, stateParent)
	if err != nil || filepath.Dir(parentRelative) != "." || !strings.HasPrefix(filepath.Base(parentRelative), QualificationParentPrefix) {
		return "", "", fmt.Errorf("state parent must be a dedicated direct child of the temporary root")
	}
	parentSuffix := strings.TrimPrefix(filepath.Base(parentRelative), QualificationParentPrefix)
	if parentSuffix == "" || !isSafePathSuffix(parentSuffix) {
		return "", "", fmt.Errorf("state parent suffix must contain only letters, digits, and hyphens")
	}
	stateRelative, err := filepath.Rel(stateParent, state)
	if err != nil || filepath.Dir(stateRelative) != "." || !strings.HasPrefix(filepath.Base(stateRelative), QualificationStatePrefix) {
		return "", "", fmt.Errorf("state directory must be a dedicated direct child of its parent")
	}
	stateSuffix := strings.TrimPrefix(filepath.Base(stateRelative), QualificationStatePrefix)
	if stateSuffix == "" || !isSafePathSuffix(stateSuffix) {
		return "", "", fmt.Errorf("state directory suffix must contain only letters, digits, and hyphens")
	}
	evidenceRelative, err := filepath.Rel(root, evidence)
	if err != nil || filepath.Dir(evidenceRelative) != "." || !strings.EqualFold(filepath.Base(evidenceRelative), QualificationEvidenceName) {
		return "", "", fmt.Errorf("evidence directory must be the dedicated direct child of the temporary root")
	}
	if strings.EqualFold(stateParent, evidence) || strings.EqualFold(state, evidence) {
		return "", "", fmt.Errorf("state parent, state, and evidence directories must be distinct")
	}
	if err := requireAbsent(stateParent); err != nil {
		return "", "", fmt.Errorf("state parent directory must be new: %w", err)
	}
	if err := requireAbsent(state); err != nil {
		return "", "", fmt.Errorf("state directory must be new: %w", err)
	}
	if err := requireAbsent(evidence); err != nil {
		return "", "", fmt.Errorf("evidence directory must be new: %w", err)
	}
	return state, evidence, nil
}

func isSafePathSuffix(value string) bool {
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

func requireAbsent(path string) error {
	_, err := os.Lstat(path)
	if err == nil {
		return fmt.Errorf("path already exists")
	}
	if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ValidateServiceSID accepts the per-service SID form assigned by SCM.
func ValidateServiceSID(sid string) error {
	if !strings.HasPrefix(sid, "S-1-5-80-") {
		return fmt.Errorf("service SID must use the S-1-5-80- prefix")
	}
	parts := strings.Split(sid, "-")
	if len(parts) != 9 {
		return fmt.Errorf("service SID must contain five service-SID subauthorities")
	}
	for _, part := range parts[4:] {
		if part == "" {
			return fmt.Errorf("service SID contains an empty subauthority")
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return fmt.Errorf("service SID contains a nonnumeric subauthority")
			}
		}
	}
	return nil
}

// EnvelopeDACL returns a protected DACL for LocalSystem and this service SID only.
func EnvelopeDACL(serviceSID string) (string, error) {
	if err := ValidateServiceSID(serviceSID); err != nil {
		return "", err
	}
	return "O:" + serviceSID + "D:P(A;;FA;;;" + LocalSystemSID + ")(A;;FA;;;" + serviceSID + ")", nil
}

// SharedStateDACL gives the controller ordinary file access but constrains
// owner rights so it cannot rewrite the root DACL, change ownership, or remove
// a protected subdirectory through DELETE_CHILD.
func SharedStateDACL(runnerSID, serviceSID string) (string, error) {
	if err := ValidateServiceSID(serviceSID); err != nil {
		return "", err
	}
	if runnerSID == "" || strings.ContainsAny(runnerSID, "()\x00") {
		return "", fmt.Errorf("runner SID is empty or invalid for SDDL")
	}
	// Keep controller full control inherit-only so it applies to child files,
	// not to this shared root where it could weaken the service boundary.
	return fmt.Sprintf("D:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;OICI;FA;;;%s)(A;OICI;FA;;;%s)(A;;0x%08x;;;%s)(A;OIIO;FA;;;%s)",
		LocalSystemSID, serviceSID, SharedControllerAccessMask, runnerSID, runnerSID), nil
}

// SharedStateBootstrapDACL gives the controller the command/receipt rights
// needed by the spike while the exact service SID is not yet available. The
// bootstrap grants LocalService access only until SCM creates the disposable
// service; the caller must replace it with SharedStateDACL before first start.
func SharedStateBootstrapDACL(runnerSID string) (string, error) {
	if runnerSID == "" || strings.ContainsAny(runnerSID, "()\x00") {
		return "", fmt.Errorf("runner SID is empty or invalid for SDDL")
	}
	// Match the final root's inherit-only controller file ACE during bootstrap.
	return fmt.Sprintf("D:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;OICI;FA;;;%s)(A;OICI;FA;;;%s)(A;;0x%08x;;;%s)(A;OIIO;FA;;;%s)",
		LocalSystemSID, LocalServiceSID, SharedControllerAccessMask, runnerSID, runnerSID), nil
}

// QualificationParentDACL gives the runner inherited full control over the
// disposable evidence and state children while explicitly denying it the
// rights needed to replace the state child or weaken this parent boundary.
func QualificationParentDACL(runnerSID string) (string, error) {
	if runnerSID == "" || strings.ContainsAny(runnerSID, "()\x00") {
		return "", fmt.Errorf("runner SID is empty or invalid for SDDL")
	}
	return fmt.Sprintf("D:P(D;;0x%08x;;;%s)(D;;WDWO;;;OW)(A;;RC;;;OW)(A;;FA;;;%s)(A;OICI;FA;;;%s)",
		QualificationParentDenyMask, runnerSID, LocalSystemSID, runnerSID), nil
}

// ServiceExecutableBootstrapDACL hardens the copied image before SCM
// registration. LocalService can read/execute it; after registration the
// caller must replace that grant with the exact service SID.
func ServiceExecutableBootstrapDACL(runnerSID string) (string, error) {
	if runnerSID == "" || strings.ContainsAny(runnerSID, "()\x00") {
		return "", fmt.Errorf("runner SID is empty or invalid for SDDL")
	}
	return fmt.Sprintf("D:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;;FA;;;%s)(A;;0x%08x;;;%s)(A;;0x%08x;;;%s)",
		LocalSystemSID, FileReadExecuteAccessMask, LocalServiceSID, FileReadAccessMask, runnerSID), nil
}

// ServiceExecutableCreateDACL grants the controller only FILE_WRITE_DATA on
// the newly created synthetic image. The file writer holds a no-write/no-delete
// sharing handle and replaces this DACL with ServiceExecutableBootstrapDACL
// before writing bytes or returning the file to the caller.
func ServiceExecutableCreateDACL(runnerSID string) (string, error) {
	if runnerSID == "" || strings.ContainsAny(runnerSID, "()\x00") {
		return "", fmt.Errorf("runner SID is empty or invalid for SDDL")
	}
	return fmt.Sprintf("D:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;;FA;;;%s)(A;;0x%08x;;;%s)(A;;0x%08x;;;%s)",
		LocalSystemSID, FileReadExecuteAccessMask, LocalServiceSID, FileWriteDataAccessMask, runnerSID), nil
}

// ServiceExecutableDACL grants read-only hash access to the controller and
// read/execute to the exact service identity. The image contains no secret;
// the controller needs read access to verify the pinned bytes before launch.
func ServiceExecutableDACL(runnerSID, serviceSID string) (string, error) {
	if err := ValidateServiceSID(serviceSID); err != nil {
		return "", err
	}
	if runnerSID == "" || strings.ContainsAny(runnerSID, "()\x00") {
		return "", fmt.Errorf("runner SID is empty or invalid for SDDL")
	}
	return fmt.Sprintf("D:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;;FA;;;%s)(A;;0x%08x;;;%s)(A;;0x%08x;;;%s)",
		LocalSystemSID, FileReadExecuteAccessMask, serviceSID, FileReadAccessMask, runnerSID), nil
}

// ValidateProtectFlags rejects machine-scope and unknown flags.
func ValidateProtectFlags(flags uint32) error {
	if flags&CryptProtectLocalMachine != 0 {
		return fmt.Errorf("CRYPTPROTECT_LOCAL_MACHINE is forbidden")
	}
	if flags != ExpectedProtectFlags {
		return fmt.Errorf("DPAPI flags must equal CRYPTPROTECT_UI_FORBIDDEN (0x1)")
	}
	return nil
}

// ValidateUnprotectFlags keeps the recovery path noninteractive.
func ValidateUnprotectFlags(flags uint32) error {
	if flags != ExpectedUnprotectFlags {
		return fmt.Errorf("CryptUnprotectData flags must equal CRYPTPROTECT_UI_FORBIDDEN (0x1)")
	}
	return nil
}
