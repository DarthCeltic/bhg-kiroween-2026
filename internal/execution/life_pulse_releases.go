package execution

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	lifePulseReleasesEndpoint      = "https://api.themoviedb.org/3"
	lifePulseReleasesTimeout       = 15 * time.Second
	lifePulseReleasesResponseLimit = 2 << 20
	lifePulseReleasesResultLimit   = 100
	lifePulseReleasesKeyEnv        = "BHG_TMDB_API_READ_ACCESS_TOKEN"
)

var (
	ErrLifePulseReleasesQuery       = errors.New("Life Pulse release query is invalid")
	ErrLifePulseReleasesUnavailable = errors.New("Life Pulse release source is unavailable")
	ErrLifePulseReleasesInvalid     = errors.New("Life Pulse release response is invalid")
)

// LifePulseReleasesQuery carries only an owner-selected media type, region,
// date window, and local matching phrases. Phrases are never sent to TMDB.
type LifePulseReleasesQuery struct {
	MediaType string           `json:"mediaType"`
	Region    string           `json:"region"`
	StartDate string           `json:"startDate"`
	EndDate   string           `json:"endDate"`
	Topics    []LifePulseTopic `json:"topics"`
}

type LifePulseRelease struct {
	ID           int64    `json:"id"`
	MediaType    string   `json:"mediaType"`
	Title        string   `json:"title"`
	ReleaseDate  string   `json:"releaseDate"`
	URL          string   `json:"url"`
	MatchedTerms []string `json:"matchedTerms"`
}

type LifePulseReleasesResult struct {
	Provider        string             `json:"provider"`
	Attribution     string             `json:"attribution"`
	AttributionURL  string             `json:"attributionUrl"`
	RetrievedAt     string             `json:"retrievedAt"`
	MediaType       string             `json:"mediaType"`
	Region          string             `json:"region"`
	StartDate       string             `json:"startDate"`
	EndDate         string             `json:"endDate"`
	Topics          []LifePulseTopic   `json:"topics"`
	Releases        []LifePulseRelease `json:"releases"`
	ScannedCount    int                `json:"scannedCount"`
	ProviderCount   int                `json:"providerCount"`
	Truncated       bool               `json:"truncated"`
	ReadOnly        bool               `json:"readOnly"`
	RawDataRetained bool               `json:"rawDataRetained"`
}

type LifePulseReleasesReader interface {
	Search(context.Context, LifePulseReleasesQuery) (LifePulseReleasesResult, error)
}

type TMDBLifePulseReleasesReader struct {
	httpClient  *http.Client
	accessToken string
	now         func() time.Time
	endpoint    string
}

type tmdbReleasePage struct {
	Page         int `json:"page"`
	TotalResults int `json:"total_results"`
	Results      []struct {
		ID            int64  `json:"id"`
		Adult         bool   `json:"adult"`
		Title         string `json:"title"`
		OriginalTitle string `json:"original_title"`
		Name          string `json:"name"`
		OriginalName  string `json:"original_name"`
		ReleaseDate   string `json:"release_date"`
		FirstAirDate  string `json:"first_air_date"`
	} `json:"results"`
}

func NewTMDBLifePulseReleasesReader(accessToken string) *TMDBLifePulseReleasesReader {
	return &TMDBLifePulseReleasesReader{
		httpClient:  publicObservationClient(lifePulseReleasesTimeout),
		accessToken: strings.TrimSpace(accessToken),
		now:         func() time.Time { return time.Now().UTC() },
		endpoint:    lifePulseReleasesEndpoint,
	}
}

// NewConfiguredTMDBLifePulseReleasesReader reads its optional service token
// only in the execution plane. An absent token leaves the source unavailable.
func NewConfiguredTMDBLifePulseReleasesReader() LifePulseReleasesReader {
	accessToken := strings.TrimSpace(os.Getenv(lifePulseReleasesKeyEnv))
	if accessToken == "" {
		return nil
	}
	return NewTMDBLifePulseReleasesReader(accessToken)
}

func (reader *TMDBLifePulseReleasesReader) Search(ctx context.Context, query LifePulseReleasesQuery) (LifePulseReleasesResult, error) {
	if reader == nil || reader.httpClient == nil || reader.now == nil || reader.accessToken == "" || ctx == nil || ctx.Err() != nil {
		return LifePulseReleasesResult{}, ErrLifePulseReleasesUnavailable
	}
	cleanQuery, err := normalizeLifePulseReleasesQuery(query)
	if err != nil {
		return LifePulseReleasesResult{}, err
	}
	endpoint, err := url.Parse(reader.endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host != "api.themoviedb.org" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.Path != "/3" {
		return LifePulseReleasesResult{}, ErrLifePulseReleasesUnavailable
	}
	endpoint.Path += "/discover/" + cleanQuery.MediaType
	params := endpoint.Query()
	params.Set("include_adult", "false")
	params.Set("language", "en-US")
	params.Set("page", "1")
	params.Set("region", cleanQuery.Region)
	dateField, sortField := "release_date", "release_date.asc"
	if cleanQuery.MediaType == "tv" {
		dateField, sortField = "first_air_date", "first_air_date.asc"
	}
	params.Set(dateField+".gte", cleanQuery.StartDate)
	params.Set(dateField+".lte", cleanQuery.EndDate)
	params.Set("sort_by", sortField)
	endpoint.RawQuery = params.Encode()
	requestCtx, cancel := context.WithTimeout(ctx, lifePulseReleasesTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return LifePulseReleasesResult{}, ErrLifePulseReleasesUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	request.Header.Set("Authorization", "Bearer "+reader.accessToken)
	response, err := reader.httpClient.Do(request)
	if err != nil {
		return LifePulseReleasesResult{}, publicTransportError(nil, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return LifePulseReleasesResult{}, ErrLifePulseNewsRateLimited
	}
	if response.StatusCode != http.StatusOK {
		return LifePulseReleasesResult{}, ErrLifePulseReleasesUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return LifePulseReleasesResult{}, ErrLifePulseReleasesInvalid
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, lifePulseReleasesResponseLimit+1))
	if err != nil || len(body) == 0 || len(body) > lifePulseReleasesResponseLimit {
		return LifePulseReleasesResult{}, ErrLifePulseReleasesInvalid
	}
	var payload tmdbReleasePage
	if err := json.Unmarshal(body, &payload); err != nil || payload.Page != 1 || payload.TotalResults < 0 || payload.Results == nil || len(payload.Results) > lifePulseReleasesResultLimit || payload.TotalResults < len(payload.Results) {
		return LifePulseReleasesResult{}, ErrLifePulseReleasesInvalid
	}
	return normalizeTMDBLifePulseReleases(payload, cleanQuery, reader.now().UTC())
}

func normalizeLifePulseReleasesQuery(query LifePulseReleasesQuery) (LifePulseReleasesQuery, error) {
	mediaType := strings.ToLower(strings.TrimSpace(query.MediaType))
	if mediaType != "movie" && mediaType != "tv" {
		return LifePulseReleasesQuery{}, ErrLifePulseReleasesQuery
	}
	region := strings.ToUpper(strings.TrimSpace(query.Region))
	if len(region) != 2 || region[0] < 'A' || region[0] > 'Z' || region[1] < 'A' || region[1] > 'Z' {
		return LifePulseReleasesQuery{}, ErrLifePulseReleasesQuery
	}
	startDate, err := time.Parse("2006-01-02", strings.TrimSpace(query.StartDate))
	if err != nil || startDate.Format("2006-01-02") != strings.TrimSpace(query.StartDate) {
		return LifePulseReleasesQuery{}, ErrLifePulseReleasesQuery
	}
	endDate, err := time.Parse("2006-01-02", strings.TrimSpace(query.EndDate))
	if err != nil || endDate.Format("2006-01-02") != strings.TrimSpace(query.EndDate) || endDate.Before(startDate) || endDate.Sub(startDate) > 30*24*time.Hour {
		return LifePulseReleasesQuery{}, ErrLifePulseReleasesQuery
	}
	topics, _, err := normalizeLifePulseTopics(query.Topics)
	if err != nil {
		return LifePulseReleasesQuery{}, ErrLifePulseReleasesQuery
	}
	return LifePulseReleasesQuery{MediaType: mediaType, Region: region, StartDate: startDate.Format("2006-01-02"), EndDate: endDate.Format("2006-01-02"), Topics: topics}, nil
}

func normalizeTMDBLifePulseReleases(payload tmdbReleasePage, query LifePulseReleasesQuery, retrievedAt time.Time) (LifePulseReleasesResult, error) {
	releases := make([]LifePulseRelease, 0, min(len(payload.Results), lifePulseReleasesResultLimit))
	truncated := payload.TotalResults > len(payload.Results)
	for _, candidate := range payload.Results {
		release, ok := normalizeTMDBLifePulseRelease(candidate, query)
		if !ok {
			continue
		}
		if len(releases) == lifePulseReleasesResultLimit {
			truncated = true
			continue
		}
		releases = append(releases, release)
	}
	return LifePulseReleasesResult{
		Provider: "TMDB API v3", Attribution: "TMDB", AttributionURL: "https://developer.themoviedb.org/docs/faq",
		RetrievedAt: retrievedAt.UTC().Truncate(time.Second).Format(time.RFC3339), MediaType: query.MediaType, Region: query.Region,
		StartDate: query.StartDate, EndDate: query.EndDate, Topics: query.Topics, Releases: releases,
		ScannedCount: len(payload.Results), ProviderCount: payload.TotalResults, Truncated: truncated, ReadOnly: true, RawDataRetained: false,
	}, nil
}

func normalizeTMDBLifePulseRelease(candidate struct {
	ID            int64  `json:"id"`
	Adult         bool   `json:"adult"`
	Title         string `json:"title"`
	OriginalTitle string `json:"original_title"`
	Name          string `json:"name"`
	OriginalName  string `json:"original_name"`
	ReleaseDate   string `json:"release_date"`
	FirstAirDate  string `json:"first_air_date"`
}, query LifePulseReleasesQuery) (LifePulseRelease, bool) {
	if candidate.ID < 1 || candidate.Adult {
		return LifePulseRelease{}, false
	}
	title, originalTitle, rawDate, path := candidate.Title, candidate.OriginalTitle, candidate.ReleaseDate, "movie"
	if query.MediaType == "tv" {
		title, originalTitle, rawDate, path = candidate.Name, candidate.OriginalName, candidate.FirstAirDate, "tv"
	}
	title = boundedLifePulseSportsText(title, 180)
	originalTitle = boundedLifePulseSportsText(originalTitle, 180)
	date, err := time.Parse("2006-01-02", strings.TrimSpace(rawDate))
	if title == "" || err != nil || date.Format("2006-01-02") != rawDate || rawDate < query.StartDate || rawDate > query.EndDate {
		return LifePulseRelease{}, false
	}
	searchText := strings.ToLower(title + " " + originalTitle)
	matchedTerms := make([]string, 0, len(query.Topics))
	for _, topic := range query.Topics {
		if strings.Contains(searchText, strings.ToLower(topic.Term)) {
			matchedTerms = append(matchedTerms, topic.Term)
		}
	}
	if len(matchedTerms) == 0 {
		return LifePulseRelease{}, false
	}
	return LifePulseRelease{
		ID: candidate.ID, MediaType: query.MediaType, Title: title, ReleaseDate: rawDate,
		URL: "https://www.themoviedb.org/" + path + "/" + strconv.FormatInt(candidate.ID, 10), MatchedTerms: matchedTerms,
	}, true
}
