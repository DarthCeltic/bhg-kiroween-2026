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
	lifePulseEventsEndpoint      = "https://app.ticketmaster.com/discovery/v2/events.json"
	lifePulseEventsTimeout       = 15 * time.Second
	lifePulseEventsResponseLimit = 3 << 20
	lifePulseEventsPageLimit     = 200
	lifePulseEventsResultLimit   = 100
	lifePulseEventsKeyEnv        = "BHG_TICKETMASTER_DISCOVERY_API_KEY"
)

var (
	ErrLifePulseEventsUnavailable = errors.New("Life Pulse events source is unavailable")
	ErrLifePulseEventsInvalid     = errors.New("Life Pulse events response is invalid")
	ErrLifePulseEventsQuery       = errors.New("Life Pulse events query is invalid")
	lifePulseEventCityPattern     = regexp.MustCompile(`^[\pL\pN][\pL\pN .,'-]{0,79}$`)
	lifePulseCountryCodePattern   = regexp.MustCompile(`^[A-Z]{2}$`)
)

// LifePulseEventsQuery contains only the owner-entered geographic scope,
// bounded date window, and interests used for local matching. Interest terms
// and personal life context are never added to the provider request.
type LifePulseEventsQuery struct {
	City        string           `json:"city"`
	CountryCode string           `json:"countryCode"`
	StartDate   string           `json:"startDate"`
	EndDate     string           `json:"endDate"`
	Topics      []LifePulseTopic `json:"topics"`
}

type LifePulseEvent struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	URL          string   `json:"url"`
	LocalDate    string   `json:"localDate"`
	LocalTime    string   `json:"localTime,omitempty"`
	Timezone     string   `json:"timezone,omitempty"`
	Venue        string   `json:"venue,omitempty"`
	City         string   `json:"city,omitempty"`
	Attractions  []string `json:"attractions"`
	MatchedTerms []string `json:"matchedTerms"`
}

type LifePulseEventsResult struct {
	Provider        string           `json:"provider"`
	Attribution     string           `json:"attribution"`
	AttributionURL  string           `json:"attributionUrl"`
	RetrievedAt     string           `json:"retrievedAt"`
	City            string           `json:"city"`
	CountryCode     string           `json:"countryCode"`
	StartDate       string           `json:"startDate"`
	EndDate         string           `json:"endDate"`
	Topics          []LifePulseTopic `json:"topics"`
	Events          []LifePulseEvent `json:"events"`
	ScannedCount    int              `json:"scannedCount"`
	ProviderCount   int              `json:"providerCount"`
	Truncated       bool             `json:"truncated"`
	ReadOnly        bool             `json:"readOnly"`
	RawDataRetained bool             `json:"rawDataRetained"`
}

type LifePulseEventsReader interface {
	Search(context.Context, LifePulseEventsQuery) (LifePulseEventsResult, error)
}

type TicketmasterLifePulseEventsReader struct {
	httpClient *http.Client
	apiKey     string
	now        func() time.Time
	endpoint   string
}

type ticketmasterEventPage struct {
	Embedded *struct {
		Events []ticketmasterEvent `json:"events"`
	} `json:"_embedded"`
	Page struct {
		TotalElements int `json:"totalElements"`
		Size          int `json:"size"`
		Number        int `json:"number"`
	} `json:"page"`
}

type ticketmasterEvent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	Dates struct {
		Start struct {
			DateTime  string `json:"dateTime"`
			LocalDate string `json:"localDate"`
			LocalTime string `json:"localTime"`
			Timezone  string `json:"timezone"`
		} `json:"start"`
	} `json:"dates"`
	Embedded *struct {
		Venues []struct {
			Name string `json:"name"`
			City struct {
				Name string `json:"name"`
			} `json:"city"`
		} `json:"venues"`
		Attractions []struct {
			Name string `json:"name"`
		} `json:"attractions"`
	} `json:"_embedded"`
}

func NewTicketmasterLifePulseEventsReader(apiKey string) *TicketmasterLifePulseEventsReader {
	return &TicketmasterLifePulseEventsReader{
		httpClient: publicObservationClient(lifePulseEventsTimeout),
		apiKey:     strings.TrimSpace(apiKey),
		now:        func() time.Time { return time.Now().UTC() },
		endpoint:   lifePulseEventsEndpoint,
	}
}

// NewConfiguredTicketmasterLifePulseEventsReader reads the optional service
// key only in the execution plane. An absent key leaves this source unavailable.
func NewConfiguredTicketmasterLifePulseEventsReader() LifePulseEventsReader {
	key := strings.TrimSpace(os.Getenv(lifePulseEventsKeyEnv))
	if key == "" {
		return nil
	}
	return NewTicketmasterLifePulseEventsReader(key)
}

func (reader *TicketmasterLifePulseEventsReader) Search(ctx context.Context, query LifePulseEventsQuery) (LifePulseEventsResult, error) {
	if reader == nil || reader.httpClient == nil || reader.now == nil || reader.apiKey == "" || ctx == nil || ctx.Err() != nil {
		return LifePulseEventsResult{}, ErrLifePulseEventsUnavailable
	}
	cleanQuery, err := normalizeLifePulseEventsQuery(query)
	if err != nil {
		return LifePulseEventsResult{}, err
	}
	endpoint, err := url.Parse(reader.endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host != "app.ticketmaster.com" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.Path != "/discovery/v2/events.json" {
		return LifePulseEventsResult{}, ErrLifePulseEventsUnavailable
	}
	start, _ := time.Parse("2006-01-02", cleanQuery.StartDate)
	end, _ := time.Parse("2006-01-02", cleanQuery.EndDate)
	params := endpoint.Query()
	params.Set("city", cleanQuery.City)
	params.Set("countryCode", cleanQuery.CountryCode)
	params.Set("startDateTime", start.UTC().Format("2006-01-02T15:04:05Z"))
	params.Set("endDateTime", end.Add(24*time.Hour-time.Second).UTC().Format("2006-01-02T15:04:05Z"))
	params.Set("size", "200")
	params.Set("page", "0")
	params.Set("sort", "date,asc")
	params.Set("includeTest", "no")
	params.Set("includeTBA", "no")
	params.Set("includeTBD", "no")
	params.Set("apikey", reader.apiKey)
	endpoint.RawQuery = params.Encode()
	requestCtx, cancel := context.WithTimeout(ctx, lifePulseEventsTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return LifePulseEventsResult{}, ErrLifePulseEventsUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	response, err := reader.httpClient.Do(request)
	if err != nil {
		return LifePulseEventsResult{}, publicTransportError(nil, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return LifePulseEventsResult{}, ErrLifePulseNewsRateLimited
	}
	if response.StatusCode != http.StatusOK {
		return LifePulseEventsResult{}, ErrLifePulseEventsUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return LifePulseEventsResult{}, ErrLifePulseEventsInvalid
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, lifePulseEventsResponseLimit+1))
	if err != nil || len(body) == 0 || len(body) > lifePulseEventsResponseLimit {
		return LifePulseEventsResult{}, ErrLifePulseEventsInvalid
	}
	var payload ticketmasterEventPage
	if err := json.Unmarshal(body, &payload); err != nil || payload.Page.TotalElements < 0 || payload.Page.Size < 0 ||
		payload.Page.Size > lifePulseEventsPageLimit || payload.Page.Number != 0 {
		return LifePulseEventsResult{}, ErrLifePulseEventsInvalid
	}
	if payload.Embedded == nil {
		if payload.Page.TotalElements != 0 {
			return LifePulseEventsResult{}, ErrLifePulseEventsInvalid
		}
		payload.Embedded = &struct {
			Events []ticketmasterEvent `json:"events"`
		}{Events: []ticketmasterEvent{}}
	}
	if payload.Embedded.Events == nil {
		if payload.Page.TotalElements != 0 {
			return LifePulseEventsResult{}, ErrLifePulseEventsInvalid
		}
		payload.Embedded.Events = []ticketmasterEvent{}
	}
	if payload.Page.TotalElements < len(payload.Embedded.Events) || payload.Page.Size < len(payload.Embedded.Events) {
		return LifePulseEventsResult{}, ErrLifePulseEventsInvalid
	}
	return normalizeTicketmasterLifePulseEvents(payload, cleanQuery, reader.now().UTC()), nil
}

func normalizeLifePulseEventsQuery(query LifePulseEventsQuery) (LifePulseEventsQuery, error) {
	city := strings.Join(strings.Fields(strings.TrimSpace(query.City)), " ")
	countryCode := strings.ToUpper(strings.TrimSpace(query.CountryCode))
	if !lifePulseEventCityPattern.MatchString(city) || !lifePulseCountryCodePattern.MatchString(countryCode) {
		return LifePulseEventsQuery{}, ErrLifePulseEventsQuery
	}
	start, startErr := time.Parse("2006-01-02", strings.TrimSpace(query.StartDate))
	end, endErr := time.Parse("2006-01-02", strings.TrimSpace(query.EndDate))
	if startErr != nil || endErr != nil || start.Format("2006-01-02") != strings.TrimSpace(query.StartDate) || end.Format("2006-01-02") != strings.TrimSpace(query.EndDate) ||
		end.Before(start) || end.Sub(start) > 30*24*time.Hour {
		return LifePulseEventsQuery{}, ErrLifePulseEventsQuery
	}
	topics, _, err := normalizeLifePulseTopics(query.Topics)
	if err != nil {
		return LifePulseEventsQuery{}, ErrLifePulseEventsQuery
	}
	return LifePulseEventsQuery{City: city, CountryCode: countryCode, StartDate: start.Format("2006-01-02"), EndDate: end.Format("2006-01-02"), Topics: topics}, nil
}

func normalizeTicketmasterLifePulseEvents(payload ticketmasterEventPage, query LifePulseEventsQuery, retrievedAt time.Time) LifePulseEventsResult {
	events := make([]LifePulseEvent, 0, min(len(payload.Embedded.Events), lifePulseEventsResultLimit))
	truncated := payload.Page.TotalElements > len(payload.Embedded.Events)
	for _, candidate := range payload.Embedded.Events {
		event, ok := normalizeTicketmasterLifePulseEvent(candidate, query)
		if !ok {
			continue
		}
		if len(events) == lifePulseEventsResultLimit {
			truncated = true
			continue
		}
		events = append(events, event)
	}
	return LifePulseEventsResult{
		Provider: "Ticketmaster Discovery API v2", Attribution: "Ticketmaster Discovery API", AttributionURL: "https://developer.ticketmaster.com/products-and-docs/apis/discovery-api/v2/",
		RetrievedAt: retrievedAt.UTC().Truncate(time.Second).Format(time.RFC3339), City: query.City, CountryCode: query.CountryCode,
		StartDate: query.StartDate, EndDate: query.EndDate, Topics: query.Topics, Events: events,
		ScannedCount: len(payload.Embedded.Events), ProviderCount: payload.Page.TotalElements, Truncated: truncated,
		ReadOnly: true, RawDataRetained: false,
	}
}

func normalizeTicketmasterLifePulseEvent(candidate ticketmasterEvent, query LifePulseEventsQuery) (LifePulseEvent, bool) {
	id := strings.TrimSpace(candidate.ID)
	if id == "" || len(id) > 80 || strings.ContainsAny(id, " /?#") {
		return LifePulseEvent{}, false
	}
	name := boundedLifePulseSportsText(candidate.Name, 180)
	if name == "" {
		return LifePulseEvent{}, false
	}
	localDate := strings.TrimSpace(candidate.Dates.Start.LocalDate)
	parsedDate, err := time.Parse("2006-01-02", localDate)
	if err != nil || parsedDate.Format("2006-01-02") != localDate || localDate < query.StartDate || localDate > query.EndDate {
		return LifePulseEvent{}, false
	}
	localTime := strings.TrimSpace(candidate.Dates.Start.LocalTime)
	if localTime != "" {
		parsedTime, err := time.Parse("15:04:05", localTime)
		if err != nil {
			parsedTime, err = time.Parse("15:04", localTime)
		}
		if err != nil {
			localTime = ""
		} else {
			localTime = parsedTime.Format("15:04")
		}
	}
	venue, city := "", ""
	attractions := make([]string, 0, 8)
	searchText := strings.ToLower(name)
	if candidate.Embedded != nil {
		for _, rawVenue := range candidate.Embedded.Venues {
			venue = boundedLifePulseSportsText(rawVenue.Name, 120)
			city = boundedLifePulseSportsText(rawVenue.City.Name, 80)
			if venue != "" || city != "" {
				break
			}
		}
		for _, rawAttraction := range candidate.Embedded.Attractions {
			if len(attractions) == 8 {
				break
			}
			attraction := boundedLifePulseSportsText(rawAttraction.Name, 120)
			if attraction == "" {
				continue
			}
			attractions = append(attractions, attraction)
			searchText += " " + strings.ToLower(attraction)
		}
	}
	matched := make([]string, 0, len(query.Topics))
	for _, topic := range query.Topics {
		if strings.Contains(searchText, strings.ToLower(topic.Term)) {
			matched = append(matched, topic.Term)
		}
	}
	if len(matched) == 0 {
		return LifePulseEvent{}, false
	}
	link, ok := safeTicketmasterEventURL(candidate.URL)
	if !ok {
		return LifePulseEvent{}, false
	}
	return LifePulseEvent{
		ID: id, Name: name, URL: link, LocalDate: localDate, LocalTime: localTime,
		Timezone: boundedLifePulseSportsText(candidate.Dates.Start.Timezone, 80), Venue: venue, City: city,
		Attractions: attractions, MatchedTerms: matched,
	}, true
}

func safeTicketmasterEventURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" || parsed.Path == "" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "ticketmaster.com" && !strings.HasSuffix(host, ".ticketmaster.com") {
		return "", false
	}
	return (&url.URL{Scheme: "https", Host: host, Path: parsed.Path}).String(), true
}
