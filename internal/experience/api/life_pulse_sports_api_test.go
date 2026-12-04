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

type syntheticLifePulseSportsReader struct {
	result        execution.LifePulseSportsResult
	resultsResult execution.LifePulseSportsResultsResult
	query         execution.LifePulseSportsQuery
	resultsQuery  execution.LifePulseSportsResultsQuery
	called        bool
	resultsCalled bool
	err           error
}

func (reader *syntheticLifePulseSportsReader) SearchSchedule(_ context.Context, query execution.LifePulseSportsQuery) (execution.LifePulseSportsResult, error) {
	reader.called = true
	reader.query = query
	return reader.result, reader.err
}

func (reader *syntheticLifePulseSportsReader) SearchResults(_ context.Context, query execution.LifePulseSportsResultsQuery) (execution.LifePulseSportsResultsResult, error) {
	reader.resultsCalled = true
	reader.resultsQuery = query
	return reader.resultsResult, reader.err
}

func TestLifePulseSportsScheduleUsesOwnerStartedLocalRead(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("test handler does not expose its API instance")
	}
	reader := &syntheticLifePulseSportsReader{result: execution.LifePulseSportsResult{
		Provider: "SportsDataIO Global Sports API", Attribution: "SportsDataIO", AttributionURL: "https://sportsdata.io/global-api",
		RetrievedAt: "2026-11-20T10:00:00Z", Sport: "basketball", Competition: "usa-1", Date: "2026-11-20",
		Topics:       []execution.LifePulseTopic{{Category: "sports", Term: "Synthetic Comets"}},
		Events:       []execution.LifePulseSportsEvent{{EventID: 7, Name: "Synthetic Comets-Orbiters", StartDate: "2026-11-20T20:00:00Z", Participants: []execution.LifePulseSportsParticipant{{Name: "Synthetic Comets"}}, MatchedTerms: []string{"Synthetic Comets"}}},
		ScannedCount: 1, ReadOnly: true, RawDataRetained: false,
	}}
	closeable.api.lifePulseSports = reader
	t.Cleanup(closeable.Close)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/sports/schedule", strings.NewReader(`{"sport":"basketball","competition":"usa-1","date":"2026-11-20","topics":[{"category":"sports","term":"Synthetic Comets"}]}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/life-pulse/sports/schedule = %d, want 200: %s", response.Code, response.Body.String())
	}
	if !reader.called || reader.query.Sport != "basketball" || reader.query.Competition != "usa-1" || reader.query.Date != "2026-11-20" || len(reader.query.Topics) != 1 || reader.query.Topics[0].Term != "Synthetic Comets" {
		t.Errorf("reader query = %#v called=%v, want the exact local synthetic sports selection", reader.query, reader.called)
	}
	var result execution.LifePulseSportsResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode sports response: %v", err)
	}
	if !result.ReadOnly || result.RawDataRetained || len(result.Events) != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("sports response = %#v, cache-control=%q", result, response.Header().Get("Cache-Control"))
	}
}

func TestLifePulseSportsScheduleFailsClosedWithoutConfigurationOrOwnerStart(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		configured   bool
		ownerStarted bool
		wantCode     int
		wantCall     bool
	}{
		{name: "unconfigured source", ownerStarted: true, wantCode: http.StatusServiceUnavailable},
		{name: "missing owner start", configured: true, wantCode: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newTestHandler()
			closeable, ok := handler.(*closeableHandler)
			if !ok || closeable.api == nil {
				t.Fatal("test handler does not expose its API instance")
			}
			reader := &syntheticLifePulseSportsReader{}
			if test.configured {
				closeable.api.lifePulseSports = reader
			}
			t.Cleanup(closeable.Close)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/sports/schedule", strings.NewReader(`{"sport":"basketball","competition":"usa-1","date":"2026-11-20","topics":[{"category":"sports","term":"Synthetic team"}]}`))
			request.Host = "127.0.0.1:8787"
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			request.Header.Set("Content-Type", "application/json")
			if test.ownerStarted {
				request.Header.Set("X-BHG-Owner-Started", "true")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode || reader.called != test.wantCall {
				t.Errorf("sports route = %d called=%v, want %d called=%v: %s", response.Code, reader.called, test.wantCode, test.wantCall, response.Body.String())
			}
		})
	}
}

func TestLifePulseSportsScheduleRejectsUnknownRequestFields(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable := handler.(*closeableHandler)
	reader := &syntheticLifePulseSportsReader{}
	closeable.api.lifePulseSports = reader
	t.Cleanup(closeable.Close)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/sports/schedule", strings.NewReader(`{"sport":"basketball","competition":"usa-1","date":"2026-11-20","topics":[{"category":"sports","term":"Synthetic team"}],"life_context":"private context"}`))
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

func TestLifePulseSportsResultsUsesOwnerStartedLocalRead(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("test handler does not expose its API instance")
	}
	reader := &syntheticLifePulseSportsReader{resultsResult: execution.LifePulseSportsResultsResult{
		Provider: "SportsDataIO Global Sports API", Attribution: "SportsDataIO", AttributionURL: "https://sportsdata.io/global-api",
		RetrievedAt: "2026-11-20T10:00:00Z", Sport: "basketball", Competition: "usa-1", Date: "2026-11-20", Mode: "final",
		Topics:       []execution.LifePulseTopic{{Category: "sports", Term: "Synthetic Comets"}},
		Events:       []execution.LifePulseSportsResultsEvent{{EventID: 7, Name: "Synthetic Comets-Orbiters", StartDate: "2026-11-20T20:00:00Z", Participants: []execution.LifePulseSportsParticipantScore{{Name: "Synthetic Comets", Score: intPointer(88), ScoreLabel: "Final", Periods: []execution.LifePulseSportsPeriodScore{}}}, MatchedTerms: []string{"Synthetic Comets"}}},
		ScannedCount: 1, ReadOnly: true, RawDataRetained: false,
	}}
	closeable.api.lifePulseSports = reader
	t.Cleanup(closeable.Close)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/sports/results", strings.NewReader(`{"sport":"basketball","competition":"usa-1","date":"2026-11-20","mode":"final","topics":[{"category":"sports","term":"Synthetic Comets"}]}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/life-pulse/sports/results = %d, want 200: %s", response.Code, response.Body.String())
	}
	if !reader.resultsCalled || reader.resultsQuery.Sport != "basketball" || reader.resultsQuery.Competition != "usa-1" || reader.resultsQuery.Date != "2026-11-20" || reader.resultsQuery.Mode != "final" || len(reader.resultsQuery.Topics) != 1 || reader.resultsQuery.Topics[0].Term != "Synthetic Comets" {
		t.Errorf("sports results query = %#v called=%v, want the exact local synthetic selection", reader.resultsQuery, reader.resultsCalled)
	}
	var result execution.LifePulseSportsResultsResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode sports results response: %v", err)
	}
	if !result.ReadOnly || result.RawDataRetained || len(result.Events) != 1 || result.Events[0].Participants[0].Score == nil || *result.Events[0].Participants[0].Score != 88 || response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("sports results response = %#v, cache-control=%q", result, response.Header().Get("Cache-Control"))
	}
}

func TestLifePulseSportsResultsFailsClosedWithoutConfigurationOrOwnerStart(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		configured   bool
		ownerStarted bool
		wantCode     int
		wantCall     bool
	}{
		{name: "unconfigured source", ownerStarted: true, wantCode: http.StatusServiceUnavailable},
		{name: "missing owner start", configured: true, wantCode: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newTestHandler()
			closeable, ok := handler.(*closeableHandler)
			if !ok || closeable.api == nil {
				t.Fatal("test handler does not expose its API instance")
			}
			reader := &syntheticLifePulseSportsReader{}
			if test.configured {
				closeable.api.lifePulseSports = reader
			}
			t.Cleanup(closeable.Close)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/sports/results", strings.NewReader(`{"sport":"basketball","competition":"usa-1","date":"2026-11-20","mode":"live","topics":[{"category":"sports","term":"Synthetic team"}]}`))
			request.Host = "127.0.0.1:8787"
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			request.Header.Set("Content-Type", "application/json")
			if test.ownerStarted {
				request.Header.Set("X-BHG-Owner-Started", "true")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode || reader.resultsCalled != test.wantCall {
				t.Errorf("sports results route = %d called=%v, want %d called=%v: %s", response.Code, reader.resultsCalled, test.wantCode, test.wantCall, response.Body.String())
			}
		})
	}
}

func TestLifePulseSportsResultsRejectsUnknownRequestFields(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable := handler.(*closeableHandler)
	reader := &syntheticLifePulseSportsReader{}
	closeable.api.lifePulseSports = reader
	t.Cleanup(closeable.Close)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/sports/results", strings.NewReader(`{"sport":"basketball","competition":"usa-1","date":"2026-11-20","mode":"live","topics":[{"category":"sports","term":"Synthetic team"}],"life_context":"private context"}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || reader.resultsCalled {
		t.Errorf("sports results with an unrecognized context field = %d called=%v, want 400 without reading provider", response.Code, reader.resultsCalled)
	}
}

func intPointer(value int) *int { return &value }
