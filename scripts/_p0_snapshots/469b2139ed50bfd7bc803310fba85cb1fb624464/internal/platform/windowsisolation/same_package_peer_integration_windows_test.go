//go:build windows && windowsisolationintegration

package windowsisolation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestInstalledPackageRejectsUnlaunchedSamePackagePeer(t *testing.T) {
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
	resultPrefix := fmt.Sprintf("bhg-peer-result-%d-%d", os.Getpid(), time.Now().UnixNano())
	expectedResultPath := filepath.Join(temporaryData, resultPrefix+"-expected.txt")
	expectedReleasePath := expectedResultPath + ".release"
	peerResultPath := filepath.Join(temporaryData, resultPrefix+"-peer.txt")
	peerReleasePath := peerResultPath + ".release"
	t.Cleanup(func() {
		for _, path := range []string{expectedResultPath, expectedReleasePath, peerResultPath, peerReleasePath} {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Errorf("remove same-package probe result %q: %v", path, err)
			}
		}
	})

	pipe, err := NewPackagePipe(packageSID.String())
	if err != nil {
		t.Fatalf("create package-restricted adversarial IPC endpoint: %v", err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close adversarial package IPC endpoint: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	expected, err := LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), expectedResultPath, "connect-wait-ack"})
	if err != nil {
		t.Fatalf("activate expected AppContainer package process: %v", err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(expectedReleasePath, []byte("release"), 0o600); err != nil {
			t.Errorf("release expected package process: %v", err)
		}
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer waitCancel()
		if _, err := expected.Wait(waitCtx); err != nil {
			t.Errorf("wait for expected package process to exit: %v", err)
		}
		if err := expected.Close(); err != nil {
			t.Errorf("close expected package process binding: %v", err)
		}
	})
	waitForProbeResult(t, expectedResultPath, "waiting", 15*time.Second)

	peer, err := LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), peerResultPath, "connect-wait-no-response"})
	if err != nil {
		t.Fatalf("activate unlaunched same-package peer: %v", err)
	}
	if peer.PID() == expected.PID() {
		_ = peer.Close()
		t.Fatalf("overlapping package activation reused expected process PID %d", expected.PID())
	}
	t.Cleanup(func() {
		if err := os.WriteFile(peerReleasePath, []byte("release"), 0o600); err != nil {
			t.Errorf("release unlaunched same-package peer: %v", err)
		}
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer waitCancel()
		if _, err := peer.Wait(waitCtx); err != nil {
			t.Errorf("wait for same-package peer to exit: %v", err)
		}
		if err := peer.Close(); err != nil {
			t.Errorf("close same-package peer process binding: %v", err)
		}
	})
	waitForProbeResult(t, peerResultPath, "waiting", 15*time.Second)

	type acceptResult struct {
		pipe *VerifiedPipe
		err  error
	}
	acceptedResult := make(chan acceptResult, 1)
	go func() {
		accepted, err := pipe.Accept(ctx, expected)
		acceptedResult <- acceptResult{pipe: accepted, err: err}
	}()
	if err := os.WriteFile(peerReleasePath, []byte("release"), 0o600); err != nil {
		t.Fatalf("release same-package peer to attempt IPC: %v", err)
	}
	if exitCode, err := peer.Wait(ctx); err != nil || exitCode != 0 {
		t.Fatalf("same-package peer probe exit = (%d, %v), want (0, nil)", exitCode, err)
	}
	if got, err := os.ReadFile(peerResultPath); err != nil || string(got) != "connected-no-response" {
		t.Fatalf("same-package peer probe result = %q, error %v; want no response", got, err)
	}
	if err := os.WriteFile(expectedReleasePath, []byte("release"), 0o600); err != nil {
		t.Fatalf("release the broker-launched process after rejecting its same-package peer: %v", err)
	}
	var result acceptResult
	select {
	case result = <-acceptedResult:
	case <-ctx.Done():
		t.Fatalf("broker-launched process did not connect after the same-package peer was rejected: %v", ctx.Err())
	}
	if result.err != nil || result.pipe == nil {
		t.Fatalf("PackagePipe.Accept(broker PID %d after peer PID %d) = (%v, %v), want verified broker connection", expected.PID(), peer.PID(), result.pipe, result.err)
	}
	accepted := result.pipe
	t.Cleanup(func() {
		if err := accepted.Close(); err != nil {
			t.Errorf("close verified broker connection: %v", err)
		}
	})
	var message [64]byte
	var read uint32
	if err := windows.ReadFile(accepted.Handle(), message[:], &read, nil); err != nil {
		t.Fatalf("read broker-launched package message after peer rejection: %v", err)
	}
	if got, want := string(message[:read]), "BHG-PACKAGED-IPC-PROBE"; got != want {
		t.Fatalf("broker-launched package message = %q, want %q", got, want)
	}
	const acknowledgement = "BHG-PACKAGED-IPC-ACK"
	var written uint32
	if err := windows.WriteFile(accepted.Handle(), []byte(acknowledgement), &written, nil); err != nil {
		t.Fatalf("acknowledge verified broker-launched package probe: %v", err)
	}
	if written != uint32(len(acknowledgement)) {
		t.Fatalf("broker-launched package acknowledgement wrote %d bytes, want %d", written, len(acknowledgement))
	}
	if exitCode, err := expected.Wait(ctx); err != nil || exitCode != 0 {
		t.Fatalf("expected package process exit = (%d, %v), want (0, nil)", exitCode, err)
	}
	if got, err := os.ReadFile(expectedResultPath); err != nil || string(got) != "connected" {
		t.Fatalf("expected package process result = %q, error %v; want connected", got, err)
	}
}
