package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/execution"
)

type syntheticLifePulseLegislationReader struct {
	result execution.LifePulseLegislationResult
	topics []execution.LifePulseTopic
	called bool
	err    error
}

func (reader *syntheticLifePulseLegislationReader) Search(_ context.Context, topics []execution.LifePulseTopic) (execution.LifePulseLegislationResult, error) {
	reader.called = true
	reader.topics = append([]execution.LifePulseTopic(nil), topics...)
	return reader.result, reader.err
}

func TestLifePulseLegislationUsesOwnerStartedLocalRead(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("test handler does not expose its API instance")
	}
	reader := &syntheticLifePulseLegislationReader{result: execution.LifePulseLegislationResult{
		Provider: "Congress.gov API v3", Attribution: "Congress.gov · Library of Congress", AttributionURL: "https://www.congress.gov/",
		RetrievedAt: "2026-11-20T10:00:00Z", ReadOnly: true, RawDataRetained: false,
		Topics:       []execution.LifePulseTopic{{Category: "politics", Term: "synthetic climate policy"}},
		Items:        []execution.LifePulseLegislationItem{{Congress: 119, BillType: "HR", BillNumber: "22", Title: "Synthetic climate policy bill", URL: "https://www.congress.gov/bill/119th-congress/house-bill/22", MatchedTerms: []string{"synthetic climate policy"}}},
		ScannedCount: 250, ProviderCount: 400, Truncated: true,
	}}
	closeable.api.lifePulseLegislation = reader
	t.Cleanup(closeable.Close)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/legislation", strings.NewReader(`{"topics":[{"category":"politics","term":"synthetic climate policy"}]}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/life-pulse/legislation = %d, want 200: %s", response.Code, response.Body.String())
	}
	if !reader.called || len(reader.topics) != 1 || reader.topics[0].Term != "synthetic climate policy" {
		t.Errorf("reader input = %#v, want one exact local synthetic interest", reader.topics)
	}
	var result execution.LifePulseLegislationResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode legislation response: %v", err)
	}
	if !result.ReadOnly || result.RawDataRetained || !result.Truncated || len(result.Items) != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("legislation response = %#v, cache-control=%q", result, response.Header().Get("Cache-Control"))
	}
}

func TestLifePulseLegislationFailsClosedWithoutConfigurationOrExplicitStart(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		configured   bool
		ownerStarted bool
		wantCode     int
		wantCall     bool
	}{
		{name: "unconfigured key", ownerStarted: true, wantCode: http.StatusServiceUnavailable},
		{name: "missing owner start", configured: true, wantCode: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newTestHandler()
			closeable, ok := handler.(*closeableHandler)
			if !ok || closeable.api == nil {
				t.Fatal("test handler does not expose its API instance")
			}
			reader := &syntheticLifePulseLegislationReader{}
			if test.configured {
				closeable.api.lifePulseLegislation = reader
			}
			t.Cleanup(closeable.Close)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/legislation", strings.NewReader(`{"topics":[{"category":"politics","term":"Synthetic topic"}]}`))
			request.Host = "127.0.0.1:8787"
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			request.Header.Set("Content-Type", "application/json")
			if test.ownerStarted {
				request.Header.Set("X-BHG-Owner-Started", "true")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode || reader.called != test.wantCall {
				t.Errorf("legislation route = %d called=%v, want %d called=%v: %s", response.Code, reader.called, test.wantCode, test.wantCall, response.Body.String())
			}
		})
	}
}

func TestLifePulseLegislationRejectsUnknownRequestFields(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable := handler.(*closeableHandler)
	reader := &syntheticLifePulseLegislationReader{}
	closeable.api.lifePulseLegislation = reader
	t.Cleanup(closeable.Close)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/legislation", strings.NewReader(`{"topics":[{"category":"politics","term":"Synthetic topic"}],"life_context":"private context"}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || reader.called {
		t.Fatalf("unknown context field response = %d called=%t, want 400 with no reader call: %s", response.Code, reader.called, response.Body.String())
	}
}
