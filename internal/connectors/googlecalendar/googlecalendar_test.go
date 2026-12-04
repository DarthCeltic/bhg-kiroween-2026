package googlecalendar

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/credentialvault"
)

var syntheticOwner = OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-session"}

type syntheticCredentialStore struct {
	mu      sync.Mutex
	values  map[credentialvault.Binding][]byte
	saves   int
	deletes int
}

func newSyntheticCredentialStore() *syntheticCredentialStore {
	return &syntheticCredentialStore{values: make(map[credentialvault.Binding][]byte)}
}

func (store *syntheticCredentialStore) Load(_ context.Context, binding credentialvault.Binding) ([]byte, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	value, ok := store.values[binding]
	if !ok {
		return nil, credentialvault.ErrNotFound
	}
	return append([]byte(nil), value...), nil
}

func (store *syntheticCredentialStore) Save(_ context.Context, binding credentialvault.Binding, value []byte) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.values[binding] = append([]byte(nil), value...)
	store.saves++
	return nil
}

func (store *syntheticCredentialStore) Delete(_ context.Context, binding credentialvault.Binding) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, ok := store.values[binding]; !ok {
		return credentialvault.ErrNotFound
	}
	delete(store.values, binding)
	store.deletes++
	return nil
}

func (store *syntheticCredentialStore) put(t *testing.T, ownerID string, bundle tokenBundle) {
	t.Helper()
	encoded, err := encodeTokenBundle(bundle)
	if err != nil {
		t.Fatalf("encode synthetic token bundle: %v", err)
	}
	if err := store.Save(context.Background(), credentialBinding(ownerID), encoded); err != nil {
		t.Fatalf("save synthetic token bundle: %v", err)
	}
}

func (store *syntheticCredentialStore) read(t *testing.T, ownerID string) tokenBundle {
	t.Helper()
	encoded, err := store.Load(context.Background(), credentialBinding(ownerID))
	if err != nil {
		t.Fatalf("load synthetic token bundle: %v", err)
	}
	var bundle tokenBundle
	if err := decodeTokenBundle(encoded, &bundle); err != nil {
		t.Fatalf("decode synthetic token bundle: %v", err)
	}
	return bundle
}

type syntheticOwnerSessions struct {
	mu                sync.Mutex
	valid             bool
	leases            int
	revokeAtNextLease bool
}

func (sessions *syntheticOwnerSessions) ValidateOwnerSession(_ context.Context, owner OwnerSession) error {
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	if !sessions.valid || owner != syntheticOwner {
		return ErrOwnerSessionInvalid
	}
	return nil
}

func (sessions *syntheticOwnerSessions) WithValidOwnerSession(ctx context.Context, owner OwnerSession, commit func() error) error {
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	if !sessions.valid || owner != syntheticOwner {
		return ErrOwnerSessionInvalid
	}
	sessions.leases++
	if sessions.revokeAtNextLease {
		sessions.revokeAtNextLease = false
		sessions.valid = false
		return ErrOwnerSessionInvalid
	}
	return commit()
}

type syntheticBrowser struct {
	mu  sync.Mutex
	url string
}

func (browser *syntheticBrowser) OpenURL(_ context.Context, value string) error {
	browser.mu.Lock()
	browser.url = value
	browser.mu.Unlock()
	return nil
}

func (browser *syntheticBrowser) opened() string {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	return browser.url
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func syntheticResponse(request *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    request,
	}
}

func newSyntheticClient(t *testing.T, store *syntheticCredentialStore, sessions *syntheticOwnerSessions, browser *syntheticBrowser, transport http.RoundTripper, now func() time.Time) *Client {
	t.Helper()
	client, err := NewClient(Config{
		ClientID: "synthetic-desktop.apps.googleusercontent.com", Credentials: store, Browser: browser,
		OwnerSessions: sessions, HTTPTransport: transport, Now: now,
	})
	if err != nil {
		t.Fatalf("NewClient(synthetic dependencies): %v", err)
	}
	t.Cleanup(client.Close)
	return client
}

func TestBrokeredAuthorizationURLIsOwnerBoundAndOneTime(t *testing.T) {
	store := newSyntheticCredentialStore()
	sessions := &syntheticOwnerSessions{valid: true}
	client, err := NewClient(Config{
		ClientID: "synthetic-desktop.apps.googleusercontent.com", Credentials: store,
		Browser: NewBrokeredBrowserOpener(), OwnerSessions: sessions,
		HTTPTransport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("synthetic broker flow must not call Google")
		}),
	})
	if err != nil {
		t.Fatalf("NewClient(brokered synthetic dependencies) = %v, want nil", err)
	}
	defer client.Close()

	flow, err := client.StartConnect(context.Background(), syntheticOwner)
	if err != nil {
		t.Fatalf("StartConnect(brokered synthetic flow) = %v, want nil", err)
	}
	t.Cleanup(func() { _ = client.CancelConnect(context.Background(), syntheticOwner, flow.ID) })

	otherSession := syntheticOwner
	otherSession.SessionID = "other-synthetic-session"
	if authorizationURL, err := client.TakeAuthorizationURLForBroker(context.Background(), otherSession, flow.ID); !errors.Is(err, ErrOwnerSessionInvalid) || authorizationURL != "" {
		t.Fatalf("TakeAuthorizationURLForBroker(other owner session) = %q, %v; want no URL and owner rejection", authorizationURL, err)
	}
	authorizationURL, err := client.TakeAuthorizationURLForBroker(context.Background(), syntheticOwner, flow.ID)
	if err != nil {
		t.Fatalf("TakeAuthorizationURLForBroker(exact flow) = %v, want nil", err)
	}
	parsed, err := url.Parse(authorizationURL)
	if err != nil || parsed.Query().Get("scope") != OAuthScope || parsed.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("broker authorization URL = %q, parse error %v; want exact Calendar read-only PKCE URL", authorizationURL, err)
	}
	if strings.Contains(authorizationURL, "code_verifier") || strings.Contains(authorizationURL, "client_secret") {
		t.Fatalf("broker authorization URL exposed PKCE verifier or client secret: %q", authorizationURL)
	}
	if secondURL, secondErr := client.TakeAuthorizationURLForBroker(context.Background(), syntheticOwner, flow.ID); !errors.Is(secondErr, ErrAuthorizationURLHandoffInProgress) || secondURL != "" {
		t.Fatalf("TakeAuthorizationURLForBroker(concurrent retry) = %q, %v; want pending handoff without a second URL", secondURL, secondErr)
	}
	if err := client.AcknowledgeAuthorizationURLBrokerLaunch(context.Background(), syntheticOwner, flow.ID); err != nil {
		t.Fatalf("AcknowledgeAuthorizationURLBrokerLaunch(exact flow) = %v, want nil", err)
	}
	retriedFlow, err := client.StartConnect(context.Background(), syntheticOwner)
	if err != nil || retriedFlow.ID != flow.ID {
		t.Fatalf("StartConnect(reopened owner flow) = %+v, %v; want same live flow", retriedFlow, err)
	}
	if secondURL, secondErr := client.TakeAuthorizationURLForBroker(context.Background(), syntheticOwner, flow.ID); !errors.Is(secondErr, ErrAuthorizationURLAlreadyOpened) || secondURL != "" {
		t.Fatalf("TakeAuthorizationURLForBroker(acknowledged retry) = %q, %v; want already-opened status without a second URL", secondURL, secondErr)
	}
}

func TestBrokeredAuthorizationURLConfirmedLaunchFailureNeedsFreshFlow(t *testing.T) {
	store := newSyntheticCredentialStore()
	sessions := &syntheticOwnerSessions{valid: true}
	client, err := NewClient(Config{
		ClientID: "synthetic-desktop.apps.googleusercontent.com", Credentials: store,
		Browser: NewBrokeredBrowserOpener(), OwnerSessions: sessions,
		HTTPTransport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("synthetic broker flow must not call Google")
		}),
	})
	if err != nil {
		t.Fatalf("NewClient(brokered synthetic dependencies) = %v, want nil", err)
	}
	defer client.Close()
	flow, err := client.StartConnect(context.Background(), syntheticOwner)
	if err != nil {
		t.Fatalf("StartConnect(brokered synthetic flow) = %v, want nil", err)
	}
	t.Cleanup(func() { _ = client.CancelConnect(context.Background(), syntheticOwner, flow.ID) })
	if _, err := client.TakeAuthorizationURLForBroker(context.Background(), syntheticOwner, flow.ID); err != nil {
		t.Fatalf("TakeAuthorizationURLForBroker(exact flow) = %v, want nil", err)
	}
	if err := client.RejectAuthorizationURLBrokerLaunch(context.Background(), syntheticOwner, flow.ID); err != nil {
		t.Fatalf("RejectAuthorizationURLBrokerLaunch(confirmed failure) = %v, want nil", err)
	}
	if authorizationURL, err := client.TakeAuthorizationURLForBroker(context.Background(), syntheticOwner, flow.ID); !errors.Is(err, ErrAuthorizationURLHandoffFailed) || authorizationURL != "" {
		t.Fatalf("TakeAuthorizationURLForBroker(failed launch retry) = %q, %v; want failed state without reopening a consumed URL", authorizationURL, err)
	}
}

func syntheticBundle(now time.Time) tokenBundle {
	return tokenBundle{
		AccessToken: "synthetic-access-token", RefreshToken: "synthetic-refresh-token", ExpiresAt: now.Add(2 * time.Hour),
		Scope: OAuthScope, HandleKey: []byte("01234567890123456789012345678901"), ConnectedAt: now.Add(-time.Hour),
		SelectedCalendarID: "synthetic-calendar@example.test", SelectedCalendarSummary: "Synthetic family calendar",
	}
}

func TestEventProjectionKeepsTransparencyExclusiveDatesAndCancellationTombstones(t *testing.T) {
	key := []byte("01234567890123456789012345678901")
	sequence := int64(4)
	timed, err := projectEvent(googleEvent{
		ID: "synthetic-event", Status: "confirmed", Summary: "Synthetic pickup", Location: "Synthetic entrance",
		Sequence: &sequence, Start: googleDateTime{DateTime: "2026-11-21T17:00:00-05:00", TimeZone: "America/New_York"},
		End: googleDateTime{DateTime: "2026-11-21T17:30:00-05:00", TimeZone: "America/New_York"},
	}, key, "synthetic-calendar@example.test")
	if err != nil || !timed.EligibleForPlan || timed.DurationMinutes == nil || *timed.DurationMinutes != 30 {
		t.Fatalf("project timed synthetic event = %+v, %v; want eligible 30-minute event", timed, err)
	}
	if timed.ID == "synthetic-event" || timed.UIDFingerprint != timed.ID {
		t.Fatalf("projected event exposed raw provider identity: %+v", timed)
	}

	transparent, err := projectEvent(googleEvent{
		ID: "synthetic-holiday", Status: "confirmed", Summary: "Synthetic public holiday", Transparency: "transparent", Sequence: &sequence,
		Start: googleDateTime{Date: "2026-11-26"}, End: googleDateTime{Date: "2026-11-27"},
	}, key, "synthetic-calendar@example.test")
	if err != nil || !transparent.Transparent || transparent.DurationMinutes != nil || !transparent.EligibleForPlan || transparent.PlanEligibilityReason != "" {
		t.Fatalf("project transparent all-day note = %+v, %v", transparent, err)
	}

	busyAllDay, err := projectEvent(googleEvent{
		ID: "synthetic-all-day-busy", Status: "confirmed", Summary: "Synthetic all-day closure", Sequence: &sequence,
		Start: googleDateTime{Date: "2026-11-26"}, End: googleDateTime{Date: "2026-11-27"},
	}, key, "synthetic-calendar@example.test")
	if err != nil || busyAllDay.Transparent || busyAllDay.DurationMinutes != nil || busyAllDay.EligibleForPlan || !strings.Contains(busyAllDay.PlanEligibilityReason, "may block the full date") || !strings.Contains(busyAllDay.PlanEligibilityReason, "do not assume") {
		t.Fatalf("project opaque all-day event = %+v, %v; want unknown occupancy and no plan eligibility", busyAllDay, err)
	}

	canceled, err := projectEvent(googleEvent{ID: "synthetic-canceled", Status: "cancelled"}, key, "synthetic-calendar@example.test")
	if err != nil || canceled.Status != "cancelled" || canceled.UIDFingerprint == "" || canceled.EligibleForPlan {
		t.Fatalf("project keyed cancellation tombstone = %+v, %v", canceled, err)
	}
	if _, err := projectEvent(googleEvent{
		ID: "synthetic-invalid-transparency", Status: "confirmed", Summary: "Synthetic invalid", Transparency: "maybe",
		Start: googleDateTime{Date: "2026-11-26"}, End: googleDateTime{Date: "2026-11-27"},
	}, key, "synthetic-calendar@example.test"); !errors.Is(err, ErrProviderResponseInvalid) {
		t.Fatalf("project invalid transparency = %v, want provider response rejected", err)
	}
}

func TestEventsRequestsOnlyBoundedReadFieldsAndMarksMoreAvailable(t *testing.T) {
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	store := newSyntheticCredentialStore()
	store.put(t, syntheticOwner.OwnerID, syntheticBundle(now))
	sessions := &syntheticOwnerSessions{valid: true}
	var observedURL *url.URL
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.Host != "www.googleapis.com" || !strings.HasSuffix(request.URL.Path, "/events") {
			return nil, errors.New("unexpected synthetic provider request")
		}
		observedURL = request.URL
		if request.Header.Get("Authorization") != "Bearer synthetic-access-token" {
			return syntheticResponse(request, http.StatusUnauthorized, `{}`), nil
		}
		body := `{"items":[{"id":"synthetic-event","status":"confirmed","summary":"Synthetic pickup","location":"Synthetic entrance","transparency":"opaque","sequence":1,"start":{"dateTime":"2026-11-21T17:00:00-05:00","timeZone":"America/New_York"},"end":{"dateTime":"2026-11-21T17:30:00-05:00","timeZone":"America/New_York"}}],"nextPageToken":"synthetic-next-page"}`
		return syntheticResponse(request, http.StatusOK, body), nil
	})
	client := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, transport, func() time.Time { return now })
	page, err := client.Events(context.Background(), syntheticOwner, now, now.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("Events(synthetic bounded page): %v", err)
	}
	if !page.MoreAvailable || len(page.Events) != 1 || !page.Events[0].EligibleForPlan {
		t.Fatalf("synthetic event page = %+v; want one event and MoreAvailable", page)
	}
	if observedURL == nil || observedURL.Query().Get("maxResults") != "400" || observedURL.Query().Get("showDeleted") != "true" || observedURL.Query().Get("singleEvents") != "true" {
		t.Fatalf("Google event query = %v; want bounded expansion and explicit tombstones", observedURL)
	}
	fields := observedURL.Query().Get("fields")
	for _, expected := range []string{"transparency", "start(date,dateTime,timeZone)", "end(date,dateTime,timeZone)", "sequence", "status", "nextPageToken"} {
		if !strings.Contains(fields, expected) {
			t.Fatalf("event field projection %q omits %q", fields, expected)
		}
	}
	if strings.Contains(fields, "description") || strings.Contains(fields, "attendees") || strings.Contains(fields, "organizer") || strings.Contains(fields, "htmlLink") {
		t.Fatalf("event field projection includes private/provider-write metadata: %s", fields)
	}
}

func TestCalendarSelectionUsesOpaqueHandleAndRejectsPartialCalendarList(t *testing.T) {
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	store := newSyntheticCredentialStore()
	store.put(t, syntheticOwner.OwnerID, syntheticBundle(now))
	sessions := &syntheticOwnerSessions{valid: true}
	responseBody := `{"items":[{"id":"synthetic-calendar@example.test","summary":"Synthetic family calendar","primary":true,"accessRole":"owner"}]}`
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return syntheticResponse(request, http.StatusOK, responseBody), nil
	})
	client := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, transport, func() time.Time { return now })
	options, err := client.Calendars(context.Background(), syntheticOwner)
	if err != nil || len(options) != 1 || len(options[0].Handle) != 64 || options[0].Summary != "Synthetic family calendar" || !options[0].ReadOnly {
		t.Fatalf("Calendars() = %+v, %v", options, err)
	}
	if strings.Contains(options[0].Handle, "synthetic-calendar") {
		t.Fatalf("calendar option leaked provider ID: %+v", options[0])
	}
	selected, err := client.SelectCalendar(context.Background(), syntheticOwner, options[0].Handle)
	if err != nil || selected.Handle != options[0].Handle || selected.Summary != options[0].Summary {
		t.Fatalf("SelectCalendar(opaque handle) = %+v, %v", selected, err)
	}
	stored := store.read(t, syntheticOwner.OwnerID)
	if stored.SelectedCalendarID != "synthetic-calendar@example.test" || stored.SelectedCalendarSummary != options[0].Summary || sessions.leases == 0 {
		t.Fatalf("protected selected calendar = %+v; owner commit leases=%d", stored, sessions.leases)
	}
	stored.wipe()

	incomplete := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return syntheticResponse(request, http.StatusOK, `{"items":[],"nextPageToken":"synthetic-next-page"}`), nil
	})
	partialClient := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, incomplete, func() time.Time { return now })
	if _, err := partialClient.Calendars(context.Background(), syntheticOwner); !errors.Is(err, ErrCalendarListIncomplete) {
		t.Fatalf("Calendars(incomplete list) = %v, want explicit incomplete-list error", err)
	}
}

func TestCalendarListDiscardsProviderResponseAfterOwnerRevocation(t *testing.T) {
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	store := newSyntheticCredentialStore()
	store.put(t, syntheticOwner.OwnerID, syntheticBundle(now))
	sessions := &syntheticOwnerSessions{valid: true}
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		sessions.mu.Lock()
		sessions.valid = false
		sessions.mu.Unlock()
		return syntheticResponse(request, http.StatusOK, `{"items":[{"id":"synthetic-calendar@example.test","summary":"Synthetic family calendar","primary":true,"accessRole":"owner"}]}`), nil
	})
	client := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, transport, func() time.Time { return now })

	got, err := client.Calendars(context.Background(), syntheticOwner)
	if got != nil || !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("Calendars(owner revoked during provider read) = %+v, %v; want no calendar options and owner-session rejection", got, err)
	}
}

func TestEventReadDiscardsProviderResponseAfterOwnerRevocation(t *testing.T) {
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	store := newSyntheticCredentialStore()
	bundle := syntheticBundle(now)
	bundle.SelectedCalendarID = "synthetic-calendar@example.test"
	bundle.SelectedCalendarSummary = "Synthetic family calendar"
	store.put(t, syntheticOwner.OwnerID, bundle)
	sessions := &syntheticOwnerSessions{valid: true}
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		sessions.mu.Lock()
		sessions.valid = false
		sessions.mu.Unlock()
		body := `{"items":[{"id":"synthetic-event","status":"confirmed","summary":"Synthetic event","start":{"dateTime":"2026-11-21T17:00:00Z"},"end":{"dateTime":"2026-11-21T18:00:00Z"}}]}`
		return syntheticResponse(request, http.StatusOK, body), nil
	})
	client := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, transport, func() time.Time { return now })

	page, err := client.Events(context.Background(), syntheticOwner, now, now.Add(24*time.Hour))
	if len(page.Events) != 0 || !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("Events(owner revoked during provider read) = %+v, %v; want no event page and owner-session rejection", page, err)
	}
}

func TestOAuthLoopbackUsesReadOnlyPKCEAndCommitsOnlyWithCurrentOwnerLease(t *testing.T) {
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	store := newSyntheticCredentialStore()
	sessions := &syntheticOwnerSessions{valid: true}
	browser := &syntheticBrowser{}
	tokenCalls := 0
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.Host != "oauth2.googleapis.com" || request.URL.Path != "/token" {
			return nil, errors.New("unexpected synthetic OAuth request")
		}
		tokenCalls++
		form, err := url.ParseQuery(readRequestBody(t, request))
		if err != nil || form.Get("code_verifier") == "" || form.Get("client_secret") != "" || form.Get("grant_type") != "authorization_code" {
			return syntheticResponse(request, http.StatusBadRequest, `{}`), nil
		}
		body := `{"access_token":"synthetic-new-access","refresh_token":"synthetic-new-refresh","token_type":"Bearer","expires_in":3600,"scope":"` + OAuthScope + `"}`
		return syntheticResponse(request, http.StatusOK, body), nil
	})
	client := newSyntheticClient(t, store, sessions, browser, transport, func() time.Time { return now })
	flow, err := client.StartConnect(context.Background(), syntheticOwner)
	if err != nil {
		t.Fatalf("StartConnect(synthetic Desktop PKCE): %v", err)
	}
	authorizationURL, err := url.Parse(browser.opened())
	if err != nil {
		t.Fatalf("parse synthetic browser authorization URL: %v", err)
	}
	query := authorizationURL.Query()
	if authorizationURL.Host != "accounts.google.com" || query.Get("scope") != OAuthScope || query.Get("response_type") != "code" ||
		query.Get("code_challenge_method") != "S256" || query.Get("access_type") != "offline" || query.Get("include_granted_scopes") != "false" {
		t.Fatalf("authorization URL = %s; want exact read-only PKCE scope", authorizationURL)
	}
	if strings.Contains(browser.opened(), "client_secret") {
		t.Fatalf("authorization URL included a client secret: %s", browser.opened())
	}
	pending := client.findFlow(syntheticOwner, flow.ID)
	callback := pending.redirectURI + "?code=synthetic-code&state=" + url.QueryEscape(query.Get("state"))
	loopback := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := loopback.Get(callback)
	if err != nil {
		t.Fatalf("synthetic loopback callback: %v", err)
	}
	if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/complete" {
		response.Body.Close()
		t.Fatalf("loopback callback response = %d %q; want local completion redirect", response.StatusCode, response.Header.Get("Location"))
	}
	completeURL := "http://" + response.Request.URL.Host + "/complete"
	response.Body.Close()
	complete, err := http.Get(completeURL)
	if err == nil {
		complete.Body.Close()
	}
	account, err := client.WaitConnect(context.Background(), syntheticOwner, flow.ID)
	if err != nil || !account.Connected || account.Scope != OAuthScope || account.SelectedCalendarHandle != "" {
		t.Fatalf("WaitConnect() = %+v, %v", account, err)
	}
	if tokenCalls != 1 || sessions.leases != 1 {
		t.Fatalf("OAuth token exchanges=%d owner commit leases=%d; want 1 and 1", tokenCalls, sessions.leases)
	}
	bundle := store.read(t, syntheticOwner.OwnerID)
	if bundle.AccessToken != "synthetic-new-access" || bundle.RefreshToken != "synthetic-new-refresh" || bundle.Scope != OAuthScope {
		t.Fatalf("protected OAuth bundle = %+v; want read-only synthetic credentials", bundle)
	}
	bundle.wipe()
	encoded, _ := json.Marshal(account)
	if strings.Contains(string(encoded), "synthetic-new-access") || strings.Contains(string(encoded), "synthetic-new-refresh") {
		t.Fatalf("OAuth account DTO leaked tokens: %s", encoded)
	}
}

func TestDisconnectRevokesAndDeletesOwnerBoundCredential(t *testing.T) {
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	store := newSyntheticCredentialStore()
	store.put(t, syntheticOwner.OwnerID, syntheticBundle(now))
	sessions := &syntheticOwnerSessions{valid: true}
	var revokeForm url.Values
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.Host != "oauth2.googleapis.com" || request.URL.Path != "/revoke" {
			return nil, errors.New("unexpected synthetic revocation request")
		}
		body := readRequestBody(t, request)
		revokeForm, _ = url.ParseQuery(body)
		return syntheticResponse(request, http.StatusOK, ""), nil
	})
	client := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, transport, func() time.Time { return now })
	result, err := client.Disconnect(context.Background(), syntheticOwner)
	if err != nil || !result.Disconnected || !result.ProviderRevoked || revokeForm.Get("token") != "synthetic-refresh-token" {
		t.Fatalf("Disconnect() = %+v, %v revoke=%v", result, err, revokeForm)
	}
	if _, err := store.Load(context.Background(), credentialBinding(syntheticOwner.OwnerID)); !errors.Is(err, credentialvault.ErrNotFound) {
		t.Fatalf("protected credential after disconnect = %v, want deleted", err)
	}
}

func TestExpiredAccessTokenRefreshPersistsRotatedSyntheticCredentials(t *testing.T) {
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	store := newSyntheticCredentialStore()
	bundle := syntheticBundle(now)
	bundle.ExpiresAt = now.Add(-time.Minute)
	store.put(t, syntheticOwner.OwnerID, bundle)
	sessions := &syntheticOwnerSessions{valid: true}
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.Host != "oauth2.googleapis.com" || request.URL.Path != "/token" {
			return nil, errors.New("unexpected synthetic refresh request")
		}
		form, err := url.ParseQuery(readRequestBody(t, request))
		if err != nil || form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "synthetic-refresh-token" || form.Get("client_secret") != "" {
			return syntheticResponse(request, http.StatusBadRequest, `{}`), nil
		}
		return syntheticResponse(request, http.StatusOK, `{"access_token":"synthetic-rotated-access","refresh_token":"synthetic-rotated-refresh","token_type":"Bearer","expires_in":3600,"scope":"`+OAuthScope+`"}`), nil
	})
	client := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, transport, func() time.Time { return now })
	loaded := store.read(t, syntheticOwner.OwnerID)
	defer loaded.wipe()

	got, err := client.accessToken(context.Background(), syntheticOwner, &loaded)
	if err != nil || got != "synthetic-rotated-access" {
		t.Fatalf("accessToken(expired synthetic credential) = %q, %v; want rotated access token", got, err)
	}
	persisted := store.read(t, syntheticOwner.OwnerID)
	defer persisted.wipe()
	if persisted.AccessToken != "synthetic-rotated-access" || persisted.RefreshToken != "synthetic-rotated-refresh" || persisted.SelectedCalendarID != bundle.SelectedCalendarID {
		t.Fatalf("protected credentials after refresh = %+v; want rotated tokens and preserved calendar selection", persisted)
	}
	if sessions.leases != 1 {
		t.Fatalf("refresh owner commit leases = %d; want 1", sessions.leases)
	}
}

func TestRevokedOwnerCannotPersistRefreshedCredential(t *testing.T) {
	now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
	store := newSyntheticCredentialStore()
	bundle := syntheticBundle(now)
	bundle.ExpiresAt = now.Add(-time.Minute)
	store.put(t, syntheticOwner.OwnerID, bundle)
	sessions := &syntheticOwnerSessions{valid: true, revokeAtNextLease: true}
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.URL.Host != "oauth2.googleapis.com" || request.URL.Path != "/token" {
			return nil, errors.New("unexpected synthetic refresh request")
		}
		return syntheticResponse(request, http.StatusOK, `{"access_token":"synthetic-uncommitted-access","refresh_token":"synthetic-uncommitted-refresh","token_type":"Bearer","expires_in":3600,"scope":"`+OAuthScope+`"}`), nil
	})
	client := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, transport, func() time.Time { return now })
	loaded := store.read(t, syntheticOwner.OwnerID)
	defer loaded.wipe()

	got, err := client.accessToken(context.Background(), syntheticOwner, &loaded)
	if got != "" || !errors.Is(err, ErrOwnerSessionInvalid) {
		t.Fatalf("accessToken(revoked owner before refresh commit) = %q, %v; want empty token and owner-session rejection", got, err)
	}
	persisted := store.read(t, syntheticOwner.OwnerID)
	defer persisted.wipe()
	if persisted.AccessToken != bundle.AccessToken || persisted.RefreshToken != bundle.RefreshToken {
		t.Fatalf("protected credentials after revoked refresh = %+v; want original credentials unchanged", persisted)
	}
}

func TestInvalidGrantClearsCredentialOnlyUnderCurrentOwnerLease(t *testing.T) {
	tests := []struct {
		name              string
		revokeAtNextLease bool
		wantErr           error
		wantCredential    bool
	}{
		{name: "current owner clears stale consent", wantErr: ErrConsentRequired},
		{name: "revoked owner retains credential", revokeAtNextLease: true, wantErr: ErrOwnerSessionInvalid, wantCredential: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			now := time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC)
			store := newSyntheticCredentialStore()
			bundle := syntheticBundle(now)
			bundle.ExpiresAt = now.Add(-time.Minute)
			store.put(t, syntheticOwner.OwnerID, bundle)
			sessions := &syntheticOwnerSessions{valid: true, revokeAtNextLease: test.revokeAtNextLease}
			transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.Method != http.MethodPost || request.URL.Host != "oauth2.googleapis.com" || request.URL.Path != "/token" {
					return nil, errors.New("unexpected synthetic refresh request")
				}
				return syntheticResponse(request, http.StatusBadRequest, `{"error":"invalid_grant"}`), nil
			})
			client := newSyntheticClient(t, store, sessions, &syntheticBrowser{}, transport, func() time.Time { return now })
			loaded := store.read(t, syntheticOwner.OwnerID)
			defer loaded.wipe()

			got, err := client.accessToken(context.Background(), syntheticOwner, &loaded)
			if got != "" || !errors.Is(err, test.wantErr) {
				t.Fatalf("accessToken(invalid_grant, revoked=%t) = %q, %v; want empty token and %v", test.revokeAtNextLease, got, err, test.wantErr)
			}
			_, loadErr := store.Load(context.Background(), credentialBinding(syntheticOwner.OwnerID))
			if test.wantCredential {
				if loadErr != nil {
					t.Fatalf("protected credential after revoked invalid_grant cleanup = %v; want original credential retained", loadErr)
				}
				return
			}
			if !errors.Is(loadErr, credentialvault.ErrNotFound) {
				t.Fatalf("protected credential after current-owner invalid_grant cleanup = %v; want deleted", loadErr)
			}
		})
	}
}

func readRequestBody(t *testing.T, request *http.Request) string {
	t.Helper()
	if request.Body == nil {
		return ""
	}
	body, err := io.ReadAll(request.Body)
	if err != nil {
		t.Fatalf("read synthetic request body: %v", err)
	}
	return string(body)
}

var _ credentialvault.Store = (*syntheticCredentialStore)(nil)
var _ OwnerSessionCommitLease = (*syntheticOwnerSessions)(nil)
