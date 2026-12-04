//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/DarthCeltic/brain-housing-group/internal/experience/api"
	"github.com/DarthCeltic/brain-housing-group/internal/platform/verifiedtransport"
)

func TestOwnerWebAuthnOptionsRequireBHGLocalhostAndUserVerification(t *testing.T) {
	validCreate := ownerWebAuthnRequest{
		Operation: ownerWebAuthnCreate,
		Options:   json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rp":{"id":"localhost","name":"BHG"},"user":{"id":"AQID","name":"owner","displayName":"BHG owner"},"pubKeyCredParams":[{"type":"public-key","alg":-7}],"authenticatorSelection":{"userVerification":"required"},"attestation":"none"}`),
	}
	if err := validateOwnerWebAuthnOptions(validCreate); err != nil {
		t.Fatalf("valid owner enrollment options rejected: %v", err)
	}
	validGet := ownerWebAuthnRequest{
		Operation: ownerWebAuthnGet,
		Options:   json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rpId":"localhost","userVerification":"required","allowCredentials":[]}`),
	}
	if err := validateOwnerWebAuthnOptions(validGet); err != nil {
		t.Fatalf("valid owner assertion options rejected: %v", err)
	}

	cases := []struct {
		name    string
		request ownerWebAuthnRequest
	}{
		{"foreign creation RP", ownerWebAuthnRequest{Operation: ownerWebAuthnCreate, Options: json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rp":{"id":"evil.example"},"authenticatorSelection":{"userVerification":"required"}}`)}},
		{"optional creation verification", ownerWebAuthnRequest{Operation: ownerWebAuthnCreate, Options: json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rp":{"id":"localhost"},"authenticatorSelection":{"userVerification":"preferred"}}`)}},
		{"foreign assertion RP", ownerWebAuthnRequest{Operation: ownerWebAuthnGet, Options: json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rpId":"evil.example","userVerification":"required"}`)}},
		{"missing assertion UV", ownerWebAuthnRequest{Operation: ownerWebAuthnGet, Options: json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rpId":"localhost"}`)}},
		{"short challenge", ownerWebAuthnRequest{Operation: ownerWebAuthnGet, Options: json.RawMessage(`{"challenge":"AQID","rpId":"localhost","userVerification":"required"}`)}},
		{"duplicate challenge key", ownerWebAuthnRequest{Operation: ownerWebAuthnGet, Options: json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rpId":"localhost","userVerification":"required"}`)}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := validateOwnerWebAuthnOptions(testCase.request); err == nil {
				t.Fatal("unsafe or incomplete WebAuthn options were accepted")
			}
		})
	}
}

func TestPackagedOwnerWebAuthnSystemBrowserReturnsOneUseCredentialToSameUIProcess(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var launched string
	browser := newPackagedOwnerWebAuthnSystemBrowser(
		func() (net.Listener, error) { return listener, nil },
		func(target string) error { launched = target; return nil },
	)
	defer browser.close()

	request := ownerWebAuthnRequest{
		Operation: ownerWebAuthnCreate,
		Options:   json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rp":{"id":"localhost","name":"BHG"},"user":{"id":"AQID","name":"owner","displayName":"BHG owner"},"pubKeyCredParams":[{"type":"public-key","alg":-7}],"authenticatorSelection":{"userVerification":"required"},"attestation":"none"}`),
	}
	ticket, err := browser.start(request, 4321)
	if err != nil {
		t.Fatalf("start system-browser owner verification: %v", err)
	}
	if len(ticket) != 43 || !strings.Contains(launched, "http://localhost:") || !strings.HasSuffix(launched, ownerWebAuthnPagePath+ticket) {
		t.Fatalf("system browser URL was not a one-use localhost handoff: %q", launched)
	}
	pageURL, err := url.Parse(launched)
	if err != nil {
		t.Fatal(err)
	}
	pageRequest, err := http.NewRequest(http.MethodGet, "http://"+listener.Addr().String()+pageURL.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	pageRequest.Host = ownerWebAuthnHostFor(listener)
	pageResponse, err := (&http.Client{Timeout: 3 * time.Second}).Do(pageRequest)
	if err != nil {
		t.Fatalf("open system-browser BHG page: %v", err)
	}
	pageBody, _ := io.ReadAll(pageResponse.Body)
	_ = pageResponse.Body.Close()
	if pageResponse.StatusCode != http.StatusOK || !strings.Contains(string(pageBody), "Continue with Windows Hello") || !strings.Contains(pageResponse.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("system-browser BHG page status/content/header = %d/%q/%q", pageResponse.StatusCode, string(pageBody), pageResponse.Header.Get("Content-Security-Policy"))
	}

	credential := json.RawMessage(`{"id":"AQID","rawId":"AQID","type":"public-key","authenticatorAttachment":"platform","clientExtensionResults":{},"response":{"clientDataJSON":"e30","attestationObject":"BAUG","transports":["internal"]}}`)
	callbackBody, _ := json.Marshal(map[string]json.RawMessage{"credential": credential})
	callbackRequest, err := http.NewRequest(http.MethodPost, "http://"+listener.Addr().String()+pageURL.Path+"/complete", strings.NewReader(string(callbackBody)))
	if err != nil {
		t.Fatal(err)
	}
	callbackRequest.Host = ownerWebAuthnHostFor(listener)
	callbackRequest.Header.Set("Origin", ownerWebAuthnOriginFor(listener))
	callbackRequest.Header.Set("Content-Type", "application/json")
	callbackRequest.Header.Set("X-BHG-Handoff", ticket)
	callbackResponse, err := (&http.Client{Timeout: 3 * time.Second}).Do(callbackRequest)
	if err != nil {
		t.Fatalf("complete system-browser BHG page: %v", err)
	}
	callbackResponseBody, _ := io.ReadAll(callbackResponse.Body)
	_ = callbackResponse.Body.Close()
	if callbackResponse.StatusCode != http.StatusOK || !strings.Contains(string(callbackResponseBody), "Return to the BHG window") {
		t.Fatalf("system-browser callback status/body = %d/%q", callbackResponse.StatusCode, string(callbackResponseBody))
	}

	if _, status := browser.readResult(ticket, 9999); status != http.StatusForbidden {
		t.Fatalf("different UI process result status = %d; want forbidden", status)
	}
	result, status := browser.readResult(ticket, 4321)
	if status != http.StatusOK || result.Status != "complete" || string(result.Credential) != string(credential) {
		t.Fatalf("same UI process result = %+v, status %d", result, status)
	}
	if _, status := browser.readResult(ticket, 4321); status != http.StatusGone {
		t.Fatalf("second result read status = %d; want gone", status)
	}
}

func TestPackagedOwnerWebAuthnSystemBrowserPreservesBoundedFailureName(t *testing.T) {
	cases := []struct {
		name         string
		callbackName string
		message      string
		wantName     string
		wantMessage  string
	}{
		{
			name:         "certificate refusal",
			callbackName: "NotAllowedError",
			message:      "WebAuthn is not supported on sites with TLS certificate errors.",
			wantName:     "NotAllowedError",
			wantMessage:  "WebAuthn is not supported on sites with TLS certificate errors.",
		},
		{
			name:         "aborted owner prompt",
			callbackName: "AbortError",
			message:      "The operation was aborted.",
			wantName:     "AbortError",
			wantMessage:  "The operation was aborted.",
		},
		{
			name:         "unknown browser error is bounded",
			callbackName: "UntrustedErrorName",
			message:      "The authenticator returned an unrelated failure.",
			wantName:     "SecurityPromptError",
			wantMessage:  "The authenticator returned an unrelated failure.",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			browser := newPackagedOwnerWebAuthnSystemBrowser(
				func() (net.Listener, error) { return listener, nil },
				func(string) error { return nil },
			)
			defer browser.close()
			request := ownerWebAuthnRequest{
				Operation: ownerWebAuthnGet,
				Options:   json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rpId":"localhost","userVerification":"required"}`),
			}
			ticket, err := browser.start(request, 4321)
			if err != nil {
				t.Fatalf("start system-browser owner verification: %v", err)
			}
			browser.mu.Lock()
			flow := browser.active
			browser.mu.Unlock()
			callbackBody, err := json.Marshal(map[string]any{
				"error": map[string]string{"name": testCase.callbackName, "message": testCase.message},
			})
			if err != nil {
				t.Fatal(err)
			}
			callbackRequest := httptest.NewRequest(http.MethodPost, "http://localhost"+ownerWebAuthnPagePath+ticket+"/complete", bytes.NewReader(callbackBody))
			callbackRequest.Header.Set("Origin", flow.origin)
			callbackRequest.Header.Set("Content-Type", "application/json")
			callbackRequest.Header.Set("X-BHG-Handoff", ticket)
			callbackResponse := httptest.NewRecorder()
			browser.completeBrowserFlow(flow, callbackResponse, callbackRequest)
			if callbackResponse.Code != http.StatusOK {
				t.Fatalf("browser failure callback status = %d, body %q", callbackResponse.Code, callbackResponse.Body.String())
			}

			result, status := browser.readResult(ticket, 4321)
			if status != http.StatusConflict || result.Status != "failed" || result.ErrorName != testCase.wantName {
				t.Fatalf("system-browser failure result = %+v, status %d; want failed/%s", result, status, testCase.wantName)
			}
			if !strings.Contains(result.Error, testCase.wantMessage) || len(result.Error) > 280 {
				t.Fatalf("bounded system-browser failure detail = %q", result.Error)
			}
			wire, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			var wireResult struct {
				ErrorName string `json:"error_name"`
				Error     string `json:"error"`
			}
			if err := json.Unmarshal(wire, &wireResult); err != nil || wireResult.ErrorName != testCase.wantName || wireResult.Error != result.Error {
				t.Fatalf("serialized one-use broker failure = %s, decode error %v", wire, err)
			}
			if _, status := browser.readResult(ticket, 4321); status != http.StatusGone {
				t.Fatalf("failure result replay status = %d; want gone after one-use read", status)
			}
		})
	}
}

func TestPackagedOwnerWebAuthnRejectsCrossOriginCallbackAndMalformedCredential(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	browser := newPackagedOwnerWebAuthnSystemBrowser(func() (net.Listener, error) { return listener, nil }, func(string) error { return nil })
	defer browser.close()
	request := ownerWebAuthnRequest{Operation: ownerWebAuthnGet, Options: json.RawMessage(`{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rpId":"localhost","userVerification":"required"}`)}
	ticket, err := browser.start(request, 4321)
	if err != nil {
		t.Fatal(err)
	}
	pageURL := "http://" + listener.Addr().String() + ownerWebAuthnPagePath + ticket
	callbackBodies := []string{
		`{"credential":{"id":"AQID","rawId":"BAUG","type":"public-key","response":{"clientDataJSON":"e30","authenticatorData":"BwgJ","signature":"Cgs"}}}`,
		`{"credential":{"id":"AQID","id":"AQID","rawId":"AQID","type":"public-key","response":{"clientDataJSON":"e30","authenticatorData":"BwgJ","signature":"Cgs"}}}`,
	}
	flowOrigin := ownerWebAuthnOriginFor(listener)
	parsed, _ := url.Parse(pageURL)
	crossOriginRequest, _ := http.NewRequest(http.MethodPost, pageURL+"/complete", strings.NewReader(callbackBodies[0]))
	crossOriginRequest.Host = ownerWebAuthnHostFor(listener)
	crossOriginRequest.Header.Set("Origin", "http://evil.example")
	crossOriginRequest.Header.Set("Content-Type", "application/json")
	crossOriginRequest.Header.Set("X-BHG-Handoff", ticket)
	crossOriginResponse, err := (&http.Client{Timeout: 3 * time.Second}).Do(crossOriginRequest)
	if err != nil {
		t.Fatalf("cross-origin callback request (%s): %v", parsed.Host, err)
	}
	_, _ = io.Copy(io.Discard, crossOriginResponse.Body)
	_ = crossOriginResponse.Body.Close()
	if crossOriginResponse.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin callback status = %d; want forbidden", crossOriginResponse.StatusCode)
	}
	for _, callbackBody := range callbackBodies {
		callbackRequest, _ := http.NewRequest(http.MethodPost, pageURL+"/complete", strings.NewReader(callbackBody))
		callbackRequest.Host = ownerWebAuthnHostFor(listener)
		callbackRequest.Header.Set("Origin", flowOrigin)
		callbackRequest.Header.Set("Content-Type", "application/json")
		callbackRequest.Header.Set("X-BHG-Handoff", ticket)
		response, requestErr := (&http.Client{Timeout: 3 * time.Second}).Do(callbackRequest)
		if requestErr != nil {
			t.Fatalf("malformed callback request (%s): %v", parsed.Host, requestErr)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("malformed or duplicate-key callback status = %d; want bad request", response.StatusCode)
		}
	}
}

func TestPackagedBrokerExposesOneUseOwnerWebAuthnOnlyToVerifiedUIProcess(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var launched string
	handler, closeHandler, err := newPackagedBrokerHandlerWithOptions(
		"DarthCeltic.BHG_synthetic", "S-1-15-2-synthetic",
		paypalRoundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("owner WebAuthn must not call the provider or service before UI completion")
			return nil, nil
		}), nil,
		func() (net.Listener, error) { return listener, nil },
		func(target string) error { launched = target; return nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	defer closeHandler()
	client := verifiedtransport.PackagePipeClient{PID: 4321, AppContainerSID: "S-1-15-2-synthetic"}
	requestContext := func(request *http.Request, verifiedClient verifiedtransport.PackagePipeClient) *http.Request {
		return request.WithContext(verifiedtransport.WithVerifiedPackagePipeClientContext(request.Context(), verifiedClient))
	}
	options := `{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rp":{"id":"localhost","name":"BHG"},"user":{"id":"AQID","name":"owner","displayName":"BHG owner"},"pubKeyCredParams":[{"type":"public-key","alg":-7}],"authenticatorSelection":{"userVerification":"required"},"attestation":"none"}`
	duplicateStartRequest := httptest.NewRequest(http.MethodPost, "http://localhost:8787"+ownerWebAuthnStartPath, bytes.NewBufferString(`{"operation":"create","options":{"challenge":"AQIDBAUGBwgJCgsMDQ4PEA","challenge":"AQIDBAUGBwgJCgsMDQ4PEA","rp":{"id":"localhost"},"authenticatorSelection":{"userVerification":"required"}}}`))
	duplicateStartRequest.Header.Set("Origin", api.PackagedUIOrigin)
	duplicateStartRequest = requestContext(duplicateStartRequest, client)
	duplicateStartResponse := httptest.NewRecorder()
	handler.ServeHTTP(duplicateStartResponse, duplicateStartRequest)
	if duplicateStartResponse.Code != http.StatusBadRequest || launched != "" {
		t.Fatalf("duplicate-key verified UI start = %d %s; want bad request without launching browser", duplicateStartResponse.Code, duplicateStartResponse.Body.String())
	}
	startRequest := httptest.NewRequest(http.MethodPost, "http://localhost:8787"+ownerWebAuthnStartPath, bytes.NewBufferString(`{"operation":"create","options":`+options+`}`))
	startRequest.Header.Set("Origin", api.PackagedUIOrigin)
	startRequest = requestContext(startRequest, client)
	startResponse := httptest.NewRecorder()
	handler.ServeHTTP(startResponse, startRequest)
	var started struct {
		Ticket string `json:"handoff_id"`
	}
	if startResponse.Code != http.StatusAccepted || json.Unmarshal(startResponse.Body.Bytes(), &started) != nil || len(started.Ticket) != 43 {
		t.Fatalf("verified UI start response = %d %s", startResponse.Code, startResponse.Body.String())
	}

	pageURL, err := url.Parse(launched)
	if err != nil {
		t.Fatal(err)
	}
	pageRequest, err := http.NewRequest(http.MethodGet, "http://"+listener.Addr().String()+pageURL.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	pageRequest.Host = ownerWebAuthnHostFor(listener)
	pageResponse, err := (&http.Client{Timeout: 3 * time.Second}).Do(pageRequest)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, pageResponse.Body)
	_ = pageResponse.Body.Close()
	if pageResponse.StatusCode != http.StatusOK {
		t.Fatalf("browser security page status = %d", pageResponse.StatusCode)
	}

	credential := json.RawMessage(`{"id":"AQID","rawId":"AQID","type":"public-key","authenticatorAttachment":"platform","clientExtensionResults":{},"response":{"clientDataJSON":"e30","attestationObject":"BAUG"}}`)
	callbackBody, _ := json.Marshal(map[string]json.RawMessage{"credential": credential})
	callbackRequest, err := http.NewRequest(http.MethodPost, "http://"+listener.Addr().String()+pageURL.Path+"/complete", bytes.NewReader(callbackBody))
	if err != nil {
		t.Fatal(err)
	}
	callbackRequest.Host = ownerWebAuthnHostFor(listener)
	callbackRequest.Header.Set("Origin", ownerWebAuthnOriginFor(listener))
	callbackRequest.Header.Set("Content-Type", "application/json")
	callbackRequest.Header.Set("X-BHG-Handoff", started.Ticket)
	callbackResponse, err := (&http.Client{Timeout: 3 * time.Second}).Do(callbackRequest)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, callbackResponse.Body)
	_ = callbackResponse.Body.Close()
	if callbackResponse.StatusCode != http.StatusOK {
		t.Fatalf("browser security callback status = %d", callbackResponse.StatusCode)
	}

	resultRequest := httptest.NewRequest(http.MethodGet, "http://localhost:8787"+ownerWebAuthnResultPath+started.Ticket, nil)
	resultRequest.Header.Set("Origin", api.PackagedUIOrigin)
	resultRequest = requestContext(resultRequest, client)
	resultResponse := httptest.NewRecorder()
	handler.ServeHTTP(resultResponse, resultRequest)
	var result ownerWebAuthnResult
	if resultResponse.Code != http.StatusOK || json.Unmarshal(resultResponse.Body.Bytes(), &result) != nil || result.Status != "complete" || string(result.Credential) != string(credential) {
		t.Fatalf("verified UI result = %d %s", resultResponse.Code, resultResponse.Body.String())
	}

	otherProcessRequest := httptest.NewRequest(http.MethodGet, "http://localhost:8787"+ownerWebAuthnResultPath+started.Ticket, nil)
	otherProcessRequest.Header.Set("Origin", api.PackagedUIOrigin)
	otherProcessRequest = requestContext(otherProcessRequest, verifiedtransport.PackagePipeClient{PID: 9876, AppContainerSID: client.AppContainerSID})
	otherProcessResponse := httptest.NewRecorder()
	handler.ServeHTTP(otherProcessResponse, otherProcessRequest)
	if otherProcessResponse.Code != http.StatusForbidden {
		t.Fatalf("different UI process result status = %d; want forbidden", otherProcessResponse.Code)
	}
	replayRequest := httptest.NewRequest(http.MethodGet, "http://localhost:8787"+ownerWebAuthnResultPath+started.Ticket, nil)
	replayRequest.Header.Set("Origin", api.PackagedUIOrigin)
	replayRequest = requestContext(replayRequest, client)
	replayResponse := httptest.NewRecorder()
	handler.ServeHTTP(replayResponse, replayRequest)
	if replayResponse.Code != http.StatusGone {
		t.Fatalf("same UI process replay result status = %d; want gone after one-use result consumed", replayResponse.Code)
	}
}
