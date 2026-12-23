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

func TestP0PreflightReportsBlockersWithoutRunningOrChangingAcceptanceCases(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "fixtures", "p0-manifest.json")
	originalManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read candidate P0 manifest: %v", err)
	}
	var stdout, stderr bytes.Buffer
	err = runP0PreflightCommand([]string{"--suite", "p0", "--manifest", manifestPath}, &stdout, &stderr)
	if !errors.Is(err, errP0PreflightBlocked) {
		t.Fatalf("preflight error = %v, want blocked report; stderr=%s", err, stderr.String())
	}
	var report p0PreflightReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode P0 preflight report: %v; stdout=%s", err, stdout.String())
	}
	if report.Mode != "preflight_only" || report.Suite != "p0" || report.CaseCount != p0ExpectedCaseCount ||
		report.MappedTestsExecuted || report.ProviderCallsMade || report.ReadyForMappedTestExecution {
		t.Fatalf("preflight report mode/readiness/boundaries = %#v", report)
	}
	const adoptedHash = "9aaf183845c2adb636d2912867c3e7b81240a60c621528e5c63024a2dea54788"
	const publicSnapshotHash = "cf3034814be9203e3a356cada2ff4581858b2417d6da88c10a67fd6e93d07576"
	indexBytes, err := os.ReadFile(filepath.Join("..", "..", "docs", "evidence", "p0", "bhg-requirement-index-v0.6-2026-10-19.md"))
	if err != nil {
		t.Fatalf("read requirement index: %v", err)
	}
	indexDigest := sha256.Sum256(indexBytes)
	indexHash := hex.EncodeToString(indexDigest[:])
	if report.RequirementIndexVersion != "v0.6" || report.RequirementIndexSHA256 != adoptedHash {
		t.Fatalf("unexpected requirement-index adoption: %#v", report)
	}
	switch indexHash {
	case adoptedHash:
		if report.RequirementIndexStatus != "record_verified" || !report.RequirementIndexRecordVerified {
			t.Fatalf("adopted requirement index was not verified: %#v", report)
		}
	case publicSnapshotHash:
		// The sanitized public release does not contain the original adopted
		// bytes. Its historical adoption must remain unverified and blocked.
		if report.RequirementIndexStatus != "invalid" || report.RequirementIndexRecordVerified || report.ReadyForMappedTestExecution {
			t.Fatalf("sanitized requirement index was not blocked: %#v", report)
		}
	default:
		t.Fatalf("unexpected requirement-index digest %q", indexHash)
	}
	if !strings.Contains(report.ScopeNote, "approved P0 anchor") || !strings.Contains(report.ScopeNote, "cannot authenticate the author") || !strings.Contains(report.ScopeNote, "executes zero mapped tests") || !strings.Contains(report.ScopeNote, "does not change manifest statuses") {
		t.Fatalf("preflight scope note = %q, want explicit no-execution/no-mutation boundary", report.ScopeNote)
	}
	if report.Statuses["NOT_TESTED"] != p0ExpectedCaseCount || len(report.Cases) != p0ExpectedCaseCount {
		t.Fatalf("preflight case/status totals = %d/%#v, want 50/50 NOT_TESTED", len(report.Cases), report.Statuses)
	}
	if len(report.ManifestSHA256) != 64 || len(report.Build.BinarySHA256) != 64 || report.Build.GoVersion == "" ||
		report.Build.HostOS == "" || report.Build.HostArchitecture == "" {
		t.Fatalf("preflight omitted manifest/build identity: %#v", report)
	}
	for _, item := range report.Cases {
		if item.Ready || len(item.Blockers) == 0 {
			t.Errorf("case %s readiness = %#v, want explicit blockers", item.CaseID, item)
		}
	}
	if len(report.Blockers) == 0 {
		t.Fatal("global blockers omitted unresolved requirement mapping/oracle work")
	}
	afterManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("re-read candidate P0 manifest: %v", err)
	}
	if !bytes.Equal(originalManifest, afterManifest) {
		t.Fatal("preflight changed the candidate manifest")
	}
}

func TestP0PreflightRequiresAdoptedIndexFileHashAndDecisionRecord(t *testing.T) {
	tempRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(tempRoot, "go.mod"), []byte("module synthetic\n"), 0o600); err != nil {
		t.Fatalf("mark synthetic repository root: %v", err)
	}
	manifestPath := filepath.Join(tempRoot, "p0-manifest.json")
	manifest := readTestP0Manifest(t)
	indexBytes := []byte("# Adopted requirements v0.6\n### R-015 — semantic contract\n- **Status:** approved (core). **Provenance:** inherited-accepted. **P0:** yes.\n")
	indexPath := filepath.Join(filepath.Dir(manifestPath), "requirements.md")
	if err := os.WriteFile(indexPath, indexBytes, 0o600); err != nil {
		t.Fatalf("write synthetic requirement index: %v", err)
	}
	indexDigest := sha256.Sum256(indexBytes)
	indexHash := hex.EncodeToString(indexDigest[:])
	decisionPath := filepath.Join(filepath.Dir(manifestPath), "adoption.md")
	decision := "Owner adopted requirement index v0.6. SHA-256: " + indexHash + "\n"
	if err := os.WriteFile(decisionPath, []byte(decision), 0o600); err != nil {
		t.Fatalf("write synthetic adoption record: %v", err)
	}
	manifest.RequirementIndexAdoption = &p0RequirementIndexAdoption{
		Status: "ADOPTED", Version: "v0.6", Path: "requirements.md", SHA256: indexHash, DecisionPath: "adoption.md",
	}
	for index := range manifest.Cases {
		reference := "R-015"
		manifest.Cases[index].RequirementRef = &reference
		manifest.Cases[index].RequirementMapping = "ADOPTED: R-015"
		manifest.Cases[index].IndependentOracle = "Independent oracle: recompute the expected byte digest"
		manifest.Cases[index].AcceptanceTestPackage = "./cmd/bhg"
		manifest.Cases[index].AcceptanceTestName = fmt.Sprintf("TestP0SyntheticAcceptanceCase%02d", index+1)
	}
	writeTestP0Manifest(t, manifestPath, manifest)

	var stdout, stderr bytes.Buffer
	if err := runP0PreflightCommand([]string{"--suite", "p0", "--manifest", manifestPath}, &stdout, &stderr); err != nil {
		t.Fatalf("preflight with a locally verified synthetic adoption record = %v; stderr=%s; stdout=%s", err, stderr.String(), stdout.String())
	}
	var report p0PreflightReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode ready-shaped preflight report: %v", err)
	}
	if !report.RequirementIndexRecordVerified || !report.ReadyForMappedTestExecution || report.MappedTestsExecuted || report.ProviderCallsMade {
		t.Fatalf("preflight readiness/boundary = %#v", report)
	}

	manifest.Cases[0].RequirementMapping = "ADOPTED: R-014"
	writeTestP0Manifest(t, manifestPath, manifest)
	stdout.Reset()
	err := runP0PreflightCommand([]string{"--suite", "p0", "--manifest", manifestPath}, &stdout, &stderr)
	if !errors.Is(err, errP0PreflightBlocked) {
		t.Fatalf("mismatched row-mapping preflight error = %v, want blocked", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode mismatched row-mapping report: %v", err)
	}
	if report.Cases[0].Ready || !strings.Contains(strings.Join(report.Cases[0].Blockers, " "), "exact requirement references") {
		t.Fatalf("mismatched row mapping was not blocked: %#v", report.Cases[0])
	}

	if err := os.WriteFile(indexPath, append(indexBytes, []byte("tampered\n")...), 0o600); err != nil {
		t.Fatalf("change synthetic requirement index: %v", err)
	}
	manifest.Cases[0].RequirementMapping = "ADOPTED: R-015"
	writeTestP0Manifest(t, manifestPath, manifest)
	stdout.Reset()
	err = runP0PreflightCommand([]string{"--suite", "p0", "--manifest", manifestPath}, &stdout, &stderr)
	if !errors.Is(err, errP0PreflightBlocked) {
		t.Fatalf("tampered index preflight error = %v, want fail-closed blocked report", err)
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode tampered-index preflight report: %v", err)
	}
	if report.RequirementIndexRecordVerified || report.ReadyForMappedTestExecution || report.RequirementIndexStatus != "invalid" {
		t.Fatalf("tampered index was not blocked: %#v", report)
	}
}

func TestP0RequirementRefsRequireApprovedP0Anchors(t *testing.T) {
	index := `# Adopted synthetic requirements v0.6
### R-002 — single binary architecture
- **Status:** approved (architecture). **Provenance:** owner-decided. **P0:** yes.
### R-004 — phones deferred
- **Status:** approved (deferral). **Provenance:** owner-decided. **P0:** no.
### R-009b — invoice send
- **Status:** deferred (optional-send gate). **Provenance:** owner-decided. **P0:** no.
### R-015 — semantic contract
- **Status:** approved (core). **Provenance:** inherited-accepted. **P0:** yes.
### R-016 — authority lookup
- **Status:** proposed. **Provenance:** review-recommended. **P0:** yes.
### R-031 — competitor code intake
- **Status:** unresolved. **Provenance:** —. **P0:** yes.
### R-032 — erasure lifecycle
- **Status:** inherited-accepted core + proposed refinements. **Provenance:** inherited-accepted. **P0:** yes.
These are accepted in MASTER v1.4 and carried here with their original IDs. (status: ACCEPTED FOR PLANNING; implementation evidence pending).
### DC-01 — typed JSON
Typed JSON interpretation.
### DC-05 — household aggregates (deferred)
Deferred disclosure review.
`
	tests := []struct {
		name string
		refs string
		want bool
	}{
		{name: "approved P0 requirement", refs: "R-015", want: true},
		{name: "approved architecture requirement", refs: "R-002", want: true},
		{name: "accepted annex requirement", refs: "DC-01", want: true},
		{name: "approved but outside P0", refs: "R-004"},
		{name: "deferred requirement", refs: "R-009b"},
		{name: "proposed requirement", refs: "R-016"},
		{name: "unresolved requirement", refs: "R-031"},
		{name: "mixed accepted and proposed requirement", refs: "R-032"},
		{name: "deferred annex requirement", refs: "DC-05"},
		{name: "unknown requirement", refs: "R-099"},
		{name: "malformed reference", refs: "R-015, garbage"},
		{name: "mixed approved and proposed references", refs: "R-015 R-016"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := p0RequirementRefsApproved(test.refs, index); got != test.want {
				t.Fatalf("p0RequirementRefsApproved(%q) = %t, want %t", test.refs, got, test.want)
			}
		})
	}
}

func TestP0PreflightValidatesManifestShapeBeforeReporting(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "fixtures", "p0-manifest.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read candidate P0 manifest: %v", err)
	}
	var manifest p0CandidateManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode candidate P0 manifest: %v", err)
	}
	manifest.Cases[1].CaseID = manifest.Cases[0].CaseID
	if err := validateP0CandidateManifest(manifest); err == nil || !strings.Contains(err.Error(), "repeats case_id") {
		t.Fatalf("duplicate case id validation error = %v, want duplicate rejection", err)
	}

	manifest.Cases[1].CaseID = "P0-SOURCE-002"
	manifest.Counts[manifest.Cases[1].Category]++
	if err := validateP0CandidateManifest(manifest); err == nil || !strings.Contains(err.Error(), "category") {
		t.Fatalf("category count validation error = %v, want manifest count rejection", err)
	}
}

func TestWriteNewPreflightReportRefusesToOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing-report.json")
	existing := []byte("retained report\n")
	if err := os.WriteFile(path, existing, 0o600); err != nil {
		t.Fatalf("create existing report: %v", err)
	}
	if err := writeNewP0Report(path, []byte("replacement\n")); err == nil {
		t.Fatal("writeNewP0Report overwrote an existing report")
	}
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read existing report after refusal: %v", err)
	}
	if !bytes.Equal(actual, existing) {
		t.Fatalf("existing report changed to %q", actual)
	}
}

func TestP0AdoptionEvidencePathsCannotEscapeRepositoryRoot(t *testing.T) {
	root := t.TempDir()
	outside, err := os.CreateTemp(filepath.Dir(root), "outside-p0-index-*.md")
	if err != nil {
		t.Fatalf("create outside sentinel: %v", err)
	}
	outsidePath := outside.Name()
	if _, err := outside.WriteString("not an adopted index"); err != nil {
		_ = outside.Close()
		t.Fatalf("write outside sentinel: %v", err)
	}
	if err := outside.Close(); err != nil {
		t.Fatalf("close outside sentinel: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(outsidePath) })
	if _, err := p0PathWithinRepository(root, filepath.Join("..", filepath.Base(outsidePath))); err == nil {
		t.Fatal("P0 adoption evidence path escaped the repository root")
	}
}

func TestReadP0BoundedFileRejectsOversizeInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large-manifest.json")
	if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
		t.Fatalf("write oversized input fixture: %v", err)
	}
	if _, err := readP0BoundedFile(path, 4); err == nil {
		t.Fatal("readP0BoundedFile accepted content larger than its limit")
	}
}

func readTestP0Manifest(t *testing.T) p0CandidateManifest {
	t.Helper()
	manifestBytes, err := os.ReadFile(filepath.Join("..", "..", "fixtures", "p0-manifest.json"))
	if err != nil {
		t.Fatalf("read candidate P0 manifest: %v", err)
	}
	var manifest p0CandidateManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode candidate P0 manifest: %v", err)
	}
	return manifest
}

func writeTestP0Manifest(t *testing.T, path string, manifest p0CandidateManifest) {
	t.Helper()
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("encode synthetic P0 manifest: %v", err)
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("write synthetic P0 manifest: %v", err)
	}
}
