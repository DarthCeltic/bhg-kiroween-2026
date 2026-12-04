package execution

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestGDELTLifePulseNewsReaderReturnsBoundedSyntheticCitations(t *testing.T) {
	t.Parallel()
	const syntheticResponse = `{"articles":[
{"url":"https://news.example.test/synthetic-story","title":"Synthetic Mariners preview","seendate":"20261118T121500Z","language":"English","sourcecountry":"United States"},
{"url":"https://news.example.test/synthetic-story","title":"Duplicate result","seendate":"20261118T121500Z"},
{"url":"javascript:alert(1)","title":"Unsafe scheme"},
{"url":"https://news.example.test/no-title","title":"  "},
{"url":"https://news.example.test/no-date","title":"Safe without index time","seendate":"unknown"}]}`
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v2/doc/doc" {
			t.Errorf("request = %s %s, want fixed GDELT document path", r.Method, r.URL.Path)
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("Accept = %q, want application/json", r.Header.Get("Accept"))
		}
		values := r.URL.Query()
		if values.Get("mode") != "ArtList" || values.Get("format") != "json" || values.Get("timespan") != "24h" || values.Get("maxrecords") != "50" || values.Get("sort") != "DateDesc" {
			t.Errorf("provider query = %v, want bounded recent article-list request", values)
		}
		if values.Get("query") != `("Seattle Mariners" OR "WNBA")` {
			t.Errorf("query = %q, want exact owner-selected terms", values.Get("query"))
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, syntheticResponse)
	}))
	defer server.Close()

	reader := NewGDELTLifePulseNewsReader()
	reader.endpoint = server.URL + "/api/v2/doc/doc"
	reader.httpClient = server.Client()
	reader.now = func() time.Time { return time.Date(2026, time.November, 18, 12, 18, 0, 0, time.UTC) }
	result, err := reader.Search(context.Background(), []LifePulseTopic{
		{Category: "sports", Term: " Seattle   Mariners "},
		{Category: "sports", Term: "WNBA"},
	})
	if err != nil {
		t.Fatalf("Search() error = %v, want nil", err)
	}
	if result.Provider != "GDELT DOC 2.0" || result.Attribution != "The GDELT Project" || result.AttributionURL != "https://www.gdeltproject.org/" {
		t.Errorf("provider attribution = %#v", result)
	}
	if result.Query != `("Seattle Mariners" OR "WNBA")` || len(result.Topics) != 2 {
		t.Errorf("normalized topics and query = %#v, %#v", result.Topics, result.Query)
	}
	if result.RetrievedAt != "2026-11-18T12:18:00Z" || !result.ReadOnly || result.RawDataRetained {
		t.Errorf("retrieval and retention boundary = %#v", result)
	}
	if len(result.Articles) != 2 {
		t.Fatalf("articles = %#v, want two safe unique synthetic links", result.Articles)
	}
	if result.Articles[0].Title != "Synthetic Mariners preview" || result.Articles[0].Domain != "news.example.test" || result.Articles[0].SeenAt != "2026-11-18T12:15:00Z" {
		t.Errorf("first article citation = %#v", result.Articles[0])
	}
	if result.Articles[1].Title != "Safe without index time" || result.Articles[1].SeenAt != "" {
		t.Errorf("article with invalid optional time = %#v, want title retained without a time claim", result.Articles[1])
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("json.Marshal(result) error = %v", err)
	}
	if strings.Contains(string(encoded), "article body") || strings.Contains(string(encoded), "summary") {
		t.Errorf("bounded result included article body or generated summary: %s", encoded)
	}
}

func TestNormalizeLifePulseTopicsRejectsOperatorsAndSensitiveCategories(t *testing.T) {
	t.Parallel()
	valid, query, err := normalizeLifePulseTopics([]LifePulseTopic{
		{Category: "Sports", Term: "Seattle Mariners"},
		{Category: "sports", Term: " seattle   mariners "},
	})
	if err != nil || len(valid) != 1 || query != `("Seattle Mariners")` {
		t.Fatalf("normalize duplicate terms = %#v, %q, %v", valid, query, err)
	}
	tests := []struct {
		name   string
		topics []LifePulseTopic
	}{
		{name: "empty", topics: nil},
		{name: "too many", topics: makeLifePulseTopics(lifePulseNewsTopicLimit + 1)},
		{name: "unsupported category", topics: []LifePulseTopic{{Category: "banking", Term: "checking account"}}},
		{name: "operator injection", topics: []LifePulseTopic{{Category: "politics", Term: `"x" OR domain:example.test`}}},
		{name: "blank term", topics: []LifePulseTopic{{Category: "other", Term: "  "}}},
		{name: "overlong term", topics: []LifePulseTopic{{Category: "other", Term: strings.Repeat("x", lifePulseNewsTermLimit+1)}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := normalizeLifePulseTopics(test.topics); !errors.Is(err, ErrLifePulseNewsQueryInvalid) {
				t.Errorf("normalizeLifePulseTopics() error = %v, want invalid query", err)
			}
		})
	}
}

func TestNormalizeLifePulseTopicsRejectsOversizedEncodedQuery(t *testing.T) {
	topics := makeLifePulseTopics(lifePulseNewsTopicLimit)
	for index := range topics {
		topics[index].Term = strings.Repeat("é", 70) + " " + strconv.Itoa(index)
	}
	if _, _, err := normalizeLifePulseTopics(topics); !errors.Is(err, ErrLifePulseNewsQueryInvalid) {
		t.Fatalf("normalizeLifePulseTopics(oversized encoded query) error = %v; want ErrLifePulseNewsQueryInvalid", err)
	}
}

func TestNormalizeLifePulseTopicsAcceptsThirtyTwoBoundedWholeLifeInterests(t *testing.T) {
	topics := makeLifePulseTopics(lifePulseNewsTopicLimit)
	for index := range topics {
		topics[index].Term = "Synthetic life interest " + strings.Repeat("x", index%24) + " life " + strconv.Itoa(index+1)
	}
	clean, query, err := normalizeLifePulseTopics(topics)
	if err != nil || len(clean) != 32 || query == "" {
		t.Fatalf("normalizeLifePulseTopics(32 interests) = %d topics, %q, %v", len(clean), query, err)
	}
}

func TestNormalizeLifePulseTopicsAcceptsWholeLifeInterestCategories(t *testing.T) {
	t.Parallel()
	for _, category := range []string{
		"sports", "politics", "news", "local", "world", "business", "technology", "science", "culture", "entertainment", "health",
		"food", "arts", "education", "travel", "environment", "weather", "public-safety", "consumer", "hobbies", "other",
	} {
		t.Run(category, func(t *testing.T) {
			if _, _, err := normalizeLifePulseTopics([]LifePulseTopic{{Category: category, Term: "Synthetic topic"}}); err != nil {
				t.Errorf("normalizeLifePulseTopics(%q) error = %v; want supported owner interest category", category, err)
			}
		})
	}
}

func TestGDELTLifePulseNewsReaderRejectsRedirectsAndNonJSONResponses(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name        string
		status      int
		contentType string
		body        string
		want        error
	}{
		{name: "redirect", status: http.StatusFound, contentType: "application/json", body: `{}`, want: ErrLifePulseNewsUnavailable},
		{name: "rate limited", status: http.StatusTooManyRequests, contentType: "text/plain", body: "try later", want: ErrLifePulseNewsRateLimited},
		{name: "html error body", status: http.StatusOK, contentType: "text/html", body: `<p>bad query</p>`, want: ErrLifePulseNewsInvalid},
		{name: "malformed json", status: http.StatusOK, contentType: "application/json", body: `not json`, want: ErrLifePulseNewsInvalid},
		{name: "missing article collection", status: http.StatusOK, contentType: "application/json", body: `{}`, want: ErrLifePulseNewsInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			defer server.Close()
			reader := NewGDELTLifePulseNewsReader()
			reader.endpoint = server.URL
			reader.httpClient = server.Client()
			_, err := reader.Search(context.Background(), []LifePulseTopic{{Category: "other", Term: "Synthetic test"}})
			if !errors.Is(err, test.want) {
				t.Errorf("Search() error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestNormalizeGDELTArticleRejectsUnsafeLinksAndBoundsTitles(t *testing.T) {
	t.Parallel()
	for _, rawURL := range []string{
		"javascript:alert(1)",
		"http://news.example.test/story",
		"https://user:pass@news.example.test/story",
		"https://news.example.test:8443/story",
		"https://news.example.test/story#fragment",
	} {
		if _, ok := normalizeGDELTArticle(rawURL, "Synthetic title", "", "English", "United States"); ok {
			t.Errorf("normalizeGDELTArticle(%q) accepted unsafe link", rawURL)
		}
	}
	title := strings.Repeat("S", 300)
	article, ok := normalizeGDELTArticle("https://news.example.test/story", title, "", "English", "United States")
	if !ok || len([]rune(article.Title)) != 240 {
		t.Errorf("normalized article title length = %d, ok = %v; want 240 runes", len([]rune(article.Title)), ok)
	}
}

func makeLifePulseTopics(count int) []LifePulseTopic {
	topics := make([]LifePulseTopic, count)
	for index := range topics {
		topics[index] = LifePulseTopic{Category: "other", Term: "Synthetic " + strconv.Itoa(index+1)}
	}
	return topics
}
