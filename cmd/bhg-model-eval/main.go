package main

import (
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
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

type buildIdentity struct {
	GoVersion      string `json:"go_version"`
	SourceRevision string `json:"source_revision,omitempty"`
	SourceDirty    string `json:"source_dirty,omitempty"`
	BinarySHA256   string `json:"binary_sha256"`
}

type resourceMetrics = modelqual.ResourceMetrics

type modelRun struct {
	Evaluation modelqual.ModelReport `json:"evaluation"`
	Resources  resourceMetrics       `json:"resources"`
}

type report struct {
	SchemaVersion         string        `json:"schema_version"`
	StartedAt             time.Time     `json:"started_at"`
	FinishedAt            time.Time     `json:"finished_at"`
	Classification        string        `json:"classification"`
	EvaluationProtocol    string        `json:"evaluation_protocol"`
	AcceptancePolicy      string        `json:"acceptance_policy"`
	DatasetVersion        string        `json:"dataset_version"`
	DatasetSHA256         string        `json:"dataset_sha256"`
	Runtime               string        `json:"runtime"`
	RuntimeVersion        string        `json:"runtime_version,omitempty"`
	HostOS                string        `json:"host_os"`
	HostArchitecture      string        `json:"host_architecture"`
	HostCPUs              int           `json:"host_cpu_count"`
	Build                 buildIdentity `json:"build"`
	ProviderWritesEnabled bool          `json:"provider_writes_enabled"`
	AssertionsCreated     bool          `json:"assertions_created"`
	QualificationStatus   string        `json:"qualification_status"`
	Models                []modelRun    `json:"models"`
}

func main() {
	modelFilter := flag.String("model", "", "optional exact installed local Ollama tag; default evaluates every installed local model")
	iterations := flag.Int("iterations", 2, "warm full-corpus runs per synthetic case (1-10)")
	coldCycles := flag.Int("cold-cycles", 3, "paired cold-start/warm samples for the predeclared cases (1-10)")
	outputPath := flag.String("output", "", "optional JSON report path; defaults to stdout")
	flag.Parse()

	if err := run(*modelFilter, *iterations, *coldCycles, *outputPath); err != nil {
		fmt.Fprintln(os.Stderr, "model evaluation failed:", err)
		os.Exit(1)
	}
}

func run(modelFilter string, iterations, coldCycles int, outputPath string) error {
	if iterations < 1 || iterations > 10 || coldCycles < 1 || coldCycles > 10 {
		return errors.New("iterations and cold-cycles must each be between 1 and 10")
	}
	dataset, datasetDigest, err := modelqual.LoadDefaultDataset()
	if err != nil {
		return err
	}
	provider := learning.NewOllama()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	catalog, err := provider.Scan(ctx)
	if err != nil {
		return errors.New("the fixed loopback Ollama runtime is unavailable")
	}
	models, err := selectModels(catalog.Models, modelFilter)
	if err != nil {
		return err
	}

	startedAt := time.Now().UTC()
	result := report{
		SchemaVersion:         modelqual.ReportSchemaVersion,
		StartedAt:             startedAt,
		Classification:        dataset.Classification,
		EvaluationProtocol:    modelqual.EvaluationProtocol,
		AcceptancePolicy:      modelqual.AcceptancePolicyVersion,
		DatasetVersion:        dataset.Version,
		DatasetSHA256:         datasetDigest,
		Runtime:               catalog.Runtime,
		RuntimeVersion:        ollamaVersion(),
		HostOS:                runtime.GOOS,
		HostArchitecture:      runtime.GOARCH,
		HostCPUs:              runtime.NumCPU(),
		Build:                 identifyBuild(),
		ProviderWritesEnabled: false,
		AssertionsCreated:     false,
		QualificationStatus:   "exploratory_only",
		Models:                make([]modelRun, 0, len(models)),
	}
	for _, model := range models {
		fmt.Fprintf(os.Stderr, "Evaluating %s (%d controlled cold/warm pairs + %d cases x %d warm runs)\n", model.Name, coldCycles, len(dataset.Cases), iterations)
		sampler := modelqual.StartResourceSampler()
		evaluation := modelqual.RunControlledModel(ctx, provider, provider, model, dataset, iterations, coldCycles, func(caseID string, step, total int) {
			fmt.Fprintf(os.Stderr, "  %s sample %d/%d\n", caseID, step, total)
		})
		resources := sampler.Stop()
		result.Models = append(result.Models, modelRun{Evaluation: evaluation, Resources: resources})
		fmt.Fprintf(os.Stderr, "  result: %d/%d runs passed, %d errors\n", evaluation.Summary.Passed, evaluation.Summary.Runs, evaluation.Summary.Errors)
	}
	result.FinishedAt = time.Now().UTC()

	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	encoded = append(encoded, '\n')
	if outputPath == "" {
		_, err = os.Stdout.Write(encoded)
	} else {
		if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
			return fmt.Errorf("create report directory: %w", err)
		}
		err = os.WriteFile(outputPath, encoded, 0o600)
		if err == nil {
			fmt.Fprintf(os.Stderr, "Report saved to %s\n", outputPath)
		}
	}
	if err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return evaluationRunError(result.Models)
}

func evaluationRunError(models []modelRun) error {
	var failedRuns, errorRuns int
	for _, model := range models {
		failedRuns += model.Evaluation.Summary.Failed
		errorRuns += model.Evaluation.Summary.Errors
	}
	if errorRuns > 0 {
		return fmt.Errorf("%d model inference calls failed; inspect the retained report", errorRuns)
	}
	if failedRuns > 0 {
		return fmt.Errorf("%d model case runs failed synthetic oracle checks; inspect the retained report", failedRuns)
	}
	return nil
}

func selectModels(available []learning.Model, filter string) ([]learning.Model, error) {
	if len(available) == 0 {
		return nil, errors.New("Ollama has no installed local model eligible for analysis")
	}
	if filter == "" {
		return available, nil
	}
	for _, model := range available {
		if model.Name == filter {
			return []learning.Model{model}, nil
		}
	}
	return nil, fmt.Errorf("model %q is not an installed local Ollama tag", filter)
}

func identifyBuild() buildIdentity {
	identity := buildIdentity{GoVersion: runtime.Version()}
	if info, ok := debug.ReadBuildInfo(); ok {
		identity.GoVersion = info.GoVersion
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				identity.SourceRevision = setting.Value
			case "vcs.modified":
				identity.SourceDirty = setting.Value
			}
		}
	}
	if identity.SourceRevision == "" || identity.SourceDirty == "" {
		revision, dirty := identifySourceControl()
		if identity.SourceRevision == "" {
			identity.SourceRevision = revision
		}
		if identity.SourceDirty == "" {
			identity.SourceDirty = dirty
		}
	}
	path, err := os.Executable()
	if err != nil {
		return identity
	}
	file, err := os.Open(path)
	if err != nil {
		return identity
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err == nil {
		identity.BinarySHA256 = hex.EncodeToString(hash.Sum(nil))
	}
	return identity
}

func identifySourceControl() (revision, dirty string) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	runGit := func(args ...string) ([]byte, error) {
		command := exec.CommandContext(ctx, gitPath, args...)
		return command.Output()
	}
	revisionOutput, err := runGit("rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", ""
	}
	statusOutput, err := runGit("status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return strings.TrimSpace(string(revisionOutput)), ""
	}
	dirty = "false"
	if len(strings.TrimSpace(string(statusOutput))) > 0 {
		dirty = "true"
	}
	return strings.TrimSpace(string(revisionOutput)), dirty
}

func ollamaVersion() string {
	path, err := exec.LookPath("ollama")
	if err != nil {
		return "unavailable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if err != nil {
		return "unavailable"
	}
	return strings.TrimSpace(string(output))
}
