package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/learning"
	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

const (
	evaluationTestCore   = "127.0.0.1:8788"
	evaluationTestOrigin = "http://127.0.0.1:5175"
)

type evaluationAPIProvider struct {
	model learning.Model
	block <-chan struct{}
}

func (p *evaluationAPIProvider) Scan(ctx context.Context) (learning.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return learning.Catalog{}, err
	}
	return learning.Catalog{Runtime: "ollama-local", Available: true, Models: []learning.Model{p.model}}, nil
}

func (p *evaluationAPIProvider) RuntimeVersion(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "test-ollama 0.1", nil
}

func (p *evaluationAPIProvider) Propose(ctx context.Context, _ learning.ProposalInput) (learning.ProposalBatch, error) {
	if p.block != nil {
		select {
		case <-ctx.Done():
			return learning.ProposalBatch{}, ctx.Err()
		case <-p.block:
		}
	}
	return learning.ProposalBatch{}, nil
}

type evaluationAPIResidency struct {
	mu       sync.Mutex
	resident bool
}

type evaluationAPIService struct {
	*evaluationAPIProvider
	*evaluationAPIResidency
}

func (r *evaluationAPIResidency) ModelResident(ctx context.Context, _ learning.Model) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resident, nil
}

func (r *evaluationAPIResidency) UnloadModel(ctx context.Context, _ learning.Model) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	r.resident = false
	r.mu.Unlock()
	return nil
}

func TestModelEvaluationRoutesStartInspectAndCancelSyntheticJob(t *testing.T) {
	provider := &evaluationAPIService{
		evaluationAPIProvider: &evaluationAPIProvider{
			model: learning.Model{Name: "local-test", Digest: "digest-1", SizeBytes: 1},
			block: make(chan struct{}),
		},
		evaluationAPIResidency: &evaluationAPIResidency{},
	}
	handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), provider, nil, nil, evaluationTestCore, evaluationTestOrigin)
	handler = qualifyAPIHandlerForTest(handler)
	closer, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatal("newHandler() type assertion = false, want closeable handler")
	}
	t.Cleanup(closer.Close)

	requestBody, err := json.Marshal(modelqual.EvaluationRequest{ModelName: provider.model.Name, ModelDigest: provider.model.Digest, Iterations: 1, ColdCycles: 1})
	if err != nil {
		t.Fatalf("json.Marshal(valid evaluation request) error = %v, want nil", err)
	}
	start := httptest.NewRequest(http.MethodPost, "/api/v1/models/evaluations", bytes.NewReader(requestBody))
	setEvaluationAPIHeaders(start, true)
	startResponse := httptest.NewRecorder()
	handler.ServeHTTP(startResponse, start)
	if startResponse.Code != http.StatusAccepted {
		t.Fatalf("POST /api/v1/models/evaluations status = %d, body %s; want %d", startResponse.Code, startResponse.Body.String(), http.StatusAccepted)
	}
	if startResponse.Header().Get("Location") == "" {
		t.Error("POST /api/v1/models/evaluations Location header is empty, want the session job URL")
	}
	var job modelqual.EvaluationJob
	if err := json.Unmarshal(startResponse.Body.Bytes(), &job); err != nil {
		t.Fatalf("decode started evaluation job: %v", err)
	}
	if job.ID == "" || job.Status != "running" || job.QualificationStatus != "exploratory_only" || job.Dataset.Classification != "synthetic_only" || job.RuntimeVersion != "test-ollama 0.1" {
		t.Errorf("POST /api/v1/models/evaluations job = %+v, want running synthetic exploratory job", job)
	}

	inspect := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations/"+job.ID, nil)
	setEvaluationAPIHeaders(inspect, false)
	inspectResponse := httptest.NewRecorder()
	handler.ServeHTTP(inspectResponse, inspect)
	if inspectResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/models/evaluations/%s status = %d, body %s; want %d", job.ID, inspectResponse.Code, inspectResponse.Body.String(), http.StatusOK)
	}

	list := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations", nil)
	setEvaluationAPIHeaders(list, false)
	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, list)
	var listed []modelqual.EvaluationJob
	if err := json.Unmarshal(listResponse.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode session evaluation list: %v", err)
	}
	if listResponse.Code != http.StatusOK || len(listed) != 1 || listed[0].ID != job.ID || listed[0].Status != "running" {
		t.Errorf("GET /api/v1/models/evaluations = status %d jobs %+v, want the active session job", listResponse.Code, listed)
	}

	cancel := httptest.NewRequest(http.MethodDelete, "/api/v1/models/evaluations/"+job.ID, nil)
	setEvaluationAPIHeaders(cancel, true)
	cancelResponse := httptest.NewRecorder()
	handler.ServeHTTP(cancelResponse, cancel)
	if cancelResponse.Code != http.StatusOK {
		t.Fatalf("DELETE /api/v1/models/evaluations/%s status = %d, body %s; want %d", job.ID, cancelResponse.Code, cancelResponse.Body.String(), http.StatusOK)
	}
	closer.Close()
	inspectAgain := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations/"+job.ID, nil)
	setEvaluationAPIHeaders(inspectAgain, false)
	inspectAgainResponse := httptest.NewRecorder()
	handler.ServeHTTP(inspectAgainResponse, inspectAgain)
	var cancelled modelqual.EvaluationJob
	if err := json.Unmarshal(inspectAgainResponse.Body.Bytes(), &cancelled); err != nil {
		t.Fatalf("decode cancelled evaluation job: %v", err)
	}
	if inspectAgainResponse.Code != http.StatusOK || cancelled.Status != "cancelled" || cancelled.Evaluation == nil || cancelled.ProviderWritesEnabled || cancelled.AssertionsCreated {
		t.Errorf("GET cancelled evaluation status = %d job %+v, want cancelled partial report with no writes or assertions", inspectAgainResponse.Code, cancelled)
	}
	listAgain := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations", nil)
	setEvaluationAPIHeaders(listAgain, false)
	listAgainResponse := httptest.NewRecorder()
	handler.ServeHTTP(listAgainResponse, listAgain)
	var retained []modelqual.EvaluationJob
	if err := json.Unmarshal(listAgainResponse.Body.Bytes(), &retained); err != nil {
		t.Fatalf("decode retained session evaluation list: %v", err)
	}
	if listAgainResponse.Code != http.StatusOK || len(retained) != 1 || retained[0].ID != job.ID || retained[0].Status != "cancelled" || retained[0].Evaluation == nil {
		t.Errorf("GET /api/v1/models/evaluations after cancellation = status %d jobs %+v, want the cancelled report retained", listAgainResponse.Code, retained)
	}
}

func TestModelEvaluationRoutesRejectStaleDigestAndUnknownJob(t *testing.T) {
	provider := &evaluationAPIService{
		evaluationAPIProvider:  &evaluationAPIProvider{model: learning.Model{Name: "local-test", Digest: "digest-1", SizeBytes: 1}},
		evaluationAPIResidency: &evaluationAPIResidency{},
	}
	handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), provider, nil, nil, evaluationTestCore, evaluationTestOrigin)
	handler = qualifyAPIHandlerForTest(handler)
	t.Cleanup(func() {
		if closer, ok := handler.(*closeableHandler); ok {
			closer.Close()
		}
	})

	body, err := json.Marshal(modelqual.EvaluationRequest{ModelName: provider.model.Name, ModelDigest: "stale-digest", Iterations: 1, ColdCycles: 1})
	if err != nil {
		t.Fatalf("json.Marshal(stale digest request) error = %v, want nil", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/models/evaluations", bytes.NewReader(body))
	setEvaluationAPIHeaders(request, true)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Errorf("POST /api/v1/models/evaluations with stale digest status = %d, body %s; want %d", response.Code, response.Body.String(), http.StatusConflict)
	}

	policyRequest := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations/policy", nil)
	setEvaluationAPIHeaders(policyRequest, false)
	policyResponse := httptest.NewRecorder()
	handler.ServeHTTP(policyResponse, policyRequest)
	var policy modelqual.EvaluationPolicy
	if err := json.Unmarshal(policyResponse.Body.Bytes(), &policy); err != nil {
		t.Fatalf("decode model evaluation policy: %v", err)
	}
	if policyResponse.Code != http.StatusOK || policy.QualificationStatus != "NOT_QUALIFIED" || policy.Dataset.Classification != "synthetic_only" || !policy.IndependentOracleReviewRequired || !policy.HardwareSamplingRequired {
		t.Errorf("GET /api/v1/models/evaluations/policy = status %d policy %+v, want an unqualified synthetic policy with review and resource gates", policyResponse.Code, policy)
	}

	unknown := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations/missing", nil)
	setEvaluationAPIHeaders(unknown, false)
	unknownResponse := httptest.NewRecorder()
	handler.ServeHTTP(unknownResponse, unknown)
	if unknownResponse.Code != http.StatusNotFound {
		t.Errorf("GET /api/v1/models/evaluations/missing status = %d, body %s; want %d", unknownResponse.Code, unknownResponse.Body.String(), http.StatusNotFound)
	}
}

func setEvaluationAPIHeaders(request *http.Request, write bool) {
	request.Host = evaluationTestCore
	if write {
		request.Header.Set("Origin", evaluationTestOrigin)
		request.Header.Set("Content-Type", "application/json")
	}
}
