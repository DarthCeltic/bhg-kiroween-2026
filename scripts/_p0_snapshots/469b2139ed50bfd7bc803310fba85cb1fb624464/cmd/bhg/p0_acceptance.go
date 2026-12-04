package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const (
	p0AcceptanceSchemaVersion  = "bhg.p0-mapped-test-run.v1"
	p0AcceptanceDefaultTimeout = 2 * time.Minute
	p0AcceptanceMaximumTimeout = 15 * time.Minute
)

var (
	errP0AcceptanceFailed      = errors.New("P0 mapped-test run has unresolved or failing tests")
	p0AcceptancePackagePattern = regexp.MustCompile(`^\./(?:cmd|internal)/[A-Za-z0-9_./-]+$`)
	p0AcceptanceTestPattern    = regexp.MustCompile(`^Test[A-Za-z0-9_]+$`)
	p0GoTestResultPattern      = regexp.MustCompile(`^--- (PASS|FAIL|SKIP): (Test[A-Za-z0-9_]+)(?: \(|$)`)
	p0GoTestStartPattern       = regexp.MustCompile(`^=== RUN\s+(Test[A-Za-z0-9_]+)$`)
)

type p0AcceptanceCaseResult struct {
	CaseID             string   `json:"case_id"`
	ManifestStatus     string   `json:"manifest_status"`
	AcceptanceStatus   string   `json:"acceptance_status"`
	MappedTestStatus   string   `json:"mapped_test_status"`
	TestPackage        string   `json:"test_package,omitempty"`
	TestName           string   `json:"test_name,omitempty"`
	TestProcessStarted bool     `json:"test_process_started"`
	TestAttempted      bool     `json:"test_attempted"`
	TestResultObserved bool     `json:"test_result_observed"`
	TestBinarySHA256   string   `json:"test_binary_sha256,omitempty"`
	TestOutputSHA256   string   `json:"test_output_sha256,omitempty"`
	Blockers           []string `json:"blockers,omitempty"`
	ExecutionErrorCode string   `json:"execution_error_code,omitempty"`
}

type p0AcceptanceReport struct {
	SchemaVersion           string                   `json:"schema_version"`
	Mode                    string                   `json:"mode"`
	Suite                   string                   `json:"suite"`
	GeneratedAt             time.Time                `json:"generated_at"`
	ScopeNote               string                   `json:"scope_note"`
	ManifestVersion         string                   `json:"manifest_version"`
	ManifestSHA256          string                   `json:"manifest_sha256"`
	RequirementIndexVersion string                   `json:"requirement_index_version,omitempty"`
	RequirementIndexSHA256  string                   `json:"requirement_index_sha256,omitempty"`
	Build                   p0PreflightBuild         `json:"build"`
	CaseCount               int                      `json:"case_count"`
	TestProcessesStarted    int                      `json:"test_processes_started"`
	MappedTestsAttempted    int                      `json:"mapped_tests_attempted"`
	MappedTestResults       int                      `json:"mapped_test_results_observed"`
	MappedTestStatuses      map[string]int           `json:"mapped_test_statuses"`
	ReadyForMappedTests     bool                     `json:"ready_for_mapped_tests"`
	AcceptanceEvaluation    string                   `json:"acceptance_evaluation"`
	RunnerProviderCallsMade bool                     `json:"runner_provider_calls_made"`
	ProviderWriteFlag       string                   `json:"provider_write_environment_flag"`
	PreflightBlockers       []string                 `json:"preflight_blockers"`
	Cases                   []p0AcceptanceCaseResult `json:"cases"`
}

type p0AcceptanceTestOutcome struct {
	Status           string
	ProcessStarted   bool
	Attempted        bool
	ResultObserved   bool
	OutputSHA256     string
	ExecutionErrCode string
}

func runP0AcceptanceCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	suite := flags.String("suite", "", "acceptance suite to run; currently p0")
	manifestPath := flags.String("manifest", filepath.Join("fixtures", "p0-manifest.json"), "candidate P0 manifest path")
	outputPath := flags.String("output", "", "required new JSON report path; existing files are never overwritten")
	timeoutValue := flags.Duration("timeout", p0AcceptanceDefaultTimeout, "maximum compile or test duration per package")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(flags.Args(), " "))
	}
	if *suite != "p0" {
		return errors.New("specify --suite p0")
	}
	if strings.TrimSpace(*outputPath) == "" {
		return errors.New("specify --output to retain the P0 acceptance report")
	}
	if *timeoutValue < time.Second || *timeoutValue > p0AcceptanceMaximumTimeout {
		return fmt.Errorf("timeout must be between 1s and %s", p0AcceptanceMaximumTimeout)
	}

	manifestBytes, err := readP0BoundedFile(*manifestPath, 5<<20)
	if err != nil {
		return fmt.Errorf("read P0 manifest: %w", err)
	}
	var manifest p0CandidateManifest
	if err := strictjson.Decode(manifestBytes, &manifest); err != nil {
		return fmt.Errorf("decode P0 manifest: %w", err)
	}
	if err := validateP0CandidateManifest(manifest); err != nil {
		return err
	}
	root := p0RepositoryRoot(*manifestPath)
	manifestRelativePath, err := p0RelativeRepositoryPath(root, *manifestPath)
	if err != nil {
		return fmt.Errorf("P0 manifest must be inside the repository: %w", err)
	}
	if _, err := p0PathWithinRepository(root, manifestRelativePath); err != nil {
		return fmt.Errorf("P0 manifest must be inside the repository: %w", err)
	}

	var preflightOutput bytes.Buffer
	preflightErr := runP0PreflightCommand([]string{"--suite", "p0", "--manifest", *manifestPath}, &preflightOutput, stderr)
	if preflightErr != nil && !errors.Is(preflightErr, errP0PreflightBlocked) {
		return fmt.Errorf("P0 acceptance preflight: %w", preflightErr)
	}
	var preflight p0PreflightReport
	if err := strictjson.Decode(preflightOutput.Bytes(), &preflight); err != nil {
		return fmt.Errorf("decode P0 acceptance preflight report: %w", err)
	}
	manifestDigest := sha256.Sum256(manifestBytes)
	manifestSHA256 := hex.EncodeToString(manifestDigest[:])
	if err := validateP0PreflightManifestSnapshot(preflight, manifestSHA256); err != nil {
		return err
	}
	build, err := readP0PreflightBuild()
	if err != nil {
		return err
	}
	report := p0AcceptanceReport{
		SchemaVersion:           p0AcceptanceSchemaVersion,
		Mode:                    "mapped_test_execution",
		Suite:                   "p0",
		GeneratedAt:             time.Now().UTC(),
		ScopeNote:               "Runs only unique top-level Go test names explicitly mapped in the candidate manifest after requirement-index, row-mapping, oracle-description, and test-mapping preflight succeeds. A mapped-test pass is not a P0 acceptance result: this runner does not evaluate oracle quality or expected-versus-observed behavior. Test statuses are parsed from local test-binary output and are not tamper-proof. The runner itself makes no provider call. Child environments strip common provider/cloud credentials and credential-path variables, isolate the test profile, disable Go module fetching, and set BHG_PROVIDER_WRITES_ENABLED=false. This is not an OS sandbox: mapped tests retain local user permissions; review the package, init/TestMain, and mapped test code first. Preflight does not verify that code review occurred. The runner never mutates manifest status or build hashes.",
		ManifestVersion:         manifest.ManifestVersion,
		ManifestSHA256:          manifestSHA256,
		RequirementIndexVersion: preflight.RequirementIndexVersion,
		RequirementIndexSHA256:  preflight.RequirementIndexSHA256,
		Build:                   build,
		CaseCount:               len(manifest.Cases),
		MappedTestStatuses:      make(map[string]int),
		ReadyForMappedTests:     preflight.ReadyForMappedTestExecution,
		AcceptanceEvaluation:    "NOT_EVALUATED",
		RunnerProviderCallsMade: false,
		ProviderWriteFlag:       "false",
		PreflightBlockers:       append([]string{}, preflight.Blockers...),
		Cases:                   make([]p0AcceptanceCaseResult, 0, len(manifest.Cases)),
	}
	preflightByID := make(map[string]p0PreflightCase, len(preflight.Cases))
	for _, item := range preflight.Cases {
		preflightByID[item.CaseID] = item
	}
	for _, candidate := range manifest.Cases {
		result := p0AcceptanceCaseResult{
			CaseID:           candidate.CaseID,
			ManifestStatus:   candidate.Status,
			AcceptanceStatus: "NOT_EVALUATED",
			MappedTestStatus: "BLOCKED",
			TestPackage:      candidate.AcceptanceTestPackage,
			TestName:         candidate.AcceptanceTestName,
		}
		if !preflight.ReadyForMappedTestExecution {
			if item, ok := preflightByID[candidate.CaseID]; ok {
				result.Blockers = append([]string{}, item.Blockers...)
			}
		}
		report.Cases = append(report.Cases, result)
	}
	if !preflight.ReadyForMappedTestExecution {
		countP0MappedTestStatuses(&report)
		if err := writeP0AcceptanceReport(*outputPath, &report, stdout); err != nil {
			return err
		}
		return errP0PreflightBlocked
	}

	packages, err := groupP0AcceptanceTests(manifest.Cases)
	if err != nil {
		return err
	}
	resultIndex := make(map[string]int, len(report.Cases))
	for index, result := range report.Cases {
		resultIndex[result.CaseID] = index
	}
	var firstPackageError error
	for _, testPackage := range packages {
		binarySHA256, outcomes, err := runP0AcceptancePackage(root, testPackage, *timeoutValue)
		if err != nil && firstPackageError == nil {
			firstPackageError = err
		}
		packageProcessStarted := false
		packageMappedFailure := false
		for _, candidate := range testPackage.Cases {
			index := resultIndex[candidate.CaseID]
			result := &report.Cases[index]
			result.TestBinarySHA256 = binarySHA256
			if outcome, ok := outcomes[candidate.AcceptanceTestName]; ok {
				result.MappedTestStatus = outcome.Status
				result.TestProcessStarted = outcome.ProcessStarted
				result.TestAttempted = outcome.Attempted
				result.TestResultObserved = outcome.ResultObserved
				result.TestOutputSHA256 = outcome.OutputSHA256
				result.ExecutionErrorCode = outcome.ExecutionErrCode
				packageProcessStarted = packageProcessStarted || outcome.ProcessStarted
				packageMappedFailure = packageMappedFailure || outcome.Status == "FAIL"
			} else {
				result.MappedTestStatus = "ERROR"
				result.ExecutionErrorCode = "test_result_not_observed"
			}
			if result.TestAttempted {
				report.MappedTestsAttempted++
			}
			if result.TestResultObserved {
				report.MappedTestResults++
			}
		}
		if packageProcessStarted {
			report.TestProcessesStarted++
		}
		if err != nil {
			for _, candidate := range testPackage.Cases {
				result := &report.Cases[resultIndex[candidate.CaseID]]
				if result.MappedTestStatus == "ERROR" && result.ExecutionErrorCode == "test_binary_build_failed" {
					continue
				}
				if result.MappedTestStatus == "PASS" && !packageMappedFailure {
					result.MappedTestStatus = "ERROR"
					result.ExecutionErrorCode = "test_process_failed"
				}
			}
		}
	}
	countP0MappedTestStatuses(&report)
	if err := writeP0AcceptanceReport(*outputPath, &report, stdout); err != nil {
		return err
	}
	if report.MappedTestStatuses["PASS"] != report.CaseCount {
		if firstPackageError != nil {
			return fmt.Errorf("%w: %v", errP0AcceptanceFailed, firstPackageError)
		}
		return errP0AcceptanceFailed
	}
	return nil
}

type p0AcceptancePackage struct {
	Path  string
	Cases []p0CandidateCase
}

func validateP0AcceptanceTestMapping(packagePath, testName string) error {
	if packagePath == "" || testName == "" {
		return errors.New("acceptance test package/name mapping is unset")
	}
	if err := validateP0AcceptancePackagePath(packagePath); err != nil {
		return err
	}
	if !p0AcceptanceTestPattern.MatchString(testName) {
		return errors.New("acceptance test name must be one top-level Go Test function")
	}
	return nil
}

func validateP0AcceptancePackagePath(packagePath string) error {
	if packagePath == "" {
		return errors.New("acceptance test package mapping is unset")
	}
	if !p0AcceptancePackagePattern.MatchString(packagePath) || strings.Contains(packagePath, "..") ||
		path.Clean(strings.TrimPrefix(packagePath, "./")) != strings.TrimPrefix(packagePath, "./") {
		return errors.New("acceptance test package must name a clean ./cmd or ./internal package")
	}
	return nil
}

func validateP0PreflightManifestSnapshot(preflight p0PreflightReport, manifestSHA256 string) error {
	if !strings.EqualFold(preflight.ManifestSHA256, manifestSHA256) {
		return errors.New("P0 manifest changed between acceptance-runner read and preflight; no mapped tests were run")
	}
	return nil
}

func p0AcceptancePackageDirectory(root, packagePath string) (string, error) {
	if err := validateP0AcceptancePackagePath(packagePath); err != nil {
		return "", err
	}
	packageRelativePath := filepath.FromSlash(strings.TrimPrefix(packagePath, "./"))
	packageDirectory, err := p0PathWithinRepository(root, packageRelativePath)
	if err != nil {
		return "", fmt.Errorf("mapped P0 test package is outside the repository: %w", err)
	}
	lexicalPackageDirectory, err := filepath.Abs(filepath.Join(root, packageRelativePath))
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Clean(lexicalPackageDirectory), filepath.Clean(packageDirectory)) {
		return "", errors.New("mapped P0 test package must not use a symlink or junction")
	}
	packageInfo, err := os.Stat(packageDirectory)
	if err != nil {
		return "", fmt.Errorf("mapped P0 test package directory is unavailable: %w", err)
	}
	if !packageInfo.IsDir() {
		return "", errors.New("mapped P0 test package path is not a directory")
	}
	return packageDirectory, nil
}

func p0AcceptanceTestKey(packagePath, testName string) string {
	return packagePath + "\x00" + testName
}

func p0AcceptanceTestMappingCounts(cases []p0CandidateCase) map[string]int {
	counts := make(map[string]int, len(cases))
	for _, candidate := range cases {
		if candidate.AcceptanceTestPackage == "" || candidate.AcceptanceTestName == "" {
			continue
		}
		counts[p0AcceptanceTestKey(candidate.AcceptanceTestPackage, candidate.AcceptanceTestName)]++
	}
	return counts
}

func groupP0AcceptanceTests(cases []p0CandidateCase) ([]p0AcceptancePackage, error) {
	byPackage := make(map[string][]p0CandidateCase)
	for _, candidate := range cases {
		if err := validateP0AcceptanceTestMapping(candidate.AcceptanceTestPackage, candidate.AcceptanceTestName); err != nil {
			return nil, fmt.Errorf("P0 case %q: %w", candidate.CaseID, err)
		}
		byPackage[candidate.AcceptanceTestPackage] = append(byPackage[candidate.AcceptanceTestPackage], candidate)
	}
	packagePaths := make([]string, 0, len(byPackage))
	for packagePath := range byPackage {
		packagePaths = append(packagePaths, packagePath)
	}
	sort.Strings(packagePaths)
	packages := make([]p0AcceptancePackage, 0, len(packagePaths))
	for _, packagePath := range packagePaths {
		packages = append(packages, p0AcceptancePackage{Path: packagePath, Cases: byPackage[packagePath]})
	}
	return packages, nil
}

func runP0AcceptancePackage(root string, testPackage p0AcceptancePackage, timeout time.Duration) (string, map[string]p0AcceptanceTestOutcome, error) {
	results := make(map[string]p0AcceptanceTestOutcome, len(testPackage.Cases))
	packageDirectory, err := p0AcceptancePackageDirectory(root, testPackage.Path)
	if err != nil {
		for _, candidate := range testPackage.Cases {
			results[candidate.AcceptanceTestName] = p0AcceptanceTestOutcome{Status: "ERROR", ExecutionErrCode: "test_package_path_invalid"}
		}
		return "", results, fmt.Errorf("mapped P0 test package %q is invalid: %w", testPackage.Path, err)
	}
	tempDir, err := os.MkdirTemp("", "bhg-p0-test-")
	if err != nil {
		return "", results, fmt.Errorf("create temporary test directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	binaryName := "p0-tests.test"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	binaryPath := filepath.Join(tempDir, binaryName)
	buildContext, cancelBuild := context.WithTimeout(context.Background(), timeout)
	defer cancelBuild()
	buildCommand := exec.CommandContext(buildContext, "go", "test", "-c", "-buildvcs=false", "-mod=readonly", "-o", binaryPath, testPackage.Path)
	buildCommand.Dir = root
	buildCommand.Env = p0AcceptanceEnvironment(os.Environ(), "")
	buildOutput, buildErr := buildCommand.CombinedOutput()
	if buildErr != nil {
		outputHash := sha256Hex(buildOutput)
		for _, candidate := range testPackage.Cases {
			results[candidate.AcceptanceTestName] = p0AcceptanceTestOutcome{
				Status:           "ERROR",
				OutputSHA256:     outputHash,
				ExecutionErrCode: p0AcceptanceCommandErrorCode(buildContext, "test_binary_build_failed"),
			}
		}
		return "", results, fmt.Errorf("compile mapped P0 test package %q", testPackage.Path)
	}
	binaryHash, err := hashP0AcceptanceFile(binaryPath)
	if err != nil {
		for _, candidate := range testPackage.Cases {
			results[candidate.AcceptanceTestName] = p0AcceptanceTestOutcome{Status: "ERROR", ExecutionErrCode: "test_binary_hash_failed"}
		}
		return "", results, fmt.Errorf("hash mapped P0 test package %q", testPackage.Path)
	}

	testNames := make([]string, 0, len(testPackage.Cases))
	for _, candidate := range testPackage.Cases {
		testNames = append(testNames, candidate.AcceptanceTestName)
	}
	sort.Strings(testNames)
	testPattern := "^" + strings.Join(testNames, "|") + "$"
	if len(testNames) > 1 {
		testPattern = "^(" + strings.Join(testNames, "|") + ")$"
	}
	runContext, cancelRun := context.WithTimeout(context.Background(), timeout)
	defer cancelRun()
	runCommand := exec.CommandContext(runContext, binaryPath, "-test.v", "-test.run", testPattern, "-test.timeout", timeout.String())
	runCommand.Dir = packageDirectory
	runCommand.Env = p0AcceptanceEnvironment(os.Environ(), tempDir)
	runOutput, runErr := runCommand.CombinedOutput()
	outputHash := sha256Hex(runOutput)
	parsed := parseP0GoTestResults(runOutput)
	started := parseP0GoTestStarts(runOutput)
	for _, candidate := range testPackage.Cases {
		status, ok := parsed[candidate.AcceptanceTestName]
		outcome := p0AcceptanceTestOutcome{
			OutputSHA256:   outputHash,
			ProcessStarted: runCommand.Process != nil,
			Attempted:      started[candidate.AcceptanceTestName],
			ResultObserved: ok && started[candidate.AcceptanceTestName],
		}
		if !ok || !started[candidate.AcceptanceTestName] {
			outcome.Status = "ERROR"
			fallback := "test_result_not_observed"
			if ok {
				fallback = "test_start_not_observed"
			}
			outcome.ExecutionErrCode = p0AcceptanceCommandErrorCode(runContext, fallback)
		} else {
			switch status {
			case "PASS":
				outcome.Status = "PASS"
			case "FAIL":
				outcome.Status = "FAIL"
			case "SKIP":
				outcome.Status = "SKIPPED"
			}
		}
		results[candidate.AcceptanceTestName] = outcome
	}
	if runErr != nil {
		return binaryHash, results, fmt.Errorf("run mapped P0 tests in package %q", testPackage.Path)
	}
	return binaryHash, results, nil
}

func parseP0GoTestResults(output []byte) map[string]string {
	results := make(map[string]string)
	for _, line := range strings.Split(string(output), "\n") {
		matches := p0GoTestResultPattern.FindStringSubmatch(strings.TrimSpace(line))
		if len(matches) == 3 {
			results[matches[2]] = matches[1]
		}
	}
	return results
}

func parseP0GoTestStarts(output []byte) map[string]bool {
	started := make(map[string]bool)
	for _, line := range strings.Split(string(output), "\n") {
		matches := p0GoTestStartPattern.FindStringSubmatch(strings.TrimSpace(line))
		if len(matches) == 2 {
			started[matches[1]] = true
		}
	}
	return started
}

func p0AcceptanceEnvironment(environment []string, isolatedHome string) []string {
	filtered := make([]string, 0, len(environment)+2)
	for _, entry := range environment {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upperKey := strings.ToUpper(key)
		if strings.HasPrefix(upperKey, "BHG_PAYPAL_") || strings.HasPrefix(upperKey, "PAYPAL_") ||
			upperKey == "BHG_ACCEPTANCE_MODE" || upperKey == "BHG_PROVIDER_WRITES_ENABLED" ||
			p0SensitiveEnvironmentKey(upperKey) || upperKey == "GOFLAGS" ||
			upperKey == "GOENV" || upperKey == "GOPROXY" || upperKey == "GOSUMDB" || upperKey == "GOTOOLCHAIN" {
			continue
		}
		if isolatedHome != "" && (upperKey == "HOME" || upperKey == "USERPROFILE" || upperKey == "APPDATA" || upperKey == "LOCALAPPDATA") {
			continue
		}
		filtered = append(filtered, entry)
	}
	filtered = append(filtered, "BHG_ACCEPTANCE_MODE=1", "BHG_PROVIDER_WRITES_ENABLED=false", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local")
	if isolatedHome != "" {
		filtered = append(filtered, "HOME="+isolatedHome, "USERPROFILE="+isolatedHome, "APPDATA="+isolatedHome, "LOCALAPPDATA="+isolatedHome)
	}
	return filtered
}

func p0SensitiveEnvironmentKey(key string) bool {
	for _, suffix := range []string{
		"_TOKEN", "_TOKEN_FILE", "_SECRET", "_PASSWORD", "_API_KEY", "_ACCESS_KEY", "_ACCESS_KEY_ID",
		"_PRIVATE_KEY", "_PRIVATE_KEY_FILE", "_CREDENTIALS", "_CREDENTIAL_FILE", "_CREDENTIALS_FILE",
		"_KEY_FILE", "_CERTIFICATE_PATH",
	} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	switch key {
	case "GOOGLE_APPLICATION_CREDENTIALS", "AWS_SHARED_CREDENTIALS_FILE", "AWS_CONFIG_FILE", "AZURE_CONFIG_DIR", "DOCKER_CONFIG", "KUBECONFIG", "SSH_AUTH_SOCK", "NETRC":
		return true
	default:
		return false
	}
}

func p0AcceptanceCommandErrorCode(ctx context.Context, fallback string) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "package_timeout"
	}
	return fallback
}

func hashP0AcceptanceFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, file)
	closeErr := file.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func sha256Hex(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func countP0MappedTestStatuses(report *p0AcceptanceReport) {
	report.MappedTestStatuses = make(map[string]int)
	for _, result := range report.Cases {
		report.MappedTestStatuses[result.MappedTestStatus]++
	}
}

func writeP0AcceptanceReport(path string, report *p0AcceptanceReport, stdout io.Writer) error {
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode P0 acceptance report: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := writeNewP0Report(path, encoded); err != nil {
		return err
	}
	if _, err := stdout.Write(encoded); err != nil {
		return fmt.Errorf("write P0 acceptance report: %w", err)
	}
	return nil
}
