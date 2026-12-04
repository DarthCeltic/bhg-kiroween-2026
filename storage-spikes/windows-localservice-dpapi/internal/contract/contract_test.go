package contract

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validServiceSID = "S-1-5-80-123456789-123456789-123456789-123456789-123456789"

func TestProtectFlagsUseCurrentUserAndForbidUI(t *testing.T) {
	if err := ValidateProtectFlags(ExpectedProtectFlags); err != nil {
		t.Fatalf("expected default current-user flags to pass: %v", err)
	}
	if err := ValidateProtectFlags(ExpectedProtectFlags | CryptProtectLocalMachine); err == nil {
		t.Fatal("machine-scope flag was accepted")
	}
	if err := ValidateProtectFlags(0); err == nil {
		t.Fatal("flags without UI_FORBIDDEN were accepted")
	}
	if err := ValidateUnprotectFlags(ExpectedUnprotectFlags); err != nil {
		t.Fatalf("expected noninteractive unprotect flags to pass: %v", err)
	}
	if err := ValidateUnprotectFlags(0); err == nil {
		t.Fatal("unprotect flags without UI_FORBIDDEN were accepted")
	}
}

func TestEnvelopeDACLAllowsOnlyServiceAndSystem(t *testing.T) {
	sddl, err := EnvelopeDACL(validServiceSID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sddl, "O:"+validServiceSID+"D:P") || !strings.Contains(sddl, ";;;"+LocalSystemSID+")") || !strings.Contains(sddl, ";;;"+validServiceSID+")") {
		t.Fatalf("DACL is missing its protected system/service grants: %q", sddl)
	}
	if strings.Contains(sddl, LocalServiceSID) || strings.Contains(sddl, ";;;WD)") || strings.Contains(sddl, ";;;BU)") {
		t.Fatalf("DACL grants a broad principal: %q", sddl)
	}
}

func TestValidateServiceSID(t *testing.T) {
	if err := ValidateServiceSID(validServiceSID); err != nil {
		t.Fatalf("valid SCM service SID rejected: %v", err)
	}
	for _, sid := range []string{"S-1-5-19", "S-1-5-80-1-2-3-4", "S-1-5-80-a-2-3-4-5"} {
		if err := ValidateServiceSID(sid); err == nil {
			t.Errorf("invalid service SID accepted: %q", sid)
		}
	}
}

func TestSharedStateControllerRightsPermitReceiptsButNotDeletion(t *testing.T) {
	if SharedControllerAccessMask&(DeleteAccessMask|FileDeleteChildAccessMask) != 0 {
		t.Fatalf("shared-state controller mask %#08x grants DELETE or FILE_DELETE_CHILD", SharedControllerAccessMask)
	}
	for _, required := range []uint32{FileListDirectoryAccessMask, 0x00000002, 0x00000100} {
		if SharedControllerAccessMask&required != required {
			t.Fatalf("shared-state controller mask %#08x is missing required file/receipt access %#08x", SharedControllerAccessMask, required)
		}
	}
}

func TestSharedStateBootstrapIsProtectedBeforeServiceRegistration(t *testing.T) {
	const runnerSID = "S-1-5-21-1-2-3-1000"
	sddl, err := SharedStateBootstrapDACL(runnerSID)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"D:P(D;;WDWO;;;OW)",
		";;;" + LocalSystemSID + ")",
		";;;" + LocalServiceSID + ")",
		fmt.Sprintf("(A;;0x%08x;;;%s)", SharedControllerAccessMask, runnerSID),
		"(A;OIIO;FA;;;" + runnerSID + ")",
	} {
		if !strings.Contains(sddl, required) {
			t.Errorf("bootstrap DACL %q does not include %q", sddl, required)
		}
	}
	if strings.Contains(sddl, "D;;WDWO;;;"+runnerSID) {
		t.Fatalf("controller identity was substituted for the OWNER RIGHTS trustee: %q", sddl)
	}
	if strings.Contains(sddl, "(A;OI;FA;;;"+runnerSID+")") {
		t.Fatalf("controller full-control ACE unexpectedly applies to the bootstrap root: %q", sddl)
	}
}

func TestQualificationParentAllowsEvidenceWritesButDeniesReplacementRights(t *testing.T) {
	const runnerSID = "S-1-5-21-1-2-3-1000"
	sddl, err := QualificationParentDACL(runnerSID)
	if err != nil {
		t.Fatalf("QualificationParentDACL(%q) error = %v, want nil", runnerSID, err)
	}
	if !strings.HasPrefix(sddl, fmt.Sprintf("D:P(D;;0x%08x;;;%s)", QualificationParentDenyMask, runnerSID)) {
		t.Errorf("QualificationParentDACL(%q) = %q, want an explicit deny for the runner replacement mask %#08x first", runnerSID, sddl, QualificationParentDenyMask)
	}
	if QualificationParentDenyMask&FileDeleteChildAccessMask == 0 || QualificationParentDenyMask&DeleteAccessMask == 0 ||
		QualificationParentDenyMask&WriteDACLAccessMask == 0 || QualificationParentDenyMask&WriteOwnerAccessMask == 0 {
		t.Errorf("QualificationParentDenyMask = %#08x, want DELETE, FILE_DELETE_CHILD, WRITE_DAC, and WRITE_OWNER", QualificationParentDenyMask)
	}
	if QualificationParentDenyMask&0x00000004 != 0 {
		t.Errorf("QualificationParentDenyMask = %#08x, unexpectedly denies FILE_ADD_SUBDIRECTORY", QualificationParentDenyMask)
	}
	if !strings.Contains(sddl, fmt.Sprintf("(A;OICI;FA;;;%s)", runnerSID)) {
		t.Errorf("QualificationParentDACL(%q) = %q, want inherited runner access for disposable evidence", runnerSID, sddl)
	}
}

func TestServiceExecutableBootstrapAndFinalDACLsAreReadOnlyForRunner(t *testing.T) {
	const runnerSID = "S-1-5-21-1-2-3-1000"
	bootstrap, err := ServiceExecutableBootstrapDACL(runnerSID)
	if err != nil {
		t.Fatal(err)
	}
	create, err := ServiceExecutableCreateDACL(runnerSID)
	if err != nil {
		t.Fatal(err)
	}
	final, err := ServiceExecutableDACL(runnerSID, validServiceSID)
	if err != nil {
		t.Fatal(err)
	}
	for label, sddl := range map[string]string{"bootstrap": bootstrap, "final": final} {
		if !strings.Contains(sddl, "D:P(D;;WDWO;;;OW)") {
			t.Errorf("%s DACL %q omits OWNER RIGHTS restrictions", label, sddl)
		}
		if !strings.Contains(sddl, fmt.Sprintf("(A;;0x%08x;;;%s)", FileReadAccessMask, runnerSID)) {
			t.Errorf("%s DACL %q omits read-only controller hashing access", label, sddl)
		}
		if strings.Contains(sddl, "(A;;FA;;;"+runnerSID+")") || strings.Contains(sddl, "(A;;0x"+fmt.Sprintf("%08x", GenericWriteAccessMask)+";;;"+runnerSID+")") {
			t.Errorf("%s DACL grants controller write/full access: %q", label, sddl)
		}
	}
	if !strings.Contains(create, fmt.Sprintf("(A;;0x%08x;;;%s)", FileWriteDataAccessMask, runnerSID)) {
		t.Errorf("creation DACL %q omits the single-handle write-data grant", create)
	}
	if strings.Contains(create, "(A;;FA;;;"+runnerSID+")") || strings.Contains(create, "(A;;0x"+fmt.Sprintf("%08x", GenericWriteAccessMask)+";;;"+runnerSID+")") {
		t.Fatalf("creation DACL grants broad controller access: %q", create)
	}
	if !strings.Contains(bootstrap, fmt.Sprintf("(A;;0x%08x;;;%s)", FileReadExecuteAccessMask, LocalServiceSID)) {
		t.Errorf("bootstrap DACL %q does not grant LocalService the read/execute rights needed before SID replacement", bootstrap)
	}
	if !strings.Contains(create, fmt.Sprintf("(A;;0x%08x;;;%s)", FileReadExecuteAccessMask, LocalServiceSID)) {
		t.Errorf("creation DACL %q does not grant LocalService the read/execute rights needed before SID replacement", create)
	}
	if !strings.Contains(final, fmt.Sprintf("(A;;0x%08x;;;%s)", FileReadExecuteAccessMask, validServiceSID)) {
		t.Errorf("final DACL %q does not grant the exact service SID read/execute rights", final)
	}
}

func TestValidateQualificationPathsRestrictsFreshTempChildren(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, QualificationParentPrefix+"run-17-1")
	state := filepath.Join(parent, QualificationStatePrefix+"run-17-1")
	evidence := filepath.Join(root, QualificationEvidenceName)
	gotState, gotEvidence, err := ValidateQualificationPaths(root, state, evidence)
	if err != nil {
		t.Fatalf("valid dedicated temp paths were rejected: %v", err)
	}
	if gotState != state || gotEvidence != evidence {
		t.Fatalf("paths were not returned in canonical form: state=%q evidence=%q", gotState, gotEvidence)
	}
}

func TestValidateQualificationPathsRejectsUnsafeOrExistingPaths(t *testing.T) {
	tests := []struct {
		name         string
		stateName    string
		evidenceName string
		precreate    string
	}{
		{name: "outside temp root", stateName: filepath.Join("..", QualificationParentPrefix+"run-17", QualificationStatePrefix+"run-17"), evidenceName: QualificationEvidenceName},
		{name: "nested state directory", stateName: filepath.Join(QualificationParentPrefix+"run-17", "nested", QualificationStatePrefix+"run-17"), evidenceName: QualificationEvidenceName},
		{name: "unsafe parent suffix", stateName: filepath.Join(QualificationParentPrefix+"run_17", QualificationStatePrefix+"run-17"), evidenceName: QualificationEvidenceName},
		{name: "unsafe state suffix", stateName: filepath.Join(QualificationParentPrefix+"run-17", QualificationStatePrefix+"run_17"), evidenceName: QualificationEvidenceName},
		{name: "wrong evidence name", stateName: filepath.Join(QualificationParentPrefix+"run-17", QualificationStatePrefix+"run-17"), evidenceName: "other-evidence"},
		{name: "existing state parent", stateName: filepath.Join(QualificationParentPrefix+"run-17", QualificationStatePrefix+"run-17"), evidenceName: QualificationEvidenceName, precreate: "parent"},
		{name: "existing evidence directory", stateName: filepath.Join(QualificationParentPrefix+"run-17", QualificationStatePrefix+"run-17"), evidenceName: QualificationEvidenceName, precreate: "evidence"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			state := filepath.Join(root, tt.stateName)
			evidence := filepath.Join(root, tt.evidenceName)
			if tt.precreate == "parent" {
				if err := os.Mkdir(filepath.Dir(state), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if tt.precreate == "evidence" {
				if err := os.Mkdir(evidence, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := ValidateQualificationPaths(root, state, evidence); err == nil {
				t.Fatal("unsafe or existing paths were accepted")
			}
		})
	}
}
