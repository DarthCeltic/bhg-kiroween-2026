//go:build windows && cgo && bhg_sqlcipher

package windowsisolation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	protectedStoreProbeOptIn        = "BHG_RUN_PROTECTED_STORE_SERVICE_PROBE"
	protectedStoreProbeHostOptIn    = "BHG_CONFIRM_DISPOSABLE_PROTECTED_STORE_HOST"
	protectedStoreCandidateBaseEnv  = "BHG_PROTECTED_STORE_CANDIDATE_BASE_COMMIT"
	protectedStoreCandidatePatchEnv = "BHG_PROTECTED_STORE_CANDIDATE_PATCH_SHA256"
	protectedStorePeerOptIn         = "BHG_PROTECTED_STORE_PEER_MODE"
	protectedStorePeerServiceRoot   = "BHG_PROTECTED_STORE_PEER_SERVICE_ROOT"
	protectedStorePeerDataRoot      = "BHG_PROTECTED_STORE_PEER_DATA_ROOT"
	protectedStorePeerVaultRoot     = "BHG_PROTECTED_STORE_PEER_VAULT_ROOT"
	protectedStorePeerLedgerRoot    = "BHG_PROTECTED_STORE_PEER_LEDGER_ROOT"
	protectedStorePeerMarkerRoot    = "BHG_PROTECTED_STORE_PEER_MARKER_ROOT"
	protectedStorePeerParentPID     = "BHG_PROTECTED_STORE_PEER_PARENT_PID"
	protectedStorePeerUserSID       = "BHG_PROTECTED_STORE_PEER_USER_SID"
	protectedStoreExpectedEngine    = "engine_version=4.20.0"
	protectedStoreExpectedRevision  = "store_revision=1"
)

const protectedStoreProbeHostConfirmation = "I_AM_ON_A_DISPOSABLE_WINDOWS_TEST_HOST"

type protectedStoreServiceEvidence struct {
	SchemaVersion                   int      `json:"schema_version"`
	EvidenceKind                    string   `json:"evidence_kind"`
	CandidateID                     string   `json:"candidate_id"`
	CandidateCommit                 string   `json:"candidate_commit"`
	CandidatePatchSHA256            string   `json:"candidate_patch_sha256,omitempty"`
	WorkflowRunID                   string   `json:"workflow_run_id"`
	LastStage                       string   `json:"last_stage"`
	Conclusion                      string   `json:"conclusion"`
	ServiceAccount                  string   `json:"service_account"`
	ServiceSID                      string   `json:"service_sid"`
	ServiceSIDType                  string   `json:"service_sid_type"`
	ServiceBinarySHA256             string   `json:"service_binary_sha256,omitempty"`
	OpenSSLDLLSHA256                string   `json:"openssl_dll_sha256,omitempty"`
	InitialStoreState               string   `json:"initial_store_state,omitempty"`
	InitialStoreOpenMode            string   `json:"initial_store_open_mode,omitempty"`
	InitialRecoveryState            string   `json:"initial_recovery_state,omitempty"`
	RestartStoreOpenMode            string   `json:"restart_store_open_mode,omitempty"`
	RestartRecoveryState            string   `json:"restart_recovery_state,omitempty"`
	InitialExecutionLedgerState     string   `json:"initial_execution_ledger_state,omitempty"`
	RestartExecutionLedgerState     string   `json:"restart_execution_ledger_state,omitempty"`
	EngineVersion                   string   `json:"engine_version,omitempty"`
	StoreRevision                   string   `json:"store_revision,omitempty"`
	InitialProofSHA256              string   `json:"initial_proof_sha256,omitempty"`
	RestartProofSHA256              string   `json:"restart_proof_sha256,omitempty"`
	InitialPassportItemID           string   `json:"initial_passport_item_id,omitempty"`
	RestartPassportItemID           string   `json:"restart_passport_item_id,omitempty"`
	InitialPassportBodySHA256       string   `json:"initial_passport_body_sha256,omitempty"`
	RestartPassportBodySHA256       string   `json:"restart_passport_body_sha256,omitempty"`
	InitialCitationSHA256           string   `json:"initial_citation_sha256,omitempty"`
	RestartCitationSHA256           string   `json:"restart_citation_sha256,omitempty"`
	InitialArchivePayloadSHA256     string   `json:"initial_archive_payload_sha256,omitempty"`
	InitialArchivePreviewSHA256     string   `json:"initial_archive_preview_sha256,omitempty"`
	InitialArchivePreviewState      string   `json:"initial_archive_preview_state,omitempty"`
	InitialArchivePreviewIntegrity  string   `json:"initial_archive_preview_integrity,omitempty"`
	InitialArchiveActivationAllowed bool     `json:"initial_archive_activation_allowed"`
	RestartArchivePayloadSHA256     string   `json:"restart_archive_payload_sha256,omitempty"`
	RestartArchivePreviewSHA256     string   `json:"restart_archive_preview_sha256,omitempty"`
	RestartArchivePreviewState      string   `json:"restart_archive_preview_state,omitempty"`
	RestartArchivePreviewIntegrity  string   `json:"restart_archive_preview_integrity,omitempty"`
	RestartArchiveActivationAllowed bool     `json:"restart_archive_activation_allowed"`
	SameUserPeerDenied              bool     `json:"same_user_peer_denied"`
	DeniedOperations                []string `json:"denied_operations,omitempty"`
	ProviderWritesAttempted         bool     `json:"provider_writes_attempted"`
	RealDataImported                bool     `json:"real_data_imported"`
}

// TestWindowsProtectedStoreServiceOpenerOnDisposableRunner exercises the
// tagged SQLCipher opener inside a real restricted LocalService process. It is
// intentionally opt-in because it creates a temporary Windows service and
// ACLs. It accepts either a GitHub-hosted Windows runner or a manually
// confirmed disposable Windows host with an interactive same-user token. A
// manual run records the base commit and exact patch digest in its evidence.
func TestWindowsProtectedStoreServiceOpenerOnDisposableRunner(t *testing.T) {
	candidate, candidateErr := protectedStoreServiceCandidateIdentity(os.Getenv)
	evidence := protectedStoreServiceEvidence{
		SchemaVersion: 1, EvidenceKind: "synthetic-localservice-sqlcipher-opener-probe",
		CandidateID: candidate.ID, CandidateCommit: candidate.Commit, CandidatePatchSHA256: candidate.PatchSHA256,
		WorkflowRunID: os.Getenv("GITHUB_RUN_ID"), LastStage: "host_admission", ServiceAccount: `NT AUTHORITY\LocalService`,
		ServiceSIDType: "SERVICE_SID_TYPE_RESTRICTED", DeniedOperations: []string{},
	}
	t.Cleanup(func() {
		path := os.Getenv("BHG_PROTECTED_STORE_EVIDENCE_PATH")
		if path == "" {
			return
		}
		if t.Failed() {
			evidence.Conclusion = "failure"
		} else if t.Skipped() {
			evidence.Conclusion = "skipped"
		} else {
			evidence.Conclusion = "passed"
		}
		if err := writeProtectedStoreServiceEvidence(path, evidence); err != nil {
			t.Errorf("retain protected-store acceptance evidence: %v", err)
		}
	})
	if !protectedStoreServiceProbeHostAllowed(os.Getenv) {
		t.Skip("requires explicit test opt-in on GitHub-hosted Windows or a confirmed disposable Windows test host")
	}
	if candidateErr != nil {
		evidence.LastStage = "candidate_identity"
		t.Fatal(candidateErr)
	}
	evidence.LastStage = "create_service_root"

	serviceName := fmt.Sprintf("BHGF13Probe%d", time.Now().UnixNano())
	programData := os.Getenv("ProgramData")
	if programData == "" {
		t.Fatal("ProgramData is unavailable on the Windows runner")
	}
	serviceRoot, err := os.MkdirTemp(programData, "BHG-F13-StoreProbe-")
	if err != nil {
		t.Fatalf("create disposable service root: %v", err)
	}
	serviceRoot, err = filepath.Abs(serviceRoot)
	if err != nil {
		t.Fatalf("resolve disposable service root: %v", err)
	}
	dataRoot := filepath.Join(serviceRoot, "data")
	if err := os.Mkdir(dataRoot, 0o700); err != nil {
		t.Fatalf("create disposable service data root: %v", err)
	}
	markerRoot := filepath.Join(serviceRoot, "runtime")
	if err := os.Mkdir(markerRoot, 0o700); err != nil {
		t.Fatalf("create disposable execution marker root: %v", err)
	}
	runnerUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read Windows runner user SID: %v", err)
	}
	runnerUserSID := runnerUser.User.Sid.String()

	proofDir := t.TempDir()
	proofFile := filepath.Join(proofDir, "protected-store-proof.txt")
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve protected store probe source path")
	}
	packageDir := filepath.Dir(sourceFile)
	buildDir := t.TempDir()
	serviceBinary := filepath.Join(buildDir, "bhg-protected-store-probe.exe")
	build := exec.Command("go", "build", "-tags", "bhg_sqlcipher", "-o", serviceBinary, "./testdata/protectedstoreprobe")
	build.Dir = packageDir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build tagged LocalService protected store probe: %v\n%s", err, output)
	}
	if err := copyOpenSSLCryptoBeside(serviceBinary); err != nil {
		t.Fatalf("prepare the SQLCipher probe's declared OpenSSL runtime dependency: %v", err)
	}
	serviceBinaryDigest, err := protectedStoreFileSHA256(serviceBinary)
	if err != nil {
		t.Fatalf("hash tagged LocalService probe binary: %v", err)
	}
	evidence.ServiceBinarySHA256 = serviceBinaryDigest
	openSSLDigest, err := protectedStoreFileSHA256(filepath.Join(filepath.Dir(serviceBinary), "libcrypto-3-x64.dll"))
	if err != nil {
		t.Fatalf("hash copied OpenSSL runtime dependency: %v", err)
	}
	evidence.OpenSSLDLLSHA256 = openSSLDigest

	manager, err := mgr.Connect()
	if err != nil {
		t.Fatalf("connect to the Windows service manager: %v", err)
	}
	var service *mgr.Service
	defer func() {
		if service != nil {
			stopAndDeleteProbeService(t, service)
			if err := service.Close(); err != nil {
				t.Errorf("close temporary service handle: %v", err)
			}
		}
		if err := manager.Disconnect(); err != nil {
			t.Errorf("disconnect from the Windows service manager: %v", err)
		}
		if err := runICACLS(serviceRoot, "/grant", fmt.Sprintf("*%s:(OI)(CI)(F)", runnerUserSID), "/T", "/C"); err != nil {
			t.Logf("restore disposable test cleanup access: %v", err)
		}
		if err := os.RemoveAll(serviceRoot); err != nil {
			t.Errorf("remove disposable protected store root: %v", err)
		}
	}()

	service, err = manager.CreateService(serviceName, serviceBinary, mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartManual,
		ErrorControl:     mgr.ErrorIgnore,
		ServiceStartName: `NT AUTHORITY\LocalService`,
		DisplayName:      serviceName,
		Description:      "Temporary synthetic BHG encrypted-store qualification probe",
		SidType:          windows.SERVICE_SID_TYPE_RESTRICTED,
	}, "--service-name="+serviceName, "--service-root="+serviceRoot, "--data-root="+dataRoot, "--proof-file="+proofFile)
	if err != nil {
		t.Fatalf("create restricted LocalService store probe: %v", err)
	}
	serviceSID, _, _, err := windows.LookupSID("", `NT SERVICE\`+serviceName)
	if err != nil {
		t.Fatalf("resolve registered temporary service SID: %v", err)
	}
	evidence.ServiceSID = serviceSID.String()
	config, err := service.Config()
	if err != nil {
		t.Fatalf("read temporary service configuration: %v", err)
	}
	if config.ServiceStartName != `NT AUTHORITY\LocalService` || config.SidType != windows.SERVICE_SID_TYPE_RESTRICTED {
		t.Fatalf("temporary service configuration = account %q, SID type %d; want restricted LocalService", config.ServiceStartName, config.SidType)
	}

	if err := runICACLS(proofDir, "/grant", `*S-1-5-19:(OI)(CI)(M)`, fmt.Sprintf("*%s:(OI)(CI)(M)", serviceSID.String())); err != nil {
		t.Fatalf("allow only the temporary service identities to write the sanitized proof: %v", err)
	}
	if err := runICACLS(buildDir, "/grant", `*S-1-5-19:(OI)(CI)(RX)`, fmt.Sprintf("*%s:(OI)(CI)(RX)", serviceSID.String())); err != nil {
		t.Fatalf("allow the temporary service identities to read the probe binary: %v", err)
	}
	if err := runICACLS(serviceBinary, "/grant", `*S-1-5-19:(RX)`, fmt.Sprintf("*%s:(RX)", serviceSID.String())); err != nil {
		t.Fatalf("allow the temporary service identities to execute the probe binary: %v", err)
	}
	initialGrants := []string{
		fmt.Sprintf("*%s:(OI)(CI)(F)", runnerUserSID),
		fmt.Sprintf("*%s:(OI)(CI)(F)", serviceSID.String()),
		`*S-1-5-19:(OI)(CI)(F)`,
		`*S-1-5-18:(OI)(CI)(F)`,
	}
	if err := setProbeACL(serviceRoot, initialGrants...); err != nil {
		t.Fatalf("prepare the disposable service root: %v", err)
	}
	if err := setProbeACL(dataRoot, initialGrants...); err != nil {
		t.Fatalf("prepare the disposable data root: %v", err)
	}
	if err := setProbeACL(markerRoot, initialGrants...); err != nil {
		t.Fatalf("prepare the disposable execution marker root: %v", err)
	}

	if err := service.Start(); err != nil {
		t.Fatalf("start restricted LocalService SQLCipher probe: %v", err)
	}
	evidence.LastStage = "initial_store_create_readback"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := waitForProtectedStoreProof(ctx, service, proofFile, serviceSID.String(), "created"); err != nil {
		status, statusErr := service.Query()
		t.Fatalf("wait for encrypted-store create/readback proof (state=%+v queryErr=%v): %v", status, statusErr, err)
	}
	if err := waitForServiceRunning(ctx, service); err != nil {
		t.Fatalf("wait for service after initial encrypted-store open: %v", err)
	}
	if err := assertProtectedStoreProof(proofFile, serviceSID.String(), "created"); err != nil {
		t.Fatal(err)
	}
	initialProof, err := os.ReadFile(proofFile)
	if err != nil {
		t.Fatalf("read initial synthetic proof: %v", err)
	}
	evidence.InitialProofSHA256 = hashProtectedStoreBytes(initialProof)
	evidence.InitialStoreState = proofValue(string(initialProof), "store_state")
	evidence.InitialStoreOpenMode = proofValue(string(initialProof), "store_open_mode")
	evidence.InitialRecoveryState = proofValue(string(initialProof), "recovery_state")
	evidence.InitialExecutionLedgerState = proofValue(string(initialProof), "execution_ledger_open")
	evidence.EngineVersion = proofValue(string(initialProof), "engine_version")
	evidence.StoreRevision = proofValue(string(initialProof), "store_revision")
	evidence.InitialPassportItemID = proofValue(string(initialProof), "item_id")
	evidence.InitialPassportBodySHA256 = proofValue(string(initialProof), "item_body_sha256")
	evidence.InitialCitationSHA256 = proofValue(string(initialProof), "passport_provenance_sha256")
	evidence.InitialArchivePayloadSHA256 = proofValue(string(initialProof), "archive_payload_sha256")
	evidence.InitialArchivePreviewSHA256 = proofValue(string(initialProof), "archive_preview_database_sha256")
	evidence.InitialArchivePreviewState = proofValue(string(initialProof), "archive_preview_state")
	evidence.InitialArchivePreviewIntegrity = proofValue(string(initialProof), "archive_preview_database_integrity")
	evidence.InitialArchiveActivationAllowed = proofValue(string(initialProof), "archive_preview_activation_allowed") == "true"

	if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		t.Fatalf("stop SQLCipher probe before restart test: %v", err)
	}
	if err := waitForServiceStopped(ctx, service); err != nil {
		t.Fatalf("wait for SQLCipher probe to stop: %v", err)
	}
	if err := os.Remove(proofFile); err != nil {
		t.Fatalf("remove initial proof before restart: %v", err)
	}
	restartConfig, err := service.Config()
	if err != nil {
		t.Fatalf("read LocalService configuration before existing-store restart: %v", err)
	}
	if strings.Contains(restartConfig.BinaryPathName, "--open-existing-store") {
		t.Fatal("initial LocalService configuration unexpectedly requires an existing store")
	}
	restartConfig.BinaryPathName += " --open-existing-store"
	if err := service.UpdateConfig(restartConfig); err != nil {
		t.Fatalf("configure LocalService restart to open only an existing protected store: %v", err)
	}
	evidence.LastStage = "service_restart_recovery"
	if err := service.Start(); err != nil {
		t.Fatalf("restart restricted LocalService SQLCipher probe: %v", err)
	}
	if err := waitForProtectedStoreProof(ctx, service, proofFile, serviceSID.String(), "recovered"); err != nil {
		status, statusErr := service.Query()
		t.Fatalf("wait for encrypted-store restart/recovery proof (state=%+v queryErr=%v): %v", status, statusErr, err)
	}
	if err := waitForServiceRunning(ctx, service); err != nil {
		t.Fatalf("wait for service after encrypted-store recovery: %v", err)
	}
	if err := assertProtectedStoreProof(proofFile, serviceSID.String(), "recovered"); err != nil {
		t.Fatal(err)
	}
	restartProof, err := os.ReadFile(proofFile)
	if err != nil {
		t.Fatalf("read restart recovery proof: %v", err)
	}
	evidence.RestartProofSHA256 = hashProtectedStoreBytes(restartProof)
	evidence.RestartStoreOpenMode = proofValue(string(restartProof), "store_open_mode")
	evidence.RestartRecoveryState = proofValue(string(restartProof), "recovery_state")
	evidence.RestartExecutionLedgerState = proofValue(string(restartProof), "execution_ledger_open")
	evidence.RestartPassportItemID = proofValue(string(restartProof), "item_id")
	evidence.RestartPassportBodySHA256 = proofValue(string(restartProof), "item_body_sha256")
	evidence.RestartCitationSHA256 = proofValue(string(restartProof), "passport_provenance_sha256")
	evidence.RestartArchivePayloadSHA256 = proofValue(string(restartProof), "archive_payload_sha256")
	evidence.RestartArchivePreviewSHA256 = proofValue(string(restartProof), "archive_preview_database_sha256")
	evidence.RestartArchivePreviewState = proofValue(string(restartProof), "archive_preview_state")
	evidence.RestartArchivePreviewIntegrity = proofValue(string(restartProof), "archive_preview_database_integrity")
	evidence.RestartArchiveActivationAllowed = proofValue(string(restartProof), "archive_preview_activation_allowed") == "true"
	if evidence.InitialPassportItemID == "" || evidence.InitialPassportItemID != evidence.RestartPassportItemID ||
		evidence.InitialPassportBodySHA256 == "" || evidence.InitialPassportBodySHA256 != evidence.RestartPassportBodySHA256 ||
		evidence.InitialCitationSHA256 == "" || evidence.InitialCitationSHA256 != evidence.RestartCitationSHA256 {
		t.Fatalf("same Passport item was not recovered after full service restart: initial id/body/citation=%q/%q/%q; restart=%q/%q/%q",
			evidence.InitialPassportItemID, evidence.InitialPassportBodySHA256, evidence.InitialCitationSHA256,
			evidence.RestartPassportItemID, evidence.RestartPassportBodySHA256, evidence.RestartCitationSHA256)
	}
	if evidence.InitialStoreOpenMode != "create-if-missing" || evidence.RestartStoreOpenMode != "existing-only" {
		t.Fatalf("protected store open modes = %q / %q; want first-run create-if-missing followed by installed-service existing-only",
			evidence.InitialStoreOpenMode, evidence.RestartStoreOpenMode)
	}
	if evidence.InitialExecutionLedgerState != "ready" || evidence.RestartExecutionLedgerState != "ready" {
		t.Fatalf("LocalService execution ledger states = %q / %q; want ready across full service restart",
			evidence.InitialExecutionLedgerState, evidence.RestartExecutionLedgerState)
	}
	if err := assertArchivePreviewValues(string(initialProof)); err != nil {
		t.Fatalf("initial service-owned archive preview proof: %v", err)
	}
	if err := assertArchivePreviewValues(string(restartProof)); err != nil {
		t.Fatalf("restart service-owned archive preview proof: %v", err)
	}

	evidence.LastStage = "same_user_peer_denial"
	peerToken, err := createSameUserUnprivilegedPeerToken()
	if err != nil {
		t.Fatalf("create a same-user peer without enabled administrative privileges: %v", err)
	}
	defer peerToken.Close()
	peer := exec.Command(os.Args[0], "-test.run=^TestWindowsProtectedStorePeerDenied$")
	peer.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(peerToken), HideWindow: true}
	peer.Env = append(os.Environ(),
		protectedStorePeerOptIn+"=1",
		protectedStorePeerServiceRoot+"="+serviceRoot,
		protectedStorePeerDataRoot+"="+dataRoot,
		protectedStorePeerVaultRoot+"="+filepath.Join(dataRoot, "personal-vault"),
		protectedStorePeerLedgerRoot+"="+filepath.Join(dataRoot, "execution-ledger"),
		protectedStorePeerMarkerRoot+"="+markerRoot,
		protectedStorePeerParentPID+"="+fmt.Sprint(os.Getpid()),
		protectedStorePeerUserSID+"="+runnerUserSID,
	)
	peerOutput, err := peer.CombinedOutput()
	if err != nil {
		t.Fatalf("same-user peer accessed or altered the service-owned encrypted store: %v\n%s", err, peerOutput)
	}
	if peer.Process == nil || peer.Process.Pid == os.Getpid() {
		t.Fatalf("peer process PID = %v, want a distinct process from %d", peer.Process, os.Getpid())
	}
	evidence.SameUserPeerDenied = true
	evidence.DeniedOperations = []string{
		"service-root-inventory:ERROR_ACCESS_DENIED",
		"store-root-inventory:ERROR_ACCESS_DENIED",
		"vault-inventory:ERROR_ACCESS_DENIED",
		"execution-ledger-inventory:ERROR_ACCESS_DENIED",
		"execution-marker-inventory:ERROR_ACCESS_DENIED",
		"key.dpapi-read:ERROR_ACCESS_DENIED",
		"store.db-read:ERROR_ACCESS_DENIED",
		"execution-key.dpapi-read:ERROR_ACCESS_DENIED",
		"execution.db-read:ERROR_ACCESS_DENIED",
		"key.dpapi-replacement:ERROR_ACCESS_DENIED",
		"store.db-replacement:ERROR_ACCESS_DENIED",
		"key.dpapi-delete-and-rename:ERROR_ACCESS_DENIED",
		"store.db-delete-and-rename:ERROR_ACCESS_DENIED",
		"vault-directory-write-dac-and-write-owner:ERROR_ACCESS_DENIED",
		"key.dpapi-write-dac-and-write-owner:ERROR_ACCESS_DENIED",
		"store.db-write-dac-and-write-owner:ERROR_ACCESS_DENIED",
		"wal-shm-journal-create:ERROR_ACCESS_DENIED",
		"execution-ledger-sidecar-create:ERROR_ACCESS_DENIED",
	}
	evidence.LastStage = "complete"
	t.Logf("restricted LocalService opened SQLCipher 4.20.0, persisted and recovered the same source-cited synthetic Passport item after full service restart, and denied a distinct same-user process direct store access")

	if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		t.Fatalf("stop SQLCipher probe after same-user denial: %v", err)
	}
	if err := waitForServiceStopped(ctx, service); err != nil {
		t.Fatalf("wait for SQLCipher probe cleanup: %v", err)
	}
}

type protectedStoreServiceCandidate struct {
	ID          string
	Commit      string
	PatchSHA256 string
}

func protectedStoreServiceCandidateIdentity(getenv func(string) string) (protectedStoreServiceCandidate, error) {
	if getenv == nil {
		return protectedStoreServiceCandidate{}, errors.New("candidate identity requires an environment reader")
	}
	baseCommit := strings.ToLower(strings.TrimSpace(getenv(protectedStoreCandidateBaseEnv)))
	patchSHA256 := strings.ToLower(strings.TrimSpace(getenv(protectedStoreCandidatePatchEnv)))
	if baseCommit != "" || patchSHA256 != "" {
		if !validProtectedStoreCommitSHA(baseCommit) {
			return protectedStoreServiceCandidate{}, fmt.Errorf("manual candidate base commit %q is not a full 40-character Git SHA", baseCommit)
		}
		if !validProtectedStoreSHA256(patchSHA256) {
			return protectedStoreServiceCandidate{}, fmt.Errorf("manual candidate patch digest %q is not a lowercase SHA-256 value", patchSHA256)
		}
		return protectedStoreServiceCandidate{
			ID: baseCommit + "+patch:" + patchSHA256, Commit: baseCommit, PatchSHA256: patchSHA256,
		}, nil
	}
	commit := strings.ToLower(strings.TrimSpace(getenv("GITHUB_SHA")))
	if !validProtectedStoreCommitSHA(commit) {
		return protectedStoreServiceCandidate{}, errors.New("candidate identity requires GITHUB_SHA or a full manual base commit and patch SHA-256")
	}
	return protectedStoreServiceCandidate{ID: commit, Commit: commit}, nil
}

func validProtectedStoreCommitSHA(value string) bool {
	if len(value) != 40 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 20 && value == strings.ToLower(value)
}

func writeProtectedStoreServiceEvidence(path string, evidence protectedStoreServiceEvidence) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("protected-store evidence path is required")
	}
	payload, err := json.MarshalIndent(evidence, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal protected-store acceptance evidence: %w", err)
	}
	if err := os.WriteFile(path, append(payload, '\n'), 0o600); err != nil {
		return fmt.Errorf("write protected-store acceptance evidence: %w", err)
	}
	return nil
}

func protectedStoreServiceProbeHostAllowed(getenv func(string) string) bool {
	if getenv == nil || getenv(protectedStoreProbeOptIn) != "1" {
		return false
	}
	if strings.EqualFold(getenv("GITHUB_ACTIONS"), "true") &&
		strings.EqualFold(getenv("RUNNER_OS"), "Windows") &&
		strings.EqualFold(getenv("RUNNER_ENVIRONMENT"), "github-hosted") {
		return true
	}
	return getenv(protectedStoreProbeHostOptIn) == protectedStoreProbeHostConfirmation
}

func TestProtectedStoreServiceProbeRequiresExplicitDisposableHostOptIn(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{name: "no opt-in", env: map[string]string{}, want: false},
		{name: "probe only is insufficient on local host", env: map[string]string{protectedStoreProbeOptIn: "1"}, want: false},
		{name: "github hosted windows is admitted after probe opt-in", env: map[string]string{
			protectedStoreProbeOptIn: "1", "GITHUB_ACTIONS": "true", "RUNNER_OS": "Windows", "RUNNER_ENVIRONMENT": "github-hosted",
		}, want: true},
		{name: "self-hosted runner needs disposable confirmation", env: map[string]string{
			protectedStoreProbeOptIn: "1", "GITHUB_ACTIONS": "true", "RUNNER_OS": "Windows", "RUNNER_ENVIRONMENT": "self-hosted",
		}, want: false},
		{name: "disposable host requires exact confirmation", env: map[string]string{
			protectedStoreProbeOptIn: "1", protectedStoreProbeHostOptIn: protectedStoreProbeHostConfirmation,
		}, want: true},
		{name: "wrong disposable confirmation is refused", env: map[string]string{
			protectedStoreProbeOptIn: "1", protectedStoreProbeHostOptIn: "yes",
		}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			getenv := func(key string) string { return test.env[key] }
			if got := protectedStoreServiceProbeHostAllowed(getenv); got != test.want {
				t.Fatalf("protectedStoreServiceProbeHostAllowed() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestProtectedStoreServiceCandidateIdentity(t *testing.T) {
	t.Parallel()

	baseCommit := strings.Repeat("1", 40)
	patchSHA256 := strings.Repeat("a", sha256.Size*2)
	workflowCommit := strings.Repeat("b", 40)
	tests := []struct {
		name    string
		env     map[string]string
		want    protectedStoreServiceCandidate
		wantErr bool
	}{
		{
			name: "manual base and patch bind the exact candidate",
			env: map[string]string{
				protectedStoreCandidateBaseEnv:  baseCommit,
				protectedStoreCandidatePatchEnv: patchSHA256,
			},
			want: protectedStoreServiceCandidate{
				ID: baseCommit + "+patch:" + patchSHA256, Commit: baseCommit, PatchSHA256: patchSHA256,
			},
		},
		{
			name: "workflow commit binds its exact checked out tree",
			env:  map[string]string{"GITHUB_SHA": workflowCommit},
			want: protectedStoreServiceCandidate{ID: workflowCommit, Commit: workflowCommit},
		},
		{
			name:    "incomplete manual patch identity is rejected",
			env:     map[string]string{protectedStoreCandidateBaseEnv: baseCommit},
			wantErr: true,
		},
		{
			name: "invalid manual base commit is rejected",
			env: map[string]string{
				protectedStoreCandidateBaseEnv:  "not-a-commit",
				protectedStoreCandidatePatchEnv: patchSHA256,
			},
			wantErr: true,
		},
		{
			name: "invalid manual patch digest is rejected",
			env: map[string]string{
				protectedStoreCandidateBaseEnv:  baseCommit,
				protectedStoreCandidatePatchEnv: "not-a-digest",
			},
			wantErr: true,
		},
		{name: "missing source identity is rejected", env: map[string]string{}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			getenv := func(key string) string { return test.env[key] }
			got, err := protectedStoreServiceCandidateIdentity(getenv)
			if (err != nil) != test.wantErr {
				t.Fatalf("protectedStoreServiceCandidateIdentity(env) error = %v, want error %t", err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Errorf("protectedStoreServiceCandidateIdentity(env) = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestWriteProtectedStoreServiceEvidenceRetainsSanitizedFailureIdentity(t *testing.T) {
	t.Parallel()

	baseCommit := strings.Repeat("1", 40)
	patchSHA256 := strings.Repeat("a", sha256.Size*2)
	evidence := protectedStoreServiceEvidence{
		SchemaVersion: 1, EvidenceKind: "synthetic-localservice-sqlcipher-opener-probe",
		CandidateID: baseCommit + "+patch:" + patchSHA256, CandidateCommit: baseCommit, CandidatePatchSHA256: patchSHA256,
		LastStage: "service_restart_recovery", Conclusion: "failure", ServiceAccount: `NT AUTHORITY\LocalService`,
		InitialPassportItemID: "continuity_synthetic_owner_acceptance", InitialPassportBodySHA256: strings.Repeat("b", sha256.Size*2),
		InitialCitationSHA256: strings.Repeat("c", sha256.Size*2), ProviderWritesAttempted: false, RealDataImported: false,
	}
	path := filepath.Join(t.TempDir(), "sanitized-evidence.json")
	if err := writeProtectedStoreServiceEvidence(path, evidence); err != nil {
		t.Fatalf("writeProtectedStoreServiceEvidence(%q) error = %v, want nil", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v, want nil", path, err)
	}
	var got protectedStoreServiceEvidence
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal(%q) error = %v, want valid sanitized evidence", path, err)
	}
	if got.CandidateID != evidence.CandidateID || got.CandidateCommit != evidence.CandidateCommit || got.CandidatePatchSHA256 != evidence.CandidatePatchSHA256 {
		t.Errorf("written evidence candidate = %q/%q/%q, want %q/%q/%q", got.CandidateID, got.CandidateCommit, got.CandidatePatchSHA256, evidence.CandidateID, evidence.CandidateCommit, evidence.CandidatePatchSHA256)
	}
	if got.Conclusion != "failure" || got.LastStage != evidence.LastStage {
		t.Errorf("written evidence failure = %q at %q, want %q at %q", got.Conclusion, got.LastStage, evidence.Conclusion, evidence.LastStage)
	}
	if got.ProviderWritesAttempted || got.RealDataImported {
		t.Errorf("written evidence side effects = provider writes %t, real data imported %t, want both false", got.ProviderWritesAttempted, got.RealDataImported)
	}
	if strings.Contains(string(data), "recovery_key") || strings.Contains(string(data), "archive_base64") || strings.Contains(string(data), "personal data") {
		t.Errorf("written evidence %q contains a forbidden key or raw data field", path)
	}
}

// TestWindowsProtectedStorePeerDenied is run only as a restricted same-user
// child by TestWindowsProtectedStoreServiceOpenerOnDisposableRunner.
func TestWindowsProtectedStorePeerDenied(t *testing.T) {
	if os.Getenv(protectedStorePeerOptIn) != "1" {
		t.Skip("runs only as the isolated same-user child of the SQLCipher service probe")
	}
	parentPID, err := parseProtectedStorePeerPID(os.Getenv(protectedStorePeerParentPID))
	if err != nil {
		t.Fatal(err)
	}
	if os.Getpid() == parentPID {
		t.Fatalf("peer process PID %d equals its parent", os.Getpid())
	}
	peerUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read peer process user SID: %v", err)
	}
	if actual, expected := peerUser.User.Sid.String(), os.Getenv(protectedStorePeerUserSID); actual != expected {
		t.Fatalf("peer user SID = %q; want the same owner SID %q", actual, expected)
	}
	adminSID, err := windows.StringToSid("S-1-5-32-544")
	if err != nil {
		t.Fatalf("resolve Administrators SID: %v", err)
	}
	if member, err := windows.GetCurrentProcessToken().IsMember(adminSID); err != nil || member {
		t.Fatalf("peer Administrators membership = %t, error %v; want the admin SID disabled", member, err)
	}
	root := os.Getenv(protectedStorePeerServiceRoot)
	dataRoot := os.Getenv(protectedStorePeerDataRoot)
	vaultRoot := os.Getenv(protectedStorePeerVaultRoot)
	ledgerRoot := os.Getenv(protectedStorePeerLedgerRoot)
	markerRoot := os.Getenv(protectedStorePeerMarkerRoot)
	if root == "" || dataRoot == "" || vaultRoot == "" || ledgerRoot == "" || markerRoot == "" {
		t.Fatal("peer protected-store path arguments are missing")
	}
	assertProbeAccessDenied(t, "service-root inventory", func() error {
		_, err := os.ReadDir(root)
		return err
	})
	assertProbeAccessDenied(t, "store-root inventory", func() error {
		_, err := os.ReadDir(dataRoot)
		return err
	})
	assertProbeAccessDenied(t, "vault inventory", func() error {
		_, err := os.ReadDir(vaultRoot)
		return err
	})
	assertProbeAccessDenied(t, "execution ledger inventory", func() error {
		_, err := os.ReadDir(ledgerRoot)
		return err
	})
	assertProbeAccessDenied(t, "execution marker inventory", func() error {
		_, err := os.ReadDir(markerRoot)
		return err
	})
	assertProtectedStoreControlDenied(t, "vault directory", vaultRoot, true)
	assertProtectedStoreControlDenied(t, "execution ledger directory", ledgerRoot, true)
	assertProtectedStoreControlDenied(t, "execution marker directory", markerRoot, true)
	for _, name := range []string{"execution-key.dpapi", "execution.db", "execution.db.lock"} {
		path := filepath.Join(ledgerRoot, name)
		assertProtectedStoreControlDenied(t, name, path, false)
		assertProbeAccessDenied(t, name+" read", func() error {
			_, err := os.ReadFile(path)
			return err
		})
		assertProbeAccessDenied(t, name+" replacement", func() error {
			return os.WriteFile(path, []byte("unauthorized synthetic peer write"), 0o600)
		})
		assertProbeAccessDenied(t, name+" delete", func() error {
			return os.Remove(path)
		})
		assertProbeAccessDenied(t, name+" rename", func() error {
			return os.Rename(path, path+".unauthorized-rename")
		})
	}
	for _, name := range []string{"key.dpapi", "store.db"} {
		path := filepath.Join(vaultRoot, name)
		assertProtectedStoreControlDenied(t, name, path, false)
		assertProbeAccessDenied(t, name+" read", func() error {
			_, err := os.ReadFile(path)
			return err
		})
		assertProbeAccessDenied(t, name+" replacement", func() error {
			return os.WriteFile(path, []byte("unauthorized synthetic peer write"), 0o600)
		})
		assertProbeAccessDenied(t, name+" delete", func() error {
			return os.Remove(path)
		})
		assertProbeAccessDenied(t, name+" rename", func() error {
			return os.Rename(path, path+".unauthorized-rename")
		})
	}
	for _, name := range []string{"store.db-wal", "store.db-shm", "store.db-journal"} {
		path := filepath.Join(vaultRoot, name)
		assertProbeAccessDenied(t, name+" create", func() error {
			return os.WriteFile(path, []byte("unauthorized synthetic sidecar write"), 0o600)
		})
	}
	for _, name := range []string{"execution.db-wal", "execution.db-shm", "execution.db-journal"} {
		path := filepath.Join(ledgerRoot, name)
		assertProbeAccessDenied(t, name+" create", func() error {
			return os.WriteFile(path, []byte("unauthorized synthetic sidecar write"), 0o600)
		})
	}
}

func assertProtectedStoreControlDenied(t *testing.T, name, path string, directory bool) {
	t.Helper()
	flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT | windows.FILE_FLAG_SEQUENTIAL_SCAN)
	if directory {
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatalf("encode %s path for security-control probe: %v", name, err)
	}
	for _, access := range []struct {
		name string
		mask uint32
	}{
		{name: "WRITE_DAC", mask: windows.WRITE_DAC},
		{name: "WRITE_OWNER", mask: windows.WRITE_OWNER},
	} {
		assertProbeAccessDenied(t, name+" "+access.name, func() error {
			handle, err := windows.CreateFile(pathPointer,
				access.mask,
				windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
				nil, windows.OPEN_EXISTING, flags, 0)
			if err != nil {
				return err
			}
			return windows.CloseHandle(handle)
		})
	}
}

func copyOpenSSLCryptoBeside(serviceBinary string) error {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		return fmt.Errorf("find the UCRT64 gcc installation: %w", err)
	}
	source := filepath.Join(filepath.Dir(gcc), "libcrypto-3-x64.dll")
	contents, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("read declared OpenSSL runtime dependency: %w", err)
	}
	destination := filepath.Join(filepath.Dir(serviceBinary), filepath.Base(source))
	if err := os.WriteFile(destination, contents, 0o600); err != nil {
		return fmt.Errorf("copy OpenSSL runtime beside the synthetic service: %w", err)
	}
	return nil
}

func protectedStoreFileSHA256(path string) (string, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return hashProtectedStoreBytes(contents), nil
}

func hashProtectedStoreBytes(contents []byte) string {
	digest := sha256.Sum256(contents)
	return hex.EncodeToString(digest[:])
}

func proofValue(proof, name string) string {
	prefix := name + "="
	for _, line := range strings.Split(proof, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

func waitForProtectedStoreProof(ctx context.Context, service *mgr.Service, proofFile, expectedServiceSID, expectedRecovery string) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := assertProtectedStoreProof(proofFile, expectedServiceSID, expectedRecovery); err == nil {
			return nil
		} else if !errors.Is(err, os.ErrNotExist) && !strings.Contains(err.Error(), "not complete") {
			return err
		}
		if status, err := service.Query(); err == nil && status.State == svc.Stopped {
			return fmt.Errorf("service stopped before protected-store proof (Win32 exit code %d)", status.Win32ExitCode)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("protected-store service proof timed out: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func assertProtectedStoreProof(proofFile, expectedServiceSID, expectedRecovery string) error {
	contents, err := os.ReadFile(proofFile)
	if err != nil {
		return err
	}
	proof := string(contents)
	if strings.Contains(proof, "probe_error_stage=") {
		return fmt.Errorf("protected-store service failed: %s", strings.TrimSpace(proof))
	}
	for _, expected := range []string{
		"process_sid=S-1-5-19\n",
		"service_sid=" + expectedServiceSID + "\n",
		"service_sid_member=true\n",
		"restricted_token=true\n",
		"execution_ledger_open=ready\n",
		"execution_ledger_restore_quarantined=false\n",
		"store_state=synthetic-only-unqualified\n",
		"real_data_import_allowed=false\n",
		protectedStoreExpectedEngine,
		"recovery_state=" + expectedRecovery + "\n",
		protectedStoreExpectedRevision,
	} {
		if !strings.Contains(proof, expected) {
			return fmt.Errorf("protected-store proof is not complete (missing %q)", expected)
		}
	}
	if !strings.Contains(proof, "item_id=continuity_") || !strings.Contains(proof, "item_body_sha256=") ||
		!strings.Contains(proof, "passport_provenance_sha256=") {
		return errors.New("protected-store proof is missing its nonempty source-cited synthetic Passport receipt")
	}
	if err := assertArchivePreviewValues(proof); err != nil {
		return fmt.Errorf("protected-store proof archive preview: %w", err)
	}
	return nil
}

func assertArchivePreviewValues(proof string) error {
	payloadDigest := proofValue(proof, "archive_payload_sha256")
	archiveDigest := proofValue(proof, "archive_sha256")
	previewDigest := proofValue(proof, "archive_preview_database_sha256")
	if !validProtectedStoreSHA256(archiveDigest) {
		return fmt.Errorf("archive digest %q is not a lowercase SHA-256 value", archiveDigest)
	}
	if !validProtectedStoreSHA256(payloadDigest) || payloadDigest != previewDigest {
		return fmt.Errorf("archive payload digest %q and read-only preview digest %q do not match", payloadDigest, previewDigest)
	}
	if proofValue(proof, "archive_payload_bytes") == "" ||
		proofValue(proof, "archive_payload_bytes") != proofValue(proof, "archive_preview_database_bytes") {
		return fmt.Errorf("archive payload byte count %q and read-only preview byte count %q do not match",
			proofValue(proof, "archive_payload_bytes"), proofValue(proof, "archive_preview_database_bytes"))
	}
	for _, expected := range []string{
		"archive_preview_state=quarantined\n",
		"archive_preview_database_integrity=verified-read-only\n",
		"archive_preview_activation_allowed=false\n",
		"archive_preview_origin_authenticated=false\n",
		"archive_preview_content_classification=unverified\n",
		"archive_preview_deletion_checkpoint_status=not-qualified\n",
		"archive_preview_owner_review_status=not-approved\n",
		"archive_preview_store_revision=1\n",
		"archive_preview_item_count=1\n",
	} {
		if !strings.Contains(proof, expected) {
			return fmt.Errorf("archive preview proof is missing %q", expected)
		}
	}
	return nil
}

func validProtectedStoreSHA256(value string) bool {
	digest, err := hex.DecodeString(value)
	return err == nil && len(digest) == sha256.Size && value == strings.ToLower(value)
}

func TestAssertArchivePreviewValues(t *testing.T) {
	digest := strings.Repeat("a", sha256.Size*2)
	archiveDigest := strings.Repeat("c", sha256.Size*2)
	validProof := strings.Join([]string{
		"archive_payload_sha256=" + digest,
		"archive_payload_bytes=12345",
		"archive_sha256=" + archiveDigest,
		"archive_preview_database_sha256=" + digest,
		"archive_preview_database_bytes=12345",
		"archive_preview_state=quarantined",
		"archive_preview_database_integrity=verified-read-only",
		"archive_preview_activation_allowed=false",
		"archive_preview_origin_authenticated=false",
		"archive_preview_content_classification=unverified",
		"archive_preview_deletion_checkpoint_status=not-qualified",
		"archive_preview_owner_review_status=not-approved",
		"archive_preview_store_revision=1",
		"archive_preview_item_count=1",
	}, "\n") + "\n"
	tests := []struct {
		name    string
		proof   string
		wantErr bool
	}{
		{name: "exact read-only payload", proof: validProof},
		{name: "payload digest mismatch", proof: strings.Replace(validProof, "archive_preview_database_sha256="+digest, "archive_preview_database_sha256="+strings.Repeat("b", sha256.Size*2), 1), wantErr: true},
		{name: "missing archive digest", proof: strings.Replace(validProof, "archive_sha256="+archiveDigest+"\n", "", 1), wantErr: true},
		{name: "activation enabled", proof: strings.Replace(validProof, "archive_preview_activation_allowed=false", "archive_preview_activation_allowed=true", 1), wantErr: true},
		{name: "size mismatch", proof: strings.Replace(validProof, "archive_preview_database_bytes=12345", "archive_preview_database_bytes=12346", 1), wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := assertArchivePreviewValues(test.proof)
			if (err != nil) != test.wantErr {
				t.Errorf("assertArchivePreviewValues(%s) error = %v, wantErr %t", test.name, err, test.wantErr)
			}
		})
	}
}

func parseProtectedStorePeerPID(value string) (int, error) {
	var pid int
	if _, err := fmt.Sscanf(value, "%d", &pid); err != nil || pid <= 0 {
		return 0, fmt.Errorf("invalid protected-store peer parent PID")
	}
	return pid, nil
}
