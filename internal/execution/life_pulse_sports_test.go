package execution

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type sportsSyntheticTransport func(*http.Request) (*http.Response, error)

func (transport sportsSyntheticTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func sportsSyntheticResponse(request *http.Request, status int, contentType, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}
}

func TestSportsDataIOLifePulseReaderMatchesSportsInterestsLocally(t *testing.T) {
	t.Parallel()
	const syntheticResponse = `[
{"GlobalSportsEventId":101,"Name":"Seattle Storm-Las Vegas Aces","StartDate":"2026-11-20T22:00:00","Status":"scheduled","StatusDescription":"Scheduled","Venue":{"Name":"Synthetic Arena"},"Participants":[{"Name":"Seattle Storm","Type":"team"},{"Name":"Las Vegas Aces","Type":"team"}]},
{"GlobalSportsEventId":102,"Name":"Chicago Sky-Dallas Wings","StartDate":"2026-11-20T23:00:00","Status":"scheduled","Participants":[{"Name":"Chicago Sky","Type":"team"},{"Name":"Dallas Wings","Type":"team"}]}
]`
	reader := NewSportsDataIOLifePulseSportsReader("synthetic-sports-key")
	reader.httpClient.Transport = sportsSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Path != "/basketball/usa-1/event-schedules/by-date/2026-11-20" {
			t.Errorf("request = %s %s, want the fixed date schedule path", request.Method, request.URL.Path)
		}
		if request.URL.Scheme != "https" || request.URL.Host != "global.sportsdata.io" || request.URL.RawQuery != "" || request.Header.Get("Ocp-Apim-Subscription-Key") != "synthetic-sports-key" {
			t.Errorf("provider request target/auth = %s query=%q key=%q, want fixed HTTPS host, no query, and server-side key", request.URL.String(), request.URL.RawQuery, request.Header.Get("Ocp-Apim-Subscription-Key"))
		}
		if strings.Contains(request.URL.String(), "Seattle") || strings.Contains(request.URL.String(), "synthetic interest") {
			t.Errorf("provider request leaked an owner interest: %s", request.URL.String())
		}
		return sportsSyntheticResponse(request, http.StatusOK, "application/json; charset=utf-8", syntheticResponse), nil
	})
	reader.now = func() time.Time { return time.Date(2026, time.November, 20, 9, 30, 0, 0, time.UTC) }
	result, err := reader.SearchSchedule(context.Background(), LifePulseSportsQuery{
		Sport: " Basketball ", Competition: "USA-1", Date: "2026-11-20",
		Topics: []LifePulseTopic{{Category: "sports", Term: "Seattle Storm"}, {Category: "politics", Term: "synthetic interest"}},
	})
	if err != nil {
		t.Fatalf("SearchSchedule() error = %v, want nil", err)
	}
	if result.Provider != "SportsDataIO Global Sports API" || result.AttributionURL != "https://sportsdata.io/global-api" || result.Sport != "basketball" || result.Competition != "usa-1" || result.Date != "2026-11-20" || result.RetrievedAt != "2026-11-20T09:30:00Z" || result.ScannedCount != 2 || result.Truncated || !result.ReadOnly || result.RawDataRetained || len(result.Topics) != 1 || len(result.Events) != 1 {
		t.Fatalf("bounded sports schedule = %#v", result)
	}
	event := result.Events[0]
	if event.EventID != 101 || event.Name != "Seattle Storm-Las Vegas Aces" || event.StartDate != "2026-11-20T22:00:00Z" || event.Venue != "Synthetic Arena" || len(event.Participants) != 2 || len(event.MatchedTerms) != 1 || event.MatchedTerms[0] != "Seattle Storm" {
		t.Errorf("matched event = %#v, want the bounded Seattle Storm fixture and its local reason", event)
	}
}

func TestSportsDataIOLifePulseReaderRejectsInvalidQueriesAndResponses(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		query  LifePulseSportsQuery
		status int
		type_  string
		body   string
		want   error
	}{
		{name: "missing sports interest", query: LifePulseSportsQuery{Sport: "basketball", Competition: "usa-1", Date: "2026-11-20", Topics: []LifePulseTopic{{Category: "politics", Term: "policy"}}}, status: http.StatusOK, type_: "application/json", body: `[]`, want: ErrLifePulseSportsQueryInvalid},
		{name: "path delimiter in sport", query: LifePulseSportsQuery{Sport: "../basketball", Competition: "usa-1", Date: "2026-11-20", Topics: []LifePulseTopic{{Category: "sports", Term: "Seattle Storm"}}}, status: http.StatusOK, type_: "application/json", body: `[]`, want: ErrLifePulseSportsQueryInvalid},
		{name: "invalid date", query: LifePulseSportsQuery{Sport: "basketball", Competition: "usa-1", Date: "2026/11/20", Topics: []LifePulseTopic{{Category: "sports", Term: "Seattle Storm"}}}, status: http.StatusOK, type_: "application/json", body: `[]`, want: ErrLifePulseSportsQueryInvalid},
		{name: "rate limited", query: validSportsQuery(), status: http.StatusTooManyRequests, type_: "application/json", body: `{}`, want: ErrLifePulseNewsRateLimited},
		{name: "unexpected media type", query: validSportsQuery(), status: http.StatusOK, type_: "text/plain", body: `[]`, want: ErrLifePulseSportsInvalid},
		{name: "null response", query: validSportsQuery(), status: http.StatusOK, type_: "application/json", body: `null`, want: ErrLifePulseSportsInvalid},
		{name: "invalid event timestamp", query: validSportsQuery(), status: http.StatusOK, type_: "application/json", body: `[{"GlobalSportsEventId":2,"Name":"Seattle Storm","StartDate":"unknown"}]`, want: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := NewSportsDataIOLifePulseSportsReader("synthetic-key")
			called := false
			reader.httpClient.Transport = sportsSyntheticTransport(func(request *http.Request) (*http.Response, error) {
				called = true
				return sportsSyntheticResponse(request, test.status, test.type_, test.body), nil
			})
			result, err := reader.SearchSchedule(context.Background(), test.query)
			if test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("SearchSchedule() error = %v, want %v", err, test.want)
			}
			if test.want == nil && err != nil {
				t.Errorf("SearchSchedule() error = %v, want nil after skipping invalid fixture", err)
			}
			if test.name == "invalid event timestamp" && (result.ScannedCount != 1 || len(result.Events) != 0) {
				t.Errorf("invalid provider event result = %#v, want scanned count 1 and no event", result)
			}
			if test.want == ErrLifePulseSportsQueryInvalid && called {
				t.Error("SearchSchedule() called the provider for an invalid query")
			}
		})
	}
}

func TestSportsDataIOLifePulseReaderDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()
	reader := NewSportsDataIOLifePulseSportsReader("synthetic-key")
	reader.httpClient.Transport = sportsSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		return sportsSyntheticResponse(request, http.StatusFound, "text/plain", "redirect refused"), nil
	})
	_, err := reader.SearchSchedule(context.Background(), validSportsQuery())
	if !errors.Is(err, ErrLifePulseSportsUnavailable) {
		t.Errorf("SearchSchedule() redirect error = %v, want unavailable", err)
	}
}

func TestNormalizeSportsDataIOScheduleTruncatesOnlyExcessMatches(t *testing.T) {
	t.Parallel()
	query := validSportsQuery()
	for _, test := range []struct {
		name      string
		eventName string
		wantCount int
		wantTrunc bool
	}{
		{name: "many unrelated events", eventName: "Other City Exhibition", wantCount: 0},
		{name: "more matches than the view allows", eventName: "Seattle Storm synthetic fixture", wantCount: lifePulseSportsEventLimit, wantTrunc: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := make([]sportsDataIOEvent, 101)
			for index := range payload {
				payload[index] = sportsDataIOEvent{EventID: int64(index + 1), Name: test.eventName, StartDate: "2026-11-20T20:00:00"}
			}
			result, err := normalizeSportsDataIOSchedule(payload, query, time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatalf("normalizeSportsDataIOSchedule() error = %v, want nil", err)
			}
			if result.ScannedCount != 101 || len(result.Events) != test.wantCount || result.Truncated != test.wantTrunc {
				t.Errorf("normalizeSportsDataIOSchedule() scanned=%d events=%d truncated=%v, want scanned=101 events=%d truncated=%v", result.ScannedCount, len(result.Events), result.Truncated, test.wantCount, test.wantTrunc)
			}
		})
	}
}

func TestConfiguredSportsDataIOLifePulseReaderRequiresServiceKey(t *testing.T) {
	t.Setenv(lifePulseSportsKeyEnvironment, "")
	if reader := NewConfiguredSportsDataIOLifePulseSportsReader(); reader != nil {
		t.Fatalf("unconfigured reader = %#v, want nil", reader)
	}
	t.Setenv(lifePulseSportsKeyEnvironment, "synthetic-key")
	if _, ok := NewConfiguredSportsDataIOLifePulseSportsReader().(*SportsDataIOLifePulseSportsReader); !ok {
		t.Fatal("configured reader does not have the SportsDataIO implementation")
	}
}

func validSportsQuery() LifePulseSportsQuery {
	return LifePulseSportsQuery{
		Sport: "basketball", Competition: "usa-1", Date: "2026-11-20",
		Topics: []LifePulseTopic{{Category: "sports", Term: "Seattle Storm"}},
	}
}
