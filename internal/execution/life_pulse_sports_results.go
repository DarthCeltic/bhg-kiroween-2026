package execution

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	lifePulseSportsResultsEventLimit = 100
	lifePulseSportsPeriodLimit       = 20
)

type LifePulseSportsResultsQuery struct {
	Sport       string           `json:"sport"`
	Competition string           `json:"competition"`
	Date        string           `json:"date"`
	Mode        string           `json:"mode"`
	Topics      []LifePulseTopic `json:"topics"`
}

type LifePulseSportsPeriodScore struct {
	Name          string `json:"name,omitempty"`
	Type          string `json:"type,omitempty"`
	Order         int    `json:"order"`
	Score         *int   `json:"score,omitempty"`
	TiebreakScore *int   `json:"tiebreakScore,omitempty"`
}

type LifePulseSportsParticipantScore struct {
	Name       string                       `json:"name"`
	Type       string                       `json:"type,omitempty"`
	Score      *int                         `json:"score,omitempty"`
	ScoreLabel string                       `json:"scoreLabel,omitempty"`
	GameScore  string                       `json:"gameScore,omitempty"`
	Periods    []LifePulseSportsPeriodScore `json:"periods"`
}

type LifePulseSportsResultsEvent struct {
	EventID      int64                             `json:"eventId"`
	Name         string                            `json:"name"`
	StartDate    string                            `json:"startDate"`
	Status       string                            `json:"status,omitempty"`
	StatusLabel  string                            `json:"statusLabel,omitempty"`
	Participants []LifePulseSportsParticipantScore `json:"participants"`
	MatchedTerms []string                          `json:"matchedTerms"`
}

type LifePulseSportsResultsResult struct {
	Provider        string                        `json:"provider"`
	Attribution     string                        `json:"attribution"`
	AttributionURL  string                        `json:"attributionUrl"`
	RetrievedAt     string                        `json:"retrievedAt"`
	Sport           string                        `json:"sport"`
	Competition     string                        `json:"competition"`
	Date            string                        `json:"date"`
	Mode            string                        `json:"mode"`
	Topics          []LifePulseTopic              `json:"topics"`
	Events          []LifePulseSportsResultsEvent `json:"events"`
	ScannedCount    int                           `json:"scannedCount"`
	Truncated       bool                          `json:"truncated"`
	ReadOnly        bool                          `json:"readOnly"`
	RawDataRetained bool                          `json:"rawDataRetained"`
}

type sportsDataIOScoreEvent struct {
	EventID           int64                          `json:"GlobalSportsEventId"`
	Name              string                         `json:"Name"`
	StartDate         string                         `json:"StartDate"`
	Status            string                         `json:"Status"`
	StatusDescription string                         `json:"StatusDescription"`
	Participants      []sportsDataIOScoreParticipant `json:"Participants"`
}

type sportsDataIOScoreParticipant struct {
	Name    string `json:"Name"`
	Type    string `json:"Type"`
	Results struct {
		Score             *int                      `json:"Score"`
		ScoreFinal        *int                      `json:"ScoreFinal"`
		ScoreOrdinaryTime *int                      `json:"ScoreOrdinaryTime"`
		SetsWon           *int                      `json:"SetsWon"`
		GameScore         string                    `json:"GameScore"`
		Periods           []sportsDataIOPeriodScore `json:"Periods"`
	} `json:"Results"`
}

type sportsDataIOPeriodScore struct {
	Name          string `json:"Name"`
	Type          string `json:"Type"`
	Order         int    `json:"Order"`
	Score         *int   `json:"Score"`
	TiebreakScore *int   `json:"TiebreakScore"`
}

func (reader *SportsDataIOLifePulseSportsReader) SearchResults(ctx context.Context, query LifePulseSportsResultsQuery) (LifePulseSportsResultsResult, error) {
	if reader == nil || reader.httpClient == nil || reader.now == nil || reader.apiKey == "" || ctx == nil || ctx.Err() != nil {
		return LifePulseSportsResultsResult{}, ErrLifePulseSportsUnavailable
	}
	cleanQuery, err := normalizeLifePulseSportsResultsQuery(query)
	if err != nil {
		return LifePulseSportsResultsResult{}, err
	}

	endpoint, err := url.Parse(reader.endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host != "global.sportsdata.io" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.Path != "" {
		return LifePulseSportsResultsResult{}, ErrLifePulseSportsUnavailable
	}
	resultsPath := "event-results/by-date/"
	if cleanQuery.Mode == "live" {
		resultsPath = "event-results-live/by-date/"
	}
	endpoint.Path = "/" + cleanQuery.Sport + "/" + cleanQuery.Competition + "/" + resultsPath + cleanQuery.Date
	requestCtx, cancel := context.WithTimeout(ctx, lifePulseSportsTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return LifePulseSportsResultsResult{}, ErrLifePulseSportsUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	request.Header.Set("Ocp-Apim-Subscription-Key", reader.apiKey)
	response, err := reader.httpClient.Do(request)
	if err != nil {
		return LifePulseSportsResultsResult{}, publicTransportError(nil, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return LifePulseSportsResultsResult{}, ErrLifePulseNewsRateLimited
	}
	if response.StatusCode != http.StatusOK {
		return LifePulseSportsResultsResult{}, ErrLifePulseSportsUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return LifePulseSportsResultsResult{}, ErrLifePulseSportsInvalid
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, lifePulseSportsResponseLimit+1))
	if err != nil || len(body) == 0 || len(body) > lifePulseSportsResponseLimit {
		return LifePulseSportsResultsResult{}, ErrLifePulseSportsInvalid
	}
	var payload []sportsDataIOScoreEvent
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil || len(payload) > lifePulseSportsScannedLimit {
		return LifePulseSportsResultsResult{}, ErrLifePulseSportsInvalid
	}
	return normalizeSportsDataIOResults(payload, cleanQuery, reader.now().UTC())
}

func normalizeLifePulseSportsResultsQuery(query LifePulseSportsResultsQuery) (LifePulseSportsResultsQuery, error) {
	base, err := normalizeLifePulseSportsQuery(LifePulseSportsQuery{
		Sport: query.Sport, Competition: query.Competition, Date: query.Date, Topics: query.Topics,
	})
	if err != nil || query.Mode != "final" && query.Mode != "live" {
		return LifePulseSportsResultsQuery{}, ErrLifePulseSportsQueryInvalid
	}
	return LifePulseSportsResultsQuery{
		Sport: base.Sport, Competition: base.Competition, Date: base.Date, Mode: query.Mode, Topics: base.Topics,
	}, nil
}

func normalizeSportsDataIOResults(payload []sportsDataIOScoreEvent, query LifePulseSportsResultsQuery, retrievedAt time.Time) (LifePulseSportsResultsResult, error) {
	events := make([]LifePulseSportsResultsEvent, 0, min(len(payload), lifePulseSportsResultsEventLimit))
	truncated := false
	for _, candidate := range payload {
		event, ok := normalizeSportsDataIOScoreEvent(candidate, query)
		if !ok {
			continue
		}
		if len(events) == lifePulseSportsResultsEventLimit {
			truncated = true
			continue
		}
		events = append(events, event)
	}
	return LifePulseSportsResultsResult{
		Provider: "SportsDataIO Global Sports API", Attribution: "SportsDataIO", AttributionURL: "https://sportsdata.io/global-api",
		RetrievedAt: retrievedAt.UTC().Truncate(time.Second).Format(time.RFC3339), Sport: query.Sport, Competition: query.Competition,
		Date: query.Date, Mode: query.Mode, Topics: query.Topics, Events: events, ScannedCount: len(payload), Truncated: truncated,
		ReadOnly: true, RawDataRetained: false,
	}, nil
}

func normalizeSportsDataIOScoreEvent(candidate sportsDataIOScoreEvent, query LifePulseSportsResultsQuery) (LifePulseSportsResultsEvent, bool) {
	if candidate.EventID < 1 {
		return LifePulseSportsResultsEvent{}, false
	}
	name := boundedLifePulseSportsText(candidate.Name, 180)
	if name == "" {
		return LifePulseSportsResultsEvent{}, false
	}
	startDate, ok := parseSportsDataIOStartDate(candidate.StartDate)
	if !ok || startDate.Format("2006-01-02") != query.Date {
		return LifePulseSportsResultsEvent{}, false
	}
	participants := make([]LifePulseSportsParticipantScore, 0, min(len(candidate.Participants), 16))
	searchText := strings.ToLower(name)
	for _, participant := range candidate.Participants {
		participantName := boundedLifePulseSportsText(participant.Name, 120)
		if participantName == "" {
			continue
		}
		searchText += " " + strings.ToLower(participantName)
		if len(participants) == 16 {
			continue
		}
		participantScore, hasScore := normalizeSportsDataIOParticipantScore(participant)
		if hasScore {
			participants = append(participants, participantScore)
		}
	}
	matchedTerms := make([]string, 0, len(query.Topics))
	for _, topic := range query.Topics {
		if strings.Contains(searchText, strings.ToLower(topic.Term)) {
			matchedTerms = append(matchedTerms, topic.Term)
		}
	}
	if len(matchedTerms) == 0 || len(participants) == 0 {
		return LifePulseSportsResultsEvent{}, false
	}
	return LifePulseSportsResultsEvent{
		EventID: candidate.EventID, Name: name, StartDate: startDate.Format(time.RFC3339),
		Status: boundedLifePulseSportsText(candidate.Status, 40), StatusLabel: boundedLifePulseSportsText(candidate.StatusDescription, 100),
		Participants: participants, MatchedTerms: matchedTerms,
	}, true
}

func normalizeSportsDataIOParticipantScore(candidate sportsDataIOScoreParticipant) (LifePulseSportsParticipantScore, bool) {
	score := LifePulseSportsParticipantScore{
		Name:    boundedLifePulseSportsText(candidate.Name, 120),
		Type:    boundedLifePulseSportsText(candidate.Type, 40),
		Periods: make([]LifePulseSportsPeriodScore, 0, min(len(candidate.Results.Periods), lifePulseSportsPeriodLimit)),
	}
	switch {
	case candidate.Results.ScoreFinal != nil:
		score.Score, score.ScoreLabel = candidate.Results.ScoreFinal, "Final"
	case candidate.Results.Score != nil:
		score.Score, score.ScoreLabel = candidate.Results.Score, "Score"
	case candidate.Results.ScoreOrdinaryTime != nil:
		score.Score, score.ScoreLabel = candidate.Results.ScoreOrdinaryTime, "Regulation"
	case candidate.Results.SetsWon != nil:
		score.Score, score.ScoreLabel = candidate.Results.SetsWon, "Sets"
	case strings.TrimSpace(candidate.Results.GameScore) != "":
		score.GameScore = boundedLifePulseSportsText(candidate.Results.GameScore, 40)
	}
	if score.Score != nil && (*score.Score < 0 || *score.Score > 1000000) {
		return LifePulseSportsParticipantScore{}, false
	}
	for index, period := range candidate.Results.Periods {
		if index >= lifePulseSportsPeriodLimit {
			break
		}
		if period.Order < 1 || period.Order > lifePulseSportsPeriodLimit || period.Score != nil && (*period.Score < 0 || *period.Score > 1000000) || period.TiebreakScore != nil && (*period.TiebreakScore < 0 || *period.TiebreakScore > 1000000) {
			continue
		}
		score.Periods = append(score.Periods, LifePulseSportsPeriodScore{
			Name: boundedLifePulseSportsText(period.Name, 50), Type: boundedLifePulseSportsText(period.Type, 40),
			Order: period.Order, Score: period.Score, TiebreakScore: period.TiebreakScore,
		})
	}
	return score, score.Score != nil || score.GameScore != "" || len(score.Periods) != 0
}
