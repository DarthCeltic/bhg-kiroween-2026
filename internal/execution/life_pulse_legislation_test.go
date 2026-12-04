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

type congressGovSyntheticTransport func(*http.Request) (*http.Response, error)

func (transport congressGovSyntheticTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func congressGovSyntheticResponse(request *http.Request, status int, contentType, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{contentType}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}
}

func TestCongressGovLifePulseReaderMatchesPoliticsTermsLocally(t *testing.T) {
	t.Parallel()
	const syntheticResponse = `{"bills":[
{"congress":119,"type":"HR","number":"1234","title":"Synthetic Clean Water Funding Act","latestAction":{"actionDate":"2026-11-19","text":"Referred to the Committee on Synthetic Water."}},
{"congress":119,"type":"S","number":"42","title":"Synthetic Clean Energy Act","latestAction":{"actionDate":"2026-11-18","text":"Read twice and referred to committee."}},
{"congress":119,"type":"UNKNOWN","number":"3","title":"Synthetic clean water unknown bill"},
{"congress":119,"type":"HR","number":"9","title":"Synthetic unmatched unsafe title\u0001"}],"pagination":{"count":300}}`
	reader := NewCongressGovLifePulseLegislationReader("synthetic-congress-key")
	reader.httpClient = &http.Client{Transport: congressGovSyntheticTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Path != "/v3/bill" {
			t.Errorf("request = %s %s, want fixed Congress.gov bill-list path", r.Method, r.URL.Path)
		}
		if r.URL.Scheme != "https" || r.URL.Host != "api.congress.gov" {
			t.Errorf("request target = %s, want fixed official HTTPS host", r.URL.String())
		}
		query := r.URL.Query()
		if query.Get("format") != "json" || query.Get("limit") != "250" || query.Get("offset") != "0" || query.Get("api_key") != "" || query.Get("q") != "" {
			t.Errorf("request query = %v, want bounded fixed metadata and no owner interests or key", query)
		}
		if r.Header.Get("X-Api-Key") != "synthetic-congress-key" {
			t.Errorf("X-Api-Key = %q, want server-side synthetic key", r.Header.Get("X-Api-Key"))
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("Accept = %q, want application/json", r.Header.Get("Accept"))
		}
		return congressGovSyntheticResponse(r, http.StatusOK, "application/json; charset=utf-8", syntheticResponse), nil
	})}
	reader.now = func() time.Time { return time.Date(2026, time.November, 20, 9, 30, 0, 0, time.UTC) }
	result, err := reader.Search(context.Background(), []LifePulseTopic{
		{Category: "politics", Term: " Clean water "},
		{Category: "politics", Term: "clean energy"},
		{Category: "sports", Term: "WNBA"},
	})
	if err != nil {
		t.Fatalf("Search() error = %v, want nil", err)
	}
	if result.Provider != "Congress.gov API v3" || result.AttributionURL != "https://www.congress.gov/" ||
		result.RetrievedAt != "2026-11-20T09:30:00Z" || result.ScannedCount != 4 || result.ProviderCount != 300 || !result.Truncated ||
		!result.ReadOnly || result.RawDataRetained || len(result.Topics) != 2 || len(result.Items) != 2 {
		t.Fatalf("bounded legislative result = %#v", result)
	}
	if result.Items[0].Title != "Synthetic Clean Water Funding Act" || result.Items[0].LatestActionDate != "2026-11-19" ||
		result.Items[0].URL != "https://www.congress.gov/bill/119th-congress/house-bill/1234" || len(result.Items[0].MatchedTerms) != 1 || result.Items[0].MatchedTerms[0] != "Clean water" {
		t.Errorf("first normalized item = %#v", result.Items[0])
	}
	if result.Items[1].Title != "Synthetic Clean Energy Act" || result.Items[1].URL != "https://www.congress.gov/bill/119th-congress/senate-bill/42" {
		t.Errorf("second normalized item = %#v", result.Items[1])
	}
	encoded, err := json.Marshal(result)
	if err != nil || strings.Contains(string(encoded), "synthetic-congress-key") || strings.Contains(string(encoded), "owner interest query") {
		t.Errorf("response serialization leaked configuration or query: %s, %v", encoded, err)
	}
}

func TestCongressGovLifePulseReaderRejectsInvalidTopicsAndProviderReplies(t *testing.T) {
	t.Parallel()
	const repeatedBill = `{"congress":119,"type":"HR","number":"3","title":"Synthetic climate bill"},`
	tooManyBills := `{"bills":[` + strings.TrimSuffix(strings.Repeat(repeatedBill, congressGovBillPageLimit+1), ",") + `],"pagination":{"count":251}}`
	for _, test := range []struct {
		name    string
		topics  []LifePulseTopic
		status  int
		content string
		body    string
		wantErr error
	}{
		{name: "sports-only topics", topics: []LifePulseTopic{{Category: "sports", Term: "WNBA"}}, status: http.StatusOK, content: "application/json", body: `{"bills":[],"pagination":{"count":0}}`, wantErr: ErrLifePulseLegislationQuery},
		{name: "invalid interest", topics: []LifePulseTopic{{Category: "politics", Term: `climate" OR`}}, status: http.StatusOK, content: "application/json", body: `{"bills":[],"pagination":{"count":0}}`, wantErr: ErrLifePulseLegislationQuery},
		{name: "rate limited", topics: []LifePulseTopic{{Category: "politics", Term: "climate"}}, status: http.StatusTooManyRequests, content: "application/json", body: `{}`, wantErr: ErrLifePulseNewsRateLimited},
		{name: "unexpected media type", topics: []LifePulseTopic{{Category: "politics", Term: "climate"}}, status: http.StatusOK, content: "text/plain", body: `{}`, wantErr: ErrLifePulseLegislationInvalid},
		{name: "missing bills", topics: []LifePulseTopic{{Category: "politics", Term: "climate"}}, status: http.StatusOK, content: "application/json", body: `{"pagination":{"count":0}}`, wantErr: ErrLifePulseLegislationInvalid},
		{name: "count below returned bills", topics: []LifePulseTopic{{Category: "politics", Term: "climate"}}, status: http.StatusOK, content: "application/json", body: `{"bills":[{"congress":119,"type":"HR","number":"3","title":"Synthetic climate bill"}],"pagination":{"count":0}}`, wantErr: ErrLifePulseLegislationInvalid},
		{name: "provider exceeds bounded page", topics: []LifePulseTopic{{Category: "politics", Term: "climate"}}, status: http.StatusOK, content: "application/json", body: tooManyBills, wantErr: ErrLifePulseLegislationInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := NewCongressGovLifePulseLegislationReader("synthetic-key")
			reader.httpClient = &http.Client{Transport: congressGovSyntheticTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.Scheme != "https" || request.URL.Host != "api.congress.gov" || request.URL.Path != "/v3/bill" {
					t.Errorf("request target = %s, want fixed Congress.gov URL", request.URL.String())
				}
				return congressGovSyntheticResponse(request, test.status, test.content, test.body), nil
			})}
			_, err := reader.Search(context.Background(), test.topics)
			if !errors.Is(err, test.wantErr) {
				t.Errorf("Search() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestCongressGovReaderRejectsRedirectTargetBeforeFollowing(t *testing.T) {
	t.Parallel()
	var requested *url.URL
	reader := NewCongressGovLifePulseLegislationReader("synthetic-key")
	reader.httpClient = &http.Client{Transport: congressGovSyntheticTransport(func(request *http.Request) (*http.Response, error) {
		copy := *request.URL
		requested = &copy
		return congressGovSyntheticResponse(request, http.StatusFound, "text/plain", "redirects are refused"), nil
	})}
	_, err := reader.Search(context.Background(), []LifePulseTopic{{Category: "politics", Term: "climate"}})
	if !errors.Is(err, ErrLifePulseLegislationUnavailable) || requested == nil || requested.Host != "api.congress.gov" {
		t.Fatalf("redirect response error=%v requested=%v, want refusal on official host", err, requested)
	}
}

func TestNormalizeCongressGovBillUsesBoundedCanonicalLinks(t *testing.T) {
	t.Parallel()
	topics := []LifePulseTopic{{Category: "politics", Term: "climate"}}
	if _, ok := normalizeCongressGovBill(119, "HR", "12/3", "climate bill", "2026-11-20", "Introduced", topics); ok {
		t.Fatal("bill number with path delimiter was accepted")
	}
	item, ok := normalizeCongressGovBill(119, "HJRES", "3", "  Synthetic\nclimate resolution  ", "bad-date", "  Referred\u0001 to committee  ", topics)
	if !ok || item.URL != "https://www.congress.gov/bill/119th-congress/house-joint-resolution/3" || item.LatestActionDate != "" || item.Title != "Synthetic climate resolution" || item.LatestAction != "Referred to committee" {
		t.Fatalf("normalizeCongressGovBill() = %#v, %t", item, ok)
	}
}

func TestConfiguredCongressGovReaderRequiresServiceKey(t *testing.T) {
	t.Setenv(congressGovAPIKeyEnvironment, "")
	if reader := NewConfiguredCongressGovLifePulseLegislationReader(); reader != nil {
		t.Fatalf("unconfigured reader = %#v, want nil", reader)
	}
	t.Setenv(congressGovAPIKeyEnvironment, "synthetic-key")
	if _, ok := NewConfiguredCongressGovLifePulseLegislationReader().(*CongressGovLifePulseLegislationReader); !ok {
		t.Fatal("configured reader does not have the Congress.gov implementation")
	}
}
