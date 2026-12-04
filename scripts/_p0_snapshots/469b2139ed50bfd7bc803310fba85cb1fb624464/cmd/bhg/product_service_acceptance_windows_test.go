//go:build windows && bhgproductacceptance

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/windowsisolation"
)

func TestInstalledProductServiceRejectsSamePackageUIPeer(t *testing.T) {
	if os.Getenv("BHG_RUN_PRODUCT_SERVICE_ACCEPTANCE") != "1" {
		t.Skip("set BHG_RUN_PRODUCT_SERVICE_ACCEPTANCE=1 after installing the disposable signed BHG package and starting its service")
	}
	packageFamily := strings.TrimSpace(os.Getenv("BHG_PRODUCT_ACCEPTANCE_PFN"))
	if packageFamily == "" {
		t.Fatal("BHG_PRODUCT_ACCEPTANCE_PFN is required for the installed product service peer test")
	}
	packageSID := strings.TrimSpace(os.Getenv("BHG_PRODUCT_ACCEPTANCE_APP_CONTAINER_SID"))
	if packageSID == "" {
		t.Fatal("BHG_PRODUCT_ACCEPTANCE_APP_CONTAINER_SID is required for the installed product service peer test")
	}

	profileFolder, err := windowsisolation.AppContainerProfileFolderPath(packageSID)
	if err != nil {
		t.Fatalf("resolve installed product package profile: %v", err)
	}
	temporaryFolder := filepath.Join(profileFolder, "Temp")
	if err := os.MkdirAll(temporaryFolder, 0o700); err != nil {
		t.Fatalf("prepare package-scoped synthetic probe folder: %v", err)
	}
	var unique [16]byte
	if _, err := rand.Read(unique[:]); err != nil {
		t.Fatalf("create package-peer report name: %v", err)
	}
	reportPath := filepath.Join(temporaryFolder, "bhg-service-peer-"+hex.EncodeToString(unique[:])+".txt")
	releasePath := reportPath + ".release"
	t.Cleanup(func() {
		if err := os.Remove(reportPath); err != nil && !os.IsNotExist(err) {
			t.Errorf("remove synthetic package-peer result: %v", err)
		}
		if err := os.Remove(releasePath); err != nil && !os.IsNotExist(err) {
			t.Errorf("remove synthetic package-peer release marker: %v", err)
		}
	})
	pipeName := `\\.\pipe\BHG-` + hex.EncodeToString(unique[:])
	process, err := windowsisolation.LaunchPackagedAppContainerWithSID(
		packageFamily,
		packageFamily+"!Host",
		[]string{pipeName, "--service-pipe-probe", reportPath, releasePath},
		packageSID,
	)
	if err != nil {
		t.Fatalf("launch same-package AppContainer peer: %v", err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(releasePath, []byte("release"), 0o600); err != nil {
			t.Errorf("release same-package AppContainer probe: %v", err)
		}
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := process.Wait(waitCtx); err != nil {
			_ = process.Terminate(1)
			t.Errorf("wait for same-package product service peer: %v", err)
		}
		if err := process.Close(); err != nil {
			t.Errorf("close same-package product service peer binding: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var result []byte
	var lastProbeResult string
	reportTicker := time.NewTicker(25 * time.Millisecond)
	defer reportTicker.Stop()
	for {
		var candidate []byte
		candidate, err = os.ReadFile(reportPath)
		if err == nil {
			lastProbeResult = strings.TrimSpace(string(candidate))
			if lastProbeResult == "access-denied" || lastProbeResult == "connected-no-response" {
				result = candidate
				break
			}
		} else if !os.IsNotExist(err) {
			t.Fatalf("read same-package product service peer result: %v", err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("same-package product service peer did not retain a complete denial report (last=%q): %v", lastProbeResult, ctx.Err())
		case <-reportTicker.C:
		}
	}
	if got := strings.TrimSpace(string(result)); got != "access-denied" && got != "connected-no-response" {
		t.Fatalf("same-package AppContainer peer result = %q, want access-denied or connection closed before HTTP handler", got)
	}
	if err := os.WriteFile(releasePath, []byte("release"), 0o600); err != nil {
		t.Fatalf("release same-package AppContainer probe: %v", err)
	}
	if exitCode, err := process.Wait(ctx); err != nil || exitCode != 0 {
		t.Fatalf("same-package product service peer exit = (%d, %v), want (0, nil)", exitCode, err)
	}
	t.Logf("installed package family=%s same-package AppContainer peer PID=%d result=%s", packageFamily, process.PID(), strings.TrimSpace(string(result)))
}
