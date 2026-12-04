package main

import (
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

func TestIdentifyBuildRetainsSourceRevisionAndDirtyState(t *testing.T) {
	identity := identifyBuild()
	if identity.GoVersion == "" || identity.SourceRevision == "" || (identity.SourceDirty != "true" && identity.SourceDirty != "false") || identity.BinarySHA256 == "" {
		t.Fatalf("incomplete build identity: %+v", identity)
	}
}

func TestEvaluationRunErrorFailsOnOracleMissesAndInferenceErrors(t *testing.T) {
	if err := evaluationRunError([]modelRun{{Evaluation: modelqual.ModelReport{Summary: modelqual.Summary{Passed: 4}}}}); err != nil {
		t.Fatalf("all-passing evaluation error = %v", err)
	}
	if err := evaluationRunError([]modelRun{{Evaluation: modelqual.ModelReport{Summary: modelqual.Summary{Failed: 2}}}}); err == nil || !strings.Contains(err.Error(), "2 model case runs failed") {
		t.Fatalf("oracle-failing evaluation error = %v", err)
	}
	if err := evaluationRunError([]modelRun{{Evaluation: modelqual.ModelReport{Summary: modelqual.Summary{Errors: 3}}}}); err == nil || !strings.Contains(err.Error(), "3 model inference calls failed") {
		t.Fatalf("inference-failing evaluation error = %v", err)
	}
}
