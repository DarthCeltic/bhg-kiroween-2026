//go:build windows && bhgproductacceptance

package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigurePackagedUIAcceptanceDiagnosticsCapturesStartupErrors(t *testing.T) {
	cleanup, path, err := configurePackagedUIAcceptanceDiagnosticsAt(
		[]string{"--acceptance-report", "synthetic-report.json"},
		t.TempDir(),
		os.Getpid(),
	)
	if err != nil {
		t.Fatalf("configure acceptance diagnostics: %v", err)
	}
	cleaned := false
	t.Cleanup(func() {
		if !cleaned {
			cleanup()
		}
	})

	log.Print("synthetic packaged UI startup error")
	cleanup()
	cleaned = true

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read acceptance diagnostics: %v", err)
	}
	if !strings.Contains(string(content), "synthetic packaged UI startup error") {
		t.Fatalf("acceptance diagnostic log = %q, want startup error", content)
	}
}

func TestConfigurePackagedUIAcceptanceDiagnosticsIsDisabledForProductLaunch(t *testing.T) {
	cleanup, path, err := configurePackagedUIAcceptanceDiagnosticsAt(nil, t.TempDir(), os.Getpid())
	if err != nil {
		t.Fatalf("configure diagnostics for normal launch: %v", err)
	}
	cleanup()
	if path != "" {
		t.Fatalf("acceptance diagnostic path for a normal launch = %q, want empty", path)
	}
}

func TestWritePackagedUIAcceptanceFailureCreatesReportWithoutOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "failure.json")
	want := "synthetic broker startup failure"
	if err := writePackagedUIAcceptanceFailure(path, errors.New(want)); err != nil {
		t.Fatalf("write acceptance failure report: %v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read acceptance failure report: %v", err)
	}
	var report struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(content, &report); err != nil {
		t.Fatalf("decode acceptance failure report: %v", err)
	}
	if report.Error != want {
		t.Fatalf("acceptance failure report error = %q, want %q", report.Error, want)
	}

	if err := writePackagedUIAcceptanceFailure(path, errors.New("replacement must not win")); err == nil {
		t.Fatal("writePackagedUIAcceptanceFailure() overwrote an existing report")
	}
	contentAfter, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reread acceptance failure report: %v", err)
	}
	if string(contentAfter) != string(content) {
		t.Fatal("a second failure report changed the original report")
	}
}
