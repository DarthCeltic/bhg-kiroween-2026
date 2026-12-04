package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/googlecalendar"
)

type syntheticGoogleCalendarSessions struct{ owner googlecalendar.OwnerSession }

func (sessions syntheticGoogleCalendarSessions) ResolveGoogleCalendarOwnerSession(context.Context, *http.Request) (googlecalendar.OwnerSession, error) {
	return sessions.owner, nil
}

type syntheticGoogleCalendarService struct {
	accountCalls int
	eventCalls   int
	lastOwner    googlecalendar.OwnerSession
	account      googlecalendar.AccountView
	eventPage    googlecalendar.EventPage
	windowStart  time.Time
	windowEnd    time.Time
}

func (service *syntheticGoogleCalendarService) StartConnect(_ context.Context, owner googlecalendar.OwnerSession) (googlecalendar.OAuthFlow, error) {
	service.lastOwner = owner
	return googlecalendar.OAuthFlow{ID: "synthetic-flow", Scope: googlecalendar.OAuthScope, ExpiresAt: time.Date(2026, 11, 21, 16, 0, 0, 0, time.UTC)}, nil
}

func (service *syntheticGoogleCalendarService) WaitConnect(_ context.Context, owner googlecalendar.OwnerSession, _ string) (googlecalendar.AccountView, error) {
	service.lastOwner = owner
	return service.account, nil
}

func (service *syntheticGoogleCalendarService) CancelConnect(_ context.Context, owner googlecalendar.OwnerSession, _ string) error {
	service.lastOwner = owner
	return nil
}

func (service *syntheticGoogleCalendarService) Account(_ context.Context, owner googlecalendar.OwnerSession) (googlecalendar.AccountView, error) {
	service.lastOwner = owner
	service.accountCalls++
	return service.account, nil
}

func (service *syntheticGoogleCalendarService) Disconnect(_ context.Context, owner googlecalendar.OwnerSession) (googlecalendar.DisconnectResult, error) {
	service.lastOwner = owner
	return googlecalendar.DisconnectResult{Disconnected: true, ProviderRevoked: true}, nil
}

func (service *syntheticGoogleCalendarService) Calendars(_ context.Context, owner googlecalendar.OwnerSession) ([]googlecalendar.CalendarOption, error) {
	service.lastOwner = owner
	return []googlecalendar.CalendarOption{{Handle: strings.Repeat("a", 64), Summary: "Synthetic family calendar", Primary: true, ReadOnly: true}}, nil
}

func (service *syntheticGoogleCalendarService) SelectCalendar(_ context.Context, owner googlecalendar.OwnerSession, handle string) (googlecalendar.CalendarSelection, error) {
	service.lastOwner = owner
	return googlecalendar.CalendarSelection{Handle: handle, Summary: "Synthetic family calendar"}, nil
}

func (service *syntheticGoogleCalendarService) Events(_ context.Context, owner googlecalendar.OwnerSession, start, end time.Time) (googlecalendar.EventPage, error) {
	service.lastOwner = owner
	service.eventCalls++
	service.windowStart, service.windowEnd = start, end
	return service.eventPage, nil
}

func TestGoogleCalendarRoutesUseOwnerSessionAndRetainPartialPageSignal(t *testing.T) {
	service := &syntheticGoogleCalendarService{
		account: googlecalendar.AccountView{Connected: true, Scope: googlecalendar.OAuthScope, Permission: googlecalendar.PermissionConnected,
			ConnectedAt: time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)},
		eventPage: googlecalendar.EventPage{
			Events:   []googlecalendar.Event{{ID: strings.Repeat("b", 64), UIDFingerprint: strings.Repeat("b", 64), Title: "Synthetic event", Status: "confirmed"}},
			Calendar: googlecalendar.CalendarSelection{Handle: strings.Repeat("a", 64), Summary: "Synthetic family calendar"},
			TimeMin:  time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC), TimeMax: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC),
			FetchedAt: time.Date(2026, 11, 21, 15, 0, 0, 0, time.UTC), MoreAvailable: true,
		},
	}
	owner := googlecalendar.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-session"}
	sessions := syntheticGoogleCalendarSessions{owner: owner}
	qualified := &Handler{ownerActionAuthorizer: &fakeSensitiveOwnerActionAuthorizer{status: qualifiedTestSecurityBoundary()}}
	if err := ConfigureGoogleCalendarAPI(&closeableHandler{Handler: http.NotFoundHandler(), api: qualified}, service, sessions); err != nil {
		t.Fatalf("ConfigureGoogleCalendarAPI(): %v", err)
	}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, qualified)

	accountRequest := localWriteRequest(http.MethodGet, "/api/v1/google-calendar/account", "")
	accountRequest.Header.Set("X-BHG-Owner-Started", "true")
	accountResponse := httptest.NewRecorder()
	mux.ServeHTTP(accountResponse, accountRequest)
	if accountResponse.Code != http.StatusOK || !strings.Contains(accountResponse.Body.String(), `"connected":true`) || service.lastOwner != owner {
		t.Fatalf("owner-scoped Google Calendar account = %d %s owner=%+v", accountResponse.Code, accountResponse.Body.String(), service.lastOwner)
	}
	if strings.Contains(accountResponse.Body.String(), "synthetic-access-token") || strings.Contains(accountResponse.Body.String(), "synthetic-refresh-token") {
		t.Fatalf("account response leaked credentials: %s", accountResponse.Body.String())
	}

	start := "2026-11-21T00:00:00Z"
	end := "2026-11-22T00:00:00Z"
	eventRequest := localWriteRequest(http.MethodGet, "/api/v1/google-calendar/events?time_min="+start+"&time_max="+end, "")
	eventRequest.Header.Set("X-BHG-Owner-Started", "true")
	eventResponse := httptest.NewRecorder()
	mux.ServeHTTP(eventResponse, eventRequest)
	var page googlecalendar.EventPage
	if err := json.Unmarshal(eventResponse.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode event page: %v", err)
	}
	if eventResponse.Code != http.StatusOK || !page.MoreAvailable || service.eventCalls != 1 || service.windowStart.IsZero() || !service.windowEnd.After(service.windowStart) {
		t.Fatalf("Google Calendar event route = %d %+v service=%+v", eventResponse.Code, page, service)
	}

	unknownQuery := localWriteRequest(http.MethodGet, "/api/v1/google-calendar/events?time_min="+start+"&time_max="+end+"&owner_id=renderer-supplied", "")
	unknownQuery.Header.Set("X-BHG-Owner-Started", "true")
	unknownResponse := httptest.NewRecorder()
	mux.ServeHTTP(unknownResponse, unknownQuery)
	if unknownResponse.Code != http.StatusBadRequest || service.eventCalls != 1 {
		t.Fatalf("Google Calendar route accepted renderer identity = %d %s calls=%d", unknownResponse.Code, unknownResponse.Body.String(), service.eventCalls)
	}
}

func TestGoogleCalendarRoutesRemainClosedOutsideQualifiedOwnerBoundary(t *testing.T) {
	service := &syntheticGoogleCalendarService{}
	handler := &Handler{
		googleCalendar:         service,
		googleCalendarSessions: syntheticGoogleCalendarSessions{owner: googlecalendar.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-session"}},
		ownerActionAuthorizer:  &fakeSensitiveOwnerActionAuthorizer{status: unpackagedDevelopmentSecurityBoundary()},
	}
	mux := http.NewServeMux()
	registerAPIRoutes(mux, handler)
	request := localWriteRequest(http.MethodGet, "/api/v1/google-calendar/account", "")
	request.Header.Set("X-BHG-Owner-Started", "true")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || service.accountCalls != 0 {
		t.Fatalf("Google Calendar route outside qualified owner boundary = %d %s provider calls=%d", response.Code, response.Body.String(), service.accountCalls)
	}
}

func TestGoogleCalendarReadinessIsPublicAndReportsOnlyTheFirstCapabilityBlocker(t *testing.T) {
	tests := []struct {
		name          string
		configure      func(*Handler) error
		wantState      string
		wantBlocker    string
		wantReady      bool
	}{
		{
			name: "protected storage is the first blocker by default",
			wantState: "blocked", wantBlocker: "protected_storage_qualification",
		},
		{
			name: "missing desktop client is reported after protected composition",
			configure: func(handler *Handler) error {
				return ConfigureGoogleCalendarUnavailable(
					&closeableHandler{Handler: http.NotFoundHandler(), api: handler},
					syntheticGoogleCalendarSessions{owner: googlecalendar.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-session"}},
					"Google Desktop client is unavailable; internal registry details stay private",
				)
			},
			wantState: "blocked", wantBlocker: "desktop_oauth_client",
		},
		{
			name: "configured adapter still requires owner consent",
			configure: func(handler *Handler) error {
				return ConfigureGoogleCalendarAPI(
					&closeableHandler{Handler: http.NotFoundHandler(), api: handler},
					&syntheticGoogleCalendarService{},
					syntheticGoogleCalendarSessions{owner: googlecalendar.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-session"}},
				)
			},
			wantState: "ready_for_owner_consent", wantReady: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler := &Handler{}
			if test.configure != nil {
				if err := test.configure(handler); err != nil {
					t.Fatalf("configure calendar state: %v", err)
				}
			}
			mux := http.NewServeMux()
			registerAPIRoutes(mux, handler)
			request := httptest.NewRequest(http.MethodGet, "/api/v1/google-calendar/readiness", nil)
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, request)
			var readiness GoogleCalendarReadiness
			if err := json.Unmarshal(response.Body.Bytes(), &readiness); err != nil {
				t.Fatalf("decode readiness: %v; response=%s", err, response.Body.String())
			}
			if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
				readiness.State != test.wantState || readiness.ReadyToConnect != test.wantReady ||
				readiness.FirstBlocker != test.wantBlocker || len(readiness.Steps) != 3 {
				t.Fatalf("calendar readiness = %d %+v headers=%v", response.Code, readiness, response.Header())
			}
			if strings.Contains(response.Body.String(), "registry details") || strings.Contains(response.Body.String(), "HKLM") ||
				strings.Contains(response.Body.String(), "synthetic-owner") || strings.Contains(response.Body.String(), "client_id") {
				t.Fatalf("readiness exposed private setup or owner data: %s", response.Body.String())
			}
		})
	}
}
