package execution

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type tmdbLifePulseSyntheticTransport func(*http.Request) (*http.Response, error)

func (transport tmdbLifePulseSyntheticTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func tmdbLifePulseSyntheticResponse(request *http.Request, status int, contentType, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}
}

func TestTMDBLifePulseReleasesReaderMatchesInterestsLocally(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		mediaType  string
		path       string
		startParam string
		endParam   string
		body       string
		wantTitle  string
		wantDate   string
	}{
		{
			name: "movie", mediaType: "movie", path: "/3/discover/movie", startParam: "release_date.gte", endParam: "release_date.lte",
			body:      `{"page":1,"total_results":9,"results":[{"id":987,"adult":false,"title":"Synthetic Comet: The Movie","original_title":"Synthetic Comet","release_date":"2026-11-25"},{"id":988,"adult":false,"title":"Unrelated Film","original_title":"Other","release_date":"2026-11-26"}]}`,
			wantTitle: "Synthetic Comet: The Movie", wantDate: "2026-11-25",
		},
		{
			name: "tv", mediaType: "tv", path: "/3/discover/tv", startParam: "first_air_date.gte", endParam: "first_air_date.lte",
			body:      `{"page":1,"total_results":4,"results":[{"id":654,"adult":false,"name":"Synthetic Comet: The Series","original_name":"Synthetic Comet","first_air_date":"2026-11-27"},{"id":655,"adult":false,"name":"Unrelated Series","original_name":"Other","first_air_date":"2026-11-28"}]}`,
			wantTitle: "Synthetic Comet: The Series", wantDate: "2026-11-27",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := NewTMDBLifePulseReleasesReader("synthetic-tmdb-access-token")
			reader.httpClient = &http.Client{Transport: tmdbLifePulseSyntheticTransport(func(request *http.Request) (*http.Response, error) {
				if request.Method != http.MethodGet || request.URL.Scheme != "https" || request.URL.Host != "api.themoviedb.org" || request.URL.Path != test.path {
					t.Errorf("request target = %s %s, want fixed TMDB HTTPS discover endpoint", request.Method, request.URL.String())
				}
				query := request.URL.Query()
				if request.Header.Get("Authorization") != "Bearer synthetic-tmdb-access-token" || query.Get("region") != "US" ||
					query.Get(test.startParam) != "2026-11-20" || query.Get(test.endParam) != "2026-11-30" || query.Get("page") != "1" ||
					query.Get("include_adult") != "false" || query.Get("language") != "en-US" || query.Get("sort_by") == "" {
					t.Errorf("provider request = %s headers=%v, want bounded region/date scope and server-side token", request.URL.String(), request.Header)
				}
				if query.Has("query") || query.Has("keyword") || query.Has("with_people") || strings.Contains(request.URL.String(), "Synthetic Comet") || strings.Contains(request.URL.String(), "Boston family trip") {
					t.Errorf("request disclosed an interest or life context: %s", request.URL.String())
				}
				return tmdbLifePulseSyntheticResponse(request, http.StatusOK, "application/json; charset=utf-8", test.body), nil
			})}
			reader.now = func() time.Time { return time.Date(2026, time.November, 20, 10, 0, 0, 0, time.UTC) }
			result, err := reader.Search(context.Background(), LifePulseReleasesQuery{
				MediaType: test.mediaType, Region: "us", StartDate: "2026-11-20", EndDate: "2026-11-30",
				Topics: []LifePulseTopic{{Category: "entertainment", Term: "Synthetic Comet"}},
			})
			if err != nil {
				t.Fatalf("Search(%q) error = %v, want nil", test.mediaType, err)
			}
			if result.Provider != "TMDB API v3" || result.MediaType != test.mediaType || result.Region != "US" || result.RetrievedAt != "2026-11-20T10:00:00Z" ||
				result.ScannedCount != 2 || result.ProviderCount < result.ScannedCount || !result.Truncated || !result.ReadOnly || result.RawDataRetained || len(result.Releases) != 1 {
				t.Fatalf("bounded %s releases = %#v", test.mediaType, result)
			}
			release := result.Releases[0]
			wantPath := "/" + test.mediaType + "/"
			if release.Title != test.wantTitle || release.ReleaseDate != test.wantDate || release.MediaType != test.mediaType || release.URL != "https://www.themoviedb.org"+wantPath+strconv.FormatInt(release.ID, 10) ||
				len(release.MatchedTerms) != 1 || release.MatchedTerms[0] != "Synthetic Comet" {
				t.Errorf("normalized release = %#v, want local interest match and canonical TMDB link", release)
			}
		})
	}
}

func TestTMDBLifePulseReleasesRejectsInvalidQueriesAndResponses(t *testing.T) {
	t.Parallel()
	validQuery := LifePulseReleasesQuery{
		MediaType: "movie", Region: "US", StartDate: "2026-11-20", EndDate: "2026-11-30",
		Topics: []LifePulseTopic{{Category: "entertainment", Term: "Synthetic title"}},
	}
	for _, test := range []struct {
		name    string
		query   LifePulseReleasesQuery
		status  int
		content string
		body    string
		wantErr error
	}{
		{name: "invalid media type", query: LifePulseReleasesQuery{MediaType: "person", Region: "US", StartDate: "2026-11-20", EndDate: "2026-11-20", Topics: validQuery.Topics}, wantErr: ErrLifePulseReleasesQuery},
		{name: "invalid region", query: LifePulseReleasesQuery{MediaType: "movie", Region: "USA", StartDate: "2026-11-20", EndDate: "2026-11-20", Topics: validQuery.Topics}, wantErr: ErrLifePulseReleasesQuery},
		{name: "wide date range", query: LifePulseReleasesQuery{MediaType: "movie", Region: "US", StartDate: "2026-11-20", EndDate: "2026-12-21", Topics: validQuery.Topics}, wantErr: ErrLifePulseReleasesQuery},
		{name: "missing interests", query: LifePulseReleasesQuery{MediaType: "movie", Region: "US", StartDate: "2026-11-20", EndDate: "2026-11-21"}, wantErr: ErrLifePulseReleasesQuery},
		{name: "rate limited", query: validQuery, status: http.StatusTooManyRequests, content: "application/json", body: `{}`, wantErr: ErrLifePulseNewsRateLimited},
		{name: "wrong media type", query: validQuery, status: http.StatusOK, content: "text/plain", body: `{}`, wantErr: ErrLifePulseReleasesInvalid},
		{name: "wrong page", query: validQuery, status: http.StatusOK, content: "application/json", body: `{"page":2,"total_results":0,"results":[]}`, wantErr: ErrLifePulseReleasesInvalid},
		{name: "provider count smaller than results", query: validQuery, status: http.StatusOK, content: "application/json", body: `{"page":1,"total_results":0,"results":[{"id":1,"title":"Synthetic title","release_date":"2026-11-20"}]}`, wantErr: ErrLifePulseReleasesInvalid},
		{name: "empty results", query: validQuery, status: http.StatusOK, content: "application/json", body: `{"page":1,"total_results":0,"results":[]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := NewTMDBLifePulseReleasesReader("synthetic-token")
			reader.httpClient = &http.Client{Transport: tmdbLifePulseSyntheticTransport(func(request *http.Request) (*http.Response, error) {
				return tmdbLifePulseSyntheticResponse(request, test.status, test.content, test.body), nil
			})}
			result, err := reader.Search(context.Background(), test.query)
			if !errors.Is(err, test.wantErr) {
				t.Errorf("Search(%#v) error = %v, want %v", test.query, err, test.wantErr)
			}
			if err == nil && len(result.Releases) != 0 {
				t.Errorf("empty release response returned releases: %#v", result.Releases)
			}
		})
	}
}

func TestTMDBLifePulseReleasesReaderRejectsRedirectTargets(t *testing.T) {
	t.Parallel()
	var requested *url.URL
	reader := NewTMDBLifePulseReleasesReader("synthetic-token")
	reader.httpClient = &http.Client{Transport: tmdbLifePulseSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		copy := *request.URL
		requested = &copy
		return tmdbLifePulseSyntheticResponse(request, http.StatusFound, "text/plain", "redirect refusal"), nil
	})}
	query := LifePulseReleasesQuery{MediaType: "movie", Region: "US", StartDate: "2026-11-20", EndDate: "2026-11-30", Topics: []LifePulseTopic{{Category: "entertainment", Term: "Synthetic title"}}}
	_, err := reader.Search(context.Background(), query)
	if !errors.Is(err, ErrLifePulseReleasesUnavailable) || requested == nil || requested.Host != "api.themoviedb.org" {
		t.Fatalf("Search() redirect response error=%v requested=%v, want refusal at the official host", err, requested)
	}
}

func TestConfiguredTMDBLifePulseReleasesReaderFailsClosedWithoutToken(t *testing.T) {
	t.Setenv(lifePulseReleasesKeyEnv, "")
	if reader := NewConfiguredTMDBLifePulseReleasesReader(); reader != nil {
		t.Fatalf("configured release reader = %#v, want unavailable without a service token", reader)
	}
	t.Setenv(lifePulseReleasesKeyEnv, "synthetic-access-token")
	if reader := NewConfiguredTMDBLifePulseReleasesReader(); reader == nil {
		t.Fatal("configured release reader = nil, want key-gated synthetic reader")
	}
}
