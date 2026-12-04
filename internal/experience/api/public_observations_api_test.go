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

type syntheticNWSLocationForecastReader struct {
	latitude  float64
	longitude float64
	calls     int
	result    execution.NWSHourlyForecastResult
	err       error
}

func (reader *syntheticNWSLocationForecastReader) ReadAt(_ context.Context, latitude, longitude float64) (execution.NWSHourlyForecastResult, error) {
	reader.calls++
	reader.latitude = latitude
	reader.longitude = longitude
	return reader.result, reader.err
}

func TestNWSLocationHourlyForecastRequiresExplicitOwnerStartAndExactCoordinates(t *testing.T) {
	t.Parallel()
	handler := newTestHandler()
	closeable, ok := handler.(*closeableHandler)
	if !ok || closeable.api == nil {
		t.Fatal("test handler does not expose its API instance")
	}
	reader := &syntheticNWSLocationForecastReader{result: execution.NWSHourlyForecastResult{
		Provider: "National Weather Service", Location: "Owner-selected synthetic point 40.83, -73.83", TimeZone: "America/New_York", SourceURL: "https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly",
		UpdatedAt: "2026-11-21T19:00:00Z", GeneratedAt: "2026-11-21T19:05:00Z", RetrievedAt: "2026-11-21T19:10:00Z",
		Periods:  []execution.NWSHourlyPeriod{{StartTime: "2026-11-21T13:00:00-05:00", EndTime: "2026-11-21T14:00:00-05:00", TemperatureF: 50, Summary: "Synthetic conditions"}},
		ReadOnly: true,
	}}
	closeable.api.nwsLocationHourlyForecast = reader
	if closeable, ok := handler.(interface{ Close() }); ok {
		t.Cleanup(closeable.Close)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/weather/hourly", strings.NewReader(`{"latitude":40.8343,"longitude":-73.8257}`))
	request.Host = "127.0.0.1:8787"
	request.Header.Set("Origin", "http://127.0.0.1:5173")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || reader.calls != 1 || reader.latitude != 40.8343 || reader.longitude != -73.8257 {
		t.Fatalf("POST /api/v1/weather/hourly = %d %s, reader=%+v; want exact explicitly selected coordinates", response.Code, response.Body.String(), reader)
	}
	var result execution.NWSHourlyForecastResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode forecast response: %v", err)
	}
	if !result.ReadOnly || result.Location == "" || result.TimeZone != "America/New_York" || result.SourceURL == "" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("forecast response = %+v headers=%v, want bounded no-store read-only result", result, response.Header())
	}
}

func TestNWSLocationHourlyForecastRejectsMissingCoordinatesUnknownFieldsAndMissingOwnerStart(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		body         string
		ownerStarted bool
		wantStatus   int
	}{
		{name: "missing coordinates", body: `{}`, ownerStarted: true, wantStatus: http.StatusBadRequest},
		{name: "unknown personal context", body: `{"latitude":40.83,"longitude":-73.85,"home":"private address"}`, ownerStarted: true, wantStatus: http.StatusBadRequest},
		{name: "no explicit owner start", body: `{"latitude":40.83,"longitude":-73.85}`, wantStatus: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newTestHandler()
			closeable, ok := handler.(*closeableHandler)
			if !ok || closeable.api == nil {
				t.Fatal("test handler does not expose its API instance")
			}
			reader := &syntheticNWSLocationForecastReader{}
			closeable.api.nwsLocationHourlyForecast = reader
			if closeable, ok := handler.(interface{ Close() }); ok {
				t.Cleanup(closeable.Close)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/weather/hourly", strings.NewReader(test.body))
			request.Host = "127.0.0.1:8787"
			request.Header.Set("Origin", "http://127.0.0.1:5173")
			request.Header.Set("Content-Type", "application/json")
			if test.ownerStarted {
				request.Header.Set("X-BHG-Owner-Started", "true")
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantStatus || reader.calls != 0 {
				t.Fatalf("POST /api/v1/weather/hourly = %d calls=%d body=%s, want %d and no external read", response.Code, reader.calls, response.Body.String(), test.wantStatus)
			}
		})
	}
}
