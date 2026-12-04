//go:build windows && windowsisolationintegration

package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
)

func TestPackagedProductRuntimeServesAPIAfterExactProcessVerification(t *testing.T) {
	packageFamilyName := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_PFN"))
	appUserModelID := strings.TrimSpace(os.Getenv("BHG_ISOLATION_PROBE_AUMID"))
	if packageFamilyName == "" || appUserModelID == "" {
		t.Skip("register the synthetic AppContainer package with scripts/test-windows-isolation-package.ps1")
	}

	packageSID, err := windowsisolation.DeriveAppContainerSIDForPackageFamily(packageFamilyName)
	if err != nil {
		t.Fatalf("derive synthetic package SID: %v", err)
	}
	pipe, err := windowsisolation.NewPackagePipe(packageSID)
	if err != nil {
		t.Fatalf("create BHG package pipe: %v", err)
	}
	t.Cleanup(func() {
		if err := pipe.Close(); err != nil {
			t.Errorf("close BHG package pipe: %v", err)
		}
	})

	configRoot := t.TempDir()
	t.Setenv("APPDATA", configRoot)
	t.Setenv("XDG_CONFIG_HOME", configRoot)
	runtime, err := newWorkbenchRuntime(
		"127.0.0.1:8787",
		"http://127.0.0.1:5173",
		"http://127.0.0.1:5174",
		"http://localhost:8787",
	)
	if err != nil {
		t.Fatalf("create real BHG application runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := runtime.Close(); err != nil {
			t.Errorf("close BHG application runtime: %v", err)
		}
	})

	packageData, err := windowsisolation.AppContainerProfileFolderPath(packageSID)
	if err != nil {
		t.Fatalf("resolve synthetic package profile folder: %v", err)
	}
	packageData = filepath.Join(packageData, "Temp")
	if err := os.MkdirAll(packageData, 0o700); err != nil {
		t.Fatalf("prepare synthetic package result directory: %v", err)
	}
	runID := fmt.Sprintf("bhg-product-runtime-%d-%d", os.Getpid(), time.Now().UnixNano())
	expectedResult := filepath.Join(packageData, runID+"-expected.txt")
	peerResult := filepath.Join(packageData, runID+"-peer.txt")
	for _, path := range []string{expectedResult, expectedResult + ".release", peerResult, peerResult + ".release"} {
		path := path
		t.Cleanup(func() {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Errorf("remove synthetic probe result %q: %v", path, err)
			}
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	expected, err := windowsisolation.LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), expectedResult, "product-api-wait"})
	if err != nil {
		t.Fatalf("launch expected packaged BHG client: %v", err)
	}
	t.Cleanup(func() {
		_ = os.WriteFile(expectedResult+".release", []byte("release"), 0o600)
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer waitCancel()
		if _, err := expected.Wait(waitCtx); err != nil {
			t.Errorf("wait for expected packaged client: %v", err)
		}
		if err := expected.Close(); err != nil {
			t.Errorf("close expected packaged client: %v", err)
		}
	})
	waitForPackagedRuntimeResult(t, expectedResult, "waiting", 10*time.Second)

	peer, err := windowsisolation.LaunchPackagedAppContainer(packageFamilyName, appUserModelID, []string{pipe.Name(), peerResult, "connect-wait-no-response"})
	if err != nil {
		t.Fatalf("launch unbound same-package peer: %v", err)
	}
	if peer.PID() == expected.PID() {
		_ = peer.Close()
		t.Fatalf("overlapping package activation reused PID %d", expected.PID())
	}
	build := currentBuildIdentity()
	t.Logf(
		"source revision=%s modified=%s package family=%s AUMID=%s expected PID=%d same-package peer PID=%d",
		build.revision,
		build.modified,
		packageFamilyName,
		appUserModelID,
		expected.PID(),
		peer.PID(),
	)
	t.Cleanup(func() {
		_ = os.WriteFile(peerResult+".release", []byte("release"), 0o600)
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer waitCancel()
		if _, err := peer.Wait(waitCtx); err != nil {
			t.Errorf("wait for unbound package peer: %v", err)
		}
		if err := peer.Close(); err != nil {
			t.Errorf("close unbound package peer: %v", err)
		}
	})
	waitForPackagedRuntimeResult(t, peerResult, "waiting", 10*time.Second)

	server := &http.Server{
		Handler:           runtime.handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       5 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
	serveResult := make(chan error, 1)
	go func() {
		serveResult <- pipe.ServeHTTP(ctx, expected, server)
	}()

	if err := os.WriteFile(peerResult+".release", []byte("release"), 0o600); err != nil {
		t.Fatalf("release same-package peer to race the verified pipe: %v", err)
	}
	waitForPackagedRuntimeResult(t, peerResult, "connected-no-response", 10*time.Second)
	if exitCode, err := peer.Wait(ctx); err != nil || exitCode != 0 {
		t.Fatalf("unbound peer exit = (%d, %v), want (0, nil)", exitCode, err)
	}

	if err := os.WriteFile(expectedResult+".release", []byte("release"), 0o600); err != nil {
		t.Fatalf("release broker-bound package client: %v", err)
	}
	if exitCode, err := expected.Wait(ctx); err != nil || exitCode != 0 {
		result, readErr := os.ReadFile(expectedResult)
		t.Fatalf("broker-bound client exit = (%d, %v), want (0, nil); result=%q readErr=%v", exitCode, err, result, readErr)
	}
	waitForPackagedRuntimeResult(t, expectedResult, "product-api-ok", 5*time.Second)

	select {
	case err := <-serveResult:
		if err != nil {
			t.Fatalf("verified pipe serving the real BHG runtime: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("verified pipe did not finish after the product request: %v", ctx.Err())
	}
}

func waitForPackagedRuntimeResult(t *testing.T, path, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		got, err := os.ReadFile(path)
		if err == nil {
			result := string(got)
			if result == want {
				return
			}
			if result != "" && result != "waiting" {
				t.Fatalf("packaged runtime result = %q, want %q", result, want)
			}
		} else if !os.IsNotExist(err) {
			t.Fatalf("read packaged runtime result %q: %v", path, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("packaged runtime result %q did not become %q", path, want)
}
