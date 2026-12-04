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

type syntheticNWSActiveAlertsReader struct {
	result execution.NWSActiveAlertsResult
	area   string
	calls  int
	err    error
}

func (reader *syntheticNWSActiveAlertsReader) Read(_ context.Context, area string) (execution.NWSActiveAlertsResult, error) {
	reader.area = area
	reader.calls++
	return reader.result, reader.err
}

func TestLifePulseWeatherAlertsRequiresOwnerStartedReadAndReturnsBoundedProjection(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("test handler does not expose its API instance")
	}
	reader := &syntheticNWSActiveAlertsReader{result: execution.NWSActiveAlertsResult{
		Provider: "National Weather Service", Area: "WA", SourceURL: "https://api.weather.gov/alerts/active?area=WA",
		RetrievedAt: "2026-11-20T15:00:00Z", ReadOnly: true, RawDataRetained: false,
		Alerts: []execution.NWSActiveAlert{{Event: "Synthetic wind advisory", Area: "Synthetic county", Severity: "Moderate", Certainty: "Likely", Urgency: "Expected", SentAt: "2026-11-20T14:00:00Z", SourceURL: "https://api.weather.gov/alerts/synthetic"}},
	}}
	closeable.api.nwsActiveAlerts = reader
	if closeable, ok := handler.(interface{ Close() }); ok {
		t.Cleanup(closeable.Close)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/weather-alerts", strings.NewReader(`{"area":"WA"}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/life-pulse/weather-alerts status = %d, want 200: %s", response.Code, response.Body.String())
	}
	if reader.area != "WA" || reader.calls != 1 {
		t.Errorf("NWS reader area/calls = %q/%d, want explicitly selected WA/1", reader.area, reader.calls)
	}
	var result execution.NWSActiveAlertsResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode weather alert response: %v", err)
	}
	if result.Area != "WA" || result.Provider != "National Weather Service" || len(result.Alerts) != 1 || !result.ReadOnly || result.RawDataRetained {
		t.Errorf("weather alert response = %#v, want bounded read-only synthetic result", result)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", response.Header().Get("Cache-Control"))
	}
}

func TestLifePulseWeatherAlertsRejectsMissingOwnerStartAndUnknownFields(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		body         string
		ownerStarted bool
		wantCode     int
	}{
		{name: "owner start missing", body: `{"area":"WA"}`, wantCode: http.StatusForbidden},
		{name: "unexpected personal context", body: `{"area":"WA","home_address":"secret"}`, ownerStarted: true, wantCode: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newTestHandler()
			closeable, ok := handler.(*closeableHandler)
			if !ok || closeable.api == nil {
				t.Fatal("test handler does not expose its API instance")
			}
			reader := &syntheticNWSActiveAlertsReader{}
			closeable.api.nwsActiveAlerts = reader
			if closeable, ok := handler.(interface{ Close() }); ok {
				t.Cleanup(closeable.Close)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/weather-alerts", strings.NewReader(test.body))
			request.Host = "127.0.0.1:8787"
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			request.Header.Set("Content-Type", "application/json")
			if test.ownerStarted {
				request.Header.Set("X-BHG-Owner-Started", "true")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode {
				t.Errorf("POST weather-alerts status = %d, want %d: %s", response.Code, test.wantCode, response.Body.String())
			}
			if reader.calls != 0 {
				t.Errorf("weather alert reader calls = %d, want 0 for rejected request", reader.calls)
			}
		})
	}
}

func TestLifePulseWeatherAlertsMapsInvalidAreaWithoutProviderRead(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable := handler.(*closeableHandler)
	reader := &syntheticNWSActiveAlertsReader{err: execution.ErrNWSAlertAreaInvalid}
	closeable.api.nwsActiveAlerts = reader
	if closer, ok := handler.(interface{ Close() }); ok {
		t.Cleanup(closer.Close)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/weather-alerts", strings.NewReader(`{"area":"WA"}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || reader.calls != 1 {
		t.Errorf("invalid-area response status/calls = %d/%d, want 400/1: %s", response.Code, reader.calls, response.Body.String())
	}
}

func TestLifePulseWeatherAlertsReturnsUnavailableWhenReaderMissing(t *testing.T) {
	t.Parallel()
	handler := newUnqualifiedTestHandler()
	closeable := handler.(*closeableHandler)
	closeable.api.nwsActiveAlerts = nil
	if closer, ok := handler.(interface{ Close() }); ok {
		t.Cleanup(closer.Close)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/life-pulse/weather-alerts", strings.NewReader(`{"area":"WA"}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Errorf("missing-reader response = %d, want 503: %s", response.Code, response.Body.String())
	}
}
