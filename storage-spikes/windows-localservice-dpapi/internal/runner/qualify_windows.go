//go:build windows

package runner

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/contract"
	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/serviceworker"
	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/winprobe"
)

type EvidenceStage struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
	Win32Error uint32 `json:"win32_error,omitempty"`
	AtUTC      string `json:"at_utc"`
}

type RunnerIdentity struct {
	UserSID                   string                    `json:"user_sid"`
	AdministratorsGroupMember bool                      `json:"administrators_group_member"`
	ServiceSIDMember          bool                      `json:"service_sid_member"`
	TokenElevated             bool                      `json:"token_elevated"`
	TokenGroups               []winprobe.TokenGroup     `json:"token_groups"`
	TokenPrivileges           []winprobe.TokenPrivilege `json:"token_privileges_luid_and_attributes"`
}

type AccountCheck struct {
	ExpectedAccount string `json:"expected_account"`
	ObservedAccount string `json:"observed_account"`
	ServiceSIDType  uint32 `json:"service_sid_type"`
	ServiceSID      string `json:"service_sid"`
}

type DenialCheck struct {
	Stage           string `json:"stage"`
	Denied          bool   `json:"denied"`
	ExpectedFailure bool   `json:"expected_failure"`
	RequestedAccess string `json:"requested_access,omitempty"`
	AccessMask      uint32 `json:"access_mask,omitempty"`
	APIFlags        uint32 `json:"api_flags,omitempty"`
	APIFlagsHex     string `json:"api_flags_hex,omitempty"`
	Win32Error      uint32 `json:"win32_error"`
	ObservedSHA256  string `json:"observed_sha256,omitempty"`
	CiphertextHash  string `json:"ciphertext_sha256,omitempty"`
	Detail          string `json:"detail,omitempty"`
}

// AccessObservation records effective controller access without treating it as a peer-denial assertion.
type AccessObservation struct {
	Stage                  string                  `json:"stage"`
	Granted                bool                    `json:"granted"`
	RequestedAccess        string                  `json:"requested_access"`
	Win32Error             uint32                  `json:"win32_error"`
	TokenElevated          bool                    `json:"token_elevated"`
	RestorePrivilegeBefore winprobe.PrivilegeState `json:"restore_privilege_state_before"`
	RestorePrivilegeAfter  winprobe.PrivilegeState `json:"restore_privilege_state_after"`
	Detail                 string                  `json:"detail,omitempty"`
}

type AncestorSecurity struct {
	Path     string `json:"path"`
	SDDL     string `json:"security_descriptor_sddl"`
	ACECount uint16 `json:"ace_count"`
	OwnerSID string `json:"owner_sid"`
}

type SameIdentityControl struct {
	Passed                   bool   `json:"passed"`
	InitialServicePID        int    `json:"initial_service_pid"`
	RestartedServicePID      int    `json:"restarted_service_pid"`
	InitialProcessCreation   uint64 `json:"initial_process_creation_filetime_100ns_since_1601_utc"`
	RestartedProcessCreation uint64 `json:"restarted_process_creation_filetime_100ns_since_1601_utc"`
	RecoveredDigestMatches   bool   `json:"recovered_digest_matches"`
	Detail                   string `json:"detail,omitempty"`
}

type CleanupEvidence struct {
	ServiceDeleteRequested       bool   `json:"service_delete_requested"`
	ServiceAbsentAfterWait       bool   `json:"service_absent_after_wait"`
	ServiceExecutableCreated     bool   `json:"service_executable_created"`
	ServiceOwnedDirectoryRemoved bool   `json:"service_owned_directory_removed"`
	StateDirectoryRemoved        bool   `json:"state_directory_removed"`
	QualificationParentRemoved   bool   `json:"qualification_parent_removed"`
	ServiceExeRemoved            bool   `json:"service_exe_removed"`
	Detail                       string `json:"detail,omitempty"`
}

type Manifest struct {
	SchemaVersion                            int                                 `json:"schema_version"`
	EvidenceKind                             string                              `json:"evidence_kind"`
	Repository                               string                              `json:"repository,omitempty"`
	Ref                                      string                              `json:"ref,omitempty"`
	Commit                                   string                              `json:"commit,omitempty"`
	WorkflowRunID                            string                              `json:"workflow_run_id,omitempty"`
	WorkflowAttempt                          string                              `json:"workflow_run_attempt,omitempty"`
	RecordedAtUTC                            string                              `json:"recorded_at_utc"`
	RunnerOS                                 string                              `json:"runner_os"`
	RunnerOSVersion                          string                              `json:"runner_os_version,omitempty"`
	GoVersion                                string                              `json:"go_version"`
	Architecture                             string                              `json:"architecture"`
	ServiceName                              string                              `json:"service_name,omitempty"`
	ServiceExecutable                        string                              `json:"service_executable,omitempty"`
	ServiceExeSHA256                         string                              `json:"service_executable_sha256,omitempty"`
	ServiceAccount                           AccountCheck                        `json:"service_account"`
	RunnerIdentity                           RunnerIdentity                      `json:"runner_identity"`
	SharedStateRootSDDL                      string                              `json:"shared_state_root_security_descriptor_sddl,omitempty"`
	SharedStateRootACECount                  uint16                              `json:"shared_state_root_ace_count,omitempty"`
	SharedStateRootOwnerSID                  string                              `json:"shared_state_root_owner_sid,omitempty"`
	SharedStateRootControllerDACLWrite       AccessObservation                   `json:"runner_controller_shared_state_root_write_dacl_observation"`
	SharedStateRootControllerOwnerWrite      AccessObservation                   `json:"runner_controller_shared_state_root_write_owner_observation"`
	SharedStateRootControllerDelete          AccessObservation                   `json:"runner_controller_shared_state_root_delete_observation"`
	SharedStateRootDACLWrite                 DenialCheck                         `json:"restricted_same_user_shared_state_root_write_dacl_check"`
	SharedStateRootOwnerWrite                DenialCheck                         `json:"restricted_same_user_shared_state_root_write_owner_check"`
	SharedStateRootDelete                    DenialCheck                         `json:"restricted_same_user_shared_state_root_delete_check"`
	QualificationParentSDDL                  string                              `json:"qualification_parent_security_descriptor_sddl,omitempty"`
	QualificationParentACECount              uint16                              `json:"qualification_parent_ace_count,omitempty"`
	QualificationParentOwnerSID              string                              `json:"qualification_parent_owner_sid,omitempty"`
	QualificationParentDACLWrite             DenialCheck                         `json:"restricted_same_user_qualification_parent_write_dacl_check"`
	QualificationParentOwnerWrite            DenialCheck                         `json:"restricted_same_user_qualification_parent_write_owner_check"`
	QualificationParentControllerDelete      AccessObservation                   `json:"runner_controller_qualification_parent_delete_observation"`
	QualificationParentControllerDeleteChild AccessObservation                   `json:"runner_controller_qualification_parent_delete_child_observation"`
	QualificationAncestors                   []AncestorSecurity                  `json:"qualification_path_ancestor_security"`
	RestrictedSameUserIdentity               winprobe.RestrictedSameUserIdentity `json:"restricted_same_user_token"`
	RunnerTempRestrictedDeleteChild          DenialCheck                         `json:"restricted_same_user_runner_temp_delete_child_check"`
	QualificationParentRestrictedDelete      DenialCheck                         `json:"restricted_same_user_qualification_parent_delete_check"`
	QualificationParentRestrictedDeleteChild DenialCheck                         `json:"restricted_same_user_qualification_parent_delete_child_check"`
	ServiceExecutableSDDL                    string                              `json:"service_executable_security_descriptor_sddl,omitempty"`
	ServiceExecutableACECount                uint16                              `json:"service_executable_ace_count,omitempty"`
	ServiceExecutableOwnerSID                string                              `json:"service_executable_owner_sid,omitempty"`
	ServiceExecutableRead                    DenialCheck                         `json:"runner_service_executable_read_check"`
	ServiceExecutableWrite                   DenialCheck                         `json:"restricted_same_user_service_executable_write_check"`
	ServiceExecutableDelete                  DenialCheck                         `json:"restricted_same_user_service_executable_delete_check"`
	ServiceExecutableDACLWrite               DenialCheck                         `json:"restricted_same_user_service_executable_write_dacl_check"`
	ServiceExecutableOwnerWrite              DenialCheck                         `json:"restricted_same_user_service_executable_write_owner_check"`
	ProtectFlags                             uint32                              `json:"protect_flags"`
	ProtectFlagsHex                          string                              `json:"protect_flags_hex"`
	UnprotectFlags                           uint32                              `json:"unprotect_flags"`
	UnprotectFlagsHex                        string                              `json:"unprotect_flags_hex"`
	DPAPIScope                               string                              `json:"dpapi_scope"`
	LocalMachineFlagSet                      bool                                `json:"local_machine_flag_set"`
	EnvelopeRead                             DenialCheck                         `json:"restricted_same_user_envelope_access_check"`
	ProtectedDirectoryDACLWrite              DenialCheck                         `json:"restricted_same_user_protected_directory_write_dacl_check"`
	ProtectedDirectoryOwnerWrite             DenialCheck                         `json:"restricted_same_user_protected_directory_write_owner_check"`
	EnvelopeDACLWrite                        DenialCheck                         `json:"restricted_same_user_envelope_write_dacl_check"`
	EnvelopeOwnerWrite                       DenialCheck                         `json:"restricted_same_user_envelope_write_owner_check"`
	ProtectedDirectoryEnumerate              DenialCheck                         `json:"restricted_same_user_protected_directory_enumerate_check"`
	ProtectedDirectoryDelete                 DenialCheck                         `json:"restricted_same_user_protected_directory_delete_check"`
	EnvelopeDelete                           DenialCheck                         `json:"restricted_same_user_envelope_delete_check"`
	EnvelopeReplace                          DenialCheck                         `json:"restricted_same_user_envelope_replace_check"`
	WrongIdentityDPAPI                       DenialCheck                         `json:"runner_wrong_identity_unprotect_check"`
	SameIdentityControl                      SameIdentityControl                 `json:"same_localservice_new_process_control"`
	SameUserPeerProcess                      *PeerProcessEvidence                `json:"same_user_peer_process"`
	Receipts                                 []string                            `json:"retained_receipts"`
	Stages                                   []EvidenceStage                     `json:"stages"`
	Cleanup                                  CleanupEvidence                     `json:"cleanup"`
	Conclusion                               string                              `json:"conclusion"`
}

func Qualify(stateDir, evidenceDir string) (retErr error) {
	tempRoot := os.Getenv("RUNNER_TEMP")
	if tempRoot == "" {
		tempRoot = os.TempDir()
	}
	stateDir, evidenceDir, err := contract.ValidateQualificationPaths(tempRoot, stateDir, evidenceDir)
	if err != nil {
		return fmt.Errorf("qualification paths are unsafe: %w", err)
	}
	if err := os.Mkdir(evidenceDir, 0700); err != nil {
		return fmt.Errorf("create new evidence directory: %w", err)
	}
	manifest := Manifest{
		SchemaVersion:       contract.QualificationSchemaVersion,
		EvidenceKind:        "disposable-synthetic-localservice-dpapi-qualification",
		Repository:          os.Getenv("GITHUB_REPOSITORY"),
		Ref:                 os.Getenv("GITHUB_REF"),
		Commit:              os.Getenv("GITHUB_SHA"),
		WorkflowRunID:       os.Getenv("GITHUB_RUN_ID"),
		WorkflowAttempt:     os.Getenv("GITHUB_RUN_ATTEMPT"),
		RecordedAtUTC:       time.Now().UTC().Format(time.RFC3339Nano),
		RunnerOS:            os.Getenv("ImageOS"),
		RunnerOSVersion:     os.Getenv("ImageVersion"),
		GoVersion:           runtime.Version(),
		Architecture:        runtime.GOARCH,
		ProtectFlags:        contract.ExpectedProtectFlags,
		ProtectFlagsHex:     fmt.Sprintf("0x%08x", contract.ExpectedProtectFlags),
		UnprotectFlags:      contract.ExpectedUnprotectFlags,
		UnprotectFlagsHex:   fmt.Sprintf("0x%08x", contract.ExpectedUnprotectFlags),
		DPAPIScope:          contract.DefaultCurrentUserDPAPIScope,
		LocalMachineFlagSet: contract.ExpectedProtectFlags&contract.CryptProtectLocalMachine != 0,
		Receipts:            []string{},
		Stages:              []EvidenceStage{},
		Conclusion:          "incomplete",
	}
	stage := func(name, status, detail string, code uint32) {
		manifest.Stages = append(manifest.Stages, EvidenceStage{
			Name: name, Status: status, Detail: detail, Win32Error: code,
			AtUTC: time.Now().UTC().Format(time.RFC3339Nano),
		})
	}
	var serviceManager *mgr.Mgr
	var service *mgr.Service
	var serviceName string
	var serviceExe string
	var imageLock *os.File
	var runnerSID string
	var serviceSIDText string
	var protectedDirectoryMayExist bool
	var qualificationParentCreated bool
	defer func() {
		if service != nil && serviceSIDText != "" && protectedDirectoryMayExist && !manifest.Cleanup.ServiceOwnedDirectoryRemoved {
			stage("protected_state_cleanup_retry", "started", "attempting service-owned cleanup before removing SCM identity", 0)
			cleanupActionErr := runServiceAction(service, stateDir, evidenceDir, serviceExe, imageLock, serviceSIDText, "cleanup", "", &manifest, stage)
			if cleanupActionErr == nil {
				cleanupReceipt, receiptErr := readReceipt(stateDir, "cleanup")
				if receiptErr == nil && cleanupReceipt.Result == "passed" && cleanupReceipt.ProtectedDirectoryRemoved {
					manifest.Cleanup.ServiceOwnedDirectoryRemoved = true
					manifest.Receipts = appendUnique(manifest.Receipts, "receipt-cleanup.json")
					_ = copyReceipt(stateDir, evidenceDir, "cleanup")
					stage("protected_state_cleanup_retry", "passed", "service removed protected synthetic directory", 0)
				} else {
					stage("protected_state_cleanup_retry", "failed", "service cleanup receipt did not confirm removal", nativeCode(receiptErr))
				}
			} else {
				stage("protected_state_cleanup_retry", "failed", "could not run service-owned cleanup before service deletion", nativeCode(cleanupActionErr))
			}
		}
		cleanupErr := cleanupService(serviceManager, service, serviceName, stateDir, serviceExe, imageLock, runnerSID, &manifest.Cleanup)
		if cleanupErr != nil {
			stage("cleanup", "failed", cleanupErr.Error(), nativeCode(cleanupErr))
			if retErr == nil {
				retErr = cleanupErr
			}
		} else {
			stage("cleanup", "passed", "temporary SCM service and synthetic state removed", 0)
		}
		if qualificationParentCreated && manifest.Cleanup.StateDirectoryRemoved {
			if err := cleanupQualificationParent(filepath.Dir(stateDir), runnerSID); err != nil {
				stage("qualification_parent_cleanup", "failed", "could not remove the empty protected qualification parent", nativeCode(err))
				manifest.Cleanup.Detail = err.Error()
				manifest.Cleanup.QualificationParentRemoved = false
				if retErr == nil {
					retErr = err
				}
			} else {
				manifest.Cleanup.QualificationParentRemoved = true
				stage("qualification_parent_cleanup", "passed", "empty protected qualification parent was removed after state cleanup", 0)
			}
		}
		if retErr != nil {
			manifest.Conclusion = "failed"
		} else {
			manifest.Conclusion = "passed-feasibility-only"
		}
		if err := writeJSON(filepath.Join(evidenceDir, "qualification.json"), manifest); err != nil && retErr == nil {
			retErr = fmt.Errorf("write qualification manifest: %w", err)
		}
	}()

	runnerToken, err := winprobe.SnapshotIdentity("")
	if err != nil {
		stage("runner_identity", "failed", "could not query runner token identity and privileges", nativeCode(err))
		return err
	}
	runnerSID = runnerToken.UserSID
	adminSID, _ := windows.StringToSid("S-1-5-32-544")
	adminMember, err := windows.GetCurrentProcessToken().IsMember(adminSID)
	if err != nil {
		stage("runner_identity", "failed", "could not query runner Administrators membership", nativeCode(err))
		return err
	}
	manifest.RunnerIdentity = RunnerIdentity{
		UserSID: runnerSID, AdministratorsGroupMember: adminMember,
		TokenElevated: runnerToken.TokenElevated,
		TokenGroups:   runnerToken.TokenGroups, TokenPrivileges: runnerToken.TokenPrivileges,
	}
	if runnerSID == contract.LocalServiceSID {
		err := fmt.Errorf("qualification controller must run as an identity distinct from LocalService")
		stage("runner_identity", "failed", err.Error(), 0)
		return err
	}
	stage("runner_identity", "passed", "controller identity is distinct from the LocalService token", 0)
	manifest.QualificationAncestors, err = captureAncestorSecurity(tempRoot)
	if err != nil {
		stage("qualification_ancestor_security_readback", "failed", "could not capture the RUNNER_TEMP ancestor security descriptors", nativeCode(err))
		return err
	}
	stage("qualification_ancestor_security_readback", "passed", "captured owner, DACL, and ACE count for RUNNER_TEMP and each existing path ancestor", 0)
	var tempDeleteChildErr error
	err = winprobe.WithRestrictedSameUserToken(func(identity winprobe.RestrictedSameUserIdentity) error {
		manifest.RestrictedSameUserIdentity = identity
		tempDeleteChildErr = winprobe.TryOpenAccess(tempRoot, contract.FileDeleteChildAccessMask)
		return nil
	})
	if err != nil {
		stage("runner_temp_restricted_token", "failed", "could not create, verify, impersonate, or reliably revert the same-user restricted token", nativeCode(err))
		return err
	}
	manifest.RunnerTempRestrictedDeleteChild = accessCheck("runner_temp_restricted_delete_child", "FILE_DELETE_CHILD", contract.FileDeleteChildAccessMask, tempDeleteChildErr)
	if !manifest.RunnerTempRestrictedDeleteChild.Denied {
		message := fmt.Sprintf("restricted same-user token could request FILE_DELETE_CHILD on RUNNER_TEMP; received Win32 code %d", manifest.RunnerTempRestrictedDeleteChild.Win32Error)
		stage("runner_temp_restricted_delete_child", "failed", message, manifest.RunnerTempRestrictedDeleteChild.Win32Error)
		return fmt.Errorf("%s", message)
	}
	stage("runner_temp_restricted_delete_child", "passed", "same-user restricted token was denied FILE_DELETE_CHILD on RUNNER_TEMP", manifest.RunnerTempRestrictedDeleteChild.Win32Error)

	parentDACL, err := contract.QualificationParentDACL(runnerSID)
	if err != nil {
		stage("qualification_parent_dacl", "failed", "could not build the runner-denied state-parent DACL", 0)
		return err
	}
	parentSDDL := "O:" + contract.LocalSystemSID + parentDACL
	stateParent := filepath.Dir(stateDir)
	if err := winprobe.CreateRestrictedDirectoryWithRestorePrivilege(stateParent, parentSDDL); err != nil {
		if _, statErr := os.Stat(stateParent); statErr == nil {
			qualificationParentCreated = true
		}
		stage("qualification_parent_create", "failed", "could not create the isolated state parent with the protected DACL", nativeCode(err))
		return err
	}
	qualificationParentCreated = true
	stage("qualification_parent_create", "passed", "created a fresh SYSTEM-owned parent with runner child-replacement rights denied", 0)
	manifest.QualificationParentSDDL, manifest.QualificationParentACECount, err = winprobe.ObjectSecurityDescriptor(stateParent)
	if err != nil {
		stage("qualification_parent_security_readback", "failed", "could not read the protected qualification-parent descriptor", nativeCode(err))
		return err
	}
	manifest.QualificationParentOwnerSID, err = winprobe.ObjectOwnerSID(stateParent)
	if err != nil {
		stage("qualification_parent_security_readback", "failed", "could not read the qualification-parent owner", nativeCode(err))
		return err
	}
	expectedParentDACL, err := winprobe.CanonicalDACL(parentDACL)
	if err != nil {
		stage("qualification_parent_security_readback", "failed", "could not canonicalize the expected qualification-parent DACL", nativeCode(err))
		return err
	}
	actualParentDACL, err := winprobe.CanonicalDACL(manifest.QualificationParentSDDL)
	if err != nil {
		stage("qualification_parent_security_readback", "failed", "could not canonicalize the observed qualification-parent DACL", nativeCode(err))
		return err
	}
	if !strings.EqualFold(manifest.QualificationParentOwnerSID, contract.LocalSystemSID) || manifest.QualificationParentACECount != 5 || !strings.EqualFold(actualParentDACL, expectedParentDACL) {
		err := fmt.Errorf("qualification-parent owner or DACL differs from the protected policy: owner=%q ACEs=%d DACL=%q", manifest.QualificationParentOwnerSID, manifest.QualificationParentACECount, actualParentDACL)
		stage("qualification_parent_security_readback", "failed", err.Error(), 0)
		return err
	}
	stage("qualification_parent_security_readback", "passed", "observed SYSTEM owner and exact protected DACL", 0)
	var parentDeleteErr error
	err = winprobe.WithRestrictedSameUserToken(func(identity winprobe.RestrictedSameUserIdentity) error {
		manifest.RestrictedSameUserIdentity = identity
		parentDeleteErr = winprobe.TryOpenAccess(stateParent, contract.DeleteAccessMask)
		return nil
	})
	if err != nil {
		stage("qualification_parent_restricted_token", "failed", "could not create, verify, impersonate, or reliably revert the same-user restricted token", nativeCode(err))
		return err
	}
	manifest.QualificationParentRestrictedDelete = accessCheck("restricted_same_user_qualification_parent_delete", "DELETE", contract.DeleteAccessMask, parentDeleteErr)
	if !manifest.QualificationParentRestrictedDelete.Denied {
		message := fmt.Sprintf("restricted same-user token could request DELETE on the qualification parent; received Win32 code %d", manifest.QualificationParentRestrictedDelete.Win32Error)
		stage("qualification_parent_restricted_delete", "failed", message, manifest.QualificationParentRestrictedDelete.Win32Error)
		return fmt.Errorf("%s", message)
	}
	stage("qualification_parent_restricted_delete", "passed", "same-user restricted token was denied DELETE on the SYSTEM-owned qualification parent", manifest.QualificationParentRestrictedDelete.Win32Error)
	var parentDeleteChildErr error
	err = winprobe.WithRestrictedSameUserToken(func(identity winprobe.RestrictedSameUserIdentity) error {
		manifest.RestrictedSameUserIdentity = identity
		parentDeleteChildErr = winprobe.TryOpenAccess(stateParent, contract.FileDeleteChildAccessMask)
		return nil
	})
	if err != nil {
		stage("qualification_parent_restricted_token", "failed", "could not create, verify, impersonate, or reliably revert the same-user restricted token", nativeCode(err))
		return err
	}
	manifest.QualificationParentRestrictedDeleteChild = accessCheck("restricted_same_user_qualification_parent_delete_child", "FILE_DELETE_CHILD", contract.FileDeleteChildAccessMask, parentDeleteChildErr)
	if !manifest.QualificationParentRestrictedDeleteChild.Denied {
		message := fmt.Sprintf("restricted same-user token could request FILE_DELETE_CHILD on the qualification parent; received Win32 code %d", manifest.QualificationParentRestrictedDeleteChild.Win32Error)
		stage("qualification_parent_restricted_delete_child", "failed", message, manifest.QualificationParentRestrictedDeleteChild.Win32Error)
		return fmt.Errorf("%s", message)
	}
	stage("qualification_parent_restricted_delete_child", "passed", "same-user restricted token was denied FILE_DELETE_CHILD on the SYSTEM-owned qualification parent", manifest.QualificationParentRestrictedDeleteChild.Win32Error)
	if err := checkPeerDACLWriteDenied(stateParent, "restricted_same_user_qualification_parent_write_dacl", "qualification parent", &manifest.QualificationParentDACLWrite, stage); err != nil {
		return err
	}
	if err := checkPeerOwnerWriteDenied(stateParent, "restricted_same_user_qualification_parent_write_owner", "qualification parent", &manifest.QualificationParentOwnerWrite, stage); err != nil {
		return err
	}
	manifest.QualificationParentControllerDelete = observeControllerAccess(stateParent, "runner_controller_qualification_parent_delete", "DELETE", contract.DeleteAccessMask)
	stage("runner_controller_qualification_parent_delete_observation", "observed", manifest.QualificationParentControllerDelete.Detail, manifest.QualificationParentControllerDelete.Win32Error)
	manifest.QualificationParentControllerDeleteChild = observeControllerAccess(stateParent, "runner_controller_qualification_parent_delete_child", "FILE_DELETE_CHILD", contract.FileDeleteChildAccessMask)
	stage("runner_controller_qualification_parent_delete_child_observation", "observed", manifest.QualificationParentControllerDeleteChild.Detail, manifest.QualificationParentControllerDeleteChild.Win32Error)

	bootstrapRootDACL, err := contract.SharedStateBootstrapDACL(runnerSID)
	if err != nil {
		stage("shared_state_bootstrap_dacl", "failed", "could not build pre-registration controller/LocalService DACL", 0)
		return err
	}
	stateRootSDDL := "O:" + contract.LocalSystemSID + bootstrapRootDACL
	if err := winprobe.CreateRestrictedDirectoryWithRestorePrivilege(stateDir, stateRootSDDL); err != nil {
		stage("shared_state_bootstrap_create", "failed", "could not create the state root with SYSTEM ownership and a protected bootstrap DACL", nativeCode(err))
		return err
	}
	stage("shared_state_bootstrap_create", "passed", "created the controller root with SYSTEM owner and protected DACL before SCM registration", 0)

	serviceName, err = uniqueServiceName()
	if err != nil {
		stage("service_name_generation", "failed", err.Error(), 0)
		return err
	}
	manifest.ServiceName = serviceName
	executable, err := os.Executable()
	if err != nil {
		stage("service_binary_lookup", "failed", "could not resolve qualification executable", nativeCode(err))
		return err
	}
	serviceExe = filepath.Join(stateDir, "bhg-localservice-dpapi.exe")
	image, err := os.ReadFile(executable)
	if err != nil {
		stage("service_binary_copy", "failed", "could not read qualification executable", nativeCode(err))
		return err
	}
	manifest.ServiceExecutable = serviceExe
	manifest.ServiceExeSHA256 = winprobe.SHA256Hex(image)
	createImageDACL, err := contract.ServiceExecutableCreateDACL(runnerSID)
	if err != nil {
		stage("service_binary_dacl", "failed", "could not build bounded service-image creation DACL", 0)
		return err
	}
	bootstrapImageDACL, err := contract.ServiceExecutableBootstrapDACL(runnerSID)
	if err != nil {
		stage("service_binary_dacl", "failed", "could not build pre-registration service-image DACL", 0)
		return err
	}
	if err := winprobe.WriteRestrictedFileWithRestorePrivilege(
		serviceExe,
		"O:"+contract.LocalSystemSID+createImageDACL,
		"O:"+contract.LocalSystemSID+bootstrapImageDACL,
		image,
	); err != nil {
		stage("service_binary_copy", "failed", "could not create and harden the service image before SCM registration", nativeCode(err))
		return err
	}
	manifest.Cleanup.ServiceExecutableCreated = true
	stage("service_binary_copy", "passed", "copied synthetic runner image through one write-only handle and applied SYSTEM ownership plus read-only runner access before SCM registration", 0)

	manifest.SharedStateRootSDDL, manifest.SharedStateRootACECount, err = winprobe.ObjectSecurityDescriptor(stateDir)
	if err != nil {
		stage("shared_state_dacl_readback", "failed", "could not read pre-registration state-root descriptor", nativeCode(err))
		return err
	}
	manifest.SharedStateRootOwnerSID, err = winprobe.ObjectOwnerSID(stateDir)
	if err != nil {
		stage("shared_state_dacl_readback", "failed", "could not read pre-registration state-root owner", nativeCode(err))
		return err
	}
	expectedRootBootstrap, err := winprobe.CanonicalDACL(bootstrapRootDACL)
	if err != nil {
		stage("shared_state_dacl_readback", "failed", "could not canonicalize pre-registration root DACL", nativeCode(err))
		return err
	}
	actualRootBootstrap, err := winprobe.CanonicalDACL(manifest.SharedStateRootSDDL)
	if err != nil {
		stage("shared_state_dacl_readback", "failed", "could not canonicalize observed pre-registration root DACL", nativeCode(err))
		return err
	}
	if !strings.EqualFold(manifest.SharedStateRootOwnerSID, contract.LocalSystemSID) || manifest.SharedStateRootACECount != 6 || !strings.EqualFold(actualRootBootstrap, expectedRootBootstrap) {
		err := fmt.Errorf("pre-registration state-root owner or DACL differs from protected bootstrap policy: owner=%q ACEs=%d DACL=%q", manifest.SharedStateRootOwnerSID, manifest.SharedStateRootACECount, actualRootBootstrap)
		stage("shared_state_dacl_readback", "failed", err.Error(), 0)
		return err
	}
	stage("shared_state_dacl_readback", "passed", "pre-registration root is SYSTEM-owned with the protected expected DACL; explicit peer probes and controller effective access are recorded separately", 0)
	manifest.SharedStateRootControllerDACLWrite = observeControllerAccess(stateDir, "runner_controller_shared_state_root_write_dacl", "WRITE_DAC", contract.WriteDACLAccessMask)
	stage("runner_controller_shared_state_root_write_dacl_observation", "observed", manifest.SharedStateRootControllerDACLWrite.Detail, manifest.SharedStateRootControllerDACLWrite.Win32Error)
	manifest.SharedStateRootControllerOwnerWrite = observeControllerAccess(stateDir, "runner_controller_shared_state_root_write_owner", "WRITE_OWNER", contract.WriteOwnerAccessMask)
	stage("runner_controller_shared_state_root_write_owner_observation", "observed", manifest.SharedStateRootControllerOwnerWrite.Detail, manifest.SharedStateRootControllerOwnerWrite.Win32Error)
	manifest.SharedStateRootControllerDelete = observeControllerAccess(stateDir, "runner_controller_shared_state_root_delete", "DELETE", contract.DeleteAccessMask)
	stage("runner_controller_shared_state_root_delete_observation", "observed", manifest.SharedStateRootControllerDelete.Detail, manifest.SharedStateRootControllerDelete.Win32Error)
	if err := checkPeerDACLWriteDenied(stateDir, "restricted_same_user_shared_state_root_write_dacl", "shared state root", &manifest.SharedStateRootDACLWrite, stage); err != nil {
		return err
	}
	if err := checkPeerOwnerWriteDenied(stateDir, "restricted_same_user_shared_state_root_write_owner", "shared state root", &manifest.SharedStateRootOwnerWrite, stage); err != nil {
		return err
	}
	if err := checkRunnerPathReplacementBoundaries(stateDir, &manifest, stage); err != nil {
		return err
	}

	manifest.ServiceExecutableSDDL, manifest.ServiceExecutableACECount, err = winprobe.ObjectSecurityDescriptor(serviceExe)
	if err != nil {
		stage("service_executable_dacl_readback", "failed", "could not read pre-registration service-image descriptor", nativeCode(err))
		return err
	}
	manifest.ServiceExecutableOwnerSID, err = winprobe.ObjectOwnerSID(serviceExe)
	if err != nil {
		stage("service_executable_dacl_readback", "failed", "could not read pre-registration service-image owner", nativeCode(err))
		return err
	}
	expectedImageBootstrap, err := winprobe.CanonicalDACL(bootstrapImageDACL)
	if err != nil {
		stage("service_executable_dacl_readback", "failed", "could not canonicalize pre-registration service-image DACL", nativeCode(err))
		return err
	}
	actualImageBootstrap, err := winprobe.CanonicalDACL(manifest.ServiceExecutableSDDL)
	if err != nil {
		stage("service_executable_dacl_readback", "failed", "could not canonicalize observed pre-registration image DACL", nativeCode(err))
		return err
	}
	if !strings.EqualFold(manifest.ServiceExecutableOwnerSID, contract.LocalSystemSID) || manifest.ServiceExecutableACECount != 5 || !strings.EqualFold(actualImageBootstrap, expectedImageBootstrap) {
		err := fmt.Errorf("pre-registration service image owner or DACL differs from protected bootstrap policy: owner=%q ACEs=%d DACL=%q", manifest.ServiceExecutableOwnerSID, manifest.ServiceExecutableACECount, actualImageBootstrap)
		stage("service_executable_dacl_readback", "failed", err.Error(), 0)
		return err
	}
	stage("service_executable_dacl_readback", "passed", "pre-registration image is SYSTEM-owned; runner receives read-only hash access and LocalService can execute it", 0)
	if err := checkRunnerServiceImageAccess(serviceExe, manifest.ServiceExeSHA256, &manifest, stage); err != nil {
		return err
	}
	imageLock, _, err = winprobe.OpenVerifiedReadLock(serviceExe, manifest.ServiceExeSHA256)
	if err != nil {
		stage("service_image_pre_registration_lock", "failed", "could not hash and lock the exact on-disk image before SCM registration", nativeCode(err))
		return err
	}
	stage("service_image_pre_registration_lock", "passed", "on-disk image matches the expected SHA-256 and is held against write/delete opens before SCM registration", 0)

	serviceManager, err = mgr.Connect()
	if err != nil {
		stage("scm_connect", "failed", "could not connect to the Service Control Manager", nativeCode(err))
		return err
	}
	service, err = serviceManager.CreateService(serviceName, serviceExe, mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        windows.SERVICE_DEMAND_START,
		ErrorControl:     windows.SERVICE_ERROR_NORMAL,
		ServiceStartName: contract.ExpectedServiceAccountName,
		DisplayName:      "BHG disposable LocalService DPAPI spike",
		Description:      "Synthetic-only one-run DPAPI qualification service",
		SidType:          contract.ServiceSIDTypeUnrestricted,
	}, "--service", "--state-dir="+stateDir, "--service-name="+serviceName)
	if err != nil {
		stage("scm_service_create", "failed", "CreateService with LocalService and service SID failed after state and image DACL hardening", nativeCode(err))
		return err
	}
	stage("scm_service_create", "passed", "demand-start own-process service registered only after the state root and service image were hardened", 0)

	config, err := service.Config()
	if err != nil {
		stage("scm_service_config_readback", "failed", "QueryServiceConfig/QueryServiceConfig2 failed", nativeCode(err))
		return err
	}
	serviceSID, _, _, err := windows.LookupSID("", "NT SERVICE\\"+serviceName)
	if err != nil {
		stage("service_sid_lookup", "failed", "could not resolve the SCM service SID", nativeCode(err))
		return err
	}
	serviceSIDText = serviceSID.String()
	manifest.ServiceAccount = AccountCheck{
		ExpectedAccount: contract.ExpectedServiceAccountName,
		ObservedAccount: config.ServiceStartName,
		ServiceSIDType:  config.SidType,
		ServiceSID:      serviceSIDText,
	}
	manifest.RunnerIdentity.ServiceSIDMember, err = windows.GetCurrentProcessToken().IsMember(serviceSID)
	if err != nil {
		stage("service_sid_membership_query", "failed", "could not query service SID in runner token", nativeCode(err))
		return err
	}
	for i := range manifest.RunnerIdentity.TokenGroups {
		if manifest.RunnerIdentity.TokenGroups[i].SID == serviceSIDText {
			manifest.RunnerIdentity.ServiceSIDMember = true
		}
	}
	if !strings.EqualFold(config.ServiceStartName, contract.ExpectedServiceAccountName) || config.SidType != contract.ServiceSIDTypeUnrestricted {
		err := fmt.Errorf("SCM readback did not match the LocalService account and unrestricted service SID")
		stage("scm_service_config_readback", "failed", err.Error(), 0)
		return err
	}
	if manifest.RunnerIdentity.ServiceSIDMember {
		err := fmt.Errorf("service SID unexpectedly appears in the unrelated runner token")
		stage("service_sid_membership_query", "failed", err.Error(), 0)
		return err
	}
	stage("scm_service_config_readback", "passed", "SCM reports exact LocalService account and unrestricted service SID", 0)

	sharedDACL, err := contract.SharedStateDACL(runnerSID, serviceSIDText)
	if err != nil {
		stage("shared_state_dacl", "failed", "could not build exact controller/service DACL", 0)
		return err
	}
	if err := winprobe.SetProtectedDACLWithRestorePrivilege(stateDir, sharedDACL); err != nil {
		stage("shared_state_dacl", "failed", "could not replace the bootstrap LocalService ACE with the exact service SID", nativeCode(err))
		return err
	}
	manifest.SharedStateRootSDDL, manifest.SharedStateRootACECount, err = winprobe.ObjectSecurityDescriptor(stateDir)
	if err != nil {
		stage("shared_state_dacl_readback", "failed", "could not read final state-root security descriptor", nativeCode(err))
		return err
	}
	manifest.SharedStateRootOwnerSID, err = winprobe.ObjectOwnerSID(stateDir)
	if err != nil {
		stage("shared_state_dacl_readback", "failed", "could not read final state-root owner SID", nativeCode(err))
		return err
	}
	expectedSharedStateSDDL, err := winprobe.CanonicalDACL(sharedDACL)
	if err != nil {
		stage("shared_state_dacl_readback", "failed", "could not canonicalize expected state-root DACL", nativeCode(err))
		return err
	}
	actualSharedStateDACL, err := winprobe.CanonicalDACL(manifest.SharedStateRootSDDL)
	if err != nil {
		stage("shared_state_dacl_readback", "failed", "could not canonicalize observed state-root DACL", nativeCode(err))
		return err
	}
	if !strings.EqualFold(manifest.SharedStateRootOwnerSID, contract.LocalSystemSID) || manifest.SharedStateRootACECount != 6 || !strings.EqualFold(actualSharedStateDACL, expectedSharedStateSDDL) {
		err := fmt.Errorf("final state-root descriptor differs from expected SYSTEM-owner policy: owner=%q ACEs=%d DACL=%q", manifest.SharedStateRootOwnerSID, manifest.SharedStateRootACECount, actualSharedStateDACL)
		stage("shared_state_dacl_readback", "failed", err.Error(), 0)
		return err
	}
	stage("shared_state_dacl_readback", "passed", "final state root retains SYSTEM ownership, exact service SID ACEs, and OWNER RIGHTS controls", 0)

	serviceExeDACL, err := contract.ServiceExecutableDACL(runnerSID, serviceSIDText)
	if err != nil {
		stage("service_executable_dacl", "failed", "could not build exact service-image DACL", 0)
		return err
	}
	if err := winprobe.SetProtectedDACLWithRestorePrivilege(serviceExe, serviceExeDACL); err != nil {
		stage("service_executable_dacl", "failed", "could not replace bootstrap LocalService ACE with the exact service SID", nativeCode(err))
		return err
	}
	manifest.ServiceExecutableSDDL, manifest.ServiceExecutableACECount, err = winprobe.ObjectSecurityDescriptor(serviceExe)
	if err != nil {
		stage("service_executable_dacl_readback", "failed", "could not read exact service image DACL", nativeCode(err))
		return err
	}
	manifest.ServiceExecutableOwnerSID, err = winprobe.ObjectOwnerSID(serviceExe)
	if err != nil {
		stage("service_executable_dacl_readback", "failed", "could not read service image owner SID", nativeCode(err))
		return err
	}
	expectedServiceExeSDDL, err := winprobe.CanonicalDACL(serviceExeDACL)
	if err != nil {
		stage("service_executable_dacl_readback", "failed", "could not canonicalize expected service image DACL", nativeCode(err))
		return err
	}
	actualServiceExeDACL, err := winprobe.CanonicalDACL(manifest.ServiceExecutableSDDL)
	if err != nil {
		stage("service_executable_dacl_readback", "failed", "could not canonicalize observed service image DACL", nativeCode(err))
		return err
	}
	if !strings.EqualFold(manifest.ServiceExecutableOwnerSID, contract.LocalSystemSID) || manifest.ServiceExecutableACECount != 5 || !strings.EqualFold(actualServiceExeDACL, expectedServiceExeSDDL) {
		err := fmt.Errorf("final service image descriptor differs from exact SYSTEM/service/read-only-controller policy: owner=%q ACEs=%d DACL=%q", manifest.ServiceExecutableOwnerSID, manifest.ServiceExecutableACECount, actualServiceExeDACL)
		stage("service_executable_dacl_readback", "failed", err.Error(), 0)
		return err
	}
	stage("service_executable_dacl_readback", "passed", "exact service image DACL is SYSTEM-owned and grants runner read-only hash access", 0)
	stage("service_image_policy", "passed", "post-registration DACL narrows execute access from LocalService to the exact service SID without granting runner write/delete", 0)
	protectedDirectoryMayExist = true
	if err := runServiceAction(service, stateDir, evidenceDir, serviceExe, imageLock, serviceSIDText, "initialize", "", &manifest, stage); err != nil {
		return err
	}
	initReceipt, err := readReceipt(stateDir, "initialize")
	if err != nil {
		stage("initialize_receipt_read", "failed", "could not read initialization receipt", nativeCode(err))
		return err
	}
	manifest.Receipts = append(manifest.Receipts, "receipt-initialize.json")
	if initReceipt.Result != "passed" || len(initReceipt.SyntheticKeySHA256) != 64 || initReceipt.SyntheticKeyBytes != contract.ExpectedSyntheticKeyLength {
		err := fmt.Errorf("service initialization receipt failed contract checks")
		stage("initialize_receipt_validation", "failed", err.Error(), 0)
		_ = copyReceipt(stateDir, evidenceDir, "initialize")
		return err
	}
	if initReceipt.LocalMachineFlagSet || initReceipt.ProtectFlags != contract.ExpectedProtectFlags || initReceipt.DPAPIScope != contract.DefaultCurrentUserDPAPIScope {
		err := fmt.Errorf("service receipt reported an unexpected DPAPI scope or flags")
		stage("dpapi_scope_readback", "failed", err.Error(), 0)
		_ = copyReceipt(stateDir, evidenceDir, "initialize")
		return err
	}
	if err := copyReceipt(stateDir, evidenceDir, "initialize"); err != nil {
		stage("initialize_receipt_retention", "failed", "could not retain nonsecret init receipt", nativeCode(err))
		return err
	}
	stage("initialize_receipt_validation", "passed", "random 32-byte key protected by LocalService; only SHA-256 and ciphertext metadata retained", 0)

	var boundaryFailures []error
	if err := checkPeerEnvelopeDenied(stateDir, initReceipt, &manifest); err != nil {
		stage("same_user_peer_envelope_read_denial", "failed", err.Error(), nativeCode(err))
		boundaryFailures = append(boundaryFailures, err)
	} else {
		stage("same_user_peer_envelope_read_denial", "passed", "restricted same-user peer received ERROR_ACCESS_DENIED for envelope read", manifest.EnvelopeRead.Win32Error)
	}
	if err := checkProtectedDirectoryBoundaries(stateDir, &manifest, stage); err != nil {
		boundaryFailures = append(boundaryFailures, err)
	}
	if len(boundaryFailures) > 0 {
		return fmt.Errorf("one or more runner protected-path probes failed: %w", errors.Join(boundaryFailures...))
	}
	peerEvidence, err := qualifySameUserPeerProcess(stateDir, serviceExe, runnerSID)
	manifest.SameUserPeerProcess = &peerEvidence
	if err != nil {
		stage("same_user_peer_process_boundary", "failed", "a distinct process with the same Windows user token did not receive the expected exact access denials", nativeCode(err))
		return err
	}
	stage("same_user_peer_process_boundary", "passed", fmt.Sprintf("distinct same-user process %d (child of %d) received ERROR_ACCESS_DENIED for %d protected-path rights", peerEvidence.ProcessID, peerEvidence.ParentProcessID, len(peerEvidence.Checks)), contract.AccessDeniedWin32Code)
	if err := checkWrongIdentityDPAPI(stateDir, &manifest); err != nil {
		stage("runner_wrong_identity_unprotect", "failed", err.Error(), nativeCode(err))
		return err
	}
	stage("runner_wrong_identity_unprotect", "passed", "runner read the deliberate ciphertext copy but DPAPI refused unprotect under a different logon", manifest.WrongIdentityDPAPI.Win32Error)

	if err := runServiceAction(service, stateDir, evidenceDir, serviceExe, imageLock, serviceSIDText, "recover", initReceipt.SyntheticKeySHA256, &manifest, stage); err != nil {
		return err
	}
	recoveryReceipt, err := readReceipt(stateDir, "recover")
	if err != nil {
		stage("recovery_receipt_read", "failed", "could not read recovery receipt", nativeCode(err))
		return err
	}
	manifest.Receipts = append(manifest.Receipts, "receipt-recover.json")
	if err := copyReceipt(stateDir, evidenceDir, "recover"); err != nil {
		stage("recovery_receipt_retention", "failed", "could not retain nonsecret restart receipt", nativeCode(err))
		return err
	}
	if recoveryReceipt.Result != "passed" || !recoveryReceipt.DigestMatches || recoveryReceipt.RecoveredKeySHA256 != initReceipt.SyntheticKeySHA256 ||
		initReceipt.ProcessCreationFileTime == 0 || recoveryReceipt.ProcessCreationFileTime == 0 ||
		initReceipt.ProcessCreationFileTime == recoveryReceipt.ProcessCreationFileTime {
		err := fmt.Errorf("restart receipt did not prove recovery of the same digest from a distinct service process instance")
		stage("restart_recovery_validation", "failed", err.Error(), 0)
		return err
	}
	manifest.SameIdentityControl = SameIdentityControl{
		Passed:                   true,
		InitialServicePID:        initReceipt.PID,
		RestartedServicePID:      recoveryReceipt.PID,
		InitialProcessCreation:   initReceipt.ProcessCreationFileTime,
		RestartedProcessCreation: recoveryReceipt.ProcessCreationFileTime,
		RecoveredDigestMatches:   recoveryReceipt.DigestMatches,
		Detail:                   "a distinct SCM-created process instance with the same LocalService account/profile unprotected the blob after restart; instance identity is checked by process creation FILETIME, not PID inequality; DPAPI is identity-bound and this is not same-identity process isolation",
	}
	stage("restart_recovery_validation", "passed", "SCM completed two separate one-shot service starts with a stop between them; distinct process creation FILETIMEs and the exact recovered digest were recorded", 0)
	if err := runServiceAction(service, stateDir, evidenceDir, serviceExe, imageLock, serviceSIDText, "cleanup", "", &manifest, stage); err != nil {
		return err
	}
	cleanupReceipt, err := readReceipt(stateDir, "cleanup")
	if err != nil {
		stage("service_owned_cleanup_receipt", "failed", "could not read service cleanup receipt", nativeCode(err))
		return err
	}
	if err := copyReceipt(stateDir, evidenceDir, "cleanup"); err != nil {
		stage("service_owned_cleanup_receipt", "failed", "could not retain service cleanup receipt", nativeCode(err))
		return err
	}
	manifest.Receipts = appendUnique(manifest.Receipts, "receipt-cleanup.json")
	if cleanupReceipt.Result != "passed" || !cleanupReceipt.ProtectedDirectoryRemoved {
		err := fmt.Errorf("service cleanup receipt did not confirm protected directory removal")
		stage("service_owned_cleanup_receipt", "failed", err.Error(), 0)
		return err
	}
	manifest.Cleanup.ServiceOwnedDirectoryRemoved = true
	stage("service_owned_cleanup_receipt", "passed", "LocalService removed the protected envelope directory before SCM deletion", 0)
	manifest.Conclusion = "passed-feasibility-only"
	return nil
}

func runServiceAction(service *mgr.Service, stateDir, evidenceDir, serviceExe string, imageLock *os.File, serviceSID, action, expectedHash string, manifest *Manifest, stage func(string, string, string, uint32)) error {
	command := serviceworker.Command{Action: action, ServiceSID: serviceSID, ExpectedKeyHash: expectedHash}
	if err := writeJSON(serviceworker.CommandPath(stateDir), command); err != nil {
		stage("write_"+action+"_command", "failed", "could not write synthetic operation command", nativeCode(err))
		return err
	}
	_ = os.Remove(serviceworker.ReceiptPath(stateDir, action))
	stage("write_"+action+"_command", "passed", "controller wrote one nonsecret action request", 0)
	imageStage := "service_image_prelaunch_hash_" + action
	if imageLock == nil {
		err := fmt.Errorf("service image read-lock handle is unavailable")
		stage(imageStage, "failed", err.Error(), 0)
		return err
	}
	pathHash, err := winprobe.SHA256File(serviceExe)
	if err != nil {
		stage(imageStage, "failed", "could not rehash the service image at its registered path immediately before StartService", nativeCode(err))
		return err
	}
	lockedHash, err := winprobe.HashOpenFile(imageLock)
	if err != nil {
		stage(imageStage, "failed", "could not rehash the locked service-image object immediately before StartService", nativeCode(err))
		return err
	}
	if manifest.ServiceExeSHA256 == "" || !strings.EqualFold(pathHash, manifest.ServiceExeSHA256) || !strings.EqualFold(lockedHash, manifest.ServiceExeSHA256) {
		err := fmt.Errorf("service image path digest %s or locked-object digest %s differs from expected candidate %s", pathHash, lockedHash, manifest.ServiceExeSHA256)
		stage(imageStage, "failed", err.Error(), 0)
		return err
	}
	stage(imageStage, "passed", fmt.Sprintf("registered path and locked service-image object both hash to %s immediately before launch", manifest.ServiceExeSHA256), 0)
	startErr := service.Start()
	if startErr != nil {
		stage("scm_start_"+action, "failed", "StartService returned an error", nativeCode(startErr))
		return startErr
	}
	stage("scm_start_"+action, "passed", "SCM accepted start request", 0)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		status, err := service.Query()
		if err != nil {
			stage("scm_poll_"+action, "failed", "QueryServiceStatus failed", nativeCode(err))
			return err
		}
		_, receiptErr := os.Stat(serviceworker.ReceiptPath(stateDir, action))
		if status.State == svc.Stopped && receiptErr == nil {
			processID := 0
			if receipt, receiptErr := readReceipt(stateDir, action); receiptErr == nil {
				processID = receipt.PID
			}
			stage("scm_stop_"+action, "passed", fmt.Sprintf("one-shot service stopped with Win32ExitCode=%d; receipt process PID=%d", status.Win32ExitCode, processID), status.Win32ExitCode)
			if status.Win32ExitCode != 0 {
				retainFailedServiceReceipt(stateDir, evidenceDir, action, manifest)
				return fmt.Errorf("service reported nonzero Win32 exit code %d", status.Win32ExitCode)
			}
			return nil
		}
		if status.State == svc.Stopped && receiptErr != nil {
			retainFailedServiceReceipt(stateDir, evidenceDir, "service-error", manifest)
			stage("scm_stop_"+action, "failed", fmt.Sprintf("service stopped before writing its action receipt; Win32ExitCode=%d", status.Win32ExitCode), status.Win32ExitCode)
			return fmt.Errorf("service stopped before writing %q receipt", action)
		}
		time.Sleep(100 * time.Millisecond)
	}
	status, err := service.Query()
	if err != nil {
		stage("scm_stop_"+action, "failed", "service did not complete before timeout; status query failed", nativeCode(err))
		return err
	}
	stage("scm_stop_"+action, "failed", fmt.Sprintf("service state %d did not stop within 30 seconds", status.State), status.Win32ExitCode)
	return fmt.Errorf("service action %q timed out with state %d", action, status.State)
}

func captureAncestorSecurity(path string) ([]AncestorSecurity, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve qualification temporary root: %w", err)
	}
	current := filepath.Clean(absolute)
	ancestors := make([]AncestorSecurity, 0, 8)
	for {
		sddl, aceCount, err := winprobe.ObjectSecurityDescriptor(current)
		if err != nil {
			return nil, fmt.Errorf("read ancestor security descriptor for %q: %w", current, err)
		}
		ownerSID, err := winprobe.ObjectOwnerSID(current)
		if err != nil {
			return nil, fmt.Errorf("read ancestor owner for %q: %w", current, err)
		}
		ancestors = append(ancestors, AncestorSecurity{Path: current, SDDL: sddl, ACECount: aceCount, OwnerSID: ownerSID})
		parent := filepath.Dir(current)
		if strings.EqualFold(parent, current) {
			break
		}
		current = parent
	}
	return ancestors, nil
}

func accessCheck(stageName, accessName string, accessMask uint32, err error) DenialCheck {
	code := nativeCode(err)
	check := DenialCheck{
		Stage: stageName, Denied: err != nil && code == contract.AccessDeniedWin32Code,
		ExpectedFailure: true,
		RequestedAccess: fmt.Sprintf("%s (0x%08x) via CreateFileW", accessName, accessMask),
		Win32Error:      code,
	}
	if err != nil {
		check.Detail = err.Error()
	} else {
		check.Detail = "unexpected access was granted"
	}
	return check
}

func observeControllerAccess(path, stageName, accessName string, accessMask uint32) AccessObservation {
	restorePrivilegeBefore, privilegeErr := winprobe.CurrentThreadPrivilegeState("SeRestorePrivilege")
	err := winprobe.TryOpenAccess(path, accessMask)
	restorePrivilegeAfter, afterPrivilegeErr := winprobe.CurrentThreadPrivilegeState("SeRestorePrivilege")
	observation := AccessObservation{
		Stage:           stageName,
		Granted:         err == nil,
		RequestedAccess: fmt.Sprintf("%s (0x%08x) via CreateFileW", accessName, accessMask),
		Win32Error:      nativeCode(err),
		TokenElevated:   windows.GetCurrentProcessToken().IsElevated(),
		Detail:          "controller effective access is diagnostic only; same-user peer denial is measured with the restricted same-user token",
	}
	if privilegeErr == nil {
		observation.RestorePrivilegeBefore = restorePrivilegeBefore
	} else {
		observation.Detail += "; could not snapshot pre-probe SeRestorePrivilege: " + privilegeErr.Error()
	}
	if afterPrivilegeErr == nil {
		observation.RestorePrivilegeAfter = restorePrivilegeAfter
	} else {
		observation.Detail += "; could not snapshot post-probe SeRestorePrivilege: " + afterPrivilegeErr.Error()
	}
	if err != nil {
		observation.Detail += ": " + err.Error()
	}
	return observation
}

func retainFailedServiceReceipt(stateDir, evidenceDir, action string, manifest *Manifest) {
	source := serviceworker.ReceiptPath(stateDir, action)
	if _, err := os.Stat(source); err != nil && action != "service-error" {
		source = serviceworker.ReceiptPath(stateDir, "service-error")
		action = "service-error"
	}
	if _, err := os.Stat(source); err != nil {
		return
	}
	if copyReceipt(stateDir, evidenceDir, action) == nil {
		name := "receipt-" + action + ".json"
		for _, existing := range manifest.Receipts {
			if existing == name {
				return
			}
		}
		manifest.Receipts = append(manifest.Receipts, name)
	}
}

func checkPeerEnvelopeDenied(stateDir string, receipt serviceworker.Receipt, manifest *Manifest) error {
	var err error
	var restrictedIdentity winprobe.RestrictedSameUserIdentity
	if tokenErr := winprobe.WithRestrictedSameUserToken(func(identity winprobe.RestrictedSameUserIdentity) error {
		restrictedIdentity = identity
		err = winprobe.TryOpenRead(serviceworker.EnvelopePath(stateDir))
		return nil
	}); tokenErr != nil {
		return fmt.Errorf("run same-user envelope-read probe under verified restricted token: %w", tokenErr)
	}
	manifest.RestrictedSameUserIdentity = restrictedIdentity
	if err == nil {
		manifest.EnvelopeRead = DenialCheck{Stage: "open_service_envelope_as_same_user_peer", Denied: false, ExpectedFailure: true, Detail: "restricted same-user peer unexpectedly opened service envelope"}
		return fmt.Errorf("restricted same-user peer unexpectedly read the service-owned envelope")
	}
	code := nativeCode(err)
	manifest.EnvelopeRead = DenialCheck{
		Stage:           "open_service_envelope_as_same_user_peer",
		Denied:          code == contract.AccessDeniedWin32Code,
		ExpectedFailure: true,
		RequestedAccess: fmt.Sprintf("GENERIC_READ (0x%08x) via CreateFileW", contract.GenericReadAccessMask),
		Win32Error:      code,
		Detail:          "attempted ordinary read access under the verified restricted same-user token with privileges removed",
	}
	if code != contract.AccessDeniedWin32Code {
		return fmt.Errorf("same-user peer envelope open failed with Win32 code %d, expected ERROR_ACCESS_DENIED (5)", code)
	}
	if receipt.EnvelopeDACLSDDL == "" {
		return fmt.Errorf("service receipt did not include the observed envelope security descriptor")
	}
	return nil
}

func checkPeerDACLWriteDenied(path, stageName, objectLabel string, result *DenialCheck, stage func(string, string, string, uint32)) error {
	return checkPeerSecurityAccessDenied(path, stageName, objectLabel, "WRITE_DAC", contract.WriteDACLAccessMask, result, stage)
}

func checkPeerOwnerWriteDenied(path, stageName, objectLabel string, result *DenialCheck, stage func(string, string, string, uint32)) error {
	return checkPeerSecurityAccessDenied(path, stageName, objectLabel, "WRITE_OWNER", contract.WriteOwnerAccessMask, result, stage)
}

func checkPeerSecurityAccessDenied(path, stageName, objectLabel, accessName string, accessMask uint32, result *DenialCheck, stage func(string, string, string, uint32)) error {
	var err error
	tokenErr := winprobe.WithRestrictedSameUserToken(func(_ winprobe.RestrictedSameUserIdentity) error {
		err = winprobe.TryOpenAccess(path, accessMask)
		return nil
	})
	if tokenErr != nil {
		stage(stageName, "failed", "could not create, verify, impersonate, or reliably revert the restricted same-user token: "+tokenErr.Error(), nativeCode(tokenErr))
		return fmt.Errorf("restricted same-user %s probe for %s could not run: %w", accessName, objectLabel, tokenErr)
	}
	check := accessCheck(stageName, accessName, accessMask, err)
	*result = check
	code := check.Win32Error
	if !check.Denied {
		stage(stageName, "failed", fmt.Sprintf("a restricted same-user peer could request %s on the %s; expected ERROR_ACCESS_DENIED (5), received Win32 code %d", accessName, objectLabel, code), code)
		return fmt.Errorf("restricted same-user %s probe for %s returned Win32 code %d, expected ERROR_ACCESS_DENIED (5)", accessName, objectLabel, code)
	}
	stage(stageName, "passed", fmt.Sprintf("the restricted same-user peer was denied %s on the %s", accessName, objectLabel), code)
	return nil
}

func checkRunnerPathReplacementBoundaries(stateDir string, manifest *Manifest, stage func(string, string, string, uint32)) error {
	if err := checkPeerSecurityAccessDenied(
		stateDir, "restricted_same_user_state_root_delete", "shared state root", "DELETE", contract.DeleteAccessMask,
		&manifest.SharedStateRootDelete, stage,
	); err != nil {
		return err
	}
	return nil
}

func checkRunnerServiceImageAccess(path, expectedSHA256 string, manifest *Manifest, stage func(string, string, string, uint32)) error {
	actual, err := winprobe.SHA256File(path)
	if err != nil {
		manifest.ServiceExecutableRead = DenialCheck{
			Stage: "runner_service_executable_read", ExpectedFailure: false,
			RequestedAccess: fmt.Sprintf("GENERIC_READ (0x%08x)", contract.GenericReadAccessMask),
			Win32Error:      nativeCode(err), Detail: err.Error(),
		}
		stage("runner_service_executable_read", "failed", "runner could not read the nonsecret candidate image for digest verification", nativeCode(err))
		return err
	}
	manifest.ServiceExecutableRead = DenialCheck{
		Stage: "runner_service_executable_read", ExpectedFailure: false,
		RequestedAccess: fmt.Sprintf("GENERIC_READ (0x%08x)", contract.GenericReadAccessMask),
		ObservedSHA256:  actual,
		Detail:          "read-only access is permitted solely so the harness can verify the nonsecret service image",
	}
	if expectedSHA256 == "" || !strings.EqualFold(actual, expectedSHA256) {
		err := fmt.Errorf("service executable readback SHA-256 %s differs from expected %s", actual, expectedSHA256)
		manifest.ServiceExecutableRead.Detail = err.Error()
		stage("runner_service_executable_read", "failed", err.Error(), 0)
		return err
	}
	stage("runner_service_executable_read", "passed", "read-only direct image access returned the exact candidate SHA-256", 0)
	if err := checkPeerSecurityAccessDenied(path, "restricted_same_user_service_executable_write", "service executable", "GENERIC_WRITE", contract.GenericWriteAccessMask, &manifest.ServiceExecutableWrite, stage); err != nil {
		return err
	}
	if err := checkPeerSecurityAccessDenied(path, "restricted_same_user_service_executable_delete", "service executable", "DELETE", contract.DeleteAccessMask, &manifest.ServiceExecutableDelete, stage); err != nil {
		return err
	}
	if err := checkPeerDACLWriteDenied(path, "restricted_same_user_service_executable_write_dacl", "service executable", &manifest.ServiceExecutableDACLWrite, stage); err != nil {
		return err
	}
	return checkPeerOwnerWriteDenied(path, "restricted_same_user_service_executable_write_owner", "service executable", &manifest.ServiceExecutableOwnerWrite, stage)
}

func checkProtectedDirectoryBoundaries(stateDir string, manifest *Manifest, stage func(string, string, string, uint32)) error {
	directory := serviceworker.ProtectedDirectoryPath(stateDir)
	envelope := serviceworker.EnvelopePath(stateDir)
	checks := []struct {
		name      string
		requested string
		probe     func() error
		assign    func(DenialCheck)
	}{
		{
			name:      "restricted_same_user_protected_directory_write_dacl",
			requested: fmt.Sprintf("WRITE_DAC (0x%08x) via CreateFileW", contract.WriteDACLAccessMask),
			probe:     func() error { return winprobe.TryOpenAccess(directory, contract.WriteDACLAccessMask) },
			assign:    func(check DenialCheck) { manifest.ProtectedDirectoryDACLWrite = check },
		},
		{
			name:      "restricted_same_user_protected_directory_write_owner",
			requested: fmt.Sprintf("WRITE_OWNER (0x%08x) via CreateFileW", contract.WriteOwnerAccessMask),
			probe:     func() error { return winprobe.TryOpenAccess(directory, contract.WriteOwnerAccessMask) },
			assign:    func(check DenialCheck) { manifest.ProtectedDirectoryOwnerWrite = check },
		},
		{
			name:      "restricted_same_user_envelope_write_dacl",
			requested: fmt.Sprintf("WRITE_DAC (0x%08x) via CreateFileW", contract.WriteDACLAccessMask),
			probe:     func() error { return winprobe.TryOpenAccess(envelope, contract.WriteDACLAccessMask) },
			assign:    func(check DenialCheck) { manifest.EnvelopeDACLWrite = check },
		},
		{
			name:      "restricted_same_user_envelope_write_owner",
			requested: fmt.Sprintf("WRITE_OWNER (0x%08x) via CreateFileW", contract.WriteOwnerAccessMask),
			probe:     func() error { return winprobe.TryOpenAccess(envelope, contract.WriteOwnerAccessMask) },
			assign:    func(check DenialCheck) { manifest.EnvelopeOwnerWrite = check },
		},
		{
			name:      "restricted_same_user_protected_directory_enumerate",
			requested: fmt.Sprintf("FILE_LIST_DIRECTORY (0x%08x) via ReadDir", contract.FileListDirectoryAccessMask),
			probe:     func() error { return winprobe.TryEnumerateDirectory(directory) },
			assign:    func(check DenialCheck) { manifest.ProtectedDirectoryEnumerate = check },
		},
		{
			name:      "restricted_same_user_envelope_replace",
			requested: fmt.Sprintf("GENERIC_WRITE (0x%08x) with CREATE_ALWAYS", contract.GenericWriteAccessMask),
			probe:     func() error { return winprobe.TryReplaceFile(envelope) },
			assign:    func(check DenialCheck) { manifest.EnvelopeReplace = check },
		},
		{
			name:      "restricted_same_user_envelope_delete",
			requested: fmt.Sprintf("DELETE (0x%08x) via DeleteFileW", contract.DeleteAccessMask),
			probe:     func() error { return winprobe.TryDeleteFile(envelope) },
			assign:    func(check DenialCheck) { manifest.EnvelopeDelete = check },
		},
		{
			name:      "restricted_same_user_protected_directory_delete",
			requested: fmt.Sprintf("DELETE (0x%08x) via RemoveDirectoryW", contract.DeleteAccessMask),
			probe:     func() error { return winprobe.TryRemoveDirectory(directory) },
			assign:    func(check DenialCheck) { manifest.ProtectedDirectoryDelete = check },
		},
	}
	probeErrors := make([]error, len(checks))
	var restrictedIdentity winprobe.RestrictedSameUserIdentity
	if err := winprobe.WithRestrictedSameUserToken(func(identity winprobe.RestrictedSameUserIdentity) error {
		restrictedIdentity = identity
		for i, item := range checks {
			probeErrors[i] = item.probe()
		}
		return nil
	}); err != nil {
		return fmt.Errorf("run protected-path probes under verified restricted same-user token: %w", err)
	}
	manifest.RestrictedSameUserIdentity = restrictedIdentity
	var failures []error
	for i, item := range checks {
		err := probeErrors[i]
		code := nativeCode(err)
		check := DenialCheck{
			Stage: item.name, Denied: err != nil && code == contract.AccessDeniedWin32Code,
			ExpectedFailure: true, RequestedAccess: item.requested, Win32Error: code,
		}
		if err == nil {
			check.Detail = "unexpected access was granted"
		} else {
			check.Detail = err.Error()
		}
		item.assign(check)
		if !check.Denied {
			stage(item.name, "failed", fmt.Sprintf("expected ERROR_ACCESS_DENIED (5), received Win32 code %d", code), code)
			failures = append(failures, fmt.Errorf("%s did not fail with ERROR_ACCESS_DENIED (received Win32 code %d)", item.name, code))
			continue
		}
		stage(item.name, "passed", "restricted same-user peer was denied the requested protected-path operation", code)
	}
	return errors.Join(failures...)
}

func checkWrongIdentityDPAPI(stateDir string, manifest *Manifest) error {
	blobPath := serviceworker.ExportedBlobPath(stateDir)
	blob, err := os.ReadFile(blobPath)
	if err != nil {
		return fmt.Errorf("runner could not read deliberate ciphertext test copy: %w", err)
	}
	defer wipeBytes(blob)
	manifest.WrongIdentityDPAPI = DenialCheck{
		Stage:           "cryptunprotectdata_as_runner",
		ExpectedFailure: true,
		APIFlags:        contract.ExpectedUnprotectFlags,
		APIFlagsHex:     fmt.Sprintf("0x%08x", contract.ExpectedUnprotectFlags),
		CiphertextHash:  winprobe.SHA256Hex(blob),
	}
	key, err := winprobe.UnprotectCurrentUser(blob)
	if err == nil {
		wipeBytes(key)
		manifest.WrongIdentityDPAPI.Denied = false
		return fmt.Errorf("DPAPI unexpectedly unprotected the LocalService blob under the runner identity")
	}
	manifest.WrongIdentityDPAPI.Denied = true
	manifest.WrongIdentityDPAPI.Win32Error = nativeCode(err)
	manifest.WrongIdentityDPAPI.Detail = "CryptUnprotectData rejected a LocalService-protected blob under the unrelated runner logon"
	if manifest.WrongIdentityDPAPI.Win32Error == 0 {
		return fmt.Errorf("DPAPI refused the blob but the native Win32 error code was not captured")
	}
	return nil
}

func cleanupService(manager *mgr.Mgr, service *mgr.Service, name, stateDir, serviceExe string, imageLock *os.File, runnerSID string, evidence *CleanupEvidence) error {
	var cleanupErr error
	if service != nil {
		status, err := service.Query()
		if err == nil && status.State != svc.Stopped {
			_, stopErr := service.Control(svc.Stop)
			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) {
				status, err = service.Query()
				if err != nil || status.State == svc.Stopped {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if status.State != svc.Stopped && cleanupErr == nil {
				if err != nil {
					cleanupErr = err
				} else if stopErr != nil {
					cleanupErr = stopErr
				} else {
					cleanupErr = fmt.Errorf("service did not stop within cleanup timeout")
				}
			}
		} else if err != nil && cleanupErr == nil {
			cleanupErr = err
		}
		if err := service.Delete(); err != nil && cleanupErr == nil {
			cleanupErr = err
		} else if err == nil {
			evidence.ServiceDeleteRequested = true
		}
		if err := service.Close(); err != nil && cleanupErr == nil {
			cleanupErr = err
		}
	}
	if manager != nil && name != "" {
		if service != nil {
			evidence.ServiceAbsentAfterWait = waitServiceAbsent(manager, name, 10*time.Second)
		} else {
			// A partial create may have succeeded before the caller received an error.
			if partial, err := manager.OpenService(name); err == nil {
				_ = partial.Delete()
				_ = partial.Close()
				evidence.ServiceDeleteRequested = true
				evidence.ServiceAbsentAfterWait = waitServiceAbsent(manager, name, 10*time.Second)
			} else {
				evidence.ServiceAbsentAfterWait = errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST)
			}
		}
		if !evidence.ServiceAbsentAfterWait && cleanupErr == nil {
			cleanupErr = fmt.Errorf("SCM service remains present after delete request")
		}
		if err := manager.Disconnect(); err != nil && cleanupErr == nil {
			cleanupErr = err
		}
	}
	mayRemoveState := manager == nil || name == "" || evidence.ServiceAbsentAfterWait
	if mayRemoveState && imageLock != nil {
		if err := imageLock.Close(); err != nil && cleanupErr == nil {
			cleanupErr = fmt.Errorf("close locked service image after SCM removal: %w", err)
		}
	}
	if serviceExe != "" && evidence.ServiceExecutableCreated && mayRemoveState {
		cleanupDACL := fmt.Sprintf("D:P(A;;FA;;;%s)", runnerSID)
		if err := winprobe.SetProtectedDACLWithRestorePrivilege(serviceExe, cleanupDACL); err != nil && cleanupErr == nil {
			cleanupErr = fmt.Errorf("restore temporary service-image cleanup access after SCM service removal: %w", err)
		}
	}
	if stateDir != "" && mayRemoveState {
		if _, err := os.Stat(stateDir); err == nil {
			cleanupDACL := fmt.Sprintf("D:P(A;;FA;;;%s)", runnerSID)
			if err := winprobe.SetProtectedDACLWithRestorePrivilege(stateDir, cleanupDACL); err != nil && cleanupErr == nil {
				cleanupErr = fmt.Errorf("restore temporary state-root cleanup access after SCM service removal: %w", err)
			}
		}
		if err := os.RemoveAll(stateDir); err != nil && cleanupErr == nil {
			cleanupErr = err
		} else if err == nil {
			_, err = os.Stat(stateDir)
			evidence.StateDirectoryRemoved = os.IsNotExist(err)
		}
	}
	if serviceExe != "" && evidence.ServiceExecutableCreated && mayRemoveState {
		_, err := os.Stat(serviceExe)
		evidence.ServiceExeRemoved = os.IsNotExist(err)
	}
	if cleanupErr != nil {
		evidence.Detail = cleanupErr.Error()
	}
	return cleanupErr
}

func cleanupQualificationParent(parent, runnerSID string) error {
	if parent == "" || runnerSID == "" {
		return fmt.Errorf("qualification parent and runner identity are required for cleanup")
	}
	if _, err := os.Stat(parent); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("inspect protected qualification parent: %w", err)
	}
	cleanupDACL := fmt.Sprintf("D:P(A;;FA;;;%s)", runnerSID)
	if err := winprobe.SetProtectedDACLWithRestorePrivilege(parent, cleanupDACL); err != nil {
		return fmt.Errorf("restore runner cleanup access on protected qualification parent: %w", err)
	}
	if err := os.Remove(parent); err != nil {
		return fmt.Errorf("remove empty protected qualification parent: %w", err)
	}
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		if err == nil {
			return fmt.Errorf("protected qualification parent still exists after removal")
		}
		return fmt.Errorf("verify protected qualification parent removal: %w", err)
	}
	return nil
}

func waitServiceAbsent(manager *mgr.Mgr, name string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		service, err := manager.OpenService(name)
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return true
		}
		if err == nil {
			_ = service.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func readReceipt(stateDir, action string) (serviceworker.Receipt, error) {
	data, err := os.ReadFile(serviceworker.ReceiptPath(stateDir, action))
	if err != nil {
		return serviceworker.Receipt{}, err
	}
	var receipt serviceworker.Receipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return serviceworker.Receipt{}, err
	}
	return receipt, nil
}

func copyReceipt(stateDir, evidenceDir, action string) error {
	data, err := os.ReadFile(serviceworker.ReceiptPath(stateDir, action))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(evidenceDir, "receipt-"+action+".json"), data, 0600)
}

func uniqueServiceName() (string, error) {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return "BHGDPAPI" + hex.EncodeToString(random[:]), nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0600)
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func nativeCode(err error) uint32 {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return uint32(errno)
	}
	return 0
}

func wipeBytes(data []byte) {
	for i := range data {
		data[i] = 0
	}
}
