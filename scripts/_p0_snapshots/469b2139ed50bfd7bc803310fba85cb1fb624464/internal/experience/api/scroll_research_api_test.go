package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/authority"
	agentcontext "github.com/DarthCeltic/brain-housing-group/internal/context"
	"github.com/DarthCeltic/brain-housing-group/internal/evidence"
	"github.com/DarthCeltic/brain-housing-group/internal/scrollresearch"
)

func TestScrollResearchAPIReportsBHGConfigurationAndServesFixedLocalLink(t *testing.T) {
	t.Parallel()
	connector := scrollresearch.New(scrollresearch.Config{UIBaseURL: "http://127.0.0.1:8787"})
	handler, err := NewHandlerWithLocalOriginsAndExecutionActivityAndPayPalIdentityAndScrollResearch(
		evidence.NewStore(), agentcontext.NewWakeCoordinator(), authority.NewLocalModelGrantStore(), nil, nil, nil, nil,
		connector, "127.0.0.1:8787", "http://127.0.0.1:5173",
	)
	if err != nil {
		t.Fatalf("NewHandlerWith...ScrollResearch() error = %v, want local BHG API", err)
	}
	handler = qualifyAPIHandlerForTest(handler)
	if closeable, ok := handler.(interface{ Close() }); ok {
		t.Cleanup(closeable.Close)
	}

	statusResponse := httptest.NewRecorder()
	statusRequest := httptest.NewRequest(http.MethodGet, "/api/v1/research/status", nil)
	statusRequest.Host = "127.0.0.1:8787"
	handler.ServeHTTP(statusResponse, statusRequest)
	if statusResponse.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/research/status status = %d, want 200: %s", statusResponse.Code, statusResponse.Body.String())
	}
	var status scrollresearch.Status
	if err := json.Unmarshal(statusResponse.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode research status: %v", err)
	}
	if status.Configured || status.ReadServiceConfigured || status.TargetDetails != "withheld" || len(status.Tools) != 8 {
		t.Errorf("research status = %#v, want unconfigured, withheld, eight tools", status)
	}

	callResponse := httptest.NewRecorder()
	callRequest := httptest.NewRequest(http.MethodPost, "/api/v1/research/tools/bhg_research_open", strings.NewReader(`{"arguments":{"route":"/workbench","scroll":"SYNTHETIC-001"}}`))
	callRequest.Host = "127.0.0.1:8787"
	callRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	callRequest.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(callResponse, callRequest)
	if callResponse.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/research/tools/bhg_research_open status = %d, want 200: %s", callResponse.Code, callResponse.Body.String())
	}
	if !strings.Contains(callResponse.Body.String(), "panel=mcp") || strings.Contains(strings.ToLower(callResponse.Body.String()), "argus") {
		t.Errorf("BHG open tool response = %s, want local BHG panel link", callResponse.Body.String())
	}

	invalidResponse := httptest.NewRecorder()
	invalidRequest := httptest.NewRequest(http.MethodPost, "/api/v1/research/tools/bhg_research_submit", strings.NewReader(`{"arguments":{}}`))
	invalidRequest.Host = "127.0.0.1:8787"
	invalidRequest.Header.Set("Origin", "http://127.0.0.1:5173")
	invalidRequest.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(invalidResponse, invalidRequest)
	if invalidResponse.Code < 400 {
		t.Errorf("POST unlisted research tool status = %d, want request rejection", invalidResponse.Code)
	}
}
