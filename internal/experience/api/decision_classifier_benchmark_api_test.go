package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/modelqual"
)

func TestSyntheticDecisionClassifierConformanceRouteIsOwnerVerifiedAndDoesNotExposeInference(t *testing.T) {
	const reportRoute = "GET /api/v1/models/decision-classifier/synthetic-conformance"
	const inferenceRoute = "POST /api/v1/wake-requests/{wakeID}/decision-classification"
	foundReport := false
	for _, route := range (&Handler{}).apiRoutes() {
		if route.pattern == reportRoute {
			foundReport = true
			if route.policy != apiRouteOwnerVerified {
				t.Fatalf("synthetic report route policy = %v, want owner verified", route.policy)
			}
		}
		if route.pattern == inferenceRoute {
			t.Fatalf("real-model classifier inference route %q is mounted before benchmark qualification", inferenceRoute)
		}
	}
	if !foundReport {
		t.Fatalf("synthetic conformance report route %q is not registered", reportRoute)
	}
}

func TestSyntheticDecisionClassifierConformanceReportUsesOnlyFixedFixtures(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/models/decision-classifier/synthetic-conformance", nil)
	response := httptest.NewRecorder()
	(&Handler{}).syntheticDecisionClassifierConformance(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("synthetic conformance status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var report modelqual.DecisionClassifierBenchmarkReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode synthetic conformance report: %v", err)
	}
	if report.Status != modelqual.DecisionClassifierBenchmarkStatus || report.QualificationStatus != "not_qualified" ||
		report.ExternalCallsMade || report.ProviderWrites || report.ResourceCapture.Requested ||
		report.ResourceCapture.Status != "not_requested" || report.Summary.Runs != 42 || report.Summary.Passed != 42 ||
		report.Summary.Failed != 0 || report.Summary.BindingFailures != 0 || report.Summary.BaselineMatches != 6 ||
		report.Identity.Model.Name != modelqual.DecisionClassifierBenchmarkModel || report.Identity.Model.Family != "synthetic" {
		t.Fatalf("synthetic conformance report exceeded its fixed fixture boundary: %+v", report)
	}
}

func TestSyntheticConformanceDoesNotEnableClassifierInferenceInComposedAPI(t *testing.T) {
	fixture := newDecisionClassifierAPIFixture(t, "[SYNTHETIC] No real classifier evaluation is requested.")
	closeable, ok := fixture.handler.(*closeableHandler)
	if !ok {
		t.Fatal("decision classifier fixture handler is not closeable")
	}
	defer closeable.Close()

	reportResponse := httptest.NewRecorder()
	fixture.handler.ServeHTTP(reportResponse, localWriteRequest(http.MethodGet, "/api/v1/models/decision-classifier/synthetic-conformance", ""))
	if reportResponse.Code != http.StatusOK {
		t.Fatalf("composed synthetic conformance route = %d %s; want 200", reportResponse.Code, reportResponse.Body.String())
	}
	var report modelqual.DecisionClassifierBenchmarkReport
	if err := json.Unmarshal(reportResponse.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode composed synthetic conformance report: %v", err)
	}
	if report.Classification != "synthetic_only" || report.Status != modelqual.DecisionClassifierBenchmarkStatus ||
		report.QualificationStatus != "not_qualified" || report.Identity.Model.Family != "synthetic" ||
		report.Identity.Model.Name != modelqual.DecisionClassifierBenchmarkModel || report.Summary.Runs != 42 ||
		report.Summary.Passed != 42 || report.ApprovalPacket.RealRunStatus != "not_run" ||
		report.ApprovalPacket.RealRunAllowed || report.ApprovalPacket.QualificationStatus != "not_qualified" ||
		report.ApprovalPacket.OwnerApproval != "pending_not_requested" || report.ExternalCallsMade || report.ProviderWrites {
		t.Fatalf("14-case synthetic conformance was reported as real qualification: %+v", report)
	}

	// Even with an otherwise valid synthetic event grant, the normal composed
	// API must not expose the real-model inference route before a separate
	// adopted benchmark/oracle gate exists.
	inferenceResponse := httptest.NewRecorder()
	fixture.handler.ServeHTTP(inferenceResponse, fixture.requestFor(fixture.grant.ID))
	grant, active := fixture.grants.Active(fixture.grant.ID)
	if inferenceResponse.Code != http.StatusNotFound || fixture.models.classCalls != 0 || fixture.models.scanCalls != 0 ||
		!active || grant.Status != "granted" || grant.ConsumedAt != nil {
		t.Fatalf("classifier route after synthetic conformance = %d %s class calls=%d catalog scans=%d grant=%+v active=%t; want 404, no inference/scan, and untouched grant", inferenceResponse.Code, inferenceResponse.Body.String(), fixture.models.classCalls, fixture.models.scanCalls, grant, active)
	}
}
