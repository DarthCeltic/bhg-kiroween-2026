package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	lifePulseNewsEndpoint      = "https://api.gdeltproject.org/api/v2/doc/doc"
	lifePulseNewsTimeout       = 15 * time.Second
	lifePulseNewsResponseLimit = 2 << 20
	lifePulseNewsArticleLimit  = 50
	lifePulseNewsTopicLimit    = 32
	lifePulseNewsTermLimit     = 80
)

var (
	ErrLifePulseNewsQueryInvalid = errors.New("Life Pulse news query is invalid")
	ErrLifePulseNewsRateLimited  = errors.New("Life Pulse news source rate limited the request")
	ErrLifePulseNewsUnavailable  = errors.New("Life Pulse news source is unavailable")
	ErrLifePulseNewsInvalid      = errors.New("Life Pulse news response is invalid")
	lifePulseNewsTermPattern     = regexp.MustCompile(`^[\pL\pN][\pL\pN .'&/-]{0,79}$`)
)

// LifePulseTopic is an owner-selected topic that may be sent to the public
// news index for one explicit search. Personal life-context notes are never a
// field in this request or response.
type LifePulseTopic struct {
	Category string `json:"category"`
	Term     string `json:"term"`
}

// LifePulseNewsArticle is a bounded citation record. BHG does not fetch or
// retain article bodies; the publisher's page remains the source of truth.
type LifePulseNewsArticle struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Domain   string `json:"domain"`
	SeenAt   string `json:"seenAt,omitempty"`
	Language string `json:"language,omitempty"`
	Country  string `json:"country,omitempty"`
}

type LifePulseNewsResult struct {
	Provider        string                 `json:"provider"`
	Attribution     string                 `json:"attribution"`
	AttributionURL  string                 `json:"attributionUrl"`
	Query           string                 `json:"query"`
	Topics          []LifePulseTopic       `json:"topics"`
	RetrievedAt     string                 `json:"retrievedAt"`
	Articles        []LifePulseNewsArticle `json:"articles"`
	ReadOnly        bool                   `json:"readOnly"`
	RawDataRetained bool                   `json:"rawDataRetained"`
}

type LifePulseNewsReader interface {
	Search(context.Context, []LifePulseTopic) (LifePulseNewsResult, error)
}

type GDELTLifePulseNewsReader struct {
	httpClient *http.Client
	now        func() time.Time
	endpoint   string
}

type gdeltArticleList struct {
	Articles []struct {
		URL           string `json:"url"`
		Title         string `json:"title"`
		SeenDate      string `json:"seendate"`
		Language      string `json:"language"`
		SourceCountry string `json:"sourcecountry"`
	} `json:"articles"`
}

func NewGDELTLifePulseNewsReader() *GDELTLifePulseNewsReader {
	return &GDELTLifePulseNewsReader{
		httpClient: publicObservationClient(lifePulseNewsTimeout),
		now:        func() time.Time { return time.Now().UTC() },
		endpoint:   lifePulseNewsEndpoint,
	}
}

func (reader *GDELTLifePulseNewsReader) Search(ctx context.Context, topics []LifePulseTopic) (LifePulseNewsResult, error) {
	if reader == nil || reader.httpClient == nil || reader.now == nil || reader.endpoint == "" {
		return LifePulseNewsResult{}, ErrLifePulseNewsUnavailable
	}
	cleanTopics, query, err := normalizeLifePulseTopics(topics)
	if err != nil {
		return LifePulseNewsResult{}, err
	}
	endpoint, err := url.Parse(reader.endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return LifePulseNewsResult{}, ErrLifePulseNewsUnavailable
	}
	values := url.Values{}
	values.Set("query", query)
	values.Set("mode", "ArtList")
	values.Set("format", "json")
	values.Set("timespan", "24h")
	values.Set("maxrecords", fmt.Sprint(lifePulseNewsArticleLimit))
	values.Set("sort", "DateDesc")
	endpoint.RawQuery = values.Encode()

	requestCtx, cancel := context.WithTimeout(ctx, lifePulseNewsTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return LifePulseNewsResult{}, ErrLifePulseNewsUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	response, err := reader.httpClient.Do(request)
	if err != nil {
		return LifePulseNewsResult{}, publicTransportError(nil, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return LifePulseNewsResult{}, ErrLifePulseNewsRateLimited
	}
	if response.StatusCode != http.StatusOK {
		return LifePulseNewsResult{}, ErrLifePulseNewsUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return LifePulseNewsResult{}, ErrLifePulseNewsInvalid
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, lifePulseNewsResponseLimit+1))
	if err != nil || len(body) == 0 || len(body) > lifePulseNewsResponseLimit {
		return LifePulseNewsResult{}, ErrLifePulseNewsInvalid
	}
	var payload gdeltArticleList
	if err := json.Unmarshal(body, &payload); err != nil || payload.Articles == nil {
		return LifePulseNewsResult{}, ErrLifePulseNewsInvalid
	}

	retrievedAt := reader.now().UTC().Truncate(time.Second)
	articles := make([]LifePulseNewsArticle, 0, min(len(payload.Articles), lifePulseNewsArticleLimit))
	seenURLs := make(map[string]struct{}, len(payload.Articles))
	for _, article := range payload.Articles {
		if len(articles) >= lifePulseNewsArticleLimit {
			break
		}
		cleanArticle, ok := normalizeGDELTArticle(article.URL, article.Title, article.SeenDate, article.Language, article.SourceCountry)
		if !ok {
			continue
		}
		if _, duplicate := seenURLs[cleanArticle.URL]; duplicate {
			continue
		}
		seenURLs[cleanArticle.URL] = struct{}{}
		articles = append(articles, cleanArticle)
	}
	return LifePulseNewsResult{
		Provider:        "GDELT DOC 2.0",
		Attribution:     "The GDELT Project",
		AttributionURL:  "https://www.gdeltproject.org/",
		Query:           query,
		Topics:          cleanTopics,
		RetrievedAt:     retrievedAt.Format(time.RFC3339),
		Articles:        articles,
		ReadOnly:        true,
		RawDataRetained: false,
	}, nil
}

func normalizeLifePulseTopics(topics []LifePulseTopic) ([]LifePulseTopic, string, error) {
	if len(topics) == 0 || len(topics) > lifePulseNewsTopicLimit {
		return nil, "", ErrLifePulseNewsQueryInvalid
	}
	cleanTopics := make([]LifePulseTopic, 0, len(topics))
	seen := make(map[string]struct{}, len(topics))
	for _, topic := range topics {
		category := strings.TrimSpace(strings.ToLower(topic.Category))
		if !lifePulseNewsCategoryAllowed(category) {
			return nil, "", ErrLifePulseNewsQueryInvalid
		}
		term := strings.Join(strings.Fields(strings.TrimSpace(topic.Term)), " ")
		if len([]rune(term)) > lifePulseNewsTermLimit || !lifePulseNewsTermPattern.MatchString(term) {
			return nil, "", ErrLifePulseNewsQueryInvalid
		}
		key := category + "\x00" + strings.ToLower(term)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		cleanTopics = append(cleanTopics, LifePulseTopic{Category: category, Term: term})
	}
	if len(cleanTopics) == 0 {
		return nil, "", ErrLifePulseNewsQueryInvalid
	}
	terms := make([]string, 0, len(cleanTopics))
	for _, topic := range cleanTopics {
		terms = append(terms, `"`+topic.Term+`"`)
	}
	query := "(" + strings.Join(terms, " OR ") + ")"
	if len(url.QueryEscape(query)) > 4096 {
		return nil, "", ErrLifePulseNewsQueryInvalid
	}
	return cleanTopics, query, nil
}

func lifePulseNewsCategoryAllowed(category string) bool {
	switch category {
	case "sports", "politics", "news", "local", "world", "business", "technology", "science", "culture", "entertainment", "health",
		"food", "arts", "education", "travel", "environment", "weather", "public-safety", "consumer", "hobbies", "other":
		return true
	default:
		return false
	}
}

func normalizeGDELTArticle(rawURL, rawTitle, rawSeenDate, rawLanguage, rawCountry string) (LifePulseNewsArticle, bool) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return LifePulseNewsArticle{}, false
	}
	if parsed.Port() != "" && parsed.Port() != "443" {
		return LifePulseNewsArticle{}, false
	}
	title := strings.TrimSpace(strings.Map(func(character rune) rune {
		if character < 0x20 || character == 0x7f {
			return ' '
		}
		return character
	}, rawTitle))
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return LifePulseNewsArticle{}, false
	}
	if len([]rune(title)) > 240 {
		title = string([]rune(title)[:240])
	}
	article := LifePulseNewsArticle{
		Title:    title,
		URL:      parsed.String(),
		Domain:   strings.ToLower(parsed.Hostname()),
		Language: boundedPublicText(rawLanguage),
		Country:  boundedPublicText(rawCountry),
	}
	if seenAt, err := time.Parse("20060102T150405Z", strings.TrimSpace(rawSeenDate)); err == nil {
		article.SeenAt = seenAt.UTC().Format(time.RFC3339)
	}
	return article, true
}
