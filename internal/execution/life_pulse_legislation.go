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
	"strconv"
	"strings"
	"time"
)

const (
	congressGovBillEndpoint      = "https://api.congress.gov/v3/bill"
	congressGovBillTimeout       = 15 * time.Second
	congressGovBillResponseLimit = 3 << 20
	congressGovBillPageLimit     = 250
	congressGovBillResultLimit   = 25
	congressGovAPIKeyEnvironment = "BHG_CONGRESS_GOV_API_KEY"
)

var (
	ErrLifePulseLegislationUnavailable = errors.New("Life Pulse legislative source is unavailable")
	ErrLifePulseLegislationInvalid     = errors.New("Life Pulse legislative response is invalid")
	ErrLifePulseLegislationQuery       = errors.New("Life Pulse legislative interest selection is invalid")
	congressBillNumberPattern          = regexp.MustCompile(`^[0-9]{1,6}$`)
)

// LifePulseLegislationItem contains only bounded public bill metadata. The
// owner-selected interest phrase that matched it is returned to the local UI
// but is never sent to Congress.gov.
type LifePulseLegislationItem struct {
	Congress         int      `json:"congress"`
	BillType         string   `json:"billType"`
	BillNumber       string   `json:"billNumber"`
	Title            string   `json:"title"`
	LatestAction     string   `json:"latestAction,omitempty"`
	LatestActionDate string   `json:"latestActionDate,omitempty"`
	URL              string   `json:"url"`
	MatchedTerms     []string `json:"matchedTerms"`
}

type LifePulseLegislationResult struct {
	Provider        string                     `json:"provider"`
	Attribution     string                     `json:"attribution"`
	AttributionURL  string                     `json:"attributionUrl"`
	RetrievedAt     string                     `json:"retrievedAt"`
	Topics          []LifePulseTopic           `json:"topics"`
	Items           []LifePulseLegislationItem `json:"items"`
	ScannedCount    int                        `json:"scannedCount"`
	ProviderCount   int                        `json:"providerCount"`
	Truncated       bool                       `json:"truncated"`
	ReadOnly        bool                       `json:"readOnly"`
	RawDataRetained bool                       `json:"rawDataRetained"`
}

type LifePulseLegislationReader interface {
	Search(context.Context, []LifePulseTopic) (LifePulseLegislationResult, error)
}

type CongressGovLifePulseLegislationReader struct {
	httpClient *http.Client
	apiKey     string
	now        func() time.Time
	endpoint   string
}

type congressGovBillList struct {
	Bills []struct {
		Congress     int    `json:"congress"`
		Type         string `json:"type"`
		Number       string `json:"number"`
		Title        string `json:"title"`
		LatestAction struct {
			ActionDate string `json:"actionDate"`
			Text       string `json:"text"`
		} `json:"latestAction"`
	} `json:"bills"`
	Pagination struct {
		Count int `json:"count"`
	} `json:"pagination"`
}

func NewCongressGovLifePulseLegislationReader(apiKey string) *CongressGovLifePulseLegislationReader {
	return &CongressGovLifePulseLegislationReader{
		httpClient: publicObservationClient(congressGovBillTimeout),
		apiKey:     strings.TrimSpace(apiKey),
		now:        func() time.Time { return time.Now().UTC() },
		endpoint:   congressGovBillEndpoint,
	}
}

// NewConfiguredCongressGovLifePulseLegislationReader reads the optional API
// key only inside the execution plane. With no service configuration, the
// source stays unavailable and no request is made.
func NewConfiguredCongressGovLifePulseLegislationReader() LifePulseLegislationReader {
	key := strings.TrimSpace(os.Getenv(congressGovAPIKeyEnvironment))
	if key == "" {
		return nil
	}
	return NewCongressGovLifePulseLegislationReader(key)
}

func (reader *CongressGovLifePulseLegislationReader) Search(ctx context.Context, topics []LifePulseTopic) (LifePulseLegislationResult, error) {
	if reader == nil || reader.httpClient == nil || reader.now == nil || reader.endpoint == "" || reader.apiKey == "" || ctx == nil || ctx.Err() != nil {
		return LifePulseLegislationResult{}, ErrLifePulseLegislationUnavailable
	}
	cleanTopics, err := normalizeLifePulseLegislationTopics(topics)
	if err != nil {
		return LifePulseLegislationResult{}, err
	}
	endpoint, err := url.Parse(reader.endpoint)
	if err != nil || endpoint.Scheme != "https" || endpoint.Host != "api.congress.gov" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.Path != "/v3/bill" {
		return LifePulseLegislationResult{}, ErrLifePulseLegislationUnavailable
	}
	query := endpoint.Query()
	query.Set("format", "json")
	query.Set("limit", strconv.Itoa(congressGovBillPageLimit))
	query.Set("offset", "0")
	endpoint.RawQuery = query.Encode()
	requestCtx, cancel := context.WithTimeout(ctx, congressGovBillTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return LifePulseLegislationResult{}, ErrLifePulseLegislationUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	request.Header.Set("X-Api-Key", reader.apiKey)
	response, err := reader.httpClient.Do(request)
	if err != nil {
		return LifePulseLegislationResult{}, publicTransportError(nil, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return LifePulseLegislationResult{}, ErrLifePulseNewsRateLimited
	}
	if response.StatusCode != http.StatusOK {
		return LifePulseLegislationResult{}, ErrLifePulseLegislationUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return LifePulseLegislationResult{}, ErrLifePulseLegislationInvalid
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, congressGovBillResponseLimit+1))
	if err != nil || len(body) == 0 || len(body) > congressGovBillResponseLimit {
		return LifePulseLegislationResult{}, ErrLifePulseLegislationInvalid
	}
	var payload congressGovBillList
	if err := json.Unmarshal(body, &payload); err != nil || payload.Bills == nil || len(payload.Bills) > congressGovBillPageLimit || payload.Pagination.Count < len(payload.Bills) {
		return LifePulseLegislationResult{}, ErrLifePulseLegislationInvalid
	}
	items := make([]LifePulseLegislationItem, 0, min(len(payload.Bills), congressGovBillResultLimit))
	for _, bill := range payload.Bills {
		if len(items) >= congressGovBillResultLimit {
			break
		}
		item, ok := normalizeCongressGovBill(bill.Congress, bill.Type, bill.Number, bill.Title, bill.LatestAction.ActionDate, bill.LatestAction.Text, cleanTopics)
		if ok {
			items = append(items, item)
		}
	}
	return LifePulseLegislationResult{
		Provider: "Congress.gov API v3", Attribution: "Congress.gov · Library of Congress",
		AttributionURL: "https://www.congress.gov/", RetrievedAt: reader.now().UTC().Truncate(time.Second).Format(time.RFC3339),
		Topics: cleanTopics, Items: items, ScannedCount: len(payload.Bills), ProviderCount: payload.Pagination.Count,
		Truncated: payload.Pagination.Count > len(payload.Bills) || len(payload.Bills) == congressGovBillPageLimit,
		ReadOnly:  true, RawDataRetained: false,
	}, nil
}

func normalizeLifePulseLegislationTopics(topics []LifePulseTopic) ([]LifePulseTopic, error) {
	clean, _, err := normalizeLifePulseTopics(topics)
	if err != nil {
		return nil, ErrLifePulseLegislationQuery
	}
	politics := make([]LifePulseTopic, 0, len(clean))
	for _, topic := range clean {
		if topic.Category == "politics" {
			politics = append(politics, topic)
		}
	}
	if len(politics) == 0 {
		return nil, ErrLifePulseLegislationQuery
	}
	return politics, nil
}

func normalizeCongressGovBill(congress int, billType, number, rawTitle, rawActionDate, rawAction string, topics []LifePulseTopic) (LifePulseLegislationItem, bool) {
	billType = strings.ToUpper(strings.TrimSpace(billType))
	if congress < 1 || congress > 999 || !congressBillNumberPattern.MatchString(strings.TrimSpace(number)) {
		return LifePulseLegislationItem{}, false
	}
	slug, ok := congressBillTypeSlug[billType]
	if !ok {
		return LifePulseLegislationItem{}, false
	}
	title := boundedCongressText(rawTitle, 240)
	action := boundedCongressText(rawAction, 320)
	if title == "" {
		return LifePulseLegislationItem{}, false
	}
	matched := make([]string, 0, len(topics))
	searchText := strings.ToLower(title + " " + action)
	for _, topic := range topics {
		if strings.Contains(searchText, strings.ToLower(topic.Term)) {
			matched = append(matched, topic.Term)
		}
	}
	if len(matched) == 0 {
		return LifePulseLegislationItem{}, false
	}
	date := strings.TrimSpace(rawActionDate)
	if date != "" {
		parsed, err := time.Parse("2006-01-02", date)
		if err != nil || parsed.Format("2006-01-02") != date {
			date = ""
		}
	}
	number = strings.TrimSpace(number)
	return LifePulseLegislationItem{
		Congress: congress, BillType: billType, BillNumber: number, Title: title,
		LatestAction: action, LatestActionDate: date,
		URL:          "https://www.congress.gov/bill/" + strconv.Itoa(congress) + "th-congress/" + slug + "/" + number,
		MatchedTerms: matched,
	}, true
}

var congressBillTypeSlug = map[string]string{
	"HR": "house-bill", "S": "senate-bill", "HJRES": "house-joint-resolution", "SJRES": "senate-joint-resolution",
	"HCONRES": "house-concurrent-resolution", "SCONRES": "senate-concurrent-resolution", "HRES": "house-resolution", "SRES": "senate-resolution",
}

func boundedCongressText(raw string, limit int) string {
	clean := strings.TrimSpace(strings.Map(func(character rune) rune {
		if character < 0x20 || character == 0x7f {
			return ' '
		}
		return character
	}, raw))
	clean = strings.Join(strings.Fields(clean), " ")
	runes := []rune(clean)
	if len(runes) > limit {
		clean = string(runes[:limit])
	}
	return clean
}
