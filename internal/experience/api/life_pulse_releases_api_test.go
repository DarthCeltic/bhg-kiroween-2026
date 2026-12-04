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

type syntheticLifePulseReleasesReader struct {
	result execution.LifePulseReleasesResult
	query  execution.LifePulseReleasesQuery
	called bool
	err    error
}

func (reader *syntheticLifePulseReleasesReader) Search(_ context.Context, query execution.LifePulseReleasesQuery) (execution.LifePulseReleasesResult, error) {
	reader.called = true
	reader.query = query
	return reader.result, reader.err
}

func TestLifePulseReleasesUsesOwnerStartedLocalRead(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable := handler.(*closeableHandler)
	reader := &syntheticLifePulseReleasesReader{result: execution.LifePulseReleasesResult{
		Provider: "TMDB API v3", Attribution: "TMDB", AttributionURL: "https://developer.themoviedb.org/docs/faq",
		RetrievedAt: "2026-11-20T10:00:00Z", MediaType: "movie", Region: "US", StartDate: "2026-11-20", EndDate: "2026-11-30",
		Topics:       []execution.LifePulseTopic{{Category: "entertainment", Term: "Synthetic Comet"}},
		Releases:     []execution.LifePulseRelease{{ID: 987, MediaType: "movie", Title: "Synthetic Comet: The Movie", ReleaseDate: "2026-11-25", URL: "https://www.themoviedb.org/movie/987", MatchedTerms: []string{"Synthetic Comet"}}},
		ScannedCount: 1, ProviderCount: 5, Truncated: true, ReadOnly: true,
	}}
	closeable.api.lifePulseReleases = reader
	t.Cleanup(closeable.Close)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/releases", strings.NewReader(`{"mediaType":"movie","region":"US","startDate":"2026-11-20","endDate":"2026-11-30","topics":[{"category":"entertainment","term":"Synthetic Comet"}]}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/life-pulse/releases = %d, want 200: %s", response.Code, response.Body.String())
	}
	if !reader.called || reader.query.MediaType != "movie" || reader.query.Region != "US" || reader.query.StartDate != "2026-11-20" || reader.query.EndDate != "2026-11-30" ||
		len(reader.query.Topics) != 1 || reader.query.Topics[0].Term != "Synthetic Comet" {
		t.Errorf("release reader query = %#v called=%v, want exact owner-selected scope and local interest", reader.query, reader.called)
	}
	var result execution.LifePulseReleasesResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode release response: %v", err)
	}
	if !result.ReadOnly || result.RawDataRetained || len(result.Releases) != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("release response = %#v, cache-control=%q", result, response.Header().Get("Cache-Control"))
	}
}

func TestLifePulseReleasesFailsClosedWithoutConfigurationOrOwnerStart(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		configured   bool
		ownerStarted bool
		wantCode     int
	}{
		{name: "unconfigured source", ownerStarted: true, wantCode: http.StatusServiceUnavailable},
		{name: "missing owner start", configured: true, wantCode: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newTestHandler()
			closeable := handler.(*closeableHandler)
			reader := &syntheticLifePulseReleasesReader{}
			if test.configured {
				closeable.api.lifePulseReleases = reader
			}
			t.Cleanup(closeable.Close)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/releases", strings.NewReader(`{"mediaType":"movie","region":"US","startDate":"2026-11-20","endDate":"2026-11-30","topics":[{"category":"entertainment","term":"Synthetic release"}]}`))
			request.Host = "127.0.0.1:8787"
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			request.Header.Set("Content-Type", "application/json")
			if test.ownerStarted {
				request.Header.Set("X-BHG-Owner-Started", "true")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode || reader.called {
				t.Errorf("release route = %d called=%v, want %d and no reader call: %s", response.Code, reader.called, test.wantCode, response.Body.String())
			}
		})
	}
}

func TestLifePulseReleasesRejectsUnknownContextFields(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable := handler.(*closeableHandler)
	reader := &syntheticLifePulseReleasesReader{}
	closeable.api.lifePulseReleases = reader
	t.Cleanup(closeable.Close)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/releases", strings.NewReader(`{"mediaType":"movie","region":"US","startDate":"2026-11-20","endDate":"2026-11-30","topics":[{"category":"entertainment","term":"Synthetic release"}],"life_context":"private household note"}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || reader.called {
		t.Fatalf("unknown context field response = %d called=%t, want 400 and no reader call: %s", response.Code, reader.called, response.Body.String())
	}
}
