package execution

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type nwsLocationSyntheticTransport func(*http.Request) (*http.Response, error)

func (transport nwsLocationSyntheticTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestNWSHourlyForecastReadServiceUsesOnlyRoundedOwnerSelectedPoint(t *testing.T) {
	t.Parallel()
	const forecast = `{"properties":{"updateTime":"2026-11-21T14:00:00-05:00","generatedAt":"2026-11-21T14:10:00-05:00","periods":[{"name":"Synthetic Saturday morning","startTime":"2026-11-21T08:00:00-05:00","endTime":"2026-11-21T09:00:00-05:00","temperature":10,"temperatureUnit":"C","windSpeed":"5 mph","probabilityOfPrecipitation":{"value":20},"shortForecast":"Synthetic clear conditions"}]}}`
	var requested []string
	client := &http.Client{Transport: nwsLocationSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Scheme != "https" || request.URL.Host != "api.weather.gov" {
			t.Fatalf("request = %s %s, want HTTPS api.weather.gov GET", request.Method, request.URL)
		}
		requested = append(requested, request.URL.String())
		body := `{"properties":{"forecastHourly":"https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly","timeZone":"America/New_York"}}`
		if request.URL.Path == "/gridpoints/OKX/38,48/forecast/hourly" {
			body = forecast
		} else if request.URL.Path != "/points/40.83,-73.83" {
			t.Fatalf("NWS path = %q; raw coordinates or an unexpected path escaped rounding", request.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/geo+json; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	reader := NewNWSHourlyForecastReadService()
	reader.httpClient = client
	reader.now = func() time.Time { return time.Date(2026, time.November, 21, 19, 20, 0, 0, time.UTC) }
	result, err := reader.ReadAt(context.Background(), 40.8343, -73.8257)
	if err != nil {
		t.Fatalf("ReadAt(Bronx synthetic point) error = %v, want nil", err)
	}
	if len(requested) != 2 || requested[0] != "https://api.weather.gov/points/40.83,-73.83" || requested[1] != "https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly" {
		t.Fatalf("NWS requests = %q, want rounded points lookup then same-host hourly forecast", requested)
	}
	if result.Location != "Owner-selected forecast point 40.83, -73.83 · coordinates rounded to 0.01°" || result.TimeZone != "America/New_York" || result.SourceURL != requested[1] ||
		result.Periods[0].TemperatureF != 50 || result.Periods[0].PrecipitationPercent == nil || *result.Periods[0].PrecipitationPercent != 20 ||
		!result.ReadOnly || result.RawDataRetained || result.ReceiptSHA256 == "" {
		t.Fatalf("forecast result = %#v, want bounded read-only metadata for selected coarse point", result)
	}
}

func TestNWSHourlyForecastProjectionCapsPeriodsToBoundedMetadata(t *testing.T) {
	t.Parallel()
	type syntheticPeriod struct {
		Name                string `json:"name"`
		StartTime           string `json:"startTime"`
		EndTime             string `json:"endTime"`
		Temperature         int    `json:"temperature"`
		TemperatureUnit     string `json:"temperatureUnit"`
		WindSpeed           string `json:"windSpeed"`
		ShortForecast       string `json:"shortForecast"`
		ProbabilityOfPrecip struct {
			Value int `json:"value"`
		} `json:"probabilityOfPrecipitation"`
	}
	zone := time.FixedZone("synthetic-eastern", -5*60*60)
	periods := make([]syntheticPeriod, nwsHourlyPeriodLimit+1)
	for index := range periods {
		start := time.Date(2026, time.November, 21, 8, 0, 0, 0, zone).Add(time.Duration(index) * time.Hour)
		periods[index] = syntheticPeriod{
			Name: "Synthetic forecast hour", StartTime: start.Format(time.RFC3339), EndTime: start.Add(time.Hour).Format(time.RFC3339),
			Temperature: 10, TemperatureUnit: "C", WindSpeed: "5 mph", ShortForecast: "Synthetic conditions",
		}
		periods[index].ProbabilityOfPrecip.Value = 20
	}
	forecast, err := json.Marshal(struct {
		Properties struct {
			UpdateTime  string            `json:"updateTime"`
			GeneratedAt string            `json:"generatedAt"`
			Periods     []syntheticPeriod `json:"periods"`
		} `json:"properties"`
	}{Properties: struct {
		UpdateTime  string            `json:"updateTime"`
		GeneratedAt string            `json:"generatedAt"`
		Periods     []syntheticPeriod `json:"periods"`
	}{UpdateTime: "2026-11-21T13:00:00-05:00", GeneratedAt: "2026-11-21T13:10:00-05:00", Periods: periods}})
	if err != nil {
		t.Fatal(err)
	}
	reader := NewNWSHourlyForecastReadService()
	reader.now = func() time.Time { return time.Date(2026, time.November, 21, 19, 20, 0, 0, time.UTC) }
	reader.httpClient = &http.Client{Transport: nwsLocationSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		body := `{"properties":{"forecastHourly":"https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly","timeZone":"America/New_York"}}`
		if request.URL.Path == "/gridpoints/OKX/38,48/forecast/hourly" {
			body = string(forecast)
		} else if request.URL.Path != "/points/40.83,-73.83" {
			t.Fatalf("NWS request path = %q, want only the rounded Points and selected hourly paths", request.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/geo+json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	result, err := reader.ReadAt(context.Background(), 40.8343, -73.8257)
	if err != nil {
		t.Fatalf("ReadAt() error = %v", err)
	}
	if len(result.Periods) != nwsHourlyPeriodLimit || !result.ReadOnly || result.RawDataRetained || result.ReceiptSHA256 == "" {
		t.Fatalf("projected forecast has %d periods and metadata %+v; want at most %d bounded read-only periods", len(result.Periods), result, nwsHourlyPeriodLimit)
	}
}

func TestNWSLocationHourlyForecastRejectsMissingOrInvalidTimeZone(t *testing.T) {
	t.Parallel()
	for _, point := range []string{
		`{"properties":{"forecastHourly":"https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly"}}`,
		`{"properties":{"forecastHourly":"https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly","timeZone":"Not/A_Real_Zone"}}`,
	} {
		calls := 0
		reader := NewNWSHourlyForecastReadService()
		reader.httpClient = &http.Client{Transport: nwsLocationSyntheticTransport(func(request *http.Request) (*http.Response, error) {
			calls++
			if request.URL.Path != "/points/40.83,-73.83" {
				t.Fatalf("request path = %q, want only the rounded point lookup", request.URL.Path)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/geo+json"}}, Body: io.NopCloser(strings.NewReader(point))}, nil
		})}
		reader.now = func() time.Time { return time.Date(2026, time.November, 21, 19, 20, 0, 0, time.UTC) }
		if _, err := reader.ReadAt(context.Background(), 40.8343, -73.8257); !errors.Is(err, ErrPublicObservationInvalid) {
			t.Errorf("ReadAt(point without a usable IANA time zone) error = %v, want ErrPublicObservationInvalid", err)
		}
		if calls != 1 {
			t.Errorf("invalid time zone caused %d requests, want only the point lookup", calls)
		}
	}
}

func TestNWSHourlyForecastReadServiceRejectsInvalidPointsAndForeignGridURL(t *testing.T) {
	t.Parallel()
	calls := 0
	unavailable := NewNWSHourlyForecastReadService()
	unavailable.endpoint = "https://invalid.example/forecast"
	if _, err := unavailable.ReadAt(context.Background(), 40.83, -73.85); !errors.Is(err, ErrPublicObservationUnavailable) {
		t.Fatalf("ReadAt(unavailable reader) error = %v, want ErrPublicObservationUnavailable", err)
	}
	reader := NewNWSHourlyForecastReadService()
	reader.httpClient = &http.Client{Transport: nwsLocationSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		calls++
		body := `{"properties":{"forecastHourly":"https://attacker.example/gridpoints/OKX/38,48/forecast/hourly"}}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/geo+json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	reader.now = func() time.Time { return time.Date(2026, time.November, 21, 19, 20, 0, 0, time.UTC) }

	if _, err := reader.ReadAt(context.Background(), 91, 0); !errors.Is(err, ErrNWSForecastLocationInvalid) {
		t.Fatalf("ReadAt(out-of-range point) error = %v, want ErrNWSForecastLocationInvalid", err)
	}
	if calls != 0 {
		t.Fatalf("invalid point caused %d external request(s), want none", calls)
	}
	if _, err := reader.ReadAt(context.Background(), 40.83, -73.85); !errors.Is(err, ErrPublicObservationInvalid) {
		t.Fatalf("ReadAt(foreign hourly URL) error = %v, want ErrPublicObservationInvalid", err)
	}
	if calls != 1 {
		t.Fatalf("foreign grid URL caused %d request(s), want only the bounded NWS points lookup", calls)
	}
}

func TestValidNWSHourlyForecastURLPinsOriginAndPath(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		url  string
		want bool
	}{
		{"https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly", true},
		{"https://api.weather.gov.evil.test/gridpoints/OKX/38,48/forecast/hourly", false},
		{"http://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly", false},
		{"https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly?redirect=https://attacker.test", false},
		{"https://api.weather.gov/alerts/active", false},
		{"https://api.weather.gov/gridpoints/OKX/38,48/forecast/hourly/../alerts/active", false},
	} {
		if got := validNWSHourlyForecastURL(test.url); got != test.want {
			t.Errorf("validNWSHourlyForecastURL(%q) = %v, want %v", test.url, got, test.want)
		}
	}
}

func TestNYCTrafficClientUsesTLS12WithCertificateVerificationEnabled(t *testing.T) {
	t.Parallel()
	reader := NewNYCTrafficSpeedReadService()
	transport, ok := reader.httpClient.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil {
		t.Fatal("NYC traffic reader must use an explicit TLS transport")
	}
	if transport.TLSClientConfig.MinVersion != tls.VersionTLS12 || transport.TLSClientConfig.MaxVersion != tls.VersionTLS12 {
		t.Fatalf("NYC traffic TLS bounds = min %x max %x, want TLS 1.2 only", transport.TLSClientConfig.MinVersion, transport.TLSClientConfig.MaxVersion)
	}
	if transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.RootCAs != nil {
		t.Fatal("NYC traffic TLS must keep certificate verification enabled with the platform root store")
	}
}

func TestNYCTrafficReadServicePreservesSourceTimeAndWithdrawsStaleData(t *testing.T) {
	t.Parallel()
	const feed = "dataasof\tlinkid\tlinkname\tborough\n11/21/2026 09:07:04\t4616247\tBE N Castle Hill Avenue - Griswold Ave\tBronx\n"
	retrievedAt := time.Date(2026, time.November, 21, 14, 8, 56, 0, time.UTC)
	reader := NewNYCTrafficSpeedReadService()
	reader.now = func() time.Time { return retrievedAt }
	reader.httpClient = &http.Client{Transport: nwsLocationSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.String() != nycTrafficFeedURL || request.Header.Get("Accept") != "text/plain" {
			t.Fatalf("NYC traffic request = %s %s headers=%v", request.Method, request.URL, request.Header)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader(feed))}, nil
	})}
	observation, err := reader.Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v, want a synthetic response", err)
	}
	if observation.SourceUpdatedAt != "2026-11-21T14:07:04Z" || observation.RetrievedAt != "2026-11-21T14:08:56Z" || observation.Stale {
		t.Fatalf("fresh observation timestamps = source %q retrieved %q stale %v", observation.SourceUpdatedAt, observation.RetrievedAt, observation.Stale)
	}
	if observation.LinkID != nycTrafficSampleLinkID || observation.Segment != "BE N Castle Hill Avenue - Griswold Ave" || observation.Borough != "Bronx" || !observation.SensorRecordPresent || !observation.ReadOnly || observation.RawDataRetained || observation.ReceiptSHA256 == "" {
		t.Fatalf("observation = %+v, want bounded read-only named Bronx sample", observation)
	}

	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	staleAt := retrievedAt.Add(7 * time.Minute)
	stale, err := parseNYCTrafficFeed([]byte(feed), staleAt, location)
	if err != nil {
		t.Fatalf("parseNYCTrafficFeed(stale sample) error = %v", err)
	}
	if !stale.Stale || stale.SourceUpdatedAt != observation.SourceUpdatedAt || stale.RetrievedAt != staleAt.UTC().Format(time.RFC3339) {
		t.Fatalf("stale observation = %+v, want actual source and retrieval times retained while stale", stale)
	}

	missing, err := parseNYCTrafficFeed([]byte("dataasof\tlinkid\tlinkname\tborough\n11/21/2026 09:07:04\t4616999\tOther synthetic segment\tBronx\n"), retrievedAt, location)
	if !errors.Is(err, ErrPublicObservationInvalid) || missing.SourceUpdatedAt != "" || missing.RetrievedAt != "" {
		t.Fatalf("missing selected segment = %+v, %v; want unavailable parse with no invented timestamps", missing, err)
	}
}
