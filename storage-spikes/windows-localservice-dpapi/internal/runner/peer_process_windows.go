//go:build windows

package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/contract"
	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/serviceworker"
	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/winprobe"
)

const peerProcessProbeLimit = 64 * 1024

type PeerProcessAccessRequest struct {
	Stage           string `json:"stage"`
	Path            string `json:"path"`
	RequestedAccess string `json:"requested_access"`
	AccessMask      uint32 `json:"access_mask"`
}

type PeerProcessEvidence struct {
	ProcessID       int                   `json:"process_id"`
	ParentProcessID int                   `json:"parent_process_id"`
	UserSID         string                `json:"user_sid"`
	TokenElevated   bool                  `json:"token_elevated"`
	TokenGroups     []winprobe.TokenGroup `json:"token_groups"`
	Checks          []DenialCheck         `json:"checks"`
}

type peerProcessProbeRequest struct {
	ExpectedUserSID string                     `json:"expected_user_sid"`
	Probes          []PeerProcessAccessRequest `json:"probes"`
}

// qualifySameUserPeerProcess exercises read and mutation rights from a real
// child process running with the qualification controller's Windows identity.
// Each probe opens and closes a handle only; it never reads or changes data.
func qualifySameUserPeerProcess(stateDir, serviceExe, expectedUserSID string) (PeerProcessEvidence, error) {
	stateParent := filepath.Dir(stateDir)
	protectedDirectory := serviceworker.ProtectedDirectoryPath(stateDir)
	envelope := serviceworker.EnvelopePath(stateDir)
	probes := []PeerProcessAccessRequest{
		peerProbe("peer_process_parent_delete", stateParent, "DELETE", contract.DeleteAccessMask),
		peerProbe("peer_process_parent_delete_child", stateParent, "FILE_DELETE_CHILD", contract.FileDeleteChildAccessMask),
		peerProbe("peer_process_parent_write_dacl", stateParent, "WRITE_DAC", contract.WriteDACLAccessMask),
		peerProbe("peer_process_parent_write_owner", stateParent, "WRITE_OWNER", contract.WriteOwnerAccessMask),
		peerProbe("peer_process_service_image_write", serviceExe, "FILE_WRITE_DATA", contract.FileWriteDataAccessMask),
		peerProbe("peer_process_service_image_delete", serviceExe, "DELETE", contract.DeleteAccessMask),
		peerProbe("peer_process_service_image_write_dacl", serviceExe, "WRITE_DAC", contract.WriteDACLAccessMask),
		peerProbe("peer_process_service_image_write_owner", serviceExe, "WRITE_OWNER", contract.WriteOwnerAccessMask),
		peerProbe("peer_process_protected_directory_enumerate", protectedDirectory, "FILE_LIST_DIRECTORY", contract.FileListDirectoryAccessMask),
		peerProbe("peer_process_protected_directory_add_file", protectedDirectory, "FILE_ADD_FILE", contract.FileWriteDataAccessMask),
		peerProbe("peer_process_protected_directory_delete", protectedDirectory, "DELETE", contract.DeleteAccessMask),
		peerProbe("peer_process_protected_directory_delete_child", protectedDirectory, "FILE_DELETE_CHILD", contract.FileDeleteChildAccessMask),
		peerProbe("peer_process_protected_directory_write_dacl", protectedDirectory, "WRITE_DAC", contract.WriteDACLAccessMask),
		peerProbe("peer_process_protected_directory_write_owner", protectedDirectory, "WRITE_OWNER", contract.WriteOwnerAccessMask),
		peerProbe("peer_process_envelope_read", envelope, "GENERIC_READ", contract.GenericReadAccessMask),
		peerProbe("peer_process_envelope_write", envelope, "FILE_WRITE_DATA", contract.FileWriteDataAccessMask),
		peerProbe("peer_process_envelope_delete", envelope, "DELETE", contract.DeleteAccessMask),
		peerProbe("peer_process_envelope_write_dacl", envelope, "WRITE_DAC", contract.WriteDACLAccessMask),
		peerProbe("peer_process_envelope_write_owner", envelope, "WRITE_OWNER", contract.WriteOwnerAccessMask),
	}
	request := peerProcessProbeRequest{ExpectedUserSID: expectedUserSID, Probes: probes}
	input, err := json.Marshal(request)
	if err != nil {
		return PeerProcessEvidence{}, fmt.Errorf("encode same-user peer-process request: %w", err)
	}

	executable, err := os.Executable()
	if err != nil {
		return PeerProcessEvidence{}, fmt.Errorf("resolve qualification executable for peer process: %w", err)
	}
	restrictedToken, tokenIdentity, err := winprobe.CreateRestrictedSameUserPrimaryToken()
	if err != nil {
		return PeerProcessEvidence{}, fmt.Errorf("create non-elevated same-user peer token: %w", err)
	}
	defer restrictedToken.Close()
	if !tokenIdentity.SameUser || tokenIdentity.TokenElevated {
		return PeerProcessEvidence{}, fmt.Errorf("peer token identity is not a non-elevated same-user token: %+v", tokenIdentity)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "--same-user-peer-probe")
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NO_WINDOW,
		HideWindow:    true,
		Token:         syscall.Token(restrictedToken),
	}
	command.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return PeerProcessEvidence{}, fmt.Errorf("same-user peer process timed out after 20 seconds: %w; stderr=%q", ctx.Err(), stderr.String())
		}
		return PeerProcessEvidence{}, fmt.Errorf("run same-user peer process: %w; stderr=%q", err, stderr.String())
	}
	var evidence PeerProcessEvidence
	if err := json.Unmarshal(stdout.Bytes(), &evidence); err != nil {
		return evidence, fmt.Errorf("decode same-user peer-process evidence %q: %w; stderr=%q", stdout.String(), err, stderr.String())
	}
	if evidence.ProcessID <= 0 || evidence.ProcessID == os.Getpid() || evidence.ParentProcessID != os.Getpid() {
		return evidence, fmt.Errorf("peer process identity reported PID %d and parent PID %d; want distinct child of %d", evidence.ProcessID, evidence.ParentProcessID, os.Getpid())
	}
	if !strings.EqualFold(evidence.UserSID, expectedUserSID) {
		return evidence, fmt.Errorf("peer process user SID %q differs from qualification controller SID %q", evidence.UserSID, expectedUserSID)
	}
	if evidence.TokenElevated {
		return evidence, errors.New("same-user peer process unexpectedly ran with an elevated token")
	}
	if err := validatePeerProcessGroups(evidence.TokenGroups); err != nil {
		return evidence, err
	}
	if len(evidence.Checks) != len(probes) {
		return evidence, fmt.Errorf("peer process retained %d checks, want %d", len(evidence.Checks), len(probes))
	}
	for index, check := range evidence.Checks {
		want := probes[index]
		if check.Stage != want.Stage || check.RequestedAccess != want.RequestedAccess || check.AccessMask != want.AccessMask || !check.ExpectedFailure || !check.Denied || check.Win32Error != contract.AccessDeniedWin32Code {
			return evidence, fmt.Errorf("peer process access check %q = %+v, want exact %s mask 0x%08x denied with Win32 %d", want.Stage, check, want.RequestedAccess, want.AccessMask, contract.AccessDeniedWin32Code)
		}
	}
	return evidence, nil
}

func validatePeerProcessGroups(groups []winprobe.TokenGroup) error {
	for _, group := range groups {
		if !strings.EqualFold(group.SID, "S-1-5-32-544") {
			continue
		}
		if group.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY == 0 || group.Attributes&windows.SE_GROUP_ENABLED != 0 {
			return fmt.Errorf("same-user peer process Administrators SID is not deny-only: attributes=%#x", group.Attributes)
		}
		return nil
	}
	return nil
}

func peerProbe(stage, path, access string, accessMask uint32) PeerProcessAccessRequest {
	return PeerProcessAccessRequest{Stage: stage, Path: path, RequestedAccess: access, AccessMask: accessMask}
}

// RunSameUserPeerProcessProbe is the child-process entry point used only by
// the disposable hosted qualification. It returns non-secret identity and
// exact CreateFileW outcomes; target paths are not echoed into evidence.
func RunSameUserPeerProcessProbe(input io.Reader, output io.Writer) error {
	if input == nil || output == nil {
		return fmt.Errorf("peer-process probe input and output are required")
	}
	tempRoot := os.Getenv("RUNNER_TEMP")
	if tempRoot == "" {
		return fmt.Errorf("peer-process probes are restricted to a hosted RUNNER_TEMP")
	}
	request, err := decodePeerProcessProbeRequest(input)
	if err != nil {
		return err
	}
	if err := validatePeerProcessProbeRequest(request, tempRoot); err != nil {
		return err
	}
	identity, err := snapshotPeerProcessIdentity()
	if err != nil {
		return err
	}
	if !strings.EqualFold(identity.UserSID, request.ExpectedUserSID) {
		return fmt.Errorf("peer-process user SID %q does not match expected same-user SID", identity.UserSID)
	}
	evidence := PeerProcessEvidence{
		ProcessID: os.Getpid(), ParentProcessID: os.Getppid(), UserSID: identity.UserSID,
		TokenElevated: identity.TokenElevated, TokenGroups: identity.TokenGroups,
		Checks: make([]DenialCheck, 0, len(request.Probes)),
	}
	for _, probe := range request.Probes {
		granted, code, err := winprobe.OpenAccessProbe(probe.Path, probe.AccessMask)
		if err != nil {
			return fmt.Errorf("probe %s: %w", probe.Stage, err)
		}
		evidence.Checks = append(evidence.Checks, DenialCheck{
			Stage: probe.Stage, Denied: !granted && code == contract.AccessDeniedWin32Code,
			ExpectedFailure: true, RequestedAccess: probe.RequestedAccess,
			AccessMask: probe.AccessMask, Win32Error: code,
			Detail: "distinct non-elevated process with the same Windows user SID attempted CreateFileW and closed no target data handle",
		})
	}
	if err := json.NewEncoder(output).Encode(evidence); err != nil {
		return fmt.Errorf("encode peer-process evidence: %w", err)
	}
	return nil
}

type peerProcessIdentity struct {
	UserSID       string
	TokenElevated bool
	TokenGroups   []winprobe.TokenGroup
}

func snapshotPeerProcessIdentity() (peerProcessIdentity, error) {
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return peerProcessIdentity{}, fmt.Errorf("query peer process user SID: %w", err)
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return peerProcessIdentity{}, fmt.Errorf("query peer process token groups: %w", err)
	}
	identity := peerProcessIdentity{
		UserSID: user.User.Sid.String(), TokenElevated: token.IsElevated(),
		TokenGroups: make([]winprobe.TokenGroup, 0, len(groups.AllGroups())),
	}
	for _, group := range groups.AllGroups() {
		identity.TokenGroups = append(identity.TokenGroups, winprobe.TokenGroup{SID: group.Sid.String(), Attributes: group.Attributes})
	}
	return identity, nil
}

func decodePeerProcessProbeRequest(input io.Reader) (peerProcessProbeRequest, error) {
	requestBytes, err := io.ReadAll(io.LimitReader(input, peerProcessProbeLimit+1))
	if err != nil {
		return peerProcessProbeRequest{}, fmt.Errorf("read peer-process probe request: %w", err)
	}
	if len(requestBytes) > peerProcessProbeLimit {
		return peerProcessProbeRequest{}, fmt.Errorf("peer-process probe request exceeds %d bytes", peerProcessProbeLimit)
	}
	decoder := json.NewDecoder(bytes.NewReader(requestBytes))
	decoder.DisallowUnknownFields()
	var request peerProcessProbeRequest
	if err := decoder.Decode(&request); err != nil {
		return peerProcessProbeRequest{}, fmt.Errorf("decode peer-process probe request: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return peerProcessProbeRequest{}, fmt.Errorf("peer-process probe request contains trailing JSON")
		}
		return peerProcessProbeRequest{}, fmt.Errorf("read peer-process probe request end: %w", err)
	}
	return request, nil
}

func validatePeerProcessProbeRequest(request peerProcessProbeRequest, tempRoot string) error {
	if request.ExpectedUserSID == "" {
		return fmt.Errorf("expected peer-process user SID is required")
	}
	if _, err := windows.StringToSid(request.ExpectedUserSID); err != nil {
		return fmt.Errorf("expected peer-process user SID is invalid: %w", err)
	}
	if len(request.Probes) == 0 || len(request.Probes) > 32 {
		return fmt.Errorf("peer-process probe count must be between 1 and 32")
	}
	root, err := filepath.Abs(tempRoot)
	if err != nil {
		return fmt.Errorf("resolve RUNNER_TEMP for peer-process probes: %w", err)
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("inspect RUNNER_TEMP for peer-process probes: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("RUNNER_TEMP for peer-process probes is not a directory")
	}
	seen := make(map[string]struct{}, len(request.Probes))
	for _, probe := range request.Probes {
		if probe.Stage == "" || probe.Path == "" || probe.RequestedAccess == "" || probe.AccessMask == 0 {
			return fmt.Errorf("peer-process probe requires stage, path, access name, and mask")
		}
		for _, value := range probe.Stage {
			if (value < 'a' || value > 'z') && (value < 'A' || value > 'Z') && (value < '0' || value > '9') && value != '_' {
				return fmt.Errorf("peer-process probe stage %q contains an unsafe character", probe.Stage)
			}
		}
		if _, exists := seen[probe.Stage]; exists {
			return fmt.Errorf("peer-process probe stage %q is duplicated", probe.Stage)
		}
		seen[probe.Stage] = struct{}{}
		if !allowedPeerProcessAccessMask(probe.AccessMask) {
			return fmt.Errorf("peer-process probe %q requests an unsupported access mask 0x%08x", probe.Stage, probe.AccessMask)
		}
		path, err := filepath.Abs(probe.Path)
		if err != nil {
			return fmt.Errorf("resolve path for peer-process probe %q: %w", probe.Stage, err)
		}
		relative, err := filepath.Rel(root, filepath.Clean(path))
		if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return fmt.Errorf("peer-process probe %q path must be strictly beneath RUNNER_TEMP", probe.Stage)
		}
	}
	return nil
}

func allowedPeerProcessAccessMask(accessMask uint32) bool {
	switch accessMask {
	case contract.GenericReadAccessMask, contract.FileWriteDataAccessMask,
		contract.FileListDirectoryAccessMask, contract.DeleteAccessMask,
		contract.WriteDACLAccessMask, contract.WriteOwnerAccessMask,
		contract.FileDeleteChildAccessMask:
		return true
	default:
		return false
	}
}
