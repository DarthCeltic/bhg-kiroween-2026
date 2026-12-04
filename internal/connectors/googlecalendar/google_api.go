package googlecalendar

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

type tokenBundle struct {
	AccessToken             string    `json:"access_token"`
	RefreshToken            string    `json:"refresh_token"`
	ExpiresAt               time.Time `json:"expires_at"`
	Scope                   string    `json:"scope"`
	HandleKey               []byte    `json:"handle_key"`
	ConnectedAt             time.Time `json:"connected_at"`
	SelectedCalendarID      string    `json:"selected_calendar_id,omitempty"`
	SelectedCalendarSummary string    `json:"selected_calendar_summary,omitempty"`
}

func (bundle *tokenBundle) wipe() {
	if bundle == nil {
		return
	}
	bundle.AccessToken = ""
	bundle.RefreshToken = ""
	bundle.Scope = ""
	bundle.SelectedCalendarID = ""
	bundle.SelectedCalendarSummary = ""
	bundle.ExpiresAt = time.Time{}
	bundle.ConnectedAt = time.Time{}
	wipe(bundle.HandleKey)
	bundle.HandleKey = nil
}

func encodeTokenBundle(bundle tokenBundle) ([]byte, error) {
	if !validTokenBundle(bundle) {
		return nil, ErrProviderResponseInvalid
	}
	return json.Marshal(bundle)
}

func decodeTokenBundle(data []byte, bundle *tokenBundle) error {
	if bundle == nil || len(data) == 0 || len(data) > maxTokenResponse {
		return ErrProviderResponseInvalid
	}
	if err := json.Unmarshal(data, bundle); err != nil || !validTokenBundle(*bundle) {
		bundle.wipe()
		return ErrProviderResponseInvalid
	}
	return nil
}

func validTokenBundle(bundle tokenBundle) bool {
	return bundle.AccessToken != "" && len(bundle.AccessToken) <= 8192 && bundle.RefreshToken != "" && len(bundle.RefreshToken) <= 8192 &&
		sameGrantedScopes(bundle.Scope) && !bundle.ExpiresAt.IsZero() && !bundle.ConnectedAt.IsZero() && len(bundle.HandleKey) == 32 &&
		(bundle.SelectedCalendarID == "" || validCalendarID(bundle.SelectedCalendarID)) && len(bundle.SelectedCalendarSummary) <= 1024 &&
		((bundle.SelectedCalendarID == "") == (bundle.SelectedCalendarSummary == ""))
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
}

type calendarListResponse struct {
	Items         []calendarResource `json:"items"`
	NextPageToken string             `json:"nextPageToken"`
}

type calendarResource struct {
	ID         string `json:"id"`
	Summary    string `json:"summary"`
	Primary    bool   `json:"primary"`
	AccessRole string `json:"accessRole"`
	Deleted    bool   `json:"deleted"`
}

type eventListResponse struct {
	Items         []googleEvent `json:"items"`
	NextPageToken string        `json:"nextPageToken"`
}

type googleEvent struct {
	ID               string         `json:"id"`
	Status           string         `json:"status"`
	Summary          string         `json:"summary"`
	Location         string         `json:"location"`
	Transparency     string         `json:"transparency"`
	Sequence         *int64         `json:"sequence"`
	Start            googleDateTime `json:"start"`
	End              googleDateTime `json:"end"`
	Recurrence       []string       `json:"recurrence"`
	RecurringEventID string         `json:"recurringEventId"`
}

type googleDateTime struct {
	Date     string `json:"date"`
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

func (c *Client) requestToken(ctx context.Context, values url.Values) (tokenBundle, error) {
	body := []byte(values.Encode())
	defer wipe(body)
	response, status, err := c.request(ctx, http.MethodPost, googleTokenURL, "application/x-www-form-urlencoded", nil, body, maxTokenResponse)
	if err != nil {
		return tokenBundle{}, err
	}
	defer wipe(response)
	if status < 200 || status >= 300 {
		var providerError tokenResponse
		_ = json.Unmarshal(response, &providerError)
		if providerError.Error == "invalid_grant" {
			return tokenBundle{}, ErrConsentRequired
		}
		return tokenBundle{}, ErrProviderUnavailable
	}
	var token tokenResponse
	if err := json.Unmarshal(response, &token); err != nil || token.AccessToken == "" || len(token.AccessToken) > 8192 ||
		!strings.EqualFold(token.TokenType, "Bearer") || token.ExpiresIn <= 0 || token.ExpiresIn > int64((24*time.Hour)/time.Second) {
		return tokenBundle{}, ErrProviderResponseInvalid
	}
	if token.Scope != "" && !sameGrantedScopes(token.Scope) {
		return tokenBundle{}, ErrScopeMismatch
	}
	return tokenBundle{AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, ExpiresAt: c.nowUTC().Add(time.Duration(token.ExpiresIn) * time.Second), Scope: token.Scope}, nil
}

func (c *Client) accessToken(ctx context.Context, owner OwnerSession, bundle *tokenBundle) (string, error) {
	if bundle == nil || !validTokenBundle(*bundle) {
		return "", ErrProtectedCredentialUnavailable
	}
	if c.nowUTC().Add(time.Minute).Before(bundle.ExpiresAt) {
		return bundle.AccessToken, nil
	}
	c.credentialMu.Lock()
	defer c.credentialMu.Unlock()
	latest, err := c.loadBundle(ctx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return "", ErrNotConnected
	}
	if err != nil {
		return "", ErrProtectedCredentialUnavailable
	}
	defer latest.wipe()
	if !hmac.Equal(latest.HandleKey, bundle.HandleKey) {
		return "", ErrUnavailable
	}
	if c.nowUTC().Add(time.Minute).Before(latest.ExpiresAt) {
		bundle.wipe()
		*bundle = cloneTokenBundle(latest)
		return bundle.AccessToken, nil
	}
	refreshed, err := c.requestToken(ctx, url.Values{
		"client_id":     {c.clientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {latest.RefreshToken},
	})
	if err != nil {
		if errors.Is(err, ErrConsentRequired) {
			deleteErr := c.commitLease.WithValidOwnerSession(ctx, owner, func() error {
				current, loadErr := c.loadBundle(ctx, owner.OwnerID)
				if loadErr != nil {
					return loadErr
				}
				defer current.wipe()
				if !hmac.Equal(current.HandleKey, latest.HandleKey) {
					return ErrUnavailable
				}
				return c.credentials.Delete(ctx, credentialBinding(owner.OwnerID))
			})
			if errors.Is(deleteErr, ErrOwnerSessionInvalid) {
				return "", ErrOwnerSessionInvalid
			}
		}
		return "", err
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = latest.RefreshToken
	}
	if refreshed.Scope == "" {
		refreshed.Scope = latest.Scope
	}
	refreshed.HandleKey = append([]byte(nil), latest.HandleKey...)
	refreshed.ConnectedAt = latest.ConnectedAt
	refreshed.SelectedCalendarID = latest.SelectedCalendarID
	refreshed.SelectedCalendarSummary = latest.SelectedCalendarSummary
	if !sameGrantedScopes(refreshed.Scope) {
		refreshed.wipe()
		return "", ErrScopeMismatch
	}
	saveErr := c.commitLease.WithValidOwnerSession(ctx, owner, func() error {
		current, loadErr := c.loadBundle(ctx, owner.OwnerID)
		if loadErr != nil {
			return loadErr
		}
		defer current.wipe()
		if !hmac.Equal(current.HandleKey, latest.HandleKey) || current.RefreshToken != latest.RefreshToken {
			return ErrUnavailable
		}
		return c.saveBundle(ctx, owner.OwnerID, refreshed)
	})
	if saveErr != nil {
		refreshed.wipe()
		if errors.Is(saveErr, ErrOwnerSessionInvalid) {
			return "", ErrOwnerSessionInvalid
		}
		return "", ErrProtectedCredentialUnavailable
	}
	bundle.wipe()
	*bundle = refreshed
	return bundle.AccessToken, nil
}

func cloneTokenBundle(source tokenBundle) tokenBundle {
	clone := source
	clone.HandleKey = append([]byte(nil), source.HandleKey...)
	return clone
}

func (c *Client) Calendars(ctx context.Context, owner OwnerSession) ([]CalendarOption, error) {
	opCtx, release, err := c.beginOperation(ctx, owner)
	if err != nil {
		return nil, err
	}
	defer release()
	bundle, err := c.loadBundle(opCtx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return nil, ErrNotConnected
	}
	if err != nil {
		return nil, ErrProtectedCredentialUnavailable
	}
	defer bundle.wipe()
	accessToken, err := c.accessToken(opCtx, owner, &bundle)
	if err != nil {
		return nil, err
	}
	options, _, err := c.listCalendars(opCtx, accessToken, bundle.HandleKey)
	if err != nil {
		return nil, err
	}
	if err := c.validateOwner(opCtx, owner); err != nil {
		return nil, err
	}
	return options, nil
}

func (c *Client) SelectCalendar(ctx context.Context, owner OwnerSession, handle string) (CalendarSelection, error) {
	opCtx, release, err := c.beginOperation(ctx, owner)
	if err != nil {
		return CalendarSelection{}, err
	}
	defer release()
	if !validHandle(handle) {
		return CalendarSelection{}, ErrSelectionInvalid
	}
	bundle, err := c.loadBundle(opCtx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return CalendarSelection{}, ErrNotConnected
	}
	if err != nil {
		return CalendarSelection{}, ErrProtectedCredentialUnavailable
	}
	defer bundle.wipe()
	accessToken, err := c.accessToken(opCtx, owner, &bundle)
	if err != nil {
		return CalendarSelection{}, err
	}
	_, resources, err := c.listCalendars(opCtx, accessToken, bundle.HandleKey)
	if err != nil {
		return CalendarSelection{}, err
	}
	for _, calendar := range resources {
		if calendarHandle(bundle.HandleKey, calendar.ID) != handle {
			continue
		}
		c.credentialMu.Lock()
		defer c.credentialMu.Unlock()
		selection := CalendarSelection{Handle: handle, Summary: displaySummary(calendar.Summary)}
		err := c.commitLease.WithValidOwnerSession(opCtx, owner, func() error {
			current, loadErr := c.loadBundle(opCtx, owner.OwnerID)
			if loadErr != nil {
				return loadErr
			}
			defer current.wipe()
			if !hmac.Equal(current.HandleKey, bundle.HandleKey) {
				return ErrUnavailable
			}
			current.SelectedCalendarID = calendar.ID
			current.SelectedCalendarSummary = selection.Summary
			if err := c.saveBundle(opCtx, owner.OwnerID, current); err != nil {
				return err
			}
			bundle.SelectedCalendarID = current.SelectedCalendarID
			bundle.SelectedCalendarSummary = current.SelectedCalendarSummary
			return nil
		})
		if err != nil {
			return CalendarSelection{}, ErrProtectedCredentialUnavailable
		}
		return selection, nil
	}
	return CalendarSelection{}, ErrSelectionInvalid
}

func (c *Client) Events(ctx context.Context, owner OwnerSession, timeMin, timeMax time.Time) (EventPage, error) {
	opCtx, release, err := c.beginOperation(ctx, owner)
	if err != nil {
		return EventPage{}, err
	}
	defer release()
	if !validEventWindow(timeMin, timeMax) {
		return EventPage{}, ErrWindowInvalid
	}
	bundle, err := c.loadBundle(opCtx, owner.OwnerID)
	if errors.Is(err, credentialvault.ErrNotFound) {
		return EventPage{}, ErrNotConnected
	}
	if err != nil {
		return EventPage{}, ErrProtectedCredentialUnavailable
	}
	defer bundle.wipe()
	if bundle.SelectedCalendarID == "" {
		return EventPage{}, ErrCalendarNotSelected
	}
	accessToken, err := c.accessToken(opCtx, owner, &bundle)
	if err != nil {
		return EventPage{}, err
	}
	endpoint := googleCalendarEventsURL + url.PathEscape(bundle.SelectedCalendarID) + "/events"
	query := url.Values{
		"timeMin":      {timeMin.UTC().Format(time.RFC3339)},
		"timeMax":      {timeMax.UTC().Format(time.RFC3339)},
		"maxResults":   {strconv.Itoa(MaxEvents)},
		"singleEvents": {"true"},
		"showDeleted":  {"true"},
		"orderBy":      {"startTime"},
		"fields":       {"items(id,status,summary,location,transparency,sequence,start(date,dateTime,timeZone),end(date,dateTime,timeZone),recurrence,recurringEventId),nextPageToken"},
	}
	endpoint += "?" + query.Encode()
	body, status, err := c.googleGET(opCtx, endpoint, accessToken)
	if err != nil {
		return EventPage{}, err
	}
	defer wipe(body)
	if status == http.StatusNotFound {
		return EventPage{}, ErrCalendarUnavailable
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return EventPage{}, ErrConsentRequired
	}
	if status < 200 || status >= 300 {
		return EventPage{}, ErrProviderUnavailable
	}
	var response eventListResponse
	if err := json.Unmarshal(body, &response); err != nil || len(response.Items) > MaxEvents || len(response.NextPageToken) > 4096 {
		return EventPage{}, ErrProviderResponseInvalid
	}
	events := make([]Event, 0, len(response.Items))
	for _, item := range response.Items {
		projected, err := projectEvent(item, bundle.HandleKey, bundle.SelectedCalendarID)
		if err != nil {
			return EventPage{}, ErrProviderResponseInvalid
		}
		events = append(events, projected)
	}
	if err := c.validateOwner(opCtx, owner); err != nil {
		return EventPage{}, err
	}
	return EventPage{
		Events:   events,
		Calendar: CalendarSelection{Handle: calendarHandle(bundle.HandleKey, bundle.SelectedCalendarID), Summary: bundle.SelectedCalendarSummary},
		TimeMin:  timeMin.UTC(), TimeMax: timeMax.UTC(), FetchedAt: c.nowUTC(), MoreAvailable: response.NextPageToken != "",
	}, nil
}

func (c *Client) listCalendars(ctx context.Context, accessToken string, key []byte) ([]CalendarOption, []calendarResource, error) {
	endpoint := googleCalendarListURL + "?" + url.Values{
		"maxResults":  {strconv.Itoa(MaxCalendarOptions)},
		"showDeleted": {"false"},
		"fields":      {"items(id,summary,primary,accessRole,deleted),nextPageToken"},
	}.Encode()
	body, status, err := c.googleGET(ctx, endpoint, accessToken)
	if err != nil {
		return nil, nil, err
	}
	defer wipe(body)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, nil, ErrConsentRequired
	}
	if status < 200 || status >= 300 {
		return nil, nil, ErrProviderUnavailable
	}
	var response calendarListResponse
	if err := json.Unmarshal(body, &response); err != nil || len(response.Items) > MaxCalendarOptions || len(response.NextPageToken) > 4096 {
		return nil, nil, ErrProviderResponseInvalid
	}
	if response.NextPageToken != "" {
		return nil, nil, ErrCalendarListIncomplete
	}
	options := make([]CalendarOption, 0, len(response.Items))
	resources := make([]calendarResource, 0, len(response.Items))
	for _, calendar := range response.Items {
		if calendar.Deleted {
			continue
		}
		if !validCalendarID(calendar.ID) || !validProviderText(calendar.Summary, 1024) {
			return nil, nil, ErrProviderResponseInvalid
		}
		if calendar.AccessRole != "owner" && calendar.AccessRole != "writer" && calendar.AccessRole != "reader" && calendar.AccessRole != "freeBusyReader" {
			return nil, nil, ErrProviderResponseInvalid
		}
		options = append(options, CalendarOption{Handle: calendarHandle(key, calendar.ID), Summary: displaySummary(calendar.Summary), Primary: calendar.Primary, ReadOnly: true})
		resources = append(resources, calendar)
	}
	sort.Slice(options, func(i, j int) bool {
		if options[i].Primary != options[j].Primary {
			return options[i].Primary
		}
		return strings.ToLower(options[i].Summary) < strings.ToLower(options[j].Summary)
	})
	return options, resources, nil
}

func (c *Client) googleGET(ctx context.Context, endpoint, accessToken string) ([]byte, int, error) {
	return c.request(ctx, http.MethodGet, endpoint, "", map[string]string{"Authorization": "Bearer " + accessToken}, nil, maxProviderResponse)
}

func (c *Client) request(ctx context.Context, method, rawURL, contentType string, headers map[string]string, body []byte, maxBytes int64) ([]byte, int, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || !allowedGoogleHostPath(parsed) {
		return nil, 0, ErrUnavailable
	}
	var requestBody io.Reader
	if body != nil {
		requestBody = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, parsed.String(), requestBody)
	if err != nil {
		return nil, 0, ErrProviderUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "BHG-Google-Calendar-ReadOnly/1")
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, 0, ErrProviderUnavailable
	}
	defer response.Body.Close()
	limited := io.LimitReader(response.Body, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil || int64(len(data)) > maxBytes {
		wipe(data)
		return nil, 0, ErrProviderResponseInvalid
	}
	return data, response.StatusCode, nil
}

func (c *Client) requestTokenEndpoint(ctx context.Context, rawURL string, values url.Values) ([]byte, int, error) {
	body := []byte(values.Encode())
	defer wipe(body)
	return c.request(ctx, http.MethodPost, rawURL, "application/x-www-form-urlencoded", nil, body, maxTokenResponse)
}

func (c *Client) revokeToken(ctx context.Context, refreshToken string) bool {
	response, status, err := c.requestTokenEndpoint(ctx, googleRevokeURL, url.Values{"token": {refreshToken}})
	wipe(response)
	return err == nil && status >= 200 && status < 300
}

func allowedGoogleHostPath(parsed *url.URL) bool {
	if parsed.Host != parsed.Hostname() {
		return false
	}
	switch parsed.Hostname() {
	case "oauth2.googleapis.com":
		return parsed.Path == "/token" || parsed.Path == "/revoke"
	case "www.googleapis.com":
		return parsed.Path == "/calendar/v3/users/me/calendarList" || strings.HasPrefix(parsed.Path, "/calendar/v3/calendars/") && strings.HasSuffix(parsed.Path, "/events")
	default:
		return false
	}
}

func (c *Client) loadBundle(ctx context.Context, ownerID string) (tokenBundle, error) {
	data, err := c.credentials.Load(ctx, credentialBinding(ownerID))
	if err != nil {
		return tokenBundle{}, err
	}
	defer wipe(data)
	var bundle tokenBundle
	if err := decodeTokenBundle(data, &bundle); err != nil {
		return tokenBundle{}, ErrProtectedCredentialUnavailable
	}
	return bundle, nil
}

func (c *Client) saveBundle(ctx context.Context, ownerID string, bundle tokenBundle) error {
	data, err := encodeTokenBundle(bundle)
	if err != nil {
		return ErrProtectedCredentialUnavailable
	}
	defer wipe(data)
	if err := c.credentials.Save(ctx, credentialBinding(ownerID), data); err != nil {
		return ErrProtectedCredentialUnavailable
	}
	return nil
}

func credentialBinding(ownerID string) credentialvault.Binding {
	return credentialvault.Binding{OwnerID: ownerID, ProviderID: ProviderID, AccountFingerprint: hex.EncodeToString(fixedAccountFingerprint[:]), Purpose: credentialPurpose}
}

func accountView(bundle tokenBundle) AccountView {
	view := AccountView{Connected: true, Scope: OAuthScope, Permission: PermissionConnected, ConnectedAt: bundle.ConnectedAt}
	if bundle.SelectedCalendarID != "" {
		view.SelectedCalendarHandle = calendarHandle(bundle.HandleKey, bundle.SelectedCalendarID)
		view.SelectedCalendarSummary = bundle.SelectedCalendarSummary
	}
	return view
}

func sameGrantedScopes(value string) bool {
	values := strings.Fields(value)
	if len(values) != 2 {
		return false
	}
	sort.Strings(values)
	expected := []string{ScopeCalendarListReadOnly, ScopeEventsReadOnly}
	sort.Strings(expected)
	return values[0] == expected[0] && values[1] == expected[1]
}

func validEventWindow(start, end time.Time) bool {
	if start.IsZero() || end.IsZero() || !end.After(start) || end.Sub(start) > MaxWindow {
		return false
	}
	if start.Year() < 2000 || start.Year() > 2200 || end.Year() < 2000 || end.Year() > 2200 {
		return false
	}
	return true
}

func validHandle(value string) bool { return len(value) == 64 && isLowerHex(value) }

func validCalendarID(value string) bool {
	if value == "" || len(value) > 1024 || strings.TrimSpace(value) != value || value == "." || value == ".." {
		return false
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || strings.ContainsRune("._@+-#", character) {
			continue
		}
		return false
	}
	return true
}

func validProviderText(value string, maximumRunes int) bool {
	if maximumRunes < 0 || len(value) > maximumRunes*4 || !utf8.ValidString(value) || utf8.RuneCountInString(value) > maximumRunes {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func calendarHandle(key []byte, id string) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("bhg:google-calendar:calendar-handle:v1\x00" + id))
	return hex.EncodeToString(mac.Sum(nil))
}

func displaySummary(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "Untitled calendar"
	}
	return value
}

func isLowerHex(value string) bool {
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

func projectEvent(source googleEvent, key []byte, calendarID string) (Event, error) {
	if !validCalendarID(source.ID) || !validProviderText(source.Summary, 200) || !validProviderText(source.Location, 200) {
		return Event{}, ErrProviderResponseInvalid
	}
	transparent := false
	if source.Transparency != "" {
		switch source.Transparency {
		case "opaque":
		case "transparent":
			transparent = true
		default:
			return Event{}, ErrProviderResponseInvalid
		}
	}
	if source.Sequence != nil && (*source.Sequence < 0 || *source.Sequence > 999_999_999) {
		return Event{}, ErrProviderResponseInvalid
	}
	status := "unknown"
	switch source.Status {
	case "confirmed":
		status = "confirmed"
	case "tentative":
		status = "tentative"
	case "cancelled":
		status = "cancelled"
	default:
		return Event{}, ErrProviderResponseInvalid
	}
	recurring := source.RecurringEventID != "" || len(source.Recurrence) > 0
	startsAt, startDate, startTime, timeZone, err := projectDateTime(source.Start)
	if err != nil {
		return Event{}, err
	}
	endsAt, _, _, _, err := projectDateTime(source.End)
	if err != nil {
		return Event{}, err
	}
	if source.End.Date != "" && source.End.DateTime != "" ||
		(source.End.Date != "" && startsAt != "" && timeZone != "All day") ||
		(source.End.DateTime != "" && timeZone == "All day") {
		return Event{}, ErrProviderResponseInvalid
	}
	if status != "cancelled" && startsAt == "" {
		return Event{}, ErrProviderResponseInvalid
	}
	if status != "cancelled" && endsAt == "" {
		return Event{}, ErrProviderResponseInvalid
	}
	if timeZone == "All day" && status != "cancelled" {
		startDate, startErr := time.Parse("2006-01-02", startsAt)
		endDate, endErr := time.Parse("2006-01-02", endsAt)
		if startErr != nil || endErr != nil || !endDate.After(startDate) {
			return Event{}, ErrProviderResponseInvalid
		}
	}
	var duration *int
	if startsAt != "" && endsAt != "" && timeZone != "All day" {
		start, startErr := time.Parse(time.RFC3339, startsAt)
		end, endErr := time.Parse(time.RFC3339, endsAt)
		if startErr == nil && endErr == nil && end.After(start) {
			minutes := int(end.Sub(start).Minutes())
			if minutes > 0 && minutes <= 1440 {
				duration = &minutes
			}
		}
	}
	fingerprint := keyedDigest(key, "bhg:google-calendar:event-id:v1\x00"+calendarID+"\x00"+source.ID)
	projection := struct {
		Title       string `json:"title"`
		Location    string `json:"location"`
		StartsAt    string `json:"starts_at"`
		EndsAt      string `json:"ends_at"`
		Status      string `json:"status"`
		Recurring   bool   `json:"recurring"`
		Transparent bool   `json:"transparent"`
		Sequence    *int64 `json:"sequence"`
	}{source.Summary, source.Location, startsAt, endsAt, status, recurring, transparent, source.Sequence}
	encoded, err := json.Marshal(projection)
	if err != nil {
		return Event{}, ErrProviderResponseInvalid
	}
	digest := keyedDigest(key, "bhg:google-calendar:event-projection:v1\x00"+string(encoded))
	reason := ""
	switch {
	case status == "cancelled":
		reason = "The selected Google Calendar marks this event cancelled."
	case recurring:
		reason = "Recurring Google Calendar entries are not supported for a single-event plan proposal."
	case status != "confirmed":
		reason = "Only confirmed Google Calendar events can be proposed into Today."
	case startDate == "":
		reason = "This Google Calendar event has no supported start date or time."
	case transparent && timeZone == "All day":
		// A transparent all-day event is an informational date note. It may be
		// shown on the dated plan without assigning time or inferring availability.
	case transparent:
		reason = "This timed Google Calendar entry is transparent and remains a source note; only transparent all-day entries can be added as date-only plan notes."
	case startTime == "" && timeZone == "All day":
		reason = "All-day occupancy is not modeled. This entry may block the full date; review the source and do not assume the day is available."
	}
	return Event{
		ID:                    fingerprint,
		Title:                 source.Summary,
		Location:              source.Location,
		StartsAt:              startsAt,
		EndsAt:                endsAt,
		SourceDigest:          digest,
		UIDFingerprint:        fingerprint,
		Sequence:              source.Sequence,
		Status:                status,
		Recurring:             recurring,
		Transparent:           transparent,
		StartDate:             startDate,
		StartTime:             startTime,
		TimeZone:              timeZone,
		DurationMinutes:       duration,
		EligibleForPlan:       reason == "",
		PlanEligibilityReason: reason,
	}, nil
}

func projectDateTime(value googleDateTime) (string, string, string, string, error) {
	if value.Date != "" && value.DateTime != "" {
		return "", "", "", "", ErrProviderResponseInvalid
	}
	if value.Date != "" {
		parsed, err := time.Parse("2006-01-02", value.Date)
		if err != nil || parsed.Format("2006-01-02") != value.Date {
			return "", "", "", "", ErrProviderResponseInvalid
		}
		return value.Date, value.Date, "", "All day", nil
	}
	if value.DateTime == "" {
		return "", "", "", "", nil
	}
	parsed, err := time.Parse(time.RFC3339, value.DateTime)
	if err != nil {
		return "", "", "", "", ErrProviderResponseInvalid
	}
	zone := value.TimeZone
	if zone == "" {
		zone = parsed.Format("MST")
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		location = parsed.Location()
		zone = parsed.Format("MST")
	}
	local := parsed.In(location)
	return parsed.Format(time.RFC3339), local.Format("2006-01-02"), local.Format("15:04"), zone, nil
}

func keyedDigest(key []byte, value string) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}
