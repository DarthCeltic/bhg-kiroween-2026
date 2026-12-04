package execution

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	_ "time/tzdata"
)

const (
	nwsHourlyForecastURL       = "https://api.weather.gov/gridpoints/LWX/97,71/forecast/hourly"
	nwsActiveAlertsURL         = "https://api.weather.gov/alerts/active"
	nwsForecastTimeout         = 15 * time.Second
	nwsForecastResponseLimit   = 1 << 20
	nwsHourlyPeriodLimit       = 168
	nwsActiveAlertsLimit       = 50
	nwsAlertsResponseLimit     = 2 << 20
	nycTrafficFeedURL          = "https://linkdata.nyctmc.org/data/LinkSpeedQuery.txt"
	nycTrafficTimeout          = 15 * time.Second
	nycTrafficResponseLimit    = 4 << 20
	nycTrafficSampleLinkID     = "4616247"
	publicObservationUserAgent = "BHG-Local/1.0"
)

var (
	ErrPublicObservationUnavailable = errors.New("public observation source is unavailable")
	ErrPublicObservationInvalid     = errors.New("public observation response is invalid")
	ErrNWSAlertAreaInvalid          = errors.New("National Weather Service alert area is invalid")
	nwsWindSpeedPattern             = regexp.MustCompile("^([0-9]+(?:\\.[0-9]+)?)(?:\\s+to\\s+([0-9]+(?:\\.[0-9]+)?))?\\s*mph$")
	publicTextPattern               = regexp.MustCompile("^[A-Za-z0-9 ,.'()/+&-]{1,160}$")
	nwsHourlyURLPattern             = regexp.MustCompile(`^/gridpoints/[A-Z0-9]+/[0-9]+,[0-9]+/forecast/hourly$`)
	nwsIANATimeZonePattern          = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(?:/[A-Za-z0-9_+-]+)+$`)
)

// PublicObservationTransportError reports only a bounded transport phase. It
// intentionally withholds the raw network error, URL details, and response.
type PublicObservationTransportError struct {
	phase    string
	timedOut bool
}

func (err *PublicObservationTransportError) Error() string {
	if err == nil {
		return ErrPublicObservationUnavailable.Error()
	}
	return ErrPublicObservationUnavailable.Error()
}

func (err *PublicObservationTransportError) Unwrap() error {
	return ErrPublicObservationUnavailable
}

func (err *PublicObservationTransportError) PhaseName() string {
	if err == nil || !validPublicTransportPhase(err.phase) {
		return "request"
	}
	return err.phase
}

func (err *PublicObservationTransportError) TimedOut() bool {
	return err != nil && err.timedOut
}

func validPublicTransportPhase(value string) bool {
	switch value {
	case "request", "dns", "connect", "tls", "write", "response-headers":
		return true
	default:
		return false
	}
}

func tracePublicObservationRequest(request *http.Request) (*http.Request, *atomic.Value) {
	phase := &atomic.Value{}
	phase.Store("request")
	trace := &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { phase.Store("dns") },
		ConnectStart:      func(string, string) { phase.Store("connect") },
		TLSHandshakeStart: func() { phase.Store("tls") },
		GotConn:           func(httptrace.GotConnInfo) { phase.Store("write") },
		WroteRequest:      func(httptrace.WroteRequestInfo) { phase.Store("response-headers") },
	}
	return request.WithContext(httptrace.WithClientTrace(request.Context(), trace)), phase
}

func publicTransportError(phase *atomic.Value, cause error) error {
	phaseName := "request"
	if phase != nil {
		if value, ok := phase.Load().(string); ok && validPublicTransportPhase(value) {
			phaseName = value
		}
	}
	return &PublicObservationTransportError{phase: phaseName, timedOut: errors.Is(cause, context.DeadlineExceeded)}
}

type NWSHourlyPeriod struct {
	Name                 string  `json:"name"`
	StartTime            string  `json:"startTime"`
	EndTime              string  `json:"endTime"`
	TemperatureF         int     `json:"temperatureF"`
	WindSpeedLabel       string  `json:"windSpeedLabel"`
	WindSpeedMph         float64 `json:"windSpeedMph"`
	WindSpeedKnown       bool    `json:"windSpeedKnown"`
	PrecipitationPercent *int    `json:"precipitationPercent"`
	Summary              string  `json:"summary"`
}

type NWSHourlyForecastResult struct {
	Provider        string            `json:"provider"`
	Location        string            `json:"location"`
	TimeZone        string            `json:"timeZone"`
	SourceURL       string            `json:"sourceUrl"`
	UpdatedAt       string            `json:"updatedAt"`
	GeneratedAt     string            `json:"generatedAt"`
	RetrievedAt     string            `json:"retrievedAt"`
	Stale           bool              `json:"stale"`
	Periods         []NWSHourlyPeriod `json:"periods"`
	ReceiptSHA256   string            `json:"receiptSha256"`
	ReadOnly        bool              `json:"readOnly"`
	RawDataRetained bool              `json:"rawDataRetained"`
}

type NWSHourlyForecastReader interface {
	Read(context.Context) (NWSHourlyForecastResult, error)
}

type NWSHourlyForecastReadService struct {
	httpClient *http.Client
	now        func() time.Time
	endpoint   string
}

type NWSActiveAlert struct {
	Event       string `json:"event"`
	Headline    string `json:"headline,omitempty"`
	Area        string `json:"area"`
	Severity    string `json:"severity"`
	Certainty   string `json:"certainty"`
	Urgency     string `json:"urgency"`
	SentAt      string `json:"sentAt"`
	EffectiveAt string `json:"effectiveAt,omitempty"`
	ExpiresAt   string `json:"expiresAt,omitempty"`
	SourceURL   string `json:"sourceUrl"`
}

type NWSActiveAlertsResult struct {
	Provider        string           `json:"provider"`
	Area            string           `json:"area"`
	SourceURL       string           `json:"sourceUrl"`
	RetrievedAt     string           `json:"retrievedAt"`
	Alerts          []NWSActiveAlert `json:"alerts"`
	Truncated       bool             `json:"truncated"`
	ReadOnly        bool             `json:"readOnly"`
	RawDataRetained bool             `json:"rawDataRetained"`
}

type NWSActiveAlertsReader interface {
	Read(context.Context, string) (NWSActiveAlertsResult, error)
}

type NWSActiveAlertsReadService struct {
	httpClient *http.Client
	now        func() time.Time
	endpoint   string
}

type nwsActiveAlertsEnvelope struct {
	Features []struct {
		ID         string `json:"id"`
		Properties struct {
			Event       string `json:"event"`
			Headline    string `json:"headline"`
			Area        string `json:"areaDesc"`
			Severity    string `json:"severity"`
			Certainty   string `json:"certainty"`
			Urgency     string `json:"urgency"`
			Status      string `json:"status"`
			MessageType string `json:"messageType"`
			Sent        string `json:"sent"`
			Effective   string `json:"effective"`
			Expires     string `json:"expires"`
		} `json:"properties"`
	} `json:"features"`
}

func NewNWSActiveAlertsReadService() *NWSActiveAlertsReadService {
	return &NWSActiveAlertsReadService{
		httpClient: publicObservationClient(nwsForecastTimeout),
		now:        func() time.Time { return time.Now().UTC() },
		endpoint:   nwsActiveAlertsURL,
	}
}

func (service *NWSActiveAlertsReadService) Read(ctx context.Context, area string) (NWSActiveAlertsResult, error) {
	if service == nil || service.httpClient == nil || service.now == nil || service.endpoint != nwsActiveAlertsURL {
		return NWSActiveAlertsResult{}, ErrPublicObservationUnavailable
	}
	area = strings.ToUpper(strings.TrimSpace(area))
	if !validNWSAlertArea(area) {
		return NWSActiveAlertsResult{}, ErrNWSAlertAreaInvalid
	}
	endpoint, err := url.Parse(nwsActiveAlertsURL)
	if err != nil {
		return NWSActiveAlertsResult{}, ErrPublicObservationUnavailable
	}
	query := endpoint.Query()
	query.Set("area", area)
	endpoint.RawQuery = query.Encode()

	requestCtx, cancel := context.WithTimeout(ctx, nwsForecastTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return NWSActiveAlertsResult{}, ErrPublicObservationUnavailable
	}
	request.Header.Set("Accept", "application/geo+json, application/json")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	request, phase := tracePublicObservationRequest(request)
	response, err := service.httpClient.Do(request)
	if err != nil {
		return NWSActiveAlertsResult{}, publicTransportError(phase, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return NWSActiveAlertsResult{}, ErrPublicObservationUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, nwsAlertsResponseLimit+1))
	if err != nil || len(body) == 0 || len(body) > nwsAlertsResponseLimit {
		return NWSActiveAlertsResult{}, ErrPublicObservationInvalid
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/geo+json" && mediaType != "application/json" {
		return NWSActiveAlertsResult{}, ErrPublicObservationInvalid
	}
	var payload nwsActiveAlertsEnvelope
	if err := json.Unmarshal(body, &payload); err != nil || payload.Features == nil {
		return NWSActiveAlertsResult{}, ErrPublicObservationInvalid
	}
	retrievedAt := service.now().UTC().Truncate(time.Second)
	result := NWSActiveAlertsResult{
		Provider:        "National Weather Service",
		Area:            area,
		SourceURL:       endpoint.String(),
		RetrievedAt:     retrievedAt.Format(time.RFC3339),
		Alerts:          make([]NWSActiveAlert, 0, min(len(payload.Features), nwsActiveAlertsLimit)),
		ReadOnly:        true,
		RawDataRetained: false,
	}
	for _, feature := range payload.Features {
		alert, ok := normalizeNWSActiveAlert(feature.ID, feature.Properties, retrievedAt)
		if !ok {
			continue
		}
		if len(result.Alerts) == nwsActiveAlertsLimit {
			result.Truncated = true
			break
		}
		result.Alerts = append(result.Alerts, alert)
	}
	return result, nil
}

func validNWSAlertArea(area string) bool {
	switch area {
	case "AL", "AK", "AZ", "AR", "CA", "CO", "CT", "DE", "DC", "FL", "GA", "HI", "ID", "IL", "IN", "IA", "KS", "KY", "LA", "ME", "MD", "MA", "MI", "MN", "MS", "MO", "MT", "NE", "NV", "NH", "NJ", "NM", "NY", "NC", "ND", "OH", "OK", "OR", "PA", "RI", "SC", "SD", "TN", "TX", "UT", "VT", "VA", "WA", "WV", "WI", "WY", "AS", "GU", "MP", "PR", "VI":
		return true
	default:
		return false
	}
}

func normalizeNWSActiveAlert(rawID string, source struct {
	Event       string `json:"event"`
	Headline    string `json:"headline"`
	Area        string `json:"areaDesc"`
	Severity    string `json:"severity"`
	Certainty   string `json:"certainty"`
	Urgency     string `json:"urgency"`
	Status      string `json:"status"`
	MessageType string `json:"messageType"`
	Sent        string `json:"sent"`
	Effective   string `json:"effective"`
	Expires     string `json:"expires"`
}, now time.Time) (NWSActiveAlert, bool) {
	if strings.TrimSpace(source.Status) != "Actual" || source.MessageType != "Alert" && source.MessageType != "Update" {
		return NWSActiveAlert{}, false
	}
	event, ok := normalizePublicObservationText(source.Event, 120)
	if !ok {
		return NWSActiveAlert{}, false
	}
	area, ok := normalizePublicObservationText(source.Area, 320)
	if !ok {
		return NWSActiveAlert{}, false
	}
	severity := strings.TrimSpace(source.Severity)
	certainty := strings.TrimSpace(source.Certainty)
	urgency := strings.TrimSpace(source.Urgency)
	if !oneOf(severity, "Extreme", "Severe", "Moderate", "Minor", "Unknown") ||
		!oneOf(certainty, "Observed", "Likely", "Possible", "Unlikely", "Unknown") ||
		!oneOf(urgency, "Immediate", "Expected", "Future", "Past", "Unknown") {
		return NWSActiveAlert{}, false
	}
	sent, err := time.Parse(time.RFC3339, strings.TrimSpace(source.Sent))
	if err != nil || sent.After(now.Add(5*time.Minute)) {
		return NWSActiveAlert{}, false
	}
	expiresAt := ""
	if source.Expires != "" {
		expires, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(source.Expires))
		if parseErr != nil || !expires.After(now) {
			return NWSActiveAlert{}, false
		}
		expiresAt = expires.UTC().Format(time.RFC3339)
	}
	effectiveAt := ""
	if source.Effective != "" {
		effective, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(source.Effective))
		if parseErr != nil {
			return NWSActiveAlert{}, false
		}
		effectiveAt = effective.UTC().Format(time.RFC3339)
	}
	headline := ""
	if source.Headline != "" {
		headline, _ = normalizePublicObservationText(source.Headline, 240)
	}
	parsedID, err := url.Parse(strings.TrimSpace(rawID))
	if err != nil || parsedID.Scheme != "https" || !strings.EqualFold(parsedID.Hostname(), "api.weather.gov") || parsedID.Port() != "" && parsedID.Port() != "443" || parsedID.User != nil || parsedID.Fragment != "" || parsedID.RawQuery != "" || !strings.HasPrefix(parsedID.Path, "/alerts/") {
		return NWSActiveAlert{}, false
	}
	return NWSActiveAlert{
		Event: event, Headline: headline, Area: area, Severity: severity, Certainty: certainty, Urgency: urgency,
		SentAt: sent.UTC().Format(time.RFC3339), EffectiveAt: effectiveAt, ExpiresAt: expiresAt,
		SourceURL: parsedID.String(),
	}, true
}

func normalizePublicObservationText(value string, maxRunes int) (string, bool) {
	value = strings.TrimSpace(strings.Map(func(character rune) rune {
		if character < 0x20 && character != '\t' || character == 0x7f {
			return ' '
		}
		return character
	}, value))
	value = strings.Join(strings.Fields(value), " ")
	if value == "" {
		return "", false
	}
	runes := []rune(value)
	if len(runes) > maxRunes {
		value = string(runes[:maxRunes])
	}
	return value, true
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

type nwsHourlyEnvelope struct {
	Properties struct {
		UpdatedAt   string `json:"updateTime"`
		GeneratedAt string `json:"generatedAt"`
		Periods     []struct {
			Name                string `json:"name"`
			StartTime           string `json:"startTime"`
			EndTime             string `json:"endTime"`
			Temperature         int    `json:"temperature"`
			TemperatureUnit     string `json:"temperatureUnit"`
			WindSpeed           string `json:"windSpeed"`
			PrecipitationChance struct {
				Value *float64 `json:"value"`
			} `json:"probabilityOfPrecipitation"`
			ShortForecast string `json:"shortForecast"`
		} `json:"periods"`
	} `json:"properties"`
}

type nwsPointsEnvelope struct {
	Properties struct {
		ForecastHourly string `json:"forecastHourly"`
		TimeZone       string `json:"timeZone"`
	} `json:"properties"`
}

// NWSLocationHourlyForecastReader reads a forecast for an owner-selected point.
// The point is rounded before it is sent to the public NWS API.
type NWSLocationHourlyForecastReader interface {
	ReadAt(context.Context, float64, float64) (NWSHourlyForecastResult, error)
}

func NewNWSHourlyForecastReadService() *NWSHourlyForecastReadService {
	return &NWSHourlyForecastReadService{
		httpClient: publicObservationClient(nwsForecastTimeout),
		now:        func() time.Time { return time.Now().UTC() },
		endpoint:   nwsHourlyForecastURL,
	}
}

func (service *NWSHourlyForecastReadService) Read(ctx context.Context) (NWSHourlyForecastResult, error) {
	if service == nil || service.httpClient == nil || service.now == nil || service.endpoint != nwsHourlyForecastURL {
		return NWSHourlyForecastResult{}, ErrPublicObservationUnavailable
	}
	requestCtx, cancel := context.WithTimeout(ctx, nwsForecastTimeout)
	defer cancel()
	return service.readForecast(requestCtx, nwsHourlyForecastURL, "Washington Monument · fixed public forecast grid", "America/New_York")
}

func (service *NWSHourlyForecastReadService) ReadAt(ctx context.Context, latitude, longitude float64) (NWSHourlyForecastResult, error) {
	if service == nil || service.httpClient == nil || service.now == nil || service.endpoint != nwsHourlyForecastURL {
		return NWSHourlyForecastResult{}, ErrPublicObservationUnavailable
	}
	if math.IsNaN(latitude) || math.IsInf(latitude, 0) || latitude < -90 || latitude > 90 ||
		math.IsNaN(longitude) || math.IsInf(longitude, 0) || longitude < -180 || longitude > 180 {
		return NWSHourlyForecastResult{}, ErrNWSForecastLocationInvalid
	}
	// Weather is served by a coarse grid. Round to roughly 1 km before sending
	// coordinates to NWS so the request does not reveal the user's exact point.
	latitude = math.Round(latitude*100) / 100
	longitude = math.Round(longitude*100) / 100
	pointURL := "https://api.weather.gov/points/" + strconv.FormatFloat(latitude, 'f', 2, 64) + "," + strconv.FormatFloat(longitude, 'f', 2, 64)
	requestCtx, cancel := context.WithTimeout(ctx, nwsForecastTimeout)
	defer cancel()

	body, err := service.readJSON(requestCtx, pointURL, nwsForecastResponseLimit)
	if err != nil {
		return NWSHourlyForecastResult{}, err
	}
	var point nwsPointsEnvelope
	if err := json.Unmarshal(body, &point); err != nil || !validNWSHourlyForecastURL(point.Properties.ForecastHourly) || !validNWSIANATimeZone(point.Properties.TimeZone) {
		return NWSHourlyForecastResult{}, ErrPublicObservationInvalid
	}
	location := fmt.Sprintf("Owner-selected forecast point %.2f, %.2f · coordinates rounded to 0.01°", latitude, longitude)
	return service.readForecast(requestCtx, point.Properties.ForecastHourly, location, point.Properties.TimeZone)
}

var ErrNWSForecastLocationInvalid = errors.New("National Weather Service forecast point is invalid")

func validNWSHourlyForecastURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "api.weather.gov" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.RawPath != "" {
		return false
	}
	return nwsHourlyURLPattern.MatchString(parsed.Path)
}

func validNWSIANATimeZone(value string) bool {
	if len(value) > 64 || !nwsIANATimeZonePattern.MatchString(value) {
		return false
	}
	_, err := time.LoadLocation(value)
	return err == nil
}

func (service *NWSHourlyForecastReadService) readForecast(ctx context.Context, endpoint, location, timeZone string) (NWSHourlyForecastResult, error) {
	body, err := service.readJSON(ctx, endpoint, nwsForecastResponseLimit)
	if err != nil {
		return NWSHourlyForecastResult{}, err
	}
	var envelope nwsHourlyEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil || len(envelope.Properties.Periods) == 0 {
		return NWSHourlyForecastResult{}, ErrPublicObservationInvalid
	}
	updatedAt, err := time.Parse(time.RFC3339, envelope.Properties.UpdatedAt)
	if err != nil {
		return NWSHourlyForecastResult{}, ErrPublicObservationInvalid
	}
	generatedAt, err := time.Parse(time.RFC3339, envelope.Properties.GeneratedAt)
	if err != nil {
		return NWSHourlyForecastResult{}, ErrPublicObservationInvalid
	}

	retrievedAt := service.now().UTC().Truncate(time.Second)
	result := NWSHourlyForecastResult{
		Provider:        "National Weather Service",
		Location:        location,
		TimeZone:        timeZone,
		SourceURL:       endpoint,
		UpdatedAt:       updatedAt.UTC().Format(time.RFC3339),
		GeneratedAt:     generatedAt.UTC().Format(time.RFC3339),
		RetrievedAt:     retrievedAt.Format(time.RFC3339),
		Stale:           updatedAt.After(retrievedAt.Add(time.Minute)) || retrievedAt.Sub(updatedAt) > 3*time.Hour,
		Periods:         make([]NWSHourlyPeriod, 0, nwsHourlyPeriodLimit),
		ReadOnly:        true,
		RawDataRetained: false,
	}
	for _, source := range envelope.Properties.Periods {
		if len(result.Periods) >= nwsHourlyPeriodLimit {
			break
		}
		start, startErr := time.Parse(time.RFC3339, source.StartTime)
		end, endErr := time.Parse(time.RFC3339, source.EndTime)
		if startErr != nil || endErr != nil || !end.After(start) {
			continue
		}
		tempF := source.Temperature
		switch source.TemperatureUnit {
		case "F":
		case "C":
			tempF = int(float64(source.Temperature)*9.0/5.0 + 32.0)
		default:
			continue
		}
		windLabel, windMph, windKnown := boundedWindSpeed(source.WindSpeed)
		summary := boundedPublicText(source.ShortForecast)
		period := NWSHourlyPeriod{
			Name:           formatNWSPeriodLabel(start, end),
			StartTime:      start.UTC().Format(time.RFC3339),
			EndTime:        end.UTC().Format(time.RFC3339),
			TemperatureF:   tempF,
			WindSpeedLabel: windLabel,
			WindSpeedMph:   windMph,
			WindSpeedKnown: windKnown,
			Summary:        summary,
		}
		if source.PrecipitationChance.Value != nil {
			if *source.PrecipitationChance.Value < 0 || *source.PrecipitationChance.Value > 100 {
				return NWSHourlyForecastResult{}, ErrPublicObservationInvalid
			}
			value := int(*source.PrecipitationChance.Value + 0.5)
			period.PrecipitationPercent = &value
		}
		result.Periods = append(result.Periods, period)
	}
	if len(result.Periods) == 0 {
		return NWSHourlyForecastResult{}, ErrPublicObservationInvalid
	}
	result.ReceiptSHA256 = digestPublicObservationJSON(result)
	return result, nil
}

func (service *NWSHourlyForecastReadService) readJSON(ctx context.Context, endpoint string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, ErrPublicObservationUnavailable
	}
	request.Header.Set("Accept", "application/geo+json, application/json")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	request, phase := tracePublicObservationRequest(request)
	response, err := service.httpClient.Do(request)
	if err != nil {
		return nil, publicTransportError(phase, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, ErrPublicObservationUnavailable
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/geo+json" && mediaType != "application/json" {
		return nil, ErrPublicObservationInvalid
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) == 0 || int64(len(body)) > limit {
		return nil, ErrPublicObservationInvalid
	}
	return body, nil
}

type NYCTrafficSpeedObservation struct {
	Provider            string `json:"provider"`
	SourceURL           string `json:"sourceUrl"`
	LinkID              string `json:"linkId"`
	Segment             string `json:"segment"`
	Borough             string `json:"borough"`
	SensorRecordPresent bool   `json:"sensorRecordPresent"`
	SourceUpdatedAt     string `json:"sourceUpdatedAt"`
	RetrievedAt         string `json:"retrievedAt"`
	Stale               bool   `json:"stale"`
	Disclaimer          string `json:"disclaimer"`
	ReceiptSHA256       string `json:"receiptSha256"`
	ReadOnly            bool   `json:"readOnly"`
	RawDataRetained     bool   `json:"rawDataRetained"`
}

type NYCTrafficSpeedReader interface {
	Read(context.Context) (NYCTrafficSpeedObservation, error)
}

type NYCTrafficSpeedReadService struct {
	httpClient *http.Client
	now        func() time.Time
	endpoint   string
	location   *time.Location
}

func NewNYCTrafficSpeedReadService() *NYCTrafficSpeedReadService {
	location, _ := time.LoadLocation("America/New_York")
	return &NYCTrafficSpeedReadService{
		// The official NYC DOT feed currently stalls the Go TLS 1.3 handshake.
		// A TLS 1.2-only client succeeds while retaining normal certificate checks.
		httpClient: publicObservationClientTLS12Only(nycTrafficTimeout),
		now:        func() time.Time { return time.Now().UTC() },
		endpoint:   nycTrafficFeedURL,
		location:   location,
	}
}

func (service *NYCTrafficSpeedReadService) Read(ctx context.Context) (NYCTrafficSpeedObservation, error) {
	if service == nil || service.httpClient == nil || service.now == nil ||
		service.endpoint != nycTrafficFeedURL || service.location == nil {
		return NYCTrafficSpeedObservation{}, ErrPublicObservationUnavailable
	}
	requestCtx, cancel := context.WithTimeout(ctx, nycTrafficTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, nycTrafficFeedURL, nil)
	if err != nil {
		return NYCTrafficSpeedObservation{}, ErrPublicObservationUnavailable
	}
	request.Header.Set("Accept", "text/plain")
	request.Header.Set("User-Agent", publicObservationUserAgent)
	request, phase := tracePublicObservationRequest(request)
	response, err := service.httpClient.Do(request)
	if err != nil {
		return NYCTrafficSpeedObservation{}, publicTransportError(phase, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return NYCTrafficSpeedObservation{}, ErrPublicObservationUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, nycTrafficResponseLimit+1))
	if err != nil || len(body) == 0 || len(body) > nycTrafficResponseLimit {
		return NYCTrafficSpeedObservation{}, ErrPublicObservationInvalid
	}
	observation, err := parseNYCTrafficFeed(body, service.now().UTC(), service.location)
	if err != nil {
		return NYCTrafficSpeedObservation{}, err
	}
	observation.ReceiptSHA256 = digestPublicObservationJSON(observation)
	return observation, nil
}

func parseNYCTrafficFeed(body []byte, retrievedAt time.Time, location *time.Location) (NYCTrafficSpeedObservation, error) {
	reader := csv.NewReader(strings.NewReader(string(body)))
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 2 {
		return NYCTrafficSpeedObservation{}, ErrPublicObservationInvalid
	}
	indices := make(map[string]int)
	for index, name := range rows[0] {
		indices[strings.ToLower(strings.Trim(name, " \""))] = index
	}
	get := func(row []string, name string) string {
		index, ok := indices[name]
		if !ok || index >= len(row) {
			return ""
		}
		return strings.Trim(row[index], " \"")
	}
	for _, row := range rows[1:] {
		if get(row, "linkid") != nycTrafficSampleLinkID {
			continue
		}
		sourceTime, timeErr := time.ParseInLocation("1/2/2006 15:04:05", get(row, "dataasof"), location)
		segment := boundedPublicText(get(row, "linkname"))
		borough := boundedPublicText(get(row, "borough"))
		if timeErr != nil || segment == "Source text unavailable" || borough == "Source text unavailable" {
			return NYCTrafficSpeedObservation{}, ErrPublicObservationInvalid
		}
		freshness := retrievedAt.Sub(sourceTime)
		stale := freshness < -time.Minute || freshness > 5*time.Minute
		result := NYCTrafficSpeedObservation{
			Provider:            "NYC DOT Traffic Management Center",
			SourceURL:           nycTrafficFeedURL,
			LinkID:              nycTrafficSampleLinkID,
			Segment:             segment,
			Borough:             borough,
			SensorRecordPresent: true,
			SourceUpdatedAt:     sourceTime.UTC().Format(time.RFC3339),
			RetrievedAt:         retrievedAt.UTC().Truncate(time.Second).Format(time.RFC3339),
			Stale:               stale,
			Disclaimer:          "This application may contain and/or utilize information which was originally compiled by the New York City Department of Transportation (NYC DOT) for governmental purposes; the information may subsequently been modified by entity/entities other than NYC DOT. NYC DOT and the City of New York make no representation as to the accuracy or usefulness of the information provided by this application or the information's suitability for any purpose and disclaim any liability for omissions or errors that may be contained therein. The public is advised to observe posted signage for compliance with applicable laws and regulations.",
			ReadOnly:            true,
			RawDataRetained:     false,
		}
		return result, nil
	}
	return NYCTrafficSpeedObservation{}, ErrPublicObservationInvalid
}

func boundedWindSpeed(value string) (string, float64, bool) {
	value = strings.TrimSpace(value)
	match := nwsWindSpeedPattern.FindStringSubmatch(value)
	if match == nil {
		return "Wind speed unavailable", 0, false
	}
	minimum, err := strconv.ParseFloat(match[1], 64)
	if err != nil || minimum < 0 || minimum > 200 {
		return "Wind speed unavailable", 0, false
	}
	if match[2] != "" {
		maximum, maxErr := strconv.ParseFloat(match[2], 64)
		if maxErr != nil || maximum < minimum || maximum > 200 {
			return "Wind speed unavailable", 0, false
		}
		return fmt.Sprintf("%.0f to %.0f mph", minimum, maximum), 0, false
	}
	return fmt.Sprintf("%.0f mph", minimum), minimum, true
}

func boundedPublicText(value string) string {
	value = strings.TrimSpace(value)
	if !publicTextPattern.MatchString(value) {
		return "Source text unavailable"
	}
	return value
}

func formatNWSPeriodLabel(start, end time.Time) string {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		return start.UTC().Format("Jan 2, 15:04 MST") + " to " + end.UTC().Format("Jan 2, 15:04 MST")
	}
	return start.In(location).Format("Mon Jan 2, 3:04 PM MST") + " to " + end.In(location).Format("Mon Jan 2, 3:04 PM MST")
}

func publicObservationClient(timeout time.Duration) *http.Client {
	return publicObservationClientWithTLSBounds(timeout, tls.VersionTLS12, 0)
}

func publicObservationClientTLS12Only(timeout time.Duration) *http.Client {
	return publicObservationClientWithTLSBounds(timeout, tls.VersionTLS12, tls.VersionTLS12)
}

func publicObservationClientWithTLSBounds(timeout time.Duration, minimumVersion, maximumVersion uint16) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{MinVersion: minimumVersion, MaxVersion: maximumVersion},
		},
		Timeout: timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func digestPublicObservationJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
