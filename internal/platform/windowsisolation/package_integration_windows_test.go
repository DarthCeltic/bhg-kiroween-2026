//go:build windows && windowsisolationintegration

package windowsisolation

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestInstalledPackageConnectsToPackagePipe(t *testing.T) {
	packageFamilyName := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_PFN"))
	appUserModelID := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_AUMID"))
	if packageFamilyName == "" || appUserModelID == "" {
		t.Skip("register the synthetic AppContainer package with scripts/test-windows-isolation-package.ps1")
	}

	packageSID, err := deriveAppContainerSID(packageFamilyName)
	if err != nil {
		t.Fatalf("derive AppContainer SID for installed package %q: %v", packageFamilyName, err)
	}
	packageData, err := appContainerFolderPath(packageSID.String())
	if err != nil {
		t.Fatalf("resolve installed package data path: %v", err)
	}
	temporaryData := filepath.Join(packageData, "Temp")
	if err := os.MkdirAll(temporaryData, 0o700); err != nil {
		t.Fatalf("prepare installed package temporary data path: %v", err)
	}

	resultPrefix := fmt.Sprintf("bhg-ipc-result-%d-%d", os.Getpid(), time.Now().UnixNano())
	firstResultPath := filepath.Join(temporaryData, resultPrefix+"-first.txt")
	firstReleasePath := firstResultPath + ".release"
	secondResultPath := filepath.Join(temporaryData, resultPrefix+"-second.txt")
	secondReleasePath := secondResultPath + ".release"
	t.Cleanup(func() {
		for _, path := range []string{firstResultPath, firstReleasePath, secondResultPath, secondReleasePath} {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Errorf("remove packaged IPC test result %q: %v", path, err)
			}
		}
	})

	pipe, err := NewPackagePipe(packageSID.String())
	if err != nil {
		t.Fatalf("create package-restricted IPC endpoint for %q: %v", packageFamilyName, err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package IPC endpoint: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	firstProcess, err := LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), firstResultPath, "wait"})
	if err != nil {
		t.Fatalf("activate and bind first installed AppContainer package instance %q: %v", packageFamilyName, err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(firstReleasePath, []byte("release"), 0o600); err != nil {
			t.Errorf("release first packaged probe process: %v", err)
		}
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer waitCancel()
		if _, err := firstProcess.Wait(waitCtx); err != nil {
			t.Errorf("wait for first packaged probe process to exit: %v", err)
		}
		if err := firstProcess.Close(); err != nil {
			t.Errorf("close first activated package process binding: %v", err)
		}
	})
	waitForProbeResult(t, firstResultPath, "waiting", 15*time.Second)

	secondProcess, err := LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), secondResultPath, "connect-wait-ack"})
	if err != nil {
		t.Fatalf("activate and bind second installed AppContainer package instance %q: %v", packageFamilyName, err)
	}
	if secondProcess.PID() == firstProcess.PID() {
		_ = secondProcess.Close()
		t.Fatalf("overlapping package activation reused PID %d; the packaged client must declare SupportsMultipleInstances to preserve per-launch process binding", firstProcess.PID())
	}
	t.Cleanup(func() {
		if err := os.WriteFile(secondReleasePath, []byte("release"), 0o600); err != nil {
			t.Errorf("release second packaged probe process: %v", err)
		}
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer waitCancel()
		if _, err := secondProcess.Wait(waitCtx); err != nil {
			t.Errorf("wait for second packaged probe process to exit: %v", err)
		}
		if err := secondProcess.Close(); err != nil {
			t.Errorf("close second activated package process binding: %v", err)
		}
	})
	waitForProbeResult(t, secondResultPath, "waiting", 15*time.Second)

	var brokerSession, packageSession uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &brokerSession); err != nil {
		t.Fatalf("resolve broker Windows session: %v", err)
	}
	if err := windows.ProcessIdToSessionId(secondProcess.PID(), &packageSession); err != nil {
		t.Fatalf("resolve package Windows session: %v", err)
	}
	brokerIdentity := tokenIdentityForProcess(t, uint32(os.Getpid()))
	packageIdentity := tokenIdentityForProcess(t, secondProcess.PID())
	t.Logf("broker session=%d identity=%s; package session=%d identity=%s; endpoint=%q", brokerSession, brokerIdentity, packageSession, packageIdentity, pipe.Name())
	if brokerSession != packageSession || brokerIdentity.UserSID != packageIdentity.UserSID || brokerIdentity.LogonSID != packageIdentity.LogonSID {
		t.Fatalf("packaged probe does not share the broker's user/logon session: broker=%+v session=%d package=%+v session=%d", brokerIdentity, brokerSession, packageIdentity, packageSession)
	}
	if packageIdentity.AppContainerSID != packageSID.String() {
		t.Fatalf("packaged probe AppContainer SID = %q, want derived package SID %q", packageIdentity.AppContainerSID, packageSID.String())
	}

	type acceptResult struct {
		pipe *VerifiedPipe
		err  error
	}
	acceptedResult := make(chan acceptResult, 1)
	go func() {
		accepted, err := pipe.Accept(ctx, secondProcess)
		acceptedResult <- acceptResult{pipe: accepted, err: err}
	}()
	if err := os.WriteFile(secondReleasePath, []byte("release"), 0o600); err != nil {
		t.Fatalf("release second packaged probe to connect: %v", err)
	}
	var result acceptResult
	select {
	case result = <-acceptedResult:
	case <-ctx.Done():
		t.Fatalf("packaged client did not connect: %v", ctx.Err())
	}
	if result.err != nil || result.pipe == nil {
		t.Fatalf("PackagePipe.Accept(package %q, PID %d) = (%v, %v), want a verified connection", packageFamilyName, secondProcess.PID(), result.pipe, result.err)
	}
	accepted := result.pipe
	t.Cleanup(func() {
		if err := accepted.Close(); err != nil {
			t.Errorf("close accepted packaged IPC connection: %v", err)
		}
	})

	var message [64]byte
	var read uint32
	if err := windows.ReadFile(accepted.Handle(), message[:], &read, nil); err != nil {
		t.Fatalf("read packaged AppContainer IPC probe: %v", err)
	}
	if got, want := string(message[:read]), "BHG-PACKAGED-IPC-PROBE"; got != want {
		t.Fatalf("packaged AppContainer IPC message = %q, want %q", got, want)
	}
	var ackWritten uint32
	if err := windows.WriteFile(accepted.Handle(), []byte("BHG-PACKAGED-IPC-ACK"), &ackWritten, nil); err != nil {
		t.Fatalf("acknowledge verified packaged AppContainer IPC probe: %v", err)
	}
	if ackWritten != uint32(len("BHG-PACKAGED-IPC-ACK")) {
		t.Fatalf("packaged AppContainer IPC acknowledgement wrote %d bytes, want %d", ackWritten, len("BHG-PACKAGED-IPC-ACK"))
	}
	if exitCode, err := secondProcess.Wait(ctx); err != nil || exitCode != 0 {
		t.Fatalf("second packaged AppContainer probe exit = (%d, %v), want (0, nil)", exitCode, err)
	}
	if got, err := os.ReadFile(secondResultPath); err != nil || string(got) != "connected" {
		t.Fatalf("second packaged AppContainer helper result = %q, error %v; want %q", got, err, "connected")
	}

	if err := os.WriteFile(firstReleasePath, []byte("release"), 0o600); err != nil {
		t.Fatalf("release first same-package process: %v", err)
	}
	if exitCode, err := firstProcess.Wait(ctx); err != nil || exitCode != 0 {
		t.Fatalf("first same-package probe exit = (%d, %v), want (0, nil)", exitCode, err)
	}
	if got, err := os.ReadFile(firstResultPath); err != nil || string(got) != "waited" {
		t.Fatalf("first same-package probe result = %q, error %v; want %q", got, err, "waited")
	}
}

func TestInstalledPackageServesHTTPOnVerifiedPipe(t *testing.T) {
	packageFamilyName := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_PFN"))
	appUserModelID := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_AUMID"))
	if packageFamilyName == "" || appUserModelID == "" {
		t.Skip("register the synthetic AppContainer package with scripts/test-windows-isolation-package.ps1")
	}

	packageSID, err := deriveAppContainerSID(packageFamilyName)
	if err != nil {
		t.Fatalf("derive AppContainer SID for package %q: %v", packageFamilyName, err)
	}
	packageData, err := appContainerFolderPath(packageSID.String())
	if err != nil {
		t.Fatalf("resolve package data directory: %v", err)
	}
	temporaryData := filepath.Join(packageData, "Temp")
	if err := os.MkdirAll(temporaryData, 0o700); err != nil {
		t.Fatalf("prepare package temporary directory: %v", err)
	}
	resultPath := filepath.Join(temporaryData, fmt.Sprintf("bhg-http-probe-%d-%d.txt", os.Getpid(), time.Now().UnixNano()))
	t.Cleanup(func() {
		if err := os.Remove(resultPath); err != nil && !os.IsNotExist(err) {
			t.Errorf("remove packaged HTTP result %q: %v", resultPath, err)
		}
	})

	pipe, err := NewPackagePipe(packageSID.String())
	if err != nil {
		t.Fatalf("create package-restricted HTTP pipe: %v", err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package HTTP pipe: %v", err)
		}
	})

	process, err := LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), resultPath, "http"})
	if err != nil {
		t.Fatalf("launch packaged HTTP client: %v", err)
	}
	t.Cleanup(func() {
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := process.Wait(waitCtx); err != nil {
			t.Errorf("wait for packaged HTTP client cleanup: %v", err)
		}
		if err := process.Close(); err != nil {
			t.Errorf("close packaged HTTP client binding: %v", err)
		}
	})

	const expectedBodyLength = 70 * 1024
	handled := make(chan struct{}, 1)
	server := &http.Server{
		ReadHeaderTimeout: time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      2 * time.Second,
		IdleTimeout:       time.Second,
		MaxHeaderBytes:    16 * 1024,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil || len(body) != expectedBodyLength {
				http.Error(w, "unexpected request body", http.StatusBadRequest)
				return
			}
			handled <- struct{}{}
			_, _ = w.Write([]byte("verified"))
		}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	serveResult := make(chan error, 1)
	go func() { serveResult <- pipe.ServeHTTP(ctx, process, server) }()

	if exitCode, err := process.Wait(ctx); err != nil || exitCode != 0 {
		t.Fatalf("packaged HTTP client exit = (%d, %v), want (0, nil)", exitCode, err)
	}
	if got, err := os.ReadFile(resultPath); err != nil || string(got) != "http-ok" {
		t.Fatalf("packaged HTTP result = %q, error %v; want http-ok", got, err)
	}
	select {
	case <-handled:
	default:
		t.Fatal("packaged HTTP request did not reach the API handler")
	}
	select {
	case err := <-serveResult:
		if err != nil {
			t.Fatalf("PackagePipe.ServeHTTP() after packaged request = %v, want nil", err)
		}
	case <-ctx.Done():
		t.Fatalf("verified HTTP listener did not finish after package client exit: %v", ctx.Err())
	}
}

func TestInstalledPackageCanTerminateExactRetainedProcess(t *testing.T) {
	packageFamilyName := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_PFN"))
	appUserModelID := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_AUMID"))
	if packageFamilyName == "" || appUserModelID == "" {
		t.Skip("register the synthetic AppContainer package with scripts/test-windows-isolation-package.ps1")
	}

	packageSID, err := deriveAppContainerSID(packageFamilyName)
	if err != nil {
		t.Fatalf("derive AppContainer SID for package %q: %v", packageFamilyName, err)
	}
	pipe, err := NewPackagePipe(packageSID.String())
	if err != nil {
		t.Fatalf("create package-scoped pipe for process test: %v", err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package-scoped pipe: %v", err)
		}
	})

	packageData, err := appContainerFolderPath(packageSID.String())
	if err != nil {
		t.Fatalf("resolve synthetic package profile: %v", err)
	}
	resultPath := filepath.Join(packageData, "Temp", fmt.Sprintf("bhg-process-terminate-%d-%d.txt", os.Getpid(), time.Now().UnixNano()))
	t.Cleanup(func() {
		if err := os.Remove(resultPath); err != nil && !os.IsNotExist(err) {
			t.Errorf("remove synthetic process result: %v", err)
		}
	})

	process, err := LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), resultPath, "wait"})
	if err != nil {
		t.Fatalf("launch exact AppContainer process: %v", err)
	}
	t.Cleanup(func() {
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := process.Wait(waitCtx); err != nil {
			_ = process.Terminate(1)
		}
		if err := process.Close(); err != nil {
			t.Errorf("close retained AppContainer process: %v", err)
		}
	})
	waitForProbeResult(t, resultPath, "waiting", 10*time.Second)

	if err := process.Terminate(23); err != nil {
		t.Fatalf("terminate exact retained AppContainer process: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exitCode, err := process.Wait(ctx)
	if err != nil || exitCode != 23 {
		t.Fatalf("terminated retained process exit = (%d, %v), want (23, nil)", exitCode, err)
	}
}

func TestInstalledPackageProfileAccessFromSameUserProcess(t *testing.T) {
	packageFamilyName := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_PFN"))
	appUserModelID := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_AUMID"))
	if packageFamilyName == "" || appUserModelID == "" {
		t.Skip("register the synthetic AppContainer package with scripts/test-windows-isolation-package.ps1")
	}

	packageSID, err := deriveAppContainerSID(packageFamilyName)
	if err != nil {
		t.Fatalf("derive AppContainer SID for installed package %q: %v", packageFamilyName, err)
	}
	packageData, err := appContainerFolderPath(packageSID.String())
	if err != nil {
		t.Fatalf("resolve installed package data path: %v", err)
	}
	resultPath := filepath.Join(packageData, "Temp", fmt.Sprintf("bhg-profile-state-%d-%d.txt", os.Getpid(), time.Now().UnixNano()))
	profilePath := filepath.Join(packageData, "bhg-appcontainer-profile-probe.txt")
	releasePath := resultPath + ".release"
	t.Cleanup(func() {
		_ = os.WriteFile(releasePath, []byte("release"), 0o600)
		_ = os.Remove(releasePath)
		_ = os.Remove(resultPath)
	})

	pipe, err := NewPackagePipe(packageSID.String())
	if err != nil {
		t.Fatalf("create package-restricted endpoint for %q: %v", packageFamilyName, err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close package endpoint: %v", err)
		}
	})

	process, err := LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), resultPath, "profile-state-probe"})
	if err != nil {
		t.Fatalf("activate installed AppContainer package %q for profile-data probe: %v", packageFamilyName, err)
	}
	t.Cleanup(func() {
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := process.Wait(waitCtx); err != nil {
			t.Errorf("wait for package profile-data probe: %v", err)
		}
		if err := process.Close(); err != nil {
			t.Errorf("close package profile-data probe process: %v", err)
		}
	})
	waitForProbeResult(t, resultPath, "profile-state-ready", 15*time.Second)

	_, readErr := os.ReadFile(profilePath)
	writeErr := os.WriteFile(profilePath, []byte("BHG-SYNTHETIC-ATTACKER-MODIFICATION"), 0o600)
	if err := os.WriteFile(releasePath, []byte("release"), 0o600); err != nil {
		t.Fatalf("release package profile-data probe: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exitCode, waitErr := process.Wait(ctx)
	got, resultErr := os.ReadFile(resultPath)
	if waitErr != nil || resultErr != nil {
		t.Fatalf("profile-state probe process.Wait() = (%d, %v), result read error %v", exitCode, waitErr, resultErr)
	}
	readStatus := "denied"
	if readErr == nil {
		readStatus = "allowed"
	}
	writeStatus := "denied"
	if writeErr == nil {
		writeStatus = "allowed"
	}
	wantResult := "profile-state-cleaned"
	wantExitCode := uint32(0)
	if writeErr == nil {
		wantResult = "profile-state-changed-or-unreadable"
		wantExitCode = 11
	}
	if exitCode != wantExitCode || string(got) != wantResult {
		t.Fatalf("profile-state probe = exit %d, result %q, same-user read %s (%v), write %s (%v); want exit %d/result %q for observed peer write", exitCode, got, readStatus, readErr, writeStatus, writeErr, wantExitCode, wantResult)
	}
	t.Logf("raw AppContainer LOCALAPPDATA profile access from an unrelated same-user process: read=%s, write=%s; this is diagnostic evidence, not a P0 isolation qualification", readStatus, writeStatus)
	if _, err := os.Stat(profilePath); !os.IsNotExist(err) {
		t.Errorf("profile-state probe left %q behind; os.Stat() error = %v, want not-exist after probe cleanup", profilePath, err)
	}
}

func waitForProbeResult(t *testing.T, path, expected string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if got, err := os.ReadFile(path); err == nil && string(got) == expected {
			return
		}
		if time.Now().After(deadline) {
			got, err := os.ReadFile(path)
			t.Fatalf("packaged probe result at %q = %q, error %v; want %q before %s", path, got, err, expected, timeout)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

type testTokenIdentity struct {
	UserSID         string
	LogonSID        string
	AppContainerSID string
}

func tokenIdentityForProcess(t *testing.T, pid uint32) testTokenIdentity {
	t.Helper()
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		t.Fatalf("open process %d for token diagnostic: %v", pid, err)
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		t.Fatalf("open process %d token for diagnostic: %v", pid, err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatalf("read process %d token user: %v", pid, err)
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		t.Fatalf("read process %d token groups: %v", pid, err)
	}
	logonSID := ""
	for _, group := range groups.AllGroups() {
		if group.Attributes&windows.SE_GROUP_LOGON_ID == windows.SE_GROUP_LOGON_ID {
			logonSID = group.Sid.String()
			break
		}
	}
	packageSID, err := tokenAppContainerSID(token)
	if err != nil {
		packageSID = "none"
	}
	return testTokenIdentity{UserSID: user.User.Sid.String(), LogonSID: logonSID, AppContainerSID: packageSID}
}
