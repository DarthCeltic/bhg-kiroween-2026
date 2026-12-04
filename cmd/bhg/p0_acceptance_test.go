package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestP0AcceptanceCommandBlocksBeforeExecutionAndRetainsReport(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "fixtures", "p0-manifest.json")
	originalManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read candidate P0 manifest: %v", err)
	}
	reportPath := filepath.Join(t.TempDir(), "blocked-report.json")
	var stdout, stderr bytes.Buffer
	err = runP0AcceptanceCommand([]string{"--suite", "p0", "--manifest", manifestPath, "--output", reportPath}, &stdout, &stderr)
	if !errors.Is(err, errP0PreflightBlocked) {
		t.Fatalf("runP0AcceptanceCommand(current candidate) error = %v, want preflight blocked", err)
	}
	var report p0AcceptanceReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode blocked P0 acceptance report: %v", err)
	}
	if report.SchemaVersion != p0AcceptanceSchemaVersion || report.Mode != "mapped_test_execution" || report.CaseCount != p0ExpectedCaseCount ||
		report.ReadyForMappedTests || report.AcceptanceEvaluation != "NOT_EVALUATED" || report.MappedTestsAttempted != 0 ||
		report.MappedTestResults != 0 || report.TestProcessesStarted != 0 || report.RunnerProviderCallsMade || report.ProviderWriteFlag != "false" {
		t.Fatalf("blocked P0 report boundaries = %#v", report)
	}
	if report.MappedTestStatuses["BLOCKED"] != p0ExpectedCaseCount || len(report.Cases) != p0ExpectedCaseCount || len(report.PreflightBlockers) == 0 {
		t.Fatalf("blocked P0 report counts/blockers = %d/%#v/%#v", len(report.Cases), report.MappedTestStatuses, report.PreflightBlockers)
	}
	for _, result := range report.Cases {
		if result.MappedTestStatus != "BLOCKED" || result.AcceptanceStatus != "NOT_EVALUATED" || result.TestProcessStarted ||
			result.TestAttempted || result.TestResultObserved || result.ManifestStatus != "NOT_TESTED" || len(result.Blockers) == 0 {
			t.Errorf("P0 case result = %#v, want blocked, unattempted, NOT_TESTED, and explained", result)
		}
	}
	retainedReport, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read retained blocked report: %v", err)
	}
	if !bytes.Equal(retainedReport, stdout.Bytes()) {
		t.Fatal("retained P0 report differs from stdout report")
	}
	afterManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("re-read candidate P0 manifest: %v", err)
	}
	if !bytes.Equal(afterManifest, originalManifest) {
		t.Fatal("blocked acceptance command changed the candidate manifest")
	}
}

func TestP0MappedTestRunnerDoesNotClaimAcceptanceFromPassingSyntheticTests(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module synthetic-p0\n\ngo 1.26.0\n"), 0o600); err != nil {
		t.Fatalf("write synthetic module file: %v", err)
	}
	indexBytes := []byte("# Adopted synthetic requirements v0.6\n### R-015 — semantic contract\n- **Status:** approved (core). **Provenance:** inherited-accepted. **P0:** yes.\n")
	if err := os.WriteFile(filepath.Join(root, "requirements.md"), indexBytes, 0o600); err != nil {
		t.Fatalf("write synthetic requirement index: %v", err)
	}
	indexDigest := sha256.Sum256(indexBytes)
	indexHash := hex.EncodeToString(indexDigest[:])
	decision := "Owner adopted v0.6. SHA-256: " + indexHash + "\n"
	if err := os.WriteFile(filepath.Join(root, "adoption.md"), []byte(decision), 0o600); err != nil {
		t.Fatalf("write synthetic adoption record: %v", err)
	}
	manifest := readTestP0Manifest(t)
	manifest.RequirementIndexAdoption = &p0RequirementIndexAdoption{
		Status: "ADOPTED", Version: "v0.6", Path: "requirements.md", SHA256: indexHash, DecisionPath: "adoption.md",
	}
	var testSource strings.Builder
	testSource.WriteString("package acceptance\n\nimport \"testing\"\n\n")
	for index := range manifest.Cases {
		reference := "R-015"
		manifest.Cases[index].RequirementRef = &reference
		manifest.Cases[index].RequirementMapping = "ADOPTED: R-015"
		manifest.Cases[index].IndependentOracle = "Independent oracle: compare the synthetic expected value directly"
		manifest.Cases[index].AcceptanceTestPackage = "./internal/acceptance"
		manifest.Cases[index].AcceptanceTestName = fmt.Sprintf("TestAcceptanceCase%03d", index+1)
		fmt.Fprintf(&testSource, "func %s(t *testing.T) {}\n", manifest.Cases[index].AcceptanceTestName)
	}
	packagePath := filepath.Join(root, "internal", "acceptance")
	if err := os.MkdirAll(packagePath, 0o755); err != nil {
		t.Fatalf("create synthetic acceptance package: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packagePath, "acceptance_test.go"), []byte(testSource.String()), 0o600); err != nil {
		t.Fatalf("write synthetic acceptance tests: %v", err)
	}
	manifestPath := filepath.Join(root, "p0-manifest.json")
	writeTestP0Manifest(t, manifestPath, manifest)
	originalManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read synthetic P0 manifest: %v", err)
	}
	reportPath := filepath.Join(root, "run.json")
	var stdout, stderr bytes.Buffer
	if err := runP0AcceptanceCommand([]string{"--suite", "p0", "--manifest", manifestPath, "--output", reportPath}, &stdout, &stderr); err != nil {
		t.Fatalf("runP0AcceptanceCommand(mapped synthetic tests) error = %v; stderr=%s", err, stderr.String())
	}
	var report p0AcceptanceReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode synthetic acceptance report: %v", err)
	}
	if !report.ReadyForMappedTests || report.AcceptanceEvaluation != "NOT_EVALUATED" || report.RunnerProviderCallsMade ||
		report.ProviderWriteFlag != "false" || report.TestProcessesStarted != 1 || report.MappedTestsAttempted != p0ExpectedCaseCount ||
		report.MappedTestResults != p0ExpectedCaseCount || report.MappedTestStatuses["PASS"] != p0ExpectedCaseCount {
		t.Fatalf("synthetic mapped-test outcome = %#v", report)
	}
	for _, result := range report.Cases {
		if result.MappedTestStatus != "PASS" || result.AcceptanceStatus != "NOT_EVALUATED" || !result.TestProcessStarted ||
			!result.TestAttempted || !result.TestResultObserved || result.ManifestStatus != "NOT_TESTED" ||
			len(result.TestBinarySHA256) != sha256.Size*2 || len(result.TestOutputSHA256) != sha256.Size*2 {
			t.Errorf("synthetic case result = %#v, want a passing mapped test while acceptance remains unevaluated", result)
		}
	}
	afterManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("re-read synthetic P0 manifest: %v", err)
	}
	if !bytes.Equal(afterManifest, originalManifest) {
		t.Fatal("mapped-test runner changed manifest statuses or build hashes")
	}
}

func TestValidateP0AcceptanceTestMappingRejectsUnsafeOrAmbiguousTargets(t *testing.T) {
	tests := []struct {
		name        string
		packagePath string
		testName    string
		wantError   bool
	}{
		{name: "valid internal package", packagePath: "./internal/evidence", testName: "TestImportPreservesBytes"},
		{name: "valid command package", packagePath: "./cmd/bhg", testName: "TestHealthHandler"},
		{name: "missing target", packagePath: "", testName: "", wantError: true},
		{name: "outside repository", packagePath: "../outside", testName: "TestRun", wantError: true},
		{name: "non-test function", packagePath: "./internal/evidence", testName: "runEvidence", wantError: true},
		{name: "subtest path", packagePath: "./internal/evidence", testName: "TestImport/subcase", wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateP0AcceptanceTestMapping(test.packagePath, test.testName)
			if (err != nil) != test.wantError {
				t.Fatalf("validateP0AcceptanceTestMapping(%q, %q) error = %v, wantError %t", test.packagePath, test.testName, err, test.wantError)
			}
		})
	}
}

func TestParseP0GoTestResultsKeepsTopLevelCases(t *testing.T) {
	output := []byte("--- PASS: TestAlpha (0.00s)\n--- PASS: TestAlpha/subcase (0.00s)\n--- FAIL: TestBeta (0.01s)\n--- SKIP: TestGamma (0.00s)\n")
	got := parseP0GoTestResults(output)
	want := map[string]string{"TestAlpha": "PASS", "TestBeta": "FAIL", "TestGamma": "SKIP"}
	if len(got) != len(want) {
		t.Fatalf("parseP0GoTestResults() = %#v, want %#v", got, want)
	}
	for name, status := range want {
		if got[name] != status {
			t.Errorf("parseP0GoTestResults()[%q] = %q, want %q", name, got[name], status)
		}
	}
}

func TestParseP0GoTestStartsKeepsTopLevelCases(t *testing.T) {
	output := []byte("=== RUN   TestAlpha\n=== RUN   TestAlpha/subcase\n=== RUN   TestBeta\n")
	got := parseP0GoTestStarts(output)
	if len(got) != 2 || !got["TestAlpha"] || !got["TestBeta"] || got["TestAlpha/subcase"] {
		t.Fatalf("parseP0GoTestStarts() = %#v, want top-level TestAlpha and TestBeta only", got)
	}
}

func TestP0AcceptanceEnvironmentStripsCredentialsAndPinsSafetyFlags(t *testing.T) {
	isolatedHome := filepath.Join(t.TempDir(), "isolated-home")
	environment := p0AcceptanceEnvironment([]string{
		"PAYPAL_CLIENT_SECRET=sandbox-secret",
		"BHG_PAYPAL_CLIENT_ID=sandbox-client",
		"AWS_SECRET_ACCESS_KEY=cloud-secret",
		"OPENAI_API_KEY=provider-secret",
		"AWS_SHARED_CREDENTIALS_FILE=C:\\Users\\owner\\.aws\\credentials",
		"HOME=C:\\Users\\owner",
		"USERPROFILE=C:\\Users\\owner",
		"bhg_acceptance_mode=0",
		"BHG_PROVIDER_WRITES_ENABLED=true",
		"GOFLAGS=-tags=owner-local",
		"GOPROXY=https://proxy.example.invalid",
		"SAFE_SETTING=kept",
	}, isolatedHome)
	values := make(map[string][]string, len(environment))
	for _, entry := range environment {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			values[strings.ToUpper(key)] = append(values[strings.ToUpper(key)], value)
		}
	}
	for _, key := range []string{"PAYPAL_CLIENT_SECRET", "BHG_PAYPAL_CLIENT_ID", "AWS_SECRET_ACCESS_KEY", "OPENAI_API_KEY", "AWS_SHARED_CREDENTIALS_FILE"} {
		if len(values[key]) != 0 {
			t.Errorf("credential %s reached the test subprocess: %q", key, values[key])
		}
	}
	if got := values["SAFE_SETTING"]; len(got) != 1 || got[0] != "kept" {
		t.Errorf("safe environment value = %q, want kept", got)
	}
	if got := values["BHG_ACCEPTANCE_MODE"]; len(got) != 1 || got[0] != "1" {
		t.Errorf("acceptance mode = %q, want exactly one forced value of 1", got)
	}
	if got := values["BHG_PROVIDER_WRITES_ENABLED"]; len(got) != 1 || got[0] != "false" {
		t.Errorf("provider write flag = %q, want exactly one forced value of false", got)
	}
	if got := values["GOPROXY"]; len(got) != 1 || got[0] != "off" {
		t.Errorf("Go module proxy = %q, want network fetching disabled", got)
	}
	if got := values["GOTOOLCHAIN"]; len(got) != 1 || got[0] != "local" {
		t.Errorf("Go toolchain = %q, want local toolchain only", got)
	}
	if got := values["HOME"]; len(got) != 1 || got[0] != isolatedHome {
		t.Errorf("HOME = %q, want isolated temporary directory", got)
	}
	if len(values["GOFLAGS"]) != 0 {
		t.Errorf("inherited GOFLAGS reached the child: %q", values["GOFLAGS"])
	}
}

func TestP0RelativeRepositoryPathAcceptsInsideAndRejectsOutside(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "fixtures", "p0.json")
	if err := os.MkdirAll(filepath.Dir(inside), 0o700); err != nil {
		t.Fatalf("create in-repository fixture directory: %v", err)
	}
	if err := os.WriteFile(inside, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write in-repository fixture: %v", err)
	}
	relative, err := p0RelativeRepositoryPath(root, inside)
	if err != nil || relative != filepath.Join("fixtures", "p0.json") {
		t.Fatalf("p0RelativeRepositoryPath(inside) = %q, %v", relative, err)
	}
	if _, err := p0PathWithinRepository(root, relative); err != nil {
		t.Fatalf("p0PathWithinRepository(inside) error = %v", err)
	}
	if _, err := p0RelativeRepositoryPath(root, filepath.Join(t.TempDir(), "outside.json")); err == nil {
		t.Fatal("p0RelativeRepositoryPath accepted a path outside the repository")
	}
}

func TestP0RelativeRepositoryPathCanonicalizesAliasesBeforeContainment(t *testing.T) {
	root := t.TempDir()
	manifestPath := filepath.Join(root, "p0-manifest.json")
	if err := os.WriteFile(manifestPath, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write manifest under canonical root: %v", err)
	}
	aliasParent := t.TempDir()
	rootAlias := filepath.Join(aliasParent, "root-alias")
	if err := os.Symlink(root, rootAlias); err != nil {
		t.Skipf("create root alias symlink: %v", err)
	}

	aliasedManifestPath := filepath.Join(rootAlias, "p0-manifest.json")
	relative, err := p0RelativeRepositoryPath(root, aliasedManifestPath)
	if err != nil || relative != "p0-manifest.json" {
		t.Fatalf("p0RelativeRepositoryPath(%q) = %q, %v; want canonical repository-relative path %q", aliasedManifestPath, relative, err, "p0-manifest.json")
	}
	if _, err := p0PathWithinRepository(root, relative); err != nil {
		t.Fatalf("p0PathWithinRepository(%q, %q) error = %v; want aliased in-repository manifest to be accepted", root, relative, err)
	}
}

func TestP0PreflightManifestSnapshotMustMatchRunnerInput(t *testing.T) {
	if err := validateP0PreflightManifestSnapshot(p0PreflightReport{ManifestSHA256: strings.Repeat("a", 64)}, strings.Repeat("a", 64)); err != nil {
		t.Fatalf("matching manifest snapshot error = %v", err)
	}
	if err := validateP0PreflightManifestSnapshot(p0PreflightReport{ManifestSHA256: strings.Repeat("b", 64)}, strings.Repeat("a", 64)); err == nil {
		t.Fatal("preflight accepted a different manifest digest")
	}
}

func TestP0AcceptancePackageDirectoryRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	linkedPath := filepath.Join(root, "internal", "linked")
	if err := os.MkdirAll(filepath.Dir(linkedPath), 0o700); err != nil {
		t.Fatalf("create package parent: %v", err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, linkedPath); err != nil {
		t.Skipf("directory symlink unavailable on this host: %v", err)
	}
	if _, err := p0AcceptancePackageDirectory(root, "./internal/linked"); err == nil {
		t.Fatal("mapped test package accepted a directory symlink escaping the repository")
	}
}
