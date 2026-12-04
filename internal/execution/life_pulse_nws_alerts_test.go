package execution

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type nwsAlertRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip nwsAlertRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestNWSActiveAlertsReadServiceReturnsBoundedOwnerSelectedStateAlerts(t *testing.T) {
	t.Parallel()
	const body = `{"features":[
{"id":"https://api.weather.gov/alerts/urn:oid:2.49.0.1.840.0.synthetic-001","properties":{"event":"Synthetic Winter Storm Warning","headline":"Synthetic winter storm warning for the coast","areaDesc":"Synthetic coastal counties","severity":"Severe","certainty":"Likely","urgency":"Immediate","status":"Actual","messageType":"Alert","sent":"2026-11-20T09:00:00-05:00","effective":"2026-11-20T09:00:00-05:00","expires":"2026-11-20T18:00:00-05:00","description":"DO NOT DISPLAY OR RETAIN THIS SYNTHETIC BODY"}},
{"id":"https://api.weather.gov/alerts/urn:oid:2.49.0.1.840.0.synthetic-exercise","properties":{"event":"Synthetic drill","areaDesc":"Synthetic county","severity":"Unknown","certainty":"Unknown","urgency":"Unknown","status":"Exercise","messageType":"Alert","sent":"2026-11-20T09:00:00Z","expires":"2026-11-20T18:00:00Z"}},
{"id":"https://api.weather.gov/alerts/urn:oid:2.49.0.1.840.0.synthetic-cancel","properties":{"event":"Synthetic cancellation","areaDesc":"Synthetic county","severity":"Minor","certainty":"Likely","urgency":"Future","status":"Actual","messageType":"Cancel","sent":"2026-11-20T09:00:00Z","expires":"2026-11-20T18:00:00Z"}}]}`
	client := &http.Client{Transport: nwsAlertRoundTripper(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Scheme != "https" || request.URL.Host != "api.weather.gov" || request.URL.Path != "/alerts/active" {
			t.Errorf("request = %s %s, want fixed HTTPS NWS active-alert endpoint", request.Method, request.URL)
		}
		if request.URL.Query().Get("area") != "WA" {
			t.Errorf("area query = %q, want explicitly selected WA", request.URL.Query().Get("area"))
		}
		if request.Header.Get("User-Agent") != publicObservationUserAgent {
			t.Errorf("User-Agent = %q, want %q", request.Header.Get("User-Agent"), publicObservationUserAgent)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/geo+json; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	reader := NewNWSActiveAlertsReadService()
	reader.httpClient = client
	reader.now = func() time.Time { return time.Date(2026, time.November, 20, 15, 0, 0, 0, time.UTC) }
	result, err := reader.Read(context.Background(), " wa ")
	if err != nil {
		t.Fatalf("Read(WA) error = %v, want nil", err)
	}
	if result.Provider != "National Weather Service" || result.Area != "WA" || result.RetrievedAt != "2026-11-20T15:00:00Z" || !result.ReadOnly || result.RawDataRetained || result.Truncated {
		t.Errorf("Read(WA) result metadata = %#v, want bounded read-only WA feed", result)
	}
	if len(result.Alerts) != 1 {
		t.Fatalf("Read(WA) alerts = %#v, want only one actual, current alert", result.Alerts)
	}
	alert := result.Alerts[0]
	if alert.Event != "Synthetic Winter Storm Warning" || alert.Headline != "Synthetic winter storm warning for the coast" || alert.Area != "Synthetic coastal counties" || alert.Severity != "Severe" || alert.Urgency != "Immediate" || alert.SentAt != "2026-11-20T14:00:00Z" || alert.ExpiresAt != "2026-11-20T23:00:00Z" || alert.SourceURL != "https://api.weather.gov/alerts/urn:oid:2.49.0.1.840.0.synthetic-001" {
		t.Errorf("Read(WA) alert = %#v, want normalized synthetic metadata and official source URL", alert)
	}
	encoded := fmt.Sprintf("%+v", result)
	if strings.Contains(encoded, "DO NOT DISPLAY") || strings.Contains(encoded, "description") {
		t.Errorf("Read(WA) result retained synthetic alert body: %s", encoded)
	}
}

func TestNWSActiveAlertsReadServiceValidatesAreaAndTreatsEmptyFeedAsSuccess(t *testing.T) {
	t.Parallel()
	requests := 0
	reader := NewNWSActiveAlertsReadService()
	reader.httpClient = &http.Client{Transport: nwsAlertRoundTripper(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.URL.Query().Get("area") != "DC" {
			t.Errorf("request area = %q, want DC", request.URL.Query().Get("area"))
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/geo+json"}}, Body: io.NopCloser(strings.NewReader(`{"features":[]}`))}, nil
	})}
	reader.now = func() time.Time { return time.Date(2026, time.November, 20, 15, 0, 0, 0, time.UTC) }
	for _, area := range []string{"", "US", "Washington", "WA%26area=CA", "ZZ"} {
		if _, err := reader.Read(context.Background(), area); !errors.Is(err, ErrNWSAlertAreaInvalid) {
			t.Errorf("Read(%q) error = %v, want ErrNWSAlertAreaInvalid", area, err)
		}
	}
	result, err := reader.Read(context.Background(), "dc")
	if err != nil || len(result.Alerts) != 0 || result.Area != "DC" || requests != 1 {
		t.Errorf("Read(DC) empty feed = %#v, %v, requests=%d; want a valid empty successful feed and one request", result, err, requests)
	}
}

func TestNWSActiveAlertsReadServiceRejectsInvalidResponsesAndCapsAlerts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		status      int
		contentType string
		body        string
		want        error
	}{
		{name: "redirect", status: http.StatusFound, contentType: "application/geo+json", body: `{"features":[]}`, want: ErrPublicObservationUnavailable},
		{name: "wrong content type", status: http.StatusOK, contentType: "text/html", body: `{"features":[]}`, want: ErrPublicObservationInvalid},
		{name: "malformed response", status: http.StatusOK, contentType: "application/geo+json", body: `not json`, want: ErrPublicObservationInvalid},
		{name: "missing features", status: http.StatusOK, contentType: "application/geo+json", body: `{}`, want: ErrPublicObservationInvalid},
		{name: "oversized response", status: http.StatusOK, contentType: "application/geo+json", body: strings.Repeat("x", nwsAlertsResponseLimit+1), want: ErrPublicObservationInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			reader := NewNWSActiveAlertsReadService()
			reader.httpClient = &http.Client{Transport: nwsAlertRoundTripper(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: test.status, Header: http.Header{"Content-Type": []string{test.contentType}}, Body: io.NopCloser(strings.NewReader(test.body))}, nil
			})}
			_, err := reader.Read(context.Background(), "NY")
			if !errors.Is(err, test.want) {
				t.Errorf("Read(NY) error = %v, want %v", err, test.want)
			}
		})
	}

	var features strings.Builder
	features.WriteString(`{"features":[`)
	for index := 0; index < nwsActiveAlertsLimit+1; index++ {
		if index > 0 {
			features.WriteByte(',')
		}
		features.WriteString(fmt.Sprintf(`{"id":"https://api.weather.gov/alerts/synthetic-%d","properties":{"event":"Synthetic alert %d","areaDesc":"Synthetic county","severity":"Minor","certainty":"Likely","urgency":"Future","status":"Actual","messageType":"Alert","sent":"2026-11-20T14:00:00Z","expires":"2026-11-20T23:00:00Z"}}`, index, index))
	}
	features.WriteString(`]}`)
	reader := NewNWSActiveAlertsReadService()
	reader.httpClient = &http.Client{Transport: nwsAlertRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/geo+json"}}, Body: io.NopCloser(strings.NewReader(features.String()))}, nil
	})}
	reader.now = func() time.Time { return time.Date(2026, time.November, 20, 15, 0, 0, 0, time.UTC) }
	result, err := reader.Read(context.Background(), "NY")
	if err != nil || len(result.Alerts) != nwsActiveAlertsLimit || !result.Truncated {
		t.Errorf("Read(NY) over-cap feed = %d alerts, truncated=%v, err=%v; want %d bounded alerts and truncated=true", len(result.Alerts), result.Truncated, err, nwsActiveAlertsLimit)
	}
}
