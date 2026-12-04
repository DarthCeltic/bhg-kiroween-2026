//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/DarthCeltic/brain-housing-group/internal/connectors/gmail"
	"github.com/DarthCeltic/brain-housing-group/internal/connectors/googlecalendar"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

type googleOAuthRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn googleOAuthRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

type syntheticGoogleOAuthSessions struct {
	gmailOwner    gmail.OwnerSession
	calendarOwner googlecalendar.OwnerSession
}

func (sessions syntheticGoogleOAuthSessions) ResolveGmailOwnerSession(_ context.Context, request *http.Request) (gmail.OwnerSession, error) {
	if cookie, err := request.Cookie("bhg_owner_session"); err != nil || cookie.Value != "synthetic-owner-session" {
		return gmail.OwnerSession{}, errors.New("synthetic owner cookie rejected")
	}
	return sessions.gmailOwner, nil
}

func (sessions syntheticGoogleOAuthSessions) ResolveGoogleCalendarOwnerSession(_ context.Context, request *http.Request) (googlecalendar.OwnerSession, error) {
	if cookie, err := request.Cookie("bhg_owner_session"); err != nil || cookie.Value != "synthetic-owner-session" {
		return googlecalendar.OwnerSession{}, errors.New("synthetic owner cookie rejected")
	}
	return sessions.calendarOwner, nil
}

type syntheticGmailAuthorizationURLSource struct {
	owner    gmail.OwnerSession
	flowID   string
	url      string
	consumed bool
}

func (source *syntheticGmailAuthorizationURLSource) TakeAuthorizationURLForBroker(_ context.Context, owner gmail.OwnerSession, flowID string) (string, error) {
	if source == nil || source.consumed || owner != source.owner || flowID != source.flowID {
		return "", errors.New("synthetic Gmail flow is unavailable")
	}
	source.consumed = true
	return source.url, nil
}

func (source *syntheticGmailAuthorizationURLSource) AcknowledgeAuthorizationURLBrokerLaunch(_ context.Context, owner gmail.OwnerSession, flowID string) error {
	if source == nil || !source.consumed || owner != source.owner || flowID != source.flowID {
		return errors.New("synthetic Gmail handoff cannot be acknowledged")
	}
	return nil
}

func (source *syntheticGmailAuthorizationURLSource) RejectAuthorizationURLBrokerLaunch(_ context.Context, owner gmail.OwnerSession, flowID string) error {
	if source == nil || !source.consumed || owner != source.owner || flowID != source.flowID {
		return errors.New("synthetic Gmail handoff cannot be rejected")
	}
	return nil
}

type syntheticCalendarAuthorizationURLSource struct {
	owner    googlecalendar.OwnerSession
	flowID   string
	url      string
	consumed bool
}

func (source *syntheticCalendarAuthorizationURLSource) TakeAuthorizationURLForBroker(_ context.Context, owner googlecalendar.OwnerSession, flowID string) (string, error) {
	if source == nil || source.consumed || owner != source.owner || flowID != source.flowID {
		return "", errors.New("synthetic Calendar flow is unavailable")
	}
	source.consumed = true
	return source.url, nil
}

func (source *syntheticCalendarAuthorizationURLSource) AcknowledgeAuthorizationURLBrokerLaunch(_ context.Context, owner googlecalendar.OwnerSession, flowID string) error {
	if source == nil || !source.consumed || owner != source.owner || flowID != source.flowID {
		return errors.New("synthetic Calendar handoff cannot be acknowledged")
	}
	return nil
}

func (source *syntheticCalendarAuthorizationURLSource) RejectAuthorizationURLBrokerLaunch(_ context.Context, owner googlecalendar.OwnerSession, flowID string) error {
	if source == nil || !source.consumed || owner != source.owner || flowID != source.flowID {
		return errors.New("synthetic Calendar handoff cannot be rejected")
	}
	return nil
}

func syntheticGoogleOAuthAuthorizationURL(scope string) string {
	nonce := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x53}, 32))
	query := url.Values{
		"client_id":              {"synthetic-desktop.apps.googleusercontent.com"},
		"redirect_uri":           {"http://127.0.0.1:43081/oauth2callback"},
		"response_type":          {"code"},
		"scope":                  {scope},
		"state":                  {nonce},
		"code_challenge":         {nonce},
		"code_challenge_method":  {"S256"},
		"access_type":            {"offline"},
		"include_granted_scopes": {"false"},
		"prompt":                 {"consent"},
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?" + query.Encode()
}

func googleOAuthResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestPackagedGoogleOAuthBrokerBindsOneTimeURLAndNeverReturnsItToWebView(t *testing.T) {
	flowID := strings.Repeat("A", 32)
	authorizationURL := syntheticGoogleOAuthAuthorizationURL(gmail.ScopeReadOnly)
	if err := gmail.ValidateAuthorizationURL(authorizationURL); err != nil {
		t.Fatalf("synthetic Gmail URL fixture failed provider validation: %v", err)
	}
	urlCalls := 0
	acknowledgementCalls := 0
	serviceCalls := 0
	var transportFailure string
	transport := googleOAuthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		serviceCalls++
		if request.Method != http.MethodPost || request.URL.RawQuery != "" ||
			request.Header.Get("Origin") != "http://127.0.0.1:8787" {
			transportFailure = "Google broker sent an invalid service request"
			return nil, errors.New(transportFailure)
		}
		cookie, err := request.Cookie("bhg_owner_session")
		if err != nil || cookie.Value != "synthetic-owner-session" {
			transportFailure = "Google broker did not preserve the current owner cookie"
			return nil, errors.New(transportFailure)
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			transportFailure = err.Error()
			return nil, err
		}
		var handoff googleOAuthBrowserRequest
		if err := json.Unmarshal(body, &handoff); err != nil || handoff.Provider != "gmail" || handoff.FlowID != flowID {
			transportFailure = "Google broker did not bind the exact Gmail flow: " + string(body)
			return nil, errors.New(transportFailure)
		}
		switch request.URL.Path {
		case bhgGoogleOAuthBrokerPath:
			urlCalls++
			if urlCalls > 1 {
				payload, _ := json.Marshal(googleOAuthAuthorizationURLResponse{HandoffState: "opened"})
				return googleOAuthResponse(http.StatusOK, string(payload)), nil
			}
			payload, _ := json.Marshal(googleOAuthAuthorizationURLResponse{AuthorizationURL: authorizationURL, HandoffState: "ready"})
			return googleOAuthResponse(http.StatusOK, string(payload)), nil
		case bhgGoogleOAuthOpenedPath:
			acknowledgementCalls++
			return googleOAuthResponse(http.StatusNoContent, ""), nil
		default:
			transportFailure = "Google broker called an unexpected service route: " + request.URL.Path
			return nil, errors.New(transportFailure)
		}
	})
	var launched []string
	handler, closeHandler, err := newPackagedBrokerHandlerWithOptions(
		"DarthCeltic.BHG_synthetic", "S-1-15-2-synthetic", transport, nil, nil,
		func(value string) error { launched = append(launched, value); return nil },
	)
	if err != nil {
		t.Fatalf("newPackagedBrokerHandlerWithOptions(synthetic Google broker) = %v", err)
	}
	defer closeHandler()

	for attempt := 0; attempt < 2; attempt++ {
		request := httptest.NewRequest(http.MethodPost, "http://localhost:8787"+bhgGoogleOAuthBrowserRoute,
			strings.NewReader(`{"provider":"gmail","flow_id":"`+flowID+`"}`))
		request.Header.Set("Origin", bhgPackagedUIOrigin)
		request.Header.Set("Content-Type", "application/json")
		request.AddCookie(&http.Cookie{Name: "bhg_owner_session", Value: "synthetic-owner-session"})
		request = request.WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(request.Context(), verifiedtransport.PackagePipeClient{
			PID: 4321, AppContainerSID: "S-1-15-2-synthetic",
		}))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		var result googleOAuthBrowserResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode packaged Google result %q: %v", response.Body.String(), err)
		}
		if attempt == 0 {
			if response.Code != http.StatusAccepted || !result.Opened || result.AlreadyOpened || result.HandoffPending {
				t.Fatalf("first packaged Google handoff = %d %s; transport calls %d failure %q; want accepted with no URL", response.Code, response.Body.String(), serviceCalls, transportFailure)
			}
			continue
		}
		if response.Code != http.StatusAccepted || !result.Opened || !result.AlreadyOpened || len(launched) != 1 {
			t.Fatalf("reopened packaged Google handoff = %d result %+v launches %d; want acknowledged resume and no second launch", response.Code, result, len(launched))
		}
		if strings.Contains(response.Body.String(), authorizationURL) || strings.Contains(response.Body.String(), strings.Repeat("S", 43)) {
			t.Fatalf("packaged Google broker disclosed authorization state to the WebView: %q", response.Body.String())
		}
	}
	if serviceCalls != 3 || urlCalls != 2 || acknowledgementCalls != 1 || len(launched) != 1 || launched[0] != authorizationURL {
		t.Fatalf("Google broker service/url/ack calls and launches = %d/%d/%d/%d, launch URL match %t; want one launch, one ack, and idempotent reopen", serviceCalls, urlCalls, acknowledgementCalls, len(launched), len(launched) == 1 && launched[0] == authorizationURL)
	}
}

func TestPackagedGoogleOAuthBrokerRejectsScopeAndUnverifiedRequests(t *testing.T) {
	flowID := strings.Repeat("B", 32)
	wrongScopeURL := syntheticGoogleOAuthAuthorizationURL(gmail.ScopeReadOnly)
	serviceCalls := 0
	transport := googleOAuthRoundTripFunc(func(*http.Request) (*http.Response, error) {
		serviceCalls++
		payload, _ := json.Marshal(googleOAuthAuthorizationURLResponse{AuthorizationURL: wrongScopeURL, HandoffState: "ready"})
		return googleOAuthResponse(http.StatusOK, string(payload)), nil
	})
	launches := 0
	handler, closeHandler, err := newPackagedBrokerHandlerWithOptions(
		"DarthCeltic.BHG_synthetic", "S-1-15-2-synthetic", transport, nil, nil,
		func(string) error { launches++; return nil },
	)
	if err != nil {
		t.Fatalf("newPackagedBrokerHandlerWithOptions(synthetic scope broker) = %v", err)
	}
	defer closeHandler()

	validRequest := func() *http.Request {
		request := httptest.NewRequest(http.MethodPost, "http://localhost:8787"+bhgGoogleOAuthBrowserRoute,
			strings.NewReader(`{"provider":"google_calendar","flow_id":"`+flowID+`"}`))
		request.Header.Set("Origin", bhgPackagedUIOrigin)
		request.Header.Set("Content-Type", "application/json")
		request.AddCookie(&http.Cookie{Name: "bhg_owner_session", Value: "synthetic-owner-session"})
		return request
	}

	wrongProviderResponse := httptest.NewRecorder()
	wrongProviderRequest := validRequest().WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(
		validRequest().Context(), verifiedtransport.PackagePipeClient{PID: 4321, AppContainerSID: "S-1-15-2-synthetic"},
	))
	handler.ServeHTTP(wrongProviderResponse, wrongProviderRequest)
	if wrongProviderResponse.Code != http.StatusConflict || launches != 0 || serviceCalls != 1 {
		t.Fatalf("Calendar broker accepted a Gmail scope: status %d launches %d service calls %d; want conflict and no launch", wrongProviderResponse.Code, launches, serviceCalls)
	}

	cases := []struct {
		name   string
		mutate func(*http.Request)
		status int
	}{
		{name: "unverified package client", status: http.StatusForbidden},
		{name: "wrong AppContainer", status: http.StatusForbidden, mutate: func(request *http.Request) {
			*request = *request.WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(request.Context(), verifiedtransport.PackagePipeClient{PID: 4321, AppContainerSID: "S-1-15-2-other"}))
		}},
		{name: "missing owner cookie", status: http.StatusUnauthorized, mutate: func(request *http.Request) {
			request.Header.Del("Cookie")
		}},
		{name: "wrong origin", status: http.StatusForbidden, mutate: func(request *http.Request) {
			request.Header.Set("Origin", "https://untrusted.example")
		}},
		{name: "unknown JSON field", status: http.StatusBadRequest, mutate: func(request *http.Request) {
			request.Body = io.NopCloser(strings.NewReader(`{"provider":"google_calendar","flow_id":"` + flowID + `","extra":true}`))
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			request := validRequest()
			if testCase.name != "unverified package client" {
				request = request.WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(request.Context(), verifiedtransport.PackagePipeClient{PID: 4321, AppContainerSID: "S-1-15-2-synthetic"}))
			}
			if testCase.mutate != nil {
				testCase.mutate(request)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != testCase.status {
				t.Errorf("packaged Google route(%s) = %d, want %d", testCase.name, response.Code, testCase.status)
			}
		})
	}
	if serviceCalls != 1 || launches != 0 {
		t.Fatalf("rejected Google broker requests reached service/launched browser %d/%d times; want 1/0", serviceCalls, launches)
	}
}

func TestPackagedGoogleOAuthBrokerKeepsActiveLaunchPending(t *testing.T) {
	flowID := strings.Repeat("L", 32)
	serviceCalls := 0
	transport := googleOAuthRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		serviceCalls++
		if request.URL.Path != bhgGoogleOAuthBrokerPath {
			return nil, errors.New("synthetic active handoff must not be acknowledged or failed")
		}
		payload, _ := json.Marshal(googleOAuthAuthorizationURLResponse{HandoffState: "launching"})
		return googleOAuthResponse(http.StatusOK, string(payload)), nil
	})
	launches := 0
	handler, closeHandler, err := newPackagedBrokerHandlerWithOptions(
		"DarthCeltic.BHG_synthetic", "S-1-15-2-synthetic", transport, nil, nil,
		func(string) error { launches++; return nil },
	)
	if err != nil {
		t.Fatalf("newPackagedBrokerHandlerWithOptions(synthetic active launch) = %v", err)
	}
	defer closeHandler()

	request := httptest.NewRequest(http.MethodPost, "http://localhost:8787"+bhgGoogleOAuthBrowserRoute,
		strings.NewReader(`{"provider":"google_calendar","flow_id":"`+flowID+`"}`))
	request.Header.Set("Origin", bhgPackagedUIOrigin)
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: "bhg_owner_session", Value: "synthetic-owner-session"})
	request = request.WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(request.Context(), verifiedtransport.PackagePipeClient{
		PID: 4321, AppContainerSID: "S-1-15-2-synthetic",
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var result googleOAuthBrowserResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode active Google handoff result %q: %v", response.Body.String(), err)
	}
	if response.Code != http.StatusAccepted || !result.HandoffPending || result.Opened || result.AlreadyOpened ||
		serviceCalls != 1 || launches != 0 {
		t.Fatalf("active Google handoff = %d result %+v service calls %d launches %d; want pending without relaunch or cancellation", response.Code, result, serviceCalls, launches)
	}
}

func TestGoogleOAuthServiceEndpointRequiresVerifiedBrokerAndOwnerSession(t *testing.T) {
	flowID := strings.Repeat("C", 32)
	authorizationURL := syntheticGoogleOAuthAuthorizationURL(gmail.ScopeReadOnly)
	if err := gmail.ValidateAuthorizationURL(authorizationURL); err != nil {
		t.Fatalf("synthetic Gmail URL fixture failed provider validation: %v", err)
	}
	owner := gmail.OwnerSession{OwnerID: "synthetic-owner", SessionID: "synthetic-session"}
	source := &syntheticGmailAuthorizationURLSource{
		owner: owner, flowID: flowID, url: authorizationURL,
	}
	sessions := syntheticGoogleOAuthSessions{gmailOwner: owner}
	runtime := &workbenchRuntime{protectedWorkflows: &protectedWorkflowComposition{
		gmailAuthorizationURLs: source, gmailOAuthSessions: sessions,
	}}
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+bhgGoogleOAuthBrokerPath,
		strings.NewReader(`{"provider":"gmail","flow_id":"`+flowID+`"}`))
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: "bhg_owner_session", Value: "synthetic-owner-session"})
	request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(), verifiedtransport.PackagedBrokerPipeClient{
		PID: 4321, PackageFamily: "DarthCeltic.BHG_synthetic",
	}))
	response := httptest.NewRecorder()
	googleOAuthAuthorizationURLFromService(response, request, runtime, "DarthCeltic.BHG_synthetic")
	var handoffResponse googleOAuthAuthorizationURLResponse
	if err := json.Unmarshal(response.Body.Bytes(), &handoffResponse); err != nil {
		t.Fatalf("decode verified Google service response %q: %v", response.Body.String(), err)
	}
	if response.Code != http.StatusOK || handoffResponse.AuthorizationURL != source.url || response.Header().Get("Cache-Control") == "" {
		t.Fatalf("verified Google service handoff = %d URL match %t, cache %q; want exact internal URL response with no-store", response.Code, handoffResponse.AuthorizationURL == source.url, response.Header().Get("Cache-Control"))
	}

	request = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787"+bhgGoogleOAuthBrokerPath,
		strings.NewReader(`{"provider":"gmail","flow_id":"`+flowID+`"}`))
	request.Header.Set("Origin", "http://127.0.0.1:8787")
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: "bhg_owner_session", Value: "synthetic-owner-session"})
	request = request.WithContext(verifiedtransport.WithVerifiedPackagedBrokerPipeClientContext(request.Context(), verifiedtransport.PackagedBrokerPipeClient{
		PID: 4321, PackageFamily: "DarthCeltic.BHG_other",
	}))
	response = httptest.NewRecorder()
	googleOAuthAuthorizationURLFromService(response, request, runtime, "DarthCeltic.BHG_synthetic")
	if response.Code != http.StatusForbidden || !source.consumed {
		t.Fatalf("unmatched broker identity response = %d, consumed %t; want forbidden before another flow read", response.Code, source.consumed)
	}
}
