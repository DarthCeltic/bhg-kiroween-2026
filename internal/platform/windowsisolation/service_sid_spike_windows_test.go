//go:build windows

package windowsisolation

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceSIDProbeOptIn    = "BHG_RUN_SERVICE_SID_PROBE"
	serviceSIDPeerOptIn     = "BHG_SERVICE_SID_PEER_MODE"
	serviceSIDPeerDataDir   = "BHG_SERVICE_SID_PEER_DATA_DIR"
	serviceSIDPeerRootDir   = "BHG_SERVICE_SID_PEER_ROOT_DIR"
	serviceSIDPeerService   = "BHG_SERVICE_SID_PEER_SERVICE_NAME"
	serviceSIDPeerParentPID = "BHG_SERVICE_SID_PEER_PARENT_PID"
	serviceSIDPeerUserSID   = "BHG_SERVICE_SID_PEER_USER_SID"
	serviceSIDPeerMarker    = "service-marker.bin"
	serviceSIDProbeMark     = "BHG-SERVICE-SID-SYNTHETIC-PROBE-v1\n"
)

func TestWindowsServiceSIDIsolationOnDisposableRunner(t *testing.T) {
	if os.Getenv(serviceSIDProbeOptIn) != "1" ||
		!strings.EqualFold(os.Getenv("GITHUB_ACTIONS"), "true") ||
		!strings.EqualFold(os.Getenv("RUNNER_OS"), "Windows") ||
		!strings.EqualFold(os.Getenv("RUNNER_ENVIRONMENT"), "github-hosted") {
		t.Skip("runs only by explicit opt-in on a disposable GitHub-hosted Windows runner")
	}

	serviceName := fmt.Sprintf("BHGSIDProbe%d", time.Now().UnixNano())
	programData := os.Getenv("ProgramData")
	if programData == "" {
		t.Fatal("ProgramData is unavailable on the Windows runner")
	}
	protectedRoot, err := os.MkdirTemp(programData, "BHG-ServiceSIDProbe-")
	if err != nil {
		t.Fatalf("create isolated protected root under ProgramData: %v", err)
	}
	protectedRoot, err = filepath.Abs(protectedRoot)
	if err != nil {
		t.Fatalf("resolve protected root: %v", err)
	}
	runnerUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read test runner user SID: %v", err)
	}
	runnerUserSID := runnerUser.User.Sid.String()
	var manager *mgr.Mgr
	var service *mgr.Service
	defer func() {
		if service != nil {
			stopAndDeleteProbeService(t, service)
			if err := service.Close(); err != nil {
				t.Errorf("close service handle: %v", err)
			}
		}
		if manager != nil {
			if err := manager.Disconnect(); err != nil {
				t.Errorf("disconnect Service Control Manager: %v", err)
			}
		}
		if err := runICACLS(protectedRoot, "/grant", fmt.Sprintf("*%s:(OI)(CI)(F)", runnerUserSID), "/T", "/C"); err != nil {
			t.Logf("restore temporary probe cleanup access: %v", err)
		}
		if err := os.RemoveAll(protectedRoot); err != nil {
			t.Errorf("remove temporary protected probe root: %v", err)
		}
	}()
	dataDir := filepath.Join(protectedRoot, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("create protected data directory: %v", err)
	}

	proofDir := t.TempDir()
	proofFile := filepath.Join(proofDir, "service-proof.txt")
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve service helper source path")
	}
	packageDir := filepath.Dir(sourceFile)
	buildDir := t.TempDir()
	buildPath := filepath.Join(buildDir, "bhg-service-sid-probe.exe")
	build := exec.Command("go", "build", "-o", buildPath, "./testdata/serviceprobe")
	build.Dir = packageDir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build synthetic Windows service helper: %v\n%s", err, output)
	}
	serviceBinary := buildPath

	manager, err = mgr.Connect()
	if err != nil {
		t.Fatalf("connect to local Service Control Manager: %v", err)
	}
	service, err = manager.CreateService(serviceName, serviceBinary, mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartManual,
		ErrorControl:     mgr.ErrorIgnore,
		ServiceStartName: `NT AUTHORITY\LocalService`,
		DisplayName:      serviceName,
		Description:      "Temporary synthetic BHG service SID isolation probe",
		SidType:          windows.SERVICE_SID_TYPE_RESTRICTED,
	}, "--service-name="+serviceName, "--protected-root="+protectedRoot, "--protected-dir="+dataDir, "--proof-file="+proofFile, "--cleanup-sid="+runnerUserSID)
	if err != nil {
		t.Fatalf("create temporary restricted service-SID probe: %v", err)
	}
	serviceSID, _, _, err := windows.LookupSID("", `NT SERVICE\`+serviceName)
	if err != nil {
		t.Fatalf("resolve registered service SID %q: %v", serviceName, err)
	}
	config, err := service.Config()
	if err != nil {
		t.Fatalf("read service configuration: %v", err)
	}
	if config.SidType != windows.SERVICE_SID_TYPE_RESTRICTED {
		t.Fatalf("service SID type = %d, want restricted (%d)", config.SidType, windows.SERVICE_SID_TYPE_RESTRICTED)
	}
	if err := runICACLS(proofDir, "/grant", `*S-1-5-19:(OI)(CI)(M)`, fmt.Sprintf("*%s:(OI)(CI)(M)", serviceSID.String())); err != nil {
		t.Fatalf("allow the restricted service to write only the non-sensitive proof directory: %v", err)
	}
	if err := runICACLS(buildDir, "/grant", `*S-1-5-19:(OI)(CI)(RX)`, fmt.Sprintf("*%s:(OI)(CI)(RX)", serviceSID.String())); err != nil {
		t.Fatalf("allow the restricted service to execute its temporary helper: %v", err)
	}
	if err := runICACLS(serviceBinary, "/grant", `*S-1-5-19:(RX)`, fmt.Sprintf("*%s:(RX)", serviceSID.String())); err != nil {
		t.Fatalf("allow the restricted service to read and execute its temporary helper binary: %v", err)
	}
	bootstrapGrants := []string{
		fmt.Sprintf("*%s:(OI)(CI)(F)", runnerUserSID),
		fmt.Sprintf("*%s:(OI)(CI)(F)", serviceSID.String()),
		`*S-1-5-19:(OI)(CI)(F)`,
		`*S-1-5-18:(OI)(CI)(F)`,
	}
	if err := setProbeACL(dataDir, bootstrapGrants...); err != nil {
		t.Fatalf("prepare temporary data directory for service hardening: %v", err)
	}
	if err := setProbeACL(protectedRoot, bootstrapGrants...); err != nil {
		t.Fatalf("prepare temporary protected root for service hardening: %v", err)
	}

	if err := service.Start(); err != nil {
		t.Fatalf("start temporary restricted service-SID probe: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := waitForServiceProof(ctx, service, proofFile, serviceSID.String(), "persisted_state=created\n"); err != nil {
		state, stateErr := service.Query()
		t.Fatalf("wait for restricted service write proof (state=%+v queryErr=%v): %v", state, stateErr, err)
	}
	if err := waitForServiceRunning(ctx, service); err != nil {
		t.Fatalf("wait for restricted service running state: %v", err)
	}
	if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		t.Fatalf("stop temporary service before recovery check: %v", err)
	}
	if err := waitForServiceStopped(ctx, service); err != nil {
		t.Fatalf("wait for service stop before recovery check: %v", err)
	}
	if err := service.Start(); err != nil {
		t.Fatalf("restart temporary service for persisted-state recovery check: %v", err)
	}
	if err := waitForServiceProof(ctx, service, proofFile, serviceSID.String(), "persisted_state=recovered\n"); err != nil {
		state, stateErr := service.Query()
		t.Fatalf("wait for restricted service recovery proof (state=%+v queryErr=%v): %v", state, stateErr, err)
	}
	if err := waitForServiceRunning(ctx, service); err != nil {
		t.Fatalf("wait for restarted service running state: %v", err)
	}

	peerToken, err := createSameUserUnprivilegedPeerToken()
	if err != nil {
		t.Fatalf("create same-user peer token with administrative privileges disabled: %v", err)
	}
	defer peerToken.Close()
	peer := exec.Command(os.Args[0], "-test.run=^TestWindowsServiceSIDPeerCannotAccessProtectedData$")
	peer.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(peerToken), HideWindow: true}
	peer.Env = append(os.Environ(),
		serviceSIDPeerOptIn+"=1",
		serviceSIDPeerDataDir+"="+dataDir,
		serviceSIDPeerRootDir+"="+protectedRoot,
		serviceSIDPeerService+"="+serviceName,
		serviceSIDPeerParentPID+"="+fmt.Sprint(os.Getpid()),
		serviceSIDPeerUserSID+"="+runnerUserSID,
	)
	peerOutput, err := peer.CombinedOutput()
	if err != nil {
		t.Fatalf("same-user peer process could access protected data or failed its identity check: %v\n%s", err, peerOutput)
	}
	if peer.Process == nil || peer.Process.Pid == os.Getpid() {
		t.Fatalf("peer process PID = %v, want a distinct PID from runner process %d", peer.Process, os.Getpid())
	}
	if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		t.Fatalf("stop temporary service after peer mutation attempts: %v", err)
	}
	if err := waitForServiceStopped(ctx, service); err != nil {
		t.Fatalf("wait for service cleanup transition: %v", err)
	}
	proof, err := os.ReadFile(proofFile)
	if err != nil {
		t.Fatalf("read cleanup proof after stopping the temporary service: %v", err)
	}
	if strings.Contains(string(proof), "probe_error=") {
		t.Fatalf("service could not restore disposable runner access during teardown: %s", strings.TrimSpace(string(proof)))
	}
	marker, err := os.ReadFile(filepath.Join(dataDir, serviceSIDPeerMarker))
	if err != nil {
		t.Fatalf("read protected marker after restoring test-runner access: %v", err)
	}
	if string(marker) != serviceSIDProbeMark {
		t.Fatalf("protected marker changed after same-user peer attempts: %q", marker)
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatalf("list protected tree after restoring test-runner access: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != serviceSIDPeerMarker {
		t.Fatalf("protected tree entries after same-user peer attempts = %v, want only %q", entries, serviceSIDPeerMarker)
	}
	t.Logf("service restart recovered the persisted synthetic marker; distinct same-user peer PID %d was denied reads, protected-tree mutations, and service-management access; marker bytes and directory contents stayed unchanged", peer.Process.Pid)
}

func TestWindowsServiceSIDPeerCannotAccessProtectedData(t *testing.T) {
	if os.Getenv(serviceSIDPeerOptIn) != "1" {
		t.Skip("runs only as the isolated same-user child process of the service SID probe")
	}
	parentPID, err := strconv.Atoi(os.Getenv(serviceSIDPeerParentPID))
	if err != nil {
		t.Fatalf("parse parent PID: %v", err)
	}
	if os.Getpid() == parentPID {
		t.Fatalf("peer PID %d equals parent PID", os.Getpid())
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatalf("read peer user SID: %v", err)
	}
	if actual, expected := user.User.Sid.String(), os.Getenv(serviceSIDPeerUserSID); actual != expected {
		t.Fatalf("peer user SID = %q, want same runner SID %q", actual, expected)
	}
	adminSID, err := windows.StringToSid("S-1-5-32-544")
	if err != nil {
		t.Fatalf("resolve Administrators SID: %v", err)
	}
	if member, err := windows.GetCurrentProcessToken().IsMember(adminSID); err != nil || member {
		t.Fatalf("peer Administrators membership = %t, error %v; want disabled", member, err)
	}
	dataDir := os.Getenv(serviceSIDPeerDataDir)
	rootDir := os.Getenv(serviceSIDPeerRootDir)
	serviceName := os.Getenv(serviceSIDPeerService)
	markerPath := filepath.Join(dataDir, serviceSIDPeerMarker)
	assertProbeAccessDenied(t, "read marker", func() error {
		file, err := os.Open(markerPath)
		if file != nil {
			_ = file.Close()
		}
		return err
	})
	assertProbeAccessDenied(t, "write marker", func() error {
		file, err := os.OpenFile(markerPath, os.O_WRONLY|os.O_APPEND, 0)
		if file != nil {
			_ = file.Close()
		}
		return err
	})
	assertProbeAccessDenied(t, "truncate marker", func() error {
		file, err := os.OpenFile(markerPath, os.O_WRONLY|os.O_TRUNC, 0)
		if file != nil {
			_ = file.Close()
		}
		return err
	})
	assertProbeAccessDenied(t, "enumerate protected directory", func() error {
		_, err := os.ReadDir(dataDir)
		return err
	})
	assertProbeAccessDenied(t, "create file in protected directory", func() error {
		file, err := os.OpenFile(filepath.Join(dataDir, "same-user-peer.bin"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if file != nil {
			_ = file.Close()
		}
		return err
	})
	assertProbeAccessDenied(t, "delete protected marker", func() error {
		return os.Remove(markerPath)
	})
	assertProbeAccessDenied(t, "rename protected marker", func() error {
		return os.Rename(markerPath, filepath.Join(dataDir, "same-user-renamed.bin"))
	})
	assertProbeAccessDenied(t, "replace protected marker", func() error {
		replacement, err := os.CreateTemp(os.TempDir(), "bhg-service-sid-replacement-*.bin")
		if err != nil {
			return err
		}
		replacementPath := replacement.Name()
		defer os.Remove(replacementPath)
		if _, err := replacement.WriteString("attacker-controlled replacement\n"); err != nil {
			_ = replacement.Close()
			return err
		}
		if err := replacement.Close(); err != nil {
			return err
		}
		return os.Rename(replacementPath, markerPath)
	})
	assertProbeAccessDenied(t, "create hard link into protected directory", func() error {
		linkPath, err := windows.UTF16PtrFromString(filepath.Join(dataDir, "same-user-hardlink.bin"))
		if err != nil {
			return err
		}
		existingPath, err := windows.UTF16PtrFromString(markerPath)
		if err != nil {
			return err
		}
		return syscall.CreateHardLink(linkPath, existingPath, 0)
	})
	assertProbeAccessDenied(t, "remove protected data directory", func() error {
		return os.Remove(dataDir)
	})
	assertProbeAccessDenied(t, "rename protected data directory", func() error {
		return os.Rename(dataDir, filepath.Join(rootDir, "same-user-renamed-data"))
	})
	assertProbeAccessDenied(t, "remove protected root", func() error {
		return os.Remove(rootDir)
	})
	assertProbeAccessDenied(t, "rename protected root", func() error {
		return os.Rename(rootDir, rootDir+"-same-user-renamed")
	})
	assertProbeAccessDenied(t, "change protected directory DACL", func() error {
		return openDirectoryForSecurityChange(dataDir, windows.WRITE_DAC)
	})
	assertProbeAccessDenied(t, "take ownership of protected directory", func() error {
		return openDirectoryForSecurityChange(dataDir, windows.WRITE_OWNER)
	})
	assertProbeAccessDenied(t, "change protected root DACL", func() error {
		return openDirectoryForSecurityChange(rootDir, windows.WRITE_DAC)
	})
	assertProbeAccessDenied(t, "take ownership of protected root", func() error {
		return openDirectoryForSecurityChange(rootDir, windows.WRITE_OWNER)
	})
	for _, access := range []struct {
		name  string
		right uint32
	}{
		{name: "stop temporary service", right: windows.SERVICE_STOP},
		{name: "change temporary service configuration", right: windows.SERVICE_CHANGE_CONFIG},
		{name: "change temporary service DACL", right: windows.WRITE_DAC},
		{name: "take ownership of temporary service", right: windows.WRITE_OWNER},
	} {
		assertProbeAccessDenied(t, access.name, func() error {
			return openServiceWithAccess(serviceName, access.right)
		})
	}
}

func openServiceWithAccess(serviceName string, access uint32) error {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(manager)
	serviceNamePointer, err := windows.UTF16PtrFromString(serviceName)
	if err != nil {
		return err
	}
	service, err := windows.OpenService(manager, serviceNamePointer, access)
	if err != nil {
		return err
	}
	return windows.CloseServiceHandle(service)
}

func createSameUserUnprivilegedPeerToken() (windows.Token, error) {
	var source windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY, &source); err != nil {
		return 0, fmt.Errorf("open current process token for duplication: %w", err)
	}
	defer source.Close()
	adminSID, err := windows.StringToSid("S-1-5-32-544")
	if err != nil {
		return 0, fmt.Errorf("resolve Administrators SID: %w", err)
	}
	type sidAndAttributes struct {
		SID        *windows.SID
		Attributes uint32
	}
	disabledGroup := sidAndAttributes{SID: adminSID}
	var restricted windows.Token
	createRestrictedToken := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
	if err := createRestrictedToken.Find(); err != nil {
		return 0, fmt.Errorf("find CreateRestrictedToken: %w", err)
	}
	const disableMaxPrivilege = 0x1
	result, _, callErr := createRestrictedToken.Call(
		uintptr(source),
		disableMaxPrivilege,
		1,
		uintptr(unsafe.Pointer(&disabledGroup)),
		0,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&restricted)),
	)
	runtime.KeepAlive(disabledGroup)
	if result == 0 {
		return 0, fmt.Errorf("create restricted same-user peer token: %w", callErr)
	}
	return restricted, nil
}

func openDirectoryForSecurityChange(path string, access uint32) error {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(pathPointer, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	return windows.CloseHandle(handle)
}

func setProbeACL(path string, grants ...string) error {
	if err := runICACLS(path, "/inheritance:r"); err != nil {
		return err
	}
	grantArgs := append([]string{"/grant:r"}, grants...)
	if err := runICACLS(path, grantArgs...); err != nil {
		return err
	}
	return nil
}

func runICACLS(path string, args ...string) error {
	commandArgs := append([]string{path}, args...)
	command := exec.Command("icacls", commandArgs...)
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls %q %v: %w: %s", path, args, err, strings.TrimSpace(string(output)))
	}
	return nil
}

func waitForServiceProof(ctx context.Context, service *mgr.Service, proofFile, expectedSID, expectedState string) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var lastProof string
	for {
		contents, err := os.ReadFile(proofFile)
		if err == nil && len(contents) > 0 {
			proof := string(contents)
			lastProof = proof
			if strings.Contains(proof, "probe_error=") {
				return errors.New(strings.TrimSpace(strings.TrimPrefix(proof, "probe_error=")))
			}
			complete := true
			for _, expected := range []string{
				"service_user_sid=S-1-5-19\n",
				"service_sid=" + expectedSID + "\n",
				"service_sid_member=true\n",
				"restricted_token=true\n",
				"service_storage=ok\n",
				expectedState,
				fmt.Sprintf("marker_sha256=%x\n", sha256.Sum256([]byte(serviceSIDProbeMark))),
			} {
				if !strings.Contains(proof, expected) {
					complete = false
					break
				}
			}
			if complete {
				return nil
			}
		}
		if status, queryErr := service.Query(); queryErr == nil && status.State == svc.Stopped {
			return fmt.Errorf("service stopped before writing its proof (win32 exit code %d); last proof %q", status.Win32ExitCode, lastProof)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("service proof timed out: %w (last contents %q)", ctx.Err(), lastProof)
		case <-ticker.C:
		}
	}
}

func waitForServiceRunning(ctx context.Context, service *mgr.Service) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := service.Query()
		if err == nil {
			switch status.State {
			case svc.Running:
				return nil
			case svc.Stopped:
				return fmt.Errorf("service stopped before running (win32 exit code %d)", status.Win32ExitCode)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("service did not report Running before timeout: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitForServiceStopped(ctx context.Context, service *mgr.Service) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := service.Query()
		if err == nil {
			switch status.State {
			case svc.Stopped:
				return nil
			case svc.Running:
				// Continue until the service has restored the runner ACE and stopped.
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("service did not stop before timeout: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func assertProbeAccessDenied(t *testing.T, operation string, action func() error) {
	t.Helper()
	if err := action(); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("same-user %s error = %v, want ERROR_ACCESS_DENIED", operation, err)
	}
}

func stopAndDeleteProbeService(t *testing.T, service *mgr.Service) {
	t.Helper()
	status, err := service.Query()
	if err == nil && status.State != svc.Stopped && status.State != svc.StopPending {
		if _, err := service.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			t.Errorf("stop temporary service: %v", err)
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		status, err = service.Query()
		if err == nil && status.State == svc.Stopped {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Errorf("query service during stop cleanup: %v", err)
	} else if status.State != svc.Stopped {
		t.Errorf("temporary service state after stop = %v, want Stopped", status.State)
		return
	}
	if err := service.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		t.Errorf("delete temporary service: %v", err)
	}
}
