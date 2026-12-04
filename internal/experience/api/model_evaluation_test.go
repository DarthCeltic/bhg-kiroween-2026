package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
	model        learning.Model
	block        <-chan struct{}
	scanCalls    int
	proposeCalls int
}

func (p *evaluationAPIProvider) Scan(ctx context.Context) (learning.Catalog, error) {
	p.scanCalls++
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
	p.proposeCalls++
	if p.block != nil {
		select {
		case <-ctx.Done():
			return learning.ProposalBatch{}, ctx.Err()
		case <-p.block:
		}
	}
	return learning.ProposalBatch{}, nil
}

type evaluationAPIAcceptingAdoptionVerifier struct {
	calls     int
	request   modelEvaluationRunAdmission
	readCalls int
	receipt   modelOracleAdoptionReceipt
	found     bool
	readErr   error
}

func (v *evaluationAPIAcceptingAdoptionVerifier) ReadModelOracleAdoption(_ context.Context) (modelOracleAdoptionReceipt, bool, error) {
	v.readCalls++
	return v.receipt, v.found, v.readErr
}

func (v *evaluationAPIAcceptingAdoptionVerifier) VerifyModelOracleAdoption(_ context.Context, request modelEvaluationRunAdmission) error {
	v.calls++
	v.request = request
	return nil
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
			model: pinnedModelForEvaluationTest(t),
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
	verifier := &evaluationAPIAcceptingAdoptionVerifier{}
	closer.api.modelOracleAdoptionVerifier = verifier

	requestBody, err := json.Marshal(validModelEvaluationStartRequest(t, provider.model))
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
	if verifier.calls != 1 || verifier.request.Plan.ModelDigest != provider.model.Digest || verifier.request.Plan.FullSuiteRepetitions != 3 || verifier.request.Plan.ColdWarmPairs != 3 {
		t.Errorf("model-oracle verifier received calls=%d binding=%+v; want one exact three-run/three-pair plan", verifier.calls, verifier.request)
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
		evaluationAPIProvider:  &evaluationAPIProvider{model: pinnedModelForEvaluationTest(t)},
		evaluationAPIResidency: &evaluationAPIResidency{},
	}
	handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), provider, nil, nil, evaluationTestCore, evaluationTestOrigin)
	handler = qualifyAPIHandlerForTest(handler)
	t.Cleanup(func() {
		if closer, ok := handler.(*closeableHandler); ok {
			closer.Close()
		}
	})

	closer, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatal("newHandler() type assertion = false, want closeable handler")
	}
	verifier := &evaluationAPIAcceptingAdoptionVerifier{}
	closer.api.modelOracleAdoptionVerifier = verifier
	bodyRequest := validModelEvaluationStartRequest(t, provider.model)
	bodyRequest.Plan.ModelDigest = strings.Repeat("f", 64)
	body, err := json.Marshal(bodyRequest)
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
	if !strings.Contains(response.Body.String(), "pinned Qwen manifest") || provider.scanCalls != 0 || verifier.calls != 0 {
		t.Errorf("stale-manifest rejection body/calls = %q, scan %d, adoption %d; want clear pin denial before runtime/adoption checks", response.Body.String(), provider.scanCalls, verifier.calls)
	}

	policyRequest := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations/policy", nil)
	setEvaluationAPIHeaders(policyRequest, false)
	policyResponse := httptest.NewRecorder()
	handler.ServeHTTP(policyResponse, policyRequest)
	var policy modelqual.EvaluationPolicy
	if err := json.Unmarshal(policyResponse.Body.Bytes(), &policy); err != nil {
		t.Fatalf("decode model evaluation policy: %v", err)
	}
	if policyResponse.Code != http.StatusOK || policy.QualificationStatus != "NOT_QUALIFIED" ||
		policy.PinnedCandidate.Name != modelqual.PinnedModelName || policy.PinnedCandidate.ManifestSHA256 != modelqual.PinnedModelManifestSHA256 ||
		policy.PinnedCandidate.CatalogSizeBytes != modelqual.PinnedModelCatalogSizeBytes ||
		policy.Dataset.Classification != "synthetic_only" || !policy.IndependentOracleReviewRequired || !policy.HardwareSamplingRequired ||
		policy.OracleSHA256 != modelqual.V3ModelOraclePacketSHA256 {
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

func TestModelEvaluationStartFailsClosedWithoutProtectedAdoptionBeforeRuntimeScan(t *testing.T) {
	provider := &evaluationAPIService{
		evaluationAPIProvider:  &evaluationAPIProvider{model: pinnedModelForEvaluationTest(t)},
		evaluationAPIResidency: &evaluationAPIResidency{},
	}
	handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), provider, nil, nil, evaluationTestCore, evaluationTestOrigin)
	handler = qualifyAPIHandlerForTest(handler)
	closer, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatal("newHandler() type assertion = false, want closeable handler")
	}
	t.Cleanup(closer.Close)

	body, err := json.Marshal(validModelEvaluationStartRequest(t, provider.model))
	if err != nil {
		t.Fatalf("json.Marshal(valid model evaluation request) error = %v, want nil", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/models/evaluations", bytes.NewReader(body))
	setEvaluationAPIHeaders(request, true)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "no model inference started") {
		t.Fatalf("POST without service-owned adoption receipt = %d %s; want fail-closed 409", response.Code, response.Body.String())
	}
	if provider.scanCalls != 0 || provider.proposeCalls != 0 || len(closer.api.evaluations.List()) != 0 {
		t.Fatalf("denied run reached model runtime: scans=%d prompts=%d jobs=%d; want all zero", provider.scanCalls, provider.proposeCalls, len(closer.api.evaluations.List()))
	}
}

func TestModelEvaluationOracleAdoptionStatusReadsProtectedServiceState(t *testing.T) {
	handler := newHandler(evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), nil, nil, nil, evaluationTestCore, evaluationTestOrigin)
	handler = qualifyAPIHandlerForTest(handler)
	closer, ok := handler.(*closeableHandler)
	if !ok {
		t.Fatal("newHandler() type assertion = false, want closeable handler")
	}
	t.Cleanup(closer.Close)

	read := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/models/evaluations/oracle-adoption", nil)
		setEvaluationAPIHeaders(request, false)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	missingService := read()
	if missingService.Code != http.StatusServiceUnavailable || !strings.Contains(missingService.Body.String(), "protected oracle adoption state is unavailable") {
		t.Fatalf("GET oracle adoption without service store = %d %s; want unavailable and fail-closed", missingService.Code, missingService.Body.String())
	}

	request := validModelEvaluationStartRequest(t, pinnedModelForEvaluationTest(t))
	verifier := &evaluationAPIAcceptingAdoptionVerifier{receipt: request.Adoption}
	closer.api.modelOracleAdoptionVerifier = verifier
	response := read()
	var unadopted modelOracleAdoptionReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &unadopted); err != nil {
		t.Fatalf("decode unadopted oracle status: %v", err)
	}
	if response.Code != http.StatusOK || unadopted.State != "unadopted" || unadopted.ReviewedCases != 0 || unadopted.OwnerVerified || unadopted.ReceiptID != "" {
		t.Fatalf("GET missing service record = %d %+v; want pinned unadopted status", response.Code, unadopted)
	}
	verifier.found = true
	response = read()
	var adopted modelOracleAdoptionReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &adopted); err != nil {
		t.Fatalf("decode protected oracle adoption status: %v", err)
	}
	if response.Code != http.StatusOK || adopted != request.Adoption || verifier.readCalls != 2 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET exact service-owned oracle adoption = %d %+v reads=%d cache=%q; want exact stored receipt with no-store", response.Code, adopted, verifier.readCalls, response.Header().Get("Cache-Control"))
	}

	verifier.receipt.OracleSHA256 = strings.Repeat("e", 64)
	response = read()
	var stale modelOracleAdoptionReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &stale); err != nil {
		t.Fatalf("decode stale oracle adoption status: %v", err)
	}
	if response.Code != http.StatusOK || stale.State != "unadopted" || stale.ReviewedCases != 0 || stale.OwnerVerified || stale.ReceiptID != "" || verifier.readCalls != 3 {
		t.Fatalf("GET stale service receipt = %d %+v reads=%d; want exact unadopted status without stale receipt", response.Code, stale, verifier.readCalls)
	}
}

func validModelEvaluationStartRequest(t *testing.T, model learning.Model) modelEvaluationRunStartRequest {
	t.Helper()
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		t.Fatalf("modelqual.CurrentEvaluationPolicy() error = %v, want nil", err)
	}
	return modelEvaluationRunStartRequest{
		Plan: modelEvaluationRunPlan{
			ModelName: model.Name, ModelDigest: model.Digest,
			CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256, AcceptancePolicy: policy.AcceptancePolicy,
			OracleSHA256: policy.OracleSHA256, FullSuiteRepetitions: policy.FullSuiteRepetitionsRequired,
			ColdWarmPairs:   policy.ColdWarmPairsRequired,
			ResourceSamples: modelEvaluationResourceSamples{GPU: true, SystemRAM: true, RuntimeProcessMemory: true},
		},
		Adoption: modelOracleAdoptionReceipt{
			State: "adopted", CorpusVersion: policy.Dataset.Version, CorpusSHA256: policy.Dataset.SHA256, OracleSHA256: policy.OracleSHA256,
			ReviewedCases: policy.Dataset.TotalCases, OwnerVerified: true, ReceiptID: "synthetic-test-receipt", AcceptancePolicy: policy.AcceptancePolicy,
			OwnerSessionSHA256: strings.Repeat("e", 64), ReceiptSHA256: strings.Repeat("d", 64),
		},
	}
}

func pinnedModelForEvaluationTest(t *testing.T) learning.Model {
	t.Helper()
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		t.Fatalf("modelqual.CurrentEvaluationPolicy() error = %v, want nil", err)
	}
	return learning.Model{
		Name: policy.PinnedCandidate.Name, Digest: policy.PinnedCandidate.ManifestSHA256,
		SizeBytes: policy.PinnedCandidate.CatalogSizeBytes,
	}
}

func TestModelEvaluationAdmissionPinsManifestDigestAndCatalogSize(t *testing.T) {
	model := pinnedModelForEvaluationTest(t)
	request := validModelEvaluationStartRequest(t, model)
	policy, err := modelqual.CurrentEvaluationPolicy()
	if err != nil {
		t.Fatalf("modelqual.CurrentEvaluationPolicy() error = %v, want nil", err)
	}
	evaluationRequest, err := request.evaluationRequest(policy)
	if err != nil {
		t.Fatalf("evaluationRequest(exact pinned candidate) error = %v, want nil", err)
	}
	if evaluationRequest.ExpectedCatalogSizeBytes != model.SizeBytes {
		t.Fatalf("evaluationRequest expected catalog size = %d, want pinned %d", evaluationRequest.ExpectedCatalogSizeBytes, model.SizeBytes)
	}

	request.Plan.ModelDigest = strings.Repeat("a", 64)
	if _, err := request.evaluationRequest(policy); !errors.Is(err, errPinnedModelCandidateMismatch) {
		t.Fatalf("evaluationRequest(changed manifest) error = %v, want pinned-candidate denial", err)
	}
	request = validModelEvaluationStartRequest(t, model)
	request.Plan.ModelName = "different-local-model"
	if _, err := request.evaluationRequest(policy); !errors.Is(err, errPinnedModelCandidateMismatch) {
		t.Fatalf("evaluationRequest(changed model name) error = %v, want pinned-candidate denial", err)
	}
}

func setEvaluationAPIHeaders(request *http.Request, write bool) {
	request.Host = evaluationTestCore
	if write {
		request.Header.Set("Origin", evaluationTestOrigin)
		request.Header.Set("Content-Type", "application/json")
	}
}
