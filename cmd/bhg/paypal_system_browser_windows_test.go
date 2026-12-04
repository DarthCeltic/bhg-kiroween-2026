//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

type paypalRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn paypalRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestPayPalSystemBrowserAcceptsOnlyExactSandboxIdentityCallback(t *testing.T) {
	state := strings.Repeat("a", 64)
	validScope := "https://uri.paypal.com/services/paypalattributes openid"
	validQuery := url.Values{"state": {state}, "code": {"synthetic-code"}, "scope": {validScope}}.Encode()
	gotState, code, providerError, err := parsePayPalIdentityCallbackQuery(validQuery)
	if err != nil || gotState != state || code != "synthetic-code" || providerError != "" {
		t.Fatalf("valid LIPP return = (%q, %q, %q, %v)", gotState, code, providerError, err)
	}

	cases := []struct {
		name  string
		query string
	}{
		{name: "empty code", query: url.Values{"state": {state}, "code": {""}, "scope": {validScope}}.Encode()},
		{name: "duplicate code", query: "state=" + state + "&code=one&code=two&scope=" + url.QueryEscape(validScope)},
		{name: "unknown parameter", query: validQuery + "&extra=value"},
		{name: "scope mismatch", query: url.Values{"state": {state}, "code": {"synthetic-code"}, "scope": {"openid https://uri.paypal.com/services/payments/payment"}}.Encode()},
		{name: "access denied with unknown parameter", query: url.Values{"state": {state}, "error": {"access_denied"}, "extra": {"value"}}.Encode()},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, _, _, err := parsePayPalIdentityCallbackQuery(testCase.query); err == nil {
				t.Fatal("parsePayPalIdentityCallbackQuery unexpectedly accepted malformed callback")
			}
		})
	}

	deniedQuery := url.Values{"state": {state}, "error": {"access_denied"}, "error_description": {"synthetic provider prose"}}.Encode()
	gotState, code, providerError, err = parsePayPalIdentityCallbackQuery(deniedQuery)
	if err != nil || gotState != state || code != "" || providerError != "access_denied" {
		t.Fatalf("sanitized access-denied return = (%q, %q, %q, %v)", gotState, code, providerError, err)
	}
}

func TestPayPalSystemBrowserValidatesExactStaticRedirectAndRequestedScopes(t *testing.T) {
	state := strings.Repeat("b", 64)
	query := url.Values{
		"flowEntry": {"static"}, "client_id": {"synthetic-rest-app"}, "response_type": {"code"},
		"scope": {bhgPayPalScope}, "redirect_uri": {bhgPayPalCallbackURL}, "state": {state},
	}
	valid := "https://www.sandbox.paypal.com/connect?" + query.Encode()
	if got, err := validatePayPalSystemBrowserURL(valid, bhgPayPalCallbackURL); err != nil || got != state {
		t.Fatalf("validatePayPalSystemBrowserURL(valid) = (%q, %v)", got, err)
	}
	query.Set("scope", "openid")
	if _, err := validatePayPalSystemBrowserURL("https://www.sandbox.paypal.com/connect?"+query.Encode(), bhgPayPalCallbackURL); err == nil {
		t.Fatal("system browser accepted an incomplete requested scope")
	}
}

func TestPackagedBrokerStartsLIPPWithoutReturningAuthorizationStateToWebView(t *testing.T) {
	state := strings.Repeat("c", 64)
	query := url.Values{
		"flowEntry": {"static"}, "client_id": {"synthetic-rest-app"}, "response_type": {"code"},
		"scope": {bhgPayPalScope}, "redirect_uri": {bhgPayPalCallbackURL}, "state": {state},
	}
	authorizationURL := "https://www.sandbox.paypal.com/connect?" + query.Encode()
	var calls []string
	var launched string
	forwarded := 0
	transport := paypalRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls = append(calls, request.Method+" "+request.URL.Path)
		switch request.URL.Path {
		case bhgPayPalBrokerStartPath:
			if request.Method != http.MethodPost || request.Header.Get("Content-Type") != "application/json" {
				return nil, errors.New("unexpected internal start request")
			}
			if cookie, err := request.Cookie("bhg_owner_session"); err != nil || cookie.Value != "synthetic-owner-session" {
				return nil, errors.New("broker did not bind start to the WebView owner session")
			}
			body, _ := io.ReadAll(request.Body)
			if string(body) != `{"owner_consented":true}` {
				return nil, errors.New("broker did not send exact consent")
			}
			return paypalHTTPResponse(http.StatusOK, `{"authorization_url":"`+authorizationURL+`","callback_url":"`+bhgPayPalCallbackURL+`"}`), nil
		case bhgPayPalBrokerReadyPath:
			if request.Method != http.MethodPost {
				return nil, errors.New("unexpected broker readiness method")
			}
			return paypalHTTPResponse(http.StatusNoContent, ""), nil
		case bhgPayPalBrokerReturnPath:
			forwarded++
			if request.Method != http.MethodPost || request.URL.RawQuery != "" {
				return nil, errors.New("callback was not forwarded through the internal broker-only route")
			}
			var body struct {
				State string `json:"state"`
				Code  string `json:"code"`
				Error string `json:"error"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil || body.State != state || body.Code != "synthetic-callback-code" || body.Error != "" {
				return nil, errors.New("callback body did not match the active synthetic flow")
			}
			return paypalHTTPResponse(http.StatusOK, `{"result":"complete"}`), nil
		default:
			return nil, errors.New("broker called an unexpected service route")
		}
	})
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	handler, closeHandler, err := newPackagedBrokerHandlerWithOptions(
		"DarthCeltic.BHG_synthetic", "S-1-15-2-synthetic", transport, nil,
		func() (net.Listener, error) { return listener, nil },
		func(value string) error { launched = value; return nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	defer closeHandler()
	request := httptest.NewRequest(http.MethodPost, "http://localhost:8787"+bhgPayPalBrowserRoute, strings.NewReader(`{"owner_consented":true}`))
	request.Header.Set("Origin", bhgPackagedUIOrigin)
	request.AddCookie(&http.Cookie{Name: "bhg_owner_session", Value: "synthetic-owner-session"})
	request = request.WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(request.Context(), verifiedtransport.PackagePipeClient{
		PID: 4321, AppContainerSID: "S-1-15-2-synthetic",
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || response.Body.String() != `{"opened":true}` {
		t.Fatalf("broker response = %d %s, want accepted/opened only", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), state) || strings.Contains(response.Body.String(), authorizationURL) || launched != authorizationURL {
		t.Fatalf("OAuth state/URL exposure or launch mismatch: response=%q launched=%q", response.Body.String(), launched)
	}
	if !reflect.DeepEqual(calls, []string{"POST " + bhgPayPalBrokerStartPath, "POST " + bhgPayPalBrokerReadyPath}) {
		t.Fatalf("broker service calls = %#v", calls)
	}

	// The WebView may call the ordinary broker endpoint, but internal service
	// paths are never routed through its generic API proxy.
	request = httptest.NewRequest(http.MethodPost, "http://localhost:8787"+bhgPayPalBrokerStartPath, strings.NewReader(`{"owner_consented":true}`))
	request.Header.Set("Origin", bhgPackagedUIOrigin)
	request = request.WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(request.Context(), verifiedtransport.PackagePipeClient{
		PID: 4321, AppContainerSID: "S-1-15-2-synthetic",
	}))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || len(calls) != 2 {
		t.Fatalf("WebView internal route status/calls = %d/%d, want 404 and no service request", response.Code, len(calls))
	}
	callbackPath := "/internal/paypal/sandbox-account-identity/callback"
	request = httptest.NewRequest(http.MethodPost, "http://localhost:8787"+callbackPath,
		strings.NewReader(`{"state":"`+state+`","code":"synthetic-callback-code"}`))
	request.Header.Set("Origin", bhgPackagedUIOrigin)
	request = request.WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(request.Context(), verifiedtransport.PackagePipeClient{
		PID: 4321, AppContainerSID: "S-1-15-2-synthetic",
	}))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || len(calls) != 2 || forwarded != 0 {
		t.Fatalf("WebView internal callback status/service-forwards = %d/%d/%d, want 404/2/0", response.Code, len(calls), forwarded)
	}

	// A valid callback after the denied WebView request proves that request did
	// not consume or cancel the broker's pending state.
	returnQuery := url.Values{
		"state": {state}, "code": {"synthetic-callback-code"},
		"scope": {bhgPayPalScope},
	}.Encode()
	returnURL := "http://" + listener.Addr().String() + bhgPayPalCallbackPath + "?" + returnQuery
	callbackRequest, err := http.NewRequest(http.MethodGet, returnURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	callbackRequest.Host = bhgPayPalCallbackHost
	callbackResponse, err := (&http.Client{Timeout: 5 * time.Second}).Do(callbackRequest)
	if err != nil {
		t.Fatalf("active broker callback failed after WebView internal request: %v", err)
	}
	defer callbackResponse.Body.Close()
	callbackBody, _ := io.ReadAll(callbackResponse.Body)
	if callbackResponse.StatusCode != http.StatusOK || forwarded != 1 || strings.Contains(string(callbackBody), state) || strings.Contains(string(callbackBody), "synthetic-callback-code") {
		t.Fatalf("post-WebView broker callback status/forwards/body = %d/%d/%q", callbackResponse.StatusCode, forwarded, string(callbackBody))
	}
}

func TestBrokerForwardedPayPalCallbackConsumesPendingFlowOnce(t *testing.T) {
	state := strings.Repeat("d", 64)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	flow := &packagedPayPalBrowserFlow{
		stateDigest: sha256.Sum256([]byte(state)), expiresAt: time.Now().UTC().Add(time.Minute),
		server: &http.Server{}, listener: listener,
	}
	forwarded := 0
	browser := &packagedPayPalSystemBrowser{pending: flow, transport: paypalRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		forwarded++
		if request.Method != http.MethodPost || request.URL.Path != bhgPayPalBrokerReturnPath || request.URL.RawQuery != "" {
			return nil, errors.New("callback was not forwarded through the internal broker-only route")
		}
		var body struct {
			State string `json:"state"`
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil || body.State != state || body.Code != "synthetic-code" || body.Error != "" {
			return nil, errors.New("broker callback body did not contain the exact pending input")
		}
		return paypalHTTPResponse(http.StatusOK, `{"result":"complete"}`), nil
	})}
	makeRequest := func() *http.Request {
		request := httptest.NewRequest(http.MethodGet, "http://"+bhgPayPalCallbackHost+bhgPayPalCallbackPath+
			"?state="+state+"&code=synthetic-code&scope="+url.QueryEscape("openid https://uri.paypal.com/services/paypalattributes"), nil)
		request.Host = bhgPayPalCallbackHost
		request.RemoteAddr = "127.0.0.1:54321"
		return request
	}
	first := httptest.NewRecorder()
	browser.handleCallback(flow, first, makeRequest())
	if first.Code != http.StatusOK || forwarded != 1 || strings.Contains(first.Body.String(), state) || strings.Contains(first.Body.String(), "synthetic-code") {
		t.Fatalf("first callback status/forwards/body = %d/%d/%q", first.Code, forwarded, first.Body.String())
	}
	second := httptest.NewRecorder()
	browser.handleCallback(flow, second, makeRequest())
	if second.Code != http.StatusConflict || forwarded != 1 {
		t.Fatalf("replayed callback status/forwards = %d/%d, want 409/1", second.Code, forwarded)
	}
}

func paypalHTTPResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
