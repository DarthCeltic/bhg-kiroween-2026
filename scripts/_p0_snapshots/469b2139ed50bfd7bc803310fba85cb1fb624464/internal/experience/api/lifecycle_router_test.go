package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSharedRouterMountsRuntimeAndConnectorLifecycleBehindOwnerBoundary(t *testing.T) {
	paths := []struct {
		path    string
		content string
	}{
		{path: "/api/v1/agent-runtime", content: `"retention":"privatepersonal_candidate_unqualified"`},
		{path: "/api/v1/connectors/synthetic-mailbox", content: `"state":"disconnected"`},
		{path: "/api/v1/dream/synthetic/proposals", content: `"data_boundary":"process_session_only"`},
		{path: "/api/v1/watch/session-sources", content: `"retention":"process_session_only"`},
	}

	qualified := newTestHandler().(*closeableHandler)
	defer qualified.Close()
	qualified.api.passportStore = newAgentRuntimeTestStore()
	for _, test := range paths {
		t.Run("qualified"+test.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			qualified.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+test.path, nil))
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.content) {
				t.Fatalf("GET %s through shared router = %d %s, want 200 with %s", test.path, response.Code, response.Body.String(), test.content)
			}
		})
	}

	unqualified := newUnqualifiedTestHandler().(*closeableHandler)
	defer unqualified.Close()
	for _, test := range paths {
		t.Run("unqualified"+test.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			unqualified.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+test.path, nil))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Fatalf("GET %s through unqualified shared router = %d %s, want owner-boundary 409", test.path, response.Code, response.Body.String())
			}
		})
	}
}

func TestSharedRouterMountsVerifiedSourceScopeClassificationRoutesBehindOwnerBoundary(t *testing.T) {
	paths := []string{
		"/api/v1/execution/source-frontier/import-unscoped",
		"/api/v1/execution/source-frontier/src_synthetic_pending/verified-classification",
	}
	unqualified := newUnqualifiedTestHandler().(*closeableHandler)
	defer unqualified.Close()
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+path, strings.NewReader(`{}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			response := httptest.NewRecorder()
			unqualified.ServeHTTP(response, request)
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Fatalf("POST %s through unqualified shared router = %d %s, want owner-boundary 409 rather than an unmounted 404", path, response.Code, response.Body.String())
			}
		})
	}
}

func TestContinuityAndModelPreflightRoutesAreMountedBehindOwnerBoundary(t *testing.T) {
	paths := []string{
		"/api/v1/continuity/items",
		"/api/v1/models/evaluations/preflight?model_name=qwen3.5%3A9b&model_digest=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	unqualified := newUnqualifiedTestHandler().(*closeableHandler)
	defer unqualified.Close()
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			unqualified.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787"+path, nil))
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Fatalf("GET %s through unqualified shared router = %d %s, want owner-boundary 409, not an unmounted 404", path, response.Code, response.Body.String())
			}
		})
	}
}

func TestTaskContextEgressRoutesAreMountedBehindOwnerBoundary(t *testing.T) {
	paths := []string{
		"/api/v1/context/tasks/egress/preview",
		"/api/v1/context/tasks/egress/grants",
	}
	unqualified := newUnqualifiedTestHandler().(*closeableHandler)
	defer unqualified.Close()
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+path, strings.NewReader(`{"task_id":"synthetic-task","effective_date":"2026-11-04","source_ids":[],"assertions":[],"model_name":"synthetic-model","model_digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			response := httptest.NewRecorder()
			unqualified.ServeHTTP(response, request)
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Fatalf("POST %s through unqualified shared router = %d %s, want owner-boundary 409", path, response.Code, response.Body.String())
			}
		})
	}
	request := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:8787/api/v1/context/tasks/egress/grants/synthetic-grant", nil)
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	response := httptest.NewRecorder()
	unqualified.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
		t.Fatalf("DELETE task context grant through unqualified shared router = %d %s, want owner-boundary 409", response.Code, response.Body.String())
	}
}

func TestMCPResearchProposalRoutesAreMountedWithOwnerReviewGate(t *testing.T) {
	unqualified := newUnqualifiedTestHandler().(*closeableHandler)
	defer unqualified.Close()

	list := httptest.NewRecorder()
	unqualified.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/mcp/research-proposals", nil))
	if list.Code != http.StatusConflict || !strings.Contains(list.Body.String(), "same-user process isolation") {
		t.Fatalf("GET MCP research proposals = %d %s, want owner-boundary 409 rather than an unmounted route", list.Code, list.Body.String())
	}

	decision := httptest.NewRecorder()
	decisionRequest := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/mcp/research-proposals/mcpresearch_00000000000000000000000000000000/decision", strings.NewReader(`{"decision":"approve"}`))
	decisionRequest.Header.Set("Content-Type", "application/json")
	decisionRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	unqualified.ServeHTTP(decision, decisionRequest)
	if decision.Code != http.StatusConflict || !strings.Contains(decision.Body.String(), "same-user process isolation") {
		t.Fatalf("POST MCP research decision = %d %s, want owner-boundary 409", decision.Code, decision.Body.String())
	}

	create := httptest.NewRecorder()
	createRequest := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/mcp/research-proposals", strings.NewReader(`{"action":"acquire.dry_run","parameters":{"scroll":"SYNTHETIC-CONTROL-001"},"purpose":"Review one synthetic plan","principal":"synthetic-host","catalog_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	unqualified.ServeHTTP(create, createRequest)
	if create.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST MCP research proposal without configured catalog = %d %s, want fail-closed 503", create.Code, create.Body.String())
	}
}

func TestPayPalPayoutBatchReadRouteIsMountedBehindOwnerBoundary(t *testing.T) {
	unqualified := newUnqualifiedTestHandler().(*closeableHandler)
	defer unqualified.Close()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/paypal/payouts/batch/show", strings.NewReader(`{"batch_id":"SYNTHETIC-PAYOUT-BATCH-001","confirm_read_only_show":true}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	response := httptest.NewRecorder()
	unqualified.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
		t.Fatalf("POST synthetic payout batch through shared router = %d %s, want owner-boundary 409", response.Code, response.Body.String())
	}
}

func TestPayPalCaptureReadRouteIsMountedBehindOwnerBoundary(t *testing.T) {
	unqualified := newUnqualifiedTestHandler().(*closeableHandler)
	defer unqualified.Close()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/v1/execution/paypal/payments/captures/show", strings.NewReader(`{"capture_id":"SYNTHETIC-CAPTURE-001","confirm_read_only_show":true}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	response := httptest.NewRecorder()
	unqualified.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
		t.Fatalf("POST synthetic capture through shared router = %d %s, want owner-boundary 409", response.Code, response.Body.String())
	}
}

func TestSharedRouterMountsSyntheticPayPalReadsBehindOwnerBoundary(t *testing.T) {
	paths := []string{
		"/api/v1/execution/paypal/disputes/list",
		"/api/v1/execution/paypal/disputes/show",
		"/api/v1/execution/paypal/subscriptions/list",
		"/api/v1/execution/paypal/subscriptions/show",
		"/api/v1/execution/paypal/billing-plans/list",
		"/api/v1/execution/paypal/billing-plans/show",
		"/api/v1/execution/paypal/payments/captures/show",
		"/api/v1/execution/paypal/payments/refunds/show",
	}
	unqualified := newUnqualifiedTestHandler().(*closeableHandler)
	defer unqualified.Close()
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+path, strings.NewReader(`{"confirm_read_only_list":true,"confirm_read_only_show":true}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			response := httptest.NewRecorder()
			unqualified.ServeHTTP(response, request)
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "same-user process isolation") {
				t.Fatalf("POST %s through unqualified shared router = %d %s, want owner-boundary 409", path, response.Code, response.Body.String())
			}
		})
	}
}
