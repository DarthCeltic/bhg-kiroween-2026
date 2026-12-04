//go:build windows

package runner

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/contract"
	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/winprobe"
)

func TestQualificationManifestSeparatesControllerObservationFromPeerDenial(t *testing.T) {
	t.Parallel()

	wantController := AccessObservation{
		Stage:           "runner_controller_qualification_parent_delete",
		Granted:         true,
		RequestedAccess: "DELETE (0x00010000) via CreateFileW",
		Win32Error:      0,
		TokenElevated:   true,
		RestorePrivilegeBefore: winprobe.PrivilegeState{
			Present: true, Enabled: true, LUIDLow: 18, Attributes: 2,
		},
		RestorePrivilegeAfter: winprobe.PrivilegeState{
			Present: true, Enabled: true, LUIDLow: 18, Attributes: 2,
		},
	}
	wantRootController := AccessObservation{
		Stage:           "runner_controller_shared_state_root_write_dacl",
		Granted:         true,
		RequestedAccess: "WRITE_DAC (0x00040000) via CreateFileW",
		Win32Error:      0,
		TokenElevated:   true,
		RestorePrivilegeBefore: winprobe.PrivilegeState{
			Present: true, Enabled: true, LUIDLow: 18, Attributes: 2,
		},
		RestorePrivilegeAfter: winprobe.PrivilegeState{
			Present: true, Enabled: true, LUIDLow: 18, Attributes: 2,
		},
	}
	wantRootPeer := DenialCheck{
		Stage:           "restricted_same_user_shared_state_root_write_dacl",
		Denied:          true,
		ExpectedFailure: true,
		RequestedAccess: "WRITE_DAC (0x00040000) via CreateFileW",
		Win32Error:      contract.AccessDeniedWin32Code,
	}
	wantPeer := DenialCheck{
		Stage:           "restricted_same_user_qualification_parent_delete",
		Denied:          true,
		ExpectedFailure: true,
		RequestedAccess: "DELETE (0x00010000) via CreateFileW",
		Win32Error:      contract.AccessDeniedWin32Code,
	}
	wantPeerDeleteChild := DenialCheck{
		Stage:           "restricted_same_user_qualification_parent_delete_child",
		Denied:          true,
		ExpectedFailure: true,
		RequestedAccess: "FILE_DELETE_CHILD (0x00000040) via CreateFileW",
		Win32Error:      contract.AccessDeniedWin32Code,
	}
	manifest := Manifest{
		SchemaVersion:                            contract.QualificationSchemaVersion,
		SharedStateRootControllerDACLWrite:       wantRootController,
		SharedStateRootDACLWrite:                 wantRootPeer,
		QualificationParentControllerDelete:      wantController,
		QualificationParentRestrictedDelete:      wantPeer,
		QualificationParentRestrictedDeleteChild: wantPeerDeleteChild,
	}

	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("json.Marshal(qualification manifest) error = %v, want nil", err)
	}
	var got struct {
		SchemaVersion   int               `json:"schema_version"`
		RootController  AccessObservation `json:"runner_controller_shared_state_root_write_dacl_observation"`
		RootPeer        DenialCheck       `json:"restricted_same_user_shared_state_root_write_dacl_check"`
		Controller      AccessObservation `json:"runner_controller_qualification_parent_delete_observation"`
		Peer            DenialCheck       `json:"restricted_same_user_qualification_parent_delete_check"`
		PeerDeleteChild DenialCheck       `json:"restricted_same_user_qualification_parent_delete_child_check"`
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("json.Unmarshal(qualification manifest) error = %v, want nil", err)
	}
	if got.SchemaVersion != contract.QualificationSchemaVersion {
		t.Errorf("qualification schema version = %d, want %d", got.SchemaVersion, contract.QualificationSchemaVersion)
	}
	if got.RootController != wantRootController {
		t.Errorf("root controller privilege observation = %+v, want %+v", got.RootController, wantRootController)
	}
	if got.RootPeer != wantRootPeer {
		t.Errorf("restricted same-user root denial = %+v, want %+v", got.RootPeer, wantRootPeer)
	}
	if got.Controller != wantController {
		t.Errorf("controller access observation = %+v, want %+v", got.Controller, wantController)
	}
	if got.Peer != wantPeer {
		t.Errorf("restricted same-user peer denial = %+v, want %+v", got.Peer, wantPeer)
	}
	if got.PeerDeleteChild != wantPeerDeleteChild {
		t.Errorf("restricted same-user peer delete-child denial = %+v, want %+v", got.PeerDeleteChild, wantPeerDeleteChild)
	}
}

func TestValidatePeerProcessProbeRequest(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	inside := filepath.Join(root, "state", "service-owned", "envelope.dpapi")
	valid := peerProcessProbeRequest{
		ExpectedUserSID: "S-1-5-21-111-222-333-1001",
		Probes: []PeerProcessAccessRequest{{
			Stage: "peer_process_envelope_read", Path: inside,
			RequestedAccess: "GENERIC_READ", AccessMask: contract.GenericReadAccessMask,
		}},
	}

	tests := []struct {
		name    string
		request peerProcessProbeRequest
		wantErr string
	}{
		{name: "valid temp path and read probe", request: valid},
		{name: "path escapes temp root", request: peerProcessProbeRequest{
			ExpectedUserSID: valid.ExpectedUserSID,
			Probes: []PeerProcessAccessRequest{{
				Stage: "peer_process_envelope_read", Path: filepath.Join(root, "..", "outside.dpapi"),
				RequestedAccess: "GENERIC_READ", AccessMask: contract.GenericReadAccessMask,
			}},
		}, wantErr: "strictly beneath RUNNER_TEMP"},
		{name: "unsupported access mask", request: peerProcessProbeRequest{
			ExpectedUserSID: valid.ExpectedUserSID,
			Probes: []PeerProcessAccessRequest{{
				Stage: "peer_process_envelope_write", Path: inside,
				RequestedAccess: "GENERIC_WRITE", AccessMask: contract.GenericWriteAccessMask,
			}},
		}, wantErr: "unsupported access mask"},
		{name: "duplicate stage", request: peerProcessProbeRequest{
			ExpectedUserSID: valid.ExpectedUserSID,
			Probes: []PeerProcessAccessRequest{
				{Stage: "peer_process_envelope_read", Path: inside, RequestedAccess: "GENERIC_READ", AccessMask: contract.GenericReadAccessMask},
				{Stage: "peer_process_envelope_read", Path: inside, RequestedAccess: "FILE_WRITE_DATA", AccessMask: contract.FileWriteDataAccessMask},
			},
		}, wantErr: "is duplicated"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := validatePeerProcessProbeRequest(test.request, root)
			if test.wantErr == "" && err != nil {
				t.Errorf("validatePeerProcessProbeRequest(%s) error = %v, want nil", test.name, err)
			}
			if test.wantErr != "" && (err == nil || !strings.Contains(err.Error(), test.wantErr)) {
				t.Errorf("validatePeerProcessProbeRequest(%s) error = %v, want message containing %q", test.name, err, test.wantErr)
			}
		})
	}
}

func TestDecodePeerProcessProbeRequest(t *testing.T) {
	t.Parallel()
	valid := `{"expected_user_sid":"S-1-5-21-111-222-333-1001","probes":[{"stage":"peer_process_envelope_read","path":"C:\\temp\\envelope.dpapi","requested_access":"GENERIC_READ","access_mask":2147483648}]}`
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "valid request", input: valid},
		{name: "unknown field", input: strings.TrimSuffix(valid, "}") + `,"unexpected":true}`, wantErr: "unknown field"},
		{name: "trailing document", input: valid + ` {}`, wantErr: "trailing JSON"},
		{name: "oversized request", input: strings.Repeat(" ", peerProcessProbeLimit+1), wantErr: "exceeds"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request, err := decodePeerProcessProbeRequest(strings.NewReader(test.input))
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("decodePeerProcessProbeRequest(%s) error = %v, want nil", test.name, err)
				}
				encoded, marshalErr := json.Marshal(request)
				if marshalErr != nil {
					t.Fatalf("json.Marshal(decoded request) error = %v, want nil", marshalErr)
				}
				if !strings.Contains(string(encoded), "peer_process_envelope_read") {
					t.Errorf("decoded request JSON = %s, want the named envelope read probe", encoded)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("decodePeerProcessProbeRequest(%s) error = %v, want message containing %q", test.name, err, test.wantErr)
			}
		})
	}
}

func TestPeerProcessEvidenceSerializesExactAccessMask(t *testing.T) {
	t.Parallel()
	manifest := PeerProcessEvidence{
		ProcessID: 44, ParentProcessID: 33, UserSID: "S-1-5-21-111-222-333-1001",
		Checks: []DenialCheck{{
			Stage: "peer_process_envelope_read", Denied: true, ExpectedFailure: true,
			RequestedAccess: "GENERIC_READ", AccessMask: contract.GenericReadAccessMask,
			Win32Error: contract.AccessDeniedWin32Code,
		}},
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("json.Marshal(peer-process evidence) error = %v, want nil", err)
	}
	var decoded PeerProcessEvidence
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(peer-process evidence) error = %v, want nil", err)
	}
	if len(decoded.Checks) != 1 || decoded.Checks[0].AccessMask != contract.GenericReadAccessMask || decoded.Checks[0].Win32Error != contract.AccessDeniedWin32Code {
		t.Errorf("peer-process evidence round-trip = %+v, want one GENERIC_READ denial with Win32 %d", decoded, contract.AccessDeniedWin32Code)
	}
	if strings.Contains(string(encoded), "C:\\") {
		t.Errorf("peer-process evidence JSON leaks a test path: %s", encoded)
	}
}
