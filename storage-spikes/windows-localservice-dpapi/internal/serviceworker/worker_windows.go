//go:build windows

package serviceworker

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/contract"
	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/winprobe"
)

const (
	commandFilename      = "command.json"
	protectedDirName     = "service-owned"
	envelopeFilename     = "service-envelope.dpapi"
	exportedBlobFilename = "runner-test-copy.dpapi"
)

type Command struct {
	Action          string `json:"action"`
	ServiceSID      string `json:"service_sid"`
	ExpectedKeyHash string `json:"expected_key_sha256,omitempty"`
}

type Stage struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Win32Error uint32 `json:"win32_error,omitempty"`
	Detail     string `json:"detail,omitempty"`
	AtUTC      string `json:"at_utc"`
}

type Receipt struct {
	SchemaVersion              int                       `json:"schema_version"`
	EvidenceKind               string                    `json:"evidence_kind"`
	Action                     string                    `json:"action"`
	PID                        int                       `json:"service_pid"`
	ProcessCreationFileTime    uint64                    `json:"process_creation_filetime_100ns_since_1601_utc"`
	RecordedAtUTC              string                    `json:"recorded_at_utc"`
	Identity                   winprobe.IdentitySnapshot `json:"identity"`
	DPAPIScope                 string                    `json:"dpapi_scope"`
	ProtectFlags               uint32                    `json:"protect_flags"`
	ProtectFlagsHex            string                    `json:"protect_flags_hex"`
	UnprotectFlags             uint32                    `json:"unprotect_flags"`
	UnprotectFlagsHex          string                    `json:"unprotect_flags_hex"`
	LocalMachineFlag           uint32                    `json:"local_machine_flag"`
	LocalMachineFlagSet        bool                      `json:"local_machine_flag_set"`
	PromptUIForbidden          bool                      `json:"prompt_ui_forbidden"`
	EntropyProvided            bool                      `json:"optional_entropy_provided"`
	SyntheticKeyBytes          int                       `json:"synthetic_key_bytes,omitempty"`
	SyntheticKeySHA256         string                    `json:"synthetic_key_sha256,omitempty"`
	EnvelopePath               string                    `json:"envelope_path,omitempty"`
	EnvelopeCreateAccess       string                    `json:"envelope_create_access"`
	ProtectedDirectoryPath     string                    `json:"protected_directory_path,omitempty"`
	ProtectedDirectorySDDL     string                    `json:"protected_directory_security_descriptor_sddl,omitempty"`
	ProtectedDirectoryACECount uint16                    `json:"protected_directory_ace_count,omitempty"`
	ProtectedDirectoryRemoved  bool                      `json:"protected_directory_removed,omitempty"`
	EnvelopeBytes              int                       `json:"envelope_bytes,omitempty"`
	EnvelopeSHA256             string                    `json:"envelope_sha256,omitempty"`
	EnvelopeDACLSDDL           string                    `json:"envelope_security_descriptor_sddl,omitempty"`
	ExportedBlobBytes          int                       `json:"exported_test_blob_bytes,omitempty"`
	ExportedBlobSHA256         string                    `json:"exported_test_blob_sha256,omitempty"`
	RecoveredKeySHA256         string                    `json:"recovered_key_sha256,omitempty"`
	ExpectedKeySHA256          string                    `json:"expected_key_sha256,omitempty"`
	DigestMatches              bool                      `json:"digest_matches,omitempty"`
	Stages                     []Stage                   `json:"stages"`
	Result                     string                    `json:"result"`
}

func CommandPath(stateDir string) string { return filepath.Join(stateDir, commandFilename) }
func ReceiptPath(stateDir, action string) string {
	return filepath.Join(stateDir, "receipt-"+action+".json")
}
func ProtectedDirectoryPath(stateDir string) string {
	return filepath.Join(stateDir, protectedDirName)
}
func EnvelopePath(stateDir string) string {
	return filepath.Join(ProtectedDirectoryPath(stateDir), envelopeFilename)
}
func ExportedBlobPath(stateDir string) string { return filepath.Join(stateDir, exportedBlobFilename) }

// Execute reads one controller-supplied action, executes it under the SCM
// service identity, and writes only nonsecret stage/evidence fields.
func Execute(stateDir string) (Receipt, error) {
	commandBytes, err := os.ReadFile(CommandPath(stateDir))
	if err != nil {
		wrapped := fmt.Errorf("read command: %w", err)
		return writeStartupFailure(stateDir, "service_command_read", wrapped)
	}
	var command Command
	decoder := json.NewDecoder(strings.NewReader(string(commandBytes)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&command); err != nil {
		wrapped := fmt.Errorf("decode command: %w", err)
		return writeStartupFailure(stateDir, "service_command_decode", wrapped)
	}
	if command.Action != "initialize" && command.Action != "recover" && command.Action != "cleanup" {
		return writeStartupFailure(stateDir, "service_command_validation", fmt.Errorf("unsupported action"))
	}
	if err := contract.ValidateServiceSID(command.ServiceSID); err != nil {
		return writeStartupFailure(stateDir, "service_command_validation", err)
	}
	receipt := Receipt{
		SchemaVersion:        contract.EvidenceSchemaVersion,
		EvidenceKind:         "synthetic-localservice-dpapi-stage-receipt",
		Action:               command.Action,
		PID:                  os.Getpid(),
		RecordedAtUTC:        time.Now().UTC().Format(time.RFC3339Nano),
		DPAPIScope:           contract.DefaultCurrentUserDPAPIScope,
		ProtectFlags:         contract.ExpectedProtectFlags,
		ProtectFlagsHex:      fmt.Sprintf("0x%08x", contract.ExpectedProtectFlags),
		UnprotectFlags:       contract.ExpectedUnprotectFlags,
		UnprotectFlagsHex:    fmt.Sprintf("0x%08x", contract.ExpectedUnprotectFlags),
		LocalMachineFlag:     contract.CryptProtectLocalMachine,
		LocalMachineFlagSet:  contract.ExpectedProtectFlags&contract.CryptProtectLocalMachine != 0,
		PromptUIForbidden:    contract.ExpectedProtectFlags&contract.CryptProtectUIForbidden != 0,
		EntropyProvided:      false,
		EnvelopeCreateAccess: fmt.Sprintf("GENERIC_WRITE (0x%08x)", contract.GenericWriteAccessMask),
		Stages:               make([]Stage, 0, 8),
		Result:               "failed",
	}
	addStage := func(name, status, detail string, code uint32) {
		receipt.Stages = append(receipt.Stages, Stage{
			Name: name, Status: status, Detail: detail, Win32Error: code,
			AtUTC: time.Now().UTC().Format(time.RFC3339Nano),
		})
	}
	identity, err := winprobe.SnapshotIdentity(command.ServiceSID)
	receipt.Identity = identity
	if err != nil {
		addStage("service_identity_and_profile", "failed", err.Error(), winprobe.NativeErrorCode(err))
		_ = writeReceipt(stateDir, receipt)
		return receipt, err
	}
	addStage("service_identity_and_profile", "passed", "token, service SID membership, profile path and HKU hive queried", 0)
	if identity.UserSID != contract.LocalServiceSID {
		err = fmt.Errorf("service token user SID was not LocalService")
		addStage("localservice_identity_assertion", "failed", err.Error(), 0)
		_ = writeReceipt(stateDir, receipt)
		return receipt, err
	}
	processCreation, err := winprobe.CurrentProcessCreationFileTime100ns()
	if err != nil {
		addStage("service_process_creation_time", "failed", "GetProcessTimes could not read the current service process creation time", winprobe.NativeErrorCode(err))
		_ = writeReceipt(stateDir, receipt)
		return receipt, err
	}
	receipt.ProcessCreationFileTime = processCreation
	addStage("service_process_creation_time", "passed", "GetProcessTimes recorded this SCM service process instance creation FILETIME", 0)
	if !identity.ServiceSIDEnabled {
		err = fmt.Errorf("configured service SID is absent from the service process token")
		addStage("service_sid_token_assertion", "failed", err.Error(), 0)
		_ = writeReceipt(stateDir, receipt)
		return receipt, err
	}
	if !identity.ProfileDirectoryExists || !identity.ProfileHiveLoaded {
		err = fmt.Errorf("LocalService profile directory or HKEY_USERS hive is unavailable")
		addStage("service_profile_assertion", "failed", err.Error(), identity.ProfileHiveErrorCode)
		_ = writeReceipt(stateDir, receipt)
		return receipt, err
	}
	if err := contract.ValidateProtectFlags(receipt.ProtectFlags); err != nil {
		addStage("dpapi_flag_contract", "failed", err.Error(), 0)
		_ = writeReceipt(stateDir, receipt)
		return receipt, err
	}
	addStage("dpapi_flag_contract", "passed", "CryptProtectData uses UI_FORBIDDEN only; LOCAL_MACHINE absent; no optional entropy", 0)

	switch command.Action {
	case "initialize":
		err = initialize(stateDir, command, &receipt, addStage)
	case "recover":
		err = recover(stateDir, command, &receipt, addStage)
	case "cleanup":
		err = cleanupProtectedDirectory(stateDir, &receipt, addStage)
	}
	if err == nil {
		receipt.Result = "passed"
	} else {
		addStage("action", "failed", err.Error(), winprobe.NativeErrorCode(err))
	}
	if refreshedIdentity, identityErr := winprobe.SnapshotIdentity(command.ServiceSID); identityErr == nil {
		receipt.Identity = refreshedIdentity
	} else {
		addStage("service_profile_refresh", "failed", "could not refresh profile state after DPAPI action", winprobe.NativeErrorCode(identityErr))
		if err == nil {
			err = identityErr
			receipt.Result = "failed"
		}
	}
	writeErr := writeReceipt(stateDir, receipt)
	if err != nil {
		return receipt, err
	}
	if writeErr != nil {
		return receipt, fmt.Errorf("write receipt: %w", writeErr)
	}
	return receipt, nil
}

func writeStartupFailure(stateDir, stageName string, cause error) (Receipt, error) {
	receipt := Receipt{
		SchemaVersion:    contract.EvidenceSchemaVersion,
		EvidenceKind:     "synthetic-localservice-dpapi-stage-receipt",
		Action:           "service-error",
		PID:              os.Getpid(),
		RecordedAtUTC:    time.Now().UTC().Format(time.RFC3339Nano),
		DPAPIScope:       contract.DefaultCurrentUserDPAPIScope,
		ProtectFlags:     contract.ExpectedProtectFlags,
		ProtectFlagsHex:  fmt.Sprintf("0x%08x", contract.ExpectedProtectFlags),
		LocalMachineFlag: contract.CryptProtectLocalMachine,
		Stages: []Stage{{
			Name: stageName, Status: "failed", Detail: cause.Error(),
			Win32Error: winprobe.NativeErrorCode(cause), AtUTC: time.Now().UTC().Format(time.RFC3339Nano),
		}},
		Result: "failed",
	}
	writeErr := writeReceipt(stateDir, receipt)
	if writeErr != nil {
		return receipt, fmt.Errorf("%w; write error receipt: %v", cause, writeErr)
	}
	return receipt, cause
}

type stageAppender func(name, status, detail string, code uint32)

func initialize(stateDir string, command Command, receipt *Receipt, stage stageAppender) error {
	key := make([]byte, contract.ExpectedSyntheticKeyLength)
	if _, err := rand.Read(key); err != nil {
		stage("synthetic_key_generation", "failed", err.Error(), 0)
		return err
	}
	defer wipe(key)
	receipt.SyntheticKeyBytes = len(key)
	receipt.SyntheticKeySHA256 = winprobe.SHA256Hex(key)
	stage("synthetic_key_generation", "passed", "crypto/rand returned a synthetic 32-byte key; only its digest is retained", 0)

	if err := contract.ValidateProtectFlags(receipt.ProtectFlags); err != nil {
		stage("dpapi_cryptprotectdata", "failed", err.Error(), 0)
		return err
	}
	blob, err := winprobe.ProtectCurrentUser(key)
	if err != nil {
		stage("dpapi_cryptprotectdata", "failed", "CryptProtectData returned failure", winprobe.NativeErrorCode(err))
		return err
	}
	defer wipe(blob)
	stage("dpapi_cryptprotectdata", "passed", "CryptProtectData succeeded under the service process token", 0)

	sddl, err := contract.EnvelopeDACL(command.ServiceSID)
	if err != nil {
		stage("protected_directory_dacl", "failed", err.Error(), 0)
		return err
	}
	protectedDir := ProtectedDirectoryPath(stateDir)
	receipt.ProtectedDirectoryPath = protectedDir
	if err := winprobe.CreateRestrictedDirectory(protectedDir, sddl); err != nil {
		stage("service_owned_directory_create", "failed", "CreateDirectoryW with service-SID owner and protected DACL failed", winprobe.NativeErrorCode(err))
		return err
	}
	stage("service_owned_directory_create", "passed", "created isolated directory with service SID as owner and no inherited runner ACE", 0)
	actualDirectorySDDL, directoryACEs, err := winprobe.ObjectSecurityDescriptor(protectedDir)
	if err != nil {
		stage("service_owned_directory_security_readback", "failed", "GetNamedSecurityInfo failed", winprobe.NativeErrorCode(err))
		return err
	}
	expectedDirectorySDDL, err := winprobe.CanonicalSecurityDescriptor(sddl)
	if err != nil {
		stage("service_owned_directory_security_readback", "failed", "could not canonicalize expected service-owned directory descriptor", winprobe.NativeErrorCode(err))
		return err
	}
	receipt.ProtectedDirectorySDDL = actualDirectorySDDL
	receipt.ProtectedDirectoryACECount = directoryACEs
	if directoryACEs != 2 || !strings.EqualFold(actualDirectorySDDL, expectedDirectorySDDL) {
		err := fmt.Errorf("observed service-owned directory security descriptor differed from the expected exact owner/DACL: got %q with %d ACEs, want %q with 2 ACEs", actualDirectorySDDL, directoryACEs, expectedDirectorySDDL)
		stage("service_owned_directory_security_readback", "failed", err.Error(), 0)
		return err
	}
	stage("service_owned_directory_security_readback", "passed", "observed owner and protected DACL exactly match the service SID and SYSTEM-only policy", 0)
	envelopePath := EnvelopePath(stateDir)
	receipt.EnvelopePath = envelopePath
	if err := winprobe.WriteRestrictedEnvelope(envelopePath, sddl, blob); err != nil {
		stage("service_owned_envelope_write", "failed", "CreateFile/WriteFile/FlushFileBuffers failed", winprobe.NativeErrorCode(err))
		return err
	}
	receipt.EnvelopeBytes = len(blob)
	receipt.EnvelopeSHA256 = winprobe.SHA256Hex(blob)
	stage("service_owned_envelope_write", "passed", "new envelope created with protected DACL and flushed", 0)
	actualSDDL, aceCount, err := winprobe.ObjectSecurityDescriptor(envelopePath)
	if err != nil {
		stage("envelope_security_descriptor_readback", "failed", "GetNamedSecurityInfo failed", winprobe.NativeErrorCode(err))
		return err
	}
	expectedEnvelopeSDDL, err := winprobe.CanonicalSecurityDescriptor(sddl)
	if err != nil {
		stage("envelope_security_descriptor_readback", "failed", "could not canonicalize expected service envelope descriptor", winprobe.NativeErrorCode(err))
		return err
	}
	receipt.EnvelopeDACLSDDL = actualSDDL
	if aceCount != 2 || !strings.EqualFold(actualSDDL, expectedEnvelopeSDDL) {
		err := fmt.Errorf("observed envelope security descriptor differed from the expected exact owner/DACL: got %q with %d ACEs, want %q with 2 ACEs", actualSDDL, aceCount, expectedEnvelopeSDDL)
		stage("envelope_security_descriptor_readback", "failed", err.Error(), 0)
		return err
	}
	stage("envelope_security_descriptor_readback", "passed", "observed envelope owner and protected DACL exactly match the service SID and SYSTEM-only policy", 0)
	if err := os.WriteFile(ExportedBlobPath(stateDir), blob, 0600); err != nil {
		stage("runner_test_blob_export", "failed", "could not write deliberate ciphertext-only test copy", winprobe.NativeErrorCode(err))
		return err
	}
	receipt.ExportedBlobBytes = len(blob)
	receipt.ExportedBlobSHA256 = winprobe.SHA256Hex(blob)
	stage("runner_test_blob_export", "passed", "only the protected DPAPI blob was copied; plaintext key was not exported", 0)
	return nil
}

func recover(stateDir string, command Command, receipt *Receipt, stage stageAppender) error {
	if len(command.ExpectedKeyHash) != 64 {
		err := fmt.Errorf("expected digest is missing or malformed")
		stage("expected_digest_validation", "failed", err.Error(), 0)
		return err
	}
	if _, err := hex.DecodeString(command.ExpectedKeyHash); err != nil {
		stage("expected_digest_validation", "failed", "expected digest is not hexadecimal", 0)
		return err
	}
	receipt.ExpectedKeySHA256 = strings.ToLower(command.ExpectedKeyHash)
	stage("expected_digest_validation", "passed", "synthetic key digest is well-formed", 0)
	blob, err := os.ReadFile(EnvelopePath(stateDir))
	if err != nil {
		stage("service_envelope_read_after_restart", "failed", "service could not read its protected envelope", winprobe.NativeErrorCode(err))
		return err
	}
	defer wipe(blob)
	receipt.EnvelopePath = EnvelopePath(stateDir)
	receipt.EnvelopeBytes = len(blob)
	receipt.EnvelopeSHA256 = winprobe.SHA256Hex(blob)
	stage("service_envelope_read_after_restart", "passed", "new service process read the same service-owned envelope", 0)
	if err := contract.ValidateUnprotectFlags(receipt.UnprotectFlags); err != nil {
		stage("dpapi_cryptunprotectdata_flags", "failed", err.Error(), 0)
		return err
	}
	stage("dpapi_cryptunprotectdata_flags", "passed", "CryptUnprotectData uses CRYPTPROTECT_UI_FORBIDDEN (0x1)", 0)
	key, err := winprobe.UnprotectCurrentUser(blob)
	if err != nil {
		stage("dpapi_cryptunprotectdata_after_restart", "failed", "CryptUnprotectData returned failure", winprobe.NativeErrorCode(err))
		return err
	}
	defer wipe(key)
	stage("dpapi_cryptunprotectdata_after_restart", "passed", "CryptUnprotectData succeeded under the restarted service process token", 0)
	receipt.RecoveredKeySHA256 = winprobe.SHA256Hex(key)
	receipt.DigestMatches = receipt.RecoveredKeySHA256 == receipt.ExpectedKeySHA256
	if !receipt.DigestMatches {
		err := fmt.Errorf("recovered key digest does not match the pre-restart digest")
		stage("restart_digest_comparison", "failed", err.Error(), 0)
		return err
	}
	stage("restart_digest_comparison", "passed", "recovered key digest matches the pre-restart receipt", 0)
	return nil
}

func cleanupProtectedDirectory(stateDir string, receipt *Receipt, stage stageAppender) error {
	directoryPath := ProtectedDirectoryPath(stateDir)
	receipt.ProtectedDirectoryPath = directoryPath
	if _, err := os.Stat(directoryPath); os.IsNotExist(err) {
		receipt.ProtectedDirectoryRemoved = true
		stage("service_owned_directory_cleanup", "passed", "protected directory was already absent", 0)
		return nil
	}
	if err := os.Remove(EnvelopePath(stateDir)); err != nil && !os.IsNotExist(err) {
		stage("service_owned_envelope_cleanup", "failed", "service could not remove its synthetic encrypted envelope", winprobe.NativeErrorCode(err))
		return err
	}
	stage("service_owned_envelope_cleanup", "passed", "service removed the protected synthetic envelope", 0)
	if err := os.Remove(directoryPath); err != nil {
		stage("service_owned_directory_cleanup", "failed", "service could not remove its empty protected directory", winprobe.NativeErrorCode(err))
		return err
	}
	receipt.ProtectedDirectoryRemoved = true
	stage("service_owned_directory_cleanup", "passed", "service removed the service-SID-owned directory before service deletion", 0)
	return nil
}

func writeReceipt(stateDir string, receipt Receipt) error {
	path := ReceiptPath(stateDir, receipt.Action)
	tmpPath := path + ".tmp"
	if err := os.Remove(tmpPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(tmpPath, data, 0600); err != nil {
		return err
	}
	_ = os.Remove(path)
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	return nil
}

func wipe(data []byte) {
	for i := range data {
		data[i] = 0
	}
}
