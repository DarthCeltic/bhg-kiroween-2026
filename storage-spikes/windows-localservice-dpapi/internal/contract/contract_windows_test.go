//go:build windows

package contract

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestGeneratedDACLsAreValidWindowsSecurityDescriptors(t *testing.T) {
	const runnerSID = "S-1-5-21-1-2-3-1000"
	envelope, err := EnvelopeDACL(validServiceSID)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := QualificationParentDACL(runnerSID)
	if err != nil {
		t.Fatal(err)
	}
	bootstrapState, err := SharedStateBootstrapDACL(runnerSID)
	if err != nil {
		t.Fatal(err)
	}
	bootstrapImage, err := ServiceExecutableBootstrapDACL(runnerSID)
	if err != nil {
		t.Fatal(err)
	}
	createImage, err := ServiceExecutableCreateDACL(runnerSID)
	if err != nil {
		t.Fatal(err)
	}
	finalImage, err := ServiceExecutableDACL(runnerSID, validServiceSID)
	if err != nil {
		t.Fatal(err)
	}
	for name, sddl := range map[string]string{
		"envelope":                    envelope,
		"qualification parent":        parent,
		"shared state bootstrap":      bootstrapState,
		"service image bootstrap":     bootstrapImage,
		"service image creation":      createImage,
		"service image final":         finalImage,
		"shared directory baseline":   "D:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;OICI;FA;;;S-1-5-18)(A;OICI;FA;;;" + validServiceSID + ")(A;;0x001201bb;;;S-1-5-21-1-2-3-1000)(A;OIIO;FA;;;S-1-5-21-1-2-3-1000)",
		"service executable baseline": "D:P(D;;WDWO;;;OW)(A;;RC;;;OW)(A;;FA;;;S-1-5-18)(A;;0x001200a9;;;" + validServiceSID + ")",
	} {
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil {
			t.Errorf("%s DACL did not parse: %v", name, err)
			continue
		}
		acl, _, err := sd.DACL()
		if err != nil || acl == nil {
			t.Errorf("%s DACL was not queryable: %v", name, err)
		}
	}
}

func TestSharedStateDACLDoesNotGrantDeleteChild(t *testing.T) {
	const runnerSID = "S-1-5-21-1-2-3-1000"
	sddl, err := SharedStateDACL(runnerSID, validServiceSID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(sddl, "O:"+runnerSID) || strings.Contains(sddl, ";;;WD)") || !strings.Contains(sddl, "0x001201bb") {
		t.Fatalf("unexpected shared-state ACL: %q", sddl)
	}
	if !strings.Contains(sddl, "(D;;WDWO;;;OW)") || !strings.Contains(sddl, "(A;;RC;;;OW)") {
		t.Fatalf("shared-state ACL does not constrain owner WRITE_DAC/WRITE_OWNER rights: %q", sddl)
	}
	if !strings.Contains(sddl, "(A;OIIO;FA;;;"+runnerSID+")") {
		t.Fatalf("controller full-control ACE must apply only to inherited child objects: %q", sddl)
	}
	if strings.Contains(sddl, "(A;OI;FA;;;"+runnerSID+")") {
		t.Fatalf("controller full-control ACE unexpectedly applies to the shared root: %q", sddl)
	}
}

func TestSecurityDescriptorProbesUseStandardAccessMasks(t *testing.T) {
	if WriteDACLAccessMask != 0x00040000 {
		t.Fatalf("WRITE_DAC access mask = 0x%08x, want 0x00040000", WriteDACLAccessMask)
	}
	if WriteOwnerAccessMask != 0x00080000 {
		t.Fatalf("WRITE_OWNER access mask = 0x%08x, want 0x00080000", WriteOwnerAccessMask)
	}
}
