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
	"regexp"
	"strings"
	"time"
)

const (
	lifePulseSportsEndpoint       = "https://global.sportsdata.io"
	lifePulseSportsTimeout        = 15 * time.Second
	lifePulseSportsResponseLimit  = 2 << 20
	lifePulseSportsEventLimit     = 100
	lifePulseSportsScannedLimit   = 5000
	lifePulseSportsKeyEnvironment = "BHG_SPORTSDATAIO_GLOBAL_API_KEY"
)

var (
	ErrLifePulseSportsQueryInvalid = errors.New("Life Pulse sports query is invalid")
	ErrLifePulseSportsUnavailable  = errors.New("Life Pulse sports source is unavailable")
	ErrLifePulseSportsInvalid      = errors.New("Life Pulse sports response is invalid")
	lifePulseSportsSlugPattern     = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+){0,7}$`)
)

type LifePulseSportsQuery struct {
	Sport       string           `json:"sport"`
	Competition string           `json:"competition"`
	Date        string           `json:"date"`
	Topics      []LifePulseTopic `json:"topics"`
}

type LifePulseSportsParticipant struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
}

type LifePulseSportsEvent struct {
	EventID      int64                        `json:"eventId"`
	Name         string                       `json:"name"`
	StartDate    string                       `json:"startDate"`
	Status       string                       `json:"status,omitempty"`
	StatusLabel  string                       `json:"statusLabel,omitempty"`
	Venue        string                       `json:"venue,omitempty"`
	Participants []LifePulseSportsParticipant `json:"participants"`
	MatchedTerms []string                     `json:"matchedTerms"`
}

type LifePulseSportsResult struct {
	Provider        string                 `json:"provider"`
	Attribution     string                 `json:"attribution"`
	AttributionURL  string                 `json:"attributionUrl"`
	RetrievedAt     string                 `json:"retrievedAt"`
	Sport           string                 `json:"sport"`
	Competition     string                 `json:"competition"`
	Date            string                 `json:"date"`
	Topics          []LifePulseTopic       `json:"topics"`
	Events          []LifePulseSportsEvent `json:"events"`
	ScannedCount    int                    `json:"scannedCount"`
	Truncated       bool                   `json:"truncated"`
	ReadOnly        bool                   `json:"readOnly"`
	RawDataRetained bool                   `json:"rawDataRetained"`
}

type LifePulseSportsReader interface {
	SearchSchedule(context.Context, LifePulseSportsQuery) (LifePulseSportsResult, error)
	SearchResults(context.Context, LifePulseSportsResultsQuery) (LifePulseSportsResultsResult, error)
}

type SportsDataIOLifePulseSportsReader struct {
	httpClient *http.Client
	apiKey     string
	now        func() time.Time
	endpoint   string
}

type sportsDataIOEvent struct {
	EventID           int64  `json:"GlobalSportsEventId"`
	Name              string `json:"Name"`
	StartDate         string `json:"StartDate"`
	Status            string `json:"Status"`
	StatusDescription string `json:"StatusDescription"`
	Venue             struct {
		Name string `json:"Name"`
	} `json:"Venue"`
	Participants []struct {
		Name string `json:"Name"`
		Type string `json:"Type"`
	} `json:"Participants"`
}

func NewSportsDataIOLifePulseSportsReader(apiKey string) *SportsDataIOLifePulseSportsReader {
	return &SportsDataIOLifePulseSportsReader{
		httpClient: publicObservationClient(lifePulseSportsTimeout),
		apiKey:     strings.TrimSpace(apiKey),
		now:        func() time.Time { return time.Now().UTC() },
		endpoint:   lifePulseSportsEndpoint,
	}
}

func NewConfiguredSportsDataIOLifePulseSportsReader() LifePulseSportsReader {
	key := strings.TrimSpace(os.Getenv(lifePulseSportsKeyEnvironment))
	if key == "" {
		return nil
	}
	return NewSportsDataIOLifePulseSportsReader(key)
}

func (reader *SportsDataIOLifePulseSportsReader) SearchSchedule(ctx context.Context, query LifePulseSportsQuery) (LifePulseSportsResult, error) {
	if reader == nil || reader.httpClient == nil || reader.now == nil || reader.apiKey == "" || ctx == nil || ctx.Err() != nil {
		return LifePulseSportsResult{}, ErrLifePulseSportsUnavailable
	}
	cleanQuery, err := normalizeLifePulseSportsQuery(query)
	if err != nil {
		return LifePulseSportsResult{}, err
	}

	endpoint, err := url.Parse(reader.endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host != "global.sportsdata.io" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.Path != "" {
		return LifePulseSportsResult{}, ErrLifePulseSportsUnavailable
	}
	endpoint.Path = "/" + cleanQuery.Sport + "/" + cleanQuery.Competition + "/event-schedules/by-date/" + cleanQuery.Date
	requestCtx, cancel := context.WithTimeout(ctx, lifePulseSportsTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return LifePulseSportsResult{}, ErrLifePulseSportsUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	request.Header.Set("Ocp-Apim-Subscription-Key", reader.apiKey)
	response, err := reader.httpClient.Do(request)
	if err != nil {
		return LifePulseSportsResult{}, publicTransportError(nil, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return LifePulseSportsResult{}, ErrLifePulseNewsRateLimited
	}
	if response.StatusCode != http.StatusOK {
		return LifePulseSportsResult{}, ErrLifePulseSportsUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return LifePulseSportsResult{}, ErrLifePulseSportsInvalid
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, lifePulseSportsResponseLimit+1))
	if err != nil || len(body) == 0 || len(body) > lifePulseSportsResponseLimit {
		return LifePulseSportsResult{}, ErrLifePulseSportsInvalid
	}
	var payload []sportsDataIOEvent
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil || len(payload) > lifePulseSportsScannedLimit {
		return LifePulseSportsResult{}, ErrLifePulseSportsInvalid
	}
	return normalizeSportsDataIOSchedule(payload, cleanQuery, reader.now().UTC())
}

func normalizeLifePulseSportsQuery(query LifePulseSportsQuery) (LifePulseSportsQuery, error) {
	sport := strings.ToLower(strings.TrimSpace(query.Sport))
	competition := strings.ToLower(strings.TrimSpace(query.Competition))
	date := strings.TrimSpace(query.Date)
	if !lifePulseSportsSlugPattern.MatchString(sport) || !lifePulseSportsSlugPattern.MatchString(competition) {
		return LifePulseSportsQuery{}, ErrLifePulseSportsQueryInvalid
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return LifePulseSportsQuery{}, ErrLifePulseSportsQueryInvalid
	}
	topics, _, err := normalizeLifePulseTopics(query.Topics)
	if err != nil {
		return LifePulseSportsQuery{}, ErrLifePulseSportsQueryInvalid
	}
	sportsTopics := make([]LifePulseTopic, 0, len(topics))
	for _, topic := range topics {
		if topic.Category == "sports" {
			sportsTopics = append(sportsTopics, topic)
		}
	}
	if len(sportsTopics) == 0 {
		return LifePulseSportsQuery{}, ErrLifePulseSportsQueryInvalid
	}
	return LifePulseSportsQuery{Sport: sport, Competition: competition, Date: date, Topics: sportsTopics}, nil
}

func normalizeSportsDataIOSchedule(payload []sportsDataIOEvent, query LifePulseSportsQuery, retrievedAt time.Time) (LifePulseSportsResult, error) {
	events := make([]LifePulseSportsEvent, 0, min(len(payload), lifePulseSportsEventLimit))
	truncated := false
	for _, candidate := range payload {
		event, ok := normalizeSportsDataIOEvent(candidate, query)
		if ok {
			if len(events) == lifePulseSportsEventLimit {
				truncated = true
				continue
			}
			events = append(events, event)
		}
	}
	return LifePulseSportsResult{
		Provider: "SportsDataIO Global Sports API", Attribution: "SportsDataIO", AttributionURL: "https://sportsdata.io/global-api",
		RetrievedAt: retrievedAt.UTC().Truncate(time.Second).Format(time.RFC3339), Sport: query.Sport, Competition: query.Competition, Date: query.Date,
		Topics: query.Topics, Events: events, ScannedCount: len(payload), Truncated: truncated,
		ReadOnly: true, RawDataRetained: false,
	}, nil
}

func normalizeSportsDataIOEvent(candidate sportsDataIOEvent, query LifePulseSportsQuery) (LifePulseSportsEvent, bool) {
	if candidate.EventID < 1 {
		return LifePulseSportsEvent{}, false
	}
	name := boundedLifePulseSportsText(candidate.Name, 180)
	if name == "" {
		return LifePulseSportsEvent{}, false
	}
	startDate, ok := parseSportsDataIOStartDate(candidate.StartDate)
	if !ok || startDate.Format("2006-01-02") != query.Date {
		return LifePulseSportsEvent{}, false
	}
	participants := make([]LifePulseSportsParticipant, 0, min(len(candidate.Participants), 16))
	for _, participant := range candidate.Participants {
		if len(participants) == 16 {
			break
		}
		participantName := boundedLifePulseSportsText(participant.Name, 120)
		if participantName == "" {
			continue
		}
		participants = append(participants, LifePulseSportsParticipant{
			Name: participantName,
			Type: boundedLifePulseSportsText(participant.Type, 40),
		})
	}
	searchText := strings.ToLower(name)
	for _, participant := range participants {
		searchText += " " + strings.ToLower(participant.Name)
	}
	matchedTerms := make([]string, 0, len(query.Topics))
	for _, topic := range query.Topics {
		if strings.Contains(searchText, strings.ToLower(topic.Term)) {
			matchedTerms = append(matchedTerms, topic.Term)
		}
	}
	if len(matchedTerms) == 0 {
		return LifePulseSportsEvent{}, false
	}
	return LifePulseSportsEvent{
		EventID: candidate.EventID, Name: name, StartDate: startDate.Format(time.RFC3339),
		Status: boundedLifePulseSportsText(candidate.Status, 40), StatusLabel: boundedLifePulseSportsText(candidate.StatusDescription, 100),
		Venue: boundedLifePulseSportsText(candidate.Venue.Name, 120), Participants: participants, MatchedTerms: matchedTerms,
	}, true
}

func parseSportsDataIOStartDate(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed.UTC(), true
	}
	parsed, err := time.ParseInLocation("2006-01-02T15:04:05", raw, time.UTC)
	return parsed, err == nil
}

func boundedLifePulseSportsText(value string, limit int) string {
	value = strings.TrimSpace(strings.Map(func(character rune) rune {
		if character < 0x20 || character == 0x7f {
			return ' '
		}
		return character
	}, value))
	value = strings.Join(strings.Fields(value), " ")
	if len([]rune(value)) > limit {
		value = string([]rune(value)[:limit])
	}
	return value
}
