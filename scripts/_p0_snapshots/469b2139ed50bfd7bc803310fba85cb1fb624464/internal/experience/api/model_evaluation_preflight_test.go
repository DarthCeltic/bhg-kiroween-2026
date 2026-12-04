package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
)

type modelPreflightProvider struct {
	model         learning.Model
	resident      bool
	version       string
	scanErr       error
	versionErr    error
	residencyErr  error
	scanCalls     int
	versionCalls  int
	residentCalls int
	proposeCalls  int
	unloadCalls   int
}

func (p *modelPreflightProvider) Scan(ctx context.Context) (learning.Catalog, error) {
	p.scanCalls++
	if err := ctx.Err(); err != nil {
		return learning.Catalog{}, err
	}
	if p.scanErr != nil {
		return learning.Catalog{}, p.scanErr
	}
	return learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{p.model}}, nil
}

func (p *modelPreflightProvider) RuntimeVersion(ctx context.Context) (string, error) {
	p.versionCalls++
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.versionErr != nil {
		return "", p.versionErr
	}
	return p.version, nil
}

func (p *modelPreflightProvider) ModelResident(ctx context.Context, _ learning.Model) (bool, error) {
	p.residentCalls++
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if p.residencyErr != nil {
		return false, p.residencyErr
	}
	return p.resident, nil
}

func (p *modelPreflightProvider) UnloadModel(context.Context, learning.Model) error {
	p.unloadCalls++
	return nil
}

func (p *modelPreflightProvider) Propose(context.Context, learning.ProposalInput) (learning.ProposalBatch, error) {
	p.proposeCalls++
	return learning.ProposalBatch{}, nil
}

func TestModelEvaluationPreflightIsMetadataOnlyAndReportsExactLoadedModel(t *testing.T) {
	model := learning.Model{Name: "qwen3.5:9b-q4_K_M", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	provider := &modelPreflightProvider{model: model, resident: true, version: "0.40.13"}
	handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), provider, nil, nil, evaluationTestCore, evaluationTestOrigin)
	t.Cleanup(func() {
		if closer, ok := handler.(*closeableHandler); ok {
			closer.Close()
		}
	})

	response := runModelEvaluationPreflight(handler, model.Name, model.Digest)
	if response.Code != http.StatusOK {
		t.Fatalf("GET model evaluation preflight = %d %s, want 200", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("preflight Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
	var preflight modelEvaluationPreflightResponse
	if err := json.Unmarshal(response.Body.Bytes(), &preflight); err != nil {
		t.Fatalf("decode model evaluation preflight: %v", err)
	}
	if preflight.Scope != modelEvaluationPreflightScope || preflight.InferenceAttempted || preflight.QualificationStatus != "NOT_QUALIFIED" || preflight.Dataset.Classification != "synthetic_only" || preflight.ModelName != model.Name || preflight.RequestedModelDigest != model.Digest || preflight.InstalledModelDigest != model.Digest || !preflight.Installed || !preflight.ResidencyKnown || !preflight.Resident || preflight.RuntimeVersion != "0.40.13" || len(preflight.Blockers) != 0 {
		t.Fatalf("preflight = %+v, want exact read-only metadata for the selected loaded digest and no qualification", preflight)
	}
	if provider.scanCalls != 1 || provider.versionCalls != 1 || provider.residentCalls != 1 || provider.proposeCalls != 0 || provider.unloadCalls != 0 {
		t.Fatalf("preflight calls = scan %d, version %d, resident %d, propose %d, unload %d; want metadata only", provider.scanCalls, provider.versionCalls, provider.residentCalls, provider.proposeCalls, provider.unloadCalls)
	}
}

func TestModelEvaluationPreflightBlocksMissingStaleAndUnloadedModelWithoutInference(t *testing.T) {
	requested := learning.Model{Name: "qwen3.5:9b-q4_K_M", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	tests := []struct {
		name          string
		installed     learning.Model
		resident      bool
		versionErr    error
		residencyErr  error
		wantInstalled bool
		wantResident  bool
		wantBlockers  []string
		wantResidentN int
	}{
		{name: "model missing", installed: learning.Model{}, wantBlockers: []string{"selected_model_name_not_installed"}},
		{name: "digest changed", installed: learning.Model{Name: requested.Name, Digest: strings.Repeat("b", 64), SizeBytes: 1024}, wantBlockers: []string{"selected_model_digest_changed"}},
		{name: "model not loaded", installed: requested, wantInstalled: true, wantBlockers: []string{"selected_model_not_loaded"}, wantResidentN: 1},
		{name: "residency unavailable", installed: requested, wantInstalled: true, residencyErr: context.DeadlineExceeded, wantBlockers: []string{"model_residency_unverified"}, wantResidentN: 1},
		{name: "runtime version unavailable", installed: requested, resident: true, versionErr: context.DeadlineExceeded, wantInstalled: true, wantResident: true, wantBlockers: []string{"local_runtime_version_unavailable"}, wantResidentN: 1},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			provider := &modelPreflightProvider{model: testCase.installed, resident: testCase.resident, version: "0.40.13", versionErr: testCase.versionErr, residencyErr: testCase.residencyErr}
			handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), provider, nil, nil, evaluationTestCore, evaluationTestOrigin)
			t.Cleanup(func() {
				if closer, ok := handler.(*closeableHandler); ok {
					closer.Close()
				}
			})
			response := runModelEvaluationPreflight(handler, requested.Name, requested.Digest)
			var preflight modelEvaluationPreflightResponse
			if err := json.Unmarshal(response.Body.Bytes(), &preflight); err != nil {
				t.Fatalf("decode preflight: %v", err)
			}
			if response.Code != http.StatusOK || preflight.InferenceAttempted || preflight.Installed != testCase.wantInstalled || preflight.Resident != testCase.wantResident || strings.Join(preflight.Blockers, ",") != strings.Join(testCase.wantBlockers, ",") {
				t.Fatalf("preflight status %d = %+v, want blockers %v without inferred result", response.Code, preflight, testCase.wantBlockers)
			}
			if provider.residentCalls != testCase.wantResidentN || provider.proposeCalls != 0 || provider.unloadCalls != 0 {
				t.Fatalf("preflight calls = resident %d, propose %d, unload %d; want no inference or model lifecycle", provider.residentCalls, provider.proposeCalls, provider.unloadCalls)
			}
		})
	}
}

func TestModelEvaluationPreflightRequiresExactSelection(t *testing.T) {
	model := learning.Model{Name: "qwen3.5:9b-q4_K_M", Digest: strings.Repeat("a", 64), SizeBytes: 1024}
	provider := &modelPreflightProvider{model: model, resident: true, version: "0.40.13"}
	handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), provider, nil, nil, evaluationTestCore, evaluationTestOrigin)
	closer, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatal("preflight handler type assertion = false, want closeable handler")
	}
	t.Cleanup(func() {
		closer.Close()
	})
	badRequest := runModelEvaluationPreflight(handler, "", model.Digest)
	if badRequest.Code != http.StatusBadRequest || provider.scanCalls != 0 {
		t.Fatalf("malformed preflight = %d %s with scans %d, want 400 and no metadata read", badRequest.Code, badRequest.Body.String(), provider.scanCalls)
	}
}

func runModelEvaluationPreflight(handler http.Handler, modelName, modelDigest string) *httptest.ResponseRecorder {
	closer, ok := handler.(*closeableHandler)
	if !ok || closer.api == nil {
		panic("preflight tests require a closeable handler with an API instance")
	}
	query := url.Values{"model_name": []string{modelName}, "model_digest": []string{modelDigest}}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations/preflight?"+query.Encode(), nil)
	request.Host = evaluationTestCore
	response := httptest.NewRecorder()
	closer.api.modelEvaluationPreflight(response, request)
	return response
}

func TestModelEvaluationPreflightRejectsExtraOrDuplicateQueryParameters(t *testing.T) {
	model := learning.Model{Name: "local-test", Digest: strings.Repeat("a", 64), SizeBytes: 1}
	provider := &modelPreflightProvider{model: model, resident: true, version: "0.40.13"}
	handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), provider, nil, nil, evaluationTestCore, evaluationTestOrigin)
	t.Cleanup(func() {
		if closer, ok := handler.(*closeableHandler); ok {
			closer.Close()
		}
	})
	for _, path := range []string{
		fmt.Sprintf("/api/v1/models/evaluations/preflight?model_name=%s&model_digest=%s&extra=1", url.QueryEscape(model.Name), model.Digest),
		fmt.Sprintf("/api/v1/models/evaluations/preflight?model_name=%s&model_name=%s&model_digest=%s", url.QueryEscape(model.Name), url.QueryEscape(model.Name), model.Digest),
	} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Host = evaluationTestCore
		response := httptest.NewRecorder()
		handler.(*closeableHandler).api.modelEvaluationPreflight(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("preflight path %q = %d %s, want 400", path, response.Code, response.Body.String())
		}
	}
	if provider.scanCalls != 0 || provider.proposeCalls != 0 {
		t.Fatalf("malformed query accessed runtime: scans %d, inferences %d", provider.scanCalls, provider.proposeCalls)
	}
}
