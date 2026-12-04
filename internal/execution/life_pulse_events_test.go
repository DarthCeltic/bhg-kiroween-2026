package execution

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type ticketmasterSyntheticTransport func(*http.Request) (*http.Response, error)

func (transport ticketmasterSyntheticTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func ticketmasterSyntheticResponse(request *http.Request, status int, contentType, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}
}

func TestTicketmasterLifePulseEventsReaderMatchesInterestLocally(t *testing.T) {
	t.Parallel()
	const syntheticResponse = `{"_embedded":{"events":[
{"id":"synthetic-101","name":"Synthetic Comet City Concert","url":"https://www.ticketmaster.com/event/synthetic-101?campaign=private","dates":{"start":{"localDate":"2026-11-25","localTime":"19:30:00","timezone":"America/New_York"}},"_embedded":{"venues":[{"name":"Synthetic Civic Hall","city":{"name":"Boston"}}],"attractions":[{"name":"The Synthetic Comets"}]}},
{"id":"synthetic-102","name":"Unrelated Synthetic Comedy Night","url":"https://www.ticketmaster.com/event/synthetic-102","dates":{"start":{"localDate":"2026-11-26"}},"_embedded":{"attractions":[{"name":"Other Performer"}]}}
]},"page":{"size":2,"totalElements":8,"totalPages":4,"number":0}}`
	reader := NewTicketmasterLifePulseEventsReader("synthetic-ticketmaster-key")
	reader.httpClient = &http.Client{Transport: ticketmasterSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Scheme != "https" || request.URL.Host != "app.ticketmaster.com" || request.URL.Path != "/discovery/v2/events.json" {
			t.Errorf("request target = %s %s, want fixed Ticketmaster HTTPS events endpoint", request.Method, request.URL.String())
		}
		query := request.URL.Query()
		if query.Get("city") != "Boston" || query.Get("countryCode") != "US" || query.Get("startDateTime") != "2026-11-20T00:00:00Z" ||
			query.Get("endDateTime") != "2026-11-30T23:59:59Z" || query.Get("size") != "200" || query.Get("page") != "0" || query.Get("sort") != "date,asc" ||
			query.Get("includeTest") != "no" || query.Get("includeTBA") != "no" || query.Get("includeTBD") != "no" || query.Get("apikey") != "synthetic-ticketmaster-key" {
			t.Errorf("provider query = %v, want the bounded explicit city/date read and server key", query)
		}
		if query.Has("keyword") || query.Has("interest") || query.Has("context") || strings.Contains(request.URL.String(), "Synthetic Comets") ||
			strings.Contains(request.URL.String(), "Boston family trip") {
			t.Errorf("request disclosed an interest or life context: %s", request.URL.String())
		}
		return ticketmasterSyntheticResponse(request, http.StatusOK, "application/json; charset=utf-8", syntheticResponse), nil
	})}
	reader.now = func() time.Time { return time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC) }
	result, err := reader.Search(context.Background(), LifePulseEventsQuery{
		City: " Boston ", CountryCode: "us", StartDate: "2026-11-20", EndDate: "2026-11-30",
		Topics: []LifePulseTopic{{Category: "entertainment", Term: "The Synthetic Comets"}},
	})
	if err != nil {
		t.Fatalf("Search() error = %v, want nil", err)
	}
	if result.Provider != "Ticketmaster Discovery API v2" || result.City != "Boston" || result.CountryCode != "US" || result.StartDate != "2026-11-20" || result.EndDate != "2026-11-30" ||
		result.RetrievedAt != "2026-11-20T10:00:00Z" || result.ScannedCount != 2 || result.ProviderCount != 8 || !result.Truncated ||
		!result.ReadOnly || result.RawDataRetained || len(result.Events) != 1 {
		t.Fatalf("bounded event result = %#v", result)
	}
	event := result.Events[0]
	if event.ID != "synthetic-101" || event.URL != "https://www.ticketmaster.com/event/synthetic-101" || event.LocalDate != "2026-11-25" || event.LocalTime != "19:30" ||
		event.Timezone != "America/New_York" || event.Venue != "Synthetic Civic Hall" || event.City != "Boston" || len(event.Attractions) != 1 ||
		len(event.MatchedTerms) != 1 || event.MatchedTerms[0] != "The Synthetic Comets" {
		t.Errorf("normalized event = %#v", event)
	}
	encoded, err := json.Marshal(result)
	if err != nil || strings.Contains(string(encoded), "synthetic-ticketmaster-key") || strings.Contains(string(encoded), "Boston family trip") {
		t.Errorf("response serialization leaked service credentials or unselected context: %s, %v", encoded, err)
	}
}

func TestTicketmasterLifePulseEventsReaderRejectsInvalidQueriesAndResponses(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		query   LifePulseEventsQuery
		status  int
		content string
		body    string
		wantErr error
	}{
		{name: "missing topic", query: LifePulseEventsQuery{City: "Boston", CountryCode: "US", StartDate: "2026-11-20", EndDate: "2026-11-21"}, wantErr: ErrLifePulseEventsQuery},
		{name: "invalid city", query: LifePulseEventsQuery{City: "Boston&city=Other", CountryCode: "US", StartDate: "2026-11-20", EndDate: "2026-11-21", Topics: []LifePulseTopic{{Category: "entertainment", Term: "Comets"}}}, wantErr: ErrLifePulseEventsQuery},
		{name: "too wide date range", query: LifePulseEventsQuery{City: "Boston", CountryCode: "US", StartDate: "2026-11-20", EndDate: "2026-12-21", Topics: []LifePulseTopic{{Category: "entertainment", Term: "Comets"}}}, wantErr: ErrLifePulseEventsQuery},
		{name: "rate limited", query: validSyntheticLifePulseEventsQuery(), status: http.StatusTooManyRequests, content: "application/json", body: `{}`, wantErr: ErrLifePulseNewsRateLimited},
		{name: "wrong media type", query: validSyntheticLifePulseEventsQuery(), status: http.StatusOK, content: "text/plain", body: `{}`, wantErr: ErrLifePulseEventsInvalid},
		{name: "events missing with nonzero count", query: validSyntheticLifePulseEventsQuery(), status: http.StatusOK, content: "application/json", body: `{"page":{"size":0,"totalElements":2,"number":0}}`, wantErr: ErrLifePulseEventsInvalid},
		{name: "page exceeds request", query: validSyntheticLifePulseEventsQuery(), status: http.StatusOK, content: "application/json", body: `{"_embedded":{"events":[]},"page":{"size":201,"totalElements":0,"number":0}}`, wantErr: ErrLifePulseEventsInvalid},
		{name: "empty event set", query: validSyntheticLifePulseEventsQuery(), status: http.StatusOK, content: "application/json", body: `{"page":{"size":0,"totalElements":0,"number":0}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := NewTicketmasterLifePulseEventsReader("synthetic-key")
			reader.httpClient = &http.Client{Transport: ticketmasterSyntheticTransport(func(request *http.Request) (*http.Response, error) {
				return ticketmasterSyntheticResponse(request, test.status, test.content, test.body), nil
			})}
			result, err := reader.Search(context.Background(), test.query)
			if !errors.Is(err, test.wantErr) {
				t.Errorf("Search() error = %v, want %v", err, test.wantErr)
			}
			if err == nil && len(result.Events) != 0 {
				t.Errorf("empty response returned events: %#v", result.Events)
			}
		})
	}
}

func TestTicketmasterLifePulseEventsReaderRejectsRedirectTargets(t *testing.T) {
	t.Parallel()
	var requested *url.URL
	reader := NewTicketmasterLifePulseEventsReader("synthetic-key")
	reader.httpClient = &http.Client{Transport: ticketmasterSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		copy := *request.URL
		requested = &copy
		return ticketmasterSyntheticResponse(request, http.StatusFound, "text/plain", "redirect refusal"), nil
	})}
	_, err := reader.Search(context.Background(), validSyntheticLifePulseEventsQuery())
	if !errors.Is(err, ErrLifePulseEventsUnavailable) || requested == nil || requested.Host != "app.ticketmaster.com" {
		t.Fatalf("redirect response error=%v requested=%v, want refusal at official host", err, requested)
	}
}

func TestConfiguredTicketmasterLifePulseEventsReaderFailsClosedWithoutKey(t *testing.T) {
	t.Setenv(lifePulseEventsKeyEnv, "")
	if reader := NewConfiguredTicketmasterLifePulseEventsReader(); reader != nil {
		t.Fatalf("reader = %#v, want unavailable without configured key", reader)
	}
	t.Setenv(lifePulseEventsKeyEnv, "synthetic-service-key")
	if reader := NewConfiguredTicketmasterLifePulseEventsReader(); reader == nil {
		t.Fatal("configured reader = nil, want key-gated synthetic reader")
	}
}

func TestSafeTicketmasterEventURLRejectsUntrustedTargets(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"http://www.ticketmaster.com/event/1", "https://ticketmaster.com.evil.invalid/event/1", "https://user@www.ticketmaster.com/event/1",
		"https://www.ticketmaster.com:444/event/1",
		"javascript:alert(1)",
	} {
		if _, ok := safeTicketmasterEventURL(raw); ok {
			t.Errorf("safeTicketmasterEventURL(%q) accepted an unsafe URL", raw)
		}
	}
}

func validSyntheticLifePulseEventsQuery() LifePulseEventsQuery {
	return LifePulseEventsQuery{
		City: "Boston", CountryCode: "US", StartDate: "2026-11-20", EndDate: "2026-11-30",
		Topics: []LifePulseTopic{{Category: "entertainment", Term: "Synthetic Comets"}},
	}
}
