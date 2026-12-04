package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/strictjson"
)

const p0ExpectedCaseCount = 50

var errP0PreflightBlocked = errors.New("P0 mapped-test preflight is blocked")

type p0CandidateManifest struct {
	ManifestVersion          string                      `json:"manifest_version"`
	Status                   string                      `json:"status"`
	Source                   string                      `json:"source,omitempty"`
	Note                     string                      `json:"note,omitempty"`
	RequirementIndexAdoption *p0RequirementIndexAdoption `json:"requirement_index_adoption,omitempty"`
	Counts                   map[string]int              `json:"counts"`
	Cases                    []p0CandidateCase           `json:"cases"`
}

type p0RequirementIndexAdoption struct {
	Status       string `json:"status"`
	Version      string `json:"version"`
	Path         string `json:"path"`
	SHA256       string `json:"sha256"`
	DecisionPath string `json:"decision_path"`
}

type p0CandidateCase struct {
	CaseID                string  `json:"case_id"`
	Category              string  `json:"category"`
	Requirement           string  `json:"requirement"`
	RequirementRef        *string `json:"requirement_ref"`
	RequirementMapping    string  `json:"requirement_mapping"`
	Fixture               string  `json:"fixture"`
	FaultInjected         string  `json:"fault_injected"`
	ExpectedBehavior      string  `json:"expected_behavior"`
	ForbiddenFailure      string  `json:"forbidden_failure"`
	IndependentOracle     string  `json:"independent_oracle"`
	AcceptanceTestPackage string  `json:"acceptance_test_package,omitempty"`
	AcceptanceTestName    string  `json:"acceptance_test_name,omitempty"`
	Status                string  `json:"status"`
	BuildHash             *string `json:"build_hash"`
}

type p0PreflightBuild struct {
	GoVersion        string `json:"go_version"`
	SourceRevision   string `json:"source_revision,omitempty"`
	SourceDirty      string `json:"source_dirty,omitempty"`
	BinarySHA256     string `json:"binary_sha256"`
	HostOS           string `json:"host_os"`
	HostArchitecture string `json:"host_architecture"`
	HostCPUs         int    `json:"host_cpu_count"`
}

type p0PreflightCase struct {
	CaseID   string   `json:"case_id"`
	Status   string   `json:"manifest_status"`
	Ready    bool     `json:"ready_for_mapped_test_execution"`
	Blockers []string `json:"blockers,omitempty"`
}

type p0PreflightReport struct {
	SchemaVersion                  string            `json:"schema_version"`
	Mode                           string            `json:"mode"`
	Suite                          string            `json:"suite"`
	GeneratedAt                    time.Time         `json:"generated_at"`
	ScopeNote                      string            `json:"scope_note"`
	ManifestVersion                string            `json:"manifest_version"`
	ManifestSHA256                 string            `json:"manifest_sha256"`
	ManifestStatus                 string            `json:"manifest_status"`
	RequirementIndexStatus         string            `json:"requirement_index_status"`
	RequirementIndexVersion        string            `json:"requirement_index_version,omitempty"`
	RequirementIndexSHA256         string            `json:"requirement_index_sha256,omitempty"`
	RequirementIndexRecordVerified bool              `json:"requirement_index_record_verified"`
	Build                          p0PreflightBuild  `json:"build"`
	CaseCount                      int               `json:"case_count"`
	Statuses                       map[string]int    `json:"manifest_statuses"`
	ReadyForMappedTestExecution    bool              `json:"ready_for_mapped_test_execution"`
	MappedTestsExecuted            bool              `json:"mapped_tests_executed"`
	ProviderCallsMade              bool              `json:"provider_calls_made"`
	Blockers                       []string          `json:"blockers"`
	Cases                          []p0PreflightCase `json:"cases"`
}

func runP0PreflightCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("preflight", flag.ContinueOnError)
	flags.SetOutput(stderr)
	suite := flags.String("suite", "", "candidate suite to inspect; currently p0")
	manifestPath := flags.String("manifest", filepath.Join("fixtures", "p0-manifest.json"), "candidate P0 manifest path")
	outputPath := flags.String("output", "", "optional JSON report path; defaults to stdout")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(flags.Args(), " "))
	}
	if *suite != "p0" {
		return errors.New("specify --suite p0")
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
	indexAdoption := inspectP0RequirementIndexAdoption(manifest.RequirementIndexAdoption, *manifestPath)
	build, err := readP0PreflightBuild()
	if err != nil {
		return err
	}

	manifestDigest := sha256.Sum256(manifestBytes)
	report := p0PreflightReport{
		SchemaVersion:                  "bhg.p0-preflight.v2",
		Mode:                           "preflight_only",
		Suite:                          "p0",
		GeneratedAt:                    time.Now().UTC(),
		ScopeNote:                      "This command checks recorded preconditions only, including whether each reference is an approved P0 anchor in the adopted index; it cannot authenticate the author of a local decision record, judge mapping/oracle quality, or review mapped test code. It executes zero mapped tests, performs no provider calls, and does not change manifest statuses.",
		ManifestVersion:                manifest.ManifestVersion,
		ManifestSHA256:                 hex.EncodeToString(manifestDigest[:]),
		ManifestStatus:                 manifest.Status,
		RequirementIndexStatus:         indexAdoption.Status,
		RequirementIndexRecordVerified: indexAdoption.Verified,
		Build:                          build,
		CaseCount:                      len(manifest.Cases),
		Statuses:                       make(map[string]int),
		ReadyForMappedTestExecution:    true,
		MappedTestsExecuted:            false,
		ProviderCallsMade:              false,
		Cases:                          make([]p0PreflightCase, 0, len(manifest.Cases)),
	}
	if manifest.RequirementIndexAdoption != nil {
		report.RequirementIndexVersion = manifest.RequirementIndexAdoption.Version
		report.RequirementIndexSHA256 = manifest.RequirementIndexAdoption.SHA256
	}
	if !indexAdoption.Verified {
		report.ReadyForMappedTestExecution = false
		report.Blockers = append(report.Blockers, indexAdoption.Blocker)
	}

	testMappingCounts := p0AcceptanceTestMappingCounts(manifest.Cases)
	for _, candidate := range manifest.Cases {
		entry := p0PreflightCase{CaseID: candidate.CaseID, Status: candidate.Status, Ready: true}
		report.Statuses[candidate.Status]++
		if !indexAdoption.Verified {
			entry.Blockers = append(entry.Blockers, "hash-bound local owner-adoption record is not verified")
		}
		if candidate.RequirementRef == nil || strings.TrimSpace(*candidate.RequirementRef) == "" {
			entry.Blockers = append(entry.Blockers, "requirement reference is unset")
		}
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(candidate.RequirementMapping)), "OPEN:") {
			entry.Blockers = append(entry.Blockers, "row-level requirement mapping is open")
		} else if !p0RequirementMappingMatches(candidate.RequirementMapping, candidate.RequirementRef) {
			entry.Blockers = append(entry.Blockers, "row-level mapping is not marked adopted with the exact requirement references")
		}
		if strings.TrimSpace(candidate.IndependentOracle) == "" || strings.Contains(strings.ToLower(candidate.IndependentOracle), "planned oracle") {
			entry.Blockers = append(entry.Blockers, "independent oracle is not specified")
		}
		if mappingErr := validateP0AcceptanceTestMapping(candidate.AcceptanceTestPackage, candidate.AcceptanceTestName); mappingErr != nil {
			entry.Blockers = append(entry.Blockers, mappingErr.Error())
		} else if testMappingCounts[p0AcceptanceTestKey(candidate.AcceptanceTestPackage, candidate.AcceptanceTestName)] > 1 {
			entry.Blockers = append(entry.Blockers, "acceptance test mapping is reused by another case")
		}
		if indexAdoption.Verified && candidate.RequirementRef != nil && strings.TrimSpace(*candidate.RequirementRef) != "" &&
			!p0RequirementRefsApproved(*candidate.RequirementRef, indexAdoption.Content) {
			entry.Blockers = append(entry.Blockers, "requirement reference is not an approved P0 anchor in the adopted index")
		}
		entry.Ready = len(entry.Blockers) == 0
		if !entry.Ready {
			report.ReadyForMappedTestExecution = false
		}
		report.Cases = append(report.Cases, entry)
	}
	if !report.ReadyForMappedTestExecution {
		blockedCases := 0
		for _, item := range report.Cases {
			if !item.Ready {
				blockedCases++
			}
		}
		report.Blockers = append(report.Blockers, fmt.Sprintf("%d of %d cases lack verified adopted mappings and/or independent oracles", blockedCases, len(report.Cases)))
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode P0 preflight report: %w", err)
	}
	encoded = append(encoded, '\n')
	if *outputPath == "" {
		if _, err := stdout.Write(encoded); err != nil {
			return fmt.Errorf("write P0 preflight report: %w", err)
		}
	} else if err := writeNewP0Report(*outputPath, encoded); err != nil {
		return err
	}
	if !report.ReadyForMappedTestExecution {
		return errP0PreflightBlocked
	}
	return nil
}

func validateP0CandidateManifest(manifest p0CandidateManifest) error {
	if strings.TrimSpace(manifest.ManifestVersion) == "" || strings.TrimSpace(manifest.Status) == "" {
		return errors.New("P0 manifest must declare manifest_version and status")
	}
	if len(manifest.Cases) != p0ExpectedCaseCount {
		return fmt.Errorf("P0 manifest has %d cases; want %d candidate cases", len(manifest.Cases), p0ExpectedCaseCount)
	}
	if len(manifest.Counts) == 0 {
		return errors.New("P0 manifest has no declared category counts")
	}
	declaredTotal := 0
	for category, count := range manifest.Counts {
		if strings.TrimSpace(category) == "" || count < 0 || count > p0ExpectedCaseCount {
			return errors.New("P0 manifest has an invalid category count")
		}
		if declaredTotal > p0ExpectedCaseCount-count {
			return fmt.Errorf("P0 manifest category counts exceed %d candidate cases", p0ExpectedCaseCount)
		}
		declaredTotal += count
	}
	if declaredTotal != len(manifest.Cases) {
		return fmt.Errorf("P0 manifest declares %d cases across categories, but contains %d", declaredTotal, len(manifest.Cases))
	}

	ids := make(map[string]struct{}, len(manifest.Cases))
	observedCounts := make(map[string]int, len(manifest.Counts))
	for index, candidate := range manifest.Cases {
		if strings.TrimSpace(candidate.CaseID) == "" {
			return fmt.Errorf("P0 case %d has no case_id", index+1)
		}
		caseID := strings.ToUpper(strings.TrimSpace(candidate.CaseID))
		if _, exists := ids[caseID]; exists {
			return fmt.Errorf("P0 manifest repeats case_id %q", candidate.CaseID)
		}
		ids[caseID] = struct{}{}
		if strings.TrimSpace(candidate.Category) == "" || strings.TrimSpace(candidate.Requirement) == "" ||
			strings.TrimSpace(candidate.RequirementMapping) == "" || strings.TrimSpace(candidate.Fixture) == "" ||
			strings.TrimSpace(candidate.ExpectedBehavior) == "" || strings.TrimSpace(candidate.ForbiddenFailure) == "" ||
			strings.TrimSpace(candidate.IndependentOracle) == "" || strings.TrimSpace(candidate.Status) == "" {
			return fmt.Errorf("P0 case %q is missing a required manifest field", candidate.CaseID)
		}
		switch candidate.Status {
		case "NOT_TESTED", "PASS", "FAIL", "BLOCKED":
		default:
			return fmt.Errorf("P0 case %q has unsupported status %q", candidate.CaseID, candidate.Status)
		}
		if _, exists := manifest.Counts[candidate.Category]; !exists {
			return fmt.Errorf("P0 case %q uses undeclared category %q", candidate.CaseID, candidate.Category)
		}
		observedCounts[candidate.Category]++
	}
	for category, declared := range manifest.Counts {
		if observed := observedCounts[category]; observed != declared {
			return fmt.Errorf("P0 category %q declares %d cases but contains %d", category, declared, observed)
		}
	}
	return nil
}

type p0RequirementIndexResult struct {
	Status   string
	Version  string
	SHA256   string
	Content  string
	Verified bool
	Blocker  string
}

func inspectP0RequirementIndexAdoption(adoption *p0RequirementIndexAdoption, manifestPath string) p0RequirementIndexResult {
	result := p0RequirementIndexResult{Status: "not_recorded", Blocker: "hash-bound local owner-adoption record is not present"}
	if adoption == nil {
		return result
	}
	result.Status = strings.ToLower(strings.TrimSpace(adoption.Status))
	result.Version = strings.TrimSpace(adoption.Version)
	result.SHA256 = strings.ToLower(strings.TrimSpace(adoption.SHA256))
	if !strings.EqualFold(strings.TrimSpace(adoption.Status), "ADOPTED") {
		result.Blocker = "candidate requirement index remains unadopted"
		return result
	}
	if result.Version == "" || adoption.Path == "" || len(result.SHA256) != sha256.Size*2 || adoption.DecisionPath == "" {
		result.Status = "invalid"
		result.Blocker = "requirement-index adoption record is incomplete"
		return result
	}
	declaredHash, err := hex.DecodeString(result.SHA256)
	if err != nil || len(declaredHash) != sha256.Size {
		result.Status = "invalid"
		result.Blocker = "requirement-index adoption record has an invalid SHA-256"
		return result
	}
	root := p0RepositoryRoot(manifestPath)
	indexPath, err := p0PathWithinRepository(root, adoption.Path)
	if err != nil {
		result.Status = "invalid"
		result.Blocker = "adopted requirement index path is unavailable inside the repository"
		return result
	}
	indexBytes, err := readP0BoundedFile(indexPath, 5<<20)
	if err != nil {
		result.Status = "invalid"
		result.Blocker = "adopted requirement index cannot be read within the size limit"
		return result
	}
	actualHash := sha256.Sum256(indexBytes)
	if !strings.EqualFold(hex.EncodeToString(actualHash[:]), result.SHA256) {
		result.Status = "invalid"
		result.Blocker = "adopted requirement index SHA-256 does not match its recorded hash"
		return result
	}
	result.Content = string(indexBytes)
	if !strings.Contains(strings.ToLower(result.Content), strings.ToLower(result.Version)) {
		result.Status = "invalid"
		result.Blocker = "adopted requirement index does not contain its recorded version"
		return result
	}
	decisionPath, err := p0PathWithinRepository(root, adoption.DecisionPath)
	if err != nil {
		result.Status = "invalid"
		result.Blocker = "requirement-index adoption decision is unavailable inside the repository"
		return result
	}
	decisionBytes, err := readP0BoundedFile(decisionPath, 5<<20)
	if err != nil {
		result.Status = "invalid"
		result.Blocker = "requirement-index adoption decision cannot be read within the size limit"
		return result
	}
	decision := strings.ToLower(string(decisionBytes))
	if !strings.Contains(decision, "adopted") || !strings.Contains(decision, strings.ToLower(result.Version)) || !strings.Contains(decision, result.SHA256) {
		result.Status = "invalid"
		result.Blocker = "requirement-index decision does not record adoption of this version and hash"
		return result
	}
	result.Status = "record_verified"
	result.Verified = true
	result.Blocker = ""
	return result
}

func p0RepositoryRoot(manifestPath string) string {
	absolute, err := filepath.Abs(manifestPath)
	if err != nil {
		return filepath.Dir(manifestPath)
	}
	for directory := filepath.Dir(absolute); ; directory = filepath.Dir(directory) {
		if info, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil && !info.IsDir() {
			if resolved, err := filepath.EvalSymlinks(directory); err == nil {
				return resolved
			}
			return directory
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return filepath.Dir(absolute)
		}
	}
}

func p0PathWithinRepository(root, relativePath string) (string, error) {
	if filepath.IsAbs(relativePath) || strings.TrimSpace(relativePath) == "" {
		return "", errors.New("path must be repository-relative")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	candidate, err := filepath.Abs(filepath.Join(root, relativePath))
	if err != nil {
		return "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	resolvedCandidate, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(resolvedRoot, resolvedCandidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("path resolves outside repository")
	}
	return resolvedCandidate, nil
}

func p0RelativeRepositoryPath(root, candidatePath string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	candidate, err := filepath.Abs(candidatePath)
	if err != nil {
		return "", err
	}
	candidate, err = filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, candidate)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("path resolves outside repository")
	}
	return relative, nil
}

func readP0BoundedFile(path string, maxBytes int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return nil, statErr
	}
	if info.Size() > maxBytes {
		_ = file.Close()
		return nil, fmt.Errorf("file exceeds %d-byte limit", maxBytes)
	}
	content, readErr := io.ReadAll(io.LimitReader(file, maxBytes+1))
	closeErr := file.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(content)) > maxBytes {
		return nil, fmt.Errorf("file exceeds %d-byte limit", maxBytes)
	}
	return content, nil
}

func p0RequirementRefsApproved(requirementRefs, indexContent string) bool {
	refs := splitP0RequirementRefs(requirementRefs)
	if len(refs) == 0 {
		return false
	}
	sections := p0RequirementSections(indexContent)
	for _, ref := range refs {
		if !p0RequirementReferencePattern.MatchString(ref) {
			return false
		}
		section, exists := sections[strings.ToUpper(ref)]
		if !exists {
			return false
		}
		if strings.HasPrefix(strings.ToUpper(ref), "DC-") {
			if strings.Contains(strings.ToLower(section.heading), "(deferred)") || !p0AnnexIsAcceptedForPlanning(indexContent) {
				return false
			}
			continue
		}
		if !p0RequirementSectionIsApprovedP0(section.body) {
			return false
		}
	}
	return true
}

type p0RequirementSection struct {
	heading string
	body    string
}

var p0RequirementReferencePattern = regexp.MustCompile(`(?i)^(?:R-\d{3}[a-z]?|DC-\d{2})$`)
var p0RequirementStatusPattern = regexp.MustCompile(`(?im)^\s*-\s*\*\*Status:\*\*\s*([^\r\n]*)$`)
var p0RequirementP0Pattern = regexp.MustCompile(`(?i)\*\*P0:\*\*\s*([^.]*)`)
var p0AcceptedAnnexPattern = regexp.MustCompile(`(?i)status:\s*accepted for planning`)

func p0RequirementSections(indexContent string) map[string]p0RequirementSection {
	sections := make(map[string]p0RequirementSection)
	var currentID string
	var currentHeading strings.Builder
	var currentBody strings.Builder
	flush := func() {
		if currentID != "" {
			sections[currentID] = p0RequirementSection{heading: currentHeading.String(), body: currentBody.String()}
		}
	}
	for _, line := range strings.Split(indexContent, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "### ") {
			flush()
			currentID = ""
			currentHeading.Reset()
			currentBody.Reset()
			fields := strings.Fields(strings.TrimPrefix(trimmed, "### "))
			if len(fields) == 0 {
				continue
			}
			candidateID := strings.ToUpper(fields[0])
			if p0RequirementReferencePattern.MatchString(candidateID) {
				currentID = candidateID
				currentHeading.WriteString(trimmed)
			}
			continue
		}
		if currentID != "" {
			currentBody.WriteString(line)
			currentBody.WriteByte('\n')
		}
	}
	flush()
	return sections
}

func p0RequirementSectionIsApprovedP0(section string) bool {
	statusLine := p0RequirementStatusPattern.FindStringSubmatch(section)
	if len(statusLine) != 2 {
		return false
	}
	status := strings.ToLower(strings.TrimSpace(strings.Split(statusLine[1], "**Provenance:**")[0]))
	if !strings.HasPrefix(status, "approved") || strings.Contains(status, "proposed") ||
		strings.Contains(status, "unresolved") || strings.Contains(status, "deferred") {
		return false
	}
	p0Field := p0RequirementP0Pattern.FindStringSubmatch(section)
	return len(p0Field) == 2 && strings.HasPrefix(strings.ToLower(strings.TrimSpace(p0Field[1])), "yes")
}

func p0AnnexIsAcceptedForPlanning(indexContent string) bool {
	return p0AcceptedAnnexPattern.MatchString(indexContent)
}

func p0RequirementMappingMatches(mapping string, requirementRefs *string) bool {
	if requirementRefs == nil {
		return false
	}
	const adoptedPrefix = "ADOPTED:"
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(mapping)), adoptedPrefix) {
		return false
	}
	separator := strings.Index(mapping, ":")
	if separator < 0 {
		return false
	}
	mappedRefs := splitP0RequirementRefs(mapping[separator+1:])
	wantRefs := splitP0RequirementRefs(*requirementRefs)
	if len(mappedRefs) == 0 || len(mappedRefs) != len(wantRefs) {
		return false
	}
	for index := range mappedRefs {
		if !strings.EqualFold(mappedRefs[index], wantRefs[index]) {
			return false
		}
	}
	return true
}

func splitP0RequirementRefs(value string) []string {
	fields := strings.FieldsFunc(value, func(character rune) bool {
		return character == ',' || character == ';' || character == ' ' || character == '\t' || character == '\r' || character == '\n'
	})
	refs := make([]string, 0, len(fields))
	for _, field := range fields {
		ref := strings.Trim(field, ".()[]")
		if ref != "" {
			refs = append(refs, ref)
		}
	}
	return refs
}

func readP0PreflightBuild() (p0PreflightBuild, error) {
	build := p0PreflightBuild{GoVersion: runtime.Version(), HostOS: runtime.GOOS, HostArchitecture: runtime.GOARCH, HostCPUs: runtime.NumCPU()}
	if info, ok := debug.ReadBuildInfo(); ok {
		build.GoVersion = info.GoVersion
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				build.SourceRevision = setting.Value
			case "vcs.modified":
				build.SourceDirty = setting.Value
			}
		}
	}
	executablePath, err := os.Executable()
	if err != nil {
		return p0PreflightBuild{}, fmt.Errorf("resolve preflight executable: %w", err)
	}
	executable, err := os.Open(executablePath)
	if err != nil {
		return p0PreflightBuild{}, fmt.Errorf("open preflight executable: %w", err)
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, executable)
	closeErr := executable.Close()
	if copyErr != nil {
		return p0PreflightBuild{}, fmt.Errorf("hash preflight executable: %w", copyErr)
	}
	if closeErr != nil {
		return p0PreflightBuild{}, fmt.Errorf("close preflight executable: %w", closeErr)
	}
	build.BinarySHA256 = hex.EncodeToString(hash.Sum(nil))
	return build, nil
}

func writeNewP0Report(path string, encoded []byte) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("P0 report path cannot be blank")
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("create P0 report directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create new P0 report without overwriting: %w", err)
	}
	_, writeErr := file.Write(encoded)
	closeErr := file.Close()
	if writeErr != nil {
		return fmt.Errorf("write P0 report: %w", writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close P0 report: %w", closeErr)
	}
	return nil
}
