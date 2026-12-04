package execution

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSportsDataIOLifePulseResultsMatchesSportsInterestsLocally(t *testing.T) {
	t.Parallel()
	const syntheticResponse = `[
{"GlobalSportsEventId":201,"Name":"Seattle Storm-Las Vegas Aces","StartDate":"2026-11-20T22:00:00Z","Status":"closed","StatusDescription":"Final","Participants":[
{"Name":"Seattle Storm","Type":"team","Results":{"Score":91,"ScoreFinal":91,"Periods":[{"Name":"1st Quarter","Type":"quarter","Order":1,"Score":23},{"Name":"2nd Quarter","Type":"quarter","Order":2,"Score":20}]}},
{"Name":"Las Vegas Aces","Type":"team","Results":{"Score":87,"ScoreFinal":87,"Periods":[{"Name":"1st Quarter","Type":"quarter","Order":1,"Score":18}]}}]},
{"GlobalSportsEventId":202,"Name":"Chicago Sky-Dallas Wings","StartDate":"2026-11-20T23:00:00Z","Participants":[{"Name":"Chicago Sky","Results":{"Score":74}}]}
]`
	for _, mode := range []string{"final", "live"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			reader := NewSportsDataIOLifePulseSportsReader("synthetic-sports-key")
			reader.httpClient.Transport = sportsSyntheticTransport(func(request *http.Request) (*http.Response, error) {
				wantEndpoint := "/basketball/usa-1/event-results/by-date/2026-11-20"
				if mode == "live" {
					wantEndpoint = "/basketball/usa-1/event-results-live/by-date/2026-11-20"
				}
				if request.Method != http.MethodGet || request.URL.Path != wantEndpoint {
					t.Errorf("request = %s %s, want documented %s endpoint", request.Method, request.URL.Path, mode)
				}
				if request.URL.Scheme != "https" || request.URL.Host != "global.sportsdata.io" || request.URL.RawQuery != "" || request.Header.Get("Ocp-Apim-Subscription-Key") != "synthetic-sports-key" {
					t.Errorf("provider target/auth = %s query=%q key=%q, want fixed HTTPS host, no query, and server-side key", request.URL.String(), request.URL.RawQuery, request.Header.Get("Ocp-Apim-Subscription-Key"))
				}
				if strings.Contains(request.URL.String(), "Seattle") || strings.Contains(request.URL.String(), "synthetic interest") {
					t.Errorf("provider request leaked an owner interest: %s", request.URL.String())
				}
				return sportsSyntheticResponse(request, http.StatusOK, "application/json; charset=utf-8", syntheticResponse), nil
			})
			reader.now = func() time.Time { return time.Date(2026, time.November, 20, 9, 30, 0, 0, time.UTC) }
			result, err := reader.SearchResults(context.Background(), LifePulseSportsResultsQuery{
				Sport: " Basketball ", Competition: "USA-1", Date: "2026-11-20", Mode: mode,
				Topics: []LifePulseTopic{{Category: "sports", Term: "Seattle Storm"}, {Category: "politics", Term: "synthetic interest"}},
			})
			if err != nil {
				t.Fatalf("SearchResults() error = %v, want nil", err)
			}
			if result.Provider != "SportsDataIO Global Sports API" || result.AttributionURL != "https://sportsdata.io/global-api" || result.Sport != "basketball" || result.Competition != "usa-1" || result.Date != "2026-11-20" || result.Mode != mode || result.RetrievedAt != "2026-11-20T09:30:00Z" || result.ScannedCount != 2 || result.Truncated || !result.ReadOnly || result.RawDataRetained || len(result.Topics) != 1 || len(result.Events) != 1 {
				t.Fatalf("bounded sports results = %#v", result)
			}
			event := result.Events[0]
			if event.EventID != 201 || event.Name != "Seattle Storm-Las Vegas Aces" || event.StartDate != "2026-11-20T22:00:00Z" || event.StatusLabel != "Final" || len(event.Participants) != 2 || len(event.MatchedTerms) != 1 || event.MatchedTerms[0] != "Seattle Storm" {
				t.Fatalf("matched result event = %#v, want bounded synthetic fixture and local match reason", event)
			}
			homeScore := event.Participants[0]
			if homeScore.Name != "Seattle Storm" || homeScore.Score == nil || *homeScore.Score != 91 || homeScore.ScoreLabel != "Final" || len(homeScore.Periods) != 2 || homeScore.Periods[0].Name != "1st Quarter" || homeScore.Periods[0].Score == nil || *homeScore.Periods[0].Score != 23 {
				t.Errorf("first synthetic participant score = %#v", homeScore)
			}
		})
	}
}

func TestSportsDataIOLifePulseResultsRejectsInvalidQueriesAndResponses(t *testing.T) {
	t.Parallel()
	validQuery := validSportsResultsQuery("final")
	for _, test := range []struct {
		name   string
		query  LifePulseSportsResultsQuery
		status int
		type_  string
		body   string
		want   error
	}{
		{name: "missing mode", query: LifePulseSportsResultsQuery{Sport: "basketball", Competition: "usa-1", Date: "2026-11-20", Topics: validQuery.Topics}, status: http.StatusOK, type_: "application/json", body: `[]`, want: ErrLifePulseSportsQueryInvalid},
		{name: "unsupported mode", query: LifePulseSportsResultsQuery{Sport: "basketball", Competition: "usa-1", Date: "2026-11-20", Mode: "schedule", Topics: validQuery.Topics}, status: http.StatusOK, type_: "application/json", body: `[]`, want: ErrLifePulseSportsQueryInvalid},
		{name: "path delimiter in competition", query: LifePulseSportsResultsQuery{Sport: "basketball", Competition: "../usa-1", Date: "2026-11-20", Mode: "final", Topics: validQuery.Topics}, status: http.StatusOK, type_: "application/json", body: `[]`, want: ErrLifePulseSportsQueryInvalid},
		{name: "missing sports interest", query: LifePulseSportsResultsQuery{Sport: "basketball", Competition: "usa-1", Date: "2026-11-20", Mode: "live", Topics: []LifePulseTopic{{Category: "politics", Term: "policy"}}}, status: http.StatusOK, type_: "application/json", body: `[]`, want: ErrLifePulseSportsQueryInvalid},
		{name: "rate limited", query: validQuery, status: http.StatusTooManyRequests, type_: "application/json", body: `{}`, want: ErrLifePulseNewsRateLimited},
		{name: "unexpected media type", query: validQuery, status: http.StatusOK, type_: "text/plain", body: `[]`, want: ErrLifePulseSportsInvalid},
		{name: "null response", query: validQuery, status: http.StatusOK, type_: "application/json", body: `null`, want: ErrLifePulseSportsInvalid},
		{name: "invalid event timestamp", query: validQuery, status: http.StatusOK, type_: "application/json", body: `[{"GlobalSportsEventId":2,"Name":"Seattle Storm","StartDate":"unknown"}]`, want: nil},
		{name: "no participant score data", query: validQuery, status: http.StatusOK, type_: "application/json", body: `[{"GlobalSportsEventId":2,"Name":"Seattle Storm","StartDate":"2026-11-20T20:00:00Z","Participants":[{"Name":"Seattle Storm","Results":{}}]}]`, want: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := NewSportsDataIOLifePulseSportsReader("synthetic-key")
			called := false
			reader.httpClient.Transport = sportsSyntheticTransport(func(request *http.Request) (*http.Response, error) {
				called = true
				return sportsSyntheticResponse(request, test.status, test.type_, test.body), nil
			})
			result, err := reader.SearchResults(context.Background(), test.query)
			if test.want != nil && !errors.Is(err, test.want) {
				t.Errorf("SearchResults() error = %v, want %v", err, test.want)
			}
			if test.want == nil && err != nil {
				t.Errorf("SearchResults() error = %v, want nil after safely skipping incomplete fixtures", err)
			}
			if test.name == "invalid event timestamp" || test.name == "no participant score data" {
				if result.ScannedCount != 1 || len(result.Events) != 0 {
					t.Errorf("incomplete provider event result = %#v, want scanned count 1 and no event", result)
				}
			}
			if test.want == ErrLifePulseSportsQueryInvalid && called {
				t.Error("SearchResults() called the provider for an invalid query")
			}
		})
	}
}

func TestSportsDataIOLifePulseResultsDoesNotFollowRedirects(t *testing.T) {
	t.Parallel()
	reader := NewSportsDataIOLifePulseSportsReader("synthetic-key")
	reader.httpClient.Transport = sportsSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		return sportsSyntheticResponse(request, http.StatusFound, "text/plain", "redirect refused"), nil
	})
	_, err := reader.SearchResults(context.Background(), validSportsResultsQuery("live"))
	if !errors.Is(err, ErrLifePulseSportsUnavailable) {
		t.Errorf("SearchResults() redirect error = %v, want unavailable", err)
	}
}

func TestNormalizeSportsDataIOResultsTruncatesOnlyExcessMatches(t *testing.T) {
	t.Parallel()
	query := validSportsResultsQuery("final")
	var score = 2
	for _, test := range []struct {
		name      string
		eventName string
		wantCount int
		wantTrunc bool
	}{
		{name: "many unrelated events", eventName: "Other City Exhibition", wantCount: 0},
		{name: "more matches than the view allows", eventName: "Seattle Storm synthetic fixture", wantCount: lifePulseSportsResultsEventLimit, wantTrunc: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := make([]sportsDataIOScoreEvent, 101)
			for index := range payload {
				candidate := sportsDataIOScoreEvent{EventID: int64(index + 1), Name: test.eventName, StartDate: "2026-11-20T20:00:00Z"}
				participantName := "Seattle Storm"
				if test.name == "many unrelated events" {
					participantName = "Synthetic Comets"
				}
				participant := sportsDataIOScoreParticipant{Name: participantName}
				participant.Results.Score = &score
				candidate.Participants = []sportsDataIOScoreParticipant{participant}
				payload[index] = candidate
			}
			result, err := normalizeSportsDataIOResults(payload, query, time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatalf("normalizeSportsDataIOResults() error = %v, want nil", err)
			}
			if result.ScannedCount != 101 || len(result.Events) != test.wantCount || result.Truncated != test.wantTrunc {
				t.Errorf("normalizeSportsDataIOResults() scanned=%d events=%d truncated=%v, want scanned=101 events=%d truncated=%v", result.ScannedCount, len(result.Events), result.Truncated, test.wantCount, test.wantTrunc)
			}
		})
	}
}

func validSportsResultsQuery(mode string) LifePulseSportsResultsQuery {
	return LifePulseSportsResultsQuery{
		Sport: "basketball", Competition: "usa-1", Date: "2026-11-20", Mode: mode,
		Topics: []LifePulseTopic{{Category: "sports", Term: "Seattle Storm"}},
	}
}
