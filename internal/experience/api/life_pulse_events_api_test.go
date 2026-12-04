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

type syntheticLifePulseEventsReader struct {
	result execution.LifePulseEventsResult
	query  execution.LifePulseEventsQuery
	called bool
	err    error
}

func (reader *syntheticLifePulseEventsReader) Search(_ context.Context, query execution.LifePulseEventsQuery) (execution.LifePulseEventsResult, error) {
	reader.called = true
	reader.query = query
	return reader.result, reader.err
}

func TestLifePulseEventsUsesOwnerStartedLocalRead(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("test handler does not expose its API instance")
	}
	reader := &syntheticLifePulseEventsReader{result: execution.LifePulseEventsResult{
		Provider: "Ticketmaster Discovery API v2", Attribution: "Ticketmaster Discovery API", AttributionURL: "https://developer.ticketmaster.com/products-and-docs/apis/discovery-api/v2/",
		RetrievedAt: "2026-11-20T10:00:00Z", City: "Boston", CountryCode: "US", StartDate: "2026-11-20", EndDate: "2026-11-30",
		Topics:       []execution.LifePulseTopic{{Category: "entertainment", Term: "Synthetic Comets"}},
		Events:       []execution.LifePulseEvent{{ID: "synthetic-101", Name: "Synthetic Comets Live", URL: "https://www.ticketmaster.com/event/synthetic-101", LocalDate: "2026-11-25", LocalTime: "19:30", Attractions: []string{"Synthetic Comets"}, MatchedTerms: []string{"Synthetic Comets"}}},
		ScannedCount: 1, ProviderCount: 1, ReadOnly: true,
	}}
	closeable.api.lifePulseEvents = reader
	t.Cleanup(closeable.Close)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/events", strings.NewReader(`{"city":"Boston","countryCode":"US","startDate":"2026-11-20","endDate":"2026-11-30","topics":[{"category":"entertainment","term":"Synthetic Comets"}]}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/life-pulse/events = %d, want 200: %s", response.Code, response.Body.String())
	}
	if !reader.called || reader.query.City != "Boston" || reader.query.CountryCode != "US" || reader.query.StartDate != "2026-11-20" || reader.query.EndDate != "2026-11-30" ||
		len(reader.query.Topics) != 1 || reader.query.Topics[0].Term != "Synthetic Comets" {
		t.Errorf("reader query = %#v called=%v, want exact owner-selected location/date and local interest", reader.query, reader.called)
	}
	var result execution.LifePulseEventsResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode event response: %v", err)
	}
	if !result.ReadOnly || result.RawDataRetained || len(result.Events) != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("events response = %#v, cache-control=%q", result, response.Header().Get("Cache-Control"))
	}
}

func TestLifePulseEventsFailsClosedWithoutConfigurationOrOwnerStart(t *testing.T) {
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
			reader := &syntheticLifePulseEventsReader{}
			if test.configured {
				closeable.api.lifePulseEvents = reader
			}
			t.Cleanup(closeable.Close)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/events", strings.NewReader(`{"city":"Boston","countryCode":"US","startDate":"2026-11-20","endDate":"2026-11-30","topics":[{"category":"entertainment","term":"Synthetic event"}]}`))
			request.Host = "127.0.0.1:8787"
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			request.Header.Set("Content-Type", "application/json")
			if test.ownerStarted {
				request.Header.Set("X-BHG-Owner-Started", "true")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode || reader.called {
				t.Errorf("events route = %d called=%v, want %d and no reader call: %s", response.Code, reader.called, test.wantCode, response.Body.String())
			}
		})
	}
}

func TestLifePulseEventsRejectsUnknownContextFields(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable := handler.(*closeableHandler)
	reader := &syntheticLifePulseEventsReader{}
	closeable.api.lifePulseEvents = reader
	t.Cleanup(closeable.Close)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/events", strings.NewReader(`{"city":"Boston","countryCode":"US","startDate":"2026-11-20","endDate":"2026-11-30","topics":[{"category":"entertainment","term":"Synthetic event"}],"life_context":"private household note"}`))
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
