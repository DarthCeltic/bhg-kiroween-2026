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

type syntheticLifePulseNewsReader struct {
	result execution.LifePulseNewsResult
	called bool
	topics []execution.LifePulseTopic
	err    error
}

func (reader *syntheticLifePulseNewsReader) Search(_ context.Context, topics []execution.LifePulseTopic) (execution.LifePulseNewsResult, error) {
	reader.called = true
	reader.topics = append([]execution.LifePulseTopic(nil), topics...)
	return reader.result, reader.err
}

func TestLifePulseSearchUsesOwnerVerifiedReadOnlyNewsReader(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("test handler does not expose its API instance")
	}
	reader := &syntheticLifePulseNewsReader{result: execution.LifePulseNewsResult{
		Provider: "GDELT DOC 2.0", Attribution: "The GDELT Project", AttributionURL: "https://www.gdeltproject.org/",
		Query:       `("Seattle Mariners" OR "Synthetic city council")`,
		Topics:      []execution.LifePulseTopic{{Category: "sports", Term: "Seattle Mariners"}, {Category: "local", Term: "Synthetic city council"}},
		RetrievedAt: "2026-11-18T12:30:00Z", ReadOnly: true, RawDataRetained: false,
		Articles: []execution.LifePulseNewsArticle{{Title: "Synthetic topic result", URL: "https://news.example.test/synthetic", Domain: "news.example.test"}},
	}}
	closeable.api.lifePulseNews = reader
	if closeable, ok := handler.(interface{ Close() }); ok {
		t.Cleanup(closeable.Close)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/search", strings.NewReader(`{"topics":[{"category":"sports","term":"Seattle Mariners"},{"category":"local","term":"Synthetic city council"}]}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/life-pulse/search status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if !reader.called || len(reader.topics) != 2 || reader.topics[0].Term != "Seattle Mariners" {
		t.Errorf("reader call = %#v, want one exact two-topic synthetic read", reader)
	}
	var result execution.LifePulseNewsResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !result.ReadOnly || result.RawDataRetained || result.Attribution != "The GDELT Project" || len(result.Articles) != 1 {
		t.Errorf("read response = %#v", result)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
}

func TestLifePulseSearchRejectsUnknownLifeContextAndBlocksWithoutAuthorization(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		handler      http.Handler
		body         string
		wantCode     int
		wantCalls    bool
		ownerStarted bool
	}{
		{name: "raw context field is not accepted by the external-search request", handler: newTestHandler(), body: `{"topics":[{"category":"other","term":"Synthetic"}],"life_context":"private life details"}`, wantCode: http.StatusBadRequest, ownerStarted: true},
		{name: "a public read still requires an explicit owner-started request", handler: newUnqualifiedTestHandler(), body: `{"topics":[{"category":"other","term":"Synthetic"}]}`, wantCode: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := test.handler
			closeable, ok := handler.(*closeableHandler)
			if !ok || closeable.api == nil {
				t.Fatal("test handler does not expose its API instance")
			}
			reader := &syntheticLifePulseNewsReader{}
			closeable.api.lifePulseNews = reader
			if closeable, ok := handler.(interface{ Close() }); ok {
				t.Cleanup(closeable.Close)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/search", strings.NewReader(test.body))
			request.Host = "127.0.0.1:8787"
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			request.Header.Set("Content-Type", "application/json")
			if test.ownerStarted {
				request.Header.Set("X-BHG-Owner-Started", "true")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode {
				t.Errorf("search status = %d, want %d: %s", response.Code, test.wantCode, response.Body.String())
			}
			if reader.called != test.wantCalls {
				t.Errorf("reader called = %v, want %v", reader.called, test.wantCalls)
			}
		})
	}
}
